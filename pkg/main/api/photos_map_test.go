package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/osmtiles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPhotoMap: zoomed out the map has a marker per country, then per
// place, then per small area; a marker's country or area filters the grid
// to its pictures, pictures without a position are never on it.
func TestPhotoMap(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, latitude, longitude, place, country) values
		('Bilder', '/data/Bilder/1.jpg', '', 1, 1, 52.5163, 13.3777, 'Berlin', 'Deutschland'),
		('Bilder', '/data/Bilder/2.jpg', '', 1, 1, 52.5200, 13.4050, 'Berlin', 'Deutschland'),
		('Bilder', '/data/Bilder/3.jpg', '', 1, 1, 48.1374, 11.5755, 'München', 'Deutschland'),
		('Bilder', '/data/Bilder/4.jpg', '', 1, 1, 48.8584, 2.2945, 'Paris', 'France'),
		('Bilder', '/data/Bilder/5.jpg', '', 1, 1, null, null, '', '')`,
	); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.GET("/map", func(c *gin.Context) { setClientSession(c, adminAccess) }, HandlePhotoMap)

	markers := func(zoom, view string) (string, []photoCluster) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/map?"+url.Values{
			"group": {"Bilder"}, "zoom": {zoom}, "view": {view}, "area": {"0,0,1,1"},
		}.Encode(), nil))

		var d struct {
			Level    string
			Clusters []photoCluster
		}
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || w.Code != http.StatusOK {
			t.Fatalf("zoom %s: %d %s", zoom, w.Code, w.Body)
		}

		return d.Level, d.Clusters
	}

	labels := func(cs []photoCluster) map[string]int {
		out := map[string]int{}
		for candidateIndex := range cs {
			c := cs[candidateIndex]
			out[c.Label] = c.Count
		}

		return out
	}

	count := func(v url.Values) int {
		v.Set("group", "Bilder")
		q := photoQueryOf(v)
		q.limitTo(adminAccess)

		return photoCount(q)
	}

	level, cs := markers("3", "")
	if got := labels(
		cs,
	); level != "country" || len(got) != 2 || got["Deutschland"] != 3 ||
		got["France"] != 1 {
		t.Fatalf("countries (%s): %v", level, got)
	}

	for cIndex := range cs {
		c := cs[cIndex]
		if c.Label == "Deutschland" && (c.Country != "Deutschland" || c.Area != "") {
			t.Errorf("country marker = %+v", c)
		}
	}

	if n := count(url.Values{"country": {"Deutschland"}}); n != 3 {
		t.Errorf("country filter: %d", n)
	}

	level, cs = markers("6", "40,-10,60,20")
	if got := labels(cs); level != "place" || len(got) != 3 || got["Berlin"] != 2 {
		t.Fatalf("places (%s): %v", level, got)
	}

	for cIndex2 := range cs {
		c := cs[cIndex2]
		if c.Label == "Berlin" {
			if n := count(url.Values{"area": {c.Area}}); n != 2 {
				t.Errorf("Berlin's area %s: %d pictures", c.Area, n)
			}
		}
	}

	// Close up the two Berlin pictures (about 2 km apart) are apart; out
	// of view nothing.
	if level, cs = markers("15", "52.4,13.2,52.6,13.6"); level != "grid" || len(cs) != 2 {
		t.Errorf("close up (%s): %+v", level, cs)
	}

	if _, cs = markers("15", "10,10,11,11"); len(cs) != 0 {
		t.Errorf("out of view: %+v", cs)
	}

	bads := []string{"1,2,3", "60,0,40,10", "0,0,100,1", "a,b,c,d"}
	for badIndex := range bads {
		bad := bads[badIndex]
		if photoAreaOf(bad) != nil {
			t.Errorf("area %q accepted", bad)
		}
	}

	// Across the date line.
	if a := photoAreaOf(
		"50,170,60,-170",
	); a == nil ||
		count(url.Values{"area": {a.String()}}) != 0 {
		t.Errorf("date line area = %v", a)
	}
}

// TestPhotoTile: tiles come from photo_map_tiles through the cache; a
// refused request (X-Blocked, OpenStreetMap's "Access blocked" picture) is
// no tile and isn't kept; a kept tile is served when the server fails.
func TestPhotoTile(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var down atomic.Bool

	blocked := true
	tiles := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down.Load():
			w.WriteHeader(http.StatusServiceUnavailable)
		case blocked:
			w.Header().Set("X-Blocked", "Access denied")
			_, _ = w.Write([]byte("\x89PNG blocked"))
		default:
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n tile " + r.URL.Path))
		}
	}))
	defer tiles.Close()

	cache := t.TempDir()
	cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
	cfg.General.CoverCacheDir = filepath.Join(cache, "covers")
	cfg.General.PhotoMapTiles = tiles.URL + "/t/{z}/{x}/{y}.png"
	useTestConfig(t, cfg)

	r := gin.New()
	r.GET("/tile/:z/:x/:y", HandlePhotoTile)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w
	}

	if w := get("/tile/3/9/1.png"); w.Code != http.StatusNotFound {
		t.Errorf("outside the map: %d", w.Code)
	}

	if w := get("/tile/3/2/1.png"); w.Code != http.StatusBadGateway {
		t.Errorf("blocked: %d %q", w.Code, w.Body)
	}

	if files, _ := filepath.Glob(
		filepath.Join(cache, "photos", "tiles", "*", "3", "2", "1.png"),
	); len(
		files,
	) != 0 {
		t.Errorf("blocked tile kept: %v", files)
	}

	blocked = false

	if w := get(
		"/tile/3/2/1.png",
	); w.Code != http.StatusOK ||
		!strings.HasSuffix(w.Body.String(), "tile /t/3/2/1.png") ||
		w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("tile: %d %q %s", w.Code, w.Body, w.Header().Get("Content-Type"))
	}

	// Old enough to load again, but the server fails: the kept one.
	files, _ := filepath.Glob(filepath.Join(cache, "photos", "tiles", "*", "3", "2", "1.png"))
	if len(files) != 1 {
		t.Fatalf("kept: %v", files)
	}

	old := time.Now().Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(files[0], old, old)
	down.Store(true)

	if w := get(
		"/tile/3/2/1.png",
	); w.Code != http.StatusOK ||
		!strings.HasSuffix(w.Body.String(), "tile /t/3/2/1.png") {
		t.Errorf("stale: %d %q", w.Code, w.Body)
	}

	// It is loaded again in the background once the server answers.
	waitTile := func(done func() bool) bool {
		for range 200 {
			if done() {
				return true
			}

			time.Sleep(10 * time.Millisecond)
		}

		return false
	}
	idle := func() bool { _, running := photoTileRefreshing.Load(files[0]); return !running }

	if !waitTile(idle) {
		t.Fatal("the refresh doesn't end")
	}

	down.Store(false)

	if w := get("/tile/3/2/1.png"); w.Code != http.StatusOK {
		t.Errorf("stale, server back: %d", w.Code)
	}

	if !waitTile(func() bool {
		fi, err := os.Stat(files[0])

		return err == nil && time.Since(fi.ModTime()) < time.Hour && idle()
	}) {
		t.Error("an old tile isn't loaded again")
	}
}

// TestPhotoTileServers: the configured tile server alone; without one
// OpenStreetMap's, then the fallback, and only the fallback for a while
// after OpenStreetMap's refused.
func TestPhotoTileServers(t *testing.T) {
	cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
	useTestConfig(t, cfg)

	defer photoTileDefaultBlocked.Store(0)

	photoTileDefaultBlocked.Store(0)

	if got := photoTileServers(); len(got) != 2 || got[0] != "" || got[1] != osmtiles.FallbackURL {
		t.Errorf("default = %q", got)
	}

	photoTileDefaultBlocked.Store(time.Now().Add(time.Hour).Unix())

	if got := photoTileServers(); len(got) != 1 || got[0] != osmtiles.FallbackURL {
		t.Errorf("blocked = %q", got)
	}

	cfg.General.PhotoMapTiles = "https://tiles.example.org/{z}/{x}/{y}.png"
	useTestConfig(t, cfg)

	if got := photoTileServers(); len(got) != 1 || got[0] != cfg.General.PhotoMapTiles {
		t.Errorf("configured = %q", got)
	}
}
