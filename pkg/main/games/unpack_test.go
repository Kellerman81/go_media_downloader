package games

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestUnpack: an eXo zip is unpacked without its top folder and deleted;
// the game keeps its id and favorite, the scan lists the folder as one game
// by its main file, and it plays as its content's system.
func TestUnpack(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	dir := filepath.Join(t.TempDir(), "eXoScummVM")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	c64 := filepath.Join(dir, "Adventures (C64).zip")
	writeZip(t, c64, map[string][]byte{
		"Adventures (C64)/Disk 1/ADV1.D64":     {1},
		"Adventures (C64)/Disk 1/platform.txt": {1},
		"Adventures (C64)/Disk 2/ADV2.D64":     {2},
	})

	dos := filepath.Join(dir, "Quest (DOS).zip")
	writeZip(
		t,
		dos,
		map[string][]byte{"QUEST.EXE": exe(""), "DATA.VOL": {1}, "INSTALL.EXE": exe("")},
	)

	grp := &config.MediaTypeConfig{Name: "unpack", Data: dataPaths(dir)}
	ScanGroup(context.Background(), grp)

	game := func(loc string) *database.Game {
		t.Helper()

		items := database.GameFileStates(new("unpack"))
		for itemIndex2 := range items {
			f := items[itemIndex2]
			if f.Location == loc {
				g, err := database.GetGame(&f.ID)
				if err != nil {
					t.Fatal(err)
				}

				return g
			}
		}

		t.Fatalf("no game at %s", loc)

		return nil
	}

	g := game(c64)
	database.ExecN("update games set favorite = 1 where id = ?", &g.ID)

	folder, err := unpack(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}

	ScanGroup(context.Background(), grp)

	if _, err := os.Stat(c64); !os.IsNotExist(err) {
		t.Errorf("zip still there: %v", err)
	}

	main := filepath.Join(folder, "Disk 1", "ADV1.D64")

	u := game(main)
	if u.ID != g.ID || !u.Favorite || u.Title != "Adventures" {
		t.Errorf(
			"unpacked game: id %d (was %d), favorite %v, title %q",
			u.ID,
			g.ID,
			u.Favorite,
			u.Title,
		)
	}

	if n := len(database.GameFileStates(new("unpack"))); n != 2 {
		t.Errorf("%d games, want 2 (the folder is one)", n)
	}

	if got := PlayAs(u).ID; got != "c64" {
		t.Errorf("unpacked C64 game plays as %q", got)
	}

	if ServesFolder(u, PlayAs(u)) || ROMName(u, PlayAs(u)) != "ADV1.D64" {
		t.Errorf(
			"C64 disk goes alone: folder %v, name %q",
			ServesFolder(u, PlayAs(u)),
			ROMName(u, PlayAs(u)),
		)
	}

	if _, err := unpack(context.Background(), game(dos)); err != nil {
		t.Fatal(err)
	}

	ScanGroup(context.Background(), grp)

	d := game(filepath.Join(dir, "Quest (DOS)", "QUEST.EXE"))
	if PlayAs(d).ID != "dos" || !ServesFolder(d, PlayAs(d)) ||
		ROMName(d, PlayAs(d)) != "Quest (DOS).zip" {
		t.Errorf(
			"DOS folder: plays as %q, folder %v, name %q",
			PlayAs(d).ID,
			ServesFolder(d, PlayAs(d)),
			ROMName(d, PlayAs(d)),
		)
	}

	var buf bytes.Buffer
	if err := WriteDirZip(&buf, GameDir(d.Location), d.Location); err != nil {
		t.Fatal(err)
	}

	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		names = append(names, f.Name)
	}

	if !slices.Equal(names, []string{"QUEST.EXE", "DATA.VOL", "INSTALL.EXE"}) {
		t.Errorf("folder zip: %v (main first, no marker)", names)
	}
}

// TestUnpackUnsafe: a zip with a path out of its folder is refused and
// leaves nothing behind.
func TestUnpackUnsafe(t *testing.T) {
	dir := t.TempDir()
	evil := filepath.Join(dir, "Evil.zip")
	writeZip(t, evil, map[string][]byte{"../escaped.txt": {1}, "GAME.COM": {1}})

	if _, err := unpack(context.Background(), &database.Game{Location: evil}); err == nil {
		t.Fatal("unsafe zip unpacked")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !fileExists(evil) {
		t.Errorf("left behind: %v", entries)
	}

	if fileExists(filepath.Join(filepath.Dir(dir), "escaped.txt")) {
		t.Error("file written outside")
	}
}
