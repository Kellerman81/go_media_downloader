package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// PhotosPage is the Photos page (/admin/photos?group=...).
func PhotosPage(c *gin.Context) {
	acc := accessOf(c)
	groups := photoGroups(acc)
	q := photoQueryOf(c.Request.URL.Query())

	q.Lang = requestLanguage(c)
	q.User = accName(acc)

	if !slices.Contains(groups, q.Group) && len(groups) > 0 {
		q.Group = groups[0]
	}

	// The group's filters and sort as the account left them.
	if v, ok := lastGridView(c, "photos", q.Group); ok {
		q = photoQueryOf(v)
		q.Lang = requestLanguage(c)
		q.User = accName(acc)
	}

	q.limitTo(acc)

	content := html.Div(
		html.Class("alert alert-info"),
		gomponents.Text(
			t(
				"No picture folders are set up. An admin adds them under Configuration → Media → Picture Groups ([[media.pictures]]).",
			),
		),
	)

	if len(groups) > 0 {
		content = renderPhotos(groups, q, acc)
		if photoCanUpload(acc, q.Group) {
			content = gomponents.Group([]gomponents.Node{content, renderPhotoUploadDialog(q.Group)})
		}
	}

	renderPageIn(c, t("Photos"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(photosCSS+ctxMenuCSS)),
		renderEnhancedPageHeader(
			"fa-solid fa-images",
			t("Photos"),
			t("Browse the pictures of your picture folders by date, album, place, person and tag."),
		),
		content,
		html.Script(
			gomponents.Raw(
				"var phCsrf = "+jsString(
					getCSRFToken(c),
				)+", phAdmin = "+strconv.FormatBool(
					acc.Admin(),
				)+
					", phDownload = "+strconv.FormatBool(
					acc.CanDownload(),
				)+", phShare = "+strconv.FormatBool(
					acc.Admin() || acc.CanShare(),
				)+
					", phGroup = "+jsString(
					q.Group,
				)+";\n"+ctxMenuJS+photosJS+photoMenuJS,
			),
		),
	))
}

func renderPhotos(groups []string, q photoQuery, acc *userAccess) gomponents.Node {
	tabs := make([]pageTab, 0, len(groups))
	for _, g := range groups {
		tabs = append(tabs, pageTab{
			icon:   "fa-images",
			label:  collectionDisplayName(config.GetSettingsPicture(g), g),
			href:   "/api/admin/photos?group=" + url.QueryEscape(g),
			active: g == q.Group,
		})
	}

	facets := photoFacets(q)

	sel := func(name, all string, current []string, opts []photoFacet, label func(string) string) gomponents.Node {
		return photoFilterSelect(name, all, current, opts, label, false)
	}

	months := make([]photoFacet, 0, 12)
	for m := 1; m <= 12; m++ {
		months = append(months, photoFacet{Value: twoDigits(m)})
	}

	monthSel := photoFilterSelect("month", t("All months"), q.Month, months, nil, false)

	sorts := [][2]string{
		{"", t("Newest first")},
		{"old", t("Oldest first")},
		{"added", t("Recently added")},
	}
	sortNodes := make([]gomponents.Node, 0, len(sorts))

	for _, s := range sorts {
		sortNodes = append(
			sortNodes,
			html.Option(
				html.Value(s[0]),
				gomponents.If(s[0] == q.Sort, html.Selected()),
				gomponents.Text(s[1]),
			),
		)
	}

	return gomponents.Group([]gomponents.Node{
		// The groups above the panel with the filters and the grid.
		renderLinkTabs(t("Picture groups"), tabs, gomponents.Group([]gomponents.Node{
			html.Form(html.ID("phForm"), html.Class("card border-0 shadow-sm mb-3"),
				hx.Get("/api/admin/photos/grid"), hx.Target("#phGrid"), hx.PushURL("false"),
				hx.Trigger("input delay:350ms from:#phSearch, change"),
				gomponents.Attr("onsubmit", "return false"),
				html.Input(html.Type("hidden"), html.Name("group"), html.Value(q.Group)),
				html.Div(html.Class("card-body"),
					html.Div(
						html.Class("d-flex flex-wrap gap-2 align-items-center"),
						html.Input(
							html.Type("search"),
							html.Class("form-control form-control-sm"),
							html.Style("flex:1 1 12rem;max-width:28rem"),
							html.ID(
								"phSearch",
							),
							html.Name("q"),
							html.Value(q.Search),
							html.Placeholder(t("Search: file, place, person, tag…")),
							gomponents.Attr("aria-label", t("Search")),
						),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary d-md-none"),
							gomponents.Attr(
								"onclick",
								"this.closest('form').classList.toggle('ph-open')",
							),
							gomponents.Attr("aria-label", t("Filter")),
							html.I(
								html.Class("fa-solid fa-filter me-1"),
							),
							gomponents.Text(t("Filter")),
						),
						sel(
							"folder",
							t("All albums"),
							q.Folder,
							facets["folder"],
							photoFolderLabel,
						),
						sel("year", t("All years"), q.Year, facets["year"], nil),
						monthSel,
						sel("person", t("All persons"), q.Person, facets["person"], nil),
						sel("tag", t("All tags"), q.Tag, facets["tag"], nil),
						sel(
							"content",
							t("All contents"),
							q.Content,
							facets["content"],
							contentLabel,
						),
						sel("place", t("All places"), q.Place, facets["place"], nil),
						sel("camera", t("All cameras"), q.Camera, facets["camera"], nil),
						html.Select(
							html.Class("form-select form-select-sm ph-filter-sel"),
							html.Name("sort"),
							gomponents.Attr("aria-label", t("Sort")),
							gomponents.Group(sortNodes),
						),
						html.Input(
							html.Class("btn-check"),
							html.Type("checkbox"),
							html.Name("fav"),
							html.Value("1"),
							html.ID("phFav"),
							gomponents.If(q.Fav, html.Checked()),
						),
						html.Label(
							html.Class("btn btn-sm btn-outline-warning ph-favtoggle text-nowrap"),
							html.For("phFav"),
							html.I(
								html.Class("fa-solid fa-star me-1"),
							),
							gomponents.Text(t("Favorites")),
						),
					),
					html.Div(
						html.Class("d-flex flex-wrap gap-2 align-items-center mt-2"),
						html.I(html.Class("fa-solid fa-image text-muted small")),
						html.Input(
							html.Type("range"),
							html.Class("form-range"),
							html.ID("phSize"),
							html.Min("90"),
							html.Max("320"),
							html.Step("10"),
							html.Style(
								"width:8rem",
							),
							gomponents.Attr("aria-label", t("Picture size")),
							html.Title(t("Picture size")),
						),
						html.I(html.Class("fa-solid fa-image text-muted")),
						html.Span(html.Class("flex-grow-1")),
						gomponents.If(photoCanUpload(acc, q.Group), renderPhotoUploadButton()),
						gomponents.If(
							!acc.Admin() && acc.CanShare(),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								gomponents.Attr(
									"onclick",
									"phShare(false)",
								),
								html.Title(t("Share the pictures of this view as a link")),
								html.I(
									html.Class("fa-solid fa-share-nodes me-1"),
								),
								gomponents.Text(t("Share view")),
							),
						),
						gomponents.If(acc.Admin(), gomponents.Group([]gomponents.Node{
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								gomponents.Attr("onclick", "phSelectMode(true)"),
								html.I(
									html.Class("fa-solid fa-check-double me-1"),
								),
								gomponents.Text(t("Select")),
							),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								gomponents.Attr("onclick", "phShare(false)"),
								html.Title(t("Share the pictures of this view as a link")),
								html.I(
									html.Class("fa-solid fa-share-nodes me-1"),
								),
								gomponents.Text(t("Share view")),
							),
							gomponents.If(
								photoAIEnabled(),
								html.A(
									html.Class("btn btn-sm btn-outline-secondary"),
									html.Href("/api/admin/photos/persons"),
									html.Title(
										t("Name the persons the AI found"),
									),
									html.I(html.Class("fa-solid fa-user-group me-1")),
									gomponents.Text(t("Persons")),
								),
							),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-primary"),
								html.ID("phScanBtn"),
								gomponents.Attr("onclick", "phScan()"),
								html.Title(t("Look for new, changed and removed pictures now")),
								html.I(
									html.Class("fa-solid fa-rotate me-1"),
								),
								gomponents.Text(t("Scan now")),
							),
						})),
					),
				),
			),
			html.Div(
				html.ID("phSelBar"),
				html.Class("ph-selbar d-none"),
				html.Span(html.Class("fw-semibold me-2 ph-selcount")),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-light"),
					gomponents.Attr("onclick", "phSelAll()"),
					gomponents.Text(t("All loaded")),
				),
				// Tagging the selection is off for now: a typed tag can't be
				// chosen from the existing ones (phTagSelected stays).
				// html.Button(
				// 	html.Type("button"),
				// 	html.Class("btn btn-sm btn-light"),
				// 	gomponents.Attr("onclick", "phTagSelected()"),
				// 	html.I(html.Class("fa-solid fa-tag me-1")),
				// 	gomponents.Text(t("Tag…")),
				// ),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-light"),
					gomponents.Attr("onclick", "phFavSelected()"),
					html.I(html.Class("fa-solid fa-star me-1")),
					gomponents.Text(t("Favorite")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-primary"),
					gomponents.Attr("onclick", "phShare(true)"),
					html.I(html.Class("fa-solid fa-share-nodes me-1")),
					gomponents.Text(t("Share…")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-light"),
					gomponents.Attr("onclick", "phSelectMode(false)"),
					gomponents.Text(t("Done")),
				),
			),
			html.Div(html.ID("phGrid"), renderPhotoGrid(q, "/api/admin/photos", "")),
		})),
		renderPhotoViewer(),
	})
}

// photoFilterSelect is the dropdown of a filter with its choices, several
// of them meaning any; oob sends it with a grid page to replace the one of
// the form (hx-swap-oob).
func photoFilterSelect(
	name, all string,
	current []string,
	opts []photoFacet,
	label func(string) string,
	oob bool,
) gomponents.Node {
	choices := make([][2]string, 0, len(opts))
	counts := make([]int, 0, len(opts))

	for _, o := range opts {
		text := o.Value
		if label != nil {
			text = label(o.Value)
		}

		choices = append(choices, [2]string{o.Value, text})
		counts = append(counts, o.Count)
	}

	class := "ph-filter-sel"
	if len(opts) == 0 {
		class += " d-none"
	}

	return multiPick{
		id: "phSel-" + name, class: class, name: name, any: all,
		title: t("Several: pictures with any of them"), chosen: current, opts: choices, counts: counts, oob: oob,
	}.node()
}

// photoFilterSelects are the filters' selects with the choices the query
// leaves, sent with the first page of the grid.
func photoFilterSelects(q photoQuery) gomponents.Node {
	f := photoFacets(q)

	return gomponents.Group([]gomponents.Node{
		photoFilterSelect("folder", t("All albums"), q.Folder, f["folder"], photoFolderLabel, true),
		photoFilterSelect("year", t("All years"), q.Year, f["year"], nil, true),
		photoFilterSelect("person", t("All persons"), q.Person, f["person"], nil, true),
		photoFilterSelect("tag", t("All tags"), q.Tag, f["tag"], nil, true),
		photoFilterSelect(
			"content",
			t("All contents"),
			q.Content,
			f["content"],
			contentLabel,
			true,
		),
		photoFilterSelect("place", t("All places"), q.Place, f["place"], nil, true),
		photoFilterSelect("camera", t("All cameras"), q.Camera, f["camera"], nil, true),
	})
}

// HandlePhotoGrid answers a page of the grid (/admin/photos/grid).
func HandlePhotoGrid(c *gin.Context) {
	q := photoQueryOf(c.Request.URL.Query())

	q.Lang = requestLanguage(c)
	q.User = accName(accessOf(c))

	if !slices.Contains(photoGroups(accessOf(c)), q.Group) {
		c.String(http.StatusNotFound, renderAlert(t("Unknown picture group"), "warning"))

		return
	}

	q.limitTo(accessOf(c))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoGrid(q, "/api/admin/photos", c.Query("prev")).Render(c.Writer)

	// A changed filter: the others show what is left with it.
	if q.Page == 0 && c.GetHeader("HX-Request") != "" {
		_ = photoFilterSelects(q).Render(c.Writer)
	}
}

// renderPhotoGrid is a page of tiles with a header per month; the first
// page starts with the count, the last tile loads the next page when it
// scrolls into view. base is the URL prefix of thumb/view/grid (the admin
// page or a share link); prev the month the page before ended with.
func renderPhotoGrid(q photoQuery, base, prev string) gomponents.Node {
	rows := photoRows(q)
	nodes := make([]gomponents.Node, 0, len(rows)+4)

	if q.Page == 0 {
		total := photoCount(q)
		if total == 0 {
			return html.P(html.Class("text-muted"), gomponents.Text(t("No pictures here.")))
		}

		nodes = append(
			nodes,
			html.Div(
				html.Class("small text-muted mb-2 ph-count"),
				gomponents.Text(tf("%d pictures", total)),
			),
		)
	}

	// Months only head the grid sorted by date.
	byDate := q.Sort != "added"

	for i := range rows {
		p := &rows[i]
		id := strconv.FormatUint(uint64(p.ID), 10)

		if month := monthOf(p.TakenAt); byDate && month != prev {
			nodes = append(
				nodes,
				html.Div(
					html.Class("ph-month-head"),
					html.Data("month", month),
					gomponents.Text(month),
				),
			)
			prev = month
		}

		nodes = append(
			nodes,
			html.A(
				html.Class("ph-tile"),
				html.Href(base+"/view/"+id),
				html.Data("id", id),
				html.Data("taken", p.TakenAt),
				gomponents.If(q.del != nil && q.del(p), html.Data("del", "1")),
				gomponents.Attr("onclick", "return phOpen(this, event)"),
				html.Img(
					html.Src(base+"/thumb/"+id),
					html.Alt(""),
					gomponents.Attr("loading", "lazy"),
					gomponents.Attr("decoding", "async"),
				),
				gomponents.If(p.Favorite, html.I(html.Class("fa-solid fa-star ph-fav"))),
				html.Span(html.Class("ph-check"), html.I(html.Class("fa-solid fa-check"))),
				// The picture's menu (the Photos page, not a shared link's).
				gomponents.If(base == "/api/admin/photos", html.Button(
					html.Type("button"),
					html.Class("gmd-more"),
					html.Title(t("More")),
					gomponents.Attr("aria-label", t("More")),
					gomponents.Attr("aria-haspopup", "menu"),
					gomponents.Attr("onclick", "phMenuButton(this, event)"),
					html.I(html.Class("fa-solid fa-ellipsis-vertical")),
				)),
			),
		)
	}

	if len(rows) == photoPageSize {
		next := q.values()
		next.Set("page", strconv.Itoa(q.Page+1))
		next.Set("prev", prev)

		for k, v := range photoGridExtra(q) {
			next.Set(k, v)
		}

		nodes = append(
			nodes,
			html.Div(
				html.Class("ph-more"),
				hx.Get(base+"/grid?"+next.Encode()),
				hx.Trigger("revealed, phMore"),
				hx.Swap(
					"outerHTML",
				),
				html.Span(html.Class("spinner-border spinner-border-sm text-secondary")),
			),
		)
	}

	if q.Page > 0 {
		return gomponents.Group(nodes)
	}

	return html.Div(html.Class("ph-grid"), gomponents.Group(nodes))
}

// photoGridExtra are parameters a grid URL needs besides the query (none
// for the Photos page; share links pass their own).
var photoGridExtra = func(photoQuery) map[string]string { return nil }

// monthOf is "2026-11" of "2026-11-28 10:00:00".
func monthOf(taken string) string {
	if len(taken) >= 7 {
		return taken[:7]
	}

	return ""
}

// renderPhotoViewer is the full-window viewer the tiles open.
func renderPhotoViewer() gomponents.Node {
	btn := func(cls, icon, title string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class("btn btn-sm ph-tbtn "+cls),
			html.Title(title),
			gomponents.Attr("aria-label", title),
			html.I(html.Class("fa-solid "+icon)),
		)
	}

	return html.Div(
		html.ID("phViewer"),
		html.Class("ph-viewer d-none"),
		html.Role("dialog"),
		gomponents.Attr("aria-modal", "true"),
		gomponents.Attr("aria-label", t("Picture")),
		html.Div(
			html.Class("ph-stage"),
			html.Img(html.Class("ph-img"), html.Alt("")),
			html.Div(html.Class("ph-loading spinner-border text-light d-none")),
			html.Button(
				html.Type("button"),
				html.Class("ph-nav ph-prev"),
				html.Title(t("Previous (←)")),
				gomponents.Attr("aria-label", t("Previous")),
				html.I(html.Class("fa-solid fa-chevron-left")),
			),
			html.Button(
				html.Type("button"),
				html.Class("ph-nav ph-next"),
				html.Title(t("Next (→)")),
				gomponents.Attr("aria-label", t("Next")),
				html.I(html.Class("fa-solid fa-chevron-right")),
			),
			html.Div(html.Class("ph-top"),
				html.Div(html.Class("ph-title text-truncate")),
				html.Div(
					html.Class("d-flex gap-1"),
					btn("ph-play", "fa-play", t("Slideshow (Space)")),
					btn("ph-favbtn", "fa-star", t("Favorite (F)")),
					btn("ph-sharebtn", "fa-share-nodes", t("Share this picture")),
					html.A(
						html.Class("btn btn-sm ph-tbtn ph-download"),
						html.Title(t("Download the original")),
						gomponents.Attr("download"),
						html.I(html.Class("fa-solid fa-download")),
					),
					btn("ph-infobtn", "fa-circle-info", t("Details (I)")),
					btn("ph-delbtn d-none", "fa-trash", t("Delete this picture")),
					btn("ph-close", "fa-xmark", t("Close (Esc)")),
				)),
		),
		html.Aside(html.Class("ph-info d-none")),
	)
}
