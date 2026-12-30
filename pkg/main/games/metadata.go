package games

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Game metadata: genres, description, release date and age rating of the
// games from IGDB, or from TheGamesDB for games IGDB doesn't know (or
// without IGDB). Each game is looked up once (meta_state); a cover is
// taken along when the game has none.

// metaBatch is how many games a run reads at a time.
var metaBatch = 300

var metaMu sync.Mutex

// igdbCoverURL is the address of an IGDB cover (tests replace it).
var igdbCoverURL = igdb.CoverURL

// metaSource is one run's view of the services.
type metaSource struct {
	igdb *igdb.Client
	tgdb *thegamesdb.Client

	fresh         bool             // ask the services even when another file of the game is known
	tgdbOff       bool             // allowance used up or failing this run
	tgdbPlatforms map[string][]int // system -> TheGamesDB platform ids
	tgdbGenres    map[int]string
}

// newMetaSource is the configured services (nil none).
func newMetaSource() *metaSource {
	g := config.GetSettingsGeneral()
	if g == nil {
		return nil
	}

	src := &metaSource{}
	if g.IGDBClientID != "" && g.IGDBClientSecret != "" {
		src.igdb = igdb.Get(g.IGDBClientID, g.IGDBClientSecret)
	}

	if g.TheGamesDBKey != "" {
		src.tgdb = thegamesdb.Get(g.TheGamesDBKey)
	}

	if src.igdb == nil && src.tgdb == nil {
		return nil
	}

	return src
}

// ErrNoMetaSource: neither IGDB nor TheGamesDB is set up.
var ErrNoMetaSource = errors.New("neither IGDB nor TheGamesDB is set up")

// LookupGame looks one game up again now (the details view's button).
func LookupGame(ctx context.Context, id *uint) error {
	src := newMetaSource()
	if src == nil {
		return ErrNoMetaSource
	}

	game, err := database.GetGame(id)
	if err != nil || game == nil || game.ID == 0 {
		return fmt.Errorf("game %d: %w", *id, logger.ErrNotFound)
	}

	metaMu.Lock()
	defer metaMu.Unlock()

	game.MetaState = database.GameMetaNone
	src.fresh = true

	_, err = src.lookup(ctx, game)

	return err
}

// LookupMetadata looks up the games not looked up yet, batch after batch
// until none are left or the run's time is nearly up (metaReserve before
// the context's deadline, for the jobs after it; without a deadline until
// none are left).
func LookupMetadata(ctx context.Context) {
	src := newMetaSource()
	if src == nil {
		return
	}

	if !metaMu.TryLock() {
		return
	}

	defer metaMu.Unlock()

	// Games waiting for TheGamesDB come along while it has calls left.
	tgdbLeft := false
	if src.tgdb != nil {
		left, refresh, err := src.tgdb.Allowance(ctx)

		tgdbLeft = err == nil && (left > 0 || refresh.IsZero())
		src.tgdbOff = !tgdbLeft
	}

	found, missing := 0, 0
	seen := make(map[uint]bool)

	defer func() {
		if found+missing > 0 {
			logger.Logtype("info", 0).
				Int("found", found).
				Int("unknown", missing).
				Msg("Games: metadata")
		}
	}()

	for {
		batch := database.GamesWithoutMeta(&metaBatch, new(tgdbLeft && !src.tgdbOff))

		fresh := 0

		for batchIndex := range batch {
			game := batch[batchIndex]

			if ctx.Err() != nil || !metaTimeLeft(ctx) {
				return
			}

			// A game still waiting (TheGamesDB out of calls) comes again.
			if seen[game.ID] {
				continue
			}

			seen[game.ID] = true
			fresh++

			ok, err := src.lookup(ctx, &game)
			if err != nil {
				logger.Logtype("warn", 0).
					Err(err).
					Str("title", game.Title).
					Msg("Games: metadata lookup failed")

				return
			}

			if ok {
				found++
			} else {
				missing++
			}

			select {
			case <-ctx.Done():
			case <-time.After(300 * time.Millisecond): // IGDB allows 4 requests a second
			}
		}

		if len(batch) < metaBatch || fresh == 0 {
			return
		}
	}
}

// metaReserve is the time a run leaves before its deadline.
const metaReserve = 5 * time.Minute

// metaTimeLeft reports whether a run may look up another game.
func metaTimeLeft(ctx context.Context) bool {
	dl, ok := ctx.Deadline()

	return !ok || time.Until(dl) > metaReserve
}

// lookup finds and stores one game's metadata; an error stops the run
// (the game stays to be looked up).
func (s *metaSource) lookup(ctx context.Context, game *database.Game) (bool, error) {
	var (
		meta    database.GameMeta
		igdbID  uint
		cover   string
		matched bool
	)

	// Another file of the game (region, revision) was looked up already.
	if sib := database.GameMetaSibling(game); sib != nil && !s.fresh {
		cv := ""
		if game.Cover == "" {
			cv = sib.Cover
		}

		database.SetGameMeta(&game.ID, &sib.IgdbID, &sib.GameMeta, &cv)

		return true, nil
	}

	if s.igdb != nil && game.MetaState != database.GameMetaTGDB {
		found, err := s.igdb.SearchDetails(ctx, game.Title, igdb.Platforms[game.System], 10)
		if err != nil {
			return false, err
		}

		if d := bestIGDB(game, found); d != nil {
			meta, igdbID, cover, matched = igdbMeta(game, d), d.ID, igdbCoverURL(d.CoverID), true
		}
	}

	if !matched && s.tgdb != nil && !s.tgdbOff {
		m, art, err := s.lookupTGDB(ctx, game)

		switch {
		case errors.Is(err, thegamesdb.ErrAllowance):
			s.tgdbOff = true

			logger.Logtype("info", 0).
				Msg("Games: TheGamesDB allowance used up, continues when it refills")

		case err != nil:
			s.tgdbOff = true

			logger.Logtype("warn", 0).Err(err).Msg("Games: TheGamesDB lookup failed")

		case m != nil:
			meta, cover, matched = *m, art, true
		}
	}

	if !matched {
		// TheGamesDB couldn't be asked: it is when its allowance refills.
		state := database.GameMetaNotFound
		if s.tgdb != nil && s.tgdbOff {
			state = database.GameMetaTGDB
		}

		// A refresh that finds nothing keeps what an earlier lookup found.
		database.SetGameMetaState(&game.ID, &state)

		return false, nil
	}

	meta.MetaState = database.GameMetaFound

	saved := ""
	if game.Cover == "" && cover != "" {
		var err error

		saved, err = saveMetaCover(ctx, game, cover)
		if err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str("title", game.Title).
				Msg("Games: cover not saved")
		}
	}

	database.SetGameMeta(&game.ID, &igdbID, &meta, &saved)

	return true, nil
}

// matchKey is a title for comparing: letters and digits, the article
// moved back to the front, a subtitle kept.
func matchKey(title string) string { return coverKey(articleFirst(title)) }

// titleFit rates how well a found name fits a game title: 3 the same, 2
// the same without subtitle, 1 all title words in it, 0 not.
func titleFit(title, name string) int {
	a, b := matchKey(title), matchKey(name)

	switch {
	case a == "" || b == "":
		return 0
	case a == b:
		return 3
	}

	main := func(s string) string {
		seps := []string{" - ", ": "}
		for sepIndex := range seps {
			sep := seps[sepIndex]
			if m, _, ok := strings.Cut(s, sep); ok {
				return coverKey(m)
			}
		}

		return coverKey(s)
	}

	if main(articleFirst(title)) == main(name) {
		return 2
	}

	words := releaseWords(name)
	items := titleWords(title)

	for itemIndex := range items {
		w := items[itemIndex]
		if !slices.Contains(words, w) {
			return 0
		}
	}

	return 1
}

// bestIGDB is the result that fits the game best (nil none).
func bestIGDB(game *database.Game, found []igdb.Details) *igdb.Details {
	var (
		best  *igdb.Details
		score int
	)

	for foundIndex := range found {
		sc := titleFit(game.Title, found[foundIndex].Name) * 10
		if sc == 0 {
			continue
		}

		if game.Year > 0 {
			items := found[foundIndex].Releases
			for itemIndex := range items {
				r := items[itemIndex]
				if r.Date > 0 && time.Unix(r.Date, 0).UTC().Year() == game.Year {
					sc += 5

					break
				}
			}
		}

		if sc > score {
			best, score = &found[foundIndex], sc
		}
	}

	return best
}

// igdbRegions are IGDB's release regions of the region names in file
// names.
var igdbRegions = []struct{ word, region string }{
	{"usa", "north_america"},
	{"canada", "north_america"},
	{"europe", "europe"},
	{"germany", "europe"},
	{"france", "europe"},
	{"uk", "europe"},
	{"spain", "europe"},
	{"italy", "europe"},
	{"netherlands", "europe"},
	{"sweden", "europe"},
	{"japan", "japan"},
	{"world", "worldwide"},
	{"australia", "australia"},
	{"korea", "korea"},
	{"brazil", "brazil"},
	{"china", "china"},
	{"asia", "asia"},
}

// regionsOf are the IGDB regions of a game's region text.
func regionsOf(region string) []string {
	var out []string

	items := strings.FieldsFunc(
		strings.ToLower(region),
		func(r rune) bool { return !unicode.IsLetter(r) },
	)
	for itemIndex := range items {
		w := items[itemIndex]
		values := igdbRegions

		for valueIndex := range values {
			m := values[valueIndex]
			if w == m.word && !slices.Contains(out, m.region) {
				out = append(out, m.region)
			}
		}
	}

	return out
}

// releaseDate is the game's release date: on its platform in its region,
// else on its platform, else the first one.
func releaseDate(game *database.Game, releases []igdb.Release) string {
	platforms, regions := igdb.Platforms[game.System], regionsOf(game.Region)

	pick := func(fit func(r igdb.Release) bool) int64 {
		var first int64

		for releaseIndex := range releases {
			r := releases[releaseIndex]
			if r.Date > 0 && fit(r) && (first == 0 || r.Date < first) {
				first = r.Date
			}
		}

		return first
	}

	onPlatform := func(r igdb.Release) bool { return len(platforms) == 0 || slices.Contains(platforms, r.Platform) }

	d := pick(
		func(r igdb.Release) bool { return onPlatform(r) && slices.Contains(regions, r.Region) },
	)
	if d == 0 {
		d = pick(onPlatform)
	}

	if d == 0 {
		d = pick(func(igdb.Release) bool { return true })
	}

	if d == 0 {
		return ""
	}

	return time.Unix(d, 0).UTC().Format(time.DateOnly)
}

func igdbMeta(game *database.Game, d *igdb.Details) database.GameMeta {
	m := database.GameMeta{
		Genres:      logger.JoinStringsSep(d.Genres, ", "),
		Summary:     d.Summary,
		ReleaseDate: releaseDate(game, d.Releases),
	}

	ratings := make([]AgeRating, 0, len(d.AgeRatings))
	items := d.AgeRatings

	for itemIndex := range items {
		a := items[itemIndex]

		ratings = append(ratings, AgeRating{Organization: a.Organization, Rating: a.Rating})
	}

	m.AgeRating, m.AgeMin = ageRatings(ratings)

	return m
}

// lookupTGDB asks TheGamesDB (nil: not found) and returns the box art URL.
func (s *metaSource) lookupTGDB(
	ctx context.Context,
	game *database.Game,
) (*database.GameMeta, string, error) {
	if err := s.loadTGDBLists(ctx); err != nil {
		return nil, "", err
	}

	platforms := s.tgdbPlatforms[game.System]
	if len(platforms) == 0 {
		return nil, "", nil // a system TheGamesDB doesn't have
	}

	found, err := s.tgdb.SearchGames(ctx, game.Title, platforms)
	if err != nil {
		return nil, "", err
	}

	var (
		best  *thegamesdb.Game
		score int
	)

	for foundIndex := range found {
		sc := titleFit(game.Title, found[foundIndex].Title) * 10
		if sc > 0 && game.Year > 0 &&
			strings.HasPrefix(found[foundIndex].ReleaseDate, strconv.Itoa(game.Year)) {
			sc += 5
		}

		if sc > score {
			best, score = &found[foundIndex], sc
		}
	}

	if best == nil {
		return nil, "", nil
	}

	genres := make([]string, 0, len(best.Genres))
	for idIndex := range best.Genres {
		if n := s.tgdbGenres[best.Genres[idIndex]]; n != "" {
			genres = append(genres, n)
		}
	}

	m := &database.GameMeta{
		Genres:      logger.JoinStringsSep(genres, ", "),
		Summary:     best.Overview,
		ReleaseDate: best.ReleaseDate,
		TgdbID:      best.ID,
	}

	// ESRB: "T - Teen".
	if code, _, _ := strings.Cut(
		best.Rating,
		" - ",
	); code != "" &&
		!strings.EqualFold(code, "Not Rated") {
		m.AgeRating, m.AgeMin = ageRatings(
			[]AgeRating{{Organization: "ESRB", Rating: strings.TrimSpace(code)}},
		)
	}

	return m, best.BoxArt, nil
}

// loadTGDBLists reads TheGamesDB's platforms and genres once a run.
func (s *metaSource) loadTGDBLists(ctx context.Context) error {
	if s.tgdbPlatforms != nil {
		return nil
	}

	platforms, err := s.tgdb.Platforms(ctx)
	if err != nil {
		return err
	}

	genres, err := s.tgdb.Genres(ctx)
	if err != nil {
		return err
	}

	s.tgdbPlatforms = tgdbSystemPlatforms(platforms)

	s.tgdbGenres = make(map[int]string, len(genres))
	for genreIndex := range genres {
		g := genres[genreIndex]

		s.tgdbGenres[g.ID] = g.Name
	}

	return nil
}

// tgdbNames are names of TheGamesDB's platforms of the systems; a platform
// fits when its name or alias, letters and digits only, is one of them.
var tgdbNames = map[string][]string{
	"nes": {
		"Nintendo Entertainment System (NES)",
		"Nintendo Entertainment System",
		"Famicom",
	},
	"snes":       {"Super Nintendo (SNES)", "Super Nintendo", "Super Famicom"},
	"n64":        {"Nintendo 64"},
	"gb":         {"Nintendo Game Boy", "Game Boy"},
	"gbc":        {"Nintendo Game Boy Color", "Game Boy Color"},
	"gba":        {"Nintendo Game Boy Advance", "Game Boy Advance"},
	"nds":        {"Nintendo DS"},
	"vb":         {"Nintendo Virtual Boy", "Virtual Boy"},
	"psx":        {"Sony Playstation", "PlayStation"},
	"psp":        {"Sony Playstation Portable", "PlayStation Portable"},
	"segaMS":     {"Sega Master System"},
	"segaSG":     {"SEGA SG-1000", "Sega SG-1000"},
	"segaMD":     {"Sega Genesis", "Sega Mega Drive"},
	"segaGG":     {"Sega Game Gear"},
	"segaCD":     {"Sega CD", "Sega Mega-CD"},
	"sega32x":    {"Sega 32X"},
	"segaSaturn": {"Sega Saturn"},
	"atari2600":  {"Atari 2600"},
	"atari5200":  {"Atari 5200"},
	"atari7800":  {"Atari 7800"},
	"lynx":       {"Atari Lynx"},
	"jaguar":     {"Atari Jaguar"},
	"3do":        {"3DO"},
	"arcade":     {"Arcade"},
	"pce":        {"TurboGrafx 16", "PC Engine"},
	"pcfx":       {"PC-FX"},
	"ngp":        {"Neo Geo Pocket", "Neo Geo Pocket Color"},
	"ws":         {"WonderSwan", "WonderSwan Color"},
	"coleco":     {"Colecovision"},
	"amiga":      {"Amiga"},
	"c64":        {"Commodore 64"},
	"dos":        {"PC"},
	"windows":    {"PC"},
	"scummvm":    {"PC"},
	"doom":       {"PC"},
	"msx":        {"MSX"},
	"vectrex":    {"Vectrex"},
	"odyssey2":   {"Magnavox Odyssey 2", "Philips Videopac G7000"},
	"dreamcast":  {"Sega Dreamcast"},
	"gc":         {"Nintendo GameCube"},
	"wii":        {"Nintendo Wii"},
	"wiiu":       {"Nintendo Wii U"},
	"switch":     {"Nintendo Switch"},
	"n3ds":       {"Nintendo 3DS"},
	"ps2":        {"Sony Playstation 2", "PlayStation 2"},
	"ps3":        {"Sony Playstation 3", "PlayStation 3"},
	"ps4":        {"Sony Playstation 4", "PlayStation 4"},
	"ps5":        {"Sony Playstation 5", "PlayStation 5"},
	"psvita":     {"Sony Playstation Vita", "PlayStation Vita"},
	"xbox":       {"Microsoft Xbox", "Xbox"},
	"xbox360":    {"Microsoft Xbox 360", "Xbox 360"},
	"xboxone":    {"Microsoft Xbox One", "Xbox One"},
	"xboxseries": {"Microsoft Xbox Series X", "Xbox Series X"},
}

func tgdbSystemPlatforms(platforms []thegamesdb.Named) map[string][]int {
	out := make(map[string][]int, len(tgdbNames))

	for system, names := range tgdbNames {
		keys := make([]string, len(names))
		for nameIndex := range names {
			keys[nameIndex] = coverKey(names[nameIndex])
		}

		for platformIndex := range platforms {
			p := platforms[platformIndex]
			if slices.Contains(keys, coverKey(p.Name)) || slices.Contains(keys, coverKey(p.Alias)) {
				out[system] = append(out[system], p.ID)
			}
		}
	}

	return out
}

// saveMetaCover keeps a cover from IGDB or TheGamesDB next to the
// ScreenScraper ones.
func saveMetaCover(ctx context.Context, game *database.Game, url string) (string, error) {
	dir := coverDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("cover: HTTP %d", resp.StatusCode)
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", err
	}

	ext := ".jpg"
	switch http.DetectContentType(b) {
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	}

	p := filepath.Join(
		dir,
		logger.JoinStrings("meta-", strconv.FormatUint(uint64(game.ID), 10), ext),
	)

	return p, os.WriteFile(p, b, 0o644)
}
