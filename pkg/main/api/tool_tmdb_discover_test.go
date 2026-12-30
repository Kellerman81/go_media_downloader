package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// TestTmdbDiscoverHandlers: the builder's lookup, names and preview answer
// from TMDb for admins, refuse others and say when there is no TMDb key.
func TestTmdbDiscoverHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{ProviderKeys: config.ProviderKeys{TheMovieDBApiKey: "key"}},
		Media:   config.MediaConfig{Movies: mediaGroup("EN")},
	})

	var discover string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/3/search/person":
			_, _ = w.Write(
				[]byte(
					`{"results":[{"id":31,"name":"Tom Hanks","known_for_department":"Acting"}]}`,
				),
			)
		case "/3/company/4056":
			_, _ = w.Write([]byte(`{"name":"Example Pictures"}`))
		case "/3/discover/movie":
			discover = r.URL.Query().Get("with_genres") + " " + r.URL.Query().Get("with_companies")
			_, _ = w.Write(
				[]byte(
					`{"page":1,"total_pages":1,"total_results":1,"results":[{"id":5,"title":"A Movie","release_date":"2024-05-01"}]}`,
				),
			)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	old := providers.GetTMDB()
	t.Cleanup(func() { providers.SetTMDB(old) })

	call := func(h gin.HandlerFunc, target string, admin bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		if admin {
			asAdmin(c)
		} else {
			asUser(c, "user")
		}

		c.Request = httptest.NewRequest(http.MethodGet, target, nil)
		h(c)

		return w
	}

	providers.SetTMDB(nil)

	if w := call(
		HandleTmdbDiscoverLookup,
		"/?kind=person&q=x",
		true,
	); w.Code != http.StatusServiceUnavailable {
		t.Errorf("without a provider: %d", w.Code)
	}

	providers.SetTMDB(tmdb.NewProviderWithConfig(
		base.ClientConfig{
			BaseURL:          srv.URL + "/3",
			RateLimitCalls:   100,
			RateLimitSeconds: 1,
		},
		"key",
	))

	if w := call(
		HandleTmdbDiscoverLookup,
		"/?kind=person&q=tom",
		false,
	); w.Code != http.StatusForbidden {
		t.Errorf("non-admin: %d", w.Code)
	}

	var people []tmdb.NamedID

	w := call(HandleTmdbDiscoverLookup, "/?kind=person&q=tom", true)
	if err := json.Unmarshal(
		w.Body.Bytes(),
		&people,
	); err != nil || len(people) != 1 ||
		people[0].ID != 31 {
		t.Errorf("lookup = %s", w.Body)
	}

	w = call(HandleTmdbDiscoverNames, "/?kind=company&ids=4056,x,99", true)
	if got := strings.TrimSpace(w.Body.String()); got != `{"4056":"Example Pictures"}` {
		t.Errorf("names = %s", got)
	}

	w = call(HandleTmdbDiscoverPreview, "/?type=movie&params="+
		"sort_by%3Dprimary_release_date.desc%26with_companies%3D4056%26with_genres%3D10749%7C35", true)
	if !strings.Contains(w.Body.String(), `"total":1`) ||
		!strings.Contains(w.Body.String(), `"title":"A Movie","year":2024`) {
		t.Errorf("preview = %s", w.Body)
	}

	if discover != "10749|35 4056" {
		t.Errorf("discover asked with %q", discover)
	}
}
