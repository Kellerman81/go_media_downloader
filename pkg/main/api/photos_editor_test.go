package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestPhotoEditAI(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var prompt string

	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" || r.Header.Get("Authorization") != "Bearer sk-x" {
			http.Error(w, `{"error":{"message":"bad request"}}`, http.StatusBadRequest)

			return
		}

		prompt = r.FormValue("prompt")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{
			{"b64_json": base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nedited"))},
		}})
	}))
	defer ai.Close()

	pics := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "family",
			Data: []config.MediaDataConfig{{TemplatePath: "pics"}},
		}}},
	})

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}

	orig := filepath.Join(pics, "a.jpg")
	if err := os.WriteFile(orig, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	id, err := database.UpsertPicture(&database.Picture{
		MediaGroup: "family",
		Location:   orig,
		FileSize:   int64(buf.Len()),
		FileMtime:  time.Now().Unix(),
		Width:      4,
		Height:     4,
	})
	if err != nil {
		t.Fatal(err)
	}

	admin := &userAccess{Name: "root", Role: database.RoleAdmin}
	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_family"}}

	if anna.allowsPath(http.MethodPost, "/photos/edit/1/ai") ||
		!admin.allowsPath(http.MethodPost, "/photos/edit/1/ai") {
		t.Fatal("the AI edit is open without the right")
	}

	send := func(promptText string, file []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer

		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("prompt", promptText)

		if file != nil {
			fw, _ := mw.CreateFormFile("file", "picture.jpg")
			_, _ = fw.Write(file)
		}

		_ = mw.Close()

		r := gin.New()
		r.POST(
			"/photos/edit/:id/ai",
			func(c *gin.Context) { setClientSession(c, admin) },
			HandlePhotoEditAI,
		)

		req := httptest.NewRequest(
			http.MethodPost,
			"/photos/edit/"+strconv.FormatUint(uint64(id), 10)+"/ai",
			&body,
		)
		req.Header.Set("Content-Type", mw.FormDataContentType())

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	if w := send(
		"sunset",
		buf.Bytes(),
	); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "ai_image_url") {
		t.Fatalf("without a service: %d %s", w.Code, w.Body)
	}

	g := config.GetSettingsGeneral()
	g.AIImageURL, g.AIImageKey, g.AIImageModel = ai.URL+"/v1/", "sk-x", "gpt-image-1"

	if w := send("", buf.Bytes()); w.Code != http.StatusBadRequest {
		t.Errorf("empty prompt: %d", w.Code)
	}

	if w := send("sunset", []byte("not a picture")); w.Code != http.StatusBadRequest {
		t.Errorf("not a picture: %d", w.Code)
	}

	w := send("make it sunset", buf.Bytes())
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" ||
		!strings.HasSuffix(w.Body.String(), "edited") {
		t.Fatalf("edit: %d %s %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}

	if prompt != "make it sunset" {
		t.Errorf("prompt sent = %q", prompt)
	}

	if aiImageHost() != strings.TrimPrefix(ai.URL, "http://") {
		t.Errorf("host = %s", aiImageHost())
	}

	g.AIImageKey = "wrong"
	if w := send("sunset", buf.Bytes()); w.Code != http.StatusBadGateway {
		t.Errorf("service error: %d %s", w.Code, w.Body)
	}
}

// TestAIImageCheck: the models list of an OpenAI-compatible API passes, a
// wrong key and another service don't.
func TestAIImageCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models" && r.Header.Get("Authorization") == "Bearer good":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"gpt-image-1"}]}`))
		case r.URL.Path == "/v1/models":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			_, _ = w.Write([]byte(`<html>other</html>`))
		}
	}))
	defer srv.Close()

	cases := []struct {
		url, key string
		ok       bool
	}{
		{srv.URL + "/v1/", "good", true},
		{srv.URL + "/v1", "bad", false},
		{srv.URL + "/v1", "", false},
		{srv.URL + "/other", "good", false},
	}
	for caseIndex := range cases {
		c := &cases[caseIndex]
		if ok, msg := aiImageCheck(t.Context(), c.url, c.key); ok != c.ok {
			t.Errorf("%s key %q: %v %s", c.url, c.key, ok, msg)
		}
	}
}
