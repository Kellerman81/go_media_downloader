package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Light and dark mode. The choice is kept in the account's settings
// ("theme": light, dark, auto) and mirrored in the gmd_theme cookie, which
// the page head reads before anything is drawn: every page (also the admin
// pages built without the account) starts in the right colors.

var themes = []string{"light", "dark", "auto"}

// accountSettingAllowed reports whether a page may set the setting key to
// value (/account/setting).
func accountSettingAllowed(key, value string) bool {
	if savedViewKey(key) {
		_, err := url.ParseQuery(value)

		return err == nil && len(value) <= 2000
	}

	if ok, known := preferenceAllowed(key, value); known {
		return ok
	}

	switch key {
	case "theme":
		return slices.Contains(themes, value)
	case "lang":
		return value == "auto" || languageNames[value] != ""
	case settingUpscaleVideo:
		h, err := strconv.Atoi(value)
		return value == "" || (err == nil && slices.Contains(upscaleHeights(), h))

	case settingUpscaleAudio,
		settingQualityAuto,
		settingQualitySmall,
		settingTracksAuto,
		settingSuggestions:
		return value == "" || value == "1"
	case settingAudioLang, settingSubLang:
		return value == "" || config.LanguageNames[value] != ""
	case settingSubColor, settingSubSize, settingSubPos, settingSubBurn:
		return subSettingAllowed(key, value)
	case settingWatchedGroups:
		return value == "" || value == "1" || value == "0"
	case settingMessagesRead:
		n, err := strconv.ParseUint(value, 10, 32)
		return err == nil && n > 0

	case settingSubMode:
		return value == "" || slices.Contains(subModes, value)
	case settingPlayerSize:
		return value == "" || slices.Contains(playerSizes, value)
	case settingSkipIntro, settingPhotoStopped, settingPhotoFull, database.NotePrivateSetting:
		return value == "" || value == "1"
	case settingQualityInternet, settingQualityHome:
		return value == "" ||
			slices.ContainsFunc(
				videoProfiles(),
				func(vp videoProfile) bool { return vp.Name == value },
			)
	}

	return false
}

// themeHeadScript sets the color mode from the cookie before the first
// paint: data-bs-theme on <html>, which AdminKit's app.css has both modes
// for. gmdSetTheme switches and stores a theme.
const themeHeadScript = `(function () {
	var mq = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
	// Without a chosen theme: light, or what the page asks for (the public
	// pages follow the system: data-gmd-theme-default="auto").
	var cur = function () { var m = /(?:^|; )gmd_theme=(\w+)/.exec(document.cookie); return m ? m[1] : (document.documentElement.getAttribute('data-gmd-theme-default') || 'light'); };
	window.gmdThemeApply = function (t) {
		var dark = t === 'dark' || (t === 'auto' && mq && mq.matches);
		var root = document.documentElement;
		root.setAttribute('data-bs-theme', dark ? 'dark' : 'light');
		// AdminKit's own color mode (its "auto" follows the system) keeps
		// to the account's choice.
		try { localStorage.setItem('adminkit_config_colorMode', t); } catch (e) {}
		root.setAttribute('data-gmd-dark', dark ? '1' : '0');
		root.setAttribute('data-gmd-theme', t);
		document.querySelectorAll('[data-gmd-theme-pick]').forEach(function (b) {
			b.classList.toggle('active', b.getAttribute('data-gmd-theme-pick') === t);
		});
	};
	window.gmdThemeCookie = function (t) {
		document.cookie = 'gmd_theme=' + t + '; max-age=31536000; path=/; SameSite=Lax';
		gmdThemeApply(t);
	};
	window.gmdSetTheme = function (t) {
		gmdThemeCookie(t);
		if (window.gmdSettings) { window.gmdSettings.theme = t; }
		var tok = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		fetch('/account/setting', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ key: 'theme', value: t }),
			headers: { 'X-CSRF-Token': tok ? decodeURIComponent(tok[1]) : '' } }).catch(function () {});
	};
	// gmdSetSetting stores one account setting; also in gmdSettings, which
	// the player saves as a whole.
	// gmdMediaError reports a media error the page saw (media logs).
	window.gmdMediaError = function (area, kind, id, msg) {
		var tok = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		fetch('/account/media-error', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ area: area, kind: kind || '', id: String(id || ''), message: msg || '' }),
			headers: { 'X-CSRF-Token': tok ? decodeURIComponent(tok[1]) : '' } }).catch(function () {});
	};
	window.gmdSetSetting = function (k, v) {
		if (window.gmdSettings) { window.gmdSettings[k] = v; }
		var tok = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		return fetch('/account/setting', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ key: k, value: v }),
			headers: { 'X-CSRF-Token': tok ? decodeURIComponent(tok[1]) : '' } });
	};
	// The filters, sort and view of a Library, Photos or Games grid are kept
	// per group in the account (view_<page>_<group>); opening the page with
	// only the group brings them back.
	document.addEventListener('htmx:afterRequest', function (e) {
		var d = e.detail, page = d && d.target && { libGrid: 'lib', phGrid: 'photos', gmGrid: 'games' }[d.target.id];
		if (!page || !d.successful || !d.xhr || !d.xhr.responseURL || (d.requestConfig || {}).verb !== 'get') { return; }
		var p = new URL(d.xhr.responseURL).searchParams, g = p.get('group');
		if (!g) { return; }
		['group', 'page', 'seed', 'csrf_token'].forEach(function (k) { p.delete(k); });
		var key = 'view_' + page + '_' + g, v = p.toString();
		if (window.gmdSettings && (window.gmdSettings[key] || '') === v) { return; }
		window.gmdSetSetting(key, v).catch(function () {});
	});
	// gmdResetGrid reloads a Library, Photos or Games grid (form formID,
	// saved view page) with the search, filters and sort cleared; only the
	// keep parameters stay. The saved view is cleared first, or opening the
	// page with only the group would bring the old filters back.
	window.gmdResetGrid = function (formID, page, keep) {
		var f = document.getElementById(formID), p = new URLSearchParams(), g = '';
		['group'].concat(keep).forEach(function (k) {
			var el = f.querySelector('[name="' + k + '"]:checked') || f.querySelector('input[type="hidden"][name="' + k + '"]');
			if (!el || el.value === '' || el.value === '0') { return; }
			if (k === 'group') { g = el.value; } else { p.set(k, el.value); }
		});
		var go = function () {
			var q = new URLSearchParams(p);
			if (g) { q.set('group', g); }
			location.href = location.pathname + (q.toString() ? '?' + q.toString() : '');
		};
		if (!g || !window.gmdSetSetting) { go(); return; }
		window.gmdSetSetting('view_' + page + '_' + g, p.toString()).then(go, go);
	};
	// gmdMbarCount shows on a filter bar's phone Filter button (form.gmd-mbar,
	// filterBarToggles) how many filters are set: the named fields in its
	// .gmd-mf parts (and data-gmd-extra) with a value other than "", "all"
	// or their default (data-gmd-defaults: name=value,...), less
	// data-gmd-skip (sort order, grouping).
	window.gmdMbarCount = function (form) {
		var badge = form.querySelector('.gmd-mf-count');
		if (!badge) { return; }
		var skip = (form.dataset.gmdSkip || '').split(','), extra = (form.dataset.gmdExtra || '').split(','), set = {};
		var defaults = (form.dataset.gmdDefaults || '').split(',');
		Array.prototype.forEach.call(form.elements, function (el) {
			if (!el.name || el.disabled || skip.indexOf(el.name) >= 0) { return; }
			if (!el.closest('.gmd-mf') && extra.indexOf(el.name) < 0) { return; }
			if ((el.type === 'checkbox' || el.type === 'radio') && !el.checked) { return; }
			if (el.value === '' || el.value === 'all' || defaults.indexOf(el.name + '=' + el.value) >= 0) { return; }
			set[el.name] = true;
		});
		var n = Object.keys(set).length;
		badge.textContent = n;
		badge.classList.toggle('d-none', n === 0);
	};
	var gmdMbarAll = function () { document.querySelectorAll('form.gmd-mbar').forEach(window.gmdMbarCount); };
	document.addEventListener('change', function (e) {
		var f = e.target.closest && e.target.closest('form.gmd-mbar');
		if (f) { setTimeout(function () { window.gmdMbarCount(f); }, 0); }
	});
	document.addEventListener('htmx:afterSwap', gmdMbarAll);
	if (document.readyState === 'loading') { document.addEventListener('DOMContentLoaded', gmdMbarAll); } else { gmdMbarAll(); }
	window.gmdSetLang = function (l) {
		if (window.gmdSettings) { window.gmdSettings.lang = l; }
		var tok = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		fetch('/account/setting', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ key: 'lang', value: l }),
			headers: { 'X-CSRF-Token': tok ? decodeURIComponent(tok[1]) : '' } })
			.then(function () { location.reload(); }).catch(function () {});
	};
	gmdThemeApply(cur());
	if (mq && mq.addEventListener) { mq.addEventListener('change', function () { if (cur() === 'auto') { gmdThemeApply('auto'); } }); }
	document.addEventListener('DOMContentLoaded', function () {
		gmdThemeApply(cur());
		var lang = (window.gmdSettings && window.gmdSettings.lang) || 'auto';
		document.querySelectorAll('[data-gmd-lang-pick]').forEach(function (b) {
			b.classList.toggle('active', b.getAttribute('data-gmd-lang-pick') === lang);
		});
	});
})();`

// themeSyncScript takes the account's stored theme over into this browser
// (another browser may have changed it).
const themeSyncScript = `if (window.gmdSettings && /^(light|dark|auto)$/.test(window.gmdSettings.theme || '') &&
	document.documentElement.getAttribute('data-gmd-theme') !== window.gmdSettings.theme) { gmdThemeCookie(window.gmdSettings.theme); }`

// themeHead is AdminKit's stylesheet and the script that sets the color
// mode.
func themeHead() gomponents.Node {
	return gomponents.Group([]gomponents.Node{
		html.Link(html.Rel("stylesheet"), html.Href("/static/css/app.css")),
		html.Script(gomponents.Raw(themeHeadScript + "\n" + trJS)),
	})
}

// themeDarkCSS fixes what AdminKit's dark mode leaves light (Bootstrap's
// "subtle" colors) and two player details; everything else follows
// data-bs-theme. It follows addCSS in the head.
const themeDarkCSS = `
/* AdminKit's dark mode keeps Bootstrap's light "subtle" colors (the open
   accordion section, bg-*-subtle, text-*-emphasis): mixed from the theme
   colors instead. */
[data-bs-theme=dark] {
	--bs-primary-bg-subtle: color-mix(in srgb, var(--bs-primary) 16%, var(--bs-body-bg));
	--bs-primary-border-subtle: color-mix(in srgb, var(--bs-primary) 45%, var(--bs-body-bg));
	--bs-primary-text-emphasis: color-mix(in srgb, var(--bs-primary) 65%, #fff);
	--bs-secondary-bg-subtle: color-mix(in srgb, var(--bs-secondary) 16%, var(--bs-body-bg));
	--bs-secondary-border-subtle: color-mix(in srgb, var(--bs-secondary) 45%, var(--bs-body-bg));
	--bs-secondary-text-emphasis: color-mix(in srgb, var(--bs-secondary) 65%, #fff);
	--bs-success-bg-subtle: color-mix(in srgb, var(--bs-success) 16%, var(--bs-body-bg));
	--bs-success-border-subtle: color-mix(in srgb, var(--bs-success) 45%, var(--bs-body-bg));
	--bs-success-text-emphasis: color-mix(in srgb, var(--bs-success) 65%, #fff);
	--bs-info-bg-subtle: color-mix(in srgb, var(--bs-info) 16%, var(--bs-body-bg));
	--bs-info-border-subtle: color-mix(in srgb, var(--bs-info) 45%, var(--bs-body-bg));
	--bs-info-text-emphasis: color-mix(in srgb, var(--bs-info) 65%, #fff);
	--bs-warning-bg-subtle: color-mix(in srgb, var(--bs-warning) 16%, var(--bs-body-bg));
	--bs-warning-border-subtle: color-mix(in srgb, var(--bs-warning) 45%, var(--bs-body-bg));
	--bs-warning-text-emphasis: color-mix(in srgb, var(--bs-warning) 65%, #fff);
	--bs-danger-bg-subtle: color-mix(in srgb, var(--bs-danger) 16%, var(--bs-body-bg));
	--bs-danger-border-subtle: color-mix(in srgb, var(--bs-danger) 45%, var(--bs-body-bg));
	--bs-danger-text-emphasis: color-mix(in srgb, var(--bs-danger) 65%, #fff);
	--bs-light-bg-subtle: var(--bs-tertiary-bg);
	--bs-dark-bg-subtle: var(--bs-secondary-bg);
}
/* The player dock's shadow is too weak on a dark page. */
[data-gmd-dark="1"] .lp-dock { box-shadow: 0 -4px 16px rgba(0, 0, 0, .5); }
/* !important: the video has Bootstrap's bg-black. */
[data-gmd-dark="1"] .lp-media video { background-color: #000 !important; }
`

// themeStyle is themeDarkCSS for the head (after addCSS).
func themeStyle() gomponents.Node {
	return html.StyleEl(gomponents.Raw(themeDarkCSS))
}

// themeMenuItems are the theme choices of the account menu.
func themeMenuItems() gomponents.Node {
	item := func(t, icon, label string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class("dropdown-item"),
			html.Data("gmd-theme-pick", t),
			gomponents.Attr("onclick", logger.JoinStrings("gmdSetTheme('", t, "')")),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2"))),
			gomponents.Text(label),
		)
	}

	// The pages are translated on the server: a new language reloads.
	lang := func(l, label string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class("dropdown-item"),
			html.Data("gmd-lang-pick", l),
			gomponents.Attr("onclick", logger.JoinStrings("gmdSetLang('", l, "')")),
			html.I(html.Class("fa-solid fa-language me-2")),
			gomponents.Text(label),
		)
	}

	langs := make([]gomponents.Node, 0, 1+len(languages))

	langs = append(langs, lang("auto", t("Like the browser")))

	items := languages
	for itemIndex := range items {
		l := items[itemIndex]

		langs = append(langs, lang(l, languageNames[l]))
	}

	return gomponents.Group([]gomponents.Node{
		html.Div(html.Class("dropdown-divider")),
		html.H6(html.Class("dropdown-header"), gomponents.Text(t("Appearance"))),
		item("light", "fa-sun", t("Light")),
		item("dark", "fa-moon", t("Dark")),
		item("auto", "fa-circle-half-stroke", t("Like the system")),
		html.Div(html.Class("dropdown-divider")),
		html.H6(
			html.Class("dropdown-header"),
			html.Title(t("Also the language of your mails and push messages")),
			gomponents.Text(t("Language")),
		),
		gomponents.Group(langs),
		html.Div(html.Class("dropdown-divider")),
	})
}

// HandleAccountSetting stores one setting of the account
// (/account/setting: key, value).
func HandleAccountSetting(c *gin.Context) {
	key, value := c.PostForm("key"), c.PostForm("value")
	if !accountSettingAllowed(key, value) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown setting or value"})

		return
	}

	if err := database.SetUserSetting(new(accName(accessOf(c))), &key, &value); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.Status(http.StatusNoContent)
}

// savedViewPages are the pages whose grid state an account keeps per group.
var savedViewPages = []string{"lib", "photos", "games"}

// savedViewKey reports whether key holds the saved grid state of a page's
// group (view_lib_movie_EN).
func savedViewKey(key string) bool {
	items := savedViewPages
	for itemIndex := range items {
		p := items[itemIndex]
		if rest, ok := strings.CutPrefix(
			key,
			logger.JoinStrings("view_", p, "_"),
		); ok && rest != "" &&
			len(rest) <= 200 {
			return true
		}
	}

	return false
}

// lastGridView is the account's saved state of a page's group (page: lib,
// photos, games) when the request names nothing but the group, with the
// group set; false: open as requested.
func lastGridView(c *gin.Context, page, group string) (url.Values, bool) {
	if group == "" {
		return nil, false
	}

	for queryKey := range c.Request.URL.Query() {
		if queryKey != "group" {
			return nil, false
		}
	}

	saved, err := url.ParseQuery(
		database.GetUserSetting(
			new(accName(accessOf(c))),
			new(logger.JoinStrings("view_", page, "_", group)),
		),
	)
	if err != nil || len(saved) == 0 {
		return nil, false
	}

	saved.Set("group", group)
	saved.Del("page")

	return saved, true
}
