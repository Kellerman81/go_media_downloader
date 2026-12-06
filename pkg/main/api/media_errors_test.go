package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestMediaErrorReport: a page's report lands in the area's media log with
// the file's path; unknown areas are dropped; reports per hour are capped.
func TestMediaErrorReport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	t.Chdir(t.TempDir())

	if err := os.Mkdir("logs", 0o755); err != nil {
		t.Fatal(err)
	}

	report := func(form url.Values) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asUser(c, database.RoleUser, "movie_EN")
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Request.Header.Set("User-Agent", "TestBrowser/1")
		HandleMediaErrorReport(c)

		if c.Writer.Status() != http.StatusNoContent {
			t.Fatalf("status %d", c.Writer.Status())
		}
	}

	report(
		url.Values{
			"area":    {"player"},
			"kind":    {"movie"},
			"id":      {"11"},
			"message": {"media error 3 decode"},
		},
	)
	report(url.Values{"area": {"nonsense"}, "kind": {"movie"}, "id": {"11"}, "message": {"x"}})

	b, _ := os.ReadFile("logs/media_player.log")
	if s := string(
		b,
	); !strings.Contains(s, `"file":"/en.mkv"`) || !strings.Contains(s, "media error 3 decode") ||
		!strings.Contains(s, "TestBrowser/1") ||
		strings.Count(s, "\n") != 1 {
		t.Errorf("player log: %s", s)
	}

	if _, err := os.Stat("logs/media_nonsense.log"); err == nil {
		t.Error("unknown area logged")
	}

	now := time.Now()
	for range mediaReportsPerHour {
		mediaReportAllowed("flood", now)
	}

	if mediaReportAllowed("flood", now) || !mediaReportAllowed("flood", now.Add(61*time.Minute)) {
		t.Error("reports per hour")
	}
}
