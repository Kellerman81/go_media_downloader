package api

import (
	"encoding/json"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestPlayerNames: the party screen gets artist, title and album instead of
// file names, only of songs the account may see.
func TestPlayerNames(t *testing.T) {
	clientTestData(t)

	names := func(groups ...string) []partySong {
		w := queryAs(&Session{UserID: "anna", Role: database.RoleUser, Groups: groups}, HandlePlayerNames, "ids=31,x,999")

		var d []partySong
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}

		return d
	}

	if d := names("music_M"); len(d) != 1 || d[0].ID != 31 || d[0].Title != "Song" || d[0].Artist != "Band" || d[0].Album != "Record" {
		t.Errorf("names: %+v", d)
	}

	if d := names("movie_EN"); len(d) != 0 {
		t.Errorf("another group's songs: %+v", d)
	}

	episodes := func(group string) []episodeName {
		w := queryAs(&Session{UserID: "anna", Role: database.RoleUser, Groups: []string{group}}, HandlePlayerNames, "kind=episode&ids=22,999")

		var d []episodeName
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}

		return d
	}

	if d := episodes("serie_X"); len(d) != 1 || d[0] != (episodeName{ID: 22, Show: "Show", Ident: "S01E02", Title: "Second"}) {
		t.Errorf("episodes: %+v", d)
	}

	if d := episodes("music_M"); len(d) != 0 {
		t.Errorf("another group's episodes: %+v", d)
	}
}
