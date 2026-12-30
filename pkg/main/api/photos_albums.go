package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Albums of pictures: a saved filter of the Photos page (new pictures that
// match appear by themselves) or pictures chosen by hand. Every account
// that sees a group makes its own; an album is its owner's or, shared,
// every account's that sees the group. Each account sees only the pictures
// it may see in an album; albums are shared as links like the views.

// albumVisible reports whether the account sees the album.
func albumVisible(acc *userAccess, a *database.PictureAlbum) bool {
	return a != nil && a.ID > 0 && slices.Contains(photoGroups(acc), a.MediaGroup) &&
		(acc.Admin() || (acc.Name != "" && a.Username == acc.Name) || a.Visibility != database.AlbumPrivate)
}

// albumEditable reports whether the account changes the album (its owner,
// an admin).
func albumEditable(acc *userAccess, a *database.PictureAlbum) bool {
	return acc.Admin() || (acc.Name != "" && a.Username == acc.Name)
}

// albumByID is the album when the account sees it, else nil.
func albumByID(acc *userAccess, s string) *database.PictureAlbum {
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil
	}

	a, err := database.GetPictureAlbum(new(uint(id)))
	if err != nil || !albumVisible(acc, a) {
		return nil
	}

	return a
}

// albumQuery is the grid of an album as the account sees it.
func albumQuery(acc *userAccess, a *database.PictureAlbum, lang string) photoQuery {
	var q photoQuery

	if a.Filter != "" {
		v, _ := url.ParseQuery(a.Filter)

		q = photoQueryOf(v)
		if q.usesInfo() && !acc.CanSeePhotoInfo() {
			q.ViewAlbum = a.ID
		}
	} else {
		q.AlbumID = a.ID
	}

	q.Group, q.Lang, q.User, q.Page = a.MediaGroup, lang, accName(acc), 0
	q.limitTo(acc)

	return q
}

// albumFilter is a filter of the Photos page as an album keeps it.
func albumFilter(acc *userAccess, raw string) string {
	v, _ := url.ParseQuery(raw)
	q := photoQueryFor(acc, v)

	q.AlbumID, q.ViewAlbum, q.By = 0, 0, ""

	out := q.values()
	out.Del("group")

	return out.Encode()
}

// albumCover is the picture an album shows: its chosen cover when the
// account sees it, else its newest.
func albumCover(acc *userAccess, a *database.PictureAlbum, q photoQuery) uint {
	if a.CoverID > 0 {
		if p, err := database.GetPicture(&a.CoverID); err == nil && p.ID > 0 &&
			strings.EqualFold(p.MediaGroup, a.MediaGroup) && acc.allowsPicture(p) {
			return p.ID
		}
	}

	where, args := q.where()

	return database.Getdatarow[uint](
		false,
		logger.JoinStrings("select p.id from pictures p where ", where, q.order(), " limit 1"),
		args...)
}

// albumText checks an album's name and description.
func albumText(name, description string) (string, string, bool) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)

	return name, description, name != "" && utf8.RuneCountInString(name) <= 200 &&
		utf8.RuneCountInString(description) <= 2000
}

// albumVisibility is the visibility of the form as the account may set it:
// public only with photo_public, for admins and accounts that share.
func albumVisibility(acc *userAccess, v string) string {
	switch {
	case v == database.AlbumPublic && photoPublicOn() && (acc.Admin() || acc.CanShare()):
		return database.AlbumPublic
	case v == database.AlbumGroup || v == database.AlbumPublic:
		return database.AlbumGroup
	}

	return database.AlbumPrivate
}

// HandlePhotoAlbumCreate makes an album (/photos/albums: group, name,
// description, visibility; filter: the Photos page's filter to keep, or
// id (several): the pictures chosen).
func HandlePhotoAlbumCreate(c *gin.Context) {
	acc := accessOf(c)
	group := c.PostForm("group")

	if acc.Name == "" || !slices.Contains(photoGroups(acc), group) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture group")})

		return
	}

	name, description, ok := albumText(c.PostForm("name"), c.PostForm("description"))
	if !ok {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Give the album a name (at most 200 characters).")},
		)

		return
	}

	a := database.PictureAlbum{
		MediaGroup:  group,
		Username:    acc.Name,
		Name:        name,
		Description: description,
		Visibility:  albumVisibility(acc, c.PostForm("visibility")),
	}

	ids := photoIDs(c)
	if f := c.PostForm("filter"); f != "" && len(ids) == 0 {
		a.Filter = albumFilter(acc, f)
	}

	if len(ids) > 0 {
		a.CoverID = ids[0]
	}

	id, err := database.AddPictureAlbum(&a)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	database.AddPictureAlbumItems(&id, ids)

	c.JSON(
		http.StatusOK,
		gin.H{
			"id":   id,
			"name": name,
			"url":  logger.JoinStrings("/photos/album/", strconv.FormatUint(uint64(id), 10)),
		},
	)
}

// HandlePhotoAlbumEdit changes an album (/photos/album/:id, its owner
// or an admin): action save (name, description, visibility), delete, add
// or remove (id, several; albums of chosen pictures), cover (id).
func HandlePhotoAlbumEdit(c *gin.Context) {
	acc := accessOf(c)

	a := albumByID(acc, c.Param("id"))
	if a == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown album")})

		return
	}

	if !albumEditable(acc, a) {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Only its owner changes an album.")})

		return
	}

	var err error

	switch c.PostForm("action") {
	case "save":
		name, description, ok := albumText(c.PostForm("name"), c.PostForm("description"))
		if !ok {
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("Give the album a name (at most 200 characters).")},
			)

			return
		}

		a.Name, a.Description, a.Visibility = name, description, albumVisibility(
			acc,
			c.PostForm("visibility"),
		)
		err = database.UpdatePictureAlbum(a)

	case "delete":
		err = database.DeletePictureAlbum(&a.ID)
	case "add", "remove":
		ids := photoIDs(c)
		if a.Filter != "" || len(ids) == 0 {
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("Pictures are added by hand only to albums of chosen pictures.")},
			)

			return
		}

		if c.PostForm("action") == "add" {
			database.AddPictureAlbumItems(&a.ID, ids)
		} else {
			database.RemovePictureAlbumItems(&a.ID, ids)
		}

	case "cover":
		ids := photoIDs(c)
		if len(ids) != 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture")})

			return
		}

		a.CoverID = ids[0]
		err = database.UpdatePictureAlbum(a)

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown action"})

		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "name": a.Name})
}

// HandlePhotoAlbumList are the albums the account adds pictures to by hand
// (/photos/albumlist?group=).
func HandlePhotoAlbumList(c *gin.Context) {
	acc := accessOf(c)
	group := c.Query("group")

	out := make([]gin.H, 0)

	if slices.Contains(photoGroups(acc), group) {
		items := database.PictureAlbums(&group, &acc.Name, new(acc.Admin()))
		for itemIndex := range items {
			a := items[itemIndex]
			if a.Filter == "" && albumEditable(acc, &a) {
				out = append(out, gin.H{"id": a.ID, "name": a.Name, "mine": a.Username == acc.Name})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"albums": out})
}

// albumVisibilityLabel is the visibility as the pages say it.
func albumVisibilityLabel(v string) string {
	switch v {
	case database.AlbumGroup:
		return t("Everyone who sees the pictures")
	case database.AlbumPublic:
		return t("Public: everyone, without a login")
	}

	return t("Only me")
}

// PhotoAlbumsPage lists a group's albums (/photos/albums?group=).
func PhotoAlbumsPage(c *gin.Context) {
	acc := accessOf(c)
	groups := photoGroups(acc)

	group := c.Query("group")
	if !slices.Contains(groups, group) && len(groups) > 0 {
		group = groups[0]
	}

	content := html.Div(
		html.Class("alert alert-info"),
		gomponents.Text(t("No picture folders are set up.")),
	)

	if group != "" {
		content = renderPhotoAlbums(acc, groups, &group, requestLanguage(c))
	}

	renderPageIn(c, t("Photo albums"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(photosCSS+ctxMenuCSS)),
		renderEnhancedPageHeader(
			"fa-solid fa-layer-group",
			t("Photo albums"),
			t(
				"Albums keep a filter of the Photos page (new pictures that match appear in them) or pictures you chose.",
			),
		),
		content,
		photoPageScript(c, acc, group),
	))
}

func renderPhotoAlbums(
	acc *userAccess,
	groups []string,
	group *string,
	lang string,
) gomponents.Node {
	tabs := make([]pageTab, 0, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]

		tabs = append(tabs, pageTab{
			icon:   "fa-layer-group",
			label:  collectionDisplayName(config.GetSettingsPicture(g), g),
			href:   logger.JoinStrings("/photos/albums?group=", url.QueryEscape(g)),
			active: g == *group,
		})
	}

	albums := database.PictureAlbums(group, &acc.Name, new(acc.Admin()))
	cards := make([]gomponents.Node, 0, len(albums))

	for albumIndex := range albums {
		a := &albums[albumIndex]
		q := albumQuery(acc, a, lang)
		id := strconv.FormatUint(uint64(a.ID), 10)
		cover := albumCover(acc, a, q)

		kind := t("Chosen pictures")
		if a.Filter != "" {
			kind = t("Filter")
		}

		cards = append(cards, html.A(
			html.Class("card border-0 shadow-sm text-reset text-decoration-none ph-album-card"),
			html.Href(logger.JoinStrings("/photos/album/", id)),
			gomponents.If(cover > 0, html.Img(
				html.Class("card-img-top"),
				html.Src(
					logger.JoinStrings("/photos/thumb/", strconv.FormatUint(uint64(cover), 10)),
				),
				html.Alt(""),
				gomponents.Attr("loading", "lazy"),
			)),
			gomponents.If(
				cover == 0,
				html.Div(
					html.Class("card-img-top ph-album-empty"),
					html.I(html.Class("fa-solid fa-images")),
				),
			),
			html.Div(
				html.Class("card-body p-2"),
				html.Div(html.Class("fw-semibold text-truncate"), gomponents.Text(a.Name)),
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(tf("%d pictures", photoCount(q)), " · ", kind),
					),
				),
				html.Div(
					html.Class("small text-muted text-truncate"),
					gomponents.If(
						a.Visibility == database.AlbumPublic,
						html.I(html.Class("fa-solid fa-globe me-1")),
					),
					gomponents.If(
						a.Visibility == database.AlbumGroup,
						html.I(html.Class("fa-solid fa-users me-1")),
					),
					gomponents.If(
						a.Visibility == database.AlbumPrivate,
						html.I(html.Class("fa-solid fa-lock me-1")),
					),
					gomponents.Text(a.Username),
				),
			),
		))
	}

	if len(cards) == 0 {
		cards = append(cards, html.P(html.Class("text-muted"), gomponents.Text(
			t(
				"No albums yet. On the Photos page, Save as album keeps the filters you chose; Add to album… (a picture's menu or the selection) collects pictures by hand.",
			),
		)))
	}

	return renderLinkTabs(t("Picture groups"), tabs, html.Div(
		html.Div(
			html.Class("d-flex gap-2 mb-3"),
			html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href(logger.JoinStrings("/photos?group=", url.QueryEscape(*group))),
				html.I(html.Class("fa-solid fa-images me-1")),
				gomponents.Text(t("Photos")),
			),
			gomponents.If(photoPublicOn(), html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href("/public/photos"),
				html.Target("_blank"),
				html.I(html.Class("fa-solid fa-globe me-1")),
				gomponents.Text(t("Public albums")),
			)),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-primary"),
				gomponents.Attr("onclick", "phAlbumNew(null, null)"),
				html.I(html.Class("fa-solid fa-plus me-1")),
				gomponents.Text(t("New album")),
			),
		),
		html.Div(html.Class("ph-albums"), gomponents.Group(cards)),
	))
}

// PhotoAlbumPage shows an album (/photos/album/:id).
func PhotoAlbumPage(c *gin.Context) {
	acc := accessOf(c)

	a := albumByID(acc, c.Param("id"))
	if a == nil {
		c.Redirect(http.StatusSeeOther, "/photos/albums")

		return
	}

	q := albumQuery(acc, a, requestLanguage(c))
	editable := albumEditable(acc, a)

	// The album's filter as the form the share dialog shares ("view").
	hidden := []gomponents.Node{
		html.Input(html.Type("hidden"), html.Name("group"), html.Value(a.MediaGroup)),
	}

	for valueKey, vs := range q.values() {
		if valueKey == "group" {
			continue
		}

		for valueIndex := range vs {
			v := vs[valueIndex]

			hidden = append(
				hidden,
				html.Input(html.Type("hidden"), html.Name(valueKey), html.Value(v)),
			)
		}
	}

	button := func(icon, label, onclick, cls string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class(logger.JoinStrings("btn btn-sm ", cls)),
			gomponents.Attr("onclick", onclick),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	kind := t("Chosen pictures")
	if a.Filter != "" {
		kind = t("Filter: new pictures that match appear here")
	}

	state := logger.JoinStrings("window.phAlbum = ", string(jsonValue(gin.H{
		"id":          a.ID,
		"name":        a.Name,
		"description": a.Description,
		"visibility":  a.Visibility,
		"manual":      a.Filter == "",
		"editable":    editable,
	})), "; window.phShareTitle = ", jsString(a.Name), ";")

	renderPageIn(c, a.Name, false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(photosCSS+ctxMenuCSS)),
		renderEnhancedPageHeader("fa-solid fa-layer-group", a.Name, a.Description),
		html.Div(
			html.Class("card border-0 shadow-sm mb-3"),
			html.Div(
				html.Class("card-body d-flex flex-wrap gap-2 align-items-center"),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary"),
					html.Href(
						logger.JoinStrings("/photos/albums?group=", url.QueryEscape(a.MediaGroup)),
					),
					html.I(html.Class("fa-solid fa-arrow-left me-1")),
					gomponents.Text(t("Albums")),
				),
				html.Span(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(
							a.Username,
							" · ",
							albumVisibilityLabel(a.Visibility),
							" · ",
							kind,
						),
					),
				),
				html.Span(html.Class("flex-grow-1")),
				gomponents.If(a.Visibility == database.AlbumPublic && photoPublicOn(), html.A(
					html.Class("btn btn-sm btn-outline-secondary"),
					html.Href(publicAlbumPath(a.ID)),
					html.Target("_blank"),
					html.I(html.Class("fa-solid fa-globe me-1")),
					gomponents.Text(t("Public page")),
				)),
				gomponents.If(
					acc.Admin() || acc.CanShare(),
					button(
						"fa-share-nodes",
						t("Share…"),
						"phShare(false)",
						"btn-outline-secondary",
					),
				),
				gomponents.If(
					editable,
					button("fa-pen", t("Edit…"), "phAlbumEdit()", "btn-outline-secondary"),
				),
				gomponents.If(
					editable,
					button("fa-trash", t("Delete"), "phAlbumDelete()", "btn-outline-danger"),
				),
			),
		),
		html.Form(html.ID("phForm"), html.Class("d-none"), gomponents.Group(hidden)),
		html.Div(html.ID("phGrid"), renderPhotoGrid(q, "/photos", "")),
		renderPhotoViewer(),
		html.Script(gomponents.Raw(state)),
		photoPageScript(c, acc, a.MediaGroup),
	))
}
