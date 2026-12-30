package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// GamesPage is the Games page (/games?group=...).
func GamesPage(c *gin.Context) {
	acc := accessOf(c)
	groups := gameGroups(acc)
	q := gameQueryOf(c.Request.URL.Query(), requestLanguage(c))

	q.User = accName(acc)

	if !slices.Contains(groups, q.Group) && len(groups) > 0 {
		q.Group = groups[0]
	}

	// The group's filters, sort and page size as the account left them.
	if v, ok := lastGridView(c, "games", q.Group); ok {
		q = gameQueryOf(v, requestLanguage(c))
		q.User = accName(acc)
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
		html.StyleEl(
			gomponents.Raw(
				gamesCSS+ctxMenuCSS+".gm-art .gmd-more{left:.3rem;top:.3rem;right:auto;bottom:auto}",
			),
		),
		renderEnhancedPageHeader(
			"fa-solid fa-gamepad",
			t("Games"),
			t("Play the games of your collections in the browser, or download them."),
		),
		content,
		html.Script(
			gomponents.Raw(
				logger.JoinStrings("var gmCsrf = ", jsString(
					getCSRFToken(c),
				), ", gmGroup = ", jsString(
					q.Group,
				), ", gmAdmin = ", strconv.FormatBool(acc.Admin()), ", gmDownload = ", strconv.FormatBool(acc.mayDownloadGroup(logger.JoinStrings(config.GamePrefix, q.Group))), ";\n"+ctxMenuJS+gamesJS+gameMenuJS),
			),
		),
	))
}

func renderGames(groups []string, q gameQuery, acc *userAccess, csrf string) gomponents.Node {
	tabs := make([]pageTab, 0, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]

		tabs = append(tabs, pageTab{
			icon:   "fa-gamepad",
			label:  collectionDisplayName(config.GetSettingsGame(g), g),
			href:   logger.JoinStrings("/games?group=", url.QueryEscape(g)),
			active: g == q.Group,
		})
	}

	ageOpts := make([]gomponents.Node, 0, 1+len(gameAges))

	ageOpts = append(ageOpts, html.Option(html.Value(""), gomponents.Text(t("Any age rating"))))

	for aIndex := range gameAges {
		ageOpts = append(
			ageOpts,
			html.Option(
				html.Value(strconv.Itoa(gameAges[aIndex])),
				gomponents.If(gameAges[aIndex] == q.Age, html.Selected()),
				gomponents.Text(tf("Up to %d years", gameAges[aIndex])),
			),
		)
	}

	yearInput := func(name, label string, v int) gomponents.Node {
		val := ""
		if v > 0 {
			val = strconv.Itoa(v)
		}

		return html.Input(
			html.Type(
				"number",
			),
			html.Class("form-control form-control-sm"),
			html.Style("width:6.5rem"),
			html.Name(
				name,
			),
			html.Value(val),
			html.Min("1970"),
			html.Max("2100"),
			html.Placeholder(label),
			gomponents.Attr("aria-label", label),
		)
	}

	toggle := func(name, icon, label, title string, on bool) gomponents.Node {
		return gomponents.Group([]gomponents.Node{
			html.Input(
				html.Class("btn-check"),
				html.Type("checkbox"),
				html.Name(name),
				html.Value("1"),
				html.ID(logger.JoinStrings("gm_", name)),
				gomponents.If(on, html.Checked()),
			),
			html.Label(
				html.Class("btn btn-sm btn-outline-secondary text-nowrap"),
				html.For(logger.JoinStrings("gm_", name)),
				html.Title(title),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
				gomponents.Text(label),
			),
		})
	}

	sorts := [][2]string{{"", t("Title")}, {"added", t("Recently added")}, {"year", t("Year")}}
	sortNodes := make([]gomponents.Node, 0, len(sorts))

	for sIndex := range sorts {
		s := &sorts[sIndex]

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
				html.Class("card border-0 shadow-sm mb-3 gmd-mbar"),
				html.Data("gmd-skip", "sort"),
				hx.Get("/games/grid"),
				hx.Target("#gmGrid"),
				hx.PushURL("false"),
				hx.Trigger(
					"input delay:350ms from:#gmSearch, change",
				),
				gomponents.Attr("onsubmit", "return false"),
				html.Input(html.Type("hidden"), html.Name("group"), html.Value(q.Group)),
				html.Input(
					html.Type("hidden"),
					html.Name("size"),
					html.ID("gmSize"),
					html.Value(q.sizeParam()),
				),
				html.Div(
					html.Class("card-body d-flex flex-wrap gap-2 align-items-center"),
					html.Input(
						html.Type("search"),
						html.Class("form-control form-control-sm gmd-msearch"),
						html.Style("flex:1 1 12rem;max-width:26rem"),
						html.ID(
							"gmSearch",
						),
						html.Name("q"),
						html.Value(q.Search),
						html.Placeholder(t("Search games…")),
						gomponents.Attr("aria-label", t("Search")),
					),
					filterBarToggles("btn-sm"),
					html.Div(html.Class("gmd-mcontents gmd-mf"),
						gameSystemSelect(q, false),
						gameGenreSelect(q, false),
						yearInput("year_from", t("From year"), q.YearFrom),
						yearInput("year_to", t("To year"), q.YearTo),
						html.Select(
							html.Class("form-select form-select-sm"),
							html.Style("width:auto"),
							html.Name("age"),
							gomponents.Attr("aria-label", t("Age rating")),
							gomponents.Group(ageOpts),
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
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary text-nowrap"),
							html.Title(
								t(
									"Clear the search and all filters, and sort by the default again",
								),
							),
							gomponents.Attr("onclick", "gmResetFilters()"),
							html.I(html.Class("fa-solid fa-filter-circle-xmark me-1")),
							gomponents.Text(t("Reset filters")),
						),
					),
					html.Span(html.Class("flex-grow-1")),
					html.Div(html.Class("gmd-mcontents gmd-mt"),
						gomponents.If(
							acc.Admin(),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-sm btn-outline-secondary"),
								html.Title(t("Select several games")),
								gomponents.Attr("onclick", "gmSelectMode(true)"),
								html.I(html.Class("fa-solid fa-check-double me-1")),
								gomponents.Text(t("Select")),
							),
						),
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
			),
			renderGameWantedSection(q.Group, acc, csrf),
			gomponents.If(acc.Admin(), html.Div(
				html.ID("gmSelBar"),
				html.Class("gm-selbar d-none"),
				html.Span(html.Class("fw-semibold me-2 gm-selcount")),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-light"),
					gomponents.Attr("onclick", "gmSelAll()"),
					gomponents.Text(t("All on this page")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-danger"),
					gomponents.Attr("onclick", "gmDelSelected()"),
					html.I(html.Class("fa-solid fa-trash me-1")),
					gomponents.Text(t("Delete")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-light text-white border-white"),
					gomponents.Attr("onclick", "gmSelectMode(false)"),
					gomponents.Text(t("Done")),
				),
			)),
			html.Div(
				html.ID("gmGrid"),
				html.Data("url", logger.JoinStrings("/games/grid?", q.values().Encode())),
				renderGameGrid(q),
			),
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

// gameSystemSelect is the system filter with the games per system that
// match the other filters; oob: sent along with a grid page, it replaces the
// form's (hx-swap-oob).
func gameSystemSelect(q gameQuery, oob bool) gomponents.Node {
	systems := gameSystems(q)
	items := q.System

	for itemIndex := range items {
		s := items[itemIndex]
		if !slices.ContainsFunc(systems, func(f photoFacet) bool { return f.Value == s }) {
			systems = append([]photoFacet{{Value: s}}, systems...)
		}
	}

	opts := make([][2]string, 0, len(systems))
	counts := make([]int, 0, len(systems))

	for systemIndex := range systems {
		s := systems[systemIndex]
		label := games.SystemByID(s.Value).Title

		if !games.SystemByID(s.Value).Playable() {
			label = logger.JoinStrings(label, " ⬇")
		}

		opts = append(opts, [2]string{s.Value, label})
		counts = append(counts, s.Count)
	}

	return multiPick{
		id:    "gmSel-system",
		style: "max-width:18rem",
		name:  "system",
		any:   t("All systems"),
		title: t(
			"Several: games of any of them",
		),
		chosen: q.System,
		opts:   opts,
		counts: counts,
		oob:    oob,
	}.node()
}

// gameGenreSelect is the genre filter like gameSystemSelect; hidden while
// no game has a genre.
func gameGenreSelect(q gameQuery, oob bool) gomponents.Node {
	genres := gameGenres(q)
	items := q.Genre

	for itemIndex := range items {
		g := items[itemIndex]
		if !slices.ContainsFunc(
			genres,
			func(f photoFacet) bool { return strings.EqualFold(f.Value, g) },
		) {
			genres = append([]photoFacet{{Value: g}}, genres...)
		}
	}

	opts := make([][2]string, 0, len(genres))
	counts := make([]int, 0, len(genres))

	for genreIndex := range genres {
		g := genres[genreIndex]

		opts = append(opts, [2]string{g.Value, g.Value})
		counts = append(counts, g.Count)
	}

	class := ""
	if len(genres) == 0 {
		class = "d-none"
	}

	return multiPick{
		id:    "gmSel-genre",
		class: class,
		style: "max-width:14rem",
		name:  "genre",
		any:   t("All genres"),
		title: t(
			"Several: games of any of them",
		),
		chosen: q.Genre,
		opts:   opts,
		counts: counts,
		oob:    oob,
	}.node()
}

// HandleGameGrid answers a page of the grid (/games/grid).
func HandleGameGrid(c *gin.Context) {
	q := gameQueryOf(c.Request.URL.Query(), requestLanguage(c))

	q.User = accName(accessOf(c))

	if !slices.Contains(gameGroups(accessOf(c)), q.Group) {
		c.String(http.StatusNotFound, renderAlert(t("Unknown game collection"), "warning"))

		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameGrid(q).Render(c.Writer)

	// The filters' choices follow the search and the other filters.
	if c.GetHeader("HX-Request") != "" {
		_ = gameSystemSelect(q, true).Render(c.Writer)
		_ = gameGenreSelect(q, true).Render(c.Writer)
	}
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
	total := gameCount(q)
	if total == 0 {
		return html.P(html.Class("text-muted"), gomponents.Text(t("No games here.")))
	}

	// A page past the end (fewer games after a filter): the last one.
	if q.Size > 0 && (q.Page-1)*q.Size >= total {
		q.Page = (total + q.Size - 1) / q.Size
	}

	rows := gameRows(q)
	nodes := make([]gomponents.Node, 0, len(rows))

	for rowIndex := range rows {
		g := &rows[rowIndex]
		id := strconv.FormatUint(uint64(g.ID), 10)
		sys := games.SystemByID(g.System)

		art := html.Div(
			html.Class("gm-ph"),
			html.Style(logger.JoinStrings("background:", gameSystemColor(g.System))),
			html.Span(
				html.Class("gm-ph-sys"),
				gomponents.Text(sys.Title),
			),
			html.Span(html.Class("gm-ph-title"), gomponents.Text(g.Title)),
		)

		if g.Cover != "" {
			art = html.Img(
				html.Src(logger.JoinStrings("/games/cover/", id)),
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

		// The players the game starts in, for its menu (key, name).
		opts := games.PlayOptions(g)
		plays := make([][2]string, 0, len(opts))

		for optIndex := range opts {
			o := opts[optIndex]

			plays = append(plays, [2]string{o.Key(), o.PlayerTitle()})
		}

		nodes = append(
			nodes,
			html.A(
				html.Class("gm-card"),
				html.Href("#"),
				html.Data("id", id),
				html.Data("title", g.Title),
				gomponents.If(g.Favorite, html.Data("fav", "1")),
				html.Data("play", string(jsonValue(plays))),
				gomponents.Attr(
					"onclick",
					logger.JoinStrings("return gmCardClick(this, ", id, ")"),
				),
				html.Div(
					html.Class("gm-art"),
					art,
					html.Span(html.Class("gm-check"), html.I(html.Class("fa-solid fa-check"))),
					gomponents.If(
						games.PlayAs(g).Playable(),
						html.Span(
							html.Class("gm-play"),
							html.Title(t("Playable in the browser")),
							html.I(html.Class("fa-solid fa-play")),
						),
					),
					gomponents.If(g.Favorite, html.I(html.Class("fa-solid fa-star gm-fav"))),
					html.Button(
						html.Type("button"),
						html.Class("gmd-more"),
						html.Title(t("More")),
						gomponents.Attr("aria-label", t("More")),
						gomponents.Attr("aria-haspopup", "menu"),
						gomponents.Attr("onclick", "gmMenuButton(this, event)"),
						html.I(html.Class("fa-solid fa-ellipsis-vertical")),
					),
				),
				html.Div(
					html.Class("gm-name text-truncate"),
					html.Title(g.Title),
					gomponents.Text(g.Title),
				),
				html.Div(
					html.Class("gm-meta small text-muted text-truncate"),
					gomponents.Text(
						logger.JoinStringsSep(append([]string{sys.Title}, meta...), " · "),
					),
				),
			),
		)
	}

	return gomponents.Group([]gomponents.Node{
		gameCountLine(q, total),
		gamePager(q, total, true),
		html.Div(html.Class("gm-grid"), gomponents.Group(nodes)),
		gamePager(q, total, false),
	})
}

// gameCountLine is "123 games" with the per-page choice (gmSetPageSize).
func gameCountLine(q gameQuery, total int) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(libPageSizes)+1)
	if !slices.Contains(libPageSizes, q.Size) {
		opts = append(
			opts,
			html.Option(html.Value(q.sizeParam()), html.Selected(), gomponents.Text(q.sizeParam())),
		)
	}

	for nIndex := range libPageSizes {
		v, label := strconv.Itoa(libPageSizes[nIndex]), strconv.Itoa(libPageSizes[nIndex])
		if libPageSizes[nIndex] == 0 {
			v, label = "all", t("All")
		}

		opts = append(
			opts,
			html.Option(
				html.Value(v),
				gomponents.If(libPageSizes[nIndex] == q.Size, html.Selected()),
				gomponents.Text(label),
			),
		)
	}

	return html.Div(html.Class("d-flex align-items-center gap-2 text-muted small mb-2"),
		gomponents.Text(tf("%d games", total)),
		html.Span(gomponents.Text("·")),
		html.Label(html.For("gmPageSize"), gomponents.Text(t("Per page"))),
		html.Select(html.Class("form-select form-select-sm w-auto"), html.ID("gmPageSize"),
			gomponents.Attr("onchange", "gmSetPageSize(this.value)"), gomponents.Group(opts)))
}

// gamePager is the pager above (top: without the page line) or below the
// games.
func gamePager(q gameQuery, total int, top bool) gomponents.Node {
	if q.Size == 0 {
		return nil
	}

	return pagerNav(q.Page, (total+q.Size-1)/q.Size, top, func(page int) []gomponents.Node {
		v := q

		v.Page = page

		return []gomponents.Node{
			html.Class("page-link"), html.Href("#"),
			hx.Get(logger.JoinStrings("/games/grid?", v.values().Encode())), hx.Target("#gmGrid"),
			hx.Swap("innerHTML show:#gmGrid:top"),
		}
	})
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

// HandleGameItem answers a game's dialog (/games/item/:id).
func HandleGameItem(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	acc := accessOf(c)
	sys := games.SystemByID(g.System)
	play := games.PlayAs(g)

	g.Favorite = itemFavoriteSet(new(accName(acc)), new(favGamesKey))[g.ID]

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
					html.Class(logger.JoinStrings("badge ", class, " me-1")),
					gomponents.Text(gameFlagLabels[f]),
				),
			)
		}

		return html.Div(
			html.Class(
				logger.JoinStrings(
					"d-flex flex-wrap gap-2 align-items-center py-1",
					map[bool]string{false: " border-top"}[main],
				),
			),
			html.Div(
				html.Class("flex-grow-1 small text-break"),
				html.Div(gomponents.Text(gameFileLabel(v.Location))),
				html.Div(
					html.Class("text-muted"),
					gomponents.Text(
						logger.JoinStringsSep(
							slices.DeleteFunc([]string{v.Region, formatFileSize(v.FileSize)},
								func(s string) bool { return s == "" }),
							" · ",
						),
					),
					gomponents.Group(badges),
				),
			),
			gamePlayButton(v, id),
			gomponents.If(
				acc.mayDownloadGroup(logger.JoinStrings(config.GamePrefix, v.MediaGroup)),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary"),
					html.Href(logger.JoinStrings("/games/download/", id)),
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

	for variantIndex := range variants {
		vnodes = append(vnodes, line(&variants[variantIndex], false))
	}

	cover := html.Div(
		html.Class("gm-ph gm-ph-big"),
		html.Style(logger.JoinStrings("background:", gameSystemColor(g.System))),
		html.Span(
			html.Class("gm-ph-sys"),
			gomponents.Text(sys.Title),
		),
		html.Span(html.Class("gm-ph-title"), gomponents.Text(g.Title)),
	)

	if g.Cover != "" {
		cover = html.Img(
			html.Src(logger.JoinStrings("/games/cover/", strconv.FormatUint(uint64(g.ID), 10))),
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
			gomponents.Raw(c.GetString(gameItemNote)),
			html.Div(html.Class("d-flex flex-wrap gap-3 mb-3"), cover,
				html.Div(
					html.Class("flex-grow-1"),
					html.Div(
						html.Class("mb-1"),
						html.Span(
							html.Class("badge text-bg-primary me-1"),
							gomponents.Text(sys.Title),
						),
						gameDateBadge(g),
						gomponents.If(g.AgeRating != "", html.Span(
							html.Class("badge text-bg-warning me-1"),
							html.Title(t("Age rating")),
							gomponents.Text(g.AgeRating),
						)),
					),
					gomponents.If(
						g.Genres != "",
						html.Div(html.Class("mb-1"), gameGenreBadges(g.Genres)),
					),
					gomponents.If(g.Summary != "", html.P(
						html.Class("small mb-2"),
						html.Style("max-height:12rem;overflow-y:auto;white-space:pre-line"),
						gomponents.Text(g.Summary),
					)),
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
					// The account's own favorites.
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm btn-outline-warning mt-2"),
						gomponents.Attr(
							"onclick",
							logger.JoinStrings("gmFav(", strconv.FormatUint(
								uint64(g.ID),
								10,
							), ", ", strconv.FormatBool(
								!g.Favorite,
							), ")"),
						),
						html.I(
							html.Class("fa-solid fa-star me-1"),
						),
						gomponents.Text(
							map[bool]string{true: t("Remove from favorites"), false: t("Add to favorites")}[g.Favorite],
						),
					),
					gomponents.If(
						acc.Admin(),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary mt-2 ms-1"),
							html.Title(
								t(
									"Asks IGDB or TheGamesDB again for genres, description, release date, age rating and cover",
								),
							),
							hx.Post(
								logger.JoinStrings(
									"/games/meta/",
									strconv.FormatUint(uint64(g.ID), 10),
								),
							),
							hx.Target("#gmModalBody"),
							hx.Swap("innerHTML"),
							html.I(html.Class("fa-solid fa-circle-info me-1")),
							gomponents.Text(t("Look up details")),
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
								logger.JoinStrings(
									"gmUnpack(",
									strconv.FormatUint(uint64(g.ID), 10),
									")",
								),
							),
							html.I(html.Class("fa-solid fa-box-open me-1")),
							gomponents.Text(t("Unpack")),
						),
					),
					gomponents.If(
						acc.Admin(),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-danger mt-2 ms-1"),
							html.Title(
								t(
									"Deletes the game's file (an unpacked game's folder) from the disk",
								),
							),
							gomponents.Attr(
								"onclick",
								logger.JoinStrings("gmDelete(", strconv.FormatUint(
									uint64(g.ID),
									10,
								), ", ", jsString(
									g.Title,
								), ")"),
							),
							html.I(html.Class("fa-solid fa-trash me-1")),
							gomponents.Text(t("Delete")),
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

// gameDateBadge is the release date (else the year of the file name).
func gameDateBadge(g *database.Game) gomponents.Node {
	text := g.ReleaseDate
	if text == "" && g.Year > 0 {
		text = strconv.Itoa(g.Year)
	}

	if text == "" {
		return nil
	}

	return html.Span(
		html.Class("badge bg-body-tertiary border text-body me-1"),
		html.Title(t("Released")),
		gomponents.Text(text),
	)
}

// gameGenreBadges are the genres, each a filter of the grid.
func gameGenreBadges(genres string) gomponents.Node {
	var nodes []gomponents.Node

	for g := range strings.SplitSeq(genres, ",") {
		if g = strings.TrimSpace(g); g == "" {
			continue
		}

		nodes = append(nodes, html.A(
			html.Href("#"),
			html.Class("badge text-bg-info text-decoration-none me-1"),
			gomponents.Attr("onclick", logger.JoinStrings("return gmGenre(", jsString(g), ")")),
			gomponents.Text(g),
		))
	}

	return gomponents.Group(nodes)
}

// gameItemNote is the context key of a note above the details.
const gameItemNote = "gmItemNote"

// HandleGameMeta looks a game up again and answers its details
// (/games/meta/:id, admins).
func HandleGameMeta(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()

	switch err := games.LookupGame(ctx, &g.ID); {
	case errors.Is(err, games.ErrNoMetaSource):
		c.Set(
			gameItemNote,
			renderAlert(
				t("Set up IGDB or TheGamesDB in the General configuration (Games) first."),
				"warning",
			),
		)

	case err != nil:
		c.Set(gameItemNote, renderAlert(err.Error(), "danger"))
	default:
		if n, _ := database.GetGame(&g.ID); n != nil && n.MetaState != database.GameMetaFound {
			c.Set(gameItemNote, renderAlert(t("IGDB and TheGamesDB don't know this game."), "info"))
		}
	}

	HandleGameItem(c)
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

	return logger.JoinStrings(filepath.Base(dir), string(filepath.Separator), rel)
}

// gamePlayButton is a game file's Play button (its automatic player) with
// the other players it may start in (PlayOptions) as a dropdown; nil when
// it doesn't play in the browser.
func gamePlayButton(g *database.Game, id string) gomponents.Node {
	opts := games.PlayOptions(g)
	if len(opts) == 0 {
		return nil
	}

	play := html.A(
		html.Class("btn btn-sm btn-success"),
		html.Href(logger.JoinStrings("/games/play/", id)),
		html.Title(tf("Play with %s", opts[0].PlayerTitle())),
		html.I(html.Class("fa-solid fa-play me-1")),
		gomponents.Text(t("Play")),
	)

	if len(opts) == 1 {
		return play
	}

	items := make([]gomponents.Node, 0, len(opts))
	for optionIndex := range opts {
		o := &opts[optionIndex]

		label := tf("Play with %s", o.PlayerTitle())
		if optionIndex == 0 {
			label = logger.JoinStrings(label, " · ", t("automatic"))
		}

		items = append(items, html.Li(html.A(
			html.Class("dropdown-item"),
			html.Href(logger.JoinStrings("/games/play/", id, "?as=", url.QueryEscape(o.Key()))),
			gomponents.Text(label),
		)))
	}

	return html.Div(
		html.Class("btn-group"),
		play,
		html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-success dropdown-toggle dropdown-toggle-split"),
			gomponents.Attr("data-bs-toggle", "dropdown"),
			gomponents.Attr("aria-expanded", "false"),
			gomponents.Attr("aria-label", t("Play with another emulator")),
		),
		html.Ul(html.Class("dropdown-menu dropdown-menu-end"), gomponents.Group(items)),
	)
}

// HandleGamePlay is the emulator page (/games/play/:id): a page of
// its own, without anything from other sites, so it can be cross-origin
// isolated (DOSBox Pure and PPSSPP need threads).
func HandleGamePlay(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	// ?as= plays it with another player of PlayOptions.
	sys := games.PlayWith(g, c.Query("as"))
	if !sys.Playable() {
		c.String(http.StatusBadRequest, t("This system can’t be played in the browser"))

		return
	}

	id := strconv.FormatUint(uint64(g.ID), 10)

	romQuery := ""
	if c.Query("as") != "" {
		romQuery = logger.JoinStrings("?as=", url.QueryEscape(sys.Key()))
	}

	// ScummVM and Boxedwine load their files relative to their page.
	switch sys.Player {
	case games.PlayerScummVM:
		c.Redirect(http.StatusFound, logger.JoinStrings("/games/scummvm/", id, "/"))

		return

	case games.PlayerBoxedwine:
		c.Redirect(http.StatusFound, logger.JoinStrings("/games/boxedwine/", id, "/"))

		return
	}

	cfg := map[string]any{
		"EJS_player":     "#game",
		"EJS_core":       sys.EJS,
		"EJS_gameName":   g.Title,
		"EJS_pathtodata": "/games/ejs/",
		"EJS_gameUrl": logger.JoinStrings("/games/rom/", id, "/", url.PathEscape(
			games.ROMName(g, sys),
		), romQuery),
		"EJS_color":   "#3b7ddd",
		"EJS_threads": sys.Threads,
		// No copies of cores and games in the browser's IndexedDB: the
		// server's cache is enough, and a stale or broken copy there kept
		// games from starting in one browser only.
		"EJS_disableDatabases": true,
	}
	// No EJS_startOnLoaded: browsers allow sound only after a click on the
	// page, and the emulator started without one stays on a blank screen, so
	// EmulatorJS's Start button starts it.

	if games.BiosFile(g.Location) != "" {
		cfg["EJS_biosUrl"] = logger.JoinStrings("/games/bios/", id)
	}

	// A game started by its collection's commands: DOSBox Pure reads them
	// from C:\DOSBOX.CONF.
	forced := make(map[string]string)
	if sys.ID == "dos" && games.LaunchOf(g) != nil {
		forced["dosbox_pure_conf"] = "inside"
	}

	vars := make([]string, 0, len(cfg))
	for configKey, v := range cfg {
		b := jsonValue(v)

		vars = append(vars, logger.JoinStrings("window.", configKey, " = ", string(b), ";"))
	}

	slices.Sort(vars)

	c.Header("Cross-Origin-Opener-Policy", "same-origin")
	c.Header("Cross-Origin-Embedder-Policy", "require-corp")
	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.TitleEl(gomponents.Text(logger.JoinStrings(g.Title, " · ", sys.Title))),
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
					html.Href(logger.JoinStrings("/games?group=", url.QueryEscape(g.MediaGroup))),
					gomponents.Text(logger.JoinStrings("← ", t("Games"))),
				),
				html.Span(gomponents.Text(logger.JoinStrings(g.Title, " · ", sys.Title))),
			),
			html.Div(html.ID("game")),
			html.Div(html.ID("diag"), html.Role("alert")),
			html.Script(gomponents.Raw(gameDiagJS(id))),
			html.Script(
				gomponents.Raw(
					logger.JoinStrings(
						logger.JoinStringsSep(vars, "\n"),
						"\n",
						gamePlayJS(id),
						"\n",
						forceCoreOptionsJS(forced),
					),
				),
			),
			html.Script(html.Src("/games/ejs/loader.js")),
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

	return logger.JoinStrings(`window.EJS_ready = function () {
	var em = window.EJS_emulator, opts = `, string(jsonValue(opts)), `, orig = em.getCoreSettings.bind(em);
	em.getCoreSettings = function () {
		var s = orig() || '';
		Object.keys(opts).forEach(function (k) {
			s = s.split('\n').filter(function (l) { return l.split(' = ')[0] !== k; }).join('\n');
			if (s && s.slice(-1) !== '\n') { s += '\n'; }
			s += k + ' = "' + opts[k] + '"\n';
		});
		return s;
	};
};`)
}

// gamePlayJS reports the play time of game id (/games/played) and
// hides the page's top bar (#bar) while the mouse rests.
func gamePlayJS(id string) string {
	return logger.JoinStrings(`var gmdGameID = `, jsString(id), `;
var csrf = (document.cookie.match(/(?:^|; )csrf_token=([^;]+)/) || [])[1] || '';
var session = 0, last = Date.now();
function report(final) {
	var body = new URLSearchParams({ id: gmdGameID, session: String(session), seconds: String((Date.now() - last) / 1000), csrf_token: decodeURIComponent(csrf) });
	last = Date.now();
	return fetch('/games/played', { method: 'POST', credentials: 'same-origin', body: body, keepalive: !!final,
		headers: { 'X-CSRF-Token': decodeURIComponent(csrf) } }).then(function (r) { return r.json(); }).then(function (d) { session = d.session || session; }).catch(function () {});
}
report();
setInterval(function () { if (!document.hidden) { report(); } else { last = Date.now(); } }, 60000);
window.addEventListener('pagehide', function () { report(true); });
var bar = document.getElementById('bar'), idle;
function wake() { bar.classList.remove('idle'); clearTimeout(idle); idle = setTimeout(function () { bar.classList.add('idle'); }, 3000); }
document.addEventListener('mousemove', wake); wake();`)
}

// gameDiagJS collects the errors of the play page and shows them with
// hints when the game doesn't start (WebGL missing, Brave's shields).
func gameDiagJS(gameID string) string {
	return logger.JoinStrings(`(function () {
	var gameID = `, jsString(gameID), `;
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
		if (!webgl()) { hints.push(`, jsString(t("WebGL is off in this browser: the emulator needs it (hardware acceleration in the browser settings).")), `); }
		if (navigator.brave) { hints.push(`, jsString(t("Brave: switch off the shields for this site (the lion icon in the address bar) and reload.")), `); }
		hints.push(`, jsString(t("Reloading the page with Ctrl+Shift+R fetches the emulator anew.")), `);
		d.innerHTML = '<strong>' + `, jsString(t("The game didn’t start.")), ` + '</strong><ul style="margin:.4rem 0 0;padding-left:1.2rem"></ul>';
		hints.forEach(function (h) { var li = document.createElement('li'); li.textContent = h; d.querySelector('ul').appendChild(li); });
		if (errs.length) { var pre = document.createElement('pre'); pre.textContent = errs.slice(-8).join('\n'); d.appendChild(pre); }
		d.style.display = 'block';
		// Into the games media log, with the game's file.
		var tok = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		fetch('/account/media-error', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ area: 'games', kind: 'game', id: gameID, message: 'did not start: ' + errs.slice(-8).join(' | ') }),
			headers: { 'X-CSRF-Token': tok ? decodeURIComponent(tok[1]) : '' } }).catch(function () {});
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
})();`)
}
