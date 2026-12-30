package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

func TestExternalSites(t *testing.T) {
	gin.SetMode(gin.TestMode)

	bin := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(
		bin,
		[]byte(
			"#!/bin/sh\necho '{\"entries\":[{\"url\":\"https://www.youtube.com/watch?v=a1\",\"title\":\"Clip <b>\",\"channel\":\"Chan\",\"duration\":61}]}'\n",
		),
		0o755,
	); err != nil {
		t.Fatal(err)
	}

	group := mediaGroup("EN")
	cfg := config.MainConfig{
		Media: config.MediaConfig{Movies: group},
		Sites: []config.SiteConfig{
			{Name: "Tube", SearchURL: "ytsearch5:{query}", MediaType: "movie", MediaGroup: "EN"},
		},
	}
	cfg.General.YtdlpPath = bin
	useTestConfig(t, cfg)

	r := gin.New()
	r.GET("/admin/sites", ExternalSitesPage)
	r.GET("/admin/sites/search", HandleExternalSitesSearch)
	r.POST("/admin/sites/download", HandleExternalSitesDownload)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w
	}

	post := func(v url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(
			http.MethodPost,
			"/admin/sites/download",
			strings.NewReader(v.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	if w := get(
		"/admin/sites",
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "Tube (movie → EN)") {
		t.Fatalf("page: %d", w.Code)
	}

	w := get("/admin/sites/search?site=tube&q=cats")
	if w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"title":"Clip \u003cb\u003e"`) ||
		!strings.Contains(w.Body.String(), `"by":"Chan"`) {
		t.Fatalf("search: %d %s", w.Code, w.Body)
	}

	if w := get("/admin/sites/search?site=none&q=cats"); w.Code != http.StatusNotFound {
		t.Errorf("unknown site: %d", w.Code)
	}

	if w := post(
		url.Values{"site": {"Tube"}, "result": {`{"url":"file:///etc/passwd","title":"x"}`}},
	); w.Code != http.StatusBadRequest {
		t.Errorf("file URL: %d", w.Code)
	}

	if w := post(url.Values{"site": {"Tube"}, "result": {`{}`}}); w.Code != http.StatusBadRequest {
		t.Errorf("empty result: %d", w.Code)
	}

	// The Library downloads into the entry's group: it must exist.
	if w := post(
		url.Values{
			"site":   {"Tube"},
			"group":  {"Nope"},
			"name":   {"X (2020)"},
			"result": {`{"url":"https://www.youtube.com/watch?v=a1","title":"x"}`},
		},
	); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "doesn't exist") {
		t.Errorf("unknown group: %d %s", w.Code, w.Body)
	}

	// The test group has no import folder.
	if w := post(
		url.Values{
			"site":   {"Tube"},
			"result": {`{"url":"https://www.youtube.com/watch?v=a1","title":"x"}`},
		},
	); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "data_import") {
		t.Errorf("no import folder: %d %s", w.Code, w.Body)
	}
}
