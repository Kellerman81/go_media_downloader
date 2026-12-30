package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The admin's list of group galleries (share_gallery.go is the gallery):
// create, change, new link, delete. Admins only.

// galleryGroups are the picture groups with an upload folder (a gallery's
// folder goes below it).
func galleryGroups() []string {
	var out []string

	items := config.GetSettingsPictureAll()
	for itemIndex := range items {
		g := items[itemIndex]
		if g.Name != "" && photos.UploadRoot(&g) != "" {
			out = append(out, g.Name)
		}
	}

	return out
}

// PhotoGalleriesPage lists the galleries with the form for a new one or
// the one of ?edit= (/photos/galleries).
func PhotoGalleriesPage(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	var edit *database.PictureGallery

	if id, err := strconv.ParseUint(c.Query("edit"), 10, 64); err == nil {
		edit, _ = database.GetPictureGallery(new(uint(id)))
	}

	renderPhotoGalleries(c, edit, "")
}

// renderPhotoGalleries is the page, with msg as an error above the form.
func renderPhotoGalleries(c *gin.Context, edit *database.PictureGallery, msg string) {
	csrf := c.GetString("csrf_token")
	groups := galleryGroups()

	items := database.PictureGalleries()
	rows := make([]gomponents.Node, 0, len(items))

	for itemIndex := range items {
		g := items[itemIndex]
		id := strconv.FormatUint(uint64(g.ID), 10)
		link := adminPageURL(c, logger.JoinStrings(galleryPrefix, g.Token))

		var flags []string

		if g.PasswordHash != "" {
			flags = append(flags, t("Password"))
		}

		if g.AllowUpload {
			flags = append(flags, t("Uploads"))
		}

		if g.AllowDownload {
			flags = append(flags, t("Downloads"))
		}

		if g.AllowFeedback {
			flags = append(flags, t("Likes and comments"))
		}

		expires := t("never")
		if g.ExpiresAt != "" {
			if exp, err := time.Parse(database.ShareTimeFormat, g.ExpiresAt); err == nil {
				expires = exp.Local().Format("2006-01-02 15:04")
			}

			if g.Expired(time.Now()) {
				expires = logger.JoinStrings(expires, " (", t("expired"), ")")
			}
		}

		post := func(action, label, cls, confirm string) gomponents.Node {
			return html.Form(
				html.Method("post"),
				html.Action(logger.JoinStrings("/photos/gallery/", id, "/", action)),
				html.Class("d-inline"),
				gomponents.If(
					confirm != "",
					gomponents.Attr(
						"onsubmit",
						logger.JoinStrings("return confirm(", jsString(confirm), ")"),
					),
				),
				html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
				html.Button(
					html.Type("submit"),
					html.Class(logger.JoinStrings("btn btn-sm ", cls)),
					gomponents.Text(label),
				),
			)
		}

		rows = append(rows, html.Tr(
			html.Td(html.Class("fw-semibold"), gomponents.Text(g.Name)),
			html.Td(gomponents.Text(logger.JoinStrings(g.MediaGroup, " / ", g.Folder))),
			html.Td(
				html.Class("text-break"),
				html.Code(html.Class("user-select-all small"), gomponents.Text(link)),
			),
			html.Td(html.Class("small"), gomponents.Text(logger.JoinStringsSep(flags, ", "))),
			html.Td(
				html.Class("small"),
				gomponents.Text(logger.JoinStringsSep(g.MemberList(), ", ")),
			),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(expires)),
			html.Td(
				html.Class("text-nowrap"),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					html.Href(link),
					html.Target("_blank"),
					html.Rel("noopener"),
					gomponents.Text(t("Open")),
				),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					html.Href(logger.JoinStrings("/photos/galleries?edit=", id)),
					gomponents.Text(t("Edit")),
				),
				post(
					"token",
					t("New link"),
					"btn-outline-secondary me-1",
					t("Make a new link? The old one stops working."),
				),
				post(
					"delete",
					t("Delete"),
					"btn-outline-danger",
					t("Delete this gallery? Its pictures stay."),
				),
			),
		))
	}

	list := html.P(html.Class("text-muted"), gomponents.Text(t("No galleries yet.")))

	if len(rows) > 0 {
		list = html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(gomponents.Text(t("Name"))),
				html.Th(gomponents.Text(t("Folder"))),
				html.Th(gomponents.Text(t("Link"))),
				html.Th(gomponents.Text(t("Allowed"))),
				html.Th(gomponents.Text(t("Members"))),
				html.Th(gomponents.Text(t("Expires"))),
				html.Th(),
			)),
			html.TBody(rows...),
		))
	}

	var content gomponents.Node

	if len(groups) == 0 {
		content = html.Div(
			html.Class("alert alert-info"),
			gomponents.Text(
				t("A gallery needs a picture group with an upload folder (data_import)."),
			),
		)
	} else {
		content = gomponents.Group([]gomponents.Node{
			gomponents.If(
				msg != "",
				html.Div(
					html.Class("alert alert-danger"),
					html.Role("alert"),
					gomponents.Text(msg),
				),
			),
			renderPhotoGalleryForm(csrf, groups, edit),
			html.H5(html.Class("mt-4"), gomponents.Text(t("Galleries"))),
			list,
		})
	}

	renderPageIn(c, t("Photo galleries"), false, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-people-group",
			t("Photo galleries"),
			t(
				"A gallery is a link for a group of people: guests enter their name, members log in with their account. Everyone sees the pictures of the gallery folder and uploads into a folder with their name.",
			),
		),
		photosBackLink(),
		content,
	))
}

func renderPhotoGalleryForm(
	csrf string,
	groups []string,
	g *database.PictureGallery,
) gomponents.Node {
	editing := g != nil && g.ID > 0
	if !editing {
		g = &database.PictureGallery{AllowUpload: true, AllowDownload: true, AllowFeedback: true}
	}

	label := func(id, text string) gomponents.Node {
		return html.Label(html.Class("form-label small mb-1"), html.For(id), gomponents.Text(text))
	}

	check := func(name, text string, on bool) gomponents.Node {
		return html.Div(
			html.Class("form-check form-check-inline"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input"),
				html.Name(name),
				html.ID(logger.JoinStrings("gal-", name)),
				html.Value("1"),
				gomponents.If(on, html.Checked()),
			),
			html.Label(
				html.Class("form-check-label"),
				html.For(logger.JoinStrings("gal-", name)),
				gomponents.Text(text),
			),
		)
	}

	expires := make([]gomponents.Node, 0)
	if editing {
		expires = append(
			expires,
			html.Option(html.Value("keep"), html.Selected(), gomponents.Text(t("keep"))),
		)
	}

	oList := [][2]string{
		{"never", t("never")},
		{"1d", t("1 day")},
		{"7d", t("7 days")},
		{"30d", t("30 days")},
		{"90d", t("90 days")},
		{"1y", t("1 year")},
	}
	for oIndex := range oList {
		o := &oList[oIndex]

		expires = append(
			expires,
			html.Option(
				html.Value(o[0]),
				gomponents.If(!editing && o[0] == "never", html.Selected()),
				gomponents.Text(o[1]),
			),
		)
	}

	groupOpts := make([]gomponents.Node, 0, len(groups))
	for groupIndex := range groups {
		name := groups[groupIndex]

		groupOpts = append(
			groupOpts,
			html.Option(
				html.Value(name),
				gomponents.If(name == g.MediaGroup, html.Selected()),
				gomponents.Text(name),
			),
		)
	}

	title := t("New gallery")
	if editing {
		title = tf("Edit gallery %s", g.Name)
	}

	return html.Form(
		html.Method("post"),
		html.Action("/photos/galleries"),
		html.Class("card border-0 shadow-sm"),
		html.Div(
			html.Class("card-body"),
			html.H5(html.Class("card-title"), gomponents.Text(title)),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			gomponents.If(
				editing,
				html.Input(
					html.Type("hidden"),
					html.Name("id"),
					html.Value(strconv.FormatUint(uint64(g.ID), 10)),
				),
			),
			html.Div(
				html.Class("row g-2"),
				html.Div(
					html.Class("col-md-4"),
					label("gal-name", t("Name")),
					html.Input(
						html.Class("form-control form-control-sm"),
						html.ID("gal-name"),
						html.Name("name"),
						html.Required(),
						html.MaxLength("200"),
						html.Value(g.Name),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					label("gal-group", t("Picture group")),
					html.Select(
						append(
							[]gomponents.Node{
								html.Class("form-select form-select-sm"),
								html.ID("gal-group"),
								html.Name("group"),
							},
							groupOpts...)...),
				),
				html.Div(
					html.Class("col-md-4"),
					label(
						"gal-folder",
						t("Folder (below the group's upload folder; empty: the name)"),
					),
					html.Input(
						html.Class("form-control form-control-sm"),
						html.ID("gal-folder"),
						html.Name("folder"),
						html.MaxLength("200"),
						html.Value(g.Folder),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					label("gal-password", t("Password (optional)")),
					html.Input(
						html.Type("password"),
						html.Class("form-control form-control-sm"),
						html.ID("gal-password"),
						html.Name("password"),
						gomponents.Attr("autocomplete", "new-password"),
						gomponents.If(
							editing && g.PasswordHash != "",
							html.Placeholder(t("unchanged")),
						),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					label("gal-expires", t("Works for")),
					html.Select(
						append(
							[]gomponents.Node{
								html.Class("form-select form-select-sm"),
								html.ID("gal-expires"),
								html.Name("expires"),
							},
							expires...)...),
				),
				html.Div(
					html.Class("col-md-4"),
					label("gal-members", t("Members (user names, one per line)")),
					html.Textarea(
						html.Class("form-control form-control-sm"),
						html.ID("gal-members"),
						html.Name("members"),
						html.Rows("2"),
						gomponents.Text(g.Members),
					),
				),
			),
			html.Div(
				html.Class("mt-2"),
				check("upload", t("Uploads"), g.AllowUpload),
				check("download", t("Downloading the originals"), g.AllowDownload),
				check("feedback", t("Likes and comments"), g.AllowFeedback),
				gomponents.If(
					editing && g.PasswordHash != "",
					check("nopassword", t("Remove the password"), false),
				),
			),
			html.Div(
				html.Class("mt-3"),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-primary me-2"),
					gomponents.Text(t("Save")),
				),
				gomponents.If(
					editing,
					html.A(
						html.Class("btn btn-sm btn-secondary"),
						html.Href("/photos/galleries"),
						gomponents.Text(t("Cancel")),
					),
				),
			),
		),
	)
}

// HandlePhotoGallerySave creates or changes a gallery (POST
// /photos/galleries: id, name, group, folder, password, nopassword,
// members, upload, download, feedback, expires).
func HandlePhotoGallerySave(c *gin.Context) {
	acc := accessOf(c)
	if !acc.Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	g := &database.PictureGallery{}

	if id, err := strconv.ParseUint(c.PostForm("id"), 10, 64); err == nil {
		old, err := database.GetPictureGallery(new(uint(id)))
		if err != nil || old == nil || old.ID == 0 {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		g = old
	}

	g.Name = strings.TrimSpace(c.PostForm("name"))
	g.MediaGroup = c.PostForm("group")
	g.Folder = safeAlbumName(c.PostForm("folder"))

	if g.Folder == "" {
		g.Folder = safeAlbumName(g.Name)
	}

	var members []string

	items := strings.Split(c.PostForm("members"), "\n")
	for itemIndex := range items {
		m := items[itemIndex]
		if m = strings.TrimSpace(
			m,
		); m != "" &&
			!slices.ContainsFunc(members, func(x string) bool { return strings.EqualFold(x, m) }) {
			members = append(members, m)
		}
	}

	g.Members = logger.JoinStringsSep(members, "\n")
	g.AllowUpload = c.PostForm("upload") == "1"
	g.AllowDownload = c.PostForm("download") == "1"
	g.AllowFeedback = c.PostForm("feedback") == "1"

	fail := func(msg string) { renderPhotoGalleries(c, g, msg) }

	switch {
	case g.Name == "" || len([]rune(g.Name)) > 200:
		fail(t("Enter a name (up to 200 characters)."))

		return

	case !slices.Contains(galleryGroups(), g.MediaGroup):
		fail(t("Choose a picture group with an upload folder."))

		return

	case galleryFolderIsAccount(g.Folder):
		fail(t("This folder is an account's upload folder: choose another one."))

		return
	}

	for memberIndex := range members {
		m := members[memberIndex]
		if u, err := database.GetUserByName(
			&m,
		); (err != nil || u.ID == 0) &&
			!strings.EqualFold(m, DefaultUsername) {
			fail(tf("There is no account %s.", m))

			return
		}
	}

	switch pw := c.PostForm("password"); {
	case pw != "":
		h, err := database.HashSharePassword(pw)
		if err != nil {
			fail(t("The password needs at least 4 characters"))

			return
		}

		g.PasswordHash = h

	case c.PostForm("nopassword") == "1":
		g.PasswordHash = ""
	}

	switch v := c.PostForm("expires"); v {
	case "keep":
	case "never", "":
		g.ExpiresAt = ""
	default:
		exp, ok := shareExpiry(v, time.Now())
		if !ok {
			fail(t("Unknown duration"))

			return
		}

		g.ExpiresAt = exp.UTC().Format(database.ShareTimeFormat)
	}

	var err error

	if g.ID == 0 {
		g.Token, g.CreatedBy = newShareToken(), acc.Name
		_, err = database.AddPictureGallery(g)
	} else {
		err = database.UpdatePictureGallery(g)
	}

	if err != nil {
		fail(err.Error())

		return
	}

	c.Redirect(http.StatusSeeOther, "/photos/galleries")
}

// galleryFolderIsAccount: an account's own upload folder has the name of
// the account, so a gallery can't use it.
func galleryFolderIsAccount(folder string) bool {
	if strings.EqualFold(folder, DefaultUsername) {
		return true
	}

	account := folder

	u, err := database.GetUserByName(&account)

	return err == nil && u.ID > 0
}

// HandlePhotoGalleryAction deletes a gallery or gives it a new link (POST
// /photos/gallery/:id/:action, action delete or token).
func HandlePhotoGalleryAction(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	g, err := database.GetPictureGallery(new(uint(id)))
	if err != nil || g == nil || g.ID == 0 {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	switch c.Param("action") {
	case "delete":
		err = database.DeletePictureGallery(&g.ID)
	case "token":
		err = database.ExecNErr(
			"update picture_galleries set token = ? where id = ?",
			newShareToken(),
			&g.ID,
		)

	default:
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if err != nil {
		renderPhotoGalleries(c, nil, err.Error())

		return
	}

	c.Redirect(http.StatusSeeOther, "/photos/galleries")
}
