package api

import (
	"bytes"
	"encoding/json"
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

// TestGallery: a guest gets in with a name and the gallery's password (not
// with a member's name), a member with its account; both upload into their
// folder of the gallery, where a file the gallery has already, under any
// name, is skipped; pictures outside the gallery aren't served; the cookie
// can't be changed to another name and ends with a new gallery password;
// WebDAV takes the same logins and writes only into the own folder.
func TestGallery(t *testing.T) {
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
	loginLimiter.reset("192.0.2.1")
	t.Cleanup(func() { loginLimiter.reset("192.0.2.1") })

	userHash, _ := database.HashSharePassword("bea-secret")
	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups, features) values ('bea', ?, 'user', '', ''), ('tom', ?, 'user', '', '')",
		&userHash,
		&userHash,
	); err != nil {
		t.Fatal(err)
	}

	galleryHash, _ := database.HashSharePassword("party")
	g := &database.PictureGallery{
		MediaGroup:    "family",
		Name:          "Summer party",
		Folder:        "Party",
		Token:         newShareToken(),
		PasswordHash:  galleryHash,
		Members:       "bea",
		AllowUpload:   true,
		AllowDownload: true,
		AllowFeedback: true,
	}

	id, err := database.AddPictureGallery(g)
	if err != nil {
		t.Fatal(err)
	}

	g.ID = id

	r := gin.New()
	api := r.Group("")
	api.GET("/gallery/:token", HandleGalleryPage)
	api.POST("/gallery/:token/join", HandleGalleryJoin)
	api.POST("/gallery/:token/login", HandleGalleryLogin)
	api.POST("/gallery/:token/leave", HandleGalleryLeave)
	api.POST("/gallery/:token/upload", HandleGalleryUpload)
	api.GET("/gallery/:token/original/:id", HandleGalleryOriginal)
	api.GET("/gallery/:token/live/:id", HandleGalleryLive)
	api.GET("/gallery/:token/info/:id", HandleGalleryInfo)
	api.POST("/gallery/:token/vote/:id", HandleGalleryVote)
	api.POST("/gallery/:token/comment/:id", HandleGalleryComment)

	items := galleryDavMethods
	for itemIndex2 := range items {
		m := items[itemIndex2]
		r.Handle(m, galleryDavPrefix+":token/*path", HandleGalleryDav)
	}

	r.DELETE(galleryDavPrefix+":token/*path", HandleGalleryDav)

	base := galleryPrefix + g.Token

	do := func(req *http.Request, cookie *http.Cookie) *httptest.ResponseRecorder {
		if cookie != nil {
			req.AddCookie(cookie)
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	form := func(path string, v url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		return do(req, cookie)
	}

	cookieOf := func(w *httptest.ResponseRecorder) *http.Cookie {
		items := w.Result().Cookies()
		for itemIndex := range items {
			c := items[itemIndex]
			if strings.HasPrefix(c.Name, "gmd_gal_") && c.Value != "" {
				return c
			}
		}

		return nil
	}

	upload := func(cookie *http.Cookie, files map[string]string) map[string]float64 {
		var body bytes.Buffer

		mw := multipart.NewWriter(&body)
		for name, content := range files {
			fw, _ := mw.CreateFormFile("file", name)
			_, _ = fw.Write([]byte(content))
		}

		mw.Close()

		req := httptest.NewRequest(http.MethodPost, base+"/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())

		var d map[string]float64

		_ = json.Unmarshal(do(req, cookie).Body.Bytes(), &d)

		return d
	}

	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(up, "Party", rel))
		if err != nil {
			return "-"
		}

		return string(b)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, base, nil),
		nil,
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `name="name"`) {
		t.Fatalf("join form: %d", w.Code)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, galleryPrefix+"nope", nil),
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("unknown gallery: %d", w.Code)
	}

	values := []struct {
		v    url.Values
		want int
	}{
		{url.Values{"name": {"Anna"}, "password": {"wrong"}}, http.StatusUnauthorized},
		{url.Values{"name": {"BEA"}, "password": {"party"}}, http.StatusBadRequest},
		{url.Values{"name": {" ... "}, "password": {"party"}}, http.StatusBadRequest},
	}
	for valueIndex := range values {
		c := values[valueIndex]
		if w := form(base+"/join", c.v, nil); w.Code != c.want || cookieOf(w) != nil {
			t.Errorf("join %v: %d", c.v, w.Code)
		}
	}

	w := form(base+"/join", url.Values{"name": {"  Anna   Maria "}, "password": {"party"}}, nil)
	anna := cookieOf(w)

	if w.Code != http.StatusSeeOther || anna == nil {
		t.Fatalf("join: %d", w.Code)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, base, nil),
		anna,
	); !strings.Contains(w.Body.String(), "Anna Maria") ||
		!strings.Contains(w.Body.String(), "galFiles") {
		t.Errorf("gallery page for Anna: %d", w.Code)
	}

	if d := upload(
		anna,
		map[string]string{"a.jpg": "one", "notes.txt": "x"},
	); d["saved"] != 1 ||
		d["failed"] != 1 {
		t.Errorf("Anna's upload: %v", d)
	}

	if read("Anna Maria/a.jpg") != "one" {
		t.Errorf("Anna's file: %s", read("Anna Maria/a.jpg"))
	}

	// A member: wrong account, then bea; the same picture under another name is skipped.
	if w := form(
		base+"/login",
		url.Values{"username": {"tom"}, "password": {"bea-secret"}},
		nil,
	); w.Code != http.StatusUnauthorized {
		t.Errorf("non-member login: %d", w.Code)
	}

	bea := cookieOf(
		form(base+"/login", url.Values{"username": {"bea"}, "password": {"bea-secret"}}, nil),
	)
	if bea == nil {
		t.Fatal("member login failed")
	}

	if d := upload(
		bea,
		map[string]string{"IMG_9.jpg": "one", "b.jpg": "two"},
	); d["saved"] != 1 ||
		d["skipped"] != 1 {
		t.Errorf("bea's upload: %v", d)
	}

	if read("bea/b.jpg") != "two" || read("bea/IMG_9.jpg") != "-" {
		t.Errorf("bea's folder: %s %s", read("bea/b.jpg"), read("bea/IMG_9.jpg"))
	}

	// A cookie with another name doesn't count.
	forged := *anna
	forged.Value = "guest." + strings.SplitN(galleryCookieValueFor(g, "bea"), ".", 3)[1] + "." + strings.SplitN(anna.Value, ".", 3)[2]

	if w := do(
		httptest.NewRequest(http.MethodGet, base, nil),
		&forged,
	); !strings.Contains(
		w.Body.String(),
		`name="name"`,
	) {
		t.Error("forged cookie let in")
	}

	// Pictures: only the gallery's.
	pid := func(loc string) string {
		// The scan after an upload may have it already.
		database.ExecN(
			"insert or ignore into pictures (media_group, location, folder, file_size, file_mtime) values ('family', ?, 'x', 3, 1)",
			loc,
		)

		return strconv.Itoa(
			int(
				database.Getdatarow[uint](false, "select id from pictures where location = ?", loc),
			),
		)
	}

	in, out := pid(
		filepath.Join(up, "Party", "Anna Maria", "a.jpg"),
	), pid(
		filepath.Join(up, "bea", "private.jpg"),
	)

	if w := do(
		httptest.NewRequest(http.MethodGet, base+"/original/"+in, nil),
		anna,
	); w.Code != http.StatusOK ||
		w.Body.String() != "one" {
		t.Errorf("gallery picture: %d", w.Code)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, base+"/original/"+out, nil),
		anna,
	); w.Code != http.StatusNotFound {
		t.Errorf("picture outside the gallery: %d", w.Code)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, base+"/original/"+in, nil),
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("picture without joining: %d", w.Code)
	}

	// Live clips: the same access (warm=1 answers without converting).
	tcs := []struct {
		id     string
		cookie *http.Cookie
		want   int
	}{{in, anna, http.StatusNoContent}, {out, anna, http.StatusNotFound}, {in, nil, http.StatusNotFound}}
	for tcIndex := range tcs {
		tc := tcs[tcIndex]
		if w := do(
			httptest.NewRequest(http.MethodGet, base+"/live/"+tc.id+"?warm=1", nil),
			tc.cookie,
		); w.Code != tc.want {
			t.Errorf(
				"live clip %s (joined %v): %d, want %d",
				tc.id,
				tc.cookie != nil,
				w.Code,
				tc.want,
			)
		}
	}

	// Who uploaded it; likes, dislikes and comments of the visitors (the
	// picture's: the public pages count the likes).
	info := func(cookie *http.Cookie) publicPhotoInfo {
		var d publicPhotoInfo

		w := do(httptest.NewRequest(http.MethodGet, base+"/info/"+in, nil), cookie)
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatalf("info: %d %v", w.Code, err)
		}

		return d
	}

	publicCommentLimit.hits = make(map[string][]time.Time)
	publicLikeLimit.hits = make(map[string][]time.Time)

	if d := info(anna); d.Uploader != "Anna Maria" || d.Public.Name != "Anna Maria" {
		t.Errorf("info: %+v", d)
	}

	vote := func(cookie *http.Cookie, v string) map[string]int {
		var d map[string]int

		token := info(cookie).Public.Token
		_ = json.Unmarshal(
			form(base+"/vote/"+in, url.Values{"value": {v}, "token": {token}}, cookie).Body.Bytes(),
			&d,
		)

		return d
	}

	// Without the token of the info, no vote; a token is the visitor's.
	if w := form(
		base+"/vote/"+in,
		url.Values{"value": {"1"}},
		anna,
	); w.Code != http.StatusBadRequest {
		t.Errorf("vote without a token: %d", w.Code)
	}

	if w := form(
		base+"/vote/"+in,
		url.Values{"value": {"1"}, "token": {info(bea).Public.Token}},
		anna,
	); w.Code != http.StatusBadRequest {
		t.Errorf("vote with another visitor's token: %d", w.Code)
	}

	if d := vote(anna, "1"); d["likes"] != 1 || d["vote"] != 1 {
		t.Errorf("Anna likes: %v", d)
	}

	if d := vote(bea, "-1"); d["likes"] != 1 || d["dislikes"] != 1 || d["vote"] != -1 {
		t.Errorf("bea dislikes: %v", d)
	}

	picID, _ := strconv.Atoi(in)
	if n, _, _ := database.PictureVotes(new(uint(picID)), new("")); n != 1 {
		t.Errorf("public likes: %d", n)
	}

	if d := vote(anna, "1"); d["likes"] != 0 || d["vote"] != 0 {
		t.Errorf("Anna takes the like back: %v", d)
	}

	if w := form(
		base+"/vote/"+in,
		url.Values{"value": {"5"}, "token": {info(anna).Public.Token}},
		anna,
	); w.Code != http.StatusBadRequest {
		t.Errorf("vote 5: %d", w.Code)
	}

	// Comments: a form token at least a few seconds old; the hidden field
	// filled (a bot) is answered as stored but drops the comment.
	annaVoter := galleryVoter(g, "Anna Maria")
	if w := form(
		base+"/comment/"+in,
		url.Values{"text": {"Too fast"}, "token": {info(anna).Public.Token}},
		anna,
	); w.Code != http.StatusBadRequest {
		t.Errorf("comment with a fresh token: %d", w.Code)
	}

	aged := publicToken(annaVoter, time.Now().Add(-time.Minute))
	if w := form(
		base+"/comment/"+in,
		url.Values{"text": {"Buy pills"}, "token": {aged}, "website": {"x"}},
		anna,
	); w.Code != http.StatusOK {
		t.Errorf("honeypot comment: %d", w.Code)
	}

	if w := form(
		base+"/comment/"+in,
		url.Values{"text": {"Great shot"}, "name": {"bea"}, "token": {aged}},
		anna,
	); w.Code != http.StatusOK {
		t.Errorf("comment: %d %s", w.Code, w.Body)
	}

	if w := form(
		base+"/comment/"+in,
		url.Values{"text": {"x"}},
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("comment without joining: %d", w.Code)
	}

	if d := info(bea); len(d.Public.Comments) != 1 || d.Public.Comments[0].Name != "Anna Maria" ||
		d.Public.Vote != -1 || d.Public.Dislikes != 1 {
		t.Errorf("info for bea: %+v", d.Public)
	}

	// Likes and comments switched off: the info has none, votes and
	// comments are refused.
	g.AllowFeedback = false
	if err := database.UpdatePictureGallery(g); err != nil {
		t.Fatal(err)
	}

	if d := info(bea); d.Public != nil || d.Uploader != "Anna Maria" {
		t.Errorf("info without feedback: %+v", d)
	}

	if w := form(
		base+"/vote/"+in,
		url.Values{"value": {"1"}, "token": {aged}},
		anna,
	); w.Code != http.StatusForbidden {
		t.Errorf("vote without feedback: %d", w.Code)
	}

	if w := form(
		base+"/comment/"+in,
		url.Values{"text": {"Hi"}, "token": {aged}},
		anna,
	); w.Code != http.StatusForbidden {
		t.Errorf("comment without feedback: %d", w.Code)
	}

	if w := do(
		httptest.NewRequest(http.MethodGet, base, nil),
		anna,
	); !strings.Contains(
		w.Body.String(),
		"phInteract = false",
	) {
		t.Error("page without feedback still offers likes")
	}

	g.AllowFeedback = true
	if err := database.UpdatePictureGallery(g); err != nil {
		t.Fatal(err)
	}

	// WebDAV.
	dav := func(method, path, user, pass, body string) int {
		req := httptest.NewRequest(method, galleryDavPrefix+g.Token+path, strings.NewReader(body))
		if user != "" {
			req.SetBasicAuth(user, pass)
		}

		return do(req, nil).Code
	}

	entries := []struct {
		method, path, user, pass, body string
		want                           int
	}{
		{"PROPFIND", "/", "", "", "", http.StatusUnauthorized},
		{"PROPFIND", "/", "Cleo", "wrong", "", http.StatusUnauthorized},
		{"PROPFIND", "/", "bea", "party", "", http.StatusUnauthorized},
		{"PROPFIND", "/", "bea", "bea-secret", "", http.StatusMultiStatus},
		{"PROPFIND", "/", "Cleo", "party", "", http.StatusMultiStatus},
		{http.MethodPut, "/Cleo/c.jpg", "Cleo", "party", "three", http.StatusCreated},
		{http.MethodPut, "/Cleo/d.jpg", "Cleo", "party", "two", http.StatusNoContent},
		{http.MethodPut, "/bea/e.jpg", "Cleo", "party", "four", http.StatusForbidden},
		{http.MethodDelete, "/Cleo/c.jpg", "Cleo", "party", "", http.StatusForbidden},
	}
	for entryIndex := range entries {
		c := entries[entryIndex]
		loginLimiter.reset("192.0.2.1")

		if got := dav(c.method, c.path, c.user, c.pass, c.body); got != c.want {
			t.Errorf("%s %s as %s: %d, want %d", c.method, c.path, c.user, got, c.want)
		}
	}

	if read("Cleo/c.jpg") != "three" || read("Cleo/d.jpg") != "-" || read("bea/e.jpg") != "-" {
		t.Error("WebDAV files")
	}

	// A new gallery password ends the guests' cookies; a closed gallery is gone.
	g.PasswordHash, _ = database.HashSharePassword("other")
	_ = database.UpdatePictureGallery(g)

	if w := do(
		httptest.NewRequest(http.MethodGet, base, nil),
		anna,
	); !strings.Contains(
		w.Body.String(),
		`name="name"`,
	) {
		t.Error("old cookie after a new password")
	}

	g.ExpiresAt = time.Now().Add(-time.Minute).UTC().Format(database.ShareTimeFormat)
	_ = database.UpdatePictureGallery(g)

	if w := do(httptest.NewRequest(http.MethodGet, base, nil), bea); w.Code != http.StatusNotFound {
		t.Errorf("expired gallery: %d", w.Code)
	}
}

func galleryCookieValueFor(g *database.PictureGallery, name string) string {
	_, v := galleryCookie(g, name, false)

	return v
}
