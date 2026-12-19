package api

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

const wantReportNotification = "robin reported Deutsch (Wrong language: English audio) de.mkv in DE/DE List http://example.com/admin/inbox#inbox-reports"

// A report includes the file's group and a link to the Reports page.
func TestAccountEventNotification(t *testing.T) {
	csv := filepath.Join(t.TempDir(), "events.csv")
	sendTestAccountReport(t, config.NotificationConfig{
		Name: "log", NotificationType: "csv", Outputto: csv,
	}, "")

	b, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(
		string(b),
	); !strings.Contains(got, wantReportNotification) ||
		strings.Contains(got, "EN ") {
		t.Errorf("notification %q, want %q", got, wantReportNotification)
	}
}

func TestAccountEventNotificationThroughMock(t *testing.T) {
	mocktest.Run(t, func(mockURL string) {
		title := "Media report " + rand.Text()
		sendTestAccountReport(t, config.NotificationConfig{
			Name:             "log",
			NotificationType: "gotify",
			ServerURL:        "http://gotify.mock",
			Apikey:           "mock",
		}, title)

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()

		// Network notifications are sent by the application's background queue.
		for {
			var messages []struct{ Service, Title, Text string }
			mocktest.GetJSON(t, ctx, mockURL, "/_mock/messages", &messages)
			items := messages
			for itemIndex := range items {
				message := items[itemIndex]
				if message.Title != title {
					continue
				}
				if message.Service != "gotify" || message.Text != wantReportNotification {
					t.Fatalf("unexpected report notification: %+v", message)
				}
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("mockserver did not receive the report notification")
			case <-tick.C:
			}
		}
	})
}

func sendTestAccountReport(t *testing.T, notification config.NotificationConfig, title string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	de, en := mediaGroup("DE"), mediaGroup("EN")
	de[0].Notification = []config.MediaNotificationConfig{
		{
			MapNotification: notification.Name,
			Title:           title,
			Event:           providers.EventReported,
			Message:         "{{.User}} reported {{.Title}} ({{.Reason}}: {{.Note}}) {{.File}} in {{.Configuration}}/{{.List}} {{.URL}}",
		},
	}
	en[0].Notification = []config.MediaNotificationConfig{
		{
			MapNotification: notification.Name,
			Title:           title,
			Event:           providers.EventReported,
			Message:         "EN {{.Title}}",
		},
	}

	useTestConfig(t, config.MainConfig{
		Media:        config.MediaConfig{Movies: append(de, en...)},
		Notification: []config.NotificationConfig{notification},
	})
	if notification.NotificationType != "csv" {
		old, _ := apiexternal_v2.GetGlobalClientManager()
		apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
		t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
		providers.RegisterNotificationProviders()
	}

	items := []string{
		"insert into dbmovies (id, title) values (2, 'Deutsch')",
		"insert into movies (id, dbmovie_id, listname) values (2, 2, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (12, 2, 2, '/media/de.mkv')",
	}
	for itemIndex := range items {
		s := items[itemIndex]
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}

	reporter := &Session{
		UserID:   "robin",
		Role:     database.RoleUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureRequestDelete},
	}
	if w := callAs(
		reporter,
		HandleLibraryReport,
		url.Values{
			"type":   {"movie"},
			"id":     {"12"},
			"reason": {"language"},
			"note":   {"English audio"},
		},
	); w.Code != http.StatusOK {
		t.Fatalf("report: %d %s", w.Code, w.Body)
	}
}
