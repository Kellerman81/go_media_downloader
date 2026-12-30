package api

// photosCSS and photosJS are the grid and viewer of the Photos page, also
// used by the share page of pictures. The page sets phBase (URL prefix of
// thumb/view/grid/info/original), phAdmin, phEdit, phDownload, phCsrf and phGroup.
const photosCSS = `
.ph-grid{--ph:150px;display:grid;grid-template-columns:repeat(auto-fill,minmax(var(--ph),1fr));gap:4px}
.ph-count{grid-column:1/-1}
.ph-note-title{font-size:.75rem;text-transform:uppercase;letter-spacing:.03em;opacity:.65;margin-top:.5rem}
.ph-note{margin:.25rem 0 .5rem}
.ph-note-text{white-space:pre-wrap;overflow-wrap:anywhere}
.ph-diary-grid{--ph:110px}
.ph-diary-one{width:14rem;max-width:100%;grid-template-columns:1fr}
.ph-diary-hidden{opacity:.4}
.ph-albums{display:grid;grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:.75rem}
.ph-album-card img,.ph-album-empty{aspect-ratio:4/3;object-fit:cover;width:100%}
.ph-album-empty{display:flex;align-items:center;justify-content:center;font-size:2rem;opacity:.3;background:rgba(127,127,127,.15)}
.ph-geo{height:min(60vh,34rem);isolation:isolate}
.ph-geo-icon{background:none;border:0}
.ph-geo-m{width:100%;height:100%;border-radius:.4rem;overflow:hidden;border:2px solid #fff;box-shadow:0 1px 4px rgba(0,0,0,.5);position:relative;background:#333}
.ph-geo-m img{width:100%;height:100%;object-fit:cover;display:block}
.ph-geo-m span{position:absolute;right:2px;bottom:2px;background:rgba(0,0,0,.75);color:#fff;font-size:11px;line-height:1.3;padding:0 4px;border-radius:.5rem}
.ph-filter-sel{width:auto;max-width:14rem;flex:0 1 auto}
@media (max-width:767px){.ph-filter-sel{max-width:100%;flex:1 1 45%}#phForm .card-body{padding:.6rem}#phForm:not(.gmd-t-open) .ph-tools-row>:not(#phAt){display:none!important}#phForm:not(.gmd-t-open) .ph-tools-row:has(#phAt.d-none){display:none!important}}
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
.ph-photo-scroll{position:absolute;inset:0;display:flex;overflow:hidden}
.ph-photo-frame{position:relative;flex:none;margin:auto;overflow:hidden}
.ph-img{position:absolute;top:50%;left:50%;max-width:none;user-select:none;cursor:zoom-in}
.ph-stage.ph-zoomed .ph-photo-scroll{overflow:auto}
.ph-stage.ph-zoomed .ph-img{cursor:zoom-out}
.ph-video{position:absolute;inset:0;width:100%;height:100%;object-fit:contain;background:#000}
.ph-video.ph-vwait{opacity:0;pointer-events:none}
.ph-kind{position:absolute;left:6px;bottom:6px;color:#fff;font-size:.7rem;font-weight:600;letter-spacing:.04em;background:rgba(0,0,0,.55);
 border-radius:.25rem;padding:.05rem .35rem;text-shadow:0 0 2px #000}
.ph-viewer .ph-top .ph-livebtn{font-size:.7rem;font-weight:700;letter-spacing:.05em}
.ph-frames{position:absolute;left:50%;bottom:1rem;transform:translateX(-50%);width:min(48rem,calc(100% - 1.5rem));display:flex;align-items:center;
 gap:.5rem;padding:.6rem .75rem;border-radius:.5rem;background:rgba(20,22,26,.85);color:#fff;font-size:.85rem;z-index:2}
.ph-frames .ph-tbtn{color:#fff;border:1px solid rgba(255,255,255,.35)}
.ph-frames .form-range{flex:1 1 8rem;min-width:5rem}
.ph-framelabel{white-space:nowrap;font-variant-numeric:tabular-nums}
.ph-loading{position:absolute;top:50%;left:50%;margin:-1rem 0 0 -1rem}
.ph-nav{position:absolute;top:50%;transform:translateY(-50%);background:rgba(0,0,0,.35);color:#fff;border:0;width:3rem;height:5rem;font-size:1.5rem;opacity:.55}
.ph-nav:hover,.ph-nav:focus-visible{opacity:1}
.ph-prev{left:0;border-radius:0 .4rem .4rem 0}.ph-next{right:0;border-radius:.4rem 0 0 .4rem}
.ph-top{position:absolute;top:0;left:0;right:0;display:flex;justify-content:space-between;align-items:center;gap:.5rem;padding:.5rem .75rem;
 background:linear-gradient(rgba(0,0,0,.65),rgba(0,0,0,0));color:#fff}
.ph-title{min-width:0;font-size:.9rem}
.ph-viewer .ph-top .ph-tbtn{background:rgba(20,22,26,.72);color:#fff;border:1px solid rgba(255,255,255,.35);box-shadow:0 1px 4px rgba(0,0,0,.5);
 min-width:2.1rem}
.ph-viewer .ph-top .ph-tbtn.text-info{color:#6ec1ff!important}
.ph-topvotes:not(.d-none),.ph-topvotes .ph-votes{display:inline-flex}
.ph-viewer .ph-top .ph-tbtn.ph-cast.active{background:var(--bs-primary,#3b7ddd);border-color:var(--bs-primary,#3b7ddd)}
.ph-viewer .ph-top .ph-tbtn:hover,.ph-viewer .ph-top .ph-tbtn:focus-visible{background:rgba(0,0,0,.92);color:#fff;border-color:#fff}
.ph-info{flex:0 0 22rem;max-width:90vw;background:#1c1f23;color:#dee2e6;overflow-y:auto;padding:1rem 1rem 2rem;font-size:.875rem}
.ph-fxpane{flex:0 0 22rem;max-width:90vw;background:#1c1f23;color:#dee2e6;overflow-y:auto;padding:1rem 1rem 2rem}
.ph-info dt{color:#adb5bd;font-weight:400;font-size:.75rem;text-transform:uppercase;letter-spacing:.03em;margin-top:.6rem}
.ph-info dd{margin:0}
.ph-info .ph-minimap{width:100%;height:200px;border-radius:.375rem;margin-top:.4rem;isolation:isolate;overflow:hidden;background:#2b3035}
.ph-minimap-in{width:100%;height:100%}
.ph-info.ph-wait{opacity:.55;pointer-events:none}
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
@media (max-width:767px){.ph-frames{flex-wrap:wrap;justify-content:center}.ph-frames .form-range{flex-basis:60%}.ph-viewer{flex-direction:column}.ph-info,.ph-fxpane{flex:0 0 45%;max-width:none}.ph-nav{width:2.25rem;height:4rem}}
` + photoMarkdownCSS + mediaFxCSS + photoEditorCSS

const photosJS = `
var phBase = window.phBase || '/photos';
var ph = { i: -1, tiles: [], timer: null, selecting: false, rotations: new Map(), pics: new Map(), ready: Promise.resolve() };

function phStore(k, v) {
	try { if (v === undefined) { return localStorage.getItem(k); } localStorage.setItem(k, v); } catch (e) { return null; }
}

function phTiles() { return Array.prototype.slice.call(document.querySelectorAll('.ph-grid .ph-tile')); }

// Month, week and day headings in the page's language.
function phMonths(root) {
	var lang = document.documentElement.lang || undefined;
	var day = function (s) { var p = s.split('-'); return new Date(+p[0], +p[1] - 1, +p[2]); };
	(root || document).querySelectorAll('.ph-month-head:not([data-done])').forEach(function (h) {
		try {
			if (h.dataset.day) {
				h.textContent = day(h.dataset.day).toLocaleDateString(lang, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
			} else if (h.dataset.week) {
				var a = day(h.dataset.week), b = new Date(a.getFullYear(), a.getMonth(), a.getDate() + 6);
				h.textContent = _tf('Week %d', +h.dataset.weeknum) + ' · ' + a.toLocaleDateString(lang, { day: 'numeric', month: 'short' }) +
					' – ' + b.toLocaleDateString(lang, { day: 'numeric', month: 'short', year: 'numeric' });
			} else {
				var p = (h.dataset.month || '').split('-');
				if (p.length === 2) { h.textContent = new Date(+p[0], +p[1] - 1, 1).toLocaleDateString(lang, { month: 'long', year: 'numeric' }); }
			}
		} catch (e) { /* keep */ }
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
	phCastLoad();
	v.querySelector('.ph-close').focus();
	return false;
}

function phClose() {
	phPlay(false);
	phVideoStop();
	document.getElementById('phViewer').classList.add('d-none');
	document.body.classList.remove('ph-open');
	var t = ph.tiles[ph.i];
	if (t) { t.focus(); t.scrollIntoView({ block: 'nearest' }); }
	ph.i = -1;
}

// Use the rotated dimensions for the fit and the scrollable image bounds.
function phFitPicture(v) {
	var stage = v.querySelector('.ph-stage');
	var img = stage.querySelector('.ph-img'), frame = stage.querySelector('.ph-photo-frame');
	if (!img.complete || !img.naturalWidth || !stage.clientWidth || !stage.clientHeight) { return; }
	var tile = ph.tiles[ph.i];
	var turn = tile ? ph.rotations.get(tile.dataset.id) || 0 : 0;
	var sideways = turn % 2 !== 0;
	var w = sideways ? img.naturalHeight : img.naturalWidth;
	var h = sideways ? img.naturalWidth : img.naturalHeight;
	// The thumbnail and the screen-size picture stand for a bigger one: they
	// get its size on the screen.
	var real = (tile && +tile.dataset.px) || (img.dataset.thumb ? 1e5 : 0), up = real ? real / Math.max(w, h) : 1;
	var scale = stage.classList.contains('ph-zoomed') && !(img.dataset.thumb && real === 1e5) ? up :
		Math.min(up, stage.clientWidth / w, stage.clientHeight / h);
	frame.style.width = w * scale + 'px';
	frame.style.height = h * scale + 'px';
	img.style.width = img.naturalWidth * scale + 'px';
	img.style.height = img.naturalHeight * scale + 'px';
	img.style.transform = 'translate(-50%, -50%) rotate(' + (turn * 90) + 'deg) ' + mfxTransform(ph.fx || mfxValues(null));
	phFxApply();
}

// phFxApply puts the account's filters of the shown picture (ph.fx) on
// the picture and the video; the transform goes with phFitPicture.
function phFxApply() {
	var v = ph.fx || mfxValues(null), viewer = document.getElementById('phViewer');
	var filter = mfxFilter(v, 'phFxSvg');
	viewer.querySelector('.ph-img').style.filter = filter;
	var vid = viewer.querySelector('video.ph-video');
	if (vid) { vid.style.filter = filter; vid.style.transform = mfxTransform(v); }
	viewer.querySelector('.ph-fxbtn').classList.toggle('text-info', !mfxPart(v, 'f') || !mfxPart(v, 't'));
}

// phFxLoad reads the account's filters of the shown picture.
function phFxLoad(id) {
	ph.fx = mfxValues(null);
	phFxPanel();
	if (!window.phCsrf) { return; }
	fetch(phBase + '/fx/' + id, { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : {}; })
		.then(function (j) {
			var t = ph.tiles[ph.i];
			if (!t || t.dataset.id !== String(id)) { return; }
			ph.fx = mfxValues(j);
			phFitPicture(document.getElementById('phViewer'));
			phFxApply();
			phFxPanel();
		})
		.catch(function () { /* none */ });
}

// phFxPanel shows the filters of the shown picture in the side pane.
function phFxPanel() {
	var pane = document.querySelector('#phViewer .ph-fxpane'), t = ph.tiles[ph.i];
	if (!pane || pane.classList.contains('d-none') || !t) { return; }
	var id = t.dataset.id, img = document.querySelector('#phViewer .ph-img');
	var save = mfxSaver(function () { return phBase + '/fx/' + id; }, function () { return {}; });
	pane.innerHTML = '';
	pane.appendChild(mfxPanel(ph.fx, function (v) { ph.fx = v; phFitPicture(document.getElementById('phViewer')); save(v); },
		function (r) { return mfxFit(img.clientWidth, img.clientHeight, r); },
		window.phEdit && t.dataset.video !== '1' ? '<button type="button" class="btn btn-sm btn-primary ph-fxsave"><i class="fa-solid fa-floppy-disk me-1"></i>' + _t('Save as a new picture') + '</button>' : ''));
	var b = pane.querySelector('.ph-fxsave');
	if (b) { b.addEventListener('click', function () { phFxSaveNew(b); }); }
}

// phFxSaveNew draws the original with the filters, the rotation and the
// aspect (not the zoom) and stores it as a new picture next to it.
function phFxSaveNew(btn) {
	var t = ph.tiles[ph.i], id = t.dataset.id, v = mfxValues(ph.fx), shown = document.querySelector('#phViewer .ph-img');
	var src = new Image();
	var draw = function () {
		var nw = src.naturalWidth, nh = src.naturalHeight;
		var c = document.createElement('canvas'), ctx = c.getContext('2d');
		if (!('filter' in ctx)) { phNotify('error', _t('This browser can’t draw filters: use Chrome, Edge or Firefox.')); btn.disabled = false; return; }
		// Blur is set for the picture on the screen; the original is bigger.
		v.blur = v.blur * nw / Math.max(1, shown.clientWidth);
		var rad = ((ph.rotations.get(id) || 0) * 90 + v.rotate) * Math.PI / 180, sx = 1 + v.aspect / 100;
		var w = nw * sx, cos = Math.abs(Math.cos(rad)), sin = Math.abs(Math.sin(rad));
		c.width = Math.round(w * cos + nh * sin);
		c.height = Math.round(w * sin + nh * cos);
		ctx.fillStyle = '#000';
		ctx.fillRect(0, 0, c.width, c.height);
		ctx.filter = mfxFilter(v, 'phFxSvg') || 'none';
		ctx.translate(c.width / 2, c.height / 2);
		ctx.rotate(rad);
		ctx.scale(sx, 1);
		ctx.drawImage(src, -nw / 2, -nh / 2);
		c.toBlob(function (blob) {
			var fd = new FormData();
			fd.append('file', blob, 'edited.jpg');
			fetch(phBase + '/fx/' + id + '/save', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': window.phCsrf }, body: fd })
				.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); })
				.then(function (j) { phNotify('success', _tf('Saved as %s', j.name)); })
				.catch(function (e) { phNotify('error', e.message); })
				.then(function () { btn.disabled = false; });
		}, 'image/jpeg', 0.92);
	};
	btn.disabled = true;
	src.onload = draw;
	// A format the browser can't show (HEIC, RAW): the viewer's picture.
	src.onerror = function () { src.onerror = null; src.src = t.getAttribute('href'); };
	src.src = phBase + '/original/' + id + '?edit=1';
}

function phRotate(v, direction) {
	var tile = ph.tiles[ph.i];
	if (!tile) { return; }
	var next = ((ph.rotations.get(tile.dataset.id) || 0) + direction + 4) % 4;
	if (next) { ph.rotations.set(tile.dataset.id, next); }
	else { ph.rotations.delete(tile.dataset.id); }
	phFitPicture(v);
}

// phAlwaysFull: the account wants the original right away (photo_full).
function phAlwaysFull() { return (window.gmdSettings || {}).photo_full === '1'; }

// phFullURL is the original of a tile's picture.
function phFullURL(t) {
	var href = t.getAttribute('href');
	return href + (href.indexOf('?') < 0 ? '?' : '&') + 'full=1';
}

// phPic loads a tile's picture for the viewer, once while it is near.
function phPic(t) {
	var p = ph.pics.get(t.dataset.id);
	if (!p || (p.complete && !p.naturalWidth)) {
		p = new Image();
		p.src = t.dataset.full === '1' && phAlwaysFull() ? phFullURL(t) : t.getAttribute('href');
		ph.pics.set(t.dataset.id, p);
	}
	return p;
}

// phFull loads the original of the picture zoomed in to.
function phFull(v) {
	var t = ph.tiles[ph.i], img = v.querySelector('.ph-img');
	if (!t || t.dataset.full !== '1' || phAlwaysFull() || ph.full === t.dataset.id) { return; }
	var full = new Image();
	full.onload = function () { if (ph.i >= 0 && ph.tiles[ph.i] === t) { ph.full = t.dataset.id; delete img.dataset.thumb; img.src = full.src; } };
	full.src = phFullURL(t);
}

function phShow(i) {
	ph.tiles = phTiles();
	if (i < 0 || i >= ph.tiles.length) { return; }
	ph.i = i;
	var t = ph.tiles[i], v = document.getElementById('phViewer'), img = v.querySelector('.ph-img'), spin = v.querySelector('.ph-loading');
	v.querySelector('.ph-stage').classList.remove('ph-zoomed');
	var scroller = v.querySelector('.ph-photo-scroll');
	scroller.scrollTop = scroller.scrollLeft = 0;
	v.querySelector('.ph-photo-frame').style.width = '0px';
	spin.classList.remove('d-none');
	phVideoStop();
	var video = t.dataset.video === '1', shown = function () { return ph.i >= 0 && ph.tiles[ph.i] === t; };
	// Pictures left behind stop loading.
	var near = [t, ph.tiles[i - 1], ph.tiles[i + 1]].filter(Boolean).map(function (n) { return n.dataset.id; });
	ph.pics.forEach(function (p, id) { if (near.indexOf(id) < 0) { p.onload = p.onerror = null; if (!p.complete) { p.src = ''; } ph.pics.delete(id); } });
	ph.full = '';
	img.onload = function () { phFitPicture(v); };
	img.onerror = null;
	// ph.ready: the picture is there (or failed). What takes bandwidth from it
	// waits: the neighbours, a live photo's clip and the map.
	ph.ready = new Promise(function (done) {
		var thumb = t.querySelector('img'), pic = video ? null : phPic(t);
		var show = function () {
			if (shown()) {
				spin.classList.add('d-none');
				if (ph.full !== t.dataset.id) { delete img.dataset.thumb; img.src = pic.src; phFitPicture(v); }
			}
			done();
		};
		if (pic && pic.complete && pic.naturalWidth) { show(); return; }
		// The grid's small picture until then.
		img.dataset.thumb = '1';
		img.src = thumb ? thumb.src : '';
		phFitPicture(v);
		if (!pic) { done(); return; }
		pic.onload = show;
		pic.onerror = function () {
			ph.pics.delete(t.dataset.id);
			if (shown()) {
				spin.classList.add('d-none');
				if (window.gmdMediaError) { gmdMediaError('photos', 'picture', t.dataset.id, 'viewer picture did not load'); }
			}
			done();
		};
	});
	if (video) {
		phVideoOpen(t.dataset.id, phAutoplay());
	} else if (t.dataset.live === '1' && phAutoplay()) {
		ph.ready.then(function () { if (shown() && !phVideoEl().getAttribute('src')) { phVideoShow(phBase + '/live/' + t.dataset.id, false, true); } });
	}
	v.querySelector('.ph-livebtn').classList.toggle('d-none', t.dataset.live !== '1');
	v.querySelector('.ph-framebtn').classList.toggle('d-none', t.dataset.live !== '1' || !window.phEdit);
	v.querySelectorAll('.ph-rotate-left,.ph-rotate-right').forEach(function (b) { b.classList.toggle('d-none', video); });
	v.querySelector('.ph-title').textContent = phFmtDate(t.dataset.taken) + '  ·  ' + (i + 1) + ' / ' + ph.tiles.length;
	v.querySelector('.ph-prev').classList.toggle('invisible', i === 0);
	v.querySelector('.ph-next').classList.toggle('invisible', i === ph.tiles.length - 1 && !document.querySelector('.ph-more'));
	var dl = v.querySelector('.ph-download');
	dl.classList.toggle('d-none', !window.phDownload);
	dl.href = phBase + '/original/' + t.dataset.id;
	// Favorites are the account's own (none on a share link).
	v.querySelector('.ph-favbtn').classList.toggle('d-none', !window.phCsrf);
	v.querySelector('.ph-sharebtn').classList.toggle('d-none', !window.phCanShare);
	v.querySelector('.ph-favbtn').classList.toggle('text-warning', !!t.querySelector('.ph-fav'));
	v.querySelector('.ph-infobtn').classList.toggle('d-none', !!window.phNoInfo);
	v.querySelector('.ph-delbtn').classList.toggle('d-none', t.dataset.del !== '1');
	// The neighbours load ahead; near the end the grid loads more.
	// A live photo's clip is converted when first played (1-3 s): the
	// neighbours' clips convert now, in the background.
	ph.ready.then(function () {
		if (!shown()) { return; }
		[ph.tiles[i + 1], ph.tiles[i - 1]].forEach(function (n) {
			if (!n) { return; }
			if (n.dataset.video !== '1') { phPic(n); }
			if (n.dataset.live === '1' && !n.dataset.warm) { n.dataset.warm = '1'; fetch(phBase + '/live/' + n.dataset.id + '?warm=1').catch(function () {}); }
		});
	});
	if (i >= ph.tiles.length - 4) { var more = document.querySelector('.ph-more'); if (more && window.htmx) { htmx.trigger(more, 'phMore'); } }
	if (!v.querySelector('.ph-info').classList.contains('d-none') && !window.phNoInfo) { phInfo(); } else { phTopLoad(); }
	v.querySelector('.ph-fxbtn').classList.toggle('d-none', !window.phCsrf);
	v.querySelector('.ph-editbtn').classList.toggle('d-none', !window.phEdit || t.dataset.video === '1');
	phFxLoad(t.dataset.id);
	phCastShow();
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
	// A video plays to its end first (it goes on when it ends).
	ph.timer = on ? setInterval(function () { if (!phVideoPlaying()) { phStep(1); } }, Math.max(2, +((window.gmdSettings || {}).photo_slide_seconds || 5)) * 1000) : null;
	if (b) { b.className = 'fa-solid ' + (on ? 'fa-pause' : 'fa-play'); }
}

// ---- Chromecast ----
// Google's Cast SDK (Chrome and Edge, only on HTTPS pages) loads when the
// viewer opens; its button shows while a Chromecast is in the network.
// While a session runs, every picture the viewer shows (arrows, slideshow)
// is shown on the device too, from a URL signed for it (HandlePhotoCast).
var phCast = { ctx: null, loading: false, want: '' };

function phCastLoad() {
	if (!window.phCsrf || phCast.loading || !window.isSecureContext || !window.chrome) { return; }
	phCast.loading = true;
	if (window.cast && cast.framework) { phCastInit(); return; }
	window.__onGCastApiAvailable = function (ok) { if (ok) { phCastInit(); } };
	var s = document.createElement('script');
	s.src = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';
	s.async = true;
	document.head.appendChild(s);
}

function phCastInit() {
	var fw = cast.framework, ctx = fw.CastContext.getInstance();
	ctx.setOptions({ receiverApplicationId: chrome.cast.media.DEFAULT_MEDIA_RECEIVER_APP_ID, autoJoinPolicy: chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED });
	phCast.ctx = ctx;
	ctx.addEventListener(fw.CastContextEventType.CAST_STATE_CHANGED, phCastButton);
	ctx.addEventListener(fw.CastContextEventType.SESSION_STATE_CHANGED, function (e) {
		if (e.sessionState === fw.SessionState.SESSION_STARTED || e.sessionState === fw.SessionState.SESSION_RESUMED) { phCast.want = ''; phCastShow(); }
		phCastButton();
	});
	phCastButton();
	phCastShow();
}

function phCastSession() { return phCast.ctx ? phCast.ctx.getCurrentSession() : null; }

function phCastButton() {
	var b = document.querySelector('#phViewer .ph-cast');
	if (!b || !phCast.ctx) { return; }
	var s = phCastSession(), dev = s && s.getCastDevice();
	b.classList.toggle('d-none', phCast.ctx.getCastState() === cast.framework.CastState.NO_DEVICES_AVAILABLE);
	b.classList.toggle('active', !!s);
	b.title = s ? _tf('Showing on %s - click to stop', (dev && dev.friendlyName) || 'Chromecast') : _t('Show on a Chromecast');
}

function phCastToggle() {
	if (!phCast.ctx) { return; }
	if (phCastSession()) { phCast.ctx.endCurrentSession(true); return; }
	phCast.ctx.requestSession().catch(function () {});
}

// phCastShow shows the viewer's picture on the device.
function phCastShow() {
	var s = phCastSession(), t = ph.tiles[ph.i];
	if (!s || !t || ph.i < 0 || phCast.want === t.dataset.id) { return; }
	var id = t.dataset.id, i = ph.i;
	phCast.want = id;
	fetch(phBase + '/cast/' + id, { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : Promise.reject(r.status); })
		.then(function (d) {
			var sess = phCastSession();
			if (phCast.want !== id || !sess) { return; }
			var mi = new chrome.cast.media.MediaInfo((d.base || location.origin) + d.url, d.type);
			var md = new chrome.cast.media.PhotoMediaMetadata();
			md.title = phFmtDate(t.dataset.taken) + '  ·  ' + (i + 1) + ' / ' + ph.tiles.length;
			mi.metadata = md;
			return sess.loadMedia(new chrome.cast.media.LoadRequest(mi));
		})
		.catch(function () { if (phCast.want === id) { phCast.want = ''; phNotify('error', _t('The picture could not be shown on the Chromecast.')); } });
}

// ---- Videos and live photos ----
// Videos play through the player's stream (the file, or converted when the
// browser can't play it); a shared link's video is its file. A live photo
// plays its clip over the picture and shows the picture again at its end.
function phVideoURL(id) {
	return window.phCsrf ? '/library/play/picture/' + id + '/stream' : phBase + '/original/' + id + '?play=1';
}

function phVideoEl() { return document.querySelector('#phViewer .ph-video'); }

// phAutoplay: videos and live photos start when shown, unless the account
// chose to load them stopped (photo_stopped); a slideshow always plays them.
function phAutoplay() {
	return (window.gmdSettings || {}).photo_stopped !== '1' || !!ph.timer;
}

// phNeedsHLS: a browser without Media Source Extensions (the iPhone) plays
// only video it can fetch in byte ranges, not a converted stream; that goes
// there as HLS, like in the player (lpUseHLS).
function phNeedsHLS() {
	return !(window.MediaSource && MediaSource.isTypeSupported('video/mp4; codecs="avc1.640028,mp4a.40.2"')) && phPlaysHLS();
}

function phPlaysHLS() { return !!phVideoEl().canPlayType('application/vnd.apple.mpegurl'); }

// phVideoOpen shows a video of the grid.
function phVideoOpen(id, play) {
	if (window.phCsrf && phNeedsHLS()) { phVideoHLS(id, play); } else { phVideoShow(phVideoURL(id), true, play); }
}

// phVideoHLS plays a video as HLS, or the file when browsers play it as it is.
function phVideoHLS(id, play) {
	var el = phVideoEl(), spin = document.querySelector('#phViewer .ph-loading'), run = ph.vrun = (ph.vrun || 0) + 1;
	el.dataset.kind = 'video';
	el.dataset.hls = id;
	el.removeAttribute('src');
	// Within the tap that opened it, so Safari lets it start with sound later.
	el.load();
	phVideoReveal();
	spin.classList.remove('d-none');
	fetch('/library/play/picture/' + id + '/hls?direct=1', { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (ph.vrun !== run) { if (d.session) { phHLSStop(d.session); } return; }
			spin.classList.add('d-none');
			ph.hls = d.session || '';
			phVideoShow(d.url || phVideoURL(id), true, play);
		})
		.catch(function (e) {
			if (ph.vrun !== run) { return; }
			spin.classList.add('d-none');
			phNotify('error', _t('The video could not be played.') + ' ' + e.message);
		});
}

function phHLSStop(sid) { fetch('/library/play/hls/' + sid + '/stop', { credentials: 'same-origin', keepalive: true }).catch(function () {}); }

function phVideoShow(src, isVideo, play) {
	var el = phVideoEl(), v = document.getElementById('phViewer');
	el.dataset.kind = isVideo ? 'video' : 'live';
	el.controls = isVideo;
	el.src = src;
	// A live photo's picture stays until its clip plays (the playing event).
	// It isn't display:none meanwhile: Safari may not load it then.
	if (isVideo) { phVideoReveal(); } else { el.classList.add('ph-vwait'); el.classList.remove('d-none'); }
	if (play) { el.play().catch(function () {}); }
}

function phVideoReveal() {
	var v = document.getElementById('phViewer');
	phVideoEl().classList.remove('d-none', 'ph-vwait');
	v.querySelector('.ph-photo-scroll').classList.add('invisible');
	v.querySelector('.ph-loading').classList.add('d-none');
}

function phVideoStop() {
	var el = phVideoEl();
	ph.vrun = (ph.vrun || 0) + 1;
	ph.frames = null;
	document.querySelector('#phViewer .ph-frames').classList.add('d-none');
	if (ph.hls) { phHLSStop(ph.hls); ph.hls = ''; }
	if (!el || (!el.getAttribute('src') && el.classList.contains('d-none'))) { return; }
	delete el.dataset.hls;
	el.pause();
	el.removeAttribute('src');
	el.load();
	el.classList.add('d-none');
	document.querySelector('#phViewer .ph-photo-scroll').classList.remove('invisible');
}

function phVideoPlaying() {
	var el = phVideoEl();
	return !!el && !el.classList.contains('d-none') && !el.classList.contains('ph-vwait') && !el.paused && !el.ended;
}

function phLive() {
	var t = ph.tiles[ph.i];
	if (!t || t.dataset.live !== '1') { return; }
	if (phVideoPlaying()) { phVideoStop(); return; }
	if (ph.frames) { phVideoStop(); }
	phVideoShow(phBase + '/live/' + t.dataset.id, false, true);
}

// ---- A frame of a live photo as a picture of its own (admins) ----
// The clip stands still at the chosen frame; the server saves that frame
// from the original clip, which is bigger than the one shown here.
function phFramesOpen() {
	var t = ph.tiles[ph.i];
	if (!t || t.dataset.live !== '1') { return; }
	if (ph.frames) { phVideoStop(); return; }
	if (ph.timer) { phPlay(false); }
	phVideoStop();
	var run = ph.vrun, spin = document.querySelector('#phViewer .ph-loading');
	spin.classList.remove('d-none');
	fetch(phBase + '/live/' + t.dataset.id + '/frames', { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (ph.vrun !== run) { return; }
			ph.frames = { id: t.dataset.id, times: d.times, i: Math.floor(d.times.length / 2) };
			var bar = document.querySelector('#phViewer .ph-frames');
			bar.querySelector('input').max = d.times.length - 1;
			bar.classList.remove('d-none');
			// The first 'loadeddata' seeks (phFrameSeek), 'seeked' shows it.
			phVideoShow(phBase + '/live/' + t.dataset.id, false, false);
			phVideoEl().load();
			phFrameTo(ph.frames.i);
		})
		.catch(function (e) { if (ph.vrun === run) { spin.classList.add('d-none'); phNotify('error', e.message); } });
}

function phFrameTo(i) {
	var f = ph.frames, bar = document.querySelector('#phViewer .ph-frames');
	f.i = Math.max(0, Math.min(f.times.length - 1, i));
	bar.querySelector('input').value = f.i;
	bar.querySelector('.ph-framelabel').textContent = _tf('Frame %s of %s', f.i + 1, f.times.length);
	phFrameSeek();
}

// phFrameSeek goes to the middle of the chosen frame's time, so rounding
// can't end at its neighbour. One seek at a time: the next one follows.
function phFrameSeek() {
	var f = ph.frames, el = phVideoEl();
	if (!f || el.seeking || el.readyState < 2) { return; }
	var end = f.i + 1 < f.times.length ? f.times[f.i + 1] : Math.max(el.duration || 0, f.times[f.i] + 0.002);
	f.shown = f.i;
	el.currentTime = (f.times[f.i] + end) / 2;
}

function phFrameSave() {
	var f = ph.frames, btn = document.querySelector('#phViewer .ph-framesave');
	if (!f || btn.disabled) { return; }
	btn.disabled = true;
	phPost(phBase + '/live/' + f.id + '/frame', { frame: f.i })
		.then(function (d) { phNotify('success', _tf('Saved as %s', d.name)); })
		.catch(function (e) { phNotify('error', e.message); })
		.then(function () { btn.disabled = false; });
}

function phEsc(s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; }

// phMap is OpenStreetMap's embedded map around a position, with a marker.
// phMiniMap shows the picture's position on a small map in the details
// (the tiles come through the server: see HandlePhotoTile). It is made once
// and moves to the next picture's position, so tiles it has are not loaded
// again.
var phMini = null;
function phMiniMap(el, lat, lon) {
	Promise.all([phLeaflet(), ph.ready]).then(function (r) {
		var L = r[0];
		if (!el.isConnected) { return; }
		if (!phMini) {
			var box = document.createElement('div');
			box.className = 'ph-minimap-in';
			el.appendChild(box);
			phMini = { box: box, map: L.map(box, { zoomControl: true, attributionControl: true, scrollWheelZoom: false }).setView([lat, lon], 14) };
			L.tileLayer('/photos/tile/{z}/{x}/{y}.png', { maxZoom: 19, attribution: '&copy; OpenStreetMap' }).addTo(phMini.map);
			phMini.marker = L.marker([lat, lon], { keyboard: false }).addTo(phMini.map);
			return;
		}
		el.appendChild(phMini.box);
		phMini.map.invalidateSize({ animate: false });
		phMini.marker.setLatLng([lat, lon]);
		phMini.map.setView([lat, lon], 14, { animate: false });
	}).catch(function () { el.remove(); });
}

function phInfo() {
	var t = ph.tiles[ph.i], box = document.querySelector('#phViewer .ph-info');
	if (!t || window.phNoInfo) { return; }
	// The last picture's details stay, dimmed, until the new ones are there.
	if (box.firstElementChild) { box.classList.add('ph-wait'); } else { box.innerHTML = '<div class="spinner-border spinner-border-sm"></div>'; }
	phTopVotes(0, null);
	var id = t.dataset.id;
	fetch(phBase + '/info/' + id, { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) {
			if (!ph.tiles[ph.i] || ph.tiles[ph.i].dataset.id !== String(d.id)) { return; }
			box.classList.remove('ph-wait');
			var rows = [];
			var add = function (label, html) { if (html) { rows.push('<dt>' + label + '</dt><dd>' + html + '</dd>'); } };
			add(_t('Taken'), phEsc(phFmtDate(d.taken)) + (d.takenSource === 'file' ? ' <span class="text-warning small">(' + _t('file date') + ')</span>' :
				d.takenSource === 'name' ? ' <span class="small text-muted">(' + _t('from the file name') + ')</span>' : ''));
			add(_t('Place'), (d.place ? phEsc(d.place) + (d.country ? ', ' + phEsc(d.country) : '') : '') +
				(d.lat != null ? ' <a target="_blank" rel="noopener" href="https://www.openstreetmap.org/?mlat=' + d.lat + '&mlon=' + d.lon + '#map=14/' + d.lat + '/' + d.lon + '">' +
					'<i class="fa-solid fa-map-location-dot"></i> ' + _t('Map') + '</a>' : '') +
				(d.locationManual ? ' <span class="small text-muted">(' + _t('set by hand') + ')</span>' : '') +
				(window.phAdmin ? ' <a href="#" class="ph-setplace small text-nowrap"><i class="fa-solid fa-location-dot me-1"></i>' + _t('Set the place…') + '</a>' : ''));
			if (d.lat != null) { rows.push('<dd class="ph-map"><div class="ph-minimap" role="img" aria-label="' + phAttr(_t('Map')) + '"></div></dd>'); }
			add(_t('Camera'), phEsc([d.camera, d.lens].filter(Boolean).join(' · ')));
			add(_t('Size'), d.width ? d.width + ' × ' + d.height + ' · ' + (d.size / 1048576).toFixed(1) + ' MB' : '');
			add(_t('Folder'), d.folder ? (window.phFilterable !== false ? '<a href="#" class="ph-filter" data-k="folder" data-v="' + phEsc(d.folder) + '">' + phEsc(d.folder) + '</a>' : phEsc(d.folder)) : '');
			add(_t('File'), phEsc(d.path || d.name));
			if (d.uploader) { add(_t('Uploaded by'), phEsc(d.uploader)); }
			if (window.phAdmin && d.publicHidden != null) {
				add(_t('Public albums'), '<label class="form-check form-switch mb-0"><input class="form-check-input ph-pubhide" type="checkbox"' +
					(d.publicHidden ? ' checked' : '') + '> ' + _t('Hidden from the public albums') + '</label>');
			}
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
						'<img src="/photos/face/' + f.id + '" alt="" loading="lazy">' +
						'<input class="form-control form-control-sm" name="name" list="phFaceNames" maxlength="100" value="' + phEsc(f.name) +
						'" placeholder="' + _t('Who is this?') + '" aria-label="' + _t('Name of the person') + '"></form>';
				}).join('') + '</div><datalist id="phFaceNames">' +
					(d.names || []).map(function (n) { return '<option value="' + phEsc(n) + '">'; }).join('') + '</datalist>');
			}
			var form = window.phAdmin ? '<form class="ph-tagform d-flex gap-1 mt-3"><select class="form-select form-select-sm w-auto" name="kind">' +
				'<option value="tag">' + _t('Tag') + '</option><option value="person">' + _t('Person') + '</option></select>' +
				'<input class="form-control form-control-sm" name="value" required maxlength="100" placeholder="' + _t('Add…') + '" aria-label="' + _t('Add a tag or person') + '">' +
				'<button class="btn btn-sm btn-primary" type="submit"><i class="fa-solid fa-plus"></i></button></form>' : '';
			var notes = '';
			if (d.notes) {
				notes = '<div class="ph-notesec mt-3"><div class="fw-semibold small mb-1"><i class="fa-solid fa-book-open me-1"></i>' + _t('Notes') + '</div>' +
					phNotesHTML('picture', String(d.id), d.notes.picture, _t('This picture')) +
					(d.notes.dayRef ? phNotesHTML('day', d.notes.dayRef, d.notes.day, _t('This day')) : '') +
					(d.notes.folderRef ? phNotesHTML('folder', d.notes.folderRef, d.notes.folder, _tf('Folder %s', d.notes.folderRef)) : '') + '</div>';
			}
			box.innerHTML = '<dl class="mb-0">' + rows.join('') + '</dl>' + (d.feedback ? phFeedbackHTML(d.feedback) : '') + form + notes + (d.public ? phPublicHTML(d.public) : '');
			if (d.public) { phPublicBind(box, id, d.public); }
			phTopVotes(d.id, d.public || null);
			var ph_ = box.querySelector('.ph-pubhide');
			if (ph_) {
				ph_.addEventListener('change', function () {
					phPost('/photos/publichide', { id: id, hidden: ph_.checked ? '1' : '0' })
						.then(function () { phNotify('success', _t('Saved')); })
						.catch(function (e) { phNotify('error', e.message); });
				});
			}
			box.querySelectorAll('.ph-chip-x').forEach(function (b) {
				b.addEventListener('click', function () { phTagPost([id], b.dataset.k, b.dataset.v, true).then(phInfo); });
			});
			var mini = box.querySelector('.ph-minimap');
			if (mini) { phMiniMap(mini, d.lat, d.lon); }
			var sp = box.querySelector('.ph-setplace');
			if (sp) {
				sp.addEventListener('click', function (e) {
					e.preventDefault();
					phPlaceDialog([id], d.lat != null ? { lat: d.lat, lon: d.lon } : null, d.locationManual, phInfo);
				});
			}
			box.querySelectorAll('.ph-filter').forEach(function (a) {
				a.addEventListener('click', function (e) { e.preventDefault(); phFilterBy(a.dataset.k, a.dataset.v); });
			});
			box.querySelectorAll('.ph-face').forEach(function (ff) {
				ff.addEventListener('submit', function (e) { e.preventDefault(); });
				var in_ = ff.querySelector('input');
				in_.addEventListener('change', function () {
					phPost('/photos/facename', { id: ff.dataset.id, name: in_.value.trim() })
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
		.catch(function (e) {
			if (!ph.tiles[ph.i] || ph.tiles[ph.i].dataset.id !== id) { return; }
			box.classList.remove('ph-wait');
			box.textContent = e.message;
		});
}

// ---- Public albums: likes and comments ----
function phPublicHTML(p) {
	var lang = document.documentElement.lang || undefined;
	var list = p.comments.map(function (c) {
		var when = '';
		try { when = new Date(c.when).toLocaleDateString(lang, { day: 'numeric', month: 'short', year: 'numeric' }); } catch (e) { /* none */ }
		return '<div class="ph-note"><div class="ph-note-text ph-md">' + phMd(c.text) + '</div><div class="small text-muted">' + phEsc(c.name) + ' · ' + phEsc(when) + '</div></div>';
	}).join('');
	// Group galleries (p.name): comments under the visitor's name.
	return '<div class="ph-public mt-3"><div class="ph-pubvotes">' + phVotesHTML(p, false) + '</div>' +
		'<div class="fw-semibold small mt-3 mb-1"><i class="fa-solid fa-comments me-1"></i>' + _tf('Comments (%d)', p.comments.length) + '</div>' + list +
		'<form class="ph-comform mt-2">' +
		(p.name ? '' : '<input class="form-control form-control-sm mb-1" name="name" required maxlength="60" placeholder="' + phAttr(_t('Your name')) + '" aria-label="' + phAttr(_t('Your name')) + '">') +
		'<textarea class="form-control form-control-sm mb-1" name="text" required maxlength="1000" rows="2" placeholder="' + phAttr(_t('Write a comment…')) + '" aria-label="' + phAttr(_t('Comment')) + '"></textarea>' +
		'<input name="website" tabindex="-1" autocomplete="off" aria-hidden="true" style="position:absolute;left:-9999px;width:1px;height:1px">' +
		'<button class="btn btn-sm btn-primary" type="submit">' + _t('Send') + '</button></form></div>';
}

// phFeedbackHTML shows the library what visitors of public albums,
// galleries and share links left on the picture; admins delete comments.
function phFeedbackHTML(f) {
	var lang = document.documentElement.lang || undefined;
	var list = f.comments.map(function (c) {
		var when = '';
		try { when = new Date(c.when).toLocaleDateString(lang, { day: 'numeric', month: 'short', year: 'numeric' }); } catch (e) { /* none */ }
		var src = c.source ? (c.link ? '<a href="' + phAttr(c.link) + '" target="_blank" rel="noopener">' + phEsc(c.source) + '</a>' : phEsc(c.source)) : '';
		return '<div class="ph-note"><div class="ph-note-text ph-md">' + phMd(c.text) + '</div><div class="small text-muted">' + phEsc(c.name) + ' · ' + phEsc(when) +
			(src ? ' · ' + src : '') +
			(window.phAdmin ? '<button type="button" class="btn btn-link btn-sm p-0 ms-2 align-baseline text-danger ph-fbdel" data-id="' + c.id + '">' + _t('Delete') + '</button>' : '') +
			'</div></div>';
	}).join('');
	return '<div class="ph-feedback my-3"><div class="fw-semibold small mb-1"><i class="fa-solid fa-users me-1"></i>' + _t('From visitors') + '</div>' +
		'<div class="small mb-2"><i class="fa-regular fa-thumbs-up me-1"></i>' + f.likes + '<i class="fa-regular fa-thumbs-down ms-3 me-1"></i>' + f.dislikes + '</div>' +
		(f.comments.length ? '<div class="small text-muted mb-1">' + _tf('Comments (%d)', f.comments.length) + '</div>' + list : '') + '</div>';
}

// phVotesHTML draws the like and dislike buttons, for the details panel or
// the viewer's top row (top).
function phVotesHTML(p, top) {
	var btn = function (v, icon, n, label) {
		var on = p.vote === v;
		return '<button type="button" class="btn btn-sm ' + (top ? 'ph-tbtn' + (on ? ' text-info' : '') : (on ? 'btn-primary' : 'btn-outline-primary')) + ' ph-vote" data-v="' + v + '" aria-pressed="' + on +
			'" title="' + phAttr(label) + '" aria-label="' + phAttr(label) + '"><i class="fa-' + (on ? 'solid' : 'regular') + ' ' + icon + ' me-1"></i><span>' + n + '</span></button>';
	};
	return '<div class="ph-votes d-flex gap-' + (top ? '1' : '2') + '">' + btn(1, 'fa-thumbs-up', p.likes || 0, _t('Like')) + btn(-1, 'fa-thumbs-down', p.dislikes || 0, _t('Dislike')) + '</div>';
}

// phTopVotes keeps the likes of the shown picture (p: null for none) in the
// top row and the details panel in step.
function phTopVotes(id, p) {
	var v = document.getElementById('phViewer'), top = v.querySelector('.ph-topvotes');
	ph.pub = p ? { id: String(id), p: p } : null;
	top.innerHTML = p ? phVotesHTML(p, true) : '';
	top.classList.toggle('d-none', !p);
	var side = v.querySelector('.ph-info .ph-pubvotes');
	if (side && p) { side.innerHTML = phVotesHTML(p, false); }
}

// phTopLoad fetches the likes for the top row while the details panel is closed.
function phTopLoad() {
	var t = ph.tiles[ph.i];
	phTopVotes(0, null);
	if (!t || !window.phInteract) { return; }
	var id = t.dataset.id;
	fetch(phBase + '/info/' + id, { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) {
			if (ph.tiles[ph.i] && ph.tiles[ph.i].dataset.id === String(d.id)) { phTopVotes(d.id, d.public || null); }
		})
		.catch(function () { /* the top row stays empty */ });
}

// phVoteClick sends a like or dislike from the top row or the details panel.
function phVoteClick(b) {
	var pub = ph.pub, t = ph.tiles[ph.i];
	if (!pub || !t || t.dataset.id !== pub.id) { return; }
	var p = pub.p;
	phPublicPost(phBase + '/vote/' + pub.id, { value: b.dataset.v, token: p.token })
		.then(function (j) { p.likes = j.likes; p.dislikes = j.dislikes; p.vote = j.vote; if (ph.pub === pub) { phTopVotes(pub.id, p); } })
		.catch(function (e) { phNotify('error', e.message); });
}

function phPublicPost(url, data) {
	var body = new URLSearchParams(data);
	return fetch(url, { method: 'POST', credentials: 'same-origin', body: body })
		.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); });
}

function phPublicBind(box, id, p) {
	var f = box.querySelector('.ph-comform');
	phMdBar(f.elements.text);
	f.addEventListener('submit', function (e) {
		e.preventDefault();
		phPublicPost(phBase + '/comment/' + id, { token: p.token, name: f.elements.name ? f.elements.name.value : '', text: f.elements.text.value, website: f.elements.website.value })
			.then(phInfo)
			.catch(function (er) { phNotify('error', er.message); });
	});
}

// ---- Notes (the photo diary) ----
function phAttr(s) { return phEsc(s).replace(/"/g, '&quot;'); }

// phNotesHTML is a list of notes on a picture, day or album with buttons to
// add, change and remove them.
function phNotesHTML(kind, ref, notes, title) {
	var lang = document.documentElement.lang || undefined;
	var list = (notes || []).map(function (n) {
		var when = '';
		try { when = new Date(n.when).toLocaleDateString(lang, { day: 'numeric', month: 'short', year: 'numeric' }); } catch (e) { /* none */ }
		return '<div class="ph-note" data-id="' + n.id + '" data-private="' + (n.private ? '1' : '') + '" data-text="' + phAttr(n.text) + '"><div class="ph-note-text ph-md">' + phMd(n.text) + '</div>' +
			'<div class="small text-muted">' + (n.private ? '<i class="fa-solid fa-lock me-1" title="' + phAttr(_t('Only you see this note')) + '" aria-label="' + phAttr(_t('Only you see this note')) + '"></i>' : '') + phEsc(n.user) + ' · ' + phEsc(when) +
			(n.edit ? '<button type="button" class="btn btn-link btn-sm p-0 ms-2 align-baseline ph-note-edit">' + _t('Edit') + '</button>' : '') +
			(n.del ? '<button type="button" class="btn btn-link btn-sm p-0 ms-2 align-baseline text-danger ph-note-del">' + _t('Delete') + '</button>' : '') +
			'</div></div>';
	}).join('');
	return '<div class="ph-notebox" data-kind="' + kind + '" data-ref="' + phAttr(ref) + '">' +
		(title ? '<div class="ph-note-title">' + phEsc(title) + '</div>' : '') + list +
		(window.phCsrf ? '<button type="button" class="btn btn-link btn-sm p-0 ph-note-add"><i class="fa-solid fa-pen me-1"></i>' + _t('Add a note') + '</button>' : '') + '</div>';
}

// phNotesDone shows the changed notes: the viewer's again, else the page.
function phNotesDone(box) {
	if (box.closest('#phViewer')) { phInfo(); } else { location.reload(); }
}

function phNoteEditor(box, note) {
	var old = box.querySelector('.ph-noteform');
	if (old) { old.remove(); }
	var f = document.createElement('form');
	f.className = 'ph-noteform my-1';
	f.innerHTML = '<textarea class="form-control form-control-sm mb-1" rows="3" maxlength="5000" required aria-label="' + _t('Note') + '"></textarea>' +
		'<div class="form-check form-check-inline small mb-1"><input class="form-check-input ph-note-private" type="checkbox" id="phNotePriv"><label class="form-check-label" for="phNotePriv"><i class="fa-solid fa-lock me-1"></i>' + _t('Only me (private note)') + '</label></div><br>' +
		'<button type="submit" class="btn btn-sm btn-primary me-1">' + _t('Save') + '</button>' +
		'<button type="button" class="btn btn-sm btn-secondary ph-note-cancel">' + _t('Cancel') + '</button>';
	var ta = f.querySelector('textarea');
	var hidden = note ? note.querySelector('.ph-note-text') : box.querySelector('.ph-note-add');
	if (note) { ta.value = note.dataset.text || ''; f.querySelector('.ph-note-private').checked = note.dataset.private === '1'; note.insertBefore(f, hidden); } else { box.insertBefore(f, hidden); }
	hidden.classList.add('d-none');
	phMdBar(ta);
	f.querySelector('.ph-note-cancel').addEventListener('click', function () { f.remove(); hidden.classList.remove('d-none'); });
	f.addEventListener('submit', function (e) {
		e.preventDefault();
		var data = note ? { id: note.dataset.id, text: ta.value } : { group: window.phGroup, kind: box.dataset.kind, ref: box.dataset.ref, text: ta.value };
		if (f.querySelector('.ph-note-private').checked) { data['private'] = '1'; }
		phPost('/photos/note', data).then(function () { phNotesDone(box); }).catch(function (err) { phNotify('error', err.message); });
	});
	ta.focus();
}

document.addEventListener('click', function (e) {
	var vb = e.target.closest && e.target.closest('#phViewer .ph-vote');
	if (vb) { phVoteClick(vb); return; }
	var fd = e.target.closest && e.target.closest('#phViewer .ph-fbdel');
	if (fd) {
		var go = function () {
			phPost('/photos/comments/' + fd.dataset.id + '/delete', {}).then(phInfo).catch(function (err) { phNotify('error', err.message); });
		};
		if (typeof confirmAction === 'function') { confirmAction(_t('Delete comment'), _t('Delete this comment?'), go, { confirmLabel: _t('Delete') }); } else if (confirm(_t('Delete this comment?'))) { go(); }
		return;
	}
	var b = e.target.closest && e.target.closest('.ph-note-add, .ph-note-edit, .ph-note-del');
	if (!b) { return; }
	var box = b.closest('.ph-notebox'), note = b.closest('.ph-note');
	if (!b.classList.contains('ph-note-del')) { phNoteEditor(box, note); return; }
	var del = function () {
		phPost('/photos/note', { id: note.dataset.id, 'delete': '1' }).then(function () { phNotesDone(box); })
			.catch(function (err) { phNotify('error', err.message); });
	};
	var msg = _t('Delete this note?');
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete note'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
});

// The diary's notes and dates.
(function () {
	var lang = document.documentElement.lang || undefined;
	document.querySelectorAll('.ph-notes[data-notes]').forEach(function (el) {
		var notes = [];
		try { notes = JSON.parse(el.dataset.notes); } catch (e) { /* none */ }
		el.innerHTML = phNotesHTML(el.dataset.kind, el.dataset.ref, notes, '');
	});
	document.querySelectorAll('.ph-diary-date[data-day]').forEach(function (h) {
		var p = h.dataset.day.split('-');
		try { h.textContent = new Date(+p[0], +p[1] - 1, +p[2]).toLocaleDateString(lang, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }); } catch (e) { /* keep */ }
	});
})();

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
	return phPost('/photos/tag', { id: ids, kind: kind, value: value, remove: remove ? '1' : '' })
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
	v.querySelector('.ph-cast').addEventListener('click', phCastToggle);
	v.querySelector('.ph-livebtn').addEventListener('click', phLive);
	var vid = v.querySelector('.ph-video');
	vid.addEventListener('playing', function () { if (vid.dataset.kind === 'live' && vid.getAttribute('src')) { phVideoReveal(); } });
	vid.addEventListener('loadeddata', phFrameSeek);
	vid.addEventListener('seeked', function () {
		if (!ph.frames) { return; }
		phVideoReveal();
		if (ph.frames.shown !== ph.frames.i) { phFrameSeek(); }
	});
	v.querySelector('.ph-framebtn').addEventListener('click', phFramesOpen);
	v.querySelector('.ph-frameclose').addEventListener('click', phVideoStop);
	v.querySelector('.ph-framesave').addEventListener('click', phFrameSave);
	v.querySelector('.ph-frameprev').addEventListener('click', function () { phFrameTo(ph.frames.i - 1); });
	v.querySelector('.ph-framenext').addEventListener('click', function () { phFrameTo(ph.frames.i + 1); });
	v.querySelector('.ph-frames input').addEventListener('input', function () { phFrameTo(+this.value); });
	vid.addEventListener('ended', function () {
		if (ph.frames) { return; }
		if (vid.dataset.kind === 'live') { phVideoStop(); } else if (ph.timer) { phStep(1); }
	});
	vid.addEventListener('error', function () {
		var t = ph.tiles[ph.i];
		if (!vid.getAttribute('src') || !t) { return; }
		if (vid.dataset.kind === 'live') { phVideoStop(); }
		// Safari on a Mac or iPad doesn't play a converted stream either.
		else if (window.phCsrf && !vid.dataset.hls && phPlaysHLS()) { phVideoHLS(t.dataset.id, phAutoplay()); return; }
		if (window.gmdMediaError) { gmdMediaError('photos', 'picture', t.dataset.id, vid.dataset.kind + ' did not play'); }
		phNotify('error', _t('The video could not be played.'));
	});
	v.querySelector('.ph-infobtn').addEventListener('click', function () {
		var box = v.querySelector('.ph-info');
		box.classList.toggle('d-none');
		phStore('ph-info', box.classList.contains('d-none') ? '0' : '1');
		if (!box.classList.contains('d-none')) { phInfo(); }
		else if (!ph.pub) { phTopLoad(); }
	});
	if (phStore('ph-info') === '1' && !window.phNoInfo) { v.querySelector('.ph-info').classList.remove('d-none'); }
	v.querySelector('.ph-editbtn').addEventListener('click', peOpen);
	v.querySelector('.ph-fxbtn').addEventListener('click', function () {
		var pane = v.querySelector('.ph-fxpane');
		pane.classList.toggle('d-none');
		this.classList.toggle('active', !pane.classList.contains('d-none'));
		phFxPanel();
		phFitPicture(v);
	});
	v.querySelector('.ph-favbtn').addEventListener('click', function () {
		var t = ph.tiles[ph.i], on = !t.querySelector('.ph-fav');
		phPost('/photos/favorite', { id: t.dataset.id, on: on ? '1' : '' }).then(function () {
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
			phPost('/photos/delete/' + t.dataset.id, {}).then(function () {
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
	v.querySelector('.ph-img').addEventListener('click', function () {
		if (stage.classList.toggle('ph-zoomed')) { phFull(v); }
		phFitPicture(v);
	});
	v.querySelector('.ph-rotate-left').addEventListener('click', function () { phRotate(v, -1); });
	v.querySelector('.ph-rotate-right').addEventListener('click', function () { phRotate(v, 1); });
	new ResizeObserver(function () { phFitPicture(v); }).observe(stage);
	var x0 = null;
	stage.addEventListener('touchstart', function (e) { x0 = e.touches.length === 1 && !ph.frames ? e.touches[0].clientX : null; }, { passive: true });
	stage.addEventListener('touchend', function (e) {
		if (x0 === null || stage.classList.contains('ph-zoomed')) { return; }
		var dx = e.changedTouches[0].clientX - x0;
		if (Math.abs(dx) > 50) { phStep(dx < 0 ? 1 : -1); }
		x0 = null;
	});
	document.addEventListener('keydown', function (e) {
		if (v.classList.contains('d-none') || e.ctrlKey || e.metaKey || e.altKey) { return; }
		var tag = e.target && e.target.tagName;
		// Choosing a frame: the arrows step through the frames.
		if (ph.frames && !window.pe && tag !== 'TEXTAREA' && (tag !== 'INPUT' || e.target.type === 'range')) {
			switch (e.key) {
				case 'ArrowLeft': e.preventDefault(); phFrameTo(ph.frames.i - 1); return;
				case 'ArrowRight': e.preventDefault(); phFrameTo(ph.frames.i + 1); return;
				case 'Escape': e.preventDefault(); phVideoStop(); return;
			}
		}
		if (tag === 'INPUT' || tag === 'SELECT' || tag === 'TEXTAREA' || tag === 'VIDEO') { return; }
		switch (e.key) {
			case 'ArrowLeft': e.preventDefault(); phStep(-1); break;
			case 'ArrowRight': e.preventDefault(); phStep(1); break;
			case 'Escape': e.preventDefault(); phClose(); break;
			case ' ': e.preventDefault(); phPlay(); break;
			case 'i': case 'I': v.querySelector('.ph-infobtn').click(); break;
			case 'l': case 'L': phLive(); break;
			case 'f': case 'F': if (window.phCsrf) { v.querySelector('.ph-favbtn').click(); } break;
		}
	});
})();

// ---- Selection (admins) ----
function phResetFilters() { gmdResetGrid('phForm', 'photos', []); }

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
	phPost('/photos/favorite', { id: ids, on: '1' }).then(function () {
		document.querySelectorAll('.ph-tile.ph-selected').forEach(function (t) {
			if (!t.querySelector('.ph-fav')) { var s = document.createElement('i'); s.className = 'fa-solid fa-star ph-fav'; t.appendChild(s); }
		});
	}).catch(function (e) { phNotify('error', e.message); });
}

// phDelSelected deletes the selected pictures the account may delete
// (data-del); the others stay selected.
function phDelSelected() {
	var tiles = Array.prototype.filter.call(document.querySelectorAll('.ph-tile.ph-selected'), function (t) { return t.dataset.del === '1'; });
	if (!tiles.length) { phNotify('warning', phSelected().length ? _t('You may not delete the selected pictures.') : _t('Select pictures first')); return; }
	var del = function () {
		phPost('/photos/delete', { id: tiles.map(function (t) { return t.dataset.id; }) }).then(function (d) {
			var gone = {};
			(d.deleted || []).forEach(function (id) { gone[String(id)] = true; });
			tiles.forEach(function (t) { if (gone[t.dataset.id]) { t.remove(); } });
			phSelCount();
			phNotify('success', _tf('%d pictures deleted', (d.deleted || []).length));
			if (d.skipped) { phNotify('warning', _tf('%d pictures could not be deleted', d.skipped)); }
		}).catch(function (e) { phNotify('error', e.message); });
	};
	var msg = _tf('Delete %d pictures? Their files are removed from the disk.', tiles.length);
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete pictures'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
}

// phZipSelected downloads the selected pictures as one ZIP: a posted form,
// so the browser saves it while it comes.
function phZipSelected() {
	var ids = phSelected();
	if (!ids.length) { phNotify('warning', _t('Select pictures first')); return; }
	var form = document.createElement('form');
	form.method = 'post'; form.action = '/photos/zip'; form.className = 'd-none';
	var add = function (name, value) {
		var i = document.createElement('input');
		i.type = 'hidden'; i.name = name; i.value = value;
		form.appendChild(i);
	};
	add('csrf_token', window.phCsrf || '');
	add('group', phGroup);
	ids.forEach(function (id) { add('id', id); });
	document.body.appendChild(form);
	form.submit();
	form.remove();
}

function phPlaceSelected() {
	var ids = phSelected();
	if (!ids.length) { phNotify('warning', _t('Select pictures first')); return; }
	phPlaceDialog(ids, null, true, null);
}

// phLeaflet loads the map library once.
function phLeaflet() {
	if (window.L) { return Promise.resolve(window.L); }
	if (!phLeaflet.p) {
		phLeaflet.p = new Promise(function (ok, fail) {
			var css = document.createElement('link');
			css.rel = 'stylesheet'; css.href = '/static/leaflet/leaflet.css';
			document.head.appendChild(css);
			var s = document.createElement('script');
			s.src = '/static/leaflet/leaflet.js';
			s.onload = function () { ok(window.L); };
			s.onerror = function () { phLeaflet.p = null; fail(new Error(_t('The map could not be loaded.'))); };
			document.head.appendChild(s);
		});
	}
	return phLeaflet.p;
}

// phPlaceDialog sets the position of pictures by hand: a place search or a
// click on the map. manual offers removing a position set by hand.
function phPlaceDialog(ids, pos, manual, done) {
	var old = document.getElementById('phPlaceBox');
	if (old) { old.remove(); }
	var wrap = document.createElement('div');
	wrap.id = 'phPlaceBox';
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center';
	wrap.style.zIndex = 2200; wrap.style.background = 'rgba(0,0,0,.55)';
	wrap.innerHTML = '<div class="card shadow-lg" role="dialog" aria-modal="true" aria-labelledby="phPlTitle" style="width:min(40rem,94vw)">' +
		'<div class="card-header d-flex align-items-center"><h6 class="mb-0 flex-grow-1" id="phPlTitle"><i class="fa-solid fa-location-dot me-2"></i>' +
		(ids.length === 1 ? _t('Set the place') : _tf('Set the place of %d pictures', ids.length)) + '</h6>' +
		'<button type="button" class="btn-close ph-x" aria-label="' + _t('Close') + '"></button></div><div class="card-body">' +
		'<form class="input-group input-group-sm mb-2 ph-plq"><input class="form-control" name="q" maxlength="200" placeholder="' + _t('Search a place…') +
		'" aria-label="' + _t('Search a place') + '"><button class="btn btn-primary" type="submit"><i class="fa-solid fa-magnifying-glass"></i></button></form>' +
		'<div class="list-group list-group-flush small mb-2 ph-plhits" style="max-height:10rem;overflow:auto"></div>' +
		'<div class="ph-plmap rounded border" style="height:18rem"></div>' +
		'<div class="form-text mb-2">' + _t('Click the map to set the position.') + '</div>' +
		'<div class="d-flex gap-2"><span class="small text-muted align-self-center flex-grow-1 ph-plpos"></span>' +
		(manual && ids.length === 1 ? '<button type="button" class="btn btn-sm btn-outline-danger ph-plclear">' + _t('Use the file\'s position') + '</button>' : '') +
		(ids.length > 1 ? '<button type="button" class="btn btn-sm btn-outline-danger ph-plclear">' + _t('Use the files\' positions') + '</button>' : '') +
		'<button type="button" class="btn btn-sm btn-secondary ph-x">' + _t('Cancel') + '</button>' +
		'<button type="button" class="btn btn-sm btn-primary ph-plsave" disabled>' + _t('Save') + '</button></div></div></div>';
	document.body.appendChild(wrap);
	var close = function () { wrap.remove(); document.removeEventListener('keydown', esc, true); };
	var esc = function (e) { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
	document.addEventListener('keydown', esc, true);
	wrap.querySelectorAll('.ph-x').forEach(function (b) { b.addEventListener('click', close); });
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	var chosen = null, map = null, marker = null;
	var choose = function (lat, lon, name) {
		chosen = { lat: lat, lon: lon, name: name || '' };
		wrap.querySelector('.ph-plpos').textContent = (name ? name.split(',')[0] + ' · ' : '') + lat.toFixed(5) + ', ' + lon.toFixed(5);
		wrap.querySelector('.ph-plsave').disabled = false;
		if (map) {
			if (marker) { marker.setLatLng([lat, lon]); } else { marker = L.marker([lat, lon]).addTo(map); }
		}
	};
	phLeaflet().then(function (L) {
		if (!wrap.isConnected) { return; }
		map = L.map(wrap.querySelector('.ph-plmap')).setView(pos ? [pos.lat, pos.lon] : [30, 10], pos ? 13 : 2);
		L.tileLayer('/photos/tile/{z}/{x}/{y}.png', { maxZoom: 19, attribution: '&copy; OpenStreetMap' }).addTo(map);
		if (pos) { marker = L.marker([pos.lat, pos.lon]).addTo(map); }
		map.on('click', function (e) { choose(e.latlng.lat, e.latlng.lng, ''); });
		if (chosen) { choose(chosen.lat, chosen.lon, chosen.name); }
	}).catch(function (e) { wrap.querySelector('.ph-plmap').textContent = e.message; });
	wrap.querySelector('.ph-plq').addEventListener('submit', function (e) {
		e.preventDefault();
		var q = this.q.value.trim(), list = wrap.querySelector('.ph-plhits');
		if (!q) { return; }
		list.innerHTML = '<div class="spinner-border spinner-border-sm m-2"></div>';
		fetch('/photos/places?q=' + encodeURIComponent(q), { credentials: 'same-origin' })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
			.then(function (d) {
				var hits = d.places || [];
				list.innerHTML = hits.length ? '' : '<div class="text-muted p-2">' + _t('Nothing found') + '</div>';
				hits.forEach(function (h) {
					var b = document.createElement('button');
					b.type = 'button'; b.className = 'list-group-item list-group-item-action py-1';
					b.textContent = h.name;
					b.addEventListener('click', function () {
						list.querySelectorAll('.active').forEach(function (x) { x.classList.remove('active'); });
						b.classList.add('active');
						choose(h.lat, h.lon, h.name);
						if (map) { map.setView([h.lat, h.lon], 13); }
					});
					list.appendChild(b);
				});
			})
			.catch(function (err) { list.innerHTML = ''; phNotify('error', err.message); });
	});
	var post = function (data) {
		phPost('/photos/position', Object.assign({ id: ids }, data))
			.then(function (d) { close(); phNotify('success', _t('Saved')); if (done) { done(d); } })
			.catch(function (e) { phNotify('error', e.message); });
	};
	wrap.querySelector('.ph-plsave').addEventListener('click', function () {
		if (chosen) { post({ lat: chosen.lat, lon: chosen.lon, name: chosen.name }); }
	});
	var cl = wrap.querySelector('.ph-plclear');
	if (cl) { cl.addEventListener('click', function () { post({ clear: '1' }); }); }
	wrap.querySelector('.ph-plq input').focus();
}

// ---- Albums ----
// phDialog is a small dialog: body is HTML with the form fields; ok gets
// the dialog and returns a promise (closed when it resolves).
function phDialog(title, body, okLabel, ok) {
	var wrap = document.createElement('div');
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center ph-dialog';
	wrap.style.zIndex = 2200; wrap.style.background = 'rgba(0,0,0,.55)';
	wrap.innerHTML = '<form class="card shadow-lg" role="dialog" aria-modal="true" style="width:min(28rem,92vw)">' +
		'<div class="card-header d-flex align-items-center"><h6 class="mb-0 flex-grow-1">' + phEsc(title) + '</h6>' +
		'<button type="button" class="btn-close ph-x" aria-label="' + _t('Close') + '"></button></div><div class="card-body">' + body +
		'<div class="text-end mt-3"><button type="button" class="btn btn-sm btn-secondary me-2 ph-x">' + _t('Cancel') + '</button>' +
		(okLabel ? '<button type="submit" class="btn btn-sm btn-primary">' + phEsc(okLabel) + '</button>' : '') + '</div></div></form>';
	document.body.appendChild(wrap);
	var close = function () { wrap.remove(); document.removeEventListener('keydown', esc, true); };
	var esc = function (e) { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
	document.addEventListener('keydown', esc, true);
	wrap.querySelectorAll('.ph-x').forEach(function (b) { b.addEventListener('click', close); });
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	wrap.querySelector('form').addEventListener('submit', function (e) {
		e.preventDefault();
		if (ok) { ok(wrap).then(close).catch(function (err) { phNotify('error', err.message); }); }
	});
	var first = wrap.querySelector('input, textarea, select, .list-group-item');
	if (first) { first.focus(); }
	return { el: wrap, close: close };
}

function phAlbumFields(a) {
	a = a || {};
	return '<label class="form-label small" for="phAlName">' + _t('Name') + '</label>' +
		'<input class="form-control form-control-sm mb-2" id="phAlName" required maxlength="200" value="' + phAttr(a.name || '') + '">' +
		'<label class="form-label small" for="phAlDesc">' + _t('Description (optional)') + '</label>' +
		'<textarea class="form-control form-control-sm mb-2" id="phAlDesc" rows="2" maxlength="2000">' + phEsc(a.description || '') + '</textarea>' +
		'<label class="form-label small" for="phAlVis">' + _t('Who sees it') + '</label><select class="form-select form-select-sm" id="phAlVis">' +
		'<option value="private"' + (a.visibility === 'group' || a.visibility === 'public' ? '' : ' selected') + '>' + _t('Only me') + '</option>' +
		'<option value="group"' + (a.visibility === 'group' ? ' selected' : '') + '>' + _t('Everyone who sees the pictures') + '</option>' +
		(window.phPublicOn || a.visibility === 'public' ? '<option value="public"' + (a.visibility === 'public' ? ' selected' : '') + '>' + _t('Public: everyone, without a login') + '</option>' : '') + '</select>';
}

function phAlbumValues(wrap) {
	return { name: wrap.querySelector('#phAlName').value, description: wrap.querySelector('#phAlDesc').value, visibility: wrap.querySelector('#phAlVis').value };
}

// phAlbumNew makes an album of the chosen pictures (ids), of the Photos
// page's filters (form), or an empty one to fill by hand.
function phAlbumNew(ids, form) {
	var note = form ? '<div class="small text-muted mb-2">' + _t('The album keeps the filters you chose: new pictures that match appear in it.') + '</div>' :
		ids ? '<div class="small text-muted mb-2">' + (ids.length === 1 ? _t('1 picture') : _tf('%d pictures', ids.length)) + '</div>' : '';
	phDialog(form ? _t('Save as album') : _t('New album'), note + phAlbumFields(null), _t('Create'), function (wrap) {
		var data = Object.assign({ group: window.phGroup }, phAlbumValues(wrap));
		if (ids) { data.id = ids; }
		if (form) { data.filter = new URLSearchParams(new FormData(form)).toString(); }
		return phPost('/photos/albums', data).then(function (d) {
			if (ids) { phNotify('success', _tf('Added to the album %s', d.name)); } else { location.href = d.url; }
		});
	});
}

// phAlbumPick adds pictures to an album of chosen pictures, or a new one.
function phAlbumPick(ids) {
	if (!ids || !ids.length) { phNotify('warning', _t('Select pictures first')); return; }
	fetch('/photos/albumlist?group=' + encodeURIComponent(window.phGroup), { credentials: 'same-origin' })
		.then(function (r) { return r.json(); })
		.then(function (d) {
			var list = (d.albums || []).map(function (a) {
				return '<button type="button" class="list-group-item list-group-item-action py-1 ph-al-pick" data-id="' + a.id + '">' + phEsc(a.name) + '</button>';
			}).join('');
			var dlg = phDialog(_t('Add to album'), (list ? '<div class="list-group list-group-flush mb-2" style="max-height:16rem;overflow:auto">' + list + '</div>' :
				'<div class="small text-muted mb-2">' + _t('No album of chosen pictures yet.') + '</div>') +
				'<button type="button" class="btn btn-sm btn-outline-primary ph-al-new"><i class="fa-solid fa-plus me-1"></i>' + _t('New album') + '</button>', '', null);
			dlg.el.querySelectorAll('.ph-al-pick').forEach(function (b) {
				b.addEventListener('click', function () {
					phPost('/photos/album/' + b.dataset.id, { action: 'add', id: ids })
						.then(function () { dlg.close(); phNotify('success', _tf('Added to the album %s', b.textContent)); })
						.catch(function (e) { phNotify('error', e.message); });
				});
			});
			dlg.el.querySelector('.ph-al-new').addEventListener('click', function () { dlg.close(); phAlbumNew(ids, null); });
		})
		.catch(function (e) { phNotify('error', e.message); });
}

function phAlbumPost(action, data) {
	return phPost('/photos/album/' + window.phAlbum.id, Object.assign({ action: action }, data))
		.catch(function (e) { phNotify('error', e.message); throw e; });
}

function phAlbumEdit() {
	phDialog(_t('Edit album'), phAlbumFields(window.phAlbum), _t('Save'), function (wrap) {
		return phPost('/photos/album/' + window.phAlbum.id, Object.assign({ action: 'save' }, phAlbumValues(wrap))).then(function () { location.reload(); });
	});
}

function phAlbumDelete() {
	var del = function () {
		phAlbumPost('delete', {}).then(function () { location.href = '/photos/albums?group=' + encodeURIComponent(window.phGroup); });
	};
	var msg = _t('Delete this album? Its pictures stay.');
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete album'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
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
	var trip = !ids && window.phDiaryTrip;
	var title = ids ? (ids.length === 1 ? _t('1 picture') : _tf('%d pictures', ids.length)) : window.phShareTitle || (form && [].map.call(form.querySelectorAll('input[name=folder]:checked'), function (c) { return c.nextElementSibling.textContent; }).join(', ')) || phGroup;
	wrap.innerHTML = '<div class="card shadow-lg" role="dialog" aria-modal="true" style="width:min(28rem,92vw)">' +
		'<div class="card-header d-flex align-items-center"><h6 class="mb-0 flex-grow-1"><i class="fa-solid fa-share-nodes me-2"></i>' +
		(ids ? _t('Share the selected pictures') : trip ? _t('Share this trip') : _t('Share the pictures of this view')) + '</h6>' +
		'<button type="button" class="btn-close ph-x" aria-label="' + _t('Close') + '"></button></div><div class="card-body">' +
		'<div class="ph-sf"><label class="form-label small" for="phShTitle">' + _t('Title') + '</label>' +
		'<input class="form-control form-control-sm mb-2" id="phShTitle" maxlength="200">' +
		(ids ? '' : '<div class="small text-muted mb-2">' + (trip ? _t('The link shows the days of this trip with their notes, also notes added later.') : _t('The link shows what matches the filters now, also pictures added later.')) + '</div>') +
		'<label class="form-label small" for="phShExp">' + _t('Works for') + '</label><select class="form-select form-select-sm mb-2" id="phShExp">' +
		'<option value="1d">' + _t('1 day') + '</option><option value="7d" selected>' + _t('7 days') + '</option><option value="30d">' + _t('30 days') + '</option>' +
		'<option value="90d">' + _t('90 days') + '</option><option value="1y">' + _t('1 year') + '</option></select>' +
		'<label class="form-label small" for="phShPw">' + _t('Password (optional)') + '</label><input class="form-control form-control-sm" id="phShPw" autocomplete="off" minlength="4" maxlength="200" aria-describedby="phShPwNote">' +
		'<div class="form-text mb-2" id="phShPwNote">' + _t('At least 4 characters. Whoever opens the link has to enter it; empty: no password.') + '</div>' +
		'<div class="form-check mb-1' + (window.phDownload ? '' : ' d-none') + '"><input class="form-check-input" type="checkbox" id="phShDl"' + (window.phDownload ? ' checked' : '') + '><label class="form-check-label small" for="phShDl">' +
		_t('Allow downloading the originals') + '</label></div>' +
		'<div class="form-check mb-3"><input class="form-check-input" type="checkbox" id="phShFb"><label class="form-check-label small" for="phShFb">' +
		_t('Allow likes and comments') + '</label></div>' +
		'<div class="text-end"><button type="button" class="btn btn-sm btn-secondary me-2 ph-x">' + _t('Cancel') + '</button>' +
		'<button type="button" class="btn btn-sm btn-primary ph-sgo">' + _t('Create link') + '</button></div></div>' +
		'<div class="ph-sd d-none"><div class="input-group input-group-sm mb-2"><input class="form-control ph-url" readonly aria-label="' + _t('Link') + '">' +
		'<button type="button" class="btn btn-primary ph-copy"><i class="fa-solid fa-copy me-1"></i>' + _t('Copy') + '</button></div>' +
		'<div class="text-end"><a class="btn btn-sm btn-outline-secondary me-2" href="/admin/shares">' + _t('All shared links') + '</a>' +
		'<button type="button" class="btn btn-sm btn-secondary ph-x">' + _t('Close') + '</button></div></div></div></div>';
	document.body.appendChild(wrap);
	wrap.querySelector('#phShTitle').value = title;
	var close = function () { wrap.remove(); };
	wrap.querySelectorAll('.ph-x').forEach(function (b) { b.addEventListener('click', close); });
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	wrap.querySelector('.ph-sgo').addEventListener('click', function () {
		var data = { group: phGroup, title: wrap.querySelector('#phShTitle').value, expires: wrap.querySelector('#phShExp').value,
			password: wrap.querySelector('#phShPw').value, download: wrap.querySelector('#phShDl').checked ? '1' : '0',
			feedback: wrap.querySelector('#phShFb').checked ? '1' : '0' };
		if (ids) { data.id = ids; } else if (trip) { data.diary = trip; } else if (form) { data.filter = new URLSearchParams(new FormData(form)).toString(); }
		phPost('/photos/share', data).then(function (d) {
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
	phPost('/photos/scan', {}).then(function () {
		b.disabled = true;
		b.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>' + _t('Scanning…');
		(function poll() {
			setTimeout(function () {
				fetch('/photos/scan', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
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
` + photoMarkdownJS + mediaFxJS + photoEditorJS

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
	if (window.phCanShare) { items.push({ icon: 'fa-share-nodes', label: _t('Share') + ' …', fn: function () { phShareDialog([id]); } }); }
	if (window.phCsrf) {
		items.push({ icon: 'fa-layer-group', label: _t('Add to album') + ' …', fn: function () { phAlbumPick([id]); } });
		if (window.phAlbum && window.phAlbum.editable) {
			if (window.phAlbum.manual) {
				items.push({ icon: 'fa-minus', label: _t('Remove from this album'), fn: function () {
					phAlbumPost('remove', { id: id }).then(function () { t.remove(); });
				} });
			}
			items.push({ icon: 'fa-image', label: _t('Use as album cover'), fn: function () {
				phAlbumPost('cover', { id: id }).then(function () { phNotify('success', _t('Saved')); });
			} });
		}
	}
	if (window.phCsrf) {
		var fav = !!t.querySelector('.ph-fav');
		items.push('-');
		items.push({ icon: 'fa-star', label: fav ? _t('Remove from favorites') : _t('Add to favorites'), fn: function () {
			phPost('/photos/favorite', { id: id, on: fav ? '' : '1' }).then(function () {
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
	if (window.phDiary && window.phCsrf) {
		var hidden = !!t.closest('.ph-diary-hidden');
		items.push({ icon: hidden ? 'fa-eye' : 'fa-eye-slash', label: hidden ? _t('Show in the diary') : _t('Hide from the diary'), fn: function () {
			phPost('/photos/diaryhide/' + id, { hide: hidden ? '' : '1' }).then(function () { location.reload(); })
				.catch(function (e) { phNotify('error', e.message); });
		} });
	}
	if (t.dataset.del === '1') {
		items.push('-');
		items.push({ icon: 'fa-trash', label: _t('Delete'), danger: true, fn: function () {
			var del = function () {
				phPost('/photos/delete/' + id, {}).then(function () { t.remove(); phNotify('success', _t('Picture deleted')); })
					.catch(function (e) { phNotify('error', e.message); });
			};
			var msg = _t('Delete this picture? Its file is removed from the disk.');
			if (typeof confirmAction === 'function') { confirmAction(_t('Delete picture'), msg, del, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { del(); }
		} });
	}
	gmdMenu(x, y, phFmtDate(t.dataset.taken), items);
}

function phMenuButton(btn, e) { gmdMenuBelow(btn, e, function (x, y) { phMenu(btn.closest('.ph-tile'), x, y); }); }

// ---- Map (where the pictures were taken) ----
var phGeo = { map: null, layer: null, seq: 0, fitted: false };

function phGeoToggle(on) {
	var box = document.getElementById('phGeo'), btn = document.getElementById('phGeoBtn');
	// No button: the account may not see places.
	if (!box || !btn) { return; }
	if (on === undefined) { on = box.classList.contains('d-none'); }
	box.classList.toggle('d-none', !on);
	btn.classList.toggle('active', on);
	btn.setAttribute('aria-pressed', on ? 'true' : 'false');
	phStore('ph-map', on ? '1' : '0');
	if (!on) { return; }
	phLeaflet().then(function (L) {
		if (phGeo.map) { phGeo.map.invalidateSize(); phGeoLoad(); return; }
		phGeo.map = L.map(box, { worldCopyJump: true }).setView([30, 10], 2);
		L.tileLayer('/photos/tile/{z}/{x}/{y}.png', { maxZoom: 19, attribution: '&copy; OpenStreetMap' }).addTo(phGeo.map);
		phGeo.layer = L.layerGroup().addTo(phGeo.map);
		phGeo.map.on('moveend', phGeoLoad);
		phGeoLoad();
	}).catch(function (e) { box.textContent = e.message; });
}

// phGeoParams are the grid's filters without the map's own.
function phGeoParams() {
	var p = new URLSearchParams(new FormData(document.getElementById('phForm')));
	p.delete('area'); p.delete('country');
	return p;
}

function phGeoLoad() {
	var m = phGeo.map;
	if (!m || document.getElementById('phGeo').classList.contains('d-none')) { return; }
	var p = phGeoParams(), b = m.getBounds();
	var w = b.getWest(), e = b.getEast();
	var wrap = function (x) { return ((x + 180) % 360 + 360) % 360 - 180; };
	if (e - w >= 360) { w = -180; e = 180; } else { w = wrap(w); e = wrap(e); }
	p.set('zoom', m.getZoom());
	p.set('view', [Math.max(b.getSouth(), -90), w, Math.min(b.getNorth(), 90), e].map(function (v) { return v.toFixed(5); }).join(','));
	var seq = ++phGeo.seq;
	fetch(phBase + '/map?' + p.toString(), { credentials: 'same-origin' })
		.then(function (r) { return r.json(); })
		.then(function (d) {
			if (seq !== phGeo.seq) { return; }
			phGeo.layer.clearLayers();
			var list = d.clusters || [];
			list.forEach(function (c) {
				var size = c.count > 99 ? 62 : c.count > 9 ? 56 : 50;
				var icon = L.divIcon({ className: 'ph-geo-icon', iconSize: [size, size],
					html: '<div class="ph-geo-m"><img src="' + phBase + '/thumb/' + c.cover + '" alt="" loading="lazy"><span>' + c.count + '</span></div>' });
				L.marker([c.lat, c.lon], { icon: icon, title: c.label, keyboard: true, riseOnHover: true })
					.bindTooltip(phEsc(c.label) + ' · ' + _tf('%d pictures', c.count), { direction: 'top', offset: [0, -size / 2] })
					.on('click', function () { phGeoPick(c); })
					.addTo(phGeo.layer);
			});
			// The first time: show where the pictures are.
			if (!phGeo.fitted && list.length) {
				phGeo.fitted = true;
				m.fitBounds(L.latLngBounds(list.map(function (c) { return [c.lat, c.lon]; })), { padding: [40, 40], maxZoom: 12 });
			}
		})
		.catch(function () { /* the next move tries again */ });
}

// phGeoPick shows the pictures of a marker in the grid (null: all again).
function phGeoPick(c) {
	var form = document.getElementById('phForm'), at = document.getElementById('phAt');
	document.getElementById('phCountry').value = c && c.country ? c.country : '';
	document.getElementById('phArea').value = c && !c.country ? c.area : '';
	at.classList.toggle('d-none', !c);
	at.classList.toggle('d-inline-flex', !!c);
	if (c) { at.querySelector('.ph-at-label').textContent = c.label + ' · ' + c.count; }
	phGeo.picking = true;
	form.dispatchEvent(new Event('change', { bubbles: true }));
	phGeo.picking = false;
}

(function () {
	var form = document.getElementById('phForm');
	if (!form || !document.getElementById('phGeo')) { return; }
	// Other filters change the markers too.
	form.addEventListener('change', function () { if (!phGeo.picking) { setTimeout(phGeoLoad, 400); } });
	if (phStore('ph-map') === '1') { phGeoToggle(true); }
})();

document.addEventListener('contextmenu', function (e) {
	var t = e.target.closest && e.target.closest('#phGrid .ph-tile');
	if (!t || ph.selecting) { return; }
	e.preventDefault();
	phMenu(t, e.clientX, e.clientY);
});
`
