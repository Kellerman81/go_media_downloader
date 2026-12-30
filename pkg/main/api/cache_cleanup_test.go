package api

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestCleanupFileCache: covers and subtitles nothing refers to any more go,
// with stale temporary files; everything in use (and unknown files) stays.
func TestCleanupFileCache(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	g := config.GetSettingsGeneral()
	oldDir := g.CoverCacheDir
	g.CoverCacheDir = filepath.Join(t.TempDir(), "covers")
	t.Cleanup(func() { g.CoverCacheDir = oldDir })

	media := t.TempDir()
	video := filepath.Join(media, "movie.mkv")
	loose := filepath.Join(media, "loose.mkv")
	sidecar := filepath.Join(media, "movie.de.srt")

	items := []string{video, loose, sidecar}
	for itemIndex := range items {
		f := items[itemIndex]
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	values := []string{
		"insert into dbmovies (id, title) values (1, 'Kept'), (2, 'Not in a list')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN')",
		"insert into dbseries (id, seriename) values (1, 'S')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'EN')",
		"insert into serie_episode_files (id, location, dbserie_id) values (7, '/v/e.mkv', 1)",
		"insert into movie_files (id, location, dbmovie_id, movie_id) values (1, ?, 1, 1)",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		args := []any{}
		if strings.Contains(q, "?") {
			args = append(args, video)
		}

		if err := database.ExecNErr(q, args...); err != nil {
			t.Fatal(err)
		}
	}

	old := time.Now().Add(-2 * time.Hour)
	write := func(dir, name string, mod time.Time) {
		t.Helper()

		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		path := filepath.Join(dir, name)
		if strings.HasPrefix(name, "convert-") {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}

		if !mod.IsZero() {
			os.Chtimes(path, mod, mod)
		}
	}

	covers := coverCacheDir()
	items2 := []string{
		"movie-1.jpg",
		"movie-1-t400.jpg",
		"movie-2.jpg",
		"movie-2-t400.jpg",
		"movie-3.jpg",
		"series-1.png",
		"epthumb-7.jpg",
		"epthumb-8.jpg",
		"audiobook-5.jpg",
		"notes.txt",
		"movie-1-123.tmp",
	}
	for items2Index := range items2 {
		n := items2[items2Index]
		write(covers, n, time.Time{})
	}

	write(covers, "movie-9-456.tmp", old)

	st, _ := os.Stat(video)
	subs := subCacheDir()

	current := subCacheName(video, st.ModTime(), "0:s:0")
	sideSt, _ := os.Stat(sidecar)
	side := subCacheName(sidecar, sideSt.ModTime(), "0:s:0")

	items3 := []string{
		current,
		subCacheName(video, st.ModTime().Add(-time.Hour), "0:s:0"),   // replaced file
		subCacheName(filepath.Join(media, "gone.mkv"), old, "0:s:0"), // removed file
		subCacheName(loose, st.ModTime(), "0:s:0"),                   // not downloaded
		side,                               // subtitle file
		strings.Repeat("ab", 20) + ".json", // old naming
		subCacheName(filepath.Join(media, "nosrc.mkv"), old, "0:s:1"), // without note
		"convert-1", "notes.txt",
	}
	for items3Index := range items3 {
		n := items3[items3Index]
		write(subs, n, time.Time{})
	}

	write(subs, "convert-2", old)

	// The source notes; orphan.mkv's is old and has no conversions.
	orphan := filepath.Join(media, "orphan.mkv")
	srcs := []string{video, filepath.Join(media, "gone.mkv"), loose, sidecar, orphan}
	for srcIndex := range srcs {
		src := srcs[srcIndex]
		if err := os.WriteFile(
			filepath.Join(subs, subSourceKey(src)+subSourceExt),
			[]byte(src),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
	}

	os.Chtimes(filepath.Join(subs, subSourceKey(orphan)+subSourceExt), old, old)

	res, err := CleanupFileCache(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	names := func(dir string) []string {
		var out []string

		entries, _ := os.ReadDir(dir)
		for entryIndex := range entries {
			e := entries[entryIndex]
			out = append(out, e.Name())
		}

		return out
	}

	wantCovers := []string{
		"epthumb-7.jpg",
		"movie-1-123.tmp",
		"movie-1-t400.jpg",
		"movie-1.jpg",
		"notes.txt",
		"series-1.png",
	}
	if got := names(covers); !slices.Equal(got, wantCovers) {
		t.Errorf("covers left: %v, want %v", got, wantCovers)
	}

	wantSubs := []string{
		current, side, "convert-1", "notes.txt",
		subSourceKey(video) + subSourceExt, subSourceKey(sidecar) + subSourceExt,
	}
	slices.Sort(wantSubs)

	if got := names(subs); !slices.Equal(got, wantSubs) {
		t.Errorf("subtitles left: %v, want %v", got, wantSubs)
	}

	if res.Covers != 5 || res.Subtitles != 5 || res.Temp != 2 || res.Bytes == 0 {
		t.Errorf("result %+v", res)
	}
}

// TestCleanupAged: files of a folder with a cache_keep_days retention made
// before it go; newer ones, kept subfolders, folders without a retention
// and player installs stay.
func TestCleanupAged(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	g := config.GetSettingsGeneral()
	oldDir, oldKeep := g.CoverCacheDir, g.CacheKeepDays
	root := t.TempDir()
	g.CoverCacheDir = filepath.Join(root, "covers")
	g.CacheKeepDays = []string{
		"subs=30",
		" gamecovers = 10",
		"sprites=0",
		"emulatorjs=1",
		"covers=x",
	}
	t.Cleanup(func() { g.CoverCacheDir, g.CacheKeepDays = oldDir, oldKeep })

	now := time.Now()
	old, recent := now.AddDate(0, 0, -40), now.AddDate(0, 0, -5)
	files := map[string]time.Time{
		"subs/old.vtt":            old,
		"subs/a/older.vtt":        old,
		"subs/new.vtt":            recent,
		"gamecovers/x.jpg":        old,
		"gamecovers/ss/kept.jpg":  old,
		"sprites/old.jpg":         old,
		"emulatorjs/loader.js":    old,
		"covers/movie-1-abc.jpg":  old,
		"karaoke/song/vocals.mp3": old,
	}

	for name, mod := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	var res cacheCleanupResult
	cleanupAged(context.Background(), &res, now)

	gone := []string{"subs/old.vtt", "subs/a/older.vtt", "gamecovers/x.jpg"}
	for name := range files {
		_, err := os.Stat(filepath.Join(root, name))
		if want := slices.Contains(gone, name); want != os.IsNotExist(err) {
			t.Errorf("%s: removed = %v, want %v", name, os.IsNotExist(err), want)
		}
	}

	if res.Aged != 3 || res.Bytes != 12 {
		t.Errorf("result = %+v", res)
	}
}

// TestCleanupAgedKaraoke: an instrumental not played within the karaoke
// retention goes and leaves its mark, which stays; a sweep of the karaoke
// folder leaves the other folders alone; the precache job doesn't
// separate a marked song again.
func TestCleanupAgedKaraoke(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	g := config.GetSettingsGeneral()
	oldDir, oldKeep, oldURL := g.CoverCacheDir, g.CacheKeepDays, g.KaraokeSeparationURL
	root := t.TempDir()
	g.CoverCacheDir = filepath.Join(root, "covers")
	g.CacheKeepDays = []string{"karaoke=10", "subs=10"}
	g.KaraokeSeparationURL = "http://127.0.0.1:1/"
	t.Cleanup(
		func() { g.CoverCacheDir, g.CacheKeepDays, g.KaraokeSeparationURL = oldDir, oldKeep, oldURL },
	)

	now := time.Now()
	old, recent := now.AddDate(0, 0, -20), now.AddDate(0, 0, -2)
	files := map[string]time.Time{
		"karaoke/old.audio": old,
		"karaoke/new.audio": recent,
		"karaoke/gone.aged": old,
		"subs/old.vtt":      old,
	}

	for name, mod := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	var res cacheCleanupResult
	cleanupAgedFolder(context.Background(), &res, now, "karaoke")

	for name, want := range map[string]bool{
		"karaoke/old.audio": false,
		"karaoke/old.aged":  true,
		"karaoke/new.audio": true,
		"karaoke/gone.aged": true,
		"subs/old.vtt":      true,
	} {
		if got := fileExists(filepath.Join(root, name)); got != want {
			t.Errorf("%s: exists = %v, want %v", name, got, want)
		}
	}

	if res.Aged != 1 {
		t.Errorf("result = %+v", res)
	}

	song := filepath.Join(t.TempDir(), "song.flac")
	if err := os.WriteFile(song, []byte("music"), 0o644); err != nil {
		t.Fatal(err)
	}

	stem := karaokeStemPath(song)
	if err := os.WriteFile(karaokeAgedMark(stem), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	err := precacheFile(
		context.Background(),
		precacheTask{kind: config.PrecacheKaraoke},
		precacheItem{Path: song},
	)
	if _, started := karaokeJobs.Load(stem); err != nil || started {
		t.Errorf("marked song: err %v, separation started %v", err, started)
	}
}
