package importfeed

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audible"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audnex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/goodreads"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openlibrary"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/pelletier/go-toml/v2"
)

func TestAudiobookLanguageAllowed(t *testing.T) {
	tests := []struct {
		lang    string
		allowed []string
		want    bool
	}{
		{"english", []string{"en", "de"}, true},
		{"English", []string{"us"}, true},
		{"german", []string{"de"}, true},
		{"german", []string{"en"}, false},
		{"japanese", []string{"jp"}, true},
		{"en-US", []string{"en"}, true},
		{"de", []string{"de"}, true},
		{"french", nil, true},
		{"", []string{"en"}, true},
		{"klingon", []string{"en"}, false},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := audiobookLanguageAllowed(tt.lang, tt.allowed); got != tt.want {
			t.Errorf("audiobookLanguageAllowed(%q, %v) = %v, want %v",
				tt.lang, tt.allowed, got, tt.want)
		}
	}
}

// TestImportAudiobooksByAuthorThroughMock imports an author's audiobooks
// the way a list entry does: Audible finds them, Audnex adds the details
// and the chapters.
func TestImportAudiobooksByAuthorThroughMock(t *testing.T) {
	tcs := []struct{ name, author, authorID string }{
		{"Audible", "Parker Example", ""},
		// Audible doesn't know the name: the author's ASIN leads to Audnex.
		{"Audnex fallback", "Somebody Else", "MOCKA77001"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		t.Run(tc.name, func(t *testing.T) {
			mocktest.Run(t, func(_ string) {
				useTestDB(t)

				oldAudible, oldAudnex := providers.GetAudible("us"), providers.GetAudnex()
				t.Cleanup(func() {
					providers.SetAudible("us", oldAudible)
					providers.SetAudnex(oldAudnex)
				})
				providers.SetAudible("us", audible.NewProvider())
				providers.SetAudnex(
					audnex.NewProviderWithConfig(base.ClientConfig{Timeout: 5 * time.Second}),
				)

				const list = "Mock audiobooks"
				cfg := &config.MediaTypeConfig{
					IsType:        config.MediaTypeAudiobook,
					AudibleRegion: "us",
					Lists:         []config.MediaListsConfig{{Name: list}},
				}
				if err := jobImportDBAudiobook(t.Context(), &config.ManualConfig{
					ManualBookSettings: config.ManualBookSettings{
						AuthorName: tc.author,
						AuthorID:   tc.authorID,
					},
				}, cfg, 0, "author"); err != nil {
					t.Fatal(err)
				}

				book, err := database.Structscan[struct {
					ID       uint   `db:"id"`
					Title    string `db:"title"`
					Desc     string `db:"description"`
					Pub      string `db:"publisher"`
					Runtime  int    `db:"runtime_minutes"`
					Chapters int    `db:"chapter_count"`
					Series   string `db:"series_name"`
				}](`SELECT id, title, description, publisher, runtime_minutes, chapter_count, series_name
					FROM dbaudiobooks WHERE asin = 'MOCK770001'`, false)
				if err != nil {
					t.Fatal(err)
				}
				if book.Title != "The Mock Recording" || book.Desc == "" ||
					book.Pub != "Mock Audio" ||
					book.Runtime != 180 ||
					book.Chapters != 5 ||
					book.Series != "The Mock Tapes" {
					t.Fatalf("audiobook row = %+v", book)
				}
				if n := database.Getdatarow[int](
					false,
					"SELECT count() FROM dbaudiobook_chapters WHERE dbaudiobook_id = ? AND runtime_ms > 0",
					&book.ID,
				); n != 5 {
					t.Errorf("%d chapters with a runtime, want 5", n)
				}
				if n := database.Getdatarow[int](
					false,
					"SELECT count() FROM audiobooks WHERE dbaudiobook_id = ? AND listname = ?",
					&book.ID,
					list,
				); n != 1 {
					t.Errorf("audiobook in the list %d times", n)
				}
			})
		})
	}
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

type fakeGRAuthor struct {
	pages map[int][]apiexternal_v2.BookSearchResult
	calls int
}

func (f *fakeGRAuthor) GetBooksByAuthor(
	_ context.Context,
	_ string,
	page int,
) ([]apiexternal_v2.BookSearchResult, error) {
	f.calls++
	if b, ok := f.pages[page]; ok {
		return b, nil
	}

	if page > 10 {
		return nil, errors.New("unexpected page")
	}

	return nil, nil
}

func TestFetchGoodreadsAuthorBooksPaginates(t *testing.T) {
	f := &fakeGRAuthor{pages: map[int][]apiexternal_v2.BookSearchResult{
		1: {{ID: "1"}, {ID: "2"}},
		2: {{ID: "3"}},
	}}

	if got := fetchGoodreadsAuthorBooks(
		context.Background(),
		f,
		"a",
	); len(got) != 3 ||
		f.calls != 3 {
		t.Errorf("books=%d calls=%d, want 3/3", len(got), f.calls)
	}

	// A server that ignores the page parameter returns page 1 forever.
	same := []apiexternal_v2.BookSearchResult{{ID: "1"}}
	f = &fakeGRAuthor{pages: map[int][]apiexternal_v2.BookSearchResult{}}
	for iteration := 1; iteration <= 20; iteration++ {
		f.pages[iteration] = same
	}

	if got := fetchGoodreadsAuthorBooks(
		context.Background(),
		f,
		"a",
	); len(got) != 1 ||
		f.calls != 2 {
		t.Errorf("repeating pages: books=%d calls=%d, want 1/2", len(got), f.calls)
	}
}

// TestAddBookSeries: a new book stores its series as a dbbook_series row
// (dbbooks has no series name; the insert used to fail for every book with
// "no column named series_name"); books of one series share the row, a book
// without one has none.
func TestAddBookSeries(t *testing.T) {
	useTestDB(t)

	cfgp := &config.MediaTypeConfig{}

	items := []apiexternal_v2.BookSearchResult{
		{
			Title:          "The Pillars of the Earth",
			ISBN13:         "9780451166890",
			SeriesName:     "Kingsbridge",
			SeriesPosition: "1",
		},
		{
			Title:          "World Without End",
			ISBN13:         "9780451228550",
			SeriesName:     "kingsbridge",
			SeriesPosition: "2",
		},
		{Title: "Never", ISBN13: "9780593300015"},
	}
	for itemIndex := range items {
		b := items[itemIndex]
		// No list: the book is written, then the list entry is refused.
		if err := addBookToDatabase(
			context.Background(),
			&b,
			cfgp,
			-1,
			"Ken Follett",
		); !errors.Is(
			err,
			logger.ErrListnameEmpty,
		) {
			t.Fatalf("%s: %v", b.Title, err)
		}
	}

	type row struct {
		Title    string `db:"title"`
		SeriesID uint   `db:"series_id"`
		Position string `db:"series_position"`
	}

	rows := database.StructscanT[row](
		false,
		3,
		"select title, coalesce(dbbook_series_id, 0) as series_id, series_position from dbbooks order by id",
	)
	if len(rows) != 3 {
		t.Fatalf("books: %+v", rows)
	}

	if rows[0].SeriesID == 0 || rows[1].SeriesID != rows[0].SeriesID || rows[0].Position != "1" ||
		rows[1].Position != "2" {
		t.Errorf("series books: %+v", rows[:2])
	}

	if rows[2].SeriesID != 0 {
		t.Errorf("book without a series: %+v", rows[2])
	}

	if n := database.Getdatarow[int](false, "select count() from dbbook_series"); n != 1 {
		t.Errorf("%d series rows, want 1", n)
	}
}

// TestTranslateBook: a new book of the author feed gets its German title
// from the German editions of its work, shown as translation and searched
// as alternate title; a book already there gets it when the feed finds it
// again.
func TestTranslateBook(t *testing.T) {
	useTestDB(t)

	bookTestConfig(t)

	editions := map[string]string{
		"/works/OL1914022W/editions.json": `{"entries":[{"title":"The Pillars of the Earth","languages":[{"key":"/languages/eng"}]},` +
			`{"title":"Die Säulen der Erde","languages":[{"key":"/languages/ger"}]},{"title":"Die Säulen der Erde","languages":[{"key":"/languages/ger"}]}]}`,
		"/works/OL1914053W/editions.json": `{"entries":[{"title":"Eye of the Needle","languages":[{"key":"/languages/eng"}]},` +
			`{"title":"Die Nadel","languages":[{"key":"/languages/ger"}]}]}`,
	}

	mockOpenLibrary(t, editions)

	// Imported before titles were fetched.
	if err := database.ExecNErr(
		"insert into dbbooks (id, title, slug, openlibrary_id) values (7, 'Eye of the Needle', 'eye-of-the-needle', 'OL1914053W')",
	); err != nil {
		t.Fatal(err)
	}

	cfgp := config.GetSettingsMedia("book_Books")
	items := []apiexternal_v2.BookSearchResult{
		{
			ID:           "/works/OL1914022W",
			Title:        "The Pillars of the Earth",
			ProviderType: apiexternal_v2.ProviderOpenLibrary,
		},
		{
			ID:           "/works/OL1914053W",
			Title:        "Eye of the Needle",
			ProviderType: apiexternal_v2.ProviderOpenLibrary,
		},
	}
	for itemIndex := range items {
		b := items[itemIndex]
		if err := addBookToDatabase(
			context.Background(),
			&b,
			cfgp,
			-1,
			"Ken Follett",
		); !errors.Is(
			err,
			logger.ErrListnameEmpty,
		) {
			t.Fatalf("%s: %v", b.Title, err)
		}
	}

	type title struct {
		Book   string `db:"book"`
		Title  string `db:"title"`
		Region string `db:"region"`
	}

	tr := database.StructscanT[title](
		false,
		4,
		"select d.title as book, m.translation as title, m.language as region from metadata_translations m "+
			"inner join dbbooks d on d.id = m.media_id where m.media_type = 'dbbook' and m.field = 'title' order by d.title",
	)
	alt := database.StructscanT[title](
		false,
		4,
		"select d.title as book, t.title, coalesce(t.region, '') as region from dbbook_titles t "+
			"inner join dbbooks d on d.id = t.dbbook_id order by d.title",
	)

	want := []title{
		{"Eye of the Needle", "Die Nadel", "de"},
		{"The Pillars of the Earth", "Die Säulen der Erde", "de"},
	}
	if len(tr) != 2 || tr[0] != want[0] || tr[1] != want[1] {
		t.Errorf("translations: %+v", tr)
	}

	if len(alt) != 2 || alt[0] != want[0] || alt[1] != want[1] {
		t.Errorf("alternate titles: %+v", alt)
	}
}

// TestImportBooksBySeriesFromGoodreads imports a series list entry: its
// Goodreads id lists the books.
func TestImportBooksBySeriesFromGoodreads(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		useTestDB(t)
		bookTestConfig(t)

		old := providers.GetGoodreads()
		t.Cleanup(func() { providers.SetGoodreads(old) })
		providers.SetGoodreads(
			goodreads.NewProviderWithConfig(base.ClientConfig{Timeout: 5 * time.Second}, "mock"),
		)

		cfg := config.GetSettingsMedia("book_Books")
		if err := jobImportDBBook(t.Context(), &config.ManualConfig{
			ManualBookSettings: config.ManualBookSettings{BookSeriesID: "770001"},
		}, cfg, 0, "book_series"); err != nil {
			t.Fatal(err)
		}

		got, err := database.Structscan[struct {
			Title  string `db:"title"`
			Author string `db:"author"`
			Series string `db:"series"`
		}](`SELECT book.title, COALESCE(author.name, '') AS author, COALESCE(series.name, '') AS series
			FROM dbbooks book
			LEFT JOIN dbbook_authors relation ON relation.dbbook_id = book.id
			LEFT JOIN dbauthors author ON author.id = relation.dbauthor_id
			LEFT JOIN dbbook_series series ON series.id = book.dbbook_series_id
			WHERE book.goodreads_id = '770001'`, false)
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "The Mock Manuscript" || got.Author != "Ada Placeholder" ||
			got.Series != "Mock Chronicles" {
			t.Fatalf("book from the Goodreads series = %+v", got)
		}
	})
}

// bookTestConfig loads a config with a book group "Books" (metadata
// language de, list "Book Library").
func bookTestConfig(t *testing.T) {
	t.Helper()

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = oldFile })

	cfg := config.MainConfig{
		General: config.GeneralConfig{
			JobSettings: config.JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
		},
		Media: config.MediaConfig{Books: []config.MediaTypeConfig{
			{
				Name:              "Books",
				MetadataLanguage:  "de",
				TemplateQuality:   "Book",
				TemplateScheduler: "Default",
				Data:              []config.MediaDataConfig{{TemplatePath: "books"}},
				Lists: []config.MediaListsConfig{
					{
						Name:            "Book Library",
						TemplateList:    "BookLibrary",
						TemplateQuality: "Book",
						Enabled:         true,
					},
				},
			},
		}},
		Lists: []config.ListsConfig{
			{ListBaseSettings: config.ListBaseSettings{Name: "BookLibrary"}},
		},
		Paths:     []config.PathsConfig{{Name: "books"}},
		Quality:   []config.QualityConfig{{Name: "Book"}},
		Scheduler: []config.SchedulerConfig{{Name: "Default", IntervalImdb: "3d"}},
	}

	cnt, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(config.Configfile, cnt, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}
}

// mockOpenLibrary serves OpenLibrary requests from paths (path -> JSON)
// and registers it as the provider.
func mockOpenLibrary(t *testing.T, paths map[string]string) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e, ok := paths[r.URL.Path]; ok {
			_, _ = w.Write([]byte(e))
			return
		}

		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	old := providers.GetOpenLibrary()
	providers.SetOpenLibrary(
		openlibrary.NewProviderWithConfig(
			base.ClientConfig{BaseURL: srv.URL, RateLimitCalls: 100, RateLimitSeconds: 1},
		),
	)
	t.Cleanup(func() { providers.SetOpenLibrary(old) })
}

// TestAddFoundBook: an import with add_found adds the book a file names,
// found by the German title of an edition and the author, to the list; the
// file's title becomes an alternate title so the file matches the book.
func TestAddFoundBook(t *testing.T) {
	useTestDB(t)
	bookTestConfig(t)

	mockOpenLibrary(t, map[string]string{
		"/search.json": `{"docs":[{"key":"/works/OL1914022W","title":"The Pillars of the Earth","author_name":["Ken Follett"],` +
			`"editions":{"docs":[{"title":"Die Säulen der Erde"}]}}]}`,
	})

	cfgp := config.GetSettingsMedia("book_Books")

	id := AddFoundBook(
		context.Background(),
		"Kingsbridge 01 - Die Säulen der Erde",
		"Ken Follett",
		cfgp,
		0,
	)
	if id == 0 {
		t.Fatal("not added")
	}

	if title := database.Getdatarow[string](
		false,
		"select title from dbbooks where id = ?",
		&id,
	); title != "The Pillars of the Earth" {
		t.Errorf("title %q", title)
	}

	if author := database.Getdatarow[string](false,
		"SELECT a.name FROM dbbooks d JOIN dbauthors a ON a.id = d.dbauthor_id WHERE d.id = ?", &id,
	); author != "Ken Follett" {
		t.Errorf("primary author = %q", author)
	}
	if err := database.ExecNErr(
		"UPDATE dbbooks SET dbauthor_id = NULL WHERE id = ?",
		&id,
	); err != nil {
		t.Fatal(err)
	}
	if err := LinkBookAuthors(id, []string{"Coauthor"}, "Fallback name"); err != nil {
		t.Fatal(err)
	}
	if author := database.Getdatarow[string](false,
		"SELECT a.name FROM dbbooks d JOIN dbauthors a ON a.id = d.dbauthor_id WHERE d.id = ?", &id,
	); author != "Ken Follett" {
		t.Errorf("existing primary author = %q", author)
	}

	if n := database.Getdatarow[int](
		false,
		"select count() from books where dbbook_id = ? and listname = 'Book Library'",
		&id,
	); n != 1 {
		t.Errorf("%d list entries", n)
	}

	if n := database.Getdatarow[int](
		false,
		"select count() from dbbook_titles where dbbook_id = ? and title = 'Die Säulen der Erde'",
		&id,
	); n != 1 {
		t.Errorf("%d alternate titles", n)
	}

	if id := AddFoundBook(context.Background(), "Unbekanntes Buch", "", cfgp, 0); id != 0 {
		t.Errorf("without author: %d", id)
	}
}

// TestSeriesSearchHits: a series search keeps books naming the series and
// books by their authors, not others that merely share a word.
func TestSeriesSearchHits(t *testing.T) {
	books := []apiexternal_v2.BookSearchResult{
		{Title: "Mistborn: The Final Empire", Authors: []string{"Brandon Sanderson"}},
		{Title: "The Well of Ascension", Authors: []string{"Brandon Sanderson"}},
		{Title: "Mistborn Cookbook", Authors: []string{"Fan Writer"}},
		{Title: "Unrelated", Authors: []string{"Someone"}},
	}

	got := seriesSearchHits(books, "Mistborn")
	if len(got) != 3 || got[2].Title != "Mistborn Cookbook" {
		t.Errorf("kept %+v", got)
	}

	if got := seriesSearchHits([]apiexternal_v2.BookSearchResult{{Title: "Other"}}, "Mistborn"); len(got) != 0 {
		t.Errorf("kept %+v without any book naming the series", got)
	}
}
