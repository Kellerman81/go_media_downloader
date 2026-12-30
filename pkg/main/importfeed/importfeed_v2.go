package importfeed

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/metadata"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

// -----------------------------------------------------------------------------
// Common Errors
// -----------------------------------------------------------------------------

var (
	errBookIgnored      = errors.New("book ignored")
	errAudiobookIgnored = errors.New("audiobook ignored")
	errAlbumIgnored     = errors.New("album ignored")
	errArtistIgnored    = errors.New("artist ignored")
	// errAuthorIgnored            = errors.New("author ignored").
	errIsbnEmpty              = errors.New("isbn empty")
	errBookNotFoundInDatabase = errors.New("book not found in database")
	// errAuthorIdentifierEmpty    = errors.New("author identifier empty")
	// errAuthorNotFoundInDatabase = errors.New("author not found in database").
	errAsinEmpty                = errors.New("asin empty")
	errAudiobookNotFoundInDB    = errors.New("audiobook not found in database")
	errAlbumIdentifierEmpty     = errors.New("album identifier empty")
	errAlbumNotFoundInDatabase  = errors.New("album not found in database")
	errArtistIdentifierEmpty    = errors.New("artist identifier empty")
	errArtistNotFoundInDatabase = errors.New("artist not found in database")
	// errUseJobImportDBSeries     = errors.New("use JobImportDBSeries for series")
	// errUnsupportedMediaType     = errors.New("unsupported media type").

	// The registry's shared instance, so imports, metadata refreshes and the web
	// UI all go through one MusicBrainz rate limiter.
	getMusicBrainzProvider = providers.SharedMusicBrainz
)

// -----------------------------------------------------------------------------
// Generic Import Helper Functions
// -----------------------------------------------------------------------------

// ImportConfig contains common configuration for import operations.
type ImportConfig struct {
	MediaType      uint
	Cfgp           *config.MediaTypeConfig
	ListID         int
	AddNew         bool
	UpdateMetadata bool
}

// ImportResult contains the result of an import operation.
type ImportResult struct {
	DBID       uint
	Added      bool
	Updated    bool
	Error      error
	Identifier string // ISBN, ASIN, MusicBrainz ID, etc.
}

// jobImportEntryByList is the shared implementation for the JobImport*ByList family.
// itemLabel is used as the log field key ("book", "audiobook", "album"),
// idFieldName as the error-log key ("isbn", "asin", "musicbrainz_id"),
// and ignoredErr is the sentinel that suppresses the error log.
func jobImportEntryByList(
	ctx context.Context,
	entry string,
	idx int,
	listid int,
	itemLabel, idFieldName, importMsg string,
	ignoredErr error,
	importFn func() (uint, error),
) error {
	if listid == -1 {
		return errListidNotSet
	}

	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	logger.Logtype("info", 0).
		Str(itemLabel, entry).
		Int(logger.StrRow, idx).
		Msg(importMsg)

	_, err := importFn()
	recordImportResult(ctx, err, ignoredErr, errJobRunning)

	if err != nil && !errors.Is(err, ignoredErr) {
		logger.Logtype("error", 1).
			Str(idFieldName, entry).
			Err(err).
			Msg("Import/Update Failed")

		return err
	}

	return nil
}

// checkaddTrackerEntry is the shared implementation for CheckaddAuthorEntry and
// CheckaddArtistEntry.  table and idCol are the DB table / column for the tracker
// row (e.g. "authors" / "dbauthor_id").
func checkaddTrackerEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	table, idCol string,
	trackMode string,
	dontSearch *bool,
) error {
	if cfgplist == nil || cfgplist.Name == "" {
		return logger.ErrListnameEmpty
	}

	// Deny a second tracker row from a sibling list of the same media group config.
	if existsInConfigList(table, idCol, dbid, cfgp) {
		return nil
	}

	mode := cmp.Or(trackMode, "all")

	if _, err := database.ExecNid(
		logger.JoinStrings(
			"Insert into ",
			table,
			" (listname, ",
			idCol,
			", track_mode, dont_search) values (?, ?, ?, ?)",
		),
		&cfgplist.Name,
		dbid,
		&mode,
		dontSearch,
	); err != nil {
		return err
	}

	return nil
}

// mediaListEntrySpec parameterises the checkaddMediaEntry helper for different
// media types (audiobooks / albums).
type mediaListEntrySpec struct {
	table           string // row table:  "audiobooks" / "albums"
	idCol           string // FK column:  "dbaudiobook_id" / "dbalbum_id"
	ignoredErr      error
	joinTable       string // e.g. "dbaudiobook_authors" / "dbalbum_artists"
	joinParentCol   string // e.g. "dbauthor_id" / "dbartist_id"
	parentTable     string // "authors" / "artists"
	parentIDCol     string // "dbauthor_id" / "dbartist_id"
	parentTrackMode string // inserted into track_mode column
	parentLabel     string // "author" / "artist" (for logs)
	fnLabel         string // calling function name (for logs)
	logItemType     string // "Audiobook" / "Album" (for logs)
	itemInsertSQL   string // full INSERT INTO audiobooks/albums SQL
	idFieldName     string // "asin" / "identifier" (for logs)
	cacheKey        string // "CacheAudiobook" / "CacheAlbum"
	// trackedParentID, when set, is used as the item's tracked parent instead
	// of resolving the first linked author/artist.
	trackedParentID uint
}

// checkaddMediaEntry is the shared implementation for CheckaddAudiobookEntry and
// CheckaddAlbumEntry.
func checkaddMediaEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	idValue string,
	s mediaListEntrySpec,
) error {
	if cfgplist == nil || cfgplist.Name == "" {
		return logger.ErrListnameEmpty
	}

	if excludedFromImport(new(strings.ToLower(s.logItemType)), cfgp, dbid) {
		return nil
	}

	var getcount uint

	if cfgplist.IgnoreMapListsLen >= 1 {
		args := logger.PLArrAny.Get()
		for ignoreMapListIndex := range cfgplist.IgnoreMapLists {
			args.Arr = append(args.Arr, &cfgplist.IgnoreMapLists[ignoreMapListIndex])
		}

		args.Arr = append(args.Arr, dbid)
		database.ScanrowsNArr(
			false,
			logger.JoinStrings(
				logger.JoinStrings("select count() from ", s.table, " where listname in (?"),
				cfgplist.IgnoreMapListsQu,
				logger.JoinStrings(") and ", s.idCol, " = ?"),
			),
			&getcount,
			args.Arr,
		)
		logger.PLArrAny.Put(args)

		if getcount >= 1 {
			return s.ignoredErr
		}
	}

	if replaceListEntries(s.table, s.idCol, dbid, cfgplist) {
		database.RefreshMediaCacheList(cfgp.IsType, true)
	}

	// Deny a second insert from a sibling list of the same media group config.
	getcount = 0
	if existsInConfigList(s.table, s.idCol, dbid, cfgp) {
		getcount = 1
	}

	if getcount == 0 {
		logger.Logtype("debug", 1).
			Str(s.idFieldName, idValue).
			Msg(logger.JoinStrings("Insert ", s.logItemType, " for"))

		var parentID uint

		// Comics have no tracked parent (no join table).
		if s.joinTable != "" {
			database.Scanrowsdyn(false,
				logger.JoinStrings(
					"SELECT ",
					s.joinParentCol,
					" FROM ",
					s.joinTable,
					" WHERE ",
					s.idCol,
					" = ? ORDER BY position ASC LIMIT 1",
				),
				&parentID, dbid)
		}

		logger.Logtype("debug", 1).
			Uint(logger.JoinStrings("db", s.logItemType, "_id"), *dbid).
			Uint(logger.JoinStrings(s.parentLabel, "_id"), parentID).
			Msg(logger.JoinStrings(s.fnLabel, ": Found ", s.parentLabel, " from ", s.joinTable))

		trackedParentID := s.trackedParentID
		if trackedParentID == 0 && parentID > 0 {
			// One tracked parent per media group config: reuse a sibling list's row.
			trackedParentID = trackedIDInConfigList(
				s.parentTable, s.parentIDCol, &parentID, cfgp, &cfgplist.Name,
			)

			if trackedParentID == 0 {
				result, err := database.ExecNid(
					logger.JoinStrings(
						"INSERT INTO ",
						s.parentTable,
						" (",
						s.parentIDCol,
						", listname, track_mode, dont_search) VALUES (?, ?, ?, 0)",
					),
					&parentID,
					&cfgplist.Name,
					s.parentTrackMode,
				)
				if err == nil {
					trackedParentID = logger.Int64ToUint(result)
					logger.Logtype("debug", 1).
						Uint(logger.JoinStrings("tracked_", s.parentLabel, "_id"), trackedParentID).
						Str("listname", cfgplist.Name).
						Msg(logger.JoinStrings(s.fnLabel, ": Created tracked ", s.parentLabel))
				} else {
					logger.Logtype("error", 1).
						Err(err).
						Uint(logger.JoinStrings(s.parentLabel, "_id"), parentID).
						Msg(logger.JoinStrings(s.fnLabel, ": Failed to create tracked ", s.parentLabel))
				}
			} else {
				logger.Logtype("debug", 1).
					Uint(logger.JoinStrings("tracked_", s.parentLabel, "_id"), trackedParentID).
					Msg(logger.JoinStrings(s.fnLabel, ": Found existing tracked ", s.parentLabel))
			}
		}

		logger.Logtype("debug", 1).
			Uint(logger.JoinStrings("tracked_", s.parentLabel, "_id"), trackedParentID).
			Msg(logger.JoinStrings(s.fnLabel, ": Inserting ", s.logItemType, " with ", s.parentLabel, "_id"))

		// An empty list template means the group's, as for series.
		quality := cmp.Or(cfgplist.TemplateQuality, cfgp.TemplateQuality)

		args := []any{&cfgplist.Name, dbid, &quality}
		if s.joinTable != "" {
			args = append(args, &trackedParentID)
		}

		mediaid, err := database.ExecNid(s.itemInsertSQL, args...)
		if err != nil {
			return err
		}

		if config.GetSettingsGeneral().UseMediaCache {
			database.AppendCacheTwoInt(
				s.cacheKey,
				syncops.DbstaticOneStringTwoInt{
					Str:  cfgplist.Name,
					Num1: *dbid,
					Num2: logger.Int64ToUint(mediaid),
				},
			)
		}

		NotifyAdded(cfgp, providers.EventAddedToList, cfgplist.Name, *dbid)
	}

	return nil
}

// importJobTTL bounds how long an import-job key stays claimed. A crashed or
// hung import would otherwise block re-imports of that identifier until restart.
const importJobTTL = 30 * time.Minute

// startJobIfAbsent atomically claims the import-job key and returns true.
// Returns false when an import for the same identifier is already running.
// This replaces the racy Check-then-Add pattern: with concurrent imports of
// the same identifier, exactly one caller wins.
func startJobIfAbsent(identifier string) bool {
	return importJobRunning.AddIfAbsent(
		identifier,
		struct{}{},
		time.Now().Add(importJobTTL).UnixNano(),
	)
}

// endJob marks a job as completed. The delete operates directly on the map
// (its methods are mutex-protected) - a queued MapTypeStructEmpty delete is
// routed to whichever map is registered under that type and historically
// never reached importJobRunning, leaving entries to linger until their TTL
// and wrongly blocking re-imports.
func endJob(identifier string) {
	importJobRunning.Delete(identifier)
}

// shouldUpdateMetadata checks if metadata should be updated based on last update time.
func shouldUpdateMetadata(updatedAt time.Time) bool {
	return !logger.TimeAfter(updatedAt, logger.TimeGetNow().Add(-1*time.Hour))
}

// -----------------------------------------------------------------------------
// Book Import Functions
// -----------------------------------------------------------------------------

// BookConfig represents configuration for importing a book.
type BookConfig struct {
	ISBN13        string
	ISBN10        string
	ASIN          string
	Title         string
	Author        string
	GoodreadsID   string
	OpenlibraryID string
	AlternateName []string
	Target        string
	DontSearch    bool
	DontUpgrade   bool
}

// JobImportBooksByList imports or updates a list of books in parallel.
func JobImportBooksByList(
	ctx context.Context,
	entry string,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) error {
	return jobImportEntryByList(ctx, entry, idx, listid,
		"book", "isbn", "Import/Update Book", errBookIgnored,
		func() (uint, error) { return JobImportBooks(ctx, new(entry), cfgp, listid, addnew) },
	)
}

// JobImportBooks imports a book into the database and specified list given its ISBN.
func JobImportBooks(
	ctx context.Context,
	isbn *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) (uint, error) {
	return jobImportBooks(ctx, isbn, cfgp, listid, addnew, false)
}

// JobRefreshBooks re-reads the metadata of an existing entry even when it
// was updated within the last hour (a manual refresh, as for movies).
func JobRefreshBooks(
	ctx context.Context,
	isbn *string,
	cfgp *config.MediaTypeConfig,
	listid int,
) (uint, error) {
	return jobImportBooks(ctx, isbn, cfgp, listid, false, true)
}

func jobImportBooks(
	ctx context.Context,
	isbn *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew, force bool,
) (uint, error) {
	if cfgp.Name == "" {
		return 0, logger.ErrCfgpNotFound
	}

	if *isbn == "" {
		return 0, errIsbnEmpty
	}

	if !startJobIfAbsent(*isbn) {
		return 0, errJobRunning
	}

	defer endJob(*isbn)

	var (
		dbbookadded bool
		dbbook      database.Dbbook
	)

	// Try to find existing book by ISBN
	dbbook.ID = BookFindDBIDByISBN(isbn)

	checkdbbook := dbbook.ID >= 1

	if listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from books where dbbook_id in (Select id from dbbooks where isbn_13=? or isbn_10=?)",
				isbn,
				isbn,
			),
		)
	}

	if !checkdbbook && addnew {
		if listid == -1 {
			return 0, logger.ErrCfgpNotFound
		}

		// Check if book already exists
		if database.Getdatarow[uint](
			false,
			"select id from dbbooks where isbn_13 = ? or isbn_10 = ?",
			isbn, isbn,
		) == 0 {
			logger.Logtype("debug", 1).
				Str("job", *isbn).
				Msg("Insert dbbook for")

			isbnCol := "isbn_13"
			if len(strings.ReplaceAll(*isbn, "-", "")) == 10 {
				isbnCol = "isbn_10"
			}

			dbresult, err := database.ExecNid(
				logger.JoinStrings("insert into dbbooks (", isbnCol, ") VALUES (?)"),
				isbn,
			)
			if err != nil {
				return 0, err
			}

			dbbook.ID = logger.Int64ToUint(dbresult)
			dbbookadded = true
		}
	}

	if dbbook.ID == 0 {
		dbbook.ID = BookFindDBIDByISBN(isbn)
	}

	if dbbook.ID == 0 {
		return 0, errBookNotFoundInDatabase
	}

	// Update metadata if needed
	if dbbookadded || !addnew {
		logger.Logtype("debug", 1).
			Str("job", *isbn).
			Msg("Get metadata for")

		err := dbbook.GetDbbookByIDP(&dbbook.ID)
		if err != nil {
			return 0, errBookIgnored
		}

		if dbbook.ISBN13 == "" && dbbook.ISBN10 == "" {
			if len(strings.ReplaceAll(*isbn, "-", "")) == 10 {
				dbbook.ISBN10 = *isbn
			} else {
				dbbook.ISBN13 = *isbn
			}
		}

		if !dbbookadded && !force && !shouldUpdateMetadata(dbbook.UpdatedAt) {
			logger.Logtype("debug", 1).
				Str("job", *isbn).
				Msg("Skipped update metadata for dbbook")
		} else {
			metadata.BookGetMetadata(ctx, &dbbook, true)
			updateDbbook(&dbbook)

			if dbbook.ID != 0 {
				TranslateBook(ctx, &dbbook.ID)
			}
		}
	}

	if dbbookadded {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbbook.ID)
	}

	if !addnew {
		return dbbook.ID, nil
	}

	if dbbook.ID == 0 {
		dbbook.ID = BookFindDBIDByISBN(isbn)
		if dbbook.ID == 0 {
			return 0, logger.ErrNotFoundBook
		}
	}

	if listid == -1 {
		return 0, logger.ErrListnameEmpty
	}

	err := CheckaddBookEntry(&dbbook.ID, cfgp, &cfgp.Lists[listid], *isbn)
	if err != nil {
		return 0, err
	}

	return dbbook.ID, nil
}

// BookFindDBIDByISBN looks up the database ID for a book by its ISBN.
func BookFindDBIDByISBN(isbn *string) uint {
	return database.Getdatarow[uint](
		false,
		"select id from dbbooks where isbn_13 = ? or isbn_10 = ?",
		isbn, isbn,
	)
}

// CheckaddBookEntry checks if a book should be added to the given list.
// Insertion is denied when the book already exists under any sibling list of
// cfgp (one entry per media group config).
func CheckaddBookEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	isbn string,
) error {
	return checkaddMediaEntry(dbid, cfgp, cfgplist, isbn, bookEntrySpec())
}

func bookEntrySpec() mediaListEntrySpec {
	return mediaListEntrySpec{
		table:           "books",
		idCol:           "dbbook_id",
		ignoredErr:      errBookIgnored,
		joinTable:       "dbbook_authors",
		joinParentCol:   "dbauthor_id",
		parentTable:     "authors",
		parentIDCol:     "dbauthor_id",
		parentTrackMode: "books",
		parentLabel:     "author",
		fnLabel:         "CheckaddBookEntry",
		logItemType:     "Book",
		itemInsertSQL:   "Insert into books (missing, listname, dbbook_id, quality_profile, author_id) values (1, ?, ?, ?, ?)",
		idFieldName:     "isbn",
		cacheKey:        "CacheBook",
	}
}

// updateDbbook updates the dbbook record in the database.
func updateDbbook(dbbook *database.Dbbook) {
	if dbbook.Slug == "" {
		dbbook.Slug = logger.StringToSlugCached(dbbook.Title)
	}

	database.ExecN(
		"update dbbooks SET title = ?, original_title = ?, isbn_13 = ?, isbn_10 = ?, asin = ?, openlibrary_id = ?, goodreads_id = ?, description = ?, publisher = ?, publish_date = ?, page_count = ?, language = ?, genres = ?, cover_url = ?, dbauthor_id = ?, dbbook_series_id = ?, series_position = ?, average_rating = ?, ratings_count = ?, year = ?, slug = ? where id = ?",
		&dbbook.Title,
		&dbbook.OriginalTitle,
		&dbbook.ISBN13,
		&dbbook.ISBN10,
		&dbbook.ASIN,
		&dbbook.OpenlibraryID,
		&dbbook.GoodreadsID,
		&dbbook.Description,
		&dbbook.Publisher,
		&dbbook.PublishDate,
		&dbbook.PageCount,
		&dbbook.Language,
		&dbbook.Genres,
		&dbbook.CoverURL,
		&dbbook.DbauthorID,
		&dbbook.DbbookSeriesID,
		&dbbook.SeriesPosition,
		&dbbook.AverageRating,
		&dbbook.RatingsCount,
		&dbbook.Year,
		&dbbook.Slug,
		&dbbook.ID,
	)
}

// -----------------------------------------------------------------------------
// Author Import Functions
// -----------------------------------------------------------------------------

// AuthorConfig represents configuration for importing an author.
type AuthorConfig struct {
	Name          string
	GoodreadsID   string
	OpenlibraryID string
	AlternateName []string
	TrackMode     string // "all", "series_only", "manual"
	DontSearch    bool
}

// CheckaddAuthorEntry checks if an author should be added to tracking.
func CheckaddAuthorEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	authorConfig *AuthorConfig,
) error {
	return checkaddTrackerEntry(dbid, cfgp, cfgplist, "authors", "dbauthor_id",
		authorConfig.TrackMode, &authorConfig.DontSearch)
}

// updateDbauthor updates the dbauthor record in the database.
func updateDbauthor(dbauthor *database.Dbauthor) {
	slug := logger.StringToSlugCached(dbauthor.Name)
	database.ExecN(
		"update dbauthors SET name = ?, slug = ?, aliases = ?, bio = ?, birth_date = ?, death_date = ?, goodreads_id = ?, openlibrary_id = ?, website = ?, image_url = ? where id = ?",
		&dbauthor.Name,
		&slug,
		&dbauthor.Aliases,
		&dbauthor.Bio,
		&dbauthor.BirthDate,
		&dbauthor.DeathDate,
		&dbauthor.GoodreadsID,
		&dbauthor.OpenlibraryID,
		&dbauthor.Website,
		&dbauthor.ImageURL,
		&dbauthor.ID,
	)
}

// -----------------------------------------------------------------------------
// Audiobook Import Functions
// -----------------------------------------------------------------------------

// AudiobookConfig represents configuration for importing an audiobook.
type AudiobookConfig struct {
	ASIN          string
	AudibleID     string
	Title         string
	Author        string
	Narrator      string
	AlternateName []string
	Target        string
	DontSearch    bool
	DontUpgrade   bool
}

// JobImportAudiobooksByList imports or updates a list of audiobooks in parallel.
func JobImportAudiobooksByList(
	ctx context.Context,
	entry string,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) error {
	return jobImportEntryByList(ctx, entry, idx, listid,
		"audiobook", "asin", "Import/Update Audiobook", errAudiobookIgnored,
		func() (uint, error) { return JobImportAudiobooks(ctx, new(entry), cfgp, listid, addnew) },
	)
}

// JobImportAudiobooks imports an audiobook into the database given its ASIN.
func JobImportAudiobooks(
	ctx context.Context,
	asin *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) (uint, error) {
	return jobImportAudiobooks(ctx, asin, cfgp, listid, addnew, false)
}

// JobRefreshAudiobooks re-reads the metadata of an existing entry even when it
// was updated within the last hour (a manual refresh, as for movies).
func JobRefreshAudiobooks(
	ctx context.Context,
	asin *string,
	cfgp *config.MediaTypeConfig,
	listid int,
) (uint, error) {
	return jobImportAudiobooks(ctx, asin, cfgp, listid, false, true)
}

func jobImportAudiobooks(
	ctx context.Context,
	asin *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew, force bool,
) (uint, error) {
	if cfgp.Name == "" {
		return 0, logger.ErrCfgpNotFound
	}

	if *asin == "" {
		return 0, errAsinEmpty
	}

	if !startJobIfAbsent(*asin) {
		return 0, errJobRunning
	}

	defer endJob(*asin)

	var (
		dbaudiobookadded bool
		dbaudiobook      database.Dbaudiobook
	)

	// Try to find existing audiobook by ASIN
	dbaudiobook.ID = AudiobookFindDBIDByASIN(asin)

	checkdbaudiobook := dbaudiobook.ID >= 1

	if listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from audiobooks where dbaudiobook_id in (Select id from dbaudiobooks where asin=?)",
				asin,
			),
		)
	}

	if !checkdbaudiobook && addnew {
		if listid == -1 {
			return 0, logger.ErrCfgpNotFound
		}

		if database.Getdatarow[uint](
			false,
			"select id from dbaudiobooks where asin = ?",
			asin,
		) == 0 {
			logger.Logtype("debug", 1).
				Str("job", *asin).
				Msg("Insert dbaudiobook for")

			dbresult, err := database.ExecNid(
				"insert into dbaudiobooks (asin) VALUES (?)",
				asin,
			)
			if err != nil {
				return 0, err
			}

			dbaudiobook.ID = logger.Int64ToUint(dbresult)
			dbaudiobookadded = true
		}
	}

	if dbaudiobook.ID == 0 {
		dbaudiobook.ID = AudiobookFindDBIDByASIN(asin)
	}

	if dbaudiobook.ID == 0 {
		return 0, errAudiobookNotFoundInDB
	}

	// Update metadata if needed
	if dbaudiobookadded || !addnew {
		logger.Logtype("debug", 1).
			Str("job", *asin).
			Msg("Get metadata for")

		err := dbaudiobook.GetDbaudiobookByIDP(&dbaudiobook.ID)
		if err != nil {
			return 0, errAudiobookIgnored
		}

		if dbaudiobook.ASIN == "" {
			dbaudiobook.ASIN = *asin
		}

		if !dbaudiobookadded && !force && !shouldUpdateMetadata(dbaudiobook.UpdatedAt) {
			logger.Logtype("debug", 1).
				Str("job", *asin).
				Msg("Skipped update metadata for dbaudiobook")
		} else {
			metadata.AudiobookGetMetadata(ctx, cfgp, &dbaudiobook, true)
			updateDbaudiobook(&dbaudiobook)
			metadata.TranslateAudiobook(ctx, &dbaudiobook)
		}
	}

	if dbaudiobookadded {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbaudiobook.ID)
	}

	if !addnew {
		return dbaudiobook.ID, nil
	}

	if dbaudiobook.ID == 0 {
		dbaudiobook.ID = AudiobookFindDBIDByASIN(asin)
		if dbaudiobook.ID == 0 {
			return 0, logger.ErrNotFoundAudiobook
		}
	}

	if listid == -1 {
		return 0, logger.ErrListnameEmpty
	}

	err := CheckaddAudiobookEntry(&dbaudiobook.ID, cfgp, &cfgp.Lists[listid], *asin)
	if err != nil {
		return 0, err
	}

	return dbaudiobook.ID, nil
}

// AudiobookFindDBIDByASIN looks up the database ID for an audiobook by its ASIN.
func AudiobookFindDBIDByASIN(asin *string) uint {
	return database.Getdatarow[uint](
		false,
		"select id from dbaudiobooks where asin = ?",
		asin,
	)
}

// CheckaddAudiobookEntry checks if an audiobook should be added to the given list.
func CheckaddAudiobookEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	asin string,
) error {
	return checkaddMediaEntry(dbid, cfgp, cfgplist, asin, audiobookEntrySpec())
}

func audiobookEntrySpec() mediaListEntrySpec {
	return mediaListEntrySpec{
		table:           "audiobooks",
		idCol:           "dbaudiobook_id",
		ignoredErr:      errAudiobookIgnored,
		joinTable:       "dbaudiobook_authors",
		joinParentCol:   "dbauthor_id",
		parentTable:     "authors",
		parentIDCol:     "dbauthor_id",
		parentTrackMode: "audiobooks",
		parentLabel:     "author",
		fnLabel:         "CheckaddAudiobookEntry",
		logItemType:     "Audiobook",
		itemInsertSQL:   "Insert into audiobooks (missing, listname, dbaudiobook_id, quality_profile, author_id) values (1, ?, ?, ?, ?)",
		idFieldName:     "asin",
		cacheKey:        "CacheAudiobook",
	}
}

// updateDbaudiobook updates the dbaudiobook record in the database.
func updateDbaudiobook(dbaudiobook *database.Dbaudiobook) {
	if dbaudiobook.Slug == "" {
		dbaudiobook.Slug = logger.StringToSlugCached(dbaudiobook.Title)
	}

	database.ExecN(
		"update dbaudiobooks SET title = ?, asin = ?, audible_id = ?, runtime_minutes = ?, chapter_count = ?, release_date = ?, publisher = ?, language = ?, abridged = ?, cover_url = ?, sample_url = ?, average_rating = ?, ratings_count = ?, year = ?, slug = ?, dbbook_id = ?, description = ?, series_name = ?, series_position = ? where id = ?",
		&dbaudiobook.Title,
		&dbaudiobook.ASIN,
		&dbaudiobook.AudibleID,
		&dbaudiobook.RuntimeMinutes,
		&dbaudiobook.ChapterCount,
		&dbaudiobook.ReleaseDate,
		&dbaudiobook.Publisher,
		&dbaudiobook.Language,
		&dbaudiobook.Abridged,
		&dbaudiobook.CoverURL,
		&dbaudiobook.SampleURL,
		&dbaudiobook.AverageRating,
		&dbaudiobook.RatingsCount,
		&dbaudiobook.Year,
		&dbaudiobook.Slug,
		&dbaudiobook.DbbookID,
		&dbaudiobook.Description,
		&dbaudiobook.SeriesName,
		&dbaudiobook.SeriesPosition,
		&dbaudiobook.ID,
	)
}

// -----------------------------------------------------------------------------
// Music Album Import Functions
// -----------------------------------------------------------------------------

// AlbumConfig represents configuration for importing a music album.
type AlbumConfig struct {
	MusicBrainzID string
	DiscogsID     string
	UPC           string
	Title         string
	Artist        string
	AlternateName []string
	Target        string
	DontSearch    bool
	DontUpgrade   bool
}

// JobImportAlbumsByList imports or updates a list of albums in parallel.
func JobImportAlbumsByList(
	ctx context.Context,
	entry string,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) error {
	return jobImportEntryByList(ctx, entry, idx, listid,
		"album", "musicbrainz_id", "Import/Update Album", errAlbumIgnored,
		func() (uint, error) { return JobImportAlbums(ctx, new(entry), cfgp, listid, addnew) },
	)
}

// JobImportAlbums imports an album into the database given its MusicBrainz ID or UPC.
func JobImportAlbums(
	ctx context.Context,
	identifier *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) (uint, error) {
	return jobImportAlbums(ctx, identifier, cfgp, listid, addnew, false)
}

// JobRefreshAlbums re-reads the metadata of an existing entry even when it
// was updated within the last hour (a manual refresh, as for movies).
func JobRefreshAlbums(
	ctx context.Context,
	identifier *string,
	cfgp *config.MediaTypeConfig,
	listid int,
) (uint, error) {
	return jobImportAlbums(ctx, identifier, cfgp, listid, false, true)
}

func jobImportAlbums(
	ctx context.Context,
	identifier *string,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew, force bool,
) (uint, error) {
	if cfgp.Name == "" {
		return 0, logger.ErrCfgpNotFound
	}

	if *identifier == "" {
		return 0, errAlbumIdentifierEmpty
	}

	if !startJobIfAbsent(*identifier) {
		return 0, errJobRunning
	}

	defer endJob(*identifier)

	var (
		dbalbumadded bool
		dbalbum      database.Dbalbum
	)

	// Try to find existing album by MusicBrainz ID or UPC
	dbalbum.ID = AlbumFindDBIDByIdentifier(identifier)

	checkdbalbum := dbalbum.ID >= 1

	if listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(
			database.Getdatarow[string](
				false,
				"select listname from albums where dbalbum_id in (Select id from dbalbums where musicbrainz_release_id=? or upc=?)",
				identifier,
				identifier,
			),
		)
	}

	if !checkdbalbum && addnew {
		if listid == -1 {
			return 0, logger.ErrCfgpNotFound
		}

		if database.Getdatarow[uint](
			false,
			"select id from dbalbums where musicbrainz_release_id = ? or upc = ?",
			identifier, identifier,
		) == 0 {
			logger.Logtype("debug", 1).
				Str("job", *identifier).
				Msg("Insert dbalbum for")

			// Determine if identifier is UPC (numeric) or MusicBrainz ID
			var (
				dbresult int64
				err      error
			)

			if isUPC(*identifier) {
				dbresult, err = database.ExecNid(
					"insert into dbalbums (upc) VALUES (?)",
					identifier,
				)
			} else {
				dbresult, err = database.ExecNid(
					"insert into dbalbums (musicbrainz_release_id) VALUES (?)",
					identifier,
				)
			}

			if err != nil {
				return 0, err
			}

			dbalbum.ID = logger.Int64ToUint(dbresult)
			dbalbumadded = true
		}
	}

	if dbalbum.ID == 0 {
		dbalbum.ID = AlbumFindDBIDByIdentifier(identifier)
	}

	if dbalbum.ID == 0 {
		return 0, errAlbumNotFoundInDatabase
	}

	// Update metadata if needed
	if dbalbumadded || !addnew {
		logger.Logtype("debug", 1).
			Str("job", *identifier).
			Msg("Get metadata for")

		err := dbalbum.GetDbalbumByIDP(&dbalbum.ID)
		if err != nil {
			return 0, errAlbumIgnored
		}

		if dbalbum.MusicbrainzReleaseID == "" && dbalbum.UPC == "" {
			if isUPC(*identifier) {
				dbalbum.UPC = *identifier
			} else {
				dbalbum.MusicbrainzReleaseID = *identifier
			}
		}

		if !dbalbumadded && !force && !shouldUpdateMetadata(dbalbum.UpdatedAt) {
			logger.Logtype("debug", 1).
				Str("job", *identifier).
				Msg("Skipped update metadata for dbalbum")
		} else {
			metadata.AlbumGetMetadata(ctx, &dbalbum, true)
			updateDbalbum(&dbalbum)
		}
	}

	if dbalbumadded {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbalbum.ID)
	}

	if !addnew {
		return dbalbum.ID, nil
	}

	if dbalbum.ID == 0 {
		dbalbum.ID = AlbumFindDBIDByIdentifier(identifier)
		if dbalbum.ID == 0 {
			return 0, logger.ErrNotFoundAlbum
		}
	}

	if listid == -1 {
		return 0, logger.ErrListnameEmpty
	}

	err := CheckaddAlbumEntry(&dbalbum.ID, cfgp, &cfgp.Lists[listid], *identifier)
	if err != nil {
		return 0, err
	}

	return dbalbum.ID, nil
}

// AlbumFindDBIDByIdentifier looks up the database ID for an album by MusicBrainz ID or UPC.
func AlbumFindDBIDByIdentifier(identifier *string) uint {
	return database.Getdatarow[uint](
		false,
		"select id from dbalbums where musicbrainz_release_id = ? or upc = ?",
		identifier, identifier,
	)
}

// isUPC checks if a string looks like a UPC/barcode (all numeric, 12-14 digits).
func isUPC(s string) bool {
	if len(s) < 12 || len(s) > 14 {
		return false
	}

	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

// CheckaddAlbumEntry checks if an album should be added to the given list.
func CheckaddAlbumEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	identifier string,
) error {
	return checkaddMediaEntry(dbid, cfgp, cfgplist, identifier, albumEntrySpec())
}

func albumEntrySpec() mediaListEntrySpec {
	return mediaListEntrySpec{
		table:           "albums",
		idCol:           "dbalbum_id",
		ignoredErr:      errAlbumIgnored,
		joinTable:       "dbalbum_artists",
		joinParentCol:   "dbartist_id",
		parentTable:     "artists",
		parentIDCol:     "dbartist_id",
		parentTrackMode: "albums",
		parentLabel:     "artist",
		fnLabel:         "CheckaddAlbumEntry",
		logItemType:     "Album",
		itemInsertSQL:   "Insert into albums (missing, listname, dbalbum_id, quality_profile, artist_id) values (1, ?, ?, ?, ?)",
		idFieldName:     "identifier",
		cacheKey:        "CacheAlbum",
	}
}

// EnsureAlbumListEntry returns the albums.id entry of dbalbumID in the media
// config's lists, preferring list listid. An album in none of them - one the
// fallback providers built from a non-MusicBrainz source, or an older import
// that left it unlisted - is added to list listid, so the files found for it
// are recorded instead of the folder being matched again on every scan.
// listid -1 only looks the entry up. Returns 0 when there is none and none
// could be created (the list's ignore lists exclude the album).
func EnsureAlbumListEntry(dbalbumID *uint, cfgp *config.MediaTypeConfig, listid int) uint {
	return ensureListEntry(albumEntrySpec(), "dbalbums", dbalbumID, cfgp, listid)
}

// EnsureAudiobookListEntry is EnsureAlbumListEntry for audiobooks.
func EnsureAudiobookListEntry(dbaudiobookID *uint, cfgp *config.MediaTypeConfig, listid int) uint {
	return ensureListEntry(audiobookEntrySpec(), "dbaudiobooks", dbaudiobookID, cfgp, listid)
}

// ensureListEntry implements EnsureAlbumListEntry for the list table of s;
// dbTable holds the item's title.
func ensureListEntry(
	s mediaListEntrySpec,
	dbTable string,
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	listid int,
) uint {
	if dbid == nil || *dbid == 0 || cfgp == nil {
		return 0
	}

	var preferList string

	if listid >= 0 && listid < len(cfgp.Lists) {
		preferList = cfgp.Lists[listid].Name
	}

	if id := trackedIDInConfigList(s.table, s.idCol, dbid, cfgp, &preferList); id > 0 {
		return id
	}

	if preferList == "" {
		return 0
	}

	title := database.Getdatarow[string](false, logger.JoinStrings(
		"SELECT title FROM ",
		dbTable,
		" WHERE id = ?",
	), dbid)
	if err := checkaddMediaEntry(dbid, cfgp, &cfgp.Lists[listid], title, s); err != nil {
		logger.Logtype("debug", 1).
			Err(err).
			Uint(s.idCol, *dbid).
			Str("listname", preferList).
			Msg(logger.JoinStrings(s.logItemType, " could not be added to list"))

		return 0
	}

	id := database.Getdatarow[uint](
		false,
		logger.JoinStrings(
			"SELECT id FROM ",
			s.table,
			" WHERE ",
			s.idCol,
			" = ? AND listname = ? COLLATE NOCASE",
		),
		dbid,
		&preferList,
	)
	if id > 0 {
		logger.Logtype("info", 1).
			Uint(s.idCol, *dbid).
			Str("title", title).
			Str("listname", preferList).
			Msg(logger.JoinStrings("Added unlisted ", strings.ToLower(s.logItemType), " to list"))
	}

	return id
}

// addFoundListID is the list EnsureAlbumListEntry may add an album to: the
// add_found list, and only while add_found is on.
func addFoundListID(cfgp *config.MediaTypeConfig, data *config.MediaDataConfig) int {
	if data == nil || !data.AddFound {
		return -1
	}

	return cfgp.GetMediaListsEntryListID(data.AddFoundList)
}

// updateDbalbum updates the dbalbum record in the database.
func updateDbalbum(dbalbum *database.Dbalbum) {
	if dbalbum.Slug == "" {
		dbalbum.Slug = logger.StringToSlugCached(dbalbum.Title)
	}

	database.ExecN(
		"update dbalbums SET title = ?, musicbrainz_release_group_id = ?, musicbrainz_release_id = ?, discogs_master_id = ?, discogs_release_id = ?, spotify_id = ?, upc = ?, release_date = ?, release_type = ?, format = ?, label = ?, country = ?, total_tracks = ?, total_runtime_ms = ?, genres = ?, styles = ?, cover_url = ?, year = ?, slug = ? where id = ?",
		&dbalbum.Title,
		&dbalbum.MusicbrainzReleaseGroupID,
		&dbalbum.MusicbrainzReleaseID,
		&dbalbum.DiscogsMasterID,
		&dbalbum.DiscogsReleaseID,
		&dbalbum.SpotifyID,
		&dbalbum.UPC,
		&dbalbum.ReleaseDate,
		&dbalbum.ReleaseType,
		&dbalbum.Format,
		&dbalbum.Label,
		&dbalbum.Country,
		&dbalbum.TotalTracks,
		&dbalbum.TotalRuntimeMs,
		&dbalbum.Genres,
		&dbalbum.Styles,
		&dbalbum.CoverURL,
		&dbalbum.Year,
		&dbalbum.Slug,
		&dbalbum.ID,
	)
}

// -----------------------------------------------------------------------------
// Music Artist Import Functions
// -----------------------------------------------------------------------------

// ArtistConfig represents configuration for importing a music artist.
type ArtistConfig struct {
	MusicBrainzID string
	DiscogsID     string
	Name          string
	AlternateName []string
	TrackMode     string // "all", "albums_only", "manual"
	DontSearch    bool
}

// JobImportArtist imports a music artist into the database.
func JobImportArtist(
	ctx context.Context,
	artistConfig *ArtistConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	addnew bool,
) (uint, error) {
	if cfgp.Name == "" {
		return 0, logger.ErrCfgpNotFound
	}

	if artistConfig.Name == "" && artistConfig.MusicBrainzID == "" && artistConfig.DiscogsID == "" {
		return 0, errArtistIdentifierEmpty
	}

	jobName := artistConfig.Name
	if jobName == "" {
		jobName = artistConfig.MusicBrainzID
	}

	if !startJobIfAbsent(jobName) {
		return 0, errJobRunning
	}

	defer endJob(jobName)

	var (
		dbartistadded bool
		dbartist      database.Dbartist
	)

	// Try to find existing artist
	if artistConfig.MusicBrainzID != "" {
		database.Scanrowsdyn(
			false,
			"select id from dbartists where musicbrainz_id = ?",
			&dbartist.ID,
			&artistConfig.MusicBrainzID,
		)
	}

	if dbartist.ID == 0 && artistConfig.DiscogsID != "" {
		database.Scanrowsdyn(
			false,
			"select id from dbartists where discogs_id = ?",
			&dbartist.ID,
			&artistConfig.DiscogsID,
		)
	}

	if dbartist.ID == 0 && artistConfig.Name != "" {
		artistSlug := logger.StringToSlugCached(artistConfig.Name)
		// With a known MBID, a same-named row carrying a different MBID is a
		// different artist (e.g. two bands called "Nirvana") and must not match.
		database.Scanrowsdyn(
			false,
			`select id from dbartists where (name = ? COLLATE NOCASE or slug = ?)
			   and (? = '' or musicbrainz_id is null or musicbrainz_id = '')`,
			&dbartist.ID,
			&artistConfig.Name,
			&artistSlug,
			&artistConfig.MusicBrainzID,
		)
	}

	// Back-fill MusicBrainzID from the row if we found the artist by Discogs/name.
	if dbartist.ID > 0 && artistConfig.MusicBrainzID == "" {
		database.Scanrowsdyn(
			false,
			`select musicbrainz_id from dbartists where id = ?`,
			&artistConfig.MusicBrainzID,
			&dbartist.ID,
		)
	}

	if dbartist.ID == 0 && addnew {
		logger.Logtype("debug", 1).
			Str("artist", artistConfig.Name).
			Msg("Insert dbartist for")

		artistSlug := logger.StringToSlugCached(artistConfig.Name)

		dbresult, err := database.ExecNid(
			"insert into dbartists (name, slug, musicbrainz_id, discogs_id) VALUES (?, ?, ?, ?)",
			&artistConfig.Name,
			&artistSlug,
			&artistConfig.MusicBrainzID,
			&artistConfig.DiscogsID,
		)
		if err != nil {
			return 0, err
		}

		dbartist.ID = logger.Int64ToUint(dbresult)
		dbartistadded = true
	}

	if dbartist.ID == 0 {
		return 0, errArtistNotFoundInDatabase
	}

	// Update metadata if needed.
	// Also force a re-fetch when the artist has no name yet (e.g. a previous metadata
	// call failed and left the row with name=""), regardless of whether we just
	// inserted it or found an existing row.
	if dbartistadded || !addnew || dbartist.Name == "" {
		err := dbartist.GetDbartistByIDP(&dbartist.ID)
		if err != nil {
			return 0, errArtistIgnored
		}

		if !dbartistadded && dbartist.Name != "" && !shouldUpdateMetadata(dbartist.UpdatedAt) {
			logger.Logtype("debug", 1).
				Str("artist", artistConfig.Name).
				Msg("Skipped update metadata for dbartist")
		} else {
			if err := metadata.ArtistGetMetadata(ctx, &dbartist, true); err != nil {
				logger.Logtype("warn", 0).
					Str("mbid", artistConfig.MusicBrainzID).
					Err(err).
					Msg("ArtistGetMetadata failed; artist will be saved without name")
			}

			if dbartist.Name == "" {
				logger.Logtype("warn", 0).
					Str("mbid", artistConfig.MusicBrainzID).
					Msg("artist name still empty after metadata fetch")
			}

			updateDbartist(&dbartist)
		}
	}

	// Add to tracking list if needed
	if addnew && listid >= 0 {
		err := CheckaddArtistEntry(&dbartist.ID, cfgp, &cfgp.Lists[listid], artistConfig)
		if err != nil {
			return 0, err
		}
	}

	return dbartist.ID, nil
}

// CheckaddArtistEntry checks if an artist should be added to tracking.
func CheckaddArtistEntry(
	dbid *uint,
	cfgp *config.MediaTypeConfig,
	cfgplist *config.MediaListsConfig,
	artistConfig *ArtistConfig,
) error {
	return checkaddTrackerEntry(dbid, cfgp, cfgplist, "artists", "dbartist_id",
		artistConfig.TrackMode, &artistConfig.DontSearch)
}

// updateDbartist updates the dbartist record in the database.
func updateDbartist(dbartist *database.Dbartist) {
	slug := logger.StringToSlugCached(dbartist.Name)
	database.ExecN(
		"update dbartists SET name = ?, slug = ?, sort_name = ?, musicbrainz_id = ?, discogs_id = ?, spotify_id = ?, artist_type = ?, country = ?, begin_date = ?, end_date = ?, disambiguation = ?, bio = ?, image_url = ?, genres = ? where id = ?",
		&dbartist.Name,
		&slug,
		&dbartist.SortName,
		&dbartist.MusicbrainzID,
		&dbartist.DiscogsID,
		&dbartist.SpotifyID,
		&dbartist.ArtistType,
		&dbartist.Country,
		&dbartist.BeginDate,
		&dbartist.EndDate,
		&dbartist.Disambiguation,
		&dbartist.Bio,
		&dbartist.ImageURL,
		&dbartist.Genres,
		&dbartist.ID,
	)
}

// -----------------------------------------------------------------------------
// Alternate Title Management (unified for all media types)
// -----------------------------------------------------------------------------

// addAlternateTitle adds an alternate title for any media type.
func addAlternateTitle(mediaType uint, dbid *uint, title *string, regionin ...*string) {
	cfg, ok := metadata.GetTitleConfigs()[mediaType]
	if !ok {
		return
	}

	// Check if title already exists
	if database.Getdatarow[uint](
		false,
		logger.JoinStrings(
			"select count() from ",
			cfg.TableName,
			" where ",
			cfg.ParentIDColumn,
			" = ? and title = ? COLLATE NOCASE",
		),
		dbid,
		title,
	) != 0 {
		return
	}

	slug := logger.StringToSlugCachedP(title)

	if len(regionin) > 0 && regionin[0] != nil {
		database.ExecN(
			logger.JoinStrings(
				"Insert into ",
				cfg.TableName,
				" (title, slug, ",
				cfg.ParentIDColumn,
				", region) values (?, ?, ?, ?)",
			),
			title,
			&slug,
			dbid,
			regionin[0],
		)
	} else {
		database.ExecN(
			logger.JoinStrings(
				"Insert into ",
				cfg.TableName,
				" (title, slug, ",
				cfg.ParentIDColumn,
				") values (?, ?, ?)",
			),
			title,
			&slug,
			dbid,
		)
	}

	if config.GetSettingsGeneral().UseMediaCache && cfg.CacheKey != "" {
		database.AppendCacheTwoString(
			cfg.CacheKey,
			syncops.DbstaticTwoStringOneInt{Str1: *title, Str2: slug, Num: *dbid},
		)
	}
}
