package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestPathBrowse: the folder browser lists a folder's subfolders (not its
// files), sorted, with the parent; a path that doesn't exist shows its
// nearest existing parent.
func TestPathBrowse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	items := []string{"beta", "Alpha", "gamma/deep"}
	for itemIndex := range items {
		d := items[itemIndex]
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	browse := func(p string) pathBrowseResult {
		t.Helper()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?path="+url.QueryEscape(p), nil)
		HandlePathBrowse(c)

		var res pathBrowseResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != http.StatusOK {
			t.Fatalf("browse %s: %d %s", p, w.Code, w.Body)
		}

		return res
	}

	res := browse(dir)
	if res.Path != dir || res.Parent != filepath.Dir(dir) ||
		!slices.Equal(res.Dirs, []string{"Alpha", "beta", "gamma"}) ||
		res.Note != "" {
		t.Errorf("folder: %+v", res)
	}

	res = browse(filepath.Join(dir, "gamma", "missing", "deeper"))
	if res.Path != filepath.Join(dir, "gamma") || !slices.Equal(res.Dirs, []string{"deep"}) ||
		!strings.Contains(res.Note, "doesn't exist") {
		t.Errorf("missing folder: %+v", res)
	}

	if res := browse(""); res.Path != string(filepath.Separator) || res.Parent != "" {
		t.Errorf("root: %+v", res)
	}
}

// TestFileBrowse: the file browser starts with the configured paths, lists
// folders and files in them and nothing outside.
func TestFileBrowse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	movies, other := filepath.Join(dir, "movies"), filepath.Join(dir, "movies-old")

	files := []string{
		filepath.Join(movies, "Dune (2021)", "Dune.mkv"),
		filepath.Join(movies, "b.mkv"),
		filepath.Join(movies, "A.mkv"),
		filepath.Join(other, "secret.txt"),
	}
	for i := range files {
		if err := os.MkdirAll(filepath.Dir(files[i]), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(files[i], []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Paths: []config.PathsConfig{{Name: "movies", Path: movies}},
	})

	browse := func(p, q string) fileBrowseResult {
		t.Helper()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodGet, "/?path="+url.QueryEscape(p)+"&q="+url.QueryEscape(q), nil)
		HandleFileBrowse(c)

		var res fileBrowseResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != http.StatusOK {
			t.Fatalf("browse %s: %d %s", p, w.Code, w.Body)
		}

		return res
	}

	outside := []string{
		"", "The.Matrix.1999.mkv", "/", dir, other, filepath.Join(other, "secret.txt"),
		movies + "/../movies-old",
	}
	for i := range outside {
		res := browse(outside[i], "")
		if res.Path != "" || len(res.Dirs)+len(res.Files) != 0 ||
			!slices.Equal(res.Roots, []fileBrowseRoot{{Name: "movies", Path: movies}}) {
			t.Errorf("%q: %+v, want the configured paths", outside[i], res)
		}
	}

	res := browse(movies, "")
	if res.Path != movies || res.Parent != "" || len(res.Roots) != 0 ||
		!slices.Equal(res.Dirs, []string{"Dune (2021)"}) ||
		!slices.Equal(res.Files, []string{"A.mkv", "b.mkv"}) {
		t.Errorf("configured path: %+v", res)
	}

	if res := browse(movies, "DUNE"); len(res.Dirs) != 1 || len(res.Files) != 0 {
		t.Errorf("filter: %+v", res)
	}

	// The file already in the field opens its folder.
	if res := browse(files[0], ""); res.Path != filepath.Dir(files[0]) ||
		res.Parent != movies || !slices.Equal(res.Files, []string{"Dune.mkv"}) {
		t.Errorf("file: %+v", res)
	}
}
