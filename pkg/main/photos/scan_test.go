package photos

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()

	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestScanGroup: new files are added with their metadata and sidecar tags,
// unchanged ones aren't read again, removed ones dropped - but not while a
// folder of the group can't be read; skipped folders and small files stay out.
func TestScanGroup(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	copyFile(t, "testdata/sample.jpg", filepath.Join(root, "Urlaub 2021", "a.jpg"))
	copyFile(t, "testdata/nodate.jpg", filepath.Join(root, "b.jpg"))
	copyFile(t, "testdata/nodate.jpg.xmp", filepath.Join(root, "b.jpg.xmp"))
	copyFile(t, "testdata/sample.png", filepath.Join(root, "Wallpaper", "c.png"))
	copyFile(t, "testdata/sample.png", filepath.Join(root, ".hidden", "d.png"))
	copyFile(t, "testdata/sample.webp", filepath.Join(root, "@eaDir", "e.webp"))
	_ = os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644)

	g := &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{
			{CfgPath: &config.PathsConfig{Path: root, Blocked: []string{"wallpaper"}}},
		},
	}

	st := ScanGroup(context.Background(), g)
	if st.Found != 2 || st.Added != 2 || st.Failed != 0 {
		t.Fatalf("first scan: %+v", st)
	}

	all := database.StructscanT[database.Picture](
		false,
		0,
		"select "+database.PictureColumns+" from pictures order by location",
	)
	if len(all) != 2 {
		t.Fatalf("rows: %d", len(all))
	}

	a := all[0]
	if a.Folder != "Urlaub 2021" || a.TakenAt != "2021-07-04 18:30:00" ||
		a.Camera != "Google Pixel 7" ||
		a.Latitude == nil ||
		a.Orientation != 6 {
		t.Errorf("a.jpg: %+v", a)
	}

	b := all[1]
	if b.Folder != "" || b.TakenAt != "2016-09-10 20:53:50" || b.TakenSource != "xmp" ||
		b.Rating != 4 {
		t.Errorf("b.jpg: %+v", b)
	}

	var persons []string
	tgs := database.PictureTags(&b.ID)
	for tgIndex := range tgs {
		tg := tgs[tgIndex]
		if tg.Kind == "person" {
			persons = append(persons, tg.Value)
		}
	}

	if !slices.Equal(persons, []string{"Ben", "Clara"}) {
		t.Errorf("persons of b: %v", persons)
	}

	// A manual tag stays through rescans; an unchanged file isn't read again.
	database.AddPictureTag([]uint{b.ID}, new("tag"), new("Familie"))

	if st := ScanGroup(context.Background(), g); st.Added != 0 || st.Changed != 0 || st.Found != 2 {
		t.Errorf("rescan: %+v", st)
	}

	if !slices.ContainsFunc(
		database.PictureTags(&b.ID),
		func(tg database.PictureTag) bool { return tg.Value == "Familie" },
	) {
		t.Error("manual tag lost")
	}

	// A folder that can't be read (a share down) removes nothing.
	os.Remove(filepath.Join(root, "b.jpg"))

	missing := &config.MediaTypeConfig{
		Name: "family",
		Data: append(
			g.Data,
			config.MediaDataConfig{CfgPath: &config.PathsConfig{Path: filepath.Join(root, "gone")}},
		),
	}
	if st := ScanGroup(
		context.Background(),
		missing,
	); st.Removed != 0 ||
		len(st.RootsMissing) != 1 {
		t.Errorf("with a missing root: %+v", st)
	}

	if st := ScanGroup(context.Background(), g); st.Removed != 1 {
		t.Errorf("removed: %+v", st)
	}

	if len(database.PictureTags(&b.ID)) != 0 {
		t.Error("tags of the removed picture stay")
	}

	// Files below the path's min_size are skipped.
	small := &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{
			{CfgPath: &config.PathsConfig{Path: root, MinSizeByte: 100 << 10}},
		},
	}
	if st := ScanGroup(context.Background(), small); st.Found != 0 {
		t.Errorf("min size: %+v", st)
	}
}
