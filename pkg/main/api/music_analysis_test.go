package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/musicdj"
)

// TestAnalyzeMusic: the job analyses the songs it can, marks the broken
// ones, skips the missing ones and analyses a file again when it changed.
func TestAnalyzeMusic(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("needs ffmpeg")
	}

	clientTestData(t) // file 31 isn't a real song

	song := filepath.Join(t.TempDir(), "07 - Jingle Bells.mp3")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi",
		"-i", "sine=440:duration=15,volume='0.5+0.5*sin(2*PI*2*t)':eval=frame",
		"-metadata", "artist=The Singers", "-metadata", "genre=Hip-Hop", "-metadata", "date=1999", song).
		CombinedOutput(); err != nil {
		t.Skipf("no test song: %v %s", err, out)
	}

	database.ExecN(
		"insert into album_files (id, album_id, dbalbum_id, location, runtime_ms, file_size) values (40, 1, 1, ?, 15000, 5), (41, 1, 1, '/nosuch.mp3', 0, 5)",
		&song,
	)

	status := func(id uint) int {
		return database.Getdatarow[int](
			false, "SELECT COALESCE((SELECT status FROM track_analysis WHERE file_id = ?), -1)", &id)
	}

	if err := analyzeMusic(context.Background()); err != nil || status(40) != -1 {
		t.Fatalf("ran while switched off: %v", err)
	}

	config.GetSettingsGeneral().MusicAnalysis = true

	if err := analyzeMusic(context.Background()); err != nil {
		t.Fatal(err)
	}

	if status(40) != database.TrackAnalyzed || status(31) != database.TrackFailed || status(41) != -1 {
		t.Fatalf("status: song %d, broken %d, missing %d", status(40), status(31), status(41))
	}

	a := database.StructscanT[database.TrackAnalysis](
		false, 1, "SELECT title, artist, genre, genres, year, bpm, profile FROM track_analysis WHERE file_id = 40")[0]
	if a.Title != "Jingle Bells" || a.Artist != "The Singers" || a.Year != 1999 || a.BPM == 0 ||
		len(a.Profile) != musicdj.ProfileSize ||
		musicdj.Genre(a.Genres) != musicdj.HipHop|musicdj.Christmas|musicdj.Rock|musicdj.Pop {
		t.Errorf("analysis: %+v", a)
	}

	// The broken file was replaced by a good one.
	data, _ := os.ReadFile(song)
	broken := database.Getdatarow[string](false, "SELECT location FROM album_files WHERE id = 31")

	if err := os.WriteFile(broken, data, 0o600); err != nil {
		t.Fatal(err)
	}

	database.ExecN("update album_files set file_size = 6 where id = 31")

	if err := analyzeMusic(context.Background()); err != nil || status(31) != database.TrackAnalyzed {
		t.Errorf("replaced file: %v, status %d", err, status(31))
	}
}
