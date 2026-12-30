package api

import (
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// playerDock is the element the bottom-bar player (playerJS) lives in.
func playerDock() gomponents.Node {
	return html.Div(
		html.ID("libPlayer"),
		html.Class("lp-dock d-none"),
		html.Role("region"),
		gomponents.Attr("aria-label", t("Player")),
	)
}

// playerCSS and playerJS are the bottom-bar player, shared by the Library
// and the calendar. The page provides an element #libPlayer (playerDock).
const playerCSS = `
#libPlayer .lp-shuffle.active,#libPlayer .lp-repeat.active{color:#fff;background:var(--bs-primary,#3b7ddd);border-color:var(--bs-primary,#3b7ddd)}
.lp-dock{position:fixed;left:0;right:0;bottom:0;z-index:1065;background:var(--bs-body-bg,#fff);border-top:1px solid var(--bs-border-color);box-shadow:0 -4px 16px rgba(0,0,0,.15);padding:.5rem 1rem}
.lp-bar{display:flex;align-items:center;gap:.75rem}
.lp-tl{position:relative;height:24px;cursor:pointer;touch-action:none;outline:none}
.lp-tl-track{position:absolute;left:0;right:0;top:50%;height:4px;margin-top:-2px;border-radius:2px;background:rgba(128,128,128,.35);overflow:hidden;transition:height .1s,margin .1s}
.lp-tl:hover .lp-tl-track,.lp-tl-drag .lp-tl-track,.lp-tl:focus-visible .lp-tl-track{height:6px;margin-top:-3px}
.lp-tl-buf{position:absolute;top:0;bottom:0;background:rgba(59,125,221,.35)}
.lp-tl-fill{position:absolute;left:0;top:0;bottom:0;background:var(--bs-primary,#3b7ddd)}
.lp-tl-knob{position:absolute;top:50%;width:14px;height:14px;margin:-7px 0 0 -7px;border-radius:50%;background:var(--bs-primary,#3b7ddd);box-shadow:0 0 0 2px var(--bs-body-bg,#fff)}
.lp-tl:focus-visible .lp-tl-knob{box-shadow:0 0 0 2px var(--bs-body-bg,#fff),0 0 0 4px rgba(59,125,221,.5)}
.lp-tl-hover{position:absolute;top:4px;bottom:4px;width:2px;margin-left:-1px;background:rgba(128,128,128,.8);pointer-events:none}
.lp-tl-prev{position:absolute;bottom:calc(100% + 1.4rem);transform:translateX(-50%);width:160px;height:90px;border-radius:.25rem;background-color:#000;background-repeat:no-repeat;box-shadow:0 2px 8px rgba(0,0,0,.5);pointer-events:none}
.lp-tl-tip{position:absolute;bottom:100%;transform:translateX(-50%);background:#212529;color:#fff;font-size:.75rem;line-height:1.2;padding:.15rem .4rem;border-radius:.25rem;white-space:nowrap;pointer-events:none}
.lp-pos,.lp-dur{min-width:3.2em;font-variant-numeric:tabular-nums}
.lp-main{flex:1 1 auto;min-width:0;display:flex;flex-direction:column;gap:.2rem}
.lp-head{min-width:0}
.lp-media{flex:0 0 auto;cursor:pointer}
.lp-media.lp-introing{position:relative}.lp-media.lp-introing>video:not(.lp-intro){display:none}
.lp-intro-skip{position:absolute;right:.5rem;bottom:.5rem;z-index:5}
/* Full window and fullscreen: the controls lie over the bottom of the video. */
#libPlayer.lp-fullwin .lp-intro-skip,#libPlayer:fullscreen .lp-intro-skip{bottom:auto;top:1rem;right:1rem}
.lp-media video{width:160px;height:90px;object-fit:contain;display:block}
.lp-cover{width:64px;height:64px;object-fit:cover;border-radius:.375rem;display:block}
.lp-cover.lp-cover-video{flex:0 0 auto;width:auto;height:90px;aspect-ratio:2/3}
.lp-expanded .lp-cover.lp-cover-video,#libPlayer:fullscreen .lp-cover-video,#libPlayer.lp-fullwin .lp-cover-video{width:auto;height:110px;margin:0}
#libPlayer.lp-overlay .lp-cover-video{position:absolute;left:1.25rem;bottom:max(1rem,env(safe-area-inset-bottom));z-index:3;height:120px;transition:opacity .35s;box-shadow:0 2px 12px rgba(0,0,0,.6)}
#libPlayer.lp-overlay:has(.lp-cover-video) .lp-main{padding-left:calc(1.25rem + 80px + 1rem)}
#libPlayer.lp-overlay.lp-idle .lp-cover-video{opacity:0;pointer-events:none}
.lp-cover,.lp-about-box img,.lib-detail-cover{cursor:zoom-in}
.gmd-zoom{position:fixed;inset:0;z-index:2100;background:rgba(0,0,0,.88);display:flex;align-items:center;justify-content:center;cursor:zoom-out;padding:1rem}
.gmd-zoom img{max-width:100%;max-height:100%;object-fit:contain;border-radius:.375rem;box-shadow:0 8px 32px rgba(0,0,0,.6)}
.lp-lyrics{position:relative;max-height:38vh;overflow-y:auto;text-align:center;font-size:1.3rem;line-height:1.55;padding:.25rem .5rem 1rem;scroll-behavior:smooth}
.lp-lyrics .lp-ly{opacity:.4;transition:opacity .25s,transform .25s;cursor:pointer;padding:.05rem 0}
.lp-lyrics .lp-ly.now{opacity:1;font-weight:600;color:var(--bs-primary,#3b7ddd);transform:scale(1.06)}
.lp-lyrics .lp-ly.now .lp-w{opacity:.55;transition:opacity .08s,color .08s}
.lp-lyrics .lp-ly.now .lp-w.sung{opacity:1;color:var(--bs-warning,#ffc107)}
.lp-lyrics.lp-ly-plain{font-size:1rem}
#libPlayer.lp-kfs{position:fixed;inset:0;z-index:2060;max-height:none;border-radius:0;display:flex;flex-direction:column;justify-content:flex-end;
 background:#0b0d10;color:#f8f9fa}
#libPlayer.lp-kfs::before{content:"";position:absolute;inset:0;background:var(--lp-kfs-cover) center/cover no-repeat;filter:blur(28px) brightness(.35);
 transform:scale(1.1);z-index:-1}
#libPlayer.lp-kfs .lp-panel{flex:1 1 auto;display:flex;flex-direction:column;justify-content:center;min-height:0;max-height:none}
#libPlayer.lp-kfs .lp-media,#libPlayer.lp-kfs .lp-list,#libPlayer.lp-kfs .lp-chapters{display:none!important}
#libPlayer.lp-kfs .text-muted{color:#adb5bd!important}
#libPlayer.lp-kfs .lp-lyrics{max-height:none;flex:1 1 auto;font-size:clamp(1.6rem,4vw,3.2rem);line-height:1.45;padding:2rem 1rem}
#libPlayer.lp-kfs .lp-lyrics .lp-ly{opacity:.3}#libPlayer.lp-kfs .lp-lyrics .lp-ly.now{opacity:1;color:#fff;transform:scale(1.04)}
#libPlayer.lp-kfs .lp-lyrics .lp-ly.now .lp-w.sung{color:#ffc107}
#libPlayer.lp-kfs .lp-ly-note{font-size:.9rem}
#libPlayer.lp-kfs .lp-lyrics.lp-ly-plain .lp-ly{opacity:.9}
#libPlayer.lp-kfs .btn-outline-secondary{color:#dee2e6;border-color:rgba(255,255,255,.35)}.lp-lyrics.lp-ly-plain .lp-ly{opacity:.9;cursor:default}
#libPlayer .lp-lyricsbtn.active,#libPlayer .lp-karaoke.active{color:#fff;background:var(--bs-primary,#3b7ddd);border-color:var(--bs-primary,#3b7ddd)}
.lp-cast-screen{width:160px;height:90px;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:.25rem;background:#111;color:#e9ecef;border-radius:.375rem;text-align:center;overflow:hidden;padding:.25rem}
.lp-cast-screen img{max-height:60%;max-width:100%;object-fit:contain;border-radius:.25rem}
.lp-expanded .lp-cast-screen{width:100%;height:40vh}
#libPlayer .lp-cast.active{color:#fff;background:var(--bs-primary,#3b7ddd);border-color:var(--bs-primary,#3b7ddd)}
.lp-panel{display:none}
.lp-expanded .lp-panel{display:block}
.lp-expanded .lp-bar{flex-wrap:wrap}
.lp-expanded .lp-media{flex-basis:100%}
.lp-expanded .lp-media video{width:100%;height:auto;max-height:55vh}
.lp-expanded .lp-cover{width:160px;height:160px;margin:0 auto}
body.lp-docked{padding-bottom:var(--lp-h,0)}
body.lp-docked .modal-dialog{margin-bottom:calc(var(--lp-h,0px) + var(--bs-modal-margin,1.75rem))}
body.lp-docked .modal-dialog-scrollable{height:calc(100% - var(--bs-modal-margin,1.75rem)*2 - var(--lp-h,0px))}
body.lp-docked .modal-dialog-centered{min-height:calc(100% - var(--bs-modal-margin,1.75rem)*2 - var(--lp-h,0px))}
@media (max-width:575px){.lp-lyrics{font-size:1.05rem;max-height:32vh}.lp-media video,.lp-cast-screen{width:96px;height:54px}#libPlayer:not(.lp-expanded) .lp-cast-screen img,#libPlayer:not(.lp-expanded) .lp-cast-screen div{display:none}.lp-cover{width:48px;height:48px}#libPlayer:not(.lp-expanded):not(.lp-fullwin) .lp-cover.lp-cover-video{width:auto;height:54px}.lp-vol{display:none}}
#libPlayer:fullscreen,#libPlayer.lp-fullwin{background:#000;color:#fff;padding:1rem;display:flex;flex-direction:column;justify-content:center;overflow:auto}
#libPlayer.lp-fullwin{top:0;height:100vh;height:100dvh;z-index:1080;border-top:0;box-shadow:none;padding-bottom:max(1rem,env(safe-area-inset-bottom))}
body.lp-fullwin-on{overflow:hidden}
body.lp-fullwin-on #toastContainer{z-index:1090!important}
#libPlayer:fullscreen .lp-bar,#libPlayer.lp-fullwin .lp-bar{flex-wrap:wrap}
#libPlayer:fullscreen .lp-media,#libPlayer.lp-fullwin .lp-media{flex-basis:100%}
#libPlayer:fullscreen video{width:100%;height:auto;max-height:calc(100vh - 8rem)}
#libPlayer.lp-fullwin video{width:100%;height:auto;max-height:calc(100vh - 9rem);max-height:calc(100dvh - 9rem)}
#libPlayer:fullscreen .lp-panel,#libPlayer.lp-fullwin .lp-panel{display:none!important}
#libPlayer.lp-kfs .lp-panel,#libPlayer.lp-kfs:fullscreen .lp-panel{display:flex!important}
#libPlayer.lp-kfs,#libPlayer.lp-kfs:fullscreen{flex-direction:column;justify-content:flex-end;align-items:stretch}
#libPlayer:fullscreen .btn-outline-secondary,#libPlayer.lp-fullwin .btn-outline-secondary{color:#fff;border-color:#adb5bd}
#libPlayer.lp-fullwin .text-muted{color:#ced4da!important}
#libPlayer.lp-overlay{padding:0}
#libPlayer.lp-overlay .lp-bar{position:absolute;inset:0;display:block}
#libPlayer.lp-overlay .lp-media{position:absolute;inset:0;display:flex;align-items:center;justify-content:center}
#libPlayer.lp-overlay .lp-media video{width:100%;height:100%;max-height:none;object-fit:contain}
#libPlayer.lp-overlay .lp-main{position:absolute;left:0;right:0;bottom:0;z-index:2;padding:3rem 1.25rem max(1rem,env(safe-area-inset-bottom));
 background:linear-gradient(to bottom,rgba(0,0,0,0),rgba(0,0,0,.55) 35%,rgba(0,0,0,.85));transition:opacity .35s}
#libPlayer.lp-overlay.lp-idle .lp-main{opacity:0;pointer-events:none}
#libPlayer.lp-overlay.lp-idle{cursor:none}
#libPlayer .lp-about-box{position:absolute;right:1rem;bottom:calc(100% + .5rem);z-index:5;width:min(30rem,calc(100vw - 2rem));max-height:65vh;overflow:auto;
 background:rgba(25,32,42,.96);color:#e9ecef;border-radius:.6rem;box-shadow:0 .5rem 2rem rgba(0,0,0,.45);padding:1rem}
#libPlayer.lp-fullwin .lp-about-box,#libPlayer:fullscreen .lp-about-box{top:1rem;bottom:auto;max-height:calc(100% - 9rem)}
#libPlayer .lp-about-box img{width:96px;border-radius:.4rem;float:left;margin:0 .9rem .5rem 0}
#libPlayer .lp-about-box .lp-about-ep{clear:both;border-top:1px solid rgba(255,255,255,.15);margin-top:.75rem;padding-top:.75rem}
#libPlayer .lp-about-box p{font-size:.875rem;white-space:pre-line;margin:.35rem 0 0}
#libPlayer .lp-fx{position:absolute;left:1rem;bottom:calc(100% + .5rem);z-index:6;width:min(26rem,calc(100vw - 2rem));max-height:65vh;display:flex;flex-direction:column;
 background:rgba(25,32,42,.96);color:#e9ecef;border-radius:.6rem;box-shadow:0 .5rem 2rem rgba(0,0,0,.45)}
#libPlayer.lp-fullwin .lp-fx,#libPlayer:fullscreen .lp-fx{top:1rem;bottom:auto;max-height:calc(100% - 9rem)}
#libPlayer .lp-fx-head{display:flex;align-items:center;gap:.5rem;padding:.55rem .75rem;cursor:move;touch-action:none;user-select:none;border-bottom:1px solid rgba(255,255,255,.15)}
#libPlayer .lp-fx-body{overflow:auto;padding:0 1rem .9rem}
.lp-vol,.lib-size{-webkit-appearance:none;appearance:none;height:4px;border-radius:2px;cursor:pointer;background:linear-gradient(to right,var(--bs-primary,#3b7ddd) var(--v,100%),rgba(128,128,128,.35) var(--v,100%))}
.lp-vol::-webkit-slider-runnable-track,.lib-size::-webkit-slider-runnable-track{height:4px;background:transparent}
.lp-vol::-webkit-slider-thumb,.lib-size::-webkit-slider-thumb{-webkit-appearance:none;width:14px;height:14px;margin-top:-5px;border:0;border-radius:50%;background:var(--bs-primary,#3b7ddd);box-shadow:0 0 0 2px var(--bs-body-bg,#fff)}
.lp-vol::-moz-range-track,.lib-size::-moz-range-track{height:4px;background:transparent}
.lp-vol::-moz-range-thumb,.lib-size::-moz-range-thumb{width:14px;height:14px;border:0;border-radius:50%;background:var(--bs-primary,#3b7ddd);box-shadow:0 0 0 2px var(--bs-body-bg,#fff)}
.lp-grip{cursor:grab;touch-action:none}.lp-list .active .lp-drop{visibility:hidden}.lp-dragging{opacity:.6;outline:2px dashed var(--bs-primary,#3b7ddd)}
` + playerEqCSS + partyScreenCSS + playerPartyGuestsCSS + playerPartyQuizCSS + mediaFxCSS

const playerJS = `
// gmdZoom shows a cover big (the original for the Library's covers); a
// click or Escape closes it.
function gmdZoom(src) {
	if (!src) { return; }
	if (src.indexOf('/library/cover/') === 0 && src.indexOf('size=') < 0) {
		src += (src.indexOf('?') < 0 ? '?' : '&') + 'size=full';
	}
	var o = document.createElement('div');
	o.className = 'gmd-zoom';
	o.setAttribute('role', 'dialog');
	o.setAttribute('aria-label', _t('Cover'));
	var img = document.createElement('img');
	img.alt = '';
	img.src = src;
	o.appendChild(img);
	function close() { o.remove(); document.removeEventListener('keydown', key, true); }
	function key(e) { if (e.key === 'Escape') { e.stopPropagation(); e.preventDefault(); close(); } }
	o.addEventListener('click', close);
	document.addEventListener('keydown', key, true);
	document.body.appendChild(o);
}
document.addEventListener('click', function (e) {
	var img = e.target.closest && e.target.closest('.lp-cover, .lp-about-box img, .lib-detail-cover');
	if (!img) { return; }
	e.preventDefault();
	e.stopPropagation();
	gmdZoom(img.getAttribute('src'));
});

// ---- Player ----
// The player is a bar docked at the bottom of the page with its own
// controls. Direct files can be seeked by the browser; repackaged and
// converted streams restart at the wanted position (start=seconds) unless it
// is already buffered, so the player keeps its own position (lp.offset).
// Multi-part audiobooks get one timeline across their parts (lp.book), and
// the next entry is loaded ahead so it starts without a gap (lp.pre).
var lp = null;

// lpStore keeps the Library's and the player's settings (saved views, sizes,
// volume, languages) in the account (window.gmdSettings, saved to the
// server shortly after a change), so they follow it to every browser.
// Settings this browser saved before that are taken over on first use.
var lpSettingsTimer = null;

// libReport asks why a file is wrong and reports it to the admins.
function libReport(type, id, label) {
	var old = document.getElementById('libReportBox');
	if (old) { old.lpClose(); }
	// A dimmed backdrop under a bordered dialog, so it reads as a window
	// over the detail view; a click beside it or Esc cancels.
	var wrap = document.createElement('div');
	wrap.id = 'libReportBox';
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center';
	wrap.style.zIndex = 2100; wrap.style.background = 'rgba(0,0,0,.55)';
	var box = document.createElement('div');
	// Dark on white also over a full-screen player (white text there).
	box.className = 'card shadow-lg bg-white text-dark border border-2 border-warning';
	box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.setAttribute('aria-labelledby', 'libReportTitle');
	box.style.width = 'min(26rem, 92vw)';
	box.innerHTML = '<div class="card-header bg-warning-subtle d-flex align-items-center border-bottom border-warning">' +
		'<h6 class="mb-0 flex-grow-1 text-dark" id="libReportTitle"><i class="fas fa-flag me-2 text-warning"></i>' + _t('Report a wrong file') + '</h6>' +
		'<button type="button" class="btn-close lib-report-cancel" aria-label="' + _t('Close') + '"></button></div>' +
		'<div class="card-body"><div class="small text-muted mb-2 text-break lib-report-label"></div>' +
		'<label class="form-label small" for="libReportReason">' + _t('What is wrong?') + '</label>' +
		'<select class="form-select form-select-sm mb-2" id="libReportReason"><option value="quality">' + _t('Bad quality') + '</option>' +
		'<option value="language">' + _t('Wrong language') + '</option><option value="content">' + _t('Wrong content') + '</option><option value="other">' + _t('Something else') + '</option></select>' +
		'<label class="form-label small" for="libReportNote">' + _t('Note (optional)') + '</label>' +
		'<textarea class="form-control form-control-sm mb-3" id="libReportNote" rows="2" maxlength="500"></textarea>' +
		'<div class="text-end"><button type="button" class="btn btn-sm btn-secondary me-2 lib-report-cancel">' + _t('Cancel') + '</button>' +
		'<button type="button" class="btn btn-sm btn-warning lib-report-send">' + _t('Report') + '</button></div></div>';
	wrap.appendChild(box);
	var close = function () { wrap.remove(); document.removeEventListener('keydown', onKey, true); };
	var onKey = function (e) { if (e.key === 'Escape') { e.stopPropagation(); close(); } };
	wrap.lpClose = close;
	document.addEventListener('keydown', onKey, true);
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	box.querySelectorAll('.lib-report-cancel').forEach(function (b) { b.addEventListener('click', close); });
	box.querySelector('.lib-report-label').textContent = label;
	box.querySelector('.lib-report-send').addEventListener('click', function () {
		var form = new URLSearchParams({ type: type, id: String(id), reason: box.querySelector('#libReportReason').value,
			note: box.querySelector('#libReportNote').value, csrf_token: lpCsrf() });
		fetch('/library/report', { method: 'POST', credentials: 'same-origin', body: form, headers: { 'X-CSRF-Token': lpCsrf() } })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
			.then(function () { close(); libNotify('success', _t('Reported - an admin will look at it.')); })
			.catch(function (e) { libNotify('error', _t('Not reported: ') + e.message); });
	});
	// In full screen only the full-screen element is shown.
	(document.fullscreenElement || document.body).appendChild(wrap);
	box.querySelector('#libReportReason').focus();
}

// lpCsrf is the page's CSRF token (the Library's, else the cookie's: the
// Calendar has the player without the Library script).
function lpCsrf() {
	if (typeof libCsrf !== 'undefined') { return libCsrf; }
	var m = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
	return m ? decodeURIComponent(m[1]) : '';
}
function lpStore(key, value) {
	var s = window.gmdSettings || (window.gmdSettings = {});
	if (value === undefined) {
		if (Object.prototype.hasOwnProperty.call(s, key)) { return s[key]; }
		var old = lpLocal(key);
		if (old !== null) { s[key] = old; lpSaveSettings(); }
		return old;
	}
	s[key] = String(value);
	lpSaveSettings();
}

// lpLocal reads what this browser stored per account before (the built-in
// admin's from before accounts existed: no prefix).
function lpLocal(key) {
	if (window.lpShareRoot) { return null; }
	var user = window.gmdUser || 'admin';
	try {
		var v = localStorage.getItem('u:' + user + ':' + key);
		return v === null && user === 'admin' ? localStorage.getItem(key) : v;
	} catch (e) { return null; }
}

function lpSaveSettings() {
	if (window.lpShareRoot) { return; }
	clearTimeout(lpSettingsTimer);
	lpSettingsTimer = setTimeout(function () {
		fetch('/account/settings', { method: 'POST', credentials: 'same-origin', keepalive: true,
			headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': lpCsrf() }, body: JSON.stringify(window.gmdSettings) }).catch(function () {});
	}, 1500);
}

// The measured connection is kept per browser (it is the device's network)
// in a cookie that expires after player_speedtest_minutes: a laptop that
// moves to another network measures again.
function lpNetCookie(kbps) {
	if (kbps === undefined) {
		var m = /(?:^|; )gmd_net=(\d+)/.exec(document.cookie);
		return m ? +m[1] : 0;
	}
	document.cookie = 'gmd_net=' + kbps + '; max-age=' + ((window.gmdNetMinutes || 30) * 60) + '; path=/; SameSite=Lax';
}

// lpNet is what a stream can get: the connection, at most the server's
// share of player_max_bandwidth.
function lpNet() {
	var server = (lp && lp.info && lp.info.serverKbps) || 0;
	if (!lp || !lp.net) { return server; }
	return server ? Math.min(lp.net, server) : lp.net;
}

// lpReport sends the position to the server (play history, resume, the
// admins' Now Playing); its answer can stop the player with a message.
// watched: the file just reached the watched mark (the Library refreshes).
function lpReport(state, pos, watched) {
	if (!lp || !lp.info || !lp.sid) { return; }
	var shared = !!window.lpShareRoot;
	if (shared && !window.lpShareProgress) { return; }
	var it = lpItem(), m = lp.info.meta || {}, mine = lp, q = lpQ('.lp-quality');
	var body = new URLSearchParams({ sid: lp.sid, kind: it.kind, id: it.id, state: state,
		pos: String(Math.floor(pos === undefined ? lpPosition() : pos)), dur: String(Math.floor(lp.info.duration || 0)),
		title: [m.title || it.label, m.sub || lpEntry()].filter(Boolean).join(' · '), quality: q ? q.value : '',
		mode: lp.cast ? 'cast' : lpAirPlaying() ? 'airplay' : lp.hlsSid ? 'hls' : (q && q.value !== 'original') ? 'transcode' : (lp.info.mode || '') });
	fetch(shared ? window.lpShareProgress : '/library/play/progress', { method: 'POST', credentials: 'same-origin', body: body, keepalive: state === 'stop',
		headers: shared ? {} : { 'X-CSRF-Token': lpCsrf() } })
		.then(function (r) { return r.ok ? r.json() : null; })
		.then(function (d) {
			if (d && d.stop && lp === mine) { lp.sid = ''; lpGuestsEnd(false); lpClose(true); lpStoppedNote(d.message); }
			if (shared) { return; }
			if (state === 'end' || watched) { libPlayFinished(it.kind, it.id); }
			if (state === 'end' || state === 'stop' || watched) { libRefreshContinue(); }
			// The entry's card shows it watched: at the mark, and at the end
			// (a short file may reach the mark before the server counts it).
			if (watched || state === 'end') { libRefreshGridBehind(); }
		})
		.catch(function () {});
}

// libPlayFinished shows a file that played to the end as watched in an
// open detail dialog (its row's button, play button and filter state).
function libPlayFinished(kind, id) {
	if (typeof libWatchedRow !== 'function') { return; }
	document.querySelectorAll('tr[data-wid="' + id + '"]').forEach(function (row) {
		if (row.querySelector('[data-play-kind="' + kind + '"]')) { libWatchedRow(row, kind, id, true); }
	});
}

// libRefreshGridBehind reloads the Library grid on its page (the cards
// show what was watched), when the page has one.
function libRefreshGridBehind() {
	if (typeof libReloadGrid === 'function' && document.getElementById('libGrid')) { libReloadGrid(); }
}

// libRefreshContinue reloads the Library's Continue and Next up rows: what
// finished leaves them, what stopped part-way comes in.
function libRefreshContinue() {
	var rows = document.getElementById('libContinueRows'), group = document.querySelector('#libForm [name="group"]');
	if (!rows || !group) { return; }
	fetch('/library/continue-rows?group=' + encodeURIComponent(group.value), { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.text() : null; })
		.then(function (html) { if (html !== null && rows.isConnected) { rows.outerHTML = html; } })
		.catch(function () {});
}

// lpStoppedNote shows an admin's message until it is closed.
function lpStoppedNote(msg) {
	var n = document.createElement('div');
	n.className = 'card shadow border-warning position-fixed end-0 m-3';
	n.style.zIndex = 2100; n.style.width = 'min(28rem, 92vw)'; n.style.bottom = '5rem'; n.setAttribute('role', 'alert');
	n.innerHTML = '<div class="card-body d-flex gap-3 align-items-start"><i class="fa-solid fa-circle-stop text-warning fs-4"></i>' +
		'<div class="flex-grow-1"><div class="fw-semibold mb-1">' + _t('Playback stopped by an admin') + '</div><div class="lp-stop-msg small"></div></div>' +
		'<button type="button" class="btn-close" aria-label="' + _t('Close') + '"></button></div>';
	n.querySelector('.lp-stop-msg').textContent = msg || '';
	n.querySelector('.btn-close').addEventListener('click', function () { n.remove(); });
	document.body.appendChild(n);
}

function lpFmt(t) {
	if (!isFinite(t) || t < 0) { t = 0; }
	var h = Math.floor(t / 3600), m = Math.floor(t % 3600 / 60), sec = Math.floor(t % 60);
	return (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(sec).padStart(2, '0');
}

// libPlayFirst plays a list where the account left it: the file played
// last (the next one when that was finished), else the first one not
// watched yet (series: the next episode), else from the start. Albums
// always start at the first track.
function libPlayFirst(list) {
	var btns = libPlayButtons(list);
	if (btns.length) { libPlay(btns[libPlayStart(btns)]); }
}

// libPlayStart is the index libPlayFirst starts at.
function libPlayStart(btns) {
	if (btns[0].dataset.playKind === 'track') { return 0; }
	var start = -1, last = btns.findIndex(function (b) { return b.dataset.last === '1'; });
	if (last >= 0) { start = btns[last].dataset.watched === '1' ? last + 1 : last; }
	if (start < 0 || start >= btns.length) { start = btns.findIndex(function (b) { return b.dataset.watched !== '1'; }); }
	return Math.max(start, 0);
}

// libContinue plays on from the Continue row: an audiobook with all its
// parts (one timeline), else the file itself.
function libContinue(kind, fileID, entryID, label, title, cover) {
	if (kind !== 'audiobook') { lpPlayList([{ kind: kind, id: String(fileID), label: label }], 0, title, cover); return; }
	fetch('/library/playlist?type=audiobook&id=' + entryID, { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			var list = (d.list || []).map(function (x) { return { kind: x.kind, id: String(x.id), label: x.label }; });
			var idx = list.findIndex(function (x) { return x.id === String(fileID); });
			lpPlayList(list.length ? list : [{ kind: kind, id: String(fileID), label: label }], Math.max(idx, 0), d.entry || title, d.cover || cover);
		})
		.catch(function (e) { libNotify('error', _t('Can\'t play: ') + e.message); });
}

// libContinueDrop removes a card from the Continue or Next up row (and the
// row once it's empty).
function libContinueDrop(btn, row, type, id) {
	var form = new URLSearchParams({ row: row, type: type, id: String(id), csrf_token: libCsrf });
	fetch('/library/continue-drop', { method: 'POST', credentials: 'same-origin', body: form, headers: { 'X-CSRF-Token': libCsrf } })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } })
		.then(function () {
			var card = btn.closest('.lib-continue-card'), list = card && card.parentElement;
			if (card) { card.remove(); }
			if (list && !list.querySelector('.lib-continue-card')) { list.parentElement.remove(); }
		})
		.catch(function (e) { libNotify('error', e.message); });
}

// libSuggestDrop takes a title out of "Suggested for you" for good.
function libSuggestDrop(btn, type, id) {
	var form = new URLSearchParams({ type: type, id: String(id), csrf_token: libCsrf });
	fetch('/library/suggest-drop', { method: 'POST', credentials: 'same-origin', body: form, headers: { 'X-CSRF-Token': libCsrf } })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } btn.closest('.lib-continue-card').remove(); })
		.catch(function (e) { libNotify('error', e.message); });
}

// libWatchedButton is the HTML of a row's watched toggle.
// libWatchVerb is how the watched state of a kind is called (watchVerb).
function libWatchVerb(kind) {
	if (kind === 'track' || kind === 'album' || kind === 'audiobook') { return 'heard'; }
	if (kind === 'book' || kind === 'comic') { return 'read'; }
	return 'watched';
}

// libWatchLabel is a label of the watched state of a kind: done (the state),
// undo (unmark the done state), mark, unmark.
function libWatchLabel(kind, which) {
	var v = libWatchVerb(kind);
	var labels = {
		watched: { done: _t('Watched - click to mark as not watched'), mark: _t('Mark as watched'), unmark: _t('Mark as not watched') },
		heard: { done: _t('Heard - click to mark as not heard'), mark: _t('Mark as heard'), unmark: _t('Mark as not heard') },
		read: { done: _t('Read - click to mark as not read'), mark: _t('Mark as read'), unmark: _t('Mark as not read') }
	};
	return labels[v][which];
}

function libWatchedButton(kind, id, on) {
	return on
		? '<button type="button" class="btn btn-sm btn-success py-0 me-1" title="' + libWatchLabel(kind, 'done') + '" onclick="libWatched(\'' + kind + '\', ' + id + ', false, this)"><i class="fa-solid fa-check"></i></button>'
		: '<button type="button" class="btn btn-sm btn-outline-secondary py-0 me-1" title="' + libWatchLabel(kind, 'mark') + '" onclick="libWatched(\'' + kind + '\', ' + id + ', true, this)"><i class="fa-regular fa-eye"></i></button>';
}

// libWatchedRow shows a list row as watched or not.
function libWatchedRow(row, kind, id, on) {
	var play = row.querySelector('[data-play-id]'), btn = row.querySelector('button[onclick^="libWatched("]');
	if (play) { if (on) { play.dataset.watched = '1'; } else { delete play.dataset.watched; } }
	if (row.dataset.ws) { row.dataset.ws = on ? 'watched' : 'unwatched'; }
	if (btn) { btn.outerHTML = libWatchedButton(kind, id, on); }
}

// libWatchedPost marks files watched or not.
function libWatchedPost(kind, ids, on) {
	var form = new URLSearchParams({ kind: kind, watched: on ? '1' : '0', csrf_token: libCsrf });
	ids.forEach(function (id) { form.append('id', String(id)); });
	return fetch('/library/watched', { method: 'POST', credentials: 'same-origin', body: form, headers: { 'X-CSRF-Token': libCsrf } })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } });
}

// libWatched marks a file watched or not watched.
function libWatched(kind, id, on, btn) {
	libWatchedPost(kind, [id], on)
		.then(function () {
			var row = btn.closest('tr');
			if (row) { libWatchedRow(row, kind, id, on); } else { btn.outerHTML = libWatchedButton(kind, id, on); }
		})
		.catch(function (e) { libNotify('error', e.message); });
}

// libMarkShown marks the rows a list shows (all, or those its filters
// leave) watched or not watched.
function libMarkShown(el, kind, on) {
	var pane = el.closest('.tab-pane');
	var rows = [].filter.call(pane.querySelectorAll('tbody tr[data-wid]'), function (r) { return !r.classList.contains('d-none'); });
	if (!rows.length) { return; }
	libWatchedPost(kind, rows.map(function (r) { return r.dataset.wid; }), on)
		.then(function () {
			rows.forEach(function (r) { libWatchedRow(r, kind, r.dataset.wid, on); });
			libFilterList(el);
		})
		.catch(function (e) { libNotify('error', e.message); });
}

// libPlayGrid plays an episode of the episode view, then the ones after it
// on the page.
function libPlayGrid(btn) {
	var btns = [].slice.call(document.querySelectorAll('#libGrid [data-play-list="grid"]'))
		.sort(function (a, b) { return a.dataset.playOrder - b.dataset.playOrder; });
	var list = btns.map(function (b) { return { kind: b.dataset.playKind, id: b.dataset.playId, label: b.dataset.playLabel }; });
	lpPlayList(list, btns.indexOf(btn), '', '');
}

function libPlayButtons(list) {
	// Rows the list's search box hides don't play.
	return [].slice.call(document.querySelectorAll('#libModalBody [data-play-list="' + list + '"]'))
		.filter(function (b) { return !b.closest('tr.d-none'); })
		.sort(function (a, b) { return a.dataset.playOrder - b.dataset.playOrder; });
}

// libRowPlays is what a row's play button plays, as a list.
function libRowPlays(btns) {
	return btns.map(function (b) { return { kind: b.dataset.playKind, id: b.dataset.playId, label: b.dataset.playLabel }; });
}

function lpBtn(cls, icon, title) {
	return '<button type="button" class="btn btn-sm btn-outline-secondary ' + cls + '" title="' + title + '" aria-label="' + title + '"><i class="fa-solid ' + icon + '"></i></button>';
}

function lpQ(sel) { return document.querySelector('#libPlayer ' + sel); }

function libPlay(btn) {
	var list = libPlayButtons(btn.dataset.playList).map(function (b) { return { kind: b.dataset.playKind, id: b.dataset.playId, label: b.dataset.playLabel }; });
	var idx = list.findIndex(function (x) { return x.id === btn.dataset.playId; });
	var cover = document.querySelector('#libModalBody .lib-detail-cover');
	lpPlayList(list, idx, document.getElementById('libModalTitle').textContent, cover ? cover.getAttribute('src') : '');
}

// lpPlayList plays a list of files ({kind, id, label}) from index idx in the
// bottom bar; entry and cover describe what the list belongs to.
function lpPlayList(list, idx, entry, cover) {
	// Locked, nothing replaces what plays: the choice waits for its turn.
	if (lp && lpPin) { lpEnqueue('end', idx > 0 ? list.slice(idx) : list, entry, cover); return; }
	lpStop();
	// Shuffle and repeat are for music; speed and sleep timer for audiobooks.
	var music = !window.lpShareRoot && list.length > 0 && list[0].kind === 'track';
	var book = list.length > 0 && list[0].kind === 'audiobook';
	lp = { list: list, idx: idx < 0 ? 0 : idx, offset: 0, music: music, isBook: book, bookParts: book ? list.length : 0, hist: [], played: {},
		shuffle: music && lpStore('lp-shuffle') === '1', repeat: music ? (lpStore('lp-repeat') || 'off') : 'off' };
	// The entry the playlist belongs to, for the bar and the media keys.
	lp.entry = entry || '';
	lp.cover = cover || '';
	lp.sid = (Date.now().toString(36) + Math.random().toString(36).slice(2, 10)).replace(/[^a-z0-9]/g, '').slice(0, 24);
	var box = document.getElementById('libPlayer');
	box.classList.remove('d-none', 'lp-expanded');
	var rates = [0.75, 1, 1.25, 1.5, 1.75, 2], jump = lpJumpSecs(book);
	var eq = music && lpEqCan(), fxTitle = music ? _t('Equalizer') : _t('Filters and transforms of the picture');
	if (eq) { lpEqWake(); }
	box.innerHTML =
		'<div class="lp-panel">' +
		'<div class="lp-lyrics d-none" aria-live="polite"></div>' +
		'<div class="lp-chapters d-flex flex-wrap gap-1 mb-2 d-none"></div>' +
		'<div class="lp-list list-group mb-2 d-none" style="max-height:30vh;overflow-y:auto;position:relative"></div></div>' +
		'<div class="lp-fx d-none" data-bs-theme="dark" role="dialog" aria-label="' + fxTitle + '">' +
		'<div class="lp-fx-head" title="' + _t('Drag to move') + '"><i class="fa-solid fa-grip-vertical opacity-50"></i>' +
		'<span class="fw-semibold flex-grow-1 lp-fx-title">' + fxTitle + '</span>' +
		'<button type="button" class="btn-close btn-close-white" aria-label="' + _t('Close') + '"></button></div>' +
		'<div class="lp-fx-body"></div></div>' +
		'<div class="lp-bar">' +
		'<div class="lp-media"></div>' +
		'<div class="lp-main">' +
		'<div class="d-flex align-items-center gap-2 lp-head">' +
		'<div class="text-truncate"><span class="lp-title fw-semibold"></span> <span class="small text-muted lp-entry"></span></div>' +
		'<span class="small text-muted text-truncate lp-info"></span><span class="small text-muted text-nowrap lp-buf"></span></div>' +
		'<div class="lp-seek d-flex align-items-center gap-2">' +
		'<button type="button" class="btn btn-link btn-sm p-0 text-reset text-decoration-none small lp-pos" title="' + _t('Jump to a time: click and type it, e.g. 1:23:45') + '">0:00</button>' +
		'<input type="text" class="form-control form-control-sm d-none lp-goto" inputmode="numeric" placeholder="' + _t('h:mm:ss') + '" aria-label="' + _t('Jump to time') + '" style="width:6rem">' +
		'<div class="flex-grow-1 lp-tl" role="slider" tabindex="0" aria-label="' + _t('Position') + '" aria-valuemin="0" title="' + _t('Click or drag to jump') + '">' +
		'<div class="lp-tl-track"><div class="lp-tl-buf"></div><div class="lp-tl-fill"></div></div>' +
		'<div class="lp-tl-hover d-none"></div><div class="lp-tl-knob"></div><div class="lp-tl-prev d-none"></div><div class="lp-tl-tip d-none"></div></div>' +
		'<span class="small lp-dur">0:00</span></div>' +
		'<div class="d-flex flex-wrap align-items-center gap-1 lp-controls">' +
		lpBtn('lp-prev', 'fa-backward-step', _t('Previous (P)')) + lpBtn('lp-back', 'fa-rotate-left', _tf('Back %d seconds (←)', jump)) +
		'<button type="button" class="btn btn-sm btn-primary lp-play" title="' + _t('Play or pause (Space)') + '" aria-label="' + _t('Play or pause') + '"><i class="fa-solid fa-play"></i></button>' +
		lpBtn('lp-fwd', 'fa-rotate-right', _tf('Forward %d seconds (→)', jump)) + lpBtn('lp-next', 'fa-forward-step', _t('Next (N)')) +
		(music ? lpBtn('lp-shuffle', 'fa-shuffle', _t('Shuffle')) + lpBtn('lp-repeat', 'fa-repeat', _t('Repeat')) +
			lpBtn('lp-lyricsbtn', 'fa-align-center', _t('Lyrics')) +
			lpBtn('lp-karaoke', 'fa-microphone-lines', _t('Karaoke: without vocals, with the lyrics')) +
			(eq ? lpBtn('lp-eqbtn', 'fa-sliders', _t('Equalizer')) + lpBtn('lp-partybtn', 'fa-champagne-glasses', _t('Party')) : '') +
			lpBtn('lp-kfull d-none', 'fa-expand', _t('Karaoke in full screen (Esc ends it)')) : '') +
		(book ? '<select class="form-select form-select-sm w-auto lp-rate" title="' + _t('Speed') + '" aria-label="' + _t('Speed') + '">' +
			rates.map(function (r) { return '<option value="' + r + '">' + r + '×</option>'; }).join('') + '</select>' +
			'<select class="form-select form-select-sm w-auto lp-sleep" title="' + _t('Sleep timer') + '" aria-label="' + _t('Sleep timer') + '">' +
			'<option value="">' + _t('Sleep: off') + '</option><option value="15">' + _t('15 min') + '</option><option value="30">' + _t('30 min') + '</option>' +
			'<option value="45">' + _t('45 min') + '</option><option value="60">' + _t('60 min') + '</option>' +
			'<option value="chapter">' + _t('End of chapter') + '</option><option value="file">' + _t('End of part') + '</option></select>' : '') +
		'<span class="flex-grow-1"></span>' +
		lpBtn('lp-mute', 'fa-volume-high', _t('Mute (M)')) +
		'<input type="range" class="lp-vol" style="width:5rem" min="0" max="1" step="0.05" aria-label="' + _t('Volume') + '">' +
		'<select class="form-select form-select-sm w-auto lp-audio d-none" style="max-width:14rem" title="' + _t('Audio track') + '" aria-label="' + _t('Audio track') + '"></select>' +
		'<select class="form-select form-select-sm w-auto lp-subs d-none" style="max-width:14rem" title="' + _t('Subtitles') + '" aria-label="' + _t('Subtitles') + '"></select>' +
		'<select class="form-select form-select-sm w-auto lp-quality" style="max-width:22rem" aria-label="' + _t('Quality') + '"></select>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary lp-airplay d-none" title="' + _t('Play on an Apple TV (AirPlay)') + '" aria-label="' + _t('Play on an Apple TV (AirPlay)') + '">' + lpAirPlayIcon + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary lp-cast d-none" title="' + _t('Play on a Chromecast') + '" aria-label="' + _t('Play on a Chromecast') + '"><i class="fa-brands fa-chromecast"></i></button>' +
		lpBtn('lp-castinfo d-none', 'fa-tv', _t('Play on a TV or speaker')) +
		(!music && !book ? lpBtn('lp-fxbtn', 'fa-sliders', _t('Filters and transforms of the picture')) : '') +
		lpBtn('lp-about', 'fa-circle-info', _t('Details (I)')) +
		(window.gmdCanReport ? lpBtn('lp-report', 'fa-flag', _t('Report this file as wrong (quality, language, content)')) : '') +
		lpBtn('lp-show-chapters d-none', 'fa-bookmark', _t('Show the chapters')) +
		lpBtn('lp-show-list d-none', 'fa-list', _t('Show the playlist')) +
		lpBtn('lp-expand', 'fa-up-right-and-down-left-from-center', _t('Bigger or smaller')) +
		lpBtn('lp-full', 'fa-expand', _t('Full screen (F)')) +
		'<button type="button" class="btn btn-sm btn-outline-danger lp-close" title="' + _t('Close the player') + '" aria-label="' + _t('Close the player') + '"><i class="fa-solid fa-xmark"></i></button>' +
		'</div></div></div>';
	lpQ('.lp-entry').textContent = lp.entry && lp.entry !== list[lp.idx].label ? '· ' + lp.entry : '';
	lpQ('.lp-about').addEventListener('click', function () { lpAbout(); });
	if (lpQ('.lp-partybtn')) { lpQ('.lp-partybtn').addEventListener('click', function () { lpFx(undefined, true); }); }
	if (lpFxBtn()) {
		lpFxBtn().addEventListener('click', function () { lpFx(); });
		lpQ('.lp-fx .btn-close').addEventListener('click', function () { lpFx(false); });
		// The keys of the player rest while a slider or list has the focus.
		lpQ('.lp-fx').addEventListener('keydown', function (e) {
			if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); var b = lp.fxParty ? lpQ('.lp-partybtn') : lpFxBtn(); lpFx(false); b.focus(); }
		});
		lpFxDrag();
		lpEqShow();
	}
	lpQ('.lp-cast').addEventListener('click', lpCastToggle);
	lpQ('.lp-castinfo').addEventListener('click', lpCastInfo);
	if (lpQ('.lp-kfull')) { lpQ('.lp-kfull').addEventListener('click', lpKaraokeFull); }
	lpQ('.lp-airplay').addEventListener('click', function () { if (lp && lp.el && lp.el.webkitShowPlaybackTargetPicker) { lp.el.webkitShowPlaybackTargetPicker(); } });
	var rep = lpQ('.lp-report');
	if (rep) {
		rep.addEventListener('click', function () {
			var it = lpItem(), m = (lp.info && lp.info.meta) || {};
			libReport({ movie: 'movie', episode: 'series', track: 'album', audiobook: 'audiobook' }[it.kind], it.id,
				[m.title || it.label, m.sub].filter(Boolean).join(' · '));
		});
	}
	lpQ('.lp-expand').addEventListener('click', function () {
		lp.sized = true;
		var cur = lpSize();
		lpSetSize(cur === 'mini' ? 'expanded' : cur === 'expanded' && !lp.audio ? 'fullwin' : 'mini');
	});
	// Chapters and playlist are hidden until asked for; showing one makes
	// the player big.
	[['.lp-show-chapters', '.lp-chapters'], ['.lp-show-list', '.lp-list']].forEach(function (p) {
		if (!lpQ(p[0])) { return; }
		lpQ(p[0]).addEventListener('click', function () {
			var part = lpQ(p[1]), show = part.classList.contains('d-none');
			part.classList.toggle('d-none', !show);
			this.classList.toggle('active', show);
			if (show && lpSize() !== 'expanded') { lp.sized = true; lpSetSize('expanded'); }
			if (show && p[1] === '.lp-list') {
				var cur = part.querySelector('.active');
				if (cur) { part.scrollTop = cur.offsetTop - part.clientHeight / 2; }
			}
			lpDockSpace();
		});
	});
	lpQ('.lp-quality').addEventListener('change', function () {
		// Music keeps its bitrate; a video quality picked here holds until
		// the player closes (the account's settings choose the next time).
		if (lp.info && lp.info.audio) { lpStore('lp-q-audio', this.value); } else { lp.qPicked = this.value; }
		lpDiscardPre();
		lpStart(lpPosition());
	});
	lpQ('.lp-audio').addEventListener('change', function () {
		var t = (lp.info.audioTracks || [])[+this.value];
		lpStore('lp-audio-lang', t && t.lang ? t.lang : '');
		lp.sel.audio = +this.value;
		lpDiscardPre();
		lpStart(lpPosition());
	});
	lpQ('.lp-subs').addEventListener('change', function () { lpSetSub(this.value, true); });
	lpTimeline();
	lpQ('.lp-play').addEventListener('click', lpToggle);
	lpQ('.lp-mute').addEventListener('click', function () { if (lp.el) { lp.el.muted = !lp.el.muted; } });
	lpQ('.lp-vol').addEventListener('input', function () { lpVolShow(+this.value); if (lp.el) { lp.el.muted = false; lpVolume(+this.value); } });
	lpQ('.lp-full').addEventListener('click', lpFullscreen);
	lpQ('.lp-prev').addEventListener('click', function () { lpStep(-1, false); });
	lpQ('.lp-back').addEventListener('click', function () { lpJump(-lpJumpSecs()); });
	lpQ('.lp-fwd').addEventListener('click', function () { lpJump(lpJumpSecs()); });
	lpQ('.lp-next').addEventListener('click', function () { lpStep(1, false); });
	lpQ('.lp-close').addEventListener('click', function () { lpClose(); });
	if (music) {
		lpQ('.lp-shuffle').addEventListener('click', function () {
			if (lpLocked()) { return; }
			lp.shuffle = !lp.shuffle; lp.played = {}; lp.played[lp.idx] = true;
			lpStore('lp-shuffle', lp.shuffle ? '1' : '0'); lpDiscardPre(); lpShowModes();
		});
		lpQ('.lp-repeat').addEventListener('click', function () {
			if (lpLocked()) { return; }
			lp.repeat = { off: 'all', all: 'one', one: 'off' }[lp.repeat] || 'off';
			lpStore('lp-repeat', lp.repeat); lpDiscardPre(); lpShowModes();
		});
		lpShowModes();
		lpGuestsResume();
		lpGuestsShow();
		lpQ('.lp-karaoke').addEventListener('click', lpKaraokeToggle);
		lpQ('.lp-lyricsbtn').addEventListener('click', lpLyricsToggle);
	}
	if (book) {
		var rate = lpQ('.lp-rate');
		rate.value = String(parseFloat(lpStore('lp-rate')) || 1);
		if (!rate.value) { rate.value = '1'; }
		rate.addEventListener('change', function () { lpStore('lp-rate', this.value); lpApplyRate(lp.el); });
		lpQ('.lp-sleep').addEventListener('change', function () { lpSetSleep(this.value); });
	}
	lpShowList();
	lpDockSpace();
	lpSessionHandlers();
	// iOS starts media only from a tap, or on elements a tap started once:
	// both element types are made and started here, still in the tap. Only
	// there: other browsers mark an element started without a source as
	// playing.
	// A Chromecast connected before plays the list.
	lpCastLoad();
	lpCastShowButton();
	if (lpCastSession()) { lpCastAttach(); }
	lp.ready = lpUseHLS() ? { audio: lpUnlock(lpMakeEl(true)), video: lpUnlock(lpMakeEl(false)) } : {};
	// The connection is measured before the stream starts, so the two don't
	// share the line (a result is kept for 30 minutes). A multi-part
	// audiobook's timeline loads meanwhile.
	var mine = lp;
	var bookInfo = book && list.length > 1 && !window.lpShareRoot
		? fetch('/library/play/book?ids=' + list.map(function (x) { return x.id; }).join(','), { credentials: 'same-origin' })
			.then(function (r) { return r.ok ? r.json() : null; }).catch(function () { return null; })
		: Promise.resolve(null);
	Promise.all([lpMeasure(false), bookInfo]).then(function (res) {
		if (lp !== mine) { return; }
		if (res[1] && res[1].duration > 0) { lp.book = res[1]; }
		lpLoad(lp.idx);
	});
}

// ---- Connection speed and quality marks ----
function lpMeasure(force) {
	if (window.lpShareRoot) { return Promise.resolve(0); }
	var cached = lpNetCookie();
	if (!force && cached) { lp.net = cached; return Promise.resolve(); }
	var info = lpQ('.lp-info');
	if (info) { info.textContent = _t('Measuring the connection…'); }
	var ctrl = new AbortController(), bytes = 0, t0 = 0, t1 = 0;
	var stop = setTimeout(function () { ctrl.abort(); }, 2500);
	return fetch('/library/play/speedtest?kb=16384', { credentials: 'same-origin', cache: 'no-store', signal: ctrl.signal })
		.then(function (r) {
			var reader = r.body.getReader();
			function pump() {
				return reader.read().then(function (res) {
					if (res.done) { return; }
					// Timing starts with the first data, so the request's round trip doesn't count.
					if (!t0) { t0 = performance.now(); } else { bytes += res.value.length; }
					t1 = performance.now();
					return pump();
				});
			}
			return pump();
		})
		.catch(function () {})
		.then(function () {
			clearTimeout(stop);
			var secs = (t1 - t0) / 1000;
			if (bytes > 65536 && secs > 0.005) {
				var kbps = Math.round(bytes * 8 / 1000 / secs);
				lpNetCookie(kbps);
				if (lp) { lp.net = kbps; }
			}
			if (lp) { lpMarkQualities(); lpShowInfo(); }
		});
}

function lpFmtKbps(k) { return k >= 1000 ? (k / 1000).toFixed(1) + _t(' Mbit/s') : k + ' kbit/s'; }

// lpMarkQualities marks each quality: ★ the best one that should play
// without stalls, ✓ the others that fit, ⚠ the ones that will stall because
// the connection is too slow or the server converts slower than real time.
// A stream needs some headroom over its average bitrate.
function lpMarkQualities() {
	if (!lp || !lp.info) { return; }
	var sel = lpQ('.lp-quality');
	if (!sel) { return; }
	var best = -1, bestKbps = -1, notes = [];
	lp.info.qualities.forEach(function (q, i) {
		var note = '';
		var net = lpNet();
		var netOK = net ? (q.kbps || 0) <= net * 0.75 : null;
		var convOK = q.converted && q.speed ? q.speed >= 1.1 : null;
		if (netOK === false) { note = _t(' ⚠ needs a faster connection'); }
		else if (convOK === false) { note = _tf(' ⚠ server converts at %s×', q.speed.toFixed(1)); }
		else if (netOK) { note = ' ✓'; if ((q.kbps || 0) > bestKbps) { bestKbps = q.kbps || 0; best = i; } }
		notes.push(note);
	});
	if (best >= 0) { notes[best] = _t(' ★ best without stalls'); }
	[].forEach.call(sel.options, function (o, i) { o.textContent = lp.info.qualities[i].label + notes[i]; });
}

function lpShowModes() {
	lpSessionSteps();
	var sh = lpQ('.lp-shuffle'), rp = lpQ('.lp-repeat');
	if (!sh || !rp) { return; }
	sh.classList.toggle('active', lp.shuffle);
	sh.setAttribute('aria-pressed', lp.shuffle ? 'true' : 'false');
	var label = { off: _t('Repeat: off'), all: _t('Repeat: all'), one: _t('Repeat: this track') }[lp.repeat];
	rp.classList.toggle('active', lp.repeat !== 'off');
	rp.title = label; rp.setAttribute('aria-label', label);
	rp.innerHTML = '<i class="fa-solid fa-repeat"></i>' + (lp.repeat === 'one' ? '<sup class="ms-1">1</sup>' : '');
}

function lpItem() { return lp.list[lp.idx]; }
function lpHlsRoot() { return window.lpShareRoot ? window.lpShareRoot + '/segment/' : '/library/play/hls/'; }
function lpBaseOf(it) {
	return window.lpShareFileRoot ? window.lpShareFileRoot + it.id : window.lpShareRoot || '/library/play/' + it.kind + '/' + it.id;
}
function lpBase() { return lpBaseOf(lpItem()); }
function lpPosKey() { var it = lpItem(); return 'lp-pos:' + it.kind + ':' + it.id; }
// lpPosition is the position in the current file.
function lpPosition() { return lp.el ? lp.offset + (lp.el.currentTime || 0) : 0; }
// On a book's timeline, the current part starts at lpPartStart.
function lpPartStart() { return lpBook() ? lp.book.parts[lp.idx].start : 0; }
// lpBook is the timeline of the audiobook that plays, or null: files queued
// behind the book aren't on it.
function lpBook() { return lp.book && lp.book.parts[lp.idx] ? lp.book : null; }
// lpEntry and lpCover describe what the current file belongs to: a queued
// file brings its own.
function lpEntry() { var it = lpItem(); return it.entry === undefined ? lp.entry : it.entry; }
function lpCover() { var it = lpItem(); return it.cover === undefined ? lp.cover : it.cover; }
function lpAbs() { return lpPartStart() + lpPosition(); }
function lpTotal() { return lpBook() ? lpBook().duration : (lp.info && lp.info.duration) || 0; }
function lpChapters() { return lpBook() ? lpBook().chapters : (lp.info && lp.info.chapters) || []; }

// lpUnlock starts an element without a source during a tap (it fails, but
// iOS allows the element to play from then on).
function lpUnlock(el) {
	try { var p = el.play(); if (p && p.catch) { p.catch(function () {}); } } catch (e) { /* nothing to play yet */ }
	return el;
}

// lpTake returns the element prepared in the tap for audio or video, or a new one.
function lpTake(audio) {
	var key = audio ? 'audio' : 'video';
	if (lp.ready && lp.ready[key]) { var el = lp.ready[key]; lp.ready[key] = null; return el; }
	return lpMakeEl(audio);
}

// lpMakeEl creates a media element; its events only count while it is the
// playing one (a preloaded next element stays quiet).
function lpMakeEl(audio) {
	var el = document.createElement(audio ? 'audio' : 'video');
	if (!audio) { el.className = 'rounded bg-black'; el.setAttribute('playsinline', ''); }
	el.preload = 'auto';
	lpLevel(el);
	function mine(fn) { return function (e) { if (lp && lp.el === el) { fn(e); } }; }
	el.addEventListener('timeupdate', mine(lpTick));
	el.addEventListener('ended', mine(lpEnded));
	el.addEventListener('play', mine(function () { lp.userPaused = false; lp.buffering = null; lpShowInfo(); lpShowState(); }));
	el.addEventListener('pause', mine(function () { if (!lp.buffering) { lpFadeEnd(); lp.userPaused = true; lp.pausedAt = Date.now(); lpReport('pause'); } lpShowState(); }));
	el.addEventListener('waiting', mine(function () { if (!lp.userPaused && !lp.buffering && !el.ended) { lpBuffer(true); lpStallStep(); } }));
	el.addEventListener('progress', mine(lpShowBuffered));
	el.addEventListener('volumechange', mine(lpShowState));
	el.addEventListener('play', mine(function () { lpEqWire(el); }));
	el.addEventListener('playing', mine(function () { if (el.tagName === 'VIDEO' || lp.screen) { lpWake(true); } }));
	el.addEventListener('pause', mine(function () { lpWake(false); }));
	el.addEventListener('ended', mine(function () { lpWake(false); }));
	el.addEventListener('loadedmetadata', mine(function () {
		lpApplyRate(el); lpShowInfo();
		// Sound but no picture: the browser can't decode the video codec.
		if (el.tagName === 'VIDEO' && !el.videoWidth && !el.videoHeight) { lpConvertFallback('no picture'); }
	}));
	el.addEventListener('click', mine(lpToggle));
	lpAirPlayWatch(el, mine);
	// A broken stream (e.g. an HLS session removed during a long pause)
	// restarts at the position, twice at most per file.
	el.addEventListener('error', mine(function () {
		if (!el.getAttribute('src')) { return; }
		var it = lpItem(), me = el.error;
		if (window.gmdMediaError && it) {
			gmdMediaError('player', it.kind, it.id, 'media error ' + (me ? me.code + ' ' + (me.message || '') : '') +
				' (' + (lpDirect() ? 'direct' : 'stream') + ', try ' + ((lp.retries || 0) + 1) + ')');
		}
		if (me && (me.code === 3 || me.code === 4) && lpConvertFallback('media error ' + me.code)) { return; }
		if (lpDirect() || (lp.retries || 0) >= 2) { return; }
		lp.retries = (lp.retries || 0) + 1;
		lpStart(lpPosition());
	}));
	return el;
}

// lpWake keeps the screen on while a video plays (Screen Wake Lock; only
// on https or localhost). The browser drops the lock when the page is
// hidden; it is taken again when the page shows while still playing.
var lpWakeLock = null;
function lpWake(on) {
	if (!on) {
		if (lpWakeLock) { lpWakeLock.release().catch(function () {}); lpWakeLock = null; }
		return;
	}
	if (lpWakeLock || !navigator.wakeLock) { return; }
	navigator.wakeLock.request('screen').then(function (l) {
		lpWakeLock = l;
		l.addEventListener('release', function () { if (lpWakeLock === l) { lpWakeLock = null; } });
	}).catch(function () {});
}
document.addEventListener('visibilitychange', function () {
	if (document.visibilityState === 'visible' && lp && lp.el && (lp.el.tagName === 'VIDEO' || lp.screen) && !lp.el.paused) { lpWake(true); }
});

// lpConvertFallback plays the best converted quality when the browser
// can't decode a file played as it is (direct): the server only knows the
// codec, not whether this browser decodes it (AV1, 10-bit H.264, ...).
// For this file only; the next one starts with the account's quality.
function lpConvertFallback(why) {
	if (!lp || !lp.el || lp.el.tagName !== 'VIDEO' || !lpDirect()) { return false; }
	var sel = lpQ('.lp-quality'), o = null;
	for (var i = 0; i < sel.options.length && !o; i++) { if (sel.options[i].value !== 'original') { o = sel.options[i]; } }
	if (!o) { return false; }
	var it = lpItem();
	if (window.gmdMediaError && it) { gmdMediaError('player', it.kind, it.id, 'direct play failed (' + why + '), converting'); }
	sel.value = o.value;
	libNotify('info', _t('This browser can’t play the file as it is: it is converted.'));
	lpDiscardPre();
	lpStart(lpPosition());
	return true;
}

function lpApplyRate(el) {
	if (!el || !lp || !lp.isBook) { return; }
	// Music or a video queued behind the book plays at its normal speed.
	var r = lpItem().kind === 'audiobook' ? parseFloat(lpStore('lp-rate')) || 1 : 1;
	el.defaultPlaybackRate = r;
	el.playbackRate = r;
}

function lpDropEl(el) { lpEqUnwire(el); lpUnfeed(el); el.pause(); el.removeAttribute('src'); el.load(); el.remove(); }

// lpPlaceEl puts el into the bar (audio next to the cover).
function lpPlaceEl(el) {
	var media = lpQ('.lp-media');
	var old = lp.el;
	// During a crossfade the old song plays on until it has faded out.
	if (old && old !== el && !(lp.fade && lp.fade.el === old)) { lpDropEl(old); }
	media.appendChild(el);
	lp.el = el;
	lpFxApply();
	lpEqWire(el);
	lpEqShow();
	lpAirPlayShowButton();
}

// lpCoverSrc is the playing file's cover (info.meta.cover), else the one of
// the entry the playlist was started from.
function lpCoverSrc() {
	return (lp.info && lp.info.meta && lp.info.meta.cover) || lpCover() || '';
}

// lpShowCover shows the cover left of the controls: for audio it is the
// media box (tracks of a mixed playlist each get their own album's); a
// video's stands between the video and the controls, in every size.
function lpShowCover() {
	var media = lpQ('.lp-media'), main = lpQ('.lp-main'), src = lpCoverSrc();
	var img = media.querySelector(':scope > .lp-cover') || main.parentNode.querySelector(':scope > .lp-cover');
	if (!lp.el || !src) { if (img) { img.remove(); } return; }
	if (!img) { img = document.createElement('img'); img.alt = ''; }
	var video = lp.el.tagName === 'VIDEO';
	img.className = 'lp-cover' + (video ? ' lp-cover-video' : '');
	if (video) {
		if (img.nextSibling !== main) { main.parentNode.insertBefore(img, main); }
	} else if (img.parentNode !== media) {
		media.insertBefore(img, media.firstChild);
	}
	if (img.getAttribute('src') !== src) { img.src = src; }
}

// lpShowList fills the player's playlist.
function lpShowList() {
	var box = lpQ('.lp-list'), top = box.scrollTop, btn = lpQ('.lp-show-list'), many = lp.list.length > 1;
	btn.classList.toggle('d-none', !many);
	box.innerHTML = '';
	if (!many) { box.classList.add('d-none'); btn.classList.remove('active'); return; }
	lp.list.forEach(function (x, i) {
		var row = document.createElement('div'), b = document.createElement('button');
		row.className = 'list-group-item list-group-item-action py-0 px-1 small d-flex align-items-center' + (i === lp.idx ? ' active' : '');
		row.dataset.i = i;
		b.type = 'button';
		b.className = 'btn btn-sm border-0 text-reset text-start text-truncate flex-grow-1 py-1 small';
		var name = document.createElement('span');
		name.className = 'lp-name';
		b.appendChild(name);
		if (x.auto) { b.insertAdjacentHTML('afterbegin', '<i class="fa-solid fa-infinity me-2 opacity-50" title="' + _t('Chosen by the auto-DJ') + '"></i>'); }
		b.addEventListener('click', function () { if (!lpLocked()) { lp.autoRun = 0; lpLoad(+row.dataset.i); } });
		if (lpCanMove(i)) {
			var grip = document.createElement('button');
			grip.type = 'button';
			grip.className = 'btn btn-sm border-0 text-reset opacity-50 py-1 px-2 lp-grip';
			grip.title = _t('Drag to move, or ↑ and ↓');
			grip.setAttribute('aria-label', _t('Drag to move, or ↑ and ↓'));
			grip.innerHTML = '<i class="fa-solid fa-grip-vertical"></i>';
			lpListDrag(grip, row);
			row.appendChild(grip);
		}
		row.appendChild(b);
		if (lpCanMove(i)) {
			var del = document.createElement('button');
			del.type = 'button';
			del.className = 'btn btn-sm border-0 text-reset opacity-50 py-1 px-2 lp-drop';
			del.title = _t('Remove from the playlist');
			del.setAttribute('aria-label', _t('Remove from the playlist') + ': ' + lpSongName(x));
			del.innerHTML = '<i class="fa-solid fa-xmark"></i>';
			del.addEventListener('click', function () { lpRemove(+row.dataset.i); });
			row.appendChild(del);
		}
		box.appendChild(row);
	});
	box.scrollTop = top;
	lpListNames();
	lpListWatch(box);
	lpScreenShow();
}

// lpListNames writes the names into the rows of the playlist.
function lpListNames() {
	if (!lp) { return; }
	lpQ('.lp-list').querySelectorAll('[data-i]').forEach(function (row) {
		var x = lp.list[+row.dataset.i], e = row.querySelector('.lp-name'), text = x && lpSongName(x);
		if (x && e.textContent !== text) { e.textContent = text; e.parentNode.title = text; }
	});
}

// lpListWatch loads the names of the rows that come into view: a playlist
// can have thousands of songs.
function lpListWatch(box) {
	if (lp.seen) { lp.seen.disconnect(); }
	if (!window.IntersectionObserver || window.lpShareRoot) { return; }
	var want = [], timer = null, mine = lp;
	lp.seen = new IntersectionObserver(function (rows) {
		rows.forEach(function (r) { if (r.isIntersecting && lp === mine && lp.list[+r.target.dataset.i]) { want.push(lp.list[+r.target.dataset.i]); } });
		clearTimeout(timer);
		timer = setTimeout(function () { while (want.length) { lpLoadNames(want.splice(0, 50)); } }, 100);
	}, { root: box, rootMargin: '200px' });
	box.querySelectorAll('[data-i]').forEach(function (row) { lp.seen.observe(row); });
}

// lpCanMove says whether entry i can be moved or removed: not on a share
// page, and not the parts of an audiobook (they are one timeline).
function lpCanMove(i) { return !window.lpShareRoot && !window.lpShareFileRoot && i >= (lp.bookParts || 0); }

// lpReorder puts another order of the entries (some may be gone) in place;
// what is remembered by index follows its entry.
function lpReorder(list) {
	var old = lp.list, to = function (i) { return list.indexOf(old[i]); };
	var stays = function (i) { return i >= 0; };
	lpDiscardPre();
	var played = {};
	Object.keys(lp.played).map(function (i) { return to(+i); }).filter(stays).forEach(function (i) { played[i] = true; });
	lp.played = played;
	lp.hist = lp.hist.map(to).filter(stays);
	if (lp.watchedIdx !== undefined) { lp.watchedIdx = to(lp.watchedIdx); }
	lp.idx = to(lp.idx);
	lp.list = list;
	lpShowList();
	lpSessionSteps();
}

function lpRemove(i) {
	if (!lp || i === lp.idx || !lpCanMove(i) || lpLocked()) { return; }
	if (lp.list[i].req && lpGuests) { lpGuests.removed.push(lp.list[i].req); }
	lpReorder(lp.list.filter(function (x, j) { return j !== i; }));
}

function lpMove(from, to) {
	to = Math.min(Math.max(to, lp.bookParts || 0), lp.list.length - 1);
	if (from === to || !lpCanMove(from)) { return; }
	if (lpLocked()) { lpShowList(); return; }
	var list = lp.list.slice();
	list.splice(to, 0, list.splice(from, 1)[0]);
	lpReorder(list);
}

// lpListDrag moves a row by its grip: with the mouse or a finger, or with
// the arrow keys. The entry moves when it is let go.
function lpListDrag(grip, row) {
	var box = lpQ('.lp-list'), dragging = false, y = 0, timer = null;
	var place = function () {
		var r = box.getBoundingClientRect();
		if (y < r.top + 24) { box.scrollTop -= 8; } else if (y > r.bottom - 24) { box.scrollTop += 8; }
		var rows = [].slice.call(box.children), before = null;
		for (var i = lp.bookParts || 0; i < rows.length && !before; i++) {
			var q = rows[i].getBoundingClientRect();
			if (rows[i] !== row && y < q.top + q.height / 2) { before = rows[i]; }
		}
		if (row.nextElementSibling !== before) { box.insertBefore(row, before); }
	};
	var end = function (keep) {
		if (!dragging) { return; }
		dragging = false;
		clearInterval(timer);
		row.classList.remove('lp-dragging');
		document.removeEventListener('pointermove', move);
		document.removeEventListener('pointerup', up);
		document.removeEventListener('pointercancel', cancel);
		// The player may have closed or its list changed meanwhile.
		if (!lp || row.parentNode !== lpQ('.lp-list')) { return; }
		var to = [].indexOf.call(box.children, row), from = +row.dataset.i;
		if (keep && to !== from) { lpMove(from, to); } else { lpShowList(); }
	};
	var move = function (e) { y = e.clientY; };
	var up = function () { place(); end(true); };
	var cancel = function () { end(false); };
	grip.addEventListener('pointerdown', function (e) {
		if (e.button !== 0) { return; }
		e.preventDefault();
		dragging = true;
		y = e.clientY;
		row.classList.add('lp-dragging');
		document.addEventListener('pointermove', move);
		document.addEventListener('pointerup', up);
		document.addEventListener('pointercancel', cancel);
		timer = setInterval(function () { if (row.parentNode === box) { place(); } else { end(false); } }, 40);
	});
	grip.addEventListener('keydown', function (e) {
		if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') { return; }
		e.preventDefault(); e.stopPropagation();
		var to = +row.dataset.i + (e.key === 'ArrowUp' ? -1 : 1);
		if (to < (lp.bookParts || 0) || to >= lp.list.length) { return; }
		lpMove(+row.dataset.i, to);
		var g = lpQ('.lp-list [data-i="' + to + '"] .lp-grip');
		if (g) { g.focus(); }
	});
}

// lpPlayOr plays a list right away, or queues it in the running playlist
// when how is 'next' (behind the current file), 'end' or 'at' (at a time
// that is asked for).
function lpPlayOr(how, list, entry, cover) {
	if (how) { lpEnqueue(how, list, entry, cover); } else { lpPlayList(list, 0, entry, cover); }
}

// lpEnqueue adds files to the running playlist; with nothing playing they
// start.
function lpEnqueue(how, list, entry, cover) {
	if (!list.length) { return; }
	if (how === 'at') { if (!lpLocked()) { lpTimedAdd(list, entry, cover); } return; }
	if (!lp) { lpPlayList(list, 0, entry, cover); return; }
	var add = lpQueued(list, entry, cover, how === 'next');
	var at = lp.list.length;
	if (how === 'next') {
		// Behind all parts of a running audiobook, not between them.
		at = lp.idx + 1;
		if (lp.bookParts > at) { at = lp.bookParts; }
	}
	lpInsert(at, add);
	var what = add.length === 1 ? add[0].label : entry || _tf('%d files', add.length);
	libNotify('success', how === 'next' ? _tf('Plays next: %s', what) : _tf('Added to the current playlist: %s', what));
}

// lpQueued makes playlist entries that know what they belong to.
function lpQueued(list, entry, cover, next) {
	return list.map(function (x) {
		return { kind: x.kind, id: x.id, label: x.label, entry: entry || '', cover: cover || '', next: next };
	});
}

// lpInsert puts new entries before entry at. A playlist that had played to
// its end plays on with them.
function lpInsert(at, add) {
	var done = !lp.cast && lp.el && lp.el.ended && lpNextIndex(true) < 0;
	lpReorder(lp.list.slice(0, at).concat(add, lp.list.slice(at)));
	if (done) { lpStep(1, true); }
}

// lpLoad plays entry i, at startAt seconds into it when given (else where
// it was left). A preloaded entry starts right away.
function lpLoad(i, startAt) {
	if (lp.introEnd) { lp.introEnd(true); }
	if (window.lpShareFileRoot && lp.idx !== i) { lpStopHLS(); }
	if (lp.fade && !lp.fade.start) { lpFadeEnd(); }
	lpKaraokeWaitEnd();
	// Counts the loads: an answer that belongs to an earlier one is dropped
	// (the index can't tell, it moves when the playlist is edited).
	var no = lp.loadNo = (lp.loadNo || 0) + 1;
	lp.idx = i;
	lp.retries = 0;
	lp.played[i] = true;
	lp.list[i].next = false;
	lpGuestsLoaded();
	if (lp.hist[lp.hist.length - 1] !== i) { lp.hist.push(i); }
	var box = document.getElementById('libPlayer');
	lpQ('.lp-title').textContent = lpItem().label;
	lpQ('.lp-entry').textContent = lpEntry() && lpEntry() !== lpItem().label ? '· ' + lpEntry() : '';
	var listBox = box.querySelector('.lp-list');
	box.querySelectorAll('.lp-list [data-i]').forEach(function (b) {
		b.classList.toggle('active', +b.dataset.i === i);
		// Scroll the playlist only, not the page.
		if (+b.dataset.i === i && (b.offsetTop < listBox.scrollTop || b.offsetTop + b.offsetHeight > listBox.scrollTop + listBox.clientHeight)) {
			listBox.scrollTop = b.offsetTop - listBox.clientHeight / 2;
		}
	});
	var pre = lp.pre;
	lp.pre = null;
	if (pre && pre.idx === i && pre.info && pre.el && startAt === undefined) {
		lpIntro(pre.info, 0, no, function () { lpApply(pre.info, pre.el, 0); });
		return;
	}
	if (pre) { lpDiscard(pre); }
	var mine = lp;
	fetch(lpBase() + '/info', { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (info) {
			if (lp !== mine || lp.loadNo !== no) { return; }
			lpKaraokeReady(function () { lpIntro(info, startAt, no, function () { lpApply(info, null, startAt); }); });
		})
		.catch(function (e) { libNotify('error', _t('Can\'t play: ') + e.message); });
}

// lpIntro plays the media group's intro videos (info.intros, one after
// another) before a video that starts from its beginning, in an element of
// its own over the player (Skip ends them all), then go(); not for music,
// when resuming, casting or over AirPlay.
function lpIntro(info, startAt, no, go) {
	var intros = info.intros || [];
	if (info.audio || !intros.length || lp.cast || lpAirPlaying() || (startAt || 0) > 1 || info.resume > 1 ||
		(window.gmdSettings || {}).skip_intro === '1') { go(); return; }
	var at = 0;
	var media = lpQ('.lp-media'), mine = lp, done = false;
	if (lp.el) { lp.el.pause(); }
	if (!lp.sized) { lp.sized = true; lpOpenSize(); }
	var v = document.createElement('video');
	v.className = 'lp-intro rounded bg-black';
	v.setAttribute('playsinline', '');
	v.src = intros[0];
	var skip = document.createElement('button');
	skip.type = 'button';
	skip.className = 'btn btn-sm btn-light lp-intro-skip';
	skip.textContent = _t('Skip intro');
	// cancel: another entry is loaded, the file isn't started.
	function end(cancel) {
		if (done) { return; }
		done = true;
		if (mine.introEnd === end) { mine.introEnd = null; }
		v.pause(); v.removeAttribute('src'); v.load(); v.remove(); skip.remove();
		media.classList.remove('lp-introing');
		if (cancel !== true && lp === mine && lp.loadNo === no) { go(); }
	}
	lp.introEnd = end;
	// The next intro video, or the file after the last.
	function next() {
		if (done) { return; }
		if (++at >= intros.length) { end(); return; }
		v.src = intros[at];
		v.play().catch(function () { v.muted = true; v.play().catch(function () { next(); }); });
	}
	v.addEventListener('ended', next);
	v.addEventListener('error', next);
	v.addEventListener('click', function (e) { e.stopPropagation(); });
	skip.addEventListener('click', function (e) { e.stopPropagation(); end(); });
	media.classList.add('lp-introing');
	media.appendChild(v);
	media.appendChild(skip);
	// Browsers may refuse sound without a click: then muted.
	v.play().catch(function () { v.muted = true; v.play().catch(function () { end(); }); });
}

// lpShowMeta shows what is playing: the track, part, movie or episode, and
// next to it artist and album, author and book, year and genres or series
// and episode (info.meta); before that, the playlist's label.
function lpShowMeta() {
	var m = (lp.info && lp.info.meta) || {}, label = lpItem().label;
	lpQ('.lp-title').textContent = (lpItem().sing ? _tf('%s sings:', lpItem().from) + ' ' : '') + (m.title || label);
	lpQ('.lp-title').title = label;
	var sub = m.sub || (lpEntry() && lpEntry() !== label ? lpEntry() : '');
	lpQ('.lp-entry').textContent = sub ? '· ' + sub : '';
	lpScreenShow();
}

function lpApply(info, preEl, startAt) {
	lp.info = info;
	lp.fx = info.audio ? null : mfxValues(info.fx);
	lpShowMeta();
	lp.audio = info.audio;
	lp.sel = lpPickTracks(info);
	lp.cues = null;
	lp.subNote = '';
	// The next file was loaded ahead as it is; another track restarts it.
	if (preEl && lpSelParams()) { lpDiscard({ el: preEl }); preEl = null; startAt = 0; }
	if (preEl) {
		lpPlaceEl(preEl);
	} else if (!lp.cast && (!lp.el || (lp.el.tagName === 'AUDIO') !== info.audio)) {
		lpPlaceEl(lpTake(info.audio));
	}
	lpShowCover();
	if (!preEl) { lpEvenLoad(lp.el, lpItem()); }
	lpFxApply();
	lpFxPanel();
	lpOverlaySync();
	lpAbout(true);
	var sel = lpQ('.lp-quality');
	var wanted = lpWantedQuality(info);
	sel.innerHTML = '';
	info.qualities.forEach(function (q) {
		var o = document.createElement('option'); o.value = q.value; o.textContent = q.label;
		if (q.value === wanted) { o.selected = true; }
		sel.appendChild(o);
	});
	lpMarkQualities();
	lpShowTracks();
	if (lpSubById(lp.sel.sub)) { lpSetSub(lp.sel.sub, false); } else { lpApplySubs(); }
	lpShowChapters();
	lpKaraokeLoad();
	lpQ('.lp-dur').textContent = lpFmt(lpTotal());
	lpTlShow(lpAbs());
	lpQ('.lp-full').classList.toggle('d-none', info.audio);
	// Video opens in the account's player size (the bigger player), unless
	// the size was chosen already.
	if (!info.audio && !lp.sized) {
		lp.sized = true;
		lpOpenSize();
	}
	lpSizeButton();
	lpSessionMeta();
	if (preEl) {
		// Preloaded from the start of the file with the wanted quality.
		lp.offset = 0;
		lp.reported = Date.now();
		lpReport('start', 0);
		lpApplyRate(lp.el);
		lpShowInfo();
		lp.userPaused = false;
		lpBuffer();
		return;
	}
	var t = startAt;
	if (t === undefined) {
		// Movies, episodes and audiobooks resume where they stopped; tracks start over.
		var resume = !window.lpShareRoot && lpItem().kind === 'track' ? 0 : +(info.resume || lpLocal(lpPosKey()) || 0);
		t = resume > 10 && resume < (info.duration || 0) - 30 ? resume : 0;
	}
	lp.reported = Date.now();
	lpReport('start', t);
	lpStart(t);
}

// lpWantedQuality is the quality a file starts with. Music: the bitrate
// picked last. Video: one picked in this player, else the account's
// setting (My Account) for the home network or the internet: at most that
// quality ("" the original), the original when it is smaller
// (q_small_original), and with q_auto the best one the connection and the
// server's conversion speed carry.
function lpWantedQuality(info) {
	var byValue = function (v) { return info.qualities.filter(function (q) { return q.value === v; })[0]; };
	if (info.audio) {
		var w = lpStore('lp-q-audio');
		return byValue(w) ? w : 'original';
	}
	if (lp.qPicked && byValue(lp.qPicked)) { return lp.qPicked; }
	var s = window.gmdSettings || {}, orig = info.qualities[0];
	var cap = byValue((info.local ? s.q_home : s.q_internet) || '');
	if (cap && cap.value === 'original') { cap = null; }
	// A cap above the file isn't offered (no upscaling): the original is less.
	var wanted = cap ? cap.value : 'original';
	if (cap && s.q_small_original === '1' && info.mode !== 'transcode' && orig && orig.kbps && orig.kbps <= cap.kbps) { wanted = 'original'; }
	var net = lpNet();
	if (s.q_auto === '1' && net) {
		var limit = cap ? cap.kbps : Infinity;
		var fits = function (q) {
			return (q.kbps || 0) <= net * 0.75 && (q.kbps || 0) <= limit && (!q.converted || !q.speed || q.speed >= 1.1);
		};
		if (!fits(byValue(wanted))) {
			var best = null, low = null;
			info.qualities.forEach(function (q) {
				if (fits(q) && (!best || q.kbps > best.kbps)) { best = q; }
				if (q.converted && (!low || q.kbps < low.kbps)) { low = q; }
			});
			// Nothing fits: the smallest stalls least.
			wanted = (best || low || byValue(wanted)).value;
		}
	}
	return wanted;
}

// lpStallStep: with automatic quality, a video that stalls three times in
// a minute goes on a step lower (not one picked by hand).
function lpStallStep() {
	var s = window.gmdSettings || {};
	if (s.q_auto !== '1' || !lp || !lp.info || lp.info.audio || lp.qPicked) { return; }
	var now = Date.now();
	lp.stalls = (lp.stalls || []).filter(function (t) { return now - t < 60000; });
	lp.stalls.push(now);
	if (lp.stalls.length < 3) { return; }
	var sel = lpQ('.lp-quality'), cur = lp.info.qualities.filter(function (q) { return q.value === sel.value; })[0], lower = null;
	lp.info.qualities.forEach(function (q) {
		if (q.converted && cur && (q.kbps || 0) < (cur.kbps || 0) && (!lower || q.kbps > lower.kbps)) { lower = q; }
	});
	if (!lower) { return; }
	lp.stalls = [];
	sel.value = lower.value;
	libNotify('info', _tf('Playback kept stalling: switched to %s', lower.label));
	lpDiscardPre();
	lpStart(lpPosition());
}

function lpShowChapters() {
	var ch = lpQ('.lp-chapters');
	ch.innerHTML = '';
	lpChapters().forEach(function (c) {
		var b = document.createElement('button');
		b.type = 'button'; b.className = 'btn btn-sm btn-outline-secondary py-0';
		b.textContent = c.title || lpFmt(c.start);
		b.title = lpFmt(c.start);
		b.dataset.start = c.start;
		b.addEventListener('click', function () { lpSeekAbs(c.start); });
		ch.appendChild(b);
	});
	lpQ('.lp-show-chapters').classList.toggle('d-none', !ch.childElementCount);
}

function lpDirect() { return lp.info.mode === 'direct' && lpQ('.lp-quality').value === 'original' && !lpSelParams(); }

// ---- Audio tracks and subtitles ----
// lp.sel is the audio track (index) and subtitle (id) of the current file.
// Another audio track or a burned-in picture subtitle makes the server
// repackage or convert the file (lpSelParams). Text subtitles come as cues
// (seconds in the file) and go into the video's text track, shifted by
// lp.offset. The languages last chosen are preferred for the next file.
function lpFind(arr, fn) { for (var i = 0; i < arr.length; i++) { if (fn(arr[i])) { return arr[i]; } } return null; }

// lpPickTracks chooses a file's audio and subtitle tracks: by the
// account's languages (My Account, tracks_auto), else by the ones picked
// last. Picture subtitles are never chosen by themselves (burning them in
// converts the video).
function lpPickTracks(info) {
	var st = window.gmdSettings || {};
	if (st.tracks_auto === '1') { return lpPickTracksByAccount(info, st); }
	var sel = { audio: 0, sub: '' };
	var at = info.audioTracks || [], subs = info.subtitles || [];
	var al = lpStore('lp-audio-lang') || '';
	var a = (al && lpFind(at, function (t) { return t.lang === al; })) || lpFind(at, function (t) { return t.default; });
	if (a) { sel.audio = a.index; }
	var audioLang = at[sel.audio] ? at[sel.audio].lang : '';
	// Only text subtitles are chosen by themselves; burning in converts.
	var sl = lpStore('lp-sub-lang') || '';
	var s = sl ? lpFind(subs, function (x) { return x.lang === sl && !x.image && !x.forced; }) || lpFind(subs, function (x) { return x.lang === sl && !x.image; }) : null;
	if (!s && audioLang) { s = lpFind(subs, function (x) { return x.forced && !x.image && x.lang === audioLang; }); }
	if (s) { sel.sub = s.id; }
	return sel;
}

// lpPickTracksByAccount: the audio track in audio_lang (the default one
// among several), else the file's default; subtitles by sub_mode: off,
// forced (the forced ones in sub_lang or the audio's language), always
// (sub_lang) or foreign (sub_lang when the audio isn't in audio_lang, else
// the forced ones).
function lpPickTracksByAccount(info, st) {
	var sel = { audio: 0, sub: '' };
	var at = info.audioTracks || [], subs = (info.subtitles || []).filter(function (x) { return !x.image; });
	var al = st.audio_lang || '', sl = st.sub_lang || '', mode = st.sub_mode || 'foreign';
	var a = (al && (lpFind(at, function (t) { return t.lang === al && t.default; }) || lpFind(at, function (t) { return t.lang === al; }))) ||
		lpFind(at, function (t) { return t.default; });
	if (a) { sel.audio = a.index; }
	var audioLang = at[sel.audio] ? at[sel.audio].lang : '';
	var full = function (lang) { return lang ? lpFind(subs, function (x) { return x.lang === lang && !x.forced; }) || lpFind(subs, function (x) { return x.lang === lang; }) : null; };
	var forced = function () {
		return lpFind(subs, function (x) { return x.forced && sl && x.lang === sl; }) || lpFind(subs, function (x) { return x.forced && audioLang && x.lang === audioLang; });
	};
	var s = null;
	switch (mode) {
	case 'off': break;
	case 'always': s = full(sl) || forced(); break;
	case 'forced': s = forced(); break;
	default: s = (al && audioLang && audioLang !== al) ? full(sl) || forced() : forced();
	}
	if (s) { sel.sub = s.id; }
	return sel;
}

function lpSubById(id) { return id && lp.info ? lpFind(lp.info.subtitles || [], function (x) { return x.id === id; }) : null; }

function lpSelParams() {
	if (!lp || !lp.sel) { return ''; }
	if (lp.audio) { return lp.karaoke && lpItem().kind === 'track' ? '&karaoke=1' : ''; }
	var p = lp.sel.audio ? '&a=' + lp.sel.audio : '';
	var s = lpSubById(lp.sel.sub);
	if (s && s.image) { p += '&burn=' + s.id.slice(1); } else if (lpBurned(s)) { p += '&burnsub=' + encodeURIComponent(s.id); }
	return p;
}

// lpBurned: the subtitle is burned into the picture: picture subtitles
// always, text subtitles when the account wants them burned in (sub_burn).
function lpBurned(s) {
	return !!s && (s.image || ((window.gmdSettings || {}).sub_burn === 'always' && !lp.audio));
}

// lpSubCSS styles the player's text subtitles as the account chose
// (colour, size; the position goes on each cue in lpApplySubs).
function lpSubCSS() {
	var st = window.gmdSettings || {};
	var color = { yellow: '#ffe14d', green: '#5cff7a', cyan: '#5ce1ff', red: '#ff6b6b' }[st.sub_color] || '#ffffff';
	var size = { tiny: 60, small: 80, large: 130, huge: 170 }[st.sub_size] || 100;
	var el = document.getElementById('lpSubCSS');
	if (!el) { el = document.createElement('style'); el.id = 'lpSubCSS'; document.head.appendChild(el); }
	el.textContent = '#libPlayer video::cue{color:' + color + ';font-size:' + size + '%;background:rgba(0,0,0,.55);text-shadow:0 0 3px #000}';
}

function lpShowTracks() {
	var at = (!lp.audio && lp.info.audioTracks) || [], subs = (!lp.audio && lp.info.subtitles) || [];
	var a = lpQ('.lp-audio'), su = lpQ('.lp-subs');
	a.innerHTML = '';
	at.forEach(function (t) {
		var o = document.createElement('option'); o.value = t.index; o.textContent = t.label;
		if (t.index === lp.sel.audio) { o.selected = true; }
		a.appendChild(o);
	});
	a.classList.toggle('d-none', at.length < 2);
	su.innerHTML = '<option value="">' + _t('Subtitles: off') + '</option>';
	subs.forEach(function (x) {
		var o = document.createElement('option'); o.value = x.id; o.textContent = x.label;
		if (x.id === lp.sel.sub) { o.selected = true; }
		su.appendChild(o);
	});
	su.classList.toggle('d-none', !subs.length);
}

// lpSetSub switches the subtitle; user: chosen in the menu (remembered, and
// a burned-in one restarts the stream).
function lpSetSub(id, user) {
	var old = lpSubById(lp.sel.sub), s = lpSubById(id);
	lp.sel.sub = id;
	lp.cues = null;
	if (user) { lpStore('lp-sub-lang', s ? (s.lang || '') : ''); }
	// The Chromecast gets a text subtitle with the stream (a picture one restarts it below).
	if (lp.cast && user && !(lpBurned(old) || lpBurned(s))) { lpCastPlay(lpPosition()); }
	if (user && (lpBurned(old) || lpBurned(s))) { lpDiscardPre(); lpStart(lpPosition()); }
	if (s && !lpBurned(s)) { lpLoadCues(s); } else { lpApplySubs(); }
}

function lpLoadCues(s) {
	var mine = lp, no = lp.loadNo;
	lp.subNote = _t('Loading subtitles…');
	lpShowInfo();
	fetch(lpBase() + '/sub/' + encodeURIComponent(s.id), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (lp !== mine || lp.loadNo !== no || lp.sel.sub !== s.id) { return; }
			lp.subNote = '';
			lp.cues = d.cues || [];
			lpApplySubs();
			lpShowInfo();
		})
		.catch(function (e) {
			if (lp !== mine) { return; }
			lp.subNote = '';
			lpShowInfo();
			libNotify('error', _t('Can\'t load the subtitles: ') + e.message);
		});
}

// lpApplySubs puts the cues into the element's text track, in the times of
// the stream (which starts at lp.offset of the file).
function lpApplySubs() {
	var el = lp && lp.el;
	if (!el || el.tagName !== 'VIDEO') { return; }
	var cues = lp.cues || [];
	var tr = el.lpTrack;
	if (!tr) {
		if (!cues.length) { return; }
		tr = el.lpTrack = el.addTextTrack('subtitles', _t('Subtitles'));
	}
	tr.mode = 'hidden';
	while (tr.cues && tr.cues.length) { tr.removeCue(tr.cues[0]); }
	if (!cues.length) { tr.mode = 'disabled'; return; }
	var off = lp.offset || 0, Cue = window.VTTCue || window.TextTrackCue;
	// The account's position: lines from the bottom (raised clears the
	// controls), or the first line at the top.
	var line = { raised: -4, top: 0 }[(window.gmdSettings || {}).sub_pos];
	lpSubCSS();
	cues.forEach(function (c) {
		if (c.e - off <= 0) { return; }
		try {
			var cue = new Cue(Math.max(0, c.s - off), c.e - off, c.t);
			if (line !== undefined && 'line' in cue) { cue.snapToLines = true; cue.line = line; }
			tr.addCue(cue);
		} catch (e) { /* a cue the browser refuses */ }
	});
	tr.mode = 'showing';
}

// A browser without Media Source Extensions (the iPhone: every browser there
// is Apple's WebKit) only plays video it can fetch in byte ranges; converted
// video goes there as HLS, which it plays natively. Every other browser takes
// the converted stream through MSE (lpFeed). Decided by what the browser can
// do, not what it calls itself: recent Chrome also plays HLS natively but
// treats the growing playlist as live, fetching one segment in four, and a
// Chrome with a Safari user agent (DevTools override) would land there.
var lpHLSSupport = null;
function lpUseHLS() {
	if (lpHLSSupport === null) {
		var v = document.createElement('video');
		var mse = !!(window.MediaSource && MediaSource.isTypeSupported('video/mp4; codecs="avc1.640028,mp4a.40.2"'));
		lpHLSSupport = !mse && !!(v.canPlayType && v.canPlayType('application/vnd.apple.mpegurl'));
	}
	return lpHLSSupport;
}

// ---- Converted video through Media Source Extensions ----
// A plain <video src> reads an endless converted stream only a few seconds
// ahead, so a jump of 10 s already restarts the conversion. lpFeed fetches
// the stream itself and appends it to a SourceBuffer: everything received is
// buffered (up to lpFeedAhead seconds; then the server and its conversion
// wait), and jumps within it are instant. 60 s behind the position are kept
// for jumps back. On any MSE error the player falls back to the plain stream.
var lpFeedAhead = 120;

// lpPid names this page's player to the server: a new stream (a jump past
// what is buffered) replaces the player's previous one there at once, so
// quick jumps don't fill player_max_transcodes with streams already left.
var lpPid = Math.random().toString(36).slice(2, 10);

function lpMSEType(info) {
	info = info || lp.info;
	var audio = !info.audioTracks || info.audioTracks.length > 0;
	var type = 'video/mp4; codecs="avc1.640028' + (audio ? ',mp4a.40.2' : '') + '"';
	return window.MediaSource && MediaSource.isTypeSupported(type) ? type : '';
}

function lpUnfeed(el) { if (el && el.lpFeed) { el.lpFeed.abort(); el.lpFeed = null; } }

// t is the wanted position: the stream may begin a little earlier (at a
// keyframe, X-Stream-Start), the player starts at t anyway. A stream that
// breaks off (the connection dropped, e.g. a proxy closing it during a long
// pause) marks the feed broken; the player restarts it where it is
// (lpRestartBroken) instead of treating that as the end.
// info: the file's, when el isn't the playing one yet (lpPreload).
function lpFeed(el, url, t, info) {
	var type = lpMSEType(info), fileInfo = info || lp.info;
	if (!type || lp.noMSE) { return false; }
	var ms = new MediaSource(), ctrl = new AbortController(), blobURL = URL.createObjectURL(ms);
	var queue = [], done = false, reading = false, reader = null, sb = null, alive = true, first = true;
	var feed = el.lpFeed = { broken: false, abort: function () { alive = false; ctrl.abort(); URL.revokeObjectURL(blobURL); } };
	function broke(e) {
		if (!alive) { return; }
		feed.broken = true;
		// What is buffered still plays; lpTick restarts when it runs out.
		if (window.console) { console.warn('player: stream broke off', e); }
	}
	el.src = blobURL;
	function failed(e) {
		if (!alive) { return; }
		lpUnfeed(el);
		if (window.console) { console.warn('player: MSE failed, plain stream instead', e); }
		if (lp && lp.el === el) { lp.noMSE = true; lpStart(lpPosition()); } else { el.src = url; el.load(); }
	}
	function ahead() { var b = sb.buffered; return b.length ? b.end(b.length - 1) - el.currentTime : 0; }
	function read() {
		if (!alive || reading || done) { return; }
		if (ahead() > lpFeedAhead || queue.length > 16) { setTimeout(read, 1000); return; }
		reading = true;
		reader.read().then(function (res) {
			reading = false;
			if (!alive) { return; }
			if (res.done) { done = true; } else { queue.push(res.value); }
			pump();
			read();
		}).catch(function (e) { reading = false; broke(e); });
	}
	// trim removes what lies far behind the position; force: the browser's
	// buffer is full, keep only 10 s.
	function trim(force) {
		var keep = force ? 10 : 60, b = sb.buffered;
		if (b.length && el.currentTime - b.start(0) > keep + 5) {
			try { sb.remove(0, el.currentTime - keep); } catch (e) { /* busy: next time */ }
		} else if (force) { setTimeout(pump, 1000); }
	}
	function pump() {
		if (!alive || !sb || sb.updating) { return; }
		if (first && sb.buffered.length) {
			first = false;
			// Start at the wanted position, not at the keyframe before it.
			var want = Math.max(sb.buffered.start(0), (t || 0) - lp.offset);
			if (lp.el === el && want > el.currentTime + 0.05) { el.currentTime = want; }
		}
		if (queue.length) {
			var n = 0, i;
			for (i = 0; i < queue.length; i++) { n += queue[i].length; }
			var chunk = new Uint8Array(n);
			for (n = 0, i = 0; i < queue.length; i++) { chunk.set(queue[i], n); n += queue[i].length; }
			queue = [];
			try { sb.appendBuffer(chunk); } catch (e) {
				if (e.name === 'QuotaExceededError') { queue.unshift(chunk); trim(true); return; }
				failed(e);
			}
			return;
		}
		if (done) {
			// Everything received is appended now: ended before the end of
			// the file, the connection was cut. (Checked before the queue
			// was appended, a short file looked cut at 0 s.)
			var b = sb.buffered, end = lp.offset + (b.length ? b.end(b.length - 1) : 0), info = lp.el === el ? lp.info : fileInfo;
			if (!feed.broken && info && info.duration && end < info.duration - 3) { broke(new Error(_tf('stream ended at %d s', Math.floor(end)))); return; }
			if (ms.readyState === 'open') { try { ms.endOfStream(); } catch (e) { /* closed meanwhile */ } }
			return;
		}
		trim(false);
	}
	ms.addEventListener('sourceopen', function () {
		if (!alive) { return; }
		try { sb = ms.addSourceBuffer(type); } catch (e) { failed(e); return; }
		sb.addEventListener('updateend', pump);
		sb.addEventListener('error', function (e) { failed(e); });
		fetch(url, { credentials: 'same-origin', signal: ctrl.signal })
			.then(function (r) {
				if (!r.ok || !r.body) {
					return r.text().then(function (msg) { throw new Error(msg || ('HTTP ' + r.status)); });
				}
				var st = parseFloat(r.headers.get('X-Stream-Start'));
				if (alive && lp && lp.el === el && !isNaN(st)) { lp.offset = st; lpApplySubs(); }
				reader = r.body.getReader();
				read();
			})
			.catch(function (e) {
				if (!alive) { return; }
				feed.broken = true;
				if (lp && lp.el === el) { libNotify('error', _t('Can\'t play: ') + e.message); lp.buffering = null; lp.userPaused = true; lpShowInfo(); lpShowState(); }
			});
	}, { once: true });
	return true;
}

// lpRestartBroken restarts a stream that broke off, where it is.
function lpRestartBroken() {
	if (!lp || !lp.el) { return; }
	lp.buffering = null;
	lpStart(lpPosition());
}

// lpStale: the stream can't go on after a pause: its MSE feed broke off, a
// plain converted stream was paused so long that the connection is likely
// gone, or the HLS session was (nearly) removed for being idle.
function lpStale() {
	var el = lp.el;
	if (!el || lpDirect()) { return false; }
	if (el.lpFeed) { return el.lpFeed.broken; }
	var paused = lp.pausedAt ? Date.now() - lp.pausedAt : 0;
	return paused > (lp.hlsSid ? 150000 : 30000);
}

// lpReachable: t (seconds of the stream) can be played without a new
// request: buffered by lpFeed, or seekable for the browser.
function lpReachable(el, t) { return (el.lpFeed && lpInRanges(el.buffered, t)) || lpInRanges(el.seekable, t); }

function lpStopHLS() {
	if (lp && lp.hlsSid) {
		fetch(lpHlsRoot() + lp.hlsSid + '/stop', { credentials: 'same-origin', keepalive: true }).catch(function () {});
		lp.hlsSid = '';
	}
}

function lpStart(t) {
	if (lp.cast) { lpCastPlay(t); return; }
	if (lpAirPlaying()) { lpAirPlayStart(t); return; }
	var q = lpQ('.lp-quality').value;
	lpUnfeed(lp.el);
	lp.el.controls = false;
	if (lpDirect()) {
		lpStopHLS();
		lp.offset = 0;
		lp.el.src = lpBase() + '/stream?q=original';
		if (t > 0) { lp.el.addEventListener('loadedmetadata', function f() { lp.el.removeEventListener('loadedmetadata', f); lp.el.currentTime = t; }); }
	} else if (!lp.audio && lpUseHLS()) {
		lp.offset = t;
		var el = lp.el, mine = lp, prev = lp.hlsSid || '';
		lp.hlsSid = '';
		el.removeAttribute('src');
		fetch(lpBase() + '/hls?q=' + encodeURIComponent(q) + '&start=' + Math.floor(t) + lpSelParams() + '&prev=' + encodeURIComponent(prev), { credentials: 'same-origin' })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
			.then(function (d) {
				if (lp !== mine || lp.el !== el) {
					fetch(lpHlsRoot() + d.session + '/stop', { credentials: 'same-origin' }).catch(function () {});
					return;
				}
				lp.hlsSid = d.session;
				// The stream may begin at the keyframe before t.
				if (d.start >= 0 && d.start <= t) {
					lp.offset = d.start;
					lpApplySubs();
					if (t - d.start > 0.05) { el.addEventListener('loadedmetadata', function f() { el.removeEventListener('loadedmetadata', f); el.currentTime = t - d.start; }); }
				}
				el.src = d.url;
				lpShowInfo();
				lpBuffer();
			})
			.catch(function (e) { libNotify('error', _t('Can\'t play: ') + e.message); });
	} else {
		lpStopHLS();
		lp.offset = t;
		var url = lpBase() + '/stream?q=' + encodeURIComponent(q) + '&start=' + Math.floor(t) + lpSelParams() + '&pid=' + lpPid;
		if (lp.audio || !lpFeed(lp.el, url, t)) { lp.el.src = url; }
	}
	lpApplySubs();
	lpApplyRate(lp.el);
	lpShowInfo();
	lpShowState();
	lp.userPaused = false;
	lpBuffer();
}

// ---- Loading the next entry ahead ----
// lpNextIndex is the entry after the current one, or -1 at the end of the
// list (auto: the step at the end of a file, which only wraps when repeating).
// lpHold: the account lets only so many videos play in a row
// (autoplay_stop); what it queued with "Play next" still plays.
function lpHold() {
	var most = +(window.gmdSettings || {}).autoplay_stop || 0, next = lp.list[(lp.idx + 1) % lp.list.length];
	return !lp.audio && most > 0 && (lp.autoRun || 0) + 1 >= most && !(next && next.next);
}

function lpNextIndex(auto) {
	if (auto && lpHold()) { return -1; }
	var n = lp.list.length;
	if (lp.shuffle && n > 1) {
		// "Play next" goes before the random choice.
		for (var q = 1; q < n; q++) { if (lp.list[(lp.idx + q) % n].next) { return (lp.idx + q) % n; } }
		var left = [];
		for (var j = 0; j < n; j++) { if (!lp.played[j]) { left.push(j); } }
		if (!left.length) {
			if (auto && lp.repeat !== 'all') { return -1; }
			lp.played = {};
			lp.played[lp.idx] = true;
			for (var k = 0; k < n; k++) { if (k !== lp.idx) { left.push(k); } }
		}
		return left[Math.floor(Math.random() * left.length)];
	}
	var i = lp.idx + 1;
	if (i >= n) { return lp.repeat === 'all' ? 0 : -1; }
	return i;
}

// lpPreload starts loading the next entry some seconds before the current
// one ends, so it plays without a gap.
function lpPreload() {
	if (lp.pre || lp.cast || lp.karaoke || lpAirPlaying() || lp.repeat === 'one' || !lp.info || lp.list.length < 2 || (lp.sleep && lp.sleep.mode === 'file')) { return; }
	// Video over HLS starts its own session when it plays.
	if (!lp.audio && lpUseHLS()) { return; }
	var left = (lp.info.duration || 0) - lpPosition();
	if (!(lp.info.duration > 0) || left > 15 + lpFadeSecs()) { return; }
	var i = lpNextIndex(true);
	if (i < 0) { lp.pre = { idx: -1 }; return; }
	var pre = { idx: i };
	lp.pre = pre;
	var it = lp.list[i];
	fetch(lpBaseOf(it) + '/info', { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : null; })
		.then(function (info) {
			if (!info || !lp || lp.pre !== pre) { return; }
			var el = lpMakeEl(info.audio);
			var q = lpWantedQuality(info);
			// A converted video goes through lpFeed like a started one: as a
			// plain src the browser reads only a few seconds ahead.
			var url = lpBaseOf(it) + '/stream?q=' + encodeURIComponent(q) + (info.mode === 'direct' && q === 'original' ? '' : '&start=0');
			if (info.audio || info.mode === 'direct' && q === 'original' || !lpFeed(el, url, 0, info)) {
				el.src = url;
				el.load();
			}
			pre.info = info;
			pre.el = el;
			lpEvenLoad(el, it);
		})
		.catch(function () {});
}

function lpDiscard(pre) { if (pre && pre.el) { lpUnfeed(pre.el); pre.el.removeAttribute('src'); pre.el.load(); } }
function lpDiscardPre() { if (lp && lp.pre) { lpDiscard(lp.pre); lp.pre = null; } }

// ---- Buffering ----
// When the stream runs dry, the player waits until lpPrebuffer seconds lie
// ahead, so a varying speed doesn't stutter.
function lpPrebuffer() { return lp.audio ? 5 : 15; }

// lpAhead is how many seconds are buffered after the current position.
function lpAhead() {
	var el = lp.el, t = el.currentTime, b = el.buffered;
	for (var i = 0; i < b.length; i++) { if (b.start(i) <= t + 0.5 && b.end(i) >= t) { return b.end(i) - t; } }
	return 0;
}

function lpInRanges(ranges, t) {
	for (var i = 0; i < ranges.length; i++) { if (ranges.start(i) <= t && ranges.end(i) >= t) { return true; } }
	return false;
}

// lpBuffer pauses until playback can go on: a start (open, resume, seek,
// quality) only until the browser can play, which keeps buffering ahead
// while playing; a stall in playback until lpPrebuffer() seconds are there,
// so it doesn't stutter.
function lpBuffer(stall) {
	if (!lp || !lp.el) { return; }
	// The Chromecast buffers itself.
	if (lp.cast) { lp.buffering = null; return; }
	var el = lp.el, token = {}, since = Date.now();
	lp.buffering = token;
	if (!el.paused) { el.pause(); }
	lpShowInfo();
	lpShowState();
	(function check() {
		if (!lp || lp.buffering !== token || lp.el !== el) { return; }
		var need = stall ? lpPrebuffer() : 0;
		if (lp.info && lp.info.duration) { need = Math.min(need, Math.max(lp.info.duration - lpPosition() - 0.5, 0)); }
		// Nothing more is coming.
		if (el.lpFeed && el.lpFeed.broken && lpAhead() < need + 1) { lpRestartBroken(); return; }
		// A browser that stops loading while paused never reaches the
		// target: after 8 s, whatever it has must do.
		if (el.readyState >= 3 && (lpAhead() >= need || Date.now() - since > 8000)) {
			lp.buffering = null;
			lpShowInfo();
			el.play().catch(lpPlayRefused);
			return;
		}
		lpShowBuffered();
		setTimeout(check, 250);
	})();
}

// lpPlayRefused: the browser (iOS) only starts playback from a tap.
function lpPlayRefused(err) {
	if (!lp || !err || err.name !== 'NotAllowedError') { return; }
	lp.buffering = null;
	lp.userPaused = true;
	lpShowState();
	lpQ('.lp-info').textContent = _t('Tap ▶ to start');
}

function lpShowBuffered() {
	if (!lp || !lp.el) { return; }
	var ahead = lpAhead();
	lpQ('.lp-buf').textContent = ahead >= 1 ? _tf('· %s s buffered', Math.floor(ahead)) : '';
}

// lpShowInfo says how the file is played, with the picture size actually
// received, so a chosen quality can be checked.
function lpShowInfo() {
	if (!lp || !lp.info) { return; }
	var sel = lpQ('.lp-quality');
	// Another audio track repackages a direct file; burning in converts.
	var extra = lpSelParams(), burn = /burn(sub)?=/.test(extra);
	var mode = burn ? 'transcode' : lp.info.mode === 'direct' && extra ? 'remux' : lp.info.mode;
	var text = lpDirect() ? _t('Original file')
		: sel.value === 'original' ? (mode === 'remux' ? _t('Original, repackaged') : _t('Original, converted'))
		: _t('Converted to ') + lp.info.qualities[sel.selectedIndex].label;
	if (burn) { text += _t(' · subtitles burned in'); }
	if (lp.audio && lp.karaoke && lpItem().kind === 'track') { text = _t('Karaoke, converted'); }
	if (lpAirPlaying()) { text = 'AirPlay · ' + (lp.airplayDirect ? _t('original file') : _t('converted')); }
	if (lp.cast) {
		text = _tf('On %s', lp.cast.device) + ' · ' + (lp.cast.loading ? _t('loading…') : lp.cast.direct ? _t('original file') : _t('converted')) +
			(burn ? _t(' · subtitles burned in') : '');
	}
	if (!lp.audio && lp.el && lp.el.videoHeight) { text += ' · ' + lp.el.videoWidth + '×' + lp.el.videoHeight; }
	if (lp.hlsSid) { text += ' · HLS'; }
	if (lp.subNote) { text += ' · ' + lp.subNote; }
	if (lp.buffering) { text += _t(' · Buffering…'); }
	if (lp.net) { text += _t(' · connection ') + lpFmtKbps(lp.net); }
	if (lp.info && lp.info.serverKbps && lp.info.serverKbps < (lp.net || Infinity)) { text += _t(' · server share ') + lpFmtKbps(lp.info.serverKbps); }
	if (lp.sleep) { text += ' · ' + lpSleepText(); }
	lpQ('.lp-info').textContent = text;
}

// lpVolume returns or sets the volume (0..1). The element may play quieter:
// evened to the other songs, or fading (lpLevel).
function lpVolume(v) {
	if (v === undefined) {
		if (lp && lp.cast) { return lp.el.volume; }
		v = parseFloat(lpStore('lp-vol'));
		return v >= 0 && v <= 1 ? v : 1;
	}
	// The TV's volume isn't this browser's.
	if (lp.cast) { lp.el.volume = v; return; }
	lpStore('lp-vol', String(v));
	lpLevel(lp.el);
	if (lp.fade) { lpLevel(lp.fade.el); }
	lpShowState();
}

// lpLevel sets what an element plays at: the volume, evened (lpEven) and
// faded (lpFaded).
function lpLevel(el) {
	var v = parseFloat(lpStore('lp-vol')), part = function (x) { return x === undefined ? 1 : x; };
	el.volume = Math.min(1, Math.max(0, (v >= 0 && v <= 1 ? v : 1) * part(el.lpEven) * part(el.lpFaded)));
}

// lpVolShow fills the volume line up to v (0..1).
function lpVolShow(v) { var r = lpQ('.lp-vol'); if (r) { r.style.setProperty('--v', Math.round(v * 100) + '%'); } }

function lpShowState() {
	if (!lp || !lp.el) { return; }
	// While buffering, playback is on its way: the button pauses.
	lpQ('.lp-play').innerHTML = '<i class="fa-solid ' + (lp.el.paused && !lp.buffering ? 'fa-play' : 'fa-pause') + '"></i>';
	lpQ('.lp-mute').innerHTML = '<i class="fa-solid ' + (lp.el.muted || lpVolume() === 0 ? 'fa-volume-xmark' : 'fa-volume-high') + '"></i>';
	lpQ('.lp-vol').value = lp.el.muted ? 0 : lpVolume();
	lpVolShow(lp.el.muted ? 0 : lpVolume());
	if ('mediaSession' in navigator) { navigator.mediaSession.playbackState = lp.el.paused && !lp.buffering ? 'paused' : 'playing'; }
	lpScreenTick();
}

function lpToggle() {
	if (!lp || !lp.el || lpQuiz || lp.kWait && !lp.kWait.keep) { return; }
	if ((!lp.el.paused || lp.buffering) && lpLocked()) { return; }
	if (lp.cast) { if (lp.el.paused) { lp.el.play(); } else { lp.el.pause(); } return; }
	if (lp.buffering) { lp.buffering = null; lp.userPaused = true; lpShowInfo(); lpShowState(); return; }
	if (lp.el.paused) {
		if (lpStale()) { lp.pausedAt = 0; lpRestartBroken(); return; }
		// play() inside the tap, so iOS allows it; buffering may pause again.
		lp.el.play().catch(lpPlayRefused);
		lp.userPaused = false;
		lpBuffer();
	} else { lp.el.pause(); }
}

// lpFullscreen shows the player (video with its controls) full screen.
// Where page elements can't go full screen (the iPhone), the player fills
// the browser window instead (lpFullWindow), keeping its own controls; older
// Safari has the prefixed API.
function lpFullscreen() {
	if (!lp || lp.audio || !lp.el) { return; }
	var box = document.getElementById('libPlayer');
	var fsEl = document.fullscreenElement || document.webkitFullscreenElement;
	if (box.classList.contains('lp-fullwin')) {
		lpFullWindow(false);
	} else if (fsEl) {
		(document.exitFullscreen || document.webkitExitFullscreen).call(document);
	} else if (box.requestFullscreen && document.fullscreenEnabled !== false) {
		box.requestFullscreen().catch(function () { lpFullWindow(true); });
	} else if (box.webkitRequestFullscreen && document.webkitFullscreenEnabled) {
		box.webkitRequestFullscreen();
	} else {
		lpFullWindow(true);
	}
}

// The player has three sizes: 'mini' (a bar), 'expanded' (bigger at the
// bottom, with chapters and playlist) and 'fullwin' (covering the window,
// video only). The size button cycles through them.
function lpSize() {
	var box = document.getElementById('libPlayer');
	return box.classList.contains('lp-fullwin') ? 'fullwin' : box.classList.contains('lp-expanded') ? 'expanded' : 'mini';
}

function lpSetSize(size) {
	var box = document.getElementById('libPlayer');
	// Full window keeps 'expanded' underneath: leaving it returns there.
	box.classList.toggle('lp-expanded', size !== 'mini');
	lpFullWindow(size === 'fullwin');
}

// lpOpenSize opens a video in the account's player size (player_size:
// mini, expanded, fullwin or fullscreen; default expanded). Full screen
// needs the browser's consent so soon after the click: refused, the player
// fills the window instead.
function lpOpenSize() {
	var want = (window.gmdSettings || {}).player_size || 'expanded';
	if (want !== 'fullscreen') {
		lpSetSize(['mini', 'expanded', 'fullwin'].indexOf(want) >= 0 ? want : 'expanded');
		return;
	}
	lpSetSize('expanded');
	var box = document.getElementById('libPlayer');
	if (document.fullscreenElement || document.webkitFullscreenElement) { return; }
	var fs = box.requestFullscreen || box.webkitRequestFullscreen;
	if (!fs || document.fullscreenEnabled === false) { lpFullWindow(true); return; }
	try {
		var p = fs.call(box);
		if (p && p.catch) { p.catch(function () { lpFullWindow(true); }); }
	} catch (e) { lpFullWindow(true); }
}

// lpSizeButton shows what the size button does next.
function lpSizeButton() {
	var b = document.querySelector('#libPlayer .lp-expand');
	if (!b || !lp) { return; }
	var size = lpSize(), next = size === 'mini' ? 'expanded' : size === 'expanded' && !lp.audio ? 'fullwin' : 'mini';
	var look = { expanded: ['fa-up-right-and-down-left-from-center', _t('Bigger player')], fullwin: ['fa-maximize', _t('Full window')], mini: ['fa-down-left-and-up-right-to-center', _t('Small player')] }[next];
	b.innerHTML = '<i class="fa-solid ' + look[0] + '"></i>';
	b.title = look[1];
	b.setAttribute('aria-label', look[1]);
	b.classList.toggle('active', size !== 'mini');
}

// lpFullWindow lets the player cover the browser window (on) or go back.
function lpFullWindow(on) {
	var box = document.getElementById('libPlayer');
	if (!box) { return; }
	box.classList.toggle('lp-fullwin', on);
	document.body.classList.toggle('lp-fullwin-on', on);
	lpOverlaySync();
	var b = box.querySelector('.lp-full');
	if (b) {
		b.classList.toggle('active', on);
		b.title = on ? _t('Leave full window (F, Esc)') : _t('Full screen (F)');
		b.innerHTML = '<i class="fa-solid ' + (on ? 'fa-compress' : 'fa-expand') + '"></i>';
	}
	lpSizeButton();
	lpDockSpace();
}

// lpSeek jumps to t seconds of the current file. A converted stream
// restarts there, unless t lies in the part the browser already has.
function lpSeek(t) {
	if (!lp || !lp.el) { return; }
	t = Math.max(0, lp.info && lp.info.duration ? Math.min(t, lp.info.duration - 1) : t);
	if (lp.cast) {
		// The device seeks in a file it plays as it is; a converted stream restarts there.
		if (lp.cast.direct && !lp.cast.loading) { lp.el.currentTime = t; } else { lpCastPlay(t); }
		return;
	}
	if (lpDirect()) {
		lp.el.currentTime = t;
	} else if (t >= lp.offset && lpReachable(lp.el, t - lp.offset)) {
		lp.el.currentTime = t - lp.offset;
	} else {
		if (!lpSeekAhead(t)) { lpStart(t); }
		return;
	}
	lp.userPaused = false;
	lpBuffer();
}

// lpSeekAhead jumps forward in a repackaged or converted stream to a point
// it hasn't received yet but soon will (at most 30 s past what it has): it
// waits up to 8 s for it instead of restarting the conversion there, which
// would start with an empty buffer. False: restart instead.
function lpSeekAhead(t) {
	var el = lp.el, rel = t - lp.offset, b = el.buffered;
	if (rel < 0 || !b.length || rel > b.end(b.length - 1) + 30) { return false; }
	var token = { target: t }, since = Date.now();
	lp.buffering = token;
	lp.userPaused = false;
	if (!el.paused) { el.pause(); }
	lpShowInfo();
	lpShowState();
	(function check() {
		if (!lp || lp.buffering !== token || lp.el !== el) { return; }
		if (lpInRanges(el.buffered, rel) && lpReachable(el, rel)) {
			lp.buffering = null;
			el.currentTime = rel;
			lpBuffer();
			return;
		}
		if (Date.now() - since > 8000) { lp.buffering = null; lpStart(t); return; }
		lpShowBuffered();
		setTimeout(check, 250);
	})();
	return true;
}

// lpSeekAbs jumps on the timeline: across the parts of a book, else within
// the file.
function lpSeekAbs(t) {
	if (!lp || lpLocked()) { return; }
	if (!lpBook()) { lpSeek(t); return; }
	t = Math.max(0, Math.min(t, lpBook().duration - 1));
	var parts = lpBook().parts, i = 0;
	while (i < parts.length - 1 && t >= parts[i + 1].start) { i++; }
	if (i === lp.idx) { lpSeek(t - parts[i].start); } else { lpDiscardPre(); lpLoad(i, t - parts[i].start); }
}

// Several presses while a jump waits for the stream add up.
// lpJumpSecs is how far the buttons and arrow keys jump (My Account).
function lpJumpSecs(book) {
	var s = window.gmdSettings || {};
	if (book === undefined) { book = lpItem().kind === 'audiobook'; }
	return +(book ? s.jump_book_seconds : s.jump_seconds) || 10;
}

function lpJump(d) {
	if (!lp || !lp.el) { return; }
	var waiting = lp.buffering && lp.buffering.target !== undefined;
	lpSeekAbs((waiting ? lpPartStart() + lp.buffering.target : lpAbs()) + d);
}

// ---- Timeline ----
// The position bar: a line with the played part, what is loaded and a
// marker. Hovering shows the time under the pointer, a click or drag jumps
// there; the position label takes a typed time (1:23:45, 83:45, 90).

// lpTlShow draws the marker at abs seconds (or the dragged time).
function lpTlShow(abs) {
	var tl = lpQ('.lp-tl'), total = lpTotal();
	if (!tl) { return; }
	var pct = function (t) { return (total > 0 ? Math.max(0, Math.min(1, t / total)) * 100 : 0) + '%'; };
	lpQ('.lp-tl-fill').style.width = pct(abs);
	lpQ('.lp-tl-knob').style.left = pct(abs);
	// The loaded part around the position.
	var buf = lpQ('.lp-tl-buf'), el = lp.el, from = 0, to = 0;
	if (el && el.buffered) {
		for (var i = 0; i < el.buffered.length; i++) {
			if (el.buffered.start(i) <= el.currentTime + 0.5 && el.buffered.end(i) >= el.currentTime) {
				var base = lpPartStart() + (lp.offset || 0);
				from = base + el.buffered.start(i);
				to = base + el.buffered.end(i);
			}
		}
	}
	buf.style.left = pct(from);
	buf.style.width = (total > 0 ? Math.max(0, Math.min(to, total) - from) / total * 100 : 0) + '%';
	tl.setAttribute('aria-valuemax', String(Math.floor(total)));
	tl.setAttribute('aria-valuenow', String(Math.floor(abs)));
	tl.setAttribute('aria-valuetext', lpFmt(abs) + ' of ' + lpFmt(total));
}

// lpParseTime reads "1:23:45", "83:45" or "90" (seconds); NaN if invalid.
function lpParseTime(s) {
	var parts = String(s).trim().split(':');
	if (parts.length > 3 || parts.some(function (p) { return !/^\d+$/.test(p); })) { return NaN; }
	return parts.reduce(function (acc, p) { return acc * 60 + +p; }, 0);
}

// lpSprite is the timeline preview of the playing video (player_sprite.go):
// asked for on the first hover, again every 10 s while the server makes it.
// cb gets the sprite URL once it is there.
function lpSprite(cb) {
	if (!lp || !lp.el || lp.el.tagName !== 'VIDEO' || lpBook() || lp.cast) { return; }
	var base = lpBase();
	if (!lp.sprite || lp.sprite.base !== base) {
		if (lp.sprite && lp.sprite.url) { URL.revokeObjectURL(lp.sprite.url); }
		lp.sprite = { base: base, state: '' };
	}
	var sp = lp.sprite;
	if (sp.state === 'ready') { cb(sp.url); return; }
	if (sp.state) { return; }
	sp.state = 'asking';
	var tries = 0;
	(function ask() {
		fetch(base + '/sprite', { credentials: 'same-origin' }).then(function (r) {
			if (r.status === 200) {
				return r.blob().then(function (b) { sp.url = URL.createObjectURL(b); sp.state = 'ready'; });
			}
			if (r.status === 202 && ++tries < 60 && lp && lp.sprite === sp) { setTimeout(ask, 10000); return; }
			sp.state = 'none';
		}).catch(function () { sp.state = 'none'; });
	})();
}

function lpTimeline() {
	var tl = lpQ('.lp-tl'), tip = lpQ('.lp-tl-tip'), hover = lpQ('.lp-tl-hover'), prev = lpQ('.lp-tl-prev');
	function showPrev(p) {
		lpSprite(function (url) {
			var n = Math.min(99, Math.max(0, Math.floor(p.t / lpTotal() * 100)));
			prev.style.backgroundImage = 'url(' + url + ')';
			prev.style.backgroundPosition = (-(n % 10) * 160) + 'px ' + (-Math.floor(n / 10) * 90) + 'px';
			prev.style.left = p.x;
			prev.classList.remove('d-none');
		});
	}
	function at(e) {
		var r = tl.getBoundingClientRect(), f = r.width ? Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) : 0;
		return { t: f * lpTotal(), x: f * 100 + '%' };
	}
	function showTip(p) {
		tip.textContent = lpFmt(p.t);
		tip.style.left = p.x;
		hover.style.left = p.x;
		tip.classList.remove('d-none');
		hover.classList.remove('d-none');
		showPrev(p);
	}
	function hideTip() { tip.classList.add('d-none'); hover.classList.add('d-none'); prev.classList.add('d-none'); }
	tl.addEventListener('pointermove', function (e) {
		if (!lp || !lpTotal()) { return; }
		var p = at(e);
		showTip(p);
		if (lp.tlDrag) { lp.tlDrag = p.t; lpTlShow(p.t); }
	});
	tl.addEventListener('pointerleave', function () { if (!lp || !lp.tlDrag) { hideTip(); } });
	tl.addEventListener('pointerdown', function (e) {
		if (!lp || !lpTotal() || e.button > 0) { return; }
		e.preventDefault();
		tl.focus();
		tl.setPointerCapture(e.pointerId);
		tl.classList.add('lp-tl-drag');
		var p = at(e);
		lp.tlDrag = p.t;
		showTip(p);
		lpTlShow(p.t);
	});
	function end(e, jump) {
		if (!lp || !lp.tlDrag) { return; }
		var t = lp.tlDrag;
		lp.tlDrag = null;
		tl.classList.remove('lp-tl-drag');
		if (e.pointerType !== 'mouse') { hideTip(); }
		if (jump) { lpSeekAbs(t); } else { lpTlShow(lpAbs()); }
	}
	tl.addEventListener('pointerup', function (e) { end(e, true); });
	tl.addEventListener('pointercancel', function (e) { end(e, false); });
	// Arrows jump lpJumpSecs (the player's keys); Page Up/Down a minute.
	tl.addEventListener('keydown', function (e) {
		var d = { PageUp: 60, PageDown: -60 }[e.key];
		if (d) { e.preventDefault(); e.stopPropagation(); lpJump(d); }
		if (e.key === 'Home') { e.preventDefault(); e.stopPropagation(); lpSeekAbs(0); }
	});
	// The position label turns into a field for a typed time.
	var pos = lpQ('.lp-pos'), go = lpQ('.lp-goto');
	function closeGo() { go.classList.add('d-none'); go.classList.remove('is-invalid'); pos.classList.remove('d-none'); }
	pos.addEventListener('click', function () {
		if (!lp || !lpTotal()) { return; }
		go.value = lpFmt(lpAbs());
		pos.classList.add('d-none');
		go.classList.remove('d-none');
		go.focus();
		go.select();
	});
	go.addEventListener('keydown', function (e) {
		if (e.key === 'Escape') { e.preventDefault(); closeGo(); pos.focus(); return; }
		if (e.key !== 'Enter') { return; }
		e.preventDefault();
		var t = lpParseTime(go.value);
		if (isNaN(t) || t > lpTotal()) { go.classList.add('is-invalid'); return; }
		closeGo();
		lpSeekAbs(t);
	});
	go.addEventListener('blur', closeGo);
}

function lpTick() {
	var abs = lpAbs();
	if (!lp.tlDrag) { lpTlShow(abs); }
	lpQ('.lp-pos').textContent = lpFmt(abs);
	lpShowBuffered();
	var now = Date.now();
	// At the watched mark (95%, or the account's) the file counts as watched: tell the server
	// now and show it in the Library behind the player.
	var reached = lp.info && lp.info.duration > 0 && lp.watchedIdx !== lp.idx && abs >= lp.info.duration * (!lp.audio && +(window.gmdSettings || {}).watched_from || 95) / 100;
	if (reached) { lp.watchedIdx = lp.idx; lp.reported = now; lpReport('play', abs, true); } else
	if (!lp.el.paused && (!lp.reported || now - lp.reported > 10000)) { lp.reported = now; lpReport('play'); }
	// The chapter being played is highlighted.
	var cur = null;
	lpQ('.lp-chapters').querySelectorAll('[data-start]').forEach(function (b) { if (+b.dataset.start <= abs + 0.5) { cur = b; } });
	lpQ('.lp-chapters').querySelectorAll('[data-start]').forEach(function (b) { b.classList.toggle('active', b === cur); });
	if (lp.el.lpFeed && lp.el.lpFeed.broken && !lp.el.paused && lpAhead() < 5) { lpRestartBroken(); return; }
	lpSleepTick(abs);
	lpScreenTick();
	lpKaraokeTick();
	lpAutoDJ();
	lpEveningTick();
	lpPreload();
	if (lpFadeNext()) { return; }
	lpSessionPosition();
}

function lpEnded() {
	// A converted stream that ends well before the file does was cut off.
	if (!lpDirect() && lp.info && lp.info.duration && lpPosition() < lp.info.duration - 10) { lpRestartBroken(); return; }
	lpReport('end');
	if (lp.repeat === 'one') { lpSeek(0); return; }
	if (lp.sleep && lp.sleep.mode === 'file') { lpSleepNow(); return; }
	lpStep(1, true);
}

// lpStep goes to the next (d=1) or previous (d=-1) entry; auto is the step
// at the end of a file, which stops at the end of the list unless repeating.
function lpStep(d, auto) {
	if (!lp || !auto && (lpLocked() || lpQuiz)) { return; }
	if (d > 0) {
		// The preloaded entry is the one lpNextIndex picked.
		var run = auto ? (lp.autoRun || 0) + 1 : 0;
		if (lp.pre && lp.pre.idx >= 0) { lp.autoRun = run; lpLoad(lp.pre.idx); return; }
		var next = lpNextIndex(auto);
		if (next < 0 && !auto && lp.shuffle) { next = lpNextIndex(false); }
		if (next >= 0) { lp.autoRun = run; lpLoad(next); return; }
		// A video that played to the end with nothing after it closes the
		// player (music stays, to play on).
		if (auto && !lp.audio) { lpClose(true); }
		return;
	}
	lpDiscardPre();
	var n = lp.list.length, i;
	if (lp.shuffle && n > 1) {
		if (lp.hist.length < 2) { return; }
		lp.hist.pop();
		lpLoad(lp.hist.pop());
		return;
	}
	i = lp.idx - 1;
	if (i < 0) { if (lp.repeat !== 'all') { return; } i = n - 1; }
	lpLoad(i);
}

// ---- Sleep timer (audiobooks) ----
function lpSetSleep(v) {
	if (!v) { lp.sleep = null; lpShowInfo(); return; }
	if (v === 'chapter') {
		var abs = lpAbs(), next = null;
		lpChapters().forEach(function (c) { if (next === null && c.start > abs + 1) { next = c.start; } });
		lp.sleep = { mode: 'chapter', at: next === null ? lpTotal() : next };
	} else if (v === 'file') {
		lp.sleep = { mode: 'file' };
		lpDiscardPre();
	} else {
		lp.sleep = { mode: 'time', at: Date.now() + (+v) * 60000 };
	}
	lpShowInfo();
}

function lpSleepText() {
	if (lp.sleep.mode === 'time') { return _tf('sleep in %d min', Math.max(1, Math.ceil((lp.sleep.at - Date.now()) / 60000))); }
	return lp.sleep.mode === 'chapter' ? _t('sleep at the end of the chapter') : _t('sleep at the end of the part');
}

function lpSleepTick(abs) {
	if (!lp.sleep) { return; }
	if ((lp.sleep.mode === 'time' && Date.now() >= lp.sleep.at) || (lp.sleep.mode === 'chapter' && abs >= lp.sleep.at)) { lpSleepNow(); }
}

function lpSleepNow() {
	lp.sleep = null;
	lp.buffering = null;
	if (lp.el) { lp.el.pause(); }
	var s = lpQ('.lp-sleep');
	if (s) { s.value = ''; }
	lpShowInfo();
	libNotify('info', _t('Sleep timer: paused'));
}

// ---- Media keys and lock screen (Media Session API) ----
function lpSessionHandlers() {
	if (!('mediaSession' in navigator)) { return; }
	var ms = navigator.mediaSession;
	var set = function (action, fn) { try { ms.setActionHandler(action, fn); } catch (e) { /* not supported */ } };
	set('play', function () { if (lp && lp.el && lp.el.paused) { lpToggle(); } });
	set('pause', function () { if (lp && lp.el && !lp.el.paused) { lpToggle(); } });
	set('stop', function () { lpClose(); });
	set('seekbackward', function (d) { lpJump(-((d && d.seekOffset) || lpJumpSecs())); });
	set('seekforward', function (d) { lpJump((d && d.seekOffset) || lpJumpSecs()); });
	set('seekto', function (d) { if (d && d.seekTime !== undefined) { lpSeekAbs(d.seekTime); } });
	lpSessionSteps();
}

// lpSessionSteps offers previous and next to the system's media controls
// (taskbar, lock screen, media keys) only when there is an entry to go
// to: without a handler the browser leaves the button out or greys it.
function lpSessionSteps() {
	if (!('mediaSession' in navigator) || !lp || !lp.list) { return; }
	var n = lp.list.length, shuffle = lp.shuffle && n > 1;
	var prev = shuffle ? lp.hist.length >= 2 : (lp.idx > 0 || (lp.repeat === 'all' && n > 1));
	var next = shuffle || lp.idx + 1 < n || (lp.repeat === 'all' && n > 1);
	var set = function (action, fn) { try { navigator.mediaSession.setActionHandler(action, fn); } catch (e) { /* not supported */ } };
	set('previoustrack', prev ? function () { lpStep(-1, false); } : null);
	set('nexttrack', next ? function () { lpStep(1, false); } : null);
}

function lpSessionMeta() {
	if (!('mediaSession' in navigator) || !window.MediaMetadata) { return; }
	var src = lpCoverSrc();
	var art = src ? [{ src: new URL(src, location.href).href, sizes: '512x512' }] : [];
	var m = (lp.info && lp.info.meta) || {};
	navigator.mediaSession.metadata = new MediaMetadata({ title: m.title || lpItem().label, artist: m.artist || lpEntry() || '',
		album: m.album || lpEntry() || '', artwork: art });
	lpSessionSteps();
}

function lpSessionPosition() {
	if (!('mediaSession' in navigator) || !navigator.mediaSession.setPositionState) { return; }
	var total = lpTotal();
	if (!(total > 0)) { return; }
	try { navigator.mediaSession.setPositionState({ duration: total, position: Math.min(lpAbs(), total), playbackRate: (lp.el && lp.el.playbackRate) || 1 }); } catch (e) { /* ignore */ }
}

function lpSessionClear() {
	if (!('mediaSession' in navigator)) { return; }
	navigator.mediaSession.metadata = null;
	navigator.mediaSession.playbackState = 'none';
	['play', 'pause', 'stop', 'previoustrack', 'nexttrack', 'seekbackward', 'seekforward', 'seekto'].forEach(function (a) {
		try { navigator.mediaSession.setActionHandler(a, null); } catch (e) { /* ignore */ }
	});
}

// ---- Karaoke ----
// Music without the vocals (the server's filter, or the AI service's
// instrumental once it is there) and the lyrics: timed ones highlight the
// line being sung and keep it in the middle; a click on a line jumps there.
function lpKaraokeToggle() {
	var w = lp.kWait;
	lp.karaoke = !lp.karaoke;
	lpKaraokeShow();
	lpDiscardPre();
	if (w && !lp.karaoke) {
		// Not waiting any longer: the song plays as it is.
		if (!w.keep) { w.go(false); return; }
		lpKaraokeWaitEnd();
		lpKaraokeLoad();
		return;
	}
	if (!lp.info) { return; }
	lpKaraokeReady(function () { lpStart(lpPosition()); lpKaraokeLoad(); }, true);
}

// lpKaraokeReady calls go once the song can be sung: the vocals removed by
// the separation service (when there is one) and the lyrics there. That can
// take minutes, so the server also prepares the next songs of the list
// (lpKaraokePrefetch). keep: the song plays on as it is until then, else
// the player waits. What can't be had isn't waited for.
function lpKaraokeReady(go, keep) {
	lpKaraokeWaitEnd();
	var it = lpItem(), mine = lp;
	if (!lp.karaoke || it.kind !== 'track' || it.kOk) { go(); return; }
	var w = lp.kWait = { keep: !!keep };
	w.go = function (ok) {
		if (lp !== mine || lp.kWait !== w) { return; }
		lpKaraokeWaitEnd();
		it.kOk = ok;
		go();
	};
	var ask = function () {
		fetch(lpBaseOf(it) + '/karaoke?ready=1', { credentials: 'same-origin' })
			.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
			.then(function (d) {
				if (lp !== mine || lp.kWait !== w) { return; }
				if (d.stem !== 'working' && d.words !== 'working') { w.go(true); return; }
				if (!keep && lp.el) { lp.el.pause(); }
				lpKaraokeWaitShow(d, w, it);
				w.timer = setTimeout(ask, 3000);
			})
			.catch(function () { w.go(false); });
	};
	ask();
}

function lpKaraokeWaitEnd() {
	if (lp && lp.kWait) { clearTimeout(lp.kWait.timer); lp.kWait = null; }
}

function lpKaraokeWaitShow(d, w, it) {
	var box = lpQ('.lp-lyrics'), key = d.stem + d.words;
	if (!box || w.key === key) { return; }
	w.key = key;
	box.innerHTML = '<div class="py-3"><span class="spinner-border spinner-border-sm me-2"></span><span class="lp-kwait"></span>' +
		'<div class="small text-muted mt-2">' + (w.keep ? _t('The song plays on as it is until then.') : _t('It starts by itself.')) + '</div>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary mt-2">' + _t('Don’t wait') + '</button></div>';
	box.querySelector('.lp-kwait').textContent = _tf('Karaoke is being prepared: %s', it.label) + ' (' +
		[d.stem === 'working' ? _t('removing the vocals') : '', d.words === 'working' ? _t('finding the lyrics') : ''].filter(Boolean).join(', ') + ')';
	box.querySelector('button').addEventListener('click', function () { w.go(false); });
	lpDockSpace();
}

// lpLyricsToggle shows the lyrics with the song as it is (the vocals stay):
// those found quickly; Whisper only by its button.
function lpLyricsToggle() {
	lp.lyrics = !lp.lyrics;
	lpKaraokeShow();
	if (lp.info) { lpKaraokeLoad(); }
}

// lpLyricsOn: the lyrics are shown (karaoke or the Lyrics button).
function lpLyricsOn() { return !!(lp && (lp.karaoke || lp.lyrics)); }

function lpKaraokeShow() {
	var b = lpQ('.lp-karaoke'), box = lpQ('.lp-lyrics'), f = lpQ('.lp-kfull'), lb = lpQ('.lp-lyricsbtn');
	if (b) { b.classList.toggle('active', !!lp.karaoke); b.setAttribute('aria-pressed', lp.karaoke ? 'true' : 'false'); }
	if (lb) { lb.classList.toggle('active', !!lp.lyrics); lb.setAttribute('aria-pressed', lp.lyrics ? 'true' : 'false'); }
	if (f) {
		f.classList.toggle('d-none', !lpLyricsOn());
		var ft = lp.karaoke ? _t('Karaoke in full screen (Esc ends it)') : _t('Lyrics in the full window (Esc ends it)');
		f.title = ft; f.setAttribute('aria-label', ft);
	}
	if (!lpLyricsOn()) { lpKaraokeFullEnd(); }
	if (box) { box.classList.toggle('d-none', !lpLyricsOn()); }
	if (lpLyricsOn() && lpSize() !== 'expanded') { lp.sized = true; lpSetSize('expanded'); }
	lpDockSpace();
}

// lpKaraokeLoad loads the lyrics of the track: for karaoke with the
// separation state, else (the Lyrics button) only the lyrics; whisper asks
// Whisper to recognize them.
function lpKaraokeLoad(whisper) {
	var box = lpQ('.lp-lyrics');
	clearTimeout(lp.kTimer);
	lp.kLines = null;
	lp.kCur = -1;
	if (!box) { return; }
	if (!lpLyricsOn() || lpItem().kind !== 'track') { box.innerHTML = ''; return; }
	var mine = lp, no = lp.loadNo, karaoke = !!lp.karaoke;
	box.innerHTML = '<div class="small text-muted py-3"><span class="spinner-border spinner-border-sm me-2"></span>' +
		(whisper ? _t('Whisper is recognizing the lyrics… (this can take a few minutes)') : _t('Looking for the lyrics…')) + '</div>';
	fetch(lpBase() + '/karaoke' + (karaoke ? '' : '?lyrics=1' + (whisper ? '&whisper=1' : '')), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (lp !== mine || lp.loadNo !== no || !lpLyricsOn() || !!lp.karaoke !== karaoke) { return; }
			lp.kLines = d.lines || [];
			lp.kSynced = !!d.synced;
			lp.kSource = d.source || '';
			lp.kStem = d.stem;
			lp.kStereo = d.stereo;
			lp.kWhisper = !!d.whisper;
			lp.kAsked = !!whisper;
			lpKaraokeRender();
			if (karaoke) { lpKaraokeWatchStem(); lpKaraokePrefetch(); }
		})
		.catch(function (e) { if (lp === mine) { box.textContent = _t('The lyrics can’t be loaded: ') + e.message; } });
}

// lpKaraokePrefetch has the server get the lyrics and instrumentals of the
// next three tracks ready while this one plays, one after the other (in list
// order; a shuffle picks the next track only when it comes, except for those
// queued with "Play next"). Behind a singer at a party the music goes on
// without karaoke: only the other singers' songs are prepared, by the server.
function lpKaraokePrefetch() {
	if (lp.repeat === 'one' || lp.stage && !lp.stage.karaoke) { return; }
	var n = lp.list.length, next = [];
	for (var k = 1; k < n && next.length < 3; k++) {
		if (lp.idx + k >= n && lp.repeat !== 'all' && !lp.shuffle) { break; }
		var it = lp.list[(lp.idx + k) % n];
		if (it.kind === 'track' && (!lp.shuffle || it.next)) { next.push(it); }
	}
	next.reduce(function (before, x) {
		return before.then(function () { return fetch(lpBaseOf(x) + '/karaoke?prefetch=1', { credentials: 'same-origin' }).catch(function () {}); });
	}, Promise.resolve());
}

function lpKaraokeRender() {
	var box = lpQ('.lp-lyrics');
	box.innerHTML = '<div class="small text-muted mb-2 lp-ly-note"></div>';
	box.classList.toggle('lp-ly-plain', !lp.kSynced);
	lpKaraokeNote();
	if (!lp.kLines.length) {
		var none = document.createElement('div');
		none.className = 'text-muted py-3';
		none.textContent = _t('No lyrics found for this track.');
		box.appendChild(none);
		// Without lyrics: Whisper (the AI service) can recognize them.
		if (!lp.karaoke && lp.kWhisper && !lp.kAsked) {
			var w = document.createElement('button');
			w.type = 'button';
			w.className = 'btn btn-sm btn-outline-primary';
			w.innerHTML = '<i class="fa-solid fa-wand-magic-sparkles me-1"></i>';
			w.appendChild(document.createTextNode(_t('Recognize the lyrics with Whisper (AI)')));
			w.addEventListener('click', function () { lpKaraokeLoad(true); });
			box.appendChild(w);
		}
		return;
	}
	lp.kLines.forEach(function (l, i) {
		var d = document.createElement('div');
		d.className = 'lp-ly';
		d.dataset.i = i;
		var words = (l.t || '').split(/\s+/).filter(Boolean);
		if (lp.kSynced && l.w && l.w.length === words.length) {
			// One span per word: lpKaraokeWords lights them up as they are sung.
			words.forEach(function (w, k) {
				var s = document.createElement('span');
				s.className = 'lp-w';
				s.dataset.w = l.w[k];
				s.textContent = w;
				d.appendChild(s);
				if (k < words.length - 1) { d.appendChild(document.createTextNode(' ')); }
			});
		} else {
			d.textContent = l.t || (lp.kSynced ? '♪' : ' ');
		}
		if (lp.kSynced) { d.addEventListener('click', function () { lpSeekAbs(lpPartStart() + l.s); }); }
		box.appendChild(d);
	});
	lp.kCur = -1;
	lpKaraokeTick();
}

function lpKaraokeNote() {
	var n = lpQ('.lp-ly-note');
	if (!n) { return; }
	var src = { lrc: _t('lyrics file'), tag: _t('lyrics tag'), lrclib: 'LRCLIB', whisper: _t('recognized by Whisper'), web: 'LyricsOVH/LRCLIB' }[lp.kSource];
	var parts = [];
	if (src) { parts.push(_tf('Lyrics: %s', src) + (lp.kSynced ? '' : ' ' + _t('(without times)'))); }
	if (!lp.karaoke) {
		n.textContent = parts.join(' · ');
		return;
	}
	if (lp.kStem !== 'ready' && lp.kStereo === false) {
		parts.push(_t('mono recording: the vocals can’t be removed'));
	} else {
		parts.push({ ready: _t('vocals removed by AI'), working: _t('AI separation running, the filter reduces the vocals meanwhile'),
			failed: _t('AI separation failed, the filter reduces the vocals') }[lp.kStem] || _t('the filter reduces the vocals'));
	}
	n.textContent = parts.join(' · ');
}

function lpKaraokeTick() {
	if (!lpLyricsOn() || !lp.kLines || !lp.kSynced) { return; }
	var t = lpPosition(), cur = -1;
	for (var i = 0; i < lp.kLines.length; i++) { if (lp.kLines[i].s <= t + 0.15) { cur = i; } else { break; } }
	if (cur !== lp.kCur) {
		lp.kCur = cur;
		var box = lpQ('.lp-lyrics');
		box.querySelectorAll('.lp-ly.now').forEach(function (e) { e.classList.remove('now'); });
		var el = cur >= 0 ? box.querySelector('.lp-ly[data-i="' + cur + '"]') : null;
		if (el) { el.classList.add('now'); box.scrollTop = el.offsetTop - box.clientHeight / 2 + el.offsetHeight / 2; }
	}
	lpKaraokeWords();
}

// lpKaraokeWords lights up the words of the current line that were sung;
// while it has unsung words it follows the playback frame by frame
// (timeupdate comes only a few times a second).
function lpKaraokeWords() {
	var box = lpQ('.lp-lyrics'), el = box && lp.kCur >= 0 ? box.querySelector('.lp-ly[data-i="' + lp.kCur + '"]') : null;
	if (!el) { return; }
	var t = lpPosition() + 0.05, open = false;
	el.querySelectorAll('.lp-w').forEach(function (w) {
		var sung = parseFloat(w.dataset.w) <= t;
		w.classList.toggle('sung', sung);
		if (!sung) { open = true; }
	});
	if (open && !lp.kRaf && lpLyricsOn() && lp.el && !lp.el.paused) {
		lp.kRaf = requestAnimationFrame(function () { lp.kRaf = 0; lpKaraokeWords(); });
	}
}

// lpKaraokeFull shows the lyrics over the whole window, karaoke over the
// whole screen (the browser's full screen, else the window): big lyrics on
// the darkened cover, the controls below. Esc or the button again ends it.
function lpKaraokeFull() {
	var box = document.getElementById('libPlayer');
	if (box.classList.contains('lp-kfs')) { lpKaraokeFullEnd(); return; }
	box.classList.add('lp-kfs');
	box.style.setProperty('--lp-kfs-cover', lpCover() ? 'url("' + lpCover().replace(/"/g, '%22') + '")' : 'none');
	var f = lpQ('.lp-kfull');
	if (f) { f.classList.add('active'); f.querySelector('i').className = 'fa-solid fa-compress'; }
	if (lp.karaoke && box.requestFullscreen) { box.requestFullscreen().catch(function () {}); }
	lp.kCur = -1;
	lpKaraokeTick();
}

function lpKaraokeFullEnd() {
	var box = document.getElementById('libPlayer');
	if (!box || !box.classList.contains('lp-kfs')) { return; }
	box.classList.remove('lp-kfs');
	var f = lpQ('.lp-kfull');
	if (f) { f.classList.remove('active'); f.querySelector('i').className = 'fa-solid fa-expand'; }
	if (document.fullscreenElement === box && document.exitFullscreen) { document.exitFullscreen().catch(function () {}); }
	lp.kCur = -1;
	lpKaraokeTick();
}

// Esc in the browser's full screen ends it there first; the mode follows.
document.addEventListener('fullscreenchange', function () {
	var box = document.getElementById('libPlayer');
	if (box && box.classList.contains('lp-kfs') && document.fullscreenElement !== box) { lpKaraokeFullEnd(); }
});

// lpKaraokeWatchStem switches to the AI instrumental when the service
// finished it.
function lpKaraokeWatchStem() {
	clearTimeout(lp.kTimer);
	if (lp.kStem !== 'working') { return; }
	var mine = lp, no = lp.loadNo;
	lp.kTimer = setTimeout(function () {
		if (lp !== mine || lp.loadNo !== no || !lp.karaoke) { return; }
		fetch(lpBase() + '/karaoke?state=1', { credentials: 'same-origin' })
			.then(function (r) { return r.ok ? r.json() : null; })
			.then(function (d) {
				if (!d || lp !== mine || lp.loadNo !== no || !lp.karaoke) { return; }
				lp.kStem = d.stem;
				lpKaraokeNote();
				// Near the end the next play gets it.
				if (d.stem === 'ready' && lpPosition() < (lp.info.duration || 0) - 5) { lpDiscardPre(); lpStart(lpPosition()); }
				if (d.stem === 'working') { lpKaraokeWatchStem(); }
			})
			.catch(function () { lpKaraokeWatchStem(); });
	}, 15000);
}

// ---- AirPlay ----
// Safari offers AirPlay on the media element (its own device list). The
// Apple TV loads the element's URL without the login, so while the element
// plays there it gets URLs signed for the file (HandlePlayerCast with
// target=airplay): the file itself, or converted video as HLS. Choosing
// the browser again goes back to the usual stream.
var lpAirPlayIcon = '<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" style="vertical-align:-2px">' +
	'<path d="M3 3h18a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1h-3.5l-1.6-2H20V5H4v10h3.1l-1.6 2H3a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z"/>' +
	'<path d="M12 13l6 8H6z"/></svg>';

function lpAirPlaying() { return !!(lp && lp.el && lp.el.webkitCurrentPlaybackTargetIsWireless); }

// lpAirPlayWatch shows the button while an AirPlay device is there and
// switches the stream when the element moves to or from one.
function lpAirPlayWatch(el, mine) {
	if (window.lpShareRoot) { return; }
	if (!window.WebKitPlaybackTargetAvailabilityEvent) { return; }
	el.setAttribute('x-webkit-airplay', 'allow');
	el.addEventListener('webkitplaybacktargetavailabilitychanged', function (e) {
		el.lpAirPlayAvailable = e.availability === 'available';
		if (lp && lp.el === el) { lpAirPlayShowButton(); }
	});
	el.addEventListener('webkitcurrentplaybacktargetiswirelesschanged', mine(function () {
		lpAirPlayShowButton();
		lpEqShow();
		lpDiscardPre();
		lpStart(lpPosition());
	}));
}

function lpAirPlayShowButton() {
	var b = lp && lpQ('.lp-airplay');
	if (!b) { return; }
	b.classList.toggle('d-none', !(lp.el && lp.el.lpAirPlayAvailable));
	b.classList.toggle('active', lpAirPlaying());
	lpCastInfoShow();
}

function lpAirPlayStart(t) {
	var el = lp.el, mine = lp, q = lpQ('.lp-quality').value, prev = lp.hlsSid || '';
	lpUnfeed(el);
	lp.hlsSid = '';
	lp.offset = t;
	fetch(lpBase() + '/cast?target=airplay&q=' + encodeURIComponent(q) + '&start=' + Math.floor(t) + lpSelParams() +
		'&pid=a' + lpPid + '&prev=' + encodeURIComponent(prev), { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (lp !== mine || lp.el !== el) {
				if (d.session) { fetch(lpHlsRoot() + d.session + '/stop', { credentials: 'same-origin' }).catch(function () {}); }
				return;
			}
			lp.hlsSid = d.session || '';
			lp.airplayDirect = !!d.direct;
			lp.offset = d.direct ? 0 : (d.start || 0);
			var at = Math.max(0, t - lp.offset);
			if (at > 0.05) { el.addEventListener('loadedmetadata', function f() { el.removeEventListener('loadedmetadata', f); el.currentTime = at; }); }
			el.src = (d.base || location.origin) + d.url;
			el.play().catch(function () {});
			lp.userPaused = false;
			lpShowInfo();
			lpShowState();
		})
		.catch(function (e) { libNotify('error', _t('Can\'t play over AirPlay: ') + e.message); });
}

// ---- Chromecast ----
// Google's Cast SDK (Chrome and Edge, only on HTTPS pages) is loaded when the
// player opens. Its button shows while a Chromecast is in the network.
// While casting, lp.cast stands in for the media element (lpCastEl): the
// player's controls, timeline, position reports and playlist work as
// before, and the device plays URLs the server signed for it
// (HandlePlayerCast). Ending the session goes on in the browser, paused.
var lpCastState = { loading: false, ctx: null, player: null, ctrl: null };

function lpCastLoad() {
	if (window.lpShareRoot) { return; }
	if (lpCastState.loading || !window.isSecureContext || !window.chrome) { return; }
	lpCastState.loading = true;
	window.__onGCastApiAvailable = function (ok) { if (ok) { lpCastInit(); } };
	var s = document.createElement('script');
	s.src = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';
	s.async = true;
	document.head.appendChild(s);
}

function lpCastInit() {
	var fw = cast.framework, ctx = fw.CastContext.getInstance();
	ctx.setOptions({ receiverApplicationId: chrome.cast.media.DEFAULT_MEDIA_RECEIVER_APP_ID, autoJoinPolicy: chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED });
	lpCastState.ctx = ctx;
	lpCastState.player = new fw.RemotePlayer();
	lpCastState.ctrl = new fw.RemotePlayerController(lpCastState.player);
	ctx.addEventListener(fw.CastContextEventType.CAST_STATE_CHANGED, lpCastShowButton);
	ctx.addEventListener(fw.CastContextEventType.SESSION_STATE_CHANGED, function (e) {
		if (e.sessionState === fw.SessionState.SESSION_STARTED) { lpCastStart(); }
		if (e.sessionState === fw.SessionState.SESSION_ENDED) { lpCastEnd(); }
	});
	lpCastState.ctrl.addEventListener(fw.RemotePlayerEventType.ANY_CHANGE, lpCastChanged);
	lpCastShowButton();
}

function lpCastSession() { return lpCastState.ctx ? lpCastState.ctx.getCurrentSession() : null; }

function lpCastShowButton() {
	if (window.lpShareRoot) { return; }
	var b = lp && lpQ('.lp-cast');
	lpCastInfoShow();
	if (!b || !lpCastState.ctx) { return; }
	var st = lpCastState.ctx.getCastState(), S = cast.framework.CastState;
	b.classList.toggle('d-none', st === S.NO_DEVICES_AVAILABLE);
	b.classList.toggle('active', st === S.CONNECTED);
	var label = st === S.CONNECTED ? _t('Stop playing on the Chromecast') : _t('Play on a Chromecast');
	b.title = label;
	b.setAttribute('aria-label', label);
	lpCastInfoShow();
}

// lpCastInfoShow shows the TV button while neither the Chromecast nor the
// AirPlay button can show: it explains why (lpCastInfo).
function lpCastInfoShow() {
	if (window.lpShareRoot) { return; }
	var i = lp && lpQ('.lp-castinfo');
	if (!i) { return; }
	var cast = lpQ('.lp-cast'), air = lpQ('.lp-airplay');
	i.classList.toggle('d-none', !(cast && cast.classList.contains('d-none') && air && air.classList.contains('d-none')));
}

// lpCastWhy says why no device is offered and what helps.
function lpCastWhy() {
	var why;
	if (!window.isSecureContext) {
		why = _t('Chromecast needs the page over HTTPS.');
	} else if (!window.chrome) {
		why = _t('Chromecast works in Chrome and Edge (in Brave after switching on Media Router).');
	} else if (navigator.brave && !lpCastState.ctx) {
		why = _t('In Brave, switch on “Media Router” under brave://settings/extensions and restart Brave.');
	} else if (!lpCastState.ctx) {
		why = _t('Google’s Chromecast library didn’t load (blocked by an extension or the network?).');
	} else {
		why = _t('No Chromecast was found in this network.') + (navigator.brave ? ' ' + _t('In Brave, switch on “Media Router” under brave://settings/extensions and restart Brave.') : '');
	}
	return why;
}

function lpCastInfo() {
	libNotify('info', lpCastWhy() + ' ' + _t('AirPlay works in Safari on Mac, iPhone and iPad. Other TVs: the Jellyfin or DLNA access under My Account → Apps and devices.'));
}

// lpCastToggle opens Chrome's device list, or ends the session.
function lpCastToggle() {
	var ctx = lpCastState.ctx;
	if (!ctx) { return; }
	if (lpCastSession()) { ctx.endCurrentSession(true); return; }
	ctx.requestSession().catch(function (e) {
		if (e !== chrome.cast.ErrorCode.CANCEL && e !== 'cancel') { libNotify('error', _t('Can\'t connect to the Chromecast: ') + e); }
	});
}

// lpCastStart moves what plays to the device that just connected.
function lpCastStart() {
	if (!lp || lp.cast) { return; }
	lpTvEnd();
	var pos = lpPosition();
	lpDiscardPre();
	lpStopHLS();
	lpCastAttach();
	if (lp.info) { lpStart(pos); }
}

function lpCastAttach() {
	var sess = lpCastSession(), dev = sess && sess.getCastDevice();
	lp.cast = lpCastEl((dev && dev.friendlyName) || 'Chromecast');
	lp.buffering = null;
	lpPlaceEl(lp.cast.el);
	lpCastShowButton();
}

// lpCastEnd goes on in the browser where the device was, paused.
function lpCastEnd() {
	if (!lp || !lp.cast) { lpCastShowButton(); return; }
	var pos = lpPosition();
	lp.cast = null;
	lpPlaceEl(lpTake(!!lp.audio));
	lpCastShowButton();
	if (!lp.info) { return; }
	lpShowCover();
	lpStart(pos);
	lp.buffering = null;
	lp.el.pause();
	lp.userPaused = true;
	lpShowInfo();
	lpShowState();
}

var lpNoRanges = { length: 0, start: function () { return 0; }, end: function () { return 0; } };

// lpCastEl is the stand-in for the media element: a picture of the cover
// and the device's name, with the element's properties (time, paused,
// volume) answered by the remote player.
function lpCastEl(device) {
	var el = document.createElement('div');
	el.className = 'lp-cast-screen';
	el.innerHTML = '<img alt="" class="d-none"><div class="small"><i class="fa-brands fa-chromecast me-1"></i><span></span></div>';
	el.querySelector('span').textContent = _tf('Playing on %s', device);
	var c = { el: el, device: device, time: 0, direct: false, loading: false, ended: false };
	var P = function () { return lpCastState.player; }, C = function () { return lpCastState.ctrl; };
	var loaded = function () { return lp && lp.cast === c && P() && P().isMediaLoaded; };
	var fixed = function (v) { return { get: function () { return v; }, set: function () {} }; };
	Object.defineProperties(el, {
		currentTime: {
			get: function () { return c.time; },
			set: function (v) { c.time = v; if (loaded()) { P().currentTime = v; C().seek(); } }
		},
		paused: { get: function () { return !loaded() || P().isPaused; } },
		ended: { get: function () { return c.ended; } },
		volume: {
			get: function () { return P() ? P().volumeLevel : 1; },
			set: function (v) { if (P() && P().isConnected) { P().volumeLevel = v; C().setVolumeLevel(); } }
		},
		muted: {
			get: function () { return !!(P() && P().isMuted); },
			set: function (v) { if (P() && P().isConnected && P().isMuted !== !!v) { C().muteOrUnmute(); } }
		},
		buffered: fixed(lpNoRanges), seekable: fixed(lpNoRanges), readyState: fixed(4),
		videoWidth: fixed(0), videoHeight: fixed(0), playbackRate: fixed(1), defaultPlaybackRate: fixed(1), controls: fixed(false)
	});
	el.play = function () {
		if (loaded()) { if (P().isPaused) { C().playOrPause(); } } else if (!c.loading && lp && lp.cast === c) { lpCastPlay(lpPosition()); }
		return Promise.resolve();
	};
	el.pause = function () { if (loaded() && !P().isPaused) { C().playOrPause(); } };
	// Closing the player stops the device (the session stays for the next file).
	el.load = function () { if (loaded()) { C().stop(); } };
	el.addEventListener('click', function () { if (lp && lp.cast === c) { lpToggle(); } });
	return c;
}

// lpCastChanged follows the remote player: position, play and pause,
// volume, and the end of the file.
function lpCastChanged(e) {
	if (!lp || !lp.cast || lp.cast.loading) { return; }
	var c = lp.cast, p = lpCastState.player;
	switch (e.field) {
		case 'currentTime':
			if (p.isMediaLoaded && lp.info) { c.time = p.currentTime; lpTick(); }
			break;
		case 'isPaused':
			if (p.isPaused) { lp.userPaused = true; lp.pausedAt = Date.now(); lpReport('pause'); } else { lp.userPaused = false; }
			lpShowState();
			break;
		case 'volumeLevel': case 'isMuted':
			lpShowState();
			break;
		case 'playerState':
			if (p.playerState === chrome.cast.media.PlayerState.IDLE) {
				var sess = lpCastSession(), m = sess && sess.getMediaSession();
				var reason = m && m.idleReason;
				if (reason === chrome.cast.media.IdleReason.FINISHED && !c.ended) { c.ended = true; lpEnded(); }
				if (reason === chrome.cast.media.IdleReason.ERROR) { libNotify('error', _t('The Chromecast can\'t play this file')); }
			}
			lpShowState();
			break;
	}
}

// lpCastPlay has the device play the current file from t seconds: the
// server picks the file itself or a stream converted for the device.
function lpCastPlay(t) {
	var c = lp.cast, mine = lp, sess = lpCastSession(), s = lpSubById(lp.sel && lp.sel.sub);
	if (!sess) { return; }
	c.loading = true;
	c.ended = false;
	lp.offset = t;
	c.time = 0;
	lpShowInfo();
	var img = c.el.querySelector('img'), cover = lpCoverSrc();
	img.classList.toggle('d-none', !cover);
	if (cover && img.getAttribute('src') !== cover) { img.src = cover; }
	var qs = 'q=' + encodeURIComponent(lpQ('.lp-quality').value) + '&start=' + Math.floor(t) + lpSelParams() + '&pid=c' + lpPid +
		(s && !s.image ? '&sub=' + encodeURIComponent(s.id) : '');
	fetch(lpBase() + '/cast?' + qs, { credentials: 'same-origin' })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) {
			if (lp !== mine || lp.cast !== c) { return null; }
			var origin = d.base || location.origin, m = (lp.info && lp.info.meta) || {}, it = lpItem();
			c.direct = !!d.direct;
			lp.offset = d.start || 0;
			c.time = Math.max(0, t - lp.offset);
			var mi = new chrome.cast.media.MediaInfo(origin + d.url, d.type);
			mi.streamType = chrome.cast.media.StreamType.BUFFERED;
			if (lp.info && lp.info.duration) { mi.duration = lp.info.duration - lp.offset; }
			var md = new chrome.cast.media.GenericMediaMetadata();
			md.title = m.title || it.label;
			md.subtitle = m.sub || lpEntry() || '';
			var pre = '/library/cover/';
			if (cover.indexOf(pre) === 0) { md.images = [new chrome.cast.Image(origin + d.cover + cover.slice(pre.length))]; }
			mi.metadata = md;
			if (d.sub) {
				var tr = new chrome.cast.media.Track(1, chrome.cast.media.TrackType.TEXT);
				tr.trackContentId = origin + d.sub;
				tr.trackContentType = 'text/vtt';
				tr.subtype = chrome.cast.media.TextTrackType.SUBTITLES;
				tr.name = s.label || '';
				tr.language = s.lang || '';
				mi.tracks = [tr];
			}
			var req = new chrome.cast.media.LoadRequest(mi);
			req.autoplay = true;
			req.currentTime = c.time;
			if (d.sub) { req.activeTrackIds = [1]; }
			return sess.loadMedia(req);
		})
		.then(function (err) {
			if (lp !== mine || lp.cast !== c) { return; }
			c.loading = false;
			if (err) { throw new Error(err); }
			lp.userPaused = false;
			lpShowInfo();
			lpShowState();
		})
		.catch(function (e) {
			if (lp !== mine || lp.cast !== c) { return; }
			c.loading = false;
			lpShowInfo();
			lpShowState();
			libNotify('error', _t('Can\'t play on the Chromecast: ') + (e && e.message ? e.message : e));
		});
}

// ---- Keyboard ----
// Space play/pause, ←/→ lpJumpSecs (Shift: 5), ↑/↓ volume, 0-9 to 0-90 %,
// Home/End start/end, N/P next/previous, M mute, F full screen; not while
// typing in a field. In TV mode the arrows move the focus instead, except
// ←/→ while nothing but the player has it.
document.addEventListener('keydown', function (e) {
	if (!lp || !lp.el || e.ctrlKey || e.metaKey || e.altKey) { return; }
	var t = e.target, tag = t && t.tagName;
	if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (t && t.isContentEditable)) { return; }
	var tv = document.body.classList.contains('gmd-tv');
	if (/^[0-9]$/.test(e.key) && lpTotal() > 0 && !lp.audio) {
		e.preventDefault(); lpSeekAbs(lpTotal() * (+e.key) / 10); return;
	}
	if (e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
		e.preventDefault(); lpJump(e.key === 'ArrowLeft' ? -5 : 5); return;
	}
	if (!tv && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
		e.preventDefault();
		var v = Math.min(1, Math.max(0, Math.round(((lp.el.muted ? 0 : lpVolume()) + (e.key === 'ArrowUp' ? 0.1 : -0.1)) * 20) / 20));
		lp.el.muted = false; lpVolume(v);
		return;
	}
	switch (e.key) {
		case 'Home': e.preventDefault(); lpSeekAbs(0); break;
		case 'End': if (lpTotal() > 0) { e.preventDefault(); lpSeekAbs(lpTotal() - 5); } break;
		case ' ': case 'k': case 'K':
			if (tag === 'BUTTON' && e.key === ' ') { return; }
			e.preventDefault(); lpToggle(); break;
		case 'ArrowLeft': e.preventDefault(); lpJump(-lpJumpSecs()); break;
		case 'ArrowRight': e.preventDefault(); lpJump(lpJumpSecs()); break;
		case 'n': case 'N': lpStep(1, false); break;
		case 'p': case 'P': lpStep(-1, false); break;
		case 'm': case 'M': lp.el.muted = !lp.el.muted; break;
		case 'f': case 'F': lpFullscreen(); break;
		case 'i': case 'I': lpAbout(); break;
		case 'Escape':
			if (lpQ('.lp-fx') && !lpQ('.lp-fx').classList.contains('d-none')) { lpFx(false); break; }
			if (document.getElementById('libPlayer').classList.contains('lp-kfs')) { lpKaraokeFullEnd(); break; }
			if (document.getElementById('libPlayer').classList.contains('lp-fullwin')) { lpFullWindow(false); }
			break;
	}
});

// Stopping the media element ends the stream, which stops ffmpeg.
function lpStop() {
	if (lp) { lpReport('stop'); lpDiscardPre(); lpStopHLS(); lp.ready = null; }
	lpFadeEnd();
	lpScreenClose(true);
	if (lp && lp.el) { lpEqUnwire(lp.el); lpUnfeed(lp.el); lp.el.pause(); lp.el.removeAttribute('src'); lp.el.load(); }
	if (document.fullscreenElement) { document.exitFullscreen().catch(function () {}); }
	lpFullWindow(false);
	lp = null;
}

// lpClose ends the player; force: also when it is locked.
function lpClose(force) {
	if (!force && lpLocked()) { return; }
	lpPin = '';
	if (!force) { lpGuestsEnd(false); }
	if (lp && lp.introEnd) { lp.introEnd(true); }
	lpTvEnd();
	lpStop();
	if (lpEqCtx) { lpEqCtx.suspend().catch(function () {}); }
	lpWake(false);
	lpSessionClear();
	var box = document.getElementById('libPlayer');
	if (box) { box.classList.add('d-none'); box.innerHTML = ''; }
	lpDockSpace();
}

// The page and the dialog leave room for the docked player.
function lpDockSpace() {
	var box = document.getElementById('libPlayer');
	var on = box && !box.classList.contains('d-none');
	// Covering the window, the player needs no room below the page.
	if (on && box.classList.contains('lp-fullwin')) { return; }
	document.body.classList.toggle('lp-docked', !!on);
	document.documentElement.style.setProperty('--lp-h', on ? box.offsetHeight + 'px' : '0px');
}
if (window.ResizeObserver) { new ResizeObserver(lpDockSpace).observe(document.getElementById('libPlayer')); }


// lpAbout shows (or hides) the Info panel: what is playing, with cover,
// year, rating and overview, for an episode also the episode. It stays
// open (and follows the next file) until closed.
function lpAbout(refresh) {
	var box = document.getElementById('libPlayer'), el = box && box.querySelector('.lp-about-box');
	if (refresh && !el) { return; }
	if (el && !refresh) { el.remove(); lpQ('.lp-about').classList.remove('active'); return; }
	if (!el) {
		el = document.createElement('div');
		el.className = 'lp-about-box';
		box.appendChild(el);
		lpQ('.lp-about').classList.add('active');
	}
	var m = (lp && lp.info && lp.info.meta) || {}, cover = m.cover || lpCover();
	var esc = function (t) { var d = document.createElement('div'); d.textContent = t || ''; return d.innerHTML; };
	// An episode's heading is the series already; music shows its artist.
	var line = [m.year, m.rating ? '★ ' + m.rating : '', m.episodeTitle ? '' : m.artist].filter(Boolean).join(' · ');
	var head = m.episodeTitle ? (m.artist || lpEntry()) : (m.title || lpItem().label);
	el.innerHTML = '<button type="button" class="btn-close btn-close-white float-end" aria-label="' + _t('Close') + '"></button>' +
		(cover ? '<img src="' + esc(cover) + '" alt="">' : '') +
		'<div class="fw-semibold fs-5">' + esc(head) + '</div>' +
		(line ? '<div class="small text-white-50">' + esc(line) + '</div>' : '') +
		(m.overview ? '<p>' + esc(m.overview) + '</p>' : '') +
		(m.episodeTitle ? '<div class="lp-about-ep"><div class="fw-semibold">' + esc([m.album, m.episodeTitle].filter(Boolean).join(' · ')) + '</div>' +
			(m.aired ? '<div class="small text-white-50">' + _tf('Aired %s', esc(m.aired)) + '</div>' : '') +
			(m.episodeOverview ? '<p>' + esc(m.episodeOverview) + '</p>' : '') + '</div>' : '') +
		(m.entryType && m.entryId ? '<div class="clearfix"></div><button type="button" class="btn btn-sm btn-outline-light mt-2 lp-about-details">' +
			'<i class="fa-solid fa-circle-info me-1"></i>' + _t('Show details') + '</button>' : '');
	el.querySelector('.btn-close').addEventListener('click', function () { lpAbout(); });
	var det = el.querySelector('.lp-about-details');
	if (det) { det.addEventListener('click', function () { lpOpenDetails(m.entryType, m.entryId); }); }
}

// lpOpenDetails shows the Library details of the playing entry: the player
// leaves full screen / full window for it and keeps playing. Pages without
// the Library (Calendar) go to it.
function lpOpenDetails(type, id) {
	lpAbout();
	if (typeof openLibraryItem !== 'function') { location.href = '/library#' + type + '/' + id; return; }
	if (document.fullscreenElement && document.exitFullscreen) { document.exitFullscreen(); }
	var box = document.getElementById('libPlayer');
	if (box && box.classList.contains('lp-fullwin')) { lpFullWindow(false); }
	openLibraryItem(type, id);
}

// lpOverlaySync lays the controls over a video in full window and full
// screen; they hide after a few seconds without mouse or keys while it
// plays.
function lpOverlaySync() {
	lpFxClamp();
	var box = document.getElementById('libPlayer');
	if (!box) { return; }
	var fs = (document.fullscreenElement || document.webkitFullscreenElement) === box;
	var on = !!(lp && !lp.audio && (fs || box.classList.contains('lp-fullwin')));
	box.classList.toggle('lp-overlay', on);
	lpWake();
}

var lpIdleTimer = null;
function lpWake() {
	var box = document.getElementById('libPlayer');
	if (!box) { return; }
	box.classList.remove('lp-idle');
	clearTimeout(lpIdleTimer);
	if (!box.classList.contains('lp-overlay')) { return; }
	lpIdleTimer = setTimeout(function () {
		var main = box.querySelector('.lp-main');
		// Not while paused, or while the mouse is on the controls or a list is open.
		if (!lp || !lp.el || lp.el.paused || (main && main.matches(':hover')) ||
			(document.activeElement && document.activeElement.tagName === 'SELECT' && box.contains(document.activeElement))) {
			lpWake();
			return;
		}
		box.classList.add('lp-idle');
	}, 3000);
}

document.addEventListener('fullscreenchange', lpOverlaySync);
document.addEventListener('webkitfullscreenchange', lpOverlaySync);
['mousemove', 'mousedown', 'touchstart', 'keydown'].forEach(function (ev) {
	document.addEventListener(ev, function (e) {
		var box = document.getElementById('libPlayer');
		if (box && box.classList.contains('lp-overlay') && (ev === 'keydown' || box.contains(e.target))) { lpWake(); }
	}, { passive: true });
});
function libNotify(kind, msg) { if (typeof showToaster === 'function') { showToaster(kind, msg); } else { alert(msg); } }

// lpFxApply puts the account's filters and transforms of the playing
// video (lp.fx) on the video element.
function lpFxApply() {
	if (!lp || !lp.el || lp.el.tagName !== 'VIDEO') { return; }
	var v = lp.fx || mfxValues(null);
	lp.el.style.filter = mfxFilter(v, 'lpFxSvg');
	lp.el.style.transform = mfxTransform(v);
	var b = lpQ('.lp-fxbtn');
	if (b) { b.classList.toggle('text-info', !mfxPart(v, 'f') || !mfxPart(v, 't')); }
}

// lpFxBtn is the button of the floating box: the picture's filters, or the
// equalizer for music.
function lpFxBtn() { return lpQ('.lp-fxbtn') || lpQ('.lp-eqbtn'); }

// lpFx shows or hides (on: true/false, else toggles) the floating filters
// box over the player; for music it has the equalizer or (party) the party
// settings.
function lpFx(on, party) {
	var box = lpQ('.lp-fx');
	if (!box) { return; }
	party = !!party;
	if (on === undefined) { on = box.classList.contains('d-none') || !!lp.fxParty !== party; }
	if (on && party && lpLocked()) { return; }
	box.classList.toggle('d-none', !on);
	lp.fxParty = on && party;
	lpFxBtn().classList.toggle('active', on && !party);
	if (lpQ('.lp-partybtn')) { lpQ('.lp-partybtn').classList.toggle('active', on && party); }
	if (!on) { return; }
	if (lp.music) {
		var title = party ? _t('Party') : _t('Equalizer');
		lpQ('.lp-fx-title').textContent = title;
		box.setAttribute('aria-label', title);
		if (party) { lpPartyPanel(); } else { lpEqPanel(); }
		lpFxClamp();
		return;
	}
	if (lpSize() === 'mini') { lp.sized = true; lpSetSize('expanded'); }
	lpFxPanel();
	lpFxClamp();
}

// lpFxDrag moves the filters box by its title bar. The place (left/top
// within the player) holds while the player is open; lpFxClamp keeps it
// inside the window when the player changes size.
function lpFxDrag() {
	var box = lpQ('.lp-fx'), head = box.querySelector('.lp-fx-head'), start = null;
	head.addEventListener('pointerdown', function (e) {
		if (e.button !== 0 || e.target.closest('button')) { return; }
		var r = box.getBoundingClientRect();
		start = { x: e.clientX - r.left, y: e.clientY - r.top };
		head.setPointerCapture(e.pointerId);
		e.preventDefault();
	});
	head.addEventListener('pointermove', function (e) {
		if (!start) { return; }
		var p = box.offsetParent.getBoundingClientRect();
		lp.fxPos = { left: e.clientX - start.x - p.left, top: e.clientY - start.y - p.top };
		lpFxClamp();
	});
	var end = function () { start = null; };
	head.addEventListener('pointerup', end);
	head.addEventListener('pointercancel', end);
}

// lpFxClamp keeps the filters box inside the window, at its moved place.
function lpFxClamp() {
	var box = lpQ('.lp-fx');
	if (!box || !lp || box.classList.contains('d-none') || !box.offsetParent) { return; }
	var p = box.offsetParent.getBoundingClientRect();
	var vw = document.documentElement.clientWidth, vh = window.innerHeight;
	if (!lp.fxPos) {
		// Not moved yet: its CSS place, unless that leaves the window (above
		// a tall player).
		var r = box.getBoundingClientRect();
		if (r.top >= 0 && r.left >= 0 && r.right <= vw && r.bottom <= vh) { return; }
		lp.fxPos = { left: r.left - p.left, top: r.top - p.top };
	}
	var left = Math.min(Math.max(lp.fxPos.left, -p.left), vw - p.left - box.offsetWidth);
	var top = Math.min(Math.max(lp.fxPos.top, -p.top), vh - p.top - Math.min(box.offsetHeight, 48));
	box.style.left = Math.max(left, -p.left) + 'px';
	box.style.top = top + 'px';
	box.style.right = box.style.bottom = 'auto';
}

// lpFxPanel shows the filters of the playing video in the box.
function lpFxPanel() {
	var box = lpQ('.lp-fx .lp-fx-body');
	if (!box || lp.music || lpQ('.lp-fx').classList.contains('d-none')) { return; }
	lp.fx = lp.fx || mfxValues(null);
	if (!lp.fxSave) {
		lp.fxSave = mfxSaver(function () { return '/library/play/fx'; }, function () { var it = lpItem(); return { kind: it.kind, id: it.id }; });
	}
	box.innerHTML = '';
	box.appendChild(mfxPanel(lp.fx, function (v) { lp.fx = v; lpFxApply(); lp.fxSave(v); },
		function (r) { return lp.el ? mfxFit(lp.el.clientWidth, lp.el.clientHeight, r) : 100; }));
}
` + playerEqJS + playerPartyJS + playerPartyGuestsJS + playerPartyQuizJS + playerPartyPlanJS + playerPartyLockJS + partyScreenJS + partyBarsJS + partyTVJS + mediaFxJS
