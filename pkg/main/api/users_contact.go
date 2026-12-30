package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Accounts write the admin from My Account (a reason and a text). The
// message is kept in the Inbox and delivered according to the admins’ choices.

// contactReasons are the reasons to choose from, key and label.
var contactReasons = [][2]string{
	{"problem", t("Something doesn’t work")},
	{"access", t("Access to media")},
	{"wish", t("Wish for media")},
	{"question", t("Question")},
	{"other", t("Something else")},
}

const (
	contactMaxLen     = 4000
	contactMaxPerHour = 10
)

func contactReasonLabel(key string) string {
	for rIndex := range contactReasons {
		r := &contactReasons[rIndex]

		if r[0] == key {
			return r[1]
		}
	}

	return key
}

// renderContactForm is My Account's form to write the admin.
func renderContactForm(csrf string, user *string, alert string) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(contactReasons))
	for rIndex := range contactReasons {
		r := &contactReasons[rIndex]

		opts = append(opts, html.Option(html.Value(r[0]), gomponents.Text(r[1])))
	}

	return html.Div(
		html.ID("accountContact"),
		gomponents.Raw(alert),
		accountMessageCard(t("Contact the admin"), "fa-envelope", "40rem",
			html.Form(
				hx.Post("/account/contact"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#accountContact"),
				hx.Swap("outerHTML"),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("acc_contact_reason"),
						gomponents.Text(t("Reason")),
					),
					html.Select(
						html.Class("form-select"),
						html.ID("acc_contact_reason"),
						html.Name("reason"),
						gomponents.Group(opts),
					),
				),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("acc_contact_text"),
						gomponents.Text(t("Message")),
					),
					html.Textarea(
						html.Class("form-control"),
						html.ID("acc_contact_text"),
						html.Name("message"),
						html.Rows("5"),
						html.Required(),
						html.MaxLength(strconv.Itoa(contactMaxLen)),
					),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary"),
					html.I(html.Class("fa-solid fa-paper-plane me-1")),
					gomponents.Text(t("Send")),
				),
			),
			renderOwnContactThreads(csrf, user),
		),
	)
}

// renderOwnContactThreads are the account's messages with the answers.
func renderOwnContactThreads(csrf string, user *string) gomponents.Node {
	msgs := database.ContactMessagesOf(user, new(30))
	if len(msgs) == 0 {
		return nil
	}

	ids := make([]uint, len(msgs))
	for msgIndex := range msgs {
		ids[msgIndex] = msgs[msgIndex].ID
	}

	replies := database.ContactRepliesOf(ids)
	threads := make([]gomponents.Node, 0, len(msgs))

	for msgIndex2 := range msgs {
		threads = append(
			threads,
			renderContactThread(&msgs[msgIndex2], replies[msgs[msgIndex2].ID], false, csrf),
		)
	}

	return html.Div(html.Class("mt-4"),
		html.H6(html.Class("pb-1 border-bottom fw-semibold"), gomponents.Text(t("Your messages"))),
		gomponents.Group(threads))
}

// renderContactThread is a message with its answers and a field to answer:
// the admin's (forAdmin) on the Messages page, the account's on My Account.
func renderContactThread(
	m *database.ContactMessage,
	replies []database.ContactReply,
	forAdmin bool,
	csrf string,
) gomponents.Node {
	bubble := func(who, when, text string, admin bool) gomponents.Node {
		class := "border rounded p-2 mb-2"
		if admin {
			class = logger.JoinStrings(class, " border-primary ms-4")
		} else {
			class = logger.JoinStrings(class, " me-4")
		}

		return html.Div(
			html.Class(class),
			html.Div(
				html.Class("small text-muted"),
				html.Strong(gomponents.Text(who)),
				gomponents.Text(logger.JoinStrings(" · ", when)),
			),
			html.Div(html.Style("white-space: pre-wrap"), gomponents.Text(text)),
		)
	}

	nodes := make([]gomponents.Node, 0)
	if !forAdmin {
		nodes = append(nodes, bubble(contactReasonLabel(m.Reason), m.CreatedAt, m.Message, false))
	}

	for replyIndex := range replies {
		r := replies[replyIndex]
		who := r.Username

		if r.FromAdmin {
			who = t("Admin")
		}

		nodes = append(nodes, bubble(who, r.CreatedAt, r.Message, r.FromAdmin))
	}

	id := strconv.FormatUint(uint64(m.ID), 10)
	post, target := hx.Post("/account/contact/reply"), "#accountContact"

	if forAdmin {
		post, target = hx.Post(
			logger.JoinStrings("/admin/messages/", id, "?action=reply"),
		), "#contactMessages"
	}

	nodes = append(
		nodes,
		html.Form(
			html.Class("d-flex gap-2 mb-3"),
			post,
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target(target),
			hx.Swap("outerHTML"),
			html.Input(html.Type("hidden"), html.Name("id"), html.Value(id)),
			html.Textarea(
				html.Class("form-control form-control-sm"),
				html.Name("message"),
				html.Rows("2"),
				html.Required(),
				html.MaxLength(
					strconv.Itoa(contactMaxLen),
				),
				gomponents.Attr("aria-label", t("Answer")),
				html.Placeholder(t("Answer…")),
			),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-sm btn-outline-primary align-self-end"),
				html.Title(t("Send the answer")),
				html.I(html.Class("fa-solid fa-reply")),
			),
		),
	)

	return html.Div(html.Class("mt-2"), gomponents.Group(nodes))
}

// HandleAccountContactReply adds the account's answer to one of its
// messages, opens it again and tells the admin
// (/account/contact/reply: id, message).
func HandleAccountContactReply(c *gin.Context) {
	acc := accessOf(c)
	text := strings.TrimSpace(c.PostForm("message"))
	id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64)

	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderContactForm(getCSRFToken(c), &acc.Name, renderAlert(msg, level)),
			),
		)
	}

	m := database.GetContactMessage(new(uint(id)))

	switch {
	case m == nil || !strings.EqualFold(m.Username, acc.Name):
		reply(t("The message no longer exists."), "warning")

		return

	case text == "" || utf8.RuneCountInString(text) > contactMaxLen:
		reply(tf("Write a message of at most %d characters.", contactMaxLen), "warning")

		return

	case database.RecentContactMessages(&acc.Name) >= contactMaxPerHour:
		reply(t("You sent many messages in the last hour; please wait a little."), "warning")

		return
	}

	if err := database.AddContactReply(&m.ID, &acc.Name, new(false), &text); err != nil {
		reply(logger.JoinStrings(t("The message could not be saved: "), err.Error()), "danger")

		return
	}

	sendContactNotifications(c, acc.Name, m.Reason, text)
	reply(t("Your answer was sent to the admin."), "success")
}

// HandleAccountContact stores a message to the admin and sends it to the
// configured notifications (/account/contact: reason, message).
func HandleAccountContact(c *gin.Context) {
	acc := accessOf(c)
	reason := c.PostForm("reason")
	text := strings.TrimSpace(c.PostForm("message"))

	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderContactForm(getCSRFToken(c), &acc.Name, renderAlert(msg, level)),
			),
		)
	}

	switch {
	case acc.Name == "" || acc.Name == DefaultUsername:
		reply(t("The built-in admin login can’t write to itself."), "warning")

		return

	case !slices.ContainsFunc(contactReasons, func(r [2]string) bool { return r[0] == reason }):
		reply(t("Choose a reason."), "warning")

		return

	case text == "" || utf8.RuneCountInString(text) > contactMaxLen:
		reply(tf("Write a message of at most %d characters.", contactMaxLen), "warning")

		return

	case database.RecentContactMessages(&acc.Name) >= contactMaxPerHour:
		reply(t("You sent many messages in the last hour; please wait a little."), "warning")

		return
	}

	if err := database.AddContactMessage(&acc.Name, &reason, &text); err != nil {
		reply(logger.JoinStrings(t("The message could not be saved: "), err.Error()), "danger")

		return
	}

	sendContactNotifications(c, acc.Name, reason, text)
	reply(t("Your message was sent to the admin."), "success")
}

// sendContactNotifications announces a new message in the admin Inbox.
func sendContactNotifications(c *gin.Context, user, reason, text string) {
	title := adminNotificationText(
		tf("Message from %s: %s", user, adminNotificationText(contactReasonLabel(reason))),
	)
	body := text

	if r := []rune(body); len(r) > 900 {
		body = logger.JoinStrings(string(r[:900]), "…")
	}

	const page = "/admin/inbox#inbox-messages"

	providers.NotifyAdmins(providers.AdminEventContact, providers.AdminMessage{
		Title:    title,
		Message:  body,
		Link:     page,
		URL:      adminPageURL(c, page),
		MailKind: providers.AdminEventContact,
		MailFields: map[string]any{
			"User":   user,
			"Reason": adminNotificationText(contactReasonLabel(reason)),
			"Text":   body,
		},
	})
}

// notificationOptions are the configured [[notification]] entries.
func notificationOptions() []SelectOption {
	all := config.GetSettingsNotificationAll()
	out := make([]SelectOption, 0, len(all))

	for allIndex := range all {
		n := all[allIndex]

		out = append(
			out,
			SelectOption{
				Value: n.Name,
				Label: logger.JoinStrings(n.Name, " (", n.NotificationType, ")"),
			},
		)
	}

	return out
}

func renderMessagesList(csrf string) gomponents.Node {
	msgs := database.ContactMessages(new(500))
	if len(msgs) == 0 {
		return html.Div(
			html.ID("contactMessages"),
			html.P(html.Class("text-muted"), gomponents.Text(t("No messages."))),
		)
	}

	act := func(id uint, action, icon, title, class string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class(logger.JoinStrings("btn btn-sm ", class, " ms-1")),
			html.Title(title),
			hx.Post(
				logger.JoinStrings(
					"/admin/messages/",
					strconv.FormatUint(uint64(id), 10),
					"?action=",
					action,
				),
			),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target(
				"#contactMessages",
			),
			hx.Swap("outerHTML"),
			gomponents.If(action == "delete", hx.Confirm(t("Delete this message?"))),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon))),
		)
	}

	ids := make([]uint, len(msgs))
	for msgIndex2 := range msgs {
		ids[msgIndex2] = msgs[msgIndex2].ID
	}

	replies := database.ContactRepliesOf(ids)

	cards := make([]gomponents.Node, 0, len(msgs))
	for msgIndex := range msgs {
		m := msgs[msgIndex]
		class := "card mb-2 border-0 shadow-sm"

		if m.Done {
			class = logger.JoinStrings(class, " opacity-50")
		}

		toggle := act(m.ID, "done", "fa-check", t("Mark done"), "btn-outline-success")
		if m.Done {
			toggle = act(m.ID, "open", "fa-rotate-left", t("Mark open"), "btn-outline-secondary")
		}

		cards = append(cards, html.Div(html.Class(class), html.Div(
			html.Class("card-body py-2"),
			html.Div(
				html.Class("d-flex flex-wrap align-items-center gap-2"),
				html.Strong(gomponents.Text(m.Username)),
				html.Span(
					html.Class("badge bg-secondary"),
					gomponents.Text(contactReasonLabel(m.Reason)),
				),
				html.Span(html.Class("small text-muted"), gomponents.Text(m.CreatedAt)),
				html.Span(html.Class("flex-grow-1")),
				toggle,
				act(m.ID, "delete", "fa-trash", t("Delete"), "btn-outline-danger"),
			),
			html.Div(
				html.Class("mt-1"),
				html.Style("white-space: pre-wrap"),
				gomponents.Text(m.Message),
			),
			renderContactThread(&m, replies[m.ID], true, csrf),
		)))
	}

	return html.Div(html.ID("contactMessages"), gomponents.Group(cards))
}

// HandleContactMessage answers a message (marking it done and telling the
// account), marks it done or open, or deletes it
// (/admin/messages/:id?action=reply|done|open|delete).
func HandleContactMessage(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	switch c.Query("action") {
	case "reply":
		m := database.GetContactMessage(new(uint(id)))
		text := strings.TrimSpace(c.PostForm("message"))

		if m == nil || text == "" || utf8.RuneCountInString(text) > contactMaxLen {
			c.AbortWithStatus(http.StatusBadRequest)

			return
		}

		if err := database.AddContactReply(
			&m.ID,
			new(accName(accessOf(c))),
			new(true),
			&text,
		); err != nil {
			c.String(http.StatusInternalServerError, renderAlert(err.Error(), "danger"))

			return
		}

		database.SetContactMessageDone(&m.ID, new(true))

		// Plain text in the account's language.
		lang := database.GetUserSetting(&m.Username, new(string("lang")))
		if languageNames[lang] == "" {
			lang = "en"
		}

		title := string(
			translateOutput(
				[]byte(
					tf(
						"Answer to your message: %s",
						string(translateOutput([]byte(contactReasonLabel(m.Reason)), lang)),
					),
				),
				lang,
			),
		)
		providers.NotifyUserMail(
			&m.Username,
			providers.EventMessage,
			&title,
			&text,
			new("/account#accountContact"),
			"message_answer",
			map[string]any{"Answer": text, "Question": m.Message},
		)

	case "done", "open":
		database.SetContactMessageDone(new(uint(id)), new(c.Query("action") == "done"))
	case "delete":
		database.DeleteContactMessage(new(uint(id)))
	default:
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderMessagesList(getCSRFToken(c))))
}
