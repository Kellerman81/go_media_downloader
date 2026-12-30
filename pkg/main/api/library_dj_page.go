package api

import (
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The dialog of the DJ playlists (library_dj.go) in the Library.

// djSimilarButton opens the songs that sound like a track.
func djSimilarButton(file uint, title string) gomponents.Node {
	if !config.GetSettingsGeneral().MusicAnalysis {
		return nil
	}

	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-info py-0 me-1"),
		html.Title(t("Similar songs")),
		gomponents.Attr("aria-label", t("Similar songs")),
		gomponents.Attr("onclick", logger.JoinStrings(
			"libDJSimilar(", strconv.FormatUint(uint64(file), 10), ", ", jsString(title), ")",
		)),
		html.I(html.Class("fa-solid fa-wave-square")),
	)
}

// renderDJModal is the dialog of a DJ playlist; djJS fills it.
func renderDJModal() gomponents.Node {
	return html.Div(html.Class("modal fade"), html.ID("libDJModal"), html.TabIndex("-1"),
		gomponents.Attr("aria-labelledby", "libDJTitle"), html.Data("bs-focus", "false"),
		html.Div(html.Class("modal-dialog modal-xl modal-dialog-scrollable modal-fullscreen-lg-down"),
			html.Div(html.Class("modal-content"),
				html.Div(html.Class("modal-header"),
					html.H5(html.Class("modal-title"), html.ID("libDJTitle"),
						html.I(html.Class("fa-solid fa-headphones me-2 text-info")), html.Span()),
					html.Button(
						html.Type("button"),
						html.Class("btn-close"),
						gomponents.Attr("data-bs-dismiss", "modal"),
						gomponents.Attr("aria-label", t("Close")),
					),
				),
				html.Div(html.Class("modal-body"), html.ID("libDJBody")))))
}

const djCSS = `
.dj-styles{display:grid;grid-template-columns:repeat(auto-fill,minmax(15rem,1fr));gap:.25rem 1rem}
.dj-genres{display:flex;flex-wrap:wrap;gap:.25rem}
.dj-mix td{vertical-align:middle}
`

// djJS drives the dialog. The rules are kept in the account's settings
// (lib-dj-playlists), as the saved views are.
const djJS = `
var libDJ = { info: null, list: null, saved: null, songs: [] };

function libDJLists() {
	try { return JSON.parse(lpStore('lib-dj-playlists') || '[]') || []; } catch (e) { return []; }
}

function libDJStore(lists) {
	lists.sort(function (a, b) { return a.name.localeCompare(b.name); });
	lpStore('lib-dj-playlists', JSON.stringify(lists));
}

function libDJLoad(force) {
	if (libDJ.info && !force) { return Promise.resolve(libDJ.info); }
	return fetch('/library/dj/info', { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) { libDJ.info = d; return d; });
}

function libDJEsc(t) { var d = document.createElement('div'); d.textContent = t; return d.innerHTML.replace(/"/g, '&quot;'); }

// libDJMenu adds the DJ playlists to the toolbar's playlists menu.
function libDJMenu(menu, info, add) {
	var own = libDJLists();
	if (!info.groups.length || (!info.enabled && !info.analysed && !info.admin && !own.length)) { return; }
	var li = document.createElement('li');
	li.innerHTML = '<hr class="dropdown-divider"><h6 class="dropdown-header">' + _t('DJ playlists') + '</h6>';
	menu.appendChild(li);
	own.forEach(function (l) {
		add('<i class="fa-solid fa-headphones me-2 text-muted"></i>' + libDJEsc(l.name), function () { libDJOpen(l, true); });
	});
	info.shared.forEach(function (l) {
		add('<i class="fa-solid fa-share-nodes me-2 text-muted"></i>' + libDJEsc(l.name) + ' <span class="small text-muted">' + libDJEsc(l.owner) + '</span>',
			function () { libDJOpen(l, true); });
	});
	add('<i class="fa-solid fa-plus me-2"></i>' + _t('New DJ playlist…'), function () {
		libDJOpen({ name: '', styles: ['flow'], count: 100 }, false);
	});
}

// Ready-made rules for a new playlist.
function libDJPresets() {
	return [
		{ name: _t('Party'), mood_from: 4, mood_to: 5, bpm_from: 100, bpm_to: 145, styles: ['flow'], course: 'wave' },
		{ name: _t('Dinner'), mood_from: 1, mood_to: 2, genres: ['jazz', 'soul', 'chill', 'pop'], styles: ['flow'], course: 'steady' },
		{ name: _t('Workout'), mood_from: 4, mood_to: 5, bpm_from: 120, bpm_to: 160, styles: ['beat'], course: 'up' },
		{ name: _t('Falling asleep'), mood_from: 1, mood_to: 2, bpm_to: 100, styles: ['sound'], course: 'down', count: 40 },
		{ name: _t('80s & 90s'), year_from: 1980, year_to: 1999, styles: ['flow', 'contrast'] },
		{ name: _t('Christmas'), genres: ['christmas'], styles: ['flow'] },
		{ name: _t('Through the decades'), genres: ['pop', 'rock'], styles: ['timeline'] }
	];
}

function libDJShow(title) {
	var modal = document.getElementById('libDJModal');
	modal.querySelector('#libDJTitle span').textContent = title;
	bootstrap.Modal.getOrCreateInstance(modal).show();
	return document.getElementById('libDJBody');
}

// libDJOpen shows a playlist: its mix, with the rules folded in when it is
// a saved one.
function libDJOpen(list, saved) {
	libDJ.list = JSON.parse(JSON.stringify(list));
	libDJ.saved = saved ? list.name : null;
	libDJ.songs = [];
	var body = libDJShow(saved ? list.name : _t('New DJ playlist'));
	body.innerHTML = '<div class="text-center p-4"><div class="spinner-border text-info" role="status"></div></div>';
	libDJLoad().then(function (info) {
		body.innerHTML = libDJForm(libDJ.list, info, saved);
		if (!saved) {
			body.querySelectorAll('[data-dj-preset]').forEach(function (b) {
				b.addEventListener('click', function () {
					var p = JSON.parse(JSON.stringify(libDJPresets()[+b.dataset.djPreset]));
					p.count = p.count || 100;
					libDJOpen(p, false);
				});
			});
		}
		body.querySelector('#djRules').addEventListener('change', libDJStyles);
		libDJStyles();
		if (saved) { libDJMix(); }
	}).catch(function (e) { body.textContent = e.message; });
}

function libDJForm(l, info, saved) {
	var has = function (list, v) { return (list || []).indexOf(v) >= 0; };
	var mine = !l.owner;
	var select = function (name, options, value) {
		return '<select class="form-select form-select-sm" name="' + name + '">' + options.map(function (o) {
			return '<option value="' + o.id + '"' + (String(o.id) === String(value) ? ' selected' : '') + '>' + libDJEsc(o.name) + '</option>';
		}).join('') + '</select>';
	};
	var number = function (name, hint, min, max) {
		return '<input type="number" class="form-control form-control-sm" name="' + name + '" min="' + min + '" max="' + max + '" value="' + (l[name] || '') + '" placeholder="' + hint + '" aria-label="' + hint + '">';
	};
	var field = function (cls, label, html) { return '<div class="' + cls + '"><label class="form-label small mb-1">' + label + '</label>' + html + '</div>'; };
	var moods = info.moods.map(function (m, i) { return { id: i + 1, name: m }; });
	var html = '';

	if (!info.enabled) {
		html += '<div class="alert alert-warning py-2">' + (info.admin ?
			_t('The music analysis is off: switch on Analyse Music (music_analysis) in the General settings.') : _t('The music analysis is off.')) + '</div>';
	} else if (info.analysed < info.songs) {
		html += '<p class="small text-muted mb-2">' + _tf('%s of %s songs are analysed so far; the playlists choose from these.', info.analysed.toLocaleString(), info.songs.toLocaleString()) + '</p>';
	}

	var rules = '<form id="djRules" class="row g-2" onsubmit="return false">';
	if (!saved) {
		rules += '<div class="col-12"><span class="small text-muted me-2">' + _t('Start with:') + '</span>' + libDJPresets().map(function (p, i) {
			return '<button type="button" class="btn btn-sm btn-outline-secondary me-1 mb-1" data-dj-preset="' + i + '">' + libDJEsc(p.name) + '</button>';
		}).join('') + '</div>';
	}
	rules += field('col-md-6', _t('Name'), '<input type="text" class="form-control form-control-sm" name="name" maxlength="80" value="' + libDJEsc(l.name || '') + '">');
	if (info.groups.length > 1) { rules += field('col-md-6', _t('Music'), select('group', [{ id: '', name: _t('All') }].concat(info.groups), l.group || '')); }
	rules += field('col-12', _t('Genres (none: all)'), '<div class="dj-genres">' + info.genres.map(function (g) {
		return '<input type="checkbox" class="btn-check" name="genres" id="djg-' + g.id + '" value="' + g.id + '"' + (has(l.genres, g.id) ? ' checked' : '') + '>' +
			'<label class="btn btn-sm btn-outline-info" for="djg-' + g.id + '">' + libDJEsc(g.name) + ' <span class="small opacity-75">' + g.songs.toLocaleString() + '</span></label>';
	}).join('') + '</div>');
	rules += field('col-6 col-md-3', _t('Years'), '<div class="input-group input-group-sm">' + number('year_from', _t('from'), 1900, 2100) + number('year_to', _t('to'), 1900, 2100) + '</div>');
	rules += field('col-6 col-md-3', _t('Tempo (BPM)'), '<div class="input-group input-group-sm">' + number('bpm_from', _t('from'), 40, 220) + number('bpm_to', _t('to'), 40, 220) + '</div>');
	rules += field('col-12 col-md-6', _t('Mood'), '<div class="input-group input-group-sm">' + select('mood_from', moods, l.mood_from || 1) + '<span class="input-group-text">–</span>' + select('mood_to', moods, l.mood_to || 5) + '</div>');
	rules += field('col-12 col-md-6', _t('Keywords'), '<input type="text" class="form-control form-control-sm" name="keywords" value="' + libDJEsc(l.keywords || '') + '" placeholder="' + _t('e.g. summer | beach -remix') + '">' +
		'<div class="form-text">' + _t('In title, artist, album or genre. | means or, -word leaves out. Christmas songs only come when asked for.') + '</div>');
	rules += field('col-6 col-md-3', _t('Songs'), number('count', '100', 5, 500));
	rules += field('col-6 col-md-3', _t('New mix'), select('renew', [{ id: 'day', name: _t('Every day') }, { id: 'week', name: _t('Every week') }, { id: 'never', name: _t('Only by hand') }], l.renew || 'day'));
	rules += field('col-12', _t('How the songs follow each other (several: each is a playlist of its own in the apps)'), '<div class="dj-styles">' + info.styles.map(function (s) {
		return '<div class="form-check" title="' + libDJEsc(s.help) + '"><input class="form-check-input" type="checkbox" name="styles" id="djs-' + s.id + '" value="' + s.id + '"' + (has(l.styles, s.id) ? ' checked' : '') + '>' +
			'<label class="form-check-label small" for="djs-' + s.id + '">' + libDJEsc(s.name) + '</label></div>';
	}).join('') + '</div><div class="form-text" id="djStyleHelp"></div>');
	rules += field('col-6 col-md-3', _t('Energy'), select('course', info.courses, l.course || 'steady'));
	rules += '</form>';

	html += '<details class="mb-3"' + (saved ? '' : ' open') + (mine ? '' : ' hidden') + '><summary class="mb-2">' + _t('Rules') + '</summary>' + rules + '</details>';
	html += '<div class="d-flex flex-wrap align-items-center gap-2 mb-2">' +
		'<select class="form-select form-select-sm w-auto" id="djStyle" aria-label="' + _t('Style') + '" onchange="libDJMix()"></select>' +
		'<button type="button" class="btn btn-sm btn-info" onclick="libDJMix(' + (mine ? 'true' : '') + ')"><i class="fa-solid fa-shuffle me-1"></i>' + (mine ? _t('New mix') : _t('Mix')) + '</button>' +
		'<div class="btn-group"><button type="button" class="btn btn-sm btn-success" id="djPlay" onclick="libDJPlay(0)" disabled><i class="fa-solid fa-play me-1"></i>' + _t('Play') + '</button>' +
		'<button type="button" class="btn btn-sm btn-success dropdown-toggle dropdown-toggle-split" id="djQueue" disabled aria-haspopup="menu" title="' + _t('Play next or add to the current playlist') + '" aria-label="' + _t('Play next or add to the current playlist') + '" onclick="libDJQueue(this)"></button>' + '</div>' +
		'<button type="button" class="btn btn-sm btn-outline-success" id="djKeep" onclick="libDJKeep()" disabled title="' + _t('Keeps this mix as a normal playlist') + '"><i class="fa-solid fa-list-ul me-1"></i>' + _t('Keep as playlist') + '</button>' +
		'<span class="flex-grow-1"></span>' + (mine ?
		'<div class="form-check form-switch mb-0"><input class="form-check-input" type="checkbox" id="djShared"' + (l.shared ? ' checked' : '') + '><label class="form-check-label small" for="djShared">' + _t('Shared with the other accounts') + '</label></div>' +
		'<button type="button" class="btn btn-sm btn-primary" onclick="libDJSave()"><i class="fa-solid fa-floppy-disk me-1"></i>' + _t('Save') + '</button>' +
		(saved ? '<button type="button" class="btn btn-sm btn-outline-danger" onclick="libDJDelete()"><i class="fa-solid fa-trash me-1"></i>' + _t('Delete') + '</button>' : '') : '') + '</div>';
	return html + '<div id="djMix"></div>';
}

// libDJStyles offers the chosen styles for the mix that is shown.
function libDJStyles() {
	var info = libDJ.info, l = libDJRules(), sel = document.getElementById('djStyle'), was = sel.value;
	var chosen = info.styles.filter(function (s) { return l.styles.indexOf(s.id) >= 0; });
	sel.innerHTML = chosen.map(function (s) { return '<option value="' + s.id + '">' + libDJEsc(s.name) + '</option>'; }).join('');
	if (l.styles.indexOf(was) >= 0) { sel.value = was; }
	document.getElementById('djStyleHelp').textContent = chosen.map(function (s) { return s.name + ': ' + s.help; }).join(' ');
}

// libDJRules reads the form.
function libDJRules() {
	var form = document.getElementById('djRules'), l = libDJ.list, out = { name: form.elements.name.value.trim() };
	var many = function (name) { return Array.from(form.querySelectorAll('[name="' + name + '"]:checked')).map(function (x) { return x.value; }); };
	var text = function (name) { var e = form.elements[name]; if (e && e.value.trim()) { out[name] = e.value.trim(); } };
	var num = function (name) { var n = parseInt(form.elements[name].value, 10); if (n > 0) { out[name] = n; } };
	text('group'); text('keywords'); text('renew'); text('course');
	['year_from', 'year_to', 'bpm_from', 'bpm_to', 'mood_from', 'mood_to', 'count'].forEach(num);
	out.genres = many('genres');
	out.styles = many('styles');
	if (!out.styles.length) { out.styles = ['flow']; }
	if (l.round) { out.round = l.round; }
	if (l.owner) { out.owner = l.owner; }
	var shared = document.getElementById('djShared');
	if (shared && shared.checked) { out.shared = true; }
	return out;
}

// libDJMix shows the mix; fresh makes another one of the same rules.
function libDJMix(fresh) {
	var box = document.getElementById('djMix'), first = !libDJ.songs.length;
	if (fresh && !first) {
		libDJ.list.round = (libDJ.list.round || 0) + 1;
		// A saved playlist's new mix is also the apps'.
		if (libDJ.saved !== null) {
			var lists = libDJLists();
			lists.forEach(function (l) { if (l.name === libDJ.saved) { l.round = libDJ.list.round; } });
			libDJStore(lists);
		}
	}
	box.innerHTML = '<div class="text-center p-4"><div class="spinner-border text-info" role="status"></div></div>';
	libPlaylistPost('/library/dj/mix', { list: JSON.stringify(libDJRules()), style: document.getElementById('djStyle').value })
		.then(function (d) { libDJSongs(d.list || []); })
		.catch(function (e) { box.textContent = e.message; });
}

function libDJSongs(songs) {
	var box = document.getElementById('djMix');
	libDJ.songs = songs;
	document.getElementById('djPlay').disabled = document.getElementById('djQueue').disabled = document.getElementById('djKeep').disabled = !songs.length;
	if (!songs.length) { box.innerHTML = '<p class="text-muted">' + _t('No analysed songs match.') + '</p>'; return; }
	box.innerHTML = '<div class="table-responsive"><table class="table table-sm table-hover dj-mix mb-0"><thead><tr><th></th><th>' + _t('Title') + '</th><th>' + _t('Year') +
		'</th><th class="d-none d-md-table-cell">' + _t('Genre') + '</th><th>BPM</th><th class="d-none d-md-table-cell">' + _t('Key') + '</th><th>' + _t('Mood') + '</th></tr></thead><tbody>' + songs.map(function (s, i) {
		return '<tr><td class="text-nowrap"><div class="btn-group"><button type="button" class="btn btn-sm btn-outline-success py-0" title="' + _t('Play from here') + '" aria-label="' + _t('Play from here') + '" onclick="libDJPlay(' + i + ')"><i class="fa-solid fa-play"></i></button>' +
			'<button type="button" class="btn btn-sm btn-outline-success py-0 dropdown-toggle dropdown-toggle-split" aria-haspopup="menu" title="' + _t('Play next or add to the current playlist') + '" aria-label="' + _t('Play next or add to the current playlist') + '" onclick="libDJQueue(this, ' + i + ')"></button>' + '</div></td>' +
			'<td>' + libDJEsc(s.label) + '<div class="small text-muted">' + libDJEsc(s.album) + '</div></td><td>' + (s.year || '') + '</td><td class="small d-none d-md-table-cell">' + libDJEsc(s.genres) +
			'</td><td>' + s.bpm + '</td><td class="d-none d-md-table-cell">' + s.key + '</td><td class="small">' + libDJEsc(s.mood) + '</td></tr>';
	}).join('') + '</tbody></table></div>';
}

// libDJQueue offers to queue song i, or all of them.
function libDJQueue(btn, i) {
	var songs = i === undefined ? libDJ.songs : [libDJ.songs[i]];
	libQueueMenu(btn, function (how) {
		lpEnqueue(how, songs.map(function (x) { return { kind: x.kind, id: String(x.id), label: x.label }; }), i === undefined ? document.querySelector('#libDJTitle span').textContent : '', '');
	});
}

function libDJPlay(from) {
	if (!libDJ.songs.length) { return; }
	bootstrap.Modal.getOrCreateInstance(document.getElementById('libDJModal')).hide();
	lpPlayList(libDJ.songs.map(function (x) { return { kind: x.kind, id: String(x.id), label: x.label }; }), from,
		document.querySelector('#libDJTitle span').textContent, '');
}

// libDJSave keeps the rules under their name.
function libDJSave() {
	var l = libDJRules();
	if (!l.name) { libNotify('error', _t('The playlist needs a name')); document.querySelector('#djRules').closest('details').open = true; return; }
	var lists = libDJLists(), other = lists.some(function (x) { return x.name === l.name; }) && l.name !== libDJ.saved;
	var store = function () {
		libDJStore(lists.filter(function (x) { return x.name !== l.name && x.name !== libDJ.saved; }).concat([l]));
		var fresh = libDJ.saved === null;
		libDJ.list = l; libDJ.saved = l.name;
		libNotify('success', _t('Saved "') + l.name + '".');
		if (fresh) { libDJOpen(l, true); } else { document.querySelector('#libDJTitle span').textContent = l.name; libDJMix(); }
	};
	if (other) { confirmAction(_t('Please confirm'), _tf('Replace the DJ playlist "%s"?', l.name), store); } else { store(); }
}

function libDJDelete() {
	confirmAction(_t('Please confirm'), _tf('Delete the DJ playlist "%s"?', libDJ.saved), function () {
		libDJStore(libDJLists().filter(function (x) { return x.name !== libDJ.saved; }));
		bootstrap.Modal.getOrCreateInstance(document.getElementById('libDJModal')).hide();
		libNotify('success', _t('Playlist deleted'));
	});
}

// libDJKeep makes a normal playlist of the shown songs.
function libDJKeep() {
	var name = prompt(_t('Name of the new playlist:'), document.querySelector('#libDJTitle span').textContent);
	if (!name || !(name = name.trim())) { return; }
	libPlaylistPost('/library/playlists/save', { name: name, shared: '0' }).then(function (p) {
		libPlaylistAdd(p.id, p.name, libDJ.songs.map(function (s) { return { kind: 'track', entry: s.entry, item: s.id }; }));
	}).catch(function (e) { libNotify('error', e.message); });
}

// libDJSimilar shows the songs that sound like a track.
function libDJSimilar(id, title) {
	var body = libDJShow(_tf('Similar to %s', title));
	libDJ.songs = [];
	body.innerHTML = '<div class="d-flex gap-2 mb-2"><div class="btn-group"><button type="button" class="btn btn-sm btn-success" id="djPlay" onclick="libDJPlay(0)" disabled><i class="fa-solid fa-play me-1"></i>' + _t('Play') + '</button>' +
		'<button type="button" class="btn btn-sm btn-success dropdown-toggle dropdown-toggle-split" id="djQueue" disabled aria-haspopup="menu" title="' + _t('Play next or add to the current playlist') + '" aria-label="' + _t('Play next or add to the current playlist') + '" onclick="libDJQueue(this)"></button>' + '</div>' +
		'<button type="button" class="btn btn-sm btn-outline-success" id="djKeep" onclick="libDJKeep()" disabled><i class="fa-solid fa-list-ul me-1"></i>' + _t('Keep as playlist') + '</button></div>' +
		'<div id="djMix"><div class="text-center p-4"><div class="spinner-border text-info" role="status"></div></div></div>';
	fetch('/library/dj/similar?id=' + id, { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) { libDJSongs(d.list || []); })
		.catch(function (e) { document.getElementById('djMix').textContent = e.message; });
}
`
