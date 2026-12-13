package main

import (
	"net/http"
	"testing"
)

func TestOpenSubtitles(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodGet, "https://api.opensubtitles.com/api/v1/subtitles?imdb_id=7700001", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing key: status %d", w.Code)
	}

	var search struct {
		Data []struct {
			Attributes struct {
				Language string `json:"language"`
				Release  string `json:"release"`
				Files    []struct {
					FileID int `json:"file_id"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	decode(t, call(t, m, http.MethodGet,
		"https://api.opensubtitles.com/api/v1/subtitles?parent_imdb_id=7700101&season_number=1&episode_number=2&languages=de,en", "", "Api-Key", "k"), &search)
	if len(search.Data) != 2 || search.Data[0].Attributes.Language != "de" || search.Data[0].Attributes.Release != "Mockville.S01E02.1080p.WEB-DL.x264-MOCK" {
		t.Fatalf("search = %+v", search)
	}

	var login struct {
		Token string `json:"token"`
	}
	decode(t, call(t, m, http.MethodPost, "https://api.opensubtitles.com/api/v1/login", `{"username":"u","password":"p"}`, "Api-Key", "k"), &login)
	if login.Token == "" {
		t.Fatal("no login token")
	}

	var dl struct {
		Link string `json:"link"`
	}
	decode(t, call(t, m, http.MethodPost, "https://api.opensubtitles.com/api/v1/download", `{"file_id":101}`, "Api-Key", "k"), &dl)
	if w := call(t, m, http.MethodGet, dl.Link, ""); w.Body.String() != subtitleText {
		t.Fatalf("download %q = %q", dl.Link, w.Body)
	}
}

func TestNominatim(t *testing.T) {
	m := newTestMock(t)

	var place struct {
		Address struct {
			City    string `json:"city"`
			Country string `json:"country"`
		} `json:"address"`
	}
	decode(t, call(t, m, http.MethodGet, "https://nominatim.openstreetmap.org/reverse?format=jsonv2&lat=52.5&lon=9.5&zoom=10", ""), &place)
	if place.Address.City != "Mockhausen" || place.Address.Country != "Mockland" {
		t.Fatalf("reverse = %+v", place)
	}

	var hits []struct {
		Name string `json:"display_name"`
		Lat  string `json:"lat"`
	}
	decode(t, call(t, m, http.MethodGet, "https://nominatim.openstreetmap.org/search?format=jsonv2&q=placeholder+city&limit=5", ""), &hits)
	if len(hits) != 1 || hits[0].Lat != "48.10000" {
		t.Fatalf("search = %+v", hits)
	}
}
