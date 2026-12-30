//gofumpt:off
package config

import (
	"context"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Series Config

type MainManualConfig struct {
	// Global holds defaults for every entry of the file that doesn't set the
	// field itself (see DecodeManualConfig).
	Global ManualGlobalConfig `comment:"Defaults for all entries of this file" displayname:"File Defaults" toml:"global"`

	// Serie is a slice of SerieConfig structs that defines the series configurations
	Config []ManualConfig `comment:"Define Manual configurations for monitoring and downloading shows" displayname:"Manual Configurations" longcomment:"Array of TV series configurations for your media library.\nEach entry in this array defines a complete series configuration with:\n- Primary series name and TVDB ID for identification\n- Alternate names for improved release matching\n- Search and upgrade behavior settings\n- Episode identification format and runtime checking\n- Metadata sources and custom storage paths\nAdd one entry per TV series you want to monitor and download.\nExample: Add 'Breaking Bad', 'Game of Thrones', etc. as separate entries" toml:"config"`
}

// ManualGlobalConfig is the [global] section of a manual config file:
// defaults for the entries that don't set the field themselves.
type ManualGlobalConfig struct {
	// Identifiedby is the default for identifiedby ("ep", "date" or "title").
	Identifiedby string `comment:"Default episode identification for all series of this file" displayname:"Default Episode Identification" toml:"identifiedby"`
	// Upgrade false makes dont_upgrade default to true.
	Upgrade *bool `comment:"Default for upgrade searches: false sets dont_upgrade for all series" displayname:"Default Upgrade" toml:"upgrade"`
	// Search false makes dont_search default to true.
	Search *bool `comment:"Default for searches: false sets dont_search for all series" displayname:"Default Search" toml:"search"`
	// Source is the default for source ("tvdb", "scraper", "theporndb" or "none").
	Source string `comment:"Default metadata source for all series of this file" displayname:"Default Metadata Source" toml:"source"`
}

// ManualConfig is an entry of a manual config file (seriesconfig,
// audiobookconfig, bookconfig, musicconfig and comicconfig lists): a series,
// author, artist, book, album or comic series. Its settings come in groups
// by what uses them; the TOML keys are all at the entry's level.
type ManualConfig struct {
	ManualEntrySettings
	ManualScraperSettings
	ManualBookSettings
	ManualMusicSettings
	ManualComicSettings

	// Explicit holds the TOML keys the entry sets in its file, so file
	// defaults ([global]) only fill unset fields and a save keeps explicit
	// values, also false or empty ones. Filled by DecodeManualConfig.
	Explicit ManualKeys `toml:"-"`

	// SingleTitle makes book and audiobook imports look up Name alone, with
	// AuthorName only narrowing the match. Without it an AuthorName imports the
	// author's whole catalogue. Set for scraped title+author lists; never in TOML.
	SingleTitle bool `toml:"-"`
}

// ManualEntrySettings are what every entry has: its name, other names,
// how it is searched and where its metadata comes from.
type ManualEntrySettings struct {
	// Name is the primary name for the series
	Name string `comment:"Primary name for the TV series" displayname:"Primary Series Name" longcomment:"Enter the primary name for this TV series.\nThis should be the most commonly used title for the show.\nExample: 'Breaking Bad' or 'Game of Thrones'" toml:"name"`

	// TvdbID is the tvdbid for the series for better searches
	TvdbID int `comment:"Numeric TVDB ID for improved search accuracy" displayname:"TVDB Database ID" longcomment:"Enter the numeric TVDB (TheTVDB.com) ID for this series.\nThis improves search accuracy and metadata retrieval.\nFind the ID by searching for your show on thetvdb.com and copying the number from the URL.Example: For 'Breaking Bad' use 81189" toml:"tvdb_id"`

	// AlternateName specifies alternate names which the series is known for
	// Alternates from tvdb and trakt are added
	AlternateName []string `comment:"Alternate titles for better release matching" displayname:"Alternate Series Names" longcomment:"Enter alternate titles that this series is known by.\nInclude foreign language titles, abbreviations, or common variations.\nThis helps find releases with different naming conventions.\nSeparate multiple names with commas in the array format.\nExample: ['BB', 'Breaking Bad US', 'Во все тяжкие']Note: Alternates from TVDB and Trakt are automatically added." toml:"alternatename"`

	// DisallowedName specifies names which the series is not allowed to have
	// These are removed from Alternates from tvdb and trakt
	DisallowedName []string `comment:"Enter titles that should NOT be associated with this series" displayname:"Disallowed Series Names" longcomment:"Enter titles that should NOT be associated with this series.\nThis prevents incorrect matches from releases with similar names.\nUseful when TVDB/Trakt automatically adds confusing alternate names.\nSeparate multiple names with commas in the array format.\nExample: ['Different Show', 'Breaking Bad Documentary']These names will be excluded from automatic alternates." toml:"disallowedname"`

	// Identifiedby specifies how the media is structured, e.g. ep=S01E01, date=yy-mm-dd
	Identifiedby string `comment:"Specify how episodes are identified and organized.\nChoose the format that matches how your files are named" displayname:"Episode Identification Format" longcomment:"Specify how episodes are identified and organized.\nChoose the format that matches how your files are named:\n- 'ep' for standard episode numbering (S01E01, S02E03, etc.)\n- 'date' for date-based shows (YYYY-MM-DD format)\n- 'title' for releases that name the episode only by its title (e.g. documentaries); searched by series name, matched by episode title, S01E01 releases still preferred\nMost TV series use 'ep', while daily shows use 'date'.\nExample: 'ep' for most shows, 'date' for news/talk shows" toml:"identifiedby"`

	// DontUpgrade indicates whether to skip searches for better versions of media
	DontUpgrade bool `comment:"Set to true to disable quality upgrade searches for this series.\nWhen false, the system will search for upgrades" displayname:"Disable Quality Upgrades" longcomment:"Set to true to disable quality upgrade searches for this series.\nWhen false, the system will automatically search for better quality versionsof episodes you already have (e.g., upgrading from 720p to 1080p).\nSet to true if you're satisfied with current quality and want to save resources.\nDefault: false (upgrades enabled)" toml:"dont_upgrade"`

	// DontSearch indicates whether the series should not be searched
	DontSearch bool `comment:"Set to true to completely disable all searches for this series.\nThis stops both missing episode and upgrade searches" displayname:"Disable All Searches" longcomment:"Set to true to completely disable all searches for this series.\nThis stops both missing episode searches and quality upgrades.\nUseful for series that are discontinued, completed, or manually managed.\nWhen true, the series will remain in your library but won't be searched.\nDefault: false (searches enabled)" toml:"dont_search"`

	// SearchSpecials indicates whether to also search Season 0 (specials)
	SearchSpecials bool `comment:"Set to true to include Season 0 (specials) in searches.\nSeason 0 typically contains extras and specials" displayname:"Search Season Zero Specials" longcomment:"Set to true to include Season 0 (specials) in searches.\nSeason 0 typically contains extras like behind-the-scenes content,deleted scenes, webisodes, or special episodes that don't fit regular seasons.\nNote: Specials may have inconsistent naming and lower availability.\nDefault: false (specials not searched)" toml:"search_specials"`

	// IgnoreRuntime indicates whether to ignore episode runtime checks
	IgnoreRuntime bool `comment:"Set to true to skip runtime validation for this series.\nWhen false, downloaded episodes are checked for completeness" displayname:"Skip Runtime Validation" longcomment:"Set to true to skip runtime validation for this series.\nWhen false, downloaded episodes are checked against expected runtimeto ensure they're complete and not fake/incomplete files.\nSet to true for shows with highly variable episode lengthsor when runtime checking causes issues with legitimate files.\nDefault: false (runtime checking enabled)" toml:"ignore_runtime"`

	// Source specifies the metadata source, e.g. none, tvdb, or scraper
	Source string `comment:"Specify the metadata source for this series information.\nAvailable options:\n- 'tvdb' to use TheTVDB.com for episode data\n- 'scraper' to use external content scrapers\n- 'theporndb' to take the scenes of a ThePornDB site\n- 'none' to disable metadata" displayname:"Metadata Source Provider" longcomment:"Specify the metadata source for this series information.\nAvailable options:\n- 'tvdb' to use TheTVDB.com for episode information and metadata\n- 'scraper' to use external content scrapers configured in the scrapers section\n- 'theporndb' to take the scenes of a ThePornDB site as episodes (by date; needs theporndb_apikey in the general settings, the site from theporndb_site or the series name)\n- 'none' to disable automatic metadata fetching\nWhen using 'scraper', the series name must match the serie_name configured in at least one scraper entry.\nScrapers automatically fetch and create episodes from external APIs.\nDefault: 'tvdb' (recommended for most series)" toml:"source"`

	// Target defines a specific path to use for the media
	// This path must also be in the media data section
	Target string `comment:"Optionally specify a custom path where this series should be stored.\nThis overrides the default path settings" displayname:"Custom Storage Path" longcomment:"Optionally specify a custom path where this series should be stored.\nThis overrides the default path settings for this specific series.\nThe path must be an absolute path and must also be configuredin the paths section of your configuration.\nLeave empty to use default path settings.\nExample: '/media/tv/special-shows/SeriesName'Note: The path must exist and be accessible to the application." toml:"target"`

	// UserAgent replaces the general user_agent for this series' scraper requests.
	UserAgent string `comment:"User-Agent sent when scraping this series' site.\nEmpty: the scraper's default" displayname:"HTTP User-Agent String" longcomment:"User-Agent sent with the requests that scrape this series' site\n(scraper sources: HTML/XPath, CSRF API, Algolia, Project1Service).\nUse it when a site blocks the default or wants a specific browser string.\nEmpty (default): the scraper's built-in browser User-Agent.\nExample: 'Mozilla/5.0 (X11; Linux x86_64) Firefox/128.0'" toml:"user_agent"`
}

// ManualScraperSettings set up the scraper of a series whose source is
// "scraper".
type ManualScraperSettings struct {
	// ScraperType is the type of scraper to use (project1service, algolia, htmlxpath, csrfapi)
	ScraperType string `comment:"Type of scraper to use when source='scraper'.\nOptions: 'project1service', 'algolia', 'htmlxpath', 'csrfapi'" displayname:"Scraper Type" longcomment:"Type of scraper to use when source='scraper'.\nAvailable options:\n- 'project1service': Project1Service API scraper\n- 'algolia': Algolia search API scraper\n- 'htmlxpath': HTML/XPath scraper for static pages\n- 'csrfapi': CSRF-protected JSON API scraper\nOnly used when source='scraper'.\nExample: 'algolia' or 'htmlxpath'" toml:"scraper_type"`

	// StartURL is the starting URL for the scraper
	StartURL string `comment:"Starting URL for the scraper.\nUsed to obtain authentication tokens" displayname:"Scraper Start URL" longcomment:"Starting URL for the scraper.\nUsed to obtain authentication tokens and as base for API calls.\nFor project1service: URL to fetch instance_token cookie from.\nFor algolia: URL to extract Algolia credentials from HTML.For htmlxpath: First page URL to start scraping.\nFor csrfapi: URL to extract CSRF token from.\nExample: 'https://example.com/videos/'" toml:"start_url"`

	// SiteURL is the base URL for the site
	SiteURL string `comment:"Base URL for the site.\nUsed for constructing full URLs" displayname:"Site Base URL" longcomment:"Base URL for the site.\nUsed for constructing full URLs from relative paths.\nRequired for some scrapers, optional for others.\nExample: 'https://example.com'" toml:"site_url"`

	// SiteID is the numeric ID for the site
	SiteID uint `comment:"Numeric ID for the site.\nUsed for logging and reference" displayname:"Site ID" longcomment:"Numeric ID for the site.\nOptional field used primarily for logging and reference.\nCan match external site IDs if applicable.\nExample: 123 or 0" toml:"site_id"`

	// ThePornDBSite is the ThePornDB site of a series with source "theporndb".
	ThePornDBSite string `comment:"ThePornDB site (id, uuid or slug) when source='theporndb'.\nEmpty: the site named like the series" displayname:"ThePornDB Site" longcomment:"The ThePornDB site whose scenes become the episodes when source='theporndb': its id, uuid or slug (Search finds it by the series name).\nEmpty: the site whose name is the series name (letters and digits compared).\nExisting episodes of the same date are kept and only filled, so a series can switch from a site scraper to ThePornDB.\nExample: '187' or 'moms-teach-sex'" toml:"theporndb_site"`

	// FilterCollectionID is the collection ID filter (Project1Service only)
	FilterCollectionID int `comment:"Filter by collection ID.Only for Project1Service scrapers" displayname:"Collection ID Filter" longcomment:"Filter releases by collection ID.Only for Project1Service scrapers, set to 0 to disable filtering.\nTo find the collection ID: Navigate to the site, filter by your desired site/collection, then copy the numeric ID from the URL (e.g., if URL is '.../collection/123', use 123).\nExample: 123 or 0" toml:"filter_collection_id"`

	// FilterBrandID is the brand ID filter (Project1Service only). Takes priority
	// over FilterCollectionID when set - useful when a site's collectionId has
	// been reassigned by Aylo to a different, defunct collection over time.
	FilterBrandID int `comment:"Filter by brand ID.Only for Project1Service scrapers" displayname:"Brand ID Filter" longcomment:"Filter releases by brand ID instead of collection ID.Only for Project1Service scrapers, set to 0 to disable filtering.\nTakes priority over filter_collection_id when both are set.\nUseful when a site's collectionId has been reassigned to a different, defunct collection over time - check the site's own homepage source for a 'brandId' value to find the current correct one.\nExample: 1 or 0" toml:"filter_brand_id"`

	// SiteFilterName is the site name filter (Algolia only)
	SiteFilterName string `comment:"Filter Algolia results by site name.\nOnly for Algolia scrapers" displayname:"Site Name Filter" longcomment:"Filter Algolia results by site name.\nOnly for Algolia scrapers, leave empty to disable filtering.\nExample: 'examplesite'" toml:"site_filter_name"`

	// SerieFilterName is the series name filter (Algolia only)
	SerieFilterName string `comment:"Filter Algolia results by series name.\nOnly for Algolia scrapers" displayname:"Series Name Filter" longcomment:"Filter Algolia results by series name.\nOnly for Algolia scrapers, leave empty to disable filtering.\nExample: 'SeriesName'" toml:"serie_filter_name"`

	// NetworkFilterName is the network name filter (Algolia only)
	NetworkFilterName string `comment:"Filter Algolia results by network name.\nOnly for Algolia scrapers" displayname:"Network Name Filter" longcomment:"Filter Algolia results by network name.\nOnly for Algolia scrapers, leave empty to disable filtering.\nExample: 'Network Name'" toml:"network_filter_name"`

	// NetworkSiteFilterName is the network site filter (Algolia only)
	NetworkSiteFilterName string `comment:"Filter Algolia results by network and site.\nFormat: 'network,site'" displayname:"Network Site Filter" longcomment:"Filter Algolia results by network and site combination.\nOnly for Algolia scrapers, format: 'network,site' (comma-separated).\nExample: 'Network Name,Site Name'" toml:"network_site_filter_name"`

	// --- HTML/XPath Scraper Settings ---

	// SceneNodeXPath is the XPath to select scene containers (htmlxpath only)
	SceneNodeXPath string `comment:"XPath selector for scene containers. Required for htmlxpath scraper" displayname:"Scene Node XPath" longcomment:"XPath expression to select each scene/video container element. Required for htmlxpath scraper type. Example: '//div[@class=\"photo-thumb video-thumb\"]'" toml:"scene_node_xpath"`

	// TitleXPath is the XPath for title extraction (htmlxpath only)
	TitleXPath string `comment:"XPath selector for title extraction. Required for htmlxpath scraper" displayname:"Title XPath" longcomment:"XPath expression relative to scene node for extracting title. Required for htmlxpath scraper type. Example: './/div[@class=\"caption-header\"]/span/a'" toml:"title_xpath"`

	// URLXPath is the XPath for URL extraction (htmlxpath only)
	URLXPath string `comment:"XPath selector for URL extraction. Required for htmlxpath scraper" displayname:"URL XPath" longcomment:"XPath expression relative to scene node for extracting URL. Required for htmlxpath scraper type. Example: './/a[@class=\"scene-link\"]'" toml:"url_xpath"`

	// DateXPath is the XPath for date extraction (htmlxpath only)
	DateXPath string `comment:"XPath selector for date extraction. Required for htmlxpath scraper" displayname:"Date XPath" longcomment:"XPath expression relative to scene node for extracting date. Required for htmlxpath scraper type. Example: './/span[@class=\"date\"]'" toml:"date_xpath"`

	// ActorsXPath is the XPath for actors extraction (htmlxpath only)
	ActorsXPath string `comment:"XPath selector for actors extraction. Optional for htmlxpath scraper" displayname:"Actors XPath" longcomment:"XPath expression relative to scene node for extracting actors. Optional for htmlxpath scraper type. Example: './/div[@class=\"models\"]/a'" toml:"actors_xpath"`

	// PlotXPath is the XPath for the episode plot on the list page (htmlxpath only)
	PlotXPath string `comment:"XPath selector for the episode plot, relative to the scene node.\nOptional for htmlxpath scraper" displayname:"Plot XPath" longcomment:"XPath expression relative to the scene node for the episode plot (description) on the list page.\nOptional; the plot becomes the episode overview, followed by the actors when Actors XPath is set.\nExample: './/p[@class=\"description\"]'" toml:"plot_xpath"`

	// ScenePlotXPath is the XPath for the plot on the scene's own page (htmlxpath only)
	ScenePlotXPath string `comment:"XPath selector for the episode plot on the scene's own page.\nOptional for htmlxpath scraper" displayname:"Scene Page Plot XPath" longcomment:"XPath expression for the plot on the scene's own page (the URL from URL XPath), for sites whose list pages show no plot.\nThe page is only loaded for episodes that have no plot yet, at most 25 per run, with the site's wait time between requests.\nExample: '//div[@class=\"scene-description\"]'" toml:"scene_plot_xpath"`

	// TitleAttribute is the HTML attribute to extract title from (htmlxpath only)
	TitleAttribute string `comment:"HTML attribute to extract title from.\nOptional, defaults to text content" displayname:"Title Attribute" longcomment:"HTML attribute to extract title from instead of text content.\nOptional for htmlxpath scraper, leave empty for text extraction.\nExample: 'title' or 'data-title'" toml:"title_attribute"`

	// URLAttribute is the HTML attribute to extract URL from (htmlxpath only)
	URLAttribute string `comment:"HTML attribute to extract URL from.\nOptional, defaults to 'href'" displayname:"URL Attribute" longcomment:"HTML attribute to extract URL from.\nOptional for htmlxpath scraper, defaults to 'href'.\nExample: 'href' or 'data-url'" toml:"url_attribute"`

	// PaginationType specifies pagination style (htmlxpath only)
	PaginationType string `comment:"Pagination style: 'sequential' or 'offset'.\nOptional for htmlxpath and csrfapi scrapers" displayname:"Pagination Type" longcomment:"Pagination style for htmlxpath and csrfapi scrapers (csrfapi offset = (page-start)*page_increment).\nOptions:\n- 'sequential': Pages numbered 1, 2, 3...\n- 'offset': Pages numbered 0, 12, 24...Default: 'sequential'" toml:"pagination_type"`

	// PageIncrement is the increment for offset pagination (htmlxpath only)
	PageIncrement int `comment:"Increment for offset pagination.\nOnly for htmlxpath/csrfapi with offset pagination" displayname:"Page Increment" longcomment:"Increment for offset pagination.\nOnly used for htmlxpath/csrfapi scrapers with pagination_type='offset' (required for csrfapi).\nExample: 12 for pages 0, 12, 24..." toml:"page_increment"`

	// PageURLPattern is the URL pattern with {page} placeholder (htmlxpath only)
	PageURLPattern string `comment:"URL pattern with {page} placeholder.\nRequired for htmlxpath multi-page scraping" displayname:"Page URL Pattern" longcomment:"URL pattern with {page} placeholder for pagination.\nRequired for htmlxpath scraper with multiple pages.\nThe {page} placeholder will be replaced with page number/offset.\nExample: 'https://example.com/videos/{page}'" toml:"page_url_pattern"`

	// --- CSRF API Scraper Settings ---

	// CSRFCookieName is the name of the cookie containing CSRF token (csrfapi only)
	CSRFCookieName string `comment:"Name of cookie containing CSRF token.\nRequired for csrfapi scraper" displayname:"CSRF Cookie Name" longcomment:"Name of the cookie containing CSRF token.\nRequired for csrfapi scraper type.\nExample: '_csrf' or 'csrf_token'" toml:"csrf_cookie_name"`

	// CSRFHeaderName is the name of the header to send CSRF token in (csrfapi only)
	CSRFHeaderName string `comment:"Name of header for CSRF token.\nRequired for csrfapi scraper" displayname:"CSRF Header Name" longcomment:"Name of the header to send CSRF token in.\nRequired for csrfapi scraper type.\nExample: 'csrf-token' or 'X-CSRF-Token'" toml:"csrf_header_name"`

	// SkipCSRF disables CSRF token extraction entirely (csrfapi only, for public APIs needing no auth)
	SkipCSRF bool `comment:"Skip CSRF token extraction entirely.\nOptional for csrfapi scraper" displayname:"Skip CSRF" longcomment:"Skip CSRF token extraction entirely.\nOptional for csrfapi scraper type, for public JSON APIs that need no authentication at all.\nExample: true" toml:"skip_csrf"`

	// APIURLPattern is the API URL pattern with {page} placeholder (csrfapi only)
	APIURLPattern string `comment:"API URL pattern with {page} placeholder.\nRequired for csrfapi scraper" displayname:"API URL Pattern" longcomment:"API URL pattern with {page} placeholder.\nRequired for csrfapi scraper type.\nExample: 'https://example.com/api/scenes?page={page}'" toml:"api_url_pattern"`

	// PageStartIndex is the starting page index (csrfapi only)
	PageStartIndex int `comment:"Starting page index (1, or -1 for 0-based).\nOptional for csrfapi scraper" displayname:"Page Start Index" longcomment:"Starting page index for pagination.\nOptional for csrfapi scraper, defaults to 1 (0 or unset also means 1).\nUse -1 for a 0-based API (pages 0, 1, 2...).\nExample: 1 for 1-based, -1 for 0-based" toml:"page_start_index"`

	// ResultsArrayPath is the JSON path to results array (csrfapi only). Leave
	// empty when the API response itself is a top-level JSON array.
	ResultsArrayPath string `comment:"JSON path to results array.\nOptional for csrfapi scraper" displayname:"Results Array Path" longcomment:"JSON path to the array of results in API response.\nOptional for csrfapi scraper type - leave empty when the response is itself a top-level array rather than an object wrapping one.\nExample: 'galleries' or 'data.scenes'" toml:"results_array_path"`

	// TitleField is the JSON field for title (csrfapi only)
	TitleField string `comment:"JSON field for title.\nRequired for csrfapi scraper" displayname:"Title Field" longcomment:"JSON field name for title in API response.\nRequired for csrfapi scraper type.\nExample: 'name' or 'title'" toml:"title_field"`

	// DateField is the JSON field for date (csrfapi only)
	DateField string `comment:"JSON field for date.\nRequired for csrfapi scraper" displayname:"Date Field" longcomment:"JSON field name for date in API response.\nRequired for csrfapi scraper type.\nExample: 'publishedAt' or 'release_date'" toml:"date_field"`

	// URLField is the JSON field for URL (csrfapi only)
	URLField string `comment:"JSON field for URL.Required for csrfapi scraper" displayname:"URL Field" longcomment:"JSON field name for URL in API response.\nRequired for csrfapi scraper type.\nExample: 'path' or 'url'" toml:"url_field"`

	// ActorsField is the JSON field for actors array (csrfapi only)
	ActorsField string `comment:"JSON field for actors array.\nOptional for csrfapi scraper" displayname:"Actors Field" longcomment:"JSON field name for actors array in API response.\nOptional for csrfapi scraper type.\nExample: 'models' or 'performers'" toml:"actors_field"`

	// ActorNameField is the JSON field for actor name (csrfapi only)
	ActorNameField string `comment:"JSON field for actor name.\nOptional for csrfapi scraper" displayname:"Actor Name Field" longcomment:"JSON field name for actor name within actors array.\nOptional for csrfapi scraper type.\nExample: 'name' or 'performer_name'" toml:"actor_name_field"`

	// RuntimeField is the JSON field for runtime (csrfapi only)
	RuntimeField string `comment:"JSON field for runtime.\nOptional for csrfapi scraper" displayname:"Runtime Field" longcomment:"JSON field name for runtime in API response.\nOptional for csrfapi scraper, used for filtering.\nExample: 'runtime' or 'duration'" toml:"runtime_field"`

	// --- Common Scraper Settings ---

	// DateFormat is the date format string (Go time format)
	DateFormat string `comment:"Date format string (Go time format).\nLeave empty for ISO 8601" displayname:"Date Format" longcomment:"Date format string in Go time format.\nLeave empty for automatic ISO 8601 parsing.\nExamples:\n- '2006-01-02' for YYYY-MM-DD- 'Jan 2, 2006' for 'May 15, 2024'- '' (empty) for ISO 8601" toml:"date_format"`

	// WaitSeconds is the seconds to wait between requests
	WaitSeconds int `comment:"Seconds to wait between requests.\nDefault: 2" displayname:"Wait Seconds" longcomment:"Seconds to wait between requests to avoid rate limiting.\nDefault: 2 seconds.\nExample: 2 for normal sites, 15 for rate-limited sites" toml:"wait_seconds"`
}

// ManualBookSettings are an audiobook or book entry's author or book
// series to monitor.
type ManualBookSettings struct {
	// AuthorName is the author name to monitor for audiobooks
	AuthorName string `comment:"Author name to monitor for audiobooks.\nAll books by this author will be added" displayname:"Author Name" longcomment:"Author name to monitor for audiobooks.\nWhen set, all audiobooks by this author will be automatically added to your library.\nLeave empty if monitoring a specific book or book series instead.\nExample: 'Dan Brown' or 'Stephen King'" toml:"author_name"`

	// AuthorID is the external ID for the author (Audible, Goodreads, etc.)
	AuthorID string `comment:"External ID for the author (Audible, Goodreads, etc.)" displayname:"Author ID" longcomment:"External ID for the author from metadata sources.\nUse the Audible author ID, Goodreads author ID, or similar.\nImproves accuracy when searching for author's works.\nExample: 'B000AP9A6K' for Audible or '630' for Goodreads" toml:"author_id"`

	// BookSeriesName is the book series name to monitor
	BookSeriesName string `comment:"Book series name to monitor.\nAll books in this series will be added" displayname:"Book Series Name" longcomment:"Book series name to monitor for audiobooks.\nWhen set, all audiobooks in this series will be automatically added.\nExample: 'Harry Potter' or 'The Lord of the Rings'" toml:"book_series_name"`

	// BookSeriesID is the external ID for the book series
	BookSeriesID string `comment:"External ID for the book series" displayname:"Book Series ID" longcomment:"External ID for the book series from metadata sources.\nUse Audible series ID, Goodreads series ID, or similar.\nExample: 'B0182NWM9I' for Audible" toml:"book_series_id"`
}

// ManualMusicSettings are a music entry's artist or album series to
// monitor and which releases count.
type ManualMusicSettings struct {
	// ArtistName is the artist name to monitor for music
	ArtistName string `comment:"Artist name to monitor for music.\nAll albums by this artist will be added" displayname:"Artist Name" longcomment:"Artist name to monitor for music.\nWhen set, all albums by this artist will be automatically added to your library.\nLeave empty if monitoring a specific album series instead.\nExample: 'The Beatles' or 'Pink Floyd'" toml:"artist_name"`

	// ArtistID is the external ID for the artist (MusicBrainz, Discogs, Spotify, etc.)
	ArtistID string `comment:"External ID for the artist (MusicBrainz, Discogs, Spotify)" displayname:"Artist ID" longcomment:"External ID for the artist from metadata sources.\nUse MusicBrainz artist ID, Discogs artist ID, or Spotify ID.Improves accuracy when searching for artist's discography.\nExample: 'b10bbbfc-cf9e-42e0-be17-e2c3e1d2600d' for MusicBrainz" toml:"artist_id"`

	// AlbumSeriesName is the album/compilation series name to monitor (e.g., "Bravo Hits")
	AlbumSeriesName string `comment:"Album/compilation series name to monitor.\nAll releases in this series will be added" displayname:"Album Series Name" longcomment:"Album or compilation series name to monitor.\nWhen set, all releases in this series will be automatically added.\nUseful for compilation series like 'Bravo Hits', 'Now That's What I Call Music', etc.\nExample: 'Bravo Hits' or 'Ministry of Sound'" toml:"album_series_name"`

	// AlbumSeriesID is the external ID for the album series
	AlbumSeriesID string `comment:"External ID for the album series" displayname:"Album Series ID" longcomment:"External ID for the album series from metadata sources.\nUse MusicBrainz series ID or similar identifier.\nExample: 'a1b2c3d4-e5f6-7890-abcd-ef1234567890'" toml:"album_series_id"`

	// MBMediaFormats restricts imports to releases whose every disc matches one of these formats.
	// Uses MusicBrainz medium format names (e.g., "CD", "Vinyl", "Digital Media").
	// Empty list = accept all formats.
	// Example: ["CD"] accepts 1xCD, 2xCD, 3xCD, etc. but rejects Vinyl or Digital-only releases.
	MBMediaFormats []string `comment:"Restrict to releases where all discs match these formats (e.g. ['CD']).\nEmpty = accept all." displayname:"MB Media Formats" longcomment:"Filter imports to releases where every disc matches one of these MusicBrainz medium format names.\nCommon values: 'CD', 'Vinyl', 'Digital Media', 'Cassette', 'Blu-ray'.\nA 2xCD release passes if all 2 discs are CD format.\nEmpty list accepts all formats.\nExample: ['CD'] - only import CD releases (1xCD, 2xCD, 3xCD, ...)" toml:"mb_media_formats"`

	// AllowAllFormatsWhenStructuring disables the MBMediaFormats filter when structuring
	// (organizing already-downloaded files). Set to true to allow Vinyl, Cassette, or other
	// non-standard formats to be matched and imported during structuring, even when MBMediaFormats
	// restricts discovery to CD / Digital Media only.
	AllowAllFormatsWhenStructuring bool `comment:"Skip the MBMediaFormats filter when structuring already-downloaded files. Allows Vinyl and other formats to be imported during structuring." displayname:"Allow All Formats When Structuring" longcomment:"When true, the MBMediaFormats format filter is bypassed during structuring (organizing already-downloaded files).\nThis allows Vinyl, Cassette, and other non-standard formats to be matched and imported from MusicBrainz when structuring, even if MBMediaFormats restricts discovery to CD / Digital Media only.\nUseful when you have downloaded Vinyl rips that need to be organized." toml:"allow_all_formats_when_structuring"`
}

// ManualComicSettings are a comic series entry's numbers.
type ManualComicSettings struct {
	// ComicNumbers are the issues, volumes or chapters wanted of the series.
	ComicNumbers string `comment:"Numbers wanted of the comic series: ranges and single numbers.\nExample: '1-12, 15'" displayname:"Numbers" longcomment:"The issues, volumes or chapters of the series (Name) to add: ranges and single numbers separated by commas.\nExample: '1-12, 15'" toml:"numbers"`

	// ComicUnit is what the numbers count: issue (default), volume or chapter.
	ComicUnit string `comment:"What the numbers count: issue (default), volume or chapter" displayname:"Unit" longcomment:"What the numbers count: 'issue' (default), 'volume' or 'chapter'. Volumes and chapters are looked up on AniList first, issues on Comic Vine." toml:"unit"`

	// ComicKind is comic or manga: where the series is looked up first.
	ComicKind string `comment:"comic or manga: where the series is looked up first" displayname:"Comic or Manga" longcomment:"'comic' (Comic Vine first) or 'manga' (AniList first). Empty: from the unit." toml:"kind"`

	// ComicYear is the year the series started, to tell series of the same name apart.
	ComicYear int `comment:"Year the series started (optional)" displayname:"Start Year" longcomment:"The year the series started, to tell series of the same name apart. 0: not used." toml:"year"`
}

// MainConfig defines the overall configuration.
// It contains fields for each configuration section.
type MainConfig struct {
	// GeneralConfig contains general configuration settings
	General GeneralConfig `comment:"General application settings including logging, workers, and caching.\nThis section controls core behavior and performance" displayname:"General Application Settings" longcomment:"General application settings including logging, workers, and caching.\nThis section controls core behavior like log levels, worker threads,\nAPI keys, and performance-related cache settings.\nRequired section - must be configured for proper operation." toml:"general"`

	// ImdbConfig contains IMDB specific configuration
	Imdbindexer ImdbConfig `comment:"IMDB database configuration for movie metadata and indexing.\nControls how IMDB data is downloaded and processed" displayname:"IMDB Database Configuration" longcomment:"IMDB database configuration for movie metadata and indexing.\nControls how IMDB data is downloaded, processed, and stored locally.\nIncludes settings for database paths, update intervals, and data filtering.\nOptional section - only needed if using IMDB metadata features." toml:"imdbindexer"`

	// mediaConfig contains media related configuration
	Media MediaConfig `comment:"Media type definitions for movies and TV series.\nDefines how different media types are handled" displayname:"Media Type Configuration" longcomment:"Media type definitions for movies and TV series.\nDefines how different media types are handled, including\ndata sources, quality profiles, notification settings, and search behavior.\nRequired section - must define at least one media type." toml:"media"`

	// DownloaderConfig defines downloader specific configuration
	Downloader []DownloaderConfig `comment:"Download client configurations for handling media downloads.\nDefine connections to SABnzbd, NZBGet, qBittorrent, Transmission, etc." displayname:"Download Client Configurations" longcomment:"Download client configurations for handling media downloads.\nDefine connections to SABnzbd, NZBGet, qBittorrent, Transmission, etc.\nEach entry specifies connection details, categories, and authentication.\nRequired section - must have at least one configured downloader." toml:"downloader"`

	// ListsConfig contains configuration for lists
	Lists []ListsConfig `comment:"External list configurations for automatic media discovery.\nConnect to IMDB lists, Trakt lists, RSS feeds, and other sources" displayname:"External List Configurations" longcomment:"External list configurations for automatic media discovery.\nConnect to IMDB lists, Trakt lists, RSS feeds, and other sources\nto automatically add new media to your wanted lists.\nOptional section - only needed if using automatic list imports." toml:"lists"`

	// IndexersConfig defines configuration for indexers
	Indexers []IndexersConfig `comment:"Search indexer configurations for finding media releases.\nDefine connections to Usenet indexers and torrent trackers" displayname:"Search Indexer Configurations" longcomment:"Search indexer configurations for finding media releases.\nDefine connections to Usenet indexers and torrent trackers.\nEach entry includes API keys, search limits, and connection settings.\nRequired section - must have at least one configured indexer." toml:"indexers"`

	// PathsConfig contains configuration for paths
	Paths []PathsConfig `comment:"File system path configurations for media storage and organization.\nDefine where media files are stored and organized" displayname:"File System Path Configurations" longcomment:"File system path configurations for media storage and organization.\nDefine where media files are stored, file extensions, size limits,\nand file management behaviors like upgrades and cleanup.\nRequired section - must define at least one path configuration." toml:"paths"`

	// NotificationConfig contains configuration for notifications
	Notification []NotificationConfig `comment:"Notification service configurations for download alerts.\nSet up Pushover, email, webhooks, or file-based notifications" displayname:"Notification Service Configurations" longcomment:"Notification service configurations for download alerts.\nSet up Pushover, email, webhooks, or file-based notifications\nto get alerts when media is downloaded or other events occur.\nOptional section - only needed if you want notifications." toml:"notification"`

	// RegexConfig contains configuration for regex
	Regex []RegexConfig `comment:"Regular expression configurations for filtering search results.\nDefine patterns to require or reject specific release characteristics" displayname:"Regular Expression Configurations" longcomment:"Regular expression configurations for filtering search results.\nDefine patterns to require or reject specific release characteristics\nlike group names, file naming conventions, or quality indicators.\nOptional section - only needed for advanced filtering requirements." toml:"regex"`

	// QualityConfig contains configuration for quality
	Quality []QualityConfig `comment:"Quality profile configurations defining preferred media characteristics.\nSet desired video resolutions, audio quality, codecs, and behavior" displayname:"Quality Profile Configurations" longcomment:"Quality profile configurations defining preferred media characteristics.\nSet desired video resolutions, audio quality, codecs, and search behavior.\nEach profile can have different indexer and quality preferences.\nRequired section - must define at least one quality profile." toml:"quality"`

	// Export are the exports of movies or series to lists, files, services
	// and media server playlists.
	Export []ExportConfig `comment:"Exports of movies or series from the database, media lists, another list or a playlist\nto a list of another service, a file or a Plex/Jellyfin playlist" toml:"export"`

	// Sites are external sites searched and downloaded from with yt-dlp.
	Sites []SiteConfig `comment:"External sites to search and download from with yt-dlp (Library Tasks > External Sites)" displayname:"External Sites" longcomment:"External sites to search and download from with yt-dlp (Library Tasks > External Sites).\nEach entry searches a site (a search URL with {query}, e.g. YouTube, SoundCloud, Dailymotion) or a music catalog (iTunes, Deezer, Spotify: metadata only, the audio is then searched on YouTube),\nand downloads the chosen result into the first import folder (data_import) of a media group, which then imports it.\nNo DRM: protected streams (Spotify, Netflix, ...) are never downloaded." toml:"sites"`

	// Conversion are own and changed conversion templates (convert_video,
	// convert_audio, convert_image of data_import).
	Conversion []ConversionTemplateConfig `comment:"Conversion templates for convert_video, convert_audio and convert_image of the import paths.\nAn entry with the name and kind of a built-in template replaces it" toml:"conversion"`

	// Backup are the cloud backup targets of new library files (rclone).
	Backup []BackupTargetConfig `comment:"Backup targets: new library files are copied to a cloud storage with rclone\n(S3 and compatible, SFTP, FTP, WebDAV, Google Drive, OneDrive, Box, Azure Blob, ...)" toml:"backup"`

	// SchedulerConfig contains configuration for scheduler
	Scheduler []SchedulerConfig `comment:"Task scheduler configurations for automated operations.\nDefine intervals or cron schedules for searches, scans, backups,\nand other maintenance tasks" displayname:"Task Scheduler Configurations" longcomment:"Task scheduler configurations for automated operations.\nDefine intervals or cron schedules for searches, scans, backups,\nand other maintenance tasks. Controls when and how often tasks run.\nRequired section - must define at least one scheduler configuration." toml:"scheduler"`
}

type GeneralConfig struct {
	ServerSettings
	LoggingSettings
	JobSettings
	CacheSettings
	DatabaseSettings
	MetadataSources
	ProviderKeys
	ProviderLimits
	MediaServers
	LibrarySettings
	AppsSettings
	WatchedSyncSettings
	UserNotifications
	ExternalTools
	FileHandling
	PhotoSettings
	GameSettings
	ComicSettings
	BrandingSettings
}

// ComicSettings are the [general] settings of the comics category
// ([[media.comics]]).
type ComicSettings struct {
	// ComicVineKey is a Comic Vine API key for the series' details
	ComicVineKey string `comment:"Comic Vine API key: publisher, start year, description and cover of comic series.\nEmpty: only AniList (manga)" displayname:"Comic Vine API Key" longcomment:"Comic Vine (comicvine.gamespot.com) describes comic series: publisher, start year, description and cover. Get a free key after signing up at comicvine.gamespot.com/api.\nManga are looked up on AniList, which needs no key. Each series is looked up once, slowly in the background (Comic Vine allows 200 requests an hour)." toml:"comic_vine_apikey"`
}

// BrandingSettings are the [general] settings of the pages' look: name,
// icon and own CSS.
type BrandingSettings struct {
	// BrandName is the name in the sidebar, titles and the installed app
	BrandName string `comment:"Name of the site in the sidebar, page titles, the sign-in page and the installed app.\nDefault: Go Media" displayname:"Site Name" longcomment:"The name shown at the top of the sidebar (first line), in the browser tab, on the sign-in page, in the footer and as the name of the installed web app.\nTogether with the subtitle it is the full name: 'Go Media' and 'Downloader' make 'Go Media Downloader'.\nThe apps and TVs show server_name instead.\nDefault: Go Media" toml:"brand_name"`
	// BrandSubtitle is the sidebar's second line
	BrandSubtitle string `comment:"Second line under the name in the sidebar; also appended to the name in titles.\nDefault: Downloader (only with the default name)" displayname:"Site Subtitle" longcomment:"The small line under the name at the top of the sidebar. The full name of the site is the name and this subtitle.\nWith the default name the default subtitle is Downloader; with an own name it is empty unless set here." toml:"brand_subtitle"`
	// BrandIcon is an own icon: a URL or a picture file on the server
	BrandIcon string `comment:"Own icon of the site: a picture file on the server or an http(s) URL.\nEmpty: the program's icon" displayname:"Site Icon" longcomment:"Replaces the icon in the sidebar, on the sign-in page, as the browser tab icon (favicon) and of the installed web app.\nA file is a path on the server (in Docker: inside the container, e.g. '/config/logo.png'); PNG, SVG, WebP or JPEG, square, at least 192x192 pixels.\nAn http(s) URL is loaded by the browser from there.\nExample: '/config/logo.png'" toml:"brand_icon"`
	// HelpWikiURL is where the help pages' wiki comes from
	HelpWikiURL string `comment:"Where the Help page and the question mark in the top bar load the documentation from.\nEmpty: the project's GitHub wiki; off: no wiki help" displayname:"Help Wiki" longcomment:"The Help page's Documentation tab, the wiki pages under /help/wiki and the question mark in the top bar (help for the page you are on) show the project's wiki.\nEmpty: the wiki on GitHub (pages are kept a day in the cache folder 'wiki'; the pictures load from GitHub).\nAn http(s) address: a copy of the wiki elsewhere (the page name and .md are appended).\nA folder on the server: the wiki's .md files there (in Docker: inside the container), e.g. for an install without internet.\noff: no wiki help.\nAdmins see every page, other accounts only the User-Guide page.\nExample: '/config/wiki'" toml:"help_wiki_url"`
	// BrandCSS is own CSS added to every page
	BrandCSS string `comment:"Own CSS added to every page after the program's styles, to change colors and classes.\nEmpty: none" displayname:"Own CSS" longcomment:"CSS rules added to every page (admin and end-user pages, the sign-in page) after all of the program's styles, so they override them.\nThe pages use Bootstrap 5 (AdminKit), so its variables and classes can be changed, for example:\n:root { --bs-primary: #8e44ad; --bs-primary-rgb: 142,68,173; }\n.btn-primary { --bs-btn-bg: #8e44ad; --bs-btn-border-color: #8e44ad; --bs-btn-hover-bg: #6c3483; }\n.sidebar, .sidebar-content, .sidebar-link, a.sidebar-link { background: #2c1a3a; }\nA mistake here can make pages hard to use; empty the field to go back." toml:"brand_css"`
}

// GameSettings are the [general] settings of the games category.
type GameSettings struct {
	// IGDBClientID and IGDBClientSecret are a Twitch developer application
	IGDBClientID     string `comment:"Client ID of a Twitch developer application, for IGDB (game search and wanted games).\nEmpty: no IGDB" displayname:"IGDB Client ID (Twitch)"     longcomment:"IGDB (the game database of Twitch) is searched when adding wanted games on the Games page: titles, release years, platforms and covers.\nCreate an application at dev.twitch.tv/console (free; OAuth redirect http://localhost, category Application Integration) and enter its Client ID and a Client Secret here." toml:"igdb_client_id"`
	IGDBClientSecret string `comment:"Client secret of the Twitch developer application (IGDB)"                                              displayname:"IGDB Client Secret (Twitch)"                                                                                                                                                                                                                                                                                                                                   toml:"igdb_client_secret"`

	// ScreenScraper identifies ROMs and supplies their covers
	ScreenScraperDevID       string `comment:"ScreenScraper developer ID: identifies ROMs by checksum for their covers.\nEmpty: no ScreenScraper" displayname:"ScreenScraper Developer ID"       longcomment:"ScreenScraper identifies ROM files by their CRC32 and supplies box art for the Games page. Its API needs developer credentials (devid and devpassword, requested in the ScreenScraper forum) and works better with a user account (more requests per day, faster).\nThe covers are fetched slowly in the background, at most game_cover_lookups_per_day." toml:"screenscraper_devid"`
	ScreenScraperDevPassword string `comment:"ScreenScraper developer password"                                                                   displayname:"ScreenScraper Developer Password"                                                                                                                                                                                                                                                                                                                                                                        toml:"screenscraper_devpassword"`
	ScreenScraperUser        string `comment:"ScreenScraper user name (optional, raises the daily limit)"                                         displayname:"ScreenScraper User"                                                                                                                                                                                                                                                                                                                                                                                      toml:"screenscraper_user"`
	ScreenScraperPassword    string `comment:"ScreenScraper user password"                                                                        displayname:"ScreenScraper Password"                                                                                                                                                                                                                                                                                                                                                                                  toml:"screenscraper_password"`
	// GameCoverLookups is how many ROMs are looked up per day
	GameCoverLookups int `comment:"How many ROMs ScreenScraper is asked about per day (the best file of each game first).\nDefault: 2000" displayname:"Game Cover Lookups per Day" toml:"game_cover_lookups_per_day"`

	// TheGamesDBKey is a TheGamesDB API key for game details IGDB doesn't have
	TheGamesDBKey string `comment:"TheGamesDB API key: game descriptions, genres, release dates, ESRB ratings and box art where IGDB has none.\nEmpty: no TheGamesDB" displayname:"TheGamesDB API Key" longcomment:"TheGamesDB (thegamesdb.net) is asked about games IGDB doesn't know or when IGDB isn't set up. Request a public API key in TheGamesDB's forum.\nA public key has 1000 calls a month; the lookup asks TheGamesDB how many are left (which costs nothing) and stops when none are, so the allowance is never exceeded. One call covers one game." toml:"thegamesdb_apikey"`
}

// PhotoSettings are the [general] settings of the pictures category: how
// often the folders are scanned, place names, the AI service.
type PhotoSettings struct {
	// PhotoDiaryGapDays splits the photo diary into trips.
	PhotoDiaryGapDays int `comment:"Photo diary: days without notes after which the diary starts a new trip (an entry of its trip list).\nDefault: 14" displayname:"Photo Diary Trip Gap (days)" longcomment:"The photo diary groups its days with notes into trips: a gap of more than this many days between two noted days starts a new trip, chosen in the diary's trip list (e.g. a holiday in Norway and one in the Balkans a year later).\n0 or empty: 14.\nDefault: 14" toml:"photo_diary_gap_days"`

	// PhotoMapTiles is the tile server of the photo maps.
	PhotoMapTiles string `comment:"Tile server of the photo maps: an address with {z}, {x} and {y}.\nEmpty: OpenStreetMap's (https://tile.openstreetmap.org/{z}/{x}/{y}.png)" displayname:"Photo Map Tiles" longcomment:"The photo maps (Map on the Photos page, the picture's details, setting a place) load their tiles through this server, which keeps them a week in the photo cache.\nEmpty: OpenStreetMap's tile server. It refuses networks it blocked (every tile then says Access blocked, and the log says so): use another tile server here, e.g. one of your own, and mind its terms (attribution, usage limits, API key in the address).\nExample: https://tiles.example.org/{z}/{x}/{y}.png" toml:"photo_map_tiles"`

	// PhotoPublic allows public albums (/public/photos)
	PhotoPublic bool `comment:"Allow public photo albums: pages without a login, with likes and comments.\nDefault: false" displayname:"Public Photo Albums" longcomment:"With it, admins and accounts with the share right can make an album public (its visibility Public). Public albums are listed at /public/photos and can be seen by everyone who can reach the server, without a login.\nVisitors can like pictures and write comments (a name, at most 1000 characters; spam protection limits how fast and how many links). Comments are moderated under Photos, Albums, Comments; an admin can hide a single picture from the public pages in its details.\nPositions (GPS), folders, paths and persons are not shown on the public pages.\nDefault: false" toml:"photo_public"`

	// PhotoPlaceLookup names the places of GPS positions
	PhotoPlaceLookup string `comment:"Name the places of the pictures' GPS positions: osm (OpenStreetMap's Nominatim) or off.\nDefault: osm" displayname:"Photo Place Names" longcomment:"Pictures with a GPS position get the name of the place (town and country) to filter and search by.\nosm: asks OpenStreetMap's Nominatim service (at most one request per second, each position rounded to about 1 km and asked once; the answers are kept in the database). The positions leave your network.\noff: no place names; the position is still shown with a map link.\nDefault: osm" toml:"photo_place_lookup"`

	// PhotoAIURL is an Immich machine-learning service for content and face tags
	PhotoAIURL string `comment:"URL of an Immich machine-learning service for content tags and face recognition of pictures.\nEmpty: no AI tags" displayname:"Photo AI Service" longcomment:"Address of the machine-learning container of Immich (ghcr.io/immich-app/immich-machine-learning, port 3003), which runs locally.\nWith it the scan also tags what a picture shows (beach, dog, snow, ...: CLIP compares the picture with a list of words) and finds faces; faces that look alike are grouped as one person, which you name on the Photos page.\nThe models are downloaded by the container on first use; a GPU is not needed, but helps with many pictures.\nExample: 'http://192.168.1.10:3003'" toml:"photo_ai_url"`
}

// ServerSettings are the [general] settings of the web server: port, API key, time format and zone, user agent.
type ServerSettings struct {
	// TimeFormat defines the time format to use, options are rfc3339, iso8601, rfc1123, rfc822, rfc850 - default: rfc3339
	TimeFormat string `comment:"Specify the timestamp format used in logs and API responses.\nAvailable options:\n- 'rfc3339': 2023-01-15T14:30:45Z (recommended)" displayname:"Log Timestamp Format" longcomment:"Specify the timestamp format used in logs and API responses.\nAvailable options:\n- 'rfc3339': 2023-01-15T14:30:45Z (recommended, ISO 8601 compatible)\n- 'iso8601': 2023-01-15T14:30:45+00:00\n- 'rfc1123': Sun, 15 Jan 2023 14:30:45 GMT\n- 'rfc822': 15 Jan 23 14:30 GMT\n- 'rfc850': Sunday, 15-Jan-23 14:30:45 GMT\nDefault: 'rfc3339'" toml:"time_format"`

	// TimeZone defines the timezone to use, options are local, utc or one from IANA Time Zone database
	TimeZone string `comment:"Set the timezone for timestamp display and scheduling.\nOptions:\n- 'local': Use system's local timezone\n- 'utc': Use UTC" displayname:"Application Timezone" longcomment:"Set the timezone for timestamp display and scheduling.\nOptions:\n- 'local': Use system's local timezone\n- 'utc': Use Coordinated Universal Time\n- IANA timezone: Use specific timezone (e.g., 'America/New_York', 'Europe/London')\nFind IANA timezones at: https://en.wikipedia.org/wiki/List_of_tz_database_time_zones\nExample: 'America/Los_Angeles' or 'Europe/Berlin'" toml:"time_zone"`

	// UserAgent defines the User-Agent string sent with HTTP requests to external APIs - default: go-media-downloader/2.0
	UserAgent string `comment:"User-Agent string sent with HTTP requests to external APIs.\nSome APIs require a descriptive User-Agent for identification" displayname:"HTTP User-Agent String" longcomment:"User-Agent string sent with HTTP requests to external APIs.\nSome APIs require a descriptive User-Agent for identification and rate limiting.\nUsed by MusicBrainz, Discogs, and other services that track API usage.\nFormat: 'AppName/Version (contact info or URL)'\nExample: 'MyMediaApp/1.0 (https://example.com)'\nDefault: 'go-media-downloader/2.0'" toml:"user_agent"`

	// WebPort defines port for web interface and API - default: 9090
	WebPort string `comment:"TCP port number for the web interface and API server.\nThe application will listen on this" displayname:"Web Interface Port" longcomment:"TCP port number for the web interface and API server.\nThe application will listen on this port for HTTP connections.\nMake sure the port is not used by other applications.\nCommon alternatives: 8080, 8090, 9091\nExample: '9090' or '8080'\nDefault: '9090'" toml:"webport"`

	// WebAPIKey defines API key for API calls (random in a new config)
	WebAPIKey string `comment:"API key required for authentication with the REST API.\nUsed by third-party applications and scripts to" displayname:"Web API Key" longcomment:"API key required for authentication with the REST API.\nUsed by third-party applications and scripts to access the API.\nAlso the password of the built-in admin login while no account has the admin role,\nand the key that resets an admin account's password on the login page.\nUse a strong, unique key for security.\nExample: 'mySecureApiKey123'\nDefault: a random key, made when the config file is created" toml:"webapikey"`

	// PublicURL is the address the web interface is reached at from outside
	PublicURL string `comment:"The address the web interface is reached at from outside (links in mails and notifications).\nEmpty: the address of the last request" displayname:"Public Address" longcomment:"The address the web interface is reached at from outside, e.g. https://media.example.org,\nbehind a reverse proxy with its path, e.g. https://example.org/media.\nLinks in mails (account approved, password reset, notifications) and in push messages use it.\nEmpty: the address the web interface was last reached at (X-Forwarded-Proto and X-Forwarded-Host of a reverse proxy are honoured,\nbut not a path prefix). Example: 'https://media.example.org'" toml:"public_url"`

	// WebPortalEnabled serves the web interface (WebPortalGate) - default: true
	WebPortalEnabled bool `comment:"Enable the web-based administration interface.\nWhen true, you can access the application through a web browser.\nProvides" displayname:"Enable Web Interface" longcomment:"Enable the web-based administration interface.\nWhen true, you can access the application through a web browser.\nProvides a user-friendly interface for configuration and monitoring.\nWhen false, no web page is served (login, admin and end-user pages, share links): only the REST API (/api/movies, /api/series, ...), the app endpoints (Jellyfin, Subsonic, WebDAV, OPDS, DLNA) and Swagger answer. Turn it back on in this file, then restart the program (with enable_file_watcher on, saving the file is enough).\nDefault: true" toml:"web_portal_enabled"`

	// SuggestionsEnabled finds movies and series to add (Suggestions page,
	// job Find Suggestions daily) - default: false
	SuggestionsEnabled bool `comment:"Suggest movies and series to add, from what the database has." displayname:"Suggest Titles To Add" longcomment:"Look for movies and series to add that fit what the database has: its genres, decades, cast and studios,\nmore for titles with files, played often or rated well. Candidates come from the TMDB recommendations\nsaved with the metadata, the local IMDb database and TMDB Discover. The job Find Suggestions runs daily;\nthe results are on the Suggestions page (Library Tasks). Default: false" toml:"suggestions_enabled"`

	// MusicAnalysis has the job Analyze Music listen to the songs - default: false
	MusicAnalysis bool `comment:"Analyse how the songs sound (tempo, energy, key) for DJ playlists and similar songs.\nNeeds ffmpeg; the first run over a large library takes days." displayname:"Analyse Music" longcomment:"Have the job Analyze Music listen to a minute of every song with ffmpeg and store its tempo (BPM), energy,\nmusical key and sound profile, with the genre and artist from its tags. DJ playlists and 'similar songs'\nchoose from the analysed songs. Everything is computed on this server. A song takes about half a second:\nthe first run over a large library takes days (in the background); later only new files are analysed.\nDefault: false" toml:"music_analysis"`

	// MusicAnalysisWorkers is how many songs are analysed at once - default: 2
	MusicAnalysisWorkers int `comment:"How many songs the job Analyze Music analyses at once (music_analysis).\n0 uses 2" displayname:"Analyse Music Workers" longcomment:"How many songs the job Analyze Music analyses at once (music_analysis): more is faster and uses more CPU and disk.\nDefault: 0 (2 songs)" toml:"music_analysis_workers"`

	// RegistrationEnabled offers "Request an account" on the login page - default: false
	RegistrationEnabled bool `comment:"Offer \"Request an account\" on the login page.\nNeeds user_mail_notification: the login goes out by mail once an admin approves." displayname:"Account Requests On The Login Page" longcomment:"Offer \"Request an account\" on the login page: a visitor enters a user name, a mail address and why,\nthe request waits in the Inbox, and an approved account gets its login by mail.\nNeeds user_mail_notification (a mail notification). Default: false" toml:"registration_enabled"`

	// PasswordResetDisabled hides "Forgot password?" on the login page - default: false
	PasswordResetDisabled bool `comment:"Hide \"Forgot password?\" on the login page.\nWithout a mail notification for accounts (user_mail_notification) it is hidden anyway." displayname:"Disable Password Reset" longcomment:"Hide \"Forgot password?\" on the login page, so accounts can't get a temporary password by mail.\nAn admin can still set a new password under Users.\nWithout a mail notification for accounts (user_mail_notification) it is hidden anyway.\nDefault: false" toml:"password_reset_disabled"`

	// PasswordMinLength is the shortest password an account may set - default: 10
	PasswordMinLength int `comment:"Shortest password an account may set (web accounts).\nDefault: 10 (0 = default, at least 8)" displayname:"Password Minimum Length" longcomment:"Shortest password an account may set for the web interface.\nChecked when a password is set or changed; existing passwords keep working.\nDefault: 10 (0 = default). Values below 8 count as 8." toml:"password_min_length"`

	// RequireTwoFactor makes accounts set up a second login factor - default: "" (nobody)
	RequireTwoFactor string `comment:"Accounts that must set up a second login factor (authenticator app or passkey):\n'' = nobody, 'admins', 'all'" displayname:"Require Two-Factor Login" longcomment:"Accounts that must set up a second login factor (an authenticator app or a passkey, My Account → Security).\nAfter the login such an account only reaches My Account until it has one.\nThe built-in admin login (the web API key) and the app logins (WebDAV, Jellyfin, Subsonic, OPDS, Audiobookshelf, gallery logins) ask no second factor.\n'' = nobody (each account decides), 'admins', 'all'. Default: ''" toml:"require_two_factor"`

	// PasswordCharClasses is how many kinds of characters a password needs - default: 3
	PasswordCharClasses int `comment:"How many of the four kinds of characters a password needs:\nlowercase letters, uppercase letters, digits, other characters.\nDefault: 3 (0 = default, 1 = any)" displayname:"Password Character Kinds" longcomment:"How many of the four kinds of characters a password needs:\nlowercase letters, uppercase letters, digits and other characters (space, punctuation, ...).\nDefault: 3 (\"3 of 4\"; 0 = default). 1 accepts any password of the minimum length." toml:"password_char_classes"`

	// UseGoDir                           bool     `toml:"use_godir"`
	// ConcurrentScheduler                int      `toml:"concurrent_scheduler"`
	// EnableFileWatcher specifies whether the file watcher functionality is enabled
	// When set to true, the application will monitor specified directories for file changes
	// Default is false
	EnableFileWatcher bool `comment:"Enable automatic monitoring of configuration file changes.\nWhen true, the application will watch the config file" displayname:"Enable Configuration File Watcher" longcomment:"Enable automatic monitoring of configuration file changes.\nWhen true, the application will watch the config file and reload changes automatically.\nAllows configuration updates without restarting the application.\nUseful for live configuration adjustments during operation.\nMay consume additional system resources for file monitoring.\nDefault: false (manual restart required for config changes)" toml:"enable_file_watcher"`

	// ConfigSkipComments and ConfigSkipEmpty make the saved config.toml
	// shorter (see compactConfig).
	ConfigSkipComments bool `comment:"Write config.toml without the description comments."                                        displayname:"Config File Without Comments"       longcomment:"When the program saves config.toml (settings pages, setup wizard), it writes a description above every setting. With this on it leaves them out: the file gets much shorter, the descriptions stay on the settings pages and in the wiki.\nApplies from the next save.\nDefault: false"                                                                                                                                                                                                                          toml:"config_skip_comments"`
	ConfigSkipEmpty    bool `comment:"Write config.toml and the Series Config files without settings that are empty, 0 or false." displayname:"Config File Without Empty Settings" longcomment:"When the program saves config.toml, settings whose value is empty ('', [], {}), 0 or false are left out (with their description). A setting that is missing reads the same as one with that value, so nothing changes; their defaults still apply. Add a setting back by hand or on the settings pages.\nThe Series Config page saves its files (series, books, audiobooks, music, comics) the same way; an empty value that overrides a [global] default is kept.\nApplies from the next save.\nDefault: false" toml:"config_skip_empty"`
}

// LoggingSettings are the [general] settings of the log files.
type LoggingSettings struct {
	// LogLevel defines the log level to use, options are info or debug - default: info
	LogLevel string `comment:"Set the application logging verbosity level.\nOptions:\n- 'info': Standard logging with important events and errors\n- 'debug': Detailed logging" displayname:"Application Log Level" longcomment:"Set the application logging verbosity level.\nOptions:\n- 'info': Standard logging with important events and errors\n- 'debug': Detailed logging including debug information (verbose)\nUse 'info' for normal operation, 'debug' for troubleshooting.\nWarning: Debug level generates large log files.\nDefault: 'info'" toml:"log_level"`

	// DBLogLevel defines the database log level to use, options are info or debug (not recommended) - default: info
	DBLogLevel string `comment:"Set the database operation logging level.\nOptions:\n- 'info': Log important database operations only\n- 'debug': Log all SQL queries" displayname:"Database Log Level" longcomment:"Set the database operation logging level.\nOptions:\n- 'info': Log important database operations only\n- 'debug': Log all SQL queries and database operations (very verbose)\nWarning: Debug level creates extremely large logs and impacts performance.\nOnly use 'debug' for database troubleshooting.\nDefault: 'info'" toml:"db_log_level"`

	// LogFileSize defines the size in MB for the log files - default: 5
	LogFileSize int `comment:"Maximum size in megabytes for each log file before rotation.\nWhen a log file reaches this size, it will be rotated" displayname:"Log File Size MB" longcomment:"Maximum size in megabytes for each log file before rotation.\nWhen a log file reaches this size, it will be rotated and a new file started.\nLarger files mean less frequent rotation but harder to manage.\nSmaller files rotate more often but are easier to read.\nRecommended range: 5-50 MB\nDefault: 5 (0 = 10)" toml:"log_file_size"`

	// LogFileCount defines how many log files to keep - default: 5
	LogFileCount uint8 `comment:"Number of rotated log files to retain before deletion.\nWhen log rotation occurs, this many old files will be kept" displayname:"Rotated Log File Count" longcomment:"Number of rotated log files to retain before deletion.\nWhen log rotation occurs, this many old files will be kept.\nHigher values preserve more history but use more disk space.\n0 is treated as the default.\nRecommended range: 1-10\nDefault: 5" toml:"log_file_count"`

	// LogCompress defines whether to compress old log files - default: false
	LogCompress bool `comment:"Enable compression of rotated log files to save disk space.\nWhen true, old log files are compressed using gzip" displayname:"Compress Old Log Files" longcomment:"Enable compression of rotated log files to save disk space.\nWhen true, old log files are compressed using gzip compression.\nThis significantly reduces disk usage but makes logs harder to read directly.\nUse true if disk space is limited and you rarely need to read old logs.\nDefault: false" toml:"log_compress"`

	// LogToFileOnly defines whether to only log to file and not console - default: false
	LogToFileOnly bool `comment:"Disable console output and log only to files.\nWhen true, all log messages go only to log files" displayname:"Log Only To Files" longcomment:"Disable console output and log only to files.\nWhen true, all log messages go only to log files, not the console.\nUseful for background services or when console output causes issues.\nWhen false, logs appear both in files and console output.\nDefault: false (logs to both console and file)" toml:"log_to_file_only"`

	// LogColorize defines whether to use colors in console output - default: false
	LogColorize bool `comment:"Enable colored console output for better log readability.\nWhen true, different log levels are displayed in different colors" displayname:"Enable Colored Console Output" longcomment:"Enable colored console output for better log readability.\nWhen true, different log levels are displayed in different colors\n(errors in red, warnings in yellow, etc.).\nMay not work properly in all terminal environments.\nDisable if colors cause display issues or when redirecting output.\nDefault: false" toml:"log_colorize"`
}

// JobSettings are the [general] settings of the workers, the scheduler and the jobs.
type JobSettings struct {
	// LogZeroValues determines whether to log variables without a value.
	// LogZeroValues bool `toml:"log_zero_values"  displayname:"Log Empty Values"              comment:"Include empty/zero values in log output for debugging.\nWhen true, variables with empty strings and zero numbers are logged"                    longcomment:"Include empty/zero values in log output for debugging.\nWhen true, variables with empty strings, zero numbers, etc. are logged.\nUseful for debugging configuration issues but creates more verbose logs.\nWhen false, only variables with actual values are logged.\nDefault: false"`
	// WorkerMetadata defines how many parallel jobs of list retrievals to run - default: 1
	WorkerMetadata int `comment:"Number of parallel workers for metadata and list retrieval tasks.\nHigher values speed up processing but may overwhelm external APIs" displayname:"Metadata Worker Threads" longcomment:"Number of parallel workers for metadata and list retrieval tasks.\nHigher values speed up processing of IMDB lists, Trakt lists, etc.\nToo many workers may overwhelm external APIs or cause rate limiting.\nRecommended range: 1-5 depending on your system and API limits.\nDefault: 1" toml:"worker_metadata"`

	// WorkerFiles defines how many parallel jobs of file scanning to run - default: 1
	WorkerFiles int `comment:"Number of parallel workers for file system scanning operations.\nHigher values can speed up large library scans" displayname:"File Scanner Worker Threads" longcomment:"Number of parallel workers for file system scanning operations.\nHigher values can speed up large library scans but increase I/O load.\nMore workers may cause issues with network storage or slow drives.\nRecommended: Keep at 1 unless you have very fast local storage.\nDefault: 1" toml:"worker_files"`

	// WorkerParse defines how many parallel parsings to run for list retrievals - default: 1
	WorkerParse int `comment:"Number of parallel workers for parsing list data (RSS, CSV, etc.).\nHigher values speed up processing but increase CPU usage" displayname:"List Parser Worker Threads" longcomment:"Number of parallel workers for parsing list data (RSS, CSV, etc.).\nHigher values speed up processing of large lists and feeds.\nMore workers increase CPU usage but reduce processing time.\nUseful when importing large IMDB lists or processing many RSS feeds.\nThe same pool parses new files found during data scans.\nRecommended range: 1-4\nDefault: 1" toml:"worker_parse"`

	// WorkerSearch defines how many parallel search jobs to run - default: 1
	WorkerSearch int `comment:"Number of parallel workers for search operations (missing/upgrade scans).\nHigher values speed up searches but increase resource usage" displayname:"Search Worker Threads" longcomment:"Number of parallel workers for search operations (missing/upgrade scans).\nHigher values speed up searches but increase resource usage.\nToo many workers may overwhelm indexers or cause rate limiting.\nBalance between speed and indexer limits/system resources.\nRecommended range: 1-3\nDefault: 1" toml:"worker_search"`

	// WorkerRSS defines how many parallel rss jobs to run - default: 1
	WorkerRSS int `comment:"Number of parallel workers for RSS feed processing.\nHigher values speed up RSS feed checks and parsing" displayname:"RSS Worker Threads" longcomment:"Number of parallel workers for RSS feed processing.\nHigher values speed up RSS feed checks and parsing.\nToo many workers may cause issues with feed servers or rate limits.\nIncrease only if you have many RSS feeds and fast internet.\nRecommended range: 1-3\nDefault: 1" toml:"worker_rss"`

	// WorkerIndexer defines how many indexers to query in parallel for each scan job - default: 1
	WorkerIndexer int `comment:"Number of indexers to query simultaneously during searches.\nHigher values speed up searches by querying multiple indexers" displayname:"Parallel Indexer Workers" longcomment:"Number of indexers to query simultaneously during searches.\nHigher values speed up searches by querying multiple indexers at once.\nToo many may trigger rate limits or overwhelm your connection.\nBalance between search speed and indexer API limits.\nRecommended range: 1-5 depending on indexer count and limits\nDefault: 1" toml:"worker_indexer"`

	// SchedulerDisabled enables/disables scheduler - default false
	SchedulerDisabled bool `comment:"Disable all automated scheduled tasks.\nWhen true, automatic searches, scans, and maintenance tasks are disabled.\nOnly manual" displayname:"Disable All Schedulers" longcomment:"Disable all automated scheduled tasks.\nWhen true, automatic searches, scans, and maintenance tasks are disabled.\nOnly manual operations will be performed.\nUseful for troubleshooting or when running tasks manually.\nDefault: false (scheduler enabled)" toml:"scheduler_disabled"`

	// UseCronInsteadOfInterval defines whether to convert intervals to cron strings - default: false
	UseCronInsteadOfInterval bool `comment:"Convert scheduler intervals to cron expressions for better performance.\nWhen true, simple intervals are internally converted to cron format" displayname:"Use Cron For Intervals" longcomment:"Convert scheduler intervals to cron expressions for better performance.\nWhen true, simple intervals are internally converted to cron formats.\nThis improves scheduler performance and provides more precise timing.\nWhen false, intervals are used as-is (simpler but less efficient).\nRecommended for systems with many scheduled tasks.\nDefault: false" toml:"use_cron_instead_of_interval"`

	// FailedIndexerBlockTime specifies how long in minutes an indexer should be blocked after failures
	FailedIndexerBlockTime int `comment:"Duration in minutes to temporarily block an indexer after consecutive failures.\nWhen an indexer fails repeatedly," displayname:"Failed Indexer Block Minutes" longcomment:"Duration in minutes to temporarily block an indexer after consecutive failures.\nWhen an indexer fails repeatedly, it's blocked for this time period.\nPrevents wasting resources on consistently failing indexers.\nAfter the block period, the indexer is retried automatically.\nLonger times reduce load on failing indexers, shorter times retry sooner.\nTypical range: 1-60 minutes\nDefault: 5" toml:"failed_indexer_block_time"`

	// Jobs To Run
	Jobs map[string]func(uint32, context.Context) error `json:"-" toml:"-"`
}

// CacheSettings are the [general] settings of the in-memory caches.
type CacheSettings struct {
	// UseMediaCache defines whether to cache movies and series in RAM for better performance - default: false
	UseMediaCache bool `comment:"Cache movie and TV series information in RAM for faster access.\nWhen enabled, media metadata is kept in memory" displayname:"Cache Media In RAM" longcomment:"Cache movie and TV series information in RAM for faster access.\nWhen enabled, media metadata is kept in memory to speed up searches and UI.\nUses more RAM but significantly improves performance for large libraries.\nRecommended for libraries with 1000+ items and sufficient RAM.\nDefault: false" toml:"use_media_cache"`

	// UseFileCache defines whether to cache all files in RAM - default: false
	UseFileCache bool `comment:"Cache complete file listings in RAM for faster file operations.\nWhen enabled, all file paths and metadata are cached" displayname:"Cache Files In RAM" longcomment:"Cache complete file listings in RAM for faster file operations.\nWhen enabled, all file paths and metadata are kept in memory.\nDramatically speeds up file scans but uses significant RAM.\nRecommended only for large libraries with fast systems and ample RAM.\nDefault: false" toml:"use_file_cache"`

	// UseHistoryCache defines whether to cache downloaded entry history in RAM - default: false
	UseHistoryCache bool `comment:"Cache download history in RAM to prevent duplicate downloads.\nWhen enabled, download history is kept in memory" displayname:"Cache History In RAM" longcomment:"Cache download history in RAM to prevent duplicate downloads.\nWhen enabled, download history is kept in memory for faster duplicate checking.\nImproves performance when processing many search results.\nUses moderate RAM but significantly speeds up duplicate detection.\nDefault: false" toml:"use_history_cache"`

	// CacheDuration defines hours after which cached data will be refreshed - default: 12
	CacheDuration int `comment:"Number of hours before cached data expires and gets refreshed.\nAfter this time, cached data is considered stale" displayname:"Cache Duration Hours" longcomment:"Number of hours before cached data expires and gets refreshed.\nAfter this time, cached data is considered stale and will be reloaded.\nLower values keep data fresher but increase database load.\nHigher values reduce load but may show outdated information.\nRecommended range: 6-24 hours\nDefault: 12" toml:"cache_duration"`

	CacheDuration2 int `toml:"-"`

	// CacheAutoExtend defines whether cache expiration will be reset on access - default: false
	CacheAutoExtend bool `comment:"Reset cache expiration timer when data is accessed.\nWhen true, frequently accessed data stays cached longer" displayname:"Extend Cache On Access" longcomment:"Reset cache expiration timer when data is accessed.\nWhen true, frequently accessed data stays cached longer.\nPrevents cache expiration for actively used data.\nWhen false, all cached data expires after the set duration regardless of usage.\nDefault: false" toml:"cache_auto_extend"`

	// UseIndexedCache enables O(1) hash-based indexes for cache lookups - default: false
	UseIndexedCache bool `comment:"Enable hash-based indexes for faster cache lookups.\nDramatically improves performance for large media libraries" displayname:"Use Indexed Cache Lookups" longcomment:"Enable hash-based indexes for faster cache lookups.\nBuilds secondary hash indexes on cached data for O(1) lookups instead of O(n) scans.\nBenefits increase with library size (10,000+ items see 1000x+ speedup).\nMemory overhead: ~20% of cache size.\nRecommended for libraries with 1000+ movies/series.\nDefault: false" toml:"use_indexed_cache"`

	// SearcherSize defines initial size of found entries slice - default: 5000
	SearcherSize int `comment:"Initial memory allocation size for search result storage.\nHigher values reduce memory reallocations during large searches" displayname:"Search Result Buffer Size" longcomment:"Initial memory allocation size for search result storage.\nHigher values reduce memory reallocations during large searches.\nCalculate as: (number of indexers) × (max entries per search) × (alternate titles).\nToo low causes frequent reallocations, too high wastes memory.\nRecommended range: 1000-10000\nDefault: 5000\nCurrently not used by the searcher (kept for config compatibility)." toml:"searcher_size"`
}

// DatabaseSettings are the [general] settings of the databases and their backups.
type DatabaseSettings struct {
	// DatabaseType selects SQLite (the files in ./databases) or a MySQL/MariaDB server
	DatabaseType string `comment:"Database the program keeps its data in: 'sqlite' (the files in ./databases) or 'mysql' (a MySQL or MariaDB server, see database_dsn).\nDefault: sqlite. A change takes effect after a restart" displayname:"Database Type" longcomment:"Database the program keeps its data in.\n- 'sqlite': the files data.db and imdb.db in ./databases (default)\n- 'mysql': a MySQL 8 or MariaDB 10.6 (or newer) server, given by database_dsn and imdb_database_dsn. The tables are created on the first start; to take the data along, use Tools - Database Maintenance - Copy to MySQL first.\nA change takes effect after a restart." toml:"database_type"`
	// DatabaseDSN is the MySQL connection of the main database
	DatabaseDSN string `comment:"MySQL/MariaDB connection of the main database (for database_type 'mysql'): user:password@tcp(host:3306)/database" displayname:"Database Connection" longcomment:"MySQL/MariaDB connection of the main database, used when database_type is 'mysql'.\nFormat: user:password@tcp(host:3306)/database (the database must exist and be empty or made by this program; the user needs to create tables and triggers in it).\nExample: gmd:secret@tcp(192.168.1.10:3306)/gmd" toml:"database_dsn"`
	// ImdbDatabaseDSN is the MySQL connection of the IMDb database
	ImdbDatabaseDSN string `comment:"MySQL/MariaDB connection of the IMDb database (for database_type 'mysql'): user:password@tcp(host:3306)/database. Use a database of its own" displayname:"IMDb Database Connection" longcomment:"MySQL/MariaDB connection of the IMDb database, used when database_type is 'mysql'. Use a database of its own (not the one of database_dsn): the IMDb import replaces its tables.\nFormat: user:password@tcp(host:3306)/database\nExample: gmd:secret@tcp(192.168.1.10:3306)/gmd_imdb" toml:"imdb_database_dsn"`

	// MaxDatabaseBackups defines the maximum number of database backups to retain
	MaxDatabaseBackups int `comment:"Maximum number of database backup files to keep before deleting old ones.\nAutomatic backups are created" displayname:"Maximum Database Backups" longcomment:"Maximum number of database backup files to keep before deleting old ones.\nAutomatic backups are created during maintenance and configuration changes.\nOlder backups beyond this limit are automatically deleted.\nSet to 0 to completely disable database backups (not recommended).\nHigher values preserve more backup history but use more disk space.\nRecommended range: 3-10 backups\nDefault: 0 (backups disabled)" toml:"max_database_backups"`

	// DatabaseBackupStopTasks specifies whether to stop background tasks during database backups
	DatabaseBackupStopTasks bool `comment:"Pause all background tasks and schedulers during database backup operations.\nWhen true, searches, scans, and scheduled" displayname:"Stop Tasks During Backup" longcomment:"Pause all background tasks and schedulers during database backup operations.\nWhen true, searches, scans, and scheduled tasks are suspended during backups.\nThis ensures database consistency but temporarily halts all operations.\nWhen false, tasks continue running during backups (may cause inconsistencies).\nRecommended: true for data integrity, false for minimal downtime.\nDefault: false" toml:"database_backup_stop_tasks"`
}

// MetadataSources are the [general] settings of where movie, series and music metadata and alternate titles come from, in which order.
type MetadataSources struct {
	// CertificationCountry is the country whose age ratings movies and series get
	CertificationCountry string `comment:"Country whose age ratings (certifications) movies and series get, as a two-letter code: DE (FSK), US (MPAA, TV), GB (BBFC), FR, AT, CH, ...\nDefault: US" displayname:"Age Rating Country" longcomment:"Movies and series get the age rating of this country from TMDb (a TMDb API key is needed); when it has none, the US rating is used. The rating limits what accounts with an age limit (user management) see.\nThe ratings are fetched in the background a few hundred at a time (job FillAgeRatings, every 6 hours) and with each metadata refresh.\nExample: 'DE'. Default: US" toml:"certification_country"`
	// AgeLimitShowUnrated lets accounts with an age limit see titles without a known rating
	AgeLimitShowUnrated bool `comment:"Accounts with an age limit also see movies and series without a known age rating.\nDefault: false (hidden)" displayname:"Age Limit: Show Unrated" longcomment:"An account with an age limit (user management) sees movies and series up to that age. Titles whose rating isn't known yet (not fetched yet, or TMDb has none for the country or the US) are hidden from it unless this is on.\nDefault: false" toml:"age_limit_show_unrated"`

	// MovieMetaSourceImdb defines whether to scan IMDB for movie metadata - default: false
	MovieMetaSourceImdb bool `comment:"Use IMDb (the local IMDb database) for movies: identifying them by title and their details." displayname:"Movie IMDB Metadata" longcomment:"Use IMDb for movies: the local IMDb database (see [imdbindexer]) gives titles, years, ratings and runtimes; no plot.\nTurns the source on for both uses: identifying a movie by its title (RSS and file names, movie_rss_meta_source_priority / movie_parse_meta_source_priority) and fetching its details in movie_meta_source_priority order. A source in a priority list whose switch is off is skipped.\nDefault: false when missing in the file; a new configuration has true." toml:"movie_meta_source_imdb"`

	// MovieMetaSourceTmdb defines whether to scan TMDb for movie metadata - default: false
	MovieMetaSourceTmdb bool `comment:"Use TMDb for movies: identifying them by title and their details." displayname:"Movie TMDb Metadata" longcomment:"Use The Movie Database for movies: overview, genres, posters and backdrops, release dates, collections. Needs themoviedb_apikey.\nTurns the source on for both uses: identifying a movie by its title (RSS and file names, movie_rss_meta_source_priority / movie_parse_meta_source_priority) and fetching its details in movie_meta_source_priority order. A source in a priority list whose switch is off is skipped.\nDefault: false when missing in the file; a new configuration has true (needs its API key where it has one)." toml:"movie_meta_source_tmdb"`

	// MovieMetaSourceOmdb defines whether to scan OMDB for movie metadata - default: false
	MovieMetaSourceOmdb bool `comment:"Use OMDb for movies: identifying them by title and their details." displayname:"Movie OMDb Metadata" longcomment:"Use the Open Movie Database for movies: plot, ratings and basic details. Needs omdb_apikey.\nTurns the source on for both uses: identifying a movie by its title (RSS and file names, movie_rss_meta_source_priority / movie_parse_meta_source_priority) and fetching its details in movie_meta_source_priority order. A source in a priority list whose switch is off is skipped.\nDefault: false" toml:"movie_meta_source_omdb"`

	// MovieMetaSourceTrakt defines whether to scan Trakt for movie metadata - default: false
	MovieMetaSourceTrakt bool `comment:"Use Trakt for movie details." displayname:"Movie Trakt Metadata" longcomment:"Use Trakt for movie details (overview, ratings, IDs) in movie_meta_source_priority order. Needs trakt_client_id. Trakt is not used to identify movies by title.\nA source in movie_meta_source_priority whose switch is off is skipped.\nDefault: false" toml:"movie_meta_source_trakt"`

	// MovieMetaSourcePlex defines whether to use the Plex server as a movie metadata source - default: false
	MovieMetaSourcePlex bool `comment:"Enable your Plex server as a metadata source for movies.\nFills empty fields of movies Plex has, matched by IMDB/TMDb ID" displayname:"Movie Plex Metadata" longcomment:"Enable your Plex server (plex_server_url, plex_token) as a metadata source for movies.\nOnly movies in your Plex libraries are found, matched by IMDB or TMDb ID.\nPlex answers in its library language, which helps when other sources lack a translation.\nAdd 'plex' to movie_meta_source_priority to set its position; it is skipped while this is off.\nDefault: false" toml:"movie_meta_source_plex"`

	// MovieMetaSourceJellyfin defines whether to use the Jellyfin server as a movie metadata source - default: false
	MovieMetaSourceJellyfin bool `comment:"Enable your Jellyfin server as a metadata source for movies.\nFills empty fields of movies Jellyfin has, matched by IMDB/TMDb ID" displayname:"Movie Jellyfin Metadata" longcomment:"Enable your Jellyfin server (jellyfin_server_url, jellyfin_token) as a metadata source for movies.\nOnly movies in your Jellyfin libraries are found, matched by IMDB or TMDb ID.\nAdd 'jellyfin' to movie_meta_source_priority to set its position; it is skipped while this is off.\nDefault: false" toml:"movie_meta_source_jellyfin"`

	// MovieAlternateTitleMetaSourceImdb defines whether to scan IMDB for alternate movie titles - default: false
	MovieAlternateTitleMetaSourceImdb bool `comment:"Fetch alternate movie titles from IMDB to improve search results.\nWhen true, foreign language titles and alternate names are retrieved" displayname:"Movie IMDB Alternate Titles" longcomment:"Fetch alternate movie titles from IMDB to improve search results.\nWhen true, foreign language titles and alternate names are retrieved from IMDB.\nHelps find releases with different naming conventions or translations.\nRequires movie_meta_source_imdb to be enabled.\nDefault: false when missing in the file; a new configuration has true." toml:"movie_alternate_title_meta_source_imdb"`

	// MovieAlternateTitleMetaSourceTmdb defines whether to scan TMDb for alternate movie titles - default: false
	MovieAlternateTitleMetaSourceTmdb bool `comment:"Fetch alternate movie titles from TMDb to improve search results.\nWhen true, international titles and alternate names are retrieved" displayname:"Movie TMDb Alternate Titles" longcomment:"Fetch alternate movie titles from TMDb to improve search results.\nWhen true, international titles and alternate names are retrieved from TMDb.\nImproves matching of releases with regional or translated titles.\nRequires movie_meta_source_tmdb to be enabled.\nDefault: false when missing in the file; a new configuration has true (needs its API key where it has one)." toml:"movie_alternate_title_meta_source_tmdb"`

	// MovieAlternateTitleMetaSourceTrakt defines whether to scan Trakt for alternate movie titles - default: false
	MovieAlternateTitleMetaSourceTrakt bool `comment:"Fetch alternate movie titles from Trakt to improve search results.\nWhen true, alternative titles and aliases are retrieved" displayname:"Movie Trakt Alternate Titles" longcomment:"Fetch alternate movie titles from Trakt to improve search results.\nWhen true, alternative titles and aliases are retrieved from Trakt API.\nProvides community-contributed title variations for better matching.\nRequires movie_meta_source_trakt to be enabled.\nDefault: false" toml:"movie_alternate_title_meta_source_trakt"`

	// SerieAlternateTitleMetaSourceImdb defines whether to scan IMDB for alternate series titles - default: false
	SerieAlternateTitleMetaSourceImdb bool `comment:"Fetch alternate TV series titles from IMDB to improve search results.\nWhen true, foreign language titles and alternate names are retrieved" displayname:"Series IMDB Alternate Titles" longcomment:"Fetch alternate TV series titles from IMDB to improve search results.\nWhen true, foreign language titles and alternate names are retrieved from IMDB.\nHelps find releases with different naming conventions or translations.\nRequires IMDB database setup and appropriate series metadata source.\nDefault: false when missing in the file; a new configuration has true." toml:"serie_alternate_title_meta_source_imdb"`

	// SerieAlternateTitleMetaSourceTrakt defines whether to scan Trakt for alternate series titles - default: false
	SerieAlternateTitleMetaSourceTrakt bool `comment:"Fetch alternate TV series titles from Trakt to improve search results.\nWhen true, alternative titles and aliases are retrieved" displayname:"Series Trakt Alternate Titles" longcomment:"Fetch alternate TV series titles from Trakt to improve search results.\nWhen true, alternative titles and aliases are retrieved from Trakt API.\nProvides community-contributed title variations for better matching.\nRequires serie_meta_source_trakt to be enabled.\nDefault: false" toml:"serie_alternate_title_meta_source_trakt"`

	// MovieMetaSourcePriority defines priority order to scan metadata providers for movies - overrides individual settings
	MovieMetaSourcePriority []string `comment:"Priority order for movie metadata providers.\nWhen specified, this overrides individual movie_meta_source_* settings" displayname:"Movie Metadata Source Priority" longcomment:"Priority order for movie metadata providers.\nList providers in order of preference: first is tried first; on a refresh only the first may overwrite stored fields, later ones fill gaps.\nAvailable options: 'imdb', 'tmdb', 'omdb', 'trakt', 'plex', 'jellyfin'\n'plex' and 'jellyfin' are skipped unless movie_meta_source_plex / movie_meta_source_jellyfin is on.\nExample: ['tmdb', 'imdb', 'omdb', 'plex']\nDefault: imdb, tmdb, omdb, trakt" multiline:"true" toml:"movie_meta_source_priority"`

	// MovieRSSMetaSourcePriority defines priority order to scan metadata providers for movie RSS - overrides individual settings
	MovieRSSMetaSourcePriority []string `comment:"Order of the sources that identify a movie from RSS releases by its title.\nEmpty: imdb, tmdb, omdb" displayname:"Movie RSS Metadata Priority" longcomment:"Order of the sources that identify a movie (find its IMDb ID) from RSS releases by title and year; the first that finds it wins.\nAvailable: imdb, tmdb, omdb. Each also needs its movie_meta_source_* switch: a source whose switch is off is skipped.\nExample: ['tmdb', 'imdb']\nEmpty: imdb, tmdb, omdb" multiline:"true" toml:"movie_rss_meta_source_priority"`

	// MovieParseMetaSourcePriority defines priority order to scan metadata providers for movie file parsing - overrides individual settings
	MovieParseMetaSourcePriority []string `comment:"Order of the sources that identify a movie from file names by its title.\nEmpty: imdb, tmdb, omdb" displayname:"Movie Parse Metadata Priority" longcomment:"Order of the sources that identify a movie (find its IMDb ID) from file names by title and year; the first that finds it wins.\nAvailable: imdb, tmdb, omdb. Each also needs its movie_meta_source_* switch: a source whose switch is off is skipped.\nExample: ['tmdb', 'imdb']\nEmpty: imdb, tmdb, omdb" multiline:"true" toml:"movie_parse_meta_source_priority"`

	// SerieMetaSourceTmdb defines whether to scan TMDb for series metadata - default: false
	SerieMetaSourceTmdb bool `comment:"Enable The Movie Database (TMDb) as a metadata source for TV series.\nWhen true, series information" displayname:"Series TMDb Metadata" longcomment:"Enable The Movie Database (TMDb) as a metadata source for TV series.\nWhen true, series information will be fetched from TMDb API.\nRequires themoviedb_apikey to be configured.\nProvides high-quality series metadata with posters and episode information.\nDefault: false when missing in the file; a new configuration has true (needs its API key where it has one)." toml:"serie_meta_source_tmdb"`

	// SerieMetaSourceTrakt defines whether to scan Trakt for series metadata - default: false
	SerieMetaSourceTrakt bool `comment:"Enable Trakt as a metadata source for TV series.\nWhen true, series information will be fetched" displayname:"Series Trakt Metadata" longcomment:"Enable Trakt as a metadata source for TV series.\nWhen true, series information will be fetched from Trakt API.\nRequires Trakt authentication (client ID/secret) to be configured.\nProvides user ratings, watch statistics, and social features for series.\nDefault: false" toml:"serie_meta_source_trakt"`

	// SerieMetaSourcePlex defines whether to use the Plex server as a series metadata source - default: false
	SerieMetaSourcePlex bool `comment:"Enable your Plex server as a metadata source for TV series and episodes.\nFills empty fields of series Plex has, matched by TVDB/IMDB/TMDb ID" displayname:"Series Plex Metadata" longcomment:"Enable your Plex server (plex_server_url, plex_token) as a metadata source for TV series and their episodes.\nOnly series in your Plex libraries are found, matched by TVDB, IMDB or TMDb ID.\nEpisode titles, plots and air dates fill gaps the other sources leave, e.g. plots in your library language.\nAdd 'plex' to serie_meta_source_priority to set its position; it is skipped while this is off.\nDefault: false" toml:"serie_meta_source_plex"`

	// SerieMetaSourceJellyfin defines whether to use the Jellyfin server as a series metadata source - default: false
	SerieMetaSourceJellyfin bool `comment:"Enable your Jellyfin server as a metadata source for TV series and episodes.\nFills empty fields of series Jellyfin has, matched by TVDB/IMDB/TMDb ID" displayname:"Series Jellyfin Metadata" longcomment:"Enable your Jellyfin server (jellyfin_server_url, jellyfin_token) as a metadata source for TV series and their episodes.\nOnly series in your Jellyfin libraries are found, matched by TVDB, IMDB or TMDb ID.\nAdd 'jellyfin' to serie_meta_source_priority to set its position; it is skipped while this is off.\nDefault: false" toml:"serie_meta_source_jellyfin"`

	// SerieMetaSourcePriority defines the order of the series metadata sources
	SerieMetaSourcePriority []string `comment:"Priority order for TV series metadata providers.\nThe first source that answers may overwrite on refresh; later ones only fill gaps" displayname:"Series Metadata Source Priority" longcomment:"Priority order for TV series metadata providers.\nAvailable: tvdb, tvmaze, tmdb, trakt, plex, jellyfin\nThe first source that delivers data may overwrite stored fields on a refresh; every later source only fills empty fields.\ntmdb, trakt, plex and jellyfin also need their serie_meta_source_* switch.\nEpisodes are listed by TVDB when it is in the list; trakt, plex and jellyfin then fill missing episodes and episode fields in this order (tvmaze and tmdb don't add episodes).\nDefault: tvdb, tvmaze, tmdb, trakt (the order before this setting existed)" multiline:"true" toml:"serie_meta_source_priority"`

	// MusicMetaSourcePriority controls which music metadata providers are active and in what order.
	// An empty list enables all providers in the default order: musicbrainz → acoustid → lastfm → discogs → deezer.
	// To disable a provider, omit it from the list.
	// Note: removing 'musicbrainz' severely limits matching — it is the track-listing source
	// for candidates not yet fully populated in the database.
	MusicMetaSourcePriority []string `comment:"Active music metadata providers in priority order.\nEmpty = all available providers in default order (musicbrainz → acoustid → lastfm → discogs → deezer → theaudiodb → itunes).\nTo disable a provider, omit it from the list." displayname:"Music Metadata Source Priority" longcomment:"Controls which music metadata providers are active and the order they are tried.\nEmpty list (default): all available providers are used in the default order:\n  musicbrainz → acoustid → lastfm → discogs → deezer → theaudiodb → itunes\nTo disable a provider, simply omit it:\n  ['musicbrainz', 'lastfm', 'discogs'] - skip AcoustID fingerprinting\n  ['musicbrainz', 'discogs'] - skip both AcoustID and Last.fm\nNote: 'acoustid' and 'lastfm' also require their API keys to be configured.\nWarning: removing 'musicbrainz' from the list will break track-listing lookups\nfor albums not yet fully populated in the local database.\nA change applies when the general settings are saved (or config.toml is reloaded)." multiline:"true" toml:"music_meta_source_priority"`

	// MusicMetaSourcePenalties adds a fixed distance penalty for candidates from specific
	// metadata providers. Keys are provider names (e.g. "discogs", "lastfm"), values are
	// penalty amounts added to albumDistanceWithTracks before recommendation is evaluated.
	// A positive value makes a provider's candidates harder to match; use 0.0 to disable.
	// Example: {"discogs": 0.1} adds 0.10 to every Discogs candidate's distance score.
	MusicMetaSourcePenalties map[string]float64 `comment:"Distance penalty added to candidates from specific metadata providers.\nKeys are provider names (e.g. 'discogs', 'lastfm'), values are the extra distance.\nPositive value = harder to match." displayname:"Music Metadata Source Penalties" toml:"music_meta_source_penalties"`

	// AudiobookMetaSourcePriority are the audiobook sources besides Audible
	// and the order their descriptions are preferred in.
	AudiobookMetaSourcePriority []string `comment:"Audiobook metadata sources besides Audible, and which description wins: audible, audnex, openlibrary.\nEmpty: audible, audnex, openlibrary" displayname:"Audiobook Metadata Sources" longcomment:"Audible always identifies an audiobook (by its ASIN, in the group's audible_region) and gives its title, authors, narrators, series and runtime. This list says which other sources are used and in which order their description is preferred:\n- audible: the description of Audible's own lookup.\n- audnex: Audnexus, the chapter list (replace_embedded_chapters, matching by chapters), the publisher, language and genres, and its description. Left out: no Audnexus requests, no chapter lists.\n- openlibrary: the description of the matching Open Library book (searched by title and author; only a close match counts), for books whose Audible text is short or missing.\nThe description is taken from the first source in the list that has one (Audnex and Open Library are only asked when the sources before them had none; when none has one, Audible's is kept); the other fields from Audible first, the sources then fill gaps.\nExamples: ['openlibrary', 'audible', 'audnex'] prefers Open Library's description; ['audible'] uses Audible alone.\nA change applies when the general settings are saved.\nEmpty: audible, audnex, openlibrary (Audible's description first, as before the setting existed)" multiline:"true" toml:"audiobook_meta_source_priority"`
}

// ProviderKeys are the [general] settings of the accounts at the metadata providers: API keys, tokens, Trakt app.
type ProviderKeys struct {
	// OmdbAPIKey is the API key for OMDB - get one at https://www.omdbapi.com/apikey.aspx
	OmdbAPIKey string `comment:"API key for OMDb (Open Movie Database) service.\nRequired for enhanced movie metadata, ratings, and poster information" displayname:"OMDb API Key" longcomment:"API key for OMDb (Open Movie Database) service.\nRequired for enhanced movie metadata, ratings, and poster information.\nGet a free API key at: https://www.omdbapi.com/apikey.aspx\nLeave empty if you don't want OMDb integration.\nExample: 'a1b2c3d4'" toml:"omdb_apikey"`

	// ThePornDBAPIKey is the API token of ThePornDB - get one at https://theporndb.net (API Tokens)
	ThePornDBAPIKey string `comment:"API token for ThePornDB.\nUsed by series with source='theporndb'" displayname:"ThePornDB API Token" longcomment:"API token for ThePornDB (theporndb.net).\nUsed only by series whose source is 'theporndb': their episodes are the scenes of a ThePornDB site.\nCreate a free account and a token on its API Tokens page.\nLeave empty if you don't use ThePornDB.\nExample: 'AbCdEf123...'" toml:"theporndb_apikey"`

	// TheMovieDBApiKey defines API key for TMDb - get from: https://www.themoviedb.org/settings/api
	TheMovieDBApiKey string `comment:"API Read Access Token or API Key for The Movie Database (TMDb).\nThe token is needed to sync TMDB lists (list_sync)" displayname:"TMDb API Key" longcomment:"Credential for The Movie Database (TMDb): posters, plot, cast, popular and discover lists, etc.\nBoth credentials of https://www.themoviedb.org/settings/api work: the API Read Access Token (the long 'eyJ...' one) or the short API Key.\nSyncing TMDB lists (list_sync, TMDB login) needs the API Read Access Token.\nLeave empty if you don't want TMDb integration.\nExample: 'a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6' or 'eyJhbGciOiJIUzI1NiJ9...'" toml:"themoviedb_apikey"`

	// SpotifyClientID and SpotifyClientSecret are an app's client
	// credentials for the Spotify catalog of External Sites.
	SpotifyClientID string `comment:"Client ID of a Spotify app (developer.spotify.com) for searching Spotify in External Sites" displayname:"Spotify Client ID" longcomment:"Client ID of an app from developer.spotify.com/dashboard, for [[sites]] with metadata 'spotify' (search only: titles, artists, albums, covers; audio comes from audio_search).\nDefault: empty" toml:"spotify_client_id"`

	SpotifyClientSecret string `comment:"Client secret of that Spotify app" displayname:"Spotify Client Secret" longcomment:"Client secret of the Spotify app of spotify_client_id.\nDefault: empty" toml:"spotify_client_secret"`

	// TraktClientID defines client ID for Trakt - get from: https://trakt.tv/oauth/applications/new
	TraktClientID string `comment:"Client ID for Trakt API integration.\nRequired for Trakt features like list syncing and user ratings.\nNote: Trakt currently requires a paid account (Trakt VIP) for API access." displayname:"Trakt Client ID" longcomment:"Client ID for Trakt API integration.\nRequired for Trakt features like list syncing and user ratings.\nNote: Trakt currently requires a paid account (Trakt VIP) for API access.\nCreate an application at: https://trakt.tv/oauth/applications/new\nUse 'http://localhost:9090' as the redirect URI.\nLeave empty if you don't want Trakt integration.\nExample: 'a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0'" toml:"trakt_client_id"`

	// TraktClientSecret defines client secret for Trakt application
	TraktClientSecret string `comment:"Client secret for your Trakt application.\nThis is the secret key paired with your Trakt client" displayname:"Trakt Client Secret" longcomment:"Client secret for your Trakt application.\nThis is the secret key paired with your Trakt client ID.\nFound in your application settings on Trakt after creating the application.\nKeep this secret and do not share it publicly.\nRequired if using Trakt integration.\nExample: 'z9y8x7w6v5u4t3s2r1q0p9o8n7m6l5k4j3i2h1g0'" toml:"trakt_client_secret"`

	TraktRedirectUrl string `comment:"Redirect Url for your Trakt application.\nThis is the Redirect Url paired with your Trakt client" displayname:"Trakt Redirect Url" longcomment:"Redirect Url for your Trakt application.\nThis is the Redirect Url paired with your Trakt client ID.\nFound in your application settings on Trakt after creating the application.\nRequired if using Trakt integration.\nExample: 'http://localhost:9090/'" toml:"trakt_redirect_url"`

	// GoodreadsAPIKey is the API key for Goodreads (deprecated but still partially functional)
	GoodreadsAPIKey string `comment:"API key for Goodreads book metadata service.\nNote: Goodreads API is deprecated but some endpoints still work" displayname:"Goodreads API Key" longcomment:"API key for Goodreads book metadata service.\nNote: Goodreads API is deprecated but some endpoints still function.\nGet a key at: https://www.goodreads.com/api/keys\nProvides book metadata, ratings, and reviews.\nRequired for Goodreads provider integration.\nLeave empty to disable Goodreads integration." toml:"goodreads_apikey"`

	// DiscogsToken is the personal access token for Discogs API
	DiscogsToken string `comment:"Personal access token for Discogs music database API.\nProvides higher rate limits than unauthenticated access" displayname:"Discogs Personal Access Token" longcomment:"Personal access token for Discogs music database API.\nProvides higher rate limits (60/min vs 25/min) than unauthenticated access.\nGenerate at: https://www.discogs.com/settings/developers\nUsed for music release metadata, artist info, and catalog lookups.\nOptional: Discogs works without authentication but with lower limits." toml:"discogs_token"`

	// AcoustIDAPIKey is the API key for AcoustID audio fingerprint lookups
	AcoustIDAPIKey string `comment:"API key for AcoustID audio fingerprint identification service.\nRequired for identifying music by audio fingerprint" displayname:"AcoustID API Key" longcomment:"API key for AcoustID audio fingerprint identification service.\nRequired for identifying music files by their audio fingerprint.\nRegister at: https://acoustid.org/api-key\nWorks with chromaprint/fpcalc to match unknown audio files.\nRequired for AcoustID provider integration.\nLeave empty to disable fingerprint-based identification." toml:"acoustid_apikey"`

	// LastFMAPIKey is the API key for Last.fm - get one at https://www.last.fm/api/account/create
	LastFMAPIKey string `comment:"API key for Last.fm music metadata and chart service.\nRequired for chart.getTopArtists, artist.getInfo, album.getInfo, and similar endpoints" displayname:"Last.fm API Key" longcomment:"API key for Last.fm music metadata and chart service.\nRequired for all Last.fm API calls including:\n- chart.getTopArtists / chart.getTopTracks (global charts)\n- geo.getTopArtists (charts by country)\n- tag.getTopAlbums (charts by genre)\n- artist.getInfo / album.getInfo (metadata lookups)\n- artist.search / album.search\nGet a api key at: https://www.last.fm/api/account/create - Pro Subscription required\nLeave empty to disable Last.fm integration." toml:"lastfm_apikey"`

	// TheAudioDBAPIKey defines the API key for TheAudioDB - defaults to the free public key "2"
	TheAudioDBAPIKey string `comment:"API key for TheAudioDB. Leave empty to use the free public key (key 123).\nA paid key unlocks higher-resolution artwork and additional endpoints." displayname:"TheAudioDB API Key" toml:"theaudiodb_api_key"`

	// OpenSubtitlesAPIKey enables subtitle downloads from OpenSubtitles.com
	OpenSubtitlesAPIKey string `comment:"API key of OpenSubtitles.com for subtitle downloads (subtitle_languages of a media group)" displayname:"OpenSubtitles API Key" longcomment:"API key of an OpenSubtitles.com consumer (opensubtitles.com > Profile > API consumers).\nWith it, movies and episodes of media groups with subtitle_languages get missing subtitles after import.\nWithout a login 5 downloads per day are allowed." toml:"opensubtitles_api_key"`

	// OpenSubtitlesUser is the OpenSubtitles.com account for more downloads
	OpenSubtitlesUser string `comment:"OpenSubtitles.com user name (optional: more downloads per day)" displayname:"OpenSubtitles User" toml:"opensubtitles_user"`

	// OpenSubtitlesPassword is the password of OpenSubtitlesUser
	OpenSubtitlesPassword string `comment:"OpenSubtitles.com password" displayname:"OpenSubtitles Password" toml:"opensubtitles_password"`
}

// ProviderLimits are the [general] settings of how the providers are called: rate limits, timeouts, TLS checks.
type ProviderLimits struct {
	// DisableSwagger defines whether to disable Swagger API docs - default: false
	// DisableSwagger bool `toml:"disable_swagger"              displayname:"Disable API Documentation"      comment:"Disable automatic Swagger API documentation generation.\nWhen true, the Swagger UI and API docs are not generated or served"                  longcomment:"Disable automatic Swagger API documentation generation.\nWhen true, the Swagger UI and API docs are not generated or served.\nThis can slightly improve startup time and reduce memory usage.\nUseful in production environments where API docs are not needed.\nWhen false, API documentation is available at /swagger endpoint.\nDefault: false (Swagger enabled)"`
	// TraktLimiterSeconds defines seconds limit for Trakt API calls - default: 1
	TraktLimiterSeconds uint8 `comment:"Time window in seconds for Trakt API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Trakt Rate Limit Seconds" longcomment:"Time window in seconds for Trakt API rate limiting.\nDefines the time period over which API call limits are applied.\nWorks together with trakt_limiter_calls to prevent API rate limit violations.\nTrakt's API limits change, so adjust based on current Trakt documentation.\nLower values provide more granular rate limiting control.\nDefault: 1 (one second time window)" toml:"trakt_limiter_seconds"`

	// TraktLimiterCalls defines calls limit for Trakt API in defined seconds - default: 1
	TraktLimiterCalls int `comment:"Maximum number of API calls allowed to Trakt within the defined time window.\nWorks with trakt_limiter_seconds" displayname:"Trakt Calls Per Window" longcomment:"Maximum number of API calls allowed to Trakt within the defined time window.\nWorks with trakt_limiter_seconds to enforce rate limiting.\nIf you exceed this limit, requests will be delayed to comply with limits.\nCheck Trakt's current API documentation for their actual rate limits.\nConservative values prevent API key suspension due to rate limit violations.\nDefault: 1 (one call per time window)" toml:"trakt_limiter_calls"`

	// TvdbLimiterSeconds defines seconds limit for TVDB API calls - default: 1
	TvdbLimiterSeconds uint8 `comment:"Time window in seconds for TVDB API rate limiting.\nDefines the time period over which TVDB" displayname:"TVDB Rate Limit Seconds" longcomment:"Time window in seconds for TVDB API rate limiting.\nDefines the time period over which TVDB API call limits are applied.\nWorks together with tvdb_limiter_calls to prevent API rate limit violations.\nTVDB's API has specific rate limits that change over time.\nAdjust based on current TVDB API documentation and your subscription level.\nDefault: 1 (one second time window)" toml:"tvdb_limiter_seconds"`

	// TvdbLimiterCalls defines calls limit for TVDB API in defined seconds - default: 1
	TvdbLimiterCalls int `comment:"Maximum number of API calls allowed to TVDB within the defined time window.\nWorks with tvdb_limiter_seconds" displayname:"TVDB Calls Per Window" longcomment:"Maximum number of API calls allowed to TVDB within the defined time window.\nWorks with tvdb_limiter_seconds to enforce rate limiting.\nTVDB has different rate limits for free vs paid subscriptions.\nExceeding limits may result in temporary API access suspension.\nCheck your TVDB subscription level and current API documentation.\nDefault: 1 (one call per time window)" toml:"tvdb_limiter_calls"`

	// TmdbLimiterSeconds defines seconds limit for TMDb API calls - default: 1
	TmdbLimiterSeconds uint8 `comment:"Time window in seconds for TMDb API rate limiting.\nDefines the time period over which TMDb" displayname:"TMDb Rate Limit Seconds" longcomment:"Time window in seconds for TMDb API rate limiting.\nDefines the time period over which TMDb API call limits are applied.\nWorks together with tmdb_limiter_calls to prevent API rate limit violations.\nTMDb has generous rate limits but they can change based on usage patterns.\nAdjust based on current TMDb API documentation and your usage needs.\nDefault: 1 (one second time window)" toml:"tmdb_limiter_seconds"`

	// TmdbLimiterCalls defines calls limit for TMDb API in defined seconds - default: 1
	TmdbLimiterCalls int `comment:"Maximum number of API calls allowed to TMDb within the defined time window.\nWorks with tmdb_limiter_seconds" displayname:"TMDb Calls Per Window" longcomment:"Maximum number of API calls allowed to TMDb within the defined time window.\nWorks with tmdb_limiter_seconds to enforce rate limiting.\nTMDb typically allows 40 requests per 10 seconds for free accounts.\nExceeding limits may result in temporary API throttling or blocks.\nAdjust based on your TMDb API key limits and usage requirements.\nDefault: 1 (one call per time window)" toml:"tmdb_limiter_calls"`

	// OmdbLimiterSeconds defines seconds limit for OMDb API calls - default: 1
	OmdbLimiterSeconds uint8 `comment:"Time window in seconds for OMDb API rate limiting.\nDefines the time period over which OMDb" displayname:"OMDb Rate Limit Seconds" longcomment:"Time window in seconds for OMDb API rate limiting.\nDefines the time period over which OMDb API call limits are applied.\nWorks together with omdb_limiter_calls to prevent API rate limit violations.\nOMDb has strict rate limits that vary by subscription tier.\nFree tier typically allows 1000 calls per day with rate restrictions.\nDefault: 1 (one second time window)" toml:"omdb_limiter_seconds"`

	// OmdbLimiterCalls defines calls limit for OMDb API in defined seconds - default: 1
	OmdbLimiterCalls int `comment:"Maximum number of API calls allowed to OMDb within the defined time window.\nWorks with omdb_limiter_seconds" displayname:"OMDb Calls Per Window" longcomment:"Maximum number of API calls allowed to OMDb within the defined time window.\nWorks with omdb_limiter_seconds to enforce rate limiting.\nOMDb free tier allows 1000 calls/day, paid tiers have higher limits.\nExceeding daily limits results in API key suspension until reset.\nConservative rate limiting prevents accidental limit violations.\nDefault: 1 (one call per time window)" toml:"omdb_limiter_calls"`

	// TvmazeLimiterSeconds defines seconds limit for TVmaze API calls - default: 1
	TvmazeLimiterSeconds uint8 `comment:"Time window in seconds for TVmaze API rate limiting.\nDefines the time period over which TVmaze" displayname:"TVmaze Rate Limit Seconds" longcomment:"Time window in seconds for TVmaze API rate limiting.\nDefines the time period over which TVmaze API call limits are applied.\nWorks together with tvmaze_limiter_calls to prevent API rate limit violations.\nTVmaze has no API key requirement but enforces reasonable rate limits.\nBe respectful with request frequency to maintain good API citizenship.\nDefault: 1 (one second time window)" toml:"tvmaze_limiter_seconds"`

	// TvmazeLimiterCalls defines calls limit for TVmaze API in defined seconds - default: 1
	TvmazeLimiterCalls int `comment:"Maximum number of API calls allowed to TVmaze within the defined time window.\nWorks with tvmaze_limiter_seconds" displayname:"TVmaze Calls Per Window" longcomment:"Maximum number of API calls allowed to TVmaze within the defined time window.\nWorks with tvmaze_limiter_seconds to enforce rate limiting.\nTVmaze doesn't publish official rate limits but prefers reasonable usage.\nTypical usage should stay well under their informal limits.\nConservative rate limiting ensures continued access to their free API.\nDefault: 1 (one call per time window)" toml:"tvmaze_limiter_calls"`

	// TheMovieDBDisableTLSVerify disables TLS certificate verification for TheMovieDB API requests
	// Setting this to true may increase performance but reduces security
	TheMovieDBDisableTLSVerify bool `comment:"Disable SSL/TLS certificate verification for TMDb API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay" displayname:"TMDb Disable SSL Verification" longcomment:"Disable SSL/TLS certificate verification for TMDb API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay slightly improve performance but significantly reduces security.\nOnly enable if you have certificate issues and understand the risks.\nLeaves connections vulnerable to man-in-the-middle attacks.\nDefault: false (secure connections with certificate verification)" toml:"tmdb_disable_tls_verify"`

	// TraktDisableTLSVerify disables TLS certificate verification for Trakt API requests
	// Setting this to true may increase performance but reduces security
	TraktDisableTLSVerify bool `comment:"Disable SSL/TLS certificate verification for Trakt API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay" displayname:"Trakt Disable SSL Verification" longcomment:"Disable SSL/TLS certificate verification for Trakt API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay slightly improve performance but significantly reduces security.\nOnly enable if you have certificate issues and understand the risks.\nLeaves OAuth token exchange vulnerable to interception.\nDefault: false (secure connections with certificate verification)" toml:"trakt_disable_tls_verify"`

	// OmdbDisableTLSVerify disables TLS certificate verification for OMDb API requests
	// Setting this to true may increase performance but reduces security
	OmdbDisableTLSVerify bool `comment:"Disable SSL/TLS certificate verification for OMDb API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay" displayname:"OMDb Disable SSL Verification" longcomment:"Disable SSL/TLS certificate verification for OMDb API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay slightly improve performance but significantly reduces security.\nOnly enable if you have certificate issues and understand the risks.\nAPI keys could be intercepted through compromised connections.\nDefault: false (secure connections with certificate verification)" toml:"omdb_disable_tls_verify"`

	// TvdbDisableTLSVerify disables TLS certificate verification for TVDB API requests
	// Setting this to true may increase performance but reduces security
	TvdbDisableTLSVerify bool `comment:"Disable SSL/TLS certificate verification for TVDB API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay" displayname:"TVDB Disable SSL Verification" longcomment:"Disable SSL/TLS certificate verification for TVDB API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay slightly improve performance but significantly reduces security.\nOnly enable if you have certificate issues and understand the risks.\nAuthentication tokens could be compromised through insecure connections.\nDefault: false (secure connections with certificate verification)" toml:"tvdb_disable_tls_verify"`

	// TvmazeDisableTLSVerify disables TLS certificate verification for TVmaze API requests
	// Setting this to true may increase performance but reduces security
	TvmazeDisableTLSVerify bool `comment:"Disable SSL/TLS certificate verification for TVmaze API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay" displayname:"TVmaze Disable SSL Verification" longcomment:"Disable SSL/TLS certificate verification for TVmaze API requests.\nWhen true, SSL certificates are not validated (INSECURE).\nMay slightly improve performance but significantly reduces security.\nOnly enable if you have certificate issues and understand the risks.\nAPI requests could be intercepted through compromised connections.\nDefault: false (secure connections with certificate verification)" toml:"tvmaze_disable_tls_verify"`

	// DisableVariableCleanup specifies whether to disable cleanup of variables after use
	// This may reduce RAM usage but variables will persist
	// Default is false
	// DisableVariableCleanup bool `toml:"disable_variable_cleanup" displayname:"Disable Variable Cleanup"       comment:"Disable automatic cleanup of variables after use to potentially reduce RAM usage.\nWhen true, variables remain" longcomment:"Disable automatic cleanup of variables after use to potentially reduce RAM usage.\nWhen true, variables remain in memory longer, possibly reducing allocations.\nMay actually increase memory usage if variables accumulate over time.\nWhen false, variables are cleaned up promptly after use (recommended).\nThis is an experimental optimization that may or may not help performance.\nDefault: false (enable cleanup)"`
	// OmdbTimeoutSeconds defines the HTTP timeout in seconds for OMDb API calls
	// Default is 10 seconds
	OmdbTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for OMDb API calls.\nMaximum time to wait for OMDb API" displayname:"OMDb Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for OMDb API calls.\nMaximum time to wait for OMDb API responses before timing out.\nOMDb responses are typically fast but may vary based on server load.\nLonger timeouts accommodate network latency and server delays.\nShorter timeouts provide faster error detection but may cause false failures.\nTypical range: 5-30 seconds\nDefault: 10" toml:"omdb_timeout_seconds"`

	// TmdbTimeoutSeconds defines the HTTP timeout in seconds for TMDb API calls
	// Default is 10 seconds
	TmdbTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for TMDb API calls.\nMaximum time to wait for TMDb API" displayname:"TMDb Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for TMDb API calls.\nMaximum time to wait for TMDb API responses before timing out.\nTMDb generally has fast response times but may vary during peak usage.\nImage and artwork requests may take longer than metadata requests.\nBalance between patience for slow responses and quick error detection.\nTypical range: 5-30 seconds\nDefault: 10" toml:"tmdb_timeout_seconds"`

	// TvdbTimeoutSeconds defines the HTTP timeout in seconds for TVDB API calls
	// Default is 10 seconds
	TvdbTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for TVDB API calls.\nMaximum time to wait for TVDB API" displayname:"TVDB Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for TVDB API calls.\nMaximum time to wait for TVDB API responses before timing out.\nLonger timeouts are more forgiving of network issues but slower to fail.\nShorter timeouts fail faster but may miss responses on slow connections.\nBalance between responsiveness and reliability based on your connection.\nTypical range: 5-30 seconds\nDefault: 10" toml:"tvdb_timeout_seconds"`

	// TraktTimeoutSeconds defines the HTTP timeout in seconds for Trakt API calls
	// Default is 10 seconds
	TraktTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for Trakt API calls.\nMaximum time to wait for Trakt API" displayname:"Trakt Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for Trakt API calls.\nMaximum time to wait for Trakt API responses before timing out.\nTrakt OAuth operations may take longer than simple API calls.\nLonger timeouts accommodate OAuth flows and complex requests.\nShorter timeouts provide faster failure detection.\nTypical range: 5-30 seconds\nDefault: 10" toml:"trakt_timeout_seconds"`

	// TvmazeTimeoutSeconds defines the HTTP timeout in seconds for TVmaze API calls
	// Default is 10 seconds
	TvmazeTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for TVmaze API calls.\nMaximum time to wait for TVmaze API" displayname:"TVmaze Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for TVmaze API calls.\nMaximum time to wait for TVmaze API responses before timing out.\nTVmaze generally has fast response times and good reliability.\nLonger timeouts accommodate network latency and peak usage times.\nShorter timeouts provide faster error detection for failing requests.\nTypical range: 5-30 seconds\nDefault: 10" toml:"tvmaze_timeout_seconds"`

	// PlexLimiterSeconds defines seconds limit for Plex API calls - default: 1
	PlexLimiterSeconds uint8 `comment:"Time window in seconds for Plex API rate limiting.\nDefines the time period over which Plex API call limits are applied" displayname:"Plex Rate Limit Seconds" longcomment:"Time window in seconds for Plex API rate limiting.\nDefines the time period over which Plex API call limits are applied.\nWorks together with plex_limiter_calls to prevent API rate limit violations.\nPlex servers typically have generous rate limits but may vary by setup.\nLower values provide more granular rate limiting control.\nDefault: 1 (one second time window); 0 or unset also means 1" toml:"plex_limiter_seconds"`

	// PlexLimiterCalls defines calls limit for Plex API in defined seconds - default: 10
	PlexLimiterCalls int `comment:"Maximum number of API calls allowed to Plex within the defined time window.\nWorks with plex_limiter_seconds" displayname:"Plex Calls Per Window" longcomment:"Maximum number of API calls allowed to Plex within the defined time window.\nWorks with plex_limiter_seconds to enforce rate limiting.\nPlex servers typically handle many concurrent requests well.\nAdjust based on your Plex server's performance and network capacity.\nConservative values prevent overwhelming your Plex server.\nDefault: 10 (ten calls per time window); 0 or unset also means 10" toml:"plex_limiter_calls"`

	// PlexTimeoutSeconds defines the HTTP timeout in seconds for Plex API calls - default: 30
	PlexTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for Plex API calls.\nMaximum time to wait for Plex API" displayname:"Plex Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for Plex API calls.\nMaximum time to wait for Plex API responses before timing out.\nPlex servers may respond slower on older hardware or with large libraries.\nWatchlist operations typically complete quickly but vary by server load.\nBalance between patience for slow responses and quick error detection.\nTypical range: 10-60 seconds\nDefault: 30" toml:"plex_timeout_seconds"`

	// PlexDisableTLSVerify specifies whether to disable TLS certificate verification for Plex API calls - default: false
	PlexDisableTLSVerify bool `comment:"Disable TLS certificate verification for Plex API calls.\nWhen true, self-signed or invalid certificates are accepted" displayname:"Plex Disable TLS Verification" longcomment:"Disable TLS certificate verification for Plex API calls.\nWhen true, self-signed or invalid certificates are accepted.\nUseful for local Plex servers with self-signed certificates.\nSecurity risk: enables man-in-the-middle attacks.\nOnly enable for trusted local networks or development environments.\nDefault: false (verify certificates)" toml:"plex_disable_tls_verify"`

	// JellyfinLimiterSeconds defines seconds limit for Jellyfin API calls - default: 1
	JellyfinLimiterSeconds uint8 `comment:"Time window in seconds for Jellyfin API rate limiting.\nDefines the time period over which Jellyfin API call limits are applied" displayname:"Jellyfin Rate Limit Seconds" longcomment:"Time window in seconds for Jellyfin API rate limiting.\nDefines the time period over which Jellyfin API call limits are applied.\nWorks together with jellyfin_limiter_calls to prevent API rate limit violations.\nJellyfin servers typically have generous rate limits but may vary by setup.\nLower values provide more granular rate limiting control.\nDefault: 1 (one second time window); 0 or unset also means 1" toml:"jellyfin_limiter_seconds"`

	// JellyfinLimiterCalls defines calls limit for Jellyfin API in defined seconds - default: 10
	JellyfinLimiterCalls int `comment:"Maximum number of API calls allowed to Jellyfin within the defined time window.\nWorks with jellyfin_limiter_seconds" displayname:"Jellyfin Calls Per Window" longcomment:"Maximum number of API calls allowed to Jellyfin within the defined time window.\nWorks with jellyfin_limiter_seconds to enforce rate limiting.\nJellyfin servers typically handle many concurrent requests well.\nAdjust based on your Jellyfin server's performance and network capacity.\nConservative values prevent overwhelming your Jellyfin server.\nDefault: 10 (ten calls per time window); 0 or unset also means 10" toml:"jellyfin_limiter_calls"`

	// JellyfinTimeoutSeconds defines the HTTP timeout in seconds for Jellyfin API calls - default: 30
	JellyfinTimeoutSeconds uint16 `comment:"HTTP request timeout in seconds for Jellyfin API calls.\nMaximum time to wait for Jellyfin API" displayname:"Jellyfin Request Timeout Seconds" longcomment:"HTTP request timeout in seconds for Jellyfin API calls.\nMaximum time to wait for Jellyfin API responses before timing out.\nJellyfin servers may respond slower on older hardware or with large libraries.\nFavorites/watchlist operations typically complete quickly but vary by server load.\nBalance between patience for slow responses and quick error detection.\nTypical range: 10-60 seconds\nDefault: 30" toml:"jellyfin_timeout_seconds"`

	// JellyfinDisableTLSVerify specifies whether to disable TLS certificate verification for Jellyfin API calls - default: false
	JellyfinDisableTLSVerify bool `comment:"Disable TLS certificate verification for Jellyfin API calls.\nWhen true, self-signed or invalid certificates are accepted" displayname:"Jellyfin Disable TLS Verification" longcomment:"Disable TLS certificate verification for Jellyfin API calls.\nWhen true, self-signed or invalid certificates are accepted.\nUseful for local Jellyfin servers with self-signed certificates.\nSecurity risk: enables man-in-the-middle attacks.\nOnly enable for trusted local networks or development environments.\nDefault: false (verify certificates)" toml:"jellyfin_disable_tls_verify"`

	// OpenLibraryLimiterSeconds defines seconds limit for OpenLibrary API calls - 0 = built-in 60
	OpenLibraryLimiterSeconds uint8 `comment:"Time window in seconds for OpenLibrary API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"OpenLibrary Rate Limit Seconds" longcomment:"Time window in seconds for OpenLibrary API rate limiting.\nDefines the time period over which OpenLibrary API call limits are applied.\nWorks together with openlibrary_limiter_calls to prevent rate limit violations.\nOpenLibrary is a free service - be respectful with request frequency.\nDefault: 0 = built-in limit (100 calls per 60 seconds for the shared provider, 10 per second for lazily created instances)" toml:"openlibrary_limiter_seconds"`

	// OpenLibraryLimiterCalls defines calls limit for OpenLibrary API in defined seconds - 0 = built-in 100
	OpenLibraryLimiterCalls int `comment:"Maximum number of API calls allowed to OpenLibrary within the defined time window.\nWorks with openlibrary_limiter_seconds" displayname:"OpenLibrary Calls Per Window" longcomment:"Maximum number of API calls allowed to OpenLibrary within the defined time window.\nWorks with openlibrary_limiter_seconds to enforce rate limiting.\nOpenLibrary requests reasonable usage without hard limits.\nConservative rate limiting ensures continued access.\nDefault: 0 = built-in limit (100 calls per 60 seconds for the shared provider, 10 per second for lazily created instances)" toml:"openlibrary_limiter_calls"`

	// GoodreadsLimiterSeconds defines seconds limit for Goodreads API calls - default: 1
	GoodreadsLimiterSeconds uint8 `comment:"Time window in seconds for Goodreads API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Goodreads Rate Limit Seconds" longcomment:"Time window in seconds for Goodreads API rate limiting.\nDefines the time period over which Goodreads API call limits are applied.\nWorks together with goodreads_limiter_calls to prevent rate limit violations.\nGoodreads API is deprecated - conservative limits recommended.\nDefault: 1 (one second time window)" toml:"goodreads_limiter_seconds"`

	// GoodreadsLimiterCalls defines calls limit for Goodreads API in defined seconds - default: 1
	GoodreadsLimiterCalls int `comment:"Maximum number of API calls allowed to Goodreads within the defined time window.\nWorks with goodreads_limiter_seconds" displayname:"Goodreads Calls Per Window" longcomment:"Maximum number of API calls allowed to Goodreads within the defined time window.\nWorks with goodreads_limiter_seconds to enforce rate limiting.\nGoodreads API is deprecated with 1 request/second limit.\nDefault: 1 (one call per time window)" toml:"goodreads_limiter_calls"`

	// AudibleLimiterSeconds defines seconds limit for Audible API calls - 0 = built-in 2
	AudibleLimiterSeconds uint8 `comment:"Time window in seconds for Audible API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Audible Rate Limit Seconds" longcomment:"Time window in seconds for Audible API rate limiting.\nDefines the time period over which Audible API call limits are applied.\nWorks together with audible_limiter_calls to prevent blocking.\nAudible may block aggressive scrapers - use conservative limits.\nDefault: 0 = built-in limit (1 call per 2 seconds for the shared US provider, 5 per second for other instances)" toml:"audible_limiter_seconds"`

	// AudibleLimiterCalls defines calls limit for Audible API in defined seconds - 0 = built-in 1
	AudibleLimiterCalls int `comment:"Maximum number of API calls allowed to Audible within the defined time window.\nWorks with audible_limiter_seconds" displayname:"Audible Calls Per Window" longcomment:"Maximum number of API calls allowed to Audible within the defined time window.\nWorks with audible_limiter_seconds to enforce rate limiting.\nAudible doesn't publish official limits but may block aggressive usage.\nDefault: 0 = built-in limit (1 call per 2 seconds for the shared US provider, 5 per second for other instances)" toml:"audible_limiter_calls"`

	// AudnexLimiterSeconds defines seconds limit for Audnex API calls - default: 1
	AudnexLimiterSeconds uint8 `comment:"Time window in seconds for Audnex API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Audnex Rate Limit Seconds" longcomment:"Time window in seconds for Audnex API rate limiting.\nDefines the time period over which Audnex API call limits are applied.\nWorks together with audnex_limiter_calls to prevent rate limit violations.\nAudnex provides enhanced audiobook metadata including chapters.\nDefault: 1 (one second time window)" toml:"audnex_limiter_seconds"`

	// AudnexLimiterCalls defines calls limit for Audnex API in defined seconds - default: 10
	AudnexLimiterCalls int `comment:"Maximum number of API calls allowed to Audnex within the defined time window.\nWorks with audnex_limiter_seconds" displayname:"Audnex Calls Per Window" longcomment:"Maximum number of API calls allowed to Audnex within the defined time window.\nWorks with audnex_limiter_seconds to enforce rate limiting.\nAudnex is a community service - use reasonable request frequency.\nDefault: 10 (ten calls per time window)" toml:"audnex_limiter_calls"`

	// MusicBrainzLimiterSeconds defines seconds limit for MusicBrainz API calls - default: 1
	MusicBrainzLimiterSeconds uint8 `comment:"Time window in seconds for MusicBrainz API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"MusicBrainz Rate Limit Seconds" longcomment:"Time window in seconds for MusicBrainz API rate limiting.\nDefines the time period over which MusicBrainz API call limits are applied.\nWorks together with musicbrainz_limiter_calls to prevent rate limit violations.\nMusicBrainz requires 1 request/second with proper User-Agent.\nDefault: 1 (one second time window)" toml:"musicbrainz_limiter_seconds"`

	// MusicBrainzLimiterCalls defines calls limit for MusicBrainz API in defined seconds - default: 1
	MusicBrainzLimiterCalls int `comment:"Maximum number of API calls allowed to MusicBrainz within the defined time window.\nWorks with musicbrainz_limiter_seconds" displayname:"MusicBrainz Calls Per Window" longcomment:"Maximum number of API calls allowed to MusicBrainz within the defined time window.\nWorks with musicbrainz_limiter_seconds to enforce rate limiting.\nMusicBrainz enforces 1 request/second - higher values will be throttled.\nDefault: 1 (one call per time window)" toml:"musicbrainz_limiter_calls"`

	// DiscogsLimiterSeconds defines seconds limit for Discogs API calls - default: 60
	DiscogsLimiterSeconds uint8 `comment:"Time window in seconds for Discogs API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Discogs Rate Limit Seconds" longcomment:"Time window in seconds for Discogs API rate limiting.\nDefines the time period over which Discogs API call limits are applied.\nWorks together with discogs_limiter_calls to prevent rate limit violations.\nDiscogs allows 60 requests/minute (authenticated) or 25/minute (unauthenticated).\nDefault: 60 (sixty second time window)" toml:"discogs_limiter_seconds"`

	// DiscogsLimiterCalls defines calls limit for Discogs API in defined seconds - default: 60
	DiscogsLimiterCalls int `comment:"Maximum number of API calls allowed to Discogs within the defined time window.\nWorks with discogs_limiter_seconds" displayname:"Discogs Calls Per Window" longcomment:"Maximum number of API calls allowed to Discogs within the defined time window.\nWorks with discogs_limiter_seconds to enforce rate limiting.\nDiscogs allows 60/min authenticated, 25/min unauthenticated.\nDefault: 60 (sixty calls per time window when authenticated)" toml:"discogs_limiter_calls"`

	// AcoustIDLimiterSeconds defines seconds limit for AcoustID API calls - default: 1
	AcoustIDLimiterSeconds uint8 `comment:"Time window in seconds for AcoustID API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"AcoustID Rate Limit Seconds" longcomment:"Time window in seconds for AcoustID API rate limiting.\nDefines the time period over which AcoustID API call limits are applied.\nWorks together with acoustid_limiter_calls to prevent rate limit violations.\nAcoustID allows approximately 3 requests/second.\nDefault: 1 (one second time window)" toml:"acoustid_limiter_seconds"`

	// AcoustIDLimiterCalls defines calls limit for AcoustID API in defined seconds - default: 3
	AcoustIDLimiterCalls int `comment:"Maximum number of API calls allowed to AcoustID within the defined time window.\nWorks with acoustid_limiter_seconds" displayname:"AcoustID Calls Per Window" longcomment:"Maximum number of API calls allowed to AcoustID within the defined time window.\nWorks with acoustid_limiter_seconds to enforce rate limiting.\nAcoustID recommends approximately 3 requests/second.\nDefault: 3 (three calls per time window)" toml:"acoustid_limiter_calls"`

	// LastFMLimiterSeconds defines seconds limit for Last.fm API calls - default: 1
	LastFMLimiterSeconds uint8 `comment:"Time window in seconds for Last.fm API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Last.fm Rate Limit Seconds" longcomment:"Time window in seconds for Last.fm API rate limiting.\nDefines the time period over which Last.fm API call limits are applied.\nWorks together with lastfm_limiter_calls to prevent rate limit violations.\nLast.fm allows approximately 5 requests/second for authenticated keys.\nDefault: 1 (one second time window)" toml:"lastfm_limiter_seconds"`

	// LastFMLimiterCalls defines calls limit for Last.fm API in defined seconds - default: 5
	LastFMLimiterCalls int `comment:"Maximum number of API calls allowed to Last.fm within the defined time window.\nWorks with lastfm_limiter_seconds" displayname:"Last.fm Calls Per Window" longcomment:"Maximum number of API calls allowed to Last.fm within the defined time window.\nWorks with lastfm_limiter_seconds to enforce rate limiting.\nLast.fm recommends 5 requests/second per API key.\nDefault: 5 (five calls per time window)" toml:"lastfm_limiter_calls"`

	// ITunesLimiterSeconds defines seconds limit for iTunes API calls - default: 60
	ITunesLimiterSeconds uint8 `comment:"Time window in seconds for iTunes API rate limiting." displayname:"iTunes Rate Limit Seconds" longcomment:"Time window in seconds for iTunes Search API rate limiting.\nDefault: 60 (sixty second time window)" toml:"itunes_limiter_seconds"`

	// ITunesLimiterCalls defines calls limit for iTunes API in defined seconds - default: 20
	ITunesLimiterCalls int `comment:"Maximum number of API calls allowed to iTunes within the defined time window." displayname:"iTunes Calls Per Window" longcomment:"Maximum number of API calls allowed to the iTunes Search API within the defined time window.\nApple does not publish a hard rate limit; 20 requests per minute is a safe conservative default.\nDefault: 20 (twenty calls per time window)" toml:"itunes_limiter_calls"`

	// TheAudioDBLimiterSeconds defines seconds limit for TheAudioDB API calls - default: 1
	TheAudioDBLimiterSeconds uint8 `comment:"Time window in seconds for TheAudioDB API rate limiting." displayname:"TheAudioDB Rate Limit Seconds" longcomment:"Time window in seconds for TheAudioDB API rate limiting.\nDefault: 1 (one second time window)" toml:"theaudiodb_limiter_seconds"`

	// TheAudioDBLimiterCalls defines calls limit for TheAudioDB API in defined seconds - default: 2
	TheAudioDBLimiterCalls int `comment:"Maximum number of API calls allowed to TheAudioDB within the defined time window.\nWorks with theaudiodb_limiter_seconds" displayname:"TheAudioDB Calls Per Window" longcomment:"Maximum number of API calls allowed to TheAudioDB within the defined time window.\nThe free tier (key 2) is rate-limited — 2 calls/sec is a safe default.\nDefault: 2 (two calls per time window)" toml:"theaudiodb_limiter_calls"`

	// DeezerLimiterSeconds defines seconds limit for Deezer API calls - default: 5
	DeezerLimiterSeconds uint8 `comment:"Time window in seconds for Deezer API rate limiting.\nDefines the time period over which API call limits are applied" displayname:"Deezer Rate Limit Seconds" longcomment:"Time window in seconds for Deezer API rate limiting.\nDefines the time period over which Deezer API call limits are applied.\nWorks together with deezer_limiter_calls to prevent rate limit violations.\nDeezer allows approximately 50 requests per 5 seconds (unauthenticated).\nDefault: 5 (five second time window)" toml:"deezer_limiter_seconds"`

	// DeezerLimiterCalls defines calls limit for Deezer API in defined seconds - default: 50
	DeezerLimiterCalls int `comment:"Maximum number of API calls allowed to Deezer within the defined time window.\nWorks with deezer_limiter_seconds" displayname:"Deezer Calls Per Window" longcomment:"Maximum number of API calls allowed to Deezer within the defined time window.\nWorks with deezer_limiter_seconds to enforce rate limiting.\nDeezer allows approximately 50 requests per 5 seconds (public API).\nDefault: 50 (fifty calls per time window)" toml:"deezer_limiter_calls"`
}

// MediaServers are the [general] settings of the Plex and Jellyfin servers (metadata, watched sync).
type MediaServers struct {
	// PlexServerURL is the Plex server used as metadata and cover source
	PlexServerURL string `comment:"URL of your Plex server for metadata and covers.\nUsed by movie_meta_source_plex and serie_meta_source_plex" displayname:"Plex Server URL" longcomment:"URL of your Plex server, used when Plex is enabled as a metadata source (movie_meta_source_plex, serie_meta_source_plex).\nWatchlist lists keep their own server settings.\nExample: 'http://192.168.1.10:32400'" toml:"plex_server_url"`

	// PlexToken is the X-Plex-Token for PlexServerURL
	PlexToken string `comment:"X-Plex-Token for the Plex server above.\nRequired when Plex is a metadata source" displayname:"Plex Token" longcomment:"X-Plex-Token of an account with access to the libraries on the Plex server above.\nSee https://support.plex.tv/articles/204059436 for how to find it." toml:"plex_token"`

	// JellyfinServerURL is the Jellyfin server used as metadata and cover source
	JellyfinServerURL string `comment:"URL of your Jellyfin server for metadata and covers.\nUsed by movie_meta_source_jellyfin and serie_meta_source_jellyfin" displayname:"Jellyfin Server URL" longcomment:"URL of your Jellyfin server, used when Jellyfin is enabled as a metadata source (movie_meta_source_jellyfin, serie_meta_source_jellyfin).\nWatchlist lists keep their own server settings.\nExample: 'http://192.168.1.10:8096'" toml:"jellyfin_server_url"`

	// JellyfinToken is the API key for JellyfinServerURL
	JellyfinToken string `comment:"API key for the Jellyfin server above.\nRequired when Jellyfin is a metadata source" displayname:"Jellyfin API Key" longcomment:"API key of the Jellyfin server above (Dashboard > API Keys)." toml:"jellyfin_token"`

	// EmbyServerURL is an Emby server told about imported files
	EmbyServerURL string `comment:"URL of an Emby server to refresh after imports (refresh_media_servers)" displayname:"Emby Server URL" longcomment:"URL of an Emby server; with refresh_media_servers it is told about every imported file.\nExample: 'http://192.168.1.10:8096'" toml:"emby_server_url"`

	// EmbyToken is the API key for EmbyServerURL
	EmbyToken string `comment:"API key for the Emby server above" displayname:"Emby API Key" longcomment:"API key of the Emby server above (Settings > Advanced > API Keys)." toml:"emby_token"`

	// RefreshMediaServers tells the servers above about imported files
	RefreshMediaServers bool `comment:"Refresh the Plex, Jellyfin and Emby servers above after files were imported" displayname:"Refresh Media Servers After Import" longcomment:"After files were organized into the library, the media servers above scan them: Plex the section holding the folder (only that folder when a section's folder matches, else every section of the type), Jellyfin and Emby the new files' folders.\nImports within a minute are sent together.\nDefault: false" toml:"refresh_media_servers"`

	// MediaServerPathMap maps the app's paths to the media servers' paths
	MediaServerPathMap []string `comment:"Path prefixes the media servers see the library under: 'app=server' entries.\nplex_path_map, jellyfin_path_map and emby_path_map replace it per server" displayname:"Media Server Path Mapping" longcomment:"When the media servers see the library under other paths (Docker volumes), map the beginning of a path: 'app path=server path', one per entry; the longest matching prefix counts.\nApplies to every server without its own mapping (plex_path_map, jellyfin_path_map, emby_path_map).\nExample: ['/data2=/mnt/archive', '/data/EN_Series=/tv/en']\nDefault: [] (same paths)" toml:"media_server_path_map"`

	// PlexPathMap replaces MediaServerPathMap for the Plex server
	PlexPathMap []string `comment:"Path mapping for Plex only, instead of media_server_path_map: 'app=server' entries" displayname:"Plex Path Mapping" longcomment:"When Plex sees the library under other paths than Jellyfin and Emby, its own 'app path=server path' entries. When set, media_server_path_map doesn't apply to Plex.\nExample: ['/data2=/mnt/archive']\nDefault: [] (media_server_path_map)" toml:"plex_path_map"`

	// JellyfinPathMap replaces MediaServerPathMap for the Jellyfin server
	JellyfinPathMap []string `comment:"Path mapping for Jellyfin only, instead of media_server_path_map: 'app=server' entries" displayname:"Jellyfin Path Mapping" longcomment:"When Jellyfin sees the library under other paths than Plex and Emby, its own 'app path=server path' entries. When set, media_server_path_map doesn't apply to Jellyfin.\nExample: ['/data2=/media']\nDefault: [] (media_server_path_map)" toml:"jellyfin_path_map"`

	// EmbyPathMap replaces MediaServerPathMap for the Emby server
	EmbyPathMap []string `comment:"Path mapping for Emby only, instead of media_server_path_map: 'app=server' entries" displayname:"Emby Path Mapping" longcomment:"When Emby sees the library under other paths than Plex and Jellyfin, its own 'app path=server path' entries. When set, media_server_path_map doesn't apply to Emby.\nExample: ['/data2=/mnt/media']\nDefault: [] (media_server_path_map)" toml:"emby_path_map"`
}

// LibrarySettings are the [general] settings of the Library: cover cache, the player and its transcoder.
type LibrarySettings struct {
	// CoverCacheDir is the folder the Library page caches covers in
	CoverCacheDir string `comment:"Folder for cached covers and posters of the Library page.\nDefault: ./cache/covers" displayname:"Cover Cache Folder" longcomment:"Folder where the Library page stores covers and posters after loading them once from TMDb, TheTVDB, the music and book providers, Plex or Jellyfin.\nIn Docker, map it to a volume so the cache survives container updates.\nThe folder can be emptied any time; covers are loaded again when shown.\nDefault: ./cache/covers" toml:"cover_cache_dir"`

	// CacheKeepDays sets how long the files of a cache folder are kept
	CacheKeepDays []string `comment:"How long files of a cache folder are kept: a cache folder and its days per entry ('folder=days' in the file, e.g. 'karaoke=14').\nEmpty: kept until unused" displayname:"Cache Retention (days)" longcomment:"How long the files of a cache folder are kept, as 'folder=days' entries.\nThe Clean up file cache job removes files of these folders made more than that many days ago;\nthey are made again when needed.\nFolders: covers, subs, karaoke, photos, gamecovers, sprites, gamepacks.\nkaraoke: an instrumental of the separation service takes about as much space as its song. It counts from its last play, is also removed after every new separation, and isn't separated again by the Precache Media Files job, only when the song is played in karaoke mode again.\nExample: ['subs=30', 'sprites=90']\nNot listed or 0: kept as long as they are used (game packages: 30 days unused)." toml:"cache_keep_days"`

	// PlayerVideoProfiles are the transcoding qualities of the Library player
	PlayerVideoProfiles []string `comment:"Video qualities the Library player can transcode to.\nFormat: name|height|video kbit/s|audio kbit/s" displayname:"Player Video Qualities" longcomment:"Video qualities offered by the Library player when a file can't be played as it is (e.g. MKV/AVI) or a lower bitrate is wanted, and the heights accounts may upscale to (My Account).\nOne entry per quality: name|height|video kbit/s|audio kbit/s\nThe height is a maximum: smaller videos keep their size unless the account allows upscaling. Keep the names: accounts store the name of the quality they chose (the Wizard button builds the list and keeps existing names).\nVideo bitrates for H.264 (the player's codec), from 'good' to 'very good':\n- 8K (4320): 50000-100000 kbit/s\n- 4K (2160): 16000-45000\n- 1440p: 9000-16000\n- 1080p: 6000-20000\n- 720p: 2000-5000\n- 480p: 1000-2000\n- 360p: 500-1000\nAudio: 96-128 kbit/s for small qualities, 160-192 for 720p/1080p, 256-320 for 4K/8K.\nThe connection needs about video + audio bitrate plus 20 % (e.g. 1080p 8 Mbit/s: about 10 Mbit/s).\nTranscoding uses ffmpeg (next to ffprobe_path, or from PATH) and costs CPU: 1080p works on most CPUs, 4K in real time needs player_hw_accel (VA-API, Quick Sync), 8K mostly can't be converted in real time and is only useful for upscaling to an 8K TV.\nDefault: 8K 80 Mbps|4320|80000|320, 4K 40 Mbps|2160|40000|320, 4K 25 Mbps|2160|25000|256, 4K 16 Mbps|2160|16000|256, 1440p 12 Mbps|1440|12000|192, 1440p 9 Mbps|1440|9000|192, 1080p 20 Mbps|1080|20000|192, 1080p 12 Mbps|1080|12000|192, 1080p 10 Mbps|1080|10000|192, 1080p|1080|8000|192, 720p|720|4000|160, 720p 3 Mbps|720|3000|160, 720p 2 Mbps|720|2000|128, 480p|480|1500|128, 360p|360|700|96" multiline:"true" toml:"player_video_profiles"`

	// PlayerAudioBitrates are the audio transcoding bitrates of the Library player
	PlayerAudioBitrates []int `comment:"Audio bitrates (kbit/s) the Library player can transcode music and audiobooks to.\nDefault: 320, 192, 128, 64" displayname:"Player Audio Bitrates" longcomment:"Audio bitrates in kbit/s offered by the Library player for music and audiobooks.\nThe original file is played as it is when the browser supports it (MP3, FLAC, M4A, M4B, OGG, Opus, WAV); other files are converted for Original: lossless ones (ALAC, APE, WavPack, AIFF, DSD) to FLAC, the rest to MP3 at 192 kbit/s.\nThese bitrates convert to MP3 (at most 320) and are offered up to the file's own bitrate; the Wizard button helps choose them.\nDefault: 320, 192, 128, 64" toml:"player_audio_bitrates"`

	// PlayerMaxTranscodes limits concurrent player transcodes
	PlayerMaxTranscodes int `comment:"Maximum number of files the Library player transcodes at the same time.\nDefault: 2" displayname:"Player Max Transcodes" longcomment:"Maximum number of simultaneous ffmpeg transcodes for the Library player. Further requests are refused until one ends.\nDirect playback of browser-compatible files doesn't count.\nDefault: 2" toml:"player_max_transcodes"`

	// PlayerMaxBandwidth caps the bandwidth of all player streams together
	PlayerMaxBandwidth int `comment:"Total bandwidth in Mbit/s all Library player streams may use together (all users).\n0 = unlimited" displayname:"Player Max Bandwidth (Mbit/s)" longcomment:"Total bandwidth in Mbit/s all Library player streams may use together, across all users\n(direct files, converted streams, HLS segments and the connection test).\nStreams share it; the player's connection test then measures what is left,\nso the quality list offers what plays without stalls.\n0 = unlimited.\nExample: 40 for a 50 Mbit/s upload" toml:"player_max_bandwidth"`

	// PlayerSpeedTestMinutes is how long a measured connection speed is used
	PlayerSpeedTestMinutes int `comment:"Minutes a browser keeps the measured connection speed before the player measures again.\nDefault: 30" displayname:"Player Connection Check Minutes" longcomment:"Minutes a browser keeps the measured connection speed (in a cookie) before the player\nmeasures it again. Laptops and phones change networks, so it is not kept for good.\nDefault: 30" toml:"player_speedtest_minutes"`

	// PlayerHWAccel selects GPU encoding for player transcodes
	PlayerHWAccel string `comment:"GPU encoding for the Library player: none, auto (the first that works), vaapi (Intel/AMD), qsv (Intel Quick Sync) or nvenc (NVIDIA).\nDefault: none" displayname:"Player Hardware Acceleration" longcomment:"Lets the GPU encode the Library player's converted video instead of the CPU, so higher qualities convert in real time.\nvaapi works with Intel and AMD GPUs, qsv with Intel Quick Sync, nvenc with NVIDIA GPUs. auto tests nvenc, qsv and vaapi once (a short test encode each) and uses the first that works; the log names the result.\nIn Docker, pass the GPU into the container (e.g. --device /dev/dri for vaapi and qsv; the NVIDIA container runtime, --runtime=nvidia, for nvenc).\nIf the GPU encoder fails, the player falls back to the CPU and retries the GPU after 10 minutes.\nDefault: none" toml:"player_hwaccel"`

	// PlayerHWDevice is the GPU render device for vaapi/qsv (not nvenc)
	PlayerHWDevice string `comment:"GPU render device for player_hwaccel.\nDefault: /dev/dri/renderD128" displayname:"Player GPU Device" longcomment:"Render device of the GPU used by player_hwaccel. With several GPUs, renderD129 is usually the second one.\nDefault: /dev/dri/renderD128" toml:"player_hwaccel_device"`

	// PlayerX264Preset is the x264 speed/quality preset of converted video
	PlayerX264Preset string `comment:"x264 preset for converted video: ultrafast to slow.\nDefault: veryfast" displayname:"Player x264 Preset" longcomment:"Speed/quality trade-off of the CPU encoder (libx264). Slower presets give a better picture at the same bitrate but need more CPU: if a quality no longer converts in real time, it stalls.\nultrafast, superfast, veryfast, faster, fast, medium, slow.\nNot used by player_hwaccel.\nDefault: veryfast" toml:"player_x264_preset"`

	// PlayerCRF converts with a constant quality instead of a bitrate (0: off)
	PlayerCRF int `comment:"Constant Rate Factor of converted video (0 = fixed bitrate).\nTypical 18-28, lower is better" displayname:"Player CRF (quality)" longcomment:"With a value, converted video keeps a constant quality (x264 CRF, 0-51, lower is better, 23 is x264's default) and the quality's bitrate is only the upper limit: simple scenes need less data, the picture is better at the same limit.\n0 converts at the quality's fixed bitrate.\nNot used by player_hwaccel.\nDefault: 0" toml:"player_crf"`

	// PlayerThreads limits ffmpeg's threads per conversion (0: automatic)
	PlayerThreads int `comment:"Threads per conversion (0 = automatic)" displayname:"Player Transcode Threads" longcomment:"Maximum number of threads one conversion uses. Fewer threads leave CPU for other work but may not convert fast enough to play without stalls.\nDefault: 0 (automatic)" toml:"player_threads"`

	// PlayerThrottleSeconds: the head start a conversion gets before it runs at playback speed (0: off)
	PlayerThrottleSeconds int `comment:"Seconds a conversion runs ahead before it is throttled to 1.5 times playback speed (0 = off)" displayname:"Player Throttle Buffer (s)" longcomment:"A conversion first converts this many seconds as fast as it can, then at 1.5 times the speed the video plays, so the lead grows back after a jump forward; the player stops reading 120 s ahead, which pauses the conversion: less CPU while watching, but seeking ahead past the converted part restarts it.\n0 converts at full speed. Needs ffmpeg 6.1 or newer.\nDefault: 0" toml:"player_throttle_seconds"`

	// PlayerTranscodeDir is the folder of the player's HLS segments
	PlayerTranscodeDir string `comment:"Folder for the player's temporary HLS segments (empty = next to the cover cache)" displayname:"Player Transcode Folder" longcomment:"Folder for the temporary segments of HLS streams (iPhone, iPad, Safari); they go into its subfolder gmd-hls, which is emptied on every start. It should be on a local disk; a network share or a RAM disk is not recommended.\nEmpty: a folder hls next to cover_cache_dir." toml:"player_transcode_dir"`

	// PlayerToneMap converts HDR video to SDR when it is converted
	PlayerToneMap bool `comment:"Tone map HDR video to SDR when converting.\nWithout it, converted HDR looks dark and pale" displayname:"Player HDR Tone Mapping" longcomment:"Converted HDR video (HDR10, HLG) is tone mapped to SDR (BT.709), so it isn't dark and pale on normal screens. Needs an ffmpeg with zscale (libzimg); costs CPU.\nDefault: false" toml:"player_tonemap"`

	// PlayerToneMapAlgorithm is the tone mapping curve
	PlayerToneMapAlgorithm string `comment:"Tone mapping algorithm: hable, mobius, reinhard or clip.\nDefault: hable" displayname:"Player Tone Mapping Algorithm" longcomment:"Curve player_tonemap maps HDR brightness with: hable keeps detail in highlights and shadows, mobius keeps colours closer to the source, reinhard is simple and bright, clip cuts everything above SDR.\nDefault: hable" toml:"player_tonemap_algorithm"`

	// PlayerNoVideoTranscode never converts the video stream
	PlayerNoVideoTranscode bool `comment:"Never convert video: only repackage it (audio may still be converted)" displayname:"Player Disable Video Transcoding" longcomment:"Video is never converted: files the browser can't play as they are only get repackaged (the video copied) and their audio converted. Saves CPU; videos in codecs the browser doesn't know won't play, and the qualities and upscaling aren't offered.\nDefault: false" toml:"player_disable_video_transcode"`

	// PlayerDeinterlace is the deinterlacer of converted interlaced video
	PlayerDeinterlace string `comment:"Deinterlacer for converted interlaced video: off, yadif or bwdif.\nDefault: yadif" displayname:"Player Deinterlacing" longcomment:"Interlaced video (TV recordings, DVDs) shows combing on computer screens: it is deinterlaced when it is converted. bwdif is a little sharper than yadif and costs a little more CPU. off switches it off.\nDefault: yadif" toml:"player_deinterlace"`

	// PlayerDeinterlaceDouble doubles the frame rate when deinterlacing
	PlayerDeinterlaceDouble bool `comment:"Deinterlace to double the frame rate (bob)" displayname:"Player Double Rate Deinterlacing" longcomment:"Every field becomes a frame (50 instead of 25 frames per second): motion is as smooth as on a TV, at twice the work for the encoder.\nDefault: false" toml:"player_deinterlace_double"`

	// PlayerDownmixBoost raises the volume of multichannel audio mixed down to stereo
	PlayerDownmixBoost float64 `comment:"Volume factor for surround audio mixed down to stereo (1 = unchanged).\nDefault: 1" displayname:"Player Downmix Boost" longcomment:"Surround sound (5.1, 7.1) mixed down to stereo is often quiet, the dialogue especially. This factor raises it: 2 is twice as loud. 1 leaves it as it is.\nDefault: 1" toml:"player_downmix_boost"`

	// PlayerUpscaleSharpen sharpens video the player scales up
	PlayerUpscaleSharpen bool `comment:"Sharpen video that is scaled up (Lanczos plus a light unsharp mask)" displayname:"Player Upscale Sharpening" longcomment:"Upscaled video (My Account, upscale) is always scaled with Lanczos, which keeps edges sharper than the default. This adds a light unsharp mask on top, against the softness of upscaled video. Costs a little CPU.\nDefault: false" toml:"player_upscale_sharpen"`

	// CastURL is the address a Chromecast loads the media from
	CastURL string `comment:"Address a Chromecast or Apple TV (AirPlay) loads the media from, when the page's own address isn't reachable by it.\nEmpty: the address the web interface is opened with" displayname:"Chromecast Address" longcomment:"Scheme, host and port of the web server as a Chromecast or Apple TV reaches it. The player's Cast and AirPlay buttons hand the device URLs below this address (signed for one file, valid 12 hours).\nEmpty: the address the web interface is opened with. Casting needs the web interface opened over HTTPS (Chrome offers the Cast SDK only there), and the device then loads over HTTPS too: it needs a certificate it trusts (e.g. Let's Encrypt) and a name it can resolve - Chromecasts often ask Google's DNS, so a name only your router knows doesn't work.\nExample: 'https://media.example.org'" toml:"cast_url"`

	// KaraokeSeparationURL is a stem-separation service for clean karaoke
	KaraokeSeparationURL string `comment:"URL of an AI stem-separation service for the player's karaoke mode.\nEmpty: vocals are removed with ffmpeg only" displayname:"Karaoke Separation Service" longcomment:"The player's karaoke mode (music) removes the vocals with ffmpeg at once: it cancels what is in the middle of the stereo mix, which works for most studio recordings but leaves reverb and backing vocals.\nWith this URL the first karaoke play of a track also sends the song to an AI separation service; its instrumental is kept in the cache folder and used from then on (the player switches to it when it is ready).\nSetup (Demucs): the wiki page General, section Karaoke, has a Docker Compose file that builds the service (about 2 GB once); start it with docker compose up -d --build and enter http://<server-ip>:9013/ here. http://<server-ip>:9013/health answers ok when it runs.\nIt runs on the CPU (no GPU needed): a song takes about its length up to a few times that and 2-3 GB RAM; one song at a time.\nAny other service works too that gets POST <url> with the song as multipart field 'file' and answers with the instrumental audio (WAV, FLAC or MP3).\nExample: 'http://192.168.1.10:9013/'" toml:"karaoke_separation_url"`
}

// AppsSettings are the [general] settings of the protocols apps and devices use: WebDAV, Jellyfin, Subsonic, OPDS, DLNA.
type AppsSettings struct {
	// ServeWebDAV shares the media folders read-only over WebDAV (/dav)
	ServeWebDAV bool `comment:"Share the media folders read-only over WebDAV at /dav.\nFor Infuse, VLC, nPlayer, Finder and Explorer" displayname:"WebDAV Share" longcomment:"Shares the folders of the media groups read-only over WebDAV at <web address>/dav.\nApps such as Infuse (iPhone, iPad, Apple TV), VLC and nPlayer browse and play the files from there; Finder and Explorer can mount it.\nThe login is that of the web interface; each account sees the folders of its media groups.\nDefault: false" toml:"serve_webdav"`

	// ServeJellyfin answers the Jellyfin API (/jellyfin) for Jellyfin apps
	ServeJellyfin bool `comment:"Answer the Jellyfin API at /jellyfin, so Jellyfin apps (Infuse, Swiftfin, Jellyfin TV apps) show the library" displayname:"Jellyfin API" longcomment:"Answers the part of the Jellyfin API that apps need to browse and play: Infuse, Swiftfin, Findroid and the Jellyfin apps for TVs.\nServer address in the app: <web address>/jellyfin, login as in the web interface.\nMovies, series, music and audiobooks of the account's media groups, with the translations of its language, watched state and resume positions shared with the Library.\nVideo an app cannot play as it is gets converted (HLS) like in the Library player (player_video_profiles, player_max_transcodes).\nDefault: false" toml:"serve_jellyfin"`

	// ServeAudiobookshelf answers the Audiobookshelf API for audiobook apps.
	ServeAudiobookshelf bool `comment:"Answer the Audiobookshelf API at /audiobookshelf for audiobook apps" displayname:"Audiobookshelf API" toml:"serve_audiobookshelf"`
	// ServeSubsonic answers the Subsonic API (/subsonic) for music apps
	ServeSubsonic bool `comment:"Answer the Subsonic API at /subsonic for music apps (play:Sub, Substreamer, Amperfy, Symfonium)" displayname:"Subsonic API (Music)" longcomment:"Answers the Subsonic API at <web address>/subsonic for music apps such as play:Sub, Substreamer, Amperfy, Symfonium and DSub.\nLogin as in the web interface. The apps must send the password itself ('legacy' or plain password login): the accounts' passwords are stored as hashes, so the token login works only for the admin login.\nDefault: false" toml:"serve_subsonic"`

	// ServeOPDS offers the books as OPDS catalog (/opds)
	ServeOPDS bool `comment:"Offer the books as an OPDS catalog at /opds for reader apps (KOReader, Moon+ Reader, Librera, Thorium)" displayname:"OPDS Catalog (Books)" longcomment:"Offers the books of the account's media groups as an OPDS catalog at <web address>/opds, for reader apps such as KOReader, Moon+ Reader, Librera, Thorium and Panels.\nLogin as in the web interface.\nDefault: false" toml:"serve_opds"`

	// ServeDLNA announces a DLNA/UPnP media server in the local network
	ServeDLNA bool `comment:"Announce a DLNA/UPnP media server in the local network for smart TVs, consoles and VLC.\nNeeds host networking in Docker" displayname:"DLNA Media Server" longcomment:"Announces a DLNA/UPnP media server in the local network (SSDP on UDP port 1900): smart TVs, consoles, VLC and other DLNA players find it without setup.\nDLNA has no login: only devices in the local network are answered (no requests through a reverse proxy), and it shows the media groups of the account in dlna_user.\nIn Docker it needs host networking, otherwise the announcements don't leave the container.\nDefault: false" toml:"serve_dlna"`

	// DLNAUser is the account whose media groups DLNA shows
	DLNAUser string `comment:"Account whose media groups the DLNA server shows.\nEmpty: all media groups" displayname:"DLNA Account" longcomment:"Name of the account whose media groups the DLNA server shows; its watched state is not changed by DLNA players.\nEmpty: all media groups (the admin login).\nExample: 'family'" toml:"dlna_user"`

	// DLNAURL is the address the DLNA server announces
	DLNAURL string `comment:"Address the DLNA server announces, when the one it finds isn't reachable by the TVs.\nEmpty: found automatically" displayname:"DLNA Address" longcomment:"Address (scheme, IP and port of the web server) the DLNA server announces to the devices.\nEmpty: the address of the network interface a device asks on, with the web port. Set it when that address isn't reachable by the devices (another port mapping).\nExample: 'http://192.168.1.10:9090'" toml:"dlna_url"`

	// ServerName is the name the apps and devices show
	ServerName string `comment:"Name the apps and TVs show for this server (Jellyfin, DLNA).\nDefault: Media Downloader" displayname:"Server Name" longcomment:"Name of this server in Jellyfin apps and on DLNA devices.\nDefault: Media Downloader" toml:"server_name"`
}

// WatchedSyncSettings are the [general] settings of the watched state sync with Plex, Jellyfin, Emby and Trakt.
type WatchedSyncSettings struct {
	// WatchedSyncUser is the account whose watched state syncs with Plex/Jellyfin
	WatchedSyncUser string `comment:"Account whose watched state is synced with the Plex, Jellyfin and Emby servers and Trakt below.\nEmpty: no sync" displayname:"Watched Sync Account" longcomment:"Name of the account (admin for the built-in login) whose watched state is synced every 6 hours with the Plex server (plex_server_url, plex_token) and/or the Jellyfin server (jellyfin_server_url, jellyfin_token).\nWhat is watched on one side is marked watched on the other; unwatching isn't passed on. Where the server stopped in a film is taken over when the account has no history of it.\nMovies match by IMDb/TMDB ID, episodes by the series' TVDB/IMDb ID and season and episode number.\nEmpty: no sync" toml:"watched_sync_user"`

	// WatchedSyncPlex syncs with the Plex server (its token's account)
	WatchedSyncPlex bool `comment:"Sync the watched state with the Plex server (the account of plex_token)" displayname:"Watched Sync With Plex" longcomment:"Syncs the watched state of watched_sync_user with the Plex server of plex_server_url, as the account plex_token belongs to.\nDefault: false" toml:"watched_sync_plex"`

	// WatchedSyncJellyfinUser is the Jellyfin user whose watched state syncs
	WatchedSyncJellyfinUser string `comment:"Jellyfin user whose watched state is synced with watched_sync_user.\nEmpty: no sync with Jellyfin" displayname:"Watched Sync Jellyfin User" longcomment:"Name of the user on the Jellyfin server of jellyfin_server_url whose watched state is synced with watched_sync_user (jellyfin_token must be an API key).\nEmpty: no sync with Jellyfin" toml:"watched_sync_jellyfin_user"`

	// WatchedSyncPlexDirection: both, import (Plex to the app) or export (the app to Plex)
	WatchedSyncPlexDirection string `comment:"Direction of the Plex sync: both, import (Plex to the app) or export (the app to Plex).\nDefault: both" displayname:"Watched Sync Plex Direction" longcomment:"Which way the watched state goes between watched_sync_user and Plex (watched_sync_plex):\nboth: watched on one side becomes watched on the other.\nimport: what is watched on Plex becomes watched here (and where Plex stopped in a film is taken over); nothing is marked on Plex.\nexport: what is watched here is marked on Plex; nothing comes back.\nDefault: both" toml:"watched_sync_plex_direction"`

	// WatchedSyncJellyfinDirection: both, import or export
	WatchedSyncJellyfinDirection string `comment:"Direction of the Jellyfin sync: both, import (Jellyfin to the app) or export (the app to Jellyfin).\nDefault: both" displayname:"Watched Sync Jellyfin Direction" longcomment:"Which way the watched state goes between watched_sync_user and watched_sync_jellyfin_user:\nboth: watched on one side becomes watched on the other.\nimport: what is watched on Jellyfin becomes watched here (and where Jellyfin stopped in a film is taken over); nothing is marked on Jellyfin.\nexport: what is watched here is marked on Jellyfin; nothing comes back.\nDefault: both" toml:"watched_sync_jellyfin_direction"`

	// WatchedSyncEmbyUser is the Emby user whose watched state syncs
	WatchedSyncEmbyUser string `comment:"Emby user whose watched state is synced with watched_sync_user.\nEmpty: no sync with Emby" displayname:"Watched Sync Emby User" longcomment:"Name of the user on the Emby server of emby_server_url whose watched state is synced with watched_sync_user (emby_token must be an API key).\nEmpty: no sync with Emby" toml:"watched_sync_emby_user"`

	// WatchedSyncEmbyDirection: both, import or export
	WatchedSyncEmbyDirection string `comment:"Direction of the Emby sync: both, import (Emby to the app) or export (the app to Emby).\nDefault: both" displayname:"Watched Sync Emby Direction" longcomment:"Which way the watched state goes between watched_sync_user and watched_sync_emby_user:\nboth: watched on one side becomes watched on the other.\nimport: what is watched on Emby becomes watched here (and where Emby stopped in a film is taken over); nothing is marked on Emby.\nexport: what is watched here is marked on Emby; nothing comes back.\nDefault: both" toml:"watched_sync_emby_direction"`

	// WatchedSyncTraktDirection: off, both, import or export
	WatchedSyncTraktDirection string `comment:"Sync the watched state with Trakt (the authorized account): off, both, import (Trakt to the app) or export (the app to Trakt).\nDefault: off" displayname:"Watched Sync Trakt Direction" longcomment:"Syncs the watched state of watched_sync_user with the Trakt account authorized under Configuration (Trakt authorization):\nboth: watched on one side becomes watched on the other.\nimport: Trakt's history becomes watched here.\nexport: what is watched here is added to Trakt's history, also titles Trakt doesn't list yet (by IMDb, TMDB or TVDB ID).\noff: no sync with Trakt.\nTrakt keeps no position in a film, and unwatching isn't passed on.\nDefault: off" toml:"watched_sync_trakt_direction"`
	// WatchedAcrossGroups shares the watched state with the same title in other groups
	WatchedAcrossGroups bool `comment:"A movie or episode marked watched (or played to the end) counts as watched in every media group that has it, too.\nAccounts can choose otherwise on their page" displayname:"Watched Across Groups" longcomment:"When on, marking a movie or an episode watched or unwatched, or playing it to the end, does the same for that movie or episode in the other media groups (the same title in movie_EN and movie_DE, a series in serie_EN and serie_DE), for the account that watched it. Only the watched state is shared, not where playback stopped.\nThis is the default for every account; each account can switch it on or off for itself under My Account.\nDefault: false" toml:"watched_across_groups"`
}

// UserNotifications are the [general] settings of the accounts' own mails and push messages.
type UserNotifications struct {
	// UserMailNotification names the [[notification]] that sends the accounts' update mails
	UserMailNotification string `comment:"Name of a [[notification]] of type sendmail, mailgun or sendgrid that sends the accounts' update mails.\nEmpty: no mails" displayname:"User Update Mails Via" longcomment:"Name of a [[notification]] entry of type sendmail, mailgun or sendgrid.\nAccounts with an e-mail address (My Account) get their messages by mail as well:\na request approved or declined, a requested title downloaded, a reported file handled.\nThe entry's sender is used; the recipient is the account's address.\nEmpty: messages only in the web interface.\nExample: 'Mail'" toml:"user_mail_notification"`

	// UserPushNotification names the [[notification]] that sends the accounts' push messages
	UserPushNotification string `comment:"Name of a [[notification]] of type ntfy, pushover or telegram that sends the accounts' push messages.\nEmpty: no push" displayname:"User Push Messages Via" longcomment:"Name of a [[notification]] entry of type ntfy, pushover or telegram.\nAccounts enter their own recipient in My Account and choose per event whether it is pushed:\nan ntfy topic, a Pushover user key or a Telegram chat ID.\nThe entry's server, app token or bot is used; only the recipient is the account's.\nEmpty: no push messages.\nExample: 'Ntfy'" toml:"user_push_notification"`

	// AdminContactNotifications name the [[notification]] entries that pass on the accounts' messages
	AdminContactNotifications []string `comment:"Default [[notification]] entries for messages accounts send the admins.\nEach admin can choose destinations on My Account → Messages" displayname:"Admin Contact Notifications" longcomment:"Accounts can write the admin from My Account (a reason and a text). Every message is kept in the Inbox. These [[notification]] entries are every admin’s defaults until the admin saves delivery choices on My Account → Messages.\nExample: ['pushover-admin']" multiline:"true" toml:"admin_contact_notifications"`
	// UploadDir is the folder accounts with the upload feature put files in, one subfolder each
	UploadDir string `comment:"Folder accounts with the upload feature put files in (any kind), each in a subfolder of its name; the admin screens them.\nEmpty: no uploads besides pictures" displayname:"Upload Folder" longcomment:"Accounts with the upload feature can upload files from My Account (tab Upload) into <this folder>/<account name>/, keeping the subfolders of an uploaded folder. Nothing is added to the library by itself: the admin screens the files in the Inbox (tab Uploads), downloads or deletes them and moves what he keeps into the media folders.\nadmin_upload_notifications tell the admin about new uploads.\nIn Docker map it to a volume. Not one of the media folders.\nExample: '/data/uploads'" toml:"upload_dir"`
	// AdminUploadNotifications name the [[notification]] entries that tell the admin about uploads
	AdminUploadNotifications []string `comment:"Default [[notification]] entries for the admins when an account uploads files.\nEach admin can choose destinations on My Account → Messages" displayname:"Upload Notifications" toml:"admin_upload_notifications"`
}

// ExternalTools are the [general] settings of the programs and services the app calls.
type ExternalTools struct {
	// FfprobePath specifies the folder containing the ffprobe executable
	// Used for media analysis
	FfprobePath string `comment:"Folder containing the ffprobe executable for media file analysis.\nThe executable name is appended automatically" displayname:"FFprobe Folder" longcomment:"Folder containing the ffprobe executable for media file analysis.\nThe executable name (ffprobe / ffprobe.exe) is appended automatically; ffmpeg is looked up in the same folder for MP4 tagging.\nFfprobe is part of FFmpeg and is used to extract media file information.\nRequired for video duration, codec, and quality detection.\nDownload FFmpeg from: https://ffmpeg.org/download.html\nExample: '/usr/bin' or 'C:\\FFmpeg\\bin'\nDefault: empty (ffprobe is searched in PATH)" toml:"ffprobe_path"`

	// MediainfoPath specifies the folder containing the mediainfo executable
	// Used as an alternative to ffprobe for media analysis
	MediainfoPath string `comment:"Folder containing the MediaInfo executable for media file analysis.\nThe executable name is appended automatically" displayname:"MediaInfo Folder" longcomment:"Folder containing the MediaInfo executable for media file analysis.\nThe executable name (mediainfo / mediainfo.exe) is appended automatically.\nMediaInfo is an alternative to ffprobe for extracting media information.\nSome users prefer it for certain file formats or analysis accuracy.\nDownload from: https://mediaarea.net/en/MediaInfo/Download\nExample: '/usr/bin' or 'C:\\MediaInfo'\nDefault: empty (mediainfo is searched in PATH)" toml:"mediainfo_path"`

	// MetaflacPath specifies the path to the metaflac executable
	// Used for writing FLAC audio file tags
	MetaflacPath string `comment:"Absolute path to the metaflac executable for FLAC tag editing.\nSpecifying the full path improves performance" displayname:"Metaflac Executable Path" longcomment:"Absolute path to the metaflac executable for FLAC audio tag editing.\nSpecifying the full path improves performance by avoiding PATH searches.\nMetaflac is part of the FLAC reference implementation and is used to read/write FLAC metadata.\nRequired for writing tags to FLAC audio files (reading works without it).\nDownload FLAC tools from: https://xiph.org/flac/download.html\nExample: '/usr/bin/metaflac' or 'C:\\FLAC\\metaflac.exe'\nDefault: 'metaflac' (searches in PATH)" toml:"metaflac_path"`

	// UseMediainfo specifies whether to use mediainfo instead of ffprobe for media analysis
	UseMediainfo bool `comment:"Use MediaInfo instead of ffprobe as the primary media analysis tool.\nWhen true, MediaInfo is used" displayname:"Use MediaInfo Over FFprobe" longcomment:"Use MediaInfo instead of ffprobe as the primary media analysis tool.\nWhen true, MediaInfo is used for all media file analysis tasks.\nWhen false, ffprobe (FFmpeg) is used for media analysis.\nMediaInfo may provide different information or work better with certain formats.\nRequires mediainfo_path to be properly configured.\nDefault: false (use ffprobe)" toml:"use_mediainfo"`

	// UseMediaFallback specifies whether to use mediainfo as a fallback if ffprobe fails
	UseMediaFallback bool `comment:"Use MediaInfo as a backup when ffprobe fails to analyze media files.\nWhen true, if ffprobe" displayname:"Use MediaInfo As Fallback" longcomment:"Use MediaInfo as a backup when ffprobe fails to analyze media files.\nWhen true, if ffprobe fails, MediaInfo will be tried automatically.\nProvides redundancy for media analysis in case one tool fails.\nUseful when dealing with problematic or unusual file formats.\nRequires both ffprobe_path and mediainfo_path to be configured.\nDefault: false (no fallback)" toml:"use_media_fallback"`

	// UnrarPath specifies the path to the unrar executable for unpacking RAR archives
	UnrarPath string `comment:"Absolute path to the unrar executable for extracting RAR archives.\nSpecifying the full path improves performance" displayname:"Unrar Executable Path" longcomment:"Absolute path to the unrar executable for extracting RAR archives.\nSpecifying the full path improves performance by avoiding PATH searches.\nRequired for unpacking RAR archives before media file organization.\nDownload from: https://www.rarlab.com/download.htm\nExample: '/usr/bin/unrar' or 'C:\\Program Files\\WinRAR\\unrar.exe'\nDefault: 'unrar' (search in PATH)" toml:"unrar_path"`

	// SevenZipPath specifies the path to the 7z executable for unpacking various archive formats
	SevenZipPath string `comment:"Absolute path to the 7z executable for extracting multiple archive formats.\nSpecifying the full path improves performance" displayname:"7-Zip Executable Path" longcomment:"Absolute path to the 7z executable for extracting multiple archive formats.\nSpecifying the full path improves performance by avoiding PATH searches.\nSupports: ZIP, 7Z, RAR, TAR, GZIP, BZIP2, XZ and many other formats.\nRecommended as primary unpacker due to wide format support.\nDownload from: https://www.7-zip.org/download.html\nExample: '/usr/bin/7z' or 'C:\\Program Files\\7-Zip\\7z.exe'\nDefault: '7z' (search in PATH)" toml:"7zip_path"`

	// WhisperURL is the base URL of a Whisper ASR webservice used to detect
	// the spoken language of untagged audio tracks
	WhisperURL string `comment:"Base URL of a Whisper ASR webservice for detecting the spoken language of audio tracks.\nEmpty disables" displayname:"Whisper Service URL" longcomment:"Base URL of a Whisper ASR webservice for detecting the spoken language of audio tracks.\nUsed by [[paths]] entries with detect_audio_language enabled (Configuration > Paths: Detect Audio Language; not a media setting),\nfor audio tracks without a language tag (or tagged und).\nRecommended container: onerahmet/openai-whisper-asr-webservice with ASR_ENGINE=faster_whisper and ASR_MODEL=small.\nffmpeg must be available next to ffprobe or in PATH.\nExample: 'http://192.168.1.10:9000'\nDefault: empty (no language detection)" toml:"whisper_url"`

	// HeadlessChromeURL is the base URL of a browserless headless Chrome that
	// loads the pages of chart, bestseller and htmlxpath scrapes
	HeadlessChromeURL string `comment:"Base URL of a headless Chrome (browserless) that loads chart, bestseller and htmlxpath scraper pages.\nEmpty fetches them directly" displayname:"Headless Chrome URL" longcomment:"Base URL of a headless Chrome service with the browserless /content API (e.g. container ghcr.io/browserless/chromium).\nWhen set, musiccharts and bookbestsellers lists, htmlxpath movie scraper lists and htmlxpath series scrapers\nload their pages through it instead of a direct HTTP request,\nfor sites that only serve a real browser.\nExample: 'http://192.168.1.59:9222'\nDefault: empty (direct request)" toml:"headless_chrome_url"`

	// YtdlpPath is the yt-dlp executable of External Sites
	YtdlpPath string `comment:"Path to the yt-dlp executable for External Sites. Default: yt-dlp from PATH" displayname:"yt-dlp Executable Path" longcomment:"Path to yt-dlp (github.com/yt-dlp/yt-dlp), used by [[sites]] (Library Tasks > External Sites) to search and download. ffmpeg must be in PATH too (merging, audio extraction).\nKeep it current (yt-dlp -U): sites change often.\nDefault: empty (yt-dlp from PATH)" toml:"ytdlp_path"`

	// AIImageURL is the OpenAI-compatible images API of the photo editor's
	// edit by prompt
	AIImageURL string `comment:"OpenAI-compatible images API for the photo editor's AI edit by prompt.\nEmpty disables" displayname:"AI Image Editing URL" longcomment:"Base URL of an OpenAI-compatible images API (POST <url>/images/edits) for the photo editor's 'AI edit': describe a change and the picture comes back edited.\nThe picture is sent to this service. OpenAI: 'https://api.openai.com/v1' with ai_image_model 'gpt-image-1'; a compatible self-hosted server (e.g. stable-diffusion.cpp's sd-server, see the wiki's Photos page) keeps pictures at home: 'http://192.168.1.10:1234/v1'.\nExample: 'https://api.openai.com/v1'\nDefault: empty (no AI edit)" toml:"ai_image_url"`

	// AIImageKey is the API key of ai_image_url
	AIImageKey string `comment:"API key for ai_image_url (sent as Bearer token). Empty: none" displayname:"AI Image Editing API Key" longcomment:"API key for ai_image_url, sent as 'Authorization: Bearer <key>'. OpenAI: a key from platform.openai.com (the edits are billed to it). Empty for a server without keys.\nDefault: empty" toml:"ai_image_key"`

	// AIImageModel is the model of ai_image_url
	AIImageModel string `comment:"Model for the AI edit, e.g. gpt-image-1. Empty: the service's default" displayname:"AI Image Editing Model" longcomment:"Model name sent with each AI edit. OpenAI: 'gpt-image-1' (or 'gpt-image-1-mini', 'dall-e-2'); for other servers the name of the model they serve.\nDefault: empty (the service's default)" toml:"ai_image_model"`

	// UnzipPath specifies the path to the unzip executable for unpacking ZIP archives
	UnzipPath string `comment:"Absolute path to the unzip executable for extracting ZIP archives.\nSpecifying the full path improves performance" displayname:"Unzip Executable Path" longcomment:"Absolute path to the unzip executable for extracting ZIP archives.\nSpecifying the full path improves performance by avoiding PATH searches.\nUsed as fallback for ZIP files if 7-Zip is not available.\nAvailable on most Unix-like systems by default.\nExample: '/usr/bin/unzip' or 'C:\\Windows\\System32\\tar.exe'\nDefault: 'unzip' (search in PATH)" toml:"unzip_path"`

	// TarPath specifies the path to the tar executable for unpacking TAR archives
	TarPath string `comment:"Absolute path to the tar executable for extracting TAR, TAR.GZ, TAR.BZ2 archives.\nSpecifying the full path improves performance" displayname:"Tar Executable Path" longcomment:"Absolute path to the tar executable for extracting TAR, TAR.GZ, TAR.BZ2 archives.\nSpecifying the full path improves performance by avoiding PATH searches.\nUsed for TAR-based archives including compressed variants.\nAvailable on most Unix-like systems and modern Windows.\nExample: '/usr/bin/tar' or 'C:\\Windows\\System32\\tar.exe'\nDefault: 'tar' (search in PATH)" toml:"tar_path"`

	// RclonePath is the rclone executable of the backup targets.
	RclonePath string `comment:"Absolute path to the rclone executable for the backup targets ([[backup]]).\nEmpty: rclone is searched in PATH" displayname:"Rclone Executable Path" longcomment:"rclone (rclone.org) copies the files of the backup targets to cloud storages: S3 and S3-compatible (MinIO, Wasabi, Backblaze B2, ...), SFTP, FTP, WebDAV, Google Drive, OneDrive, Box, Azure Blob and many more.\nThe Docker image contains it: leave this empty there. Enter a path only for another rclone binary, e.g. one in a mounted folder.\nExample: '/config/rclone'\nDefault: empty (rclone in PATH)" toml:"rclone_path"`

	// RcloneConfig is the rclone.conf with the remotes of the backup targets.
	RcloneConfig string `comment:"rclone's configuration file with the remotes of the backup targets.\nEmpty: config/rclone.conf (rclone's default ~/.config/rclone/rclone.conf if only that one exists)" displayname:"Rclone Config File" longcomment:"The file rclone keeps its remotes in: create them on the Backup configuration page (Cloud storages) or with 'rclone config', and use them in the backup targets as 'remote:path'.\nRemotes that log in through a browser (Google Drive, OneDrive, Box) need a token from 'rclone authorize <type>' on a computer with a browser; the Backup page says how.\nExample: '/config/rclone.conf'\nDefault: empty (config/rclone.conf next to the app's config, or rclone's default file if only that one exists)" toml:"rclone_config"`

	// FpcalcPath specifies the path to the fpcalc executable for audio fingerprinting
	FpcalcPath string `comment:"Absolute path to the fpcalc (chromaprint) executable for audio fingerprinting.\nSpecifying the full path improves performance" displayname:"Fpcalc Executable Path" longcomment:"Absolute path to the fpcalc (chromaprint) executable for audio fingerprinting.\nSpecifying the full path improves performance by avoiding PATH searches.\nRequired for AcoustID audio identification and music fingerprinting.\nDownload chromaprint from: https://acoustid.org/chromaprint\nExample: '/usr/bin/fpcalc' or 'C:\\chromaprint\\fpcalc.exe'\nDefault: 'fpcalc' (search in PATH)" toml:"fpcalc_path"`
}

// FileHandling are the [general] settings of moving files and parsing names.
type FileHandling struct {
	// MoveBufferSizeKB defines buffer size in KB to use if file buffer copy enabled - default: 1024
	MoveBufferSizeKB int `comment:"File buffer size in kilobytes for file operations.\nLarger buffers can improve file copy/move performance but use more RAM" displayname:"File Buffer Size KB" longcomment:"File buffer size in kilobytes for file operations.\nLarger buffers can improve file copy/move performance but use more RAM.\nUseful when moving large files or working with network storage.\nRecommended range: 64-4096 KB depending on system and storage type.\nDefault: 1024" toml:"move_buffer_size_kb"`

	// DisableParserStringMatch defines whether to disable string matching in parsers - default: false
	DisableParserStringMatch bool `comment:"Disable string-based parsing and use only regex for field matching.\nWhen true, only regex patterns are used for file identification" displayname:"Disable String Matching Parser" longcomment:"Disable string-based parsing and use only regex for field matching.\nWhen true, only regex patterns are used to identify release information.\nThis may decrease performance but can increase parsing accuracy.\nUseful when string matching produces too many false positives.\nWhen false, both string matching and regex are used (faster).\nDefault: false (use both string matching and regex)" toml:"disable_parser_string_match"`

	// UseFileBufferCopy defines whether to use buffered file copy - default: false
	UseFileBufferCopy bool `comment:"Enable buffered file copying for potentially improved performance.\nWhen true, files are copied using a buffer of configured size" displayname:"Use Buffered File Copy" longcomment:"Enable buffered file copying for potentially improved performance.\nWhen true, files are copied using a buffer of configured size.\nMay improve performance on some systems but not recommended generally.\nCan cause issues with network storage or slow drives.\nBuffer size is controlled by move_buffer_size_kb setting.\nDefault: false (not recommended)" toml:"use_file_buffer_copy"`

	// MinFreeSpaceGB is the space kept free on the library drives
	MinFreeSpaceGB uint16 `comment:"Free space in GB to keep on the library drives (0 = no check)" displayname:"Minimum Free Space (GB)" longcomment:"Free space in GB the library drives keep: no release is sent to the download client while the first data path of its media group has less, and no file is copied into the library when less would remain.\nMoves on the same drive need no space and always run.\nDefault: 0 (no check)" toml:"min_free_space_gb"`

	// StorageLowSpacePercent and StorageCriticalSpacePercent are the alert thresholds
	StorageLowSpacePercent      int `comment:"Free space in percent below which a folder gets a low-space alert.\nDefault: 10" displayname:"Low Space Alert (%)"      longcomment:"The scheduled storage check (interval_storage_check of the Default scheduler) and the Storage Health page warn when a folder's drive has less free space than this, in percent of its size.\nA [[paths]] entry can set its own limit (storage_low_space_percent there).\nDefault: 10"                     toml:"storage_low_space_percent"`
	StorageCriticalSpacePercent int `comment:"Free space in percent below which a folder gets a critical alert.\nDefault: 5"   displayname:"Critical Space Alert (%)" longcomment:"The scheduled storage check (interval_storage_check of the Default scheduler) and the Storage Health page report a folder as critical when its drive has less free space than this, in percent of its size.\nA [[paths]] entry can set its own limit (storage_critical_space_percent there).\nDefault: 5" toml:"storage_critical_space_percent"`
}

// ImdbConfig defines the configuration for the IMDb indexer.
type ImdbConfig struct {
	// Indexedtypes is an array of strings specifying the types of IMDb media to import
	// Valid values are 'movie', 'tvMovie', 'tvmovie', 'tvSeries', 'tvseries', 'video'
	// Default is empty array which imports nothing
	Indexedtypes []string `comment:"Specify which types of media to import from the IMDB database.\nThis controls what content types" displayname:"Media Types To Index" longcomment:"Specify which types of media to import from the IMDB database.\nThis controls what content types are downloaded and indexed locally.\nValid options:\n- 'movie': Feature films and theatrical releases\n- 'tvMovie': Made-for-TV movies and TV films\n- 'tvSeries': TV shows, series, and episodic content\n- 'video': Direct-to-video releases, web series, shorts\nExample: ['movie', 'tvSeries'] to import only movies and TV shows\nLeave empty to disable IMDB indexing entirely\nWarning: Importing all types requires significant disk space (10+ GB)" multiline:"true" toml:"indexed_types"`

	// Indexedlanguages is an array of strings specifying the languages to use for titles
	// Examples: "DE", "GB", "US" (IMDb writes the United Kingdom as GB; UK is read as GB)
	// Include '' or '\N' for global titles
	// Default is empty array which imports all languages
	Indexedlanguages []string `comment:"Filter IMDB titles by language/region to reduce database size.\nSpecify which languages and regions you want" displayname:"Languages To Index" longcomment:"Filter IMDB titles by language/region to reduce database size.\nSpecify which languages and regions you want to include in your local IMDB index.\nUse standard region codes for language variants:\n- 'US': English (United States)\n- 'GB' or 'UK': English (United Kingdom)\n- 'DE': German titles\n- 'FR': French titles\n- 'ES': Spanish titles\n- '': Include titles without specific language designation (original/international)\nExample: ['US', 'GB', ''] for English titles plus international\nLeave empty to import all languages (requires more storage)" multiline:"true" toml:"indexed_languages"`

	// Indexfull is a boolean specifying whether to index all available IMDb data
	// or only the bare minimum
	// Default is false
	Indexfull bool `comment:"Import complete IMDB dataset versus minimal data for basic functionality.\nWhen true, imports comprehensive data including" displayname:"Import Complete Dataset" longcomment:"Import complete IMDB dataset versus minimal data for basic functionality.\nWhen true, imports comprehensive data including cast, crew, ratings, plots, etc.\nWhen false, imports only essential data needed for media matching and identification.\nFull indexing provides richer metadata but requires significantly more:\n- Disk space: 50+ GB vs 2-5 GB for minimal\n- RAM usage: 4+ GB vs 1-2 GB during import\n- Import time: Hours vs minutes\nRecommended: false unless you need comprehensive IMDB metadata\nDefault: false (minimal data only)" toml:"index_full"`

	// ImdbIDSize is an integer specifying the number of expected entries in the IMDb database
	// Default is 12000000
	ImdbIDSize int `comment:"Estimated total number of entries in the IMDB database for memory pre-allocation.\nThis helps optimize memory" displayname:"Expected Database Entry Count" longcomment:"Estimated total number of entries in the IMDB database for memory pre-allocation.\nThis helps optimize memory allocation during the import process.\nShould be set higher than the actual expected number of entries.\nIMDB contains approximately:\n- 10+ million titles (all types)\n- 12+ million entries when including episodes\nIncreasing this value uses more memory but prevents reallocations.\nDecreasing saves memory but may cause performance issues if too low.\nRecommended range: 10,000,000 - 15,000,000\nDefault: 12,000,000" toml:"imdbid_size"`

	// UseMemory is a boolean specifying whether to store the IMDb DB in RAM during generation
	// At least 2GB RAM required. Highly recommended.
	// Default is false
	UseMemory bool `comment:"Store the entire IMDB database in RAM during import for dramatically faster processing.\nWhen true, the complete dataset is loaded into memory during import" displayname:"Store Database In RAM" longcomment:"Store the entire IMDB database in RAM during import for dramatically faster processing.\nWhen true, the complete dataset is loaded into memory during import.\nThis provides significant performance improvements but requires substantial RAM.\nMemory requirements:\n- Minimal import: 0,5-2 GB RAM\n- Full import: 1-4 GB RAM\nBenefits: 10-50x faster import times, reduced disk I/O\nDrawbacks: High memory usage, system may become unresponsive if insufficient RAM\nHighly recommended if you have sufficient available memory\nDefault: false (use disk-based processing)" toml:"use_memory"`
}

// MediaConfig defines the configuration for media types like series and movies.
type MediaConfig struct {
	// Series defines the configuration for all series media types
	Series []MediaTypeConfig `comment:"Configuration definitions for all your TV series and episodic content.\nEach entry defines a separate media" displayname:"TV Series Media Groups" longcomment:"Configuration definitions for all your TV series and episodic content.\nEach entry defines a separate media group with its own settings for:\n- Quality profiles and search preferences\n- Storage paths and file organization\n- Indexers and download clients to use\n- Notification settings for new episodes\n- List integrations and metadata sources\nYou can create multiple series groups for different types:\n- Regular TV shows, anime, documentaries, etc.\n- Different quality requirements (4K vs HD)\n- Separate storage locations or indexers\nExample: Create 'tv-hd' and 'tv-4k' groups with different quality profiles" toml:"series"`
	// Movies defines the configuration for all movies media types
	Movies []MediaTypeConfig `comment:"Configuration definitions for all your movie collections and film content.\nEach entry defines a separate media" displayname:"Movie Media Groups" longcomment:"Configuration definitions for all your movie collections and film content.\nEach entry defines a separate media group with its own settings for:\n- Quality profiles and search preferences\n- Storage paths and file organization\n- Indexers and download clients to use\n- Notification settings for new releases\n- List integrations and metadata sources\nYou can create multiple movie groups for different purposes:\n- Different genres (action, documentaries, foreign films)\n- Quality tiers (4K, HD, standard definition)\n- Separate storage locations or collection types\nExample: Create 'movies-4k' and 'movies-hd' groups with different storage paths" toml:"movies"`
	// Books, AudioBooks and Music are the book, audiobook and music groups.
	// Files written before these tags read [[media.Books]] etc.; the decoder
	// matches keys case-insensitively, so those still load.
	Books      []MediaTypeConfig `comment:"Book groups: lists, quality, search, download and naming of e-books"         displayname:"Book Groups"      toml:"books"`
	AudioBooks []MediaTypeConfig `comment:"Audiobook groups: lists, quality, search, download and naming of audiobooks" displayname:"Audiobook Groups" toml:"audiobooks"`
	Music      []MediaTypeConfig `comment:"Music groups: artist and album lists, quality, search, download and tagging" displayname:"Music Groups"     toml:"music"`
	// Pictures are folders of pictures for the Photos page; they are not
	// downloaded, only scanned (not media groups of the download jobs).
	Pictures []MediaTypeConfig `comment:"Picture groups for the Photos page: data are the picture folders ([[paths]]), scanned with their subfolders.\nNothing is downloaded" displayname:"Picture Groups" longcomment:"Picture groups for the Photos page; accounts see a group when picture_<name> is among their media groups.\ndata: the [[paths]] with the pictures (JPEG, PNG, GIF, WebP, AVIF, HEIC/HEIF, TIFF, BMP), scanned with all their subfolders, which are the albums. Files are only read, never changed.\nOf the path, blocked skips folders and files whose path contains one of its words, min_size skips smaller files (MB).\nQuality, scheduler, lists and naming are not used." toml:"pictures"`
	// Games are game collections for the Games page (ROMs played in the browser).
	Games []MediaTypeConfig `comment:"Game groups for the Games page: data are the game folders ([[paths]]), data_import the folders of finished downloads" displayname:"Game Groups" longcomment:"Game groups for the Games page; accounts see a group when game_<name> is among their media groups.\ndata: the [[paths]] with games. A folder with one subfolder per system (snes, n64, gba, segaMD, psx, ... each with the ROMs in it or in roms/, BIOS files in bios/<system>.zip) is a ROM folder; any other folder holds one ZIP per game and its system comes from the folder name (dos, win3x, win9x, scummvm, dreamm, ...). In the browser ROMs play with EmulatorJS, DOS games with DOSBox, ScummVM games with ScummVM, Windows games with Boxedwine; the others are listed for download.\ntemplate_quality: wanted games are searched on the indexers of this [[quality]] with its categories_indexer and sent to its template_downloader (category_downloader; a drone downloader writes to template_path_nzb).\ndata_import: the [[paths]] where the download client puts finished downloads; they are moved into the first fitting data folder.\nnaming: the name of an imported game, e.g. '{{.Game.Title}} ({{.Game.Year}})' (fields: Title, Year, System, SystemTitle, Region, Release); empty: zipped PC games and multi-file dumps are named Title (Year), a single ROM keeps its file name.\nScheduler and lists are not used." toml:"games"`
	// Comics are comic and manga groups, handled like books: lists, search, download, sorting in.
	Comics []MediaTypeConfig `comment:"Comic and manga groups: like books, with lists, quality, search, download and naming; read in the Library" displayname:"Comic Groups" longcomment:"Comic and manga groups work like the book groups: their lists bring the wanted comics (Comic Vine volumes, AniList manga), the indexers of the quality profile are searched, downloads are sorted into the data folders with the naming template, and the Library reads them in the browser (CBZ, CBR, CB7 page by page, PDF and EPUB in the reader). One comic is an issue, a volume or a collected edition.\nAccounts see a group when comic_<name> is among their media groups." toml:"comics"`
}

// MediaTypeConfig defines the configuration for a media type like movies or series.
type MediaTypeConfig struct {
	// Name is the name of the media group - keep it unique
	Name string `comment:"Unique identifier name for this media group configuration.\nThis name is used throughout the application to" displayname:"Media Group Name" longcomment:"Unique identifier name for this media group configuration.\nThis name is used throughout the application to reference this specific media setup.\nMust be unique across all media groups (both series and movies).\nChoose descriptive names that indicate the purpose or characteristics:\n- Content type: 'anime', 'documentaries', 'foreign-films'\n- Quality tier: 'movies-4k', 'tv-hd', 'series-sd'\n- Storage location: 'nas-movies', 'local-tv'\nUsed in logs, web interface, and when configuring other sections.\nExample: 'movies-uhd' for a 4K movie collection" toml:"name"`

	// DisplayName is the name the end-user pages show for the group
	DisplayName string `comment:"Name the end-user pages (Library, Photos, Games, Calendar) and the apps show for this group.\nEmpty: the name" displayname:"Display Name" longcomment:"The name accounts see for this media group on the Library, Photos and Games pages, in the Calendar and in the apps (Jellyfin, DLNA, ...), e.g. 'Movies (English)' instead of EN. The admin pages keep the name (movie_EN).\nEmpty: the name" toml:"display_name"`

	// Precache selects the caches the scheduled precache job builds for this group.
	// DisableDownload, DisableShare and DisableFileDelete switch these off for
	// every account (admins too); an account's own rights still apply.
	DisableDownload   bool `comment:"Nobody downloads files of this group (Library, Photos, Games, share links, apps). Default: false" displayname:"Disable Downloads"     longcomment:"Switches downloading off for this group, for every account including admins: the Library's Download, the downloads of Photos and Games, download share links, the originals of picture share links and galleries, WebDAV's picture folders, and the downloads of the Jellyfin, Subsonic and Audiobookshelf apps. Playing and viewing stay. An account without the download right can't download in any group.\nDefault: false" toml:"disable_download"`
	DisableShare      bool `comment:"Nobody creates share links of this group. Default: false"                          displayname:"Disable Sharing"       longcomment:"Switches share links off for this group, for every account including admins. Existing links keep working until they expire (delete them under Shared Links). An account without the share right can't share in any group.\nDefault: false"                                                                                 toml:"disable_share"`
	DisableFileDelete bool `comment:"Nobody deletes files of this group from the Library. Default: false"               displayname:"Disable File Deletion" longcomment:"Switches the Library's 'Delete with the files' (entries, episodes and files) off for this group, for admins too; removing entries from the lists keeps working and the files stay on disk.\nDefault: false"                                                                                                                toml:"disable_file_delete"`

	// ArchivePath is the folder Stale Media moves the group's entries to.
	ArchivePath string `comment:"Folder that Stale Media (Library Tasks) moves this group's unwatched entries to.\nEmpty: no archive, only delete" displayname:"Archive Folder" longcomment:"Folder that Library Tasks → Stale Media moves entries of this group to (movies, series, albums, audiobooks added long ago and not played since).\nThe entry's folder keeps its place below the group's data path, e.g. /archive/movies/Title (2001)/; the entry leaves the list (optionally excluded, so lists don't add it again).\nMay be on another disk or share (the files are copied, then removed). Empty: Stale Media only offers delete.\nDefault: empty" toml:"archive_path"`

	Precache []string `comment:"Caches to build for this group in the Precache Media Files job. Empty: on demand." displayname:"Precache" longcomment:"Build selected media caches in the separate Precache Media Files job. Options depend on the group type. TOML values: covers, gamecovers, karaoke, photos, subs, sprites. Example: ['covers', 'sprites']. Karaoke uses the configured separation service and keeps an instrumental of every song of the group: about as much space as the music itself; a retention for karaoke in cache_keep_days removes the ones not played." toml:"precache"`

	// IntroVideo is a video the player shows before each video of the group.
	IntroVideo string `comment:"Video file(s) the player shows before each movie or episode of the group (skippable): ',' one after another, '|' one at random.\nEmpty: none" displayname:"Intro Video" longcomment:"Full path of a video file the player shows before each movie or episode of this group that starts from its beginning (not when resuming, casting or over AirPlay). It can be skipped. Use a format browsers play as it is (MP4 with H.264 and AAC).\nSeveral videos: ',' plays them one after another, '|' picks one of them at random each time; missing files are left out.\nEmpty: no intro.\nExamples: '/data/intros/cinema.mp4', '/data/intros/a.mp4|/data/intros/b.mp4', '/data/intros/trailer1.mp4|/data/intros/trailer2.mp4,/data/intros/cinema.mp4'" toml:"intro_video"`

	// NamePrefix is not set in the TOML config
	NamePrefix string `toml:"-"`

	IsType uint `toml:"-"`

	// DefaultQuality is the default quality to assume if none was found - keep it low
	DefaultQuality string `comment:"Default quality level to assign when release quality cannot be determined.\nUsed as a fallback when" displayname:"Fallback Quality Level" longcomment:"Default quality level to assign when release quality cannot be determined.\nUsed as a fallback when parsing fails to detect the actual quality.\nShould be set to a conservative (lower) quality to avoid false upgrades.\nMust match one of the qualities defined in your quality profile.\nCommon conservative defaults:\n- For movies: 'HDTV' or 'DVD'\n- For TV series: 'HDTV' or 'WEBDL'\nAvoid using high-end qualities like 'BluRay' or '4K' as defaults.\nExample: 'HDTV' (safe, commonly available quality)" toml:"default_quality"`

	// DefaultResolution is the default resolution to assume if none was found - keep it low
	DefaultResolution string `comment:"Default video resolution to assign when release resolution cannot be determined.\nUsed as a fallback when" displayname:"Fallback Video Resolution" longcomment:"Default video resolution to assign when release resolution cannot be determined.\nUsed as a fallback when parsing fails to detect the actual resolution.\nShould be set to a conservative (lower) resolution to avoid false upgrades.\nMust match one of the resolutions defined in your quality profile.\nCommon conservative defaults:\n- For older content: '480p' or '576p'\n- For modern content: '720p'\nAvoid using high resolutions like '1080p' or '2160p' as defaults.\nExample: '720p' (safe, widely available resolution)" toml:"default_resolution"`

	// Naming is the naming scheme for files - see wiki for details
	Naming string `comment:"File and folder naming template for organized media files. \nDefines how downloaded files will be renamed" displayname:"File Naming Template" longcomment:"File and folder naming template for organized media files. \nDefines how downloaded files will be renamed and organized in your library. \nUses template variables that get replaced with actual media information. \nCommon variables include title, year, quality, resolution, codec, etc. \nDifferent templates for movies vs TV series are typical. \nExample movie template: '{{.Dbmovie.Title}} ({{.Dbmovie.Year}})/{{.Dbmovie.Title}} ({{.Dbmovie.Year}}) [{{.Source.Resolution}} {{.Source.Quality}} {{.Source.Codec}} {{.Source.Audio}}{{if eq .Source.Proper true}} proper{{end}}{{if eq .Source.Extended true}} extended{{end}}] ({{.Source.Imdb}})'\nExample series template: '{{.Dbserie.Seriename}}/Season {{.DbserieEpisode.Season}}/{{.Dbserie.Seriename}} - S{{printf \"%02s\" .DbserieEpisode.Season}}{{range .Episodes}}E{{printf \"%02d\" . }}{{end}} - {{.DbserieEpisode.Title}} [{{.Source.Resolution}} {{.Source.Quality}} {{.Source.Codec}} {{.Source.Audio}}{{if eq .Source.Proper true}} proper{{end}}] ({{.Source.Tvdb}})'\nSee documentation for complete variable list and examples:\nhttps://github.com/Kellerman81/go_media_downloader/wiki/Groups" toml:"naming"`

	// TemplateQuality is the name of the quality template to use
	TemplateQuality string `comment:"Name of the quality profile template to use for this media group.\nReferences a quality configuration" displayname:"Quality Profile Reference" longcomment:"Name of the quality profile template to use for this media group.\nReferences a quality configuration defined in the quality section.\nThe quality profile controls:\n- Preferred video resolutions (720p, 1080p, 4K, etc.)\n- Desired source quality (BluRay, WEB-DL, HDTV, etc.)\n- Audio and video codec preferences\n- Search behavior and upgrade criteria\n- Indexer-specific settings\nMust exactly match the 'name' field of a quality configuration.\nExample: 'uhd-quality' to use a 4K-focused quality profile" toml:"template_quality"`

	// CfgQuality is the parsed quality config (not set in TOML)
	CfgQuality *QualityConfig `toml:"-"`

	// TemplateScheduler is the name of the scheduler template to use
	TemplateScheduler string `comment:"Name of the scheduler template to use for this media group's automated tasks.\nReferences a scheduler" displayname:"Scheduler Template Reference" longcomment:"Name of the scheduler template to use for this media group's automated tasks.\nReferences a scheduler configuration defined in the scheduler section.\nThe scheduler controls:\n- How often to search for missing episodes/movies\n- When to perform quality upgrade scans\n- RSS feed check intervals\n- Maintenance task timing\nMust exactly match the 'name' field of a scheduler configuration.\nLeave empty to use default scheduler behavior.\nExample: 'aggressive-schedule' for frequent searches" toml:"template_scheduler"`

	// CfgScheduler is the parsed scheduler config (not set in TOML)
	CfgScheduler *SchedulerConfig `toml:"-"`

	// MetadataLanguage is the default language for metadata
	MetadataLanguage string `comment:"Language of the metadata translations and of the file names.\nTitles and overviews are fetched in this language as translations" displayname:"Primary Metadata Language" longcomment:"Language of the metadata translations and of the file names.\nTitles, overviews and episode titles are fetched in this language from TMDB, TVDB and Audible as translations; the stored texts stay in the source's default language (English).\nAccounts with this page language see the translations, and the naming uses the translated movie title, series name and episode title where one exists.\nUse standard ISO 639-1 two-letter language codes:\n- 'en': English\n- 'de': German\n- 'fr': French\n- 'es': Spanish\n- 'ja': Japanese\nMetadata sources may not have all languages available.\nExample: 'en' for English metadata" toml:"metadata_language"`

	// MetadataTitleLanguages are the languages to import titles in
	MetadataTitleLanguages []string `comment:"List of language/region codes for importing alternate titles.\nCollects titles in multiple languages to improve release" displayname:"Alternate Title Languages" longcomment:"List of language/region codes for importing alternate titles.\nCollects titles in multiple languages to improve release matching.\nUseful for finding releases with foreign or alternate names.\nUse ISO country/language codes:\n- 'en': English (generic)\n- 'us': English (United States)\n- 'gb' or 'uk': English (United Kingdom)\n- 'de': German titles\n- 'jp': Japanese titles\nMore languages = better release matching but increased processing time.\nExample: ['en', 'us', 'de'] for English and German titles" multiline:"true" toml:"metadata_title_languages"`

	// MetadataTitleLanguagesLen is the number of title languages (not set in TOML)
	MetadataTitleLanguagesLen int `toml:"-"`

	// Structure indicates whether to structure media after download
	Structure bool `comment:"Enable automatic file organization and renaming after download completion.\nWhen true, downloaded files are automatically:\n- Moved" displayname:"Auto File Organization" longcomment:"Enable automatic file organization and renaming after download completion.\nWhen true, downloaded files are automatically:\n- Moved to proper library locations\n- Renamed according to the naming template\n- Organized into appropriate folder structures\n- Have metadata and artwork added\nWhen false, files remain in download location with original names.\nRequires proper path configuration in the data section.\nRecommended: true for organized media libraries\nDefault: false" toml:"structure"`

	// SearchmissingIncremental is the number of entries to process in incremental missing scans
	SearchmissingIncremental uint16 `comment:"Number of missing items to search for in each incremental scan cycle.\nIncremental scans process a" displayname:"Missing Items Per Scan" longcomment:"Number of missing items to search for in each incremental scan cycle.\nIncremental scans process a limited number of items per run to avoid overwhelming indexers.\nLower values are gentler on indexers but take longer to process large backlogs.\nHigher values process backlogs faster but may trigger rate limits.\nBalance based on your indexer limits and how quickly you want missing content found.\nTypical range: 10-50 items per scan\nExample: 20 (process 20 missing items per scheduled scan)\nDefault: 20" toml:"search_missing_incremental"`

	// SearchupgradeIncremental is the number of entries to process in incremental upgrade scans
	SearchupgradeIncremental uint16 `comment:"Number of existing items to check for quality upgrades in each scan cycle.\nIncremental upgrade scans" displayname:"Upgrade Items Per Scan" longcomment:"Number of existing items to check for quality upgrades in each scan cycle.\nIncremental upgrade scans look for better quality versions of existing media.\nLower values reduce indexer load but slower upgrade discovery.\nHigher values find upgrades faster but consume more indexer API calls.\nUpgrade scans are typically less urgent than missing content searches.\nConsider setting lower than search_missing_incremental.\nTypical range: 5-30 items per scan\nExample: 15 (check 15 items for upgrades per scheduled scan)\nDefault: 20" toml:"search_upgrade_incremental"`

	// Data contains the media data configs
	Data    []MediaDataConfig        `comment:"Storage path configurations for this media group.\nDefines where media files will be stored and how" displayname:"Storage Path Configurations" longcomment:"Storage path configurations for this media group.\nDefines where media files will be stored and how they're organized.\nEach entry specifies:\n- Path template reference (from paths section)\n- Minimum and maximum file sizes\n- Upgrade behavior and file management rules\nMultiple data entries allow different storage tiers or locations.\nExample: Separate entries for different quality levels or storage devices.\nRequired: At least one data configuration must be defined." toml:"data"`
	DataMap map[int]*MediaDataConfig `                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               toml:"-"`

	// DataLen is the number of data configs (not set in TOML)
	DataLen int `toml:"-"`

	// DataImport contains media data import configs
	DataImport    []MediaDataImportConfig        `comment:"Configuration for importing existing media files into the library.\nDefines how to scan and process media" displayname:"Import Path Configurations" longcomment:"Configuration for importing existing media files into the library.\nDefines how to scan and process media files already on your system.\nEach entry specifies:\n- Paths to scan for existing media\n- Import behavior and file handling rules\n- Whether to move, copy, or link existing files\nUseful for migrating from other media managers or adding existing collections.\nOptional: Only needed if importing existing media files." toml:"data_import"`
	DataImportMap map[int]*MediaDataImportConfig `                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    toml:"-"`

	// Lists contains media lists configs
	Lists []MediaListsConfig `comment:"External list integrations for automatic media discovery.\nConnects to various sources to automatically add new media" displayname:"External List Integrations" longcomment:"External list integrations for automatic media discovery.\nConnects to various sources to automatically add new media to your wanted list.\nEach entry can reference:\n- List template configurations (from lists section)\n- IMDB lists, Trakt lists, RSS feeds\n- Custom lists and watchlists\nAllows automatic discovery of new releases based on your preferences.\nOptional: Only needed if using automatic list-based media discovery." toml:"lists"`

	// ListsMap is a map of the lists configs (not set in TOML)
	ListsMap    map[string]*MediaListsConfig `toml:"-"`
	ListsMapIdx map[string]int               `toml:"-"`

	// ListsQu is the quality from the lists config (not set in TOML)
	ListsQu string `toml:"-"`

	// ListsLen is the number of lists configs (not set in TOML)
	ListsLen int `toml:"-"`

	// ListsQualities are the quality strings from lists (not set in TOML)
	ListsQualities []string `toml:"-"`

	// ListsNames is a pre-computed slice of all list names — avoids re-allocating
	// []string{cfgp.Lists[i].Name} on every call to FindDb*ByArtistFirst* / FindDb*ByAuthorFirst*.
	ListsNames []string `toml:"-"`

	// Notification contains notification configs
	Notification []MediaNotificationConfig `comment:"Notification settings for this specific media group.\nDefines how and when you'll be alerted about media" displayname:"Notification Configurations" longcomment:"Notification settings for this specific media group.\nDefines how and when you'll be alerted about media events.\nEach entry can reference:\n- Notification template configurations (from [notification] section)\n- Events to notify about (downloads, upgrades, failures)\n- Specific notification channels (Pushover, email, webhooks)\nAllows different notification preferences per media type.\nOptional: Only needed if you want notifications for this media group." toml:"notification"`

	// SubtitleLanguages are the subtitles fetched for imported files
	SubtitleLanguages []string `comment:"Subtitle languages to download for imported movies and episodes (ISO 639-1, e.g. en, de)" displayname:"Subtitle Languages" longcomment:"After a movie or episode was imported, a subtitle of each of these languages that isn't beside the file yet is downloaded from OpenSubtitles.com (opensubtitles_api_key in [general]) and saved as NAME.LANGUAGE.srt.\nExample: ['en', 'de']\nDefault: [] (none)" toml:"subtitle_languages"`

	// AudibleRegion specifies the Audible marketplace region for audiobook metadata
	// Valid values: us, uk, ca, au, de, fr, it, es, in, jp
	AudibleRegion string `comment:"Audible marketplace region for audiobook metadata lookups.\nDetermines which Audible catalog to search" displayname:"Audible Region" longcomment:"Audible marketplace region for audiobook metadata lookups.\nDetermines which Audible catalog to search for audiobook information.\nValid options:\n- 'us': United States (audible.com)\n- 'uk': United Kingdom (audible.co.uk)\n- 'ca': Canada (audible.ca)\n- 'au': Australia (audible.com.au)\n- 'de': Germany (audible.de)\n- 'fr': France (audible.fr)\n- 'it': Italy (audible.it)\n- 'es': Spain (audible.es)\n- 'in': India (audible.in)\n- 'jp': Japan (audible.co.jp)\nUsed for audiobook media types to match regional catalogs.\nDefault: 'us' (United States)" toml:"audible_region"`

	// Jobs To Run
	Jobs map[string]func(uint32, context.Context) error `json:"-" toml:"-"`
}

// MediaDataConfig is a struct that defines configuration for media data.
type MediaDataConfig struct {
	// TemplatePath is the template to use for the path
	TemplatePath string `comment:"Name of the path configuration template to use for media storage.\nReferences a path configuration defined" displayname:"Storage Path Template" longcomment:"Name of the path configuration template to use for media storage.\nReferences a path configuration defined in the paths section.\nThe path template controls:\n- Root storage directory for this media\n- File extensions and size limits\n- File organization and naming rules\n- Upgrade and cleanup behavior\nMust exactly match the 'name' field of a paths configuration.\nDifferent data entries can use different path templates for storage tiers.\nExample: 'movies-4k-storage' for a high-capacity 4K movie path" toml:"template_path"`
	// CfgPath is a pointer to PathsConfig
	CfgPath *PathsConfig `toml:"-"`
	// AddFound indicates if entries not in watched media should be added if found
	// Default is false
	AddFound bool `comment:"Automatically add discovered media to your wanted list when found during scans.\nWhen true, media files" displayname:"Auto Add Discovered Media" longcomment:"Automatically add discovered media to your wanted list when found during scans.\nWhen true, media files found in this storage path are automatically added to tracking.\nUseful for discovering media that was added outside the application.\nWhen false, only manually added or list-imported media is tracked.\nHelps build your library from existing collections or shared storage.\nRequires add_found_list to specify which list to add discoveries to.\nDefault: false (manual management only)" toml:"add_found"`
	// AddFoundList is the list name that found entries should be added to
	AddFoundList string `comment:"Name of the list where automatically discovered media should be added.\nSpecifies which list configuration to" displayname:"Discovery Target List" longcomment:"Name of the list where automatically discovered media should be added.\nSpecifies which list configuration to use when add_found is enabled.\nMust reference a list defined in the lists section of this media group.\nThe list determines:\n- Metadata sources and update behavior\n- Search and upgrade preferences\n- Quality requirements for discovered media\nRequired when add_found is true, ignored when false.\nExample: 'discovered-movies' for a list dedicated to found media" toml:"add_found_list"`

	// EnableUnpacking enables automatic unpacking of archives before media file processing
	EnableUnpacking bool `comment:"Enable automatic unpacking of archives (RAR, ZIP, 7Z, TAR, etc.) before media file organization.\nWhen true, archives found" displayname:"Enable Archive Unpacking" longcomment:"Enable automatic unpacking of archives (RAR, ZIP, 7Z, TAR, etc.) before media file organization.\nWhen true, archives found in the source path are automatically extracted before scanning for media files.\nSupported formats: RAR, ZIP, 7Z, TAR, TAR.GZ, TAR.BZ2, TAR.XZ, GZIP, BZIP2, XZ\nRequires appropriate unpacking tools to be configured in the general section.\nExtracted files are placed in a temporary directory within the source folder.\nOriginal archives are preserved after extraction.\nDefault: false (no automatic unpacking)" toml:"enable_unpacking"`

	// WriteRenameLog enables writing a rename log file after media file organization
	WriteRenameLog bool `comment:"Write a _rename_log.txt file into the target folder after organization.\nDocuments original and new filenames" displayname:"Write Rename Log" longcomment:"Write a _rename_log.txt file into the target folder after organization.\nDocuments original and new filenames for all moved files including the main media file and additional files (subtitles, NFOs, etc.).\nUseful for tracking what was renamed during organization.\nThe log includes a timestamp, media title, source and target paths, and a list of old to new filename mappings.\nDefault: false (no rename log)" toml:"write_rename_log"`

	// EmbedArt enables downloading and embedding cover art into audio file tags during organization.
	EmbedArt bool `comment:"Download and embed cover art into audio file tags during organization.\nFetches cover art from the database cover URL and embeds it into MP3, FLAC, and OGG files." displayname:"Embed Cover Art" longcomment:"Download and embed cover art into audio file metadata tags during organization.\nFetches cover art from the database cover URL (from Audible/Amazon CDN) and embeds it\ninto the audio files using ID3v2 APIC frames (MP3), FLAC picture blocks, or OGG METADATA_BLOCK_PICTURE.\nThe cover URL must already be stored in the database from the import step.\nDefault: false" toml:"embed_art"`

	// EmbedLyrics enables fetching and embedding plain-text lyrics into audio file tags during organization.
	// Lyrics are fetched from LyricsOVH then LRCLIB (both free, no API key required).
	// They are written to the USLT frame (MP3) or LYRICS Vorbis comment (FLAC/OGG) and are never stored in the database.
	EmbedLyrics bool `comment:"Fetch and embed lyrics into audio file tags during organization.\nTries LyricsOVH then LRCLIB (both free, no API key needed).\nWritten to USLT (MP3) or LYRICS tag (FLAC/OGG). Not stored in the database." displayname:"Embed Lyrics" longcomment:"Fetch plain-text song lyrics from free public APIs and embed them into audio file tags during organization.\nSources tried in order:\n  1. LyricsOVH (api.lyrics.ovh) — no API key required\n  2. LRCLIB (lrclib.net)        — no API key required\nLyrics are written to:\n  MP3:  ID3v2 USLT (Unsynchronised Lyrics) frame\n  FLAC: LYRICS Vorbis comment\n  OGG:  LYRICS Vorbis comment\nLyrics are NOT stored in the local database — they are re-fetched on each re-tag.\nDefault: false" toml:"embed_lyrics"`

	// SkipSeriesTrackMatch disables chapter/track count matching for audiobooks that belong to a series.
	SkipSeriesTrackMatch bool `comment:"Disable chapter count matching for audiobooks that belong to a series.\nUseful for series like Die drei Fragezeichen where downloads have different file counts than the DB." displayname:"Skip Series Track Match" longcomment:"Disable chapter/track count matching for audiobooks that belong to a series.\nAudiobook series episodes (e.g. Die drei Fragezeichen, Benjamin Blümchen) often have\ndifferent file counts depending on the download source vs. the Audible chapter count.\nWhen enabled, if a matched audiobook has series information, the chapter count check\nis skipped and the first matching candidate is used.\nOnly applies to audiobooks, not music.\nDefault: false" toml:"skip_series_track_match"`

	// AllowAlternativeReleases enables searching MusicBrainz for alternative releases
	// when the DB has a title match but with a different track count/edition.
	// If the existing DB release has no files attached, it will be replaced.
	// If it has files, the alternative release is added as a new entry.
	AllowAlternativeReleases bool `comment:"Search MusicBrainz for alternative releases when the DB edition does not match local files.\nIf no files are attached to the existing release, it is replaced; otherwise a new release is added." displayname:"Allow Alternative Releases" longcomment:"Search MusicBrainz for alternative releases when the database has a title match but with a different track count or edition.\nThis is useful for compilation albums like Kuschelrock where different editions (2CD, 3CD, Gold) have different track counts.\nWhen enabled:\n- If the existing DB release has no files attached, it will be replaced with the matching edition\n- If the existing DB release has files, the alternative release is added as a new entry\nRequires add_found_list to specify which list to add new releases to.\nDefault: false" toml:"allow_alternative_releases"`

	// AllowedReleaseTypes filters which MusicBrainz release types are added during artist/series discovery.
	// Values: Album, Single, EP, Compilation, Broadcast, Other.
	// If empty, all release types are allowed.
	AllowedReleaseTypes []string `comment:"Filter which MusicBrainz release types are added during artist and series discovery.\nCommon values: Album, Single, EP, Compilation, Broadcast, Other." displayname:"Allowed Release Types" longcomment:"Filter which MusicBrainz release types are added during artist and series discovery.\nWhen set, only releases matching one of these types will be added to your library.\nIf empty or not set, all release types are allowed (no filtering).\nCommon MusicBrainz primary types:\n- 'Album': Standard studio albums\n- 'Single': Single releases\n- 'EP': Extended play releases\n- 'Compilation': Compilation/best-of albums\n- 'Broadcast': Radio/TV broadcast recordings\n- 'Other': Other release types\nExample: ['Album', 'Compilation'] to only add albums and compilations, skipping singles and EPs." multiline:"true" toml:"allowed_release_types"`

	// MBMediaFormats restricts artist/series discovery to releases where every disc matches one of these formats.
	// Uses MusicBrainz medium format names (e.g., "CD", "Vinyl", "Digital Media").
	// Empty list = accept all formats.
	// Example: ["CD"] accepts 1xCD, 2xCD, 3xCD, etc. but rejects Vinyl or Digital-only releases.
	MBMediaFormats []string `comment:"Restrict discovery to releases where all discs match these formats (e.g. ['CD']).Empty = accept all." displayname:"MB Media Formats" longcomment:"Filter artist and series discovery to releases where every disc matches one of these MusicBrainz medium format names.\nCommon values: 'CD', 'Vinyl', 'Digital Media', 'Cassette', 'Blu-ray'.\nA 2xCD release passes if all 2 discs are CD format.\nEmpty list accepts all formats.\nExample: ['CD'] - only discover CD releases (1xCD, 2xCD, 3xCD, ...)" toml:"mb_media_formats"`

	// AllowAllFormatsWhenStructuring disables the MBMediaFormats filter when structuring
	// (organizing already-downloaded files). Set to true to allow Vinyl, Cassette, or other
	// non-standard formats to be matched and imported during structuring, even when MBMediaFormats
	// restricts discovery to CD / Digital Media only.
	AllowAllFormatsWhenStructuring bool `comment:"Skip the MBMediaFormats filter when structuring already-downloaded files. Allows Vinyl and other formats to be imported during structuring." displayname:"Allow All Formats When Structuring" longcomment:"When true, the MBMediaFormats format filter is bypassed during structuring (organizing already-downloaded files).\nThis allows Vinyl, Cassette, and other non-standard formats to be matched and imported from MusicBrainz when structuring, even if MBMediaFormats restricts discovery to CD / Digital Media only.\nUseful when you have downloaded Vinyl rips that need to be organized." toml:"allow_all_formats_when_structuring"`

	// PerTrackToleranceSeconds is the grace threshold for per-track runtime matching.
	// Tracks within this tolerance receive no length penalty.
	// If PerTrackToleranceSecondsMax is also set, tracks between the two values receive
	// a graduated penalty; tracks beyond Max are hard-rejected.
	// If only PerTrackToleranceSeconds is set (Max == 0), it acts as a hard cutoff.
	// Default 0 uses beets' built-in 10 s grace / 30 s max windows.
	PerTrackToleranceSeconds int `comment:"Runtime diff below this receives no length penalty. Acts as hard cutoff when PerTrackToleranceSecondsMax is 0. Default 0 = beets defaults (10s grace / 30s max)." displayname:"Per-Track Grace (s)" longcomment:"Per-track runtime grace threshold in seconds.\nDiffs at or below this value receive zero track_length penalty.\nWhen PerTrackToleranceSecondsMax > 0: diffs between the two values get a graduated penalty; diffs above Max are hard-rejected.\nWhen PerTrackToleranceSecondsMax == 0: this value is the hard cutoff — any diff above it causes the track pair to be excluded from matching entirely.\nDefault: 0 (use beets built-in 10 s grace / 30 s max)" toml:"per_track_tolerance_seconds"`

	// PerTrackToleranceSecondsMax is the hard cutoff for per-track runtime matching.
	// Track pairs whose diff exceeds this value are excluded from matching entirely.
	// Only effective when PerTrackToleranceSeconds > 0.
	// Default 0 means PerTrackToleranceSeconds is used as both grace and hard limit.
	PerTrackToleranceSecondsMax int `comment:"Hard runtime cutoff per track. Pairs above this are excluded from matching. 0 = use PerTrackToleranceSeconds as hard limit." displayname:"Per-Track Hard Cutoff (s)" longcomment:"Hard per-track runtime cutoff in seconds.\nTrack pairs whose absolute runtime difference exceeds this value are rejected outright and cannot be matched.\nMust be >= PerTrackToleranceSeconds to be meaningful.\nOnly used when PerTrackToleranceSeconds > 0.\nDefault: 0 (PerTrackToleranceSeconds acts as both grace and hard limit)" toml:"per_track_tolerance_seconds_max"`

	// MaxTotalDifferenceSeconds is the maximum total runtime difference allowed in seconds.
	// Default 0 uses PerTrackToleranceSeconds * track count.
	MaxTotalDifferenceSeconds int `comment:"Maximum total runtime difference allowed in seconds during import matching.\nDefault 0 uses per-track tolerance multiplied by track count." displayname:"Max Total Difference (s)" longcomment:"Maximum total runtime difference allowed in seconds during import matching.\nWhen set, this overrides the calculated total tolerance (per_track * track_count).\nUseful for setting an absolute cap on total runtime mismatch.\nDefault: 0 (use per_track_tolerance_seconds * track_count)" toml:"max_total_difference_seconds"`

	// AllowMissingTracks skips the strict track count check during runtime verification.
	// When true, a local folder with fewer tracks than expected is still accepted.
	AllowMissingTracks bool `comment:"Allow local track count to be fewer than expected from the database.\nDefault false requires exact track count match." displayname:"Allow Missing Tracks" longcomment:"When enabled, a release whose tracks are not all present locally is accepted.\nLocal files the release has no track for need allow_extra_tracks.\nUseful for partial album imports or when downloads are missing some tracks.\nDefault: false (exact track count required)" toml:"allow_missing_tracks"`

	// AllowExtraTracks accepts local files that have no track in the release.
	AllowExtraTracks bool `comment:"Allow more local files than the release has tracks (e.g. bonus tracks, hidden tracks, a different cut).\nDefault false requires every local file to match a track." displayname:"Allow Extra Tracks" longcomment:"When enabled, a release is accepted although some local files have no track in it.\nThose files are left over when organizing.\nUseful for downloads with bonus tracks or files split differently than the release.\nDefault: false (every local file must match a track)" toml:"allow_extra_tracks"`

	// AllowCountMismatchIfTotalMatch turns on allow_missing_tracks and
	// allow_extra_tracks for a single release when its tags match and the
	// total runtime does.
	AllowCountMismatchIfTotalMatch bool `comment:"Accept a release with missing or extra tracks when its artist/album match the tags and the total runtime matches.\nTolerance: max_total_difference_seconds, or per_track_tolerance_seconds (default 3 s) * the release's track count." displayname:"Allow Count Mismatch If Total Matches" longcomment:"When enabled, allow_missing_tracks and allow_extra_tracks are turned on for one release when both hold:\n- its artist and album (author and title for audiobooks) match the folder's tags within medium_rec_thresh, track-count penalties left out;\n- the total local runtime matches the release's total runtime within max_total_difference_seconds, or when that is 0 within per_track_tolerance_seconds (default 3 s) times the release's track count.\nUseful for releases cut into a different number of files with the same content.\nDefault: false" toml:"allow_count_mismatch_if_total_match"`

	// ReplaceEmbeddedChapters writes the matched book's chapter list into a
	// single-file audiobook whose chapters do not pair 1:1 with the book's.
	ReplaceEmbeddedChapters bool `comment:"Single-file audiobooks (m4b/m4a): replace the file's chapter list with the matched book's chapters when they are cut differently.\nOff: the file keeps its chapters, each titled after the book chapter it starts in." displayname:"Replace Embedded Chapters" longcomment:"For an audiobook held in one MP4 file (m4b/m4a), matched on its total runtime:\n- chapters that pair 1:1 with the book's (same count, lengths within the per-track tolerance) always get the book's chapter titles;\n- otherwise, when enabled, the file's chapter list is replaced by the book's chapters: their titles, their start times scaled to the file's runtime (a file without chapters gets them too);\n- otherwise the file keeps its chapter cuts and each chapter is titled after the book chapter it starts in, the way files cut differently than the chapters are named.\nDefault: false" toml:"replace_embedded_chapters"`

	// ExceedToleranceIfTotalMatch controls the runtime fallback behavior in track sorting.
	// When true, if all per-track runtime strategies fail but the total runtime is within tolerance,
	// the album is accepted using standard sort order.
	// When false (default), standard sort is always used as the final fallback regardless of total runtime.
	ExceedToleranceIfTotalMatch bool `comment:"When per-track runtime matching fails, only accept via standard sort if total runtime is within tolerance.\nDefault false always falls back to standard sort." displayname:"Exceed Tolerance If Total Matches" longcomment:"When enabled, if per-track runtime matching strategies all fail, the standard sort fallback is only accepted if the total runtime difference is within the configured tolerance.\nWhen disabled (default), standard sort is always used as the final fallback.\nDefault: false" toml:"exceed_tolerance_if_total_match"`

	// --- Distance matching overrides (0 = use built-in default) ---

	// StrongRecThresh overrides the strong recommendation threshold (default 0.04).
	// Album candidates with distance below this are accepted unconditionally.
	StrongRecThresh float64 `comment:"Album distance threshold for a strong recommendation (default 0.04). Candidates below this are accepted unconditionally. 0 = use default." displayname:"Strong Rec Threshold" longcomment:"Overrides the built-in strong_rec_thresh=0.04.\nAlbum candidates whose weighted distance score is below this value are treated as a strong match.\nLower values require a closer match before automatic acceptance.\n0 = use default (0.04)." toml:"strong_rec_thresh"`

	// MediumRecThresh overrides the medium recommendation threshold / reject cutoff (default 0.30).
	// Album candidates with distance > this are rejected outright.
	MediumRecThresh float64 `comment:"Album distance reject cutoff (default 0.30). Candidates above this are rejected. 0 = use default." displayname:"Medium Rec Threshold" longcomment:"Overrides the built-in medium_rec_thresh=0.30.\nAlbum candidates whose weighted distance score exceeds this value are rejected and not passed to track matching.\nRaise to be more permissive, lower to be stricter.\n0 = use default (0.30)." toml:"medium_rec_thresh"`

	// Track distance weight overrides (0 = use built-in default from beetsWeights / audiobookTrackWeights).
	TrackTitleWeight  float64 `comment:"Weight for track title string distance (default: 3.0 music / 1.0 audiobook). 0 = use default." displayname:"Track Title Weight"  toml:"track_title_weight"`
	TrackIndexWeight  float64 `comment:"Weight for track number equality (default: 1.0 music / 3.0 audiobook). 0 = use default."       displayname:"Track Index Weight"  toml:"track_index_weight"`
	TrackLengthWeight float64 `comment:"Weight for track runtime distance (default: 2.0 music / 3.0 audiobook). 0 = use default."      displayname:"Track Length Weight" toml:"track_length_weight"`
	TrackArtistWeight float64 `comment:"Weight for track artist distance, VA albums only (default: 2.0). 0 = use default."             displayname:"Track Artist Weight" toml:"track_artist_weight"`
	TrackIdWeight     float64 `comment:"Weight for MusicBrainz recording ID match (default: 5.0). 0 = use default."                    displayname:"Track ID Weight"     toml:"track_id_weight"`

	// DiscoverSeriesAlbums enables automatic discovery of other albums in the same release
	// group (series) when a Various Artists album is successfully imported via addFound.
	// When false (default), only artist discovery runs; series discovery is skipped.
	DiscoverSeriesAlbums bool `comment:"Discover and add other albums in the same MusicBrainz release group when a Various Artists album is imported.\nDefault: false" displayname:"Discover Series Albums" longcomment:"When enabled and an addFound import succeeds for a Various Artists album, the application queries MusicBrainz for other releases in the same release group and adds them to the library.\nWhen disabled (default), only per-artist discovery runs; release-group series discovery is skipped.\nDefault: false" toml:"discover_series_albums"`
}

// MediaDataImportConfig defines the configuration for importing media data.
type MediaDataImportConfig struct {
	// TemplatePath is the template to use for the path
	TemplatePath string `comment:"Name of the path configuration template to use for importing existing media files.\nReferences a path" displayname:"Import Path Template" longcomment:"Name of the path configuration template to use for importing existing media files.\nReferences a path configuration defined in the paths section.\nThe import path template controls:\n- Source directories to scan for existing media files\n- File types and extensions to import\n- Size limits and quality filters for import\n- Whether to move, copy, or hardlink imported files\n- File organization and renaming during import\nMust exactly match the 'name' field of a paths configuration.\nTypically uses different settings than regular download paths.\nExample: 'import-movies' for a path optimized for importing existing collections" toml:"template_path"`
	// CfgPath is the PathsConfig reference
	CfgPath *PathsConfig `toml:"-"`

	// EnableUnpacking enables automatic unpacking of archives before media file processing
	EnableUnpacking bool `comment:"Enable automatic unpacking of archives (RAR, ZIP, 7Z, TAR, etc.) before media file organization.\nWhen true, archives found" displayname:"Enable Archive Unpacking" longcomment:"Enable automatic unpacking of archives (RAR, ZIP, 7Z, TAR, etc.) before media file organization.\nWhen true, archives found in the source path are automatically extracted before scanning for media files.\nSupported formats: RAR, ZIP, 7Z, TAR, TAR.GZ, TAR.BZ2, TAR.XZ, GZIP, BZIP2, XZ\nRequires appropriate unpacking tools to be configured in the general section.\nExtracted files are placed in a temporary directory within the source folder.\nOriginal archives are preserved after extraction.\nDefault: false (no automatic unpacking)" toml:"enable_unpacking"`

	// ConvertVideo converts imported videos (convert package templates).
	ConvertVideo string `comment:"Convert imported videos to this format before they are organized: h264, h264_1080p, h264_720p, h265, h265_2160p, h265_1080p, h265_720p, av1, av1_1080p.\nEmpty: no conversion\nOwn and changed templates: Configuration → Conversion ([[conversion]])" displayname:"Convert Videos" longcomment:"Videos of this import path are converted before they are organized (picture groups: new videos of the upload folder, before the scan).\nh264 (x264, CRF 20), h265 (x265, CRF 22), av1 (SVT-AV1, CRF 30); _2160p, _1080p, _720p scale larger videos down to that height, smaller ones are never scaled up.\nMovies and series become Matroska (.mkv) with every audio and subtitle track copied; picture groups get MP4 with AAC sound for the browser.\nA video already in the codec (and not larger) is left alone, so is every video whose codec or extension isn't in convert_from when that is set.\nOne conversion runs at a time; a long video takes a while, and the organizer waits for it.\nNeeds ffmpeg (beside ffprobe_path or in PATH) with the encoder.\nDefault: empty (no conversion)" toml:"convert_video"`

	// ConvertAudio converts imported audio files.
	ConvertAudio string `comment:"Convert imported audio files to this format before they are organized: flac, mp3_320, mp3_v0, aac_256, opus_128, ac3_640.\nEmpty: no conversion\nOwn and changed templates: Configuration → Conversion ([[conversion]])" displayname:"Convert Audio Files" longcomment:"Audio files of this import path are converted before they are matched and organized.\nflac (lossless), mp3_320 (MP3 320 kbit/s), mp3_v0 (MP3 VBR V0), aac_256 (AAC 256 kbit/s, .m4a), opus_128 (Opus 128 kbit/s), ac3_640 (AC3 640 kbit/s).\nTags are copied, the cover too for FLAC, MP3 and M4A. A file already in the codec is left alone (also at another bitrate), so is every file whose codec or extension isn't in convert_from when that is set.\nConverting lossy files to FLAC makes them bigger, not better: limit it with convert_from.\nDefault: empty (no conversion)" toml:"convert_audio"`

	// ConvertImage converts new pictures of a picture group's upload folder.
	ConvertImage string `comment:"Convert new pictures of the upload folder to this format before the scan: jpg, jpg_3840, jpg_1920, png.\nEmpty: no conversion\nOwn and changed templates: Configuration → Conversion ([[conversion]])" displayname:"Convert Pictures" longcomment:"New pictures in the picture group's upload folder (this import path) are converted before the photo scan reads them.\njpg (quality about 95), jpg_3840 and jpg_1920 (larger pictures scaled down to that longest side), png (lossless).\nThe picture is turned upright; date, camera, position and the XMP data (tags, persons) are kept in JPEG files. PNG files keep no metadata: the date then comes from the file name or the file.\nA picture already in the format (and not larger) is left alone, so is every picture whose format isn't in convert_from when that is set (e.g. heic to convert only iPhone pictures).\nDefault: empty (no conversion)" toml:"convert_image"`

	// ConvertFrom limits the conversion to these formats.
	ConvertFrom []string `comment:"Convert only files of these formats: codecs (as ffprobe names them: hevc, h264, mpeg4, vc1, flac, mp3, ...) or extensions (avi, wmv, heic, png, ...).\nEmpty: every file not in the target format" displayname:"Convert From" longcomment:"Limits convert_video, convert_audio and convert_image to files whose codec or extension is in this list.\nCodecs as ffprobe reports them: h264, hevc (H.265), mpeg4 (Xvid/DivX), mpeg2video, vc1, wmv3, av1, vp9; flac, alac, mp3, aac, opus, vorbis, wmav2, pcm_s16le.\nExtensions without the dot: avi, wmv, mov, heic, png, tif.\nEmpty: every file not already in the target format is converted.\nExample: ['mpeg4', 'wmv3', 'vc1'] converts old Xvid and Windows Media videos only" toml:"convert_from"`

	// ConvertOriginals is where the originals go after a conversion.
	ConvertOriginals string `comment:"Folder the original files are moved to after a conversion.\nEmpty: the originals are deleted" displayname:"Keep Originals In" longcomment:"After a successful conversion the original file is moved into this folder (a file of the same name gets a number).\nEmpty: the original is deleted once the converted file is complete.\nA failed conversion keeps the original in place and is not tried again until the file changes or the program restarts (the log says why).\nDefault: empty" toml:"convert_originals"`

	// AddFound indicates if entries not in the database should be added when found during import.
	// When true and the media is not in the DB (no_match), it will be imported automatically.
	// Requires add_found_list to be set.
	AddFound bool `comment:"Automatically add discovered media to your wanted list when not found in the database during import.\nRequires add_found_list to be set." displayname:"Auto Add Discovered Media" longcomment:"Automatically add discovered media to your wanted list when the import scan cannot find it in the database.\nWhen true, unrecognized media is imported and added to the specified list.\nRequires add_found_list to reference a valid list configuration.\nDefault: false" toml:"add_found"`

	// AddFoundList is the list name that unrecognized entries should be added to.
	AddFoundList string `comment:"Name of the list where automatically discovered media should be added during import.\nRequired when add_found is true." displayname:"Discovery Target List" longcomment:"Name of the list where automatically discovered unrecognized media should be added.\nSpecifies which list configuration to use when add_found is enabled for the import path.\nMust reference a list defined in the lists section of this media group.\nRequired when add_found is true, ignored when false." toml:"add_found_list"`

	// AllowAlternativeReleases enables searching MusicBrainz for alternative releases
	// when the DB has a title match but with a different track count/edition.
	AllowAlternativeReleases bool `comment:"Search MusicBrainz for alternative releases when the DB edition does not match local files." displayname:"Allow Alternative Releases" longcomment:"Search MusicBrainz for alternative releases when the database has a title match but with a different track count or edition.\nIf the existing DB release has no files, it is replaced; otherwise a new release is added.\nDefault: false" toml:"allow_alternative_releases"`

	// MoveUnprocessed is the path to move unprocessed/unmatched folders to.
	// When set, folders that cannot be organized are moved to <path>/<reason>/<original_folder>/
	MoveUnprocessed string `comment:"Path to move unprocessed folders to when they cannot be matched or organized.\nFolders are placed in reason subfolders (no_match, wrong_runtime, etc.).\nLeave empty to keep folders in place." displayname:"Move Unprocessed Path" longcomment:"Path to move unprocessed folders to when they cannot be matched or organized.\nWhen set, folders that fail processing are moved to:\n<path>/<reason>/<original_folder_name>/\nReason subfolders include: no_match, small_file, no_list, unwanted_title,\nwrong_runtime, wrong_language, lower_quality, organize_failed, naming_failed.\nThis helps separate unprocessable content from pending downloads.\nLeave empty to keep unprocessed folders in place (default behavior)." toml:"move_unprocessed"`

	// PerTrackToleranceSeconds is the grace threshold for per-track runtime matching.
	// Tracks within this tolerance receive no length penalty.
	// If PerTrackToleranceSecondsMax is also set, tracks between the two values receive
	// a graduated penalty; tracks beyond Max are hard-rejected.
	// If only PerTrackToleranceSeconds is set (Max == 0), it acts as a hard cutoff.
	// Default 0 uses beets' built-in 10 s grace / 30 s max windows.
	PerTrackToleranceSeconds int `comment:"Runtime diff below this receives no length penalty. Acts as hard cutoff when PerTrackToleranceSecondsMax is 0. Default 0 = beets defaults (10s grace / 30s max)." displayname:"Per-Track Grace (s)" longcomment:"Per-track runtime grace threshold in seconds.\nDiffs at or below this value receive zero track_length penalty.\nWhen PerTrackToleranceSecondsMax > 0: diffs between the two values get a graduated penalty; diffs above Max are hard-rejected.\nWhen PerTrackToleranceSecondsMax == 0: this value is the hard cutoff — any diff above it causes the track pair to be excluded from matching entirely.\nDefault: 0 (use beets built-in 10 s grace / 30 s max)" toml:"per_track_tolerance_seconds"`

	// PerTrackToleranceSecondsMax is the hard cutoff for per-track runtime matching.
	// Track pairs whose diff exceeds this value are excluded from matching entirely.
	// Only effective when PerTrackToleranceSeconds > 0.
	// Default 0 means PerTrackToleranceSeconds is used as both grace and hard limit.
	PerTrackToleranceSecondsMax int `comment:"Hard runtime cutoff per track. Pairs above this are excluded from matching. 0 = use PerTrackToleranceSeconds as hard limit." displayname:"Per-Track Hard Cutoff (s)" longcomment:"Hard per-track runtime cutoff in seconds.\nTrack pairs whose absolute runtime difference exceeds this value are rejected outright and cannot be matched.\nMust be >= PerTrackToleranceSeconds to be meaningful.\nOnly used when PerTrackToleranceSeconds > 0.\nDefault: 0 (PerTrackToleranceSeconds acts as both grace and hard limit)" toml:"per_track_tolerance_seconds_max"`

	// MaxTotalDifferenceSeconds is the maximum total runtime difference allowed in seconds.
	// Default 0 uses PerTrackToleranceSeconds * track count.
	MaxTotalDifferenceSeconds int `comment:"Maximum total runtime difference allowed in seconds during import matching.\nDefault 0 uses per-track tolerance multiplied by track count." displayname:"Max Total Difference (s)" longcomment:"Maximum total runtime difference allowed in seconds during import matching.\nWhen set, this overrides the calculated total tolerance (per_track * track_count).\nUseful for setting an absolute cap on total runtime mismatch.\nDefault: 0 (use per_track_tolerance_seconds * track_count)" toml:"max_total_difference_seconds"`

	// AllowMissingTracks skips the strict track count check during runtime verification.
	// When true, a local folder with fewer tracks than expected is still accepted.
	AllowMissingTracks bool `comment:"Allow local track count to be fewer than expected from the database.\nDefault false requires exact track count match." displayname:"Allow Missing Tracks" longcomment:"When enabled, a release whose tracks are not all present locally is accepted.\nLocal files the release has no track for need allow_extra_tracks.\nUseful for partial album imports or when downloads are missing some tracks.\nDefault: false (exact track count required)" toml:"allow_missing_tracks"`

	// AllowExtraTracks accepts local files that have no track in the release.
	AllowExtraTracks bool `comment:"Allow more local files than the release has tracks (e.g. bonus tracks, hidden tracks, a different cut).\nDefault false requires every local file to match a track." displayname:"Allow Extra Tracks" longcomment:"When enabled, a release is accepted although some local files have no track in it.\nThose files are left over when organizing.\nUseful for downloads with bonus tracks or files split differently than the release.\nDefault: false (every local file must match a track)" toml:"allow_extra_tracks"`

	// AllowCountMismatchIfTotalMatch turns on allow_missing_tracks and
	// allow_extra_tracks for a single release when its tags match and the
	// total runtime does.
	AllowCountMismatchIfTotalMatch bool `comment:"Accept a release with missing or extra tracks when its artist/album match the tags and the total runtime matches.\nTolerance: max_total_difference_seconds, or per_track_tolerance_seconds (default 3 s) * the release's track count." displayname:"Allow Count Mismatch If Total Matches" longcomment:"When enabled, allow_missing_tracks and allow_extra_tracks are turned on for one release when both hold:\n- its artist and album (author and title for audiobooks) match the folder's tags within medium_rec_thresh, track-count penalties left out;\n- the total local runtime matches the release's total runtime within max_total_difference_seconds, or when that is 0 within per_track_tolerance_seconds (default 3 s) times the release's track count.\nUseful for releases cut into a different number of files with the same content.\nDefault: false" toml:"allow_count_mismatch_if_total_match"`

	// ReplaceEmbeddedChapters writes the matched book's chapter list into a
	// single-file audiobook whose chapters do not pair 1:1 with the book's.
	ReplaceEmbeddedChapters bool `comment:"Single-file audiobooks (m4b/m4a): replace the file's chapter list with the matched book's chapters when they are cut differently.\nOff: the file keeps its chapters, each titled after the book chapter it starts in." displayname:"Replace Embedded Chapters" longcomment:"For an audiobook held in one MP4 file (m4b/m4a), matched on its total runtime:\n- chapters that pair 1:1 with the book's (same count, lengths within the per-track tolerance) always get the book's chapter titles;\n- otherwise, when enabled, the file's chapter list is replaced by the book's chapters: their titles, their start times scaled to the file's runtime (a file without chapters gets them too);\n- otherwise the file keeps its chapter cuts and each chapter is titled after the book chapter it starts in, the way files cut differently than the chapters are named.\nDefault: false" toml:"replace_embedded_chapters"`

	// AllowAllFormatsWhenStructuring disables the MBMediaFormats filter when structuring
	// (organizing already-downloaded files). Set to true to allow Vinyl, Cassette, or other
	// non-standard formats to be matched and imported during structuring, even when MBMediaFormats
	// restricts discovery to CD / Digital Media only.
	AllowAllFormatsWhenStructuring bool `comment:"Skip the MBMediaFormats filter when structuring already-downloaded files. Allows Vinyl and other formats to be imported during structuring." displayname:"Allow All Formats When Structuring" longcomment:"When true, the MBMediaFormats format filter is bypassed during structuring (organizing already-downloaded files).\nThis allows Vinyl, Cassette, and other non-standard formats to be matched and imported from MusicBrainz when structuring, even if MBMediaFormats restricts discovery to CD / Digital Media only.\nUseful when you have downloaded Vinyl rips that need to be organized." toml:"allow_all_formats_when_structuring"`

	// ExceedToleranceIfTotalMatch controls the runtime fallback behavior in track sorting.
	// When true, if all per-track runtime strategies fail but the total runtime is within tolerance,
	// the album is accepted using standard sort order.
	// When false (default), standard sort is always used as the final fallback regardless of total runtime.
	ExceedToleranceIfTotalMatch bool `comment:"When per-track runtime matching fails, only accept via standard sort if total runtime is within tolerance.\nDefault false always falls back to standard sort." displayname:"Exceed Tolerance If Total Matches" longcomment:"When enabled, if per-track runtime matching strategies all fail, the standard sort fallback is only accepted if the total runtime difference is within the configured tolerance.\nWhen disabled (default), standard sort is always used as the final fallback.\nDefault: false" toml:"exceed_tolerance_if_total_match"`

	// --- Distance matching overrides (0 = use built-in default) ---

	// StrongRecThresh overrides the strong recommendation threshold (default 0.04).
	// Album candidates with distance below this are accepted unconditionally.
	StrongRecThresh float64 `comment:"Album distance threshold for a strong recommendation (default 0.04). Candidates below this are accepted unconditionally. 0 = use default." displayname:"Strong Rec Threshold" longcomment:"Overrides the built-in strong_rec_thresh=0.04.\nAlbum candidates whose weighted distance score is below this value are treated as a strong match.\nLower values require a closer match before automatic acceptance.\n0 = use default (0.04)." toml:"strong_rec_thresh"`

	// MediumRecThresh overrides the medium recommendation threshold / reject cutoff (default 0.30).
	// Album candidates with distance > this are rejected outright.
	MediumRecThresh float64 `comment:"Album distance reject cutoff (default 0.30). Candidates above this are rejected. 0 = use default." displayname:"Medium Rec Threshold" longcomment:"Overrides the built-in medium_rec_thresh=0.30.\nAlbum candidates whose weighted distance score exceeds this value are rejected and not passed to track matching.\nRaise to be more permissive, lower to be stricter.\n0 = use default (0.30)." toml:"medium_rec_thresh"`

	// Track distance weight overrides (0 = use built-in default from beetsWeights / audiobookTrackWeights).
	TrackTitleWeight  float64 `comment:"Weight for track title string distance (default: 3.0 music / 1.0 audiobook). 0 = use default." displayname:"Track Title Weight"  toml:"track_title_weight"`
	TrackIndexWeight  float64 `comment:"Weight for track number equality (default: 1.0 music / 3.0 audiobook). 0 = use default."       displayname:"Track Index Weight"  toml:"track_index_weight"`
	TrackLengthWeight float64 `comment:"Weight for track runtime distance (default: 2.0 music / 3.0 audiobook). 0 = use default."      displayname:"Track Length Weight" toml:"track_length_weight"`
	TrackArtistWeight float64 `comment:"Weight for track artist distance, VA albums only (default: 2.0). 0 = use default."             displayname:"Track Artist Weight" toml:"track_artist_weight"`
	TrackIdWeight     float64 `comment:"Weight for MusicBrainz recording ID match (default: 5.0). 0 = use default."                    displayname:"Track ID Weight"     toml:"track_id_weight"`

	// EmbedArt enables downloading and embedding cover art into audio file tags during organization.
	EmbedArt bool `comment:"Download and embed cover art into audio file tags during organization.\nFetches cover art from the database cover URL and embeds it into MP3, FLAC, and OGG files." displayname:"Embed Cover Art" longcomment:"Download and embed cover art into audio file metadata tags during organization.\nFetches cover art from the database cover URL (from Audible/Amazon CDN) and embeds it\ninto the audio files using ID3v2 APIC frames (MP3), FLAC picture blocks, or OGG METADATA_BLOCK_PICTURE.\nThe cover URL must already be stored in the database from the import step.\nDefault: false" toml:"embed_art"`

	// AllowedReleaseTypes filters which MusicBrainz release types are added during artist/series discovery.
	// Values: Album, Single, EP, Compilation, Broadcast, Other.
	// If empty, all release types are allowed.
	AllowedReleaseTypes []string `comment:"Filter which MusicBrainz release types are added during artist and series discovery.\nCommon values: Album, Single, EP, Compilation, Broadcast, Other." displayname:"Allowed Release Types" longcomment:"Filter which MusicBrainz release types are added during artist and series discovery.\nWhen set, only releases matching one of these types will be added to your library.\nIf empty or not set, all release types are allowed (no filtering).\nCommon MusicBrainz primary types:\n- 'Album': Standard studio albums\n- 'Single': Single releases\n- 'EP': Extended play releases\n- 'Compilation': Compilation/best-of albums\n- 'Broadcast': Radio/TV broadcast recordings\n- 'Other': Other release types\nExample: ['Album', 'Compilation'] to only add albums and compilations, skipping singles and EPs." multiline:"true" toml:"allowed_release_types"`

	// MBMediaFormats restricts artist/series discovery to releases where every disc matches one of these formats.
	// Uses MusicBrainz medium format names (e.g., "CD", "Vinyl", "Digital Media").
	// Empty list = accept all formats.
	// Example: ["CD"] accepts 1xCD, 2xCD, 3xCD, etc. but rejects Vinyl or Digital-only releases.
	MBMediaFormats []string `comment:"Restrict discovery to releases where all discs match these formats (e.g. ['CD']).Empty = accept all." displayname:"MB Media Formats" longcomment:"Filter artist and series discovery to releases where every disc matches one of these MusicBrainz medium format names.\nCommon values: 'CD', 'Vinyl', 'Digital Media', 'Cassette', 'Blu-ray'.\nA 2xCD release passes if all 2 discs are CD format.\nEmpty list accepts all formats.\nExample: ['CD'] - only discover CD releases (1xCD, 2xCD, 3xCD, ...)" toml:"mb_media_formats"`

	// DiscoverSeriesAlbums enables automatic discovery of other albums in the same release
	// group (series) when a Various Artists album is successfully imported via addFound.
	// When false (default), only artist discovery runs; series discovery is skipped.
	DiscoverSeriesAlbums bool `comment:"Discover and add other albums in the same MusicBrainz release group when a Various Artists album is imported.\nDefault: false" displayname:"Discover Series Albums" longcomment:"When enabled and an addFound import succeeds for a Various Artists album, the application queries MusicBrainz for other releases in the same release group and adds them to the library.\nWhen disabled (default), only per-artist discovery runs; release-group series discovery is skipped.\nDefault: false" toml:"discover_series_albums"`
}

// MediaListsConfig defines a media list configuration.
type MediaListsConfig struct {
	// Name is the name of the list - use this name in ignore or replace lists
	Name string `comment:"Unique identifier name for this media list configuration within the media group.\nThis name is used" displayname:"List Configuration Name" longcomment:"Unique identifier name for this media list configuration within the media group.\nThis name is used to reference this list in other configurations and operations.\nMust be unique within this media group but can be reused across different media groups.\nUsed when referencing this list in:\n- ignore_template_lists and replace_template_lists of other lists\n- add_found_list references in data configurations\n- Log messages and web interface displays\nChoose descriptive names that indicate the list's purpose or source.\nExample: 'imdb-watchlist', 'trakt-collection', 'manual-movies'" toml:"name"`
	// DisplayName is the list's name on the end-user pages
	DisplayName string `comment:"Name the Library shows for this list (its list filter). Empty: the name" displayname:"Display Name" toml:"display_name"`
	// TemplateList is the template to use for the list
	TemplateList string `comment:"Name of the list configuration template to use for external list integration.\nReferences a list configuration" displayname:"External List Template" longcomment:"Name of the list configuration template to use for external list integration.\nReferences a list configuration defined in the lists section.\nThe list template controls:\n- External list source (IMDB lists, Trakt lists, RSS feeds, etc.)\n- Update frequency and synchronization behavior\n- Filtering and processing rules for list entries\n- Authentication credentials for accessing external lists\nMust exactly match the 'name' field of a lists configuration.\nLeave empty if this is a manual list without external synchronization.\nExample: 'imdb-top250' for an IMDB top movies list template" toml:"template_list"`
	// CfgList is the pointer to the ListsConfig
	CfgList *ListsConfig `toml:"-"`
	// TemplateQuality is the template to use for the quality
	TemplateQuality string `comment:"Name of the quality profile template to use for media from this list.\nReferences a quality" displayname:"Quality Profile Override" longcomment:"Name of the quality profile template to use for media from this list.\nReferences a quality configuration defined in the quality section.\nOverrides the media group's default quality settings for items from this specific list.\nUseful when different lists require different quality standards:\n- High-quality lists might use 4K/BluRay profiles\n- Bulk import lists might use standard HD profiles\nMust exactly match the 'name' field of a quality configuration.\nLeave empty to use the media group's default quality template.\nExample: 'uhd-quality' for a list requiring 4K content" toml:"template_quality"`
	// CfgQuality is the pointer to the QualityConfig
	CfgQuality *QualityConfig `toml:"-"`
	// TemplateScheduler is the template to use for the scheduler - overrides default of media
	TemplateScheduler string `comment:"Name of the scheduler template to use for automated tasks for this list.\nReferences a scheduler" displayname:"Scheduler Template Override" longcomment:"Name of the scheduler template to use for automated tasks for this list.\nReferences a scheduler configuration defined in the scheduler section.\nOverrides the media group's default scheduler settings for items from this specific list.\nUseful when different lists need different automation behavior:\n- Priority lists might check more frequently\n- Archive lists might check less often\n- New release lists might need immediate processing\nMust exactly match the 'name' field of a scheduler configuration.\nLeave empty to use the media group's default scheduler template.\nExample: 'priority-schedule' for high-priority list items" toml:"template_scheduler"`
	// CfgScheduler is the pointer to the SchedulerConfig
	CfgScheduler *SchedulerConfig `toml:"-"`
	// IgnoreMapLists are the lists to check for ignoring entries
	IgnoreMapLists []string `comment:"List of other list names whose entries should be ignored/skipped.\nWhen processing this list, any entries" displayname:"Lists To Ignore" longcomment:"List of other list names whose entries should be ignored/skipped.\nWhen processing this list, any entries that exist in the specified ignore lists will be skipped.\nUseful for filtering out unwanted content or avoiding duplicates:\n- Skip entries that are in a 'blocked-movies' list\n- Ignore items already in a 'completed-series' list\n- Filter out content from a 'low-priority' list\nReferences other MediaListsConfig names within the same media group.\nProcessed before replace_template_lists during list processing.\nExample: ['completed-movies', 'blocked-content'] to skip those entries" multiline:"true" toml:"ignore_template_lists"`
	// IgnoreMapListsQu is the quality string
	IgnoreMapListsQu string `toml:"-"`
	// IgnoreMapListsLen is the length of IgnoreMapLists
	IgnoreMapListsLen int `toml:"-"`
	// ReplaceMapLists are the lists to check for replacing entries
	ReplaceMapLists []string `comment:"List of other list names whose entries should override/replace entries in this list.\nWhen processing, entries" displayname:"Lists To Override" longcomment:"List of other list names whose entries should override/replace entries in this list.\nWhen processing, entries from replace lists take precedence over this list's entries.\nUseful for priority management and quality upgrades:\n- Let 'high-priority' list override 'standard' list settings\n- Allow 'manual-additions' to override automated list imports\n- Use 'quality-upgrades' list to override original quality requirements\nReferences other MediaListsConfig names within the same media group.\nProcessed after ignore_template_lists during list processing.\nExample: ['manual-overrides', 'priority-queue'] to prioritize those entries" multiline:"true" toml:"replace_template_lists"`
	// ReplaceMapListsLen is the length of ReplaceMapLists
	ReplaceMapListsLen int `toml:"-"`
	// Enabled indicates if this configuration is active
	Enabled bool `comment:"Enable or disable this list configuration.\nWhen true, this list is actively processed and its entries" displayname:"Enable List Processing" longcomment:"Enable or disable this list configuration.\nWhen true, this list is actively processed and its entries are managed.\nWhen false, this list is ignored during all operations:\n- No synchronization with external sources\n- No processing of list entries\n- No searches or downloads triggered by this list\nUseful for temporarily disabling lists without deleting the configuration.\nAlso useful during testing or when lists are under maintenance.\nDefault: false (list disabled)" toml:"enabled"`
	// Addfound: the list import adds the entries by itself (else List Review)
	Addfound bool `comment:"The list import adds the entries of the list's source by itself.\nOff: they are only shown on the List Review page, to add one by one." displayname:"Auto Add Found Media" longcomment:"The list import (the feeds job) adds the entries of the list's source by itself.\nOff: the job leaves the list alone; Library Tasks -> List Review shows what the source holds\n(title, year, cover, links) and adds single entries.\nDefault for new lists: true" toml:"add_found"`
}

// MediaNotificationConfig defines the configuration for notifications about media events.
type MediaNotificationConfig struct {
	// MapNotification is the template to use for the notification
	MapNotification string `comment:"Name of the notification configuration template to use for this media event.\nReferences a notification configuration" displayname:"Notification Template Reference" longcomment:"Name of the notification configuration template to use for this media event.\nReferences a notification configuration defined in the notification section.\nThe notification template controls:\n- Delivery method (Pushover, email, webhook, CSV file)\n- Authentication credentials and connection settings\n- Message formatting and delivery options\n- Rate limiting and retry behavior\nMust exactly match the 'name' field of a notification configuration.\nDifferent events can use different notification templates for varied delivery.\nExample: 'pushover-downloads' for mobile notifications" toml:"template_notification"`
	// CfgNotification is the NotificationConfig reference
	CfgNotification *NotificationConfig `toml:"-"`
	// Event is the type of event this is for, one of providers.NotificationEvents
	Event string `comment:"Type of media event that triggers this notification.\nSpecifies when this notification configuration should be used.\nSupported" displayname:"Notification Event Type" longcomment:"Type of media event that triggers this notification.\nSpecifies when this notification configuration should be used.\nSupported event types:\n- 'added_download': When a release is sent to a download client\n- 'added_data': When media files are organized into the library without replacing existing files\n- 'upgraded_data': When organized media files replace/upgrade existing files\n- 'added_to_list': When an entry is added to one of this media group's lists (list import, add_found, manual add).\n  Template fields: .Title .Year .Identifier .Imdb .Tvdb .List .Configuration .Type .Time and the .Dbmovie/.Dbserie/.Dbbook/.Dbaudiobook/.Dbalbum row\n- 'added_to_db': When a new dbmovies/dbseries/dbbooks/dbaudiobooks/dbalbums row is created, with the same fields (.List is empty)\n- 'media_requested': When an account requests media of this group (it waits on the Requests page for approval).\n  Template fields: .User .Title .Type .List .Configuration .Time .URL (the Requests page)\n- 'media_reported': When an account reports a file of this group as wrong (Reports page).\n  Template fields: .User .Title .Type .List .Configuration .Time .Reason .Note .File .URL (the Reports page)\nA large first list import can raise many added_to_list events; up to 1000 wait to be sent, further ones are dropped with a warning.\nEach event type can have different notification settings and messages.\nExample: 'added_download' for successful download notifications, 'upgraded_data' for quality upgrades" toml:"event"`
	// Title is the title of your message (for pushover)
	Title string `comment:"Notification title/subject line for the message.\nUsed as the title for Pushover notifications, email subject lines," displayname:"Notification Title Template" longcomment:"Notification title/subject line for the message.\nUsed as the title for Pushover notifications, email subject lines, etc.\nSupports template variables that are replaced with actual media information.\nKeep concise as some notification services limit title length.\nExample: 'New Movie added in {{.Configuration}}'" toml:"title"`
	// Message is the message body - look at https://github.com/Kellerman81/go_media_downloader/wiki/Groups for format info
	Message string `comment:"Main notification message body content.\nSupports template variables that are replaced with actual media information.\nCan include" displayname:"Notification Message Template" longcomment:"Main notification message body content.\nSupports template variables that are replaced with actual media information.\nCan include multiple lines and detailed information.\nExample: '{{.Title}} - moved from {{.SourcePath}} to {{.Targetpath}}{{if .Replaced }} Replaced: {{ range .Replaced }}{{.}},{{end}}{{end}}'\nExample: '{{.Time}};{{.Title}};{{.Season}};{{.Episode}};{{.Tvdb}};{{.SourcePath}};{{.Targetpath}};{{ range .Replaced }}{{.}},{{end}}'\nExample: '{{.Time}};{{.Title}};{{.Year}};{{.Imdb}};{{.SourcePath}};{{.Targetpath}};{{ range .Replaced }}{{.}},{{end}}'\nSee wiki for complete variable list: https://github.com/Kellerman81/go_media_downloader/wiki/Groups" toml:"message"`
	// ReplacedPrefix is text to write in front of the old path if media was replaced
	ReplacedPrefix string `comment:"Text prefix added to notifications when media files are replaced/upgraded.\nWhen existing media is replaced with" displayname:"File Replacement Prefix" longcomment:"Text prefix added to notifications when media files are replaced/upgraded.\nWhen existing media is replaced with better quality, this text appears before the old file path.\nHelps distinguish upgrade notifications from new download notifications.\nUseful for indicating what action was taken with the previous file.\nCommon prefixes:\n- 'Replaced: ' to indicate file replacement\n- 'Upgraded from: ' to show what was upgraded\n- 'Previous: ' to reference the old version\nExample: 'Upgraded from: ' results in 'Upgraded from: /path/to/old/file.mkv'" toml:"replaced_prefix"`
}

// DownloaderConfig is a struct that defines the configuration for a downloader client.
type DownloaderConfig struct {
	// Name is the name of the downloader template
	Name string `comment:"Unique name for this downloader configuration.\nUsed to identify this downloader in quality profiles and logs.\nChoose" displayname:"Downloader Configuration Name" longcomment:"Unique name for this downloader configuration.\nUsed to identify this downloader in quality profiles and logs.\nChoose a descriptive name that identifies the client and purpose.\nExample: 'sabnzbd-main' or 'qbittorrent-movies'" toml:"name"`
	// DlType is the type of downloader, e.g. drone, nzbget, etc.
	DlType string `comment:"Type of download client software.\nSupported options:\n- 'sabnzbd': SABnzbd Usenet client\n- 'nzbget': NZBGet Usenet client\n- 'qbittorrent':" displayname:"Download Client Type" longcomment:"Type of download client software.\nSupported options:\n- 'sabnzbd': SABnzbd (password = API key)\n- 'nzbget': NZBGet\n- 'nzbvortex': NZBVortex (password = API key; HTTPS)\n- 'qbittorrent': qBittorrent\n- 'transmission': Transmission\n- 'vuze': Vuze with the Web Remote plugin (Transmission RPC)\n- 'rtorrent': rTorrent/ruTorrent\n- 'deluge': Deluge\n- 'aria2': aria2 JSON-RPC (password = --rpc-secret; hostname may carry the RPC path, default /jsonrpc)\n- 'flood': Flood\n- 'utorrent': uTorrent Web UI\n- 'rqbit': rqbit (username/password only with basic auth enabled)\n- 'tribler': Tribler (password = API key)\n- 'downloadstation': Synology Download Station (torrents only; deluge_dl_to = shared folder path)\n- 'drone': Drone (download the file to a folder)\nExample: 'sabnzbd' or 'qbittorrent'" toml:"type"`
	// Hostname is the hostname to use if needed
	Hostname string `comment:"IP address or hostname of the download client.\nCan be a local IP (192.168.1.100), hostname (nas.local)," displayname:"Client Hostname Address" longcomment:"IP address or hostname of the download client.\nCan be a local IP (192.168.1.100), hostname (nas.local), or FQDN.\nUse 'localhost' or '127.0.0.1' for local installations.\nDo not include protocol (http://) or port number here.\nExample: '192.168.1.100' or 'localhost'" toml:"hostname"`
	// Port is the port to use if needed
	Port int `comment:"TCP port number where the download client is listening.\nCommon default ports:\n- SABnzbd: 8080\n- NZBGet: 6789\n-" displayname:"Client Port Number" longcomment:"TCP port number where the download client is listening.\nCommon default ports:\n- SABnzbd: 8080\n- NZBGet: 6789\n- qBittorrent: 8080\n- Transmission: 9091\n- Deluge: 8112\nCheck your client's settings for the correct port.\nExample: 8080 or 6789" toml:"port"`
	// Username is the username to use if needed
	Username string `comment:"Username for authentication with the download client.\nRequired if your download client has authentication enabled.\nLeave empty" displayname:"Authentication Username" longcomment:"Username for authentication with the download client.\nRequired if your download client has authentication enabled.\nLeave empty if the client doesn't require authentication.\nSome clients allow guest access or have auth disabled.\nExample: 'admin' or 'myuser'" toml:"username"`
	// Password is the password to use if needed
	Password string `comment:"Password for authentication with the download client.\nRequired if your download client has authentication enabled.\nLeave empty" displayname:"Authentication Password" longcomment:"Password for authentication with the download client.\nRequired if your download client has authentication enabled.\nLeave empty if the client doesn't require authentication.\nFor API key-based clients, this may be the API key instead.\nExample: 'mypassword' or 'api-key-here'" toml:"password"`
	// AddPaused specifies whether to add entries in paused state
	AddPaused bool `comment:"Add downloads in paused state instead of starting immediately.\nWhen true, downloads are queued but not" displayname:"Add Downloads Paused" longcomment:"Add downloads in paused state instead of starting immediately.\nWhen true, downloads are queued but not started automatically.\nUseful for manual review before starting downloads.\nWhen false, downloads start immediately after being added.\nSABnzbd adds paused jobs with priority -2 (Paused), replacing the priority setting.\nNot supported by rTorrent, Tribler, Download Station and NZBVortex.\nDefault: false (start immediately)" toml:"add_paused"`
	// DelugeDlTo is the download folder of the torrent clients (the name
	// is from when only Deluge had one).
	DelugeDlTo string `comment:"Download directory for torrent clients.\nWhere the client saves the download; empty keeps the client's default." displayname:"Torrent Download Directory" longcomment:"Download directory the torrent clients get with each download (qBittorrent, Deluge, Transmission, Vuze, rTorrent, aria2, Flood, rqbit, Tribler, Download Station; uTorrent ignores it).\nMust be a path the client daemon can reach; empty keeps the client's default.\nExample: '/downloads/incomplete'" toml:"deluge_dl_to"`
	// DelugeMoveAfter specifies if downloads should be moved after completion in Deluge
	DelugeMoveAfter bool `comment:"Enable automatic file moving after download completion in Deluge.\nWhen true, completed downloads are moved to" displayname:"Deluge Auto Move Files" longcomment:"Enable automatic file moving after download completion in Deluge.\nWhen true, completed downloads are moved to the path specified in deluge_move_to.\nWhen false, files remain in the download directory.\nOnly used when type is 'deluge'.\nDefault: false" toml:"deluge_move_after"`
	// DelugeMoveTo is the Deluge target for downloads after completion
	DelugeMoveTo string `comment:"Destination directory for completed downloads in Deluge.\nUsed when deluge_move_after is enabled.\nFiles are moved here after" displayname:"Deluge Completion Directory" longcomment:"Destination directory for completed downloads in Deluge.\nUsed when deluge_move_after is enabled.\nFiles are moved here after successful download completion.\nMust be a path accessible to the Deluge daemon.\nOnly used when type is 'deluge' and deluge_move_after is true.\nExample: '/downloads/complete'" toml:"deluge_move_to"`
	// Priority is the priority to set if needed
	Priority int `comment:"Default priority level for downloads added to this client.\nHigher numbers typically mean higher priority (client-dependent).\nCommon" displayname:"Default Download Priority" longcomment:"Default priority level for downloads added to this client.\nHigher numbers typically mean higher priority (client-dependent).\nCommon values: -2 (very low), -1 (low), 0 (normal), 1 (high), 2 (very high)\nCheck your download client's documentation for valid ranges.\nTransmission maps -2/-1 to low, 0 to normal and 1/2 to high bandwidth priority.\nDeluge has no per-torrent priority and ignores this value.\nExample: 0 for normal priority" toml:"priority"`
	// RemoveFailed removes a download the client reports as failed
	RemoveFailed bool `comment:"Remove downloads the client reports as failed, with their data.\nOff keeps them in the client" displayname:"Remove Failed Downloads" longcomment:"Remove downloads the client reports as failed, together with their data.\nThe download check job notices the failure, marks the history entry failed and\nresets the item's last scan so the next search picks another release either way.\nWhen false, the failed download stays in the client for you to look at.\nNot every client can delete data (aria2 cannot; Download Station always does).\nDefault: false" toml:"remove_failed"`
	// Enabled specifies if this template is active
	Enabled bool `comment:"Enable or disable this downloader configuration.\nWhen true, this downloader can be used by quality profiles.\nWhen" displayname:"Enable Downloader Configuration" longcomment:"Enable or disable this downloader configuration.\nWhen true, this downloader can be used by quality profiles.\nWhen false, this downloader is ignored and won't receive downloads.\nUseful for temporarily disabling a downloader without deleting the config.\nDefault: false when omitted - set it to true explicitly." toml:"enabled"`
}

// ListsConfig defines the configuration for lists. Its settings come in
// groups by the list types that use them; the TOML keys are all at the
// list's level.
type ListsConfig struct {
	ListBaseSettings
	ListTraktSettings
	ListTmdbSettings
	ListServerSettings
	ListMovieScraperSettings
	ListChartSettings
	ListIRCSettings
	ListRSSSettings
}

// ListBaseSettings are what every list has: its name, type and source, and
// the filters of what it brings.
type ListBaseSettings struct {
	// Name is the name of the template
	Name string `comment:"Unique name for this list configuration.\nUsed to identify this list in logs and management interfaces.\nChoose" displayname:"List Configuration Name" longcomment:"Unique name for this list configuration.\nUsed to identify this list in logs and management interfaces.\nChoose a descriptive name that indicates the list source and purpose.\nExample: 'imdb-top250', 'trakt-watchlist', 'popular-movies'" toml:"name"`

	// ListType is the type of the list
	ListType string `comment:"Type of list source to import from.\nAvailable options:\n- 'imdbcsv': IMDB CSV export file\n- 'imdbfile': IMDB" displayname:"List Source Type" longcomment:"Type of list source to import from.\nAvailable options:\n- 'imdbcsv': IMDB CSV export file\n- 'imdbfile': IMDB watchlist file\n- 'seriesconfig': Local TOML series configuration\n- 'moviescraper': Movie scraper (HTML/XPath or CSRF API)\n- 'rottentomatoes': Rotten Tomatoes browse page or editorial guide (url), matched by title and year\n- 'letterboxd': Letterboxd watchlist or list (url), matched by title and year\n- 'traktpublicmovielist': Public Trakt movie list\n- 'traktpublicshowlist': Public Trakt TV show list\n- 'traktmoviepopular': Trakt popular movies\n- 'traktmovieanticipated': Trakt anticipated movies\n- 'traktmovietrending': Trakt trending movies\n- 'traktseriepopular': Trakt popular TV series\n- 'traktserieanticipated': Trakt anticipated TV series\n- 'traktserietrending': Trakt trending TV series\n- 'tmdbmoviepopular': TMDB popular movies\n- 'tmdbmovietrending': TMDB trending movies\n- 'tmdbmovieupcoming': TMDB upcoming movies\n- 'tmdbseriepopular': TMDB popular TV series\n- 'tmdbserietrending': TMDB trending TV series\n- 'newznabrss': Newznab RSS feed\n- 'plexwatchlist': Plex user watchlist\n- 'jellyfinwatchlist': Jellyfin user watchlist\n- 'embywatchlist': Emby user favorites (the jellyfin_* settings with the Emby server)\n- 'radarrlist': the movies of a Radarr library (url, api_key)\n- 'sonarrlist': the series of a Sonarr library (url, api_key)\n- 'kitsuanime': the anime a Kitsu user watches or plans (user)\n- 'myanimelist': the anime a MyAnimeList user watches or plans (user, api_key = client id; added by title)\n- 'tvdbfavorites': TheTVDB favorites (api_key = v4 project key, user = subscriber PIN)\n- 'rssmapped': any RSS or Atom feed (url), its items mapped by the rss_* settings: movies by IMDb id or title and year, series by TVDB id or title\n- 'irc': IRC announce-channel monitoring (uses the irc_* settings)\n- 'comicconfig': Local TOML file of comic series and their numbers (manual_config_file)\n- 'anilistmanga': An AniList user's manga list (url: the user name)\n- 'comicvinevolume': Comic Vine volumes, all their issues (url: volume ids, comma-separated)\nExample: 'imdbcsv' or 'traktmoviepopular' or 'tmdbmoviepopular' or 'moviescraper'" toml:"type"`

	// URL is the url of the list
	URL string `comment:"URL for the list source (when applicable).\nRequired for:\n- Trakt public lists: Full Trakt list URL\n-" displayname:"External List URL" longcomment:"URL for the list source (when applicable).\nRequired for:\n- Trakt public lists: Full Trakt list URL\n- RSS feeds: RSS feed URL\n- IMDB watchlists: IMDB watchlist URL\nNot needed for popular/trending lists or local files.\nExample: 'https://trakt.tv/users/username/lists/listname'\nExample: 'https://rss.example.com/movies.xml'" toml:"url"`

	// Enabled indicates if this template is active
	Enabled bool `comment:"Enable or disable this list configuration.\nWhen true, this list will be processed during scheduled imports.\nWhen" displayname:"Enable List Processing" longcomment:"Enable or disable this list configuration.\nWhen true, this list will be processed during scheduled imports.\nWhen false, this list is ignored and won't be imported.\nUseful for temporarily disabling a list without deleting the config.\nDefault: false when omitted - set it to true explicitly." toml:"enabled"`

	IMDBCSVFile string `comment:"Path to IMDB CSV export file (for type 'imdbfile'; imdbcsv downloads the CSV from url).\nThis should be a CSV file exported" displayname:"IMDB CSV File Path" longcomment:"Path to IMDB CSV export file (for type 'imdbfile'; imdbcsv downloads the CSV from url).\nThis should be a CSV file exported from IMDB containing movie/show data.\nPath can be absolute or relative to the application directory.\nRequired when type is 'imdbfile', ignored for other types.\nExample: './config/movies.csv' or '/path/to/imdb-export.csv'" toml:"imdb_csv_file"`

	// ManualConfigFile is the path of the toml file for manual media configuration
	// Used for series, audiobooks, and music manual monitoring
	ManualConfigFile string `comment:"Path to TOML manual configuration file.\nUsed for series, audiobooks, and music manual monitoring" displayname:"Manual Config File Path" longcomment:"Path to TOML manual configuration file.\nThis file contains manual media definitions for:\n- TV series with custom settings\n- Audiobooks by author or book series\n- Music by artist or album series\nPath can be absolute or relative to the application directory.\nExample: './config/series.toml', './config/audiobooks.toml', or './config/music.toml'" toml:"manual_config_file"`

	// Limit is how many entries should only be processed
	Limit string `comment:"Maximum number of items to import from this list.\nSet to limit large lists to prevent" displayname:"Maximum Items To Import" longcomment:"Maximum number of items to import from this list.\nSet to limit large lists to prevent overwhelming the system.\nUse '0' or leave empty to import all items from the list.\nHigher numbers import more items but take longer to process.\nUseful for testing or limiting popular lists to top items.\nExample: '50' for top 50 items, '0' for all items\nDefault: '0' (all items)" toml:"limit"`

	// MinVotes only import if that number of imdb votes have been reached
	MinVotes int `comment:"Minimum IMDB vote count required for import (filtering criterion).\nOnly items with at least this many" displayname:"Minimum IMDB Vote Count" longcomment:"Minimum IMDB vote count required for import (filtering criterion).\nOnly items with at least this many IMDB votes will be imported.\nHelps filter out obscure or low-quality content.\nSet to 0 to disable vote filtering.\nHigher values result in more popular/mainstream content.\nExample: 1000 for moderately popular, 10000 for very popular\nDefault: 0 (no filtering)" toml:"min_votes"`

	// MinRating only import if that imdb rating has been reached
	MinRating float32 `comment:"Minimum IMDB rating required for import (filtering criterion).\nOnly items with at least this IMDB rating" displayname:"Minimum IMDB Rating" longcomment:"Minimum IMDB rating required for import (filtering criterion).\nOnly items with at least this IMDB rating will be imported.\nHelps filter out low-quality or poorly rated content.\nRating scale is 0.0 to 10.0 (IMDB standard).\nSet to 0.0 to disable rating filtering.\nExample: 6.5 for decent quality, 7.5 for high quality\nDefault: 0.0 (no filtering)" toml:"min_rating"`

	// Excludegenre don't import if it's one of the configured genres
	Excludegenre []string `comment:"List of genres to exclude from import (filtering criterion).\nItems matching any of these genres will" displayname:"Genres To Exclude" longcomment:"List of genres to exclude from import (filtering criterion).\nItems matching any of these genres will be skipped during import.\nUse exact genre names as they appear in IMDB/TMDB/Trakt.\nCommon genres: Action, Comedy, Drama, Horror, Romance, Sci-Fi, Thriller\nLeave empty to disable genre exclusion filtering.\nExample: ['Horror', 'Documentary', 'Reality-TV']" multiline:"true" toml:"exclude_genre"`

	// Includegenre only import if it's one of the configured genres
	Includegenre []string `comment:"List of genres to include in import (filtering criterion).\nOnly items matching at least one of" displayname:"Genres To Include" longcomment:"List of genres to include in import (filtering criterion).\nOnly items matching at least one of these genres will be imported.\nUse exact genre names as they appear in IMDB/TMDB/Trakt.\nCommon genres: Action, Comedy, Drama, Horror, Romance, Sci-Fi, Thriller\nLeave empty to disable genre inclusion filtering (import all genres).\nExample: ['Action', 'Sci-Fi', 'Thriller']" multiline:"true" toml:"include_genre"`

	// ExcludegenreLen is the length of Excludegenre
	ExcludegenreLen int `toml:"-"`

	// IncludegenreLen is the length of Includegenre
	IncludegenreLen int `toml:"-"`

	RemoveFromList bool `comment:"Remove items from the list after successful processing.\nWhen true, items are removed from the source" displayname:"Remove After Processing" longcomment:"Remove items from the list after successful processing.\nWhen true, items are removed from the source list after being imported.\nUseful for one-time imports or clearing processed items from lists.\nWhen false, items remain in the list for future processing.\nCaution: This permanently modifies the source list.\nDefault: false (keep items in list)" toml:"remove_from_list"`

	// ListSync is which way the list syncs with the list it reads: import
	// (the default), export or both.
	ListSync string `comment:"Which way the list syncs with its source list: import (default), export or both.\nFor tmdblist, tmdbshowlist, traktpublicmovielist, traktpublicshowlist, plexwatchlist, jellyfinwatchlist and embywatchlist" displayname:"List Sync" longcomment:"Which way the list syncs with the list it reads (tmdblist and tmdbshowlist: the first tmdb_list; traktpublicmovielist and traktpublicshowlist: the Trakt user list or watchlist; plexwatchlist: the Plex watchlist; jellyfinwatchlist, embywatchlist: the Jellyfin or Emby user's favorites):\n- 'import' (default): its titles are added to the media lists using this list\n- 'export': the titles of the media lists using this list are added to it (nothing is imported)\n- 'both': both ways\nExport writes as the authorized account: TMDB and Trakt need their authorization (TMDB/Trakt Authenticate). Plex, Jellyfin and Emby only take titles their server has. Removals aren't passed on." toml:"list_sync"`

	// SkipEmptySize indicates if releases with an empty size are allowed when
	// searching this list's own custom RSS feed (searcher.validateSize's
	// per-list fallback, distinct from QualityIndexerConfig.SkipEmptySize
	// which only applies to real configured indexers)
	SkipEmptySize bool `comment:"Skip releases with no reported file size when searching this list's own feed.\nWhen true, releases without" displayname:"Skip Empty Size Releases (List)" longcomment:"Skip releases with no reported file size when searching this list's own custom feed.\nWhen true, releases without size information are ignored for this list.\nWhen false (default), releases with missing size information are processed normally.\nOnly relevant for list types that search their own feed directly (e.g. custom RSS lists);\nignored for lists that only import a static set of items (e.g. IMDB CSV, Trakt popular).\nDefault: false" toml:"skip_empty_size"`

	// UserAgent replaces the general user_agent for this list's requests.
	UserAgent string `comment:"User-Agent sent when fetching this list.\nEmpty: the general user_agent" displayname:"HTTP User-Agent String" longcomment:"User-Agent sent with the requests that fetch this list:\nits own URL (IMDB CSV, RSS/Newznab feed, Rotten Tomatoes, Letterboxd,\nmovie scraper and chart pages) and the Radarr, Sonarr, Kitsu, MyAnimeList\nand TVDB favorites lists. Trakt, TMDB, Plex and Jellyfin lists keep the general one.\nUse it when a site blocks the general User-Agent.\nEmpty (default): the general user_agent (scrapers: their browser User-Agent).\nExample: 'Mozilla/5.0 (X11; Linux x86_64) Firefox/128.0'" toml:"user_agent"`
}

// ListTraktSettings are the Trakt list (user, list) of a trakt list type.
type ListTraktSettings struct {
	// TraktUsername is the username who owns the trakt list
	TraktUsername string `comment:"Trakt username for public list access (for Trakt list types).\nThis is the username of the" displayname:"Trakt List Owner Username" longcomment:"Trakt username for public list access (for Trakt list types).\nThis is the username of the person who created/owns the Trakt list.\nRequired for public Trakt lists (traktpublicmovielist, traktpublicshowlist).\nNot needed for popular/trending lists as they don't belong to specific users.\nExample: 'moviefan123' or 'tvshowlover'" toml:"trakt_username"`

	// TraktListName is the listname of the trakt list
	TraktListName string `comment:"Name of the Trakt list to import (for public Trakt lists).\nThis is the list name" displayname:"Trakt List Name" longcomment:"Name of the Trakt list to import (for public Trakt lists).\nThis is the list name as it appears in the Trakt URL.\nRequired for public Trakt lists (traktpublicmovielist, traktpublicshowlist).\nNot needed for popular/trending lists.\nExample: 'my-favorites' or 'must-watch-movies'" toml:"trakt_listname"`

	// TraktListType is the listtype of the trakt list
	TraktListType string `comment:"Content type for Trakt lists (for Trakt list types).\nSpecifies whether the list contains movies or" displayname:"Trakt Content Type" longcomment:"Content type for Trakt lists (for Trakt list types).\nSpecifies whether the list contains movies or TV shows.\nAvailable options:\n- 'movie': List contains movies\n- 'show': List contains TV shows/series\nRequired for public Trakt lists to determine content type.\nExample: 'movie' for movie lists, 'show' for TV series lists" toml:"trakt_listtype"`
}

// ListTmdbSettings are the TMDB discover queries and lists of a tmdb list
// type.
type ListTmdbSettings struct {
	// URLExtensions for discover
	TmdbDiscover []string `comment:"TMDB Discover API URL parameters for dynamic content discovery.\nUse TMDB Discover API parameters to find" displayname:"TMDB Discover Parameters" longcomment:"TMDB Discover API URL parameters for dynamic content discovery.\nUse TMDB Discover API parameters to find movies/shows matching specific criteria.\nParameters should be in URL query format without the base URL.\nSee TMDB API docs: https://developer.themoviedb.org/reference/discover-movie\nSee TMDB API docs: https://developer.themoviedb.org/reference/discover-tv\nExample: ['sort_by=popularity.desc&vote_average.gte=7']\nExample: ['with_genres=28,12&release_date.gte=2020-01-01']" toml:"tmdb_discover"`

	// List IDs of TMDB Lists
	TmdbList []int `comment:"List of TMDB list IDs to import from.\nThese are numeric IDs of public lists on" displayname:"TMDB List IDs" longcomment:"List of TMDB list IDs to import from.\nThese are numeric IDs of public lists on The Movie Database.\nFind list IDs in TMDB list URLs: themoviedb.org/list/{ID}\nMultiple list IDs can be specified to import from several lists.\nRequires themoviedb_apikey to be configured in general settings.\nExample: [1, 28, 1000] for list IDs 1, 28, and 1000" toml:"tmdb_list"`

	// TmdbPages is how many result pages to request per TMDB discover query and
	// per TMDB list. TMDB returns 20 items per page.
	TmdbPages int `comment:"Number of TMDB result pages to fetch per discover query and per list.\nTMDB returns 20 items per page, so 5 pages" displayname:"TMDB Pages To Fetch" longcomment:"Number of TMDB result pages to fetch per discover query and per TMDB list.\nTMDB returns 20 items per page, so 5 pages yields up to 100 items.\nApplies to tmdb_discover and tmdb_list for both movies and series.\nPaging stops early once TMDB reports no further pages, so a value higher\nthan the real page count costs nothing.\nEach page is a separate rate-limited API call - keep this modest.\nUse 0 or 1 for the previous single-page behaviour.\nExample: 5 for up to 100 items\nDefault: 1 (one page)" toml:"tmdb_pages"`
}

// ListServerSettings are the Plex or Jellyfin server of a watchlist list.
type ListServerSettings struct {
	// PlexServerURL is the URL of the Plex Media Server
	PlexServerURL string `comment:"URL of the Plex Media Server for watchlist access.\nShould include protocol and port if needed" displayname:"Plex Server URL" longcomment:"URL of the Plex Media Server for watchlist access.\nShould include protocol (http:// or https://) and port if needed.\nRequired for Plex watchlist integration (type 'plexwatchlist').\nExample: 'https://plex.example.com:32400' or 'http://192.168.1.100:32400'\nLeave empty if not using Plex integration." toml:"plex_server_url"`

	// PlexToken is the authentication token for Plex API access
	PlexToken string `comment:"Plex authentication token for API access.\nRequired to access Plex watchlists and user data" displayname:"Plex Authentication Token" longcomment:"Plex authentication token for API access.\nRequired to access Plex watchlists and user data.\nGet your token from Plex Web App: Account Settings > Privacy > Show Token\nOr use the Plex API to generate a token programmatically.\nRequired for Plex watchlist integration (type 'plexwatchlist').\nExample: 'xxxxxxxxxxxxxxxxxxxx'\nKeep this token secret and secure." toml:"plex_token"`

	// PlexUsername is the Plex username for watchlist access
	PlexUsername string `comment:"Plex username whose watchlist to import from.\nThis should be the username of the Plex account" displayname:"Plex Username" longcomment:"Plex username whose watchlist to import from.\nThis should be the username of the Plex account whose watchlist you want to monitor.\nRequired for Plex watchlist integration (type 'plexwatchlist').\nUsually the same as your Plex account email or display name.\nExample: 'john.doe@example.com' or 'moviefan123'" toml:"plex_username"`

	// JellyfinServerURL is the URL of the Jellyfin Media Server
	JellyfinServerURL string `comment:"URL of the Jellyfin Media Server for watchlist access.\nShould include protocol and port if needed" displayname:"Jellyfin Server URL" longcomment:"URL of the Jellyfin Media Server for watchlist access.\nShould include protocol (http:// or https://) and port if needed.\nRequired for Jellyfin watchlist integration (type 'jellyfinwatchlist').\nExample: 'https://jellyfin.example.com:8096' or 'http://192.168.1.100:8096'\nLeave empty if not using Jellyfin integration." toml:"jellyfin_server_url"`

	// JellyfinToken is the authentication token for Jellyfin API access
	JellyfinToken string `comment:"Jellyfin API key for authentication and access.\nRequired to access Jellyfin watchlists and user data" displayname:"Jellyfin API Key" longcomment:"Jellyfin API key for authentication and access.\nRequired to access Jellyfin watchlists and user data.\nGenerate from Jellyfin Admin Dashboard > API Keys > Add API Key\nRequired for Jellyfin watchlist integration (type 'jellyfinwatchlist').\nExample: 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx'\nKeep this API key secret and secure." toml:"jellyfin_token"`

	// JellyfinUsername is the Jellyfin username for watchlist access
	JellyfinUsername string `comment:"Jellyfin username whose watchlist to import from.\nThis should be the username of the Jellyfin user account" displayname:"Jellyfin Username" longcomment:"Jellyfin username whose watchlist to import from.\nThis should be the username of the Jellyfin user account whose watchlist you want to monitor.\nRequired for Jellyfin watchlist integration (type 'jellyfinwatchlist').\nExample: 'john_doe' or 'moviefan123'" toml:"jellyfin_username"`

	// APIKey is the key a list service needs (Radarr/Sonarr API key,
	// MyAnimeList client id, TheTVDB v4 project key)
	APIKey string `comment:"API key of the list's service (radarrlist, sonarrlist: their API key; myanimelist: the client id; tvdbfavorites: a TheTVDB v4 API key)" displayname:"List API Key" toml:"api_key"`

	// User is the account a list service reads (Kitsu, MyAnimeList user
	// name; TheTVDB subscriber PIN)
	User string `comment:"User of the list's service (kitsuanime, myanimelist: the user name; tvdbfavorites: the subscriber PIN)" displayname:"List User" toml:"user"`
}

// ListMovieScraperSettings set up the scraper of a moviescraper list.
type ListMovieScraperSettings struct {
	// MovieScraperType is the type of scraper to use for movies
	MovieScraperType string `comment:"Type of scraper for movie import.\nOptions: 'htmlxpath', 'csrfapi'" displayname:"Movie Scraper Type" longcomment:"Type of scraper to use for movie import when type='moviescraper'.\nAvailable options:\n- 'htmlxpath': HTML/XPath scraper for static web pages\n- 'csrfapi': CSRF-protected JSON API scraper\nRequired when type is 'moviescraper', ignored for other types.\nExample: 'htmlxpath' for HTML pages, 'csrfapi' for API endpoints" toml:"movie_scraper_type"`

	// MovieScraperStartURL is the starting URL for the movie scraper
	MovieScraperStartURL string `comment:"Starting URL for the movie scraper.\nUsed to obtain tokens and start scraping" displayname:"Movie Scraper Start URL" longcomment:"Starting URL for the movie scraper.\nFor htmlxpath: First page URL to start scraping movies from.\nFor csrfapi: URL to extract CSRF token from before making API calls.\nRequired when type is 'moviescraper'.\nExample: 'https://example.com/movies/' or 'https://example.com/api/auth'" toml:"movie_scraper_start_url"`

	// MovieScraperSiteURL is the base URL for the movie scraping site
	MovieScraperSiteURL string `comment:"Base URL for the scraping site.\nUsed for constructing full URLs from relative paths" displayname:"Movie Scraper Site URL" longcomment:"Base URL for the movie scraping site.\nUsed for constructing full URLs from relative paths found during scraping.\nOptional but recommended for resolving relative URLs correctly.\nExample: 'https://example.com'" toml:"movie_scraper_site_url"`

	// MovieScraperSiteID is the numeric ID for the scraping site
	MovieScraperSiteID uint `comment:"Numeric ID for the scraping site.\nReference only - not used by the scrapers" displayname:"Movie Scraper Site ID" longcomment:"Numeric ID for the movie scraping site.\nReference only: the scrapers do not read or log it.\nCan match external site IDs if applicable.\nExample: 123 or 0 (default)" toml:"movie_scraper_site_id"`

	// MovieSceneNodeXPath is the XPath to select movie containers
	MovieSceneNodeXPath string `comment:"XPath selector for movie containers.\nRequired for htmlxpath scraper type" displayname:"Movie Node XPath" longcomment:"XPath expression to select each movie/item container element on the page.\nRequired for htmlxpath scraper type.\nEach matched node represents one movie to be imported.\nExample: '//div[@class=\"movie-item\"]' or '//article[contains(@class,\"film\")]'" toml:"movie_scene_node_xpath"`

	// MovieTitleXPath is the XPath for title extraction
	MovieTitleXPath string `comment:"XPath selector for extracting movie title.\nRequired for htmlxpath scraper type" displayname:"Movie Title XPath" longcomment:"XPath expression relative to movie node for extracting the title.\nRequired for htmlxpath scraper type.\nCan extract from element text or attribute (set via movie_title_attribute).\nExample: './/h2[@class=\"title\"]/a' or './/span[@class=\"movie-name\"]'" toml:"movie_title_xpath"`

	// MovieYearXPath is the XPath for year extraction
	MovieYearXPath string `comment:"XPath selector for extracting release year.\nOptional for htmlxpath scraper type" displayname:"Movie Year XPath" longcomment:"XPath expression relative to movie node for extracting the release year.\nOptional for htmlxpath scraper type.\nIf IMDB ID is not found, title+year will be used to search TMDB.\nExample: './/span[@class=\"year\"]' or './/time[@datetime]'" toml:"movie_year_xpath"`

	// MovieImdbIDXPath is the XPath for IMDB ID extraction
	MovieImdbIDXPath string `comment:"XPath selector for extracting IMDB ID.\nOptional for htmlxpath scraper type" displayname:"Movie IMDB ID XPath" longcomment:"XPath expression relative to movie node for extracting IMDB ID.\nOptional for htmlxpath scraper type.\nIf IMDB ID is found directly, movie is imported immediately.\nIf not found, will attempt to search TMDB using title+year.\nExample: './/a[contains(@href,\"imdb.com\")]/@href' or './/span[@data-imdb]'" toml:"movie_imdbid_xpath"`

	// MovieURLXPath is the XPath for URL extraction
	MovieURLXPath string `comment:"XPath selector for extracting movie detail URL.\nOptional for htmlxpath scraper type" displayname:"Movie URL XPath" longcomment:"XPath expression relative to movie node for extracting detail page URL.\nOptional for htmlxpath scraper type.\nUseful for logging and tracking which page a movie came from.\nExample: './/a[@class=\"movie-link\"]/@href' or './/h2/a'" toml:"movie_url_xpath"`

	// MovieRatingXPath is the XPath for rating extraction
	MovieRatingXPath string `comment:"XPath selector for extracting rating/score.\nOptional for htmlxpath scraper type" displayname:"Movie Rating XPath" longcomment:"XPath expression relative to movie node for extracting rating or score.\nOptional for htmlxpath scraper type.\nCan be used for filtering or metadata enhancement.\nExample: './/span[@class=\"rating\"]' or './/div[@class=\"score\"]/text()'" toml:"movie_rating_xpath"`

	// MovieGenreXPath is the XPath for genre extraction
	MovieGenreXPath string `comment:"XPath selector for extracting genre(s).\nOptional for htmlxpath scraper type" displayname:"Movie Genre XPath" longcomment:"XPath expression relative to movie node for extracting genre(s).\nOptional for htmlxpath scraper type.\nCan match multiple genre elements which will be combined.\nExample: './/span[@class=\"genre\"]' or './/a[@class=\"category\"]'" toml:"movie_genre_xpath"`

	// MovieReleaseDateXPath is the XPath for release date extraction
	MovieReleaseDateXPath string `comment:"XPath selector for extracting full release date.\nOptional for htmlxpath scraper type" displayname:"Movie Release Date XPath" longcomment:"XPath expression relative to movie node for extracting full release date.\nOptional for htmlxpath scraper type.\nUse this instead of year_xpath for more precise date information.\nExample: './/time[@class=\"release\"]/@datetime' or './/span[@class=\"date\"]'" toml:"movie_release_date_xpath"`

	// MovieTitleAttribute is the HTML attribute to extract title from
	MovieTitleAttribute string `comment:"HTML attribute to extract title from.\nOptional, defaults to text content" displayname:"Movie Title Attribute" longcomment:"HTML attribute to extract title from instead of element text content.\nOptional for htmlxpath scraper, leave empty to use text extraction.\nExample: 'title' to get <div title=\"Movie Name\">, or 'data-title' or 'aria-label'" toml:"movie_title_attribute"`

	// MovieURLAttribute is the HTML attribute to extract URL from
	MovieURLAttribute string `comment:"HTML attribute to extract URL from.\nOptional, defaults to 'href'" displayname:"Movie URL Attribute" longcomment:"HTML attribute to extract URL from.\nOptional for htmlxpath scraper, defaults to 'href' attribute.\nExample: 'href' for <a href=\"...\">, 'data-url', or 'src'" toml:"movie_url_attribute"`

	// MoviePaginationType specifies pagination style
	MoviePaginationType string `comment:"Pagination style: 'sequential' or 'offset'.\nOptional for htmlxpath scraper" displayname:"Movie Pagination Type" longcomment:"Pagination style for htmlxpath movie scraper.\nOptions:\n- 'sequential': Pages numbered 1, 2, 3, 4...\n- 'offset': Pages use offset values like 0, 12, 24, 36...\nDefault: 'sequential'\nExample: Use 'offset' if API uses skip/offset pagination" toml:"movie_pagination_type"`

	// MoviePageIncrement is the increment for offset pagination
	MoviePageIncrement int `comment:"Increment for offset pagination.\nOnly for htmlxpath with offset pagination" displayname:"Movie Page Increment" longcomment:"Increment value for offset pagination.\nOnly used for htmlxpath scraper when pagination_type='offset'.\nDefines how much to increment the offset for each page.\nExample: 12 for pages 0, 12, 24... or 20 for pages 0, 20, 40, 60..." toml:"movie_page_increment"`

	// MoviePageURLPattern is the URL pattern with {page} placeholder
	MoviePageURLPattern string `comment:"URL pattern with {page} placeholder.\nRequired for htmlxpath multi-page scraping" displayname:"Movie Page URL Pattern" longcomment:"URL pattern with {page} placeholder for pagination.\nRequired for htmlxpath scraper when scraping multiple pages.\nThe {page} placeholder will be replaced with page number or offset value.\nExample: 'https://example.com/movies/page/{page}' or 'https://example.com/films?offset={page}'" toml:"movie_page_url_pattern"`

	// MovieCSRFCookieName is the name of the cookie containing CSRF token
	MovieCSRFCookieName string `comment:"Name of cookie containing CSRF token.\nRequired for csrfapi scraper type" displayname:"Movie CSRF Cookie Name" longcomment:"Name of the cookie containing CSRF/XSRF token.\nRequired for csrfapi scraper type.\nToken will be extracted from this cookie after visiting start_url.\nExample: '_csrf', 'csrf_token', 'XSRF-TOKEN', or 'csrftoken'" toml:"movie_csrf_cookie_name"`

	// MovieCSRFHeaderName is the name of the header to send CSRF token in
	MovieCSRFHeaderName string `comment:"Name of header for sending CSRF token.\nRequired for csrfapi scraper type" displayname:"Movie CSRF Header Name" longcomment:"Name of the HTTP header to send CSRF token in for API requests.\nRequired for csrfapi scraper type.\nExample: 'csrf-token', 'X-CSRF-Token', 'X-XSRF-TOKEN', or 'X-CSRFToken'" toml:"movie_csrf_header_name"`

	// MovieAPIURLPattern is the API URL pattern with {page} placeholder
	MovieAPIURLPattern string `comment:"API URL pattern with {page} placeholder.\nRequired for csrfapi scraper type" displayname:"Movie API URL Pattern" longcomment:"API URL pattern with {page} placeholder for pagination.\nRequired for csrfapi scraper type.\nThe {page} placeholder will be replaced with page number for each request.\nExample: 'https://example.com/api/movies?page={page}' or 'https://example.com/api/v1/films/{page}'" toml:"movie_api_url_pattern"`

	// MoviePageStartIndex is the starting page index
	MoviePageStartIndex int `comment:"Starting page index (1, or -1 for 0-based).\nOptional for csrfapi scraper" displayname:"Movie Page Start Index" longcomment:"Starting page index for pagination.\nOptional for csrfapi scraper, defaults to 1 (0 or unset also means 1).\nUse 1 for 1-based pagination (pages 1, 2, 3...).\nUse -1 for 0-based pagination (pages 0, 1, 2...).\nExample: 1 for most APIs, -1 for zero-indexed APIs" toml:"movie_page_start_index"`

	// MovieResultsArrayPath is the JSON path to results array
	MovieResultsArrayPath string `comment:"JSON path to results array.\nRequired for csrfapi scraper type" displayname:"Movie Results Array Path" longcomment:"JSON path to the array of movie results in API response.\nRequired for csrfapi scraper type.\nSupports nested paths using dot notation.\nExample: 'movies', 'data.results', 'response.films', or 'items'" toml:"movie_results_array_path"`

	// MovieTitleField is the JSON field for title
	MovieTitleField string `comment:"JSON field name for movie title.\nRequired for csrfapi scraper type" displayname:"Movie Title Field" longcomment:"JSON field name for movie title in API response objects.\nRequired for csrfapi scraper type.\nExample: 'name', 'title', 'movie_name', or 'originalTitle'" toml:"movie_title_field"`

	// MovieYearField is the JSON field for year
	MovieYearField string `comment:"JSON field name for release year.\nOptional for csrfapi scraper type" displayname:"Movie Year Field" longcomment:"JSON field name for release year in API response objects.\nOptional for csrfapi scraper type.\nIf IMDB ID is not found, title+year will be used to search TMDB.\nExample: 'year', 'release_year', 'releaseYear', or 'releaseDate'" toml:"movie_year_field"`

	// MovieImdbIDField is the JSON field for IMDB ID
	MovieImdbIDField string `comment:"JSON field name for IMDB ID.\nOptional for csrfapi scraper type" displayname:"Movie IMDB ID Field" longcomment:"JSON field name for IMDB ID in API response objects.\nOptional for csrfapi scraper type.\nIf IMDB ID is found, movie is imported immediately.\nIf not found, will search TMDB using title+year.\nExample: 'imdb_id', 'imdbID', 'externalIds.imdb', or 'imdb'" toml:"movie_imdbid_field"`

	// MovieURLField is the JSON field for URL
	MovieURLField string `comment:"JSON field name for movie URL.\nOptional for csrfapi scraper type" displayname:"Movie URL Field" longcomment:"JSON field name for movie detail URL in API response objects.\nOptional for csrfapi scraper type.\nUseful for logging and tracking source URLs.\nExample: 'path', 'url', 'movie_url', or 'link'" toml:"movie_url_field"`

	// MovieRatingField is the JSON field for rating
	MovieRatingField string `comment:"JSON field name for rating/score.\nOptional for csrfapi scraper type" displayname:"Movie Rating Field" longcomment:"JSON field name for rating or score in API response objects.\nOptional for csrfapi scraper type.\nCan be used for filtering or metadata enhancement.\nExample: 'rating', 'score', 'vote_average', 'imdbRating', or 'tmdbRating'" toml:"movie_rating_field"`

	// MovieGenreField is the JSON field for genre
	MovieGenreField string `comment:"JSON field name for genre(s).\nOptional for csrfapi scraper type" displayname:"Movie Genre Field" longcomment:"JSON field name for genre(s) in API response objects.\nOptional for csrfapi scraper type.\nCan be array of strings or comma-separated string.\nExample: 'genres', 'genre', 'category', or 'genreNames'" toml:"movie_genre_field"`

	// MovieReleaseDateField is the JSON field for release date
	MovieReleaseDateField string `comment:"JSON field name for release date.\nOptional for csrfapi scraper type" displayname:"Movie Release Date Field" longcomment:"JSON field name for full release date in API response objects.\nOptional for csrfapi scraper type.\nUse this instead of year_field for more precise date information.\nExample: 'releaseDate', 'release_date', 'premiered', or 'first_air_date'" toml:"movie_release_date_field"`

	// MovieDateFormat is the date format string (Go time format)
	MovieDateFormat string `comment:"Date format string (Go time format).\nLeave empty for ISO 8601" displayname:"Movie Date Format" longcomment:"Date format string in Go time format for parsing dates.\nLeave empty for automatic ISO 8601 parsing.\nExamples:\n- '2006-01-02' for YYYY-MM-DD format\n- 'Jan 2, 2006' for 'May 15, 2024' format\n- '2006' for just year\n- '' (empty) for automatic ISO 8601 parsing" toml:"movie_date_format"`

	// MovieWaitSeconds is the seconds to wait between requests
	MovieWaitSeconds int `comment:"Seconds to wait between requests.\nDefault: 2" displayname:"Movie Wait Seconds" longcomment:"Seconds to wait between scraper requests to avoid rate limiting.\nDefault: 2 seconds if not specified.\nIncrease for strict rate-limited sites to avoid being blocked.\nExample: 2 for normal sites, 5 for careful scraping, 15 for strict rate limits" toml:"movie_wait_seconds"`
}

// ListChartSettings set up the chart or bestseller page of a musiccharts
// or bookbestsellers list.
type ListChartSettings struct {
	// ChartEntryNodeXPath is the XPath to select each chart/bestseller entry node
	ChartEntryNodeXPath string `comment:"XPath selector for chart/bestseller entries.\nRequired for musiccharts and bookbestsellers list types" displayname:"Chart Entry Node XPath" longcomment:"XPath expression to select each chart or bestseller entry element on the page.\nRequired for musiccharts and bookbestsellers list types.\nExample (offiziellecharts.de): '//tr[contains(@class,\"drill-down-link\")]'\nExample (officialcharts.com):  '//li[contains(@class,\"chart-item\")]'\nExample (bestsellerliste.de): '//ol[contains(@class,\"list\")]/li'" toml:"chart_entry_node_xpath"`

	// ChartTitleXPath is the XPath for album/book title extraction relative to the entry node
	ChartTitleXPath string `comment:"XPath selector for album/book title.\nRequired for musiccharts and bookbestsellers" displayname:"Chart Title XPath" longcomment:"XPath expression relative to the entry node for extracting the album or book title.\nRequired for musiccharts and bookbestsellers list types.\nExample: './/span[@class=\"title\"]' or './/h3'" toml:"chart_title_xpath"`

	// ChartArtistXPath is the XPath for artist/author name extraction relative to the entry node
	ChartArtistXPath string `comment:"XPath selector for artist or author name.\nOptional for musiccharts and bookbestsellers" displayname:"Chart Artist/Author XPath" longcomment:"XPath expression relative to the entry node for extracting the artist or author name.\nOptional — leave empty if the page only lists titles.\nExample: './/span[@class=\"artist\"]' or './/div[@class=\"author\"]'" toml:"chart_artist_xpath"`

	// ChartTitleAttribute is the optional HTML attribute to extract the title from (defaults to inner text)
	ChartTitleAttribute string `comment:"HTML attribute for title.\nOptional, defaults to inner text" displayname:"Chart Title Attribute" longcomment:"HTML attribute to extract the album/book title from instead of the element's inner text.\nLeave empty to use inner text (most common).\nExample: 'title', 'data-title', or 'aria-label'" toml:"chart_title_attribute"`

	// ChartArtistAttribute is the optional HTML attribute to extract the artist/author from (defaults to inner text)
	ChartArtistAttribute string `comment:"HTML attribute for artist/author.\nOptional, defaults to inner text" displayname:"Chart Artist/Author Attribute" longcomment:"HTML attribute to extract the artist/author name from instead of the element's inner text.\nLeave empty to use inner text (most common).\nExample: 'data-artist' or 'aria-label'" toml:"chart_artist_attribute"`

	// ChartDefaultArtist is the fallback artist/author name used when the XPath yields an empty value.
	// Useful for compilation charts where there is no per-entry artist (e.g. set to "Various Artists").
	ChartDefaultArtist string `comment:"Fallback artist or author when XPath returns empty.\nE.g. 'Various Artists' for compilation charts" displayname:"Chart Default Artist/Author" longcomment:"Fallback artist or author name used when chart_artist_xpath is empty or the XPath returns no text.\nTypically set to 'Various Artists' for compilation album charts where no per-entry artist is listed.\nLeave empty to keep artist/author blank when not found.\nExample: 'Various Artists'" toml:"chart_default_artist"`

	// ChartDateURLPattern is the URL template used when importing a chart for a specific date.
	// Use {date} as the placeholder for the formatted date value.
	// Leave empty to disable date-specific imports for this list.
	// Examples:
	//   offiziellecharts.de:  "https://www.offiziellecharts.de/charts/compilation/for-date-{date}"
	//   officialcharts.com:   "https://www.officialcharts.com/charts/albums-chart/{date}/7501/"
	ChartDateURLPattern string `comment:"URL pattern for date-specific chart imports.\nUse {date} as placeholder.\nExample: 'https://www.offiziellecharts.de/charts/compilation/for-date-{date}'" displayname:"Chart Date URL Pattern" longcomment:"URL template used when importing a chart for a specific date via the API.\nThe {date} placeholder is replaced with the date formatted according to chart_date_format.\nLeave empty to disable date-specific imports for this list.\nExamples:\n  offiziellecharts.de: 'https://www.offiziellecharts.de/charts/compilation/for-date-{date}'\n  officialcharts.com:  'https://www.officialcharts.com/charts/albums-chart/{date}/7501/'" toml:"chart_date_url_pattern"`

	// ChartDateFormat controls how the date is formatted into {date} in ChartDateURLPattern.
	// Special values:
	//   "timestamp_ms" (or empty) - Unix millisecond timestamp, e.g. 1704412800000
	//   "timestamp"               - Unix second timestamp, e.g. 1704412800
	// Any other value is treated as a Go time layout string, e.g. "20060102" for YYYYMMDD.
	ChartDateFormat string `comment:"How to format the date in the URL.\n'timestamp_ms' = Unix ms, 'timestamp' = Unix s, or a Go time layout like '20060102'" displayname:"Chart Date Format" longcomment:"Controls how the date value is formatted when building the date-specific URL.\nSpecial values:\n  'timestamp_ms' or empty - Unix millisecond timestamp (e.g. 1704412800000)\n  'timestamp'             - Unix second timestamp   (e.g. 1704412800)\nAny other value is used as a Go time.Format layout string:\n  '20060102' for YYYYMMDD  (officialcharts.com)\n  '2006-01-02' for ISO date\nDefault: 'timestamp_ms' (empty)" toml:"chart_date_format"`
}

// ListRSSSettings map the items of an rssmapped list's feed.
type ListRSSSettings struct {
	RSSTitleField string `comment:"Item field with the title (type 'rssmapped').\nDefault: 'title'" displayname:"RSS Title Field" longcomment:"Element of an RSS <item> or Atom <entry> that holds the title, by its name without namespace prefix (e.g. 'title', 'description'); 'element@attribute' reads an attribute (e.g. 'enclosure@url'). Several, comma-separated: the first one with a value.\nDefault: 'title'" toml:"rss_title_field"`

	RSSTitleRegex string `comment:"Regular expression on the title (type 'rssmapped').\nGroups 'title' and 'year'; else group 1 is the title" displayname:"RSS Title Regex" longcomment:"Regular expression applied to the title field, to cut the title (and year) out of e.g. 'New: The Matrix (1999) [1080p]'. Named groups (?P<title>...) and (?P<year>...); without names, group 1 is the title.\nEmpty: the title as it is; a year in brackets at its end is taken as the year.\nExample: '^(?P<title>.+?) \\((?P<year>\\d{4})\\)'" toml:"rss_title_regex"`

	RSSYearField string `comment:"Item field with the year (type 'rssmapped').\nEmpty: from the title" displayname:"RSS Year Field" longcomment:"Element (or 'element@attribute') whose text contains the year; the first year 1800-2099 in it counts.\nEmpty: a year in brackets at the end of the title, or the regex's 'year' group." toml:"rss_year_field"`

	RSSImdbField string `comment:"Item field(s) with the IMDb id (type 'rssmapped').\nEmpty: searched in the whole item" displayname:"RSS IMDb Field" longcomment:"Element(s) (or 'element@attribute') searched for an IMDb id (tt1234567), e.g. 'link' for a link to imdb.com or 'id' for <imdb:id>. Comma-separated: the first with a value.\nEmpty: every element and attribute of the item is searched.\nMovies without an IMDb id are looked up by title and year." toml:"rss_imdb_field"`

	RSSTvdbField string `comment:"Item field with the TVDB id (type 'rssmapped', series).\nEmpty: series by title" displayname:"RSS TVDB Field" longcomment:"Element (or 'element@attribute') whose first number is the TVDB id of a series, e.g. 'tvdb_id' or 'guid'.\nEmpty: series are added by their title." toml:"rss_tvdb_field"`
}

// ListIRCSettings set up the IRC announce channel of an irc list.
type ListIRCSettings struct {
	// IRCServer is the IRC server address in host:port form (e.g. "irc.tracker.org:6697").
	IRCServer string `comment:"IRC server address as host:port (for type 'irc').\nExample: 'irc.tracker.org:6697'" displayname:"IRC Server" longcomment:"IRC server to connect to for announce-channel monitoring (type 'irc').\nFormat is host:port, e.g. 'irc.tracker.org:6697'.\nUse the TLS port (commonly 6697) together with irc_use_tls = true." toml:"irc_server"`

	// IRCUseTLS enables a TLS connection to the IRC server.
	IRCUseTLS bool `comment:"Use TLS for the IRC connection (for type 'irc').\nEnable for TLS ports such as 6697." displayname:"IRC Use TLS" longcomment:"When true, connect to the IRC server over TLS.\nUse together with a TLS port (commonly 6697).\nDefault: false (plaintext, typically port 6667)." toml:"irc_use_tls"`

	// IRCNick is the nickname to register on the IRC network.
	IRCNick string `comment:"Nickname to use on the IRC network (for type 'irc')." displayname:"IRC Nickname" longcomment:"Nickname to register on the IRC network when monitoring announce channels.\nMust be unique on the network; some trackers require it to match your registered account." toml:"irc_nick"`

	// IRCNickServPassword, when set, sends a NickServ IDENTIFY after connecting.
	IRCNickServPassword string `comment:"NickServ password (for type 'irc').\nWhen set, an IDENTIFY is sent after connecting." displayname:"IRC NickServ Password" longcomment:"Password used to authenticate with NickServ after connecting.\nWhen set, the feed sends 'PRIVMSG NickServ :IDENTIFY <password>'.\nLeave empty if the network/account does not require authentication.\nKeep this value secret." toml:"irc_nickserv_password"`

	// IRCInviteCommand is an optional command sent to a bot to be invited into announce channels.
	IRCInviteCommand string `comment:"Optional invite command sent after auth (for type 'irc').\nExample: 'PRIVMSG Inviter :!invite <user> <key>'" displayname:"IRC Invite Command" longcomment:"Optional raw IRC command sent after authentication to request an invite into the announce channels.\nMany private trackers require messaging an invite bot before they let you JOIN.\nExample: 'PRIVMSG Inviter :!invite myuser mykey'\nLeave empty if no invite step is needed." toml:"irc_invite_command"`

	// IRCChannels are the announce channels to join.
	IRCChannels []string `comment:"Announce channels to join (for type 'irc').\nExample: ['#announce']" displayname:"IRC Channels" longcomment:"List of IRC channels to join and monitor for release announcements.\nInclude the leading '#'.\nExample: ['#announce', '#tracker-announce']" multiline:"true" toml:"irc_channels"`

	// IRCAnnounceNicks restricts which sender nicks are treated as announcements.
	// Empty means accept messages from any nick in the joined channels.
	IRCAnnounceNicks []string `comment:"Sender nicks whose messages are treated as announcements (for type 'irc').\nEmpty = accept all nicks." displayname:"IRC Announce Nicks" longcomment:"Restricts which sender nicknames are parsed as release announcements.\nUsually the tracker's announce bot nick(s).\nLeave empty to accept messages from any nick in the joined channels.\nExample: ['AnnounceBot']" multiline:"true" toml:"irc_announce_nicks"`

	// IRCAnnounceRegex is a Go regexp with named capture groups used to extract release fields.
	// Recognised groups by media type: movie -> imdb; series -> title,tvdb; music -> title,artist;
	// books/audiobooks -> title,author. A 'year' group is optional.
	IRCAnnounceRegex string `comment:"Go regexp with named groups to parse announce lines (for type 'irc').\nGroups: imdb (movies), title+tvdb (series), title+artist (music), title+author (books)." displayname:"IRC Announce Regex" longcomment:"Go regular expression with named capture groups applied to each announce line.\nRecognised groups depend on the media type of the list's parent config:\n  movies            -> 'imdb'  (e.g. tt1234567)\n  series            -> 'title', 'tvdb'\n  music             -> 'title', 'artist'\n  books/audiobooks  -> 'title', 'author'\nAn optional 'year' group is accepted for all types.\nExample: '\\\\[New\\\\]\\\\s+(?P<title>.+?)\\\\s+-\\\\s+(?P<artist>.+?)\\\\s+-'" toml:"irc_announce_regex"`

	// IRCReadSeconds is how long each scheduled run listens to the channels before returning.
	IRCReadSeconds int `comment:"Seconds the first run waits for initial announcements (for type 'irc').\nDefault: 30 when unset." displayname:"IRC Initial Wait Seconds" longcomment:"The IRC connection is kept open in the background and announcements are buffered continuously.\nEach scheduled feed run drains whatever has been buffered since the previous run.\nThis value only applies to the very first run after a session starts: it is how long that run\nwaits for the first announcements to arrive before returning.\nDefault: 30 seconds when 0 or unset." toml:"irc_read_seconds"`
}

// IndexersConfig defines the configuration for indexers.
type IndexersConfig struct {
	// Name is the name of the template
	Name string `comment:"Unique name for this indexer configuration.\nUsed to identify this indexer in quality profiles and logs.\nChoose" displayname:"Indexer Configuration Name" longcomment:"Unique name for this indexer configuration.\nUsed to identify this indexer in quality profiles and logs.\nChoose a descriptive name that identifies the indexer site.\nExample: 'nzbgeek', 'drunkenslug', 'nzbfinder'" toml:"name"`

	// IndexerType is the API of the indexer: newznab, torznab or torrent
	// (all spoken by the newznab provider), torrentrss (RSS feed only).
	IndexerType string `comment:"API of this indexer: newznab (Usenet), torznab or torrent (Jackett, Prowlarr, ...), torrentrss (only an RSS feed)." displayname:"Indexer Protocol Type" longcomment:"API of this indexer:\n- newznab: Usenet indexers and NZBHydra\n- torznab or torrent: torrent indexers with a Torznab API (Jackett, Prowlarr); the same client as newznab\n- torrentrss: a feed that has no search, used only by the RSS searches\nWhether releases are NZBs or torrents is the protocol setting.\nExample: 'newznab'" toml:"type"`

	// URL is the main url of the indexer
	URL string `comment:"Base URL of the indexer website.\nThis should be the main domain without any API paths.\nDo" displayname:"Indexer Base URL" longcomment:"Base URL of the indexer website.\nThis should be the main domain without any API paths.\nDo not include '/api' or other paths - they're added automatically.\nMust include protocol (http:// or https://).\nExample: 'https://api.nzbgeek.info' or 'https://drunkenslug.com'" toml:"url"`

	// Apikey is the apikey for the indexer
	Apikey string `comment:"API key for accessing this indexer.\nObtained from your indexer account settings or profile page for authentication" displayname:"Indexer API Key" longcomment:"API key for accessing this indexer.\nObtained from your indexer account settings or profile page.\nRequired for authentication and to track your usage limits.\nKeep this key secret and don't share it publicly.\nSome indexers call this 'API Token' or 'RSS Key'.\nExample: 'a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0'" toml:"apikey"`

	// Userid is the userid for rss queries to the indexer if needed
	Userid string `comment:"User ID for RSS feed access (if required by the indexer).\nSome indexers require both API" displayname:"Indexer User ID" longcomment:"User ID for RSS feed access (if required by the indexer).\nSome indexers require both API key and user ID for RSS feeds.\nUsually found in your indexer account settings alongside the API key.\nLeave empty if the indexer doesn't require a user ID.\nExample: '12345' or 'username123'" toml:"userid"`

	// Enabled indicates if this template is active
	Enabled bool `comment:"Enable or disable this indexer configuration.\nWhen true, this indexer will be used for searches.\nWhen false," displayname:"Enable Indexer Configuration" longcomment:"Enable or disable this indexer configuration.\nWhen true, this indexer will be used for searches.\nWhen false, this indexer is ignored and won't be queried.\nUseful for temporarily disabling problematic indexers.\nDefault: false when omitted - set it to true explicitly." toml:"enabled"`

	// Rssenabled indicates if this template is active for rss queries
	Rssenabled bool `comment:"Enable RSS feed monitoring for this indexer.\nWhen true, RSS feeds are checked for new releases" displayname:"Enable RSS Monitoring" longcomment:"Enable RSS feed monitoring for this indexer.\nWhen true, RSS feeds are checked for new releases automatically.\nWhen false, only manual searches are performed on this indexer.\nRSS monitoring helps catch new releases quickly.\nDefault: false when omitted - set it to true explicitly." toml:"rss_enabled"`

	// Addquotesfortitlequery indicates if quotes should be added to a title query
	Addquotesfortitlequery bool `comment:"Add quotes around title searches for exact matching. \nWhen true, searches like 'Movie Title' become '\"Movie Title\"'. \nImproves search accuracy but may reduce results. \nSome indexers work better with quotes, others without. \nTest with your indexer to see which works better. \nDefault: false" displayname:"Add Quotes Title Search" toml:"add_quotes_for_title_query"`

	// MaxEntries is the maximum number of entries to process, default is 100
	MaxEntries    uint16 `comment:"Maximum number of search results to retrieve per query.\nHigher values get more results but increase" displayname:"Maximum Search Results" longcomment:"Maximum number of search results to retrieve per query.\nHigher values get more results but increase processing time and API usage.\nSome indexers have limits on how many results they return.\nTypical range: 50-500 depending on indexer capabilities.\nDefault: 100" toml:"max_entries"`
	MaxEntriesStr string `                                                                                                                                                                                                                                                                                                                                                                                                                                          toml:"-"`
	// RssEntriesloop is the number of rss calls to make to find last processed release, default is 2
	RssEntriesloop uint8 `comment:"Number of RSS feed pages to check for finding the last processed release.\nHigher values ensure" displayname:"RSS Feed Pages" longcomment:"Number of RSS feed pages to check for finding the last processed release.\nHigher values ensure no releases are missed but increase API usage.\nUsed to determine where to resume RSS processing after downtime.\nIncrease if you frequently miss releases during outages.\nRange: 1-10 depending on indexer activity and downtime frequency.\nDefault: 2" toml:"rss_entries_loop"`

	// OutputAsJSON indicates if the indexer should return json instead of xml
	// Not recommended since the conversion is sometimes different
	OutputAsJSON bool `comment:"Request JSON format instead of XML from the indexer.\nSome indexers support JSON responses which can" displayname:"Request JSON Format" longcomment:"Request JSON format instead of XML from the indexer.\nSome indexers support JSON responses which can be faster to parse.\nNot recommended as JSON conversion may lose data or format differently.\nOnly enable if you experience XML parsing issues with this indexer.\nDefault: false (use XML format)" toml:"output_as_json"`

	// Customapi is used if the indexer needs a different value then 'apikey' for the key
	Customapi string `comment:"Custom API parameter name if the indexer doesn't use 'apikey'.\nMost indexers use 'apikey' but some" displayname:"Custom API Parameter Name" longcomment:"Custom API parameter name if the indexer doesn't use 'apikey'.\nMost indexers use 'apikey' but some use different parameter names.\nCommon alternatives: 'api_key', 'token', 'key', 'apitoken'\nLeave empty if the indexer uses the standard 'apikey' parameter.\nCheck your indexer's API documentation for the correct parameter name.\nExample: 'api_key' or 'token'" toml:"custom_api"`

	// Customurl is used if the indexer needs a different API endpoint than url/api.
	// It may be a path below URL or a full URL; the API key is added unless present.
	Customurl string `comment:"Custom API path or full URL if the indexer doesn't use the standard '/api' path" displayname:"Custom API Path/URL" longcomment:"Custom API endpoint if the indexer doesn't use the standard '/api' path.\nEither a path below the indexer URL, e.g. '/newznab/api' or '/api/v2',\nor a full URL, e.g. 'https://indexer.example/api/v2'. It may carry its own query string.\nThe API key (parameter from Custom API, default 'apikey') is added unless the URL already contains it.\nUsed for searches and the capabilities check; RSS uses Custom RSS URL.\nLeave empty for the standard '/api' path." toml:"custom_url"`

	// Customrssurl is used if the indexer uses a custom rss url (not url/rss/)
	Customrssurl string `comment:"Custom RSS URL path if different from the standard '/rss'.\nSome indexers use non-standard RSS paths" displayname:"Custom RSS Path" longcomment:"Custom RSS URL path if different from the standard '/rss'.\nSome indexers use non-standard RSS paths or completely different URLs.\nCan be a relative path (e.g., '/feed') or absolute URL.\nLeave empty if the indexer uses the standard '/rss' path.\nCheck your indexer's RSS feed URL in their documentation.\nExample: '/feed' or 'https://indexer.com/rss.php'" toml:"custom_rss_url"`

	// Customrsscategory is used if the indexer uses something other than &t= for rss categories
	Customrsscategory string `comment:"Custom RSS category parameter if different from the standard '&t='.\nMost Newznab indexers use '&t=' for category filtering in RSS feeds" displayname:"Custom RSS Category Parameter" longcomment:"Custom RSS category parameter if different from the standard '&t='.\nMost Newznab indexers use '&t=' for category filtering in RSS feeds.\nSome indexers use different parameters like '&cat=' or '&category='.\nLeave empty if the indexer uses the standard '&t=' parameter.\nCheck your indexer's RSS URL format for the correct parameter.\nExample: '&cat=' or '&category='" toml:"custom_rss_category"`

	// Limitercalls is the number of calls allowed in Limiterseconds
	Limitercalls int `comment:"Number of API calls allowed within the limiter_seconds timeframe.\nUsed to respect the indexer's rate limiting" displayname:"API Calls Per Window" longcomment:"Number of API calls allowed within the limiter_seconds timeframe.\nUsed to respect the indexer's rate limiting to avoid being banned.\nCheck your indexer's API documentation for their rate limits.\nCommon limits: 1-10 calls per second depending on the indexer.\nSet conservatively to avoid hitting limits during busy periods.\nDefault: 0 = 5 calls per 20 seconds (used together with limiter_seconds)" toml:"limiter_calls"`

	// Limiterseconds is the number of seconds for Limitercalls calls
	Limiterseconds uint8 `comment:"Time window in seconds for the limiter_calls limit.\nDefines the period over which the call limit" displayname:"Rate Limit Window Seconds" longcomment:"Time window in seconds for the limiter_calls limit.\nDefines the period over which the call limit applies.\nTogether with limiter_calls, controls the rate limiting.\nExample: limiter_calls=5, limiter_seconds=10 = 5 calls per 10 seconds.\nMost indexers use per-second limits, so typically set to 1.\nDefault: 0 = 20 seconds (5 calls per 20 seconds when limiter_calls is 0 too)" toml:"limiter_seconds"`

	// LimitercallsDaily is the number of calls allowed daily, 0 is unlimited
	LimitercallsDaily int `comment:"Maximum number of API calls allowed per day (24-hour period).\nHelps stay within daily API limits" displayname:"Daily API Call Limit" longcomment:"Maximum number of API calls allowed per day (24-hour period).\nHelps stay within daily API limits imposed by some indexers.\nSet to 0 for unlimited daily calls (only rate limiting applies).\nCheck your indexer account for daily API call limits.\nUseful for free accounts with daily restrictions.\nExample: 100 for limited accounts, 0 for unlimited\nDefault: 0 (unlimited)" toml:"limiter_calls_daily"`

	// MaxAge is the maximum age of releases in days
	MaxAge uint16 `comment:"Maximum age of releases to consider during searches (in days).\nReleases older than this age will" displayname:"Maximum Release Age Days" longcomment:"Maximum age of releases to consider during searches (in days).\nReleases older than this age will be ignored.\nHelps focus on recent releases and reduces processing time.\nSet to 0 to disable age filtering (search all releases).\nTypical values: 30-365 days depending on content preferences.\nExample: 90 for 3 months, 365 for 1 year\nDefault: 0 (no age limit)" toml:"max_age"`

	// DisableTLSVerify disables SSL Certificate Checks
	DisableTLSVerify bool `comment:"Disable SSL certificate verification for this indexer.\nOnly enable if the indexer has SSL certificate issues.\nThis" displayname:"Disable SSL Certificate Verification" longcomment:"Disable SSL certificate verification for this indexer.\nOnly enable if the indexer has SSL certificate issues.\nThis reduces security by allowing invalid/expired certificates.\nUse only as a last resort for indexers with certificate problems.\nMost indexers should work with SSL verification enabled.\nDefault: false (SSL verification enabled)" toml:"disable_tls_verify"`

	// DisableCompression disables compression of data
	DisableCompression bool `comment:"Disable HTTP compression for requests to this indexer.\nCompression reduces bandwidth usage and improves performance.\nOnly disable" displayname:"Disable HTTP Compression" longcomment:"Disable HTTP compression for requests to this indexer.\nCompression reduces bandwidth usage and improves performance.\nOnly disable if the indexer has issues with compressed responses.\nMost indexers support compression and it should remain enabled.\nMay be needed for older or misconfigured indexers.\nDefault: false (compression enabled)" toml:"disable_compression"`

	// TimeoutSeconds is the timeout in seconds for queries
	TimeoutSeconds uint16 `comment:"Maximum time to wait for indexer responses (in seconds).\nRequests taking longer than this will be" displayname:"Request Timeout Seconds" longcomment:"Maximum time to wait for indexer responses (in seconds).\nRequests taking longer than this will be cancelled.\nSet higher for slow indexers, lower for fast ones.\nToo low causes timeouts, too high delays error detection.\nTypical range: 30-120 seconds depending on indexer performance.\nExample: 60 for average indexers, 120 for slow ones\nDefault: 60" toml:"timeout_seconds"`

	// Protocol is usenet or torrent ("" guessed from the URL: torznab or
	// torrent in it means torrent).
	Protocol string `comment:"usenet or torrent; empty: guessed from the URL (torznab or torrent in it: torrent)." displayname:"Protocol" longcomment:"What the indexer finds: usenet (NZB files) or torrent.\nEmpty: guessed from the URL - torznab or torrent in it means torrent, else usenet.\nSet it for indexers whose URL doesn't tell, such as Prowlarr or Jackett ones.\nUsed for prefer_protocol of the qualities and to send releases only to a fitting download client." toml:"protocol"`

	TrustWithIMDBIDs bool `comment:"trust indexer imdb ids - can be problematic for RSS scans - some indexers tag wrong"                       displayname:"Trust Indexer IMDB IDs" toml:"trust_with_imdb_ids"`
	TrustWithTVDBIDs bool `comment:"Trust TVDB IDs provided by this indexer for TV show identification.\nWhen true, indexer-provided TVDB IDs" displayname:"Trust Indexer TVDB IDs" toml:"trust_with_tvdb_ids" longcomment:"Trust TVDB IDs provided by this indexer for TV show identification.\nWhen true, indexer-provided TVDB IDs are used for matching.\nWhen false, titles are used for matching instead of IDs.\nSome indexers provide incorrect TVDB IDs, especially in RSS feeds.\nDisable if you notice incorrect TV show matches from this indexer.\nDefault: false (don't trust indexer TVDB IDs)"`

	// CheckTitleOnIDSearch is a bool indicating if the title of the release should be checked during an id based search? - default: false
	CheckTitleOnIDSearch bool `comment:"Verify release titles even when searching by IMDB/TVDB ID.\nWhen true, both ID and title must" displayname:"Verify Title On ID Search" longcomment:"Verify release titles even when searching by IMDB/TVDB ID.\nWhen true, both ID and title must match for a release to be accepted.\nWhen false, only the ID needs to match (faster but less accurate).\nUseful when trust_with_imdb_ids or trust_with_tvdb_ids is enabled.\nHelps prevent incorrect matches from indexers with unreliable IDs.\nDefault: false (ID matching only)" toml:"check_title_on_id_search"`
}

type PathsConfig struct {
	// Name is the name of the media template
	Name string `comment:"Unique name for this path configuration.\nUsed to identify this path template in media configurations.\nChoose a" displayname:"Path Configuration Name" longcomment:"Unique name for this path configuration.\nUsed to identify this path template in media configurations.\nChoose a descriptive name that indicates the media type or purpose.\nExample: 'movies-4k', 'tv-shows', 'anime', 'documentaries'" toml:"name"`
	// Path is the path where the media will be stored
	Path           string `comment:"Absolute path where media files will be organized and stored. \nThis is the root directory for your media library" displayname:"Media Storage Directory" longcomment:"Absolute path where media files will be organized and stored. \nThis is the root directory for your media library. \nMust be an absolute path accessible to the application. \nEnsure the directory exists and has proper read/write permissions. \nExample: '/media/movies', '/mnt/storage/tv-shows', 'D:\\\\Movies'" toml:"path"`
	MinFreeSpaceGB uint16 `comment:"Free space in GB to keep on this drive. 0 uses the General setting."                                               displayname:"Minimum Free Space (GB)" longcomment:"Overrides the General minimum free space for this path. Set to 0 to use the General setting. The reserve applies before sending downloads to the first library path and when copying files to this path across drives."                                                                                                toml:"min_free_space_gb"`
	// StorageLowSpacePercent and StorageCriticalSpacePercent override the
	// General storage alert thresholds for this folder.
	StorageLowSpacePercent      int `comment:"Free space in percent below which this folder gets a low-space alert. 0 uses the General setting, -1 = no space alerts for this folder."  displayname:"Low Space Alert (%)"      longcomment:"Overrides storage_low_space_percent of [general] for this folder: the scheduled storage check (interval_storage_check of the Default scheduler, Storage alert and Incidents) and the Storage Health page warn when the folder's drive has less free space than this, in percent of its size.\nUseful for a big drive that is meant to stay nearly full: e.g. 2 on a 20 TB drive still leaves 400 GB.\n-1 switches the space alerts of this folder off (an unreachable folder is still reported).\nDefault: 0 (the General setting)" toml:"storage_low_space_percent"`
	StorageCriticalSpacePercent int `comment:"Free space in percent below which this folder gets a critical alert. 0 uses the General setting, -1 = no critical alert for this folder." displayname:"Critical Space Alert (%)" longcomment:"Overrides storage_critical_space_percent of [general] for this folder: below this free space the storage check reports the folder as critical.\nMust not be above the folder's low space limit.\n-1: never critical (only the low-space alert).\nDefault: 0 (the General setting)"                                                                                                                                                                                                                                                  toml:"storage_critical_space_percent"`
	// AllowedVideoExtensions lists the allowed video file extensions
	AllowedVideoExtensions []string `comment:"List of video file extensions that will be processed and renamed.\nThese files are considered main" displayname:"Video File Extensions" longcomment:"List of video file extensions that will be processed and renamed.\nThese files are considered main media files and will be renamed according to your naming scheme.\nInclude the dot (.) prefix for each extension.\nCommon video formats: .mkv, .mp4, .avi, .m4v, .wmv, .mov\nExample: ['.mkv', '.mp4', '.avi', '.m4v']" multiline:"true" toml:"allowed_video_extensions"`
	// AllowedVideoExtensionsLen is the number of allowed video extensions
	AllowedVideoExtensionsLen int `toml:"-"`
	// AllowedOtherExtensions lists other allowed file extensions
	AllowedOtherExtensions []string `comment:"List of non-video file extensions that will be copied alongside media files.\nThese are supplementary files" displayname:"Other File Extensions" longcomment:"List of non-video file extensions that will be copied alongside media files.\nThese are supplementary files like subtitles, NFOs, artwork, etc.\nThey will be renamed to match the main media file.\nInclude the dot (.) prefix for each extension.\nCommon formats: .srt, .nfo, .jpg, .png, .txt, .xml\nExample: ['.srt', '.nfo', '.jpg', '.png']" multiline:"true" toml:"allowed_other_extensions"`
	// AllowedOtherExtensionsLen is the number of other allowed extensions
	AllowedOtherExtensionsLen int `toml:"-"`
	// AllowedVideoExtensionsNoRename lists video extensions that should not be renamed
	AllowedVideoExtensionsNoRename []string `comment:"List of video file extensions that will be copied but NOT renamed.\nThese files are preserved" displayname:"Video Extensions No Rename" longcomment:"List of video file extensions that will be copied but NOT renamed.\nThese files are preserved with their original names.\nUseful for samples, trailers, or files you want to keep as-is.\nInclude the dot (.) prefix for each extension.\nExample: ['.sample.mkv', '.trailer.mp4'] for samples and trailers" multiline:"true" toml:"allowed_video_extensions_no_rename"`
	// AllowedVideoExtensionsNoRenameLen is the number of video extensions not to rename
	AllowedVideoExtensionsNoRenameLen int `toml:"-"`
	// AllowedOtherExtensionsNoRename lists other extensions not to rename
	AllowedOtherExtensionsNoRename []string `comment:"List of non-video file extensions that will be copied but NOT renamed.\nThese files preserve their" displayname:"Other Extensions No Rename" longcomment:"List of non-video file extensions that will be copied but NOT renamed.\nThese files preserve their original names and are not matched to media.\nUseful for readme files, original NFOs, or reference materials.\nInclude the dot (.) prefix for each extension.\nExample: ['.txt', '.readme', '.original.nfo']" multiline:"true" toml:"allowed_other_extensions_no_rename"`
	// AllowedOtherExtensionsNoRenameLen is the number of other extensions not to rename
	AllowedOtherExtensionsNoRenameLen int `toml:"-"`
	// AllowedAudioExtensions lists the allowed audio file extensions for music/audiobooks
	AllowedAudioExtensions []string `comment:"List of audio file extensions for music and audiobooks.\nThese files are considered main media files" displayname:"Audio File Extensions" longcomment:"List of audio file extensions for music and audiobooks.\nThese files are considered main media files.\nInclude the dot (.) prefix for each extension.\nCommon audio formats: .mp3, .flac, .m4a, .m4b, .ogg, .opus, .wav, .aac\nExample: ['.mp3', '.flac', '.m4a', '.m4b']" multiline:"true" toml:"allowed_audio_extensions"`
	// AllowedAudioExtensionsLen is the number of allowed audio extensions
	AllowedAudioExtensionsLen int `toml:"-"`
	// AllowedAudioExtensionsNoRename lists audio extensions that should not be renamed
	AllowedAudioExtensionsNoRename []string `comment:"List of audio file extensions that will be copied but NOT renamed.\nThese files are preserved" displayname:"Audio Extensions No Rename" longcomment:"List of audio file extensions that will be copied but NOT renamed.\nThese files are preserved with their original names.\nUseful for samples or files you want to keep as-is.\nInclude the dot (.) prefix for each extension.\nExample: ['.sample.mp3']" multiline:"true" toml:"allowed_audio_extensions_no_rename"`
	// AllowedAudioExtensionsNoRenameLen is the number of audio extensions not to rename
	AllowedAudioExtensionsNoRenameLen int `toml:"-"`
	// AllowedBookExtensions lists the allowed ebook file extensions
	AllowedBookExtensions []string `comment:"List of ebook file extensions.\nThese files are considered main media files for books" displayname:"Book File Extensions" longcomment:"List of ebook file extensions.\nThese files are considered main media files for books.\nInclude the dot (.) prefix for each extension.\nCommon ebook formats: .epub, .pdf, .mobi, .azw, .azw3, .fb2, .djvu\nExample: ['.epub', '.pdf', '.mobi', '.azw3']" multiline:"true" toml:"allowed_book_extensions"`
	// AllowedBookExtensionsLen is the number of allowed book extensions
	AllowedBookExtensionsLen int `toml:"-"`
	// AllowedBookExtensionsNoRename lists book extensions that should not be renamed
	AllowedBookExtensionsNoRename []string `comment:"List of ebook file extensions that will be copied but NOT renamed.\nThese files are preserved" displayname:"Book Extensions No Rename" longcomment:"List of ebook file extensions that will be copied but NOT renamed.\nThese files are preserved with their original names.\nInclude the dot (.) prefix for each extension.\nExample: ['.txt', '.original.pdf']" multiline:"true" toml:"allowed_book_extensions_no_rename"`
	// AllowedBookExtensionsNoRenameLen is the number of book extensions not to rename
	AllowedBookExtensionsNoRenameLen int `toml:"-"`
	// AllowedComicExtensions lists the allowed comic file extensions
	AllowedComicExtensions []string `comment:"List of comic file extensions.\nThese files are considered main media files for comics. Empty: .cbz, .cbr, .cb7, .pdf, .epub" displayname:"Allowed Comic Extensions" toml:"allowed_comic_extensions"`
	// AllowedComicExtensionsLen is the number of allowed comic extensions
	AllowedComicExtensionsLen int `toml:"-"`
	// AllowedComicExtensionsNoRename lists comic extensions that should not be renamed
	AllowedComicExtensionsNoRename []string `comment:"List of comic file extensions that will be copied but NOT renamed." displayname:"Comic Extensions (No Rename)" toml:"allowed_comic_extensions_no_rename"`
	// AllowedComicExtensionsNoRenameLen is the number of comic extensions not to rename
	AllowedComicExtensionsNoRenameLen int `toml:"-"`
	// Blocked lists strings that will block processing of files
	Blocked []string `comment:"List of strings that prevent file processing when found in filenames or paths.\nFiles containing any" displayname:"Blocked File Patterns" longcomment:"List of strings that prevent file processing when found in filenames or paths.\nFiles containing any of these strings will be completely ignored.\nUse for blocking unwanted content, file types, or release groups.\nStrings are case-insensitive and can be partial matches.\nExample: ['sample', 'trailer', 'RARBG', 'password']" multiline:"true" toml:"blocked"`
	// BlockedLen is the number of blocked strings
	BlockedLen int `toml:"-"`
	// Upgrade indicates if media should be upgraded
	Upgrade bool `comment:"Enable automatic quality upgrades for media in this path.\nWhen true, the system will search for better quality versions of existing files" displayname:"Enable Quality Upgrades" longcomment:"Enable automatic quality upgrades for media in this path.\nWhen true, the system will search for better quality versions of existing files.\nUpgrades happen based on quality profiles (resolution, codec, etc.).\nWhen false, no upgrade searches are performed for this path.\nIt counts on a media group's first data path (its library), like upgrade_scan_interval.\nDefault: false; new paths get true" toml:"upgrade"`
	// MinSize is the minimum media size in MB for searches
	MinSize int `comment:"Minimum file size in megabytes for search filtering.\nReleases smaller than this size will be rejected" displayname:"Minimum File Size MB" longcomment:"Minimum file size in megabytes for search filtering.\nReleases smaller than this size will be rejected during searches.\nHelps filter out low-quality releases, samples, and fake files.\nSet to 0 to disable minimum size filtering.\nTypical values: 100MB for TV episodes, 1000MB for movies\nExample: 500 for 500MB minimum" toml:"min_size"`
	// MaxSize is the maximum media size in MB for searches
	MaxSize int `comment:"Maximum file size in megabytes for search filtering.\nReleases larger than this size will be rejected" displayname:"Maximum File Size MB" longcomment:"Maximum file size in megabytes for search filtering.\nReleases larger than this size will be rejected during searches.\nHelps avoid extremely large files that may be unwanted or problematic.\nSet to 0 to disable maximum size filtering.\nTypical values: 2000MB for TV episodes, 50000MB for 4K movies\nExample: 10000 for 10GB maximum" toml:"max_size"`
	// MinSizeByte is the minimum size in bytes
	MinSizeByte int64 `toml:"-"`
	// MaxSizeByte is the maximum size in bytes
	MaxSizeByte int64 `toml:"-"`
	// MinVideoSize is the minimum video size in MB for structure
	MinVideoSize int `comment:"Minimum video file size in megabytes for file organization.\nVideo files smaller than this size will" displayname:"Minimum Video Size MB" longcomment:"Minimum video file size in megabytes for file organization.\nVideo files smaller than this size will not be organized/renamed.\nHelps exclude samples, trailers, and low-quality files from organization.\nSet to 0 to organize all video files regardless of size.\nTypical values: 50MB for TV episodes, 200MB for movies\nExample: 100 for 100MB minimum for organization" toml:"min_video_size"`
	// MinVideoSizeByte is the minimum video size in bytes
	MinVideoSizeByte int64 `toml:"-"`
	// CleanupsizeMB is the minimum size in MB to keep a folder, 0 removes all
	CleanupsizeMB int `comment:"Minimum total size in megabytes to keep a folder during cleanup.\nFolders with total content smaller" displayname:"Folder Cleanup Size MB" longcomment:"Minimum total size in megabytes to keep a folder during cleanup.\nFolders with total content smaller than this size will be deleted.\nHelps remove leftover folders with only samples, subtitles, or small files.\nSet to 0 to remove all folders regardless of size (aggressive cleanup).\nTypical values: 50-200MB depending on your minimum file requirements\nExample: 100 to keep folders with at least 100MB of content" toml:"cleanup_size_mb"`
	// AllowedLanguages lists allowed languages for audio streams in videos
	AllowedLanguages []string `comment:"List of allowed audio languages for video files.\nFiles without audio tracks in these languages may" displayname:"Allowed Audio Languages" longcomment:"Set it on the library folder (data) the file goes to or on the import folder (data_import): the library folder's value counts where both have one.\nList of allowed audio languages for video files.\nFiles without audio tracks in these languages may be rejected or flagged.\nUse ISO 639-1 two-letter language codes (en, de, fr, es, etc.).\nSometimes the audio streams can also have 3 char names or full names - so enter all possibilities.\nLeave empty to allow all languages without filtering.\nExample: ['en', 'de'] for English and German audio only.\nAudiobooks (on the audiobook library path): checked with delete_wrong_language, or with move_unprocessed on the import; a book whose language cannot be determined (no tag, no confident detection) is not rejected" multiline:"true" toml:"allowed_languages"`
	// AllowedLanguagesLen is the number of allowed languages
	AllowedLanguagesLen int `toml:"-"`
	// Replacelower indicates if lower quality video files should be replaced, default false
	Replacelower bool `comment:"Automatically replace existing files with higher quality versions.\nWhen true, better quality releases will replace lower" displayname:"Replace Lower Quality" longcomment:"Automatically replace existing files with higher quality versions.\nWhen true, better quality releases will replace lower quality existing files.\nReplacement is based on quality profiles (resolution, codec, bitrate, etc.).\nWhen false, duplicate files are kept or rejected based on other settings.\nDefault: false" toml:"replace_lower"`
	// Usepresort indicates if a presort folder should be used before media is moved, default false
	Usepresort bool `comment:"Use a temporary presort directory before final organization.\nWhen true, files are placed in presort_folder_path for manual review" displayname:"Enable Presort Directory" longcomment:"Use a temporary presort directory before final organization.\nWhen true, files are placed in presort_folder_path for manual review.\nAllows manual verification before files are moved to final locations.\nWhen false, files are moved directly to their final organized locations.\nUseful for quality control or manual intervention workflows.\nDefault: false" toml:"use_presort"`
	// PresortFolderPath is the path to the presort folder
	PresortFolderPath string `comment:"Absolute path to the presort directory (when use_presort is enabled).\nFiles are temporarily placed here before" displayname:"Presort Directory Path" longcomment:"Absolute path to the presort directory (when use_presort is enabled).\nFiles are temporarily placed here before manual organization.\nMust be an absolute path accessible to the application.\nShould be on the same filesystem as final media path for efficient moves.\nRequired when use_presort is true, ignored otherwise.\nExample: '/tmp/presort', '/downloads/presort'" toml:"presort_folder_path"`
	// UpgradeScanInterval is the number of days to wait after last search before looking for upgrades, 0 means don't wait
	UpgradeScanInterval int `comment:"Minimum days to wait between upgrade searches for the same media.\nPrevents excessive searching by spacing" displayname:"Upgrade Search Wait Days" longcomment:"Minimum days to wait between upgrade searches for the same media.\nPrevents excessive searching by spacing out upgrade attempts.\nSet to 0 to disable waiting (search for upgrades every scan cycle).\nHigher values reduce indexer load but may delay finding upgrades.\nTypical values: 7-30 days depending on how frequently you want upgrades.\nExample: 14 for bi-weekly upgrade searches" toml:"upgrade_scan_interval"`
	// MissingScanInterval is the number of days to wait after last search before looking for missing media, 0 means don't wait
	MissingScanInterval int `comment:"Minimum days to wait between missing media searches for the same item.\nPrevents excessive searching by" displayname:"Missing Search Wait Days" longcomment:"Minimum days to wait between missing media searches for the same item.\nPrevents excessive searching by spacing out search attempts.\nSet to 0 to disable waiting (search for missing media every scan cycle).\nGames: the wait between searches of a wanted game (0: 12 hours).\nHigher values reduce indexer load but may delay finding new releases.\nTypical values: 1-7 days depending on how actively you want to search.\nExample: 3 for searches every 3 days" toml:"missing_scan_interval"`
	// MissingScanReleaseDatePre starts the missing search this many days before the release (air) date; negative waits after it, 0 doesn't check the date
	MissingScanReleaseDatePre int `comment:"Start searching for missing media this many days before its release date.\nNegative values wait that many days after release" displayname:"Pre Release Search Days" longcomment:"Start searching for missing media this many days before its release date\n(the air date of an episode, the release date of a movie, album or book).\nPositive values start X days before release (catches early releases), negative values wait X days after.\nItems without a known release date are always searched.\nAlso applies to the RSS season search of series.\nSet to 0 to disable release date checking (search immediately when added).\nExample: 3 to start 3 days before release, -7 to wait until 7 days after release" toml:"missing_scan_release_date_pre"`
	// Disallowed lists strings that will block processing if found
	Disallowed []string `comment:"List of strings that prevent file organization when found in release names.\nFiles are downloaded but not organized if they contain these strings" displayname:"Disallowed File Patterns" longcomment:"List of strings that prevent file organization when found in release names.\nFiles are downloaded but not organized/renamed if they contain these strings.\nUseful for blocking specific release groups, qualities, or naming patterns.\nStrings are case-insensitive and can be partial matches.\nExample: ['CAM', 'TS', 'HDCAM', 'BadGroup'] to block low-quality releases" multiline:"true" toml:"disallowed"`
	// DisallowedLen is the number of disallowed strings
	DisallowedLen int `toml:"-"`
	// DeleteWrongLanguage indicates if media with wrong language should be deleted, default false
	DeleteWrongLanguage bool `comment:"Automatically delete files with audio languages not in allowed_languages.\nWhen true, files without allowed audio languages" displayname:"Delete Wrong Language Files" longcomment:"Set it on the import folder (data_import) or the library folder (data) the file goes to: either turns it on.\nAutomatically delete files with audio languages not in allowed_languages.\nWhen true, files without allowed audio languages are deleted after download.\nWhen false, files are kept but may not be organized properly.\nOnly works when allowed_languages is configured.\nCaution: This permanently deletes files - use with care.\nAudiobooks: the audio files of a matched book in a wrong language are deleted, the rest of its folder goes to move_unprocessed as wrong_language. When false but move_unprocessed is set, the language is still checked and the whole book is moved to move_unprocessed/wrong_language instead.\nDefault: false" toml:"delete_wrong_language"`

	// DetectAudioLanguage lets untagged audio tracks be identified by listening
	DetectAudioLanguage bool `comment:"Detect the spoken language of audio tracks without a language tag (or tagged und).\nNeeds whisper_url" displayname:"Detect Audio Language" longcomment:"Set it on the import folder (data_import) or the library folder (data) the file goes to: either turns it on.\nDetect the spoken language of audio tracks without a language tag (or tagged und).\nThree short clips per untagged track are sent to the Whisper service from whisper_url in [general];\nthe detected language then replaces the missing tag for the allowed_languages check.\nTracks whose language cannot be determined keep counting as untagged.\nAudiobooks: a single file gets three clips over its runtime, several files one clip each from three files spread over the book.\nNeeds whisper_url and ffmpeg.\nDefault: false" toml:"detect_audio_language"`
	// AudioLanguageSource is what decides a track's language with detect_audio_language: tags or whisper
	AudioLanguageSource string `comment:"What decides the audio language with detect_audio_language: tags (the track's language tag, Whisper only without one) or whisper (Whisper listens to every track, the tag only when it isn't sure).\nDefault: tags" displayname:"Audio Language Source" longcomment:"Set it on the library folder (data) the file goes to or on the import folder (data_import): the library folder's value counts where both have one.\nHow detect_audio_language finds the language of an audio track:\ntags: the track's language tag counts; Whisper only listens to tracks without one (or tagged und). Fast, but a wrongly tagged track (German tagged, English spoken) passes.\nwhisper: Whisper listens to every track and its result counts; the tag is only used when Whisper isn't sure or whisper_url can't be reached. Catches wrong tags, but sends three clips per track to Whisper.\nAudiobooks the same: the files' tags, or the book listened to first.\nNeeds detect_audio_language and whisper_url.\nDefault: tags" toml:"audio_language_source"`
	// DeleteDisallowed indicates if media with disallowed strings should be deleted, default false
	DeleteDisallowed bool `comment:"Automatically delete files containing disallowed strings.\nWhen true, files matching disallowed patterns are deleted after download.\nWhen" displayname:"Delete Disallowed Files" longcomment:"Automatically delete files containing disallowed strings.\nWhen true, files matching disallowed patterns are deleted after download.\nMusic and audiobooks: the album folder is deleted when it or a file in it matches.\nWhen false, files are kept but not organized (safer option).\nOnly affects files matching strings in the disallowed list.\nCaution: This permanently deletes files - use with care.\nDefault: false" toml:"delete_disallowed"`
	// CheckRuntime indicates if runtime should be checked before import, default false
	CheckRuntime bool `comment:"Verify video runtime against expected duration before organization.\nWhen true, video files are checked against database" displayname:"Enable Runtime Verification" longcomment:"Set it on the import folder (data_import) or the library folder (data) the file goes to: either turns it on.\nVerify video runtime against expected duration before organization.\nWhen true, video files are checked against database runtime information.\nHelps detect incomplete, fake, or incorrectly matched files.\nWhen false, runtime verification is skipped (faster processing).\nRequires metadata sources with runtime information to be effective.\nDefault: false" toml:"check_runtime"`
	// MaxRuntimeDifference is the max minutes of difference allowed in runtime checks, 0 means no check
	MaxRuntimeDifference int `comment:"Maximum allowed runtime difference in minutes for runtime verification.\nFiles with runtime differing more than this" displayname:"Max Runtime Difference Minutes" longcomment:"Set it on the library folder (data) the file goes to or on the import folder (data_import): the library folder's value counts where both have one.\nMaximum allowed runtime difference in minutes for runtime verification.\nFiles with runtime differing more than this amount are flagged or rejected.\nAccounts for encoding differences, credits, and metadata inaccuracies.\nSet to 0 to disable runtime checking entirely.\nTypical values: 5-15 minutes depending on content type and tolerance.\nExample: 10 to allow up to 10 minutes difference" toml:"max_runtime_difference"`
	// DeleteWrongRuntime indicates if media with wrong runtime should be deleted, default false
	DeleteWrongRuntime bool `comment:"Automatically delete files that fail runtime verification.\nWhen true, files with runtime outside max_runtime_difference are deleted.\nWhen" displayname:"Delete Wrong Runtime Files" longcomment:"Set it on the import folder (data_import) or the library folder (data) the file goes to: either turns it on.\nAutomatically delete files that fail runtime verification.\nWhen true, files with runtime outside max_runtime_difference are deleted.\nWhen false, files are kept but may not be organized (safer option).\nOnly works when check_runtime is enabled and max_runtime_difference is set.\nCaution: This permanently deletes files - use with care.\nDefault: false" toml:"delete_wrong_runtime"`
	// MoveReplaced indicates if replaced media should be moved to old folder, default false
	MoveReplaced bool `comment:"Move replaced files to a backup directory instead of deleting them.\nWhen true, old files are moved to move_replaced_target_path when upgraded" displayname:"Move Replaced Files" longcomment:"Move replaced files to a backup directory instead of deleting them.\nWhen true, old files are moved to move_replaced_target_path when upgraded.\nWhen false, old files are deleted during replacement (saves space).\nProvides a safety net for undoing upgrades if needed.\nRequires move_replaced_target_path to be configured.\nDefault: false" toml:"move_replaced"`
	// MoveReplacedTargetPath is the path to the folder for replaced media
	MoveReplacedTargetPath string `comment:"Absolute path where replaced/upgraded files are moved for backup.\nUsed when move_replaced is enabled to store" displayname:"Replaced Files Directory" longcomment:"Absolute path where replaced/upgraded files are moved for backup.\nUsed when move_replaced is enabled to store old versions of files.\nMust be an absolute path accessible to the application.\nConsider storage space as this will accumulate replaced files over time.\nRequired when move_replaced is true, ignored otherwise.\nExample: '/backup/replaced-media', '/storage/old-files'" toml:"move_replaced_target_path"`
	// SetChmod is the chmod for files in octal format, default 0777
	SetChmod       string `comment:"File permissions to set on organized media files (Unix/Linux only).\nUse octal format (3-4 digits) to"        displayname:"File Permissions Octal"   longcomment:"File permissions to set on organized media files (Unix/Linux only).\nUse octal format (3-4 digits) to specify read/write/execute permissions.\nApplied to all organized files of the library folder, imported games, and pictures uploaded to the folder (library or upload folder).\nIgnored on Windows systems - only affects Unix-like systems.\nCommon values: '0644' (rw-r--r--), '0664' (rw-rw-r--), '0777' (rwxrwxrwx)\nDefault: '0777'"                          toml:"set_chmod"`
	SetChmodFolder string `comment:"Directory permissions to set on organized media folders (Unix/Linux only).\nUse octal format (3-4 digits) to" displayname:"Folder Permissions Octal" longcomment:"Directory permissions to set on organized media folders (Unix/Linux only).\nUse octal format (3-4 digits) to specify read/write/execute permissions.\nApplied to all created directories (organized media, game imports, picture uploads).\nIgnored on Windows systems - only affects Unix-like systems.\nFolders typically need execute permission for access (x bit set).\nCommon values: '0755' (rwxr-xr-x), '0775' (rwxrwxr-x), '0777' (rwxrwxrwx)\nDefault: '0777'" toml:"set_chmod_folder"`
}

// NotificationConfig defines the configuration for notifications.
type NotificationConfig struct {
	// Name is the name of the notification template
	Name string `comment:"Unique name for this notification configuration.\nUsed to identify this notification method in media configurations.\nChoose a" displayname:"Notification Configuration Name" longcomment:"Unique name for this notification configuration.\nUsed to identify this notification method in media configurations.\nChoose a descriptive name that indicates the notification type and purpose.\nExample: 'pushover-main', 'csv-log', 'gotify-alerts', 'pushbullet-mobile'" toml:"name"`
	// NotificationType is the type of notification, one of providers.NotificationTypeNames
	NotificationType string `comment:"Type of notification service to use.\nAvailable options:\n- 'csv': Write notifications to a CSV file" displayname:"Notification Service Type" longcomment:"Type of notification service to use.\nAvailable options:\n- 'csv': Write notifications to a CSV file for logging/tracking\n- 'pushover': Pushover (apikey = API token, recipient = user/group key)\n- 'gotify': self-hosted Gotify (server_url, apikey = app token)\n- 'pushbullet': Pushbullet (apikey = access token)\n- 'apprise': Apprise API server (server_url, apprise_urls)\n- 'sendmail': email via SMTP (smtp_* fields)\n- 'discord': Discord webhook (server_url = webhook URL)\n- 'slack': Slack incoming webhook (server_url = webhook URL)\n- 'telegram': Telegram bot (apikey = bot token, recipient = chat ID)\n- 'ntfy': ntfy topic (recipient = topic, server_url = server, default https://ntfy.sh, apikey = optional access token or user:password)\n- 'webhook': JSON POST to any URL (server_url; user:pass@ in the URL for basic auth)\n- 'join': Join by joaoapps (apikey, recipient = device IDs, empty for all)\n- 'prowl': Prowl (apikey)\n- 'pushcut': Pushcut (apikey, recipient = notification name)\n- 'pushsafer': Pushsafer (apikey = private key, recipient = device or group ID, empty for all)\n- 'simplepush': Simplepush (apikey = key)\n- 'signal': signal-cli-rest-api (server_url, sender = registered number, recipient = number or group ID)\n- 'mailgun': Mailgun email (apikey, smtp_from_email, smtp_to_email; server_url = API base for the EU region)\n- 'sendgrid': SendGrid email (apikey, smtp_from_email, smtp_to_email)\n- 'exec': run a program (command; gets title and message as arguments and GMD_TITLE / GMD_MESSAGE)\nExample: 'pushover' for mobile notifications, 'ntfy' for self-hosted push, 'sendmail' for direct email" toml:"type"`
	// Apikey is the API key/token for the service
	Apikey string `comment:"API key or token for the notification service.\nRequired for pushover, pushbullet, and gotify.\nLeave empty for" displayname:"API Key/Token" longcomment:"API key or token for the notification service.\nRequired for pushover, pushbullet, and gotify. Leave empty for CSV and Apprise.\nPushover: Get from https://pushover.net/apps/build\nPushbullet: Get from https://www.pushbullet.com/#settings/account\nGotify: Application token from your Gotify server\nExample: 'azGDORePK8gMaC0QOYAMyEEuzJnyUi'" toml:"apikey"`
	// Recipient is the user key, chat, topic, device or notification the service sends to
	Recipient string `comment:"Who or what receives the notification; its meaning depends on the type.\nSee the type's description" displayname:"Recipient" longcomment:"Who or what receives the notification; its meaning depends on the type:\n- pushover: user key or group key\n- telegram: chat, group or channel ID\n- ntfy: topic\n- join: comma-separated device IDs (empty = all devices)\n- pushcut: name of the notification defined in the Pushcut app\n- pushsafer: device or group ID (empty = all devices)\n- signal: phone number or group ID\nIgnored for other notification types.\nExample: 'uQiRzpo4DXghDmr9QzzfQu27cmVRsG'" toml:"recipient"`
	// Sender is the sending account for services that need one (Signal)
	Sender string `comment:"Sender of the notification.\nOnly used when type is 'signal'" displayname:"Sender" longcomment:"Sender of the notification.\nOnly used when type is 'signal': the phone number registered on the signal-cli-rest-api server, with country code.\nIgnored for other notification types.\nExample: '+4915112345678'" toml:"sender"`
	// Command is the program the exec notification runs
	Command string `comment:"Program the exec notification runs (a path, not a shell command).\nOnly used when type is 'exec'" displayname:"Command" longcomment:"Program the exec notification runs, as a path to an executable file.\nIt is started directly, not through a shell: the notification title and message\nare its two arguments and are also set as GMD_TITLE and GMD_MESSAGE in its environment.\nA non-zero exit or a run longer than 60 seconds counts as a failed notification.\nAnyone who can edit this config can run programs on the server with it.\nOnly used when type is 'exec'.\nExample: '/config/scripts/notify.sh'" toml:"command"`
	// Outputto is the path to output csv notifications
	Outputto string `comment:"File path for CSV notification output (required when type is 'csv').\nIgnored for other notification types" displayname:"CSV Output File Path" longcomment:"File path for CSV notification output (required when type is 'csv').\nNotifications will be appended to this CSV file with timestamps.\nPath can be absolute or relative to the application directory.\nFile will be created if it doesn't exist, appended to if it does.\nIgnored for push notification services.\nExample: './logs/notifications.csv' or '/var/log/media-notifications.csv'" toml:"output_to"`
	// ServerURL is the server URL for self-hosted services
	ServerURL string `comment:"Server URL for self-hosted notification services.\nRequired for gotify and apprise.\nLeave empty for" displayname:"Server URL" longcomment:"Server URL for self-hosted notification services.\nRequired for gotify and apprise. Leave empty for pushover, pushbullet, and CSV.\nGotify: URL to your Gotify server (e.g., 'https://gotify.example.com')\nApprise: URL to your Apprise API server (e.g., 'http://localhost:8000')\nExample: 'https://gotify.mydomain.com'" toml:"server_url"`
	// AppriseURLs contains the notification service URLs for Apprise
	AppriseURLs string `comment:"Comma-separated list of notification service URLs for Apprise.\nOnly used when type is 'apprise'" displayname:"Apprise Service URLs" longcomment:"Comma-separated list of notification service URLs for Apprise.\nOnly used when type is 'apprise'. Each URL represents a different notification service.\nApprise supports 80+ notification services including Discord, Slack, Telegram, etc.\nSee Apprise documentation for URL format for each service.\nExample: 'discord://webhook_id/webhook_token,slack://TokenA/TokenB/TokenC/Channel'" toml:"apprise_urls"`
	// SMTPServer is the SMTP server hostname for sendmail
	SMTPServer string `comment:"SMTP server hostname.\nOnly used when type is 'sendmail'" displayname:"SMTP Server" longcomment:"SMTP server hostname for sending email directly.\nOnly used when type is 'sendmail'.\nExample: 'smtp.gmail.com' or 'mail.example.com'" toml:"smtp_server"`
	// SMTPPort is the SMTP server port for sendmail
	SMTPPort string `comment:"SMTP server port.\nOnly used when type is 'sendmail'" displayname:"SMTP Port" longcomment:"SMTP server port for sending email directly.\nOnly used when type is 'sendmail'.\nLeave empty to use the default (587, STARTTLS submission).\nExample: '587', '465', or '25'" toml:"smtp_port"`
	// SMTPFromEmail is the sender address for sendmail
	SMTPFromEmail string `comment:"Sender email address.\nOnly used when type is 'sendmail'" displayname:"SMTP From Address" longcomment:"Sender email address for outgoing notifications.\nOnly used when type is 'sendmail'.\nExample: 'downloader@example.com'" toml:"smtp_from_email"`
	// SMTPToEmail is the recipient address for sendmail
	SMTPToEmail string `comment:"Recipient email address.\nOnly used when type is 'sendmail'" displayname:"SMTP To Address" longcomment:"Recipient email address for outgoing notifications.\nOnly used when type is 'sendmail'.\nExample: 'you@example.com'" toml:"smtp_to_email"`
	// SMTPUsername is the SMTP auth username for sendmail
	SMTPUsername string `comment:"SMTP authentication username.\nOnly used when type is 'sendmail'" displayname:"SMTP Username" longcomment:"SMTP authentication username.\nOnly used when type is 'sendmail'. Leave empty for an SMTP server that doesn't require authentication.\nExample: 'downloader@example.com'" toml:"smtp_username"`
	// SMTPPassword is the SMTP auth password for sendmail
	SMTPPassword string `comment:"SMTP authentication password.\nOnly used when type is 'sendmail'" displayname:"SMTP Password" longcomment:"SMTP authentication password.\nOnly used when type is 'sendmail'. Leave empty for an SMTP server that doesn't require authentication.\nKeep this value secret and secure." toml:"smtp_password"`
}

// RegexConfig is a struct that defines a regex template
// It contains fields for the template name, required regexes,
// rejected regexes, and lengths of the regex slices.
type RegexConfig struct {
	// Name is the name of the regex template
	Name string `comment:"Unique name for this regex filter configuration.\nUsed to identify this regex set in quality profiles" displayname:"Regex Filter Name" longcomment:"Unique name for this regex filter configuration.\nUsed to identify this regex set in quality profiles and logs.\nChoose a descriptive name that indicates the filtering purpose.\nExample: 'no-cams', 'preferred-groups', 'block-samples'" toml:"name"`
	// Required is a slice of regex strings that are required (one must match)
	Required []string `comment:"List of regular expressions where at least ONE must match for acceptance.\nReleases must match at" displayname:"Required Pattern Matches" longcomment:"List of regular expressions where at least ONE must match for acceptance.\nReleases must match at least one of these patterns to be considered.\nUse standard regex syntax - patterns are case-insensitive by default.\nUseful for requiring specific release groups, qualities, or naming patterns.\nLeave empty to disable required pattern filtering.\nExample: ['SPARKS', 'FGT', 'DIMENSION'] to require specific groups" multiline:"true" toml:"required"`
	// Rejected is a slice of regex strings that cause rejection if matched
	Rejected []string `comment:"List of regular expressions that cause immediate rejection if ANY match.\nReleases matching any of these" displayname:"Rejected Pattern Matches" longcomment:"List of regular expressions that cause immediate rejection if ANY match.\nReleases matching any of these patterns will be rejected/blocked.\nUse standard regex syntax - patterns are case-insensitive by default.\nUseful for blocking unwanted release groups, qualities, or content types.\nProcessed after required patterns - rejection overrides acceptance.\nExample: ['CAM', 'TS', 'HDCAM', '.*YIFY.*'] to block low-quality releases" multiline:"true" toml:"rejected"`
	// RequiredLen is the length of the Required slice
	RequiredLen int `toml:"-"`
	// RejectedLen is the length of the Rejected slice
	RejectedLen int `toml:"-"`
}

type QualityConfig struct {
	// Name is the name of the template
	Name string `comment:"Unique name for this quality profile configuration.\nUsed to identify this quality profile in media configurations.\nChoose" displayname:"Quality Profile Name" longcomment:"Unique name for this quality profile configuration.\nUsed to identify this quality profile in media configurations.\nChoose a descriptive name that indicates the quality standards.\nExample: 'uhd-4k', 'hd-1080p', 'standard-720p', 'anime-preferred'" toml:"name"`
	// WantedResolution is resolutions which are wanted - others are skipped - empty = allow all
	WantedResolution []string `comment:"List of acceptable video resolutions for this quality profile.\nReleases not matching these resolutions will be" displayname:"Accepted Video Resolutions" longcomment:"List of acceptable video resolutions for this quality profile.\nReleases not matching these resolutions will be rejected.\nLeave empty to accept all resolutions without filtering.\nCommon values: '2160p', '1080p', '720p', '576p', '480p'\nExample: ['2160p', '1080p'] for UHD and Full HD only" multiline:"true" toml:"wanted_resolution"`
	// WantedQuality is qualities which are wanted - others are skipped - empty = allow all
	WantedQuality []string `comment:"List of acceptable video quality levels for this profile.\nReleases not matching these quality standards will" displayname:"Accepted Source Quality Types" longcomment:"List of acceptable video quality levels for this profile.\nReleases not matching these quality standards will be rejected.\nLeave empty to accept all quality levels without filtering.\nCommon values: 'BluRay', 'WEB-DL', 'WEBRip', 'HDTV', 'DVD'\nExample: ['BluRay', 'WEB-DL'] for highest quality sources only" multiline:"true" toml:"wanted_quality"`
	// WantedAudio is audio codecs which are wanted - others are skipped - empty = allow all
	WantedAudio []string `comment:"List of acceptable audio codecs and formats for this profile.\nReleases not matching these audio specifications" displayname:"Accepted Audio Codecs" longcomment:"List of acceptable audio codecs and formats for this profile.\nReleases not matching these audio specifications will be rejected.\nLeave empty to accept all audio formats without filtering.\nCommon values: 'DTS', 'AC3', 'AAC', 'FLAC', 'TrueHD', 'Atmos'\nExample: ['DTS', 'TrueHD', 'Atmos'] for high-quality audio only" multiline:"true" toml:"wanted_audio"`
	// WantedCodec is video codecs which are wanted - others are skipped - empty = allow all
	WantedCodec []string `comment:"List of acceptable video codecs for this profile.\nReleases not matching these video encoding standards will" displayname:"Accepted Video Codecs" longcomment:"List of acceptable video codecs for this profile.\nReleases not matching these video encoding standards will be rejected.\nLeave empty to accept all video codecs without filtering.\nCommon values: 'x264', 'x265', 'H.264', 'H.265', 'HEVC', 'AV1'\nExample: ['x265', 'HEVC'] for modern efficient encoding only" multiline:"true" toml:"wanted_codec"`
	// WantedSystem are the game systems wanted games may be added for - empty = all
	WantedSystem []string `comment:"Game systems wanted games may be added for (snes, gba, psx, dos, windows, ...).\nEmpty: all systems; only used by [[media.games]] groups" displayname:"Accepted Game Systems" longcomment:"Game systems that wanted games may be added for on the Games page, for the [[media.games]] groups using this quality profile. The Add game dialog offers only these systems, and wanted games of other systems are not searched.\nUse the system ids of the ROM folders: nes, snes, n64, gb, gbc, gba, nds, psx, segaMD, segaMS, segaGG, segaCD, sega32x, segaSaturn, atari2600, lynx, pce, arcade, dos, windows, ...\nEmpty: all systems.\nExample: ['snes', 'gba', 'psx', 'dos']" toml:"wanted_system"`
	// WantedResolutionLen is the length of the WantedResolution slice
	WantedResolutionLen int `toml:"-"`
	// WantedQualityLen is the length of the WantedQuality slice
	WantedQualityLen int `toml:"-"`
	// WantedAudioLen is the length of the WantedAudio slice
	WantedAudioLen int `toml:"-"`
	// WantedCodecLen is the length of the WantedCodec slice
	WantedCodecLen int `toml:"-"`
	// CutoffResolution is after which resolution should we stop searching for upgrades
	CutoffResolution string `comment:"Resolution at which upgrade searches stop (satisfaction point).\nOnce media reaches this resolution, no further upgrades" displayname:"Upgrade Stop Resolution" longcomment:"Resolution at which upgrade searches stop (satisfaction point).\nOnce media reaches this resolution, no further upgrades are sought.\nMust be one of the resolutions listed in wanted_resolution.\nSet to the highest quality you want to prevent excessive upgrading.\nExample: '2160p' to stop upgrading once 4K is achieved" toml:"cutoff_resolution"`
	// CutoffQuality is after which quality should we stop searching for upgrades
	CutoffQuality string `comment:"Quality level at which upgrade searches stop (satisfaction point).\nOnce media reaches this quality, no further" displayname:"Upgrade Stop Quality" longcomment:"Quality level at which upgrade searches stop (satisfaction point).\nOnce media reaches this quality, no further upgrades are sought.\nMust be one of the qualities listed in wanted_quality.\nSet to the highest quality you want to prevent excessive upgrading.\nExample: 'BluRay' to stop upgrading once Blu-ray quality is achieved" toml:"cutoff_quality"`
	// CutoffPriority is the priority cutoff
	CutoffPriority int `toml:"-"`

	// SearchForTitleIfEmpty is a bool indicating if we should do a title search if the id search didn't return an accepted release
	// - backup_search_for_title needs to be true? - default: false
	SearchForTitleIfEmpty bool `comment:"Enable title-based searching when ID-based search yields no results.\nWhen true, if IMDB/TVDB ID searches fail," displayname:"Fallback Title Search" longcomment:"Enable title-based searching when ID-based search yields no results.\nWhen true, if IMDB/TVDB ID searches fail, fallback to title searches.\nRequires backup_search_for_title to be enabled to function.\nUseful when indexers have limited ID coverage but good title matching.\nAlso decides about indexers that can't search by ID at all (their caps list no imdbid/tvdbid, e.g. Jackett): with it their titles are searched, without it (and without search_for_alternate_title_if_empty) they are skipped.\nIncreases search coverage but may reduce accuracy.\nDefault: false" toml:"search_for_title_if_empty"`

	// BackupSearchForTitle is a bool indicating if we want to search for titles and not only id's - default: false
	BackupSearchForTitle bool `comment:"Enable title-based searches as a backup to ID-based searches.\nWhen true, searches can use media titles" displayname:"Enable Title Search Backup" longcomment:"Enable title-based searches as a backup to ID-based searches.\nWhen true, searches can use media titles when ID searches are insufficient.\nProvides broader search coverage when indexers lack proper ID tagging.\nRequired for search_for_title_if_empty functionality.\nMusic, audiobooks, books and comics are searched by title only: without it their searches send no title query (only alternate titles).\nMay increase false positives due to title ambiguity.\nDefault: false" toml:"backup_search_for_title"`

	// SearchForAlternateTitleIfEmpty is a bool indicating if we should do a alternate title search if the id search didn't return an accepted release
	// - backup_search_for_alternate_title needs to be true? - default: false
	SearchForAlternateTitleIfEmpty bool `comment:"Enable alternate title searching when ID-based search yields no results.\nWhen true, if IMDB/TVDB ID searches" displayname:"Fallback Alternate Title Search" longcomment:"Enable alternate title searching when ID-based search yields no results.\nWhen true, if IMDB/TVDB ID searches fail, search using alternate/foreign titles.\nRequires backup_search_for_alternate_title to be enabled to function.\nUseful for finding releases with regional or translated titles.\nFurther increases search coverage but may reduce accuracy.\nDefault: false" toml:"search_for_alternate_title_if_empty"`

	// BackupSearchForAlternateTitle is a bool indicating if we want to search for alternate titles and not only id's - default: false
	BackupSearchForAlternateTitle bool `comment:"Enable alternate title searches as a backup to ID-based searches.\nWhen true, searches can use foreign" displayname:"Enable Alternate Title Backup" longcomment:"Enable alternate title searches as a backup to ID-based searches.\nWhen true, searches can use foreign language titles and aliases.\nHelps find releases using regional names, translations, or alternate titles.\nRequired for search_for_alternate_title_if_empty functionality.\nIncreases search coverage but may have accuracy trade-offs.\nDefault: false" toml:"backup_search_for_alternate_title"`

	// ExcludeYearFromTitleSearch is a bool indicating if the year should not be included in the title search? - default: false
	ExcludeYearFromTitleSearch bool `comment:"Exclude release year from title-based searches.\nWhen true, searches use only the title without the year.\nUseful" displayname:"Exclude Year From Title Search" longcomment:"Exclude release year from title-based searches.\nMovies: title searches send 'Title Year' unless this is on; then only the title (other media types never add a year).\nUseful when indexers have inconsistent or missing year information.\nMay increase matches but also increases chance of wrong matches.\nOnly affects title searches, not ID-based searches.\nDefault: false" toml:"exclude_year_from_title_search"`

	// CheckUntilFirstFound is a bool indicating if we should stop searching if we found a release? - default: false
	CheckUntilFirstFound bool `comment:"Stop searching across indexers after finding the first acceptable release.\nWhen true, search stops at first" displayname:"Stop At First Match" longcomment:"Stop searching across indexers after finding the first acceptable release.\nWhen true, search stops at first match that passes quality filters.\nWhen false, all indexers are searched to find the best available release.\nEnabling speeds up searches but may miss better quality releases.\nDisabling finds best quality but increases search time and API usage.\nDefault: false" toml:"check_until_first_found"`

	// CheckTitle is a bool indicating if the title of the release should be checked? - default: false
	CheckTitle bool `comment:"Verify that release titles match the expected media title.\nWhen true, release titles are compared against" displayname:"Verify Release Title" longcomment:"Verify that release titles match the expected media title.\nWhen true, release titles are compared against media titles for accuracy.\nHelps prevent downloading incorrectly named or mismatched releases.\nWhen false, title verification is skipped (faster but less accurate).\nRecommended for reducing false positives and wrong downloads.\nDefault: false" toml:"check_title"`

	// CheckTitleOnIDSearch is a bool indicating if the title of the release should be checked during an id based search? - default: false
	CheckTitleOnIDSearch bool `comment:"Verify release titles even when searching by IMDB/TVDB ID.\nWhen true, both ID and title must" displayname:"Verify Title On ID Search" longcomment:"Verify release titles even when searching by IMDB/TVDB ID.\nWhen true, both ID and title must match for acceptance.\nWhen false, ID matching alone is sufficient (faster).\nUseful when indexers have unreliable ID tagging.\nProvides extra verification at the cost of some performance.\nDefault: false" toml:"check_title_on_id_search"`

	// CheckYear is a bool indicating if the year of the release should be checked? - default: false
	CheckYear bool `comment:"Verify that release years match the expected media release year.\nWhen true, release years must exactly" displayname:"Verify Release Year" longcomment:"Verify that release years match the expected media release year.\nWhen true, release years must exactly match the media's release year.\nHelps prevent downloading releases from wrong years (remakes, etc.).\nWhen false, year verification is skipped.\nUseful for ensuring correct version matching.\nDefault: false" toml:"check_year"`

	// CheckYear1 is a bool indicating if the year of the release should be checked and is +-1 year allowed? - default: false
	CheckYear1 bool `comment:"Verify release years with ±1 year tolerance from expected year.\nWhen true, releases within 1 year" displayname:"Verify Year Plus Minus One" longcomment:"Verify release years with ±1 year tolerance from expected year.\nWhen true, releases within 1 year of the expected year are accepted.\nMore flexible than check_year for handling release date variations.\nAccounts for different regional release dates or metadata discrepancies.\nWhen false, no year tolerance is applied.\nDefault: false" toml:"check_year1"`

	// TitleStripSuffixForSearch is a []string indicating what suffixes should be removed from the title
	TitleStripSuffixForSearch []string `comment:"List of suffixes to remove from titles before searching.\nHelps normalize titles by removing common suffixes" displayname:"Strip Title Suffixes" longcomment:"List of suffixes to remove from titles before searching.\nHelps normalize titles by removing common suffixes that vary between sources.\nProcessed before sending search queries to indexers.\nCommon suffixes include year ranges, edition markers, or format indicators.\nLeave empty to search with original titles." multiline:"true" toml:"title_strip_suffix_for_search"`

	// TitleStripPrefixForSearch is a []string indicating what prefixes should be removed from the title
	TitleStripPrefixForSearch []string `comment:"List of prefixes to remove from titles before searching.\nHelps normalize titles by removing common prefixes" displayname:"Strip Title Prefixes" longcomment:"List of prefixes to remove from titles before searching.\nHelps normalize titles by removing common prefixes that vary between sources.\nProcessed before sending search queries to indexers.\nCommon prefixes include articles, franchise markers, or format indicators.\nLeave empty to search with original titles." multiline:"true" toml:"title_strip_prefix_for_search"`

	// QualityReorder is a []QualityReorderConfig for configs if a quality reordering is needed - for example if 720p releases should be preferred over 1080p
	QualityReorder []QualityReorderConfig `comment:"Custom priority reordering rules for specific quality characteristics.\nAllows overriding default priority calculations for special cases.\nUseful" displayname:"Quality Priority Reorder Rules" longcomment:"Custom priority reordering rules for specific quality characteristics.\nAllows overriding default priority calculations for special cases.\nUseful when you prefer certain resolutions, codecs, or groups over others.\nEach rule specifies what to match and what new priority to assign.\nExample: Prefer 720p over 1080p for bandwidth-limited situations.\nLeave empty to use default priority calculations." toml:"reorder"`

	// Indexer is a []QualityIndexerConfig for configs of the indexers to be used for this quality
	Indexer    []QualityIndexerConfig `comment:"List of indexer configurations specific to this quality profile.\nDefines which indexers to use and their" displayname:"Indexer Configurations" longcomment:"List of indexer configurations specific to this quality profile.\nDefines which indexers to use and their specific settings for this profile.\nEach entry maps to an indexer template and can override default settings.\nAllows different search strategies per quality profile.\nRequired - must specify at least one indexer for searches to work." toml:"indexers"`
	IndexerCfg []*IndexersConfig      `                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             toml:"-"`

	// TitleStripSuffixForSearchLen is a int for the length of the TitleStripSuffixForSearch slice
	TitleStripSuffixForSearchLen int `toml:"-"`

	// TitleStripPrefixForSearchLen is the length of the TitleStripPrefixForSearch slice
	TitleStripPrefixForSearchLen int `toml:"-"`
	// QualityReorderLen is the length of the QualityReorder slice
	QualityReorderLen int `toml:"-"`
	// IndexerLen is the length of the Indexer slice
	IndexerLen int `toml:"-"`
	// UseForPriorityResolution indicates if resolution should be used for priority
	UseForPriorityResolution bool `comment:"Include video resolution in priority calculations for release ranking.\nWhen true, higher resolutions get higher priority" displayname:"Use Resolution For Priority" longcomment:"Include video resolution in priority calculations for release ranking.\nWhen true, higher resolutions get higher priority scores.\nHelps automatically prefer 4K over 1080p, 1080p over 720p, etc.\nRecommended for most users who want the highest available resolution.\nWhen false, resolution doesn't affect priority ranking.\nDefault: false, Recommended: true" toml:"use_for_priority_resolution"`
	// UseForPriorityQuality indicates if quality should be used for priority
	UseForPriorityQuality bool `comment:"Include source quality in priority calculations for release ranking.\nWhen true, higher quality sources get higher" displayname:"Use Quality For Priority" longcomment:"Include source quality in priority calculations for release ranking.\nWhen true, higher quality sources get higher priority scores.\nHelps automatically prefer BluRay over WEB-DL, WEB-DL over HDTV, etc.\nRecommended for most users who want the highest available quality.\nWhen false, source quality doesn't affect priority ranking.\nDefault: false, Recommended: true" toml:"use_for_priority_quality"`
	// UseForPriorityAudio indicates if audio codecs should be used for priority
	UseForPriorityAudio bool `comment:"Include audio codec quality in priority calculations for release ranking.\nWhen true, preferred audio codecs (DTS," displayname:"Use Audio For Priority" longcomment:"Include audio codec quality in priority calculations for release ranking.\nWhen true, preferred audio codecs (DTS, TrueHD, Atmos) get higher priority.\nHelps distinguish between releases with different audio quality levels.\nMay not be necessary if you don't have strong audio preferences.\nWhen false, audio codec doesn't affect priority ranking.\nDefault: false, Recommended: false (unless audio quality is critical)" toml:"use_for_priority_audio"`
	// UseForPriorityCodec indicates if video codecs should be used for priority
	UseForPriorityCodec bool `comment:"Include video codec efficiency in priority calculations for release ranking.\nWhen true, modern codecs (x265, HEVC," displayname:"Use Codec For Priority" longcomment:"Include video codec efficiency in priority calculations for release ranking.\nWhen true, modern codecs (x265, HEVC, AV1) may get priority adjustments.\nHelps distinguish between older and newer encoding technologies.\nMay not be necessary unless you have specific codec preferences.\nWhen false, video codec doesn't affect priority ranking.\nDefault: false, Recommended: false (unless codec efficiency is important)" toml:"use_for_priority_codec"`
	// UseForPriorityOther indicates if other data should be used for priority
	UseForPriorityOther bool `comment:"Include release metadata in priority calculations for ranking.\nWhen true, factors like REPACK, PROPER, EXTENDED, UNCUT" displayname:"Use Metadata For Priority" longcomment:"Include release metadata in priority calculations for ranking.\nWhen true, factors like REPACK, PROPER, EXTENDED, UNCUT affect priority.\nHelps prefer corrected releases and special editions over originals.\nUseful for getting the best available version of releases.\nWhen false, these metadata factors don't affect priority ranking.\nDefault: false, Recommended: false (unless you want enhanced versions)" toml:"use_for_priority_other"`
	// UseForPriorityMinDifference is the min difference to use a release for upgrade
	UseForPriorityMinDifference int `comment:"Minimum priority score difference required to trigger an upgrade.\nOnly releases with priority scores this much" displayname:"Minimum Priority Upgrade Difference" longcomment:"Minimum priority score difference required to trigger an upgrade.\nOnly releases with priority scores this much higher will replace existing files.\nHigher values make upgrades more selective, lower values more aggressive.\nSet to 0 to upgrade for any improvement, however small.\nHelps prevent excessive upgrading for marginal improvements.\nTypical values: 0-50, where 0 = any improvement, 20 = significant improvement only\nDefault: 0 (upgrade for any improvement)" toml:"use_for_priority_min_difference"`

	// DelayMinutes holds back releases younger than this
	DelayMinutes uint16 `comment:"Minutes a release must be up before it is downloaded (0 = at once)" displayname:"Release Delay (Minutes)" longcomment:"Releases younger than this (by their publish date) are passed over; a later search takes them.\nGives a fresh Usenet post time to reach every server, and better releases time to appear.\nDefault: 0" toml:"delay_minutes"`

	// WaitForCutoffHours waits for a release reaching the cutoff
	WaitForCutoffHours uint16 `comment:"Hours to wait for a release reaching the cutoff before taking the best one found (0 = take it at once)" displayname:"Wait For Cutoff Quality (Hours)" longcomment:"While the best acceptable release of an item stays below cutoff_quality/cutoff_resolution, the download waits until the oldest acceptable release is this many hours old; then the best one found is downloaded.\nA release reaching the cutoff is downloaded at once.\nDefault: 0" toml:"wait_for_cutoff_hours"`

	// PreferProtocol is the protocol whose releases come first ("" none).
	PreferProtocol string `comment:"usenet or torrent: releases of this protocol are taken first; empty: no preference." displayname:"Preferred Protocol" longcomment:"usenet or torrent: an accepted release of this protocol is taken before releases of the other one,\nwhatever their priority. Empty: no preference (the best release wins).\nSee prefer_protocol_wait_hours for how long the other protocol waits." toml:"prefer_protocol"`

	// PreferProtocolWaitHours holds back releases of the other protocol.
	PreferProtocolWaitHours uint16 `comment:"Hours a release of the other protocol waits for one of the preferred (0 = takes it at once)." displayname:"Wait For Preferred Protocol (Hours)" longcomment:"With prefer_protocol: a release of the other protocol is only taken once it is out this many hours\n(from its publish date, the oldest of the title) and still no release of the preferred protocol was found.\n0: taken at once when there is no preferred one." toml:"prefer_protocol_wait_hours"`

	// MinSeeders rejects torrents with fewer seeders
	MinSeeders int `comment:"Minimum seeders of a torrent release (0 = no check)" displayname:"Minimum Seeders" longcomment:"Torrent releases (torznab) with fewer seeders are rejected; releases whose indexer reports no seeders pass.\nDefault: 0" toml:"min_seeders"`

	// CheckNzbContents reads the NZB of a release before it is sent
	CheckNzbContents bool `comment:"Read the NZB of a release before sending it: its size when the indexer gave none, and its files" displayname:"Check NZB Contents" longcomment:"Before a Usenet release is sent to the download client, its NZB is fetched: a release without a size gets its size from the NZB (and must fit the size limits of its path), and a release containing a file of blocked_release_files is rejected (the next best one is tried).\nCosts one NZB download per release sent.\nDefault: false" toml:"check_nzb_contents"`

	// WaitForHomeRelease holds a movie's missing search until its home release
	WaitForHomeRelease bool `comment:"Search missing movies only from shortly before their digital or disc release (TMDB dates)" displayname:"Wait For Home Release" longcomment:"The scheduled missing searches of a movie start home_release_days_before days before its earliest digital or physical release (from TMDB, filled when a movie is added or refreshed).\nA movie without those dates waits until theatrical_to_home_days after its theatrical release (0: no wait).\nThe RSS search and manual searches are not held back.\nDefault: false" toml:"wait_for_home_release"`

	// HomeReleaseDaysBefore starts the search before the home release
	HomeReleaseDaysBefore uint16 `comment:"Days before the digital or disc release the search of a movie starts (wait_for_home_release)" displayname:"Search Days Before Home Release" toml:"home_release_days_before"`

	// TheatricalToHomeDays estimates the home release without TMDB dates
	TheatricalToHomeDays uint16 `comment:"Days after the theatrical release a movie without home release dates is searched from (wait_for_home_release; 0 = at once)" displayname:"Theatrical To Home Release (Days)" longcomment:"Used when TMDB has no digital or physical release date for a movie.\nTypical: 45-90.\nDefault: 0" toml:"theatrical_to_home_days"`

	// BlockedReleaseFiles are file extensions a release must not contain
	BlockedReleaseFiles []string `comment:"File extensions a release must not contain (check_nzb_contents)" displayname:"Blocked Release Files" longcomment:"Extensions of files that mark a fake or harmful release; with check_nzb_contents a release containing one is rejected.\nDefault (empty): .exe, .lnk, .scr, .bat, .cmd, .vbs, .js, .msi, .com, .pif" toml:"blocked_release_files"`

	// UseForPriorityAudioFormat indicates if audio format should be used for priority (music/audiobooks)
	UseForPriorityAudioFormat bool `comment:"Include audio format in priority calculations for music/audiobooks.\nWhen true, lossless formats (FLAC) get higher priority than lossy (MP3)." displayname:"Use Audio Format For Priority" longcomment:"Include audio format in priority calculations for music/audiobooks.\nWhen true, lossless formats (FLAC, ALAC, WAV) get higher priority than lossy (MP3, AAC, OGG).\nHelps automatically prefer lossless audio over compressed formats.\nRecommended for audiophiles who want the highest quality audio.\nDefault: false, Recommended: true for music" toml:"use_for_priority_audio_format"`
	// UseForPriorityAudioBitrate indicates if audio bitrate should be used for priority (music/audiobooks)
	UseForPriorityAudioBitrate bool `comment:"Include audio bitrate in priority calculations for music/audiobooks.\nWhen true, higher bitrates get higher priority." displayname:"Use Audio Bitrate For Priority" longcomment:"Include audio bitrate in priority calculations for music/audiobooks.\nWhen true, higher bitrates (320kbps) get higher priority than lower (128kbps).\nHelps automatically prefer higher quality lossy audio.\nUseful when lossless is not available or file size is a concern.\nDefault: false, Recommended: true for music if not using lossless" toml:"use_for_priority_audio_bitrate"`
	// WantedAudioFormats is a list of wanted audio formats for music/audiobooks (empty = allow all)
	WantedAudioFormats []string `comment:"List of audio formats to accept for music/audiobooks.\nEmpty = allow all formats." displayname:"Wanted Audio Formats" longcomment:"List of audio formats to accept for music/audiobooks.\nFormats: flac, alac, wav, mp3, aac, ogg, opus, m4a, m4b\nEmpty list allows all formats.\nExample: ['flac', 'mp3'] - only accept FLAC or MP3" toml:"wanted_audio_formats"`
	// WantedAudioFormatsLen is the length of the WantedAudioFormats slice
	WantedAudioFormatsLen int `toml:"-"`
	// MinAudioBitrate is the minimum audio bitrate in kbps to accept (0 = no minimum)
	MinAudioBitrate int `comment:"Minimum audio bitrate in kbps to accept (0 = no minimum).\nReleases below this bitrate will be rejected." displayname:"Minimum Audio Bitrate" longcomment:"Minimum audio bitrate in kbps to accept (0 = no minimum).\nReleases naming a lower bitrate (e.g. 192kbps) are rejected; releases naming none and lossless ones pass.\nTypical values: 128, 192, 256, 320 for lossy; 0 for lossless (varies).\nDefault: 0 (no minimum)" toml:"min_audio_bitrate"`
	// PreferLossless indicates if lossless audio formats should be preferred over lossy
	PreferLossless bool `comment:"Prefer lossless audio formats (FLAC, ALAC) over lossy (MP3, AAC).\nLossless releases will get priority bonus." displayname:"Prefer Lossless Audio" longcomment:"Prefer lossless audio formats (FLAC, ALAC, WAV) over lossy (MP3, AAC, OGG).\nLossless releases will get a significant priority bonus.\nUseful for maintaining an audiophile-quality music library.\nDefault: false, Recommended: true for music" toml:"prefer_lossless"`
}

// QualityReorderConfig is a struct for configuring reordering of qualities
// It contains a Name string field for the name of the quality
// A ReorderType string field for the type of reordering
// And a Newpriority int field for the new priority.
type QualityReorderConfig struct {
	// Name is the name of the quality to reorder
	Name string `comment:"Name or pattern of the quality characteristic to reorder.\nSpecifies which quality aspect should have its" displayname:"Quality Pattern To Reorder" longcomment:"Name or pattern of the quality characteristic to reorder.\nSpecifies which quality aspect should have its priority modified.\nExamples based on reorder type:\n- Resolution: '1080p', '2160p', '720p' (single value only)\n- Quality: 'BluRay', 'WEB-DL', 'HDTV' (single value only)\n- Codec: 'x265', 'HEVC', 'x264' (single value only)\n- Audio: 'DTS', 'AC3', 'AAC' (single value only)\n- Position: 'resolution', 'quality', 'codec', or 'audio' (specifies what to multiply by position)\n- Combined: 'resolution,quality' format (e.g. '1080p,BluRay' - exactly one comma required)\nFor all types except combined_res_qual, use single values only.\nMust match the actual values found in release names." toml:"name"`
	// ReorderType is the type of reordering to use
	ReorderType string `comment:"Type of quality characteristic to reorder for priority calculation.\nSpecifies which aspect of releases should have" displayname:"Reorder Type" longcomment:"Type of quality characteristic to reorder for priority calculation.\nSpecifies which aspect of releases should have custom priority scoring.\nSupported reorder types:\n- 'resolution': Video resolution (720p, 1080p, 2160p, etc.)\n- 'quality': Source quality (BluRay, WEB-DL, HDTV, etc.)\n- 'codec': Video codec (x264, x265, HEVC, AV1, etc.)\n- 'audio': Audio codec (DTS, AC3, AAC, FLAC, etc.)\n- 'position': Multiplies priority by position (name field: resolution, quality, codec, or audio)\n- 'combined_res_qual': Combined resolution and quality scoring\nDifferent types affect how new_priority values are applied.\nExample: 'resolution' to customize resolution priority scoring" toml:"type"`
	// Newpriority is the new priority to set for the quality
	Newpriority int `comment:"Custom priority value to assign to the specified quality characteristic.\nHow this value is applied depends" displayname:"New Priority Value" longcomment:"Custom priority value to assign to the specified quality characteristic.\nHow this value is applied depends on the reorder type:\n- 'resolution', 'quality', 'codec', 'audio': Direct priority assignment\n- 'position': Multiplied by position number for ranking\n- 'combined_res_qual': Resolution gets this value, quality set to 0\nHigher numbers = higher priority in search results.\nUseful for preferring specific characteristics:\n- Set 720p to priority 100 to prefer over 1080p (bandwidth saving)\n- Set x265 to priority 150 for codec preference\n- Set BluRay to priority 200 for quality preference\nTypical range: 0-1000, where higher values are preferred.\nExample: 150 to give moderate preference to specified items" toml:"new_priority"`
}

// QualityIndexerConfig defines the configuration for an indexer used for a specific quality.
type QualityIndexerConfig struct {
	// TemplateIndexer is the template to use for the indexer
	TemplateIndexer string `comment:"Name of the indexer configuration template to use for this quality profile.\nReferences an indexer configuration" displayname:"Indexer Template Name" longcomment:"Name of the indexer configuration template to use for this quality profile.\nReferences an indexer configuration defined in the indexers section.\nThe indexer template controls:\n- API connection details and authentication\n- Search capabilities and supported categories\n- Rate limiting and timeout settings\n- Site-specific search parameters\nMust exactly match the 'name' field of an indexers configuration.\nDifferent quality profiles can use different indexers for specialized content.\nExample: 'nzbgeek-hd' for a high-definition focused indexer setup" toml:"template_indexer"`
	// CfgIndexer is a pointer to the IndexersConfig for this indexer
	CfgIndexer *IndexersConfig `toml:"-"`
	// TemplateDownloader is the template to use for the downloader
	TemplateDownloader string `comment:"Name of the downloader configuration template to use for this indexer.\nReferences a downloader configuration defined" displayname:"Downloader Template Name" longcomment:"Name of the downloader configuration template to use for this indexer.\nReferences a downloader configuration defined in the downloader section.\nThe downloader template controls:\n- Download client connection (SABnzbd, NZBGet, qBittorrent, etc.)\n- Authentication credentials and API settings\n- Download categories and priority settings\n- Post-processing behavior\nMust exactly match the 'name' field of a downloader configuration.\nAllows different indexers to use different download clients or settings.\nExample: 'sabnzbd-movies' for movie-specific download handling" toml:"template_downloader"`
	// CfgDownloader is a pointer to the DownloaderConfig for this downloader
	CfgDownloader *DownloaderConfig `toml:"-"`
	// TemplateRegex is the template to use for the regex
	TemplateRegex string `comment:"Name of the regex configuration template to use for filtering releases from this indexer.\nReferences a" displayname:"Regex Template Name" longcomment:"Name of the regex configuration template to use for filtering releases from this indexer.\nReferences a regex configuration defined in the regex section.\nThe regex template controls:\n- Release name patterns to require or reject\n- Group name filtering rules\n- Quality and format validation patterns\n- Size and naming convention filters\nMust exactly match the 'name' field of a regex configuration.\nLeave empty to disable regex filtering for this indexer.\nUseful for indexer-specific filtering needs.\nExample: 'anime-regex' for anime-specific release filtering" toml:"template_regex"`
	// CfgRegex is a pointer to the RegexConfig for this regex
	CfgRegex *RegexConfig `toml:"-"`
	// TemplatePathNzb is the template to use for the nzb path
	TemplatePathNzb string `comment:"Name of the path configuration template for storing NZB/torrent files from this indexer.\nReferences a path" displayname:"NZB Path Template Name" longcomment:"Name of the path configuration template for storing NZB/torrent files from this indexer.\nReferences a path configuration defined in the paths section.\nThe NZB path template controls:\n- Directory where .nzb or .torrent files are saved\n- File naming and organization for download files\n- Cleanup and retention policies for download files\n- Access permissions and file handling\nMust exactly match the 'name' field of a paths configuration.\nUseful for organizing download files by indexer or quality.\nExample: 'nzb-storage' for centralized NZB file storage" toml:"template_path_nzb"`
	// CfgPath is a pointer to the PathsConfig for this path
	CfgPath *PathsConfig `toml:"-"`
	// CategoryDownloader is the category to use for the downloader
	CategoryDownloader string `comment:"Download category to assign to releases from this indexer.\nSpecifies which category the download client should" displayname:"Download Category" longcomment:"Download category to assign to releases from this indexer.\nSpecifies which category the download client should use for organization.\nCategories help organize downloads and can trigger different post-processing.\nCommon categories:\n- 'movies', 'tv', 'anime' for content type organization\n- 'hd', '4k', 'sd' for quality-based organization\n- 'priority', 'bulk' for processing priority\nMust match categories configured in your download client.\nLeave empty to use the download client's default category.\nExample: 'movies-4k' for 4K movie downloads" toml:"category_downloader"`
	// AdditionalQueryParams are additional params to add to the indexer query string
	AdditionalQueryParams string `comment:"Additional URL parameters to append to indexer search queries.\nAllows customization of indexer-specific search options not" displayname:"Additional Query Parameters" longcomment:"Additional URL parameters to append to indexer search queries.\nAllows customization of indexer-specific search options not covered by standard settings.\nParameters are appended to the search URL as-is, so include proper formatting.\nCommon examples:\n- '&extended=1' to enable extended search features\n- '&maxsize=1572864000' to set maximum file size (1.5GB in bytes)\n- '&minage=0&maxage=365' to set age limits in days\n- '&season=complete' for season pack preferences\nFormat: '&param1=value1&param2=value2' (include leading &)\nExample: '&extended=1&maxsize=5368709120' for extended search with 5GB size limit" toml:"additional_query_params"`
	// SkipEmptySize indicates if releases with an empty size are allowed
	SkipEmptySize bool `comment:"Skip releases that don't report a file size from this indexer.\nWhen true, releases without size" displayname:"Skip Empty Size Releases" longcomment:"Skip releases that don't report a file size from this indexer.\nWhen true, releases without size information are ignored.\nWhen false, releases with missing size information are processed normally.\nMissing size info can indicate:\n- Indexer limitations or API issues\n- Fake or problematic releases\n- Freeleech torrents (some trackers)\nRecommended: true for Usenet indexers, false for torrent trackers.\nHelps filter out potentially problematic releases.\nDefault: false" toml:"skip_empty_size"`
	// HistoryCheckTitle indicates if the download history should check the title in addition to the url
	HistoryCheckTitle bool `comment:"Enable title-based duplicate checking in addition to URL-based checking.\nWhen true, both release URLs and titles" displayname:"Check Title In History" longcomment:"Enable title-based duplicate checking in addition to URL-based checking.\nWhen true, both release URLs and titles are checked against download history.\nWhen false, only URLs are checked for duplicates (faster).\nTitle checking helps prevent:\n- Re-downloading same content from different URLs\n- Downloading reposts or mirrors of already grabbed releases\n- Processing renamed versions of already downloaded content\nUseful when indexers frequently change URLs or have multiple mirrors.\nMay increase processing time but improves duplicate detection accuracy.\nDefault: false" toml:"history_check_title"`
	// CategoriesIndexer are the categories to use for the indexer
	CategoriesIndexer string `comment:"Comma-separated list of indexer categories to search (no spaces).\nSpecifies which content categories on the indexer" displayname:"Indexer Categories" longcomment:"Comma-separated list of indexer categories to search (no spaces).\nSpecifies which content categories on the indexer should be searched.\nCategories vary by indexer but commonly include:\n- Movies: 2000, 2010, 2020, 2030, 2040, 2045, 2050, 2060\n- TV: 5000, 5020, 5030, 5040, 5045, 5050, 5060, 5070\n- Anime: 5070 (TV), 2070 (Movies)\nCheck your indexer's category list for specific numbers.\nMore categories = broader search but more API calls and results.\nExample: '2000,2010,2020' for SD/HD/UHD movies\nExample: '5000,5020,5030' for SD/HD/UHD TV shows" toml:"categories_indexer"`
	// SearchMode says which searches use the indexer: "all" (or empty),
	// "manual", "automatic" or "off".
	SearchMode string `comment:"Which searches use this indexer: all (default, also empty), manual, automatic or off." displayname:"Used By" longcomment:"Which searches use this indexer:\n- all (default, also empty): every search\n- manual: only searches you start (the Search buttons of the web pages, the REST API, Run now in Job Management or the scheduler page), not the scheduled ones\n- automatic: only the scheduled searches (missing, upgrade, RSS)\n- off: no search\nThe indexer itself must be enabled (indexers: enabled; for RSS rss_enabled) either way." toml:"search_mode"`
}

// Values of QualityIndexerConfig.SearchMode.
const (
	IndexerSearchAll       = "all"
	IndexerSearchManual    = "manual"
	IndexerSearchAutomatic = "automatic"
	IndexerSearchOff       = "off"
)

// IndexerSearchModes are the valid search_mode values ("" = all).
var IndexerSearchModes = []string{
	"",
	IndexerSearchAll,
	IndexerSearchManual,
	IndexerSearchAutomatic,
	IndexerSearchOff,
}

// UsedBy reports whether the indexer takes part in a search; scheduled is
// true for searches the scheduler started.
func (q *QualityIndexerConfig) UsedBy(scheduled bool) bool {
	switch strings.ToLower(q.SearchMode) {
	case IndexerSearchManual:
		return !scheduled
	case IndexerSearchAutomatic:
		return scheduled
	case IndexerSearchOff:
		return false
	default:
		return true
	}
}

// Searchable reports whether a search of this kind may ask the indexer:
// newznab, torznab and torrent indexers answer searches and RSS, a
// torrentrss one only RSS. Unknown types are never asked.
func (i *IndexersConfig) Searchable(rss bool) bool {
	switch strings.ToLower(i.IndexerType) {
	case "newznab", "torznab", "torrent":
		return true
	case "torrentrss":
		return rss
	default:
		return false
	}
}

// IntervalOff as a scheduler interval switches the job off, also one that
// runs at a default interval while neither an interval nor a cron is set.
const IntervalOff = "off"

type SchedulerConfig struct {
	// Name is the name of the template - see https://github.com/Kellerman81/go_media_downloader/wiki/Scheduler for details
	Name string `comment:"Unique name for this scheduler configuration template.\nUsed to identify this scheduler in media group and" displayname:"Scheduler Template Name" longcomment:"Unique name for this scheduler configuration template.\nUsed to identify this scheduler in media group and list configurations.\nThe scheduler controls automated task timing and frequency:\n- Missing media search intervals\n- Quality upgrade scan schedules\n- RSS feed refresh timing\n- Database maintenance intervals\n- File scanning and import schedules\nChoose descriptive names that indicate the scheduling strategy:\n- 'aggressive' for frequent checks and fast discovery\n- 'conservative' for light resource usage\n- 'priority' for high-value content\n- 'bulk' for large collection management\nSee wiki for detailed scheduling options: https://github.com/Kellerman81/go_media_downloader/wiki/Scheduler\nExample: 'standard-schedule' or 'high-priority'" toml:"name"`

	// IntervalImdb is the interval for imdb scans
	IntervalImdb string `comment:"Time interval between IMDB database updates and metadata refreshes.\nControls how often IMDB data is synchronized" displayname:"IMDB Update Interval" longcomment:"Time interval between IMDB database updates and metadata refreshes.\nControls how often IMDB data is synchronized and movie/series information is updated.\nSupports Go duration format: '1h30m', '2h', '45m', '24h', '2d'\nAlso supports cron-like format: '@daily', '@weekly', '@monthly'\nLonger intervals reduce server load but delay metadata updates.\nShorter intervals keep data fresh but increase resource usage.\nRecommended: '24h' for daily updates, '168h' for weekly\nExample: '24h' for daily IMDB updates" toml:"interval_imdb"`

	// IntervalFeeds is the interval for rss feed scans
	IntervalFeeds string `comment:"Time interval between RSS feed checks for new releases.\nControls how often external RSS feeds are polled for new content" displayname:"RSS Feed Check Interval" longcomment:"Time interval between RSS feed checks for new releases.\nControls how often external RSS feeds are polled for new content.\nSupports Go duration format: '5m', '15m', '1h', '30m', '2d'\nAlso supports cron format: '*/15 * * * *' for every 15 minutes\nShorter intervals catch new releases faster but increase server load.\nLonger intervals reduce load but may miss time-sensitive releases.\nBalance based on feed update frequency and urgency needs.\nRecommended: '15m' to '1h' depending on feed activity\nExample: '30m' for moderate RSS feed monitoring" toml:"interval_feeds"`

	// IntervalFeedsRefreshSeries is the interval for rss feed refreshes for series
	IntervalFeedsRefreshSeries string `comment:"Time interval for refreshing TV series metadata from RSS feeds.\nControls how often series information is" displayname:"Series Metadata Refresh Interval" longcomment:"Time interval for refreshing TV series metadata from RSS feeds.\nControls how often series information is updated from RSS sources.\nThis includes episode lists, season information, and series metadata.\nSupports Go duration format: '6h', '12h', '24h', '48h', '2d'\nAlso supports cron format for specific timing\nTV series change less frequently than movies, so longer intervals are typical.\nBalance between keeping episode data current and resource usage.\nRecommended: '12h' to '24h' for active series\nExample: '12h' for twice-daily series metadata refresh" toml:"interval_feeds_refresh_series"`

	// IntervalFeedsRefreshMovies is the interval for rss feed refreshes for movies
	IntervalFeedsRefreshMovies string `comment:"Time interval for refreshing movie metadata from RSS feeds.\nControls how often movie information is updated" displayname:"Movie Metadata Refresh Interval" longcomment:"Time interval for refreshing movie metadata from RSS feeds.\nControls how often movie information is updated from RSS sources.\nThis includes release dates, ratings, and movie metadata updates.\nSupports Go duration format: '6h', '12h', '24h', '48h', '2d'\nAlso supports cron format for specific timing\nMovies change less frequently after release, so longer intervals work well.\nBalance between metadata freshness and resource consumption.\nRecommended: '24h' to '48h' for movie metadata\nExample: '24h' for daily movie metadata refresh" toml:"interval_feeds_refresh_movies"`

	// IntervalFeedsRefreshSeriesFull is the interval for full rss feed refreshes for series
	IntervalFeedsRefreshSeriesFull string `comment:"Time interval for complete TV series metadata rebuilds from RSS feeds.\nControls how often ALL series" displayname:"Full Series Metadata Rebuild Interval" longcomment:"Time interval for complete TV series metadata rebuilds from RSS feeds.\nControls how often ALL series data is fully refreshed and rebuilt.\nThis is more comprehensive than regular refresh and rebuilds entire series records.\nSupports Go duration format: '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for scheduled timing\nFull refreshes are resource-intensive but ensure data consistency.\nShould be much less frequent than regular refreshes.\nRecommended: '168h' (weekly) to '720h' (monthly)\nExample: '168h' for weekly full series refresh" toml:"interval_feeds_refresh_series_full"`

	// IntervalFeedsRefreshMoviesFull is the interval for full rss feed refreshes for movies
	IntervalFeedsRefreshMoviesFull string `comment:"Time interval for complete movie metadata rebuilds from RSS feeds.\nControls how often ALL movie data" displayname:"Full Movie Metadata Rebuild Interval" longcomment:"Time interval for complete movie metadata rebuilds from RSS feeds.\nControls how often ALL movie data is fully refreshed and rebuilt.\nThis is more comprehensive than regular refresh and rebuilds entire movie records.\nSupports Go duration format: '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for scheduled timing\nFull refreshes are resource-intensive but ensure data consistency.\nShould be much less frequent than regular refreshes.\nRecommended: '168h' (weekly) to '720h' (monthly)\nExample: '720h' for monthly full movie refresh" toml:"interval_feeds_refresh_movies_full"`

	// IntervalFeedsRefreshBooks is the interval for metadata refreshes for books
	IntervalFeedsRefreshBooks string `comment:"Time interval for book metadata refreshes (the 100 least recently updated items).\nRuns for every books media config; empty disables it" displayname:"Books Metadata Refresh Interval" longcomment:"Time interval for book metadata refreshes (the 100 least recently updated items).\nRuns for every books media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '1d'" toml:"interval_feeds_refresh_books"`

	// IntervalFeedsRefreshBooksFull is the interval for full metadata refreshes for books
	IntervalFeedsRefreshBooksFull string `comment:"Time interval for complete book metadata rebuilds (all items).\nRuns for every books media config; empty disables it" displayname:"Full Books Metadata Rebuild Interval" longcomment:"Time interval for complete book metadata rebuilds (all items).\nRuns for every books media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '7d'" toml:"interval_feeds_refresh_books_full"`

	// IntervalFeedsRefreshAudiobooks is the interval for metadata refreshes for audiobooks
	IntervalFeedsRefreshAudiobooks string `comment:"Time interval for audiobook metadata refreshes (the 100 least recently updated items).\nRuns for every audiobooks media config; empty disables it" displayname:"Audiobooks Metadata Refresh Interval" longcomment:"Time interval for audiobook metadata refreshes (the 100 least recently updated items).\nRuns for every audiobooks media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '1d'" toml:"interval_feeds_refresh_audiobooks"`

	// IntervalFeedsRefreshAudiobooksFull is the interval for full metadata refreshes for audiobooks
	IntervalFeedsRefreshAudiobooksFull string `comment:"Time interval for complete audiobook metadata rebuilds (all items).\nRuns for every audiobooks media config; empty disables it" displayname:"Full Audiobooks Metadata Rebuild Interval" longcomment:"Time interval for complete audiobook metadata rebuilds (all items).\nRuns for every audiobooks media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '7d'" toml:"interval_feeds_refresh_audiobooks_full"`

	// IntervalFeedsRefreshMusic is the interval for metadata refreshes for music
	IntervalFeedsRefreshMusic string `comment:"Time interval for music (album) metadata refreshes (the 100 least recently updated items).\nRuns for every music media config; empty disables it" displayname:"Music Metadata Refresh Interval" longcomment:"Time interval for music (album) metadata refreshes (the 100 least recently updated items).\nRuns for every music media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '1d'" toml:"interval_feeds_refresh_music"`

	// IntervalFeedsRefreshMusicFull is the interval for full metadata refreshes for music
	IntervalFeedsRefreshMusicFull string `comment:"Time interval for complete music (album) metadata rebuilds (all items).\nRuns for every music media config; empty disables it" displayname:"Full Music Metadata Rebuild Interval" longcomment:"Time interval for complete music (album) metadata rebuilds (all items).\nRuns for every music media config; read from the Default scheduler template.\nSupports Go duration format: '12h', '24h', '7d'\nLeave empty to disable.\nExample: '7d'" toml:"interval_feeds_refresh_music_full"`

	// IntervalIndexerMissing is the interval for missing media scans
	IntervalIndexerMissing string `comment:"Time interval between incremental searches for missing media.\nControls how often indexers are searched for media" displayname:"Missing Media Search Interval" longcomment:"Time interval between incremental searches for missing media.\nControls how often indexers are searched for media not yet in your library.\nThis is incremental scanning that processes a limited number of items per run.\nSupports Go duration format: '30m', '1h', '2h', '6h', '2d'\nAlso supports cron format for specific timing\nShorter intervals find new content faster but increase indexer API usage.\nLonger intervals reduce load but delay content discovery.\nRecommended: '1h' to '6h' depending on urgency and indexer limits\nExample: '2h' for moderate missing content discovery" toml:"interval_indexer_missing"`

	// IntervalIndexerUpgrade is the interval for upgrade media scans
	IntervalIndexerUpgrade string `comment:"Time interval between incremental searches for media quality upgrades.\nControls how often indexers are searched for better quality versions" displayname:"Quality Upgrade Search Interval" longcomment:"Time interval between incremental searches for media quality upgrades.\nControls how often indexers are searched for better quality versions of existing media.\nThis is incremental scanning that processes a limited number of items per run.\nSupports Go duration format: '2h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nUpgrade scans are typically less urgent than missing content searches.\nBalance between finding upgrades and conserving indexer API calls.\nRecommended: '6h' to '24h' depending on upgrade priority\nExample: '12h' for twice-daily upgrade scanning" toml:"interval_indexer_upgrade"`

	// IntervalIndexerMissingFull is the interval for full missing media scans
	IntervalIndexerMissingFull string `comment:"Time interval between comprehensive searches for ALL missing media.\nControls how often a complete scan for missing content is performed" displayname:"Full Missing Media Scan Interval" longcomment:"Time interval between comprehensive searches for ALL missing media.\nControls how often a complete scan for missing content is performed.\nThis processes the entire library, not just incremental batches.\nSupports Go duration format: '24h', '48h', '168h' (1 week), '8d'\nAlso supports cron format for scheduled timing\nFull scans are resource-intensive and consume many indexer API calls.\nShould be much less frequent than incremental scans.\nRecommended: '168h' (weekly) to '720h' (monthly)\nExample: '168h' for weekly comprehensive missing content scan" toml:"interval_indexer_missing_full"`

	// IntervalIndexerUpgradeFull is the interval for full upgrade media scans
	IntervalIndexerUpgradeFull string `comment:"Time interval between comprehensive searches for ALL media upgrades.\nControls how often a complete scan for quality upgrades is performed" displayname:"Full Upgrade Scan Interval" longcomment:"Time interval between comprehensive searches for ALL media upgrades.\nControls how often a complete scan for quality upgrades is performed.\nThis processes the entire library, not just incremental batches.\nSupports Go duration format: '48h', '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for scheduled timing\nFull upgrade scans are very resource-intensive and use many API calls.\nShould be infrequent as upgrades are less urgent than missing content.\nRecommended: '720h' (monthly) to '2160h' (quarterly)\nExample: '720h' for monthly comprehensive upgrade scanning" toml:"interval_indexer_upgrade_full"`

	// IntervalIndexerMissingTitle is the interval for missing media scans by title
	IntervalIndexerMissingTitle string `comment:"Time interval between incremental title-based searches for missing media.\nControls how often indexers are searched using" displayname:"Title Missing Search Interval" longcomment:"Time interval between incremental title-based searches for missing media.\nControls how often indexers are searched using media titles instead of IDs.\nUseful when ID-based searches fail or indexers have poor ID coverage.\nSupports Go duration format: '6h', '12h', '24h', '48h', '2d'\nAlso supports cron format for specific timing\nTitle searches are less accurate but broader than ID searches.\nShould be less frequent than ID-based searches due to accuracy concerns.\nRecommended: '12h' to '48h' depending on indexer ID coverage\nExample: '24h' for daily title-based missing content search" toml:"interval_indexer_missing_title"`

	// IntervalIndexerUpgradeTitle is the interval for upgrade media scans by title
	IntervalIndexerUpgradeTitle string `comment:"Time interval between incremental title-based searches for media upgrades.\nControls how often indexers are searched for upgrades using media titles" displayname:"Title Upgrade Search Interval" longcomment:"Time interval between incremental title-based searches for media upgrades.\nControls how often indexers are searched for upgrades using media titles instead of IDs.\nUseful when ID-based upgrade searches miss releases with poor tagging.\nSupports Go duration format: '12h', '24h', '48h', '168h', '2d'\nAlso supports cron format for specific timing\nTitle-based upgrade searches can be less precise than ID-based searches.\nShould be infrequent due to potential false positives.\nRecommended: '48h' to '168h' depending on upgrade needs\nExample: '48h' for twice-weekly title-based upgrade search" toml:"interval_indexer_upgrade_title"`

	// IntervalIndexerMissingFullTitle is the interval for full missing media scans
	IntervalIndexerMissingFullTitle string `comment:"Time interval between comprehensive title-based searches for ALL missing media.\nControls how often complete title-based missing" displayname:"Full Title Missing Scan Interval" longcomment:"Time interval between comprehensive title-based searches for ALL missing media.\nControls how often complete title-based missing content scans are performed.\nProcesses entire library using titles when ID searches are insufficient.\nSupports Go duration format: '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for scheduled timing\nFull title scans are very resource-intensive and less accurate than ID scans.\nUse sparingly due to potential false positives and high API usage.\nRecommended: '720h' (monthly) to '2160h' (quarterly)\nExample: '720h' for monthly full title-based missing scan" toml:"interval_indexer_missing_full_title"`
	// IntervalIndexerUpgradeFullTitle is the interval for full upgrade media scans
	IntervalIndexerUpgradeFullTitle string `comment:"Time interval between comprehensive title-based searches for ALL media upgrades.\nControls how often complete title-based upgrade" displayname:"Full Title Upgrade Scan Interval" longcomment:"Time interval between comprehensive title-based searches for ALL media upgrades.\nControls how often complete title-based upgrade scans are performed.\nProcesses entire library using titles when ID-based upgrade searches are insufficient.\nSupports Go duration format: '720h' (1 month), '2160h' (3 months), '8d'\nAlso supports cron format for scheduled timing\nFull title upgrade scans have high false positive risk and massive API usage.\nShould be very infrequent due to accuracy and resource concerns.\nRecommended: '2160h' (quarterly) or disable entirely\nExample: '2160h' for quarterly full title-based upgrade scan" toml:"interval_indexer_upgrade_full_title"`
	// IntervalIndexerRss is the interval for rss feed scans
	IntervalIndexerRss string `comment:"Time interval between indexer-specific RSS feed checks.\nControls how often each indexer's RSS feeds are polled" displayname:"Indexer RSS Feed Interval" longcomment:"Time interval between indexer-specific RSS feed checks.\nControls how often each indexer's RSS feeds are polled for new releases.\nDifferent from general feed scanning, this is indexer-focused RSS monitoring.\nSupports Go duration format: '5m', '15m', '30m', '1h', '2d'\nAlso supports cron format for specific timing\nIndexer RSS feeds often update frequently with new releases.\nShorter intervals catch releases faster but increase API usage.\nRecommended: '15m' to '1h' depending on indexer feed activity\nExample: '30m' for half-hourly indexer RSS monitoring" toml:"interval_indexer_rss"`
	// IntervalScanData is the interval for data scans
	IntervalScanData string `comment:"Time interval between filesystem scans for media file changes.\nControls how often storage paths are scanned" displayname:"Filesystem Scan Interval" longcomment:"Time interval between filesystem scans for media file changes.\nControls how often storage paths are scanned for new, moved, or deleted files.\nThis maintains synchronization between filesystem and database records.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nFrequent scans keep database current but increase I/O load.\nBalance based on how often files are added/moved externally.\nRecommended: '6h' to '24h' depending on library activity\nExample: '12h' for twice-daily filesystem scanning" toml:"interval_scan_data"`
	// IntervalScanDataMissing is the interval for missing data scans
	IntervalScanDataMissing string `comment:"Time interval between scans for media files that should exist but are missing.\nControls how often" displayname:"Missing File Scan Interval" longcomment:"Time interval between scans for media files that should exist but are missing.\nControls how often the system checks for files that are tracked but no longer on disk.\nHelps identify moved, deleted, or corrupted media files.\nSupports Go duration format: '6h', '12h', '24h', '48h', '2d'\nAlso supports cron format for specific timing\nMissing file detection helps maintain library integrity.\nFrequent scans catch issues faster but increase I/O overhead.\nRecommended: '24h' to '48h' for missing file detection\nExample: '24h' for daily missing file verification" toml:"interval_scan_data_missing"`
	// IntervalScanDataFlags is the interval for flagged data scans
	IntervalScanDataFlags string `comment:"Time interval between scans for media files marked with processing flags.\nControls how often files flagged" displayname:"Flagged File Scan Interval" longcomment:"Time interval between scans for media files marked with processing flags.\nControls how often files flagged for reprocessing, upgrading, or fixing are handled.\nFlags indicate files needing attention (corrupt, misnamed, quality issues).\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nFlagged files often need prompt attention to resolve issues.\nShorter intervals resolve problems faster but increase processing load.\nRecommended: '6h' to '12h' for flagged file processing\nExample: '6h' for four-times-daily flagged file handling" toml:"interval_scan_data_flags"`
	// IntervalScanDataimport is the interval for data import scans
	IntervalScanDataimport string `comment:"Time interval between scans for new media files to import from configured import paths.\nControls how" displayname:"Import Directory Scan Interval" longcomment:"Time interval between scans for new media files to import from configured import paths.\nControls how often import directories are scanned for existing media to add to library.\nUseful for gradually importing large existing collections.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nImport scanning processes external media for library integration.\nFrequency depends on how often new files are added to import paths.\nRecommended: '12h' to '24h' for import directory monitoring\nExample: '12h' for twice-daily import scanning" toml:"interval_scan_data_import"`
	// IntervalDatabaseBackup is the interval for database backups
	IntervalDatabaseBackup string `comment:"Time interval between automatic database backup operations.\nControls how often the application database is backed up" displayname:"Database Backup Interval" longcomment:"Time interval between automatic database backup operations.\nControls how often the application database is backed up for safety.\nBackups protect against data loss from corruption or system failures.\nSupports Go duration format: '24h', '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for specific timing (e.g., daily at 3 AM)\nDatabase backups temporarily lock the database during operation.\nBalance between data protection and system performance impact.\nRecommended: '24h' for daily backups, '168h' for weekly\nExample: '24h' for daily database backup at configured time" toml:"interval_database_backup"`
	// IntervalDatabaseCheck is the interval for database checks
	IntervalDatabaseCheck string `comment:"Time interval between database integrity and consistency checks.\nControls how often the database is examined for corruption or inconsistencies" displayname:"Database Check Interval" longcomment:"Time interval between database integrity and consistency checks.\nControls how often the database is examined for corruption or inconsistencies.\nChecks help identify and repair database issues before they cause problems.\nSupports Go duration format: '168h' (1 week), '720h' (1 month), '8d'\nAlso supports cron format for specific timing\nDatabase checks can be resource-intensive and temporarily slow operations.\nInfrequent checks balance integrity monitoring with performance impact.\nRecommended: '168h' (weekly) to '720h' (monthly)\nExample: '168h' for weekly database integrity verification" toml:"interval_database_check"`
	// IntervalIndexerRssSeasons is the interval for rss feed season scans
	IntervalIndexerRssSeasons string `comment:"Time interval between RSS feed checks specifically for TV season packs and batches.\nControls how often" displayname:"Season Pack RSS Interval" longcomment:"Time interval between RSS feed checks specifically for TV season packs and batches.\nControls how often indexer RSS feeds are scanned for complete season releases.\nSeason packs provide entire TV seasons in single downloads.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nSeason releases are less frequent but valuable for batch downloading.\nBalance between catching season packs and API usage.\nRecommended: '6h' to '24h' depending on season pack priority\nExample: '12h' for twice-daily season pack monitoring" toml:"interval_indexer_rss_seasons"`
	// IntervalIndexerRssSeasonsAll is the interval for rss feed all season scans
	IntervalIndexerRssSeasonsAll string `comment:"Time interval between comprehensive RSS feed scans for ALL available season packs.\nControls how often complete" displayname:"Full Season RSS Scan Interval" longcomment:"Time interval between comprehensive RSS feed scans for ALL available season packs.\nControls how often complete season pack catalogs are refreshed from indexer feeds.\nThis processes all available seasons, not just new releases.\nSupports Go duration format: '24h', '48h', '168h' (1 week), '2d'\nAlso supports cron format for specific timing\nComprehensive season scanning is resource-intensive.\nShould be much less frequent than regular season monitoring.\nRecommended: '168h' (weekly) to '720h' (monthly)\nExample: '168h' for weekly comprehensive season catalog refresh" toml:"interval_indexer_rss_seasons_all"`
	// CronIndexerRssSeasonsAll is the cron schedule for rss feed all season scans
	CronIndexerRssSeasonsAll string `comment:"Cron schedule for comprehensive RSS season pack scans (alternative to interval).\nUse cron format for precise" displayname:"Full Season RSS Cron Schedule" longcomment:"Cron schedule for comprehensive RSS season pack scans (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 3 * * 1': Every Monday at 3 AM\n- '0 2 */7 * *': Every 7 days at 2 AM\n- '30 1 1 * *': First day of each month at 1:30 AM\nCron scheduling provides better control than intervals for resource management.\nUseful for scheduling intensive scans during low-usage periods.\nExample: '0 2 * * 0' for Sunday at 2 AM weekly scan" toml:"cron_indexer_rss_seasons_all"`
	// CronIndexerRssSeasons is the cron schedule for rss feed season scans
	CronIndexerRssSeasons string `comment:"Cron schedule for RSS season pack monitoring (alternative to interval).\nUse cron format for precise timing" displayname:"Season Pack RSS Cron Schedule" longcomment:"Cron schedule for RSS season pack monitoring (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 8,20 * * *': Daily at 8 AM and 8 PM\n- '15 */4 * * *': Every 4 hours at 15 minutes past\nAllows scheduling season checks at optimal times.\nUseful for avoiding peak indexer usage periods.\nExample: '0 */8 * * *' for every 8 hours season monitoring" toml:"cron_indexer_rss_seasons"`
	// IntervalIndexerRssArtists is the interval for artist-based missing/upgrade searches (music)
	IntervalIndexerRssArtists string `comment:"Time interval between RSS searches for missing albums by artist.\nSearches by artist name to find multiple missing albums per search" displayname:"Artist RSS Search Interval" longcomment:"Time interval between RSS searches for missing albums by artist.\nSearches by artist name to find multiple missing albums per search.\nReduces search volume compared to per-album searching.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing.\nRecommended: '6h' to '24h' depending on library size.\nExample: '12h' for twice-daily artist-based search" toml:"interval_indexer_rss_artists"`
	// IntervalIndexerRssArtistsUpgrade is the interval for artist-based upgrade searches (music)
	IntervalIndexerRssArtistsUpgrade string `comment:"Time interval between RSS searches for album upgrades by artist.\nSearches by artist name to find quality upgrades for existing albums" displayname:"Artist RSS Upgrade Interval" longcomment:"Time interval between RSS searches for album upgrades by artist.\nSearches by artist name to find quality upgrades for existing albums.\nReduces search volume compared to per-album searching.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing.\nRecommended: '12h' to '48h' depending on upgrade priority.\nExample: '24h' for daily artist-based upgrade search" toml:"interval_indexer_rss_artists_upgrade"`
	// CronIndexerRssArtists is the cron schedule for artist-based missing searches (music)
	CronIndexerRssArtists string `comment:"Cron schedule for artist-based missing album searches (alternative to interval).\nUse cron format for precise timing" displayname:"Artist RSS Cron Schedule" longcomment:"Cron schedule for artist-based missing album searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 8,20 * * *': Daily at 8 AM and 8 PM\nUseful for avoiding peak indexer usage periods.\nExample: '0 */8 * * *' for every 8 hours artist search" toml:"cron_indexer_rss_artists"`
	// CronIndexerRssArtistsUpgrade is the cron schedule for artist-based upgrade searches (music)
	CronIndexerRssArtistsUpgrade string `comment:"Cron schedule for artist-based album upgrade searches (alternative to interval).\nUse cron format for precise timing" displayname:"Artist RSS Upgrade Cron Schedule" longcomment:"Cron schedule for artist-based album upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 * * *': Daily at 4 AM\n- '0 2 * * 0': Weekly on Sunday at 2 AM\nSchedule during low-usage periods.\nExample: '0 3 * * *' for daily artist upgrade search at 3 AM" toml:"cron_indexer_rss_artists_upgrade"`
	// IntervalIndexerRssAuthors is the interval for author-based missing searches (audiobooks/books)
	IntervalIndexerRssAuthors string `comment:"Time interval between RSS searches for missing books/audiobooks by author.\nSearches by author name to find multiple missing items per search" displayname:"Author RSS Search Interval" longcomment:"Time interval between RSS searches for missing books/audiobooks by author.\nSearches by author name to find multiple missing items per search.\nReduces search volume compared to per-title searching.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing.\nRecommended: '6h' to '24h' depending on library size.\nExample: '12h' for twice-daily author-based search" toml:"interval_indexer_rss_authors"`
	// IntervalIndexerRssAuthorsUpgrade is the interval for author-based upgrade searches (audiobooks/books)
	IntervalIndexerRssAuthorsUpgrade string `comment:"Time interval between RSS searches for book/audiobook upgrades by author.\nSearches by author name to find quality upgrades" displayname:"Author RSS Upgrade Interval" longcomment:"Time interval between RSS searches for book/audiobook upgrades by author.\nSearches by author name to find quality upgrades for existing titles.\nReduces search volume compared to per-title searching.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing.\nRecommended: '12h' to '48h' depending on upgrade priority.\nExample: '24h' for daily author-based upgrade search" toml:"interval_indexer_rss_authors_upgrade"`
	// CronIndexerRssAuthors is the cron schedule for author-based missing searches (audiobooks/books)
	CronIndexerRssAuthors string `comment:"Cron schedule for author-based missing item searches (alternative to interval).\nUse cron format for precise timing" displayname:"Author RSS Cron Schedule" longcomment:"Cron schedule for author-based missing item searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 8,20 * * *': Daily at 8 AM and 8 PM\nUseful for avoiding peak indexer usage periods.\nExample: '0 */8 * * *' for every 8 hours author search" toml:"cron_indexer_rss_authors"`
	// CronIndexerRssAuthorsUpgrade is the cron schedule for author-based upgrade searches (audiobooks/books)
	CronIndexerRssAuthorsUpgrade string `comment:"Cron schedule for author-based item upgrade searches (alternative to interval).\nUse cron format for precise timing" displayname:"Author RSS Upgrade Cron Schedule" longcomment:"Cron schedule for author-based item upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 * * *': Daily at 4 AM\n- '0 2 * * 0': Weekly on Sunday at 2 AM\nSchedule during low-usage periods.\nExample: '0 3 * * *' for daily author upgrade search at 3 AM" toml:"cron_indexer_rss_authors_upgrade"`
	// CronImdb is the cron schedule for imdb scans
	CronImdb string `comment:"Cron schedule for IMDB database updates (alternative to interval).\nUse cron format for precise timing control" displayname:"IMDB Update Cron Schedule" longcomment:"Cron schedule for IMDB database updates (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 * * *': Daily at 4 AM\n- '0 2 * * 1': Weekly on Monday at 2 AM\n- '0 3 1 * *': Monthly on first day at 3 AM\nIMDB updates are resource-intensive, best scheduled during low-usage periods.\nAllows coordination with IMDB's data release schedule.\nExample: '0 3 * * *' for daily IMDB updates at 3 AM" toml:"cron_imdb"`
	// CronFeeds is the cron schedule for rss feed scans
	CronFeeds string `comment:"Cron schedule for RSS feed monitoring (alternative to interval).\nUse cron format for precise timing control" displayname:"RSS Feed Cron Schedule" longcomment:"Cron schedule for RSS feed monitoring (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '*/15 * * * *': Every 15 minutes\n- '0,30 * * * *': Every 30 minutes (at 0 and 30)\n- '*/10 * * * *': Every 10 minutes\nRSS feeds update frequently, so shorter intervals are common.\nCron allows avoiding specific times when feeds might be busy.\nExample: '*/20 * * * *' for every 20 minutes RSS monitoring" toml:"cron_feeds"`

	// CronFeedsRefreshSeries is the cron schedule for refreshing series RSS feeds
	CronFeedsRefreshSeries string `comment:"Cron schedule for TV series RSS feed metadata refreshes (alternative to interval).\nUse cron format for precise timing control instead of simple intervals" displayname:"Series Metadata Cron Schedule" longcomment:"Cron schedule for TV series RSS feed metadata refreshes (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */12 * * *': Every 12 hours\n- '0 6,18 * * *': Daily at 6 AM and 6 PM\n- '0 8 * * *': Daily at 8 AM\nSeries metadata changes less frequently than new releases.\nSchedule during periods when metadata sources are most current.\nExample: '0 */12 * * *' for twice-daily series metadata refresh" toml:"cron_feeds_refresh_series"`
	// CronFeedsRefreshMovies is the cron schedule for refreshing movie RSS feeds
	CronFeedsRefreshMovies string `comment:"Cron schedule for movie RSS feed metadata refreshes (alternative to interval).\nUse cron format for precise" displayname:"Movie Metadata Cron Schedule" longcomment:"Cron schedule for movie RSS feed metadata refreshes (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 * * *': Daily at 4 AM\n- '0 2 * * 1,4': Twice weekly on Monday and Thursday at 2 AM\n- '0 6 */2 * *': Every other day at 6 AM\nMovie metadata updates are less frequent than series.\nSchedule when movie databases typically update.\nExample: '0 4 * * *' for daily movie metadata refresh at 4 AM" toml:"cron_feeds_refresh_movies"`
	// CronFeedsRefreshSeriesFull is the cron schedule for full refreshing of series RSS feeds
	CronFeedsRefreshSeriesFull string `comment:"Cron schedule for complete TV series metadata rebuilds (alternative to interval).\nUse cron format for precise" displayname:"Full Series Rebuild Cron Schedule" longcomment:"Cron schedule for complete TV series metadata rebuilds (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 1 * * 0': Weekly on Sunday at 1 AM\n- '0 2 1 * *': Monthly on first day at 2 AM\n- '0 3 */14 * *': Every 14 days at 3 AM\nFull refreshes are resource-intensive and should be infrequent.\nSchedule during lowest usage periods for minimal impact.\nExample: '0 1 * * 0' for weekly full series refresh on Sunday" toml:"cron_feeds_refresh_series_full"`
	// CronFeedsRefreshMoviesFull is the cron schedule for full refreshing of movie RSS feeds
	CronFeedsRefreshMoviesFull string `comment:"Cron schedule for complete movie metadata rebuilds (alternative to interval).\nUse cron format for precise timing" displayname:"Full Movie Rebuild Cron Schedule" longcomment:"Cron schedule for complete movie metadata rebuilds (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 2 * * 0': Weekly on Sunday at 2 AM\n- '0 3 1 * *': Monthly on first day at 3 AM\n- '0 1 1 */3 *': Quarterly on first day at 1 AM\nFull movie refreshes are very resource-intensive.\nSchedule during absolute lowest usage periods.\nExample: '0 2 1 * *' for monthly full movie refresh on first day" toml:"cron_feeds_refresh_movies_full"`
	// CronFeedsRefreshBooks is the cron schedule for metadata refreshes for books
	CronFeedsRefreshBooks string `comment:"Cron schedule for book metadata refreshes (alternative to interval).\nUse cron format for precise timing" displayname:"Books Metadata Refresh Cron Schedule" longcomment:"Cron schedule for book metadata refreshes (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 4 * * *'" toml:"cron_feeds_refresh_books"`
	// CronFeedsRefreshBooksFull is the cron schedule for full metadata refreshes for books
	CronFeedsRefreshBooksFull string `comment:"Cron schedule for complete book metadata rebuilds (alternative to interval).\nUse cron format for precise timing" displayname:"Full Books Metadata Rebuild Cron Schedule" longcomment:"Cron schedule for complete book metadata rebuilds (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 3 * * 0'" toml:"cron_feeds_refresh_books_full"`
	// CronFeedsRefreshAudiobooks is the cron schedule for metadata refreshes for audiobooks
	CronFeedsRefreshAudiobooks string `comment:"Cron schedule for audiobook metadata refreshes (alternative to interval).\nUse cron format for precise timing" displayname:"Audiobooks Metadata Refresh Cron Schedule" longcomment:"Cron schedule for audiobook metadata refreshes (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 4 * * *'" toml:"cron_feeds_refresh_audiobooks"`
	// CronFeedsRefreshAudiobooksFull is the cron schedule for full metadata refreshes for audiobooks
	CronFeedsRefreshAudiobooksFull string `comment:"Cron schedule for complete audiobook metadata rebuilds (alternative to interval).\nUse cron format for precise timing" displayname:"Full Audiobooks Metadata Rebuild Cron Schedule" longcomment:"Cron schedule for complete audiobook metadata rebuilds (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 3 * * 0'" toml:"cron_feeds_refresh_audiobooks_full"`
	// CronFeedsRefreshMusic is the cron schedule for metadata refreshes for music
	CronFeedsRefreshMusic string `comment:"Cron schedule for music (album) metadata refreshes (alternative to interval).\nUse cron format for precise timing" displayname:"Music Metadata Refresh Cron Schedule" longcomment:"Cron schedule for music (album) metadata refreshes (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 4 * * *'" toml:"cron_feeds_refresh_music"`
	// CronFeedsRefreshMusicFull is the cron schedule for full metadata refreshes for music
	CronFeedsRefreshMusicFull string `comment:"Cron schedule for complete music (album) metadata rebuilds (alternative to interval).\nUse cron format for precise timing" displayname:"Full Music Metadata Rebuild Cron Schedule" longcomment:"Cron schedule for complete music (album) metadata rebuilds (alternative to interval).\nRead from the Default scheduler template.\nStandard cron format: 'minute hour day month weekday'\nLeave empty to disable.\nExample: '0 3 * * 0'" toml:"cron_feeds_refresh_music_full"`
	// CronIndexerMissing is the cron schedule for missing media scans
	CronIndexerMissing string `comment:"Cron schedule for incremental missing media searches (alternative to interval).\nUse cron format for precise timing" displayname:"Missing Media Cron Schedule" longcomment:"Cron schedule for incremental missing media searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */2 * * *': Every 2 hours\n- '0 8,14,20 * * *': Three times daily at 8 AM, 2 PM, 8 PM\n- '*/30 * * * *': Every 30 minutes\nAllows scheduling searches during indexer low-traffic periods.\nAvoid peak hours when indexers may be slow or limited.\nExample: '0 */3 * * *' for every 3 hours missing content search" toml:"cron_indexer_missing"`
	// CronIndexerUpgrade is the cron schedule for upgrade media scans
	CronIndexerUpgrade string `comment:"Cron schedule for incremental media quality upgrade searches (alternative to interval).\nUse cron format for precise" displayname:"Quality Upgrade Cron Schedule" longcomment:"Cron schedule for incremental media quality upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 10,22 * * *': Daily at 10 AM and 10 PM\n- '0 14 * * *': Daily at 2 PM\nUpgrade searches are less urgent than missing content searches.\nSchedule during moderate usage periods when indexers are responsive.\nExample: '0 */8 * * *' for every 8 hours upgrade search" toml:"cron_indexer_upgrade"`
	// CronIndexerMissingFull is the cron schedule for full missing media scans
	CronIndexerMissingFull string `comment:"Cron schedule for comprehensive missing media searches (alternative to interval).\nUse cron format for precise timing" displayname:"Full Missing Scan Cron Schedule" longcomment:"Cron schedule for comprehensive missing media searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 2 * * 0': Weekly on Sunday at 2 AM\n- '0 1 1 * *': Monthly on first day at 1 AM\n- '0 3 */7 * *': Every 7 days at 3 AM\nFull missing scans consume massive indexer API calls.\nSchedule very infrequently during absolute lowest usage periods.\nExample: '0 2 * * 0' for weekly comprehensive missing scan on Sunday" toml:"cron_indexer_missing_full"`
	// CronIndexerUpgradeFull is the cron schedule for full upgrade media scans
	CronIndexerUpgradeFull string `comment:"Cron schedule for comprehensive media upgrade searches (alternative to interval).\nUse cron format for precise timing" displayname:"Full Upgrade Scan Cron Schedule" longcomment:"Cron schedule for comprehensive media upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 3 1 * *': Monthly on first day at 3 AM\n- '0 4 1 */3 *': Quarterly on first day at 4 AM\n- '0 2 15 * *': Monthly on 15th day at 2 AM\nFull upgrade scans are extremely resource-intensive.\nShould be very infrequent due to massive API usage.\nExample: '0 3 1 * *' for monthly comprehensive upgrade scan" toml:"cron_indexer_upgrade_full"`
	// CronIndexerMissingTitle is the cron schedule for missing media scans by title
	CronIndexerMissingTitle string `comment:"Cron schedule for incremental title-based missing media searches (alternative to interval).\nUse cron format for precise" displayname:"Title Missing Cron Schedule" longcomment:"Cron schedule for incremental title-based missing media searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 12 * * *': Daily at noon\n- '0 6 * * 1,4': Twice weekly on Monday and Thursday at 6 AM\n- '0 18 */2 * *': Every other day at 6 PM\nTitle searches are less accurate but broader than ID searches.\nSchedule less frequently than ID searches due to accuracy concerns.\nExample: '0 12 * * *' for daily title-based missing search at noon" toml:"cron_indexer_missing_title"`
	// CronIndexerUpgradeTitle is the cron schedule for upgrade media scans by title
	CronIndexerUpgradeTitle string `comment:"Cron schedule for incremental title-based upgrade searches (alternative to interval).\nUse cron format for precise timing" displayname:"Title Upgrade Cron Schedule" longcomment:"Cron schedule for incremental title-based upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 16 * * *': Daily at 4 PM\n- '0 9 * * 2,5': Twice weekly on Tuesday and Friday at 9 AM\n- '0 20 */3 * *': Every 3 days at 8 PM\nTitle-based upgrade searches can be less precise than ID-based searches.\nSchedule infrequently due to potential false positives.\nExample: '0 16 */2 * *' for every other day title-based upgrade search" toml:"cron_indexer_upgrade_title"`

	// CronIndexerMissingFullTitle is the cron schedule for full missing media scans
	CronIndexerMissingFullTitle string `comment:"Cron schedule for comprehensive title-based missing media searches (alternative to interval).\nUse cron format for precise" displayname:"Full Title Missing Cron Schedule" longcomment:"Cron schedule for comprehensive title-based missing media searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 1 * *': Monthly on first day at 4 AM\n- '0 5 1 */3 *': Quarterly on first day at 5 AM\n- '0 3 15 * *': Monthly on 15th day at 3 AM\nFull title scans are very resource-intensive and less accurate than ID scans.\nUse sparingly due to potential false positives and high API usage.\nExample: '0 4 1 * *' for monthly full title-based missing scan" toml:"cron_indexer_missing_full_title"`
	// CronIndexerUpgradeFullTitle is the cron schedule for full upgrade media scans
	CronIndexerUpgradeFullTitle string `comment:"Cron schedule for comprehensive title-based upgrade searches (alternative to interval).\nUse cron format for precise timing" displayname:"Full Title Upgrade Cron Schedule" longcomment:"Cron schedule for comprehensive title-based upgrade searches (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 5 1 */3 *': Quarterly on first day at 5 AM\n- '0 6 1 */6 *': Twice yearly on first day at 6 AM\n- 'disabled': Consider disabling due to high false positive risk\nFull title upgrade scans have high false positive risk and massive API usage.\nShould be very infrequent or disabled entirely.\nExample: '0 5 1 */6 *' for semi-annual full title upgrade scan (or disable)" toml:"cron_indexer_upgrade_full_title"`
	// CronIndexerRss is the cron schedule for rss feed scans
	CronIndexerRss string `comment:"Cron schedule for indexer-specific RSS feed monitoring (alternative to interval).\nUse cron format for precise timing" displayname:"Indexer RSS Cron Schedule" longcomment:"Cron schedule for indexer-specific RSS feed monitoring (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '*/30 * * * *': Every 30 minutes\n- '*/15 * * * *': Every 15 minutes\n- '0,20,40 * * * *': Every 20 minutes (at 0, 20, 40)\nIndexer RSS feeds often update frequently with new releases.\nBalance between catching releases quickly and API rate limits.\nExample: '*/20 * * * *' for every 20 minutes indexer RSS monitoring" toml:"cron_indexer_rss"`
	// CronScanData is the cron schedule for data scans
	CronScanData string `comment:"Cron schedule for filesystem media file scanning (alternative to interval).\nUse cron format for precise timing" displayname:"Filesystem Scan Cron Schedule" longcomment:"Cron schedule for filesystem media file scanning (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 8,20 * * *': Daily at 8 AM and 8 PM\n- '0 12 * * *': Daily at noon\nFilesystem scans maintain synchronization between disk and database.\nSchedule based on how frequently files are added/moved externally.\nExample: '0 */8 * * *' for every 8 hours filesystem scanning" toml:"cron_scan_data"`
	// CronScanDataMissing is the cron schedule for missing data scans
	CronScanDataMissing string `comment:"Cron schedule for missing media file detection scans (alternative to interval).\nUse cron format for precise" displayname:"Missing File Cron Schedule" longcomment:"Cron schedule for missing media file detection scans (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 6 * * *': Daily at 6 AM\n- '0 4 * * 0': Weekly on Sunday at 4 AM\n- '0 5 */2 * *': Every other day at 5 AM\nMissing file detection helps maintain library integrity.\nSchedule during low-usage periods due to intensive I/O operations.\nExample: '0 6 * * *' for daily missing file verification at 6 AM" toml:"cron_scan_data_missing"`
	// CronScanDataFlags is the cron schedule for flagged data scans
	CronScanDataFlags string `comment:"Cron schedule for flagged media file processing (alternative to interval).\nUse cron format for precise timing" displayname:"Flagged File Cron Schedule" longcomment:"Cron schedule for flagged media file processing (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */4 * * *': Every 4 hours\n- '0 9,15,21 * * *': Three times daily at 9 AM, 3 PM, 9 PM\n- '*/45 * * * *': Every 45 minutes\nFlagged files often need prompt attention to resolve issues.\nSchedule frequently enough to handle problems quickly.\nExample: '0 */6 * * *' for every 6 hours flagged file processing" toml:"cron_scan_data_flags"`
	// CronScanDataimport is the cron schedule for data import scans
	CronScanDataimport string `comment:"Cron schedule for media import directory scanning (alternative to interval).\nUse cron format for precise timing" displayname:"Import Directory Cron Schedule" longcomment:"Cron schedule for media import directory scanning (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */8 * * *': Every 8 hours\n- '0 10,22 * * *': Daily at 10 AM and 10 PM\n- '0 14 * * *': Daily at 2 PM\nImport scanning processes external media for library integration.\nFrequency depends on how often new files are added to import paths.\nExample: '0 */12 * * *' for every 12 hours import directory scanning" toml:"cron_scan_data_import"`
	// CronDatabaseBackup is the cron schedule for database backups
	CronDatabaseBackup string `comment:"Cron schedule for automatic database backup operations (alternative to interval).\nUse cron format for precise timing" displayname:"Database Backup Cron Schedule" longcomment:"Cron schedule for automatic database backup operations (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 3 * * *': Daily at 3 AM\n- '0 2 * * 0': Weekly on Sunday at 2 AM\n- '0 1 1 * *': Monthly on first day at 1 AM\nDatabase backups temporarily lock database during operation.\nSchedule during absolute lowest system usage periods.\nExample: '0 3 * * *' for daily database backup at 3 AM" toml:"cron_database_backup"`
	// CronDatabaseCheck is the cron schedule for database checks
	CronDatabaseCheck string `comment:"Cron schedule for database integrity and consistency checks (alternative to interval).\nUse cron format for precise" displayname:"Database Check Cron Schedule" longcomment:"Cron schedule for database integrity and consistency checks (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 4 * * 0': Weekly on Sunday at 4 AM\n- '0 5 1 * *': Monthly on first day at 5 AM\n- '0 6 1 */3 *': Quarterly on first day at 6 AM\nDatabase checks are resource-intensive and can slow operations.\nSchedule during lowest usage periods for minimal impact.\nExample: '0 4 * * 0' for weekly database integrity check on Sunday" toml:"cron_database_check"`

	// IntervalCacheRefresh is the interval for cache refreshes
	IntervalCacheRefresh string `comment:"Time interval between automatic cache refresh operations.\nControls how often database caches are fully refreshed" displayname:"Cache Refresh Interval" longcomment:"Time interval between automatic cache refresh operations.\nControls how often database caches are fully refreshed to ensure data consistency.\nCache refreshes rebuild in-memory data from the database to prevent stale data.\nSupports Go duration format: '1h', '6h', '12h', '24h', '2d'\nAlso supports cron format for specific timing\nFrequent refreshes keep data current but increase system load.\nBalance between data freshness and performance impact.\nRecommended: '6h' for regular cache refresh, '24h' for light usage\nExample: '6h' for every 6 hours cache refresh" toml:"interval_cache_refresh"`

	// IntervalDownloadCheck is the interval for checking the state of sent downloads
	IntervalDownloadCheck string `comment:"Time interval between checks of the downloads sent to download clients.\nEmpty with an empty cron uses 2m; off switches it off" displayname:"Download Check Interval" longcomment:"Time interval between checks of the downloads sent to download clients.\nEach check asks every client with open downloads for their state and progress,\nmarks failed ones and resets the item's last scan so it is searched again.\nEmpty (with an empty cron) uses the default of 2m. 'off' switches the job off.\nExample: '2m'" toml:"interval_download_check"`

	// CronDownloadCheck is the cron schedule for checking the state of sent downloads
	CronDownloadCheck string `comment:"Cron schedule for download state checks (alternative to interval).\nUse cron format for precise timing" displayname:"Download Check Cron Schedule" longcomment:"Cron schedule for download state checks (alternative to interval).\nUse cron format for precise timing.\nExample: '*/2 * * * *'" toml:"cron_download_check"`

	// IntervalMovieCollections is the interval for adding new movies of monitored collections
	IntervalMovieCollections string `comment:"Time interval between checks of the monitored TMDB collections for new movies.\nEmpty with an empty cron uses 1d; off switches it off" displayname:"Movie Collections Check Interval" longcomment:"Time interval between checks of the monitored TMDB collections (Library movie dialog:\n'Add new movies automatically') for new movies, which are added to the collection's list.\nEmpty (with an empty cron) uses the default of 1d. 'off' switches the job off.\nExample: '1d'" toml:"interval_movie_collections"`

	// CronMovieCollections is the cron schedule for the monitored collections check
	CronMovieCollections string `comment:"Cron schedule for the monitored TMDB collections check (alternative to interval)" displayname:"Movie Collections Check Cron Schedule" longcomment:"Cron schedule for the monitored TMDB collections check (alternative to interval).\nExample: '0 5 * * *' for daily at 5 AM" toml:"cron_movie_collections"`

	// IntervalFileCacheCleanup is the interval for removing orphaned cached files
	IntervalFileCacheCleanup string `comment:"Time interval between cleanups of the cover and subtitle cache.\nEmpty with an empty cron uses 1d; off switches it off" displayname:"File Cache Cleanup Interval" longcomment:"Time interval between cleanups of the cover and subtitle cache.\nRemoves cached covers and episode thumbnails of entries no list has any more,\nand converted subtitles of files that were removed or replaced.\nEverything removed is rebuilt when it is needed again.\nEmpty (with an empty cron) uses the default of 1d. 'off' switches the job off.\nExample: '1d'" toml:"interval_file_cache_cleanup"`

	// CronFileCacheCleanup is the cron schedule for removing orphaned cached files
	CronFileCacheCleanup string `comment:"Cron schedule for cleanups of the cover and subtitle cache (alternative to interval).\nUse cron format for precise timing" displayname:"File Cache Cleanup Cron Schedule" longcomment:"Cron schedule for cleanups of the cover and subtitle cache (alternative to interval).\nUse cron format for precise timing.\nExample: '0 4 * * *' for daily at 4 AM" toml:"cron_file_cache_cleanup"`

	// IntervalWatchedSync is the interval of the Sync Watched State job
	IntervalWatchedSync string `comment:"Time interval of the watched state sync with Plex, Jellyfin, Emby and Trakt.\nEmpty with an empty cron uses 6h; off switches it off" displayname:"Sync Watched State Interval" longcomment:"Time interval of the scheduled job Sync Watched State: the watched state sync with Plex, Jellyfin, Emby and Trakt.\nRuns only while watched_sync_user is set.\nEmpty (with an empty cron) uses the default of 6h; 'off' switches the job off.\nExample: '6h'" toml:"interval_watched_sync"`

	// CronWatchedSync is the cron schedule of the Sync Watched State job
	CronWatchedSync string `comment:"Cron schedule of the watched state sync with Plex, Jellyfin, Emby and Trakt (alternative to interval)" displayname:"Sync Watched State Cron Schedule" longcomment:"Cron schedule of the scheduled job Sync Watched State (alternative to interval).\nExample: '0 */6 * * *' for every 6 hours" toml:"cron_watched_sync"`

	// IntervalStorageCheck is the interval of the Check Storage job
	IntervalStorageCheck string `comment:"Time interval of the free space and reachability check of the library and import folders.\nEmpty with an empty cron uses 6h; off switches it off" displayname:"Check Storage Interval" longcomment:"Time interval of the scheduled job Check Storage: the free space and reachability check of the library and import folders.\nThe admins get the Storage alert notification when a folder runs low or can't be reached (storage_low_space_percent, storage_critical_space_percent).\nEmpty (with an empty cron) uses the default of 6h; 'off' switches the job off.\nExample: '6h'" toml:"interval_storage_check"`

	// CronStorageCheck is the cron schedule of the Check Storage job
	CronStorageCheck string `comment:"Cron schedule of the free space and reachability check of the library and import folders (alternative to interval)" displayname:"Check Storage Cron Schedule" longcomment:"Cron schedule of the scheduled job Check Storage (alternative to interval).\nExample: '0 */6 * * *' for every 6 hours" toml:"cron_storage_check"`

	// IntervalPhotoScan is the interval of the Scan Photos job
	IntervalPhotoScan string `comment:"Time interval of the scans of the [[media.pictures]] folders for new and changed pictures.\nEmpty with an empty cron uses 12h; off switches it off" displayname:"Scan Photos Interval" longcomment:"Time interval of the scheduled job Scan Photos: the scans of the [[media.pictures]] folders for new and changed pictures.\nRuns only with pictures groups. A scan only reads files that are new or changed since the last one; the Photos page also has a button to scan now.\nEmpty (with an empty cron) uses the default of 12h; 'off' switches the job off.\nExample: '12h'" toml:"interval_photo_scan"`

	// CronPhotoScan is the cron schedule of the Scan Photos job
	CronPhotoScan string `comment:"Cron schedule of the scans of the [[media.pictures]] folders for new and changed pictures (alternative to interval)" displayname:"Scan Photos Cron Schedule" longcomment:"Cron schedule of the scheduled job Scan Photos (alternative to interval).\nExample: '0 3 * * *' for daily at 3 AM" toml:"cron_photo_scan"`

	// IntervalGameScan is the interval of the Scan Games job
	IntervalGameScan string `comment:"Time interval of the scans of the [[media.games]] folders for new and removed games.\nEmpty with an empty cron uses 12h; off switches it off" displayname:"Scan Games Interval" longcomment:"Time interval of the scheduled job Scan Games: the scans of the [[media.games]] folders for new and removed games.\nRuns only with games groups. The Games page also has a button to scan now.\nEmpty (with an empty cron) uses the default of 12h; 'off' switches the job off.\nExample: '12h'" toml:"interval_game_scan"`

	// CronGameScan is the cron schedule of the Scan Games job
	CronGameScan string `comment:"Cron schedule of the scans of the [[media.games]] folders for new and removed games (alternative to interval)" displayname:"Scan Games Cron Schedule" longcomment:"Cron schedule of the scheduled job Scan Games (alternative to interval).\nExample: '0 3 * * *' for daily at 3 AM" toml:"cron_game_scan"`

	// IntervalAgeRatings is the interval of the Fill Age Ratings job
	IntervalAgeRatings string `comment:"Time interval of filling in missing age ratings from TMDB.\nEmpty with an empty cron uses 6h; off switches it off" displayname:"Fill Age Ratings Interval" longcomment:"Time interval of the scheduled job Fill Age Ratings: filling in missing age ratings from TMDB.\nRuns only with themoviedb_apikey.\nEmpty (with an empty cron) uses the default of 6h; 'off' switches the job off.\nExample: '6h'" toml:"interval_age_ratings"`

	// CronAgeRatings is the cron schedule of the Fill Age Ratings job
	CronAgeRatings string `comment:"Cron schedule of filling in missing age ratings from TMDB (alternative to interval)" displayname:"Fill Age Ratings Cron Schedule" longcomment:"Cron schedule of the scheduled job Fill Age Ratings (alternative to interval).\nExample: '0 */6 * * *' for every 6 hours" toml:"cron_age_ratings"`

	// IntervalGameDownloads is the interval of the Games: Downloads and Covers job
	IntervalGameDownloads string `comment:"Time interval of the check of game downloads and missing game covers.\nEmpty with an empty cron uses 30m; off switches it off" displayname:"Games: Downloads and Covers Interval" longcomment:"Time interval of the scheduled job Games: Downloads and Covers: the check of game downloads and missing game covers.\nRuns only with games groups.\nEmpty (with an empty cron) uses the default of 30m; 'off' switches the job off.\nExample: '30m'" toml:"interval_game_downloads"`

	// CronGameDownloads is the cron schedule of the Games: Downloads and Covers job
	CronGameDownloads string `comment:"Cron schedule of the check of game downloads and missing game covers (alternative to interval)" displayname:"Games: Downloads and Covers Cron Schedule" longcomment:"Cron schedule of the scheduled job Games: Downloads and Covers (alternative to interval).\nExample: '*/30 * * * *' for every 30 minutes" toml:"cron_game_downloads"`

	// IntervalPrecache is the interval of the Precache Media Files job
	IntervalPrecache string `comment:"Time interval of precaching the media files of groups with precache set.\nEmpty with an empty cron uses 30m; off switches it off" displayname:"Precache Media Files Interval" longcomment:"Time interval of the scheduled job Precache Media Files: precaching the media files of groups with precache set.\nRuns only while a group has precache set.\nEmpty (with an empty cron) uses the default of 30m; 'off' switches the job off.\nExample: '30m'" toml:"interval_precache"`

	// CronPrecache is the cron schedule of the Precache Media Files job
	CronPrecache string `comment:"Cron schedule of precaching the media files of groups with precache set (alternative to interval)" displayname:"Precache Media Files Cron Schedule" longcomment:"Cron schedule of the scheduled job Precache Media Files (alternative to interval).\nExample: '*/30 * * * *' for every 30 minutes" toml:"cron_precache"`

	// IntervalExports is the interval of the Run Exports job
	IntervalExports string `comment:"Time interval of the check for [[export]] entries whose interval is over.\nEmpty with an empty cron uses 15m; off switches it off" displayname:"Run Exports Interval" longcomment:"Time interval of the scheduled job Run Exports: the check for [[export]] entries whose interval is over.\nRuns only while an enabled export has an interval; each export still runs at its own interval.\nEmpty (with an empty cron) uses the default of 15m; 'off' switches the job off.\nExample: '15m'" toml:"interval_exports"`

	// CronExports is the cron schedule of the Run Exports job
	CronExports string `comment:"Cron schedule of the check for [[export]] entries whose interval is over (alternative to interval)" displayname:"Run Exports Cron Schedule" longcomment:"Cron schedule of the scheduled job Run Exports (alternative to interval).\nExample: '*/15 * * * *' for every 15 minutes" toml:"cron_exports"`

	// IntervalBackups is the interval of the Run Backups job
	IntervalBackups string `comment:"Time interval of copying new files to the [[backup]] targets.\nEmpty with an empty cron uses 1h; off switches it off" displayname:"Run Backups Interval" longcomment:"Time interval of the scheduled job Run Backups: copying new files to the [[backup]] targets.\nRuns only while a backup target is enabled.\nEmpty (with an empty cron) uses the default of 1h; 'off' switches the job off.\nExample: '1h'" toml:"interval_backups"`

	// CronBackups is the cron schedule of the Run Backups job
	CronBackups string `comment:"Cron schedule of copying new files to the [[backup]] targets (alternative to interval)" displayname:"Run Backups Cron Schedule" longcomment:"Cron schedule of the scheduled job Run Backups (alternative to interval).\nExample: '0 * * * *' for hourly" toml:"cron_backups"`

	// IntervalSuggestions is the interval of the Find Suggestions job
	IntervalSuggestions string `comment:"Time interval of finding suggestions (suggestions_enabled).\nEmpty with an empty cron uses 1d; off switches it off" displayname:"Find Suggestions Interval" longcomment:"Time interval of the scheduled job Find Suggestions: finding suggestions (suggestions_enabled).\nRuns only with suggestions_enabled.\nEmpty (with an empty cron) uses the default of 1d; 'off' switches the job off.\nExample: '1d'" toml:"interval_suggestions"`

	// CronSuggestions is the cron schedule of the Find Suggestions job
	CronSuggestions string `comment:"Cron schedule of finding suggestions (suggestions_enabled) (alternative to interval)" displayname:"Find Suggestions Cron Schedule" longcomment:"Cron schedule of the scheduled job Find Suggestions (alternative to interval).\nExample: '0 4 * * *' for daily at 4 AM" toml:"cron_suggestions"`

	// IntervalMusicAnalysis is the interval of the Analyze Music job
	IntervalMusicAnalysis string `comment:"Time interval of analysing new songs (music_analysis).\nEmpty with an empty cron uses 30m; off switches it off" displayname:"Analyze Music Interval" longcomment:"Time interval of the scheduled job Analyze Music: analysing how the songs sound (music_analysis).\nRuns only with music_analysis. A run works for up to 29 minutes (beside the other jobs), the next one goes on with the rest.\nEmpty (with an empty cron) uses the default of 30m; 'off' switches the job off.\nExample: '30m'" toml:"interval_music_analysis"`

	// CronMusicAnalysis is the cron schedule of the Analyze Music job
	CronMusicAnalysis string `comment:"Cron schedule of analysing new songs (music_analysis) (alternative to interval)" displayname:"Analyze Music Cron Schedule" longcomment:"Cron schedule of the scheduled job Analyze Music (alternative to interval).\nExample: '*/30 0-6 * * *' for only at night" toml:"cron_music_analysis"`

	// CronCacheRefresh is the cron schedule for cache refreshes
	CronCacheRefresh string `comment:"Cron schedule for automatic cache refresh operations (alternative to interval).\nUse cron format for precise timing" displayname:"Cache Refresh Cron Schedule" longcomment:"Cron schedule for automatic cache refresh operations (alternative to interval).\nUse cron format for precise timing control instead of simple intervals.\nStandard cron format: 'minute hour day month weekday'\nCommon examples:\n- '0 */6 * * *': Every 6 hours\n- '0 2,8,14,20 * * *': 4 times daily at 2 AM, 8 AM, 2 PM, 8 PM\n- '0 3 * * *': Daily at 3 AM\nCache refreshes rebuild in-memory data from database for consistency.\nSchedule during lower usage periods to minimize performance impact.\nExample: '0 */6 * * *' for every 6 hours cache refresh" toml:"cron_cache_refresh"`
}

// Conf is a struct that contains a Name string field and a Data any field.
type Conf struct {
	// Name is a string field
	Name string
	// Data is an any field that can hold any type
	Data any
}

// TitleRegionAllowed reports whether alternate titles of the region (IMDb
// or Trakt country code) are wanted: metadata_title_languages lists it, or
// is empty. UK stands for GB, which IMDb and Trakt write.
func (cfgp *MediaTypeConfig) TitleRegionAllowed(region string) bool {
	if cfgp.MetadataTitleLanguagesLen == 0 {
		return true
	}

	items := cfgp.MetadataTitleLanguages
	for itemIndex := range items {
		l := items[itemIndex]
		if strings.EqualFold(l, region) ||
			(strings.EqualFold(l, "UK") && strings.EqualFold(region, "GB")) {
			return true
		}
	}

	return false
}

// GetMediaListsEntryListID returns the index position of the list with the given
// name in the MediaTypeConfig. Returns -1 if no match is found.
func (cfgp *MediaTypeConfig) GetMediaListsEntryListID(listname string) int {
	if listname == "" {
		return -1
	}

	if cfgp == nil {
		logger.Logtype("error", 0).Msg("the config couldnt be found")

		return -1
	}

	k, ok := cfgp.ListsMapIdx[listname]
	if ok {
		return k
	}

	for listIndex := range cfgp.Lists {
		if cfgp.Lists[listIndex].Name == listname ||
			strings.EqualFold(cfgp.Lists[listIndex].Name, listname) {
			return listIndex
		}
	}

	return -1
}

// GetMediaQualityConfigStr returns the QualityConfig from cfgp for the
// media with the given ID. It first checks if there is a quality profile
// set for that media in the database. If not, it returns the default
// QualityConfig from cfgp.
func (cfgp *MediaTypeConfig) GetMediaQualityConfigStr(str string) *QualityConfig {
	if cfgp == nil {
		return nil
	}

	return GetSettingsQuality(str)
}

// GetTmdbPages returns how many TMDB result pages to request, defaulting to a
// single page when unset so an existing config keeps its current behaviour.
func (l *ListsConfig) GetTmdbPages() int {
	if l == nil || l.TmdbPages < 1 {
		return 1
	}

	return l.TmdbPages
}

// Getlistnamefilterignore returns a SQL WHERE clause to filter movies
// by list name ignore lists. If the list has ignore lists configured,
// it will generate a clause to exclude movies in those lists.
// Otherwise returns empty string.
func (list *MediaListsConfig) Getlistnamefilterignore() string {
	if list.IgnoreMapListsLen >= 1 {
		return logger.JoinStrings("listname in (?", list.IgnoreMapListsQu, ") and ")
	}

	return ""
}

// QualityIndexerByQualityAndTemplate returns the CategoriesIndexer string for the indexer
// in the given QualityConfig that matches the given IndexersConfig by name.
// Returns empty string if no match is found.
func (quality *QualityConfig) QualityIndexerByQualityAndTemplate(ind *IndexersConfig) int {
	if ind == nil {
		return -1
	}

	for indexerIndex := range quality.Indexer {
		if quality.Indexer[indexerIndex].TemplateIndexer == ind.Name ||
			strings.EqualFold(quality.Indexer[indexerIndex].TemplateIndexer, ind.Name) {
			return indexerIndex
		}
	}

	return -1
}

// QualityIndexerByQualityAndTemplateCheckRegex returns the RegexConfig for the indexer
// in the given QualityConfig that matches the given IndexersConfig by name.
// Returns nil if no match is found.
func (quality *QualityConfig) QualityIndexerByQualityAndTemplateCheckRegex(
	ind *IndexersConfig,
) *RegexConfig {
	if ind == nil {
		return nil
	}

	for indexerIndex := range quality.Indexer {
		if quality.Indexer[indexerIndex].TemplateIndexer == ind.Name ||
			strings.EqualFold(quality.Indexer[indexerIndex].TemplateIndexer, ind.Name) {
			return quality.Indexer[indexerIndex].CfgRegex
		}
	}

	return nil
}

// QualityIndexerByQualityAndTemplateCheckTitle checks if the HistoryCheckTitle field of the
// IndexersConfig that matches the given IndexersConfig by name is true. If no match is found,
// it returns false.
func (quality *QualityConfig) QualityIndexerByQualityAndTemplateCheckTitle(
	ind *IndexersConfig,
) bool {
	if ind == nil {
		return false
	}

	for indexerIndex := range quality.Indexer {
		if quality.Indexer[indexerIndex].TemplateIndexer == ind.Name ||
			strings.EqualFold(quality.Indexer[indexerIndex].TemplateIndexer, ind.Name) {
			return quality.Indexer[indexerIndex].HistoryCheckTitle
		}
	}

	return false
}

// QualityIndexerByQualityAndTemplateSkipEmpty checks if the SkipEmptySize field of the
// IndexersConfig that matches the given IndexersConfig by name is true. If no match is found,
// it returns false.
func (quality *QualityConfig) QualityIndexerByQualityAndTemplateSkipEmpty(
	ind *IndexersConfig,
) bool {
	if ind == nil {
		return false
	}

	for indexerIndex := range quality.Indexer {
		if quality.Indexer[indexerIndex].TemplateIndexer == ind.Name ||
			strings.EqualFold(quality.Indexer[indexerIndex].TemplateIndexer, ind.Name) {
			return quality.Indexer[indexerIndex].SkipEmptySize
		}
	}

	return false
}

// Getlistbyindexer returns the ListsConfig for the list matching the
// given IndexersConfig name. Returns nil if no match is found.
func (ind *IndexersConfig) Getlistbyindexer() *ListsConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	for _, listcfg := range currentSnapshot.List {
		if listcfg.Name == ind.Name || strings.EqualFold(listcfg.Name, ind.Name) {
			return listcfg
		}
	}

	return nil
}

// BackupTargetConfig is a backup target ([[backup]]): new files of media groups
// are copied with rclone to a remote, and optionally removed locally later.
type BackupTargetConfig struct {
	// Name is the target's name.
	Name string `comment:"Name of the backup target" displayname:"Name" longcomment:"Name of the backup target, shown on the Backups page.\nRenamed on the Backup configuration page, its records move along; renamed in config.toml, the target starts anew." toml:"name"`

	// Enabled switches the target on.
	Enabled bool `comment:"Copy files to this target" displayname:"Enabled" longcomment:"Only enabled targets copy and remove files.\nDefault: false" toml:"enabled"`

	// Remote is the rclone destination.
	Remote string `comment:"rclone destination: a remote of the rclone config file and a path, e.g. 'mys3:media-backup' or 'gdrive:Backup/Media'" displayname:"Remote" longcomment:"Where the files go, as rclone writes it: '<remote>:<path>' with a remote of rclone_config, or an rclone connection string like ':sftp,host=nas.local,user=me:/backup'.\nBelow it every media group gets a folder (its name, e.g. movie_EN) with the files' paths below the group's library folder.\nExample: 'b2:my-bucket/media'" toml:"remote"`

	// MediaGroups are the groups whose files are copied.
	MediaGroups []string `comment:"Media groups whose files are copied (e.g. movie_EN, serie_DE, music_Music)" displayname:"Media Groups" longcomment:"The files of these groups' library folders (data) are copied: movies, episodes, music and audiobook tracks, books and comics, each with its files of the same name (subtitles, .nfo).\nExample: ['movie_EN', 'serie_EN']" toml:"media_groups"`

	// CopyAfterDays waits before a new file is copied.
	CopyAfterDays int `comment:"Days after a file was added to the library before it is copied.\n0: at the next run (hourly)" displayname:"Copy After Days" longcomment:"A file is copied this many days after it was added to the library, e.g. to wait until an upgrade replaced it.\n0: at the next run of 'Run Backups' (every hour).\nDefault: 0" toml:"copy_after_days"`

	// RemoveLocal removes the local file after the copy.
	RemoveLocal bool `comment:"Delete the local file after it was copied (after remove_local_after_days)" displayname:"Remove Local Files" longcomment:"After the copy (and remove_local_after_days), the remote file is checked (it exists with the same size), then the local file and its files of the same name are deleted.\nThe item stays in the database marked 'don't search' and 'don't upgrade', so it isn't downloaded again; the Library shows it without a file. The Backups page lists where each file went.\nDefault: false" toml:"remove_local"`

	// RemoveLocalAfterDays waits before the local file is removed.
	RemoveLocalAfterDays int `comment:"Days after the copy before the local file is deleted (with remove_local).\n0: right after the copy" displayname:"Remove After Days" longcomment:"With remove_local: the local file is deleted this many days after it was copied.\n0: in the same run as the copy.\nDefault: 0" toml:"remove_local_after_days"`

	// BackupExisting also copies files that were in the library before.
	BackupExisting bool `comment:"Also copy the files that were in the library before the target was set up" displayname:"Copy Existing Files" longcomment:"Off: only files added after the target's first run are copied.\nOn: every file of the groups (at most 500 new ones are queued per run, so a big library takes a while).\nDefault: false" toml:"backup_existing"`

	// BwLimit limits the bandwidth.
	BwLimit string `comment:"Bandwidth limit of the uploads as rclone takes it, e.g. '10M' (10 MiB/s) or '08:00,2M 23:00,off'.\nEmpty: no limit" displayname:"Bandwidth Limit" longcomment:"Passed to rclone as --bwlimit: a rate (10M = 10 MiB/s) or a timetable ('08:00,2M 23:00,off').\nDefault: empty (no limit)" toml:"bwlimit"`
}

// SiteConfig is an external site ([[sites]]) searched and downloaded
// from with yt-dlp.
type SiteConfig struct {
	// Name identifies the site.
	Name string `comment:"Unique name of the site." displayname:"Name" longcomment:"Unique name of the site, shown in the site list of External Sites." toml:"name"`

	// SearchURL is what yt-dlp gets for a search, with {query}.
	SearchURL string `comment:"Search for yt-dlp, {query} is the search text: 'ytsearch20:{query}' = YouTube, 20 results; 'scsearch20:{query}' = SoundCloud; or a search page URL" displayname:"Search URL" longcomment:"What yt-dlp lists for a search; {query} becomes the search text (URL-encoded in a URL).\nA prefix names the site and the number of results: 'ytsearch20:{query}' searches YouTube and lists 20 results ('ytsearch:' only 1, 'ytsearchall:' everything).\nPrefixes: ytsearch (YouTube), scsearch (SoundCloud), gvsearch (Google Video), yvsearch (Yahoo Video), bilisearch (Bilibili), nicosearch (Niconico), rkfnsearch (Rokfin), prxstories / prxseries (PRX).\nSearch pages: 'https://www.youtube.com/results?search_query={query}', 'https://music.youtube.com/search?q={query}', 'https://www.dailymotion.com/search/{query}/videos'.\nThe list under the sites has the details.\nNot used with metadata." toml:"search_url"`

	// Metadata searches a music catalog instead of the site.
	Metadata string `comment:"Search a music catalog instead: itunes, deezer or spotify (audio then from audio_search). Empty: the site" displayname:"Metadata Catalog" longcomment:"Search a music catalog for tracks instead of a site: 'itunes', 'deezer' (both without keys) or 'spotify' (spotify_client_id and spotify_client_secret in [general]).\nThe catalog gives the title, artist, album, year and cover; the audio is searched with audio_search and tagged with them.\nOnly for media_type music.\nDefault: empty (search the site)" toml:"metadata"`

	// AudioSearch finds the audio of a catalog track.
	AudioSearch string `comment:"Where the audio of a catalog track comes from: {artist}, {title}, {album}. Default: 'ytsearch1:{artist} - {title} audio'" displayname:"Audio Search" longcomment:"What yt-dlp downloads for a track from the catalog; {artist}, {title} and {album} are filled in. The first result is taken.\nDefault: 'ytsearch1:{artist} - {title} audio'" toml:"audio_search"`

	// MediaType is the kind of media the site gives.
	MediaType string `comment:"movie, series, music or audiobook: video or audio download" displayname:"Media Type" longcomment:"What the downloads are: movie or series (video), music or audiobook (audio only).\nDefault: movie" toml:"media_type"`

	// MediaGroup is the group whose import folder gets the downloads.
	MediaGroup string `comment:"Media group of that type whose first import folder (data_import) gets the downloads" displayname:"Media Group" longcomment:"Name of a media group of the media type (e.g. 'EN' for movie_EN). Downloads go to its first import folder (data_import) and are then imported by its structure job.\nRequired." toml:"media_group"`

	// MaxResolution caps the video height.
	MaxResolution int `comment:"Highest video resolution to download (height: 2160, 1440, 1080, 720, 480). 0: the best there is" displayname:"Max Resolution" longcomment:"Videos are downloaded in the best resolution up to this height; a video only offered in higher ones comes in its lowest.\nmovie and series.\nDefault: 0 (the best there is)" toml:"max_resolution"`

	// VideoCodec is the preferred video codec.
	VideoCodec string `comment:"Preferred video codec: h264 (plays everywhere), h265, vp9 or av1. Empty: the best the site has" displayname:"Video Codec" longcomment:"Video codec to prefer when the site offers several: h264 plays on every device and TV, h265 and vp9 are smaller at the same quality, av1 is smallest but needs newer devices. A video without it comes in the next one.\nmovie and series.\nDefault: empty (the best the site has, often vp9 or av1)" toml:"video_codec"`

	// AudioCodec is the preferred audio codec of videos.
	AudioCodec string `comment:"Preferred audio codec of videos: aac or opus. Empty: the best the site has" displayname:"Audio Codec" longcomment:"Audio codec to prefer for the sound of videos: aac plays everywhere (needed by many TVs in mp4), opus is better at the same size.\nmovie and series.\nDefault: empty (the best the site has)" toml:"audio_codec"`

	// Container is the video file type.
	Container string `comment:"File type of videos: mkv or mp4. Default: mkv" displayname:"Video File Type" longcomment:"File type the video and its sound and subtitles are put together in: mkv takes every codec and subtitle, mp4 plays on more devices (with h264 and aac best; subtitles become mov_text).\nmovie and series.\nDefault: mkv" toml:"container"`

	// AudioTracks chooses the sound tracks of videos.
	AudioTracks string `comment:"Sound tracks of videos: empty = the main track, language = the first of audio_languages the video has, languages = each of audio_languages the video has" displayname:"Audio Tracks" longcomment:"Which sound tracks of a video with several (e.g. YouTube's dubbed tracks) are downloaded:\n- empty: the main track (its language is marked unknown, the import's language check decides)\n- language: the first of audio_languages the video has, else the main track\n- languages: a track of each of audio_languages the video has (up to 4 languages), else the main track\nmovie and series.\nDefault: empty" toml:"audio_tracks"`

	// AudioLanguages are the wanted sound track languages.
	AudioLanguages []string `comment:"Languages (ISO 639-1, e.g. 'de', 'en') of audio_tracks language or languages, the first one first" displayname:"Audio Languages" longcomment:"The languages audio_tracks looks for, in this order: language downloads the first the video has, languages each it has (the first 4 of the list).\nExample: ['de', 'en']" toml:"audio_languages"`

	// Subtitles chooses the subtitles put into videos.
	Subtitles string `comment:"Subtitles put into videos: empty = all, languages = those of subtitle_languages, none" displayname:"Subtitles" longcomment:"Which subtitles of the site are put into the video file:\n- empty: all of them\n- languages: those of subtitle_languages\n- none: no subtitles\nmovie and series.\nDefault: empty (all)" toml:"subtitles"`

	// SubtitleLanguages are the wanted subtitle languages.
	SubtitleLanguages []string `comment:"Subtitle languages (ISO 639-1) of subtitles = languages" displayname:"Subtitle Languages" longcomment:"The subtitle languages subtitles = languages takes, e.g. ['de', 'en'].\nA language also takes its regional ones (en: en-US, en-GB)." toml:"subtitle_languages"`

	// AutoSubtitles adds the site's generated subtitles.
	AutoSubtitles bool `comment:"Also take the site's generated subtitles (YouTube's automatic captions) when there are no real ones" displayname:"Generated Subtitles" longcomment:"Also takes the subtitles the site makes itself (YouTube: automatic captions and their translations) for the languages without real ones.\nWith subtitles = all that can be over 100 languages: use it with subtitles = languages.\nDefault: false" toml:"auto_subtitles"`

	// AudioFormat is the audio file type of music and audiobooks.
	AudioFormat string `comment:"Audio file type of music and audiobooks: m4a, mp3, opus, flac, alac, wav, aac, vorbis or best. Default: m4a" displayname:"Audio File Type" longcomment:"File type yt-dlp extracts music and audiobooks to (-x --audio-format): m4a (AAC, usually without re-encoding from YouTube), mp3, opus, flac, alac or wav (lossless containers: the sound stays as lossy as the site sends it), aac, vorbis, or best (as the site sends it).\nDefault: m4a" toml:"audio_format"`

	// AudioQuality is the bitrate of converted audio.
	AudioQuality string `comment:"Bitrate of audio that is converted (mp3, opus, aac, vorbis): 320K, 256K, 192K, 128K or best. Empty: yt-dlp's default" displayname:"Audio Quality" longcomment:"Bitrate yt-dlp converts music and audiobooks to (--audio-quality) when the file type needs a conversion; best is the highest variable quality.\nDefault: empty (yt-dlp's default, 5 = medium variable quality)" toml:"audio_quality"`

	// CookiesFile is a cookies.txt for sites that need a login.
	CookiesFile string `comment:"cookies.txt (Netscape format) of a logged-in browser, for sites or videos that need a login or an age check" displayname:"Cookies File" longcomment:"A cookies.txt file in Netscape format, exported from a browser that is logged in to the site (e.g. with the extension 'Get cookies.txt LOCALLY'); yt-dlp then searches and downloads as that account (--cookies). Needed for age-restricted, members-only or private videos.\nThe file must be readable by the program (in Docker: a path inside the container, e.g. /config/cookies.txt). yt-dlp writes renewed cookies back into it.\nDefault: empty" toml:"cookies_file"`

	// Username logs in to the site.
	Username string `comment:"Login name for sites yt-dlp logs in to itself (not YouTube: use a cookies file there)" displayname:"Username" longcomment:"Account name for the sites whose login yt-dlp knows (--username), e.g. Vimeo or Niconico. YouTube and most big sites don't allow that anymore: use cookies_file there.\nDefault: empty" toml:"username"`

	// Password is the password of Username.
	Password string `comment:"Password of username" displayname:"Password" longcomment:"Password of the account in username (--password).\nDefault: empty" toml:"password"`

	// Format is yt-dlp's -f.
	Format string `comment:"Advanced: yt-dlp format selection (-f), replaces what the settings above choose. Empty: chosen by them" displayname:"Format (advanced)" longcomment:"yt-dlp format selection, passed as -f instead of the one the settings above build (max_resolution, video_codec, audio_codec and container still sort the choice). Examples: 'bv*[height<=1080]+ba/b[height<=1080]', 'bestaudio[ext=m4a]/bestaudio'.\nDefault: empty (built from the settings above)" toml:"format"`

	// Args are more yt-dlp arguments.
	Args []string `comment:"Advanced: more yt-dlp arguments, one per entry, e.g. ['--limit-rate', '5M']" displayname:"Extra Arguments (advanced)" longcomment:"More arguments for yt-dlp, one per entry, e.g. ['--limit-rate', '5M'] or ['--cookies-from-browser', 'firefox']. They come after the ones the settings make, so they win where both set the same (e.g. a -f here replaces the chosen format).\nDefault: none" toml:"args"`
}

// The values a site takes (SiteConfig).
var (
	SiteMediaTypes = []string{"movie", "series", "music", "audiobook"}
	SiteMetadata   = []string{"", "itunes", "deezer", "spotify"}
	SiteAudioTypes = []string{"m4a", "mp3", "opus", "flac", "alac", "wav", "aac", "vorbis", "best"}
	// SiteResolutions are the max_resolution choices (0: no limit).
	SiteResolutions = []int{0, 2160, 1440, 1080, 720, 480, 360}
	SiteVideoCodecs = []string{"", "h264", "h265", "vp9", "av1"}
	SiteAudioCodecs = []string{"", "aac", "opus"}
	SiteContainers  = []string{"", "mkv", "mp4"}
	SiteAudioTrack  = []string{"", "language", "languages"}
	SiteSubtitles   = []string{"", "languages", "none"}
	SiteAudioRates  = []string{"", "best", "320K", "256K", "192K", "128K"}
)

// ExportConfig is an export ([[export]]): the movies or series of a source
// written to a target, adding what the target lacks or (sync) also
// removing what the source doesn't have.
type ExportConfig struct {
	// Name identifies the export.
	Name string `comment:"Unique name of the export." displayname:"Name" longcomment:"Unique name of the export; the Exports page and the log name it." toml:"name"`

	// Enabled runs the export on its interval and allows running it by hand.
	Enabled bool `comment:"Run the export (on its interval, or by hand on the Exports page)." displayname:"Enabled" longcomment:"Run the export: on its interval, or by hand on the Exports page." toml:"enabled"`

	// MediaType is what is exported: movie or series.
	MediaType string `comment:"What is exported: movie, series, music or audiobook." displayname:"Media Type" longcomment:"What is exported: movie, series, music (albums) or audiobook.\nMovies are matched by IMDb ID, series by TheTVDB ID.\nmusic and audiobook: from the database, media lists or a playlist, to csv, json, m3u or pls only." toml:"media_type"`

	// Source is where the titles come from.
	Source string `comment:"Where the titles come from: database, media_lists, list or playlist." displayname:"Source" longcomment:"Where the titles come from:\n- database: every movie or series of the media groups (source_groups; empty: all)\n- media_lists: the media lists named in source_lists\n- list: what the [[lists]] entry source_list holds (its source, e.g. a Trakt or IMDb list)\n- playlist: a playlist of the web interface (source_playlist, \"owner/name\")" toml:"source"`

	// SourceGroups are the media groups of the database source.
	SourceGroups []string `comment:"Media groups the database source takes (e.g. movie_EN); empty: all of the media type." displayname:"Source Media Groups" longcomment:"Media groups the database source takes, by their name with prefix (movie_EN, serie_DE).\nEmpty: all groups of the media type." toml:"source_groups"`

	// SourceLists are the media lists of the media_lists source.
	SourceLists []string `comment:"Media list names the media_lists source takes." displayname:"Source Media Lists" longcomment:"Names of the media lists ([[media.*.lists]] name) the media_lists source takes." toml:"source_lists"`

	// SourceList is the [[lists]] entry of the list source.
	SourceList string `comment:"[[lists]] name whose source the list source reads." displayname:"Source List" longcomment:"Name of the [[lists]] entry whose source (Trakt list, IMDb list, TMDB list, ...) the list source reads." toml:"source_list"`

	// SourcePlaylist is the playlist ("owner/name") of the playlist source.
	SourcePlaylist string `comment:"Playlist of the playlist source: owner/name." displayname:"Source Playlist" longcomment:"Playlist of the web interface the playlist source takes, as owner/name (e.g. anna/Weekend).\nIts movies and series (episodes count as their series) are exported." toml:"source_playlist"`

	// SourceFilter narrows the database and media list sources.
	SourceFilter string `comment:"Which entries of the database and media_lists sources: all, downloaded or missing." displayname:"Source Filter" longcomment:"Which entries of the database and media_lists sources are exported:\n- all (default)\n- downloaded: with a file (series: with an episode file)\n- missing: without" toml:"source_filter"`

	// The filters narrow the database and media_lists sources further; each
	// is a list whose values are alternatives ("any of"), the filters all
	// have to match.

	// FilterGenres keeps the entries of one of these genres.
	FilterGenres []string `comment:"Only entries of one of these genres (database and media_lists sources)." displayname:"Filter Genres" longcomment:"Only entries with one of these genres (database and media_lists sources), as the metadata names them.\nAudiobooks have no genres.\nExample: ['Music', 'Musical'] for a playlist of music films\nEmpty: all genres." multiline:"true" toml:"filter_genres"`

	// FilterYears keeps the entries of one of these years or ranges.
	FilterYears []string `comment:"Only entries of these years or year ranges (2005, 1990-1999, -1980, 2010-)." displayname:"Filter Years" longcomment:"Only entries from one of these years or ranges (database and media_lists sources): a year (2005), a range (1990-1999) or an open range (-1980: up to 1980, 2010-: from 2010).\nExample: ['1980-1989', '1995']\nEmpty: all years." multiline:"true" toml:"filter_years"`

	// FilterWatched keeps the watched or the unwatched entries of an account.
	FilterWatched string `comment:"Only entries filter_account watched (heard) completely, or those it didn't: watched, unwatched or empty." displayname:"Filter Watched" longcomment:"watched: only entries whose files filter_account played to the end (heard, for music and audiobooks); unwatched: only the others; empty: all.\nDatabase and media_lists sources." toml:"filter_watched"`

	// FilterAccount is the account of filter_watched.
	FilterAccount string `comment:"Account whose watched state filter_watched uses (default: admin)." displayname:"Filter Account" longcomment:"The account whose played files filter_watched looks at.\nDefault: admin (the built-in login)." toml:"filter_account"`

	// FilterFolders keeps the entries with a file below one of these folders.
	FilterFolders []string `comment:"Only entries with files below one of these folders (paths as the server sees them)." displayname:"Filter Folders" longcomment:"Only entries with a file below one of these folders, as the server sees them (database and media_lists sources). The m3u and pls targets take only the files below them.\nExample: ['/data/Music/Soundtracks']\nEmpty: all folders." multiline:"true" toml:"filter_folders"`

	// FilterPeople keeps the entries with one of these people.
	FilterPeople []string `comment:"Only entries with one of these people: cast (movies, series), artist (music), author (audiobooks)." displayname:"Filter Cast / Artist / Author" longcomment:"Only entries with one of these people (database and media_lists sources): a cast member for movies and series, an artist for music, an author for audiobooks. Full names, case does not matter.\nExample: ['Candace Cameron Bure', 'Lacey Chabert']\nEmpty: everyone." multiline:"true" toml:"filter_people"`

	// FilterRating keeps the entries rated in this range.
	FilterRating string `comment:"Only entries rated in this range: 5.5-9, 7- (from 7), -6 (up to 6)." displayname:"Filter Rating" longcomment:"Only entries whose rating is in this range (database and media_lists sources): movies by their vote average and series by filter_rating_by (both 0-10), audiobooks by their average rating (0-5). A range (5.5-9) or an open range (7-: from 7, -6: up to 6); a decimal comma works too. Titles without a rating are left out. Music has no rating.\nExample: '6.5-'\nEmpty: all ratings." toml:"filter_rating"`

	// FilterRatingBy is the series rating of filter_rating.
	FilterRatingBy string `comment:"Series: the rating filter_rating uses: user (Trakt or TVmaze, default) or site (TheTVDB)." displayname:"Filter Rating Source" longcomment:"For series exports, which rating filter_rating compares: user (the user rating from Trakt or TVmaze) or site (the site rating from TheTVDB).\nDefault: user" toml:"filter_rating_by"`

	// Target is where the titles go.
	Target string `comment:"Where the titles go: list, csv, json, letterboxd, m3u, pls, plex_playlist, jellyfin_playlist or emby_playlist." displayname:"Target" longcomment:"Where the titles go:\n- list: the [[lists]] entry target_list (types tmdblist, tmdbshowlist, traktpublicmovielist, traktpublicshowlist,\n  plexwatchlist, jellyfinwatchlist, embywatchlist: their account settings say which list)\n- csv: target_file with imdb_id, tvdb_id, title, year\n- json: target_file as a JSON array\n- letterboxd: target_file in Letterboxd's import format (movies)\n- m3u / pls: target_file as a playlist of the titles' files (with a playlist source every item: movies, episodes, tracks, audiobooks), paths mapped by path_map\n- plex_playlist / jellyfin_playlist / emby_playlist: playlist_name on the server of the general settings (titles the server has)" toml:"target"`

	// TargetList is the [[lists]] entry of the list target.
	TargetList string `comment:"[[lists]] name the list target writes to." displayname:"Target List" longcomment:"Name of the [[lists]] entry the list target writes to; its type and account settings say where." toml:"target_list"`

	// TargetFile is the file of the csv, json, letterboxd, m3u and pls targets.
	TargetFile string `comment:"File of the csv, json, letterboxd, m3u and pls targets." displayname:"Target File" longcomment:"Path of the file the csv, json, letterboxd, m3u and pls targets write (replaced on every run), on the server.\nFor m3u, a name ending in .m3u8 tells players it is UTF-8." toml:"target_file"`

	// PathMap maps the server's paths to those of the system a playlist file
	// (m3u, pls) is played on.
	PathMap []string `comment:"m3u and pls: map the server's folders to the playing system's: 'server path=target path'." displayname:"Path Map" longcomment:"For the m3u and pls targets: the playlist is played on another system (a PC, a TV, a NAS share), which sees the files under other paths.\nEach entry maps the beginning of a path: 'server path=target path'; the longest that fits wins, paths without one stay as they are.\nIn Docker the server path is the container's.\nExample: ['/data2=\\\\nas\\archive', '/data/EN_Series=Z:\\EN_Series', '/data/DE_Series=/mnt/tv/de']" multiline:"true" toml:"path_map"`

	// PathStyle is how the playlist writes paths.
	PathStyle string `comment:"m3u and pls: auto, windows or posix paths." displayname:"Path Style" longcomment:"How the m3u and pls targets write paths:\n- auto (default): backslashes when the mapped path is a Windows one (a drive letter like Z: or a share like \\\\nas), else as they are\n- windows: backslashes and CRLF line ends\n- posix: forward slashes" toml:"path_style"`

	// PlaylistPerFolder writes a playlist per series, artist and album, or author and book.
	PlaylistPerFolder bool `comment:"m3u and pls: also one playlist per series (series), per artist and per album (music), per author and per book (audiobooks)." displayname:"One Playlist per Folder" longcomment:"m3u and pls: besides target_file, one playlist per series (series), per artist and per album (music) or per author and per book (audiobooks), in the folder of target_file, named after them with its extension (Artist.m3u8, Artist - Album.m3u8). Ignored for movies." toml:"playlist_per_folder"`

	// ForAccounts offers the playlist to the accounts (My Account → Exports).
	ForAccounts bool `comment:"m3u and pls: offer the playlist to the accounts that see its media groups (My Account → Exports), with their own path mapping." displayname:"Offer to Accounts" longcomment:"m3u and pls: accounts download the playlist on My Account → Exports, built when they click, with the paths as their computer reaches the server's folders (their own mapping there, proposed from the server's address; without one path_map).\nOnly accounts that see all media groups of the export completely (not only some folders of them) get it.\nDefault: false" toml:"for_accounts"`

	// PlaylistName is the playlist of the plex_playlist and jellyfin_playlist targets.
	PlaylistName string `comment:"Playlist name on Plex or Jellyfin (created when missing)." displayname:"Playlist Name" longcomment:"Name of the playlist on the Plex or Jellyfin server; created when missing." toml:"playlist_name"`

	// JellyfinUser owns the Jellyfin playlist.
	JellyfinUser string `comment:"Jellyfin or Emby user that owns the playlist." displayname:"Jellyfin / Emby User" longcomment:"Jellyfin or Emby user the playlist is created for (jellyfin_playlist, emby_playlist)." toml:"jellyfin_user"`

	// Mode is add or sync.
	Mode string `comment:"add: only add what the target lacks; sync: also remove what the source doesn't have." displayname:"Mode" longcomment:"add (default): only add what the target lacks.\nsync: also remove from the target what the source doesn't have.\nFiles are written whole either way." toml:"mode"`

	// Interval is how often the export runs.
	Interval string `comment:"How often the export runs, e.g. 12h or 1d; empty: only by hand." displayname:"Interval" longcomment:"How often the export runs (minutes m, hours h, days d), e.g. 12h or 1d.\nEmpty: only by hand on the Exports page." toml:"interval"`
}

// Torrent reports whether the indexer finds torrents: protocol, else its
// URL (torznab or torrent in it).
func (c *IndexersConfig) Torrent() bool {
	switch strings.ToLower(c.Protocol) {
	case "torrent":
		return true
	case "usenet":
		return false
	}

	u := strings.ToLower(c.URL)

	return strings.Contains(u, "torznab") || strings.Contains(u, "torrent")
}

// ConversionTemplateConfig is a conversion template ([[conversion]]): the
// format imported files are converted to with ffmpeg. With the name and
// kind of a built-in template it replaces that one.
type ConversionTemplateConfig struct {
	// Name is what convert_video/convert_audio/convert_image choose.
	Name string `comment:"Template name, chosen in convert_video, convert_audio or convert_image" displayname:"Name" longcomment:"The name the import paths choose the template by (convert_video, convert_audio, convert_image).\nThe name and kind of a built-in template (e.g. video h265_1080p, audio flac) replace it.\nLetters, digits, _ and - only." toml:"name"`

	// Kind is video, audio or image.
	Kind string `comment:"What the template converts: video, audio or image" displayname:"Kind" longcomment:"video: convert_video (the result is .mkv, or .mp4 in picture groups); audio: convert_audio; image: convert_image (pictures of picture groups)." toml:"kind"`

	// Extension is the output's extension (audio, image).
	Extension string `comment:"Extension of the converted file (audio and image), e.g. .flac, .mp3, .jpg.\nVideos: .mkv (picture groups .mp4)" displayname:"Extension" longcomment:"The extension of the converted file, with the dot: .flac, .mp3, .m4a, .opus, .jpg, .png, ...\nNot used for videos: they become .mkv with every audio and subtitle stream, in picture groups .mp4." toml:"extension"`

	// Codec is the result's codec as ffprobe names it.
	Codec string `comment:"Codec of the result as ffprobe names it (h264, hevc, av1, flac, mp3, aac, mjpeg, ...): files already in it are left alone" displayname:"Codec" longcomment:"The codec the converted file has, as ffprobe names it: h264, hevc, av1, vp9, flac, mp3, aac, opus, ac3, mjpeg, png, ...\nA file that already has this codec (and isn't too large) isn't converted. Images use extensions instead." toml:"codec"`

	// Extensions are the image extensions already in the format.
	Extensions []string `comment:"Images: extensions of pictures already in the format, e.g. .jpg, .jpeg" displayname:"Extensions" longcomment:"Images only: pictures with one of these extensions (and not too large) aren't converted.\nExample: ['.jpg', '.jpeg']" toml:"extensions"`

	// MaxHeight scales larger videos down.
	MaxHeight int `comment:"Videos: largest height, larger ones are scaled down (never up).\n0: keep the size" displayname:"Max Height" longcomment:"Videos higher than this are scaled down to it, keeping the aspect ratio; smaller ones keep their size.\nA video already in the codec but higher is converted.\n0: the size is kept." toml:"max_height"`

	// MaxSide scales larger pictures down.
	MaxSide int `comment:"Images: largest side in pixels, larger ones are scaled down (never up).\n0: keep the size" displayname:"Max Side" longcomment:"Pictures whose longer side is larger are scaled down to it.\n0: the size is kept." toml:"max_side"`

	// Args are ffmpeg's encoder arguments.
	Args string `comment:"ffmpeg encoder arguments, e.g. -c:v libx265 -preset medium -crf 22 -tag:v hvc1" displayname:"ffmpeg Arguments" longcomment:"The encoder arguments given to ffmpeg, separated by spaces (values can't contain spaces).\nThe program adds input, stream selection (all audio and subtitles of videos, the cover of audio files), scaling and the output.\nExamples: video '-c:v libx264 -preset slow -crf 18 -pix_fmt yuv420p'; audio '-c:a libmp3lame -b:a 320k'; image '-c:v mjpeg -q:v 2'." toml:"ffmpeg_args"`
}
