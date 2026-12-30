package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

const musicAnalysisURL = "/admin/musicanalysis"

// renderMusicAnalysis is the progress of the job Analyze Music on the page
// Scheduled Jobs; it reloads itself. Nothing while music_analysis is off.
func renderMusicAnalysis() gomponents.Node {
	if !config.GetSettingsGeneral().MusicAnalysis {
		return nil
	}

	total := database.Getdatarow[int64](false, "SELECT count() FROM album_files")
	analysed := database.Getdatarow[int64](false, "SELECT count() FROM track_analysis WHERE status = 0")
	failed := database.Getdatarow[int64](false, "SELECT count() FROM track_analysis WHERE status = 1")
	left := max(total-analysed-failed, 0)

	pct := 0.0
	if total > 0 {
		pct = min(float64(analysed+failed)*100/float64(total), 100)
	}

	// 302,164
	p := message.NewPrinter(language.English)
	state, reload := "No run at the moment", "every 60s"

	run := analyzeMusicNow.Load()
	if run != nil {
		songs := run.done.Load() + run.failed.Load()
		state, reload = p.Sprintf("Running since %s: %d songs", run.start.Format("15:04"), songs), "every 10s"

		if d := time.Since(run.start); songs > 0 && d > time.Minute {
			state = logger.JoinStrings(state, p.Sprintf(" (%d per minute)", int64(float64(songs)/d.Minutes())),
				", about ", musicTimeLeft(d, songs, left), " of running time left")
		}
	}

	return html.Div(
		html.ID("musicAnalysis"),
		html.Class("card border-0 shadow-sm mb-3"),
		hx.Get(musicAnalysisURL), hx.Trigger(reload), hx.Swap("outerHTML"),
		html.Div(
			html.Class("card-body"),
			html.Div(
				html.Class("d-flex flex-wrap align-items-center gap-2 mb-2"),
				html.Strong(
					html.I(html.Class("fa-solid fa-wave-square me-1")),
					gomponents.Text("Music analysis"),
				),
				html.Span(
					html.Class("text-muted small"),
					gomponents.Text(p.Sprintf("%d of %d songs analysed (%.1f%%)", analysed, total, pct)),
				),
			),
			html.Div(
				html.Class("progress mb-2"),
				html.Style("height:.6rem"),
				gomponents.Attr("role", "progressbar"),
				gomponents.Attr("aria-label", "Music analysis"),
				gomponents.Attr("aria-valuenow", fmt.Sprintf("%.0f", pct)),
				gomponents.Attr("aria-valuemin", "0"),
				gomponents.Attr("aria-valuemax", "100"),
				html.Div(html.Class("progress-bar"), html.Style(fmt.Sprintf("width:%.1f%%", pct))),
			),
			html.Div(
				html.Class("small d-flex flex-wrap gap-3"),
				html.Span(
					gomponents.If(run != nil, html.Span(html.Class("spinner-border spinner-border-sm text-primary me-1"))),
					gomponents.Text(state),
				),
				html.Span(gomponents.Text(p.Sprintf("%d open", left))),
				gomponents.If(failed > 0, html.Span(
					gomponents.Text(p.Sprintf("%d can't be analysed (silent, too short or damaged)", failed)),
				)),
			),
		),
	)
}

// musicTimeLeft is how long the open songs take at the pace of the run.
func musicTimeLeft(d time.Duration, songs, left int64) string {
	h := d.Hours() / float64(songs) * float64(left)

	switch {
	case h >= 48:
		return fmt.Sprintf("%.0f days", h/24)
	case h >= 2:
		return fmt.Sprintf("%.0f hours", h)
	default:
		return fmt.Sprintf("%.0f minutes", max(h*60, 1))
	}
}

// HandleMusicAnalysis is the reloaded progress.
func HandleMusicAnalysis(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)

	if node := renderMusicAnalysis(); node != nil {
		_ = node.Render(c.Writer)
	}
}
