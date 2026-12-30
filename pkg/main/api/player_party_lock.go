package api

// playerPartyLockJS is the player's lock (a PIN against curious guests at
// the computer) and the evening's songs, to be kept as a playlist.
const playerPartyLockJS = `
// ---- Lock ----
// lpPin locks the player: it can't be paused, skipped, closed or replaced
// until the PIN is typed in; songs can still be queued. It guards against
// guests at this screen, not against somebody who reloads the page.
var lpPin = '';

// lpLocked says whether the lock forbids it, and then asks for the PIN.
function lpLocked() {
	if (!lpPin || !lp) { return false; }
	lpLockAsk();
	return true;
}

// lpLockAsk is the dialog that sets the PIN or, when locked, opens the lock.
function lpLockAsk() {
	if (document.getElementById('lpLockBox')) { return; }
	var locked = !!lpPin, wrap = document.createElement('div');
	wrap.id = 'lpLockBox';
	wrap.className = 'position-fixed top-0 start-0 w-100 h-100 d-flex align-items-center justify-content-center';
	wrap.style.zIndex = 2100; wrap.style.background = 'rgba(0,0,0,.55)';
	wrap.innerHTML = '<form class="card shadow-lg bg-white text-dark border border-2" role="dialog" aria-modal="true" aria-labelledby="lpLockTitle" style="width:min(22rem,92vw)">' +
		'<div class="card-body"><h6 class="text-dark" id="lpLockTitle"><i class="fa-solid fa-lock me-2"></i>' + (locked ? _t('The player is locked') : _t('Lock the player')) + '</h6>' +
		(locked ? '' : '<p class="small text-muted mb-2">' + _t('Without the PIN nobody can pause, skip or close the player here; songs can still be queued. Reloading the page ends the lock and the music.') + '</p>') +
		'<label class="form-label small" for="lpLockPin">' + _t('PIN') + '</label>' +
		'<input type="password" class="form-control mb-1" id="lpLockPin" inputmode="numeric" autocomplete="off" minlength="4" maxlength="12" required>' +
		'<div class="small text-danger mb-2" role="alert"></div>' +
		'<div class="text-end"><button type="button" class="btn btn-sm btn-secondary me-2">' + _t('Cancel') + '</button>' +
		'<button type="submit" class="btn btn-sm btn-primary">' + (locked ? _t('Unlock') : _t('Lock')) + '</button></div></div></form>';
	var pin = wrap.querySelector('input'), close = function () { document.removeEventListener('keydown', key, true); wrap.remove(); };
	var key = function (e) { if (e.key === 'Escape') { e.preventDefault(); e.stopImmediatePropagation(); close(); } };
	document.addEventListener('keydown', key, true);
	wrap.addEventListener('click', function (e) { if (e.target === wrap) { close(); } });
	wrap.querySelector('[type=button]').addEventListener('click', close);
	wrap.querySelector('form').addEventListener('submit', function (e) {
		e.preventDefault();
		if (locked && pin.value !== lpPin) {
			wrap.querySelector('[role=alert]').textContent = _t('Wrong PIN');
			pin.value = ''; pin.focus();
			return;
		}
		lpPin = locked ? '' : pin.value;
		close();
		lpLockShow();
	});
	// In full screen only the full-screen element is shown.
	(document.fullscreenElement || document.body).appendChild(wrap);
	// A dialog of the page keeps the focus in itself: let go of it.
	pin.focus();
}

// lpLockShow: the party button shows the lock; its box is closed with it.
function lpLockShow() {
	var b = lp && lpQ('.lp-partybtn i');
	if (!b) { return; }
	b.className = 'fa-solid ' + (lpPin ? 'fa-lock' : 'fa-champagne-glasses');
	if (lpPin && lp.fxParty) { lpFx(false); }
}

window.addEventListener('beforeunload', function (e) { if (lpPin && lp) { e.preventDefault(); } });

// ---- The evening's songs ----
// lpEvening are the songs played in this browser tab in the last 18 hours,
// oldest first ({entry, id, at}).
function lpEvening() {
	var list = [];
	try { list = JSON.parse(sessionStorage.getItem('lp-evening') || '[]'); } catch (e) { /* none */ }
	return list.filter(function (x) { return Date.now() - x.at < 18 * 3600000; });
}

// lpEveningTick notes a song once it has played for half a minute (a short
// one for half its length).
function lpEveningTick() {
	if (!lp.music || lp.noted === lp.loadNo || lpItem().kind !== 'track' || !lp.info || !lp.info.meta || !lp.info.meta.entryId) { return; }
	if (lpPosition() < Math.min(30, (lp.info.duration || 0) / 2)) { return; }
	lp.noted = lp.loadNo;
	var it = lpItem(), list = lpEvening();
	if (list.some(function (x) { return x.id === +it.id; })) { return; }
	list.push({ entry: lp.info.meta.entryId, id: +it.id, at: Date.now() });
	try { sessionStorage.setItem('lp-evening', JSON.stringify(list.slice(-1000))); } catch (e) { /* full or blocked */ }
	lpEveningShow();
}

function lpEveningShow() {
	var b = lp && lpQ('#lpEveningBtn'), n = lpEvening().length;
	if (b) { b.disabled = !n; b.lastChild.textContent = _tf('Save the played songs as a playlist (%d)', n); }
}

function lpEveningSave() {
	var list = lpEvening();
	var name = prompt(_t('Name of the new playlist:'), _t('Party') + ' ' + new Date(list[0].at).toLocaleDateString());
	if (!name || !name.trim()) { return; }
	var post = function (url, values) {
		values.csrf_token = lpCsrf();
		return fetch(url, { method: 'POST', credentials: 'same-origin', body: new URLSearchParams(values), headers: { 'X-CSRF-Token': lpCsrf() } })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); });
	};
	post('/library/playlists/save', { name: name.trim(), shared: '0' })
		.then(function (p) {
			return post('/library/playlists/add', { id: p.id, items: JSON.stringify(list.map(function (x) { return { kind: 'track', entry: x.entry, item: x.id }; })) });
		})
		.then(function (d) { libNotify('success', d.added === 1 ? _tf('1 item added to "%s"', name.trim()) : _tf('%d items added to "%s"', d.added, name.trim())); })
		.catch(function (e) { libNotify('error', _t('Not added: ') + e.message); });
}
`
