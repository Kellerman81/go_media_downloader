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

	return u + "." + photoSyncMAC(key, u, database.GetUserSetting(user, photoSyncGenKey))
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
	if !ok || !hmac.Equal([]byte(mac), []byte(photoSyncMAC(key, u, database.GetUserSetting(user, photoSyncGenKey)))) {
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

	for _, group := range photoGroups(acc) {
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

	for _, a := range albums {
		fsys.dirs["/"] = append(fsys.dirs["/"], a.name)
		fsys.roots["/"+a.name] = a.dir
		fsys.writable["/"+a.name] = true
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

	switch c.Request.Method {
	case http.MethodPut:
		photoSyncPut(c, fsys)
	case http.MethodPost:
		photoSyncPost(c, fsys, albums)
	default:
		h := &webdav.Handler{Prefix: photoSyncPrefix + token, FileSystem: fsys, LockSystem: davLocks}
		h.ServeHTTP(c.Writer, c.Request)
	}
}

// photoSyncTarget is the real path of a file at name in an album: "" when
// it isn't in one, or isn't a picture or video.
func photoSyncTarget(fsys *davFS, name string) string {
	clean := path.Clean("/" + name)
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
func photoSyncPut(c *gin.Context, fsys *davFS) {
	target := photoSyncTarget(fsys, c.Param("path"))
	if target == "" {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	saved, err := photoSyncSave(target, c.Request.Body)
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
func photoSyncPost(c *gin.Context, fsys *davFS, albums []davFolder) {
	dir := path.Clean("/" + c.Param("path"))
	if dir == "/" {
		dir = "/" + albums[0].name
	}

	saved, skipped, failed := 0, 0, 0

	store := func(name string, r io.Reader) {
		target := photoSyncTarget(fsys, dir+"/"+path.Base("/"+strings.ReplaceAll(name, "\\", "/")))
		if target == "" {
			failed++

			return
		}

		ok, err := photoSyncSave(target, r)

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
			c.JSON(http.StatusBadRequest, gin.H{"error": "send the files as multipart parts named file, or the body with ?name="})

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
// name when taken, removed again when it is the file already there
// (false: skipped).
func photoSyncSave(target string, r io.Reader) (bool, error) {
	free := freeName(target)
	if free == "" {
		return false, errors.New("no free name for " + filepath.Base(target))
	}

	if err := saveUpload(free, r); err != nil {
		return false, err
	}

	if free != target && sameFileContent(target, free) {
		return false, os.Remove(free)
	}

	return true, nil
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

	gen, _ := strconv.Atoi(database.GetUserSetting(acc.Name, photoSyncGenKey))
	if err := database.SetUserSetting(acc.Name, photoSyncGenKey, strconv.Itoa(gen+1)); err != nil {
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

	base := "http://" + c.Request.Host
	if requestIsHTTPS(c) {
		base = "https://" + c.Request.Host
	}

	base += photoSyncPrefix + token

	addresses := make([]gomponents.Node, 0, len(albums))
	for _, a := range albums {
		addresses = append(addresses, html.Li(
			html.Class("list-group-item"),
			gomponents.If(len(albums) > 1, html.Div(html.Class("fw-semibold small"), gomponents.Text(a.name))),
			html.Code(html.Class("user-select-all text-break"), gomponents.Text(base+"/"+url.PathEscape(a.name)+"/")),
		))
	}

	step := func(title, text string) gomponents.Node {
		return html.Li(html.Class("mb-2"), html.Strong(gomponents.Text(title+": ")), gomponents.Text(text))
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
		html.P(html.Class("small text-muted"), gomponents.Text(t(
			"Nothing is overwritten or deleted: a photo sent again is skipped, another one with the same name is kept as \"name (2)\". New photos show up after the scan that follows each upload.",
		))),
		html.Form(
			html.Method("post"),
			html.Action("/account/photosync"),
			gomponents.Attr("onsubmit", "return confirm("+jsString(t("Make a new address? The old one stops working, so change it in your apps."))+")"),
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
