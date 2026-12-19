package photos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestScanVideos: a video of a picture folder is listed with its size,
// date and place from the file; a live photo's clip isn't listed on its
// own but found next to its still and converted for the browser; the grid
// picture of a video is a frame.
func TestScanVideos(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	if _, err := exec.LookPath(config.FfprobeExecutable()); err != nil {
		t.Skip("ffprobe not installed")
	}

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	clip := filepath.Join(root, "Urlaub", "clip.mp4")
	if err := os.MkdirAll(filepath.Dir(clip), 0o755); err != nil {
		t.Fatal(err)
	}

	if out, err := exec.Command(
		"ffmpeg",
		"-hide_banner",
		"-loglevel",
		"error",
		"-f",
		"lavfi",
		"-i",
		"testsrc=size=320x240:duration=1:rate=10",
		"-c:v",
		"libx264",
		"-pix_fmt",
		"yuv420p",
		"-metadata",
		"creation_time=2022-05-01T10:00:00Z",
		"-metadata",
		"location=+48.8584+002.2945/",
		clip,
	).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make a test video: %v %s", err, out)
	}

	copyFile(t, "testdata/sample.jpg", filepath.Join(root, "Urlaub", "IMG_1.JPG"))
	copyFile(t, clip, filepath.Join(root, "Urlaub", "IMG_1.MOV"))

	g := &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{{CfgPath: &config.PathsConfig{Path: root}}},
	}

	if st := ScanGroup(context.Background(), g); st.Found != 2 || st.Added != 2 || st.Failed != 0 {
		t.Fatalf("scan: %+v", st)
	}

	all := database.StructscanT[database.Picture](false, 0,
		"select "+database.PictureColumns+" from pictures order by location")
	if len(all) != 2 || filepath.Base(all[0].Location) != "IMG_1.JPG" ||
		filepath.Base(all[1].Location) != "clip.mp4" {
		t.Fatalf("rows: %+v", all)
	}

	v := all[1]
	if v.Width != 320 || v.Height != 240 || !strings.HasPrefix(v.TakenAt, "2022-05-01") || v.TakenSource != "exif" ||
		v.Latitude == nil || *v.Latitude < 48.85 ||
		*v.Latitude > 48.86 {
		t.Errorf("video row: %+v", v)
	}

	if got := LiveClip(all[0].Location); filepath.Base(got) != "IMG_1.MOV" {
		t.Errorf("live clip = %q", got)
	}

	if LiveClip(v.Location) != "" {
		t.Error("a video has a live clip")
	}

	t.Chdir(t.TempDir()) // the cache

	if LiveClipCached(all[0].Location) || !LiveClipCached(v.Location) {
		t.Error("cached before converting, or a video without clip needs converting")
	}

	if p, err := LiveClipFile(
		context.Background(),
		all[0].Location,
	); err != nil ||
		!strings.HasSuffix(p, ".mp4") {
		t.Errorf("live clip file = %q %v", p, err)
	}

	if !LiveClipCached(all[0].Location) {
		t.Error("converted clip not found in the cache")
	}

	if p, err := Thumb(context.Background(), &v, SizeGrid); err != nil {
		t.Errorf("video frame: %v", err)
	} else if st, err := os.Stat(p); err != nil || st.Size() == 0 {
		t.Errorf("video frame file: %v", err)
	}
}

// TestLiveClipDirList: live clips are found from the folder's listing,
// which is read once per dirListTTL; a new clip shows after that.
func TestLiveClipDirList(t *testing.T) {
	dir := t.TempDir()
	still := filepath.Join(dir, "IMG_2.HEIC")

	names := []string{"IMG_2.HEIC", "IMG_3.JPG", "IMG_3.mp4"}
	for nameIndex := range names {
		name := names[nameIndex]
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Mkdir(filepath.Join(dir, "IMG_2.mov"), 0o755); err != nil {
		t.Fatal(err)
	}

	if LiveClip(still) != "" || filepath.Base(LiveClip(filepath.Join(dir, "IMG_3.JPG"))) != "IMG_3.mp4" {
		t.Fatal("wrong clips: a folder counted, or a clip missed")
	}

	if err := os.WriteFile(filepath.Join(dir, "IMG_2.MOV"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if LiveClip(still) != "" {
		t.Error("listing read again before dirListTTL")
	}

	dirListMu.Lock()
	l := dirLists[dir]
	l.read = l.read.Add(-dirListTTL)
	dirLists[dir] = l
	dirListMu.Unlock()

	if filepath.Base(LiveClip(still)) != "IMG_2.MOV" {
		t.Error("new clip not found after dirListTTL")
	}
}
