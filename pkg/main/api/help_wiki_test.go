package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

const testWikiWeb = `# Web Interface

Intro with a [link to General](General#settings), a [GitHub link](https://github.com/Kellerman81/go_media_downloader/wiki/Photos#setup), a [same page link](#tools--features),
an [outside link](https://example.org) and <b>raw html</b>.

## Library

![The Library](https://raw.githubusercontent.com/x/y/main/docs/library.png)

| Column | Meaning |
|---|---|
| a | b |

### Library (more)

Details.

## Tools & Features

Tools text.

## Library

Second heading with the same name.
`

func useTestWiki(t *testing.T, pages map[string]string) {
	t.Helper()

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	dir := t.TempDir()
	for name, md := range pages {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(md), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	general := config.GetSettingsGeneral()
	old := general.HelpWikiURL
	general.HelpWikiURL = dir
	t.Cleanup(func() { config.GetSettingsGeneral().HelpWikiURL = old })
}

func TestRenderHelpWiki(t *testing.T) {
	useTestWiki(t, nil)

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}
	user := &userAccess{Name: "u", Role: database.RoleUser}

	doc, err := renderHelpWiki(admin, "Web", []byte(testWikiWeb), "")
	if err != nil {
		t.Fatal(err)
	}

	wants := []string{
		`<h2 id="library">`,
		`<h3 id="library-more">`,
		`<h2 id="tools--features">`,
		`<h2 id="library-1">`,
		`href="/help/wiki/General#settings"`,
		`href="/help/wiki/Photos#setup"`,
		`href="#tools--features"`,
		`href="https://example.org" target="_blank" rel="noopener noreferrer"`,
		`loading="lazy"`,
		`<table class="table table-sm table-bordered">`,
	}
	for i := range wants {
		if !strings.Contains(doc.body, wants[i]) {
			t.Errorf("admin page lacks %s:\n%s", wants[i], doc.body)
		}
	}

	if strings.Contains(doc.body, "<b>") {
		t.Error("raw HTML of the wiki was rendered")
	}

	if doc.title != "Web Interface" || len(doc.headings) != 4 ||
		doc.headings[1].id != "library-more" {
		t.Errorf("title %q, headings %+v", doc.title, doc.headings)
	}

	// Accounts without the admin role don't get links to admin pages.
	doc, err = renderHelpWiki(user, "Web", []byte(testWikiWeb), "")
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(doc.body, "/help/wiki/General") ||
		!strings.Contains(doc.body, "link to General") {
		t.Errorf("user page links an admin page: %s", doc.body)
	}

	// A section reaches up to the next heading of its level.
	doc, err = renderHelpWiki(admin, "Web", []byte(testWikiWeb), "library")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(doc.body, "Details.") || strings.Contains(doc.body, "Tools text") ||
		strings.Contains(doc.body, "Intro") || doc.title != "Library" {
		t.Errorf("section library: %q %s", doc.title, doc.body)
	}

	doc, err = renderHelpWiki(admin, "Web", []byte(testWikiWeb), "tools--features")
	if err != nil || !strings.Contains(doc.body, "Tools text") ||
		strings.Contains(doc.body, "Second heading") {
		t.Errorf("section tools: %v %s", err, doc.body)
	}

	if _, err := renderHelpWiki(admin, "Web", []byte(testWikiWeb), "missing"); err == nil {
		t.Error("a missing section rendered")
	}
}

func TestHelpWikiAccessAndSource(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	general := config.GetSettingsGeneral()
	old := general.HelpWikiURL
	t.Cleanup(func() { config.GetSettingsGeneral().HelpWikiURL = old })

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}
	user := &userAccess{Name: "u", Role: database.RoleUser}

	for value, want := range map[string]string{
		"":                       helpWikiDefault,
		"off":                    "",
		"https://wiki.example":   "https://wiki.example/",
		"https://wiki.example/":  "https://wiki.example/",
		"/config/wiki":           "/config/wiki",
		"  https://w.example/x ": "https://w.example/x/",
	} {
		general.HelpWikiURL = value
		if got := helpWikiSource(); got != want {
			t.Errorf("help_wiki_url %q: source %q, want %q", value, got, want)
		}
	}

	general.HelpWikiURL = ""

	cases := []struct {
		acc  *userAccess
		page string
		want bool
	}{
		{admin, "Web", true},
		{admin, helpWikiUserPage, true},
		{user, helpWikiUserPage, true},
		{user, "Web", false},
		{user, "General", false},
		{admin, "../etc/passwd", false},
		{admin, "Web.md", false},
		{nil, helpWikiUserPage, true},
	}
	for i := range cases {
		if got := helpWikiAllowed(cases[i].acc, cases[i].page); got != cases[i].want {
			t.Errorf("allowed %+v %q = %v", cases[i].acc, cases[i].page, got)
		}
	}

	if len(helpWikiContexts(nil)) != len(helpWikiAdminContexts) ||
		len(helpWikiContexts(user)) != len(helpWikiUserContexts) {
		t.Error("admin pages (no account) or accounts get the wrong context help")
	}

	general.HelpWikiURL = "off"
	if helpWikiAllowed(admin, "Web") || helpWikiContexts(admin) != nil ||
		helpWikiTab(admin) != nil {
		t.Error("help_wiki_url = off still shows the wiki")
	}
}

func TestHelpWikiMarkdownCache(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++

		if r.URL.Path != "/wiki/Web.md" {
			http.NotFound(w, r)

			return
		}

		_, _ = w.Write([]byte("# Web\n"))
	}))

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	general := config.GetSettingsGeneral()
	old := general.HelpWikiURL
	general.HelpWikiURL = srv.URL + "/wiki"
	t.Cleanup(func() {
		config.GetSettingsGeneral().HelpWikiURL = old
		_ = os.RemoveAll(helpWikiCacheDir(srv.URL + "/wiki/"))
	})

	for range 2 {
		if md, err := helpWikiMarkdown(t.Context(), "Web"); err != nil || string(md) != "# Web\n" {
			t.Fatalf("Web.md: %q %v", md, err)
		}
	}

	if hits != 1 {
		t.Errorf("the wiki was asked %d times, want once (then the cache)", hits)
	}

	if _, err := helpWikiMarkdown(t.Context(), "Missing"); err == nil {
		t.Error("a missing page loaded")
	}

	// Unreachable wiki: the old copy serves.
	cached := filepath.Join(helpWikiCacheDir(srv.URL+"/wiki/"), "Web.md")
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(cached, past, past); err != nil {
		t.Fatal(err)
	}

	srv.Close()

	if md, err := helpWikiMarkdown(t.Context(), "Web"); err != nil || string(md) != "# Web\n" {
		t.Errorf("stale copy: %q %v", md, err)
	}
}

func TestHandleHelpWiki(t *testing.T) {
	useTestWiki(t, map[string]string{
		"Web":            testWikiWeb,
		helpWikiUserPage: "# User guide\n\n## Library\n\nBrowse.\n\n## Photos\n\nPictures.\n",
	})

	call := func(s *Session, page, query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", s)
		c.Params = gin.Params{{Key: "page", Value: page}}
		c.Request = httptest.NewRequest(http.MethodGet, "/help/wiki/"+page+query, nil)
		HandleHelpWiki(c)

		return w
	}

	admin := &Session{UserID: "chief", Role: database.RoleAdmin}
	user := &Session{UserID: "anna", Role: database.RoleUser}

	w := call(admin, "Web", "?panel=1&section=library")
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, "Details.") ||
		strings.Contains(
			body,
			"Tools text",
		) || !strings.Contains(body, `href="/help/wiki/Web#library"`) {
		t.Errorf("admin panel: %d %s", w.Code, body)
	}

	w = call(admin, "Web", "?part=1")
	if body := w.Body.String(); !strings.Contains(body, "Tools text") ||
		!strings.Contains(body, `href="#library-more"`) {
		t.Errorf("admin part: %s", body)
	}

	w = call(user, "Web", "?panel=1")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/help/wiki/"+helpWikiUserPage {
		t.Errorf("user opened an admin page: %d %s", w.Code, w.Header().Get("Location"))
	}

	w = call(user, helpWikiUserPage, "?panel=1&section=photos")
	if body := w.Body.String(); !strings.Contains(body, "Pictures.") ||
		strings.Contains(body, "Browse.") {
		t.Errorf("user panel: %s", body)
	}

	w = call(admin, "Install", "?part=1")
	if !strings.Contains(w.Body.String(), "alert-warning") {
		t.Errorf("missing page: %s", w.Body.String())
	}

	w = call(user, "", "")
	if w.Header().Get("Location") != "/help/wiki/"+helpWikiUserPage {
		t.Errorf("start page of a user: %s", w.Header().Get("Location"))
	}
}
