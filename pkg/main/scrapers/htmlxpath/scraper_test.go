package htmlxpath

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/livetest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/testclean"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/antchfx/htmlquery"
)

// TestMain removes the logs and cache folders the tests create here.
func TestMain(m *testing.M) { testclean.Main(m) }

// TestHTMLXPathIntegration tests the actual HTML/XPath scraper integration
// This test makes real HTTP requests to verify the scraper works correctly.
//
// Example config from series_x.toml:
// name = "momsteachsex"
// scraper_type = "htmlxpath"
// start_url = "https://momsteachsex.com/video/gallery/0"
// site_url = "https://momsteachsex.com"
// scene_node_xpath = "//figure"
// title_xpath = ".//figcaption/div[@class=\"caption-header\"]/span/a"
// url_xpath = ".//figcaption/div[@class=\"caption-header\"]/span/a"
// url_attribute = "href"
// date_xpath = ".//figcaption/span[@class=\"date\"]"
// actors_xpath = ".//figcaption/div[@class=\"models \"]/a"
// pagination_type = "offset"
// page_increment = 12
// page_url_pattern = "https://momsteachsex.com/video/gallery/{page}"
// date_format = "Jan 2, 2006"
// wait_seconds = 15
func TestHTMLXPathIntegration(t *testing.T) {
	livetest.Skip(t)

	// Initialize logger for tests
	logger.InitLogger(logger.Config{
		LogLevel:      "info",
		LogFileSize:   0, // Disable file logging for tests
		LogToFileOnly: false,
		LogColorize:   false,
		LogCompress:   false,
	})

	// Create test configuration matching the series_x.toml config for momsteachsex
	cfg := &Config{
		SiteName:        "momsteachsex",
		StartURL:        "https://momsteachsex.com/video/gallery/0",
		BaseURL:         "https://momsteachsex.com",
		SerieName:       "momsteachsex",
		FirstPageDBOnly: true,

		// XPath selectors
		SceneNodeXPath: "//figure",
		TitleXPath:     ".//figcaption/div[@class=\"caption-header\"]/span/a",
		URLXPath:       ".//figcaption/div[@class=\"caption-header\"]/span/a",
		URLAttribute:   "href",
		DateXPath:      ".//figcaption/span[@class=\"date\"]",
		ActorsXPath:    ".//figcaption/div[@class=\"models \"]/a",

		// Pagination
		PaginationType: "offset",
		PageIncrement:  12,
		PageURLPattern: "https://momsteachsex.com/video/gallery/{page}",

		// Date parsing
		DateFormat: "Jan 2, 2006",

		// Wait time
		WaitSeconds: 15,
	}

	// Create scraper instance
	scraper, err := NewScraper(cfg)
	if err != nil {
		t.Fatalf("Failed to create scraper: %v", err)
	}

	// Test 1: Validate configuration
	t.Run("ValidateConfiguration", func(t *testing.T) {
		if scraper.config.SceneNodeXPath == "" {
			t.Error("SceneNodeXPath is empty")
		}
		if scraper.config.TitleXPath == "" {
			t.Error("TitleXPath is empty")
		}
		if scraper.config.DateXPath == "" {
			t.Error("DateXPath is empty")
		}
		if scraper.config.PaginationType != "offset" {
			t.Errorf("Expected pagination type 'offset', got: %s", scraper.config.PaginationType)
		}
		if scraper.config.PageIncrement != 12 {
			t.Errorf("Expected page increment 12, got: %d", scraper.config.PageIncrement)
		}

		t.Logf("Configuration validated: site=%s, pagination=%s, increment=%d",
			scraper.config.SiteName,
			scraper.config.PaginationType,
			scraper.config.PageIncrement)
	})

	// Test 2: Build page URLs
	t.Run("BuildPageURLs", func(t *testing.T) {
		testCases := []struct {
			page           int
			expectedURL    string
			paginationType string
			pageIncrement  int
		}{
			{0, "https://momsteachsex.com/video/gallery/0", "offset", 12},
			{1, "https://momsteachsex.com/video/gallery/12", "offset", 12},
			{2, "https://momsteachsex.com/video/gallery/24", "offset", 12},
		}

		for testCaseIndex2 := range testCases {
			tc := testCases[testCaseIndex2]
			// Build URL manually to test logic
			pageValue := tc.page
			if tc.paginationType == "offset" {
				pageValue = tc.page * tc.pageIncrement
			}
			url := strings.ReplaceAll(cfg.PageURLPattern, "{page}", fmt.Sprintf("%d", pageValue))

			if url != tc.expectedURL {
				t.Errorf("Page %d: expected URL %q, got %q", tc.page, tc.expectedURL, url)
			} else {
				t.Logf("Page %d correctly maps to offset %d: %s", tc.page, pageValue, url)
			}
		}
	})

	// Test 3: Fetch first page
	t.Run("FetchFirstPage", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		doc, err := scraper.fetchPage(ctx, 0)
		if err != nil {
			t.Skipf("Skipping - website may be unavailable or blocking requests: %v", err)
			return
		}

		if doc == nil {
			t.Error("Fetched document is nil")
			return
		}

		t.Logf("Successfully fetched and parsed first page HTML document")
	})

	// Test 4: Parse date format
	t.Run("ParseDateFormat", func(t *testing.T) {
		testCases := []struct {
			dateStr    string
			expected   time.Time
			shouldFail bool
		}{
			{"Jan 2, 2006", time.Date(2006, 1, 2, 0, 0, 0, 0, time.UTC), false},
			{"Dec 25, 2023", time.Date(2023, 12, 25, 0, 0, 0, 0, time.UTC), false},
			{"Mar 15, 2024", time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC), false},
			{"Invalid Date", time.Time{}, true},
		}

		for testCaseIndex := range testCases {
			tc := testCases[testCaseIndex]
			parsed, err := scraper.parseDate(tc.dateStr)
			if tc.shouldFail {
				if err == nil {
					t.Errorf("Expected error for date %q, but got none", tc.dateStr)
				}
				continue
			}

			if err != nil {
				t.Errorf("Failed to parse date %q: %v", tc.dateStr, err)
				continue
			}

			if parsed.Year() != tc.expected.Year() ||
				parsed.Month() != tc.expected.Month() ||
				parsed.Day() != tc.expected.Day() {
				t.Errorf("Date mismatch for %q: expected %v, got %v",
					tc.dateStr, tc.expected, parsed)
			} else {
				t.Logf(
					"Successfully parsed date: %q -> %s",
					tc.dateStr,
					parsed.Format("2006-01-02"),
				)
			}
		}
	})

	// Test 5: Test XPath text extraction
	t.Run("XPathExtraction", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		_, err := scraper.fetchPage(ctx, 0)
		if err != nil {
			t.Skipf("Skipping XPath extraction test - website may be unavailable: %v", err)
			return
		}

		// Test extractText with different scenarios
		// This is a basic test - actual extraction would require valid nodes
		t.Log("XPath extraction methods are available and ready for use")
		t.Log("Successfully fetched page for XPath testing")
	})

	// Test 6: Test alternative config (girlsonlyporn)
	t.Run("AlternativeConfig", func(t *testing.T) {
		// Test with girlsonlyporn config from series_x.toml (line 293)
		altCfg := &Config{
			SiteName:        "girlsonlyporn",
			StartURL:        "https://nubilefilms.com/video/gallery/website/71/0",
			BaseURL:         "https://nubilefilms.com",
			SerieName:       "girlsonlyporn",
			FirstPageDBOnly: true,

			SceneNodeXPath: "//figure",
			TitleXPath:     ".//figcaption/div[@class=\"caption-header\"]/span/a",
			URLXPath:       ".//figcaption/div[@class=\"caption-header\"]/span/a",
			URLAttribute:   "href",
			DateXPath:      ".//figcaption/span[@class=\"date\"]",
			ActorsXPath:    ".//figcaption/div[@class=\"models \"]/a",

			PaginationType: "offset",
			PageIncrement:  12,
			PageURLPattern: "https://nubilefilms.com/video/gallery/website/71/{page}",
			DateFormat:     "Jan 2, 2006",
			WaitSeconds:    15,
		}

		altScraper, err := NewScraper(altCfg)
		if err != nil {
			t.Errorf("Failed to create alternative scraper: %v", err)
			return
		}

		t.Logf("Successfully created alternative scraper for: %s", altCfg.SiteName)

		// Verify configuration
		if altScraper.config.SiteName != "girlsonlyporn" {
			t.Errorf("Expected site name 'girlsonlyporn', got: %s", altScraper.config.SiteName)
		}
	})

	// Test 7: Test sequential pagination type (missax)
	t.Run("SequentialPagination", func(t *testing.T) {
		// Test with missax config from series_x.toml (line 187)
		seqCfg := &Config{
			SiteName:        "missax",
			StartURL:        "https://missax.com/tour/categories/movies_1_d.html",
			BaseURL:         "https://missax.com",
			SerieName:       "missax",
			FirstPageDBOnly: true,

			SceneNodeXPath: "//div[@class=\"photo-thumb video-thumb\"]",
			TitleXPath:     ".//div[@class=\"thumb-descr\"]/a",
			TitleAttribute: "title",
			URLXPath:       ".//div[@class=\"thumb-descr\"]/a",
			URLAttribute:   "href",
			DateXPath:      ".//div[@class=\"thumb-descr\"]/div/span",
			ActorsXPath:    ".//div[@class=\"thumb-descr\"]/p[@class=\"model-name\"]/a",

			PaginationType: "sequential",
			PageURLPattern: "https://missax.com/tour/categories/movies_{page}_d.html",
			DateFormat:     "2006-01-02",
			WaitSeconds:    2,
		}

		seqScraper, err := NewScraper(seqCfg)
		if err != nil {
			t.Errorf("Failed to create sequential scraper: %v", err)
			return
		}

		if seqScraper.config.PaginationType != "sequential" {
			t.Errorf(
				"Expected pagination type 'sequential', got: %s",
				seqScraper.config.PaginationType,
			)
		}

		t.Logf("Sequential pagination scraper created for: %s", seqCfg.SiteName)

		// Test date format for this config
		testDate := "2024-03-15"
		parsed, err := seqScraper.parseDate(testDate)
		if err != nil {
			t.Errorf("Failed to parse sequential config date: %v", err)
		} else {
			t.Logf(
				"Sequential config date parsing: %q -> %s",
				testDate,
				parsed.Format("2006-01-02"),
			)
		}
	})

	// Test 8: Configuration validation errors
	t.Run("ConfigurationValidation", func(t *testing.T) {
		invalidConfigs := []struct {
			name   string
			config *Config
			errMsg string
		}{
			{
				name:   "MissingSiteName",
				config: &Config{StartURL: "https://example.com", SerieName: "test"},
				errMsg: "site_name is required",
			},
			{
				name:   "MissingStartURL",
				config: &Config{SiteName: "test", SerieName: "test"},
				errMsg: "start_url is required",
			},
			{
				name:   "MissingSerieName",
				config: &Config{SiteName: "test", StartURL: "https://example.com"},
				errMsg: "serie_name is required",
			},
			{
				name: "MissingSceneNodeXPath",
				config: &Config{
					SiteName:  "test",
					StartURL:  "https://example.com",
					SerieName: "test",
				},
				errMsg: "scene_node_xpath is required",
			},
			{
				name: "MissingTitleXPath",
				config: &Config{
					SiteName:       "test",
					StartURL:       "https://example.com",
					SerieName:      "test",
					SceneNodeXPath: "//div",
				},
				errMsg: "title_xpath is required",
			},
			{
				name: "MissingDateXPath",
				config: &Config{
					SiteName:       "test",
					StartURL:       "https://example.com",
					SerieName:      "test",
					SceneNodeXPath: "//div",
					TitleXPath:     ".//span",
				},
				errMsg: "date_xpath is required",
			},
		}

		for invalidConfigIndex := range invalidConfigs {
			tc := invalidConfigs[invalidConfigIndex]
			t.Run(tc.name, func(t *testing.T) {
				_, err := NewScraper(tc.config)
				if err == nil {
					t.Errorf("Expected error for %s, but got none", tc.name)
					return
				}

				if !strings.Contains(err.Error(), tc.errMsg) {
					t.Errorf("Expected error containing %q, got: %v", tc.errMsg, err)
				} else {
					t.Logf("Correctly rejected invalid config: %s", tc.errMsg)
				}
			})
		}
	})
}

// TestHTMLXPathFirstEntry fetches the first page and prints the TitleXPath,
// URLXPath and DateXPath values extracted from the first scene node, so the
// configured selectors can be verified against the live page.
// Run with: go test ./scrapers/htmlxpath/ -run TestHTMLXPathFirstEntry -v
func TestHTMLXPathFirstEntry(t *testing.T) {
	livetest.Skip(t)

	logger.InitLogger(logger.Config{LogLevel: "info"})

	cfg := &Config{
		SiteName:        "momsteachsex",
		StartURL:        "https://momsteachsex.com/video/gallery/0",
		BaseURL:         "https://momsteachsex.com",
		SerieName:       "momsteachsex",
		FirstPageDBOnly: true,

		SceneNodeXPath: "//figure",
		TitleXPath:     ".//figcaption/div[@class=\"caption-header\"]/span/a",
		URLXPath:       ".//figcaption/div[@class=\"caption-header\"]/span/a",
		URLAttribute:   "href",
		DateXPath:      ".//figcaption/span[@class=\"date\"]",
		ActorsXPath:    ".//figcaption/div[@class=\"models \"]/a",

		PaginationType: "offset",
		PageIncrement:  12,
		PageURLPattern: "https://momsteachsex.com/video/gallery/{page}",
		DateFormat:     "Jan 2, 2006",
		WaitSeconds:    15,
	}

	scraper, err := NewScraper(cfg)
	if err != nil {
		t.Fatalf("Failed to create scraper: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	doc, err := scraper.fetchPage(ctx, 0)
	if err != nil {
		t.Skipf("Skipping - website may be unavailable or blocking requests: %v", err)
		return
	}

	sceneNodes := htmlquery.Find(doc, cfg.SceneNodeXPath)
	if len(sceneNodes) == 0 {
		t.Fatalf("No scene nodes found with SceneNodeXPath %q", cfg.SceneNodeXPath)
	}

	first := sceneNodes[0]
	title := scraper.extractText(first, cfg.TitleXPath, cfg.TitleAttribute)
	url := scraper.extractText(first, cfg.URLXPath, cfg.URLAttribute)
	date := scraper.extractText(first, cfg.DateXPath, "")

	t.Logf("First entry of first page (%d scenes found):", len(sceneNodes))
	t.Logf("  TitleXPath -> %q", title)
	t.Logf("  URLXPath   -> %q", url)
	t.Logf("  DateXPath  -> %q", date)
}

// TestHTMLXPathPaginationLogic tests pagination URL building logic
func TestHTMLXPathPaginationLogic(t *testing.T) {
	tests := []struct {
		name           string
		paginationType string
		pageIncrement  int
		pageURLPattern string
		pageNum        int
		expectedOffset int
	}{
		{
			name:           "OffsetPage0",
			paginationType: "offset",
			pageIncrement:  12,
			pageURLPattern: "https://example.com/videos/{page}",
			pageNum:        0,
			expectedOffset: 0,
		},
		{
			name:           "OffsetPage1",
			paginationType: "offset",
			pageIncrement:  12,
			pageURLPattern: "https://example.com/videos/{page}",
			pageNum:        1,
			expectedOffset: 12,
		},
		{
			name:           "OffsetPage5",
			paginationType: "offset",
			pageIncrement:  12,
			pageURLPattern: "https://example.com/videos/{page}",
			pageNum:        5,
			expectedOffset: 60,
		},
		{
			name:           "SequentialPage0",
			paginationType: "sequential",
			pageIncrement:  0,
			pageURLPattern: "https://example.com/page_{page}.html",
			pageNum:        0,
			expectedOffset: 1, // Sequential is 1-indexed
		},
		{
			name:           "SequentialPage2",
			paginationType: "sequential",
			pageIncrement:  0,
			pageURLPattern: "https://example.com/page_{page}.html",
			pageNum:        2,
			expectedOffset: 3, // Sequential is 1-indexed
		},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		t.Run(tt.name, func(t *testing.T) {
			var pageValue int
			if tt.paginationType == "offset" {
				pageValue = tt.pageNum * tt.pageIncrement
			} else {
				pageValue = tt.pageNum + 1 // Convert 0-indexed to 1-indexed
			}

			if pageValue != tt.expectedOffset {
				t.Errorf("Expected offset %d, got %d", tt.expectedOffset, pageValue)
			} else {
				t.Logf("Page %d correctly maps to offset %d for %s pagination",
					tt.pageNum, pageValue, tt.paginationType)
			}
		})
	}
}

func TestResolveURL(t *testing.T) {
	base := "https://example.com/shows/list/page.html"

	for ref, want := range map[string]string{
		"":                          "",
		"episode/1":                 "https://example.com/shows/list/episode/1",
		"/img/poster.jpg":           "https://example.com/img/poster.jpg",
		"https://cdn.example.org/x": "https://cdn.example.org/x",
		"//cdn.example.org/y":       "https://cdn.example.org/y",
		"?page=2":                   "https://example.com/shows/list/page.html?page=2",
	} {
		if got := resolveURL(base, ref); got != want {
			t.Errorf("resolveURL(%q) = %q, want %q", ref, got, want)
		}
	}

	// An unparsable base leaves the reference unchanged.
	if got := resolveURL("http://[::1", "x/y"); got != "x/y" {
		t.Errorf("bad base = %q", got)
	}
}

const fixturePage = `<html><body>
<div class="item"><a href="/v/1">One</a><time datetime="2024-03-15T10:30:00Z">Mar 15</time></div>
<div class="item"><a href="/v/2">Two</a><time datetime="2024-03-16T10:30:00Z">Mar 16</time></div>
</body></html>`

func newFixtureScraper(t *testing.T) *Scraper {
	t.Helper()

	s, err := NewScraper(&Config{
		SiteName:       "t",
		StartURL:       "https://example.com/",
		SerieName:      "t",
		SceneNodeXPath: `//div[@class="item"]`,
		TitleXPath:     ".//a",
		URLXPath:       ".//a",
		DateXPath:      ".//time/@datetime",
	})
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestDateXPathAttributeSelection(t *testing.T) {
	s := newFixtureScraper(t)

	doc, err := htmlquery.Parse(strings.NewReader(fixturePage))
	if err != nil {
		t.Fatal(err)
	}

	nodes := htmlquery.Find(doc, s.config.SceneNodeXPath)
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(nodes))
	}

	dateStr := s.extractText(nodes[0], s.config.DateXPath, "")
	if dateStr != "2024-03-15T10:30:00Z" {
		t.Fatalf("DateXPath with /@datetime = %q", dateStr)
	}

	date, err := s.parseDate(dateStr)
	if err != nil {
		t.Fatalf("parseDate(%q): %v", dateStr, err)
	}

	if date.Format("2006-01-02") != "2024-03-15" {
		t.Errorf("parsed %s", date)
	}
}

func TestPageKeyDetectsRepeatedPage(t *testing.T) {
	s := newFixtureScraper(t)

	parse := func(src string) string {
		doc, err := htmlquery.Parse(strings.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}

		return s.pageKey(htmlquery.Find(doc, s.config.SceneNodeXPath))
	}

	a := parse(fixturePage)
	if a != parse(fixturePage) {
		t.Error("identical pages should have identical keys")
	}

	if a == parse(strings.Replace(fixturePage, "/v/2", "/v/3", 1)) {
		t.Error("different pages should have different keys")
	}
}

func TestPageRequestThroughChrome(t *testing.T) {
	const page = "https://site.example/videos/2"

	req, err := PageRequest(t.Context(), "http://chrome.example:9222", page)
	if err != nil {
		t.Fatal(err)
	}

	if req.URL.Host != "chrome.example:9222" || req.Header.Get("User-Agent") != "" {
		t.Errorf("chrome request = %s UA=%q, want chrome.example:9222 without own user agent",
			req.URL, req.Header.Get("User-Agent"))
	}

	if h := siteHost(page); h != "site.example" {
		t.Errorf("siteHost = %q, want site.example (throttle per site, not per chrome)", h)
	}

	req, err = PageRequest(t.Context(), "", page)
	if err != nil {
		t.Fatal(err)
	}

	if req.URL.String() != page || req.Header.Get("User-Agent") == "" {
		t.Errorf(
			"direct request = %s UA=%q, want %s with a user agent",
			req.URL,
			req.Header.Get("User-Agent"),
			page,
		)
	}
}

func TestCreateEpisodePlot(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	if err := database.ExecNErr(
		"insert into dbseries (id, seriename) values (1, 'site')",
	); err != nil {
		t.Fatal(err)
	}

	loads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		loads++
		fmt.Fprint(w, `<html><body><div class="desc"> The scene page plot. </div></body></html>`)
	}))
	defer srv.Close()

	s, err := NewScraper(&Config{
		SiteName:       "site",
		SerieName:      "site",
		StartURL:       srv.URL,
		URLXPath:       ".",
		SceneNodeXPath: "//x",
		TitleXPath:     ".",
		DateXPath:      ".",
		ScenePlotXPath: `//div[@class="desc"]`,
	})
	if err != nil {
		t.Fatal(err)
	}

	s.dbserieID = 1
	date := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	overview := func(title string) string {
		return database.Getdatarow[string](
			false,
			"select overview from dbserie_episodes where title = ?",
			title,
		)
	}

	ctx := context.Background()

	// A plot from the list page needs no scene page.
	if err := s.createEpisode(ctx, "A", srv.URL+"/a", date, "Ann, Bea", "List plot"); err != nil {
		t.Fatal(err)
	}

	if got := overview("A"); got != "List plot\n\nActors: Ann, Bea" || loads != 0 {
		t.Errorf("A = %q, loads %d", got, loads)
	}

	// Without one the scene page is loaded, once: the plot is then stored.
	for range 2 {
		if err := s.createEpisode(ctx, "B", srv.URL+"/b", date, "Ann", ""); err != nil {
			t.Fatal(err)
		}
	}

	if got := overview("B"); got != "The scene page plot.\n\nActors: Ann" || loads != 1 {
		t.Errorf("B = %q, loads %d", got, loads)
	}

	// Without plot sources the actor list is the overview, as before.
	s.config.ScenePlotXPath = ""
	if err := s.createEpisode(ctx, "C", srv.URL+"/c", date, "Cleo", ""); err != nil {
		t.Fatal(err)
	}

	if got := overview("C"); got != "Cleo" {
		t.Errorf("C = %q", got)
	}

	// The page budget caps scene page loads per run.
	s.config.ScenePlotXPath = `//div[@class="desc"]`
	s.scenePlotFetches = maxScenePlotFetches
	if err := s.createEpisode(ctx, "D", srv.URL+"/d", date, "", ""); err != nil {
		t.Fatal(err)
	}

	if loads != 1 {
		t.Errorf("page budget ignored: %d loads", loads)
	}
}

// TestCreateEpisodeDBWrite: a failed write is errDBWrite, which stops the
// scrape when it hits every scene of a page.
func TestCreateEpisodeDBWrite(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	if err := database.ExecNErr("alter table dbserie_episodes rename to gone"); err != nil {
		t.Fatal(err)
	}

	s := &Scraper{config: &Config{SiteName: "site"}, dbserieID: 1}

	err = s.createEpisode(context.Background(), "A", "https://site/a", time.Now(), "", "plot")
	if !errors.Is(err, errDBWrite) {
		t.Errorf("error %v is no errDBWrite", err)
	}
}
