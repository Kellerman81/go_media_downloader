package api

import (
	"encoding/json"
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

// A picture link takes likes and comments only when its creator allowed
// them; each visitor has their own like, kept per link.
func TestSharePhotoFeedback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useRememberSecret(t)
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	publicCommentLimit.hits = make(map[string][]time.Time)
	publicLikeLimit.hits = make(map[string][]time.Time)

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values
		('Bilder', '/data/Bilder/Urlaub/a.jpg', 'Urlaub', 1, 1, '2025-07-10 09:00:00'),
		('Bilder', '/data/Bilder/Privat/b.jpg', 'Privat', 1, 1, '2025-07-11 09:00:00')`,
	); err != nil {
		t.Fatal(err)
	}

	in := database.Getdatarow[uint](false, "select id from pictures where location like '%/a.jpg'")
	out := database.Getdatarow[uint](false, "select id from pictures where location like '%/b.jpg'")

	link := func(feedback bool) *database.ShareLink {
		sel, _ := json.Marshal(
			photoShareSelection{Group: "Bilder", IDs: []uint{in}, Feedback: feedback},
		)

		s := &database.ShareLink{
			Token:     newShareToken(),
			Kind:      shareKindPictures,
			Title:     "Holiday",
			CreatedBy: "admin",
			Selection: string(sel),
			ExpiresAt: time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat),
		}
		if err := database.AddShareLink(s); err != nil {
			t.Fatal(err)
		}

		return s
	}

	on, off := link(true), link(false)

	r := gin.New()
	api := r.Group("")
	api.GET("/share/:token", HandleSharePage)
	api.GET("/share/:token/info/:id", HandleSharePhotoInfo)
	api.POST("/share/:token/vote/:id", HandleSharePhotoVote)
	api.POST("/share/:token/comment/:id", HandleSharePhotoComment)

	do := func(method, path string, v url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		var req *http.Request
		if v != nil {
			req = httptest.NewRequest(method, path, strings.NewReader(v.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}

		req.RemoteAddr = "192.0.2.7:1234"
		if cookie != nil {
			req.AddCookie(cookie)
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	path := func(s *database.ShareLink, what string, id uint) string {
		return "/share/" + s.Token + "/" + what + "/" + strconv.FormatUint(uint64(id), 10)
	}

	// The first info hands out the visitor cookie.
	w := do(http.MethodGet, path(on, "info", in), nil, nil)

	var cookie *http.Cookie
	cks := w.Result().Cookies()
	for ckIndex := range cks {
		ck := cks[ckIndex]
		if ck.Name == shareVisitorCookie {
			cookie = ck
		}
	}

	if w.Code != http.StatusOK || cookie == nil {
		t.Fatalf("info: %d %v", w.Code, cookie)
	}

	info := func(ck *http.Cookie) publicPhotoInfo {
		var d publicPhotoInfo
		if err := json.Unmarshal(
			do(http.MethodGet, path(on, "info", in), nil, ck).Body.Bytes(),
			&d,
		); err != nil ||
			d.Public == nil {
			t.Fatalf("info: %v %+v", err, d)
		}

		return d
	}

	// Only likes and comments: the link shows no other details.
	if d := info(cookie); d.Name != "" || d.Taken != "" || d.Public.Name != "" {
		t.Errorf("info: %+v", d)
	}

	if w := do(
		http.MethodPost,
		path(on, "vote", in),
		url.Values{"value": {"1"}},
		cookie,
	); w.Code != http.StatusBadRequest {
		t.Errorf("vote without a token: %d", w.Code)
	}

	var voted struct {
		Likes int `json:"likes"`
		Vote  int `json:"vote"`
	}

	w = do(
		http.MethodPost,
		path(on, "vote", in),
		url.Values{"value": {"1"}, "token": {info(cookie).Public.Token}},
		cookie,
	)
	if err := json.Unmarshal(
		w.Body.Bytes(),
		&voted,
	); err != nil || voted.Vote != 1 ||
		voted.Likes != 1 {
		t.Errorf("vote: %d %s", w.Code, w.Body)
	}

	visitor := "share:" + strconv.FormatUint(uint64(on.ID), 10) + ":" + cookie.Value
	if shareVoterLink(visitor) != on.ID {
		t.Errorf("voter link: %d", shareVoterLink(visitor))
	}

	aged := publicToken(visitor, time.Now().Add(-time.Minute))
	if w := do(
		http.MethodPost,
		path(on, "comment", in),
		url.Values{"name": {"Oma"}, "text": {"Schön"}, "token": {aged}},
		cookie,
	); w.Code != http.StatusOK {
		t.Errorf("comment: %d %s", w.Code, w.Body)
	}

	if d := info(
		cookie,
	); d.Public.Vote != 1 || len(d.Public.Comments) != 1 ||
		d.Public.Comments[0].Name != "Oma" {
		t.Errorf("info after like and comment: %+v", d.Public)
	}

	// Pictures outside the link stay hidden.
	if w := do(http.MethodGet, path(on, "info", out), nil, cookie); w.Code != http.StatusNotFound {
		t.Errorf("info of another picture: %d", w.Code)
	}

	// A link without likes and comments refuses them.
	if w := do(http.MethodGet, path(off, "info", in), nil, nil); w.Code != http.StatusForbidden {
		t.Errorf("info without feedback: %d", w.Code)
	}

	if w := do(
		http.MethodPost,
		path(off, "vote", in),
		url.Values{"value": {"1"}, "token": {aged}},
		cookie,
	); w.Code != http.StatusForbidden {
		t.Errorf("vote without feedback: %d", w.Code)
	}

	if w := do(
		http.MethodPost,
		path(off, "comment", in),
		url.Values{"name": {"x"}, "text": {"y"}, "token": {aged}},
		cookie,
	); w.Code != http.StatusForbidden {
		t.Errorf("comment without feedback: %d", w.Code)
	}

	for s, want := range map[*database.ShareLink]string{on: "phInteract = true", off: "phInteract = false"} {
		if body := do(
			http.MethodGet,
			"/share/"+s.Token,
			nil,
			nil,
		).Body.String(); !strings.Contains(
			body,
			want,
		) {
			t.Errorf("page of %s: no %q", s.Title, want)
		}
	}
}

// TestSharePhotosZip: a gallery link that allows downloads answers /zip
// with the ZIP (it was refused with 404 as a link without a media kind).
func TestSharePhotosZip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useRememberSecret(t)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jpg"), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: dir}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	loc := filepath.Join(dir, "a.jpg")
	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values
		('Bilder', ?, '', 4, 1, '2025-07-10 09:00:00')`, &loc,
	); err != nil {
		t.Fatal(err)
	}

	sel, _ := json.Marshal(photoShareSelection{Group: "Bilder", Allowed: true})
	s := &database.ShareLink{
		Token:     newShareToken(),
		Kind:      shareKindPictures,
		Title:     "Holiday",
		CreatedBy: "admin",
		Selection: string(sel),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat),
	}
	if err := database.AddShareLink(s); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/share/:token/zip", HandleShareZip)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/share/"+s.Token+"/zip", nil))

	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "PK") {
		t.Errorf("status %d, body %.20q", w.Code, w.Body.String())
	}
}
