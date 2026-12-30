package api

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The [[export]] section: exports of movies, series, music or audiobooks to lists, files,
// services and media server playlists (utils/exports.go).

// exportsMediaType: the group's media type can be exported (movies, series,
// music, audiobooks).
func exportsMediaType(t uint) bool {
	return t == config.MediaTypeMovie || t == config.MediaTypeSeries ||
		t == config.MediaTypeMusic ||
		t == config.MediaTypeAudiobook
}

// exportGroupOptions are the groups of the exportable media types.
func exportGroupOptions() []SelectOption {
	var out []SelectOption

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		if exportsMediaType(cfgp.IsType) {
			out = append(out, SelectOption{Value: cfgp.NamePrefix, Label: cfgp.NamePrefix})
		}

		return nil
	})

	slices.SortFunc(out, func(a, b SelectOption) int { return strings.Compare(a.Label, b.Label) })

	return out
}

// exportMediaListOptions are the media lists of those groups.
func exportMediaListOptions() []SelectOption {
	var out []SelectOption

	seen := make(map[string]bool)

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		if !exportsMediaType(cfgp.IsType) {
			return nil
		}

		for listIndex := range cfgp.Lists {
			if n := cfgp.Lists[listIndex].Name; !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(
					out,
					SelectOption{
						Value: n,
						Label: logger.JoinStrings(n, " (", cfgp.NamePrefix, ")"),
					},
				)
			}
		}

		return nil
	})

	slices.SortFunc(out, func(a, b SelectOption) int { return strings.Compare(a.Label, b.Label) })

	return out
}

// exportTargetListOptions are the [[lists]] entries an export can write.
func exportTargetListOptions() []string {
	out := []string{""}

	items := config.GetSettingsListAll()
	for itemIndex := range items {
		l := items[itemIndex]
		if slices.Contains(config.ExportListTypes, l.ListType) {
			out = append(out, l.Name)
		}
	}

	return out
}

func renderExportForm(idx int, configv *config.ExportConfig) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("export_", strconv.Itoa(idx))
	accordionID := logger.JoinStrings("exportConfigAccordion-", strconv.Itoa(idx))
	sel := func(opts ...string) []SelectOption {
		return convertMapToSelectOptions(map[string][]string{"options": opts})
	}

	return renderOptimizedArrayItemForm("export", configv.Name, "Export", configv, html.Div(
		html.Class("accordion"),
		html.ID(accordionID),
		renderConfigGroupWithParent(
			"Basic Settings",
			logger.JoinStrings("basic-export-", strconv.Itoa(idx)),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton"},
				{Name: "Name", Type: "text", Value: configv.Name},
				{Name: "Enabled", Type: "checkbox", Value: configv.Enabled},
				{
					Name:    "MediaType",
					Type:    "select",
					Value:   configv.MediaType,
					Options: sel(config.ExportMediaTypes...),
				},
				{Name: "Mode", Type: "select", Value: configv.Mode, Options: sel("add", "sync")},
				{Name: "Interval", Type: "text", Value: configv.Interval},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
		renderConfigGroupWithParent(
			"Source",
			logger.JoinStrings("source-export-", strconv.Itoa(idx)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "Source",
					Type:    "select",
					Value:   configv.Source,
					Options: sel(config.ExportSources...),
				},
				{
					Name:    "SourceGroups",
					Type:    "selectarray",
					Value:   configv.SourceGroups,
					Options: exportGroupOptions(),
				},
				{
					Name:    "SourceLists",
					Type:    "selectarray",
					Value:   configv.SourceLists,
					Options: exportMediaListOptions(),
				},
				{
					Name:    "SourceList",
					Type:    "select",
					Value:   configv.SourceList,
					Options: convertMapToSelectOptions(config.GetSettingTemplatesFor("list")),
				},
				{Name: "SourcePlaylist", Type: "text", Value: configv.SourcePlaylist},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
		renderConfigGroupWithParent(
			"Filters",
			logger.JoinStrings("filters-export-", strconv.Itoa(idx)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "SourceFilter",
					Type:    "select",
					Value:   configv.SourceFilter,
					Options: sel("all", "downloaded", "missing"),
				},
				{Name: "FilterGenres", Type: "array", Value: configv.FilterGenres},
				{Name: "FilterYears", Type: "array", Value: configv.FilterYears},
				{Name: "FilterPeople", Type: "array", Value: configv.FilterPeople},
				{Name: "FilterFolders", Type: "array", Value: configv.FilterFolders},
				{Name: "FilterRating", Type: "text", Value: configv.FilterRating},
				{
					Name:    "FilterRatingBy",
					Type:    "select",
					Value:   configv.FilterRatingBy,
					Options: sel("", "user", "site"),
				},
				{
					Name:    "FilterWatched",
					Type:    "select",
					Value:   configv.FilterWatched,
					Options: sel("", "watched", "unwatched"),
				},
				{Name: "FilterAccount", Type: "text", Value: configv.FilterAccount},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
		renderConfigGroupWithParent(
			"Target",
			logger.JoinStrings("target-export-", strconv.Itoa(idx)),
			false,
			[]FormFieldDefinition{
				{
					Name:    "Target",
					Type:    "select",
					Value:   configv.Target,
					Options: sel(config.ExportTargets...),
				},
				{
					Name:    "TargetList",
					Type:    "select",
					Value:   configv.TargetList,
					Options: sel(exportTargetListOptions()...),
				},
				{Name: "TargetFile", Type: "text", Value: configv.TargetFile},
				{Name: "PathMap", Type: "array", Value: configv.PathMap},
				{
					Name:    "PathStyle",
					Type:    "select",
					Value:   configv.PathStyle,
					Options: sel(config.ExportPathStyles...),
				},
				{Name: "PlaylistPerFolder", Type: "checkbox", Value: configv.PlaylistPerFolder},
				{Name: "ForAccounts", Type: "checkbox", Value: configv.ForAccounts},
				{Name: "PlaylistName", Type: "text", Value: configv.PlaylistName},
				{Name: "JellyfinUser", Type: "text", Value: configv.JellyfinUser},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
	))
}

func renderExportConfig(configv []config.ExportConfig, csrfToken string) gomponents.Node {
	return html.Div(
		renderGenericConfigSection(configv, csrfToken, RenderConfigOptions{
			Title: "Export Configuration",
			Subtitle: "Export movies, series, music or audiobooks from the database, media lists, another list or a playlist to a Trakt, TMDB, Plex or Jellyfin list, " +
				"a file (CSV, JSON, Letterboxd), a playlist file (M3U, PLS) of their files with the paths of another system, or a Plex/Jellyfin playlist. Run them and see their last result on the Exports page.",
			Icon:           "file-export",
			FormContainer:  "exportContainer",
			AddButtonText:  "Add Export",
			AddEndpoint:    "/admin/manage/export/form",
			SubmitEndpoint: "/admin/config/export/update",
		}, func(i int, cfg config.ExportConfig, _ string) gomponents.Node {
			return renderExportForm(i, &cfg)
		}),
		html.P(
			html.Class("mt-3"),
			html.A(
				html.Href("/admin/exports"),
				gomponents.Text("Exports page: run an export, last results"),
			),
		),
	)
}

// createExportConfig reads an export from the form.
func createExportConfig(index string, c *gin.Context) (config.ExportConfig, error) {
	var cfg config.ExportConfig

	builder := NewConfigBuilder(c, "export_"+index, "")

	builder.
		SetStringRequired(&cfg.Name, "Name").
		SetBool(&cfg.Enabled, "Enabled").
		SetString(&cfg.MediaType, "MediaType").
		SetString(&cfg.Mode, "Mode").
		SetString(&cfg.Interval, "Interval").
		SetString(&cfg.Source, "Source").
		SetStringMultiSelectArray(&cfg.SourceGroups, "SourceGroups").
		SetStringMultiSelectArray(&cfg.SourceLists, "SourceLists").
		SetString(&cfg.SourceList, "SourceList").
		SetString(&cfg.SourcePlaylist, "SourcePlaylist").
		SetString(&cfg.SourceFilter, "SourceFilter").
		SetStringArrayFromForm(&cfg.FilterGenres, "FilterGenres").
		SetStringArrayFromForm(&cfg.FilterYears, "FilterYears").
		SetStringArrayFromForm(&cfg.FilterPeople, "FilterPeople").
		SetStringArrayFromForm(&cfg.FilterFolders, "FilterFolders").
		SetString(&cfg.FilterRating, "FilterRating").
		SetString(&cfg.FilterRatingBy, "FilterRatingBy").
		SetString(&cfg.FilterWatched, "FilterWatched").
		SetString(&cfg.FilterAccount, "FilterAccount").
		SetString(&cfg.Target, "Target").
		SetString(&cfg.TargetList, "TargetList").
		SetString(&cfg.TargetFile, "TargetFile").
		SetStringArrayFromForm(&cfg.PathMap, "PathMap").
		SetString(&cfg.PathStyle, "PathStyle").
		SetBool(&cfg.PlaylistPerFolder, "PlaylistPerFolder").
		SetBool(&cfg.ForAccounts, "ForAccounts").
		SetString(&cfg.PlaylistName, "PlaylistName").
		SetString(&cfg.JellyfinUser, "JellyfinUser")

	return cfg, builder.Err()
}

// HandleExportConfigUpdate saves the [[export]] section.
func HandleExportConfigUpdate(c *gin.Context) {
	configs, err := parseConfigFromForm(c, "export", createExportConfig)
	if err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to parse export configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	if err := saveConfig(configs); err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to save export configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(200, renderAlert("Export configuration updated successfully!", "success"))
}
