package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestWebPortalGate: with web_portal_enabled = false the pages are turned
// away, the REST API and the app endpoints are not; with true all pass.
func TestWebPortalGate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, enabled := range []bool{false, true} {
		cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
		cfg.General.WebPortalEnabled = enabled
		useTestConfig(t, cfg)

		r := gin.New()
		r.Use(WebPortalGate)
		r.NoRoute(func(c *gin.Context) { c.Status(http.StatusTeapot) })

		for path, page := range map[string]bool{
			"/": true, "/api/": true, "/api/login": true, "/api/admin/library": true,
			"/api/manage/paths/form": true, "/api/share/abc": true, "/static/js/x.js": true,
			"/api/castcover/t/movie/1/poster/2": true, "/sw.js": true,
			"/api/movies/all/refresh": false, "/api/queue": false, "/jellyfin/System/Info": false,
			"/subsonic/rest/ping": false, "/dav/": false, "/swagger/index.html": false,
			"/api/administrator": false,
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

			if blocked := w.Code == http.StatusForbidden; blocked != (page && !enabled) {
				t.Errorf("enabled=%v %s: %d", enabled, path, w.Code)
			}
		}
	}
}
