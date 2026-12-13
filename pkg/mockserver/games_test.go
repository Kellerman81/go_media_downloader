package main

import (
	"net/http"
	"testing"
)

func TestAniListQueries(t *testing.T) {
	m := newTestMock(t)

	var search struct {
		Data struct {
			Page struct {
				Media []struct{ ID int }
			}
		}
	}
	decode(t, call(t, m, http.MethodPost, "https://graphql.anilist.co/",
		`{"query":"query ($s: String) { Page(perPage: 8) { media(search: $s, type: MANGA) { id } } }","variables":{"s":"placeholder quest"}}`), &search)
	if len(search.Data.Page.Media) != 1 || search.Data.Page.Media[0].ID != 770002 {
		t.Fatalf("search = %+v", search)
	}

	if w := call(t, m, http.MethodPost, "https://graphql.anilist.co/",
		`{"query":"query ($u: String) { MediaListCollection(userName: $u) { lists { entries { status } } } }","variables":{"u":"other"}}`); w.Code != http.StatusNotFound {
		t.Errorf("unknown user: status %d", w.Code)
	}
}

func TestIGDBAuthAndPlatforms(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodPost, "https://id.twitch.tv/oauth2/token?client_id=x&grant_type=client_credentials", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("no secret: status %d", w.Code)
	}
	if w := call(t, m, http.MethodPost, "https://api.igdb.com/v4/games", `search "Super Mock World";`, "Client-ID", "x", "Authorization", "Bearer wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: status %d", w.Code)
	}

	var games []struct{ ID int }
	decode(t, call(t, m, http.MethodPost, "https://api.igdb.com/v4/games",
		`search "Super Mock World"; fields name; limit 20; where platforms = (29);`, "Client-ID", "x", "Authorization", "Bearer mock-igdb-token"), &games)
	if len(games) != 0 {
		t.Fatalf("Mega Drive filter found %+v", games)
	}
}

func TestScreenScraperAndComicVineErrors(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodGet, "https://api.screenscraper.fr/api2/jeuInfos.php?romnom=x", ""); w.Code != http.StatusForbidden {
		t.Errorf("ScreenScraper without devid: status %d", w.Code)
	}
	if w := call(t, m, http.MethodGet, "https://api.screenscraper.fr/api2/jeuInfos.php?devid=d&devpassword=p&romnom=Other.sfc", ""); w.Code != http.StatusNotFound {
		t.Errorf("ScreenScraper unknown ROM: status %d", w.Code)
	}

	var cv struct {
		Status int `json:"status_code"`
	}
	decode(t, call(t, m, http.MethodGet, "https://comicvine.gamespot.com/api/volume/4050-1/?api_key=k&format=json", ""), &cv)
	if cv.Status != 101 {
		t.Errorf("Comic Vine unknown volume: status_code %d", cv.Status)
	}
}
