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

// TestHandlePhotoAI: admins see how far the AI analysis is; starting it
// without an AI service says so; other accounts get nothing.
func TestHandlePhotoAI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	items := []string{
		"insert into pictures (media_group, location, folder, file_size, file_mtime, ai_state) values " +
			"('family', '/p/a.jpg', '', 1, 1, 1), ('family', '/p/b.jpg', '', 1, 1, 0), ('family', '/p/c.jpg', '', 1, 1, 2)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	call := func(method string, sess *Session) (int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/", nil)
		c.Set("session", sess)
		HandlePhotoAI(c)

		return w.Code, string(translateOutput(w.Body.Bytes(), "en"))
	}

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}

	code, out := call(http.MethodGet, admin)
	if code != http.StatusOK || !strings.Contains(out, "1 of 3 pictures analyzed") ||
		!strings.Contains(out, "1 open") ||
		!strings.Contains(out, "1 failed") ||
		!strings.Contains(out, "width:33%") {
		t.Errorf("status: %d %s", code, out)
	}

	if _, out := call(http.MethodPost, admin); !strings.Contains(out, "No AI service is set") {
		t.Errorf("start without a service: %s", out)
	}

	if code, _ := call(
		http.MethodGet,
		&Session{UserID: "kid", Role: database.RoleUser},
	); code != http.StatusForbidden {
		t.Errorf("non-admin: %d", code)
	}
}
