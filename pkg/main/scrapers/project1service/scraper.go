package project1service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/goccy/go-json"
)

// SceneRelease represents a scene/release from the Project1Service API.
type SceneRelease struct {
	ID                int          `json:"id"` // Changed from string to int - API returns numeric ID
	Title             string       `json:"title"`
	Brand             string       `json:"brand"`
	Type              string       `json:"type"`
	Description       string       `json:"description"`
	DateReleased      time.Time    `json:"dateReleased"`
	Actors            []Actor      `json:"actors"`
	Tags              []Tag        `json:"tags"`
	Collections       []Collection `json:"collections"`
	Groups            []Group      `json:"groups"`
	SexualOrientation string       `json:"sexualOrientation"`
}

// Actor represents an actor in a scene.
type Actor struct {
	Name string `json:"name"`
}

// Tag represents a tag/category.
type Tag struct {
	Name string `json:"name"`
}

// Collection represents a collection.
type Collection struct {
	Name string `json:"name"`
}

// Group represents a group.
type Group struct {
	Name string `json:"name"`
}

// APIResponse represents the API response structure.
type APIResponse struct {
	Result []SceneRelease `json:"result"`
}

// Config holds the configuration for the Project1Service scraper.
type Config struct {
	SiteName           string
	StartURL           string
	FilterCollectionID int
	// FilterBrandID filters by brand instead of collection. Aylo has reassigned
	// collectionId values over time (e.g. collectionId 21 used to be "We Live
	// Together" but now points at a defunct, unrelated collection that stopped
	// updating in 2017); brandId is the current, stable way to filter by site
	// when a site's own collectionId has gone stale like this. Takes priority
	// over FilterCollectionID when both are set.
	FilterBrandID   int
	FirstPageDBOnly bool
	SerieName       string
}

// errDBWrite marks createEpisode failures caused by the database rather than
// by the scene's own data, so Scrape can stop when every write of a page
// failed (as the algolia and csrfapi scrapers do).
var errDBWrite = errors.New("database write failed")

// Scraper handles scraping from Project1Service API.
type Scraper struct {
	config        *Config
	client        *http.Client
	instanceToken string
	dbserieID     uint
}

// NewScraper creates a new Project1Service scraper instance.
//
// Parameters:
//   - cfg: Configuration for the scraper
//
// Returns:
//   - *Scraper: Initialized scraper instance
//   - error: Any initialization errors
func NewScraper(cfg *Config) (*Scraper, error) {
	if cfg == nil {
		return nil, errors.New("config cannot be nil")
	}

	if cfg.StartURL == "" {
		return nil, errors.New("start URL is required")
	}

	if cfg.SerieName == "" {
		return nil, errors.New("series name is required")
	}

	// Running without a filter is documented ("0 to disable filtering") and
	// used by single-brand sites whose instance token already scopes the
	// catalog, so it stays allowed - but make it visible, because on a
	// network-wide token it imports every brand's scenes into this series.
	if cfg.FilterBrandID == 0 && cfg.FilterCollectionID == 0 {
		logger.Logtype(logger.StatusWarning, 0).
			Str("site", cfg.SiteName).
			Str("start_url", cfg.StartURL).
			Msg("project1service scraper has no filter_brand_id or filter_collection_id; all releases visible to the site's instance token will be imported")
	}

	return &Scraper{
		config: cfg,
		client: &http.Client{
			Timeout: 60 * time.Second,
		},
	}, nil
}

// getOrCreateSerie gets the series ID by name, creating it if it doesn't exist.
//
// Parameters:
//   - ctx: Context for database operations
//
// Returns:
//   - error: Any errors during series lookup or creation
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

// getInstanceToken fetches the instance_token cookie from the startURL.
//
// Returns:
//   - error: Any errors during token retrieval
func (s *Scraper) getInstanceToken(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.config.StartURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	base.SetUserAgent(req, "")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to fetch start URL: %w", err)
	}
	defer resp.Body.Close()

	// Extract instance_token from cookies
	cookies := resp.Cookies()
	for cookyIndex := range cookies {
		cookie := cookies[cookyIndex]
		if cookie.Name != "instance_token" {
			continue
		}

		s.instanceToken = cookie.Value
		logger.Logtype(logger.StatusDebug, 0).
			Str("site", s.config.SiteName).
			Msg("Retrieved instance token")

		return nil
	}

	return errors.New("instance_token cookie not found")
}

// buildURL constructs the API URL for fetching releases.
//
// Parameters:
//   - page: Page number (0-indexed)
//
// Returns:
//   - string: Constructed API URL
func (s *Scraper) buildURL(page int) string {
	offset := page * 100
	baseURL := "https://site-api.project1service.com/v2/releases"

	params := url.Values{}
	params.Add("limit", "100")
	params.Add("orderBy", "-dateReleased")
	params.Add("type", "scene")

	if page > 0 {
		params.Add("offset", strconv.Itoa(offset))
	}

	if s.config.FilterBrandID != 0 {
		params.Add("brandId", strconv.Itoa(s.config.FilterBrandID))
	} else if s.config.FilterCollectionID != 0 {
		params.Add("collectionId", strconv.Itoa(s.config.FilterCollectionID))
	}

	return logger.JoinStrings(baseURL, "?", params.Encode())
}

// fetchPage fetches a single page of releases from the API.
//
// Parameters:
//   - ctx: Context for cancellation
//   - page: Page number to fetch
//
// Returns:
//   - []SceneRelease: Array of scene releases
//   - error: Any errors during fetch
func (s *Scraper) fetchPage(ctx context.Context, page int) ([]SceneRelease, error) {
	data, err := s.get(ctx, s.buildURL(page))
	if err != nil {
		return nil, fmt.Errorf("page %d: %w", page, err)
	}

	var apiResp APIResponse

	if err := json.Unmarshal(data, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return apiResp.Result, nil
}

// get fetches one API URL with the instance token.
func (s *Scraper) get(ctx context.Context, apiURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	base.SetUserAgent(req, "")

	// Add instance token header
	if s.instanceToken != "" {
		req.Header.Set("Instance", s.instanceToken)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	data, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, fmt.Errorf("failed to read response: %w", readErr)
	}

	return data, nil
}

// plotBackfillBatch is how many episodes without a plot one run looks up.
// Runs only scrape the newest page, so episodes created before descriptions
// were saved are otherwise never revisited. One request per release, so the
// batch is small.
const plotBackfillBatch = 20

// releaseURL is the API URL of one release.
func releaseURL(id string) string {
	return logger.JoinStrings(
		"https://site-api.project1service.com/v2/releases/",
		url.PathEscape(id),
	)
}

// backfillPlots fills the overview of up to plotBackfillBatch episodes of
// this series that have none, fetching their releases by the stored
// scraper_id. Failures are logged; they never fail the run.
func (s *Scraper) backfillPlots(ctx context.Context) {
	ids := database.GetrowsN[string](false, plotBackfillBatch,
		logger.JoinStrings(
			`SELECT scraper_id FROM dbserie_episodes
		WHERE dbserie_id = ? AND COALESCE(overview, '') = '' AND COALESCE(scraper_id, '') <> ''
		ORDER BY id DESC LIMIT `,
			strconv.Itoa(plotBackfillBatch),
		), &s.dbserieID)

	filled := 0

	for idIndex, id := range ids {
		if _, err := strconv.Atoi(id); err != nil {
			continue
		}

		if idIndex > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}

		data, err := s.get(ctx, releaseURL(id))
		if err != nil {
			logger.Logtype(logger.StatusWarning, 0).
				Err(err).
				Str("site", s.config.SiteName).
				Str("release", id).
				Msg("Plot backfill failed")

			return
		}

		var single struct {
			Result SceneRelease `json:"result"`
		}

		if json.Unmarshal(data, &single) != nil || single.Result.Description == "" {
			continue
		}

		if database.ExecNErr(
			`UPDATE dbserie_episodes SET overview = ?, updated_at = CURRENT_TIMESTAMP
			WHERE dbserie_id = ? AND scraper_id = ? AND COALESCE(overview, '') = ''`,
			&single.Result.Description, &s.dbserieID, &id,
		) == nil {
			filled++
		}
	}

	if len(ids) > 0 {
		logger.Logtype(logger.StatusInfo, 0).
			Str("site", s.config.SiteName).
			Int("looked_up", len(ids)).
			Int("filled", filled).
			Msg("Plot backfill")
	}
}

// cleanTitle cleans the title for URL generation.
//
// Parameters:
//   - title: Original title string
//
// Returns:
//   - string: Cleaned title suitable for URLs
func cleanTitle(title string) string {
	// Replace characters according to PowerShell script logic
	cleaned := strings.ReplaceAll(title, " ", "-")

	cleaned = strings.ReplaceAll(cleaned, "?", "")
	cleaned = strings.ReplaceAll(cleaned, "!", "")
	cleaned = strings.ReplaceAll(cleaned, ":", "")
	cleaned = strings.ReplaceAll(cleaned, "#", "-")
	cleaned = strings.ReplaceAll(cleaned, "&", "and")
	cleaned = strings.ReplaceAll(cleaned, "/", "-")

	// Replace multiple consecutive dashes with single dash
	re := database.GetCachedRegexp(`-+`)

	cleaned = re.ReplaceAllLiteralString(cleaned, "-")

	return cleaned
}

// buildProject1ItemURL builds the public item page URL for a release, mirroring
// the original scraping script: the start URL's "/videos/" and "/scenes/" segments
// are singularised, and the title is slugified (via cleanTitle) and appended after the id.
func buildProject1ItemURL(startURL string, id int, title string) string {
	startURL = strings.ReplaceAll(startURL, "/videos/", "/video/")
	startURL = strings.ReplaceAll(startURL, "/scenes/", "/scene/")

	return logger.JoinStrings(
		strings.TrimRight(startURL, "/"),
		"/",
		strconv.Itoa(id),
		"/",
		cleanTitle(title),
	)
}

// createEpisode creates or updates an episode in the database.
//
// Parameters:
//   - ctx: Context for database operations
//   - release: Scene release data
//
// Returns:
//   - error: Any errors during episode creation
func (s *Scraper) createEpisode(_ context.Context, release *SceneRelease) error {
	if release.ID == 0 {
		return errors.New("release id is zero")
	}

	if release.DateReleased.IsZero() {
		return fmt.Errorf("invalid date for scene: %s", release.Title)
	}

	// Matches htmlxpath/csrfapi's guard: the existing-row lookup below keys
	// on (dbserie_id, identifier, title), so a blank title would make every
	// release on the same date collide into one DB row, each silently
	// overwriting the last one's overview/scraper_url.
	if release.Title == "" {
		return fmt.Errorf("title is empty for release id %d", release.ID)
	}

	// Create episode identifier from date (remove first 2 characters like PowerShell script)
	dateStr := release.DateReleased.Format("2006-01-02")
	identifier := dateStr[2:] // Remove "20" prefix

	// Scraper provenance for later re-scraping: the source release id and the item
	// page URL (built the same way as the original scraping script).
	scraperID := strconv.Itoa(release.ID)
	scraperURL := buildProject1ItemURL(s.config.StartURL, release.ID, release.Title)

	episode := database.DbserieEpisode{
		Identifier: identifier,
		Title:      release.Title,
		FirstAired: sql.NullTime{
			Time:  release.DateReleased,
			Valid: true,
		},
		DbserieID:  s.dbserieID,
		Overview:   release.Description,
		ScraperID:  scraperID,
		ScraperURL: scraperURL,
	}

	// Check if episode already exists
	existingID := database.Getdatarow[uint](
		false,
		"SELECT id FROM dbserie_episodes WHERE dbserie_id = ? AND identifier = ? AND title = ? LIMIT 1",
		&s.dbserieID,
		&identifier,
		&release.Title,
	)

	if existingID > 0 {
		// Episode exists, update it. Backfill scraper fields only when empty.
		err := database.ExecNErr(`
			UPDATE dbserie_episodes SET
				overview = CASE WHEN ? <> '' THEN ? ELSE overview END,
				scraper_id = CASE WHEN scraper_id = '' OR scraper_id IS NULL THEN ? ELSE scraper_id END,
				scraper_url = CASE WHEN scraper_url = '' OR scraper_url IS NULL THEN ? ELSE scraper_url END,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = ?`,
			&episode.Overview,
			&episode.Overview,
			&episode.ScraperID,
			&episode.ScraperURL,
			&existingID,
		)
		if err != nil {
			return fmt.Errorf("failed to update episode '%s': %w: %w", release.Title, errDBWrite, err)
		}

		logger.Logtype(logger.StatusDebug, 0).
			Str("title", release.Title).
			Str("identifier", identifier).
			Msg("Updated existing episode")
	} else {
		// Episode doesn't exist, insert new
		err := database.ExecNErr(`
			INSERT INTO dbserie_episodes (
				identifier, title, first_aired, dbserie_id, overview, scraper_id, scraper_url, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			&episode.Identifier,
			&episode.Title,
			&episode.FirstAired,
			&episode.DbserieID,
			&episode.Overview,
			&episode.ScraperID,
			&episode.ScraperURL,
		)
		if err != nil {
			return fmt.Errorf("failed to insert episode '%s': %w: %w", release.Title, errDBWrite, err)
		}

		logger.Logtype(logger.StatusInfo, 0).
			Str("title", release.Title).
			Str("identifier", identifier).
			Str("date", dateStr).
			Msg("Created new episode")
	}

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

	// Get instance token
	if err := s.getInstanceToken(ctx); err != nil {
		return 0, fmt.Errorf("failed to get instance token: %w", err)
	}

	totalProcessed := 0
	maxPages := 1000

	if firstpageonly {
		maxPages = 1
	}

	prevFirst := -1

	for page := range maxPages {
		logger.Logtype(logger.StatusInfo, 0).
			Str("site", s.config.SiteName).
			Int("page", page).
			Msg("Fetching page")

		releases, err := s.fetchPage(ctx, page)
		if err != nil {
			return totalProcessed, fmt.Errorf("failed to fetch page %d: %w", page, err)
		}

		if len(releases) == 0 {
			logger.Logtype(logger.StatusInfo, 0).
				Str("site", s.config.SiteName).
				Int("page", page).
				Msg("No more releases found")

			break
		}

		// An API that clamps the page parameter serves the same releases again.
		if page > 0 && releases[0].ID == prevFirst {
			logger.Logtype(logger.StatusInfo, 0).
				Str("site", s.config.SiteName).
				Int("page", page).
				Msg("Page repeats the previous page, stopping")

			break
		}

		prevFirst = releases[0].ID

		dbFailures := 0
		for releaseIndex := range releases {
			if err := s.createEpisode(ctx, &releases[releaseIndex]); err != nil {
				logger.Logtype(logger.StatusError, 0).
					Err(err).
					Str("title", releases[releaseIndex].Title).
					Msg("Failed to create episode")

				if errors.Is(err, errDBWrite) {
					dbFailures++
				}

				continue
			}

			totalProcessed++
		}

		if dbFailures == len(releases) {
			return totalProcessed, fmt.Errorf(
				"all %d episodes on page %d failed to save: %w",
				len(releases),
				page,
				errDBWrite,
			)
		}

		// Break if first page only
		if s.config.FirstPageDBOnly {
			break
		}

		// Sleep between pages to avoid rate limiting
		if page >= maxPages-1 {
			continue
		}

		select {
		case <-ctx.Done():
			return totalProcessed, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}

	s.backfillPlots(ctx)

	logger.Logtype(logger.StatusInfo, 0).
		Str("site", s.config.SiteName).
		Int("total", totalProcessed).
		Msg("Scraping completed")

	return totalProcessed, nil
}
