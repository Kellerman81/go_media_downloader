package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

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

	out := string(translateOutput([]byte(renderComponentToString(renderAccountForm("tok", ""))), "en"))
	if !strings.Contains(out, "Requirements: at least 10 characters, 3 of: lowercase") ||
		!strings.Contains(out, `minlength="10"`) || strings.Count(out, `minlength=`) != 2 {
		t.Errorf("account form: %s", out)
	}
}
