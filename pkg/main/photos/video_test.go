package photos

import (
	"context"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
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
	if v.Width != 320 || v.Height != 240 || !strings.HasPrefix(v.TakenAt, "2022-05-01") ||
		v.TakenSource != "exif" ||
		v.Latitude == nil ||
		*v.Latitude < 48.85 ||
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

	if LiveClip(still) != "" ||
		filepath.Base(LiveClip(filepath.Join(dir, "IMG_3.JPG"))) != "IMG_3.mp4" {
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

// TestSaveLiveFrame: the chosen frame is saved, in the clip's size, turned
// as it plays and with the still's EXIF but not its preview.
func TestSaveLiveFrame(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()
	still, clip := filepath.Join(dir, "IMG_1.JPG"), filepath.Join(dir, "IMG_1.MOV")
	copyFile(t, "testdata/sample.jpg", still)

	// Frame n is a grey of 20+10n; the sound starts with it.
	if out, err := exec.CommandContext(t.Context(), ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i",
		"color=c=black:s=320x240:r=10:d=2,format=yuv420p,geq=lum='20+10*N':cb=128:cr=128", "-f", "lavfi", "-i", "sine=d=2",
		"-c:v", "libx264", "-qp", "4", "-colorspace", "bt709", "-color_primaries", "smpte432", "-color_trc", "bt709",
		"-c:a", "aac", clip).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make a test video: %v %s", err, out)
	}

	times, err := LiveFrames(t.Context(), still)
	if err != nil || len(times) != 20 || times[0] > 0.05 || times[19] < 1.85 || times[19] > 1.95 {
		t.Fatalf("frames: %v %v", times, err)
	}

	grey := func(n int) int {
		t.Helper()

		out := filepath.Join(dir, fmt.Sprintf("out%d.jpg", n))
		if err := SaveLiveFrame(t.Context(), still, n, out); err != nil {
			t.Fatal(err)
		}

		f, err := os.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()

		img, err := jpeg.Decode(f)
		if err != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 240 {
			t.Fatalf("frame %d: %v %v", n, err, img)
		}

		r, _, _, _ := img.At(100, 100).RGBA()

		return int(r >> 8)
	}

	for _, n := range []int{0, 7, 19} {
		// Video black is 16, white 235.
		if got, want := grey(n), (4+10*n)*255/219; got < want-4 || got > want+4 {
			t.Errorf("frame %d is a grey of %d, not %d", n, got, want)
		}
	}

	want, _ := ReadMeta(still)
	if got, err := ReadMeta(filepath.Join(dir, "out7.jpg")); err != nil || got.Taken != want.Taken ||
		got.TakenSource != want.TakenSource || got.Camera != want.Camera || got.Lat != want.Lat || got.Orientation > 1 {
		t.Errorf("EXIF %+v, not %+v (%v)", got, want, err)
	}

	if ExifThumbnail(filepath.Join(dir, "out7.jpg")) != nil {
		t.Error("the frame has the still's preview")
	}

	if err := SaveLiveFrame(t.Context(), still, 20, filepath.Join(dir, "none.jpg")); err == nil {
		t.Error("a frame after the last one was saved")
	}

	if _, err := os.Stat(filepath.Join(dir, "none.jpg")); err == nil {
		t.Error("a failed frame left a file")
	}

	if _, err := LiveFrames(t.Context(), clip); err == nil {
		t.Error("a video has live frames")
	}
}

// TestPlainVideoFile: the copy plays the same picture and sound but has
// neither the place nor the phone; an unused one goes after a while.
func TestPlainVideoFile(t *testing.T) {
	t.Chdir(t.TempDir()) // the cache

	ctx := context.Background()

	for _, ext := range []string{".mov", ".mp4", ".MKV"} {
		in, err := filepath.Abs("v" + ext)
		if err != nil {
			t.Fatal(err)
		}

		if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=d=1:s=64x48",
			"-f", "lavfi", "-i", "sine=d=1", "-c:v", "mpeg4", "-c:a", "aac",
			"-metadata", "location=+48.8584+002.2945/", "-metadata", "comment=SECRETCAM",
			"-metadata:s:v:0", "handler_name=SECRETCAM", in).CombinedOutput(); err != nil {
			t.Skipf("ffmpeg can't make a test video: %v %s", err, out)
		}

		file, err := PlainVideoFile(ctx, in)
		if err != nil || filepath.Ext(file) != strings.ToLower(ext) {
			t.Fatalf("%s: %q %v", ext, file, err)
		}

		had, _ := os.ReadFile(in)
		data, _ := os.ReadFile(file)

		for _, secret := range []string{"+48.8584", "SECRETCAM"} {
			if !strings.Contains(string(had), secret) && secret == "SECRETCAM" {
				t.Errorf("%s: the test video has no %s", ext, secret)
			}

			if strings.Contains(string(data), secret) {
				t.Errorf("%s: the copy has %s", ext, secret)
			}
		}

		streams, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", file).Output()
		if err != nil || strings.Join(strings.Fields(string(streams)), " ") != "mpeg4 aac" {
			t.Errorf("%s: streams %q %v", ext, streams, err)
		}
	}

	old, _ := PlainVideoFile(ctx, mustAbs(t, "v.mov"))
	long := time.Now().Add(-2 * plainVideoAge)

	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}

	removeOldFiles(filepath.Dir(old), plainVideoAge)

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the unused copy is still there")
	}

	if _, err := PlainVideoFile(ctx, "gone.mov"); err == nil {
		t.Error("a copy of a file that is gone")
	}
}

func mustAbs(t *testing.T, name string) string {
	t.Helper()

	p, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}

	return p
}
