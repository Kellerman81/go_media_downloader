package nzbget

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestNzbgetPriority(t *testing.T) {
	for in, want := range map[int]int{-2: -100, -1: -50, 0: 0, 1: 50, 2: 100, 900: 900, -100: -100} {
		if got := nzbgetPriority(in); got != want {
			t.Errorf("nzbgetPriority(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestEditQueueFalseIsError(t *testing.T) {
	var gotPriority float64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.nzb" {
			_, _ = w.Write([]byte("<nzb/>"))
			return
		}

		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		switch req.Method {
		case "editqueue":
			_, _ = w.Write([]byte(`{"result":false}`))
		case "append":
			gotPriority, _ = req.Params[3].(float64)
			_, _ = w.Write([]byte(`{"result":7}`))
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	p, err := NewProvider(u.Hostname(), port, "", "", false, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := p.PauseTorrent(context.Background(), "42"); err == nil {
		t.Error("PauseTorrent: expected error for result false")
	}

	if err := p.RemoveTorrent(context.Background(), "42", false); err == nil {
		t.Error("RemoveTorrent: expected error for result false")
	}

	id, err := p.AddNZBExtended(context.Background(), srv.URL+"/a.nzb", "", "n", 1, false)
	if err != nil || id != 7 {
		t.Fatalf("AddNZBExtended = %d, %v", id, err)
	}

	if gotPriority != 50 {
		t.Errorf("append priority = %v, want 50", gotPriority)
	}
}

func TestNzbgetCategoryDir(t *testing.T) {
	opts := map[string]string{
		"maindir": "/downloads", "destdir": "${MainDir}/completed",
		"category1.name": "Movies", "category1.destdir": "${DestDir}/Film",
		"category2.name": "Series", "category2.destdir": "",
	}

	for _, tc := range []struct{ category, want string }{
		{"movies", "/downloads/completed/Film"},
		{"Series", "/downloads/completed/Series"}, // AppendCategoryDir is on by default
		{"", "/downloads/completed"},
	} {
		if got := nzbgetCategoryDir(opts, tc.category); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.category, got, tc.want)
		}
	}

	opts["appendcategorydir"] = "no"
	if got := nzbgetCategoryDir(opts, "Series"); got != "/downloads/completed" {
		t.Errorf("without AppendCategoryDir: %q", got)
	}
}

// TestAddNZBAcceptsAnyType: the NZB is fetched accepting any type, as
// NZBHydra2 answers a JSON-only Accept with HTTP 406.
func TestAddNZBAcceptsAnyType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/getnzb/api/1" {
			if accept := r.Header.Get("Accept"); accept == "application/json" {
				w.WriteHeader(http.StatusNotAcceptable)
				_, _ = w.Write([]byte(`{"status":406,"message":"No acceptable representation"}`))

				return
			}

			w.Header().Set("Content-Type", "application/x-nzb")
			_, _ = w.Write([]byte("<nzb/>"))

			return
		}

		_, _ = w.Write([]byte(`{"result":9}`))
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	p, err := NewProvider(u.Hostname(), port, "", "", false, "")
	if err != nil {
		t.Fatal(err)
	}

	if id, err := p.AddNZBExtended(context.Background(), srv.URL+"/getnzb/api/1", "", "n", 0, false); err != nil || id != 9 {
		t.Fatalf("AddNZBExtended = %d, %v", id, err)
	}
}

func TestRejectedNZBLinksDoNotBlockNZBGet(t *testing.T) {
	indexer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rejected" {
			http.Error(w, "Request rejected", http.StatusForbidden)
			return
		}

		_, _ = w.Write([]byte("<nzb/>"))
	}))
	defer indexer.Close()

	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		switch req.Method {
		case "version":
			_, _ = w.Write([]byte(`{"result":"26.3"}`))
		case "append":
			_, _ = w.Write([]byte(`{"result":7}`))
		default:
			http.Error(w, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer rpc.Close()

	u, _ := url.Parse(rpc.URL)
	port, _ := strconv.Atoi(u.Port())
	p, err := NewProvider(u.Hostname(), port, "", "", false, "")
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	for range 6 {
		err := p.AddNZB(ctx, indexer.URL+"/rejected", "", 0)
		if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
			t.Fatalf("AddNZB for rejected link returned %v, want HTTP 403", err)
		}
	}

	if err := p.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection after rejected links: %v", err)
	}

	id, err := p.AddNZBExtended(ctx, indexer.URL+"/valid", "", "valid", 0, false)
	if err != nil || id != 7 {
		t.Fatalf("AddNZBExtended for valid link = %d, %v, want 7, nil", id, err)
	}
}
