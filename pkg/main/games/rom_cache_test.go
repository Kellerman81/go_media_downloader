package games

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestCachedPack: a package is built once and then taken from the cache;
// a failed build leaves nothing; an old package goes at the next build.
func TestCachedPack(t *testing.T) {
	t.Chdir(t.TempDir())

	if config.GetSettingsGeneral() != nil && config.GetSettingsGeneral().CoverCacheDir != "" {
		t.Skip("a cover cache folder is configured")
	}

	builds := 0
	build := func(w io.Writer) error {
		builds++
		_, err := io.WriteString(w, "pack")

		return err
	}

	key := PackKey("/g/a.zip", 10, 20, "dos", "")
	if key == PackKey("/g/a.zip", 10, 21, "dos", "") ||
		key == PackKey("/g/a.zip", 10, 20, "boxedwine", "") {
		t.Fatal("the key doesn't follow the file or the player")
	}

	p1, err := CachedPack(key, build)
	if err != nil {
		t.Fatal(err)
	}

	p2, err := CachedPack(key, build)
	if err != nil || p1 != p2 || builds != 1 {
		t.Fatalf("second: %s %v, builds %d", p2, err, builds)
	}

	if b, _ := os.ReadFile(p1); string(b) != "pack" {
		t.Errorf("content %q", b)
	}

	if _, err := CachedPack(
		PackKey("/g/b.zip", 1, 1, "", ""),
		func(io.Writer) error { return errors.New("boom") },
	); err == nil {
		t.Error("a failed build gave a package")
	}

	old := time.Now().Add(-packMaxAge - time.Hour)
	if err := os.Chtimes(p1, old, old); err != nil {
		t.Fatal(err)
	}

	prunePacks(filepath.Dir(p1))

	entries, _ := os.ReadDir(filepath.Dir(p1))
	if len(entries) != 0 {
		t.Errorf("left in the cache: %v", entries)
	}
}
