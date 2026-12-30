package database

import (
	"errors"
	"testing"
)

// TestPlaylists: names are unique per account, others see only shared
// lists and can't change them, items keep their order without duplicates,
// move and go away with their list.
func TestPlaylists(t *testing.T) {
	useUsersTestDB(t)

	mine := Playlist{Username: "bea", Name: " Evening "}
	if err := SavePlaylist(&mine); err != nil || mine.ID == 0 || mine.Name != "Evening" {
		t.Fatalf("create: %+v, %v", mine, err)
	}

	if err := SavePlaylist(
		&Playlist{Username: "bea", Name: "evening"},
	); !errors.Is(
		err,
		ErrPlaylistExists,
	) {
		t.Errorf("duplicate name: %v", err)
	}

	if err := SavePlaylist(
		&Playlist{Username: "bea", Name: "  "},
	); !errors.Is(
		err,
		ErrPlaylistName,
	) {
		t.Errorf("empty name: %v", err)
	}

	items := []PlaylistItem{
		{Kind: "movie", EntryID: 1, Title: "A"},
		{Kind: "episode", EntryID: 2, ItemID: 7, Title: "B"},
		{Kind: "track", EntryID: 3, ItemID: 9, RefID: 4, Title: "C"},
		{Kind: "movie", EntryID: 1, Title: "A again"},
		{Kind: "book", EntryID: 5, Title: "not playable"},
	}

	if n, err := AddPlaylistItems(new("bea"), &mine.ID, items); err != nil || n != 3 {
		t.Fatalf("added %d, %v", n, err)
	}

	if _, err := AddPlaylistItems(
		new("cid"),
		&mine.ID,
		items,
	); !errors.Is(
		err,
		ErrPlaylistMissing,
	) {
		t.Errorf("cid added to bea's list: %v", err)
	}

	got := GetPlaylistItems(&mine.ID)
	if len(got) != 3 || got[0].Title != "A" || got[2].RefID != 4 {
		t.Fatalf("items: %+v", got)
	}

	if err := MovePlaylistItem(new("bea"), &mine.ID, &got[2].ID, -1); err != nil {
		t.Fatal(err)
	}

	if got := GetPlaylistItems(&mine.ID); got[1].Title != "C" || got[2].Title != "B" {
		t.Errorf("after moving C up: %+v", got)
	}

	if _, err := GetPlaylist(new("cid"), &mine.ID); err == nil {
		t.Error("cid sees an unshared list")
	}

	mine.Shared = true
	if err := SavePlaylist(&mine); err != nil {
		t.Fatal(err)
	}

	if p, err := GetPlaylist(
		new("cid"),
		&mine.ID,
	); err != nil || p.Items != 3 ||
		p.Username != "bea" {
		t.Errorf("shared list for cid: %+v, %v", p, err)
	}

	if lists := GetPlaylists(new("cid")); len(lists) != 1 {
		t.Errorf("lists of cid: %+v", lists)
	}

	if err := RemovePlaylistItem(
		new("bea"),
		&mine.ID,
		&got[0].ID,
	); err != nil ||
		len(GetPlaylistItems(&mine.ID)) != 2 {
		t.Errorf("remove: %v", err)
	}

	if err := DeletePlaylist(new("cid"), &mine.ID); !errors.Is(err, ErrPlaylistMissing) {
		t.Errorf("cid deleted bea's list: %v", err)
	}

	if err := DeletePlaylist(
		new("bea"),
		&mine.ID,
	); err != nil || len(GetPlaylistItems(&mine.ID)) != 0 ||
		len(GetPlaylists(new("bea"))) != 0 {
		t.Errorf("delete: %v", err)
	}
}

// TestPlaylistDeletedSong: a playlist's song whose file is deleted waits
// for a new file of its track; without a known track, or when the track
// goes too, the item is removed.
func TestPlaylistDeletedSong(t *testing.T) {
	useUsersTestDB(t)

	stmts := []string{
		"insert into dbalbums (id, title) values (1, 'Album')",
		"insert into albums (id, dbalbum_id, listname) values (2, 1, 'Music')",
		"insert into dbtracks (id, dbalbum_id, title) values (3, 1, 'One'), (4, 1, 'Two')",
		"insert into album_files (id, location, album_id, dbalbum_id, dbtrack_id) values (5, '/1.mp3', 2, 1, 3), (6, '/2.mp3', 2, 1, 4), (7, '/3.mp3', 2, 1, null)",
		"insert into playlists (id, username, name) values (1, 'bea', 'Mix')",
		"insert into playlist_items (playlist_id, kind, entry_id, item_id, ref_id, title) values (1, 'track', 2, 5, 3, 'One'), (1, 'track', 2, 6, 4, 'Two'), (1, 'track', 2, 7, 0, 'Three')",
		"delete from album_files",
	}
	for i := range stmts {
		if err := ExecNErr(stmts[i]); err != nil {
			t.Fatalf("%s: %v", stmts[i], err)
		}
	}

	items := GetPlaylistItems(new(uint(1)))
	if len(items) != 2 || items[0].ItemID != 0 || items[0].RefID != 3 || items[1].RefID != 4 {
		t.Fatalf("after the files are deleted: %+v", items)
	}

	if err := ExecNErr("delete from dbtracks where id = 3"); err != nil {
		t.Fatal(err)
	}

	if items = GetPlaylistItems(new(uint(1))); len(items) != 1 || items[0].Title != "Two" {
		t.Errorf("after a track is deleted: %+v", items)
	}
}
