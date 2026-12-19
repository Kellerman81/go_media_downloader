package trakt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

// TestWatchedHistory: the watched movies and episodes are read with the
// token, and marking sends movies and episodes grouped by show and season,
// historyBatch per request.
func TestWatchedHistory(t *testing.T) {
	var posts []map[string]any

	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		switch r.URL.Path {
		case "/sync/watched/movies":
			_, _ = w.Write(
				[]byte(`[{"plays":1,"movie":{"ids":{"trakt":1,"imdb":"tt0078748","tmdb":348}}}]`),
			)
		case "/sync/watched/shows":
			_, _ = w.Write(
				[]byte(
					`[{"show":{"ids":{"trakt":2,"tvdb":555,"imdb":"tt1"}},"seasons":[{"number":1,"episodes":[{"number":1},{"number":2}]}]}]`,
				),
			)
		case "/sync/history":
			b, _ := io.ReadAll(r.Body)

			var body map[string]any
			_ = json.Unmarshal(b, &body)
			posts = append(posts, body)

			_, _ = w.Write([]byte(`{"added":{"movies":1,"episodes":2}}`))
		}
	})

	_ = p.SetToken(
		&apiexternal_v2.OAuthToken{AccessToken: "tok", Expiry: time.Now().Add(24 * time.Hour)},
	)

	got, err := p.GetWatched(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 3 || got[0].IMDB != "tt0078748" || got[0].Episode || !got[2].Episode ||
		got[2].TVDB != 555 ||
		got[2].Number != 2 {
		t.Fatalf("watched: %+v", got)
	}

	items := []WatchedItem{
		{IMDB: "tt0078748", TMDB: 348},
		{Episode: true, TVDB: 555, Season: 1, Number: 1},
		{Episode: true, TVDB: 555, Season: 1, Number: 2},
	}
	for historyBatchIndex := range historyBatch {
		items = append(items, WatchedItem{TMDB: 1000 + historyBatchIndex})
	}

	added, err := p.AddToHistory(context.Background(), items)
	if err != nil || len(posts) != 2 || added != 6 {
		t.Fatalf("added %d in %d requests: %v", added, len(posts), err)
	}

	shows, _ := posts[0]["shows"].([]any)
	if len(shows) != 1 {
		t.Fatalf("episodes not grouped by show: %v", posts[0]["shows"])
	}

	seasons, _ := shows[0].(map[string]any)["seasons"].([]any)
	if eps, _ := seasons[0].(map[string]any)["episodes"].([]any); len(seasons) != 1 ||
		len(eps) != 2 {
		t.Errorf("episodes not grouped by season: %v", seasons)
	}
}
