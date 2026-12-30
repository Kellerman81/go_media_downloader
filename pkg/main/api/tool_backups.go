package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/cloudbackup"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Backups page (/admin/backups): the backup targets ([[backup]]) with
// their counts, last run and newest files; test a target, run now, retry
// the failed copies.

const backupJob = "RunBackups"

func init() {
	utils.RegisterGlobalJob(backupJob, cloudbackup.Run)
}

func findBackupTarget(name string) *config.BackupTargetConfig {
	items := config.GetSettingsBackupAll()
	for itemIndex := range items {
		t := items[itemIndex]
		if strings.EqualFold(t.Name, name) {
			return &t
		}
	}

	return nil
}

func backupFileState(f *database.BackupFile) (string, string) {
	switch {
	case f.RemovedAt.Valid:
		return logger.JoinStrings("copied, removed locally ", f.RemovedAt.Time.Local().
				Format("2006-01-02 15:04")),
			"text-muted"

	case f.UploadedAt.Valid && f.LastError != "":
		return logger.JoinStrings("copied ", f.UploadedAt.Time.Local().
			Format("2006-01-02 15:04"), "; ", f.LastError), "text-warning"

	case f.UploadedAt.Valid:
		return logger.JoinStrings(
			"copied ",
			f.UploadedAt.Time.Local().Format("2006-01-02 15:04"),
		), "text-success"

	case f.Attempts >= database.BackupMaxAttempts:
		return logger.JoinStrings("failed: ", f.LastError), "text-danger"
	case f.LastError != "":
		return logger.JoinStrings(
			"waiting (try ",
			strconv.Itoa(f.Attempts+1),
			"): ",
			f.LastError,
		), "text-warning"
	}

	return "waiting", ""
}

func renderBackupTargets(csrf string) gomponents.Node {
	targets := config.GetSettingsBackupAll()
	if len(targets) == 0 {
		return html.Div(
			html.Class("alert alert-info"),
			gomponents.Text("No backup targets yet: add one under Configuration → Backup."),
		)
	}

	button := func(action, name, icon, label, cls string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class(logger.JoinStrings("btn btn-sm ", cls)),
			hx.Post(logger.JoinStrings("/admin/backups/", action)),
			hx.Vals(string(jsonValue(map[string]string{"name": name}))),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target("#backupTargets"),
			hx.Swap("innerHTML"),
			gomponents.Attr("hx-indicator", "#backupSpin"),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	cards := make([]gomponents.Node, 0, len(targets))

	for targetIndex := range targets {
		t := targets[targetIndex]
		n := database.BackupCountsOf(&t.Name)

		last := "not run yet"
		if r, ok := cloudbackup.LastResult(t.Name); ok {
			last = logger.JoinStrings(r.At.Local().
				Format("2006-01-02 15:04"), ": ", strconv.Itoa(
				r.Queued,
			), " queued, ", strconv.Itoa(
				r.Uploaded,
			), " copied, ", strconv.Itoa(
				r.Removed,
			), " removed, ", strconv.Itoa(
				r.Failed,
			), " failed")
			if r.Err != "" {
				last = logger.JoinStrings(last, " (", r.Err, ")")
			}
		}

		rows := make([]gomponents.Node, 0)

		items := database.RecentBackupFiles(&t.Name, new(int(30)))
		for itemIndex := range items {
			f := items[itemIndex]
			state, cls := backupFileState(&f)

			rows = append(rows, html.Tr(
				html.Td(
					html.Class("text-break small"),
					gomponents.Text(f.Location),
					gomponents.If(
						f.Remote != "",
						html.Div(
							html.Class("text-muted"),
							gomponents.Text(logger.JoinStrings("→ ", f.Remote)),
						),
					),
				),
				html.Td(html.Class(logger.JoinStrings("small ", cls)), gomponents.Text(state)),
			))
		}

		removal := "kept"
		if t.RemoveLocal {
			removal = logger.JoinStrings(
				"removed ",
				strconv.Itoa(t.RemoveLocalAfterDays),
				" days after the copy",
			)
		}

		cards = append(cards, html.Div(
			html.Class("card border-0 shadow-sm mb-3"),
			html.Div(
				html.Class("card-body"),
				html.Div(
					html.Class("d-flex flex-wrap gap-2 align-items-center mb-2"),
					html.H5(html.Class("mb-0 me-2"), gomponents.Text(t.Name)),
					gomponents.If(
						!t.Enabled,
						html.Span(html.Class("badge bg-secondary"), gomponents.Text("off")),
					),
					html.Span(html.Class("flex-grow-1")),
					button("test", t.Name, "fa-plug", "Test", "btn-outline-secondary"),
					gomponents.If(
						n.Failed > 0,
						button("retry", t.Name, "fa-rotate", "Retry failed", "btn-outline-warning"),
					),
				),
				html.Div(
					html.Class("small text-muted mb-2"),
					gomponents.Text(
						logger.JoinStrings(t.Remote, " · ", logger.JoinStringsSep(
							t.MediaGroups,
							", ",
						), " · copied ", strconv.Itoa(
							t.CopyAfterDays,
						), " days after they were added, local files ", removal),
					),
				),
				html.Div(
					html.Class("mb-2"),
					html.Span(
						html.Class("badge bg-primary me-1"),
						gomponents.Text(logger.JoinStrings(strconv.Itoa(n.Pending), " waiting")),
					),
					html.Span(
						html.Class("badge bg-success me-1"),
						gomponents.Text(logger.JoinStrings(strconv.Itoa(n.Uploaded), " copied")),
					),
					html.Span(
						html.Class("badge bg-secondary me-1"),
						gomponents.Text(
							logger.JoinStrings(strconv.Itoa(n.Removed), " removed locally"),
						),
					),
					html.Span(
						html.Class("badge bg-danger me-1"),
						gomponents.Text(logger.JoinStrings(strconv.Itoa(n.Failed), " failed")),
					),
				),
				html.Div(
					html.Class("small mb-2"),
					gomponents.Text(logger.JoinStrings("Last run: ", last)),
				),
				gomponents.If(len(rows) > 0, html.Div(
					html.Class("table-responsive"),
					html.Table(
						html.Class("table table-sm align-middle mb-0"),
						html.TBody(rows...),
					),
				)),
			),
		))
	}

	return gomponents.Group(cards)
}

func adminPageBackups(c *gin.Context) {
	csrf := getCSRFToken(c)

	var buf strings.Builder

	page(c, "Backups", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-cloud-arrow-up",
			"Backups",
			"New files of media groups copied to cloud storages with rclone. The job Run Backups runs every hour while a target is enabled.",
		),
		html.P(
			html.A(
				html.Class("btn btn-sm btn-outline-secondary me-2"),
				html.Href("/admin/config/backup"),
				html.I(html.Class("fa-solid fa-gear me-1")),
				gomponents.Text("Configure backups"),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-primary"),
				hx.Post("/admin/backups/run"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#backupTargets"),
				hx.Swap("innerHTML"),
				gomponents.Attr("hx-indicator", "#backupSpin"),
				html.I(html.Class("fa-solid fa-play me-1")),
				gomponents.Text("Run now"),
			),
			html.Span(
				html.ID("backupSpin"),
				html.Class("htmx-indicator spinner-border spinner-border-sm ms-2"),
			),
			html.StyleEl(
				gomponents.Raw(
					"#backupSpin{display:none}#backupSpin.htmx-request{display:inline-block}",
				),
			),
		),
		html.Div(html.ID("backupTargets"), renderBackupTargets(csrf)),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleBackupAction is /admin/backups/:action (run, test or retry; name)
// and answers the targets.
func HandleBackupAction(c *gin.Context) {
	var alert string

	if !accessOf(c).Admin() {
		c.String(http.StatusForbidden, renderAlert("Only admins run backups.", "danger"))

		return
	}

	switch c.Param("action") {
	case "run":
		// Copies can take hours: in the background, not the request's context.
		go func() {
			if err := cloudbackup.Run(context.Background()); err != nil {
				logger.Logtype("warn", 0).Err(err).Msg("Backup")
			}
		}()

		alert = renderAlert(
			"Started: the counts change while it runs (reload the page).",
			"success",
		)

	case "test", "retry":
		t := findBackupTarget(c.PostForm("name"))
		if t == nil {
			alert = renderAlert("Unknown backup target.", "warning")

			break
		}

		if c.Param("action") == "retry" {
			database.RetryBackupFiles(&t.Name)

			alert = renderAlert(
				logger.JoinStrings(t.Name, ": the failed files are copied again at the next run."),
				"success",
			)

			break
		}

		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
		defer cancel()

		if err := cloudbackup.Test(ctx, t.Remote); err != nil {
			alert = renderAlert(logger.JoinStrings(t.Name, ": ", err.Error()), "danger")
		} else {
			alert = renderAlert(
				logger.JoinStrings(
					t.Name,
					": ",
					cloudbackup.Executable(),
					" reaches ",
					t.Remote,
					".",
				),
				"success",
			)
		}

	default:
		c.String(http.StatusNotFound, renderAlert("Unknown action.", "danger"))

		return
	}

	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		logger.JoinStrings(alert, renderComponentToString(renderBackupTargets(getCSRFToken(c)))),
	)
}
