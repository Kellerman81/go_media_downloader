package api

import (
	"context"
	"maps"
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
				UserMailNotification:     "UploadMail",
				AdminUploadNotifications: []string{"UploadMail"},
			},
			BrandingSettings: config.BrandingSettings{BrandName: "Family Cinema"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Notification: []config.NotificationConfig{
			{
				Name:             "UploadMail",
				NotificationType: "mailgun",
				ServerURL:        mailServer.URL,
				Apikey:           "test",
				SMTPFromEmail:    "media@example.org",
				SMTPToEmail:      "one@example.org,two@example.org",
			},
		},
	})
	old, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
	t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
	providers.RegisterNotificationProviders()

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, email) values ('operator', 'x', 'admin', 'operator@example.org')",
	); err != nil {
		t.Fatal(err)
	}
	if err := database.SetUserSetting(new("operator"), new("lang"), new("de")); err != nil {
		t.Fatal(err)
	}
	if err := providers.SaveAdminNotificationPreferences(
		"operator",
		map[string]providers.AdminNotificationPreference{
			providers.AdminEventUpload: {
				Channels:  []string{providers.ChannelMail},
				Providers: []string{"UploadMail"},
			},
		},
		nil,
	); err != nil {
		t.Fatal(err)
	}

	const inbox = "https://media.example.org/admin/inbox#inbox-uploads"
	sendUploadNotifications(inbox, "reader", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// The built-in admin gets nothing once an admin account exists; the
	// texts use the language of that account.
	wants := map[string]bool{"one@example.org two@example.org": true, "operator@example.org": true}
	for range len(wants) {
		select {
		case mail := <-mails:
			if !wants[strings.Join(mail["to"], " ")] ||
				mail.Get("subject") != "Family Cinema: reader hat 1 Datei hochgeladen" ||
				!strings.Contains(mail.Get("html"), "Uploads prüfen") ||
				!strings.Contains(mail.Get("html"), `href="`+inbox+`"`) ||
				!strings.Contains(mail.Get("text"), inbox) {
				t.Errorf(
					"upload mail to %v did not contain the expected styled notification",
					mail["to"],
				)
			}
			delete(wants, strings.Join(mail["to"], " "))
		case <-ctx.Done():
			t.Fatalf("no upload notification for %v", wants)
		}
	}
}

func TestAdminMessagePreferences(t *testing.T) {
	var destinations []config.NotificationConfig
	typs := providers.NotificationTypeNames()
	for typIndex := range typs {
		typ := typs[typIndex]
		destinations = append(
			destinations,
			config.NotificationConfig{Name: "test-" + typ, NotificationType: typ},
		)
	}
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")}, Notification: destinations,
	})

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
	if err := database.SetUserSetting(
		new(DefaultUsername),
		new("setting_to_keep"),
		new("saved"),
	); err != nil {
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
	for destinationIndex := range destinations {
		dest := destinations[destinationIndex]
		if !strings.Contains(w.Body.String(), "value=\""+dest.Name+"\"") {
			t.Errorf("%s is missing from admin destinations", dest.Name)
		}
	}
	prefs := providers.AdminNotificationPreferences(DefaultUsername)
	p := prefs[providers.EventReported]
	if !slices.Equal(p.Channels, []string{providers.ChannelWeb}) ||
		!slices.Equal(p.Providers, []string{"test-discord"}) {
		t.Fatalf("stored report preference: %+v", p)
	}
	if p := prefs[providers.AdminEventAccountRequest]; slices.Contains(
		p.Channels,
		providers.ChannelWeb,
	) {
		t.Fatalf("unticked web choice restored default web alerts: %+v", p)
	}
	if got := database.GetUserSetting(
		new(string(DefaultUsername)),
		new(string("setting_to_keep")),
	); got != "saved" {
		t.Fatalf("unrelated setting overwritten: %q", got)
	}

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('viewer', 'x', 'user')",
	); err != nil {
		t.Fatal(err)
	}
	user := &Session{UserID: "viewer", Role: database.RoleUser}
	callAs(user, HandleAccountMessages, v)
	if got := database.GetUserSetting(new("viewer"), new("admin_notifications")); got != "" {
		t.Fatalf("non-admin saved admin destinations: %s", got)
	}
}

func TestAdminMessageDestinationsThroughMock(t *testing.T) {
	mocktest.Run(t, func(mockURL string) {
		useTestConfig(t, config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN")},
			Notification: []config.NotificationConfig{
				{
					Name:             "Phone",
					NotificationType: "gotify",
					ServerURL:        "http://gotify.mock",
					Apikey:           "mock",
				},
				{
					Name:             "Alerts",
					NotificationType: "ntfy",
					ServerURL:        "http://ntfy.mock",
					Recipient:        "admin-topic",
				},
				{
					Name:             "Integration",
					NotificationType: "webhook",
					ServerURL:        "http://webhook.mock/hook",
				},
			},
		})
		old, _ := apiexternal_v2.GetGlobalClientManager()
		apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
		t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
		providers.RegisterNotificationProviders()

		if err := database.ExecNErr(
			"insert into users (username, password_hash, role) values ('operator', 'x', 'admin')",
		); err != nil {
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
		// The same destinations, without the web channel: a saved form
		// holds every event, so nothing is taken over from the built-in admin.
		operatorForm := maps.Clone(form)
		delete(operatorForm, providers.AdminEventAccountRequest)
		callAs(operator, HandleAccountMessages, operatorForm)
		personal := callAs(operator, HandleAccountMessages, url.Values{
			"personal": {"1"}, providers.EventReport: {providers.ChannelWeb},
		})
		if !strings.Contains(personal.Body.String(), `id="accountPersonalMessages"`) ||
			!slices.Contains(
				providers.NotifyChannels("operator", providers.EventReport),
				providers.ChannelWeb,
			) ||
			!slices.Equal(
				providers.AdminNotificationPreferences("operator")[providers.AdminEventAccountRequest].Providers,
				[]string{"Phone"},
			) {
			t.Fatal("saving personal messages changed the admin destinations")
		}

		notifyAdminsOfAccountRequest(map[string]string{
			"name":     "Signup user",
			"username": "applicant",
			"email":    "test@example.com",
			"reason":   "A test.",
		})
		callAs(session, func(c *gin.Context) {
			notifyAccountEvent(
				c,
				providers.EventRequested,
				"/admin/inbox#inbox-requests",
				&accountEvent{User: "reader", Title: "Mock request"},
			)
			notifyAccountEvent(
				c,
				providers.EventReported,
				"/admin/inbox#inbox-reports",
				&accountEvent{User: "reader", Title: "Mock report", Reason: "Wrong language"},
			)
			sendContactNotifications(c, "reader", "other", "Mock inbox message")
		}, nil)
		sendUploadNotifications("http://example.com/admin/inbox#inbox-uploads", "reader", 2)

		// operator takes over the built-in admin's destinations; the built-in
		// admin itself (its login is off) gets no web message.
		if got := database.OpenUserNotifications(new(DefaultUsername)); len(got) != 0 {
			t.Fatalf("built-in admin web messages: %+v", got)
		}
		if got := database.OpenUserNotifications(new("operator")); len(got) != 0 {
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
				items := messages
				for itemIndex := range items {
					message := items[itemIndex]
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
