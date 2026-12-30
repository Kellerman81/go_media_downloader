package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

const adminContactSubjectMax = 160

// Keep the stored prefix so existing admin messages can still be identified.
var adminBrowserTitlePrefix = logger.JoinStrings(t("From the admin"), " · ")

type adminContactDraft struct {
	selected         map[string]bool
	all, full        bool
	subject, message string
}

func adminContactUsers(sender string) []database.User {
	return slices.DeleteFunc(database.GetUsers(), func(user database.User) bool {
		return strings.EqualFold(user.Username, sender)
	})
}

func renderAdminUserContact(
	csrf string,
	users []database.User,
	draft adminContactDraft,
	alert string,
) gomponents.Node {
	var form gomponents.Node

	if len(users) == 0 {
		form = html.P(
			html.Class("text-muted mb-0"),
			gomponents.Text(t("No users available to contact.")),
		)
	} else {
		options := make([][2]string, 0, len(users))
		chosen := make([]string, 0, len(draft.selected))

		for userIndex := range users {
			user := users[userIndex]
			id := strconv.FormatUint(uint64(user.ID), 10)

			options = append(options, [2]string{id, user.Username})

			if draft.selected[id] {
				chosen = append(chosen, id)
			}
		}

		recipients := multiPick{
			name:       "recipient",
			any:        t("Select users"),
			title:      t("Recipients"),
			clearLabel: t("Clear"),
			opts:       options,
			chosen:     chosen,
		}

		form = html.Form(
			hx.Post("/admin/users/contact"),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target("#adminUserContact"),
			hx.Swap("outerHTML"),
			gomponents.Attr("hx-disabled-elt", "find button[type=submit]"),
			html.FieldSet(html.Class("mb-3"),
				html.Legend(html.Class("form-label fs-6"), gomponents.Text(t("Recipients"))),
				html.Label(
					html.Class("form-check mb-2"),
					html.Input(
						html.Type("checkbox"),
						html.Class("form-check-input"),
						html.Name("all"),
						html.Value("1"),
						gomponents.If(draft.all, html.Checked()),
						gomponents.Attr(
							"onchange",
							"this.form.querySelector('[data-contact-recipients]').disabled = this.checked",
						),
					),
					html.Span(
						html.Class("form-check-label fw-semibold"),
						gomponents.Text(t("All users")),
					),
				),
				html.FieldSet(html.Data("contact-recipients", ""),
					gomponents.If(draft.all, html.Disabled()),
					recipients.node()),
			),
			html.Div(
				html.Class("mb-3"),
				html.Label(
					html.Class("form-label"),
					html.For("admin-contact-delivery"),
					gomponents.Text(t("Delivery")),
				),
				html.Select(
					html.Class("form-select"),
					html.ID("admin-contact-delivery"),
					html.Name("delivery"),
					html.Option(
						html.Value("web"),
						gomponents.If(!draft.full, html.Selected()),
						gomponents.Text(t("Browser only")),
					),
					html.Option(
						html.Value("full"),
						gomponents.If(draft.full, html.Selected()),
						gomponents.Text(
							t("Browser, plus mail and push according to user preferences"),
						),
					),
				),
			),
			html.Div(
				html.Class("mb-3"),
				html.Label(
					html.Class("form-label"),
					html.For("admin-contact-subject"),
					gomponents.Text(t("Subject")),
				),
				html.Input(
					html.Class("form-control"),
					html.Type("text"),
					html.ID("admin-contact-subject"),
					html.Name("subject"),
					html.Value(
						draft.subject,
					),
					html.Required(),
					html.MaxLength(strconv.Itoa(adminContactSubjectMax)),
				),
			),
			html.Div(
				html.Class("mb-3"),
				html.Label(
					html.Class("form-label"),
					html.For("admin-contact-message"),
					gomponents.Text(t("Message")),
				),
				html.Textarea(
					html.Class("form-control"),
					html.ID("admin-contact-message"),
					html.Name("message"),
					html.Rows(
						"5",
					),
					html.Required(),
					html.MaxLength(strconv.Itoa(contactMaxLen)),
					gomponents.Text(draft.message),
				),
			),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary"),
				html.I(
					html.Class("fa-solid fa-paper-plane me-1"),
					gomponents.Attr("aria-hidden", "true"),
				),
				gomponents.Text(t("Send")),
			),
		)
	}

	return html.Div(html.ID("adminUserContact"), gomponents.Raw(alert),
		accountMessageCard(t("Contact users"), "fa-envelope", "40rem", form))
}

// HandleAdminUserContact sends an admin's message to the selected accounts.
func HandleAdminUserContact(c *gin.Context) {
	acc := accessOf(c)
	if !acc.Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	users := adminContactUsers(acc.Name)
	delivery := c.PostForm("delivery")
	draft := adminContactDraft{
		selected: make(map[string]bool),
		all:      c.PostForm("all") == "1",
		full:     delivery == "full",
		subject:  strings.TrimSpace(c.PostForm("subject")),
		message:  strings.TrimSpace(c.PostForm("message")),
	}

	ids := c.PostFormArray("recipient")
	for idIndex := range ids {
		id := ids[idIndex]

		draft.selected[id] = true
	}

	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderAdminUserContact(getCSRFToken(c), users, draft, renderAlert(msg, level)),
			),
		)
	}

	if delivery != "web" && delivery != "full" {
		reply(t("Choose how to deliver the message."), "danger")

		return
	}

	if draft.subject == "" || draft.message == "" {
		reply(t("Enter a subject and a message."), "danger")

		return
	}

	if utf8.RuneCountInString(draft.subject) > adminContactSubjectMax ||
		utf8.RuneCountInString(draft.message) > contactMaxLen {
		reply(
			tf(
				"Use up to %d characters for the subject and %d for the message.",
				adminContactSubjectMax,
				contactMaxLen,
			),
			"danger",
		)

		return
	}

	recipients := make([]string, 0, len(users))
	for userIndex := range users {
		user := users[userIndex]
		if draft.all || draft.selected[strconv.FormatUint(uint64(user.ID), 10)] {
			recipients = append(recipients, user.Username)
		}
	}

	if !draft.all && len(recipients) != len(draft.selected) {
		reply(t("Some selected users are unavailable. Review the recipients."), "danger")

		return
	}

	if len(recipients) == 0 {
		reply(t("Select at least one recipient."), "danger")

		return
	}

	browserTitle := logger.JoinStrings(adminBrowserTitlePrefix, draft.subject)
	if err := providers.NotifyUsersFromAdmin(
		recipients,
		&browserTitle,
		&draft.subject,
		&draft.message,
		draft.full,
	); err != nil {
		logger.Logtype("error", 0).
			Err(err).
			Str("admin", acc.Name).
			Msg("Could not save admin messages")
		reply(t("The message could not be saved."), "danger")

		return
	}

	draft = adminContactDraft{}

	if len(recipients) == 1 {
		reply(t("Message sent to 1 user."), "success")

		return
	}

	reply(tf("Message sent to %d users.", len(recipients)), "success")
}
