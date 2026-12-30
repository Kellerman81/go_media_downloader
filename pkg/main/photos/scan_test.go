package photos

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/testclean"
)

// TestMain removes the cache folder the tests of made pictures write.
func TestMain(m *testing.M) { testclean.Main(m) }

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

// TestSetFileDate: a new file date of a scanned picture goes into its row
// (the taken date with it only when it came from the file) and the made
// pictures follow under the new name; a file not in the library is left
// to the scan.
func TestSetFileDate(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	noDate := filepath.Join(root, "b.jpg")
	withExif := filepath.Join(root, "a.jpg")
	copyFile(t, "testdata/nodate.jpg", noDate)
	copyFile(t, "testdata/sample.jpg", withExif)

	g := &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{{CfgPath: &config.PathsConfig{Path: root}}},
	}

	if st := ScanGroup(context.Background(), g); st.Added != 2 {
		t.Fatalf("scan: %+v", st)
	}

	before, err := database.GetPictureByLocation(&noDate)
	if err != nil || before.TakenSource != "file" {
		t.Fatalf("picture %+v, %v", before, err)
	}

	exifBefore, _ := database.GetPictureByLocation(&withExif)

	thumb := ThumbPath(before, SizeGrid)
	if err := os.MkdirAll(filepath.Dir(thumb), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(thumb, []byte("webp"), 0o644); err != nil {
		t.Fatal(err)
	}

	taken := time.Date(2017, 3, 12, 13, 21, 51, 0, time.UTC)
	files := []string{noDate, withExif}
	for fileIndex := range files {
		if err := os.Chtimes(files[fileIndex], taken, taken); err != nil {
			t.Fatal(err)
		}

		if !SetFileDate(&files[fileIndex]) {
			t.Fatalf("%s not updated", files[fileIndex])
		}
	}

	after, _ := database.GetPictureByLocation(&noDate)
	if after.FileMtime != taken.Unix() ||
		after.TakenAt != wallClock(taken.In(time.Local)).Format(time.DateTime) {
		t.Errorf("no date picture: mtime %d taken %q", after.FileMtime, after.TakenAt)
	}

	if _, err := os.Stat(ThumbPath(after, SizeGrid)); err != nil {
		t.Errorf("thumbnail not renamed: %v", err)
	}

	exifAfter, _ := database.GetPictureByLocation(&withExif)
	if exifAfter.TakenAt != exifBefore.TakenAt || exifAfter.FileMtime != taken.Unix() {
		t.Errorf(
			"exif picture: taken %q (was %q), mtime %d",
			exifAfter.TakenAt,
			exifBefore.TakenAt,
			exifAfter.FileMtime,
		)
	}

	if st := ScanGroup(context.Background(), g); st.Changed != 0 {
		t.Errorf("scan after reads again: %+v", st)
	}

	missing := filepath.Join(root, "new.jpg")
	copyFile(t, "testdata/nodate.jpg", missing)

	if SetFileDate(&missing) {
		t.Error("file not in the library reported up to date")
	}
}
