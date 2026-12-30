package games

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestGameFileName: Title (Year) without a template; the group's template
// with the game's fields; characters file systems refuse are replaced.
func TestGameFileName(t *testing.T) {
	w := &database.GameWanted{
		Title:        "Metroid: Zero",
		Year:         2004,
		System:       "gba",
		ReleaseTitle: "Metroid.Zero.Mission.(USA).GBA-X",
	}

	if got := gameFileName(&config.MediaTypeConfig{}, w); got != "Metroid - Zero (2004)" {
		t.Errorf("default: %q", got)
	}

	g := &config.MediaTypeConfig{Naming: "{{.Game.Title}} [{{.Game.System}}] ({{.Game.Year}})"}
	if got := gameFileName(g, w); got != "Metroid - Zero [gba] (2004)" {
		t.Errorf("template: %q", got)
	}

	// A slash of the title becomes a dash instead of cutting the title.
	if got := gameFileName(
		&config.MediaTypeConfig{},
		&database.GameWanted{Title: "Fate/Grand Order"},
	); got != "Fate-Grand Order" {
		t.Errorf("slash: %q", got)
	}

	if out, err := TestNaming(
		"{{.Game.Title}} ({{.Game.SystemTitle}}, {{.Game.Region}})",
	); err != nil ||
		out != "Super Metroid ("+SystemByID("snes").Title+", USA)" {
		t.Errorf("sample: %q %v", out, err)
	}
}

// TestImportNamed: with a naming template one downloaded ROM takes the
// game's name; without one it keeps its file name.
func TestImportNamed(t *testing.T) {
	tcs := []struct{ naming, want string }{
		{"", "mtrd-zm.gba"},
		{"{{.Game.Title}} ({{.Game.Year}})", "Metroid Zero Mission (2004).gba"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		root := t.TempDir()
		gba, src := filepath.Join(root, "gba"), filepath.Join(root, "dl")
		_ = os.MkdirAll(gba, 0o755)
		_ = os.MkdirAll(src, 0o755)
		_ = os.WriteFile(filepath.Join(src, "mtrd-zm.gba"), []byte("rom"), 0o644)

		g := &config.MediaTypeConfig{Name: "retro", Naming: tc.naming, Data: dataPaths(gba)}

		dest, err := importDownload(
			g,
			&database.GameWanted{Title: "Metroid Zero Mission", Year: 2004, System: "gba"},
			src,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !fileExists(filepath.Join(dest, tc.want)) {
			entries, _ := os.ReadDir(dest)
			t.Errorf("naming %q: %v", tc.naming, entries)
		}
	}
}

// TestImportTarget: the system's folder, the template's name with the
// file's extension, a PC game packed as a zip.
func TestImportTarget(t *testing.T) {
	root := t.TempDir()
	snes, win := filepath.Join(root, "snes"), filepath.Join(root, "eXoWin3x")
	_ = os.MkdirAll(snes, 0o755)
	_ = os.MkdirAll(win, 0o755)

	g := &config.MediaTypeConfig{
		Name:   "retro",
		Naming: "{{.Game.Title}} ({{.Game.Region}})",
		Data:   dataPaths(snes, win),
	}
	w := &database.GameWanted{
		Title:        "Super Metroid",
		Year:         1994,
		System:       "snes",
		ReleaseTitle: "Super Metroid (USA)",
	}

	if got, err := ImportTarget(
		g,
		w,
		"/dl/sm.SFC",
	); err != nil ||
		got != filepath.Join(snes, "Super Metroid (USA).sfc") {
		t.Errorf("snes: %q %v", got, err)
	}

	g.Naming = ""
	if got, _ := ImportTarget(g, w, "/dl/sm.sfc"); got != filepath.Join(snes, "sm.sfc") {
		t.Errorf("without naming: %q", got)
	}

	pc := &database.GameWanted{Title: "Myst", Year: 1993, System: "windows"}
	if got, _ := ImportTarget(g, pc, "/dl/Myst-GOG"); got != filepath.Join(win, "Myst (1993).zip") {
		t.Errorf("pc: %q", got)
	}
}
