package games

import (
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"testing"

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
