package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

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

	if n := database.Getdatarow[int](
		false,
		"select count() from album_files where dbtrack_id is null",
	); n != 1 {
		t.Errorf("dbtrack_id 0 not stored as NULL (%d rows)", n)
	}

	if err := deleteAdminRecord("movies", "1"); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](
		false,
		"select (select count() from movie_histories) + (select count() from movie_files)",
	); n != 0 {
		t.Errorf("%d child rows of the deleted movie left", n)
	}

	if err := deleteAdminRecord("series", "1"); err != nil {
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

	if n := database.Getdatarow[int](
		false,
		"select count() from picture_faces where id = 7 and person_id is null",
	); n != 1 {
		t.Error("face of a deleted person not kept without person")
	}

	if err := database.ExecNErr("delete from pictures where id = 5"); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false,
		"select (select count() from picture_tags) + (select count() from picture_faces)"); n != 0 {
		t.Errorf("%d tag/face rows of the deleted picture left", n)
	}

	if err := deleteAdminRecord("dbmovies", "1"); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false, "select count() from media_cast"); n != 0 {
		t.Error("cast of the deleted movie metadata left")
	}
}

// TestAdminRowKeys: the rows of the tables without an id column are edited
// and deleted by their primary key, as the page sends it, and only that row.
func TestAdminRowKeys(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.POST("/json/:table", apiAdminTableDataJson)
	r.GET("/edit/:name/:id", apiAdminTableDataEditForm)
	r.POST("/update/:name/:index", apiAdminTableUpdate)
	r.POST("/delete/:name/:index", apiAdminTableDelete)

	call := func(method, path, body string) string {
		t.Helper()

		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("%s %s: HTTP %d %s", method, path, w.Code, w.Body.String())
		}

		return w.Body.String()
	}

	items := []string{
		"insert into users (id, username, password_hash, role) values (1, 'a', 'x', 'user'), (2, 'b', 'x', 'user')",
		"insert into pictures (id, location, media_group) values (1, '/p/1.jpg', 'P'), (2, '/p/2.jpg', 'P')",
		"insert into picture_albums (id, media_group, username, name) values (1, 'P', 'a', 'One')",
		"insert into dbalbums (id) values (1)",
		"insert into album_files (id, location, dbalbum_id) values (1, '/a/1.flac', 1), (2, '/a/2.flac', 1)",
		"insert into picture_album_items (album_id, picture_id) values (1, 1), (1, 2)",
		"insert into backup_targets (name, since) values ('nas/daily', '2026-01-02 03:04:05'), ('usb', '2026-01-02 03:04:05')",
		"insert into picture_likes (picture_id, visitor) values (1, 'Jörg / 日本'), (1, 'b')",
		"insert into picture_public_hidden (picture_id) values (1), (2)",
		"insert into user_twofactor (user_id, totp_secret, recovery_codes) values (1, 'TOPSECRET', '[\"TOPSECRET\"]'), (2, 'TOPSECRET', '[]')",
		"insert into media_filters (username, kind, item_id, settings) values ('a', 'movie', 1, '{}'), ('a', 'movie', 2, '{}')",
		"insert into track_analysis (file_id, title, profile) values (1, 'x', x'ff00fe'), (2, 'y', x'ff00fe')",
		"insert into geo_places (lat_key, lon_key, place) values (-3387, 15121, 'Sydney'), (-3387, 15122, 'Sydney')",
	}
	for i := range items {
		if err := database.ExecNErr(items[i]); err != nil {
			t.Fatalf("%s: %v", items[i], err)
		}
	}

	// A column to change and its new value ("" = only save the form).
	edits := map[string][2]string{
		"picture_album_items":   {},
		"backup_targets":        {},
		"picture_likes":         {"visitor", "c/d"},
		"picture_public_hidden": {"hidden_by", "me"},
		"user_twofactor":        {"totp_step", "7"},
		"media_filters":         {"settings", "{\"a\":1}"},
		"track_analysis":        {"title", "z"},
		"geo_places":            {"place", "Bondi"},
	}

	tables := database.GetAllTableNames()
	for i := range tables {
		table := tables[i]

		columns := adminKeyColumns(table)
		if len(columns) == 0 || database.GetTableDefaults(table).Table == "" {
			continue
		}

		edit, ok := edits[table]
		if !ok {
			t.Errorf("%s has no id column and isn't tested here", table)
			continue
		}

		delete(edits, table)

		shown := getAdminTableColumns(&table)

		// The key of a grid row, as rowKey in tableScript builds it.
		rowKeys := func() []string {
			var grid struct {
				Data [][]string `json:"data"`
			}

			body := call(http.MethodPost, "/json/"+table, "draw=1&start=0&length=10")
			if err := json.Unmarshal([]byte(body), &grid); err != nil {
				t.Fatalf("%s: %v in %s", table, err, body)
			}

			var keys []string

			for _, row := range grid.Data {
				values := make([]string, len(columns))
				for c := range columns {
					idx := slices.IndexFunc(shown, func(ci ColumnInfo) bool { return ci.Name == columns[c] })
					if idx < 0 {
						t.Fatalf("%s doesn't show its key column %s", table, columns[c])
					}

					values[c] = row[idx]
				}

				js, _ := json.Marshal(values)
				keys = append(keys, base64.RawURLEncoding.EncodeToString(js))
			}

			slices.Sort(keys)

			return keys
		}

		keys := rowKeys()
		if len(keys) != 2 || keys[0] == keys[1] {
			t.Fatalf("%s: keys %v", table, keys)
		}

		form := call(http.MethodGet, "/edit/"+table+"/"+keys[0], "")
		if !strings.Contains(form, "/update/"+keys[0]) {
			t.Errorf("%s: the form doesn't save to its row: %s", table, form)
		}

		if strings.Contains(form, "TOPSECRET") || strings.Contains(form, "field-profile") {
			t.Errorf("%s: the form shows a secret or binary column", table)
		}

		// Post the row back as the form does, with one change.
		key, err := parseAdminRowKey(table, keys[0])
		if err != nil {
			t.Fatal(err)
		}

		post := url.Values{}
		if table == "backup_targets" {
			post.Set("field-since", "2026-01-02")
		}

		for c := range columns {
			post.Set("field-"+columns[c], *key.Args[c].(*string))
		}

		if edit[0] != "" {
			post.Set("field-"+edit[0], edit[1])
		}

		if body := call(http.MethodPost, "/update/"+table+"/"+keys[0], post.Encode()); !strings.Contains(body, "true") {
			t.Errorf("%s: update: %s", table, body)
		}

		if edit[0] != "" {
			if n := database.Getdatarow[int](
				false,
				"select count(*) from "+table+" where "+edit[0]+" = ?",
				new(edit[1]),
			); n != 1 {
				t.Errorf("%s: the edit changed %d rows", table, n)
			}
		}

		keys = rowKeys()
		if body := call(http.MethodPost, "/delete/"+table+"/"+keys[0], ""); !strings.Contains(body, "true") {
			t.Errorf("%s: delete: %s", table, body)
		}

		if left := rowKeys(); len(left) != 1 || left[0] != keys[1] {
			t.Errorf("%s: left %v, want %s", table, left, keys[1])
		}

		if err := deleteAdminRecord(table, "1"); err == nil {
			t.Errorf("%s: an id was accepted as key", table)
		}
	}

	for table := range edits {
		t.Errorf("%s is no table without an id column", table)
	}

	if n := database.Getdatarow[int](
		false,
		"select count(*) from backup_targets where since like '%03:04:05%'",
	); n != 1 {
		t.Error("saving the form cut the time off a date")
	}
}
