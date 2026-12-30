package api

import (
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Library's reader: EPUB (epub.js) and PDF (pdf.js) books open in a
// dialog, a page at a time. Where the reader stands is the account's play history
// of the book file (kind "book", position = percent): the book counts as
// read from 95% on, like a film as watched.

// readerKinds are the book formats the reader opens.
// Other formats are converted to EPUB in the browser.
var readerKinds = map[string]string{
	".epub": "epub",
	".pdf":  "pdf",
	".mobi": "mobi",
	".azw3": "mobi",
	".azw":  "mobi",
	".prc":  "mobi",
	".docx": "docx",
	".fb2":  "fb2",
	".fbz":  "fbz",
	".txt":  "txt",
}

// readerKind is how the reader opens a book file ("" not at all).
func readerKind(loc string) string {
	name := strings.ToLower(strings.ReplaceAll(loc, "\\", "/"))
	if strings.HasSuffix(name, ".fb2.zip") {
		return "fbz"
	}

	return readerKinds[path.Ext(name)]
}

// HandleLibraryRead sends a book file to read in the browser
// (/library/read/:id/*name, a book_files ID).
func HandleLibraryRead(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || !accessOf(c).allowsFile(libKindByType("book"), &id) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	loc := database.Getdatarow[string](false, "SELECT location FROM book_files WHERE id = ?", &id)
	serveBookReaderFile(c, loc)
}

func serveBookReaderFile(c *gin.Context, loc string) {
	kind := readerKind(loc)
	if kind == "" {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if kind == "fb2" {
		// The reader fetches raw XML for conversion. A direct visit downloads it.
		c.Header("Content-Disposition", "attachment")
	}

	c.Header("Content-Type", mediaContentType(loc))

	if currentSharePlayback(c) == nil {
		c.Header("Cache-Control", "private, max-age=3600")
	}

	http.ServeFile(c.Writer, c.Request, loc)
}

// HandleLibraryReadProgress keeps where the account is in a book
// (/library/read/progress: id, pct = 0..1).
func HandleLibraryReadProgress(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	pct, perr := strconv.ParseFloat(c.PostForm("pct"), 64)
	acc := accessOf(c)

	if err != nil || perr != nil || !(pct >= 0 && pct <= 1) ||
		!acc.allowsFile(libKindByType("book"), &id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid progress"})

		return
	}

	title := database.Getdatarow[string](
		false,
		"SELECT COALESCE(d.title, '') FROM book_files f INNER JOIN dbbooks d ON d.id = f.dbbook_id WHERE f.id = ?",
		&id,
	)

	fid := uint(id)
	h := database.PlayHistory{
		Username: accName(acc),
		Kind:     "book",
		FileID:   fid,
		Title:    title,
		Position: pct * 100,
		Duration: 100,
	}

	if err := database.PlayProgress(&h, false); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.Status(http.StatusNoContent)
}

// libReadButton opens a book file in the reader, where the account
// stopped (a share of 0..1).
func libReadButton(fileID uint, loc, title string, at float64, small bool) gomponents.Node {
	kind := readerKind(loc)
	if kind == "" {
		return nil
	}

	class := "btn btn-sm btn-success"
	if small {
		class = logger.JoinStrings(class, " py-0 me-1")
	}

	return html.Button(
		html.Type("button"),
		html.Class(class),
		html.Title(t("Read book")),
		gomponents.Attr(
			"onclick",
			logger.JoinStrings("libRead(", strconv.FormatUint(
				uint64(fileID),
				10,
			), ", ", jsString(
				kind,
			), ", ", jsString(
				title,
			), ", ", strconv.FormatFloat(
				at,
				'f',
				4,
				64,
			), ", ", jsString(
				path.Base(strings.ReplaceAll(loc, "\\", "/")),
			), ")"),
		),
		html.I(
			html.Class(
				logger.JoinStrings("fa-solid fa-book-open", map[bool]string{false: " me-1"}[small]),
			),
		),
		gomponents.If(!small, gomponents.Text(t("Read book"))),
	)
}

// renderReaderModal is the reader's dialog: a page at a time like an
// e-reader, turned by tapping or swiping the page's sides, the arrow, page
// and space keys or the side buttons; the bar below jumps.
func renderReaderModal() gomponents.Node {
	tool := func(id, icon, title, onclick string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-outline-secondary"),
			html.ID(id),
			html.Title(title),
			gomponents.Attr(
				"aria-label",
				title,
			),
			gomponents.Attr("onclick", onclick),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon))),
		)
	}

	return html.Div(
		html.Class("modal fade"),
		html.ID("libReader"),
		html.TabIndex("-1"),
		gomponents.Attr("aria-labelledby", "libReaderTitle"),
		html.Div(html.Class("modal-dialog modal-fullscreen"),
			html.Div(
				html.Class("modal-content"),
				html.Div(
					html.Class("modal-header py-2 gap-2"),
					html.H5(
						html.Class("modal-title text-truncate me-auto"),
						html.ID("libReaderTitle"),
					),
					html.Span(html.Class("small text-muted text-nowrap"), html.ID("libReaderPos")),
					html.Div(
						html.Class("dropdown"),
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary dropdown-toggle"),
							html.ID("libReaderToc"),
							gomponents.Attr(
								"data-bs-toggle",
								"dropdown",
							),
							html.Title(t("Contents")),
							gomponents.Attr("aria-label", t("Contents")),
							html.I(html.Class("fa-solid fa-list")),
						),
						html.Ul(
							html.Class("dropdown-menu dropdown-menu-end"),
							html.ID("libReaderTocMenu"),
							html.Style("max-height:70vh;overflow-y:auto"),
						),
					),
					tool("libReaderSmaller", "fa-minus", t("Smaller text"), "libReaderFont(-10)"),
					tool("libReaderLarger", "fa-plus", t("Larger text"), "libReaderFont(10)"),
					tool(
						"libReaderFit",
						"fa-arrows-left-right",
						t("Fit width / whole page"),
						"libReaderToggleFit()",
					),
					tool(
						"libReaderSpread",
						"fa-book-open",
						t("One page / two pages"),
						"libReaderToggleSpread()",
					),
					tool("libReaderFull", "fa-expand", t("Full screen"), "libReaderFullscreen()"),
					html.Button(
						html.Type("button"),
						html.Class("btn-close ms-1"),
						gomponents.Attr("data-bs-dismiss", "modal"),
						gomponents.Attr("aria-label", t("Close")),
					),
				),
				// overflow hidden: a scrollbar showing for a moment while a
				// chapter is laid out narrows the page, and epub.js lays the
				// chapter out again at the new width between two pages.
				// The page between the turn buttons; its width is the reader's
				// choice (the grips beside it), the buttons take the rest.
				html.Div(
					html.Class("modal-body p-0 d-flex position-relative"),
					html.ID("libReaderBody"),
					html.Style("min-height:0;overflow:hidden"),
					html.Div(
						html.ID("libReaderBusy"),
						html.Class("lib-reader-busy d-none"),
						html.Role("status"),
						html.Div(
							html.Class("spinner-border text-primary"),
							html.Style("width:3rem;height:3rem"),
							html.Span(
								html.Class("visually-hidden"),
								gomponents.Text(t("Loading…")),
							),
						),
						html.Div(html.ID("libReaderBusyText"), html.Class("mt-3 text-muted")),
					),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-link fs-3 px-2 d-none d-md-block lib-reader-side"),
						html.ID("libReaderPrev"),
						html.Title(
							t("Previous page (←)"),
						),
						gomponents.Attr("onclick", "libReaderTurn(-1)"),
						html.I(html.Class("fa-solid fa-chevron-left")),
					),
					libReaderGrip(),
					html.Div(
						html.ID("libReaderArea"),
						html.Class("position-relative"),
						html.Style(
							"flex:1 1 auto;margin:0 auto;min-width:0;overflow:hidden;touch-action:pan-y pinch-zoom",
						),
					),
					libReaderGrip(),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-link fs-3 px-2 d-none d-md-block lib-reader-side"),
						html.ID("libReaderNext"),
						html.Title(
							t("Next page (→)"),
						),
						gomponents.Attr("onclick", "libReaderTurn(1)"),
						html.I(html.Class("fa-solid fa-chevron-right")),
					),
				),
				html.Div(
					html.Class("modal-footer py-1"),
					html.Input(
						html.Type("range"),
						html.Class("form-range"),
						html.ID("libReaderSeek"),
						html.Min("0"),
						html.Max("1000"),
						html.Value("0"),
						gomponents.Attr(
							"aria-label",
							t("Position in the book"),
						),
						gomponents.Attr("onchange", "libReaderSeekTo(this.value / 1000)"),
					),
				),
			)),
	)
}

// libReaderGrip is a handle beside the page: dragged, it makes the page
// narrower or wider on both sides; a double click gives it the full width.
func libReaderGrip() gomponents.Node {
	title := t("Drag to change the width of the page, double-click for the full width")

	return html.Div(
		html.Class("lib-reader-grip d-none d-md-block"),
		html.Title(title),
		html.Role("separator"),
		gomponents.Attr("aria-orientation", "vertical"),
		gomponents.Attr("aria-label", title),
		gomponents.Attr(
			"onpointerdown",
			"libReaderGripStart(event)",
		),
		gomponents.Attr("ondblclick", "libReaderSetWidth(0)"),
	)
}

// readerCSS styles the grips: a thin bar, wider to grab.
const readerCSS = `.lib-reader-grip{flex:0 0 10px;cursor:col-resize;position:relative;touch-action:none}
.lib-reader-grip::after{content:"";position:absolute;top:50%;left:3px;width:4px;height:48px;margin-top:-24px;border-radius:2px;background:var(--bs-secondary-color);opacity:.35}
.lib-reader-grip:hover::after,.lib-reader-grip.active::after{opacity:.8}
.lib-reader-side{flex:0 0 auto}
#libReaderBody.lib-reader-narrow .lib-reader-side{flex:1 1 0}
.lib-reader-busy{position:absolute;inset:0;z-index:5;display:flex;flex-direction:column;align-items:center;justify-content:center;pointer-events:none}`

// readerJS reads books: EPUB with epub.js, PDF with pdf.js (both loaded on
// first use); MOBI, AZW3 and DOCX are converted to an EPUB in the browser
// first (foliate-js's mobi.js, mammoth.js). Where the reader stands is saved as the read share: EPUB the
// position in the book, PDF page / pages, so the same page opens again.
const readerJS = `
var libReaderState = null;
// libReaderAt is where each book was left in this page: newer than the
// position the read buttons were rendered with.
var libReaderAt = {};

function libReaderLoad(src) {
	return new Promise(function (ok, fail) {
		var s = document.createElement('script');
		s.src = src; s.onload = ok; s.onerror = function () { fail(new Error(src)); };
		document.head.appendChild(s);
	});
}

function libReaderEpubScripts() {
	if (window.ePub) { return Promise.resolve(); }
	return libReaderLoad('/static/js/jszip.min.js').then(function () { return libReaderLoad('/static/js/epub.min.js'); });
}

function libReaderPdfLib() {
	if (window.libPdfjs) { return Promise.resolve(window.libPdfjs); }
	return import('/static/js/pdfjs/pdf.min.mjs').then(function (m) {
		m.GlobalWorkerOptions.workerSrc = '/static/js/pdfjs/pdf.worker.min.mjs';
		window.libPdfjs = m;
		return m;
	});
}

function libReaderPref(key, def) {
	try { var v = localStorage.getItem('gmd-reader-' + key); return v === null ? def : v; } catch (e) { return def; }
}

function libReaderSetPref(key, v) {
	try { localStorage.setItem('gmd-reader-' + key, String(v)); } catch (e) {}
}

function libReaderSave(force, leaving) {
	var st = libReaderState;
	if (!st || !Number.isFinite(st.pct)) { return; }
	libReaderAt[st.id] = st.pct;
	var now = Date.now();
	if (!force && now - st.saved < 5000) { return; }
	st.saved = now;
	if (window.libShareReaderURL) { return; }
	var form = new URLSearchParams({ id: String(st.id), pct: String(Math.min(Math.max(st.pct, 0), 1)), csrf_token: libCsrf });
	// keepalive: the last save on closing survives leaving the page right after.
	fetch('/library/read/progress', { method: 'POST', credentials: 'same-origin', body: form, keepalive: !!(force || leaving),
		headers: { 'X-CSRF-Token': libCsrf } }).catch(function () {});
}

// libReaderShow puts where the reader stands into the header and the bar.
function libReaderShow(text, share) {
	document.getElementById('libReaderPos').textContent = text;
	var seek = document.getElementById('libReaderSeek');
	if (document.activeElement !== seek) { seek.value = String(Math.round(share * 1000)); }
}

function libReaderToc(entries) {
	var menu = document.getElementById('libReaderTocMenu');
	menu.innerHTML = '';
	document.getElementById('libReaderToc').classList.toggle('d-none', !entries.length);
	entries.forEach(function (e) {
		var li = document.createElement('li'), a = document.createElement('button');
		a.type = 'button'; a.className = 'dropdown-item text-truncate'; a.style.paddingLeft = (1 + e.level) + 'rem';
		a.textContent = e.label; a.onclick = e.go;
		li.appendChild(a); menu.appendChild(li);
	});
}

function libRead(id, kind, title, at, name) {
	var modal = document.getElementById('libReader'), area = document.getElementById('libReaderArea');
	var url = window.libShareReaderURL || '/library/read/' + id + '/' + encodeURIComponent(name);
	if (libReaderAt[id] !== undefined) { at = libReaderAt[id] >= 0.95 ? 0 : libReaderAt[id]; }
	document.getElementById('libReaderTitle').textContent = title;
	libReaderShow('', 0);
	libReaderToc([]);
	area.innerHTML = '';
	area.onclick = null;
	// Converted books are read as EPUB: its buttons and page settings.
	var view = kind === 'pdf' ? 'pdf' : 'epub';
	['libReaderSmaller', 'libReaderLarger'].forEach(function (b) { document.getElementById(b).classList.toggle('d-none', view !== 'epub'); });
	document.getElementById('libReaderFit').classList.toggle('d-none', view !== 'pdf');
	var state = libReaderState = { id: id, kind: view, pct: null, saved: 0 };
	libReaderSpreadIcon();
	libReaderApplyWidth();
	// Pages are measured and drawn once the dialog has its size.
	libReaderState.shown = modal.classList.contains('show') ? Promise.resolve() :
		new Promise(function (ok) { modal.addEventListener('shown.bs.modal', ok, { once: true }); });
	bootstrap.Modal.getOrCreateInstance(modal).show();

	var open;
	switch (kind) {
	case 'pdf': open = libReaderBusy(libReaderOpenPdf(url, at), _t('Loading book…')); break;
	case 'mobi': case 'docx': case 'fb2': case 'fbz': case 'txt':
		open = libReaderBusy(libReaderConvert(url, kind, title).then(function (epub) {
			if (libReaderState === state) { return libReaderOpenEpub(epub, at); }
		}), _t('Converting the book…'));
		break;
	default: open = libReaderBusy(libReaderOpenEpub(url, at), _t('Loading book…'));
	}
	open.catch(function (e) {
		if (libReaderState !== state) { return; }
		area.innerHTML = '';
		libNotify('error', _t('Can\'t open the book: ') + e.message);
		if (window.gmdMediaError) { gmdMediaError('books', 'book', id, kind + ': ' + e.message); }
	});
}

// ---- EPUB ----

// EPUB 2 chapters can use HTML entities from their XHTML DTD. When the
// browser does not load that DTD, convert those named references to XML.
function libReaderParseEpubChapter(text) {
	var parser = new DOMParser(), mime = 'application/xhtml+xml';
	var parse = function (source) { return parser.parseFromString(source, mime); };
	var failed = function (doc) {
		return doc.getElementsByTagName('parsererror').length > 0;
	};
	var doc = parse(text);
	if (!failed(doc)) { return doc; }
	var decoder = document.createElement('textarea');
	doc = parse(text.replace(/<!\[CDATA\[[\s\S]*?\]\]>|<!--[\s\S]*?-->|&[a-z][a-z0-9]+;/gi, function (match) {
		if (match[0] !== '&' || /^&(amp|lt|gt|quot|apos);$/.test(match)) { return match; }
		decoder.innerHTML = match;
		return decoder.value === match ? match : Array.from(decoder.value, function (ch) {
			return '&#' + ch.codePointAt(0) + ';';
		}).join('');
	}));
	if (failed(doc)) { throw new Error(_t('A chapter contains unreadable XHTML.')); }
	return doc;
}

function libReaderPrepareEpub(book, assetError) {
	var unarchive = book.unarchive.bind(book);
	book.unarchive = function (data, encoding) {
		var opened = unarchive(data, encoding);
		var archive = book.archive, request = archive.request.bind(archive), chapters;

		// epub.js leaves its resource promise pending when ZIP extraction
		// rejects. Keep a replacement at that resource's index so later
		// images and styles still point at the right URLs.
		archive.createUrl = function (url, options) {
			if (archive.urlCache[url]) { return Promise.resolve(archive.urlCache[url]); }
			return Promise.resolve().then(function () {
				return options && options.base64 ? archive.getBase64(url) : archive.getBlob(url);
			}).then(function (asset) {
				if (!asset) { throw new Error(url); }
				var href = typeof asset === 'string' ? asset : URL.createObjectURL(asset);
				archive.urlCache[url] = href;
				return href;
			}).catch(function (err) {
				assetError(url, err);
				return 'data:,';
			});
		};

		archive.request = function (url, type) {
			var xhtml = type === 'xhtml' || (!type && /\.xhtml$/i.test(url));
			if (!xhtml && !type && /\.(xht|xml)$/i.test(url) && book.packaging) {
				if (!chapters) {
					chapters = new Set(Object.values(book.packaging.manifest).filter(function (item) {
						return item.type === 'application/xhtml+xml';
					}).map(function (item) { return book.resolve(item.href); }));
				}
				xhtml = chapters.has(url);
			}
			if (!xhtml) { return request(url, type); }
			return Promise.resolve().then(function () {
				return archive.getText(url);
			}).then(function (text) {
				if (!text) { throw new Error(_t('A chapter contains unreadable XHTML.')); }
				return libReaderParseEpubChapter(text);
			});
		};
		return opened;
	};
}

// libReaderOpenEpub opens an EPUB: its address, or the converted book's
// bytes (an ArrayBuffer).
function libReaderOpenEpub(src, at) {
	var st = libReaderState, area = document.getElementById('libReaderArea');
	return libReaderEpubScripts().then(function () { return st.shown; }).then(function () {
		if (libReaderState !== st) { return; }
		area.innerHTML = '';
		var book = ePub(), missingAssets = false;
		libReaderPrepareEpub(book, function (url, err) {
			if (!missingAssets) { console.warn('Could not read an EPUB asset:', url, err); }
			missingAssets = true;
		});
		var opened = book.open(src, typeof src === 'string' ? 'epub' : 'binary');
		var rendition = book.renderTo(area, { width: '100%', height: '100%', flow: 'paginated', spread: libReaderSpread('epub') ? 'auto' : 'none' });
		// Reject the current display when epub.js reports a chapter error.
		rendition.on('displayerror', function (err) {
			var pending = rendition.displaying;
			if (pending) {
				rendition.displaying = undefined;
				pending.reject(err);
			}
		});
		st.book = book; st.rendition = rendition;
		if (document.documentElement.getAttribute('data-gmd-dark') === '1') {
			rendition.themes.register('dark', { body: { color: '#e9ecef !important', background: '#19222c !important' }, a: { color: '#6ea8fe !important' } });
			rendition.themes.select('dark');
		}
		rendition.themes.fontSize(libReaderPref('font', '100') + '%');
		rendition.on('keyup', libReaderKey);
		// A tap on the page's outer thirds turns it; a swipe as well. The
		// chapters are documents in iframes: their clicks are measured from
		// the iframe's place in the page (epub.js scrolls a wide iframe).
		rendition.hooks.content.register(function (contents) {
			var doc = contents.document;
			doc.addEventListener('click', function (e) {
				var frame = e.view && e.view.frameElement, r = area.getBoundingClientRect();
				if (!frame) { return; }
				libReaderTap(frame.getBoundingClientRect().left + e.clientX - r.left, r.width, e);
			});
			doc.addEventListener('touchstart', function (e) { st.touch = e.changedTouches[0].screenX; }, { passive: true });
			doc.addEventListener('touchend', function (e) { libReaderSwipe(e.changedTouches[0].screenX); });
		});
		// Taps beside the chapter's iframe (its margins) reach the page.
		area.onclick = function (e) {
			var r = area.getBoundingClientRect();
			libReaderTap(e.clientX - r.left, r.width, e);
		};
		// The pages counted are the book's locations, 1600 characters each
		// (about a printed page): EPUB has no fixed pages, and the screen's
		// pages change with the font size and the window.
		var updateProgress = function (loc) {
			if (libReaderState !== st || !st.locationsReady || !loc || !loc.start) { return; }
			var total = book.locations.length();
			if (!total) { return; }
			var pct = book.locations.percentageFromCfi(loc.start.cfi);
			if (!Number.isFinite(pct)) { return; }
			st.pct = pct;
			var n = Math.max(book.locations.locationFromCfi(loc.start.cfi), 0) + 1;
			libReaderShow(_tf('Page %d of %d', Math.min(n, total), total) + ' · ' + Math.round(st.pct * 100) + '%', st.pct);
			libReaderSave(false);
		};
		rendition.on('relocated', updateProgress);
		book.loaded.navigation.then(function (nav) {
			if (libReaderState !== st) { return; }
			var list = [];
			var walk = function (items, level) {
				items.forEach(function (it) {
					list.push({ label: it.label.trim(), level: level, go: function () { libReaderNav(function () { return rendition.display(it.href); }); } });
					if (it.subitems && level < 2) { walk(it.subitems, level + 1); }
				});
			};
			walk(nav.toc || [], 0);
			libReaderToc(list);
		}).catch(function () {});
		var index = function () {
			return book.locations.generate(1600).then(function () { st.locationsReady = true; });
		};
		return opened.then(function () { return book.opened; }).then(function () {
			if (libReaderState !== st) { return; }
			if (missingAssets) { libNotify('warning', _t('Some book images or styles could not be loaded.')); }
			if (at > 0 && at < 0.95) {
				return index().then(function () { return rendition.display(book.locations.cfiFromPercentage(at)); });
			}
			// A book can have hundreds of chapters. Show the first page
			// before scanning the whole spine for reading progress.
			return rendition.display().then(function () {
				if (libReaderState !== st) { return; }
				index().then(function () {
					if (libReaderState === st) { return Promise.resolve(rendition.currentLocation()).then(updateProgress); }
				}).catch(function (e) { console.warn('Could not index EPUB reading positions', e); });
			});
		});
	});
}

function libReaderFont(step) {
	var st = libReaderState;
	if (!st || !st.rendition) { return; }
	var size = Math.min(Math.max(parseInt(libReaderPref('font', '100'), 10) + step, 60), 250);
	libReaderSetPref('font', size);
	st.rendition.themes.fontSize(size + '%');
}

// libReaderSpread: two pages side by side (EPUB: on wide screens, its
// default; PDF: like a printed book, page 1 alone) or one.
function libReaderSpread(kind) {
	return libReaderPref('spread-' + kind, kind === 'epub' ? '2' : '1') === '2';
}

function libReaderSpreadIcon() {
	var st = libReaderState, two = st && libReaderSpread(st.kind);
	document.getElementById('libReaderSpread').querySelector('i').className = 'fa-solid ' + (two ? 'fa-book-open' : 'fa-file');
}

function libReaderToggleSpread() {
	var st = libReaderState;
	if (!st) { return; }
	libReaderSetPref('spread-' + st.kind, libReaderSpread(st.kind) ? '1' : '2');
	libReaderSpreadIcon();
	if (st.rendition) {
		var loc = st.rendition.currentLocation();
		st.rendition.spread(libReaderSpread('epub') ? 'auto' : 'none');
		if (loc && loc.start) { libReaderNav(function () { return st.rendition.display(loc.start.cfi); }); }
	}
	if (st.doc) { libReaderPdfPage(st.page); }
}

// libReaderNav runs EPUB page turns one after the other: a turn started
// while the last one still lays out its chapter lands between two pages.
function libReaderNav(fn) {
	var st = libReaderState;
	st.nav = (st.nav || Promise.resolve()).then(function () { return libReaderState === st ? libReaderBusy(fn()) : null; }).catch(function () {});
	return st.nav;
}

// libReaderBusy shows the spinner over the page while loads run (opening
// the book, a chapter, a PDF page): with a text (opening a book) at once,
// else from a quarter second on, so quick page turns don't flicker.
// Returns p.
var libReaderLoads = 0, libReaderBusyTimer = null;
function libReaderBusy(p, text) {
	if (!p || typeof p.then !== 'function') { return p; }
	var el = document.getElementById('libReaderBusy'), label = document.getElementById('libReaderBusyText');
	libReaderLoads++;
	if (text) {
		label.textContent = text;
		el.classList.remove('d-none');
	} else if (!libReaderBusyTimer) {
		libReaderBusyTimer = setTimeout(function () { libReaderBusyTimer = null; if (libReaderLoads > 0) { el.classList.remove('d-none'); } }, 250);
	}
	var done = function () {
		libReaderLoads = Math.max(libReaderLoads - 1, 0);
		if (text) { label.textContent = ''; }
		if (!libReaderLoads) { el.classList.add('d-none'); }
	};
	p.then(done, done);
	return p;
}

// ---- Browser conversion to EPUB ----

// libReaderConvert returns an EPUB ArrayBuffer for epub.js.
function libReaderConvert(url, kind, title) {
	var file = fetch(url, { credentials: 'same-origin' }).then(function (r) {
		if (!r.ok) { throw new Error('HTTP ' + r.status); }
		return r.blob();
	});
	var libs = libReaderEpubScripts().then(function () {
		return kind === 'docx' && !window.mammoth ? libReaderLoad('/static/js/mammoth.browser.min.js') : null;
	});
	return Promise.all([file, libs]).then(function (r) {
		var blob = r[0];
		switch (kind) {
		case 'docx': return libReaderFromDocx(blob, title);
		case 'fb2': return blob.arrayBuffer().then(function (buf) { return libReaderFromFB2(buf, title); });
		case 'fbz': return JSZip.loadAsync(blob).then(function (zip) {
			var books = zip.file(/\.fb2$/i);
			if (books.length !== 1) { throw new Error('Expected one FictionBook file in the archive'); }
			return books[0].async('arraybuffer');
		}).then(function (buf) { return libReaderFromFB2(buf, title); });
		case 'txt': return blob.arrayBuffer().then(function (buf) { return libReaderFromText(buf, title); });
		default: return libReaderFromMobi(blob, title);
		}
	});
}

// libReaderXhtml serializes a document as an EPUB chapter (XHTML).
function libReaderXhtml(doc) {
	return '<?xml version="1.0" encoding="utf-8"?>' + new XMLSerializer().serializeToString(doc.documentElement);
}

function libReaderDecode(buf, xml) {
	var bytes = new Uint8Array(buf);
	if ((bytes[0] === 255 && bytes[1] === 254) || (bytes[0] === 60 && bytes[1] === 0)) {
		return new TextDecoder('utf-16le').decode(buf);
	}
	if ((bytes[0] === 254 && bytes[1] === 255) || (bytes[0] === 0 && bytes[1] === 60)) {
		return new TextDecoder('utf-16be').decode(buf);
	}
	if (xml) {
		var declaration = new TextDecoder().decode(bytes.subarray(0, 256)).match(/^\s*<\?xml\s+[^?]*encoding\s*=\s*["']([^"']+)["']/i);
		if (declaration) { return new TextDecoder(declaration[1], { fatal: true }).decode(buf); }
		return new TextDecoder('utf-8', { fatal: true }).decode(buf);
	}
	try {
		return new TextDecoder('utf-8', { fatal: true }).decode(buf);
	} catch (_) {
		return new TextDecoder('windows-1252').decode(buf);
	}
}

function libReaderFromText(buf, title) {
	var doc = document.implementation.createHTMLDocument(title);
	var text = doc.createElement('div');
	text.style.whiteSpace = 'pre-wrap';
	text.style.overflowWrap = 'anywhere';
	text.textContent = libReaderDecode(buf, false).replace(/[\x00-\x08\x0b\x0c\x0e-\x1f]/g, '');
	doc.body.appendChild(text);
	return libReaderEpubFrom(title, 'und', [{ id: 0, xhtml: libReaderXhtml(doc) }], []);
}

// FictionBook elements are rebuilt as HTML so only book content and embedded
// raster images are carried into the generated chapters.
function libReaderFromFB2(buf, title) {
	var src = new DOMParser().parseFromString(libReaderDecode(buf, true), 'application/xml');
	if (src.documentElement.localName !== 'FictionBook' || src.querySelector('parsererror')) {
		throw new Error('Invalid FictionBook document');
	}
	var children = function (node) { return Array.from(node.children); };
	var child = function (node, name) { return children(node).find(function (n) { return n.localName === name; }); };
	var root = src.documentElement, description = child(root, 'description');
	var info = description && child(description, 'title-info');
	var lang = info && child(info, 'lang');
	var images = new Map(), chapters = [], toc = [];
	children(root).filter(function (n) { return n.localName === 'binary'; }).forEach(function (n) {
		var type = n.getAttribute('content-type');
		if (!/^image\/(png|jpeg|gif|webp)$/i.test(type || '')) { return; }
		var data = n.textContent.replace(/\s+/g, '');
		if (/^[A-Za-z0-9+/]+={0,2}$/.test(data)) { images.set(n.getAttribute('id'), 'data:' + type + ';base64,' + data); }
	});

	var tags = new Map(Object.entries({
		section: 'section', title: 'h2', subtitle: 'h3', p: 'p', strong: 'strong', emphasis: 'em',
		strikethrough: 's', sub: 'sub', sup: 'sup', code: 'code', cite: 'blockquote', epigraph: 'blockquote',
		poem: 'blockquote', stanza: 'div', v: 'div', 'text-author': 'p', 'empty-line': 'br',
		table: 'table', tr: 'tr', th: 'th', td: 'td'
	}));
	var append = function (doc, target, node) {
		if (node.nodeType === Node.TEXT_NODE || node.nodeType === Node.CDATA_SECTION_NODE) {
			target.appendChild(doc.createTextNode(node.nodeValue));
		} else if (node.nodeType === Node.ELEMENT_NODE) {
			if (node.localName === 'image') {
				var href = node.getAttributeNS('http://www.w3.org/1999/xlink', 'href') || node.getAttribute('href') || '';
				var image = href.startsWith('#') && images.get(href.slice(1));
				if (image) {
					var img = doc.createElement('img');
					img.src = image;
					img.alt = node.getAttribute('alt') || '';
					img.style.maxWidth = '100%';
					target.appendChild(img);
				}
				return;
			}
			var tag = node.localName === 'p' && target.localName === 'h2' ? 'span' : tags.get(node.localName);
			var el = doc.createElement(tag || 'span');
			Array.from(node.childNodes).forEach(function (n) { append(doc, el, n); });
			target.appendChild(el);
		}
	};
	children(root).filter(function (n) { return n.localName === 'body'; }).forEach(function (body) {
		var doc = document.implementation.createHTMLDocument(title), section = null;
		var save = function () {
			if (!doc.body.hasChildNodes()) { return; }
			var heading = section && child(section, 'title') || child(body, 'title');
			var label = heading && heading.textContent.trim();
			var id = chapters.length;
			chapters.push({ id: id, xhtml: libReaderXhtml(doc) });
			toc.push({ id: id, label: label || String(id + 1) });
		};
		children(body).forEach(function (node) {
			if (node.localName === 'section') {
				if (section) { save(); doc = document.implementation.createHTMLDocument(title); }
				section = node;
			}
			append(doc, doc.body, node);
		});
		save();
	});
	if (!chapters.length) { throw new Error('FictionBook has no chapters'); }
	return libReaderEpubFrom(title, lang && lang.textContent.trim() || 'und', chapters, toc);
}

// libReaderFromMobi converts a MOBI or AZW3 (KF8) book: each section a
// chapter, its table of contents the EPUB's.
function libReaderFromMobi(blob, title) {
	// Embedded fonts are zlib-compressed.
	var unzlib = function (data) {
		return new Response(new Blob([data]).stream().pipeThrough(new DecompressionStream('deflate'))).arrayBuffer()
			.then(function (b) { return new Uint8Array(b); });
	};
	return import('/static/js/foliate/mobi.js').then(function (m) {
		return new m.MOBI({ unzlib: unzlib }).open(blob);
	}).then(function (book) {
		var parser = new DOMParser(), chapters = [];
		var load = book.sections.reduce(function (p, sec, i) {
			if (!sec.load) { return p; }
			return p.then(function () { return sec.load(); })
				.then(function (u) { return fetch(u).then(function (r) { return r.text(); }); })
				.then(function (text) {
					// KF8 chapters are XHTML, old MOBI ones loose HTML.
					var doc = parser.parseFromString(text, 'application/xhtml+xml');
					if (doc.querySelector('parsererror')) { doc = parser.parseFromString(text, 'text/html'); }
					chapters.push({ id: i, xhtml: libReaderXhtml(doc) });
				});
		}, Promise.resolve());
		var toc = function (items) {
			return Promise.all((items || []).map(function (it) {
				var entry = function (r) {
					return toc(it.subitems).then(function (sub) { return { label: it.label, id: r && r.index >= 0 ? r.index : 0, subitems: sub }; });
				};
				return Promise.resolve().then(function () { return book.resolveHref(it.href); }).then(entry, function () { return entry(null); });
			}));
		};
		return load.then(function () { return toc(book.toc); }).then(function (t) {
			var meta = book.metadata || {}, lang = [].concat(meta.language || [])[0] || 'en';
			var ids = chapters.map(function (c) { return c.id; });
			// An entry of a section that isn't a chapter goes to the next one.
			var fix = function (items) {
				items.forEach(function (it) {
					if (ids.indexOf(it.id) < 0) { it.id = ids.filter(function (x) { return x > it.id; })[0] || ids[0]; }
					fix(it.subitems || []);
				});
				return items;
			};
			return libReaderEpubFrom(title || meta.title, lang, chapters, fix(t));
		});
	});
}

// libReaderFromDocx converts a Word document: a chapter at each top
// heading (h1, else h2), those headings its table of contents.
function libReaderFromDocx(blob, title) {
	return blob.arrayBuffer().then(function (buf) {
		return mammoth.convertToHtml({ arrayBuffer: buf });
	}).then(function (res) {
		var src = new DOMParser().parseFromString('<!DOCTYPE html><html><body>' + res.value + '</body></html>', 'text/html');
		var level = src.querySelector('h1') ? 'H1' : src.querySelector('h2') ? 'H2' : '';
		var chapters = [], toc = [], cur = null;
		var start = function (label) {
			cur = document.implementation.createHTMLDocument(label || title || '');
			chapters.push({ id: chapters.length, doc: cur });
			if (label) { toc.push({ label: label, id: chapters.length - 1, subitems: [] }); }
		};
		Array.prototype.slice.call(src.body.childNodes).forEach(function (n) {
			if (!cur || (level && n.nodeName === level)) { start(n.nodeName === level ? n.textContent.trim() : ''); }
			cur.body.appendChild(cur.importNode(n, true));
		});
		if (!chapters.length) { start(''); }
		chapters.forEach(function (c) { c.xhtml = libReaderXhtml(c.doc); delete c.doc; });
		return libReaderEpubFrom(title, 'en', chapters, toc);
	});
}

// libReaderEpubFrom packs XHTML chapters ({id, xhtml}) and a table of
// contents ({label, id, subitems}) into an EPUB 3.
function libReaderEpubFrom(title, lang, chapters, toc) {
	var esc = function (s) { return String(s || '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'); };
	var file = function (id) { return 'c' + id + '.xhtml'; };
	if (!toc.length) { toc = chapters.map(function (c, i) { return { label: String(i + 1), id: c.id, subitems: [] }; }); }
	var navList = function (items) {
		return '<ol>' + items.map(function (it) {
			return '<li><a href="' + file(it.id) + '">' + esc(it.label || '·') + '</a>' + (it.subitems && it.subitems.length ? navList(it.subitems) : '') + '</li>';
		}).join('') + '</ol>';
	};
	var zip = new JSZip();
	zip.file('mimetype', 'application/epub+zip', { compression: 'STORE' });
	zip.file('META-INF/container.xml', '<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">' +
		'<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>');
	zip.file('OEBPS/content.opf', '<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">' +
		'<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">converted</dc:identifier><dc:title>' + esc(title) + '</dc:title>' +
		'<dc:language>' + esc(lang) + '</dc:language><meta property="dcterms:modified">2000-01-01T00:00:00Z</meta></metadata><manifest>' +
		'<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>' +
		chapters.map(function (c) { return '<item id="c' + c.id + '" href="' + file(c.id) + '" media-type="application/xhtml+xml"/>'; }).join('') +
		'</manifest><spine>' + chapters.map(function (c) { return '<itemref idref="c' + c.id + '"/>'; }).join('') + '</spine></package>');
	zip.file('OEBPS/nav.xhtml', '<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">' +
		'<head><title>' + esc(title) + '</title></head><body><nav epub:type="toc">' + navList(toc) + '</nav></body></html>');
	chapters.forEach(function (c) { zip.file('OEBPS/' + file(c.id), c.xhtml); });
	return zip.generateAsync({ type: 'arraybuffer' });
}

// ---- PDF ----

function libReaderOpenPdf(url, at) {
	var st = libReaderState;
	return libReaderPdfLib().then(function (pdfjs) {
		return pdfjs.getDocument({ url: url, withCredentials: true, isEvalSupported: false,
			standardFontDataUrl: '/static/js/pdfjs/standard_fonts/' }).promise;
	}).then(function (doc) {
		if (libReaderState !== st) { doc.destroy(); return; }
		st.doc = doc; st.pages = doc.numPages;
		st.fit = libReaderPref('fit', 'page');
		var area = document.getElementById('libReaderArea');
		area.innerHTML = '<div class="lib-reader-page h-100 w-100 overflow-auto d-flex"><div class="m-auto d-flex">' +
			'<canvas class="shadow-sm" style="background:#fff"></canvas><canvas class="shadow-sm d-none" style="background:#fff"></canvas></div></div>';
		var box = area.firstChild;
		box.addEventListener('click', function (e) {
			var r = box.getBoundingClientRect();
			libReaderTap(e.clientX - r.left, r.width, e);
		});
		box.addEventListener('touchstart', function (e) { st.touch = e.changedTouches[0].screenX; }, { passive: true });
		box.addEventListener('touchend', function (e) { libReaderSwipe(e.changedTouches[0].screenX); });
		doc.getOutline().then(function (outline) { libReaderToc(libReaderPdfToc(doc, outline || [], 0)); }).catch(function () {});
		return st.shown.then(function () {
			return libReaderPdfPage(at > 0 && at < 0.95 ? Math.min(Math.max(Math.round(at * st.pages), 1), st.pages) : 1);
		});
	});
}

// libReaderPdfToc flattens the PDF's outline (three levels) into entries
// that jump to their page.
function libReaderPdfToc(doc, items, level) {
	var out = [];
	items.forEach(function (it) {
		out.push({ label: it.title, level: level, go: function () {
			var dest = typeof it.dest === 'string' ? doc.getDestination(it.dest) : Promise.resolve(it.dest);
			dest.then(function (d) { return d ? doc.getPageIndex(d[0]) : Promise.reject(); })
				.then(function (i) { libReaderPdfPage(i + 1); }).catch(function () {});
		} });
		if (it.items && it.items.length && level < 2) { out = out.concat(libReaderPdfToc(doc, it.items, level + 1)); }
	});
	return out;
}

// libReaderPdfPage shows page n (in two-page view the pair it is in: 1,
// 2-3, 4-5, ...), fitted to the whole page or the width, sharp on
// high-density screens.
function libReaderPdfPage(n) {
	var st = libReaderState;
	if (!st || !st.doc) { return Promise.resolve(); }
	n = Math.min(Math.max(n, 1), st.pages);
	var two = libReaderSpread('pdf');
	if (two && n > 1 && n % 2 === 1) { n--; }
	var last = two && n > 1 ? Math.min(n + 1, st.pages) : n;
	st.page = n; st.last = last;
	st.pct = n / st.pages;
	libReaderShow(last > n ? _tf('Pages %d–%d of %d', n, last, st.pages) : _tf('Page %d of %d', n, st.pages), st.pct);
	libReaderSave(false);
	var nums = last > n ? [n, last] : [n];
	return libReaderBusy(Promise.all(nums.map(function (i) { return st.doc.getPage(i); })).then(function (pages) {
		if (libReaderState !== st || st.page !== n) { return; }
		var box = document.querySelector('#libReaderArea .lib-reader-page'), canvases = box.querySelectorAll('canvas');
		var bases = pages.map(function (p) { return p.getViewport({ scale: 1 }); }), pad = 16;
		if (box.clientWidth <= pad || box.clientHeight <= pad) { return; } // not laid out (yet): the resize draws it
		var width = bases.reduce(function (w, b) { return w + b.width; }, 0), height = Math.max.apply(null, bases.map(function (b) { return b.height; }));
		var scale = (box.clientWidth - pad) / width;
		if (st.fit !== 'width') { scale = Math.min(scale, (box.clientHeight - pad) / height); }
		var ratio = window.devicePixelRatio || 1;
		(st.tasks || []).forEach(function (t) { t.cancel(); });
		canvases[1].classList.toggle('d-none', pages.length < 2);
		st.tasks = pages.map(function (page, i) {
			var vp = page.getViewport({ scale: scale }), canvas = canvases[i];
			canvas.width = Math.floor(vp.width * ratio); canvas.height = Math.floor(vp.height * ratio);
			canvas.style.width = Math.floor(vp.width) + 'px'; canvas.style.height = Math.floor(vp.height) + 'px';
			return page.render({ canvasContext: canvas.getContext('2d'), viewport: vp, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : null });
		});
		box.scrollTop = 0;
		return Promise.all(st.tasks.map(function (t) { return t.promise; })).catch(function () {});
	}));
}

function libReaderToggleFit() {
	var st = libReaderState;
	if (!st || !st.doc) { return; }
	st.fit = st.fit === 'width' ? 'page' : 'width';
	libReaderSetPref('fit', st.fit);
	libReaderPdfPage(st.page);
}

// ---- Turning pages ----

function libReaderTurn(dir) {
	var st = libReaderState;
	if (!st) { return; }
	if (st.rendition) { libReaderNav(function () { return dir < 0 ? st.rendition.prev() : st.rendition.next(); }); }
	if (st.doc) { libReaderPdfPage(dir < 0 ? st.page - 1 : st.last + 1); }
}

function libReaderSeekTo(share) {
	var st = libReaderState;
	if (!st) { return; }
	if (st.rendition && st.book && st.book.locations.length()) { libReaderNav(function () { return st.rendition.display(st.book.locations.cfiFromPercentage(share)); }); }
	if (st.doc) { libReaderPdfPage(Math.max(1, Math.round(share * st.pages))); }
}

// libReaderTap turns the page on a tap on its left or right third; links
// and selected text are left alone.
function libReaderTap(x, width, e) {
	if (!width || (e.target && e.target.closest && e.target.closest('a'))) { return; }
	var sel = e.view && e.view.getSelection ? e.view.getSelection() : window.getSelection();
	if (sel && String(sel).length) { return; }
	if (x < width * 0.3) { libReaderTurn(-1); } else if (x > width * 0.7) { libReaderTurn(1); }
}

function libReaderSwipe(endX) {
	var st = libReaderState;
	if (!st || st.touch === undefined) { return; }
	var dx = endX - st.touch;
	st.touch = undefined;
	if (Math.abs(dx) > 50) { libReaderTurn(dx < 0 ? 1 : -1); }
}

function libReaderKey(e) {
	if (!libReaderState || !document.getElementById('libReader').classList.contains('show')) { return; }
	if (e.target && /^(INPUT|SELECT|TEXTAREA)$/.test(e.target.tagName)) { return; }
	if (e.key === 'ArrowLeft' || e.key === 'PageUp' || (e.key === ' ' && e.shiftKey)) { libReaderTurn(-1); }
	if (e.key === 'ArrowRight' || e.key === 'PageDown' || (e.key === ' ' && !e.shiftKey)) { libReaderTurn(1); }
}

function libReaderFullscreen() {
	var modal = document.getElementById('libReader');
	if (document.fullscreenElement) { document.exitFullscreen(); } else if (modal.requestFullscreen) { modal.requestFullscreen(); }
}

document.addEventListener('keyup', libReaderKey);
// ---- Page width ----

// libReaderApplyWidth gives the page the chosen width (0: all there is);
// the turn buttons beside it take the rest.
function libReaderApplyWidth() {
	var w = parseInt(libReaderPref('width', '0'), 10) || 0, area = document.getElementById('libReaderArea');
	area.style.flex = w ? '0 1 ' + w + 'px' : '1 1 auto';
	document.getElementById('libReaderBody').classList.toggle('lib-reader-narrow', w > 0);
}

// libReaderRelayout lays the book out again at the page's new width.
function libReaderRelayout() {
	var st = libReaderState;
	if (!st) { return; }
	if (st.rendition) { libReaderNav(function () { return st.rendition.resize(); }); }
	if (st.doc) { libReaderPdfPage(st.page); }
}

function libReaderSetWidth(w) {
	libReaderSetPref('width', Math.round(w));
	libReaderApplyWidth();
	libReaderRelayout();
}

// libReaderGripStart drags a grip: the page keeps its middle and gets
// twice the distance from it to the pointer, at least 320 pixels; the full
// width when dragged to the window's edge.
function libReaderGripStart(e) {
	if (e.button !== 0) { return; }
	e.preventDefault();
	var grip = e.currentTarget, body = document.getElementById('libReaderBody'), area = document.getElementById('libReaderArea');
	var r = body.getBoundingClientRect(), mid = r.left + r.width / 2, w = 0;
	grip.setPointerCapture(e.pointerId);
	grip.classList.add('active');
	area.style.pointerEvents = 'none'; // the book's iframes would take the pointer
	var move = function (ev) {
		w = Math.max(320, Math.abs(ev.clientX - mid) * 2);
		if (w >= r.width - 80) { w = 0; }
		area.style.flex = w ? '0 1 ' + w + 'px' : '1 1 auto';
		body.classList.toggle('lib-reader-narrow', w > 0);
	};
	var end = function () {
		grip.removeEventListener('pointermove', move);
		grip.removeEventListener('pointerup', end);
		grip.removeEventListener('pointercancel', end);
		grip.classList.remove('active');
		area.style.pointerEvents = '';
		libReaderSetWidth(w);
	};
	grip.addEventListener('pointermove', move);
	grip.addEventListener('pointerup', end);
	grip.addEventListener('pointercancel', end);
}

window.addEventListener('resize', function () {
	var st = libReaderState;
	if (!st || !st.doc) { return; }
	clearTimeout(st.resize);
	st.resize = setTimeout(function () { libReaderPdfPage(st.page); }, 200);
});
window.addEventListener('pagehide', function () { libReaderSave(true, true); });
document.getElementById('libReader').addEventListener('hidden.bs.modal', function () {
	var st = libReaderState;
	libReaderSave(true);
	if (document.fullscreenElement) { document.exitFullscreen(); }
	if (st && st.book) { st.book.destroy(); }
	if (st && st.doc) { st.doc.destroy(); }
	libReaderState = null;
	document.getElementById('libReaderArea').innerHTML = '';
	// A load the closed book left running never ends: start the next at 0.
	libReaderLoads = 0;
	document.getElementById('libReaderBusy').classList.add('d-none');
});
`

// readFrom is where to open a book the account read the share c of (from
// the start when it finished it).
func readFrom(c float64) float64 {
	if c >= database.Watched {
		return 0
	}

	return c
}

// libFirstReadButton opens the first file of a book the reader can show.
func libFirstReadButton(files []libFile, it *libItem) gomponents.Node {
	for fileIndex := range files {
		f := files[fileIndex]
		if readerKind(f.Location) != "" {
			return libReadButton(f.ID, f.Location, it.Title, readFrom(it.Watched[f.ID]), false)
		}
	}

	return nil
}
