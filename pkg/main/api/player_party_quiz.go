package api

// playerPartyQuizCSS styles the quiz on the party screen.
const playerPartyQuizCSS = `
#lpScreen .ps-quiz{position:absolute;inset:0;z-index:1;background:rgba(0,0,0,.55);display:flex;flex-direction:column;justify-content:center;gap:1em;padding:9vh calc(6vw + min(17vw,24vh)) 5vh 5vw}
#lpScreen .ps-guests,#lpScreen .ps-ctl{z-index:2}
#lpScreen.ps-quizzing .ps-now,#lpScreen.ps-quizzing canvas,#lpScreen.ps-quizzing .ps-prev,#lpScreen.ps-quizzing .ps-play,#lpScreen.ps-quizzing .ps-skip,#lpScreen.ps-quizzing .ps-sing,#lpScreen.ps-quizzing .ps-stage{display:none!important}
#lpScreen .qz-head{opacity:.8}
#lpScreen .qz-q{font-size:2.4em;font-weight:700;line-height:1.15}
#lpScreen .qz-as{display:grid;grid-template-columns:1fr 1fr;gap:.8em}
#lpScreen .qz-a{border-radius:.6em;padding:.8em 1em;font-size:1.25em;font-weight:600;overflow-wrap:anywhere;transition:opacity .4s}
#lpScreen .qz-a.no{opacity:.25}#lpScreen .qz-a.yes{outline:.2em solid #fff}
#lpScreen .qz-time{height:.5em;border-radius:.3em;background:rgba(255,255,255,.2);overflow:hidden}
#lpScreen .qz-time div{height:100%;background:#fff}@keyframes qzTime{from{width:var(--qz)}to{width:0}}
#lpScreen .qz-rank{display:grid;grid-template-columns:auto 1fr auto;gap:.3em 1.2em;font-size:1.2em;max-width:36em}
#lpScreen .qz-rank span{overflow-wrap:anywhere}
.qz-0{background:#1c5fc4}.qz-1{background:#b3261e}.qz-2{background:#8a5a00}.qz-3{background:#1e7a3c}.qz-0,.qz-1,.qz-2,.qz-3{color:#fff}
@media (orientation:portrait){#lpScreen .ps-quiz{padding:9vh 5vw 14rem}#lpScreen .qz-as{grid-template-columns:1fr}}
`

// playerPartyQuizJS runs the music quiz on the party screen (party_quiz.go):
// the music pauses, clips play in elements of their own, and the questions
// follow each other by themselves.
const playerPartyQuizJS = `
// ---- Quiz ----
var lpQuiz = null;

function lpQuizPanel(box) {
	var g = lpGuests, pick = g.quizPick || (g.quizPick = { rounds: 10, source: '' });
	box.innerHTML = '<div class="fw-semibold mt-1">' + _t('Music quiz') + '</div><div class="small opacity-75">' +
		_t('The party screen plays a piece of a song; the guests guess on their phones. Fast right answers get the most points.') + '</div>' +
		'<div class="d-flex gap-2 my-2"><select class="form-select form-select-sm w-auto" aria-label="' + _t('Number of questions') + '">' + [5, 10, 15, 20].map(function (n) {
			return '<option value="' + n + '">' + _tf('%d questions', n) + '</option>';
		}).join('') + '</select><select class="form-select form-select-sm" aria-label="' + _t('Songs of the quiz') + '"><option value="">' + _t('From all the music') + '</option>' +
		'<option value="list">' + _t('From this playlist') + '</option></select></div>' +
		'<button type="button" class="btn btn-sm btn-outline-light w-100 mb-1" id="lpQuizStart"' + (g.d.guests.length ? '' : ' disabled') + '><i class="fa-solid fa-circle-question me-2"></i>' +
		(g.d.guests.length ? _t('Start the quiz') : _t('Start the quiz (when guests are here)')) + '</button>';
	var sel = box.querySelectorAll('select');
	sel[0].value = pick.rounds; sel[1].value = pick.source;
	sel[0].addEventListener('change', function () { pick.rounds = +sel[0].value; });
	sel[1].addEventListener('change', function () { pick.source = sel[1].value; });
	box.querySelector('#lpQuizStart').addEventListener('click', lpQuizStart);
}

function lpQuizStart() {
	var g = lpGuests;
	if (!g || lpQuiz || !lp || !lp.el) { return; }
	if (lp.cast || lp.stage) { libNotify('info', _t('The quiz plays on this device: end casting or the karaoke song first.')); return; }
	var ids = [];
	if (g.quizPick.source) { lp.list.forEach(function (x) { if (x.kind === 'track' && ids.indexOf(+x.id) < 0) { ids.push(+x.id); } }); }
	var had = !!lp.screen, q = lpQuiz = { had: had, step: -1, clips: {} };
	// In the click, so the browser allows the full screen.
	lpFx(false);
	lpScreenOpen();
	lpGuestsCall('/quiz', { token: g.token, 'do': 'start', rounds: g.quizPick.rounds, ids: ids }).then(function (d) {
		if (lpQuiz !== q) { return; }
		q.on = true;
		q.resume = !!lp.el && !lp.el.paused && !lp.el.ended;
		lpFadeEnd();
		lp.el.pause();
		setTimeout(function () { if (lpQuiz === q) { lpWake(true); } }, 500);
		q.poll = setInterval(lpGuestsPoll, 1000);
		lpGuestsNews(d);
	}).catch(function (e) {
		if (lpQuiz !== q) { return; }
		lpQuizStop();
		libNotify('error', e.message);
	});
}

// lpQuizStop ends it; quiet: something else plays now, so the music isn't
// started again.
function lpQuizStop(quiet) {
	var q = lpQuiz;
	if (!q) { return; }
	lpQuiz = null;
	clearInterval(q.poll);
	clearTimeout(q.timer);
	Object.keys(q.clips).forEach(function (id) { lpQuizDrop(q.clips[id]); });
	if (q.on && lpGuests) { lpGuestsCall('/quiz', { token: lpGuests.token, 'do': 'stop' }).catch(function () {}); }
	if (!lp) { return; }
	if (lp.screen) {
		lp.screen.box.classList.remove('ps-quizzing');
		var box = lp.screen.box.querySelector('.ps-quiz');
		if (box) { box.remove(); }
		if (!q.had) { lpScreenClose(); }
	}
	if (quiet || !lp || !lp.el) { return; }
	if (q.resume) { lp.el.play().catch(function () {}); } else if (lp.el.ended && lpNextIndex(true) >= 0) { lpStep(1, true); }
}

function lpQuizDrop(el) {
	el.lpGone = true;
	el.pause();
	el.removeAttribute('src');
	el.load();
}

function lpQuizDo(what) {
	var q = lpQuiz, g = lpGuests;
	if (!q || !g || q.busy) { return; }
	q.busy = true;
	lpGuestsCall('/quiz', { token: g.token, 'do': what })
		.then(function (d) { q.busy = false; if (lpQuiz === q && lpGuests === g) { lpGuestsNews(d); } })
		.catch(function (e) {
			q.busy = false;
			if (lpQuiz !== q) { return; }
			if (e.status === 404) { lpGuestsEnd(true); } else { q.timer = setTimeout(function () { lpQuizDo(what); }, 2000); }
		});
}

// lpQuizClip gets the middle of a song ready in an element of its own.
function lpQuizClip(id) {
	var q = lpQuiz;
	if (!id || q.clips[id]) { return q.clips[id]; }
	var el = q.clips[id] = new Audio(), base = lpBaseOf({ kind: 'track', id: id });
	el.preload = 'auto';
	el.volume = Math.max(0.05, +lpQ('.lp-vol').value);
	lpTvClip(el);
	fetch(base + '/info', { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : null; })
		.then(function (info) {
			if (!info || el.lpGone) { return; }
			var want = lpWantedQuality(info), direct = info.mode === 'direct' && want === 'original', at = Math.max(0, (info.duration || 0) * 0.4);
			el.src = base + '/stream?q=' + encodeURIComponent(want) + (direct ? '' : '&start=' + Math.floor(at));
			if (direct) { el.addEventListener('loadedmetadata', function () { el.currentTime = at; }, { once: true }); }
			if (el.lpPlay) { el.play().catch(function () {}); }
		})
		.catch(function () {});
	return el;
}

// lpQuizNews follows the server's state: a new phase starts its clip and
// its timer.
function lpQuizNews(z) {
	var q = lpQuiz;
	if (!q || !q.on || !lp || !lp.screen) { return; }
	if (!z) { lpQuizStop(); return; }
	// An answer that overtook another one.
	var step = z.phase === 'ready' ? 0 : z.phase === 'end' ? 1000 : z.round * 2 + (z.phase === 'show' ? 1 : 0);
	if (step < q.step) { return; }
	if (z.next) { lpQuizClip(z.next); }
	if (step > q.step) {
		q.step = step;
		clearTimeout(q.timer);
		var after = function (what, ms) { q.timer = setTimeout(function () { if (what) { lpQuizDo(what); } else if (lpQuiz === q) { lpQuizStop(); } }, ms); };
		if (z.phase === 'ready') { after('next', 6000); }
		if (z.phase === 'ask') {
			var clip = lpQuizClip(z.file);
			Object.keys(q.clips).forEach(function (id) { if (q.clips[id] !== clip) { lpQuizDrop(q.clips[id]); delete q.clips[id]; } });
			clip.lpPlay = true;
			if (clip.src) { clip.play().catch(function () {}); }
			after('show', z.left + 700);
		}
		if (z.phase === 'show') { after('next', 7000); }
		if (z.phase === 'end') { after('', 30000); }
		lpQuizDraw(z);
	}
	var n = lp.screen.box.querySelector('.qz-count');
	if (n && z.phase === 'ask') { n.textContent = _tf('%d of %d answered', z.answered, z.players); }
	if (z.phase === 'ask' && z.players > 0 && z.answered >= z.players) { lpQuizDo('show'); }
}

function lpQuizQuestion(kind) {
	return kind === 'title' ? _t('Which song is this?') : kind === 'artist' ? _t('Who is this?') : _t('From which year is this?');
}

function lpQuizDraw(z) {
	var scr = lp.screen.box, box = scr.querySelector('.ps-quiz');
	if (!box) { box = document.createElement('div'); box.className = 'ps-quiz'; box.setAttribute('aria-live', 'polite'); scr.appendChild(box); }
	scr.classList.add('ps-quizzing');
	box.innerHTML = '';
	var add = function (to, cls, text) { var e = document.createElement('div'); e.className = cls; if (text !== undefined) { e.textContent = text; } to.appendChild(e); return e; };
	var rank = function (list) {
		var r = add(box, 'qz-rank');
		list.forEach(function (x) {
			[x.place + '.', x.name, String(x.points)].forEach(function (s) { var e = document.createElement('span'); e.textContent = s; r.appendChild(e); });
		});
	};
	if (z.phase === 'ready') {
		add(box, 'qz-q', _t('Music quiz'));
		add(box, 'qz-head', _t('Take your phones: it starts in a moment. Not in yet? Scan the code.'));
		return;
	}
	if (z.phase === 'end') {
		var won = z.places.filter(function (x) { return x.place === 1 && x.points > 0; }).map(function (x) { return x.name; });
		add(box, 'qz-q', won.length ? _tf('Won by %s!', won.join(' & ')) : z.places.length ? _t('Nobody got one right.') : _t('Nobody played along.'));
		rank(z.places);
		var b = document.createElement('button');
		b.type = 'button'; b.className = 'btn btn-light align-self-start'; b.textContent = _t('Back to the music');
		b.addEventListener('click', function () { lpQuizStop(); });
		box.appendChild(b);
		return;
	}
	var head = add(box, 'qz-head', _tf('Question %d of %d', z.round, z.rounds));
	if (z.phase === 'ask') { head.appendChild(document.createTextNode(' · ')); var c = document.createElement('span'); c.className = 'qz-count'; head.appendChild(c); }
	add(box, 'qz-q', z.phase === 'ask' ? lpQuizQuestion(z.kind) : [z.song.artist, z.song.title].filter(Boolean).join(' – '));
	var as = add(box, 'qz-as');
	z.choices.forEach(function (x, i) {
		add(as, 'qz-a qz-' + i + (z.phase === 'show' ? i === z.right ? ' yes' : ' no' : ''), 'ABCD'[i] + '  ' + x);
	});
	if (z.phase === 'ask') {
		var bar = add(add(box, 'qz-time'), '');
		// As a style, so that the TV shows it too.
		bar.style.setProperty('--qz', z.left / (z.seconds * 10) + '%');
		bar.style.animation = 'qzTime ' + z.left + 'ms linear forwards';
	} else { rank(z.places.slice(0, 5)); }
}
`
