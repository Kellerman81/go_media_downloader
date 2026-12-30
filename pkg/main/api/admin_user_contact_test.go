package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

func TestAdminUserContact(t *testing.T) {
	loadLanguages(testLanguagesDir)

	mails := make(chan url.Values, 8)
	pushes := make(chan map[string]string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			var push map[string]string
			if err := json.NewDecoder(r.Body).Decode(&push); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			pushes <- push
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mails <- r.PostForm
	}))
	t.Cleanup(server.Close)

	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			UserNotifications: config.UserNotifications{
				UserMailNotification: "Mail",
				UserPushNotification: "Push",
			},
			BrandingSettings: config.BrandingSettings{BrandName: "Family Cinema"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Notification: []config.NotificationConfig{
			{
				Name: "Mail", NotificationType: "mailgun", ServerURL: server.URL, Apikey: "test",
				SMTPFromEmail: "media@example.org", SMTPToEmail: "ignored@example.org",
			},
			{
				Name:             "Push",
				NotificationType: "ntfy",
				ServerURL:        server.URL,
				Recipient:        "ignored-topic",
			},
		},
	})
	old, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())
	t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(old) })
	providers.RegisterNotificationProviders()

	if err := database.ExecNErr(`INSERT INTO users (id, username, password_hash, role, email)
		VALUES (1, 'sender', 'x', 'admin', 'sender@example.org'),
		(2, 'anna', 'x', 'user', 'anna@example.org'), (3, 'ben', 'x', 'user', 'ben@example.org'),
		(4, 'carla', 'x', 'user', 'carla@example.org'), (5, 'pending', 'x', 'pending', 'pending@example.org')`); err != nil {
		t.Fatal(err)
	}
	for name, channels := range map[string][]string{
		"anna": {providers.ChannelMail}, "ben": {providers.ChannelPush}, "carla": nil,
	} {
		if err := providers.SetNotifyChannels(&name, providers.EventMessage, channels); err != nil {
			t.Fatal(err)
		}
		if err := database.SetUserSetting(
			&name,
			new(providers.PushTargetSetting),
			new(name+"-topic"),
		); err != nil {
			t.Fatal(err)
		}
	}

	admin := &Session{UserID: "sender", Role: database.RoleAdmin}
	user := &Session{UserID: "anna", Role: database.RoleUser}
	web := url.Values{
		"delivery": {"web"}, "recipient": {"2", "2", "3"},
		"subject": {"Browser message"}, "message": {"Browser content"},
	}
	if w := callAs(user, HandleAdminUserContact, web); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin contact returned %d", w.Code)
	}
	bad := url.Values{
		"delivery":  {"web"},
		"recipient": {"2", "5"},
		"subject":   {"Bad recipients"},
		"message":   {"Invalid"},
	}
	if w := callAs(
		admin,
		HandleAdminUserContact,
		bad,
	); !strings.Contains(
		w.Body.String(),
		"Some selected users are unavailable",
	) {
		t.Fatalf("pending account accepted as recipient: %s", w.Body)
	}
	if got := database.OpenUserNotifications(new("anna")); len(got) != 0 {
		t.Fatalf("invalid requests created messages: %+v", got)
	}

	if w := callAs(
		admin,
		HandleAdminUserContact,
		web,
	); !strings.Contains(
		string(translateOutput(w.Body.Bytes(), "en")),
		"Message sent to 2 users.",
	) {
		t.Fatalf("selected contacts: %s", w.Body)
	}
	names := []string{"anna", "ben"}
	for nameIndex := range names {
		name := names[nameIndex]
		if got := database.OpenUserNotifications(&name); len(got) != 1 ||
			string(
				translateOutput([]byte(got[0].Title), "en"),
			) != "From the admin · Browser message" {
			t.Fatalf("browser notices for %s: %+v", name, got)
		}
	}
	if got := database.OpenUserNotifications(new("carla")); len(got) != 0 {
		t.Fatalf("unselected account received a message: %+v", got)
	}

	all := url.Values{
		"delivery": {"full"}, "all": {"1"},
		"subject": {"Library announcement"}, "message": {"New titles <today>."},
	}
	if w := callAs(
		admin,
		HandleAdminUserContact,
		all,
	); !strings.Contains(
		string(translateOutput(w.Body.Bytes(), "en")),
		"Message sent to 3 users.",
	) {
		t.Fatalf("all contacts: %s", w.Body)
	}
	items := []string{"anna", "ben", "carla"}
	for itemIndex := range items {
		name := items[itemIndex]
		if got := database.OpenUserNotifications(
			&name,
		); len(got) == 0 ||
			got[0].Message != "New titles <today>." ||
			string(
				translateOutput([]byte(got[0].Title), "en"),
			) != "From the admin · Library announcement" {
			t.Fatalf("missing full-delivery browser notice for %s: %+v", name, got)
		}
	}
	values := []string{"sender", "pending"}
	for valueIndex := range values {
		name := values[valueIndex]
		if got := database.OpenUserNotifications(&name); len(got) != 0 {
			t.Fatalf("%s received the broadcast: %+v", name, got)
		}
	}

	w := callAs(user, HandleAccountNotifications, nil)
	var feed struct {
		Items []struct {
			Title     string `json:"title"`
			FromAdmin bool   `json:"from_admin"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &feed); err != nil || len(feed.Items) != 2 ||
		feed.Items[0].Title != "Library announcement" || !feed.Items[0].FromAdmin {
		t.Fatalf("admin notification feed: %s (%v)", w.Body, err)
	}
	if script := string(
		translateOutput([]byte(bellScript), "de"),
	); !strings.Contains(
		script,
		"_tf('Vom Admin · %s', n.title)",
	) {
		t.Fatal("German notification script did not translate the sender label")
	}

	timeout := time.After(5 * time.Second)
	select {
	case mail := <-mails:
		if mail.Get("to") != "anna@example.org" ||
			mail.Get("subject") != "Family Cinema: Library announcement" ||
			mail.Get("text") != "New titles <today>." ||
			!strings.Contains(mail.Get("html"), "New titles &lt;today&gt;.") {
			t.Error("mail did not respect the chosen recipient and styled template")
		}
	case <-timeout:
		t.Fatal("no mail for the account that enabled it")
	}
	select {
	case push := <-pushes:
		if push["topic"] != "ben-topic" || push["title"] != "Library announcement" ||
			push["message"] != "New titles <today>." {
			t.Errorf("unexpected push: %v", push)
		}
	case <-timeout:
		t.Fatal("no push for the account that enabled it")
	}
	select {
	case mail := <-mails:
		t.Errorf("unexpected mail for %q", mail.Get("to"))
	case push := <-pushes:
		t.Errorf("unexpected push for %q", push["topic"])
	case <-time.After(50 * time.Millisecond):
	}
}
