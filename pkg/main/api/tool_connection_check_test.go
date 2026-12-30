package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestConnectionCheck: list sources that answer are OK, a server error a
// warning, an address nobody answers at an error; folders that exist are
// OK, a missing one an error; the failing ones are listed on top, and
// addresses are shown without their keys.
func TestConnectionCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ok := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		),
	)
	t.Cleanup(ok.Close)

	broken := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		),
	)
	t.Cleanup(broken.Close)

	// A port nothing listens on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	dead := "http://" + ln.Addr().String() + "/list"
	ln.Close()

	dir := t.TempDir()
	missing := filepath.Join(dir, "gone")

	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Lists: []config.ListsConfig{
			{
				ListBaseSettings: config.ListBaseSettings{
					Name:     "good",
					ListType: "rss",
					URL:      ok.URL + "/feed?passkey=SECRET",
					Enabled:  true,
				},
			},
			{
				ListBaseSettings: config.ListBaseSettings{
					Name:     "busy",
					ListType: "rss",
					URL:      broken.URL + "/feed",
					Enabled:  true,
				},
			},
			{
				ListBaseSettings: config.ListBaseSettings{
					Name:     "down",
					ListType: "rss",
					URL:      dead,
					Enabled:  true,
				},
			},
			{ListBaseSettings: config.ListBaseSettings{Name: "off", ListType: "rss", URL: dead}},
		},
		Paths: []config.PathsConfig{
			{Name: "library", Path: filepath.Join(dir, "lib")},
			{Name: "nowhere", Path: missing},
		},
	}
	useTestConfig(t, cfg)
	t.Chdir(t.TempDir())

	results := runConnectionCheck(t.Context())

	got := map[string]connResult{}
	for resultIndex := range results {
		r := results[resultIndex]
		got[r.Area+"/"+r.Name] = r
	}

	for name, want := range map[string]string{
		"Lists/good (rss)": connOK, "Lists/busy (rss)": connWarning, "Lists/down (rss)": connError,
		"Folders/library": connOK, "Folders/nowhere": connError,
	} {
		if got[name].Status != want {
			t.Errorf("%s: %q (%s), want %q", name, got[name].Status, got[name].Message, want)
		}
	}

	if _, ok := got["Lists/off (rss)"]; ok {
		t.Error("disabled list checked")
	}

	if strings.Contains(got["Lists/good (rss)"].Target, "SECRET") {
		t.Errorf("key shown: %s", got["Lists/good (rss)"].Target)
	}

	html := renderComponentToString(renderConnectionCheck(results))
	top := html[:strings.Index(html, "<h6 class=\"mt-4")]

	wants := []string{
		"connections fail",
		"Lists · down (rss)",
		"Folders · nowhere",
		"Lists · busy (rss)",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(top, want) {
			t.Errorf("summary lacks %q", want)
		}
	}

	if strings.Contains(top, "Lists · good") {
		t.Error("working connection in the summary")
	}
}

// TestConnectionFromService: a service without its key is off, not failing.
func TestConnectionFromService(t *testing.T) {
	if r := fromService("Metadata services", ServiceInfo{
		Name: "Discogs", Status: "offline",
		ErrorMessage: "discogs search requires a personal access token (none configured): disabled",
	}); r.Status != connOff {
		t.Errorf("not set up: %+v", r)
	}

	if r := fromService(
		"Metadata services",
		ServiceInfo{Name: "TVDB", Status: "error", ErrorMessage: "HTTP 401"},
	); r.Status != connError {
		t.Errorf("refused: %+v", r)
	}

	if r := fromService(
		"Indexers",
		ServiceInfo{Name: "x", Status: "online", URL: "https://i.example/api?apikey=K"},
	); r.Status != connOK ||
		r.Target != "https://i.example/api" {
		t.Errorf("online: %+v", r)
	}
}
