package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// HandlePlayerNames answers title, artist and album of songs
// (/library/play/names?ids=1,2,3): the playlist knows them by labels made of
// the file names. With kind=episode the show, number and title of episodes.
// What the account may not see is left out.
func HandlePlayerNames(c *gin.Context) {
	ids := strings.Split(c.Query("ids"), ",")
	list := make([]string, 0, len(ids))

	for i := range ids[:min(len(ids), 50)] {
		if n, err := strconv.ParseUint(ids[i], 10, 32); err == nil {
			list = append(list, strconv.FormatUint(n, 10))
		}
	}

	if len(list) == 0 {
		c.JSON(http.StatusOK, []partySong{})

		return
	}

	if c.Query("kind") == "episode" {
		c.JSON(http.StatusOK, episodeNames(accessOf(c), list))

		return
	}

	c.JSON(http.StatusOK, append([]partySong{}, findSongs(groupsOf(accessOf(c), "album"), jfQuery{
		Cond: logger.JoinStrings(" AND x.id IN (", strings.Join(list, ","), ")"), Limit: len(list),
	})...))
}

type episodeName struct {
	ID    uint   `json:"id"    db:"id"`
	Show  string `json:"show"  db:"show_name"`
	Ident string `json:"ident" db:"identifier"`
	Title string `json:"title" db:"title"`
}

// episodeNames are the names of episode files (serie_episode_files.id).
func episodeNames(acc *userAccess, ids []string) []episodeName {
	k := libKindByType(playLibKinds["episode"])
	rows := database.StructscanT[episodeName](false, uint(len(ids)), logger.JoinStrings(
		`SELECT f.id, COALESCE(s.seriename, '') AS show_name, COALESCE(e.identifier, '') AS identifier, COALESCE(e.title, '') AS title
		FROM serie_episode_files f INNER JOIN dbserie_episodes e ON e.id = f.dbserie_episode_id INNER JOIN dbseries s ON s.id = e.dbserie_id
		WHERE f.id IN (`, strings.Join(ids, ","), ")"))
	out := make([]episodeName, 0, len(rows))

	for i := range rows {
		if acc.allowsFile(k, new(uint64(rows[i].ID))) {
			out = append(out, rows[i])
		}
	}

	return out
}

// partyScreenCSS styles the party screen (#lpScreen).
const partyScreenCSS = `
#lpScreen{position:fixed;inset:0;z-index:2070;background:#000;color:#fff;overflow:hidden;font-size:clamp(1rem,1.7vw,1.9rem)}
#lpScreen.lp-idle{cursor:none}
#lpScreen .ps-bg,#lpScreen .ps-photo{position:absolute;inset:0;background:center/cover no-repeat}
#lpScreen .ps-bg{inset:-4rem;filter:blur(40px) brightness(.45);transition:background-image 1s}
#lpScreen .ps-photo{opacity:0;transition:opacity 1.6s;background-size:contain;background-color:#000}
#lpScreen .ps-photo.on{opacity:1}
#lpScreen canvas{position:absolute;left:0;right:0;bottom:0;width:100%;height:42%;pointer-events:none;opacity:.75}
#lpScreen .ps-now{position:absolute;left:5vw;right:5vw;top:50%;transform:translateY(-50%);display:flex;align-items:center;gap:4vw}
#lpScreen .ps-cover{width:min(34vw,52vh);height:min(34vw,52vh);object-fit:cover;border-radius:1rem;box-shadow:0 1rem 4rem rgba(0,0,0,.6);background:rgba(255,255,255,.08);will-change:transform}
#lpScreen .ps-text{min-width:0;flex:1 1 auto;text-shadow:0 2px 12px rgba(0,0,0,.8)}
#lpScreen .ps-title{font-size:2.6em;font-weight:700;line-height:1.15;overflow-wrap:anywhere}
#lpScreen .ps-sub{font-size:1.25em;opacity:.85;margin-top:.4em}
#lpScreen .ps-line{height:.3em;border-radius:.2em;background:rgba(255,255,255,.25);margin-top:1.1em;overflow:hidden}
#lpScreen .ps-line div{height:100%;width:0;background:#fff}
#lpScreen .ps-next{margin-top:1.4em;opacity:.9}
#lpScreen .ps-next div{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
#lpScreen .ps-clock{position:absolute;right:3vw;top:3vh;font-size:1.6em;font-variant-numeric:tabular-nums;text-shadow:0 2px 12px rgba(0,0,0,.8)}
#lpScreen .ps-ctl{position:absolute;left:3vw;top:3vh;display:flex;gap:.5rem;transition:opacity .4s}
#lpScreen.lp-idle .ps-ctl{opacity:0}
#lpScreen .ps-tv.active{background:#fff;color:#000}
#lpScreen .ps-note{position:absolute;left:3vw;top:calc(3vh + 3.2rem);z-index:3;max-width:min(90vw,36rem);padding:.6rem .9rem;border-radius:.5rem;background:rgba(0,0,0,.8);font-size:1rem}
#lpScreen .ps-note:empty{display:none}
#lpScreen.ps-photos .ps-now{top:auto;bottom:4vh;transform:none;padding:1rem 1.4rem;border-radius:1rem;background:rgba(0,0,0,.55);right:auto;max-width:70vw;gap:1.5rem}
#lpScreen.ps-photos .ps-cover{width:8em;height:8em;border-radius:.5rem}
#lpScreen.ps-photos .ps-title{font-size:1.4em}#lpScreen.ps-photos .ps-sub{font-size:1em}
#lpScreen.ps-photos .ps-line,#lpScreen.ps-photos .ps-next{margin-top:.5em}
@media (orientation:portrait){#lpScreen:not(.ps-photos) .ps-now{flex-direction:column;text-align:center;align-items:center}
#lpScreen:not(.ps-photos) .ps-text{width:100%;flex:none}#lpScreen .ps-cover{width:min(70vw,40vh);height:min(70vw,40vh)}#lpScreen.ps-photos .ps-now{max-width:90vw}}
`

// partyScreenJS is the party screen: what plays and what comes next over the
// whole screen, for a TV or projector, with bars that move to the music and
// the blurred cover or the pictures of a photo album behind it.
const partyScreenJS = `
// ---- Party screen ----
// away: only for the TV (lpTv), not shown here.
function lpScreenOpen(away) {
	if (!lp) { return; }
	if (lp.screen) {
		if (away === true || !lp.screen.away) { return; }
		lp.screen.away = false;
		lp.screen.box.classList.remove('d-none');
		if (lp.screen.box.requestFullscreen) { lp.screen.box.requestFullscreen().catch(function () {}); }
		lpScreenShow();
		return;
	}
	away = away === true;
	var box = document.createElement('div');
	box.id = 'lpScreen';
	box.setAttribute('data-bs-theme', 'dark');
	var btn = function (cls, icon, title) {
		return '<button type="button" class="btn btn-outline-light ' + cls + '" title="' + title + '" aria-label="' + title + '"><i class="fa-solid ' + icon + '"></i></button>';
	};
	box.innerHTML = '<div class="ps-bg"></div><div class="ps-photo"></div><div class="ps-photo"></div><canvas aria-hidden="true"></canvas>' +
		'<div class="ps-now"><img class="ps-cover" alt=""><div class="ps-text"><div class="ps-title"></div><div class="ps-sub"></div>' +
		'<div class="ps-line"><div></div></div><div class="ps-next"></div></div></div>' +
		'<div class="ps-clock"></div>' +
		'<div class="ps-ctl">' + btn('ps-prev', 'fa-backward-step', _t('Previous (P)')) + btn('ps-play', 'fa-pause', _t('Play or pause')) +
		btn('ps-skip', 'fa-forward-step', _t('Next (N)')) + btn('ps-sing d-none', 'fa-microphone', _t('Next singer on stage')) +
		'<button type="button" class="btn btn-outline-light ps-tv"><i class="fa-brands fa-chromecast"></i></button>' + btn('ps-sound d-none', 'fa-volume-high', '') + btn('ps-close', 'fa-xmark', _t('Close the party screen')) + '</div><div class="ps-note" role="status"></div>';
	box.classList.toggle('d-none', away);
	document.body.appendChild(box);
	var s = lp.screen = { box: box, timers: [], away: away }, q = function (sel) { return box.querySelector(sel); };
	q('.ps-prev').addEventListener('click', function () { lpStep(-1, false); });
	q('.ps-play').addEventListener('click', lpToggle);
	q('.ps-skip').addEventListener('click', function () { lpStep(1, false); });
	q('.ps-sing').addEventListener('click', function () { if (!lpLocked()) { lpGuestsSing(); } });
	q('.ps-tv').addEventListener('click', lpTvToggle);
	q('.ps-sound').addEventListener('click', lpTvSound);
	lpTvLook();
	lpTvShow();
	q('.ps-close').addEventListener('click', function () { if (!lpLocked()) { lpScreenClose(); } });
	q('.ps-cover').addEventListener('error', function () { this.style.visibility = 'hidden'; });
	var awake = function () {
		box.classList.remove('lp-idle');
		clearTimeout(s.idle);
		s.idle = setTimeout(function () { box.classList.add('lp-idle'); }, 3000);
	};
	['pointermove', 'pointerdown', 'keydown', 'focusin'].forEach(function (e) { box.addEventListener(e, awake); });
	awake();
	var clock = function () { q('.ps-clock').textContent = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }); };
	clock();
	s.timers.push(setInterval(clock, 5000));
	if (!away && box.requestFullscreen) { box.requestFullscreen().catch(function () {}); }
	if (lp.el && !lp.el.paused) { lpWake(true); }
	lpScreenShow();
	lpGuestsScreen();
	lpScreenPhotos();
	lpScreenVisuals();
}

// lpScreenClose takes the screen away. While it is on a TV it is only hidden
// here, so that the page can be used meanwhile; force: removed anyway.
function lpScreenClose(force) {
	if (!lp || !lp.screen) { return; }
	var s = lp.screen;
	if (lpTv && force !== true) {
		if (s.away) { return; }
		s.away = true;
		s.full = false;
		s.box.classList.add('d-none');
		if (document.fullscreenElement === s.box) { document.exitFullscreen().catch(function () {}); }
		if (!lp.stage) { libNotify('info', _t('The TV goes on. Open the party screen again to end it there.')); }
		return;
	}
	lp.screen = null;
	lpQuizStop();
	s.timers.forEach(clearInterval);
	clearTimeout(s.idle);
	if (document.fullscreenElement === s.box) { document.exitFullscreen().catch(function () {}); }
	if (s.tap) { try { lpEqNodes[lpEqNodes.length - 1].disconnect(s.tap); } catch (e) { /* gone */ } }
	s.box.remove();
	if (!lp.el || lp.el.tagName !== 'VIDEO') { lpWake(false); }
}

// Esc in the browser's full screen ends it there first; the screen follows,
// or fills the window while the player is locked.
document.addEventListener('fullscreenchange', function () {
	if (!lp || !lp.screen) { return; }
	if (document.fullscreenElement === lp.screen.box) { lp.screen.full = true; } else if (lp.screen.full && !lpPin) { lpScreenClose(); }
});
document.addEventListener('keydown', function (e) {
	if (e.key !== 'Escape' || !lp || !lp.screen || lp.screen.away || document.getElementById('lpLockBox')) { return; }
	e.preventDefault(); e.stopImmediatePropagation();
	if (!lpLocked()) { lpScreenClose(); }
}, true);

// lpComing are the next entries, as far as they are known: with shuffle only
// the ones queued with "Play next" and the one already loaded.
function lpComing(count) {
	var n = lp.list.length, out = [];
	if (lp.shuffle) {
		for (var q = 1; q < n; q++) { if (lp.list[(lp.idx + q) % n].next) { out.push(lp.list[(lp.idx + q) % n]); } }
		if (lp.pre && lp.pre.idx >= 0 && out.indexOf(lp.list[lp.pre.idx]) < 0) { out.unshift(lp.list[lp.pre.idx]); }
	} else {
		for (var i = lp.idx + 1; i < n; i++) { out.push(lp.list[i]); }
	}
	return out.slice(0, count);
}

// lpSongNames are the names by kind and file id: artist, title and album of
// songs; show, number and title of episodes.
var lpSongNames = {};

// lpSongName is how the party screen and the playlist show an entry; until
// its names are there, the label, a song's without the file's track number.
function lpSongName(x) {
	var n = lpSongNames[x.kind + x.id];
	if (n && x.kind === 'episode') { return [n.show, [n.ident, n.title].filter(Boolean).join(' ')].filter(Boolean).join(' – ') || x.label; }
	if (x.kind !== 'track') { return x.label; }
	return n ? [n.artist, n.title].filter(Boolean).join(' – ') + (n.album ? ' · ' + n.album : '') : x.label.replace(/^(\d{1,2}[-.])?\d{1,3}\s*[-._)]\s*/, '');
}

// lpLoadNames asks for the names of these entries and shows them.
function lpLoadNames(list) {
	if (window.lpShareRoot) { return; }
	['track', 'episode'].forEach(function (kind) {
		var ids = list.filter(function (x) { return x.kind === kind && lpSongNames[kind + x.id] === undefined; }).map(function (x) { return x.id; });
		if (ids.length) { lpFetchNames(kind, ids); }
	});
}

function lpFetchNames(kind, ids) {
	// Asked for once; null: not known (yet).
	ids.forEach(function (id) { lpSongNames[kind + id] = null; });
	fetch('/library/play/names?kind=' + kind + '&ids=' + ids.join(','), { credentials: 'same-origin' })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } return r.json(); })
		.then(function (d) { d.forEach(function (x) { lpSongNames[kind + x.id] = x; }); lpListNames(); lpScreenShow(); })
		.catch(function () { ids.forEach(function (id) { delete lpSongNames[kind + id]; }); });
}

// lpScreenShow puts what plays on the screen; called with every change.
function lpScreenShow() {
	if (!lp || !lp.screen) { return; }
	var box = lp.screen.box, q = function (sel) { return box.querySelector(sel); }, m = (lp.info && lp.info.meta) || {};
	var src = lpCoverSrc(), img = q('.ps-cover');
	q('.ps-title').textContent = m.title || lpItem().label;
	q('.ps-sub').textContent = [m.artist, m.album].filter(Boolean).join(' · ') || lpEntry();
	if (img.getAttribute('src') !== src) {
		if (src) { img.style.visibility = ''; img.src = src; } else { img.removeAttribute('src'); img.style.visibility = 'hidden'; }
		q('.ps-bg').style.backgroundImage = src ? 'url("' + src.replace(/"/g, '%22') + '")' : 'none';
	}
	var next = q('.ps-next'), coming = lpComing(3);
	// A few more, so the next change has them already.
	lpLoadNames(lpComing(8));
	next.innerHTML = '';
	coming.forEach(function (x, i) {
		var d = document.createElement('div');
		d.textContent = (i ? '' : _t('Up next:') + ' ') + lpSongName(x) + (x.from ? ' (' + x.from + ')' : '');
		next.appendChild(d);
	});
	lpScreenTick();
}

function lpScreenTick() {
	if (!lp || !lp.screen) { return; }
	var total = lpTotal(), box = lp.screen.box;
	box.querySelector('.ps-line div').style.width = (total > 0 ? Math.min(100, lpAbs() / total * 100) : 0) + '%';
	box.querySelector('.ps-play i').className = 'fa-solid ' + (lp.el && lp.el.paused && !lp.buffering ? 'fa-play' : 'fa-pause');
}

// lpScreenPhotos shows the chosen photo album behind it, a picture every 12
// seconds.
function lpScreenPhotos() {
	var s = lp.screen, id = lpStore('lp-screen-album');
	if (!s) { return; }
	clearInterval(s.photos);
	s.box.classList.remove('ps-photos');
	s.box.querySelectorAll('.ps-photo').forEach(function (x) { x.classList.remove('on'); });
	if (!id) { return; }
	fetch('/photos/party?album=' + encodeURIComponent(id), { credentials: 'same-origin' })
		.then(function (r) { return r.ok ? r.json() : { ids: [] }; })
		.then(function (d) {
			if (!lp || lp.screen !== s || !d.ids.length) { return; }
			var at = 0, layers = s.box.querySelectorAll('.ps-photo'), top = 0, busy = false;
			var show = function () {
				if (busy || document.hidden) { return; }
				busy = true;
				var img = new Image(), src = '/photos/view/' + d.ids[at++ % d.ids.length];
				img.onload = function () {
					busy = false;
					if (!lp || lp.screen !== s) { return; }
					s.box.classList.add('ps-photos');
					top = 1 - top;
					layers[top].style.backgroundImage = 'url("' + src + '")';
					layers[top].classList.add('on');
					layers[1 - top].classList.remove('on');
				};
				img.onerror = function () { busy = false; };
				img.src = src;
			};
			show();
			s.photos = setInterval(show, 12000);
			s.timers.push(s.photos);
		})
		.catch(function () {});
}

// lpScreenVisuals draws bars to the music and lets the cover pulse with the
// bass. The sound has to run through Web Audio for that, like with the
// equalizer; where it can't (iPhone, casting), the screen has no bars.
function lpScreenVisuals() {
	var s = lp.screen, canvas = s.box.querySelector('canvas');
	if (lpStore('lp-screen-bars') === '0' || lpEqIOS || lp.cast || lpAirPlaying() || !lpEqCan()) { canvas.remove(); return; }
	try {
		var ctx = lpEqGraph();
		ctx.resume().catch(function () {});
		s.tap = ctx.createAnalyser();
		s.tap.fftSize = 2048;
		s.tap.smoothingTimeConstant = 0.82;
		lpEqNodes[lpEqNodes.length - 1].connect(s.tap);
		lpEqWire(lp.el);
	} catch (e) { canvas.remove(); return; }
	lpBars(canvas, s.tap, s.box.querySelector('.ps-cover'), function () { return lp && lp.screen === s; });
}
`

// partyBarsJS draws the bars, on the party screen and on the TV.
const partyBarsJS = `
// lpBars draws the sound of the analyser tap on the canvas, and the cover
// pulses with the bass, for as long as alive() says so.
function lpBars(canvas, tap, cover, alive) {
	var data = new Uint8Array(tap.frequencyBinCount), g = canvas.getContext('2d');
	var calm = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches, bars = 56;
	var draw = function () {
		if (!alive()) { return; }
		requestAnimationFrame(draw);
		var w = canvas.clientWidth, h = canvas.clientHeight;
		if (!w) { return; }
		if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
		tap.getByteFrequencyData(data);
		g.clearRect(0, 0, w, h);
		var grad = g.createLinearGradient(0, h, 0, 0);
		grad.addColorStop(0, 'rgba(59,125,221,.9)'); grad.addColorStop(0.6, 'rgba(214,51,132,.8)'); grad.addColorStop(1, 'rgba(255,193,7,.8)');
		g.fillStyle = grad;
		// Each bar is a slice of the octaves from 40 Hz to 14 kHz.
		var hz = tap.context.sampleRate / tap.fftSize, step = w / bars, bass = 0;
		for (var i = 0; i < bars; i++) {
			var a = Math.floor(40 * Math.pow(350, i / bars) / hz), b = Math.max(a + 1, Math.floor(40 * Math.pow(350, (i + 1) / bars) / hz)), max = 0;
			for (var k = a; k < b; k++) { max = Math.max(max, data[k]); }
			if (i < 10) { bass += max / 2550; }
			var tall = Math.pow(max / 255, 1.6) * h;
			g.fillRect(i * step + step * 0.15, h - tall, step * 0.7, tall);
		}
		if (!calm && cover) { cover.style.transform = 'scale(' + (1 + Math.pow(bass, 3) * 0.05).toFixed(4) + ')'; }
	};
	draw();
}
`
