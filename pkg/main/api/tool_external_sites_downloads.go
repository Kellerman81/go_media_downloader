package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/sites"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Downloads section of the External Sites page: the downloads waiting
// on the Data queue and running (with yt-dlp's progress, each can be
// cancelled) and the history of the last ones (site_downloads), from the
// page and from the Library.

// Statuses of a site_downloads row.
const (
	siteDLQueued      = "queued"
	siteDLRunning     = "running"
	siteDLDone        = "done" // downloaded and imported
	siteDLNotImported = "not_imported"
	siteDLDeleted     = "deleted" // the import deleted it
	siteDLFailed      = "failed"
	siteDLCancelled   = "cancelled"
	siteDLInterrupted = "interrupted"
)

const siteDownloadsHistory = 50

const siteDownloadColumns = "id, created_at, started_at, ended_at, site, media_type, media_group, title, url, uploader, username, status, files, error, imported"

// siteDownloadsStart: rows still queued or running from before it were
// cut off when the program stopped.
var (
	siteDownloadsStart = time.Now()
	siteDownloadsStale sync.Once
)

// siteDownloadJob downloads a result and imports it, keeping its
// site_downloads row and the page's progress up to date.
func siteDownloadJob(
	ctx context.Context,
	key uint32,
	id int64,
	site *config.SiteConfig,
	r *sites.Result,
	prefix string,
) error {
	defer sites.Untrack(id)

	if err := ctx.Err(); err != nil {
		siteDownloadEnd(id, siteDLCancelled, nil, "")

		return err
	}

	database.ExecN(
		"update site_downloads set status = 'running', started_at = datetime('now','localtime') where id = ?",
		new(id),
	)
	siteDownloadGroup(id, site)
	sites.Update(id, sites.Progress{Phase: sites.PhaseDownload})

	files, err := sites.Download(
		sites.WithProgress(ctx, func(p sites.Progress) { sites.Update(id, p) }),
		site,
		r,
	)
	if err != nil {
		if ctx.Err() != nil {
			siteDownloadEnd(id, siteDLCancelled, nil, "")

			return ctx.Err()
		}

		logger.Logtype("error", 0).
			Err(err).
			Str("site", site.Name).
			Str("url", r.URL).
			Str("title", r.Title).
			Msg("External sites: download failed")
		siteDownloadEnd(id, siteDLFailed, nil, err.Error())

		return err
	}

	logger.Logtype("info", 0).
		Str("site", site.Name).
		Strs("files", files).
		Msg("External sites: downloaded")
	sites.Update(id, sites.Progress{Phase: sites.PhaseImport, Percent: 100})

	// The import takes the download's folders although they are new, and
	// tells what it did with each file.
	var (
		mu      sync.Mutex
		results []structure.ImportResult
	)

	siteDownloadGroup(id, site)

	cfgp, dir, _ := sites.Group(site)
	if cfgp != nil {
		prefix = cfgp.NamePrefix
	}

	if cfgp != nil && !cfgp.Structure {
		siteDownloadEnd(
			id,
			siteDLNotImported,
			files,
			"Left in the import folder: the media group doesn't organize downloads (structure is off)",
		)

		return nil
	}

	ictx := structure.WithImportWatch(
		ctx,
		siteDownloadFolders(dir, files),
		func(res structure.ImportResult) {
			mu.Lock()

			results = append(results, res)
			mu.Unlock()
		},
	)

	if err := utils.SingleJobs(ictx, logger.StrStructure, prefix, "", true, key); err != nil {
		if ctx.Err() != nil {
			siteDownloadEnd(id, siteDLCancelled, files, "Downloaded; the import was cancelled")

			return ctx.Err()
		}

		siteDownloadEnd(
			id,
			siteDLNotImported,
			files,
			logger.JoinStrings("Downloaded, but the import failed: ", err.Error()),
		)

		return err
	}

	mu.Lock()

	status, msg, imported := siteDownloadOutcome(results)
	mu.Unlock()

	siteDownloadEnd(id, status, files, msg)

	if imported != "" {
		database.ExecN("update site_downloads set imported = ? where id = ?", &imported, new(id))
	}

	return nil
}

// siteDownloadGroup takes the group from the download's row: it may have been
// renamed while the download waited or ran.
func siteDownloadGroup(id int64, site *config.SiteConfig) {
	if g := database.Getdatarow[string](
		false, "select media_group from site_downloads where id = ?", new(id),
	); g != "" {
		site.MediaGroup = g
	}
}

// siteDownloadFolders are the folders of the import folder dir the files
// are in.
func siteDownloadFolders(dir string, files []string) []string {
	var out []string

	for i := range files {
		rel, err := filepath.Rel(dir, files[i])
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}

		first, _, ok := strings.Cut(filepath.ToSlash(rel), "/")
		if !ok {
			continue
		}

		if f := filepath.Join(dir, first); !slices.Contains(out, f) {
			out = append(out, f)
		}
	}

	return out
}

// siteDownloadReasons say why the import left or deleted a file (the
// move_unprocessed reasons of the structure job).
var siteDownloadReasons = map[string]string{
	"wrong_language":   "wrong audio language",
	"wrong_runtime":    "the runtime doesn't fit the entry",
	"no_match":         "no list entry matched",
	"no_list":          "no list of the group has the entry",
	"lower_quality":    "the library already has a file at least as good",
	"unwanted_title":   "the title is unwanted (check_title)",
	"small_file":       "the file is smaller than min_video_size",
	"naming_failed":    "the file name couldn't be made",
	"subfiles_check":   "the folder's other files are refused",
	"disallowed":       "the folder or file name is disallowed",
	"unmatched_before": "it is on the unmatched list from an earlier try",
	"organize_failed":  "the import failed",
}

// siteDownloadOutcome sums up what the import did with the download's
// files: imported (the folders it went to), deleted, or left in the import
// folder, and why.
func siteDownloadOutcome(results []structure.ImportResult) (status, msg, imported string) {
	if len(results) == 0 {
		return siteDLNotImported, "The import didn't take it yet (another import was running? see the log): the next run of the group's structure job will", ""
	}

	var targets, reasons []string

	deleted := false

	for i := range results {
		r := &results[i]
		if r.Err == nil && r.Reason == "" {
			if r.Target != "" && !slices.Contains(targets, r.Target) {
				targets = append(targets, r.Target)
			}

			continue
		}

		deleted = deleted || r.Deleted

		why := siteDownloadReasons[r.Reason]
		if why == "" {
			why = cmp.Or(r.Reason, "not imported")
		}

		if r.Err != nil && !strings.EqualFold(r.Err.Error(), why) {
			why = logger.JoinStrings(why, " (", r.Err.Error(), ")")
		}

		if !slices.Contains(reasons, why) {
			reasons = append(reasons, why)
		}
	}

	imported = strings.Join(targets, "\n")

	switch {
	case len(reasons) == 0:
		return siteDLDone, "", imported
	case deleted:
		return siteDLDeleted, logger.JoinStrings(
			"The import deleted it: ",
			strings.Join(reasons, "; "),
		), imported

	default:
		return siteDLNotImported, logger.JoinStrings(
			"Left in the import folder: ",
			strings.Join(reasons, "; "),
		), imported
	}
}

func siteDownloadEnd(id int64, status string, files []string, msg string) {
	f := strings.Join(files, "\n")
	database.ExecN(
		"update site_downloads set status = ?, ended_at = datetime('now','localtime'), files = ?, error = ? where id = ?",
		new(status),
		&f,
		new(msg),
		new(id),
	)
}

// siteDownloadQueueID is the worker job of a waiting or running download.
func siteDownloadQueueID(job string) uint32 {
	for qid, q := range worker.GetQueues() {
		if q.Queue == worker.QueueData && q.Name == job {
			return qid
		}
	}

	return 0
}

// HandleSiteDownloads is the Downloads section (polled).
func HandleSiteDownloads(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderSiteDownloads(getCSRFToken(c))))
}

// HandleSiteDownloadCancel cancels a waiting or running download (id),
// then answers the section again. A file being imported stays where it is.
func HandleSiteDownloadCancel(c *gin.Context) {
	id, err := strconv.ParseInt(c.PostForm("id"), 10, 64)
	if err == nil {
		if a, ok := sites.Downloads()[id]; ok {
			worker.CancelQueueEntry(siteDownloadQueueID(a.Job))

			if a.Started.IsZero() {
				sites.Untrack(id)
				siteDownloadEnd(id, siteDLCancelled, nil, "")
			}

			logger.Logtype("info", 0).
				Str(logger.StrJob, a.Job).
				Str("user", accName(accessOf(c))).
				Msg("External sites: download cancelled")
		}
	}

	HandleSiteDownloads(c)
}

// HandleSiteDownloadsClear deletes the history (not the waiting and
// running downloads).
func HandleSiteDownloadsClear(c *gin.Context) {
	database.ExecN("delete from site_downloads where status not in ('queued', 'running')")
	HandleSiteDownloads(c)
}

func renderSiteDownloads(csrf string) gomponents.Node {
	siteDownloadsStale.Do(func() {
		before := siteDownloadsStart.Format(time.DateTime)
		msg := "The program stopped before the download ended"
		database.ExecN(
			"update site_downloads set status = 'interrupted', error = ? where status in ('queued', 'running') and created_at < ?",
			&msg,
			&before,
		)
	})

	act := sites.Downloads()
	queues := worker.GetQueues()

	rows := database.StructscanT[database.SiteDownload](
		false,
		0,
		logger.JoinStrings(
			"select ",
			siteDownloadColumns,
			" from site_downloads where status in ('queued', 'running') order by id",
		),
	)

	now := time.Now()
	running := make([]gomponents.Node, 0, len(rows))

	for i := range rows {
		r := &rows[i]

		a, ok := act[r.ID]
		if !ok {
			continue
		}

		// Removed from the queue elsewhere (the Queue page) before its turn.
		if a.Started.IsZero() && !siteDownloadQueued(queues, a.Job) {
			sites.Untrack(r.ID)
			siteDownloadEnd(r.ID, siteDLCancelled, nil, "Removed from the queue")

			continue
		}

		since := html.Span(
			html.Class("small text-muted"),
			gomponents.Text(
				logger.JoinStrings(
					"waiting for ",
					formatDuration(int64(now.Sub(siteDownloadWall(r.CreatedAt.Time)).Seconds())),
				),
			),
		)
		if !a.Started.IsZero() {
			since = html.Span(
				html.Class("small text-muted"),
				gomponents.Text(
					logger.JoinStrings(
						"running for ",
						formatDuration(int64(now.Sub(a.Started).Seconds())),
					),
				),
			)
		}

		running = append(running, html.Tr(
			html.Td(siteDownloadTitle(r)),
			html.Td(gomponents.Text(r.Site)),
			html.Td(siteDownloadInto(r)),
			html.Td(html.Style("min-width: 15rem"), siteDownloadProgress(&a), since),
			html.Td(html.Class("text-end"), html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-danger"),
				html.Title(
					"Cancel the download: a file being downloaded is removed by yt-dlp, a file being imported stays in the import folder",
				),
				hx.Post("/admin/sites/downloads/cancel"),
				hx.Vals(logger.JoinStrings(`{"id": "`, strconv.FormatInt(r.ID, 10), `"}`)),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#esDownloads"),
				hx.Confirm("Cancel this download?"),
				html.I(html.Class("fa-solid fa-xmark me-1")),
				gomponents.Text("Cancel"),
			)),
		))
	}

	hist := database.StructscanT[database.SiteDownload](
		false,
		siteDownloadsHistory,
		logger.JoinStrings(
			"select ",
			siteDownloadColumns,
			" from site_downloads where status not in ('queued', 'running') order by id desc limit ",
			strconv.Itoa(siteDownloadsHistory),
		),
	)

	history := make([]gomponents.Node, 0, len(hist))

	for i := range hist {
		r := &hist[i]

		took := ""
		if r.StartedAt.Valid && r.EndedAt.Valid {
			took = formatDuration(int64(r.EndedAt.Time.Sub(r.StartedAt.Time).Seconds()))
		}

		history = append(history, html.Tr(
			html.Td(
				html.Class("text-nowrap small"),
				gomponents.Text(r.CreatedAt.Time.Format("2006-01-02 15:04")),
			),
			html.Td(siteDownloadTitle(r)),
			html.Td(gomponents.Text(r.Site)),
			html.Td(siteDownloadInto(r)),
			html.Td(html.Class("small"), gomponents.Text(r.Username)),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(took)),
			html.Td(siteDownloadResult(r)),
		))
	}

	clearButton := gomponents.If(len(history) > 0, html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-secondary ms-auto"),
		hx.Post("/admin/sites/downloads/clear"),
		hx.Headers(wizardCSRFHeader(csrf)),
		hx.Target("#esDownloads"),
		hx.Confirm("Clear the download history? Waiting and running downloads stay."),
		html.I(html.Class("fa-solid fa-broom me-1")),
		gomponents.Text("Clear history"),
	))

	return html.Div(
		siteDownloadsCard(
			"fa-download",
			"Downloads waiting and running",
			"No download is waiting or running.",
			[]string{"Title", "Site", "Into", "Progress", ""},
			running,
			nil,
		),
		siteDownloadsCard(
			"fa-clock-rotate-left",
			"Download history",
			"Nothing downloaded yet.",
			[]string{
				"Added",
				"Title",
				"Site",
				"Into",
				"By",
				"Took",
				"Result",
			},
			history,
			clearButton,
		),
		gomponents.If(len(history) == siteDownloadsHistory, html.P(html.Class("small text-muted"),
			gomponents.Text(fmt.Sprintf("The last %d downloads.", siteDownloadsHistory)))),
	)
}

// siteDownloadWall reads a time of the table, stored as the local wall
// clock (datetime('now','localtime')) and scanned as UTC, as local time.
func siteDownloadWall(t time.Time) time.Time {
	return time.Date(
		t.Year(),
		t.Month(),
		t.Day(),
		t.Hour(),
		t.Minute(),
		t.Second(),
		t.Nanosecond(),
		time.Local,
	)
}

func siteDownloadQueued(queues map[uint32]syncops.Job, job string) bool {
	for _, q := range queues {
		if q.Queue == worker.QueueData && q.Name == job {
			return true
		}
	}

	return false
}

func siteDownloadsCard(
	icon, title, empty string,
	heads []string,
	rows []gomponents.Node,
	action gomponents.Node,
) gomponents.Node {
	th := make([]gomponents.Node, 0, len(heads))
	for i := range heads {
		th = append(th, html.Th(gomponents.Text(heads[i])))
	}

	return html.Div(html.Class("card mb-3"),
		html.Div(
			html.Class("card-header d-flex align-items-center"),
			html.H5(
				html.Class("card-title mb-0"),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2 text-primary"))),
				gomponents.Text(title),
			),
			html.Span(
				html.Class("badge bg-secondary ms-2"),
				gomponents.Text(strconv.Itoa(len(rows))),
			),
			action,
		),
		html.Div(
			html.Class("card-body p-0"),
			gomponents.If(
				len(rows) == 0,
				html.P(html.Class("text-muted m-3"), gomponents.Text(empty)),
			),
			gomponents.If(len(rows) > 0, html.Div(html.Class("table-responsive"),
				html.Table(html.Class("table table-sm table-hover align-middle mb-0"),
					html.THead(html.Tr(th...)),
					html.TBody(rows...)))),
		),
	)
}

func siteDownloadTitle(r *database.SiteDownload) gomponents.Node {
	title := gomponents.Text(r.Title)
	if r.URL != "" {
		title = html.A(
			html.Href(r.URL),
			html.Target("_blank"),
			html.Rel("noopener noreferrer"),
			gomponents.Text(r.Title),
		)
	}

	return html.Div(
		html.Div(html.Class("fw-semibold"), title),
		gomponents.If(
			r.Uploader != "",
			html.Div(html.Class("small text-muted"), gomponents.Text(r.Uploader)),
		),
	)
}

func siteDownloadInto(r *database.SiteDownload) gomponents.Node {
	return html.Span(
		html.Class("text-nowrap"),
		gomponents.Text(logger.JoinStrings(r.MediaType, " → ", r.MediaGroup)),
	)
}

func siteDownloadProgress(a *sites.Active) gomponents.Node {
	switch a.Phase {
	case sites.PhaseWaiting:
		return html.Span(html.Class("badge bg-secondary me-2"), gomponents.Text("Waiting"))
	case sites.PhaseProcessing:
		return html.Div(
			html.Span(html.Class("badge bg-info me-2"), gomponents.Text("Processing")),
			html.Span(
				html.Class("small text-muted"),
				gomponents.Text("merging, converting, tagging"),
			),
		)

	case sites.PhaseImport:
		return html.Div(html.Span(html.Class("badge bg-info me-2"), gomponents.Text("Importing")))
	}

	pct := min(100, int(a.Percent))
	detail := make([]string, 0, 3)

	if a.Total > 0 {
		detail = append(
			detail,
			logger.JoinStrings(siteDownloadBytes(a.Done), " of ", siteDownloadBytes(a.Total)),
		)
	}

	if a.Speed != "" {
		detail = append(detail, a.Speed)
	}

	if a.ETA != "" {
		detail = append(detail, logger.JoinStrings(a.ETA, " left"))
	}

	return html.Div(
		html.Div(html.Class("progress"), html.Style("height: 1rem"),
			html.Div(
				html.Class("progress-bar"),
				html.Role("progressbar"),
				html.Style(fmt.Sprintf("width: %d%%", pct)),
				gomponents.Attr(
					"aria-valuenow",
					strconv.Itoa(pct),
				),
				gomponents.Attr("aria-valuemin", "0"),
				gomponents.Attr("aria-valuemax", "100"),
				gomponents.Text(logger.JoinStrings(strconv.Itoa(pct), " %")),
			)),
		gomponents.If(
			len(detail) > 0,
			html.Div(html.Class("small text-muted"), gomponents.Text(strings.Join(detail, " · "))),
		),
	)
}

func siteDownloadBytes(b int64) string {
	const mib = 1 << 20

	if b >= 1<<30 {
		return fmt.Sprintf("%.2f GiB", float64(b)/(1<<30))
	}

	return fmt.Sprintf("%.1f MiB", float64(b)/mib)
}

func siteDownloadResult(r *database.SiteDownload) gomponents.Node {
	badge := map[string]string{
		siteDLDone:        "bg-success",
		siteDLNotImported: "bg-warning text-dark",
		siteDLDeleted:     "bg-danger",
		siteDLFailed:      "bg-danger",
		siteDLCancelled:   "bg-secondary",
		siteDLInterrupted: "bg-warning text-dark",
	}[r.Status]

	files := slices.DeleteFunc(
		strings.Split(r.Files, "\n"),
		func(s string) bool { return strings.TrimSpace(s) == "" },
	)
	names := make([]gomponents.Node, 0, len(files))

	for i := range files {
		names = append(
			names,
			html.Div(html.Class("small text-muted text-break"), html.Title(files[i]),
				gomponents.Text(filepath.Base(files[i]))),
		)
	}

	label := map[string]string{
		siteDLDone:        "imported",
		siteDLNotImported: "not imported",
		siteDLDeleted:     "deleted by the import",
	}[r.Status]

	var into []gomponents.Node

	for target := range strings.SplitSeq(r.Imported, "\n") {
		if target != "" {
			into = append(
				into,
				html.Div(
					html.Class("small text-success text-break"),
					gomponents.Text(logger.JoinStrings("→ ", target)),
				),
			)
		}
	}

	return html.Div(
		html.Span(
			html.Class(logger.JoinStrings("badge ", badge)),
			gomponents.Text(cmp.Or(label, r.Status)),
		),
		gomponents.Group(names),
		gomponents.Group(into),
		gomponents.If(
			r.Error != "",
			html.Div(html.Class("small text-danger text-break"), gomponents.Text(r.Error)),
		),
	)
}
