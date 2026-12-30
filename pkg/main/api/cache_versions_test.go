package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/gin-gonic/gin"
)

func TestCachePlayerVersions(test *testing.T) {
	root := test.TempDir()
	write := func(name, data string) {
		test.Helper()

		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			test.Fatal(err)
		}
	}

	write("boxedwine/"+games.BoxedwineVersion+"/.complete", "")
	write("scummvm/current", "0123456789ab\n")
	write("scummvm/0123456789ab/scummvm.wasm", "cached")
	write("jellyfin-web-10.0.0/index.html", "old cached version")
	write("jellyfin-web-"+jfVersion+"/index.html", "configured cached version")
	write("emulatorjs/"+games.EJSVersion+"/cores/core.wasm", "partial cache")
	write("emulatorjs/temp/loader.js", "non-release")

	versions := (cacheDirs{root: root}).versions()
	wantList := []string{games.BoxedwineVersion, "0123456789ab", "10.0.0, " + jfVersion, ""}
	for elementIndex := range wantList {
		if versions[elementIndex].cached != wantList[elementIndex] {
			test.Errorf(
				"%s cache versions = %q, want %q",
				versions[elementIndex].label,
				versions[elementIndex].cached,
				wantList[elementIndex],
			)
		}
	}

	tcs := []struct {
		version cacheVersion
		label   string
	}{
		{cacheVersion{configured: "26R1.0", upstream: "26R2"}, "Newer release available"},
		{cacheVersion{configured: "26R1.0", upstream: "26R1"}, "Up to date"},
		{cacheVersion{configured: "10.11.11", upstream: "v12.4"}, "Newer release available"},
		{cacheVersion{configured: "10.11.11", upstream: "v10.11.9"}, "Configured release is newer"},
		{cacheVersion{configured: "4.2.3", upstream: "v4.2.3"}, "Up to date"},
		{
			cacheVersion{buildID: true, cached: "0123456789ab", upstream: "ab0123456789"},
			"Different upstream build available",
		},
		{
			cacheVersion{buildID: true, cached: "0123456789ab", upstream: "0123456789ab"},
			"Up to date",
		},
		{cacheVersion{err: fmt.Errorf("unavailable")}, "Version check failed"},
	}
	for tcIndex := range tcs {
		tc := tcs[tcIndex]
		if _, got := tc.version.status(); got != t(tc.label) {
			test.Errorf("%+v: status = %q, want %q", tc.version, got, tc.label)
		}
	}
}

func TestCacheEmptyRefreshesPlayerVersions(t *testing.T) {
	root := t.TempDir()
	var cfg config.MainConfig
	cfg.General.CoverCacheDir = filepath.Join(root, "covers")
	cfg.Media.Movies = mediaGroup("EN")
	useTestConfig(t, cfg)
	dir := filepath.Join(root, "boxedwine", games.BoxedwineVersion)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, ".complete")
	if err := os.WriteFile(marker, []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodPost,
		"/admin/cache/empty",
		strings.NewReader("folder=boxedwine"),
	)
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	HandleCacheEmpty(c)

	if w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `id="cacheVersions" hx-swap-oob="innerHTML"`) ||
		strings.Contains(
			w.Body.String(),
			"<td>"+games.BoxedwineVersion+"</td><td>"+games.BoxedwineVersion+"</td>",
		) {
		t.Fatalf("cache version refresh: status %d, body %s", w.Code, w.Body)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("cache marker still exists: %v", err)
	}
}

func TestLatestBrowserRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_, _ = fmt.Fprint(w, `{"tag_name":"v4.2.3"}`)
		case "/releases":
			_, _ = fmt.Fprint(w, `[
				{"tag_name":"26R4","prerelease":true,"assets":[{"name":"BoxedwineWeb.zip"}]},
				{"tag_name":"26R3","assets":[{"name":"BoxedwineWindows.zip"}]},
				{"tag_name":"26R2","assets":[{"name":"TinyCore15Wine11.0-web.zip","browser_download_url":"https://github.com/danoon2/Boxedwine/releases/download/26R2/TinyCore15Wine11.0-web.zip"},{"name":"Boxedwine26R2Web.zip","browser_download_url":"https://github.com/danoon2/Boxedwine/releases/download/26R2/Boxedwine26R2Web.zip"}]}
			]`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer server.Close()

	if got, _, err := latestBrowserRelease(
		t.Context(),
		server.URL+"/latest",
		false,
	); got != "v4.2.3" ||
		err != nil {
		t.Fatalf("latest release = %q, %v", got, err)
	}
	if got, asset, err := latestBrowserRelease(
		t.Context(),
		server.URL+"/releases",
		true,
	); got != "26R2" ||
		asset != "https://github.com/danoon2/Boxedwine/releases/download/26R2/Boxedwine26R2Web.zip" ||
		err != nil {
		t.Fatalf("latest web release = %q %q, %v", got, asset, err)
	}
	if _, _, err := latestBrowserRelease(
		t.Context(),
		server.URL+"/unavailable",
		false,
	); err == nil ||
		!strings.Contains(err.Error(), "429") {
		t.Fatalf("rate-limited check = %v", err)
	}
}
