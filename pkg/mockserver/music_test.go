package main

import (
	"net/http"
	"net/url"
	"testing"
)

func TestMusicBrainzLuceneSearch(t *testing.T) {
	m := newTestMock(t)

	var res struct {
		Releases []struct {
			ID string `json:"id"`
		} `json:"releases"`
	}
	query := url.Values{"query": {`release:"Placeholder\ Sessions" AND artist:"The Mock Ensemble"`}, "fmt": {"json"}}
	decode(t, call(t, m, http.MethodGet, "https://musicbrainz.org/ws/2/release?"+query.Encode(), ""), &res)
	if len(res.Releases) != 1 || res.Releases[0].ID != mbReleaseID {
		t.Fatalf("search = %+v", res)
	}

	decode(t, call(t, m, http.MethodGet, "https://musicbrainz.org/ws/2/release?artist="+mbArtistID+"&offset=100&fmt=json", ""), &res)
	if len(res.Releases) != 0 {
		t.Fatalf("second page not empty: %+v", res)
	}

	if w := call(t, m, http.MethodGet, "https://musicbrainz.org/ws/2/release/00000000-0000-0000-0000-000000000000?fmt=json", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown release: status %d", w.Code)
	}
	if w := call(t, m, http.MethodGet, "https://coverartarchive.org/release/"+mbReleaseID+"/front", ""); w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("cover: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestMusicServiceErrors(t *testing.T) {
	m := newTestMock(t)

	var lastfm struct {
		Error int `json:"error"`
	}
	decode(t, call(t, m, http.MethodGet, "https://ws.audioscrobbler.com/2.0/?method=album.getinfo&artist=x&album=y&format=json", ""), &lastfm)
	if lastfm.Error != 10 {
		t.Errorf("Last.fm without key: error %d", lastfm.Error)
	}
	decode(t, call(t, m, http.MethodGet, "https://ws.audioscrobbler.com/2.0/?method=album.getinfo&artist=x&album=y&api_key=k&format=json", ""), &lastfm)
	if lastfm.Error != 6 {
		t.Errorf("Last.fm unknown album: error %d", lastfm.Error)
	}

	var deezer struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	decode(t, call(t, m, http.MethodGet, "https://api.deezer.com/album/1", ""), &deezer)
	if deezer.Error.Code != 800 {
		t.Errorf("Deezer unknown album: code %d", deezer.Error.Code)
	}

	if w := call(t, m, http.MethodGet, "https://api.discogs.com/database/search?q=x", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("Discogs search without token: status %d", w.Code)
	}

	var acoustid struct {
		Status string `json:"status"`
	}
	decode(t, call(t, m, http.MethodGet, "https://api.acoustid.org/v2/lookup?fingerprint=x&duration=187", ""), &acoustid)
	if acoustid.Status != "error" {
		t.Errorf("AcoustID without key: %q", acoustid.Status)
	}
}

func TestLyrics(t *testing.T) {
	m := newTestMock(t)

	var res struct {
		Lyrics string `json:"lyrics"`
	}
	decode(t, call(t, m, http.MethodGet, "https://api.lyrics.ovh/v1/The%20Band/A%20Song", ""), &res)
	if res.Lyrics != "Mock lyrics of A Song by The Band" {
		t.Errorf("lyrics = %q", res.Lyrics)
	}

	if w := call(t, m, http.MethodGet, "https://lrclib.net/api/get?artist_name=x", ""); w.Code != http.StatusNotFound {
		t.Errorf("LRCLIB: status %d", w.Code)
	}
}
