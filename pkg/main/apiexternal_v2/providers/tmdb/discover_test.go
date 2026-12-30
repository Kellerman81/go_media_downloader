package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
)

// TestDiscoverLookups: the search, genre and name lookups ask the right
// endpoints and read their answers; unknown kinds are refused unasked.
func TestDiscoverLookups(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/3/search/company":
			if r.URL.Query().Get("query") != "Lucasfilm Ltd" {
				t.Errorf("query = %q", r.URL.Query().Get("query"))
			}

			_, _ = w.Write(
				[]byte(`{"results":[{"id":1,"name":"Lucasfilm Ltd.","origin_country":"US"}]}`),
			)
		case "/3/genre/tv/list":
			_, _ = w.Write([]byte(`{"genres":[{"id":10759,"name":"Action & Adventure"}]}`))
		case "/3/network/213":
			_, _ = w.Write([]byte(`{"id":213,"name":"Netflix"}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := NewProviderWithConfig(
		base.ClientConfig{BaseURL: srv.URL + "/3", RateLimitCalls: 100, RateLimitSeconds: 1},
		"key",
	)
	ctx := context.Background()

	got, err := p.SearchDiscoverIDs(ctx, "company", "Lucasfilm Ltd")
	if err != nil || len(got) != 1 || got[0].ID != 1 || got[0].Extra != "US" {
		t.Errorf("company search = %+v, %v", got, err)
	}

	genres, err := p.Genres(ctx, "tv")
	if err != nil || len(genres) != 1 || genres[0].Name != "Action & Adventure" {
		t.Errorf("genres = %+v, %v", genres, err)
	}

	if name, err := p.DiscoverName(ctx, "network", 213); err != nil || name != "Netflix" {
		t.Errorf("network name = %q, %v", name, err)
	}

	if _, err := p.SearchDiscoverIDs(ctx, "genre", "x"); err == nil {
		t.Error("unknown search kind accepted")
	}

	if _, err := p.DiscoverName(ctx, "movie", 1); err == nil {
		t.Error("unknown name kind accepted")
	}
}
