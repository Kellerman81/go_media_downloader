package api

import (
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
	"rating": "Rating (6.5- or 5.5-9)",
	"list":   "List",
	// Single titles (shareItemKinds): the value is an id, entered by
	// picking a suggestion ("Title (2001) #123").
	"title":      "Single title",
	"collection": "Collection (movies)",
	"artist":     "Artist (music)",
	"author":     "Author",
}

// shareItemKinds are the share kinds naming single titles.
var shareItemKinds = []string{"title", "collection", "artist", "author"}

// shareGroupKinds are the filters a media group offers.
func shareGroupKinds(group string) []string {
	if strings.HasPrefix(group, config.PicturePrefix) {
		return []string{"folder"}
	}

	g := libGroupByName(group)
	if g == nil {
		return nil
	}

	var out []string

	if g.Kind.Genre != "" {
		out = append(out, "genre")
	}

	out = append(out, "year")

	if len(g.Kind.RatingFilters) > 0 {
		out = append(out, "rating")
	}

	out = append(out, "list", "title")

	switch g.Kind.Type {
	case "movie":
		out = append(out, "collection")
	case "album":
		out = append(out, "artist")
	case "audiobook", "book":
		out = append(out, "author")
	}

	return out
}

// shareGroups are the media groups shares can be given of.
func shareGroups() []string {
	var out []string

	items := libraryGroups()
	for itemIndex := range items {
		g := items[itemIndex]

		out = append(out, g.Name)
	}

	values := config.GetSettingsPictureAll()
	for valueIndex := range values {
		g := values[valueIndex]
		if g.Name != "" {
			out = append(out, logger.JoinStrings(config.PicturePrefix, g.Name))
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

	for dataIndex := range g.Data {
		if p := g.Data[dataIndex].CfgPath; p != nil && p.Path != "" {
			out = append(out, path.Clean(p.Path))
		}
	}

	for dataImportIndex := range g.DataImport {
		if p := g.DataImport[dataImportIndex].CfgPath; p != nil && p.Path != "" {
			out = append(out, path.Clean(p.Path))
		}
	}

	return out
}

// shareItemQuery is the query of a single-title kind's values in the
// group: rows of (id, label), the label containing the search; "" when the
// kind doesn't fit the group.
func shareItemQuery(g *libGroup, kind string) string {
	k := g.Kind
	lists := logger.JoinStrings(
		"e.listname COLLATE NOCASE IN (?",
		strings.Repeat(", ?", len(g.Lists)-1),
		")",
	)

	switch {
	case kind == "title":
		return logger.JoinStrings(
			"SELECT db_id AS id, title || CASE WHEN year > 0 THEN ' (' || year || ')' ELSE '' END || ",
			"CASE WHEN sub <> '' THEN ' - ' || sub ELSE '' END AS label FROM (SELECT ",
			k.Select,
			" FROM ",
			k.From,
			" WHERE ",
			lists,
			") GROUP BY db_id HAVING label LIKE ? ORDER BY label COLLATE NOCASE",
		)

	case kind == "collection" && k.Type == "movie":
		return logger.JoinStrings(
			"SELECT d.collection_id AS id, d.collection_name AS label FROM movies e INNER JOIN dbmovies d ON d.id = e.dbmovie_id ",
			"WHERE ",
			lists,
			" AND d.collection_id > 0 AND d.collection_name LIKE ? GROUP BY d.collection_id ORDER BY label COLLATE NOCASE",
		)

	case kind == "artist" && k.Type == "album":
		return logger.JoinStrings(
			"SELECT ar.id, ar.name AS label FROM albums e INNER JOIN dbalbum_artists daa ON daa.dbalbum_id = e.dbalbum_id ",
			"INNER JOIN dbartists ar ON ar.id = daa.dbartist_id WHERE ",
			lists,
			" AND ar.name LIKE ? GROUP BY ar.id ORDER BY label COLLATE NOCASE",
		)

	case kind == "author" && k.Type == "audiobook":
		return logger.JoinStrings(
			"SELECT au.id, au.name AS label FROM audiobooks e INNER JOIN dbaudiobook_authors daa ON daa.dbaudiobook_id = e.dbaudiobook_id ",
			"INNER JOIN dbauthors au ON au.id = daa.dbauthor_id WHERE ",
			lists,
			" AND au.name LIKE ? GROUP BY au.id ORDER BY label COLLATE NOCASE",
		)

	case kind == "author" && k.Type == "book":
		return logger.JoinStrings(
			"SELECT au.id, au.name AS label FROM books e INNER JOIN dbbooks d ON d.id = e.dbbook_id ",
			"INNER JOIN dbauthors au ON au.id = d.dbauthor_id WHERE ",
			lists,
			" AND au.name LIKE ? GROUP BY au.id ORDER BY label COLLATE NOCASE",
		)
	}

	return ""
}

// shareItem is a single title, collection, artist or author of a group.
type shareItem struct {
	ID    uint   `db:"id"`
	Label string `db:"label"`
}

// shareItems are the group's values of a single-title kind whose label
// contains search (at most limit; 0: all), or the one with the id (id > 0).
func shareItems(group, kind, search string, id uint, limit int) []shareItem {
	g := libGroupByName(group)
	if g == nil || len(g.Lists) == 0 {
		return nil
	}

	query := shareItemQuery(g, kind)
	if query == "" {
		return nil
	}

	args := make([]any, 0, len(g.Lists)+2)
	items := g.Lists

	for itemIndex := range items {
		l := items[itemIndex]

		args = append(args, l)
	}

	args = append(args, logger.JoinStrings("%", likeEscape(search), "%"))
	query = strings.Replace(query, " LIKE ?", " LIKE ? ESCAPE '\\'", 1)

	if id > 0 {
		query = logger.JoinStrings("SELECT id, label FROM (", query, ") WHERE id = ?")

		args = append(args, id)
	} else if limit > 0 {
		query = logger.JoinStrings(query, " LIMIT ", strconv.Itoa(limit))
	}

	return database.StructscanT[shareItem](false, 16, query, args...)
}

// shareItemValue is "Title (2001) #123" as a suggestion shows it.
func shareItemValue(it *shareItem) string {
	return logger.JoinStrings(it.Label, " #", strconv.FormatUint(uint64(it.ID), 10))
}

// shareItemID reads the id of a single-title value: "… #123" or "123".
func shareItemID(value string) uint {
	if i := strings.LastIndex(value, "#"); i >= 0 {
		value = value[i+1:]
	}

	n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}

	return uint(n)
}

// shareValueLabel shows a share's value: the name of a single title.
func shareValueLabel(s *database.AccountShare) string {
	if !slices.Contains(shareItemKinds, s.Kind) {
		return s.Value
	}

	if items := shareItems(s.MediaGroup, s.Kind, "", shareItemID(s.Value), 0); len(items) > 0 {
		return shareItemValue(&items[0])
	}

	return logger.JoinStrings("#", s.Value, " (not in the group any more)")
}

// shareValueOptions are suggestions for a share's value (search: what was
// typed, for the single-title kinds).
func shareValueOptions(group, kind, search string) []string {
	if slices.Contains(shareItemKinds, kind) {
		items := shareItems(
			group,
			kind,
			strings.TrimSpace(search[:strings.LastIndex(logger.JoinStrings(search, "#"), "#")]),
			0,
			50,
		)

		out := make([]string, 0, len(items))
		for itemIndex := range items {
			out = append(out, shareItemValue(&items[itemIndex]))
		}

		return out
	}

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

		for rootIndex := range roots {
			r := roots[rootIndex]
			add(r)
		}

		picturegroup := strings.TrimPrefix(group, config.PicturePrefix)
		values := database.PictureFolders(&picturegroup)

		for valueIndex := range values {
			d := values[valueIndex]
			// The folder and its parents below a root: each is an album.
			for d = path.Clean(d); !slices.Contains(roots, d) && d != "/" && d != "."; d = path.Dir(d) {
				if !slices.ContainsFunc(
					roots,
					func(r string) bool { return strings.HasPrefix(d, logger.JoinStrings(r, "/")) },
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
			func(r string) bool { return value == r || strings.HasPrefix(value, logger.JoinStrings(r, "/")) },
		) {
			return "", "The folder must be one of the group's folders or below one."
		}

	case "year":
		if _, _, ok := shareYears(value); !ok {
			return "", "Years are a year (2005) or a range (1990-1999, 2010-, -1980)."
		}

	case "rating":
		if _, _, ok := config.ExportRatingRange(value); !ok {
			return "", "A rating is a range: 5.5-9, 6.5- (from) or -4 (up to)."
		}

	case "list":
		if g := libGroupByName(group); g == nil || !containsFold(g.Lists, value) {
			return "", "The group has no such list."
		}

	case "title", "collection", "artist", "author":
		id := shareItemID(value)
		if id == 0 || len(shareItems(group, kind, "", id, 0)) == 0 {
			return "", "Pick one of the suggestions: the group has nothing with this id."
		}

		return strconv.FormatUint(uint64(id), 10), ""
	}

	return value, ""
}

// renderUserShares is the card of an account's shares.
func renderUserShares(csrf string, u *database.User, alert string) gomponents.Node {
	shares := database.AccountSharesOf(&u.Username)

	rows := make([]gomponents.Node, 0, len(shares))
	for shareIndex := range shares {
		s := shares[shareIndex]
		whole := slices.ContainsFunc(
			u.Groups(),
			func(g string) bool { return strings.EqualFold(g, s.MediaGroup) },
		)

		rows = append(rows, html.Tr(
			html.Td(gomponents.Text(s.MediaGroup)),
			html.Td(gomponents.Text(shareKindLabels[s.Kind])),
			html.Td(
				html.Class("font-monospace small text-break"),
				gomponents.Text(shareValueLabel(&s)),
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
						"/admin/users/shares/delete",
					),
					hx.Vals(
						logger.JoinStrings(`{"user": `, jsString(
							u.Username,
						), `, "id": "`, strconv.FormatUint(
							uint64(s.ID),
							10,
						), `"}`),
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

	for shareableIndex := range shareable {
		g := shareable[shareableIndex]

		groups = append(
			groups,
			html.Option(
				html.Value(g),
				html.Data("kinds", logger.JoinStringsSep(shareGroupKinds(g), " ")),
				gomponents.Text(g),
			),
		)
	}

	kinds := make([]gomponents.Node, 0, len(database.AccountShareKinds))
	items := database.AccountShareKinds

	for itemIndex := range items {
		k := items[itemIndex]

		kinds = append(kinds, html.Option(html.Value(k), gomponents.Text(shareKindLabels[k])))
	}

	// hx-swap is inherited from the form (outerHTML): the datalist keeps itself.
	suggest := gomponents.Group(
		[]gomponents.Node{hx.Get("/admin/users/share-values"), hx.Swap("innerHTML")},
	)

	return html.Div(
		html.ID("userShares"),
		html.Class("card mt-3"),
		html.Div(
			html.Class("card-body"),
			html.H5(html.Class("card-title"), gomponents.Text("Shared parts of media groups")),
			html.P(html.Class("small text-muted"), gomponents.Text(
				"Besides its whole media groups, the account sees these parts: a folder of a picture group (an album, or a whole root folder), "+
					"the titles of a group matching a genre, years or a list, or single titles: a movie, series, album, audiobook or book, "+
					"a movie collection, an artist or an author (type and pick a suggestion). "+
					"Values of one filter are alternatives; different filters must all match, except that single titles, collections, artists and authors "+
					"are alternatives of each other. "+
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
				hx.Post("/admin/users/shares"),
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
						// The single titles are suggested as they are typed.
						hx.Get("/admin/users/share-values"),
						hx.Swap("innerHTML"),
						hx.Trigger("input changed delay:300ms"),
						hx.Target("#shareValues"),
						hx.Include("#shareGroup, #shareKind, #shareValue"),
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
		items := shareValueOptions(group, kind, c.Query("value"))
		for itemIndex := range items {
			v := items[itemIndex]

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
		postgroup := c.PostForm("group")
		postkind := c.PostForm("kind")

		if err := database.AddAccountShare(
			&u.Username,
			&postgroup,
			&postkind,
			&value,
		); err != nil {
			alert = renderAlert(logger.JoinStrings("Not added: ", err.Error()), "danger")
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
		uid := uint(id)
		database.DeleteAccountShare(&u.Username, &uid)
		clearShareCache()
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderUserShares(getCSRFToken(c), u, "")))
}

// shareSummary lists an account's shares for the Users table.
func shareSummary(shares []database.AccountShare) string {
	parts := make([]string, 0, len(shares))
	for shareIndex := range shares {
		s := shares[shareIndex]

		parts = append(
			parts,
			logger.JoinStrings(s.MediaGroup, " (", s.Kind, ": ", shareValueLabel(&s), ")"),
		)
	}

	return logger.JoinStringsSep(parts, ", ")
}
