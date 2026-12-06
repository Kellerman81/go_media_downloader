package api

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Uploads: accounts with the upload feature put files of any kind into
// <upload_dir>/<account>/ (My Account, tab Upload). Nothing goes into the
// library by itself: the admin screens them in the Inbox (tab Uploads),
// where each file still there counts as open, and is told by the
// admin_upload_notifications.

// maxAnyUpload caps one uploaded file.
const maxAnyUpload = 64 << 30

// uploadNoticeDelay: the admin is told once an account stopped uploading
// for this long (an upload of many files comes in batches).
const uploadNoticeDelay = 2 * time.Minute

// uploadRoot is the upload folder ("" none).
func uploadRoot() string {
	g := config.GetSettingsGeneral()
	if g == nil || strings.TrimSpace(g.UploadDir) == "" {
		return ""
	}

	return filepath.Clean(g.UploadDir)
}

// accountUploadDir is the account's folder in it ("" none or not allowed).
func accountUploadDir(acc *userAccess) string {
	root := uploadRoot()
	if root == "" || acc.Name == "" || !acc.CanUpload() {
		return ""
	}

	return filepath.Join(root, safeAlbumName(acc.Name))
}

// anyUploadTarget is where an uploaded file goes below dir, keeping its
// relative path; "" for hidden files or paths that leave dir.
func anyUploadTarget(dir, sub, name string) string {
	rel := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	if sub != "" {
		rel = path.Clean("/" + safeAlbumName(sub) + rel)
	}

	if rel == "/" || strings.Contains(rel, "/.") {
		return ""
	}

	return filepath.Join(dir, filepath.FromSlash(rel))
}

// uploadedFile is a file in the upload folder.
type uploadedFile struct {
	Account string // its folder
	Rel     string // path below the account's folder, with /
	Size    int64
	Mod     time.Time
}

// listUploads are the files below dir (the root: of every account), the
// newest first; unfinished uploads (.part) left out.
func listUploads(dir string, perAccount bool) []uploadedFile {
	var out []uploadedFile

	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(d.Name(), ".part") {
			return nil //nolint:nilerr // an unreadable entry is left out
		}

		info, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // as above
		}

		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil //nolint:nilerr // as above
		}

		f := uploadedFile{Rel: filepath.ToSlash(rel), Size: info.Size(), Mod: info.ModTime()}

		if perAccount {
			acc, rest, ok := strings.Cut(f.Rel, "/")
			if !ok {
				return nil // a file directly in the root belongs to nobody
			}

			f.Account, f.Rel = acc, rest
		}

		out = append(out, f)

		return nil
	})

	slices.SortFunc(out, func(a, b uploadedFile) int { return b.Mod.Compare(a.Mod) })

	return out
}

// uploadFilePath is the path of a listed upload (account folder and
// relative path), "" when it isn't one.
func uploadFilePath(root, account, rel string) string {
	if root == "" || account == "" || account != filepath.Base(account) ||
		strings.HasPrefix(account, ".") {
		return ""
	}

	base := filepath.Join(root, account)

	p := filepath.Join(base, filepath.FromSlash(path.Clean("/"+rel)))
	if p == base || !strings.HasPrefix(p, base+string(filepath.Separator)) {
		return ""
	}

	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return ""
	}

	return p
}

// uploadCount caches countUploads: the sidebar badge and the bell ask on
// every page.
var uploadCount struct {
	sync.Mutex
	root string
	n    int
	at   time.Time
}

// countUploads is the number of files waiting for the admin.
func countUploads() int {
	root := uploadRoot()
	if root == "" {
		return 0
	}

	uploadCount.Lock()
	defer uploadCount.Unlock()

	if uploadCount.root != root || time.Since(uploadCount.at) > 30*time.Second {
		uploadCount.root, uploadCount.n, uploadCount.at = root, len(
			listUploads(root, true),
		), time.Now()
	}

	return uploadCount.n
}

// forgetUploadCount has the next countUploads look again.
func forgetUploadCount() {
	uploadCount.Lock()

	uploadCount.at = time.Time{}
	uploadCount.Unlock()
}

// saveAnyUpload writes one uploaded file (at most maxAnyUpload).
func saveAnyUpload(target string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	tmp := target + ".part"

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	n, err := io.Copy(f, io.LimitReader(r, maxAnyUpload+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err == nil && n > maxAnyUpload {
		err = errors.New("larger than 64 GB")
	}

	if err != nil {
		os.Remove(tmp)

		return err
	}

	return os.Rename(tmp, target)
}

// HandleAccountUpload stores uploaded files in the account's upload folder
// (POST /admin/account/upload?sub=, multipart: one "file" part per file,
// its file name the path relative to the chosen folder).
func HandleAccountUpload(c *gin.Context) {
	acc := accessOf(c)

	dir := accountUploadDir(acc)
	if dir == "" {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Uploading isn’t possible for this account.")},
		)

		return
	}

	mr, err := c.Request.MultipartReader()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	var (
		saved   int
		skipped []string
	)

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "saved": saved})

			return
		}

		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]

		if part.FormName() != "file" || name == "" {
			part.Close()

			continue
		}

		target := anyUploadTarget(dir, c.Query("sub"), name)
		if target != "" {
			target = freeName(target)
		}

		if target == "" {
			skipped = append(skipped, name)

			part.Close()

			continue
		}

		if err := saveAnyUpload(target, part); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Uploads: file not saved")

			skipped = append(skipped, name)
		} else {
			saved++
		}

		part.Close()
	}

	if saved > 0 {
		forgetUploadCount()
		noteUpload(adminPageURL(c, "/api/admin/inbox#inbox-uploads"), acc.Name, saved)
	}

	logger.Logtype("info", 0).
		Str("user", acc.Name).
		Int("saved", saved).
		Int("skipped", len(skipped)).
		Msg("Uploads: upload")
	c.JSON(http.StatusOK, gin.H{"saved": saved, "skipped": skipped})
}

// pendingNotice counts an account's uploads until the admin is told.
type pendingNotice struct {
	files int
	timer *time.Timer
}

var (
	uploadNoticesMu sync.Mutex
	uploadNotices   = map[string]*pendingNotice{}
)

// noteUpload tells the admin about an account's uploads once it paused.
func noteUpload(link, user string, files int) {
	uploadNoticesMu.Lock()
	defer uploadNoticesMu.Unlock()

	p := uploadNotices[user]
	if p == nil {
		p = &pendingNotice{}
		uploadNotices[user] = p
	}

	p.files += files

	if p.timer != nil {
		p.timer.Stop()
	}

	p.timer = time.AfterFunc(uploadNoticeDelay, func() {
		uploadNoticesMu.Lock()

		n := p.files

		delete(uploadNotices, user)
		uploadNoticesMu.Unlock()

		sendUploadNotifications(link, user, n)
	})
}

// sendUploadNotifications passes an upload on to the notifications of
// admin_upload_notifications.
func sendUploadNotifications(link, user string, files int) {
	defer logger.HandlePanic()

	g := config.GetSettingsGeneral()
	if g == nil || len(g.AdminUploadNotifications) == 0 {
		return
	}

	lang := database.GetUserSetting(DefaultUsername, "lang")
	if languageNames[lang] == "" {
		lang = "en"
	}

	plain := func(s string) string { return string(translateOutput([]byte(s), lang)) }
	title := plain(tf("%s uploaded %d files", user, files))
	body := plain(t("They wait in the upload folder to be screened.")) + "\n\n" + link

	for _, name := range g.AdminUploadNotifications {
		cfg := config.GetSettingsNotification(name)
		if cfg == nil {
			logger.Logtype("warn", 0).
				Str("notification", name).
				Msg("upload notice: notification not configured")

			continue
		}

		if strings.EqualFold(cfg.NotificationType, "csv") {
			scanner.AppendCsv(cfg.Outputto, title+": "+strings.ReplaceAll(body, "\n", " "))

			continue
		}

		if err := providers.SendNotification(cfg, body, title); err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str("notification", name).
				Msg("upload notice not sent")
		}
	}
}

// renderAccountUpload is My Account's Upload tab: the upload and the
// account's files still waiting.
func renderAccountUpload(acc *userAccess) gomponents.Node {
	dir := accountUploadDir(acc)
	if dir == "" {
		return nil
	}

	files := listUploads(dir, false)
	rows := make([]gomponents.Node, 0, len(files))

	for _, f := range files {
		rows = append(rows, html.Tr(
			html.Td(html.Class("text-break small"), gomponents.Text(f.Rel)),
			html.Td(html.Class("text-end text-nowrap small"), gomponents.Text(cacheSize(f.Size))),
			html.Td(
				html.Class("text-nowrap small text-muted"),
				gomponents.Text(f.Mod.Format("2006-01-02 15:04")),
			),
		))
	}

	return html.Div(
		html.P(html.Class("text-muted small"), gomponents.Text(t(
			"Files you upload go to a folder of your own; the admin looks at them and adds what fits to the library. A folder keeps its subfolders.",
		))),
		html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For("upSub"),
				gomponents.Text(t("Subfolder (optional)")),
			),
			html.Input(
				html.Type("text"),
				html.Class("form-control"),
				html.ID("upSub"),
				html.Style("max-width:24rem"),
			),
		),
		html.Div(html.Class("d-flex flex-wrap gap-2 mb-3"),
			html.Label(
				html.Class("btn btn-outline-primary mb-0"),
				html.I(
					html.Class("fa-solid fa-file-arrow-up me-1"),
				),
				gomponents.Text(t("Choose files")),
				html.Input(
					html.Type("file"),
					html.Class("d-none"),
					html.Multiple(),
					gomponents.Attr("onchange", "gmdUpload(this.files)"),
				),
			),
			html.Label(
				html.Class("btn btn-outline-primary mb-0"),
				html.I(
					html.Class("fa-solid fa-folder-open me-1"),
				),
				gomponents.Text(t("Choose a folder")),
				html.Input(
					html.Type("file"),
					html.Class("d-none"),
					gomponents.Attr("webkitdirectory"),
					gomponents.Attr("directory"),
					gomponents.Attr("onchange", "gmdUpload(this.files)"),
				),
			),
		),
		html.Div(
			html.Class("progress d-none mb-2"),
			html.ID("upProgress"),
			html.Div(html.Class("progress-bar"), html.Style("width:0%")),
		),
		html.Div(html.ID("upStatus"), html.Class("small mb-3")),
		html.H6(gomponents.Text(t("Waiting to be screened"))),
		gomponents.If(
			len(rows) == 0,
			html.P(html.Class("text-muted small"), gomponents.Text(t("Nothing."))),
		),
		gomponents.If(len(rows) > 0, html.Div(html.Class("table-responsive"),
			html.Table(html.Class("table table-sm align-middle"), html.TBody(rows...)))),
		html.Script(gomponents.Raw(accountUploadJS)),
	)
}

const accountUploadJS = `function gmdUpload(list) {
	var files = Array.prototype.slice.call(list);
	var status = document.getElementById('upStatus'), bar = document.querySelector('#upProgress .progress-bar');
	if (!files.length) { return; }
	document.getElementById('upProgress').classList.remove('d-none');
	var total = files.reduce(function (s, f) { return s + f.size; }, 0) || 1, done = 0, saved = 0, skipped = 0, batch = 10, i = 0;
	var csrf = (document.cookie.match(/(?:^|; )csrf_token=([^;]*)/) || [])[1] || '';
	var url = '/api/admin/account/upload?sub=' + encodeURIComponent(document.getElementById('upSub').value);
	function next() {
		if (i >= files.length) {
			bar.style.width = '100%';
			status.textContent = _tf('%d files uploaded', saved) + (skipped ? ' · ' + _tf('%d skipped', skipped) : '');
			setTimeout(function () { location.hash = 'acc-upload'; location.reload(); }, 1500);
			return;
		}
		var part = files.slice(i, i + batch), fd = new FormData();
		part.forEach(function (f) { fd.append('file', f, f.webkitRelativePath || f.name); });
		var size = part.reduce(function (s, f) { return s + f.size; }, 0);
		var x = new XMLHttpRequest();
		x.open('POST', url);
		x.setRequestHeader('X-CSRF-Token', decodeURIComponent(csrf));
		x.upload.onprogress = function (e) { if (e.lengthComputable) { bar.style.width = Math.round((done + e.loaded / e.total * size) / total * 100) + '%'; } };
		x.onload = function () {
			var d = {};
			try { d = JSON.parse(x.responseText); } catch (e) {}
			if (x.status !== 200) { status.textContent = d.error || ('HTTP ' + x.status); return; }
			saved += d.saved || 0; skipped += (d.skipped || []).length; done += size; i += batch;
			status.textContent = _tf('%d of %d files uploaded', Math.min(i, files.length), files.length);
			next();
		};
		x.onerror = function () { status.textContent = _t('The upload failed.'); };
		x.send(fd);
	}
	next();
}`

// renderUploadsInbox is the Inbox's Uploads tab: the files by account.
func renderUploadsInbox(csrf string) gomponents.Node {
	root := uploadRoot()
	if root == "" {
		return nil
	}

	files := listUploads(root, true)
	if len(files) == 0 {
		return html.P(html.Class("text-muted"), gomponents.Text(t("No uploads waiting.")))
	}

	rows := make([]gomponents.Node, 0, len(files))

	for _, f := range files {
		q := "account=" + url.QueryEscape(f.Account) + "&path=" + url.QueryEscape(f.Rel)

		rows = append(rows, html.Tr(
			html.Td(html.Class("text-nowrap"), gomponents.Text(f.Account)),
			html.Td(html.Class("text-break small"), gomponents.Text(f.Rel)),
			html.Td(html.Class("text-end text-nowrap small"), gomponents.Text(cacheSize(f.Size))),
			html.Td(
				html.Class("text-nowrap small text-muted d-none d-md-table-cell"),
				gomponents.Text(f.Mod.Format("2006-01-02 15:04")),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.A(
					html.Class("btn btn-sm btn-outline-primary me-1"),
					html.Href("/api/admin/inbox/upload?"+q),
					html.Title(t("Download")),
					html.I(html.Class("fa-solid fa-download")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					html.Title(t("Delete")),
					hx.Post(
						"/api/admin/inbox/upload/delete?"+q,
					),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#uploadsContent"),
					hx.Swap("innerHTML"),
					hx.Confirm(tf("Delete %s of %s?", f.Rel, f.Account)),
					html.I(html.Class("fa-solid fa-trash")),
				),
			),
		))
	}

	return html.Div(html.Class("table-responsive"),
		html.Table(html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(gomponents.Text(t("Account"))),
				html.Th(gomponents.Text(t("File"))),
				html.Th(html.Class("text-end"), gomponents.Text(t("Size"))),
				html.Th(html.Class("d-none d-md-table-cell"), gomponents.Text(t("Uploaded"))),
				html.Th(),
			)),
			html.TBody(rows...),
		),
	)
}

// HandleUploadDownload sends an uploaded file to the admin
// (/admin/inbox/upload?account=&path=).
func HandleUploadDownload(c *gin.Context) {
	p := uploadFilePath(uploadRoot(), c.Query("account"), c.Query("path"))
	if p == "" || !accessOf(c).Admin() {
		c.String(http.StatusNotFound, "no such upload")

		return
	}

	c.FileAttachment(p, filepath.Base(p))
}

// HandleUploadDelete deletes an uploaded file and answers the list
// (/admin/inbox/upload/delete?account=&path=); emptied folders go too.
func HandleUploadDelete(c *gin.Context) {
	root := uploadRoot()

	p := uploadFilePath(root, c.Query("account"), c.Query("path"))
	if p == "" || !accessOf(c).Admin() {
		c.String(http.StatusOK, renderAlert(t("No such upload."), "warning"))

		return
	}

	if err := os.Remove(p); err != nil {
		c.String(http.StatusOK, renderAlert(err.Error(), "danger"))

		return
	}

	logger.Logtype("info", 0).Str("file", p).Msg("Uploads: deleted by the admin")
	forgetUploadCount()

	// Folders left empty, up to the account's (kept).
	keep := filepath.Join(root, c.Query("account"))
	for d := filepath.Dir(p); d != keep && strings.HasPrefix(d, keep); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			break
		}
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderUploadsInbox(getCSRFToken(c)).Render(c.Writer)
}
