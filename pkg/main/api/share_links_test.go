package api

import (
	"archive/zip"
	"bytes"
	"io"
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

func TestShareExpiry(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	if exp, ok := shareExpiry("7d", now); !ok || !exp.Equal(now.Add(7*24*time.Hour)) {
		t.Errorf("7d: %v %v", exp, ok)
	}

	if exp, ok := shareExpiry(
		"2026-12-24",
		now,
	); !ok ||
		exp.Format(time.DateTime) != "2026-12-24 23:59:59" {
		t.Errorf("date: %v %v", exp, ok)
	}

	for _, v := range []string{"", "2y", "2026-11-26", "2028-01-01", "tomorrow"} {
		if _, ok := shareExpiry(v, now); ok {
			t.Errorf("%q accepted", v)
		}
	}
}

func shareRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	g := r.Group("/api")
	g.GET("/share/:token", HandleSharePage)
	g.POST("/share/:token", HandleSharePassword)
	g.GET("/share/:token/file/:fid", HandleShareFile)
	g.GET("/share/:token/zip", HandleShareZip)

	return r
}

func serve(r *gin.Engine, method, path, cookie string, form url.Values) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}

	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	return w
}

// TestShareLinks: a link lists and sends only its entry's files, a
// password locks them until it was given, an expired link is gone.
func TestShareLinks(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	loginLimiter.reset("192.0.2.1")

	dir := t.TempDir()
	a, b, other := filepath.Join(
		dir,
		"Album",
		"01.flac",
	), filepath.Join(
		dir,
		"Album",
		"02.flac",
	), filepath.Join(
		dir,
		"other.flac",
	)

	for _, f := range []string{a, b, other} {
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte("data of "+filepath.Base(f)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, s := range []string{
		"insert into dbalbums (id, title) values (4, 'Album')",
		"insert into albums (id, dbalbum_id, listname) values (4, 4, 'Music')",
		"insert into album_files (id, album_id, dbalbum_id, location, track_number) values (40, 4, 4, '" + a + "', 1), (41, 4, 4, '" + b + "', 2)",
		"insert into album_files (id, album_id, dbalbum_id, location) values (50, 5, 5, '" + other + "')",
	} {
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}

	hash, err := database.HashSharePassword("geheim")
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat)
	past := time.Now().UTC().Add(-time.Hour).Format(database.ShareTimeFormat)

	open := database.ShareLink{
		Token:     "open0000000000000000",
		Kind:      "album",
		EntryID:   4,
		Title:     "Album",
		ExpiresAt: future,
	}
	locked := database.ShareLink{
		Token:        "lock0000000000000000",
		Kind:         "album",
		EntryID:      4,
		Title:        "Album",
		ExpiresAt:    future,
		PasswordHash: hash,
	}
	gone := database.ShareLink{
		Token:     "gone0000000000000000",
		Kind:      "album",
		EntryID:   4,
		Title:     "Album",
		ExpiresAt: past,
	}

	for _, s := range []*database.ShareLink{&open, &locked, &gone} {
		if err := database.AddShareLink(s); err != nil {
			t.Fatal(err)
		}
	}

	r := shareRouter()

	w := serve(r, http.MethodGet, "/api/share/"+open.Token, "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "01.flac") ||
		!strings.Contains(w.Body.String(), "/zip") {
		t.Fatalf("open page: %d %s", w.Code, w.Body)
	}

	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+open.Token+"/file/41",
		"",
		nil,
	); w.Code != http.StatusOK ||
		w.Body.String() != "data of 02.flac" {
		t.Errorf("file: %d %q", w.Code, w.Body)
	}

	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+open.Token+"/file/50",
		"",
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("file of another entry: %d", w.Code)
	}

	w = serve(r, http.MethodGet, "/api/share/"+open.Token+"/zip", "", nil)

	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "01.flac" {
		t.Errorf("zip: %v %d", err, w.Body.Len())
	}

	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+gone.Token,
		"",
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("expired: %d", w.Code)
	}

	if w := serve(r, http.MethodGet, "/api/share/unknown", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", w.Code)
	}

	// Locked: the form, no files until the password was given.
	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+locked.Token,
		"",
		nil,
	); strings.Contains(w.Body.String(), "01.flac") ||
		!strings.Contains(w.Body.String(), `type="password"`) {
		t.Errorf("locked page shows files: %s", w.Body)
	}

	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+locked.Token+"/file/40",
		"",
		nil,
	); w.Code != http.StatusSeeOther {
		t.Errorf("locked file: %d", w.Code)
	}

	if w := serve(
		r,
		http.MethodPost,
		"/api/share/"+locked.Token,
		"",
		url.Values{"password": {"falsch"}},
	); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong password: %d", w.Code)
	}

	w = serve(
		r,
		http.MethodPost,
		"/api/share/"+locked.Token,
		"",
		url.Values{"password": {"geheim"}},
	)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
		t.Fatalf("password: %d %v", w.Code, w.Result().Cookies())
	}

	ck := w.Result().Cookies()[0]
	cookie := ck.Name + "=" + ck.Value

	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+locked.Token+"/file/40",
		cookie,
		nil,
	); w.Code != http.StatusOK {
		t.Errorf("unlocked file: %d", w.Code)
	}

	// The cookie of one link doesn't open another.
	if w := serve(
		r,
		http.MethodGet,
		"/api/share/"+locked.Token+"/file/40",
		ck.Name+"=x",
		nil,
	); w.Code != http.StatusSeeOther {
		t.Errorf("forged cookie: %d", w.Code)
	}

	if s, _ := database.GetShareLink(open.Token); s.Downloads != 2 {
		t.Errorf("downloads counted: %d", s.Downloads)
	}
}

// TestShareLinkRights: accounts with the share feature (and download) create
// links of what they see and delete only their own; My Account lists them.
func TestShareLinkRights(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestDataWith(
		t,
		config.MediaConfig{
			Movies: append(mediaGroup("EN"), mediaGroup("DE")...),
			Series: mediaGroup("X"),
		},
	)

	post := func(s *Session, h gin.HandlerFunc, form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("session", s)
		h(c)

		return w
	}

	sharer := &Session{
		UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"},
		Features: []string{database.FeatureShare, database.FeatureDownload},
	}
	noDownload := &Session{
		UserID:   "ben",
		Role:     database.RoleUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureShare},
	}
	plain := &Session{UserID: "cy", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	link := url.Values{"type": {"movie"}, "id": {"2"}, "expires": {"1d"}}

	if w := post(
		sharer,
		HandleShareCreate,
		link,
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "/api/share/") {
		t.Fatalf("own group: %d %s", w.Code, w.Body)
	}

	if w := post(
		sharer,
		HandleShareCreate,
		url.Values{"type": {"movie"}, "id": {"1"}, "expires": {"1d"}},
	); w.Code == http.StatusOK {
		t.Error("a link of another group's movie")
	}

	if w := post(noDownload, HandleShareCreate, link); w.Code != http.StatusForbidden {
		t.Errorf("without the download right: %d", w.Code)
	}

	if !accessOf(withSession(sharer)).allowsPath(http.MethodPost, "/api/admin/shares/create") ||
		accessOf(withSession(plain)).allowsPath(http.MethodPost, "/api/admin/shares/create") {
		t.Error("route access")
	}

	mine := database.ShareLinksBy("anna")
	if len(mine) != 1 || mine[0].CreatedBy != "anna" {
		t.Fatalf("anna's links: %+v", mine)
	}

	id := strconv.FormatUint(uint64(mine[0].ID), 10)
	if post(
		noDownload,
		HandleShareDelete,
		url.Values{"id": {id}},
	); len(
		database.ShareLinksBy("anna"),
	) != 1 {
		t.Error("another account deleted the link")
	}

	if w := post(
		sharer,
		HandleShareDelete,
		url.Values{"id": {id}, "mine": {"1"}},
	); len(
		database.ShareLinksBy("anna"),
	) != 0 ||
		!strings.Contains(string(translateOutput(w.Body.Bytes(), "en")), "No shared links") {
		t.Errorf("own delete: %s", w.Body)
	}
}

// TestShareMediaLink: a shared title links to its Library entry, shared
// pictures to the Photos page with their filter; a title that is gone to
// nothing.
func TestShareMediaLink(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Music: mediaGroup("M")}})

	if err := database.ExecNErr(
		"insert into albums (id, dbalbum_id, listname) values (4, 4, 'M List')",
	); err != nil {
		t.Fatal(err)
	}

	album := &database.ShareLink{Kind: "album", EntryID: 4}
	if got := shareMediaLink(album); got != "/api/admin/library?group=music_M#album/4" {
		t.Errorf("album: %q", got)
	}

	if got := shareMediaLink(&database.ShareLink{Kind: "album", EntryID: 9}); got != "" {
		t.Errorf("gone: %q", got)
	}

	pics := &database.ShareLink{
		Kind:      shareKindPictures,
		Selection: `{"group":"family","filter":"folder=Norwegen"}`,
	}
	if got := shareMediaLink(pics); got != "/api/admin/photos?folder=Norwegen&group=family" {
		t.Errorf("pictures: %q", got)
	}
}

// TestRenderSharesExpired: expired links come hidden behind the switch,
// shown when it was on (after a delete); with only expired links the
// table hides with them.
func TestRenderSharesExpired(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	gin.SetMode(gin.TestMode)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/admin/shares", nil)

	render := func(show bool) string {
		return renderComponentToString(renderShares(c, "", "", show))
	}

	past := time.Now().UTC().Add(-time.Hour).Format(database.ShareTimeFormat)
	if err := database.AddShareLink(&database.ShareLink{
		Token: "old00000000000000000", Kind: "album", EntryID: 4, Title: "Old", ExpiresAt: past, CreatedBy: "anna",
	}); err != nil {
		t.Fatal(err)
	}

	out := render(false)
	if !strings.Contains(out, `<div class="table-responsive share-expired d-none">`) ||
		!strings.Contains(out, `<tr class="share-expired d-none">`) ||
		!strings.Contains(out, "No active links.") || !strings.Contains(out, "with their downloads") {
		t.Errorf("only expired, hidden: %s", out)
	}

	if out := render(true); !strings.Contains(out, `<tr class="share-expired">`) ||
		!strings.Contains(out, `id="shareShowExpired" name="expired" value="1" checked`) ||
		!strings.Contains(out, `<div class="table-responsive share-expired">`) {
		t.Errorf("only expired, shown: %s", out)
	}

	future := time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat)
	if err := database.AddShareLink(&database.ShareLink{
		Token: "new00000000000000000", Kind: "album", EntryID: 4, Title: "New", ExpiresAt: future, CreatedBy: "anna",
	}); err != nil {
		t.Fatal(err)
	}

	if out := render(false); !strings.Contains(out, `<div class="table-responsive">`) ||
		!strings.Contains(out, `<tr class="share-expired d-none">`) || strings.Contains(out, "No active links.") ||
		!strings.Contains(out, "New") {
		t.Errorf("active and expired: %s", out)
	}
}
