package api

// playerEqCSS styles the equalizer in the player's floating box (.lp-fx).
const playerEqCSS = `
.lp-eq-row{display:flex;align-items:center;gap:.6rem;font-size:.8rem;line-height:1.6rem}
.lp-eq-row span:first-child{flex:0 0 3.6rem;text-align:right}
.lp-eq-row span:last-child{flex:0 0 3.6rem;font-variant-numeric:tabular-nums}
.lp-eq-row input{flex:1 1 auto;min-width:0}
`

// playerEqJS is the equalizer for music. The browser's Web Audio filters
// sit between the audio element and the speaker, only once the equalizer
// was switched on: an element can't leave Web Audio again, and iPhones and
// iPads may stop such sound in the background. So those have a switch of
// their own, and get a new element when it goes off. A Chromecast or
// AirPlay device plays the file itself, without the filters.
const playerEqJS = `
// ---- Equalizer ----
var lpEqFreqs = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000], lpEqQ = 1.41;
var lpEqPresets = {
	flat: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
	bass: [6, 6, 5, 3, 1, 0, 0, 0, 0, 0],
	treble: [0, 0, 0, 0, 0, 1, 3, 5, 6, 6],
	loudness: [6, 5, 2, 0, -1, -1, 0, 2, 4, 5],
	rock: [5, 4, 3, 1, -1, -1, 1, 3, 4, 4],
	pop: [-1, 0, 1, 3, 4, 3, 1, 0, 0, 1],
	classical: [3, 3, 2, 1, 0, 0, 0, 1, 2, 3],
	jazz: [3, 2, 1, 2, -1, -1, 0, 1, 2, 3],
	electronic: [5, 5, 2, 0, -2, 1, 0, 2, 4, 5],
	hiphop: [6, 5, 2, 3, -1, -1, 1, 0, 2, 3],
	voice: [-6, -4, -2, 0, 2, 4, 4, 3, 1, -1]
};
var lpEqCtx = null, lpEqIn = null, lpEqNodes = [];
var lpEqIOS = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);

function lpEqCan() { return !!(window.AudioContext || window.webkitAudioContext); }

// lpEqGet is the account's equalizer: on, ios (on for iPhone and iPad), p
// (the preset or 'own') and own (the bands set by hand).
function lpEqGet() {
	var s = null;
	try { s = JSON.parse(lpStore('lp-eq') || '{}'); } catch (e) { /* the defaults */ }
	s = s && typeof s === 'object' ? s : {};
	var ok = Array.isArray(s.own) && s.own.length === lpEqFreqs.length;
	s.own = lpEqFreqs.map(function (f, i) { return ok ? Math.min(12, Math.max(-12, +s.own[i] || 0)) : 0; });
	if (s.p !== 'own' && !Object.prototype.hasOwnProperty.call(lpEqPresets, s.p)) { s.p = 'flat'; }
	return s;
}
function lpEqOn(s) { s = s || lpEqGet(); return lpEqCan() && !!(lpEqIOS ? s.ios : s.on); }
// lpEqNeeded: the sound goes through Web Audio, for the equalizer or the
// party screen's bars and its TV.
function lpEqNeeded() { return lpEqOn() || !!lpTv || !!(lp && lp.screen && lp.screen.tap); }
function lpEqBands(s) { return s.p === 'own' ? s.own : lpEqPresets[s.p]; }

// lpEqPeak is the highest boost in dB of all bands together at the sample
// rate (neighbouring bands add up): the input is lowered by it, so a loud
// song doesn't clip.
function lpEqPeak(bands, rate) {
	var peak = 0;
	for (var n = 0; n <= 120; n++) {
		var w = 2 * Math.PI * 20 * Math.pow(1000, n / 120) / rate, db = 0;
		if (w >= Math.PI) { break; }
		for (var i = 0; i < bands.length; i++) {
			var w0 = 2 * Math.PI * lpEqFreqs[i] / rate;
			if (!bands[i] || w0 >= Math.PI) { continue; }
			var A = Math.pow(10, bands[i] / 40), al = Math.sin(w0) / (2 * lpEqQ), c = -2 * Math.cos(w0);
			var mag = function (x, z) {
				return x * x + c * c + z * z + 2 * c * (x + z) * Math.cos(w) + 2 * x * z * Math.cos(2 * w);
			};
			db += 10 * Math.log10(mag(1 + al * A, 1 - al * A) / mag(1 + al / A, 1 - al / A));
		}
		peak = Math.max(peak, db);
	}
	return peak;
}

function lpEqGraph() {
	if (lpEqCtx) { return lpEqCtx; }
	lpEqCtx = new (window.AudioContext || window.webkitAudioContext)({ latencyHint: 'playback' });
	lpEqIn = lpEqCtx.createGain();
	var last = lpEqIn;
	lpEqNodes = lpEqFreqs.map(function (f) {
		var b = lpEqCtx.createBiquadFilter();
		b.type = 'peaking'; b.frequency.value = f; b.Q.value = lpEqQ; b.gain.value = 0;
		last.connect(b);
		last = b;
		return b;
	});
	last.connect(lpEqCtx.destination);
	lpEqTune();
	return lpEqCtx;
}

// lpEqTune sets the filters; switched off they pass the sound unchanged.
function lpEqTune() {
	if (!lpEqCtx) { return; }
	var s = lpEqGet(), bands = lpEqOn(s) ? lpEqBands(s) : lpEqPresets.flat, now = lpEqCtx.currentTime;
	lpEqIn.gain.setTargetAtTime(Math.pow(10, -lpEqPeak(bands, lpEqCtx.sampleRate) / 20), now, 0.02);
	lpEqNodes.forEach(function (b, i) { b.gain.setTargetAtTime(bands[i], now, 0.02); });
}

// lpEqWake starts the audio context in a tap (browsers keep it silent
// without one).
function lpEqWake() {
	if (!lpEqNeeded()) { return; }
	try { lpEqGraph().resume().catch(function () {}); } catch (e) { /* no audio device */ }
}

// lpEqWire leads the playing element's sound through the filters, not
// before the context runs: until then the element would be silent.
function lpEqWire(el) {
	if (!el || el.tagName !== 'AUDIO' || (!el.lpEqSrc && (!lp.music || !lpEqNeeded() || lpAirPlaying()))) { return; }
	try {
		var ctx = lpEqGraph();
		var wire = function () {
			if (el.lpEqSrc || ctx.state !== 'running' || !lp || lp.el !== el || !lpEqNeeded()) { return; }
			el.lpEqSrc = ctx.createMediaElementSource(el);
			el.lpEqSrc.connect(lpEqIn);
		};
		if (ctx.state === 'running') { wire(); } else { ctx.resume().then(wire).catch(function () {}); }
	} catch (e) { /* the song plays without the equalizer */ }
}

function lpEqUnwire(el) { if (el && el.lpEqSrc) { el.lpEqSrc.disconnect(); } }

// lpEqSave stores a change and lets it be heard at once.
function lpEqSave(s) {
	lpStore('lp-eq', JSON.stringify({ on: s.on ? 1 : 0, ios: s.ios ? 1 : 0, p: s.p, own: s.own }));
	lpEqTune();
	if (lpEqOn(s)) {
		lpEqWire(lp.el);
	} else if (lpEqIOS && lp.el && lp.el.lpEqSrc) {
		var pos = lpPosition(), paused = lp.el.paused;
		lpPlaceEl(lpUnlock(lpMakeEl(true)));
		lpShowCover();
		lpStart(pos);
		if (paused) { lp.buffering = null; lp.userPaused = true; lp.el.pause(); lpShowInfo(); lpShowState(); }
	}
	lpEqShow();
}

// lpEqShow marks the button while the equalizer is on, and says in the
// open box when a device plays without it.
function lpEqShow() {
	var b = lp && lpQ('.lp-eqbtn'), n = lp && lpQ('.lp-eq-note');
	if (b) { b.classList.toggle('text-info', lpEqOn()); }
	if (n) { n.classList.toggle('d-none', !(lp.cast || lpAirPlaying())); }
}

// lpEqPanel fills the box.
function lpEqPanel() {
	var box = lpQ('.lp-fx .lp-fx-body'), s = lpEqGet();
	var names = [['flat', _t('Flat')], ['bass', _t('More bass')], ['treble', _t('More treble')], ['loudness', _t('Quiet listening')],
		['rock', _t('Rock')], ['pop', _t('Pop')], ['classical', _t('Classical')], ['jazz', _t('Jazz')],
		['electronic', _t('Electronic')], ['hiphop', _t('Hip-Hop')], ['voice', _t('Voices')], ['own', _t('My own')]];
	box.innerHTML = '<div class="d-flex align-items-center gap-3 py-2">' +
		'<div class="form-check form-switch mb-0"><input class="form-check-input" type="checkbox" role="switch" id="lpEqOn">' +
		'<label class="form-check-label" for="lpEqOn">' + _t('On') + '</label></div>' +
		'<select class="form-select form-select-sm" aria-label="' + _t('Sound') + '">' +
		names.map(function (n) { return '<option value="' + n[0] + '">' + n[1] + '</option>'; }).join('') + '</select></div>' +
		'<div class="lp-eq-note small text-warning mb-1 d-none">' + _t('The device the music plays on now plays it without the equalizer.') + '</div>' +
		lpEqFreqs.map(function (f, i) {
			var name = f < 1000 ? f + ' Hz' : f / 1000 + ' kHz';
			return '<div class="lp-eq-row"><span>' + name + '</span><input type="range" class="form-range" min="-12" max="12" step="0.5" data-i="' + i + '" aria-label="' + name + '"><span></span></div>';
		}).join('') +
		(lpEqIOS ? '<div class="small text-warning mt-2">' + _t('On iPhone and iPad, music may stop with the equalizer when the screen locks or another app opens. The switch here counts for these devices only.') + '</div>' : '') +
		'<div class="small opacity-75 mt-2">' + _t('Boosted sound is lowered as a whole, so loud songs stay clean.') + '</div>';
	var on = box.querySelector('#lpEqOn'), sel = box.querySelector('select'), rows = [].slice.call(box.querySelectorAll('[data-i]'));
	var set = function (v) { if (lpEqIOS) { s.ios = v; } else { s.on = v; } };
	var show = function () {
		on.checked = lpEqOn(s);
		sel.value = s.p;
		var bands = lpEqBands(s);
		rows.forEach(function (r, i) {
			r.value = bands[i];
			var db = (bands[i] > 0 ? '+' : '') + bands[i] + ' dB';
			r.nextElementSibling.textContent = db;
			r.setAttribute('aria-valuetext', db);
		});
	};
	on.addEventListener('change', function () { set(on.checked); lpEqSave(s); show(); });
	// Choosing a sound or moving a slider switches the equalizer on.
	sel.addEventListener('change', function () { s.p = sel.value; set(true); lpEqSave(s); show(); });
	rows.forEach(function (r, i) {
		r.addEventListener('input', function () {
			if (s.p !== 'own') { s.own = lpEqBands(s).slice(); s.p = 'own'; }
			s.own[i] = +r.value;
			set(true); lpEqSave(s); show();
		});
	});
	show();
	lpEqShow();
}
`
