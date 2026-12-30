package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/sites"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// External Sites (/admin/sites): search a [[sites]] entry and download a
// result into its media group's import folder, which is then imported.

// ExternalSitesPage is the page.
func ExternalSitesPage(c *gin.Context) {
	items := config.GetSettingsSiteAll()

	opts := make([]gomponents.Node, 0, len(items))
	for i := range items {
		s := &items[i]
		label := logger.JoinStrings(s.Name, " (", s.MediaType, " → ", s.MediaGroup, ")")

		opts = append(
			opts,
			html.Option(
				html.Value(s.Name),
				gomponents.If(c.Query("site") == s.Name, html.Selected()),
				gomponents.Text(label),
			),
		)
	}

	body := html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-globe",
			"External Sites",
			"Search a site with yt-dlp (YouTube, SoundCloud, Dailymotion, ...) or a music catalog (iTunes, Deezer, Spotify: the audio then comes from YouTube) "+
				"and download a result into the import folder of the site's media group, which then imports it. Sites are set up under Configuration → External Sites. "+
				"No DRM protected streams: yt-dlp refuses them.",
		),
		gomponents.If(len(items) == 0, html.Div(
			html.Class("alert alert-info"),
			gomponents.Text(
				"No sites yet: ",
			),
			html.A(html.Href("/admin/config/sites"), gomponents.Text("add one")),
			gomponents.Text("."),
		)),
		gomponents.If(len(items) > 0, html.Form(
			html.ID("esForm"),
			html.Class("row g-2 align-items-end mb-3"),
			html.Div(
				html.Class("col-auto"),
				html.Label(
					html.Class("form-label small mb-0"),
					html.For("esSite"),
					gomponents.Text("Site"),
				),
				html.Select(
					html.Class("form-select form-select-sm"),
					html.ID("esSite"),
					html.Name("site"),
					gomponents.Group(opts),
				),
			),
			html.Div(
				html.Class("col"),
				html.Label(
					html.Class("form-label small mb-0"),
					html.For("esQuery"),
					gomponents.Text("Search"),
				),
				html.Input(
					html.Type("search"),
					html.Class("form-control form-control-sm"),
					html.ID("esQuery"),
					html.Name("q"),
					html.Value(
						c.Query("q"),
					),
					html.Placeholder("Title, artist, channel …"),
					html.Required(),
				),
			),
			html.Div(
				html.Class("col-auto"),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-primary"),
					html.ID("esGo"),
					html.I(
						html.Class("fa-solid fa-magnifying-glass me-1"),
					),
					gomponents.Text("Search"),
				),
			),
		)),
		html.Div(html.ID("esResults"), html.Class("mb-4")),
		html.H4(html.Class("mb-3"), gomponents.Text("Downloads")),
		html.Div(
			html.ID("esDownloads"),
			hx.Get("/admin/sites/downloads"),
			hx.Trigger("every 3s [!document.querySelector('.modal.show')], esRefresh from:body"),
			hx.Swap("innerHTML"),
			renderSiteDownloads(getCSRFToken(c)),
		),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings(
					"var esCsrf = ",
					jsString(getCSRFToken(c)),
					";\n",
					siteInfoJS,
					externalSitesJS,
				),
			),
		),
	)

	renderPageIn(c, "External Sites", true, body)
}

const externalSitesJS = `
function esEsc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return '&#' + c.charCodeAt(0) + ';'; }); }
function esDur(s) { if (!s) { return ''; } var h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = ('0' + (s % 60)).slice(-2); return h ? h + ':' + ('0' + m).slice(-2) + ':' + x : m + ':' + x; }
var esLast = [];
document.getElementById('esForm') && document.getElementById('esForm').addEventListener('submit', function (e) {
	e.preventDefault();
	var site = document.getElementById('esSite').value, q = document.getElementById('esQuery').value.trim(), box = document.getElementById('esResults'), btn = document.getElementById('esGo');
	if (!q) { return; }
	btn.disabled = true;
	box.innerHTML = '<div class="text-muted"><span class="spinner-border spinner-border-sm me-2"></span>Searching…</div>';
	history.replaceState(null, '', '?site=' + encodeURIComponent(site) + '&q=' + encodeURIComponent(q));
	fetch('/admin/sites/search?site=' + encodeURIComponent(site) + '&q=' + encodeURIComponent(q), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); })
		.then(function (j) {
			esLast = j.results || [];
			if (!esLast.length) { box.innerHTML = '<p class="text-muted">Nothing found.</p>'; return; }
			box.innerHTML = '<div class="list-group">' + esLast.map(function (r, i) {
				var title = r.url ? '<a href="' + esEsc(r.url) + '" target="_blank" rel="noopener noreferrer">' + esEsc(r.title) + '</a>' : esEsc(r.title);
				var sub = [r.by, r.album, r.year || '', esDur(r.duration)].filter(Boolean).map(esEsc).join(' · ') +
					(r.short ? ' <span class="badge text-bg-secondary ms-1" title="Shorter than a whole movie or the entry: probably a trailer, review or clip">too short</span>' : '') + siteInfoSlot(r, i);
				return '<div class="list-group-item d-flex gap-3 align-items-center' + (r.short ? ' opacity-75' : '') + '">' +
					(r.thumb ? '<img src="' + esEsc(r.thumb) + '" alt="" loading="lazy" referrerpolicy="no-referrer" style="width:120px;height:68px;object-fit:cover;border-radius:.25rem">' :
						'<div style="width:120px;height:68px" class="bg-body-secondary rounded"></div>') +
					'<div class="flex-grow-1 min-w-0"><div class="fw-semibold text-truncate">' + title + '</div><div class="small text-muted">' + sub + '</div></div>' +
					'<button type="button" class="btn btn-sm btn-outline-primary es-dl" data-i="' + i + '"><i class="fa-solid fa-download me-1"></i>Download</button></div>';
			}).join('') + '</div>';
			siteInfoLoad(box, esLast, site, '');
		})
		.catch(function (e) { box.innerHTML = '<div class="alert alert-danger">' + esEsc(e.message) + '</div>'; })
		.then(function () { btn.disabled = false; });
});
document.addEventListener('click', function (e) {
	var b = e.target.closest('.es-dl');
	if (!b) { return; }
	var r = esLast[+b.dataset.i];
	b.disabled = true;
	var body = new URLSearchParams({ site: document.getElementById('esSite').value, result: JSON.stringify(r) });
	fetch('/admin/sites/download', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': esCsrf }, body: body })
		.then(function (x) { return x.json().then(function (j) { if (!x.ok) { throw new Error(j.error || ('HTTP ' + x.status)); } return j; }); })
		.then(function (j) {
			b.innerHTML = '<i class="fa-solid fa-check me-1"></i>Queued';
			if (typeof showToaster === 'function') { showToaster('success', 'Downloading in the background (job "' + j.job + '"), then importing into ' + j.group + '. Progress: Downloads below.'); }
			if (window.htmx) { htmx.trigger(document.body, 'esRefresh'); }
		})
		.catch(function (e) { b.disabled = false; if (typeof showToaster === 'function') { showToaster('error', e.message); } else { alert(e.message); } });
});
`

// HandleExternalSitesSearch searches a site (/admin/sites/search: site, q).
func HandleExternalSitesSearch(c *gin.Context) {
	s := sites.Find(c.Query("site"))
	if s == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown site"})

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()

	res, err := sites.Search(ctx, s, c.Query("q"), 25)
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str("site", s.Name).Msg("External sites: search failed")
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	if res == nil {
		res = make([]sites.Result, 0)
	}

	length, _ := strconv.Atoi(c.Query("length"))
	sites.MoveShort(res, sites.MinLength(s, length))

	c.JSON(http.StatusOK, gin.H{"results": res})
}

// HandleExternalSitesInfo loads what the search doesn't list about a
// result (/admin/sites/info: site, url, group as for a download): its
// audio languages, its best height, and whether a language fits the media
// group's allowed_languages (fits: null when the group has none or the
// site names no language).
func HandleExternalSitesInfo(c *gin.Context) {
	s := sites.Find(c.Query("site"))
	if s == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown site"})

		return
	}

	site := *s
	if g := strings.TrimSpace(c.Query("group")); g != "" {
		site.MediaGroup = g
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	info, err := sites.VideoInfo(ctx, &site, c.Query("url"))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	names := make([]string, 0, len(info.Languages))
	for i := range info.Languages {
		names = append(
			names,
			cmp.Or(config.LanguageNames[config.LanguageCode(info.Languages[i])], info.Languages[i]),
		)
	}

	var fits *bool

	if allowed := siteAllowedLanguages(&site); len(allowed) > 0 && len(info.Languages) > 0 {
		ok := false

		for i := range info.Languages {
			code := config.LanguageCode(info.Languages[i])
			for j := range allowed {
				if a := config.LanguageCode(allowed[j]); a != "" && a == code {
					ok = true
				}
			}
		}

		fits = &ok
	}

	c.JSON(http.StatusOK, gin.H{"languages": names, "height": info.Height, "fits": fits})
}

// siteAllowedLanguages are the allowed_languages the import checks for
// the site's media group: its library path's, else its import path's.
func siteAllowedLanguages(site *config.SiteConfig) []string {
	cfgp, _, err := sites.Group(site)
	if err != nil {
		return nil
	}

	for i := range cfgp.Data {
		if p := cfgp.Data[i].CfgPath; p != nil && len(p.AllowedLanguages) > 0 {
			return p.AllowedLanguages
		}
	}

	for i := range cfgp.DataImport {
		if p := cfgp.DataImport[i].CfgPath; p != nil && len(p.AllowedLanguages) > 0 {
			return p.AllowedLanguages
		}
	}

	return nil
}

// siteInfoJS fills each result's .site-info placeholder with its height
// and audio languages, three results at a time (each takes yt-dlp a few
// seconds); a newer search stops the older one's.
const siteInfoJS = `
function siteInfoLoad(root, list, site, group) {
	var gen = root.siGen = (root.siGen || 0) + 1, queue = [], active = 0;
	var tr = function (s) { return typeof _t === 'function' ? _t(s) : s; };
	var esc = function (s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; };
	list.forEach(function (r, i) { if (r.url) { queue.push(i); } });
	var next = function () {
		while (active < 3 && queue.length) {
			(function (i) {
				active++;
				var el = root.querySelector('.site-info[data-i="' + i + '"]');
				fetch('/admin/sites/info?site=' + encodeURIComponent(site) + '&group=' + encodeURIComponent(group || '') + '&url=' + encodeURIComponent(list[i].url), { credentials: 'same-origin' })
					.then(function (r) { return r.ok ? r.json() : null; })
					.catch(function () { return null; })
					.then(function (j) {
						if (root.siGen !== gen || !el) { return; }
						if (!j) { el.innerHTML = ''; return; }
						var h = j.height ? '<span class="badge bg-body-secondary text-body border me-1">' + j.height + 'p</span>' : '';
						if (j.languages && j.languages.length) {
							var warn = j.fits === false;
							h += '<span class="badge ' + (warn ? 'text-bg-warning' : 'bg-body-secondary text-body border') + '" title="' +
								esc(warn ? tr('Not a language of the media group') : tr('Audio language')) + '"><i class="fa-solid fa-volume-high me-1"></i>' +
								esc(j.languages.join(', ')) + '</span>';
						} else {
							h += '<span class="badge bg-body-secondary text-muted border">' + esc(tr('language unknown')) + '</span>';
						}
						el.innerHTML = h;
					})
					.then(function () { active--; if (root.siGen === gen) { next(); } });
			})(queue.shift());
		}
	};
	next();
}
function siteInfoSlot(r, i) {
	return r.url ? ' <span class="site-info ms-1" data-i="' + i + '"><span class="spinner-border spinner-border-sm text-muted" style="width:.7rem;height:.7rem" role="status"></span></span>' : '';
}
`

// HandleExternalSitesDownload downloads a result in a job and imports it
// (/admin/sites/download: site, result as JSON; from the Library also
// group, a media group of the site's type to download into instead of the
// site's, and name, the entry's file name).
func HandleExternalSitesDownload(c *gin.Context) {
	s := sites.Find(c.PostForm("site"))
	if s == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown site"})

		return
	}

	var r sites.Result

	if err := json.Unmarshal(
		[]byte(c.PostForm("result")),
		&r,
	); err != nil ||
		(r.URL == "" && r.Title == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no result sent"})

		return
	}

	if r.URL != "" && !strings.HasPrefix(r.URL, "https://") &&
		!strings.HasPrefix(r.URL, "http://") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only http(s) addresses"})

		return
	}

	site := *s
	if g := strings.TrimSpace(c.PostForm("group")); g != "" {
		site.MediaGroup = g
	}

	r.Name = strings.TrimSpace(c.PostForm("name"))

	cfgp, _, err := sites.Group(&site)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	prefix := cfgp.NamePrefix
	name := logger.JoinStrings("Download ", site.Name, ": ", r.Title)

	title := r.Title
	if r.Artist != "" {
		title = logger.JoinStrings(r.Artist, " - ", r.Title)
	}

	user := accName(accessOf(c))

	id, err := database.ExecNid(
		"insert into site_downloads (created_at, site, media_type, media_group, title, url, uploader, username) values (datetime('now','localtime'), ?, ?, ?, ?, ?, ?, ?)",
		&site.Name,
		&site.MediaType,
		&site.MediaGroup,
		&title,
		&r.URL,
		&r.By,
		&user,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	sites.Track(id, name)

	if err := worker.Dispatch(name, func(key uint32, ctx context.Context) error {
		return siteDownloadJob(ctx, key, id, &site, &r, prefix)
	}, worker.QueueData); err != nil {
		sites.Untrack(id)
		database.ExecN("delete from site_downloads where id = ?", &id)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"job": name, "group": prefix})
}
