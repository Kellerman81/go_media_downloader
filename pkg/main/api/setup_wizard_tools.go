package api

// setup_wizard_tools.go is the wizard's System Tools step: it finds the
// external programs the app calls (the same way the app resolves them), shows
// their version and what they are needed for given the chosen media groups,
// and saves changed paths and the player's hardware acceleration.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// wizardTool is an external program the app runs.
type wizardTool struct {
	key     string // form field suffix
	label   string
	bin     string // program name
	folder  bool   // the setting is the program's folder (ffprobe, mediainfo)
	fileOK  bool   // a folder setting may also be the program itself (ffprobe)
	derived bool   // no setting of its own (ffmpeg: next to ffprobe, else PATH)
	// pathOnly: no setting, the program (or one of alts) is looked up on
	// the PATH (heif-dec).
	pathOnly bool
	alts     []string
	// fixed: no setting, always this path relative to the working folder
	// (init_imdb). Only checked for existence, never run: running it
	// starts the IMDb import.
	fixed string
	args  []string
	pkg   string // Debian/Ubuntu package
	// need says how much the chosen media kinds need it: "required",
	// "recommended", "optional" or "" (not used by them), and why.
	need func(kinds map[string]bool) (string, string)
	get  func(*config.GeneralConfig) string
	set  func(*config.GeneralConfig, string)
}

// wizardMediaKinds are the kinds (video, music, audiobook, book, comic,
// picture, game) of the
// chosen groups; all of them when none were chosen.
func wizardMediaKinds(state wizardState) map[string]bool {
	kinds := make(map[string]bool)
	items := wizardEnabledGroups(state)

	for itemIndex := range items {
		d := items[itemIndex]

		kinds[d.qualityKind] = true
	}

	if len(kinds) == 0 {
		values := wizardMediaGroupDefs
		for valueIndex := range values {
			d := values[valueIndex]

			kinds[d.qualityKind] = true
		}
	}

	return kinds
}

func wizardAnyKind(kinds map[string]bool, want ...string) bool {
	for wantIndex := range want {
		w := want[wantIndex]
		if kinds[w] {
			return true
		}
	}

	return false
}

var wizardTools = []wizardTool{
	{
		key:    "ffprobe",
		label:  "ffprobe",
		bin:    "ffprobe",
		folder: true,
		fileOK: true,
		args:   []string{"-version"},
		pkg:    "ffmpeg",
		need: func(k map[string]bool) (string, string) {
			if wizardAnyKind(k, "video", "music", "audiobook") {
				return "required", "Reads runtime, resolution, codecs and languages of downloads; music tags; the player"
			}

			if k["picture"] {
				return "recommended", "Reads the length and rotation of videos among the pictures"
			}

			return "", "Not used for books, comics and games"
		},
		get: func(g *config.GeneralConfig) string { return g.FfprobePath },
		set: func(g *config.GeneralConfig, v string) { g.FfprobePath = v },
	},
	{
		key:     "ffmpeg",
		label:   "ffmpeg",
		bin:     "ffmpeg",
		derived: true,
		args:    []string{"-version"},
		pkg:     "ffmpeg",
		need: func(k map[string]bool) (string, string) {
			if k["picture"] {
				return "required", "Makes the thumbnails of every picture and video on the Photos page; also converts video and audio for the player. Found next to ffprobe, else on the PATH"
			}

			if wizardAnyKind(k, "video", "music", "audiobook") {
				return "recommended", "Converts video and audio for the in-browser player; covers; MP4/M4B tags. Found next to ffprobe, else on the PATH"
			}

			if k["game"] {
				return "optional", "Makes the small cover previews of the Games page. Found next to ffprobe, else on the PATH"
			}

			return "", "Not used for books and comics"
		},
	},
	{
		key: "7zip", label: "7-Zip", bin: "7z", args: nil, pkg: "7zip",
		need: func(kinds map[string]bool) (string, string) {
			why := "Unpacks downloaded archives; handles every format (.rar, .zip, .7z, .tar) when a tool below is missing"
			if kinds["comic"] {
				why = logger.JoinStrings(why, "; opens .cb7 comics")
			}

			return "recommended", why
		},
		get: func(g *config.GeneralConfig) string { return g.SevenZipPath },
		set: func(g *config.GeneralConfig, v string) { g.SevenZipPath = v },
	},
	{
		key: "unrar", label: "unrar", bin: "unrar", pkg: "unrar (non-free)",
		need: func(map[string]bool) (string, string) {
			return "optional", "Unpacks .rar archives; 7-Zip is used when it is missing"
		},
		get: func(g *config.GeneralConfig) string { return g.UnrarPath },
		set: func(g *config.GeneralConfig, v string) { g.UnrarPath = v },
	},
	{
		key: "unzip", label: "unzip", bin: "unzip", args: []string{"-v"}, pkg: "unzip",
		need: func(map[string]bool) (string, string) {
			return "optional", "Unpacks .zip archives; 7-Zip is used when it is missing"
		},
		get: func(g *config.GeneralConfig) string { return g.UnzipPath },
		set: func(g *config.GeneralConfig, v string) { g.UnzipPath = v },
	},
	{
		key: "tar", label: "tar", bin: "tar", args: []string{"--version"}, pkg: "tar",
		need: func(map[string]bool) (string, string) {
			return "optional", "Unpacks .tar, .tar.gz, .tar.xz archives; 7-Zip is used when it is missing"
		},
		get: func(g *config.GeneralConfig) string { return g.TarPath },
		set: func(g *config.GeneralConfig, v string) { g.TarPath = v },
	},
	{
		key: "rclone", label: "rclone", bin: "rclone", args: []string{"version"}, pkg: "rclone",
		need: func(map[string]bool) (string, string) {
			return "optional", "Copies new files to cloud storages (backup targets)"
		},
		get: func(g *config.GeneralConfig) string { return g.RclonePath },
		set: func(g *config.GeneralConfig, v string) { g.RclonePath = v },
	},
	{
		key: "ytdlp", label: "yt-dlp", bin: "yt-dlp", args: []string{"--version"}, pkg: "yt-dlp",
		need: func(map[string]bool) (string, string) {
			return "optional", "Searches and downloads from video and audio sites (External Sites); the release binary is newer than the distribution package"
		},
		get: func(g *config.GeneralConfig) string { return g.YtdlpPath },
		set: func(g *config.GeneralConfig, v string) { g.YtdlpPath = v },
	},
	{
		key:    "mediainfo",
		label:  "MediaInfo",
		bin:    "mediainfo",
		folder: true,
		args:   []string{"--Version"},
		pkg:    "mediainfo",
		need: func(k map[string]bool) (string, string) {
			if wizardAnyKind(k, "video") {
				return "optional", "Alternative to ffprobe for video files (Settings → General → Use MediaInfo)"
			}

			return "", "Only used for video"
		},
		get: func(g *config.GeneralConfig) string { return g.MediainfoPath },
		set: func(g *config.GeneralConfig, v string) { g.MediainfoPath = v },
	},
	{
		key:      "heifdec",
		label:    "heif-dec (libheif)",
		bin:      "heif-dec",
		alts:     []string{"heif-convert"},
		pathOnly: true,
		args:     []string{"--version"},
		pkg:      "libheif-examples",
		need: func(k map[string]bool) (string, string) {
			if k["picture"] {
				return "recommended", "Decodes HEIC/HEIF and AVIF pictures (iPhone photos); ffmpeg alone can't read every one of them, HDR photos not at all"
			}

			return "", "Only used for pictures"
		},
	},
	{
		key:   "initimdb",
		label: "init_imdb",
		bin:   "init_imdb",
		fixed: wizardInitImdbPath(),
		pkg:   "init_imdb from the release archive",
		need: func(k map[string]bool) (string, string) {
			if k["video"] {
				return "recommended", "Builds the local IMDb database (titles, years, ratings) the movie and series matching uses; the IMDb job runs it from the program's folder"
			}

			return "", "Only used for movies and series"
		},
	},
	{
		key:   "metaflac",
		label: "metaflac",
		bin:   "metaflac",
		args:  []string{"--version"},
		pkg:   "flac",
		need: func(k map[string]bool) (string, string) {
			if k["music"] {
				return "optional", "Writes tags into FLAC files (reading works without it)"
			}

			return "", "Only used for music"
		},
		get: func(g *config.GeneralConfig) string { return g.MetaflacPath },
		set: func(g *config.GeneralConfig, v string) { g.MetaflacPath = v },
	},
	{
		key:   "fpcalc",
		label: "fpcalc (Chromaprint)",
		bin:   "fpcalc",
		args:  []string{"-version"},
		pkg:   "libchromaprint-tools",
		need: func(k map[string]bool) (string, string) {
			if k["music"] {
				return "optional", "Audio fingerprints to identify tracks via AcoustID (needs an AcoustID key in the next steps)"
			}

			return "", "Only used for music"
		},
		get: func(g *config.GeneralConfig) string { return g.FpcalcPath },
		set: func(g *config.GeneralConfig, v string) { g.FpcalcPath = v },
	},
}

// wizardToolResult is what the check found for one tool.
type wizardToolResult struct {
	tool    wizardTool
	setting string // the configured (or entered) value
	path    string // the program found, "" if missing
	version string
	hint    string // a better setting the check found, e.g. 7za for 7z
}

func wizardExe(name string) string {
	if runtime.GOOS == "windows" {
		return logger.JoinStrings(name, ".exe")
	}

	return name
}

// wizardFindTool resolves a tool like the app does: a folder setting joined
// with the program name, else the setting itself (a path or a name) or the
// default name on the PATH. ffmpeg is looked for next to ffprobe first.
func wizardFindTool(t wizardTool, setting, ffprobeFolder string) string {
	try := func(p string) string {
		if p == "" {
			return ""
		}

		if found, err := exec.LookPath(p); err == nil {
			return found
		}

		return ""
	}

	switch {
	case t.fixed != "":
		if st, err := os.Stat(t.fixed); err == nil && !st.IsDir() {
			if abs, err := filepath.Abs(t.fixed); err == nil {
				return abs
			}

			return t.fixed
		}

		return ""

	case t.pathOnly:
		items := append([]string{t.bin}, t.alts...)
		for itemIndex := range items {
			n := items[itemIndex]
			if p := try(n); p != "" {
				return p
			}
		}

		return ""

	case t.derived:
		if ffprobeFolder != "" {
			if p := try(filepath.Join(ffprobeFolder, wizardExe(t.bin))); p != "" {
				return p
			}
		}

		return try(t.bin)

	case t.folder && setting != "":
		if st, err := os.Stat(setting); t.fileOK && err == nil && !st.IsDir() {
			return try(setting)
		}

		return try(filepath.Join(setting, wizardExe(t.bin)))

	case setting != "":
		return try(setting)
	}

	return try(t.bin)
}

// toolSearchDirs are install folders searched when a tool is not on the
// PATH (patterns for filepath.Glob); a var for tests.
var toolSearchDirs = func() []string {
	switch runtime.GOOS {
	case "windows":
		var out []string

		envs := []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"}
		for envIndex := range envs {
			env := envs[envIndex]
			if base := os.Getenv(env); base != "" {
				out = append(
					out,
					filepath.Join(base, "*"),
					filepath.Join(base, "*", "bin"),
					filepath.Join(base, "*", "*", "bin"),
				)
			}
		}

		return append(out, `C:\ffmpeg\bin`, `C:\tools\*`, `C:\tools\*\bin`)

	case "darwin":
		return []string{
			"/opt/homebrew/bin",
			"/usr/local/bin",
			"/opt/local/bin",
			"/Applications/*.app/Contents/MacOS",
		}
	}

	return []string{
		"/usr/bin",
		"/usr/local/bin",
		"/bin",
		"/usr/sbin",
		"/snap/bin",
		"/opt/*/bin",
		"/opt/*",
		"/usr/lib/jellyfin-ffmpeg",
		"/usr/lib/p7zip",
		"/usr/libexec/p7zip",
		"/home/linuxbrew/.linuxbrew/bin",
	}
}

// findToolOnSystem finds a tool: with the entered setting as the app
// resolves it, else on the PATH (7-Zip also as 7za, 7zz), else in the usual
// install folders. It returns the program's path, "" when it is nowhere.
func findToolOnSystem(t wizardTool, setting string) string {
	if setting != "" {
		if p := wizardFindTool(t, setting, ""); p != "" {
			return p
		}
	}

	names := []string{t.bin}
	if t.key == "7zip" {
		names = append(names, "7za", "7zz")
	}

	for nameIndex := range names {
		n := names[nameIndex]
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}

	patterns := toolSearchDirs()
	for patternIndex := range patterns {
		pattern := patterns[patternIndex]
		dirs, _ := filepath.Glob(pattern)

		for directoryIndex := range dirs {
			dir := dirs[directoryIndex]
			for nameIndex2 := range names {
				n := names[nameIndex2]
				p := filepath.Join(dir, wizardExe(n))

				if st, err := os.Stat(
					p,
				); err == nil && !st.IsDir() &&
					(runtime.GOOS == "windows" || st.Mode()&0o111 != 0) {
					return p
				}
			}
		}
	}

	return ""
}

// wizardToolVersion is the first line a program prints about itself.
func wizardToolVersion(ctx context.Context, path string, args []string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// Some print their banner with a non-zero exit (unrar without arguments).
	out, _ := exec.CommandContext(ctx, path, args...).CombinedOutput()
	lines := strings.Split(string(out), "\n")

	for lineIndex := range lines {
		line := lines[lineIndex]
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 90 {
				line = logger.JoinStrings(line[:90], "…")
			}

			return line
		}
	}

	return ""
}

// wizardCheckTools checks every tool with the given settings (form values
// over the saved ones).
func wizardCheckTools(ctx context.Context, values map[string]string) []wizardToolResult {
	g := config.GetSettingsGeneral()
	if g == nil {
		g = &config.GeneralConfig{}
	}

	setting := func(t wizardTool) string {
		if v, ok := values[t.key]; ok {
			return strings.TrimSpace(v)
		}

		if t.get != nil {
			return t.get(g)
		}

		return ""
	}

	var ffprobeFolder string

	items := wizardTools
	for itemIndex := range items {
		t := items[itemIndex]
		if t.key == "ffprobe" {
			ffprobeFolder = setting(t)
		}
	}

	out := make([]wizardToolResult, 0, len(wizardTools))
	entries := wizardTools

	for entryIndex := range entries {
		t := entries[entryIndex]
		r := wizardToolResult{tool: t, setting: setting(t)}

		r.path = wizardFindTool(t, r.setting, ffprobeFolder)
		if r.path != "" && t.fixed == "" {
			r.version = wizardToolVersion(ctx, r.path, t.args)
		}

		// 7-Zip installs as 7za or 7zz on some systems.
		if r.path == "" && t.key == "7zip" && r.setting == "" {
			alts := []string{"7za", "7zz"}
			for altIndex := range alts {
				alt := alts[altIndex]
				if p, err := exec.LookPath(alt); err == nil {
					r.hint = p
					break
				}
			}
		}

		if r.path == "" && t.folder && !t.fileOK && r.setting != "" {
			if st, err := os.Stat(r.setting); err == nil && !st.IsDir() {
				r.hint = filepath.Dir(r.setting)
			}
		}

		out = append(out, r)
	}

	return out
}

// renderWizardToolTable is the result table; values are the form's entries
// (nil: the saved settings).
func renderWizardToolTable(
	c context.Context,
	state wizardState,
	values map[string]string,
) gomponents.Node {
	kinds := wizardMediaKinds(state)
	results := wizardCheckTools(c, values)

	var missing []string

	rows := make([]gomponents.Node, 0, len(results))
	for resultIndex := range results {
		r := results[resultIndex]
		need, why := r.tool.need(kinds)

		badge := map[string]string{"required": "bg-danger", "recommended": "bg-warning text-dark", "optional": "bg-secondary"}[need]
		label := map[string]string{"required": "Required", "recommended": "Recommended", "optional": "Optional", "": "Not needed"}[need]

		var status gomponents.Node

		if r.path != "" {
			status = html.Div(
				html.Span(html.Class("badge bg-success me-1"), gomponents.Text("Found")),
				html.Code(html.Class("small"), gomponents.Text(r.path)),
				gomponents.If(
					r.version != "",
					html.Div(html.Class("small text-muted"), gomponents.Text(r.version)),
				),
			)
		} else {
			if need == "required" || need == "recommended" {
				missing = append(missing, r.tool.label)
			}

			status = html.Div(
				html.Span(html.Class("badge bg-danger me-1"), gomponents.Text("Missing")),
				html.Span(
					html.Class("small text-muted"),
					gomponents.Text(logger.JoinStrings("install package ", r.tool.pkg)),
				),
				gomponents.If(r.hint != "", html.Div(
					html.Class("small"),
					gomponents.Text(
						"Found ",
					),
					html.Code(gomponents.Text(r.hint)),
					gomponents.Text(" — enter it in the field to use it."),
				)),
			)
		}

		field := html.Span(
			html.Class("small text-muted"),
			gomponents.Text("next to ffprobe, else PATH"),
		)

		switch {
		case r.tool.fixed != "":
			field = html.Span(
				html.Class("small text-muted"),
				gomponents.Text(logger.JoinStrings("in the program's folder: ", r.tool.fixed)),
			)

		case r.tool.pathOnly:
			field = html.Span(
				html.Class("small text-muted"),
				gomponents.Text(
					logger.JoinStrings(
						"on the PATH (",
						logger.JoinStringsSep(append([]string{r.tool.bin}, r.tool.alts...), " or "),
						")",
					),
				),
			)

		case !r.tool.derived:
			placeholder := logger.JoinStrings(r.tool.bin, " (on the PATH)")
			switch {
			case r.tool.fileOK:
				placeholder = logger.JoinStrings("folder or path of ", r.tool.bin, " (empty: PATH)")
			case r.tool.folder:
				placeholder = logger.JoinStrings("folder of ", r.tool.bin, " (empty: PATH)")
			}

			field = html.Input(
				html.Type("text"),
				html.Class("form-control form-control-sm"),
				html.Name(logger.JoinStrings("wizard_tool_", r.tool.key)),
				html.Value(wizardToolFieldValue(r)),
				html.Placeholder(placeholder),
			)
		}

		rows = append(rows, html.Tr(
			html.Td(
				html.Strong(gomponents.Text(r.tool.label)),
				html.Div(
					html.Span(
						html.Class(logger.JoinStrings("badge ", badge)),
						gomponents.Text(label),
					),
				),
			),
			html.Td(html.Class("small"), gomponents.Text(why)),
			html.Td(status),
			html.Td(html.Style("min-width:14rem"), field),
		))
	}

	summary := renderAlert("All required and recommended tools were found.", "success")
	if len(missing) > 0 {
		summary = renderAlert(
			logger.JoinStrings("Missing: ", logger.JoinStringsSep(
				missing,
				", ",
			), ". Install them (the Docker image has them all) or enter where they are, then Check again."),
			"warning",
		)
	}

	return html.Div(
		html.ID("wizardToolTable"),
		gomponents.Raw(summary),
		html.Div(
			html.Class("table-responsive"),
			html.Table(
				html.Class("table table-sm align-middle"),
				html.THead(
					html.Tr(
						html.Th(gomponents.Text("Tool")),
						html.Th(gomponents.Text("Needed for")),
						html.Th(gomponents.Text("Status")),
						html.Th(gomponents.Text("Path")),
					),
				),
				html.TBody(gomponents.Group(rows)),
			),
		),
	)
}

// wizardRenderDevices are the GPU render nodes for the player's hardware
// acceleration (VA-API, Quick Sync).
func wizardRenderDevices() []string {
	devs, _ := filepath.Glob("/dev/dri/renderD*")
	return devs
}

func renderWizardStepTools(
	csrfToken string,
	state wizardState,
	values map[string]string,
) gomponents.Node {
	g := config.GetSettingsGeneral()
	if g == nil {
		g = &config.GeneralConfig{}
	}

	hw, dev := g.PlayerHWAccel, g.PlayerHWDevice
	if hw == "" {
		hw = "none"
	}

	devs := wizardRenderDevices()
	if dev == "" && len(devs) > 0 {
		dev = devs[0]
	}

	devNote := "No GPU render device (/dev/dri/renderD*) was found: VA-API and Quick Sync need one passed into the container; NVIDIA's NVENC needs the NVIDIA container runtime (--runtime=nvidia). Else keep \"none\" (CPU)."
	if len(devs) > 0 {
		devNote = logger.JoinStrings("GPU render device found: ", logger.JoinStringsSep(
			devs,
			", ",
		), ". VA-API suits AMD and Intel, Quick Sync Intel only, NVENC NVIDIA; auto tests them and takes the first that works. A failing GPU falls back to the CPU.")
	}

	opt := func(v, label string) gomponents.Node {
		return html.Option(
			html.Value(v),
			gomponents.If(v == hw, html.Selected()),
			gomponents.Text(label),
		)
	}

	return html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-toolbox",
			fmt.Sprintf("Step %d: System Tools", wizStepTools),
			"External programs the downloader runs. Required ones must be there for downloads to be checked and organized; the others add features.",
		),
		html.Form(
			html.Class("config-form"),
			html.ID("wizardStepForm"),
			renderWizardToolTable(context.Background(), state, values),
			gomponents.If(
				wizardAnyKind(wizardMediaKinds(state), "video"),
				html.Div(html.Class("row g-2 mt-2"),
					html.H6(html.Class("mb-0"), gomponents.Text("Player: hardware acceleration")),
					html.P(html.Class("small text-muted mb-1"), gomponents.Text(devNote)),
					html.Div(
						html.Class("col-md-4"),
						html.Label(
							html.Class("form-label small"),
							html.For("wizardHW"),
							gomponents.Text("Video conversion"),
						),
						html.Select(
							html.Class("form-select form-select-sm"),
							html.ID("wizardHW"),
							html.Name("wizard_player_hwaccel"),
							opt(
								"none",
								"none (CPU)",
							),
							opt("auto", "auto (the first GPU encoder that works)"),
							opt("vaapi", "VA-API (AMD, Intel)"),
							opt("qsv", "Quick Sync (Intel)"),
							opt("nvenc", "NVENC (NVIDIA)"),
						),
					),
					html.Div(
						html.Class("col-md-4"),
						html.Label(
							html.Class("form-label small"),
							html.For("wizardHWDev"),
							gomponents.Text("GPU device"),
						),
						html.Input(
							html.Type("text"),
							html.Class("form-control form-control-sm"),
							html.ID("wizardHWDev"),
							html.Name(
								"wizard_player_device",
							),
							html.Value(dev),
							html.Placeholder("/dev/dri/renderD128"),
						),
					),
				),
			),
			html.Div(
				html.Class("form-group submit-group mt-3"),
				html.Button(
					html.Class("btn btn-outline-info me-2"),
					html.Type("button"),
					gomponents.Text("Check again"),
					hx.Post(
						"/admin/wizard/test/tools",
					),
					hx.Target("#wizardToolTable"),
					hx.Swap("outerHTML"),
					hx.Include(
						"#wizardStepForm, #wizardCarry",
					),
					hx.Headers(wizardCSRFHeader(csrfToken)),
				),
				wizardSaveButton(wizStepTools, csrfToken),
				wizardNextButton(wizStepTools, "Skip"),
			),
		),
	)
}

// wizardToolValues are the tool paths of the form.
func wizardToolValues(c *gin.Context) map[string]string {
	values := make(map[string]string)
	items := wizardTools

	for itemIndex := range items {
		t := items[itemIndex]
		if t.derived || t.pathOnly {
			continue
		}

		if v, ok := c.GetPostForm(logger.JoinStrings("wizard_tool_", t.key)); ok {
			values[t.key] = strings.TrimSpace(v)
		}
	}

	return values
}

// HandleWizardCheckTools checks the tools with the paths entered, without
// saving (/admin/wizard/test/tools).
func HandleWizardCheckTools(c *gin.Context) {
	_ = c.Request.ParseForm()

	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		renderComponentToString(
			renderWizardToolTable(c.Request.Context(), readWizardState(c), wizardToolValues(c)),
		),
	)
}

func wizardSaveToolsStep(c *gin.Context) string {
	g := config.GetSettingsGeneral()
	if g == nil {
		return renderAlert("Configuration not loaded.", "danger")
	}

	updated := *g

	for key, v := range wizardToolValues(c) {
		items := wizardTools
		for itemIndex := range items {
			t := items[itemIndex]
			if t.key == key && t.set != nil {
				t.set(&updated, v)
			}
		}
	}

	if hw, ok := c.GetPostForm("wizard_player_hwaccel"); ok {
		if hw != "auto" && !slices.Contains(hwEncoders, hw) {
			hw = "none"
		}

		updated.PlayerHWAccel = hw
		updated.PlayerHWDevice = strings.TrimSpace(c.PostForm("wizard_player_device"))
	}

	if err := config.UpdateCfgEntryAny(&updated); err != nil {
		return renderAlert(
			logger.JoinStrings("Failed to save the tool settings: ", err.Error()),
			"danger",
		)
	}

	return renderAlert("Tool settings saved.", "success")
}

// wizardInitImdbPath is where the IMDb job looks for init_imdb (as
// parser.getImdbFilename).
func wizardInitImdbPath() string {
	return map[bool]string{true: "init_imdb.exe", false: "./init_imdb"}[runtime.GOOS == "windows"]
}

// toolFields are the External Tools settings with a Find button, by their
// wizard tool.
var toolFields = map[string]string{
	"FfprobePath":   "ffprobe",
	"MediainfoPath": "mediainfo",
	"MetaflacPath":  "metaflac",
	"UnrarPath":     "unrar",
	"SevenZipPath":  "7zip",
	"UnzipPath":     "unzip",
	"TarPath":       "tar",
	"RclonePath":    "rclone",
	"YtdlpPath":     "ytdlp",
	"FpcalcPath":    "fpcalc",
}

// HandleFindTool looks for the program of an External Tools setting
// (/admin/findtool: field, value = what the field holds now). It answers the
// value for the field (the folder for ffprobe and MediaInfo), the program
// and its version; nothing is saved.
func HandleFindTool(c *gin.Context) {
	key, ok := toolFields[c.PostForm("field")]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown tool setting"})

		return
	}

	var t wizardTool

	items := wizardTools
	for itemIndex := range items {
		w := items[itemIndex]
		if w.key == key {
			t = w
		}
	}

	path := findToolOnSystem(t, strings.TrimSpace(c.PostForm("value")))
	if path == "" {
		c.JSON(
			http.StatusOK,
			gin.H{
				"found":   false,
				"message": logger.JoinStrings(t.bin, " was not found; install the package ", t.pkg),
			},
		)

		return
	}

	value := path
	if t.folder {
		value = filepath.Dir(path)
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"found":   true,
			"value":   value,
			"path":    path,
			"version": wizardToolVersion(c.Request.Context(), path, t.args),
		},
	)
}

// wizardToolFieldValue is a tool's path field: its setting, else what the
// check found (the folder for ffprobe and MediaInfo, whose setting is the
// program's folder; 7za/7zz for a missing 7z), so saving keeps it.
func wizardToolFieldValue(r wizardToolResult) string {
	if r.setting != "" {
		return r.setting
	}

	found := r.path
	if found == "" {
		found = r.hint
	}

	if found == "" {
		return ""
	}

	if r.tool.folder {
		return filepath.Dir(found)
	}

	return found
}
