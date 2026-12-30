package api

// playerPartyGuestsCSS styles the guests' corner of the party screen.
const playerPartyGuestsCSS = `
#lpScreen .ps-guests{position:absolute;right:3vw;bottom:4vh;width:min(17vw,24vh);min-width:7rem;text-align:center;font-size:.8em;text-shadow:0 2px 12px rgba(0,0,0,.8)}
#lpScreen .ps-guests img{width:100%;border-radius:.6rem;image-rendering:pixelated;margin-bottom:.4em}
#lpScreen .ps-stage{overflow:hidden;display:-webkit-box;-webkit-line-clamp:3;-webkit-box-orient:vertical;margin-top:.3em}
#lpScreen.ps-invites .ps-now{right:calc(5vw + min(17vw,24vh))}
#libPlayer .lp-guests .lp-gr{display:flex;align-items:center;gap:.4rem;padding:.25rem 0}
#libPlayer .lp-guests .lp-gr>span{flex:1 1 auto;min-width:0;overflow-wrap:anywhere}
#libPlayer .lp-partybtn .badge{position:absolute;top:-.4rem;right:-.4rem}#libPlayer .lp-partybtn{position:relative}
@media (orientation:portrait){#lpScreen .ps-guests{width:7rem;bottom:2vh}#lpScreen.ps-invites:not(.ps-photos) .ps-now{right:5vw;top:44%}}
`

// playerPartyGuestsJS lets guests take part in the party from their phones
// (party.go, party_guest.go): the player asks the server for their wishes
// every few seconds, queues the songs behind the current one and starts the
// singers' songs with karaoke.
const playerPartyGuestsJS = `
// ---- Guests ----
// lpGuests is the running party: the server's state (d), the requests that
// played here (had) and what the server has to hear about yet.
var lpGuests = null;

function lpGuestsFlag(on) {
	try {
		if (on === undefined) { return sessionStorage.getItem('lp-guests') === '1'; }
		if (on) { sessionStorage.setItem('lp-guests', '1'); } else { sessionStorage.removeItem('lp-guests'); }
	} catch (e) { /* blocked */ }
	return false;
}

function lpGuestsCall(path, data) {
	return fetch('/library/party' + path, data === undefined ? { credentials: 'same-origin' } : {
		method: 'POST', credentials: 'same-origin', keepalive: true, headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': lpCsrf() }, body: JSON.stringify(data)
	}).then(function (r) {
		if (r.status === 204) { return null; }
		return r.json().catch(function () { return {}; }).then(function (d) {
			if (!r.ok) { var e = new Error(d.error || 'HTTP ' + r.status); e.status = r.status; throw e; }
			return d;
		});
	});
}

function lpGuestsBegin(d) {
	if (lpGuests) { clearInterval(lpGuests.timer); }
	lpGuests = { token: d.token, url: d.url, qr: d.qr, d: d, had: {}, done: [], removed: [], cur: 0 };
	lpGuests.timer = setInterval(lpGuestsPoll, 4000);
	lpGuestsFlag(true);
	if (lp && lp.repeat === 'one') { lp.repeat = 'off'; lpShowModes(); }
	lpGuestsLoaded();
	lpGuestsShow();
}

// lpGuestsResume takes the party up again after the page was reloaded.
function lpGuestsResume() {
	if (lpGuests || window.lpShareRoot || !lpGuestsFlag()) { return; }
	lpGuestsCall('').then(function (i) {
		if (lpGuests || !lp) { return; }
		if (i.party) { i.party.url = i.url; i.party.qr = i.qr; lpGuestsBegin(i.party); } else { lpGuestsFlag(false); }
	}).catch(function () {});
}

// lpGuestsEnd ends the party; over: the server ended it already.
function lpGuestsEnd(over) {
	if (!lpGuests) { return; }
	clearInterval(lpGuests.timer);
	lpGuests = null;
	lpQuizStop();
	lpGuestsFlag(false);
	if (over) { libNotify('info', _t('The party is over: the guests’ link no longer works.')); } else { lpGuestsCall('/end', {}).catch(function () {}); }
	if (!lp) { return; }
	lpGuestsShow();
}

function lpGuestsPoll() {
	var g = lpGuests;
	if (!g || g.busy) { return; }
	var it = lp && lp.music ? lpItem() : null, m = (it && lp.info && lp.info.meta) || {};
	var done = g.done.slice(), removed = g.removed.slice();
	var now = { file: it && it.kind === 'track' ? +it.id : 0, request: (it && it.req) || 0, title: it ? m.title || it.label : '', artist: it ? m.artist || '' : '' };
	g.busy = true;
	lpGuestsCall('/poll', { token: g.token, now: now, done: done, removed: removed })
		.then(function (d) {
			g.busy = false;
			g.done.splice(0, done.length);
			g.removed.splice(0, removed.length);
			// Gone from the server's list for good.
			removed.forEach(function (no) { g.had[no] = true; });
			if (lpGuests === g) { lpGuestsNews(d); }
		})
		.catch(function (e) {
			g.busy = false;
			if (lpGuests === g && e.status === 404) { lpGuestsEnd(true); }
		});
}

function lpGuestsAct(what, id, settings) {
	var g = lpGuests;
	if (!g) { return; }
	lpGuestsCall('/act', { token: g.token, 'do': what, id: id || 0, settings: settings })
		.then(function (d) { if (lpGuests === g) { lpGuestsNews(d); } })
		.catch(function (e) { if (e.status === 404 && lpGuests === g) { lpGuestsEnd(true); } else { libNotify('error', e.message); } });
}

function lpGuestsNews(d) {
	lpGuests.d = d;
	lpGuestsQueue();
	lpQuizNews(d.quiz);
	lpGuestsShow();
}

function lpGuestsItem(r, sing) {
	var name = [r.artist, r.title].filter(Boolean).join(' – ');
	return { kind: 'track', id: String(r.id), label: sing ? _tf('%s sings:', r.name) + ' ' + name : name, entry: '', cover: '', next: !sing, req: r.no, from: r.name, sing: sing };
}

// lpGuestsQueue puts the requested songs behind the current one and what the
// host queued with "Play next", in the order of the votes.
function lpGuestsQueue() {
	var g = lpGuests;
	if (!g || !lp || !lp.music || !lp.el) { return; }
	var waits = lp.list.filter(function (x, i) { return x.req && !x.sing && i !== lp.idx && !g.had[x.req]; });
	var rest = lp.list.filter(function (x) { return waits.indexOf(x) < 0; });
	var items = g.d.requests.filter(function (r) { return r.state === 'queue' && !g.had[r.no] && g.removed.indexOf(r.no) < 0; }).map(function (r) {
		return waits.filter(function (x) { return x.req === r.no; })[0] || lpGuestsItem(r, false);
	});
	var at = rest.indexOf(lpItem()) + 1;
	while (rest[at] && rest[at].next) { at++; }
	var list = rest.slice(0, at).concat(items, rest.slice(at));
	if (list.length === lp.list.length && list.every(function (x, i) { return x === lp.list[i]; })) { return; }
	// The next song is loaded already: it stays.
	if (lp.pre && lp.pre.idx >= 0) { return; }
	var ended = !lp.cast && lp.el.ended && lpNextIndex(true) < 0;
	lpReorder(list);
	if (ended && items.length && !lpQuiz) { lpStep(1, true); }
}

// lpGuestsLoaded: another entry starts. The request before it is done, and a
// singer's song turns karaoke on for as long as it plays.
function lpGuestsLoaded() {
	var it = lpItem(), g = lpGuests;
	// Something else starts, e.g. a song at its set time.
	lpQuizStop(true);
	if (g) {
		if (g.cur && g.cur !== it.req) { g.done.push(g.cur); }
		g.cur = it.req || 0;
		if (it.req) { g.had[it.req] = true; }
		clearTimeout(g.soon);
		// Once its title is known.
		g.soon = setTimeout(lpGuestsPoll, 1500);
	}
	if (it.sing && !lp.stage) {
		lp.stage = { karaoke: !!lp.karaoke, screen: !!lp.screen && !lp.screen.away };
		lp.karaoke = true;
		lpKaraokeShow();
		if (!document.getElementById('libPlayer').classList.contains('lp-kfs')) { lpKaraokeFull(); }
		// In full screen the lyrics cover it, and it closes by itself.
		if (lp.screen && document.fullscreenElement !== lp.screen.box) { lpScreenClose(); }
	} else if (!it.sing && lp.stage) {
		var was = lp.stage;
		lp.stage = null;
		lp.karaoke = was.karaoke;
		lpKaraokeFullEnd();
		lpKaraokeShow();
		if (was.screen && (!lp.screen || lp.screen.away)) { lpScreenOpen(); }
	}
}

// lpGuestsSing starts a singer's song now: the given one or the first that
// is ready. One without the instrumental or the lyrics can't start yet.
function lpGuestsSing(no) {
	var r = lpGuests && lpGuests.d.singers.filter(function (x) { return x.state === 'queue' && x.prep === 'ready' && !lpGuests.had[x.no] && (!no || x.no === no); })[0];
	if (!r || !lp || !lp.music || lpQuiz) { return; }
	lpFx(false);
	var at = lp.idx + 1;
	lpReorder(lp.list.slice(0, at).concat([lpGuestsItem(r, true)], lp.list.slice(at)));
	lpLoad(at);
	lpGuests.d.singers = lpGuests.d.singers.filter(function (x) { return x !== r; });
	lpGuestsShow();
}

// lpGuestsShow draws the guests' part of the box and of the party screen.
function lpGuestsShow() {
	if (!lp || !lp.music) { return; }
	var g = lpGuests, wait = g ? g.d.requests.concat(g.d.singers).filter(function (r) { return r.state === 'wait'; }).length : 0;
	var b = lpQ('.lp-partybtn');
	if (b) {
		var badge = b.querySelector('.badge');
		if (badge) { badge.remove(); }
		if (wait) { b.insertAdjacentHTML('beforeend', '<span class="badge rounded-pill bg-danger" title="' + _t('Wishes waiting for you') + '">' + wait + '</span>'); }
	}
	if (lp.fxParty) { lpGuestsPanel(); }
	if (lp.screen) { lpGuestsScreen(); }
}

function lpGuestsScreen() {
	var box = lp.screen.box, old = box.querySelector('.ps-guests'), g = lpGuests, sing = box.querySelector('.ps-sing');
	var next = g ? g.d.singers.filter(function (r) { return r.state === 'queue'; }) : [];
	box.classList.toggle('ps-invites', !!g);
	var ready = next.filter(function (r) { return r.prep === 'ready'; });
	sing.classList.toggle('d-none', !ready.length);
	var stage = ready[0] || next.filter(function (r) { return r.prep === 'working'; })[0];
	if (!g) { if (old) { old.remove(); } return; }
	if (!old) {
		old = document.createElement('div');
		old.className = 'ps-guests';
		old.innerHTML = '<img alt="' + _t('QR code of the guests’ page') + '"><div class="ps-scan"></div><div class="ps-stage"></div>';
		box.appendChild(old);
	}
	var img = old.querySelector('img');
	if (img.getAttribute('src') !== g.qr) { img.src = g.qr; }
	old.querySelector('.ps-scan').textContent = g.d.settings.karaoke ? _t('Scan it to choose a song or to sing') : _t('Scan it to choose a song');
	old.querySelector('.ps-stage').textContent = stage ? _tf('On stage next: %s', stage.name + ' – ' + stage.title) + (ready.length ? '' : ' (' + _t('being prepared') + ')') : '';
}

function lpGuestsLimits(value) {
	return '<div class="d-flex align-items-center gap-2 py-1"><label for="lpGuestLimit" class="flex-grow-1">' + _t('Songs waiting per guest') + '</label>' +
		'<select class="form-select form-select-sm w-auto" id="lpGuestLimit">' + [1, 2, 3, 5, 10, 0].map(function (n) {
			return '<option value="' + n + '"' + (n === value ? ' selected' : '') + '>' + (n || _t('Any number')) + '</option>';
		}).join('') + '</select></div>' +
		lpPartySwitch('lpGuestApprove', _t('Ask me first'), _t('A wish plays only after you accept it here.')) +
		lpPartySwitch('lpGuestSing', _t('Karaoke'), _t('Guests can sign up to sing; you call them on stage.'));
}

function lpGuestsPicked(box) {
	return { limit: +box.querySelector('#lpGuestLimit').value, approve: box.querySelector('#lpGuestApprove').checked, karaoke: box.querySelector('#lpGuestSing').checked };
}

function lpGuestsPanel() {
	var box = lpQ('.lp-guests');
	if (!box) { return; }
	if (!lpGuests) { box.dataset.key = ''; if (!box.querySelector('#lpGuestStart')) { lpGuestsOffer(box); } return; }
	var g = lpGuests, d = g.d, key = JSON.stringify([d.token, d.requests, d.singers, d.guests, d.settings]);
	if (box.dataset.key === key) { return; }
	box.dataset.key = key;
	var focus = document.activeElement && box.contains(document.activeElement) ? document.activeElement.id : '';
	var local = /^https?:\/\/(localhost|127\.|\[::1\])/.test(g.url);
	box.innerHTML = '<div class="fw-semibold">' + _t('Guests') + '</div><div class="d-flex gap-2 align-items-center my-2"><img class="rounded" style="width:7rem" alt="' + _t('QR code of the guests’ page') + '">' +
		'<div class="small" style="min-width:0"><a target="_blank" rel="noopener" class="text-break text-white"></a><div class="mt-1 opacity-75"></div></div></div>' +
		(local ? '<div class="small text-warning mb-1">' + _t('Phones can’t open this address: it is this computer’s own. Open the page by its network address or set public_url.') + '</div>' : '') +
		'<div class="lp-gl"></div>' + lpGuestsLimits(d.settings.limit) + '<div class="lp-gq"></div>' +
		'<button type="button" class="btn btn-sm btn-outline-danger w-100 my-2" id="lpGuestEnd"><i class="fa-solid fa-xmark me-2"></i>' + _t('End the guests’ page') + '</button>';
	box.querySelector('img').src = g.qr;
	var a = box.querySelector('a');
	a.href = g.url; a.textContent = g.url;
	a.nextSibling.textContent = d.guests.length === 1 ? _t('1 guest') : _tf('%d guests', d.guests.length);
	var list = box.querySelector('.lp-gl');
	var head = function (text) { var h = document.createElement('div'); h.className = 'small opacity-75 mt-1'; h.textContent = text; list.appendChild(h); };
	var row = function (text, buttons) {
		var x = document.createElement('div'), s = document.createElement('span');
		x.className = 'lp-gr small'; s.textContent = text; x.appendChild(s);
		buttons.forEach(function (b) {
			var e = document.createElement('button');
			e.type = 'button'; e.className = 'btn btn-sm flex-shrink-0 ' + b[0]; e.title = b[2]; e.setAttribute('aria-label', b[2] + ': ' + text);
			e.innerHTML = '<i class="fa-solid ' + b[1] + '"></i>';
			e.addEventListener('click', b[3]);
			x.appendChild(e);
		});
		list.appendChild(x);
	};
	var wish = function (r) { return [r.artist, r.title].filter(Boolean).join(' – ') + ' (' + r.name + (r.votes > 1 ? ', ♥ ' + r.votes : '') + ')'; };
	var no = function (r) { return ['btn-outline-light', 'fa-xmark', _t('Take it out'), function () { lpGuestsAct('remove', r.no); }]; };
	var yes = function (r) { return ['btn-success', 'fa-check', _t('Accept'), function () { lpGuestsAct('accept', r.no); }]; };
	var waits = d.requests.filter(function (r) { return r.state === 'wait'; }), queue = d.requests.filter(function (r) { return r.state === 'queue'; });
	if (waits.length) { head(_t('Waiting for you')); waits.forEach(function (r) { row(wish(r), [yes(r), no(r)]); }); }
	if (queue.length) { head(_t('Next wishes')); queue.forEach(function (r) { row(wish(r), [no(r)]); }); }
	if (d.singers.length) {
		head(_t('Singers'));
		d.singers.forEach(function (r) {
			var why = r.state === 'wait' ? '' : { working: _t('being prepared'), nolyrics: _t('no lyrics found'), failed: _t('the vocals couldn’t be removed') }[r.prep] || '';
			row(wish(r) + (why ? ' – ' + why : ''), [r.state === 'wait' ? yes(r) :
				r.prep === 'ready' ? ['btn-primary', 'fa-microphone', _t('On stage now'), function () { lpGuestsSing(r.no); }] :
				r.prep === 'working' ? ['btn-outline-light disabled', 'fa-spinner fa-spin', _t('The vocals are being removed and the lyrics found; that can take minutes.'), function () {}] :
				['btn-outline-light', 'fa-rotate-right', _t('Try again'), function () { lpGuestsAct('again', r.no); }], no(r)]);
		});
	}
	if (d.guests.length) {
		var det = document.createElement('details'), sum = document.createElement('summary'), all = list;
		det.className = 'small mt-1'; det.open = !!g.names; sum.textContent = _t('Who is here');
		det.addEventListener('toggle', function () { g.names = det.open; });
		det.appendChild(sum); list = det;
		d.guests.forEach(function (x) {
			row(x.name + (x.blocked ? ' (' + _t('blocked') + ')' : ''), x.blocked ? [] : [['btn-outline-light', 'fa-ban', _t('Block'), function () {
				if (confirm(_tf('Block %s? Their waiting songs are taken out.', x.name))) { lpGuestsAct('block', x.no); }
			}]]);
		});
		all.appendChild(det);
	}
	lpQuizPanel(box.querySelector('.lp-gq'));
	box.querySelector('#lpGuestApprove').checked = d.settings.approve;
	box.querySelector('#lpGuestSing').checked = d.settings.karaoke;
	['#lpGuestLimit', '#lpGuestApprove', '#lpGuestSing'].forEach(function (s) {
		box.querySelector(s).addEventListener('change', function () { lpGuestsAct('settings', 0, lpGuestsPicked(box)); });
	});
	box.querySelector('#lpGuestEnd').addEventListener('click', function () { lpGuestsEnd(false); });
	if (focus && box.querySelector('#' + focus)) { box.querySelector('#' + focus).focus(); }
}

// lpGuestsOffer is the part before a party runs.
function lpGuestsOffer(box) {
	box.innerHTML = '';
	if (window.lpShareRoot) { return; }
	lpGuestsCall('').then(function (i) {
		if (!lp || lpGuests || !box.isConnected || !i.allowed) { return; }
		var set = {};
		try { set = JSON.parse(localStorage.getItem('lp-guest-set') || '{}'); } catch (e) { /* none */ }
		box.innerHTML = '<div class="fw-semibold">' + _t('Guests') + '</div><div class="small opacity-75">' +
			_t('Guests scan a QR code and choose songs on their phones, without an account. They see titles and covers only; nothing can be played or downloaded there. It ends when you end it or close the player, after 12 hours at the latest.') + '</div>' +
			'<div class="lp-gg"></div>' + lpGuestsLimits(set.limit === undefined ? 3 : set.limit) +
			(i.party ? '<div class="small text-warning">' + _t('A party of yours is running in another window; starting a new one ends it.') + '</div>' : '') +
			'<button type="button" class="btn btn-sm btn-primary w-100 my-2" id="lpGuestStart"><i class="fa-solid fa-qrcode me-2"></i>' + _t('Let guests choose songs') + '</button>';
		var gg = box.querySelector('.lp-gg');
		i.groups.forEach(function (x, n) {
			var d = document.createElement('div'), c = document.createElement('input'), l = document.createElement('label');
			d.className = 'form-check mb-0' + (i.groups.length > 1 ? '' : ' d-none');
			c.type = 'checkbox'; c.className = 'form-check-input'; c.id = 'lpGuestGroup' + n; c.value = x.id;
			c.checked = !set.groups || i.groups.length < 2 || set.groups.indexOf(x.id) >= 0;
			l.className = 'form-check-label'; l.htmlFor = c.id; l.textContent = x.name;
			d.append(c, l); gg.appendChild(d);
		});
		box.querySelector('#lpGuestApprove').checked = !!set.approve;
		box.querySelector('#lpGuestSing').checked = !!set.karaoke;
		box.querySelector('#lpGuestStart').addEventListener('click', function () {
			var btn = this, want = lpGuestsPicked(box);
			want.groups = [].filter.call(gg.querySelectorAll('input'), function (c) { return c.checked; }).map(function (c) { return c.value; });
			try { localStorage.setItem('lp-guest-set', JSON.stringify(want)); } catch (e) { /* blocked */ }
			btn.disabled = true;
			lpGuestsCall('/start', want).then(function (d) { if (lp) { lpGuestsBegin(d); } })
				.catch(function (e) { btn.disabled = false; libNotify('error', e.message); });
		});
		lpFxClamp();
	}).catch(function () {});
}
`
