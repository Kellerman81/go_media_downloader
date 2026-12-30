package games

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestWebTree: a zip's files without the folders all of them are in,
// listed per folder like ScummVM's index.json; an unpacked folder the same
// way, without its marker.
func TestWebTree(t *testing.T) {
	dir := t.TempDir()
	z := filepath.Join(dir, "Monkey (DOS).zip")
	writeZip(t, z, map[string][]byte{
		"Monkey (DOS)/Monkey (DOS)/MONKEY.000":   {1, 2, 3},
		"Monkey (DOS)/Monkey (DOS)/SOUNDS/A.VOC": {1},
		"Monkey (DOS)/Monkey (DOS)/index.json":   {1},
	})

	index := func(tr *WebTree, d string) map[string]any {
		t.Helper()

		b, ok := tr.Index(d)
		if !ok {
			t.Fatalf("no folder %q", d)
		}

		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}

		return m
	}

	tr, err := OpenWebTree(&database.Game{Location: z})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()

	root := index(tr, "")
	if len(root) != 2 || root["MONKEY.000"] != float64(3) || root["SOUNDS"] == nil {
		t.Errorf("top: %v (the zip's two folders off, its index.json left out)", root)
	}

	if sub := index(tr, "SOUNDS"); sub["A.VOC"] != float64(1) {
		t.Errorf("SOUNDS: %v", sub)
	}

	if _, ok := tr.Index("NONE"); ok {
		t.Error("a folder that isn't there is listed")
	}

	r, size, err := tr.Open("MONKEY.000")
	if err != nil || size != 3 {
		t.Fatalf("open: %v, %d bytes", err, size)
	}

	b, _ := io.ReadAll(r)
	r.Close()

	if len(b) != 3 {
		t.Errorf("read %d bytes", len(b))
	}

	// An unpacked game: its folder, without the marker.
	game := filepath.Join(dir, "Loom (DOS)")
	touch(t, filepath.Join(game, "LOOM", "000.LFL"))
	touch(t, filepath.Join(game, unpackedMarker))

	ft, err := OpenWebTree(&database.Game{Location: filepath.Join(game, "LOOM", "000.LFL")})
	if err != nil {
		t.Fatal(err)
	}
	defer ft.Close()

	if top := index(ft, ""); len(top) != 1 || top["000.LFL"] == nil {
		t.Errorf("unpacked: %v", top)
	}
}

// TestWindowsPrograms: Windows programs only (no DOS programs, installers
// or other files), the one named like the game first, then the shallow
// and big ones; paths as in the whole zip.
func TestWindowsPrograms(t *testing.T) {
	big := append(exe("PE"), make([]byte, 4096)...)

	z := filepath.Join(t.TempDir(), "Pinball (1996).zip")
	writeZip(t, z, map[string][]byte{
		"Pinball (1996)/SETUP.EXE":        exe("PE"),
		"Pinball (1996)/TOOLS/CONFIG.EXE": exe("PE"),
		"Pinball (1996)/TOOLS/EDIT.EXE":   big,
		"Pinball (1996)/LAUNCH.EXE":       exe("NE"),
		"Pinball (1996)/BIN/PINBALL.EXE":  exe("PE"),
		"Pinball (1996)/DOSVER.EXE":       exe(""),
		"Pinball (1996)/README.TXT":       {1},
	})

	got := WindowsPrograms(&database.Game{Title: "Pinball", Location: z})
	want := []string{
		"Pinball (1996)/BIN/PINBALL.EXE",
		"Pinball (1996)/LAUNCH.EXE",
		"Pinball (1996)/TOOLS/EDIT.EXE",
	}

	if !slices.Equal(got, want) {
		t.Errorf("programs %v, want %v", got, want)
	}
}

// TestWebTreeVersions: a zip of several releases offers the top-most
// folders with game files (DOS EGA first; notes don't count); Within is
// one of them.
func TestWebTreeVersions(t *testing.T) {
	z := filepath.Join(t.TempDir(), "Cauldron (Multi-Platform).zip")
	writeZip(t, z, map[string][]byte{
		"Cauldron (Multi-Platform)/Cauldron (Amiga)/logdir":           {1},
		"Cauldron (Multi-Platform)/Cauldron (DOS)/menu.txt":           {1},
		"Cauldron (Multi-Platform)/Cauldron (DOS)/Cauldron CGA/BCDIR": {1},
		"Cauldron (Multi-Platform)/Cauldron (DOS)/Cauldron EGA/BCDIR": {1, 2},
		"Cauldron (Multi-Platform)/Cauldron (DOS)/Cauldron EGA/VOL.0": {1},
		"Cauldron (Multi-Platform)/Cauldron (DOS)/Cauldron EGA/SND/1": {1},
	})

	tr, err := OpenWebTree(&database.Game{Location: z})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()

	vs := tr.Versions()
	want := []string{
		"Cauldron (DOS)/Cauldron EGA",
		"Cauldron (DOS)/Cauldron CGA",
		"Cauldron (Amiga)",
	}
	if !slices.Equal(vs, want) {
		t.Fatalf("versions %v", vs)
	}

	b, _ := tr.Within(vs[0]).Index("")

	var top map[string]any
	if err := json.Unmarshal(b, &top); err != nil || len(top) != 3 || top["BCDIR"] != float64(2) {
		t.Errorf("DOS version: %s", b)
	}
}

// TestActiveVersion: a release the Cache Manager installed is used until
// its folder is emptied; then the built-in one is again.
func TestActiveVersion(t *testing.T) {
	root := t.TempDir()
	useConfig(t, config.MainConfig{General: config.GeneralConfig{
		LibrarySettings: config.LibrarySettings{CoverCacheDir: filepath.Join(root, "covers")},
	}})

	if v := EJSActiveVersion(); v != EJSVersion {
		t.Fatalf("before an update: %q", v)
	}

	if err := setActiveVersion("emulatorjs", "4.3.0"); err != nil {
		t.Fatal(err)
	}

	if v := EJSActiveVersion(); v != "4.3.0" ||
		ejsDir() != filepath.Join(root, "emulatorjs", "4.3.0") {
		t.Fatalf("after an update: %q %s", v, ejsDir())
	}

	if err := os.RemoveAll(filepath.Join(root, "emulatorjs")); err != nil {
		t.Fatal(err)
	}

	if v := EJSActiveVersion(); v != EJSVersion {
		t.Fatalf("after emptying: %q", v)
	}

	// An installed Boxedwine release is fetched again from its own archive.
	zip := "https://github.com/danoon2/Boxedwine/releases/download/26R2.0/Boxedwine26R2Web.zip"
	if err := os.MkdirAll(playerDir("boxedwine"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(playerDir("boxedwine"), "source"),
		[]byte("26R2.0 "+zip+"\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	if got := boxedwineReleaseZip("26R2.0"); got != zip {
		t.Errorf("installed release: %s", got)
	}

	if got := boxedwineReleaseZip(BoxedwineVersion); got != boxedwineZip {
		t.Errorf("built-in release: %s", got)
	}

	bads := []string{"../x", "", "a b", "26R2/../.."}
	for badIndex := range bads {
		bad := bads[badIndex]
		if err := InstallEJS(context.Background(), bad); err == nil {
			t.Errorf("version %q accepted", bad)
		}
	}
}

// TestFetchBoxedwine: the multi-threaded build of a 26R1 release
// (MultiThreaded/) and of a 26R2 release (<top>/www/mt/, the Wine file
// system in www/data/ named by index.html) end up under the same names.
func TestFetchBoxedwine(t *testing.T) {
	build := []string{
		"boxedwine.html",
		"boxedwine-shell.js",
		"boxedwine.css",
		"boxedwine.js",
		"boxedwine.wasm",
	}

	r1 := map[string]string{"MultiThreaded/boxedwine.zip": "root", "SingleThreaded/boxedwine.js": "st"}
	r2 := map[string]string{
		"B-Web/www/index.html":            `<a href="st-jit/boxedwine.html?root=Wine11-web.zip&amp;app=pinball.zip">`,
		"B-Web/www/data/Wine11-web.zip":   "root",
		"B-Web/www/data/pinball.zip":      "a bigger demo that is not the root",
		"B-Web/www/mt/fsfs.js":            "fsfs",
		"B-Web/www/st/boxedwine.js":       "st",
		"B-Web/launchers/source/main.go":  "x",
		"B-Web/www/mt-jit/boxedwine.wasm": "jit",
	}

	for i := range build {
		r1["MultiThreaded/"+build[i]] = "mt"
		r2["B-Web/www/mt/"+build[i]] = "mt"
	}

	cases := []struct {
		name  string
		files map[string]string
		fsfs  bool
	}{{"26R1", r1, false}, {"26R2", r2, true}}

	for caseIndex := range cases {
		tc := &cases[caseIndex]
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestZip(t, filepath.Join(dir, "release.zip"), tc.files)

			if err := fetchBoxedwine(t.Context(), dir, "http://127.0.0.1:1/unused.zip"); err != nil {
				t.Fatal(err)
			}

			for i := range build {
				if b, err := os.ReadFile(filepath.Join(dir, build[i])); err != nil || string(b) != "mt" {
					t.Errorf("%s = %q, %v", build[i], b, err)
				}
			}

			if b, err := os.ReadFile(filepath.Join(dir, "boxedwine.zip")); err != nil || string(b) != "root" {
				t.Errorf("boxedwine.zip = %q, %v", b, err)
			}

			if _, err := os.Stat(filepath.Join(dir, "fsfs.js")); (err == nil) != tc.fsfs {
				t.Errorf("fsfs.js: %v", err)
			}

			if _, err := os.Stat(filepath.Join(dir, ".complete")); err != nil {
				t.Error(err)
			}
		})
	}

	// Without a build the release is refused.
	dir := t.TempDir()
	writeTestZip(t, filepath.Join(dir, "release.zip"), map[string]string{"B-Web/www/st/boxedwine.js": "st"})

	if err := fetchBoxedwine(t.Context(), dir, "http://127.0.0.1:1/unused.zip"); err == nil {
		t.Fatal("a release without the multi-threaded build was accepted")
	}
}

func writeTestZip(t *testing.T, name string, files map[string]string) {
	t.Helper()

	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for entry, content := range files {
		w, err := zw.Create(entry)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
