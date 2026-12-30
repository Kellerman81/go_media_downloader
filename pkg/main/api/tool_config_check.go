package api

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/newznab"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The config check (System -> Config Check) looks for settings that keep
// the downloader from working: dangling references, missing folders and
// programs, keys the configured media need, groups that can't search or
// sort in, and (on request) indexers and download clients that don't
// answer.

// configFinding is one result of the config check.
type configFinding struct {
	Area    string
	Level   string // error, warning, ok
	Subject string
	Message string
	Fix     string // page to correct it
}

const (
	checkError   = "error"
	checkWarning = "warning"
	checkOK      = "ok"
)

// configCheckKinds are the media kinds of the configured groups (video,
// music, audiobook, book, comic: the kinds the wizard's tools name).
func configCheckKinds() map[string]bool {
	kinds := make(map[string]bool)

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		switch cfgp.IsType {
		case config.MediaTypeMovie, config.MediaTypeSeries:
			kinds["video"] = true
		case config.MediaTypeMusic:
			kinds["music"] = true
		case config.MediaTypeAudiobook:
			kinds["audiobook"] = true
		case config.MediaTypeBook:
			kinds["book"] = true
		case config.MediaTypeComic:
			kinds["comic"] = true
		}

		return nil
	})

	return kinds
}

// configCheckGroups are the configured media groups, sorted by name.
func configCheckGroups() []*config.MediaTypeConfig {
	var out []*config.MediaTypeConfig

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		out = append(out, cfgp)
		return nil
	})

	slices.SortFunc(
		out,
		func(a, b *config.MediaTypeConfig) int { return strings.Compare(a.NamePrefix, b.NamePrefix) },
	)

	return out
}

// checkConfigIssues are the problems found while loading the config.
func checkConfigIssues() []configFinding {
	items := config.Issues()
	out := make([]configFinding, 0, len(items))

	for itemIndex := range items {
		is := items[itemIndex]

		out = append(out, configFinding{
			Area:    "Configuration",
			Level:   checkError,
			Subject: "config.toml",
			Message: is,
			Fix:     "/admin/config/media",
		})
	}

	return out
}

// checkFolder reports a folder that is missing, no folder or not writable.
func checkFolder(area, subject, dir, fix string, write bool) configFinding {
	f := configFinding{Area: area, Subject: subject, Fix: fix}

	st, err := os.Stat(dir)

	switch {
	case dir == "":
		f.Level, f.Message = checkError, "No folder set."
	case err != nil:
		f.Level, f.Message = checkError, logger.JoinStrings(
			dir,
			": the folder doesn't exist or can't be read (",
			err.Error(),
			").",
		)

	case !st.IsDir():
		f.Level, f.Message = checkError, logger.JoinStrings(dir, " is a file, not a folder.")
	case write && !testPathPermissions(dir):
		f.Level, f.Message = checkError, logger.JoinStrings(
			dir,
			": the downloader can't write into it.",
		)

	default:
		f.Level, f.Message = checkOK, dir
	}

	return f
}

// checkMediaGroups checks every media group: its library and import
// folders, and for the kinds that search, its lists and quality.
func checkMediaGroups() []configFinding {
	var out []configFinding

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		subject := cfgp.NamePrefix
		searches := cfgp.IsType != config.MediaTypePicture && cfgp.IsType != config.MediaTypeGame

		if len(cfgp.Data) == 0 {
			out = append(out, configFinding{
				Area:    "Media groups",
				Level:   checkError,
				Subject: subject,
				Fix:     "/admin/config/media",
				Message: "No library folder (data): downloads can't be sorted in and the Library stays empty.",
			})
		}

		for dataIndex := range cfgp.Data {
			if p := cfgp.Data[dataIndex].CfgPath; p != nil {
				out = append(
					out,
					checkFolder(
						"Paths",
						logger.JoinStrings(subject, " library (", p.Name, ")"),
						p.Path,
						"/admin/config/paths",
						true,
					),
				)
			}
		}

		for dataImportIndex := range cfgp.DataImport {
			if p := cfgp.DataImport[dataImportIndex].CfgPath; p != nil {
				out = append(
					out,
					checkFolder(
						"Paths",
						logger.JoinStrings(subject, " import (", p.Name, ")"),
						p.Path,
						"/admin/config/paths",
						true,
					),
				)
			}
		}

		if !searches {
			continue
		}

		if !slices.ContainsFunc(
			cfgp.Lists,
			func(l config.MediaListsConfig) bool { return l.Enabled },
		) {
			out = append(out, configFinding{
				Area:    "Media groups",
				Level:   checkWarning,
				Subject: subject,
				Fix:     "/admin/config/media",
				Message: "No enabled list: nothing new is added or searched automatically.",
			})
		}

		q := config.GetSettingsQuality(cfgp.TemplateQuality)
		if q == nil {
			continue // a dangling reference, reported with the configuration
		}

		if !slices.ContainsFunc(
			q.Indexer,
			func(qi config.QualityIndexerConfig) bool { return qi.CfgIndexer != nil && qi.CfgIndexer.Enabled },
		) {
			out = append(out, configFinding{
				Area:    "Media groups",
				Level:   checkWarning,
				Subject: logger.JoinStrings(subject, " (quality ", q.Name, ")"),
				Fix:     "/admin/config/quality",
				Message: "The quality has no enabled indexer: the group can't search for releases.",
			})
		}

		protocols := make(map[string]bool)

		qis := q.Indexer
		for qiIndex := range qis {
			qi := qis[qiIndex]
			if qi.CfgIndexer == nil || !qi.CfgIndexer.Enabled {
				continue
			}

			torrent := qi.CfgIndexer.Torrent()

			protocols[map[bool]string{true: "torrent", false: "usenet"}[torrent]] = true

			if d := qi.CfgDownloader; d != nil && d.DlType != "drone" &&
				providers.IsTorrentClient(d.DlType) != torrent {
				out = append(out, configFinding{
					Area:    "Media groups",
					Level:   checkError,
					Subject: logger.JoinStrings(subject, " (quality ", q.Name, ")"),
					Fix:     "/admin/config/quality",
					Message: logger.JoinStrings(
						"Indexer ",
						qi.TemplateIndexer,
						" finds ",
						map[bool]string{true: "torrents", false: "Usenet releases"}[torrent],
						" but goes to ",
						qi.TemplateDownloader,
						" (",
						d.DlType,
						"), which can't take them. Set protocol of the indexer if it is guessed wrong.",
					),
				})
			}
		}

		if p := strings.ToLower(q.PreferProtocol); p != "" && len(protocols) > 0 && !protocols[p] {
			out = append(out, configFinding{
				Area:    "Media groups",
				Level:   checkWarning,
				Subject: logger.JoinStrings(subject, " (quality ", q.Name, ")"),
				Fix:     "/admin/config/quality",
				Message: logger.JoinStrings(
					"prefer_protocol is ",
					p,
					" but no enabled indexer of the quality finds ",
					p,
					" releases.",
				),
			})
		}

		items := q.Indexer
		for itemIndex := range items {
			qi := items[itemIndex]
			if qi.CfgIndexer != nil && qi.CfgIndexer.Enabled && qi.CfgDownloader == nil {
				out = append(out, configFinding{
					Area:    "Media groups",
					Level:   checkError,
					Subject: logger.JoinStrings(subject, " (quality ", q.Name, ")"),
					Fix:     "/admin/config/quality",
					Message: logger.JoinStrings(
						"Indexer ",
						qi.TemplateIndexer,
						" has no download client: found releases can't be downloaded.",
					),
				})
			}
		}
	}

	return out
}

// checkTools reports the programs the configured media need and don't find.
func checkTools(ctx context.Context) []configFinding {
	kinds := configCheckKinds()

	var out []configFinding

	items := wizardCheckTools(ctx, nil)
	for itemIndex := range items {
		r := items[itemIndex]
		need, why := "", ""

		if r.tool.need != nil {
			need, why = r.tool.need(kinds)
		}

		if need == "" || need == "optional" {
			continue
		}

		f := configFinding{
			Area:    "Programs",
			Subject: r.tool.label,
			Fix:     "/admin/config/general",
		}

		switch {
		case r.path != "":
			f.Level, f.Message = checkOK, strings.TrimSpace(
				logger.JoinStrings(r.path, " ", r.version),
			)

		case need == "required":
			f.Level, f.Message = checkError, logger.JoinStrings("Not found. ", why, ".")
		default:
			f.Level, f.Message = checkWarning, logger.JoinStrings("Not found. ", why, ".")
		}

		if r.path == "" && r.hint != "" {
			f.Message = logger.JoinStrings(
				f.Message,
				" Found ",
				r.hint,
				": set it in the general settings.",
			)
		}

		out = append(out, f)
	}

	return out
}

// checkServices reports keys and settings the configured media need.
func checkServices() []configFinding {
	g := config.GetSettingsGeneral()
	kinds := configCheckKinds()

	var (
		out    []configFinding
		movies bool
	)

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		movies = movies || cfgp.IsType == config.MediaTypeMovie
		return nil
	})

	add := func(level, subject, msg, fix string) {
		out = append(
			out,
			configFinding{Area: "Services", Level: level, Subject: subject, Message: msg, Fix: fix},
		)
	}

	if movies && g.TheMovieDBApiKey == "" {
		add(
			checkWarning,
			"TMDb",
			"No API key (themoviedb_apikey): movie details, covers and collections come only from the other sources.",
			"/admin/config/general",
		)
	}

	if movies && g.MovieMetaSourceOmdb && g.OmdbAPIKey == "" {
		add(
			checkWarning,
			"OMDb",
			"movie_meta_source_omdb is on but there's no omdb_apikey.",
			"/admin/config/general",
		)
	}

	trakt := false

	config.RangeSettingsList(func(_ string, l *config.ListsConfig) {
		trakt = trakt || strings.HasPrefix(strings.ToLower(l.ListType), "trakt")
	})

	if trakt && g.TraktClientID == "" {
		add(
			checkError,
			"Trakt",
			"Trakt lists are configured but there's no trakt_client_id.",
			"/admin/config/general",
		)
	}

	if g.SchedulerDisabled {
		add(
			checkWarning,
			"Scheduler",
			"scheduler_disabled is on: no job runs by itself (searches, list imports, sorting in).",
			"/admin/config/general",
		)
	}

	if kinds["video"] {
		if database.Getdb(true) == nil ||
			database.Getdatarow[int](
				true,
				"SELECT count(*) FROM (SELECT 1 FROM imdb_titles LIMIT 1)",
			) == 0 {
			add(
				checkWarning,
				"IMDb database",
				"Empty or missing: releases are matched to movies and series only through the online services. Run init_imdb (Job Management -> imdb).",
				"/admin/jobmanagement",
			)
		} else {
			add(checkOK, "IMDb database", "Has titles.", "")
		}
	}

	return out
}

// checkClients reports missing indexers and download clients and, with
// live, those that don't answer.
func checkClients(ctx context.Context, live bool) []configFinding {
	var out []configFinding

	kinds := configCheckKinds()
	searches := kinds["video"] || kinds["music"] || kinds["audiobook"] || kinds["book"] ||
		kinds["comic"]

	indexers := config.GetSettingsIndexerAll()
	if searches &&
		!slices.ContainsFunc(indexers, func(i config.IndexersConfig) bool { return i.Enabled }) {
		out = append(out, configFinding{
			Area:    "Indexers",
			Level:   checkError,
			Subject: "Indexers",
			Fix:     "/admin/config/indexers",
			Message: "No enabled indexer: nothing can be searched.",
		})
	}

	clients := config.GetSettingsDownloaderAll()
	if searches &&
		!slices.ContainsFunc(clients, func(d config.DownloaderConfig) bool { return d.Enabled }) {
		out = append(out, configFinding{
			Area:    "Download clients",
			Level:   checkError,
			Subject: "Download clients",
			Fix:     "/admin/config/downloader",
			Message: "No enabled download client: found releases can't be downloaded.",
		})
	}

	if !live {
		return out
	}

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)

	result := func(f configFinding, err error) {
		if err != nil {
			f.Level, f.Message = checkError, logger.JoinStrings("No connection: ", err.Error())
		} else {
			f.Level, f.Message = checkOK, "Connected."
		}

		mu.Lock()

		out = append(out, f)
		mu.Unlock()
	}

	for indexerIndex := range indexers {
		ind := indexers[indexerIndex]
		if !ind.Enabled || !ind.Searchable(false) {
			continue
		}

		wg.Go(func() {
			tctx, cancel := context.WithTimeout(ctx, wizardTestTimeout)
			defer cancel()

			p := newznab.NewProvider(newznab.ProviderConfig{
				IndexerName: "config-check", BaseURL: ind.URL, APIKey: ind.Apikey,
				CustomAPI: ind.Customapi, CustomURL: ind.Customurl, Enabled: true,
			})
			result(
				configFinding{
					Area:    "Indexers",
					Subject: ind.Name,
					Fix:     "/admin/config/indexers",
				},
				p.TestConnection(tctx),
			)
		})
	}

	for clientIndex := range clients {
		dl := clients[clientIndex]
		if !dl.Enabled || dl.DlType == "" || dl.DlType == "drone" {
			continue
		}

		wg.Go(func() {
			tctx, cancel := context.WithTimeout(ctx, wizardTestTimeout)
			defer cancel()

			result(
				configFinding{
					Area:    "Download clients",
					Subject: dl.Name,
					Fix:     "/admin/config/downloader",
				},
				wizardTestDownloaderConnection(
					tctx,
					dl.DlType,
					dl.Hostname,
					dl.Port,
					dl.Username,
					dl.Password,
				),
			)
		})
	}

	wg.Wait()

	slices.SortFunc(out, func(a, b configFinding) int {
		return strings.Compare(
			logger.JoinStrings(a.Area, "\x00", a.Subject),
			logger.JoinStrings(b.Area, "\x00", b.Subject),
		)
	})

	return out
}

// runConfigCheck runs every check; live adds the connection tests.
func runConfigCheck(ctx context.Context, live bool) []configFinding {
	out := checkConfigIssues()

	out = append(out, checkMediaGroups()...)
	out = append(out, checkTools(ctx)...)
	out = append(out, checkServices()...)
	out = append(out, checkClients(ctx, live)...)
	out = append(out, checkSettingValues()...)
	out = append(out, checkGPUEncoder(ctx)...)

	return out
}

func adminPageConfigCheck(c *gin.Context) {
	csrf := getCSRFToken(c)

	var buf strings.Builder

	page(c, "Config Check", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-clipboard-check",
			"Config Check",
			"Looks for settings that keep the downloader from working: references to entries that don't exist, missing folders and programs, "+
				"keys the configured media need, media groups that can't search or sort in, and indexers and download clients that don't answer. "+
				"It also checks single settings: naming and notification templates, regexes, scheduler intervals and cron entries, "+
				"switched-on services without their key, indexer and download client settings and limits, the fields each notification type needs, "+
				"qualities (wanted values, cutoff, indexers, ranking) and paths (extensions, presort and move folders, permissions).",
		),
		html.Form(
			html.Class("d-flex flex-wrap align-items-center gap-3 mb-3"),
			hx.Post("/admin/config-check"),
			hx.Target("#configCheckResult"),
			hx.Headers(wizardCSRFHeader(csrf)),
			gomponents.Attr("hx-indicator", "#configCheckSpin"),
			html.Div(
				html.Class("form-check"),
				html.Input(
					html.Class("form-check-input"),
					html.Type("checkbox"),
					html.ID("configCheckLive"),
					html.Name("live"),
					html.Value("1"),
					html.Checked(),
				),
				html.Label(html.Class("form-check-label"), html.For("configCheckLive"),
					gomponents.Text("Test the connections to the indexers and download clients")),
			),
			html.Button(html.Type("submit"), html.Class("btn btn-primary"),
				html.I(html.Class("fa-solid fa-play me-1")), gomponents.Text("Run the check")),
			html.Span(
				html.ID("configCheckSpin"),
				html.Class("htmx-indicator spinner-border spinner-border-sm"),
			),
		),
		// The spinner shows while the check runs (htmx sets htmx-request).
		html.StyleEl(
			gomponents.Raw(
				"#configCheckSpin{display:none}#configCheckSpin.htmx-request{display:inline-block}",
			),
		),
		html.Div(html.ID("configCheckResult")),
		html.P(
			html.Class("small text-muted mt-3"),
			gomponents.Text(
				"Every connection (services, servers, indexers, clients, lists, folders) is tried under ",
			),
			html.A(html.Href("/admin/connection-check"), gomponents.Text("Connection Check")),
			gomponents.Text(", the metadata services in detail under "),
			html.A(html.Href("/admin/service-health"), gomponents.Text("Service Health")),
			gomponents.Text(", free space and disk speed under "),
			html.A(html.Href("/admin/storage-health"), gomponents.Text("Storage Health")),
			gomponents.Text("."),
		),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleConfigCheck runs the config check and answers the result table.
func HandleConfigCheck(c *gin.Context) {
	findings := runConfigCheck(c.Request.Context(), c.PostForm("live") == "1")

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, renderComponentToString(renderConfigCheck(findings)))
}

func renderConfigCheck(findings []configFinding) gomponents.Node {
	count := make(map[string]int)
	for findingIndex := range findings {
		f := findings[findingIndex]
		count[f.Level]++
	}

	badge := map[string]string{
		checkError:   "bg-danger",
		checkWarning: "bg-warning text-dark",
		checkOK:      "bg-success",
	}
	label := map[string]string{checkError: "Problem", checkWarning: "Warning", checkOK: "OK"}

	summary := "No problems found."
	switch {
	case count[checkError] > 0:
		summary = "Problems that keep parts of the downloader from working: fix them first."
	case count[checkWarning] > 0:
		summary = "No problems, but some warnings."
	}

	rows := make([]gomponents.Node, 0, len(findings))
	order := []string{checkError, checkWarning, checkOK}

	for orderIndex := range order {
		level := order[orderIndex]
		for findingIndex2 := range findings {
			f := findings[findingIndex2]
			if f.Level != level {
				continue
			}

			rows = append(rows, html.Tr(
				html.Td(
					html.Span(
						html.Class(logger.JoinStrings("badge ", badge[f.Level])),
						gomponents.Text(label[f.Level]),
					),
				),
				html.Td(gomponents.Text(f.Area)),
				html.Td(html.Class("text-break"), gomponents.Text(f.Subject)),
				html.Td(html.Class("text-break"), gomponents.Text(f.Message)),
				html.Td(gomponents.If(
					f.Fix != "" && f.Level != checkOK,
					html.A(
						html.Class("btn btn-sm btn-outline-secondary"),
						html.Href(f.Fix),
						gomponents.Text("Fix"),
					),
				)),
			))
		}
	}

	alert := "success"
	if count[checkError] > 0 {
		alert = "danger"
	} else if count[checkWarning] > 0 {
		alert = "warning"
	}

	return html.Div(
		createAlert(summary, alert),
		html.Div(
			html.Class("table-responsive"),
			html.Table(
				html.Class("table table-sm align-middle"),
				html.THead(html.Tr(
					html.Th(gomponents.Text("Result")),
					html.Th(gomponents.Text("Area")),
					html.Th(
						gomponents.Text("What"),
					),
					html.Th(gomponents.Text("Details")),
					html.Th(),
				)),
				html.TBody(gomponents.Group(rows)),
			),
		),
	)
}
