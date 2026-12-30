package api

import (
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Library's search of External Sites ([[sites]], yt-dlp) for a missing
// entry: admins search the sites of its media type with the entry's title
// and download a result into the entry's media group, named after it.

// libSiteTypes is the [[sites]] media type of a Library kind.
var libSiteTypes = map[string]string{
	"movie":     "movie",
	"series":    "series",
	"album":     "music",
	"audiobook": "audiobook",
}

// libSiteSearch is what the button hands to libSiteSearch() in the page.
type libSiteSearch struct {
	Sites []string `json:"sites"`
	Q     string   `json:"q"`
	Group string   `json:"group"`
	Name  string   `json:"name"`
	// Length is the entry's runtime in seconds: shorter results are
	// listed last.
	Length int64 `json:"length,omitempty"`
}

// libSiteNames are the sites of the kind's media type.
func libSiteNames(k *libKind) []string {
	typ := libSiteTypes[k.Type]
	if typ == "" {
		return nil
	}

	items := config.GetSettingsSiteAll()

	var names []string

	for i := range items {
		if items[i].MediaType == typ {
			names = append(names, items[i].Name)
		}
	}

	return names
}

// libSiteGroup is the media group (name without its prefix) whose list
// holds the entry; "" when none does.
func libSiteGroup(k *libKind, list *string) string {
	group := ""

	config.RangeSettingsMedia(func(name string, media *config.MediaTypeConfig) error {
		if group != "" || !strings.HasPrefix(name, k.Prefix) {
			return nil
		}

		for i := range media.Lists {
			if strings.EqualFold(media.Lists[i].Name, *list) {
				group = strings.TrimPrefix(name, k.Prefix)

				return nil
			}
		}

		return nil
	})

	return group
}

// libSiteQuery is the search text and the download name of an entry:
// "Title (Year)" for movies, "Artist - Album" and "Author - Title" for
// music and audiobooks; series get their name and no file name (the
// episodes have their own button).
func libSiteQuery(k *libKind, it *libItem) (q, name string) {
	switch k.Type {
	case "movie":
		if it.Year > 0 {
			y := strconv.Itoa(it.Year)

			return logger.JoinStrings(it.Title, " ", y), logger.JoinStrings(it.Title, " (", y, ")")
		}

		return it.Title, it.Title

	case "album", "audiobook":
		if it.Sub != "" {
			return logger.JoinStrings(
					it.Sub,
					" ",
					it.Title,
				), logger.JoinStrings(
					it.Sub,
					" - ",
					it.Title,
				)
		}

		return it.Title, it.Title
	}

	return it.Title, ""
}

// libSiteTarget is the sites and the media group of the entry's search
// (nil: no button: not an admin, no site of its type or no group).
func libSiteTarget(k *libKind, it *libItem) *libSiteSearch {
	if !it.Admin {
		return nil
	}

	names := libSiteNames(k)
	if len(names) == 0 {
		return nil
	}

	group := libSiteGroup(k, &it.Listname)
	if group == "" {
		return nil
	}

	return &libSiteSearch{Sites: names, Group: group}
}

// libSiteButton opens the External Sites search of target for q; length:
// the entry's runtime in seconds (0: unknown); small: the episode list's
// icon button.
func libSiteButton(
	target *libSiteSearch,
	q, name string,
	length int64,
	small bool,
) gomponents.Node {
	if target == nil {
		return nil
	}

	arg := string(
		jsonValue(
			libSiteSearch{
				Sites:  target.Sites,
				Q:      q,
				Group:  target.Group,
				Name:   name,
				Length: length,
			},
		),
	)
	label := t("Search external sites (yt-dlp)")

	if small {
		return html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-outline-secondary py-0 me-1"),
			html.Title(label),
			gomponents.Attr("aria-label", label),
			gomponents.Attr("onclick", logger.JoinStrings("libSiteSearch(", arg, ")")),
			html.I(html.Class("fa-solid fa-globe")),
		)
	}

	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-primary"),
		html.Title(label),
		gomponents.Attr("onclick", logger.JoinStrings("libSiteSearch(", arg, ")")),
		html.I(html.Class("fa-solid fa-globe me-1")),
		gomponents.Text(t("External sites")),
	)
}

// libSitesJS is the search dialog: site, search text, results with a
// download button each (the admin's External Sites routes).
const libSitesJS = `
function libSiteSearch(o) {
	var old = document.getElementById('libSiteBox');
	if (old) { old.remove(); }
	var esc = function (s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; };
	var dur = function (s) { if (!s) { return ''; } var h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = ('0' + (s % 60)).slice(-2); return h ? h + ':' + ('0' + m).slice(-2) + ':' + x : m + ':' + x; };
	var wrap = document.createElement('div');
	wrap.id = 'libSiteBox';
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center';
	wrap.style.zIndex = 2100; wrap.style.background = 'rgba(0,0,0,.55)';
	var box = document.createElement('div');
	box.className = 'card shadow-lg';
	box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.setAttribute('aria-labelledby', 'libSiteTitle');
	box.style.width = 'min(44rem, 94vw)'; box.style.maxHeight = '88vh';
	box.innerHTML = '<div class="card-header d-flex align-items-center">' +
		'<h6 class="mb-0 flex-grow-1" id="libSiteTitle"><i class="fa-solid fa-globe me-2"></i>' + _t('Search external sites (yt-dlp)') + '</h6>' +
		'<button type="button" class="btn-close lib-site-close" aria-label="' + _t('Close') + '"></button></div>' +
		'<div class="card-body d-flex flex-column" style="min-height:0">' +
		'<form class="d-flex gap-2 mb-2 lib-site-form"><select class="form-select form-select-sm w-auto lib-site-site" aria-label="' + _t('Site') + '">' +
		o.sites.map(function (s) { return '<option>' + esc(s) + '</option>'; }).join('') + '</select>' +
		'<input type="search" class="form-control form-control-sm lib-site-q" required aria-label="' + _t('Search') + '">' +
		'<button type="submit" class="btn btn-sm btn-primary text-nowrap lib-site-go"><i class="fa-solid fa-magnifying-glass me-1"></i>' + _t('Search') + '</button></form>' +
		'<div class="small text-muted mb-2">' + esc(o.name ? _tf('Downloads go to the media group %s as "%s" and are imported from there.', o.group, o.name) : _tf('Downloads go to the media group %s and are imported from there.', o.group)) + '</div>' +
		'<div class="lib-site-results overflow-auto" style="min-height:0"></div></div>';
	wrap.appendChild(box);
	document.body.appendChild(wrap);
	var close = function () { wrap.remove(); document.removeEventListener('keydown', onKey, true); };
	var onKey = function (e) { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
	document.addEventListener('keydown', onKey, true);
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	box.querySelector('.lib-site-close').addEventListener('click', close);
	var site = box.querySelector('.lib-site-site'), q = box.querySelector('.lib-site-q'), out = box.querySelector('.lib-site-results'), go = box.querySelector('.lib-site-go');
	var last = [];
	q.value = o.q;
	var json = function (r) { return r.json().catch(function () { return {}; }).then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); };
	var search = function () {
		var text = q.value.trim();
		if (!text) { return; }
		go.disabled = true;
		out.innerHTML = '<div class="text-muted"><span class="spinner-border spinner-border-sm me-2"></span>' + _t('Searching…') + '</div>';
		fetch('/admin/sites/search?site=' + encodeURIComponent(site.value) + '&q=' + encodeURIComponent(text) + '&length=' + (o.length || 0), { credentials: 'same-origin' })
			.then(json)
			.then(function (j) {
				last = j.results || [];
				if (!last.length) { out.innerHTML = '<p class="text-muted mb-0">' + _t('Nothing found.') + '</p>'; return; }
				out.innerHTML = '<div class="list-group">' + last.map(function (r, i) {
					var title = r.url ? '<a href="' + esc(r.url) + '" target="_blank" rel="noopener noreferrer">' + esc(r.title) + '</a>' : esc(r.title);
					var sub = [r.by, r.album, r.year || '', dur(r.duration)].filter(Boolean).map(esc).join(' · ') +
						(r.short ? ' <span class="badge text-bg-secondary ms-1">' + _t('too short') + '</span>' : '') + siteInfoSlot(r, i);
					return '<div class="list-group-item d-flex gap-3 align-items-center' + (r.short ? ' opacity-75' : '') + '">' +
						(r.thumb ? '<img src="' + esc(r.thumb) + '" alt="" loading="lazy" referrerpolicy="no-referrer" class="flex-shrink-0" style="width:96px;height:54px;object-fit:cover;border-radius:.25rem">' :
							'<div style="width:96px;height:54px" class="bg-body-secondary rounded flex-shrink-0"></div>') +
						'<div class="flex-grow-1" style="min-width:0"><div class="fw-semibold text-truncate">' + title + '</div><div class="small text-muted">' + sub + '</div></div>' +
						'<button type="button" class="btn btn-sm btn-outline-primary text-nowrap flex-shrink-0 lib-site-dl" data-i="' + i + '"><i class="fa-solid fa-download me-1"></i>' + _t('Download') + '</button></div>';
				}).join('') + '</div>';
				siteInfoLoad(out, last, site.value, o.group);
			})
			.catch(function (e) { out.innerHTML = '<div class="alert alert-danger mb-0">' + esc(e.message) + '</div>'; })
			.then(function () { go.disabled = false; });
	};
	box.querySelector('.lib-site-form').addEventListener('submit', function (e) { e.preventDefault(); search(); });
	out.addEventListener('click', function (e) {
		var b = e.target.closest('.lib-site-dl');
		if (!b) { return; }
		var r = last[+b.dataset.i];
		// A catalog track keeps the catalog's names (artist/album/track).
		var body = new URLSearchParams({ site: site.value, result: JSON.stringify(r), group: o.group, name: r.url ? o.name : '' });
		b.disabled = true;
		fetch('/admin/sites/download', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': libCsrf }, body: body })
			.then(json)
			.then(function (j) {
				b.innerHTML = '<i class="fa-solid fa-check me-1"></i>' + _t('Queued');
				libNotify('success', _tf('Downloading in the background, then importing into %s.', j.group));
			})
			.catch(function (e) { b.disabled = false; libNotify('error', e.message); });
	});
	q.focus();
	search();
}
`
