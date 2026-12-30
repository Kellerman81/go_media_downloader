package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/twofactor"
	"github.com/gin-gonic/gin"
)

// tfClient is a browser for the 2FA tests: it keeps the cookies.
type tfClient struct {
	t       *testing.T
	r       http.Handler
	cookies map[string]string
}

func (b *tfClient) do(
	method, path, contentType, body string,
	header map[string]string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "media.example.org"
	req.RemoteAddr = "192.0.2.9:1234"
	req.Header.Set("X-Forwarded-Proto", "https")

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	for k, v := range header {
		req.Header.Set(k, v)
	}

	for k, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}

	w := httptest.NewRecorder()
	b.r.ServeHTTP(w, req)

	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}

	return w
}

func (b *tfClient) form(path string, v url.Values) *httptest.ResponseRecorder {
	return b.do(http.MethodPost, path, "application/x-www-form-urlencoded", v.Encode(), nil)
}

func TestTwoFactorLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if err := database.InsertUser(
		&database.User{Username: "anna", Role: database.RoleUser, MediaGroups: "movie_EN"},
		"Secret1234",
	); err != nil {
		t.Fatal(err)
	}

	u, _ := database.GetUserByName(new("anna"))
	t.Cleanup(func() { loginLimiter.reset("192.0.2.9") })

	r := gin.New()
	g := r.Group("")
	g.Use(protectAdminRoutes)
	g.POST("/login", handleLogin)
	g.GET("/login/2fa", HandleLoginTwoFactor)
	g.POST("/login/2fa", HandleLoginTwoFactor)
	g.POST("/login/2fa/passkey/options", HandleLoginPasskeyOptions)
	g.POST("/login/2fa/passkey", HandleLoginPasskey)
	g.GET("/library", func(c *gin.Context) { c.String(http.StatusOK, "library") })
	g.POST("/account/2fa/totp/start", HandleAccountTOTPStart)
	g.POST("/account/2fa/totp/confirm", HandleAccountTOTPConfirm)
	g.POST("/account/2fa/totp/disable", HandleAccountTOTPDisable)

	browser := func() *tfClient { return &tfClient{t: t, r: r, cookies: map[string]string{}} }
	login := func(b *tfClient) string {
		return b.form("/login", url.Values{"username": {"anna"}, "password": {"Secret1234"}}).
			Header().
			Get("Location")
	}

	// Without a second factor the password is enough.
	b := browser()
	if loc := login(b); loc != "/library" || b.cookies["session_id"] == "" {
		t.Fatalf("login without 2FA: %s", loc)
	}

	// Turn the app on from My Account.
	csrf := map[string]string{"X-CSRF-Token": b.cookies[csrfCookieName]}
	w := b.do(http.MethodPost, "/account/2fa/totp/start", "", "", csrf)

	var start struct{ Secret, QR string }
	if err := json.Unmarshal(
		w.Body.Bytes(),
		&start,
	); err != nil || start.Secret == "" ||
		!strings.HasPrefix(start.QR, "data:image/png;base64,") {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}

	code, _ := twofactor.Code(start.Secret, twofactor.Step(time.Now()))
	w = b.do(http.MethodPost, "/account/2fa/totp/confirm", "application/x-www-form-urlencoded",
		url.Values{"secret": {start.Secret}, "code": {code}}.Encode(), csrf)

	var confirm struct{ Codes []string }
	if err := json.Unmarshal(
		w.Body.Bytes(),
		&confirm,
	); err != nil || w.Code != http.StatusOK ||
		len(confirm.Codes) != recoveryCodeKeep {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}

	// Now the password leads to the second step, not to a session.
	b2 := browser()
	if loc := login(
		b2,
	); loc != "/login/2fa" || b2.cookies["session_id"] != "" ||
		b2.cookies[twoFactorCookie] == "" {
		t.Fatalf("login with 2FA: %s %v", loc, b2.cookies)
	}

	if w := b2.do(
		http.MethodGet,
		"/login/2fa",
		"",
		"",
		nil,
	); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `name="code"`) {
		t.Errorf("2FA page: %d", w.Code)
	}

	if loc := b2.form("/login/2fa", url.Values{"code": {"000000"}}).
		Header().
		Get("Location"); loc != "/login/2fa?error=1" {
		t.Errorf("wrong code: %s", loc)
	}

	// The code used to turn the app on doesn't work again; the next one does.
	if loc := b2.form("/login/2fa", url.Values{"code": {code}}).
		Header().
		Get("Location"); loc != "/login/2fa?error=1" {
		t.Errorf("used code: %s", loc)
	}

	next, _ := twofactor.Code(start.Secret, twofactor.Step(time.Now())+1)
	if loc := b2.form("/login/2fa", url.Values{"code": {next}}).
		Header().
		Get("Location"); loc != "/library" ||
		b2.cookies["session_id"] == "" {
		t.Fatalf("right code: %s", loc)
	}

	// A recovery code works once.
	for i, want := range []string{"/library", "/login/2fa?error=1"} {
		b3 := browser()
		login(b3)

		if loc := b3.form("/login/2fa", url.Values{"code": {strings.ToUpper(confirm.Codes[0])}}).
			Header().
			Get("Location"); loc != want {
			t.Errorf("recovery code, use %d: %s, want %s", i+1, loc, want)
		}
	}

	// Five wrong codes end the login.
	b4 := browser()
	login(b4)

	var loc string
	for range twoFactorTries {
		loc = b4.form("/login/2fa", url.Values{"code": {"111111"}}).Header().Get("Location")
	}

	if !strings.HasPrefix(loc, "/login?error=") || b4.cookies[twoFactorCookie] != "" {
		t.Errorf("after %d wrong codes: %s", twoFactorTries, loc)
	}

	loginLimiter.reset("192.0.2.9")

	// A passkey: stored for anna, then used at the login.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)

	if err := database.AddUserPasskey(&database.UserPasskey{
		UserID: u.ID, Name: "phone", CredentialID: twofactor.B64.EncodeToString([]byte("cred-1")),
		PublicKey: der, Alg: twofactor.AlgES256,
	}); err != nil {
		t.Fatal(err)
	}

	b5 := browser()
	login(b5)

	w = b5.do(http.MethodPost, "/login/2fa/passkey/options", "", "", nil)

	var opts struct {
		Challenge        string
		RPID             string `json:"rpId"`
		AllowCredentials []struct{ ID string }
	}
	if err := json.Unmarshal(
		w.Body.Bytes(),
		&opts,
	); err != nil || opts.RPID != "media.example.org" ||
		len(opts.AllowCredentials) != 1 {
		t.Fatalf("passkey options: %d %s", w.Code, w.Body)
	}

	ch, _ := twofactor.B64.DecodeString(opts.Challenge)
	cd, _ := json.Marshal(
		map[string]string{
			"type":      "webauthn.get",
			"challenge": twofactor.B64.EncodeToString(ch),
			"origin":    "https://media.example.org",
		},
	)
	rp := sha256.Sum256([]byte("media.example.org"))
	auth := binary.BigEndian.AppendUint32(append(append([]byte{}, rp[:]...), 0x05), 1)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), cdHash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])

	answer, _ := json.Marshal(map[string]string{
		"id":                opts.AllowCredentials[0].ID,
		"clientDataJSON":    twofactor.B64.EncodeToString(cd),
		"authenticatorData": twofactor.B64.EncodeToString(auth),
		"signature":         twofactor.B64.EncodeToString(sig),
	})

	w = b5.do(http.MethodPost, "/login/2fa/passkey", "application/json", string(answer), nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"/library"`) ||
		b5.cookies["session_id"] == "" {
		t.Fatalf("passkey login: %d %s", w.Code, w.Body)
	}

	// The same answer again (a replay) is refused: the challenge is gone.
	b6 := browser()
	login(b6)

	if w := b6.do(
		http.MethodPost,
		"/login/2fa/passkey",
		"application/json",
		string(answer),
		nil,
	); w.Code == http.StatusOK {
		t.Error("a replayed passkey answer worked")
	}

	// Turning the app off needs the password.
	if w := b.do(
		http.MethodPost,
		"/account/2fa/totp/disable",
		"application/x-www-form-urlencoded",
		"password=wrong",
		csrf,
	); w.Code != http.StatusForbidden {
		t.Errorf("disable with a wrong password: %d", w.Code)
	}

	if w := b.do(
		http.MethodPost,
		"/account/2fa/totp/disable",
		"application/x-www-form-urlencoded",
		"password=Secret1234",
		csrf,
	); w.Code != http.StatusOK {
		t.Errorf("disable: %d %s", w.Code, w.Body)
	}

	if database.GetUserTwoFactor(&u.ID).TOTPSecret != "" || !database.HasTwoFactor(&u.ID) {
		t.Error("the app is still on, or the passkey went with it")
	}
}

// TestTwoFactorBuiltinAdmin: the built-in admin turns on an authenticator
// app like any account; it is kept on its settings row.
func TestTwoFactorBuiltinAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})
	t.Cleanup(func() { loginLimiter.reset("192.0.2.9") })

	r := gin.New()
	g := r.Group("")
	g.Use(protectAdminRoutes)
	g.POST("/login", handleLogin)
	g.POST("/login/2fa", HandleLoginTwoFactor)
	g.POST("/account/2fa/totp/start", HandleAccountTOTPStart)
	g.POST("/account/2fa/totp/confirm", HandleAccountTOTPConfirm)

	browser := func() *tfClient { return &tfClient{t: t, r: r, cookies: map[string]string{}} }
	login := func(b *tfClient) string {
		return b.form("/login", url.Values{"username": {DefaultUsername}, "password": {webPassword()}}).
			Header().
			Get("Location")
	}

	b := browser()
	if loc := login(b); loc == "/login/2fa" || b.cookies["session_id"] == "" {
		t.Fatalf("admin login without 2FA: %s", loc)
	}

	csrf := map[string]string{"X-CSRF-Token": b.cookies[csrfCookieName]}
	w := b.do(http.MethodPost, "/account/2fa/totp/start", "", "", csrf)

	var start struct{ Secret string }
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil || start.Secret == "" {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}

	code, _ := twofactor.Code(start.Secret, twofactor.Step(time.Now()))
	if w := b.do(
		http.MethodPost,
		"/account/2fa/totp/confirm",
		"application/x-www-form-urlencoded",
		url.Values{
			"secret": {start.Secret},
			"code":   {code},
		}.Encode(),
		csrf,
	); w.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}

	id := database.SystemAdminID()
	if id == 0 || !database.HasTwoFactor(&id) {
		t.Fatalf("settings row %d has no second factor", id)
	}

	b2 := browser()
	if loc := login(b2); loc != "/login/2fa" || b2.cookies["session_id"] != "" {
		t.Fatalf("admin login with 2FA: %s", loc)
	}

	next, _ := twofactor.Code(start.Secret, twofactor.Step(time.Now())+1)
	if loc := b2.form("/login/2fa", url.Values{"code": {next}}).
		Header().
		Get("Location"); loc == "/login/2fa?error=1" ||
		b2.cookies["session_id"] == "" {
		t.Fatalf("right code: %s", loc)
	}

	// --reset-admin-2fa's reset: the password alone again.
	if err := database.DeleteUserTwoFactor(&id); err != nil {
		t.Fatal(err)
	}

	if loc := login(browser()); loc == "/login/2fa" {
		t.Errorf("after the reset: %s", loc)
	}
}

func TestTwoFactorRequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})
	config.GetSettingsGeneral().RequireTwoFactor = "all"

	if err := database.InsertUser(
		&database.User{Username: "bert", Role: database.RoleUser, MediaGroups: "movie_EN"},
		"Secret1234",
	); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	g := r.Group("")
	g.Use(protectAdminRoutes)
	g.GET("/library", func(c *gin.Context) { c.String(http.StatusOK, "library") })
	g.GET("/account", func(c *gin.Context) { c.String(http.StatusOK, "account") })

	acc := &userAccess{Name: "bert", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	sess := sessionStore.createSession(acc, "")
	t.Cleanup(func() { sessionStore.deleteSession(sess.ID) })

	if !sess.TwoFactorSetup {
		t.Fatal("require_two_factor = all didn't mark the session")
	}

	b := &tfClient{t: t, r: r, cookies: map[string]string{"session_id": sess.ID}}
	accept := map[string]string{"Accept": "text/html"}

	if w := b.do(
		http.MethodGet,
		"/library",
		"",
		"",
		accept,
	); w.Code != http.StatusFound ||
		!strings.HasPrefix(w.Header().Get("Location"), "/account?need2fa=1") {
		t.Errorf("library without 2FA: %d %s", w.Code, w.Header().Get("Location"))
	}

	if w := b.do(http.MethodGet, "/account", "", "", accept); w.Code != http.StatusOK {
		t.Errorf("account without 2FA: %d", w.Code)
	}

	u, _ := database.GetUserByName(new("bert"))
	if err := database.SetUserTOTP(&u.ID, new(twofactor.NewSecret())); err != nil {
		t.Fatal(err)
	}

	sessionStore.clearTwoFactorSetup("bert")

	if w := b.do(http.MethodGet, "/library", "", "", accept); w.Code != http.StatusOK {
		t.Errorf("library with 2FA: %d", w.Code)
	}

	// Admins only: a user isn't asked.
	config.GetSettingsGeneral().RequireTwoFactor = "admins"
	if twoFactorSetupNeeded(&userAccess{Name: "nobody2fa", Role: database.RoleUser}) {
		t.Error("admins only asked a user")
	}
}
