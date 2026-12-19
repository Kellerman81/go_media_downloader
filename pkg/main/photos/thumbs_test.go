package photos

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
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
