package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Accounts with the upload feature put pictures into their own album of a
// picture group: <the group's upload folder (data_import)>/<account>/,
// keeping the subfolders of an uploaded folder. The group is scanned after
// an upload, so the pictures show up.

// maxUploadFile caps one uploaded picture.
const maxUploadFile = 512 << 20

// A scan after uploads: pending is set by each upload, running while the
// scans run; uploads during a scan get one more.
var photoUploadPending, photoUploadRunning atomic.Bool

func queueUploadScan() {
	photoUploadPending.Store(true)

	if !photoUploadRunning.CompareAndSwap(false, true) {
		return // the running scans see pending
	}

	go func() {
		defer logger.HandlePanic()

		for photoUploadPending.Swap(false) {
			photos.ScanAll(context.Background())
		}

		photoUploadRunning.Store(false)

		// An upload between the last check and here found it running.
		if photoUploadPending.Load() {
			queueUploadScan()
		}
	}()
}

// uploadTarget is where a part's file goes in the album: its relative
// path cleaned, below dir; "" for paths that leave the album or aren't
// pictures.
func uploadTarget(dir, sub, name string) string {
	rel := path.Clean(logger.JoinStrings("/", strings.ReplaceAll(name, "\\", "/")))
	if sub != "" {
		rel = path.Clean(logger.JoinStrings("/", safeAlbumName(sub), rel))
	}

	if rel == "/" || strings.Contains(rel, "/.") {
		return "" // no hidden files or folders (also no "..")
	}

	if _, ok := photos.Extensions[strings.ToLower(path.Ext(rel))]; !ok && !photos.IsVideo(rel) {
		return ""
	}

	return filepath.Join(dir, filepath.FromSlash(rel))
}

// freeName is the path itself or, when taken, "name (2).ext", ...
func freeName(p string) string {
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}

	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)

	for iteration := 2; iteration < 1000; iteration++ {
		q := fmt.Sprintf("%s (%d)%s", base, iteration, ext)
		if _, err := os.Stat(q); errors.Is(err, os.ErrNotExist) {
			return q
		}
	}

	return ""
}

// pictureModes are set_chmod and set_chmod_folder of the picture group's
// folder (library or upload) that holds file (0: not set).
func pictureModes(file string) (fileMode, dirMode fs.FileMode) {
	var (
		best *config.PathsConfig
		n    int
	)

	groups := config.GetSettingsPictureAll()
	for groupIndex := range groups {
		if p := groups[groupIndex].PathOf(file); p != nil && len(p.Path) > n {
			best, n = p, len(p.Path)
		}
	}

	return best.Modes()
}

// saveUpload writes one uploaded file (at most maxUploadFile), with the
// permissions of its folder when set.
func saveUpload(target string, r io.Reader) error {
	fileMode, dirMode := pictureModes(target)
	if err := os.MkdirAll(filepath.Dir(target), cmp.Or(dirMode, 0o755)); err != nil {
		return err
	}

	if dirMode != 0 {
		_ = os.Chmod(filepath.Dir(target), dirMode)
	}

	tmp := logger.JoinStrings(target, ".part")

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	n, err := io.Copy(f, io.LimitReader(r, maxUploadFile+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err == nil && n > maxUploadFile {
		err = errors.New("larger than 512 MB")
	}

	if err != nil {
		os.Remove(tmp)

		return err
	}

	if err := os.Rename(tmp, target); err != nil {
		return err
	}

	if fileMode != 0 {
		_ = os.Chmod(target, fileMode)
	}

	return nil
}

// HandlePhotoUpload stores uploaded pictures in the account's album
// (POST /photos/upload?group=&album=, multipart: one "file" part per
// picture, its file name the path relative to the chosen folder).
func HandlePhotoUpload(c *gin.Context) {
	acc := accessOf(c)
	group := c.Query("group")
	g := config.GetSettingsPicture(group)

	dir := acc.uploadDir(logger.JoinStrings(config.PicturePrefix, group))
	if acc.Admin() && g != nil && photos.UploadRoot(g) != "" {
		dir = logger.JoinStrings(photos.UploadRoot(g), "/", safeAlbumName(accName(acc)))
	}

	if g == nil || dir == "" || !acc.CanUpload() {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Uploading isn’t possible in this picture group.")},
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

		// The raw file name: Part.FileName drops the folders.
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]

		if part.FormName() != "file" || name == "" {
			part.Close()

			continue
		}

		target := uploadTarget(dir, c.Query("album"), name)
		if target != "" {
			target = freeName(target)
		}

		if target == "" {
			skipped = append(skipped, name)

			part.Close()

			continue
		}

		if err := saveUpload(target, part); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", target).Msg("Photos: upload not saved")

			skipped = append(skipped, name)
		} else {
			saved++
		}

		part.Close()
	}

	if saved > 0 {
		queueUploadScan()
	}

	logger.Logtype("info", 0).
		Str("user", accName(acc)).
		Str("group", group).
		Int("saved", saved).
		Int("skipped", len(skipped)).
		Msg("Photos: upload")
	c.JSON(http.StatusOK, gin.H{"saved": saved, "skipped": skipped})
}

// photoCanUpload reports whether the account may upload into the group.
func photoCanUpload(acc *userAccess, group string) bool {
	g := config.GetSettingsPicture(group)
	return acc.CanUpload() && g != nil && photos.UploadRoot(g) != ""
}

// renderPhotoUploadButton opens the upload dialog.
func renderPhotoUploadButton() gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-success"),
		html.Data("bs-toggle", "modal"),
		html.Data("bs-target", "#phUploadModal"),
		html.Title(t("Upload pictures into your folder")),
		html.I(html.Class("fa-solid fa-upload me-1")),
		gomponents.Text(t("Upload")),
	)
}

// renderPhotoUploadDialog chooses pictures or a folder and uploads them in
// batches into the account's album.
func renderPhotoUploadDialog(group string) gomponents.Node {
	return html.Div(
		html.ID("phUploadModal"),
		html.Class("modal fade"),
		html.TabIndex("-1"),
		gomponents.Attr("aria-hidden", "true"),
		html.Div(html.Class("modal-dialog"), html.Div(
			html.Class("modal-content"),
			html.Div(
				html.Class("modal-header"),
				html.H5(html.Class("modal-title"), gomponents.Text(t("Upload pictures"))),
				html.Button(
					html.Type("button"),
					html.Class("btn-close"),
					html.Data("bs-dismiss", "modal"),
					gomponents.Attr("aria-label", t("Close")),
				),
			),
			html.Div(
				html.Class("modal-body"),
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(
						t(
							"The pictures go into your own album of this picture group; a folder keeps its subfolders.",
						),
					),
				),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("phUpAlbum"),
						gomponents.Text(t("Subfolder in your folder (optional)")),
					),
					html.Input(
						html.Type("text"),
						html.Class("form-control"),
						html.ID("phUpAlbum"),
						html.Placeholder(t("e.g. Holidays 2026")),
					),
				),
				html.Div(
					html.Class("d-flex flex-wrap gap-2 mb-3"),
					html.Label(
						html.Class("btn btn-outline-primary mb-0"),
						html.I(html.Class("fa-solid fa-images me-1")),
						gomponents.Text(t("Choose pictures")),
						html.Input(
							html.Type("file"),
							html.Class("d-none"),
							html.ID("phUpFiles"),
							html.Multiple(),
							html.Accept(
								logger.JoinStrings(
									logger.JoinStringsSep(
										slices.Sorted(maps.Keys(photos.Extensions)),
										",",
									),
									",",
									logger.JoinStringsSep(
										slices.Sorted(maps.Keys(photos.VideoExtensions)),
										",",
									),
								),
							),
							gomponents.Attr("onchange", "phUpload(this.files)"),
						),
					),
					html.Label(
						html.Class("btn btn-outline-primary mb-0"),
						html.I(html.Class("fa-solid fa-folder-open me-1")),
						gomponents.Text(t("Choose a folder")),
						html.Input(
							html.Type("file"),
							html.Class("d-none"),
							html.ID("phUpDir"),
							gomponents.Attr("webkitdirectory"),
							gomponents.Attr("directory"),
							gomponents.Attr("onchange", "phUpload(this.files)"),
						),
					),
				),
				html.Div(
					html.Class("progress d-none mb-2"),
					html.ID("phUpProgress"),
					html.Div(html.Class("progress-bar"), html.Style("width:0%")),
				),
				html.Div(html.ID("phUpStatus"), html.Class("small")),
			),
		)),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings("var phUpGroup = ", jsString(group), ";\n"+photoUploadJS),
			),
		),
	)
}

const photoUploadJS = `function phUpload(list) {
	var files = Array.prototype.filter.call(list, function (f) { return /\.(jpe?g|jfif|png|gif|webp|avif|hei[cf]|tiff?|bmp)$/i.test(f.name); });
	var status = document.getElementById('phUpStatus'), bar = document.querySelector('#phUpProgress .progress-bar');
	if (!files.length) { status.textContent = _t('No pictures among the chosen files.'); return; }
	document.getElementById('phUpProgress').classList.remove('d-none');
	var total = files.reduce(function (s, f) { return s + f.size; }, 0), done = 0, saved = 0, skipped = 0, batch = 20, i = 0;
	var url = '/photos/upload?group=' + encodeURIComponent(phUpGroup) + '&album=' + encodeURIComponent(document.getElementById('phUpAlbum').value);
	function next() {
		if (i >= files.length) {
			bar.style.width = '100%';
			status.textContent = _tf('%d pictures uploaded', saved) + (skipped ? ' · ' + _tf('%d skipped', skipped) : '') + ' · ' + _t('They appear after the scan, in a moment.');
			return;
		}
		var part = files.slice(i, i + batch), fd = new FormData();
		part.forEach(function (f) { fd.append('file', f, f.webkitRelativePath || f.name); });
		var size = part.reduce(function (s, f) { return s + f.size; }, 0);
		var x = new XMLHttpRequest();
		x.open('POST', url);
		x.setRequestHeader('X-CSRF-Token', window.phCsrf || '');
		x.upload.onprogress = function (e) { if (e.lengthComputable) { bar.style.width = Math.round((done + e.loaded / e.total * size) / total * 100) + '%'; } };
		x.onload = function () {
			var d = {};
			try { d = JSON.parse(x.responseText); } catch (e) {}
			if (x.status !== 200) { status.textContent = d.error || ('HTTP ' + x.status); return; }
			saved += d.saved || 0; skipped += (d.skipped || []).length; done += size; i += batch;
			status.textContent = _tf('%d of %d pictures uploaded', Math.min(i, files.length), files.length);
			next();
		};
		x.onerror = function () { status.textContent = _t('The upload failed.'); };
		x.send(fd);
	}
	next();
}`
