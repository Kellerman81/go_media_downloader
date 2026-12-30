package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openaiimage"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// The photo editor (accounts with the photoedit right): crop, resize and red-eye in the browser, an
// edit by prompt through an OpenAI-compatible images API (ai_image_url).
// The result is saved as a new picture next to the original, like the
// filters' "Save as a new picture".

// maxAIPicture caps a picture sent for an AI edit (OpenAI takes 50 MB).
const maxAIPicture = 50 << 20

// maxAIPrompt caps the prompt (OpenAI takes 32000 characters for
// gpt-image-1, 1000 for dall-e-2).
const maxAIPrompt = 4000

var aiImage struct {
	sync.Mutex
	url, key string
	p        *openaiimage.Provider
}

// aiImageProvider is the client of the configured images API (nil: none).
func aiImageProvider() *openaiimage.Provider {
	g := config.GetSettingsGeneral()
	if g == nil || strings.TrimSpace(g.AIImageURL) == "" {
		return nil
	}

	aiImage.Lock()
	defer aiImage.Unlock()

	u := strings.TrimRight(strings.TrimSpace(g.AIImageURL), "/")
	if aiImage.p == nil || aiImage.url != u || aiImage.key != g.AIImageKey {
		aiImage.url, aiImage.key = u, g.AIImageKey
		aiImage.p = openaiimage.NewProvider(u, g.AIImageKey, "go_media_downloader")
	}

	return aiImage.p
}

// aiImageCheck asks an OpenAI-compatible images API for its models
// (GET <url>/models), which needs the key where the service has one.
func aiImageCheck(ctx context.Context, rawURL, key string) (bool, string) {
	var headers map[string]string

	if key != "" {
		headers = map[string]string{"Authorization": logger.JoinStrings("Bearer ", key)}
	}

	return wizardHTTPCheck(
		ctx,
		logger.JoinStrings(strings.TrimRight(strings.TrimSpace(rawURL), "/"), "/models"),
		headers,
		func(body []byte) (bool, string) {
			if strings.Contains(string(body), `"data"`) {
				return true, "OK"
			}

			return false, "answers, but not like an OpenAI-compatible API"
		},
	)
}

// aiImageHost is the host pictures go to for AI edits ("" none).
func aiImageHost() string {
	g := config.GetSettingsGeneral()
	if g == nil || strings.TrimSpace(g.AIImageURL) == "" {
		return ""
	}

	if u, err := url.Parse(strings.TrimSpace(g.AIImageURL)); err == nil && u.Host != "" {
		return u.Host
	}

	return g.AIImageURL
}

// HandlePhotoEditAI edits a picture by a prompt (POST /photos/edit/:id/ai:
// file, prompt) and answers with the edited picture.
func HandlePhotoEditAI(c *gin.Context) {
	if editPhotoOf(c) == nil {
		return
	}

	prov := aiImageProvider()
	if prov == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("AI editing isn't set up (ai_image_url).")})

		return
	}

	prompt := strings.TrimSpace(c.PostForm("prompt"))
	if prompt == "" || utf8.RuneCountInString(prompt) > maxAIPrompt {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Describe the change (up to 4000 characters).")},
		)

		return
	}

	f, _, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("No picture sent.")})

		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxAIPicture+1))
	if err != nil || len(data) > maxAIPicture {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("The picture is too big for an AI edit (50 MB).")},
		)

		return
	}

	mime := http.DetectContentType(data)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Send a JPEG, PNG or WebP picture.")})

		return
	}

	model := strings.TrimSpace(config.GetSettingsGeneral().AIImageModel)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	start := time.Now()

	out, err := prov.Edit(ctx, data, mime, prompt, model)
	if err != nil {
		logger.Logtype("error", 0).Err(err).Str("model", model).Msg("Photo editor: AI edit failed")
		c.JSON(
			http.StatusBadGateway,
			gin.H{"error": logger.JoinStrings(t("The AI edit failed: "), err.Error())},
		)

		return
	}

	logger.Logtype("info", 0).Str("model", model).Int("bytes", len(out)).
		Str("took", time.Since(start).Round(time.Second).String()).Msg("Photo editor: AI edit")
	c.Data(http.StatusOK, http.DetectContentType(out), out)
}

const photoEditorCSS = `
body.pe-open #toastContainer { top: 3rem !important; }
.ph-editor { position: fixed; inset: 0; z-index: 2052; background: #111; color: #eee; display: flex; flex-direction: column; }
.ph-editor .pe-bar { display: flex; flex-wrap: wrap; gap: .25rem; align-items: center; padding: .5rem; background: #1c1c1c; border-bottom: 1px solid #333; }
.ph-editor .pe-bar .btn { color: #eee; border-color: #444; }
.ph-editor .pe-bar .btn.active { background: #0d6efd; border-color: #0d6efd; }
.ph-editor .pe-body { flex: 1; display: flex; min-height: 0; }
.ph-editor .pe-side { width: 17rem; padding: .75rem; background: #1a1a1a; border-right: 1px solid #333; overflow: auto; }
.ph-editor .pe-side:empty { display: none; }
.ph-editor .pe-side .form-control, .ph-editor .pe-side .form-select { background: #222; color: #eee; border-color: #444; }
.ph-editor .pe-stage { flex: 1; position: relative; display: flex; align-items: center; justify-content: center; overflow: hidden; padding: 1rem; }
.ph-editor canvas { max-width: 100%; max-height: 100%; touch-action: none; background: repeating-conic-gradient(#333 0 25%, #2a2a2a 0 50%) 0 0 / 20px 20px; }
.ph-editor .pe-crop { position: absolute; border: 2px dashed #fff; box-shadow: 0 0 0 9999px rgba(0,0,0,.55); pointer-events: none; }
.ph-editor .pe-size { font-size: .8rem; color: #aaa; margin-left: auto; }
.ph-editor .pe-busy { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; background: rgba(0,0,0,.5); font-size: 1.1rem; }
.ph-editor.pe-eye canvas { cursor: crosshair; }
.ph-editor.pe-cropping canvas { cursor: crosshair; }
@media (max-width: 700px) { .ph-editor .pe-body { flex-direction: column; } .ph-editor .pe-side { width: auto; border-right: 0; border-bottom: 1px solid #333; } }
`

// photoEditorJS needs phBase, phCsrf, phNotify, ph (the viewer) and phAI
// (the images API's host, "" without).
const photoEditorJS = `
var pe = null;

function peEsc(s) { return String(s).replace(/[&<>"']/g, function (c) { return '&#' + c.charCodeAt(0) + ';'; }); }

function peCopy(src) {
	var c = document.createElement('canvas');
	c.width = src.width; c.height = src.height;
	c.getContext('2d').drawImage(src, 0, 0);
	return c;
}

// peOpen starts the editor with the shown picture (its original, turned
// like the viewer shows it).
function peOpen() {
	var t = ph.tiles[ph.i];
	if (!t || pe) { return; }
	var root = document.createElement('div');
	root.className = 'ph-editor';
	root.innerHTML = '<div class="pe-bar">' +
		'<button type="button" class="btn btn-sm btn-outline-light" data-tool="crop"><i class="fa-solid fa-crop-simple me-1"></i>' + _t('Crop') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-light" data-tool="resize"><i class="fa-solid fa-up-right-and-down-left-from-center me-1"></i>' + _t('Resize') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-light" data-tool="eye"><i class="fa-solid fa-eye me-1"></i>' + _t('Red eyes') + '</button>' +
		(window.phAI ? '<button type="button" class="btn btn-sm btn-outline-light" data-tool="ai"><i class="fa-solid fa-wand-magic-sparkles me-1"></i>' + _t('AI edit') + '</button>' : '') +
		'<span class="mx-2"></span>' +
		'<button type="button" class="btn btn-sm btn-outline-light pe-undo" title="' + _t('Undo (Ctrl+Z)') + '" disabled><i class="fa-solid fa-rotate-left"></i></button>' +
		'<button type="button" class="btn btn-sm btn-outline-light pe-redo" title="' + _t('Redo (Ctrl+Y)') + '" disabled><i class="fa-solid fa-rotate-right"></i></button>' +
		'<span class="pe-size"></span>' +
		'<button type="button" class="btn btn-sm btn-primary pe-save ms-2" disabled><i class="fa-solid fa-floppy-disk me-1"></i>' + _t('Save as a new picture') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-light pe-close" title="' + _t('Close (Esc)') + '"><i class="fa-solid fa-xmark"></i></button>' +
		'</div><div class="pe-body"><div class="pe-side"></div><div class="pe-stage"><canvas></canvas><div class="pe-crop d-none"></div>' +
		'<div class="pe-busy"><span><span class="spinner-border spinner-border-sm me-2"></span>' + _t('Loading…') + '</span></div></div></div>';
	document.body.appendChild(root);
	document.body.classList.add('pe-open');
	pe = { id: t.dataset.id, root: root, canvas: root.querySelector('canvas'), undo: [], redo: [], tool: '', saved: true };
	root.querySelector('.pe-close').addEventListener('click', peClose);
	root.querySelector('.pe-undo').addEventListener('click', function () { peHistory(pe.undo, pe.redo); });
	root.querySelector('.pe-redo').addEventListener('click', function () { peHistory(pe.redo, pe.undo); });
	root.querySelector('.pe-save').addEventListener('click', peSave);
	root.querySelectorAll('[data-tool]').forEach(function (b) { b.addEventListener('click', function () { peTool(pe.tool === b.dataset.tool ? '' : b.dataset.tool); }); });
	peStage();
	window.addEventListener('keydown', peKey, true);
	var src = new Image();
	src.onload = function () {
		if (!pe) { return; }
		var rot = (ph.rotations.get(pe.id) || 0) * 90, rad = rot * Math.PI / 180;
		var w = src.naturalWidth, h = src.naturalHeight, side = rot % 180 !== 0;
		pe.canvas.width = side ? h : w;
		pe.canvas.height = side ? w : h;
		var ctx = pe.canvas.getContext('2d');
		ctx.translate(pe.canvas.width / 2, pe.canvas.height / 2);
		ctx.rotate(rad);
		ctx.drawImage(src, -w / 2, -h / 2);
		peBusy('');
		peUpdate();
	};
	// A format the browser can't show (HEIC, RAW): the viewer's picture.
	src.onerror = function () {
		src.onerror = function () { phNotify('error', _t('The picture could not be loaded.')); peClose(); };
		src.src = t.getAttribute('href');
	};
	src.src = phBase + '/original/' + pe.id + '?edit=1';
}

function peClose() {
	if (!pe) { return; }
	if (!pe.saved && !confirm(_t('Close the editor without saving the changes?'))) { return; }
	window.removeEventListener('keydown', peKey, true);
	pe.root.remove();
	document.body.classList.remove('pe-open');
	pe = null;
}

function peKey(e) {
	if (!pe) { return; }
	var typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName);
	if (e.key === 'Escape') { e.stopPropagation(); e.preventDefault(); if (pe.tool) { peTool(''); } else { peClose(); } return; }
	if (typing) { e.stopPropagation(); return; }
	if ((e.ctrlKey || e.metaKey) && (e.key === 'z' || e.key === 'Z')) { e.preventDefault(); if (e.shiftKey) { peHistory(pe.redo, pe.undo); } else { peHistory(pe.undo, pe.redo); } }
	else if ((e.ctrlKey || e.metaKey) && (e.key === 'y' || e.key === 'Y')) { e.preventDefault(); peHistory(pe.redo, pe.undo); }
	// The viewer's keys (arrows, F, I, ...) stay off while editing.
	e.stopPropagation();
}

function peBusy(text) {
	var b = pe.root.querySelector('.pe-busy');
	b.classList.toggle('d-none', !text);
	if (text) { b.querySelector('span span').nextSibling.textContent = text; }
	if (text) { pe.root.querySelectorAll('.pe-bar .btn:not(.pe-close), .pe-side .btn').forEach(function (x) { x.disabled = true; }); }
	else { pe.root.querySelectorAll('.pe-bar .btn, .pe-side .btn').forEach(function (x) { x.disabled = false; }); peUpdate(); }
}

// peChange keeps the picture before a change for undo.
function peChange(next) {
	pe.undo.push(peCopy(pe.canvas));
	if (pe.undo.length > 20) { pe.undo.shift(); }
	pe.redo = [];
	pe.canvas.width = next.width; pe.canvas.height = next.height;
	pe.canvas.getContext('2d').drawImage(next, 0, 0);
	pe.saved = false;
	peUpdate();
}

function peHistory(from, to) {
	if (!from.length) { return; }
	to.push(peCopy(pe.canvas));
	var c = from.pop();
	pe.canvas.width = c.width; pe.canvas.height = c.height;
	pe.canvas.getContext('2d').drawImage(c, 0, 0);
	pe.saved = false;
	peUpdate();
	if (pe.tool) { peTool(pe.tool); }
}

function peUpdate() {
	var r = pe.root;
	r.querySelector('.pe-undo').disabled = !pe.undo.length;
	r.querySelector('.pe-redo').disabled = !pe.redo.length;
	r.querySelector('.pe-save').disabled = pe.saved;
	r.querySelector('.pe-size').textContent = pe.canvas.width + ' × ' + pe.canvas.height;
}

// pePoint is a pointer position in picture pixels.
function pePoint(e) {
	var b = pe.canvas.getBoundingClientRect();
	return {
		x: Math.max(0, Math.min(pe.canvas.width, (e.clientX - b.left) * pe.canvas.width / b.width)),
		y: Math.max(0, Math.min(pe.canvas.height, (e.clientY - b.top) * pe.canvas.height / b.height))
	};
}

function peTool(tool) {
	pe.tool = tool;
	pe.crop = null;
	pe.root.querySelector('.pe-crop').classList.add('d-none');
	pe.root.classList.toggle('pe-eye', tool === 'eye');
	pe.root.classList.toggle('pe-cropping', tool === 'crop');
	pe.root.querySelectorAll('[data-tool]').forEach(function (b) { b.classList.toggle('active', b.dataset.tool === tool); });
	var side = pe.root.querySelector('.pe-side');
	side.innerHTML = '';
	if (tool === 'crop') { peCropPanel(side); }
	else if (tool === 'resize') { peResizePanel(side); }
	else if (tool === 'eye') { side.innerHTML = '<p class="small">' + _t('Click on each red eye.') + '</p><label class="form-label small" for="peEyeSize">' + _t('Size') + '</label>' +
		'<input type="range" class="form-range" id="peEyeSize" min="0.3" max="6" step="0.1" value="1.5">'; }
	else if (tool === 'ai') { peAIPanel(side); }
}

function peStage() {
	var canvas = pe.canvas, start = null;
	canvas.addEventListener('pointerdown', function (e) {
		if (pe.tool === 'eye') { peRedEye(pePoint(e)); return; }
		if (pe.tool !== 'crop') { return; }
		start = pePoint(e);
		canvas.setPointerCapture(e.pointerId);
		pe.crop = { x: start.x, y: start.y, w: 0, h: 0 };
		peCropShow();
	});
	canvas.addEventListener('pointermove', function (e) {
		if (!start || pe.tool !== 'crop') { return; }
		var p = pePoint(e), ratio = peCropRatio(), w = p.x - start.x, h = p.y - start.y;
		if (ratio) {
			if (Math.abs(w) / ratio > Math.abs(h)) { h = Math.sign(h || 1) * Math.abs(w) / ratio; } else { w = Math.sign(w || 1) * Math.abs(h) * ratio; }
			// Inside the picture.
			var maxW = w < 0 ? start.x : canvas.width - start.x, maxH = h < 0 ? start.y : canvas.height - start.y;
			var f = Math.min(1, maxW / Math.max(1, Math.abs(w)), maxH / Math.max(1, Math.abs(h)));
			w *= f; h *= f;
		}
		pe.crop = { x: Math.min(start.x, start.x + w), y: Math.min(start.y, start.y + h), w: Math.abs(w), h: Math.abs(h) };
		peCropShow();
	});
	canvas.addEventListener('pointerup', function () { start = null; });
	window.addEventListener('resize', function () { if (pe && pe.crop) { peCropShow(); } });
}

function peCropRatio() {
	var s = pe.root.querySelector('#peRatio');
	if (!s || !s.value) { return 0; }
	if (s.value === 'orig') { return pe.canvas.width / pe.canvas.height; }
	var p = s.value.split(':');
	return +p[0] / +p[1];
}

function peCropShow() {
	var box = pe.root.querySelector('.pe-crop'), c = pe.crop, apply = pe.root.querySelector('.pe-cropok');
	if (apply) { apply.disabled = !c || c.w < 2 || c.h < 2; }
	if (!c) { box.classList.add('d-none'); return; }
	var b = pe.canvas.getBoundingClientRect(), s = pe.root.querySelector('.pe-stage').getBoundingClientRect(), k = b.width / pe.canvas.width;
	box.classList.remove('d-none');
	box.style.left = (b.left - s.left + c.x * k) + 'px';
	box.style.top = (b.top - s.top + c.y * k) + 'px';
	box.style.width = (c.w * k) + 'px';
	box.style.height = (c.h * k) + 'px';
	var info = pe.root.querySelector('.pe-cropinfo');
	if (info) { info.textContent = Math.round(c.w) + ' × ' + Math.round(c.h); }
}

function peCropPanel(side) {
	side.innerHTML = '<p class="small">' + _t('Drag over the picture to choose the part to keep.') + '</p>' +
		'<label class="form-label small" for="peRatio">' + _t('Aspect ratio') + '</label>' +
		'<select class="form-select form-select-sm mb-2" id="peRatio"><option value="">' + _t('Free') + '</option><option value="orig">' + _t('Original') + '</option>' +
		'<option value="1:1">1:1</option><option value="4:3">4:3</option><option value="3:2">3:2</option><option value="16:9">16:9</option><option value="3:4">3:4</option><option value="2:3">2:3</option><option value="9:16">9:16</option></select>' +
		'<div class="small text-secondary mb-2 pe-cropinfo"></div>' +
		'<button type="button" class="btn btn-sm btn-primary pe-cropok" disabled>' + _t('Crop') + '</button>';
	side.querySelector('#peRatio').addEventListener('change', function () { pe.crop = null; peCropShow(); });
	side.querySelector('.pe-cropok').addEventListener('click', function () {
		var c = pe.crop;
		if (!c || c.w < 2 || c.h < 2) { return; }
		var out = document.createElement('canvas');
		out.width = Math.round(c.w); out.height = Math.round(c.h);
		out.getContext('2d').drawImage(pe.canvas, Math.round(c.x), Math.round(c.y), out.width, out.height, 0, 0, out.width, out.height);
		peChange(out);
		peTool('crop');
	});
}

function peResizePanel(side) {
	var w0 = pe.canvas.width, h0 = pe.canvas.height;
	side.innerHTML = '<div class="row g-2 mb-2"><div class="col"><label class="form-label small" for="peW">' + _t('Width') + '</label><input type="number" class="form-control form-control-sm" id="peW" min="1" max="20000" value="' + w0 + '"></div>' +
		'<div class="col"><label class="form-label small" for="peH">' + _t('Height') + '</label><input type="number" class="form-control form-control-sm" id="peH" min="1" max="20000" value="' + h0 + '"></div></div>' +
		'<div class="form-check mb-2"><input class="form-check-input" type="checkbox" id="peKeep" checked><label class="form-check-label small" for="peKeep">' + _t('Keep the aspect ratio') + '</label></div>' +
		'<div class="btn-group btn-group-sm mb-2">' + [25, 50, 75].map(function (p) { return '<button type="button" class="btn btn-outline-light" data-pct="' + p + '">' + p + ' %</button>'; }).join('') + '</div><br>' +
		'<button type="button" class="btn btn-sm btn-primary pe-resizeok">' + _t('Resize') + '</button>';
	var wi = side.querySelector('#peW'), hi = side.querySelector('#peH'), keep = side.querySelector('#peKeep');
	wi.addEventListener('input', function () { if (keep.checked) { hi.value = Math.max(1, Math.round(wi.value * h0 / w0)); } });
	hi.addEventListener('input', function () { if (keep.checked) { wi.value = Math.max(1, Math.round(hi.value * w0 / h0)); } });
	side.querySelectorAll('[data-pct]').forEach(function (b) { b.addEventListener('click', function () { wi.value = Math.max(1, Math.round(w0 * b.dataset.pct / 100)); hi.value = Math.max(1, Math.round(h0 * b.dataset.pct / 100)); }); });
	side.querySelector('.pe-resizeok').addEventListener('click', function () {
		var w = Math.round(+wi.value), h = Math.round(+hi.value);
		if (!(w >= 1 && h >= 1 && w <= 20000 && h <= 20000)) { phNotify('error', _t('Width and height must be 1 to 20000 pixels.')); return; }
		peChange(peScale(pe.canvas, w, h));
		peTool('resize');
	});
}

// peScale shrinks in halves first: one big step loses detail.
function peScale(src, w, h) {
	var cur = src;
	while (cur.width / 2 >= w && cur.height / 2 >= h) {
		var half = document.createElement('canvas');
		half.width = Math.round(cur.width / 2); half.height = Math.round(cur.height / 2);
		var hc = half.getContext('2d');
		hc.imageSmoothingQuality = 'high';
		hc.drawImage(cur, 0, 0, half.width, half.height);
		cur = half;
	}
	var out = document.createElement('canvas');
	out.width = w; out.height = h;
	var ctx = out.getContext('2d');
	ctx.imageSmoothingQuality = 'high';
	ctx.drawImage(cur, 0, 0, w, h);
	return out;
}

// peRedEye takes the red out of the pixels around p that are much redder
// than green and blue.
function peRedEye(p) {
	var size = +(pe.root.querySelector('#peEyeSize') || { value: 1.5 }).value;
	var r = Math.max(3, Math.round(Math.min(pe.canvas.width, pe.canvas.height) * size / 100));
	var x0 = Math.max(0, Math.round(p.x - r)), y0 = Math.max(0, Math.round(p.y - r));
	var w = Math.min(pe.canvas.width, Math.round(p.x + r)) - x0, h = Math.min(pe.canvas.height, Math.round(p.y + r)) - y0;
	if (w < 1 || h < 1) { return; }
	var out = peCopy(pe.canvas), ctx = out.getContext('2d'), img = ctx.getImageData(x0, y0, w, h), d = img.data, changed = 0;
	for (var y = 0; y < h; y++) {
		for (var x = 0; x < w; x++) {
			var dx = x0 + x - p.x, dy = y0 + y - p.y;
			if (dx * dx + dy * dy > r * r) { continue; }
			var i = (y * w + x) * 4, red = d[i], gb = (d[i + 1] + d[i + 2]) / 2;
			if (red > 50 && red > gb * 1.6) { d[i] = Math.round(gb); changed++; }
		}
	}
	if (!changed) { phNotify('info', _t('No red eye found there: click on the middle of the eye or make the size bigger.')); return; }
	ctx.putImageData(img, x0, y0);
	peChange(out);
}

function peAIPanel(side) {
	side.innerHTML = '<label class="form-label small" for="pePrompt">' + _t('Describe the change') + '</label>' +
		'<textarea class="form-control form-control-sm mb-2" id="pePrompt" rows="5" maxlength="4000" placeholder="' + _t('e.g. remove the person on the left') + '"></textarea>' +
		'<button type="button" class="btn btn-sm btn-primary pe-airun"><i class="fa-solid fa-wand-magic-sparkles me-1"></i>' + _t('Edit') + '</button>' +
		'<p class="small text-secondary mt-2">' + peEsc(_tf('The picture is sent to %s. An edit can take a minute; the result may have another size.', window.phAI)) + '</p>';
	side.querySelector('.pe-airun').addEventListener('click', function () {
		var prompt = side.querySelector('#pePrompt').value.trim();
		if (!prompt) { side.querySelector('#pePrompt').focus(); return; }
		peBusy(_t('The AI is editing the picture…'));
		pe.canvas.toBlob(function (blob) {
			var fd = new FormData();
			fd.append('file', blob, 'picture.jpg');
			fd.append('prompt', prompt);
			fetch(phBase + '/edit/' + pe.id + '/ai', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': window.phCsrf }, body: fd })
				.then(function (r) {
					if (!r.ok) { return r.json().catch(function () { return {}; }).then(function (j) { throw new Error(j.error || ('HTTP ' + r.status)); }); }
					return r.blob();
				})
				.then(function (b) { return createImageBitmap(b); })
				.then(function (bmp) {
					if (!pe) { return; }
					var c = document.createElement('canvas');
					c.width = bmp.width; c.height = bmp.height;
					c.getContext('2d').drawImage(bmp, 0, 0);
					peChange(c);
				})
				.catch(function (e) { phNotify('error', e.message); })
				.then(function () { if (pe) { peBusy(''); } });
		}, 'image/jpeg', 0.95);
	});
}

function peSave() {
	var btn = pe.root.querySelector('.pe-save'), id = pe.id;
	btn.disabled = true;
	pe.canvas.toBlob(function (blob) {
		var fd = new FormData();
		fd.append('file', blob, 'edited.jpg');
		fetch(phBase + '/fx/' + id + '/save', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': window.phCsrf }, body: fd })
			.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); })
			.then(function (j) { if (pe) { pe.saved = true; peUpdate(); } phNotify('success', _tf('Saved as %s', j.name)); })
			.catch(function (e) { phNotify('error', e.message); if (pe) { btn.disabled = false; } });
	}, 'image/jpeg', 0.92);
}
`
