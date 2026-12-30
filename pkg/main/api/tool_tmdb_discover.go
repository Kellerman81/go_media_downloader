package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The TMDb Discover Builder (/admin/tmdb-discover): builds the parameters of
// a list's tmdb_discover entry (lists of type tmdbmoviediscover and
// tmdbshowdiscover) from genres, companies, people, keywords, networks,
// dates and ratings, finds the IDs by name and previews the result. The
// lists form opens it from the field (helper tool "tmdbdiscover").

const tmdbDiscoverURL = "/admin/tmdb-discover"

func adminPageTmdbDiscover(c *gin.Context) {
	media := "movie"
	if c.Query("type") == "tv" {
		media = "tv"
	}

	renderToolPage(c, "TMDb Discover Builder", renderTmdbDiscoverPage(c.Query("value"), media))
}

func renderTmdbDiscoverPage(value, media string) gomponents.Node {
	card := func(title string, body ...gomponents.Node) gomponents.Node {
		return html.Div(
			html.Class("card mb-3"),
			html.Div(
				html.Class("card-header py-2"),
				html.H6(html.Class("mb-0"), gomponents.Text(title)),
			),
			html.Div(append([]gomponents.Node{html.Class("card-body")}, body...)...),
		)
	}

	// idSet is a list of IDs found by name: search field, results, chips
	// and how several are combined.
	idSet := func(key, label, hint string, search bool, modes ...string) gomponents.Node {
		mode := html.Select(
			html.Class("form-select form-select-sm w-auto"),
			gomponents.Attr("data-td-mode", key),
			html.Option(html.Value("and"), gomponents.Text("all of them (,)")),
			html.Option(html.Value("or"), gomponents.Text("any of them (|)")),
		)
		if len(modes) > 0 && modes[0] == "or" {
			mode = html.Select(
				html.Class("form-select form-select-sm w-auto"),
				gomponents.Attr("data-td-mode", key),
				html.Option(html.Value("or"), gomponents.Text("any of them (|)")),
				html.Option(html.Value("and"), gomponents.Text("all of them (,)")),
			)
		}

		placeholder, button := "Name to search", "Search"
		if !search {
			placeholder, button = "ID", "Add"
		}

		return html.Div(
			html.Class("mb-3"),
			gomponents.Attr("data-td-set", key),
			html.Div(
				html.Class("d-flex align-items-center gap-2 mb-1"),
				html.Label(
					html.Class("form-label fw-semibold mb-0 me-auto"),
					gomponents.Text(label),
				),
				mode,
			),
			html.Div(
				html.Class("input-group input-group-sm mb-1"),
				html.Input(
					html.Class("form-control"),
					html.Type("text"),
					html.Placeholder(placeholder),
					gomponents.Attr("data-td-query", key),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-outline-primary"),
					gomponents.Attr("data-td-search", key),
					gomponents.Text(button),
				),
			),
			html.Div(html.Class("list-group small mb-1"), gomponents.Attr("data-td-results", key)),
			html.Div(html.Class("d-flex flex-wrap gap-1"), gomponents.Attr("data-td-chips", key)),
			html.Div(html.Class("form-text"), gomponents.Text(hint)),
		)
	}

	field := func(label, id, typ, placeholder string) gomponents.Node {
		return html.Div(
			html.Class("col-sm-6 col-lg-4 mb-2"),
			html.Label(html.Class("form-label small mb-0"), html.For(id), gomponents.Text(label)),
			html.Input(
				html.Class("form-control form-control-sm"),
				html.ID(id),
				html.Type(typ),
				html.Placeholder(placeholder),
				gomponents.Attr("data-td-field", ""),
			),
		)
	}

	check := func(label, id string) gomponents.Node {
		return html.Div(
			html.Class("form-check form-check-inline"),
			html.Input(
				html.Class("form-check-input"),
				html.Type("checkbox"),
				html.ID(id),
				gomponents.Attr("data-td-field", ""),
			),
			html.Label(html.Class("form-check-label"), html.For(id), gomponents.Text(label)),
		)
	}

	var warning gomponents.Node

	if tmdbDiscoverProvider() == nil {
		warning = html.Div(
			html.Class("alert alert-warning"),
			gomponents.Text(
				"No TMDb API key (themoviedb_apikey in General): genres, searching by name and the preview don't work; the parameters can still be edited.",
			),
		)
	}

	return html.Div(
		html.Class("container-fluid"),
		renderPageHeaderActions(
			"TMDb Discover Builder",
			"Build the parameters of a TMDB discover list (tmdb_discover): pick genres, find companies, people and keywords by name, set dates and ratings, and see what TMDb returns.",
		),
		warning,
		html.Div(
			html.Class("row"),
			html.Div(
				html.Class("col-xl-7"),
				card(
					"What",
					html.Div(
						html.Class("d-flex flex-wrap align-items-center gap-3 mb-3"),
						html.Div(
							html.Class("btn-group btn-group-sm"),
							gomponents.Attr("role", "group"),
							html.Input(
								html.Type("radio"),
								html.Class("btn-check"),
								html.Name("tdType"),
								html.ID("tdTypeMovie"),
								html.Value("movie"),
								gomponents.If(media == "movie", html.Checked()),
							),
							html.Label(
								html.Class("btn btn-outline-primary"),
								html.For("tdTypeMovie"),
								gomponents.Text("Movies"),
							),
							html.Input(
								html.Type("radio"),
								html.Class("btn-check"),
								html.Name("tdType"),
								html.ID("tdTypeTv"),
								html.Value("tv"),
								gomponents.If(media == "tv", html.Checked()),
							),
							html.Label(
								html.Class("btn btn-outline-primary"),
								html.For("tdTypeTv"),
								gomponents.Text("Series"),
							),
						),
						html.Div(
							html.Class("d-flex align-items-center gap-2"),
							html.Label(
								html.Class("small"),
								html.For("tdSort"),
								gomponents.Text("Sort by"),
							),
							html.Select(
								html.Class("form-select form-select-sm w-auto"),
								html.ID("tdSort"),
								gomponents.Attr("data-td-field", ""),
							),
						),
					),
					html.Div(
						html.Class("mb-1 d-flex align-items-center gap-2"),
						html.Label(
							html.Class("form-label fw-semibold mb-0 me-auto"),
							gomponents.Text("Genres"),
						),
						html.Select(
							html.Class("form-select form-select-sm w-auto"),
							gomponents.Attr("data-td-mode", "genres"),
							html.Option(html.Value("and"), gomponents.Text("all of them (,)")),
							html.Option(html.Value("or"), gomponents.Text("any of them (|)")),
						),
					),
					html.Div(html.Class("d-flex flex-wrap gap-1 mb-1"), html.ID("tdGenres")),
					html.Div(
						html.Class("form-text mb-3"),
						gomponents.Text(
							"Click once to require a genre (with_genres), twice to exclude it (without_genres), a third time to clear it.",
						),
					),
					idSet(
						"companies",
						"Companies (with_companies)",
						"Studios and production companies, e.g. Pixar, A24.",
						true,
					),
					html.Div(
						gomponents.Attr("data-td-only", "movie"),
						idSet(
							"people",
							"People (with_people)",
							"Actors or crew: movies with any of them in the cast or crew. Movies only.",
							true,
						),
					),
					html.Div(
						gomponents.Attr("data-td-only", "tv"),
						idSet(
							"networks",
							"Networks (with_networks)",
							"TV networks by ID (TMDb has no network search: the ID is in the network's TMDb address, e.g. 213 = Netflix). Series only.",
							false,
							"or",
						),
					),
					idSet(
						"keywords",
						"Keywords (with_keywords)",
						"TMDb keywords, e.g. christmas, based on novel or book.",
						true,
						"or",
					),
					idSet(
						"nokeywords",
						"Exclude keywords (without_keywords)",
						"Titles with any of these keywords are left out.",
						true,
					),
				),
				card("Filters",
					html.Div(
						html.Class("row"),
						field("Released from", "tdDateFrom", "date", ""),
						field("Released until", "tdDateTo", "date", ""),
						field("Original language (e.g. en, de, ja)", "tdLang", "text", "en"),
						field("Rating at least (0-10)", "tdVoteAvg", "number", "7"),
						field("Votes at least", "tdVoteCount", "number", "100"),
						html.Div(
							gomponents.Attr("data-td-only", "movie"),
							html.Class("col-sm-6 col-lg-4 mb-2 p-0"),
							field("Region (release dates of, e.g. US)", "tdRegion", "text", ""),
						),
						field("Runtime at least (min)", "tdRuntimeMin", "number", ""),
						field("Runtime at most (min)", "tdRuntimeMax", "number", ""),
					),
					html.Div(
						html.Class("mt-2"),
						check("Include adult titles (include_adult)", "tdAdult"),
						html.Span(
							gomponents.Attr("data-td-only", "movie"),
							check("Include videos (include_video)", "tdVideo"),
						),
					),
					html.Div(
						html.Class("mt-3"),
						html.Label(
							html.Class("form-label small mb-0"),
							html.For("tdExtra"),
							gomponents.Text("Other parameters (kept as they are)"),
						),
						html.Input(
							html.Class("form-control form-control-sm font-monospace"),
							html.ID("tdExtra"),
							html.Type("text"),
							gomponents.Attr("data-td-field", ""),
							html.Placeholder("with_watch_providers=8&watch_region=US"),
						),
					),
				),
			),
			html.Div(
				html.Class("col-xl-5"),
				card(
					"Parameters",
					html.Label(
						html.Class("form-label small"),
						html.For("tdParams"),
						gomponents.Text(
							"The value for tmdb_discover (editable: a change here fills the form)",
						),
					),
					html.Textarea(
						html.Class("form-control font-monospace mb-2"),
						html.ID("tdParams"),
						html.Rows("4"),
						gomponents.Text(value),
					),
					html.Div(
						html.Class("d-flex gap-2"),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-primary"),
							html.ID("tdPreview"),
							html.I(html.Class("fa-solid fa-eye me-1")),
							gomponents.Text("Preview"),
						),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary"),
							html.ID("tdCopy"),
							html.I(html.Class("fa-solid fa-copy me-1")),
							gomponents.Text("Copy"),
						),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-danger ms-auto"),
							html.ID("tdReset"),
							gomponents.Text("Clear"),
						),
					),
					html.Div(html.Class("mt-3 small"), html.ID("tdPreviewOut")),
				),
			),
		),
		html.Script(gomponents.Raw(tmdbDiscoverJS)),
	)
}

// tmdbDiscoverProvider is the TMDb provider, nil without an API key (the
// provider exists without one, but TMDb answers nothing).
func tmdbDiscoverProvider() *tmdb.Provider {
	if g := config.GetSettingsGeneral(); g == nil || g.TheMovieDBApiKey == "" {
		return nil
	}

	return providers.GetTMDB()
}

// tmdbDiscoverAdmin answers 403 to non-admins.
func tmdbDiscoverAdmin(c *gin.Context) *tmdb.Provider {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return nil
	}

	p := tmdbDiscoverProvider()
	if p == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "no TMDb API key configured"})
	}

	return p
}

// HandleTmdbDiscoverLookup answers the builder's lookups as JSON (GET
// /admin/tmdb-discover/lookup): kind company, person or keyword with q
// searches by name; kind genre with media movie|tv lists the genres.
func HandleTmdbDiscoverLookup(c *gin.Context) {
	p := tmdbDiscoverAdmin(c)
	if p == nil {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	var (
		out []tmdb.NamedID
		err error
	)

	if kind := c.Query("kind"); kind == "genre" {
		out, err = p.Genres(ctx, c.Query("media"))
	} else {
		out, err = p.SearchDiscoverIDs(ctx, kind, strings.TrimSpace(c.Query("q")))
	}

	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, out)
}

// HandleTmdbDiscoverNames gives the names of IDs (GET
// /admin/tmdb-discover/names?kind=company|person|keyword|network&ids=1,2)
// as an object ID → name; unknown IDs are left out.
func HandleTmdbDiscoverNames(c *gin.Context) {
	p := tmdbDiscoverAdmin(c)
	if p == nil {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	out := make(map[string]string)

	sList := strings.Split(c.Query("ids"), ",")
	for splitIndex := range sList {
		id, err := strconv.Atoi(strings.TrimSpace(sList[splitIndex]))
		if err != nil || splitIndex >= 50 {
			continue
		}

		if name, err := p.DiscoverName(ctx, c.Query("kind"), id); err == nil && name != "" {
			out[strconv.Itoa(id)] = name
		}
	}

	c.JSON(http.StatusOK, out)
}

// tmdbDiscoverTitle is a title of the preview.
type tmdbDiscoverTitle struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
}

// HandleTmdbDiscoverPreview runs the parameters against TMDb (GET
// /admin/tmdb-discover/preview?type=movie|tv&params=...): the number of
// results and the first page's titles.
func HandleTmdbDiscoverPreview(c *gin.Context) {
	p := tmdbDiscoverAdmin(c)
	if p == nil {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	params := strings.TrimSpace(c.Query("params"))

	var (
		total  int
		titles []tmdbDiscoverTitle
	)

	if c.Query("type") == "tv" {
		res, err := p.DiscoverTV(ctx, params, 1)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

			return
		}

		total = res.TotalResults

		items := res.Results

		for itemIndex := range items {
			r := items[itemIndex]

			titles = append(titles, tmdbDiscoverTitle{Title: r.Name, Year: r.FirstAirDate.Year()})
		}
	} else {
		res, err := p.DiscoverMovies(ctx, params, 1)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

			return
		}

		total = res.TotalResults

		values := res.Results

		for valueIndex := range values {
			r := values[valueIndex]
			year := r.Year

			if year == 0 && !r.ReleaseDate.IsZero() {
				year = r.ReleaseDate.Year()
			}

			titles = append(titles, tmdbDiscoverTitle{Title: r.Title, Year: year})
		}
	}

	for titleIndex := range titles {
		if titles[titleIndex].Year == 1 {
			titles[titleIndex].Year = 0
		}
	}

	c.JSON(http.StatusOK, gin.H{"total": total, "titles": titles})
}

const tmdbDiscoverJS = `
(function () {
	var base = '` + tmdbDiscoverURL + `';
	var $ = function (id) { return document.getElementById(id); };
	var out = $('tdParams');

	// The ID lists: parameter, lookup kind, default way to combine.
	var sets = {
		companies: { param: 'with_companies', kind: 'company' },
		people: { param: 'with_people', kind: 'person', only: 'movie' },
		networks: { param: 'with_networks', kind: 'network', only: 'tv' },
		keywords: { param: 'with_keywords', kind: 'keyword' },
		nokeywords: { param: 'without_keywords', kind: 'keyword' }
	};
	var sorts = {
		movie: ['popularity.desc', 'popularity.asc', 'primary_release_date.desc', 'primary_release_date.asc', 'vote_average.desc', 'vote_count.desc', 'revenue.desc', 'title.asc'],
		tv: ['popularity.desc', 'popularity.asc', 'first_air_date.desc', 'first_air_date.asc', 'vote_average.desc', 'vote_count.desc', 'name.asc']
	};
	var fields = {
		tdVoteAvg: 'vote_average.gte', tdVoteCount: 'vote_count.gte', tdLang: 'with_original_language',
		tdRuntimeMin: 'with_runtime.gte', tdRuntimeMax: 'with_runtime.lte', tdRegion: 'region'
	};
	var state, names = {}, genreList = { movie: null, tv: null };

	function type() { return $('tdTypeTv').checked ? 'tv' : 'movie'; }
	function dateKey() { return type() === 'tv' ? 'first_air_date' : 'primary_release_date'; }
	function mode(key) { return document.querySelector('[data-td-mode="' + key + '"]'); }

	function splitIDs(v, key) {
		if (v.indexOf('|') >= 0) { mode(key).value = 'or'; }
		else if (v.indexOf(',') >= 0) { mode(key).value = 'and'; }
		return v.split(/[|,]/).map(function (s) { return s.trim(); }).filter(Boolean);
	}

	// parse fills the form from a parameter string.
	function parse(value) {
		state = { genres: {}, sets: {} };
		Object.keys(sets).forEach(function (k) { state.sets[k] = []; });
		document.querySelectorAll('[data-td-field]').forEach(function (el) { if (el.type === 'checkbox') { el.checked = false; } else { el.value = ''; } });

		var extra = [];
		var params = new URLSearchParams(value.replace(/^[?&]+/, ''));
		params.forEach(function (v, k) {
			var known = true;
			if (k === 'with_genres') { splitIDs(v, 'genres').forEach(function (id) { state.genres[id] = 'with'; }); }
			else if (k === 'without_genres') { v.split(/[|,]/).filter(Boolean).forEach(function (id) { state.genres[id.trim()] = 'without'; }); }
			else if (k === 'sort_by') { state.sort = v; }
			else if (k === 'include_adult') { $('tdAdult').checked = v === 'true'; }
			else if (k === 'include_video') { $('tdVideo').checked = v === 'true'; }
			else if (k === dateKey() + '.gte') { $('tdDateFrom').value = v; }
			else if (k === dateKey() + '.lte') { $('tdDateTo').value = v; }
			else {
				known = false;
				Object.keys(sets).forEach(function (s) { if (sets[s].param === k) { state.sets[s] = splitIDs(v, s); known = true; } });
				Object.keys(fields).forEach(function (f) { if (fields[f] === k) { $(f).value = v; known = true; } });
			}
			if (!known) { extra.push(k + '=' + v); }
		});
		$('tdExtra').value = extra.join('&');
		fillSorts();
		renderGenres();
		Object.keys(sets).forEach(function (s) { renderChips(s); resolveNames(s); });
	}

	function enc(v) { return encodeURIComponent(v).replace(/%7C/gi, '|').replace(/%2C/gi, ','); }

	// build writes the parameter string from the form.
	function build() {
		var p = [];
		var add = function (k, v) { if (v !== '' && v != null) { p.push(k + '=' + enc(v)); } };
		var t = type();
		if ($('tdAdult').checked) { add('include_adult', 'true'); }
		if (t === 'movie' && $('tdVideo').checked) { add('include_video', 'true'); }
		add('sort_by', $('tdSort').value);
		add(dateKey() + '.gte', $('tdDateFrom').value);
		add(dateKey() + '.lte', $('tdDateTo').value);
		Object.keys(fields).forEach(function (f) { if (f !== 'tdRegion' || t === 'movie') { add(fields[f], $(f).value.trim()); } });
		var gw = [], gwo = [];
		Object.keys(state.genres).forEach(function (id) { (state.genres[id] === 'with' ? gw : gwo).push(id); });
		add('with_genres', gw.join(mode('genres').value === 'or' ? '|' : ','));
		add('without_genres', gwo.join(','));
		Object.keys(sets).forEach(function (s) {
			if (sets[s].only && sets[s].only !== t) { return; }
			var m = mode(s);
			add(sets[s].param, state.sets[s].join(m && m.value === 'or' ? '|' : ','));
		});
		var extra = $('tdExtra').value.trim().replace(/^[?&]+/, '');
		if (extra) { p.push(extra); }
		out.value = p.join('&');
	}

	function fillSorts() {
		var sel = $('tdSort'), cur = state.sort || sel.value;
		sel.innerHTML = '<option value="">(TMDb default: popularity.desc)</option>';
		sorts[type()].forEach(function (s) { sel.add(new Option(s, s)); });
		if (cur && sorts[type()].indexOf(cur) < 0) { sel.add(new Option(cur, cur)); }
		sel.value = cur || '';
		delete state.sort;
	}

	function json(url) {
		return fetch(url, { credentials: 'same-origin' }).then(function (r) {
			return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || r.statusText); } return d; });
		});
	}

	function renderGenres() {
		var box = $('tdGenres'), t = type();
		var list = genreList[t];
		if (!list) {
			list = Object.keys(state.genres).map(function (id) { return { id: +id, name: 'ID ' + id }; });
			json(base + '/lookup?kind=genre&media=' + t).then(function (d) { genreList[t] = d; renderGenres(); }).catch(function () {});
		}
		box.innerHTML = '';
		list.forEach(function (g) {
			var b = document.createElement('button'), st = state.genres[g.id];
			b.type = 'button';
			b.className = 'btn btn-sm ' + (st === 'with' ? 'btn-success' : st === 'without' ? 'btn-danger' : 'btn-outline-secondary');
			b.textContent = (st === 'without' ? '− ' : st === 'with' ? '+ ' : '') + g.name;
			b.title = 'ID ' + g.id;
			b.onclick = function () {
				var s = state.genres[g.id];
				if (!s) { state.genres[g.id] = 'with'; } else if (s === 'with') { state.genres[g.id] = 'without'; } else { delete state.genres[g.id]; }
				renderGenres(); build();
			};
			box.appendChild(b);
		});
	}

	function renderChips(key) {
		var box = document.querySelector('[data-td-chips="' + key + '"]');
		box.innerHTML = '';
		state.sets[key].forEach(function (id) {
			var chip = document.createElement('span');
			chip.className = 'badge text-bg-primary d-inline-flex align-items-center gap-1';
			chip.textContent = (names[sets[key].kind + ':' + id] || 'ID') + ' (' + id + ')';
			var x = document.createElement('button');
			x.type = 'button';
			x.className = 'btn-close btn-close-white';
			x.style.fontSize = '.55rem';
			x.setAttribute('aria-label', 'Remove');
			x.onclick = function () { state.sets[key] = state.sets[key].filter(function (v) { return v !== id; }); renderChips(key); build(); };
			chip.appendChild(x);
			box.appendChild(chip);
		});
	}

	function resolveNames(key) {
		var kind = sets[key].kind;
		var ids = state.sets[key].filter(function (id) { return !names[kind + ':' + id]; });
		if (!ids.length) { return; }
		json(base + '/names?kind=' + kind + '&ids=' + ids.join(',')).then(function (d) {
			Object.keys(d).forEach(function (id) { names[kind + ':' + id] = d[id]; });
			renderChips(key);
		}).catch(function () {});
	}

	function addID(key, id, name) {
		id = String(id);
		if (name) { names[sets[key].kind + ':' + id] = name; }
		if (state.sets[key].indexOf(id) < 0) { state.sets[key].push(id); }
		renderChips(key); build();
	}

	function search(key) {
		var q = document.querySelector('[data-td-query="' + key + '"]'), res = document.querySelector('[data-td-results="' + key + '"]');
		var text = q.value.trim();
		if (!text) { return; }
		if (sets[key].kind === 'network') {
			if (/^\d+$/.test(text)) { addID(key, text); resolveNames(key); q.value = ''; }
			return;
		}
		res.innerHTML = '<div class="list-group-item text-muted">Searching…</div>';
		json(base + '/lookup?kind=' + sets[key].kind + '&q=' + encodeURIComponent(text)).then(function (d) {
			res.innerHTML = '';
			if (!d.length) { res.innerHTML = '<div class="list-group-item text-muted">Nothing found</div>'; return; }
			d.slice(0, 10).forEach(function (r) {
				var b = document.createElement('button');
				b.type = 'button';
				b.className = 'list-group-item list-group-item-action py-1';
				b.textContent = r.name + (r.extra ? ' · ' + r.extra : '') + ' (' + r.id + ')';
				b.onclick = function () { addID(key, r.id, r.name); res.innerHTML = ''; q.value = ''; };
				res.appendChild(b);
			});
		}).catch(function (e) { res.innerHTML = ''; var d = document.createElement('div'); d.className = 'list-group-item text-danger'; d.textContent = e.message; res.appendChild(d); });
	}

	function showOnly() {
		var t = type();
		document.querySelectorAll('[data-td-only]').forEach(function (el) { el.classList.toggle('d-none', el.getAttribute('data-td-only') !== t); });
	}

	Object.keys(sets).forEach(function (key) {
		document.querySelector('[data-td-search="' + key + '"]').onclick = function () { search(key); };
		document.querySelector('[data-td-query="' + key + '"]').addEventListener('keydown', function (e) { if (e.key === 'Enter') { e.preventDefault(); search(key); } });
	});
	document.querySelectorAll('[data-td-mode]').forEach(function (el) { el.addEventListener('change', build); });
	document.querySelectorAll('[data-td-field]').forEach(function (el) { el.addEventListener('input', build); el.addEventListener('change', build); });
	document.querySelectorAll('input[name="tdType"]').forEach(function (el) {
		el.addEventListener('change', function () {
			// The dates have other names for series; keep what was entered.
			state.sort = '';
			showOnly(); fillSorts(); renderGenres(); build();
		});
	});
	out.addEventListener('change', function () { parse(out.value); build(); });
	$('tdReset').onclick = function () { parse(''); build(); $('tdPreviewOut').innerHTML = ''; };
	$('tdCopy').onclick = function () {
		navigator.clipboard.writeText(out.value).then(function () { if (typeof showToaster === 'function') { showToaster('success', 'Copied'); } });
	};
	$('tdPreview').onclick = function () {
		var box = $('tdPreviewOut');
		box.textContent = 'Asking TMDb…';
		json(base + '/preview?type=' + type() + '&params=' + encodeURIComponent(out.value)).then(function (d) {
			box.innerHTML = '';
			var h = document.createElement('div');
			h.className = 'fw-semibold mb-1';
			h.textContent = d.total + ' titles; the first page:';
			box.appendChild(h);
			var ol = document.createElement('ol');
			ol.className = 'mb-0';
			(d.titles || []).forEach(function (t) { var li = document.createElement('li'); li.textContent = t.title + (t.year ? ' (' + t.year + ')' : ''); ol.appendChild(li); });
			box.appendChild(ol);
		}).catch(function (e) { box.innerHTML = ''; var d = document.createElement('div'); d.className = 'text-danger'; d.textContent = e.message; box.appendChild(d); });
	};

	showOnly();
	parse(out.value);
	build();
})();
`
