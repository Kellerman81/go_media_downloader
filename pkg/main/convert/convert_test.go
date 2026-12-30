package convert

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestNeeded: a file is converted when its kind has a template, it is one
// of convert_from (if set) and isn't in the format and size already.
func TestNeeded(t *testing.T) {
	r := Rules{
		Video: Get("h265_1080p", KindVideo),
		Audio: Get("flac", KindAudio),
		Image: Get("jpg_1920", KindImage),
	}
	from := r
	from.From = []string{"mpeg4", "WMV", ".heic"}

	items := []struct {
		rules Rules
		path  string
		info  Info
		want  bool
	}{
		{r, "a.mkv", Info{Codec: "h264", Height: 1080}, true},
		{r, "a.mkv", Info{Codec: "hevc", Height: 1080}, false},
		{r, "a.mkv", Info{Codec: "hevc", Height: 2160}, true},
		{r, "a.mkv", Info{Codec: "hevc", Height: 720}, false},
		{r, "a.mp3", Info{Codec: "mp3"}, true},
		{r, "a.flac", Info{Codec: "flac"}, false},
		{r, "a.jpg", Info{Width: 1920, Height: 1080}, false},
		{r, "a.jpg", Info{Width: 4000, Height: 3000}, true},
		{r, "a.heic", Info{Width: 100, Height: 100}, true},
		{r, "a.nfo", Info{}, false},
		{from, "a.avi", Info{Codec: "mpeg4", Height: 480}, true},
		{from, "a.wmv", Info{Codec: "wmv3", Height: 480}, true},
		{from, "a.mkv", Info{Codec: "h264", Height: 1080}, false},
		{from, "a.heic", Info{Codec: "heic"}, true},
		{from, "a.png", Info{Codec: "png"}, false},
		{Rules{}, "a.mkv", Info{Codec: "h264"}, false},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := c.rules.Needed(c.path, c.info) != nil; got != c.want {
			t.Errorf("%s %+v from %v: %v, want %v", c.path, c.info, c.rules.From, got, c.want)
		}
	}
}

// TestFinish: the converted file takes the original's name (a number when
// another file has it), the original goes or is moved; the same output as
// a file there already is dropped.
func TestFinish(t *testing.T) {
	dir, keep := t.TempDir(), t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		return p
	}

	// .avi to .mkv, a different a.mkv there already.
	write("a.mkv", "other")
	orig := write("a.avi", "avi")

	out, err := Finish(orig, write("a.converting.mkv", "new"), ".mkv", keep, false)
	if err != nil || out != filepath.Join(dir, "a (2).mkv") {
		t.Fatalf("finish: %s %v", out, err)
	}

	if _, err := os.Stat(filepath.Join(keep, "a.avi")); err != nil {
		t.Error("original not moved")
	}

	// .mkv to .mkv: replaced, the original removed.
	orig = write("b.mkv", "old")

	out, err = Finish(orig, write("b.converting.mkv", "new"), ".mkv", "", false)
	if b, _ := os.ReadFile(out); err != nil || string(b) != "new" || out != orig {
		t.Errorf("replace: %s %q %v", out, b, err)
	}

	// The same conversion again (an upload sent twice): dropped.
	write("c.jpg", "same")
	orig = write("c.png", "png")

	out, err = Finish(orig, write("c.converting.jpg", "same"), ".jpg", "", false)
	if err != nil || out != filepath.Join(dir, "c.jpg") {
		t.Errorf("same: %s %v", out, err)
	}

	if _, err := os.Stat(filepath.Join(dir, "c (2).jpg")); err == nil {
		t.Error("duplicate kept")
	}
	// Keep: .mkv to .mkv beside the original, which stays.
	orig = write("d.mkv", "old")

	out, err = Finish(orig, write("d.converting.mkv", "new"), ".mkv", keep, true)
	if b, _ := os.ReadFile(
		out,
	); err != nil || string(b) != "new" ||
		out != filepath.Join(dir, "d (2).mkv") {
		t.Errorf("keep: %s %q %v", out, b, err)
	}

	if b, _ := os.ReadFile(orig); string(b) != "old" {
		t.Errorf("keep: original %q", b)
	}
}

// TestFolder converts with ffmpeg: an MPEG-4 AVI to H.264 720p Matroska,
// a WAV to FLAC; an H.264 video is left alone.
func TestFolder(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()
	gen := func(name string, args ...string) {
		args = append(
			append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...),
			filepath.Join(dir, name),
		)
		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
	}

	gen(
		"movie.avi",
		"-f",
		"lavfi",
		"-i",
		"testsrc=size=1280x960:rate=10:duration=1",
		"-f",
		"lavfi",
		"-i",
		"sine=duration=1",
		"-c:v",
		"mpeg4",
		"-c:a",
		"mp3",
	)
	gen(
		"clip.mkv",
		"-f",
		"lavfi",
		"-i",
		"testsrc=size=320x240:rate=10:duration=1",
		"-c:v",
		"libx264",
	)
	gen("song.wav", "-f", "lavfi", "-i", "sine=duration=1")

	before, _ := os.Stat(filepath.Join(dir, "clip.mkv"))

	r := Rules{Video: Get("h264_720p", KindVideo), Audio: Get("flac", KindAudio)}
	Folder(context.Background(), dir, r, 0, nil)

	ctx := context.Background()

	if info, err := Probe(
		ctx,
		filepath.Join(dir, "movie.mkv"),
	); err != nil || info.Codec != "h264" ||
		info.Height != 720 {
		t.Errorf("movie: %+v %v", info, err)
	}

	if info, err := Probe(
		ctx,
		filepath.Join(dir, "song.flac"),
	); err != nil ||
		info.Codec != "flac" {
		t.Errorf("song: %+v %v", info, err)
	}

	gones := []string{"movie.avi", "song.wav"}
	for goneIndex := range gones {
		gone := gones[goneIndex]
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s still there", gone)
		}
	}

	if after, err := os.Stat(
		filepath.Join(dir, "clip.mkv"),
	); err != nil ||
		!after.ModTime().Equal(before.ModTime()) {
		t.Error("h264 clip converted")
	}
}
