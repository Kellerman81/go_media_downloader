package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestWebDAV(t *testing.T) {
	f := clientTestData(t)
	admin := basicHeader(DefaultUsername, "adminpass")
	depth1 := func(h http.Header) http.Header {
		out := h.Clone()
		out.Set("Depth", "1")

		return out
	}

	// Windows asks the root and the share without a login first.
	items := []string{"/", "/dav", "/dav/movie_EN/"}
	for itemIndex := range items {
		p := items[itemIndex]
		w := f.do(t, http.MethodOptions, p, nil, nil)
		if w.Code != http.StatusOK || w.Header().Get("DAV") != "1, 2" ||
			!strings.Contains(w.Header().Get("Allow"), "PROPFIND") ||
			w.Header().Get("MS-Author-Via") != "DAV" {
			t.Errorf("OPTIONS %s: %d %v", p, w.Code, w.Header())
		}
	}

	if w := f.do(
		t,
		"PROPFIND",
		"/dav/",
		nil,
		nil,
	); w.Code != http.StatusUnauthorized ||
		w.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("without login: %d", w.Code)
	}

	w := f.do(t, "PROPFIND", "/dav/", nil, depth1(admin))
	if w.Code != http.StatusMultiStatus {
		t.Fatalf("root: %d %s", w.Code, w.Body)
	}

	// A group's folder is named after the group, not its folder on disk.
	if !strings.Contains(w.Body.String(), "<D:displayname>movie_EN</D:displayname>") {
		t.Errorf("group folder's name: %s", w.Body)
	}

	values := []string{
		"/dav/movie_EN/",
		"/dav/serie_X/",
		"/dav/music_M/",
		"/dav/audiobook_A/",
		"/dav/book_B/",
	}
	for valueIndex := range values {
		g := values[valueIndex]
		if !strings.Contains(w.Body.String(), g) {
			t.Errorf("root lacks %s: %s", g, w.Body)
		}
	}

	if w := f.do(
		t,
		"PROPFIND",
		"/dav/movie_EN/",
		nil,
		depth1(admin),
	); w.Code != http.StatusMultiStatus ||
		!strings.Contains(w.Body.String(), "movie.mkv") {
		t.Fatalf("group folder: %d %s", w.Code, w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/dav/movie_EN/movie.mkv",
		nil,
		admin,
	); w.Code != http.StatusOK ||
		w.Body.String() != "data of movie.mkv" {
		t.Fatalf("file: %d %q", w.Code, w.Body)
	}

	// A folder answers GET with a playlist for players that only GET (VLC).
	w = f.do(t, http.MethodGet, "/dav", nil, admin)
	if w.Code != http.StatusOK ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "audio/x-mpegurl") ||
		!strings.Contains(w.Body.String(), "#EXTINF:-1,movie_EN\n/dav/movie_EN/\n") {
		t.Fatalf("root playlist: %d %q", w.Code, w.Body)
	}

	w = f.do(t, http.MethodGet, "/dav/movie_EN/", nil, admin)
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.HasPrefix(body, "#EXTM3U\n") ||
		!strings.Contains(
			body,
			"\n/dav/movie_EN/movie.mkv\n",
		) || !strings.Contains(body, "\n/dav/movie_EN/01%20-%20Song.mp3\n") ||
		strings.Contains(body, "novel.epub") {
		t.Fatalf("group playlist: %d %q", w.Code, body)
	}

	if w := f.do(t, http.MethodGet, "/dav/movie_EN/", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("playlist without login: %d", w.Code)
	}

	entries := []string{http.MethodPut, http.MethodDelete, "MKCOL", "MOVE"}
	for entryIndex := range entries {
		m := entries[entryIndex]
		if w := f.do(t, m, "/dav/movie_EN/movie.mkv", strings.NewReader("x"), admin); w.Code < 400 {
			t.Errorf("%s allowed: %d", m, w.Code)
		}
	}

	if w := f.do(
		t,
		"PROPFIND",
		"/dav/",
		nil,
		func() http.Header { h := admin.Clone(); h.Set("Depth", "infinity"); return h }(),
	); w.Code != http.StatusForbidden {
		t.Errorf("Depth infinity: %d", w.Code)
	}

	// anna sees only her group.
	anna := basicHeader("anna", "Secret1234")
	if w := f.do(
		t,
		"PROPFIND",
		"/dav/",
		nil,
		depth1(anna),
	); !strings.Contains(w.Body.String(), "movie_EN") ||
		strings.Contains(w.Body.String(), "serie_X") {
		t.Fatalf("anna's root: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/dav/serie_X/e1.mkv",
		nil,
		anna,
	); w.Code != http.StatusNotFound {
		t.Fatalf("anna reads another group: %d", w.Code)
	}

	// No way out of the group's folder.
	if w := f.do(
		t,
		http.MethodGet,
		"/dav/movie_EN/../../etc/passwd",
		nil,
		admin,
	); w.Code == http.StatusOK &&
		strings.Contains(w.Body.String(), "root:") {
		t.Fatal("left the media folder")
	}
}

// TestWebDAVPictures: picture groups are there for accounts that may
// download (only the shared folders of a share), and accounts that upload
// write into their album under Upload, nowhere else.
func TestWebDAVPictures(t *testing.T) {
	gin.SetMode(gin.TestMode)

	pics, up := t.TempDir(), t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}, {Name: "uploads", Path: up}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name:       "family",
			Data:       []config.MediaDataConfig{{TemplatePath: "pics"}},
			DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	items := []string{"Urlaub", "Privat"}
	for itemIndex := range items {
		d := items[itemIndex]
		_ = os.MkdirAll(filepath.Join(pics, d), 0o755)
		_ = os.WriteFile(filepath.Join(pics, d, "a.jpg"), []byte("jpg of "+d), 0o644)
	}

	if err := database.AddAccountShare(
		new("bea"),
		new("picture_family"),
		new("folder"),
		new(filepath.Join(pics, "Urlaub")),
	); err != nil {
		t.Fatal(err)
	}

	clearShareCache()

	do := func(feats []string, method, p, body string, h map[string]string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, p, strings.NewReader(body))

		for mapKey, v := range h {
			c.Request.Header.Set(mapKey, v)
		}

		c.Set("session", &Session{UserID: "bea", Role: database.RoleUser, Features: feats})
		HandleWebDAV(c)

		return w
	}

	all := []string{database.FeatureUpload, database.FeatureDownload}
	depth1 := map[string]string{"Depth": "1"}

	w := do(all, "PROPFIND", "/dav/", "", depth1)
	if !strings.Contains(w.Body.String(), "/dav/picture_family/") ||
		!strings.Contains(w.Body.String(), "/dav/Upload/") {
		t.Fatalf("root: %d %s", w.Code, w.Body)
	}

	w = do(all, "PROPFIND", "/dav/picture_family/", "", depth1)
	if !strings.Contains(w.Body.String(), "/dav/picture_family/Urlaub/") ||
		strings.Contains(w.Body.String(), "Privat") {
		t.Errorf("shared folders: %s", w.Body)
	}

	if w := do(
		all,
		http.MethodGet,
		"/dav/picture_family/Urlaub/a.jpg",
		"",
		nil,
	); w.Code != http.StatusOK ||
		w.Body.String() != "jpg of Urlaub" {
		t.Errorf("shared picture: %d %q", w.Code, w.Body)
	}

	// Read-only outside the album.
	if w := do(all, http.MethodPut, "/dav/picture_family/Urlaub/x.jpg", "x", nil); w.Code < 400 {
		t.Errorf("PUT into a share: %d", w.Code)
	}

	if _, err := os.Stat(filepath.Join(pics, "Urlaub", "x.jpg")); err == nil {
		t.Error("PUT into a share wrote the file")
	}

	if w := do(all, http.MethodDelete, "/dav/picture_family/Urlaub/a.jpg", "", nil); w.Code < 400 {
		t.Errorf("DELETE in a share: %d", w.Code)
	}

	if w := do(all, http.MethodDelete, "/dav/Upload/family", "", nil); w.Code < 400 {
		t.Errorf("DELETE of the album: %d", w.Code)
	}

	// The album: folders, files, renaming, deleting.
	if w := do(all, "MKCOL", "/dav/Upload/family/Ferien", "", nil); w.Code != http.StatusCreated {
		t.Fatalf("MKCOL: %d %s", w.Code, w.Body)
	}

	if w := do(
		all,
		http.MethodPut,
		"/dav/Upload/family/Ferien/c.jpg",
		"new",
		nil,
	); w.Code != http.StatusCreated {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}

	if b, err := os.ReadFile(
		filepath.Join(up, "bea", "Ferien", "c.jpg"),
	); err != nil ||
		string(b) != "new" {
		t.Fatalf("uploaded file: %q %v", b, err)
	}

	// The client's file date: X-OC-Mtime on PUT, a PROPPATCH afterwards.
	if w := do(all, http.MethodPut, "/dav/Upload/family/Ferien/m.jpg", "m", map[string]string{
		"X-OC-Mtime": "1600000000",
	}); w.Code != http.StatusCreated || w.Header().Get("X-OC-MTime") != "accepted" {
		t.Errorf("PUT with X-OC-Mtime: %d %v", w.Code, w.Header())
	}

	if st, err := os.Stat(filepath.Join(up, "bea", "Ferien", "m.jpg")); err != nil ||
		st.ModTime().Unix() != 1600000000 {
		t.Errorf("X-OC-Mtime not applied: %v", err)
	}

	if w := do(
		all,
		"PROPPATCH",
		"/dav/Upload/family/Ferien/m.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>Sun, 01 Jun 2025 10:20:30 GMT</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
		nil,
	); w.Code != http.StatusMultiStatus {
		t.Errorf("PROPPATCH: %d %s", w.Code, w.Body)
	}

	if st, err := os.Stat(filepath.Join(up, "bea", "Ferien", "m.jpg")); err != nil ||
		!st.ModTime().Equal(time.Date(2025, 6, 1, 10, 20, 30, 0, time.UTC)) {
		t.Errorf("PROPPATCH date not applied: %v", err)
	}

	if w := do(
		all,
		"PROPPATCH",
		"/dav/picture_family/Urlaub/a.jpg",
		`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop>
<D:getlastmodified>Sun, 01 Jun 2025 10:20:30 GMT</D:getlastmodified></D:prop></D:set></D:propertyupdate>`,
		nil,
	); w.Code == http.StatusMultiStatus &&
		strings.Contains(w.Body.String(), "200 OK") {
		t.Errorf("PROPPATCH in a share: %d %s", w.Code, w.Body)
	}

	if w := do(all, "MOVE", "/dav/Upload/family/Ferien/c.jpg", "", map[string]string{
		"Destination": "/dav/Upload/family/Ferien/d.jpg",
	}); w.Code != http.StatusCreated {
		t.Errorf("MOVE: %d %s", w.Code, w.Body)
	}

	if w := do(all, "MOVE", "/dav/picture_family/Urlaub/a.jpg", "", map[string]string{
		"Destination": "/dav/Upload/family/a.jpg",
	}); w.Code < 400 {
		t.Errorf("MOVE out of a share: %d", w.Code)
	}

	if w := do(all, http.MethodDelete, "/dav/Upload/family/Ferien/d.jpg", "", nil); w.Code >= 300 {
		t.Errorf("DELETE: %d", w.Code)
	}

	if _, err := os.Stat(filepath.Join(up, "bea", "Ferien", "d.jpg")); err == nil {
		t.Error("DELETE left the file")
	}

	// Without upload: read-only; without download: no pictures.
	if w := do(
		[]string{database.FeatureDownload},
		http.MethodPut,
		"/dav/Upload/family/e.jpg",
		"e",
		nil,
	); w.Code != http.StatusForbidden {
		t.Errorf("PUT without upload: %d", w.Code)
	}

	w = do([]string{database.FeatureUpload}, "PROPFIND", "/dav/", "", depth1)
	if strings.Contains(w.Body.String(), "picture_family") ||
		!strings.Contains(w.Body.String(), "/dav/Upload/") {
		t.Errorf("without download: %s", w.Body)
	}
}

func TestDavUploadKnown(t *testing.T) {
	dir := t.TempDir()
	fsys := &davFS{
		dirs:     map[string][]string{"/": {"Upload"}, "/Upload": {"a"}},
		roots:    map[string]string{"/Upload/a": dir},
		writable: map[string]bool{"/Upload/a": true},
		known:    func(string) string { return "/elsewhere/copy.jpg" },
	}

	put := func(name, body string) {
		t.Helper()

		f, err := fsys.OpenFile(t.Context(), name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}

		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	// A new file the account has already is dropped.
	put("/Upload/a/new.jpg", "x")

	if _, err := os.Stat(filepath.Join(dir, "new.jpg")); !os.IsNotExist(err) {
		t.Fatalf("known new upload kept: %v", err)
	}

	// An overwritten file stays: its old content is gone already.
	if err := os.WriteFile(filepath.Join(dir, "old.jpg"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	put("/Upload/a/old.jpg", "y")

	if b, err := os.ReadFile(filepath.Join(dir, "old.jpg")); err != nil || string(b) != "y" {
		t.Fatalf("overwritten file = %q, %v", b, err)
	}

	// Without the setting every upload stays.
	fsys.known = nil

	put("/Upload/a/new.jpg", "x")

	if _, err := os.Stat(filepath.Join(dir, "new.jpg")); err != nil {
		t.Fatalf("upload without known dropped: %v", err)
	}
}
