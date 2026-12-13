package providers

import (
	"encoding/json"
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
var AdminEvents = []string{AdminEventAccountRequest, EventRequested, EventReported, AdminEventContact, AdminEventUpload, AdminEventStorage, AdminEventIncident}

// AdminNotificationPreference holds an admin's personal channels and the names
// of configured notification destinations for an event.
type AdminNotificationPreference struct {
	Channels  []string `json:"channels,omitempty"`
	Providers []string `json:"providers,omitempty"`
}

func AdminNotificationPreferences(name string) map[string]AdminNotificationPreference {
	prefs := make(map[string]AdminNotificationPreference, len(AdminEvents))
	_ = json.Unmarshal([]byte(database.GetUserSetting(name, adminNotificationSetting)), &prefs)
	if prefs == nil {
		prefs = make(map[string]AdminNotificationPreference, len(AdminEvents))
	}

	// Until the admin saves a choice, retain the account-request channels and
	// the built-in admin's contact and upload destinations from General.
	g := config.GetSettingsGeneral()
	for _, event := range AdminEvents {
		if _, saved := prefs[event]; saved {
			continue
		}
		switch {
		case event == AdminEventAccountRequest:
			prefs[event] = AdminNotificationPreference{Channels: NotifyChannels(name, EventMessage)}
		case strings.EqualFold(name, database.SystemAdmin) && event == AdminEventContact:
			prefs[event] = AdminNotificationPreference{Providers: g.AdminContactNotifications}
		case strings.EqualFold(name, database.SystemAdmin) && event == AdminEventUpload:
			prefs[event] = AdminNotificationPreference{Providers: g.AdminUploadNotifications}
		case event == AdminEventStorage || event == AdminEventIncident:
			prefs[event] = AdminNotificationPreference{Channels: []string{ChannelWeb}}
		}
	}
	return prefs
}

func SaveAdminNotificationPreferences(name string, prefs map[string]AdminNotificationPreference, pushTarget *string) error {
	settings, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	values := map[string]string{adminNotificationSetting: string(settings)}
	if pushTarget != nil {
		values[PushTargetSetting] = *pushTarget
	}
	return database.SetUserSettings(name, values)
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
// A configured destination shared by multiple admins receives one copy.
func NotifyAdmins(event string, msg AdminMessage) {
	admins := []string{database.SystemAdmin}
	for _, user := range database.GetUsers() {
		if user.Role == database.RoleAdmin && !strings.EqualFold(user.Username, database.SystemAdmin) {
			admins = append(admins, user.Username)
		}
	}

	kind := msg.MailKind
	if kind == "" {
		kind = "notification"
	}
	abs := msg.URL
	if abs == "" {
		if base := PublicURL(); base != "" && strings.HasPrefix(msg.Link, "/") {
			abs = base + msg.Link
		}
	}
	body := msg.Message
	if abs != "" {
		body += "\n\n" + abs
	}

	sent := make(map[string]bool)
	for _, name := range admins {
		pref := AdminNotificationPreferences(name)[event]
		if len(pref.Channels) > 0 {
			notifyUserOnChannels(name, pref.Channels, msg.Title, msg.Message, msg.Link, abs, kind, msg.MailFields)
		}
		for _, dest := range pref.Providers {
			if sent[dest] {
				continue
			}
			sent[dest] = true
			cfg := config.GetSettingsNotification(dest)
			if !IsAdminNotificationDestination(cfg) {
				continue
			}
			if cfg.NotificationType == "csv" {
				scanner.AppendCsv(cfg.Outputto, msg.Title+": "+strings.ReplaceAll(body, "\n", " "))
				continue
			}
			if !enqueueSend(func() {
				if err := sendAdminDestination(cfg, name, msg, body, abs); err != nil {
					logger.Logtype("warn", 0).Err(err).Str("notification", dest).Str("event", event).Msg("Admin notification not sent")
				}
			}) {
				logger.Logtype("warn", 0).Str("notification", dest).Str("event", event).Msg("Notification queue full - notification dropped")
			}
		}
	}
}

func sendAdminDestination(cfg *config.NotificationConfig, username string, msg AdminMessage, body, abs string) error {
	if msg.MailKind == "" || !mailTypes[cfg.NotificationType] {
		return SendNotification(cfg, body, msg.Title)
	}

	if err := CheckNotificationFields(cfg); err != nil {
		return err
	}
	fields := notificationTemplateFields(username, msg.Title, msg.Message, abs, msg.MailFields)
	mail, err := buildMail(cfg, msg.MailKind, fields)
	if err != nil {
		return err
	}
	return sendRenderedMail(cfg, mail, nil)
}
