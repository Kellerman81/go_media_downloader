package importfeed

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/metadata"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scrapers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

var (
	errIgnoredMovie          = errors.New("movie ignored")
	errJobRunning            = errors.New("job running")
	errVoteLow               = errors.New("error vote count too low")
	errVoteRateLow           = errors.New("error average vote too low")
	errIncludedGenreNotFound = errors.New("included genre not found")
	errSeriesSkipped         = errors.New("series skip for")
	errListidNotSet          = errors.New("listid not set")
	// errLoadingConfig         = errors.New("loading config").
	errJobnameMissing     = errors.New("jobname missing")
	errTvdbNotInitialized = errors.New("tvdb provider not initialized")
	importJobRunning      = syncops.NewSyncMap[struct{}](10)
	defaultproviders      = []string{"imdb", "tmdb", "omdb"}
)

// checkimdbyearsingle checks if the year from IMDB matches the year
// in the FileParser, allowing a 1 year difference. It returns true if
// the years match or are within 1 year difference.
func checkimdbyearsingle(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	imdb *string,
	haveyear int,
) bool {
	if haveyear == 0 || m.Year == 0 || *imdb == "" {
		return false
	}

	if haveyear == int(m.Year) {
		return true
	}

	if haveyear == int(m.Year+1) || haveyear == int(m.Year-1) {
		if qual := importQualityConfig(m, cfgp); qual != nil && qual.CheckYear1 {
			return true
		}
	}

	return false
}

// importQualityConfig returns the quality profile that governs the entry being
// imported: the profile of the list it came from, else the media config default.
func importQualityConfig(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
) *config.QualityConfig {
	if cfgp == nil {
		return nil
	}

	if m != nil && m.ListID >= 0 && m.ListID < len(cfgp.Lists) &&
		cfgp.Lists[m.ListID].CfgQuality != nil {
		return cfgp.Lists[m.ListID].CfgQuality
	}

	return cfgp.CfgQuality
}

// MovieFindDBIDByImdb looks up the database ID for a movie by its IMDB ID.
// It takes a string containing the IMDB ID and returns the uint database ID.
// It first checks the cache if enabled, otherwise queries the database directly.
// If no match is found, it returns 0.
func MovieFindDBIDByImdb(imdb *string) uint {
	if config.GetSettingsGeneral().UseMediaCache {
		id := database.CacheThreeStringIntIndexFunc(logger.CacheDBMovie, imdb)
		if id != 0 {
			return id
		}

		return 0
	}

	return database.Getdatarow[uint](false, "select id from dbmovies where imdb_id = ?", imdb)
}

// MovieFindDBIDByTmdbID looks up the database ID for a movie by its TMDB ID.
// It takes a pointer to an integer containing the TMDB ID and returns the uint database ID.
// If no match is found, it returns 0.
func MovieFindDBIDByTmdbID(tmdbid *int) uint {
	return database.Getdatarow[uint](false, "select id from dbmovies where moviedb_id = ?", tmdbid)
}

// MovieFindImdbIDByTitle searches for a movie's IMDB ID by its title.
// It first searches the database and caches by title and slugified title.
// If not found, it can search external APIs based on config settings.
// It populates the ParseInfo struct with the found IMDB ID and other data.
func MovieFindImdbIDByTitle(
	addifnotfound bool,
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
) {
	if m == nil {
		return
	}

	if m.Title == "" {
		m.Cleanimdbdbmovie()

		return
	}

	m.TempTitle = logger.TrimSpace(m.Title)
	m.Findmoviedbidbytitle(false)

	if m.DbmovieID == 0 {
		m.Findmoviedbidbytitle(true)
	}

	if m.DbmovieID != 0 {
		if !config.GetSettingsGeneral().UseMediaCache {
			database.Scanrowsdyn(
				false,
				"select imdb_id from dbmovies where id = ?",
				&m.Imdb,
				&m.DbmovieID,
			)

			return
		}

		m.CacheThreeStringIntIndexFuncGetImdb()

		if m.DbmovieID != 0 {
			return
		}
	}

	if !addifnotfound {
		m.Cleanimdbdbmovie()

		return
	}

	slug := logger.StringToSlugCached(m.Title)

	vals := getsearchprovider(false)
	for valIndex := range vals {
		val := vals[valIndex]
		if processprovider(val, m, cfgp, &slug) {
			return
		}

		if m.Imdb != "" {
			return
		}
	}

	m.Cleanimdbdbmovie()
}

// imdbMovieTitleTypes restricts imdb_titles lookups to movie-like entries so
// TV series/episodes and shorts with the same name don't win.
const imdbMovieTitleTypes = "('movie', 'tvMovie', 'video')"

// pickImdbYearCandidate returns the index of the candidate (tconst, start
// year) to use for m: an exact year match first, then one within a year when
// the quality profile allows it. Without a year on m only a single,
// unambiguous candidate is accepted. -1 when nothing qualifies.
func pickImdbYearCandidate(
	arr []database.DbstaticOneStringOneInt,
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
) int {
	if m.Year == 0 {
		if len(arr) == 1 {
			return 0
		}

		return -1
	}

	for elementIndex := range arr {
		if arr[elementIndex].Num != 0 && arr[elementIndex].Num == int(m.Year) {
			return elementIndex
		}
	}

	for elementIndex2 := range arr {
		if checkimdbyearsingle(m, cfgp, &arr[elementIndex2].Str, arr[elementIndex2].Num) {
			return elementIndex2
		}
	}

	return -1
}

// processprovider is a helper function that processes a given provider to search for a movie's IMDB ID based on its title.
// It first checks the IMDB database, then the TMDB database, and finally the OMDB database, depending on the configured settings.
// It populates the provided ParseInfo struct with the found IMDB ID and other data.
// The function returns true if a valid IMDB ID was found, and false otherwise.
func processprovider(
	provider string,
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	slug *string,
) bool {
	var haveyear int

	switch provider {
	case logger.StrImdb:
		if !config.GetSettingsGeneral().MovieMetaSourceImdb {
			break
		}

		// Only movie-like title types; most-voted first so a well-known
		// film beats an obscure same-named one.
		arr := database.GetrowsN[database.DbstaticOneStringOneInt](
			true,
			database.Getdatarow[uint](
				false,
				"select count() from imdb_titles where (primary_title = ? COLLATE NOCASE or original_title = ? COLLATE NOCASE or slug = ?) and title_type in "+imdbMovieTitleTypes,
				&m.Title,
				&m.Title,
				slug,
			),
			"select t.tconst, coalesce(t.start_year, 0) from imdb_titles t left join imdb_ratings r on r.tconst = t.tconst where (t.primary_title = ? COLLATE NOCASE or t.original_title = ? COLLATE NOCASE or t.slug = ?) and t.title_type in "+imdbMovieTitleTypes+" order by coalesce(r.num_votes, 0) desc",
			&m.Title,
			&m.Title,
			slug,
		)
		if idx := pickImdbYearCandidate(arr, m, cfgp); idx != -1 {
			m.Imdb = arr[idx].Str
			m.MovieFindDBIDByImdbParser()

			return true
		}

		arr2 := database.Getrowssize[string](
			true,
			"select count() from (select distinct tconst from imdb_akas where title = ? COLLATE NOCASE or slug = ?)",
			"select distinct tconst from imdb_akas where title = ? COLLATE NOCASE or slug = ?",
			&m.Title,
			slug,
		)
		for elementIndex := range arr2 {
			haveyear = 0
			database.Scanrowsdyn(
				true,
				"select coalesce(start_year, 0) from imdb_titles where tconst = ? and title_type in "+imdbMovieTitleTypes,
				&haveyear,
				&arr2[elementIndex],
			)

			if !checkimdbyearsingle(m, cfgp, &arr2[elementIndex], haveyear) {
				continue
			}

			m.Imdb = arr2[elementIndex]
			m.MovieFindDBIDByImdbParser()

			return true
		}

		m.Cleanimdbdbmovie()

	case "tmdb":
		if !config.GetSettingsGeneral().MovieMetaSourceTmdb {
			break
		}

		if m.Title == "" {
			m.Cleanimdbdbmovie()

			return true
		}

		tmdbp := providers.GetTMDB()
		if tmdbp == nil {
			m.Cleanimdbdbmovie()

			return false
		}

		tbl, err := tmdbp.SearchMovies(context.Background(), m.Title, 0)
		if err != nil {
			// API failure: fall through to the next provider in the chain
			// instead of aborting the whole lookup.
			m.Cleanimdbdbmovie()

			return false
		}

		for tblIndex := range tbl {
			m.Imdb = ""
			database.Scanrowsdyn(
				false,
				"select imdb_id from dbmovies where moviedb_id = ?",
				&m.Imdb,
				&tbl[tblIndex].ID,
			)

			if m.Imdb == "" {
				moviedbexternal, err := tmdbp.GetMovieExternalIDs(
					context.Background(),
					tbl[tblIndex].ID,
				)
				if err != nil || moviedbexternal.IMDbID == "" {
					continue
				}

				m.Imdb = moviedbexternal.IMDbID
			}

			haveyear = 0
			database.Scanrowsdyn(
				true,
				"select start_year from imdb_titles where tconst = ?",
				&haveyear,
				&m.Imdb,
			)

			// Validate the year when both sides are known so the first TMDB
			// title hit can't win for a same-named movie from another year.
			// When either year is unavailable (e.g. no local IMDB database)
			// accept the candidate as before.
			if haveyear != 0 && m.Year != 0 &&
				!checkimdbyearsingle(m, cfgp, &m.Imdb, haveyear) {
				continue
			}

			m.MovieFindDBIDByImdbParser()

			return true
		}

		m.Cleanimdbdbmovie()

	case "omdb":
		if !config.GetSettingsGeneral().MovieMetaSourceOmdb {
			break
		}

		omdbp := providers.GetOMDB()
		if omdbp == nil || m.Title == "" {
			m.Cleanimdbdbmovie()

			return false
		}

		tbl, err := omdbp.SearchByTitle(context.Background(), m.Title, 0, "")
		if err != nil {
			// API failure: fall through to the next provider in the chain.
			m.Cleanimdbdbmovie()

			return false
		}

		for tblIndex2 := range tbl {
			if !checkimdbyearsingle(
				m,
				cfgp,
				&tbl[tblIndex2].ImdbID,
				logger.StringToInt(tbl[tblIndex2].Year),
			) {
				continue
			}

			m.Imdb = tbl[tblIndex2].ImdbID
			m.MovieFindDBIDByImdbParser()

			return true
		}

		m.Cleanimdbdbmovie()

	default:
		// An unrecognized provider name (e.g. a config typo) must not look
		// like "found" to the caller's `if processprovider(...) { return }` -
		// that would abort MovieFindImdbIDByTitle's whole fallback chain
		// after this one bad entry instead of trying the remaining
		// configured providers.
		return false
	}

	return false
}

// JobImportMoviesByList imports or updates a list of movies in parallel.
// It takes a list of movie titles/IDs, an index, a media type config, a list ID,
// and a flag for whether to add new movies.
// It logs the import result for each movie.
func JobImportMoviesByList(
	ctx context.Context, entry string,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew, force bool,
) error {
	if listid == -1 {
		return errListidNotSet
	}

	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	logger.Logtype("info", 0).
		Str(logger.StrMovie, entry).
		Int(logger.StrRow, idx).
		Msg("Import/Update Movie")

	_, err := JobImportMovies(entry, cfgp, listid, addnew, force)
	recordImportResult(ctx, err, errIgnoredMovie, errJobRunning)

	if err != nil && !errors.Is(err, errIgnoredMovie) {
		logger.Logtype("error", 1).
			Str(logger.StrImdb, entry).
			Err(err).
			Msg("Import/Update Failed")

		return err
	}

	return nil
}

// movieOfNewImdb finds a film the library has under another IMDb id (IMDb
// merges and renumbers titles, lists then bring the new id): the dbmovies
// row with the TMDB id TMDB gives for imdb. The row is switched to imdb, the
// id TMDB confirms, so the film isn't added a second time. 0 when there is
// none (or no TMDB); lang is the group's metadata language for the lookup.
func movieOfNewImdb(imdb *string, lang string) uint {
	p := providers.GetTMDB()
	if p == nil {
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	found, err := p.WithFallbackLanguage(lang).FindMovieByIMDbID(ctx, *imdb)
	if err != nil || found == nil || len(found.MovieResults) == 0 || found.MovieResults[0].ID == 0 {
		return 0
	}

	var row struct {
		ID     uint   `db:"id"`
		ImdbID string `db:"imdb_id"`
		Title  string `db:"title"`
		Slug   string `db:"slug"`
		Year   int    `db:"year"`
	}

	tmdbID := found.MovieResults[0].ID

	database.GetdatarowArgs(
		"select id, coalesce(imdb_id, ''), coalesce(title, ''), coalesce(slug, ''), coalesce(year, 0) from dbmovies "+
			"where moviedb_id = ? order by id limit 1",
		&tmdbID,
		&row.ID,
		&row.ImdbID,
		&row.Title,
		&row.Slug,
		&row.Year,
	)

	if row.ID == 0 {
		return 0
	}

	if err := database.ExecNErr(
		"update dbmovies set imdb_id = ? where id = ?",
		imdb,
		&row.ID,
	); err != nil {
		logger.Logtype("error", 1).
			Err(err).
			Str(logger.StrImdb, *imdb).
			Uint(logger.StrID, row.ID).
			Msg("IMDb id not switched")

		return 0
	}

	logger.Logtype("info", 1).
		Str(logger.StrImdb, *imdb).
		Str("old_imdb", row.ImdbID).
		Uint(logger.StrID, row.ID).
		Int("tmdb", tmdbID).
		Msg("Movie known under another IMDb id: switched to the new one")

	if config.GetSettingsGeneral().UseMediaCache {
		database.AppendCacheThreeString(logger.CacheDBMovie, syncops.DbstaticThreeStringTwoInt{
			Str1: row.Title, Str2: row.Slug, Str3: *imdb, Num1: row.Year, Num2: row.ID,
		})
	}

	return row.ID
}

// JobImportMovies imports a movie into the database and specified list
// given its IMDb ID. It handles checking if the movie exists, adding
// it if needed, updating metadata, and adding it to the target list.
func JobImportMovies(
	imdb string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew, force bool,
) (uint, error) {
	if cfgp.Name == "" {
		return 0, logger.ErrCfgpNotFound
	}

	if imdb == "" {
		return 0, logger.ErrImdbEmpty
	}

	if !startJobIfAbsent(imdb) {
		return 0, errJobRunning
	}

	defer endJob(imdb)

	var (
		dbmovieadded bool
		dbmovie      database.Dbmovie
	)

	dbmovie.ImdbID = imdb
	dbmovie.MovieFindDBIDByImdbParser()

	checkdbmovie := dbmovie.ID >= 1

	if listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from movies where dbmovie_id in (Select id from dbmovies where imdb_id=?)",
				&dbmovie.ImdbID,
			),
		)
	}

	// The list's vote, rating and genre filters apply to a movie another
	// list already brought into dbmovies as well, unless it's in this list.
	if checkdbmovie && addnew && listid != -1 &&
		database.Getdatarow[uint](
			false,
			"select count() from movies where dbmovie_id = ? and listname = ? COLLATE NOCASE",
			&dbmovie.ID,
			&cfgp.Lists[listid].Name,
		) == 0 {
		if _, err := AllowMovieImport(&dbmovie.ImdbID, cfgp.Lists[listid].CfgList); err != nil {
			return 0, err
		}
	}

	if !checkdbmovie && addnew {
		if listid == -1 {
			return 0, logger.ErrCfgpNotFound
		}

		_, err := AllowMovieImport(&dbmovie.ImdbID, cfgp.Lists[listid].CfgList)
		if err != nil {
			return 0, err
		}

		if database.Getdatarow[uint](
			false,
			"select id from dbmovies where imdb_id = ?",
			&dbmovie.ImdbID,
		) == 0 {
			dbmovie.ID = movieOfNewImdb(&dbmovie.ImdbID, cfgp.MetadataLanguage)
		}

		if dbmovie.ID == 0 && database.Getdatarow[uint](
			false,
			"select id from dbmovies where imdb_id = ?",
			&dbmovie.ImdbID,
		) == 0 {
			logger.Logtype("debug", 1).
				Str(logger.StrJob, imdb).
				Msg("Insert dbmovie for")

			dbresult, err := database.ExecNid(
				"insert into dbmovies (Imdb_ID) VALUES (?)",
				&dbmovie.ImdbID,
			)
			if err != nil {
				return 0, err
			}

			dbmovie.ID = logger.Int64ToUint(dbresult)
			dbmovieadded = true
		}
	}

	if dbmovie.ID == 0 {
		dbmovie.MovieFindDBIDByImdbParser()
	}

	if dbmovie.ID == 0 {
		return 0, logger.ErrNotFoundDbmovie
	}

	if dbmovieadded || !addnew {
		logger.Logtype("debug", 1).
			Str(logger.StrJob, imdb).
			Msg("Get metadata for")

		err := dbmovie.GetDbmovieByIDP(&dbmovie.ID)
		if err != nil {
			return 0, errIgnoredMovie
		}

		if dbmovie.ImdbID == "" {
			dbmovie.ImdbID = imdb
		}

		if !dbmovieadded && !force &&
			logger.TimeAfter(dbmovie.UpdatedAt, logger.TimeGetNow().Add(-1*time.Hour)) {
			// update only if updated more than an hour ago (force bypasses this,
			// e.g. a manual single-movie refresh)
			logger.Logtype("debug", 1).
				Str(logger.StrJob, dbmovie.ImdbID).
				Msg("Skipped update metadata for dbmovie")
		} else {
			metadata.Getmoviemetadata(&dbmovie, true, true, cfgp, dbmovieadded)
		}
	}

	if dbmovieadded {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbmovie.ID)
	}

	if !addnew {
		return dbmovie.ID, nil
	}

	if dbmovie.ID == 0 {
		dbmovie.MovieFindDBIDByImdbParser()

		if dbmovie.ID == 0 {
			return 0, logger.ErrNotFoundMovie
		}
	}

	if listid == -1 {
		return 0, logger.ErrListnameEmpty
	}

	err := Checkaddmovieentry(&dbmovie.ID, cfgp, &cfgp.Lists[listid], imdb)
	if err != nil {
		return 0, err
	}

	return dbmovie.ID, nil
}

// existsInConfigList reports whether dbid already has a row in table (matched on
// idCol) under ANY list of the media group cfgp. It enforces "one entry per
// media group config": an item may exist once per config, but must never be
// inserted a second time from a sibling list of the same config — a safety net
// beyond ignore_template_lists / replace_template_lists.
func existsInConfigList(table, idCol string, dbid *uint, cfgp *config.MediaTypeConfig) bool {
	if cfgp == nil || cfgp.ListsLen == 0 {
		return false
	}

	args := logger.PLArrAny.Get()

	args.Arr = append(args.Arr, dbid)

	for listsNameIndex := range cfgp.ListsNames {
		args.Arr = append(args.Arr, &cfgp.ListsNames[listsNameIndex])
	}

	var cnt uint

	database.ScanrowsNArr(
		false,
		logger.JoinStrings(
			"select count() from ", table, " where ", idCol,
			" = ? and listname in (?", cfgp.ListsQu, ")",
		),
		&cnt,
		args.Arr,
	)
	logger.PLArrAny.Put(args)

	return cnt >= 1
}

// trackedIDInConfigList returns the id of the row in table (a tracked
// author/artist table) for dbid under any list of cfgp, preferring the row of
// preferList. 0 when there is none.
func trackedIDInConfigList(
	table, idCol string,
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	preferList *string,
) uint {
	if dbid == nil || *dbid == 0 {
		return 0
	}

	if cfgp == nil || cfgp.ListsLen == 0 {
		return database.Getdatarow[uint](
			false,
			logger.JoinStrings(
				"select id from ",
				table,
				" where ",
				idCol,
				" = ? and listname = ? COLLATE NOCASE",
			),
			dbid,
			preferList,
		)
	}

	args := logger.PLArrAny.Get()

	args.Arr = append(args.Arr, dbid)

	for listsNameIndex := range cfgp.ListsNames {
		args.Arr = append(args.Arr, &cfgp.ListsNames[listsNameIndex])
	}

	args.Arr = append(args.Arr, preferList)

	var id uint

	database.ScanrowsNArr(
		false,
		logger.JoinStrings(
			"select id from ", table, " where ", idCol,
			" = ? and listname in (?", cfgp.ListsQu,
			") order by (listname = ? COLLATE NOCASE) desc, id limit 1",
		),
		&id,
		args.Arr,
	)
	logger.PLArrAny.Put(args)

	return id
}

// replaceListEntries moves the rows of table for dbid that live in one of
// cfgplist's replace lists over to cfgplist (and its quality profile).
// Returns true when a row was moved.
func replaceListEntries(
	table, idCol string,
	dbid *uint,
	cfgplist *config.MediaListsConfig,
) bool {
	if cfgplist == nil || cfgplist.ReplaceMapListsLen == 0 {
		return false
	}

	arr := database.Getrowssize[string](
		false,
		logger.JoinStrings(
			"select count() from ",
			table,
			" where ",
			idCol,
			" = ? and listname != ? COLLATE NOCASE",
		),
		logger.JoinStrings(
			"select listname from ",
			table,
			" where ",
			idCol,
			" = ? and listname != ? COLLATE NOCASE",
		),
		dbid,
		&cfgplist.Name,
	)

	var replaced bool

	for elementIndex := range arr {
		if !logger.SlicesContainsI(cfgplist.ReplaceMapLists, arr[elementIndex]) {
			continue
		}

		if cfgplist.TemplateQuality == "" {
			database.ExecN(
				logger.JoinStrings(
					"update ",
					table,
					" SET listname = ? where ",
					idCol,
					" = ? and listname = ? COLLATE NOCASE",
				),
				&cfgplist.Name,
				dbid,
				&arr[elementIndex],
			)
		} else {
			database.ExecN(
				logger.JoinStrings(
					"update ",
					table,
					" SET listname = ?, quality_profile = ? where ",
					idCol,
					" = ? and listname = ? COLLATE NOCASE",
				),
				&cfgplist.Name,
				&cfgplist.TemplateQuality,
				dbid,
				&arr[elementIndex],
			)
		}

		replaced = true
	}

	return replaced
}

// Checkaddmovieentry checks if a movie with the given ID should be added to
// the given list. It handles ignore lists, replacing existing lists, and
// inserting into the DB if needed. Insertion is denied when the movie already
// exists under any sibling list of cfgp (one entry per media group config).
func Checkaddmovieentry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	imdb string,
) error {
	if cfgplist == nil || cfgplist.Name == "" {
		return logger.ErrListnameEmpty
	}

	if excludedFromImport(new("movie"), cfgp, dbid) {
		return nil
	}

	var getcount uint

	if cfgplist.IgnoreMapListsLen >= 1 {
		if config.GetSettingsGeneral().UseMediaCache {
			dbidn := *dbid
			if database.CacheOneStringTwoIntIndexFunc(
				logger.CacheMovie,
				func(elem *syncops.DbstaticOneStringTwoInt) bool {
					return elem.Num1 == dbidn &&
						(elem.Str == cfgplist.Name || strings.EqualFold(elem.Str, cfgplist.Name) || logger.SlicesContainsI(cfgplist.IgnoreMapLists, elem.Str))
				},
			) {
				return errIgnoredMovie
			}
		} else {
			args := logger.PLArrAny.Get()
			for ignoreMapListIndex := range cfgplist.IgnoreMapLists {
				args.Arr = append(args.Arr, &cfgplist.IgnoreMapLists[ignoreMapListIndex])
			}

			args.Arr = append(args.Arr, dbid)
			database.ScanrowsNArr(
				false,
				logger.JoinStrings(
					"select count() from movies where listname in (?",
					cfgplist.IgnoreMapListsQu,
					") and dbmovie_id = ?",
				),
				&getcount,
				args.Arr,
			)
			logger.PLArrAny.Put(args)

			if getcount >= 1 {
				return errIgnoredMovie
			}
		}
	}

	if cfgplist.ReplaceMapListsLen >= 1 {
		if config.GetSettingsGeneral().UseMediaCache {
			var replaced bool

			arr := database.GetCachedTwoIntArr(logger.CacheMovie, false, true)
			for elementIndex := range arr {
				if arr[elementIndex].Num1 != *dbid {
					continue
				}

				if !strings.EqualFold(arr[elementIndex].Str, cfgplist.Name) &&
					logger.SlicesContainsI(cfgplist.ReplaceMapLists, arr[elementIndex].Str) {
					if cfgplist.TemplateQuality == "" {
						database.ExecN(
							"update movies SET listname = ? where dbmovie_id = ? and listname = ? COLLATE NOCASE",
							&cfgplist.Name,
							dbid,
							&arr[elementIndex].Str,
						)
					} else {
						database.ExecN(
							"update movies SET listname = ?, quality_profile = ? where dbmovie_id = ? and listname = ? COLLATE NOCASE",
							&cfgplist.Name,
							&cfgplist.TemplateQuality,
							dbid,
							&arr[elementIndex].Str,
						)
					}

					replaced = true
				}
			}

			if replaced {
				database.RefreshMediaCacheList(config.MediaTypeMovie, true)
			}
		} else {
			var replaced bool

			arr := database.Getrowssize[string](
				false,
				"select count() from movies where dbmovie_id = ? and listname != ? COLLATE NOCASE",
				"select listname from movies where dbmovie_id = ? and listname != ? COLLATE NOCASE",
				dbid,
				&cfgplist.Name,
			)
			for elementIndex2 := range arr {
				if !logger.SlicesContainsI(cfgplist.ReplaceMapLists, arr[elementIndex2]) {
					continue
				}

				if cfgplist.TemplateQuality == "" {
					database.ExecN(
						"update movies SET listname = ? where dbmovie_id = ? and listname = ? COLLATE NOCASE",
						&cfgplist.Name,
						dbid,
						&arr[elementIndex2],
					)
				} else {
					database.ExecN(
						"update movies SET listname = ?, quality_profile = ? where dbmovie_id = ? and listname = ? COLLATE NOCASE",
						&cfgplist.Name,
						&cfgplist.TemplateQuality,
						dbid,
						&arr[elementIndex2],
					)
				}

				replaced = true
			}

			if replaced {
				database.RefreshMediaCacheList(config.MediaTypeMovie, true)
			}
		}
	}

	getcount = 0
	if existsInConfigList("movies", "dbmovie_id", dbid, cfgp) {
		getcount = 1
	}

	if cfgplist.IgnoreMapListsLen >= 1 {
		if getcount == 0 {
			args := logger.PLArrAny.Get()
			for ignoreMapListIndex2 := range cfgplist.IgnoreMapLists {
				args.Arr = append(args.Arr, &cfgplist.IgnoreMapLists[ignoreMapListIndex2])
			}

			args.Arr = append(args.Arr, dbid)
			database.ScanrowsNArr(
				false,
				logger.JoinStrings(
					"select count() from movies where listname in (?",
					cfgplist.IgnoreMapListsQu,
					") and dbmovie_id = ?",
				),
				&getcount,
				args.Arr,
			)
			logger.PLArrAny.Put(args)
		}
	}

	if getcount == 0 {
		logger.Logtype("debug", 1).
			Str(logger.StrImdb, imdb).
			Msg("Insert Movie for")

		// An empty list template means the group's, as for series.
		quality := cmp.Or(cfgplist.TemplateQuality, cfgp.TemplateQuality)

		movieid, err := database.ExecNid(
			"Insert into movies (missing, listname, dbmovie_id, quality_profile) values (1, ?, ?, ?)",
			&cfgplist.Name,
			dbid,
			&quality,
		)
		if err != nil {
			return err
		}

		if config.GetSettingsGeneral().UseMediaCache {
			database.AppendCacheTwoInt(
				logger.CacheMovie,
				syncops.DbstaticOneStringTwoInt{
					Str:  cfgplist.Name,
					Num1: *dbid,
					Num2: logger.Int64ToUint(movieid),
				},
			)
		}

		NotifyAdded(cfgp, providers.EventAddedToList, cfgplist.Name, *dbid)
	}

	return nil
}

// AllowMovieImport checks if a movie can be imported based on the
// list configuration settings for minimum votes, minimum rating, excluded
// genres, and included genres. It returns a bool indicating if the import
// is allowed and an error if it is disallowed.
func AllowMovieImport(imdb *string, listcfg *config.ListsConfig) (bool, error) {
	if imdb == nil || *imdb == "" {
		return false, errIgnoredMovie
	}

	if listcfg == nil {
		return true, nil
	}

	if listcfg.MinVotes != 0 {
		if database.Getdatarow[uint](
			true,
			"select count() from imdb_ratings where tconst = ? and num_votes < ?",
			imdb,
			&listcfg.MinVotes,
		) >= 1 {
			return false, errVoteLow
		}
	}

	if listcfg.MinRating != 0 {
		if database.Getdatarow[uint](
			true,
			"select count() from imdb_ratings where tconst = ? and average_rating < ?",
			imdb,
			&listcfg.MinRating,
		) >= 1 {
			return false, errVoteRateLow
		}
	}

	if listcfg.ExcludegenreLen == 0 && listcfg.IncludegenreLen == 0 {
		return true, nil
	}

	genrearr := database.Getrowssize[string](
		true,
		"select count() from imdb_genres where tconst = ?",
		"select genre from imdb_genres where tconst = ?",
		imdb,
	)
	if len(genrearr) == 0 {
		return true, nil
	}

	for excludegenreIndex := range listcfg.Excludegenre {
		if logger.SlicesContainsI(genrearr, listcfg.Excludegenre[excludegenreIndex]) {
			return false, errors.New(
				logger.JoinStrings("excluded by ", listcfg.Excludegenre[excludegenreIndex]),
			)
		}
	}

	for includegenreIndex := range listcfg.Includegenre {
		if logger.SlicesContainsI(genrearr, listcfg.Includegenre[includegenreIndex]) {
			return true, nil
		}
	}

	if listcfg.IncludegenreLen >= 1 {
		return false, errIncludedGenreNotFound
	}

	return true, nil
}

// getsearchprovider returns the priority ordered list of metadata sources to use for searching movies based on searchtyperss.
// If searchtyperss is true, it will return MovieRSSMetaSourcePriority from config.
// If searchtyperss is false, it will return MovieParseMetaSourcePriority from config.
// If neither are set, it returns a default order of "imdb", "tmdb", "omdb".
func getsearchprovider(searchtyperss bool) []string {
	if searchtyperss {
		if len(config.GetSettingsGeneral().MovieRSSMetaSourcePriority) >= 1 {
			return config.GetSettingsGeneral().MovieRSSMetaSourcePriority
		}
	} else {
		if len(config.GetSettingsGeneral().MovieParseMetaSourcePriority) >= 1 {
			return config.GetSettingsGeneral().MovieParseMetaSourcePriority
		}
	}

	return defaultproviders
}

// findSerieConfigByName searches for a SerieConfig entry across all media configurations
// by series name (case-insensitive). This is used during refresh to check if a series has
// scraper configuration.
//
// Parameters:
//   - seriesName: The series name to search for
//
// Returns:
//   - *config.SerieConfig: The found series configuration, or nil if not found
//   - *config.MediaTypeConfig: The media configuration that contains the series, or nil if not found
//   - int: The list ID where the series was found, or -1 if not found
func findSerieConfigByName(seriesName string) (*config.ManualConfig, *config.MediaTypeConfig, int) {
	var (
		foundSerie *config.ManualConfig
		foundCfgp  *config.MediaTypeConfig
	)

	foundListID := -1

	// Normalize search name for case-insensitive comparison
	searchName := strings.TrimSpace(seriesName)

	// Search across all media configurations, stopping at the first match.
	config.RangeSettingsMediaBreak(func(_ string, mediaCfg *config.MediaTypeConfig) bool {
		handler := mediatype.Get(mediaCfg.IsType)
		if handler == nil {
			return false
		}

		// Check each list in this media config
		for listIdx := range mediaCfg.Lists {
			serieConfig, found := handler.SearchConfigByName(
				searchName,
				&mediaCfg.Lists[listIdx],
			)
			if !found {
				continue
			}

			foundSerie = serieConfig
			foundCfgp = mediaCfg
			foundListID = listIdx

			return true
		}

		return false
	})

	return foundSerie, foundCfgp, foundListID
}

// JobImportDBSeriesStatic wraps jobImportDBSeries to import a series from a DbstaticTwoStringOneInt row containing the TVDB ID and name.
func JobImportDBSeriesStatic(
	row *database.DbstaticTwoStringOneRInt,
	cfgp *config.MediaTypeConfig,
	firstPageOnly bool,
) error {
	serieConfig, foundCfgp, foundListID := findSerieConfigByName(row.Str1)
	if serieConfig != nil && foundCfgp != nil && foundListID >= 0 {
		// Per-series config files usually omit the TVDB id, so fall back to the id
		// stored on the dbseries row. Without this the TVDB episode-collection block
		// (gated on TvdbID != 0) is skipped and a refresh adds no episodes.
		if serieConfig.TvdbID == 0 && row.Num != 0 {
			serieConfig.TvdbID = row.Num
		}

		// Use the modern import path with scraper support
		return jobImportDBSeries(
			serieConfig,
			foundCfgp,
			foundListID,
			true, // checkall = true for scraper support
			false,
			firstPageOnly,
		)
	}

	return jobImportDBSeries(
		&config.ManualConfig{
			ManualEntrySettings: config.ManualEntrySettings{TvdbID: row.Num, Name: row.Str1},
		},
		cfgp,
		cfgp.GetMediaListsEntryListID(row.Str2),
		true,
		false,
		firstPageOnly,
	)
}

// JobImportDBSeries imports a series into the database and media lists from a SerieConfig.
// It handles adding new series or updating existing ones, refreshing metadata from TheTVDB,
// adding missing episodes, and updating the series lists table.
func JobImportDBSeries(
	ctx context.Context, serie *config.ManualConfig,
	idxserie int,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	logger.Logtype("info", 0).
		Str(logger.StrSeries, serie.Name).
		Int(logger.StrRow, idxserie).
		Msg("Import/Update Serie")

	err := jobImportDBSeries(serie, cfgp, listid, false, true, false)
	recordImportResult(ctx, err, errSeriesSkipped, errJobRunning)

	if err != nil {
		logger.Logtype("error", 1).
			Int(logger.StrSeries, serie.TvdbID).
			Err(err).
			Msg("Import/Update Failed")

		return err
	}

	return nil
}

// jobImportDBSeries imports a series into the database and media lists from a SerieConfig.
// It handles adding new series or updating existing ones, refreshing metadata from TheTVDB,
// adding missing episodes, and updating the series lists table.
func jobImportDBSeries(
	serieconfig *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	checkall, addnew, firstPageOnly bool,
) error {
	if cfgp == nil {
		return logger.ErrCfgpNotFound
	}

	jobName := serieconfig.Name
	if listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from series where dbserie_id in (Select id from dbseries where thetvdb_id=?)",
				&serieconfig.TvdbID,
			),
		)
	}

	if jobName == "" && listid >= 0 {
		jobName = cfgp.Lists[listid].Name
	}

	if jobName == "" {
		return errJobnameMissing
	}

	if !startJobIfAbsent(jobName) {
		return errJobRunning
	}

	defer endJob(jobName)

	if !addnew && listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from series where dbserie_id in (Select id from dbseries where thetvdb_id=?)",
				&serieconfig.TvdbID,
			),
		)
	}

	var dbserieadded bool

	var (
		dbserie database.Dbserie
		count   uint
	)

	if strings.EqualFold(serieconfig.Source, "none") {
		dbserie.ID = findDbserieByName(&serieconfig.Name, &serieconfig.TvdbID)

		if addnew {
			if dbserie.ID == 0 {
				insertdbserie(serieconfig, &dbserie)

				if dbserie.ID != 0 {
					dbserieadded = true
				}
			}

			if dbserie.ID == 0 {
				return logger.ErrNoID
			}
		}

		if dbserie.ID >= 1 {
			for alternateNameIndex := range serieconfig.AlternateName {
				addalternateserietitle(&dbserie.ID, &serieconfig.AlternateName[alternateNameIndex])
			}
		}
	}

	// ThePornDB fills a series the way a scraper does.
	if strings.EqualFold(serieconfig.Source, "scraper") ||
		strings.EqualFold(serieconfig.Source, "theporndb") {
		// Look up existing series by name
		dbserie.ID = findDbserieByName(&serieconfig.Name, &serieconfig.TvdbID)

		if addnew {
			if dbserie.ID == 0 {
				insertdbserie(serieconfig, &dbserie)

				if dbserie.ID != 0 {
					dbserieadded = true
				}
			}

			if dbserie.ID == 0 {
				return logger.ErrNoID
			}
		}

		if dbserie.ID >= 1 {
			for alternateNameIndex2 := range serieconfig.AlternateName {
				addalternateserietitle(&dbserie.ID, &serieconfig.AlternateName[alternateNameIndex2])
			}
		}

		// Run scrapers to fetch episodes
		if dbserie.ID != 0 && (checkall || dbserieadded || !addnew) {
			// logger.Logtype(logger.StatusDebug, 1).
			// 	Str("series", serieconfig.Name).
			// 	Msg("Running scrapers for episodes")

			// Get main config from global config
			mainCfg := config.GetToml()
			scraperSvc := scrapers.NewService(&mainCfg)

			// Catalogue scrapes can run many pages with a per-page WaitSeconds
			// delay, so the overall deadline must be generous; 10m was exhausted
			// part-way through large sites.
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
			defer cancel()

			// Newly added series always scrape the full catalogue. Existing
			// series use the caller's choice: incremental refresh scrapes only
			// the first pages for new episodes; a full refresh re-scrapes all.
			_, err := scraperSvc.RunScrapersForSeries(
				ctx,
				serieconfig.Name,
				firstPageOnly && !dbserieadded,
			)
			if err != nil {
				logger.Logtype(logger.StatusError, 1).
					Err(err).
					Str("series", serieconfig.Name).
					Msg("Scraper execution failed")

				// Don't return error - continue with series creation even if scraper fails
			}
		}
	}

	if serieconfig.Source == "" || strings.EqualFold(serieconfig.Source, logger.StrTvdb) {
		// 0 is "no TVDB id" (scraper/none rows), not an id to match on.
		if serieconfig.TvdbID != 0 {
			database.Scanrowsdyn(
				false,
				"select count() from dbseries where thetvdb_id = ?",
				&count,
				&serieconfig.TvdbID,
			)
		} else if dbserie.ID = findDbserieByName(&serieconfig.Name, new(int(0))); dbserie.ID != 0 {
			count = 1
		}

		if count == 0 {
			if !addnew {
				return logger.ErrNotAllowed
			}

			insertdbserie(serieconfig, &dbserie)

			if dbserie.ID != 0 {
				dbserieadded = true
			}
		} else if count >= 1 && serieconfig.TvdbID != 0 {
			database.Scanrowsdyn(
				false,
				database.QueryDbseriesGetIDByTvdb,
				&dbserie.ID,
				&serieconfig.TvdbID,
			)
		}

		if dbserie.ID != 0 {
			for alternateNameIndex3 := range serieconfig.AlternateName {
				addalternateserietitle(&dbserie.ID, &serieconfig.AlternateName[alternateNameIndex3])
			}
		}

		if dbserie.ID != 0 && (dbserieadded || !addnew) && serieconfig.TvdbID != 0 {
			// Update Metadata
			err := dbserie.GetDbserieByIDP(&dbserie.ID)
			if err != nil {
				return logger.ErrNotFoundDbserie
			}

			if dbserie.Seriename == "" {
				dbserie.Seriename = serieconfig.Name
			}

			// A value the series file sets explicitly wins (e.g. switching
			// a series to "title"); otherwise it only fills an empty one.
			if dbserie.Identifiedby == "" ||
				(serieconfig.Explicit.Has(config.ManualKeyIdentifiedby) && serieconfig.Identifiedby != "") {
				dbserie.Identifiedby = serieconfig.Identifiedby
			}

			if !dbserieadded &&
				logger.TimeAfter(dbserie.UpdatedAt, logger.TimeGetNow().Add(-1*time.Hour)) {
				// update only if updated more than an hour ago
				logger.Logtype("debug", 1).
					Int(logger.StrTvdb, serieconfig.TvdbID).
					Msg("Skipped update metadata for dbserie")
			} else {
				logger.Logtype("debug", 1).
					Int(logger.StrTvdb, serieconfig.TvdbID).
					Msg("Get metadata for")

				// Always the source's default language (English), like the
				// manual refreshes: a series can be in groups of different
				// metadata languages, and its texts in those languages are
				// metadata_translations (TranslateSerie below). Fetching in
				// the importing group's language made the stored texts flip
				// with every import.
				tbl := metadata.SerieGetMetadata(
					&dbserie,
					"",
					cfgp.MetadataLanguage,
					config.GetSettingsGeneral().SerieMetaSourceTmdb,
					config.GetSettingsGeneral().SerieMetaSourceTrakt,
					!addnew,
					serieconfig.AlternateName,
				)
				database.ExecN(
					"update dbseries SET Seriename = ?, Season = ?, Status = ?, Firstaired = ?, Network = ?, Runtime = ?, Language = ?, Genre = ?, Overview = ?, Rating = ?, Siterating = ?, Siterating_Count = ?, Slug = ?, Trakt_ID = ?, Imdb_ID = ?, Thetvdb_ID = ?, Freebase_M_ID = ?, Freebase_ID = ?, Tvrage_ID = ?, Facebook = ?, Instagram = ?, Twitter = ?, Banner = ?, Poster = ?, Fanart = ?, Identifiedby = ? where id = ?",
					&dbserie.Seriename,
					&dbserie.Season,
					&dbserie.Status,
					&dbserie.Firstaired,
					&dbserie.Network,
					&dbserie.Runtime,
					&dbserie.Language,
					&dbserie.Genre,
					&dbserie.Overview,
					&dbserie.Rating,
					&dbserie.Siterating,
					&dbserie.SiteratingCount,
					&dbserie.Slug,
					&dbserie.TraktID,
					&dbserie.ImdbID,
					&dbserie.ThetvdbID,
					&dbserie.FreebaseMID,
					&dbserie.FreebaseID,
					&dbserie.TvrageID,
					&dbserie.Facebook,
					&dbserie.Instagram,
					&dbserie.Twitter,
					&dbserie.Banner,
					&dbserie.Poster,
					&dbserie.Fanart,
					&dbserie.Identifiedby,
					&dbserie.ID,
				)
				database.Scanrowsdyn(
					false,
					"select count() from dbserie_alternates where dbserie_id = ?",
					&count,
					&dbserie.ID,
				)

				titles := database.GetrowsN[database.DbstaticOneStringOneUInt](
					false,
					count+10,
					"select title, id from dbserie_alternates where dbserie_id = ?",
					&dbserie.ID,
				)

				if config.GetSettingsGeneral().SerieAlternateTitleMetaSourceImdb &&
					dbserie.ImdbID != "" {
					dbserie.ImdbID = logger.AddImdbPrefix(dbserie.ImdbID)

					arr := database.Getrowssize[database.DbstaticThreeString](
						true,
						"select count() from imdb_akas where tconst = ?",
						"select title, region, slug from imdb_akas where tconst = ?",
						&dbserie.ImdbID,
					)
					for elementIndex := range arr {
						if database.GetDBStaticOneStringOneIntIdx(
							titles,
							arr[elementIndex].Str1,
						) != -1 {
							continue
						}

						if logger.SlicesContainsI(
							serieconfig.DisallowedName,
							arr[elementIndex].Str1,
						) {
							continue
						}

						if cfgp.TitleRegionAllowed(arr[elementIndex].Str2) {
							titles = append(
								titles,
								database.DbstaticOneStringOneUInt{
									Num: dbserie.ID,
									Str: arr[elementIndex].Str1,
								},
							)
							addalternateserietitle(
								&dbserie.ID,
								&arr[elementIndex].Str1,
								&arr[elementIndex].Str2,
							)
						}
					}
				}

				if config.GetSettingsGeneral().SerieAlternateTitleMetaSourceTrakt &&
					(dbserie.TraktID != 0 || dbserie.ImdbID != "") {
					tbl := providers.TraktSerieAliases(context.Background(), dbserie.TraktID)
					for tblIndex := range tbl {
						if database.GetDBStaticOneStringOneIntIdx(
							titles,
							tbl[tblIndex].Title,
						) != -1 {
							continue
						}

						if logger.SlicesContainsI(serieconfig.DisallowedName, tbl[tblIndex].Title) {
							continue
						}

						if cfgp.TitleRegionAllowed(tbl[tblIndex].ISO3166_1) {
							titles = append(
								titles,
								database.DbstaticOneStringOneUInt{
									Num: dbserie.ID,
									Str: tbl[tblIndex].Title,
								},
							)
							addalternateserietitle(
								&dbserie.ID,
								&tbl[tblIndex].Title,
								&tbl[tblIndex].ISO3166_1,
							)
						}
					}
				}

				for tblIndex2 := range tbl {
					if database.GetDBStaticOneStringOneIntIdx(titles, tbl[tblIndex2]) != -1 {
						continue
					}

					addalternateserietitle(&dbserie.ID, &tbl[tblIndex2])

					titles = append(
						titles,
						database.DbstaticOneStringOneUInt{Num: dbserie.ID, Str: tbl[tblIndex2]},
					)
				}

				if database.GetDBStaticOneStringOneIntIdx(titles, serieconfig.Name) == -1 {
					addalternateserietitle(&dbserie.ID, &serieconfig.Name)

					titles = append(
						titles,
						database.DbstaticOneStringOneUInt{Num: dbserie.ID, Str: serieconfig.Name},
					)
				}

				if database.GetDBStaticOneStringOneIntIdx(titles, dbserie.Seriename) == -1 {
					addalternateserietitle(&dbserie.ID, &dbserie.Seriename)
				}

				for disallowedNameIndex := range serieconfig.DisallowedName {
					database.ExecN(
						"delete from dbserie_alternates where dbserie_id = ? and title = ? COLLATE NOCASE",
						&dbserie.ID,
						&serieconfig.DisallowedName[disallowedNameIndex],
					)
				}

				if (checkall || dbserieadded || !addnew) &&
					(serieconfig.Source == "" || strings.EqualFold(serieconfig.Source, logger.StrTvdb)) {
					logger.Logtype("debug", 1).
						Int(logger.StrTvdb, serieconfig.TvdbID).
						Msg("Get episodes for")

					// TVDB lists the episodes when it is a source; the other
					// sources fill gaps in serie_meta_source_priority order.
					priorities := config.GetSettingsGeneral().SerieMetaSourcePriority

					var episodes map[string]*collectedEpisode

					if dbserie.ThetvdbID != 0 && slices.Contains(priorities, logger.StrTvdb) {
						var err error

						episodes, err = collectTvdbSeriesEpisodes(dbserie.ThetvdbID)
						if err != nil {
							// Genuine fetch failure (network/auth/etc) - do not treat as
							// "series has zero episodes". Skip this series for this run
							// so it gets retried on a later scheduled import instead of
							// permanently under-collecting episodes.
							logger.Logtype("warn", 1).
								Int(logger.StrTvdb, dbserie.ThetvdbID).
								Str(logger.StrSeries, serieconfig.Name).
								Err(err).
								Msg("Skipping series this run: failed to collect TVDB episodes")

							return err
						}
					} else {
						episodes = make(map[string]*collectedEpisode)
					}

					for priorityIndex := range priorities {
						source := priorities[priorityIndex]
						switch source {
						case "trakt":
							if config.GetSettingsGeneral().SerieMetaSourceTrakt &&
								dbserie.ImdbID != "" {
								mergeTraktIntoCollectedEpisodes(dbserie.ImdbID, episodes)
							}

						case "plex", "jellyfin":
							mergeMediaServerIntoCollectedEpisodes(
								source,
								dbserie.ImdbID,
								dbserie.ThetvdbID,
								episodes,
							)
						}
					}

					// Write all collected episodes to the database
					writeCollectedEpisodesToDB(episodes, &dbserie.ID)
					metadata.TranslateSerie(context.Background(), &dbserie)
				}
			}
		}
	}

	if dbserie.ID == 0 {
		return logger.ErrNotFoundDbserie
	}

	if dbserieadded {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbserie.ID)
	}

	if addnew {
		// Add Entry in SeriesTable
		if listid == -1 {
			return logger.ErrListnameEmpty
		}

		arr := database.Getrowssize[database.DbstaticOneStringOneInt](
			false,
			database.QuerySeriesCountByDBID,
			"select lower(listname), id from series where dbserie_id = ?",
			&dbserie.ID,
		)
		// Check every ignore list before replacing anything, so a skip can't
		// leave the rows seen before it already moved to this list.
		for elementIndex2 := range arr {
			if logger.SlicesContainsI(cfgp.Lists[listid].IgnoreMapLists, arr[elementIndex2].Str) {
				return errSeriesSkipped
			}
		}

		var replaced bool

		for elementIndex3 := range arr {
			if !logger.SlicesContainsI(cfgp.Lists[listid].ReplaceMapLists, arr[elementIndex3].Str) {
				continue
			}

			if cfgp.Lists[listid].TemplateQuality == "" {
				database.ExecN(
					"update series SET listname = ? where id = ?",
					&cfgp.Lists[listid].Name,
					&arr[elementIndex3].Num,
				)
			} else {
				database.ExecN(
					"update series SET listname = ?, quality_profile = ? where id = ?",
					&cfgp.Lists[listid].Name,
					&cfgp.Lists[listid].TemplateQuality,
					&arr[elementIndex3].Num,
				)
			}

			replaced = true
		}

		if replaced {
			database.RefreshMediaCacheList(config.MediaTypeSeries, true)
		}

		if !existsInConfigList("series", "dbserie_id", &dbserie.ID, cfgp) &&
			!excludedFromImport(new("series"), cfgp, &dbserie.ID) {
			logger.Logtype("debug", 2).
				Str(logger.StrListname, cfgp.Lists[listid].Name).
				Int(logger.StrTvdb, serieconfig.TvdbID).
				Msg("Add series for")

			serieAliases := logger.JoinStringsSepSkipEmpty(serieconfig.AlternateName, ",")

			// Store the wanted quality on the series row: the list's quality
			// template wins, falling back to the media group's default. Episodes
			// created below inherit this instead of re-deriving it.
			serieQuality := cfgp.Lists[listid].TemplateQuality
			if serieQuality == "" {
				serieQuality = cfgp.TemplateQuality
			}

			serieid, err := database.ExecNid(
				"Insert into series (dbserie_id, listname, rootpath, aliases, search_specials, dont_search, dont_upgrade, quality_profile) values (?, ?, ?, ?, ?, ?, ?, ?)",
				&dbserie.ID,
				&cfgp.Lists[listid].Name,
				&serieconfig.Target,
				&serieAliases,
				&serieconfig.SearchSpecials,
				&serieconfig.DontSearch,
				&serieconfig.DontUpgrade,
				&serieQuality,
			)
			if err != nil {
				return err
			}

			if config.GetSettingsGeneral().UseMediaCache {
				database.AppendCacheTwoInt(
					logger.CacheSeries,
					syncops.DbstaticOneStringTwoInt{
						Str:  cfgp.Lists[listid].Name,
						Num1: dbserie.ID,
						Num2: logger.Int64ToUint(serieid),
					},
				)
			}

			NotifyAdded(cfgp, providers.EventAddedToList, cfgp.Lists[listid].Name, dbserie.ID)
		} else {
			serieAliases := logger.JoinStringsSepSkipEmpty(serieconfig.AlternateName, ",")
			database.ExecN(
				"update series SET aliases=?, search_specials=?, dont_search=?, dont_upgrade=? where dbserie_id = ? and listname = ? COLLATE NOCASE",
				&serieAliases,
				&serieconfig.SearchSpecials,
				&serieconfig.DontSearch,
				&serieconfig.DontUpgrade,
				&dbserie.ID,
				&cfgp.Lists[listid].Name,
			)
		}
	}

	dbseries := database.Getrowssize[uint](
		false,
		database.QueryDbserieEpisodesCountByDBID,
		"select id from dbserie_episodes where dbserie_id = ?",
		&dbserie.ID,
	)
	episodes := database.Getrowssize[database.DbstaticTwoUint](
		false,
		"select count() from serie_episodes where dbserie_id = ?",
		"select dbserie_episode_id, serie_id from serie_episodes where dbserie_id = ?",
		&dbserie.ID,
	)

	// Set of existing (dbserie_episode_id, serie_id) links for O(1) lookups -
	// the previous nested linear scan was O(series x dbepisodes x episodes).
	existingEpisodes := make(map[database.DbstaticTwoUint]struct{}, len(episodes))
	for episodeIndex := range episodes {
		existingEpisodes[episodes[episodeIndex]] = struct{}{}
	}

	arr := database.Getrowssize[uint](
		false,
		database.QuerySeriesCountByDBID,
		"select id from series where dbserie_id = ?",
		&dbserie.ID,
	)
	for elementIndex4 := range arr {
		// The series row carries the wanted quality for its list/config; this is
		// authoritative and correct even when a different config is doing the import.
		quality := database.Getdatarow[string](
			false,
			"select quality_profile from series where id = ?",
			&arr[elementIndex4],
		)

		if quality == "" {
			// Legacy series rows (added before quality_profile existed) reuse an
			// existing episode's quality if present.
			quality = database.Getdatarow[string](
				false,
				"select quality_profile from serie_episodes where serie_id = ? and quality_profile != '' and quality_profile is not NULL limit 1",
				&arr[elementIndex4],
			)
		}

		if quality == "" {
			// Last resort: the list's quality template, then the media group default.
			quality = cfgp.TemplateQuality

			listname := database.Getdatarow[string](
				false,
				"select listname from series where id = ?",
				&arr[elementIndex4],
			)
			if lid := cfgp.GetMediaListsEntryListID(listname); lid >= 0 &&
				cfgp.Lists[lid].TemplateQuality != "" {
				quality = cfgp.Lists[lid].TemplateQuality
			}
		}

		// One transaction for all missing-episode inserts of this series -
		// per-statement implicit transactions pay a full fsync each.
		_ = database.ExecNTx(func(exec func(querystring string, args ...any) error) error {
			for idxdb := range dbseries {
				key := database.DbstaticTwoUint{Num1: dbseries[idxdb], Num2: arr[elementIndex4]}
				if _, exists := existingEpisodes[key]; exists {
					continue
				}

				_ = exec(
					"Insert into serie_episodes (dbserie_id, serie_id, missing, quality_profile, dbserie_episode_id) values (?, ?, 1, ?, ?)",
					&dbserie.ID,
					&arr[elementIndex4],
					&quality,
					&dbseries[idxdb],
				)
			}

			return nil
		})
	}

	return nil
}

// findDbserieByName looks up a dbseries row by name. When tvdbID is set, rows
// carrying a different TVDB id are excluded so remakes/same-named shows with
// their own TVDB entry are not collapsed into one; a row with the same id wins.
func findDbserieByName(name *string, tvdbID *int) uint {
	if (*name) == "" {
		return 0
	}

	return database.Getdatarow[uint](
		false,
		`select id from dbseries where seriename = ? COLLATE NOCASE
		 and (? = 0 or thetvdb_id = 0 or thetvdb_id is null or thetvdb_id = ?)
		 order by (thetvdb_id = ?) desc, id limit 1`,
		name,
		tvdbID,
		tvdbID,
		tvdbID,
	)
}

// insertdbserie inserts a new dbseries row into the dbseries table.
// It takes the name, aliases slice, TheTVDB ID and identifiedby string as parameters.
// It inserts a new row into the dbseries table with those values.
// It returns the auto generated uint ID for the new row.
// It also handles caching and inserting alternate names.
func insertdbserie(serieconfig *config.ManualConfig, dbserie *database.Dbserie) {
	if serieconfig.TvdbID != 0 {
		database.Scanrowsdyn(
			false,
			database.QueryDbseriesGetIDByTvdb,
			&dbserie.ID,
			&serieconfig.TvdbID,
		)
	}

	if dbserie.ID == 0 {
		dbserie.ID = findDbserieByName(&serieconfig.Name, &serieconfig.TvdbID)
		if dbserie.ID != 0 && serieconfig.TvdbID != 0 {
			// Claim a same-named row that had no TVDB id yet.
			database.ExecN(
				"update dbseries set thetvdb_id = ? where id = ? and (thetvdb_id = 0 or thetvdb_id is null)",
				&serieconfig.TvdbID,
				&dbserie.ID,
			)
		}
	}

	if dbserie.ID >= 1 {
		return
	}

	logger.Logtype("debug", 1).
		Int(logger.StrTvdb, serieconfig.TvdbID).
		Msg("Insert dbseries for")

	inres, err := database.ExecNid(
		"insert into dbseries (seriename, thetvdb_id, identifiedby) values (?, ?, ?)",
		&serieconfig.Name,
		&serieconfig.TvdbID,
		&serieconfig.Identifiedby,
	)
	if err != nil {
		dbserie.ID = 0
		return
	}

	dbserie.ID = logger.Int64ToUint(inres)

	if config.GetSettingsGeneral().UseMediaCache {
		database.AppendCacheThreeString(
			logger.CacheDBSeries,
			syncops.DbstaticThreeStringTwoInt{
				Str1: serieconfig.Name,
				Str2: logger.StringToSlugCached(serieconfig.Name),
				Num2: dbserie.ID,
			},
		)
	}

	for alternateNameIndex := range serieconfig.AlternateName {
		if serieconfig.AlternateName[alternateNameIndex] == "" {
			continue
		}

		addalternateserietitle(&dbserie.ID, &serieconfig.AlternateName[alternateNameIndex])
	}

	addalternateserietitle(&dbserie.ID, &serieconfig.Name)
}

// addAlternateSerieTitle adds an alternate title for the given series ID.
// It checks if the title already exists for that ID, and if not, inserts
// it into the dbserie_alternates table. The region parameter indicates
// the language/region for the title. It also adds the title to the cache
// if enabled.
func addalternateserietitle(dbserieid *uint, title *string, regionin ...*string) {
	if database.Getdatarow[uint](
		false,
		"select count() from dbserie_alternates where dbserie_id = ? and title = ? COLLATE NOCASE",
		dbserieid,
		title,
	) != 0 {
		return
	}

	slug := logger.StringToSlugCachedP(title)

	if len(regionin) > 0 {
		database.ExecN(
			"Insert into dbserie_alternates (title, slug, dbserie_id, region) values (?, ?, ?, ?)",
			title,
			&slug,
			dbserieid,
			regionin[0],
		)
	} else {
		database.ExecN(
			"Insert into dbserie_alternates (title, slug, dbserie_id) values (?, ?, ?)",
			title,
			&slug,
			dbserieid,
		)
	}

	if config.GetSettingsGeneral().UseMediaCache {
		database.AppendCacheTwoString(
			logger.CacheDBSeriesAlt,
			syncops.DbstaticTwoStringOneInt{Str1: *title, Str2: slug, Num: *dbserieid},
		)
	}
}

// GetImportJobRunning returns the import job running SyncMap for syncops registration.
func GetImportJobRunning() *syncops.SyncMap[struct{}] {
	return importJobRunning
}
