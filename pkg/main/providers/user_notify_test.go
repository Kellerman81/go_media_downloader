package providers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestRequestMediaArrived: the account that requested a title gets a
// message with a link to it once its media arrived, once.
func TestRequestMediaArrived(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []string{
		"insert into media_requests (username, kind, entry_id, listname, title, status) values ('bea', 'series', 3, 'L', 'Show', 'approved')",
		"insert into media_requests (username, kind, entry_id, listname, title, status) values ('cid', 'series', 3, 'L', 'Show', 'open')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	RequestMediaArrived(new("series"), new(uint(3)))
	RequestMediaArrived(new("series"), new(uint(3)))

	got := database.OpenUserNotifications(new("bea"))
	if len(got) != 1 || got[0].Title != "Now available: Show" ||
		got[0].Link != "/library#series/3" {
		t.Errorf("bea's messages: %+v", got)
	}

	if len(database.OpenUserNotifications(new("cid"))) != 0 {
		t.Error("an open (not approved) request was told")
	}
}

// TestNotifyUserChannels: an account gets an event's messages on the
// channels it chose (unset: all); push goes to its own ntfy topic.
func TestNotifyUserChannels(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	topics := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct{ Topic, Title string }

		json.NewDecoder(r.Body).Decode(&msg)
		topics <- msg.Topic + " " + msg.Title
	}))
	t.Cleanup(srv.Close)

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	oldCM, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())

	t.Cleanup(func() {
		config.Configfile = oldFile
		apiexternal_v2.SetGlobalClientManager(oldCM)
	})

	loadTestConfig(t, config.Configfile, &config.MainConfig{
		Notification: []config.NotificationConfig{
			{Name: "Push", NotificationType: "ntfy", ServerURL: srv.URL, Recipient: "admin-topic"},
		},
	})
	RegisterNotificationProviders()

	config.GetSettingsGeneral().UserPushNotification = "Push"

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('ann', 'x', 'requestinguser')",
	); err != nil {
		t.Fatal(err)
	}

	if got := NotifyChannels("ann", EventRequest); !slices.Equal(got, Channels) {
		t.Errorf("unset: %v, want all", got)
	}

	// Push without a recipient sends nothing; with one, to the account's topic.
	NotifyUser(
		new("ann"),
		EventRequest,
		new("Request approved: A"),
		new("A was approved."),
		new(""),
	)

	if err := database.SetUserSetting(
		new("ann"),
		new(PushTargetSetting),
		new("ann-topic"),
	); err != nil {
		t.Fatal(err)
	}

	NotifyUser(
		new("ann"),
		EventRequest,
		new("Request approved: B"),
		new("B was approved."),
		new(""),
	)

	select {
	case got := <-topics:
		if got != "ann-topic Request approved: B" {
			t.Errorf("push: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push sent")
	}

	// Only the bell: no push.
	if err := SetNotifyChannels(new("ann"), EventReport, []string{ChannelWeb}); err != nil {
		t.Fatal(err)
	}

	NotifyUser(new("ann"), EventReport, new("Report handled: C"), new("C was handled."), new(""))

	// Nothing at all: not even the bell.
	if err := SetNotifyChannels(new("ann"), EventAvailable, nil); err != nil {
		t.Fatal(err)
	}

	if got := NotifyChannels("ann", EventAvailable); got != nil {
		t.Errorf("none: %v", got)
	}

	NotifyUser(new("ann"), EventAvailable, new("Now available: D"), new("D arrived."), new(""))

	select {
	case got := <-topics:
		t.Errorf("pushed although not chosen: %q", got)
	case <-time.After(300 * time.Millisecond):
	}

	var titles []string
	items := database.OpenUserNotifications(new("ann"))
	for itemIndex := range items {
		n := items[itemIndex]
		titles = append(titles, n.Title)
	}

	slices.Sort(titles)

	if want := []string{
		"Report handled: C",
		"Request approved: A",
		"Request approved: B",
	}; !slices.Equal(
		titles,
		want,
	) {
		t.Errorf("bell: %v, want %v", titles, want)
	}

	if err := SendTestPush("my-topic", "Go Media", "test"); err != nil {
		t.Fatal(err)
	}

	if got := <-topics; got != "my-topic Go Media" {
		t.Errorf("test push: %q", got)
	}
}

// TestNotifyUserMailTemplates: an account's mail is the template of its
// event (subject, text and HTML with its fields), sent to its address.
func TestNotifyUserMailTemplates(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	mails := make(chan url.Values, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mails <- r.PostForm
	}))
	t.Cleanup(srv.Close)

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	oldCM, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())

	t.Cleanup(func() {
		config.Configfile = oldFile
		apiexternal_v2.SetGlobalClientManager(oldCM)
	})

	loadTestConfig(t, config.Configfile, &config.MainConfig{
		Notification: []config.NotificationConfig{
			{
				Name:             "Mail",
				NotificationType: "mailgun",
				Apikey:           "k",
				ServerURL:        srv.URL,
				SMTPFromEmail:    "gmd@example.org",
				SMTPToEmail:      "admin@example.org",
			},
		},
	})
	RegisterNotificationProviders()

	g := config.GetSettingsGeneral()
	g.UserMailNotification, g.PublicURL, g.BrandName = "Mail", "https://media.example.org", "Family Cinema"

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('ann', 'x', 'requestinguser')",
	); err != nil {
		t.Fatal(err)
	}

	if err := database.SetUserEmail(new("ann"), new("ann@example.org")); err != nil {
		t.Fatal(err)
	}

	NotifyUserMail(
		new("ann"),
		EventRequest,
		new("Request approved: The Holiday"),
		new("The Holiday was approved."),
		new("/library#movie/3"),
		"request_approved",
		map[string]any{"Item": "The Holiday"},
	)

	select {
	case m := <-mails:
		if m.Get("to") != "ann@example.org" ||
			m.Get("subject") != "Family Cinema: request approved: The Holiday" ||
			!strings.Contains(m.Get("html"), "Request approved") ||
			!strings.Contains(m.Get("html"), `href="https://media.example.org/library#movie/3"`) ||
			!strings.Contains(m.Get("text"), "https://media.example.org/library#movie/3") {
			t.Fatalf("mail: %v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no mail sent")
	}
}

// TestPushFromTemplates: a push is the template's subject (without the
// brand) and text, a changed template changes it too, and the page opens
// on a tap (ntfy click).
func TestPushFromTemplates(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	pushes := make(chan map[string]string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg map[string]string

		_ = json.NewDecoder(r.Body).Decode(&msg)
		pushes <- msg
	}))
	t.Cleanup(srv.Close)

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	oldCM, _ := apiexternal_v2.GetGlobalClientManager()
	apiexternal_v2.SetGlobalClientManager(apiexternal_v2.NewClientManager())

	t.Cleanup(func() {
		config.Configfile = oldFile
		apiexternal_v2.SetGlobalClientManager(oldCM)
	})

	loadTestConfig(t, config.Configfile, &config.MainConfig{
		Notification: []config.NotificationConfig{
			{Name: "Push", NotificationType: "ntfy", ServerURL: srv.URL, Recipient: "admin-topic"},
		},
	})
	RegisterNotificationProviders()

	g := config.GetSettingsGeneral()
	g.UserPushNotification, g.PublicURL = "Push", "https://media.example.org"

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('ann', 'x', 'requestinguser')",
	); err != nil {
		t.Fatal(err)
	}

	if err := database.SetUserSetting(
		new("ann"),
		new(PushTargetSetting),
		new("ann-topic"),
	); err != nil {
		t.Fatal(err)
	}

	next := func() map[string]string {
		select {
		case m := <-pushes:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("no push sent")
		}

		return nil
	}

	NotifyUserMail(
		new("ann"),
		EventAvailable,
		new("Now available: The Holiday"),
		new("The Holiday you requested was downloaded."),
		new("/library#movie/3"),
		"available",
		map[string]any{"Item": "The Holiday"},
	)

	m := next()
	if m["topic"] != "ann-topic" || m["title"] != "now available: The Holiday" ||
		!strings.Contains(m["message"], "was downloaded") ||
		m["click"] != "https://media.example.org/library#movie/3" {
		t.Fatalf("push: %v", m)
	}

	src := `{{define "subject"}}{{if .Push}}🎬 {{end}}{{.Item}} is here{{end}}{{define "text"}}Watch {{.Item}} tonight.{{end}}{{define "content"}}<p>{{.Item}}</p>{{end}}`
	if err := SaveMailTemplate("available", "", src); err != nil {
		t.Fatal(err)
	}

	NotifyUserMail(
		new("ann"),
		EventAvailable,
		new("Now available: Elf"),
		new("Elf arrived."),
		new(""),
		"available",
		map[string]any{"Item": "Elf"},
	)

	if m := next(); m["title"] != "🎬 Elf is here" || m["message"] != "Watch Elf tonight." ||
		m["click"] != "" {
		t.Fatalf("changed template: %v", m)
	}
}

// TestUserLang: the language the account chose, else its browser's from
// its last sign-in, else English.
func TestUserLang(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('ann', 'x', 'user')",
	); err != nil {
		t.Fatal(err)
	}

	if got := userLang("ann"); got != "en" {
		t.Errorf("nothing: %q", got)
	}

	RememberBrowserLang(new("ann"), new("de"))

	if got := userLang("ann"); got != "de" {
		t.Errorf("browser: %q", got)
	}

	if err := database.SetUserSetting(new("ann"), new("lang"), new("auto")); err != nil {
		t.Fatal(err)
	}

	if got := userLang("ann"); got != "de" {
		t.Errorf("auto: %q", got)
	}

	if err := database.SetUserSetting(new("ann"), new("lang"), new("en")); err != nil {
		t.Fatal(err)
	}

	if got := userLang("ann"); got != "en" {
		t.Errorf("chosen: %q", got)
	}

	if got := withLang(
		"ann",
		map[string]any{"User": "ann"},
	); got["Lang"] != "en" ||
		got["User"] != "ann" {
		t.Errorf("fields: %v", got)
	}
}
