package api

import (
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestAdminUserEmail(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})
	form := url.Values{
		"username": {"bea"},
		"role":     {database.RoleUser},
		"password": {"Password123!"},
		"email":    {" bea@example.org "},
	}
	save := func() string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			"POST",
			"/admin/users/save",
			strings.NewReader(form.Encode()),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		HandleUserSave(c)
		return w.Body.String()
	}
	checkEmail := func(want string) {
		t.Helper()
		if got := database.GetUserEmail(new("bea")); got != want {
			t.Fatalf("stored email = %q, want %q", got, want)
		}
	}
	if out := save(); !strings.Contains(out, "Account bea added.") {
		t.Fatal("account creation did not succeed")
	}
	checkEmail("bea@example.org")
	name := "bea"
	user, err := database.GetUserByName(&name)
	if err != nil {
		t.Fatal(err)
	}
	out := renderComponentToString(renderUserForm("csrf", user))
	if !strings.Contains(out, `name="email" value="bea@example.org"`) {
		t.Fatal("edit form did not show the stored email")
	}

	form.Set("id", strconv.FormatUint(uint64(user.ID), 10))
	form.Del("password")
	form.Set("email", "bea@corrected.example")
	if out := save(); !strings.Contains(out, "Account bea saved.") {
		t.Fatal("account update did not succeed")
	}
	checkEmail("bea@corrected.example")

	form.Set("email", "Bea <bea@example.org>")
	form.Set("role", database.RoleAdmin)
	if out := save(); !strings.Contains(out, "doesn&#39;t look like an e-mail address") &&
		!strings.Contains(out, "doesn't look like an e-mail address") {
		t.Fatal("invalid address did not show an error")
	}
	checkEmail("bea@corrected.example")
	user, err = database.GetUserByName(&name)
	if err != nil || user.Role != database.RoleUser {
		t.Fatalf("invalid email changed the user: %v", err)
	}

	form.Set("role", database.RoleUser)
	form.Del("email")
	save()
	checkEmail("bea@corrected.example")
	form.Set("email", "")
	save()
	checkEmail("")
}

// TestUserFormRolesEnglish: the admin users form names the roles in
// English, like the rest of the page, whatever the browser's language.
func TestUserFormRolesEnglish(t *testing.T) {
	loadLanguages(testLanguagesDir)

	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	out := string(
		translateOutput([]byte(renderComponentToString(renderUserForm("tok", nil))), "de"),
	)
	if !strings.Contains(out, "User: view and play") ||
		!strings.Contains(out, "Admin: everything") {
		t.Errorf("role labels not English: %s", out)
	}
}

// TestAccountFormPasswordRules: My Account names the password rules below
// the new password and lets the browser check the minimum length.
func TestAccountFormPasswordRules(t *testing.T) {
	loadLanguages(testLanguagesDir)

	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	out := string(
		translateOutput([]byte(renderComponentToString(renderAccountForm("tok", ""))), "en"),
	)
	if !strings.Contains(out, "Requirements: at least 10 characters, 3 of: lowercase") ||
		!strings.Contains(out, `minlength="10"`) || strings.Count(out, `minlength=`) != 2 {
		t.Errorf("account form: %s", out)
	}
}
