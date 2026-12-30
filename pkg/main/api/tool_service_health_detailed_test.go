package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestIndexerDetailedChecks(t *testing.T) {
	var searchAnswer string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" || r.URL.Query().Get("apikey") != "secret" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		switch r.URL.Query().Get("t") {
		case "caps":
			_, _ = w.Write([]byte(`<caps><server title="Mock Indexer"/><searching>
				<search available="yes"/><tv-search available="yes"/><movie-search available="no"/></searching>
				<categories><category id="2000" name="Movies"/><category id="5000" name="TV"/></categories></caps>`))
		case "search":
			_, _ = w.Write([]byte(searchAnswer))
		}
	}))
	defer srv.Close()

	idx := &config.IndexersConfig{Name: "mock", URL: srv.URL + "/", Apikey: "secret"}

	searchAnswer = `<rss><channel><item><title>a</title></item><item><title>b</title></item></channel></rss>`

	var s ServiceInfo
	if err := indexerDetailedChecks(context.Background(), &s, idx); err != nil {
		t.Fatal(err)
	}

	wants := []string{
		"Server: Mock Indexer",
		"Searches: search, tv-search",
		"Categories: 2",
		`Search "test": 2 results`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !slices.Contains(s.Checks, want) {
			t.Errorf("missing %q in %q", want, s.Checks)
		}
	}

	searchAnswer = `<error code="100" description="Incorrect user credentials"/>`

	s = ServiceInfo{}
	if err := indexerDetailedChecks(context.Background(), &s, idx); err == nil ||
		!strings.Contains(err.Error(), "Incorrect user credentials") {
		t.Fatalf("error answer: %v", err)
	}

	idx.Apikey = "wrong"
	if err := indexerDetailedChecks(context.Background(), &ServiceInfo{}, idx); err == nil ||
		!strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("wrong key: %v", err)
	}
}

func TestMaskAPIKey(t *testing.T) {
	if got := maskAPIKey(
		`Get "https://x/api?apikey=demo&t=caps": no such host`,
		"demo",
	); strings.Contains(
		got,
		"demo",
	) {
		t.Fatal(got)
	}

	if got := maskAPIKey("unchanged", ""); got != "unchanged" {
		t.Fatal(got)
	}
}
