package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestTrackOwnArtist: a song shows and is found by its own artist next to
// the album's, whose page it links to.
func TestTrackOwnArtist(t *testing.T) {
	clientTestData(t)

	groups := []libGroup{{Name: "M", Kind: libKindByType("album"), Lists: []string{"M List"}}}
	k := jfKinds[jfTrack]
	track := func(cond string, args ...any) (jfRow, jfItem) {
		t.Helper()

		rows, _ := jfRows(k, jfQuery{Groups: groups, Cond: cond, Args: args})
		if len(rows) != 1 {
			t.Fatalf("%d rows for %q", len(rows), cond)
		}

		return rows[0], jfItems(k, rows, "", "")[0]
	}

	if r, it := track(""); !r.Unread || r.Artist != "Band" || it.AlbumArtist != "Band" || it.Artists[0] != "Band" {
		t.Errorf("unread: %+v %+v", r, it)
	}

	if err := database.SetSongArtists([]database.UnreadSong{{ID: 31, Artist: "Cher"}}); err != nil {
		t.Fatal(err)
	}

	if r, it := track(" AND x.artist LIKE ?", new("%cher%")); r.Unread || r.ArtistID != 1 || it.AlbumArtist != "Band" ||
		it.AlbumArtists[0].Name != "Band" || it.Artists[0] != "Cher" || it.ArtistItems[0].Name != "Cher" {
		t.Errorf("own artist: %+v %+v", r, it)
	}

	if err := database.SetSongArtists([]database.UnreadSong{{ID: 31}}); err != nil {
		t.Fatal(err)
	}

	if r, _ := track(""); r.Unread || r.Artist != "Band" {
		t.Errorf("file without artist: %+v", r)
	}
}
