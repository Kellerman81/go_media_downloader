package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPhotoSync: an account's sync address takes pictures by WebDAV PUT and
// by POST into its album, never overwrites (the same file again is
// skipped), refuses other files, deletes and other accounts' tokens, and a
// new address ends the old one.
func TestPhotoSync(t *testing.T) {
	gin.SetMode(gin.TestMode)

	up := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: t.TempDir()}, {Name: "uploads", Path: up}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name:       "family",
			Data:       []config.MediaDataConfig{{TemplatePath: "pics"}},
			DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		`insert into users (username, password_hash, role, media_groups, features) values
		('bea', 'x', 'user', 'picture_family', 'upload'), ('tom', 'x', 'user', 'picture_family', '')`,
	); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	items := photoSyncMethods
	for itemIndex := range items {
		m := items[itemIndex]
		r.Handle(m, photoSyncPrefix+":token", HandlePhotoSync)
		r.Handle(m, photoSyncPrefix+":token/*path", HandlePhotoSync)
	}

	r.DELETE(photoSyncPrefix+":token/*path", HandlePhotoSync)

	do := func(method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	album := filepath.Join(up, "bea")
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(album, name))
		if err != nil {
			return "-"
		}

		return string(b)
	}

	if photoSyncToken("tom") == "" || photoSyncAccount(photoSyncToken("tom")) != nil {
		t.Error("an account without the upload right has a working address")
	}

	base := photoSyncPrefix + photoSyncToken("bea")

	if w := do(
		"PROPFIND",
		base+"/",
		nil,
		"",
	); w.Code != http.StatusMultiStatus ||
		!strings.Contains(w.Body.String(), "family") {
		t.Fatalf("propfind: %d %s", w.Code, w.Body)
	}

	if w := do(
		http.MethodPut,
		base+"/family/IMG_1.jpg",
		[]byte("one"),
		"",
	); w.Code != http.StatusCreated {
		t.Fatalf("put: %d", w.Code)
	}

	if w := do(
		http.MethodPut,
		base+"/family/IMG_1.jpg",
		[]byte("one"),
		"",
	); w.Code != http.StatusNoContent {
		t.Errorf("same file again: %d", w.Code)
	}

	if w := do(
		http.MethodPut,
		base+"/family/IMG_1.jpg",
		[]byte("other"),
		"",
	); w.Code != http.StatusCreated {
		t.Errorf("other file, same name: %d", w.Code)
	}

	if got := read(
		"IMG_1.jpg",
	) + "," + read(
		"IMG_1 (2).jpg",
	) + "," + read(
		"IMG_1 (3).jpg",
	); got != "one,other,-" {
		t.Errorf("album = %s", got)
	}

	paths := []string{
		"/family/notes.txt",
		"/family/.x.jpg",
		"/IMG_2.jpg",
		"/family/../../IMG_3.jpg",
	}
	for pathIndex := range paths {
		path := paths[pathIndex]
		if w := do(http.MethodPut, base+path, []byte("x"), ""); w.Code != http.StatusForbidden {
			t.Errorf("put %s: %d", path, w.Code)
		}
	}

	if w := do(
		http.MethodDelete,
		base+"/family/IMG_1.jpg",
		nil,
		"",
	); w.Code != http.StatusForbidden ||
		read("IMG_1.jpg") != "one" {
		t.Errorf("delete: %d", w.Code)
	}

	// POST to the account's address: its first album.
	var body bytes.Buffer

	mw := multipart.NewWriter(&body)
	for name, content := range map[string]string{"IMG_4.heic": "four", "IMG_1.jpg": "one", "x.txt": "no"} {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(content))
	}

	mw.Close()

	if w := do(
		http.MethodPost,
		base,
		body.Bytes(),
		mw.FormDataContentType(),
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"saved":1`) ||
		!strings.Contains(w.Body.String(), `"skipped":1`) ||
		!strings.Contains(w.Body.String(), `"failed":1`) {
		t.Errorf("post: %d %s", w.Code, w.Body)
	}

	if w := do(
		http.MethodPost,
		base+"/family?name=clip.mov",
		[]byte("mov"),
		"video/quicktime",
	); w.Code != http.StatusOK ||
		read("clip.mov") != "mov" {
		t.Errorf("post body: %d %s", w.Code, w.Body)
	}

	if read("IMG_4.heic") != "four" {
		t.Error("posted picture missing")
	}

	if w := do("PROPFIND", photoSyncPrefix+"YmVh.0000/", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("forged token: %d", w.Code)
	}

	// A new address: the old one stops working.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	c.Set(
		"session",
		&Session{
			UserID:   "bea",
			Role:     database.RoleUser,
			Groups:   []string{"picture_family"},
			Features: []string{database.FeatureUpload},
		},
	)
	HandleAccountPhotoSync(c)

	if photoSyncPrefix+photoSyncToken("bea") == base {
		t.Fatal("same address after a new one")
	}

	if w := do("PROPFIND", base+"/", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("old address: %d", w.Code)
	}

	loginLimiter.reset("192.0.2.1")
}

// TestPhotoSyncSkipKnown: with photosync_skip_known, a photo the account
// sees already in another folder is not stored again; one only in a group
// it can't see, or with the option off, is.
func TestPhotoSyncSkipKnown(t *testing.T) {
	gin.SetMode(gin.TestMode)

	pics, secret, up := t.TempDir(), t.TempDir(), t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "pics", Path: pics},
			{Name: "secret", Path: secret},
			{Name: "uploads", Path: up},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{
			{
				Name:       "family",
				Data:       []config.MediaDataConfig{{TemplatePath: "pics"}},
				DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
			},
			{Name: "work", Data: []config.MediaDataConfig{{TemplatePath: "secret"}}},
		}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	known := filepath.Join(pics, "Urlaub", "IMG_9.jpg")
	hidden := filepath.Join(secret, "IMG_7.jpg")

	fList := [][2]string{{known, "nine"}, {hidden, "seven"}}
	for fIndex := range fList {
		f := &fList[fIndex]

		if err := os.MkdirAll(filepath.Dir(f[0]), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(f[0], []byte(f[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.ExecNErr(
		`insert into users (username, password_hash, role, media_groups, features) values ('bea', 'x', 'user', 'picture_family', 'upload')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values
		('family', ?, 'Urlaub', 4, 1), ('work', ?, '', 5, 1)`, &known, &hidden,
	); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.Handle(http.MethodPut, photoSyncPrefix+":token/*path", HandlePhotoSync)

	put := func(name, content string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(
			w,
			httptest.NewRequest(
				http.MethodPut,
				photoSyncPrefix+photoSyncToken("bea")+"/family/"+name,
				strings.NewReader(content),
			),
		)

		return w.Code
	}

	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(up, "bea", name))
		return err == nil
	}

	if code := put("A.jpg", "nine"); code != http.StatusCreated || !exists("A.jpg") {
		t.Errorf("option off: %d", code)
	}

	// The option, saved as the account page does.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("skip_known=1"))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Set(
		"session",
		&Session{
			UserID:   "bea",
			Role:     database.RoleUser,
			Groups:   []string{"picture_family"},
			Features: []string{database.FeatureUpload},
		},
	)
	HandleAccountPhotoSyncSettings(c)

	if c.Writer.Status() != http.StatusSeeOther ||
		database.GetUserSetting(new(string("bea")), new(string(photoSyncSkipKnownKey))) != "1" {
		t.Fatalf("settings: %d", c.Writer.Status())
	}

	if code := put("B.jpg", "nine"); code != http.StatusNoContent || exists("B.jpg") {
		t.Errorf("known photo: %d, stored %v", code, exists("B.jpg"))
	}

	if code := put("C.jpg", "seven"); code != http.StatusCreated || !exists("C.jpg") {
		t.Errorf("photo of a group bea can't see: %d", code)
	}

	if code := put("D.jpg", "new!"); code != http.StatusCreated || !exists("D.jpg") {
		t.Errorf("new photo of the same size: %d", code)
	}

	loginLimiter.reset("192.0.2.1")
}
