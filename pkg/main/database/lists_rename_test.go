package database

import (
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestRenameColumns: a new table that names lists or quality profiles
// belongs in listColumns or qualityColumns, or a rename leaves its rows
// behind.
func TestRenameColumns(t *testing.T) {
	useUsersTestDB(t)

	columns := GetrowsN[string](
		false,
		80,
		`select m.name || '.' || c.name from sqlite_master m join pragma_table_info(m.name) c
		where m.type = 'table' and c.name in ('listname', 'quality_profile') order by 1`,
	)
	if len(columns) == 0 {
		t.Skip("needs SQLite's schema tables")
	}

	known := []string{"album_files.quality_profile", "audiobook_files.quality_profile"} // measured quality

	for _, cols := range listColumns {
		for i := range cols {
			known = append(known, logger.JoinStrings(cols[i].table, ".", cols[i].column))
		}
	}

	for i := range qualityColumns {
		known = append(known, logger.JoinStrings(qualityColumns[i].table, ".", qualityColumns[i].column))
	}

	for i := range columns {
		if !slices.Contains(known, columns[i]) {
			t.Errorf("%s isn't renamed", columns[i])
		}
	}
}

func execAll(t *testing.T, stmts ...string) {
	t.Helper()

	for i := range stmts {
		if err := ExecNErr(stmts[i]); err != nil {
			t.Fatalf("%s: %v", stmts[i], err)
		}
	}
}

func checkRows(t *testing.T, want map[string]string) {
	t.Helper()

	for q, w := range want {
		if got := logger.JoinStringsSep(GetrowsN[string](false, 20, q), ","); got != w {
			t.Errorf("%s = %q, want %q", q, got, w)
		}
	}
}

// TestRenameLists: the entries, shares and saved views of a renamed list
// follow; lists of the same name in another type or group don't, and two
// lists can swap names.
func TestRenameLists(t *testing.T) {
	useUsersTestDB(t)

	execAll(
		t,
		"insert into dbmovies (id, title) values (1, 'A'), (2, 'B')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'My List'), (2, 2, 'my list'), (3, 1, 'Other')",
		"insert into dbseries (id, seriename) values (1, 'S')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'My List')",
		"insert into movie_collections (collection_id, listname) values (5, 'My List'), (5, 'Films'), (6, 'Films')",
		"insert into media_requests (username, kind, entry_id, listname) values ('a', 'movie', 0, 'My List'), ('a', 'series', 0, 'My List')",
		"insert into account_shares (username, media_group, kind, value) values ('a', 'movie_Main', 'list', 'My List'), ('a', 'movie_DE', 'list', 'My List'), ('a', 'movie_Main', 'genre', 'My List')",
		"insert into dbauthors (id, name) values (1, 'X'), (2, 'Y')",
		"insert into authors (id, dbauthor_id, listname) values (1, 1, 'Lib'), (2, 2, 'Lib')",
		"insert into dbbooks (id, title) values (1, 'B')",
		"insert into dbaudiobooks (id, title) values (1, 'B')",
		"insert into books (id, dbbook_id, author_id, listname) values (1, 1, 1, 'Lib')",
		"insert into audiobooks (id, dbaudiobook_id, author_id, listname) values (1, 1, 2, 'Lib')",
		"insert into users (id, username, password_hash, settings) values (12, 'a', 'x', '"+
			`{"view_lib_movie_EN":"genre=1&list=My+List","view_lib_movie_DE":"list=My+List",`+
			`"lib-saved-views":"[{\"name\":\"V\",\"params\":\"group=movie_EN&list=My%20List&sort=y\"},{\"name\":\"W\",\"params\":\"group=serie_EN&list=My+List\"}]"}`+"')",
	)

	// The group gets a new name in the same save.
	if err := RenameMediaGroups(map[string]string{"movie_EN": "movie_Main"}, []ListRename{
		{Group: "movie_Main", From: "My List", To: "Films"},
		{Group: "book_Books", From: "Lib", To: "Shelf", SharedAuthors: true},
	}); err != nil {
		t.Fatal(err)
	}

	checkRows(t, map[string]string{
		"select listname from movies order by id":                            "Films,Films,Other",
		"select listname from series":                                        "My List",
		"select collection_id || listname from movie_collections order by 1": "5Films,6Films",
		"select listname from media_requests order by id":                    "Films,My List",
		"select value from account_shares order by id":                       "Films,My List,My List",
		"select listname from books":                                         "Shelf",
		"select listname from audiobooks":                                    "Lib",
		"select listname from authors order by id":                           "Shelf,Lib",
	})

	for key, want := range map[string]string{
		"view_lib_movie_Main": "genre=1&list=Films",
		"view_lib_movie_DE":   "list=My+List",
		"lib-saved-views": `[{"name":"V","params":"group=movie_Main\u0026list=Films\u0026sort=y"},` +
			`{"name":"W","params":"group=serie_EN\u0026list=My+List"}]`,
	} {
		if got := GetUserSetting(new("a"), &key); got != want {
			t.Errorf("setting %s = %s, want %s", key, got, want)
		}
	}

	if err := RenameMediaGroups(nil, []ListRename{
		{Group: "movie_Main", From: "Films", To: "Other"},
		{Group: "movie_Main", From: "Other", To: "Films"},
	}); err != nil {
		t.Fatal(err)
	}

	checkRows(t, map[string]string{"select listname from movies order by id": "Other,Other,Films"})
}

// TestRenameQualities: entries, files and the last seen RSS entry follow; a
// new spelling loses nothing.
func TestRenameQualities(t *testing.T) {
	useUsersTestDB(t)

	execAll(
		t,
		"insert into dbmovies (id, title) values (1, 'A')",
		"insert into movies (id, dbmovie_id, listname, quality_profile) values (1, 1, 'L', 'SD'), (2, 1, 'M', 'HD'), (3, 1, 'N', 'UHD')",
		"insert into movie_files (location, movie_id, dbmovie_id, quality_profile) values ('/a', 1, 1, 'SD')",
		"insert into r_sshistories (config, list, indexer, last_id) values ('movie_EN', 'SD', 'i', '9'), ('movie_EN', 'Std', 'i', '1')",
	)

	// Requests waiting for approval keep their quality in the call's form.
	execAll(
		t,
		"insert into media_requests (username, kind, entry_id, listname, add_form) values "+
			"('a', 'movie', 0, 'HD', 'movie_list=HD&movie_quality_profile=HD&movie_title=SD'), "+
			"('a', 'series', 0, 'L', 'series_list=L&series_quality_profile=')",
	)

	// A chain: each takes the name the next one gives up.
	if err := RenameQualities(map[string]string{"SD": "HD", "HD": "UHD", "UHD": "4K"}); err != nil {
		t.Fatal(err)
	}

	checkRows(t, map[string]string{"select quality_profile from movies order by id": "HD,UHD,4K"})
	checkRows(t, map[string]string{
		"select listname from media_requests order by id": "HD,L",
		"select add_form from media_requests order by id": "movie_list=HD&movie_quality_profile=UHD&movie_title=SD," +
			"series_list=L&series_quality_profile=",
	})

	if err := RenameQualities(map[string]string{"HD": "std", "UHD": "uhd"}); err != nil {
		t.Fatal(err)
	}

	checkRows(t, map[string]string{
		"select quality_profile from movies order by id": "std,uhd,4K",
		"select quality_profile from movie_files":        "std",
		"select list || last_id from r_sshistories":      "std9",
	})
}
