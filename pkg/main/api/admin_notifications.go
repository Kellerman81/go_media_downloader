package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// adminNotificationText translates a text for all admins at once: into the
// language of the first admin who chose one.
func adminNotificationText(s string) string {
	lang := "en"

	admins := providers.AdminRecipients()
	for i := range admins {
		if l := database.GetUserSetting(&admins[i], new(string("lang"))); languageNames[l] != "" {
			lang = l

			break
		}
	}

	return string(translateOutput([]byte(s), lang))
}

func handleAdminMessages(c *gin.Context, acc *userAccess) {
	name := accName(acc)
	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderAdminMessagesForm(getCSRFToken(c), acc, renderAlert(msg, level)),
			),
		)
	}

	if err := c.Request.ParseForm(); err != nil {
		reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

		return
	}

	pushCfg, _ := providers.PushNotification()
	mailOff := providers.MailNotification() == nil || database.GetUserEmail(&name) == ""
	old := providers.AdminNotificationPreferences(name)
	prefs := make(map[string]providers.AdminNotificationPreference, len(providers.AdminEvents))

	events := providers.AdminEvents
	for eventIndex := range events {
		event := events[eventIndex]
		pref := providers.AdminNotificationPreference{}
		channels := providers.Channels

		for channelIndex := range channels {
			channel := channels[channelIndex]
			checked := slices.Contains(c.Request.PostForm[event], channel)

			if (channel == providers.ChannelMail && mailOff) ||
				(channel == providers.ChannelPush && pushCfg == nil) {
				checked = slices.Contains(old[event].Channels, channel)
			}

			if checked {
				pref.Channels = append(pref.Channels, channel)
			}
		}

		dests := c.Request.PostForm[logger.JoinStrings("provider_", event)]
		for destIndex := range dests {
			dest := dests[destIndex]
			if providers.IsAdminNotificationDestination(config.GetSettingsNotification(dest)) &&
				!slices.Contains(pref.Providers, dest) {
				pref.Providers = append(pref.Providers, dest)
			}
		}

		prefs[event] = pref
	}

	var pushTarget *string

	if pushCfg != nil {
		target := strings.TrimSpace(c.PostForm("push_target"))

		pushTarget = &target
	}

	if err := providers.SaveAdminNotificationPreferences(name, prefs, pushTarget); err != nil {
		reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

		return
	}

	reply(t("Saved."), "success")
}

func renderAdminMessagesForm(csrf string, acc *userAccess, alert string) gomponents.Node {
	name := accName(acc)
	prefs := providers.AdminNotificationPreferences(name)
	pushCfg, _ := providers.PushNotification()
	mailOn := providers.MailNotification() != nil
	mailOff := mailOn && database.GetUserEmail(&name) == ""

	labels := map[string]string{
		providers.AdminEventAccountRequest: t("New account request"),
		providers.EventRequested:           t("New media request"),
		providers.EventReported:            t("New file report"),
		providers.AdminEventContact:        t("New message from an account"),
		providers.AdminEventUpload:         t("New file upload"),
		providers.AdminEventStorage:        t("Storage alert (low space, folder not reachable)"),
		providers.AdminEventIncident: t(
			"Connection problem with an outside service, and when it works again",
		),
	}

	type channel struct {
		id, label string
		disabled  bool
	}

	channels := []channel{{providers.ChannelWeb, t("Web interface"), false}}

	if mailOn {
		channels = append(channels, channel{providers.ChannelMail, t("Mail"), mailOff})
	}

	if pushCfg != nil {
		channels = append(channels, channel{providers.ChannelPush, t("Personal push"), false})
	}

	destinations := slices.DeleteFunc(
		slices.Clone(config.GetSettingsNotificationAll()),
		func(cfg config.NotificationConfig) bool {
			return !providers.IsAdminNotificationDestination(&cfg)
		},
	)

	head := []gomponents.Node{html.Th(html.Scope("col"), gomponents.Text(t("Message")))}
	for channelIndex := range channels {
		ch := channels[channelIndex]

		head = append(
			head,
			html.Th(html.Scope("col"), html.Class("text-center"), gomponents.Text(ch.label)),
		)
	}

	if len(destinations) > 0 {
		head = append(
			head,
			html.Th(html.Scope("col"), gomponents.Text(t("Notification providers"))),
		)
	}

	rows := make([]gomponents.Node, 0, len(providers.AdminEvents))
	events := providers.AdminEvents

	for eventIndex := range events {
		event := events[eventIndex]
		label, pref := labels[event], prefs[event]
		cells := []gomponents.Node{html.Th(html.Scope("row"), gomponents.Text(label))}

		for channelIndex2 := range channels {
			ch := channels[channelIndex2]

			cells = append(cells, html.Td(html.Class("text-center"), html.Input(
				html.Type(
					"checkbox",
				),
				html.Class("form-check-input"),
				html.Name(event),
				html.Value(ch.id),
				gomponents.Attr("aria-label", logger.JoinStrings(label, ": ", ch.label)),
				gomponents.If(slices.Contains(pref.Channels, ch.id), html.Checked()),
				gomponents.If(ch.disabled, html.Disabled()),
			)))
		}

		if len(destinations) > 0 {
			cells = append(
				cells,
				html.Td(adminNotificationPicker(event, label, pref.Providers, destinations)),
			)
		}

		rows = append(rows, html.Tr(cells...))
	}

	return html.Div(
		html.ID("accountMessages"),
		gomponents.Raw(alert),
		accountMessageCard(
			t("Messages"),
			"fa-bell",
			"32rem",
			html.P(
				html.Class("small text-muted"),
				gomponents.Text(t("Choose where each kind of message reaches you.")),
			),
			html.P(
				html.Class("small text-muted"),
				gomponents.Text(
					t("All items appear in the Inbox. Web interface adds alerts in the browser."),
				),
			),
			gomponents.If(len(destinations) > 0, html.P(
				html.Class("small text-muted"),
				gomponents.Text(
					t("Notification providers use the recipients configured for that provider."),
				),
			)),
			gomponents.If(
				mailOff,
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(t("Add an e-mail address on the Login tab to enable mail.")),
				),
			),
			gomponents.If(len(destinations) == 0, html.P(
				html.Class("small text-muted"),
				html.A(
					html.Href("/admin/config/notifications"),
					gomponents.Text(t("Configure notification providers")),
				),
			)),
			html.Form(
				hx.Post("/account/messages"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#accountMessages"),
				hx.Swap("outerHTML"),
				html.Div(
					html.Class("table-responsive"),
					html.Table(html.Class("table table-sm align-middle"),
						html.THead(html.Tr(head...)), html.TBody(rows...)),
				),
				renderPushRecipient(csrf, name, pushCfg),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary"),
					gomponents.Text(t("Save")),
				),
			),
		),
	)
}

func adminNotificationPicker(
	event, label string,
	selected []string,
	options []config.NotificationConfig,
) gomponents.Node {
	choices := make([]gomponents.Node, 0, len(options))
	names := make([]string, 0, len(selected))

	for optionIndex := range options {
		option := options[optionIndex]
		checked := slices.Contains(selected, option.Name)

		if checked {
			names = append(names, option.Name)
		}

		choices = append(choices, html.Label(
			html.Class("form-check d-block"),
			html.Input(html.Type("checkbox"), html.Class("form-check-input"),
				html.Name(logger.JoinStrings("provider_", event)), html.Value(option.Name),
				gomponents.If(checked, html.Checked())),
			html.Span(
				html.Class("form-check-label"),
				gomponents.Text(
					logger.JoinStrings(option.Name, " (", option.NotificationType, ")"),
				),
			),
		))
	}

	summary := t("Choose providers")
	if len(names) > 0 {
		summary = logger.JoinStringsSep(names, ", ")
	}

	return html.Details(
		html.Summary(
			gomponents.Attr(
				"aria-label",
				logger.JoinStrings(label, ": ", t("Notification providers")),
			),
			gomponents.Text(summary),
		),
		html.Div(html.Class("mt-2"), gomponents.Group(choices)),
	)
}
