package api

import (
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// GamesPage is the Games page (/admin/games?group=...).
func GamesPage(c *gin.Context) {
	acc := accessOf(c)
	groups := gameGroups(acc)
	q := gameQueryOf(c.Request.URL.Query(), requestLanguage(c))

	if !slices.Contains(groups, q.Group) && len(groups) > 0 {
		q.Group = groups[0]
	}

	content := html.Div(
		html.Class("alert alert-info"),
		gomponents.Text(
			t(
				"No game collections are set up. An admin adds them under Configuration → Media → Game Groups ([[media.games]]).",
			),
		),
	)

	if len(groups) > 0 {
		content = renderGames(groups, q, acc, getCSRFToken(c))
	}

	renderPageIn(c, t("Games"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(gamesCSS)),
		renderEnhancedPageHeader(
			"fa-solid fa-gamepad",
			t("Games"),
			t("Play the games of your collections in the browser, or download them."),
		),
		content,
		html.Script(
			gomponents.Raw(
				"var gmCsrf = "+jsString(
					getCSRFToken(c),
				)+", gmGroup = "+jsString(
					q.Group,
				)+";\n"+gamesJS,
			),
		),
	))
}

func renderGames(groups []string, q gameQuery, acc *userAccess, csrf string) gomponents.Node {
	tabs := make([]pageTab, 0, len(groups))
	for _, g := range groups {
		tabs = append(tabs, pageTab{
			icon:   "fa-gamepad",
			label:  g,
			href:   "/api/admin/games?group=" + url.QueryEscape(g),
			active: g == q.Group,
		})
	}

	systems := gameSystems(q.Group)
	systemOpts := make([]gomponents.Node, 0, 1+len(systems))

	systemOpts = append(systemOpts, html.Option(html.Value(""), gomponents.Text(t("All systems"))))

	for _, s := range systems {
		label := games.SystemByID(s.Value).Title
		if !games.SystemByID(s.Value).Playable() {
			label += " ⬇"
		}

		systemOpts = append(
			systemOpts,
			html.Option(html.Value(s.Value), gomponents.If(s.Value == q.System, html.Selected()),
				gomponents.Text(label+" ("+strconv.Itoa(s.Count)+")")),
		)
	}

	toggle := func(name, icon, label, title string, on bool) gomponents.Node {
		return gomponents.Group([]gomponents.Node{
			html.Input(
				html.Class("btn-check"),
				html.Type("checkbox"),
				html.Name(name),
				html.Value("1"),
				html.ID("gm_"+name),
				gomponents.If(on, html.Checked()),
			),
			html.Label(
				html.Class("btn btn-sm btn-outline-secondary text-nowrap"),
				html.For("gm_"+name),
				html.Title(title),
				html.I(html.Class("fa-solid "+icon+" me-1")),
				gomponents.Text(label),
			),
		})
	}

	sorts := [][2]string{{"", t("Title")}, {"added", t("Recently added")}, {"year", t("Year")}}
	sortNodes := make([]gomponents.Node, 0, len(sorts))

	for _, s := range sorts {
		sortNodes = append(
			sortNodes,
			html.Option(
				html.Value(s[0]),
				gomponents.If(s[0] == q.Sort, html.Selected()),
				gomponents.Text(s[1]),
			),
		)
	}

	return gomponents.Group([]gomponents.Node{
		// The collections above the panel with the filters and the grid.
		renderLinkTabs(t("Game collections"), tabs, gomponents.Group([]gomponents.Node{
			html.Form(
				html.ID("gmForm"),
				html.Class("card border-0 shadow-sm mb-3"),
				hx.Get("/api/admin/games/grid"),
				hx.Target("#gmGrid"),
				hx.PushURL("false"),
				hx.Trigger(
					"input delay:350ms from:#gmSearch, change",
				),
				gomponents.Attr("onsubmit", "return false"),
				html.Input(html.Type("hidden"), html.Name("group"), html.Value(q.Group)),
				html.Div(
					html.Class("card-body d-flex flex-wrap gap-2 align-items-center"),
					html.Input(
						html.Type("search"),
						html.Class("form-control form-control-sm"),
						html.Style("flex:1 1 12rem;max-width:26rem"),
						html.ID(
							"gmSearch",
						),
						html.Name("q"),
						html.Value(q.Search),
						html.Placeholder(t("Search games…")),
						gomponents.Attr("aria-label", t("Search")),
					),
					html.Select(
						html.Class("form-select form-select-sm"),
						html.Style("width:auto;max-width:18rem"),
						html.Name("system"),
						gomponents.Attr("aria-label", t("System")),
						gomponents.Group(systemOpts),
					),
					html.Select(
						html.Class("form-select form-select-sm"),
						html.Style("width:auto"),
						html.Name("sort"),
						gomponents.Attr("aria-label", t("Sort")),
						gomponents.Group(sortNodes),
					),
					toggle(
						"variants",
						"fa-layer-group",
						t("All variants"),
						t("Every region and revision, not only the best file per game"),
						q.Variants,
					),
					toggle(
						"hidden",
						"fa-triangle-exclamation",
						t("Bad dumps and hacks"),
						t("Also bad dumps, hacks and pirate copies"),
						q.Hidden,
					),
					toggle("fav", "fa-star", t("Favorites"), t("Favorites"), q.Fav),
					html.Span(html.Class("flex-grow-1")),
					gomponents.If(
						acc.Admin(),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-primary"),
							html.ID("gmScanBtn"),
							gomponents.Attr(
								"onclick",
								"gmScan()",
							),
							html.Title(t("Look for new and removed games now")),
							html.I(html.Class("fa-solid fa-rotate me-1")),
							gomponents.Text(t("Scan now")),
						),
					),
				),
			),
			renderGameWantedSection(q.Group, acc, csrf),
			html.Div(html.ID("gmGrid"), renderGameGrid(q)),
		})),
		html.Div(
			html.ID("gmModal"),
			html.Class("modal fade"),
			html.TabIndex("-1"),
			gomponents.Attr("aria-hidden", "true"),
			html.Div(
				html.Class("modal-dialog modal-lg modal-dialog-scrollable"),
				html.Div(html.Class("modal-content"), html.ID("gmModalBody")),
			),
		),
	})
}

// HandleGameGrid answers a page of the grid (/admin/games/grid).
func HandleGameGrid(c *gin.Context) {
	q := gameQueryOf(c.Request.URL.Query(), requestLanguage(c))
	if !slices.Contains(gameGroups(accessOf(c)), q.Group) {
		c.String(http.StatusNotFound, renderAlert(t("Unknown game collection"), "warning"))

		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameGrid(q).Render(c.Writer)
}

// gameSystemColor is a stable color per system for cards without a cover.
func gameSystemColor(system string) string {
	palette := []string{
		"#3b7ddd",
		"#7b4fd6",
		"#d6336c",
		"#e8590c",
		"#2b8a3e",
		"#0c8599",
		"#5c7cfa",
		"#a61e4d",
		"#495057",
		"#c2255c",
	}
	h := 0

	for _, r := range system {
		h = h*31 + int(r)
	}

	return palette[(h%len(palette)+len(palette))%len(palette)]
}

func renderGameGrid(q gameQuery) gomponents.Node {
	rows := gameRows(q)
	nodes := make([]gomponents.Node, 0, len(rows)+2)

	if q.Page == 0 {
		total := gameCount(q)
		if total == 0 {
			return html.P(html.Class("text-muted"), gomponents.Text(t("No games here.")))
		}

		nodes = append(
			nodes,
			html.Div(
				html.Class("small text-muted mb-2 gm-count"),
				gomponents.Text(tf("%d games", total)),
			),
		)
	}

	for i := range rows {
		g := &rows[i]
		id := strconv.FormatUint(uint64(g.ID), 10)
		sys := games.SystemByID(g.System)

		art := html.Div(
			html.Class("gm-ph"),
			html.Style("background:"+gameSystemColor(g.System)),
			html.Span(
				html.Class("gm-ph-sys"),
				gomponents.Text(sys.Title),
			),
			html.Span(html.Class("gm-ph-title"), gomponents.Text(g.Title)),
		)

		if g.Cover != "" {
			art = html.Img(
				html.Src("/api/admin/games/cover/"+id),
				html.Alt(""),
				gomponents.Attr("loading", "lazy"),
				gomponents.Attr(
					"onerror",
					"this.replaceWith(gmPlaceholder(this))",
				),
				html.Data("sys", sys.Title),
				html.Data("title", g.Title),
				html.Data("color", gameSystemColor(g.System)),
			)
		}

		meta := make([]string, 0)
		if g.Region != "" {
			meta = append(meta, g.Region)
		}

		if g.Year > 0 {
			meta = append(meta, strconv.Itoa(g.Year))
		}

		nodes = append(
			nodes,
			html.A(
				html.Class("gm-card"),
				html.Href("#"),
				html.Data("id", id),
				gomponents.Attr("onclick", "return gmOpen("+id+")"),
				html.Div(
					html.Class("gm-art"),
					art,
					gomponents.If(
						games.PlayAs(g).Playable(),
						html.Span(
							html.Class("gm-play"),
							html.Title(t("Playable in the browser")),
							html.I(html.Class("fa-solid fa-play")),
						),
					),
					gomponents.If(g.Favorite, html.I(html.Class("fa-solid fa-star gm-fav"))),
				),
				html.Div(
					html.Class("gm-name text-truncate"),
					html.Title(g.Title),
					gomponents.Text(g.Title),
				),
				html.Div(
					html.Class("gm-meta small text-muted text-truncate"),
					gomponents.Text(strings.Join(append([]string{sys.Title}, meta...), " · ")),
				),
			),
		)
	}

	if len(rows) == gamePageSize {
		next := q.values()
		next.Set("page", strconv.Itoa(q.Page+1))

		nodes = append(
			nodes,
			html.Div(
				html.Class("gm-more"),
				hx.Get("/api/admin/games/grid?"+next.Encode()),
				hx.Trigger("revealed"),
				hx.Swap(
					"outerHTML",
				),
				html.Span(html.Class("spinner-border spinner-border-sm text-secondary")),
			),
		)
	}

	if q.Page > 0 {
		return gomponents.Group(nodes)
	}

	return html.Div(html.Class("gm-grid"), gomponents.Group(nodes))
}

// gameFlagLabels are the flags as shown.
var gameFlagLabels = map[string]string{
	"verified": t(
		"verified dump",
	),
	"bad":         t("bad dump"),
	"hack":        t("hack"),
	"translation": t("translation"),
	"alt":         t("alternative"),
	"pirate": t(
		"pirate copy",
	),
	"overdump":   t("overdump"),
	"fixed":      t("fixed"),
	"beta":       t("beta"),
	"proto":      t("prototype"),
	"demo":       t("demo"),
	"unlicensed": t("unlicensed"),
	"homebrew":   t("homebrew"),
}

// HandleGameItem answers a game's dialog (/admin/games/item/:id).
func HandleGameItem(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	acc := accessOf(c)
	sys := games.SystemByID(g.System)
	play := games.PlayAs(g)

	line := func(v *database.Game, main bool) gomponents.Node {
		id := strconv.FormatUint(uint64(v.ID), 10)

		var badges []gomponents.Node

		for f := range strings.SplitSeq(v.Flags, ",") {
			if f == "" {
				continue
			}

			class := "text-bg-secondary"
			if slices.Contains(games.Hidden, f) {
				class = "text-bg-warning"
			} else if f == "verified" {
				class = "text-bg-success"
			}

			badges = append(
				badges,
				html.Span(
					html.Class("badge "+class+" me-1"),
					gomponents.Text(gameFlagLabels[f]),
				),
			)
		}

		return html.Div(
			html.Class(
				"d-flex flex-wrap gap-2 align-items-center py-1"+map[bool]string{false: " border-top"}[main],
			),
			html.Div(
				html.Class("flex-grow-1 small text-break"),
				html.Div(gomponents.Text(gameFileLabel(v.Location))),
				html.Div(
					html.Class("text-muted"),
					gomponents.Text(
						strings.Join(
							slices.DeleteFunc([]string{v.Region, formatFileSize(v.FileSize)},
								func(s string) bool { return s == "" }),
							" · ",
						),
					),
					gomponents.Group(badges),
				),
			),
			gomponents.If(
				games.PlayAs(v).Playable(),
				html.A(html.Class("btn btn-sm btn-success"), html.Href("/api/admin/games/play/"+id),
					html.I(html.Class("fa-solid fa-play me-1")), gomponents.Text(t("Play"))),
			),
			gomponents.If(
				acc.CanDownload(),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary"),
					html.Href("/api/admin/games/download/"+id),
					gomponents.Attr(
						"download",
					),
					html.Title(t("Download")),
					html.I(html.Class("fa-solid fa-download")),
				),
			),
		)
	}

	variants := gameVariants(g)
	vnodes := make([]gomponents.Node, 0, len(variants))

	for i := range variants {
		vnodes = append(vnodes, line(&variants[i], false))
	}

	cover := html.Div(
		html.Class("gm-ph gm-ph-big"),
		html.Style("background:"+gameSystemColor(g.System)),
		html.Span(
			html.Class("gm-ph-sys"),
			gomponents.Text(sys.Title),
		),
		html.Span(html.Class("gm-ph-title"), gomponents.Text(g.Title)),
	)

	if g.Cover != "" {
		cover = html.Img(
			html.Src("/api/admin/games/cover/"+strconv.FormatUint(uint64(g.ID), 10)),
			html.Alt(""),
			html.Class("rounded shadow-sm"),
			html.Style("width:160px"),
		)
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = gomponents.Group([]gomponents.Node{
		html.Div(
			html.Class("modal-header"),
			html.H5(html.Class("modal-title"), gomponents.Text(g.Title)),
			html.Button(
				html.Type("button"),
				html.Class("btn-close"),
				html.Data("bs-dismiss", "modal"),
				gomponents.Attr("aria-label", t("Close")),
			),
		),
		html.Div(html.Class("modal-body"),
			html.Div(html.Class("d-flex flex-wrap gap-3 mb-3"), cover,
				html.Div(
					html.Class("flex-grow-1"),
					html.Div(
						html.Class("mb-1"),
						html.Span(
							html.Class("badge text-bg-primary me-1"),
							gomponents.Text(sys.Title),
						),
						gomponents.If(
							g.Year > 0,
							html.Span(
								html.Class("badge bg-body-tertiary border text-body me-1"),
								gomponents.Text(strconv.Itoa(g.Year)),
							),
						),
					),
					gomponents.If(
						!play.Playable() && g.System == "windows" && games.LaunchOf(g) != nil,
						html.P(
							html.Class("small text-muted mb-1"),
							gomponents.Text(
								t(
									"This game needs a full Windows 3.1 or is too big for the browser players: download it and play it with its collection.",
								),
							),
						),
					),
					gomponents.If(
						!play.Playable() && (g.System != "windows" || games.LaunchOf(g) == nil),
						html.P(
							html.Class("small text-muted mb-1"),
							gomponents.Text(
								t(
									"This system can’t be played in the browser: download the game and play it with an emulator or on the system.",
								),
							),
						),
					),
					gomponents.If(
						play.Playable() && play.ID != sys.ID,
						html.P(
							html.Class("small text-muted mb-1"),
							gomponents.Text(gamePlayNote(g, play)),
						),
					),
					gomponents.If(
						play.Player == games.PlayerScummVM,
						html.P(
							html.Class("small text-muted mb-1"),
							gomponents.Text(t("Plays in the browser with ScummVM.")),
						),
					),
					gomponents.If(
						play.Player == games.PlayerBoxedwine && games.LaunchOf(g) != nil &&
							games.LaunchOf(g).CD,
						html.P(
							html.Class("small text-warning mb-1"),
							gomponents.Text(
								t(
									"Its collection starts it with a CD, which Boxedwine can't provide: if the game needs the CD to play (not only to install), it won't start.",
								),
							),
						),
					),
					gomponents.If(
						play.Player == games.PlayerBoxedwine,
						html.P(
							html.Class("small text-muted mb-1"),
							gomponents.Text(
								t(
									"Plays in the browser with Boxedwine (Wine): 16- and 32-bit Windows games with GDI or DirectDraw graphics; games that need Direct3D or OpenGL don't start.",
								),
							),
						),
					),
					gomponents.If(
						sys.EJS != "" && games.BiosFile(g.Location) == "" &&
							slices.Contains(
								[]string{
									"psx",
									"segaCD",
									"nds",
									"segaSaturn",
									"3do",
									"jaguar",
									"lynx",
									"pcfx",
								},
								sys.EJS,
							),
						html.P(
							html.Class("small text-warning mb-1"),
							gomponents.Text(
								t(
									"This system usually needs a BIOS: put it as bios/SYSTEM.zip in the system folder.",
								),
							),
						),
					),
					gomponents.If(
						acc.Admin(),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-warning mt-2"),
							gomponents.Attr(
								"onclick",
								"gmFav("+strconv.FormatUint(
									uint64(g.ID),
									10,
								)+", "+strconv.FormatBool(
									!g.Favorite,
								)+")",
							),
							html.I(
								html.Class("fa-solid fa-star me-1"),
							),
							gomponents.Text(
								map[bool]string{true: t("Remove from favorites"), false: t("Add to favorites")}[g.Favorite],
							),
						),
					),
					gomponents.If(
						acc.Admin() && games.CanUnpack(g),
						html.Button(
							html.Type("button"),
							html.ID("gmUnpackBtn"),
							html.Class("btn btn-sm btn-outline-secondary mt-2 ms-1"),
							html.Title(
								t(
									"Unpacks the zip into a folder of its name and deletes the zip; the folder stays one game.",
								),
							),
							gomponents.Attr(
								"onclick",
								"gmUnpack("+strconv.FormatUint(uint64(g.ID), 10)+")",
							),
							html.I(html.Class("fa-solid fa-box-open me-1")),
							gomponents.Text(t("Unpack")),
						),
					),
				)),
			line(g, true),
			gomponents.If(len(vnodes) > 0, html.Details(
				html.Class("mt-2"),
				html.Summary(
					html.Class("small"),
					gomponents.Text(tf("%d other versions", len(vnodes))),
				),
				gomponents.Group(vnodes),
			)),
		),
	}).Render(c.Writer)
}

// gamePlayNote says how a game of another system plays in the browser.
func gamePlayNote(g *database.Game, play games.System) string {
	switch {
	case play.ID == "dos" && games.LaunchOf(g) != nil:
		return t(
			"Plays in the browser with DOSBox, set up as in its collection (with its CD where it needs one).",
		)
	case play.ID == "dos":
		return t("The DOS version of this game plays in the browser with DOSBox.")
	}

	return tf("The %s version of this game plays in the browser.", play.Title)
}

// gameFileLabel is a game's file name; for an unpacked game its folder
// with the main file in it.
func gameFileLabel(location string) string {
	dir := games.GameDir(location)
	if dir == "" {
		return filepath.Base(location)
	}

	rel, _ := filepath.Rel(dir, location)

	return filepath.Base(dir) + string(filepath.Separator) + rel
}

// HandleGamePlay is the emulator page (/admin/games/play/:id): a page of
// its own, without anything from other sites, so it can be cross-origin
// isolated (DOSBox Pure and PPSSPP need threads).
func HandleGamePlay(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	sys := games.PlayAs(g)
	if !sys.Playable() {
		c.String(http.StatusBadRequest, t("This system can’t be played in the browser"))

		return
	}

	id := strconv.FormatUint(uint64(g.ID), 10)

	// ScummVM and Boxedwine load their files relative to their page.
	switch sys.Player {
	case games.PlayerScummVM:
		c.Redirect(http.StatusFound, "/api/admin/games/scummvm/"+id+"/")

		return

	case games.PlayerBoxedwine:
		c.Redirect(http.StatusFound, "/api/admin/games/boxedwine/"+id+"/")

		return
	}

	cfg := map[string]any{
		"EJS_player":     "#game",
		"EJS_core":       sys.EJS,
		"EJS_gameName":   g.Title,
		"EJS_pathtodata": "/api/admin/games/ejs/",
		"EJS_gameUrl":    "/api/admin/games/rom/" + id + "/" + url.PathEscape(games.ROMName(g)),
		"EJS_color":      "#3b7ddd",
		"EJS_threads":    sys.Threads,
		// No copies of cores and games in the browser's IndexedDB: the
		// server's cache is enough, and a stale or broken copy there kept
		// games from starting in one browser only.
		"EJS_disableDatabases": true,
	}
	// No EJS_startOnLoaded: browsers allow sound only after a click on the
	// page, and the emulator started without one stays on a blank screen, so
	// EmulatorJS's Start button starts it.

	if games.BiosFile(g.Location) != "" {
		cfg["EJS_biosUrl"] = "/api/admin/games/bios/" + id
	}

	// A game started by its collection's commands: DOSBox Pure reads them
	// from C:\DOSBOX.CONF.
	forced := map[string]string{}
	if sys.ID == "dos" && games.LaunchOf(g) != nil {
		forced["dosbox_pure_conf"] = "inside"
	}

	vars := make([]string, 0, len(cfg))
	for k, v := range cfg {
		b := jsonValue(v)

		vars = append(vars, "window."+k+" = "+string(b)+";")
	}

	slices.Sort(vars)

	c.Header("Cross-Origin-Opener-Policy", "same-origin")
	c.Header("Cross-Origin-Embedder-Policy", "require-corp")
	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.TitleEl(gomponents.Text(g.Title+" · "+sys.Title)),
			html.StyleEl(
				gomponents.Raw(
					`html,body{margin:0;height:100%;background:#000;color:#ddd;font-family:system-ui,sans-serif}
#bar{position:fixed;top:0;left:0;right:0;z-index:10;display:flex;align-items:center;gap:.75rem;padding:.4rem .75rem;background:rgba(0,0,0,.6);font-size:.9rem;transition:opacity .3s}
#bar a{color:#fff;text-decoration:none;border:1px solid #666;border-radius:.3rem;padding:.15rem .6rem}
#bar.idle{opacity:0}#game{width:100vw;height:100vh}
#diag{position:fixed;left:50%;bottom:1rem;transform:translateX(-50%);z-index:20;max-width:44rem;width:calc(100% - 2rem);background:#2b1d1d;
 border:1px solid #a33;border-radius:.4rem;padding:.75rem 1rem;font-size:.85rem;color:#f5dcdc;display:none}
#diag pre{white-space:pre-wrap;max-height:9rem;overflow:auto;background:#1a1010;padding:.4rem;margin:.5rem 0 0;font-size:.75rem}`,
				),
			),
		),
		html.Body(
			html.Div(
				html.ID("bar"),
				html.A(
					html.Href("/api/admin/games?group="+url.QueryEscape(g.MediaGroup)),
					gomponents.Text("← "+t("Games")),
				),
				html.Span(gomponents.Text(g.Title+" · "+sys.Title)),
			),
			html.Div(html.ID("game")),
			html.Div(html.ID("diag"), html.Role("alert")),
			html.Script(gomponents.Raw(gameDiagJS())),
			html.Script(
				gomponents.Raw(
					strings.Join(vars, "\n")+"\n"+gamePlayJS(id)+"\n"+forceCoreOptionsJS(forced),
				),
			),
			html.Script(html.Src("/api/admin/games/ejs/loader.js")),
		),
	)).Render(c.Writer)
}

// forceCoreOptionsJS sets core options a game needs whatever the browser
// saved: EmulatorJS's EJS_defaultOptions only apply to options it has no
// saved value for, and not at all before it saved any.
func forceCoreOptionsJS(opts map[string]string) string {
	if len(opts) == 0 {
		return ""
	}

	return `window.EJS_ready = function () {
	var em = window.EJS_emulator, opts = ` + string(jsonValue(opts)) + `, orig = em.getCoreSettings.bind(em);
	em.getCoreSettings = function () {
		var s = orig() || '';
		Object.keys(opts).forEach(function (k) {
			s = s.split('\n').filter(function (l) { return l.split(' = ')[0] !== k; }).join('\n');
			if (s && s.slice(-1) !== '\n') { s += '\n'; }
			s += k + ' = "' + opts[k] + '"\n';
		});
		return s;
	};
};`
}

// gamePlayJS reports the play time of game id (/admin/games/played) and
// hides the page's top bar (#bar) while the mouse rests.
func gamePlayJS(id string) string {
	return `var gmdGameID = ` + jsString(id) + `;
var csrf = (document.cookie.match(/(?:^|; )csrf_token=([^;]+)/) || [])[1] || '';
var session = 0, last = Date.now();
function report(final) {
	var body = new URLSearchParams({ id: gmdGameID, session: String(session), seconds: String((Date.now() - last) / 1000), csrf_token: decodeURIComponent(csrf) });
	last = Date.now();
	return fetch('/api/admin/games/played', { method: 'POST', credentials: 'same-origin', body: body, keepalive: !!final,
		headers: { 'X-CSRF-Token': decodeURIComponent(csrf) } }).then(function (r) { return r.json(); }).then(function (d) { session = d.session || session; }).catch(function () {});
}
report();
setInterval(function () { if (!document.hidden) { report(); } else { last = Date.now(); } }, 60000);
window.addEventListener('pagehide', function () { report(true); });
var bar = document.getElementById('bar'), idle;
function wake() { bar.classList.remove('idle'); clearTimeout(idle); idle = setTimeout(function () { bar.classList.add('idle'); }, 3000); }
document.addEventListener('mousemove', wake); wake();`
}

// gameDiagJS collects the errors of the play page and shows them with
// hints when the game doesn't start (WebGL missing, Brave's shields).
func gameDiagJS() string {
	return `(function () {
	var errs = [];
	var oe = console.error;
	console.error = function () { errs.push(Array.prototype.map.call(arguments, String).join(' ')); oe.apply(console, arguments); };
	window.addEventListener('error', function (e) { errs.push((e.message || 'error') + (e.filename ? ' (' + e.filename.split('/').pop() + ')' : '')); });
	window.addEventListener('unhandledrejection', function (e) { errs.push('promise: ' + String(e.reason)); });
	function webgl() { try { var c = document.createElement('canvas'); return !!(c.getContext('webgl2') || c.getContext('webgl')); } catch (e) { return false; } }
	function show() {
		var d = document.getElementById('diag');
		if (d.style.display === 'block') { return; }
		// The emulator writes its own failure (network, core) into its view.
		(document.getElementById('game').innerText || '').split('\\n').forEach(function (l) {
			if (/error|failed/i.test(l) && errs.indexOf(l.trim()) < 0) { errs.push(l.trim()); }
		});
		var hints = [];
		if (!webgl()) { hints.push(` + jsString(t("WebGL is off in this browser: the emulator needs it (hardware acceleration in the browser settings).")) + `); }
		if (navigator.brave) { hints.push(` + jsString(t("Brave: switch off the shields for this site (the lion icon in the address bar) and reload.")) + `); }
		hints.push(` + jsString(t("Reloading the page with Ctrl+Shift+R fetches the emulator anew.")) + `);
		d.innerHTML = '<strong>' + ` + jsString(t("The game didn’t start.")) + ` + '</strong><ul style="margin:.4rem 0 0;padding-left:1.2rem"></ul>';
		hints.forEach(function (h) { var li = document.createElement('li'); li.textContent = h; d.querySelector('ul').appendChild(li); });
		if (errs.length) { var pre = document.createElement('pre'); pre.textContent = errs.slice(-8).join('\n'); d.appendChild(pre); }
		d.style.display = 'block';
	}
	// Watched from the click on Start: not running after 20 s, or the
	// emulator's own failure message, shows the box.
	document.addEventListener('click', function (e) {
		if (!e.target.closest || !e.target.closest('.ejs_start_button')) { return; }
		var t0 = Date.now(), iv = setInterval(function () {
			var em = window.EJS_emulator, txt = (document.getElementById('game').innerText || '');
			if (em && em.started && !/failed/i.test(txt)) { if (Date.now() - t0 > 4000) { clearInterval(iv); } return; }
			if (/failed/i.test(txt) || Date.now() - t0 > 20000) { clearInterval(iv); show(); }
		}, 1000);
	}, true);
})();`
}
