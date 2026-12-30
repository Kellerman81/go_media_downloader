package api

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Exports (Library Tasks): the [[export]] entries with their last run and
// a Run now button.

// exportSourceText describes an export's source.
func exportSourceText(e *config.ExportConfig) string {
	s := e.Source

	switch e.Source {
	case "database":
		if len(e.SourceGroups) > 0 {
			s = logger.JoinStrings(s, ": ", logger.JoinStringsSep(e.SourceGroups, ", "))
		}

	case "media_lists":
		s = logger.JoinStrings(s, ": ", logger.JoinStringsSep(e.SourceLists, ", "))
	case "list":
		s = logger.JoinStrings(s, ": ", e.SourceList)
	case "playlist":
		s = logger.JoinStrings(s, ": ", e.SourcePlaylist)
	}

	if e.Source != "database" && e.Source != "media_lists" {
		return s
	}

	var f []string

	if e.SourceFilter != "" && e.SourceFilter != "all" {
		f = append(f, e.SourceFilter)
	}

	parts := []struct {
		label  string
		values []string
	}{{"genres", e.FilterGenres}, {"years", e.FilterYears}, {"people", e.FilterPeople}, {"folders", e.FilterFolders}}
	for partIndex := range parts {
		part := parts[partIndex]
		if len(part.values) > 0 {
			f = append(
				f,
				logger.JoinStrings(part.label, " ", logger.JoinStringsSep(part.values, " or ")),
			)
		}
	}

	if e.FilterRating != "" {
		r := logger.JoinStrings("rating ", e.FilterRating)
		if e.FilterRatingBy == "site" {
			r = logger.JoinStrings(r, " (site)")
		}

		f = append(f, r)
	}

	if e.FilterWatched != "" {
		f = append(f, logger.JoinStrings(e.FilterWatched, " by ", cmp.Or(e.FilterAccount, "admin")))
	}

	if len(f) > 0 {
		s = logger.JoinStrings(s, " (", logger.JoinStringsSep(f, "; "), ")")
	}

	return s
}

// exportTargetText describes an export's target.
func exportTargetText(e *config.ExportConfig) string {
	switch e.Target {
	case "list":
		return logger.JoinStrings("list: ", e.TargetList)
	case "csv", "json", "letterboxd", "m3u", "pls":
		return logger.JoinStrings(e.Target, ": ", e.TargetFile)
	case "plex_playlist", "jellyfin_playlist":
		return logger.JoinStrings(e.Target, ": ", e.PlaylistName)
	}

	return e.Target
}

// exportResultText describes a run.
func exportResultText(r utils.ExportResult) gomponents.Node {
	if r.Time.IsZero() {
		return html.Span(html.Class("text-muted"), gomponents.Text("never run"))
	}

	text := logger.JoinStrings(
		r.Time.Format("2006-01-02 15:04"),
		": ",
		strconv.Itoa(r.Source),
		" titles, ",
		strconv.Itoa(r.Added),
		" added, ",
		strconv.Itoa(r.Removed),
		" removed",
	)
	if r.NotFound > 0 {
		text = logger.JoinStrings(
			text,
			", ",
			strconv.Itoa(r.NotFound),
			" not on the target's server/service",
		)
	}

	if r.Error != "" {
		return html.Span(
			html.Class("text-danger"),
			gomponents.Text(logger.JoinStrings(text, " - ", r.Error)),
		)
	}

	return gomponents.Text(text)
}

func renderExportsTable(csrf string) gomponents.Node {
	exports := config.GetSettingsExportAll()
	if len(exports) == 0 {
		return html.P(html.Class("text-muted"), gomponents.Text("No exports configured yet."))
	}

	states := utils.ExportStates()
	rows := make([]gomponents.Node, 0, len(exports))

	for exportIndex := range exports {
		e := &exports[exportIndex]

		interval := e.Interval
		if interval == "" {
			interval = "by hand"
		}

		rows = append(rows, html.Tr(
			html.Td(
				html.Strong(gomponents.Text(e.Name)),
				gomponents.If(
					!e.Enabled,
					html.Span(html.Class("badge bg-secondary ms-2"), gomponents.Text("off")),
				),
			),
			html.Td(gomponents.Text(e.MediaType)),
			html.Td(html.Class("text-break"), gomponents.Text(exportSourceText(e))),
			html.Td(
				html.Class("text-break"),
				gomponents.Text(
					logger.JoinStrings(exportTargetText(
						e,
					), " (", map[bool]string{true: "sync", false: "add"}[e.Mode == "sync"], ")"),
				),
			),
			html.Td(gomponents.Text(interval)),
			html.Td(html.Class("small"), exportResultText(states[e.Name])),
			html.Td(html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-primary"),
				gomponents.If(!e.Enabled, html.Disabled()),
				hx.Post("/admin/exports/run"),
				hx.Vals(string(jsonValue(map[string]string{"name": e.Name}))),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#exportsTable"),
				hx.Swap("innerHTML"),
				gomponents.Attr("hx-indicator", "#exportsSpin"),
				html.I(html.Class("fa-solid fa-play me-1")),
				gomponents.Text("Run now"),
			)),
		))
	}

	return html.Div(html.Class("table-responsive"), html.Table(
		html.Class("table table-sm align-middle"),
		html.THead(html.Tr(
			html.Th(
				gomponents.Text("Export"),
			),
			html.Th(gomponents.Text("Type")),
			html.Th(gomponents.Text("Source")),
			html.Th(
				gomponents.Text("Target"),
			),
			html.Th(gomponents.Text("Interval")),
			html.Th(gomponents.Text("Last run")),
			html.Th(),
		)),
		html.TBody(gomponents.Group(rows)),
	))
}

func adminPageExports(c *gin.Context) {
	csrf := getCSRFToken(c)

	var buf strings.Builder

	page(c, "Exports", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-file-export",
			"Exports",
			"Movies or series exported to Trakt, TMDB, Plex or Jellyfin lists, files, playlist files (M3U, PLS) and media server playlists. "+
				"Exports with an interval run by themselves (job Run Exports, checked every 15 minutes).",
		),
		html.P(
			html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href("/admin/config/export"),
				html.I(html.Class("fa-solid fa-gear me-1")),
				gomponents.Text("Configure exports"),
			),
			html.Span(
				html.ID("exportsSpin"),
				html.Class("htmx-indicator spinner-border spinner-border-sm ms-2"),
			),
			html.StyleEl(
				gomponents.Raw(
					"#exportsSpin{display:none}#exportsSpin.htmx-request{display:inline-block}",
				),
			),
		),
		html.Div(html.ID("exportsTable"), renderExportsTable(csrf)),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleExportRun runs an export now (/admin/exports/run: name) and answers
// the table.
func HandleExportRun(c *gin.Context) {
	var alert string

	if e := utils.FindExport(c.PostForm("name")); e == nil {
		alert = renderAlert("Unknown export.", "warning")
	} else if !e.Enabled {
		alert = renderAlert("The export is switched off.", "warning")
	} else {
		// Not the request's context: leaving the page doesn't stop it.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		if _, err := utils.RunExport(ctx, e); err != nil {
			alert = renderAlert(logger.JoinStrings(e.Name, ": ", err.Error()), "danger")
		} else {
			alert = renderAlert(logger.JoinStrings(e.Name, ": done."), "success")
		}
	}

	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		logger.JoinStrings(alert, renderComponentToString(renderExportsTable(getCSRFToken(c)))),
	)
}
