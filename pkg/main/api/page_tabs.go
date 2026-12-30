package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The template's tabs: the list of tabs on top of (horizontal) or beside
// (vertical) a panel with the open one. Tabs with a body switch in the page
// and keep the open one in the address (#<id>); tabs with an href are links
// to other pages, with only the current one's content (renderLinkTabs).

// pageTab is a tab of a page.
type pageTab struct {
	id, icon, label string
	body            gomponents.Node   // the pane (in-page tabs)
	href            string            // the page (link tabs)
	active          bool              // open at first (else the first tab)
	badge           gomponents.Node   // after the label (a count)
	attrs           []gomponents.Node // more attributes of the tab's link
	class           string            // more classes of the tab's link
}

// renderVerticalTabs: the tabs beside the open one (above it on narrow
// screens). The ids must be unique on the page.
func renderVerticalTabs(label string, tabs []pageTab) gomponents.Node {
	return renderPaneTabs("tab tab-vertical page-tabs", label, tabs, true)
}

// renderHorizontalTabs: the tabs above the open one.
func renderHorizontalTabs(label string, tabs []pageTab) gomponents.Node {
	return renderPaneTabs("tab", label, tabs, true)
}

// renderDialogTabs: horizontal tabs that leave the address alone (a dialog
// whose page keeps its own state in it, like the Library's).
func renderDialogTabs(label string, tabs []pageTab) gomponents.Node {
	return renderPaneTabs("tab", label, tabs, false)
}

// renderLinkTabs: horizontal tabs that are links (each tab its own page),
// above content of the active one.
func renderLinkTabs(label string, tabs []pageTab, content gomponents.Node) gomponents.Node {
	nav := make([]gomponents.Node, 0, len(tabs))

	for tabIndex := range tabs {
		tb := tabs[tabIndex]
		link := []gomponents.Node{
			html.Class(logger.JoinStrings("nav-link", map[bool]string{true: " active"}[tb.active])),
			html.Href(tb.href),
			gomponents.If(tb.active, gomponents.Attr("aria-current", "page")),
		}

		nav = append(nav, html.Li(
			html.Class("nav-item"),
			html.A(append(append(link, tb.attrs...), tabLabel(tb)...)...),
		))
	}

	return html.Div(
		html.Class("tab"),
		html.Ul(
			html.Class("nav nav-tabs"),
			gomponents.Attr("aria-label", label),
			gomponents.Group(nav),
		),
		html.Div(html.Class("tab-content"), content),
	)
}

func tabLabel(tb pageTab) []gomponents.Node {
	return []gomponents.Node{
		gomponents.If(
			tb.icon != "",
			html.I(
				html.Class(logger.JoinStrings(tabIcon(tb.icon), " fa-fw me-1")),
				gomponents.Attr("aria-hidden", "true"),
			),
		),
		gomponents.Text(tb.label),
		gomponents.If(tb.badge != nil, html.Span(html.Class("ms-1"), tb.badge)),
	}
}

// tabIcon is a Font Awesome class: "fa-gauge" gets the solid style, a full
// class ("fas fa-film") stays.
func tabIcon(icon string) string {
	if len(icon) > 3 && icon[:3] == "fa-" {
		return logger.JoinStrings("fa-solid ", icon)
	}

	return icon
}

func renderPaneTabs(class, label string, tabs []pageTab, hash bool) gomponents.Node {
	open := 0

	for tabIndex := range tabs {
		tb := &tabs[tabIndex]

		if tb.active {
			open = tabIndex

			break
		}
	}

	nav := make([]gomponents.Node, 0, len(tabs))
	panes := make([]gomponents.Node, 0, len(tabs))

	for tabIndex2 := range tabs {
		tb := &tabs[tabIndex2]

		active := tabIndex2 == open
		link := []gomponents.Node{
			html.Class(
				logger.JoinStrings(
					"nav-link",
					map[bool]string{true: " active"}[active],
					map[bool]string{true: logger.JoinStrings(" ", tb.class)}[tb.class != ""],
				),
			),
			html.Href(logger.JoinStrings("#", tb.id)),
			html.ID(logger.JoinStrings(tb.id, "-tab")),
			html.Data("bs-toggle", "tab"),
			html.Data("bs-target", logger.JoinStrings("#", tb.id)),
			gomponents.Attr("role", "tab"),
			gomponents.Attr("aria-controls", tb.id),
			gomponents.Attr("aria-selected", map[bool]string{true: "true", false: "false"}[active]),
		}

		nav = append(nav, html.Li(
			html.Class("nav-item"),
			gomponents.Attr("role", "presentation"),
			html.A(append(append(link, tb.attrs...), tabLabel(*tb)...)...),
		))

		panes = append(panes, html.Div(
			html.Class(
				logger.JoinStrings("tab-pane fade", map[bool]string{true: " show active"}[active]),
			),
			html.ID(tb.id),
			gomponents.Attr("role", "tabpanel"),
			gomponents.Attr("aria-labelledby", logger.JoinStrings(tb.id, "-tab")),
			tb.body,
		))
	}

	return html.Div(
		html.StyleEl(gomponents.Raw(pageTabsCSS)),
		html.Div(
			html.Class(class),
			html.Ul(
				html.Class("nav nav-tabs"),
				gomponents.Attr("role", "tablist"),
				gomponents.Attr("aria-label", label),
				gomponents.Group(nav),
			),
			html.Div(html.Class("tab-content"), gomponents.Group(panes)),
		),
		gomponents.If(hash, html.Script(gomponents.Raw(pageTabsJS))),
	)
}

// pageTabsCSS: vertical tabs stay at the side on wide screens; on narrow
// ones they wrap above the section. Tabs inside a tab's panel (the modes of
// a form) or a dialog (same color as the template's panel) get a shaded
// panel, else their active tab can't be told apart.
const pageTabsCSS = `.tab-content .tab>.nav-tabs .nav-link.active,.tab-content .tab>.tab-content{background:rgba(128,128,128,.12)}
.modal .tab>.nav-tabs .nav-link.active,.modal .tab>.tab-content{background:var(--bs-tertiary-bg)}
.tab-content .tab>.tab-content{box-shadow:none}
.page-tabs .nav-tabs .nav-link{white-space:nowrap}
.page-tabs .tab-content{padding:1.25rem 1.5rem}
@media (max-width: 767.98px){
.page-tabs.tab-vertical .nav-tabs{float:none;flex-direction:row;flex-wrap:wrap}
.page-tabs .nav-tabs .nav-link{padding:.5rem .75rem;border-radius:.2rem .2rem 0 0}
}`

// pageTabsJS opens the tab the address names and keeps the open one in the
// address.
const pageTabsJS = `(function () {
	var box = document.currentScript.previousElementSibling, deep = false;
	function open(hash) {
		if (!hash || !window.bootstrap) { return; }
		var a = Array.prototype.find.call(box.querySelectorAll('.nav-tabs > .nav-item > .nav-link'), function (l) { return l.getAttribute('href') === hash; });
		if (a) {
			bootstrap.Tab.getOrCreateInstance(a).show();
			// The browser jumps to the pane (after loading): show the tabs above it.
			var top = function () { box.scrollIntoView({ block: 'start' }); };
			if (document.readyState === 'complete') { setTimeout(top, 0); } else { window.addEventListener('load', function () { setTimeout(top, 0); }, { once: true }); }
			return;
		}
		// Something inside a tab (#accountContact): open that tab and go there.
		var el = document.getElementById(decodeURIComponent(hash.slice(1)));
		var pane = el && box.contains(el) ? el.closest('.tab-pane') : null;
		a = pane && box.querySelector('.nav-link[href="#' + pane.id + '"]');
		if (a) {
			deep = true;
			bootstrap.Tab.getOrCreateInstance(a).show();
			setTimeout(function () { el.scrollIntoView({ block: 'start' }); }, 200);
		}
	}
	open(location.hash);
	window.addEventListener('hashchange', function () { open(location.hash); });
	box.querySelectorAll('.nav-tabs > .nav-item > .nav-link').forEach(function (a) {
		a.addEventListener('shown.bs.tab', function () {
			// Not when a link into the tab opened it: the address keeps that.
			if (deep) { deep = false; return; }
			history.replaceState(null, '', a.getAttribute('href'));
		});
	});
})();`
