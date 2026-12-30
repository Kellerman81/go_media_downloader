package api

import (
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
	"media":   "/admin/config/media",
	"quality": "/admin/config/quality",
	"general": "/admin/config/general",
	"export":  "/admin/config/export",
}

// templateUseFields are the form fields (Go names) of the settings
// (TOML names) that refer to a template.
var templateUseFields = map[string]string{
	"data":                        "TemplatePath",
	"data_import":                 "TemplatePath",
	"notification":                "MapNotification",
	"template_quality":            "TemplateQuality",
	"template_scheduler":          "TemplateScheduler",
	"template_list":               "TemplateList",
	"template_downloader":         "TemplateDownloader",
	"template_indexer":            "TemplateIndexer",
	"template_path_nzb":           "TemplatePathNzb",
	"template_regex":              "TemplateRegex",
	"user_mail_notification":      "UserMailNotification",
	"user_push_notification":      "UserPushNotification",
	"admin_contact_notifications": "AdminContactNotifications",
	"admin_upload_notifications":  "AdminUploadNotifications",
	"source_list":                 "SourceList",
	"target_list":                 "TargetList",
}

// templateUseRows are the media group sub-arrays of the row settings
// (the form's group names).
var templateUseRows = map[string]string{
	"data":         "data",
	"data_import":  "dataimport",
	"notification": "notification",
}

// templateUseMediaTypes are the form names of the media types by the
// group name prefix (movie_EN).
var templateUseMediaTypes = []struct{ prefix, typev string }{
	{"movie_", "movies"},
	{"serie_", "series"},
	{"book_", "books"},
	{"audiobook_", "audiobooks"},
	{"music_", "music"},
	{config.PicturePrefix, "pictures"},
	{config.GamePrefix, "games"},
	{config.ComicPrefix, "comics"},
}

// templateUseFormField is the form field of the setting that refers to
// the template ("" unknown): the page opens the sections around it
// (#field=<name>, page_frame.go).
func templateUseFormField(u *config.TemplateUse) string {
	field := templateUseFields[u.Field]
	if field == "" {
		return ""
	}

	index := strconv.Itoa(u.Index)

	switch u.Section {
	case "general":
		return logger.JoinStrings("general_", field)
	case "export":
		return logger.JoinStrings("export_", index, "_", field)
	case "quality":
		return logger.JoinStrings("quality_", index, "_indexer_", strconv.Itoa(u.Row), "_", field)
	}

	if u.Section != "media" {
		return ""
	}

	typev := ""
	for typeIndex := range templateUseMediaTypes {
		if strings.HasPrefix(u.Owner, templateUseMediaTypes[typeIndex].prefix) {
			typev = templateUseMediaTypes[typeIndex].typev
			break
		}
	}

	switch {
	case typev == "":
		return ""
	case u.List != "":
		return logger.JoinStrings(
			"media_",
			typev,
			"_",
			index,
			"_lists_",
			strconv.Itoa(u.Row),
			"_",
			field,
		)

	case templateUseRows[u.Field] != "":
		return logger.JoinStrings("media_", typev, "_", index, "_", templateUseRows[u.Field], "_",
			strconv.Itoa(u.Row), "_", field)
	}

	return logger.JoinStrings("media_main_", typev, "_", index, "_", field)
}

// templateUseHref links the use to its setting on the config page.
func templateUseHref(u *config.TemplateUse) string {
	page := templateUsePages[u.Section]
	if field := templateUseFormField(u); field != "" {
		return logger.JoinStrings(page, "#field=", field)
	}

	return page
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
		gomponents.Text(logger.JoinStrings("used ", strconv.Itoa(n), "×")),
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
				logger.JoinStrings(
					"Not used: no media group, media list, quality, export or general setting refers to this ",
					kind,
					" (saved configuration).",
				),
			),
		)
	}

	items := make([]gomponents.Node, 0, len(uses))
	for useIndex := range uses {
		u := &uses[useIndex]

		field := u.Field
		if templateUseRows[u.Field] != "" {
			field = logger.JoinStrings(field, " #", strconv.Itoa(u.Row+1))
		}

		items = append(items, html.Li(
			html.A(
				html.Href(templateUseHref(u)),
				html.Class("text-decoration-none"),
				html.Title("Open the setting"),
				gomponents.Text(u.String()),
			),
			gomponents.If(
				u.Field != "",
				html.Code(html.Class("ms-2 small"), gomponents.Text(field)),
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
