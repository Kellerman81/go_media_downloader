package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/screenscraper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	tpdb "github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theporndb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Test buttons of the General page: each tests a service with the
// values typed into the form, before they are saved.

// generalTest tests a setting; v gives a General field's value in the form.
type generalTest func(ctx context.Context, v func(field string) string) (bool, string)

// generalTests are the tests by General field name (struct field).
var generalTests = sync.OnceValue(func() map[string]generalTest {
	tests := make(map[string]generalTest)

	// The setup wizard's service tests, found by the field each one sets.
	fields := make(map[string]string)
	items := wizardServices

	for itemIndex := range items {
		s := items[itemIndex]
		if f := wizardServiceField(s); f != "" {
			fields[s.key] = f
		}
	}

	values := wizardServices
	for valueIndex := range values {
		s := values[valueIndex]
		test := s.test

		if s.testWith != "" {
			entries := wizardServices
			for entryIndex := range entries {
				o := entries[entryIndex]
				if o.key == s.testWith {
					test = o.test
				}
			}
		}

		if test == nil || fields[s.key] == "" {
			continue
		}

		tests[fields[s.key]] = func(ctx context.Context, v func(string) string) (bool, string) {
			return test(ctx, func(key string) string { return v(fields[key]) })
		}
	}

	reach := func(field, path string) generalTest {
		return func(ctx context.Context, v func(string) string) (bool, string) {
			u := strings.TrimRight(v(field), "/")
			if u == "" {
				return false, "enter the address first"
			}

			status, msg := probeURL(ctx, logger.JoinStrings(u, path))

			return status != connError, msg
		}
	}

	tests["WhisperURL"] = reach("WhisperURL", "")
	tests["PhotoAIURL"] = reach("PhotoAIURL", "/ping")
	tests["KaraokeSeparationURL"] = reach("KaraokeSeparationURL", "")
	tests["HeadlessChromeURL"] = func(ctx context.Context, v func(string) string) (bool, string) {
		u := strings.TrimRight(v("HeadlessChromeURL"), "/")
		if u == "" {
			return false, "enter the address first"
		}

		// The DevTools endpoint answers over HTTP on the same host and port.
		u = strings.Replace(strings.Replace(u, "wss://", "https://", 1), "ws://", "http://", 1)
		if i := strings.Index(u, "/devtools"); i > 0 {
			u = u[:i]
		}

		status, msg := probeURL(ctx, logger.JoinStrings(u, "/json/version"))

		return status != connError, msg
	}

	emby := func(ctx context.Context, v func(string) string) (bool, string) {
		if v("EmbyServerURL") == "" || v("EmbyToken") == "" {
			return false, "enter the address and the token"
		}

		return wizardHTTPCheck(
			ctx,
			logger.JoinStrings(strings.TrimRight(v("EmbyServerURL"), "/"), "/System/Info"),
			mediaBrowserAuth(v("EmbyToken")),
			nil,
		)
	}

	tests["EmbyServerURL"], tests["EmbyToken"] = emby, emby

	igdbTest := func(ctx context.Context, v func(string) string) (bool, string) {
		if v("IGDBClientID") == "" || v("IGDBClientSecret") == "" {
			return false, "enter the client ID and the secret"
		}

		_, err := igdb.Get(v("IGDBClientID"), v("IGDBClientSecret")).Search(ctx, "test", nil, 1)

		return errResult(err)
	}

	tests["IGDBClientID"], tests["IGDBClientSecret"] = igdbTest, igdbTest

	tests["ThePornDBAPIKey"] = func(ctx context.Context, v func(string) string) (bool, string) {
		if v("ThePornDBAPIKey") == "" {
			return false, "enter the token first"
		}

		_, err := tpdb.SearchSites(ctx, v("ThePornDBAPIKey"), "brazzers")

		return errResult(err)
	}

	tests["TheGamesDBKey"] = func(ctx context.Context, v func(string) string) (bool, string) {
		if v("TheGamesDBKey") == "" {
			return false, "enter the key first"
		}

		_, _, err := thegamesdb.Get(v("TheGamesDBKey")).Allowance(ctx)

		return errResult(err)
	}

	subs := func(ctx context.Context, v func(string) string) (bool, string) {
		if v("OpenSubtitlesAPIKey") == "" {
			return false, "enter the API key first"
		}

		p := opensubtitles.NewProvider(
			base.ClientConfig{APIKey: v("OpenSubtitlesAPIKey"), Timeout: 20 * time.Second},
			v("OpenSubtitlesUser"),
			v("OpenSubtitlesPassword"),
		)

		return errResult(p.Check(ctx))
	}

	tests["OpenSubtitlesAPIKey"], tests["OpenSubtitlesUser"], tests["OpenSubtitlesPassword"] = subs, subs, subs

	ss := func(ctx context.Context, v func(string) string) (bool, string) {
		return errResult(screenscraper.CheckCredentials(ctx, screenscraper.Credentials{
			DevID: v("ScreenScraperDevID"), DevPassword: v("ScreenScraperDevPassword"),
			User: v("ScreenScraperUser"), Password: v("ScreenScraperPassword"),
		}))
	}
	items2 := []string{
		"ScreenScraperDevID",
		"ScreenScraperDevPassword",
		"ScreenScraperUser",
		"ScreenScraperPassword",
	}

	for items2Index := range items2 {
		f := items2[items2Index]

		tests[f] = ss
	}

	return tests
})

// wizardServiceField is the General field a wizard service sets.
func wizardServiceField(s wizardService) string {
	if s.set == nil {
		return ""
	}

	var g config.GeneralConfig

	const marker = "\x00wizard-field\x00"

	s.set(&g, marker)

	items := reflect.VisibleFields(reflect.TypeOf(g))
	for itemIndex := range items {
		f := items[itemIndex]
		if f.Type.Kind() != reflect.String || f.Anonymous {
			continue
		}

		if v := reflect.ValueOf(g).
			FieldByIndex(f.Index); strings.TrimRight(
			v.String(),
			"/",
		) == marker {
			return f.Name
		}
	}

	return ""
}

func errResult(err error) (bool, string) {
	if err != nil {
		return false, err.Error()
	}

	return true, "works"
}

// HandleGeneralSettingTest tests one General setting with the posted form
// values (/admin/configtest/general: test = field name, the form's fields).
func HandleGeneralSettingTest(c *gin.Context) {
	_ = c.Request.ParseForm()

	test := generalTests()[c.PostForm("test")]
	if test == nil {
		c.String(http.StatusBadRequest, "no test for this setting")

		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), wizardTestTimeout)
	defer cancel()

	ok, msg := test(
		ctx,
		func(field string) string { return strings.TrimSpace(c.PostForm(logger.JoinStrings("general_", field))) },
	)
	if ok && msg == "" {
		msg = "works"
	}

	icon, cls := "fa-circle-check", "text-success"
	if !ok {
		icon, cls = "fa-circle-xmark", "text-danger"
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(html.Span(html.Class(cls),
		html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))), gomponents.Text(msg))))
}

// generalFieldAddon is the button next to a General field: a Test for the
// settings with a test (folder fields get the browser from their type).
func generalFieldAddon(name string) gomponents.Node {
	if generalTests()[name] == nil {
		return nil
	}

	return html.Button(
		html.Class("btn btn-outline-info"),
		html.Type("button"),
		html.Title("Tests the service with the values in this form (also before saving)"),
		gomponents.Attr(
			"onclick",
			logger.JoinStrings("gmdTestSetting(this, ", string(jsonValue(name)), ")"),
		),
		html.I(html.Class("fa-solid fa-plug-circle-check me-1")),
		gomponents.Text("Test"),
	)
}

// generalTestScript posts the form with the field to test and shows the
// answer below the field.
const generalTestScript = `function gmdTestSetting(btn, field) {
	var form = btn.closest('form'), group = btn.closest('.form-group');
	var out = group.querySelector('.gmd-test-result');
	if (!out) { out = document.createElement('div'); out.className = 'gmd-test-result small mt-1'; group.appendChild(out); }
	out.innerHTML = '<span class="spinner-border spinner-border-sm me-1"></span>Testing…';
	var data = new FormData(form); data.set('test', field);
	var m = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie), token = m ? decodeURIComponent(m[1]) : '';
	data.set('csrf_token', token);
	fetch('/admin/configtest/general', { method: 'POST', body: new URLSearchParams(data), credentials: 'same-origin', headers: { 'X-CSRF-Token': token } })
		.then(function (r) { return r.text(); })
		.then(function (t) { out.innerHTML = t; })
		.catch(function (e) { out.textContent = e.message; });
}`

// pathBrowserScript carries a version, so a browser that keeps the script
// loads it again after a change.
const pathBrowserScript = "/static/js/path-browser.js?v=2"

// fileBrowseAddon is the button that picks a file of the configured paths
// for the field; picking one also ticks the checkboxes of these names.
func fileBrowseAddon(fieldName string, tick ...string) gomponents.Node {
	return gomponents.Group{
		html.Button(
			html.Class("btn btn-outline-secondary"),
			html.Type("button"),
			gomponents.Attr(
				"onclick",
				logger.JoinStrings(
					"gmdFileBrowse(", jsString(fieldName), ", ", string(jsonValue(tick)), ")",
				),
			),
			html.I(html.Class("fa-solid fa-folder-tree me-1")),
			gomponents.Text("Browse…"),
		),
		html.Script(html.Src(pathBrowserScript)),
	}
}

func pathBrowseAddon(fieldName string) gomponents.Node {
	return gomponents.Group{
		html.Button(
			html.Class("btn btn-outline-secondary"),
			html.Type("button"),
			gomponents.Attr(
				"onclick",
				logger.JoinStrings("gmdPathBrowse(", jsString(fieldName), ")"),
			),
			html.I(html.Class("fa-solid fa-folder-tree me-1")),
			gomponents.Text("Browse…"),
		),
		html.Script(html.Src(pathBrowserScript)),
	}
}

// mediaBrowserAuth are the headers a Jellyfin or Emby server reads the API
// key from: Jellyfin 12 only Authorization, older Emby only X-Emby-Token.
func mediaBrowserAuth(key string) map[string]string {
	return map[string]string{
		"Authorization": logger.JoinStrings(`MediaBrowser Token="`, key, `"`),
		"X-Emby-Token":  key,
		"Accept":        "application/json",
	}
}
