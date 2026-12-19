package api

// gamesCSS and gamesJS are the grid and dialog of the Games page.
const gamesCSS = `
.gm-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:.75rem}
.gm-card{display:block;color:inherit;text-decoration:none;min-width:0}
.gm-card:focus-visible{outline:3px solid var(--bs-primary,#3b7ddd);outline-offset:2px;border-radius:.4rem}
.gm-art{position:relative;aspect-ratio:3/4;border-radius:.4rem;overflow:hidden;background:rgba(128,128,128,.15)}
.gm-art img{width:100%;height:100%;object-fit:cover;transition:transform .2s}
.gm-card:hover .gm-art img{transform:scale(1.04)}
.gm-ph{width:100%;height:100%;display:flex;flex-direction:column;justify-content:space-between;padding:.6rem;color:#fff;text-shadow:0 1px 2px rgba(0,0,0,.4)}
.gm-ph-sys{font-size:.7rem;text-transform:uppercase;letter-spacing:.05em;opacity:.85}
.gm-ph-title{font-weight:600;font-size:.95rem;line-height:1.2;overflow:hidden;display:-webkit-box;-webkit-line-clamp:5;-webkit-box-orient:vertical}
.gm-ph-big{width:160px;height:213px;border-radius:.4rem}
.gm-play{position:absolute;right:.4rem;bottom:.4rem;width:1.8rem;height:1.8rem;border-radius:50%;background:rgba(25,135,84,.9);color:#fff;
 display:flex;align-items:center;justify-content:center;font-size:.75rem}
.gm-fav{position:absolute;top:.4rem;right:.4rem;color:#ffc107;text-shadow:0 0 3px rgba(0,0,0,.8)}
.gm-name{font-weight:600;font-size:.875rem;margin-top:.35rem}
.gm-check{position:absolute;top:.4rem;left:.4rem;width:1.6rem;height:1.6rem;border-radius:50%;background:rgba(0,0,0,.45);color:transparent;
 border:2px solid #fff;display:none;align-items:center;justify-content:center;font-size:.8rem;z-index:2}
.gm-selecting .gm-check{display:flex}
.gm-selecting .gmd-more{display:none}
.gm-selecting .gm-card:hover .gm-art img{transform:none}
.gm-card.gm-selected .gm-check{background:var(--bs-primary,#3b7ddd);color:#fff}
.gm-card.gm-selected .gm-art{outline:3px solid var(--bs-primary,#3b7ddd);outline-offset:-3px}
.gm-selbar{position:sticky;top:0;z-index:20;background:var(--bs-primary,#3b7ddd);color:#fff;padding:.5rem .75rem;border-radius:.5rem;
 margin-bottom:.75rem;display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
.gm-selbar.d-none{display:none!important}
`

const gamesJS = `
// gmSetPageSize shows size games per page ("all" for all), from page 1.
// The account keeps it with the group's other filters (the page opens with
// it; no reload after the page has shown another size).
function gmResetFilters() { gmdResetGrid('gmForm', 'games', ['size']); }

function gmSetPageSize(size) {
	var f = document.getElementById('gmSize');
	if (!f) { return; }
	f.value = size;
	htmx.trigger(document.getElementById('gmForm'), 'change');
}
try { localStorage.removeItem('gm-page-size'); } catch (e) {}

function gmPlaceholder(img) {
	var d = document.createElement('div');
	d.className = 'gm-ph'; d.style.background = img.dataset.color;
	d.innerHTML = '<span class="gm-ph-sys"></span><span class="gm-ph-title"></span>';
	d.children[0].textContent = img.dataset.sys; d.children[1].textContent = img.dataset.title;
	return d;
}

function gmOpen(id) {
	var m = document.getElementById('gmModal');
	document.getElementById('gmModalBody').innerHTML = '<div class="modal-body text-center py-5"><span class="spinner-border"></span></div>';
	bootstrap.Modal.getOrCreateInstance(m).show();
	fetch('/games/item/' + id, { credentials: 'same-origin' })
		.then(function (r) { return r.text(); })
		.then(function (html) {
			var b = document.getElementById('gmModalBody');
			b.innerHTML = html;
			if (window.htmx) { htmx.process(b); }
		});
	return false;
}

// gmGenre filters the grid by a genre of the details.
function gmGenre(name) {
	var box = document.getElementById('gmSel-genre');
	if (!box) { return false; }
	bootstrap.Modal.getOrCreateInstance(document.getElementById('gmModal')).hide();
	libMultiSet(box, name);
	return false;
}

// gmReloadGrid shows the grid again on its page: the last request that
// filled it, else the page's first.
var gmGridURL = '';
document.addEventListener('htmx:afterRequest', function (e) {
	var d = e.detail;
	if (d.successful && d.target && d.target.id === 'gmGrid' && d.xhr && d.xhr.responseURL &&
		(d.requestConfig || {}).verb === 'get') { gmGridURL = d.xhr.responseURL; }
});
function gmReloadGrid() {
	var g = document.getElementById('gmGrid');
	var u = gmGridURL || (g && g.dataset.url);
	if (!u) { htmx.trigger('#gmForm', 'change'); return; }
	var y = window.scrollY;
	htmx.ajax('GET', u, { target: '#gmGrid', swap: 'innerHTML' }).then(function () { window.scrollTo(0, y); });
}

function gmPost(url, data) {
	var body = new URLSearchParams(data);
	body.append('csrf_token', gmCsrf);
	return fetch(url, { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': gmCsrf } })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); });
}

function gmFav(id, on) {
	gmPost('/games/favorite', { id: String(id), on: on ? '1' : '' }).then(function () {
		gmOpen(id);
		gmReloadGrid();
	}).catch(function (e) { alert(e.message); });
}

function gmAddGame() {
	bootstrap.Modal.getOrCreateInstance(document.getElementById('gmAddModal')).show();
	setTimeout(function () { var q = document.querySelector('#gmAddModal input[name=q]'); if (q) { q.focus(); } }, 300);
}

function gmEsc(s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; }

function gmIGDBSearch(f) {
	var box = document.getElementById('gmIGDBResults'), system = f.system.value;
	box.innerHTML = '<span class="spinner-border spinner-border-sm"></span>';
	fetch('/games/igdb?' + new URLSearchParams({ q: f.q.value, system: system }), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (!d.results.length) { box.innerHTML = '<p class="text-muted small">' + _t('Nothing found on IGDB for this system.') + '</p>'; return; }
			box.innerHTML = '';
			d.results.forEach(function (g) {
				var row = document.createElement('div');
				row.className = 'd-flex gap-2 align-items-start border-top py-2';
				row.innerHTML = (g.cover ? '<img src="' + gmEsc(g.cover) + '" alt="" referrerpolicy="no-referrer" style="width:56px" class="rounded">' : '<div style="width:56px"></div>') +
					'<div class="flex-grow-1 small"><div class="fw-semibold">' + gmEsc(g.name) + (g.year ? ' (' + g.year + (g.system_year > g.year ? ', ' + gmEsc(_tf('on this system %s', g.system_year)) : '') + ')' : '') + '</div>' +
					'<div class="text-muted" style="display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden">' + gmEsc(g.summary) + '</div></div>' +
					'<button type="button" class="btn btn-sm btn-outline-primary text-nowrap"><i class="fa-solid fa-bullseye me-1"></i>' + _t('Want') + '</button>';
				row.querySelector('button').addEventListener('click', function () {
					var b = this;
					gmPost('/games/wanted/add', { group: gmGroup, system: system, igdb_id: String(g.id), title: g.name, year: String(g.year || 0), cover: g.cover || '' })
						.then(function (r) {
							b.disabled = true;
							b.innerHTML = '<i class="fa-solid fa-check me-1"></i>' + (r.added ? _t('Wanted') : _t('Already wanted'));
							var box = document.getElementById('gmWantedBox');
							if (box && box.open) { htmx.ajax('GET', '/games/wanted?group=' + encodeURIComponent(gmGroup), '#gmWanted'); }
						}).catch(function (e) { alert(e.message); });
				});
				box.appendChild(row);
			});
		})
		.catch(function (e) { box.innerHTML = '<div class="alert alert-danger small">' + gmEsc(e.message) + '</div>'; });
	return false;
}

// gmUnpack unpacks a game's zip (then the server scans its group) and
// shows the game again when that's done.
function gmUnpack(id) {
	var go = function () {
		var b = document.getElementById('gmUnpackBtn');
		gmPost('/games/unpack/' + id, {}).then(function () {
			if (b) { b.disabled = true; b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Unpacking…'); }
			(function poll() {
				setTimeout(function () {
					fetch('/games/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
						if (d.running) { poll(); return; }
						var u = d.unpack || {};
						if (typeof showToaster === 'function') { showToaster(u.error ? 'error' : 'success', u.error || _t('Unpacked')); } else if (u.error) { alert(u.error); }
						gmReloadGrid();
						gmOpen(id);
					}).catch(poll);
				}, 2000);
			})();
		}).catch(function (e) { alert(e.message); });
	};
	var msg = _t('Unpack this game? Its zip is unpacked into a folder of the same name and then deleted; the folder is scanned as one game.');
	if (typeof confirmAction === 'function') { confirmAction(_t('Unpack game'), msg, go, { confirmLabel: _t('Unpack') }); } else if (confirm(msg)) { go(); }
}

// gmDelete deletes a game's file (an unpacked game's folder) after asking.
function gmDelete(id, title) {
	var go = function () {
		gmPost('/games/delete/' + id, {}).then(function () {
			var m = document.getElementById('gmModal');
			if (m && m.classList.contains('show')) { bootstrap.Modal.getOrCreateInstance(m).hide(); }
			if (typeof showToaster === 'function') { showToaster('success', _t('Deleted')); }
			gmReloadGrid();
		}).catch(function (e) { alert(e.message); });
	};
	var msg = _tf('Delete "%s"? Its file (an unpacked game\'s folder) is deleted from the disk.', title || '');
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete game'), msg, go, { confirmLabel: _t('Delete'), danger: true }); } else if (confirm(msg)) { go(); }
}

// Select mode (admins): a click on a game selects it instead of opening
// it; the bar deletes the selected games. A new grid page starts empty.
var gmSelecting = false;
function gmCardClick(card, id) {
	if (!gmSelecting) { return gmOpen(id); }
	card.classList.toggle('gm-selected');
	gmSelCount();
	return false;
}
function gmSelectMode(on) {
	gmSelecting = on;
	var g = document.getElementById('gmGrid');
	g.classList.toggle('gm-selecting', on);
	document.getElementById('gmSelBar').classList.toggle('d-none', !on);
	if (!on) { g.querySelectorAll('.gm-selected').forEach(function (c) { c.classList.remove('gm-selected'); }); }
	gmSelCount();
}
function gmSelected() { return Array.prototype.map.call(document.querySelectorAll('#gmGrid .gm-card.gm-selected'), function (c) { return c.dataset.id; }); }
function gmSelCount() {
	var c = document.querySelector('#gmSelBar .gm-selcount');
	if (c) { c.textContent = _tf('%d selected', gmSelected().length); }
}
function gmSelAll() { document.querySelectorAll('#gmGrid .gm-card').forEach(function (c) { c.classList.add('gm-selected'); }); gmSelCount(); }
document.addEventListener('htmx:afterSwap', function (e) { if (e.detail.target && e.detail.target.id === 'gmGrid') { gmSelCount(); } });

function gmDelSelected() {
	var ids = gmSelected();
	if (!ids.length) { if (typeof showToaster === 'function') { showToaster('warning', _t('Select games first')); } return; }
	var go = function () {
		var body = new URLSearchParams();
		ids.forEach(function (id) { body.append('id', id); });
		body.append('csrf_token', gmCsrf);
		fetch('/games/delete', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': gmCsrf } })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
			.then(function (d) {
				if (typeof showToaster === 'function') {
					showToaster('success', _tf('%d games deleted', (d.deleted || []).length));
					if (d.skipped) { showToaster('warning', _tf('%d games could not be deleted', d.skipped)); }
				}
				gmReloadGrid();
			}).catch(function (e) { alert(e.message); });
	};
	var msg = _tf('Delete %d games? Their files (an unpacked game\'s folder) are deleted from the disk.', ids.length);
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete games'), msg, go, { confirmLabel: _t('Delete'), danger: true }); } else if (confirm(msg)) { go(); }
}

function gmScan() {
	var b = document.getElementById('gmScanBtn');
	gmPost('/games/scan', {}).then(function () {
		b.disabled = true;
		b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Scanning…');
		(function poll() {
			setTimeout(function () {
				fetch('/games/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
					if (d.running) { poll(); return; }
					var s = (d.last || []).reduce(function (a, x) { a.Added += x.Added; a.Removed += x.Removed; return a; }, { Added: 0, Removed: 0 });
					if (typeof showToaster === 'function') { showToaster('success', _tf('Scan done: %d new, %d removed', s.Added, s.Removed)); }
					location.reload();
				}).catch(poll);
			}, 3000);
		})();
	}).catch(function (e) { alert(e.message); });
}
`

// gameMenuJS is a game's menu (right click, long press, its "⋮"): play (with
// each player it may start in), details, download, and for admins favorite
// and a new metadata lookup.
const gameMenuJS = `
function gmMenu(card, x, y) {
	var id = card.dataset.id, items = [], plays = [];
	try { plays = JSON.parse(card.dataset.play || '[]'); } catch (e) {}
	plays.forEach(function (p, i) {
		items.push({ icon: i ? 'fa-gamepad' : 'fa-play', label: i ? _tf('Play with %s', p[1]) : _t('Play'), fn: function () {
			location.href = '/games/play/' + id + (i ? '?as=' + encodeURIComponent(p[0]) : '');
		} });
	});
	items.push({ icon: 'fa-circle-info', label: _t('Details'), fn: function () { gmOpen(+id); } });
	if (window.gmDownload) { items.push({ icon: 'fa-download', label: _t('Download'), fn: function () { location.href = '/games/download/' + id; } }); }
	// Favorites are the account's own.
	var fav = card.dataset.fav === '1';
	items.push('-');
	items.push({ icon: 'fa-star', label: fav ? _t('Remove from favorites') : _t('Add to favorites'), fn: function () {
		gmPost('/games/favorite', { id: id, on: fav ? '' : '1' }).then(function () { gmReloadGrid(); })
			.catch(function (e) { alert(e.message); });
	} });
	if (window.gmAdmin) {
		// The lookup answers with the game's dialog (and a note when nothing
		// was found), shown like the dialog's own button does.
		items.push({ icon: 'fa-rotate', label: _t('Look up details'), fn: function () {
			var body = document.getElementById('gmModalBody');
			body.innerHTML = '<div class="modal-body text-center p-4"><span class="spinner-border"></span></div>';
			bootstrap.Modal.getOrCreateInstance(document.getElementById('gmModal')).show();
			htmx.ajax('POST', '/games/meta/' + id, { target: '#gmModalBody', swap: 'innerHTML', headers: { 'X-CSRF-Token': gmCsrf }, values: { csrf_token: gmCsrf } })
				.then(function () { gmReloadGrid(); });
		} });
		items.push('-');
		items.push({ icon: 'fa-trash', label: _t('Delete with the files'), danger: true, fn: function () { gmDelete(id, card.dataset.title); } });
	}
	gmdMenu(x, y, card.dataset.title, items);
}

function gmMenuButton(btn, e) { gmdMenuBelow(btn, e, function (x, y) { gmMenu(btn.closest('.gm-card'), x, y); }); }

document.addEventListener('contextmenu', function (e) {
	var c = e.target.closest && e.target.closest('#gmGrid .gm-card');
	if (!c) { return; }
	e.preventDefault();
	gmMenu(c, e.clientX, e.clientY);
});
`
