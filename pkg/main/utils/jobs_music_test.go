package utils

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
)

// TestReadSongArtists: the datafull job stores the artists of the songs that
// have none, only of its own lists, and leaves files it can't read.
func TestReadSongArtists(t *testing.T) {
	if _, err := osexec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	useTestDB(t)
	worker.InitWorkerPools(1, 1, 1, 1, 1, 1)

	dir := t.TempDir()
	file := func(name, artist string) string {
		path := filepath.Join(dir, name)
		if out, err := osexec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1",
			"-metadata", "title=Song", "-metadata", "artist="+artist, "-metadata", "album_artist=Various Artists", path).
			CombinedOutput(); err != nil {
			t.Skipf("ffmpeg: %v %s", err, out)
		}

		return path
	}

	late := filepath.Join(dir, "late.flac")

	exec(t, "insert into dbalbums (id, title) values (1, 'Hits')")
	exec(t, "insert into albums (id, dbalbum_id, listname) values (1, 1, 'A'), (2, 1, 'Other')")

	insert := "insert into album_files (id, album_id, dbalbum_id, location, artist) values (?, ?, 1, ?, ?)"
	exec(t, insert, 1, 1, file("1.flac", "Cher"), nil)
	exec(t, insert, 2, 1, file("2.mp3", "Cascada"), nil)
	exec(t, insert, 3, 1, file("3.flac", ""), nil)
	exec(t, insert, 4, 1, late, nil)
	exec(t, insert, 5, 1, file("5.flac", "Tag"), "Stored")
	exec(t, insert, 6, 2, file("6.flac", "Not mine"), nil)

	cfgp := twoListConfig(config.MediaTypeMusic)
	check := func(want ...string) {
		t.Helper()

		if err := readSongArtists(t.Context(), cfgp); err != nil {
			t.Fatal(err)
		}

		for i := range want {
			if got := database.Getdatarow[string](
				false, "select coalesce(artist, '-') from album_files where id = ?", new(i+1)); got != want[i] {
				t.Errorf("file %d: %q, not %q", i+1, got, want[i])
			}
		}
	}

	check("Cher", "Cascada", "", "-", "Stored", "-")

	if err := os.Rename(file("tmp.flac", "Late"), late); err != nil {
		t.Fatal(err)
	}

	check("Cher", "Cascada", "", "Late", "Stored", "-")
}
