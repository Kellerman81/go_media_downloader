package api

import (
	"bytes"
	"encoding/json"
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

// TestAccountUpload: an account with the upload feature puts files into
// its own folder (subfolders kept, no way out of it); the admin's list,
// count, download and delete see them; accounts without it can't.
func TestAccountUpload(t *testing.T) {
	gin.SetMode(gin.TestMode)

	root := t.TempDir()
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{UserNotifications: config.UserNotifications{UploadDir: root}},
		Media:   config.MediaConfig{Movies: mediaGroup("EN")},
	})

	upload := func(sess *Session, names ...string) (int, map[string]any) {
		var body bytes.Buffer

		mw := multipart.NewWriter(&body)
		for nameIndex := range names {
			n := names[nameIndex]
			w, _ := mw.CreateFormFile("file", n)
			_, _ = w.Write([]byte("content of " + n))
		}

		mw.Close()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/account/upload?sub=Holiday",
			&body,
		)
		c.Request.Header.Set("Content-Type", mw.FormDataContentType())
		c.Set("session", sess)
		HandleAccountUpload(c)

		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		return w.Code, out
	}

	kid := &Session{
		UserID:   "kid",
		Role:     database.RoleUser,
		Features: []string{database.FeatureUpload},
	}

	code, out := upload(kid, "clips/a.mkv", "../../escape.txt", ".hidden", "b.zip")
	if code != http.StatusOK || out["saved"] != float64(3) {
		t.Fatalf("upload: %d %v", code, out)
	}

	rels := []string{"kid/Holiday/clips/a.mkv", "kid/Holiday/escape.txt", "kid/Holiday/b.zip"}
	for relIndex := range rels {
		rel := rels[relIndex]
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}

	if code, _ := upload(
		&Session{UserID: "guest", Role: database.RoleUser},
		"x.txt",
	); code != http.StatusForbidden {
		t.Errorf("without the feature: %d", code)
	}

	if n := countUploads(); n != 3 {
		t.Errorf("open uploads: %d", n)
	}

	if p := uploadFilePath(root, "kid", "../../etc/passwd"); p != "" {
		t.Errorf("path out of the folder: %s", p)
	}

	if p := uploadFilePath(root, "..", "kid/Holiday/b.zip"); p != "" {
		t.Errorf("account out of the folder: %s", p)
	}

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodPost,
		"/admin/inbox/upload/delete?account=kid&path=Holiday/clips/a.mkv",
		nil,
	)
	c.Set("session", admin)
	HandleUploadDelete(c)

	if _, err := os.Stat(filepath.Join(root, "kid", "Holiday", "clips")); !os.IsNotExist(err) {
		t.Errorf("the emptied folder is still there: %v", err)
	}

	if body := w.Body.String(); strings.Contains(body, "a.mkv") ||
		!strings.Contains(body, "b.zip") {
		t.Errorf("list after delete: %s", body)
	}

	if n := countUploads(); n != 2 {
		t.Errorf("open uploads after delete: %d", n)
	}
}
