package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// createNavbarFor is the sidebar of an account: the full one for admins
// (nil: an admin page), else only the pages of its role.
func createNavbarFor(acc *userAccess, activeDatabase bool) gomponents.Node {
	if acc != nil && acc.App {
		return appNavbar(acc)
	}

	if acc == nil || acc.Admin() {
		return createNavbar(activeDatabase)
	}

	link := func(href, icon, label string) gomponents.Node {
		return html.Li(html.Class("sidebar-item"),
			html.A(html.Class("sidebar-link"), html.Href(href),
				html.I(html.Class(logger.JoinStrings("align-middle fa-solid ", icon))),
				html.Span(html.Class("align-middle"), gomponents.Text(label))))
	}

	return html.Nav(
		html.ID("sidebar"),
		// Below lg the sidebar is AdminKit's offcanvas sheet.
		html.Class("sidebar js-sidebar offcanvas-lg offcanvas-start"),
		html.TabIndex("-1"),
		gomponents.Attr("aria-label", "Main navigation"),
		html.Div(html.Class("sidebar-content js-simplebar"),
			sidebarBrand("/library"),
			html.Ul(
				html.Class("sidebar-nav"),
				html.Li(html.Class("sidebar-header"), gomponents.Text(t("Pages"))),
				link("/library", "fa-photo-film", t("Library")),
				gomponents.If(
					len(photoGroups(acc)) > 0,
					link("/photos", "fa-images", t("Photos")),
				),
				gomponents.If(
					len(gameGroups(acc)) > 0,
					link("/games", "fa-gamepad", t("Games")),
				),
				link("/calendar", "fa-calendar-alt", t("Calendar")),
				gomponents.If(
					acc.CanRequest(),
					link("/metadata-search", "fa-plus", t("Add Media")),
				),
				link("/account", "fa-user", t("My Account")),
				link("/help", "fa-circle-question", t("Help")),
				link("/logout", "fa-right-from-bracket", t("Log out")),
			)),
	)
}

// accountMenu is the top bar's account menu: the name, the own account page
// and logging out.
func accountMenu(acc *userAccess) gomponents.Node {
	name := DefaultUsername
	if acc != nil && acc.Name != "" {
		name = acc.Name
	}

	return html.Div(html.Class("navbar-collapse collapse"),
		html.Ul(html.Class("navbar-nav navbar-align ms-auto"),
			helpWikiButton(acc),
			notificationBell(acc),
			html.Li(
				html.Class("nav-item dropdown"),
				html.A(
					html.Class("nav-link dropdown-toggle"),
					html.Href("#"),
					html.Data("bs-toggle", "dropdown"),
					html.I(html.Class("fa-solid fa-user me-1")),
					gomponents.Text(name),
				),
				html.Div(html.Class("dropdown-menu dropdown-menu-end"),
					html.A(
						html.Class("dropdown-item"),
						html.Href("/account"),
						html.I(
							html.Class("fa-solid fa-key me-2"),
						),
						gomponents.Text(t("My Account")),
					),
					themeMenuItems(),
					html.A(
						html.Class("dropdown-item"),
						html.Href("/logout"),
						html.I(
							html.Class("fa-solid fa-right-from-bracket me-2"),
						),
						gomponents.Text(t("Log out")),
					)),
			)))
}

// navLink is an entry of the admin sidebar.
type navLink struct {
	href, icon, label string
	newTab            bool
	badge             func() gomponents.Node // a count after the label
}

// navSection is a collapsible group of the admin sidebar.
type navSection struct {
	id, icon, label string
	links           []navLink
}

// adminNav is the admin sidebar: the everyday pages on top, then the
// groups from daily work to rarely used tools.
var (
	adminNavPages = []navLink{
		{href: "/admin", icon: "fa-gauge", label: "Dashboard"},
		{href: "/library", icon: "fa-photo-film", label: "Library"},
		{href: "/photos", icon: "fa-images", label: "Photos"},
		{href: "/games", icon: "fa-gamepad", label: "Games"},
		{href: "/calendar", icon: "fa-calendar-alt", label: "Calendar"},
		{href: "/metadata-search", icon: "fa-plus", label: "Add Media"},
		{href: "/admin/wanted", icon: "fa-bullseye", label: "Wanted"},
		{href: "/admin/inbox", icon: "fa-inbox", label: "Inbox", badge: inboxBadge},
		{href: "/help", icon: "fa-circle-question", label: "Help"},
	}
	adminNavSections = []navSection{
		{id: "Activity", icon: "fa-bolt", label: "Activity", links: []navLink{
			{href: "/admin/grid/queue", icon: "fa-list-ol", label: "Queue"},
			{href: "/admin/conversions", icon: "fa-right-left", label: "Conversions"},
			{href: "/admin/grid/scheduler", icon: "fa-calendar", label: "Scheduled Jobs"},
			{href: "/admin/jobmanagement", icon: "fa-tasks", label: "Job Management"},
			{href: "/admin/nowplaying", icon: "fa-circle-play", label: "Now Playing"},
			{href: "/admin/statistics", icon: "fa-chart-line", label: "Statistics Dashboard"},
			{href: "/admin/grid/stats", icon: "fa-chart-bar", label: "Media Statistics"},
			{href: "/admin/shares", icon: "fa-share-nodes", label: "Shared Links"},
		}},
		{id: "LibraryTasks", icon: "fa-wand-sparkles", label: "Library Tasks", links: []navLink{
			{
				href:  "/admin/searchdownload",
				icon:  "fa-magnifying-glass-arrow-right",
				label: "Search & Download",
			},
			{
				href:  "/admin/missing-episodes",
				icon:  "fa-exclamation-triangle",
				label: "Missing Episodes",
			},
			{
				href:  "/admin/failed-downloads",
				icon:  "fa-triangle-exclamation",
				label: "Failed Downloads",
			},
			{href: "/admin/refused-files", icon: "fa-file-circle-xmark", label: "Refused Files"},
			{href: "/admin/list-review", icon: "fa-list-check", label: "List Review"},
			{href: "/admin/suggestions", icon: "fa-wand-magic-sparkles", label: "Suggestions"},
			{href: "/admin/exports", icon: "fa-file-export", label: "Exports"},
			{href: "/admin/backups", icon: "fa-cloud-arrow-up", label: "Backups"},
			{href: "/admin/media-cleanup", icon: "fa-broom", label: "Media Cleanup"},
			{href: "/admin/stale", icon: "fa-hourglass-end", label: "Stale Media"},
			{href: "/admin/sites", icon: "fa-globe", label: "External Sites"},
			{href: "/admin/duplicates", icon: "fa-clone", label: "Duplicate Files"},
			{href: "/admin/exclusions", icon: "fa-ban", label: "Import Exclusions"},
		}},
		{id: "Configuration", icon: "fa-gear", label: "Configuration", links: []navLink{
			{href: "/admin/wizard", icon: "fa-wand-magic-sparkles", label: "Setup Wizard"},
			{href: "/admin/config-check", icon: "fa-clipboard-check", label: "Config Check"},
			{href: "/admin/config/general", icon: "fa-sliders", label: "General"},
			{href: "/admin/config/media", icon: "fa-video", label: "Media"},
			{href: "/admin/config/paths", icon: "fa-folder", label: "Paths"},
			{href: "/admin/config/quality", icon: "fa-star", label: "Quality"},
			{href: "/admin/config/regex", icon: "fa-code", label: "Regex"},
			{href: "/admin/config/lists", icon: "fa-list", label: "Lists"},
			{href: "/admin/config/indexers", icon: "fa-search", label: "Indexers"},
			{href: "/admin/config/downloader", icon: "fa-download", label: "Downloader"},
			{href: "/admin/config/notifications", icon: "fa-bell", label: "Notifications"},
			{href: "/admin/mail-templates", icon: "fa-envelope", label: "Mail Templates"},
			{href: "/admin/config/scheduler", icon: "fa-clock", label: "Scheduler"},
			{href: "/admin/config/export", icon: "fa-file-export", label: "Export"},
			{href: "/admin/config/sites", icon: "fa-globe", label: "External Sites"},
			{href: "/admin/config/backup", icon: "fa-cloud-arrow-up", label: "Backup"},
			{href: "/admin/config/conversion", icon: "fa-right-left", label: "Conversion"},
			{href: "/admin/config/imdb", icon: "fa-film", label: "Imdb"},
			{href: "/admin/seriesconfig", icon: "fa-tv", label: "Series Config"},
			{href: "/admin/users", icon: "fa-users", label: "Users"},
			{href: "/admin/traktauth", icon: "fa-key", label: "Trakt Authenticate"},
			{href: "/admin/tmdbauth", icon: "fa-key", label: "TMDB Authenticate"},
		}},
		{id: "Helpers", icon: "fa-toolbox", label: "Config Helpers", links: []navLink{
			{href: "/admin/qualities", icon: "fa-ranking-star", label: "Qualities"},
			{
				href:  "/admin/quality-reorder",
				icon:  "fa-sort-amount-down",
				label: "Quality Reorder",
			},
			{
				href:  "/admin/quality-priorities",
				icon:  "fa-arrow-down-wide-short",
				label: "Quality Priorities",
			},
			{href: "/admin/naming-generator", icon: "fa-code", label: "Naming Generator"},
			{href: "/admin/regex-tester", icon: "fa-search-plus", label: "Regex Tester"},
			{href: "/admin/crongen", icon: "fa-clock", label: "Cron Generator"},
			{href: "/admin/tmdb-discover", icon: "fa-compass", label: "TMDb Discover Builder"},
		}},
		{id: "Testing", icon: "fa-vial", label: "Testing", links: []navLink{
			{href: "/admin/testparse", icon: "fa-file-signature", label: "Test Parsing"},
			{href: "/admin/matchtester", icon: "fa-flask", label: "Match Tester"},
			{href: "/admin/namingtest", icon: "fa-edit", label: "Test Naming"},
			{href: "/admin/moviemetadata", icon: "fa-info-circle", label: "Test Metadata"},
			{href: "/admin/feedparse", icon: "fa-rss", label: "Feed Parser"},
			{href: "/admin/pushovertest", icon: "fa-paper-plane", label: "Notification Test"},
			{href: "/admin/api-testing", icon: "fa-cogs", label: "API Testing"},
		}},
		{id: "System", icon: "fa-server", label: "System", links: []navLink{
			{href: "/admin/config-check", icon: "fa-clipboard-check", label: "Config Check"},
			{href: "/admin/service-health", icon: "fa-heartbeat", label: "Service Health"},
			{
				href:  "/admin/connection-check",
				icon:  "fa-plug-circle-check",
				label: "Connection Check",
			},
			{href: "/admin/storage-health", icon: "fa-hdd", label: "Storage Health"},
			{href: "/admin/incidents", icon: "fa-triangle-exclamation", label: "Incidents"},
			{href: "/admin/logviewer", icon: "fa-file-text", label: "Log Viewer"},
			{href: "/admin/log-analysis", icon: "fa-chart-line", label: "Log Analysis"},
			{href: "/admin/dbmaintenance", icon: "fa-tools", label: "Database Maintenance"},
			{href: "/admin/cache", icon: "fa-box-archive", label: "Cache Manager"},
			{href: "/admin/debugstats", icon: "fa-bug", label: "Debug Statistics"},
			{href: "/admin/changelog", icon: "fa-code-commit", label: "Changelog"},
			{href: "/swagger/", icon: "fa-book", label: "API Docs", newTab: true},
		}},
	}
)

func (l navLink) node() gomponents.Node {
	var badge gomponents.Node

	if l.badge != nil {
		badge = l.badge()
	}

	return html.Li(html.Class("sidebar-item"),
		html.A(
			html.Class("sidebar-link"),
			html.Href(l.href),
			gomponents.If(
				l.newTab,
				html.Target("_blank"),
			),
			gomponents.If(l.newTab, html.Rel("noopener")),
			html.I(html.Class(logger.JoinStrings("align-middle fa-solid ", l.icon))),
			html.Span(html.Class("align-middle"), gomponents.Text(l.label)),
			badge,
		))
}

// navCurrentScript marks the link of the current page and opens its group
// (the longest link the path starts with).
const navCurrentScript = `(function () {
	var path = location.pathname.replace(/\/+$/, ''), best = null, len = -1;
	document.querySelectorAll('#sidebar .sidebar-link[href]').forEach(function (a) {
		var h = a.getAttribute('href').replace(/\/+$/, '');
		// The dashboard only for itself, not for every admin page.
		if ((path === h || h !== '/admin' && path.indexOf(h + '/') === 0) && h.length > len) { best = a; len = h.length; }
	});
	if (!best) { return; }
	best.parentElement.classList.add('active');
	var group = best.closest('.sidebar-dropdown');
	if (group) {
		group.classList.add('show');
		var toggle = document.querySelector('#sidebar [data-bs-target="#' + group.id + '"]');
		if (toggle) { toggle.classList.remove('collapsed'); }
	}
})();`

// createNavbar is the admin sidebar; the group of the current page opens by
// itself, the database group on its table pages.
func createNavbar(activeDatabase bool) gomponents.Node {
	group := func(id, icon, label string, open bool, children ...gomponents.Node) gomponents.Node {
		return html.Li(
			html.Class("sidebar-item"),
			html.A(
				html.Data("bs-target", logger.JoinStrings("#", id)),
				html.Data("bs-toggle", "collapse"),
				html.Class(
					logger.JoinStrings("sidebar-link", map[bool]string{false: " collapsed"}[open]),
				),
				html.I(html.Class(logger.JoinStrings("align-middle fa-solid ", icon))),
				html.Span(html.Class("align-middle"), gomponents.Text(label)),
			),
			html.Ul(
				html.Class(
					logger.JoinStrings(
						"sidebar-dropdown list-unstyled listunstyle collapse",
						map[bool]string{true: " show"}[open],
					),
				),
				html.ID(id),
				html.Data("bs-parent", "#sidebar"),
				gomponents.Group(children),
			),
		)
	}

	items := make([]gomponents.Node, 0, len(adminNavPages)+len(adminNavSections)+3)

	items = append(items, html.Li(html.Class("sidebar-header"), gomponents.Text(t("Pages"))))

	values := adminNavPages
	for valueIndex := range values {
		l := values[valueIndex]

		items = append(items, l.node())
	}

	items = append(items, html.Li(html.Class("sidebar-header"), gomponents.Text("Admin")))

	secs := adminNavSections
	for secIndex := range secs {
		sec := secs[secIndex]
		links := make([]gomponents.Node, 0, len(sec.links))
		entries := sec.links

		for entryIndex := range entries {
			l := entries[entryIndex]

			links = append(links, l.node())
		}

		items = append(items, group(sec.id, sec.icon, sec.label, false, links...))
	}

	items = append(items, group("Database", "fa-database", "Database", activeDatabase,
		html.Li(html.Class("sidebar-item px-2 py-1"), buildDatabaseTableSelect())))

	return html.Nav(
		html.ID("sidebar"),
		// Below lg the sidebar is AdminKit's offcanvas sheet.
		html.Class("sidebar js-sidebar offcanvas-lg offcanvas-start"),
		html.TabIndex("-1"),
		gomponents.Attr("aria-label", "Main navigation"),
		html.Div(
			html.Class("sidebar-content js-simplebar"),
			sidebarBrand("/admin"),
			html.Ul(html.Class("sidebar-nav "), gomponents.Group(items)),
			html.Script(gomponents.Raw(navCurrentScript)),
			html.Div(
				html.Class("simplebar-track simplebar-horizontal"),
				html.Style("visibility: hidden;"),
				html.Div(
					html.Class("simplebar-scrollbar"),
					html.Style("width: 0px; display: none;"),
				),
			),
			html.Div(
				html.Class("simplebar-track simplebar-vertical"),
				html.Style("visibility: visible;"),
				html.Div(
					html.Class("simplebar-scrollbar"),
					html.Style(
						"height: 933px; transform: translate3d(0px, 0px, 0px); display: block;",
					),
				),
			),
		),
	)
}

// sidebarBrand is the sidebar's top: the icon, the name and the subtitle
// (brand_name, brand_subtitle: "Go Media" and "Downloader"),
// a link to href (the start page of the account's menu).
func sidebarBrand(href string) gomponents.Node {
	name, sub := brandNames()

	return html.A(
		html.Class("sidebar-brand"),
		html.Href(href),
		html.Div(
			html.Class("d-flex align-items-center"),
			html.Img(
				html.Class("me-3"),
				html.Src(brandIconURL("48x48")),
				html.Alt(brandFullName()),
				html.Style("width:32px;height:32px;border-radius:6px;"),
			),
			html.Div(
				html.Span(
					html.Class("sidebar-brand-text align-middle d-block"),
					gomponents.Text(name),
				),
				gomponents.If(sub != "", html.Small(
					html.Class("text-white-50 d-block"),
					html.Style("font-size: 0.7rem; margin-top: -2px;"),
					gomponents.Text(sub),
				)),
			),
		),
	)
}
