package api

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestCleanMediaFx(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{`{"brightness":100,"scale":100}`, ""},
		{
			`{"brightness":120.04,"hue":999,"blur":-3,"bogus":7,"rotate":-90}`,
			`{"brightness":120,"hue":360,"rotate":-90}`,
		},
		{`{"scale":10}`, `{"scale":25}`},
	}
	for i := range cases {
		c := &cases[i]
		if got, ok := cleanMediaFx(c.in); !ok || got != c.want {
			t.Errorf("cleanMediaFx(%s) = %s %v, want %s", c.in, got, ok, c.want)
		}
	}

	if _, ok := cleanMediaFx("[1,2]"); ok {
		t.Error("a JSON array was accepted")
	}
}

func TestMediaFx(t *testing.T) {
	gin.SetMode(gin.TestMode)

	pics := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "family",
			Data: []config.MediaDataConfig{{TemplatePath: "pics"}},
		}}},
	})

	var buf bytes.Buffer

	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})

	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}

	orig := filepath.Join(pics, "Trip", "a.jpg")
	if err := os.MkdirAll(filepath.Dir(orig), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(orig, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	lat, lon := 52.5, 13.4

	id, err := database.UpsertPicture(&database.Picture{
		MediaGroup:  "family",
		Location:    orig,
		Folder:      "Trip",
		FileSize:    int64(buf.Len()),
		FileMtime:   time.Now().Unix(),
		Width:       8,
		Height:      6,
		TakenAt:     "2025-07-10 09:00:00",
		TakenSource: "exif",
		Camera:      "Cam",
		Latitude:    &lat,
		Longitude:   &lon,
	})
	if err != nil {
		t.Fatal(err)
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_family"}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	admin := &userAccess{Name: "root", Role: database.RoleAdmin}

	do := func(acc *userAccess, method, path, contentType string, body []byte) *httptest.ResponseRecorder {
		r := gin.New()
		set := func(c *gin.Context) { setClientSession(c, acc) }
		r.GET("/photos/fx/:id", set, HandlePhotoFx)
		r.POST("/photos/fx/:id", set, HandlePhotoFx)
		r.POST("/photos/fx/:id/save", set, HandlePhotoFxSave)
		r.POST("/library/play/fx", set, HandlePlayerFx)

		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	path := "/photos/fx/" + strconv.FormatUint(uint64(id), 10)
	form := "application/x-www-form-urlencoded"

	w := do(
		anna,
		http.MethodPost,
		path,
		form,
		[]byte(url.Values{"settings": {`{"brightness":130,"rotate":90,"nope":1}`}}.Encode()),
	)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	if w := do(
		anna,
		http.MethodGet,
		path,
		"",
		nil,
	); w.Body.String() != `{"brightness":130,"rotate":90}` {
		t.Errorf("anna reads %s", w.Body)
	}

	if w := do(admin, http.MethodGet, path, "", nil); w.Body.String() != "{}" {
		t.Errorf("another account sees anna's settings: %s", w.Body)
	}

	if w := do(bob, http.MethodGet, path, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("bob without the group: %d", w.Code)
	}

	do(anna, http.MethodPost, path, form, []byte("settings=%7B%7D"))

	if got := database.GetMediaFilter(new("anna"), new("picture"), &id); got != "" {
		t.Errorf("defaults kept a row: %s", got)
	}

	if w := do(
		anna,
		http.MethodPost,
		"/library/play/fx",
		form,
		[]byte("kind=picture&id=1&settings=%7B%7D"),
	); w.Code != http.StatusNotFound {
		t.Errorf("the player stored a picture: %d", w.Code)
	}

	// An admin saves the picture with its filters as a new one.
	upload := func(content []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer

		mw := multipart.NewWriter(&body)
		part, _ := mw.CreateFormFile("file", "edited.jpg")
		_, _ = part.Write(content)
		mw.Close()

		return do(admin, http.MethodPost, path+"/save", mw.FormDataContentType(), body.Bytes())
	}

	if w := upload([]byte("not a picture")); w.Code != http.StatusBadRequest {
		t.Errorf("a text file was saved: %d", w.Code)
	}

	if w := upload(
		buf.Bytes(),
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "a (edited).jpg") {
		t.Fatalf("save as new: %d %q", w.Code, w.Body.String())
	}

	if w := upload(buf.Bytes()); !strings.Contains(w.Body.String(), "a (edited) (2).jpg") {
		t.Errorf("second save: %s", w.Body)
	}

	p, err := database.Structscan[database.Picture](
		"select id, folder, taken_at, camera, latitude from pictures where location = ?",
		false,
		new(filepath.Join(pics, "Trip", "a (edited).jpg")),
	)
	if err != nil || p.ID == 0 || p.TakenAt[:10] != "2025-07-10" || p.Camera != "Cam" ||
		p.Latitude == nil ||
		*p.Latitude != lat ||
		p.Folder != "Trip" {
		t.Errorf("new picture row: %+v %v", p, err)
	}
}
