package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/goodreads"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openlibrary"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

func TestApproveBookFromMetadataSearch(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN"), Books: mediaGroup("Books")})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			fmt.Fprint(
				w,
				`{"docs":[{"key":"/works/OL123W","title":"The Selected Book","author_name":["Ada Reader"],"first_publish_year":2020}]}`,
			)
		case "/works/OL123W.json":
			fmt.Fprint(
				w,
				`{"key":"/works/OL123W","title":"The Selected Book","description":"Example synopsis"}`,
			)
		case "/book/show/456.xml":
			fmt.Fprint(
				w,
				`<GoodreadsResponse><book><id>456</id><title>Goodreads Book</title></book></GoodreadsResponse>`,
			)
		case "/isbn/3423014903.json":
			fmt.Fprint(
				w,
				`{"key":"/books/OL567M","title":"Haben oder sein","isbn_10":["3423014903"],"authors":[{"key":"/authors/OL456A"}]}`,
			)
		case "/authors/OL456A.json":
			fmt.Fprint(w, `{"key":"/authors/OL456A","name":"Erich Fromm"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	oldOL, oldGR := providers.GetOpenLibrary(), providers.GetGoodreads()
	providers.SetOpenLibrary(openlibrary.NewProviderWithConfig(base.ClientConfig{BaseURL: srv.URL}))
	providers.SetGoodreads(
		goodreads.NewProviderWithConfig(base.ClientConfig{BaseURL: srv.URL}, "test"),
	)
	t.Cleanup(func() {
		providers.SetOpenLibrary(oldOL)
		providers.SetGoodreads(oldGR)
	})
	router := gin.New()
	postRequestable(router, bookAddRoute, "book", AddBookToDatabase)
	t.Cleanup(func() { delete(requestHandlers, bookAddRoute) })

	post := func(h gin.HandlerFunc, admin bool, form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		if admin {
			asAdmin(c)
		} else {
			asUser(c, database.RoleRequestingUser, "book_Books")
		}
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)
		return w
	}

	got := post(
		SearchBookMetadata,
		false,
		url.Values{"view": {"select"}, "book_author": {"Ada Reader"}},
	)
	if !strings.Contains(got.Body.String(), `data-openlibrary-id="OL123W"`) ||
		!strings.Contains(got.Body.String(), `data-author="Ada Reader"`) {
		t.Fatalf("selected-book results did not render the work ID and author: %s", got.Body)
	}

	preview := post(SearchBookMetadata, true, url.Values{"book_author": {"Ada Reader"}})
	fragments := []string{
		"card-body",
		"The Selected Book (2020)",
		"Ada Reader",
		"openlibrary.org/works/OL123W",
	}
	for fragmentIndex := range fragments {
		fragment := fragments[fragmentIndex]
		if !strings.Contains(got.Body.String(), fragment) ||
			!strings.Contains(preview.Body.String(), fragment) {
			t.Fatalf("shared preview lacks %q: %s / %s", fragment, got.Body, preview.Body)
		}
	}
	if !strings.Contains(got.Body.String(), "book-select-check") ||
		strings.Contains(preview.Body.String(), "book-select-check") {
		t.Fatal("only the selected books preview should have selection checkboxes")
	}

	add := requestable("book", bookAddRoute, AddBookToDatabase)
	if got := post(
		add,
		false,
		url.Values{"book_list": {"Books List"}, "request_title": {"Broken"}},
	); got.Code != http.StatusBadRequest {
		t.Fatalf("a search result without an identifier was accepted: %s", got.Body)
	}

	tcs := []struct {
		title, external string
		form            url.Values
	}{
		{
			"The Selected Book",
			"openlibrary:OL123W",
			url.Values{
				"openlibrary_id": {"/works/OL123W"},
				"book_author":    {"Ada Reader"},
				"request_year":   {"2020"},
			},
		},
		{"Goodreads Book", "goodreads:456", url.Values{"goodreads_id": {"456"}}},
	}
	for tcIndex := range tcs {
		tc := tcs[tcIndex]
		tc.form.Set("book_list", "Books List")
		tc.form.Set("request_title", tc.title)
		if got := post(add, false, tc.form); got.Code != http.StatusOK {
			t.Fatalf("request for %s: %s", tc.title, got.Body)
		}
		pending := database.GetMediaRequests()
		if len(pending) != 1 || pending[0].ExternalID != tc.external || !pending[0].Pending() {
			t.Fatalf("pending %s: %+v", tc.title, pending)
		}
		if exists := database.Getdatarow[bool](
			false,
			"SELECT EXISTS(SELECT 1 FROM dbbooks WHERE title = ?)",
			&tc.title,
		); exists {
			t.Fatal("request created book metadata before approval")
		}
		got := post(
			HandleRequestApprove,
			true,
			url.Values{"id": {itoa(int(pending[0].ID))}, "quality": {"HD"}},
		)
		if !strings.Contains(got.Body.String(), tc.title+" approved") {
			t.Fatalf("approve %s: %s", tc.title, got.Body)
		}
		assertApprovedBook(t, pending[0].ID, tc.title)
	}

	if got := database.Getdatarow[string](
		false,
		`SELECT b.openlibrary_id || ':' || b.year || ':' || COALESCE(a.name,'')
		FROM dbbooks b LEFT JOIN dbauthors a ON a.id = b.dbauthor_id WHERE b.title = 'The Selected Book'`,
	); got != "OL123W:2020:Ada Reader" {
		t.Fatalf("stored OpenLibrary work metadata: %q", got)
	}
	if got := database.Getdatarow[string](
		false,
		"SELECT goodreads_id FROM dbbooks WHERE title = 'Goodreads Book'",
	); got != "456" {
		t.Fatalf("stored Goodreads ID: %q", got)
	}

	if got := database.Getdatarow[int](false, `SELECT count(*) FROM dbbook_authors x
		JOIN dbbooks d ON d.id = x.dbbook_id AND d.dbauthor_id = x.dbauthor_id WHERE d.title = 'The Selected Book'`); got != 1 {
		t.Fatalf("primary author has %d relationship rows", got)
	}
	views := []string{"", "select"}
	for viewIndex := range views {
		view := views[viewIndex]
		result := post(SearchBookMetadata, true, url.Values{
			"view": {view}, "book_title": {"The Selected Book"}, "have_list": {"Books List"},
		})
		if out := result.Body.String(); !strings.Contains(out, "Have book") ||
			strings.Contains(out, "add-book-btn") || strings.Contains(out, "book-select-check") {
			t.Fatalf("saved book can be selected again: %s", out)
		}
	}

	// A metadata-only book is marked in the admin results and can be added.
	if err := database.ExecNErr(
		"DELETE FROM books WHERE dbbook_id IN (SELECT id FROM dbbooks WHERE title = 'The Selected Book')",
	); err != nil {
		t.Fatal(err)
	}
	result := post(SearchBookMetadata, true, url.Values{"book_title": {"The Selected Book"}})
	if out := result.Body.String(); !strings.Contains(out, "Have book") ||
		!strings.Contains(out, "add-book-btn") {
		t.Fatalf("the metadata-only book should be marked and can still be added: %s", out)
	}
	manual := post(AddBookManual, true, url.Values{
		"manualBook_list": {
			"Books List",
		},
		"manualBook_title":  {"Manual book"},
		"manualBook_author": {"Ada Reader"},
	})
	if manual.Code != http.StatusOK {
		t.Fatalf("manual book: %d %s", manual.Code, manual.Body)
	}
	if got := database.Getdatarow[int](false, `SELECT count(*) FROM dbbooks d JOIN dbbook_authors x
		ON x.dbbook_id = d.id AND x.dbauthor_id = d.dbauthor_id AND x.position = 0
		JOIN dbauthors a ON a.id = d.dbauthor_id WHERE d.title = 'Manual book' AND a.name = 'Ada Reader'`); got != 1 {
		t.Fatalf("manual author count = %d, want 1", got)
	}

	legacy := database.MediaRequest{
		Username: "anna",
		Kind:     "book",
		Title:    "Haben oder sein",
		Listname: "Books List",
		AddRoute: bookAddRoute,
		AddForm:  "book_list=Books+List&request_title=Haben+oder+sein&book_quality_profile=Retired",
	}
	if err := database.AddMediaRequest(&legacy); err != nil {
		t.Fatal(err)
	}
	if out := renderComponentToString(
		renderRequests("csrf", ""),
	); !strings.Contains(
		out,
		`name="book_identifier"`,
	) ||
		!strings.Contains(out, `<option value="">List default</option>`) {
		t.Fatal("legacy book request lacks its identifier field or list-default quality")
	}
	form := url.Values{"id": {itoa(int(legacy.ID))}, "quality": {""}}
	if got := post(
		HandleRequestApprove,
		true,
		form,
	); !strings.Contains(
		got.Body.String(),
		"Not approved:",
	) {
		t.Fatalf("legacy request approved without an identifier: %s", got.Body)
	}
	form.Set("book_identifier", "ISBN 3-423-01490-3")
	if got := post(
		HandleRequestApprove,
		true,
		form,
	); !strings.Contains(
		got.Body.String(),
		"Haben oder sein approved",
	) {
		t.Fatalf("legacy approval: %s", got.Body)
	}
	assertApprovedBook(t, legacy.ID, "Haben oder sein")
	if got := database.Getdatarow[string](
		false,
		"SELECT d.isbn_10 || ':' || a.name FROM dbbooks d JOIN dbauthors a ON a.id = d.dbauthor_id WHERE d.title = 'Haben oder sein'",
	); got != "3423014903:Erich Fromm" {
		t.Fatalf("stored ISBN-10: %q", got)
	}
}

func assertApprovedBook(t *testing.T, requestID uint, title string) {
	t.Helper()
	r, err := database.GetMediaRequest(&requestID)
	if err != nil || r.EntryID == 0 || r.Status != "approved" {
		t.Fatalf("approved request: %+v, %v", r, err)
	}
	if got := database.Getdatarow[string](
		false,
		`SELECT b.title || ':' || e.listname || ':' || e.quality_profile
		FROM books e JOIN dbbooks b ON b.id = e.dbbook_id WHERE e.id = ?`,
		&r.EntryID,
	); got != title+":Books List:HD" {
		t.Fatalf("approved book entry: %q", got)
	}
}
