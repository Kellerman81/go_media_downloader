package api

// gamesCSS and gamesJS are the grid and dialog of the Games page.
const gamesCSS = `
.gm-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:.75rem}
.gm-count,.gm-more{grid-column:1/-1}.gm-more{text-align:center;padding:1rem}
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
`

const gamesJS = `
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
	fetch('/api/admin/games/item/' + id, { credentials: 'same-origin' })
		.then(function (r) { return r.text(); })
		.then(function (html) { document.getElementById('gmModalBody').innerHTML = html; });
	return false;
}

function gmPost(url, data) {
	var body = new URLSearchParams(data);
	body.append('csrf_token', gmCsrf);
	return fetch(url, { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': gmCsrf } })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); });
}

function gmFav(id, on) {
	gmPost('/api/admin/games/favorite', { id: String(id), on: on ? '1' : '' }).then(function () {
		gmOpen(id);
		htmx.trigger('#gmForm', 'change');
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
	fetch('/api/admin/games/igdb?' + new URLSearchParams({ q: f.q.value, system: system }), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (!d.results.length) { box.innerHTML = '<p class="text-muted small">' + _t('Nothing found on IGDB for this system.') + '</p>'; return; }
			box.innerHTML = '';
			d.results.forEach(function (g) {
				var row = document.createElement('div');
				row.className = 'd-flex gap-2 align-items-start border-top py-2';
				row.innerHTML = (g.cover ? '<img src="' + gmEsc(g.cover) + '" alt="" referrerpolicy="no-referrer" style="width:56px" class="rounded">' : '<div style="width:56px"></div>') +
					'<div class="flex-grow-1 small"><div class="fw-semibold">' + gmEsc(g.name) + (g.year ? ' (' + g.year + ')' : '') + '</div>' +
					'<div class="text-muted" style="display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden">' + gmEsc(g.summary) + '</div></div>' +
					'<button type="button" class="btn btn-sm btn-outline-primary text-nowrap"><i class="fa-solid fa-bullseye me-1"></i>' + _t('Want') + '</button>';
				row.querySelector('button').addEventListener('click', function () {
					var b = this;
					gmPost('/api/admin/games/wanted/add', { group: gmGroup, system: system, igdb_id: String(g.id), title: g.name, year: String(g.year || 0), cover: g.cover || '' })
						.then(function (r) {
							b.disabled = true;
							b.innerHTML = '<i class="fa-solid fa-check me-1"></i>' + (r.added ? _t('Wanted') : _t('Already wanted'));
							var box = document.getElementById('gmWantedBox');
							if (box && box.open) { htmx.ajax('GET', '/api/admin/games/wanted?group=' + encodeURIComponent(gmGroup), '#gmWanted'); }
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
		gmPost('/api/admin/games/unpack/' + id, {}).then(function () {
			if (b) { b.disabled = true; b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Unpacking…'); }
			(function poll() {
				setTimeout(function () {
					fetch('/api/admin/games/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
						if (d.running) { poll(); return; }
						var u = d.unpack || {};
						if (typeof showToaster === 'function') { showToaster(u.error ? 'error' : 'success', u.error || _t('Unpacked')); } else if (u.error) { alert(u.error); }
						htmx.trigger('#gmForm', 'change');
						gmOpen(id);
					}).catch(poll);
				}, 2000);
			})();
		}).catch(function (e) { alert(e.message); });
	};
	var msg = _t('Unpack this game? Its zip is unpacked into a folder of the same name and then deleted; the folder is scanned as one game.');
	if (typeof confirmAction === 'function') { confirmAction(_t('Unpack game'), msg, go, { confirmLabel: _t('Unpack') }); } else if (confirm(msg)) { go(); }
}

function gmScan() {
	var b = document.getElementById('gmScanBtn');
	gmPost('/api/admin/games/scan', {}).then(function () {
		b.disabled = true;
		b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Scanning…');
		(function poll() {
			setTimeout(function () {
				fetch('/api/admin/games/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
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
