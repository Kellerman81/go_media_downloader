package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Add Media page's Comics tab: search a series on Comic Vine and
// AniList (/search/comics) and add some of its comics to a list
// (/add/comic: numbers like "1-12, 15", the unit, the list).

func comicMetadataSearchContent(csrf string, acc *userAccess) gomponents.Node {
	lists := getMediaListsByType(acc, "comic")

	listOpts := make([]gomponents.Node, 0, len(lists))
	for listIndex := range lists {
		l := lists[listIndex]

		listOpts = append(listOpts, html.Option(html.Value(l), gomponents.Text(l)))
	}

	return html.Div(
		html.Class("card"),
		html.Div(html.Class("card-body"),
			html.P(html.Class("text-muted small"), gomponents.Text(t(
				"Search a comic series on Comic Vine (with a key) or a manga on AniList, and add the issues, volumes or chapters you want to a list: they are searched on the indexers like books.",
			))),
			html.Form(
				html.Class("row g-2 align-items-end mb-3"),
				gomponents.Attr("onsubmit", "return cmSearch(this)"),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("cmList"),
						gomponents.Text(t("List")),
					),
					html.Select(
						html.ID("cmList"),
						html.Class("form-select"),
						gomponents.Group(listOpts),
					),
				),
				html.Div(
					html.Class("col-md-6"),
					html.Label(
						html.Class("form-label"),
						html.For("cmQuery"),
						gomponents.Text(t("Series")),
					),
					html.Input(
						html.ID("cmQuery"),
						html.Class("form-control"),
						html.Name("q"),
						html.Type("search"),
						html.Required(),
					),
				),
				html.Div(html.Class("col-md-2 d-grid"),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						html.I(
							html.Class("fa-solid fa-magnifying-glass me-1"),
						),
						gomponents.Text(t("Search")),
					),
				),
			),
			html.Div(html.ID("cmResults")),
		),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings("var cmCsrf = ", jsString(csrf), ";\n"+comicSearchJS),
			),
		),
	)
}

const comicSearchJS = `
function cmEsc(v) { var d = document.createElement('div'); d.textContent = v == null ? '' : String(v); return d.innerHTML; }
function cmSearch(f) {
	var box = document.getElementById('cmResults');
	box.innerHTML = '<span class="spinner-border spinner-border-sm"></span>';
	fetch('/search/comics?' + new URLSearchParams({ q: f.q.value }), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (!d.results || !d.results.length) { box.innerHTML = '<p class="text-muted small">' + cmEsc(_t('Nothing found.')) + '</p>'; return; }
			box.innerHTML = '';
			d.results.forEach(function (s) {
				var row = document.createElement('div');
				row.className = 'd-flex flex-wrap gap-2 align-items-start border-top py-2';
				var unit = s.kind === 'manga' ? 'volume' : 'issue';
				var nums = s.issues > 0 ? '1-' + s.issues : '1';
				row.innerHTML = (s.cover ? '<img src="' + cmEsc(s.cover) + '" alt="" referrerpolicy="no-referrer" style="width:56px" class="rounded">' : '<div style="width:56px"></div>') +
					'<div class="flex-grow-1 small" style="min-width:12rem"><div class="fw-semibold">' + cmEsc(s.name) + (s.year ? ' (' + s.year + ')' : '') +
					' <span class="badge text-bg-' + (s.kind === 'manga' ? 'danger' : 'primary') + '">' + cmEsc(s.kind === 'manga' ? _t('Manga') : _t('Comic')) + '</span>' +
					(s.age >= 18 ? ' <span class="badge text-bg-warning">18+</span>' : '') + '</div>' +
					'<div class="text-muted">' + cmEsc([s.publisher, s.genres].filter(Boolean).join(' · ')) + '</div>' +
					'<div class="text-muted" style="max-height:4.5em;overflow:hidden">' + cmEsc(s.summary) + '</div></div>' +
					'<div class="d-flex gap-1 align-items-center"><input class="form-control form-control-sm" style="width:7rem" value="' + nums + '" aria-label="' + cmEsc(_t('Numbers')) + '" title="' + cmEsc(_t('Numbers, e.g. 1-12, 15')) + '">' +
					'<select class="form-select form-select-sm w-auto"><option value="issue"' + (unit === 'issue' ? ' selected' : '') + '>' + cmEsc(_t('Issues')) + '</option>' +
					'<option value="volume"' + (unit === 'volume' ? ' selected' : '') + '>' + cmEsc(_t('Volumes')) + '</option>' +
					'<option value="chapter">' + cmEsc(_t('Chapters')) + '</option></select>' +
					'<button type="button" class="btn btn-sm btn-outline-primary text-nowrap"><i class="fa-solid fa-plus me-1"></i>' + cmEsc(_t('Add')) + '</button></div>';
				row.querySelector('button').addEventListener('click', function () {
					var b = this, body = new URLSearchParams({
						comic_list: document.getElementById('cmList').value, numbers: row.querySelector('input').value, unit: row.querySelector('select').value,
						name: s.name, kind: s.kind, publisher: s.publisher || '', genres: s.genres || '', summary: s.summary || '', cover: s.cover || '',
						year: String(s.year || 0), age: String(s.age), cv: s.cv || '', anilist: s.anilist || '', csrf_token: cmCsrf });
					b.disabled = true;
					fetch('/add/comic', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': cmCsrf } })
						.then(function (x) { return x.json().then(function (d) { if (!x.ok) { throw new Error(d.error || ('HTTP ' + x.status)); } return d; }); })
						.then(function (d) { b.innerHTML = '<i class="fa-solid fa-check me-1"></i>' + cmEsc(_tf('%d added', d.added)); })
						.catch(function (e) { b.disabled = false; alert(e.message); });
				});
				box.appendChild(row);
			});
		})
		.catch(function (e) { box.innerHTML = '<div class="alert alert-danger small">' + cmEsc(e.message) + '</div>'; });
	return false;
}`

// HandleComicSeriesSearch searches series (/search/comics?q=).
func HandleComicSeriesSearch(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Enter a series.")})

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
	defer cancel()

	found, err := importfeed.SearchComicSeries(ctx, q)
	if err != nil && len(found) == 0 {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	out := make([]gin.H, 0, len(found))
	for foundIndex := range found {
		s := found[foundIndex]

		out = append(out, gin.H{
			"name":      s.Name,
			"kind":      s.Kind,
			"publisher": s.Publisher,
			"genres":    s.Genres,
			"summary":   s.Summary,
			"cover":     s.Cover,
			"year":      s.Year,
			"age":       s.AgeMin,
			"cv":        s.ComicvineVolumeID,
			"anilist":   s.AnilistID,
			"issues":    s.Issues,
		})
	}

	c.JSON(http.StatusOK, gin.H{"results": out})
}

// HandleAddComic adds comics of a series to a list (/add/comic).
func HandleAddComic(c *gin.Context) {
	listName := c.PostForm("comic_list")

	cfgp, listid := findCfgpAndListID(listName, config.ComicPrefix, mediaEntriesForKind("comic"))
	if cfgp == nil || listid < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Choose a list.")})

		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	numbers := comics.ParseNumbers(c.PostForm("numbers"))

	unit := c.PostForm("unit")
	if unit != "volume" && unit != "chapter" {
		unit = "issue"
	}

	if name == "" || len(numbers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Enter the numbers to add, e.g. 1-12, 15.")})

		return
	}

	year, _ := strconv.Atoi(c.PostForm("year"))

	age, err := strconv.Atoi(c.PostForm("age"))
	if err != nil {
		age = -1
	}

	s := &importfeed.ComicSeries{
		Name:              name,
		Kind:              c.PostForm("kind"),
		Publisher:         c.PostForm("publisher"),
		Genres:            c.PostForm("genres"),
		Summary:           c.PostForm("summary"),
		Cover:             c.PostForm("cover"),
		Year:              year,
		AgeMin:            age,
		ComicvineVolumeID: c.PostForm("cv"),
		AnilistID:         c.PostForm("anilist"),
	}

	// The issues' ids and release dates (calendar) from Comic Vine.
	if vol, err := strconv.ParseUint(s.ComicvineVolumeID, 10, 64); err == nil && vol > 0 {
		if g := config.GetSettingsGeneral(); g != nil && strings.TrimSpace(g.ComicVineKey) != "" {
			ctx, cancel := context.WithTimeout(c.Request.Context(), time.Minute)
			_, issues, err := comicvine.GetVolume(ctx, strings.TrimSpace(g.ComicVineKey), uint(vol))

			cancel()

			if err != nil {
				logger.Logtype("warn", 0).
					Err(err).
					Str("volume", s.ComicvineVolumeID).
					Msg("comic vine issues")
			}

			s.Issues = importfeed.ComicVineIssues(issues)
		}
	}

	added := 0

	for nIndex := range numbers {
		id, err := importfeed.AddComic(
			cfgp,
			listid,
			name,
			comics.Name{Title: name, Number: comics.Number(numbers[nIndex]), Unit: unit},
			s,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "added": added})

			return
		}

		notifyManualAdd("comic", listName, id, true)

		added++
	}

	c.JSON(http.StatusOK, gin.H{"added": added})
}
