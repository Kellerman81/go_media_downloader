package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestAdminReset: the built-in login works until an admin account exists;
// the web API key then resets an admin account's password, not another's.
func TestAdminReset(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}}
	cfg.General.WebAPIKey = "the-api-key-0123"
	useTestConfig(t, cfg)

	key := webPassword()
	// Later tests sign in with the default password: no key.
	t.Cleanup(
		func() { config.GetSettingsGeneral().WebAPIKey = ""; loginLimiter.reset("192.0.2.9") },
	)

	if _, ok := checkUserPassword(DefaultUsername, key); !ok {
		t.Fatal("built-in login without an admin account")
	}

	if _, ok := rememberKeyFor(DefaultUsername); !ok {
		t.Fatal("no remember key for the built-in login")
	}

	if err := database.InsertUser(
		&database.User{Username: "anna", Role: database.RoleUser, MediaGroups: "movie_EN"},
		"Anna-Pass-1234",
	); err != nil {
		t.Fatal(err)
	}

	if _, err := createAdminAccount("chief", "Chief-Pass-123", "Chief-Pass-123"); err != nil {
		t.Fatal(err)
	}

	if _, ok := checkUserPassword(DefaultUsername, key); ok {
		t.Error("built-in login with an admin account")
	}

	if _, ok := rememberKeyFor(DefaultUsername); ok {
		t.Error("remember key (app tokens) of the built-in login")
	}

	r := gin.New()
	r.GET("/login/admin-reset", HandleAdminReset)
	r.POST("/login/admin-reset", HandleAdminReset)

	b := &tfClient{t: t, r: r, cookies: map[string]string{}}
	reset := func(key, name string) *httptestResult {
		w := b.form(
			"/login/admin-reset",
			url.Values{
				"key":      {key},
				"username": {name},
				"password": {"New-Chief-456"},
				"confirm":  {"New-Chief-456"},
			},
		)

		return &httptestResult{code: w.Code, loc: w.Header().Get("Location"), body: w.Body.String()}
	}

	if w := b.do(
		http.MethodGet,
		"/login/admin-reset",
		"",
		"",
		nil,
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `name="key"`) {
		t.Fatalf("page: %d", w.Code)
	}

	if res := reset("wrong", "chief"); res.loc != "" || !strings.Contains(res.body, "wrong") {
		t.Errorf("wrong key: %+v", res.loc)
	}

	if res := reset(key, "anna"); res.loc != "" {
		t.Errorf("a non-admin account was reset: %s", res.loc)
	}

	if res := reset(key, "chief"); res.loc != "/login?info=adminreset" {
		t.Fatalf("reset: %d %s", res.code, res.loc)
	}

	if _, ok := checkUserPassword("chief", "New-Chief-456"); !ok {
		t.Error("the new password doesn't sign in")
	}

	if _, ok := checkUserPassword("anna", "New-Chief-456"); ok {
		t.Error("anna's password changed")
	}
}

type httptestResult struct {
	code      int
	loc, body string
}
