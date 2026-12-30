package api

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

func TestLibraryRetag(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("needs ffmpeg")
	}

	// The lyrics come from the mock server.
	mocktest.Run(t, func(_ string) { testLibraryRetag(t, ffmpeg) })
}

func testLibraryRetag(t *testing.T, ffmpeg string) {
	t.Helper()
	clientTestData(t)
	t.Chdir(t.TempDir())

	dir := t.TempDir()
	song := func(name string) string {
		p := filepath.Join(dir, name)
		if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1",
			"-metadata", "title=old", "-metadata", "artist=Guest", "-metadata", "composer=Someone", p).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}

		return p
	}

	one, two, part := song("1.mp3"), song("2.mp3"), song("part.mp3")

	for _, q := range []string{
		"delete from album_files", "delete from audiobook_files",
		"insert into dbtracks (id, dbalbum_id, title, track_number, disc_number) values (71, 1, 'First', 1, 1), (72, 1, 'Second', 2, 1)",
		"insert into album_files (id, album_id, dbalbum_id, dbtrack_id, location, file_size) values (31, 1, 1, 71, '" + one + "', 5), (32, 1, 1, 72, '" + two + "', 5)",
		"insert into track_analysis (file_id, file_size) values (32, 5)",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location, track_number) values (41, 1, 1, '" + part + "', 1)",
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}

	for _, typ := range []string{"album", "audiobook"} {
		if err := saveChosenCover(typ, 1, cover.Bytes(), ".png"); err != nil {
			t.Fatal(err)
		}
	}

	read := func(p string) *tags.AudioTags {
		t.Helper()

		got, err := tags.ReadTags(p)
		if err != nil {
			t.Fatal(err)
		}

		got.CoverData, _ = tags.ReadCoverData(p)

		return got
	}

	album := libKindByType("album")

	// One file: the other stays as it was.
	if err := libRetagRun(context.Background(), album, new(uint(1)), 32); err != nil {
		t.Fatal(err)
	}

	if got := read(two); got.Title != "Second" || got.Album != "Record" || got.Artist != "Guest" ||
		got.AlbumArtist != "Band" || got.TrackNumber != 2 || !keepsComposer(two) ||
		tagLyrics(context.Background(), two) != "Mock lyrics of Second by Guest" ||
		http.DetectContentType(got.CoverData) != "image/jpeg" {
		t.Errorf("track 2: %+v", got)
	}

	if got := read(one); got.Title != "old" || len(got.CoverData) != 0 {
		t.Errorf("track 1 was changed: %+v", got)
	}

	fi, _ := os.Stat(two)
	if n := database.Getdatarow[int64](false, "select count() from album_files f join track_analysis a on a.file_id = f.id and a.file_size = f.file_size where f.id = 32 and f.file_size = ?", new(fi.Size())); n != 1 {
		t.Error("the new size isn't stored")
	}

	// The whole album, and a file that is gone.
	if err := libRetagRun(context.Background(), album, new(uint(1)), 0); err != nil || read(one).Title != "First" {
		t.Errorf("album: %v, %q", err, read(one).Title)
	}

	_ = os.Remove(two)

	if err := libRetagRun(context.Background(), album, new(uint(1)), 0); err == nil ||
		!strings.Contains(err.Error(), "1 of 2 files") {
		t.Errorf("missing file: %v", err)
	}

	if err := libRetagRun(context.Background(), libKindByType("audiobook"), new(uint(1)), 0); err != nil {
		t.Fatal(err)
	}

	if got := read(part); got.Album != "Tale" || got.AlbumArtist != "Writer" || tagLyrics(context.Background(), part) != "" || http.DetectContentType(got.CoverData) != "image/jpeg" {
		t.Errorf("audiobook: %+v", got)
	}
}

// keepsComposer: the retag left a tag it has no value for (the quick reader
// skips it).
func keepsComposer(path string) bool {
	data, err := os.ReadFile(path)

	return err == nil && bytes.Contains(data, []byte("Someone"))
}

func TestLibraryRetagRequests(t *testing.T) {
	clientTestData(t)

	r := gin.New()
	r.POST("/library/retag", HandleLibraryRetag)

	for _, form := range []url.Values{
		{"type": {"movie"}, "part": {"entry"}, "id": {"1"}},
		{"type": {"album"}, "part": {"all"}, "id": {"1"}},
		{"type": {"album"}, "part": {"file"}, "id": {"999"}},
		{"type": {"album"}, "part": {"file"}, "id": {"x"}},
	} {
		req := httptest.NewRequest(http.MethodPost, "/library/retag", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		if r.ServeHTTP(w, req); w.Code != http.StatusNotFound {
			t.Errorf("%v: %d", form, w.Code)
		}
	}

	if libRetagButton(libKindByType("movie"), "entry", 1, "x") != nil {
		t.Error("a movie has a retag button")
	}
}
