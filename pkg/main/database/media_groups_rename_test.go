package database

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestMediaGroupColumns: a new table that names media groups belongs in
// mediaGroupColumns, or a rename leaves its rows behind.
func TestMediaGroupColumns(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	columns := GetrowsN[string](
		false,
		50,
		`select m.name || '.' || c.name from sqlite_master m join pragma_table_info(m.name) c
		where m.type = 'table' and c.name in ('media_group', 'config') order by 1`,
	)
	if len(columns) == 0 {
		t.Skip("needs SQLite's schema tables")
	}

	for i := range columns {
		if !slices.ContainsFunc(mediaGroupColumns, func(c nameColumn) bool {
			return logger.JoinStrings(c.table, ".", c.column) == columns[i]
		}) {
			t.Errorf("%s is missing in mediaGroupColumns", columns[i])
		}
	}
}

// TestRenameMediaGroups: everything stored under a group's name follows, a
// group of another type with the same name keeps its rows, two groups can
// swap names, and leftovers of the new name don't get in the way.
func TestRenameMediaGroups(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	for _, q := range []string{
		"insert into users (id, username, password_hash, media_groups, settings) values (12, 'anna', 'x', 'movie_EN,movie_DE,picture_EN,movie_ENX', '" +
			`{"lang":"de","n":12345678901,"view_lib_movie_EN":"genre=1","view_lib_movie_Films":"old","view_photos_EN":"p","view_games_EN":"g",` +
			`"lib-saved-views":"[{\"name\":\"A\",\"params\":\"q=x&group=movie_EN&sort=y\",\"shared\":true},{\"name\":\"B\",\"params\":\"group=serie_EN\"}]",` +
			`"lib-dj-playlists":"[{\"name\":\"D\",\"group\":\"music_EN\"}]"}` + "')",
		"insert into account_shares (username, media_group, kind, value) values ('anna', 'movie_EN', 'genre', 'x'), ('anna', 'movie_Films', 'genre', 'x'), ('anna', 'movie_DE', 'genre', 'x')",
		"insert into import_exclusions (kind, media_group, db_id) values ('movie', 'movie_EN', 1), ('movie', 'movie_Films', 1)",
		"insert into r_sshistories (config, list, indexer, last_id) values ('movie_EN', 'l', 'i', '9'), ('movie_Films', 'l', 'i', '1')",
		"insert into site_downloads (site, media_type, media_group) values ('s', 'movie', 'EN'), ('s', 'series', 'EN')",
		"insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (1, 'EN', '/a.jpg', '', 1, 1)",
		"insert into picture_albums (media_group, username, name) values ('EN', 'anna', 'A')",
		"insert into picture_notes (media_group, kind, ref, username, text) values ('EN', 'day', '2025-07-10', 'anna', 'n')",
		"insert into picture_galleries (media_group, name, folder, token, password_hash, members, expires_at, created_by) values ('EN', 'G', 'g', 'tok', '', '', '', 'anna')",
		"insert into games (media_group, system, location, title) values ('EN', 'snes', '/g', 'G')",
		"insert into game_wanted (media_group, system, title) values ('EN', 'snes', 'G')",
		`insert into share_links (token, kind, entry_id, title, password_hash, expires_at, created_by, selection) values
		('a', 'photos', 0, '', '', '', 'anna', '{"group":"EN","filter":"x=1","download":true}'), ('b', 'movie', 1, '', '', '', 'anna', '{"mode":"play"}')`,
	} {
		if err := ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	rows := func(q string) string { return logger.JoinStringsSep(GetrowsN[string](false, 20, q), ",") }
	check := func(want map[string]string) {
		t.Helper()

		for q, w := range want {
			if got := rows(q); got != w {
				t.Errorf("%s = %q, want %q", q, got, w)
			}
		}
	}

	if err := RenameMediaGroups(map[string]string{
		"movie_EN": "movie_Films", "music_EN": "music_My Music",
	}, nil); err != nil {
		t.Fatal(err)
	}

	setting := func(key string) string { return GetUserSetting(new("anna"), &key) }

	check(map[string]string{
		"select media_groups from users where id = 12":       "movie_Films,movie_DE,picture_EN,movie_ENX",
		"select media_group from account_shares order by id": "movie_Films,movie_DE",
		"select media_group from import_exclusions":          "movie_Films",
		"select config || last_id from r_sshistories":        "movie_Films9",
		"select media_group from site_downloads order by id": "Films,EN",
		"select media_group from pictures":                   "EN",
		"select media_group from games":                      "EN",
	})

	for key, want := range map[string]string{
		"lang": "de", "n": "12345678901", "view_lib_movie_EN": "", "view_lib_movie_Films": "genre=1", "view_photos_EN": "p",
	} {
		if got := setting(key); got != want {
			t.Errorf("setting %s = %q, want %q", key, got, want)
		}
	}

	var views, lists []map[string]any

	if err := errors.Join(
		json.Unmarshal([]byte(setting("lib-saved-views")), &views),
		json.Unmarshal([]byte(setting("lib-dj-playlists")), &lists),
	); err != nil {
		t.Fatal(err)
	}

	if len(views) != 2 || views[0]["params"] != "q=x&group=movie_Films&sort=y" || views[0]["shared"] != true ||
		views[1]["params"] != "group=serie_EN" || len(lists) != 1 || lists[0]["group"] != "music_My Music" {
		t.Errorf("saved views %v, DJ playlists %v", views, lists)
	}

	if err := RenameMediaGroups(map[string]string{
		"movie_Films": "movie_DE", "movie_DE": "movie_Films",
		"picture_EN": "picture_Family_2", "game_EN": "game_Retro",
	}, nil); err != nil {
		t.Fatal(err)
	}

	check(map[string]string{
		"select media_groups from users where id = 12":                                 "movie_DE,movie_Films,picture_Family_2,movie_ENX",
		"select media_group from account_shares order by id":                           "movie_DE,movie_Films",
		"select media_group from pictures":                                             "Family_2",
		"select media_group from picture_albums":                                       "Family_2",
		"select media_group from picture_notes":                                        "Family_2",
		"select media_group from picture_galleries":                                    "Family_2",
		"select media_group from games":                                                "Retro",
		"select media_group from game_wanted":                                          "Retro",
		"select json_extract(selection, '$.group') from share_links where token = 'a'": "Family_2",
		"select selection from share_links where token = 'b'":                          `{"mode":"play"}`,
	})

	if setting("view_photos_Family_2") != "p" || setting("view_games_Retro") != "g" {
		t.Errorf("filters: %s", GetUserSettings(new("anna")))
	}
}
