package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// SessionStore holds active sessions.
type SessionStore struct {
	sessions map[string]*Session
	mutex    sync.RWMutex
}

// Session represents a user session.
type Session struct {
	ID        string
	CreatedAt time.Time
	ExpiresAt time.Time
	UserID    string
	Role      string   // database.Role*
	Groups    []string // media configs a non-admin may see
	Features  []string // database.Feature* of a non-admin
	CSRFToken string
	// WizardDismissed tracks whether this session has already been sent to (or
	// dismissed) the setup wizard, so the dashboard doesn't redirect to it on
	// every load while the config still looks untouched.
	WizardDismissed bool
}

var sessionStore = &SessionStore{
	sessions: make(map[string]*Session),
}

// generateSessionID creates a cryptographically secure session ID.
func generateSessionID() string {
	return generateSecureToken(SessionIDLength)
}

// generateCSRFToken creates a CSRF token for the session.
func generateCSRFToken() string {
	return generateSecureToken(CSRFTokenLength)
}

// generateSecureToken creates a cryptographically secure token of specified length.
func generateSecureToken(length int) string {
	bytes := make([]byte, length)
	rand.Read(bytes)

	return hex.EncodeToString(bytes)
}

// access is what the session's account may do.
func (s *Session) access() *userAccess {
	return &userAccess{Name: s.UserID, Role: s.Role, Groups: s.Groups, Features: s.Features}
}

// createSession creates a new session for the account. An empty csrfToken
// gets a random one.
func (ss *SessionStore) createSession(acc *userAccess, csrfToken string) *Session {
	ss.mutex.Lock()
	defer ss.mutex.Unlock()

	sessionID := generateSessionID()

	if csrfToken == "" {
		csrfToken = generateCSRFToken()
	}

	session := &Session{
		ID:        sessionID,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(SessionDuration),
		UserID:    acc.Name,
		Role:      acc.Role,
		Groups:    acc.Groups,
		Features:  acc.Features,
		CSRFToken: csrfToken,
	}

	ss.sessions[sessionID] = session

	return session
}

// getSession retrieves a session by ID. Expired sessions are removed under
// the write lock - deleting while holding only RLock races with concurrent
// readers and crashes with "concurrent map read and map write".
func (ss *SessionStore) getSession(sessionID string) (*Session, bool) {
	ss.mutex.RLock()

	session, exists := ss.sessions[sessionID]
	ss.mutex.RUnlock()

	if !exists {
		return nil, false
	}

	if !time.Now().After(session.ExpiresAt) {
		return session, true
	}

	ss.mutex.Lock()

	if cur, ok := ss.sessions[sessionID]; ok && time.Now().After(cur.ExpiresAt) {
		delete(ss.sessions, sessionID)
	}

	ss.mutex.Unlock()

	return nil, false
}

// deleteSession removes a session.
func (ss *SessionStore) deleteSession(sessionID string) {
	ss.mutex.Lock()
	defer ss.mutex.Unlock()

	delete(ss.sessions, sessionID)
}

// deleteUserSessions ends every session of an account (deleted, changed or
// given a new password); its next request goes to the login page.
func (ss *SessionStore) deleteUserSessions(name string) {
	ss.mutex.Lock()
	defer ss.mutex.Unlock()

	for id, s := range ss.sessions {
		if strings.EqualFold(s.UserID, name) {
			delete(ss.sessions, id)
		}
	}
}

// markWizardDismissed flags a session so the dashboard stops auto-redirecting
// it to the setup wizard.
func (ss *SessionStore) markWizardDismissed(sessionID string) {
	ss.mutex.Lock()
	defer ss.mutex.Unlock()

	if session, exists := ss.sessions[sessionID]; exists {
		session.WizardDismissed = true
	}
}

// cleanupExpiredSessions removes expired sessions.
func (ss *SessionStore) cleanupExpiredSessions() {
	ss.mutex.Lock()
	defer ss.mutex.Unlock()

	now := time.Now()
	for id, session := range ss.sessions {
		if now.After(session.ExpiresAt) {
			delete(ss.sessions, id)
		}
	}
}

// Default authentication constants.
const (
	DefaultUsername = "admin"
	DefaultPassword = "admin"
	SessionDuration = 24 * time.Hour
	CSRFTokenLength = 16
	SessionIDLength = 32
	csrfCookieName  = "csrf_token"
	// WebAPIKeyLength is the byte length used for admin-generated (not
	// user-typed) WebAPIKey values - see HandleGenerateAPIKey.
	WebAPIKeyLength = 32
)

// HandleGenerateAPIKey returns a fresh, cryptographically random API key as
// plain text for the admin to review before saving. It deliberately does
// NOT write it into config itself - WebAPIKey also doubles as the web UI's
// login password (see config/types.go's own doc comment on that field), so
// silently replacing it here would invalidate the admin's own session's
// expectations and every existing external API integration without any
// confirmation. The admin still has to paste it into the General config
// form's existing WebAPIKey field and click Save, exactly as if they'd
// typed a new value by hand.
func HandleGenerateAPIKey(c *gin.Context) {
	c.Header("Content-Type", "text/plain")
	c.String(http.StatusOK, generateSecureToken(WebAPIKeyLength))
}

// renderGenerateAPIKeyButton is the API key field's button that fills it
// (window.gmdGenerateApiKey, see dbtable_page.go's adminJavaScript) with a
// fresh value from HandleGenerateAPIKey. The form still has to be saved.
func renderGenerateAPIKeyButton(fieldName string) gomponents.Node {
	return html.Button(
		html.Class("btn btn-outline-secondary"),
		html.Type("button"),
		html.Title("Fill in a random key; remember to save afterwards"),
		html.I(html.Class("fa-solid fa-dice me-1")),
		gomponents.Text("Generate"),
		gomponents.Attr("onclick", "gmdGenerateApiKey("+string(jsonValue(fieldName))+")"),
	)
}

// dummyPasswordHash is checked for unknown user names, so a login takes as
// long whether the name exists or not.
var dummyPasswordHash = sync.OnceValue(func() string {
	// Not HashPassword: the rules don't matter here and could refuse it.
	h, _ := bcrypt.GenerateFromPassword([]byte("no-such-user-password"), bcrypt.DefaultCost)
	return string(h)
})

// authenticateUser checks the credentials: the built-in admin (admin + web
// API key), else an account of the users table.
func authenticateUser(username, password string) (*userAccess, bool) {
	if subtle.ConstantTimeCompare([]byte(username), []byte(DefaultUsername)) == 1 {
		if subtle.ConstantTimeCompare([]byte(password), []byte(webPassword())) == 1 {
			return adminAccess, true
		}

		return nil, false
	}

	u, err := database.GetUserByName(&username)
	if err != nil || u.ID == 0 || u.Role == database.RolePending {
		database.CheckPassword(dummyPasswordHash(), password)

		return nil, false
	}

	if !database.CheckPassword(u.PasswordHash, password) {
		return nil, false
	}

	database.TouchUserLogin(&u.ID)

	return accessOfUser(u), true
}

// accessOfUser is the access of an account.
func accessOfUser(u *database.User) *userAccess {
	acc := &userAccess{
		Name:     u.Username,
		Role:     u.Role,
		Groups:   u.Groups(),
		Features: u.FeatureList(),
	}

	if !acc.Admin() {
		acc.setAgeLimit()
	}

	return acc
}

// homePath is where an account lands after login: the dashboard for
// admins, the Library for everyone else.
func homePath(acc *userAccess) string {
	if acc.Admin() && !acc.App {
		return "/api/admin"
	}

	// An account without Library groups starts on Photos or Games.
	if !acc.Admin() &&
		!slices.ContainsFunc(
			libraryGroups(),
			func(g libGroup) bool { return acc.AllowsGroup(g.Name) },
		) {
		switch {
		case len(photoGroups(acc)) > 0:
			return "/api/admin/photos"
		case len(gameGroups(acc)) > 0:
			return "/api/admin/games"
		}
	}

	return "/api/admin/library"
}

// requireAuth checks for a valid session and stores it in the context. It
// aborts the request on failure and never calls c.Next() itself - the
// handler chain must only run after protectAdminRoutes has also passed the
// CSRF check.
func requireAuth(c *gin.Context) {
	var (
		session *Session
		exists  bool
	)

	if sessionCookie, err := c.Cookie("session_id"); err == nil {
		session, exists = sessionStore.getSession(sessionCookie)
	}

	if !exists {
		session, exists = restoreRememberedSession(c)
	}

	if !exists {
		redirectToLogin(c)

		return
	}

	c.Set("session", session)
	c.Set("csrf_token", session.CSRFToken)

	// The readable csrf_token cookie lets the shared admin JS (see page() in
	// page_frame.go) attach the token to every htmx/fetch/jQuery request.
	// A cross-site attacker can't read it, and requireCSRF still compares
	// against the server-side session copy.
	if v, err := c.Cookie(csrfCookieName); err != nil || v != session.CSRFToken {
		setCSRFCookie(c, session.CSRFToken, int(SessionDuration.Seconds()))
	}
}

// requireCSRF checks the CSRF token for state-changing requests. It aborts on
// rejection and never calls c.Next() itself.
func requireCSRF(c *gin.Context) {
	if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead ||
		c.Request.Method == http.MethodOptions {
		return
	}

	session, exists := c.Get("session")
	if !exists {
		sendUnauthorized(c, "No session found")
		c.Abort()

		return
	}

	sessionObj, ok := session.(*Session)
	if !ok || sessionObj.CSRFToken == "" {
		sendUnauthorized(c, "No session found")
		c.Abort()

		return
	}

	csrfToken := c.GetHeader("X-CSRF-Token")
	if csrfToken == "" {
		csrfToken = c.PostForm("csrf_token")
	}

	if subtle.ConstantTimeCompare([]byte(csrfToken), []byte(sessionObj.CSRFToken)) == 1 {
		return
	}

	sendForbidden(c, "Invalid CSRF token")
	c.Abort()
}

// setCSRFCookie writes the JS-readable CSRF cookie (not HttpOnly on purpose).
func setCSRFCookie(c *gin.Context, token string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(csrfCookieName, token, maxAge, "/", "", requestIsHTTPS(c), false)
}

// redirectToLogin redirects user to login page.
func redirectToLogin(c *gin.Context) {
	// Only reached when no session could be restored, so a remember-me
	// cookie still present is invalid or expired.
	setSessionCookie(c, "", -1)
	setRememberCookie(c, "", -1)
	setCSRFCookie(c, "", -1)

	// Check if this is a web page request that should redirect to login
	// Admin and manage pages should redirect, not return JSON
	if strings.HasPrefix(c.Request.URL.Path, "/api/admin") ||
		strings.HasPrefix(c.Request.URL.Path, "/api/manage") ||
		!strings.HasPrefix(c.Request.URL.Path, "/api/") {
		// For web page requests, redirect to login page
		c.Redirect(http.StatusFound, "/api/login")
		c.Abort()

		return
	}

	// For other API requests (JSON endpoints), return JSON error
	sendUnauthorized(c, "Authentication required")
	c.Abort()
}

// loginPage renders the enhanced login form using AdminKit layout.
func loginPage(c *gin.Context) {
	// Check if already logged in
	if sessionCookie, err := c.Cookie("session_id"); err == nil {
		if _, exists := sessionStore.getSession(sessionCookie); exists {
			c.Redirect(http.StatusFound, "/api/admin")

			return
		}
	}

	if _, ok := restoreRememberedSession(c); ok {
		c.Redirect(http.StatusFound, "/api/admin")

		return
	}

	// The error comes in the URL: only the known ones are translated.
	errorMsg := c.Query("error")
	if errorMsg == "Invalid credentials" ||
		errorMsg == "Too many failed attempts. Try again later" {
		errorMsg = t(errorMsg)
	}

	page := html.Doctype(
		html.HTML(
			html.Lang("en"),
			gomponents.Attr("data-gmd-theme-default", "auto"),
			html.Head(
				html.Meta(html.Charset("utf-8")),
				html.Meta(
					html.Name("viewport"),
					html.Content("width=device-width, initial-scale=1, shrink-to-fit=no"),
				),
				html.TitleEl(gomponents.Text(tf("%s - Sign In", brandFullName()))),
				faviconLinks(),
				// AdminKit (Bootstrap, Font Awesome, Inter) and the color mode
				// of this browser, like every page; nothing from other sites.
				themeHead(),
				html.StyleEl(gomponents.Raw(`
					.logo-icon {
						width: 64px;
						height: 64px;
						border-radius: 16px;
						margin: 0 auto 1rem;
						overflow: hidden;
						box-shadow: 0 4px 12px rgba(59, 125, 221, 0.3);
					}
					.logo-icon img { width: 100%; height: 100%; object-fit: cover; display: block; }
				`)),
			),
			html.Body(
				// Bootstrap (the alert's close button); cached for the pages after.
				html.Script(html.Src("/static/js/app.js")),
				html.Main(
					html.Class("d-flex w-100 h-100"),
					html.Div(
						html.Class("container d-flex flex-column"),
						html.Div(
							html.Class("row vh-100"),
							html.Div(
								html.Class(
									"col-sm-10 col-md-8 col-lg-6 col-xl-5 mx-auto d-table h-100",
								),
								html.Div(
									html.Class("d-table-cell align-middle"),

									// Header section
									html.Div(
										html.Class("text-center mt-4"),
										html.Div(
											html.Class("logo-icon"),
											html.Img(
												html.Src(brandIconURL("192x192")),
												html.Alt(brandFullName()),
											),
										),
										html.H1(
											html.Class("h2"),
											gomponents.Text(t("Welcome back!")),
										),
										html.P(
											html.Class("lead"),
											gomponents.Text(tf("Sign in to %s", brandFullName())),
										),
									),

									// Card section
									html.Div(
										html.Class("card"),
										html.Div(
											html.Class("card-body"),
											html.Div(
												html.Class("m-sm-3"),
												// Error message
												gomponents.If(
													errorMsg != "",
													createAlert(errorMsg, "danger"),
												),
												gomponents.If(
													c.Query("info") == "reset",
													createAlert(
														t(
															"If the account has a mail address, a temporary password is on its way. It works for one hour.",
														),
														"info",
													),
												),
												// Login form
												html.Form(
													html.Method("POST"),
													html.Action("/api/login"),
													html.ID("loginForm"),

													html.Div(
														html.Class("mb-3"),
														html.Label(
															html.Class("form-label"),
															html.For("username"),
															gomponents.Text(t("Username")),
														),
														html.Input(
															html.Type("text"),
															html.Class(
																"form-control form-control-lg",
															),
															html.Name("username"),
															html.ID("username"),
															html.Placeholder(
																t("Enter your username"),
															),
															html.Required(),
															gomponents.Attr(
																"autocomplete",
																"username",
															),
														),
													),

													html.Div(
														html.Class("mb-3"),
														html.Label(
															html.Class("form-label"),
															html.For("password"),
															gomponents.Text(t("Password")),
														),
														html.Input(
															html.Type("password"),
															html.Class(
																"form-control form-control-lg",
															),
															html.Name("password"),
															html.ID("password"),
															html.Placeholder(
																t("Enter your password"),
															),
															html.Required(),
															gomponents.Attr(
																"autocomplete",
																"current-password",
															),
														),
													),

													html.Div(
														html.Div(
															html.Class(
																"form-check align-items-center",
															),
															html.Input(
																html.ID("rememberMe"),
																html.Type("checkbox"),
																html.Class("form-check-input"),
																html.Name("remember-me"),
																html.Value("remember-me"),
															),
															html.Label(
																html.Class(
																	"form-check-label text-small",
																),
																html.For("rememberMe"),
																gomponents.Text(
																	t("Remember me for 30 days"),
																),
															),
														),
													),
													gomponents.If(resetAvailable(), html.Div(
														html.Class(
															"small mt-2 d-flex justify-content-between",
														),
														html.A(
															html.Href("/api/login/reset"),
															gomponents.Text(t("Forgot password?")),
														),
														gomponents.If(
															registrationAvailable(),
															html.A(
																html.Href("/api/login/register"),
																gomponents.Text(
																	t("Request an account"),
																),
															),
														),
													)),

													html.Div(
														html.Class("d-grid gap-2 mt-3"),
														html.Button(
															html.Type("submit"),
															html.Class("btn btn-lg btn-primary"),
															html.ID("loginBtn"),
															html.Span(
																html.ID("loginText"),
																gomponents.Text(t("Sign in")),
															),
															html.Span(
																html.Class(
																	"spinner-border spinner-border-sm ms-2 d-none",
																),
																html.ID("loginSpinner"),
																html.Role("status"),
																gomponents.Attr(
																	"aria-hidden",
																	"true",
																),
															),
														),
													),
												),
											),
										),
									),

									// Footer link
									html.Div(
										html.Class("text-center mb-3"),
										html.A(
											html.Href(
												"https://github.com/Kellerman81/go_media_downloader",
											),
											html.Target("_blank"),
											html.Rel("noopener noreferrer"),
											html.I(html.Class("fab fa-github me-1")),
											gomponents.Text(t("View on GitHub")),
										),
									),
								),
							),
						),
					),
				),

				html.Script(gomponents.Raw(`
					document.addEventListener('DOMContentLoaded', function() {
						const form = document.getElementById('loginForm');
						const loginBtn = document.getElementById('loginBtn');
						const loginText = document.getElementById('loginText');
						const loginSpinner = document.getElementById('loginSpinner');
						const usernameInput = document.getElementById('username');
						const passwordInput = document.getElementById('password');

						// Focus first input
						usernameInput.focus();

						// Enhanced form submission
						form.addEventListener('submit', function(e) {
							// Add loading state
							loginText.textContent = _t('Signing in...');
							loginSpinner.classList.remove('d-none');
							loginBtn.disabled = true;
						});

						// Enter key navigation
						usernameInput.addEventListener('keypress', function(e) {
							if (e.key === 'Enter') {
								e.preventDefault();
								passwordInput.focus();
							}
						});
					});
				`)),
			),
		),
	)

	c.Header("Content-Type", "text/html; charset=utf-8")

	var buf strings.Builder

	page.Render(&buf)
	c.String(http.StatusOK, buf.String())
}

// handleLogin processes login form submission.
func handleLogin(c *gin.Context) {
	// RemoteIP (the TCP peer) rather than ClientIP: no trusted proxies are
	// configured, so gin would take X-Forwarded-For from anyone and an
	// attacker could rotate it to dodge the limiter.
	ip := c.RemoteIP()

	if wait := loginLimiter.blockedFor(ip, time.Now()); wait > 0 {
		logger.Logtype("warn", 0).
			Str("ip", ip).
			Str("retry_in", wait.Round(time.Second).String()).
			Msg("login blocked after repeated failures")
		c.Redirect(http.StatusFound, "/api/login?error=Too+many+failed+attempts.+Try+again+later")

		return
	}

	username := c.PostForm("username")
	password := c.PostForm("password")

	acc, ok := authenticateUser(username, password)

	// A temporary password from "Forgot password?" becomes the password;
	// My Account then asks for a new one.
	temporary := false
	if !ok && !strings.EqualFold(username, DefaultUsername) {
		if u, err := database.GetUserByName(
			&username,
		); err == nil && u.ID != 0 &&
			u.Role != database.RolePending &&
			useTemporaryPassword(u, password, time.Now()) {
			database.TouchUserLogin(&u.ID)

			acc, ok, temporary = accessOfUser(u), true, true
		}
	}

	if !ok {
		loginLimiter.fail(ip, time.Now())
		c.Redirect(http.StatusFound, "/api/login?error=Invalid+credentials")

		return
	}

	loginLimiter.reset(ip)

	var session *Session

	if key, ok := rememberKeyFor(acc.Name); ok && c.PostForm("remember-me") != "" {
		token := newRememberToken(key, acc.Name, time.Now().Add(RememberDuration))

		session = sessionStore.createSession(acc, rememberCSRFToken(key, token))
		setRememberCookie(c, token, int(RememberDuration.Seconds()))
	} else {
		session = sessionStore.createSession(acc, "")

		setRememberCookie(c, "", -1)
	}

	setSessionCookie(c, session.ID, int(SessionDuration.Seconds()))
	setCSRFCookie(c, session.CSRFToken, int(SessionDuration.Seconds()))

	// The language of its mails while it keeps "lang" on "auto".
	providers.RememberBrowserLang(acc.Name, browserLanguage(c.GetHeader("Accept-Language")))

	home := homePath(acc)
	if appMode(c) {
		home = appHome
	}

	if temporary {
		home = "/api/admin/account?pwreset=1"
	}

	c.Redirect(http.StatusFound, home)
}

// requestIsHTTPS reports whether the client reached us over HTTPS, either
// directly or through a TLS-terminating reverse proxy. Trusting the header
// only ever makes the cookie stricter (Secure), so a forged value can't
// weaken anything for another user.
func requestIsHTTPS(c *gin.Context) bool {
	return c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
}

const (
	loginFreeAttempts = 5
	loginBaseLockout  = 30 * time.Second
	loginMaxLockout   = 15 * time.Minute
	loginMaxTracked   = 10000
)

type loginAttempt struct {
	failures     int
	blockedUntil time.Time
	lastFailure  time.Time
}

// loginRateLimiter tracks failed logins per IP. After loginFreeAttempts
// failures each further failure doubles the lockout, capped at
// loginMaxLockout. Memory is bounded by loginMaxTracked.
type loginRateLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

var loginLimiter = &loginRateLimiter{attempts: make(map[string]*loginAttempt)}

func (l *loginRateLimiter) blockedFor(ip string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	if a, ok := l.attempts[ip]; ok && now.Before(a.blockedUntil) {
		return a.blockedUntil.Sub(now)
	}

	return 0
}

func (l *loginRateLimiter) fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	a, ok := l.attempts[ip]
	if !ok {
		if len(l.attempts) >= loginMaxTracked {
			l.pruneLocked(now)
		}

		if len(l.attempts) >= loginMaxTracked {
			// Still full: everything tracked is actively locked out. Refuse to
			// grow rather than evict a live lockout.
			return
		}

		a = &loginAttempt{}
		l.attempts[ip] = a
	}

	a.failures++

	a.lastFailure = now

	if a.failures < loginFreeAttempts {
		return
	}

	lockout := loginBaseLockout << min(a.failures-loginFreeAttempts, 10)
	if lockout > loginMaxLockout {
		lockout = loginMaxLockout
	}

	a.blockedUntil = now.Add(lockout)
}

func (l *loginRateLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.attempts, ip)
}

// pruneLocked drops entries that are no longer locked out and have been
// quiet for loginMaxLockout. Caller holds l.mu.
func (l *loginRateLimiter) pruneLocked(now time.Time) {
	for ip, a := range l.attempts {
		if now.After(a.blockedUntil) && now.Sub(a.lastFailure) > loginMaxLockout {
			delete(l.attempts, ip)
		}
	}
}

// handleLogout clears session and redirects to login.
func handleLogout(c *gin.Context) {
	if sessionCookie, err := c.Cookie("session_id"); err == nil {
		sessionStore.deleteSession(sessionCookie)
	}

	setSessionCookie(c, "", -1)
	setRememberCookie(c, "", -1)
	setCSRFCookie(c, "", -1)
	c.Redirect(http.StatusFound, "/api/login")
}

// protectAdminRoutes middleware automatically protects admin and manage routes.
// Auth and CSRF both run before c.Next(), so a rejected request never reaches
// the handler.
func protectAdminRoutes(c *gin.Context) {
	path := c.Request.URL.Path

	// YouTube refuses trailer embeds without a Referer (error 153): don't let
	// a stricter browser or proxy default strip the origin.
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")

	// The links in mails from background jobs point here.
	providers.SetPortalURL(adminPageURL(c, ""))

	if setAppMode(c) {
		return
	}

	if (strings.HasPrefix(path, "/api/admin") || strings.HasPrefix(path, "/api/manage")) &&
		path != "/api/login" && path != "/api/logout" {
		requireAuth(c)

		if c.IsAborted() {
			return
		}

		requireCSRF(c)

		if c.IsAborted() {
			return
		}

		authorizeAccount(c)

		if c.IsAborted() {
			return
		}
	}

	c.Next()
}

// NotFoundPage renders a 404 page in AdminKit layout.
func NotFoundPage(c *gin.Context) {
	page := html.Doctype(
		html.HTML(
			html.Lang("en"),
			gomponents.Attr("data-gmd-theme-default", "auto"),
			html.Head(
				html.Meta(html.Charset("utf-8")),
				html.Meta(
					html.Name("viewport"),
					html.Content("width=device-width, initial-scale=1, shrink-to-fit=no"),
				),
				html.TitleEl(gomponents.Text("404 - Page Not Found | "+brandFullName())),
				faviconLinks(),
				// AdminKit and the color mode of this browser, like every page.
				themeHead(),
				html.StyleEl(
					gomponents.Raw(`.display-1 { font-size: 6rem; color: var(--bs-primary); }`),
				),
				brandStyle(),
			),
			html.Body(
				html.Script(html.Src("/static/js/app.js")),
				html.Main(
					html.Class("d-flex w-100 h-100"),
					html.Div(
						html.Class("container d-flex flex-column"),
						html.Div(
							html.Class("row vh-100"),
							html.Div(
								html.Class(
									"col-sm-10 col-md-8 col-lg-6 col-xl-5 mx-auto d-table h-100",
								),
								html.Div(
									html.Class("d-table-cell align-middle"),

									html.Div(
										html.Class("text-center"),
										html.H1(
											html.Class("display-1 fw-bold"),
											gomponents.Text("404"),
										),
										html.P(
											html.Class("h2"),
											gomponents.Text(t("Page not found.")),
										),
										html.P(
											html.Class("lead fw-normal mt-3 mb-4"),
											gomponents.Text(
												t(
													"The page you are looking for might have been removed or is temporarily unavailable.",
												),
											),
										),
										html.A(
											html.Href("/api/admin"),
											html.Class("btn btn-primary btn-lg"),
											html.I(html.Class("fas fa-home me-2")),
											gomponents.Text(t("Return to Home")),
										),
									),
								),
							),
						),
					),
				),
			),
		),
	)

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusNotFound)

	var buf strings.Builder

	page.Render(&buf)
	// Outside the routes with i18nMiddleware: the t() markers are translated here.
	c.Data(
		http.StatusNotFound,
		"text/html; charset=utf-8",
		translateOutput([]byte(buf.String()), requestLanguage(c)),
	)
}

// handleRootRedirect handles root path requests and redirects to admin or login.
func handleRootRedirect(c *gin.Context) {
	// Check if user is already authenticated
	if sessionCookie, err := c.Cookie("session_id"); err == nil {
		if _, exists := sessionStore.getSession(sessionCookie); exists {
			// User is authenticated, redirect to admin panel
			c.Redirect(http.StatusFound, "/api/admin")

			return
		}
	}

	// User is not authenticated, redirect to login page
	c.Redirect(http.StatusFound, "/api/login")
}

// startSessionCleanup starts a goroutine to periodically clean expired sessions.
func startSessionCleanup() {
	go func() {
		defer logger.HandlePanic()

		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()

		for range ticker.C {
			sessionStore.cleanupExpiredSessions()
		}
	}()
}
