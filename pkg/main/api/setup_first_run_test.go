package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

func TestFirstRun(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() {
		config.Configfile = oldFile
		firstRun.token = ""
		loginLimiter.reset("192.0.2.9")
	})

	// Configured: no link.
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if link := StartFirstRun("9090"); link != "" {
		t.Fatalf("link for a configured install: %s", link)
	}

	config.ClearCfg("")

	link := StartFirstRun("9090")
	if !strings.HasPrefix(link, "http://localhost:9090/login/first?token=") {
		t.Fatalf("link = %q", link)
	}

	u, _ := url.Parse(link)

	r := gin.New()
	g := r.Group("")
	g.Use(protectAdminRoutes)
	g.GET("/login/first", HandleFirstRunLogin)
	g.GET("/admin/wizard", adminPageSetupWizard)
	g.POST("/admin/wizard/password", HandleWizardPassword)

	b := &tfClient{t: t, r: r, cookies: map[string]string{}}

	if loc := b.do(http.MethodGet, "/login/first?token=wrong", "", "", nil).
		Header().
		Get("Location"); !strings.HasPrefix(
		loc,
		"/login?error=",
	) ||
		b.cookies["session_id"] != "" {
		t.Fatalf("wrong token: %s", loc)
	}

	if loc := b.do(http.MethodGet, u.RequestURI(), "", "", nil).
		Header().
		Get("Location"); loc != "/admin/wizard?first=1" ||
		b.cookies["session_id"] == "" {
		t.Fatalf("token login: %s", loc)
	}

	// The link works once.
	b2 := &tfClient{t: t, r: r, cookies: map[string]string{}}
	if loc := b2.do(http.MethodGet, u.RequestURI(), "", "", nil).
		Header().
		Get("Location"); !strings.HasPrefix(
		loc,
		"/login?error=",
	) {
		t.Fatalf("second use: %s", loc)
	}

	key := config.GetSettingsGeneral().WebAPIKey

	if page := b.do(
		http.MethodGet,
		"/admin/wizard?first=1",
		"",
		"",
		nil,
	).Body.String(); !strings.Contains(
		page,
		"Create your admin account",
	) ||
		strings.Contains(page, key) {
		t.Fatal("the wizard doesn't offer the admin account (or shows the key)")
	}

	csrf := map[string]string{"X-CSRF-Token": b.cookies[csrfCookieName]}
	post := func(name, pw, confirm string) *httptest.ResponseRecorder {
		return b.do(http.MethodPost, "/admin/wizard/password", "application/x-www-form-urlencoded",
			url.Values{"username": {name}, "password": {pw}, "confirm": {confirm}}.Encode(), csrf)
	}

	if body := post(
		"boss",
		"Long-Pass-123",
		"other",
	).Body.String(); !strings.Contains(
		body,
		"differ",
	) {
		t.Fatalf("different passwords: %s", body)
	}

	if body := post(
		"Admin",
		"Long-Pass-123",
		"Long-Pass-123",
	).Body.String(); !strings.Contains(
		body,
		"another user name",
	) {
		t.Fatalf("the name admin: %s", body)
	}

	old := b.cookies["session_id"]

	w := post("boss", "Long-Pass-123", "Long-Pass-123")
	if !strings.Contains(w.Body.String(), "Created") ||
		w.Header().Get("HX-Redirect") != "/admin/wizard" ||
		b.cookies["session_id"] == "" ||
		b.cookies["session_id"] == old {
		t.Fatalf("create: %s %v", w.Body, w.Header())
	}

	if _, ok := sessionStore.getSession(old); ok {
		t.Error("the built-in session still works")
	}

	if acc, ok := checkUserPassword("boss", "Long-Pass-123"); !ok || !acc.Admin() {
		t.Error("the admin account doesn't sign in")
	}

	if _, ok := checkUserPassword(DefaultUsername, key); ok {
		t.Error("the built-in login still works")
	}

	// An expired link doesn't work.
	firstRun.token, firstRun.expires = "abc", time.Now().Add(-time.Minute)
	if takeFirstRunToken("abc", time.Now()) {
		t.Error("expired token accepted")
	}
}
