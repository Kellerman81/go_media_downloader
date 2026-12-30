package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	tpdb "github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theporndb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scrapers/headless"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scrapers/htmlxpath"
	"github.com/antchfx/htmlquery"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Helpers of the series config editor: find the IDs of artists, album
// series, authors and book series by name, and guess the XPaths of an
// htmlxpath scraper from its start page.

// seriesLookupHit is a search result: the name and ID it fills in.
type seriesLookupHit struct {
	Name, ID, Detail string
}

// seriesLookupKinds: the editor's name and ID fields of each search ("":
// the search reads the name but sets only the ID).
var seriesLookupKinds = map[string][2]string{
	"tvdb":        {"", "TvdbID"},
	"theporndb":   {"", "ThePornDBSite"},
	"artist":      {"ArtistName", "ArtistID"},
	"albumseries": {"AlbumSeriesName", "AlbumSeriesID"},
	"author":      {"AuthorName", "AuthorID"},
	"bookauthor":  {"AuthorName", "AuthorID"},
	"bookseries":  {"BookSeriesName", "BookSeriesID"},
}

// seriesLookup searches the metadata source of the kind.
func seriesLookup(ctx context.Context, kind, q string) ([]seriesLookupHit, error) {
	var out []seriesLookupHit

	switch kind {
	case "tvdb":
		return seriesTVDBLookup(ctx, q)

	case "theporndb":
		sites, err := tpdb.SearchSites(ctx, config.GetSettingsGeneral().ThePornDBAPIKey, q)
		if err != nil {
			return nil, err
		}

		for siteIndex := range sites {
			s := sites[siteIndex]
			network := ""

			if s.Network != nil && s.Network.Name != s.Name {
				network = s.Network.Name
			}

			out = append(out, seriesLookupHit{
				Name: s.Name, ID: strconv.Itoa(s.ID),
				Detail: logger.JoinStringsSep(nonEmpty(network, s.URL), " · "),
			})
		}

	case "artist":
		mb := providers.GetMusicBrainz()
		if mb == nil {
			return nil, errors.New("MusicBrainz is not available")
		}

		res, err := mb.SearchArtists(ctx, q, 10)
		if err != nil {
			return nil, err
		}

		for reIndex := range res {
			r := res[reIndex]

			out = append(out, seriesLookupHit{
				Name: r.Name, ID: cmpOr(r.MusicBrainzID, r.ID),
				Detail: logger.JoinStringsSep(nonEmpty(r.Type, r.Country, r.Disambiguation), " · "),
			})
		}

	case "albumseries":
		mb := providers.GetMusicBrainz()
		if mb == nil {
			return nil, errors.New("MusicBrainz is not available")
		}

		res, err := mb.SearchSeries(ctx, q, 10)
		if err != nil {
			return nil, err
		}

		for reIndex2 := range res {
			r := res[reIndex2]

			out = append(
				out,
				seriesLookupHit{
					Name:   r.Name,
					ID:     r.ID,
					Detail: logger.JoinStringsSep(nonEmpty(r.Type, r.Disambiguation), " · "),
				},
			)
		}

	case "author":
		ax := providers.GetAudnex()
		if ax == nil {
			return nil, errors.New("Audnex is not available")
		}

		res, err := ax.SearchAuthorByName(ctx, q)
		if err != nil {
			return nil, err
		}

		for reIndex3 := range res {
			r := res[reIndex3]

			out = append(
				out,
				seriesLookupHit{Name: r.Name, ID: r.ID, Detail: "Audible author (ASIN)"},
			)
		}

	case "bookauthor":
		// Book files: the OpenLibrary author key picks the author's works.
		res, err := providers.SharedOpenLibrary().SearchAuthors(ctx, q, 10)
		if err != nil {
			return nil, err
		}

		for reIndex4 := range res {
			r := res[reIndex4]

			out = append(out, seriesLookupHit{
				Name: r.Name, ID: r.Key,
				Detail: logger.JoinStringsSep(nonEmpty(
					"OpenLibrary author",
					r.BirthDate,
					map[bool]string{true: logger.JoinStrings(strconv.Itoa(r.WorkCount), " works")}[r.WorkCount > 0],
					map[bool]string{true: logger.JoinStrings("e.g. ", r.TopWork)}[r.TopWork != ""],
				), " · "),
			})
		}

	case "bookseries":
		// Audible has no series search: the series of the books found.
		res, err := providers.SharedAudible("").SearchAudiobooks(ctx, q, 50)
		if err != nil {
			return nil, err
		}

		seen := make(map[string]bool)

		for reIndex5 := range res {
			r := res[reIndex5]
			if r.SeriesASIN == "" || seen[r.SeriesASIN] {
				continue
			}

			seen[r.SeriesASIN] = true

			detail := logger.JoinStrings("e.g. ", r.Title)
			if len(r.Authors) > 0 {
				detail = logger.JoinStrings(detail, " (", r.Authors[0], ")")
			}

			out = append(out, seriesLookupHit{Name: r.Series, ID: r.SeriesASIN, Detail: detail})
		}

	default:
		return nil, fmt.Errorf("unknown search %q", kind)
	}

	// Sources repeat a result (Audnex: an author once per book).
	seen := make(map[string]bool)

	return slices.DeleteFunc(out, func(h seriesLookupHit) bool {
		dup := seen[h.ID]

		seen[h.ID] = true

		return dup
	}), nil
}

// seriesTVDBLookup finds the TVDB IDs of the shows named q.
func seriesTVDBLookup(ctx context.Context, q string) ([]seriesLookupHit, error) {
	res, source, err := providers.SeriesTVDBSearch(ctx, q, 6)
	if err != nil {
		return nil, err
	}

	out := make([]seriesLookupHit, 0, len(res))

	for reIndex := range res {
		r := res[reIndex]
		year := ""

		if !r.FirstAirDate.IsZero() {
			year = strconv.Itoa(r.FirstAirDate.Year())
		}

		detail := source
		if source == "TMDB" {
			detail = logger.JoinStrings(detail, " ", strconv.Itoa(r.ID))
		}

		out = append(out, seriesLookupHit{
			Name: r.Name, ID: strconv.Itoa(r.TVDbID),
			Detail: logger.JoinStringsSep(nonEmpty(year, detail, shortText(r.Overview, 90)), " · "),
		})
	}

	return out, nil
}

// shortText cuts s to at most n characters, at a word.
func shortText(s string, n int) string {
	r := []rune(logger.JoinStringsSep(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}

	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}

	return logger.JoinStrings(cut, "…")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func nonEmpty(vals ...string) []string {
	var out []string

	for valIndex := range vals {
		v := vals[valIndex]
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}

	return out
}

// HandleSeriesConfigLookup searches names for the editor
// (/admin/seriesconfig/lookup?kind=artist|albumseries|author|bookseries&q=).
func HandleSeriesConfigLookup(c *gin.Context) {
	kind, q := c.Query("kind"), strings.TrimSpace(c.Query("q"))

	fields, ok := seriesLookupKinds[kind]
	if !ok {
		c.String(http.StatusBadRequest, "unknown search")

		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	if q == "" {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(html.Class("text-muted"), gomponents.Text("Type a name first.")),
			),
		)

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	hits, err := seriesLookup(ctx, kind, q)

	switch {
	case err != nil:
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(
					html.Class("text-danger"),
					gomponents.Text(logger.JoinStrings("Search failed: ", err.Error())),
				),
			),
		)

	case len(hits) == 0:
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(html.Class("text-muted"), gomponents.Text("Nothing found.")),
			),
		)

	default:
		rows := make([]gomponents.Node, 0, len(hits))

		for hitIndex := range hits {
			h := hits[hitIndex]

			rows = append(
				rows,
				html.Li(html.Class("list-group-item d-flex align-items-center gap-2 py-1"),
					html.Div(
						html.Class("flex-grow-1"),
						html.Strong(gomponents.Text(h.Name)),
						gomponents.If(
							h.Detail != "",
							html.Span(html.Class("text-muted ms-2"), gomponents.Text(h.Detail)),
						),
						html.Div(html.Code(gomponents.Text(h.ID))),
					),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm btn-outline-primary"),
						html.Data(
							"name",
							h.Name,
						),
						html.Data("id", h.ID),
						gomponents.If(
							fields[0] != "",
							html.Data("namefield", logger.JoinStrings("serie_", fields[0])),
						),
						html.Data(
							"idfield",
							logger.JoinStrings("serie_", fields[1]),
						),
						gomponents.Attr("onclick", "scUse(this)"),
						gomponents.Text("Use"),
					)),
			)
		}

		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Ul(
					html.Class("list-group list-group-flush border rounded"),
					gomponents.Group(rows),
				),
			),
		)
	}
}

// HandleSeriesConfigDetect guesses the htmlxpath settings of a list page
// (/admin/seriesconfig/detect: url): the candidates, best first.
func HandleSeriesConfigDetect(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")

	u := strings.TrimSpace(c.PostForm("url"))
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(
					html.Class("text-muted"),
					gomponents.Text("Enter the Start URL (http or https) first."),
				),
			),
		)

		return
	}

	// The scraper's way: through headless Chrome when it is set.
	chromeURL := config.GetSettingsGeneral().HeadlessChromeURL

	ctx, cancel := context.WithTimeout(c.Request.Context(), headless.Timeout+5*time.Second)
	defer cancel()

	cands, title, err := seriesDetect(ctx, chromeURL, u)
	if err != nil {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(
					html.Class("text-danger"),
					gomponents.Text(logger.JoinStrings("Could not read the page: ", err.Error())),
				),
			),
		)

		return
	}

	if len(cands) == 0 {
		c.String(
			http.StatusOK,
			renderComponentToString(html.Span(html.Class("text-warning"), gomponents.Text(
				logger.JoinStrings(
					"No list of entries found in the page",
					map[bool]string{true: logger.JoinStrings(" (titled \"", title, "\")")}[title != ""],
					". A security check or an age verification page instead of the list means the site doesn't serve its pages to the scraper either. ",
					map[bool]string{
						true:  "Otherwise the entries may come from an API: try the Scraper Helper or one of the API scraper types.",
						false: "Otherwise it may load its entries with JavaScript: set a Headless Chrome URL in the general settings, or try the Scraper Helper or one of the API scraper types.",
					}[chromeURL != ""],
				),
			))),
		)

		return
	}

	items := make([]gomponents.Node, 0, len(cands))

	for candIndex := range cands {
		cand := &cands[candIndex]

		samples := make([]gomponents.Node, 0, len(cand.Samples))
		values := cand.Samples

		for valueIndex := range values {
			s := values[valueIndex]

			samples = append(
				samples,
				html.Tr(
					html.Td(gomponents.Text(s.Title)),
					html.Td(html.Code(gomponents.Text(s.URL))),
					html.Td(gomponents.Text(s.Date)),
				),
			)
		}

		items = append(
			items,
			html.Div(
				html.Class(
					logger.JoinStrings(
						"border rounded p-2 mb-2",
						map[bool]string{true: " border-success"}[candIndex == 0],
					),
				),
				html.Div(
					html.Class("d-flex align-items-center gap-2 mb-1"),
					html.Strong(gomponents.Text(fmt.Sprintf("%d entries", cand.Items))),
					gomponents.If(
						candIndex == 0,
						html.Span(html.Class("badge bg-success"), gomponents.Text("best guess")),
					),
					gomponents.If(
						cand.DateXPath == "",
						html.Span(
							html.Class("badge bg-warning text-dark"),
							gomponents.Text("no date found: set Date XPath by hand"),
						),
					),
					gomponents.If(
						cand.DateXPath != "" && !cand.DateFormatOK,
						html.Span(
							html.Class("badge bg-warning text-dark"),
							gomponents.Text("date format not recognized: set Date Format by hand"),
						),
					),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm btn-primary ms-auto"),
						html.Data("scene", cand.SceneNodeXPath),
						html.Data("title", cand.TitleXPath),
						html.Data(
							"url",
							cand.URLXPath,
						),
						html.Data("date", cand.DateXPath),
						html.Data("dateformat", cand.DateFormat),
						gomponents.Attr("onclick", "scUseXPaths(this)"),
						gomponents.Text("Use these"),
					),
				),
				html.Div(
					html.Class("small font-monospace text-break"),
					html.Div(gomponents.Text(logger.JoinStrings("Item: ", cand.SceneNodeXPath))),
					html.Div(
						gomponents.Text(
							logger.JoinStrings(
								"Title: ",
								cand.TitleXPath,
								" · URL: ",
								cand.URLXPath,
								" · Date: ",
								cmpOr(
									cand.DateXPath,
									"-",
								),
								map[bool]string{true: logger.JoinStrings(" · Date format: ", cand.DateFormat)}[cand.DateFormat != ""],
							),
						),
					),
				),
				html.Table(
					html.Class("table table-sm small mb-0 mt-1"),
					html.THead(
						html.Tr(
							html.Th(gomponents.Text("Title")),
							html.Th(gomponents.Text("URL")),
							html.Th(gomponents.Text("Date")),
						),
					),
					html.TBody(gomponents.Group(samples)),
				),
			),
		)
	}

	c.String(http.StatusOK, renderComponentToString(html.Div(
		html.P(
			html.Class("small text-muted mb-2"),
			gomponents.Text(
				"Lists found in the page, best guess first. Use sets Scene Node, Title, URL and Date XPath and the Date Format; check the samples.",
			),
		),
		gomponents.Group(items),
	)))
}

// seriesDetect loads the page as the scraper does (through headless Chrome
// when headless_chrome_url is set) and looks for its lists; title is the
// page's title.
func seriesDetect(ctx context.Context, chromeURL, u string) ([]htmlxpath.Candidate, string, error) {
	req, err := htmlxpath.PageRequest(ctx, chromeURL, u)
	if err != nil {
		return nil, "", err
	}

	timeout := 20 * time.Second
	if chromeURL != "" {
		timeout = headless.Timeout
	}

	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	doc, err := htmlquery.Parse(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, "", err
	}

	title := ""
	if t := htmlquery.FindOne(doc, "//title"); t != nil {
		title = logger.JoinStringsSep(strings.Fields(htmlquery.InnerText(t)), " ")
	}

	return htmlxpath.Discover(doc, 6), title, nil
}

// seriesSearchAddon is the Search button of a name field of the editor.
func seriesSearchAddon(kind string) gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-outline-info"),
		html.Title(
			"Find the name and its ID",
		),
		gomponents.Attr(
			"onclick",
			logger.JoinStrings("scLookup(this, ", string(jsonValue(kind)), ")"),
		),
		html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
		gomponents.Text("Search"),
	)
}

// seriesIDSearchAddon is the Search button of an ID field: it searches
// the name in the editor's field from.
func seriesIDSearchAddon(kind, from string) gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-outline-info"),
		html.Title(
			logger.JoinStrings("Find the ID of the name in ", from),
		),
		gomponents.Attr(
			"onclick",
			logger.JoinStrings(
				"scLookup(this, ",
				string(jsonValue(kind)),
				", ",
				string(jsonValue(logger.JoinStrings("serie_", from))),
				")",
			),
		),
		html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
		gomponents.Text("Search"),
	)
}

// seriesDetectAddon is the Detect button of the Start URL field.
func seriesDetectAddon() gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-outline-info"),
		html.Title(
			"htmlxpath: read the page and guess the XPaths of its list",
		),
		gomponents.Attr("onclick", "scDetect(this)"),
		html.I(html.Class("fa-solid fa-wand-magic-sparkles me-1")),
		gomponents.Text("Detect list"),
	)
}

// seriesLookupScript runs the editor's Search and Detect buttons.
const seriesLookupScript = `function scOut(btn) {
	var group = btn.closest('.form-group'), out = group.querySelector('.sc-lookup-result');
	if (!out) { out = document.createElement('div'); out.className = 'sc-lookup-result small mt-2'; group.appendChild(out); }
	out.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>…';
	return out;
}
function scField(name) { return document.querySelector('[name="' + name + '"]'); }
function scSet(name, v) { var f = scField(name); if (f) { f.value = v; f.dispatchEvent(new Event('change', { bubbles: true })); } }
function scLookup(btn, kind, from) {
	var input = from ? scField(from) : btn.closest('.form-group').querySelector('input[type=text], input:not([type])'), out = scOut(btn);
	fetch('/admin/seriesconfig/lookup?kind=' + encodeURIComponent(kind) + '&q=' + encodeURIComponent(input ? input.value : ''), { credentials: 'same-origin' })
		.then(function (r) { return r.text(); }).then(function (t) { out.innerHTML = t; }).catch(function (e) { out.textContent = e.message; });
}
function scUse(b) { if (b.dataset.namefield) scSet(b.dataset.namefield, b.dataset.name); scSet(b.dataset.idfield, b.dataset.id); b.closest('.sc-lookup-result').innerHTML = ''; }
function scDetect(btn) {
	var out = scOut(btn), f = scField('serie_StartURL');
	var m = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie), token = m ? decodeURIComponent(m[1]) : '';
	fetch('/admin/seriesconfig/detect', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': token },
		body: new URLSearchParams({ url: f ? f.value : '', csrf_token: token }) })
		.then(function (r) { return r.text(); }).then(function (t) { out.innerHTML = t; }).catch(function (e) { out.textContent = e.message; });
}
function scUseXPaths(b) {
	scSet('serie_ScraperType', 'htmlxpath');
	scSet('serie_SceneNodeXPath', b.dataset.scene); scSet('serie_TitleXPath', b.dataset.title);
	scSet('serie_URLXPath', b.dataset.url); scSet('serie_DateXPath', b.dataset.date); scSet('serie_DateFormat', b.dataset.dateformat || '');
	b.textContent = 'Set'; b.disabled = true;
}`
