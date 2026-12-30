package api

// playerPartyPlanJS is the evening plan (the mood of the auto-DJ's songs by
// the clock) and the songs that play at a set time.
const playerPartyPlanJS = `
// ---- Evening plan ----
// lpPlan is the account's plan: on, base (the DJ playlist whose genres and
// years hold, '' all music) and steps ({t: 'HH:MM', m: mood 1..5}) by time.
function lpPlan() {
	var p = null;
	try { p = JSON.parse(lpStore('lp-plan') || 'null'); } catch (e) { /* the default */ }
	if (!p || !Array.isArray(p.steps)) { p = { on: 0, base: '', steps: [{ t: '19:00', m: 2 }, { t: '21:00', m: 4 }, { t: '22:30', m: 5 }, { t: '01:00', m: 2 }] }; }
	p.steps = p.steps.filter(function (s) { return s && /^\d\d:\d\d$/.test(s.t) && s.m >= 1 && s.m <= 5; });
	return p;
}
function lpPlanOn() { var p = lpPlan(); return !!p.on && p.steps.length > 0; }
function lpPlanSave(p) { lpStore('lp-plan', JSON.stringify(p)); }

// lpPlanStep is the step that counts now: the one begun last, unless that
// was half a day ago; before the evening starts it is the first one.
function lpPlanStep(p, now) {
	var day = 1440, best = null, first = null;
	p.steps.forEach(function (s) {
		var at = +s.t.slice(0, 2) * 60 + +s.t.slice(3), since = (now - at + day) % day, until = (at - now + day) % day;
		if (since < day / 2 && (!best || since < best.since)) { best = { since: since, step: s }; }
		if (!first || until < first.until) { first = { until: until, step: s }; }
	});
	return best ? best.step : first && first.step;
}

// lpPlanMood is the mood the plan wants now (0: no plan).
function lpPlanMood() {
	if (!lpPlanOn()) { return 0; }
	var d = new Date();
	return lpPlanStep(lpPlan(), d.getHours() * 60 + d.getMinutes()).m;
}

// lpPlanSongs asks for songs of a mood; when there are few, of the moods
// next to it, too.
function lpPlanSongs(mood, wider) {
	var base = null, name = lpPlan().base;
	if (name) {
		try { base = JSON.parse(lpStore('lib-dj-playlists') || '[]').filter(function (l) { return l.name === name; })[0]; } catch (e) { /* all music */ }
	}
	var list = Object.assign({}, base || {}, { name: 'plan', renew: 'day', round: Math.floor(Math.random() * 1e6), count: 60,
		mood_from: Math.max(1, mood - (wider ? 1 : 0)), mood_to: Math.min(5, mood + (wider ? 1 : 0)) });
	// The tempo of the playlist would work against the mood.
	delete list.bpm_from; delete list.bpm_to; delete list.course;
	return fetch('/library/dj/mix', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': lpCsrf() },
		body: new URLSearchParams({ list: JSON.stringify(list), style: (list.styles || ['flow'])[0], csrf_token: lpCsrf() }) })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) { return !wider && (d.list || []).length < 20 ? lpPlanSongs(mood, true) : d; });
}

// lpPlanPanel is the plan's part of the party box.
function lpPlanPanel(box) {
	var p = lpPlan(), moods = [_t('Calm'), _t('Relaxed'), _t('Medium'), _t('Lively'), _t('Party')];
	box.innerHTML = lpPartySwitch('lpPlanOn', _t('Evening plan'), _t('The auto-DJ follows the clock: from each time on it plays songs of that mood.')) +
		'<div class="lp-plan-body"><div class="d-flex align-items-center gap-2 py-1"><label for="lpPlanBase" class="flex-grow-1">' + _t('Songs from') + '</label>' +
		'<select class="form-select form-select-sm" style="max-width:60%" id="lpPlanBase"><option value="">' + _t('All music') + '</option></select></div>' +
		'<div class="lp-plan-steps"></div>' +
		'<button type="button" class="btn btn-sm btn-outline-light py-0 mt-1 lp-plan-add"><i class="fa-solid fa-plus me-1"></i>' + _t('Add a time') + '</button></div>';
	var on = box.querySelector('#lpPlanOn'), base = box.querySelector('#lpPlanBase'), rows = box.querySelector('.lp-plan-steps');
	var changed = function () { lpPlanSave(p); lp.autoWait = 0; lpAutoDJ(); };
	on.checked = !!p.on;
	box.querySelector('.lp-plan-body').classList.toggle('d-none', !p.on);
	on.addEventListener('change', function () {
		p.on = on.checked ? 1 : 0;
		box.querySelector('.lp-plan-body').classList.toggle('d-none', !p.on);
		lpPlanSave(p);
		lp.autoWait = 0;
		if (!lpAutoOn()) { lpAutoClear(); }
		lpAutoDJ();
		lpFxClamp();
	});
	try { JSON.parse(lpStore('lib-dj-playlists') || '[]').forEach(function (l) { base.add(new Option(l.name, l.name)); }); } catch (e) { /* none */ }
	base.value = p.base || '';
	if (base.selectedIndex < 0) { base.value = ''; }
	base.addEventListener('change', function () { p.base = base.value; lp.planMood = 0; changed(); });
	var show = function () {
		rows.innerHTML = '';
		p.steps.forEach(function (s) {
			var row = document.createElement('div');
			row.className = 'd-flex align-items-center gap-2 py-1';
			row.innerHTML = '<input type="time" class="form-control form-control-sm w-auto" required aria-label="' + _t('From') + '">' +
				'<select class="form-select form-select-sm" aria-label="' + _t('Mood') + '">' + moods.map(function (m, i) { return '<option value="' + (i + 1) + '">' + m + '</option>'; }).join('') + '</select>' +
				'<button type="button" class="btn btn-sm btn-outline-light py-0" title="' + _t('Remove') + '" aria-label="' + _t('Remove') + '"><i class="fa-solid fa-xmark"></i></button>';
			var time = row.querySelector('input'), mood = row.querySelector('select');
			time.value = s.t; mood.value = String(s.m);
			time.addEventListener('change', function () { if (time.value) { s.t = time.value; changed(); } });
			mood.addEventListener('change', function () { s.m = +mood.value; changed(); });
			row.querySelector('button').addEventListener('click', function () { p.steps.splice(p.steps.indexOf(s), 1); changed(); show(); });
			rows.appendChild(row);
		});
	};
	box.querySelector('.lp-plan-add').addEventListener('click', function () {
		var last = p.steps[p.steps.length - 1];
		p.steps.push({ t: last ? String((+last.t.slice(0, 2) + 1) % 24).padStart(2, '0') + last.t.slice(2) : '20:00', m: 3 });
		changed(); show();
	});
	show();
}

// ---- Songs at a set time ----
// lpTimed are the lists that play at a time ({at, list, entry, cover,
// what}), as long as the page is open.
var lpTimed = [], lpTimedTimer = null;

function lpTimedAdd(list, entry, cover) {
	var time = prompt(_t('Play at what time? It interrupts what plays then.'), '00:00');
	if (time === null) { return; }
	var m = /^\s*(\d{1,2})[:.](\d{2})\s*$/.exec(time);
	if (!m || +m[1] > 24 || +m[2] > 59) { libNotify('error', _t('That is no time, e.g. 23:30')); return; }
	var at = new Date();
	at.setHours(+m[1] % 24, +m[2], 0, 0);
	if (at <= new Date()) { at.setDate(at.getDate() + 1); }
	var what = list.length === 1 ? list[0].label : entry || _tf('%d files', list.length);
	lpTimed.push({ at: at.getTime(), list: list, entry: entry || '', cover: cover || '', what: what });
	lpTimed.sort(function (a, b) { return a.at - b.at; });
	if (!lpTimedTimer) { lpTimedTimer = setInterval(lpTimedTick, 1000); }
	libNotify('success', _tf('Plays at %s: %s', lpTimedClock(at), what));
	lpTimedShow();
}

function lpTimedClock(at) { return new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }); }

function lpTimedTick() {
	var now = Date.now();
	while (lpTimed.length && lpTimed[0].at <= now) {
		var x = lpTimed.shift();
		lpTimedShow();
		// The computer slept through it.
		if (now - x.at > 600000) { continue; }
		if (!lp) { lpPlayList(x.list, 0, x.entry, x.cover); continue; }
		var at = Math.max(lp.idx + 1, lp.bookParts || 0);
		lpInsert(at, lpQueued(x.list, x.entry, x.cover, true));
		lpLoad(at);
	}
	if (!lpTimed.length) { clearInterval(lpTimedTimer); lpTimedTimer = null; }
}

// lpTimedShow lists them in the open party box.
function lpTimedShow() {
	var box = lp && lpQ('.lp-timed');
	if (!box) { return; }
	box.innerHTML = lpTimed.length ? '<div class="small opacity-75 mt-1">' + _t('At a set time:') + '</div>' : '';
	lpTimed.forEach(function (x) {
		var row = document.createElement('div');
		row.className = 'd-flex align-items-center gap-2 small';
		row.innerHTML = '<span class="flex-grow-1 text-truncate"></span><button type="button" class="btn btn-sm btn-outline-light py-0" title="' + _t('Remove') + '" aria-label="' + _t('Remove') + '"><i class="fa-solid fa-xmark"></i></button>';
		row.firstChild.textContent = lpTimedClock(x.at) + ' ' + x.what;
		row.querySelector('button').addEventListener('click', function () { lpTimed.splice(lpTimed.indexOf(x), 1); lpTimedShow(); });
		box.appendChild(row);
	});
}
`
