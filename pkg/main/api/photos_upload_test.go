package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// The picker offers the picture and video types the scanner takes.
func TestPhotoUploadPickerIncludesSupportedExtensions(t *testing.T) {
	var out strings.Builder
	if err := renderPhotoUploadDialog("test").Render(&out); err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(out.String(), `accept="`)
	if !ok {
		t.Fatal("file picker has no accept list")
	}
	accept, _, _ := strings.Cut(after, `"`)
	exts := strings.Split(accept, ",")
	if want := len(photos.Extensions) + len(photos.VideoExtensions); len(exts) != want {
		t.Fatalf("got %d extensions, want %d", len(exts), want)
	}
	for extIndex := range exts {
		ext := exts[extIndex]
		if _, ok := photos.Extensions[ext]; !ok && !photos.VideoExtensions[ext] {
			t.Errorf("picker accepts unsupported extension %q", ext)
		}
	}
}

// TestPhotoUpload: an account with the upload feature puts pictures into
// <upload folder>/<account>/ (folders kept, no way out, only pictures, no
// overwriting) and sees that album; without the feature nothing.
func TestPhotoUpload(t *testing.T) {
	gin.SetMode(gin.TestMode)

	pics, up := t.TempDir(), t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "pics", Path: pics},
			{Name: "uploads", Path: up, SetChmod: "0600", SetChmodFolder: "0700"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{
			{
				Name: "family",
				Data: []config.MediaDataConfig{
					{TemplatePath: "pics"},
				},
				DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
			},
		}},
	})
	clearShareCache()

	if err := os.MkdirAll(filepath.Join(up, "bea", "Urlaub"), 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(up, "bea", "Urlaub", "a.jpg"), []byte("old"), 0o644)

	upload := func(sess *Session, album string, files map[string]string) (int, string) {
		var body bytes.Buffer

		mw := multipart.NewWriter(&body)
		for name, content := range files {
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
			w, _ := mw.CreatePart(h)
			_, _ = w.Write([]byte(content))
		}

		mw.Close()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/?group=family&album="+album, &body)
		c.Request.Header.Set("Content-Type", mw.FormDataContentType())
		c.Set("session", sess)
		HandlePhotoUpload(c)

		return w.Code, string(translateOutput(w.Body.Bytes(), "en"))
	}

	bea := &Session{
		UserID:   "bea",
		Role:     database.RoleUser,
		Features: []string{database.FeatureUpload},
	}

	code, out := upload(bea, "", map[string]string{
		"Urlaub/a.jpg":       "new",
		"Urlaub/Tag 2/b.png": "png",
		"../../etc/x.jpg":    "evil",
		"notes.txt":          "txt",
		".hidden/c.jpg":      "h",
	})
	if code != http.StatusOK || !strings.Contains(out, `"saved":3`) {
		t.Fatalf("upload: %d %s", code, out)
	}

	for p, want := range map[string]string{"Urlaub/a.jpg": "old", "Urlaub/a (2).jpg": "new", "Urlaub/Tag 2/b.png": "png", "etc/x.jpg": "evil"} {
		if b, err := os.ReadFile(filepath.Join(up, "bea", p)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(up), "etc", "x.jpg")); err == nil {
		t.Error("a file left the album")
	}

	// The upload folder's set_chmod and set_chmod_folder.
	for p, want := range map[string]os.FileMode{"Urlaub/a (2).jpg": 0o600, "Urlaub/Tag 2/b.png": 0o600, "Urlaub/Tag 2": 0o700} {
		if st, err := os.Stat(filepath.Join(up, "bea", p)); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: mode %v (%v), want %v", p, st.Mode().Perm(), err, want)
		}
	}

	if _, err := os.Stat(filepath.Join(up, "bea", "notes.txt")); err == nil {
		t.Error("a non-picture was saved")
	}

	// A subfolder chosen in the dialog.
	if _, out := upload(
		bea,
		"Sommer",
		map[string]string{"d.jpg": "d"},
	); !strings.Contains(
		out,
		`"saved":1`,
	) {
		t.Errorf("album subfolder: %s", out)
	} else if _, err := os.Stat(
		filepath.Join(up, "bea", "Sommer", "d.jpg"),
	); err != nil {
		t.Error(err)
	}

	if code, _ := upload(
		&Session{UserID: "cy", Role: database.RoleUser},
		"",
		map[string]string{"e.jpg": "e"},
	); code != http.StatusForbidden {
		t.Errorf("without the feature: %d", code)
	}

	// The uploader sees its album, not the rest of the group.
	acc := (&Session{UserID: "bea", Role: database.RoleUser, Features: []string{database.FeatureUpload}}).access()
	if !acc.AllowsGroup("picture_family") || acc.wholeGroup("picture_family") ||
		!acc.allowsPicture(
			&database.Picture{
				MediaGroup: "family",
				Location:   filepath.Join(up, "bea", "Urlaub", "a.jpg"),
			},
		) ||
		acc.allowsPicture(
			&database.Picture{MediaGroup: "family", Location: filepath.Join(pics, "x.jpg")},
		) ||
		acc.allowsPicture(
			&database.Picture{MediaGroup: "family", Location: filepath.Join(up, "cy", "y.jpg")},
		) {
		t.Error("own album access")
	}
}
