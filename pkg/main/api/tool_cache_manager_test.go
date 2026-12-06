package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCacheFolders: only the program's folders are listed and emptied, the
// kept subfolders stay.
func TestCacheFolders(t *testing.T) {
	root := t.TempDir()
	cd := cacheDirs{root: root, covers: "posters"}

	write := func(rel string, size int) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("posters/movie-1-a.jpg", 10)
	write("gamecovers/01/1-a.webp", 20)
	write("gamecovers/ss/1.png", 30)
	write("jellyfin-web-10.11.11/index.html", 5)
	write("config/config.toml", 7)

	infos, err := cd.infos()
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]int64{}
	for _, f := range infos {
		got[f.dir] = f.bytes
	}

	want := map[string]int64{"posters": 10, "gamecovers": 50, "jellyfin-web-10.11.11": 5}
	if len(got) != len(want) {
		t.Fatalf("folders %v, want %v", got, want)
	}

	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %d bytes, want %d", k, got[k], v)
		}
	}

	if _, ok := cd.folderOf("config"); ok {
		t.Error("config is not a cache folder")
	}

	f, _ := cd.folderOf("gamecovers")
	if freed, err := cd.empty(f, "gamecovers"); err != nil || freed != 20 {
		t.Fatalf("emptied %d bytes, %v; want 20", freed, err)
	}

	if _, err := os.Stat(filepath.Join(root, "gamecovers/ss/1.png")); err != nil {
		t.Error("the looked-up covers are gone")
	}

	if _, err := os.Stat(filepath.Join(root, "gamecovers/01")); !os.IsNotExist(err) {
		t.Error("the resized covers are still there")
	}
}
