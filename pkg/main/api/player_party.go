package api

// playerPartyJS is the party side of the music player, in the box of the
// party button: the party screen
// (partyScreenJS), the guests (playerPartyGuestsJS), the auto-DJ, the evening plan
// (playerPartyPlanJS), crossfade, even volume, the lock and the evening's
// songs (playerPartyLockJS).
const playerPartyJS = `
// ---- Party ----
// lpPartyPanel fills the box.
function lpPartyPanel() {
	var box = lpQ('.lp-fx .lp-fx-body');
	box.innerHTML = '<button type="button" class="btn btn-sm btn-primary w-100 my-2" id="lpScreenBtn"><i class="fa-solid fa-display me-2"></i>' + _t('Party screen') + '</button>' +
		'<div class="small opacity-75">' + _t('What plays and what comes next over the whole screen, for a TV or projector.') + '</div>' +
		'<div class="d-flex align-items-center gap-2 py-1"><label for="lpScreenAlbum" class="flex-grow-1">' + _t('Background') + '</label>' +
		'<select class="form-select form-select-sm" style="max-width:60%" id="lpScreenAlbum"><option value="">' + _t('Cover') + '</option></select></div>' +
		lpPartySwitch('lpScreenBars', _t('Bars'), _t('They move to the music.')) + '<hr class="my-2">' +
		'<div class="lp-guests"></div>' +
		lpPartySwitch('lpAuto', _t('Auto-DJ'), _t('When the playlist runs out, similar songs follow.')) +
		'<div class="lp-plan"></div><div class="lp-timed"></div>' +
		'<div class="d-flex align-items-center gap-2 py-1"><label for="lpFadeSel" class="flex-grow-1">' + _t('Crossfade') + '</label>' +
		'<select class="form-select form-select-sm w-auto" id="lpFadeSel"' + (lpEqIOS ? ' disabled' : '') + '>' + [0, 3, 5, 8, 12].map(function (n) {
			return '<option value="' + n + '">' + (n ? _tf('%d seconds', n) : _t('Off')) + '</option>';
		}).join('') + '</select></div>' +
		lpPartySwitch('lpEvenOn', _t('Even volume'), _t('Loud songs are turned down, so all sound equally loud.')) +
		(lpEqIOS ? '<div class="small text-warning mt-1">' + _t('iPhone and iPad don’t let a page change the volume: crossfade and even volume have no effect there.') + '</div>' : '') +
		'<hr class="my-2"><button type="button" class="btn btn-sm btn-outline-light w-100 mb-2" id="lpLockBtn"><i class="fa-solid fa-lock me-2"></i>' + _t('Lock the player') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-light w-100" id="lpEveningBtn"><i class="fa-solid fa-floppy-disk me-2"></i><span></span></button>';
	box.querySelector('#lpLockBtn').addEventListener('click', lpLockAsk);
	box.querySelector('#lpEveningBtn').addEventListener('click', lpEveningSave);
	lpEveningShow();
	var fade = box.querySelector('#lpFadeSel'), even = box.querySelector('#lpEvenOn');
	box.querySelector('#lpScreenBtn').addEventListener('click', lpScreenOpen);
	var bars = box.querySelector('#lpScreenBars'), album = box.querySelector('#lpScreenAlbum');
	bars.checked = !lpEqIOS && lpStore('lp-screen-bars') !== '0';
	bars.disabled = lpEqIOS;
	bars.addEventListener('change', function () { lpStore('lp-screen-bars', bars.checked ? '1' : '0'); });
	album.addEventListener('change', function () { lpStore('lp-screen-album', album.value); });
	fetch('/photos/party', { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : { albums: [] }; })
		.then(function (d) {
			d.albums.forEach(function (a) { album.add(new Option(_t('Photos: ') + a.name, String(a.id))); });
			var was = lpStore('lp-screen-album') || '';
			album.value = was;
			// The album is gone.
			if (album.selectedIndex < 0) { album.value = ''; }
		})
		.catch(function () {});
	fade.value = String(+lpStore('lp-fade') || 0);
	fade.addEventListener('change', function () { lpStore('lp-fade', fade.value); });
	even.checked = lpStore('lp-even') === '1';
	even.disabled = lpEqIOS;
	even.addEventListener('change', function () { lpStore('lp-even', even.checked ? '1' : '0'); lpEvenLoad(lp.el, lpItem()); });
	lpGuestsPanel();
	lpPlanPanel(box.querySelector('.lp-plan'));
	lpTimedShow();
	var auto = box.querySelector('#lpAuto');
	auto.checked = lpStore('lp-autodj') === '1';
	auto.addEventListener('change', function () {
		lpStore('lp-autodj', auto.checked ? '1' : '0');
		lp.autoWait = 0;
		if (lpAutoOn()) { lpAutoDJ(); } else { lpAutoClear(); }
	});
}

function lpPartySwitch(id, label, help) {
	return '<div class="form-check form-switch py-1 mb-0"><input class="form-check-input" type="checkbox" role="switch" id="' + id + '">' +
		'<label class="form-check-label" for="' + id + '">' + label + '</label><div class="small opacity-75">' + help + '</div></div>';
}

// ---- Crossfade and even volume ----
function lpFadeSecs() { return lp && lp.music && !lpEqIOS ? +lpStore('lp-fade') || 0 : 0; }

// lpRamp takes el[key] (lpEven, lpFaded) to a value in some seconds.
function lpRamp(el, key, to, secs, done) {
	var from = el[key] === undefined ? 1 : el[key], t0 = Date.now();
	el.lpRamps = el.lpRamps || {};
	clearInterval(el.lpRamps[key]);
	var step = function () {
		var x = secs > 0 ? Math.min(1, (Date.now() - t0) / 1000 / secs) : 1;
		// Equal power: the loudness holds while two songs overlap.
		el[key] = from + (to - from) * (to > from ? Math.sin(x * Math.PI / 2) : 1 - Math.cos(x * Math.PI / 2));
		lpLevel(el);
		if (x >= 1) { clearInterval(el.lpRamps[key]); if (done) { done(); } }
	};
	el.lpRamps[key] = setInterval(step, 50);
	step();
}

// lpFadeNext lets the loaded next song start over the end of this one.
// Songs too short for it, and videos, follow without a gap as always.
function lpFadeNext() {
	var secs = lpFadeSecs(), pre = lp.pre, old = lp.el;
	if (!secs || lp.fade || !pre || !pre.el || !pre.info || lp.cast || lp.buffering || old.paused || lpItem().kind !== 'track' ||
		lp.list[pre.idx].kind !== 'track' || pre.el.readyState < 3) { return false; }
	var left = lp.info.duration - lpPosition();
	if (left > secs || left < 1 || Math.min(lp.info.duration, pre.info.duration || 0) < 3 * secs) { return false; }
	lpReport('end');
	lp.fade = { el: old, start: true };
	pre.el.lpFaded = 0;
	lpLevel(pre.el);
	lpLoad(pre.idx);
	if (!lp || !lp.fade) { return true; }
	lp.fade.start = false;
	lpRamp(lp.el, 'lpFaded', 1, left);
	lpRamp(old, 'lpFaded', 0, left, lpFadeEnd);
	return true;
}

// lpFadeEnd drops the song that fades out; the new one is at full volume.
function lpFadeEnd() {
	if (!lp || !lp.fade) { return; }
	var old = lp.fade.el;
	lp.fade = null;
	clearInterval((old.lpRamps || {}).lpFaded);
	if (lp.el && lp.el !== old) {
		clearInterval((lp.el.lpRamps || {}).lpFaded);
		lp.el.lpFaded = 1;
		lpLevel(lp.el);
	}
	lpDropEl(old);
}

// lpEvenLoad evens an element's volume to the other songs. The element can
// only play quieter, so the loud songs come down to the quiet ones.
function lpEvenLoad(el, it) {
	if (!el || lp.cast) { return; }
	el.lpEvenId = it.id;
	if (it.kind !== 'track' || lpEqIOS || window.lpShareRoot || lpStore('lp-even') !== '1') { lpRamp(el, 'lpEven', 1, 0); return; }
	fetch(lpBaseOf(it) + '/gain', { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : null; })
		.then(function (d) {
			if (!d || el.lpEvenId !== it.id || lpStore('lp-even') !== '1') { return; }
			// A song that plays already goes there softly.
			lpRamp(el, 'lpEven', Math.min(1, Math.pow(10, d.gain / 20)), lp && lp.el === el && !el.paused ? 1 : 0);
		})
		.catch(function () {});
}

// ---- Auto-DJ ----
function lpAutoOn() { return lpStore('lp-autodj') === '1' || lpPlanOn(); }

// lpAutoDJ keeps a few songs ahead of a music playlist: songs that sound
// like the ones people chose, or of the mood the evening plan wants now;
// none a second time.
function lpAutoDJ() {
	if (!lp || !lp.music || !lpAutoOn() || lp.repeat !== 'off' || lp.autoBusy) { return; }
	// The plan's next step: the waiting songs of the old mood go.
	var mood = lpPlanMood();
	if (mood !== (lp.planMood || 0)) { lp.planMood = mood; lp.autoWait = 0; lpAutoClear(); }
	if (Date.now() < (lp.autoWait || 0)) { return; }
	var ahead = lp.shuffle ? lp.list.filter(function (x, i) { return !lp.played[i]; }).length : lp.list.length - 1 - lp.idx;
	if (ahead >= 3) { return; }
	var songs = lp.list.filter(function (x) { return x.kind === 'track'; });
	// The last songs somebody chose set the direction, so it doesn't drift.
	var chosen = songs.filter(function (x) { return !x.auto; }).slice(-5);
	if (!songs.length) { return; }
	var seed = chosen.length ? chosen[Math.floor(Math.random() * chosen.length)] : songs[songs.length - 1], mine = lp;
	lp.autoBusy = true;
	(mood ? lpPlanSongs(mood) : fetch('/library/dj/similar?id=' + encodeURIComponent(seed.id), { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); }))
		.then(function (d) {
			if (lp !== mine) { return; }
			lp.autoBusy = false;
			// Switched off or another mood meanwhile.
			if (!lpAutoOn() || lpPlanMood() !== mood) { return; }
			var had = {};
			lp.list.forEach(function (x) { had[x.id] = true; had[x.label.toLowerCase()] = true; });
			var add = (d.list || []).filter(function (x) {
				var name = x.label.toLowerCase();
				if (had[x.id] || had[name]) { return false; }
				return (had[name] = true);
			}).slice(0, 3).map(function (x) {
				return { kind: x.kind, id: String(x.id), label: x.label, entry: '', cover: '', auto: true };
			});
			if (add.length) { lpInsert(lp.list.length, add); return; }
			// Another song may have similar ones: try again, but not at once.
			lp.autoWait = Date.now() + 60000;
			if (!lp.autoTold) { lp.autoTold = true; libNotify('info', _t('The auto-DJ found no more songs. It needs analysed music.')); }
		})
		.catch(function () { if (lp === mine) { lp.autoBusy = false; lp.autoWait = Date.now() + 60000; } });
}

// lpAutoClear takes the auto-DJ's songs that haven't played out again.
function lpAutoClear() {
	var list = lp.list.filter(function (x, i) { return !x.auto || i === lp.idx || lp.played[i]; });
	if (list.length < lp.list.length) { lpReorder(list); }
}
`
