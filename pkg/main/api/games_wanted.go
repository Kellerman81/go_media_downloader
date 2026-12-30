package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Wanted games: found on IGDB in the Add game dialog, searched on the
// group's indexers, downloaded and moved into the collection (games.SearchWanted,
// games.ImportFinished).

// gameCanWant: the account may add wanted games (admins, accounts that may
// request media).
func gameCanWant(acc *userAccess) bool { return acc.Admin() || acc.CanRequest() }

// igdbConfigured: IGDB credentials are set.
func igdbConfigured() bool {
	g := config.GetSettingsGeneral()
	return g != nil && g.IGDBClientID != "" && g.IGDBClientSecret != ""
}

// gameWantSystems are the systems games of the group can be wanted for:
// those IGDB knows that the group's quality profile accepts (wanted_system).
func gameWantSystems(group string) []games.System {
	g := config.GetSettingsGame(group)
	if g == nil || g.CfgQuality == nil {
		return nil
	}

	var out []games.System

	items := games.Systems()
	for itemIndex := range items {
		s := items[itemIndex]
		if len(igdb.Platforms[s.ID]) > 0 && g.CfgQuality.WantsSystem(s.ID) {
			out = append(out, s)
		}
	}

	slices.SortFunc(out, func(a, b games.System) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})

	return out
}

// gameSystemMakers group the systems of the Add game list by maker (the
// rest: Other).
var gameSystemMakers = []struct {
	label string
	ids   []string
}{
	{"Sony", []string{"psx", "psp", "ps2", "ps3", "ps4", "ps5", "psvita"}},
	{"Microsoft", []string{"xbox", "xbox360", "xboxone", "xboxseries"}},
	{
		"Nintendo",
		[]string{
			"nes",
			"snes",
			"n64",
			"gb",
			"gbc",
			"gba",
			"nds",
			"vb",
			"gc",
			"wii",
			"wiiu",
			"switch",
			"n3ds",
		},
	},
	{
		"Sega",
		[]string{
			"segaMS",
			"segaSG",
			"segaMD",
			"segaGG",
			"segaCD",
			"sega32x",
			"segaSaturn",
			"dreamcast",
		},
	},
	{"Atari", []string{"atari2600", "atari5200", "atari7800", "lynx", "jaguar"}},
	{"Computers", []string{"amiga", "c64", "dos", "windows", "msx", "scummvm", "doom"}},
}

// gameSystemListLabel is a system's name in the Add game list: the first
// PlayStation is named PS1 there, the name in file names stays.
func gameSystemListLabel(s games.System) string {
	if s.ID == "psx" {
		return logger.JoinStrings(s.Title, " (PS1)")
	}

	return s.Title
}

// gameSystemOptgroups are the systems as options grouped by maker, each
// group in the order of systems (sorted by name).
func gameSystemOptgroups(systems []games.System) []gomponents.Node {
	out := make([]gomponents.Node, 0, len(gameSystemMakers)+1)
	used := make(map[string]bool, len(systems))

	group := func(label string, in func(id string) bool) {
		var opts []gomponents.Node

		for systemIndex := range systems {
			s := systems[systemIndex]
			if !used[s.ID] && in(s.ID) {
				used[s.ID] = true
				opts = append(
					opts,
					html.Option(html.Value(s.ID), gomponents.Text(gameSystemListLabel(s))),
				)
			}
		}

		if len(opts) > 0 {
			out = append(
				out,
				html.OptGroup(gomponents.Attr("label", label), gomponents.Group(opts)),
			)
		}
	}

	items := gameSystemMakers
	for itemIndex := range items {
		m := items[itemIndex]
		group(m.label, func(id string) bool { return slices.Contains(m.ids, id) })
	}

	group("Other", func(string) bool { return true })

	return out
}

// gameSystemsNote says that the group's quality limits the systems games
// can be added for (wanted_system), with the way to change it for admins;
// nil when it doesn't.
func gameSystemsNote(group string, acc *userAccess) gomponents.Node {
	g := config.GetSettingsGame(group)
	if g == nil || g.CfgQuality == nil || len(g.CfgQuality.WantedSystem) == 0 {
		return nil
	}

	all := 0

	items := games.Systems()
	for itemIndex := range items {
		s := items[itemIndex]
		if len(igdb.Platforms[s.ID]) > 0 {
			all++
		}
	}

	n := len(gameWantSystems(group))
	if n >= all {
		return nil
	}

	return html.P(
		html.Class("small text-muted mb-2"),
		gomponents.Text(
			tf(
				"%s: only the %d of %d systems its quality %s accepts (wanted_system).",
				group,
				n,
				all,
				g.CfgQuality.Name,
			),
		),
		gomponents.If(acc.Admin(), gomponents.Group([]gomponents.Node{
			gomponents.Text(" "),
			html.A(
				html.Href("/admin/config/quality"),
				gomponents.Text(t("Add more systems in the quality settings")),
			),
		})),
	)
}

// gameSystemOptions are the systems for wanted_system of the quality form.
func gameSystemOptions() []SelectOption {
	var out []SelectOption

	items := games.Systems()
	for itemIndex := range items {
		s := items[itemIndex]
		if len(igdb.Platforms[s.ID]) > 0 {
			out = append(
				out,
				SelectOption{Value: s.ID, Label: logger.JoinStrings(s.Title, " (", s.ID, ")")},
			)
		}
	}

	slices.SortFunc(out, func(a, b SelectOption) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})

	return out
}

// HandleGameIGDB searches IGDB (/games/igdb?q=&system=).
func HandleGameIGDB(c *gin.Context) {
	if !gameCanWant(accessOf(c)) {
		c.JSON(http.StatusForbidden, gin.H{"error": t("not allowed for this account")})

		return
	}

	g := config.GetSettingsGeneral()

	if !igdbConfigured() {
		c.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": t(
					"IGDB is not set up: enter a Twitch client ID and secret in the General configuration.",
				),
			},
		)

		return
	}

	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		c.JSON(http.StatusOK, gin.H{"results": make([]any, 0)})

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	found, err := igdb.Get(g.IGDBClientID, g.IGDBClientSecret).
		Search(ctx, q, igdb.Platforms[c.Query("system")], 20)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	// What the collection (group) has or wants of the system already.
	knows := func(uint, string) (bool, bool) { return false, false }
	if group := c.Query(
		"group",
	); group != "" &&
		accessOf(c).wholeGroup(logger.JoinStrings(config.GamePrefix, group)) {
		knows = games.CollectionKnows(&group, new(c.Query("system")))
	}

	out := make([]gin.H, 0, len(found))
	for foundIndex := range found {
		f := found[foundIndex]
		have, wanted := knows(f.ID, f.Name)

		out = append(
			out,
			gin.H{
				"id":   f.ID,
				"name": f.Name,
				"year": f.Year,
				// Re-releases (Virtual Console, ports): the year on the system.
				"system_year": f.SystemYear,
				"cover":       igdb.CoverURL(f.CoverID),
				"summary":     f.Summary,
				"have":        have,
				"wanted":      wanted,
			},
		)
	}

	c.JSON(http.StatusOK, gin.H{"results": out})
}

// HandleGameWantedAdd adds a wanted game (/games/wanted/add: group,
// system, igdb_id, title, year, cover).
func HandleGameWantedAdd(c *gin.Context) {
	acc := accessOf(c)
	group := c.PostForm("group")
	system := c.PostForm("system")
	title := strings.TrimSpace(c.PostForm("title"))
	id, _ := strconv.ParseUint(c.PostForm("igdb_id"), 10, 64)
	year, _ := strconv.Atoi(c.PostForm("year"))

	switch {
	case !gameCanWant(acc) || !slices.Contains(gameGroups(acc), group):
		c.JSON(http.StatusForbidden, gin.H{"error": t("not allowed for this account")})

		return

	case title == "" || !slices.ContainsFunc(gameWantSystems(group), func(s games.System) bool { return s.ID == system }):
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown game")})

		return
	}

	cover := c.PostForm("cover")
	if !strings.HasPrefix(cover, "https://images.igdb.com/") {
		cover = ""
	}

	added, err := database.AddGameWanted(&database.GameWanted{
		MediaGroup: group, System: system, IgdbID: uint(id), Title: title, Year: year,
		CoverURL: cover, AddedBy: acc.Name,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	if added {
		// Searched at once rather than at the next round.
		go games.SearchWanted(context.Background(), 0, "")
	}

	c.JSON(http.StatusOK, gin.H{"added": added})
}

// HandleGameWantedList is the wanted list of a group (/games/wanted?group=).
func HandleGameWantedList(c *gin.Context) {
	acc := accessOf(c)
	group := c.Query("group")

	if !slices.Contains(gameGroups(acc), group) {
		c.String(http.StatusNotFound, renderAlert(t("Unknown game collection"), "warning"))

		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameWanted(&group, acc, getCSRFToken(c)).Render(c.Writer)
}

var gameWantedBadges = map[string][2]string{
	database.GameWantedOpen: {
		"text-bg-secondary",
		t("wanted"),
	},
	database.GameWantedDownloading: {"text-bg-info", t("downloading")},
	database.GameWantedDone:        {"text-bg-success", t("in the collection")},
}

// renderGameWanted is a group's wanted list; its buttons replace it (the
// .gm-wanted around it), so several lists can be on one page.
func renderGameWanted(group *string, acc *userAccess, csrf string) gomponents.Node {
	return html.Div(html.Class("gm-wanted"), renderGameWantedList(group, acc, csrf))
}

func renderGameWantedList(group *string, acc *userAccess, csrf string) gomponents.Node {
	list := database.GameWantedList(group)
	if len(list) == 0 {
		return html.P(
			html.Class("text-muted small mb-0"),
			gomponents.Text(t("No wanted games. Add one with Add game.")),
		)
	}

	rows := make([]gomponents.Node, 0, len(list))

	for listIndex := range list {
		w := &list[listIndex]
		id := strconv.FormatUint(uint64(w.ID), 10)
		badge := gameWantedBadges[w.Status]

		action := func(path, icon, title, class, confirm string) gomponents.Node {
			return html.Button(
				html.Type("button"),
				html.Class(logger.JoinStrings("btn btn-sm ", class, " ms-1")),
				html.Title(title),
				hx.Post(
					path,
				),
				hx.Vals(logger.JoinStrings(`{"id": "`, id, `", "group": "`, *group, `"}`)),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("closest .gm-wanted"),
				hx.Swap("outerHTML"),
				gomponents.If(confirm != "", hx.Confirm(confirm)),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon))),
			)
		}

		rows = append(rows, html.Tr(
			html.Td(
				html.Style("width:48px"),
				gomponents.If(w.CoverURL != "", html.Img(
					html.Src(w.CoverURL),
					html.Alt(""),
					html.Style("width:40px"),
					html.Class(
						"rounded",
					),
					gomponents.Attr("loading", "lazy"),
					gomponents.Attr("referrerpolicy", "no-referrer"),
				)),
			),
			html.Td(
				html.Div(
					html.Class("fw-semibold"),
					gomponents.Text(
						logger.JoinStrings(
							w.Title,
							map[bool]string{true: logger.JoinStrings(" (", strconv.Itoa(w.Year), ")")}[w.Year > 0],
						),
					),
				),
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(games.SystemByID(w.System).Title, " · ", w.AddedBy),
					),
				),
			),
			html.Td(
				html.Span(
					html.Class(logger.JoinStrings("badge ", badge[0])),
					gomponents.Text(badge[1]),
				),
				gomponents.If(
					w.ReleaseTitle != "",
					html.Div(html.Class("small text-break"), gomponents.Text(w.ReleaseTitle)),
				),
				gomponents.If(
					w.Message != "",
					html.Div(html.Class("small text-muted"), gomponents.Text(w.Message)),
				),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				gomponents.If(
					acc.Admin() && w.Status == database.GameWantedOpen,
					action(
						"/games/wanted/search",
						"fa-magnifying-glass",
						t("Search now"),
						"btn-outline-primary",
						"",
					),
				),
				gomponents.If(
					acc.Admin(),
					action(
						"/games/wanted/delete",
						"fa-trash",
						t("Remove"),
						"btn-outline-danger",
						t("Remove this game from the wanted list?"),
					),
				),
			),
		))
	}

	return html.Div(
		html.Class("table-responsive"),
		html.Table(html.Class("table table-sm align-middle mb-0"), html.TBody(rows...)),
	)
}

// HandleGameWantedSearch searches one wanted game now (/games/wanted/search: id, group).
func HandleGameWantedSearch(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil || !accessOf(c).Admin() {
		c.String(http.StatusBadRequest, renderAlert(t("Unknown game"), "warning"))

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()

	games.SearchWanted(ctx, uint(id), "")

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameWanted(new(c.PostForm("group")), accessOf(c), getCSRFToken(c)).Render(c.Writer)
}

// HandleGameWantedDelete removes a wanted game (/games/wanted/delete: id, group).
func HandleGameWantedDelete(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil || !accessOf(c).Admin() {
		c.String(http.StatusBadRequest, renderAlert(t("Unknown game"), "warning"))

		return
	}

	database.DeleteGameWanted(new(uint(id)))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderGameWanted(new(c.PostForm("group")), accessOf(c), getCSRFToken(c)).Render(c.Writer)
}

// renderGameWantedSection is the Wanted part of the Games page with the
// Add game dialog.
func renderGameWantedSection(group string, acc *userAccess, csrf string) gomponents.Node {
	if !gameCanWant(acc) {
		return nil
	}

	opts := gameSystemOptgroups(gameWantSystems(group))

	return gomponents.Group([]gomponents.Node{
		html.Details(
			html.Class("card border-0 shadow-sm mb-3"),
			html.ID("gmWantedBox"),
			gomponents.Attr(
				"ontoggle",
				logger.JoinStrings(
					"if (this.open) { htmx.ajax('GET', '/games/wanted?group=",
					group,
					"', '#gmWanted'); }",
				),
			),
			html.Summary(
				html.Class("card-body py-2 d-flex align-items-center gap-2"),
				html.I(
					html.Class("fa-solid fa-bullseye"),
				),
				html.Strong(gomponents.Text(t("Wanted games"))),
				html.Span(html.Class("flex-grow-1")),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-primary"),
					gomponents.Attr("onclick", "event.preventDefault(); gmAddGame()"),
					html.I(html.Class("fa-solid fa-plus me-1")),
					gomponents.Text(t("Add game")),
				),
			),
			html.Div(
				html.Class("card-body pt-0"),
				html.Div(
					html.ID("gmWanted"),
					html.Span(html.Class("spinner-border spinner-border-sm")),
				),
			),
		),
		html.Div(
			html.ID("gmAddModal"),
			html.Class("modal fade"),
			html.TabIndex("-1"),
			gomponents.Attr("aria-hidden", "true"),
			html.Div(
				html.Class("modal-dialog modal-lg modal-dialog-scrollable"),
				html.Div(
					html.Class("modal-content"),
					html.Div(
						html.Class("modal-header"),
						html.H5(html.Class("modal-title"), gomponents.Text(t("Add game"))),
						html.Button(
							html.Type("button"),
							html.Class("btn-close"),
							html.Data("bs-dismiss", "modal"),
							gomponents.Attr("aria-label", t("Close")),
						),
					),
					html.Div(
						html.Class("modal-body"),
						gomponents.If(
							!igdbConfigured(),
							html.Div(
								html.Class("alert alert-warning small"),
								gomponents.Text(
									t(
										"IGDB is not set up: enter a Twitch client ID and secret in the General configuration.",
									),
								),
							),
						),
						gomponents.If(len(opts) == 0, html.Div(
							html.Class("alert alert-warning small"),
							gomponents.Text(
								t(
									"No systems to add games for: give the game group a quality profile with indexers and check its accepted game systems (wanted_system).",
								),
							),
						)),
						gameSystemsNote(group, acc),
						html.Form(
							html.Class("d-flex flex-wrap gap-2 mb-3"),
							gomponents.Attr("onsubmit", "return gmIGDBSearch(this)"),
							html.Select(
								html.Class("form-select form-select-sm"),
								html.Style("width:auto"),
								html.Name("system"),
								gomponents.Attr("aria-label", t("System")),
								gomponents.Group(opts),
							),
							html.Input(
								html.Type("search"),
								html.Class("form-control form-control-sm"),
								html.Style("flex:1 1 12rem"),
								html.Name("q"),
								html.Placeholder(
									t("Game title"),
								),
								html.Required(),
								gomponents.Attr("aria-label", t("Game title")),
							),
							html.Button(
								html.Type("submit"),
								html.Class("btn btn-sm btn-primary"),
								html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
								gomponents.Text(t("Search")),
							),
						),
						html.Div(html.ID("gmIGDBResults")),
					),
				),
			),
		),
	})
}
