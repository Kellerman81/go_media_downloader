package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/webdav"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Photo sync (/photosync/<token>/<group>/): a personal address of every
// account with the upload right, for phone apps that copy new photos to a
// server. The token in the address is the login (sync apps keep no
// session), so it works without the apps right and the password. Its
// tree is the account's albums only: WebDAV (PhotoSync and other sync
// apps) and a plain POST of files (an iOS Shortcut). Nothing is ever
// overwritten or deleted: the same file again is skipped, another one of
// the same name is kept as "name (2)".

const (
	photoSyncPrefix = "/photosync/"
	// photoSyncGenKey counts the account's new addresses: the old one
	// stops working.
	photoSyncGenKey = "photosync_gen"
	// photoSyncSkipKnownKey ("1"): a photo the account sees already in
	// another folder or album is not stored again.
	photoSyncSkipKnownKey = "photosync_skip_known"
)

// photoSyncMethods are what sync apps need: reading the tree, creating
// folders and files, renaming a file they wrote under a temporary name.
var photoSyncMethods = []string{
	http.MethodOptions, http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost,
	"PROPFIND", "PROPPATCH", "MKCOL", "MOVE", "LOCK", "UNLOCK",
}

// photoSyncToken is the account's token ("": unknown account). It is signed
// with the account's key, so a new password also makes a new address.
func photoSyncToken(user string) string {
	key, ok := rememberKeyFor(user)
	if !ok {
		return ""
	}

	u := base64.RawURLEncoding.EncodeToString([]byte(user))

	return logger.JoinStrings(
		u,
		".",
		photoSyncMAC(key, u, database.GetUserSetting(new(user), new(string(photoSyncGenKey)))),
	)
}

func photoSyncMAC(key []byte, u, gen string) string {
	return hex.EncodeToString(rememberMAC(key, "photosync", u, gen)[:16])
}

// photoSyncAccount is the account of a token, when it may upload to a
// picture group; nil otherwise.
func photoSyncAccount(token string) *userAccess {
	u, mac, ok := strings.Cut(token, ".")
	if !ok {
		return nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(u)
	if err != nil {
		return nil
	}

	user := string(raw)

	key, ok := rememberKeyFor(user)
	if !ok ||
		!hmac.Equal(
			[]byte(mac),
			[]byte(
				photoSyncMAC(key, u, database.GetUserSetting(&user, new(string(photoSyncGenKey)))),
			),
		) {
		return nil
	}

	acc := adminAccess
	if user != DefaultUsername {
		dbu, err := database.GetUserByName(&user)
		if err != nil || dbu.ID == 0 || dbu.Role == database.RolePending {
			return nil
		}

		acc = accessOfUser(dbu)
	}

	if len(photoSyncAlbums(acc)) == 0 {
		return nil
	}

	return acc
}

// photoSyncAlbums are the account's albums by picture group.
func photoSyncAlbums(acc *userAccess) []davFolder {
	var out []davFolder

	groups := photoGroups(acc)
	for groupIndex := range groups {
		group := groups[groupIndex]
		if dir := acc.uploadDir(pictureAccessName(group)); dir != "" {
			out = append(out, davFolder{davName(group), dir})
		}
	}

	return out
}

// photoSyncFS is the tree of the account's albums: a folder per group.
func photoSyncFS(albums []davFolder) *davFS {
	fsys := &davFS{
		dirs:     map[string][]string{"/": nil},
		roots:    make(map[string]string),
		writable: make(map[string]bool),
	}

	for albumIndex := range albums {
		a := albums[albumIndex]

		fsys.dirs["/"] = append(fsys.dirs["/"], a.name)
		fsys.roots[logger.JoinStrings("/", a.name)] = a.dir
		fsys.writable[logger.JoinStrings("/", a.name)] = true
	}

	return fsys
}

// HandlePhotoSync answers the sync apps (/photosync/:token/*path).
func HandlePhotoSync(c *gin.Context) {
	ip, now := c.ClientIP(), time.Now()
	if loginLimiter.blockedFor(ip, now) > 0 {
		c.AbortWithStatus(http.StatusTooManyRequests)

		return
	}

	token := c.Param("token")

	acc := photoSyncAccount(token)
	if acc == nil {
		loginLimiter.fail(ip, now)
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !slices.Contains(photoSyncMethods, c.Request.Method) ||
		(c.Request.Method == "PROPFIND" && strings.EqualFold(c.GetHeader("Depth"), "infinity")) {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	setClientSession(c, acc)

	albums := photoSyncAlbums(acc)
	fsys := photoSyncFS(albums)

	var known func(string) string

	if database.GetUserSetting(&acc.Name, new(string(photoSyncSkipKnownKey))) == "1" {
		known = func(file string) string { return photoSyncKnown(acc, new(file)) }
	}

	if c.Request.Method == "PROPPATCH" && davProppatchDate(c, fsys, c.Param("path")) {
		return
	}

	switch c.Request.Method {
	case http.MethodPut:
		photoSyncPut(c, fsys, known)
	case http.MethodPost:
		photoSyncPost(c, fsys, albums, known)
	default:
		h := &webdav.Handler{
			Prefix:     logger.JoinStrings(photoSyncPrefix, token),
			FileSystem: fsys,
			LockSystem: davLocks,
		}
		h.ServeHTTP(c.Writer, c.Request)
	}
}

// photoSyncTarget is the real path of a file at name in an album: "" when
// it isn't in one, or isn't a picture or video.
func photoSyncTarget(fsys *davFS, name string) string {
	clean := path.Clean(logger.JoinStrings("/", name))
	if strings.Contains(clean, "/.") {
		return ""
	}

	if _, ok := photos.Extensions[strings.ToLower(path.Ext(clean))]; !ok && !photos.IsVideo(clean) {
		return ""
	}

	return fsys.writableTarget(clean)
}

// photoSyncPut stores a file sent by WebDAV: 201, or 204 when the same file
// is there already.
func photoSyncPut(c *gin.Context, fsys *davFS, known func(string) string) {
	target := photoSyncTarget(fsys, c.Param("path"))
	if target == "" {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	saved, err := photoSyncSave(target, c.Request.Body, known, davRequestMtime(c))
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Photo sync: upload failed")
		c.AbortWithStatus(http.StatusInsufficientStorage)

		return
	}

	if !saved {
		c.Status(http.StatusNoContent)

		return
	}

	queueUploadScan()
	c.Status(http.StatusCreated)
}

// photoSyncPost stores the files of a POST (multipart: "file" parts, or the
// body as the file named by ?name=) in the album folder of the address;
// the address of the account itself means its first album.
func photoSyncPost(c *gin.Context, fsys *davFS, albums []davFolder, known func(string) string) {
	dir := path.Clean(logger.JoinStrings("/", c.Param("path")))
	if dir == "/" {
		dir = logger.JoinStrings("/", albums[0].name)
	}

	saved, skipped, failed := 0, 0, 0

	store := func(name string, r io.Reader) {
		target := photoSyncTarget(
			fsys,
			logger.JoinStrings(
				dir,
				"/",
				path.Base(logger.JoinStrings("/", strings.ReplaceAll(name, "\\", "/"))),
			),
		)
		if target == "" {
			failed++

			return
		}

		ok, err := photoSyncSave(target, r, known, time.Time{})

		switch {
		case err != nil:
			logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Photo sync: upload failed")

			failed++

		case ok:
			saved++
		default:
			skipped++
		}
	}

	if name := c.Query("name"); name != "" {
		store(name, c.Request.Body)
	} else {
		mr, err := c.Request.MultipartReader()
		if err != nil {
			c.JSON(
				http.StatusBadRequest,
				gin.H{
					"error": "send the files as multipart parts named file, or the body with ?name=",
				},
			)

			return
		}

		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}

			if part.FormName() == "file" && part.FileName() != "" {
				store(part.FileName(), part)
			}

			part.Close()
		}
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

// photoSyncSave stores a file at target without overwriting: under a free
// name when taken, removed again when it is the file already there or,
// with known, a copy known names (false: skipped). mtime (not zero) is the
// client's date of the file; a skipped file passes it on to the copy that
// stays (davDateDuplicate).
func photoSyncSave(
	target string,
	r io.Reader,
	known func(string) string,
	mtime time.Time,
) (bool, error) {
	free := freeName(target)
	if free == "" {
		return false, errors.New(logger.JoinStrings("no free name for ", filepath.Base(target)))
	}

	if err := saveUpload(free, r); err != nil {
		return false, err
	}

	davSetMtime(free, mtime)

	if free != target && sameFileContent(target, free) {
		davDateDuplicate(target, target, mtime)

		return false, os.Remove(free)
	}

	if dup := knownCopy(known, free); dup != "" {
		davDateDuplicate(target, dup, mtime)

		return false, os.Remove(free)
	}

	if free != target {
		davRememberSavedAs(target, free)
	}

	return true, nil
}

// knownCopy is the copy of file known names ("": none, or no known).
func knownCopy(known func(string) string, file string) string {
	if known == nil {
		return ""
	}

	return known(file)
}

// photoSyncKnown is a picture the account sees in any of its groups and
// folders with the content of file (same size, then the same bytes; "":
// none).
func photoSyncKnown(acc *userAccess, file *string) string {
	st, err := os.Stat(*file)
	if err != nil || st.Size() == 0 {
		return ""
	}

	size := st.Size()

	rows := database.StructscanT[database.Picture](false, 8, "select "+database.PictureColumns+
		" from pictures where file_size = ? and location != ?", &size, file)
	for rowIndex := range rows {
		if acc.allowsPicture(&rows[rowIndex]) && sameFileContent(rows[rowIndex].Location, *file) {
			return rows[rowIndex].Location
		}
	}

	return ""
}

// HandleAccountPhotoSyncSettings saves the account's photo sync options
// (POST /account/photosync/settings: skip_known=1).
func HandleAccountPhotoSyncSettings(c *gin.Context) {
	acc := accessOf(c)
	if acc.Name == "" || len(photoSyncAlbums(acc)) == 0 {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	v := ""
	if c.PostForm("skip_known") == "1" {
		v = "1"
	}

	if err := database.SetUserSetting(&acc.Name, new(photoSyncSkipKnownKey), &v); err != nil {
		c.String(http.StatusInternalServerError, err.Error())

		return
	}

	c.Redirect(http.StatusSeeOther, "/account#acc-photosync")
}

// sameFileContent reports whether two files have the same size and bytes.
func sameFileContent(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)

	if errA != nil || errB != nil || fa.Size() != fb.Size() {
		return false
	}

	sum := func(p string) string {
		f, err := os.Open(p)
		if err != nil {
			return ""
		}
		defer f.Close()

		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return ""
		}

		return hex.EncodeToString(h.Sum(nil))
	}

	sa := sum(a)

	return sa != "" && sa == sum(b)
}

// HandleAccountPhotoSync gives the account a new sync address; the old one
// stops working (POST /account/photosync).
func HandleAccountPhotoSync(c *gin.Context) {
	acc := accessOf(c)
	if acc.Name == "" || len(photoSyncAlbums(acc)) == 0 {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	gen, _ := strconv.Atoi(database.GetUserSetting(&acc.Name, new(string(photoSyncGenKey))))
	if err := database.SetUserSetting(
		&acc.Name,
		new(photoSyncGenKey),
		new(strconv.Itoa(gen+1)),
	); err != nil {
		c.String(http.StatusInternalServerError, err.Error())

		return
	}

	c.Redirect(http.StatusSeeOther, "/account#acc-photosync")
}

// renderAccountPhotoSync is the account page's section with the sync
// addresses (nil without an album to upload to).
func renderAccountPhotoSync(c *gin.Context, acc *userAccess, csrf string) gomponents.Node {
	albums := photoSyncAlbums(acc)
	if len(albums) == 0 {
		return nil
	}

	token := photoSyncToken(acc.Name)
	if token == "" {
		return nil
	}

	base := logger.JoinStrings("http://", c.Request.Host)
	if requestIsHTTPS(c) {
		base = logger.JoinStrings("https://", c.Request.Host)
	}

	base = logger.JoinStrings(base, photoSyncPrefix, token)

	addresses := make([]gomponents.Node, 0, len(albums))
	for albumIndex := range albums {
		a := albums[albumIndex]

		addresses = append(addresses, html.Li(
			html.Class("list-group-item"),
			gomponents.If(
				len(albums) > 1,
				html.Div(html.Class("fw-semibold small"), gomponents.Text(a.name)),
			),
			html.Code(
				html.Class("user-select-all text-break"),
				gomponents.Text(logger.JoinStrings(base, "/", url.PathEscape(a.name), "/")),
			),
		))
	}

	step := func(title, text string) gomponents.Node {
		return html.Li(
			html.Class("mb-2"),
			html.Strong(gomponents.Text(logger.JoinStrings(title, ": "))),
			gomponents.Text(text),
		)
	}

	return html.Div(
		html.P(html.Class("text-muted small"), gomponents.Text(t(
			"Copy the photos and videos of your phone into your album automatically: give a sync app this address. It is your login, so keep it to yourself.",
		))),
		html.Ul(html.Class("list-group mb-3"), gomponents.Group(addresses)),
		html.Ul(
			html.Class("small ps-3"),
			step("PhotoSync", t(
				"add a WebDAV target with this address as the server and path; leave the login empty (or enter anything). Choose it as the target of the auto transfer.",
			)),
			step(t("Other sync apps"), t(
				"any app that uploads to WebDAV: the address as the server, no login.",
			)),
			step(t("iOS Shortcuts"), t(
				"an automation with \"Get Contents of URL\": method POST, body Form, a field named file with the photo. The answer tells how many were saved and skipped.",
			)),
		),
		html.Div(html.Class("mb-3"), helpDownloads(photoSyncDownloads())),
		html.P(
			html.Class("small text-muted"),
			gomponents.Text(
				t(
					"In PhotoSync turn on Preserve File Dates (settings of the WebDAV target): pictures without a date of their own, such as those saved from a messenger, then keep the date they were taken instead of the upload time.",
				),
			),
		),
		html.P(html.Class("small text-muted"), gomponents.Text(t(
			"Nothing is overwritten or deleted: a photo sent again is skipped, another one with the same name is kept as \"name (2)\". New photos show up after the scan that follows each upload.",
		))),
		html.Form(
			html.Method("post"),
			html.Action("/account/photosync/settings"),
			html.Class("mb-3"),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Div(
				html.Class("form-check form-switch"),
				html.Input(
					html.Type("checkbox"),
					html.Class("form-check-input"),
					html.ID("psSkipKnown"),
					html.Name("skip_known"),
					html.Value("1"),
					gomponents.If(
						database.GetUserSetting(
							&acc.Name,
							new(string(photoSyncSkipKnownKey)),
						) == "1",
						html.Checked(),
					),
					gomponents.Attr("onchange", "this.form.submit()"),
				),
				html.Label(
					html.Class("form-check-label"),
					html.For("psSkipKnown"),
					gomponents.Text(
						t("Skip photos that are already in another folder or album you can see"),
					),
				),
			),
			html.Div(html.Class("form-text"), gomponents.Text(logger.JoinStrings(t(
				"The same file (same bytes) anywhere in your photos is not stored again, for example when your phone sends photos you or someone else filed elsewhere already.",
			), " ", t("This also applies to new files in the folder Upload of the WebDAV address.")))),
		),
		html.Form(
			html.Method("post"),
			html.Action("/account/photosync"),
			gomponents.Attr(
				"onsubmit",
				logger.JoinStrings("return confirm(", jsString(
					t("Make a new address? The old one stops working, so change it in your apps."),
				), ")"),
			),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-sm btn-outline-danger"),
				html.I(html.Class("fa-solid fa-rotate me-1")),
				gomponents.Text(t("New address")),
			),
		),
	)
}
