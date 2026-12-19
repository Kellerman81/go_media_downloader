package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPageLayouts: admin pages render with the account of the session,
// with the sidebar mode script; app mode drops the footer and narrows the
// sidebar to the end-user pages.
func TestPageLayouts(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/admin", nil)
	c.Set("session", &Session{UserID: "chef", Role: database.RoleAdmin})

	admin := renderComponentToString(page(c, "Config", true, false, false))
	if !strings.Contains(admin, "gmd_nav") || !strings.Contains(admin, "<footer") {
		t.Error("admin page without the sidebar mode script or footer")
	}

	// The top bar names the logged-in admin, not the built-in "admin".
	if !strings.Contains(admin, `fa-solid fa-user me-1"></i>chef`) {
		t.Error("admin page top bar doesn't name the account")
	}

	user := &userAccess{
		Name:     "anna",
		Role:     database.RoleUser,
		Features: []string{database.FeatureRequestDelete},
		App:      true,
	}
	app := renderComponentToString(pageAs(user, "Library", false, false, false))

	if strings.Contains(app, "<footer") || !strings.Contains(app, `class="gmd-app"`) ||
		!strings.Contains(
			app,
			"window.gmdCanReport = true",
		) || strings.Contains(app, "/admin/config/") {
		t.Error("app page: footer, class, report flag or admin links wrong")
	}
}
