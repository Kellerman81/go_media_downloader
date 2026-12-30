package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// refuseAll answers every request with 401.
type refuseAll struct{}

func (refuseAll) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusUnauthorized, Body: http.NoBody, Header: http.Header{}, Request: r,
	}, nil
}

// TestProviderKeys: keys entered on the TMDB and Trakt pages are checked,
// saved and used; refused ones aren't saved, secrets don't get to the page.
func TestProviderKeys(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		gin.SetMode(gin.TestMode)
		useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

		oldTMDB, oldTrakt := providers.GetTMDB(), providers.GetTrakt()

		t.Cleanup(func() {
			providers.SetTMDB(oldTMDB)
			providers.SetTrakt(oldTrakt)
		})

		r := gin.New()
		r.GET(tmdbAuthPath, adminPageTMDBAuth)
		r.POST(tmdbAuthPath, HandleTMDBAuth)
		r.GET(traktAuthPath, adminPageTraktAuth)
		r.POST(traktAuthPath, HandleTraktAuth)
		r.GET(traktCallbackPath, HandleTraktAuthCallback)

		do := func(method, path string, form url.Values) (string, string) {
			req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			loc, _ := url.QueryUnescape(w.Header().Get("Location"))

			return loc, w.Body.String()
		}
		save := func(path string, kv ...string) (string, string) {
			form := url.Values{"action": {"save_keys"}}
			for i := 0; i < len(kv); i += 2 {
				form.Set(kv[i], kv[i+1])
			}

			return do(http.MethodPost, path, form)
		}
		general := config.GetSettingsGeneral

		// TMDB: refused, short key, token.
		const token = "eyJhbGci.payload.signature"

		http.DefaultClient.Transport = refuseAll{}
		t.Cleanup(func() { http.DefaultClient.Transport = nil })

		if _, body := save(tmdbAuthPath, "tmdb_key", token); !strings.Contains(body, "Not saved") ||
			general().TheMovieDBApiKey != "" {
			t.Errorf("refused key: saved %q", general().TheMovieDBApiKey)
		}

		if _, body := save(traktAuthPath, "trakt_client_id", "id1", "trakt_client_secret", "sec1",
			"trakt_redirect_url", "http://h/cb"); !strings.Contains(body, "Not saved") ||
			!strings.Contains(body, `value="id1"`) || general().TraktClientID != "" {
			t.Error("refused client ID: saved, or not kept in the form")
		}

		http.DefaultClient.Transport = nil

		if loc, _ := save(tmdbAuthPath, "tmdb_key", "0123abcd"); !strings.Contains(loc, "short API Key") {
			t.Errorf("short key: %s", loc)
		}

		if loc, _ := save(tmdbAuthPath, "tmdb_key", " Bearer "+token+"\n"); !strings.Contains(loc, "kind=success") ||
			general().TheMovieDBApiKey != token {
			t.Errorf("token: %s, saved %q", loc, general().TheMovieDBApiKey)
		}

		if _, body := do(http.MethodGet, tmdbAuthPath, nil); strings.Contains(body, token) {
			t.Error("the TMDB page shows the token")
		}

		// Trakt: the suggested address, saving, keeping the secret.
		if _, body := do(http.MethodGet, traktAuthPath, nil); !strings.Contains(
			body, `value="http://example.com/admin/traktauth/callback"`) {
			t.Error("no callback address suggested")
		}

		if _, body := save(traktAuthPath, "trakt_client_id", "id1", "trakt_redirect_url", "http://h/cb"); !strings.Contains(
			body, "client secret") || general().TraktClientID != "" {
			t.Error("saved without a secret")
		}

		if loc, _ := save(traktAuthPath, "trakt_client_id", "id1", "trakt_client_secret", "sec1",
			"trakt_redirect_url", "http://h/cb"); !strings.Contains(loc, "kind=success") {
			t.Fatalf("Trakt not saved: %s", loc)
		}

		if loc, _ := save(traktAuthPath, "trakt_client_id", "id1", "trakt_client_secret", "",
			"trakt_redirect_url", "http://h/cb2"); !strings.Contains(loc, "kind=success") ||
			general().TraktClientSecret != "sec1" || general().TraktRedirectUrl != "http://h/cb2" {
			t.Errorf("secret not kept: %s", loc)
		}

		if _, body := do(http.MethodGet, traktAuthPath, nil); strings.Contains(body, "sec1") {
			t.Error("the Trakt page shows the secret")
		}

		if cnt, _ := os.ReadFile(config.Configfile); !strings.Contains(string(cnt), token) ||
			!strings.Contains(string(cnt), "sec1") {
			t.Error("keys not in the config file")
		}

		// The callback takes a code once, with the state of the last URL.
		u, err := url.Parse(traktAuthURL())
		if err != nil || u.Query().Get("client_id") != "id1" || u.Query().Get("redirect_uri") != "http://h/cb2" {
			t.Fatalf("authorization URL %v: %v", u, err)
		}

		back := traktCallbackPath + "?code=c&state="
		if loc, _ := do(http.MethodGet, back+"other", nil); !strings.Contains(loc, "No approval") || traktToken() != nil {
			t.Errorf("wrong state: %s", loc)
		}

		if loc, _ := do(http.MethodGet, back+u.Query().Get("state"), nil); !strings.Contains(loc, "Trakt is authorized") ||
			traktToken() == nil {
			t.Errorf("callback: %s", loc)
		}

		if loc, _ := do(http.MethodGet, back+u.Query().Get("state"), nil); !strings.Contains(loc, "No approval") {
			t.Errorf("state used twice: %s", loc)
		}
	})
}

// TestTraktAuthStatus: a stored token alone doesn't count as authenticated.
func TestTraktAuthStatus(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

		old := providers.GetTrakt()

		t.Cleanup(func() { providers.SetTrakt(old) })
		t.Cleanup(func() { http.DefaultClient.Transport = nil })

		check := func(name string, ok bool, badge string) {
			t.Helper()

			if got := traktAuthStatus(t.Context()); got.ok != ok || got.badge != badge {
				t.Errorf("%s: %+v", name, got)
			}
		}
		stored := func(refresh string, expiry time.Time) {
			_ = providers.GetTrakt().SetToken(&apiexternal_v2.OAuthToken{
				AccessToken: "a", RefreshToken: refresh, Expiry: expiry,
			})
		}
		past, future := time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)

		providers.RegisterTrakt("", "", 1, 10, false, 3, "")
		check("no token", false, "Not authenticated")
		stored("r", future)
		check("no application", false, "Not working")

		g := config.GetSettingsGeneral()

		oldID, oldSecret, oldURL := g.TraktClientID, g.TraktClientSecret, g.TraktRedirectUrl

		t.Cleanup(func() { g.TraktClientID, g.TraktClientSecret, g.TraktRedirectUrl = oldID, oldSecret, oldURL })

		g.TraktClientID, g.TraktClientSecret, g.TraktRedirectUrl = "id", "sec", "http://h/cb"

		check("valid", true, "Authenticated")
		stored("", past)
		check("expired, not renewable", false, "Expired")
		stored("r", past)
		check("expired, renewed", true, "Authenticated")

		if !traktToken().IsValid() {
			t.Error("the token was not renewed")
		}

		http.DefaultClient.Transport = refuseAll{}

		check("refused", false, "Refused")
	})
}

func TestTraktCodeOf(t *testing.T) {
	for raw, want := range map[string]string{
		" abc123 ": "abc123",
		"http://localhost:9090/?code=abc123&state=x": "abc123",
	} {
		if got := traktCodeOf(raw); got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}
}
