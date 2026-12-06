package api

// photosCSS and photosJS are the grid and viewer of the Photos page, also
// used by the share page of pictures. The page sets phBase (URL prefix of
// thumb/view/grid/info/original), phAdmin, phDownload, phCsrf and phGroup.
const photosCSS = `
.ph-grid{--ph:150px;display:grid;grid-template-columns:repeat(auto-fill,minmax(var(--ph),1fr));gap:4px}
.ph-count{grid-column:1/-1}
.ph-filter-sel{width:auto;max-width:14rem;flex:0 1 auto}
@media (max-width:767px){#phForm:not(.ph-open) .ph-filter-sel,#phForm:not(.ph-open) .ph-favtoggle{display:none}.ph-filter-sel{max-width:100%;flex:1 1 45%}}
.ph-info dd{overflow-wrap:anywhere}
.ph-month-head{grid-column:1/-1;font-weight:600;font-size:1.05rem;margin:.9rem 0 .2rem}
.ph-tile{position:relative;display:block;aspect-ratio:1;overflow:hidden;border-radius:4px;background:rgba(128,128,128,.15)}
.ph-tile img{width:100%;height:100%;object-fit:cover;transition:transform .2s}
.ph-tile:hover img{transform:scale(1.04)}
.ph-tile:focus-visible{outline:3px solid var(--bs-primary,#3b7ddd);outline-offset:1px}
.ph-fav{position:absolute;top:6px;right:6px;color:#ffc107;text-shadow:0 0 3px rgba(0,0,0,.8)}
.ph-check{display:none;position:absolute;top:6px;left:6px;width:24px;height:24px;border-radius:50%;border:2px solid #fff;background:rgba(0,0,0,.35);
 color:transparent;align-items:center;justify-content:center;font-size:.7rem}
.ph-selecting .ph-check{display:flex}
.ph-tile.ph-selected .ph-check{background:var(--bs-primary,#3b7ddd);color:#fff}
.ph-tile.ph-selected img{transform:scale(.88)}
.ph-more{grid-column:1/-1;text-align:center;padding:1rem}
.ph-selbar{position:sticky;top:0;z-index:20;background:var(--bs-primary,#3b7ddd);color:#fff;padding:.5rem .75rem;border-radius:.5rem;
 display:flex;flex-wrap:wrap;gap:.5rem;align-items:center;margin-bottom:.5rem}
.ph-viewer{position:fixed;inset:0;z-index:2050;background:#000;display:flex}
body.ph-open .modal-backdrop{z-index:2055}body.ph-open #globalConfirmModal{z-index:2060}body.ph-open #toastContainer{z-index:2070!important}
.ph-stage{position:relative;flex:1 1 auto;min-width:0;display:flex;align-items:center;justify-content:center;overflow:hidden}
.ph-img{max-width:100%;max-height:100%;object-fit:contain;user-select:none;cursor:zoom-in}
.ph-stage.ph-zoomed{overflow:auto;display:block}
.ph-stage.ph-zoomed .ph-img{max-width:none;max-height:none;cursor:zoom-out}
.ph-loading{position:absolute;top:50%;left:50%;margin:-1rem 0 0 -1rem}
.ph-nav{position:absolute;top:50%;transform:translateY(-50%);background:rgba(0,0,0,.35);color:#fff;border:0;width:3rem;height:5rem;font-size:1.5rem;opacity:.55}
.ph-nav:hover,.ph-nav:focus-visible{opacity:1}
.ph-prev{left:0;border-radius:0 .4rem .4rem 0}.ph-next{right:0;border-radius:.4rem 0 0 .4rem}
.ph-top{position:absolute;top:0;left:0;right:0;display:flex;justify-content:space-between;align-items:center;gap:.5rem;padding:.5rem .75rem;
 background:linear-gradient(rgba(0,0,0,.65),rgba(0,0,0,0));color:#fff}
.ph-title{min-width:0;font-size:.9rem}
.ph-viewer .ph-top .ph-tbtn{background:rgba(20,22,26,.72);color:#fff;border:1px solid rgba(255,255,255,.35);box-shadow:0 1px 4px rgba(0,0,0,.5);
 min-width:2.1rem}
.ph-viewer .ph-top .ph-tbtn:hover,.ph-viewer .ph-top .ph-tbtn:focus-visible{background:rgba(0,0,0,.92);color:#fff;border-color:#fff}
.ph-info{flex:0 0 22rem;max-width:90vw;background:#1c1f23;color:#dee2e6;overflow-y:auto;padding:1rem 1rem 2rem;font-size:.875rem}
.ph-info dt{color:#adb5bd;font-weight:400;font-size:.75rem;text-transform:uppercase;letter-spacing:.03em;margin-top:.6rem}
.ph-info dd{margin:0}
.ph-info a{color:#8bb9fe}
.ph-chip{display:inline-flex;align-items:center;gap:.25rem;border-radius:1rem;padding:.1rem .55rem;margin:.15rem .2rem .15rem 0;background:#343a40;color:#f8f9fa;
 font-size:.8rem;border:0}
.ph-chip.k-person{background:#0b5394}.ph-chip.k-content{background:#5b3e8d}
.ph-chip .ph-chip-x{background:none;border:0;color:inherit;opacity:.7;padding:0 0 0 .15rem}
.ph-faces{display:grid;grid-template-columns:repeat(auto-fill,minmax(5.5rem,1fr));gap:.5rem;margin-top:.25rem}
.ph-face{display:flex;flex-direction:column;gap:.25rem;margin:0}
.ph-face img{width:100%;aspect-ratio:1;object-fit:cover;border-radius:.4rem;border:2px solid transparent}
.ph-face.unknown img{border-color:#ffc107}
.ph-face input{font-size:.75rem;padding:.15rem .35rem}
body.ph-open{overflow:hidden}
@media (max-width:767px){.ph-viewer{flex-direction:column}.ph-info{flex:0 0 45%;max-width:none}.ph-nav{width:2.25rem;height:4rem}}
`

const photosJS = `
var phBase = window.phBase || '/api/admin/photos';
var ph = { i: -1, tiles: [], timer: null, selecting: false };

function phStore(k, v) {
	try { if (v === undefined) { return localStorage.getItem(k); } localStorage.setItem(k, v); } catch (e) { return null; }
}

function phTiles() { return Array.prototype.slice.call(document.querySelectorAll('.ph-grid .ph-tile')); }

// Month headers in the page's language.
function phMonths(root) {
	var lang = document.documentElement.lang || undefined;
	(root || document).querySelectorAll('.ph-month-head:not([data-done])').forEach(function (h) {
		var p = (h.dataset.month || '').split('-');
		if (p.length === 2) {
			try { h.textContent = new Date(+p[0], +p[1] - 1, 1).toLocaleDateString(lang, { month: 'long', year: 'numeric' }); } catch (e) { /* keep */ }
		}
		h.dataset.done = '1';
	});
}

function phSize(v) {
	var g = document.getElementById('phGrid') || document.querySelector('.ph-wrap');
	if (g) { g.style.setProperty('--ph', v + 'px'); g.querySelectorAll('.ph-grid').forEach(function (x) { x.style.setProperty('--ph', v + 'px'); }); }
}

(function () {
	var s = document.getElementById('phSize'), v = parseInt(phStore('ph-size'), 10) || 150;
	if (s) { s.value = v; s.addEventListener('input', function () { phSize(this.value); phStore('ph-size', this.value); }); }
	phSize(v);
	phMonths();
	document.body.addEventListener('htmx:afterSwap', function () { phMonths(); phSize(parseInt(phStore('ph-size'), 10) || 150); if (ph.selecting) { phSelCount(); } });
})();

function phFmtDate(s) {
	if (!s) { return ''; }
	var d = new Date(s.replace(' ', 'T'));
	if (isNaN(d)) { return s; }
	return d.toLocaleString(document.documentElement.lang || undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

// ---- Viewer ----
function phOpen(tile, ev) {
	if (ev && (ev.ctrlKey || ev.metaKey || ev.button === 1)) { return true; }
	if (ph.selecting) { tile.classList.toggle('ph-selected'); phSelCount(); return false; }
	ph.tiles = phTiles();
	var i = ph.tiles.indexOf(tile);
	if (i < 0) { return true; }
	var v = document.getElementById('phViewer');
	v.classList.remove('d-none');
	document.body.classList.add('ph-open');
	phShow(i);
	v.querySelector('.ph-close').focus();
	return false;
}

function phClose() {
	phPlay(false);
	document.getElementById('phViewer').classList.add('d-none');
	document.body.classList.remove('ph-open');
	var t = ph.tiles[ph.i];
	if (t) { t.focus(); t.scrollIntoView({ block: 'nearest' }); }
	ph.i = -1;
}

function phShow(i) {
	ph.tiles = phTiles();
	if (i < 0 || i >= ph.tiles.length) { return; }
	ph.i = i;
	var t = ph.tiles[i], v = document.getElementById('phViewer'), img = v.querySelector('.ph-img'), spin = v.querySelector('.ph-loading');
	v.querySelector('.ph-stage').classList.remove('ph-zoomed');
	spin.classList.remove('d-none');
	img.onload = function () { spin.classList.add('d-none'); };
	img.onerror = function () {
		spin.classList.add('d-none');
		if (window.gmdMediaError && img.getAttribute('src')) { gmdMediaError('photos', 'picture', t.dataset.id, 'viewer picture did not load'); }
	};
	img.src = t.getAttribute('href');
	v.querySelector('.ph-title').textContent = phFmtDate(t.dataset.taken) + '  ·  ' + (i + 1) + ' / ' + ph.tiles.length;
	v.querySelector('.ph-prev').classList.toggle('invisible', i === 0);
	v.querySelector('.ph-next').classList.toggle('invisible', i === ph.tiles.length - 1 && !document.querySelector('.ph-more'));
	var dl = v.querySelector('.ph-download');
	dl.classList.toggle('d-none', !window.phDownload);
	dl.href = phBase + '/original/' + t.dataset.id;
	// Favorites are the account's own (none on a share link).
	v.querySelector('.ph-favbtn').classList.toggle('d-none', !window.phCsrf);
	v.querySelector('.ph-sharebtn').classList.toggle('d-none', !window.phShare);
	v.querySelector('.ph-favbtn').classList.toggle('text-warning', !!t.querySelector('.ph-fav'));
	v.querySelector('.ph-infobtn').classList.toggle('d-none', !!window.phNoInfo);
	v.querySelector('.ph-delbtn').classList.toggle('d-none', t.dataset.del !== '1');
	// The neighbours load ahead; near the end the grid loads more.
	[i - 1, i + 1].forEach(function (j) { if (ph.tiles[j]) { (new Image()).src = ph.tiles[j].getAttribute('href'); } });
	if (i >= ph.tiles.length - 4) { var more = document.querySelector('.ph-more'); if (more && window.htmx) { htmx.trigger(more, 'phMore'); } }
	if (!v.querySelector('.ph-info').classList.contains('d-none')) { phInfo(); }
}

function phStep(d) {
	ph.tiles = phTiles();
	var j = ph.i + d;
	if (j >= ph.tiles.length) {
		// Still loading the next page: try again shortly.
		if (document.querySelector('.ph-more')) { setTimeout(function () { if (ph.i >= 0) { phShow(Math.min(j, phTiles().length - 1)); } }, 600); }
		else if (ph.timer) { phPlay(false); }
		return;
	}
	if (j >= 0) { phShow(j); }
}

function phPlay(on) {
	var b = document.querySelector('#phViewer .ph-play i');
	if (on === undefined) { on = !ph.timer; }
	clearInterval(ph.timer);
	ph.timer = on ? setInterval(function () { phStep(1); }, 5000) : null;
	if (b) { b.className = 'fa-solid ' + (on ? 'fa-pause' : 'fa-play'); }
}

function phEsc(s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; }

function phInfo() {
	var t = ph.tiles[ph.i], box = document.querySelector('#phViewer .ph-info');
	if (!t || window.phNoInfo) { return; }
	box.innerHTML = '<div class="spinner-border spinner-border-sm"></div>';
	var id = t.dataset.id;
	fetch(phBase + '/info/' + id, { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) {
			if (!ph.tiles[ph.i] || ph.tiles[ph.i].dataset.id !== String(d.id)) { return; }
			var rows = [];
			var add = function (label, html) { if (html) { rows.push('<dt>' + label + '</dt><dd>' + html + '</dd>'); } };
			add(_t('Taken'), phEsc(phFmtDate(d.taken)) + (d.takenSource === 'file' ? ' <span class="text-warning small">(' + _t('file date') + ')</span>' :
				d.takenSource === 'name' ? ' <span class="small text-muted">(' + _t('from the file name') + ')</span>' : ''));
			add(_t('Place'), (d.place ? phEsc(d.place) + (d.country ? ', ' + phEsc(d.country) : '') : '') +
				(d.lat != null ? ' <a target="_blank" rel="noopener" href="https://www.openstreetmap.org/?mlat=' + d.lat + '&mlon=' + d.lon + '#map=14/' + d.lat + '/' + d.lon + '">' +
					'<i class="fa-solid fa-map-location-dot"></i> ' + _t('Map') + '</a>' : ''));
			add(_t('Camera'), phEsc([d.camera, d.lens].filter(Boolean).join(' · ')));
			add(_t('Size'), d.width ? d.width + ' × ' + d.height + ' · ' + (d.size / 1048576).toFixed(1) + ' MB' : '');
			add(_t('Album'), d.folder ? (window.phFilterable !== false ? '<a href="#" class="ph-filter" data-k="folder" data-v="' + phEsc(d.folder) + '">' + phEsc(d.folder) + '</a>' : phEsc(d.folder)) : '');
			add(_t('File'), phEsc(d.path || d.name));
			if (d.rating) { add(_t('Rating'), '★'.repeat(d.rating)); }
			var chips = function (kind, label) {
				var list = (d.tags || []).filter(function (x) { return x.kind === kind; });
				if (!list.length && !window.phAdmin) { return; }
				add(label, list.map(function (x) {
					return '<span class="ph-chip k-' + kind + '">' + (window.phFilterable !== false ? '<a href="#" class="ph-filter text-reset text-decoration-none" data-k="' + kind + '" data-v="' + phEsc(x.value) + '">' + phEsc(x.label || x.value) + '</a>' : phEsc(x.label || x.value)) +
						(window.phAdmin ? '<button type="button" class="ph-chip-x" data-k="' + kind + '" data-v="' + phEsc(x.value) + '" title="' + _t('Remove') + '">×</button>' : '') + '</span>';
				}).join('') || '<span class="text-muted small">–</span>');
			};
			chips('person', _t('Persons'));
			chips('tag', _t('Tags'));
			chips('content', _t('Shows'));
			// The faces the AI found: unknown ones (yellow) get a name, a wrong name is corrected.
			if (window.phAdmin && d.faces && d.faces.length) {
				add(_t('Faces'), '<div class="ph-faces">' + d.faces.map(function (f) {
					var hint = f.name ? _t('Another name moves only this face; empty: not this person') :
						(f.group > 1 ? _tf('The name goes to all %d faces that look alike', f.group) : _t('Unknown person'));
					return '<form class="ph-face' + (f.name ? '' : ' unknown') + '" data-id="' + f.id + '" title="' + phEsc(hint) + '">' +
						'<img src="/api/admin/photos/face/' + f.id + '" alt="" loading="lazy">' +
						'<input class="form-control form-control-sm" name="name" list="phFaceNames" maxlength="100" value="' + phEsc(f.name) +
						'" placeholder="' + _t('Who is this?') + '" aria-label="' + _t('Name of the person') + '"></form>';
				}).join('') + '</div><datalist id="phFaceNames">' +
					(d.names || []).map(function (n) { return '<option value="' + phEsc(n) + '">'; }).join('') + '</datalist>');
			}
			var form = window.phAdmin ? '<form class="ph-tagform d-flex gap-1 mt-3"><select class="form-select form-select-sm w-auto" name="kind">' +
				'<option value="tag">' + _t('Tag') + '</option><option value="person">' + _t('Person') + '</option></select>' +
				'<input class="form-control form-control-sm" name="value" required maxlength="100" placeholder="' + _t('Add…') + '" aria-label="' + _t('Add a tag or person') + '">' +
				'<button class="btn btn-sm btn-primary" type="submit"><i class="fa-solid fa-plus"></i></button></form>' : '';
			box.innerHTML = '<dl class="mb-0">' + rows.join('') + '</dl>' + form;
			box.querySelectorAll('.ph-chip-x').forEach(function (b) {
				b.addEventListener('click', function () { phTagPost([id], b.dataset.k, b.dataset.v, true).then(phInfo); });
			});
			box.querySelectorAll('.ph-filter').forEach(function (a) {
				a.addEventListener('click', function (e) { e.preventDefault(); phFilterBy(a.dataset.k, a.dataset.v); });
			});
			box.querySelectorAll('.ph-face').forEach(function (ff) {
				ff.addEventListener('submit', function (e) { e.preventDefault(); });
				var in_ = ff.querySelector('input');
				in_.addEventListener('change', function () {
					phPost('/api/admin/photos/facename', { id: ff.dataset.id, name: in_.value.trim() })
						.then(function () { phNotify('success', _t('Saved')); phInfo(); })
						.catch(function (e) { phNotify('error', e.message); });
				});
			});
			var f = box.querySelector('.ph-tagform');
			if (f) {
				f.addEventListener('submit', function (e) {
					e.preventDefault();
					phTagPost([id], f.kind.value, f.value.value, false).then(phInfo);
				});
			}
		})
		.catch(function (e) { box.textContent = e.message; });
}

// phFilterBy closes the viewer and filters the grid by a value.
function phFilterBy(kind, value) {
	var form = document.getElementById('phForm');
	if (!form) { return; }
	var box = document.getElementById('phSel-' + kind);
	if (!box) { return; }
	phClose();
	libMultiSet(box, value);
}

function phPost(url, data) {
	var body = new URLSearchParams();
	Object.keys(data).forEach(function (k) { [].concat(data[k]).forEach(function (v) { body.append(k, v); }); });
	body.append('csrf_token', window.phCsrf || '');
	return fetch(url, { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': window.phCsrf || '' } })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); });
}

function phTagPost(ids, kind, value, remove) {
	return phPost('/api/admin/photos/tag', { id: ids, kind: kind, value: value, remove: remove ? '1' : '' })
		.catch(function (e) { phNotify('error', e.message); });
}

function phNotify(kind, msg) { if (typeof showToaster === 'function') { showToaster(kind, msg); } else { alert(msg); } }

(function () {
	var v = document.getElementById('phViewer');
	if (!v) { return; }
	v.querySelector('.ph-close').addEventListener('click', phClose);
	v.querySelector('.ph-prev').addEventListener('click', function () { phStep(-1); });
	v.querySelector('.ph-next').addEventListener('click', function () { phStep(1); });
	v.querySelector('.ph-play').addEventListener('click', function () { phPlay(); });
	v.querySelector('.ph-infobtn').addEventListener('click', function () {
		var box = v.querySelector('.ph-info');
		box.classList.toggle('d-none');
		phStore('ph-info', box.classList.contains('d-none') ? '0' : '1');
		if (!box.classList.contains('d-none')) { phInfo(); }
	});
	if (phStore('ph-info') === '1' && !window.phNoInfo) { v.querySelector('.ph-info').classList.remove('d-none'); }
	v.querySelector('.ph-favbtn').addEventListener('click', function () {
		var t = ph.tiles[ph.i], on = !t.querySelector('.ph-fav');
		phPost('/api/admin/photos/favorite', { id: t.dataset.id, on: on ? '1' : '' }).then(function () {
			if (on) { var s = document.createElement('i'); s.className = 'fa-solid fa-star ph-fav'; t.appendChild(s); } else { t.querySelector('.ph-fav').remove(); }
			v.querySelector('.ph-favbtn').classList.toggle('text-warning', on);
		}).catch(function (e) { phNotify('error', e.message); });
	});
	v.querySelector('.ph-sharebtn').addEventListener('click', function () { phShareDialog([ph.tiles[ph.i].dataset.id]); });
	// Deleting removes the file; the viewer goes on with the next picture.
	v.querySelector('.ph-delbtn').addEventListener('click', function () {
		var t = ph.tiles[ph.i];
		if (!t || t.dataset.del !== '1') { return; }
		var del = function () {
			phPost('/api/admin/photos/delete/' + t.dataset.id, {}).then(function () {
				t.remove();
				ph.tiles = phTiles();
				phNotify('success', _t('Picture deleted'));
				if (!ph.tiles.length) { phClose(); return; }
				phShow(Math.min(ph.i, ph.tiles.length - 1));
			}).catch(function (e) { phNotify('error', e.message); });
		};
		var msg = _t('Delete this picture? Its file is removed from the disk.');
		if (typeof confirmAction === 'function') { confirmAction(_t('Delete picture'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
	});
	var stage = v.querySelector('.ph-stage');
	v.querySelector('.ph-img').addEventListener('click', function () { stage.classList.toggle('ph-zoomed'); });
	var x0 = null;
	stage.addEventListener('touchstart', function (e) { x0 = e.touches.length === 1 ? e.touches[0].clientX : null; }, { passive: true });
	stage.addEventListener('touchend', function (e) {
		if (x0 === null || stage.classList.contains('ph-zoomed')) { return; }
		var dx = e.changedTouches[0].clientX - x0;
		if (Math.abs(dx) > 50) { phStep(dx < 0 ? 1 : -1); }
		x0 = null;
	});
	document.addEventListener('keydown', function (e) {
		if (v.classList.contains('d-none') || e.ctrlKey || e.metaKey || e.altKey) { return; }
		var tag = e.target && e.target.tagName;
		if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA') { return; }
		switch (e.key) {
			case 'ArrowLeft': e.preventDefault(); phStep(-1); break;
			case 'ArrowRight': e.preventDefault(); phStep(1); break;
			case 'Escape': e.preventDefault(); phClose(); break;
			case ' ': e.preventDefault(); phPlay(); break;
			case 'i': case 'I': v.querySelector('.ph-infobtn').click(); break;
			case 'f': case 'F': if (window.phCsrf) { v.querySelector('.ph-favbtn').click(); } break;
		}
	});
})();

// ---- Selection (admins) ----
function phSelectMode(on) {
	ph.selecting = on;
	var g = document.getElementById('phGrid');
	g.classList.toggle('ph-selecting', on);
	document.getElementById('phSelBar').classList.toggle('d-none', !on);
	if (!on) { g.querySelectorAll('.ph-selected').forEach(function (t) { t.classList.remove('ph-selected'); }); }
	phSelCount();
}

function phSelected() { return Array.prototype.map.call(document.querySelectorAll('.ph-tile.ph-selected'), function (t) { return t.dataset.id; }); }

function phSelCount() {
	var c = document.querySelector('#phSelBar .ph-selcount');
	if (c) { c.textContent = _tf('%d selected', phSelected().length); }
}

function phSelAll() { phTiles().forEach(function (t) { t.classList.add('ph-selected'); }); phSelCount(); }

function phTagSelected() {
	var ids = phSelected();
	if (!ids.length) { return; }
	var v = prompt(_t('Tag for the selected pictures (start with @ for a person):'));
	if (!v || !v.trim()) { return; }
	v = v.trim();
	var person = v.charAt(0) === '@';
	phTagPost(ids, person ? 'person' : 'tag', person ? v.slice(1).trim() : v, false).then(function (d) {
		if (d) { phNotify('success', _tf('Tagged %d pictures', d.count)); }
	});
}

function phFavSelected() {
	var ids = phSelected();
	if (!ids.length) { return; }
	phPost('/api/admin/photos/favorite', { id: ids, on: '1' }).then(function () {
		document.querySelectorAll('.ph-tile.ph-selected').forEach(function (t) {
			if (!t.querySelector('.ph-fav')) { var s = document.createElement('i'); s.className = 'fa-solid fa-star ph-fav'; t.appendChild(s); }
		});
	}).catch(function (e) { phNotify('error', e.message); });
}

// phShare shares the selection (selected) or the current view.
function phShare(selected) {
	if (selected) {
		var ids = phSelected();
		if (!ids.length) { phNotify('warning', _t('Select pictures first')); return; }
		phShareDialog(ids);
	} else {
		phShareDialog(null);
	}
}

function phShareDialog(ids) {
	var old = document.getElementById('phShareBox');
	if (old) { old.remove(); }
	var wrap = document.createElement('div');
	wrap.id = 'phShareBox';
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center';
	wrap.style.zIndex = 2200; wrap.style.background = 'rgba(0,0,0,.55)';
	var form = document.getElementById('phForm');
	var title = ids ? (ids.length === 1 ? _t('1 picture') : _tf('%d pictures', ids.length)) : (form && [].map.call(form.querySelectorAll('input[name=folder]:checked'), function (c) { return c.nextElementSibling.textContent; }).join(', ')) || phGroup;
	wrap.innerHTML = '<div class="card shadow-lg" role="dialog" aria-modal="true" style="width:min(28rem,92vw)">' +
		'<div class="card-header d-flex align-items-center"><h6 class="mb-0 flex-grow-1"><i class="fa-solid fa-share-nodes me-2"></i>' +
		(ids ? _t('Share the selected pictures') : _t('Share the pictures of this view')) + '</h6>' +
		'<button type="button" class="btn-close ph-x" aria-label="' + _t('Close') + '"></button></div><div class="card-body">' +
		'<div class="ph-sf"><label class="form-label small" for="phShTitle">' + _t('Title') + '</label>' +
		'<input class="form-control form-control-sm mb-2" id="phShTitle" maxlength="200">' +
		(ids ? '' : '<div class="small text-muted mb-2">' + _t('The link shows what matches the filters now, also pictures added later.') + '</div>') +
		'<label class="form-label small" for="phShExp">' + _t('Works for') + '</label><select class="form-select form-select-sm mb-2" id="phShExp">' +
		'<option value="1d">' + _t('1 day') + '</option><option value="7d" selected>' + _t('7 days') + '</option><option value="30d">' + _t('30 days') + '</option>' +
		'<option value="90d">' + _t('90 days') + '</option></select>' +
		'<label class="form-label small" for="phShPw">' + _t('Password (optional)') + '</label><input class="form-control form-control-sm" id="phShPw" autocomplete="off" minlength="4" maxlength="200" aria-describedby="phShPwNote">' +
		'<div class="form-text mb-2" id="phShPwNote">' + _t('At least 4 characters. Whoever opens the link has to enter it; empty: no password.') + '</div>' +
		'<div class="form-check mb-3"><input class="form-check-input" type="checkbox" id="phShDl" checked><label class="form-check-label small" for="phShDl">' +
		_t('Allow downloading the originals') + '</label></div>' +
		'<div class="text-end"><button type="button" class="btn btn-sm btn-secondary me-2 ph-x">' + _t('Cancel') + '</button>' +
		'<button type="button" class="btn btn-sm btn-primary ph-sgo">' + _t('Create link') + '</button></div></div>' +
		'<div class="ph-sd d-none"><div class="input-group input-group-sm mb-2"><input class="form-control ph-url" readonly aria-label="' + _t('Link') + '">' +
		'<button type="button" class="btn btn-primary ph-copy"><i class="fa-solid fa-copy me-1"></i>' + _t('Copy') + '</button></div>' +
		'<div class="text-end"><a class="btn btn-sm btn-outline-secondary me-2" href="/api/admin/shares">' + _t('All shared links') + '</a>' +
		'<button type="button" class="btn btn-sm btn-secondary ph-x">' + _t('Close') + '</button></div></div></div></div>';
	document.body.appendChild(wrap);
	wrap.querySelector('#phShTitle').value = title;
	var close = function () { wrap.remove(); };
	wrap.querySelectorAll('.ph-x').forEach(function (b) { b.addEventListener('click', close); });
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	wrap.querySelector('.ph-sgo').addEventListener('click', function () {
		var data = { group: phGroup, title: wrap.querySelector('#phShTitle').value, expires: wrap.querySelector('#phShExp').value,
			password: wrap.querySelector('#phShPw').value, download: wrap.querySelector('#phShDl').checked ? '1' : '0' };
		if (ids) { data.id = ids; } else if (form) { data.filter = new URLSearchParams(new FormData(form)).toString(); }
		phPost('/api/admin/photos/share', data).then(function (d) {
			wrap.querySelector('.ph-sf').classList.add('d-none');
			wrap.querySelector('.ph-sd').classList.remove('d-none');
			var u = wrap.querySelector('.ph-url'); u.value = d.url; u.select();
		}).catch(function (e) { phNotify('error', _t('No link created: ') + e.message); });
	});
	wrap.querySelector('.ph-copy').addEventListener('click', function () {
		var u = wrap.querySelector('.ph-url');
		(navigator.clipboard ? navigator.clipboard.writeText(u.value) : Promise.reject()).then(function () { phNotify('success', _t('Link copied')); })
			.catch(function () { u.select(); document.execCommand('copy'); });
	});
	wrap.querySelector('#phShTitle').focus();
}

// ---- Scan (admins) ----
function phScan() {
	var b = document.getElementById('phScanBtn');
	phPost('/api/admin/photos/scan', {}).then(function () {
		b.disabled = true;
		b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Scanning…');
		(function poll() {
			setTimeout(function () {
				fetch('/api/admin/photos/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
					if (d.running) { poll(); return; }
					b.disabled = false;
					b.innerHTML = '<i class="fa-solid fa-rotate me-1"></i>' + _t('Scan now');
					var s = (d.last || []).reduce(function (a, x) { a.Added += x.Added; a.Changed += x.Changed; a.Removed += x.Removed; return a; }, { Added: 0, Changed: 0, Removed: 0 });
					phNotify('success', _tf('Scan done: %d new, %d changed, %d removed', s.Added, s.Changed, s.Removed));
					location.reload();
				}).catch(poll);
			}, 3000);
		})();
	}).catch(function (e) { phNotify('error', e.message); });
}
`

// photoMenuJS is a picture's menu on the Photos page (right click, long
// press, its "⋮"): open, download, share, and for admins favorite, tag and
// delete.
const photoMenuJS = `
function phMenu(t, x, y) {
	if (ph.selecting) { return; }
	var id = t.dataset.id, items = [];
	items.push({ icon: 'fa-expand', label: _t('Open'), fn: function () { phOpen(t, null); } });
	if (window.phDownload) {
		items.push({ icon: 'fa-download', label: _t('Download'), fn: function () {
			var a = document.createElement('a');
			a.href = t.getAttribute('href').replace('/view/', '/original/');
			a.download = '';
			document.body.appendChild(a); a.click(); a.remove();
		} });
	}
	if (window.phShare) { items.push({ icon: 'fa-share-nodes', label: _t('Share') + ' …', fn: function () { phShareDialog([id]); } }); }
	if (window.phCsrf) {
		var fav = !!t.querySelector('.ph-fav');
		items.push('-');
		items.push({ icon: 'fa-star', label: fav ? _t('Remove from favorites') : _t('Add to favorites'), fn: function () {
			phPost('/api/admin/photos/favorite', { id: id, on: fav ? '' : '1' }).then(function () {
				if (fav) { t.querySelector('.ph-fav').remove(); } else { var s = document.createElement('i'); s.className = 'fa-solid fa-star ph-fav'; t.appendChild(s); }
			}).catch(function (e) { phNotify('error', e.message); });
		} });
	}
	// "Add a tag" is off for now: a typed tag can't be chosen from the
	// existing ones (the viewer's info panel still adds tags).
	// if (window.phAdmin) {
	// 	items.push({ icon: 'fa-tag', label: _t('Add a tag') + ' …', fn: function () {
	// 		var v = prompt(_t('Tag for the selected pictures (start with @ for a person):'));
	// 		if (!v || !v.trim()) { return; }
	// 		v = v.trim();
	// 		var person = v.charAt(0) === '@';
	// 		phTagPost([id], person ? 'person' : 'tag', person ? v.slice(1).trim() : v, false);
	// 	} });
	// }
	if (t.dataset.del === '1') {
		items.push('-');
		items.push({ icon: 'fa-trash', label: _t('Delete'), danger: true, fn: function () {
			var del = function () {
				phPost('/api/admin/photos/delete/' + id, {}).then(function () { t.remove(); phNotify('success', _t('Picture deleted')); })
					.catch(function (e) { phNotify('error', e.message); });
			};
			var msg = _t('Delete this picture? Its file is removed from the disk.');
			if (typeof confirmAction === 'function') { confirmAction(_t('Delete picture'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
		} });
	}
	gmdMenu(x, y, phFmtDate(t.dataset.taken), items);
}

function phMenuButton(btn, e) { gmdMenuBelow(btn, e, function (x, y) { phMenu(btn.closest('.ph-tile'), x, y); }); }

document.addEventListener('contextmenu', function (e) {
	var t = e.target.closest && e.target.closest('#phGrid .ph-tile');
	if (!t || ph.selecting) { return; }
	e.preventDefault();
	phMenu(t, e.clientX, e.clientY);
});
`
