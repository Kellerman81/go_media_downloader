// provider_templates.go adds Radarr/Sonarr-style "pick a known
// service, get the fields pre-filled" template pickers for Downloader,
// Indexer, Notification and List forms, in both the Setup Wizard and the
// full Settings screens.
//
// The mechanism is intentionally generic: each <option> carries its prefill
// values as a single JSON-encoded data-fields attribute (field name suffix ->
// value) plus a data-required attribute (JSON array of field name suffixes
// still needing the user's own value, even if the template already filled in
// a placeholder). One small shared JS function (applyGmdTemplate) copies
// values into, and highlights, whichever sibling inputs share that suffix -
// [name$="_FieldSuffix"] - regardless of whether the surrounding form uses
// flat wizard field names (wizard_indexer_URL) or array-indexed Settings
// field names (indexers_MyIndexer_URL). No per-category JS needed, and the
// same template lists work in both the wizard and Settings.
//
// Field names go in the JSON *values*, not per-field attribute *names*
// (data-f-<Field>): HTML lowercases attribute names during parsing, which
// would silently break the suffix match for any mixed-case field like
// NotificationType or AppriseURLs. Attribute *values* aren't case-normalized,
// so JSON blobs sidestep that entirely.

package api

import (
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// providerTemplate is one preset entry in a template dropdown.
type providerTemplate struct {
	Label    string
	Fields   map[string]string // form field name suffix -> value to prefill
	Required []string          // field name suffixes still needing the user's own value
}

// gmdTemplateScript is the shared prefill handler. Safe to emit multiple
// times on one page (e.g. several rows each rendering their own template
// select) - re-declaring a function is a no-op in JS.
//
// Scope is the whole row card (.array-item-enhanced, see ClassArrayItem in
// config.go), not the nearest .accordion-item: each Settings row splits its
// fields across several accordion-item sub-groups (Basic Settings,
// Connection Settings, ...), so scoping to the template select's own
// (narrow) sub-group would miss fields like URL/Hostname/Port that live in a
// sibling group. The wizard's flat forms have no .array-item-enhanced
// ancestor, so they fall through to the whole <form> instead.
var gmdTemplateScript = html.Script(gomponents.Raw(`
function applyGmdTemplate(selectEl) {
  var opt = selectEl.options[selectEl.selectedIndex];
  var scope = selectEl.closest('.array-item-enhanced') || selectEl.closest('form') || document;
  var hint = selectEl.parentElement.querySelector('.gmd-required-hint');

  scope.querySelectorAll('.gmd-needs-input').forEach(function(el) {
    el.classList.remove('gmd-needs-input', 'border-warning');
    el.style.borderWidth = '';
    el.required = false;
  });
  if (hint) hint.innerHTML = '';

  if (!opt) return;

  var fields = {};
  var raw = opt.getAttribute('data-fields');
  if (raw) { try { fields = JSON.parse(raw); } catch (e) {} }

  Object.keys(fields).forEach(function(field) {
    var el = scope.querySelector('[name$="_' + field + '"]');
    if (!el) return;
    if (el.type === 'checkbox') { el.checked = (fields[field] === true || fields[field] === 'true'); }
    else { el.value = fields[field]; }
  });

  var required = [];
  var requiredRaw = opt.getAttribute('data-required');
  if (requiredRaw) { try { required = JSON.parse(requiredRaw); } catch (e) {} }

  var labels = [];
  required.forEach(function(field) {
    var el = scope.querySelector('[name$="_' + field + '"]');
    if (!el) return;
    el.classList.add('gmd-needs-input', 'border-warning');
    el.style.borderWidth = '2px';
    el.required = true;
    var wrap = el.closest('.form-group');
    var lbl = wrap ? wrap.querySelector('label') : null;
    labels.push(lbl ? lbl.textContent : field);
  });

  if (hint && labels.length) {
    hint.innerHTML = '<i class="fa-solid fa-triangle-exclamation text-warning me-1"></i>' +
      'Still needs your own value for: <strong>' + labels.join(', ') + '</strong>';
  }
}
`))

// renderTemplateSelect renders a "Template" dropdown followed by the shared
// prefill script. Place it as the first field in a form/section so users see
// it before the fields it fills in.
func renderTemplateSelect(label string, templates []providerTemplate) gomponents.Node {
	options := make([]gomponents.Node, 0, len(templates)+1)

	options = append(
		options,
		html.Option(html.Value(""), gomponents.Text("-- Choose a template (optional) --")),
	)

	for templateIndex := range templates {
		t := templates[templateIndex]
		fieldsJSON := jsonValue(t.Fields)

		required := t.Required
		if required == nil {
			required = make([]string, 0)
		}

		requiredJSON := jsonValue(required)

		attrs := []gomponents.Node{
			html.Value(t.Label),
			gomponents.Text(t.Label),
			gomponents.Attr("data-fields", string(fieldsJSON)),
			gomponents.Attr("data-required", string(requiredJSON)),
		}

		options = append(options, html.Option(attrs...))
	}

	return html.Div(
		html.Class("form-group mb-3"),
		html.Label(html.Class("form-label"), gomponents.Text(label)),
		html.Select(
			html.Class("form-select"),
			gomponents.Attr("onchange", "applyGmdTemplate(this)"),
			gomponents.Group(options),
		),
		html.Small(
			html.Class("form-text text-muted"),
			gomponents.Text(
				"Pre-fills the fields below for a known service - fields outlined in orange still need your own value.",
			),
		),
		html.Div(html.Class("gmd-required-hint small mt-2")),
		gmdTemplateScript,
	)
}

// ---- Downloader templates ----
// One per supported DlType, with that client's typical default port.

// downloaderPreset builds a real-client downloader template - DlType +
// typical default host/port prefilled, but Hostname/Port are still flagged
// required since "localhost:<default>" is only a guess and needs verifying
// against the user's actual setup, on top of whatever credentials that
// client needs.
func downloaderPreset(label, dlType, port string, credentialFields ...string) providerTemplate {
	return providerTemplate{
		Label:    label,
		Fields:   map[string]string{"DlType": dlType, "Hostname": "localhost", "Port": port},
		Required: append([]string{"Hostname", "Port"}, credentialFields...),
	}
}

var downloaderTemplates = []providerTemplate{
	downloaderPreset("qBittorrent", "qbittorrent", "8080", "Username", "Password"),
	downloaderPreset("Deluge", "deluge", "8112", "Password"),
	downloaderPreset("Transmission", "transmission", "9091", "Username", "Password"),
	downloaderPreset("rTorrent", "rtorrent", "5000"),
	// SABnzbd auths via API key - entered in the Password field.
	downloaderPreset("SABnzbd", "sabnzbd", "8080", "Password"),
	downloaderPreset("NZBGet", "nzbget", "6789", "Username", "Password"),
	// NZBVortex and Tribler auth via API key - entered in the Password field.
	downloaderPreset("NZBVortex", "nzbvortex", "4321", "Password"),
	downloaderPreset("Vuze (Web Remote)", "vuze", "9091", "Username", "Password"),
	// aria2's --rpc-secret goes in the Password field.
	downloaderPreset("aria2", "aria2", "6800"),
	downloaderPreset("Flood", "flood", "3000", "Username", "Password"),
	downloaderPreset("uTorrent", "utorrent", "8080", "Username", "Password"),
	downloaderPreset("rqbit", "rqbit", "3030"),
	downloaderPreset("Tribler", "tribler", "20100", "Password"),
	downloaderPreset(
		"Synology Download Station",
		"downloadstation",
		"5000",
		"Username",
		"Password",
	),
	{
		Label:  "Drone (file only, no client)",
		Fields: map[string]string{"DlType": "drone"},
		// Drone has no Hostname/Port/path of its own - the destination folder
		// comes from the Quality profile's NZB path (Settings -> Quality ->
		// Indexer entry -> Path Template), not from the downloader itself.
	},
}

// ---- Indexer templates ----
// Torznab endpoints also use IndexerType "newznab": the searcher only queries
// indexers of that type (searcher.searchindexers), and the newznab provider
// speaks Torznab too (it detects it from the URL).
// Sourced from NZBHydra2's own preset list (core/ui-src/js/config/formly-indexers.js,
// $scope.newznabPresets / $scope.torznabPresets), cross-checked against a real
// production config.toml where the two disagreed.

var indexerTemplates = []providerTemplate{
	{
		Label:    "Newznab (Generic)",
		Fields:   indexerLimits(map[string]string{"IndexerType": "newznab"}, "5", "20", ""),
		Required: []string{"URL", "Apikey"},
	},
	{
		Label:    "Torznab (Generic)",
		Fields:   indexerLimits(map[string]string{"IndexerType": "newznab"}, "5", "20", ""),
		Required: []string{"URL", "Apikey"},
	},

	indexerPreset("abNZB", "https://abnzb.com/"),
	indexerPreset("altHUB", "https://api.althub.co.za"),
	indexerPreset("ameNZB", "https://amenzb.moe"),
	indexerPreset("BlurayNZB", "https://www.bluraynzb.org"),
	indexerPreset("Digital Carnage", "https://digitalcarnage.info"),
	{
		Label: "DogNZB",
		Fields: indexerLimits(map[string]string{
			"IndexerType":  "newznab",
			"URL":          "https://api.dognzb.cr",
			"Customrssurl": "https://dognzb.cr/rss?r={your_api_token}&i=0",
		}, "2", "1", "100"),
		Required: []string{"URL", "Apikey", "Customrssurl"},
	},
	indexerPreset("Drunken Slug", "https://api.drunkenslug.com"),
	indexerPreset("FastNZB", "https://fastnzb.com"),
	indexerPreset("LuluNZB", "https://lulunzb.com"),
	indexerPreset("miatrix", "https://www.miatrix.com"),
	indexerPreset("NZB Finder", "https://nzbfinder.ws"),
	indexerPreset("NZBCat", "https://nzb.cat"),
	indexerPreset("nzb.life", "https://api.nzb.life"),
	indexerPreset("NZBGeek", "https://api.nzbgeek.info"),
	{
		Label: "NZBFinder",
		Fields: indexerLimits(map[string]string{
			"IndexerType":       "newznab",
			"URL":               "https://nzbfinder.ws/api/v1",
			"Customrssurl":      "https://nzbfinder.ws/rss/category?api_token={your_api_token}",
			"Customrsscategory": "id",
		}, "5", "20", "25"),
		Required: []string{"URL", "Apikey", "Customrssurl"},
	},
	indexerPreset("NzbNdx", "https://www.nzbndx.com"),
	indexerPreset("NzBNooB", "https://www.nzbnoob.com"),
	indexerPreset("NzbNation", "http://www.nzbnation.com/"),
	indexerPreset("nzbplanet", "https://api.nzbplanet.net"),
	indexerPreset("omgwtfnzbs", "https://api.omgwtfnzbs.org"),
	indexerPreset("OZnzb", "https://legendapi.oznzb.com"),
	indexerPreset("Treasure Maps", "https://treasure-maps.com"),
	indexerPreset("spotweb.com", "https://spotweb.me"),
	indexerPreset("Tabula-Rasa", "https://www.tabula-rasa.pw/api/v1/"),
	indexerPreset("Torbox (Newznab)", "https://search-api.torbox.app/newznab"),
	indexerPreset("Usenet Crawler", "https://www.usenet-crawler.com"),

	{
		Label: "Jackett/Cardigann (self-hosted)",
		Fields: map[string]string{
			"IndexerType": "newznab",
			"URL":         "http://localhost:9117/api/v2.0/indexers/YOURTRACKER/results/torznab/",
		},
		Required: []string{"URL", "Apikey"}, // URL still needs YOURTRACKER replaced
	},
	{
		Label: "Torbox (Torrents)",
		Fields: map[string]string{
			"IndexerType": "newznab",
			"URL":         "https://search-api.torbox.app/torznab",
		},
		Required: []string{"URL", "Apikey"},
	},
	{
		Label:    "NZBHydra2 (self-hosted)",
		Fields:   map[string]string{"IndexerType": "newznab", "URL": "http://localhost:5076"},
		Required: []string{"URL", "Apikey"},
	},
	{
		Label:    "Prowlarr (self-hosted)",
		Fields:   map[string]string{"IndexerType": "newznab", "URL": "http://localhost:9696"},
		Required: []string{"URL", "Apikey"},
	},
}

// indexerPreset builds a standard Newznab indexer template - name + base URL
// prefilled, but URL and Apikey are both still flagged: the URL is a
// best-known default that can change, and Apikey always needs the user's own
// value.
func indexerPreset(label, url string) providerTemplate {
	return providerTemplate{
		Label: label,
		Fields: indexerLimits(
			map[string]string{"IndexerType": "newznab", "URL": url},
			"5",
			"20",
			"",
		),
		Required: []string{"URL", "Apikey"},
	}
}

// indexerLimits adds request limits to an indexer template: calls per
// seconds, and a daily cap ("" for none). 5 per 20 s is what long-running
// setups use for most indexers without getting blocked; known stricter or
// laxer ones get their own (DogNZB, NZBFinder's free tier). The daily cap
// depends on the account, so it's a starting point to check.
func indexerLimits(fields map[string]string, calls, seconds, daily string) map[string]string {
	fields["Limitercalls"], fields["Limiterseconds"] = calls, seconds
	if daily != "" {
		fields["LimitercallsDaily"] = daily
	}

	return fields
}

// ---- Notification templates ----

var notificationTemplates = []providerTemplate{
	{
		Label:    "Pushover",
		Fields:   map[string]string{"NotificationType": "pushover"},
		Required: []string{"Apikey", "Recipient"},
	},
	{
		Label: "Gotify (self-hosted)",
		Fields: map[string]string{
			"NotificationType": "gotify",
			"ServerURL":        "http://localhost:8080",
		},
		Required: []string{"ServerURL", "Apikey"},
	},
	{
		Label:    "Pushbullet",
		Fields:   map[string]string{"NotificationType": "pushbullet"},
		Required: []string{"Apikey"},
	},
	{
		Label: "Discord (webhook)",
		Fields: map[string]string{
			"NotificationType": "discord",
			"ServerURL":        "https://discord.com/api/webhooks/{id}/{token}",
		},
		Required: []string{"ServerURL"},
	},
	{
		Label: "Slack (incoming webhook)",
		Fields: map[string]string{
			"NotificationType": "slack",
			"ServerURL":        "https://hooks.slack.com/services/{T}/{B}/{token}",
		},
		Required: []string{"ServerURL"},
	},
	{
		Label:    "Telegram (bot)",
		Fields:   map[string]string{"NotificationType": "telegram"},
		Required: []string{"Apikey", "Recipient"},
	},
	{
		Label:    "ntfy",
		Fields:   map[string]string{"NotificationType": "ntfy", "ServerURL": "https://ntfy.sh"},
		Required: []string{"Recipient"},
	},
	{
		Label:    "Webhook (JSON POST)",
		Fields:   map[string]string{"NotificationType": "webhook"},
		Required: []string{"ServerURL"},
	},
	{
		Label: "Signal (signal-cli-rest-api)",
		Fields: map[string]string{
			"NotificationType": "signal",
			"ServerURL":        "http://localhost:8080",
		},
		Required: []string{"ServerURL", "Sender", "Recipient"},
	},
	{
		Label:    "Join",
		Fields:   map[string]string{"NotificationType": "join"},
		Required: []string{"Apikey"},
	},
	{
		Label:    "Prowl",
		Fields:   map[string]string{"NotificationType": "prowl"},
		Required: []string{"Apikey"},
	},
	{
		Label:    "Pushcut",
		Fields:   map[string]string{"NotificationType": "pushcut"},
		Required: []string{"Apikey", "Recipient"},
	},
	{
		Label:    "Pushsafer",
		Fields:   map[string]string{"NotificationType": "pushsafer"},
		Required: []string{"Apikey"},
	},
	{
		Label:    "Simplepush",
		Fields:   map[string]string{"NotificationType": "simplepush"},
		Required: []string{"Apikey"},
	},
	{
		Label:    "Mailgun",
		Fields:   map[string]string{"NotificationType": "mailgun"},
		Required: []string{"Apikey", "SMTPFromEmail", "SMTPToEmail"},
	},
	{
		Label:    "Run a program (exec)",
		Fields:   map[string]string{"NotificationType": "exec"},
		Required: []string{"Command"},
	},
	{
		Label:    "SendGrid",
		Fields:   map[string]string{"NotificationType": "sendgrid"},
		Required: []string{"Apikey", "SMTPFromEmail", "SMTPToEmail"},
	},
	{
		Label: "Email (via Apprise)",
		Fields: map[string]string{
			"NotificationType": "apprise",
			"AppriseURLs":      "mailto://{user}:{password}@{domain}",
		},
		Required: []string{"AppriseURLs"},
	},
	{
		Label: "CSV (write to file)",
		Fields: map[string]string{
			"NotificationType": "csv",
			"Outputto":         "./logs/notifications.csv",
		},
		Required: []string{"Outputto"},
	},
	{
		Label: "Email (direct SMTP)",
		Fields: map[string]string{
			"NotificationType": "sendmail",
			"SMTPPort":         "587",
		},
		Required: []string{"SMTPServer", "SMTPFromEmail", "SMTPToEmail"},
	},
}

// ---- List templates ----
// Ready-to-use combinations of ListType and its fields, by media type. The
// chart and bestseller XPaths are the ones of working lists. Fields that
// are arrays (TMDB discover/list ids) or personal (user names, list ids,
// feed URLs with an API key) are left for the user (Required).

// chartList is a chart or bestseller list scraped from a page.
func chartList(label, listType, url, entry, title, artist, defaultArtist string) providerTemplate {
	fields := map[string]string{
		"ListType": listType, "URL": url,
		"ChartEntryNodeXPath": entry, "ChartTitleXPath": title,
	}
	if artist != "" {
		fields["ChartArtistXPath"] = artist
	}

	if defaultArtist != "" {
		fields["ChartDefaultArtist"] = defaultArtist
	}

	return providerTemplate{Label: label, Fields: fields}
}

const (
	offizielleChartsEntry = "//table[contains(@class,'chart-table')]//tr[contains(@class,'drill-down-link')]"
	spiegelEntry          = "//ol[contains(@class,'list')]/li"
)

var listTemplates = []providerTemplate{
	// Movies
	{
		Label: "Movies: Trakt Popular",
		Fields: map[string]string{
			"ListType":  "traktmoviepopular",
			"Limit":     "20",
			"MinVotes":  "200",
			"MinRating": "4.5",
		},
	},
	{
		Label: "Movies: Trakt Trending",
		Fields: map[string]string{
			"ListType":  "traktmovietrending",
			"Limit":     "20",
			"MinVotes":  "200",
			"MinRating": "4.5",
		},
	},
	{
		Label:  "Movies: Trakt Anticipated",
		Fields: map[string]string{"ListType": "traktmovieanticipated", "Limit": "20"},
	},
	{
		Label: "Movies: Trakt Watchlist (removes added items)",
		Fields: map[string]string{
			"ListType":       "traktpublicmovielist",
			"TraktListName":  "watchlist",
			"TraktListType":  "movie",
			"RemoveFromList": "true",
		},
		Required: []string{"TraktUsername"},
	},
	{
		Label:    "Movies: Trakt public list",
		Fields:   map[string]string{"ListType": "traktpublicmovielist", "TraktListType": "movie"},
		Required: []string{"TraktUsername", "TraktListName"},
	},
	{
		Label:  "Movies: TMDB Popular",
		Fields: map[string]string{"ListType": "tmdbmoviepopular", "Limit": "20"},
	},
	{
		Label:  "Movies: TMDB Trending",
		Fields: map[string]string{"ListType": "tmdbmovietrending", "Limit": "20"},
	},
	{
		Label:  "Movies: TMDB Upcoming",
		Fields: map[string]string{"ListType": "tmdbmovieupcoming", "Limit": "20"},
	},
	{
		Label:    "Movies: TMDB Discover (your query, e.g. sort_by=vote_average.desc&vote_count.gte=500)",
		Fields:   map[string]string{"ListType": "tmdbmoviediscover", "TmdbPages": "5"},
		Required: []string{"TmdbDiscover"},
	},
	{
		Label:    "Movies/Series: TMDB list (list ids)",
		Fields:   map[string]string{"ListType": "tmdblist", "TmdbPages": "5"},
		Required: []string{"TmdbList"},
	},
	{
		Label: "Movies: IMDb list (export URL)",
		Fields: map[string]string{
			"ListType": "imdbcsv",
			"URL":      "https://www.imdb.com/list/{listid}/export",
		},
		Required: []string{"URL"},
	},
	{
		Label: "Movies: IMDb CSV export file",
		Fields: map[string]string{
			"ListType":    "imdbfile",
			"IMDBCSVFile": "./config/watchlist.csv",
		},
		Required: []string{"IMDBCSVFile"},
	},
	{
		Label: "Movies: Rotten Tomatoes - in theaters",
		Fields: map[string]string{
			"ListType": "rottentomatoes",
			"URL":      "https://www.rottentomatoes.com/browse/movies_in_theaters/",
		},
	},
	{
		Label: "Movies: Rotten Tomatoes - at home (streaming)",
		Fields: map[string]string{
			"ListType": "rottentomatoes",
			"URL":      "https://www.rottentomatoes.com/browse/movies_at_home/",
		},
	},
	{
		Label: "Movies: Rotten Tomatoes - best of all time",
		Fields: map[string]string{
			"ListType": "rottentomatoes",
			"URL":      "https://editorial.rottentomatoes.com/guide/best-movies-of-all-time/",
		},
	},
	{
		Label: "Movies: Letterboxd watchlist",
		Fields: map[string]string{
			"ListType": "letterboxd",
			"URL":      "https://letterboxd.com/{username}/watchlist/",
		},
		Required: []string{"URL"},
	},
	{
		Label: "Movies: Letterboxd list",
		Fields: map[string]string{
			"ListType": "letterboxd",
			"URL":      "https://letterboxd.com/{username}/list/{list-name}/",
		},
		Required: []string{"URL"},
	},

	// Series
	{
		Label:  "Series: Trakt Popular",
		Fields: map[string]string{"ListType": "traktseriepopular", "Limit": "20"},
	},
	{
		Label:  "Series: Trakt Trending",
		Fields: map[string]string{"ListType": "traktserietrending", "Limit": "20"},
	},
	{
		Label:  "Series: Trakt Anticipated",
		Fields: map[string]string{"ListType": "traktserieanticipated", "Limit": "20"},
	},
	{
		Label:    "Series: Trakt public list",
		Fields:   map[string]string{"ListType": "traktpublicshowlist", "TraktListType": "show"},
		Required: []string{"TraktUsername", "TraktListName"},
	},
	{
		Label:  "Series: TMDB Popular",
		Fields: map[string]string{"ListType": "tmdbseriepopular", "Limit": "20"},
	},
	{
		Label:  "Series: TMDB Trending",
		Fields: map[string]string{"ListType": "tmdbserietrending", "Limit": "20"},
	},
	{
		Label:    "Series: TMDB Discover (your query, e.g. with_networks=213)",
		Fields:   map[string]string{"ListType": "tmdbshowdiscover", "TmdbPages": "5"},
		Required: []string{"TmdbDiscover"},
	},
	{
		Label: "Series: series config file (Configuration -> Series Config)",
		Fields: map[string]string{
			"ListType":         "seriesconfig",
			"ManualConfigFile": "./config/series_en.toml",
		},
	},

	// Watchlists of the media server
	{Label: "Plex Watchlist", Fields: map[string]string{"ListType": "plexwatchlist"}},
	{Label: "Jellyfin Watchlist", Fields: map[string]string{"ListType": "jellyfinwatchlist"}},
	{
		Label:  "Emby Favorites (the Jellyfin fields with the Emby server)",
		Fields: map[string]string{"ListType": "embywatchlist"},
	},
	{
		Label:    "Radarr library",
		Fields:   map[string]string{"ListType": "radarrlist", "URL": "http://radarr:7878"},
		Required: []string{"APIKey"},
	},
	{
		Label:    "Sonarr library",
		Fields:   map[string]string{"ListType": "sonarrlist", "URL": "http://sonarr:8989"},
		Required: []string{"APIKey"},
	},
	{
		Label:    "Kitsu anime (watching and planned)",
		Fields:   map[string]string{"ListType": "kitsuanime"},
		Required: []string{"User"},
	},
	{
		Label:    "MyAnimeList anime (watching and planned)",
		Fields:   map[string]string{"ListType": "myanimelist"},
		Required: []string{"User", "APIKey"},
	},
	{
		Label:    "TheTVDB favorites",
		Fields:   map[string]string{"ListType": "tvdbfavorites"},
		Required: []string{"APIKey", "User"},
	},

	// Feeds
	{
		Label:    "Newznab/Torznab RSS feed (search URL with your API key)",
		Fields:   map[string]string{"ListType": "newznabrss", "Limit": "20"},
		Required: []string{"URL"},
	},

	// Music
	{
		Label:  "Music: Last.fm top artists",
		Fields: map[string]string{"ListType": "lastfmtopartists", "Limit": "50"},
	},
	chartList(
		"Music: Offizielle Charts - Top 100 albums (DE)",
		"musiccharts",
		"https://www.offiziellecharts.de/charts/album",
		offizielleChartsEntry,
		".//span[@class='info-title']",
		".//span[@class='info-artist']",
		"",
	),
	chartList(
		"Music: Offizielle Charts - compilations (DE)",
		"musiccharts",
		"https://www.offiziellecharts.de/charts/compilation/",
		offizielleChartsEntry,
		".//span[@class='info-artist']",
		"",
		"Various Artists",
	),
	chartList(
		"Music: Offizielle Charts - compilations of the year (DE)",
		"musiccharts",
		"https://www.offiziellecharts.de/charts/compilation-jahr",
		offizielleChartsEntry,
		".//span[@class='info-title']",
		"",
		"Various Artists",
	),
	{
		Label: "Music: music config file",
		Fields: map[string]string{
			"ListType":         "musicconfig",
			"ManualConfigFile": "./config/music.toml",
		},
	},

	// Books and audiobooks
	chartList("Books: SPIEGEL bestseller - hardcover fiction (DE)", "bookbestsellers",
		"https://www.bestsellerliste.de/spiegel-bestseller-hardcover-belletristik/",
		spiegelEntry, ".//span[@class='title']", ".//span[@class='author']", ""),
	chartList("Books: SPIEGEL bestseller - paperback fiction (DE)", "bookbestsellers",
		"https://www.bestsellerliste.de/spiegel-bestseller-paperback-belletristik/",
		spiegelEntry, ".//span[@class='title']", ".//span[@class='author']", ""),
	chartList("Books: SPIEGEL bestseller - pocket books fiction (DE)", "bookbestsellers",
		"https://www.bestsellerliste.de/spiegel-bestseller-taschenbuecher-belletristik/",
		spiegelEntry, ".//span[@class='title']", ".//span[@class='author']", ""),
	chartList("Books: SPIEGEL bestseller - hardcover non-fiction (DE)", "bookbestsellers",
		"https://www.bestsellerliste.de/spiegel-bestseller-hardcover-sachbuch/",
		spiegelEntry, ".//span[@class='title']", ".//span[@class='author']", ""),
	{
		Label: "Books: book config file",
		Fields: map[string]string{
			"ListType":         "bookconfig",
			"ManualConfigFile": "./config/books.toml",
		},
	},
	{
		Label: "Audiobooks: audiobook config file",
		Fields: map[string]string{
			"ListType":         "audiobookconfig",
			"ManualConfigFile": "./config/audiobooks.toml",
		},
	},
}
