package comics

import (
	"archive/zip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func writeZip(t *testing.T, file string, names ...string) {
	t.Helper()

	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}

	z := zip.NewWriter(f)
	for nameIndex := range names {
		n := names[nameIndex]
		w, _ := z.Create(n)
		_, _ = w.Write([]byte("img " + n))
	}

	z.Close()
	f.Close()
}

// TestArchivePages: pages in natural order without other files; the kind
// from the content (a .cbr that is a zip).
func TestArchivePages(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Saga 001.cbr")
	writeZip(
		t,
		file,
		"page10.jpg",
		"page2.jpg",
		"page1.png",
		"info.xml",
		"__MACOSX/page1.png",
		".hidden.jpg",
	)

	pages, err := Pages(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(pages, []string{"page1.png", "page2.jpg", "page10.jpg"}) {
		t.Errorf("pages %v", pages)
	}

	b, name, err := Page(context.Background(), file, 2)
	if err != nil || name != "page10.jpg" || string(b) != "img page10.jpg" {
		t.Errorf("page 3: %q %q %v", b, name, err)
	}

	if _, _, err := Page(context.Background(), file, 3); err == nil {
		t.Error("a page past the end")
	}

	// CB7 with the 7z tool, where there is one.
	if _, err := exec.LookPath("7z"); err != nil {
		t.Skip("no 7z")
	}

	src := filepath.Join(dir, "src")
	_ = os.MkdirAll(src, 0o755)

	items := []string{"b02.jpg", "b01.jpg"}
	for itemIndex := range items {
		n := items[itemIndex]
		_ = os.WriteFile(filepath.Join(src, n), []byte("7z "+n), 0o644)
	}

	cb7 := filepath.Join(dir, "x.cb7")
	if out, err := exec.Command("7z", "a", "-t7z", cb7, filepath.Join(src, "*")).
		CombinedOutput(); err != nil {
		t.Fatalf("7z: %v %s", err, out)
	}

	if b, name, err := Page(
		context.Background(),
		cb7,
		0,
	); err != nil || name != "b01.jpg" ||
		string(b) != "7z b01.jpg" {
		t.Errorf("cb7 page: %q %q %v", b, name, err)
	}
}
