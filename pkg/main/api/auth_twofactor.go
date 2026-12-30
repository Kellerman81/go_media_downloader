package api

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/twofactor"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
	"rsc.io/qr"
)

// Two-factor login: after the password, an account with an authenticator
// app or a passkey proves the second factor on /login/2fa before its
// session starts. The app logins (WebDAV, Jellyfin, Subsonic, ...) and the
// gallery logins keep the password alone: their clients can't ask for a
// code.

const (
	twoFactorCookie  = "gmd_2fa"
	twoFactorLife    = 5 * time.Minute
	twoFactorTries   = 5
	twoFactorIssuer  = "Go Media Downloader"
	recoveryCodeKeep = 10
)

// twoFactorLogin is a login between the password and the second factor.
type twoFactorLogin struct {
	acc       *userAccess
	userID    uint
	remember  bool
	temporary bool
	expires   time.Time
	tries     int
	challenge []byte // of the passkey request, used once
}

var twoFactorLogins = struct {
	sync.Mutex
	m map[string]*twoFactorLogin
}{m: make(map[string]*twoFactorLogin)}

// twoFactorID is the id that keys the account's second factor: its users
// row; the built-in admin's is its settings row (database.SystemAdmin).
func twoFactorID(name *string) uint {
	if *name == "" {
		return 0
	}

	if *name == DefaultUsername {
		return database.SystemAdminID()
	}

	u, err := database.GetUserByName(name)
	if err != nil {
		return 0
	}

	return u.ID
}

// twoFactorUserID is the account's id when it logs in with a second
// factor, else 0.
func twoFactorUserID(acc *userAccess) uint {
	if acc == nil {
		return 0
	}

	id := twoFactorID(&acc.Name)
	if id == 0 || !database.HasTwoFactor(&id) {
		return 0
	}

	return id
}

// twoFactorSetupNeeded reports whether require_two_factor makes acc set up
// a second factor before it reaches anything but My Account.
func twoFactorSetupNeeded(acc *userAccess) bool {
	g := config.GetSettingsGeneral()
	if g == nil || acc == nil {
		return false
	}

	switch g.RequireTwoFactor {
	case "all":
	case "admins":
		if !acc.Admin() {
			return false
		}

	default:
		return false
	}

	id := twoFactorID(&acc.Name)

	return id != 0 && !database.HasTwoFactor(&id)
}

// twoFactorGate keeps a session that must set up a second factor on My
// Account; true when it answered the request.
func twoFactorGate(c *gin.Context, path string) bool {
	s, ok := c.Get("session")
	if !ok {
		return false
	}

	session, ok := s.(*Session)
	if !ok || !session.TwoFactorSetup || hasPathPrefix(path, "/account") {
		return false
	}

	if c.Request.Method == http.MethodGet && strings.Contains(c.GetHeader("Accept"), "text/html") {
		c.Redirect(http.StatusFound, "/account?need2fa=1#acc-security")
	} else {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Set up a second login factor first (My Account → Security).")},
		)
	}

	c.Abort()

	return true
}

// startTwoFactorLogin keeps the login until the second factor and sends the
// browser to /login/2fa.
func startTwoFactorLogin(c *gin.Context, acc *userAccess, userID uint, remember, temporary bool) {
	token := generateSecureToken(32)
	now := time.Now()

	twoFactorLogins.Lock()

	for k, l := range twoFactorLogins.m {
		if now.After(l.expires) {
			delete(twoFactorLogins.m, k)
		}
	}

	twoFactorLogins.m[token] = &twoFactorLogin{
		acc: acc, userID: userID, remember: remember, temporary: temporary,
		expires: now.Add(twoFactorLife),
	}
	twoFactorLogins.Unlock()

	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(
		twoFactorCookie,
		token,
		int(twoFactorLife.Seconds()),
		"/login",
		"",
		requestIsHTTPS(c),
		true,
	)
	c.Redirect(http.StatusFound, "/login/2fa")
}

// twoFactorLoginOf is the browser's pending login (nil without one). The
// caller holds twoFactorLogins until it is done with it.
func twoFactorLoginOf(c *gin.Context) (string, *twoFactorLogin) {
	token, err := c.Cookie(twoFactorCookie)
	if err != nil || token == "" {
		return "", nil
	}

	l := twoFactorLogins.m[token]
	if l == nil || time.Now().After(l.expires) {
		delete(twoFactorLogins.m, token)

		return "", nil
	}

	return token, l
}

// endTwoFactorLogin forgets a pending login and its cookie (the caller
// holds twoFactorLogins).
func endTwoFactorLogin(c *gin.Context, token string) {
	delete(twoFactorLogins.m, token)
	c.SetCookie(twoFactorCookie, "", -1, "/login", "", requestIsHTTPS(c), true)
}

// twoFactorFailed counts a wrong code: after twoFactorTries the login has to
// start over with the password. True when it ended.
func twoFactorFailed(c *gin.Context, token string, l *twoFactorLogin) bool {
	loginLimiter.fail(c.ClientIP(), time.Now())

	l.tries++
	if l.tries < twoFactorTries {
		return false
	}

	endTwoFactorLogin(c, token)

	return true
}

// HandleLoginTwoFactor is the second step of the login (/login/2fa): the
// code of the authenticator app or a recovery code, or a passkey.
func HandleLoginTwoFactor(c *gin.Context) {
	twoFactorLogins.Lock()
	defer twoFactorLogins.Unlock()

	token, l := twoFactorLoginOf(c)
	if l == nil {
		c.Redirect(http.StatusFound, "/login?error=Login+expired.+Sign+in+again")

		return
	}

	if c.Request.Method == http.MethodPost {
		if wait := loginLimiter.blockedFor(c.ClientIP(), time.Now()); wait > 0 {
			c.Redirect(http.StatusFound, "/login?error=Too+many+failed+attempts.+Try+again+later")

			return
		}

		if !useTwoFactorCode(&l.userID, c.PostForm("code")) {
			if twoFactorFailed(c, token, l) {
				c.Redirect(http.StatusFound, "/login?error=Too+many+wrong+codes.+Sign+in+again")
			} else {
				c.Redirect(http.StatusFound, "/login/2fa?error=1")
			}

			return
		}

		endTwoFactorLogin(c, token)
		c.Redirect(http.StatusFound, finishLogin(c, l.acc, l.remember, l.temporary))

		return
	}

	second := database.GetUserTwoFactor(&l.userID)
	passkeys := len(database.UserPasskeys(&l.userID)) > 0
	codes := second.TOTPSecret != "" || len(second.Recovery()) > 0

	body := []gomponents.Node{
		html.H1(
			html.Class("h4 mb-3"),
			html.I(html.Class("fa-solid fa-shield-halved me-2")),
			gomponents.Text(t("Two-factor login")),
		),
		gomponents.If(
			c.Query("error") == "1",
			gomponents.Raw(renderAlert(t("The code is wrong or was used already."), "danger")),
		),
		html.Div(html.ID("tfError"), html.Class("alert alert-danger d-none")),
	}

	if passkeys {
		body = append(
			body,
			html.P(
				html.Class("text-muted"),
				gomponents.Text(t("Confirm the login with your passkey.")),
			),
			html.Button(
				html.Type("button"),
				html.ID("tfPasskey"),
				html.Class("btn btn-primary w-100 mb-3"),
				html.I(
					html.Class("fa-solid fa-fingerprint me-2"),
				),
				gomponents.Text(t("Use a passkey")),
			),
		)
	}

	if codes {
		hint := t("Enter the code of your authenticator app, or one of your recovery codes.")
		if second.TOTPSecret == "" {
			hint = t("Or enter one of your recovery codes.")
		}

		body = append(body,
			html.P(html.Class("text-muted"), gomponents.Text(hint)),
			html.Form(
				html.Method("post"),
				html.Action("/login/2fa"),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("tfCode"),
						gomponents.Text(t("Code")),
					),
					html.Input(
						html.Class(
							"form-control form-control-lg text-center",
						),
						html.ID("tfCode"),
						html.Name("code"),
						html.Required(),
						html.MaxLength("20"),
						gomponents.Attr("autocomplete", "one-time-code"),
						gomponents.Attr(
							"autocapitalize",
							"off",
						),
						gomponents.Attr("spellcheck", "false"),
						gomponents.If(!passkeys, html.AutoFocus()),
					),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary"),
					gomponents.Text(t("Verify")),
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
		gomponents.If(passkeys, html.Script(gomponents.Raw(logger.JoinStrings(
			"var tfNoPasskey = ",
			jsString(t("This browser can't use passkeys here (they need HTTPS).")),
			", tfFailed = ",
			jsString(t("The passkey wasn't accepted.")),
			";\n",
			passkeyJS,
			twoFactorLoginJS,
		)))),
	)

	loginSidePage(c, t("Two-factor login"), body)
}

// useTwoFactorCode checks a code of the authenticator app or a recovery
// code and uses it up.
func useTwoFactorCode(userID *uint, code string) bool {
	code = strings.TrimSpace(code)
	if code == "" {
		return false
	}

	second := database.GetUserTwoFactor(userID)
	if second.TOTPSecret != "" {
		if step, ok := twofactor.Verify(second.TOTPSecret, code, time.Now(), second.TOTPStep); ok {
			return database.SetUserTOTPStep(userID, &step) == nil
		}
	}

	if rest, ok := twofactor.UseRecoveryCode(second.Recovery(), code); ok {
		return database.SetUserRecoveryCodes(userID, rest) == nil
	}

	return false
}

// passkeyRP is the relying party of the request: the page's origin as the
// browser sees it (behind a reverse proxy its X-Forwarded-Host) and its
// host name. A passkey works on the host name it was made on.
func passkeyRP(c *gin.Context) (rpID, origin string) {
	scheme := "http"
	if requestIsHTTPS(c) {
		scheme = "https"
	}

	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}

	host = strings.TrimSpace(strings.Split(host, ",")[0])

	rpID = host
	if h, _, err := net.SplitHostPort(host); err == nil {
		rpID = h
	}

	return strings.Trim(rpID, "[]"), logger.JoinStrings(scheme, "://", host)
}

// HandleLoginPasskeyOptions starts the passkey step of a login
// (/login/2fa/passkey/options): the challenge and the account's passkeys.
func HandleLoginPasskeyOptions(c *gin.Context) {
	twoFactorLogins.Lock()
	defer twoFactorLogins.Unlock()

	_, l := twoFactorLoginOf(c)
	if l == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": t("Login expired. Sign in again.")})

		return
	}

	keys := database.UserPasskeys(&l.userID)
	allow := make([]gin.H, 0, len(keys))

	for i := range keys {
		allow = append(allow, gin.H{"type": "public-key", "id": keys[i].CredentialID})
	}

	l.challenge = twofactor.NewChallenge()

	rpID, _ := passkeyRP(c)

	c.JSON(http.StatusOK, gin.H{
		"challenge":        twofactor.B64.EncodeToString(l.challenge),
		"rpId":             rpID,
		"allowCredentials": allow,
		"userVerification": "preferred",
		"timeout":          60000,
	})
}

// passkeyAnswer is what the page's script sends from the browser's
// credential (base64url).
type passkeyAnswer struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
	PublicKey         string `json:"publicKey"`
	Alg               int    `json:"alg"`
	Name              string `json:"name"`
}

func (a *passkeyAnswer) decode(s string) []byte {
	b, err := twofactor.B64.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		b, _ = base64.StdEncoding.DecodeString(s)
	}

	return b
}

// HandleLoginPasskey finishes a login with a passkey (/login/2fa/passkey).
func HandleLoginPasskey(c *gin.Context) {
	twoFactorLogins.Lock()
	defer twoFactorLogins.Unlock()

	token, l := twoFactorLoginOf(c)
	if l == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": t("Login expired. Sign in again.")})

		return
	}

	var a passkeyAnswer

	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)).
		Decode(&a); err != nil ||
		l.challenge == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("The passkey wasn't accepted.")})

		return
	}

	challenge := l.challenge

	l.challenge = nil

	if !usePasskey(c, &l.userID, challenge, &a) {
		ended := twoFactorFailed(c, token, l)
		c.JSON(
			http.StatusUnauthorized,
			gin.H{"error": t("The passkey wasn't accepted."), "restart": ended},
		)

		return
	}

	endTwoFactorLogin(c, token)
	c.JSON(http.StatusOK, gin.H{"redirect": finishLogin(c, l.acc, l.remember, l.temporary)})
}

// usePasskey checks a passkey's answer to challenge against the account's
// passkeys and records its use.
func usePasskey(c *gin.Context, userID *uint, challenge []byte, a *passkeyAnswer) bool {
	keys := database.UserPasskeys(userID)
	rpID, origin := passkeyRP(c)

	for i := range keys {
		k := &keys[i]
		if k.CredentialID != strings.TrimRight(a.ID, "=") {
			continue
		}

		count, err := twofactor.VerifyLogin(
			rpID,
			origin,
			challenge,
			&twofactor.Passkey{
				ID:        a.decode(k.CredentialID),
				PublicKey: k.PublicKey,
				Alg:       k.Alg,
				SignCount: k.SignCount,
			},
			a.decode(a.ClientDataJSON),
			a.decode(a.AuthenticatorData),
			a.decode(a.Signature),
		)
		if err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Uint("user", *userID).
				Str("origin", origin).
				Msg("passkey login")

			return false
		}

		return database.UseUserPasskey(&k.ID, &count) == nil
	}

	return false
}

// ---- My Account → Security ----

// accountUserID is the id that keys the logged-in account's second factor.
func accountUserID(c *gin.Context) uint {
	return twoFactorID(&accessOf(c).Name)
}

// checkAccountPassword checks the password of the logged-in account before
// a second factor is turned off or replaced.
func checkAccountPassword(c *gin.Context) bool {
	_, ok := authenticateUser(accessOf(c).Name, c.PostForm("password"))
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": t("The password is wrong.")})
	}

	return ok
}

// twoFactorChanged ends the setup requirement of the account's sessions
// once it has a second factor; without one the recovery codes go.
func twoFactorChanged(c *gin.Context, userID *uint) {
	if database.HasTwoFactor(userID) {
		sessionStore.clearTwoFactorSetup(accessOf(c).Name)

		return
	}

	_ = database.SetUserRecoveryCodes(userID, nil)
}

// newRecoveryCodes replaces the account's recovery codes and returns them.
func newRecoveryCodes(userID *uint) ([]string, error) {
	codes, hashes := twofactor.NewRecoveryCodes(recoveryCodeKeep)

	return codes, database.SetUserRecoveryCodes(userID, hashes)
}

// HandleAccountTOTPStart is a new secret for the authenticator app and its
// QR code (/account/2fa/totp/start); nothing is stored yet.
func HandleAccountTOTPStart(c *gin.Context) {
	if accountUserID(c) == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Not logged in.")})

		return
	}

	secret := twofactor.NewSecret()
	uri := twofactor.URI(twoFactorIssuer, accessOf(c).Name, secret)

	code, err := qr.Encode(uri, qr.M)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	code.Scale = 6

	c.JSON(http.StatusOK, gin.H{
		"secret": secret,
		"uri":    uri,
		"qr": logger.JoinStrings(
			"data:image/png;base64,",
			base64.StdEncoding.EncodeToString(code.PNG()),
		),
	})
}

// HandleAccountTOTPConfirm turns the authenticator app on once a code of
// the new secret checks out (/account/2fa/totp/confirm: secret, code). The
// first second factor brings new recovery codes.
func HandleAccountTOTPConfirm(c *gin.Context) {
	id := accountUserID(c)
	secret := strings.TrimSpace(c.PostForm("secret"))

	step, ok := twofactor.Verify(secret, c.PostForm("code"), time.Now(), 0)
	if id == 0 || len(secret) < 16 || !ok {
		c.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": t(
					"The code is wrong. Check the time of your phone and try the next code.",
				),
			},
		)

		return
	}

	first := !database.HasTwoFactor(&id)

	if err := database.SetUserTOTP(&id, &secret); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	_ = database.SetUserTOTPStep(&id, &step)

	var codes []string

	if first || len(database.GetUserTwoFactor(&id).Recovery()) == 0 {
		codes, _ = newRecoveryCodes(&id)
	}

	twoFactorChanged(c, &id)
	c.JSON(http.StatusOK, gin.H{"ok": true, "codes": codes})
}

// HandleAccountTOTPDisable turns the authenticator app off
// (/account/2fa/totp/disable: password).
func HandleAccountTOTPDisable(c *gin.Context) {
	id := accountUserID(c)
	if id == 0 || !checkAccountPassword(c) {
		return
	}

	if err := database.SetUserTOTP(&id, new("")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	twoFactorChanged(c, &id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleAccountRecoveryCodes makes new recovery codes; the old ones stop
// working (/account/2fa/recovery: password).
func HandleAccountRecoveryCodes(c *gin.Context) {
	id := accountUserID(c)
	if id == 0 || !checkAccountPassword(c) {
		return
	}

	if !database.HasTwoFactor(&id) {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Set up an authenticator app or a passkey first.")},
		)

		return
	}

	codes, err := newRecoveryCodes(&id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "codes": codes})
}

// passkeyRegistrations are the challenges of passkeys being added, by
// account id.
var passkeyRegistrations = struct {
	sync.Mutex
	m map[uint]passkeyChallenge
}{m: make(map[uint]passkeyChallenge)}

type passkeyChallenge struct {
	challenge []byte
	expires   time.Time
}

// HandleAccountPasskeyOptions starts adding a passkey
// (/account/2fa/passkey/options).
func HandleAccountPasskeyOptions(c *gin.Context) {
	id := accountUserID(c)
	if id == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Not logged in.")})

		return
	}

	ch := twofactor.NewChallenge()

	passkeyRegistrations.Lock()

	passkeyRegistrations.m[id] = passkeyChallenge{
		challenge: ch,
		expires:   time.Now().Add(twoFactorLife),
	}
	passkeyRegistrations.Unlock()

	keys := database.UserPasskeys(&id)
	exclude := make([]gin.H, 0, len(keys))

	for i := range keys {
		exclude = append(exclude, gin.H{"type": "public-key", "id": keys[i].CredentialID})
	}

	rpID, _ := passkeyRP(c)
	name := accessOf(c).Name

	c.JSON(http.StatusOK, gin.H{
		"challenge": twofactor.B64.EncodeToString(ch),
		"rp":        gin.H{"name": twoFactorIssuer, "id": rpID},
		"user": gin.H{
			"id": twofactor.B64.EncodeToString(
				[]byte(logger.JoinStrings("gmd-", strconv.FormatUint(uint64(id), 10))),
			),
			"name":        name,
			"displayName": name,
		},
		"pubKeyCredParams": []gin.H{
			{"type": "public-key", "alg": twofactor.AlgES256},
			{"type": "public-key", "alg": twofactor.AlgEdDSA},
			{"type": "public-key", "alg": twofactor.AlgRS256},
			{"type": "public-key", "alg": twofactor.AlgPS256},
		},
		"excludeCredentials": exclude,
		"authenticatorSelection": gin.H{
			"residentKey":      "preferred",
			"userVerification": "preferred",
		},
		"attestation": "none",
		"timeout":     60000,
	})
}

// HandleAccountPasskeyAdd stores a new passkey (/account/2fa/passkey).
func HandleAccountPasskeyAdd(c *gin.Context) {
	id := accountUserID(c)

	passkeyRegistrations.Lock()

	reg, ok := passkeyRegistrations.m[id]
	delete(passkeyRegistrations.m, id)
	passkeyRegistrations.Unlock()

	var a passkeyAnswer

	if id == 0 || !ok || time.Now().After(reg.expires) ||
		json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)).Decode(&a) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("The passkey wasn't accepted.")})

		return
	}

	rpID, origin := passkeyRP(c)

	p, err := twofactor.VerifyRegistration(rpID, origin, reg.challenge, a.decode(a.ClientDataJSON),
		a.decode(a.AuthenticatorData), a.decode(a.ID), a.decode(a.PublicKey), a.Alg)
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Uint("user", id).
			Str("origin", origin).
			Msg("passkey registration")
		c.JSON(http.StatusBadRequest, gin.H{"error": t("The passkey wasn't accepted.")})

		return
	}

	// Stored as it is: t() marks a text for the page, not for the database.
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = "Passkey"
	}

	name = string([]rune(name)[:min(len([]rune(name)), 60)])

	first := !database.HasTwoFactor(&id)

	if err := database.AddUserPasskey(&database.UserPasskey{
		UserID: id, Name: name, CredentialID: twofactor.B64.EncodeToString(p.ID),
		PublicKey: p.PublicKey, Alg: p.Alg, SignCount: p.SignCount,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	var codes []string

	if first || len(database.GetUserTwoFactor(&id).Recovery()) == 0 {
		codes, _ = newRecoveryCodes(&id)
	}

	twoFactorChanged(c, &id)
	c.JSON(http.StatusOK, gin.H{"ok": true, "codes": codes})
}

// HandleAccountPasskeyDelete removes a passkey (/account/2fa/passkey/delete:
// id, password).
func HandleAccountPasskeyDelete(c *gin.Context) {
	id := accountUserID(c)
	if id == 0 || !checkAccountPassword(c) {
		return
	}

	key := uint(logger.StringToInt(c.PostForm("id")))
	if err := database.DeleteUserPasskey(&id, &key); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	twoFactorChanged(c, &id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleUserTwoFactorReset removes an account's second factor
// (/admin/users/2fa-reset): for one who lost the phone and the codes.
func HandleUserTwoFactorReset(c *gin.Context) {
	id := uint(logger.StringToInt(c.PostForm("id")))

	u, err := database.GetUserByID(&id)
	if err != nil || u.ID == 0 {
		usersReply(c, nil, "The account no longer exists.", "warning")

		return
	}

	if err := database.DeleteUserTwoFactor(&id); err != nil {
		usersReply(c, nil, logger.JoinStrings("Not reset: ", err.Error()), "danger")

		return
	}

	logger.Logtype("info", 0).
		Str("user", u.Username).
		Str("by", accessOf(c).Name).
		Msg("two-factor login reset")
	usersReply(
		c,
		nil,
		logger.JoinStrings(
			"Two-factor login of ",
			u.Username,
			" removed: it signs in with the password alone.",
		),
		"success",
	)
}

// renderAccountSecurity is the Security tab of My Account: the
// authenticator app, the recovery codes and the passkeys.
func renderAccountSecurity(c *gin.Context) gomponents.Node {
	id := accountUserID(c)
	if id == 0 {
		return nil
	}

	second := database.GetUserTwoFactor(&id)
	keys := database.UserPasskeys(&id)
	left := len(second.Recovery())
	on := second.TOTPSecret != "" || len(keys) > 0

	status := renderAlert(
		t("Two-factor login is off: your password alone signs you in."),
		"secondary",
	)
	if on {
		status = renderAlert(
			t(
				"Two-factor login is on: after the password you confirm with your authenticator app or a passkey.",
			),
			"success",
		)
	} else if c.Query("need2fa") == "1" || twoFactorSetupNeeded(accessOf(c)) {
		status = renderAlert(
			t(
				"This server requires a second login factor: set up an authenticator app or a passkey to continue.",
			),
			"warning",
		)
	}

	keyRows := make([]gomponents.Node, 0, len(keys))
	for i := range keys {
		k := &keys[i]

		keyRows = append(keyRows, html.Li(
			html.Class("list-group-item d-flex align-items-center gap-2"),
			html.I(html.Class("fa-solid fa-fingerprint text-muted")),
			html.Div(
				html.Class("flex-grow-1"),
				html.Div(gomponents.Text(k.Name)),
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						tf(
							"Added %s · last used %s",
							shortTime(k.CreatedAt),
							orDash(shortTime(k.LastUsed)),
						),
					),
				),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-danger"),
				gomponents.Attr(
					"onclick",
					logger.JoinStrings(
						"tfPasskeyDelete(",
						strconv.FormatUint(uint64(k.ID), 10),
						")",
					),
				),
				html.I(html.Class("fa-solid fa-trash me-1")),
				gomponents.Text(t("Remove")),
			),
		))
	}

	app := html.Div(
		html.ID("tfAppSetup"),
		html.Button(
			html.Type(
				"button",
			),
			html.Class("btn btn-primary"),
			gomponents.Attr("onclick", "tfAppStart()"),
			html.I(
				html.Class("fa-solid fa-mobile-screen me-1"),
			),
			gomponents.Text(t("Set up an authenticator app")),
		),
	)
	if second.TOTPSecret != "" {
		app = html.Div(
			html.P(
				html.I(html.Class("fa-solid fa-circle-check text-success me-1")),
				gomponents.Text(t("Your authenticator app is set up.")),
			),
			html.Button(
				html.Type(
					"button",
				),
				html.Class("btn btn-outline-danger"),
				gomponents.Attr("onclick", "tfAppDisable()"),
				gomponents.Text(t("Turn the authenticator app off")),
			),
		)
	}

	return html.Div(
		gomponents.Raw(status),
		html.Div(html.ID("tfCodes")),
		html.Div(html.Class("card mb-3"), html.Div(
			html.Class("card-body"),
			html.H5(
				html.Class("card-title"),
				html.I(html.Class("fa-solid fa-mobile-screen me-2")),
				gomponents.Text(t("Authenticator app")),
			),
			html.P(
				html.Class("text-muted small"),
				gomponents.Text(
					t(
						"An app such as Aegis, Google Authenticator, Microsoft Authenticator or 1Password shows a new six-digit code every 30 seconds; the login asks for it after the password.",
					),
				),
			),
			app,
		)),
		html.Div(html.Class("card mb-3"), html.Div(
			html.Class("card-body"),
			html.H5(
				html.Class("card-title"),
				html.I(html.Class("fa-solid fa-fingerprint me-2")),
				gomponents.Text(t("Passkeys")),
			),
			html.P(
				html.Class("text-muted small"),
				gomponents.Text(
					t(
						"A passkey confirms the login with your fingerprint, face, screen lock or a security key. It works on the address it was added on, over HTTPS.",
					),
				),
			),
			gomponents.If(
				len(keyRows) > 0,
				html.Ul(html.Class("list-group mb-3"), gomponents.Group(keyRows)),
			),
			html.Div(
				html.Class("input-group"),
				html.Style("max-width:28rem"),
				html.Input(
					html.Class("form-control"),
					html.ID("tfPasskeyName"),
					html.MaxLength("60"),
					html.Placeholder(
						t("Name, e.g. phone or laptop"),
					),
					gomponents.Attr("aria-label", t("Name of the passkey")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-primary"),
					gomponents.Attr("onclick", "tfPasskeyAdd()"),
					html.I(
						html.Class("fa-solid fa-plus me-1"),
					),
					gomponents.Text(t("Add a passkey")),
				),
			),
		)),
		gomponents.If(on, html.Div(html.Class("card mb-3"), html.Div(
			html.Class("card-body"),
			html.H5(
				html.Class("card-title"),
				html.I(html.Class("fa-solid fa-life-ring me-2")),
				gomponents.Text(t("Recovery codes")),
			),
			html.P(
				html.Class("text-muted small"),
				gomponents.Text(
					t(
						"Each code signs you in once instead of the app or passkey, if you lose them. Keep them somewhere safe.",
					),
				),
			),
			html.P(gomponents.Text(tf("%d of %d codes left.", left, recoveryCodeKeep))),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-primary"),
				gomponents.Attr("onclick", "tfNewCodes()"),
				gomponents.Text(t("Make new recovery codes")),
			),
		))),
		html.Script(gomponents.Raw(logger.JoinStrings(
			"var tfCsrf = ",
			jsString(getCSRFToken(c)),
			", tfNoPasskey = ",
			jsString(t("This browser can't use passkeys here (they need HTTPS).")),
			", tfFailed = ",
			jsString(t("The passkey wasn't accepted.")),
			";\n",
			passkeyJS,
			twoFactorAccountJS,
		))),
	)
}

// passkeyJS turns the server's options (base64url) into the browser's and
// the credential back into JSON.
const passkeyJS = `
function pkB64(buf) { var s = ''; new Uint8Array(buf).forEach(function (b) { s += String.fromCharCode(b); }); return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); }
function pkBuf(s) { s = s.replace(/-/g, '+').replace(/_/g, '/'); while (s.length % 4) { s += '='; } var b = atob(s), a = new Uint8Array(b.length); for (var i = 0; i < b.length; i++) { a[i] = b.charCodeAt(i); } return a.buffer; }
function pkCan() { return !!(window.PublicKeyCredential && navigator.credentials && window.isSecureContext); }
function pkList(l) { return (l || []).map(function (c) { return { type: c.type, id: pkBuf(c.id) }; }); }
`

const twoFactorLoginJS = `
(function () {
	var btn = document.getElementById('tfPasskey'), err = document.getElementById('tfError');
	var fail = function (m) { err.textContent = m; err.classList.remove('d-none'); btn.disabled = false; };
	var go = function () {
		if (!pkCan()) { fail(tfNoPasskey); return; }
		btn.disabled = true;
		fetch('/login/2fa/passkey/options', { method: 'POST', credentials: 'same-origin' })
			.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error); } return j; }); })
			.then(function (o) {
				o.challenge = pkBuf(o.challenge);
				o.allowCredentials = pkList(o.allowCredentials);
				return navigator.credentials.get({ publicKey: o });
			})
			.then(function (cred) {
				var r = cred.response;
				return fetch('/login/2fa/passkey', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({ id: pkB64(cred.rawId), clientDataJSON: pkB64(r.clientDataJSON), authenticatorData: pkB64(r.authenticatorData), signature: pkB64(r.signature) }) });
			})
			.then(function (r) { return r.json().then(function (j) { if (!r.ok) { if (j.restart) { location.href = '/login'; } throw new Error(j.error); } return j; }); })
			.then(function (j) { location.href = j.redirect || '/'; })
			.catch(function (e) { fail(e && e.name === 'NotAllowedError' ? tfFailed : (e.message || tfFailed)); });
	};
	btn.addEventListener('click', go);
	if (pkCan() && !document.getElementById('tfCode')) { go(); }
})();
`

const twoFactorAccountJS = `
function tfPost(url, data) {
	return fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': tfCsrf }, body: new URLSearchParams(data || {}) })
		.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); });
}
function tfErr(e) { alert(e.message || e); }
function tfEsc(s) { var d = document.createElement('div'); d.textContent = s; return d.innerHTML; }
// tfShowCodes shows new recovery codes once, then reloads on "Done".
function tfShowCodes(codes) {
	if (!codes || !codes.length) { location.reload(); return; }
	var box = document.getElementById('tfCodes');
	box.innerHTML = '<div class="alert alert-warning"><h5 class="alert-heading">' + tfEsc(_t('Your recovery codes')) + '</h5><p>' +
		tfEsc(_t('Each code signs you in once if you lose your app or passkey. They are shown only now: save or print them.')) + '</p>' +
		'<pre class="fs-5 mb-3 user-select-all">' + codes.map(tfEsc).join('\n') + '</pre>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary me-2 tf-copy"><i class="fa-regular fa-copy me-1"></i>' + tfEsc(_t('Copy')) + '</button>' +
		'<button type="button" class="btn btn-sm btn-outline-secondary me-2 tf-dl"><i class="fa-solid fa-download me-1"></i>' + tfEsc(_t('Download')) + '</button>' +
		'<button type="button" class="btn btn-sm btn-primary tf-done">' + tfEsc(_t('Done')) + '</button></div>';
	var text = codes.join('\n') + '\n';
	box.querySelector('.tf-copy').onclick = function () { navigator.clipboard.writeText(text); };
	box.querySelector('.tf-dl').onclick = function () {
		var a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }));
		a.download = 'recovery-codes.txt';
		a.click();
	};
	box.querySelector('.tf-done').onclick = function () { location.reload(); };
	box.scrollIntoView({ behavior: 'smooth' });
}
function tfAppStart() {
	tfPost('/account/2fa/totp/start').then(function (j) {
		var box = document.getElementById('tfAppSetup');
		box.innerHTML = '<ol class="mb-3"><li>' + tfEsc(_t('Scan the QR code with your authenticator app.')) + '</li><li>' + tfEsc(_t('Enter the six-digit code it shows.')) + '</li></ol>' +
			'<img class="border rounded bg-white p-2 mb-2" width="200" height="200" alt="QR code">' +
			'<div class="small text-muted mb-3">' + tfEsc(_t('Or enter this key by hand:')) + ' <code class="user-select-all"></code></div>' +
			'<div class="input-group mb-2" style="max-width:20rem"><input class="form-control" inputmode="numeric" autocomplete="one-time-code" maxlength="6" placeholder="123456" aria-label="' + tfEsc(_t('Code')) + '">' +
			'<button type="button" class="btn btn-primary">' + tfEsc(_t('Turn on')) + '</button></div>';
		box.querySelector('img').src = j.qr;
		box.querySelector('code').textContent = j.secret.replace(/(.{4})/g, '$1 ').trim();
		var input = box.querySelector('input');
		var confirm = function () {
			tfPost('/account/2fa/totp/confirm', { secret: j.secret, code: input.value }).then(function (r) { tfShowCodes(r.codes); }).catch(tfErr);
		};
		box.querySelector('button').onclick = confirm;
		input.addEventListener('keydown', function (e) { if (e.key === 'Enter') { confirm(); } });
		input.focus();
	}).catch(tfErr);
}
function tfPassword(title, then) {
	var pw = prompt(title + '\n\n' + _t('Your password:'));
	if (pw) { then(pw); }
}
function tfAppDisable() {
	tfPassword(_t('Turn the authenticator app off'), function (pw) { tfPost('/account/2fa/totp/disable', { password: pw }).then(function () { location.reload(); }).catch(tfErr); });
}
function tfNewCodes() {
	tfPassword(_t('Make new recovery codes'), function (pw) { tfPost('/account/2fa/recovery', { password: pw }).then(function (j) { tfShowCodes(j.codes); }).catch(tfErr); });
}
function tfPasskeyDelete(id) {
	tfPassword(_t('Remove the passkey'), function (pw) { tfPost('/account/2fa/passkey/delete', { id: id, password: pw }).then(function () { location.reload(); }).catch(tfErr); });
}
function tfPasskeyAdd() {
	if (!pkCan()) { alert(tfNoPasskey); return; }
	var name = document.getElementById('tfPasskeyName').value;
	tfPost('/account/2fa/passkey/options').then(function (o) {
		o.challenge = pkBuf(o.challenge);
		o.user.id = pkBuf(o.user.id);
		o.excludeCredentials = pkList(o.excludeCredentials);
		return navigator.credentials.create({ publicKey: o });
	}).then(function (cred) {
		var r = cred.response;
		if (!r.getPublicKey || !r.getAuthenticatorData) { throw new Error(tfNoPasskey); }
		return fetch('/account/2fa/passkey', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': tfCsrf, 'Content-Type': 'application/json' },
			body: JSON.stringify({ id: pkB64(cred.rawId), clientDataJSON: pkB64(r.clientDataJSON), authenticatorData: pkB64(r.getAuthenticatorData()),
				publicKey: pkB64(r.getPublicKey()), alg: r.getPublicKeyAlgorithm(), name: name }) })
			.then(function (x) { return x.json().then(function (j) { if (!x.ok) { throw new Error(j.error); } return j; }); });
	}).then(function (j) { tfShowCodes(j.codes); })
		.catch(function (e) { alert(e && e.name === 'NotAllowedError' ? tfFailed : (e.message || tfFailed)); });
}
`
