package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestLibraryConvert converts with ffmpeg: a movie's MPEG-4 AVI to H.264
// (renamed by the naming template, the original and its subtitle follow),
// an audiobook's WAV to FLAC with the original kept.
func TestLibraryConvert(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()
	movies := mediaGroup("EN")
	movies[0].Naming = "{{.Dbmovie.Title}} ({{.Dbmovie.Year}})/{{.Dbmovie.Title}} ({{.Dbmovie.Year}}) [{{.Source.Resolution}} {{.Source.Codec}}]"
	movies[0].DataImport = []config.MediaDataImportConfig{{TemplatePath: "alpha"}}
	movies[0].Structure = true
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{},
		Media:   config.MediaConfig{Movies: movies},
	})

	gen := func(name string, args ...string) string {
		p := filepath.Join(dir, name)
		args = append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), p)

		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}

		return p
	}

	avi := gen("Old Film (1999) [480p xvid].avi",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=10:duration=1",
		"-f", "lavfi", "-i", "sine=duration=1", "-c:v", "mpeg4", "-c:a", "mp3")
	_ = os.WriteFile(filepath.Join(dir, "Old Film (1999) [480p xvid].de.srt"), []byte("1"), 0o644)
	wav := gen("part1.wav", "-f", "lavfi", "-i", "sine=duration=1")

	values := []string{
		"insert into dbmovies (id, title, year) values (7, 'Old Film', 1999)",
		"insert into movies (id, dbmovie_id, listname, rootpath) values (3, 7, 'EN List', '" + dir + "')",
		"insert into movie_files (id, location, filename, extension, movie_id, dbmovie_id) values (11, '" + avi + "', '', '.avi', 3, 7)",
		"insert into dbaudiobooks (id, title) values (1, 'Tale')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'A List')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location, runtime_ms) values (41, 1, 1, '" + wav + "', 1000)",
	}
	for valueIndex := range values {
		if err := database.ExecNErr(values[valueIndex]); err != nil {
			t.Fatalf("%s: %v", values[valueIndex], err)
		}
	}

	ctx := context.Background()

	// The movie: converted, renamed by the template, the original gone.
	k := libKindByType("movie")
	files := libConvertFiles(k, "entry", new(uint64(3)))

	if len(files) != 1 {
		t.Fatalf("movie files: %+v", files)
	}

	if err := libConvertRun(
		ctx,
		k,
		files,
		convert.Get("h264", convert.KindVideo),
		false,
	); err != nil {
		t.Fatal(err)
	}

	loc := database.Getdatarow[string](false, "select location from movie_files where id = 11")
	if !strings.HasPrefix(filepath.Base(loc), "Old Film (1999) [") || filepath.Ext(loc) != ".mkv" ||
		strings.Contains(loc, "xvid") {
		t.Errorf("movie renamed to %q", loc)
	}

	if _, err := os.Stat(loc); err != nil {
		t.Errorf("converted movie: %v", err)
	}

	if _, err := os.Stat(avi); err == nil {
		t.Error("the original stayed")
	}

	srt := strings.TrimSuffix(loc, filepath.Ext(loc)) + ".de.srt"
	if _, err := os.Stat(srt); err != nil {
		t.Errorf("subtitle not renamed to %s", srt)
	}

	// The audiobook: converted beside the original, the row on the new file.
	k = libKindByType("audiobook")
	files = libConvertFiles(k, "file", new(uint64(41)))

	if err := libConvertRun(
		ctx,
		k,
		files,
		convert.Get("flac", convert.KindAudio),
		true,
	); err != nil {
		t.Fatal(err)
	}

	row, err := database.Structscan[struct {
		Location string `db:"location"`
		Format   string `db:"format"`
		Size     int64  `db:"file_size"`
	}]("select location, format, file_size from audiobook_files where id = 41", false)
	if err != nil {
		t.Fatal(err)
	}

	if row.Location != filepath.Join(dir, "part1.flac") || row.Format != "flac" || row.Size == 0 {
		t.Errorf("audiobook row: %+v", row)
	}

	if _, err := os.Stat(wav); err != nil {
		t.Error("the kept original is gone")
	}
}
