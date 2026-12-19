package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestLibraryEntryMenu: the menu of a movie and of an album: what plays,
// the watched state, the download (one file, or the album as a ZIP), the
// report and the admin actions follow the entry and the account.
func TestLibraryEntryMenu(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	gin.SetMode(gin.TestMode)
	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN"), Music: mediaGroup("M")},
		},
	)

	items := []string{
		"insert or ignore into dbmovies (id) values (1)",
		"insert or ignore into dbalbums (id) values (2)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/m/Alien.mkv')",
		"insert into albums (id, dbalbum_id, listname) values (2, 2, 'M List')",
		"insert into album_files (id, album_id, dbalbum_id, location, track_number) values (21, 2, 2, '/a/01.flac', 1), (22, 2, 2, '/a/02.flac', 2)",
		"insert into play_history (username, kind, file_id, completion) values ('anna', 'movie', 11, 1)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	menu := func(s *Session, typ, id string) (int, map[string]any) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", s)
		c.Request = httptest.NewRequest(http.MethodGet, "/?type="+typ+"&id="+id, nil)
		HandleLibraryEntryMenu(c)

		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		return w.Code, out
	}

	anna := &Session{
		UserID: "anna",
		Role:   database.RoleUser,
		Groups: []string{"movie_EN", "music_M"},
	}
	admin := &Session{UserID: "admin", Role: database.RoleAdmin}

	if code, d := menu(
		anna,
		"movie",
		"1",
	); code != http.StatusOK || d["watched"] != true || d["download"] != nil ||
		d["report"] != nil || d["admin"] != false ||
		len(d["play"].([]any)) != 1 {
		t.Errorf("anna's movie: %d %v", code, d)
	}

	if _, d := menu(
		admin,
		"movie",
		"1",
	); d["watched"] != false || d["download"] != "/library/download/movie/11" ||
		d["report"].(map[string]any)["label"] != "Alien.mkv" ||
		d["admin"] != true {
		t.Errorf("admin's movie: %v", d)
	}

	if _, d := menu(
		admin,
		"album",
		"2",
	); d["download"] != "/library/download-entry/album/2" ||
		len(d["play"].([]any)) != 2 ||
		d["play"].([]any)[0].(map[string]any)["label"] != "01.flac" {
		t.Errorf("admin's album: %v", d)
	}

	other := &Session{UserID: "bob", Role: database.RoleUser, Groups: []string{"music_M"}}
	if code, _ := menu(other, "movie", "1"); code != http.StatusNotFound {
		t.Errorf("an entry of another group: %d", code)
	}
}

// TestLibrarySetMenu: an artist's albums and a collection's movies in the
// group, and whether all their files are heard (watched).
func TestLibrarySetMenu(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	gin.SetMode(gin.TestMode)
	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN"), Music: mediaGroup("M")},
		},
	)

	items := []string{
		"insert into dbartists (id, name) values (7, 'Band'), (8, 'Other')",
		"insert into dbalbums (id, title) values (1, 'One'), (2, 'Two'), (3, 'Three')",
		"insert into dbalbum_artists (dbalbum_id, dbartist_id, position) values (1, 7, 0), (2, 7, 0), (3, 8, 0)",
		"insert into albums (id, dbalbum_id, listname) values (1, 1, 'M List'), (2, 2, 'M List'), (3, 3, 'M List')",
		"insert into album_files (id, album_id, dbalbum_id, location) values (11, 1, 1, '/a/1.flac'), (12, 2, 2, '/a/2.flac'), (13, 3, 3, '/a/3.flac')",
		"insert into play_history (username, kind, file_id, completion) values ('admin', 'track', 11, 1), ('admin', 'track', 12, 1)",
		"insert into dbmovies (id, title, collection_id) values (1, 'Alien', 50), (2, 'Aliens', 50), (3, 'Up', 0)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'EN List'), (3, 3, 'EN List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (21, 1, 1, '/m/1.mkv')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	menu := func(s *Session, query string) (int, map[string]any) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", s)
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		HandleLibrarySetMenu(c)

		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		return w.Code, out
	}

	admin := &Session{UserID: "admin", Role: database.RoleAdmin}

	if _, d := menu(
		admin,
		"group=music_M&set=artist&id=7",
	); d["type"] != "album" || len(d["entries"].([]any)) != 2 ||
		d["watched"] != true ||
		d["playable"] != true {
		t.Errorf("artist: %v", d)
	}

	if _, d := menu(
		admin,
		"group=movie_EN&set=collection&id=50",
	); len(d["entries"].([]any)) != 2 ||
		d["watched"] != false {
		t.Errorf("collection: %v", d)
	}

	if code, _ := menu(
		&Session{UserID: "bob", Role: database.RoleUser, Groups: []string{"movie_EN"}},
		"group=music_M&set=artist&id=7",
	); code != http.StatusNotFound {
		t.Errorf("another group: %d", code)
	}
}
