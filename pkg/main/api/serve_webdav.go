package api

import (
	"context"
	"errors"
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
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/webdav"
)

// WebDAV (/dav) shares the folders of the account's media groups read-only:
// the root has a folder per group, which shows the group's folder (or a
// folder per path when the group stores in several). Picture groups are
// there for accounts that may download: as a whole, or the shared folders.
// Accounts that upload get "Upload" with their album of each picture group
// with an upload folder: the only place they can write to.

const davPrefix = "/dav"

// davMethods are the read-only WebDAV methods.
var davMethods = []string{
	http.MethodOptions,
	http.MethodGet,
	http.MethodHead,
	"PROPFIND",
	"LOCK",
	"UNLOCK",
}

// davWriteMethods are allowed for accounts with an upload folder; the file
// system refuses them outside it.
var davWriteMethods = []string{
	http.MethodPut,
	http.MethodDelete,
	"MKCOL",
	"MOVE",
	"COPY",
	"PROPPATCH",
}

// davUploadDir is the virtual folder with the account's albums.
const davUploadDir = "Upload"

// davStarted is the time of the virtual folders.
var davStarted = time.Now()

// davLocks are shared by all requests: a lock lives longer than a request.
var davLocks = webdav.NewMemLS()

// HandleWebDAV answers the WebDAV requests of an account.
func HandleWebDAV(c *gin.Context) {
	acc := accessOf(c)
	fsys := davFSOf(acc)

	if !slices.Contains(davMethods, c.Request.Method) &&
		(len(fsys.writable) == 0 || !slices.Contains(davWriteMethods, c.Request.Method)) {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	// "Depth: infinity" would list the whole library in one answer.
	if c.Request.Method == "PROPFIND" && strings.EqualFold(c.GetHeader("Depth"), "infinity") {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	if (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) &&
		davPlaylist(c, fsys) {
		return
	}

	if c.Request.Method == "PROPPATCH" &&
		davProppatchDate(c, fsys, strings.TrimPrefix(c.Request.URL.Path, davPrefix)) {
		return
	}

	if c.Request.Method == http.MethodPut {
		fsys.mtime = davRequestMtime(c)
	}

	if c.Request.Method == http.MethodPut && acc.Name != "" &&
		database.GetUserSetting(&acc.Name, new(string(photoSyncSkipKnownKey))) == "1" {
		fsys.known = func(file string) string { return photoSyncKnown(acc, new(file)) }
	}

	h := &webdav.Handler{Prefix: davPrefix, FileSystem: fsys, LockSystem: davLocks}

	if c.Request.Method == http.MethodGet {
		done, ok := streamGuard(c, "dav", strings.TrimPrefix(c.Request.URL.Path, davPrefix))
		if !ok {
			return
		}

		defer done()
	}

	h.ServeHTTP(c.Writer, c.Request)
}

// davPlaylist answers GET on a folder with an M3U playlist of its
// sub-folders (as playlists again) and media files, and reports whether
// it was a folder. Players without WebDAV support (VLC and mpv on the
// desktop) only GET the URL; WebDAV itself has no answer for a folder.
func davPlaylist(c *gin.Context, fsys *davFS) bool {
	name := strings.TrimPrefix(c.Request.URL.Path, davPrefix)

	fi, err := fsys.Stat(c.Request.Context(), name)
	if err != nil || !fi.IsDir() {
		return false
	}

	dir, err := fsys.OpenFile(c.Request.Context(), name, os.O_RDONLY, 0)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return true
	}

	entries, err := dir.Readdir(-1)
	dir.Close()

	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)

		return true
	}

	entries = slices.DeleteFunc(entries, func(e fs.FileInfo) bool {
		if strings.HasPrefix(e.Name(), ".") {
			return true
		}

		ct := mediaContentType(e.Name())

		return !e.IsDir() && !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "audio/")
	})
	slices.SortFunc(entries, func(a, b fs.FileInfo) int {
		if a.IsDir() != b.IsDir() {
			if a.IsDir() {
				return -1
			}

			return 1
		}

		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})

	// Absolute paths: the player resolves them against the playlist's own
	// host, which is right behind a proxy too.
	base := davPrefix
	for seg := range strings.SplitSeq(strings.Trim(path.Clean(logger.JoinStrings("/", name)), "/"), "/") {
		if seg != "" {
			base = logger.JoinStrings(base, "/", url.PathEscape(seg))
		}
	}

	var b strings.Builder

	b.WriteString("#EXTM3U\n")

	for entryIndex := range entries {
		e := entries[entryIndex]
		entry := logger.JoinStrings(base, "/", url.PathEscape(e.Name()))

		if e.IsDir() {
			entry = logger.JoinStrings(entry, "/")
		}

		b.WriteString("#EXTINF:-1,")
		b.WriteString(strings.NewReplacer("\r", " ", "\n", " ").Replace(e.Name()))
		b.WriteString("\n")
		b.WriteString(entry)
		b.WriteString("\n")
	}

	c.Header("Content-Disposition", `inline; filename="playlist.m3u"`)
	c.Data(http.StatusOK, "audio/x-mpegurl; charset=utf-8", []byte(b.String()))

	return true
}

// HandleWebDAVOptions answers OPTIONS without a login: that the server
// speaks WebDAV (class 2: locks, which Windows wants) and what it allows.
func HandleWebDAVOptions(c *gin.Context) {
	c.Header(
		"Allow",
		logger.JoinStringsSep(append(slices.Clone(davMethods), davWriteMethods...), ", "),
	)
	c.Header("DAV", "1, 2")
	c.Header("MS-Author-Via", "DAV")
	c.Header("Content-Length", "0")
	c.Status(http.StatusOK)
}

// davFS is the tree of an account: virtual folders down to the group's
// folders, the real files below.
type davFS struct {
	// dirs are the virtual folders ("/", "/movie_EN" with several paths)
	// with their entries; roots the real folders by virtual path; writable
	// the roots the account may write to (its albums).
	dirs     map[string][]string
	roots    map[string]string
	writable map[string]bool
	// known names the copy of a new upload the account has already ("":
	// none; nil: keep all).
	known func(string) string
	// mtime is the date the client gave the uploaded file (zero: none).
	mtime time.Time
}

// davFSOf builds the tree of the account's media groups.
func davFSOf(acc *userAccess) *davFS {
	fsys := &davFS{
		dirs:     map[string][]string{"/": nil},
		roots:    make(map[string]string),
		writable: make(map[string]bool),
	}

	items := groupsOf(acc)
	for itemIndex := range items {
		g := items[itemIndex]
		media := config.GetSettingsMedia(g.Name)

		if media == nil || g.Shares != nil { // folders can't be filtered by a share's genre or year
			continue
		}

		var folders []struct{ name, dir string }

		for dataIndex := range media.Data {
			if p := media.Data[dataIndex].CfgPath; p != nil && p.Path != "" &&
				!slices.ContainsFunc(
					folders,
					func(f struct{ name, dir string }) bool { return f.dir == p.Path },
				) {
				folders = append(folders, struct{ name, dir string }{davName(p.Name), p.Path})
			}
		}

		if len(folders) == 0 {
			continue
		}

		name := logger.JoinStrings("/", davName(g.Name))

		fsys.dirs["/"] = append(fsys.dirs["/"], path.Base(name))

		if len(folders) == 1 {
			fsys.roots[name] = folders[0].dir
			continue
		}

		for folderIndex := range folders {
			f := folders[folderIndex]

			fsys.dirs[name] = append(fsys.dirs[name], f.name)
			fsys.roots[logger.JoinStrings(name, "/", f.name)] = f.dir
		}
	}

	davAddPictures(fsys, acc)

	return fsys
}

// davFolder is a real folder shown under a name.
type davFolder struct{ name, dir string }

// davAddPictures adds the account's picture groups (read-only, when it may
// download) and its albums to upload to.
func davAddPictures(fsys *davFS, acc *userAccess) {
	var uploads []davFolder

	groups := photoGroups(acc)
	for groupIndex := range groups {
		group := groups[groupIndex]
		name := pictureAccessName(group)

		if dir := acc.uploadDir(name); dir != "" {
			uploads = append(uploads, davFolder{davName(group), dir})
		}

		if !acc.mayDownloadGroup(name) {
			continue
		}

		var folders []davFolder

		add := func(label, dir string) {
			dir = filepath.Clean(dir)
			if slices.ContainsFunc(folders, func(f davFolder) bool { return f.dir == dir }) {
				return
			}

			label = davName(label)
			for iteration := 2; slices.ContainsFunc(folders, func(f davFolder) bool { return f.name == label }); iteration++ {
				label = logger.JoinStrings(
					davName(path.Base(filepath.ToSlash(dir))),
					" (",
					strconv.Itoa(iteration),
					")",
				)
			}

			folders = append(folders, davFolder{label, dir})
		}

		if acc.wholeGroup(name) {
			items := photoRoots(group)
			for itemIndex := range items {
				root := items[itemIndex]
				add(path.Base(root), root)
			}
		} else {
			// The shared folders; the own album is under Upload.
			own := acc.uploadDir(name)
			values := shareValues(acc.sharesOf(name), "folder")

			for valueIndex := range values {
				f := values[valueIndex]
				if f != own {
					add(path.Base(filepath.ToSlash(f)), f)
				}
			}
		}

		if len(folders) == 0 {
			continue
		}

		vname := logger.JoinStrings("/", davName(name))

		fsys.dirs["/"] = append(fsys.dirs["/"], path.Base(vname))
		fsys.dirs[vname] = nil

		entries := folders
		for entryIndex := range entries {
			f := entries[entryIndex]

			fsys.dirs[vname] = append(fsys.dirs[vname], f.name)
			fsys.roots[logger.JoinStrings(vname, "/", f.name)] = f.dir
		}
	}

	if len(uploads) == 0 {
		return
	}

	up := "/" + davUploadDir

	fsys.dirs["/"] = append(fsys.dirs["/"], davUploadDir)
	fsys.dirs[up] = nil

	for uploadIndex := range uploads {
		u := uploads[uploadIndex]

		fsys.dirs[up] = append(fsys.dirs[up], u.name)
		fsys.roots[logger.JoinStrings(up, "/", u.name)] = u.dir
		fsys.writable[logger.JoinStrings(up, "/", u.name)] = true
	}
}

// davName makes a config name usable as a folder name.
func davName(s string) string {
	return strings.NewReplacer("/", "_", "\\", "_").Replace(s)
}

// resolve returns the real file of a path ("" for a virtual folder) and
// whether the path exists.
func (d *davFS) resolve(name string) (string, bool) {
	name = path.Clean(logger.JoinStrings("/", name))
	if _, ok := d.dirs[name]; ok {
		return "", true
	}

	for root, dir := range d.roots {
		if name == root {
			d.ensureAlbum(root, dir)

			return dir, true
		}

		if rest, ok := strings.CutPrefix(name, logger.JoinStrings(root, "/")); ok {
			d.ensureAlbum(root, dir)

			return filepath.Join(dir, filepath.FromSlash(rest)), true
		}
	}

	return "", false
}

// ensureAlbum creates an album nobody uploaded to yet.
func (d *davFS) ensureAlbum(root, dir string) {
	if d.writable[root] {
		_ = os.MkdirAll(dir, 0o755)
	}
}

// writableTarget is the real path of a file or folder inside one of the
// account's albums (not an album itself): "" elsewhere.
func (d *davFS) writableTarget(name string) string {
	name = path.Clean(logger.JoinStrings("/", name))

	for root := range d.writable {
		if rest, ok := strings.CutPrefix(name, logger.JoinStrings(root, "/")); ok && rest != "" {
			d.ensureAlbum(root, d.roots[root])

			return filepath.Join(d.roots[root], filepath.FromSlash(rest))
		}
	}

	return ""
}

func (d *davFS) Mkdir(_ context.Context, name string, _ os.FileMode) error {
	target := d.writableTarget(name)
	if target == "" {
		return os.ErrPermission
	}

	return os.Mkdir(target, 0o755)
}

func (d *davFS) RemoveAll(_ context.Context, name string) error {
	target := d.writableTarget(name)
	if target == "" {
		return os.ErrPermission
	}

	if err := os.RemoveAll(target); err != nil {
		return err
	}

	queueUploadScan() // the pictures of it leave the group

	return nil
}

func (d *davFS) Rename(_ context.Context, oldName, newName string) error {
	from, to := d.writableTarget(oldName), d.writableTarget(newName)
	if from == "" || to == "" {
		return os.ErrPermission
	}

	if err := os.Rename(from, to); err != nil {
		return err
	}

	queueUploadScan()

	return nil
}

func (d *davFS) OpenFile(
	_ context.Context,
	name string,
	flag int,
	_ os.FileMode,
) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		target := d.writableTarget(name)
		if target == "" {
			return nil, os.ErrPermission
		}

		// Only a new file is dropped as a duplicate: an overwritten one is
		// gone already.
		var known func(string) string

		if _, err := os.Lstat(target); d.known != nil && errors.Is(err, os.ErrNotExist) {
			known = d.known
		}

		f, err := os.OpenFile(target, flag, 0o644)
		if err != nil {
			return nil, err
		}

		return &davUpload{File: f, known: known, target: target, mtime: d.mtime}, nil
	}

	target, ok := d.resolve(name)
	if !ok {
		return nil, os.ErrNotExist
	}

	if target == "" {
		clean := path.Clean(logger.JoinStrings("/", name))
		return &davDir{name: path.Base(clean), entries: d.dirs[clean]}, nil
	}

	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}

	if clean := path.Clean(logger.JoinStrings("/", name)); d.roots[clean] != "" {
		return davNamedFile{File: f, name: path.Base(clean)}, nil
	}

	return f, nil
}

// davUpload is a file written into an album: at most maxUploadFile, and a
// written picture or video gets the group scanned; with known, one the
// account has already is removed again.
type davUpload struct {
	*os.File
	known   func(string) string
	target  string
	mtime   time.Time
	written int64
}

func (f *davUpload) Write(p []byte) (int, error) {
	if f.written+int64(len(p)) > maxUploadFile {
		return 0, errors.New("larger than 512 MB")
	}

	n, err := f.File.Write(p)

	f.written += int64(n)

	return n, err
}

// ReadFrom goes through Write: *os.File's own would skip the size limit.
func (f *davUpload) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{f}, r)
}

// WriteString goes through Write too (io.Copy from a strings.Reader uses it).
func (f *davUpload) WriteString(s string) (int, error) {
	return f.Write([]byte(s))
}

func (f *davUpload) Close() error {
	err := f.File.Close()
	if err == nil && f.written > 0 {
		if dup := knownCopy(f.known, f.Name()); dup != "" {
			davDateDuplicate(f.target, dup, f.mtime)

			return os.Remove(f.Name())
		}
	}

	if err == nil && f.written > 0 {
		davSetMtime(f.Name(), f.mtime)
	}

	if err == nil && f.written > 0 {
		if _, ok := photos.Extensions[strings.ToLower(filepath.Ext(f.Name()))]; ok ||
			photos.IsVideo(f.Name()) {
			queueUploadScan()
		}
	}

	return err
}

// davNamedFile is a group's folder, opened under the group's name.
type davNamedFile struct {
	*os.File
	name string
}

func (f davNamedFile) Stat() (os.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}

	return davNamed{FileInfo: fi, name: f.name}, nil
}

func (d *davFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	target, ok := d.resolve(name)
	if !ok {
		return nil, os.ErrNotExist
	}

	clean := path.Clean(logger.JoinStrings("/", name))
	if target == "" {
		return davDirInfo(path.Base(clean)), nil
	}

	fi, err := os.Stat(target)
	if err != nil {
		return nil, err
	}

	// A group's folder is shown under the group's name, not its own.
	if _, ok := d.roots[clean]; ok {
		return davNamed{FileInfo: fi, name: path.Base(clean)}, nil
	}

	return fi, nil
}

// davNamed is a real folder under another name.
type davNamed struct {
	os.FileInfo
	name string
}

func (n davNamed) Name() string { return n.name }

// davDir is a virtual folder.
type davDir struct {
	name    string
	entries []string
	read    bool
}

func (f *davDir) Close() error                   { return nil }
func (f *davDir) Read([]byte) (int, error)       { return 0, os.ErrInvalid }
func (f *davDir) Seek(int64, int) (int64, error) { return 0, os.ErrInvalid }
func (f *davDir) Write([]byte) (int, error)      { return 0, os.ErrPermission }
func (f *davDir) Stat() (os.FileInfo, error)     { return davDirInfo(f.name), nil }

func (f *davDir) Readdir(count int) ([]fs.FileInfo, error) {
	if f.read && count > 0 {
		return nil, io.EOF
	}

	f.read = true

	out := make([]fs.FileInfo, 0, len(f.entries))
	items := f.entries

	for itemIndex := range items {
		e := items[itemIndex]

		out = append(out, davDirInfo(e))
	}

	return out, nil
}

// davDirInfo describes a virtual folder.
type davDirInfo string

func (i davDirInfo) Name() string       { return string(i) }
func (i davDirInfo) Size() int64        { return 0 }
func (i davDirInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (i davDirInfo) ModTime() time.Time { return davStarted }
func (i davDirInfo) IsDir() bool        { return true }
func (i davDirInfo) Sys() any           { return nil }
