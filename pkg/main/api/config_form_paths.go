package api

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

var (
	commonVideoExtensions = configChoices(
		".mkv",
		".mp4",
		".avi",
		".m4v",
		".mov",
		".wmv",
		".webm",
		".mpg",
		".mpeg",
		".ts",
		".m2ts",
	)
	commonOtherExtensions = configChoices(
		".srt",
		".ass",
		".ssa",
		".vtt",
		".sub",
		".idx",
		".nfo",
		".jpg",
		".jpeg",
		".png",
	)
	commonAudioExtensions = configChoices(
		".flac",
		".mp3",
		".m4a",
		".m4b",
		".aac",
		".ogg",
		".opus",
		".wav",
		".alac",
		".aiff",
		".wma",
	)
	commonBookExtensions  = configChoices(".epub", ".pdf", ".mobi", ".azw", ".azw3", ".fb2", ".txt")
	commonComicExtensions = configChoices(".cbz", ".cbr", ".cb7", ".pdf", ".epub")
)

// renderPathsForm renders one row; idx is the row index used in the form field names.
func renderPathsForm(idx int, configv *config.PathsConfig, csrfToken string) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("paths_", strconv.Itoa(idx))

	return renderOptimizedArrayItemForm("paths", configv.Name, "Path", configv,
		renderPathsConfigSections(configv, group, comments, displayNames, csrfToken))
}

// renderPathsConfigSections organizes path fields into logical groups.
func renderPathsConfigSections(
	configv *config.PathsConfig,
	group string,
	comments map[string]string,
	displayNames map[string]string,
	csrfToken string,
) gomponents.Node {
	// Sanitize name for use in HTML ID (replace spaces and special characters)
	sanitizedName := strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-")
	accordionId := logger.JoinStrings("pathsConfigAccordion-", sanitizedName)

	return html.Div(
		html.Class("accordion"),
		html.ID(accordionId),
		// Basic Settings
		renderConfigGroupWithParent(
			"Basic Settings",
			logger.JoinStrings("basic-paths-", sanitizedName),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton", Value: "", Options: nil},
				{Name: "Name", Type: "text", Value: configv.Name, Options: nil},
				{Name: "Path", Type: "folderpath", Value: configv.Path, Options: nil},
				{
					Name:    "",
					Type:    "custom",
					Value:   renderPathCheckControl(csrfToken, logger.JoinStrings(group, "_Path")),
					Options: nil,
				},
				{Name: "Upgrade", Type: "checkbox", Value: configv.Upgrade, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// File Extensions
		renderConfigGroupWithParent(
			"File Extensions",
			logger.JoinStrings("extensions-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{
					Name:    "AllowedVideoExtensions",
					Type:    "extensionarray",
					Value:   configv.AllowedVideoExtensions,
					Options: commonVideoExtensions,
				},
				{
					Name:    "AllowedOtherExtensions",
					Type:    "extensionarray",
					Value:   configv.AllowedOtherExtensions,
					Options: commonOtherExtensions,
				},
				{
					Name:    "AllowedVideoExtensionsNoRename",
					Type:    "extensionarray",
					Value:   configv.AllowedVideoExtensionsNoRename,
					Options: commonVideoExtensions,
				},
				{
					Name:    "AllowedOtherExtensionsNoRename",
					Type:    "extensionarray",
					Value:   configv.AllowedOtherExtensionsNoRename,
					Options: commonOtherExtensions,
				},
				{
					Name:    "AllowedAudioExtensions",
					Type:    "extensionarray",
					Value:   configv.AllowedAudioExtensions,
					Options: commonAudioExtensions,
				},
				{
					Name:    "AllowedAudioExtensionsNoRename",
					Type:    "extensionarray",
					Value:   configv.AllowedAudioExtensionsNoRename,
					Options: commonAudioExtensions,
				},
				{
					Name:    "AllowedBookExtensions",
					Type:    "extensionarray",
					Value:   configv.AllowedBookExtensions,
					Options: commonBookExtensions,
				},
				{
					Name:    "AllowedBookExtensionsNoRename",
					Type:    "extensionarray",
					Value:   configv.AllowedBookExtensionsNoRename,
					Options: commonBookExtensions,
				},
				{
					Name:    "AllowedComicExtensions",
					Type:    "extensionarray",
					Value:   configv.AllowedComicExtensions,
					Options: commonComicExtensions,
				},
				{
					Name:    "AllowedComicExtensionsNoRename",
					Type:    "extensionarray",
					Value:   configv.AllowedComicExtensionsNoRename,
					Options: commonComicExtensions,
				},
				{Name: "Blocked", Type: "array", Value: configv.Blocked, Options: nil},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Import folders: what is imported and what is cleaned up.
		renderConfigGroupWithParent(
			"Import Filters and Cleanup",
			logger.JoinStrings("filtering-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{Name: "MinVideoSize", Type: "number", Value: configv.MinVideoSize, Options: nil},
				{Name: "CleanupsizeMB", Type: "number", Value: configv.CleanupsizeMB, Options: nil},
				{Name: "Disallowed", Type: "array", Value: configv.Disallowed, Options: nil},
				{
					Name:    "DeleteDisallowed",
					Type:    "checkbox",
					Value:   configv.DeleteDisallowed,
					Options: nil,
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Release sizes of the searches, free space before a download.
		renderConfigGroupWithParent(
			"Release Sizes and Free Space",
			logger.JoinStrings("sizes-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{Name: "MinSize", Type: "number", Value: configv.MinSize, Options: nil},
				{Name: "MaxSize", Type: "number", Value: configv.MaxSize, Options: nil},
				{Name: "MinFreeSpaceGB", Type: "number", Value: configv.MinFreeSpaceGB},
				{
					Name:  "StorageLowSpacePercent",
					Type:  "number",
					Value: configv.StorageLowSpacePercent,
				},
				{
					Name:  "StorageCriticalSpacePercent",
					Type:  "number",
					Value: configv.StorageCriticalSpacePercent,
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Scanning Settings
		renderConfigGroupWithParent(
			"Search Wait Days",
			logger.JoinStrings("scanning-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{
					Name:    "UpgradeScanInterval",
					Type:    "number",
					Value:   configv.UpgradeScanInterval,
					Options: nil,
				},
				{
					Name:    "MissingScanInterval",
					Type:    "number",
					Value:   configv.MissingScanInterval,
					Options: nil,
				},
				{
					Name:    "MissingScanReleaseDatePre",
					Type:    "number",
					Value:   configv.MissingScanReleaseDatePre,
					Options: nil,
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// Quality Control
		renderConfigGroupWithParent(
			"Quality Control and Languages",
			logger.JoinStrings("quality-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{Name: "CheckRuntime", Type: "checkbox", Value: configv.CheckRuntime, Options: nil},
				{
					Name:    "MaxRuntimeDifference",
					Type:    "number",
					Value:   configv.MaxRuntimeDifference,
					Options: nil,
				},
				{
					Name:    "DeleteWrongRuntime",
					Type:    "checkbox",
					Value:   configv.DeleteWrongRuntime,
					Options: nil,
				},
				{
					Name:    "DeleteWrongLanguage",
					Type:    "checkbox",
					Value:   configv.DeleteWrongLanguage,
					Options: nil,
				},
				{
					Name:    "AllowedLanguages",
					Type:    "array",
					Value:   configv.AllowedLanguages,
					Options: nil,
				},
				{
					Name:    "DetectAudioLanguage",
					Type:    "checkbox",
					Value:   configv.DetectAudioLanguage,
					Options: nil,
				},
				{
					Name:  "AudioLanguageSource",
					Type:  "select",
					Value: cmp.Or(configv.AudioLanguageSource, "tags"),
					Options: convertMapToSelectOptions(
						map[string][]string{"options": audioLanguageSources},
					),
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// File Organization
		renderConfigGroupWithParent(
			"File Organization",
			logger.JoinStrings("organization-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{Name: "Replacelower", Type: "checkbox", Value: configv.Replacelower, Options: nil},
				{Name: "Usepresort", Type: "checkbox", Value: configv.Usepresort, Options: nil},
				{
					Name:    "PresortFolderPath",
					Type:    "folderpath",
					Value:   configv.PresortFolderPath,
					Options: nil,
				},
				{Name: "MoveReplaced", Type: "checkbox", Value: configv.MoveReplaced, Options: nil},
				{
					Name:    "MoveReplacedTargetPath",
					Type:    "folderpath",
					Value:   configv.MoveReplacedTargetPath,
					Options: nil,
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
		// File Permissions
		renderConfigGroupWithParent(
			"File Permissions",
			logger.JoinStrings("permissions-paths-", sanitizedName),
			false,
			[]FormFieldDefinition{
				{Name: "SetChmod", Type: "permissions", Value: configv.SetChmod, Options: nil},
				{
					Name:    "SetChmodFolder",
					Type:    "permissions",
					Value:   configv.SetChmodFolder,
					Options: nil,
				},
			},
			group,
			comments,
			displayNames,
			accordionId,
		),
	)
}

// renderPathsConfig renders the paths configuration section
// renderPathsConfig renders the paths configuration section.
func renderPathsConfig(configv []config.PathsConfig, csrfToken string) gomponents.Node {
	options := RenderConfigOptions{
		Title: "Paths Configuration",
		Subtitle: "Folders and how files in them are handled. A path is a library folder (data of a media group), an import folder " +
			"(data_import) or a download folder (template_path_nzb of a quality's indexer). The header shows each path's uses, the badges after a setting the uses it is read for.",
		Icon:           "folder",
		AddButtonText:  "Add Path",
		AddEndpoint:    "/admin/manage/paths/form",
		FormContainer:  "pathsContainer",
		SubmitEndpoint: "/admin/config/path/update",
		TypeFilter:     true,
		Extra:          renderPathRoleFilter(),
	}

	return renderGenericConfigSection(
		configv,
		csrfToken,
		options,
		func(i int, config config.PathsConfig, itemCsrfToken string) gomponents.Node {
			return renderPathsForm(i, &config, itemCsrfToken)
		},
	)
}

// pathRoleBadges are a path's uses by kind: library (data), import
// (data_import) and download folder (template_path_nzb), each naming
// the groups or qualities in its title.
func pathRoleBadges(name string) gomponents.Node {
	roles := []struct{ field, label, class string }{
		{"data", "Library", "bg-success-subtle text-success-emphasis"},
		{"data_import", "Import", "bg-warning-subtle text-warning-emphasis"},
		{"template_path_nzb", "Download", "bg-info-subtle text-info-emphasis"},
	}

	uses := config.TemplateUses("path", name)
	badges := make([]gomponents.Node, 0, len(roles))

	for roleIndex := range roles {
		r := roles[roleIndex]

		var owners []string

		for useIndex := range uses {
			u := uses[useIndex]
			if u.Field == r.field && !slices.Contains(owners, u.String()) {
				owners = append(owners, u.String())
			}
		}

		if len(owners) > 0 {
			badges = append(
				badges,
				html.Span(
					html.Class(logger.JoinStrings("badge fw-normal ms-2 ", r.class)),
					html.Title(
						logger.JoinStrings(r.field, ": ", logger.JoinStringsSep(owners, ", ")),
					),
					gomponents.Text(r.label),
				),
			)
		}
	}

	return gomponents.Group(badges)
}

func renderPermissionInput(name, value string) gomponents.Node {
	options := []gomponents.Node{
		html.Option(html.Value(""), gomponents.Text("Permission presets")),
		html.Option(html.Value(""), gomponents.Text("Use application defaults")),
	}
	presets := []struct{ file, folder, label string }{
		{"0600", "0700", "Owner only"},
		{"0640", "0750", "Owner can write, group can read"},
		{"0644", "0755", "Owner can write, everyone can read"},
		{"0660", "0770", "Owner and group can write"},
		{"0664", "0775", "Owner and group can write, everyone can read"},
		{"0666", "0777", "Everyone can write"},
	}

	for presetIndex := range presets {
		preset := presets[presetIndex]
		mode := preset.file

		if strings.HasSuffix(name, "_SetChmodFolder") {
			mode = preset.folder
		}

		options = append(
			options,
			html.Option(
				html.Value(mode),
				gomponents.Text(logger.JoinStrings(t(preset.label), " (", mode, ")")),
			),
		)
	}

	return html.Div(html.Class("input-group"),
		html.Input(
			html.Class("form-control font-monospace"),
			html.Type("text"),
			html.ID(
				name,
			),
			html.Name(name),
			html.Value(value),
			gomponents.Attr("pattern", "[0-7]{3,4}"),
			gomponents.Attr("inputmode", "numeric"),
		),
		html.Select(
			html.Class("form-select"),
			gomponents.Attr("aria-label", "Permission presets"),
			gomponents.Attr(
				"onchange",
				"if(this.selectedIndex){this.previousElementSibling.value=this.value;this.selectedIndex=0}",
			),
			gomponents.Group(options),
		),
	)
}
