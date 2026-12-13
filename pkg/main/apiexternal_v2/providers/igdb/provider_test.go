package igdb

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSearch: the token is fetched once and sent with the Client-ID; the
// query asks for the platforms; years and covers are read.
func TestSearch(t *testing.T) {
	tokens := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokens++
			if r.URL.Query().Get("client_secret") != "sec" ||
				r.URL.Query().Get("grant_type") != "client_credentials" {
				http.Error(w, `{"message":"invalid client"}`, http.StatusBadRequest)
				return
			}

			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":5000000}`)
		case "/v4/games":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Client-ID") != "cid" || r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			if !strings.Contains(string(body), `search "Super \"Mario\""`) ||
				!strings.Contains(string(body), "where platforms = (19,58)") {
				http.Error(w, "bad query "+string(body), http.StatusBadRequest)
				return
			}

			_, _ = io.WriteString(
				w,
				`[{"id":1070,"name":"Super Mario World","first_release_date":658972800,"cover":{"image_id":"co8ahb"},"platforms":[19,5]}]`,
			)
		}
	}))
	defer srv.Close()

	TokenURL, APIURL = srv.URL+"/token", srv.URL+"/v4"

	c := &Client{ClientID: "cid", Secret: "sec", HTTP: srv.Client()}

	for range 2 {
		games, err := c.Search(context.Background(), `Super "Mario"`, Platforms["snes"], 10)
		if err != nil {
			t.Fatal(err)
		}

		if len(games) != 1 || games[0].Year != 1990 ||
			CoverURL(
				games[0].CoverID,
			) != "https://images.igdb.com/igdb/image/upload/t_cover_big/co8ahb.jpg" {
			t.Errorf("games: %+v", games)
		}
	}

	if tokens != 1 {
		t.Errorf("tokens fetched: %d", tokens)
	}

	if _, err := (&Client{}).Search(context.Background(), "x", nil, 1); err != ErrNoCredentials {
		t.Errorf("without credentials: %v", err)
	}
}

// TestSearchRereleasesLast: a game that came to the system later (a
// Virtual Console release) is listed after the system's own games, with
// the year of its release there.
func TestSearchRereleasesLast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":5000000}`)
		case "/v4/games":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "release_dates.platform,release_dates.date") {
				http.Error(w, "bad query "+string(body), http.StatusBadRequest)
				return
			}

			// 1986 (NES, Wii U in 2013), 2017 (Wii U and Switch).
			_, _ = io.WriteString(w, `[
				{"id":1022,"name":"The Legend of Zelda","first_release_date":509328000,"platforms":[18,41],
				 "release_dates":[{"platform":18,"date":509328000},{"platform":41,"date":1377734400}]},
				{"id":7346,"name":"The Legend of Zelda: Breath of the Wild","first_release_date":1488499200,"platforms":[41,130],
				 "release_dates":[{"platform":41,"date":1488499200},{"platform":130,"date":1488499200}]}]`)
		}
	}))
	defer srv.Close()

	TokenURL, APIURL = srv.URL+"/token", srv.URL+"/v4"

	c := &Client{ClientID: "cid", Secret: "sec", HTTP: srv.Client()}

	games, err := c.Search(context.Background(), "Zelda", Platforms["wiiu"], 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(games) != 2 || games[0].ID != 7346 || games[0].SystemYear != 2017 ||
		games[1].ID != 1022 || games[1].Year != 1986 || games[1].SystemYear != 2013 {
		t.Fatalf("games: %+v", games)
	}
}
