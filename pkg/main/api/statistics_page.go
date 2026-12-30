package api

import (
	"slices"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The cards load when they first come into view: a section's queries run
// when its tab is opened, not all of them with the page.

// statSummaryCard renders a lazy-loaded KPI summary card (swaps its own body).
func statSummaryCard(borderClass, spinnerClass, url string) gomponents.Node {
	return html.Div(
		html.Class("col-xl-3 col-md-4 col-sm-6 mb-3"),
		html.Div(
			html.Class(logger.JoinStrings("card ", borderClass)),
			html.Div(
				html.Class("card-body text-center"),
				gomponents.Attr("hx-get", url),
				gomponents.Attr("hx-trigger", "intersect once"),
				gomponents.Attr("hx-swap", "outerHTML"),
				html.Div(
					html.Class(
						logger.JoinStrings("spinner-border spinner-border-sm ", spinnerClass),
					),
				),
				gomponents.Text(" Loading..."),
			),
		),
	)
}

// statDetailCard renders a lazy-loaded detail card occupying the given column class.
func statDetailCard(colClass, spinnerClass, url, loadingText string) gomponents.Node {
	return html.Div(
		html.Class(logger.JoinStrings(colClass, " mb-4")),
		html.Div(
			html.Class("card h-100"),
			html.Div(
				html.Class("card-body text-center"),
				gomponents.Attr("hx-get", url),
				gomponents.Attr("hx-trigger", "intersect once"),
				gomponents.Attr("hx-swap", "outerHTML"),
				html.Div(html.Class(logger.JoinStrings("spinner-border ", spinnerClass))),
				html.P(html.Class("mt-2"), gomponents.Text(loadingText)),
			),
		),
	)
}

// statSectionCard renders a full-width lazy-loaded section (swaps card inner HTML).
func statSectionCard(spinnerClass, url, loadingText string) gomponents.Node {
	return html.Div(
		html.Class("row"),
		html.Div(
			html.Class("col-12 mb-4"),
			html.Div(
				html.Class("card"),
				gomponents.Attr("hx-get", url),
				gomponents.Attr("hx-trigger", "intersect once"),
				gomponents.Attr("hx-swap", "innerHTML"),
				html.Div(
					html.Class("card-body text-center"),
					html.Div(html.Class(logger.JoinStrings("spinner-border ", spinnerClass))),
					html.P(html.Class("mt-2"), gomponents.Text(loadingText)),
				),
			),
		),
	)
}

// @Summary      [Web only] Statistics page (HTML)
// @Description  Returns the statistics dashboard of the web interface as HTML. Web interface only: needs a login session cookie from /login and does not accept the apikey, so it cannot be called from Swagger or with ?apikey=.
// @Tags         web-only
// @Produce      html
// @Success      200 {string} string "Statistics dashboard HTML"
// @Failure      500 {string} string "Internal server error"
// @Router       /admin/statistics [get].
func webStatisticsPage(ctx *gin.Context) {
	hasMusic := mediaTypeConfigured("music")
	hasBooks := mediaTypeConfigured("book")
	hasComics := mediaTypeConfigured("comic")
	hasAudiobooks := mediaTypeConfigured("audiobook")

	// KPI summary cards — always movies & series, library types only when configured,
	// then storage & system.
	summaryCards := []gomponents.Node{
		statSummaryCard(
			"border-primary",
			"text-primary",
			"/admin/statistics/movies?type=summary",
		),
		statSummaryCard(
			"border-success",
			"text-success",
			"/admin/statistics/series?type=summary",
		),
	}

	if hasMusic {
		summaryCards = append(
			summaryCards,
			statSummaryCard(
				"border-danger",
				"text-danger",
				"/admin/statistics/music?type=summary",
			),
		)
	}

	if hasBooks {
		summaryCards = append(
			summaryCards,
			statSummaryCard(
				"border-warning",
				"text-warning",
				"/admin/statistics/books?type=summary",
			),
		)
	}

	if hasComics {
		summaryCards = append(summaryCards, statSummaryCard("border-secondary", "text-secondary",
			"/admin/statistics/comics?type=summary"))
	}

	if hasAudiobooks {
		summaryCards = append(
			summaryCards,
			statSummaryCard(
				"border-info",
				"text-info",
				"/admin/statistics/audiobooks?type=summary",
			),
		)
	}

	summaryCards = append(
		summaryCards,
		statSummaryCard("border-info", "text-info", "/admin/statistics/storage?type=summary"),
		statSummaryCard(
			"border-warning",
			"text-warning",
			"/admin/statistics/system?type=summary",
		),
	)

	// Library detail cards (two per row).
	detailCards := []gomponents.Node{
		statDetailCard(
			"col-md-6",
			"text-primary",
			"/admin/statistics/movies?type=detail",
			"Loading movie details...",
		),
		statDetailCard(
			"col-md-6",
			"text-success",
			"/admin/statistics/series?type=detail",
			"Loading series details...",
		),
	}

	if hasMusic {
		detailCards = append(
			detailCards,
			statDetailCard(
				"col-md-6",
				"text-danger",
				"/admin/statistics/music?type=detail",
				"Loading music details...",
			),
		)
	}

	if hasBooks {
		detailCards = append(
			detailCards,
			statDetailCard(
				"col-md-6",
				"text-warning",
				"/admin/statistics/books?type=detail",
				"Loading book details...",
			),
		)
	}

	if hasComics {
		detailCards = append(detailCards, statDetailCard("col-md-6", "text-secondary",
			"/admin/statistics/comics?type=detail", "Loading comic details..."))
	}

	if hasAudiobooks {
		detailCards = append(
			detailCards,
			statDetailCard(
				"col-md-6",
				"text-info",
				"/admin/statistics/audiobooks?type=detail",
				"Loading audiobook details...",
			),
		)
	}

	row := func(cards []gomponents.Node) gomponents.Node {
		return html.Div(append([]gomponents.Node{html.Class("row")}, cards...)...)
	}

	tabs := []pageTab{
		{id: "stat-overview", icon: "fa-gauge", label: "Overview", body: row(summaryCards)},
		{id: "stat-libraries", icon: "fa-photo-film", label: "Libraries", body: row(detailCards)},
		{
			id:    "stat-downloads",
			icon:  "fa-download",
			label: "Downloads & Wanted",
			body: gomponents.Group([]gomponents.Node{
				statSectionCard(
					"text-primary",
					"/admin/statistics/activity",
					"Loading download activity...",
				),
				statSectionCard(
					"text-warning",
					"/admin/statistics/backlog",
					"Loading wanted backlog...",
				),
			}),
		},
		{id: "stat-quality", icon: "fa-star", label: "Quality", body: statSectionCard(
			"text-success", "/admin/statistics/quality", "Loading library quality...",
		)},
		{id: "stat-playback", icon: "fa-play", label: "Playback", body: statSectionCard(
			"text-success", "/admin/statistics/plays", "Loading play history...",
		)},
		{id: "stat-collections", icon: "fa-images", label: "Photos & Games", body: statSectionCard(
			"text-info", "/admin/statistics/collections", "Loading photos and games...",
		)},
		// Storage: shows the last scan; a scan only runs on demand.
		{
			id:    "stat-storage",
			icon:  "fa-hdd",
			label: "Storage",
			body: html.Div(html.Class("row"), html.Div(html.Class("col-12 mb-4"),
				html.Div(
					html.Class("card"),
					html.ID("statStorage"),
					gomponents.Attr("hx-get", storageStatsURL+"?type=detail"),
					gomponents.Attr("hx-trigger", "intersect once, storageScan from:body"),
					gomponents.Attr("hx-swap", "innerHTML"),
					html.Div(
						html.Class("card-body text-center"),
						html.Div(html.Class("spinner-border text-info")),
					),
				))),
		},
		{
			id:    "stat-jobs",
			icon:  "fa-gears",
			label: "Jobs & Workers",
			body: gomponents.Group([]gomponents.Node{
				statSectionCard(
					"text-info",
					"/admin/statistics/jobs",
					"Loading job runtimes...",
				),
				statSectionCard(
					"text-dark",
					"/admin/statistics/workers",
					"Loading worker statistics...",
				),
			}),
		},
		{
			id:    "stat-providers",
			icon:  "fa-plug",
			label: "Providers",
			body: gomponents.Group([]gomponents.Node{
				statSectionCard(
					"text-secondary",
					"/admin/statistics/http",
					"Loading HTTP client statistics...",
				),
				statSectionCard(
					"text-primary",
					"/admin/statistics/metadata",
					"Loading metadata provider statistics...",
				),
				statSectionCard(
					"text-info",
					"/admin/statistics/notification",
					"Loading notification provider statistics...",
				),
				statSectionCard(
					"text-success",
					"/admin/statistics/downloader",
					"Loading downloader provider statistics...",
				),
			}),
		},
	}

	if !collectionsConfigured() {
		tabs = slices.DeleteFunc(tabs, func(tb pageTab) bool { return tb.id == "stat-collections" })
	}

	AdminPageAny(ctx, logger.JoinStrings("Statistics - ", brandFullName()), html.Div(
		html.Class("config-section-enhanced"),
		// Page Header with refresh control.
		renderPageHeaderActions(
			"Statistics & Analytics",
			"System performance metrics and media library analytics",
			html.Div(
				html.Class("ms-auto"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-outline-secondary btn-sm"),
					gomponents.Attr("onclick", "location.reload()"),
					gomponents.Attr("aria-label", "Refresh statistics"),
					html.I(
						html.Class("fas fa-sync-alt me-1"),
						gomponents.Attr("aria-hidden", "true"),
					),
					gomponents.Text("Refresh"),
				),
			),
		),

		renderVerticalTabs("Sections", tabs),
	))
}
