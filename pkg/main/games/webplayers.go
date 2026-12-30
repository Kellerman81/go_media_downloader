package games

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The browser players besides EmulatorJS, fetched on first use and kept
// next to the cover cache like EmulatorJS:
//   - ScummVM's WebAssembly build plays the ScummVM games (every release
//     ScummVM supports, also Windows, Macintosh and interactive fiction).
//     It loads its engines and data, and the game's files, one by one over
//     HTTP from /data (each folder listed by an index.json). The build is
//     the one of scummvm.kuendig.io (from ScummVM's dists/emscripten by the
//     port's author, all engines as plugins): ScummVM publishes none. The
//     site rebuilds now and then, and core and plugins must be of one
//     build, so the files are kept per build (the ETag of scummvm.wasm).
//   - Boxedwine (Wine compiled to WebAssembly) plays Windows programs:
//     16- and 32-bit ones with GDI or DirectDraw (no Direct3D or OpenGL).
//     It takes the game as one zip, mounted as C:\files.

// scummvmURL is where ScummVM's browser build is fetched from.
const scummvmURL = "https://scummvm.kuendig.io/"

// BoxedwineVersion is the Boxedwine release used (its web build) until
// the Cache Manager installs another (BoxedwineActiveVersion).
const BoxedwineVersion = "26R1.0"

const boxedwineZip = "https://github.com/danoon2/Boxedwine/releases/download/" +
	BoxedwineVersion + "/Boxedwine26R1Web.zip"

// BoxedwineActiveVersion is the Boxedwine release in use.
func BoxedwineActiveVersion() string { return activeVersion("boxedwine", BoxedwineVersion) }

// InstallBoxedwine downloads and unpacks the web build of another release
// (zip: its web archive) and switches to it.
func InstallBoxedwine(ctx context.Context, version, archive string) error {
	if !versionNameRe.MatchString(version) ||
		!strings.HasPrefix(archive, "https://github.com/danoon2/Boxedwine/releases/download/") {
		return fmt.Errorf("boxedwine: bad release %q %q", version, archive)
	}

	bwMu.Lock()
	defer bwMu.Unlock()

	dir := filepath.Join(playerDir("boxedwine"), version)
	if !fileExists(filepath.Join(dir, ".complete")) {
		if err := fetchBoxedwine(ctx, dir, archive); err != nil {
			os.RemoveAll(dir)

			return err
		}
	}

	if err := os.WriteFile(
		filepath.Join(playerDir("boxedwine"), "source"),
		[]byte(logger.JoinStrings(version, " ", archive, "\n")),
		0o644,
	); err != nil {
		return err
	}

	return setActiveVersion("boxedwine", version)
}

// boxedwineReleaseZip is the web archive of a release: the built-in one's,
// or the one InstallBoxedwine noted (an installed release whose files were
// removed by hand is fetched again from it).
func boxedwineReleaseZip(version string) string {
	if version != BoxedwineVersion {
		if b, err := os.ReadFile(filepath.Join(playerDir("boxedwine"), "source")); err == nil {
			if v, archive, ok := strings.Cut(
				strings.TrimSpace(string(b)),
				" ",
			); ok &&
				v == version {
				return archive
			}
		}
	}

	return boxedwineZip
}

// versionNameRe are release names that may become a folder name.
var versionNameRe = regexp.MustCompile(`^v?[0-9][0-9A-Za-z.\-]{0,30}$`)

// activeVersion is the release a player uses: the one the Cache Manager
// installed (the file "version" in its folder, gone when the folder is
// emptied), else builtin.
func activeVersion(player, builtin string) string {
	if b, err := os.ReadFile(filepath.Join(playerRoot(), player, "version")); err == nil {
		if name := strings.TrimSpace(string(b)); versionNameRe.MatchString(name) {
			return name
		}
	}

	return builtin
}

// setActiveVersion makes version the release a player uses.
func setActiveVersion(player, version string) error {
	dir := filepath.Join(playerRoot(), player)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return os.WriteFile(
		filepath.Join(dir, "version"),
		[]byte(logger.JoinStrings(version, "\n")),
		0o644,
	)
}

// RefreshScummVM checks for a new build of ScummVM now instead of at the
// next 6-hourly check; it returns the build in use.
func RefreshScummVM(ctx context.Context) (string, error) {
	svm.Lock()

	svm.checked = time.Time{}
	svm.Unlock()

	dir, err := scummvmDir(ctx)

	return filepath.Base(dir), err
}

// scummvmCheck is how often the build of scummvm.kuendig.io is checked.
const scummvmCheck = 6 * time.Hour

// boxedwineFiles are the files of Boxedwine's web build that are served
// (the multi-threaded build; boxedwine.zip is the Wine file system).
var boxedwineFiles = []string{
	"boxedwine.html",
	"boxedwine-shell.js",
	"boxedwine.css",
	"boxedwine.js",
	"boxedwine.wasm",
	"boxedwine.zip",
	"fsfs.js",
}

// boxedwineOptional are boxedwineFiles a release may lack (fsfs.js came
// with 26R2).
var boxedwineOptional = []string{"fsfs.js"}

// boxedwineRootParam is the Wine file system an example link of a
// release's index.html starts (root=TinyCore15Wine11.0-web.zip).
var boxedwineRootParam = regexp.MustCompile(`[?&;]root=([^&"'\s]+)`)

// scummvmClient fetches from scummvm.kuendig.io over HTTP/1.1: its server
// resets Go's HTTP/2 streams after a few MB.
var scummvmClient = &http.Client{
	Timeout: 10 * time.Minute,
	Transport: base.MockTransport(&http.Transport{
		Proxy:        http.ProxyFromEnvironment,
		TLSNextProto: make(map[string]func(string, *tls.Conn) http.RoundTripper),
	}),
}

var (
	svm struct {
		sync.Mutex
		build   string
		checked time.Time
	}
	bwMu sync.Mutex
)

// playerRoot is the folder the players' folders are in (next to the cover cache).
func playerRoot() string {
	dir := "./cache/covers"
	if g := config.GetSettingsGeneral(); g != nil && g.CoverCacheDir != "" {
		dir = g.CoverCacheDir
	}

	return filepath.Dir(filepath.Clean(dir))
}

// playerDir is a player's folder next to EmulatorJS's.
func playerDir(name string) string {
	return filepath.Join(playerRoot(), name)
}

// scummvmDir is the folder of the current build of ScummVM's browser
// build; a new build gets a new folder and the old ones go.
func scummvmDir(ctx context.Context) (string, error) {
	svm.Lock()
	defer svm.Unlock()

	root := playerDir("scummvm")
	current := filepath.Join(root, "current")

	if svm.build == "" {
		if b, err := os.ReadFile(current); err == nil {
			svm.build = strings.TrimSpace(string(b))
		}
	}

	if svm.build != "" && time.Since(svm.checked) < scummvmCheck {
		return filepath.Join(root, svm.build), nil
	}

	build, err := ScummVMUpstreamBuild(context.WithoutCancel(ctx))

	svm.checked = time.Now()

	switch {
	case err != nil && svm.build == "":
		return "", err
	case err != nil:
		return filepath.Join(root, svm.build), nil // the site is down: the last build
	}

	if build != svm.build {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", err
		}

		if err := os.WriteFile(current, []byte(build), 0o644); err != nil {
			return "", err
		}

		entries, _ := os.ReadDir(root)
		for entryIndex := range entries {
			e := entries[entryIndex]
			if e.IsDir() && e.Name() != build {
				os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}

		svm.build = build
	}

	return filepath.Join(root, build), nil
}

// ScummVMUpstreamBuild identifies the browser build without downloading it.
func ScummVMUpstreamBuild(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodHead,
		scummvmURL+"scummvm.wasm",
		nil,
	)
	if err != nil {
		return "", err
	}

	resp, err := scummvmClient.Do(req)
	if err != nil {
		return "", err
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("scummvm: HTTP %d", resp.StatusCode)
	}

	etag, modified := resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	if etag == "" && modified == "" {
		return "", errors.New("scummvm: browser build has no version headers")
	}

	sum := sha256.Sum256([]byte(logger.JoinStrings(etag, "|", modified)))

	return hex.EncodeToString(sum[:6]), nil
}

// ScummVMFile returns the local copy of a file of ScummVM's browser build
// (scummvm.js, scummvm.wasm, data/...), fetching it first.
func ScummVMFile(ctx context.Context, rel string) (string, error) {
	if !ejsPathRe.MatchString(rel) || strings.Contains(rel, "..") {
		return "", ErrNoFile
	}

	dir, err := scummvmDir(ctx)
	if err != nil {
		return "", err
	}

	return cachedFetch(
		ctx,
		scummvmClient,
		logger.JoinStrings(scummvmURL, rel),
		filepath.Join(dir, filepath.FromSlash(rel)),
	)
}

// ScummVMDataIndex is the listing of /data: ScummVM's engine data and
// plugins, and "game" (the game's files) instead of the site's demos.
func ScummVMDataIndex(ctx context.Context) ([]byte, error) {
	local, err := ScummVMFile(ctx, "data/index.json")
	if err != nil {
		return nil, err
	}

	b, err := os.ReadFile(local)
	if err != nil {
		return nil, err
	}

	var idx map[string]any

	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("scummvm data index: %w", err)
	}

	delete(idx, "games")

	idx["game"] = make(map[string]any)

	return json.Marshal(idx)
}

// BoxedwineFile returns the local copy of a file of Boxedwine's web build
// (boxedwineFiles), downloading and unpacking the release first.
func BoxedwineFile(ctx context.Context, name string) (string, error) {
	if !slices.Contains(boxedwineFiles, name) {
		return "", ErrNoFile
	}

	dir := filepath.Join(playerDir("boxedwine"), BoxedwineActiveVersion())
	done := filepath.Join(dir, ".complete")

	if !fileExists(done) {
		bwMu.Lock()
		defer bwMu.Unlock()

		if !fileExists(done) {
			if err := fetchBoxedwine(
				ctx,
				dir,
				boxedwineReleaseZip(filepath.Base(dir)),
			); err != nil {
				return "", err
			}
		}
	}

	return filepath.Join(dir, name), nil
}

// fetchBoxedwine downloads the release and unpacks its multi-threaded web
// build into dir.
func fetchBoxedwine(ctx context.Context, dir, zipURL string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	release := filepath.Join(dir, "release.zip")
	if _, err := cachedFetch(ctx, ejsClient, zipURL, release); err != nil {
		return fmt.Errorf("boxedwine: %w", err)
	}

	z, err := zip.OpenReader(release)
	if err != nil {
		return err
	}
	defer z.Close()

	root := boxedwineRootZip(z.File)

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]

		name := boxedwineLocalName(f.Name, root)
		if name == "" {
			continue
		}

		dst := filepath.Join(dir, name)
		os.Remove(dst)

		if err := unzipFile(f, dst); err != nil {
			return err
		}
	}

	names := boxedwineFiles
	for nameIndex := range names {
		name := names[nameIndex]
		if !slices.Contains(boxedwineOptional, name) &&
			!fileExists(filepath.Join(dir, name)) {
			return fmt.Errorf("boxedwine: %s missing in the release", name)
		}
	}

	os.Remove(release)

	return os.WriteFile(filepath.Join(dir, ".complete"), nil, 0o644)
}

// boxedwineLocalName is the name a release's entry is kept under, or ""
// for entries not used. The multi-threaded build is in MultiThreaded/ up
// to 26R1 (with its boxedwine.zip) and in <top>/www/mt/ since 26R2, whose
// Wine file system is root (in <top>/www/data/), kept as boxedwine.zip.
func boxedwineLocalName(entry, root string) string {
	if strings.HasSuffix(entry, "/") {
		return ""
	}

	dir, name := path.Split(entry)
	dir = strings.TrimSuffix(dir, "/")

	switch {
	case dir == "MultiThreaded" || boxedwineWWW(dir, "mt"):
		if slices.Contains(boxedwineFiles, name) {
			return name
		}
	case root != "" && name == root && boxedwineWWW(dir, "data"):
		return "boxedwine.zip"
	}

	return ""
}

// boxedwineWWW reports whether dir is www/<sub> (at the top or in one
// folder).
func boxedwineWWW(dir, sub string) bool {
	if path.Base(dir) != sub {
		return false
	}

	parent := path.Dir(dir)

	return path.Base(parent) == "www" && strings.Count(parent, "/") <= 1
}

// boxedwineRootZip is the Wine file system in www/data/ of a 26R2-style
// release: the one its index.html starts, else the biggest zip there.
func boxedwineRootZip(files []*zip.File) string {
	var (
		biggest string
		size    uint64
	)

	for fileIndex := range files {
		f := files[fileIndex]
		dir, name := path.Split(f.Name)
		dir = strings.TrimSuffix(dir, "/")

		if name == "index.html" && path.Base(dir) == "www" {
			if root := boxedwineIndexRoot(f); root != "" {
				return root
			}
		}

		if boxedwineWWW(dir, "data") && strings.HasSuffix(strings.ToLower(name), ".zip") &&
			f.UncompressedSize64 > size {
			biggest, size = name, f.UncompressedSize64
		}
	}

	return biggest
}

// boxedwineIndexRoot reads the root= of index.html's first example link.
func boxedwineIndexRoot(f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		return ""
	}
	defer rc.Close()

	b, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	if err != nil {
		return ""
	}

	m := boxedwineRootParam.FindSubmatch(b)
	if m == nil {
		return ""
	}

	root, err := url.QueryUnescape(string(m[1]))
	if err != nil || strings.ContainsAny(root, "/\\") {
		return ""
	}

	return root
}

// WebTree is a game's files as a browser player sees them: the zip's
// entries or the unpacked folder's files, without the folders all of them
// are in. Close it after use.
type WebTree struct {
	files  map[string]contentFile // path -> file
	top    string                 // the folder taken off ("A/B/")
	closer io.Closer
}

// OpenWebTree reads the files of a game (a zip or an unpacked folder).
func OpenWebTree(g *database.Game) (*WebTree, error) {
	var (
		files  []contentFile
		closer io.Closer
	)

	if dir := GameDir(g.Location); dir != "" {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
				return err
			}

			info, err := d.Info()
			if err != nil {
				return err
			}

			rel, _ := filepath.Rel(dir, p)

			files = append(files, contentFile{
				name: filepath.ToSlash(rel),
				size: info.Size(),
				open: func() (io.ReadCloser, error) { return os.Open(p) },
			})

			return nil
		})
		if err != nil {
			return nil, err
		}
	} else {
		z, err := zip.OpenReader(g.Location)
		if err != nil {
			return nil, err
		}

		closer = z

		items := z.File
		for itemIndex := range items {
			f := items[itemIndex]
			if f.FileInfo().IsDir() {
				continue
			}

			files = append(files, contentFile{
				name: strings.ReplaceAll(f.Name, `\`, "/"),
				size: int64(f.UncompressedSize64),
				open: f.Open,
			})
		}
	}

	t := &WebTree{
		files:  make(map[string]contentFile, len(files)),
		top:    commonTop(files),
		closer: closer,
	}

	values := files
	for valueIndex := range values {
		f := values[valueIndex]
		name := strings.TrimPrefix(f.name, t.top)

		if name == "" || path.Base(name) == "index.json" ||
			!filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}

		f.name = name
		t.files[name] = f
	}

	return t, nil
}

// commonTop is the folder ("A/B/") all files are in, "" none.
func commonTop(files []contentFile) string {
	top := ""

	for {
		next := ""

		for fileIndex := range files {
			f := &files[fileIndex]

			rest := strings.TrimPrefix(f.name, top)

			j := strings.Index(rest, "/")
			if j <= 0 {
				return top
			}

			if fileIndex == 0 {
				next = rest[:j+1]
			} else if rest[:j+1] != next {
				return top
			}
		}

		if next == "" {
			return top
		}

		top = logger.JoinStrings(top, next)
	}
}

// notGameData are files beside a game's data that don't make a folder a
// release (notes, pictures, launchers).
var notGameData = []string{
	".txt",
	".nfo",
	".pdf",
	".htm",
	".html",
	".url",
	".lnk",
	".ico",
	".jpg",
	".jpeg",
	".png",
	".md",
	".bat",
}

// Versions are the releases of a game whose top holds no game files (a zip
// of several: Amiga, DOS EGA, ...): the top-most folders with game files,
// the likeliest to play first (DOS, then Windows; VGA and EGA before CGA).
// None: the game is one release.
func (t *WebTree) Versions() []string {
	data := make(map[string]bool) // folders that hold game files themselves

	for name := range t.files {
		if slices.Contains(notGameData, strings.ToLower(path.Ext(name))) {
			continue
		}

		dir := path.Dir(name)
		if dir == "." {
			return nil // game files at the top: one release
		}

		data[dir] = true
	}

	var dirs []string

	for d := range data {
		top := true
		for p := path.Dir(d); p != "."; p = path.Dir(p) {
			if data[p] {
				top = false

				break
			}
		}

		if top {
			dirs = append(dirs, d)
		}
	}

	rank := func(d string) (int, int) {
		tag := strings.ToLower(d)

		platform := 2
		switch {
		case strings.Contains(tag, "dos"):
			platform = 0
		case strings.Contains(tag, "windows") || strings.Contains(tag, "pc"):
			platform = 1
		}

		graphics := 1
		switch {
		case strings.Contains(tag, "vga"), strings.Contains(tag, "ega"):
			graphics = 0
		case strings.Contains(tag, "cga"), strings.Contains(tag, "hercules"):
			graphics = 2
		}

		return platform, graphics
	}

	slices.SortFunc(dirs, func(a, b string) int {
		pa, ga := rank(a)
		pb, gb := rank(b)

		return cmp.Or(cmp.Compare(pa, pb), cmp.Compare(ga, gb), strings.Compare(a, b))
	})

	return dirs
}

// Within is the tree of a folder of the game (a version).
func (t *WebTree) Within(dir string) *WebTree {
	sub := &WebTree{
		files:  make(map[string]contentFile),
		top:    logger.JoinStrings(t.top, dir, "/"),
		closer: t.closer,
	}

	for name, f := range t.files {
		if rest, ok := strings.CutPrefix(name, logger.JoinStrings(dir, "/")); ok {
			f.name = rest
			sub.files[rest] = f
		}
	}

	return sub
}

// Close closes the game's zip.
func (t *WebTree) Close() error {
	if t.closer != nil {
		return t.closer.Close()
	}

	return nil
}

// Index is ScummVM's listing of a folder ("" the game's top): files with
// their size, folders as {}.
func (t *WebTree) Index(dir string) ([]byte, bool) {
	prefix := ""
	if dir != "" {
		prefix = logger.JoinStrings(dir, "/")
	}

	idx := make(map[string]any)

	for name, f := range t.files {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}

		if before, _, ok := strings.Cut(rest, "/"); ok {
			idx[before] = make(map[string]any)
		} else {
			idx[rest] = f.size
		}
	}

	if len(idx) == 0 && dir != "" {
		return nil, false
	}

	b, err := json.Marshal(idx)

	return b, err == nil
}

// Open opens a file of the game.
func (t *WebTree) Open(name string) (io.ReadCloser, int64, error) {
	f, ok := t.files[name]
	if !ok {
		return nil, 0, os.ErrNotExist
	}

	r, err := f.open()

	return r, f.size, err
}

// WindowsPrograms are the Windows programs of a game that may start it
// (paths in its zip or unpacked folder), likeliest first: not installers,
// near the top, named like the game, big.
func WindowsPrograms(g *database.Game) []string {
	t, err := OpenWebTree(g)
	if err != nil {
		return nil
	}
	defer t.Close()

	type prog struct {
		path        string
		depth, size int
		named       bool
	}

	word := strings.ToLower(firstWord(g.Title))

	var progs []prog

	for name, f := range t.files {
		baseName := strings.ToLower(path.Base(name))
		if path.Ext(baseName) != ".exe" || !dosProgramName(baseName) ||
			exeKind(f.open) != "windows" {
			continue
		}

		progs = append(progs, prog{
			path:  logger.JoinStrings(t.top, name), // as Boxedwine sees it: the whole zip
			depth: strings.Count(name, "/"),
			size:  int(f.size >> 10),
			named: word != "" && strings.Contains(baseName, word),
		})
	}

	// Named programs first, then the shallowest, the largest, by path.
	slices.SortFunc(progs, func(a, b prog) int {
		if a.named != b.named {
			if a.named {
				return -1
			}

			return 1
		}

		return cmp.Or(
			cmp.Compare(a.depth, b.depth),
			cmp.Compare(b.size, a.size),
			strings.Compare(a.path, b.path),
		)
	})

	out := make([]string, 0, len(progs)+1)

	// The program the collection's commands start comes first.
	if l := LaunchOf(g); l != nil && l.Program != "" {
		for name := range t.files {
			if strings.EqualFold(name, l.Program) {
				out = append(out, logger.JoinStrings(t.top, name))

				break
			}
		}
	}

	for progIndex := range progs {
		p := progs[progIndex]
		if !slices.Contains(out, p.path) {
			out = append(out, p.path)
		}
	}

	return out
}

// firstWord is the first word of a title with at least 3 letters.
func firstWord(title string) string {
	for w := range strings.FieldsFuncSeq(title, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	}) {
		if len(w) >= 3 && !strings.EqualFold(w, "the") {
			return w
		}
	}

	return ""
}

// WindowsDirs are the game's own Windows folders (WINDOWS\SYSTEM and
// WINDOWS, as Boxedwine sees them under C:\files) where a collection with
// a Windows 3.1 per game installed the game's DLLs; nil none.
func WindowsDirs(g *database.Game) []string {
	t, err := OpenWebTree(g)
	if err != nil {
		return nil
	}
	defer t.Close()

	win, sys := t.windowsDirs()
	if win == "" {
		return nil
	}

	return []string{logger.JoinStrings(t.top, sys), logger.JoinStrings(t.top, win)}
}

// windowsDirs are the tree's WINDOWS and WINDOWS/SYSTEM folders at its top
// ("" none), as named in it.
func (t *WebTree) windowsDirs() (string, string) {
	for name := range t.files {
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "windows/system/") {
			return name[:len("windows")], name[:len("windows/system")]
		}
	}

	return "", ""
}

// wineBuiltin are the Windows 3.1 modules Boxedwine's Wine has built in or
// does itself: the game's copies must not replace them.
var wineBuiltin = []string{
	"commdlg.dll", "ctl3d.dll", "mmsystem.dll", "shell.dll", "ver.dll", "win87em.dll", "ddeml.dll",
	// Win32s: Wine runs 32-bit programs itself.
	"w32sys.dll", "win32s16.dll", "winmm16.dll",
}

// windowsOwnINIs are Windows' own settings files (Wine has its own).
var windowsOwnINIs = []string{
	"win.ini",
	"system.ini",
	"progman.ini",
	"control.ini",
	"winfile.ini",
	"protocol.ini",
	"dosapp.ini",
}

// boxedwineWindows is Wine's C:\WINDOWS in Boxedwine's file system.
const boxedwineWindows = "home/username/.wine/drive_c/windows/"

// WindowsOverlay writes the zip Boxedwine lays over its file system: the
// DLLs (and other files a game installs there, like VB controls) of the
// game's own WINDOWS\SYSTEM in Wine's, its own settings files of WINDOWS
// in Wine's. Programs, drivers and the modules Wine has built in stay out.
// False: the game has no Windows folders.
func WindowsOverlay(g *database.Game, w io.Writer) (bool, error) {
	t, err := OpenWebTree(g)
	if err != nil {
		return false, err
	}
	defer t.Close()

	win, sys := t.windowsDirs()
	if win == "" {
		return false, nil
	}

	names := make([]string, 0, 64)
	for name := range t.files {
		names = append(names, name)
	}

	slices.Sort(names)

	zw := zip.NewWriter(w)

	for nameIndex := range names {
		name := names[nameIndex]
		dir, baseName := path.Dir(name), strings.ToLower(path.Base(name))
		ext := path.Ext(baseName)

		var target string

		switch {
		case dir == sys && !slices.Contains(wineBuiltin, baseName) &&
			!slices.Contains([]string{".exe", ".drv", ".386", ".com", ".mod", ".fon", ".ttf", ".fot"}, ext):
			target = logger.JoinStrings(boxedwineWindows+"system/", path.Base(name))
		case dir == win && (ext == ".ini" && !slices.Contains(windowsOwnINIs, baseName) || ext == ".dll" && !slices.Contains(wineBuiltin, baseName)):
			target = logger.JoinStrings(boxedwineWindows, path.Base(name))
		default:
			continue
		}

		if err := copyToZip(zw, target, t.files[name]); err != nil {
			return true, err
		}
	}

	return true, zw.Close()
}

// errNotZip: a game for Boxedwine is a zip or an unpacked folder.
var errNotZip = errors.New("the game is no zip")

// BoxedwineGame writes the game as the zip Boxedwine mounts: the zip
// itself, or the unpacked folder packed.
func BoxedwineGame(g *database.Game, w io.Writer) error {
	if dir := GameDir(g.Location); dir != "" {
		return WriteDirZip(w, dir, "")
	}

	if !strings.EqualFold(filepath.Ext(g.Location), ".zip") {
		return errNotZip
	}

	f, err := os.Open(g.Location)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(w, f)

	return err
}
