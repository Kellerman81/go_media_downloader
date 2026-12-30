package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/downloadstate"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Failed Downloads (Library Tasks): the downloads of all history tables
// that failed in their client, were removed from it or were rejected by the
// structure job, with a button to search their entry again.

// failedSearchPaths are the search endpoints (+ list entry id) of the
// history kinds; download=true takes the best release.
var failedSearchPaths = map[string]string{
	"movie":     "/api/movies/search/list/",
	"episode":   "/api/series/episodes/search/list/",
	"book":      "/api/books/search/list/",
	"audiobook": "/api/audiobooks/search/list/",
	"album":     "/api/music/search/list/",
	"comic":     "/api/comics/search/list/",
}

var failedKindLabels = map[string]string{
	"movie":     "Movie",
	"episode":   "Episode",
	"book":      "Book",
	"audiobook": "Audiobook",
	"album":     "Album",
	"comic":     "Comic",
}

func adminPageFailedDownloads(c *gin.Context) {
	csrf := getCSRFToken(c)

	sel := func(name string, opts [][2]string) gomponents.Node {
		nodes := make([]gomponents.Node, 0, len(opts))
		for oIndex := range opts {
			o := &opts[oIndex]

			nodes = append(nodes, html.Option(html.Value(o[0]), gomponents.Text(o[1])))
		}

		return html.Select(
			html.Class("form-select form-select-sm w-auto"),
			html.Name(name),
			gomponents.Group(nodes),
		)
	}

	var buf strings.Builder

	page(c, "Failed Downloads", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-triangle-exclamation",
			"Failed Downloads",
			"Downloads of all media types that failed in their download client, were removed from it, or that the structure job rejected "+
				"(runtime, language, ...). A failed or removed download already makes the entry searched again on the next run; "+
				"Search again does it now and takes the best release.",
		),
		html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
		html.Form(
			html.Class("d-flex flex-wrap align-items-center gap-2 mb-3"),
			hx.Get("/admin/failed-downloads/list"),
			hx.Target("#fdList"),
			hx.Trigger("load, change"),
			sel(
				"days",
				[][2]string{
					{"7", "Last 7 days"},
					{"30", "Last 30 days"},
					{"90", "Last 90 days"},
					{"365", "Last year"},
				},
			),
			sel("kind", [][2]string{
				{"", "All media"},
				{"movie", "Movies"},
				{"episode", "Episodes"},
				{"album", "Albums"},
				{"audiobook", "Audiobooks"},
				{"book", "Books"},
				{"comic", "Comics"},
			}),
			sel(
				"state",
				[][2]string{
					{"", "Failed, removed, rejected"},
					{"failed", "Failed"},
					{"removed", "Removed"},
					{"rejected", "Rejected"},
				},
			),
			html.Div(
				html.Class("form-check ms-2"),
				html.Input(
					html.Class("form-check-input"),
					html.Type("checkbox"),
					html.ID("fdResolved"),
					html.Name("resolved"),
					html.Value("1"),
				),
				html.Label(
					html.Class("form-check-label small"),
					html.For("fdResolved"),
					gomponents.Text("Also those with a newer download"),
				),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-primary ms-auto"),
				html.ID("fdAll"),
				gomponents.Attr(
					"onclick",
					"fdSearchAll()",
				),
				html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
				gomponents.Text("Search all shown again"),
			),
		),
		html.Div(html.ID("fdList")),
		html.Script(gomponents.Raw(`
// fdSearch searches the row's entry again (the best release is downloaded).
function fdSearch(btn) {
	var cell = btn.parentNode;
	btn.disabled = true;
	return gmdApiProxyFetch(btn.dataset.path + '?download=true')
		.then(function (r) { return r.json().catch(function () { return {}; }).then(function (d) { if (!r.ok) { throw new Error((d && d.error) || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			var n = d && d.accepted ? d.accepted.length : 0;
			cell.innerHTML = '<span class="badge ' + (n ? 'bg-success' : 'bg-secondary') + '"></span>';
			cell.firstChild.textContent = n ? n + ' accepted - downloading the best' : 'nothing accepted';
		})
		.catch(function (e) { btn.disabled = false; cell.insertAdjacentHTML('beforeend', '<div class="small text-danger"></div>'); cell.lastChild.textContent = e.message; });
}

// fdSearchAll searches every shown row's entry, one after the other.
function fdSearchAll() {
	var btns = Array.prototype.slice.call(document.querySelectorAll('#fdList .fd-search:not(:disabled)'));
	if (!btns.length || !confirm('Search ' + btns.length + ' entries again and download the best release of each?')) { return; }
	var all = document.getElementById('fdAll');
	all.disabled = true;
	btns.reduce(function (p, b) { return p.then(function () { return fdSearch(b).catch(function () {}); }); }, Promise.resolve())
		.then(function () { all.disabled = false; });
}`)),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleFailedDownloadsList answers the table (/admin/failed-downloads/list
// ?days=&kind=&state=&resolved=1).
func HandleFailedDownloadsList(c *gin.Context) {
	days, _ := strconv.Atoi(c.Query("days"))
	if days <= 0 {
		days = 7
	}

	var only, states []string

	if k := c.Query("kind"); failedSearchPaths[k] != "" {
		only = []string{k}
	}

	if s := c.Query(
		"state",
	); s == downloadstate.Failed || s == downloadstate.Removed ||
		s == downloadstate.Rejected {
		states = []string{s}
	}

	rows := downloadstate.FailedDownloads(days, only, states, 1000)
	showResolved := c.Query("resolved") == "1"

	trs := make([]gomponents.Node, 0, len(rows))

	for rowIndex := range rows {
		r := &rows[rowIndex]
		if r.Resolved && !showResolved {
			continue
		}

		badge := map[string]string{downloadstate.Failed: "bg-danger", downloadstate.Removed: "bg-warning text-dark", downloadstate.Rejected: "bg-secondary"}[r.State]

		entry := r.Entry
		if entry == "" {
			entry = "(entry deleted)"
		}

		trs = append(trs, html.Tr(
			html.Td(html.Class("small text-nowrap"), gomponents.Text(requestDate(r.When))),
			html.Td(gomponents.Text(failedKindLabels[r.Kind])),
			html.Td(
				html.Strong(gomponents.Text(entry)),
				gomponents.If(
					r.List != "",
					html.Div(html.Class("small text-muted"), gomponents.Text(r.List)),
				),
			),
			html.Td(
				html.Class("small text-break"),
				gomponents.Text(r.Release),
				html.Div(
					html.Class("text-muted"),
					gomponents.Text(
						strings.Trim(logger.JoinStrings(r.Indexer, " → ", r.Client), " →"),
					),
				),
			),
			html.Td(
				html.Span(
					html.Class(logger.JoinStrings("badge ", badge)),
					gomponents.Text(r.State),
				),
				gomponents.If(
					r.Resolved,
					html.Span(
						html.Class("badge bg-info text-dark ms-1"),
						html.Title("A newer download of the entry was sent or organized"),
						gomponents.Text("newer download"),
					),
				),
				gomponents.If(
					r.Message != "",
					html.Div(html.Class("small text-break"), gomponents.Text(r.Message)),
				),
			),
			html.Td(gomponents.If(r.Entry != "", html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-primary fd-search text-nowrap"),
				html.Data(
					"path",
					logger.JoinStrings(
						failedSearchPaths[r.Kind],
						strconv.FormatUint(uint64(r.MediaID), 10),
					),
				),
				gomponents.Attr("onclick", "fdSearch(this)"),
				html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
				gomponents.Text("Search again"),
			))),
		))
	}

	c.Header("Content-Type", "text/html")

	if len(trs) == 0 {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.P(
					html.Class("text-muted"),
					gomponents.Text("No failed downloads in this time."),
				),
			),
		)

		return
	}

	c.String(http.StatusOK, renderComponentToString(html.Div(
		html.P(
			html.Class("small text-muted"),
			gomponents.Text(logger.JoinStrings(strconv.Itoa(len(trs)), " downloads")),
		),
		html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(
					gomponents.Text("When"),
				),
				html.Th(gomponents.Text("Type")),
				html.Th(gomponents.Text("Entry")),
				html.Th(gomponents.Text("Release")),
				html.Th(gomponents.Text("State")),
				html.Th(),
			)),
			html.TBody(gomponents.Group(trs)),
		)),
	)))
}
