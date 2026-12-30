package photos

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

func TestRenderImagePrefersHEIFDecoder(t *testing.T) {
	if _, err := tags.ResolveFFmpeg(); err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()

	src := filepath.Join(dir, "decoded.png")
	if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=320x240",
		"-frames:v", "1", src).
		CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make a test picture: %v %s", err, out)
	}

	pic := filepath.Join(dir, "IMG_0001.HEIC")
	if err := os.WriteFile(pic, []byte("not a heif container at all"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := &database.Picture{Location: pic}
	render := func() ([]byte, error) {
		return renderImage(
			context.Background(),
			p,
			"scale=64:64",
			[]string{"-f", "image2pipe", "-c:v", "png", "pipe:1"},
		)
	}

	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(must(exec.LookPath("ffmpeg")), filepath.Join(bin, "ffmpeg")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	// Report both errors if neither decoder can read the photo.
	if _, err := render(); err == nil || !strings.Contains(err.Error(), "ffmpeg") ||
		!strings.Contains(err.Error(), "heif-dec") {
		t.Fatalf("without heif-dec: %v", err)
	}

	// Simulate FFmpeg successfully returning a grayscale auxiliary image.
	var gray bytes.Buffer
	if err := png.Encode(&gray, image.NewGray(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pic, gray.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := render(); err != nil {
		t.Fatalf("without heif-dec, FFmpeg should render the grayscale input: %v", err)
	}

	script := "#!/bin/sh\n/bin/cp '" + src + "' \"$2\"\n"
	if err := os.WriteFile(filepath.Join(bin, "heif-dec"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := render()
	if err != nil {
		t.Fatalf("with heif-dec: %d bytes, %v", len(out), err)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decoded.At(10, 10).RGBA()
	if r == g && g == b {
		t.Fatal("render was grayscale despite having a color HEIF decode")
	}
	if !strings.HasSuffix(ThumbPath(p, SizeView), "-"+PreviewRevision(pic)+".webp") ||
		PreviewRevision(pic) == "" {
		t.Fatal("HEIF viewer thumbnail reused the old cache key")
	}
}

func TestToneMappedHEIFDoesNotCacheFFmpegFallback(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	ffmpeg := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(ffmpeg), 0o755); err != nil {
		t.Fatal(err)
	}

	p := &database.Picture{ID: 1, Location: filepath.Join(dir, "hdr.heic")}
	ftyp := []byte("\x00\x00\x00\x14ftypheic\x00\x00\x00\x00tmap")
	if err := os.WriteFile(p.Location, ftyp, 0o600); err != nil {
		t.Fatal(err)
	}

	getList := []func() (string, error){
		func() (string, error) { return Thumb(t.Context(), p, SizeGrid) },
		func() (string, error) { return ViewFile(t.Context(), p) },
	}
	for getIndex := range getList {
		if _, err := getList[getIndex](); err == nil ||
			!strings.Contains(
				err.Error(),
				"tone-mapped primary image requires a working libheif decoder",
			) {
			t.Fatalf("wanted a decoder error instead of FFmpeg fallback: %v", err)
		}
	}
	sizes := []string{SizeGrid, SizeView}
	for sizeIndex := range sizes {
		size := sizes[sizeIndex]
		if _, err := os.Stat(ThumbPath(p, size)); !os.IsNotExist(err) {
			t.Fatalf("cached a fallback for size %s: %v", size, err)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

// TestThumbOfDamagedJPEG: a JPEG ffmpeg can't decode gets its picture from
// the EXIF preview; one without a preview fails once and isn't tried again.
func TestThumbOfDamagedJPEG(t *testing.T) {
	if _, err := tags.ResolveFFmpeg(); err != nil {
		t.Skip("no ffmpeg")
	}

	t.Chdir(t.TempDir())

	preview := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for pixIndex := 0; pixIndex < len(preview.Pix); pixIndex += 4 {
		preview.Pix[pixIndex], preview.Pix[pixIndex+3] = 255, 255
	}

	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, preview, nil); err != nil {
		t.Fatal(err)
	}

	pic := "DSCF0391.JPG"
	if err := os.WriteFile(pic, damagedJPEG(t, jpg.Bytes()), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := runImageFFmpeg(context.Background(), "ffmpeg", pic, 0, "scale=8:8",
		[]string{"-f", "image2pipe", "-c:v", "png", "pipe:1"}); err == nil {
		t.Skip("this ffmpeg decodes the damaged test picture")
	}

	out, err := renderImage(context.Background(), &database.Picture{Location: pic}, "scale=8:8",
		[]string{"-f", "image2pipe", "-c:v", "png", "pipe:1"})
	if err != nil {
		t.Fatalf("damaged JPEG with a preview: %v", err)
	}

	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}

	if r, g, _, _ := decoded.At(4, 4).RGBA(); r < 0xc000 || g > 0x4000 {
		t.Fatalf("not the red preview: r=%x g=%x", r, g)
	}

	// Without a preview: an error, remembered for the file.
	if err := os.WriteFile(pic, damagedJPEG(t, nil), 0o644); err != nil {
		t.Fatal(err)
	}

	p := &database.Picture{ID: 7, Location: pic, FileMtime: 1}
	if _, err := Thumb(context.Background(), p, SizeGrid); err == nil ||
		errors.Is(err, ErrThumbFailedBefore) || strings.Count(err.Error(), "\n") > 0 {
		t.Fatalf("first try: %v", err)
	}

	if _, err := Thumb(context.Background(), p, SizeGrid); !errors.Is(err, ErrThumbFailedBefore) {
		t.Fatalf("second try: %v", err)
	}
}

// TestRemoveStaleThumbsKeepsOtherFolders: only the 00..ff folders of made
// pictures are cleaned; face crops and live clips next to them stay.
func TestRemoveStaleThumbsKeepsOtherFolders(t *testing.T) {
	t.Chdir(t.TempDir())

	stale := filepath.Join(CacheDir(), "0a", "10-grid-abc.webp")
	keep := []string{
		filepath.Join(CacheDir(), "faces", "5.webp"),
		filepath.Join(CacheDir(), "live", "7.webp"),
		filepath.Join(CacheDir(), "0a", "11-grid-abc.part.webp"),
	}

	all := append([]string{stale}, keep...)
	for pathIndex := range all {
		if err := os.MkdirAll(filepath.Dir(all[pathIndex]), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(all[pathIndex], []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	removeStaleThumbs(nil)

	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Error("the stale thumbnail stayed")
	}

	for keepIndex := range keep {
		if _, err := os.Stat(keep[keepIndex]); err != nil {
			t.Errorf("%s removed", keep[keepIndex])
		}
	}
}

// TestScreenFile: a big JPEG is shown from a smaller picture that keeps its
// size ratio, turn and color profile; other files and zooming in get the
// file itself.
func TestScreenFile(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()
	t.Chdir(dir)

	file := filepath.Join(dir, "a.jpg")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i",
		"nullsrc=s=3000x2000,geq=random(1)*255:128:128", "-frames:v", "1", "-q:v", "2", file).
		CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	icc := make([]byte, 129)
	binary.BigEndian.PutUint32(icc, uint32(len(icc)))
	copy(icc[16:], "RGB ")

	img := must(os.ReadFile(file))
	seg := append([]byte(iccHeader+"\x01\x01"), icc...)
	img = slices.Concat(img[:2], jpegSegment(0xE2, seg), img[2:])

	if err := os.WriteFile(file, img, 0o644); err != nil {
		t.Fatal(err)
	}

	p := &database.Picture{ID: 7, Location: file, FileSize: int64(len(img)), Orientation: 6}

	out, err := ScreenFile(t.Context(), p)
	if err != nil || out != ThumbPath(p, SizeScreen) {
		t.Fatalf("screen: %q, %v", out, err)
	}

	made := must(os.ReadFile(out))
	if !bytes.Contains(made[:300], slices.Concat([]byte("ICCP\x81\x00\x00\x00"), icc)) {
		t.Error("the color profile is missing")
	}

	if int(binary.LittleEndian.Uint32(made[4:])) != len(made)-8 || len(made) >= len(img) {
		t.Errorf("%d bytes from %d, header %d", len(made), len(img), binary.LittleEndian.Uint32(made[4:]))
	}

	var m Meta

	webpChunks(made, &m)

	if m.Width != 1365 && m.Width != 1366 || m.Height != 2048 {
		t.Errorf("size %dx%d", m.Width, m.Height)
	}

	if res, err := exec.Command(ffmpeg, "-v", "error", "-i", out, "-f", "null", "-").CombinedOutput(); err != nil || len(res) > 0 {
		t.Errorf("not a readable picture: %v %s", err, res)
	}

	if got, err := ViewFile(t.Context(), p); got != file || err != nil {
		t.Errorf("zoomed in: %q, %v", got, err)
	}

	// Broken: the browser gets the file and shows what it can.
	bad := &database.Picture{ID: 8, Location: filepath.Join(dir, "bad.jpg"), FileSize: screenMin + 1}
	if err := os.WriteFile(bad.Location, []byte("\xff\xd8 no picture"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, err := ScreenFile(t.Context(), bad); got != bad.Location || err != nil {
		t.Errorf("damaged: %q, %v", got, err)
	}

	for _, small := range []*database.Picture{
		{Location: "a.jpg", FileSize: screenMin},
		{Location: "a.gif", FileSize: screenMin + 1},
		{Location: "a.png", FileSize: screenMin + 1},
	} {
		if ScreenPicture(small) {
			t.Errorf("%s (%d) isn't shown as it is", small.Location, small.FileSize)
		}
	}
}

// TestThumbReplacesEmptyFile: an empty made picture is made again.
func TestThumbReplacesEmptyFile(t *testing.T) {
	if _, err := tags.ResolveFFmpeg(); err != nil {
		t.Skip("no ffmpeg")
	}

	sample, err := filepath.Abs("testdata/sample.jpg")
	if err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())

	p := &database.Picture{ID: 8, Location: sample, FileMtime: 1}

	out := ThumbPath(p, SizeGrid)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(out, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Thumb(context.Background(), p, SizeGrid); err != nil || !Made(out) {
		t.Fatalf("not made again: %v", err)
	}
}

// TestRunImageFFmpegWithoutPicture: ffmpeg succeeding without a picture is an
// error, for a file and for the pipe.
func TestRunImageFFmpegWithoutPicture(t *testing.T) {
	if _, err := exec.LookPath("true"); err != nil {
		t.Skip("no true")
	}

	file := filepath.Join(t.TempDir(), "out.webp")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	targets := []string{"pipe:1", file, file + ".missing"}
	for i := range targets {
		if _, err := runImageFFmpeg(context.Background(), "true", "a.jpg", 0, "null",
			[]string{targets[i]}); err == nil {
			t.Errorf("%s: no error", targets[i])
		}
	}
}
