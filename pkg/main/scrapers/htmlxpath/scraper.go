package htmlxpath

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scrapers/headless"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scrapers/sitethrottle"
	"github.com/antchfx/htmlquery"
	"golang.org/x/net/html"
)

// Config holds the configuration for the HTML/XPath scraper.
type Config struct {
	SiteName        string
	StartURL        string
	BaseURL         string
	SerieName       string
	FirstPageDBOnly bool
	ChromeURL       string // headless_chrome_url: load pages through this headless Chrome; empty fetches directly

	// XPath selectors for extracting data
	SceneNodeXPath string // XPath to select each scene/video container
	TitleXPath     string // XPath relative to scene node for title
	URLXPath       string // XPath relative to scene node for URL
	DateXPath      string // XPath relative to scene node for date
	ActorsXPath    string // XPath relative to scene node for actors (can select multiple)
	PlotXPath      string // XPath relative to scene node for the plot
	ScenePlotXPath string // XPath for the plot on the scene's own page (URLXPath)
	TitleAttribute string // Optional: HTML attribute to extract title from (default: innerText)
	URLAttribute   string // Optional: HTML attribute to extract URL from (default: href)

	// Pagination settings
	PaginationType string // "sequential" (page 1, 2, 3) or "offset" (0, 12, 24)
	PageIncrement  int    // For offset pagination: how much to increment per page
	PageURLPattern string // URL pattern with {page} placeholder

	// Date parsing
	DateFormat string // Go time format string (e.g., "Jan 2, 2006" or "2006-01-02")

	// Optional settings
	WaitSeconds int // Seconds to wait between requests (default: 2)
}

// errDBWrite marks createEpisode failures caused by the database rather than
// by the scene's own data, so Scrape can stop when every write of a page
// failed (as the algolia and csrfapi scrapers do).
var errDBWrite = errors.New("database write failed")

// Scraper implements the HTML/XPath content scraper.
type Scraper struct {
	config    *Config
	dbserieID uint
	client    *http.Client

	scenePlotFetches int // scene pages loaded for plots this run
}

// maxScenePlotFetches caps the scene pages one run loads for plots, so a
// first run on a large site doesn't load every scene page.
const maxScenePlotFetches = 25

// NewScraper creates a new HTML/XPath scraper instance.
//
// Parameters:
//   - cfg: Scraper configuration
//
// Returns:
//   - *Scraper: Initialized scraper instance
//   - error: Configuration validation errors
func NewScraper(cfg *Config) (*Scraper, error) {
	// Validate required configuration
	if cfg.SiteName == "" {
		return nil, errors.New("site_name is required")
	}

	if cfg.StartURL == "" {
		return nil, errors.New("start_url is required")
	}

	if cfg.SerieName == "" {
		return nil, errors.New("serie_name is required")
	}

	if cfg.SceneNodeXPath == "" {
		return nil, errors.New("scene_node_xpath is required")
	}

	if cfg.TitleXPath == "" {
		return nil, errors.New("title_xpath is required")
	}

	if cfg.DateXPath == "" {
		return nil, errors.New("date_xpath is required")
	}

	// Set defaults
	if cfg.BaseURL == "" {
		cfg.BaseURL = cfg.StartURL
	}

	if cfg.PaginationType == "" {
		cfg.PaginationType = "sequential"
	}

	if cfg.PageIncrement == 0 && cfg.PaginationType == "offset" {
		cfg.PageIncrement = 12
	}

	if cfg.WaitSeconds == 0 {
		cfg.WaitSeconds = 2
	}

	if cfg.URLAttribute == "" {
		cfg.URLAttribute = "href"
	}

	client := &http.Client{
		Timeout: 30 * time.Second,
	}
	if cfg.ChromeURL != "" {
		client.Timeout = headless.Timeout
	}

	return &Scraper{
		config: cfg,
		client: client,
	}, nil
}

// getOrCreateSerie gets the series ID by name, creating it if it doesn't exist.
func (s *Scraper) getOrCreateSerie(_ context.Context) error {
	// First, try to find existing series by name
	existingID := database.Getdatarow[uint](
		false,
		"SELECT id FROM dbseries WHERE seriename = ? LIMIT 1",
		&s.config.SerieName,
	)

	if existingID > 0 {
		// Series exists
		s.dbserieID = existingID
		logger.Logtype(logger.StatusDebug, 0).
			Str("site", s.config.SiteName).
			Str("series", s.config.SerieName).
			Uint("id", existingID).
			Msg("Found existing series")

		return nil
	}

	// Series doesn't exist, create it
	lastID, err := database.ExecNid(`
		INSERT INTO dbseries (
			seriename, created_at, updated_at
		) VALUES (?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		&s.config.SerieName,
	)
	if err != nil {
		return fmt.Errorf("failed to create series '%s': %w", s.config.SerieName, err)
	}

	s.dbserieID = uint(lastID) // safe: value within target type range
	logger.Logtype(logger.StatusInfo, 0).
		Str("site", s.config.SiteName).
		Str("series", s.config.SerieName).
		Uint("id", s.dbserieID).
		Msg("Created new series")

	return nil
}

// fetchPage fetches and parses an HTML page.
//
// Parameters:
//   - ctx: Context for cancellation
//   - pageNum: Page number (0-indexed)
//
// Returns:
//   - *html.Node: Parsed HTML document
//   - error: Any errors during fetch or parse
func (s *Scraper) fetchPage(ctx context.Context, pageNum int) (*html.Node, error) {
	// Build URL based on pagination type
	var pageURL string

	if s.config.PageURLPattern != "" {
		// Use custom pattern
		var pageValue int

		if s.config.PaginationType == "offset" {
			pageValue = pageNum * s.config.PageIncrement
		} else {
			pageValue = pageNum + 1 // Convert 0-indexed to 1-indexed
		}

		pageURL = strings.ReplaceAll(
			s.config.PageURLPattern,
			"{page}",
			strconv.Itoa(pageValue),
		)
	} else {
		pageURL = s.config.StartURL
	}

	return s.fetchURL(ctx, pageURL)
}

// fetchURL loads and parses one page, after the site's wait time.
func (s *Scraper) fetchURL(ctx context.Context, pageURL string) (*html.Node, error) {
	req, err := PageRequest(ctx, s.config.ChromeURL, pageURL)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Enforce the configured delay per site (host), shared across all scraper
	// configs targeting the same site rather than only between this scrape's pages.
	sitethrottle.Wait(ctx, siteHost(pageURL), time.Duration(s.config.WaitSeconds)*time.Second)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch page: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	// Parse HTML
	doc, err := html.Parse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML: %w", err)
	}

	return doc, nil
}

// PageRequest returns the request for page url, through the headless Chrome
// at chromeURL when set.
func PageRequest(ctx context.Context, chromeURL, pageURL string) (*http.Request, error) {
	req, err := headless.PageRequest(ctx, chromeURL, pageURL)
	if err == nil && chromeURL == "" {
		base.SetUserAgent(req, "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	}

	return req, err
}

// siteHost returns the host of page url, the key pages of one site are
// throttled under even when they are loaded through headless Chrome.
func siteHost(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return pageURL
	}

	return u.Host
}

// extractText extracts text from a node using XPath.
//
// Parameters:
//   - node: Base HTML node
//   - xpath: XPath expression
//   - attribute: Optional attribute to extract instead of text
//
// Returns:
//   - string: Extracted text value
func (*Scraper) extractText(node *html.Node, xpath, attribute string) string {
	targetNode := htmlquery.FindOne(node, xpath)
	if targetNode == nil {
		return ""
	}

	if attribute != "" {
		for attrIndex := range targetNode.Attr {
			if targetNode.Attr[attrIndex].Key == attribute {
				return strings.TrimSpace(targetNode.Attr[attrIndex].Val)
			}
		}

		return ""
	}

	return strings.TrimSpace(htmlquery.InnerText(targetNode))
}

// extractActors extracts actor names from nodes using XPath.
//
// Parameters:
//   - node: Base HTML node
//   - xpath: XPath expression
//
// Returns:
//   - string: Comma-separated actor names
func (*Scraper) extractActors(node *html.Node, xpath string) string {
	if xpath == "" {
		return ""
	}

	actorNodes := htmlquery.Find(node, xpath)
	if len(actorNodes) == 0 {
		return ""
	}

	var actors []string

	for actorNodeIndex := range actorNodes {
		actorNode := actorNodes[actorNodeIndex]
		actor := strings.TrimSpace(htmlquery.InnerText(actorNode))

		if actor != "" {
			actors = append(actors, actor)
		}
	}

	return logger.JoinStringsSepSkipEmpty(actors, ", ")
}

// pageKey identifies a page by the URLs and titles of its scene nodes.
func (s *Scraper) pageKey(sceneNodes []*html.Node) string {
	var b strings.Builder

	for sceneNodeIndex := range sceneNodes {
		n := sceneNodes[sceneNodeIndex]
		if s.config.URLXPath != "" {
			b.WriteString(s.extractText(n, s.config.URLXPath, s.config.URLAttribute))
		}

		b.WriteByte('\x1f')
		b.WriteString(s.extractText(n, s.config.TitleXPath, s.config.TitleAttribute))
		b.WriteByte('\x1e')
	}

	return b.String()
}

// parseDate parses a date string using the configured format.
//
// Parameters:
//   - dateStr: Date string to parse
//
// Returns:
//   - time.Time: Parsed date
//   - error: Parsing errors
func (s *Scraper) parseDate(dateStr string) (time.Time, error) {
	if s.config.DateFormat == "" {
		// RFC3339 covers machine-readable values such as <time datetime="...">
		// selected with a "/@datetime" DateXPath.
		if t, err := time.Parse(time.RFC3339, dateStr); err == nil {
			return t, nil
		}

		return time.Parse("2006-01-02", dateStr)
	}

	return time.Parse(s.config.DateFormat, dateStr)
}

// createEpisode creates or updates an episode in the database.
//
// Parameters:
//   - ctx: Context for database operations
//   - title: Episode title
//   - url: Episode URL
//   - date: Episode air date
//   - actors: Comma-separated actor names
//
// Returns:
//   - error: Any errors during database operations
//
// resolveURL turns a possibly-relative reference into an absolute URL using base.
// Returns "" for an empty reference and the reference unchanged on parse errors.
func resolveURL(baseURL, ref string) string {
	if ref == "" {
		return ""
	}

	b, err := url.Parse(baseURL)
	if err != nil {
		return ref
	}

	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}

	return b.ResolveReference(r).String()
}

// episodeOverview is the stored overview: the plot, followed by the actors.
// Without a plot it is the actor list, as before plots were scraped.
func episodeOverview(plot, actors string) string {
	switch {
	case plot == "":
		return actors
	case actors == "":
		return plot
	default:
		return logger.JoinStrings(plot, "\n\nActors: ", actors)
	}
}

// scenePlot loads the plot from the scene's own page when ScenePlotXPath is
// set, the episode has no plot yet and the run's page budget allows it.
func (s *Scraper) scenePlot(ctx context.Context, episodeURL, storedOverview, actors string) string {
	if s.config.ScenePlotXPath == "" || episodeURL == "" ||
		s.scenePlotFetches >= maxScenePlotFetches ||
		(storedOverview != "" && storedOverview != actors) {
		return ""
	}

	s.scenePlotFetches++

	doc, err := s.fetchURL(ctx, episodeURL)
	if err != nil {
		logger.Logtype(logger.StatusWarning, 0).Err(err).
			Str("site", s.config.SiteName).
			Str("url", episodeURL).Msg("Failed to load scene page for the plot")

		return ""
	}

	return s.extractText(doc, s.config.ScenePlotXPath, "")
}

func (s *Scraper) createEpisode(
	ctx context.Context,
	title, episodeURL string,
	date time.Time,
	actors, plot string,
) error {
	// Create episode identifier from date (YYMMDD format)
	identifier := date.Format("06-01-02")

	existingID := database.Getdatarow[uint](
		false,
		"SELECT id FROM dbserie_episodes WHERE dbserie_id = ? AND identifier = ? AND title = ? LIMIT 1",
		&s.dbserieID,
		&identifier,
		title,
	)

	var stored string

	if existingID > 0 {
		stored = database.Getdatarow[string](
			false,
			"SELECT COALESCE(overview, '') FROM dbserie_episodes WHERE id = ?",
			&existingID,
		)
	}

	if plot == "" {
		plot = s.scenePlot(ctx, episodeURL, stored, actors)
	}

	episode := database.DbserieEpisode{
		Identifier: identifier,
		Title:      title,
		FirstAired: sql.NullTime{
			Time:  date,
			Valid: true,
		},
		DbserieID:  s.dbserieID,
		Overview:   episodeOverview(plot, actors),
		ScraperURL: episodeURL,
	}

	if existingID > 0 {
		// Episode exists, update it. Backfill scraper fields only when empty,
		// and keep a stored overview over an empty one. Without a new plot a
		// stored plot stays too: the actor list alone doesn't replace it.
		overview := episode.Overview
		if plot == "" && stored != "" && stored != actors {
			overview = ""
		}

		err := database.ExecNErr(`
			UPDATE dbserie_episodes
			SET first_aired = ?, overview = CASE WHEN ? <> '' THEN ? ELSE overview END,
				scraper_id = CASE WHEN scraper_id = '' OR scraper_id IS NULL THEN ? ELSE scraper_id END,
				scraper_url = CASE WHEN scraper_url = '' OR scraper_url IS NULL THEN ? ELSE scraper_url END,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = ?`,
			&episode.FirstAired,
			&overview, &overview,
			&episode.ScraperID,
			&episode.ScraperURL,
			&existingID,
		)
		if err != nil {
			return fmt.Errorf("failed to update episode: %w: %w", errDBWrite, err)
		}

		logger.Logtype(logger.StatusDebug, 0).
			Str("site", s.config.SiteName).
			Str("title", title).
			Str("identifier", identifier).
			Msg("Updated existing episode")

		return nil
	}

	// Create new episode
	err := database.ExecNErr(`
		INSERT INTO dbserie_episodes (
			dbserie_id, identifier, title, first_aired, overview, scraper_id, scraper_url, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		&episode.DbserieID,
		&episode.Identifier,
		&episode.Title,
		&episode.FirstAired,
		&episode.Overview,
		&episode.ScraperID,
		&episode.ScraperURL,
	)
	if err != nil {
		return fmt.Errorf("failed to create episode: %w: %w", errDBWrite, err)
	}

	logger.Logtype(logger.StatusInfo, 0).
		Str("site", s.config.SiteName).
		Str("title", title).
		Str("identifier", identifier).
		Str("date", date.Format("2006-01-02")).
		Msg("Created new episode")

	return nil
}

// Scrape executes the scraping process.
//
// Parameters:
//   - ctx: Context for cancellation and timeout
//
// Returns:
//   - int: Number of episodes processed
//   - error: Any errors during scraping
func (s *Scraper) Scrape(ctx context.Context, firstpageonly bool) (int, error) {
	// Get or create the series first
	if err := s.getOrCreateSerie(ctx); err != nil {
		return 0, fmt.Errorf("failed to get or create series: %w", err)
	}

	totalProcessed := 0
	maxPages := 1000

	// firstpageonly (per-call override) and config.FirstPageDBOnly (persisted
	// series setting) both mean "incremental: only the first page", matching
	// algolia/project1service's semantics and the documented first_page_db_only
	// behavior (see scrapers/README.md).
	if firstpageonly || s.config.FirstPageDBOnly {
		maxPages = 1
	}

	// Without a page pattern every "page" is StartURL again.
	if s.config.PageURLPattern == "" {
		maxPages = 1
	}

	var prevPageKey string

	for page := range maxPages {
		// Per-page spacing is enforced per site in fetchPage (sitethrottle), so it
		// also coordinates with other configs hitting the same site.
		logger.Logtype(logger.StatusInfo, 0).
			Str("site", s.config.SiteName).
			Int("page", page).
			Msg("Fetching page")

		doc, err := s.fetchPage(ctx, page)
		if err != nil {
			return totalProcessed, fmt.Errorf("failed to fetch page %d: %w", page, err)
		}

		// Find all scene nodes
		sceneNodes := htmlquery.Find(doc, s.config.SceneNodeXPath)
		if len(sceneNodes) == 0 {
			logger.Logtype(logger.StatusInfo, 0).
				Str("site", s.config.SiteName).
				Int("page", page).
				Msg("No scenes found, stopping")

			break
		}

		// Sites often serve the last page (or page 1) again for out-of-range
		// page numbers instead of an empty list.
		pageKey := s.pageKey(sceneNodes)
		if page > 0 && pageKey == prevPageKey {
			logger.Logtype(logger.StatusInfo, 0).
				Str("site", s.config.SiteName).
				Int("page", page).
				Msg("Page repeats the previous page, stopping")

			break
		}

		prevPageKey = pageKey

		logger.Logtype(logger.StatusInfo, 0).
			Str("site", s.config.SiteName).
			Int("page", page).
			Int("scene_count", len(sceneNodes)).
			Msg("Processing scenes")

		saves, dbFailures := 0, 0

		for sceneNodeIndex := range sceneNodes {
			sceneNode := sceneNodes[sceneNodeIndex]
			// Extract data from scene node
			title := s.extractText(sceneNode, s.config.TitleXPath, s.config.TitleAttribute)
			// Resolve possibly-relative hrefs against the page base so the stored
			// scraper URL is usable for re-scraping later.
			pageURL := resolveURL(
				s.config.StartURL,
				s.extractText(sceneNode, s.config.URLXPath, s.config.URLAttribute),
			)
			dateStr := s.extractText(sceneNode, s.config.DateXPath, "")
			actors := s.extractActors(sceneNode, s.config.ActorsXPath)

			var plot string

			if s.config.PlotXPath != "" {
				plot = s.extractText(sceneNode, s.config.PlotXPath, "")
			}

			// Validate required fields
			if title == "" || dateStr == "" {
				logger.Logtype(logger.StatusDebug, 0).
					Str("site", s.config.SiteName).
					Str("title", title).
					Str("date", dateStr).
					Msg("Skipping scene with missing data")

				continue
			}

			// Parse date
			date, err := s.parseDate(dateStr)
			if err != nil {
				logger.Logtype(logger.StatusWarning, 0).
					Err(err).
					Str("site", s.config.SiteName).
					Str("date_str", dateStr).
					Msg("Failed to parse date")

				continue
			}

			saves++

			if err := s.createEpisode(ctx, title, pageURL, date, actors, plot); err != nil {
				logger.Logtype(logger.StatusError, 0).
					Err(err).
					Str("site", s.config.SiteName).
					Str("title", title).
					Msg("Failed to create episode")

				if errors.Is(err, errDBWrite) {
					dbFailures++
				}

				continue
			}

			totalProcessed++
		}

		if saves > 0 && dbFailures == saves {
			return totalProcessed, fmt.Errorf(
				"all %d episodes on page %d failed to save: %w",
				saves,
				page,
				errDBWrite,
			)
		}

		// Break if first page only (defense in depth alongside maxPages above,
		// matching algolia/project1service).
		if s.config.FirstPageDBOnly {
			break
		}
	}

	logger.Logtype(logger.StatusInfo, 0).
		Str("site", s.config.SiteName).
		Int("total_processed", totalProcessed).
		Msg("Scraping completed")

	return totalProcessed, nil
}
