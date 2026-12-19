package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// TestAccountExports: an account gets the playlists offered to accounts
// whose media groups it sees completely; the page proposes where its
// computer finds the server's folders; the download uses its saved mapping.
func TestAccountExports(t *testing.T) {
	gin.SetMode(gin.TestMode)

	group := func(name, path string) config.MediaTypeConfig {
		return config.MediaTypeConfig{
			Name:              name,
			TemplateQuality:   "HD",
			TemplateScheduler: "Default",
			Data:              []config.MediaDataConfig{{TemplatePath: path}},
			Lists: []config.MediaListsConfig{
				{Name: name + " List", TemplateList: "listA", TemplateQuality: "HD", Enabled: true},
			},
		}
	}

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "en", Path: "/data/movies"},
			{Name: "de", Path: "/data/filme"},
		},
		Media: config.MediaConfig{
			Movies: []config.MediaTypeConfig{group("EN", "en"), group("DE", "de")},
		},
		Export: []config.ExportConfig{
			{
				Name:         "English",
				MediaType:    "movie",
				Source:       "database",
				SourceGroups: []string{"movie_EN"},
				Target:       "m3u",
				ForAccounts:  true,
			},
			{Name: "All", MediaType: "movie", Source: "database", Target: "pls", ForAccounts: true},
			{Name: "Admins", MediaType: "movie", Source: "database", Target: "m3u"},
		},
	})

	items := []string{
		"insert into dbmovies (id, title, year, imdb_id) values (1, 'One', 2001, 'tt1')",
		"insert into movies (id, dbmovie_id, listname, missing) values (1, 1, 'EN List', 0)",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (1, 1, 1, '/data/movies/One/one.mkv')",
		"insert into users (username, password_hash, role) values ('anna', 'x', 'user')",
		"insert into account_shares (username, media_group, kind, value) values ('bob', 'movie_EN', 'folder', '/data/movies/One')",
	}
	for itemIndex2 := range items {
		q := items[itemIndex2]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser}
	bob.Shares = sharesOfAccount(&bob.Name)

	names := func(acc *userAccess) string {
		var out []string
		items := accountExports(acc)
		for itemIndex := range items {
			e := items[itemIndex]
			out = append(out, e.Name)
		}

		return logger.JoinStringsSep(out, ",")
	}

	for acc, want := range map[*userAccess]string{anna: "English", bob: "", adminAccess: "English,All"} {
		if got := names(acc); got != want {
			t.Errorf("%s: %q, want %q", acc.Name, got, want)
		}
	}

	if f := exportServerFolders(accountExports(anna)); len(f) != 1 || f[0] != "/data/movies" {
		t.Errorf("folders: %v", f)
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Host = "nas:9090"

	c.Request.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	if got := exportPathProposal(c, "/data/movies"); got != `\\nas\movies` {
		t.Errorf("Windows proposal %q", got)
	}

	c.Request.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64)")
	if got := exportPathProposal(c, "/data/movies/"); got != "smb://nas/movies" {
		t.Errorf("Linux proposal %q", got)
	}

	r := gin.New()
	r.GET("/export", func(c *gin.Context) { setClientSession(c, anna) }, HandleAccountExport)
	r.POST("/exports", func(c *gin.Context) { setClientSession(c, anna) }, HandleAccountExportsSave)

	get := func(name string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(
			w,
			httptest.NewRequest(http.MethodGet, "/export?name="+url.QueryEscape(name), nil),
		)

		return w
	}

	if w := get(
		"English",
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "/data/movies/One/one.mkv") {
		t.Errorf("without a mapping: %d %s", w.Code, w.Body)
	}

	values := []string{"All", "Admins", "nope"}
	for valueIndex := range values {
		name := values[valueIndex]
		if w := get(name); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, w.Code)
		}
	}

	form := url.Values{"from": {"/data/movies"}, "to": {`\\nas\movies`}, "style": {"auto"}}
	req := httptest.NewRequest(http.MethodPost, "/exports", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", w.Code)
	}

	w = get("English")
	if !strings.Contains(w.Body.String(), `\\nas\movies\One\one.mkv`) ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "English.m3u8") {
		t.Errorf("with the mapping: %s %v", w.Body, w.Header())
	}
}
