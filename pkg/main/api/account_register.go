package api

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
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

// Account requests (registration_enabled): the login page's "Request an
// account" stores the wished user name, a mail address, a name and the
// reason as a users row of role pending (no password, no login). The admins
// get a message; in the Inbox they approve it (the login goes out by mail)
// or decline it.

const (
	registerPerHour = 3 // requests per IP address and hour
	registerMaxText = 1000
)

var registerTries = struct {
	sync.Mutex
	m map[string][]time.Time // IP -> request times
}{m: make(map[string][]time.Time)}

// registrationAvailable reports whether the login page offers account
// requests: switched on, with a mail notification for the login.
func registrationAvailable() bool {
	return config.GetSettingsGeneral().RegistrationEnabled && mailAvailable()
}

// registerAllowed counts a request of the IP address; false after
// registerPerHour within the last hour.
func registerAllowed(ip string, now time.Time) bool {
	registerTries.Lock()
	defer registerTries.Unlock()

	var recent []time.Time

	ats := registerTries.m[ip]
	for atIndex := range ats {
		at := ats[atIndex]
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}

	if len(recent) >= registerPerHour {
		registerTries.m[ip] = recent
		return false
	}

	registerTries.m[ip] = append(recent, now)

	return true
}

// HandleLoginRegister is the "Request an account" form (GET) and its
// request (POST: username, name, email, reason).
func HandleLoginRegister(c *gin.Context) {
	title := t("Request an account")

	if !registrationAvailable() {
		loginSidePage(c, title, []gomponents.Node{
			html.H1(html.Class("h4 mb-3"), gomponents.Text(title)),
			html.P(gomponents.Text(t("Accounts can't be requested here. Ask an admin."))),
			html.A(html.Href("/login"), gomponents.Text(t("Back to the login"))),
		})

		return
	}

	form := make(map[string]string)
	items := []string{"username", "name", "email", "reason"}

	for itemIndex := range items {
		f := items[itemIndex]

		form[f] = strings.TrimSpace(c.PostForm(f))
	}

	problem := ""

	if c.Request.Method == http.MethodPost {
		problem = registerProblem(form)
		if problem == "" && !registerAllowed(c.ClientIP(), time.Now()) {
			problem = t("Too many requests from here. Try again later.")
		}

		if problem == "" {
			email, name, reason := form["email"], form["name"], form["reason"]
			err := database.InsertAccountRequest(form["username"], &email, &name, &reason)

			switch {
			case errors.Is(err, database.ErrUserExists), errors.Is(err, database.ErrUserReserved):
				problem = t("This user name is taken. Choose another one.")
			case err != nil:
				problem = t("The request couldn't be saved. Try again later.")
			default:
				// The approval or refusal is mailed in the requester's language.
				providers.RememberBrowserLang(
					new(form["username"]),
					new(browserLanguage(c.GetHeader("Accept-Language"))),
				)
				notifyAdminsOfAccountRequest(form)

				loginSidePage(c, title, []gomponents.Node{
					html.H1(html.Class("h4 mb-3"), gomponents.Text(title)),
					createAlert(
						tf(
							"Thank you. An admin will look at your request; the login goes to %s.",
							form["email"],
						),
						"success",
					),
					html.A(html.Href("/login"), gomponents.Text(t("Back to the login"))),
				})

				return
			}
		}
	}

	field := func(name, label, kind, autocomplete string, rows int) gomponents.Node {
		input := html.Input(
			html.Class("form-control"),
			html.ID(logger.JoinStrings("reg_", name)),
			html.Name(name),
			html.Type(kind),
			html.Value(
				form[name],
			),
			html.Required(),
			gomponents.Attr("autocomplete", autocomplete),
			html.MaxLength("200"),
		)
		if rows > 0 {
			input = html.Textarea(
				html.Class("form-control"),
				html.ID(logger.JoinStrings("reg_", name)),
				html.Name(name),
				html.Rows(strconv.Itoa(rows)),
				html.Required(),
				html.MaxLength(strconv.Itoa(registerMaxText)),
				gomponents.Text(form[name]),
			)
		}

		return html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For(logger.JoinStrings("reg_", name)),
				gomponents.Text(label),
			),
			input,
		)
	}

	loginSidePage(c, title, []gomponents.Node{
		html.H1(html.Class("h4 mb-3"), gomponents.Text(title)),
		html.P(html.Class("text-muted"), gomponents.Text(
			t(
				"Tell the admin who you are and why you'd like an account. Once it is approved, the user name and a password go to your mail address.",
			),
		)),
		gomponents.If(problem != "", createAlert(problem, "danger")),
		html.Form(
			html.Method("post"),
			html.Action("/login/register"),
			field("username", t("User name you'd like"), "text", "username", 0),
			field("name", t("Your name"), "text", "name", 0),
			field("email", t("Mail address"), "email", "email", 0),
			field("reason", t("Why you'd like an account"), "text", "off", 4),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary"),
				gomponents.Text(t("Send the request")),
			),
		),
		html.P(
			html.Class("mt-3 mb-0"),
			html.A(html.Href("/login"), gomponents.Text(t("Back to the login"))),
		),
	})
}

// registerProblem checks an account request's fields ("" when fine).
func registerProblem(form map[string]string) string {
	switch {
	case form["username"] == "" || form["name"] == "" || form["email"] == "" || form["reason"] == "":
		return t("Fill in every field.")
	case utf8.RuneCountInString(form["username"]) > 50 || strings.EqualFold(form["username"], DefaultUsername) ||
		strings.ContainsFunc(form["username"], func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r)
		}):
		return t(
			"Choose another user name: up to 50 characters, only letters, digits, dots, dashes and underscores.",
		)

	case len(form["name"]) > 200 || len(form["reason"]) > registerMaxText:
		return t("The text is too long.")
	}

	if a, err := mail.ParseAddress(form["email"]); err != nil || a.Address != form["email"] {
		return t("Enter a valid mail address.")
	}

	return ""
}

// notifyAdminsOfAccountRequest tells the admin accounts (and the built-in
// admin) about a new account request.
func notifyAdminsOfAccountRequest(form map[string]string) {
	msg := logger.JoinStrings(
		form["name"],
		" (",
		form["email"],
		") asks for the account ",
		form["username"],
		": ",
		form["reason"],
	)
	providers.NotifyAdmins(providers.AdminEventAccountRequest, providers.AdminMessage{
		Title:    "Account request",
		Message:  msg,
		Link:     "/admin/inbox#inbox-accounts",
		MailKind: "account_request",
		MailFields: map[string]any{
			"Name":   form["name"],
			"Email":  form["email"],
			"User":   form["username"],
			"Reason": form["reason"],
		},
	})
}

// renderAccountRequests is the Inbox list of account requests.
func renderAccountRequests(csrf, alert string) gomponents.Node {
	reqs := database.GetAccountRequests()

	note := gomponents.If(
		!registrationAvailable(),
		html.P(html.Class("small text-muted"), gomponents.Text(
			"The login page doesn't offer account requests: it needs registration_enabled (General) and a mail notification for accounts (user_mail_notification).",
		)),
	)

	if len(reqs) == 0 {
		return html.Div(
			gomponents.Raw(alert),
			note,
			html.P(html.Class("text-muted"), gomponents.Text("No open account requests.")),
		)
	}

	rows := make([]gomponents.Node, 0, len(reqs))

	for requestIndex := range reqs {
		r := &reqs[requestIndex]
		id := strconv.FormatUint(uint64(r.ID), 10)

		roles := make([]gomponents.Node, 0, len(database.Roles))
		items := database.Roles

		for itemIndex := range items {
			role := items[itemIndex]
			if role != database.RoleAdmin {
				roles = append(
					roles,
					html.Option(html.Value(role), gomponents.Text(roleLabels[role])),
				)
			}
		}

		rows = append(rows, html.Tr(
			html.Td(
				html.Strong(gomponents.Text(r.Username)),
				html.Div(html.Class("small text-muted"), gomponents.Text(requestDate(r.CreatedAt))),
			),
			html.Td(
				gomponents.Text(r.Name),
				html.Div(
					html.Class("small"),
					html.A(
						html.Href(logger.JoinStrings("mailto:", r.Email)),
						gomponents.Text(r.Email),
					),
				),
			),
			html.Td(
				html.Class("text-break small"),
				html.Style("white-space:pre-line"),
				gomponents.Text(r.Reason),
			),
			html.Td(html.Form(
				html.Class("d-flex flex-wrap gap-1"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#accountRequestsContent"),
				hx.Swap("innerHTML"),
				html.Input(html.Type("hidden"), html.Name("id"), html.Value(id)),
				html.Select(
					html.Class("form-select form-select-sm w-auto"),
					html.Name("role"),
					html.Title("Role of the account"),
					gomponents.Group(roles),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-success"),
					hx.Post("/admin/account-requests/approve"),
					html.I(html.Class("fa-solid fa-check me-1")),
					gomponents.Text("Approve"),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					hx.Post("/admin/account-requests/decline"),
					hx.Confirm(logger.JoinStrings("Decline the request of ", r.Username, "?")),
					html.I(html.Class("fa-solid fa-xmark me-1")),
					gomponents.Text("Decline"),
				),
			)),
		))
	}

	return html.Div(
		gomponents.Raw(alert),
		note,
		html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(gomponents.Text("User name")), html.Th(gomponents.Text("Name / mail")),
				html.Th(gomponents.Text("Why")), html.Th(),
			)),
			html.TBody(gomponents.Group(rows)),
		)),
	)
}

// accountRequestOf is the request a form names.
func accountRequestOf(c *gin.Context) *database.AccountRequest {
	id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64)

	items := database.GetAccountRequests()
	for itemIndex := range items {
		r := items[itemIndex]
		if uint64(r.ID) == id {
			return &r
		}
	}

	return nil
}

// HandleAccountRequestApprove creates the account of a request with a new
// password and mails the login (/admin/account-requests/approve: id, role).
func HandleAccountRequestApprove(c *gin.Context) {
	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderAccountRequests(getCSRFToken(c), renderAlert(msg, level)),
			),
		)
	}

	r := accountRequestOf(c)
	if r == nil {
		reply("The request is gone.", "warning")

		return
	}

	pw := temporaryPassword()

	// The mail goes first and must arrive at the mail server: without it
	// nobody would know the password.
	if err := providers.MailUserNow(
		&r.Username,
		"account_approved",
		map[string]any{"User": r.Username, "Password": pw},
	); err != nil {
		reply(
			logger.JoinStrings(
				"Not approved: the login couldn't be mailed (",
				err.Error(),
				"). Check the mail notification for accounts (user_mail_notification).",
			),
			"danger",
		)

		return
	}

	if err := database.ApproveAccountRequest(&r.ID, new(c.PostForm("role")), pw); err != nil {
		reply(logger.JoinStrings("Not approved: ", err.Error()), "danger")

		return
	}

	logger.Logtype("info", 0).Str("user", r.Username).Msg("account request approved")

	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		renderComponentToString(
			renderAccountRequests(
				getCSRFToken(c),
				renderAlertNode(gomponents.Group([]gomponents.Node{
					gomponents.Text(
						logger.JoinStrings(
							"Approved: the login of ",
							r.Username,
							" went to ",
							r.Email,
							". Give the account its media groups: ",
						),
					),
					html.A(
						html.Href(
							logger.JoinStrings(
								"/admin/users?edit=",
								strconv.FormatUint(uint64(r.ID), 10),
							),
						),
						gomponents.Text(logger.JoinStrings("edit ", r.Username)),
					),
				}), "success"),
			),
		),
	)
}

// HandleAccountRequestDecline removes a request and tells the person
// (/admin/account-requests/decline: id).
func HandleAccountRequestDecline(c *gin.Context) {
	r := accountRequestOf(c)
	if r != nil {
		// MailUser reads the address before it returns: the row may go.
		providers.MailUser(&r.Username, "account_declined", map[string]any{"User": r.Username})

		_ = database.DeleteUser(&r.ID)
	}

	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		renderComponentToString(
			renderAccountRequests(getCSRFToken(c), renderAlert("Declined.", "info")),
		),
	)
}

// requestDate shows a stored date as "2006-01-02 15:04" (the driver
// returns it as RFC 3339).
func requestDate(v string) string {
	v = strings.Replace(strings.TrimSuffix(v, "Z"), "T", " ", 1)
	if len(v) > 16 {
		v = v[:16]
	}

	return v
}
