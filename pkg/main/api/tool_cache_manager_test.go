package api

import (
	"os"
	"path/filepath"
	"strings"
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
	for infoIndex := range infos {
		f := infos[infoIndex]
		got[f.dir] = f.bytes
	}

	want := map[string]int64{"posters": 10, "gamecovers": 50, "jellyfin-web-10.11.11": 5}
	if len(got) != len(want) {
		t.Fatalf("folders %v, want %v", got, want)
	}

	for wantKey, v := range want {
		if got[wantKey] != v {
			t.Errorf("%s: %d bytes, want %d", wantKey, got[wantKey], v)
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

// TestRenderKeepDays: each cache_keep_days entry is a row of its folder
// (also one this version doesn't know) and days; the new row has the
// folder selection.
func TestRenderKeepDays(t *testing.T) {
	out := renderComponentToString(
		renderKeepDays("general_CacheKeepDays", []string{"karaoke=14", " Old = 3"}),
	)

	for _, want := range []string{
		`<option value="karaoke" selected>Karaoke (karaoke)</option>`,
		`name="general_CacheKeepDays_value" value="14"`,
		`<option selected value="old">old</option>`,
		`name="general_CacheKeepDays_value" value="3"`,
		`name="general_CacheKeepDays_key__present"`,
		`&lt;option value=&#34;subs&#34;&gt;`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}

	if karaokePrecacheWarning("movies", nil) != nil {
		t.Error("a movie group got the karaoke warning")
	}

	if out := renderComponentToString(
		karaokePrecacheWarning("music", []string{"karaoke"}),
	); !strings.Contains(out, "alert-warning") {
		t.Errorf("music group with karaoke: %s", out)
	}
}
