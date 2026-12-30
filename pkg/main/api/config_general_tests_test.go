package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestGeneralTests: the wizard's service tests are found by their General
// fields, and the handler tests with the posted (unsaved) value.
func TestGeneralTests(t *testing.T) {
	items := []string{
		"TheMovieDBApiKey",
		"OmdbAPIKey",
		"TraktClientID",
		"PlexServerURL",
		"PlexToken",
		"JellyfinToken",
		"EmbyServerURL",
		"HeadlessChromeURL",
		"WhisperURL",
		"PhotoAIURL",
		"KaraokeSeparationURL",
		"IGDBClientSecret",
		"OpenSubtitlesPassword",
		"ScreenScraperUser",
		"TheGamesDBKey",
		"ThePornDBAPIKey",
	}
	for itemIndex := range items {
		f := items[itemIndex]
		if generalTests()[f] == nil {
			t.Errorf("no test for %s", f)
		}
	}

	if generalFieldAddon("TheMovieDBApiKey") == nil || generalFieldAddon("WorkerFiles") != nil {
		t.Error("addons")
	}

	if s := renderComponentToString(
		renderFormGroup("general", nil, nil, "UploadDir", "folderpath", "", nil),
	); !strings.Contains(
		s,
		`gmdPathBrowse(&#34;general_UploadDir&#34;)`,
	) {
		t.Errorf("upload_dir without folder browser: %s", s)
	}

	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("pong"))
	}))
	defer ai.Close()

	post := func(form url.Values) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/admin/configtest/general",
			strings.NewReader(form.Encode()),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		HandleGeneralSettingTest(c)

		return w.Body.String()
	}

	if out := post(
		url.Values{"test": {"PhotoAIURL"}, "general_PhotoAIURL": {ai.URL + "/"}},
	); !strings.Contains(
		out,
		"text-success",
	) {
		t.Errorf("reachable: %s", out)
	}

	if out := post(
		url.Values{"test": {"PhotoAIURL"}, "general_PhotoAIURL": {"http://127.0.0.1:1"}},
	); !strings.Contains(
		out,
		"text-danger",
	) {
		t.Errorf("unreachable: %s", out)
	}

	if out := post(
		url.Values{"test": {"EmbyToken"}},
	); !strings.Contains(
		out,
		"enter the address and the token",
	) {
		t.Errorf("empty: %s", out)
	}
}
