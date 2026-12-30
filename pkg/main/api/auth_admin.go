package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The admin login: the built-in "admin" (password: the web API key) is
// only for the start. The Setup Wizard creates an account with the admin
// role, of a name and password of one's own; from then on the built-in
// login is off (web UI, apps, remembered logins), as everyone knows its
// name. The web API key stays the REST API key and resets the password of
// an admin account on the login page (/login/admin-reset).

// builtinAdminLoginEnabled reports whether the built-in admin may log in:
// as long as no account has the admin role. It is asked on logins and on
// the built-in login's requests only, so it needs no cache.
func builtinAdminLoginEnabled() bool {
	return !database.HasAdminAccount()
}

var errAdminName = errors.New("choose another user name: up to 50 characters, not \"admin\"")

// createAdminAccount creates an account with the admin role (all media
// groups); the built-in login is off from then on.
func createAdminAccount(rawName, password, confirm string) (*database.User, error) {
	name := strings.TrimSpace(rawName)
	if name == "" || utf8.RuneCountInString(name) > 50 ||
		strings.EqualFold(name, DefaultUsername) ||
		strings.ContainsAny(name, " \t/\\") {
		return nil, errAdminName
	}

	if password != confirm {
		return nil, errors.New("the passwords differ")
	}

	u := &database.User{Username: name, Role: database.RoleAdmin}
	if err := database.InsertUser(u, password); err != nil {
		return nil, err
	}

	sessionStore.deleteUserSessions(DefaultUsername)

	created, err := database.GetUserByName(&name)
	if err != nil {
		return nil, err
	}

	logger.Logtype("info", 1).
		Str("user", name).
		Msg("admin account created: the built-in admin login is off")

	return created, nil
}

// adminAccountError is the message of a failed createAdminAccount or reset.
func adminAccountError(err error) string {
	switch {
	case errors.Is(err, database.ErrUserPassword):
		return tf("The password needs %s.", passwordRuleText())
	case errors.Is(err, database.ErrUserExists):
		return t("An account with this name exists already.")
	case errors.Is(err, errAdminName):
		return t(
			"Choose another user name: up to 50 characters, without spaces or slashes, not admin.",
		)
	}

	return t(err.Error())
}

// renderFirstRunPassword is the wizard's card for the built-in admin:
// create the admin account (the built-in login stops then).
func renderFirstRunPassword(csrfToken string) gomponents.Node {
	minLength, _ := database.PasswordRules()
	field := func(name, typ, label, autocomplete string) gomponents.Node {
		return html.Div(
			html.Class("col-md-4"),
			html.Label(
				html.Class("form-label small mb-1"),
				html.For(logger.JoinStrings("frp_", name)),
				gomponents.Text(label),
			),
			html.Input(
				html.Type(typ),
				html.Class("form-control"),
				html.ID(logger.JoinStrings("frp_", name)),
				html.Name(name),
				html.Required(),
				gomponents.If(
					typ == "password",
					html.MinLength(strconv.Itoa(minLength)),
				),
				gomponents.Attr("autocomplete", autocomplete),
			),
		)
	}

	return html.Div(
		html.Class("card mb-3 border-primary"), html.ID("firstRunPassword"),
		html.Div(
			html.Class("card-body"),
			html.H5(
				html.Class("card-title"),
				html.I(html.Class("fa-solid fa-user-shield me-2")),
				gomponents.Text("Create your admin account"),
			),
			html.P(html.Class("small text-muted"), gomponents.Text(
				"You are signed in with the built-in login \"admin\", whose password is the web API key. Create an account with the admin role, "+
					"with a user name and password of your own: the built-in login stops working then (web pages and apps), so nobody can guess it. "+
					"Keep the web API key (Configuration → General, webapikey): it is the REST API key and resets the admin password on the login page.",
			)),
			html.Form(
				html.Class("row g-2 align-items-end"),
				gomponents.Attr("hx-post", "/admin/wizard/password"),
				gomponents.Attr("hx-headers", wizardCSRFHeader(csrfToken)),
				gomponents.Attr("hx-target", "#frpResult"),
				field("username", "text", "User name", "username"),
				field(
					"password",
					"password",
					logger.JoinStrings("Password (", passwordRuleText(), ")"),
					"new-password",
				),
				field("confirm", "password", "Password again", "new-password"),
				html.Div(
					html.Class("col-12"),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						gomponents.Text("Create the admin account"),
					),
				),
			),
			html.Div(html.ID("frpResult"), html.Class("mt-2")),
		),
	)
}

// HandleWizardPassword creates the admin account from the wizard's card
// (/admin/wizard/password: username, password, confirm) and signs the
// browser in with it.
func HandleWizardPassword(c *gin.Context) {
	if accessOf(c).Name != DefaultUsername {
		c.String(
			http.StatusOK,
			renderAlert(
				"Only the built-in admin login creates the first admin account here; add more under Users.",
				"warning",
			),
		)

		return
	}

	u, err := createAdminAccount(
		c.PostForm("username"),
		c.PostForm("password"),
		c.PostForm("confirm"),
	)
	if err != nil {
		c.String(http.StatusOK, renderAlert(adminAccountError(err), "danger"))

		return
	}

	// The built-in session just ended: the new account takes over.
	finishLogin(c, accessOfUser(u), false, false)
	c.Header("HX-Redirect", "/admin/wizard")
	c.String(
		http.StatusOK,
		renderAlert(
			logger.JoinStrings(
				"Created. You are signed in as ",
				u.Username,
				"; the built-in login \"admin\" is off.",
			),
			"success",
		),
	)
}

// adminResetLimit limits the admin resets per address: each costs a bcrypt
// hash, and a wrong key counts as a failed login too.
var adminResetLimit = &publicLimiter{max: 5, window: time.Hour, hits: make(map[string][]time.Time)}

// HandleAdminReset is the login page's reset of an admin account's
// password with the web API key (/login/admin-reset: key, username,
// password, confirm). Its second factor stays.
func HandleAdminReset(c *gin.Context) {
	msg, level := "", ""

	if c.Request.Method == http.MethodPost {
		ip, now := c.ClientIP(), time.Now()
		key := config.GetSettingsGeneral().WebAPIKey
		name := strings.TrimSpace(c.PostForm("username"))

		switch u, err := database.GetUserByName(&name); {
		case loginLimiter.blockedFor(ip, now) > 0 || !adminResetLimit.allow(ip, now):
			msg, level = t("Too many attempts. Try again later."), "danger"
		case key == "" || subtle.ConstantTimeCompare([]byte(c.PostForm("key")), []byte(key)) != 1:
			loginLimiter.fail(ip, now)
			logger.Logtype("warn", 0).Str("ip", ip).Msg("admin reset: wrong web API key")

			msg, level = t("The web API key or the user name is wrong."), "danger"

		case err != nil || u.ID == 0 || u.Role != database.RoleAdmin || strings.EqualFold(u.Username, database.SystemAdmin):
			msg, level = t("The web API key or the user name is wrong."), "danger"
		case c.PostForm("password") != c.PostForm("confirm"):
			msg, level = t("The new passwords differ."), "danger"
		default:
			if err := database.SetUserPassword(&u.ID, c.PostForm("password")); err != nil {
				msg, level = adminAccountError(err), "danger"

				break
			}

			sessionStore.deleteUserSessions(u.Username)
			logger.Logtype("info", 0).
				Str("ip", ip).
				Str("user", u.Username).
				Msg("admin reset: password set with the web API key")
			c.Redirect(http.StatusSeeOther, "/login?info=adminreset")

			return
		}
	}

	field := func(name, typ, label, autocomplete string) gomponents.Node {
		return html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For(logger.JoinStrings("ar_", name)),
				gomponents.Text(label),
			),
			html.Input(
				html.Type(typ),
				html.Class("form-control"),
				html.ID(logger.JoinStrings("ar_", name)),
				html.Name(name),
				html.Required(),
				gomponents.Attr("autocomplete", autocomplete),
			),
		)
	}

	loginSidePage(c, t("Reset an admin password"), []gomponents.Node{
		html.H1(html.Class("h4 mb-3"), gomponents.Text(t("Reset an admin password"))),
		gomponents.If(msg != "", gomponents.Raw(renderAlert(msg, level))),
		html.P(html.Class("text-muted"), gomponents.Text(
			t(
				"For an account with the admin role: enter the web API key (webapikey in config.toml), the user name and a new password. A second login factor stays.",
			),
		)),
		html.Form(
			html.Method("post"),
			html.Action("/login/admin-reset"),
			field("key", "password", t("Web API key"), "off"),
			field("username", "text", t("Username"), "username"),
			field(
				"password",
				"password",
				tf("New password (%s)", passwordRuleText()),
				"new-password",
			),
			field("confirm", "password", t("New password again"), "new-password"),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary"),
				gomponents.Text(t("Set the password")),
			),
		),
		html.P(
			html.Class("mt-3 mb-0"),
			html.A(html.Href("/login"), gomponents.Text(t("Back to the login"))),
		),
	})
}
