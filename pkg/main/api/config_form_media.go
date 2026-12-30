package api

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

var (
	mediaReleaseTypes = append(slices.Clone(musicReleaseTypeOptions), "Broadcast", "Other")
	mediaMusicFormats = append(
		slices.Clone(musicFormatOptions),
		"Blu-ray",
		"DVD",
		"HDCD",
		"MiniDisc",
	)
)

func metadataTitleLanguageChoices() []SelectOption {
	options := make([]SelectOption, 0, len(config.LanguageNames)+4)
	for code, name := range config.LanguageNames {
		options = append(
			options,
			SelectOption{Value: code, Label: logger.JoinStrings(name, " (", code, ")")},
		)
	}

	return append(options,
		SelectOption{Value: "us", Label: "United States (us)"},
		SelectOption{Value: "gb", Label: "United Kingdom (gb)"},
		SelectOption{Value: "uk", Label: "United Kingdom (uk)"},
		SelectOption{Value: "jp", Label: "Japan (jp)"},
	)
}

func mediaListChoicesScript() gomponents.Node {
	return html.Script(gomponents.Raw(`
document.addEventListener('focusin', function (e) {
	var select = e.target;
	if (!select.matches('select[data-cfg-list-ref]')) return;
	var group = select.closest('[data-group-type]');
	if (!group) return;

	var value = select.value;
	var currentRow = select.closest('.array-item-enhanced');
	var names = new Set();
	group.querySelectorAll('input[name*="_lists_"][name$="_Name"]').forEach(function (input) {
		var name = input.value.trim();
		if (name && input.closest('.array-item-enhanced') !== currentRow) names.add(name);
	});
	if (value) names.add(value);

	select.replaceChildren(new Option(_t('— not set —'), ''));
	Array.from(names).sort(function (a,b) { return a.localeCompare(b); }).forEach(function (name) {
		select.add(new Option(name, name));
	});
	select.value = value;
});
`))
}

func renderMediaDataForm(prefix string, i int, configv *config.MediaDataConfig) gomponents.Node {
	fields := []FormFieldDefinition{
		{Name: "", Type: "removebutton", Value: "", Options: nil},
		{
			Name:    "TemplatePath",
			Type:    "selectwithpreview",
			Value:   configv.TemplatePath,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("path")),
		},
		{Name: "AddFound", Type: "checkbox", Value: configv.AddFound, Options: nil},
		{Name: "AddFoundList", Type: "listselect", Value: configv.AddFoundList},
		{Name: "EnableUnpacking", Type: "checkbox", Value: configv.EnableUnpacking, Options: nil},
		{Name: "WriteRenameLog", Type: "checkbox", Value: configv.WriteRenameLog, Options: nil},
		{Name: "EmbedArt", Type: "checkbox", Value: configv.EmbedArt, Options: nil},
		{Name: "EmbedLyrics", Type: "checkbox", Value: configv.EmbedLyrics, Options: nil},
		{
			Name:    "SkipSeriesTrackMatch",
			Type:    "checkbox",
			Value:   configv.SkipSeriesTrackMatch,
			Options: nil,
		},
		{
			Name:    "AllowAlternativeReleases",
			Type:    "checkbox",
			Value:   configv.AllowAlternativeReleases,
			Options: nil,
		},
		{
			Name:    "AllowedReleaseTypes",
			Type:    "arrayselectarray",
			Value:   configv.AllowedReleaseTypes,
			Options: configChoices(mediaReleaseTypes...),
		},
		{
			Name:    "MBMediaFormats",
			Type:    "arrayselectarray",
			Value:   configv.MBMediaFormats,
			Options: configChoices(mediaMusicFormats...),
		},
		{
			Name:    "AllowAllFormatsWhenStructuring",
			Type:    "checkbox",
			Value:   configv.AllowAllFormatsWhenStructuring,
			Options: nil,
		},
		{
			Name:    "PerTrackToleranceSeconds",
			Type:    "number",
			Value:   configv.PerTrackToleranceSeconds,
			Options: nil,
		},
		{
			Name:    "PerTrackToleranceSecondsMax",
			Type:    "number",
			Value:   configv.PerTrackToleranceSecondsMax,
			Options: nil,
		},
		{
			Name:    "MaxTotalDifferenceSeconds",
			Type:    "number",
			Value:   configv.MaxTotalDifferenceSeconds,
			Options: nil,
		},
		{
			Name:    "AllowMissingTracks",
			Type:    "checkbox",
			Value:   configv.AllowMissingTracks,
			Options: nil,
		},
		{
			Name:    "AllowExtraTracks",
			Type:    "checkbox",
			Value:   configv.AllowExtraTracks,
			Options: nil,
		},
		{
			Name:    "AllowCountMismatchIfTotalMatch",
			Type:    "checkbox",
			Value:   configv.AllowCountMismatchIfTotalMatch,
			Options: nil,
		},
		{
			Name:    "ReplaceEmbeddedChapters",
			Type:    "checkbox",
			Value:   configv.ReplaceEmbeddedChapters,
			Options: nil,
		},
		{
			Name:    "ExceedToleranceIfTotalMatch",
			Type:    "checkbox",
			Value:   configv.ExceedToleranceIfTotalMatch,
			Options: nil,
		},
		{Name: "StrongRecThresh", Type: "number", Value: configv.StrongRecThresh, Options: nil},
		{Name: "MediumRecThresh", Type: "number", Value: configv.MediumRecThresh, Options: nil},
		{Name: "TrackTitleWeight", Type: "number", Value: configv.TrackTitleWeight, Options: nil},
		{Name: "TrackIndexWeight", Type: "number", Value: configv.TrackIndexWeight, Options: nil},
		{Name: "TrackLengthWeight", Type: "number", Value: configv.TrackLengthWeight, Options: nil},
		{Name: "TrackArtistWeight", Type: "number", Value: configv.TrackArtistWeight, Options: nil},
		{Name: "TrackIdWeight", Type: "number", Value: configv.TrackIdWeight, Options: nil},
		{
			Name:    "DiscoverSeriesAlbums",
			Type:    "checkbox",
			Value:   configv.DiscoverSeriesAlbums,
			Options: nil,
		},
	}

	return renderArrayItemFormWithIndex(prefix, i, "Data", configv.TemplatePath, configv, fields)
}

func renderMediaDataImportForm(
	prefix string,
	i int,
	configv *config.MediaDataImportConfig,
) gomponents.Node {
	fields := []FormFieldDefinition{
		{Name: "", Type: "removebutton", Value: "", Options: nil},
		{
			Name:    "TemplatePath",
			Type:    "selectwithpreview",
			Value:   configv.TemplatePath,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("path")),
		},
		{Name: "EnableUnpacking", Type: "checkbox", Value: configv.EnableUnpacking, Options: nil},
		{Name: "AddFound", Type: "checkbox", Value: configv.AddFound, Options: nil},
		{Name: "AddFoundList", Type: "listselect", Value: configv.AddFoundList},
		{
			Name:    "AllowAlternativeReleases",
			Type:    "checkbox",
			Value:   configv.AllowAlternativeReleases,
			Options: nil,
		},
		{Name: "MoveUnprocessed", Type: "folderpath", Value: configv.MoveUnprocessed},
		{
			Name:    "ConvertVideo",
			Type:    "select",
			Value:   configv.ConvertVideo,
			Options: configChoices(convert.Names(convert.KindVideo)...),
		},
		{
			Name:    "ConvertAudio",
			Type:    "select",
			Value:   configv.ConvertAudio,
			Options: configChoices(convert.Names(convert.KindAudio)...),
		},
		{
			Name:    "ConvertImage",
			Type:    "select",
			Value:   configv.ConvertImage,
			Options: configChoices(convert.Names(convert.KindImage)...),
		},
		{Name: "ConvertFrom", Type: "array", Value: configv.ConvertFrom, Options: nil},
		{Name: "ConvertOriginals", Type: "folderpath", Value: configv.ConvertOriginals},
		{Name: "EmbedArt", Type: "checkbox", Value: configv.EmbedArt, Options: nil},
		{
			Name:    "AllowAllFormatsWhenStructuring",
			Type:    "checkbox",
			Value:   configv.AllowAllFormatsWhenStructuring,
			Options: nil,
		},
		{
			Name:    "AllowedReleaseTypes",
			Type:    "arrayselectarray",
			Value:   configv.AllowedReleaseTypes,
			Options: configChoices(mediaReleaseTypes...),
		},
		{
			Name:    "MBMediaFormats",
			Type:    "arrayselectarray",
			Value:   configv.MBMediaFormats,
			Options: configChoices(mediaMusicFormats...),
		},
		{
			Name:    "PerTrackToleranceSeconds",
			Type:    "number",
			Value:   configv.PerTrackToleranceSeconds,
			Options: nil,
		},
		{
			Name:    "PerTrackToleranceSecondsMax",
			Type:    "number",
			Value:   configv.PerTrackToleranceSecondsMax,
			Options: nil,
		},
		{
			Name:    "MaxTotalDifferenceSeconds",
			Type:    "number",
			Value:   configv.MaxTotalDifferenceSeconds,
			Options: nil,
		},
		{
			Name:    "AllowMissingTracks",
			Type:    "checkbox",
			Value:   configv.AllowMissingTracks,
			Options: nil,
		},
		{
			Name:    "AllowExtraTracks",
			Type:    "checkbox",
			Value:   configv.AllowExtraTracks,
			Options: nil,
		},
		{
			Name:    "AllowCountMismatchIfTotalMatch",
			Type:    "checkbox",
			Value:   configv.AllowCountMismatchIfTotalMatch,
			Options: nil,
		},
		{
			Name:    "ReplaceEmbeddedChapters",
			Type:    "checkbox",
			Value:   configv.ReplaceEmbeddedChapters,
			Options: nil,
		},
		{
			Name:    "ExceedToleranceIfTotalMatch",
			Type:    "checkbox",
			Value:   configv.ExceedToleranceIfTotalMatch,
			Options: nil,
		},
		{Name: "StrongRecThresh", Type: "number", Value: configv.StrongRecThresh, Options: nil},
		{Name: "MediumRecThresh", Type: "number", Value: configv.MediumRecThresh, Options: nil},
		{Name: "TrackTitleWeight", Type: "number", Value: configv.TrackTitleWeight, Options: nil},
		{Name: "TrackIndexWeight", Type: "number", Value: configv.TrackIndexWeight, Options: nil},
		{Name: "TrackLengthWeight", Type: "number", Value: configv.TrackLengthWeight, Options: nil},
		{Name: "TrackArtistWeight", Type: "number", Value: configv.TrackArtistWeight, Options: nil},
		{Name: "TrackIdWeight", Type: "number", Value: configv.TrackIdWeight, Options: nil},
		{
			Name:    "DiscoverSeriesAlbums",
			Type:    "checkbox",
			Value:   configv.DiscoverSeriesAlbums,
			Options: nil,
		},
	}

	return renderArrayItemFormWithIndex(
		prefix,
		i,
		"Data Import",
		configv.TemplatePath,
		configv,
		fields,
	)
}

func renderMediaListsForm(prefix string, i int, configv *config.MediaListsConfig) gomponents.Node {
	fields := []FormFieldDefinition{
		{Type: "custom", Value: oldNameInput(
			logger.JoinStrings(prefix, "_", strconv.Itoa(i)), configv.Name, false,
		)},
		{Name: "", Type: "removebutton", Value: "", Options: nil},
		{Name: "Name", Type: "text", Value: configv.Name, Options: nil},
		{Name: "DisplayName", Type: "text", Value: configv.DisplayName, Options: nil},
		{
			Name:    "TemplateList",
			Type:    "selectwithpreview",
			Value:   configv.TemplateList,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("list")),
		},
		{
			Name:    "TemplateQuality",
			Type:    "selectwithpreview",
			Value:   configv.TemplateQuality,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("quality")),
		},
		{
			Name:    "TemplateScheduler",
			Type:    "selectwithpreview",
			Value:   configv.TemplateScheduler,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("scheduler")),
		},
		{Name: "IgnoreMapLists", Type: "listselectarray", Value: configv.IgnoreMapLists},
		{Name: "ReplaceMapLists", Type: "listselectarray", Value: configv.ReplaceMapLists},
		{Name: "Enabled", Type: "checkbox", Value: configv.Enabled, Options: nil},
		{Name: "Addfound", Type: "checkbox", Value: configv.Addfound, Options: nil},
	}

	return renderArrayItemFormWithIndex(
		prefix,
		i,
		"List",
		cmp.Or(configv.DisplayName, configv.Name, configv.TemplateList),
		configv,
		fields,
	)
}

func renderMediaNotificationForm(
	prefix string,
	i int,
	configv *config.MediaNotificationConfig,
) gomponents.Node {
	fields := []FormFieldDefinition{
		{Name: "", Type: "removebutton", Value: "", Options: nil},
		{
			Name:    "MapNotification",
			Type:    "selectwithpreview",
			Value:   configv.MapNotification,
			Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("notification")),
		},
		{
			Name:  "Event",
			Type:  "select",
			Value: configv.Event,
			Options: convertMapToSelectOptions(
				map[string][]string{"options": providers.NotificationEvents},
			),
		},
		{Name: "Title", Type: "text", Value: configv.Title, Options: nil},
		{Name: "Message", Type: "textarea", Value: configv.Message, Options: nil},
		{Name: "ReplacedPrefix", Type: "text", Value: configv.ReplacedPrefix, Options: nil},
	}

	return renderArrayItemFormWithIndex(
		prefix,
		i,
		"Notification",
		mediaNotificationTitle(configv),
		configv,
		fields,
	)
}

// mediaNotificationTitle is "event → notification" of a media group's
// notification.
func mediaNotificationTitle(n *config.MediaNotificationConfig) string {
	return logger.JoinStringsSepSkipEmpty([]string{n.Event, n.MapNotification}, " → ")
}

// renderMediaForm renders one media entry; idx is the row index used in the
// form field names.
func renderMediaForm(
	typev string,
	idx int,
	configv *config.MediaTypeConfig,
	csrfToken string,
) gomponents.Node {
	group := logger.JoinStrings("media_", typev, "_", strconv.Itoa(idx))
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)

	collapseId := logger.JoinStrings(group, "_main_collapse")

	return html.Div(
		html.Class(ClassArrayItem),
		gomponents.Attr("data-group-type", mediaGroupTypeKey[typev]),
		html.Button(
			html.Class("card-header accordion-button w-100 border-0 px-3 py-3 fw-semibold"),
			html.Type("button"),
			gomponents.Attr("data-bs-toggle", "collapse"),
			gomponents.Attr("data-bs-target", logger.JoinStrings("#", collapseId)),
			gomponents.Attr("aria-expanded", "true"),
			gomponents.Attr("aria-controls", collapseId),
			html.I(html.Class("fas fa-film me-2 text-primary")),
			gomponents.Text(logger.JoinStrings("Media ", configv.Name)),
		),
		html.Div(
			html.ID(collapseId),
			html.Class(ClassCollapse),
			html.Div(
				html.Class(ClassCardBody),
				oldNameInput(
					logger.JoinStrings("media_main_", typev, "_", strconv.Itoa(idx)),
					configv.Name,
					false,
				),
				// Organized media sections
				renderMediaConfigSections(
					configv,
					typev,
					strconv.Itoa(idx),
					group,
					comments,
					displayNames,
					csrfToken,
				),
			),
		),
	)
}

// renderMediaConfigSections organizes media fields into logical groups.
func renderMediaConfigSections(
	configv *config.MediaTypeConfig,
	typev, idx, group string,
	comments map[string]string,
	displayNames map[string]string,
	csrfToken string,
) gomponents.Node {
	// Sanitize name for use in HTML ID (replace spaces and special characters)
	sanitizedName := strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-")
	accordionId := logger.JoinStrings("mediaConfigAccordion-", typev, "-", sanitizedName)

	// Prepare sub-arrays
	datav := make([]gomponents.Node, 0, len(configv.Data))
	for dataIndex, mediaType := range configv.Data {
		datav = append(
			datav,
			renderMediaDataForm(logger.JoinStrings(group, "_data"), dataIndex, &mediaType),
		)
	}

	DataImport := make([]gomponents.Node, 0, len(configv.DataImport))
	for dataImportIndex, mediaType := range configv.DataImport {
		DataImport = append(
			DataImport,
			renderMediaDataImportForm(
				logger.JoinStrings(group, "_dataimport"),
				dataImportIndex,
				&mediaType,
			),
		)
	}

	Lists := make([]gomponents.Node, 0, len(configv.Lists))
	for listIndex, mediaType := range configv.Lists {
		Lists = append(
			Lists,
			renderMediaListsForm(logger.JoinStrings(group, "_lists"), listIndex, &mediaType),
		)
	}

	Notification := make([]gomponents.Node, 0, len(configv.Notification))
	for notificationIndex, mediaType := range configv.Notification {
		Notification = append(
			Notification,
			renderMediaNotificationForm(
				logger.JoinStrings(group, "_notification"),
				notificationIndex,
				&mediaType,
			),
		)
	}

	return html.Div(
		html.Class("accordion"),
		html.ID(accordionId),
		// Basic Settings
		renderConfigGroupWithParent(
			"Basic Settings",
			logger.JoinStrings("basic-", typev, "-", configv.Name),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton", Value: "", Options: nil},
				{Name: "Name", Type: "text", Value: configv.Name, Options: nil},
				{Name: "DisplayName", Type: "text", Value: configv.DisplayName, Options: nil},
				{
					Name:    "Precache",
					Type:    "selectarray",
					Value:   configv.Precache,
					Options: precacheCacheOptions(typev),
					Note:    karaokePrecacheWarning(typev, configv.Precache),
				},
				{Name: "DisableDownload", Type: "checkbox", Value: configv.DisableDownload},
				{Name: "DisableShare", Type: "checkbox", Value: configv.DisableShare},
				{Name: "DisableFileDelete", Type: "checkbox", Value: configv.DisableFileDelete},
				{Name: "ArchivePath", Type: "folderpath", Value: configv.ArchivePath},
				{Name: "IntroVideo", Type: "text", Value: configv.IntroVideo, Options: nil},
				{
					Name:    "SubtitleLanguages",
					Type:    "array",
					Value:   configv.SubtitleLanguages,
					Options: nil,
				},
				{Name: "Naming", Type: "text", Value: configv.Naming, Options: nil},
				{
					Name:    "MetadataLanguage",
					Type:    "language",
					Value:   configv.MetadataLanguage,
					Options: nil,
				},
				{Name: "Structure", Type: "checkbox", Value: configv.Structure, Options: nil},
				{
					Name:  "AudibleRegion",
					Type:  "select",
					Value: configv.AudibleRegion,
					Options: convertMapToSelectOptions(map[string][]string{
						"options": {"", "us", "uk", "ca", "au", "de", "fr", "it", "es", "in", "jp"},
					}),
				},
			},
			logger.JoinStrings("media_main_", typev, "_", idx),
			comments,
			displayNames,
			accordionId,
		),
		// Quality & Templates
		renderConfigGroupWithParent(
			"Quality & Templates",
			logger.JoinStrings("quality-", typev, "-", strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "DefaultQuality",
					Type:    "select",
					Value:   configv.DefaultQuality,
					Options: convertMapToSelectOptions(database.GetSettingTemplatesFor("quality")),
				},
				{
					Name:  "DefaultResolution",
					Type:  "select",
					Value: configv.DefaultResolution,
					Options: convertMapToSelectOptions(
						database.GetSettingTemplatesFor("resolution"),
					),
				},
				{
					Name:    "TemplateQuality",
					Type:    "selectwithpreview",
					Value:   configv.TemplateQuality,
					Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("quality")),
				},
				{
					Name:    "TemplateScheduler",
					Type:    "selectwithpreview",
					Value:   configv.TemplateScheduler,
					Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("scheduler")),
				},
			},
			logger.JoinStrings("media_main_", typev, "_", idx),
			comments,
			displayNames,
			accordionId,
		),
		// Metadata & Search Settings
		renderConfigGroupWithParent(
			"Metadata & Search",
			logger.JoinStrings("metadata-", typev, "-", strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "MetadataTitleLanguages",
					Type:    "arrayselectarray",
					Value:   configv.MetadataTitleLanguages,
					Options: metadataTitleLanguageChoices(),
				},
				{
					Name:    "SearchmissingIncremental",
					Type:    "number",
					Value:   configv.SearchmissingIncremental,
					Options: nil,
				},
				{
					Name:    "SearchupgradeIncremental",
					Type:    "number",
					Value:   configv.SearchupgradeIncremental,
					Options: nil,
				},
			},
			logger.JoinStrings("media_main_", typev, "_", idx),
			comments,
			displayNames,
			accordionId,
		),
		// Data Sources
		renderMediaArraySection(
			"Data Sources",
			logger.JoinStrings("data-", typev, "-", configv.Name),
			datav,
			"Add Data Source",
			logger.JoinStrings("/admin/manage/mediadata/form/", typev, "/", idx),
			csrfToken,
			accordionId,
			"",
		),
		// Data Import (pictures are only scanned)
		renderMediaArraySection(
			"Data Import",
			logger.JoinStrings("import-", typev, "-", configv.Name),
			DataImport,
			"Add Data Import",
			logger.JoinStrings("/admin/manage/mediaimport/form/", typev, "/", idx),
			csrfToken,
			accordionId,
			typesIndexed,
		),
		// Lists (games and pictures have none)
		renderMediaArraySection(
			"Lists",
			logger.JoinStrings("lists-", typev, "-", configv.Name),
			Lists,
			"Add List",
			logger.JoinStrings("/admin/manage/medialists/form/", typev, "/", idx),
			csrfToken,
			accordionId,
			typesDownload,
		),
		// Notifications
		renderMediaArraySection(
			"Notifications",
			logger.JoinStrings("notifications-", typev, "-", configv.Name),
			Notification,
			"Add Notification",
			logger.JoinStrings("/admin/manage/medianotification/form/", typev, "/", idx),
			csrfToken,
			accordionId,
			typesDownload,
		),
	)
}

// renderMediaArraySection creates a collapsible section for array-based configurations.
// types are the media types it concerns ("" all).
func renderMediaArraySection(
	title, id string,
	items []gomponents.Node,
	addButtonText, addEndpoint, csrfToken, parentAccordion, types string,
) gomponents.Node {
	collapseClass := "accordion-collapse collapse"

	expanded := len(items) > 0 // Expand if has items
	if expanded {
		collapseClass = logger.JoinStrings(collapseClass, " show")
	}

	buttonClass := "accordion-button"
	if !expanded {
		buttonClass = logger.JoinStrings(buttonClass, " collapsed")
	}

	return html.Div(
		html.Class("accordion-item"),
		gomponents.If(types != "", gomponents.Attr("data-media-types", types)),
		html.H2(
			html.Class("accordion-header"),
			html.ID(logger.JoinStrings("heading", id)),
			html.Button(
				html.Class(buttonClass),
				html.Type("button"),
				gomponents.Attr("data-bs-toggle", "collapse"),
				gomponents.Attr("data-bs-target", logger.JoinStrings("#collapse", id)),
				gomponents.Attr("aria-expanded", strconv.FormatBool(expanded)),
				gomponents.Attr("aria-controls", logger.JoinStrings("collapse", id)),
				gomponents.Text(title),
				html.Span(
					html.Class("badge text-bg-secondary ms-2"),
					gomponents.Text(strconv.Itoa(len(items))),
				),
			),
		),
		html.Div(
			html.ID(logger.JoinStrings("collapse", id)),
			html.Class(collapseClass),
			gomponents.Attr("aria-labelledby", logger.JoinStrings("heading", id)),
			gomponents.Attr("data-bs-parent", logger.JoinStrings("#", parentAccordion)),
			html.Div(
				html.Class("accordion-body"),
				gomponents.If(len(items) > 0,
					html.Div(html.Class("mb-3"), gomponents.Group(items)),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-outline-secondary btn-sm"),
					hx.Post(addEndpoint),
					hx.Target(logger.JoinStrings("#collapse", id, " .accordion-body")),
					hx.Swap("beforeend"),
					hx.Headers(createHTMXHeaders(csrfToken)),
					html.I(html.Class("fas fa-plus me-2")),
					gomponents.Text(addButtonText),
				),
			),
		),
	)
}

// renderMediaGroupSection is a section of media groups with its add button.
func renderMediaGroupSection(
	title, typev string,
	groups []config.MediaTypeConfig,
	csrfToken, hint string,
) gomponents.Node {
	forms := make([]gomponents.Node, 0, len(groups))
	for groupIndex := range groups {
		forms = append(forms, renderMediaForm(typev, groupIndex, &groups[groupIndex], csrfToken))
	}

	return html.Div(
		html.Class("mb-4"),
		html.H4(gomponents.Text(title)),
		html.P(html.Class("text-muted small"), gomponents.Text(hint)),
		html.Div(html.ID(logger.JoinStrings(typev, "Container")), gomponents.Group(forms)),
		createAddButton(
			logger.JoinStrings("Add ", title, " Config"),
			logger.JoinStrings("#", typev, "Container"),
			logger.JoinStrings("/admin/manage/media/form/", typev),
			csrfToken,
		),
	)
}

// renderMediaConfig renders the media configuration section.
func renderMediaConfig(configv *config.MediaConfig, csrfToken string) gomponents.Node {
	Movies := make([]gomponents.Node, 0, len(configv.Movies))
	for movyIndex, mediaType := range configv.Movies {
		Movies = append(Movies, renderMediaForm("movies", movyIndex, &mediaType, csrfToken))
	}

	Series := make([]gomponents.Node, 0, len(configv.Series))
	for seriesIndex, mediaType := range configv.Series {
		Series = append(Series, renderMediaForm("series", seriesIndex, &mediaType, csrfToken))
	}

	Books := make([]gomponents.Node, 0, len(configv.Books))
	for bookIndex, mediaType := range configv.Books {
		Books = append(Books, renderMediaForm("books", bookIndex, &mediaType, csrfToken))
	}

	AudioBooks := make([]gomponents.Node, 0, len(configv.AudioBooks))
	for audioBookIndex, mediaType := range configv.AudioBooks {
		AudioBooks = append(
			AudioBooks,
			renderMediaForm("audiobooks", audioBookIndex, &mediaType, csrfToken),
		)
	}

	Music := make([]gomponents.Node, 0, len(configv.Music))
	for musicIndex, mediaType := range configv.Music {
		Music = append(Music, renderMediaForm("music", musicIndex, &mediaType, csrfToken))
	}

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderEnhancedPageHeader(
			"fa-solid fa-video",
			"Media Configuration",
			"Configure media types, lists, qualities, indexers, and organizational settings for movies, TV series, books, audiobooks, and music.",
		),

		html.Form(
			html.Class("config-form"),
			// Each group shows the fields of its own media type.
			typeFilterScript(),
			mediaListChoicesScript(),

			// Series section
			html.Div(
				html.Class("mb-4"),
				html.H4(gomponents.Text("Series")),
				html.Div(
					html.ID("seriesContainer"),
					gomponents.Group(Series),
					// Series items will be added here dynamically
				),
				createAddButton(
					"Add Series",
					"#seriesContainer",
					"/admin/manage/media/form/series",
					csrfToken,
				),
			),

			// Movies section
			html.Div(
				html.Class("mb-4"),
				html.H4(gomponents.Text("Movies")),
				html.Div(
					html.ID("moviesContainer"),
					gomponents.Group(Movies),
					// Movie items will be added here dynamically
				),
				createAddButton(
					"Add Movie",
					"#moviesContainer",
					"/admin/manage/media/form/movies",
					csrfToken,
				),
			),

			// Books section
			html.Div(
				html.Class("mb-4"),
				html.H4(gomponents.Text("Books")),
				html.Div(
					html.ID("booksContainer"),
					gomponents.Group(Books),
				),
				createAddButton(
					"Add Book Config",
					"#booksContainer",
					"/admin/manage/media/form/books",
					csrfToken,
				),
			),

			// AudioBooks section
			html.Div(
				html.Class("mb-4"),
				html.H4(gomponents.Text("AudioBooks")),
				html.Div(
					html.ID("audiobooksContainer"),
					gomponents.Group(AudioBooks),
				),
				createAddButton(
					"Add AudioBook Config",
					"#audiobooksContainer",
					"/admin/manage/media/form/audiobooks",
					csrfToken,
				),
			),

			// Music section
			html.Div(
				html.Class("mb-4"),
				html.H4(gomponents.Text("Music")),
				html.Div(
					html.ID("musicContainer"),
					gomponents.Group(Music),
				),
				createAddButton(
					"Add Music Config",
					"#musicContainer",
					"/admin/manage/media/form/music",
					csrfToken,
				),
			),

			renderMediaGroupSection(
				"Pictures",
				"pictures",
				configv.Pictures,
				csrfToken,
				t(
					"Folders of pictures for the Photos page: scanned, never downloaded or changed. Accounts see a group when picture_GROUPNAME is among their media groups.",
				),
			),
			renderMediaGroupSection(
				"Games",
				"games",
				configv.Games,
				csrfToken,
				t(
					"Game collections for the Games page: ROMs played in the browser, zipped DOS and Windows games. Accounts see a group when game_GROUPNAME is among their media groups.",
				),
			),
			renderMediaGroupSection(
				"Comics",
				"comics",
				configv.Comics,
				csrfToken,
				t(
					"Comic and manga groups, handled like books: lists, quality, indexer search, download and naming. The Library reads them in the browser (CBZ, CBR, CB7 page by page, PDF and EPUB). Accounts see a group when comic_GROUPNAME is among their media groups.",
				),
			),

			// Submit button
			createFormSubmitGroup(
				"Save Configuration",
				"#addalert",
				"/admin/config/media/update",
				csrfToken,
			),
			html.Div(html.ID("addalert")),
		),
	)
}
