package api

import (
	"cmp"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Conversions page (/admin/conversions): the file being converted now
// with its progress, the files waiting for their turn (one conversion runs
// at a time: the Library's, the import's and the picture groups') and the
// Library's conversion jobs on the Data queue that haven't reached their
// files yet. Each can be cancelled.

// ConversionsPage shows the conversions.
func ConversionsPage(c *gin.Context) {
	csrf := getCSRFToken(c)

	pageNode := page(c, "Conversions", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"",
			"Conversions",
			"The file being converted now, the files waiting for their turn and the Library's queued conversion jobs. One conversion runs at a time.",
		),
		html.Div(
			html.ID("conv-region"),
			hx.Get("/admin/conversions/partial"),
			hx.Trigger("every 3s [!document.querySelector('.modal.show')]"),
			hx.Swap("innerHTML"),
			renderConversions(csrf),
		),
	))

	var buf strings.Builder

	pageNode.Render(&buf)
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, buf.String())
}

// HandleConversionsPartial is the live part of the page (polled).
func HandleConversionsPartial(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderConversions(getCSRFToken(c))))
}

// HandleConversionCancel cancels a conversion (conv=<id>: the file is
// skipped, a Library job goes on with its next file, the import and the
// picture groups take the file unconverted) or a queued Library job
// (job=<id>: all its files), then answers the live part again.
func HandleConversionCancel(c *gin.Context) {
	if id, err := strconv.ParseUint(c.PostForm("conv"), 10, 64); err == nil {
		if convert.Cancel(id) {
			logger.Logtype("info", 0).
				Uint64("conversion", id).
				Str("user", accName(accessOf(c))).
				Msg("conversion cancelled")
		}
	}

	if id, err := strconv.ParseUint(c.PostForm("job"), 10, 32); err == nil {
		if job, ok := worker.GetQueues()[uint32(id)]; ok && conversionJob(&job) {
			worker.CancelQueueEntry(uint32(id))
			logger.Logtype("info", 0).
				Str(logger.StrJob, job.Name).
				Str("user", accName(accessOf(c))).
				Msg("conversion job cancelled")
		}
	}

	HandleConversionsPartial(c)
}

func conversionJob(j *syncops.Job) bool {
	return j.Queue == worker.QueueData && strings.HasPrefix(j.Name, libConvertJobPrefix)
}

func renderConversions(csrf string) gomponents.Node {
	conv := convert.Jobs()

	var running, waiting []gomponents.Node

	now := time.Now()

	for i := range conv {
		j := &conv[i]
		cancel := conversionCancelButton(csrf, "conv", strconv.FormatUint(j.ID, 10),
			"Cancel: the file stays as it is (the import and picture groups take it unconverted)")

		file := html.Td(
			html.Span(
				html.Class("fw-semibold"),
				html.Title(j.Path),
				gomponents.Text(filepath.Base(j.Path)),
			),
			html.Div(
				html.Class("small text-muted text-break"),
				gomponents.Text(filepath.Dir(j.Path)),
			),
		)

		if j.Running() {
			running = append(running, html.Tr(
				file,
				html.Td(gomponents.Text(j.Template)),
				html.Td(gomponents.Text(j.Source)),
				html.Td(html.Style("min-width: 14rem"), conversionProgress(j)),
				html.Td(gomponents.Text(formatDuration(int64(now.Sub(j.Started).Seconds())))),
				html.Td(html.Class("text-end"), cancel),
			))

			continue
		}

		waiting = append(waiting, html.Tr(
			file,
			html.Td(gomponents.Text(j.Template)),
			html.Td(gomponents.Text(j.Source)),
			html.Td(gomponents.Text(formatDuration(int64(now.Sub(j.Added).Seconds())))),
			html.Td(html.Class("text-end"), cancel),
		))
	}

	queues := worker.GetQueues()
	ids := make([]uint32, 0, len(queues))

	for id, q := range queues {
		if conversionJob(&q) {
			ids = append(ids, id)
		}
	}

	slices.SortFunc(ids, func(a, b uint32) int {
		if c := queues[a].Added.Compare(queues[b].Added); c != 0 {
			return c
		}

		return cmp.Compare(a, b)
	})

	jobs := make([]gomponents.Node, 0, len(ids))

	for i := range ids {
		q := queues[ids[i]]
		state := html.Span(html.Class("badge bg-secondary"), gomponents.Text("Queued"))

		if !q.Started.IsZero() {
			state = html.Span(html.Class("badge bg-primary"), gomponents.Text("Running"))
		}

		jobs = append(jobs, html.Tr(
			html.Td(gomponents.Text(q.Name)),
			html.Td(state),
			html.Td(gomponents.Text(q.Added.Format("2006-01-02 15:04:05"))),
			html.Td(
				html.Class("text-end"),
				conversionCancelButton(csrf, "job", strconv.FormatUint(uint64(ids[i]), 10),
					"Cancel the job: its files not converted yet stay as they are"),
			),
		))
	}

	return html.Div(
		conversionCard("fa-gears", "Converting now", "Nothing is being converted.",
			[]string{"File", "Template", "From", "Progress", "Running for", ""}, running),
		conversionCard("fa-hourglass-half", "Waiting for their turn", "No file is waiting.",
			[]string{"File", "Template", "From", "Waiting for", ""}, waiting),
		conversionCard("fa-list-ol", "Library conversion jobs", "No conversion job is queued.",
			[]string{"Job", "State", "Added", ""}, jobs),
		html.P(html.Class("small text-muted"), gomponents.Text(
			"A Library job converts its files one after the other: its file being converted or waiting is listed above, the files after it aren't yet. Cancelling a file skips it; cancelling the job skips its remaining files.",
		)),
	)
}

func conversionCard(
	icon, title, empty string,
	heads []string,
	rows []gomponents.Node,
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

func conversionProgress(j *convert.Job) gomponents.Node {
	if j.Duration <= 0 {
		return html.Span(html.Class("text-muted"), gomponents.Text(
			logger.JoinStrings(formatDuration(int64(j.Position.Seconds())), " converted")))
	}

	pct := min(100, int(j.Position*100/j.Duration))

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
		html.Div(html.Class("small text-muted"), gomponents.Text(logger.JoinStrings(
			formatDuration(
				int64(j.Position.Seconds()),
			),
			" of ",
			formatDuration(int64(j.Duration.Seconds())),
		))),
	)
}

func conversionCancelButton(csrf, field, id, title string) gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-danger"),
		html.Title(title),
		hx.Post("/admin/conversions/cancel"),
		hx.Vals(logger.JoinStrings(`{"`, field, `": "`, id, `"}`)),
		hx.Headers(wizardCSRFHeader(csrf)),
		hx.Target("#conv-region"),
		hx.Confirm("Cancel this conversion?"),
		html.I(html.Class("fa-solid fa-xmark me-1")),
		gomponents.Text("Cancel"),
	)
}
