package api

// setup_wizard_services.go is the wizard's Services & API Keys step: the web
// API key (also the admin password), the metadata services' keys the chosen
// media groups use, and Plex/Jellyfin, each with a live test.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// wizardWeakWebKeys are API keys that also open the web interface to anyone.
var wizardWeakWebKeys = []string{"", "mysecure", "admin"}

// wizardService is a setting of the services step.
type wizardService struct {
	key      string // form field suffix
	label    string
	section  string
	kinds    []string // media kinds that use it (none: always shown)
	level    string   // "recommended" or "optional"
	why      string
	link     string // where to get it
	secret   bool
	restart  bool // takes effect after a restart (providers set up at start)
	get      func(*config.GeneralConfig) string
	set      func(*config.GeneralConfig, string)
	test     func(ctx context.Context, v func(string) string) (bool, string)
	testWith string // the setting whose test covers this one
}

var wizardServices = []wizardService{
	{
		key:     "tmdb",
		label:   "TMDb API key",
		section: "Movies",
		kinds:   []string{"video"},
		level:   "recommended",
		why:     "Movie metadata: titles, release dates, posters, alternate titles. Without it movie lookups fail.",
		link:    tmdbKeysURL,
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.TheMovieDBApiKey },
		set:     func(g *config.GeneralConfig, s string) { g.TheMovieDBApiKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			// Either credential: the API Read Access Token goes as Bearer,
			// the short API Key as api_key (the TMDB provider does the same).
			key := v("tmdb")
			if tmdb.IsReadAccessToken(key) {
				return wizardHTTPCheck(ctx, "https://api.themoviedb.org/3/configuration",
					map[string]string{"Authorization": logger.JoinStrings("Bearer ", key)}, nil)
			}

			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(
					"https://api.themoviedb.org/3/configuration?api_key=",
					url.QueryEscape(key),
				),
				nil,
				nil,
			)
		},
	},
	{
		key:     "omdb",
		label:   "OMDb API key",
		section: "Movies",
		kinds:   []string{"video"},
		level:   "optional",
		why:     "Ratings and a second source for movie data. Without it OMDb lookups fail.",
		link:    "https://www.omdbapi.com/apikey.aspx",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.OmdbAPIKey },
		set:     func(g *config.GeneralConfig, s string) { g.OmdbAPIKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(
					"https://www.omdbapi.com/?i=tt0111161&apikey=",
					url.QueryEscape(v("omdb")),
				),
				nil,
				func(body []byte) (bool, string) {
					var r struct{ Response, Error string }

					if json.Unmarshal(body, &r) != nil || r.Response != "True" {
						return false, cmp.Or(r.Error, "unexpected answer")
					}

					return true, ""
				},
			)
		},
	},
	{
		key:     "traktid",
		label:   "Trakt client ID",
		section: "Movies & series",
		kinds:   []string{"video"},
		level:   "optional",
		why:     "Trakt lists (watchlists, popular, trending) and Trakt metadata. Trakt currently requires a paid account (Trakt VIP) for API access. Create an app at Trakt; Config → Trakt Authenticate explains it and authorizes it afterwards.",
		link:    traktAppsURL,
		get:     func(g *config.GeneralConfig) string { return g.TraktClientID },
		set:     func(g *config.GeneralConfig, s string) { g.TraktClientID = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				"https://api.trakt.tv/movies/trending?limit=1",
				map[string]string{
					"trakt-api-version": "2",
					"trakt-api-key":     v("traktid"),
					"Content-Type":      "application/json",
				},
				nil,
			)
		},
	},
	{
		key:     "traktsecret",
		label:   "Trakt client secret",
		section: "Movies & series",
		kinds:   []string{"video"},
		level:   "optional",
		why:     "Needed with the client ID to authorize Trakt (checked when you authorize).",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.TraktClientSecret },
		set:     func(g *config.GeneralConfig, s string) { g.TraktClientSecret = s },
	},
	{
		key:     "lastfm",
		label:   "Last.fm API key",
		section: "Music",
		kinds:   []string{"music"},
		level:   "recommended",
		why:     "Last.fm chart and artist lists, and artist/album information.",
		link:    "https://www.last.fm/api/account/create",
		secret:  true,
		restart: true,
		get:     func(g *config.GeneralConfig) string { return g.LastFMAPIKey },
		set:     func(g *config.GeneralConfig, s string) { g.LastFMAPIKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(
					"https://ws.audioscrobbler.com/2.0/?method=chart.gettopartists&limit=1&format=json&api_key=",
					url.QueryEscape(
						v("lastfm"),
					),
				),
				nil,
				func(body []byte) (bool, string) {
					var r struct {
						Error   int    `json:"error"`
						Message string `json:"message"`
					}

					if json.Unmarshal(body, &r) == nil && r.Error != 0 {
						return false, r.Message
					}

					return true, ""
				},
			)
		},
	},
	{
		key:     "acoustid",
		label:   "AcoustID API key",
		section: "Music",
		kinds:   []string{"music"},
		level:   "optional",
		why:     "Identifies tracks by their sound (with fpcalc from the tools step).",
		link:    "https://acoustid.org/new-application",
		secret:  true,
		restart: true,
		get:     func(g *config.GeneralConfig) string { return g.AcoustIDAPIKey },
		set:     func(g *config.GeneralConfig, s string) { g.AcoustIDAPIKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			// A wrong fingerprint is fine; only error 4 means the key is wrong.
			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(
					"https://api.acoustid.org/v2/lookup?format=json&duration=10&fingerprint=AQAA&client=",
					url.QueryEscape(
						v("acoustid"),
					),
				),
				nil,
				func(body []byte) (bool, string) {
					type acoustidError struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					}

					var r struct {
						Error acoustidError `json:"error"`
					}

					if json.Unmarshal(body, &r) == nil && r.Error.Code == 4 {
						return false, r.Error.Message
					}

					return true, ""
				},
				http.StatusBadRequest,
			)
		},
	},
	{
		key:     "discogs",
		label:   "Discogs token",
		section: "Music",
		kinds:   []string{"music"},
		level:   "optional",
		why:     "Higher Discogs limits for release data (Discogs also works without it).",
		link:    "https://www.discogs.com/settings/developers",
		secret:  true,
		restart: true,
		get:     func(g *config.GeneralConfig) string { return g.DiscogsToken },
		set:     func(g *config.GeneralConfig, s string) { g.DiscogsToken = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				"https://api.discogs.com/oauth/identity",
				map[string]string{
					"Authorization": logger.JoinStrings("Discogs token=", v("discogs")),
				},
				nil,
			)
		},
	},
	{
		key:     "theaudiodb",
		label:   "TheAudioDB API key",
		section: "Music",
		kinds:   []string{"music"},
		level:   "optional",
		why:     "Artist images; the free public key is used when empty.",
		link:    "https://www.theaudiodb.com/free_music_api",
		secret:  true,
		restart: true,
		get:     func(g *config.GeneralConfig) string { return g.TheAudioDBAPIKey },
		set:     func(g *config.GeneralConfig, s string) { g.TheAudioDBAPIKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings("https://www.theaudiodb.com/api/v1/json/", url.PathEscape(
					v("theaudiodb"),
				), "/search.php?s=coldplay"),
				nil,
				nil,
			)
		},
	},
	{
		key:     "comicvine",
		label:   "Comic Vine API key",
		section: "Comics",
		kinds:   []string{"comic"},
		level:   "recommended",
		why:     "Details of comic series and their issues; manga come from AniList without a key.",
		link:    "https://comicvine.gamespot.com/api/",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.ComicVineKey },
		set:     func(g *config.GeneralConfig, s string) { g.ComicVineKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			if _, err := comicvine.SearchVolumes(ctx, v("comicvine"), "saga"); err != nil {
				return false, err.Error()
			}

			return true, "OK"
		},
	},
	{
		key:     "goodreads",
		label:   "Goodreads API key",
		section: "Books",
		kinds:   []string{"book"},
		level:   "optional",
		why:     "Only if you still have one: Goodreads no longer issues keys. Books use OpenLibrary without a key.",
		secret:  true,
		restart: true,
		get:     func(g *config.GeneralConfig) string { return g.GoodreadsAPIKey },
		set:     func(g *config.GeneralConfig, s string) { g.GoodreadsAPIKey = s },
	},
	{
		key:     "igdbid",
		label:   "IGDB client ID (Twitch)",
		section: "Games",
		kinds:   []string{"game"},
		level:   "recommended",
		why:     "Searching games to add as wanted on the Games page: titles, years, platforms, covers. Create a free application at dev.twitch.tv (OAuth redirect http://localhost, category Application Integration) and enter its client ID and a client secret.",
		link:    "https://dev.twitch.tv/console/apps",
		get:     func(g *config.GeneralConfig) string { return g.IGDBClientID },
		set:     func(g *config.GeneralConfig, s string) { g.IGDBClientID = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			if v("igdbsecret") == "" {
				return false, "enter the client secret too"
			}

			ctx, cancel := context.WithTimeout(ctx, wizardTestTimeout)
			defer cancel()

			// Not igdb.Get: its clients are kept per ID and secret, a test
			// with a typo would stay among them.
			c := &igdb.Client{
				ClientID: v("igdbid"),
				Secret:   v("igdbsecret"),
				HTTP:     &http.Client{Timeout: wizardTestTimeout},
			}
			if _, err := c.Search(ctx, "zelda", nil, 1); err != nil {
				return false, err.Error()
			}

			return true, "OK"
		},
	},
	{
		key:      "igdbsecret",
		label:    "IGDB client secret (Twitch)",
		section:  "Games",
		kinds:    []string{"game"},
		level:    "recommended",
		why:      "The secret of the same Twitch application (New Secret on its page).",
		secret:   true,
		testWith: "igdbid",
		get:      func(g *config.GeneralConfig) string { return g.IGDBClientSecret },
		set:      func(g *config.GeneralConfig, s string) { g.IGDBClientSecret = s },
	},
	{
		key:     "thegamesdb",
		label:   "TheGamesDB API key",
		section: "Games",
		kinds:   []string{"game"},
		level:   "optional",
		why:     "Descriptions, genres, release dates and box art where IGDB has none. A public key (1,000 calls a month) is requested in TheGamesDB's forum.",
		link:    "https://forums.thegamesdb.net/viewforum.php?f=10",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.TheGamesDBKey },
		set:     func(g *config.GeneralConfig, s string) { g.TheGamesDBKey = s },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			ctx, cancel := context.WithTimeout(ctx, wizardTestTimeout)
			defer cancel()

			c := &thegamesdb.Client{
				Key:  v("thegamesdb"),
				HTTP: &http.Client{Timeout: wizardTestTimeout},
			}

			left, _, err := c.Allowance(ctx)
			if err != nil {
				return false, err.Error()
			}

			return true, fmt.Sprintf("OK, %d calls left this month", left)
		},
	},
	{
		key:     "ssdevid",
		label:   "ScreenScraper developer ID",
		section: "Games",
		kinds:   []string{"game"},
		level:   "optional",
		why:     "Identifies ROM files by their checksum and supplies their box art. Developer credentials are requested in ScreenScraper's forum.",
		link:    "https://www.screenscraper.fr/",
		get:     func(g *config.GeneralConfig) string { return g.ScreenScraperDevID },
		set:     func(g *config.GeneralConfig, s string) { g.ScreenScraperDevID = s },
	},
	{
		key:     "ssdevpassword",
		label:   "ScreenScraper developer password",
		section: "Games",
		kinds:   []string{"game"},
		level:   "optional",
		why:     "Comes with the developer ID.",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.ScreenScraperDevPassword },
		set:     func(g *config.GeneralConfig, s string) { g.ScreenScraperDevPassword = s },
	},
	{
		key:     "ssuser",
		label:   "ScreenScraper user",
		section: "Games",
		kinds:   []string{"game"},
		level:   "optional",
		why:     "Your ScreenScraper account: more lookups per day, faster.",
		get:     func(g *config.GeneralConfig) string { return g.ScreenScraperUser },
		set:     func(g *config.GeneralConfig, s string) { g.ScreenScraperUser = s },
	},
	{
		key:     "sspassword",
		label:   "ScreenScraper password",
		section: "Games",
		kinds:   []string{"game"},
		level:   "optional",
		why:     "The password of that account.",
		secret:  true,
		get:     func(g *config.GeneralConfig) string { return g.ScreenScraperPassword },
		set:     func(g *config.GeneralConfig, s string) { g.ScreenScraperPassword = s },
	},
	{
		key:     "photoai",
		label:   "Photo AI service (Immich machine learning)",
		section: "Photos",
		kinds:   []string{"picture"},
		level:   "optional",
		why:     "Tags what a picture shows (beach, dog, snow) and finds faces to name as persons. Address of a local immich-machine-learning container, e.g. http://192.168.1.10:3003",
		link:    "https://immich.app/docs/install/docker-compose/",
		get:     func(g *config.GeneralConfig) string { return g.PhotoAIURL },
		set:     func(g *config.GeneralConfig, s string) { g.PhotoAIURL = strings.TrimRight(s, "/") },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(strings.TrimRight(v("photoai"), "/"), "/ping"),
				nil,
				func(body []byte) (bool, string) {
					if strings.Contains(string(body), "pong") {
						return true, "OK"
					}

					return false, "answers, but not like the Immich machine-learning service"
				},
			)
		},
	},
	{
		key:     "aiimage",
		label:   "AI image editing (OpenAI-compatible images API)",
		section: "Photos",
		kinds:   []string{"picture"},
		level:   "optional",
		why:     "The photo editor's AI edit: describe a change and the picture comes back edited. The picture is sent to this service. OpenAI: https://api.openai.com/v1; a self-hosted compatible server (e.g. stable-diffusion.cpp's sd-server, see the wiki's Photos page) keeps pictures at home.",
		link:    "https://platform.openai.com/docs/guides/image-generation",
		get:     func(g *config.GeneralConfig) string { return g.AIImageURL },
		set:     func(g *config.GeneralConfig, s string) { g.AIImageURL = strings.TrimRight(s, "/") },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			return aiImageCheck(ctx, v("aiimage"), v("aiimagekey"))
		},
	},
	{
		key:      "aiimagekey",
		label:    "AI image editing API key",
		section:  "Photos",
		kinds:    []string{"picture"},
		level:    "optional",
		why:      "OpenAI: a key from platform.openai.com (edits are billed to it). Empty for a server without keys.",
		secret:   true,
		testWith: "aiimage",
		get:      func(g *config.GeneralConfig) string { return g.AIImageKey },
		set:      func(g *config.GeneralConfig, s string) { g.AIImageKey = s },
	},
	{
		key:      "aiimagemodel",
		label:    "AI image editing model",
		section:  "Photos",
		kinds:    []string{"picture"},
		level:    "optional",
		why:      "OpenAI: gpt-image-1 (or gpt-image-1-mini, dall-e-2); other servers: the name of a model they serve. Empty: the service's default.",
		testWith: "aiimage",
		get:      func(g *config.GeneralConfig) string { return g.AIImageModel },
		set:      func(g *config.GeneralConfig, s string) { g.AIImageModel = strings.TrimSpace(s) },
	},
	{
		key:     "plexurl",
		label:   "Plex server URL",
		section: "Media servers",
		kinds:   []string{"video", "music"},
		level:   "optional",
		why:     "\"Open in Plex\" links, Plex watchlists and Plex as a metadata source. Example: http://192.168.1.10:32400",
		get:     func(g *config.GeneralConfig) string { return g.PlexServerURL },
		set:     func(g *config.GeneralConfig, s string) { g.PlexServerURL = strings.TrimRight(s, "/") },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			if v("plextoken") == "" {
				return false, "enter the token too"
			}

			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(strings.TrimRight(v("plexurl"), "/"), "/library/sections"),
				map[string]string{
					"X-Plex-Token": v("plextoken"),
					"Accept":       "application/json",
				},
				nil,
			)
		},
	},
	{
		key:      "plextoken",
		label:    "Plex token",
		section:  "Media servers",
		kinds:    []string{"video", "music"},
		level:    "optional",
		why:      "Find it via \"View XML\" of any item in Plex Web (X-Plex-Token in the address).",
		link:     "https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/",
		secret:   true,
		testWith: "plexurl",
		get:      func(g *config.GeneralConfig) string { return g.PlexToken },
		set:      func(g *config.GeneralConfig, s string) { g.PlexToken = s },
	},
	{
		key:     "jellyfinurl",
		label:   "Jellyfin server URL",
		section: "Media servers",
		kinds:   []string{"video", "music"},
		level:   "optional",
		why:     "\"Open in Jellyfin\" links, Jellyfin watchlists and Jellyfin as a metadata source. Example: http://192.168.1.10:8096",
		get:     func(g *config.GeneralConfig) string { return g.JellyfinServerURL },
		set:     func(g *config.GeneralConfig, s string) { g.JellyfinServerURL = strings.TrimRight(s, "/") },
		test: func(ctx context.Context, v func(string) string) (bool, string) {
			if v("jellyfintoken") == "" {
				return false, "enter the API key too"
			}

			return wizardHTTPCheck(
				ctx,
				logger.JoinStrings(strings.TrimRight(v("jellyfinurl"), "/"), "/System/Info"),
				mediaBrowserAuth(v("jellyfintoken")),
				nil,
			)
		},
	},
	{
		key:      "jellyfintoken",
		label:    "Jellyfin API key",
		section:  "Media servers",
		kinds:    []string{"video", "music"},
		level:    "optional",
		why:      "Create one in Jellyfin under Dashboard → API Keys.",
		secret:   true,
		testWith: "jellyfinurl",
		get:      func(g *config.GeneralConfig) string { return g.JellyfinToken },
		set:      func(g *config.GeneralConfig, s string) { g.JellyfinToken = s },
	},
}

// wizardHTTPCheck calls a service; a 2xx answer (or one of okCodes) passes,
// check looks at the body when given. 401/403 mean a wrong key.
func wizardHTTPCheck(ctx context.Context, rawURL string, headers map[string]string,
	check func([]byte) (bool, string), okCodes ...int,
) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, wizardTestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err.Error()
	}

	req.Header.Set("User-Agent", "go_media_downloader setup wizard")

	for headerKey, v := range headers {
		req.Header.Set(headerKey, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, logger.JoinStrings("not reachable: ", err.Error())
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return false, fmt.Sprintf("rejected (HTTP %d): wrong key or token", resp.StatusCode)
	case resp.StatusCode/100 != 2 && !slices.Contains(okCodes, resp.StatusCode):
		return false, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	if check != nil {
		return check(body)
	}

	return true, ""
}

// wizardServicesFor are the services the chosen media kinds use.
func wizardServicesFor(kinds map[string]bool) []wizardService {
	out := make([]wizardService, 0, len(wizardServices))
	items := wizardServices

	for itemIndex := range items {
		s := items[itemIndex]
		if len(s.kinds) == 0 || wizardAnyKind(kinds, s.kinds...) {
			out = append(out, s)
		}
	}

	return out
}

func renderWizardStepServices(csrfToken string, state wizardState) gomponents.Node {
	g := config.GetSettingsGeneral()
	if g == nil {
		g = &config.GeneralConfig{}
	}

	kinds := wizardMediaKinds(state)

	weak := slices.Contains(wizardWeakWebKeys, g.WebAPIKey)

	web := html.Div(html.Class("card mb-3"), html.Div(
		html.Class("card-body"),
		html.H5(html.Class("card-title"), gomponents.Text("Web access")),
		gomponents.If(
			weak,
			gomponents.Raw(
				renderAlert(
					"The web API key is still the default. It is also the password of the web interface (user \"admin\") and of the REST API: change it.",
					"warning",
				),
			),
		),
		html.Label(
			html.Class("form-label"),
			html.For("wizardWebKey"),
			gomponents.Text("Web API key = admin password"),
		),
		html.Div(
			html.Class("input-group"),
			html.Input(
				html.Type("text"),
				html.Class("form-control font-monospace"),
				html.ID("wizardWebKey"),
				html.Name(
					"wizard_svc_webapikey",
				),
				html.Value(g.WebAPIKey),
				gomponents.Attr("autocomplete", "off"),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-secondary"),
				gomponents.Text("Generate"),
				gomponents.Attr("onclick", "wizardGenerateKey()"),
			),
		),
		html.P(
			html.Class("small text-muted mt-1 mb-0"),
			gomponents.Text(
				"Log in with user \"admin\" and this key. A change applies at once and signs out remembered logins: note the new key before saving.",
			),
		),
	))

	sections := []gomponents.Node{web}
	order := make([]string, 0)
	bySection := make(map[string][]gomponents.Node)

	items := wizardServicesFor(kinds)
	for itemIndex := range items {
		s := items[itemIndex]
		if _, ok := bySection[s.section]; !ok {
			order = append(order, s.section)
		}

		badge := map[string]string{"recommended": "bg-warning text-dark", "optional": "bg-secondary"}[s.level]
		typ := "text"

		if s.secret {
			typ = "password"
		}

		bySection[s.section] = append(bySection[s.section], html.Div(
			html.Class("col-md-6 mb-3"),
			html.Label(
				html.Class("form-label mb-1"),
				html.For(logger.JoinStrings("wizardSvc", s.key)),
				gomponents.Text(logger.JoinStrings(s.label, " ")),
				html.Span(
					html.Class(logger.JoinStrings("badge ", badge)),
					gomponents.Text(s.level),
				),
			),
			html.Input(
				html.Type(typ),
				html.Class("form-control"),
				html.ID(logger.JoinStrings("wizardSvc", s.key)),
				html.Name(logger.JoinStrings("wizard_svc_", s.key)),
				html.Value(s.get(g)),
				gomponents.Attr("autocomplete", "off"),
			),
			html.Div(
				html.Class("small text-muted mt-1"),
				gomponents.Text(logger.JoinStrings(s.why, " ")),
				gomponents.If(
					s.link != "",
					html.A(
						html.Href(s.link),
						html.Target("_blank"),
						html.Rel("noopener"),
						gomponents.Text("Get it here"),
					),
				),
			),
		))
	}

	keyless := map[string]string{
		"Series":     "TheTVDB and TVmaze need no key.",
		"Music":      "MusicBrainz, Deezer and iTunes need no key.",
		"Audiobooks": "Audible and Audnexus need no key.",
		"Books":      "OpenLibrary needs no key.",
		"Pictures":   "Place names come from OpenStreetMap's Nominatim without a key (photo_place_lookup).",
	}

	for orderIndex := range order {
		sec := order[orderIndex]

		sections = append(
			sections,
			html.Div(html.Class("card mb-3"), html.Div(html.Class("card-body"),
				html.H5(html.Class("card-title"), gomponents.Text(sec)),
				html.Div(html.Class("row"), gomponents.Group(bySection[sec])))),
		)
	}

	if kinds["video"] {
		sections = append(sections, renderWizardLimits(g), renderWizardImdb(state))
	}

	// Per chosen group (all when none were chosen): movies and series share
	// the video kind, the note is about series only.
	chosen := make(map[string]bool)
	values := wizardEnabledGroups(state)

	for valueIndex := range values {
		d := values[valueIndex]

		chosen[d.label] = true
	}

	var notes []string

	entries := []string{"Series", "Audiobooks", "Books", "Music", "Pictures"}
	for entryIndex := range entries {
		k := entries[entryIndex]
		if len(chosen) == 0 || chosen[k] {
			notes = append(notes, logger.JoinStrings(k, ": ", keyless[k]))
		}
	}

	return html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-key",
			fmt.Sprintf("Step %d: Services & API Keys", wizStepServices),
			"The web interface's password and the online services your media groups use. Test checks every entered key live.",
		),
		html.Form(
			html.Class("config-form"),
			html.ID("wizardStepForm"),
			gomponents.Group(sections),
			gomponents.If(
				len(notes) > 0,
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(logger.JoinStringsSep(notes, " · ")),
				),
			),
			html.Div(
				html.Class("form-group submit-group mt-3"),
				html.Button(
					html.Class("btn btn-outline-info me-2"),
					html.Type("button"),
					gomponents.Text("Test entered keys"),
					hx.Post(
						"/admin/wizard/test/services",
					),
					hx.Target("#wizardTestResult"),
					hx.Swap("innerHTML"),
					hx.Include(
						"#wizardStepForm, #wizardCarry",
					),
					hx.Headers(wizardCSRFHeader(csrfToken)),
				),
				wizardSaveButton(wizStepServices, csrfToken),
				wizardNextButton(wizStepServices, "Skip"),
			),
			html.Div(html.ID("wizardTestResult"), html.Class("mt-2")),
		),
		html.Script(gomponents.Raw(`function wizardGenerateKey() {
	// 24 characters of 62, rejecting bytes that would bias the choice.
	var abc = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789', out = '';
	while (out.length < 24) {
		var a = new Uint8Array(32); crypto.getRandomValues(a);
		for (var i = 0; i < a.length && out.length < 24; i++) { if (a[i] < 248) { out += abc[a[i] % 62]; } }
	}
	document.getElementById('wizardWebKey').value = out;
}`)),
	)
}

// HandleWizardTestServices tests every entered key at once, without saving
// (/admin/wizard/test/services).
func HandleWizardTestServices(c *gin.Context) {
	_ = c.Request.ParseForm()

	v := func(key string) string { return strings.TrimSpace(c.PostForm(logger.JoinStrings("wizard_svc_", key))) }

	type result struct {
		label, msg string
		ok         bool
	}

	var (
		results = make([]result, len(wizardServices))
		wg      sync.WaitGroup
	)

	for wizardServiceIndex := range wizardServices {
		s := &wizardServices[wizardServiceIndex]

		if s.test == nil || v(s.key) == "" {
			continue
		}

		wg.Go(func() {
			ok, msg := s.test(c.Request.Context(), v)

			results[wizardServiceIndex] = result{label: s.label, ok: ok, msg: msg}
		})
	}

	wg.Wait()

	items := make([]gomponents.Node, 0, len(results))
	for resultIndex := range results {
		r := results[resultIndex]
		if r.label == "" {
			continue
		}

		icon, text := "fa-circle-check text-success", "works"
		if !r.ok {
			icon, text = "fa-circle-xmark text-danger", r.msg
		}

		items = append(
			items,
			html.Li(
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2"))),
				html.Strong(gomponents.Text(logger.JoinStrings(r.label, ": "))),
				gomponents.Text(text),
			),
		)
	}

	c.Header("Content-Type", "text/html")

	if len(items) == 0 {
		c.String(http.StatusOK, renderAlert("Enter a key first.", "warning"))

		return
	}

	c.String(
		http.StatusOK,
		renderComponentToString(html.Ul(html.Class("list-unstyled mb-0"), gomponents.Group(items))),
	)
}

func wizardSaveServicesStep(c *gin.Context) string {
	g := config.GetSettingsGeneral()
	if g == nil {
		return renderAlert("Configuration not loaded.", "danger")
	}

	updated := *g
	restart := false

	if k := strings.TrimSpace(c.PostForm("wizard_svc_webapikey")); k != "" {
		updated.WebAPIKey = k
	}

	items := wizardServices
	for itemIndex := range items {
		s := items[itemIndex]
		v, ok := c.GetPostForm(logger.JoinStrings("wizard_svc_", s.key))

		if !ok {
			continue
		}

		if v = strings.TrimSpace(v); v != s.get(g) && s.restart {
			restart = true
		}

		s.set(&updated, v)
	}

	values := wizardLimits
	for valueIndex := range values {
		l := values[valueIndex]
		p := logger.JoinStrings("wizard_limit_", l.key, "_")

		if _, ok := c.GetPostForm(logger.JoinStrings(p, "calls")); !ok {
			continue
		}

		num := func(field string, lo, hi int) int {
			n, _ := strconv.Atoi(strings.TrimSpace(c.PostForm(logger.JoinStrings(p, field))))
			return min(max(n, lo), hi)
		}

		l.set(&updated, num("calls", 1, 1000), num("seconds", 1, 255), num("timeout", 1, 600))
	}

	if err := config.UpdateCfgEntryAny(&updated); err != nil {
		return renderAlert(logger.JoinStrings("Failed to save: ", err.Error()), "danger")
	}

	if err := wizardSaveImdb(c); err != nil {
		return renderAlert(
			logger.JoinStrings("Failed to save the IMDb settings: ", err.Error()),
			"danger",
		)
	}

	// TMDb, OMDb, Trakt and the media servers pick their keys up now.
	providers.ReloadGeneralProviders()
	providers.RegisterMediaServerProviders()

	msg := "Services saved."
	if updated.WebAPIKey != g.WebAPIKey {
		msg = logger.JoinStrings(msg, " The web password is now the new API key.")
	}

	if restart {
		msg = logger.JoinStrings(
			msg,
			" Restart the downloader once to use the changed music/book keys.",
		)
	}

	return renderAlert(msg, "success")
}

// wizardLimit is a metadata service's request limit: calls per seconds and a
// timeout, with the recommended values below what the service allows (note).
type wizardLimit struct {
	key, label string
	get        func(*config.GeneralConfig) (calls, seconds, timeout int)
	set        func(g *config.GeneralConfig, calls, seconds, timeout int)
	rec        [3]int // calls, seconds, timeout
	note       string
}

// wizardLimits are the movie/series services' limits; music and book
// services keep their built-in limits (MusicBrainz' 1 per second and so
// on).
var wizardLimits = []wizardLimit{
	{
		"tmdb", "TMDb",
		func(g *config.GeneralConfig) (int, int, int) {
			return g.TmdbLimiterCalls, int(g.TmdbLimiterSeconds), int(g.TmdbTimeoutSeconds)
		},
		func(g *config.GeneralConfig, c, s, t int) {
			g.TmdbLimiterCalls, g.TmdbLimiterSeconds, g.TmdbTimeoutSeconds = c, uint8(s), uint16(t)
		},
		[3]int{20, 1, 20},
		"allows about 50 calls a second",
	},
	{
		"omdb", "OMDb",
		func(g *config.GeneralConfig) (int, int, int) {
			return g.OmdbLimiterCalls, int(g.OmdbLimiterSeconds), int(g.OmdbTimeoutSeconds)
		},
		func(g *config.GeneralConfig, c, s, t int) {
			g.OmdbLimiterCalls, g.OmdbLimiterSeconds, g.OmdbTimeoutSeconds = c, uint8(s), uint16(t)
		},
		[3]int{1, 1, 20},
		"free keys: 1,000 calls a day",
	},
	{
		"trakt", "Trakt",
		func(g *config.GeneralConfig) (int, int, int) {
			return g.TraktLimiterCalls, int(g.TraktLimiterSeconds), int(g.TraktTimeoutSeconds)
		},
		func(g *config.GeneralConfig, c, s, t int) {
			g.TraktLimiterCalls, g.TraktLimiterSeconds, g.TraktTimeoutSeconds = c, uint8(
				s,
			), uint16(
				t,
			)
		},
		[3]int{3, 1, 20},
		"allows 1,000 calls in 5 minutes",
	},
	{
		"tvdb", "TheTVDB",
		func(g *config.GeneralConfig) (int, int, int) {
			return g.TvdbLimiterCalls, int(g.TvdbLimiterSeconds), int(g.TvdbTimeoutSeconds)
		},
		func(g *config.GeneralConfig, c, s, t int) {
			g.TvdbLimiterCalls, g.TvdbLimiterSeconds, g.TvdbTimeoutSeconds = c, uint8(s), uint16(t)
		},
		[3]int{10, 1, 20},
		"no published limit",
	},
	{
		"tvmaze", "TVmaze",
		func(g *config.GeneralConfig) (int, int, int) {
			return g.TvmazeLimiterCalls, int(g.TvmazeLimiterSeconds), int(g.TvmazeTimeoutSeconds)
		},
		func(g *config.GeneralConfig, c, s, t int) {
			g.TvmazeLimiterCalls, g.TvmazeLimiterSeconds, g.TvmazeTimeoutSeconds = c, uint8(
				s,
			), uint16(
				t,
			)
		},
		[3]int{20, 10, 20},
		"allows 20 calls in 10 seconds",
	},
}

// wizardLimitValues are a service's limits to show: the configured ones,
// the recommendation where unset or still the first start's 1 call a second.
func wizardLimitValues(l wizardLimit, g *config.GeneralConfig) (calls, seconds, timeout int) {
	calls, seconds, timeout = l.get(g)
	if calls == 0 || seconds == 0 || (calls == 1 && seconds == 1 && l.rec != [3]int{1, 1, 20}) {
		calls, seconds = l.rec[0], l.rec[1]
	}

	return calls, seconds, cmp.Or(timeout, l.rec[2])
}

func renderWizardLimits(g *config.GeneralConfig) gomponents.Node {
	num := func(name string, v int) gomponents.Node {
		return html.Input(
			html.Type("number"),
			html.Min("0"),
			html.Class("form-control form-control-sm"),
			html.Name(name),
			html.Value(strconv.Itoa(v)),
			html.Style("max-width:7rem"),
		)
	}

	rows := make([]gomponents.Node, 0, len(wizardLimits))
	items := wizardLimits

	for itemIndex := range items {
		l := items[itemIndex]
		c, s, t := wizardLimitValues(l, g)
		p := logger.JoinStrings("wizard_limit_", l.key, "_")

		rec := logger.JoinStrings(strconv.Itoa(
			l.rec[0],
		), " / ", strconv.Itoa(
			l.rec[1],
		), " s, ", strconv.Itoa(
			l.rec[2],
		), " s")

		rows = append(rows, html.Tr(
			html.Td(gomponents.Text(l.label)),
			html.Td(
				num(logger.JoinStrings(p, "calls"), c),
			),
			html.Td(num(logger.JoinStrings(p, "seconds"), s)),
			html.Td(num(logger.JoinStrings(p, "timeout"), t)),
			html.Td(
				html.Class("small text-muted wiz-limit-rec"),
				html.Data(
					"calls",
					strconv.Itoa(l.rec[0]),
				),
				html.Data("seconds", strconv.Itoa(l.rec[1])),
				html.Data("timeout", strconv.Itoa(l.rec[2])),
				html.Data("prefix", p),
				gomponents.Text(logger.JoinStrings(rec, " (", l.note, ")")),
			),
		))
	}

	return html.Div(html.Class("card mb-3"), html.Div(html.Class("card-body"),
		html.H5(html.Class("card-title"), gomponents.Text("Request limits")),
		html.P(html.Class("small text-muted"), gomponents.Text(
			"How often the metadata services may be asked. Too many requests get you blocked, too few make imports slow. "+
				"The recommendation stays below what each service allows. Music and book services use built-in limits (MusicBrainz allows 1 call per second).",
		)),
		html.Table(
			html.Class("table table-sm align-middle mb-0"),
			html.THead(
				html.Tr(
					html.Th(gomponents.Text("Service")),
					html.Th(gomponents.Text("Calls")),
					html.Th(
						gomponents.Text("Per seconds"),
					),
					html.Th(gomponents.Text("Timeout (s)")),
					html.Th(gomponents.Text("Recommended")),
				),
			),
			html.TBody(gomponents.Group(rows)),
		),
		html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-outline-secondary mt-2"),
			gomponents.Attr(
				"onclick",
				`document.querySelectorAll('.wiz-limit-rec').forEach(function (td) {
	['calls', 'seconds', 'timeout'].forEach(function (f) { var i = document.querySelector('[name="' + td.dataset.prefix + f + '"]'); if (i) { i.value = td.dataset[f]; } });
})`,
			),
			gomponents.Text("Use the recommended limits"),
		)))
}

// wizardImdbTypes are IMDb's title types (title.basics titleType).
var wizardImdbTypes = [][2]string{
	{"movie", "Movies"},
	{"tvMovie", "TV movies"},
	{"video", "Video releases"},
	{"short", "Short films"},
	{"tvSeries", "Series"},
	{"tvMiniSeries", "Mini-series"},
	{"tvSpecial", "TV specials"},
	{"tvShort", "TV shorts"},
	{"tvPilot", "Pilots"},
	{"tvEpisode", "Episodes (very many, rarely needed)"},
	{"videoGame", "Video games"},
}

// wizardImdbRegions are common regions of IMDb's alternate titles
// (title.akas region: ISO 3166 codes, GB for the United Kingdom).
var wizardImdbRegions = [][2]string{
	{"\\N", "Original title"},
	{"XWW", "World-wide"},
	{"US", "USA"},
	{"GB", "United Kingdom"},
	{"CA", "Canada"},
	{"AU", "Australia"},
	{"IE", "Ireland"},
	{"NZ", "New Zealand"},
	{"DE", "Germany"},
	{"AT", "Austria"},
	{"CH", "Switzerland"},
	{"FR", "France"},
	{"BE", "Belgium"},
	{"NL", "Netherlands"},
	{"ES", "Spain"},
	{"IT", "Italy"},
	{"PT", "Portugal"},
	{"BR", "Brazil"},
	{"DK", "Denmark"},
	{"SE", "Sweden"},
	{"NO", "Norway"},
	{"FI", "Finland"},
	{"PL", "Poland"},
	{"JP", "Japan"},
	{"IN", "India"},
}

// wizardRecommendedImdb is the IMDb import suggestion: the title types the
// chosen groups need, English regions plus German for a German group, and
// the original titles (\N).
func wizardRecommendedImdb(state wizardState) config.ImdbConfig {
	cfg := config.ImdbConfig{
		Indexedtypes:     []string{"movie", "tvMovie", "video"},
		Indexedlanguages: []string{"US", "GB", "\\N"},
		Indexfull:        true,
		UseMemory:        true,
		ImdbIDSize:       12000000,
	}

	items := wizardEnabledGroups(state)
	for itemIndex := range items {
		d := items[itemIndex]
		if d.key == "series" && !slices.Contains(cfg.Indexedtypes, "tvSeries") {
			cfg.Indexedtypes = append(cfg.Indexedtypes, "tvSeries", "tvMiniSeries")
		}

		if d.qualityKind == "video" && wizardDefaultLang(d, state.Groups[d.key].Name) == "de" &&
			!slices.Contains(cfg.Indexedlanguages, "DE") {
			cfg.Indexedlanguages = append(cfg.Indexedlanguages, "DE")
		}
	}

	return cfg
}

func renderWizardImdb(state wizardState) gomponents.Node {
	rec := wizardRecommendedImdb(state)

	check := func(name, label, hint string, on bool) gomponents.Node {
		return html.Div(
			html.Class("form-check"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input"),
				html.ID(logger.JoinStrings("wizImdb", name)),
				html.Name(logger.JoinStrings("wizard_imdb_", name)),
				html.Value("1"),
				gomponents.If(on, html.Checked()),
			),
			html.Label(
				html.Class("form-check-label"),
				html.For(logger.JoinStrings("wizImdb", name)),
				gomponents.Text(label),
			),
			html.Div(html.Class("form-text mt-0"), gomponents.Text(hint)),
		)
	}

	return html.Div(html.Class("card mb-3"), html.Div(
		html.Class("card-body"),
		html.H5(html.Class("card-title"), gomponents.Text("IMDb database (movies & series)")),
		html.P(html.Class("small text-muted"), gomponents.Text(
			"A local copy of IMDb's title lists matches releases to movies and series without asking a service. It is imported by init_imdb (System Tools) on its schedule.",
		)),
		// The form is there (no box ticked still saves).
		html.Input(html.Type("hidden"), html.Name("wizard_imdb"), html.Value("1")),
		html.Label(html.Class("form-label mb-1"), gomponents.Text("Title types")),
		wizardImdbChecks("wizard_imdb_types", wizardImdbTypes, rec.Indexedtypes),
		html.Label(
			html.Class("form-label mb-1 mt-2"),
			gomponents.Text("Regions of alternate titles"),
		),
		wizardImdbChecks("wizard_imdb_regions", wizardImdbRegions, rec.Indexedlanguages),
		html.Div(
			html.Class("mb-2"),
			html.Input(
				html.Type("text"),
				html.Class("form-control form-control-sm"),
				html.Name("wizard_imdb_regions"),
				html.Placeholder("Other regions, e.g. MX, KR"),
				html.Value(logger.JoinStringsSep(wizardImdbOther(rec.Indexedlanguages), ", ")),
			),
			html.Div(
				html.Class("form-text"),
				gomponents.Text(
					"IMDb's two-letter country codes (GB, not UK). No region ticked: all regions.",
				),
			),
		),
		check(
			"full",
			"Full index",
			"Also ratings and more details; bigger database.",
			rec.Indexfull,
		),
		check(
			"memory",
			"Import in memory",
			"Much faster import, but needs 1-4 GB RAM while it runs.",
			rec.UseMemory,
		),
	))
}

// wizardImdbChecks are the boxes of a list of choices, ticked as in on.
func wizardImdbChecks(name string, choices [][2]string, on []string) gomponents.Node {
	boxes := make([]gomponents.Node, 0, len(choices))

	for chIndex := range choices {
		ch := &choices[chIndex]

		id := logger.JoinStrings(
			"wiz",
			strings.NewReplacer("\\", "", "_", "").Replace(logger.JoinStrings(name, ch[0])),
		)

		boxes = append(boxes, html.Div(
			html.Class("form-check form-check-inline"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input"),
				html.ID(id),
				html.Name(name),
				html.Value(ch[0]),
				gomponents.If(slices.Contains(on, ch[0]), html.Checked()),
			),
			html.Label(html.Class("form-check-label small"), html.For(id), gomponents.Text(ch[1]),
				html.Span(html.Class("text-muted ms-1"), gomponents.Text(ch[0]))),
		))
	}

	return html.Div(html.Class("mb-1"), gomponents.Group(boxes))
}

// wizardImdbOther are the regions that aren't one of the boxes.
func wizardImdbOther(regions []string) []string {
	var out []string

	for regionIndex := range regions {
		r := regions[regionIndex]
		if !slices.ContainsFunc(wizardImdbRegions, func(ch [2]string) bool { return ch[0] == r }) {
			out = append(out, r)
		}
	}

	return out
}

// wizardSaveImdb stores the IMDb import settings of the form.
func wizardSaveImdb(c *gin.Context) error {
	if _, ok := c.GetPostForm("wizard_imdb"); !ok {
		if _, ok := c.GetPostForm("wizard_imdb_types"); !ok {
			return nil
		}
	}

	// Ticked boxes and comma separated text; UK is IMDb's GB.
	split := func(field string) []string {
		var out []string

		items := c.PostFormArray(field)
		for itemIndex := range items {
			f := items[itemIndex]
			for v := range strings.SplitSeq(f, ",") {
				if v = strings.TrimSpace(v); strings.EqualFold(v, "UK") {
					v = "GB"
				}

				if v != "" && !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
		}

		return out
	}

	size := 12000000
	if old := config.GetSettingsImdb(); old != nil && old.ImdbIDSize > 0 {
		size = old.ImdbIDSize
	}

	return config.UpdateCfgEntryAny(config.ImdbConfig{
		Indexedtypes:     split("wizard_imdb_types"),
		Indexedlanguages: split("wizard_imdb_regions"),
		Indexfull:        c.PostForm("wizard_imdb_full") != "",
		UseMemory:        c.PostForm("wizard_imdb_memory") != "",
		ImdbIDSize:       size,
	})
}
