package providers

import (
	"encoding/json"
	"errors"
	"net/mail"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
)

const (
	AdminEventAccountRequest = "account_request"
	AdminEventContact        = "admin_contact"
	AdminEventUpload         = "admin_upload"
	AdminEventStorage        = "storage_alert"
	AdminEventIncident       = "incident"
	adminNotificationSetting = "admin_notifications"
)

// AdminEvents are the incoming messages administrators can subscribe to.
var AdminEvents = []string{
	AdminEventAccountRequest,
	EventRequested,
	EventReported,
	AdminEventContact,
	AdminEventUpload,
	AdminEventStorage,
	AdminEventIncident,
}

// AdminNotificationPreference holds an admin's personal channels and the names
// of configured notification destinations for an event.
type AdminNotificationPreference struct {
	Channels  []string `json:"channels,omitempty"`
	Providers []string `json:"providers,omitempty"`
}

func AdminNotificationPreferences(name string) map[string]AdminNotificationPreference {
	prefs := savedAdminNotificationPreferences(name)

	// An admin account takes over what the built-in admin saved: that
	// login stops once such an account exists.
	var builtin map[string]AdminNotificationPreference

	if !strings.EqualFold(name, database.SystemAdmin) {
		builtin = savedAdminNotificationPreferences(database.SystemAdmin)
	}

	// Until the admin saves a choice, retain the account-request channels and
	// the contact and upload destinations from General.
	g := config.GetSettingsGeneral()
	for adminEventIndex := range AdminEvents {
		event := AdminEvents[adminEventIndex]
		if _, saved := prefs[event]; saved {
			continue
		}

		if pref, saved := builtin[event]; saved {
			prefs[event] = pref

			continue
		}

		switch event {
		case AdminEventAccountRequest:
			prefs[event] = AdminNotificationPreference{Channels: NotifyChannels(name, EventMessage)}
		case AdminEventContact:
			prefs[event] = AdminNotificationPreference{Providers: g.AdminContactNotifications}
		case AdminEventUpload:
			prefs[event] = AdminNotificationPreference{Providers: g.AdminUploadNotifications}
		case AdminEventStorage, AdminEventIncident:
			prefs[event] = AdminNotificationPreference{Channels: []string{ChannelWeb}}
		}
	}

	return prefs
}

func savedAdminNotificationPreferences(name string) map[string]AdminNotificationPreference {
	prefs := make(map[string]AdminNotificationPreference, len(AdminEvents))

	_ = json.Unmarshal(
		[]byte(database.GetUserSetting(new(name), new(string(adminNotificationSetting)))),
		&prefs,
	)

	if prefs == nil {
		prefs = make(map[string]AdminNotificationPreference, len(AdminEvents))
	}

	return prefs
}

// AdminRecipients are the accounts with the admin role, or the built-in
// admin while none exists (its login is off from then on).
func AdminRecipients() []string {
	var admins []string

	users := database.GetUsers()
	for userIndex := range users {
		user := &users[userIndex]
		if user.Role == database.RoleAdmin &&
			!strings.EqualFold(user.Username, database.SystemAdmin) {
			admins = append(admins, user.Username)
		}
	}

	if len(admins) == 0 {
		return []string{database.SystemAdmin}
	}

	return admins
}

func SaveAdminNotificationPreferences(
	name string,
	prefs map[string]AdminNotificationPreference,
	pushTarget *string,
) error {
	settings, err := json.Marshal(prefs)
	if err != nil {
		return err
	}

	values := map[string]string{adminNotificationSetting: string(settings)}
	if pushTarget != nil {
		values[PushTargetSetting] = *pushTarget
	}

	return database.SetUserSettings(new(name), values)
}

func IsAdminNotificationDestination(cfg *config.NotificationConfig) bool {
	return cfg != nil && (cfg.NotificationType == "csv" || IsSentNotification(cfg.NotificationType))
}

// AdminMessage describes an Inbox item. Link is its relative path in the
// web interface. URL may supply its absolute address for external delivery.
type AdminMessage struct {
	Title, Message, Link, URL, MailKind string
	MailFields                          map[string]any
}

// NotifyAdmins announces an Inbox item to the administrators who subscribed.
// Shared destinations and email addresses receive one copy per event.
func NotifyAdmins(event string, msg AdminMessage) {
	admins := AdminRecipients()

	kind := msg.MailKind
	if kind == "" {
		kind = "notification"
	}

	abs := msg.URL
	if abs == "" {
		if base := PublicURL(); base != "" && strings.HasPrefix(msg.Link, "/") {
			abs = logger.JoinStrings(base, msg.Link)
		}
	}

	body := msg.Message
	if abs != "" {
		body = logger.JoinStrings(body, "\n\n", abs)
	}

	// Copies: &msg.Title would move the whole message to the heap.
	title, message, link := msg.Title, msg.Message, msg.Link

	sent := make(map[string]bool)
	// Only the notification worker reads and writes this map.
	sentMail := make(map[string]bool)
	for adminIndex := range admins {
		name := admins[adminIndex]
		pref := AdminNotificationPreferences(name)[event]

		if len(pref.Channels) > 0 {
			notifyUserOnChannels(
				&name,
				pref.Channels,
				&title,
				&message,
				&link,
				abs,
				kind,
				msg.MailFields,
				sentMail,
			)
		}

		for providerIndex := range pref.Providers {
			dest := pref.Providers[providerIndex]
			if sent[dest] {
				continue
			}

			sent[dest] = true

			cfg := config.GetSettingsNotification(dest)

			if !IsAdminNotificationDestination(cfg) {
				continue
			}

			if cfg.NotificationType == "csv" {
				scanner.AppendCsv(
					cfg.Outputto,
					logger.JoinStrings(msg.Title, ": ", strings.ReplaceAll(body, "\n", " ")),
				)

				continue
			}

			if !enqueueSend(func() {
				if err := sendAdminDestination(cfg, name, msg, body, abs, sentMail); err != nil {
					logger.Logtype("warn", 0).
						Err(err).
						Str("notification", dest).
						Str("event", event).
						Msg("Admin notification not sent")
				}
			}) {
				logger.Logtype("warn", 0).
					Str("notification", dest).
					Str("event", event).
					Msg("Notification queue full - notification dropped")
			}
		}
	}
}

func mailRecipientKey(address string) string {
	if parsed, err := mail.ParseAddress(address); err == nil {
		address = parsed.Address
	}

	return strings.ToLower(strings.TrimSpace(address))
}

func sendAdminDestination(
	cfg *config.NotificationConfig,
	username string,
	msg AdminMessage,
	body, abs string,
	sentMail map[string]bool,
) error {
	if !mailTypes[cfg.NotificationType] {
		return SendNotification(cfg, body, msg.Title)
	}

	configured := emails(cfg.SMTPToEmail)
	recipients := make(map[string]string, len(configured))

	var keys []string

	for configuredIndex := range configured {
		address := configured[configuredIndex]
		key := mailRecipientKey(address)

		if !sentMail[key] && recipients[key] == "" {
			keys = append(keys, key)
			recipients[key] = address
		}
	}

	if len(configured) > 0 && len(keys) == 0 {
		return nil
	}

	send := func(options map[string]string) error {
		return sendNotification(cfg, body, msg.Title, options)
	}

	if msg.MailKind != "" {
		if err := CheckNotificationFields(cfg); err != nil {
			return err
		}

		fields := notificationTemplateFields(username, msg.Title, msg.Message, abs, msg.MailFields)

		rendered, err := buildMail(cfg, msg.MailKind, fields)
		if err != nil {
			return err
		}

		send = func(options map[string]string) error {
			return sendRenderedMail(cfg, rendered, options)
		}
	}

	if len(keys) == len(configured) {
		if err := send(nil); err != nil {
			return err
		}

		for keyIndex := range keys {
			sentMail[keys[keyIndex]] = true
		}

		return nil
	}

	var errs []error

	for keyIndex2 := range keys {
		key := keys[keyIndex2]
		if err := send(map[string]string{"to": recipients[key]}); err != nil {
			errs = append(errs, err)
		} else {
			sentMail[key] = true
		}
	}

	return errors.Join(errs...)
}
