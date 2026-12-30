package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/anilist"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/screenscraper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Connection Check (System): every connection the configuration uses,
// tried at once: the metadata services (Service Health's checks), media
// servers, indexers, download clients, notifications, list sources, the
// services of comics, games, photos, subtitles, lyrics and karaoke, and
// every folder of [[paths]]. The ones that fail are listed on top.

// connResult is one checked connection.
type connResult struct {
	Area, Name string
	Target     string // address (without its query) or folder
	Status     string // ok, warning, error, off
	Time       time.Duration
	Message    string
}

const (
	connOK      = "ok"
	connWarning = "warning"
	connError   = "error"
	connOff     = "off"
)

// connTimeout is how long one connection may take.
const connTimeout = 15 * time.Second

// connParallel is how many connections are tried at once.
const connParallel = 8

// redactURL is an address without its query and user info (API keys,
// passkeys, tokens).
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}

	u.RawQuery, u.User, u.Fragment = "", nil, ""

	return u.String()
}

// probeURL tries whether an address answers: any HTTP answer is reachable,
// one of 500 and above a warning (the service has a problem).
func probeURL(ctx context.Context, raw string) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return connError, err.Error()
	}

	req.Header.Set("User-Agent", "go_media_downloader connection check")

	client := &http.Client{Timeout: connTimeout}

	resp, err := client.Do(req)
	if err != nil {
		return connError, err.Error()
	}

	resp.Body.Close()

	if resp.StatusCode >= 500 {
		return connWarning, logger.JoinStrings(
			"Reachable, but the server answers ",
			resp.Status,
			".",
		)
	}

	return connOK, logger.JoinStrings("Reachable (HTTP ", strconv.Itoa(resp.StatusCode), ").")
}

// fromService converts a Service Health result.
func fromService(area string, s ServiceInfo) connResult {
	r := connResult{
		Area:    area,
		Name:    s.Name,
		Target:  redactURL(s.URL),
		Time:    s.ResponseTime,
		Message: s.ErrorMessage,
	}

	switch s.Status {
	case "online":
		r.Status = connOK
		if r.Message == "" {
			r.Message = "Answers."
		}

	case "disabled":
		r.Status = connOff
	default:
		r.Status = connError

		// Not set up (no key or token): nothing to reach.
		low := strings.ToLower(s.ErrorMessage)
		if strings.Contains(low, "none configured") || strings.Contains(low, "not configured") ||
			strings.Contains(low, "not initialized") || strings.Contains(low, "missing api key") {
			r.Status, r.Message = connOff, logger.JoinStrings("Not set up: ", s.ErrorMessage)
		}
	}

	return r
}

// connJob is one check to run.
type connJob struct {
	area, name, target string
	run                func(ctx context.Context) (string, string)
}

// urlJob checks that an address answers.
func urlJob(area, name, raw string) connJob {
	return connJob{
		area,
		name,
		redactURL(raw),
		func(ctx context.Context) (string, string) { return probeURL(ctx, raw) },
	}
}

// errJob runs a call whose error is the result.
func errJob(area, name, target string, call func(ctx context.Context) error) connJob {
	return connJob{area, name, target, func(ctx context.Context) (string, string) {
		if err := call(ctx); err != nil {
			return connError, err.Error()
		}

		return connOK, "Answers."
	}}
}

// folderJob checks a folder like Config Check does (exists, is a folder,
// writable).
func folderJob(area, name, dir string, write bool) connJob {
	return connJob{area, name, dir, func(context.Context) (string, string) {
		f := checkFolder(area, name, dir, "", write)
		if f.Level == checkOK {
			return connOK, logger.JoinStrings(
				"Exists",
				map[bool]string{true: " and is writable.", false: "."}[write],
			)
		}

		return connError, f.Message
	}}
}

// connectionJobs are the checks of everything the configuration uses
// besides Service Health's.
func connectionJobs() []connJob {
	g := config.GetSettingsGeneral()

	var jobs []connJob

	// Media servers.
	if g.PlexServerURL != "" && g.PlexToken != "" {
		if p := providers.GetPlex(); p != nil {
			jobs = append(
				jobs,
				errJob(
					"Media servers",
					"Plex",
					redactURL(g.PlexServerURL),
					func(ctx context.Context) error {
						_, err := p.MachineID(ctx, g.PlexServerURL, g.PlexToken)
						return err
					},
				),
			)
		}
	}

	srvs := []struct{ name, url, token string }{
		{"Jellyfin", g.JellyfinServerURL, g.JellyfinToken}, {"Emby", g.EmbyServerURL, g.EmbyToken},
	}
	for srvIndex := range srvs {
		srv := srvs[srvIndex]
		if srv.url == "" || srv.token == "" {
			continue
		}

		if p := providers.GetJellyfin(); p != nil {
			jobs = append(
				jobs,
				errJob(
					"Media servers",
					srv.name,
					redactURL(srv.url),
					func(ctx context.Context) error {
						_, err := p.ServerID(ctx, srv.url, srv.token)
						return err
					},
				),
			)
		}
	}

	// Download clients.
	dls := config.GetSettingsDownloaderAll()
	for dlIndex := range dls {
		dl := dls[dlIndex]
		if !dl.Enabled || dl.DlType == "drone" || dl.DlType == "" {
			continue
		}

		target := dl.Hostname
		if dl.Port > 0 {
			target = logger.JoinStrings(target, ":", strconv.Itoa(dl.Port))
		}

		jobs = append(
			jobs,
			errJob(
				"Download clients",
				logger.JoinStrings(dl.Name, " (", dl.DlType, ")"),
				redactURL(target),
				func(ctx context.Context) error {
					return wizardTestDownloaderConnection(
						ctx,
						dl.DlType,
						dl.Hostname,
						dl.Port,
						dl.Username,
						dl.Password,
					)
				},
			),
		)
	}

	// List sources with an address.
	items := config.GetSettingsListAll()
	for itemIndex := range items {
		l := items[itemIndex]
		if !l.Enabled {
			continue
		}

		if u := strings.TrimSpace(
			l.URL,
		); strings.HasPrefix(u, "http://") ||
			strings.HasPrefix(u, "https://") {
			jobs = append(
				jobs,
				urlJob("Lists", logger.JoinStrings(l.Name, " (", l.ListType, ")"), u),
			)
		}
	}

	// Comics, games, photos, subtitles, lyrics, speech, karaoke.
	if len(config.GetSettingsComicAll()) > 0 {
		jobs = append(
			jobs,
			urlJob("Comics", "Comic Vine", logger.JoinStrings(comicvine.APIURL, "/")),
			urlJob("Comics", "AniList", anilist.APIURL),
		)
	}

	if len(config.GetSettingsGameAll()) > 0 {
		if g.IGDBClientID != "" && g.IGDBClientSecret != "" {
			jobs = append(
				jobs,
				errJob("Games", "IGDB", igdb.APIURL, func(ctx context.Context) error {
					_, err := igdb.Get(g.IGDBClientID, g.IGDBClientSecret).
						Search(ctx, "test", nil, 1)
					return err
				}),
			)
		}

		if g.TheGamesDBKey != "" {
			jobs = append(
				jobs,
				errJob("Games", "TheGamesDB", thegamesdb.APIURL, func(ctx context.Context) error {
					_, _, err := thegamesdb.Get(g.TheGamesDBKey).Allowance(ctx)
					return err
				}),
			)
		}

		if g.ScreenScraperDevID != "" {
			jobs = append(
				jobs,
				urlJob("Games", "ScreenScraper", logger.JoinStrings(screenscraper.APIURL, "/")),
			)
		}
	}

	if len(config.GetSettingsPictureAll()) > 0 {
		if g.PhotoAIURL != "" {
			jobs = append(jobs, urlJob("Photos", "Photo AI (photo_ai_url)", g.PhotoAIURL))
		}

		if g.AIImageURL != "" {
			jobs = append(jobs, connJob{
				"Photos", "AI image editing (ai_image_url)", redactURL(g.AIImageURL),
				func(ctx context.Context) (string, string) {
					if ok, msg := aiImageCheck(ctx, g.AIImageURL, g.AIImageKey); !ok {
						return connError, msg
					}

					return connOK, "Answers."
				},
			})
		}

		if g.PhotoPlaceLookup == "osm" {
			jobs = append(
				jobs,
				urlJob(
					"Photos",
					"Nominatim (places)",
					"https://nominatim.openstreetmap.org/status",
				),
			)
		}
	}

	if g.OpenSubtitlesAPIKey != "" {
		jobs = append(
			jobs,
			urlJob("Player", "OpenSubtitles", opensubtitles.DefaultBaseURL+"/infos/formats"),
		)
	}

	if g.WhisperURL != "" {
		jobs = append(jobs, urlJob("Player", "Whisper (whisper_url)", g.WhisperURL))
	}

	if g.KaraokeSeparationURL != "" {
		jobs = append(
			jobs,
			urlJob("Player", "Karaoke separation (karaoke_separation_url)", g.KaraokeSeparationURL),
		)
	}

	if configCheckKinds()["music"] {
		jobs = append(
			jobs,
			urlJob("Player", "LRCLIB (lyrics)", "https://lrclib.net/api/search?q=test"),
			urlJob("Player", "LyricsOVH (lyrics)", "https://api.lyrics.ovh/v1/test/test"),
		)
	}

	// Folders: every [[paths]] entry and its presort and move folders.
	values := config.GetSettingsPathAll()
	for valueIndex := range values {
		p := values[valueIndex]

		jobs = append(jobs, folderJob("Folders", p.Name, p.Path, true))

		if p.Usepresort && p.PresortFolderPath != "" {
			jobs = append(
				jobs,
				folderJob(
					"Folders",
					logger.JoinStrings(p.Name, " (presort)"),
					p.PresortFolderPath,
					true,
				),
			)
		}

		if p.MoveReplaced && p.MoveReplacedTargetPath != "" {
			jobs = append(
				jobs,
				folderJob(
					"Folders",
					logger.JoinStrings(p.Name, " (replaced files)"),
					p.MoveReplacedTargetPath,
					true,
				),
			)
		}
	}

	jobs = append(
		jobs,
		folderJob(
			"Folders",
			"Cover and stream cache (cover_cache_dir)",
			filepath.Dir(filepath.Clean(coverCacheDir())),
			true,
		),
	)

	return jobs
}

// runConnectionCheck tries every connection, a few at once, and returns
// them sorted by area and name.
func runConnectionCheck(ctx context.Context) []connResult {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []connResult
	)

	add := func(r connResult) {
		mu.Lock()

		out = append(out, r)
		mu.Unlock()
	}

	// Service Health's checks: metadata services, indexers, notifications.
	wg.Go(func() {
		defer logger.HandlePanic()

		g := config.GetSettingsGeneral()
		kinds := configCheckKinds()

		res := performServiceHealthCheck(
			kinds["video"], g.TraktClientID != "", true, true,
			g.OmdbAPIKey != "", kinds["video"], g.TheMovieDBApiKey != "", kinds["video"], true,
			int(connTimeout.Seconds()), 1, false,
		)

		items := res.ServiceDetails
		for itemIndex2 := range items {
			s := items[itemIndex2]
			area := map[string]string{"Indexer": "Indexers", "Notification": "Notifications"}[s.Type]

			if area == "" {
				area = "Metadata services"
			}

			add(fromService(area, s))
		}
	})

	sem := make(chan struct{}, connParallel)

	items := connectionJobs()
	for itemIndex := range items {
		j := items[itemIndex]
		wg.Go(func() {
			defer logger.HandlePanic()

			sem <- struct{}{}
			defer func() { <-sem }()

			jctx, cancel := context.WithTimeout(ctx, connTimeout)
			defer cancel()

			start := time.Now()
			status, msg := j.run(jctx)

			add(
				connResult{
					Area:    j.area,
					Name:    j.name,
					Target:  j.target,
					Status:  status,
					Time:    time.Since(start),
					Message: msg,
				},
			)
		})
	}

	wg.Wait()

	order := []string{
		"Metadata services",
		"Media servers",
		"Indexers",
		"Download clients",
		"Notifications",
		"Lists",
		"Comics",
		"Games",
		"Photos",
		"Player",
		"Folders",
	}

	slices.SortFunc(out, func(a, b connResult) int {
		if d := slices.Index(order, a.Area) - slices.Index(order, b.Area); d != 0 {
			return d
		}

		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	return out
}

func adminPageConnectionCheck(c *gin.Context) {
	csrf := getCSRFToken(c)

	var buf strings.Builder

	page(c, "Connection Check", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-plug-circle-check",
			"Connection Check",
			logger.JoinStrings(
				"Tries every connection the configuration uses: metadata services, media servers, indexers, download clients, notifications, "+
					"list sources, the services of comics, games, photos, subtitles, lyrics and karaoke, and every folder. "+
					"The ones that fail are listed on top. Takes up to ",
				strconv.Itoa(
					int(connTimeout.Seconds()),
				),
				" seconds.",
			),
		),
		html.Div(
			html.Class("d-flex align-items-center gap-2 mb-3"),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-primary"),
				hx.Post("/admin/connection-check"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#connCheckResult"),
				gomponents.Attr("hx-indicator", "#connCheckSpin"),
				html.I(html.Class("fa-solid fa-play me-1")),
				gomponents.Text("Check all connections"),
			),
			html.Span(
				html.ID("connCheckSpin"),
				html.Class("htmx-indicator spinner-border spinner-border-sm"),
			),
			html.StyleEl(
				gomponents.Raw(
					"#connCheckSpin{display:none}#connCheckSpin.htmx-request{display:inline-block}",
				),
			),
		),
		html.Div(html.ID("connCheckResult")),
		html.P(html.Class("small text-muted mt-3"),
			gomponents.Text("Settings that can't work are listed by "),
			html.A(html.Href("/admin/config-check"), gomponents.Text("Config Check")),
			gomponents.Text(", free space and disk speed by "),
			html.A(html.Href("/admin/storage-health"), gomponents.Text("Storage Health")),
			gomponents.Text("."),
		),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleConnectionCheck runs the check and answers the result.
func HandleConnectionCheck(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, renderComponentToString(renderConnectionCheck(runConnectionCheck(ctx))))
}

var connBadges = map[string][2]string{
	connOK:      {"bg-success", "OK"},
	connWarning: {"bg-warning text-dark", "Warning"},
	connError:   {"bg-danger", "Error"},
	connOff:     {"bg-secondary", "Off"},
}

func renderConnectionCheck(results []connResult) gomponents.Node {
	var failed, warned []connResult

	counts := make(map[string]int)

	for resultIndex2 := range results {
		r := results[resultIndex2]
		counts[r.Status]++

		switch r.Status {
		case connError:
			failed = append(failed, r)
		case connWarning:
			warned = append(warned, r)
		}
	}

	var summary gomponents.Node

	switch {
	case len(failed)+len(warned) > 0:
		items := make([]gomponents.Node, 0, len(failed)+len(warned))
		values := slices.Concat(failed, warned)

		for valueIndex := range values {
			r := values[valueIndex]

			items = append(items, html.Li(
				html.Strong(gomponents.Text(logger.JoinStrings(r.Area, " · ", r.Name))),
				gomponents.Text(logger.JoinStrings(": ", r.Message)),
			))
		}

		level := map[bool]string{true: "alert-danger", false: "alert-warning"}[len(failed) > 0]

		summary = html.Div(
			html.Class(logger.JoinStrings("alert ", level)),
			html.H6(
				html.Class("alert-heading"),
				gomponents.Text(
					logger.JoinStrings(
						fmt.Sprintf("%d of %d connections fail", len(failed), len(results)),
						map[bool]string{true: fmt.Sprintf(", %d with a warning", len(warned)), false: ""}[len(warned) > 0],
					),
				),
			),
			html.Ul(html.Class("mb-0"), gomponents.Group(items)),
		)

	case len(results) == 0:
		summary = html.Div(
			html.Class("alert alert-info"),
			gomponents.Text("Nothing configured to check."),
		)

	default:
		summary = html.Div(
			html.Class("alert alert-success"),
			gomponents.Text(fmt.Sprintf("All %d connections work.", counts[connOK])),
		)
	}

	var (
		sections []gomponents.Node
		rows     []gomponents.Node
		area     string
	)

	flush := func() {
		if area == "" {
			return
		}

		sections = append(
			sections,
			html.H6(html.Class("mt-4 mb-2"), gomponents.Text(area)),
			html.Div(
				html.Class("table-responsive"),
				html.Table(
					html.Class("table table-sm align-middle"),
					html.Style("table-layout:fixed;min-width:720px"),
					html.THead(html.Tr(
						html.Th(html.Style("width:20%"), gomponents.Text("Connection")),
						html.Th(html.Style("width:28%"), gomponents.Text("Address or folder")),
						html.Th(
							html.Style("width:7%"),
							gomponents.Text("State"),
						),
						html.Th(html.Style("width:8%"), gomponents.Text("Time")),
						html.Th(gomponents.Text("Details")),
					)),
					html.TBody(gomponents.Group(rows)),
				),
			),
		)
		rows = nil
	}

	for resultIndex := range results {
		r := results[resultIndex]
		if r.Area != area {
			flush()

			area = r.Area
		}

		b := connBadges[r.Status]

		took := ""
		if r.Time > 0 {
			took = r.Time.Round(time.Millisecond).String()
		}

		rows = append(rows, html.Tr(
			html.Td(gomponents.Text(r.Name)),
			html.Td(html.Class("small text-break font-monospace"), gomponents.Text(r.Target)),
			html.Td(
				html.Span(html.Class(logger.JoinStrings("badge ", b[0])), gomponents.Text(b[1])),
			),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(took)),
			html.Td(html.Class("small text-break"), gomponents.Text(r.Message)),
		))
	}

	flush()

	return html.Div(summary, gomponents.Group(sections), html.P(html.Class("small text-muted mt-2"),
		gomponents.Text(fmt.Sprintf("Checked %s.", time.Now().Format("2006-01-02 15:04:05")))))
}
