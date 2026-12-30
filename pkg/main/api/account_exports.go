package api

import (
	"cmp"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// My Account → Exports: the m3u and pls exports offered to accounts
// (for_accounts), built when the account downloads one, with the file
// paths as its computer reaches the server's folders. The account maps
// each server folder once; the page proposes a mapping from the address
// it reached the server under and its system (\\host\folder on Windows,
// smb://host/folder elsewhere).

const (
	exportPathMapKey   = "export_path_map"   // "server=target" lines
	exportPathStyleKey = "export_path_style" // auto, windows, posix
)

// accountExports are the exports the account may download: offered to
// accounts, a playlist, and every media group of it seen completely (a
// playlist source only by its owner).
func accountExports(acc *userAccess) []config.ExportConfig {
	var out []config.ExportConfig

	items := config.GetSettingsExportAll()
	for itemIndex := range items {
		e := items[itemIndex]
		if !e.ForAccounts || !utils.ExportIsPlaylist(&e) || acc.Name == "" {
			continue
		}

		if !acc.Admin() {
			if e.Source == "playlist" {
				owner, _, _ := strings.Cut(e.SourcePlaylist, "/")
				if !strings.EqualFold(owner, acc.Name) {
					continue
				}
			}

			groups := utils.ExportGroups(&e)
			if len(groups) == 0 || slices.ContainsFunc(groups, func(g string) bool {
				return !acc.AllowsGroup(g) || acc.sharesOf(g) != nil
			}) {
				continue
			}
		}

		out = append(out, e)
	}

	return out
}

// exportServerFolders are the data folders of the exports' media groups.
func exportServerFolders(exports []config.ExportConfig) []string {
	var out []string

	for exportIndex := range exports {
		groups := utils.ExportGroups(&exports[exportIndex])
		for groupIndex := range groups {
			m := config.GetSettingsMedia(groups[groupIndex])
			if m == nil {
				continue
			}

			data := m.Data
			for dataIndex := range data {
				d := data[dataIndex]
				if d.CfgPath != nil && d.CfgPath.Path != "" &&
					!slices.Contains(out, d.CfgPath.Path) {
					out = append(out, d.CfgPath.Path)
				}
			}
		}
	}

	slices.Sort(out)

	return out
}

// exportPathProposal is a guess where the browser's computer finds a
// server folder: a share named like the folder on the host the browser
// reached the server under.
func exportPathProposal(c *gin.Context, folder string) string {
	host := c.Request.Host
	if h, _, ok := strings.Cut(host, ":"); ok && !strings.Contains(h, "]") {
		host = h
	}

	base := path.Base(strings.ReplaceAll(strings.TrimRight(folder, `/\`), `\`, "/"))

	if strings.Contains(c.GetHeader("User-Agent"), "Windows") {
		return logger.JoinStrings(`\\`, host, `\`, base)
	}

	return logger.JoinStrings("smb://", host, "/", base)
}

// accountExportMap is the account's mapping by server folder.
func accountExportMap(user string) map[string]string {
	out := make(map[string]string)

	lines := strings.Split(database.GetUserSetting(new(user), new(string(exportPathMapKey))), "\n")
	for lineIndex := range lines {
		line := lines[lineIndex]
		if from, to, ok := strings.Cut(
			line,
			"=",
		); ok && strings.TrimSpace(from) != "" &&
			strings.TrimSpace(to) != "" {
			out[strings.TrimSpace(from)] = strings.TrimSpace(to)
		}
	}

	return out
}

// renderAccountExports is the account page's Exports tab (nil without an
// export for the account).
func renderAccountExports(c *gin.Context, acc *userAccess, csrf string) gomponents.Node {
	exports := accountExports(acc)
	if len(exports) == 0 {
		return nil
	}

	saved := accountExportMap(acc.Name)
	style := cmp.Or(database.GetUserSetting(&acc.Name, new(string(exportPathStyleKey))), "auto")

	rows := make([]gomponents.Node, 0)
	proposed := false

	fList := exportServerFolders(exports)
	for elementIndex := range fList {
		v, ok := saved[fList[elementIndex]]
		if !ok {
			v, proposed = exportPathProposal(c, fList[elementIndex]), true
		}

		id := logger.JoinStrings("exp-map-", strconv.Itoa(elementIndex))

		rows = append(rows, html.Tr(
			html.Td(
				html.Class("small text-break"),
				html.Label(html.For(id), html.Code(gomponents.Text(fList[elementIndex]))),
			),
			html.Td(
				html.Input(html.Type("hidden"), html.Name("from"), html.Value(fList[elementIndex])),
				html.Input(
					html.Class("form-control form-control-sm"),
					html.ID(id),
					html.Name("to"),
					html.Value(v),
				),
			),
		))
	}

	styles := make([]gomponents.Node, 0)
	oList := [][2]string{
		{"auto", t("Automatic")},
		{"windows", "Windows (\\)"},
		{"posix", "Linux, macOS (/)"},
	}

	for oIndex := range oList {
		o := &oList[oIndex]

		styles = append(
			styles,
			html.Option(
				html.Value(o[0]),
				gomponents.If(o[0] == style, html.Selected()),
				gomponents.Text(o[1]),
			),
		)
	}

	links := make([]gomponents.Node, 0, len(exports))
	for exportIndex := range exports {
		e := exports[exportIndex]

		links = append(links, html.A(
			html.Class("list-group-item list-group-item-action d-flex align-items-center gap-2"),
			html.Href(logger.JoinStrings("/account/export?name=", url.QueryEscape(e.Name))),
			gomponents.Attr("download"),
			html.I(html.Class("fa-solid fa-download text-primary")),
			html.Span(html.Class("flex-grow-1"), gomponents.Text(e.Name)),
			html.Span(
				html.Class("small text-muted"),
				gomponents.Text(logger.JoinStrings(e.MediaType, " · ", e.Target)),
			),
		))
	}

	return html.Div(
		html.P(html.Class("text-muted small"), gomponents.Text(t(
			"Playlists of the library to play on your own computer in the same network (VLC, foobar2000, Kodi, …). They are made when you download them, with the paths as your computer reaches the server's folders.",
		))),
		html.Div(html.Class("list-group mb-4"), gomponents.Group(links)),
		html.H6(gomponents.Text(t("Where your computer finds the server's folders"))),
		gomponents.If(proposed, html.P(html.Class("small text-warning-emphasis"), gomponents.Text(t(
			"The paths without a saved choice are guesses from the server's address: a share named like the folder. Check them (open one in your file manager) and save.",
		)))),
		html.Form(
			html.Method("post"),
			html.Action("/account/exports"),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Div(html.Class("table-responsive"), html.Table(
				html.Class("table table-sm align-middle"),
				html.THead(
					html.Tr(
						html.Th(gomponents.Text(t("Folder on the server"))),
						html.Th(gomponents.Text(t("On your computer"))),
					),
				),
				html.TBody(rows...),
			)),
			html.Div(
				html.Class("d-flex flex-wrap gap-2 align-items-end"),
				html.Div(
					html.Label(
						html.Class("form-label small mb-1"),
						html.For("exp-style"),
						gomponents.Text(t("Path style")),
					),
					html.Select(
						append(
							[]gomponents.Node{
								html.Class("form-select form-select-sm"),
								html.ID("exp-style"),
								html.Name("style"),
							},
							styles...)...),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-primary"),
					gomponents.Text(t("Save")),
				),
			),
		),
	)
}

// HandleAccountExportsSave stores the account's mapping (POST
// /account/exports: from and to in pairs, style).
func HandleAccountExportsSave(c *gin.Context) {
	acc := accessOf(c)
	if len(accountExports(acc)) == 0 {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	from, to := c.PostFormArray("from"), c.PostFormArray("to")

	var lines []string

	for fromIndex := range from {
		if fromIndex < len(to) && strings.TrimSpace(from[fromIndex]) != "" &&
			strings.TrimSpace(to[fromIndex]) != "" {
			lines = append(
				lines,
				logger.JoinStrings(
					strings.TrimSpace(from[fromIndex]),
					"=",
					strings.TrimSpace(to[fromIndex]),
				),
			)
		}
	}

	style := c.PostForm("style")
	if style != "windows" && style != "posix" {
		style = "auto"
	}

	if err := database.SetUserSettings(&acc.Name, map[string]string{
		exportPathMapKey:   logger.JoinStringsSep(lines, "\n"),
		exportPathStyleKey: style,
	}); err != nil {
		c.String(http.StatusInternalServerError, err.Error())

		return
	}

	c.Redirect(http.StatusSeeOther, "/account#acc-exports")
}

// HandleAccountExport sends an export's playlist built with the account's
// mapping (GET /account/export?name=).
func HandleAccountExport(c *gin.Context) {
	acc := accessOf(c)

	var e *config.ExportConfig

	items := accountExports(acc)
	for itemIndex := range items {
		x := items[itemIndex]
		if strings.EqualFold(x.Name, c.Query("name")) {
			e = &x

			break
		}
	}

	if e == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	var pathMap []string

	for from, to := range accountExportMap(acc.Name) {
		pathMap = append(pathMap, logger.JoinStrings(from, "=", to))
	}

	style := database.GetUserSetting(&acc.Name, new(string(exportPathStyleKey)))
	if len(pathMap) > 0 && style == "" {
		style = "auto"
	}

	body, err := utils.ExportPlaylist(c.Request.Context(), e, pathMap, style)
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("export", e.Name).
			Str("user", acc.Name).
			Msg("Account export")
		c.String(http.StatusInternalServerError, err.Error())

		return
	}

	ext, typ := ".m3u8", "audio/x-mpegurl"
	if e.Target == "pls" {
		ext, typ = ".pls", "audio/x-scpls"
	}

	c.Header(
		"Content-Disposition",
		attachment(logger.JoinStrings(cmp.Or(safeAlbumName(e.Name), "export"), ext)),
	)
	c.Data(http.StatusOK, logger.JoinStrings(typ, "; charset=utf-8"), body)
}
