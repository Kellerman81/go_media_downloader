package cloudbackup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/pelletier/go-toml/v2"
)

func useBackupConfig(t *testing.T, lib string, target config.BackupTargetConfig) {
	t.Helper()

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	cfg := config.MainConfig{
		General: config.GeneralConfig{
			JobSettings: config.JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
		},
		Paths:     []config.PathsConfig{{Name: "lib", Path: lib}},
		Quality:   []config.QualityConfig{{Name: "Q"}},
		Scheduler: []config.SchedulerConfig{{Name: "Default"}},
		Media: config.MediaConfig{Movies: []config.MediaTypeConfig{{
			Name: "EN", TemplateQuality: "Q", TemplateScheduler: "Default",
			Data: []config.MediaDataConfig{{TemplatePath: "lib"}},
		}}},
		Backup: []config.BackupTargetConfig{target},
	}

	b, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	old := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	t.Cleanup(func() { config.Configfile = old })

	if err := os.WriteFile(config.Configfile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRun copies with rclone (local folders as remote): a file added after
// the target's start goes with its subtitle below the group's folder and is
// removed locally, its movie marked don't search; an older file isn't
// copied; a file gone before the copy leaves the queue.
func TestRun(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("no rclone")
	}

	lib, remote := t.TempDir(), t.TempDir()
	useBackupConfig(t, lib, config.BackupTargetConfig{
		Name:        "cloud",
		Enabled:     true,
		Remote:      remote,
		MediaGroups: []string{"movie_EN"},
		RemoveLocal: true,
	})

	newFile := filepath.Join(lib, "New (2020)", "new.mkv")
	writeFile(t, newFile, "movie data")
	writeFile(t, filepath.Join(lib, "New (2020)", "new.de.srt"), "subtitle")
	writeFile(t, filepath.Join(lib, "Old (2001)", "old.mkv"), "old")

	items := []string{
		"insert into backup_targets (name, since) values ('cloud', '2010-01-01 00:00:00')",
		"insert into dbmovies (id) values (1), (2), (3)",
		"insert into movies (id, dbmovie_id, listname, quality_profile) values (1, 1, 'x', 'Q'), (2, 2, 'x', 'Q'), (3, 3, 'x', 'Q')",
		"insert into movie_files (location, movie_id) values ('" + newFile + "', 1)",
		"insert into movie_files (location, movie_id, created_at) values ('" + filepath.Join(
			lib,
			"Old (2001)",
			"old.mkv",
		) + "', 2, '2000-01-01 00:00:00')",
		"insert into movie_files (location, movie_id) values ('" + filepath.Join(
			lib,
			"Gone",
			"gone.mkv",
		) + "', 3)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if err := Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	r, _ := LastResult("cloud")
	if r.Queued != 2 || r.Uploaded != 1 || r.Removed != 1 || r.Failed != 0 {
		t.Errorf("result %+v", r)
	}

	values := []string{"new.mkv", "new.de.srt"}
	for valueIndex := range values {
		f := values[valueIndex]
		if _, err := os.Stat(filepath.Join(remote, "movie_EN", "New (2020)", f)); err != nil {
			t.Errorf("not copied: %s", f)
		}

		if _, err := os.Stat(filepath.Join(lib, "New (2020)", f)); err == nil {
			t.Errorf("not removed locally: %s", f)
		}
	}

	if _, err := os.Stat(filepath.Join(remote, "movie_EN", "Old (2001)", "old.mkv")); err == nil {
		t.Error("file from before the target copied")
	}

	if database.Getdatarow[int](
		false,
		"select count(*) from movie_files where movie_id = 1",
	) != 0 ||
		database.Getdatarow[int](
			false,
			"select dont_search + dont_upgrade from movies where id = 1",
		) != 2 {
		t.Error("library record not dropped or movie not marked")
	}

	if n := database.BackupCountsOf(
		new(string("cloud")),
	); n.Uploaded != 1 || n.Removed != 1 ||
		n.Pending != 0 {
		t.Errorf("counts %+v", n)
	}
}

// TestRunFailure: a failed copy is counted and tried again until the limit;
// Retry lets it run again.
func TestRunFailure(t *testing.T) {
	lib := t.TempDir()
	useBackupConfig(t, lib, config.BackupTargetConfig{
		Name:           "cloud",
		Enabled:        true,
		Remote:         "nowhere:",
		MediaGroups:    []string{"movie_EN"},
		BackupExisting: true,
	})

	old := runRclone
	runRclone = func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("rclone copyto: exit status 1: no such remote")
	}

	t.Cleanup(func() { runRclone = old })

	f := filepath.Join(lib, "A", "a.mkv")
	writeFile(t, f, "x")
	_ = database.ExecNErr(
		"insert into dbmovies (id) values (1); insert into movies (id, dbmovie_id) values (1, 1); "+
			"insert into movie_files (location, movie_id) values (?, 1)",
		&f,
	)

	for range database.BackupMaxAttempts + 1 {
		_ = Run(context.Background())
	}

	if n := database.BackupCountsOf(new(string("cloud"))); n.Failed != 1 || n.Pending != 0 {
		t.Errorf("after the attempts: %+v", n)
	}

	database.RetryBackupFiles(new(string("cloud")))

	if n := database.BackupCountsOf(new(string("cloud"))); n.Failed != 0 || n.Pending != 1 {
		t.Errorf("after retry: %+v", n)
	}

	if _, err := os.Stat(f); err != nil {
		t.Error("local file touched")
	}
}

// TestRemoveLocalUnreadable: a file that can't be checked right now (here a
// folder without permission) keeps its record; only a missing file drops it.
func TestRemoveLocalUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}

	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if err := removeLocal(t.Context(), nil, groupOf{}, database.BackupFile{Location: file}); err == nil {
		t.Error("unreadable file: no error, the record would be dropped")
	}
}

// TestCompanionsSkipOtherMedia: a subtitle beside the movie is a
// companion, another movie file of the same stem is not.
func TestCompanionsSkipOtherMedia(t *testing.T) {
	dir := t.TempDir()

	for _, n := range []string{"Movie.mkv", "Movie.de.srt", "Movie.Extended.mkv", "Other.srt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got := companions(filepath.Join(dir, "Movie.mkv"))
	if len(got) != 2 || filepath.Base(got[1]) != "Movie.de.srt" {
		t.Errorf("companions = %v", got)
	}
}
