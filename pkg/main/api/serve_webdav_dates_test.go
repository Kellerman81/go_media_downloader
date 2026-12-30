package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDavParseDate(t *testing.T) {
	want := time.Date(2025, 6, 1, 10, 20, 30, 0, time.UTC)

	for _, s := range []string{
		"Sun, 01 Jun 2025 10:20:30 GMT",
		"2025-06-01T10:20:30Z",
		"1748773230",
		"1748773230.75",
	} {
		got, ok := davParseDate(s)
		if !ok || !got.Equal(want) {
			t.Errorf("davParseDate(%q) = %v, %v", s, got, ok)
		}
	}

	for _, s := range []string{"", "x", "0", "-5", time.Now().Add(72 * time.Hour).Format(http.TimeFormat)} {
		if got, ok := davParseDate(s); ok {
			t.Errorf("davParseDate(%q) = %v, want no date", s, got)
		}
	}
}

func davDatesFS(t *testing.T) (*davFS, string) {
	t.Helper()

	dir := t.TempDir()

	return &davFS{
		dirs:     map[string][]string{"/": {"a"}},
		roots:    map[string]string{"/a": dir},
		writable: map[string]bool{"/a": true},
	}, dir
}

func davProppatchRequest(
	t *testing.T,
	fsys *davFS,
	name, body string,
) (*httptest.ResponseRecorder, bool) {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("PROPPATCH", "/photosync/tok"+name, strings.NewReader(body))

	return w, davProppatchDate(c, fsys, name)
}

func TestDavProppatchDate(t *testing.T) {
	fsys, dir := davDatesFS(t)
	file := filepath.Join(dir, "p.jpg")

	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Windows-style: the creation date comes before the modification and wins.
	w, ok := davProppatchRequest(t, fsys, "/a/p.jpg", `<?xml version="1.0"?>
<D:propertyupdate xmlns:D="DAV:" xmlns:Z="urn:schemas-microsoft-com:"><D:set><D:prop>
<Z:Win32CreationTime>Sun, 01 Jun 2025 10:20:30 GMT</Z:Win32CreationTime>
<Z:Win32LastModifiedTime>Mon, 02 Jun 2025 10:20:30 GMT</Z:Win32LastModifiedTime>
<Z:Win32FileAttributes>00000020</Z:Win32FileAttributes>
</D:prop></D:set></D:propertyupdate>`)
	if !ok || w.Code != http.StatusMultiStatus {
		t.Fatalf("handled %v, status %d", ok, w.Code)
	}

	if !strings.Contains(w.Body.String(), "Win32FileAttributes") ||
		!strings.Contains(w.Body.String(), "200 OK") {
		t.Errorf("answer %s", w.Body.String())
	}

	st, _ := os.Stat(file)
	if want := time.Date(2025, 6, 1, 10, 20, 30, 0, time.UTC); !st.ModTime().Equal(want) {
		t.Errorf("mtime %v, want %v", st.ModTime(), want)
	}

	// DAV:getlastmodified, which the WebDAV handler refuses as protected.
	_, ok = davProppatchRequest(
		t,
		fsys,
		"/a/p.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>Tue, 03 Jun 2025 08:00:00 GMT</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
	)

	st, _ = os.Stat(file)
	if want := time.Date(2025, 6, 3, 8, 0, 0, 0, time.UTC); !ok || !st.ModTime().Equal(want) {
		t.Errorf("getlastmodified: handled %v, mtime %v", ok, st.ModTime())
	}

	// No date, or outside the albums: left to the WebDAV handler.
	if _, ok := davProppatchRequest(
		t,
		fsys,
		"/a/p.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<x:color xmlns:x="urn:x">red</x:color></D:prop></D:set></D:propertyupdate>`,
	); ok {
		t.Error("PROPPATCH without a date handled")
	}

	if _, ok := davProppatchRequest(
		t,
		fsys,
		"/p.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>Tue, 03 Jun 2025 08:00:00 GMT</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
	); ok {
		t.Error("PROPPATCH outside the albums handled")
	}
}

func TestDavDatesFollowSavedName(t *testing.T) {
	fsys, dir := davDatesFS(t)
	target := filepath.Join(dir, "IMG_1.jpg")

	if err := os.WriteFile(target, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}

	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}

	// Another photo of the same name is kept as "IMG_1 (2).jpg", with the
	// date of X-OC-Mtime; the PROPPATCH to IMG_1.jpg then dates the new
	// file, not the first one.
	mtime := time.Date(2024, 5, 5, 5, 5, 5, 0, time.UTC)

	saved, err := photoSyncSave(target, strings.NewReader("second"), nil, mtime)
	if err != nil || !saved {
		t.Fatalf("saved %v, %v", saved, err)
	}

	second := filepath.Join(dir, "IMG_1 (2).jpg")
	if st, err := os.Stat(second); err != nil || !st.ModTime().Equal(mtime) {
		t.Fatalf("second file: %v", err)
	}

	_, ok := davProppatchRequest(
		t,
		fsys,
		"/a/IMG_1.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>Tue, 03 Jun 2025 08:00:00 GMT</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
	)
	if !ok {
		t.Fatal("not handled")
	}

	if st, _ := os.Stat(target); !st.ModTime().Equal(old) {
		t.Errorf("first file dated %v", st.ModTime())
	}

	if st, _ := os.Stat(second); !st.ModTime().Equal(time.Date(2025, 6, 3, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("second file dated %v", st.ModTime())
	}
}

func TestDavUploadMtime(t *testing.T) {
	fsys, dir := davDatesFS(t)
	fsys.mtime = time.Date(2023, 3, 3, 3, 3, 3, 0, time.UTC)

	f, err := fsys.OpenFile(t.Context(), "/a/v.jpg", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	if st, err := os.Stat(
		filepath.Join(dir, "v.jpg"),
	); err != nil ||
		!st.ModTime().Equal(fsys.mtime) {
		t.Errorf("mtime not set: %v", err)
	}
}

func TestDavDateDuplicate(t *testing.T) {
	fsys, dir := davDatesFS(t)
	other := t.TempDir()
	dup := filepath.Join(other, "copy.jpg")

	if err := os.WriteFile(dup, []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}

	uploaded := time.Date(2026, 12, 16, 8, 14, 0, 0, time.UTC) // the copy's upload time
	if err := os.Chtimes(dup, uploaded, uploaded); err != nil {
		t.Fatal(err)
	}

	known := func(string) string { return dup }
	mtimeOf := func() time.Time {
		st, err := os.Stat(dup)
		if err != nil {
			t.Fatal(err)
		}

		return st.ModTime()
	}

	// A later date doesn't touch the copy.
	if saved, err := photoSyncSave(filepath.Join(dir, "a.jpg"), strings.NewReader("same"), known,
		time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)); err != nil || saved {
		t.Fatalf("saved %v, %v", saved, err)
	}

	if !mtimeOf().Equal(uploaded) {
		t.Errorf("later date moved the copy to %v", mtimeOf())
	}

	// The photo's earlier date goes to the copy that stays.
	taken := time.Date(2024, 7, 1, 12, 0, 0, 0, time.UTC)
	if saved, _ := photoSyncSave(
		filepath.Join(dir, "a.jpg"),
		strings.NewReader("same"),
		known,
		taken,
	); saved {
		t.Fatal("known upload saved")
	}

	if !mtimeOf().Equal(taken) {
		t.Errorf("copy dated %v, want %v", mtimeOf(), taken)
	}

	if _, err := os.Stat(filepath.Join(dir, "a.jpg")); !os.IsNotExist(err) {
		t.Errorf("skipped upload kept: %v", err)
	}

	// The PROPPATCH after the skipped upload only moves the copy back.
	patch := func(date string) {
		t.Helper()

		w, ok := davProppatchRequest(
			t,
			fsys,
			"/a/a.jpg",
			`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>`+date+`</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
		)
		if !ok || w.Code != http.StatusMultiStatus {
			t.Fatalf("PROPPATCH: %v %d", ok, w.Code)
		}
	}

	patch("Mon, 01 Jan 2024 00:00:00 GMT")

	if want := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC); !mtimeOf().Equal(want) {
		t.Errorf("PROPPATCH earlier: %v", mtimeOf())
	}

	patch("Tue, 01 Jul 2025 00:00:00 GMT")

	if want := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC); !mtimeOf().Equal(want) {
		t.Errorf("PROPPATCH later moved the copy to %v", mtimeOf())
	}

	// One without a date (a live photo's clip) is acknowledged too: the
	// skipped upload has no file for the WebDAV handler.
	patch("")
}
