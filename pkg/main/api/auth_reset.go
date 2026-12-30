package api

import (
	"crypto/rand"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Forgotten passwords: the login page's "Forgot password?" mails the
// account a temporary password (with an address and a mail notification).
// It works for resetValid and only besides the old password, so a stranger
// asking for a reset can't lock anyone out; the first login with it makes
// it the password and opens My Account to choose a new one. Pending resets
// are kept in memory: a restart drops them.

const (
	resetValid = time.Hour
	resetEvery = 15 * time.Minute // one mail per account in this time
)

type pendingReset struct {
	hash  []byte
	until time.Time
	sent  time.Time
}

var resets = struct {
	sync.Mutex
	m map[string]pendingReset // username (lower case)
}{m: make(map[string]pendingReset)}

// mailAvailable reports whether accounts can be sent mails.
func mailAvailable() bool { return providers.MailNotification() != nil }

// resetAvailable reports whether passwords can be reset by mail.
func resetAvailable() bool {
	return !config.GetSettingsGeneral().PasswordResetDisabled && mailAvailable()
}

// temporaryPassword is a random password that keeps the password rules.
func temporaryPassword() string {
	minLength, _ := database.PasswordRules()

	const (
		lower = "abcdefghijkmnopqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
		other = "-_.!"
	)

	pick := func(set string) byte {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		return set[n.Int64()]
	}

	// One of each kind, the rest from all of them, then shuffled.
	b := []byte{pick(lower), pick(upper), pick(digit), pick(other)}
	for len(b) < max(minLength, 14) {
		b = append(b, pick(lower+upper+digit))
	}

	for iteration := len(b) - 1; iteration > 0; iteration-- {
		j, _ := rand.Int(rand.Reader, big.NewInt(int64(iteration+1)))

		b[iteration], b[j.Int64()] = b[j.Int64()], b[iteration]
	}

	return string(b)
}

// requestPasswordReset mails a temporary password to the account, if it has
// an address and hasn't got one within resetEvery.
func requestPasswordReset(rawUsername string, now time.Time) {
	username := strings.TrimSpace(rawUsername)
	if username == "" || strings.EqualFold(username, DefaultUsername) || !resetAvailable() {
		return
	}

	u, err := database.GetUserByName(&username)
	if err != nil || u.ID == 0 || u.Role == database.RolePending ||
		database.GetUserEmail(&u.Username) == "" {
		return
	}

	key := strings.ToLower(u.Username)

	resets.Lock()
	defer resets.Unlock()

	if r, ok := resets.m[key]; ok && now.Sub(r.sent) < resetEvery {
		return
	}

	pw := temporaryPassword()

	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return
	}

	if !providers.MailUser(&u.Username, "password_reset", map[string]any{
		"User": u.Username, "Password": pw, "Hours": int(resetValid.Hours()),
	}) {
		return
	}

	resets.m[key] = pendingReset{hash: hash, until: now.Add(resetValid), sent: now}

	logger.Logtype("info", 0).Str("user", u.Username).Msg("password reset mail sent")
}

// useTemporaryPassword reports whether password is the account's pending
// temporary one; it then becomes the account's password.
func useTemporaryPassword(u *database.User, password string, now time.Time) bool {
	key := strings.ToLower(u.Username)

	resets.Lock()

	r, ok := resets.m[key]
	resets.Unlock()

	if !ok || now.After(r.until) || bcrypt.CompareHashAndPassword(r.hash, []byte(password)) != nil {
		return false
	}

	if err := database.SetUserPassword(&u.ID, password); err != nil {
		logger.Logtype("error", 0).
			Err(err).
			Str("user", u.Username).
			Msg("temporary password not set")

		return false
	}

	resets.Lock()
	delete(resets.m, key)
	resets.Unlock()

	return true
}

// resetLimit is how many reset requests an address makes per hour.
var resetLimit = &publicLimiter{max: 5, window: time.Hour, hits: make(map[string][]time.Time)}

// HandleLoginReset is the "Forgot password?" form (GET) and its request
// (POST: username), which answers the same whether the account exists.
func HandleLoginReset(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		// Per address: each request costs a bcrypt hash and may send a mail.
		if ip := c.ClientIP(); loginLimiter.blockedFor(ip, time.Now()) == 0 &&
			resetLimit.allow(ip, time.Now()) {
			requestPasswordReset(c.PostForm("username"), time.Now())
		}

		c.Redirect(http.StatusSeeOther, "/login?info=reset")

		return
	}

	body := []gomponents.Node{
		html.H1(html.Class("h4 mb-3"), gomponents.Text(t("Forgot password?"))),
	}

	if !resetAvailable() {
		body = append(
			body,
			html.P(
				gomponents.Text(
					t("Passwords can't be sent by mail here. Ask an admin to set a new one."),
				),
			),
		)
	} else {
		body = append(body,
			html.P(html.Class("text-muted"), gomponents.Text(
				t(
					"Enter your user name. If your account has a mail address, you get a temporary password that works for one hour; your old password keeps working until you use it.",
				),
			)),
			html.Form(
				html.Method("post"),
				html.Action("/login/reset"),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("resetUser"),
						gomponents.Text(t("Username")),
					),
					html.Input(
						html.Class("form-control"),
						html.ID("resetUser"),
						html.Name("username"),
						html.Required(),
						gomponents.Attr("autocomplete", "username"),
						html.AutoFocus(),
					),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary"),
					gomponents.Text(t("Send a temporary password")),
				),
			),
		)
	}

	body = append(
		body,
		html.P(
			html.Class("mt-3 mb-0"),
			html.A(html.Href("/login"), gomponents.Text(t("Back to the login"))),
		),
	)

	loginSidePage(c, t("Forgot password?"), body)
}

// loginSidePage is the frame of the pages beside the login (forgotten
// password, account request).
func loginSidePage(c *gin.Context, title string, body []gomponents.Node) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("X-Robots-Tag", "noindex, nofollow")

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)), gomponents.Attr("data-gmd-theme-default", "auto"),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.Meta(html.Name("robots"), html.Content("noindex, nofollow")),
			html.TitleEl(gomponents.Text(title)),
			faviconLinks(),
			themeHead(),
			brandStyle(),
		),
		html.Body(html.Main(
			html.Class("container py-5"),
			html.Style("max-width:32rem"),
			html.Div(html.Class("card shadow-sm"), html.Div(html.Class("card-body p-4"), gomponents.Group(body))),
		),
		),
	)).
		Render(c.Writer)
}
