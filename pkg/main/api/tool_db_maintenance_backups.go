package api

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Database Maintenance page's Backups: the files in ./backup (database
// backups data.db.<migration>.<time>, config backups config.toml.<time>)
// to download, and the current config.toml.

const backupDir = "./backup"

// backupFile is a file in the backup folder.
type backupFile struct {
	name string
	kind string
	size int64
	mod  time.Time
}

// backupKind names what a backup file is by its name.
func backupKind(name string) string {
	switch {
	case strings.HasPrefix(name, "config.toml."):
		return "Configuration"
	case strings.HasPrefix(name, "imdb.db."):
		return "IMDB database"
	case strings.HasPrefix(name, "data.db."):
		return "Database"
	}

	return "Other"
}

// listBackups are the files directly in the backup folder, newest first.
func listBackups(dir string) ([]backupFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	out := make([]backupFile, 0, len(entries))

	for entryIndex := range entries {
		e := entries[entryIndex]
		// Not the temporary files of a config write (.cfgwrite-*).
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		info, err := e.Info()
		if err != nil {
			continue
		}

		out = append(
			out,
			backupFile{
				name: e.Name(),
				kind: backupKind(e.Name()),
				size: info.Size(),
				mod:  info.ModTime(),
			},
		)
	}

	slices.SortFunc(out, func(a, b backupFile) int { return b.mod.Compare(a.mod) })

	return out, nil
}

// backupPath is the path of a listed backup file, or "" for any other name.
func backupPath(dir, name string) string {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return ""
	}

	files, err := listBackups(dir)
	if err != nil {
		return ""
	}

	for fileIndex := range files {
		f := files[fileIndex]
		if f.name == name {
			return filepath.Join(dir, name)
		}
	}

	return ""
}

// renderBackupsSection is the section of the page; the list reloads after
// a backup was made (the gmdBackups event).
func renderBackupsSection() gomponents.Node {
	return html.Div(
		html.Class("card mt-4"),
		html.Div(html.Class("card-header d-flex flex-wrap align-items-center gap-2"),
			html.H5(html.Class("card-title mb-0 flex-grow-1"),
				html.I(html.Class("fa-solid fa-box-archive me-2")), gomponents.Text("Backups")),
			html.A(
				html.Class("btn btn-sm btn-outline-primary"),
				html.Href("/admin/dbmaintenance/config"),
				html.Title("The configuration as it is now, with its API keys and passwords"),
				html.I(
					html.Class("fa-solid fa-download me-1"),
				),
				gomponents.Text("Current config.toml"),
			),
		),
		html.Div(html.Class("card-body"),
			html.P(html.Class("text-muted small"), gomponents.Text(
				"Database backups are made on the interval_database_backup schedule and with Create Database Backup above (max_database_backups are kept); "+
					"configuration backups with Backup & Save Configuration and before the program rewrites config.toml. "+
					"Both contain API keys and passwords: keep the downloads safe.",
			)),
			html.Div(
				html.ID("backupList"),
				hx.Get("/admin/dbmaintenance/backups"),
				hx.Trigger("load, gmdBackups from:body"),
				html.Span(html.Class("spinner-border spinner-border-sm")),
			),
		),
	)
}

// HandleBackupList is the list of backup files (/admin/dbmaintenance/backups).
func HandleBackupList(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")

	files, err := listBackups(backupDir)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("The backup folder can't be read: ", err.Error()),
				"danger",
			),
		)

		return
	}

	_ = renderBackupList(files).Render(c.Writer)
}

func renderBackupList(files []backupFile) gomponents.Node {
	if len(files) == 0 {
		return html.P(html.Class("text-muted mb-0"), gomponents.Text("No backups yet."))
	}

	rows := make([]gomponents.Node, 0, len(files))
	for fileIndex := range files {
		f := files[fileIndex]

		rows = append(rows, html.Tr(
			html.Td(html.Class("text-break"), html.Code(gomponents.Text(f.name))),
			html.Td(html.Class("d-none d-md-table-cell"), gomponents.Text(f.kind)),
			html.Td(html.Class("text-nowrap"), gomponents.Text(f.mod.Format("2006-01-02 15:04"))),
			html.Td(html.Class("text-end text-nowrap"), gomponents.Text(cacheSize(f.size))),
			html.Td(html.Class("text-end"),
				html.A(
					html.Class("btn btn-sm btn-outline-primary"),
					html.Href(logger.JoinStrings("/admin/dbmaintenance/backup/", f.name)),
					html.Title("Download"),
					gomponents.Attr("download", f.name),
					html.I(html.Class("fa-solid fa-download")),
				),
			),
		))
	}

	return html.Div(html.Class("table-responsive"),
		html.Table(html.Class("table table-sm align-middle mb-0"),
			html.THead(html.Tr(
				html.Th(gomponents.Text("File")),
				html.Th(html.Class("d-none d-md-table-cell"), gomponents.Text("Kind")),
				html.Th(gomponents.Text("Made")),
				html.Th(html.Class("text-end"), gomponents.Text("Size")),
				html.Th(),
			)),
			html.TBody(rows...),
		),
	)
}

// HandleBackupDownload sends a backup file
// (/admin/dbmaintenance/backup/:name).
func HandleBackupDownload(c *gin.Context) {
	path := backupPath(backupDir, c.Param("name"))
	if path == "" {
		c.String(http.StatusNotFound, "no such backup")

		return
	}

	c.FileAttachment(path, filepath.Base(path))
}

// HandleConfigDownload sends the current config.toml
// (/admin/dbmaintenance/config).
func HandleConfigDownload(c *gin.Context) {
	if _, err := os.Stat(config.Configfile); err != nil {
		c.String(http.StatusNotFound, "no config file")

		return
	}

	c.FileAttachment(config.Configfile, "config.toml")
}
