package api

import (
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The reverse template search of the config pages: each [[paths]],
// [[downloader]], [[quality]], ... entry lists where it is used (the media
// groups, their lists, qualities, [general] and exports that refer to it).

// templateUseKinds are the config.TemplateUses kinds of the item types of
// renderOptimizedArrayItemForm.
var templateUseKinds = map[string]string{
	"downloader":    "downloader",
	"indexers":      "indexer",
	"lists":         "list",
	"notifications": "notification",
	"regex":         "regex",
	"paths":         "path",
}

// templateUsePages are the config pages of the referring sections.
var templateUsePages = map[string]string{
	"media":   "/api/admin/config/media",
	"quality": "/api/admin/config/quality",
	"general": "/api/admin/config/general",
	"export":  "/api/admin/config/export",
}

// templateUsesBadge is the entry header's count of uses ("unused": nothing
// refers to it, so it does nothing).
func templateUsesBadge(kind, name string) gomponents.Node {
	if kind == "" || name == "" {
		return nil
	}

	n := len(config.TemplateUses(kind, name))
	if n == 0 {
		return html.Span(
			html.Class("badge bg-secondary-subtle text-secondary-emphasis ms-2 fw-normal"),
			html.Title(
				"Nothing in the configuration refers to this entry",
			),
			gomponents.Text("unused"),
		)
	}

	return html.Span(
		html.Class("badge bg-primary-subtle text-primary-emphasis ms-2 fw-normal"),
		html.Title(
			"Number of settings that refer to this entry",
		),
		gomponents.Text("used "+strconv.Itoa(n)+"×"),
	)
}

// renderTemplateUses lists where the entry is used, each with the setting
// that refers to it and a link to its config page.
func renderTemplateUses(kind, name string) gomponents.Node {
	if kind == "" || name == "" {
		return nil
	}

	uses := config.TemplateUses(kind, name)
	if len(uses) == 0 {
		return html.Div(
			html.Class("alert alert-light border small py-2 mb-3"),
			html.I(html.Class("fa-solid fa-link-slash me-2 text-muted")),
			gomponents.Text(
				"Not used: no media group, media list, quality, export or general setting refers to this "+kind+" (saved configuration).",
			),
		)
	}

	items := make([]gomponents.Node, 0, len(uses))
	for _, u := range uses {
		items = append(items, html.Li(
			html.A(
				html.Href(templateUsePages[u.Section]),
				html.Class("text-decoration-none"),
				gomponents.Text(u.String()),
			),
			gomponents.If(
				u.Field != "",
				html.Code(html.Class("ms-2 small"), gomponents.Text(u.Field)),
			),
		))
	}

	return html.Div(html.Class("alert alert-light border small py-2 mb-3"),
		html.Div(html.Class("fw-semibold mb-1"),
			html.I(html.Class("fa-solid fa-diagram-project me-2 text-primary")),
			gomponents.Text("Used by (saved configuration)")),
		html.Ul(html.Class("mb-0 ps-4"), gomponents.Group(items)),
	)
}
