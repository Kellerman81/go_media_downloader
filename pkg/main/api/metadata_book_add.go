package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

const bookAddRoute = "/add/book"

func bookIDRequiredText() string { return t("OpenLibrary ID, ISBN or Goodreads ID is required") }

var (
	openLibraryBookPattern = regexp.MustCompile(`^OL[0-9]+[WM]$`)
	bookISBNLabel          = regexp.MustCompile(`^ISBN(?:-1[03])?(?:[\s\p{Zs}]*:|[\s\p{Zs}]+)`)
	bookISBNPattern        = regexp.MustCompile(`^(?:[0-9]{13}|[0-9]{9}[0-9X])$`)
)

func openLibraryBookID(value string) string {
	id := strings.ToUpper(strings.TrimSpace(value))

	id = strings.TrimPrefix(strings.TrimPrefix(id, "/WORKS/"), "/BOOKS/")

	if openLibraryBookPattern.MatchString(id) {
		return id
	}

	return ""
}

func goodreadsBookID(value string) string {
	id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || id == 0 {
		return ""
	}

	return strconv.FormatUint(id, 10)
}

func bookISBN(value string) string {
	id := bookISBNLabel.ReplaceAllString(strings.ToUpper(strings.TrimSpace(value)), "")

	id = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Dash, r) {
			return -1
		}

		return r
	}, id)

	if bookISBNPattern.MatchString(id) {
		return id
	}

	return ""
}

type bookIdentifiers struct{ openLibrary, isbn, goodreads, otherISBN string }

func bookIDsFromForm(form url.Values) bookIdentifiers {
	return bookIdentifiers{
		openLibrary: openLibraryBookID(
			form.Get("openlibrary_id"),
		),
		isbn: bookISBN(form.Get("isbn")),
		goodreads: goodreadsBookID(
			form.Get("goodreads_id"),
		),
		otherISBN: bookISBN(form.Get("other_isbn")),
	}
}

func bookIDsFromSearch(book apiexternal_v2.BookSearchResult) bookIdentifiers {
	isbn13, isbn10 := bookISBN(book.ISBN13), bookISBN(book.ISBN10)
	ids := bookIdentifiers{openLibrary: openLibraryBookID(book.ID), isbn: cmp.Or(isbn13, isbn10)}

	if isbn13 != "" {
		ids.otherISBN = isbn10
	}

	if book.ProviderType == apiexternal_v2.ProviderGoodreads {
		ids.goodreads = goodreadsBookID(book.ID)
	}

	return ids
}

func (ids bookIdentifiers) externalID() string {
	switch {
	case ids.openLibrary != "":
		return logger.JoinStrings(provOpenLibrary+":", ids.openLibrary)
	case ids.goodreads != "":
		return logger.JoinStrings(provGoodreads+":", ids.goodreads)
	case ids.isbn != "":
		return logger.JoinStrings("isbn:", ids.isbn)
	default:
		return ""
	}
}

func firstBookAuthor(names []string) string {
	for nameIndex := range names {
		name := names[nameIndex]
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}

	return ""
}

func bookSearchAttributes(book apiexternal_v2.BookSearchResult) gomponents.Node {
	ids := bookIDsFromSearch(book)

	return gomponents.Group([]gomponents.Node{
		html.Data("openlibrary-id", ids.openLibrary),
		html.Data("goodreads-id", ids.goodreads),
		html.Data("isbn", ids.isbn),
		html.Data("other-isbn", ids.otherISBN),
		html.Data("title", book.Title),
		html.Data("author", firstBookAuthor(book.Authors)),
		gomponents.If(book.PublishYear > 0, html.Data("year", strconv.Itoa(book.PublishYear))),
	})
}

// bookIDsFromReference also accepts ISBNs pasted with their printed label.
func bookIDsFromReference(value string) bookIdentifiers {
	value = strings.TrimSpace(value)
	if isbn := bookISBN(value); isbn != "" {
		return bookIdentifiers{isbn: isbn}
	}

	source, id, prefixed := strings.Cut(value, ":")
	if !prefixed {
		return bookIdentifiers{openLibrary: openLibraryBookID(value)}
	}

	switch strings.ToLower(source) {
	case provOpenLibrary:
		return bookIdentifiers{openLibrary: openLibraryBookID(id)}
	case provGoodreads:
		return bookIdentifiers{goodreads: goodreadsBookID(id)}
	}

	return bookIdentifiers{}
}

func (ids bookIdentifiers) put(form url.Values) {
	form.Set("openlibrary_id", ids.openLibrary)
	form.Set("isbn", ids.isbn)
	form.Set("other_isbn", ids.otherISBN)
	form.Set("goodreads_id", ids.goodreads)
}

func (ids bookIdentifiers) lookup(ctx context.Context) (*apiexternal_v2.BookDetails, error) {
	switch {
	case ids.openLibrary != "":
		return providers.SharedOpenLibrary().GetBookByID(ctx, ids.openLibrary)
	case ids.goodreads != "":
		if p := providers.GetGoodreads(); p != nil {
			return p.GetBookByID(ctx, ids.goodreads)
		}

		if ids.isbn == "" {
			return nil, errProviderUnavailable
		}
	}

	return providers.SharedOpenLibrary().SearchByISBN(ctx, ids.isbn)
}

func openLibraryBookPath(id string) string {
	if strings.HasSuffix(id, "M") {
		return logger.JoinStrings("/books/", id)
	}

	return logger.JoinStrings("/works/", id)
}

const bookIdentifierMatch = `(?1 <> '' AND d.openlibrary_id IN (?1, ?2)) OR (?3 <> '' AND d.goodreads_id = ?3)
	OR (?4 <> '' AND (d.isbn_13 = ?4 OR d.isbn_10 = ?4))
	OR (?5 <> '' AND (d.isbn_13 = ?5 OR d.isbn_10 = ?5))`

func (ids bookIdentifiers) matchArgs() []any {
	return []any{
		ids.openLibrary,
		openLibraryBookPath(ids.openLibrary),
		ids.goodreads,
		ids.isbn,
		ids.otherISBN,
	}
}

func bookMetadataID(ids bookIdentifiers) uint {
	return database.Getdatarow[uint](
		false,
		"SELECT d.id FROM dbbooks d WHERE "+bookIdentifierMatch+" ORDER BY d.id LIMIT 1",
		ids.matchArgs()...)
}

// AddBookToDatabase adds an identified search result and links it to the selected list.
func AddBookToDatabase(c *gin.Context) {
	listName := c.PostForm("book_list")
	if listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("List name is required")})

		return
	}

	listName, ok := configuredListName(c, listName, "book")
	if !ok {
		return
	}

	quality := c.PostForm("book_quality_profile")
	if !configuredListQuality(c, listName, "book", quality) {
		return
	}

	ids := bookIDsFromForm(c.Request.PostForm)
	if ids.externalID() == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": bookIDRequiredText()})

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	dbBookID := bookMetadataID(ids)

	var authors []string

	newBook := false

	if dbBookID == 0 {
		details, err := ids.lookup(ctx)
		if err == nil && (details == nil || details.Title == "") {
			err = logger.ErrNotFound
		}

		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to get book details")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": logger.JoinStrings(t("Failed to get book details: "), err.Error())},
			)

			return
		}

		details.OpenLibraryID = cmp.Or(
			ids.openLibrary,
			details.OpenLibraryID,
			details.OpenLibraryWork,
		)
		details.GoodreadsID = cmp.Or(ids.goodreads, details.GoodreadsID)

		switch len(ids.isbn) {
		case 10:
			details.ISBN10 = cmp.Or(details.ISBN10, ids.isbn)
		case 13:
			details.ISBN13 = cmp.Or(details.ISBN13, ids.isbn)
		}

		authors = details.Authors
		dbBookID = bookMetadataID(bookIdentifiers{
			openLibrary: openLibraryBookID(details.OpenLibraryID), goodreads: details.GoodreadsID,
			isbn: bookISBN(details.ISBN13), otherISBN: bookISBN(details.ISBN10),
		})

		if details.PublishYear == 0 {
			details.PublishYear, _ = strconv.Atoi(c.PostForm("request_year"))
		}

		if dbBookID == 0 {
			dbBookID = storedBook(&apiexternal_v2.BookSearchResult{
				ID:           details.ID,
				ProviderType: details.ProviderType,
				Title:        details.Title,
				PublishYear:  details.PublishYear,
				Authors:      []string{cmp.Or(firstBookAuthor(authors), c.PostForm("book_author"))},
			})
		}

		if dbBookID == 0 {
			dbBookID, err = insertBookMetadata(details)
			if err != nil {
				logger.Logtype("error", 0).Err(err).Msg("Failed to insert book")
				c.JSON(
					http.StatusInternalServerError,
					gin.H{
						"error": logger.JoinStrings(
							t("Failed to add book to database: "),
							err.Error(),
						),
					},
				)

				return
			}

			newBook = true
		}
	}

	if err := importfeed.LinkBookAuthors(dbBookID, authors, c.PostForm("book_author")); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Failed to save book authors")
		c.JSON(http.StatusInternalServerError, gin.H{"error": t("Failed to add book to database")})

		return
	}

	if quality == "" {
		if cfg, index := findBookCfgpAndListID(listName); cfg != nil && index >= 0 {
			quality = cmp.Or(cfg.Lists[index].TemplateQuality, cfg.TemplateQuality)
		}
	}

	var entryID uint

	err := database.Getdb(false).
		QueryRowContext(ctx, `INSERT INTO books (dbbook_id, listname, missing, quality_profile, book_series_id, author_id)
		SELECT ?, ?, 1, ?, NULL, NULL
		WHERE NOT EXISTS (SELECT 1 FROM books WHERE dbbook_id = ? AND listname = ? COLLATE NOCASE)
		RETURNING id`, dbBookID, listName, quality, dbBookID, listName).
		Scan(&entryID)

	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": tf("Book already exists in list '%s'", listName)},
		)

		return
	}

	if err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Failed to add book to list")
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": logger.JoinStrings(t("Failed to add book: "), err.Error())},
		)

		return
	}

	if newBook {
		importfeed.TranslateBook(ctx, &dbBookID)
	}

	notifyManualAdd("book", listName, dbBookID, newBook)
	c.JSON(
		http.StatusOK,
		gin.H{
			"success":  logger.JoinStrings(t("Book added successfully to "), listName),
			"entry_id": entryID,
		},
	)
}

func insertBookMetadata(book *apiexternal_v2.BookDetails) (uint, error) {
	var published any

	if !book.PublishDate.IsZero() {
		published = book.PublishDate
	}

	id, err := database.ExecNid(
		`INSERT INTO dbbooks
		(title, original_title, isbn_13, isbn_10, asin, openlibrary_id, goodreads_id, description, publisher,
		publish_date, page_count, language, genres, cover_url, dbauthor_id, dbbook_series_id, series_position,
		average_rating, ratings_count, year, slug)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?, ?, ?)`,
		&book.Title,
		&book.Title,
		&book.ISBN13,
		&book.ISBN10,
		&book.ASIN,
		&book.OpenLibraryID,
		&book.GoodreadsID,
		&book.Description,
		&book.Publisher,
		published,
		&book.PageCount,
		&book.Language,
		logger.JoinStringsSep(book.Genres, ", "),
		&book.CoverURL,
		&book.SeriesPosition,
		&book.AverageRating,
		&book.RatingsCount,
		&book.PublishYear,
		logger.StringToSlugCached(book.Title),
	)
	if err != nil {
		return 0, err
	}

	return logger.Int64ToUint(id), nil
}
