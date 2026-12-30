package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestStaleMedia(t *testing.T) {
	root, archive := t.TempDir(), t.TempDir()
	group := mediaGroup("EN")
	group[0].Data = []config.MediaDataConfig{{TemplatePath: "movies"}}
	group[0].ArchivePath = archive
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "movies", Path: root}},
		Media: config.MediaConfig{Movies: group},
	})

	write := func(rel string) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}

		return p
	}

	old := write("Old (2001)/Old.mkv")
	write("Old (2001)/Old.srt")
	gone := write("Gone (2002)/Gone.mkv")
	played := write("Played (2003)/Played.mkv")
	fresh := write("Fresh (2026)/Fresh.mkv")
	loose := write("Loose.mkv")

	stmts := []string{
		"insert into dbmovies (id, title) values (1, 'Old'), (2, 'Gone'), (3, 'Played'), (4, 'Fresh'), (5, 'Loose')",
		"insert into movies (id, dbmovie_id, listname, rootpath) values (1, 1, 'EN List', '" + filepath.Dir(
			old,
		) + "'), (2, 2, 'EN List', '" +
			filepath.Dir(
				gone,
			) + "'), (3, 3, 'EN List', '" + filepath.Dir(
			played,
		) + "'), (4, 4, 'EN List', '" + filepath.Dir(
			fresh,
		) +
			"'), (5, 5, 'EN List', '" + root + "')",
		"insert into movie_files (id, movie_id, dbmovie_id, location, file_size, created_at) values " +
			"(11, 1, 1, '" + old + "', 5000, '2020-01-01 00:00:00'), (12, 2, 2, '" + gone + "', 3000, '2020-01-01 00:00:00'), " +
			"(13, 3, 3, '" + played + "', 9000, '2020-01-01 00:00:00'), (14, 4, 4, '" + fresh + "', 9000, datetime('now')), " +
			"(15, 5, 5, '" + loose + "', 1000, '2020-01-01 00:00:00')",
		"insert into play_history (username, kind, file_id, plays, updated_at) values ('anna', 'movie', 13, 2, datetime('now', '-1 month'))",
	}
	for i := range stmts {
		if err := database.ExecNErr(stmts[i]); err != nil {
			t.Fatal(err)
		}
	}

	k := libKindByType("movie")
	ids := func(q staleQuery) []uint {
		rows := staleRows(k, q, time.Now())
		out := make([]uint, 0, len(rows))
		for i := range rows {
			out = append(out, rows[i].ID)
		}

		return out
	}

	// Biggest first; the new one and the one played last month are left out.
	if got := ids(
		staleQuery{Type: "movie", AddedMonths: 12, PlayedMonths: 12},
	); len(got) != 3 || got[0] != 1 || got[1] != 2 ||
		got[2] != 5 {
		t.Fatalf("stale = %v, want [1 2 5]", got)
	}

	if got := ids(staleQuery{Type: "movie", AddedMonths: 12, PlayedMonths: 0}); len(got) != 3 {
		t.Fatalf("never played = %v, want 3", got)
	}

	if got := ids(
		staleQuery{Type: "movie", Group: "DE", AddedMonths: 12, PlayedMonths: 12},
	); len(
		got,
	) != 0 {
		t.Fatalf("unknown group = %v, want none", got)
	}

	if err := staleRun(context.Background(), k, []uint64{1, 5}, "archive", true); err != nil {
		t.Fatal(err)
	}

	// The folder moves whole (with the subtitle), keeping its place.
	if _, err := os.Stat(filepath.Join(archive, "Old (2001)", "Old.srt")); err != nil {
		t.Errorf("folder not archived: %v", err)
	}

	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Errorf("source folder still there: %v", err)
	}

	// A file directly in the data root moves alone, not the root.
	if _, err := os.Stat(filepath.Join(archive, "Loose.mkv")); err != nil {
		t.Errorf("loose file not archived: %v", err)
	}

	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("other entry touched: %v", err)
	}

	if n := database.Getdatarow[int](
		false,
		"select count(*) from movies where id in (1, 5)",
	); n != 0 {
		t.Errorf("%d archived entries left in the list", n)
	}

	if n := database.Getdatarow[int](false, "select count(*) from import_exclusions"); n != 2 {
		t.Errorf("%d exclusions, want 2", n)
	}

	if err := staleRun(context.Background(), k, []uint64{2}, "delete", false); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Errorf("file not deleted: %v", err)
	}

	if n := database.Getdatarow[int](false, "select count(*) from movies"); n != 2 {
		t.Errorf("%d movies left, want 2", n)
	}

	// Without an archive folder an entry stays.
	config.GetSettingsMedia("movie_EN").ArchivePath = ""

	if err := staleRun(context.Background(), k, []uint64{3}, "archive", false); err == nil {
		t.Error("archived without an archive folder")
	}

	if _, err := os.Stat(played); err != nil {
		t.Errorf("file moved without an archive folder: %v", err)
	}
}

func TestStaleFree(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "A"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := staleFree(filepath.Join(dir, "A")); got != filepath.Join(dir, "A (2)") {
		t.Errorf("staleFree = %s", got)
	}

	if got := staleRel([]string{"/data/movies"}, "/data/movies/X/y.mkv"); got != "X/y.mkv" {
		t.Errorf("staleRel = %s", got)
	}

	if got := staleRel([]string{"/data/movies"}, "/other/X/y.mkv"); got != "X/y.mkv" {
		t.Errorf("staleRel outside = %s", got)
	}
}
