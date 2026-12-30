package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The pages of the browser players besides EmulatorJS (games/webplayers.go):
// ScummVM (/games/scummvm/:id/) and Boxedwine
// (/games/boxedwine/:id/). Both load their files relative to the page,
// so each game's page and files share one folder: the player's files, and
// the game's (ScummVM: data/game/..., Boxedwine: game.zip).

// boxedwineAppDir is where Boxedwine mounts the game's zip (C:\files).
const boxedwineAppDir = "/home/username/.wine/dosdevices/c:/files"

// gamePlayerOf is the game of the request when it plays in player, else
// it answers 404.
func gamePlayerOf(c *gin.Context, player string) *database.Game {
	g := gameOf(c)
	if g == nil {
		return nil
	}

	// The game's own player, or one chosen for it (PlayOptions).
	if !slices.ContainsFunc(
		games.PlayOptions(g),
		func(s games.System) bool { return s.Player == player },
	) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	// Cross-origin isolated (Boxedwine's threads): everything same-origin.
	c.Header("Cross-Origin-Opener-Policy", "same-origin")
	c.Header("Cross-Origin-Embedder-Policy", "require-corp")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")

	return g
}

// servePlayerFile sends a file of a player's build; the build may change
// under the same name, so the browser asks each time (mostly 304).
func servePlayerFile(c *gin.Context, local string, err error) {
	if err != nil {
		if errors.Is(err, games.ErrNoFile) {
			c.AbortWithStatus(http.StatusNotFound)
		} else {
			logger.Logtype("warn", 0).Err(err).Msg("Games: player file not available")
			c.String(http.StatusBadGateway, err.Error())
		}

		return
	}

	c.Header("Cache-Control", "private, no-cache")

	switch path.Ext(local) {
	case ".js":
		c.Header("Content-Type", "text/javascript; charset=utf-8")
	case ".wasm":
		c.Header("Content-Type", "application/wasm")
	case ".json":
		c.Header("Content-Type", "application/json")
	case ".css":
		c.Header("Content-Type", "text/css; charset=utf-8")
	default:
		c.Header("Content-Type", "application/octet-stream")
	}

	c.File(local)
}

// HandleGameScummVM serves ScummVM's page and files for a game
// (/games/scummvm/:id/*file): data/ is ScummVM's engine data and
// plugins, data/game/ the game's files.
func HandleGameScummVM(c *gin.Context) {
	g := gamePlayerOf(c, games.PlayerScummVM)
	if g == nil {
		return
	}

	// Emscripten loads plugins from its script's folder plus "/data/...":
	// "…/scummvm/3//data/plugins/libglk.so".
	file := strings.TrimLeft(c.Param("file"), "/")
	ctx := c.Request.Context()

	switch {
	case file == "":
		renderScummVMPage(c, g)
	case file == "scummvm.ini":
		// The settings ScummVM starts with (then kept in the browser).
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte("[scummvm]\n"))
	case file == "data/index.json":
		b, err := games.ScummVMDataIndex(ctx)
		if err != nil {
			servePlayerFile(c, "", err)

			return
		}

		c.Header("Cache-Control", "private, no-cache")
		c.Data(http.StatusOK, "application/json", b)

	case file == "data/game" || strings.HasPrefix(file, "data/game/"):
		serveWebTree(c, g, strings.TrimPrefix(strings.TrimPrefix(file, "data/game"), "/"))
	case file == "scummvm.js" || file == "scummvm.wasm" || strings.HasPrefix(file, "data/"):
		local, err := games.ScummVMFile(ctx, file)
		servePlayerFile(c, local, err)

	default:
		c.AbortWithStatus(http.StatusNotFound)
	}
}

// serveWebTree sends a folder listing (index.json) or a file of the game;
// "@<n>/..." is in version n (WebTree.Versions).
func serveWebTree(c *gin.Context, g *database.Game, rel string) {
	all, err := games.OpenWebTree(g)
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("file", g.Location).
			Msg("Games: game files not readable")
		logger.Media(logger.MediaGames).
			Err(err).
			Str("file", g.Location).
			Msg("game files not readable")
		c.AbortWithStatus(http.StatusInternalServerError)

		return
	}
	defer all.Close()

	t := all

	if v, ok := strings.CutPrefix(rel, "@"); ok {
		n, rest, _ := strings.Cut(v, "/")

		i, err := strconv.Atoi(n)

		vs := all.Versions()
		if err != nil || i < 0 || i >= len(vs) {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		t, rel = all.Within(vs[i]), rest
	}

	c.Header("Cache-Control", "private, max-age=3600")

	if rel == "index.json" || strings.HasSuffix(rel, "/index.json") {
		b, ok := t.Index(strings.TrimSuffix(strings.TrimSuffix(rel, "index.json"), "/"))
		if !ok {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		c.Data(http.StatusOK, "application/json", b)

		return
	}

	r, size, err := t.Open(rel)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}
	defer r.Close()

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	c.Status(http.StatusOK)

	_, _ = io.Copy(c.Writer, r)
}

// playerBar is the top bar of a player page: back to the Games page, the
// game, and more.
func playerBar(g *database.Game, system string, more ...gomponents.Node) gomponents.Node {
	return html.Div(
		html.ID("bar"),
		html.A(
			html.Href(logger.JoinStrings("/games?group=", url.QueryEscape(g.MediaGroup))),
			gomponents.Text(logger.JoinStrings("← ", t("Games"))),
		),
		html.Span(gomponents.Text(logger.JoinStrings(g.Title, " · ", system))),
		gomponents.Group(more),
	)
}

const playerPageCSS = `html,body{margin:0;height:100%;background:#000;color:#ddd;font-family:system-ui,sans-serif}
#bar{position:fixed;top:0;left:0;right:0;z-index:10;display:flex;align-items:center;gap:.75rem;padding:.4rem .75rem;background:rgba(0,0,0,.6);font-size:.9rem;transition:opacity .3s}
#bar a,#bar select{color:#fff;background:transparent;text-decoration:none;border:1px solid #666;border-radius:.3rem;padding:.15rem .6rem;font:inherit}
#bar select option{color:#000}
#bar.idle{opacity:0}`

// renderScummVMPage is ScummVM's page: it starts on a click (sound needs
// one) with the game's folder, which ScummVM detects. A game with several
// versions (?v=) has /data/game point at the chosen one.
func renderScummVMPage(c *gin.Context, g *database.Game) {
	id := strconv.FormatUint(uint64(g.ID), 10)
	base := logger.JoinStrings("/games/scummvm/", id, "/")

	var versions []string

	if t, err := games.OpenWebTree(g); err == nil {
		versions = t.Versions()
		t.Close()
	}

	version, choose := "", gomponents.Node(nil)

	if len(versions) > 0 {
		v, err := strconv.Atoi(c.Query("v"))
		if err != nil || v < 0 || v >= len(versions) {
			v = 0
		}

		version = logger.JoinStrings("/@", strconv.Itoa(v))

		opts := make([]gomponents.Node, 0, len(versions))
		for versionIndex := range versions {
			opts = append(
				opts,
				html.Option(
					html.Value(strconv.Itoa(versionIndex)),
					gomponents.If(versionIndex == v, html.Selected()),
					gomponents.Text(versions[versionIndex]),
				),
			)
		}

		choose = gomponents.If(len(versions) > 1, html.Select(
			html.Title(t("Version to play")),
			gomponents.Attr("onchange", "location.href = location.pathname + '?v=' + this.value"),
			gomponents.Group(opts),
		))
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.TitleEl(gomponents.Text(logger.JoinStrings(g.Title, " · ScummVM"))),
			html.StyleEl(gomponents.Raw(playerPageCSS+`
#canvas{display:block;width:100vw;height:100vh;outline:none}
#start{position:fixed;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:1rem;text-align:center;padding:1rem}
#start button{font:inherit;font-size:1.2rem;padding:.6rem 1.6rem;border-radius:.4rem;border:0;background:#198754;color:#fff;cursor:pointer}
#start p{max-width:36rem;color:#aaa;font-size:.9rem}
#download-modal{display:none;position:fixed;left:50%;top:40%;transform:translate(-50%,-50%);z-index:20;width:min(26rem,90vw);background:#222;border:1px solid #555;border-radius:.4rem;padding:.75rem 1rem;font-size:.85rem}
#download-modal h3{margin:0 0 .5rem;font-size:.95rem;word-break:break-all}
#download-modal-progress{height:.6rem;background:#444;border-radius:.3rem;overflow:hidden}
#download-modal-progress-fill{height:100%;width:0;background:#3b7ddd}
#download-modal p{margin:.4rem 0 0;color:#aaa}`)),
		),
		html.Body(
			playerBar(g, "ScummVM", choose),
			html.Div(
				html.ID("download-modal"),
				html.Div(html.ID("download-modal-title"), html.H3()),
				html.Div(
					html.ID("download-modal-progress"),
					html.Div(html.ID("download-modal-progress-fill")),
				),
				html.P(html.ID("download-modal-progress-text")),
				html.P(html.ID("download-modal-speed-text")),
			),
			html.Div(
				html.ID("start"),
				html.Button(
					html.Type("button"),
					gomponents.Text(logger.JoinStrings("▶ ", t("Start"))),
				),
				html.P(
					gomponents.Text(
						t(
							"ScummVM loads the game's files and the engine it needs on the first start; that can take a while. Saved games stay in this browser.",
						),
					),
				),
			),
			html.Canvas(
				html.ID("canvas"),
				html.TabIndex("-1"),
				gomponents.Attr("oncontextmenu", "event.preventDefault()"),
			),
			html.Script(gomponents.Raw(logger.JoinStrings(gamePlayJS(id), `
(function () {
	// ScummVM fetches its data from /data: here, with /data/game the
	// game's folder (the chosen version).
	var base = `, jsString(base), `, version = `, jsString(version), `, of = window.fetch;
	window.fetch = function (u, o) {
		if (typeof u === 'string' && u.indexOf('/data/') === 0) {
			if (u.indexOf('/data/game/') === 0) { u = '/data/game' + version + u.slice(10); }
			u = base + u.slice(1);
		}
		return of.call(this, u, o);
	};
	// The command line: the game's folder, detected and started.
	if (!location.hash) { history.replaceState(null, '', location.pathname + location.search + '#--path=/data/game --auto-detect'); }
	window.Module = {
		arguments: [],
		canvas: document.getElementById('canvas'),
		print: function (t) { console.log(t); },
		printErr: function (t) { console.error(t); },
		setStatus: function () {},
		onRuntimeInitialized: function () { if (typeof httpHideProgressBar === 'function') { httpHideProgressBar(); } }
	};
	document.querySelector('#start button').addEventListener('click', function () {
		document.getElementById('start').remove();
		var s = document.createElement('script');
		s.src = base + 'scummvm.js';
		document.body.appendChild(s);
		document.getElementById('canvas').focus();
	});
})();`))),
		),
	)).Render(c.Writer)
}

// HandleGameBoxedwine serves Boxedwine's page and files for a game
// (/games/boxedwine/:id/*file; ?exe= the program to start):
// game.zip is the game.
func HandleGameBoxedwine(c *gin.Context) {
	g := gamePlayerOf(c, games.PlayerBoxedwine)
	if g == nil {
		return
	}

	switch file := strings.TrimPrefix(c.Param("file"), "/"); file {
	case "":
		renderBoxedwinePage(c, g)
	case "gmdwin.zip":
		c.Header("Cache-Control", "private, max-age=3600")
		c.Header("Content-Type", "application/zip")

		if _, err := games.WindowsOverlay(g, c.Writer); err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str("file", g.Location).
				Msg("Games: sending the Windows files failed")
			logger.Media(logger.MediaGames).
				Err(err).
				Str("file", g.Location).
				Msg("sending the Windows files failed")
		}

	case "game.zip":
		c.Header("Cache-Control", "private, max-age=3600")

		if games.GameDir(g.Location) == "" {
			c.Header("Content-Type", "application/zip")
			c.File(g.Location)

			return
		}

		c.Header("Content-Type", "application/zip")

		if err := games.BoxedwineGame(g, c.Writer); err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str("file", g.Location).
				Msg("Games: sending the game failed")
			logger.Media(logger.MediaGames).
				Err(err).
				Str("file", g.Location).
				Msg("sending the game failed")
		}

	default:
		local, err := games.BoxedwineFile(c.Request.Context(), file)
		servePlayerFile(c, local, err)
	}
}

// boxedwineShellTag is the script tag of boxedwine-shell.js in Boxedwine's
// page; the game's setup goes right after it.
var boxedwineShellTag = regexp.MustCompile(`<script\s+src="?boxedwine-shell\.js"?\s*></script>`)

// injectBoxedwinePage puts the game's setup after Boxedwine's shell script
// and the bar at the top of the body; false for a page without the shell
// (26R2's page is minified: src=boxedwine-shell.js without quotes).
func injectBoxedwinePage(page, setup, bar []byte) ([]byte, bool) {
	loc := boxedwineShellTag.FindIndex(page)
	if loc == nil {
		return nil, false
	}

	page = slices.Concat(page[:loc[1]], []byte("\n"), setup, page[loc[1]:])

	return bytes.Replace(page, []byte("<body>"), append([]byte("<body>\n"), bar...), 1), true
}

// renderBoxedwinePage is Boxedwine's own page with the game set: its zip,
// the program (and its folder as working folder), started by its Start
// button (sound needs a click).
func renderBoxedwinePage(c *gin.Context, g *database.Game) {
	local, err := games.BoxedwineFile(c.Request.Context(), "boxedwine.html")
	if err != nil {
		servePlayerFile(c, "", err)

		return
	}

	page, err := os.ReadFile(local)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)

		return
	}

	progs := games.WindowsPrograms(g)

	prog := ""
	if len(progs) > 0 {
		prog = progs[0]
	}

	if q := c.Query("exe"); slices.Contains(progs, q) {
		prog = q
	}

	// No program found: Boxedwine shows its desktop.
	program, dir := "", boxedwineAppDir
	if prog != "" {
		program = path.Base(prog)
		if d := path.Dir(prog); d != "." {
			dir = logger.JoinStrings(dir, "/", d)
		}
	}

	id := strconv.FormatUint(uint64(g.ID), 10)

	// The game's own Windows folders: Wine looks for its DLLs there too,
	// and gets the ones installed there in its own (gmdwin.zip).
	env, overlay := "", false
	if dirs := games.WindowsDirs(g); len(dirs) > 0 {
		overlay = true

		for directoryIndex, d := range dirs {
			dirs[directoryIndex] = logger.JoinStrings(`C:\files\`, strings.ReplaceAll(d, "/", `\`))
		}

		env = logger.JoinStrings("WINEPATH=", logger.JoinStringsSep(dirs, ";"))
	}

	var choose gomponents.Node

	if len(progs) > 1 {
		opts := make([]gomponents.Node, 0, len(progs))
		for progIndex := range progs {
			p := progs[progIndex]

			opts = append(
				opts,
				html.Option(
					html.Value(p),
					gomponents.If(p == prog, html.Selected()),
					gomponents.Text(p),
				),
			)
		}

		choose = html.Select(
			html.Title(t("Program to start")),
			gomponents.Attr(
				"onchange",
				"location.search = '?exe=' + encodeURIComponent(this.value)",
			),
			gomponents.Group(opts),
		)
	}

	var bar bytes.Buffer

	_ = gomponents.Group([]gomponents.Node{
		html.StyleEl(gomponents.Raw(playerPageCSS + `
html,body{height:auto}body{padding-top:2.6rem}#bar.idle{opacity:1}`)),
		playerBar(g, "Windows (Boxedwine)", choose),
	}).Render(&bar)

	var setup bytes.Buffer

	_ = html.Script(gomponents.Raw(logger.JoinStrings(gamePlayJS(id), `
var gmdProgram = `, jsString(program), `, gmdWorkDir = `, jsString(dir), `, gmdEnv = `, jsString(env), `, gmdOverlay = `, strconv.FormatBool(overlay), `;
var gmdSetConfiguration = setConfiguration;
setConfiguration = function () {
	gmdSetConfiguration();
	Config.appZipFile = 'game.zip';
	Config.Program = gmdProgram;
	Config.WorkingDir = gmdWorkDir;
	if (gmdEnv) { Config.envProp = gmdEnv; }
	if (gmdOverlay) { Config.extraZipFiles = ['gmdwin.zip']; }
	// 26R2 (Wine 11) asks to install Wine Mono and Gecko unless told not to.
	if (typeof WINE_OVERRIDE_PRESETS !== 'undefined' && !Config.dllOverrides) { Config.dllOverrides = WINE_OVERRIDE_PRESETS.nomono; }
	Config.isAutoRunSet = false;
};
// Wine's log stays hidden unless asked for.
document.addEventListener('DOMContentLoaded', function () {
	var log = document.getElementById('showConsole');
	if (log && log.checked) { log.checked = false; if (typeof toggleConsole === 'function') { toggleConsole(); } }
});`))).Render(&setup)

	page, ok := injectBoxedwinePage(page, setup.Bytes(), bar.Bytes())
	if !ok {
		c.String(http.StatusBadGateway, "boxedwine: unexpected page")

		return
	}

	c.Header("Cache-Control", "private, no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", page)
}
