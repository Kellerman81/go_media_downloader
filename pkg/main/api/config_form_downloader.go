package api

import (
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// renderDownloaderForm renders one row; idx is the row index used in the form field names.
func renderDownloaderForm(
	idx int,
	configv *config.DownloaderConfig,
	csrfToken string,
) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("downloader_", strconv.Itoa(idx))

	return renderOptimizedArrayItemForm("downloader", configv.Name, "Downloader", configv,
		renderDownloaderConfigSections(configv, group, comments, displayNames, csrfToken))
}

// downloaderTestFields are the fields HandleTestDownloaderConnection reads,
// by name suffix within the current row.
var downloaderTestFields = []connTestField{
	{Key: "dltype", Suffix: "DlType"},
	{Key: "hostname", Suffix: "Hostname"},
	{Key: "port", Suffix: "Port"},
	{Key: "username", Suffix: "Username"},
	{Key: "password", Suffix: "Password"},
}

// renderDownloaderConfigSections organizes downloader fields into logical groups.
func renderDownloaderConfigSections(
	configv *config.DownloaderConfig,
	group string,
	comments map[string]string,
	displayNames map[string]string,
	csrfToken string,
) gomponents.Node {
	// Sanitize name for use in HTML ID (replace spaces and special characters)
	sanitizedName := strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-")
	accordionId := logger.JoinStrings("downloaderConfigAccordion-", sanitizedName)

	return html.Div(
		html.Class("accordion"),
		html.ID(accordionId),
		// Basic Settings
		renderConfigGroupWithParent(
			"Basic Settings",
			logger.JoinStrings("basic-downloader-", configv.Name),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton", Value: "", Options: nil},
				{
					Name:    "",
					Type:    "custom",
					Value:   renderTemplateSelect("Template", downloaderTemplates),
					Options: nil,
				},
				{Name: "Name", Type: "text", Value: configv.Name, Options: nil},
				{
					Name:  "DlType",
					Type:  "select",
					Value: configv.DlType,
					Options: convertMapToSelectOptions(map[string][]string{
						"options": providers.DownloadClientTypeNames(),
					}),
				},
				{
					Name: "",
					Type: "custom",
					Value: renderConnectionTestControl(
						csrfToken,
						"/admin/downloader/test",
						downloaderTestFields,
					),
				},
				{Name: "Enabled", Type: "checkbox", Value: configv.Enabled, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Connection Settings
		renderConfigGroupWithParent(
			"Connection Settings",
			logger.JoinStrings("connection-downloader-", strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			)),
			false,
			[]FormFieldDefinition{
				{Name: "Hostname", Type: "text", Value: configv.Hostname, Options: nil},
				{Name: "Port", Type: "number", Value: configv.Port, Options: nil},
				{Name: "Username", Type: "text", Value: configv.Username, Options: nil},
				{Name: "Password", Type: "password", Value: configv.Password, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Download Settings
		renderConfigGroupWithParent(
			"Download Settings",
			logger.JoinStrings("download-downloader-", strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			)),
			false,
			[]FormFieldDefinition{
				{Name: "AddPaused", Type: "checkbox", Value: configv.AddPaused, Options: nil},
				{Name: "RemoveFailed", Type: "checkbox", Value: configv.RemoveFailed, Options: nil},
				{Name: "Priority", Type: "number", Value: configv.Priority, Options: nil},
				{Name: "DelugeDlTo", Type: "text", Value: configv.DelugeDlTo, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Deluge-Specific Settings
		renderConfigGroupWithParent(
			"Deluge Settings",
			logger.JoinStrings("deluge-downloader-", strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "DelugeMoveAfter",
					Type:    "checkbox",
					Value:   configv.DelugeMoveAfter,
					Options: nil,
				},
				{Name: "DelugeMoveTo", Type: "text", Value: configv.DelugeMoveTo, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
	)
}

// renderOptimizedArrayItemForm creates an optimized array item form with organized sections.
func renderOptimizedArrayItemForm(
	itemType, name, displayName string,
	cfg any,
	sectionsContent gomponents.Node,
) gomponents.Node {
	// A list concerns the media types its list type feeds.
	var listTypes gomponents.Node

	if l, ok := cfg.(*config.ListsConfig); ok {
		listTypes = gomponents.Group([]gomponents.Node{
			gomponents.Attr("data-list-item", ""),
			gomponents.If(listTypeMediaTypes[l.ListType] != "",
				gomponents.Attr("data-media-types", listTypeMediaTypes[l.ListType])),
		})
	}

	var roles gomponents.Node

	if itemType == "paths" {
		roles = pathRoleBadges(name)
	}

	// Sanitize name for use in HTML ID (replace spaces and special characters)
	sanitizedName := strings.ReplaceAll(strings.ReplaceAll(name, " ", "-"), "_", "-")
	collapseId := logger.JoinStrings(itemType, "_", sanitizedName, "_collapse")

	return html.Div(
		html.Class(ClassArrayItem),
		listTypes,
		renderConfigEntryHeader(
			collapseId,
			"fas fa-folder",
			logger.JoinStrings(displayName, " ", name),
			gomponents.Group(
				[]gomponents.Node{
					configStateBadge(cfg),
					templateUsesBadge(templateUseKinds[itemType], name),
					roles,
				},
			),
		),
		html.Div(
			html.ID(collapseId),
			html.Class("collapse"),
			html.Div(
				html.Class(ClassCardBody),
				renderTemplateUses(templateUseKinds[itemType], name),
				sectionsContent,
			),
		),
	)
}

// renderDownloaderConfig renders the downloader configuration section.
func renderDownloaderConfig(configv []config.DownloaderConfig, csrfToken string) gomponents.Node {
	options := RenderConfigOptions{
		Title:          "Downloader Configuration",
		Subtitle:       "Configure download clients and connection settings for automated media acquisition from various sources and protocols.",
		Icon:           "download",
		AddButtonText:  "Add Downloader",
		AddEndpoint:    "/admin/manage/downloader/form",
		FormContainer:  "downloaderContainer",
		SubmitEndpoint: "/admin/config/downloader/update",
	}

	return renderGenericConfigSection(
		configv,
		csrfToken,
		options,
		func(i int, config config.DownloaderConfig, _ string) gomponents.Node {
			return renderDownloaderForm(i, &config, csrfToken)
		},
	)
}
