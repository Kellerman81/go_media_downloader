package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// List Review (Library Tasks): what the source of a media list holds, with
// an Add button per entry, for lists whose import doesn't add them by
// itself (add_found off). Every list can be shown.

// listReviewOption is a list to choose: "group|index" and its name.
type listReviewOption struct{ Value, Label string }

// listReviewLists are the enabled lists of the media groups that search
// (movies, series, music, audiobooks, books, comics), by group.
func listReviewLists() []listReviewOption {
	var out []listReviewOption

	config.RangeSettingsMedia(func(name string, cfgp *config.MediaTypeConfig) error {
		if cfgp.IsType == config.MediaTypePicture || cfgp.IsType == config.MediaTypeGame {
			return nil
		}

		for listIndex := range cfgp.Lists {
			l := &cfgp.Lists[listIndex]
			if !l.Enabled || l.CfgList == nil {
				continue
			}

			label := logger.JoinStrings(cfgp.NamePrefix, " / ", l.Name)
			if !l.Addfound {
				label = logger.JoinStrings(label, " (add_found off)")
			}

			out = append(
				out,
				listReviewOption{
					Value: logger.JoinStrings(cfgp.NamePrefix, "|", strconv.Itoa(listIndex)),
					Label: label,
				},
			)
		}

		return nil
	})

	slices.SortFunc(
		out,
		func(a, b listReviewOption) int { return strings.Compare(a.Label, b.Label) },
	)

	return out
}

// listReviewTarget is the group and list a "group|index" value names.
func listReviewTarget(v string) (*config.MediaTypeConfig, int, bool) {
	group, idx, ok := strings.Cut(v, "|")
	n, err := strconv.Atoi(idx)

	cfgp := config.GetSettingsMedia(group)
	if !ok || err != nil || cfgp == nil || n < 0 || n >= len(cfgp.Lists) {
		return nil, 0, false
	}

	return cfgp, n, true
}

func adminPageListReview(c *gin.Context) {
	csrf := getCSRFToken(c)
	lists := listReviewLists()

	opts := make([]gomponents.Node, 0, len(lists))
	for listIndex := range lists {
		l := lists[listIndex]

		opts = append(
			opts,
			html.Option(
				html.Value(l.Value),
				gomponents.If(l.Value == c.Query("list"), html.Selected()),
				gomponents.Text(l.Label),
			),
		)
	}

	var buf strings.Builder

	page(c, "List Review", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-list-check",
			"List Review",
			"What the source of a media list holds, to add entries one by one. Lists with add_found off aren't imported by themselves: "+
				"their entries are added here. Entries already in a list of the group are marked.",
		),
		html.Form(
			html.Class("d-flex flex-wrap align-items-center gap-2 mb-3"),
			hx.Get("/admin/list-review/items"),
			hx.Target("#lrResult"),
			gomponents.Attr("hx-indicator", "#lrSpin"),
			html.Select(
				html.Class("form-select w-auto"),
				html.Name("list"),
				html.Required(),
				gomponents.If(
					len(opts) == 0,
					html.Option(html.Value(""), gomponents.Text("No enabled lists")),
				),
				gomponents.Group(opts),
			),
			html.Button(html.Type("submit"), html.Class("btn btn-primary"),
				html.I(html.Class("fa-solid fa-download me-1")), gomponents.Text("Load the list")),
			html.Span(
				html.ID("lrSpin"),
				html.Class("htmx-indicator spinner-border spinner-border-sm"),
			),
			html.StyleEl(
				gomponents.Raw("#lrSpin{display:none}#lrSpin.htmx-request{display:inline-block}"+
					".lr-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:.75rem}"+
					".lr-cover{aspect-ratio:2/3;object-fit:cover;width:100%;background:var(--bs-secondary-bg)}"),
			),
		),
		html.Div(html.ID("lrResult"), html.Data("csrf", csrf)),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// HandleListReviewItems loads a list's source (/admin/list-review/items?list=).
func HandleListReviewItems(c *gin.Context) {
	c.Header("Content-Type", "text/html")

	cfgp, listid, ok := listReviewTarget(c.Query("list"))
	if !ok {
		c.String(http.StatusOK, renderAlert("Choose a list.", "warning"))

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	items, err := utils.ListReview(ctx, cfgp, listid)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("The list couldn't be loaded: ", err.Error()), "danger"),
		)

		return
	}

	csrf := getCSRFToken(c)
	value := c.Query("list")

	have := 0
	cards := make([]gomponents.Node, 0, len(items))

	for itemIndex := range items {
		it := &items[itemIndex]
		if it.Have == 1 {
			have++
		}

		cards = append(cards, renderListReviewCard(it, value, csrf))
	}

	l := &cfgp.Lists[listid]

	c.String(http.StatusOK, renderComponentToString(html.Div(
		html.P(html.Class("text-muted"), gomponents.Text(
			logger.JoinStrings(strconv.Itoa(
				len(items),
			), " entries in ", l.Name, " (", l.CfgList.ListType, "), ", strconv.Itoa(
				have,
			), " of them already in the group."),
		)),
		gomponents.If(len(items) == 0, html.P(gomponents.Text("The source returned nothing."))),
		html.Div(html.Class("lr-grid"), gomponents.Group(cards)),
	)))
}

func renderListReviewCard(it *utils.ListReviewItem, list, csrf string) gomponents.Node {
	cover := ""

	switch {
	case it.DbID != 0 && (it.Kind == "movie" || it.Kind == "series"):
		cover = logger.JoinStrings("/library/cover/", it.Kind, "/", strconv.FormatUint(
			uint64(it.DbID),
			10,
		))

	case it.Kind == "movie" && it.ImdbID != "":
		cover = logger.JoinStrings("/admin/list-review/poster?imdb=", url.QueryEscape(it.ImdbID))
	}

	var links []gomponents.Node

	link := func(href, label string) {
		links = append(
			links,
			html.A(
				html.Class("me-2"),
				html.Href(href),
				html.Target("_blank"),
				html.Rel("noopener noreferrer"),
				gomponents.Text(label),
			),
		)
	}

	if it.ImdbID != "" {
		link(
			logger.JoinStrings("https://www.imdb.com/title/", url.PathEscape(it.ImdbID), "/"),
			"IMDb",
		)
		link(
			logger.JoinStrings(
				"https://www.themoviedb.org/redirect?external_source=imdb_id&external_id=",
				url.QueryEscape(
					it.ImdbID,
				),
			),
			"TMDB",
		)
		link(
			logger.JoinStrings("https://trakt.tv/search/imdb/", url.PathEscape(it.ImdbID)),
			"Trakt",
		)
	}

	if it.TvdbID != 0 {
		link(
			logger.JoinStrings("https://thetvdb.com/dereferrer/series/", strconv.Itoa(it.TvdbID)),
			"TheTVDB",
		)
		link(
			logger.JoinStrings(
				"https://trakt.tv/search/tvdb/",
				strconv.Itoa(it.TvdbID),
				"?id_type=show",
			),
			"Trakt",
		)
	}

	title := it.Title
	if it.Year > 0 {
		title = logger.JoinStrings(title, " (", strconv.Itoa(it.Year), ")")
	}

	var action gomponents.Node

	switch it.Have {
	case 1:
		action = html.Span(html.Class("badge bg-success"), gomponents.Text("In the library"))
	default:
		action = html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-primary"),
			hx.Post("/admin/list-review/add"),
			hx.Vals(
				string(
					jsonValue(map[string]string{"list": list, "kind": it.Kind, "entry": it.Entry}),
				),
			),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Swap("outerHTML"),
			html.I(html.Class("fa-solid fa-plus me-1")),
			gomponents.Text("Add"),
		)
	}

	return html.Div(
		html.Class("card h-100"),
		// A cover that doesn't load (no TMDB poster) becomes the placeholder.
		gomponents.If(
			cover != "",
			html.Img(
				html.Class("card-img-top lr-cover"),
				html.Src(cover),
				html.Loading("lazy"),
				html.Alt(""),
				gomponents.Attr(
					"onerror",
					"this.onerror=null;this.removeAttribute('src');this.replaceWith(Object.assign(document.createElement('div'),"+
						"{className:'card-img-top lr-cover d-flex align-items-center justify-content-center text-muted',innerHTML:'<i class=\"fa-solid fa-image fa-2x\"></i>'}))",
				),
			),
		),
		gomponents.If(
			cover == "",
			html.Div(
				html.Class(
					"card-img-top lr-cover d-flex align-items-center justify-content-center text-muted",
				),
				html.I(html.Class("fa-solid fa-image fa-2x")),
			),
		),
		html.Div(
			html.Class("card-body p-2 d-flex flex-column"),
			html.Div(html.Class("fw-semibold small"), gomponents.Text(title)),
			gomponents.If(
				it.Sub != "",
				html.Div(html.Class("small text-muted"), gomponents.Text(it.Sub)),
			),
			html.Div(html.Class("small mt-1"), gomponents.Group(links)),
			html.Div(html.Class("mt-auto pt-2"), action),
		),
	)
}

// HandleListReviewAdd adds one entry of a list (/admin/list-review/add:
// list, kind, entry) and answers what replaces its button.
func HandleListReviewAdd(c *gin.Context) {
	c.Header("Content-Type", "text/html")

	cfgp, listid, ok := listReviewTarget(c.PostForm("list"))
	if !ok {
		c.String(http.StatusOK, `<span class="badge bg-danger">Unknown list</span>`)

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	if err := utils.AddListReviewItem(
		ctx,
		cfgp,
		listid,
		c.PostForm("kind"),
		c.PostForm("entry"),
	); err != nil {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(
					html.Class("badge bg-danger text-wrap"),
					gomponents.Text(logger.JoinStrings("Not added: ", err.Error())),
				),
			),
		)

		return
	}

	c.String(http.StatusOK, `<span class="badge bg-success">Added</span>`)
}

// listReviewPosters caches TMDB posters by IMDb id ("" none).
var listReviewPosters sync.Map

// HandleListReviewPoster sends to the TMDB poster of a movie not in the
// database yet (/admin/list-review/poster?imdb=).
func HandleListReviewPoster(c *gin.Context) {
	imdb := c.Query("imdb")

	poster, ok := listReviewPosters.Load(imdb)
	if !ok {
		poster = ""

		if p := providers.GetTMDB(); p != nil && strings.HasPrefix(imdb, "tt") {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
			defer cancel()

			// Only TMDB's answer is kept, not a failed request.
			if r, err := p.FindMovieByIMDbID(ctx, imdb); err == nil {
				if len(r.MovieResults) > 0 {
					poster = r.MovieResults[0].PosterPath
				}

				listReviewPosters.Store(imdb, poster)
			}
		}
	}

	if s, _ := poster.(string); s != "" {
		c.Header("Cache-Control", "private, max-age=86400")
		c.Redirect(http.StatusFound, logger.JoinStrings("https://image.tmdb.org/t/p/w185", s))

		return
	}

	c.Status(http.StatusNotFound)
}
