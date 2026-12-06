package api

// The page reader of comic archives (CBZ, CBR, CB7): its look and script,
// used by the Library's reader for comics (pages one at a time, two on wide
// screens, right to left for manga, the page read kept).

const comicReaderCSS = `
html,body{margin:0;height:100%;background:#111;color:#ddd;font-family:system-ui,sans-serif;overflow:hidden}
#cr{height:100%;display:flex;flex-direction:column}
.cr-bar{display:flex;align-items:center;gap:.6rem;padding:.4rem .8rem;background:#000c;position:fixed;top:0;left:0;right:0;z-index:2;transition:opacity .3s}
.cr-bar.idle{opacity:0}
.cr-bar a,.cr-bar button{color:#eee;background:none;border:1px solid #555;border-radius:.3rem;padding:.15rem .5rem;text-decoration:none;font-size:.9rem;cursor:pointer}
.cr-title{flex:1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.cr-pos{font-variant-numeric:tabular-nums;font-size:.85rem;color:#aaa}
.cr-pages{flex:1;display:flex;justify-content:center;align-items:center;overflow:auto;gap:0;touch-action:pan-y pinch-zoom}
.cr-pages img{display:block;user-select:none;-webkit-user-drag:none}
.cr-pages.fit-height img{max-height:100vh;max-width:100%;object-fit:contain}
.cr-pages.fit-width{align-items:flex-start}
.cr-pages.fit-width img{width:100%;height:auto}
.cr-pages.two.fit-height img{max-width:50%}
.cr-pages.two.fit-width img{width:50%}
.cr-pages.rtl{flex-direction:row-reverse}
.cr-end{padding:2rem;text-align:center}
.cr-end a{color:#8bb9fe}
#crSlider{position:fixed;bottom:.4rem;left:5%;width:90%;z-index:2;transition:opacity .3s}
#crSlider.idle{opacity:0}
`

const comicReaderJS = `(function () {
	var box = document.getElementById('crPages'), bar = document.getElementById('crBar'), slider = document.getElementById('crSlider');
	var info = null, page = 0, timer = null, saveTimer = null;
	var get = function (k, d) { try { var v = localStorage.getItem('cr_' + k); return v === null ? d : v; } catch (e) { return d; } };
	var set = function (k, v) { try { localStorage.setItem('cr_' + k, v); } catch (e) {} };
	var fit = get('fit', 'height'), two = get('two', '0') === '1' && window.innerWidth > window.innerHeight, rtl = false;
	function src(n) { return '/api/admin/library/comic/' + crID + '/page/' + n; }
	function step() { return two ? 2 : 1; }
	function render() {
		box.className = 'cr-pages fit-' + fit + (two ? ' two' : '') + (rtl ? ' rtl' : '');
		box.innerHTML = '';
		if (page >= info.pages) {
			var end = document.createElement('div'); end.className = 'cr-end';
			end.innerHTML = '<p>' + crTexts.end + '</p>' + (info.next ? '<a href="/api/admin/library/comic/' + info.next + '">' + crTexts.next + ' →</a>' : '');
			box.appendChild(end);
		} else {
			[page, page + 1].slice(0, two ? 2 : 1).forEach(function (n) {
				if (n >= info.pages) { return; }
				var img = new Image(); img.src = src(n); img.alt = ''; box.appendChild(img);
			});
			[page + step(), page + step() + 1].forEach(function (n) { if (n < info.pages) { (new Image()).src = src(n); } });
		}
		var shown = Math.min(page + 1, info.pages);
		document.getElementById('crPos').textContent = shown + ' / ' + info.pages;
		slider.value = shown;
		document.getElementById('crDir').textContent = rtl ? '←' : '→';
		document.getElementById('crDir').title = rtl ? crTexts.rtl : crTexts.ltr;
		document.getElementById('crFit').textContent = fit === 'width' ? '↔' : '↕';
		document.getElementById('crFit').title = fit === 'width' ? crTexts.width : crTexts.height;
		box.scrollTop = 0;
		clearTimeout(saveTimer);
		saveTimer = setTimeout(save, 800);
	}
	function save() {
		var body = new URLSearchParams({ id: String(crID), page: String(Math.min(page + step(), info.pages)), csrf_token: crCsrf });
		fetch('/api/admin/library/comic/progress', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': crCsrf } }).catch(function () {});
	}
	function go(d) {
		if (!info) { return; }
		var to = page + d * step();
		if (to < 0) { if (info.prev && d < 0 && page === 0) { location.href = '/api/admin/library/comic/' + info.prev; } return; }
		if (to > info.pages) { if (info.next) { location.href = '/api/admin/library/comic/' + info.next; } return; }
		page = to; render();
	}
	function forward() { go(1); }
	function backward() { go(-1); }
	function wake() { bar.classList.remove('idle'); slider.classList.remove('idle'); clearTimeout(timer); timer = setTimeout(function () { bar.classList.add('idle'); slider.classList.add('idle'); }, 2500); }
	document.addEventListener('keydown', function (e) {
		if (e.key === 'ArrowRight' || e.key === 'PageDown' || e.key === ' ') { e.preventDefault(); rtl ? backward() : forward(); }
		else if (e.key === 'ArrowLeft' || e.key === 'PageUp') { e.preventDefault(); rtl ? forward() : backward(); }
		else if (e.key === 'Escape') { location.href = info ? info.back : '/api/admin/library'; }
		wake();
	});
	box.addEventListener('click', function (e) {
		var left = e.clientX < window.innerWidth / 2;
		(left !== rtl) ? backward() : forward(); wake();
	});
	var x0 = null;
	box.addEventListener('touchstart', function (e) { x0 = e.touches.length === 1 ? e.touches[0].clientX : null; }, { passive: true });
	box.addEventListener('touchend', function (e) {
		if (x0 === null) { return; }
		var dx = e.changedTouches[0].clientX - x0; x0 = null;
		if (Math.abs(dx) > 50) { ((dx < 0) !== rtl) ? forward() : backward(); }
	});
	document.addEventListener('mousemove', wake);
	slider.addEventListener('input', function () { page = Math.max(0, +slider.value - 1); render(); });
	document.getElementById('crDir').addEventListener('click', function (e) { e.stopPropagation(); rtl = !rtl; set('rtl_' + crID, rtl ? '1' : '0'); render(); });
	document.getElementById('crTwo').addEventListener('click', function (e) { e.stopPropagation(); two = !two; set('two', two ? '1' : '0'); render(); });
	document.getElementById('crFit').addEventListener('click', function (e) { e.stopPropagation(); fit = fit === 'width' ? 'height' : 'width'; set('fit', fit); render(); });
	fetch('/api/admin/library/comic/' + crID + '/pages', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
		if (d.error) { box.innerHTML = '<div class="cr-end">' + d.error + '</div>'; return; }
		info = d; page = d.start; rtl = get('rtl_' + crID, d.rtl ? '1' : '0') === '1';
		slider.max = d.pages;
		document.getElementById('crTitle').textContent = d.title;
		document.getElementById('crBack').href = d.back;
		render(); wake();
	});
})();`
