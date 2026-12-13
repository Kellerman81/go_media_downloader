package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// TestTemporaryPassword: generated passwords keep the password rules.
func TestTemporaryPassword(t *testing.T) {
	seen := map[string]bool{}

	for range 50 {
		pw := temporaryPassword()
		if err := database.CheckPasswordRules(pw); err != nil || seen[pw] {
			t.Fatalf("%q: %v", pw, err)
		}

		seen[pw] = true
	}
}

// TestLoginWithTemporaryPassword: a pending temporary password logs in
// besides the old one, becomes the password and leads to My Account; an
// expired one doesn't; without a mail notification nothing is sent.
func TestLoginWithTemporaryPassword(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if err := database.InsertUser(
		&database.User{Username: "anna", Role: database.RoleUser, MediaGroups: "movie_EN"},
		"Secret1234",
	); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		resets.Lock()
		resets.m = map[string]pendingReset{}
		resets.Unlock()
	})

	pending := func(pw string, until time.Time) {
		h, _ := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)

		resets.Lock()
		resets.m["anna"] = pendingReset{hash: h, until: until, sent: time.Now()}
		resets.Unlock()
	}

	r := gin.New()
	r.POST("/login", handleLogin)
	r.POST("/login/reset", HandleLoginReset)

	login := func(user, pw string) string {
		req := httptest.NewRequest(http.MethodPost, "/login",
			strings.NewReader(url.Values{"username": {user}, "password": {pw}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "192.0.2.7:1234"

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Header().Get("Location")
	}

	pending("Temp-Pass12345", time.Now().Add(-time.Minute))
	if loc := login("anna", "Temp-Pass12345"); loc != "/login?error=Invalid+credentials" {
		t.Errorf("expired temporary password: %s", loc)
	}

	pending("Temp-Pass12345", time.Now().Add(time.Hour))
	if loc := login("anna", "Secret1234"); loc != "/library" {
		t.Errorf("old password while one is pending: %s", loc)
	}

	if loc := login("Anna", "Temp-Pass12345"); loc != "/account?pwreset=1" {
		t.Errorf("temporary password: %s", loc)
	}

	if _, ok := authenticateUser("anna", "Temp-Pass12345"); !ok {
		t.Error("the temporary password didn't become the password")
	}

	if _, ok := authenticateUser("anna", "Secret1234"); ok {
		t.Error("the old password still works")
	}

	if loc := login("anna", "Temp-Pass12345"); loc != "/library" {
		t.Errorf("used temporary password is still pending: %s", loc)
	}

	// No mail notification: the form answers the same, nothing is pending.
	req := httptest.NewRequest(
		http.MethodPost,
		"/login/reset",
		strings.NewReader("username=anna"),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	resets.Lock()
	_, sent := resets.m["anna"]
	resets.Unlock()

	if w.Header().Get("Location") != "/login?info=reset" || sent {
		t.Errorf("reset without mail: %s %v", w.Header().Get("Location"), sent)
	}
}

func TestResetAvailable(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	if err := config.UpdateCfgEntryAny([]config.NotificationConfig{
		{Name: "Mail", NotificationType: "sendmail"},
	}); err != nil {
		t.Fatal(err)
	}

	g := config.GetSettingsGeneral()
	oldMail, oldReg, oldOff := g.UserMailNotification, g.RegistrationEnabled, g.PasswordResetDisabled

	t.Cleanup(func() {
		g.UserMailNotification, g.RegistrationEnabled, g.PasswordResetDisabled = oldMail, oldReg, oldOff
	})

	g.UserMailNotification, g.RegistrationEnabled = "", true
	if resetAvailable() || registrationAvailable() {
		t.Error("reset or registration offered without a mail notification")
	}

	g.UserMailNotification = "Mail"
	if !resetAvailable() || !registrationAvailable() {
		t.Error("reset or registration not offered with a mail notification")
	}

	// password_reset_disabled hides the reset, not the account requests.
	g.PasswordResetDisabled = true
	if resetAvailable() || !registrationAvailable() {
		t.Error("password_reset_disabled: want no reset but account requests")
	}
}
