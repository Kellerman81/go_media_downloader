package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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

func TestUploadNotificationMailTemplate(t *testing.T) {
	mails := make(chan url.Values, 4)
	mailServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mails <- r.PostForm
	}))
	t.Cleanup(mailServer.Close)

	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			UserNotifications: config.UserNotifications{
				UserMailNotification: "UploadMail", AdminUploadNotifications: []string{"UploadMail"},
			},
			BrandingSettings: config.BrandingSettings{BrandName: "Family Cinema"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Notification: []config.NotificationConfig{{
			Name: "UploadMail", NotificationType: "mailgun", ServerURL: mailServer.URL, Apikey: "test",
			SMTPFromEmail: "media@example.org", SMTPToEmail: "one@example.org,two@example.org",
		}},
	})
	old, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
	t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
	providers.RegisterNotificationProviders()

	if err := database.ExecNErr("insert into users (username, password_hash, role, email) values ('operator', 'x', 'admin', 'operator@example.org')"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetUserSetting("operator", "lang", "de"); err != nil {
		t.Fatal(err)
	}
	if err := providers.SaveAdminNotificationPreferences("operator", map[string]providers.AdminNotificationPreference{
		providers.AdminEventUpload: {Channels: []string{providers.ChannelMail}, Providers: []string{"UploadMail"}},
	}, nil); err != nil {
		t.Fatal(err)
	}

	const inbox = "https://media.example.org/admin/inbox#inbox-uploads"
	sendUploadNotifications(inbox, "reader", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, want := range []struct {
		to              []string
		subject, button string
	}{
		{[]string{"one@example.org", "two@example.org"}, "Family Cinema: reader uploaded 1 file", "Review uploads"},
		{[]string{"operator@example.org"}, "Family Cinema: reader hat 1 Datei hochgeladen", "Uploads prüfen"},
	} {
		select {
		case mail := <-mails:
			if !slices.Equal(mail["to"], want.to) || mail.Get("subject") != want.subject ||
				!strings.Contains(mail.Get("html"), want.button) ||
				!strings.Contains(mail.Get("html"), `href="`+inbox+`"`) ||
				!strings.Contains(mail.Get("text"), inbox) {
				t.Errorf("upload mail to %v did not contain the expected styled notification", mail["to"])
			}
		case <-ctx.Done():
			t.Fatalf("no upload notification for %v", want.to)
		}
	}
}

func TestAdminMessagePreferences(t *testing.T) {
	var destinations []config.NotificationConfig
	for _, typ := range providers.NotificationTypeNames() {
		destinations = append(destinations, config.NotificationConfig{Name: "test-" + typ, NotificationType: typ})
	}
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")}, Notification: destinations,
	})

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
	if err := database.SetUserSetting(DefaultUsername, "setting_to_keep", "saved"); err != nil {
		t.Fatal(err)
	}
	v := url.Values{
		providers.EventReported:               {providers.ChannelWeb, "bogus"},
		"provider_" + providers.EventReported: {"test-discord", "test-discord", "test-missing"},
	}
	w := callAs(admin, HandleAccountMessages, v)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Saved.") {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	for _, dest := range destinations {
		if !strings.Contains(w.Body.String(), "value=\""+dest.Name+"\"") {
			t.Errorf("%s is missing from admin destinations", dest.Name)
		}
	}
	prefs := providers.AdminNotificationPreferences(DefaultUsername)
	p := prefs[providers.EventReported]
	if !slices.Equal(p.Channels, []string{providers.ChannelWeb}) || !slices.Equal(p.Providers, []string{"test-discord"}) {
		t.Fatalf("stored report preference: %+v", p)
	}
	if p := prefs[providers.AdminEventAccountRequest]; slices.Contains(p.Channels, providers.ChannelWeb) {
		t.Fatalf("unticked web choice restored default web alerts: %+v", p)
	}
	if got := database.GetUserSetting(DefaultUsername, "setting_to_keep"); got != "saved" {
		t.Fatalf("unrelated setting overwritten: %q", got)
	}

	if err := database.ExecNErr("insert into users (username, password_hash, role) values ('viewer', 'x', 'user')"); err != nil {
		t.Fatal(err)
	}
	user := &Session{UserID: "viewer", Role: database.RoleUser}
	callAs(user, HandleAccountMessages, v)
	if p := providers.AdminNotificationPreferences("viewer")[providers.EventReported]; len(p.Providers) != 0 {
		t.Fatalf("non-admin selected an admin destination: %+v", p)
	}
}

func TestAdminMessageDestinationsThroughMock(t *testing.T) {
	mocktest.Run(t, func(mockURL string) {
		useTestConfig(t, config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN")},
			Notification: []config.NotificationConfig{
				{Name: "Phone", NotificationType: "gotify", ServerURL: "http://gotify.mock", Apikey: "mock"},
				{Name: "Alerts", NotificationType: "ntfy", ServerURL: "http://ntfy.mock", Recipient: "admin-topic"},
				{Name: "Integration", NotificationType: "webhook", ServerURL: "http://webhook.mock/hook"},
			},
		})
		old, _ := apiexternal_v2.GetGlobalClientManager()
		apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
		t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
		providers.RegisterNotificationProviders()

		if err := database.ExecNErr("insert into users (username, password_hash, role) values ('operator', 'x', 'admin')"); err != nil {
			t.Fatal(err)
		}
		session := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
		form := url.Values{
			providers.AdminEventAccountRequest:               {providers.ChannelWeb},
			"provider_" + providers.AdminEventAccountRequest: {"Phone"},
			"provider_" + providers.EventRequested:           {"Alerts"},
			"provider_" + providers.EventReported:            {"Integration"},
			"provider_" + providers.AdminEventContact:        {"Phone"},
			"provider_" + providers.AdminEventUpload:         {"Alerts"},
		}
		if w := callAs(session, HandleAccountMessages, form); w.Code != http.StatusOK ||
			!strings.Contains(w.Body.String(), "Saved.") {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
		operator := &Session{UserID: "operator", Role: database.RoleAdmin}
		callAs(operator, HandleAccountMessages, url.Values{"provider_" + providers.AdminEventAccountRequest: {"Phone"}})
		personal := callAs(operator, HandleAccountMessages, url.Values{
			"personal": {"1"}, providers.EventReport: {providers.ChannelWeb},
		})
		if !strings.Contains(personal.Body.String(), `id="accountPersonalMessages"`) ||
			!slices.Contains(providers.NotifyChannels("operator", providers.EventReport), providers.ChannelWeb) ||
			!slices.Equal(providers.AdminNotificationPreferences("operator")[providers.AdminEventAccountRequest].Providers, []string{"Phone"}) {
			t.Fatal("saving personal messages changed the admin destinations")
		}

		notifyAdminsOfAccountRequest(map[string]string{
			"name": "Signup user", "username": "applicant", "email": "test@example.com", "reason": "A test.",
		})
		callAs(session, func(c *gin.Context) {
			notifyAccountEvent(c, providers.EventRequested, "/admin/inbox#inbox-requests", &accountEvent{User: "reader", Title: "Mock request"})
			notifyAccountEvent(c, providers.EventReported, "/admin/inbox#inbox-reports", &accountEvent{User: "reader", Title: "Mock report", Reason: "Wrong language"})
			sendContactNotifications(c, "reader", "other", "Mock inbox message")
		}, nil)
		sendUploadNotifications("http://example.com/admin/inbox#inbox-uploads", "reader", 2)

		if got := database.OpenUserNotifications(DefaultUsername); len(got) != 1 || got[0].Link != "/admin/inbox#inbox-accounts" {
			t.Fatalf("admin web messages: %+v", got)
		}
		if got := database.OpenUserNotifications("operator"); len(got) != 0 {
			t.Fatalf("unselected web alert was created: %+v", got)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		want := map[string]string{
			"Account request": "gotify", "New media request": "ntfy", "New file report": "webhook",
			"Message from reader: Something else": "gotify", "reader uploaded 2 files": "ntfy",
		}
		for {
			var messages []struct{ Title, Text, Service string }
			mocktest.GetJSON(t, ctx, mockURL, "/_mock/messages", &messages)
			if len(messages) >= len(want) {
				if len(messages) != len(want) {
					t.Fatalf("unexpected or duplicate delivery: %+v", messages)
				}
				for _, message := range messages {
					if want[message.Title] != message.Service {
						t.Errorf("unexpected delivery: %+v", message)
					}
					delete(want, message.Title)
				}
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("missing admin notifications: %+v", messages)
			case <-tick.C:
			}
		}
	})
}
