package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// Filters and transforms of the picture (brightness, contrast, hue,
// rotation, ...) for videos in the player and pictures in the photo
// viewer. Each account keeps its own settings per item (media_filters);
// the browser applies them while playing or viewing, the file stays as it
// is. An admin can save a picture with its filters as a new picture.

// mediaFxRange is a setting's lowest and highest value and its default.
type mediaFxRange struct{ min, max, def float64 }

var mediaFxRanges = map[string]mediaFxRange{
	"brightness": {0, 200, 100},
	"contrast":   {0, 200, 100},
	"gamma":      {-100, 100, 0},
	"saturation": {0, 200, 100},
	"hue":        {0, 360, 0},
	"warmth":     {-100, 100, 0},
	"red":        {0, 200, 100},
	"green":      {0, 200, 100},
	"blue":       {0, 200, 100},
	"blur":       {0, 20, 0},
	"rotate":     {-180, 180, 0},
	"scale":      {25, 300, 100},
	"aspect":     {-50, 50, 0},
}

// mediaFxKinds are the kinds of items with filters: the player's video
// kinds and pictures.
var mediaFxKinds = map[string]bool{"movie": true, "episode": true, "picture": true}

// cleanMediaFx keeps the known settings of raw (JSON) within their ranges
// and drops the defaults: "" when nothing is left.
func cleanMediaFx(raw string) (string, bool) {
	var in map[string]float64

	if raw == "" {
		return "", true
	}

	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return "", false
	}

	out := make(map[string]float64, len(in))

	for k, v := range in {
		r, ok := mediaFxRanges[k]
		if !ok || math.IsNaN(v) {
			continue
		}

		v = math.Round(min(max(v, r.min), r.max)*10) / 10
		if v != r.def {
			out[k] = v
		}
	}

	if len(out) == 0 {
		return "", true
	}

	b, err := json.Marshal(out)
	if err != nil {
		return "", false
	}

	return string(b), true
}

// mediaFxOf is the account's settings (JSON) for an item; "" without any
// or for the built-in login's share and app sessions without a name.
func mediaFxOf(c *gin.Context, kind string, id uint) string {
	user := accName(accessOf(c))
	if user == "" || !mediaFxKinds[kind] {
		return ""
	}

	mediaKind, entryID := kind, id

	return database.GetMediaFilter(&user, &mediaKind, &entryID)
}

// saveMediaFx stores the request's settings for an item of the account.
func saveMediaFx(c *gin.Context, kind string, id uint) {
	user := accName(accessOf(c))

	settings, ok := cleanMediaFx(c.PostForm("settings"))
	if user == "" || !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Invalid settings")})

		return
	}

	mediaKind, entryID := kind, id
	if err := database.SetMediaFilter(&user, &mediaKind, &entryID, &settings); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePlayerFx stores the filters of a video file
// (/library/play/fx: kind, id, settings).
func HandlePlayerFx(c *gin.Context) {
	kind := c.PostForm("kind")
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	fileID := uint(id)

	k := libKindByType(playLibKinds[kind])
	if err != nil || k == nil || kind == "picture" || !mediaFxKinds[kind] ||
		!accessOf(c).allowsFile(k, &fileID) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	saveMediaFx(c, kind, fileID)
}

// HandlePhotoFx reads (GET) or stores (POST: settings) the filters of a
// picture (/photos/fx/:id).
func HandlePhotoFx(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	if c.Request.Method == http.MethodPost {
		saveMediaFx(c, "picture", p.ID)

		return
	}

	fx := mediaFxOf(c, "picture", p.ID)
	if fx == "" {
		fx = "{}"
	}

	c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(fx))
}

// maxFxPicture caps a picture saved with its filters.
const maxFxPicture = 200 << 20

// HandlePhotoFxSave stores the picture the browser drew with the filters
// as a new JPEG next to the original, "<name> (edited).jpg", with the
// original's date, place and camera (/photos/fx/:id/save: file), for
// accounts that may edit pictures.
func HandlePhotoFxSave(c *gin.Context) {
	p := editPhotoOf(c)
	if p == nil {
		return
	}

	g := config.GetSettingsPicture(p.MediaGroup)

	f, _, err := c.Request.FormFile("file")
	if g == nil || err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("No picture sent.")})

		return
	}

	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxFxPicture+1))
	if err != nil || len(data) > maxFxPicture || http.DetectContentType(data) != "image/jpeg" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Send a JPEG picture.")})

		return
	}

	base := strings.TrimSuffix(p.Location, filepath.Ext(p.Location))
	path := convert.FreeName(logger.JoinStrings(base, " (edited)"), ".jpg")

	if err := os.WriteFile(path, data, 0o644); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	// The scan reads no date from a picture without EXIF: keep the file
	// time and the row's details of the original.
	if fi, err := os.Stat(p.Location); err == nil {
		_ = os.Chtimes(path, time.Now(), fi.ModTime())
	}

	addPictureCopy(c, g, p, path, "picture saved with filters")
}

// addPictureCopy adds the new file path made from picture p to the group,
// with p's details, and answers with its id and name.
func addPictureCopy(c *gin.Context, g *config.MediaTypeConfig, p *database.Picture, path, what string) {
	id, err := photos.AddFile(g, path)
	if err != nil {
		_ = os.Remove(path)

		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	// Read first: MySQL can't update a table from a subquery on itself.
	src, err := database.Structscan[pictureDetails](
		"select taken_at, taken_source, latitude, longitude, camera, lens, rating from pictures where id = ?",
		false,
		&p.ID,
	)
	if err == nil {
		err = database.ExecNErr(
			"update pictures set taken_at = ?, taken_source = ?, latitude = ?, longitude = ?, camera = ?, lens = ?, rating = ? where id = ?",
			&src.TakenAt,
			&src.TakenSource,
			&src.Latitude,
			&src.Longitude,
			&src.Camera,
			&src.Lens,
			&src.Rating,
			&id,
		)
	}

	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("file", path).
			Msg("new picture: details not copied")
	}

	logger.Logtype("info", 0).
		Str("file", path).
		Str("by", accessOf(c).Name).
		Msg(what)
	c.JSON(http.StatusOK, gin.H{"ok": true, "id": id, "name": filepath.Base(path)})
}

// pictureDetails are the details an edited copy of a picture takes over.
type pictureDetails struct {
	Latitude    sql.NullFloat64 `db:"latitude"`
	Longitude   sql.NullFloat64 `db:"longitude"`
	TakenAt     string          `db:"taken_at"`
	TakenSource string          `db:"taken_source"`
	Camera      string          `db:"camera"`
	Lens        string          `db:"lens"`
	Rating      int             `db:"rating"`
}

// mediaFxJS draws the filters panel and applies the settings to a video or
// picture element: CSS filters plus an SVG filter for gamma, warmth and the
// colour channels, and a transform for rotation, size and aspect.
const mediaFxJS = `
var mfxSliders = [
	['f', 'brightness', 0, 200, 1, '%'], ['f', 'contrast', 0, 200, 1, '%'], ['f', 'gamma', -100, 100, 1, ''],
	['f', 'saturation', 0, 200, 1, '%'], ['f', 'hue', 0, 360, 1, '°'], ['f', 'warmth', -100, 100, 1, ''],
	['f', 'red', 0, 200, 1, '%'], ['f', 'green', 0, 200, 1, '%'], ['f', 'blue', 0, 200, 1, '%'], ['f', 'blur', 0, 20, 0.5, 'px'],
	['t', 'rotate', -180, 180, 1, '°'], ['t', 'scale', 25, 300, 1, '%'], ['t', 'aspect', -50, 50, 1, '']
];
function mfxLabel(k) {
	return { brightness: _t('Brightness'), contrast: _t('Contrast'), gamma: _t('Gamma'), saturation: _t('Saturation'), hue: _t('Hue'),
		warmth: _t('Warmth'), red: _t('Red'), green: _t('Green'), blue: _t('Blue'), blur: _t('Blur'), rotate: _t('Rotate'),
		scale: _t('Scale'), aspect: _t('Aspect') }[k];
}
var mfxDefaults = { brightness: 100, contrast: 100, gamma: 0, saturation: 100, hue: 0, warmth: 0, red: 100, green: 100, blue: 100, blur: 0, rotate: 0, scale: 100, aspect: 0 };
var mfxTracks = {
	brightness: 'linear-gradient(90deg,#111,#fff)', contrast: 'linear-gradient(90deg,#777,#000 50%,#fff)',
	saturation: 'linear-gradient(90deg,#bbb,#f44)', hue: 'linear-gradient(90deg,#f00,#ff0,#0f0,#0ff,#00f,#f0f,#f00)',
	warmth: 'linear-gradient(90deg,#69c,#777,#fb3)', red: 'linear-gradient(90deg,#300,#f22)', green: 'linear-gradient(90deg,#030,#2f2)',
	blue: 'linear-gradient(90deg,#003,#22f)'
};

function mfxValues(v) { var o = {}; for (var k in mfxDefaults) { o[k] = v && v[k] !== undefined ? +v[k] : mfxDefaults[k]; } return o; }
function mfxPart(v, part) { return mfxSliders.every(function (s) { return s[0] !== part || v[s[1]] === mfxDefaults[s[1]]; }); }

// mfxSVG is the SVG filter id for gamma, warmth and the channels of v.
function mfxSVG(id, v) {
	var f = document.getElementById(id);
	if (!f) {
		var svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
		svg.setAttribute('width', '0'); svg.setAttribute('height', '0'); svg.setAttribute('aria-hidden', 'true');
		svg.style.position = 'absolute';
		svg.innerHTML = '<filter id="' + id + '" color-interpolation-filters="sRGB"><feComponentTransfer>' +
			'<feFuncR type="gamma"/><feFuncG type="gamma"/><feFuncB type="gamma"/></feComponentTransfer></filter>';
		document.body.appendChild(svg);
		f = document.getElementById(id);
	}
	var exp = Math.pow(2, -v.gamma / 50), w = v.warmth / 100;
	var amp = { R: v.red / 100 * (1 + 0.25 * w), G: v.green / 100 * (1 + 0.05 * w), B: v.blue / 100 * (1 - 0.25 * w) };
	['R', 'G', 'B'].forEach(function (c) {
		var fn = f.querySelector('feFunc' + c);
		fn.setAttribute('amplitude', String(amp[c]));
		fn.setAttribute('exponent', String(exp));
		fn.setAttribute('offset', '0');
	});
	return id;
}

// mfxFilter is the CSS filter of v ('' for none).
function mfxFilter(v, svgID) {
	if (mfxPart(v, 'f')) { return ''; }
	var svg = (v.gamma || v.warmth || v.red !== 100 || v.green !== 100 || v.blue !== 100) ? 'url(#' + mfxSVG(svgID, v) + ') ' : '';
	return svg + 'brightness(' + v.brightness + '%) contrast(' + v.contrast + '%) saturate(' + v.saturation + '%) hue-rotate(' + v.hue + 'deg)' +
		(v.blur ? ' blur(' + v.blur + 'px)' : '');
}

// mfxTransform is the CSS transform of v ('' for none).
function mfxTransform(v) {
	if (mfxPart(v, 't')) { return ''; }
	var s = v.scale / 100;
	return 'rotate(' + v.rotate + 'deg) scale(' + (s * (1 + v.aspect / 100)).toFixed(4) + ',' + s.toFixed(4) + ')';
}

// mfxPanel is the panel's element: sliders for v, the rotate-and-fit and
// reset buttons; change(v) after each change. fit(rotate) is the scale
// that fits the element turned by rotate degrees; extra: more buttons.
function mfxPanel(v, change, fit, extra) {
	var box = document.createElement('div');
	box.className = 'mfx-panel';
	var row = function (s) {
		var id = 'mfx-' + s[1] + '-' + Math.random().toString(36).slice(2, 7);
		return '<div class="mfx-row"><label for="' + id + '">' + mfxLabel(s[1]) + '</label>' +
			'<input type="range" class="form-range" id="' + id + '" data-k="' + s[1] + '" min="' + s[2] + '" max="' + s[3] + '" step="' + s[4] + '"' +
			(mfxTracks[s[1]] ? ' style="--mfx-track:' + mfxTracks[s[1]] + '"' : '') + '>' +
			'<output data-u="' + s[5] + '"></output></div>';
	};
	box.innerHTML = '<div class="mfx-h">' + _t('Filters') + '</div>' + mfxSliders.filter(function (s) { return s[0] === 'f'; }).map(row).join('') +
		'<div class="mfx-h">' + _t('Transforms') + '</div>' + mfxSliders.filter(function (s) { return s[0] === 't'; }).map(row).join('') +
		'<div class="mfx-h">' + _t('Actions') + '</div><div class="mfx-actions">' +
		'<button type="button" class="btn btn-sm btn-outline-secondary" data-a="left"><i class="fa-solid fa-rotate-left me-1"></i>' + _t('Rotate left & fit') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary" data-a="right"><i class="fa-solid fa-rotate-right me-1"></i>' + _t('Rotate right & fit') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary" data-a="rf">' + _t('Reset filters') + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary" data-a="rt">' + _t('Reset transforms') + '</button>' +
		(extra || '') + '</div><div class="small text-muted mt-2">' + _t('Saved for you and this file; the file stays as it is.') + '</div>';
	var show = function () {
		box.querySelectorAll('input[data-k]').forEach(function (i) {
			i.value = v[i.dataset.k];
			i.nextElementSibling.textContent = v[i.dataset.k] + i.nextElementSibling.dataset.u;
		});
		box.querySelector('[data-a=rf]').disabled = mfxPart(v, 'f');
		box.querySelector('[data-a=rt]').disabled = mfxPart(v, 't');
	};
	box.addEventListener('input', function (e) {
		var k = e.target.dataset && e.target.dataset.k;
		if (!k) { return; }
		v[k] = +e.target.value;
		show();
		change(v);
	});
	// A double click on a slider puts it back to its default.
	box.addEventListener('dblclick', function (e) {
		var k = e.target.dataset && e.target.dataset.k;
		if (!k) { return; }
		v[k] = mfxDefaults[k];
		show();
		change(v);
	});
	box.addEventListener('click', function (e) {
		var b = e.target.closest('button[data-a]');
		if (!b) { return; }
		var a = b.dataset.a;
		if (a === 'left' || a === 'right') {
			var r = Math.round(v.rotate / 90) * 90 + (a === 'left' ? -90 : 90);
			if (r > 180) { r -= 360; }
			if (r <= -180) { r += 360; }
			v.rotate = r;
			v.scale = Math.round(fit ? fit(r) : 100);
			v.aspect = 0;
		} else {
			mfxSliders.forEach(function (s) { if (s[0] === (a === 'rf' ? 'f' : 't')) { v[s[1]] = mfxDefaults[s[1]]; } });
		}
		show();
		change(v);
	});
	show();
	return box;
}

// mfxFit is the scale (in %) that fits a w×h element turned by r degrees
// into its own box.
function mfxFit(w, h, r) {
	if (!w || !h) { return 100; }
	var a = Math.abs(r * Math.PI / 180), bw = w * Math.abs(Math.cos(a)) + h * Math.abs(Math.sin(a)), bh = w * Math.abs(Math.sin(a)) + h * Math.abs(Math.cos(a));
	return 100 * Math.min(w / bw, h / bh);
}

// mfxSaver posts the settings a moment after the last change.
function mfxSaver(url, data) {
	var timer = null;
	return function (v) {
		clearTimeout(timer);
		timer = setTimeout(function () {
			var out = {};
			for (var k in mfxDefaults) { if (v[k] !== mfxDefaults[k]) { out[k] = v[k]; } }
			var body = new URLSearchParams(data());
			body.set('settings', JSON.stringify(out));
			var h = {};
			var tok = window.phCsrf || (document.cookie.match(/(?:^|; )csrf_token=([^;]+)/) || [])[1];
			if (tok) { h['X-CSRF-Token'] = decodeURIComponent(tok); }
			fetch(url(), { method: 'POST', credentials: 'same-origin', headers: h, body: body }).catch(function () { /* kept for this view */ });
		}, 600);
	};
}
`

// mediaFxCSS styles the filters panel.
const mediaFxCSS = `
.mfx-panel{font-size:.875rem}
.mfx-h{font-weight:600;margin:.5rem 0 .25rem}
.mfx-row{display:grid;grid-template-columns:6.5rem 1fr 3.5rem;align-items:center;gap:.5rem}
.mfx-row output{text-align:right;font-variant-numeric:tabular-nums}
.mfx-row .form-range[style*="--mfx-track"]::-webkit-slider-runnable-track{background:var(--mfx-track)}
.mfx-row .form-range[style*="--mfx-track"]::-moz-range-track{background:var(--mfx-track)}
.mfx-actions{display:flex;flex-wrap:wrap;gap:.35rem}
`
