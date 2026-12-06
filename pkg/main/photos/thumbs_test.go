package photos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// TestRenderImageHEIFFallback: a HEIF file ffmpeg can't open is decoded by
// heif-dec instead; without heif-dec both reasons are reported.
func TestRenderImageHEIFFallback(t *testing.T) {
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

	// No heif-dec: ffmpeg's and the missing decoder's reason.
	t.Setenv("PATH", filepath.Dir(must(exec.LookPath("ffmpeg"))))

	if _, err := render(); err == nil || !strings.Contains(err.Error(), "ffmpeg") ||
		!strings.Contains(err.Error(), "heif-dec") {
		t.Fatalf("without heif-dec: %v", err)
	}

	// A heif-dec that writes the decoded picture to its second argument.
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	script := "#!/bin/sh\ncp '" + src + "' \"$2\"\n"
	if err := os.WriteFile(filepath.Join(bin, "heif-dec"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := render()
	if err != nil || len(out) < 8 || string(out[1:4]) != "PNG" {
		t.Fatalf("with heif-dec: %d bytes, %v", len(out), err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}
