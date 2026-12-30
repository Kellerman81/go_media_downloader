package importfeed

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audible"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audnex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/goodreads"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openlibrary"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/metadata"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

// JobImportDBBook imports a book into the database and media lists from a ManualConfig.
// It supports three import modes based on which fields are set in the config:
//   - Full author: AuthorName/AuthorID set - imports all books by this author
//   - Book series: BookSeriesName/BookSeriesID set - imports all books in the series
//   - Single book: Only Name set - imports a single book
func JobImportDBBook(
	ctx context.Context, book *config.ManualConfig,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	// Determine import mode based on which fields are set
	var (
		importMode string
		importName string
	)

	switch {
	case book.SingleTitle:
		importMode = "single"
		importName = book.Name

	case book.AuthorName != "" || book.AuthorID != "":
		importMode = "author"

		importName = book.AuthorName
		if importName == "" {
			importName = book.AuthorID
		}

	case book.BookSeriesName != "" || book.BookSeriesID != "":
		importMode = "book_series"

		importName = book.BookSeriesName
		if importName == "" {
			importName = book.BookSeriesID
		}

	default:
		importMode = "single"
		importName = book.Name
	}

	logger.Logtype("info", 0).
		Str("book", importName).
		Str("mode", importMode).
		Int(logger.StrRow, idx).
		Msg("Import/Update Book")

	err := jobImportDBBook(ctx, book, cfgp, listid, importMode)
	recordImportResult(ctx, err, errBookIgnored, errJobRunning)

	return err
}

// jobImportDBBook performs the actual book import based on the import mode.
func jobImportDBBook(
	ctx context.Context,
	book *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	importMode string,
) error {
	// Use providers from registry
	olProvider := providers.GetOpenLibrary()
	grProvider := providers.GetGoodreads()

	switch importMode {
	case "author":
		return importBooksByAuthor(ctx, book, cfgp, listid, olProvider, grProvider)
	case "book_series":
		return importBooksBySeries(ctx, book, cfgp, listid, olProvider, grProvider)
	case "single":
		return importSingleBook(ctx, book, cfgp, listid, olProvider, grProvider)
	}

	return nil
}

// goodreadsAuthorMaxPages bounds the author book-list pagination.
const goodreadsAuthorMaxPages = 10

// goodreadsAuthorBooksFetcher is the part of the Goodreads provider used for
// paging through an author's books.
type goodreadsAuthorBooksFetcher interface {
	GetBooksByAuthor(
		ctx context.Context,
		authorID string,
		page int,
	) ([]apiexternal_v2.BookSearchResult, error)
}

// fetchGoodreadsAuthorBooks pages through an author's book list until a page
// is empty, fails, adds nothing new (guards against a server that ignores
// the page parameter), or the page cap is reached.
func fetchGoodreadsAuthorBooks(
	ctx context.Context,
	gr goodreadsAuthorBooksFetcher,
	authorID string,
) []apiexternal_v2.BookSearchResult {
	var all []apiexternal_v2.BookSearchResult

	seen := make(map[string]struct{})

	for page := 1; page <= goodreadsAuthorMaxPages; page++ {
		if logger.CheckContextEnded(ctx) != nil {
			break
		}

		books, err := gr.GetBooksByAuthor(ctx, authorID, page)
		if err != nil {
			if page > 1 {
				logger.Logtype("debug", 1).
					Err(err).
					Str("author_id", authorID).
					Int("page", page).
					Msg("Stopped Goodreads author pagination")
			}

			break
		}

		added := 0
		for bookIndex := range books {
			key := books[bookIndex].ID
			if key == "" {
				key = books[bookIndex].Title
			}

			if _, ok := seen[key]; ok {
				continue
			}

			seen[key] = struct{}{}

			all = append(all, books[bookIndex])
			added++
		}

		if added == 0 {
			break
		}
	}

	return all
}

// openLibraryAuthorKey is an OpenLibrary author key (OL229268A).
var openLibraryAuthorKey = regexp.MustCompile(`^OL\d+A$`)

// importBooksByAuthor imports all books by an author.
func importBooksByAuthor(
	ctx context.Context,
	book *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	olProvider *openlibrary.Provider,
	grProvider *goodreads.Provider,
) error {
	var (
		authorID   string
		authorName string
	)

	// Determine which ID to use

	if book.AuthorID != "" {
		authorID = book.AuthorID
	}

	if book.AuthorName != "" {
		authorName = book.AuthorName
	}

	// An OpenLibrary author key (the series config editor's search) picks
	// the author among namesakes; any other ID is a Goodreads one.
	olKey := ""
	if openLibraryAuthorKey.MatchString(authorID) {
		olKey, authorID = authorID, ""
	}

	// Try to get author's books from providers
	if grProvider != nil && authorID != "" {
		// Use Goodreads if we have an author ID
		books := fetchGoodreadsAuthorBooks(ctx, grProvider, authorID)
		if len(books) > 0 {
			for bookIndex := range books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := addBookToDatabase(
					ctx,
					&books[bookIndex],
					cfgp,
					listid,
					authorName,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("book", books[bookIndex].Title).
						Msg("Failed to add book")
				}
			}

			return nil
		}
	}

	// Fallback to OpenLibrary: all the author's works (not just the first
	// 100 search hits), with an edition in English or the group's metadata
	// language, each title once.
	if authorName != "" {
		books, err := olProvider.AuthorWorks(ctx, authorName, olKey, authorWorkLanguages(cfgp))
		if err == nil {
			for bookIndex2 := range books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				// An author search also returns books merely mentioning the name.
				if !namesContain(books[bookIndex2].Authors, authorName) {
					continue
				}

				if err := addBookToDatabase(
					ctx,
					&books[bookIndex2],
					cfgp,
					listid,
					authorName,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("book", books[bookIndex2].Title).
						Msg("Failed to add book")
				}
			}
		}

		return err
	}

	return logger.ErrNotFound
}

// AddFoundBook adds the book a file names (an import with add_found) to
// the list listid: the OpenLibrary work found by its title, also an
// edition's, and author. A "Series 02 - Title" is also tried by its parts
// (three searches at most). The file's title becomes an alternate title of
// the book, so the file matches it. Returns the dbbook id, 0 when nothing
// was found.
func AddFoundBook(
	ctx context.Context,
	title, author string,
	cfgp *config.MediaTypeConfig,
	listid int,
) uint {
	ol := providers.GetOpenLibrary()
	if ol == nil || listid < 0 || strings.TrimSpace(author) == "" {
		return 0
	}

	tries := []string{title}
	if parts := strings.Split(title, " - "); len(parts) > 1 {
		for partIndex := len(parts) - 1; partIndex >= 0 && len(tries) < 3; partIndex-- {
			if p := strings.TrimSpace(parts[partIndex]); p != "" && p != title {
				tries = append(tries, p)
			}
		}
	}

	for tryIndex := range tries {
		t := tries[tryIndex]

		book, err := ol.FindBook(ctx, t, author)
		if err != nil {
			logger.Logtype("debug", 1).Err(err).Str("book", t).Msg("add found book")

			return 0
		}

		if book == nil {
			continue
		}

		if err := addBookToDatabase(
			ctx,
			book,
			cfgp,
			listid,
			author,
		); err != nil &&
			!errors.Is(err, logger.ErrListnameEmpty) {
			logger.Logtype("error", 1).Err(err).Str("book", book.Title).Msg("add found book")

			return 0
		}

		olid, slug := book.ID[strings.LastIndexByte(book.ID, '/')+1:], logger.StringToSlugCached(
			book.Title,
		)
		id := database.Getdatarow[uint](
			false,
			"select id from dbbooks where openlibrary_id = ? or slug = ? order by openlibrary_id = ? desc limit 1",
			&olid,
			&slug,
			&olid,
		)

		if id == 0 {
			return 0
		}

		if !strings.EqualFold(t, book.Title) {
			addAlternateTitle(config.MediaTypeBook, &id, &t)
		}

		TranslateBook(ctx, &id)

		logger.Logtype("info", 0).
			Str("file title", title).
			Str("book", book.Title).
			Uint("id", id).
			Msg("Added found book")

		return id
	}

	return 0
}

// TranslateBook fetches a book's titles in the group languages
// (metadata.TranslateBook) and adds them as alternate titles, which the
// release search and matching use: German releases carry the German title.
func TranslateBook(ctx context.Context, id *uint) {
	var b database.Dbbook

	if b.GetDbbookByIDP(id) != nil {
		return
	}

	for lang, title := range metadata.TranslateBook(ctx, &b) {
		if title != "" && !strings.EqualFold(title, b.Title) {
			addAlternateTitle(config.MediaTypeBook, id, &title, &lang)
		}
	}
}

// authorWorkLanguages are the languages an author's works need an edition
// in to be imported: English (the book data's language) and the group's
// metadata language.
func authorWorkLanguages(cfgp *config.MediaTypeConfig) []string {
	langs := []string{"en"}
	if l := config.LanguageCode(cfgp.MetadataLanguage); l != "" && l != "en" {
		langs = append(langs, l)
	}

	return langs
}

// importBooksBySeries imports all books in a series.
func importBooksBySeries(
	ctx context.Context,
	book *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	olProvider *openlibrary.Provider,
	grProvider *goodreads.Provider,
) error {
	var (
		seriesID   string
		seriesName string
	)

	if book.BookSeriesID != "" {
		seriesID = book.BookSeriesID
	}

	if book.BookSeriesName != "" {
		seriesName = book.BookSeriesName
	}

	// Try Goodreads series lookup
	if grProvider != nil && seriesID != "" {
		series, err := grProvider.GetSeriesByID(ctx, seriesID)
		if err == nil && series != nil {
			for bookIndex := range series.Books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := addBookToDatabase(
					ctx,
					&series.Books[bookIndex],
					cfgp,
					listid,
					"",
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("book", series.Books[bookIndex].Title).
						Msg("Failed to add book")
				}
			}

			return nil
		}
	}

	// Fallback: search by series name
	if seriesName != "" {
		books, err := olProvider.SearchBooks(ctx, seriesName, "", 100)
		if err == nil {
			books = seriesSearchHits(books, seriesName)
			for bookIndex2 := range books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := addBookToDatabase(ctx, &books[bookIndex2], cfgp, listid, ""); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("book", books[bookIndex2].Title).
						Msg("Failed to add book")
				}
			}
		}

		return err
	}

	return logger.ErrNotFound
}

// seriesSearchHits keeps the results of a search for a series name that
// belong to it: those naming the series in title or subtitle, and those by
// an author of such a result. A search for "Dune" also returns "Dune Road"
// by someone else, and a series' books needn't carry its name.
func seriesSearchHits(
	books []apiexternal_v2.BookSearchResult,
	seriesName string,
) []apiexternal_v2.BookSearchResult {
	var authors []string

	for i := range books {
		if logger.ContainsI(books[i].Title, seriesName) ||
			logger.ContainsI(books[i].Subtitle, seriesName) {
			authors = append(authors, books[i].Authors...)
		}
	}

	if len(authors) == 0 {
		return nil
	}

	kept := books[:0]

	for i := range books {
		if logger.ContainsI(books[i].Title, seriesName) ||
			logger.ContainsI(books[i].Subtitle, seriesName) ||
			slices.ContainsFunc(books[i].Authors, func(a string) bool {
				return namesContain(authors, a)
			}) {
			kept = append(kept, books[i])
		}
	}

	return kept
}

// importSingleBook imports a single book by name or ID.
func importSingleBook(
	ctx context.Context,
	book *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	olProvider *openlibrary.Provider,
	grProvider *goodreads.Provider,
) error {
	// Search by name
	if book.Name != "" {
		books, err := olProvider.SearchBooks(ctx, book.Name, "", 10)
		if err == nil && len(books) > 0 {
			if best := bestBookMatch(books, book.Name, book.AuthorName); best != -1 {
				return addBookToDatabase(ctx, &books[best], cfgp, listid, "")
			}
		}

		// Try Goodreads as fallback
		if grProvider != nil {
			grBooks, err := grProvider.SearchBooks(ctx, book.Name, 1)
			if err == nil && len(grBooks) > 0 {
				if best := bestBookMatch(grBooks, book.Name, book.AuthorName); best != -1 {
					return addBookToDatabase(ctx, &grBooks[best], cfgp, listid, "")
				}
			}
		}

		logger.Logtype("info", 0).
			Str("book", book.Name).
			Msg("No search result matched the requested book title - skipping")
	}

	return logger.ErrNotFound
}

// bestBookMatch picks the search result whose title is closest to title (and,
// when author is set, that lists a matching author). -1 when none is close enough.
func bestBookMatch(books []apiexternal_v2.BookSearchResult, title, author string) int {
	return bestNameMatch(title, len(books),
		func(i int) string { return books[i].Title },
		func(i int) bool { return author == "" || namesContain(books[i].Authors, author) })
}

// addBookToDatabase adds a book search result to the database.
// bookSeriesID is the dbbook_series row of a series name, created when it
// doesn't exist yet (found by name or slug); 0 without a name.
func bookSeriesID(rawName string) uint {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return 0
	}

	slug := logger.StringToSlugCached(name)

	var id uint

	database.Scanrowsdyn(
		false,
		"SELECT id FROM dbbook_series WHERE name = ? COLLATE NOCASE OR slug = ?",
		&id,
		&name,
		&slug,
	)

	if id == 0 {
		if res, err := database.ExecNid(
			"INSERT INTO dbbook_series (name, slug) VALUES (?, ?)",
			&name,
			&slug,
		); err == nil {
			id = logger.Int64ToUint(res)
		}
	}

	return id
}

func addBookToDatabase(
	ctx context.Context,
	book *apiexternal_v2.BookSearchResult,
	cfgp *config.MediaTypeConfig,
	listid int,
	authorName string,
) error {
	if book == nil || book.Title == "" {
		return logger.ErrNotFound
	}

	// Check if book already exists by various IDs
	var existingID uint

	if book.ISBN13 != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbbooks WHERE isbn_13 = ?",
			&existingID,
			&book.ISBN13,
		)
	}

	if existingID == 0 && book.ISBN10 != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbbooks WHERE isbn_10 = ?",
			&existingID,
			&book.ISBN10,
		)
	}

	// OpenLibrary search results carry the full key ("/works/OL1W"); store
	// the bare ID like the rest of the code base (and the provider) uses.
	bookID := book.ID
	if book.ProviderType == apiexternal_v2.ProviderOpenLibrary {
		bookID = book.ID[strings.LastIndexByte(book.ID, '/')+1:]
	}

	if existingID == 0 && book.ID != "" {
		// ID could be Goodreads ID or OpenLibrary ID depending on provider;
		// older rows may still hold the full OpenLibrary key.
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbbooks WHERE goodreads_id = ? OR openlibrary_id = ? OR openlibrary_id = ?",
			&existingID,
			&book.ID,
			&bookID,
			&book.ID,
		)
	}

	var dbbookID uint

	slug := logger.StringToSlugCached(book.Title)
	year := uint16(book.PublishYear) // safe: value within target type range

	if existingID > 0 {
		dbbookID = existingID
		// Update existing book with any new metadata
		_, _ = database.ExecNid(
			`UPDATE dbbooks SET
				description = CASE WHEN description = '' OR description IS NULL THEN ? ELSE description END,
				cover_url = CASE WHEN cover_url = '' OR cover_url IS NULL THEN ? ELSE cover_url END,
				updated_at = current_timestamp
			 WHERE id = ?`,
			&book.Description, &book.CoverURL, &dbbookID,
		)
		logger.Logtype("debug", 1).
			Str("book", book.Title).
			Uint("id", dbbookID).
			Msg("Book already exists in database")
	} else {
		// Determine provider ID fields
		var goodreadsID, openlibraryID string

		switch book.ProviderType {
		case apiexternal_v2.ProviderGoodreads:
			goodreadsID = book.ID
		case apiexternal_v2.ProviderOpenLibrary:
			openlibraryID = bookID
		default:
			// Other providers don't map to goodreads/openlibrary IDs
		}

		// The series is a dbbook_series row (dbbooks has no series name);
		// NULL without one.
		var seriesID any

		if id := bookSeriesID(book.SeriesName); id > 0 {
			seriesID = id
		}

		// Insert new dbbook with all available metadata
		result, err := database.ExecNid(
			`INSERT INTO dbbooks (title, isbn_13, isbn_10, slug, year, description, cover_url, goodreads_id, openlibrary_id, dbbook_series_id, series_position)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			&book.Title,
			&book.ISBN13,
			&book.ISBN10,
			&slug,
			&year,
			&book.Description,
			&book.CoverURL,
			&goodreadsID,
			&openlibraryID,
			seriesID,
			&book.SeriesPosition,
		)
		if err != nil {
			return err
		}

		dbbookID = logger.Int64ToUint(result)
		logger.Logtype("info", 0).
			Str("book", book.Title).
			Uint("id", dbbookID).
			Msg("Added book to database")

		if config.GetSettingsGeneral().UseMediaCache {
			database.AppendCacheThreeString(
				logger.CacheDBBook,
				syncops.DbstaticThreeStringTwoInt{
					Str1: book.Title,
					Str2: slug,
					Str3: book.ISBN13,
					Num1: int(year),
					Num2: dbbookID,
				},
			)
		}
	}

	if err := LinkBookAuthors(dbbookID, book.Authors, authorName); err != nil {
		return err
	}

	if existingID == 0 {
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbbookID)
	}

	// Add alternate title if subtitle exists
	if book.Subtitle != "" {
		fullTitle := logger.JoinStrings(book.Title, ": ", book.Subtitle)
		fullSlug := logger.StringToSlugCached(fullTitle)

		var existingTitle uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbbook_titles WHERE dbbook_id = ? AND slug = ?",
			&existingTitle, &dbbookID, &fullSlug)

		if existingTitle == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbbook_titles (dbbook_id, title, slug)
				 VALUES (?, ?, ?)`,
				&dbbookID, &fullTitle, &fullSlug,
			)
		}
	}

	// Its titles in the group languages; a book imported before gets them
	// the first time the feed finds it again.
	if existingID == 0 || database.Getdatarow[int](
		false,
		"select count() from metadata_translations where media_type = 'dbbook' and media_id = ? and field = 'title'",
		&dbbookID,
	) == 0 {
		TranslateBook(ctx, &dbbookID)
	}

	// Get or create tracked authors for authors on the book.
	// For single-author: track with track_mode='books'.
	// For 2-3 author collaborations: primary gets 'books', secondary get 'none'.
	// For anthologies (4+ authors): skip creating new tracking entries entirely.
	var trackedAuthorID uint

	if listid == -1 {
		return logger.ErrListnameEmpty
	}

	isMultiAuthor := len(book.Authors) > 1
	isCompilation := len(book.Authors) > 3
	listName := cfgp.Lists[listid].Name

	if !isCompilation {
		for authorIndex := range book.Authors {
			if book.Authors[authorIndex] == "" {
				continue
			}

			// Reuse AddOrGetAuthor's case-insensitive/slug-fallback lookup -
			// a plain "name = ?" match here can silently miss the row just
			// confirmed to exist above (AddOrGetAuthor, line ~386) whenever
			// this author string's casing differs from what's stored.
			dbauthorID := AddOrGetAuthor(book.Authors[authorIndex])
			if dbauthorID == 0 {
				continue
			}

			// Check if tracked author already exists under any list of this config
			existingTrackedID := trackedIDInConfigList(
				"authors",
				"dbauthor_id",
				&dbauthorID,
				cfgp,
				&listName,
			)

			// Determine if this is the primary author we want to track.
			// When authorName names a specific author, only that author is
			// primary - idx==0 must NOT also qualify, or an unrelated
			// first-listed co-author would incorrectly get tracked too
			// (contradicting "primary gets books, secondary get none" below).
			isPrimary := authorIndex == 0 || !isMultiAuthor
			if authorName != "" {
				isPrimary = strings.EqualFold(book.Authors[authorIndex], authorName)
			}

			trackMode := "books"
			if isMultiAuthor && !isPrimary {
				trackMode = "none"
			}

			if existingTrackedID == 0 {
				result, err := database.ExecNid(
					`INSERT INTO authors (dbauthor_id, listname, track_mode, dont_search)
					 VALUES (?, ?, ?, 0)`,
					&dbauthorID, &listName, &trackMode,
				)
				if err != nil {
					continue
				}

				newID := logger.Int64ToUint(result)
				if isPrimary {
					trackedAuthorID = newID
				}

				logger.Logtype("debug", 1).
					Str("author", book.Authors[authorIndex]).
					Str("list", listName).
					Str("track_mode", trackMode).
					Msg("Added author to tracking list")
			} else if isPrimary {
				trackedAuthorID = existingTrackedID
			}
		}
	}

	// For anthologies or if authorName wasn't found above, find/create tracking entry for authorName only.
	if authorName != "" && trackedAuthorID == 0 {
		dbauthorID := AddOrGetAuthor(authorName)

		if dbauthorID > 0 {
			existingTrackedID := trackedIDInConfigList(
				"authors",
				"dbauthor_id",
				&dbauthorID,
				cfgp,
				&listName,
			)

			if existingTrackedID == 0 {
				result, err := database.ExecNid(
					`INSERT INTO authors (dbauthor_id, listname, track_mode, dont_search)
					 VALUES (?, ?, 'books', 0)`,
					&dbauthorID, &listName,
				)
				if err == nil {
					trackedAuthorID = logger.Int64ToUint(result)
				}
			} else {
				trackedAuthorID = existingTrackedID
			}
		}
	}

	// Shared list-entry logic: ignore/replace lists and one entry per media config.
	spec := bookEntrySpec()

	spec.trackedParentID = trackedAuthorID

	if err := checkaddMediaEntry(
		&dbbookID,
		cfgp,
		&cfgp.Lists[listid],
		book.Title,
		spec,
	); err != nil {
		if errors.Is(err, errBookIgnored) {
			return nil
		}

		return err
	}

	if trackedAuthorID > 0 {
		// Link an existing book entry to the author if not already linked
		_, _ = database.ExecNid(
			`UPDATE books SET author_id = ? WHERE dbbook_id = ? AND listname = ? COLLATE NOCASE AND coalesce(author_id, 0) = 0`,
			&trackedAuthorID,
			&dbbookID,
			&listName,
		)
	}

	return nil
}

// JobImportDBAudiobook imports an audiobook into the database and media lists from a ManualConfig.
// It supports three import modes based on which fields are set in the config:
//   - Full author: AuthorName/AuthorID set - imports all audiobooks by this author
//   - Book series: BookSeriesName/BookSeriesID set - imports all audiobooks in the series
//   - Single audiobook: Only Name set, or SingleTitle - imports a single audiobook
func JobImportDBAudiobook(
	ctx context.Context, audiobook *config.ManualConfig,
	idx int,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	// Determine import mode based on which fields are set
	var (
		importMode string
		importName string
	)

	switch {
	case audiobook.SingleTitle:
		importMode = "single"
		importName = audiobook.Name

	case audiobook.AuthorName != "" || audiobook.AuthorID != "":
		importMode = "author"

		importName = audiobook.AuthorName
		if importName == "" {
			importName = audiobook.AuthorID
		}

	case audiobook.BookSeriesName != "" || audiobook.BookSeriesID != "":
		importMode = "book_series"

		importName = audiobook.BookSeriesName
		if importName == "" {
			importName = audiobook.BookSeriesID
		}

	default:
		importMode = "single"
		importName = audiobook.Name
	}

	logger.Logtype("info", 0).
		Str("audiobook", importName).
		Str("mode", importMode).
		Int(logger.StrRow, idx).
		Msg("Import/Update Audiobook")

	err := jobImportDBAudiobook(ctx, audiobook, cfgp, listid, importMode)
	recordImportResult(ctx, err, errAudiobookIgnored, errJobRunning)

	return err
}

// jobImportDBAudiobook performs the actual audiobook import based on the import mode.
func jobImportDBAudiobook(
	ctx context.Context,
	audiobook *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	importMode string,
) error {
	// Get Audible provider with region from config
	audibleProvider := providers.SharedAudible(cfgp.AudibleRegion)

	// Use providers from registry
	audnexProvider := providers.GetAudnex()
	olProvider := providers.GetOpenLibrary()
	grProvider := providers.GetGoodreads()

	switch importMode {
	case "author":
		return importAudiobooksByAuthor(
			ctx,
			audiobook,
			cfgp,
			listid,
			audibleProvider,
			audnexProvider,
			olProvider,
			grProvider,
		)

	case "book_series":
		return importAudiobooksBySeries(
			ctx,
			audiobook,
			cfgp,
			listid,
			audibleProvider,
			audnexProvider,
			olProvider,
			grProvider,
		)

	case "single":
		return importSingleAudiobook(
			ctx,
			audiobook,
			cfgp,
			listid,
			audibleProvider,
			audnexProvider,
			olProvider,
			grProvider,
		)
	}

	return nil
}

// importAudiobooksByAuthor imports all audiobooks by an author.
// Progressive data collection strategy:
// 1. Search Audible for audiobooks by author (unless circuit is open)
// 2. Fallback to Audnex if Audible fails or circuit is open
// 3. For each result, build a complete record by querying multiple providers
// 4. Save the merged record to database.
func importAudiobooksByAuthor(
	ctx context.Context,
	audiobook *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	audibleProvider *audible.Provider,
	audnexProvider *audnex.Provider,
	olProvider *openlibrary.Provider,
	grProvider *goodreads.Provider,
) error {
	authorID := audiobook.AuthorID

	authorName := audiobook.AuthorName
	if authorName == "" {
		authorName = authorID
	}

	// Check if Audible circuit is open - if so, try Audnex first
	audibleAvailable := audibleProvider != nil && audibleProvider.CheckFreeNonBlocking() == nil

	// Try Audnex first if Audible circuit is open and we have an author ASIN
	if !audibleAvailable && audnexProvider != nil && authorID != "" {
		audiobooks, err := audnexProvider.GetAuthorBooks(ctx, authorID)
		if err == nil && len(audiobooks) > 0 {
			logger.Logtype("debug", 0).
				Str("author", authorName).
				Msg("Using Audnex fallback (Audible circuit open)")

			for audiobookIndex := range audiobooks {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := importAndMergeAudiobook(
					ctx,
					audiobooks[audiobookIndex].ASIN,
					&audiobooks[audiobookIndex],
					audnexProvider,
					grProvider,
					cfgp,
					listid,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("audiobook", audiobooks[audiobookIndex].Title).
						Str("asin", audiobooks[audiobookIndex].ASIN).
						Msg("Failed to import audiobook")
				}
			}

			return nil
		}
	}

	// Try Audible - primary source for audiobooks with proper metadata
	if audibleAvailable && authorName != "" {
		audiobooks, err := audibleProvider.SearchByAuthor(ctx, authorName, 100)
		if err == nil && len(audiobooks) > 0 {
			for audiobookIndex2 := range audiobooks {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				// Build complete audiobook record - pass search result to avoid redundant API calls
				if err := importAndMergeAudiobook(
					ctx,
					audiobooks[audiobookIndex2].ASIN,
					&audiobooks[audiobookIndex2],
					audnexProvider,
					grProvider,
					cfgp,
					listid,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("audiobook", audiobooks[audiobookIndex2].Title).
						Str("asin", audiobooks[audiobookIndex2].ASIN).
						Msg("Failed to import audiobook")
				}
			}

			return nil
		}

		// Audible query failed - try Audnex as fallback
		if err != nil {
			logger.Logtype("debug", 0).
				Err(err).
				Str("author", authorName).
				Msg("Audible query failed, trying Audnex fallback")
		}
	}

	// Fallback to Audnex if we have an author ASIN (provides chapter data)
	if audnexProvider != nil && authorID != "" {
		audiobooks, err := audnexProvider.GetAuthorBooks(ctx, authorID)
		if err == nil && len(audiobooks) > 0 {
			for audiobookIndex3 := range audiobooks {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				// Build complete audiobook record - pass search result to avoid redundant API calls
				if err := importAndMergeAudiobook(
					ctx,
					audiobooks[audiobookIndex3].ASIN,
					&audiobooks[audiobookIndex3],
					audnexProvider,
					grProvider,
					cfgp,
					listid,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("audiobook", audiobooks[audiobookIndex3].Title).
						Str("asin", audiobooks[audiobookIndex3].ASIN).
						Msg("Failed to import audiobook")
				}
			}

			return nil
		}
	}

	// Last resort: OpenLibrary search by author name (no audiobook-specific data)
	if olProvider != nil && authorName != "" {
		books, err := olProvider.SearchBooks(ctx, "", authorName, 100)
		if err == nil {
			for bookIndex := range books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := addAudiobookFromBookToDatabase(
					ctx,
					&books[bookIndex],
					cfgp,
					listid,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("audiobook", books[bookIndex].Title).
						Msg("Failed to add book as audiobook")
				}
			}
		}

		return err
	}

	return logger.ErrNotFound
}

// importAndMergeAudiobook progressively builds a complete audiobook record by querying multiple providers.
// This follows the strategy: use initial data from search, get chapters from Audnex, merge, then save once.
// The initial parameter allows passing data from search results to avoid redundant API calls.
func importAndMergeAudiobook(
	ctx context.Context,
	asin string,
	initial *apiexternal_v2.AudiobookSearchResult, // Initial data from search (optional)
	audnexProvider *audnex.Provider,
	_ *goodreads.Provider,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if asin == "" {
		return logger.ErrNotFound
	}

	// Initialize merged record with ASIN
	merged := &apiexternal_v2.AudiobookDetails{
		ASIN: asin,
		ID:   asin,
	}

	var chapters []apiexternal_v2.AudiobookChapter

	desc := metadata.AudiobookDescriptionSources{
		Region: cfgp.AudibleRegion,
		ASIN:   asin,
		// Audnex is asked below when it is on; a nil provider means it is off.
		AudnexAsked: audnexProvider == nil,
	}

	// Step 1: Use initial data from search result if provided
	// This avoids redundant Audible API calls that can get rate limited
	if initial != nil {
		desc.Audible = &apiexternal_v2.AudiobookDetails{Description: initial.Description}
		merged.Title = initial.Title
		merged.Subtitle = initial.Subtitle
		merged.Authors = initial.Authors
		merged.Narrators = initial.Narrators
		merged.CoverURL = initial.CoverURL
		merged.Description = initial.Description
		merged.Series = initial.Series
		merged.SeriesName = initial.SeriesName
		merged.SeriesPosition = initial.SeriesPosition
		// Audible's search fills only Series; the save writes SeriesName.
		if merged.SeriesName == "" {
			merged.SeriesName = initial.Series
		}

		merged.Duration = initial.Duration
		merged.RuntimeMinutes = initial.RuntimeMinutes
		merged.ReleaseDate = initial.ReleaseDate
		merged.ReleaseYear = initial.ReleaseYear
		logger.Logtype("debug", 1).
			Str("asin", asin).
			Str("title", merged.Title).
			Msg("Using initial search data")
	}

	// Step 2: Get chapters from Audnex (only source for chapter data)
	if audnexProvider != nil {
		audnexChapters, err := audnexProvider.GetChaptersByASIN(ctx, asin, cfgp.AudibleRegion)
		if err == nil && len(audnexChapters) > 0 {
			chapters = audnexChapters
			logger.Logtype("debug", 1).
				Str("asin", asin).
				Int("chapters", len(chapters)).
				Msg("Got chapters from Audnex")
		}

		// Get additional metadata from Audnex (description, publisher, language, etc.)
		// Audnex provides richer description and additional fields that search results don't have
		desc.Audnex, err = audnexProvider.GetBookByASIN(ctx, asin, cfgp.AudibleRegion)
		desc.AudnexAsked = true

		if err == nil && desc.Audnex != nil {
			mergeAudiobookDetails(merged, desc.Audnex)
			logger.Logtype("debug", 1).Str("asin", asin).Msg("Merged Audnex data")
		}
	}

	// The description follows audiobook_meta_source_priority instead of
	// "first source wins".
	desc.Title = merged.Title
	if len(merged.Authors) > 0 {
		desc.Author = merged.Authors[0]
	}

	if d := metadata.AudiobookDescription(ctx, &desc); d != "" {
		merged.Description = d
	}

	// Step 3: Try Goodreads for additional metadata (ratings, descriptions)
	// Note: Goodreads lookup would require ISBN or Goodreads ID, which we might not have
	// This is a placeholder for future enhancement

	// Validation: Must have at least title to proceed
	if merged.Title == "" {
		return logger.ErrNotFound
	}

	// Step 4: Save the complete merged record to database
	return addAudiobookDetailToDatabase(ctx, merged, chapters, cfgp, listid)
}

// mergeAudiobookDetails merges non-empty fields from source into target.
// Only overwrites empty fields in target - never replaces existing data.
func mergeAudiobookDetails(target, source *apiexternal_v2.AudiobookDetails) {
	if source == nil {
		return
	}

	// Core identifiers
	if target.ID == "" && source.ID != "" {
		target.ID = source.ID
	}

	if target.ASIN == "" && source.ASIN != "" {
		target.ASIN = source.ASIN
	}

	// Title and description
	if target.Title == "" && source.Title != "" {
		target.Title = source.Title
	}

	if target.Subtitle == "" && source.Subtitle != "" {
		target.Subtitle = source.Subtitle
	}

	if target.Description == "" && source.Description != "" {
		target.Description = source.Description
	}

	if target.Summary == "" && source.Summary != "" {
		target.Summary = source.Summary
	}

	// Authors and narrators
	if len(target.Authors) == 0 && len(source.Authors) > 0 {
		target.Authors = source.Authors
		target.AuthorIDs = source.AuthorIDs
	}

	if len(target.Narrators) == 0 && len(source.Narrators) > 0 {
		target.Narrators = source.Narrators
		target.NarratorIDs = source.NarratorIDs
	}

	// Series information
	if target.Series == "" && source.Series != "" {
		target.Series = source.Series
	}

	if target.SeriesName == "" && source.SeriesName != "" {
		target.SeriesName = source.SeriesName
	}

	if target.SeriesASIN == "" && source.SeriesASIN != "" {
		target.SeriesASIN = source.SeriesASIN
	}

	if target.SeriesPosition == "" && source.SeriesPosition != "" {
		target.SeriesPosition = source.SeriesPosition
	}

	// Duration and runtime
	if target.Duration == 0 && source.Duration > 0 {
		target.Duration = source.Duration
	}

	if target.RuntimeMinutes == 0 && source.RuntimeMinutes > 0 {
		target.RuntimeMinutes = source.RuntimeMinutes
	}

	// Publisher info
	if target.Publisher == "" && source.Publisher != "" {
		target.Publisher = source.Publisher
	}

	if target.Language == "" && source.Language != "" {
		target.Language = source.Language
	}

	// Release date
	if target.ReleaseDate.IsZero() && !source.ReleaseDate.IsZero() {
		target.ReleaseDate = source.ReleaseDate
	}

	if target.ReleaseYear == 0 && source.ReleaseYear > 0 {
		target.ReleaseYear = source.ReleaseYear
	}

	// Cover image
	if target.CoverURL == "" && source.CoverURL != "" {
		target.CoverURL = source.CoverURL
	}

	// Genres and categories
	if len(target.Genres) == 0 && len(source.Genres) > 0 {
		target.Genres = source.Genres
	}

	if len(target.Categories) == 0 && len(source.Categories) > 0 {
		target.Categories = source.Categories
	}

	// Ratings
	if target.Rating == 0 && source.Rating > 0 {
		target.Rating = source.Rating
		target.RatingCount = source.RatingCount
	}

	if target.AverageRating == 0 && source.AverageRating > 0 {
		target.AverageRating = source.AverageRating
		target.RatingsCount = source.RatingsCount
	}

	// ISBN
	if target.ISBN == "" && source.ISBN != "" {
		target.ISBN = source.ISBN
	}

	// Chapters (prefer source if it has more chapters)
	if len(target.Chapters) < len(source.Chapters) {
		target.Chapters = source.Chapters
	}

	// Provider type (use source if target not set)
	if target.ProviderType == "" && source.ProviderType != "" {
		target.ProviderType = source.ProviderType
	}
}

// importAudiobooksBySeries imports all audiobooks in a series.
func importAudiobooksBySeries(
	ctx context.Context,
	audiobook *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	_ *audible.Provider,
	audnexProvider *audnex.Provider,
	olProvider *openlibrary.Provider,
	_ *goodreads.Provider,
) error {
	seriesID := audiobook.BookSeriesID

	seriesName := audiobook.BookSeriesName
	if seriesName == "" {
		seriesName = seriesID
	}

	// Fallback to OpenLibrary search
	if seriesName != "" {
		books, err := olProvider.SearchBooks(ctx, seriesName, "", 100)
		if err == nil {
			books = seriesSearchHits(books, seriesName)
			for bookIndex := range books {
				if err := logger.CheckContextEnded(ctx); err != nil {
					return err
				}

				if err := addAudiobookFromBookToDatabase(
					ctx,
					&books[bookIndex],
					cfgp,
					listid,
				); err != nil {
					logger.Logtype("error", 1).
						Err(err).
						Str("audiobook", books[bookIndex].Title).
						Msg("Failed to add audiobook")
				}
			}
		}

		return err
	}

	return logger.ErrNotFound
}

// importSingleAudiobook imports a single audiobook by name.
// Falls back to OpenLibrary if Audible circuit is open or query fails.
func importSingleAudiobook(
	ctx context.Context,
	audiobook *config.ManualConfig,
	cfgp *config.MediaTypeConfig,
	listid int,
	audibleProvider *audible.Provider,
	audnexProvider *audnex.Provider,
	olProvider *openlibrary.Provider,
	grProvider *goodreads.Provider,
) error {
	// Check if Audible circuit is open
	audibleAvailable := audibleProvider != nil && audibleProvider.CheckFreeNonBlocking() == nil

	// If Audible circuit is open, skip directly to OpenLibrary fallback
	if !audibleAvailable {
		logger.Logtype("debug", 0).
			Str("name", audiobook.Name).
			Msg("Audible circuit open, using OpenLibrary fallback")
	}

	// Try Audible search first (if circuit is not open)
	if audibleAvailable && audiobook.Name != "" {
		audiobooks, err := audibleProvider.SearchAudiobooks(ctx, audiobook.Name, 10)
		if err == nil && len(audiobooks) > 0 {
			best := bestNameMatch(audiobook.Name, len(audiobooks),
				func(i int) string { return audiobooks[i].Title },
				func(i int) bool {
					return audiobook.AuthorName == "" ||
						namesContain(audiobooks[i].Authors, audiobook.AuthorName)
				})
			if best != -1 {
				// Build complete audiobook record - pass search result to avoid redundant API calls
				return importAndMergeAudiobook(
					ctx,
					audiobooks[best].ASIN,
					&audiobooks[best],
					audnexProvider,
					grProvider,
					cfgp,
					listid,
				)
			}

			logger.Logtype("info", 0).
				Str("name", audiobook.Name).
				Msg("No Audible result matched the requested audiobook title, trying OpenLibrary fallback")
		}

		if err != nil {
			logger.Logtype("debug", 0).
				Err(err).
				Str("name", audiobook.Name).
				Msg("Audible query failed, trying OpenLibrary fallback")
		}
	}

	// Fallback to OpenLibrary search
	if olProvider != nil && audiobook.Name != "" {
		books, err := olProvider.SearchBooks(ctx, audiobook.Name, "", 10)
		if err == nil && len(books) > 0 {
			if best := bestBookMatch(books, audiobook.Name, audiobook.AuthorName); best != -1 {
				return addAudiobookFromBookToDatabase(ctx, &books[best], cfgp, listid)
			}

			logger.Logtype("info", 0).
				Str("name", audiobook.Name).
				Msg("No OpenLibrary result matched the requested audiobook title - skipping")
		}
	}

	return logger.ErrNotFound
}

// LinkBookAuthors fills the primary author and records any additional authors.
// An existing primary author or existing author order takes precedence.
func LinkBookAuthors(bookID uint, names []string, fallback string) error {
	ids := make([]uint, 0, len(names))
	for nameIndex := range names {
		name := names[nameIndex]

		name = strings.TrimSpace(name)

		if name == "" {
			continue
		}

		id := AddOrGetAuthor(name)
		if id == 0 {
			return logger.ErrNotFound
		}

		ids = append(ids, id)
	}

	var primary any

	if len(ids) > 0 {
		primary = ids[0]
	} else if fallback = strings.TrimSpace(fallback); fallback != "" {
		id := AddOrGetAuthor(fallback)
		if id == 0 {
			return logger.ErrNotFound
		}

		primary = id
	}

	return database.ExecNTx(func(exec func(string, ...any) error) error {
		if err := exec(`UPDATE dbbooks SET dbauthor_id = COALESCE(
			(SELECT dbauthor_id FROM dbbook_authors WHERE dbbook_id = ? AND dbauthor_id > 0 ORDER BY position, id LIMIT 1), ?)
			WHERE id = ? AND COALESCE(dbauthor_id, 0) = 0`, bookID, primary, bookID); err != nil {
			return err
		}

		if err := exec(`INSERT INTO dbbook_authors (dbbook_id, dbauthor_id, role, position)
			SELECT b.id, b.dbauthor_id, 'author', 0 FROM dbbooks b WHERE b.id = ? AND b.dbauthor_id > 0
			AND NOT EXISTS (SELECT 1 FROM dbbook_authors a WHERE a.dbbook_id = b.id AND a.dbauthor_id = b.dbauthor_id)`, bookID); err != nil {
			return err
		}

		for idIndex := range ids {
			if err := exec(`INSERT INTO dbbook_authors (dbbook_id, dbauthor_id, role, position)
				SELECT ?, ?, 'author', (SELECT COALESCE(MAX(position), -1) + 1 FROM dbbook_authors WHERE dbbook_id = ?)
				WHERE NOT EXISTS (SELECT 1 FROM dbbook_authors WHERE dbbook_id = ? AND dbauthor_id = ?)`, bookID, ids[idIndex], bookID, bookID, ids[idIndex]); err != nil {
				return err
			}
		}

		return nil
	})
}

// AddOrGetAuthor finds an existing author by name or creates a new one.
// Returns the author ID.
func AddOrGetAuthor(rawName string) uint {
	authorName := strings.TrimSpace(rawName)
	if authorName == "" {
		return 0
	}

	authorSlug := logger.StringToSlugCached(authorName)

	const lookup = "SELECT id FROM dbauthors WHERE name = ? COLLATE NOCASE OR slug = ? ORDER BY id LIMIT 1"

	if id := database.Getdatarow[uint](false, lookup, &authorName, &authorSlug); id > 0 {
		return id
	}

	// Several selected books by the same author can be added simultaneously.
	if err := database.ExecNErr(`INSERT INTO dbauthors (name, slug)
		SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM dbauthors WHERE name = ? COLLATE NOCASE OR slug = ?)`,
		&authorName, &authorSlug, &authorName, &authorSlug); err != nil {
		logger.Logtype("error", 1).Err(err).Str("author", authorName).Msg("Failed to insert author")

		return 0
	}

	return database.Getdatarow[uint](false, lookup, &authorName, &authorSlug)
}

// AddOrGetNarrator finds an existing narrator by name or creates a new one.
// Returns the narrator ID.
func AddOrGetNarrator(narratorName *string) uint {
	if *narratorName == "" {
		return 0
	}

	const lookup = "SELECT id FROM dbnarrators WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1"

	if id := database.Getdatarow[uint](false, lookup, narratorName); id > 0 {
		return id
	}

	// Several audiobooks by the same new narrator can be added at once (as
	// for authors).
	if err := database.ExecNErr(`INSERT INTO dbnarrators (name)
		SELECT ? WHERE NOT EXISTS (SELECT 1 FROM dbnarrators WHERE name = ? COLLATE NOCASE)`,
		narratorName, narratorName); err != nil {
		logger.Logtype("error", 1).
			Err(err).
			Str("narrator", *narratorName).
			Msg("Failed to insert narrator")

		return 0
	}

	return database.Getdatarow[uint](false, lookup, narratorName)
}

// audiobookLanguageCodes maps the language names Audible/Audnex report
// ("english", "german") to the ISO language and region codes users put in
// metadata_title_languages.
var audiobookLanguageCodes = map[string][]string{
	"english":          {"en", "us", "gb", "uk", "au", "ca", "ie", "nz"},
	"german":           {"de", "at", "ch"},
	"french":           {"fr", "be"},
	"spanish":          {"es", "mx"},
	"italian":          {"it"},
	"dutch":            {"nl"},
	"japanese":         {"ja", "jp"},
	"portuguese":       {"pt", "br"},
	"russian":          {"ru"},
	"polish":           {"pl"},
	"swedish":          {"sv", "se"},
	"danish":           {"da", "dk"},
	"norwegian":        {"no", "nb", "nn"},
	"finnish":          {"fi"},
	"chinese":          {"zh", "cn", "tw"},
	"mandarin_chinese": {"zh", "cn", "tw"},
	"korean":           {"ko", "kr"},
	"hindi":            {"hi", "in"},
	"turkish":          {"tr"},
	"czech":            {"cs", "cz"},
	"hungarian":        {"hu"},
	"greek":            {"el", "gr"},
	"hebrew":           {"he", "il"},
	"arabic":           {"ar"},
}

// audiobookLanguageAllowed reports whether an audiobook language (a name like
// "english" or a code like "en"/"en-US") matches one of the configured codes.
// An empty config list means no filtering.
func audiobookLanguageAllowed(language string, allowed []string) bool {
	if len(allowed) == 0 || language == "" {
		return true
	}

	codes := audiobookLanguageCodes[strings.ToLower(strings.TrimSpace(language))]

	for allowedIndex := range allowed {
		if strings.EqualFold(language, allowed[allowedIndex]) ||
			logger.HasPrefixI(language, logger.JoinStrings(allowed[allowedIndex], "-")) ||
			logger.SlicesContainsI(codes, allowed[allowedIndex]) {
			return true
		}
	}

	return false
}

// addAudiobookDetailToDatabase adds an audiobook with full details (from Audnex/Audible) to the database.
// This includes chapters, narrators, runtime, and other audiobook-specific metadata.
func addAudiobookDetailToDatabase(
	_ context.Context,
	details *apiexternal_v2.AudiobookDetails,
	chapters []apiexternal_v2.AudiobookChapter,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if details == nil || details.Title == "" {
		return logger.ErrNotFound
	}

	// Language filtering - check if audiobook language matches configured languages
	if details.Language != "" && cfgp.MetadataTitleLanguagesLen > 0 {
		if !audiobookLanguageAllowed(details.Language, cfgp.MetadataTitleLanguages) {
			logger.Logtype("debug", 1).
				Str("audiobook", details.Title).
				Str("language", details.Language).
				Msg("Skipping audiobook - language not in MetadataTitleLanguages")

			return nil
		}
	}

	// Check if audiobook already exists by various IDs
	var existingID uint

	if details.ASIN != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbaudiobooks WHERE asin = ?",
			&existingID,
			&details.ASIN,
		)
	}

	if existingID == 0 && details.ID != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbaudiobooks WHERE audible_id = ?",
			&existingID,
			&details.ID,
		)
	}

	var dbaudiobookID uint

	slug := logger.StringToSlugCached(details.Title)
	year := uint16(details.ReleaseYear) // safe: value within target type range

	if existingID > 0 {
		dbaudiobookID = existingID
		// Update existing audiobook with any new metadata
		_, _ = database.ExecNid(
			`UPDATE dbaudiobooks SET
				description = CASE WHEN description = '' OR description IS NULL THEN ? ELSE description END,
				cover_url = CASE WHEN cover_url = '' OR cover_url IS NULL THEN ? ELSE cover_url END,
				runtime_minutes = CASE WHEN runtime_minutes = 0 THEN ? ELSE runtime_minutes END,
				publisher = CASE WHEN publisher = '' OR publisher IS NULL THEN ? ELSE publisher END,
				language = CASE WHEN language = '' OR language IS NULL THEN ? ELSE language END,
				chapter_count = CASE WHEN chapter_count = 0 THEN ? ELSE chapter_count END,
				series_name = CASE WHEN series_name = '' OR series_name IS NULL THEN ? ELSE series_name END,
				series_position = CASE WHEN series_position = '' OR series_position IS NULL THEN ? ELSE series_position END,
				updated_at = current_timestamp
			 WHERE id = ?`,
			&details.Description, &details.CoverURL, &details.RuntimeMinutes,
			&details.Publisher, &details.Language, len(chapters),
			&details.SeriesName, &details.SeriesPosition, &dbaudiobookID,
		)
		logger.Logtype("debug", 1).
			Str("audiobook", details.Title).
			Uint("id", dbaudiobookID).
			Msg("Audiobook already exists in database")
	} else {
		// Insert new dbaudiobook with all available metadata
		result, err := database.ExecNid(
			`INSERT INTO dbaudiobooks (title, asin, audible_id, slug, year, description, cover_url, language,
			 runtime_minutes, chapter_count, publisher, average_rating, ratings_count, series_name, series_position)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			&details.Title,
			&details.ASIN,
			&details.ID,
			&slug,
			&year,
			&details.Description,
			&details.CoverURL,
			&details.Language,
			&details.RuntimeMinutes,
			len(chapters),
			&details.Publisher,
			&details.AverageRating,
			&details.RatingsCount,
			&details.SeriesName,
			&details.SeriesPosition,
		)
		if err != nil {
			return err
		}

		dbaudiobookID = logger.Int64ToUint(result)
		logger.Logtype("info", 0).
			Str("audiobook", details.Title).
			Uint("id", dbaudiobookID).
			Msg("Added audiobook to database")
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbaudiobookID)

		if config.GetSettingsGeneral().UseMediaCache {
			database.AppendCacheThreeString(
				logger.CacheDBAudiobook,
				syncops.DbstaticThreeStringTwoInt{
					Str1: details.Title,
					Str2: slug,
					Str3: details.ASIN,
					Num1: int(year),
					Num2: dbaudiobookID,
				},
			)
		}
	}

	// Add authors to the database and create relationships
	for authorIndex := range details.Authors {
		if details.Authors[authorIndex] == "" {
			continue
		}

		authorID := AddOrGetAuthor(details.Authors[authorIndex])
		if authorID <= 0 {
			continue
		}

		var existingRelation uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbaudiobook_authors WHERE dbaudiobook_id = ? AND dbauthor_id = ?",
			&existingRelation, &dbaudiobookID, &authorID)

		if existingRelation == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbaudiobook_authors (dbaudiobook_id, dbauthor_id, role, position)
					 VALUES (?, ?, 'author', ?)`,
				&dbaudiobookID, &authorID, &authorIndex,
			)
		}
	}

	// Add narrators to the database and create relationships
	for narratorIndex, narratorName := range details.Narrators {
		if narratorName == "" {
			continue
		}

		narratorID := AddOrGetNarrator(&narratorName)
		if narratorID <= 0 {
			continue
		}

		var existingRelation uint

		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbaudiobook_narrators WHERE dbaudiobook_id = ? AND dbnarrator_id = ?",
			&existingRelation,
			&dbaudiobookID,
			&narratorID,
		)

		if existingRelation == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbaudiobook_narrators (dbaudiobook_id, dbnarrator_id, position)
					 VALUES (?, ?, ?)`,
				&dbaudiobookID, &narratorID, &narratorIndex,
			)
		}
	}

	// Add chapters to the database.
	// Gather the existence checks up front - ExecNTx below holds the write
	// lock for the whole transaction, and a read helper called from inside it
	// would deadlock on that same lock.
	missingChapters := make([]int, 0, len(chapters))

	for chapterIndex := range chapters {
		var existingChapter uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbaudiobook_chapters WHERE dbaudiobook_id = ? AND chapter_number = ?",
			&existingChapter, &dbaudiobookID, &chapters[chapterIndex].ChapterNumber)

		if existingChapter == 0 {
			missingChapters = append(missingChapters, chapterIndex)
		}
	}

	// One transaction for all missing-chapter inserts of this audiobook -
	// per-statement implicit transactions pay a full fsync each, and this loop
	// can run tens to hundreds of times for a single audiobook import.
	_ = database.ExecNTx(func(exec func(querystring string, args ...any) error) error {
		for iIndex := range missingChapters {
			// Calculate end_time_ms as start_time_ms + runtime_ms
			endTimeMs := chapters[missingChapters[iIndex]].StartOffsetMs + chapters[missingChapters[iIndex]].LengthMs

			_ = exec(
				`INSERT INTO dbaudiobook_chapters (dbaudiobook_id, title, chapter_number, position, start_time_ms, end_time_ms, runtime_ms)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				&dbaudiobookID,
				&chapters[missingChapters[iIndex]].Title,
				&chapters[missingChapters[iIndex]].ChapterNumber,
				&chapters[missingChapters[iIndex]].Number,
				&chapters[missingChapters[iIndex]].StartOffsetMs,
				&endTimeMs,
				&chapters[missingChapters[iIndex]].LengthMs,
			)
		}

		return nil
	})

	// Add main title to titles table
	mainSlug := logger.StringToSlugCached(details.Title)

	var existingMainTitle uint

	database.Scanrowsdyn(false,
		"SELECT id FROM dbaudiobook_titles WHERE dbaudiobook_id = ? AND slug = ?",
		&existingMainTitle, &dbaudiobookID, &mainSlug)

	if existingMainTitle == 0 {
		_, _ = database.ExecNid(
			`INSERT INTO dbaudiobook_titles (dbaudiobook_id, title, slug)
			 VALUES (?, ?, ?)`,
			&dbaudiobookID, &details.Title, &mainSlug,
		)
	}

	// Add alternate title if subtitle exists
	if details.Subtitle != "" {
		fullTitle := logger.JoinStrings(details.Title, ": ", details.Subtitle)
		fullSlug := logger.StringToSlugCached(fullTitle)

		var existingTitle uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbaudiobook_titles WHERE dbaudiobook_id = ? AND slug = ?",
			&existingTitle, &dbaudiobookID, &fullSlug)

		if existingTitle == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbaudiobook_titles (dbaudiobook_id, title, slug)
				 VALUES (?, ?, ?)`,
				&dbaudiobookID, &fullTitle, &fullSlug,
			)
		}
	}

	// Get or create tracked authors for authors on the audiobook.
	// For single-author: track with track_mode='audiobooks'.
	// For 2-3 author collaborations: primary gets 'audiobooks', secondary get 'none'.
	// For anthologies (4+ authors): skip creating new tracking entries entirely.
	var trackedAuthorID uint

	if listid == -1 {
		return logger.ErrListnameEmpty
	}

	isMultiAuthor := len(details.Authors) > 1
	isCompilation := len(details.Authors) > 3
	listName2 := cfgp.Lists[listid].Name

	if !isCompilation {
		for authorIndex2 := range details.Authors {
			if details.Authors[authorIndex2] == "" {
				continue
			}

			// Reuse AddOrGetAuthor's case-insensitive/slug-fallback lookup -
			// a plain "name = ?" match here can silently miss the row just
			// confirmed to exist above (AddOrGetAuthor, line ~1433) whenever
			// this author string's casing differs from what's stored.
			dbauthorID := AddOrGetAuthor(details.Authors[authorIndex2])
			if dbauthorID == 0 {
				continue
			}

			// Check if tracked author already exists under any list of this config
			existingTrackedID := trackedIDInConfigList(
				"authors",
				"dbauthor_id",
				&dbauthorID,
				cfgp,
				&listName2,
			)

			// Determine if this is the primary author we want to track
			isPrimary := authorIndex2 == 0 || !isMultiAuthor

			trackMode := "audiobooks"
			if isMultiAuthor && !isPrimary {
				trackMode = "none"
			}

			if existingTrackedID == 0 {
				result, err := database.ExecNid(
					`INSERT INTO authors (dbauthor_id, listname, track_mode, dont_search)
					 VALUES (?, ?, ?, 0)`,
					&dbauthorID, &listName2, &trackMode,
				)
				if err != nil {
					continue
				}

				newID := logger.Int64ToUint(result)
				if isPrimary {
					trackedAuthorID = newID
				}

				logger.Logtype("debug", 1).
					Str("author", details.Authors[authorIndex2]).
					Str("list", listName2).
					Str("track_mode", trackMode).
					Msg("Added author to tracking list")
			} else if isPrimary {
				trackedAuthorID = existingTrackedID
			}
		}
	}

	// For anthologies or if primary wasn't found, find existing tracking entry for first author
	if trackedAuthorID == 0 && len(details.Authors) > 0 && details.Authors[0] != "" {
		dbauthorID := AddOrGetAuthor(details.Authors[0])

		if dbauthorID > 0 {
			trackedAuthorID = trackedIDInConfigList(
				"authors",
				"dbauthor_id",
				&dbauthorID,
				cfgp,
				&listName2,
			)
		}
	}

	// Shared list-entry logic: ignore/replace lists and one entry per media config.
	spec := audiobookEntrySpec()

	spec.trackedParentID = trackedAuthorID

	if err := checkaddMediaEntry(
		&dbaudiobookID, cfgp, &cfgp.Lists[listid], details.ASIN, spec,
	); err != nil {
		if errors.Is(err, errAudiobookIgnored) {
			return nil
		}

		return err
	}

	if trackedAuthorID > 0 {
		// Link an existing audiobook entry to the author if not already linked
		_, _ = database.ExecNid(
			`UPDATE audiobooks SET author_id = ? WHERE dbaudiobook_id = ? AND listname = ? COLLATE NOCASE AND coalesce(author_id, 0) = 0`,
			&trackedAuthorID,
			&dbaudiobookID,
			&listName2,
		)
	}

	return nil
}

// addAudiobookFromBookToDatabase adds an audiobook from a book search result (from OpenLibrary/Goodreads).
// This is a fallback when audiobook-specific metadata is not available.
// Note: Language filtering not applied here since BookSearchResult doesn't include language data.
// Language filtering should be done when using Audible/Audnex providers which have proper language metadata.
func addAudiobookFromBookToDatabase(
	_ context.Context,
	book *apiexternal_v2.BookSearchResult,
	cfgp *config.MediaTypeConfig,
	listid int,
) error {
	if book == nil || book.Title == "" {
		return logger.ErrNotFound
	}

	// Check if audiobook already exists. dbaudiobooks has no ISBN column, so
	// rows from this path carry no ASIN; earlier versions stored the ISBN in
	// asin, so those rows are still matched by it.
	var existingID uint

	if book.ISBN13 != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbaudiobooks WHERE asin = ?",
			&existingID,
			&book.ISBN13,
		)
	}

	if existingID == 0 && book.ISBN10 != "" {
		database.Scanrowsdyn(
			false,
			"SELECT id FROM dbaudiobooks WHERE asin = ?",
			&existingID,
			&book.ISBN10,
		)
	}

	if existingID == 0 {
		existingID = findAudiobookByTitleAuthor(&book.Title, book.Authors)
	}

	// Don't check book.ID for audible_id since it's not an actual Audible ASIN (it's an OpenLibrary work ID)

	var dbaudiobookID uint

	slug := logger.StringToSlugCached(book.Title)
	year := uint16(book.PublishYear) // safe: value within target type range

	if existingID > 0 {
		dbaudiobookID = existingID
		_, _ = database.ExecNid(
			`UPDATE dbaudiobooks SET
				description = CASE WHEN description = '' OR description IS NULL THEN ? ELSE description END,
				cover_url = CASE WHEN cover_url = '' OR cover_url IS NULL THEN ? ELSE cover_url END,
				updated_at = current_timestamp
			 WHERE id = ?`,
			&book.Description, &book.CoverURL, &dbaudiobookID,
		)
		logger.Logtype("debug", 1).
			Str("audiobook", book.Title).
			Uint("id", dbaudiobookID).
			Msg("Audiobook already exists in database")
	} else {
		// Don't store OpenLibrary work IDs (starting with "/works/") or OpenLibrary IDs (starting with "OL") in audible_id field
		// The audible_id field should only contain actual Audible ASINs (which typically start with "B0")
		var audibleID *string

		if book.ID != "" && !strings.Contains(book.ID, "/works/") &&
			!strings.HasPrefix(book.ID, "OL") {
			// This might be an actual ASIN, store it
			audibleID = &book.ID
		}

		// Default language to empty string since BookSearchResult doesn't provide language data
		language := ""

		result, err := database.ExecNid(
			`INSERT INTO dbaudiobooks (title, asin, audible_id, slug, year, description, cover_url, language)
			 VALUES (?, '', ?, ?, ?, ?, ?, ?)`,
			&book.Title,
			audibleID,
			&slug,
			&year,
			&book.Description,
			&book.CoverURL,
			&language,
		)
		if err != nil {
			return err
		}

		dbaudiobookID = logger.Int64ToUint(result)
		logger.Logtype("info", 0).
			Str("audiobook", book.Title).
			Uint("id", dbaudiobookID).
			Msg("Added audiobook to database")
		NotifyAdded(cfgp, providers.EventAddedToDB, "", dbaudiobookID)

		if config.GetSettingsGeneral().UseMediaCache {
			database.AppendCacheThreeString(
				logger.CacheDBAudiobook,
				syncops.DbstaticThreeStringTwoInt{
					Str1: book.Title,
					Str2: slug,
					Num1: int(year),
					Num2: dbaudiobookID,
				},
			)
		}
	}

	// Add authors
	for authorIndex := range book.Authors {
		if book.Authors[authorIndex] == "" {
			continue
		}

		authorID := AddOrGetAuthor(book.Authors[authorIndex])
		if authorID <= 0 {
			continue
		}

		var existingRelation uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbaudiobook_authors WHERE dbaudiobook_id = ? AND dbauthor_id = ?",
			&existingRelation, &dbaudiobookID, &authorID)

		if existingRelation == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbaudiobook_authors (dbaudiobook_id, dbauthor_id, role, position)
					 VALUES (?, ?, 'author', ?)`,
				&dbaudiobookID, &authorID, &authorIndex,
			)
		}
	}

	// Add alternate title if subtitle exists
	if book.Subtitle != "" {
		fullTitle := logger.JoinStrings(book.Title, ": ", book.Subtitle)
		fullSlug := logger.StringToSlugCached(fullTitle)

		var existingTitle uint

		database.Scanrowsdyn(false,
			"SELECT id FROM dbaudiobook_titles WHERE dbaudiobook_id = ? AND slug = ?",
			&existingTitle, &dbaudiobookID, &fullSlug)

		if existingTitle == 0 {
			_, _ = database.ExecNid(
				`INSERT INTO dbaudiobook_titles (dbaudiobook_id, title, slug)
				 VALUES (?, ?, ?)`,
				&dbaudiobookID, &fullTitle, &fullSlug,
			)
		}
	}

	if listid == -1 {
		return logger.ErrListnameEmpty
	}

	// Shared list-entry logic: ignore/replace lists, one entry per media
	// config, and the tracked author link (audiobooks.author_id).
	if err := CheckaddAudiobookEntry(
		&dbaudiobookID, cfgp, &cfgp.Lists[listid], book.Title,
	); err != nil && !errors.Is(err, errAudiobookIgnored) {
		return err
	}

	return nil
}

// findAudiobookByTitleAuthor finds a dbaudiobooks row by case-insensitive
// title plus one of the given authors. Without authors it only matches rows
// that have no author either, so unrelated same-titled books are not merged.
func findAudiobookByTitleAuthor(title *string, authors []string) uint {
	if (*title) == "" {
		return 0
	}

	var id uint

	for authorIndex := range authors {
		if authors[authorIndex] == "" {
			continue
		}

		database.Scanrowsdyn(false,
			`SELECT a.id FROM dbaudiobooks a WHERE a.title = ? COLLATE NOCASE
			 AND EXISTS (SELECT 1 FROM dbaudiobook_authors da JOIN dbauthors au ON au.id = da.dbauthor_id
			             WHERE da.dbaudiobook_id = a.id AND au.name = ? COLLATE NOCASE)
			 ORDER BY a.id LIMIT 1`,
			&id, title, &authors[authorIndex])

		if id != 0 {
			return id
		}
	}

	if len(authors) == 0 {
		database.Scanrowsdyn(false,
			`SELECT a.id FROM dbaudiobooks a WHERE a.title = ? COLLATE NOCASE
			 AND NOT EXISTS (SELECT 1 FROM dbaudiobook_authors da WHERE da.dbaudiobook_id = a.id)
			 ORDER BY a.id LIMIT 1`,
			&id, title)
	}

	return id
}

// DiscoverAndAddAuthorAudiobooks discovers other audiobooks by the same author and adds them to the database.
// This is called after successfully importing an audiobook to automatically add the author's bibliography.
func DiscoverAndAddAuthorAudiobooks(
	ctx context.Context,
	authorName string,
	cfgp *config.MediaTypeConfig,
	listid int,
	_ int,
) int {
	if authorName == "" || listid == -1 {
		return 0
	}

	logger.Logtype("info", 1).
		Str("author", authorName).
		Str("list", cfgp.Lists[listid].Name).
		Msg("Discovering other audiobooks by author")

	// Get Audnex provider from registry
	audnexProvider := providers.GetAudnex()
	if audnexProvider == nil {
		logger.Logtype("debug", 1).
			Str("author", authorName).
			Msg("Audnex provider not available")

		return 0
	}

	// First, search for the author to get their ASIN
	authors, err := audnexProvider.SearchAuthorByName(ctx, authorName)
	if err != nil || len(authors) == 0 {
		logger.Logtype("debug", 1).
			Str("author", authorName).
			Err(err).
			Msg("Failed to find author on Audnex")

		return 0
	}

	best := bestNameMatch(authorName, len(authors),
		func(i int) string { return authors[i].Name }, nil)
	if best == -1 {
		logger.Logtype("info", 1).
			Str("author", authorName).
			Str("candidate", authors[0].Name).
			Msg("No Audnex author matched the requested name - skipping discovery")

		return 0
	}

	authorASIN := authors[best].ID

	logger.Logtype("debug", 1).
		Str("author", authorName).
		Str("asin", authorASIN).
		Str("matched_name", authors[best].Name).
		Msg("Found author on Audnex")

	// Get all audiobooks by this author
	audiobooks, err := audnexProvider.GetAuthorBooks(ctx, authorASIN)
	if err != nil || len(audiobooks) == 0 {
		logger.Logtype("debug", 1).
			Str("author", authorName).
			Str("asin", authorASIN).
			Err(err).
			Msg("Failed to get audiobooks by author from Audnex")

		return 0
	}

	logger.Logtype("info", 1).
		Str("author", authorName).
		Int("audiobooks_found", len(audiobooks)).
		Msg("Found audiobooks by author")

	// Get Goodreads provider for additional metadata
	grProvider := providers.GetGoodreads()

	// Add each audiobook to the database
	audiobooksAdded := 0
	for audiobookIndex := range audiobooks {
		if err := ctx.Err(); err != nil {
			break
		}

		// Skip if we already have this audiobook
		var existingID uint

		if audiobooks[audiobookIndex].ASIN != "" {
			database.Scanrowsdyn(false, "SELECT id FROM dbaudiobooks WHERE asin = ?",
				&existingID, &audiobooks[audiobookIndex].ASIN)
		}

		if existingID == 0 && audiobooks[audiobookIndex].ID != "" {
			database.Scanrowsdyn(false, "SELECT id FROM dbaudiobooks WHERE audible_id = ?",
				&existingID, &audiobooks[audiobookIndex].ID)
		}

		if existingID > 0 {
			logger.Logtype("debug", 2).
				Str("audiobook", audiobooks[audiobookIndex].Title).
				Str("author", authorName).
				Msg("Audiobook already in database, skipping")

			continue
		}

		// Import and merge audiobook data from multiple sources
		err = importAndMergeAudiobook(
			ctx,
			audiobooks[audiobookIndex].ASIN,
			&audiobooks[audiobookIndex],
			audnexProvider,
			grProvider,
			cfgp,
			listid,
		)
		if err == nil {
			audiobooksAdded++

			logger.Logtype("info", 1).
				Str("audiobook", audiobooks[audiobookIndex].Title).
				Str("author", authorName).
				Msg("Added audiobook from author discovery")
		} else {
			logger.Logtype("debug", 2).
				Str("audiobook", audiobooks[audiobookIndex].Title).
				Str("author", authorName).
				Err(err).
				Msg("Failed to add audiobook from author discovery")
		}
	}

	if audiobooksAdded > 0 {
		logger.Logtype("info", 0).
			Str("author", authorName).
			Int("audiobooks_added", audiobooksAdded).
			Int("total_found", len(audiobooks)).
			Msg("Author discovery completed")
	}

	return audiobooksAdded
}
