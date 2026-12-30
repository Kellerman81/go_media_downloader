package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/suggest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Suggestions (Library Tasks, suggestions_enabled): movies and series to
// add that fit what the database has (package suggest), with an Add button
// that imports one into a list and a Dismiss button.

// findSuggestionsJob is the scheduler's name of suggest.FindAll.
const findSuggestionsJob = "FindSuggestions"

func init() {
	utils.RegisterGlobalJob(findSuggestionsJob, func(ctx context.Context) error {
		if !config.GetSettingsGeneral().SuggestionsEnabled {
			return nil
		}

		err := suggest.FindAll(ctx)
		if errors.Is(err, suggest.ErrRunning) {
			return nil
		}

		return err
	})
}

// suggestionKindPrefix is the media group prefix of a kind's lists.
var suggestionKindPrefix = map[string]string{"movie": "movie_", "series": "serie_"}

func adminPageSuggestions(c *gin.Context) {
	csrf := getCSRFToken(c)

	var buf strings.Builder

	enabled := config.GetSettingsGeneral().SuggestionsEnabled

	page(c, "Suggestions", false, false, true, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-wand-magic-sparkles",
			"Suggestions",
			"Movies and series to add that fit what the database has: its genres, decades, cast and studios, more for titles with files, "+
				"played often or rated well. Candidates come from the TMDB recommendations saved with the metadata, the local IMDb database "+
				"and TMDB Discover (the favorite studios' and cast's titles, also upcoming ones). The job Find Suggestions runs daily.",
		),
		gomponents.If(!enabled, html.Div(
			html.Class("alert alert-info"),
			gomponents.Text("Suggestions are off. Switch on "),
			html.A(
				html.Href("/admin/config/general"),
				gomponents.Text("Suggest Titles To Add (suggestions_enabled)"),
			),
			gomponents.Text(" in the general settings."),
		)),
		gomponents.If(
			enabled && providers.GetTMDB() == nil,
			html.Div(
				html.Class("alert alert-warning"),
				gomponents.Text(
					"Without a TMDB API key only the local IMDb database is used, without posters, and titles can't be added.",
				),
			),
		),
		html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
		gomponents.If(enabled, html.Div(
			html.Class("d-flex align-items-center gap-2 mb-3"),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-primary"),
				hx.Post("/admin/suggestions/run"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#sgStatus"),
				html.I(html.Class("fa-solid fa-rotate me-1")),
				gomponents.Text("Find suggestions now"),
			),
			html.Div(html.ID("sgStatus"), renderSuggestionStatus(false)),
		)),
		gomponents.If(enabled, renderSuggestionRuns()),
		html.Script(gomponents.Raw(`
// sgAdd adds a suggestion to the chosen list.
function sgAdd(btn) {
	var card = btn.closest('.sg-card');
	var list = card.querySelector('select').value;
	if (!list) { return; }
	btn.disabled = true;
	var body = new URLSearchParams(card.dataset);
	body.set('list', list);
	body.set('csrf_token', document.querySelector('input[name=csrf_token]').value);
	fetch('/admin/suggestions/add', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': body.get('csrf_token') } })
		.then(function (r) { return r.text(); })
		.then(function (t) { card.querySelector('.sg-result').innerHTML = t; if (t.indexOf('bg-success') < 0) { btn.disabled = false; } });
}

// sgDismiss hides a suggestion for good.
function sgDismiss(btn) {
	var card = btn.closest('.sg-card');
	var body = new URLSearchParams({ key: card.dataset.key, csrf_token: document.querySelector('input[name=csrf_token]').value });
	fetch('/admin/suggestions/dismiss', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': body.get('csrf_token') } })
		.then(function (r) { if (r.ok) { card.remove(); } });
}`)),
		html.StyleEl(
			gomponents.Raw(
				`.sg-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:1rem}
.sg-card img{width:100%;aspect-ratio:2/3;object-fit:cover;border-radius:.4rem;background:var(--bs-secondary-bg)}
.sg-noposter{width:100%;aspect-ratio:2/3;border-radius:.4rem;background:var(--bs-secondary-bg);display:flex;align-items:center;justify-content:center;font-size:2rem;color:var(--bs-secondary-color)}
#sgSpin{display:none}`,
			),
		),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// renderSuggestionStatus says whether a run is going on; wait: polled by
// a page that started one (reloads it when the run ends).
func renderSuggestionStatus(wait bool) gomponents.Node {
	if !suggest.Running() {
		return nil
	}

	return html.Span(
		html.Class("small text-muted"),
		hx.Get("/admin/suggestions/status?wait=1"),
		hx.Trigger("every 5s"),
		hx.Target("#sgStatus"),
		html.Span(html.Class("spinner-border spinner-border-sm me-1")),
		gomponents.Text(
			"Looking for suggestions - this takes a few minutes; the page reloads when done.",
		),
	)
}

// HandleSuggestionStatus answers the status (/admin/suggestions/status).
func HandleSuggestionStatus(c *gin.Context) {
	if c.Query("wait") == "1" && !suggest.Running() {
		c.Header("HX-Refresh", "true")
	}

	c.String(http.StatusOK, renderComponentToString(renderSuggestionStatus(true)))
}

// HandleSuggestionRun starts a run (/admin/suggestions/run).
func HandleSuggestionRun(c *gin.Context) {
	if !config.GetSettingsGeneral().SuggestionsEnabled {
		c.String(
			http.StatusOK,
			renderAlert("Suggestions are off (suggestions_enabled).", "warning"),
		)

		return
	}

	if err := suggest.Start(); err != nil && !errors.Is(err, suggest.ErrRunning) {
		c.String(http.StatusOK, renderAlert(err.Error(), "danger"))

		return
	}

	c.String(http.StatusOK, renderComponentToString(renderSuggestionStatus(true)))
}

func renderSuggestionRuns() gomponents.Node {
	state := suggest.LoadState()
	lists := listReviewLists()

	labels := map[string]string{"movie": "Movies", "series": "Series"}
	sections := make([]gomponents.Node, 0, len(suggest.LibraryKinds))

	kinds := suggest.LibraryKinds
	for kindIndex := range kinds {
		kind := kinds[kindIndex]
		run := state.Runs[kind]

		if run == nil {
			sections = append(sections, html.Div(html.Class("mb-4"),
				html.H5(gomponents.Text(labels[kind])),
				html.P(html.Class("text-muted"), gomponents.Text("Not looked for yet."))))

			continue
		}

		var opts []gomponents.Node

		for listIndex := range lists {
			l := lists[listIndex]
			if strings.HasPrefix(l.Value, suggestionKindPrefix[kind]) {
				opts = append(opts, html.Option(html.Value(l.Value), gomponents.Text(l.Label)))
			}
		}

		profile := make([]string, 0)
		if len(run.TopGenres) > 0 {
			profile = append(
				profile,
				logger.JoinStrings("genres: ", logger.JoinStringsSep(run.TopGenres, ", ")),
			)
		}

		if len(run.TopPeople) > 0 {
			profile = append(
				profile,
				logger.JoinStrings("cast: ", logger.JoinStringsSep(run.TopPeople, ", ")),
			)
		}

		if len(run.TopCompanies) > 0 {
			profile = append(
				profile,
				logger.JoinStrings("studios: ", logger.JoinStringsSep(run.TopCompanies, ", ")),
			)
		}

		info := logger.JoinStrings(run.Updated.Format(
			"2006-01-02 15:04",
		), " · ", strconv.Itoa(
			run.Seeds,
		), " titles in the database")
		if run.Companies > 0 {
			info = logger.JoinStrings(
				info,
				" · studios loaded for ",
				strconv.Itoa(run.Companies),
				" titles",
			)
		}

		cards := make([]gomponents.Node, 0, len(run.Items))
		for itemIndex := range run.Items {
			cards = append(cards, renderSuggestionCard(&run.Items[itemIndex], opts))
		}

		sections = append(sections, html.Div(
			html.Class("mb-5"),
			html.H5(
				gomponents.Text(labels[kind]),
				html.Span(
					html.Class("badge bg-secondary ms-2"),
					gomponents.Text(strconv.Itoa(len(run.Items))),
				),
			),
			html.P(html.Class("small text-muted mb-1"), gomponents.Text(info)),
			gomponents.If(
				len(profile) > 0,
				html.P(
					html.Class("small mb-2"),
					html.Strong(gomponents.Text("The database likes: ")),
					gomponents.Text(logger.JoinStringsSep(profile, " · ")),
				),
			),
			gomponents.If(
				run.Error != "",
				html.Div(html.Class("alert alert-warning py-2"), gomponents.Text(run.Error)),
			),
			gomponents.If(len(opts) == 0, html.P(
				html.Class("small text-warning"),
				gomponents.Text(
					logger.JoinStrings("No enabled list with a list source in a ", strings.ToLower(
						labels[kind],
					), " group to add to."),
				),
			)),
			html.Div(html.Class("sg-grid"), gomponents.Group(cards)),
		))
	}

	return gomponents.Group(sections)
}

// suggestionSourceLabels name where a suggestion came from.
var suggestionSourceLabels = map[string]string{
	"related":  "TMDB recommendations",
	"imdb":     "IMDb",
	"company":  "studio",
	"cast":     "cast",
	"upcoming": "upcoming",
}

func renderSuggestionCard(s *suggest.Candidate, opts []gomponents.Node) gomponents.Node {
	poster := html.Div(html.Class("sg-noposter"), html.I(html.Class("fa-solid fa-film")))
	if s.Poster != "" {
		poster = html.Img(
			html.Src(apiexternal_v2.ImageURL(s.Poster, apiexternal_v2.TMDBImageBase+"w342")),
			html.Alt(""),
			gomponents.Attr("loading", "lazy"),
		)
	}

	title := s.Title
	if s.Year > 0 {
		title = logger.JoinStrings(title, " (", strconv.Itoa(s.Year), ")")
	}

	badges := make([]gomponents.Node, 0, len(s.Sources)+1)
	srcs := s.Sources

	for sourceIndex := range srcs {
		src := srcs[sourceIndex]

		badges = append(
			badges,
			html.Span(
				html.Class(
					logger.JoinStrings(
						"badge ",
						map[bool]string{true: "bg-warning text-dark", false: "bg-secondary"}[src == "upcoming"],
					),
				),
				gomponents.Text(suggestionSourceLabels[src]),
			),
		)
	}

	if s.Rating > 0 {
		badges = append(
			badges,
			html.Span(
				html.Class("badge bg-body-tertiary text-body border"),
				html.I(html.Class("fa-solid fa-star text-warning me-1")),
				gomponents.Text(strconv.FormatFloat(s.Rating, 'f', 1, 64)),
			),
		)
	}

	var links []gomponents.Node

	if s.TMDB > 0 {
		links = append(
			links,
			html.A(
				html.Href(
					logger.JoinStrings(
						"https://www.themoviedb.org/",
						map[bool]string{true: "movie", false: "tv"}[s.Kind == "movie"],
						"/",
						strconv.Itoa(
							s.TMDB,
						),
					),
				),
				html.Target("_blank"),
				html.Rel("noopener"),
				gomponents.Text("TMDB"),
			),
		)
	}

	if s.IMDb != "" {
		links = append(
			links,
			html.A(
				html.Href(logger.JoinStrings("https://www.imdb.com/title/", s.IMDb)),
				html.Target("_blank"),
				html.Rel("noopener"),
				gomponents.Text("IMDb"),
			),
		)
	}

	return html.Div(
		html.Class("sg-card card p-2"),
		html.Data("key", s.Key()),
		html.Data("kind", s.Kind),
		html.Data("tmdb", strconv.Itoa(s.TMDB)),
		html.Data("imdb", s.IMDb),
		html.Data("tvdb", strconv.Itoa(s.TVDB)),
		html.Data("title", s.Title),
		poster,
		html.Div(html.Class("fw-semibold mt-2"), gomponents.Text(title)),
		html.Div(html.Class("d-flex flex-wrap gap-1 my-1"), gomponents.Group(badges)),
		gomponents.If(
			len(s.Reasons) > 0,
			html.Div(
				html.Class("small text-muted"),
				gomponents.Text(logger.JoinStringsSep(s.Reasons, " · ")),
			),
		),
		html.Div(html.Class("small d-flex gap-2"), gomponents.Group(links)),
		html.Div(
			html.Class("input-group input-group-sm mt-2"),
			html.Select(
				html.Class("form-select"),
				html.Aria("label", "List"),
				gomponents.Group(opts),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-success"),
				gomponents.If(len(opts) == 0, html.Disabled()),
				gomponents.Attr(
					"onclick",
					"sgAdd(this)",
				),
				html.I(html.Class("fa-solid fa-plus me-1")),
				gomponents.Text("Add"),
			),
		),
		html.Div(
			html.Class("d-flex align-items-center mt-1"),
			html.Div(html.Class("sg-result small flex-grow-1")),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-link text-muted"),
				html.Title("Don't suggest it again"),
				gomponents.Attr("onclick", "sgDismiss(this)"),
				gomponents.Text("Dismiss"),
			),
		),
	)
}

// HandleSuggestionDismiss hides a suggestion (/admin/suggestions/dismiss:
// key).
func HandleSuggestionDismiss(c *gin.Context) {
	if err := suggest.Dismiss(c.PostForm("key")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleSuggestionAdd imports a suggestion into a list
// (/admin/suggestions/add: kind, key, tmdb, imdb, tvdb, title, list as
// "group|index"), like List Review's Add: movies by IMDb id, series by
// TVDB id (looked up at TMDB when the suggestion has none).
func HandleSuggestionAdd(c *gin.Context) {
	c.Header("Content-Type", "text/html")

	fail := func(msg string) {
		c.String(
			http.StatusOK,
			renderComponentToString(
				html.Span(
					html.Class("badge bg-danger text-wrap"),
					gomponents.Text(logger.JoinStrings("Not added: ", msg)),
				),
			),
		)
	}

	kind := c.PostForm("kind")

	cfgp, listid, ok := listReviewTarget(c.PostForm("list"))
	if !ok || !strings.HasPrefix(cfgp.NamePrefix, suggestionKindPrefix[kind]) {
		fail("unknown list")

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	tmdbID, _ := strconv.Atoi(c.PostForm("tmdb"))
	tvdbID, _ := strconv.Atoi(c.PostForm("tvdb"))
	imdb := c.PostForm("imdb")
	tmdb := providers.GetTMDB()

	var entry any

	switch kind {
	case "movie":
		if imdb == "" && tmdbID > 0 && tmdb != nil {
			if ids, err := tmdb.GetMovieExternalIDs(ctx, tmdbID); err == nil && ids != nil {
				imdb = ids.IMDbID
			}
		}

		if imdb == "" {
			fail("no IMDb id known for it")

			return
		}

		entry = imdb

	case "series":
		if tvdbID == 0 && tmdb != nil {
			if tmdbID == 0 && imdb != "" {
				if r, err := tmdb.FindSeriesByIMDbID(
					ctx,
					imdb,
				); err == nil && r != nil &&
					len(r.TVResults) > 0 {
					tmdbID = r.TVResults[0].ID
				}
			}

			if tmdbID > 0 {
				if ids, err := tmdb.GetSeriesExternalIDs(ctx, tmdbID); err == nil && ids != nil {
					tvdbID = ids.TVDbID
				}
			}
		}

		if tvdbID == 0 {
			fail("no TVDB id known for it")

			return
		}

		var m config.ManualConfig

		m.Name, m.TvdbID = c.PostForm("title"), tvdbID
		entry = m

	default:
		fail("unknown kind")

		return
	}

	b, err := json.Marshal(entry)
	if err != nil {
		fail(err.Error())

		return
	}

	if err := utils.AddListReviewItem(ctx, cfgp, listid, kind, string(b)); err != nil {
		fail(err.Error())

		return
	}

	suggest.Taken(c.PostForm("key"))

	c.String(http.StatusOK, `<span class="badge bg-success">Added</span>`)
}
