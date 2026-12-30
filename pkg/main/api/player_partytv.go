package api

import (
	"net/http"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The party screen on a Chromecast. The player's cast button hands the
// device a song; here the TV shows the whole screen. A page may not mirror
// its own tab (Chrome allows that to Google's sites only), but it may present
// another one: with the Presentation API Chrome opens /party/screen in a
// hidden tab without cookies and mirrors that, with its sound, to the
// device. That page knows nothing and asks the server for nothing: the
// host's player sends it the screen, the pictures and the sound over the
// presentation's connection, all within the browser. So it needs no login,
// and the device needn't reach the server.

// partyTVCSS styles what only the TV shows: the lyrics of the singer's song.
const partyTVCSS = `
html,body{margin:0;height:100%;background:#000;overflow:hidden;cursor:none}
#lpScreen .ps-lyr{position:absolute;inset:0;display:flex;flex-direction:column;justify-content:center;text-align:center;font-size:clamp(1.6rem,4vw,5rem);line-height:1.45;padding:10vh 5vw 6vh;text-shadow:0 2px 12px rgba(0,0,0,.8)}
#lpScreen .ps-lyr .lp-ly{opacity:.3;transition:opacity .25s,transform .25s}
#lpScreen .ps-lyr .lp-ly.now{opacity:1;font-weight:600;transform:scale(1.04)}
#lpScreen .ps-lyr .lp-ly.now .lp-w{opacity:.55;transition:opacity .08s,color .08s}
#lpScreen .ps-lyr .lp-ly.now .lp-w.sung{opacity:1;color:#ffc107}
#lpScreen .ps-lyr.lp-ly-plain .lp-ly{opacity:.9}
#lpScreen .ps-song{position:absolute;left:3vw;top:3vh;opacity:.85}
#tvWait{position:fixed;inset:0;display:flex;align-items:center;justify-content:center;color:#adb5bd;font-size:2rem;padding:5vw;text-align:center}
`

// partyTVJS is the host's side, a part of the player.
const partyTVJS = `
// ---- Party screen on a TV ----
// lpTv is the running presentation: conn (its connection), pics (the
// pictures sent), rec (the recorder of the sound), here (sound on this
// device instead of the TV). See HandlePartyTV.
var lpTv = null, lpTvReq = null, lpTvType = 'audio/webm;codecs=opus';

// lpTvLook prepares the request; the browser then starts looking for devices.
function lpTvLook() {
	if (lpTvReq || !window.PresentationRequest || !window.isSecureContext || !window.MediaRecorder || !MediaRecorder.isTypeSupported(lpTvType) || !lpEqCan()) { return; }
	try { lpTvReq = new PresentationRequest([location.origin + '/party/screen']); } catch (e) { return; }
	lpTvReq.getAvailability().catch(function () {});
}

function lpTvShow() {
	if (!lp || !lp.screen) { return; }
	var b = lp.screen.box.querySelector('.ps-tv'), s = lp.screen.box.querySelector('.ps-sound'), here = lpTv && lpTv.here;
	var name = function (e, text) { e.title = text; e.setAttribute('aria-label', text); };
	b.classList.toggle('active', !!lpTv);
	name(b, lpTv ? _t('Stop showing on the TV') : _t('Show on a TV (Chromecast)'));
	s.classList.toggle('d-none', !lpTv);
	s.querySelector('i').className = 'fa-solid ' + (here ? 'fa-computer' : 'fa-tv');
	name(s, here ? _t('The sound comes from this device - click for the TV') : _t('The sound comes from the TV - click for this device'));
}

// lpTvNote says something on the party screen: the page's messages are
// behind it in full screen.
function lpTvNote(text) {
	if (!lp || !lp.screen || lp.screen.away) { libNotify('info', text); return; }
	var n = lp.screen.box.querySelector('.ps-note');
	n.textContent = text;
	clearTimeout(lp.screen.note);
	lp.screen.note = setTimeout(function () { n.textContent = ''; }, 9000);
}

function lpTvToggle() {
	if (lpLocked()) { return; }
	if (lpTv) { lpTvEnd(); return; }
	// Without presentations (Chrome on Android) the TV gets the song.
	var song = function () { if (lpCastState.ctx && lpCastState.ctx.getCastState() !== cast.framework.CastState.NO_DEVICES_AVAILABLE) { lpCastToggle(); } else { lpTvNote(lpCastWhy()); } };
	if (!lpTvReq) { song(); return; }
	var play = !!(lp.el && !lp.el.paused);
	if (lpCastSession()) { lpCastState.ctx.endCurrentSession(true); }
	lpTvReq.start().then(function (conn) { lpTvTake(conn, play); }).catch(function (e) {
		if (e.name === 'NotAllowedError' || e.name === 'AbortError') { return; }
		if (e.name === 'NotFoundError' || e.name === 'NotSupportedError') { song(); return; }
		lpTvNote(_t('Can\'t connect to the Chromecast: ') + e.message);
	});
}

function lpTvTake(conn, play) {
	// The browser's list of devices may have ended the full screen and with it
	// the party screen: lpTvTick opens it again for the TV.
	if (!lp) { conn.terminate(); return; }
	lpTvEnd();
	var tv = lpTv = { conn: conn, pics: {}, no: 0, last: '', here: false };
	conn.binaryType = 'arraybuffer';
	conn.addEventListener('message', function (e) {
		if (lpTv !== tv) { return; }
		// The page on the TV is there, or lost the sound.
		var d = JSON.parse(e.data);
		if (d.ready) { tv.pics = {}; tv.last = ''; }
		if (d.ready || d.again) { lpTvRecord(); }
	});
	['close', 'terminate'].forEach(function (x) { conn.addEventListener(x, function () { if (lpTv === tv) { lpTvEnd(); } }); });
	lpTvWire();
	tv.timer = setInterval(lpTvTick, 100);
	if (play && lp.el && lp.el.paused) { lp.el.play().catch(function () {}); }
	lpTvShow();
}

// lpTvWire leads the music to the TV instead of this device's speakers.
function lpTvWire() {
	try {
		var ctx = lpEqGraph(), tv = lpTv;
		ctx.resume().catch(function () {});
		tv.dest = ctx.createMediaStreamDestination();
		lpEqNodes[lpEqNodes.length - 1].connect(tv.dest);
		lpTvHere();
		lpEqWire(lp.el);
		if (lpQuiz) { Object.keys(lpQuiz.clips).forEach(function (id) { lpTvClip(lpQuiz.clips[id]); }); }
	} catch (e) { /* the TV shows the screen without sound */ }
}

function lpTvHere() {
	var out = lpEqNodes[lpEqNodes.length - 1];
	if (!out) { return; }
	try { if (!lpTv || lpTv.here) { out.connect(lpEqCtx.destination); } else { out.disconnect(lpEqCtx.destination); } } catch (e) { /* is already */ }
}

function lpTvSound() {
	if (!lpTv || lpLocked()) { return; }
	lpTv.here = !lpTv.here;
	lpTvHere();
	lpTvSend({ mute: lpTv.here });
	lpTvShow();
}

// lpTvClip leads a piece of the quiz, an element of its own, to the TV too.
function lpTvClip(el) {
	if (!lpTv || !lpTv.dest || el.lpEqSrc) { return; }
	el.lpEqSrc = lpEqCtx.createMediaElementSource(el);
	el.lpEqSrc.connect(lpEqIn);
}

function lpTvRecord() {
	var tv = lpTv;
	if (!tv.dest) { return; }
	if (tv.rec) { tv.rec.ondataavailable = null; tv.rec.stop(); }
	lpTvSend({ sound: lpTvType, mute: tv.here });
	tv.rec = new MediaRecorder(tv.dest.stream, { mimeType: lpTvType, audioBitsPerSecond: 192000 });
	// In order: the chunks are read one after the other.
	var chain = Promise.resolve();
	tv.rec.ondataavailable = function (e) {
		if (!e.data.size) { return; }
		chain = chain.then(function () { return e.data.arrayBuffer(); }).then(function (b) { if (lpTv === tv) { lpTvSend(b); } });
	};
	tv.rec.start(100);
}

function lpTvSend(d) {
	if (!lpTv || lpTv.conn.state !== 'connected') { return; }
	try { lpTv.conn.send(d instanceof ArrayBuffer ? d : JSON.stringify(d)); } catch (e) { /* closing */ }
}

function lpTvEnd() {
	var tv = lpTv;
	if (!tv) { return; }
	lpTv = null;
	clearInterval(tv.timer);
	if (tv.rec) { tv.rec.ondataavailable = null; try { tv.rec.stop(); } catch (e) { /* stopped */ } }
	if (tv.dest) { lpEqNodes[lpEqNodes.length - 1].disconnect(tv.dest); }
	lpTvHere();
	try { tv.conn.terminate(); } catch (e) { /* gone */ }
	if (lp && lp.screen && lp.screen.away) { lpScreenClose(true); } else { lpTvShow(); }
}
window.addEventListener('pagehide', lpTvEnd);

// lpTvTick sends the screen when it changed. Another list closes the player's
// screen: the TV gets a new one.
function lpTvTick() {
	var tv = lpTv;
	if (!tv || !lp || !lp.el) { return; }
	if (!lp.music) { lpTvEnd(); return; }
	if (!lp.screen) { lpScreenOpen(true); return; }
	tv.used = {};
	tv.wait = false;
	var s = JSON.stringify({ tree: lpTvTree() });
	// Pictures go first, so the TV has them when it needs them.
	tv.since = tv.wait ? tv.since || Date.now() : 0;
	if (s === tv.last || s.length > 60000 || (tv.wait && Date.now() - tv.since < 3000)) { return; }
	tv.last = s;
	try { if (tv.conn.state === 'connected') { tv.conn.send(s); } } catch (e) { return; }
	var old = Object.keys(tv.pics).filter(function (u) { return !tv.used[u]; });
	old.slice(0, Math.max(0, old.length - 6)).forEach(function (u) { lpTvSend({ drop: tv.pics[u].no }); delete tv.pics[u]; });
}

// lpTvPic is the number of a picture on the TV; a new one is sent there, in
// parts (a message may have 64 KB).
function lpTvPic(url) {
	var tv = lpTv, p = tv.pics[url];
	tv.used[url] = true;
	if (!p) {
		p = tv.pics[url] = { no: ++tv.no, done: false };
		fetch(url, { credentials: 'same-origin' })
			.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.blob(); })
			.then(function (b) {
				return new Promise(function (ok, no) { var f = new FileReader(); f.onload = function () { ok(f.result); }; f.onerror = no; f.readAsDataURL(b); });
			})
			.then(function (d) {
				if (lpTv !== tv || tv.pics[url] !== p) { return; }
				for (var i = 0; i < d.length; i += 48000) { lpTvSend({ pic: p.no, d: d.slice(i, i + 48000), end: i + 48000 >= d.length }); }
			})
			.catch(function () {})
			.then(function () { p.done = true; });
	}
	if (!p.done) { tv.wait = true; }
	return p.no;
}

// lpTvTree is what the TV shows, as {t: tag, c: class, s: style, p: picture,
// i: which line, k: [children, a text as string]}.
function lpTvTree() {
	var box = lp.screen.box;
	if (lp.stage || (lp.karaoke && lpLyricsOn())) { return lpTvLyrics(box); }
	var n = lpTvNode(box);
	n.c = n.c.replace(/\b(lp-idle|d-none)\b/g, '').trim();
	if (lpStore('lp-screen-bars') !== '0') { n.k.splice(3, 0, { t: 'canvas', c: '', s: '', k: [] }); }
	return n;
}

function lpTvNode(el) {
	if (el.nodeType === 3) { return el.data; }
	if (el.nodeType !== 1 || /^(BUTTON|CANVAS)$/.test(el.tagName) || el.classList.contains('ps-ctl') || el.classList.contains('ps-note')) { return null; }
	var n = { t: el.tagName.toLowerCase(), c: el.className, s: '', k: [] }, st = el.style;
	['width', 'visibility', '--qz', 'animation'].forEach(function (x) { var v = st.getPropertyValue(x); if (v) { n.s += x + ':' + v + ';'; } });
	var url = n.t === 'img' ? el.getAttribute('src') : (st.backgroundImage.match(/^url\("(.*)"\)$/) || [])[1];
	if (url) { n.p = lpTvPic(url); }
	if (el.dataset.i !== undefined) { n.i = el.dataset.i; }
	el.childNodes.forEach(function (x) { var k = lpTvNode(x); if (k !== null && k !== '') { n.k.push(k); } });
	return n;
}

// lpTvLyrics shows the lyrics around the line being sung.
function lpTvLyrics(box) {
	var src = lpQ('.lp-lyrics'), div = function (c, k) { return { t: 'div', c: c, s: '', k: k }; }, cover = lpCoverSrc();
	var all = Array.from(src.querySelectorAll('.lp-ly')), now = lp.kSynced ? Math.max(0, lp.kCur) : 0, lines = all.slice(Math.max(0, now - 3), now + 6);
	// Without times they stand where the host scrolled to.
	if (!lp.kSynced && all.length) {
		var top = 0;
		while (top < all.length - 8 && all[top].offsetTop < src.scrollTop) { top++; }
		lines = all.slice(top, top + 9);
	}
	var bg = div('ps-bg', []);
	if (cover) { bg.p = lpTvPic(cover); }
	return { t: 'div', c: '', s: '', k: [bg,
		div('ps-lyr' + (src.classList.contains('lp-ly-plain') ? ' lp-ly-plain' : ''), all.length ? lines.map(lpTvNode) : [src.textContent]),
		div('ps-song', [[box.querySelector('.ps-title').textContent, box.querySelector('.ps-sub').textContent].filter(Boolean).join(' – ')])] };
}
`

// partyTVPageJS is the TV's side.
const partyTVPageJS = `
(function () {
	var rec = navigator.presentation && navigator.presentation.receiver, wait = document.getElementById('tvWait');
	if (!rec) { return; }
	wait.textContent = '';
	var box = document.getElementById('lpScreen'), pics = {}, parts = {}, tree = null, link = null, snd = null;
	var tags = { div: 1, span: 1, img: 1, i: 1, b: 1, br: 1, canvas: 1 };

	// put makes the element el (or a new one) look like n and returns it.
	// Elements stay the same, so that their transitions run.
	function put(el, n) {
		if (!el || el.localName !== n.t || el.tvKey !== n.i) {
			el = document.createElement(tags[n.t] ? n.t : 'div');
			el.tvKey = n.i;
			if (n.t === 'img') { el.alt = ''; }
		}
		if (el.className !== n.c) { el.className = n.c; }
		if (el.tvStyle !== n.s) { el.tvStyle = n.s; el.tvPic = undefined; el.style.cssText = n.s; }
		var url = pics[n.p] || '';
		if (el.tvPic !== url) {
			el.tvPic = url;
			if (n.t !== 'img') { el.style.backgroundImage = url ? 'url("' + url + '")' : ''; } else if (url) { el.src = url; } else { el.removeAttribute('src'); }
		}
		n.k.forEach(function (k, i) {
			var at = el.childNodes[i] || null;
			if (typeof k === 'string') {
				if (at && at.nodeType === 3) { if (at.data !== k) { at.data = k; } } else { el.insertBefore(document.createTextNode(k), at); }
				return;
			}
			var had = at && at.nodeType === 1 ? at : null;
			// The line of the lyrics that moved up.
			if (k.i !== undefined) { had = Array.from(el.children).filter(function (x) { return x.tvKey === k.i; })[0] || null; }
			var made = put(had, k);
			if (made === at) { return; }
			if (made === had || k.i !== undefined || !at) { el.insertBefore(made, at); } else { el.replaceChild(made, at); }
		});
		while (el.childNodes.length > n.k.length) { el.lastChild.remove(); }
		return el;
	}

	function draw() {
		if (!tree) { return; }
		put(box, tree);
		var c = box.querySelector('canvas');
		if (c && snd && !c.tvOn) {
			c.tvOn = true;
			var tap = snd.tap;
			lpBars(c, tap, box.querySelector('.ps-cover'), function () { return c.isConnected && snd && snd.tap === tap; });
		}
	}

	// The sound comes as a recording that grows; it plays a moment behind.
	function sound(type, mute) {
		if (snd) { snd.stop(); }
		var el = new Audio(), ms = new MediaSource(), ctx = new AudioContext(), src = ctx.createMediaElementSource(el), queue = [], buf = null;
		var s = snd = { tap: ctx.createAnalyser(), out: ctx.createGain() };
		s.tap.fftSize = 2048;
		s.tap.smoothingTimeConstant = 0.82;
		src.connect(s.tap); s.tap.connect(s.out); s.out.connect(ctx.destination);
		s.out.gain.value = mute ? 0 : 1;
		ctx.resume().catch(function () {});
		var lost = function () { if (snd === s) { s.stop(); snd = null; link.send('{"again":1}'); } };
		var pump = function () {
			if (!buf || buf.updating || snd !== s) { return; }
			var b = buf.buffered, end = b.length ? b.end(b.length - 1) : 0;
			if (b.length && el.currentTime - b.start(0) > 30) { buf.remove(0, el.currentTime - 10); return; }
			if (queue.length) { try { buf.appendBuffer(queue.shift()); } catch (e) { lost(); return; } }
			if (el.paused && end > 0.3) { el.currentTime = end - 0.3; el.play().catch(function () {}); }
			// Behind after a hiccup: a little faster until it has caught up.
			var late = end - el.currentTime;
			if (late > 1.5) { el.currentTime = end - 0.35; }
			el.playbackRate = late > 0.6 ? 1.04 : late < 0.4 ? 1 : el.playbackRate;
		};
		ms.addEventListener('sourceopen', function () {
			buf = ms.addSourceBuffer(type);
			buf.addEventListener('updateend', pump);
			buf.addEventListener('error', lost);
			pump();
		});
		el.addEventListener('error', lost);
		el.src = URL.createObjectURL(ms);
		s.push = function (b) { queue.push(b); pump(); };
		s.stop = function () { clearInterval(s.timer); el.pause(); ctx.close().catch(function () {}); };
		// A new analyser needs new bars.
		var c = box.querySelector('canvas');
		if (c) { c.tvOn = false; }
	}

	function take(conn) {
		link = conn;
		conn.binaryType = 'arraybuffer';
		conn.addEventListener('message', function (e) {
			if (typeof e.data !== 'string') { if (snd) { snd.push(e.data); } return; }
			var d = JSON.parse(e.data);
			if (d.tree) {
				// As late as the sound.
				setTimeout(function () { tree = d.tree; draw(); }, 350);
			} else if (d.pic) {
				var url = parts[d.pic] = (parts[d.pic] || '') + d.d;
				if (!d.end || url.slice(0, 11) !== 'data:image/') { return; }
				delete parts[d.pic];
				var img = new Image();
				img.src = url;
				img.decode().then(function () { pics[d.pic] = url; draw(); }).catch(function () {});
			} else if (d.drop) {
				// Not while the last screen still fades out.
				setTimeout(function () { delete pics[d.drop]; }, 3000);
			} else if (d.sound) {
				sound(d.sound, d.mute);
			} else if (d.mute !== undefined && snd) {
				snd.out.gain.value = d.mute ? 0 : 1;
			}
		});
		conn.addEventListener('close', function () { setTimeout(function () { window.close(); }, 1000); });
		var hello = function () { conn.send('{"ready":1}'); };
		if (conn.state === 'connected') { hello(); } else { conn.addEventListener('connect', hello); }
	}

	rec.connectionList.then(function (l) {
		l.connections.forEach(take);
		l.addEventListener('connectionavailable', function (e) { take(e.connection); });
	});
})();
`

// HandlePartyTV is the page a browser shows on a TV for the party screen
// (/party/screen). It is public and holds no data: see above.
func HandlePartyTV(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Cache-Control", "no-cache")
	c.Status(http.StatusOK)

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.TitleEl(gomponents.Text(t("Party screen"))),
			themeHead(),
			html.StyleEl(gomponents.Raw(logger.JoinStrings(
				partyScreenCSS, playerPartyGuestsCSS, playerPartyQuizCSS, partyTVCSS,
			))),
		),
		html.Body(
			html.Div(html.ID("tvWait"), gomponents.Text(
				t("The party screen opens this page on a TV. Use its Chromecast button."),
			)),
			html.Div(html.ID("lpScreen")),
			html.Script(gomponents.Raw(logger.JoinStrings(partyBarsJS, partyTVPageJS))),
		),
	)).Render(c.Writer)
}
