package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestConvertValueForColumn(t *testing.T) {
	types := map[string]string{
		"runtime":     "INTEGER",
		"rating":      "REAL",
		"first_aired": "DATETIME",
		"title":       "TEXT",
		"missing":     "BOOLEAN",
		"siterating":  "TEXT",
		"label":       "TEXT",
	}

	tests := []struct {
		col  string
		in   any
		want any
	}{
		{"runtime", "42", 42},
		{"runtime", "", 0},
		{"rating", "7.5", 7.5},
		{"rating", " 5,5 ", 5.5}, // decimal comma, not 0
		{"rating", "1,234.5", float64(0)},
		{"siterating", "6,4", "6.4"},
		{"siterating", "6.4", "6.4"},
		{"siterating", "n/a", "n/a"},
		{"label", "5,5", "5,5"}, // other text stays as typed
		{"first_aired", "", nil},
		{"first_aired", "2024-01-02", "2024-01-02"},
		{"title", "", ""},
		{"missing", "on", 1},
		{"missing", "0", 0},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := convertValueForColumn(tt.in, tt.col, types); got != tt.want {
			t.Errorf("convertValueForColumn(%q, %q) = %#v, want %#v", tt.in, tt.col, got, tt.want)
		}
	}
}

func TestUnknownAdminColumn(t *testing.T) {
	types := map[string]string{"id": "INTEGER", "title": "TEXT"}

	if col := unknownAdminColumn(
		map[string]any{"Title": "x", "csrf_token": "t"},
		types,
	); col != "" {
		t.Errorf("known columns reported unknown: %q", col)
	}

	if col := unknownAdminColumn(
		map[string]any{"title = 1; drop table x; --": "x"},
		types,
	); col == "" {
		t.Error("injected column name was accepted")
	}
}

// TestDeleteAdminRecord: deleting a referenced row takes its children along
// as the schema declares; a 0 written as "no reference" becomes NULL instead
// of failing the foreign key.
func TestDeleteAdminRecord(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []string{
		"insert into dbmovies (id, title) values (1, 'Heat')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN')",
		"insert into movie_histories (title, movie_id, dbmovie_id) values ('Heat', 1, 1)",
		"insert into movie_files (location, movie_id, dbmovie_id) values ('/m/heat.mkv', 1, 1)",
		"insert into dbseries (id, seriename) values (1, 'Dark')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'EN')",
		"insert into dbserie_episodes (id, dbserie_id) values (10, 1)",
		"insert into serie_episodes (id, serie_id, dbserie_episode_id) values (100, 1, 10)",
		"insert into dbalbums (id) values (1)",
		"insert into album_files (location, dbalbum_id, dbtrack_id) values ('/a/1.flac', 1, 0)",
	}
	for itemIndex := range items {
		if err := database.ExecNErr(items[itemIndex]); err != nil {
			t.Fatalf("%s: %v", items[itemIndex], err)
		}
	}

	if n := database.Getdatarow[int](false, "select count() from album_files where dbtrack_id is null"); n != 1 {
		t.Errorf("dbtrack_id 0 not stored as NULL (%d rows)", n)
	}

	if err := deleteAdminRecord("movies", new(1)); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false,
		"select (select count() from movie_histories) + (select count() from movie_files)"); n != 0 {
		t.Errorf("%d child rows of the deleted movie left", n)
	}

	if err := deleteAdminRecord("series", new(1)); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false, "select count() from serie_episodes"); n != 0 {
		t.Errorf("%d episode rows of the deleted series left", n)
	}

	// Migration 75: photo rows follow their picture, a face loses its person,
	// and a title's cast goes with its metadata.
	more := []string{
		"insert into pictures (id, media_group, location) values (5, 'P', '/p/a.jpg')",
		"insert into picture_persons (id, name) values (6, 'Anna')",
		"insert into picture_tags (picture_id, kind, value) values (5, 'tag', 'beach')",
		"insert into picture_faces (id, picture_id, person_id) values (7, 5, 6)",
		"insert into media_cast (kind, db_id, position, name) values ('movie', 1, 0, 'Al Pacino')",
	}
	for itemIndex := range more {
		if err := database.ExecNErr(more[itemIndex]); err != nil {
			t.Fatalf("%s: %v", more[itemIndex], err)
		}
	}

	if err := database.ExecNErr("delete from picture_persons where id = 6"); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false, "select count() from picture_faces where id = 7 and person_id is null"); n != 1 {
		t.Error("face of a deleted person not kept without person")
	}

	if err := database.ExecNErr("delete from pictures where id = 5"); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false,
		"select (select count() from picture_tags) + (select count() from picture_faces)"); n != 0 {
		t.Errorf("%d tag/face rows of the deleted picture left", n)
	}

	if err := deleteAdminRecord("dbmovies", new(1)); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false, "select count() from media_cast"); n != 0 {
		t.Error("cast of the deleted movie metadata left")
	}
}
