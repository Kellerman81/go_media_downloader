package games

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

func touch(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestScanGroup: system folders (with roms/ or without), frontend media
// and unknown folders left out, eXo zips with LaunchBox covers; removed
// files dropped unless a folder is missing.
func TestScanGroup(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	roms := filepath.Join(root, "roms")
	touch(t, filepath.Join(roms, "snes", "roms", "Super Mario World (USA).sfc"))
	touch(t, filepath.Join(roms, "snes", "roms", "Super Mario World (USA).txt"))
	touch(t, filepath.Join(roms, "snes", "bios", "snes.zip"))
	touch(t, filepath.Join(roms, "snes", "videos", "Super Mario World (USA).mp4"))
	touch(t, filepath.Join(roms, "gba", "Advance Wars (Europe).gba"))
	// .md: the ROM in a Mega Drive/Genesis folder, a readme elsewhere.
	touch(t, filepath.Join(roms, "genesis", "Sonic the Hedgehog (Europe).md"))
	touch(t, filepath.Join(roms, "snes", "roms", "README.md"))
	touch(t, filepath.Join(roms, "config", "snes.json"))
	win := filepath.Join(root, "eXoWin3x", "eXo", "eXoWin3x")
	touch(t, filepath.Join(win, "1942 - The Pacific Air War Gold (1994).zip"))
	touch(t, filepath.Join(win, "Myst (1993).zip"))
	cover := filepath.Join(
		root,
		"eXoWin3x",
		"Images",
		"Windows 3x",
		"Box - Front",
		"1942_ The Pacific Air War Gold-01.jpg",
	)
	touch(t, cover)

	g := &config.MediaTypeConfig{Name: "retro", Data: dataPaths(roms, win)}

	st := ScanGroup(context.Background(), g)
	if st.Found != 5 || st.Added != 5 || len(st.Missing) != 0 {
		t.Fatalf("scan: %+v", st)
	}

	all := database.StructscanT[database.Game](
		false,
		0,
		"select "+database.GameColumns+" from games order by title",
	)
	got := map[string]database.Game{}

	for allIndex := range all {
		gm := all[allIndex]
		got[gm.Title] = gm
	}

	if got["Sonic the Hedgehog"].System != "segaMD" {
		t.Errorf("Mega Drive ROM: %+v", got["Sonic the Hedgehog"])
	}

	if s := got["Super Mario World"]; s.System != "snes" || s.Region != "USA" {
		t.Errorf("snes game: %+v", s)
	}

	if a := got["Advance Wars"]; a.System != "gba" {
		t.Errorf("gba game without roms/ folder: %+v", a)
	}

	if w := got["1942 - The Pacific Air War Gold"]; w.System != "windows" || w.Year != 1994 ||
		w.Cover != cover {
		t.Errorf("eXo game: %+v", w)
	}

	if got["Myst"].Cover != "" {
		t.Error("cover of a game without one")
	}

	// A data folder holding the collection's folder: the launch folder beside
	// the zips holds start files, not games.
	col := t.TempDir()
	touch(t, filepath.Join(col, "eXoWin3x", "SimCity 2000 (1993).zip"))
	touch(t, filepath.Join(col, "eXoWin3x", "!win3x", "SimC23x", "dosbox.conf"))
	touch(t, filepath.Join(col, "eXoWin3x", "!win3x", "SimC23x", "SimCity 2000 (1993).bat"))

	if st := ScanGroup(
		context.Background(),
		&config.MediaTypeConfig{Name: "col", Data: dataPaths(col)},
	); st.Found != 1 {
		t.Errorf("collection with a launch folder: %+v", st)
	}

	os.Remove(filepath.Join(win, "Myst (1993).zip"))

	missing := &config.MediaTypeConfig{
		Name: "retro",
		Data: dataPaths(roms, win, filepath.Join(root, "gone")),
	}
	if st := ScanGroup(context.Background(), missing); st.Removed != 0 || len(st.Missing) != 1 {
		t.Errorf("with a missing folder: %+v", st)
	}

	if st := ScanGroup(context.Background(), g); st.Removed != 1 || st.Found != 4 {
		t.Errorf("after removing: %+v", st)
	}
}

// dataPaths are resolved data entries of the folders.
func dataPaths(dirs ...string) []config.MediaDataConfig {
	out := make([]config.MediaDataConfig, len(dirs))
	for directoryIndex := range dirs {
		out[directoryIndex].CfgPath = &config.PathsConfig{Path: dirs[directoryIndex]}
	}

	return out
}

// TestFolders: a folder named after a system holds its games, one with
// system subfolders is a ROM folder, others name their own system.
func TestFolders(t *testing.T) {
	root := t.TempDir()
	items := []string{
		"roms/snes",
		"roms/config",
		"eXoDOS/eXo/eXoDOS",
		"eXoScummVM/eXo/eXoScummVM",
		"eXoAppleIIGS/eXo/eXoAppleIIGS",
	}
	for itemIndex := range items {
		d := items[itemIndex]
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
	}

	g := &config.MediaTypeConfig{
		Data: dataPaths(
			filepath.Join(root, "roms"),
			filepath.Join(root, "eXoDOS/eXo/eXoDOS"),
			filepath.Join(
				root,
				"eXoScummVM/eXo/eXoScummVM",
			),
			filepath.Join(root, "eXoAppleIIGS/eXo/eXoAppleIIGS"),
			filepath.Join(root, "gone"),
		),
	}

	fl, missing := folders(g)

	var got []string
	for flIndex := range fl {
		f := fl[flIndex]
		got = append(got, fmt.Sprintf("%s:%v:%s", filepath.Base(f.dir), f.roms, f.system))
	}

	if want := "roms:true:,eXoDOS:false:dos,eXoScummVM:false:scummvm,eXoAppleIIGS:false:appleiigs"; logger.JoinStringsSep(
		got,
		",",
	) != want ||
		len(missing) != 1 {
		t.Errorf("folders: %v, missing %v", got, missing)
	}

	if dir, err := targetDir(
		g,
		"nes",
	); err != nil ||
		dir != filepath.Join(root, "roms", "nes", "roms") {
		t.Errorf("new system folder: %s %v", dir, err)
	}
}

// TestDeleteGame: a file is deleted, an unpacked game with its folder, a
// dump folder whole; nothing outside or being a data path is touched.
func TestDeleteGame(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	roms := filepath.Join(root, "roms")
	file := filepath.Join(roms, "snes", "Mario (USA).sfc")
	touch(t, file)
	unpacked := filepath.Join(roms, "snes", "Zelda (USA)")
	touch(t, filepath.Join(unpacked, unpackedMarker))
	touch(t, filepath.Join(unpacked, "zelda.sfc"))
	outside := filepath.Join(root, "other", "Doom.zip")
	touch(t, outside)

	cfg := &config.MediaTypeConfig{Name: "retro", Data: dataPaths(roms)}

	locs := []string{file, filepath.Join(unpacked, "zelda.sfc")}
	for locIndex := range locs {
		loc := locs[locIndex]
		g := database.Game{
			MediaGroup: "retro",
			System:     "snes",
			Location:   loc,
			Title:      filepath.Base(loc),
		}
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}

		g2 := database.StructscanT[database.Game](false, 1, "select "+database.GameColumns+" from games where location = ?", &loc)[0]
		if err := deleteGame(cfg, &g2); err != nil {
			t.Fatalf("%s: %v", loc, err)
		}

		if got, _ := database.GetGame(&g2.ID); got != nil && got.ID != 0 {
			t.Errorf("%s: row left", loc)
		}
	}

	if fileExists(file) || fileExists(unpacked) {
		t.Error("files left")
	}

	if !fileExists(filepath.Join(roms, "snes")) {
		t.Error("the system folder was deleted")
	}

	items := []string{outside, roms, filepath.Join(roms, "..", "other", "Doom.zip")}
	for itemIndex := range items {
		loc := items[itemIndex]
		if err := deleteGame(
			cfg,
			&database.Game{ID: 999, MediaGroup: "retro", Location: loc},
		); err == nil {
			t.Errorf("%s deleted", loc)
		}
	}

	if !fileExists(outside) || !fileExists(roms) {
		t.Error("deleted outside the group's folders")
	}
}
