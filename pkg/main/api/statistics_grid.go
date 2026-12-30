package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

func renderStatsPage(ctx *gin.Context) {
	pageNode := page(ctx, "Media Statistics", false, false, true, renderStatsGrid())

	var buf strings.Builder

	pageNode.Render(&buf)
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.String(http.StatusOK, buf.String())
}

// statsGridKind is a media type of the statistics grid: its items (aliased
// i, with the list name in listCol) and how its rows look.
type statsGridKind struct {
	label, icon, color, badge string
	from, listCol             string
}

var statsGridKinds = []statsGridKind{
	{"Movies", "fa-film", "#007bff", "bg-primary", "movies i", "i.listname"},
	{
		"Episodes",
		"fa-tv",
		"#28a745",
		"bg-success",
		"serie_episodes i JOIN series s ON s.id = i.serie_id",
		"s.listname",
	},
	{"Music", "fa-compact-disc", "#dc3545", "bg-danger", "albums i", "i.listname"},
	{"Audiobooks", "fa-headphones", "#17a2b8", "bg-info", "audiobooks i", "i.listname"},
	{"Books", "fa-book", "#fcb92c", "bg-warning text-dark", "books i", "i.listname"},
	{"Comics", "fa-book-open", "#6f42c1", "bg-secondary", "comics i", "i.listname"},
}

// statsGridRow is a list's numbers (-1: the kind has no such number).
type statsGridRow struct {
	kind                              *statsGridKind
	List                              string
	Total, Missing, Finished, Upgrade int
}

// statsGridRows are the lists of every media type with their numbers (one
// query per type), and the game collections: their files and the games
// still wanted.
func statsGridRows() []statsGridRow {
	var out []statsGridRow

	for statsGridKindIndex := range statsGridKinds {
		kind := &statsGridKinds[statsGridKindIndex]

		items := database.StructscanT[struct {
			List     string `db:"list"`
			Total    int    `db:"total"`
			Missing  int    `db:"missing"`
			Finished int    `db:"finished"`
			Upgrade  int    `db:"upgrade"`
		}](false, 8, logger.JoinStrings(
			"SELECT ",
			kind.listCol,
			" AS list, COUNT(*) AS total, COALESCE(SUM(i.missing = 1), 0) AS missing, ",
			"COALESCE(SUM(i.quality_reached = 1), 0) AS finished, COALESCE(SUM(i.quality_reached = 0 AND i.missing = 0), 0) AS upgrade ",
			"FROM ",
			kind.from,
			" WHERE ",
			kind.listCol,
			" IS NOT NULL AND ",
			kind.listCol,
			" != '' GROUP BY ",
			kind.listCol,
			" ORDER BY ",
			kind.listCol,
			" COLLATE NOCASE",
		))
		for itemIndex := range items {
			r := items[itemIndex]

			out = append(out, statsGridRow{
				kind:     kind,
				List:     r.List,
				Total:    r.Total,
				Missing:  r.Missing,
				Finished: r.Finished,
				Upgrade:  r.Upgrade,
			})
		}
	}

	games := &statsGridKind{"Games", "fa-gamepad", "#fd7e14", "bg-dark", "", ""}

	values := database.StructscanT[struct {
		List    string `db:"list"`
		Total   int    `db:"total"`
		Missing int    `db:"missing"`
	}](false, 4, "SELECT g.media_group AS list, COUNT(*) AS total, "+
		"(SELECT COUNT(*) FROM game_wanted w WHERE w.media_group = g.media_group AND w.status != 'done') AS missing "+
		"FROM games g GROUP BY g.media_group ORDER BY g.media_group COLLATE NOCASE")
	for valueIndex := range values {
		r := values[valueIndex]

		out = append(
			out,
			statsGridRow{
				kind:     games,
				List:     r.List,
				Total:    r.Total,
				Missing:  r.Missing,
				Finished: -1,
				Upgrade:  -1,
			},
		)
	}

	return out
}

func renderStatsGrid() gomponents.Node {
	statsData := statsGridRows()

	var rows []gomponents.Node

	count := func(n int) string {
		if n < 0 {
			return "–"
		}

		return strconv.Itoa(n)
	}

	for id := range statsData {
		stat := &statsData[id]

		rows = append(rows, html.Tr(
			html.Style(
				logger.JoinStrings(
					"border-left: 4px solid ",
					stat.kind.color,
					"; transition: all 0.2s;",
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class("badge bg-secondary"),
					html.Style("font-size: 0.875rem; border-radius: 15px;"),
					gomponents.Text(fmt.Sprintf("#%d", id)),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class(logger.JoinStrings("badge ", stat.kind.badge, " px-3 py-2")),
					html.Style("border-radius: 15px;"),
					html.I(html.Class(logger.JoinStrings("fas ", stat.kind.icon, " me-1"))),
					gomponents.Text(stat.kind.label),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Div(
					html.I(
						html.Class("fas fa-list me-2"),
						html.Style("color: var(--bs-secondary-color);"),
					),
					html.Span(
						html.Class("fw-semibold"),
						html.Style("color: var(--bs-body-color);"),
						gomponents.Text(stat.List),
					),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class("badge bg-secondary px-3 py-2"),
					html.Style("border-radius: 15px;"),
					html.I(html.Class("fas fa-database me-1")),
					gomponents.Text(count(stat.Total)),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class("badge bg-warning px-3 py-2"),
					html.Style("border-radius: 15px;"),
					html.I(html.Class("fas fa-exclamation-triangle me-1")),
					gomponents.Text(count(stat.Missing)),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class("badge bg-success px-3 py-2"),
					html.Style("border-radius: 15px;"),
					html.I(html.Class("fas fa-check-circle me-1")),
					gomponents.Text(count(stat.Finished)),
				),
			),
			html.Td(
				html.Style("padding: 1rem; vertical-align: middle;"),
				html.Span(
					html.Class("badge bg-info px-3 py-2"),
					html.Style("border-radius: 15px;"),
					html.I(html.Class("fas fa-arrow-up me-1")),
					gomponents.Text(count(stat.Upgrade)),
				),
			),
		))
	}

	if len(rows) == 0 {
		rows = append(rows, html.Tr(
			html.Td(
				html.ColSpan("7"),
				html.Class("text-center text-muted p-5"),
				html.I(
					html.Class("fas fa-chart-bar mb-3"),
					html.Style("font-size: 4rem; color: var(--bs-border-color);"),
				),
				html.Div(
					html.H5(
						html.Class("text-muted mb-2"),
						gomponents.Text("No Statistics Available"),
					),
					html.P(
						html.Class("text-muted mb-0"),
						gomponents.Text(
							"No media statistics found. Add media configurations to see statistics.",
						),
					),
				),
			),
		))
	}

	return html.Div(
		html.Class("config-section-enhanced"),
		// Enhanced page header with gradient background
		renderPageHeaderActions(
			"Media Statistics",
			"Overview of media library status including totals, missing items, and quality metrics",
		),
		html.Div(
			html.Class("row"),
			html.Div(
				html.Class("col-12"),
				html.Div(
					html.Class("card border-0 shadow-sm"),
					html.Style("border-radius: 15px; overflow: hidden;"),
					html.Div(
						html.Class("card-header border-0"),
						html.Div(
							html.Class("d-flex align-items-center justify-content-between"),
							html.Div(
								html.Class("d-flex align-items-center"),
								html.I(
									html.Class("fas fa-list-ul me-2"),
									html.Style(
										"color: var(--bs-secondary-color); font-size: 1.2rem;",
									),
								),
								html.H5(
									html.Class("card-title mb-0"),
									html.Style("color: var(--bs-body-color); font-weight: 600;"),
									gomponents.Text("Library Statistics"),
								),
							),
							html.Div(
								html.Class("badge text-bg-info px-3 py-2"),
								html.Style(
									"background: linear-gradient(45deg, #17a2b8, #20c997); border-radius: 20px;",
								),
								html.I(html.Class("fas fa-database me-1")),
								gomponents.Text(fmt.Sprintf("%d Lists", len(statsData))),
							),
						),
					),
					html.Div(
						html.Class("card-body p-0"),
						func() gomponents.Node {
							if len(rows) == 0 || (len(rows) == 1 && len(statsData) == 0) {
								return html.Div(
									html.Class("text-center p-5"),
									html.I(
										html.Class("fas fa-chart-bar mb-3"),
										html.Style(
											"font-size: 4rem; color: var(--bs-border-color);",
										),
									),
									html.H5(
										html.Class("text-muted mb-2"),
										gomponents.Text("No Statistics Available"),
									),
									html.P(
										html.Class("text-muted mb-0"),
										gomponents.Text(
											"No media statistics found. Add media configurations to see statistics.",
										),
									),
								)
							}

							return html.Div(
								html.Class("table-responsive"),
								html.Table(
									html.Class("table table-hover mb-0"),
									html.Style("background: transparent;"),
									html.THead(
										html.Tr(
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("ID"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("Type"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("List"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("Total"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("Missing"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("Finished"),
											),
											html.Th(
												html.Style(
													"border-top: none; color: var(--bs-body-color); font-weight: 600; padding: 1rem;",
												),
												gomponents.Text("Upgradable"),
											),
										),
									),
									html.TBody(
										rows...,
									),
								),
							)
						}(),
					),
				),
			),
		),
	)
}
