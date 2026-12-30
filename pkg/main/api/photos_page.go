package api

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// PhotosPage is the Photos page (/photos?group=...).
func PhotosPage(c *gin.Context) {
	acc := accessOf(c)
	groups := photoGroups(acc)
	q := photoQueryFor(accessOf(c), c.Request.URL.Query())

	q.Lang = requestLanguage(c)
	q.User = accName(acc)

	if !slices.Contains(groups, q.Group) && len(groups) > 0 {
		q.Group = groups[0]
	}

	// The group's filters and sort as the account left them.
	if v, ok := lastGridView(c, "photos", q.Group); ok {
		q = photoQueryFor(acc, v)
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
			t(
				"Browse the pictures of your picture folders by date, folder, album, place, person and tag.",
			),
		),
		content,
		photoPageScript(c, acc, q.Group),
	))
}

// photoPageScript is the script of the Photos page and the diary: the
// grid, the viewer and the picture menu.
func photoPageScript(c *gin.Context, acc *userAccess, group string) gomponents.Node {
	return html.Script(gomponents.Raw(
		logger.JoinStrings(
			"var phCsrf = ",
			jsString(getCSRFToken(c)),
			", phAdmin = ",
			strconv.FormatBool(acc.Admin()),
			", phEdit = ",
			strconv.FormatBool(acc.CanEditPhotos()),
			", phDownload = ",
			strconv.FormatBool(acc.mayDownloadGroup(pictureAccessName(group))),
			", phCanShare = ",
			strconv.FormatBool(acc.Admin() || acc.CanShare()),
			", phPublicOn = ",
			strconv.FormatBool(photoPublicOn() && (acc.Admin() || acc.CanShare())),
			", phGroup = ",
			jsString(group),
			", phAI = ",
			jsString(aiImageHost()),
			";\n"+ctxMenuJS+photosJS+photoMenuJS,
		),
	))
}

func renderPhotos(groups []string, q photoQuery, acc *userAccess) gomponents.Node {
	tabs := make([]pageTab, 0, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]

		tabs = append(tabs, pageTab{
			icon:   "fa-images",
			label:  collectionDisplayName(config.GetSettingsPicture(g), g),
			href:   logger.JoinStrings("/photos?group=", url.QueryEscape(g)),
			active: g == q.Group,
		})
	}

	facets := photoFacets(q)

	searchHint := t("Search: file, place, person, tag…")
	if !acc.CanSeePhotoInfo() {
		searchHint = t("Search: file, person, tag…")
	}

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

	for sIndex := range sorts {
		s := &sorts[sIndex]

		sortNodes = append(
			sortNodes,
			html.Option(
				html.Value(s[0]),
				gomponents.If(s[0] == q.Sort, html.Selected()),
				gomponents.Text(s[1]),
			),
		)
	}

	byNodes := make([]gomponents.Node, 0, 3)
	bList := [][2]string{{"", t("By month")}, {"week", t("By week")}, {"day", t("By day")}}

	for bIndex := range bList {
		b := &bList[bIndex]

		byNodes = append(
			byNodes,
			html.Option(
				html.Value(b[0]),
				gomponents.If(b[0] == q.By, html.Selected()),
				gomponents.Text(b[1]),
			),
		)
	}

	return gomponents.Group([]gomponents.Node{
		// The groups above the panel with the filters and the grid.
		renderLinkTabs(t("Picture groups"), tabs, gomponents.Group([]gomponents.Node{
			html.Form(
				html.ID("phForm"),
				html.Class("card border-0 shadow-sm mb-3 gmd-mbar"),
				html.Data("gmd-skip", "sort,by"),
				html.Data("gmd-extra", "country,area"),
				hx.Get("/photos/grid"),
				hx.Target("#phGrid"),
				hx.PushURL("false"),
				hx.Trigger("input delay:350ms from:#phSearch, change"),
				gomponents.Attr("onsubmit", "return false"),
				html.Input(html.Type("hidden"), html.Name("group"), html.Value(q.Group)),
				html.Input(
					html.Type("hidden"),
					html.Name("country"),
					html.ID("phCountry"),
					html.Value(q.Country),
				),
				html.Input(
					html.Type("hidden"),
					html.Name("area"),
					html.ID("phArea"),
					html.Value(areaValue(q.Area)),
				),
				html.Div(html.Class("card-body"),
					html.Div(
						html.Class("d-flex flex-wrap gap-2 align-items-center"),
						html.Input(
							html.Type("search"),
							html.Class("form-control form-control-sm gmd-msearch"),
							html.Style("flex:1 1 12rem;max-width:28rem"),
							html.ID(
								"phSearch",
							),
							html.Name("q"),
							html.Value(q.Search),
							html.Placeholder(searchHint),
							gomponents.Attr("aria-label", t("Search")),
						),
						filterBarToggles("btn-sm"),
						sel(
							"folder",
							t("All folders"),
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
						sel("res", t("All resolutions"), q.Res, facets["res"], photoResolutionLabel),
						html.Select(
							html.Class("form-select form-select-sm ph-filter-sel gmd-mf"),
							html.Name("sort"),
							gomponents.Attr("aria-label", t("Sort")),
							gomponents.Group(sortNodes),
						),
						html.Select(
							html.Class("form-select form-select-sm ph-filter-sel gmd-mf"),
							html.Style("width:auto"),
							html.Name("by"),
							gomponents.Attr("aria-label", t("Group by")),
							html.Title(t("Headings per month, week or day (when sorted by date)")),
							gomponents.Group(byNodes),
						),
						html.Input(
							html.Class("btn-check gmd-mf"),
							html.Type("checkbox"),
							html.Name("fav"),
							html.Value("1"),
							html.ID("phFav"),
							gomponents.If(q.Fav, html.Checked()),
						),
						html.Label(
							html.Class(
								"btn btn-sm btn-outline-warning ph-favtoggle text-nowrap gmd-mf",
							),
							html.For("phFav"),
							html.I(
								html.Class("fa-solid fa-star me-1"),
							),
							gomponents.Text(t("Favorites")),
						),
						html.Input(
							html.Class("btn-check gmd-mf"),
							html.Type("checkbox"),
							html.Name("pano"),
							html.Value("1"),
							html.ID("phPano"),
							gomponents.If(q.Pano, html.Checked()),
						),
						html.Label(
							html.Class("btn btn-sm btn-outline-primary text-nowrap gmd-mf"),
							html.For("phPano"),
							html.Title(t("Only very wide or tall photos")),
							html.I(html.Class("fa-solid fa-panorama me-1")),
							gomponents.Text(t("Panoramas")),
						),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary text-nowrap gmd-mf"),
							html.Title(
								t(
									"Clear the search and all filters, and sort by the default again",
								),
							),
							gomponents.Attr("onclick", "phResetFilters()"),
							html.I(html.Class("fa-solid fa-filter-circle-xmark me-1")),
							gomponents.Text(t("Reset filters")),
						),
					),
					html.Div(
						html.Class("d-flex flex-wrap gap-2 align-items-center mt-2 ph-tools-row"),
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
						gomponents.If(acc.CanSeePhotoInfo(), html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary ms-2"),
							html.ID("phGeoBtn"),
							gomponents.Attr("onclick", "phGeoToggle()"),
							gomponents.Attr("aria-pressed", "false"),
							html.Title(t("Show where the pictures were taken")),
							html.I(html.Class("fa-solid fa-map-location-dot me-1")),
							gomponents.Text(t("Map")),
						)),
						html.A(
							html.Class("btn btn-sm btn-outline-secondary"),
							html.Href(
								logger.JoinStrings(
									"/photos/diary?group=",
									url.QueryEscape(q.Group),
								),
							),
							html.Title(t("The days with notes")),
							html.I(html.Class("fa-solid fa-book-open me-1")),
							gomponents.Text(t("Diary")),
						),
						html.A(
							html.Class("btn btn-sm btn-outline-secondary"),
							html.Href(
								logger.JoinStrings(
									"/photos/albums?group=",
									url.QueryEscape(q.Group),
								),
							),
							html.I(html.Class("fa-solid fa-layer-group me-1")),
							gomponents.Text(t("Albums")),
						),
						gomponents.If(acc.Admin(), html.A(
							html.Class("btn btn-sm btn-outline-secondary"),
							html.Href("/photos/galleries"),
							html.I(html.Class("fa-solid fa-people-group me-1")),
							gomponents.Text(t("Galleries")),
						)),
						html.Span(
							html.ID("phAt"),
							html.Class(
								logger.JoinStrings(
									"badge rounded-pill text-bg-primary align-items-center gap-1 ",
									map[bool]string{true: "d-none", false: "d-inline-flex"}[q.Country == "" && q.Area == nil],
								),
							),
							html.I(html.Class("fa-solid fa-location-dot")),
							html.Span(
								html.Class("ph-at-label"),
								gomponents.Text(cmp.Or(q.Country, t("Area on the map"))),
							),
							html.Button(
								html.Type("button"),
								html.Class("btn-close btn-close-white ms-1"),
								html.Style("font-size:.55rem"),
								gomponents.Attr("onclick", "phGeoPick(null)"),
								gomponents.Attr("aria-label", t("Show all places")),
							),
						),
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
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary"),
							gomponents.Attr(
								"onclick",
								"phAlbumNew(null, document.getElementById('phForm'))",
							),
							html.Title(
								t(
									"Keep these filters as an album: new pictures that match appear in it",
								),
							),
							html.I(html.Class("fa-solid fa-layer-group me-1")),
							gomponents.Text(t("Save as album")),
						),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary"),
							gomponents.Attr("onclick", "phSelectMode(true)"),
							html.I(
								html.Class("fa-solid fa-check-double me-1"),
							),
							gomponents.Text(t("Select")),
						),
						gomponents.If(acc.Admin(), gomponents.Group([]gomponents.Node{
							html.A(
								html.Class("btn btn-sm btn-outline-secondary"),
								html.Href("/photos/feedback"),
								html.Title(t("Comments, notes and votes on the pictures")),
								html.I(html.Class("fa-solid fa-comments me-1")),
								gomponents.Text(t("Feedback")),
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
									html.Href("/photos/persons"),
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
					html.Class("btn btn-sm btn-light"),
					gomponents.Attr("onclick", "phAlbumPick(phSelected())"),
					html.I(html.Class("fa-solid fa-layer-group me-1")),
					gomponents.Text(t("Add to album…")),
				),
				gomponents.If(acc.mayDownloadGroup(pictureAccessName(q.Group)), html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-light"),
					html.Title(t("Download the originals of the selected pictures as a ZIP")),
					gomponents.Attr("onclick", "phZipSelected()"),
					html.I(html.Class("fa-solid fa-download me-1")),
					gomponents.Text(t("Download")),
				)),
				gomponents.If(acc.Admin(), html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-light"),
					gomponents.Attr("onclick", "phPlaceSelected()"),
					html.I(html.Class("fa-solid fa-location-dot me-1")),
					gomponents.Text(t("Place…")),
				)),
				gomponents.If(acc.Admin() || acc.CanShare(), html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-primary"),
					gomponents.Attr("onclick", "phShare(true)"),
					html.I(html.Class("fa-solid fa-share-nodes me-1")),
					gomponents.Text(t("Share…")),
				)),
				gomponents.If(acc.Admin() || photoCanUpload(acc, q.Group), html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-danger"),
					gomponents.Attr("onclick", "phDelSelected()"),
					html.I(html.Class("fa-solid fa-trash me-1")),
					gomponents.Text(t("Delete")),
				)),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-light text-white border-white"),
					gomponents.Attr("onclick", "phSelectMode(false)"),
					gomponents.Text(t("Done")),
				),
			),
			html.Div(html.ID("phGeo"), html.Class("ph-geo rounded border mb-3 d-none")),
			html.Div(html.ID("phGrid"), renderPhotoGrid(q, "/photos", "")),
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

	for optionIndex := range opts {
		o := opts[optionIndex]
		text := o.Value

		if label != nil {
			text = label(o.Value)
		}

		choices = append(choices, [2]string{o.Value, text})
		counts = append(counts, o.Count)
	}

	class := "ph-filter-sel gmd-mf"
	if len(opts) == 0 {
		class = logger.JoinStrings(class, " d-none")
	}

	return multiPick{
		id:    logger.JoinStrings("phSel-", name),
		class: class,
		name:  name,
		any:   all,
		title: t(
			"Several: pictures with any of them",
		),
		chosen: current,
		opts:   choices,
		counts: counts,
		oob:    oob,
	}.node()
}

// photoFilterSelects are the filters' selects with the choices the query
// leaves, sent with the first page of the grid.
func photoFilterSelects(q photoQuery) gomponents.Node {
	f := photoFacets(q)

	return gomponents.Group([]gomponents.Node{
		photoFilterSelect(
			"folder",
			t("All folders"),
			q.Folder,
			f["folder"],
			photoFolderLabel,
			true,
		),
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
		photoFilterSelect("res", t("All resolutions"), q.Res, f["res"], photoResolutionLabel, true),
	})
}

// HandlePhotoGrid answers a page of the grid (/photos/grid).
func HandlePhotoGrid(c *gin.Context) {
	q := photoQueryFor(accessOf(c), c.Request.URL.Query())

	q.Lang = requestLanguage(c)
	q.User = accName(accessOf(c))

	if !slices.Contains(photoGroups(accessOf(c)), q.Group) {
		c.String(http.StatusNotFound, renderAlert(t("Unknown picture group"), "warning"))

		return
	}

	if q.AlbumID > 0 && albumByID(accessOf(c), strconv.FormatUint(uint64(q.AlbumID), 10)) == nil {
		c.String(http.StatusNotFound, renderAlert(t("Unknown album"), "warning"))

		return
	}

	q.limitTo(accessOf(c))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoGrid(q, "/photos", c.Query("prev")).Render(c.Writer)

	// A changed filter: the others show what is left with it.
	if q.Page == 0 && c.GetHeader("HX-Request") != "" {
		_ = photoFilterSelects(q).Render(c.Writer)
	}
}

// renderPhotoGrid is a page of tiles with a header per month, week or day
// (q.By); the first
// page starts with the count, the last tile loads the next page when it
// scrolls into view. base is the URL prefix of thumb/view/grid (the admin
// page or a share link); prev the heading the page before ended with.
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

	// Dates only head the grid sorted by date.
	byDate := q.Sort != "added"

	for rowIndex := range rows {
		p := &rows[rowIndex]

		if head := photoHeadOf(q.By, p.TakenAt); byDate && head.key != prev {
			nodes = append(nodes, head.node())
			prev = head.key
		}

		nodes = append(nodes, renderPhotoTile(q, base, p))
	}

	if len(rows) == photoPageSize {
		next := url.Values{}
		if base == "/photos" {
			next = q.values()
		}

		// The other pages know their pictures; the filter may name a place.
		next.Set("page", strconv.Itoa(q.Page+1))
		next.Set("prev", prev)

		for mapKey, v := range photoGridExtra(q) {
			next.Set(mapKey, v)
		}

		nodes = append(
			nodes,
			html.Div(
				html.Class("ph-more"),
				hx.Get(logger.JoinStrings(base, "/grid?", next.Encode())),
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

// renderPhotoTile is a picture of the grid: it opens the viewer, and
// selects in select mode.
func renderPhotoTile(q photoQuery, base string, p *database.Picture) gomponents.Node {
	id := strconv.FormatUint(uint64(p.ID), 10)
	previewID := id

	if revision := photos.PreviewRevision(p.Location); revision != "" {
		previewID = logger.JoinStrings(previewID, "?v=", revision)
	}

	video := photos.IsVideo(p.Location)
	live := !video && photos.LiveClip(p.Location) != ""

	return html.A(
		html.Class("ph-tile"),
		html.Href(logger.JoinStrings(base, "/view/", previewID)),
		html.Data("id", id),
		html.Data("taken", p.TakenAt),
		// The longest side, for the size on screen before the picture is
		// there, and whether zooming in loads the original (?full=1).
		gomponents.If(photos.ViewDirect(p), html.Data("px", strconv.Itoa(max(p.Width, p.Height)))),
		gomponents.If(photos.ScreenPicture(p), html.Data("full", "1")),
		gomponents.If(video, html.Data("video", "1")),
		gomponents.If(live, html.Data("live", "1")),
		gomponents.If(q.del != nil && q.del(p), html.Data("del", "1")),
		gomponents.Attr("onclick", "return phOpen(this, event)"),
		html.Img(
			html.Src(logger.JoinStrings(base, "/thumb/", previewID)),
			html.Alt(""),
			gomponents.Attr("loading", "lazy"),
			gomponents.Attr("decoding", "async"),
		),
		gomponents.If(p.Favorite, html.I(html.Class("fa-solid fa-star ph-fav"))),
		gomponents.If(
			video,
			html.Span(html.Class("ph-kind"), html.I(html.Class("fa-solid fa-play"))),
		),
		gomponents.If(live, html.Span(html.Class("ph-kind"), gomponents.Text("LIVE"))),
		html.Span(html.Class("ph-check"), html.I(html.Class("fa-solid fa-check"))),
		// The picture's menu (the Photos page, not a shared link's).
		gomponents.If(base == "/photos", html.Button(
			html.Type("button"),
			html.Class("gmd-more"),
			html.Title(t("More")),
			gomponents.Attr("aria-label", t("More")),
			gomponents.Attr("aria-haspopup", "menu"),
			gomponents.Attr("onclick", "phMenuButton(this, event)"),
			html.I(html.Class("fa-solid fa-ellipsis-vertical")),
		)),
	)
}

// photoGridExtra are parameters a grid URL needs besides the query (none
// for the Photos page; share links pass their own).
var photoGridExtra = func(photoQuery) map[string]string { return nil }

// photoHead is the date heading of a picture in the grid.
type photoHead struct {
	by   string // month (""), week or day
	key  string // 2026-11, the week's Monday 2026-11-23, or 2026-11-28
	week int    // ISO week number
}

func photoHeadOf(by, taken string) photoHead {
	switch by {
	case "day":
		if len(taken) >= 10 {
			return photoHead{by: by, key: taken[:10]}
		}

	case "week":
		d, err := time.Parse(time.DateOnly, firstN(taken, 10))
		if err != nil {
			break
		}

		_, w := d.ISOWeek()
		monday := d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))

		return photoHead{by: by, key: monday.Format(time.DateOnly), week: w}
	}

	return photoHead{key: monthOf(taken)}
}

// node is the heading; the page's script writes it in its language
// (phMonths).
func (h photoHead) node() gomponents.Node {
	attr := html.Data("month", h.key)

	switch h.by {
	case "day":
		attr = html.Data("day", h.key)
	case "week":
		attr = gomponents.Group(
			[]gomponents.Node{html.Data("week", h.key), html.Data("weeknum", strconv.Itoa(h.week))},
		)
	}

	return html.Div(html.Class("ph-month-head"), attr, gomponents.Text(h.key))
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}

	return s
}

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
			html.Class(logger.JoinStrings("btn btn-sm ph-tbtn ", cls)),
			html.Title(title),
			gomponents.Attr("aria-label", title),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon))),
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
			html.Div(
				html.Class("ph-photo-scroll"),
				html.Div(
					html.Class("ph-photo-frame"),
					html.Img(html.Class("ph-img"), html.Alt("")),
				),
			),
			html.Video(
				html.Class("ph-video d-none"),
				gomponents.Attr("controls"),
				gomponents.Attr("playsinline"),
				gomponents.Attr(
					"disablepictureinpicture",
				),
				gomponents.Attr("controlslist", "nopictureinpicture"),
				gomponents.Attr("preload", "metadata"),
			),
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
			html.Div(html.Class("ph-frames d-none"),
				btn("ph-frameprev", "fa-chevron-left", t("Previous frame (←)")),
				html.Input(html.Type("range"), html.Class("form-range"), html.Min("0"), html.Step("1"),
					gomponents.Attr("aria-label", t("Frame"))),
				btn("ph-framenext", "fa-chevron-right", t("Next frame (→)")),
				html.Span(html.Class("ph-framelabel")),
				html.Button(html.Type("button"), html.Class("btn btn-sm btn-primary ph-framesave text-nowrap"),
					html.I(html.Class("fa-solid fa-floppy-disk me-1")), gomponents.Text(t("Save as a new picture"))),
				btn("ph-frameclose", "fa-xmark", t("Close (Esc)")),
			),
			html.Div(html.Class("ph-top"),
				html.Div(html.Class("ph-title text-truncate")),
				html.Div(
					html.Class("d-flex flex-wrap justify-content-end gap-1"),
					btn("ph-play", "fa-play", t("Slideshow (Space)")),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm ph-tbtn ph-livebtn d-none"),
						html.Title(t("Play the live photo (L)")),
						gomponents.Attr("aria-label", t("Play the live photo (L)")),
						gomponents.Text("LIVE"),
					),
					btn("ph-framebtn d-none", "fa-film", t("Save a frame of the live photo as a picture")),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm ph-tbtn ph-cast d-none"),
						html.Title(t("Show on a Chromecast")),
						gomponents.Attr("aria-label", t("Show on a Chromecast")),
						html.I(html.Class("fa-brands fa-chromecast")),
					),
					btn("ph-favbtn", "fa-star", t("Favorite (F)")),
					btn("ph-sharebtn", "fa-share-nodes", t("Share this picture")),
					html.A(
						html.Class("btn btn-sm ph-tbtn ph-download"),
						html.Title(t("Download the original")),
						gomponents.Attr("download"),
						html.I(html.Class("fa-solid fa-download")),
					),
					btn("ph-rotate-left", "fa-rotate-left", t("Rotate left")),
					btn("ph-rotate-right", "fa-rotate-right", t("Rotate right")),
					html.Span(html.Class("ph-topvotes d-none")),
					btn(
						"ph-fxbtn d-none",
						"fa-sliders",
						t("Filters and transforms of the picture"),
					),
					btn(
						"ph-editbtn d-none",
						"fa-pen-to-square",
						t("Edit the picture (crop, resize, red eyes, AI)"),
					),
					btn("ph-infobtn", "fa-circle-info", t("Details (I)")),
					btn("ph-delbtn d-none", "fa-trash", t("Delete this picture")),
					btn("ph-close", "fa-xmark", t("Close (Esc)")),
				)),
		),
		html.Aside(html.Class("ph-info d-none")),
		html.Aside(html.Class("ph-fxpane d-none")),
	)
}
