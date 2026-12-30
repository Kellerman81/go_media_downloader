package api

import (
	html2 "html"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Cache Manager (/admin/cache): the folders of the file cache - the
// cover cache folder and its siblings - with their size, and a button to
// empty one. Only folders the program makes are listed, so a cover cache
// configured into a shared folder can't empty anything else.

// cacheFolder is a folder of the file cache the program makes.
type cacheFolder struct {
	name     string // folder name; ending in "-" a prefix (jellyfin-web-<version>)
	label    string
	about    string
	keep     []string // subfolders emptying leaves alone
	costly   bool     // emptying costs a long rebuild
	precache string   // stable option in a group's precache setting
	key      string   // its name in cache_keep_days; empty: files aren't aged out
}

// cacheFolders are the known folders; the covers folder is added by
// knownCacheFolders under its configured name.
var cacheFolders = []cacheFolder{
	{
		name:     "subs",
		key:      "subs",
		precache: config.PrecacheSubtitles,
		label:    "Subtitles",
		about:    "Subtitles converted for the player. Converted again when played.",
	},
	{
		name:  "hls",
		label: "Transcoding",
		about: "Segments of running transcodes. Emptied on every start; can't be emptied while something is played.",
	},
	{
		name:     "karaoke",
		key:      "karaoke",
		precache: config.PrecacheKaraoke,
		label:    "Karaoke",
		about:    "Vocals separated from songs. Separating a song again takes minutes.",
		costly:   true,
	},
	{
		name:     "photos",
		key:      "photos",
		precache: config.PrecachePhotos,
		label:    "Photo previews",
		about:    "Grid and viewer sizes of pictures and the face crops. Made again when shown.",
	},
	{
		name:     "gamecovers",
		key:      "gamecovers",
		precache: config.PrecacheGameCover,
		label:    "Game covers",
		about:    "Resized game covers, made again when shown. Covers looked up on ScreenScraper (ss) are kept.",
		keep:     []string{"ss"},
	},
	{
		name:     "sprites",
		label:    "Timeline sprites",
		precache: config.PrecacheSprites,
		key:      "sprites",
		about:    "Timeline preview images for videos. Made again when a video is opened or precached.",
	},
	{
		name:  "gamepacks",
		key:   "gamepacks",
		label: "Game packages",
		about: "Games packed for the browser emulators (DOSBox games, unpacked folders). Packed again when played; unused ones are removed after 30 days.",
	},
	{
		name:  "emulatorjs",
		label: "EmulatorJS",
		about: "The emulator files and cores, downloaded again when a game is played.",
	},
	{
		name:  "scummvm",
		label: "ScummVM",
		about: "The browser build of ScummVM, downloaded again when a game is played.",
	},
	{
		name:  "boxedwine",
		label: "Boxedwine",
		about: "The browser build of Boxedwine, downloaded again when a game is played.",
	},
	{
		name:  "wiki",
		label: "Help wiki",
		about: "Wiki pages of the Help page and the context help, loaded again from the wiki after a day.",
	},
	{
		name:  "jellyfin-web-",
		label: "Jellyfin web client",
		about: "Jellyfin's web client, downloaded again when opened.",
	},
}

// cacheDirs is the folder the cache folders are in and the name of the
// covers folder among them.
type cacheDirs struct{ root, covers string }

func currentCacheDirs() cacheDirs {
	dir := filepath.Clean(coverCacheDir())

	return cacheDirs{root: filepath.Dir(dir), covers: filepath.Base(dir)}
}

func (cd cacheDirs) known() []cacheFolder {
	return append([]cacheFolder{
		{
			name:     cd.covers,
			key:      "covers",
			precache: config.PrecacheCovers,
			label:    "Covers",
			about:    "Covers, posters and episode thumbnails of the Library. Loaded again from the providers when shown. Covers an admin chose or uploaded (chosen) are kept.",
			keep:     []string{coverChosenFolder},
		},
	}, cacheFolders...)
}

var precacheMediaTypes = map[string]uint{
	"movies":     config.MediaTypeMovie,
	"series":     config.MediaTypeSeries,
	"music":      config.MediaTypeMusic,
	"audiobooks": config.MediaTypeAudiobook,
	"books":      config.MediaTypeBook,
	"comics":     config.MediaTypeComic,
	"pictures":   config.MediaTypePicture,
	"games":      config.MediaTypeGame,
}

func precacheCacheOptions(groupType string) []SelectOption {
	mediaType, ok := precacheMediaTypes[groupType]
	if !ok {
		return nil
	}

	var options []SelectOption

	folders := (cacheDirs{}).known()
	for folderIndex := range folders {
		folder := folders[folderIndex]
		if config.CanPrecache(folder.precache, mediaType) {
			options = append(options, SelectOption{Value: folder.precache, Label: folder.label})
		}
	}

	return options
}

// cacheFolderInfo is a cache folder found on disk with its size.
type cacheFolderInfo struct {
	cacheFolder
	dir   string // its name on disk
	files int
	bytes int64
}

// cacheFolderOf returns the known folder a folder of the cache root is.
func (cd cacheDirs) folderOf(name string) (cacheFolder, bool) {
	items := cd.known()
	for itemIndex := range items {
		f := items[itemIndex]
		if name == f.name || (strings.HasSuffix(f.name, "-") && strings.HasPrefix(name, f.name)) {
			return f, true
		}
	}

	return cacheFolder{}, false
}

// cacheFolderInfos lists the known folders in the cache root with their
// size.
func (cd cacheDirs) infos() ([]cacheFolderInfo, error) {
	entries, err := os.ReadDir(cd.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	out := make([]cacheFolderInfo, 0, len(entries))

	for entryIndex := range entries {
		e := entries[entryIndex]
		if !e.IsDir() {
			continue
		}

		f, ok := cd.folderOf(e.Name())
		if !ok {
			continue
		}

		info := cacheFolderInfo{cacheFolder: f, dir: e.Name()}

		_ = filepath.WalkDir(
			filepath.Join(cd.root, e.Name()),
			func(_ string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil //nolint:nilerr // unreadable entries don't count
				}

				if st, err := d.Info(); err == nil {
					info.files++

					info.bytes += st.Size()
				}

				return nil
			},
		)

		out = append(out, info)
	}

	return out, nil
}

// emptyCacheFolder removes what is in a cache folder but its kept
// subfolders; the folder itself stays.
func (cd cacheDirs) empty(f cacheFolder, dir string) (int64, error) {
	path := filepath.Join(cd.root, dir)

	entries, err := os.ReadDir(path)
	if err != nil {
		return 0, err
	}

	var freed int64

	for entryIndex := range entries {
		e := entries[entryIndex]
		if e.IsDir() && logger.SlicesContainsI(f.keep, e.Name()) {
			continue
		}

		p := filepath.Join(path, e.Name())

		_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if st, err := d.Info(); err == nil {
					freed += st.Size()
				}
			}

			return nil
		})

		if err := os.RemoveAll(p); err != nil {
			return freed, err
		}
	}

	return freed, nil
}

// activeTranscodes counts the running HLS transcodes.
func activeTranscodes() int {
	n := 0

	hlsSessions.Range(func(_, _ any) bool {
		n++
		return true
	})

	return n
}

func adminPageCacheManager(c *gin.Context) {
	csrf := getCSRFToken(c)

	renderPageIn(c, "Cache Manager", true, html.Div(html.Class("config-section-enhanced"),
		renderPageHeaderActions(
			"Cache Manager",
			logger.JoinStrings(
				"The folders of the file cache next to the cover cache (",
				currentCacheDirs().root,
				"): what each holds, its size, and emptying it.",
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-primary text-nowrap"),
				html.Title("Removes covers, thumbnails and subtitles nothing uses any more"),
				hx.Post("/admin/cache/cleanup"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#cacheFolders"),
				html.I(html.Class("fa-solid fa-broom me-2")), gomponents.Text("Remove unused"),
			),
		),
		renderCacheVersionPanel(currentCacheDirs(), csrf),
		html.Div(
			html.ID("cacheFolders"),
			hx.Get("/admin/cache/folders"),
			hx.Trigger("load"),
			html.Div(
				html.Class("text-muted"),
				html.Span(
					html.Class("spinner-border spinner-border-sm me-2"),
				),
				gomponents.Text("Measuring the folders…"),
			),
		),
	))
}

// HandleCacheFolders is the table of the folders (/admin/cache/folders).
func HandleCacheFolders(c *gin.Context) {
	writeCacheFolders(c, "")
}

// HandleCacheEmpty empties a folder (/admin/cache/empty: folder; rebuild=1
// also starts filling it again from the start, for folders precaching fills).
func HandleCacheEmpty(c *gin.Context) {
	dir, cd := c.PostForm("folder"), currentCacheDirs()
	rebuild := c.PostForm("rebuild") == "1"

	f, ok := cd.folderOf(dir)
	if !ok || dir != filepath.Base(dir) || strings.Contains(dir, "..") {
		writeCacheFolders(c, renderAlert(logger.JoinStrings("Not a cache folder: ", dir), "danger"))

		return
	}

	if rebuild && (f.precache == "" || !precachedKinds()[f.precache]) {
		writeCacheFolders(
			c,
			renderAlert(
				logger.JoinStrings(
					f.label,
					" is not precached by any media group: nothing to rebuild.",
				),
				"warning",
			),
		)

		return
	}

	if f.name == "hls" {
		if n := activeTranscodes(); n > 0 {
			writeCacheFolders(
				c,
				renderAlert(
					logger.JoinStrings(
						strconv.Itoa(n),
						" transcodes are running; the folder is emptied when they end.",
					),
					"warning",
				),
			)

			return
		}
	}

	freed, err := cd.empty(f, dir)
	if err != nil {
		logger.Logtype("error", 0).Err(err).Str("folder", dir).Msg("Cache manager: emptying failed")
		writeCacheFolders(
			c,
			renderAlert(logger.JoinStrings("Emptying ", dir, " failed: ", err.Error()), "danger"),
		)

		return
	}

	logger.Logtype("info", 0).
		Str("folder", dir).
		Int64("bytes", freed).
		Bool("rebuild", rebuild).
		Msg("Cache manager: folder emptied")

	msg := logger.JoinStrings(f.label, " emptied: ", cacheSize(freed), " freed.")
	if rebuild {
		msg = logger.JoinStrings(msg, " ", startPrecacheRebuild(f.precache))
	}

	writeCacheFolders(c, renderAlert(msg, "success"))

	switch f.name {
	case "boxedwine", "emulatorjs", "scummvm", "jellyfin-web-":
		_ = html.Div(html.ID("cacheVersions"), hx.SwapOOB("innerHTML"), renderCacheVersions(cd.versions(), "")).
			Render(c.Writer)
	}
}

// startPrecacheRebuild sets kind's precaching back to the start and
// starts the precache job; it returns what happens, for the page.
func startPrecacheRebuild(kind string) string {
	restartPrecache(kind)

	fn := config.GetSettingsGeneral().Jobs[precacheJob]
	if fn == nil {
		return "Precaching fills it again from the start on its next run."
	}

	if err := worker.Dispatch("Precache Media Files", fn, worker.QueueFeeds); err != nil {
		// Already queued or running: the restart waits for the next run.
		return "Precaching is busy; its next run fills it again from the start."
	}

	return "Precaching fills it again from the start now (Job Management: Precache Media Files)."
}

// HandleCacheCleanup runs the file cache cleanup (/admin/cache/cleanup).
func HandleCacheCleanup(c *gin.Context) {
	res, err := CleanupFileCache(c.Request.Context())
	if err != nil {
		writeCacheFolders(
			c,
			renderAlert(logger.JoinStrings("Cleanup failed: ", err.Error()), "danger"),
		)

		return
	}

	writeCacheFolders(c, renderAlert(
		logger.JoinStrings("Removed ", strconv.Itoa(
			res.Covers,
		), " covers, ", strconv.Itoa(
			res.Subtitles,
		), " subtitles, ", strconv.Itoa(res.Aged), " files past their retention and ", strconv.Itoa(
			res.Temp,
		), " temporary files: ", cacheSize(
			res.Bytes,
		), " freed."),
		"success",
	))
}

// cacheSize is a size for the page; formatFileSize calls 0 unknown.
func cacheSize(b int64) string {
	if b <= 0 {
		return "0 B"
	}

	return formatFileSize(b)
}

func writeCacheFolders(c *gin.Context, alert string) {
	c.Header("Content-Type", "text/html; charset=utf-8")

	infos, err := currentCacheDirs().infos()
	if err != nil {
		c.String(
			http.StatusOK,
			logger.JoinStrings(
				alert,
				renderAlert(
					logger.JoinStrings("The cache folder can't be read: ", err.Error()),
					"danger",
				),
			),
		)

		return
	}

	_ = gomponents.Group([]gomponents.Node{
		gomponents.Raw(alert),
		renderCacheFolders(infos, getCSRFToken(c)),
	}).Render(c.Writer)
}

func renderCacheFolders(infos []cacheFolderInfo, csrf string) gomponents.Node {
	if len(infos) == 0 {
		return gomponents.Raw(renderAlert("The cache is empty.", "info"))
	}

	var total int64

	rows := make([]gomponents.Node, 0, len(infos))
	precached := precachedKinds()
	keepDays := cacheKeepDays()

	for infoIndex := range infos {
		f := infos[infoIndex]

		total += f.bytes

		confirm := logger.JoinStrings("Empty ", f.label, " (", cacheSize(f.bytes), ")?")
		if f.costly {
			confirm = logger.JoinStrings(confirm, " Rebuilding it takes long.")
		}

		rows = append(rows, html.Tr(
			html.Td(
				html.Div(html.Class("fw-semibold"), gomponents.Text(f.label)),
				html.Code(html.Class("small"), gomponents.Text(f.dir)),
				gomponents.If(f.key != "" && keepDays[f.key] > 0, html.Div(
					html.Class("small text-info"),
					html.Title("cache_keep_days: removed by the file cache cleanup"),
					gomponents.Textf("Files kept %d days", keepDays[f.key]),
				)),
				html.Div(html.Class("small text-muted d-md-none"), gomponents.Text(f.about)),
			),
			html.Td(
				html.Class("small text-muted d-none d-md-table-cell"),
				gomponents.Text(f.about),
			),
			html.Td(html.Class("text-end text-nowrap"), gomponents.Text(strconv.Itoa(f.files))),
			html.Td(html.Class("text-end text-nowrap"), gomponents.Text(cacheSize(f.bytes))),
			html.Td(html.Class("text-end"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger text-nowrap"),
					gomponents.If(f.files == 0, html.Disabled()),
					hx.Post("/admin/cache/empty"),
					hx.Vals(string(jsonValue(map[string]string{"folder": f.dir}))),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#cacheFolders"),
					hx.Confirm(confirm),
					html.Title("Empty"),
					html.I(html.Class("fa-solid fa-trash")),
					html.Span(html.Class("d-none d-sm-inline ms-1"), gomponents.Text("Empty")),
				),
				gomponents.If(f.precache != "" && precached[f.precache], html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-warning text-nowrap ms-1"),
					hx.Post("/admin/cache/empty"),
					hx.Vals(string(jsonValue(map[string]string{"folder": f.dir, "rebuild": "1"}))),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#cacheFolders"),
					hx.Confirm(
						logger.JoinStrings(
							confirm,
							" Precaching then fills it again from the start.",
						),
					),
					html.Title("Empty and rebuild: precaching fills it again from the start"),
					html.I(html.Class("fa-solid fa-rotate")),
					html.Span(
						html.Class("d-none d-sm-inline ms-1"),
						gomponents.Text("Empty and rebuild"),
					),
				)),
			),
		))
	}

	return html.Div(html.Class("card"),
		html.Div(html.Class("card-body"),
			html.Div(html.Class("table-responsive"),
				html.Table(html.Class("table table-sm align-middle mb-0"),
					html.THead(html.Tr(
						html.Th(gomponents.Text("Folder")),
						html.Th(html.Class("d-none d-md-table-cell"), gomponents.Text("Holds")),
						html.Th(html.Class("text-end"), gomponents.Text("Files")),
						html.Th(html.Class("text-end"), gomponents.Text("Size")),
						html.Th(),
					)),
					html.TBody(rows...),
					html.TFoot(html.Tr(
						html.Th(gomponents.Text("Total")),
						html.Th(html.Class("d-none d-md-table-cell")),
						html.Th(),
						html.Th(
							html.Class("text-end text-nowrap"),
							gomponents.Text(cacheSize(total)),
						),
						html.Th(),
					)),
				),
			),
		),
	)
}

// keepDaysFolder is a cache folder cache_keep_days can age out.
type keepDaysFolder struct{ key, label string }

// keepDaysFolders are the folders of the cache_keep_days selection.
func keepDaysFolders() []keepDaysFolder {
	folders := (cacheDirs{}).known()
	out := make([]keepDaysFolder, 0, len(folders))

	for folderIndex := range folders {
		if folders[folderIndex].key != "" {
			out = append(out, keepDaysFolder{folders[folderIndex].key, folders[folderIndex].label})
		}
	}

	return out
}

// keepDaysSelect is the folder selection of a cache_keep_days row; a
// folder this version doesn't know stays selectable.
func keepDaysSelect(fieldName, current string) string {
	var b strings.Builder

	b.WriteString(`<select class="form-select me-2" name="`)
	b.WriteString(html2.EscapeString(logger.JoinStrings(fieldName, "_key")))
	b.WriteString(`"><option value="">— cache folder —</option>`)

	known := false
	folders := keepDaysFolders()

	for folderIndex := range folders {
		f := &folders[folderIndex]

		b.WriteString(`<option value="`)
		b.WriteString(html2.EscapeString(f.key))
		b.WriteString(`"`)

		if f.key == current {
			known = true

			b.WriteString(" selected")
		}

		b.WriteString(">")
		b.WriteString(html2.EscapeString(logger.JoinStrings(f.label, " (", f.key, ")")))
		b.WriteString("</option>")
	}

	if !known && current != "" {
		b.WriteString(`<option selected value="`)
		b.WriteString(html2.EscapeString(current))
		b.WriteString(`">`)
		b.WriteString(html2.EscapeString(current))
		b.WriteString("</option>")
	}

	b.WriteString("</select>")

	return b.String()
}

// keepDaysInput is the days field of a cache_keep_days row.
func keepDaysInput(fieldName, days string) string {
	return logger.JoinStrings(
		`<input class="form-control me-2" style="max-width: 10rem" type="number" min="1" step="1" placeholder="days" name="`,
		html2.EscapeString(logger.JoinStrings(fieldName, "_value")),
		`" value="`,
		html2.EscapeString(days),
		`">`,
	)
}

// renderKeepDays is the cache_keep_days widget: a row of cache folder and
// days per entry ('folder=days' in the config file).
func renderKeepDays(fieldName string, value any) gomponents.Node {
	entries, _ := value.([]string)
	nodes := []gomponents.Node{
		html.ID(logger.JoinStrings(fieldName, "-container")),
		arrayPresentMarker(logger.JoinStrings(fieldName, "_key")),
	}

	for entryIndex := range entries {
		key, days, _ := strings.Cut(entries[entryIndex], "=")

		nodes = append(nodes, html.Div(
			html.Class(ClassDFlex+" mb-2"),
			gomponents.Raw(keepDaysSelect(fieldName, strings.ToLower(strings.TrimSpace(key)))),
			gomponents.Raw(keepDaysInput(fieldName, strings.TrimSpace(days))),
			arrayRemoveRowButton(),
		))
	}

	return html.Div(append(nodes, arrayAddRowButton(
		logger.JoinStrings(keepDaysSelect(fieldName, ""), keepDaysInput(fieldName, "")),
	))...)
}

// karaokePrecacheWarning is the note under a music group's Precache:
// precaching karaoke keeps an instrumental of every song.
func karaokePrecacheWarning(groupType string, precache []string) gomponents.Node {
	if !config.CanPrecache(config.PrecacheKaraoke, precacheMediaTypes[groupType]) {
		return nil
	}

	class := "alert alert-light border small py-2 mt-2 mb-0"
	if slices.Contains(precache, config.PrecacheKaraoke) {
		class = "alert alert-warning small py-2 mt-2 mb-0"
	}

	return html.Div(
		html.Class(class),
		html.I(html.Class("fa-solid fa-triangle-exclamation me-2")),
		html.Strong(gomponents.Text("Karaoke takes a lot of space: ")),
		gomponents.Text(
			"precaching it keeps an instrumental of every song of this group, about as much space as the music itself. "+
				"Set a retention for the karaoke cache folder (General → Library and Player → Cache Retention, cache_keep_days): "+
				"instrumentals not played for that many days are removed and not precached again.",
		),
	)
}
