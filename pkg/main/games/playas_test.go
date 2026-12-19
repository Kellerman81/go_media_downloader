package games

import (
	"archive/zip"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// exe is an MZ program; sig ("PE", "NE", "LE", "") is its new header.
func exe(sig string) []byte {
	b := make([]byte, 0x100)
	copy(b, "MZ")

	if sig != "" {
		binary.LittleEndian.PutUint32(b[0x3c:], 0x80)
		copy(b[0x80:], sig)
	}

	return b
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
	t.Helper()

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}

		w.Write(data)
	}

	zw.Close()
	f.Close()
}

// TestPlayAs: ScummVM and DREAMM zips with a DOS program play as DOS, with
// C64 images as C64; other ScummVM games play in ScummVM, DREAMM ones with
// a Windows program in Boxedwine; DREAMM installers only, Apple IIGS and
// too big Windows games don't play.
func TestPlayAs(t *testing.T) {
	dir := t.TempDir()

	cases := []struct {
		name, system string
		files        map[string][]byte
		want         string // the system that plays it, "" none
	}{
		{"dos", "scummvm", map[string][]byte{"G/MONKEY.EXE": exe("")}, "dos"},
		{
			"extender",
			"dreamm",
			map[string][]byte{"G/DOS/DIG.EXE": exe("LE"), "G/DOS/DOS4GW.EXE": exe("LE")},
			"dos",
		},
		{"com", "scummvm", map[string][]byte{"G/GAME.COM": {0xe9}}, "dos"},
		{
			"windows",
			"scummvm",
			map[string][]byte{"G/Ritter.exe": exe("PE"), "G/old.exe": exe("NE")},
			"scummvm",
		},
		{
			"installer",
			"scummvm",
			map[string][]byte{"G/INSTALL.EXE": exe(""), "G/DATA.000": {1}},
			"scummvm",
		},
		{"data", "scummvm", map[string][]byte{"G/007": {1}}, "scummvm"},
		{"Alice (CD Windows)", "scummvm", map[string][]byte{"G/BOOTDISK.EXE": exe("")}, "scummvm"},
		{"KQ7 (CD DOS, Windows)", "scummvm", map[string][]byte{"G/SIERRA.EXE": exe("")}, "dos"},
		{
			"Grim (Windows)",
			"dreamm",
			map[string][]byte{"G/SETUP.EXE": exe(""), "G/GrimFandango.exe": exe("PE")},
			"windows",
		},
		{"installer only", "dreamm", map[string][]byte{"G/INSTALL.EXE": exe("")}, ""},
		{"apple", "appleiigs", map[string][]byte{"G/GAME.EXE": exe("")}, ""},
		{
			"Adventures (C64)",
			"scummvm",
			map[string][]byte{"G/Disk 1/ADV1.D64": {1}, "G/Disk 1/platform.txt": {1}},
			"c64",
		},
	}

	plays := func(s System) string {
		if s.Playable() {
			return s.ID
		}

		return ""
	}

	for testCaseIndex := range cases {
		tc := cases[testCaseIndex]
		p := filepath.Join(dir, tc.name+".zip")
		writeZip(t, p, tc.files)

		if got := plays(PlayAs(&database.Game{System: tc.system, Location: p})); got != tc.want {
			t.Errorf("%s: plays as %q, want %q", tc.name, got, tc.want)
		}
	}

	if got := PlayAs(
		&database.Game{System: "windows", Location: "big.zip", FileSize: maxWindowsGame + 1},
	); got.Playable() {
		t.Error("a Windows game too big for Boxedwine plays")
	}

	if got := PlayAs(&database.Game{System: "snes", Location: "x.sfc"}); got.EJS != "snes" {
		t.Errorf("snes: %q", got.EJS)
	}
}

// TestPlayOptions: a Windows game also offers DOSBox, a ScummVM game
// DOSBox and Boxedwine besides ScummVM, a console game only its core;
// PlayWith takes an offered choice and falls back to PlayAs otherwise.
func TestPlayOptions(t *testing.T) {
	dir := t.TempDir()

	win := filepath.Join(dir, "Pinball (1995).zip")
	writeZip(t, win, map[string][]byte{"P/PINBALL.EXE": exe("PE")})

	keys := func(g *database.Game) []string {
		var out []string
		items := PlayOptions(g)
		for itemIndex := range items {
			s := items[itemIndex]
			out = append(out, s.Key())
		}

		return out
	}

	w := &database.Game{System: "windows", Location: win, FileSize: 1000}
	if got := keys(w); !slices.Equal(got, []string{"boxedwine", "dos"}) {
		t.Errorf("windows: %v", got)
	}

	sc := &database.Game{
		System:   "scummvm",
		Location: filepath.Join(dir, "missing.zip"),
		FileSize: 1000,
	}
	if got := keys(sc); !slices.Equal(got, []string{"scummvm", "dos", "boxedwine"}) {
		t.Errorf("scummvm: %v", got)
	}

	snes := &database.Game{
		System:   "snes",
		Location: filepath.Join(dir, "Zelda.sfc"),
		FileSize: 1000,
	}
	if got := keys(snes); !slices.Equal(got, []string{"snes"}) {
		t.Errorf("snes: %v", got)
	}

	if got := PlayWith(w, "dos"); got.ID != "dos" {
		t.Errorf("windows as dos: %+v", got)
	}

	if got := PlayWith(snes, "dos"); got.ID != "snes" {
		t.Errorf("snes as dos (not offered): %+v", got)
	}

	big := &database.Game{System: "windows", Location: win, FileSize: maxDOSZip + 1}
	if got := keys(big); slices.Contains(got, "dos") {
		t.Errorf("too big for DOSBox: %v", got)
	}
}
