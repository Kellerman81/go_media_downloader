package api

import (
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Users page's shared parts of media groups (account_shares): an
// account sees a folder of a picture group, or the movies, series, ... of
// a group matching a genre, years or a list, without the whole group.

var shareKindLabels = map[string]string{
	"folder": "Folder (with its subfolders)",
	"genre":  "Genre",
	"year":   "Years (2005 or 1990-1999)",
	"list":   "List",
}

// shareGroupKinds are the filters a media group offers.
func shareGroupKinds(group string) []string {
	if strings.HasPrefix(group, config.PicturePrefix) {
		return []string{"folder"}
	}

	if g := libGroupByName(group); g != nil {
		if g.Kind.Genre == "" {
			return []string{"year", "list"}
		}

		return []string{"genre", "year", "list"}
	}

	return nil
}

// shareGroups are the media groups shares can be given of.
func shareGroups() []string {
	var out []string

	for _, g := range libraryGroups() {
		out = append(out, g.Name)
	}

	for _, g := range config.GetSettingsPictureAll() {
		if g.Name != "" {
			out = append(out, config.PicturePrefix+g.Name)
		}
	}

	return out
}

// pictureRoots are the folders of a picture group (data and upload paths).
func pictureRoots(group string) []string {
	g := config.GetSettingsPicture(strings.TrimPrefix(group, config.PicturePrefix))
	if g == nil {
		return nil
	}

	var out []string

	for i := range g.Data {
		if p := g.Data[i].CfgPath; p != nil && p.Path != "" {
			out = append(out, path.Clean(p.Path))
		}
	}

	for i := range g.DataImport {
		if p := g.DataImport[i].CfgPath; p != nil && p.Path != "" {
			out = append(out, path.Clean(p.Path))
		}
	}

	return out
}

// shareValueOptions are suggestions for a share's value.
func shareValueOptions(group, kind string) []string {
	switch kind {
	case "folder":
		roots := pictureRoots(group)
		seen := make(map[string]bool)

		var out []string

		add := func(d string) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}

		for _, r := range roots {
			add(r)
		}

		for _, d := range database.PictureFolders(strings.TrimPrefix(group, config.PicturePrefix)) {
			// The folder and its parents below a root: each is an album.
			for d = path.Clean(d); !slices.Contains(roots, d) && d != "/" && d != "."; d = path.Dir(d) {
				if !slices.ContainsFunc(
					roots,
					func(r string) bool { return strings.HasPrefix(d, r+"/") },
				) {
					break
				}

				add(d)
			}
		}

		slices.Sort(out)

		return out

	case "genre":
		if g := libGroupByName(group); g != nil {
			return libGenres(g)
		}

	case "list":
		if g := libGroupByName(group); g != nil {
			return g.Lists
		}
	}

	return nil
}

// validShare checks a share and returns its value as stored.
func validShare(group, kind, value string) (string, string) {
	value = strings.TrimSpace(value)

	switch {
	case !slices.Contains(shareGroups(), group):
		return "", "Unknown media group."
	case !slices.Contains(shareGroupKinds(group), kind):
		return "", "This filter isn't available for the group."
	case value == "":
		return "", "Enter a value."
	}

	switch kind {
	case "folder":
		value = path.Clean(value)
		if !slices.ContainsFunc(
			pictureRoots(group),
			func(r string) bool { return value == r || strings.HasPrefix(value, r+"/") },
		) {
			return "", "The folder must be one of the group's folders or below one."
		}

	case "year":
		if _, _, ok := shareYears(value); !ok {
			return "", "Years are a year (2005) or a range (1990-1999, 2010-, -1980)."
		}

	case "list":
		if g := libGroupByName(group); g == nil || !containsFold(g.Lists, value) {
			return "", "The group has no such list."
		}
	}

	return value, ""
}

// renderUserShares is the card of an account's shares.
func renderUserShares(csrf string, u *database.User, alert string) gomponents.Node {
	shares := database.AccountSharesOf(u.Username)

	rows := make([]gomponents.Node, 0, len(shares))
	for _, s := range shares {
		whole := slices.ContainsFunc(
			u.Groups(),
			func(g string) bool { return strings.EqualFold(g, s.MediaGroup) },
		)

		rows = append(rows, html.Tr(
			html.Td(gomponents.Text(s.MediaGroup)),
			html.Td(gomponents.Text(shareKindLabels[s.Kind])),
			html.Td(
				html.Class("font-monospace small text-break"),
				gomponents.Text(s.Value),
				gomponents.If(
					whole,
					html.Span(
						html.Class("badge bg-secondary ms-2"),
						html.Title("The account has the whole group; the share has no effect"),
						gomponents.Text("whole group"),
					),
				),
			),
			html.Td(
				html.Class("text-end"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					html.Title("Remove"),
					hx.Post(
						"/api/admin/users/shares/delete",
					),
					hx.Vals(
						`{"user": `+jsString(
							u.Username,
						)+`, "id": "`+strconv.FormatUint(
							uint64(s.ID),
							10,
						)+`"}`,
					),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#userShares"),
					hx.Swap("outerHTML"),
					html.I(html.Class("fa-solid fa-trash")),
				),
			),
		))
	}

	shareable := shareGroups()
	groups := make([]gomponents.Node, 0, len(shareable))

	for _, g := range shareable {
		groups = append(
			groups,
			html.Option(
				html.Value(g),
				html.Data("kinds", strings.Join(shareGroupKinds(g), " ")),
				gomponents.Text(g),
			),
		)
	}

	kinds := make([]gomponents.Node, 0, len(database.AccountShareKinds))
	for _, k := range database.AccountShareKinds {
		kinds = append(kinds, html.Option(html.Value(k), gomponents.Text(shareKindLabels[k])))
	}

	// hx-swap is inherited from the form (outerHTML): the datalist keeps itself.
	suggest := gomponents.Group(
		[]gomponents.Node{hx.Get("/api/admin/users/share-values"), hx.Swap("innerHTML")},
	)

	return html.Div(
		html.ID("userShares"),
		html.Class("card mt-3"),
		html.Div(
			html.Class("card-body"),
			html.H5(html.Class("card-title"), gomponents.Text("Shared parts of media groups")),
			html.P(html.Class("small text-muted"), gomponents.Text(
				"Besides its whole media groups, the account sees these parts: a folder of a picture group (an album, or a whole root folder), "+
					"or the titles of a group matching a genre, years or a list. Values of one filter are alternatives; different filters must all match. "+
					"Adding media, the calendar, WebDAV and games need the whole group.",
			)),
			gomponents.Raw(alert),
			gomponents.If(len(rows) > 0, html.Table(
				html.Class("table table-sm align-middle"),
				html.THead(
					html.Tr(
						html.Th(gomponents.Text("Group")),
						html.Th(gomponents.Text("Filter")),
						html.Th(gomponents.Text("Value")),
						html.Th(),
					),
				),
				html.TBody(gomponents.Group(rows)),
			)),
			html.Form(
				html.Class("row g-2 align-items-end"),
				hx.Post("/api/admin/users/shares"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#userShares"),
				hx.Swap("outerHTML"),
				html.Input(html.Type("hidden"), html.Name("user"), html.Value(u.Username)),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label small"),
						html.For("shareGroup"),
						gomponents.Text("Group"),
					),
					html.Select(
						html.Class("form-select form-select-sm"),
						html.ID("shareGroup"),
						html.Name("group"),
						gomponents.Group(groups),
						gomponents.Attr("onchange", "userShareKinds()"),
						suggest,
						hx.Trigger("change, load"),
						hx.Target("#shareValues"),
						hx.Include("#shareGroup, #shareKind"),
					),
				),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label small"),
						html.For("shareKind"),
						gomponents.Text("Filter"),
					),
					html.Select(
						html.Class("form-select form-select-sm"),
						html.ID("shareKind"),
						html.Name("kind"),
						gomponents.Group(kinds),
						suggest,
						hx.Trigger("change"),
						hx.Target("#shareValues"),
						hx.Include("#shareGroup, #shareKind"),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label small"),
						html.For("shareValue"),
						gomponents.Text("Value"),
					),
					html.Input(
						html.Type("text"),
						html.Class("form-control form-control-sm"),
						html.ID("shareValue"),
						html.Name("value"),
						gomponents.Attr(
							"list",
							"shareValues",
						),
						html.Required(),
						gomponents.Attr("autocomplete", "off"),
					),
					html.DataList(html.ID("shareValues")),
				),
				html.Div(
					html.Class("col-md-2"),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-sm btn-primary w-100"),
						html.I(html.Class("fa-solid fa-plus me-1")),
						gomponents.Text("Share"),
					),
				),
			),
			// Only the filters of the chosen group (pictures: folder).
			html.Script(gomponents.Raw(`function userShareKinds() {
	var g = document.getElementById('shareGroup'), k = document.getElementById('shareKind');
	var ok = (g.selectedOptions[0].dataset.kinds || '').split(' ');
	Array.prototype.forEach.call(k.options, function (o) { o.hidden = o.disabled = ok.indexOf(o.value) < 0; });
	if (ok.indexOf(k.value) < 0) { k.value = ok[0]; }
}
userShareKinds();`)),
		),
	)
}

// HandleUserShareValues answers the suggestions of a share's value as
// datalist options (/admin/users/share-values?group=&kind=).
func HandleUserShareValues(c *gin.Context) {
	group, kind := c.Query("group"), c.Query("kind")

	opts := make([]gomponents.Node, 0)
	if slices.Contains(shareGroupKinds(group), kind) {
		for _, v := range shareValueOptions(group, kind) {
			opts = append(opts, html.Option(html.Value(v)))
		}
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(gomponents.Group(opts)))
}

// userOfShareForm is the account a share form is for.
func userOfShareForm(c *gin.Context) *database.User {
	name := c.PostForm("user")

	u, err := database.GetUserByName(&name)
	if err != nil || u == nil || u.ID == 0 {
		return nil
	}

	return u
}

// HandleUserShareAdd adds a share (/admin/users/shares: user, group, kind,
// value).
func HandleUserShareAdd(c *gin.Context) {
	u := userOfShareForm(c)
	if u == nil {
		c.String(http.StatusOK, renderAlert("The account no longer exists.", "warning"))

		return
	}

	alert := ""

	value, problem := validShare(c.PostForm("group"), c.PostForm("kind"), c.PostForm("value"))
	switch {
	case problem != "":
		alert = renderAlert(problem, "warning")
	default:
		if err := database.AddAccountShare(
			u.Username,
			c.PostForm("group"),
			c.PostForm("kind"),
			value,
		); err != nil {
			alert = renderAlert("Not added: "+err.Error(), "danger")
		}

		clearShareCache()
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderUserShares(getCSRFToken(c), u, alert)))
}

// HandleUserShareDelete removes a share (/admin/users/shares/delete: user,
// id).
func HandleUserShareDelete(c *gin.Context) {
	u := userOfShareForm(c)
	if u == nil {
		c.String(http.StatusOK, renderAlert("The account no longer exists.", "warning"))

		return
	}

	if id, err := strconv.ParseUint(c.PostForm("id"), 10, 64); err == nil {
		database.DeleteAccountShare(u.Username, uint(id))
		clearShareCache()
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderUserShares(getCSRFToken(c), u, "")))
}

// shareSummary lists an account's shares for the Users table.
func shareSummary(shares []database.AccountShare) string {
	parts := make([]string, 0, len(shares))
	for _, s := range shares {
		parts = append(parts, s.MediaGroup+" ("+s.Kind+": "+s.Value+")")
	}

	return strings.Join(parts, ", ")
}
