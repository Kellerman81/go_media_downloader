package api

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/cloudbackup"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The [[backup]] section: cloud backup targets of new library files
// (backup package, rclone).

// backupGroupOptions are the groups with library files.
func backupGroupOptions() []SelectOption {
	var out []SelectOption

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		switch cfgp.IsType {
		case config.MediaTypeMovie, config.MediaTypeSeries, config.MediaTypeMusic,
			config.MediaTypeAudiobook, config.MediaTypeBook, config.MediaTypeComic:
			out = append(out, SelectOption{Value: cfgp.NamePrefix, Label: cfgp.NamePrefix})
		}

		return nil
	})

	slices.SortFunc(out, func(a, b SelectOption) int { return strings.Compare(a.Label, b.Label) })

	return out
}

func renderBackupForm(idx int, configv *config.BackupTargetConfig) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("backup_", strconv.Itoa(idx))
	accordionID := logger.JoinStrings("backupConfigAccordion-", strconv.Itoa(idx))

	return renderOptimizedArrayItemForm("backup", configv.Name, "Backup", configv, html.Div(
		html.Class("accordion"),
		html.ID(accordionID),
		oldNameInput(group, configv.Name, false),
		renderConfigGroupWithParent(
			"Target",
			logger.JoinStrings("basic-backup-", strconv.Itoa(idx)),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton"},
				{Name: "Name", Type: "text", Value: configv.Name},
				{Name: "Enabled", Type: "checkbox", Value: configv.Enabled},
				{Name: "Remote", Type: "text", Value: configv.Remote},
				{
					Name:    "MediaGroups",
					Type:    "selectarray",
					Value:   configv.MediaGroups,
					Options: backupGroupOptions(),
				},
				{Name: "BwLimit", Type: "text", Value: configv.BwLimit},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
		renderConfigGroupWithParent(
			"When",
			logger.JoinStrings("when-backup-", strconv.Itoa(idx)),
			false,
			[]FormFieldDefinition{
				{Name: "CopyAfterDays", Type: "number", Value: configv.CopyAfterDays},
				{Name: "BackupExisting", Type: "checkbox", Value: configv.BackupExisting},
				{Name: "RemoveLocal", Type: "checkbox", Value: configv.RemoveLocal},
				{Name: "RemoveLocalAfterDays", Type: "number", Value: configv.RemoveLocalAfterDays},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
	))
}

func renderBackupConfig(configv []config.BackupTargetConfig, csrfToken string) gomponents.Node {
	return html.Div(
		renderGenericConfigSection(configv, csrfToken, RenderConfigOptions{
			Title: "Backup Configuration",
			Subtitle: "Copy new files of media groups to cloud storages with rclone (S3 and compatible, SFTP, FTP, WebDAV, Google Drive, OneDrive, Box, Azure Blob, ...), " +
				"after a waiting time, and remove them locally later if you want. rclone and its config file are set under General → External Tools.",
			Icon:           "cloud-arrow-up",
			FormContainer:  "backupContainer",
			AddButtonText:  "Add Backup Target",
			AddEndpoint:    "/admin/manage/backup/form",
			SubmitEndpoint: "/admin/config/backup/update",
		}, func(i int, cfg config.BackupTargetConfig, _ string) gomponents.Node {
			return renderBackupForm(i, &cfg)
		}),
		html.P(
			html.Class("mt-3"),
			html.A(
				html.Href("/admin/backups"),
				gomponents.Text("Backups page: test a target, run now, copied and failed files"),
			),
		),
		html.Div(
			html.ID("rcPanel"),
			hx.Get("/admin/backups/remotes"),
			hx.Trigger("load"),
			hx.Swap("outerHTML"),
			html.Div(
				html.Class("text-muted small mt-4"),
				gomponents.Text("Loading the rclone remotes ..."),
			),
		),
	)
}

// createBackupConfig reads a backup target from the form.
func createBackupConfig(index string, c *gin.Context) (config.BackupTargetConfig, error) {
	var cfg config.BackupTargetConfig

	builder := NewConfigBuilder(c, "backup_"+index, "")

	builder.
		SetStringRequired(&cfg.Name, "Name").
		SetBool(&cfg.Enabled, "Enabled").
		SetString(&cfg.Remote, "Remote").
		SetStringMultiSelectArray(&cfg.MediaGroups, "MediaGroups").
		SetString(&cfg.BwLimit, "BwLimit").
		SetInt(&cfg.CopyAfterDays, "CopyAfterDays").
		SetBool(&cfg.BackupExisting, "BackupExisting").
		SetBool(&cfg.RemoveLocal, "RemoveLocal").
		SetInt(&cfg.RemoveLocalAfterDays, "RemoveLocalAfterDays")

	return cfg, builder.Err()
}

// HandleBackupConfigUpdate saves the [[backup]] section.
func HandleBackupConfigUpdate(c *gin.Context) {
	configs, err := parseConfigFromForm(c, "backup", createBackupConfig)
	if err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to parse backup configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	saved := config.GetSettingsBackupAll()
	renamed := renamedRows(c, "backup_", func(name string) bool {
		return slices.ContainsFunc(
			saved,
			func(t config.BackupTargetConfig) bool { return t.Name == name },
		)
	})

	if err := saveConfig(configs); err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to save backup configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	names := oldNameUpdates(c, "backup_")

	if err := cloudbackup.RenameTargets(renamed); err != nil {
		c.String(200, logger.JoinStrings(renderAlert(logger.JoinStrings(
			"Backup configuration saved, but the records of the renamed targets keep the old name: ",
			err.Error(),
		), "warning"), names))

		return
	}

	c.String(200, logger.JoinStrings(
		renderAlert("Backup configuration updated successfully!", "success"),
		names,
	))
}
