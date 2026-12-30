package importfeed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/anilist"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Comics are added like books: a comic (an issue, volume or collected
// edition) of a series, its series looked up on Comic Vine (comics, with a
// key) or AniList (manga). A file found by an import with add_found adds its
// comic by the series and number in its name, also when neither service
// knows the series (the name is enough to file it).

var errComicIgnored = errors.New("comic ignored")

// CheckaddComicEntry adds the comic to the list unless a sibling list of
// the group has it.
func CheckaddComicEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	id string,
) error {
	return checkaddMediaEntry(dbid, cfgp, cfgplist, id, mediaListEntrySpec{
		table:         "comics",
		idCol:         "dbcomic_id",
		ignoredErr:    errComicIgnored,
		fnLabel:       "CheckaddComicEntry",
		logItemType:   "Comic",
		itemInsertSQL: "Insert into comics (missing, listname, dbcomic_id, quality_profile) values (1, ?, ?, ?)",
		idFieldName:   "comic",
		cacheKey:      logger.CacheComic,
	})
}

// ComicSeries is what Comic Vine or AniList tell about a series.
type ComicSeries struct {
	Name, Kind, Publisher, Genres, Summary, Cover string
	Year, AgeMin                                  int
	ComicvineVolumeID, AnilistID                  string
	// Issues are the Comic Vine issues by number (comics.NormNumber): their id
	// and release date.
	Issues map[string]comicvine.Issue
}

// ComicVineIssues are the issues of a Comic Vine volume by number
// (comics.NormNumber), for ComicSeries.Issues.
func ComicVineIssues(issues []comicvine.Issue) map[string]comicvine.Issue {
	out := make(map[string]comicvine.Issue, len(issues))

	for issueIndex := range issues {
		i := issues[issueIndex]
		if n := comics.NormNumber(i.Number); n != "" {
			out[n] = i
		}
	}

	return out
}

// comicKey is a name for comparing: lower-case letters and digits, without
// a leading "the".
func comicKey(s string) string {
	var b strings.Builder

	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}

	return strings.TrimPrefix(b.String(), "the")
}

// comicFit rates a found name: 2 the same, 1 one contains the other, 0 not.
func comicFit(series, name string) int {
	a, b := comicKey(series), comicKey(name)

	switch {
	case a == "" || b == "":
		return 0
	case a == b:
		return 2
	case len(a) >= 4 && len(b) >= 4 && (strings.Contains(a, b) || strings.Contains(b, a)):
		return 1
	}

	return 0
}

// seriesCache keeps the lookups of a run: an import finds many issues of
// one series.
var seriesCache = struct {
	sync.Mutex
	m map[string]seriesCached
}{m: make(map[string]seriesCached)}

type seriesCached struct {
	s  *ComicSeries
	at time.Time
}

// LookupComicSeries asks Comic Vine (with a key) and AniList about a series;
// a series numbered like manga (by volume or chapter) asks AniList first. An
// issue-numbered series takes an AniList manga only of the same name and
// year: AniList knows no comics, only manga of the same name. nil: unknown.
func LookupComicSeries(
	ctx context.Context,
	name string,
	year int,
	manga bool,
) (*ComicSeries, error) {
	key := logger.JoinStrings(
		comicKey(name),
		"|",
		strconv.Itoa(year),
		"|",
		strconv.FormatBool(manga),
	)

	seriesCache.Lock()

	if c, ok := seriesCache.m[key]; ok && time.Since(c.at) < time.Hour {
		seriesCache.Unlock()

		return c.s, nil
	}

	seriesCache.Unlock()

	cvKey := ""
	if g := config.GetSettingsGeneral(); g != nil {
		cvKey = strings.TrimSpace(g.ComicVineKey)
	}

	sources := []func() (*ComicSeries, error){
		func() (*ComicSeries, error) { return seriesFromComicVine(ctx, cvKey, name, year) },
		func() (*ComicSeries, error) { return seriesFromAniList(ctx, name, year, manga) },
	}

	if manga {
		sources[0], sources[1] = sources[1], sources[0]
	}

	var found *ComicSeries

	for srcIndex := range sources {
		s, err := sources[srcIndex]()
		if err != nil {
			return nil, err
		}

		if s != nil {
			found = s

			break
		}
	}

	seriesCache.Lock()

	seriesCache.m[key] = seriesCached{s: found, at: time.Now()}
	seriesCache.Unlock()

	return found, nil
}

func seriesFromComicVine(ctx context.Context, apiKey, name string, year int) (*ComicSeries, error) {
	if apiKey == "" {
		return nil, nil
	}

	found, err := comicvine.SearchVolumes(ctx, apiKey, name)
	if err != nil {
		return nil, err
	}

	var (
		best  *comicvine.Volume
		score int
	)

	for foundIndex := range found {
		sc := comicFit(name, found[foundIndex].Name) * 10
		if sc > 0 && year > 0 && found[foundIndex].StartYear == year {
			sc += 5
		}

		if sc > score {
			best, score = &found[foundIndex], sc
		}
	}

	if best == nil {
		return nil, nil
	}

	return &ComicSeries{
		Name:              best.Name,
		Kind:              "comic",
		Publisher:         best.Publisher,
		Summary:           best.Summary,
		Cover:             best.Image,
		Year:              best.StartYear,
		AgeMin:            -1,
		ComicvineVolumeID: strconv.FormatUint(uint64(best.ID), 10),
	}, nil
}

func seriesFromAniList(
	ctx context.Context,
	name string,
	year int,
	manga bool,
) (*ComicSeries, error) {
	found, err := anilist.SearchManga(ctx, name)
	if err != nil {
		return nil, err
	}

	var (
		best  *anilist.Manga
		score int
	)

	for foundIndex := range found {
		sc := 0
		items := found[foundIndex].Titles

		for itemIndex := range items {
			t := items[itemIndex]

			sc = max(sc, comicFit(name, t)*10)
		}

		sameYear := year > 0 && found[foundIndex].StartYear == year
		if sc > 0 && sameYear {
			sc += 5
		}

		if !manga && (sc < 20 || !sameYear) {
			continue
		}

		if sc > score {
			best, score = &found[foundIndex], sc
		}
	}

	if best == nil {
		return nil, nil
	}

	age := -1
	if best.Adult {
		age = 18
	}

	title := name
	if len(best.Titles) > 0 {
		title = best.Titles[0]
	}

	return &ComicSeries{
		Name:      title,
		Kind:      "manga",
		Genres:    logger.JoinStringsSep(best.Genres, ", "),
		Summary:   best.Summary,
		Cover:     best.Cover,
		Year:      best.StartYear,
		AgeMin:    age,
		AnilistID: strconv.FormatUint(uint64(best.ID), 10),
	}, nil
}

// AddComic adds the comic of a series and number to the database (or finds
// it) and to the list listid; it returns the dbcomic id.
func AddComic(
	cfgp *config.MediaTypeConfig,
	listid int,
	seriesName string,
	n comics.Name,
	s *ComicSeries,
) (uint, error) {
	number := n.Number

	name := seriesName
	if s != nil && s.Name != "" {
		name = s.Name
	}

	slug := logger.StringToSlugCached(name)

	var issueID, released, volumeID string

	if s != nil {
		volumeID = s.ComicvineVolumeID

		if is, ok := s.Issues[number]; ok {
			issueID, released = comicIssueFields(is)
		}
	}

	id := database.FindDbcomicByComicvine(&issueID)
	if id == 0 {
		id = database.FindDbcomicUnit(&slug, &number, &n.Unit, &volumeID)
	}

	if id == 0 && name != seriesName {
		id = database.FindDbcomicUnit(
			new(logger.StringToSlugCached(seriesName)), &number, &n.Unit, &volumeID)
	}

	if id > 0 {
		setComicIssue(&id, &issueID, &released)
	}

	if id == 0 {
		c := database.Dbcomic{
			Title: comics.ComicTitle(
				name,
				number,
				n.Unit,
			),
			SeriesName: name,
			Number:     number,
			Unit:       n.Unit,
			Slug:       slug,
			AgeMin:     -1,
			Year:       uint16(max(n.Year, 0)), // a year
		}

		if s != nil {
			c.Kind, c.Publisher, c.Genres, c.Description, c.CoverURL = s.Kind, s.Publisher, s.Genres, s.Summary, s.Cover
			c.ComicvineVolumeID, c.AnilistID, c.AgeMin = s.ComicvineVolumeID, s.AnilistID, s.AgeMin

			if c.Year == 0 && s.Year > 0 {
				c.Year = uint16(s.Year) // a year
			}
		}

		res, err := database.ExecNid(
			`insert into dbcomics (title, series_name, number, unit, kind, comicvine_volume_id, anilist_id,
			description, publisher, genres, cover_url, age_min, year, slug, comicvine_id, publish_date)
			values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
			&c.Title,
			&c.SeriesName,
			&c.Number,
			&c.Unit,
			&c.Kind,
			&c.ComicvineVolumeID,
			&c.AnilistID,
			&c.Description,
			&c.Publisher,
			&c.Genres,
			&c.CoverURL,
			&c.AgeMin,
			&c.Year,
			&c.Slug,
			&issueID,
			&released,
		)
		if err != nil {
			return 0, err
		}

		id = logger.Int64ToUint(res)

		// The name of the file is a title of the comic too.
		if name != seriesName {
			alt := comics.ComicTitle(seriesName, number, n.Unit)
			addAlternateTitle(config.MediaTypeComic, &id, &alt)
		}

		database.RefreshCached(logger.CacheDBComic, false)
	}

	if listid < 0 || listid >= len(cfgp.Lists) {
		return id, nil
	}

	if err := CheckaddComicEntry(
		&id,
		cfgp,
		&cfgp.Lists[listid],
		number,
	); err != nil &&
		!errors.Is(err, errComicIgnored) {
		return id, err
	}

	return id, nil
}

// AddFoundComic adds the comic a file names (an import with add_found) to
// the list listid; 0 when the name has no series.
func AddFoundComic(
	ctx context.Context,
	file string,
	cfgp *config.MediaTypeConfig,
	listid int,
) uint {
	n := comics.ParseName(file)
	if n.Title == "" || listid < 0 {
		return 0
	}

	manga := n.Unit == "volume" || n.Unit == "chapter"

	s, err := LookupComicSeries(ctx, n.Title, n.Year, manga)
	if err != nil {
		logger.Logtype("warn", 1).Err(err).Str("series", n.Title).Msg("add found comic: lookup")
	}

	id, err := AddComic(cfgp, listid, n.Title, n, s)
	if err != nil {
		logger.Logtype("error", 1).Err(err).Str("file", file).Msg("add found comic")

		return 0
	}

	logger.Logtype("info", 0).Str("file", file).Uint("id", id).Msg("Added found comic")

	return id
}

// RefreshComics looks the series of comics up again (by their dbcomic
// ids) and stores what changed.
func RefreshComics(ctx context.Context, ids []uint) error {
	// The issues of the Comic Vine volumes, once a run.
	volumes := make(map[string]map[string]comicvine.Issue)

	var lastErr error

	for idIndex := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}

		var c database.Dbcomic

		if c.GetDbcomicByIDP(&ids[idIndex]) != nil {
			continue
		}

		s, err := LookupComicSeries(
			ctx,
			c.SeriesName,
			int(c.Year),
			c.Kind == "manga" || c.Unit == "volume" || c.Unit == "chapter",
		)
		if err != nil {
			// One failed lookup (rate limit) doesn't end the refresh of the rest.
			logger.Logtype("warn", 0).Err(err).Uint(logger.StrID, ids[idIndex]).Msg("Refresh comic")

			lastErr = err

			continue
		}

		// A name lookup can find another volume of the same name ("Batman"
		// 1940 for the 2011 one); its data isn't this comic's.
		if s == nil ||
			(c.ComicvineVolumeID != "" && s.ComicvineVolumeID != "" &&
				c.ComicvineVolumeID != s.ComicvineVolumeID) {
			continue
		}

		database.ExecN(
			`update dbcomics set kind = ?, publisher = case when ? <> '' then ? else publisher end,
			genres = case when ? <> '' then ? else genres end, description = case when ? <> '' then ? else description end,
			cover_url = case when ? <> '' then ? else cover_url end, comicvine_volume_id = ?, anilist_id = ?,
			age_min = case when ? >= 0 then ? else age_min end where id = ?`,
			&s.Kind,
			&s.Publisher,
			&s.Publisher,
			&s.Genres,
			&s.Genres,
			&s.Summary,
			&s.Summary,
			&s.Cover,
			&s.Cover,
			&s.ComicvineVolumeID,
			&s.AnilistID,
			&s.AgeMin,
			&s.AgeMin,
			&ids[idIndex],
		)

		if c.Unit == "issue" && (c.ComicvineID == "" || !c.PublishDate.Valid) {
			fillComicIssue(ctx, volumes, s.ComicvineVolumeID, &c)
		}
	}

	return lastErr
}

// fillComicIssue sets the Comic Vine id and release date of an issue that
// lacks them, from its volume's issues (cached in volumes).
func fillComicIssue(
	ctx context.Context,
	volumes map[string]map[string]comicvine.Issue,
	volume string,
	c *database.Dbcomic,
) {
	vol, err := strconv.ParseUint(volume, 10, 64)
	if err != nil || vol == 0 {
		return
	}

	issues, ok := volumes[volume]
	if !ok {
		key := ""
		if g := config.GetSettingsGeneral(); g != nil {
			key = strings.TrimSpace(g.ComicVineKey)
		}

		if key == "" {
			return
		}

		_, list, err := comicvine.GetVolume(ctx, key, uint(vol))
		if err != nil {
			logger.Logtype("warn", 1).Err(err).Str("volume", volume).Msg("comic vine issues")
		}

		issues = ComicVineIssues(list)
		volumes[volume] = issues
	}

	if is, ok := issues[c.Number]; ok {
		issueID, released := comicIssueFields(is)
		setComicIssue(&c.ID, &issueID, &released)
	}
}

// comicIssueFields are an issue's Comic Vine id and release date as stored
// ("" not known).
func comicIssueFields(is comicvine.Issue) (issueID, released string) {
	if is.ID > 0 {
		issueID = strconv.FormatUint(uint64(is.ID), 10)
	}

	if _, err := time.Parse(time.DateOnly, is.Date); err == nil {
		released = is.Date
	}

	return issueID, released
}

// setComicIssue fills the Comic Vine id and release date of a comic that
// lacks them.
func setComicIssue(id *uint, issueID, released *string) {
	if *issueID == "" && *released == "" {
		return
	}

	database.ExecN(
		"UPDATE dbcomics SET comicvine_id = CASE WHEN COALESCE(comicvine_id, '') = '' THEN ? ELSE comicvine_id END, "+
			"publish_date = COALESCE(publish_date, NULLIF(?, '')) WHERE id = ?",
		issueID,
		released,
		id,
	)
}

// ComicSeriesResult is a series found for Add Media, with its issue count
// (Comic Vine; 0 not known).
type ComicSeriesResult struct {
	ComicSeries

	Issues int
}

// SearchComicSeries searches Comic Vine (with a key) and AniList for series
// of a name, the comics first.
func SearchComicSeries(ctx context.Context, name string) ([]ComicSeriesResult, error) {
	var out []ComicSeriesResult

	if g := config.GetSettingsGeneral(); g != nil && strings.TrimSpace(g.ComicVineKey) != "" {
		vols, err := comicvine.SearchVolumes(ctx, strings.TrimSpace(g.ComicVineKey), name)
		if err != nil {
			return nil, err
		}

		for volIndex := range vols {
			v := vols[volIndex]

			out = append(out, ComicSeriesResult{ComicSeries: ComicSeries{
				Name:              v.Name,
				Kind:              "comic",
				Publisher:         v.Publisher,
				Summary:           v.Summary,
				Cover:             v.Image,
				Year:              v.StartYear,
				AgeMin:            -1,
				ComicvineVolumeID: strconv.FormatUint(uint64(v.ID), 10),
			}, Issues: v.Issues})
		}
	}

	mangas, err := anilist.SearchManga(ctx, name)
	if err != nil {
		return out, err
	}

	for mangaIndex := range mangas {
		m := mangas[mangaIndex]
		age := -1

		if m.Adult {
			age = 18
		}

		title := name
		if len(m.Titles) > 0 {
			title = m.Titles[0]
		}

		out = append(out, ComicSeriesResult{ComicSeries: ComicSeries{
			Name:      title,
			Kind:      "manga",
			Genres:    logger.JoinStringsSep(m.Genres, ", "),
			Summary:   m.Summary,
			Cover:     m.Cover,
			Year:      m.StartYear,
			AgeMin:    age,
			AnilistID: strconv.FormatUint(uint64(m.ID), 10),
		}})
	}

	return out, nil
}

// ComicWant is a series of a list with the numbers wanted of it.
type ComicWant struct {
	Series  ComicSeries
	Numbers []float64
	Unit    string // issue, volume, chapter
}

// ImportComicWant adds the wanted comics of a series to the list listid;
// it returns how many it added (or found).
func ImportComicWant(cfgp *config.MediaTypeConfig, listid int, w *ComicWant) (int, error) {
	n := 0

	for _, num := range w.Numbers {
		if _, err := AddComic(
			cfgp,
			listid,
			w.Series.Name,
			comics.Name{Title: w.Series.Name, Number: comics.Number(num), Unit: w.Unit},
			&w.Series,
		); err != nil {
			return n, err
		}

		n++
	}

	return n, nil
}

// ComicWantsFromConfig reads a comicconfig list file (manual config
// [[config]] entries: name, numbers, unit, kind, year) and looks its series
// up.
func ComicWantsFromConfig(ctx context.Context, path string) ([]ComicWant, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	f, err := config.DecodeManualConfig(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	out := make([]ComicWant, 0, len(f.Config))

	for configIndex := range f.Config {
		c := &f.Config[configIndex]
		if strings.TrimSpace(c.Name) == "" || c.DontSearch {
			continue
		}

		unit := c.ComicUnit
		if unit != "volume" && unit != "chapter" {
			unit = "issue"
		}

		s, err := LookupComicSeries(
			ctx,
			c.Name,
			c.ComicYear,
			c.ComicKind == "manga" || unit != "issue",
		)
		if err != nil {
			return out, err
		}

		if s == nil {
			s = &ComicSeries{Name: c.Name, Kind: c.ComicKind, Year: c.ComicYear, AgeMin: -1}
		}

		out = append(
			out,
			ComicWant{Series: *s, Numbers: comics.ParseNumbers(c.ComicNumbers), Unit: unit},
		)
	}

	return out, nil
}

// ComicWantsFromAniList are the manga an AniList user reads, plans or
// rereads: all their volumes, or (still running) up to the next one.
func ComicWantsFromAniList(ctx context.Context, user string) ([]ComicWant, error) {
	list, err := anilist.UserMangaList(ctx, user)
	if err != nil {
		return nil, err
	}

	out := make([]ComicWant, 0, len(list))

	for listIndex := range list {
		m := list[listIndex]
		last := m.Volumes

		if last <= 0 {
			last = max(m.ReadVolumes+1, 1)
		}

		nums := make([]float64, 0, last)
		for v := 1; v <= last && v <= 500; v++ {
			nums = append(nums, float64(v))
		}

		age := -1
		if m.Adult {
			age = 18
		}

		title := ""
		if len(m.Titles) > 0 {
			title = m.Titles[0]
		}

		out = append(out, ComicWant{Series: ComicSeries{
			Name:      title,
			Kind:      "manga",
			Genres:    logger.JoinStringsSep(m.Genres, ", "),
			Summary:   m.Summary,
			Cover:     m.Cover,
			Year:      m.StartYear,
			AgeMin:    age,
			AnilistID: strconv.FormatUint(uint64(m.ID), 10),
		}, Numbers: nums, Unit: "volume"})
	}

	return out, nil
}

// ComicWantsFromComicVine are the issues of Comic Vine volumes (series).
func ComicWantsFromComicVine(ctx context.Context, key string, ids []uint) ([]ComicWant, error) {
	out := make([]ComicWant, 0, len(ids))

	for idIndex := range ids {
		v, issues, err := comicvine.GetVolume(ctx, key, ids[idIndex])
		if err != nil {
			return out, err
		}

		nums := make([]float64, 0, len(issues))
		for issueIndex := range issues {
			i := issues[issueIndex]
			if f, err := strconv.ParseFloat(i.Number, 64); err == nil && f >= 0 {
				nums = append(nums, f)
			}
		}

		out = append(out, ComicWant{Series: ComicSeries{
			Name: v.Name, Kind: "comic", Publisher: v.Publisher, Summary: v.Summary, Cover: v.Image,
			Year: v.StartYear, AgeMin: -1, ComicvineVolumeID: strconv.FormatUint(uint64(v.ID), 10),
			Issues: ComicVineIssues(issues),
		}, Numbers: nums, Unit: "issue"})
	}

	return out, nil
}
