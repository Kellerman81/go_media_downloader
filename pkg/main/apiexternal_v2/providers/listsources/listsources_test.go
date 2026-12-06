package listsources

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestListSources: each service's list becomes movies by IMDb id or series
// by TVDB id (Kitsu through its mappings) or title (MyAnimeList), with the
// service's key or login.
func TestListSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/api/v3/movie" && r.Header.Get("X-Api-Key") == "rk":
			_, _ = io.WriteString(w, `[{"title":"Heat","imdbId":"tt0113277"},{"title":"No Id"}]`)
		case r.URL.Path == "/api/v3/series" && r.Header.Get("X-Api-Key") == "sk":
			_, _ = io.WriteString(w, `[{"title":"Breaking Bad","tvdbId":81189}]`)
		case r.URL.Path == "/kitsu/users":
			_, _ = io.WriteString(w, `{"data":[{"id":"77"}]}`)
		case r.URL.Path == "/kitsu/library-entries" && r.URL.Query().Get("filter[userId]") == "77":
			_, _ = io.WriteString(w, `{"data":[
				{"id":"1","type":"libraryEntries","relationships":{"anime":{"data":{"id":"10"}}}},
				{"id":"2","type":"libraryEntries","relationships":{"anime":{"data":{"id":"11"}}}}],
			"included":[
				{"id":"m1","type":"mappings","attributes":{"externalSite":"thetvdb/series","externalId":"81797"}},
				{"id":"10","type":"anime","attributes":{"canonicalTitle":"One Piece"},"relationships":{"mappings":{"data":[{"id":"m0"},{"id":"m1"}]}}},
				{"id":"m0","type":"mappings","attributes":{"externalSite":"myanimelist/anime","externalId":"21"}},
				{"id":"11","type":"anime","attributes":{"canonicalTitle":"Frieren"},"relationships":{"mappings":{"data":[]}}}],
			"links":{}}`)
		case r.URL.Path == "/mal/users/bea/animelist" && r.Header.Get("X-MAL-CLIENT-ID") == "cid":
			_, _ = io.WriteString(
				w,
				`{"data":[{"node":{"title":"Mob Psycho 100 (`+r.URL.Query().
					Get("status")+
					`)"}}],"paging":{}}`,
			)
		case r.URL.Path == "/tvdb/login":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"pin":"1234"`) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"token":"T"}}`)
		case r.URL.Path == "/tvdb/user/favorites" && r.Header.Get("Authorization") == "Bearer T":
			_, _ = io.WriteString(w, `{"data":{"series":[81189,121361]}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	KitsuURL, MyAnimeListURL, TVDBURL = srv.URL+"/kitsu", srv.URL+"/mal", srv.URL+"/tvdb"
	ctx := context.Background()

	if got, err := Radarr(
		ctx,
		srv.URL,
		"rk",
	); err != nil || len(got) != 2 ||
		got[0].ImdbID != "tt0113277" {
		t.Errorf("radarr: %v %+v", err, got)
	}

	if got, err := Sonarr(
		ctx,
		srv.URL+"/",
		"sk",
	); err != nil || len(got) != 1 ||
		got[0].TvdbID != 81189 {
		t.Errorf("sonarr: %v %+v", err, got)
	}

	got, err := Kitsu(ctx, "bea")
	if err != nil || len(got) != 2 || got[0] != (Item{Title: "One Piece", TvdbID: 81797}) ||
		got[1] != (Item{Title: "Frieren"}) {
		t.Errorf("kitsu: %v %+v", err, got)
	}

	if got, err := MyAnimeList(ctx, "cid", "bea"); err != nil || len(got) != 2 ||
		got[0].Title != "Mob Psycho 100 (watching)" || got[1].Title != "Mob Psycho 100 (plan_to_watch)" {
		t.Errorf("myanimelist: %v %+v", err, got)
	}

	if got, err := TVDBFavorites(
		ctx,
		"key",
		"1234",
	); err != nil || len(got) != 2 ||
		got[1].TvdbID != 121361 {
		t.Errorf("tvdb favorites: %v %+v", err, got)
	}

	if _, err := Radarr(ctx, srv.URL, ""); err == nil {
		t.Error("radarr without a key")
	}
}
