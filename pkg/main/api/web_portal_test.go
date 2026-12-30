package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestWebPortalGate: with web_portal_enabled = false the pages are turned
// away, the REST API and the app endpoints are not; with true all pass.
func TestWebPortalGate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	enabledList := []bool{false, true}
	for enabledIndex := range enabledList {
		cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
		cfg.General.WebPortalEnabled = enabledList[enabledIndex]
		useTestConfig(t, cfg)

		r := gin.New()
		r.Use(WebPortalGate)
		r.NoRoute(func(c *gin.Context) { c.Status(http.StatusTeapot) })

		for path, page := range map[string]bool{
			"/": true, "/api/": false, "/login": true, "/library": true,
			"/admin/manage/paths/form": true, "/share/abc": true, "/static/js/x.js": true,
			"/castcover/t/movie/1/poster/2": true, "/sw.js": true,
			"/api/movies/all/refresh": false, "/api/queue": false, "/jellyfin/System/Info": false,
			"/subsonic/rest/ping": false, "/dav/": false, "/swagger/index.html": false,
			"/api/administrator": false,
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

			if blocked := w.Code == http.StatusForbidden; blocked != (page && !enabledList[enabledIndex]) {
				t.Errorf("enabled=%v %s: %d", enabledList[enabledIndex], path, w.Code)
			}
		}
	}

	// The message asks for a restart unless the config watcher runs.
	cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
	useTestConfig(t, cfg)

	r := gin.New()
	r.Use(WebPortalGate)

	watchingList := []bool{false, true}
	for watchingIndex := range watchingList {
		config.FileWatcherActive.Store(watchingList[watchingIndex])

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/login", nil))

		if restart := strings.Contains(
			w.Body.String(),
			"restart",
		); restart == watchingList[watchingIndex] {
			t.Errorf("watcher=%v: %q", watchingList[watchingIndex], w.Body.String())
		}
	}

	config.FileWatcherActive.Store(false)
}

func TestMovedPagePath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/admin/inbox#inbox-accounts": "/admin/inbox#inbox-accounts",
		"/api/admin":                      "/admin",
		"/api/admin/library?kind=movie":   "/library?kind=movie",
		"/api/admin/photos/albums":        "/photos/albums",
		"/api/admin/account-requests":     "/admin/account-requests",
		"/api/admin/searchdownload":       "/admin/searchdownload",
		"/api/administrator":              "/api/administrator",
		"/library":                        "/library",
		"":                                "",
	} {
		if got := movedPagePath(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// TestOldWebPathRedirect: web addresses from before the pages left /api
// lead to their new place; the REST API and unknown paths stay 404.
func TestOldWebPathRedirect(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.GET("/api/movies/all", func(c *gin.Context) { c.String(http.StatusOK, "api") })
	r.NoRoute(func(c *gin.Context) {
		if !redirectOldWebPath(c) {
			c.Status(http.StatusNotFound)
		}
	})

	items := []struct {
		method, in, want string
		code             int
	}{
		{
			"GET",
			"/api/admin/library?group=movie_EN",
			"/library?group=movie_EN",
			http.StatusMovedPermanently,
		},
		{"GET", "/api/admin/config/general", "/admin/config/general", http.StatusMovedPermanently},
		{"GET", "/api/share/abc123", "/share/abc123", http.StatusMovedPermanently},
		{"GET", "/api/gallery/tok", "/gallery/tok", http.StatusMovedPermanently},
		{
			"GET",
			"/api/public/photos/album/3",
			"/public/photos/album/3",
			http.StatusMovedPermanently,
		},
		{"GET", "/api/login", "/login", http.StatusMovedPermanently},
		{"GET", "/api/", "/", http.StatusMovedPermanently},
		{
			"POST",
			"/api/share/abc123/progress",
			"/share/abc123/progress",
			http.StatusPermanentRedirect,
		},
		{"GET", "/api/movies/all", "", http.StatusOK},
		{"GET", "/api/movies/nothing", "", http.StatusNotFound},
		{"GET", "/api/sharex", "", http.StatusNotFound},
		{"GET", "/api/jellyfin/x", "", http.StatusNotFound},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(c.method, c.in, nil))

		if w.Code != c.code || w.Header().Get("Location") != c.want {
			t.Errorf(
				"%s %s: %d %q, want %d %q",
				c.method,
				c.in,
				w.Code,
				w.Header().Get("Location"),
				c.code,
				c.want,
			)
		}
	}
}
