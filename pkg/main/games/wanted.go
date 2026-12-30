package games

import (
	"archive/zip"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/downloader"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
)

// Wanted games: searched on the group's indexers (by title, in its search
// categories), the best release sent to its download client, and a
// finished download moved from download_path into the collection (the ROM
// folder of the system, the first DOS or Windows folder).

// searchEvery is how often a wanted game is searched again.
const searchEvery = 12 * time.Hour

// platformWords are words of release names that name a system.
var platformWords = map[string][]string{
	"nes": {
		"nes",
		"famicom",
	},
	"snes": {"snes", "super nintendo", "sfc", "super famicom"},
	"n64":  {"n64", "nintendo 64"},
	"gb": {
		"gb",
		"gameboy",
		"game boy",
	},
	"gbc": {"gbc", "game boy color", "gameboy color"},
	"gba": {"gba", "game boy advance", "gameboy advance"},
	"nds": {
		"nds",
		"ds",
	},
	"vb":  {"virtual boy", "vb"},
	"psx": {"psx", "ps1", "psone", "playstation"},
	"psp": {"psp"},
	"segaMS": {
		"sms",
		"master system",
	},
	"segaSG": {"sg1000", "sg 1000"},
	"segaMD": {"genesis", "mega drive", "megadrive", "md"},
	"segaGG": {
		"game gear",
		"gamegear",
		"gg",
	},
	"segaCD":  {"sega cd", "mega cd", "segacd", "megacd"},
	"sega32x": {"32x"},
	"segaSaturn": {
		"saturn",
	},
	"atari2600": {"2600"},
	"atari5200": {"5200"},
	"atari7800": {"7800"},
	"lynx":      {"lynx"},
	"jaguar": {
		"jaguar",
	},
	"3do":    {"3do"},
	"arcade": {"mame", "arcade", "fbneo"},
	"pce":    {"pce", "pc engine", "turbografx", "tg16"},
	"pcfx":   {"pcfx", "pc fx"},
	"ngp": {
		"ngp",
		"neo geo pocket",
	},
	"ws":     {"wonderswan", "wsc"},
	"coleco": {"coleco", "colecovision"},
	"amiga":  {"amiga"},
	"c64": {
		"c64",
		"commodore 64",
	},
	"dos":      {"dos", "msdos"},
	"windows":  {"pc", "windows", "win", "gog", "steam", "repack"},
	"msx":      {"msx"},
	"vectrex":  {"vectrex"},
	"odyssey2": {"odyssey2", "odyssey 2", "videopac"},
	"doom":     {"wad", "wads", "pwad"},
	"scummvm":  {"scummvm"},
	// Download-only consoles: the names scene releases use.
	"dreamcast":  {"dreamcast", "dc"},
	"gc":         {"ngc", "gamecube", "gc"},
	"wii":        {"wii"},
	"wiiu":       {"wiiu", "wii u"},
	"switch":     {"nsw", "switch"},
	"n3ds":       {"3ds"},
	"ps2":        {"ps2", "playstation 2"},
	"ps3":        {"ps3", "playstation 3"},
	"ps4":        {"ps4", "playstation 4"},
	"ps5":        {"ps5", "playstation 5"},
	"psvita":     {"psv", "vita", "psvita"},
	"xbox":       {"xbox"},
	"xbox360":    {"xbox360", "x360", "xbox 360"},
	"xboxone":    {"xboxone", "xbox one", "xone"},
	"xboxseries": {"xboxsx", "xbox series", "xsx"},
}

// rejectWords mark releases that aren't the game itself.
var rejectWords = []string{
	"update",
	"patch",
	"trainer",
	"crackfix",
	"dlc",
	"soundtrack",
	"ost",
	"artbook",
	"manual",
	"guide",
	"mod",
}

// releaseWords are the lower-case words of a release name.
func releaseWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r <= 127
	})
}

// containsPhrase: the words contain the phrase's words in a row.
func containsPhrase(words []string, phrase string) bool {
	p := releaseWords(phrase)
	for iteration := 0; iteration+len(p) <= len(words); iteration++ {
		if slices.Equal(words[iteration:iteration+len(p)], p) {
			return true
		}
	}

	return false
}

// titleWords are the words of a title that a release must contain
// (articles and short filler left out).
func titleWords(title string) []string {
	var out []string

	items := releaseWords(title)
	for itemIndex := range items {
		w := items[itemIndex]
		if !slices.Contains(
			[]string{"the", "a", "an", "of", "and", "der", "die", "das", "und"},
			w,
		) {
			out = append(out, w)
		}
	}

	return out
}

// sequelNumbers follow a title in the name of a sequel.
var sequelNumbers = []string{"ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x"}

// sequelRelease: the release names the title followed by a sequel number
// ("Doom 3", "Doom II" for the wanted "Doom"). A year (four digits) is no
// sequel number.
func sequelRelease(words, title []string) bool {
	if len(title) == 0 {
		return false
	}

	for start := 0; start+len(title) < len(words); start++ {
		if !slices.Equal(words[start:start+len(title)], title) {
			continue
		}

		next := words[start+len(title)]
		if slices.Contains(sequelNumbers, next) {
			return true
		}

		if len(next) <= 2 && strings.Trim(next, "0123456789") == "" {
			return true
		}

		return false
	}

	return false
}

// ReleaseScore rates a release for a wanted game: <0 it doesn't fit, else
// higher is better (the platform named, few extra words).
func ReleaseScore(w *database.GameWanted, nzb *apiexternal_v2.Nzb) int {
	words := releaseWords(nzb.Title)

	items := titleWords(w.Title)
	for itemIndex := range items {
		t := items[itemIndex]
		if !slices.Contains(words, t) {
			return -1
		}
	}

	if sequelRelease(words, releaseWords(w.Title)) {
		return -1
	}

	wanted := logger.JoinStringsSep(titleWords(w.Title), " ")
	values := rejectWords

	for valueIndex := range values {
		r := values[valueIndex]
		if slices.Contains(words, r) &&
			!strings.Contains(
				logger.JoinStrings(" ", wanted, " "),
				logger.JoinStrings(" ", r, " "),
			) {
			return -1
		}
	}

	platform := slices.ContainsFunc(
		platformWords[w.System],
		func(p string) bool { return containsPhrase(words, p) },
	)
	pcCategory := strings.HasPrefix(nzb.Category, "4")

	switch {
	case w.System == "windows" && (platform || pcCategory):
	case w.System != "windows" && platform:
	default:
		return -1
	}

	score := 100 - (len(words) - len(titleWords(w.Title)))
	if w.Year > 0 && slices.Contains(words, strconv.Itoa(w.Year)) {
		score += 5
	}

	return score
}

// SearchWanted searches the wanted games due (or one by id, at once; of
// one game group when group isn't "") and sends the best releases to the
// download clients.
func SearchWanted(ctx context.Context, onlyID uint, group string) {
	items := database.GameWantedByStatus(new(database.GameWantedOpen))
	for itemIndex := range items {
		w := items[itemIndex]

		if ctx.Err() != nil {
			return
		}

		if onlyID != 0 && w.ID != onlyID || group != "" && !strings.EqualFold(w.MediaGroup, group) {
			continue
		}

		if onlyID == 0 && w.SearchedAt != "" {
			if t, err := time.Parse(
				time.RFC3339,
				w.SearchedAt,
			); err == nil &&
				time.Since(t) < searchWait(config.GetSettingsGame(w.MediaGroup)) {
				continue
			}
		}

		searchOne(ctx, &w)
	}
}

// searchWait is how long a wanted game waits for its next search: the
// missing_scan_interval (days) of the group's first library folder, like
// the other media types' missing searches, else searchEvery.
func searchWait(g *config.MediaTypeConfig) time.Duration {
	if g != nil && len(g.Data) > 0 && g.Data[0].CfgPath != nil &&
		g.Data[0].CfgPath.MissingScanInterval > 0 {
		return time.Duration(g.Data[0].CfgPath.MissingScanInterval) * 24 * time.Hour
	}

	return searchEvery
}

func searchOne(ctx context.Context, w *database.GameWanted) {
	g := config.GetSettingsGame(w.MediaGroup)
	if g == nil || g.CfgQuality == nil || len(g.CfgQuality.Indexer) == 0 {
		w.Message = "the game group has no quality profile with indexers"
		database.SetGameWanted(w, true)

		return
	}

	if !g.CfgQuality.WantsSystem(w.System) {
		w.Message = logger.JoinStrings(
			"the system ",
			w.System,
			" is not in wanted_system of the quality profile ",
			g.CfgQuality.Name,
		)
		database.SetGameWanted(w, true)

		return
	}

	if have, _ := CollectionKnows(&w.MediaGroup, &w.System)(w.IgdbID, w.Title); have {
		w.Status, w.Message = database.GameWantedDone, "already in the collection"
		database.SetGameWanted(w, true)

		return
	}

	// With the platform in the query first: an indexer returns a limited
	// number of results, and for a common title the right platform's
	// release can be beyond them. Then the title alone (releases that name
	// the platform differently, PC games in a PC category).
	queries := []string{w.Title}
	if words := platformWords[w.System]; len(words) > 0 {
		queries = []string{logger.JoinStrings(w.Title, " ", words[0]), w.Title}
	}

	var (
		best   *apiexternal_v2.Nzbwithprio
		bestQI *config.QualityIndexerConfig
		errs   []string
	)

	for queryIndex := range queries {
		q := queries[queryIndex]
		if best, bestQI, errs = bestRelease(ctx, g.CfgQuality, w, q); best != nil {
			break
		}
	}

	if best == nil {
		w.Message = "no fitting release found"
		if len(errs) > 0 {
			w.Message = logger.JoinStrings(w.Message, " (", logger.JoinStringsSep(errs, "; "), ")")
		}

		database.SetGameWanted(w, true)

		return
	}

	sendRelease(w, bestQI, best)
}

// sendRelease sends a release of a wanted game to the download client of
// its indexer entry and notes the outcome on the wanted game.
func sendRelease(
	w *database.GameWanted,
	qi *config.QualityIndexerConfig,
	nzb *apiexternal_v2.Nzbwithprio,
) {
	dl := qi.CfgDownloader
	if dl == nil {
		w.Message = logger.JoinStrings("unknown download client ", qi.TemplateDownloader)
		database.SetGameWanted(w, true)

		return
	}

	category := qi.CategoryDownloader
	if category == "" {
		category = "games"
	}

	dronePath := ""
	if qi.CfgPath != nil {
		dronePath = qi.CfgPath.Path
	}

	if dl.DlType == "drone" && dronePath == "" {
		w.Message = logger.JoinStrings(
			"the indexer of the quality profile has no template_path_nzb for ",
			dl.Name,
		)
		database.SetGameWanted(w, true)

		return
	}

	id, err := downloader.DownloadRelease(
		dl,
		qi.CfgIndexer,
		category,
		nzb.NZB.Title,
		dronePath,
		nzb,
	)
	if err != nil {
		w.Message = logger.JoinStrings("sending to ", dl.Name, " failed: ", err.Error())
		database.SetGameWanted(w, true)

		return
	}

	w.Status, w.ReleaseTitle, w.DownloadID, w.Message = database.GameWantedDownloading, nzb.NZB.Title, id, logger.JoinStrings(
		"sent to ",
		dl.Name,
	)
	database.SetGameWanted(w, true)
	logger.Logtype("info", 0).
		Str("game", w.Title).
		Str("release", nzb.NZB.Title).
		Str("downloader", dl.Name).
		Msg("Games: release sent")
}

// GameRelease is a release an indexer search found for a game.
type GameRelease struct {
	Title       string
	Indexer     string // the indexer entry's name (of the quality)
	DownloadURL string
	Category    string
	Size        int64
	Torrent     bool
	Score       int // <0: doesn't fit (title, platform, reject words, regex)
}

// SearchReleases searches the indexers of the game group's quality for a
// game (with its platform first, like the wanted search) and returns every
// release found, the fitting ones first, and the indexers' errors.
func SearchReleases(
	ctx context.Context,
	g *config.MediaTypeConfig,
	system, title string,
) ([]GameRelease, []string) {
	if g == nil || g.CfgQuality == nil || len(g.CfgQuality.Indexer) == 0 {
		return nil, []string{"the game group has no quality profile with indexers"}
	}

	w := &database.GameWanted{System: system, Title: title}

	queries := []string{title}
	if words := platformWords[system]; len(words) > 0 {
		queries = []string{logger.JoinStrings(title, " ", words[0]), title}
	}

	var (
		out  []GameRelease
		errs []string
		seen = make(map[string]bool)
	)

	for queryIndex := range queries {
		q := queries[queryIndex]
		for indexerIndex := range g.CfgQuality.Indexer {
			qi := &g.CfgQuality.Indexer[indexerIndex]

			idx := qi.CfgIndexer
			if idx == nil || !idx.Enabled {
				continue
			}

			cats := qi.CategoriesIndexer
			if cats == "" {
				cats = "1000,4000"
			}

			results, err := providers.EnsureIndexer(idx).QuerySearch(ctx, idx, q, cats)
			if err != nil {
				errs = append(errs, logger.JoinStrings(idx.Name, ": ", err.Error()))
				continue
			}

			for resultIndex := range results {
				nzb := &results[resultIndex].NZB
				if seen[nzb.DownloadURL] {
					continue
				}

				seen[nzb.DownloadURL] = true

				score := ReleaseScore(w, nzb)
				if !regexFits(qi.CfgRegex, nzb.Title) {
					score = -1
				}

				out = append(out, GameRelease{
					Title:       nzb.Title,
					Indexer:     qi.TemplateIndexer,
					DownloadURL: nzb.DownloadURL,
					Category:    nzb.Category,
					Size:        nzb.Size,
					Torrent:     nzb.IsTorrent,
					Score:       score,
				})
			}
		}
	}

	slices.SortStableFunc(out, func(a, b GameRelease) int { return b.Score - a.Score })

	return out, errs
}

// DownloadGameRelease sends a release found by SearchReleases to the
// download client of its indexer entry and records the game as wanted and
// downloading, so the import moves the finished download into the
// collection. Systems outside the quality's wanted_system are refused.
func DownloadGameRelease(
	g *config.MediaTypeConfig,
	system, title *string,
	user string,
	r *GameRelease,
) error {
	if g == nil || g.CfgQuality == nil {
		return errors.New("the game group has no quality profile")
	}

	if !g.CfgQuality.WantsSystem(*system) {
		return fmt.Errorf(
			"the system %s is not in wanted_system of the quality profile %s",
			*system,
			g.CfgQuality.Name,
		)
	}

	var qi *config.QualityIndexerConfig

	for indexerIndex := range g.CfgQuality.Indexer {
		if g.CfgQuality.Indexer[indexerIndex].TemplateIndexer == r.Indexer {
			qi = &g.CfgQuality.Indexer[indexerIndex]
		}
	}

	if qi == nil || qi.CfgIndexer == nil {
		return fmt.Errorf("the quality profile has no indexer %s", r.Indexer)
	}

	w := &database.GameWanted{MediaGroup: g.Name, System: *system, Title: *title, AddedBy: user}
	if _, err := database.AddGameWanted(w); err != nil {
		return err
	}

	stored := database.FindGameWanted(&g.Name, system, title)
	if stored == nil {
		return errors.New("the wanted game could not be stored")
	}

	if stored.Status == database.GameWantedDownloading {
		return fmt.Errorf("the game is being downloaded already: %s", stored.ReleaseTitle)
	}

	nzb := &apiexternal_v2.Nzbwithprio{NZB: apiexternal_v2.Nzb{
		Title:       r.Title,
		DownloadURL: r.DownloadURL,
		Category:    r.Category,
		Size:        r.Size,
		IsTorrent:   r.Torrent,
		Indexer:     qi.CfgIndexer,
		Quality:     g.CfgQuality,
	}}

	sendRelease(stored, qi, nzb)

	if stored.Status != database.GameWantedDownloading {
		return errors.New(stored.Message)
	}

	return nil
}

// bestRelease searches the quality's indexers for query and returns the
// best fitting release of the wanted game (nil none) with its indexer, and
// the indexers' errors.
func bestRelease(
	ctx context.Context,
	quality *config.QualityConfig,
	w *database.GameWanted,
	query string,
) (*apiexternal_v2.Nzbwithprio, *config.QualityIndexerConfig, []string) {
	var (
		best      *apiexternal_v2.Nzbwithprio
		bestQI    *config.QualityIndexerConfig
		bestScore = -1
		errs      []string
	)

	for indexerIndex := range quality.Indexer {
		qi := &quality.Indexer[indexerIndex]

		idx := qi.CfgIndexer
		if idx == nil {
			errs = append(errs, logger.JoinStrings("unknown indexer ", qi.TemplateIndexer))
			continue
		}

		if !idx.Enabled {
			continue
		}

		cats := qi.CategoriesIndexer
		if cats == "" {
			cats = "1000,4000"
		}

		results, err := providers.EnsureIndexer(idx).QuerySearch(ctx, idx, query, cats)
		if err != nil {
			errs = append(errs, logger.JoinStrings(idx.Name, ": ", err.Error()))
			continue
		}

		for resultIndex := range results {
			if !regexFits(qi.CfgRegex, results[resultIndex].NZB.Title) {
				continue
			}

			if s := ReleaseScore(w, &results[resultIndex].NZB); s > bestScore {
				best, bestQI, bestScore = &results[resultIndex], qi, s
			}
		}
	}

	return best, bestQI, errs
}

// stableAge is how long a finished download must be unchanged before it is
// moved (the client may still be unpacking).
const stableAge = 2 * time.Minute

// ImportFinished moves the finished downloads of wanted games into the
// collection and scans the group.
func ImportFinished(ctx context.Context) {
	scanned := make(map[string]bool)

	items := database.GameWantedByStatus(new(database.GameWantedDownloading))
	for itemIndex := range items {
		w := items[itemIndex]

		if ctx.Err() != nil {
			return
		}

		g := config.GetSettingsGame(w.MediaGroup)
		if g == nil {
			continue
		}

		src := ""
		for dataImportIndex := range g.DataImport {
			if p := g.DataImport[dataImportIndex].CfgPath; p != nil && p.Path != "" && src == "" {
				src = findDownload(p.Path, w.ReleaseTitle)
			}
		}

		if src == "" || !stable(src) {
			continue
		}

		end, ok := scanner.BeginFileOperation()
		if !ok {
			return
		}

		dest, err := importDownload(g, &w, src)

		end()
		if err != nil {
			w.Message = logger.JoinStrings("moving the download failed: ", err.Error())
			database.SetGameWanted(&w, false)

			continue
		}

		w.Status, w.Message = database.GameWantedDone, logger.JoinStrings("moved to ", dest)
		database.SetGameWanted(&w, false)
		logger.Logtype("info", 0).
			Str("game", w.Title).
			Str("to", dest).
			Msg("Games: download imported")

		scanned[g.Name] = true
	}

	// The new games show up at once (one scan at a time, like ScanAll).
	for name := range scanned {
		g := config.GetSettingsGame(name)
		if g == nil || ctx.Err() != nil {
			continue
		}

		scanMu.Lock()
		ScanGroup(ctx, g)
		scanMu.Unlock()
	}
}

// findDownload is the file or folder of the download path named like the
// release (clients replace some characters, so names are compared by their
// letters and digits).
func findDownload(dir, release string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	want := coverKey(release)

	for entryIndex := range entries {
		e := entries[entryIndex]
		name := e.Name()

		if !e.IsDir() {
			name = strings.TrimSuffix(name, filepath.Ext(name))
		}

		if coverKey(name) == want {
			return filepath.Join(dir, e.Name())
		}
	}

	return ""
}

// stable: nothing in the download changed for stableAge and no client part
// files are left.
func stable(path string) bool {
	ok := true

	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			ok = false
			return fs.SkipAll
		}

		low := strings.ToLower(d.Name())
		if strings.HasSuffix(low, ".part") || strings.HasSuffix(low, ".!qb") ||
			strings.HasSuffix(low, ".tmp") {
			ok = false
			return fs.SkipAll
		}

		if info, err := d.Info(); err == nil && logger.ModifiedWithin(info.ModTime(), stableAge) {
			ok = false
			return fs.SkipAll
		}

		return nil
	})

	return ok
}

// targetDir is where a game of the system goes: the first folder of the
// system, else the system's folder in the first ROM folder (made for a
// system the browser plays).
func targetDir(g *config.MediaTypeConfig, system string) (string, error) {
	fl, _ := folders(g)

	for flIndex2 := range fl {
		f := fl[flIndex2]
		if !f.roms && f.system == system {
			return f.dir, nil
		}
	}

	for flIndex := range fl {
		f := fl[flIndex]
		if !f.roms {
			continue
		}

		if dir, ok := romSystemDirs(f.dir)[system]; ok {
			return dir, nil
		}

		if SystemByID(system).EJS != "" && system != "dos" {
			return filepath.Join(f.dir, system, "roms"), nil
		}

		if SystemByID(system).Folders {
			return filepath.Join(f.dir, system), nil
		}
	}

	return "", errors.New(logger.JoinStrings("no folder for system ", system))
}

// regexFits: the release matches one of the required expressions (when
// there are any) and none of the rejected ones.
func regexFits(rx *config.RegexConfig, title string) bool {
	if rx == nil {
		return true
	}

	items := rx.Rejected
	for itemIndex := range items {
		r := items[itemIndex]
		if database.RegexGetMatchesFind(r, title, 1) {
			return false
		}
	}

	if len(rx.Required) == 0 {
		return true
	}

	values := rx.Required
	for valueIndex := range values {
		r := values[valueIndex]
		if database.RegexGetMatchesFind(r, title, 1) {
			return true
		}
	}

	return false
}

// importDownload moves a download into the collection and returns where.
// A ROM download's game files are moved one by one; a PC game folder is
// packed as "Title (Year).zip" like the eXo collections.
func importDownload(g *config.MediaTypeConfig, w *database.GameWanted, src string) (string, error) {
	dest, err := targetDir(g, w.System)
	if err != nil {
		return "", err
	}

	// The library folder's set_chmod and set_chmod_folder, like the
	// organizer of the other media types; unset keeps 0755 and the
	// file's mode.
	fileMode, dirMode := g.PathOf(dest).Modes()
	mkdir := func(dir string) error {
		if err := os.MkdirAll(dir, cmp.Or(dirMode, 0o755)); err != nil {
			return err
		}

		if dirMode != 0 {
			_ = os.Chmod(dir, dirMode)
		}

		return nil
	}
	place := func(src, dst string) error {
		if err := moveFile(src, dst); err != nil {
			return err
		}

		if fileMode != 0 {
			_ = os.Chmod(dst, fileMode)
		}

		return nil
	}

	if err := mkdir(dest); err != nil {
		return "", err
	}

	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}

	// One file takes the game's name when the group has a naming template;
	// several keep theirs (a cue sheet names its bin files).
	named := func(file string) string {
		if strings.TrimSpace(g.Naming) == "" {
			return filepath.Base(file)
		}

		return logger.JoinStrings(gameFileName(g, w), strings.ToLower(filepath.Ext(file)))
	}

	if !st.IsDir() {
		return dest, place(src, filepath.Join(dest, named(src)))
	}

	var files []string

	_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() &&
			!notGameFile(p, w.System) &&
			!slices.Contains(
				[]string{".sfv", ".nzb", ".par2", ".srr"},
				strings.ToLower(filepath.Ext(p)),
			) {
			files = append(files, p)
		}

		return nil
	})

	if len(files) == 0 {
		return "", errors.New(logger.JoinStrings("no game files in ", src))
	}

	pc := w.System == "windows" || w.System == "dos"
	if pc && (len(files) != 1 || !strings.EqualFold(filepath.Ext(files[0]), ".zip")) {
		target := filepath.Join(dest, logger.JoinStrings(gameFileName(g, w), ".zip"))
		if err := zipFolder(src, target); err != nil {
			return "", err
		}

		if fileMode != 0 {
			_ = os.Chmod(target, fileMode)
		}

		return dest, os.RemoveAll(src)
	}

	// A dump of several files stays together, whole (PARAM.SFO, icons and
	// data files belong to it), in a folder of the game's name.
	if SystemByID(w.System).Folders {
		files = files[:0]

		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() &&
				!slices.Contains(releaseJunk, strings.ToLower(filepath.Ext(p))) {
				files = append(files, p)
			}

			return nil
		})
	}

	if SystemByID(w.System).Folders && len(files) > 1 {
		dest = filepath.Join(dest, gameFileName(g, w))
		if err := mkdir(dest); err != nil {
			return "", err
		}

		targets := make([]string, len(files))
		for fileIndex := range files {
			rel, err := filepath.Rel(src, files[fileIndex])
			if err != nil {
				return "", err
			}

			targets[fileIndex] = filepath.Join(dest, rel)
		}

		if err := noneExists(targets); err != nil {
			return "", err
		}

		items := files
		for itemIndex := range items {
			f := items[itemIndex]

			rel, err := filepath.Rel(src, f)
			if err != nil {
				return "", err
			}

			if err := mkdir(filepath.Dir(filepath.Join(dest, rel))); err != nil {
				return "", err
			}

			if err := place(f, filepath.Join(dest, rel)); err != nil {
				return "", err
			}
		}

		_ = os.RemoveAll(src)

		return dest, nil
	}

	targets := make([]string, len(files))
	for fileIndex := range files {
		name := filepath.Base(files[fileIndex])
		if len(files) == 1 {
			name = named(files[fileIndex])
		}

		targets[fileIndex] = filepath.Join(dest, name)
	}

	// Checked before the first move: a target that exists would otherwise
	// stop the import halfway, with the files moved so far out of the
	// download, so the next run can't find the release complete.
	if err := noneExists(targets); err != nil {
		return "", err
	}

	for fileIndex := range files {
		if err := place(files[fileIndex], targets[fileIndex]); err != nil {
			return "", err
		}
	}

	_ = os.RemoveAll(src)

	return dest, nil
}

// noneExists fails on the first target that exists already, or on two
// files of the download that would get the same name.
func noneExists(targets []string) error {
	seen := make(map[string]bool, len(targets))
	for targetIndex := range targets {
		t := targets[targetIndex]
		if seen[t] {
			return fmt.Errorf("two files would be moved to %s", t)
		}

		seen[t] = true

		if _, err := os.Stat(t); err == nil {
			return fmt.Errorf("%s exists already", t)
		}
	}

	return nil
}

// releaseJunk are the files of a release that aren't the game.
var releaseJunk = []string{".sfv", ".nzb", ".par2", ".srr", ".nfo"}

// moveFile moves a file, copying across file systems; an existing target
// is not overwritten.
func moveFile(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s exists already", dst)
	}

	if err := os.Rename(src, dst); err == nil {
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(logger.JoinStrings(dst, ".part"))
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(logger.JoinStrings(dst, ".part"))

		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	if err := os.Rename(logger.JoinStrings(dst, ".part"), dst); err != nil {
		return err
	}

	return os.Remove(src)
}

// zipFolder packs a folder (stored, games don't shrink much) into target.
func zipFolder(dir, target string) error {
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s exists already", target)
	}

	f, err := os.Create(logger.JoinStrings(target, ".part"))
	if err != nil {
		return err
	}

	zw := zip.NewWriter(f)

	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, _ := filepath.Rel(dir, p)

		w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Store})
		if err != nil {
			return err
		}

		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()

		_, err = io.Copy(w, in)

		return err
	})
	if err == nil {
		err = zw.Close()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		os.Remove(logger.JoinStrings(target, ".part"))

		return err
	}

	return os.Rename(logger.JoinStrings(target, ".part"), target)
}

// CollectionKnows reports for found games (Add Media's IGDB search) whether
// a group already has them on a system: a file of the game (by IGDB ID, or
// by title, as file names give it) or a wanted entry.
func CollectionKnows(
	group *string,
	system *string,
) func(igdbID uint, name string) (have, wanted bool) {
	type row struct {
		Title  string `db:"title"`
		IgdbID uint   `db:"igdb_id"`
	}

	haveIDs, haveTitles := make(map[uint]bool), make(map[string]bool)

	items := database.StructscanT[row](
		false,
		0,
		"select distinct title, igdb_id from games where media_group = ? collate nocase and system = ?",
		group,
		system,
	)
	for itemIndex := range items {
		r := items[itemIndex]
		if r.IgdbID > 0 {
			haveIDs[r.IgdbID] = true
		}

		haveTitles[matchKey(r.Title)] = true
	}

	wantedIDs, wantedTitles := make(map[uint]bool), make(map[string]bool)

	values := database.StructscanT[row](
		false,
		0,
		"select title, igdb_id from game_wanted where media_group = ? collate nocase and system = ?",
		group,
		system,
	)
	for valueIndex := range values {
		r := values[valueIndex]
		if r.IgdbID > 0 {
			wantedIDs[r.IgdbID] = true
		}

		wantedTitles[matchKey(r.Title)] = true
	}

	return func(igdbID uint, name string) (bool, bool) {
		key := matchKey(name)

		return (igdbID > 0 && haveIDs[igdbID]) ||
				haveTitles[key], (igdbID > 0 && wantedIDs[igdbID]) ||
				wantedTitles[key]
	}
}
