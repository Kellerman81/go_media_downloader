package providers

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

type adminMailRecorder struct {
	apiexternal_v2.NotificationProvider
	configured []string
	received   map[string]map[string]int
}

func (r adminMailRecorder) SendNotification(
	_ context.Context,
	req apiexternal_v2.NotificationRequest,
) (*apiexternal_v2.NotificationResponse, error) {
	recipients := r.configured
	if to := req.Options["to"]; to != "" {
		recipients = []string{to}
	}
	if r.received[req.Title] == nil {
		r.received[req.Title] = make(map[string]int)
	}
	for recipientIndex := range recipients {
		r.received[req.Title][mailRecipientKey(recipients[recipientIndex])]++
	}
	return apiexternal_v2.SentNotification(apiexternal_v2.NotificationMailgun), nil
}

func TestNotifyAdminsDeduplicatesMailRecipients(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = oldFile })

	destinations := []config.NotificationConfig{
		{Name: "Mail", SMTPToEmail: "Shared@example.org, backup@example.org"},
		{Name: "Other", SMTPToEmail: "backup@example.org, outside@example.org"},
	}
	for destinationIndex := range destinations {
		destinations[destinationIndex].NotificationType = "mailgun"
		destinations[destinationIndex].ServerURL = "https://mail.example.org"
		destinations[destinationIndex].Apikey = "test"
		destinations[destinationIndex].SMTPFromEmail = "gmd@example.org"
	}
	loadTestConfig(t, config.Configfile, &config.MainConfig{Notification: destinations})
	general := config.GetSettingsGeneral()
	general.UserMailNotification = "Mail"
	general.BrandName = "Kellerdome"

	oldCM, _ := apiexternal_v2.GetGlobalClientManager()
	cm := apiexternal_v2.NewClientManager()
	apiexternal_v2.SetGlobalClientManager(cm)
	t.Cleanup(func() { apiexternal_v2.SetGlobalClientManager(oldCM) })

	received := make(map[string]map[string]int)
	for destinationIndex2 := range destinations {
		dest := &destinations[destinationIndex2]
		cm.RegisterNotificationProvider(
			dest.Name,
			adminMailRecorder{configured: emails(dest.SMTPToEmail), received: received},
		)
	}

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, email) values ('operator', 'x', 'admin', 'shared@example.org')",
	); err != nil {
		t.Fatal(err)
	}
	if err := database.SetUserEmail(
		new(database.SystemAdmin),
		new("shared@example.org"),
	); err != nil {
		t.Fatal(err)
	}
	admins := []string{database.SystemAdmin, "operator"}
	for adminIndex := range admins {
		prefs := map[string]AdminNotificationPreference{
			AdminEventIncident: {
				Channels:  []string{ChannelWeb, ChannelMail},
				Providers: []string{"Mail", "Other"},
			},
		}
		if err := SaveAdminNotificationPreferences(admins[adminIndex], prefs, nil); err != nil {
			t.Fatal(err)
		}
	}

	recoveredList := []bool{false, true}
	for recoveredIndex := range recoveredList {
		NotifyAdmins(AdminEventIncident, AdminMessage{
			Title:    "MusicBrainz connection status",
			Message:  "MusicBrainz changed status.",
			MailKind: AdminEventIncident,
			MailFields: map[string]any{
				"Client":    "musicbrainz",
				"Recovered": recoveredList[recoveredIndex],
			},
		})
	}

	drained := make(chan struct{})
	if !enqueueSend(func() { close(drained) }) {
		t.Fatal("notification queue full")
	}
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("notification queue did not drain")
	}

	want := map[string]int{
		"shared@example.org":  1,
		"backup@example.org":  1,
		"outside@example.org": 1,
	}
	subjects := []string{
		"Kellerdome: connection problem: musicbrainz",
		"Kellerdome: connection works again: musicbrainz",
	}
	for subjectIndex := range subjects {
		subject := subjects[subjectIndex]
		if !maps.Equal(received[subject], want) {
			t.Errorf("mail deliveries for %q = %v, want %v", subject, received[subject], want)
		}
	}
	// The built-in admin's login is off once an admin account exists: it
	// gets no browser notifications any more.
	for adminIndex2 := range admins {
		want := 2
		if admins[adminIndex2] == database.SystemAdmin {
			want = 0
		}
		if got := len(database.OpenUserNotifications(&admins[adminIndex2])); got != want {
			t.Errorf("%s has %d browser notifications, want %d", admins[adminIndex2], got, want)
		}
	}
}

func TestAdminRecipientsAndInheritedPreferences(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)

	general := config.GetSettingsGeneral()
	oldContact, oldUpload := general.AdminContactNotifications, general.AdminUploadNotifications
	general.AdminContactNotifications, general.AdminUploadNotifications = []string{
		"ContactMail",
	}, []string{
		"UploadMail",
	}
	t.Cleanup(
		func() { general.AdminContactNotifications, general.AdminUploadNotifications = oldContact, oldUpload },
	)

	if got := AdminRecipients(); len(got) != 1 || got[0] != database.SystemAdmin {
		t.Fatalf("recipients without admin accounts = %v, want the built-in admin", got)
	}

	builtin := map[string]AdminNotificationPreference{
		EventRequested: {Channels: []string{ChannelWeb, ChannelMail}},
	}
	if err := SaveAdminNotificationPreferences(database.SystemAdmin, builtin, nil); err != nil {
		t.Fatal(err)
	}
	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('chief', 'x', 'admin'), ('second', 'x', 'admin'), ('anna', 'x', 'user')",
	); err != nil {
		t.Fatal(err)
	}

	if got := AdminRecipients(); !slices.Equal(got, []string{"chief", "second"}) {
		t.Fatalf("recipients = %v, want chief and second", got)
	}

	prefs := AdminNotificationPreferences("chief")
	if !slices.Equal(prefs[EventRequested].Channels, []string{ChannelWeb, ChannelMail}) {
		t.Errorf("chief requested = %+v, want the built-in admin's channels", prefs[EventRequested])
	}
	if !slices.Equal(prefs[AdminEventContact].Providers, []string{"ContactMail"}) ||
		!slices.Equal(prefs[AdminEventUpload].Providers, []string{"UploadMail"}) {
		t.Errorf(
			"chief contact/upload = %+v / %+v, want the General destinations",
			prefs[AdminEventContact],
			prefs[AdminEventUpload],
		)
	}

	// A saved choice of the account wins, even an empty one.
	own := map[string]AdminNotificationPreference{EventRequested: {}}
	if err := SaveAdminNotificationPreferences("second", own, nil); err != nil {
		t.Fatal(err)
	}
	if got := AdminNotificationPreferences("second")[EventRequested]; len(got.Channels) != 0 {
		t.Errorf("second requested = %+v, want its own empty choice", got)
	}

	title, message, link := "Request", "anna requested X.", "/admin/requests"
	NotifyAdmins(EventRequested, AdminMessage{Title: title, Message: message, Link: link})

	for name, want := range map[string]int{"chief": 1, "second": 0, database.SystemAdmin: 0, "anna": 0} {
		if got := len(database.OpenUserNotifications(new(name))); got != want {
			t.Errorf("%s has %d browser notifications, want %d", name, got, want)
		}
	}
}
