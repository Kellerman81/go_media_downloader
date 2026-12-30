package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestLibraryCoverChoose: an admin's chosen or uploaded cover beats the
// provider's (also after its URL changes), "automatic" removes it again,
// and other accounts can't change covers.
func TestLibraryCoverChoose(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)
	t.Chdir(t.TempDir())

	picture := func(w, h int) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	pictures := map[string][]byte{
		"/chosen.png": picture(20, 30),
		"/p1.png":     picture(11, 11),
		"/p2.png":     picture(12, 12),
	}
	width := func(data []byte) int {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return 0
		}
		return cfg.Width
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(pictures[r.URL.Path])
	}))
	defer srv.Close()

	if err := database.ExecNErr(
		"update dbmovies set poster = ? where id = 1",
		srv.URL+"/p1.png",
	); err != nil {
		t.Fatal(err)
	}

	call := func(h gin.HandlerFunc, method, ctype string, body []byte, admin bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		if admin {
			asAdmin(c)
		} else {
			asUser(c, database.RoleUser)
		}
		c.Request = httptest.NewRequest(method, "/", bytes.NewReader(body))
		if ctype != "" {
			c.Request.Header.Set("Content-Type", ctype)
		}
		c.Params = gin.Params{{Key: "type", Value: "movie"}, {Key: "id", Value: "1"}}
		h(c)

		return w
	}
	formBody := "application/x-www-form-urlencoded"

	if w := coverRequest(t, "movie", "1"); width(w.Body.Bytes()) != 11 {
		t.Fatalf("provider cover = %d %d bytes", w.Code, w.Body.Len())
	}

	var opts struct {
		Chosen  bool
		Options []coverOption
	}
	w := call(HandleLibraryCoverOptions, http.MethodGet, "", nil, true)
	if json.Unmarshal(w.Body.Bytes(), &opts) != nil || opts.Chosen || len(opts.Options) == 0 ||
		opts.Options[0].URL != srv.URL+"/p1.png" {
		t.Fatalf("options = %d %s", w.Code, w.Body)
	}

	items := []gin.HandlerFunc{
		HandleLibraryCoverOptions,
		HandleLibraryCoverChoose,
		HandleLibraryCoverUpload,
	}
	for itemIndex := range items {
		h := items[itemIndex]
		if w := call(
			h,
			http.MethodPost,
			formBody,
			[]byte("url="+srv.URL+"/chosen.png"),
			false,
		); w.Code != http.StatusNotFound {
			t.Errorf("user: %d", w.Code)
		}
	}

	if w := call(
		HandleLibraryCoverChoose,
		http.MethodPost,
		formBody,
		[]byte("url="+srv.URL+"/chosen.png"),
		true,
	); w.Code != http.StatusOK {
		t.Fatalf("choose: %d %s", w.Code, w.Body)
	}

	path, err := libraryCoverFile("movie", new(uint64(1)))
	if err != nil || filepath.Dir(path) != coverChosenDir() {
		t.Fatalf("cover after choosing = %q %v", path, err)
	}
	if w := coverRequest(t, "movie", "1"); width(w.Body.Bytes()) != 20 {
		t.Errorf("served cover after choosing: width %d", width(w.Body.Bytes()))
	}

	// A new provider URL (metadata refresh) doesn't replace the choice.
	if err := database.ExecNErr(
		"update dbmovies set poster = ? where id = 1",
		srv.URL+"/p2.png",
	); err != nil {
		t.Fatal(err)
	}
	if p, _ := libraryCoverFile("movie", new(uint64(1))); p != path {
		t.Errorf("cover after a refresh = %q", p)
	}

	// Upload: a picture replaces the choice; anything else is refused.
	upload := func(name string, data []byte) *httptest.ResponseRecorder {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write(data)
		mw.Close()

		return call(
			HandleLibraryCoverUpload,
			http.MethodPost,
			mw.FormDataContentType(),
			b.Bytes(),
			true,
		)
	}
	if w := upload("notes.txt", []byte("hello")); w.Code != http.StatusBadRequest {
		t.Errorf("text upload: %d", w.Code)
	}
	if w := upload("cover.png", pictures["/chosen.png"]); w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if files, _ := filepath.Glob(filepath.Join(coverChosenDir(), "movie-1.*")); len(files) != 1 {
		t.Errorf("chosen files = %v", files)
	}

	w = call(HandleLibraryCoverOptions, http.MethodGet, "", nil, true)
	if json.Unmarshal(w.Body.Bytes(), &opts) != nil || !opts.Chosen {
		t.Errorf("options after upload = %s", w.Body)
	}

	if w := call(
		HandleLibraryCoverChoose,
		http.MethodPost,
		formBody,
		[]byte("reset=1"),
		true,
	); w.Code != http.StatusOK {
		t.Fatalf("reset: %d", w.Code)
	}
	if w := coverRequest(t, "movie", "1"); width(w.Body.Bytes()) != 12 {
		t.Errorf("cover after reset: width %d", width(w.Body.Bytes()))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("chosen cover kept: %v", err)
	}
}
