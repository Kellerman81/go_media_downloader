package nzbget

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

func TestNzbgetPriority(t *testing.T) {
	for in, want := range map[int]int{-2: -100, -1: -50, 0: 0, 1: 50, 2: 100, 900: 900, -100: -100} {
		if got := nzbgetPriority(in); got != want {
			t.Errorf("nzbgetPriority(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestEditQueueFalseIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":false}`))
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
}

func TestNzbgetCategoryDir(t *testing.T) {
	opts := map[string]string{
		"maindir": "/downloads", "destdir": "${MainDir}/completed",
		"category1.name": "Movies", "category1.destdir": "${DestDir}/Film",
		"category2.name": "Series", "category2.destdir": "",
	}

	tcs := []struct{ category, want string }{
		{"movies", "/downloads/completed/Film"},
		{"Series", "/downloads/completed/Series"}, // AppendCategoryDir is on by default
		{"", "/downloads/completed"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := nzbgetCategoryDir(opts, tc.category); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.category, got, tc.want)
		}
	}

	opts["appendcategorydir"] = "no"
	if got := nzbgetCategoryDir(opts, "Series"); got != "/downloads/completed" {
		t.Errorf("without AppendCategoryDir: %q", got)
	}
}

func TestAddNZBDelegatesURLFetch(t *testing.T) {
	indexer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("Go Media Downloader fetched the NZB")
		http.Error(w, "Request rejected", http.StatusForbidden)
	}))
	defer indexer.Close()

	link := indexer.URL + "/getnzb/api/1?apikey=test&token=x%2By"
	tcs := []struct {
		name, filename string
	}{
		{"", ""},
		{"Release", "Release.nzb"},
		{"Release.nzb", "Release.nzb"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		t.Run(tc.name, func(t *testing.T) {
			rpc := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req jsonRPCRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
						http.Error(w, "invalid RPC request", http.StatusBadRequest)
						return
					}

					switch req.Method {
					case "append":
						want := []any{
							tc.filename,
							link,
							"tv",
							float64(50),
							false,
							true,
							"",
							float64(0),
							"SCORE",
							nil,
						}
						if !reflect.DeepEqual(req.Params, want) {
							t.Errorf("append params = %#v, want %#v", req.Params, want)
						}
						_, _ = w.Write([]byte(`{"result":7}`))
					case "listgroups":
						_, _ = w.Write([]byte(`{"result":[]}`))
					case "history":
						_, _ = w.Write(
							[]byte(
								`{"result":[{"NZBID":7,"Name":"Release","Status":"FAILURE/FETCH"},{"NZBID":8,"Name":"Skipped","Status":"WARNING/SKIPPED"}]}`,
							),
						)
					default:
						t.Errorf("unexpected RPC method %q", req.Method)
						http.Error(w, "unexpected method", http.StatusBadRequest)
					}
				}),
			)
			defer rpc.Close()

			u, _ := url.Parse(rpc.URL)
			port, _ := strconv.Atoi(u.Port())
			p, err := NewProvider(u.Hostname(), port, "", "", false, "")
			if err != nil {
				t.Fatal(err)
			}

			id, err := p.AddNZBURL(t.Context(), link, "tv", tc.name, 1, true)
			if err != nil || id != "7" {
				t.Fatalf("AddNZBURL = %q, %v, want 7, nil", id, err)
			}

			states, err := p.DownloadStates(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if state := states[id]; state.State != apiexternal_v2.DownloadFailed ||
				state.Message != "NZBGet: FAILURE/FETCH" {
				t.Errorf("fetch failure state = %+v", state)
			}

			if state := states["8"]; state.State != apiexternal_v2.DownloadFailed ||
				state.Message != "NZBGet: WARNING/SKIPPED" {
				t.Errorf("skipped URL state = %+v", state)
			}
		})
	}
}
