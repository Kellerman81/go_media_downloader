package spotify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchTracks(t *testing.T) {
	tokens := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if id, secret, ok := r.BasicAuth(); !ok || id != "cid" || secret != "sec" {
				if r.FormValue("client_id") != "cid" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)

					return
				}
			}

			tokens++

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":3600}`))
		case "/v1/search":
			if r.Header.Get("Authorization") != "Bearer tok" ||
				r.URL.Query().Get("q") != "daft punk one more time" {
				http.Error(w, "bad", http.StatusBadRequest)

				return
			}

			_, _ = w.Write(
				[]byte(
					`{"tracks":{"items":[{"id":"x1","name":"One More Time","duration_ms":320000,"track_number":1,"disc_number":1,
				"artists":[{"name":"Daft Punk"}],"album":{"name":"Discovery","release_date":"2001-03-12","images":[{"url":"http://img/640","width":640}]}}]}}`,
				),
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := NewProviderWithURLs("cid", "sec", srv.URL+"/v1", srv.URL+"/token")

	for range 2 {
		res, err := p.SearchTracks(context.Background(), "daft punk one more time", 5)
		if err != nil {
			t.Fatal(err)
		}

		if len(res) != 1 || res[0].Title != "One More Time" || res[0].Artists[0] != "Daft Punk" ||
			res[0].Album != "Discovery" ||
			res[0].ReleaseYear != 2001 ||
			res[0].CoverURL != "http://img/640" {
			t.Fatalf("result %+v", res)
		}
	}

	if tokens != 1 {
		t.Errorf("%d token requests, want 1 (cached)", tokens)
	}
}
