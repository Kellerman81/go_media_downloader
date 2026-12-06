package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audible"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Book metadata provider keys.
const (
	provOpenLibrary = "openlibrary"
	provGoodreads   = "goodreads"
)

// optionsSelectCol renders a labelled <select> column with explicit value/label pairs.
func optionsSelectCol(id, label string, values, labels []string, cols int) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(values))
	for i, v := range values {
		lbl := v
		if i < len(labels) {
			lbl = labels[i]
		}

		opts = append(opts, html.Option(html.Value(v), gomponents.Text(lbl)))
	}

	if len(values) == 0 {
		opts = append(opts, html.Option(html.Value(""), gomponents.Text(t("(none configured)"))))
	}

	return html.Div(
		html.Class(fmt.Sprintf("col-md-%d", cols)),
		html.Label(html.For(id), html.Class("form-label"), gomponents.Text(label)),
		html.Select(append([]gomponents.Node{
			html.Class("form-select"), html.ID(id), html.Name(id),
		}, opts...)...),
	)
}

// bookProviderOptions returns the configured book metadata providers (values, labels).
func bookProviderOptions() ([]string, []string) {
	values := []string{provOpenLibrary}
	labels := []string{"OpenLibrary"}

	if providers.GetGoodreads() != nil {
		values = append(values, provGoodreads)
		labels = append(labels, "Goodreads")
	}

	return values, labels
}

// bookMetadataSearchContent renders the 3-mode "Add Books" page.
func bookMetadataSearchContent(
	mediaConfigs, qualityProfiles []string,
	csrfToken string,
) gomponents.Node {
	provVals, provLabels := bookProviderOptions()

	return html.Div(
		html.Class("config-section-enhanced"),

		renderPageHeaderActions(t("Add Books"), t(
			"Search book metadata providers and add single titles or an author's catalogue to your library",
		)),

		html.Div(
			html.Class("container-fluid"),
			html.Input(html.Type("hidden"), html.ID("bk_csrf"), html.Value(csrfToken)),
			musicTabs(
				[]pageTab{
					{id: "bk1", icon: "fas fa-book", label: t("Single Book")},
					{id: "bk2", icon: "fas fa-user-plus", label: t("Full Author")},
					{id: "bk3", icon: "fas fa-list-check", label: t("Selected Books")},
					{id: "bk4", icon: "fas fa-edit", label: t("Manual Entry")},
				},

				musicTabPane("bk1", true,
					musicCardWrap(
						t("Search for a single book"),
						t(
							"Enter a title (and optionally an author), pick a provider, then add any match.",
						),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"bk1_provider",
								t("Provider"),
								provVals,
								provLabels,
								2,
							),
							musicInputCol(
								"bk1_title",
								t("Title"),
								t("Enter book title..."),
								3,
								true,
							),
							musicInputCol(
								"bk1_author",
								t("Author (optional)"),
								t("Enter author..."),
								3,
								false,
							),
							musicListSelectCol("bk1_list", mediaConfigs, 2),
							musicButtonCol(t("Search"), "fas fa-search", "bookSearch('bk1')"),
						),
					),
					html.Div(html.ID("bk1_results"), html.Class("mt-3")),
				),

				musicTabPane("bk2", false,
					musicCardWrap(
						t("Add a complete author"),
						t(
							"Enter an author name and add their whole catalogue. A background job imports every book found for that author.",
						),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"bk2_provider",
								t("Provider"),
								provVals,
								provLabels,
								2,
							),
							musicInputCol(
								"bk2_author",
								t("Author Name"),
								t("Enter author name..."),
								4,
								true,
							),
							musicListSelectCol("bk2_list", mediaConfigs, 3),
							html.Div(html.Class("col-md-3 d-grid"),
								html.Button(
									html.Type("button"),
									html.Class("btn btn-success"),
									gomponents.Attr("onclick", "bookAddAuthor()"),
									html.I(
										html.Class("fas fa-user-plus me-1"),
										gomponents.Attr("aria-hidden", "true"),
									),
									gomponents.Text(t("Add Author")),
								),
							),
						),
						html.Div(
							html.Class("mt-2"),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								gomponents.Attr("onclick", "bookSearch('bk2')"),
								html.I(
									html.Class("fas fa-eye me-1"),
									gomponents.Attr("aria-hidden", "true"),
								),
								gomponents.Text(t("Preview books by this author")),
							),
						),
					),
					html.Div(html.ID("bk2_results"), html.Class("mt-3")),
				),

				musicTabPane("bk3", false,
					musicCardWrap(t("Add selected books of an author"),
						t("Search an author's books, then pick exactly which titles to add."),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"bk3_provider",
								t("Provider"),
								provVals,
								provLabels,
								2,
							),
							musicInputCol(
								"bk3_author",
								t("Author Name"),
								t("Enter author name..."),
								4,
								true,
							),
							musicListSelectCol("bk3_list", mediaConfigs, 3),
							musicButtonCol(t("Search"), "fas fa-search", "bookSearch('bk3')"),
						),
					),
					html.Div(html.ID("bk3_results"), html.Class("mt-3")),
				),

				musicTabPane("bk4", false,
					musicCardWrap(t("Add a book manually"),
						t("Add a book with no provider match by entering its details directly."),
						html.Div(
							html.Class("row g-3 align-items-end"),
							musicInputCol(
								"bk4_title",
								t("Title"),
								t("Enter book title..."),
								4,
								true,
							),
							musicInputCol("bk4_year", t("Year"), "YYYY", 2, false),
							musicInputCol(
								"bk4_author",
								t("Author"),
								t("Enter author..."),
								3,
								false,
							),
							musicListSelectCol("bk4_list", mediaConfigs, 3),
						),
						html.Div(
							html.Class("row g-3 align-items-end mt-1"),
							musicInputCol("bk4_isbn", "ISBN", "ISBN-13 or ISBN-10", 3, false),
							musicInputCol(
								"bk4_publisher",
								t("Publisher"),
								t("Enter publisher..."),
								3,
								false,
							),
							optionsSelectCol(
								"bk4_quality_profile",
								t("Quality Profile"),
								qualityProfiles,
								qualityProfiles,
								3,
							),
							html.Div(html.Class("col-md-3 d-grid"),
								html.Button(
									html.Type("button"),
									html.Class("btn btn-secondary"),
									gomponents.Attr("onclick", "bookAddManual()"),
									html.I(
										html.Class("fas fa-plus me-1"),
										gomponents.Attr("aria-hidden", "true"),
									),
									gomponents.Text(t("Add Book Manually")),
								),
							),
						),
					),
					html.Div(html.ID("bk4_results"), html.Class("mt-3")),
				),
			),
			bookSearchScript(),
			listQualityScript(
				"book",
				mediaConfigs,
				map[string]string{"bk4_list": "bk4_quality_profile"},
			),
		),
	)
}

// audiobookMetadataSearchContent renders the 3-mode "Add Audiobooks" page.
func audiobookMetadataSearchContent(
	mediaConfigs, qualityProfiles []string,
	csrfToken string,
) gomponents.Node {
	regionVals := []string{"de", "us", "uk", "fr"}
	regionLabels := []string{"Audible.de", "Audible.com", "Audible.co.uk", "Audible.fr"}

	return html.Div(
		html.Class("config-section-enhanced"),

		renderPageHeaderActions(t("Add Audiobooks"), t(
			"Search Audible and add single audiobooks or an author's catalogue to your library",
		)),

		html.Div(
			html.Class("container-fluid"),
			html.Input(html.Type("hidden"), html.ID("ab_csrf"), html.Value(csrfToken)),
			musicTabs(
				[]pageTab{
					{id: "ab1", icon: "fas fa-headphones", label: t("Single Audiobook")},
					{id: "ab2", icon: "fas fa-user-plus", label: t("Full Author")},
					{id: "ab3", icon: "fas fa-list-check", label: t("Selected Audiobooks")},
					{id: "ab4", icon: "fas fa-edit", label: t("Manual Entry")},
				},

				musicTabPane("ab1", true,
					musicCardWrap(
						t("Search for a single audiobook"),
						t(
							"Enter a title (and optionally an author), pick an Audible region, then add any match.",
						),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"ab1_region",
								t("Region"),
								regionVals,
								regionLabels,
								2,
							),
							musicInputCol(
								"ab1_title",
								t("Title"),
								t("Enter audiobook title..."),
								3,
								true,
							),
							musicInputCol(
								"ab1_author",
								t("Author (optional)"),
								t("Enter author..."),
								3,
								false,
							),
							musicListSelectCol("ab1_list", mediaConfigs, 2),
							musicButtonCol(t("Search"), "fas fa-search", "audiobookSearch('ab1')"),
						),
					),
					html.Div(html.ID("ab1_results"), html.Class("mt-3")),
				),

				musicTabPane("ab2", false,
					musicCardWrap(
						t("Add a complete author"),
						t(
							"Enter an author name and add their whole catalogue. A background job imports every audiobook found for that author.",
						),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"ab2_region",
								t("Region"),
								regionVals,
								regionLabels,
								2,
							),
							musicInputCol(
								"ab2_author",
								t("Author Name"),
								t("Enter author name..."),
								4,
								true,
							),
							musicListSelectCol("ab2_list", mediaConfigs, 3),
							html.Div(html.Class("col-md-3 d-grid"),
								html.Button(
									html.Type("button"),
									html.Class("btn btn-success"),
									gomponents.Attr("onclick", "audiobookAddAuthor()"),
									html.I(
										html.Class("fas fa-user-plus me-1"),
										gomponents.Attr("aria-hidden", "true"),
									),
									gomponents.Text(t("Add Author")),
								),
							),
						),
						html.Div(
							html.Class("mt-2"),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								gomponents.Attr("onclick", "audiobookSearch('ab2')"),
								html.I(
									html.Class("fas fa-eye me-1"),
									gomponents.Attr("aria-hidden", "true"),
								),
								gomponents.Text(t("Preview audiobooks by this author")),
							),
						),
					),
					html.Div(html.ID("ab2_results"), html.Class("mt-3")),
				),

				musicTabPane("ab3", false,
					musicCardWrap(t("Add selected audiobooks of an author"),
						t("Search an author's audiobooks, then pick exactly which titles to add."),
						html.Div(
							html.Class("row g-3 align-items-end"),
							optionsSelectCol(
								"ab3_region",
								t("Region"),
								regionVals,
								regionLabels,
								2,
							),
							musicInputCol(
								"ab3_author",
								t("Author Name"),
								t("Enter author name..."),
								4,
								true,
							),
							musicListSelectCol("ab3_list", mediaConfigs, 3),
							musicButtonCol(t("Search"), "fas fa-search", "audiobookSearch('ab3')"),
						),
					),
					html.Div(html.ID("ab3_results"), html.Class("mt-3")),
				),

				musicTabPane("ab4", false,
					musicCardWrap(
						t("Add an audiobook manually"),
						t(
							"Add an audiobook with no provider match by entering its details directly.",
						),
						html.Div(
							html.Class("row g-3 align-items-end"),
							musicInputCol(
								"ab4_title",
								t("Title"),
								t("Enter audiobook title..."),
								4,
								true,
							),
							musicInputCol(
								"ab4_author",
								t("Author"),
								t("Enter author..."),
								3,
								false,
							),
							musicInputCol(
								"ab4_narrator",
								t("Narrator"),
								t("Enter narrator..."),
								3,
								false,
							),
							musicListSelectCol("ab4_list", mediaConfigs, 2),
						),
						html.Div(
							html.Class("row g-3 align-items-end mt-1"),
							musicInputCol("ab4_asin", "ASIN", t("Audible ASIN"), 3, false),
							musicInputCol(
								"ab4_runtime",
								t("Runtime (minutes)"),
								"e.g. 480",
								2,
								false,
							),
							optionsSelectCol(
								"ab4_quality_profile",
								t("Quality Profile"),
								qualityProfiles,
								qualityProfiles,
								3,
							),
							html.Div(html.Class("col-md-4 d-grid"),
								html.Button(
									html.Type("button"),
									html.Class("btn btn-secondary"),
									gomponents.Attr("onclick", "audiobookAddManual()"),
									html.I(
										html.Class("fas fa-plus me-1"),
										gomponents.Attr("aria-hidden", "true"),
									),
									gomponents.Text(t("Add Audiobook Manually")),
								),
							),
						),
					),
					html.Div(html.ID("ab4_results"), html.Class("mt-3")),
				),
			),
			audiobookSearchScript(),
			listQualityScript(
				"audiobook",
				mediaConfigs,
				map[string]string{"ab4_list": "ab4_quality_profile"},
			),
		),
	)
}

// ---------------------------------------------------------------------------
// Book search + cards
// ---------------------------------------------------------------------------

// bookSearchDispatch runs a book search on the chosen provider.
func bookSearchDispatch(
	ctx context.Context,
	provider, title, author string,
	limit int,
) ([]apiexternal_v2.BookSearchResult, error) {
	if provider == provGoodreads {
		if p := providers.GetGoodreads(); p != nil {
			query := strings.TrimSpace(strings.TrimSpace(author) + " " + strings.TrimSpace(title))
			return p.SearchBooks(ctx, query, 1)
		}

		return nil, errProviderUnavailable
	}

	return providers.SharedOpenLibrary().SearchBooks(ctx, title, author, limit)
}

// SearchBookMetadata handles book search. view=select renders a checklist (mode 3),
// otherwise add-cards (modes 1 & 2 preview).
func SearchBookMetadata(c *gin.Context) {
	provider := c.PostForm("provider")
	title := c.PostForm("book_title")
	author := c.PostForm("book_author")
	selectView := c.PostForm("view") == "select"

	if title == "" && author == "" {
		renderMusicAlert(c, t("Please enter a title or author"), "warning")

		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	results, err := bookSearchDispatch(ctx, provider, title, author, 25)
	if err != nil {
		logger.Logtype("error", 0).Err(err).Str("provider", provider).Msg("book search failed")
		renderMusicAlert(c, t("Search failed: ")+err.Error(), "danger")

		return
	}

	if len(results) == 0 {
		renderMusicAlert(c, t("No books found."), "warning")

		return
	}

	if selectView {
		renderMusicHTML(c, bookSelectionList(results))

		return
	}

	nodes := make([]gomponents.Node, 0, len(results)+1)

	nodes = append(
		nodes,
		html.H6(html.Class("mb-2"), gomponents.Text(tf("%d books found", len(results)))),
	)

	lists := haveLists(c, "book")

	for i := range results {
		nodes = append(nodes, createBookResultCard(results[i], haveBook(lists, &results[i])))
	}

	renderMusicHTML(c, html.Div(nodes...))
}

// openLibraryWorkID returns the id only when it is an OpenLibrary work id ("OL...W").
// Results from other providers (e.g. Goodreads) use different id schemes, so they fall
// back to ISBN-based adds instead of being mis-treated as OpenLibrary ids.
func openLibraryWorkID(id string) string {
	if strings.HasPrefix(id, "OL") {
		return id
	}

	return ""
}

func createBookResultCard(book apiexternal_v2.BookSearchResult, have bool) gomponents.Node {
	title := book.Title
	if book.PublishYear > 0 {
		title = fmt.Sprintf("%s (%d)", book.Title, book.PublishYear)
	}

	authorStr := strings.Join(book.Authors, ", ")

	return html.Div(
		html.Class("card mb-2"),
		html.Div(html.Class("card-body py-2"),
			html.Div(html.Class("d-flex justify-content-between align-items-start gap-3"),
				metaCover(book.CoverURL, false),
				html.Div(html.Class("flex-grow-1"),
					html.H6(html.Class("card-title mb-1"), gomponents.Text(title)),
					func() gomponents.Node {
						if authorStr != "" {
							return html.Small(
								html.Class("text-muted d-block mb-1"),
								gomponents.Text("by "+authorStr),
							)
						}

						return nil
					}(),
					func() gomponents.Node {
						if book.ISBN13 != "" {
							return html.Span(
								html.Class("badge bg-secondary me-1"),
								gomponents.Text("ISBN: "+book.ISBN13),
							)
						}

						return nil
					}(),
					metaLinks(bookResultLinks(&book)),
				),
				metaAddButton(
					have,
					"btn btn-success btn-sm add-book-btn ms-3",
					html.Data("openlibrary-id", openLibraryWorkID(book.ID)),
					html.Data("isbn", book.ISBN13),
					html.Data("title", book.Title),
					gomponents.If(
						book.PublishYear > 0,
						html.Data("year", strconv.Itoa(book.PublishYear)),
					),
					html.I(html.Class("fas fa-plus me-1"), gomponents.Attr("aria-hidden", "true")),
					gomponents.Text(t("Add Book")),
				),
			),
		),
	)
}

// bookSelectionList renders a checklist of books with an Add Selected bar (mode 3).
func bookSelectionList(results []apiexternal_v2.BookSearchResult) gomponents.Node {
	items := make([]gomponents.Node, 0, len(results))
	for i := range results {
		b := results[i]

		title := b.Title
		if b.PublishYear > 0 {
			title = fmt.Sprintf("%s (%d)", b.Title, b.PublishYear)
		}

		items = append(items, html.Label(
			html.Class("form-check d-flex align-items-center gap-2 mb-0"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input book-select-check mt-0"),
				html.Data("openlibrary-id", openLibraryWorkID(b.ID)),
				html.Data("isbn", b.ISBN13),
				html.Data(
					"title",
					b.Title,
				),
				gomponents.If(b.PublishYear > 0, html.Data("year", strconv.Itoa(b.PublishYear))),
			),
			html.Span(html.Class("form-check-label"), gomponents.Text(title)),
		))
	}

	return html.Div(
		html.Class("border rounded p-2 mt-2 book-select-list"),
		html.Div(html.Class("d-flex justify-content-between align-items-center mb-2"),
			html.Span(html.Class("fw-semibold"), gomponents.Text(tf("%d books", len(items)))),
			html.Div(
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary me-2 select-all-books"),
					gomponents.Text(t("Select all")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-success add-selected-books"),
					html.I(
						html.Class("fas fa-plus me-1"),
						gomponents.Attr("aria-hidden", "true"),
					),
					gomponents.Text(t("Add Selected")),
				),
			),
		),
		html.Div(append([]gomponents.Node{html.Class("d-flex flex-column gap-1")}, items...)...),
	)
}

// AddBooksByAuthor queues a background import of all books by an author.
func AddBooksByAuthor(c *gin.Context) {
	author := c.PostForm("book_author")
	listName := c.PostForm("book_list")

	if author == "" || listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Author and list are required")})

		return
	}

	cfgp, listid := findBookCfgpAndListID(listName)
	if cfgp == nil {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": tf("List '%s' not found in book configuration", listName)},
		)

		return
	}

	authorCopy := author
	if err := worker.Dispatch(
		"add_book_author_"+author+"_"+listName,
		func(_ uint32, ctx context.Context) error {
			err := importfeed.JobImportDBBook(
				ctx,
				&config.ManualConfig{
					ManualBookSettings: config.ManualBookSettings{AuthorName: authorCopy},
				},
				0,
				cfgp,
				listid,
			)
			logger.Logtype("info", 0).
				Str("author", authorCopy).
				Str("list", listName).
				Err(err).
				Msg("AddBooksByAuthor: completed")

			return nil
		},
		"Data",
	); err != nil {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": tf("Could not queue the import: %s", err.Error())},
		)

		return
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"success": tf(
				"Importing books by \"%s\" into %s in the background.",
				author,
				listName,
			),
		},
	)
}

// ---------------------------------------------------------------------------
// Audiobook search + cards
// ---------------------------------------------------------------------------

// audibleProviderForRegion returns the shared Audible provider for the given
// region code; unknown codes fall back to the German store.
func audibleProviderForRegion(region string) *audible.Provider {
	switch region {
	case "us", "uk", "fr":
		return providers.SharedAudible(region)
	default:
		return providers.SharedAudible(string(audible.RegionDE))
	}
}

// SearchAudiobookMetadata handles audiobook search. byauthor=1 searches by author;
// view=select renders a checklist (mode 3).
func SearchAudiobookMetadata(c *gin.Context) {
	region := c.PostForm("audiobook_region")
	title := c.PostForm("audiobook_title")
	author := c.PostForm("audiobook_author")
	byAuthor := c.PostForm("byauthor") == "1"
	selectView := c.PostForm("view") == "select"

	if title == "" && author == "" {
		renderMusicAlert(c, t("Please enter a title or author"), "warning")

		return
	}

	provider := audibleProviderForRegion(region)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		results []apiexternal_v2.AudiobookSearchResult
		err     error
	)

	if byAuthor && author != "" {
		results, err = provider.SearchByAuthor(ctx, author, 25)
	} else {
		query := title
		if author != "" {
			query = strings.TrimSpace(author + " " + title)
		}

		results, err = provider.SearchAudiobooks(ctx, query, 25)
	}

	if err != nil {
		logger.Logtype("error", 0).Err(err).Msg("audiobook search failed")
		renderMusicAlert(c, t("Search failed: ")+err.Error(), "danger")

		return
	}

	if len(results) == 0 {
		renderMusicAlert(c, t("No audiobooks found."), "warning")

		return
	}

	if selectView {
		renderMusicHTML(c, audiobookSelectionList(results))

		return
	}

	nodes := make([]gomponents.Node, 0, len(results)+1)

	nodes = append(
		nodes,
		html.H6(html.Class("mb-2"), gomponents.Text(tf("%d audiobooks found", len(results)))),
	)

	lists := haveLists(c, "audiobook")

	for i := range results {
		nodes = append(
			nodes,
			createAudiobookResultCard(results[i], haveAudiobook(lists, &results[i])),
		)
	}

	renderMusicHTML(c, html.Div(nodes...))
}

func audiobookDurationStr(d time.Duration) string {
	if d <= 0 {
		return ""
	}

	hours := int(d.Hours())
	minutes := int(d.Minutes()) % 60

	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}

	return fmt.Sprintf("%dm", minutes)
}

func createAudiobookResultCard(ab apiexternal_v2.AudiobookSearchResult, have bool) gomponents.Node {
	authorStr := strings.Join(ab.Authors, ", ")
	narratorStr := strings.Join(ab.Narrators, ", ")
	durationStr := audiobookDurationStr(ab.Duration)

	return html.Div(
		html.Class("card mb-2"),
		html.Div(html.Class("card-body py-2"),
			html.Div(html.Class("d-flex justify-content-between align-items-start gap-3"),
				metaCover(ab.CoverURL, true),
				html.Div(html.Class("flex-grow-1"),
					html.H6(html.Class("card-title mb-1"), gomponents.Text(ab.Title)),
					func() gomponents.Node {
						if authorStr != "" {
							return html.Small(
								html.Class("text-muted d-block"),
								gomponents.Text("by "+authorStr),
							)
						}

						return nil
					}(),
					func() gomponents.Node {
						if narratorStr != "" {
							return html.Small(
								html.Class("text-muted d-block mb-1"),
								gomponents.Text(tf("Narrated by: %s", narratorStr)),
							)
						}

						return nil
					}(),
					func() gomponents.Node {
						if durationStr != "" {
							return html.Span(
								html.Class("badge bg-secondary me-1"),
								html.I(
									html.Class("fas fa-clock me-1"),
								),
								gomponents.Text(durationStr),
							)
						}

						return nil
					}(),
					metaLinks(audiobookResultLinks(&ab)),
				),
				metaAddButton(
					have,
					"btn btn-success btn-sm add-audiobook-btn ms-3",
					html.Data("asin", ab.ASIN),
					html.Data("title", ab.Title),
					gomponents.If(
						ab.ReleaseYear > 0,
						html.Data("year", strconv.Itoa(ab.ReleaseYear)),
					),
					html.I(html.Class("fas fa-plus me-1"), gomponents.Attr("aria-hidden", "true")),
					gomponents.Text(t("Add Audiobook")),
				),
			),
		),
	)
}

// audiobookSelectionList renders a checklist of audiobooks with an Add Selected bar.
func audiobookSelectionList(results []apiexternal_v2.AudiobookSearchResult) gomponents.Node {
	items := make([]gomponents.Node, 0, len(results))
	for i := range results {
		ab := results[i]

		label := ab.Title
		if len(ab.Authors) > 0 {
			label = ab.Title + " — " + strings.Join(ab.Authors, ", ")
		}

		items = append(items, html.Label(
			html.Class("form-check d-flex align-items-center gap-2 mb-0"),
			html.Input(
				html.Type("checkbox"), html.Class("form-check-input ab-select-check mt-0"),
				html.Data("asin", ab.ASIN), html.Data("title", ab.Title),
				gomponents.If(ab.ReleaseYear > 0, html.Data("year", strconv.Itoa(ab.ReleaseYear))),
			),
			html.Span(html.Class("form-check-label"), gomponents.Text(label)),
		))
	}

	return html.Div(
		html.Class("border rounded p-2 mt-2 ab-select-list"),
		html.Div(html.Class("d-flex justify-content-between align-items-center mb-2"),
			html.Span(html.Class("fw-semibold"), gomponents.Text(tf("%d audiobooks", len(items)))),
			html.Div(
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary me-2 select-all-ab"),
					gomponents.Text(t("Select all")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-success add-selected-ab"),
					html.I(
						html.Class("fas fa-plus me-1"),
						gomponents.Attr("aria-hidden", "true"),
					),
					gomponents.Text(t("Add Selected")),
				),
			),
		),
		html.Div(append([]gomponents.Node{html.Class("d-flex flex-column gap-1")}, items...)...),
	)
}

// AddAudiobooksByAuthor queues a background import of all audiobooks by an author.
func AddAudiobooksByAuthor(c *gin.Context) {
	author := c.PostForm("audiobook_author")
	listName := c.PostForm("audiobook_list")

	if author == "" || listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Author and list are required")})

		return
	}

	cfgp, listid := findAudiobookCfgpAndListID(listName)
	if cfgp == nil {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": tf("List '%s' not found in audiobook configuration", listName)},
		)

		return
	}

	authorCopy := author
	if err := worker.Dispatch(
		"add_audiobook_author_"+author+"_"+listName,
		func(_ uint32, ctx context.Context) error {
			err := importfeed.JobImportDBAudiobook(
				ctx,
				&config.ManualConfig{
					ManualBookSettings: config.ManualBookSettings{AuthorName: authorCopy},
				},
				0,
				cfgp,
				listid,
			)
			logger.Logtype("info", 0).
				Str("author", authorCopy).
				Str("list", listName).
				Err(err).
				Msg("AddAudiobooksByAuthor: completed")

			return nil
		},
		"Data",
	); err != nil {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": tf("Could not queue the import: %s", err.Error())},
		)

		return
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"success": tf(
				"Importing audiobooks by \"%s\" into %s in the background.",
				author,
				listName,
			),
		},
	)
}

// findBookCfgpAndListID resolves a book list name to its config and index.
func findBookCfgpAndListID(listName string) (*config.MediaTypeConfig, int) {
	allMedia := config.GetSettingsMediaAll()
	if allMedia == nil {
		return nil, -1
	}

	return findCfgpAndListID(listName, "book_", allMedia.Books)
}

// findAudiobookCfgpAndListID resolves an audiobook list name to its config and index.
func findAudiobookCfgpAndListID(listName string) (*config.MediaTypeConfig, int) {
	allMedia := config.GetSettingsMediaAll()
	if allMedia == nil {
		return nil, -1
	}

	return findCfgpAndListID(listName, "audiobook_", allMedia.AudioBooks)
}

// AddBookToDatabase handles adding a book from metadata sources to the database.
func AddBookToDatabase(c *gin.Context) {
	openlibraryID := c.PostForm("openlibrary_id")
	listName := c.PostForm("book_list")
	isbn := c.PostForm("isbn")

	if listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("List name is required")})

		return
	}

	listName, ok := configuredListName(c, listName, "book")
	if !ok {
		return
	}

	if !configuredListQuality(c, listName, "book", c.PostForm("book_quality_profile")) {
		return
	}

	if openlibraryID == "" && isbn == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("OpenLibrary ID or ISBN is required")})

		return
	}

	provider := providers.SharedOpenLibrary()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		bookDetails *apiexternal_v2.BookDetails
		err         error
	)

	if openlibraryID != "" {
		bookDetails, err = provider.GetBookByID(ctx, openlibraryID)
	} else if isbn != "" {
		bookDetails, err = provider.SearchByISBN(ctx, isbn)
	}

	if err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Failed to get book details")
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": t("Failed to get book details: ") + err.Error()},
		)

		return
	}

	// Check if book already exists in dbbooks
	var bookExists []int

	if bookDetails.ISBN13 != "" {
		bookExists = database.GetrowsN[int](
			false,
			1,
			"SELECT id FROM dbbooks WHERE isbn_13 = ?",
			&bookDetails.ISBN13,
		)
	}

	if len(bookExists) == 0 && bookDetails.OpenLibraryID != "" {
		bookExists = database.GetrowsN[int](
			false,
			1,
			"SELECT id FROM dbbooks WHERE openlibrary_id = ?",
			&bookDetails.OpenLibraryID,
		)
	}

	var dbBookID int

	nowTime := time.Now()

	if len(bookExists) == 0 {
		newID, err := database.ExecNid(
			"INSERT INTO dbbooks (title, original_title, isbn_13, isbn_10, asin, openlibrary_id, goodreads_id, description, publisher, publish_date, page_count, language, genres, cover_url, dbauthor_id, dbbook_series_id, series_position, average_rating, ratings_count, year, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			&bookDetails.Title,
			&bookDetails.Title, // Use Title as OriginalTitle since BookDetails doesn't have OriginalTitle
			&bookDetails.ISBN13,
			&bookDetails.ISBN10,
			"",
			&bookDetails.OpenLibraryID,
			"",
			&bookDetails.Description,
			&bookDetails.Publisher,
			&bookDetails.PublishDate,
			&bookDetails.PageCount,
			&bookDetails.Language,
			strings.Join(bookDetails.Genres, ", "),
			&bookDetails.CoverURL,
			0,
			0,
			"",
			0.0,
			0,
			&bookDetails.PublishYear,
			"",
			&nowTime,
			&nowTime,
		)
		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to insert book")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": t("Failed to add book to database: ") + err.Error()},
			)

			return
		}

		dbBookID = int(newID)
		importfeed.TranslateBook(c.Request.Context(), uint(newID))
	} else {
		dbBookID = bookExists[0]
	}

	// Check if book is already in the specified list
	listExists := database.GetrowsN[int](
		false,
		1,
		"SELECT count() FROM books WHERE dbbook_id = ? AND listname = ? COLLATE NOCASE",
		&dbBookID,
		&listName,
	)
	if len(listExists) > 0 && listExists[0] > 0 {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": tf("Book already exists in list '%s'", listName)},
		)

		return
	}

	// Resolve the wanted quality for this list, mirroring AddSeriesToDatabase:
	// an explicitly selected profile wins; otherwise fall back to the list's
	// quality template, then the media group default - unlike leaving this
	// column always empty, which was inconsistent with the series flow.
	bookCfgp, bookListID := findBookCfgpAndListID(listName)

	qualityProfile := c.PostForm("book_quality_profile")
	if qualityProfile == "" && bookCfgp != nil && bookListID >= 0 {
		qualityProfile = bookCfgp.Lists[bookListID].TemplateQuality
		if qualityProfile == "" {
			qualityProfile = bookCfgp.TemplateQuality
		}
	}

	// Add to books table
	if err := database.ExecNErr(
		"INSERT INTO books (dbbook_id, listname, rootpath, missing, quality_reached, quality_profile, blacklisted, dont_upgrade, dont_search, created_at, updated_at) VALUES (?, ?, '', 1, 0, ?, 0, 0, 0, ?, ?)",
		&dbBookID,
		&listName,
		&qualityProfile,
		&nowTime,
		&nowTime,
	); err != nil {
		// ExecN (the fire-and-forget variant previously used here) has no
		// return value - a write failure here was reported to the user as
		// success even though the book was never linked into the list.
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": t("Failed to add book: ") + err.Error()},
		)

		return
	}

	notifyManualAdd(
		"book",
		listName,
		uint(dbBookID),
		len(bookExists) == 0,
	)

	c.JSON(http.StatusOK, gin.H{"success": t("Book added successfully to ") + listName})
}

// AddAudiobookToDatabase handles adding an audiobook from metadata sources to the database.
func AddAudiobookToDatabase(c *gin.Context) {
	asin := c.PostForm("asin")
	listName := c.PostForm("audiobook_list")

	if asin == "" || listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("ASIN and list name are required")})

		return
	}

	listName, ok := configuredListName(c, listName, "audiobook")
	if !ok {
		return
	}

	if !configuredListQuality(c, listName, "audiobook", c.PostForm("audiobook_quality_profile")) {
		return
	}

	// Check if audiobook already exists in dbaudiobooks
	audiobookExists := database.GetrowsN[int](
		false,
		1,
		"SELECT id FROM dbaudiobooks WHERE asin = ?",
		&asin,
	)

	var dbAudiobookID int

	nowTime := time.Now()

	if len(audiobookExists) == 0 {
		// Look the ASIN up in the region it was found in; ASINs are
		// marketplace-specific.
		provider := audibleProviderForRegion(c.PostForm("audiobook_region"))

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		details, err := provider.SearchByASIN(ctx, asin)
		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to get audiobook details")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": t("Failed to get audiobook details: ") + err.Error()},
			)

			return
		}

		runtimeMinutes := int(details.Duration.Minutes())

		newID, err := database.ExecNid(
			"INSERT INTO dbaudiobooks (title, asin, audible_id, runtime_minutes, chapter_count, release_date, publisher, language, abridged, cover_url, sample_url, average_rating, ratings_count, year, slug, dbbook_id, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			&details.Title,
			&asin,
			"",
			&runtimeMinutes,
			0,
			&details.ReleaseDate,
			&details.Publisher,
			&details.Language,
			false, // Abridged - not available in AudiobookDetails
			&details.CoverURL,
			"",
			0.0,
			0,
			&details.ReleaseYear,
			"",
			0,
			&details.Description,
			&nowTime,
			&nowTime,
		)
		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to insert audiobook")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": t("Failed to add audiobook to database: ") + err.Error()},
			)

			return
		}

		dbAudiobookID = int(newID)
	} else {
		dbAudiobookID = audiobookExists[0]
	}

	// Check if audiobook is already in the specified list
	listExists := database.GetrowsN[int](
		false,
		1,
		"SELECT count() FROM audiobooks WHERE dbaudiobook_id = ? AND listname = ? COLLATE NOCASE",
		&dbAudiobookID,
		&listName,
	)
	if len(listExists) > 0 && listExists[0] > 0 {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": tf("Audiobook already exists in list '%s'", listName)},
		)

		return
	}

	// Resolve the wanted quality for this list, mirroring AddSeriesToDatabase.
	audiobookCfgp, audiobookListID := findAudiobookCfgpAndListID(listName)

	qualityProfile := c.PostForm("audiobook_quality_profile")
	if qualityProfile == "" && audiobookCfgp != nil && audiobookListID >= 0 {
		qualityProfile = audiobookCfgp.Lists[audiobookListID].TemplateQuality
		if qualityProfile == "" {
			qualityProfile = audiobookCfgp.TemplateQuality
		}
	}

	// Add to audiobooks table
	if err := database.ExecNErr(
		"INSERT INTO audiobooks (dbaudiobook_id, listname, rootpath, missing, quality_reached, quality_profile, blacklisted, dont_upgrade, dont_search, created_at, updated_at) VALUES (?, ?, '', 1, 0, ?, 0, 0, 0, ?, ?)",
		&dbAudiobookID,
		&listName,
		&qualityProfile,
		&nowTime,
		&nowTime,
	); err != nil {
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": t("Failed to add audiobook: ") + err.Error()},
		)

		return
	}

	notifyManualAdd(
		"audiobook",
		listName,
		uint(dbAudiobookID),
		len(audiobookExists) == 0,
	)

	c.JSON(http.StatusOK, gin.H{"success": t("Audiobook added successfully to ") + listName})
}

// AddBookManual handles manual book entry.
func AddBookManual(c *gin.Context) {
	title := c.PostForm("manualBook_title")
	yearStr := c.PostForm("manualBook_year")
	listName := c.PostForm("manualBook_list")
	author := c.PostForm("manualBook_author")
	isbn := c.PostForm("manualBook_isbn")
	publisher := c.PostForm("manualBook_publisher")

	if title == "" || listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Title and list name are required")})

		return
	}

	listName, ok := configuredListName(c, listName, "book")
	if !ok {
		return
	}

	if !configuredListQuality(c, listName, "book", c.PostForm("manualBook_quality_profile")) {
		return
	}

	year := 0
	if yearStr != "" {
		if parsedYear, err := strconv.Atoi(yearStr); err == nil {
			year = parsedYear
		}
	}

	// An existing dbbooks row with the same title (and the same author when
	// one is given) is linked into the list instead of creating a duplicate.
	var existing []int

	if author != "" {
		existing = database.GetrowsN[int](
			false,
			1,
			"SELECT id FROM dbbooks WHERE title = ? COLLATE NOCASE AND dbauthor_id IN (SELECT id FROM dbauthors WHERE name = ? COLLATE NOCASE) ORDER BY id LIMIT 1",
			&title,
			&author,
		)
	} else {
		existing = database.GetrowsN[int](
			false,
			1,
			"SELECT id FROM dbbooks WHERE title = ? COLLATE NOCASE ORDER BY id LIMIT 1",
			&title,
		)
	}

	nowTime := time.Now()

	var dbBookID int

	if len(existing) > 0 {
		dbBookID = existing[0]

		inList := database.GetrowsN[int](
			false,
			1,
			"SELECT count() FROM books WHERE dbbook_id = ? AND listname = ? COLLATE NOCASE",
			&dbBookID,
			&listName,
		)
		if len(inList) > 0 && inList[0] > 0 {
			c.JSON(
				http.StatusConflict,
				gin.H{"error": tf("Book already exists in list '%s'", listName)},
			)

			return
		}
	} else {
		// Link (or create) the author entry before the book insert so its id can
		// be stored directly, matching how the search-based add flows link
		// authors - previously this field was hardcoded to 0 and the submitted
		// author name was only logged, never actually persisted anywhere.
		dbauthorID := importfeed.AddOrGetAuthor(author)

		newID, err := database.ExecNid(
			"INSERT INTO dbbooks (title, original_title, isbn_13, isbn_10, asin, openlibrary_id, goodreads_id, description, publisher, publish_date, page_count, language, genres, cover_url, dbauthor_id, dbbook_series_id, series_position, average_rating, ratings_count, year, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			&title,
			&title,
			&isbn,
			"",
			"",
			"",
			"",
			"",
			&publisher,
			nil,
			0,
			"",
			"",
			"",
			&dbauthorID,
			0,
			"",
			0.0,
			0,
			&year,
			"",
			&nowTime,
			&nowTime,
		)
		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to insert manual book")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": t("Failed to add book to database")},
			)

			return
		}

		dbBookID = int(newID)
		importfeed.TranslateBook(c.Request.Context(), uint(newID))
	}

	// Resolve the wanted quality for this list, matching AddBookToDatabase -
	// previously this was hardcoded to '' for manual entries.
	bookCfgp, bookListID := findBookCfgpAndListID(listName)

	qualityProfile := c.PostForm("manualBook_quality_profile")
	if qualityProfile == "" && bookCfgp != nil && bookListID >= 0 {
		qualityProfile = bookCfgp.Lists[bookListID].TemplateQuality
		if qualityProfile == "" {
			qualityProfile = bookCfgp.TemplateQuality
		}
	}

	if err := database.ExecNErr(
		"INSERT INTO books (dbbook_id, listname, rootpath, missing, quality_reached, quality_profile, blacklisted, dont_upgrade, dont_search, created_at, updated_at) VALUES (?, ?, '', 1, 0, ?, 0, 0, 0, ?, ?)",
		&dbBookID,
		&listName,
		&qualityProfile,
		&nowTime,
		&nowTime,
	); err != nil {
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": t("Failed to add book: ") + err.Error()},
		)

		return
	}

	notifyManualAdd(
		"book",
		listName,
		uint(dbBookID),
		len(existing) == 0,
	)

	c.JSON(http.StatusOK, gin.H{"success": t("Book added manually to ") + listName})
}

// Lookups of AddAudiobookManual for an existing dbaudiobooks row. The title
// lookups take the given ASIN ("" = none) as their second argument.
const (
	manualAudiobookByASINQuery        = "SELECT id FROM dbaudiobooks WHERE asin = ? ORDER BY id LIMIT 1"
	manualAudiobookByTitleQuery       = "SELECT id FROM dbaudiobooks WHERE title = ? COLLATE NOCASE AND (? = '' OR asin = '') ORDER BY id LIMIT 1"
	manualAudiobookByTitleAuthorQuery = "SELECT id FROM dbaudiobooks WHERE title = ? COLLATE NOCASE AND (? = '' OR asin = '') AND id IN (SELECT dbaudiobook_id FROM dbaudiobook_authors WHERE dbauthor_id IN (SELECT id FROM dbauthors WHERE name = ? COLLATE NOCASE)) ORDER BY id LIMIT 1"
)

// AddAudiobookManual handles manual audiobook entry.
func AddAudiobookManual(c *gin.Context) {
	title := c.PostForm("manualAudiobook_title")
	listName := c.PostForm("manualAudiobook_list")
	author := c.PostForm("manualAudiobook_author")
	narrator := c.PostForm("manualAudiobook_narrator")
	asin := c.PostForm("manualAudiobook_asin")
	runtimeStr := c.PostForm("manualAudiobook_runtime")

	if title == "" || listName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Title and list name are required")})

		return
	}

	listName, ok := configuredListName(c, listName, "audiobook")
	if !ok {
		return
	}

	if !configuredListQuality(
		c,
		listName,
		"audiobook",
		c.PostForm("manualAudiobook_quality_profile"),
	) {
		return
	}

	runtime := 0
	if runtimeStr != "" {
		if parsedRuntime, err := strconv.Atoi(runtimeStr); err == nil {
			runtime = parsedRuntime
		}
	}

	// An existing dbaudiobooks row (same ASIN, else same title and author) is
	// linked into the list instead of creating a duplicate metadata row. A
	// title match is only taken when it can't be a different edition: no ASIN
	// was given, or the row has none.
	var existing []int

	if asin != "" {
		existing = database.GetrowsN[int](false, 1, manualAudiobookByASINQuery, &asin)
	}

	if len(existing) == 0 {
		if author != "" {
			existing = database.GetrowsN[int](false, 1,
				manualAudiobookByTitleAuthorQuery, &title, &asin, &author)
		} else {
			existing = database.GetrowsN[int](false, 1,
				manualAudiobookByTitleQuery, &title, &asin)
		}
	}

	nowTime := time.Now()

	var dbaudiobookID uint

	if len(existing) > 0 {
		dbaudiobookID = uint(existing[0])

		inList := database.GetrowsN[int](
			false,
			1,
			"SELECT count() FROM audiobooks WHERE dbaudiobook_id = ? AND listname = ? COLLATE NOCASE",
			&existing[0],
			&listName,
		)
		if len(inList) > 0 && inList[0] > 0 {
			c.JSON(
				http.StatusConflict,
				gin.H{"error": tf("Audiobook already exists in list '%s'", listName)},
			)

			return
		}
	} else {
		newID, err := database.ExecNid(
			"INSERT INTO dbaudiobooks (title, asin, audible_id, runtime_minutes, chapter_count, release_date, publisher, language, abridged, cover_url, sample_url, average_rating, ratings_count, year, slug, dbbook_id, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			&title,
			&asin,
			"",
			&runtime,
			0,
			nil,
			"",
			"",
			false,
			"",
			"",
			0.0,
			0,
			0,
			"",
			0,
			"",
			&nowTime,
			&nowTime,
		)
		if err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Failed to insert manual audiobook")
			c.JSON(
				http.StatusInternalServerError,
				gin.H{"error": t("Failed to add audiobook to database")},
			)

			return
		}

		dbaudiobookID = uint(newID) //nolint:gosec // safe: value within target type range

		linkManualAudiobookPeople(&dbaudiobookID, author, narrator)
	}

	// Resolve the wanted quality for this list, matching AddAudiobookToDatabase -
	// previously this was hardcoded to '' for manual entries.
	audiobookCfgp, audiobookListID := findAudiobookCfgpAndListID(listName)

	qualityProfile := c.PostForm("manualAudiobook_quality_profile")
	if qualityProfile == "" && audiobookCfgp != nil && audiobookListID >= 0 {
		qualityProfile = audiobookCfgp.Lists[audiobookListID].TemplateQuality
		if qualityProfile == "" {
			qualityProfile = audiobookCfgp.TemplateQuality
		}
	}

	if err := database.ExecNErr(
		"INSERT INTO audiobooks (dbaudiobook_id, listname, rootpath, missing, quality_reached, quality_profile, blacklisted, dont_upgrade, dont_search, created_at, updated_at) VALUES (?, ?, '', 1, 0, ?, 0, 0, 0, ?, ?)",
		&dbaudiobookID,
		&listName,
		&qualityProfile,
		&nowTime,
		&nowTime,
	); err != nil {
		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": t("Failed to add audiobook: ") + err.Error()},
		)

		return
	}

	notifyManualAdd("audiobook", listName, dbaudiobookID, len(existing) == 0)

	c.JSON(http.StatusOK, gin.H{"success": t("Audiobook added manually to ") + listName})
}

// linkManualAudiobookPeople links (or creates) the author/narrator of a new
// manual audiobook via the junction tables, matching the search-based import
// pipeline (importfeed.addAudiobookDetailToDatabase).
func linkManualAudiobookPeople(dbaudiobookID *uint, author, narrator string) {
	if author != "" {
		if authorID := importfeed.AddOrGetAuthor(author); authorID > 0 {
			if err := database.ExecNErr(
				`INSERT INTO dbaudiobook_authors (dbaudiobook_id, dbauthor_id, role, position) VALUES (?, ?, 'author', 0)`,
				dbaudiobookID,
				&authorID,
			); err != nil {
				logger.Logtype("error", 0).
					Err(err).
					Str("author", author).
					Msg("Failed to link author to manual audiobook entry")
			}
		}
	}

	if narrator == "" {
		return
	}

	narratorID := importfeed.AddOrGetNarrator(narrator)
	if narratorID == 0 {
		return
	}

	if err := database.ExecNErr(
		`INSERT INTO dbaudiobook_narrators (dbaudiobook_id, dbnarrator_id, position) VALUES (?, ?, 0)`,
		dbaudiobookID,
		&narratorID,
	); err != nil {
		logger.Logtype("error", 0).
			Err(err).
			Str("narrator", narrator).
			Msg("Failed to link narrator to manual audiobook entry")
	}
}

// bookSearchScript returns client logic for the 3 book modes.
func bookSearchScript() gomponents.Node {
	return html.Script(gomponents.Raw(`
function bkCsrf(){ var e=document.getElementById('bk_csrf'); return e?e.value:''; }
function bkPost(url, params){ return fetch(url,{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','X-CSRF-Token':bkCsrf()},body:params.toString()}); }
function bkVal(id){ var e=document.getElementById(id); return e?e.value:''; }
function bkSpin(el,l){ el.innerHTML='<div class="text-center p-4"><div class="spinner-border text-primary" role="status"></div><p class="mt-2 mb-0">'+l+'</p></div>'; }

function bookSearch(mode){
	var author=bkVal(mode+'_author');
	var title=bkVal(mode+'_title');
	if(!title && !author){ showToaster('warning',_t('Enter a title or author')); return; }
	var box=document.getElementById(mode+'_results');
	bkSpin(box,_t('Searching...'));
	var p=new URLSearchParams();
	p.append('provider', bkVal(mode+'_provider'));
	p.append('book_title', title);
	p.append('book_author', author);
	if(mode==='bk3'){ p.append('view','select'); }
	p.append('have_list', bkVal(mode+'_list') || '');
	bkPost('/api/admin/search/books', p).then(function(r){return r.text();})
		.then(function(h){ box.innerHTML=h; })
		.catch(function(){ box.innerHTML='<div class="alert alert-danger">' + _t('Search failed.') + '</div>'; });
}

function bookAddAuthor(){
	var author=bkVal('bk2_author'), list=bkVal('bk2_list');
	if(!author){ showToaster('warning',_t('Enter an author name')); return; }
	if(!list){ showToaster('warning',_t('Select a list')); return; }
	var esc=function(v){var d=document.createElement('div');d.textContent=v;return d.innerHTML;};
	confirmAction(_t('Add author'),_t('Import all books by "')+esc(author)+'" into "'+esc(list)+'"? This runs in the background.',function(){
		var p=new URLSearchParams();
		p.append('book_author',author); p.append('book_list',list);
		bkPost('/api/admin/add/book/author',p).then(function(r){return r.json();}).then(function(d){
			if(d.success){ showToaster('success',d.success); } else { showToaster('error',d.error||_t('Failed')); }
		}).catch(function(){ showToaster('error',_t('Failed to queue')); });
	});
}

function bookAddManual(){
	var title=bkVal('bk4_title'), list=bkVal('bk4_list');
	if(!title){ showToaster('warning',_t('Enter a title')); return; }
	if(!list){ showToaster('warning',_t('Select a list')); return; }
	var btn=document.querySelector('[onclick="bookAddManual()"]');
	var orig=btn?btn.innerHTML:'';
	if(btn){ btn.disabled=true; btn.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...'); }
	var p=new URLSearchParams();
	p.append('manualBook_title',title);
	p.append('manualBook_year',bkVal('bk4_year'));
	p.append('manualBook_author',bkVal('bk4_author'));
	p.append('manualBook_list',list);
	p.append('manualBook_isbn',bkVal('bk4_isbn'));
	p.append('manualBook_publisher',bkVal('bk4_publisher'));
	p.append('manualBook_quality_profile',bkVal('bk4_quality_profile'));
	bkPost('/api/admin/add/book/manual',p).then(function(r){return r.json();}).then(function(d){
		if(d.success){
			showToaster('success',d.success);
			document.getElementById('bk4_title').value='';
			document.getElementById('bk4_year').value='';
			document.getElementById('bk4_author').value='';
			document.getElementById('bk4_isbn').value='';
			document.getElementById('bk4_publisher').value='';
		} else { showToaster('error',d.error||_t('Failed to add book')); }
	}).catch(function(){ showToaster('error',_t('Failed to add book')); }).finally(function(){
		if(btn){ btn.disabled=false; btn.innerHTML=orig; }
	});
}

document.addEventListener('click', function(e){
	var add=e.target.closest && e.target.closest('.add-book-btn');
	if(add){
		var pane=add.closest('.tab-pane');
		var listEl=pane?pane.querySelector('[id$="_list"]'):null;
		var list=listEl?listEl.value:'';
		if(!list){ showToaster('warning',_t('Select a list first')); return; }
		var orig=add.innerHTML; add.disabled=true; add.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...');
		var p=new URLSearchParams();
		p.append('openlibrary_id', add.getAttribute('data-openlibrary-id')||'');
		p.append('isbn', add.getAttribute('data-isbn')||'');
		p.append('book_list', list);
		p.append('request_title', add.getAttribute('data-title')||'');
		p.append('request_year', add.getAttribute('data-year')||'');
		bkPost('/api/admin/add/book',p).then(function(r){return r.json();}).then(function(d){
			if(d.success){ showToaster('success',d.success); add.innerHTML='<i class="fas fa-check me-1"></i>' + _t('Added'); add.classList.remove('btn-success'); add.classList.add('btn-outline-success'); }
			else { showToaster('error',d.error||_t('Failed to add book')); add.innerHTML=orig; add.disabled=false; }
		}).catch(function(){ showToaster('error',_t('Failed to add book')); add.innerHTML=orig; add.disabled=false; });
		return;
	}
	var selAll=e.target.closest && e.target.closest('.select-all-books');
	if(selAll){
		var wrap=selAll.closest('.book-select-list'); var checks=wrap.querySelectorAll('.book-select-check');
		var any=Array.prototype.some.call(checks,function(c){return !c.checked;});
		checks.forEach(function(c){c.checked=any;});
		return;
	}
	var addSel=e.target.closest && e.target.closest('.add-selected-books');
	if(addSel){
		var pane2=addSel.closest('.tab-pane'); var listEl2=pane2?pane2.querySelector('[id$="_list"]'):null;
		var list2=listEl2?listEl2.value:'';
		if(!list2){ showToaster('warning',_t('Select a list first')); return; }
		var wrap2=addSel.closest('.book-select-list');
		var chosen=[]; wrap2.querySelectorAll('.book-select-check:checked').forEach(function(c){ chosen.push(c); });
		if(chosen.length===0){ showToaster('warning',_t('Select at least one book')); return; }
		confirmAction(_t('Add selected'),_t('Add ')+chosen.length+' selected book(s) to "'+list2+'"?',function(){
			addSel.disabled=true; addSel.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...');
			var jobs=chosen.map(function(c){
				var p=new URLSearchParams();
				p.append('openlibrary_id', c.getAttribute('data-openlibrary-id')||'');
				p.append('isbn', c.getAttribute('data-isbn')||'');
				p.append('book_list', list2);
				p.append('request_title', c.getAttribute('data-title')||'');
				p.append('request_year', c.getAttribute('data-year')||'');
				return bkPost('/api/admin/add/book',p).then(function(r){return r.json();}).then(function(d){return !!d.success;}).catch(function(){return false;});
			});
			Promise.all(jobs).then(function(res){
				var ok=res.filter(Boolean).length;
				showToaster(ok>0?'success':'error', _t('Added ')+ok+' of '+res.length+' book(s)');
				addSel.innerHTML='<i class="fas fa-check me-1"></i>' + _t('Done');
			});
		});
		return;
	}
});
`))
}

// audiobookSearchScript returns client logic for the 3 audiobook modes.
func audiobookSearchScript() gomponents.Node {
	return html.Script(gomponents.Raw(`
function abCsrf(){ var e=document.getElementById('ab_csrf'); return e?e.value:''; }
function abPost(url, params){ return fetch(url,{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','X-CSRF-Token':abCsrf()},body:params.toString()}); }
function abVal(id){ var e=document.getElementById(id); return e?e.value:''; }
function abSpin(el,l){ el.innerHTML='<div class="text-center p-4"><div class="spinner-border text-primary" role="status"></div><p class="mt-2 mb-0">'+l+'</p></div>'; }

function audiobookSearch(mode){
	var author=abVal(mode+'_author');
	var title=abVal(mode+'_title');
	if(!title && !author){ showToaster('warning',_t('Enter a title or author')); return; }
	var box=document.getElementById(mode+'_results');
	abSpin(box,_t('Searching...'));
	var p=new URLSearchParams();
	p.append('audiobook_region', abVal(mode+'_region'));
	p.append('audiobook_title', title);
	p.append('audiobook_author', author);
	if(mode==='ab2' || mode==='ab3'){ p.append('byauthor','1'); }
	if(mode==='ab3'){ p.append('view','select'); }
	p.append('have_list', abVal(mode+'_list') || '');
	abPost('/api/admin/search/audiobooks', p).then(function(r){return r.text();})
		.then(function(h){ box.innerHTML=h; })
		.catch(function(){ box.innerHTML='<div class="alert alert-danger">' + _t('Search failed.') + '</div>'; });
}

function audiobookAddAuthor(){
	var author=abVal('ab2_author'), list=abVal('ab2_list');
	if(!author){ showToaster('warning',_t('Enter an author name')); return; }
	if(!list){ showToaster('warning',_t('Select a list')); return; }
	var esc=function(v){var d=document.createElement('div');d.textContent=v;return d.innerHTML;};
	confirmAction(_t('Add author'),_t('Import all audiobooks by "')+esc(author)+'" into "'+esc(list)+'"? This runs in the background.',function(){
		var p=new URLSearchParams();
		p.append('audiobook_author',author); p.append('audiobook_list',list);
		abPost('/api/admin/add/audiobook/author',p).then(function(r){return r.json();}).then(function(d){
			if(d.success){ showToaster('success',d.success); } else { showToaster('error',d.error||_t('Failed')); }
		}).catch(function(){ showToaster('error',_t('Failed to queue')); });
	});
}

function audiobookAddManual(){
	var title=abVal('ab4_title'), list=abVal('ab4_list');
	if(!title){ showToaster('warning',_t('Enter a title')); return; }
	if(!list){ showToaster('warning',_t('Select a list')); return; }
	var btn=document.querySelector('[onclick="audiobookAddManual()"]');
	var orig=btn?btn.innerHTML:'';
	if(btn){ btn.disabled=true; btn.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...'); }
	var p=new URLSearchParams();
	p.append('manualAudiobook_title',title);
	p.append('manualAudiobook_author',abVal('ab4_author'));
	p.append('manualAudiobook_narrator',abVal('ab4_narrator'));
	p.append('manualAudiobook_list',list);
	p.append('manualAudiobook_asin',abVal('ab4_asin'));
	p.append('manualAudiobook_runtime',abVal('ab4_runtime'));
	p.append('manualAudiobook_quality_profile',abVal('ab4_quality_profile'));
	abPost('/api/admin/add/audiobook/manual',p).then(function(r){return r.json();}).then(function(d){
		if(d.success){
			showToaster('success',d.success);
			document.getElementById('ab4_title').value='';
			document.getElementById('ab4_author').value='';
			document.getElementById('ab4_narrator').value='';
			document.getElementById('ab4_asin').value='';
			document.getElementById('ab4_runtime').value='';
		} else { showToaster('error',d.error||_t('Failed to add audiobook')); }
	}).catch(function(){ showToaster('error',_t('Failed to add audiobook')); }).finally(function(){
		if(btn){ btn.disabled=false; btn.innerHTML=orig; }
	});
}

document.addEventListener('click', function(e){
	var add=e.target.closest && e.target.closest('.add-audiobook-btn');
	if(add){
		var pane=add.closest('.tab-pane');
		var listEl=pane?pane.querySelector('[id$="_list"]'):null;
		var list=listEl?listEl.value:'';
		if(!list){ showToaster('warning',_t('Select a list first')); return; }
		var orig=add.innerHTML; add.disabled=true; add.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...');
		var regionEl=pane?pane.querySelector('[id$="_region"]'):null;
		var p=new URLSearchParams();
		p.append('asin', add.getAttribute('data-asin')||'');
		p.append('audiobook_list', list);
		p.append('request_title', add.getAttribute('data-title')||'');
		p.append('request_year', add.getAttribute('data-year')||'');
		p.append('audiobook_region', regionEl?regionEl.value:'');
		abPost('/api/admin/add/audiobook',p).then(function(r){return r.json();}).then(function(d){
			if(d.success){ showToaster('success',d.success); add.innerHTML='<i class="fas fa-check me-1"></i>' + _t('Added'); add.classList.remove('btn-success'); add.classList.add('btn-outline-success'); }
			else { showToaster('error',d.error||_t('Failed to add audiobook')); add.innerHTML=orig; add.disabled=false; }
		}).catch(function(){ showToaster('error',_t('Failed to add audiobook')); add.innerHTML=orig; add.disabled=false; });
		return;
	}
	var selAll=e.target.closest && e.target.closest('.select-all-ab');
	if(selAll){
		var wrap=selAll.closest('.ab-select-list'); var checks=wrap.querySelectorAll('.ab-select-check');
		var any=Array.prototype.some.call(checks,function(c){return !c.checked;});
		checks.forEach(function(c){c.checked=any;});
		return;
	}
	var addSel=e.target.closest && e.target.closest('.add-selected-ab');
	if(addSel){
		var pane2=addSel.closest('.tab-pane'); var listEl2=pane2?pane2.querySelector('[id$="_list"]'):null;
		var list2=listEl2?listEl2.value:'';
		var regionEl2=pane2?pane2.querySelector('[id$="_region"]'):null;
		var region2=regionEl2?regionEl2.value:'';
		if(!list2){ showToaster('warning',_t('Select a list first')); return; }
		var wrap2=addSel.closest('.ab-select-list');
		var chosen=[]; wrap2.querySelectorAll('.ab-select-check:checked').forEach(function(c){ chosen.push(c); });
		if(chosen.length===0){ showToaster('warning',_t('Select at least one audiobook')); return; }
		confirmAction(_t('Add selected'),_t('Add ')+chosen.length+' selected audiobook(s) to "'+list2+'"?',function(){
			addSel.disabled=true; addSel.innerHTML='<i class="fas fa-spinner fa-spin me-1"></i>' + _t('Adding...');
			var jobs=chosen.map(function(c){
				var p=new URLSearchParams();
				p.append('asin', c.getAttribute('data-asin')||'');
				p.append('audiobook_list', list2);
				p.append('audiobook_region', region2);
				p.append('request_title', c.getAttribute('data-title')||'');
				p.append('request_year', c.getAttribute('data-year')||'');
				return abPost('/api/admin/add/audiobook',p).then(function(r){return r.json();}).then(function(d){return !!d.success;}).catch(function(){return false;});
			});
			Promise.all(jobs).then(function(res){
				var ok=res.filter(Boolean).length;
				showToaster(ok>0?'success':'error', _t('Added ')+ok+' of '+res.length+' audiobook(s)');
				addSel.innerHTML='<i class="fas fa-check me-1"></i>' + _t('Done');
			});
		});
		return;
	}
});
`))
}
