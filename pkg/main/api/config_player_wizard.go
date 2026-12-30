package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The wizards of player_video_profiles and player_audio_bitrates (General →
// Library and Player): a dialog that builds the entries from resolutions
// and quality levels, or from bitrate presets, and replaces the field's
// rows. Only the browser is involved; the form is saved as usual.

// playerWizardButton is the wizard button under the two player fields, nil
// for every other field.
func playerWizardButton(name string) gomponents.Node {
	var kind string

	switch name {
	case "PlayerVideoProfiles":
		kind = "video"
	case "PlayerAudioBitrates":
		kind = "audio"
	default:
		return nil
	}

	return gomponents.Group{
		html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-outline-primary ms-2"),
			gomponents.Attr(
				"onclick",
				logger.JoinStrings("gmdPlayerWizard('", kind, "', this.parentElement)"),
			),
			html.I(html.Class("fa-solid fa-wand-magic-sparkles me-1")),
			gomponents.Text("Wizard…"),
		),
		html.Script(gomponents.Raw(playerWizardJS)),
	}
}

const playerWizardJS = `
(function () {
	if (window.gmdPlayerWizard) { return; }

	// H.264 bitrates per height: low, good, very good (video kbit/s, audio kbit/s).
	var video = [
		{ h: 4320, label: '8K', lv: [[50000, 320], [80000, 320], [100000, 320]] },
		{ h: 2160, label: '4K', lv: [[16000, 256], [25000, 256], [40000, 320]] },
		{ h: 1440, label: '1440p', lv: [[9000, 192], [12000, 192], [16000, 192]] },
		{ h: 1080, label: '1080p', lv: [[6000, 192], [10000, 192], [20000, 192]] },
		{ h: 720, label: '720p', lv: [[2000, 128], [3000, 160], [5000, 160]] },
		{ h: 480, label: '480p', lv: [[1000, 128], [1500, 128], [2000, 128]] },
		{ h: 360, label: '360p', lv: [[500, 96], [700, 96], [1000, 96]] }
	];
	var levels = ['Low', 'Good', 'Very good'];
	var audio = [
		[320, 'MP3 at its best, near CD; music on a good connection'],
		[256, 'music, hardly distinguishable from 320'],
		[192, 'music on mobile data'],
		[160, 'music, slow connection'],
		[128, 'music on a weak connection; audiobooks in high quality'],
		[96, 'audiobooks, podcasts'],
		[64, 'audiobooks on mobile data'],
		[48, 'speech on a weak connection'],
		[32, 'speech, saves the most data']
	];
	var presets = {
		'Music': [320, 256, 192, 128],
		'Audiobooks': [128, 96, 64, 32],
		'Music and audiobooks': [320, 192, 128, 64, 32],
		'Mobile data': [128, 96, 64]
	};

	function esc(s) { return String(s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
	function mbps(k) { return (k / 1000).toString(); }

	function modal() {
		var el = document.getElementById('gmdPlayerWizard');
		if (el) { return el; }
		el = document.createElement('div');
		el.className = 'modal fade';
		el.id = 'gmdPlayerWizard';
		el.tabIndex = -1;
		el.innerHTML = '<div class="modal-dialog modal-lg modal-dialog-scrollable"><div class="modal-content">' +
			'<div class="modal-header py-2"><h5 class="modal-title"></h5><button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button></div>' +
			'<div class="modal-body"></div>' +
			'<div class="modal-footer py-2"><span class="small text-muted me-auto">Replaces the entries of the field; save the configuration to keep them.</span>' +
			'<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Cancel</button>' +
			'<button type="button" class="btn btn-primary" id="gmdPwApply"><i class="fa-solid fa-check me-1"></i>Use these entries</button></div>' +
			'</div></div>';
		document.body.appendChild(el);
		return el;
	}

	// The current values of the field's rows.
	function current(box) {
		return Array.prototype.map.call(box.querySelectorAll('input[name]:not([type=hidden])'), function (i) { return i.value.trim(); })
			.filter(function (v) { return v !== ''; });
	}

	// Replace the field's rows by values (with its own Add Item button).
	function replace(box, values) {
		box.querySelectorAll('input[name]:not([type=hidden])').forEach(function (i) { if (i.parentElement !== box) { i.parentElement.remove(); } });
		var add = Array.prototype.find.call(box.querySelectorAll('button[data-row-html]'), function () { return true; });
		values.forEach(function (v) {
			add.click();
			var row = add.previousElementSibling, input = row && row.querySelector('input');
			if (input) { input.value = v; input.dispatchEvent(new Event('input', { bubbles: true })); input.dispatchEvent(new Event('change', { bubbles: true })); }
		});
	}

	function videoEntries(body, names) {
		var max = parseFloat(body.querySelector('#gmdPwMax').value) || 0, out = [];
		video.forEach(function (r) {
			r.lv.forEach(function (l, i) {
				if (!body.querySelector('#gmdPw' + r.h + '_' + i).checked) { return; }
				if (max > 0 && (l[0] + l[1]) * 1.2 / 1000 > max) { return; }
				var name = names[r.h + '|' + l[0]] || (r.label + ' ' + mbps(l[0]) + ' Mbps');
				out.push(name + '|' + r.h + '|' + l[0] + '|' + l[1]);
			});
		});
		body.querySelectorAll('[data-pw-keep]').forEach(function (c) { if (c.checked) { out.push(c.getAttribute('data-pw-keep')); } });
		// Best first: by height, then bitrate.
		return out.sort(function (x, y) {
			var a = x.split('|'), b = y.split('|');
			return (Number(b[1]) - Number(a[1])) || (Number(b[2]) - Number(a[2]));
		});
	}

	function openVideo(el, box) {
		// Existing names are kept for the same height and bitrate: accounts
		// store the name of the quality they chose.
		var names = {}, have = {}, known = {}, keep = [];
		video.forEach(function (r) { r.lv.forEach(function (l) { known[r.h + '|' + l[0]] = true; }); });
		current(box).forEach(function (v) {
			var p = v.split('|').map(function (x) { return x.trim(); });
			if (p.length !== 4) { return; }
			names[p[1] + '|' + p[2]] = p[0];
			have[p[1]] = true;
			if (!known[p[1] + '|' + p[2]]) { keep.push(p.join('|')); }
		});
		var none = Object.keys(have).length === 0;
		var rows = video.map(function (r) {
			return '<tr><th>' + r.label + ' <span class="text-muted small">(' + r.h + ')</span></th>' + r.lv.map(function (l, i) {
				var on = none ? (i === 1 && r.h !== 4320) || (i === 2 && (r.h === 2160 || r.h === 1080)) : !!names[r.h + '|' + l[0]] || (have[r.h] && i === 1);
				return '<td><div class="form-check"><input class="form-check-input" type="checkbox" id="gmdPw' + r.h + '_' + i + '"' + (on ? ' checked' : '') + '>' +
					'<label class="form-check-label small" for="gmdPw' + r.h + '_' + i + '">' + mbps(l[0]) + ' Mbit/s<br><span class="text-muted">audio ' + l[1] + '</span></label></div></td>';
			}).join('') + '</tr>';
		}).join('');
		var body = el.querySelector('.modal-body');
		body.innerHTML = '<p class="small">Pick the qualities the player offers when a video has to be converted (or a smaller bitrate is wanted). ' +
			'The height is a maximum: smaller videos keep their size. Bitrates are for H.264, the player\'s codec.</p>' +
			'<table class="table table-sm align-middle"><thead><tr><th></th>' + levels.map(function (l) { return '<th>' + l + '</th>'; }).join('') + '</tr></thead><tbody>' + rows + '</tbody></table>' +
			'<div class="row g-2 align-items-end mb-3"><div class="col-sm-5"><label class="form-label small fw-semibold" for="gmdPwMax">Fastest connection to the server (Mbit/s, optional)</label>' +
			'<input class="form-control form-control-sm" type="number" min="0" step="any" id="gmdPwMax" placeholder="e.g. 50"></div>' +
			'<div class="col-sm-7 small text-muted">Leaves out qualities that need more: a stream needs about video + audio bitrate plus 20 %. ' +
			'Converting 4K in real time needs player_hw_accel; 8K mostly only helps upscaling for an 8K TV.</div></div>' +
			(keep.length ? '<div class="mb-3"><div class="small fw-semibold">Your other entries</div><div class="small text-muted mb-1">Not one of the levels above; keep them, accounts may have chosen them.</div>' +
				keep.map(function (k, i) {
					var p = k.split('|');
					return '<div class="form-check form-check-inline"><input class="form-check-input" type="checkbox" checked id="gmdPwK' + i + '" data-pw-keep="' + esc(k) + '">' +
						'<label class="form-check-label small" for="gmdPwK' + i + '">' + esc(p[0]) + ' <span class="text-muted">(' + p[1] + ', ' + mbps(Number(p[2])) + ' Mbit/s)</span></label></div>';
				}).join('') + '</div>' : '') +
			'<label class="form-label small fw-semibold">Entries (name|height|video kbit/s|audio kbit/s)</label><pre class="border rounded p-2 small mb-0" id="gmdPwOut"></pre>';
		function update() { var e = videoEntries(body, names); body.querySelector('#gmdPwOut').textContent = e.join('\n') || '(none)'; return e; }
		body.oninput = update;
		body.onchange = update;
		update();
		return function () { return update(); };
	}

	function openAudio(el, box) {
		var have = current(box).map(Number);
		var body = el.querySelector('.modal-body');
		body.innerHTML = '<p class="small">Pick the bitrates the player offers for music and audiobooks. They convert to MP3 (at most 320 kbit/s) and are offered up to the file\'s own bitrate.</p>' +
			'<div class="mb-2">' + Object.keys(presets).map(function (p) { return '<button type="button" class="btn btn-sm btn-outline-secondary me-1 mb-1" data-preset="' + esc(p) + '">' + esc(p) + '</button>'; }).join('') + '</div>' +
			audio.map(function (a) {
				return '<div class="form-check"><input class="form-check-input" type="checkbox" id="gmdPwA' + a[0] + '" value="' + a[0] + '"' + (have.indexOf(a[0]) >= 0 ? ' checked' : '') + '>' +
					'<label class="form-check-label" for="gmdPwA' + a[0] + '"><b>' + a[0] + ' kbit/s</b> <span class="small text-muted">' + esc(a[1]) + '</span></label></div>';
			}).join('') +
			'<div class="alert alert-info small mt-3 mb-0"><b>FLAC and other lossless files:</b> "Original" plays them lossless: FLAC as it is, ' +
			'ALAC, APE, WavPack, AIFF, WAV and DSD converted to FLAC (DSD at 88.2 kHz). A FLAC file has about 700-1500 kbit/s (hi-res more), so every bitrate here ' +
			'is offered for it as a smaller choice for slow connections.</div>';
		body.onclick = function (e) {
			var b = e.target.closest('[data-preset]');
			if (!b) { return; }
			var want = presets[b.getAttribute('data-preset')];
			body.querySelectorAll('input[type=checkbox]').forEach(function (c) { c.checked = want.indexOf(Number(c.value)) >= 0; });
		};
		body.oninput = null;
		body.onchange = null;
		return function () {
			return Array.prototype.filter.call(body.querySelectorAll('input[type=checkbox]'), function (c) { return c.checked; }).map(function (c) { return c.value; });
		};
	}

	window.gmdPlayerWizard = function (kind, box) {
		var el = modal();
		el.querySelector('.modal-title').textContent = kind === 'video' ? 'Player video qualities' : 'Player audio bitrates';
		var entries = kind === 'video' ? openVideo(el, box) : openAudio(el, box);
		el.querySelector('#gmdPwApply').onclick = function () {
			var values = entries();
			if (values.length === 0) { return; }
			replace(box, values);
			bootstrap.Modal.getOrCreateInstance(el).hide();
			if (typeof showToaster === 'function') { showToaster('success', values.length + ' entries set - save the configuration to keep them'); }
		};
		bootstrap.Modal.getOrCreateInstance(el).show();
	};
})();
`
