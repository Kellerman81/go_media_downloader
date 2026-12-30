package api

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/webdav"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Group galleries (/gallery/:token): guests enter a name (and the
// gallery's password), members log in with their account; everyone sees
// the pictures of the gallery folder and uploads into a subfolder named
// after them. The same over WebDAV (/gallerydav/:token/, Basic auth: the
// name and the gallery's password, or a member's login). Uploads that are
// in the gallery already, under any name, are skipped.

const (
	galleryPrefix    = "/gallery/"
	galleryDavPrefix = "/gallerydav/"
	galleryNameMax   = 60
)

var (
	// galleryJoinLimit is how many names an address joins with per hour:
	// each name votes once.
	galleryJoinLimit = &publicLimiter{
		max:    30,
		window: time.Hour,
		hits:   make(map[string][]time.Time),
	}
	// galleryUploadLimit is how many files an address uploads per hour.
	galleryUploadLimit = &publicLimiter{
		max:    1000,
		window: time.Hour,
		hits:   make(map[string][]time.Time),
	}
)

// galleryDavMethods are photoSyncMethods: reading, folders, uploads, a
// rename of the own files; no DELETE.
var galleryDavMethods = photoSyncMethods

// galleryOf is the gallery of the request's :token while it is open, else
// nil (after the not-found page).
func galleryOf(c *gin.Context) *database.PictureGallery {
	g, err := galleryByToken(new(c.Param("token")))
	if err != nil || g == nil || g.ID == 0 || g.Expired(time.Now()) || galleryDir(g) == "" {
		sharePage(
			c,
			http.StatusNotFound,
			t("Link not found"),
			html.P(gomponents.Text(t("This link doesn’t exist or has expired."))),
		)

		return nil
	}

	return g
}

// galleryDir is the gallery's folder: below the upload folder of its
// picture group; "" when the group has none.
func galleryDir(g *database.PictureGallery) string {
	pg := config.GetSettingsPicture(logger.JoinStrings(config.PicturePrefix, g.MediaGroup))
	if pg == nil {
		return ""
	}

	root, folder := photos.UploadRoot(pg), safeAlbumName(g.Folder)
	if root == "" || folder == "" {
		return ""
	}

	return logger.JoinStrings(root, "/", folder)
}

// galleryQuery is the grid of the gallery's pictures.
func galleryQuery(g *database.PictureGallery) photoQuery {
	q := photoQueryOf(url.Values{})

	q.Group, q.Folder = g.MediaGroup, []string{galleryDir(g)}

	return q
}

// galleryCookie is the name and value of the cookie of a visitor: guest
// or member by name. A member's value depends on its password hash (a new
// password logs it out), every value on the gallery's password.
func galleryCookie(g *database.PictureGallery, name string, member bool) (string, string) {
	kind, secret := "guest", ""
	if member {
		kind = "member"
		secret = galleryMemberSecret(name)
	}

	mac := rememberMAC(
		rememberServerSecret(),
		"gallery",
		g.Token,
		g.PasswordHash,
		kind,
		name,
		secret,
	)

	return logger.JoinStrings("gmd_gal_", g.Token[:12]),
		logger.JoinStrings(kind, ".", base64.RawURLEncoding.EncodeToString(
			[]byte(name),
		), ".", hex.EncodeToString(
			mac,
		))
}

// galleryMemberSecret is what a member's cookie depends on: its password
// hash (the built-in admin: its web password).
func galleryMemberSecret(name string) string {
	if strings.EqualFold(name, DefaultUsername) {
		return webPassword()
	}

	account := name

	u, err := database.GetUserByName(&account)
	if err != nil || u.ID == 0 {
		return ""
	}

	return u.PasswordHash
}

// galleryMember reports whether a login is a member: listed, or an admin.
func galleryMember(g *database.PictureGallery, acc *userAccess) bool {
	return acc != nil && (acc.Admin() || g.IsMember(acc.Name))
}

// galleryVisitor is who the browser is in the gallery: its name, whether
// a member; false without a valid cookie.
func galleryVisitor(c *gin.Context, g *database.PictureGallery) (string, bool, bool) {
	cname, _ := galleryCookie(g, "", false)

	v, err := c.Cookie(cname)
	if err != nil {
		return "", false, false
	}

	kind, rest, _ := strings.Cut(v, ".")
	enc, _, _ := strings.Cut(rest, ".")

	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(raw) == 0 {
		return "", false, false
	}

	name, member := string(raw), kind == "member"
	if member && !g.IsMember(name) && !strings.EqualFold(name, DefaultUsername) {
		if u, err := database.GetUserByName(&name); err != nil || u.Role != database.RoleAdmin {
			return "", false, false
		}
	}

	_, want := galleryCookie(g, name, member)
	if !hmac.Equal([]byte(v), []byte(want)) {
		return "", false, false
	}

	return name, member, true
}

func gallerySetVisitor(c *gin.Context, g *database.PictureGallery, name string, member bool) {
	cname, value := galleryCookie(g, name, member)

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(
		cname,
		value,
		365*24*3600,
		logger.JoinStrings(galleryPrefix, g.Token),
		"",
		c.Request.TLS != nil,
		true,
	)
}

// galleryGuestName is a guest's name cleaned, "" when unusable.
func galleryGuestName(s string) string {
	s = logger.JoinStringsSep(strings.Fields(s), " ")
	if len([]rune(s)) > galleryNameMax || safeAlbumName(s) == "" {
		return ""
	}

	return s
}

// HandleGalleryPage shows a gallery (/gallery/:token): the join form,
// or the pictures with the upload.
func HandleGalleryPage(c *gin.Context) {
	g := galleryOf(c)
	if g == nil {
		return
	}

	name, member, ok := galleryVisitor(c, g)
	if !ok {
		galleryJoinPage(c, g, http.StatusOK, "")

		return
	}

	galleryPage(c, g, name, member)
}

// HandleGalleryJoin lets a guest in by name (and the gallery's password).
func HandleGalleryJoin(c *gin.Context) {
	g := galleryOf(c)
	if g == nil {
		return
	}

	ip, now := c.ClientIP(), time.Now()
	if loginLimiter.blockedFor(ip, now) > 0 {
		galleryJoinPage(
			c,
			g,
			http.StatusTooManyRequests,
			t("Too many failed attempts. Try again later"),
		)

		return
	}

	if g.PasswordHash != "" &&
		!checkSharedPassword(
			logger.JoinStrings("gallery:", g.Token),
			g.PasswordHash,
			c.PostForm("password"),
		) {
		loginLimiter.fail(ip, now)
		galleryJoinPage(c, g, http.StatusUnauthorized, t("Wrong password"))

		return
	}

	name := galleryGuestName(c.PostForm("name"))

	switch {
	case name == "":
		galleryJoinPage(c, g, http.StatusBadRequest, t("Enter your name (up to 60 characters)."))

		return

	case g.IsMember(name) || strings.EqualFold(name, DefaultUsername):
		galleryJoinPage(
			c,
			g,
			http.StatusBadRequest,
			t("This name belongs to an account: log in with it below."),
		)

		return
	}

	if !galleryJoinLimit.allow(ip, now) {
		galleryJoinPage(
			c,
			g,
			http.StatusTooManyRequests,
			t("Too many requests from here. Try again later."),
		)

		return
	}

	loginLimiter.reset(ip)
	gallerySetVisitor(c, g, name, false)
	c.Redirect(http.StatusSeeOther, logger.JoinStrings(galleryPrefix, g.Token))
}

// HandleGalleryLogin lets a member in with its account.
func HandleGalleryLogin(c *gin.Context) {
	g := galleryOf(c)
	if g == nil {
		return
	}

	ip, now := c.ClientIP(), time.Now()
	if loginLimiter.blockedFor(ip, now) > 0 {
		galleryJoinPage(
			c,
			g,
			http.StatusTooManyRequests,
			t("Too many failed attempts. Try again later"),
		)

		return
	}

	acc, ok := authenticateUser(c.PostForm("username"), c.PostForm("password"))
	if !ok || !galleryMember(g, acc) {
		loginLimiter.fail(ip, now)
		galleryJoinPage(
			c,
			g,
			http.StatusUnauthorized,
			t("Wrong user name or password, or not a member of this gallery"),
		)

		return
	}

	loginLimiter.reset(ip)
	gallerySetVisitor(c, g, acc.Name, true)
	c.Redirect(http.StatusSeeOther, logger.JoinStrings(galleryPrefix, g.Token))
}

// HandleGalleryLeave forgets the visitor (another name, another account).
func HandleGalleryLeave(c *gin.Context) {
	g := galleryOf(c)
	if g == nil {
		return
	}

	cname, _ := galleryCookie(g, "", false)

	c.SetCookie(
		cname,
		"",
		-1,
		logger.JoinStrings(galleryPrefix, g.Token),
		"",
		c.Request.TLS != nil,
		true,
	)
	c.Redirect(http.StatusSeeOther, logger.JoinStrings(galleryPrefix, g.Token))
}

func galleryJoinPage(c *gin.Context, g *database.PictureGallery, status int, msg string) {
	field := func(typ, name, label string, attrs ...gomponents.Node) gomponents.Node {
		return html.Div(
			html.Class("mb-2"),
			html.Label(
				html.Class("form-label small mb-1"),
				html.For(logger.JoinStrings("gal-", name)),
				gomponents.Text(label),
			),
			html.Input(append([]gomponents.Node{
				html.Type(
					typ,
				),
				html.Name(name),
				html.ID(logger.JoinStrings("gal-", name)),
				html.Class("form-control"),
				html.Required(),
			}, attrs...)...),
		)
	}

	sharePage(c, status, g.Name, html.Div(
		html.Class("mx-auto"),
		html.Style("max-width:24rem"),
		html.H1(html.Class("h4 mb-1"), gomponents.Text(g.Name)),
		html.P(
			html.Class("text-muted small"),
			gomponents.Text(
				t("A gallery to see and share pictures together. Enter your name to take part."),
			),
		),
		gomponents.If(
			msg != "",
			html.Div(
				html.Class("alert alert-danger py-2"),
				html.Role("alert"),
				gomponents.Text(msg),
			),
		),
		html.Form(
			html.Method("post"),
			html.Action(logger.JoinStrings(galleryPrefix, g.Token, "/join")),
			field(
				"text",
				"name",
				t("Your name"),
				html.MaxLength(strconv.Itoa(galleryNameMax)),
				html.AutoFocus(),
				gomponents.Attr("autocomplete", "name"),
			),
			gomponents.If(
				g.PasswordHash != "",
				field("password", "password", t("Password of the gallery")),
			),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary w-100 mt-2"),
				gomponents.Text(t("Open the gallery")),
			),
		),
		gomponents.If(len(g.MemberList()) > 0, html.Details(
			html.Class("mt-4"),
			html.Summary(html.Class("small"), gomponents.Text(t("Log in with your account"))),
			html.Form(
				html.Method("post"),
				html.Action(logger.JoinStrings(galleryPrefix, g.Token, "/login")),
				html.Class("mt-2"),
				field(
					"text",
					"username",
					t("User name"),
					gomponents.Attr("autocomplete", "username"),
				),
				field(
					"password",
					"password",
					t("Password"),
					gomponents.Attr("autocomplete", "current-password"),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-outline-primary w-100 mt-2"),
					gomponents.Text(t("Log in")),
				),
			),
		)),
	))
}

// galleryDavHelp tells how to upload to a gallery from an app: the address,
// the login, the steps per kind of app and their downloads.
func galleryDavHelp(dav, davLogin string) gomponents.Node {
	step := func(title, text string, downloads [][3]string) gomponents.Node {
		return html.Li(
			html.Class("mb-2"),
			html.Strong(gomponents.Text(logger.JoinStrings(title, ": "))),
			gomponents.Text(text),
			helpDownloads(downloads),
		)
	}

	return html.Div(
		html.Class("mt-1"),
		gomponents.Text(logger.JoinStrings(t("Address:"), " ")),
		html.Code(html.Class("user-select-all"), gomponents.Text(dav)),
		html.Br(),
		gomponents.Text(davLogin),
		html.Ul(
			html.Class("ps-3 mt-2 mb-2"),
			step(t("Photo sync apps"), t(
				"PhotoSync, DavRoll, FolderSync and the like: add a WebDAV server with this address and the login above, then choose the folder with your name as the target of the transfer.",
			), photoSyncDownloads()),
			step(t("File managers"), t(
				"Owlfiles, FE File Explorer, Cyberduck, WinSCP, the macOS Finder (Go → Connect to Server) or the Windows Explorer (Map network drive): connect with this address and the login above, then copy your pictures into the folder with your name.",
			), webdavFileAppDownloads()),
		),
		html.P(
			html.Class("mb-2"),
			gomponents.Text(
				t(
					"In PhotoSync turn on Preserve File Dates (settings of the WebDAV target): pictures without a date of their own, such as those saved from a messenger, then keep the date they were taken instead of the upload time.",
				),
			),
		),
		gomponents.Text(t(
			"Only pictures and videos are taken, into the folder with your name. Nothing is overwritten: a picture that is in the gallery already (the same file, whoever sent it) is skipped, another one with the same name is kept under a new name. New pictures show up after a short scan.",
		)),
	)
}

func galleryPage(c *gin.Context, g *database.PictureGallery, name string, member bool) {
	base := logger.JoinStrings(galleryPrefix, g.Token)
	q := galleryQuery(g)
	total := photoCount(q)
	dav := adminPageURL(c, logger.JoinStrings(galleryDavPrefix, g.Token, "/"))

	davLogin := t("User name: your name; password: the gallery's password.")
	if g.PasswordHash == "" {
		davLogin = t("User name: your name; any password.")
	}

	if member {
		davLogin = t("User name and password: your account.")
	}

	info := []string{tf("%d pictures", total)}
	if g.ExpiresAt != "" {
		if exp, err := time.Parse(database.ShareTimeFormat, g.ExpiresAt); err == nil {
			info = append(info, tf("Available until %s", exp.Local().Format("2006-01-02 15:04")))
		}
	}

	sharePageWide(c, http.StatusOK, g.Name, "80rem", gomponents.Group([]gomponents.Node{
		html.Div(
			html.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
			html.Div(
				html.Class("flex-grow-1"),
				html.H1(html.Class("h4 mb-1"), gomponents.Text(g.Name)),
				html.Div(
					html.Class("text-muted small"),
					gomponents.Text(logger.JoinStringsSep(info, " · ")),
				),
			),
			html.Form(
				html.Method("post"),
				html.Action(logger.JoinStrings(base, "/leave")),
				html.Class("small text-muted"),
				html.I(html.Class("fa-solid fa-user me-1")),
				gomponents.Text(name),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-link btn-sm py-0"),
					gomponents.Text(t("Not you?")),
				),
			),
			html.Input(
				html.Type("range"), html.Class("form-range"), html.ID("phSize"),
				html.Min("90"), html.Max("320"), html.Step("10"), html.Style("width:7rem"),
				gomponents.Attr("aria-label", t("Picture size")),
			),
			gomponents.If(g.AllowUpload, html.Label(
				html.Class("btn btn-primary btn-sm mb-0"),
				html.I(html.Class("fa-solid fa-upload me-2")),
				gomponents.Text(t("Upload pictures")),
				html.Input(
					html.Type("file"),
					html.ID("galFiles"),
					html.Class("d-none"),
					html.Multiple(),
					html.Accept("image/*,video/*"),
				),
			)),
			gomponents.If(g.AllowDownload && total > 0, html.A(
				html.Class("btn btn-outline-primary btn-sm"),
				html.Href(logger.JoinStrings(base, "/zip")),
				gomponents.Attr("download"),
				html.I(html.Class("fa-solid fa-file-zipper me-2")),
				gomponents.Text(t("Download all as ZIP")),
			)),
		),
		html.Div(html.ID("galStatus"), html.Class("small mb-2"), html.Role("status")),
		gomponents.If(g.AllowUpload, html.Details(
			html.Class("small text-muted mb-3"),
			html.Summary(gomponents.Text(t("Upload from an app (WebDAV)"))),
			galleryDavHelp(dav, davLogin),
		)),
		html.Div(html.ID("phGrid"), renderPhotoGrid(q, base, "")),
		renderPhotoViewer(),
		html.Script(gomponents.Raw(
			logger.JoinStrings("var phBase = ", jsString(
				base,
			), ", phAdmin = false, phDownload = ", strconv.FormatBool(
				g.AllowDownload,
			), ", phNoInfo = false, phInteract = ", strconv.FormatBool(
				g.AllowFeedback,
			), ", phFilterable = false, phCsrf = '', phGroup = '';\n"+photosJS+galleryJS),
		)),
	}), html.StyleEl(gomponents.Raw(photosCSS)), html.Script(gomponents.Raw(trJS)),
		html.Script(html.Src("https://unpkg.com/htmx.org@2.0.11/dist/htmx.min.js")))
}

// galleryJS uploads the chosen files one by one and reloads the page.
const galleryJS = `
(function () {
	var input = document.getElementById('galFiles');
	if (!input) { return; }
	var status = document.getElementById('galStatus');
	input.addEventListener('change', function () {
		var files = Array.prototype.slice.call(input.files), saved = 0, skipped = 0, failed = 0, i = 0;
		if (!files.length) { return; }
		input.disabled = true;
		var show = function (pct) {
			status.textContent = _tf('Uploading %d of %d', Math.min(i + 1, files.length), files.length) + (pct != null ? ' (' + pct + ' %)' : '') +
				' · ' + _tf('%d saved', saved) + ', ' + _tf('%d already there', skipped) + (failed ? ', ' + _tf('%d failed', failed) : '');
		};
		var next = function () {
			if (i >= files.length) {
				status.textContent = _tf('%d saved', saved) + ', ' + _tf('%d already there', skipped) + (failed ? ', ' + _tf('%d failed', failed) : '');
				if (saved) { status.textContent += ' · ' + _t('The new pictures appear in a moment.'); setTimeout(function () { location.reload(); }, 4000); }
				input.disabled = false; input.value = '';
				return;
			}
			var fd = new FormData();
			fd.append('file', files[i], files[i].name);
			var x = new XMLHttpRequest();
			x.open('POST', phBase + '/upload');
			x.upload.onprogress = function (e) { if (e.lengthComputable) { show(Math.round(e.loaded * 100 / e.total)); } };
			x.onload = function () {
				var d = {};
				try { d = JSON.parse(x.responseText); } catch (e) {}
				saved += d.saved || 0; skipped += d.skipped || 0; failed += d.failed || (x.status >= 400 && !d.skipped ? 1 : 0);
				i++; next();
			};
			x.onerror = function () { failed++; i++; next(); };
			show(0);
			x.send(fd);
		};
		next();
	});
})();
`

// galleryVisitorOf is the visitor of an open gallery for the data routes:
// false (after a 404) without one.
func galleryVisitorOf(c *gin.Context) (*database.PictureGallery, string, bool) {
	g, err := galleryByToken(new(c.Param("token")))
	if err != nil || g == nil || g.ID == 0 || g.Expired(time.Now()) || galleryDir(g) == "" {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, "", false
	}

	name, _, ok := galleryVisitor(c, g)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, "", false
	}

	return g, name, true
}

// galleryByToken is the gallery of a link as its visitors get it: without
// downloads where its media group has them switched off.
func galleryByToken(token *string) (*database.PictureGallery, error) {
	g, err := database.GetPictureGalleryByToken(token)
	if err == nil && g != nil &&
		groupNameDisables(pictureAccessName(g.MediaGroup), groupDownload) {
		g.AllowDownload = false
	}

	return g, err
}

// galleryPhotoOf is the request's :id picture when it is in the gallery.
func galleryPhotoOf(c *gin.Context) (*database.Picture, *database.PictureGallery, bool) {
	p, g, _, ok := galleryVisitorPhoto(c)

	return p, g, ok
}

// galleryVisitorPhoto is galleryPhotoOf with the visitor's name.
func galleryVisitorPhoto(
	c *gin.Context,
) (*database.Picture, *database.PictureGallery, string, bool) {
	g, name, ok := galleryVisitorOf(c)
	if !ok {
		return nil, nil, "", false
	}

	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	where, args := galleryQuery(g).where()

	if err != nil || !database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"select exists(select 1 from pictures p where ",
			where,
			" and p.id = ?)",
		),
		append(args, id)...) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, "", false
	}

	p, err := database.GetPicture(new(uint(id)))
	if err != nil || p == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, "", false
	}

	return p, g, name, true
}

// galleryVoter is the key of a gallery visitor's votes and comments: likes
// and comments are the picture's, shared with the public albums and every
// gallery that shows it, one vote per visitor of each.
func galleryVoter(g *database.PictureGallery, name string) string {
	return database.GalleryVoter(g.ID, name)
}

// galleryVoterGallery is the gallery id of a galleryVoter key, 0 for a
// visitor of the public albums.
func galleryVoterGallery(visitor string) uint {
	rest, ok := strings.CutPrefix(visitor, "gallery:")
	if !ok {
		return 0
	}

	id, _, _ := strings.Cut(rest, ":")
	n, _ := strconv.ParseUint(id, 10, 64)

	return uint(n)
}

// galleryUploader is who uploaded a picture of the gallery: the visitor
// folder it is in, "" for one put directly into the gallery folder.
func galleryUploader(g *database.PictureGallery, p *database.Picture) string {
	rel, err := filepath.Rel(galleryDir(g), p.Location)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}

	first, _, nested := strings.Cut(filepath.ToSlash(rel), "/")
	if !nested {
		return ""
	}

	return first
}

func galleryInteract(g *database.PictureGallery, p *database.Picture, name string) publicInteract {
	out := publicInteractOf(&p.ID, new(galleryVoter(g, name)))

	out.Name = name

	return out
}

// HandleGalleryInfo answers a picture's details in a gallery: who uploaded
// it, likes, dislikes and comments.
func HandleGalleryInfo(c *gin.Context) {
	p, g, name, ok := galleryVisitorPhoto(c)
	if !ok {
		return
	}

	info := publicPhotoInfoOf(p)

	info.Uploader = galleryUploader(g, p)

	if g.AllowFeedback {
		pub := galleryInteract(g, p, name)

		info.Public = &pub
	}

	c.JSON(http.StatusOK, info)
}

// HandleGalleryVote likes or dislikes a picture (POST value: 1 or -1; the
// same again takes it back; token from the info).
func HandleGalleryVote(c *gin.Context) {
	p, g, name, ok := galleryVisitorPhoto(c)
	if !ok {
		return
	}

	if !g.AllowFeedback {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Likes and comments are off here.")})

		return
	}

	publicVote(c, &p.ID, new(galleryVoter(g, name)))
}

// HandleGalleryComment stores a visitor's comment under its name (POST
// text, token; website is the field only bots fill), with the spam
// protection of the public albums.
func HandleGalleryComment(c *gin.Context) {
	p, g, name, ok := galleryVisitorPhoto(c)
	if !ok {
		return
	}

	if !g.AllowFeedback {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Likes and comments are off here.")})

		return
	}

	voter := galleryVoter(g, name)
	if !publicTokenValid(c.PostForm("token"), voter, publicCommentMinAge, time.Now()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Reload the page and try again.")})

		return
	}

	if c.PostForm("website") != "" {
		c.JSON(http.StatusOK, gin.H{"ok": true})

		return
	}

	text := strings.TrimSpace(c.PostForm("text"))
	if msg := publicCommentText(name, text); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})

		return
	}

	if !publicCommentLimit.allow(c.ClientIP(), time.Now()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": t("Too many comments; try again later.")})

		return
	}

	cm := database.PictureComment{PictureID: p.ID, Name: name, Text: text, Visitor: voter}
	if err := database.AddPictureComment(&cm); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleGalleryGrid is a further page of a gallery's grid.
func HandleGalleryGrid(c *gin.Context) {
	g, _, ok := galleryVisitorOf(c)
	if !ok {
		return
	}

	q := galleryQuery(g)

	q.Page, _ = strconv.Atoi(c.Query("page"))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoGrid(
		q,
		logger.JoinStrings(galleryPrefix, g.Token),
		c.Query("prev"),
	).Render(c.Writer)
}

// HandleGalleryThumb, HandleGalleryView and HandleGalleryOriginal send a
// picture of the gallery.
func HandleGalleryThumb(c *gin.Context) {
	if p, _, ok := galleryPhotoOf(c); ok {
		servePhotoSize(c, p, "t")
	}
}

func HandleGalleryView(c *gin.Context) {
	if p, _, ok := galleryPhotoOf(c); ok {
		servePhotoMade(c, p)
	}
}

// HandleGalleryLive sends the clip of a live photo of the gallery.
func HandleGalleryLive(c *gin.Context) {
	if p, _, ok := galleryPhotoOf(c); ok {
		servePhotoLive(c, p)
	}
}

func HandleGalleryOriginal(c *gin.Context) {
	p, g, ok := galleryPhotoOf(c)
	if !ok {
		return
	}

	play := c.Query("play") == "1" && photos.IsVideo(p.Location)
	if !g.AllowDownload && !play || !photoFileExists(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	// Who may download gets the file anyway: no copy.
	if !g.AllowDownload {
		servePhotoVideo(c, p)

		return
	}

	if !play {
		c.Header("Content-Disposition", attachment(filepath.Base(p.Location)))
	}

	c.File(p.Location)
}

// HandleGalleryZip sends the gallery's pictures as one ZIP.
func HandleGalleryZip(c *gin.Context) {
	g, _, ok := galleryVisitorOf(c)
	if !ok {
		return
	}

	if !g.AllowDownload {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	writePhotoZip(c, galleryQuery(g), g.Name)
}

// HandleGalleryUpload stores the files of a POST (multipart "file" parts)
// in the visitor's folder of the gallery: {"saved","skipped","failed"}.
func HandleGalleryUpload(c *gin.Context) {
	g, name, ok := galleryVisitorOf(c)
	if !ok {
		return
	}

	if !g.AllowUpload {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Uploads are switched off for this gallery.")},
		)

		return
	}

	root := galleryDir(g)
	dir := logger.JoinStrings(root, "/", safeAlbumName(name))

	mr, err := c.Request.MultipartReader()
	if err != nil {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": "send the files as multipart parts named file"},
		)

		return
	}

	saved, skipped, failed := 0, 0, 0

	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}

		if part.FormName() == "file" && part.FileName() != "" {
			if !galleryUploadLimit.allow(c.ClientIP(), time.Now()) {
				part.Close()

				if saved > 0 {
					queueUploadScan()
				}

				c.JSON(http.StatusTooManyRequests, gin.H{
					"error": t(
						"Too many requests from here. Try again later.",
					),
					"saved":   saved,
					"skipped": skipped,
					"failed":  failed + 1,
				})

				return
			}

			target := galleryFileTarget(dir, part.FileName())

			switch ok, err := gallerySave(root, target, part, time.Time{}); {
			case target == "":
				failed++
			case err != nil:
				logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Gallery: upload failed")

				failed++

			case ok:
				saved++
			default:
				skipped++
			}
		}

		part.Close()
	}

	if saved > 0 {
		queueUploadScan()
	}

	status := http.StatusOK
	if saved+skipped == 0 {
		status = http.StatusBadRequest
	}

	c.JSON(status, gin.H{"saved": saved, "skipped": skipped, "failed": failed})
}

// galleryFileTarget is where an uploaded file named name goes in dir: ""
// for anything but a picture or video.
func galleryFileTarget(dir, name string) string {
	base := path.Base(logger.JoinStrings("/", strings.ReplaceAll(name, "\\", "/")))
	if base == "/" || strings.HasPrefix(base, ".") {
		return ""
	}

	if _, ok := photos.Extensions[strings.ToLower(path.Ext(base))]; !ok && !photos.IsVideo(base) {
		return ""
	}

	return filepath.Join(dir, base)
}

// gallerySaveMu makes the duplicate check and its outcome one step: of two
// equal files uploaded at once, one stays.
var gallerySaveMu sync.Mutex

// gallerySave stores a file at target without overwriting (a free name
// when taken) and removes it again when the gallery below root has the
// same file already, under any name and folder (false: skipped).
func gallerySave(root, target string, r io.Reader, mtime time.Time) (bool, error) {
	if target == "" {
		return false, nil
	}

	free := freeName(target)
	if free == "" {
		return false, os.ErrExist
	}

	if err := saveUpload(free, r); err != nil {
		return false, err
	}

	gallerySaveMu.Lock()
	defer gallerySaveMu.Unlock()

	davSetMtime(free, mtime)

	if dup := galleryDuplicate(root, free); dup != "" {
		davDateDuplicate(target, dup, mtime)

		return false, os.Remove(free)
	}

	if free != target {
		davRememberSavedAs(target, free)
	}

	return true, nil
}

// galleryDuplicate is another file below root with the bytes of file ("":
// none).
func galleryDuplicate(root, file string) string {
	st, err := os.Stat(file)
	if err != nil {
		return ""
	}

	found := ""

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil //nolint:nilerr // unreadable entries are skipped; found ends the walk
		}

		if d.IsDir() || p == file || strings.HasSuffix(p, ".part") {
			return nil
		}

		if info, err := d.Info(); err == nil && info.Size() == st.Size() &&
			sameFileContent(p, file) {
			found = p

			return filepath.SkipAll
		}

		return nil
	})

	return found
}

// galleryDavUser checks a WebDAV login: an account (a member, an admin)
// with its password, else a guest by name with the gallery's password. The
// name, or "". A login that was right is remembered for some minutes, as
// clients send it with every request and the check is slow on purpose.
func galleryDavUser(g *database.PictureGallery, user, pass string) string {
	user = strings.TrimSpace(user)

	key := hex.EncodeToString(
		rememberMAC(rememberServerSecret(), "gallerydav", g.Token, g.PasswordHash, user, pass),
	)

	if v, ok := galleryDavLogins.Load(key); ok {
		if l, ok := v.(galleryDavLogin); ok && time.Now().Before(l.until) {
			return l.name
		}

		galleryDavLogins.Delete(key)
	}

	name := galleryDavCheck(g, user, pass)
	if name != "" {
		galleryDavLogins.Store(
			key,
			galleryDavLogin{name: name, until: time.Now().Add(galleryDavLoginTTL)},
		)
	}

	return name
}

type galleryDavLogin struct {
	name  string
	until time.Time
}

const galleryDavLoginTTL = 10 * time.Minute

var galleryDavLogins sync.Map

func galleryDavCheck(g *database.PictureGallery, user, pass string) string {
	account := g.IsMember(user) || strings.EqualFold(user, DefaultUsername)
	if !account {
		u, err := database.GetUserByName(&user)

		account = err == nil && u.ID > 0 && u.Role == database.RoleAdmin
	}

	if account {
		if acc, ok := authenticateUser(user, pass); ok && galleryMember(g, acc) {
			return acc.Name
		}

		return ""
	}

	if g.PasswordHash != "" &&
		!checkSharedPassword(logger.JoinStrings("gallery:", g.Token), g.PasswordHash, pass) {
		return ""
	}

	return galleryGuestName(user)
}

// galleryFS is the gallery over WebDAV: the visitor's folder to write to,
// the others' folders to read when the gallery allows downloads.
func galleryFS(g *database.PictureGallery, name string) *davFS {
	root, own := galleryDir(g), safeAlbumName(name)
	fsys := &davFS{
		dirs:     map[string][]string{"/": nil},
		roots:    make(map[string]string),
		writable: make(map[string]bool),
	}

	add := func(folder string, writable bool) {
		fsys.dirs["/"] = append(fsys.dirs["/"], folder)
		fsys.roots[logger.JoinStrings("/", folder)] = logger.JoinStrings(root, "/", folder)

		if writable { // writableTarget goes by the keys
			fsys.writable[logger.JoinStrings("/", folder)] = true
		}
	}

	if st, err := os.Stat(
		logger.JoinStrings(root, "/", own),
	); g.AllowUpload ||
		(err == nil && st.IsDir()) {
		add(own, g.AllowUpload)
	}

	if g.AllowDownload {
		entries, _ := os.ReadDir(root)
		for entryIndex := range entries {
			e := entries[entryIndex]
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.EqualFold(e.Name(), own) {
				add(e.Name(), false)
			}
		}
	}

	slices.Sort(fsys.dirs["/"])

	return fsys
}

// HandleGalleryDav answers WebDAV clients (/gallerydav/:token/*path).
func HandleGalleryDav(c *gin.Context) {
	ip, now := c.ClientIP(), time.Now()
	if loginLimiter.blockedFor(ip, now) > 0 {
		c.AbortWithStatus(http.StatusTooManyRequests)

		return
	}

	token := c.Param("token")

	g, err := galleryByToken(&token)
	if err != nil || g == nil || g.ID == 0 || g.Expired(now) || galleryDir(g) == "" {
		loginLimiter.fail(ip, now)
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !slices.Contains(galleryDavMethods, c.Request.Method) ||
		(c.Request.Method == "PROPFIND" && strings.EqualFold(c.GetHeader("Depth"), "infinity")) {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	if c.Request.Method == http.MethodOptions {
		c.Header("DAV", "1, 2")
		c.Header("Allow", logger.JoinStringsSep(galleryDavMethods, ", "))
		c.Status(http.StatusOK)

		return
	}

	user, pass, ok := c.Request.BasicAuth()

	name := ""
	if ok {
		name = galleryDavUser(g, user, pass)
	}

	if name == "" {
		if ok {
			loginLimiter.fail(ip, now)
		}

		c.Header(
			"WWW-Authenticate",
			logger.JoinStrings(
				`Basic realm="`,
				strings.ReplaceAll(g.Name, `"`, ""),
				`", charset="UTF-8"`,
			),
		)
		c.AbortWithStatus(http.StatusUnauthorized)

		return
	}

	fsys := galleryFS(g, name)

	if c.Request.Method == "PROPPATCH" && davProppatchDate(c, fsys, c.Param("path")) {
		return
	}

	switch c.Request.Method {
	case http.MethodPut:
		target := photoSyncTarget(fsys, c.Param("path"))
		if target == "" {
			c.AbortWithStatus(http.StatusForbidden)

			return
		}

		if !galleryUploadLimit.allow(ip, now) {
			c.AbortWithStatus(http.StatusTooManyRequests)

			return
		}

		saved, err := gallerySave(galleryDir(g), target, c.Request.Body, davRequestMtime(c))
		if err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Gallery: upload failed")
			c.AbortWithStatus(http.StatusInsufficientStorage)

			return
		}

		if !saved {
			c.Status(http.StatusNoContent)

			return
		}

		queueUploadScan()
		c.Status(http.StatusCreated)

	case http.MethodPost:
		c.AbortWithStatus(http.StatusMethodNotAllowed)
	default:
		h := &webdav.Handler{
			Prefix:     logger.JoinStrings(galleryDavPrefix, token),
			FileSystem: fsys,
			LockSystem: davLocks,
		}
		h.ServeHTTP(c.Writer, c.Request)
	}
}
