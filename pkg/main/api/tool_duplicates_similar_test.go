package api

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

func TestDHash(t *testing.T) {
	px := make([]byte, 72)
	for r := range 8 {
		for c := range 9 {
			px[r*9+c] = byte(200 - c*20) // brighter to the left: every bit set
		}
	}

	if h, err := dHash(px); err != nil || h != ^uint64(0) {
		t.Errorf("falling rows: %x %v", h, err)
	}

	if _, err := dHash(px[:71]); err == nil {
		t.Error("short input accepted")
	}

	if name, d := dupPrecision("bogus"); name != "high" || d != 6 {
		t.Errorf("default precision: %s %d", name, d)
	}
}

// TestSimilarPictures: a smaller, re-saved JPEG of a picture is found with
// it, another picture isn't; the second search takes the hashes from the
// cache.
func TestSimilarPictures(t *testing.T) {
	if _, err := tags.ResolveFFmpeg(); err != nil {
		t.Skip("needs ffmpeg")
	}

	dir := t.TempDir()

	cfg := config.MainConfig{Media: config.MediaConfig{
		Pictures: []config.MediaTypeConfig{
			{Name: "Fam", Data: []config.MediaDataConfig{{TemplatePath: "alpha"}}},
		},
	}}
	cfg.General.CoverCacheDir = filepath.Join(dir, "covers")
	useTestConfig(t, cfg)

	scene := func(w, h int, flip bool) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				v := uint8(255 * x / w)
				if flip {
					v = 255 - v
				}

				if (x-w/3)*(x-w/3)+(y-h/2)*(y-h/2) < (h/4)*(h/4) { // a dark disc
					v /= 4
				}

				img.Set(x, y, color.RGBA{v, uint8(255 * y / h), 128, 255})
			}
		}

		return img
	}

	save := func(name string, img image.Image) string {
		p := filepath.Join(dir, name)

		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()

		if filepath.Ext(name) == ".png" {
			err = png.Encode(f, img)
		} else {
			err = jpeg.Encode(f, img, &jpeg.Options{Quality: 60})
		}

		if err != nil {
			t.Fatal(err)
		}

		return p
	}

	a := save("a.png", scene(640, 480, false))
	b := save("b.jpg", scene(320, 240, false))
	c := save("c.png", scene(640, 480, true))

	if err := database.ExecNErr(
		"insert into pictures (id, media_group, location, folder, file_size, file_mtime, width, height) values " +
			"(1, 'Fam', '" + a + "', 'x', 3, 1, 640, 480), (2, 'Fam', '" + b + "', 'x', 2, 1, 320, 240), " +
			"(3, 'Fam', '" + c + "', 'x', 3, 1, 640, 480)",
	); err != nil {
		t.Fatal(err)
	}

	photos := dupKindOf("photo")
	m := photos.mode("similar")

	_, d := dupPrecision("high")

	pr := &dupProgress{}

	sets := dupSets(context.Background(), photos, m, "", d, pr)
	if len(sets) != 1 ||
		len(sets) == 1 && (len(sets[0]) != 2 || sets[0][0].ID != 1 || sets[0][1].ID != 2) {
		t.Fatalf("sets %+v", sets)
	}

	if pr.done.Load() != 3 || pr.total.Load() != 3 {
		t.Errorf("progress %d/%d", pr.done.Load(), pr.total.Load())
	}

	if len(loadDupHashes()) != 3 {
		t.Errorf("hash cache: %v", loadDupHashes())
	}

	// From the cache: the same sets without ffmpeg runs (the thumbnails
	// may go).
	if err := os.RemoveAll(filepath.Join(dir, "photos", "01")); err != nil {
		t.Fatal(err)
	}

	if again := dupSets(context.Background(), photos, m, "Fam", d, nil); len(again) != 1 {
		t.Errorf("from the cache: %+v", again)
	}
}
