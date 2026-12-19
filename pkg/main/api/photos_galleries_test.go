package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPhotoGallerySave: only admins keep galleries; a gallery needs a name,
// a group with an upload folder, a folder that isn't an account's upload
// folder and known members; the folder defaults to the name, the password
// is kept when left empty and removed on request; a new link replaces the
// token; delete removes the gallery.
func TestPhotoGallerySave(t *testing.T) {
	gin.SetMode(gin.TestMode)

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "pics", Path: t.TempDir()},
			{Name: "uploads", Path: t.TempDir()},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{
			{
				Name:       "family",
				Data:       []config.MediaDataConfig{{TemplatePath: "pics"}},
				DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
			},
			{Name: "archive", Data: []config.MediaDataConfig{{TemplatePath: "pics"}}},
		}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups, features) values ('bea', 'x', 'user', '', '')",
	); err != nil {
		t.Fatal(err)
	}

	post := func(acc *userAccess, path string, h gin.HandlerFunc, v url.Values) int {
		r := gin.New()
		r.POST("/galleries", func(c *gin.Context) { setClientSession(c, acc) }, h)
		r.POST("/gallery/:id/:action", func(c *gin.Context) { setClientSession(c, acc) }, h)

		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "alert-danger") {
			return http.StatusBadRequest // the page again, with the error
		}

		return w.Code
	}

	ok := url.Values{
		"name":     {"Summer party"},
		"group":    {"family"},
		"password": {"party"},
		"members":  {"bea\nBEA\n"},
		"upload":   {"1"},
		"expires":  {"7d"},
	}
	with := func(k, v string) url.Values {
		n := url.Values{}
		for key, vals := range ok {
			n[key] = vals
		}

		n.Set(k, v)

		return n
	}

	user := &userAccess{Name: "tom", Role: database.RoleUser}

	items := []struct {
		acc  *userAccess
		v    url.Values
		want int
	}{
		{user, ok, http.StatusForbidden},
		{adminAccess, with("name", " "), http.StatusBadRequest},
		{adminAccess, with("group", "archive"), http.StatusBadRequest},
		{adminAccess, with("folder", "Bea"), http.StatusBadRequest},
		{adminAccess, with("members", "bea\nnobody"), http.StatusBadRequest},
		{adminAccess, with("password", "abc"), http.StatusBadRequest},
		{adminAccess, ok, http.StatusSeeOther},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := post(c.acc, "/galleries", HandlePhotoGallerySave, c.v); got != c.want {
			t.Errorf("%s %v: %d, want %d", c.acc.Name, c.v, got, c.want)
		}
	}

	all := database.PictureGalleries()
	if len(all) != 1 {
		t.Fatalf("galleries: %d", len(all))
	}

	g := all[0]
	if g.Folder != "Summer party" || g.Members != "bea" || !g.AllowUpload || g.AllowDownload ||
		g.ExpiresAt == "" ||
		!database.CheckPassword(g.PasswordHash, "party") ||
		len(g.Token) < 30 {
		t.Errorf("stored: %+v", g)
	}

	id := strconv.FormatUint(uint64(g.ID), 10)

	edit := url.Values{
		"id":       {id},
		"name":     {"Party"},
		"group":    {"family"},
		"folder":   {"Party 2026"},
		"expires":  {"keep"},
		"download": {"1"},
	}
	if got := post(
		adminAccess,
		"/galleries",
		HandlePhotoGallerySave,
		edit,
	); got != http.StatusSeeOther {
		t.Fatalf("edit: %d", got)
	}

	e, _ := database.GetPictureGallery(&g.ID)
	if e.Name != "Party" || e.Folder != "Party 2026" || e.PasswordHash != g.PasswordHash ||
		e.ExpiresAt != g.ExpiresAt ||
		e.Token != g.Token ||
		e.Members != "" ||
		!e.AllowDownload {
		t.Errorf("edited: %+v", e)
	}

	edit.Set("nopassword", "1")
	edit.Set("expires", "never")
	_ = post(adminAccess, "/galleries", HandlePhotoGallerySave, edit)

	if e, _ = database.GetPictureGallery(&g.ID); e.PasswordHash != "" || e.ExpiresAt != "" {
		t.Errorf("password and expiry not removed: %+v", e)
	}

	if got := post(
		adminAccess,
		"/gallery/"+id+"/token",
		HandlePhotoGalleryAction,
		nil,
	); got != http.StatusSeeOther {
		t.Errorf("new link: %d", got)
	}

	if e, _ = database.GetPictureGallery(&g.ID); e.Token == g.Token {
		t.Error("token unchanged")
	}

	if got := post(
		user,
		"/gallery/"+id+"/delete",
		HandlePhotoGalleryAction,
		nil,
	); got != http.StatusForbidden {
		t.Errorf("delete by a user: %d", got)
	}

	if got := post(
		adminAccess,
		"/gallery/"+id+"/delete",
		HandlePhotoGalleryAction,
		nil,
	); got != http.StatusSeeOther ||
		len(database.PictureGalleries()) != 0 {
		t.Errorf("delete: %d", got)
	}
}
