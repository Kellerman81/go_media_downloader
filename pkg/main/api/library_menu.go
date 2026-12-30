package api

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The menu of a Library entry (right click, long press or the "⋮" of a
// card): play, watched state, playlist, download, share, report and, for
// admins, search, refresh and delete. HandleLibraryEntryMenu tells the menu
// what the entry offers to the account; the actions use the endpoints of the
// detail dialog.

// libMenuFile is a playable file of an entry, in play order.
type libMenuFile struct {
	Kind  string `json:"kind"`
	ID    uint   `json:"id"`
	Label string `json:"label"`
}

// libMenuMaxFiles caps the files an entry plays from the menu.
const libMenuMaxFiles = 2000

// HandleLibraryEntryMenu answers what an entry's menu offers
// (/library/entry-menu?type=&id=).
func HandleLibraryEntryMenu(c *gin.Context) {
	acc := accessOf(c)
	k := libKindByType(c.Query("type"))
	id, err := strconv.ParseUint(c.Query("id"), 10, 64)

	if k == nil || err != nil || !acc.allowsEntry(k, &id) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	type fileRow struct {
		ID       uint   `db:"id"`
		Location string `db:"location"`
	}

	rows := database.StructscanT[fileRow](
		false,
		16,
		logger.JoinStrings(
			"SELECT id, location FROM ",
			k.Files,
			" WHERE ",
			k.FilesFK,
			" = ? AND location != '' ORDER BY ",
			libFileOrder[k.Type],
			" LIMIT ",
			strconv.Itoa(
				libMenuMaxFiles,
			),
		),
		&id,
	)

	out := gin.H{"files": len(rows)}
	if groupDisables(k, &id, groupFileDelete) {
		out["files"] = 0 // no "Delete with the files"
	}

	playKind := libPlayKinds[k.Type]
	if playKind != "" && len(rows) > 0 {
		files := make([]libMenuFile, 0, len(rows))
		for rowIndex2 := range rows {
			r := rows[rowIndex2]

			files = append(
				files,
				libMenuFile{Kind: playKind, ID: r.ID, Label: filepath.Base(r.Location)},
			)
		}

		out["play"] = files
	}

	// Watched: every file watched by the account.
	if kind := watchKinds[k.Type]; kind != "" && len(rows) > 0 {
		user := accName(acc)
		watched := database.Getdatarow[int](
			false,
			logger.JoinStrings(
				"SELECT COUNT(*) FROM ",
				k.Files,
				" f WHERE f.",
				k.FilesFK,
				" = ? AND f.location != '' AND EXISTS ",
				"(SELECT 1 FROM play_history h WHERE h.username = ? AND h.kind = ? AND h.file_id = f.id AND h.completion >= ?)",
			),
			&id,
			&user,
			&kind,
			database.Watched,
		)

		out["watched"] = watched >= len(rows)
		out["canWatch"] = true
	}

	if len(rows) > 0 && acc.mayDownload(k, &id) {
		switch {
		case len(rows) == 1:
			out["download"] = logger.JoinStrings(
				"/library/download/",
				k.Type,
				"/",
				strconv.FormatUint(
					uint64(rows[0].ID),
					10,
				),
			)

		case k.is(numbered):
			out["download"] = logger.JoinStrings(
				"/library/download-entry/",
				k.Type,
				"/",
				strconv.FormatUint(
					id,
					10,
				),
			)
		}
	}

	// A report names one file: a single file's, or the first of an album or
	// audiobook (series: their episodes, in the details).
	if acc.CanReport() && len(rows) > 0 && !k.is(episodic) {
		out["report"] = gin.H{"id": rows[0].ID, "label": filepath.Base(rows[0].Location)}
	}

	canShare := len(rows) > 0 && acc.mayShare(k, &id)

	out["canShare"] = canShare

	if canShare {
		choices := make([]shareFileChoice, 0, len(rows))
		for rowIndex := range rows {
			row := rows[rowIndex]

			choices = append(choices, shareChoice(k, row.ID, row.Location))
		}

		out["shareFiles"] = choices
	}

	out["admin"] = acc.Admin()
	if acc.Admin() {
		if _, ok := coverSources[k.Type]; ok {
			out["coverId"] = database.Getdatarow[uint](
				false,
				logger.JoinStrings("SELECT d.id FROM ", k.From, " WHERE e.id = ?"),
				&id,
			)
		}
	}

	c.JSON(http.StatusOK, out)
}

// libSetMaxEntries caps the entries of an artist or collection the menu
// marks or adds to a playlist.
const libSetMaxEntries = 2000

// libSetEntries returns the entries of an artist or a collection (set:
// artist|collection, id) in group as acc sees them, sorted by order.
func libSetEntries(
	c *gin.Context,
	acc *userAccess,
	group, set, id, order string,
) (*libGroup, []uint, bool) {
	v := url.Values{"group": {group}, "filter": {"all"}}

	switch set {
	case "artist":
		v.Set("artist", id)
	case "collection":
		v.Set("coll", id)
	default:
		return nil, nil, false
	}

	q := libQueryOf(v, acc, requestLanguage(c))

	g := libGroupByName(q.Group)
	if q.Group == "" || g == nil || (q.Artist == "" && q.Coll == 0) {
		return nil, nil, false
	}

	where, args := libWhere(g, q)

	return g, database.GetrowsN[uint](
		false,
		64,
		logger.JoinStrings(
			"SELECT id FROM (SELECT ",
			g.Kind.Select,
			" FROM ",
			g.Kind.From,
			") e WHERE ",
			where,
			" ORDER BY ",
			order,
			" LIMIT ",
			strconv.Itoa(
				libSetMaxEntries,
			),
		),
		args...), true
}

// HandleLibrarySetMenu answers what the menu of an artist or a collection
// offers (/library/set-menu?group=&set=artist|collection&id=): its
// entries in the group as the account sees them, and whether all their
// files are watched (heard).
func HandleLibrarySetMenu(c *gin.Context) {
	acc := accessOf(c)

	g, entries, ok := libSetEntries(c, acc, c.Query("group"), c.Query("set"), c.Query("id"), "id")
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	k := g.Kind
	out := gin.H{
		"type": k.Type, "entries": entries, "playable": libPlayKinds[k.Type] != "",
		"canShare": len(entries) > 0 && acc.CanShare() && acc.CanDownload() && k.Type == "movie" &&
			!groupNameDisables(g.Name, groupShare) && !groupNameDisables(g.Name, groupDownload),
	}

	if kind := watchKinds[k.Type]; kind != "" && len(entries) > 0 {
		in := logger.JoinStrings("?", strings.Repeat(", ?", len(entries)-1))
		fargs := make([]any, 0, len(entries)+3)

		for entryIndex := range entries {
			fargs = append(fargs, entries[entryIndex])
		}

		total := database.Getdatarow[int](
			false,
			logger.JoinStrings(
				"SELECT COUNT(*) FROM ",
				k.Files,
				" WHERE location != '' AND ",
				k.FilesFK,
				" IN (",
				in,
				")",
			),
			fargs...)

		user := accName(acc)

		fargs = append(fargs, user, kind, database.Watched)

		watched := database.Getdatarow[int](
			false,
			logger.JoinStrings(
				"SELECT COUNT(*) FROM ",
				k.Files,
				" f WHERE f.location != '' AND f.",
				k.FilesFK,
				" IN (",
				in,
				") AND EXISTS ",
				"(SELECT 1 FROM play_history h WHERE h.username = ? AND h.kind = ? AND h.file_id = f.id AND h.completion >= ?)",
			),
			fargs...)

		out["canWatch"] = total > 0
		out["watched"] = total > 0 && watched >= total
	}

	c.JSON(http.StatusOK, out)
}

// libMoreButton is a card's "⋮", which opens its menu.
func libMoreButton() gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("lib-more"),
		html.Title(t("More")),
		gomponents.Attr("aria-label", t("More")),
		gomponents.Attr("aria-haspopup", "menu"),
		gomponents.Attr("onclick", "libMenuButton(this, event)"),
		html.I(html.Class("fa-solid fa-ellipsis-vertical")),
	)
}

// libMenuCSS styles the entry menu and the "⋮" of the cards.
const libMenuCSS = `
.lib-more{position:absolute;right:.3rem;bottom:.3rem;width:1.9rem;height:1.9rem;border:0;border-radius:50%;background:rgba(0,0,0,.6);color:#fff;
 display:flex;align-items:center;justify-content:center;opacity:0;transition:opacity .15s;z-index:2}
.lib-card:hover .lib-more,.lib-more:focus-visible{opacity:1}
@media (hover:none){.lib-more{opacity:.85}}
.lib-menu{position:fixed;z-index:2000;min-width:15rem;max-width:20rem;max-height:80vh;overflow-y:auto}
.lib-menu .dropdown-item i{width:1.25rem}
`

// libMenuJS opens the entry menu on a right click (a long press on phones)
// on an entry, or from a card's "⋮".
const libMenuJS = `
var libMenuEl = null;

function libMenuClose() { if (libMenuEl) { libMenuEl.remove(); libMenuEl = null; } }

function libMenuPlace(m, x, y) {
	var w = m.offsetWidth, h = m.offsetHeight;
	m.style.left = Math.max(4, Math.min(x, window.innerWidth - w - 4)) + 'px';
	m.style.top = Math.max(4, Math.min(y, window.innerHeight - h - 4)) + 'px';
}

// libMenuOpen shows the menu of an entry (el: its card or row) at x, y; an
// artist or collection card (data-lib-set) gets theirs.
function libMenuOpen(el, x, y) {
	libMenuClose();
	if (el.dataset.libSet) { libSetMenuOpen(el, x, y); return; }
	var type = el.dataset.libType, id = el.dataset.libId, title = el.dataset.libTitle || '';
	var esc = function (t) { var d = document.createElement('div'); d.textContent = t == null ? '' : String(t); return d.innerHTML; };
	var m = document.createElement('div');
	m.className = 'dropdown-menu show shadow lib-menu';
	m.setAttribute('role', 'menu');
	m.innerHTML = '<h6 class="dropdown-header text-truncate">' + esc(title) + '</h6>' +
		'<span class="dropdown-item-text"><span class="spinner-border spinner-border-sm text-secondary"></span></span>';
	document.body.appendChild(m);
	libMenuEl = m;
	libMenuPlace(m, x, y);
	fetch('/library/entry-menu?' + new URLSearchParams({ type: type, id: id }), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (libMenuEl !== m) { return; }
			m.innerHTML = '<h6 class="dropdown-header text-truncate">' + esc(title) + '</h6>';
			var add = function (icon, label, fn, cls) {
				var b = document.createElement('button');
				b.type = 'button';
				b.className = 'dropdown-item ' + (cls || '');
				b.setAttribute('role', 'menuitem');
				b.innerHTML = '<i class="fa-solid ' + icon + ' me-2"></i>' + esc(label);
				b.addEventListener('click', function (e) { e.stopPropagation(); if (fn(b) !== false) { libMenuClose(); } });
				m.appendChild(b);
			};
			var divider = function () { var hr = document.createElement('hr'); hr.className = 'dropdown-divider'; m.appendChild(hr); };
			if (d.play && d.play.length) {
				add('fa-play', _t('Play'), function () {
					lpPlayList(d.play.map(function (f) { return { kind: f.kind, id: String(f.id), label: f.label }; }), 0, title, '');
				});
				libQueueItems(add, function (how) {
					lpEnqueue(how, d.play.map(function (f) { return { kind: f.kind, id: String(f.id), label: f.label }; }), title, '');
				});
				// A series' episodes or an album's tracks in random order.
				if ((type === 'series' || type === 'album') && d.play.length > 1) {
					add('fa-shuffle', _t('Play random'), function () {
						lpPlayList(libShuffle(d.play.map(function (f) { return { kind: f.kind, id: String(f.id), label: f.label }; })), 0, title, '');
					});
				}
			}
			add('fa-circle-info', _t('Details'), function () { openLibraryItem(type, +id); });
			if (d.canWatch) {
				add(d.watched ? 'fa-eye-slash' : 'fa-eye', libWatchLabel(type, d.watched ? 'unmark' : 'mark'), function () {
					var f = new URLSearchParams({ type: type, id: id, watched: d.watched ? '0' : '1', csrf_token: libCsrf });
					fetch('/library/watched-entry', { method: 'POST', credentials: 'same-origin', body: f, headers: { 'X-CSRF-Token': libCsrf } })
						.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } libReloadGrid(); })
						.catch(function (e) { libNotify('error', e.message); });
				});
			}
			if (d.play && d.play.length) {
				add('fa-list-ul', _t('Add to playlist') + ' …', function () {
					// The menu becomes the list of playlists.
					m.innerHTML = '';
					var ul = document.createElement('ul');
					ul.className = 'list-unstyled mb-0 lib-pl-menu';
					ul.dataset.plItems = JSON.stringify([{ kind: type, entry: +id }]);
					ul.addEventListener('click', function (e) { if (e.target.closest('.dropdown-item')) { setTimeout(libMenuClose, 0); } });
					m.appendChild(ul);
					libPlaylistFill(ul);
					return false;
				});
			}
			if (d.download || d.canShare || d.report) { divider(); }
			if (d.download) { add('fa-download', _t('Download'), function () { location.href = d.download; }); }
			if (d.canShare) { add('fa-share-nodes', _t('Share') + ' …', function () { libShare(type, +id, title, d.shareFiles); }); }
			if (d.report) { add('fa-flag', _t('Report a wrong file') + ' …', function () { libReport(type, d.report.id, d.report.label); }); }
			if (d.admin) {
				divider();
				if (el.dataset.libSearch) { add('fa-magnifying-glass', _t('Search and download'), function () { libAction('search', el.dataset.libSearch); }); }
				if (el.dataset.libRefresh) { add('fa-rotate', _t('Refresh the metadata'), function () { libAction('refresh', el.dataset.libRefresh); }); }
				if (d.coverId) { add('fa-image', _t('Change the cover') + ' …', function () { libCoverChoose(type, d.coverId, title); }); }
				add('fa-trash', _t('Delete'), function () { libDelete(type, id, false, false); }, 'text-danger');
				if (d.files) { add('fa-trash-can', _t('Delete with the files'), function () { libDelete(type, id, true, false); }, 'text-danger'); }
			}
			libMenuPlace(m, x, y);
		})
		.catch(function (e) { libMenuClose(); libNotify('error', e.message); });
}

// libSetMenuOpen shows the menu of an artist or a collection: its albums or
// movies, play or shuffle them, mark them, add them to a playlist.
function libSetMenuOpen(el, x, y) {
	var set = el.dataset.libSet, id = el.dataset.libSetId, title = el.dataset.libTitle || '';
	var group = (document.querySelector('#libForm [name="group"]') || {}).value || '';
	var esc = function (t) { var d = document.createElement('div'); d.textContent = t == null ? '' : String(t); return d.innerHTML; };
	var m = document.createElement('div');
	m.className = 'dropdown-menu show shadow lib-menu';
	m.setAttribute('role', 'menu');
	m.innerHTML = '<h6 class="dropdown-header text-truncate">' + esc(title) + '</h6>' +
		'<span class="dropdown-item-text"><span class="spinner-border spinner-border-sm text-secondary"></span></span>';
	document.body.appendChild(m);
	libMenuEl = m;
	libMenuPlace(m, x, y);
	var filter = set === 'artist' ? { artist: id } : { coll: id };
	fetch('/library/set-menu?' + new URLSearchParams({ group: group, set: set, id: id }), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (libMenuEl !== m) { return; }
			m.innerHTML = '<h6 class="dropdown-header text-truncate">' + esc(title) + '</h6>';
			var add = function (icon, label, fn) {
				var b = document.createElement('button');
				b.type = 'button';
				b.className = 'dropdown-item';
				b.setAttribute('role', 'menuitem');
				b.innerHTML = '<i class="fa-solid ' + icon + ' me-2"></i>' + esc(label);
				b.addEventListener('click', function (e) { e.stopPropagation(); if (fn() !== false) { libMenuClose(); } });
				m.appendChild(b);
			};
			add(set === 'artist' ? 'fa-compact-disc' : 'fa-film', set === 'artist' ? _t('Show the albums') : _t('Show the movies'), function () {
				if (set === 'artist') { libShowArtist(id); } else { libShowCollection(+id); }
			});
			if (d.playable && d.entries.length) {
				add('fa-play', _t('Play'), function () { libPlaySet(group, filter, false); });
				libQueueItems(add, function (how) { libPlaySet(group, filter, false, how); });
				add('fa-shuffle', _t('Play random'), function () { libPlaySet(group, filter, true); });
			}
			if (d.canWatch) {
				add(d.watched ? 'fa-eye-slash' : 'fa-eye', libWatchLabel(d.type, d.watched ? 'unmark' : 'mark'), function () {
					var i = 0, failed = 0;
					(function next() {
						if (i >= d.entries.length) {
							if (failed) { libNotify('error', _tf('%d failed', failed)); }
							libReloadGrid();
							return;
						}
						var f = new URLSearchParams({ type: d.type, id: String(d.entries[i++]), watched: d.watched ? '0' : '1', csrf_token: libCsrf });
						fetch('/library/watched-entry', { method: 'POST', credentials: 'same-origin', body: f, headers: { 'X-CSRF-Token': libCsrf } })
							.then(function (r) { if (!r.ok) { failed++; } }, function () { failed++; }).then(next);
					})();
				});
			}
			if (d.playable && d.entries.length) {
				add('fa-list-ul', _t('Add to playlist') + ' …', function () {
					m.innerHTML = '';
					var ul = document.createElement('ul');
					ul.className = 'list-unstyled mb-0 lib-pl-menu';
					ul.dataset.plItems = JSON.stringify(d.entries.map(function (e) { return { kind: d.type, entry: e }; }));
					ul.addEventListener('click', function (e) { if (e.target.closest('.dropdown-item')) { setTimeout(libMenuClose, 0); } });
					m.appendChild(ul);
					libPlaylistFill(ul);
					return false;
				});
			}
			if (d.canShare && set === 'collection') {
				var hr = document.createElement('hr'); hr.className = 'dropdown-divider'; m.appendChild(hr);
				add('fa-share-nodes', _t('Share') + ' …', function () {
					libShare(d.type, 0, title, [], { collection: +id, group: group, playable: d.playable });
				});
			}
			libMenuPlace(m, x, y);
		})
		.catch(function (e) { libMenuClose(); libNotify('error', e.message); });
}

// libPlaySet plays an artist's albums or a collection's movies (filter:
// artist or coll), in order or shuffled; how: see lpPlayOr.
function libPlaySet(group, filter, shuffle, how) {
	var params = new URLSearchParams({ group: group, filter: 'all', sort: 'year' });
	Object.keys(filter).forEach(function (k) { params.set(k, filter[k]); });
	if (shuffle) { params.set('shuffle', '1'); }
	fetch('/library/playall?' + params.toString(), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (!d.list || !d.list.length) { throw new Error(_t('nothing to play')); }
			lpPlayOr(how, d.list.map(function (x) { return { kind: x.kind, id: String(x.id), label: x.label }; }), d.entry, '');
		})
		.catch(function (e) { libNotify('error', _t('Can\'t play: ') + e.message); });
}

// libQueueItems adds "Play next" and "Add to the current playlist" to a menu.
function libQueueItems(add, queue) {
	add('fa-forward', _t('Play next'), function () { queue('next'); });
	add('fa-indent', _t('Add to the current playlist'), function () { queue('end'); });
	add('fa-clock', _t('Play at a time …'), function () { queue('at'); });
}

// libQueueMenu opens them below a play button's arrow; queue is called with
// 'next', 'end' or 'at'.
function libQueueMenu(btn, queue) {
	libMenuClose();
	var m = document.createElement('div');
	m.className = 'dropdown-menu show shadow lib-menu';
	m.setAttribute('role', 'menu');
	libQueueItems(function (icon, label, fn) {
		var b = document.createElement('button');
		b.type = 'button';
		b.className = 'dropdown-item';
		b.setAttribute('role', 'menuitem');
		b.innerHTML = '<i class="fa-solid ' + icon + ' me-2"></i>';
		b.appendChild(document.createTextNode(label));
		b.addEventListener('click', function (e) { e.stopPropagation(); libMenuClose(); btn.focus(); fn(); });
		m.appendChild(b);
	}, queue);
	// Inside the dialog, which keeps the keyboard focus in itself.
	(btn.closest('.modal') || document.body).appendChild(m);
	libMenuEl = m;
	var r = btn.getBoundingClientRect();
	libMenuPlace(m, r.left, r.bottom + 4);
	m.querySelector('button').focus({ preventScroll: true });
}

// libQueueRow is the arrow of a file's play button, libQueueEntry the one of
// the whole entry (list), from where Play starts.
function libQueueRow(btn) {
	var play = btn.parentElement.querySelector('[data-play-id]');
	libQueueMenu(btn, function (how) { libQueueButtons(how, [play]); });
}

function libQueueEntry(btn, list) {
	libQueueMenu(btn, function (how) {
		var btns = libPlayButtons(list);
		if (btns.length) { libQueueButtons(how, btns.slice(libPlayStart(btns))); }
	});
}

function libQueueButtons(how, btns) {
	var modal = btns[0].closest('#libModal'), cover = modal && modal.querySelector('.lib-detail-cover');
	lpEnqueue(how, libRowPlays(btns), modal ? document.getElementById('libModalTitle').textContent : '', cover ? cover.getAttribute('src') : '');
}

// libMenuButton opens the menu from a card's "⋮", below it.
function libMenuButton(btn, e) {
	e.stopPropagation();
	e.preventDefault();
	var r = btn.getBoundingClientRect();
	libMenuOpen(btn.closest('[data-lib-id], [data-lib-set]'), r.left, r.bottom + 4);
}

document.addEventListener('contextmenu', function (e) {
	var el = e.target.closest && e.target.closest('[data-lib-id][data-lib-type], [data-lib-set]');
	if (!el || libSel.on) { return; }
	e.preventDefault();
	libMenuOpen(el, e.clientX, e.clientY);
});
document.addEventListener('click', function (e) { if (libMenuEl && !libMenuEl.contains(e.target)) { libMenuClose(); } }, true);
document.addEventListener('keydown', function (e) { if (e.key === 'Escape') { libMenuClose(); } });
window.addEventListener('resize', libMenuClose);
window.addEventListener('scroll', function (e) { if (libMenuEl && !libMenuEl.contains(e.target)) { libMenuClose(); } }, true);
`
