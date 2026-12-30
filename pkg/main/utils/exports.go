package utils

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Exports ([[export]]): the movies or series of a source (the database,
// media lists, the source of a [[lists]] entry, a playlist) written to a
// target (a TMDB, Trakt, Plex or Jellyfin list of a [[lists]] entry, a
// file, a Plex or Jellyfin playlist). Titles are keyed by IMDb ID (movies)
// and "tvdb:N" (series). The job RunExports runs the exports whose interval
// is over; the last run of each is kept in config/exports_state.json.

// ExportsJob is the job that runs the due exports.
const ExportsJob = "RunExports"

// exportsStateFile keeps the exports' last runs.
var exportsStateFile = "./config/exports_state.json"

// exportTitle is a title of an export's source.
type exportTitle struct {
	Key    string // tt..., tvdb:N, album:N or audiobook:N
	ImdbID string
	TvdbID int
	TmdbID int
	Title  string
	Year   int
	// EntryID is the list entry (albums.id, audiobooks.id) of a database
	// title of music and audiobooks; Group its artist or author.
	EntryID uint
	Group   string
	// DbID is the metadata row (dbmovies.id, dbseries.id) of a database
	// title: playlists find the files by it, also of titles without IDs.
	DbID uint
}

// ExportResult is what a run of an export did.
type ExportResult struct {
	Time     time.Time `json:"time"`
	Source   int       `json:"source"`   // titles of the source
	Added    int       `json:"added"`    // added to the target
	Removed  int       `json:"removed"`  // removed from the target (sync)
	NotFound int       `json:"notfound"` // the target doesn't know them (servers, TMDB)
	Error    string    `json:"error,omitempty"`
}

var (
	exportsMu     sync.Mutex // the state file
	exportRunning sync.Map   // export name -> true while it runs
)

func init() {
	RegisterGlobalJob(ExportsJob, RunDueExports)
}

// ExportStates are the exports' last runs by name.
func ExportStates() map[string]ExportResult {
	exportsMu.Lock()
	defer exportsMu.Unlock()

	return readExportStates()
}

func readExportStates() map[string]ExportResult {
	out := make(map[string]ExportResult)

	if b, err := os.ReadFile(exportsStateFile); err == nil {
		_ = json.Unmarshal(b, &out)
	}

	return out
}

func saveExportState(name string, r ExportResult) {
	exportsMu.Lock()
	defer exportsMu.Unlock()

	states := readExportStates()

	states[name] = r

	if b, err := json.MarshalIndent(states, "", "  "); err == nil {
		_ = os.WriteFile(exportsStateFile, b, 0o600)
	}
}

// ExportInterval parses an export's interval (30m, 12h, 1d); 0 when none.
func ExportInterval(v string) time.Duration {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return 0
	}

	if n, err := strconv.Atoi(strings.TrimSuffix(v, "d")); err == nil && strings.HasSuffix(v, "d") {
		return time.Duration(n) * 24 * time.Hour
	}

	d, err := time.ParseDuration(v)
	if err != nil || d < time.Minute {
		return 0
	}

	return d
}

// ExportsScheduled reports whether an export runs on an interval (the job
// is scheduled then).
func ExportsScheduled() bool {
	items := config.GetSettingsExportAll()
	for itemIndex := range items {
		e := items[itemIndex]
		if e.Enabled && ExportInterval(e.Interval) > 0 {
			return true
		}
	}

	return false
}

// RunDueExports runs the enabled exports whose interval is over.
func RunDueExports(ctx context.Context) error {
	states := ExportStates()

	items := config.GetSettingsExportAll()
	for itemIndex := range items {
		e := items[itemIndex]
		iv := ExportInterval(e.Interval)

		if !e.Enabled || iv == 0 || time.Since(states[e.Name].Time) < iv {
			continue
		}

		if _, err := RunExport(ctx, &e); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("export", e.Name).Msg("export failed")
		}
	}

	return nil
}

// FindExport returns the export with the name.
func FindExport(name string) *config.ExportConfig {
	items := config.GetSettingsExportAll()
	for itemIndex := range items {
		e := items[itemIndex]
		if strings.EqualFold(e.Name, name) {
			return &e
		}
	}

	return nil
}

var errExportRunning = errors.New("the export is running already")

// RunExport runs an export and records the result.
func RunExport(ctx context.Context, e *config.ExportConfig) (ExportResult, error) {
	if _, busy := exportRunning.LoadOrStore(strings.ToLower(e.Name), true); busy {
		return ExportResult{}, errExportRunning
	}

	defer exportRunning.Delete(strings.ToLower(e.Name))

	r := ExportResult{Time: time.Now()}

	titles, err := exportSource(ctx, e)
	if err == nil {
		r.Source = len(titles)
		err = exportTarget(ctx, e, titles, &r)
	}

	if err != nil {
		r.Error = err.Error()
	}

	saveExportState(e.Name, r)

	logger.Logtype("info", 0).Str("export", e.Name).Int("source", r.Source).Int("added", r.Added).
		Int("removed", r.Removed).Int("notfound", r.NotFound).Str("error", r.Error).Msg("export")

	return r, err
}

// ---- sources ----

// exportKind describes a media type of the database sources: its tables
// and the columns the filters read (on the list entry e and its metadata
// row d).
type exportKind struct {
	mediaType uint
	entries   string // list entries e
	dbJoin    string // join of the metadata row d
	title     string
	year      string
	genre     string // "" without genres
	// rating and siteRating are the rating columns of filter_rating ("" none;
	// siteRating for filter_rating_by = site).
	rating, siteRating string
	libType            string // the Library type (mediatype.PeopleCond)
	files              string // files table f
	filesFK            string // its column of e.id
	playKind           string // play_history kind of the files
	missing            string // condition "missing"
	group              string // artist or author ("" none)
	cols               string // imdb_id, tvdb_id, tmdb_id
	need               string // condition of the titles of targets that match by ID (exportNeedsIDs)
}

// exportNeedsIDs reports whether the target matches the titles by their
// IMDb or TVDB ID. The playlists take the files of every title, also of
// series and movies without one (scraped sites).
func exportNeedsIDs(target string) bool {
	return target != "m3u" && target != "pls"
}

var exportKinds = map[string]exportKind{
	"movie": {
		mediaType: config.MediaTypeMovie,
		entries:   "movies",
		dbJoin:    "dbmovies d ON d.id = e.dbmovie_id",
		title:     "d.title",
		year:      "COALESCE(d.year, 0)",
		genre:     "d.genres",
		rating:    "d.vote_average",
		libType:   "movie",
		files:     "movie_files",
		filesFK:   "movie_id",
		playKind:  "movie",
		missing:   "e.missing = 1",
		cols:      "d.imdb_id AS imdb_id, 0 AS tvdb_id, COALESCE(d.moviedb_id, 0) AS tmdb_id",
		need:      "d.imdb_id LIKE 'tt%'",
	},
	"series": {
		mediaType:  config.MediaTypeSeries,
		entries:    "series",
		dbJoin:     "dbseries d ON d.id = e.dbserie_id",
		title:      "d.seriename",
		year:       "CAST(COALESCE(substr(d.firstaired, 1, 4), '0') AS INTEGER)",
		genre:      "d.genre",
		rating:     "d.rating",
		siteRating: "d.siterating",
		libType:    "series",
		files:      "serie_episode_files",
		filesFK:    "serie_id",
		playKind:   "episode",
		missing:    "EXISTS (SELECT 1 FROM serie_episodes se WHERE se.serie_id = e.id AND se.missing = 1)",
		cols:       "COALESCE(d.imdb_id, '') AS imdb_id, d.thetvdb_id AS tvdb_id, 0 AS tmdb_id",
		need:       "d.thetvdb_id > 0",
	},
	"music": {
		mediaType: config.MediaTypeMusic,
		entries:   "albums",
		dbJoin:    "dbalbums d ON d.id = e.dbalbum_id",
		title:     "d.title",
		year:      "COALESCE(d.year, 0)",
		genre:     "d.genres",
		libType:   "album",
		files:     "album_files",
		filesFK:   "album_id",
		playKind:  "track",
		missing:   "e.missing = 1",
		group: "(SELECT ar.name FROM dbalbum_artists aa INNER JOIN dbartists ar ON ar.id = aa.dbartist_id " +
			"WHERE aa.dbalbum_id = d.id ORDER BY aa.position LIMIT 1)",
		cols: "'' AS imdb_id, 0 AS tvdb_id, 0 AS tmdb_id",
		need: "1 = 1",
	},
	"audiobook": {
		mediaType: config.MediaTypeAudiobook,
		entries:   "audiobooks",
		dbJoin:    "dbaudiobooks d ON d.id = e.dbaudiobook_id",
		title:     "d.title",
		year:      "COALESCE(d.year, 0)",
		rating:    "d.average_rating",
		libType:   "audiobook",
		files:     "audiobook_files",
		filesFK:   "audiobook_id",
		playKind:  "audiobook",
		missing:   "e.missing = 1",
		group: "(SELECT au.name FROM dbaudiobook_authors ba INNER JOIN dbauthors au ON au.id = ba.dbauthor_id " +
			"WHERE ba.dbaudiobook_id = d.id ORDER BY ba.position LIMIT 1)",
		cols: "'' AS imdb_id, 0 AS tvdb_id, 0 AS tmdb_id",
		need: "1 = 1",
	},
}

// exportGroupLists are the list names of the media groups of the export's
// media type (groups: only these; empty: all).
func exportGroupLists(mediaType string, groups []string) []string {
	var out []string

	k := exportKinds[mediaType]

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		if cfgp.IsType != k.mediaType ||
			(len(groups) > 0 && !logger.SlicesContainsI(groups, cfgp.NamePrefix)) {
			return nil
		}

		for listIndex := range cfgp.Lists {
			out = append(out, cfgp.Lists[listIndex].Name)
		}

		return nil
	})

	return out
}

type exportRow struct {
	ImdbID  string `db:"imdb_id"`
	TvdbID  int    `db:"tvdb_id"`
	TmdbID  int    `db:"tmdb_id"`
	Title   string `db:"title"`
	Year    int    `db:"year"`
	EntryID uint   `db:"entry_id"`
	Group   string `db:"grp"`
	DbID    uint   `db:"db_id"`
}

// exportFilterSQL is the condition of the export's filters (source_filter,
// filter_*) on the entry e and its metadata row d, with its arguments.
func exportFilterSQL(e *config.ExportConfig, k exportKind) (string, []any) {
	var (
		cond strings.Builder
		args []any
	)

	anyOf := func(parts []string) {
		if len(parts) > 0 {
			cond.WriteString(
				logger.JoinStrings(" AND (", logger.JoinStringsSep(parts, " OR "), ")"),
			)
		}
	}

	switch e.SourceFilter {
	case "downloaded":
		cond.WriteString(
			logger.JoinStrings(
				" AND EXISTS (SELECT 1 FROM ",
				k.files,
				" f WHERE f.",
				k.filesFK,
				" = e.id)",
			),
		)

	case "missing":
		cond.WriteString(logger.JoinStrings(" AND ", k.missing))
	}

	if k.genre != "" {
		var parts []string

		items := e.FilterGenres
		for itemIndex := range items {
			g := items[itemIndex]
			if g = strings.TrimSpace(g); g != "" {
				parts = append(
					parts,
					logger.JoinStrings(
						"(',' || replace(COALESCE(",
						k.genre,
						", ''), ', ', ',') || ',') LIKE ?",
					),
				)
				args = append(args, logger.JoinStrings("%,", g, ",%"))
			}
		}

		anyOf(parts)
	}

	fList := []func() (string, []any){
		func() (string, []any) { return mediatype.YearsFilter(k.year, e.FilterYears) },
		func() (string, []any) { return mediatype.FoldersFilter(k.files, k.filesFK, "e.id", e.FilterFolders) },
		func() (string, []any) { return mediatype.PeopleFilter(k.libType, "d.id", e.FilterPeople) },
	}
	for fIndex := range fList {
		c, a := fList[fIndex]()
		cond.WriteString(c)

		args = append(args, a...)
	}

	if from, to, ok := config.ExportRatingRange(e.FilterRating); ok && k.rating != "" {
		col := k.rating
		if e.FilterRatingBy == "site" && k.siteRating != "" {
			col = k.siteRating
		}

		// Ratings kept as text may have a decimal comma; 0 or empty is unrated.
		num := logger.JoinStrings("CAST(REPLACE(NULLIF(", col, ", ''), ',', '.') AS REAL)")
		cond.WriteString(logger.JoinStrings(" AND ", num, " > 0"))

		if from > 0 {
			cond.WriteString(logger.JoinStrings(" AND ", num, " >= ?"))

			args = append(args, from)
		}

		if to > 0 {
			cond.WriteString(logger.JoinStrings(" AND ", num, " <= ?"))

			args = append(args, to)
		}
	}

	if e.FilterWatched == "watched" || e.FilterWatched == "unwatched" {
		user := cmp.Or(strings.TrimSpace(e.FilterAccount), "admin")
		watched := logger.JoinStrings(
			"(EXISTS (SELECT 1 FROM ",
			k.files,
			" wf WHERE wf.",
			k.filesFK,
			" = e.id) AND NOT EXISTS (SELECT 1 FROM ",
			k.files,
			" wf WHERE wf.",
			k.filesFK,
			" = e.id AND NOT EXISTS (SELECT 1 FROM play_history wh WHERE "+"wh.username = ? COLLATE NOCASE AND wh.kind = ? AND wh.file_id = wf.id AND wh.completion >= ",
			strconv.FormatFloat(
				database.Watched,
				'f',
				2,
				64,
			),
			")))",
		)

		if e.FilterWatched == "unwatched" {
			watched = logger.JoinStrings("NOT ", watched)
		}

		cond.WriteString(logger.JoinStrings(" AND ", watched))

		args = append(args, user, k.playKind)
	}

	return cond.String(), args
}

// exportDBTitles are the titles of the lists, narrowed by the filters.
func exportDBTitles(e *config.ExportConfig, lists []string) []exportTitle {
	k, ok := exportKinds[e.MediaType]
	if !ok || len(lists) == 0 {
		return nil
	}

	in := logger.JoinStrings("IN (?", strings.Repeat(", ?", len(lists)-1), ")")
	args := make([]any, 0, len(lists)+8)

	for listIndex := range lists {
		l := lists[listIndex]

		args = append(args, l)
	}

	cond, condArgs := exportFilterSQL(e, k)

	args = append(args, condArgs...)

	group := "''"
	if k.group != "" {
		group = logger.JoinStrings("COALESCE(", k.group, ", '')")
	}

	need := logger.JoinStrings(" AND ", k.need)
	if !exportNeedsIDs(e.Target) {
		need = ""
	}

	query := logger.JoinStrings(
		"SELECT ",
		k.cols,
		", ",
		k.title,
		" AS title, ",
		k.year,
		" AS year, MIN(e.id) AS entry_id, ",
		group,
		" AS grp, d.id AS db_id ",
		"FROM ",
		k.entries,
		" e INNER JOIN ",
		k.dbJoin,
		" WHERE e.listname COLLATE NOCASE ",
		in,
		need,
		cond,
		" GROUP BY d.id ORDER BY ",
		map[bool]string{true: "grp, ", false: ""}[k.group != ""],
		k.title,
	)

	rows := database.StructscanT[exportRow](false, 256, query, args...)

	out := make([]exportTitle, 0, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]
		t := exportTitleOf(e.MediaType == "series", r)

		if e.MediaType == "music" || e.MediaType == "audiobook" {
			t.Key = logger.JoinStrings(
				map[string]string{"music": "album:", "audiobook": "audiobook:"}[e.MediaType],
				strconv.FormatUint(
					uint64(r.EntryID),
					10,
				),
			)
			t.EntryID, t.Group = r.EntryID, r.Group
		}

		out = append(out, t)
	}

	return out
}

func exportTitleOf(series bool, r exportRow) exportTitle {
	t := exportTitle{
		ImdbID: r.ImdbID,
		TvdbID: r.TvdbID,
		TmdbID: r.TmdbID,
		Title:  r.Title,
		Year:   r.Year,
		Key:    r.ImdbID,
		DbID:   r.DbID,
	}

	switch {
	case series && r.TvdbID > 0:
		t.Key = logger.JoinStrings("tvdb:", strconv.Itoa(r.TvdbID))
	case series:
		t.Key = logger.JoinStrings("dbserie:", strconv.FormatUint(uint64(r.DbID), 10))
	case r.ImdbID == "":
		t.Key = logger.JoinStrings("dbmovie:", strconv.FormatUint(uint64(r.DbID), 10))
	}

	return t
}

// exportMovieByImdb describes a movie of a list source: from the database,
// else the IMDb database.
func exportMovieByImdb(imdb *string) exportTitle {
	if r, _ := database.Structscan[exportRow](
		"SELECT imdb_id, 0 AS tvdb_id, COALESCE(moviedb_id, 0) AS tmdb_id, title, "+
			"COALESCE(year, 0) AS year FROM dbmovies WHERE imdb_id = ?",
		false,
		imdb,
	); r != nil &&
		r.ImdbID != "" {
		return exportTitleOf(false, *r)
	}

	t := exportTitle{Key: *imdb, ImdbID: *imdb, Title: *imdb}

	if database.Getdb(true) != nil {
		if r, _ := database.Structscan[exportRow](
			"SELECT tconst AS imdb_id, 0 AS tvdb_id, 0 AS tmdb_id, primary_title AS title, "+
				"COALESCE(start_year, 0) AS year FROM imdb_titles WHERE tconst = ?",
			true,
			imdb,
		); r != nil &&
			r.Title != "" {
			t.Title, t.Year = r.Title, r.Year
		}
	}

	return t
}

// exportSeriesByTvdb describes a series of a list source.
func exportSeriesByTvdb(tvdb *int, name string) exportTitle {
	if r, _ := database.Structscan[exportRow](
		"SELECT COALESCE(imdb_id, '') AS imdb_id, thetvdb_id AS tvdb_id, 0 AS tmdb_id, seriename AS title, "+
			"CAST(COALESCE(substr(firstaired, 1, 4), '0') AS INTEGER) AS year FROM dbseries WHERE thetvdb_id = ?",
		false,
		tvdb,
	); r != nil &&
		r.TvdbID != 0 {
		return exportTitleOf(true, *r)
	}

	return exportTitle{
		Key:    logger.JoinStrings("tvdb:", strconv.Itoa(*tvdb)),
		TvdbID: *tvdb,
		Title:  name,
	}
}

// exportListSource reads the source of a [[lists]] entry.
func exportListSource(
	ctx context.Context,
	e *config.ExportConfig,
	series bool,
) ([]exportTitle, error) {
	var cfgList *config.ListsConfig

	items := config.GetSettingsListAll()
	for itemIndex := range items {
		l := items[itemIndex]
		if strings.EqualFold(l.Name, e.SourceList) {
			cfgList = &l
			break
		}
	}

	if cfgList == nil {
		return nil, fmt.Errorf("source_list %q is not configured", e.SourceList)
	}

	// Feeds needs a media group of the type to read for.
	var cfgp *config.MediaTypeConfig

	config.RangeSettingsMediaBreak(func(_ string, m *config.MediaTypeConfig) bool {
		if (series && m.IsType == config.MediaTypeSeries) ||
			(!series && m.IsType == config.MediaTypeMovie) {
			cfgp = m
			return true
		}

		return false
	})

	if cfgp == nil {
		return nil, errors.New("the list source needs a media group of the media type")
	}

	list := &config.MediaListsConfig{
		Name:    logger.JoinStrings("export ", e.Name),
		Enabled: true,
		CfgList: cfgList,
	}

	feed, err := Feeds(ctx, cfgp, list, true)
	if feed != nil {
		defer func() {
			feed.requeueIRC(false)
			plfeeds.Put(feed)
		}()
	}

	if err != nil {
		return nil, err
	}

	var out []exportTitle

	seen := make(map[string]bool)

	if series {
		values := feed.Series
		for valueIndex := range values {
			s := values[valueIndex]
			if s.TvdbID > 0 && !seen[logger.JoinStrings("tvdb:", strconv.Itoa(s.TvdbID))] {
				seen[logger.JoinStrings("tvdb:", strconv.Itoa(s.TvdbID))] = true
				out = append(out, exportSeriesByTvdb(&s.TvdbID, s.Name))
			}
		}
	} else {
		imdbs := feed.Movies
		for imdbIndex := range imdbs {
			imdb := imdbs[imdbIndex]
			if strings.HasPrefix(imdb, "tt") && !seen[imdb] {
				seen[imdb] = true
				out = append(out, exportMovieByImdb(&imdb))
			}
		}
	}

	return out, nil
}

// exportPlaylistSource takes a playlist's movies or series (episodes count
// as their series).
func exportPlaylistSource(e *config.ExportConfig, series bool) ([]exportTitle, error) {
	owner, name, _ := strings.Cut(e.SourcePlaylist, "/")

	id := database.Getdatarow[uint](
		false,
		"SELECT id FROM playlists WHERE username = ? COLLATE NOCASE AND name = ? COLLATE NOCASE",
		&owner,
		&name,
	)
	if id == 0 {
		return nil, fmt.Errorf("no playlist %q", e.SourcePlaylist)
	}

	var query string

	if series {
		query = "SELECT COALESCE(d.imdb_id, '') AS imdb_id, d.thetvdb_id AS tvdb_id, 0 AS tmdb_id, d.seriename AS title, " +
			"CAST(COALESCE(substr(d.firstaired, 1, 4), '0') AS INTEGER) AS year FROM playlist_items i " +
			"INNER JOIN series e ON e.id = i.entry_id INNER JOIN dbseries d ON d.id = e.dbserie_id " +
			"WHERE i.playlist_id = ? AND i.kind IN ('series', 'episode') AND d.thetvdb_id > 0 GROUP BY d.id ORDER BY MIN(i.position)"
	} else {
		query = "SELECT d.imdb_id, 0 AS tvdb_id, COALESCE(d.moviedb_id, 0) AS tmdb_id, d.title, COALESCE(d.year, 0) AS year " +
			"FROM playlist_items i INNER JOIN movies e ON e.id = i.entry_id INNER JOIN dbmovies d ON d.id = e.dbmovie_id " +
			"WHERE i.playlist_id = ? AND i.kind = 'movie' AND d.imdb_id LIKE 'tt%' GROUP BY d.id ORDER BY MIN(i.position)"
	}

	rows := database.StructscanT[exportRow](false, 64, query, &id)

	out := make([]exportTitle, 0, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]

		out = append(out, exportTitleOf(series, r))
	}

	return out, nil
}

// exportSource reads the export's source.
func exportSource(ctx context.Context, e *config.ExportConfig) ([]exportTitle, error) {
	series := e.MediaType == "series"

	switch e.Source {
	case "database":
		return exportDBTitles(e, exportGroupLists(e.MediaType, e.SourceGroups)), nil
	case "media_lists":
		return exportDBTitles(e, e.SourceLists), nil
	case "list":
		return exportListSource(ctx, e, series)
	case "playlist":
		return exportPlaylistSource(e, series)
	}

	return nil, fmt.Errorf("unknown source %q", e.Source)
}

// ---- targets ----

func exportTarget(
	ctx context.Context,
	e *config.ExportConfig,
	titles []exportTitle,
	r *ExportResult,
) error {
	series := e.MediaType == "series"
	syncMode := e.Mode == "sync"

	switch e.Target {
	case "csv", "json", "letterboxd":
		// A file holds all of them: each run writes them all.
		if err := exportFile(e, titles); err != nil {
			return err
		}

		r.Added = len(titles)

		return nil

	case "m3u", "pls":
		entries, err := exportMediaFiles(e, titles)
		if err != nil {
			return err
		}

		if err := writeExportPlaylist(e, entries); err != nil {
			return err
		}

		r.Added = len(entries)

		return nil

	case "plex_playlist":
		return exportPlexPlaylist(ctx, e, titles, series, syncMode, r)
	case "jellyfin_playlist", "emby_playlist":
		return exportJellyfinPlaylist(ctx, e, titles, series, syncMode, r)
	case "list":
		var cfgList *config.ListsConfig

		items := config.GetSettingsListAll()
		for itemIndex := range items {
			l := items[itemIndex]
			if strings.EqualFold(l.Name, e.TargetList) {
				cfgList = &l
				break
			}
		}

		if cfgList == nil {
			return fmt.Errorf("target_list %q is not configured", e.TargetList)
		}

		switch cfgList.ListType {
		case "tmdblist", "tmdbshowlist":
			return exportToTMDB(ctx, cfgList, titles, series, syncMode, r)
		case "traktpublicmovielist", "traktpublicshowlist":
			return exportToTrakt(ctx, cfgList, titles, series, syncMode, r)
		case "plexwatchlist":
			return exportToPlexWatchlist(ctx, cfgList, titles, series, syncMode, r)
		case "jellyfinwatchlist", "embywatchlist":
			return exportToJellyfinFavorites(ctx, cfgList, titles, series, syncMode, r)
		}

		return fmt.Errorf("lists of type %q can't be written", cfgList.ListType)
	}

	return fmt.Errorf("unknown target %q", e.Target)
}

// exportFile writes the titles to the target file (replacing it).
func exportFile(e *config.ExportConfig, titles []exportTitle) error {
	if e.TargetFile == "" {
		return errors.New("no target_file")
	}

	if err := os.MkdirAll(filepath.Dir(e.TargetFile), 0o755); err != nil {
		return err
	}

	tmp := logger.JoinStrings(e.TargetFile, ".tmp")

	f, err := os.Create(tmp)
	if err != nil {
		return err
	}

	switch e.Target {
	case "json":
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")

		type item struct {
			ImdbID string `json:"imdb_id,omitempty"`
			TvdbID int    `json:"tvdb_id,omitempty"`
			TmdbID int    `json:"tmdb_id,omitempty"`
			Title  string `json:"title"`
			Year   int    `json:"year,omitempty"`
			// Artist (music) or author (audiobooks).
			Artist string `json:"artist,omitempty"`
			Author string `json:"author,omitempty"`
		}

		items := make([]item, 0, len(titles))
		for titleIndex4 := range titles {
			t := titles[titleIndex4]
			it := item{
				ImdbID: t.ImdbID,
				TvdbID: t.TvdbID,
				TmdbID: t.TmdbID,
				Title:  t.Title,
				Year:   t.Year,
			}

			switch e.MediaType {
			case "music":
				it.Artist = t.Group
			case "audiobook":
				it.Author = t.Group
			}

			items = append(items, it)
		}

		err = enc.Encode(items)

	default:
		w := csv.NewWriter(f)

		if e.Target == "letterboxd" {
			// Letterboxd's import: imdbID, Title, Year.
			_ = w.Write([]string{"imdbID", "Title", "Year"})

			for titleIndex := range titles {
				t := titles[titleIndex]

				_ = w.Write([]string{t.ImdbID, t.Title, exportYear(t.Year)})
			}
		} else if who := map[string]string{"music": "artist", "audiobook": "author"}[e.MediaType]; who != "" {
			_ = w.Write([]string{who, "title", "year"})

			for titleIndex2 := range titles {
				t := titles[titleIndex2]

				_ = w.Write([]string{t.Group, t.Title, exportYear(t.Year)})
			}
		} else {
			_ = w.Write([]string{"imdb_id", "tvdb_id", "title", "year"})

			for titleIndex3 := range titles {
				t := titles[titleIndex3]
				tvdb := ""

				if t.TvdbID > 0 {
					tvdb = strconv.Itoa(t.TvdbID)
				}

				_ = w.Write([]string{t.ImdbID, tvdb, t.Title, exportYear(t.Year)})
			}
		}

		w.Flush()

		err = w.Error()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		_ = os.Remove(tmp)
		return err
	}

	return os.Rename(tmp, e.TargetFile)
}

func exportYear(y int) string {
	if y <= 0 {
		return ""
	}

	return strconv.Itoa(y)
}

// exportKeys are the source's keys as a set.
func exportKeys(titles []exportTitle) map[string]bool {
	out := make(map[string]bool, len(titles))
	for titleIndex := range titles {
		t := titles[titleIndex]

		out[t.Key] = true
	}

	return out
}

// exportToTMDB writes a TMDB list (the entry's first tmdb_list) as the
// authorized TMDB account.
func exportToTMDB(
	ctx context.Context,
	cfgList *config.ListsConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	if len(cfgList.TmdbList) == 0 {
		return errors.New("the target list has no tmdb_list")
	}

	p := providers.GetTMDB()
	if p == nil {
		return errors.New("TMDB isn't set up")
	}

	token := providers.GetTMDBUserToken()
	if token == nil {
		return errTMDBNotAuthorized
	}

	listID := cfgList.TmdbList[0]

	have, err := p.V4ListItems(ctx, listID, token.AccessToken)
	if err != nil {
		return err
	}

	mediaType := map[bool]string{false: "movie", true: "tv"}[series]

	onList := make(map[int]bool)
	for haveIndex2 := range have {
		it := have[haveIndex2]
		if it.MediaType == mediaType {
			onList[it.MediaID] = true
		}
	}

	want := make(map[int]bool)

	var add []tmdb.V4ListItem

	for titleIndex := range titles {
		t := titles[titleIndex]
		id := exportTMDBID(ctx, p, t, series)

		if id == 0 {
			r.NotFound++
			continue
		}

		want[id] = true

		if !onList[id] {
			onList[id] = true
			add = append(add, tmdb.V4ListItem{MediaType: mediaType, MediaID: id})
		}
	}

	if len(add) > 0 {
		if err := p.V4AddListItems(ctx, listID, token.AccessToken, add); err != nil {
			return err
		}

		r.Added = len(add)
	}

	if !syncMode {
		return nil
	}

	var remove []tmdb.V4ListItem

	for haveIndex := range have {
		it := have[haveIndex]
		if it.MediaType == mediaType && !want[it.MediaID] {
			remove = append(remove, it)
		}
	}

	if len(remove) > 0 {
		if err := p.V4RemoveListItems(ctx, listID, token.AccessToken, remove); err != nil {
			return err
		}

		r.Removed = len(remove)
	}

	return nil
}

// exportTMDBID is a title's TMDB ID: from the database, else looked up.
func exportTMDBID(ctx context.Context, p *tmdb.Provider, t exportTitle, series bool) int {
	if t.TmdbID > 0 {
		return t.TmdbID
	}

	if series {
		if v, ok := tmdbSeriesIDs.Load(t.TvdbID); ok {
			if id, ok := v.(int); ok {
				return id
			}
		}

		id := 0
		if s, err := p.FindSeriesByTVDbID(ctx, t.TvdbID); err == nil && s != nil {
			id = s.ID
		}

		tmdbSeriesIDs.Store(t.TvdbID, id)

		return id
	}

	if res, err := p.FindMovieByIMDbID(ctx, t.ImdbID); err == nil && len(res.MovieResults) > 0 {
		return res.MovieResults[0].ID
	}

	return 0
}

// exportToTrakt writes a Trakt list (trakt_username's trakt_list_name) as
// the authorized account.
func exportToTrakt(
	ctx context.Context,
	cfgList *config.ListsConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	tp := providers.GetTrakt()
	if tp == nil || tp.GetCurrentToken() == nil {
		return errors.New("trakt isn't authorized (Trakt Authenticate)")
	}

	user, list := cfgList.TraktUsername, cfgList.TraktListName
	if user == "" || list == "" {
		return errors.New("the target list needs trakt_username and trakt_list_name")
	}

	typ := map[bool]string{false: "movie", true: "show"}[series]
	if list == "watchlist" {
		typ = logger.JoinStrings(typ, "s")
	}

	have, err := tp.GetTraktUserList(ctx, user, list, typ)
	if err != nil {
		return err
	}

	onList := make(map[string]bool)

	for haveIndex := range have {
		it := have[haveIndex]
		if !series && it.Movie != nil && it.Movie.IDs.IMDB != "" {
			onList[it.Movie.IDs.IMDB] = true
		}

		if series && it.Show != nil && it.Show.IDs.TVDB > 0 {
			onList[logger.JoinStrings("tvdb:", strconv.Itoa(it.Show.IDs.TVDB))] = true
		}
	}

	var (
		movies []string
		shows  []int
	)

	for titleIndex := range titles {
		t := titles[titleIndex]
		if onList[t.Key] {
			continue
		}

		if series {
			shows = append(shows, t.TvdbID)
		} else {
			movies = append(movies, t.ImdbID)
		}
	}

	if len(movies)+len(shows) > 0 {
		n, err := tp.AddToTraktList(ctx, user, list, movies, shows)
		if err != nil {
			return err
		}

		r.Added = n
	}

	if !syncMode {
		return nil
	}

	want := exportKeys(titles)

	for key := range onList {
		if want[key] {
			continue
		}

		if series {
			id, _ := strconv.Atoi(strings.TrimPrefix(key, "tvdb:"))

			err = tp.RemoveSerieFromTraktUserList(ctx, user, list, id)
		} else {
			err = tp.RemoveMovieFromTraktUserList(ctx, user, list, key)
		}

		if err != nil {
			return err
		}

		r.Removed++
	}

	return nil
}

// exportToPlexWatchlist writes the Plex watchlist of the list's token: only
// titles the server has can be added (Plex takes them by Plex ID).
func exportToPlexWatchlist(
	ctx context.Context,
	cfgList *config.ListsConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	server, token := cfgList.PlexServerURL, cfgList.PlexToken

	pp := providers.GetPlex()
	if pp == nil || server == "" || token == "" {
		return errPlexConfigMissing
	}

	have, err := pp.GetWatchlist(ctx, server, token)
	if err != nil {
		return err
	}

	onList := make(map[string]string) // key -> Plex ID
	for haveIndex := range have {
		if k := exportPlexKey(have[haveIndex].IMDbID(), have[haveIndex].TVDbID(), series); k != "" {
			onList[k] = have[haveIndex].PlexID()
		}
	}

	items, err := pp.LibraryItems(
		ctx,
		server,
		token,
		map[bool]string{false: "movie", true: "show"}[series],
	)
	if err != nil {
		return err
	}

	plexIDs := make(map[string]string)

	for itemIndex := range items {
		if k := exportPlexKey(
			items[itemIndex].IMDbID(),
			items[itemIndex].TVDbID(),
			series,
		); k != "" &&
			items[itemIndex].PlexID() != "" {
			plexIDs[k] = items[itemIndex].PlexID()
		}
	}

	for titleIndex := range titles {
		t := titles[titleIndex]
		if _, ok := onList[t.Key]; ok {
			continue
		}

		id := plexIDs[t.Key]
		if id == "" {
			r.NotFound++
			continue
		}

		if err := pp.AddToWatchlist(ctx, token, id); err != nil {
			return err
		}

		onList[t.Key] = id
		r.Added++
	}

	if !syncMode {
		return nil
	}

	want := exportKeys(titles)

	for key, id := range onList {
		if want[key] || id == "" {
			continue
		}

		if err := pp.RemoveFromWatchlist(ctx, token, id); err != nil {
			return err
		}

		r.Removed++
	}

	return nil
}

// exportPlexKey is a Plex or Jellyfin item's key ("" without the ID).
func exportPlexKey(imdb string, tvdb int, series bool) string {
	if series {
		if tvdb > 0 {
			return logger.JoinStrings("tvdb:", strconv.Itoa(tvdb))
		}

		return ""
	}

	return imdb
}

// exportToJellyfinFavorites writes the favorites of the list's Jellyfin
// user: only titles the server has.
func exportToJellyfinFavorites(
	ctx context.Context,
	cfgList *config.ListsConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	server, key, user := cfgList.JellyfinServerURL, cfgList.JellyfinToken, cfgList.JellyfinUsername

	jp := providers.GetJellyfin()
	if jp == nil || server == "" || key == "" || user == "" {
		return errJellyfinConfigMissing
	}

	have, err := jp.GetWatchlist(ctx, server, key, user)
	if err != nil {
		return err
	}

	items, err := jp.LibraryItems(
		ctx,
		server,
		key,
		map[bool]string{false: "Movie", true: "Series"}[series],
	)
	if err != nil {
		return err
	}

	ids := make(map[string]string) // key -> item ID
	for itemIndex := range items {
		if k := exportPlexKey(
			items[itemIndex].IMDbID(),
			items[itemIndex].TVDbID(),
			series,
		); k != "" {
			ids[k] = items[itemIndex].Id
		}
	}

	fav := make(map[string]string) // item ID -> key
	for haveIndex := range have {
		if k := exportPlexKey(have[haveIndex].IMDbID(), have[haveIndex].TVDbID(), series); k != "" {
			fav[have[haveIndex].Id] = k
		}
	}

	for titleIndex := range titles {
		t := titles[titleIndex]
		id := ids[t.Key]

		if id == "" {
			r.NotFound++
			continue
		}

		if _, ok := fav[id]; ok {
			continue
		}

		if err := jp.MarkFavorite(ctx, server, key, user, id); err != nil {
			return err
		}

		fav[id] = t.Key
		r.Added++
	}

	if !syncMode {
		return nil
	}

	want := exportKeys(titles)

	for id, k := range fav {
		if want[k] {
			continue
		}

		if err := jp.UnmarkFavorite(ctx, server, key, user, id); err != nil {
			return err
		}

		r.Removed++
	}

	return nil
}

// exportPlexPlaylist writes a playlist on the Plex server of the general
// settings: the titles the server has, in the source's order for a new one.
func exportPlexPlaylist(
	ctx context.Context,
	e *config.ExportConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	g := config.GetSettingsGeneral()

	pp := providers.GetPlex()
	if pp == nil || g.PlexServerURL == "" || g.PlexToken == "" {
		return errors.New("plex_server_url and plex_token (general settings) are needed")
	}

	server, token := g.PlexServerURL, g.PlexToken

	machine, err := pp.MachineID(ctx, server, token)
	if err != nil {
		return err
	}

	items, err := pp.LibraryItems(
		ctx,
		server,
		token,
		map[bool]string{false: "movie", true: "show"}[series],
	)
	if err != nil {
		return err
	}

	keys := make(map[string]string) // key -> rating key
	for itemIndex := range items {
		if k := exportPlexKey(
			items[itemIndex].IMDbID(),
			items[itemIndex].TVDbID(),
			series,
		); k != "" {
			keys[k] = items[itemIndex].RatingKey
		}
	}

	playlists, err := pp.Playlists(ctx, server, token)
	if err != nil {
		return err
	}

	pk := ""

	for playlistIndex := range playlists {
		pl := playlists[playlistIndex]
		if strings.EqualFold(pl.Title, e.PlaylistName) {
			pk = pl.RatingKey
		}
	}

	inList := make(map[string]int) // rating key -> playlist entry

	if pk != "" {
		entries, err := pp.PlaylistItems(ctx, server, token, pk)
		if err != nil {
			return err
		}

		for entryIndex := range entries {
			inList[entries[entryIndex].RatingKey] = entries[entryIndex].PlaylistItemID
		}
	}

	var add []string

	want := make(map[string]bool)

	for titleIndex := range titles {
		t := titles[titleIndex]
		rk := keys[t.Key]

		if rk == "" {
			r.NotFound++
			continue
		}

		want[rk] = true

		if _, ok := inList[rk]; !ok && !slices.Contains(add, rk) {
			add = append(add, rk)
		}
	}

	if len(add) > 0 {
		if pk == "" {
			err = pp.CreatePlaylist(ctx, server, token, machine, e.PlaylistName, add)
		} else {
			err = pp.AddToPlaylist(ctx, server, token, machine, pk, add)
		}

		if err != nil {
			return err
		}

		r.Added = len(add)
	}

	if !syncMode || pk == "" {
		return nil
	}

	for rk, entry := range inList {
		if want[rk] {
			continue
		}

		if err := pp.RemoveFromPlaylist(ctx, server, token, pk, entry); err != nil {
			return err
		}

		r.Removed++
	}

	return nil
}

// exportJellyfinPlaylist writes a playlist of jellyfin_user on the Jellyfin
// server of the general settings.
func exportJellyfinPlaylist(
	ctx context.Context,
	e *config.ExportConfig,
	titles []exportTitle,
	series, syncMode bool,
	r *ExportResult,
) error {
	g := config.GetSettingsGeneral()

	// Emby's API is Jellyfin's: the same calls with the Emby server.
	server, key, user := g.JellyfinServerURL, g.JellyfinToken, e.JellyfinUser
	if e.Target == "emby_playlist" {
		server, key = g.EmbyServerURL, g.EmbyToken
	}

	jp := providers.GetJellyfin()
	if jp == nil || server == "" || key == "" || user == "" {
		if e.Target == "emby_playlist" {
			return errors.New(
				"emby_server_url, emby_token (general settings) and jellyfin_user (the Emby user) are needed",
			)
		}

		return errors.New(
			"jellyfin_server_url, jellyfin_token (general settings) and jellyfin_user are needed",
		)
	}

	items, err := jp.LibraryItems(
		ctx,
		server,
		key,
		map[bool]string{false: "Movie", true: "Series"}[series],
	)
	if err != nil {
		return err
	}

	ids := make(map[string]string) // key -> item ID
	for itemIndex := range items {
		if k := exportPlexKey(
			items[itemIndex].IMDbID(),
			items[itemIndex].TVDbID(),
			series,
		); k != "" {
			ids[k] = items[itemIndex].Id
		}
	}

	playlists, err := jp.Playlists(ctx, server, key, user)
	if err != nil {
		return err
	}

	plID := ""

	for playlistIndex := range playlists {
		if strings.EqualFold(playlists[playlistIndex].Name, e.PlaylistName) {
			plID = playlists[playlistIndex].Id
		}
	}

	inList := make(map[string]string) // item ID -> entry ID

	if plID != "" {
		entries, err := jp.PlaylistItems(ctx, server, key, user, plID)
		if err != nil {
			return err
		}

		for entryIndex := range entries {
			inList[entries[entryIndex].Id] = entries[entryIndex].PlaylistItemID
		}
	}

	var add []string

	want := make(map[string]bool)

	for titleIndex := range titles {
		t := titles[titleIndex]
		id := ids[t.Key]

		if id == "" {
			r.NotFound++
			continue
		}

		want[id] = true

		if _, ok := inList[id]; !ok && !slices.Contains(add, id) {
			add = append(add, id)
		}
	}

	if len(add) > 0 {
		if plID == "" {
			err = jp.CreatePlaylist(ctx, server, key, user, e.PlaylistName, add)
		} else {
			err = jp.AddToPlaylist(ctx, server, key, user, plID, add)
		}

		if err != nil {
			return err
		}

		r.Added = len(add)
	}

	if !syncMode || plID == "" {
		return nil
	}

	var remove []string

	for id, entry := range inList {
		if !want[id] && entry != "" {
			remove = append(remove, entry)
		}
	}

	if len(remove) > 0 {
		if err := jp.RemoveFromPlaylist(ctx, server, key, plID, remove); err != nil {
			return err
		}

		r.Removed = len(remove)
	}

	return nil
}

// ---- m3u and pls: the titles' files ----

// exportEntry is a file of a playlist file target.
type exportEntry struct {
	Path, Label string
	// Folders are the per-folder playlists it goes into (playlist_per_folder).
	Folders []string
}

// exportMaxFiles caps a playlist file.
const exportMaxFiles = 20000

// exportMediaFiles are the files of the titles (a playlist source: of its
// items, every kind, in its order), paths mapped for the playing system.
func exportMediaFiles(e *config.ExportConfig, titles []exportTitle) ([]exportEntry, error) {
	var out []exportEntry

	seen := make(map[string]bool)

	var folders []string

	values := e.FilterFolders
	for valueIndex := range values {
		d := values[valueIndex]
		if d = strings.TrimRight(strings.TrimSpace(d), `/\`); d != "" {
			folders = append(folders, d)
		}
	}

	add := func(loc, label string, playlists ...string) {
		if loc == "" || seen[loc] || len(out) >= exportMaxFiles || !exportBelow(loc, folders) {
			return
		}

		seen[loc] = true
		out = append(
			out,
			exportEntry{Path: exportMapPath(e, loc), Label: label, Folders: playlists},
		)
	}

	if e.Source == "playlist" {
		owner, name, _ := strings.Cut(e.SourcePlaylist, "/")

		id := database.Getdatarow[uint](
			false,
			"SELECT id FROM playlists WHERE username = ? COLLATE NOCASE AND name = ? COLLATE NOCASE",
			&owner,
			&name,
		)
		if id == 0 {
			return nil, fmt.Errorf("no playlist %q", e.SourcePlaylist)
		}

		items := database.GetPlaylistItems(&id)
		for itemIndex := range items {
			it := &items[itemIndex]

			_, files := mediatype.PlaylistItemFiles(it, &it.Title, new(uint(exportMaxFiles)))
			for fileIndex := range files {
				f := files[fileIndex]
				label := it.Title

				if f.Label != "" && f.Label != it.Title {
					label = logger.JoinStrings(label, " ", f.Label)
				} else if len(files) > 1 {
					label = logger.JoinStrings(label, logger.JoinStrings(" - ", strings.TrimSuffix(
						filepath.Base(f.Location),
						filepath.Ext(f.Location),
					)))
				}

				add(f.Location, label)
			}
		}

		return out, nil
	}

	series := e.MediaType == "series"

	if k := exportKinds[e.MediaType]; e.MediaType == "music" || e.MediaType == "audiobook" {
		type part struct {
			Location string `db:"location"`
			Label    string `db:"label"`
		}

		label := "COALESCE((SELECT t.title FROM dbtracks t WHERE t.id = f.dbtrack_id), '')"
		if e.MediaType == "audiobook" {
			label = "''"
		}

		for titleIndex := range titles {
			t := titles[titleIndex]
			if t.EntryID == 0 {
				continue
			}

			parts := database.StructscanT[part](
				false,
				32,
				logger.JoinStrings(
					"SELECT f.location, ",
					label,
					" AS label FROM ",
					k.files,
					" f WHERE f.",
					k.filesFK,
					" = ? AND f.location != '' ORDER BY COALESCE(f.disc_number, 0), COALESCE(f.track_number, 0), f.location",
				),
				&t.EntryID,
			)

			for partIndex := range parts {
				f := parts[partIndex]
				name := cmp.Or(
					f.Label,
					strings.TrimSuffix(filepath.Base(f.Location), filepath.Ext(f.Location)),
				)

				lbl := logger.JoinStrings(t.Title, " - ", name)
				if t.Group != "" {
					lbl = logger.JoinStrings(t.Group, " - ", lbl)
				}

				// One playlist per artist (author) and one per album (book).
				var pls []string

				if t.Group != "" {
					pls = append(pls, t.Group, logger.JoinStrings(t.Group, " - ", t.Title))
				} else {
					pls = append(pls, t.Title)
				}

				add(f.Location, lbl, pls...)
			}
		}

		return out, nil
	}

	var lists []string

	switch e.Source {
	case "database":
		lists = exportGroupLists(e.MediaType, e.SourceGroups)
	case "media_lists":
		lists = e.SourceLists
	}

	listCond, listArgs := "", make([]any, 0)
	if len(lists) > 0 {
		listCond = logger.JoinStrings(" AND e.listname COLLATE NOCASE IN (?", strings.Repeat(
			", ?",
			len(lists)-1,
		), ")")
		for listIndex := range lists {
			l := lists[listIndex]

			listArgs = append(listArgs, l)
		}
	}

	type file struct {
		Location string `db:"location"`
		Label    string `db:"label"`
	}

	for titleIndex2 := range titles {
		t := titles[titleIndex2]

		var files []file

		if series {
			// By the metadata row of a database title, by the TVDB ID of
			// one from a list or playlist.
			by, id := "d.id = ?", any(t.DbID)
			if t.DbID == 0 {
				by, id = "d.thetvdb_id = ?", any(t.TvdbID)
			}

			if t.DbID == 0 && t.TvdbID == 0 {
				continue
			}

			files = database.StructscanT[file](false, 64, logger.JoinStrings(
				`SELECT f.location,
				TRIM(COALESCE(dse.identifier, '') || ' ' || COALESCE(dse.title, '')) AS label
				FROM serie_episode_files f INNER JOIN serie_episodes se ON se.id = f.serie_episode_id
				INNER JOIN dbserie_episodes dse ON dse.id = se.dbserie_episode_id
				INNER JOIN series e ON e.id = se.serie_id INNER JOIN dbseries d ON d.id = e.dbserie_id
				WHERE `,
				by,
				` AND f.location != ''`,
				listCond,
				`
				ORDER BY CAST(dse.season AS INTEGER), CAST(dse.episode AS INTEGER), dse.identifier, f.id`,
			),
				append([]any{id}, listArgs...)...)

			for fileIndex2 := range files {
				f := files[fileIndex2]
				add(
					f.Location,
					strings.TrimSpace(logger.JoinStrings(t.Title, " ", f.Label)),
					t.Title,
				)
			}

			continue
		}

		by, id := "d.id = ?", any(t.DbID)
		if t.DbID == 0 {
			by, id = "d.imdb_id = ?", any(t.ImdbID)
		}

		if t.DbID == 0 && t.ImdbID == "" {
			continue
		}

		files = database.StructscanT[file](
			false,
			4,
			logger.JoinStrings(`SELECT f.location, '' AS label FROM movie_files f
			INNER JOIN movies e ON e.id = f.movie_id INNER JOIN dbmovies d ON d.id = e.dbmovie_id
			WHERE `, by, ` AND f.location != ''`, listCond, ` ORDER BY f.id`),
			append([]any{id}, listArgs...)...)

		label := t.Title
		if t.Year > 0 {
			label = logger.JoinStrings(label, " (", strconv.Itoa(t.Year), ")")
		}

		for fileIndex3 := range files {
			f := files[fileIndex3]
			add(f.Location, label)
		}
	}

	return out, nil
}

// exportWindows reports whether the playlist gets Windows paths: path_style
// windows, or auto with a mapped Windows path (Z:\..., \\server\...).
func exportWindows(e *config.ExportConfig, mapped string) bool {
	switch e.PathStyle {
	case "windows":
		return true
	case "posix":
		return false
	}

	return strings.HasPrefix(mapped, `\\`) ||
		(len(mapped) >= 2 && mapped[1] == ':' && ((mapped[0] >= 'A' && mapped[0] <= 'Z') || (mapped[0] >= 'a' && mapped[0] <= 'z')))
}

// exportMapPath is a server path as the playing system sees it (path_map,
// path_style).
func exportMapPath(e *config.ExportConfig, loc string) string {
	mapped := providers.MapPathPrefix(e.PathMap, loc)

	switch {
	case exportWindows(e, mapped):
		return strings.ReplaceAll(mapped, "/", `\`)
	case e.PathStyle == "posix":
		return strings.ReplaceAll(mapped, `\`, "/")
	}

	return mapped
}

// writeExportPlaylist writes the m3u or pls file (replacing it) and, with
// playlist_per_folder, one per series, artist and album, or author and book
// next to it.
func writeExportPlaylist(e *config.ExportConfig, entries []exportEntry) error {
	if e.TargetFile == "" {
		return errors.New("no target_file")
	}

	if err := writePlaylistFile(e, e.TargetFile, e.Name, entries); err != nil {
		return err
	}

	if !e.PlaylistPerFolder || e.MediaType == "movie" {
		return nil
	}

	var order []string

	groups := make(map[string][]exportEntry)

	for entryIndex := range entries {
		en := entries[entryIndex]
		items := en.Folders

		for itemIndex := range items {
			f := items[itemIndex]
			if _, ok := groups[f]; !ok {
				order = append(order, f)
			}

			groups[f] = append(groups[f], en)
		}
	}

	dir, ext := filepath.Dir(e.TargetFile), filepath.Ext(e.TargetFile)

	for orderIndex := range order {
		f := order[orderIndex]
		if err := writePlaylistFile(
			e,
			filepath.Join(dir, logger.JoinStrings(exportFileName(f), ext)),
			f,
			groups[f],
		); err != nil {
			return err
		}
	}

	return nil
}

// exportFileName is a playlist name usable as a file name.
func exportFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}

		return r
	}, strings.TrimSpace(name))

	return cmp.Or(strings.Trim(name, ". "), "_")
}

// exportBelow: the file lies below one of the folders (none: everywhere).
func exportBelow(loc string, folders []string) bool {
	if len(folders) == 0 {
		return true
	}

	for folderIndex := range folders {
		d := folders[folderIndex]
		if strings.HasPrefix(loc, logger.JoinStrings(d, "/")) ||
			strings.HasPrefix(loc, logger.JoinStrings(d, `\`)) {
			return true
		}
	}

	return false
}

// writePlaylistFile writes one m3u or pls file (replacing it).
func writePlaylistFile(e *config.ExportConfig, file, name string, entries []exportEntry) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}

	tmp := logger.JoinStrings(file, ".tmp")
	if err := os.WriteFile(tmp, []byte(playlistText(e, name, entries)), 0o644); err != nil {
		return err
	}

	return os.Rename(tmp, file)
}

// playlistText is an m3u or pls playlist; Windows paths get Windows line
// ends.
func playlistText(e *config.ExportConfig, name string, entries []exportEntry) string {
	nl := "\n"
	if e.PathStyle == "windows" ||
		(e.PathStyle != "posix" && len(entries) > 0 && exportWindows(e, entries[0].Path)) {
		nl = "\r\n"
	}

	clean := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

	var b strings.Builder

	if e.Target == "pls" {
		b.WriteString(logger.JoinStrings("[playlist]", nl))

		for entryIndex2 := range entries {
			en := &entries[entryIndex2]

			n := strconv.Itoa(entryIndex2 + 1)
			b.WriteString(
				logger.JoinStrings("File", n, "=", clean(
					en.Path,
				), nl, "Title", n, "=", clean(
					en.Label,
				), nl, "Length", n, "=-1", nl),
			)
		}

		b.WriteString(
			logger.JoinStrings("NumberOfEntries=", strconv.Itoa(len(entries)), nl, "Version=2", nl),
		)
	} else {
		b.WriteString(logger.JoinStrings("#EXTM3U", nl))

		if name != "" {
			b.WriteString(logger.JoinStrings("#PLAYLIST:", clean(name), nl))
		}

		for entryIndex := range entries {
			en := entries[entryIndex]
			b.WriteString(
				logger.JoinStrings("#EXTINF:-1,", clean(en.Label), nl, clean(en.Path), nl),
			)
		}
	}

	return b.String()
}

// ExportIsPlaylist: the export writes an m3u or pls file.
func ExportIsPlaylist(e *config.ExportConfig) bool {
	return e.Target == "m3u" || e.Target == "pls"
}

// ExportPlaylist builds an m3u or pls export for another playing system:
// the paths through pathMap ("server path=target path"; empty: the
// export's path_map) in pathStyle (empty: the export's path_style). Only
// the main playlist, never a file.
func ExportPlaylist(
	ctx context.Context,
	e *config.ExportConfig,
	pathMap []string,
	pathStyle string,
) ([]byte, error) {
	if !ExportIsPlaylist(e) {
		return nil, errors.New("not an m3u or pls export")
	}

	ec := *e
	if len(pathMap) > 0 {
		ec.PathMap = pathMap
	}

	if pathStyle != "" {
		ec.PathStyle = pathStyle
	}

	titles, err := exportSource(ctx, &ec)
	if err != nil {
		return nil, err
	}

	entries, err := exportMediaFiles(&ec, titles)
	if err != nil {
		return nil, err
	}

	return []byte(playlistText(&ec, ec.Name, entries)), nil
}

// ExportGroups are the media groups (with prefix) whose files an export can
// hold: the database source's groups, the groups of the media_lists
// source's lists, else every group of its media type.
func ExportGroups(e *config.ExportConfig) []string {
	k, ok := exportKinds[e.MediaType]
	if !ok {
		return nil
	}

	var out []string

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		if cfgp.IsType != k.mediaType {
			return nil
		}

		switch {
		case e.Source == "database" && len(e.SourceGroups) > 0:
			if !logger.SlicesContainsI(e.SourceGroups, cfgp.NamePrefix) {
				return nil
			}

		case e.Source == "media_lists":
			if !slices.ContainsFunc(cfgp.Lists, func(l config.MediaListsConfig) bool {
				return logger.SlicesContainsI(e.SourceLists, l.Name)
			}) {
				return nil
			}
		}

		out = append(out, cfgp.NamePrefix)

		return nil
	})

	return out
}
