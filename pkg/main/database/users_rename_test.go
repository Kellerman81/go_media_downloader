package database

import (
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestUserNameColumns: a new table that names accounts belongs in
// userNameColumns, or a rename leaves its rows behind.
func TestUserNameColumns(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	known := []string{"users.username"}
	for i := range userNameColumns {
		known = append(
			known,
			logger.JoinStrings(userNameColumns[i].table, ".", userNameColumns[i].column),
		)
	}

	columns := GetrowsN[string](
		false,
		50,
		`select m.name || '.' || c.name from sqlite_master m join pragma_table_info(m.name) c
		where m.type = 'table' and c.name in ('username', 'created_by', 'added_by', 'hidden_by') order by 1`,
	)
	if len(columns) == 0 {
		t.Skip("needs SQLite's schema tables")
	}

	for i := range columns {
		if !slices.Contains(known, columns[i]) {
			t.Errorf("%s is missing in userNameColumns", columns[i])
		}
	}

	if len(columns) != len(known) {
		t.Errorf("columns = %v, known = %v", columns, known)
	}
}

// TestRenameUserData: everything of an account follows its new name; rows a
// deleted account left under that name don't get in the way.
func TestRenameUserData(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	run := func(q string) {
		t.Helper()

		if err := ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	run("insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (1, 'B', '/a.jpg', '', 1, 1)")
	run("insert into picture_galleries (id, media_group, name, folder, token, password_hash, members, expires_at, created_by) values (7, 'B', 'G', 'g', 'tok', '', 'bob\nAnna', '', 'anna')")
	run("insert into picture_likes (picture_id, visitor) values (1, 'gallery:7:anna'), (1, 'gallery:7:annika')")
	run("insert into picture_comments (picture_id, name, text, visitor) values (1, 'anna', 'x', 'gallery:7:anna'), (1, 'anna', 'guest', 'share:1:ff')")

	for _, user := range []string{"anna", "annika"} {
		run("insert into playlists (username, name) values ('" + user + "', 'Favorites')")
		run("insert into ratings (username, kind, item_id, rating) values ('" + user + "', 'movie', 1, 5)")
		run("insert into media_filters (username, kind, item_id, settings) values ('" + user + "', 'movie', 1, '" + user + "')")
		run("insert into play_history (username, kind, file_id) values ('" + user + "', 'movie', 1)")
	}

	run("insert into playlists (username, name) values ('annika', 'Old one')")
	run("insert into play_history (username, kind, file_id) values ('bob', 'movie', 1)")
	run("insert into picture_albums (media_group, username, name) values ('B', 'anna', 'Album')")
	run("insert into picture_notes (media_group, kind, ref, username, text) values ('B', 'day', '2025-07-10', 'anna', 'n')")

	count := func(q string) int { return Getdatarow[int](false, q) }

	if err := RenameUserData(new("anna"), new("annika")); err != nil {
		t.Fatal(err)
	}

	for i := range userNameColumns {
		c := &userNameColumns[i]
		if n := count("select count() from " + c.table + " where " + c.column + " = 'anna'"); n != 0 {
			t.Errorf("%s: %d rows left under the old name", c.table, n)
		}
	}

	checks := []struct {
		query string
		want  int
	}{
		{"select count() from playlists where username = 'annika'", 2},
		{"select count() from ratings where username = 'annika'", 1},
		{"select count() from media_filters where username = 'annika' and settings = 'anna'", 1},
		{"select count() from play_history where username = 'annika'", 1},
		{"select count() from play_history where username = 'bob'", 1},
		{"select count() from picture_albums where username = 'annika'", 1},
		{"select count() from picture_likes where visitor = 'gallery:7:annika'", 1},
		{"select count() from picture_likes", 1},
		{"select count() from picture_comments where visitor = 'gallery:7:annika' and name = 'annika'", 1},
		{"select count() from picture_comments where visitor = 'share:1:ff' and name = 'anna'", 1},
	}
	for i := range checks {
		if n := count(checks[i].query); n != checks[i].want {
			t.Errorf("%s = %d, want %d", checks[i].query, n, checks[i].want)
		}
	}

	if m := Getdatarow[string](false, "select members from picture_galleries"); m != "bob\nannika" {
		t.Errorf("members = %q", m)
	}

	// Only the case changes: nothing counts as a leftover.
	if err := RenameUserData(new("annika"), new("Annika")); err != nil {
		t.Fatal(err)
	}

	if n := count("select count() from playlists"); n != 2 {
		t.Errorf("playlists after a change of case = %d", n)
	}

	if u := Getdatarow[string](false, "select username from picture_albums"); u != "Annika" {
		t.Errorf("album owner = %q", u)
	}
}

// TestDeleteAccount: personal data goes, the play history and what others use
// stay under a name no account can have, and other accounts keep theirs.
func TestDeleteAccount(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	run := func(q string) {
		t.Helper()

		if err := ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	run("insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (1, 'B', '/a.jpg', '', 1, 1)")
	run("insert into picture_galleries (id, media_group, name, folder, token, password_hash, members, expires_at, created_by) values (7, 'B', 'G', 'g', 'tok', '', 'bob\nAnna', '', 'anna')")
	run("insert into picture_likes (picture_id, visitor) values (1, 'gallery:7:Anna')")
	run("insert into picture_comments (picture_id, name, text, visitor) values (1, 'anna', 'x', 'gallery:7:Anna')")
	run("insert into users (id, username, password_hash) values (12, 'Anna', 'x'), (13, 'bob', 'x')")

	for _, user := range []string{"anna", "bob"} {
		run("insert into playlists (username, name, shared) values ('" + user + "', 'Favorites', 1)")
		run("insert into playlist_items (playlist_id, position, kind, entry_id) select id, 1, 'movie', 1 from playlists where username = '" + user + "'")
		run("insert into ratings (username, kind, item_id, rating) values ('" + user + "', 'movie', 1, 5)")
		run("insert into media_filters (username, kind, item_id, settings) values ('" + user + "', 'movie', 1, '')")
		run("insert into account_shares (username, media_group, kind, value) values ('" + user + "', 'B', 'folder', 'x')")
		run("insert into user_notifications (username, title, message) values ('" + user + "', 't', 'm')")
		run("insert into picture_notes (media_group, kind, ref, username, text) values ('B', 'day', '2025-07-10', '" + user + "', 'n')")
		run("insert into picture_albums (media_group, username, name, visibility) values ('B', '" + user + "', 'A', 'private'), ('B', '" + user + "', 'G', 'group')")
		run("insert into play_history (username, kind, file_id, plays) values ('" + user + "', 'movie', 1, 2)")
		run("insert into play_sessions (username, kind, file_id) values ('" + user + "', 'movie', 1)")
		run("insert into contact_messages (username, reason, message) values ('" + user + "', 'r', 'm')")
	}

	if err := DeleteAccount(new(uint(12)), new("Anna")); err != nil {
		t.Fatal(err)
	}

	const kept = "deleted:Anna #12"

	for query, want := range map[string]string{
		"select username from users where id > 11":            "bob",
		"select username from playlists":                      "bob",
		"select cast(count() as char) from playlist_items":    "1",
		"select username from ratings":                        "bob",
		"select username from media_filters":                  "bob",
		"select username from account_shares":                 "bob",
		"select username from user_notifications":             "bob",
		"select username from picture_notes":                  "bob",
		"select username from picture_albums order by id":     kept + ",bob,bob",
		"select username from play_history order by id":       kept + ",bob",
		"select username from play_sessions order by id":      kept + ",bob",
		"select username from contact_messages order by id":   kept + ",bob",
		"select created_by from picture_galleries":            kept,
		"select members from picture_galleries":               "bob",
		"select visitor from picture_likes":                   "gallery:7:" + kept,
		"select name || '/' || visitor from picture_comments": "anna/gallery:7:" + kept,
	} {
		got := GetrowsN[string](false, 10, query)
		if g := logger.JoinStringsSep(got, ","); g != want {
			t.Errorf("%s = %q, want %q", query, g, want)
		}
	}

	if n := UserPlayTotals(new("anna")).Titles; n != 0 {
		t.Errorf("a new anna starts with %d titles", n)
	}

	if err := InsertUser(
		&User{Username: kept, Role: "user"}, "Secret12345",
	); err == nil {
		t.Error("an account got the name of a deleted one's data")
	}
}
