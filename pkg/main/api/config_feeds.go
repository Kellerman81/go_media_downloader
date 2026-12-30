package api

import (
	"errors"
	"fmt"
	stdhtml "html"
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// feedParsingTypes lists the selectable feed types. The select posts the
// label (convertSelectOptionsToMap keeps labels only), so feedTypeValue maps
// it back to the ListType value.
var feedParsingTypes = []SelectOption{
	{Value: "imdbcsv", Label: "IMDB CSV - Import from IMDB CSV list"},
	{Value: "imdbfile", Label: "IMDB File - Import from local IMDB file"},
	{
		Value: "traktpublicmovielist",
		Label: "Trakt Public Movie List - User's public movie list",
	},
	{Value: "traktmoviepopular", Label: "Trakt Popular Movies - Currently popular movies"},
	{Value: "tmdbmoviepopular", Label: "TMDB Popular Movies - Currently popular movies"},
	{
		Value: "traktmovieanticipated",
		Label: "Trakt Anticipated Movies - Most anticipated movies",
	},
	{Value: "tmdbmovieupcoming", Label: "TMDB Upcoming Movies"},
	{Value: "traktmovietrending", Label: "Trakt Trending Movies - Currently trending movies"},
	{Value: "tmdbmovietrending", Label: "TMDB Trending Movies - Currently trending movies"},
	{Value: "tmdbmoviediscover", Label: "TMDB Movie Discovery - Discover movies by criteria"},
	{Value: "tmdblist", Label: "TMDB List - Import from TMDB list"},
	{Value: "seriesconfig", Label: "Series Config File - Import from series configuration"},
	{
		Value: "traktpublicshowlist",
		Label: "Trakt Public Series List - User's public series list",
	},
	{Value: "traktseriepopular", Label: "Trakt Popular Series - Currently popular series"},
	{Value: "tmdbseriepopular", Label: "TMDB Popular Series - Currently popular series"},
	{
		Value: "traktserieanticipated",
		Label: "Trakt Anticipated Series - Most anticipated series",
	},
	{Value: "traktserietrending", Label: "Trakt Trending Series - Currently trending series"},
	{Value: "tmdbserietrending", Label: "TMDB Trending Series - Currently trending series"},
	{Value: "tmdbshowdiscover", Label: "TMDB Series Discovery - Discover series by criteria"},
	{Value: "tmdbshowlist", Label: "TMDB Series List - Import from TMDB series list"},
	{Value: "newznabrss", Label: "Newznab RSS - Import from RSS feed"},
	{Value: "plexwatchlist", Label: "Plex Watchlist - Import from a Plex Watchlist"},
	{
		Value: "jellyfinwatchlist",
		Label: "Jellyfin Watchlist - Import from a Jellyfin Watchlist",
	},
	{
		Value: "embywatchlist",
		Label: "Emby Favorites - Import (or export, list_sync) the favorites of an Emby user",
	},
	{Value: "radarrlist", Label: "Radarr - Import the movies of a Radarr library"},
	{Value: "sonarrlist", Label: "Sonarr - Import the series of a Sonarr library"},
	{Value: "kitsuanime", Label: "Kitsu - Anime a Kitsu user watches or plans"},
	{Value: "myanimelist", Label: "MyAnimeList - Anime a MyAnimeList user watches or plans"},
	{Value: "tvdbfavorites", Label: "TheTVDB Favorites - Favorite series of a TheTVDB subscriber"},
	{
		Value: "rssmapped",
		Label: "RSS Feed (mapped) - Any RSS or Atom feed, its fields mapped in the RSS settings",
	},
	{Value: "moviescraper", Label: "Movie Scraper - Scrape Movies from an API or Website"},
	{
		Value: "rottentomatoes",
		Label: "Rotten Tomatoes - Browse page or editorial guide (URL), matched by title and year",
	},
	{Value: "letterboxd", Label: "Letterboxd - Watchlist or list (URL), matched by title and year"},
	{
		Value: "audiobookconfig",
		Label: "Audiobook Config File - Import from audiobook configuration",
	},
	{Value: "bookconfig", Label: "Book Config File - Import from book configuration"},
	{Value: "musicconfig", Label: "Music Config File - Import from music/album configuration"},
	{Value: "musiccharts", Label: "Music Charts"},
	{Value: "lastfmtopartists", Label: "Last.fm Top Artists"},
	{Value: "bookbestsellers", Label: "Book Bestsellers"},
	{Value: "irc", Label: "IRC Announce Channel"},
}

// feedTypeValue resolves a posted feed type (label or value) to its ListType.
func feedTypeValue(posted string) string {
	fts := feedParsingTypes
	for ftIndex := range fts {
		ft := fts[ftIndex]
		v, _ := ft.Value.(string)

		if strings.EqualFold(ft.Label, posted) || strings.EqualFold(v, posted) {
			return v
		}
	}

	return posted
}

// ================================================================================
// FEED PARSING PAGE
// ================================================================================

func renderFeedParsingPage(csrfToken string) gomponents.Node {
	// Get available media configurations
	media := config.GetSettingsMediaAll()

	// All media group types with lists - movies, series, books, comics,
	// audiobooks and music.
	mediaGroups := [][]config.MediaTypeConfig{
		media.Movies, media.Series, media.Books, media.Comics, media.AudioBooks, media.Music,
	}

	var (
		mediaConfigs []SelectOption
		// Create a mapping of media configs to their lists
		mediaToLists []SelectOption
	)

	for groupIndex2 := range mediaGroups {
		for groupIndex := range mediaGroups[groupIndex2] {
			cfg := &mediaGroups[groupIndex2][groupIndex]

			mediaConfigs = append(
				mediaConfigs,
				SelectOption{Label: cfg.NamePrefix, Value: cfg.NamePrefix},
			)

			var lists []string

			for listIndex := range cfg.Lists {
				lists = append(lists, cfg.Lists[listIndex].Name)
			}

			if len(lists) > 0 {
				mediaToLists = append(
					mediaToLists,
					SelectOption{Label: cfg.NamePrefix, Value: lists},
				)
			}
		}
	}

	// Debug: log the mapping
	logger.Logtype("debug", 0).
		Any("mediaToLists", mediaToLists).
		Msg("Media to lists mapping created")

	return html.Div(
		html.Class("config-section-enhanced"),
		// Enhanced page header with gradient background
		renderPageHeaderActions(
			"Feed Parser & Results",
			"Parse and display feed results from various sources (IMDB lists, Trakt lists, CSV files, etc.). View the parsed movies and series that would be added to your configuration.",
		),
		html.Form(
			html.Class("config-form"),
			html.ID("feedParsingForm"),

			html.Div(
				html.Class("form-cards-grid"),

				// Feed Configuration Card
				html.Div(
					html.Class("card form-card"),
					html.Div(
						html.Class("card-header"),
						html.I(html.Class("fas fa-cog card-icon")),
						html.H5(html.Class("card-title"), gomponents.Text("Feed Configuration")),
						html.P(
							html.Class("card-subtitle"),
							gomponents.Text("Select source and media settings"),
						),
					),
					html.Div(
						html.Class("card-body"),
						renderFormGroup("feed", map[string]string{
							"MediaConfig": "Select the media configuration to use for feed parsing",
						}, map[string]string{
							"MediaConfig": "Media Configuration",
						}, "MediaConfig", "select", "", convertSelectOptionsToMap(mediaConfigs),
						),

						renderFormGroup("feed", map[string]string{
							"FeedType": "Type of feed to parse",
						}, map[string]string{
							"FeedType": "Feed Type",
						}, "FeedType", "select", "imdb", convertSelectOptionsToMap(feedParsingTypes),
						),
					),
				),

				// Parsing Options Card
				html.Div(
					html.Class("card form-card"),
					html.Div(
						html.Class("card-header"),
						html.I(html.Class("fas fa-sliders-h card-icon")),
						html.H5(html.Class("card-title"), gomponents.Text("Parsing Options")),
						html.P(
							html.Class("card-subtitle"),
							gomponents.Text("Configure parsing behavior"),
						),
					),
					html.Div(
						html.Class("card-body"),
						renderFormGroup("feed", map[string]string{
							"ListName": "Target list name for parsed items (select media configuration first)",
						}, map[string]string{
							"ListName": "List Name",
						}, "ListName", "select", "", map[string][]string{
							"options": {"-- Select Media Configuration First --"},
						}),

						renderFormGroup("feed", map[string]string{
							"DryRun": "Also list entries the import would skip (already known or rejected by the list filters). This page only previews - nothing is added to the database.",
						}, map[string]string{
							"DryRun": "Show All Entries",
						}, "DryRun", "checkbox", true, nil),

						renderFormGroup("feed", map[string]string{
							"Limit": "Maximum number of items to parse (0 = no limit)",
						}, map[string]string{
							"Limit": "Parse Limit",
						}, "Limit", "number", "100", nil),
					),
				),
			),

			// Enhanced action buttons
			html.Div(
				html.Class("form-actions-enhanced"),
				html.Button(
					html.Class("btn btn-primary"),
					html.Type("button"),
					hx.Target("#feedResults"),
					hx.Swap("innerHTML"),
					hx.Post("/admin/feedparse"),
					hx.Headers(createHTMXHeaders(csrfToken)),
					hx.Include("#feedParsingForm"),
					html.I(html.Class("fas fa-play action-icon me-1")),
					html.Span(html.Class("action-text"), gomponents.Text("Parse Feed")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-outline-secondary"),
					gomponents.Attr(
						"onclick",
						"document.getElementById('feedParsingForm').reset(); document.getElementById('feedResults').innerHTML = '';",
					),
					html.I(html.Class("fas fa-undo action-icon me-1")),
					html.Span(html.Class("action-text"), gomponents.Text("Reset Form")),
				),
			),
		),
		// Enhanced results container
		html.Div(
			html.Class("results-container-enhanced"),
			html.ID("feedResults"),
			// Loading state will be injected here
		),
		// Enhanced HTMX approach - add dynamic behavior to the MediaConfig select
		html.Script(gomponents.Raw(logger.JoinStrings(`
			document.addEventListener('DOMContentLoaded', function() {
				// Initialize Choices.js first
				if (window.initChoicesGlobal) {
					window.initChoicesGlobal();
				}
				
				// Wait for Choices.js to initialize before setting up HTMX
				setTimeout(function() {
					setupFeedListsHTMX();
				}, 1500);
			});
			
			function setupFeedListsHTMX() {
				const mediaSelect = document.querySelector('select[name="feed_MediaConfig"]');
				const listSelect = document.querySelector('select[name="feed_ListName"]');
				
				if (mediaSelect && listSelect) {
					
					// Function to update list options
					function updateListOptions(mediaConfig) {
						if (!mediaConfig || mediaConfig === '') {
							// Clear list options
							updateListChoices([]);
							return;
						}
						
						// Make AJAX request to get lists
						fetch('/admin/feed-lists', {
							method: 'POST',
							headers: {
								'Content-Type': 'application/x-www-form-urlencoded',
								'X-CSRF-Token': '`, csrfToken, `'
							},
							body: 'feed_MediaConfig=' + encodeURIComponent(mediaConfig)
						})
						.then(response => {
							return response.text();
						})
						.then(html => {
							// Parse the HTML to get options
							var tempDiv = document.createElement('div');
							tempDiv.innerHTML = html;
							var options = tempDiv.querySelectorAll('option');
							
							var choicesOptions = [];
							options.forEach(function(option) {
								choicesOptions.push({
									value: option.value,
									label: option.textContent,
									selected: option.selected
								});
							});
							
							updateListChoices(choicesOptions);
						})
						.catch(error => {
							console.error('Error loading feed lists:', error);
							updateListChoices([{
								value: '',
								label: 'Error loading lists',
								disabled: true
							}]);
						});
					}
					
					// Function to update Choices.js with new options
					function updateListChoices(options) {
						// Find the Choices.js instance for the list select
						var listChoicesInstance = null;
						if (window.Choices && listSelect.choicesInstance) {
							listChoicesInstance = listSelect.choicesInstance;
						}						
						if (listChoicesInstance) {
							listChoicesInstance.clearStore();
							listChoicesInstance.setChoices(options, 'value', 'label', true);
						} else {
							// Fallback: update the select element directly
							listSelect.innerHTML = '';
							options.forEach(function(option) {
								var optionElement = document.createElement('option');
								optionElement.value = option.value;
								optionElement.textContent = option.label;
								if (option.selected) optionElement.selected = true;
								if (option.disabled) optionElement.disabled = true;
								listSelect.appendChild(optionElement);
							});
						}
					}
					
					// Listen for changes to media select
					mediaSelect.addEventListener('change', function() {
						updateListOptions(this.value);
					});
					
					// Trigger initial load if there's a selected value
					if (mediaSelect.value && mediaSelect.value !== '') {
						setTimeout(function() {
							updateListOptions(mediaSelect.value);
						}, 100);
					}
				}
			}
		`))),
		// Enhanced help section with modern styling
		html.Div(
			html.Class("help-section-enhanced"),
			html.Div(
				html.Class("help-header"),
				html.I(html.Class("fas fa-info-circle help-icon")),
				html.H5(html.Class("help-title"), gomponents.Text("Feed Types & Sources")),
			),
			html.Div(
				html.Class("help-content"),
				html.Div(
					html.Class("help-grid"),
					html.Div(
						html.Class("help-card"),
						html.Div(html.Class("help-card-icon"), html.I(html.Class("fas fa-film"))),
						html.Div(html.Class("help-card-content"),
							html.Strong(gomponents.Text("IMDB Sources")),
							html.P(gomponents.Text("Import from IMDB CSV lists or local files")),
						),
					),
					html.Div(
						html.Class("help-card"),
						html.Div(html.Class("help-card-icon"), html.I(html.Class("fas fa-fire"))),
						html.Div(
							html.Class("help-card-content"),
							html.Strong(gomponents.Text("Trakt Sources")),
							html.P(
								gomponents.Text(
									"Popular, trending, anticipated, or user's public lists",
								),
							),
						),
					),
					html.Div(
						html.Class("help-card"),
						html.Div(
							html.Class("help-card-icon"),
							html.I(html.Class("fas fa-database")),
						),
						html.Div(html.Class("help-card-content"),
							html.Strong(gomponents.Text("TMDB Sources")),
							html.P(gomponents.Text("Import from TMDB lists or discovery queries")),
						),
					),
					html.Div(
						html.Class("help-card"),
						html.Div(html.Class("help-card-icon"), html.I(html.Class("fas fa-rss"))),
						html.Div(html.Class("help-card-content"),
							html.Strong(gomponents.Text("RSS Feeds")),
							html.P(gomponents.Text("Import from Newznab RSS feeds")),
						),
					),
				),
				html.Div(
					html.Class("help-tips"),
					html.Div(
						html.Class("tip-item"),
						html.I(html.Class("fas fa-lightbulb tip-icon")),
						html.Strong(gomponents.Text("Media Configuration: ")),
						gomponents.Text(
							"Select a media configuration first to see its available lists. Only lists from the selected configuration will be shown.",
						),
					),
					html.Div(
						html.Class("tip-item"),
						html.I(html.Class("fas fa-eye tip-icon")),
						html.Strong(gomponents.Text("Show All Entries: ")),
						gomponents.Text(
							"Feed parsing here is always a preview. When enabled, entries the import job would skip are listed too; when disabled, only the entries the import would pick up are shown.",
						),
					),
				),
			),
		),
	)
}

// HandleFeedLists returns list options for selected media config via HTMX.
func HandleFeedLists(c *gin.Context) {
	selectedConfig := c.PostForm("feed_MediaConfig")
	if selectedConfig == "" {
		c.String(
			http.StatusOK,
			`<option value="">-- Select a media configuration first --</option>`,
		)

		return
	}

	// Get media configurations
	media := config.GetSettingsMediaAll()

	mediaToLists := make(map[string][]string)

	groupList := [][]config.MediaTypeConfig{
		media.Movies, media.Series, media.Books, media.Comics, media.AudioBooks, media.Music,
	}
	for groupIndex2 := range groupList {
		for groupIndex := range groupList[groupIndex2] {
			cfg := &groupList[groupIndex2][groupIndex]

			var lists []string

			for listIndex2 := range cfg.Lists {
				lists = append(lists, cfg.Lists[listIndex2].Name)
			}

			if len(lists) > 0 {
				mediaToLists[cfg.NamePrefix] = lists
			}
		}
	}

	lists, exists := mediaToLists[selectedConfig]
	if !exists || len(lists) == 0 {
		c.String(
			http.StatusOK,
			`<option value="">-- No lists available for this configuration --</option>`,
		)

		return
	}

	// Build HTML options
	var result strings.Builder

	result.WriteString(`<option value="">-- Select a list --</option>`)

	for listIndex := range lists {
		list := lists[listIndex]
		escaped := stdhtml.EscapeString(list)
		fmt.Fprintf(&result, `<option value="%s">%s</option>`, escaped, escaped)
	}

	c.String(http.StatusOK, result.String())
}

// FeedParsingRequest represents the parsed form data for feed parsing.
type FeedParsingRequest struct {
	MediaConfig string
	FeedType    string
	ListName    string
	DryRun      bool
	Limit       int
}

// parseFeedParsingRequest extracts and validates feed parsing request data.
func parseFeedParsingRequest(c *gin.Context) (*FeedParsingRequest, error) {
	if err := c.Request.ParseForm(); err != nil {
		return nil, fmt.Errorf("failed to parse form data: %w", err)
	}

	req := &FeedParsingRequest{
		MediaConfig: c.PostForm("feed_MediaConfig"),
		FeedType:    c.PostForm("feed_FeedType"),
		ListName:    c.PostForm("feed_ListName"),
		DryRun:      c.PostForm("feed_DryRun") == "on",
		Limit:       parseIntOrDefault(c.PostForm("feed_Limit"), DefaultLimit),
	}

	if req.MediaConfig == "" || req.FeedType == "" {
		return nil, errors.New("please fill in all required fields")
	}

	return req, nil
}

// findMediaTypeConfig finds a media type configuration by name prefix.
func findMediaTypeConfig(namePrefix string) *config.MediaTypeConfig {
	var mediaTypeConfig *config.MediaTypeConfig

	config.RangeSettingsMedia(func(_ string, media *config.MediaTypeConfig) error {
		if strings.EqualFold(media.NamePrefix, namePrefix) {
			mediaTypeConfig = media
			return nil
		}

		return nil
	})

	return mediaTypeConfig
}

// HandleFeedParsing handles feed parsing requests.
func HandleFeedParsing(c *gin.Context) {
	req, err := parseFeedParsingRequest(c)
	if err != nil {
		c.String(http.StatusOK, renderAlert(err.Error(), "danger"))

		return
	}

	// Get the media configuration
	mediaTypeConfig := findMediaTypeConfig(req.MediaConfig)
	if mediaTypeConfig == nil {
		c.String(http.StatusOK, renderAlert("Media configuration not found", "danger"))

		return
	}

	// Get available lists for each media config
	var tempListConfig *config.MediaListsConfig

	for listIndex := range mediaTypeConfig.Lists {
		if strings.EqualFold(mediaTypeConfig.Lists[listIndex].Name, req.ListName) {
			tempListConfig = &mediaTypeConfig.Lists[listIndex]
			break
		}
	}

	if tempListConfig == nil || tempListConfig.CfgList == nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("List not found: ", req.ListName), "warning"),
		)

		return
	}

	// utils.Feeds dispatches on the list's configured type; a different
	// selected feed type would otherwise be silently ignored.
	if feedType := feedTypeValue(
		req.FeedType,
	); !strings.EqualFold(
		tempListConfig.CfgList.ListType,
		feedType,
	) {
		c.String(http.StatusOK, renderAlert(
			fmt.Sprintf("List %q is configured as feed type %q, not %q", req.ListName,
				tempListConfig.CfgList.ListType, feedType),
			"warning",
		))

		return
	}

	feedResults, err := utils.Feeds(
		c.Request.Context(),
		mediaTypeConfig,
		tempListConfig,
		req.DryRun,
	)
	if err != nil {
		utils.ReturnFeeds(feedResults)
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("Feed parsing failed: ", err.Error()), "danger"),
		)

		return
	}
	defer utils.ReturnFeeds(feedResults)

	// Prepare result with actual parsed data
	result := map[string]any{
		"media_config":     req.MediaConfig,
		"feed_type":        req.FeedType,
		"list_name":        req.ListName,
		"dry_run":          req.DryRun,
		"limit":            req.Limit,
		"movies_found":     len(feedResults.Movies),
		"series_found":     len(feedResults.Series),
		"books_found":      len(feedResults.Books),
		"audiobooks_found": len(feedResults.Audiobooks),
		"albums_found":     len(feedResults.Albums),
		"movies":           feedResults.Movies,
		"series":           feedResults.Series,
		"books":            feedResults.Books,
		"audiobooks":       feedResults.Audiobooks,
		"albums":           feedResults.Albums,
		"success":          true,
	}

	c.String(http.StatusOK, renderFeedParsingResults(result))
}

// renderFeedParsingResults renders the feed parsing results.
func renderFeedParsingResults(result map[string]any) string {
	feedType, _ := result["feed_type"].(string)
	mediaConfig, _ := result["media_config"].(string)
	listName, _ := result["list_name"].(string)
	dryRun, _ := result["dry_run"].(bool)
	limit, _ := result["limit"].(int)

	// Create components for movies and series
	var (
		components      []gomponents.Node
		alertcomponents []gomponents.Node
	)

	// Add basic information table
	components = append(components,
		html.Table(
			html.Class("table table-sm"),
			html.TBody(
				html.Tr(
					html.Td(gomponents.Text("Media Configuration:")),
					html.Td(gomponents.Text(mediaConfig)),
				),
				html.Tr(
					html.Td(gomponents.Text("Feed Type:")),
					html.Td(gomponents.Text(strings.ToTitle(feedType))),
				),
				html.Tr(
					html.Td(gomponents.Text("Target List:")),
					html.Td(gomponents.Text(listName)),
				),
				html.Tr(
					html.Td(gomponents.Text("Show All Entries:")),
					html.Td(gomponents.Text(strconv.FormatBool(dryRun))),
				),
				html.Tr(
					html.Td(gomponents.Text("Parse Limit:")),
					html.Td(gomponents.Text(func() string {
						if limit > 0 {
							return fmt.Sprintf("%d items", limit)
						}

						return "No limit"
					}())),
				),
			),
		),
	)

	var (
		count          int
		feedComponents []gomponents.Node
	)

	displayCap := 20
	if limit > 0 {
		displayCap = limit
	}

	// renderManual lists []config.ManualConfig entries (series/book/audiobook/music).
	// TVDB IDs are only meaningful for series, so they are shown only there.
	renderManual := func(label string, items []config.ManualConfig, withTVDB bool) {
		count = len(items)
		if count == 0 {
			return
		}

		feedComponents = append(
			feedComponents,
			html.H6(gomponents.Text(fmt.Sprintf("%s (%d)", label, count))),
		)

		maxDisplay := min(count, displayCap)

		listItems := make([]gomponents.Node, 0, maxDisplay+1)
		for maxDisplayIndex := range maxDisplay {
			text := items[maxDisplayIndex].Name
			if withTVDB {
				text = fmt.Sprintf(
					"%s (TVDB ID: %d)",
					items[maxDisplayIndex].Name,
					items[maxDisplayIndex].TvdbID,
				)
			}

			listItems = append(listItems, html.Li(gomponents.Text(text)))
		}

		if count > displayCap {
			listItems = append(listItems, html.Li(
				html.Em(gomponents.Text(fmt.Sprintf("... and %d more", count-displayCap))),
			))
		}

		feedComponents = append(feedComponents, html.Ul(listItems...))
	}

	switch {
	case strings.HasPrefix(mediaConfig, "movie_"):
		movies, _ := result["movies"].([]string)

		count = len(movies)
		if count <= 0 {
			break
		}

		feedComponents = append(
			feedComponents,
			html.H6(gomponents.Text(fmt.Sprintf("Movies (%d)", count))),
		)

		maxDisplay := min(count, displayCap)

		movieItems := make([]gomponents.Node, 0, maxDisplay+1)
		for maxDisplayIndex2 := range maxDisplay {
			movieItems = append(
				movieItems,
				html.Li(html.Code(gomponents.Text(movies[maxDisplayIndex2]))),
			)
		}

		if count > displayCap {
			movieItems = append(movieItems, html.Li(
				html.Em(
					gomponents.Text(fmt.Sprintf("... and %d more movies", count-displayCap)),
				),
			))
		}

		feedComponents = append(feedComponents, html.Ul(movieItems...))

	case strings.HasPrefix(mediaConfig, "book_"):
		books, _ := result["books"].([]config.ManualConfig)
		renderManual("Books", books, false)

	case strings.HasPrefix(mediaConfig, "audiobook_"):
		audiobooks, _ := result["audiobooks"].([]config.ManualConfig)
		renderManual("Audiobooks", audiobooks, false)

	case strings.HasPrefix(mediaConfig, "music_"):
		albums, _ := result["albums"].([]config.ManualConfig)
		renderManual("Albums", albums, false)

	default:
		series, _ := result["series"].([]config.ManualConfig)
		renderManual("Series", series, true)
	}

	AllNodes := append([]gomponents.Node{html.Class("mt-3")}, feedComponents...)

	components = append(components, html.Div(AllNodes...))

	if count == 0 {
		return renderComponentToString(
			html.Div(
				html.Class("card border-0 shadow-sm border-danger mb-4"),
				html.Div(
					html.Class("card-header border-0 bg-danger-subtle"),
					html.Div(
						html.Class("d-flex align-items-center"),
						html.Span(
							html.Class("badge bg-danger me-3"),
							html.I(html.Class("fas fa-exclamation-triangle me-1")),
							gomponents.Text("Error"),
						),
						html.H5(
							html.Class("card-title mb-0 text-danger fw-bold"),
							gomponents.Text("Feed Parsing Error"),
						),
					),
				),
				html.Div(
					html.Class("card-body"),
					html.P(
						html.Class("card-text text-muted mb-0"),
						gomponents.Text(
							"No results were returned from the feed parsing operation.",
						),
					),
				),
			),
		)
	}

	alertcomponents = append(alertcomponents,

		html.Div(
			html.Class("mt-3 card border-0 shadow-sm"),
			html.Div(
				html.Class("card-body"),
				html.H6(html.Class("card-title fw-bold mb-3"), gomponents.Text("Parsing Results")),
				html.Div(
					html.Class("d-flex align-items-center mb-2"),
					html.Span(
						html.Class("badge bg-info me-2"),
						html.I(html.Class("fas fa-rss me-1")),
						gomponents.Text("Feed Entries"),
					),
					html.Span(
						html.Class("fw-bold text-info"),
						gomponents.Text(strconv.Itoa(count)),
					),
					html.Span(html.Class("text-muted ms-2"), gomponents.Text("entries found")),
				),
				html.P(
					html.Class("card-text text-muted small mb-0"),
					gomponents.Text(
						"Successfully parsed feed source and extracted available entries",
					),
				),
			),
		),
	)

	if count == 0 {
		alertcomponents = append(alertcomponents,
			html.Div(
				html.Class("mt-3 card border-0 shadow-sm border-warning mb-4"),
				html.Div(
					html.Class("card-header border-0 bg-warning-subtle"),
					html.Div(
						html.Class("d-flex align-items-center"),
						html.Span(
							html.Class("badge bg-warning me-3"),
							html.I(html.Class("fas fa-exclamation-circle me-1")),
							gomponents.Text("Warning"),
						),
						html.H5(
							html.Class("card-title mb-0 text-warning fw-bold"),
							gomponents.Text("No Results"),
						),
					),
				),
				html.Div(
					html.Class("card-body"),
					html.P(
						html.Class("card-text text-muted mb-3"),
						gomponents.Text(
							"No movies or series were found from the specified feed source. This could be due to:",
						),
					),
					html.Ul(
						html.Class("mb-0 list-unstyled"),
						html.Li(
							html.Class("mb-2"),
							gomponents.Text("• Empty or invalid feed source"),
						),
						html.Li(
							html.Class("mb-2"),
							gomponents.Text("• Network connectivity issues"),
						),
						html.Li(
							html.Class("mb-2"),
							gomponents.Text("• Invalid credentials for private lists"),
						),
						html.Li(
							html.Class("mb-2"),
							gomponents.Text("• Feed source temporarily unavailable"),
						),
					),
				),
			),
		)
	}

	resultnodes := html.Div(append([]gomponents.Node{
		html.Class("card border-0 shadow-sm border-success"),
		html.Div(
			html.Class("card-body"),
			html.H5(
				html.Class("card-title fw-bold mb-3"),
				gomponents.Text("Feed Parsing Complete"),
			),
			html.Div(
				html.Class("d-flex align-items-center mb-3"),
				html.Span(
					html.Class("badge bg-success me-2"),
					html.I(html.Class("fas fa-check me-1")),
					gomponents.Text("Success"),
				),
				html.Span(
					html.Class("text-success"),
					gomponents.Text("Feed has been parsed successfully"),
				),
			),
		),
	}, components...)...)

	feedAllNodes := append([]gomponents.Node{resultnodes}, alertcomponents...)

	return renderComponentToString(
		html.Div(feedAllNodes...),
	)
}
