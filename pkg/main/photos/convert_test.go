package photos

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func needFFmpeg(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
}

// TestConvertImage: a PNG with EXIF orientation 6 becomes an upright JPEG
// that keeps date, camera and position, its orientation set to 1.
func TestConvertImage(t *testing.T) {
	needFFmpeg(t)

	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	copyFile(t, "testdata/sample.png", src)

	out, err := ConvertImage(context.Background(), src, convert.Get("jpg", convert.KindImage), "")
	if err != nil {
		t.Fatal(err)
	}

	if out != filepath.Join(dir, "a.jpg") {
		t.Errorf("target %s", out)
	}

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("original still there")
	}

	m, err := ReadMeta(out)
	if err != nil {
		t.Fatal(err)
	}

	if m.TakenSource != "exif" || m.Taken.Format("2006-01-02 15:04") != "2021-07-04 18:30" ||
		m.Camera != "Google Pixel 7" || !m.HasGPS {
		t.Errorf("meta lost: %+v", m)
	}

	if m.Width != 48 || m.Height != 64 || m.Orientation != 1 {
		t.Errorf("not upright: %dx%d orientation %d", m.Width, m.Height, m.Orientation)
	}
}

// TestScanConvertsUploads: a new upload is converted before it is read,
// the original goes to convert_originals; one written to just now waits
// for the next scan; the data folders are never converted.
func TestScanConvertsUploads(t *testing.T) {
	needFFmpeg(t)

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	data, upload, originals := t.TempDir(), t.TempDir(), t.TempDir()
	copyFile(t, "testdata/sample.png", filepath.Join(data, "keep.png"))
	copyFile(t, "testdata/sample.png", filepath.Join(upload, "anna", "new.png"))
	copyFile(t, "testdata/sample.jpg", filepath.Join(upload, "anna", "photo.jpg"))
	copyFile(t, "testdata/sample.png", filepath.Join(upload, "anna", "fresh.png"))

	old := time.Now().Add(-time.Hour)
	items := []string{"keep.png"}
	for itemIndex := range items {
		f := items[itemIndex]
		_ = os.Chtimes(filepath.Join(data, f), old, old)
	}

	values := []string{"new.png", "photo.jpg"}
	for valueIndex := range values {
		f := values[valueIndex]
		_ = os.Chtimes(filepath.Join(upload, "anna", f), old, old)
	}

	g := &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{{CfgPath: &config.PathsConfig{Path: data}}},
		DataImport: []config.MediaDataImportConfig{{
			CfgPath:          &config.PathsConfig{Path: upload},
			ConvertImage:     "jpg",
			ConvertFrom:      []string{"png", "heic"},
			ConvertOriginals: originals,
		}},
	}

	st := ScanGroup(context.Background(), g)
	if st.Added != 3 || st.Deferred != 1 || st.Failed != 0 {
		t.Fatalf("scan: %+v", st)
	}

	entries := []string{
		filepath.Join(data, "keep.png"),
		filepath.Join(upload, "anna", "new.jpg"),
		filepath.Join(upload, "anna", "photo.jpg"),
		filepath.Join(upload, "anna", "fresh.png"),
		filepath.Join(originals, "new.png"),
	}
	for entryIndex := range entries {
		f := entries[entryIndex]
		if _, err := os.Stat(f); err != nil {
			t.Errorf("missing %s", f)
		}
	}

	if database.Getdatarow[bool](
		false,
		"select exists(select 1 from pictures where location like '%new.png')",
	) {
		t.Error("original stored")
	}

	if !database.Getdatarow[bool](
		false,
		"select exists(select 1 from pictures where location like '%anna/new.jpg')",
	) {
		t.Error("converted file not stored")
	}
}

// TestConvertImageKeepsDamaged: a damaged picture isn't replaced by its small
// EXIF preview.
func TestConvertImageKeepsDamaged(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	preview, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		t.Fatal(err)
	}

	if len(preview) > 60000 {
		t.Fatal("sample too big for an EXIF preview")
	}

	path := filepath.Join(t.TempDir(), "bad.jpg")
	if err := os.WriteFile(path, damagedJPEG(t, preview), 0o644); err != nil {
		t.Fatal(err)
	}

	tpl := &convert.Template{Name: "webp", Kind: convert.KindImage, Ext: ".webp", Args: []string{"-c:v", "libwebp"}}
	if out, err := ConvertImage(context.Background(), path, tpl, ""); err == nil {
		t.Errorf("converted to %s", out)
	}

	if !Made(path) {
		t.Error("the original is gone")
	}
}
