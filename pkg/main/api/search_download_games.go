package api

import (
	"context"
	stdhtml "html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Search & Download page's Games section: search the indexers of a
// game group's quality for a game of a system, see every release with its
// fit, and send one to the download client
// (/admin/searchdownload/games, /admin/searchdownload/games/download). A
// sent release becomes a wanted game being downloaded, so the import moves
// it into the collection.

// renderGameSearchDownload is the section (nil without game groups).
func renderGameSearchDownload(csrf string) gomponents.Node {
	all := config.GetSettingsGameAll()
	if len(all) == 0 {
		return nil
	}

	groups := make(map[string][]map[string]string, len(all))
	groupOpts := make([]gomponents.Node, 0, len(all))

	for allIndex := range all {
		name := all[allIndex].Name

		systems := gameWantSystems(name)
		if len(systems) == 0 {
			continue
		}

		opts := make([]map[string]string, 0, len(systems))
		for systemIndex := range systems {
			s := systems[systemIndex]

			opts = append(opts, map[string]string{"id": s.ID, "title": s.Title})
		}

		groups[name] = opts
		groupOpts = append(groupOpts, html.Option(html.Value(name), gomponents.Text(name)))
	}

	return html.Div(
		html.ID("sdGameCard"),
		html.Class("card mt-4"),
		html.Div(html.Class("card-header"),
			html.H5(html.Class("card-title mb-0"),
				html.I(html.Class("fa-solid fa-gamepad me-2")), gomponents.Text("Games"),
			),
		),
		html.Div(html.Class("card-body"),
			gomponents.If(len(groupOpts) == 0, html.Div(
				html.Class("alert alert-warning small"),
				gomponents.Text(
					"No game group has a quality profile with indexers and accepted systems (wanted_system).",
				),
			)),
			html.Form(
				html.ID("sdGameForm"),
				html.Class("row g-2 align-items-end"),
				hx.Post("/admin/searchdownload/games"),
				hx.Target("#sdGameResults"),
				hx.Swap("innerHTML"),
				hx.Headers(wizardCSRFHeader(csrf)),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label"),
						html.For("sdGameGroup"),
						gomponents.Text("Game group"),
					),
					html.Select(
						html.ID("sdGameGroup"),
						html.Class("form-select"),
						html.Name("group"),
						gomponents.Group(groupOpts),
					),
				),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label"),
						html.For("sdGameSystem"),
						gomponents.Text("System"),
					),
					html.Select(
						html.ID("sdGameSystem"),
						html.Class("form-select"),
						html.Name("system"),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("sdGameTitle"),
						gomponents.Text("Game title"),
					),
					html.Input(
						html.ID("sdGameTitle"),
						html.Class("form-control"),
						html.Name("title"),
						html.Type("search"),
						html.Required(),
					),
				),
				html.Div(html.Class("col-md-2 d-grid"),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						html.I(
							html.Class("fa-solid fa-magnifying-glass me-1"),
						),
						gomponents.Text("Search"),
					),
				),
			),
			html.Div(html.ID("sdGameResults"), html.Class("mt-3")),
		),
		html.Script(gomponents.Raw(logger.JoinStrings(`
(function () {
	var systems = `, string(jsonValue(groups)), `;
	var group = document.getElementById('sdGameGroup'), system = document.getElementById('sdGameSystem');
	if (!group) { return; }
	function fill() {
		system.innerHTML = '';
		(systems[group.value] || []).forEach(function (s) {
			var o = document.createElement('option'); o.value = s.id; o.textContent = s.title; system.appendChild(o);
		});
	}
	group.addEventListener('change', fill);
	fill();
})();`))),
	)
}

// HandleGameSearchDownload searches the indexers for a game and lists the
// releases (/admin/searchdownload/games: group, system, title).
func HandleGameSearchDownload(c *gin.Context) {
	g := config.GetSettingsGame(c.PostForm("group"))
	system, title := c.PostForm("system"), strings.TrimSpace(c.PostForm("title"))

	if g == nil || system == "" || title == "" {
		c.String(
			http.StatusOK,
			renderAlert("Choose a game group, a system and a title.", "warning"),
		)

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	found, errs := games.SearchReleases(ctx, g, system, title)

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameReleases(g.Name, system, title, getCSRFToken(c), found, errs).Render(c.Writer)
}

func renderGameReleases(
	group, system, title, csrf string,
	found []games.GameRelease,
	errs []string,
) gomponents.Node {
	var alert gomponents.Node

	if len(errs) > 0 {
		alert = gomponents.Raw(renderAlert(logger.JoinStringsSep(errs, "; "), "warning"))
	}

	if len(found) == 0 {
		return gomponents.Group(
			[]gomponents.Node{alert, gomponents.Raw(renderAlert("No releases found.", "info"))},
		)
	}

	rows := make([]gomponents.Node, 0, len(found))

	for foundIndex := range found {
		r := found[foundIndex]
		fit := html.Span(html.Class("badge text-bg-success"), gomponents.Text("fits"))

		if r.Score < 0 {
			fit = html.Span(html.Class("badge text-bg-secondary"), gomponents.Text("doesn't fit"))
		}

		vals := jsonValue(map[string]string{
			"group": group, "system": system, "title": title,
			"indexer": r.Indexer, "release": r.Title, "url": r.DownloadURL,
			"category": r.Category, "size": strconv.FormatInt(r.Size, 10),
			"torrent": strconv.FormatBool(r.Torrent),
		})

		rows = append(rows, html.Tr(
			html.Td(html.Class("text-break"), gomponents.Text(r.Title)),
			html.Td(gomponents.Text(r.Indexer)),
			html.Td(html.Class("text-end text-nowrap"), gomponents.Text(formatFileSize(r.Size))),
			html.Td(fit),
			html.Td(html.Class("text-end"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-primary"),
					html.Title("Download"),
					hx.Post("/admin/searchdownload/games/download"),
					hx.Vals(string(vals)),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("closest td"),
					hx.Swap("innerHTML"),
					gomponents.If(
						r.Score < 0,
						hx.Confirm(
							"This release doesn't fit the game or its system. Download it anyway?",
						),
					),
					html.I(html.Class("fa-solid fa-download")),
				),
			),
		))
	}

	return gomponents.Group([]gomponents.Node{
		alert,
		html.Div(html.Class("table-responsive"),
			html.Table(html.Class("table table-sm align-middle"),
				html.THead(html.Tr(
					html.Th(gomponents.Text("Release")),
					html.Th(gomponents.Text("Indexer")),
					html.Th(html.Class("text-end"), gomponents.Text("Size")),
					html.Th(gomponents.Text("Fit")),
					html.Th(),
				)),
				html.TBody(rows...),
			),
		),
	})
}

// HandleGameSearchDownloadSend sends a release of the list to the download
// client (/admin/searchdownload/games/download).
func HandleGameSearchDownloadSend(c *gin.Context) {
	g := config.GetSettingsGame(c.PostForm("group"))
	if g == nil {
		c.String(http.StatusOK, renderAlert("Unknown game group", "warning"))

		return
	}

	size, _ := strconv.ParseInt(c.PostForm("size"), 10, 64)
	r := &games.GameRelease{
		Title:       c.PostForm("release"),
		Indexer:     c.PostForm("indexer"),
		DownloadURL: c.PostForm("url"),
		Category:    c.PostForm("category"),
		Size:        size,
		Torrent:     c.PostForm("torrent") == "true",
	}

	if err := games.DownloadGameRelease(
		g,
		new(c.PostForm("system")),
		new(strings.TrimSpace(c.PostForm("title"))),
		accName(accessOf(c)),
		r,
	); err != nil {
		c.String(
			http.StatusOK,
			logger.JoinStrings(
				`<span class="text-danger small">`,
				stdhtml.EscapeString(err.Error()),
				`</span>`,
			),
		)

		return
	}

	c.String(http.StatusOK, `<span class="badge text-bg-success">sent</span>`)
}
