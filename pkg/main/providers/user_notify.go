package providers

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Messages to accounts: shown in the web interface until dismissed, and
// mailed to accounts with an address through the [[notification]] named
// in user_mail_notification.

// portalURL is the address the web interface was last reached at, for the
// links in mails sent by background jobs.
var portalURL atomic.Value

// SetPortalURL remembers the web interface's address (scheme://host).
func SetPortalURL(u string) {
	if old, _ := portalURL.Load().(string); old != u {
		portalURL.Store(u)
	}
}

// mailTypes are the notification types that send e-mail.
var mailTypes = map[string]bool{"sendmail": true, "mailgun": true, "sendgrid": true}

// pushTypes are the notification types an account can be pushed through,
// with the option that names the account's recipient.
var pushTypes = map[string]string{"ntfy": "topic", "pushover": "user_key", "telegram": "chat_id"}

// The events an account chooses the channels of in My Account.
const (
	EventRequest   = "request"   // its request approved or declined
	EventAvailable = "available" // a title it requested downloaded
	EventReport    = "report"    // a file it reported reviewed or handled
	EventMessage   = "message"   // a message or reply from an admin
)

// Events are the events in the order My Account lists them.
var Events = []string{EventRequest, EventAvailable, EventReport, EventMessage}

// The channels of a message.
const (
	ChannelWeb  = "web"  // the bell in the web interface
	ChannelMail = "mail" // to the account's e-mail address
	ChannelPush = "push" // to the account's push recipient
)

// Channels are the channels in the order My Account lists them.
var Channels = []string{ChannelWeb, ChannelMail, ChannelPush}

// The account settings of the messages: notify_<event> holds the chosen
// channels comma-separated ("none": none; unset: all), push_target the
// account's push recipient.
const (
	notifySettingPrefix = "notify_"
	notifyNone          = "none"
	PushTargetSetting   = "push_target"
)

// NotifyChannels are the channels an account gets an event's messages on.
func NotifyChannels(username, event string) []string {
	switch v := database.GetUserSetting(new(username), new(logger.JoinStrings(notifySettingPrefix, event))); v {
	case "":
		return Channels
	case notifyNone:
		return nil
	default:
		return strings.Split(v, ",")
	}
}

// SetNotifyChannels stores the channels of an event for an account.
func SetNotifyChannels(username *string, event string, channels []string) error {
	v := logger.JoinStringsSep(channels, ",")
	if v == "" {
		v = notifyNone
	}

	return database.SetUserSetting(
		username,
		new(logger.JoinStrings(notifySettingPrefix, event)),
		&v,
	)
}

// PushNotification is the [[notification]] that pushes to accounts and the
// option naming the recipient; nil when none is configured or its type
// can't be sent to an account's own recipient.
func PushNotification() (*config.NotificationConfig, string) {
	cfg := config.GetSettingsNotification(config.GetSettingsGeneral().UserPushNotification)
	if cfg == nil || pushTypes[cfg.NotificationType] == "" {
		return nil, ""
	}

	return cfg, pushTypes[cfg.NotificationType]
}

// MailNotification is the [[notification]] that mails accounts (nil: none).
func MailNotification() *config.NotificationConfig {
	cfg := config.GetSettingsNotification(config.GetSettingsGeneral().UserMailNotification)
	if cfg == nil || !mailTypes[cfg.NotificationType] {
		return nil
	}

	return cfg
}

// NotifyUser tells an account something on the channels it chose for the
// event: a message in the web interface, a mail (with an address and a mail
// notification configured) and a push (with a recipient and a push
// notification configured). link is a page of the web interface
// ("/admin/..."). The mail is the generic "notification" template.
func NotifyUser(username *string, event string, title, message, link *string) {
	NotifyUserMail(username, event, title, message, link, "notification", nil)
}

// NotifyUserMail is NotifyUser whose mail is the template of a kind
// (MailKinds) with its own fields; every mail also has .Title, .Message,
// .Link (absolute) and .Lang (the account's language).
func NotifyUserMail(
	username *string,
	event string,
	title, message, link *string,
	mailKind string,
	fields map[string]any,
) {
	if *username == "" {
		return
	}

	notifyUserOnChannels(
		username,
		NotifyChannels(*username, event),
		title,
		message,
		link,
		"",
		mailKind,
		fields,
		nil,
	)
}

// NotifyUsersFromAdmin saves the browser title with its sender label.
// Full delivery also uses each account's saved mail and push choices.
func NotifyUsersFromAdmin(
	recipients []string,
	browserTitle, subject, message *string,
	full bool,
) error {
	if err := database.AddUserNotifications(recipients, browserTitle, message); err != nil {
		return err
	}

	if full {
		for recipientIndex := range recipients {
			username := recipients[recipientIndex]
			channels := NotifyChannels(username, EventMessage)
			extra := make([]string, 0, 2)

			ches := []string{ChannelMail, ChannelPush}
			for chIndex := range ches {
				ch := ches[chIndex]
				if slices.Contains(channels, ch) {
					extra = append(extra, ch)
				}
			}

			if len(extra) > 0 {
				notifyUserOnChannels(
					&username,
					extra,
					subject,
					message,
					new(""),
					"",
					"notification",
					nil,
					nil,
				)
			}
		}
	}

	return nil
}

func notifyUserOnChannels(
	username *string,
	channels []string,
	title, message, link *string,
	abs, mailKind string,
	fields map[string]any,
	sentMail map[string]bool,
) {
	if slices.Contains(channels, ChannelWeb) {
		if err := database.AddUserNotification(username, title, message, link); err != nil {
			logger.Logtype("error", 1).
				Err(err).
				Str("user", *username).
				Msg("User notification not saved")
		}
	}

	if abs == "" {
		if base := PublicURL(); base != "" && strings.HasPrefix(*link, "/") {
			abs = logger.JoinStrings(base, *link)
		}
	}

	body := *message
	if abs != "" {
		body = logger.JoinStrings(body, "\n\n", abs)
	}

	user := *username
	all := notificationTemplateFields(user, *title, *message, abs, fields)

	if cfg := MailNotification(); cfg != nil && slices.Contains(channels, ChannelMail) {
		if email := database.GetUserEmail(username); email != "" {
			m, err := buildMail(cfg, mailKind, all)
			if err != nil {
				logger.Logtype("warn", 0).Err(err).Str("user", user).Msg("User mail not made")
			} else {
				enqueueSend(func() {
					key := email
					if sentMail != nil {
						key = mailRecipientKey(email)
						if sentMail[key] {
							return
						}
					}

					if err := sendMail(cfg, email, m); err != nil {
						logger.Logtype("warn", 0).
							Err(err).
							Str("user", user).
							Msg("User mail not sent")
					} else if sentMail != nil {
						sentMail[key] = true
					}
				})
			}
		}
	}

	if !slices.Contains(channels, ChannelPush) {
		return
	}

	target := database.GetUserSetting(&user, new(string(PushTargetSetting)))
	if target == "" {
		return
	}

	// The push is the template's subject and text (the mail's text
	// part), else the message as it is.
	ptitle, ptext := *title, body
	if t, x, err := PushText(mailKind, all); err == nil && x != "" {
		ptitle, ptext = t, x
	}

	enqueueSend(func() {
		if err := sendPush(
			target,
			ptitle,
			ptext,
			abs,
		); err != nil &&
			!errors.Is(err, errNotificationNotRegistered) {
			logger.Logtype("warn", 0).
				Err(err).
				Str("user", user).
				Msg("User push not sent")
		}
	})
}

func notificationTemplateFields(
	username, title, message, link string,
	fields map[string]any,
) map[string]any {
	all := map[string]any{
		"Title":   title,
		"Message": message,
		"Link":    link,
		"Lang":    userLang(username),
	}
	maps.Copy(all, fields)

	return all
}

// sendPush pushes a message to a recipient through the push notification;
// link opens on a tap (Pushover, ntfy), Telegram has it in the text.
func sendPush(target, title, text, link string) error {
	cfg, option := PushNotification()
	if cfg == nil {
		return errNotificationNotRegistered
	}

	options := map[string]string{option: target}
	if link != "" {
		options["url"], options["url_title"], options["click"] = link, "Open", link
	}

	return sendNotificationTo(cfg, options, text, title)
}

// LangSeenSetting is the account setting with the language of its browser
// when it last used the web interface (its mails' language while it keeps
// "lang" on "auto").
const LangSeenSetting = "lang_seen"

// userLang is an account's language for its mails and push messages: the
// one it chose, else its browser's, else English.
func userLang(username string) string {
	if l := database.GetUserSetting(new(username), new(string("lang"))); l != "" && l != "auto" {
		return l
	}

	if l := database.GetUserSetting(new(username), new(string(LangSeenSetting))); l != "" {
		return l
	}

	return "en"
}

// langSeen remembers which language was stored last per account, so a
// page request writes only when the browser's language changes.
var langSeen sync.Map

// RememberBrowserLang stores the language of an account's browser (see
// LangSeenSetting).
func RememberBrowserLang(username *string, lang *string) {
	if *username == "" || *lang == "" || database.Getdb(false) == nil {
		return
	}

	key := strings.ToLower(*username)
	if old, ok := langSeen.Load(key); ok && old == *lang {
		return
	}

	if database.GetUserSetting(username, new(string(LangSeenSetting))) != *lang {
		if err := database.SetUserSetting(username, new(LangSeenSetting), lang); err != nil {
			return
		}
	}

	langSeen.Store(key, *lang)
}

// withLang adds the account's language to mail fields (.Lang).
func withLang(username string, fields map[string]any) map[string]any {
	out := map[string]any{"Lang": userLang(username)}
	maps.Copy(out, fields)

	return out
}

// MailUser mails an account a mail of a kind (MailKinds) at its address
// right away, whatever its message choices (password resets); false
// without an address or a mail notification.
func MailUser(username *string, kind string, fields map[string]any) bool {
	cfg := MailNotification()
	if cfg == nil {
		return false
	}

	email := database.GetUserEmail(username)
	if email == "" {
		return false
	}

	user := *username

	m, err := buildMail(cfg, kind, withLang(user, fields))
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("user", user).
			Str("mail", kind).
			Msg("User mail not made")

		return false
	}

	enqueueSend(func() {
		if err := sendMail(cfg, email, m); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("user", user).Msg("User mail not sent")
		}
	})

	return true
}

// MailUserNow is MailUser that waits for the mail server's answer.
func MailUserNow(username *string, kind string, fields map[string]any) error {
	cfg := MailNotification()
	if cfg == nil {
		return errNotificationNotRegistered
	}

	email := database.GetUserEmail(username)
	if email == "" {
		return errors.New("the account has no mail address")
	}

	m, err := buildMail(cfg, kind, withLang(*username, fields))
	if err != nil {
		return err
	}

	return sendMail(cfg, email, m)
}

// SendTestPush pushes a test message to a recipient right away (My
// Account's test button).
func SendTestPush(target, title, message string) error {
	cfg, option := PushNotification()
	if cfg == nil {
		return errNotificationNotRegistered
	}

	return sendNotificationTo(cfg, map[string]string{option: target}, message, title)
}

// sendNotificationTo is SendNotification with options naming another
// recipient ("to" for mail, the pushTypes option for push).
func sendNotificationTo(
	cfg *config.NotificationConfig,
	options map[string]string,
	message, title string,
) error {
	cm, ok := apiexternal_v2.GetGlobalClientManager()
	if !ok {
		return errNotificationNotRegistered
	}

	provider, ok := cm.GetNotificationProvider(cfg.Name)
	if !ok {
		return errNotificationNotRegistered
	}

	ctx, cancel := sendContext()
	defer cancel()

	_, err := provider.SendNotification(
		ctx,
		apiexternal_v2.NotificationRequest{Title: title, Message: message, Options: options},
	)

	return err
}

// RequestMediaArrived tells the accounts that requested a list entry
// (approved requests) that its media was downloaded. kind as the media
// requests (movie, series, album, audiobook, book).
func RequestMediaArrived(kind *string, entryID *uint) {
	if *entryID == 0 {
		return
	}

	items := database.TakeApprovedRequests(kind, entryID)
	for itemIndex := range items {
		r := items[itemIndex]
		NotifyUserMail(
			&r.Username,
			EventAvailable,
			new(logger.JoinStrings("Now available: ", r.Title)),
			new(
				logger.JoinStrings(
					r.Title,
					" you requested was downloaded and can be played in the Library.",
				),
			),
			new(
				logger.JoinStrings(
					"/library#",
					*kind,
					"/",
					strconv.FormatUint(uint64(*entryID), 10),
				),
			),
			"available",
			map[string]any{"Item": r.Title},
		)
	}
}
