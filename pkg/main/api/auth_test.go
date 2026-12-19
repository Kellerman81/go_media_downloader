package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestGetSessionExpiredConcurrent(t *testing.T) {
	ss := &SessionStore{sessions: make(map[string]*Session)}
	for iteration := range 50 {
		id := "s" + string(rune('a'+iteration%26)) + string(rune('a'+iteration/26))
		ss.sessions[id] = &Session{ID: id, ExpiresAt: time.Now().Add(-time.Minute)}
	}

	ss.sessions["live"] = &Session{ID: "live", ExpiresAt: time.Now().Add(time.Hour)}

	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			for id := range map[string]struct{}{"saa": {}, "sba": {}, "live": {}, "missing": {}} {
				ss.getSession(id)
			}
		})
	}

	wg.Wait()

	if _, ok := ss.getSession("live"); !ok {
		t.Fatal("live session lost")
	}

	if _, ok := ss.getSession("saa"); ok {
		t.Fatal("expired session returned")
	}

	if _, ok := ss.sessions["saa"]; ok {
		t.Fatal("expired session not deleted")
	}
}

func TestProtectAdminRoutesCSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)

	sess := sessionStore.createSession(adminAccess, "")
	defer sessionStore.deleteSession(sess.ID)

	calls := 0
	r := gin.New()
	g := r.Group("")
	g.Use(protectAdminRoutes)
	g.POST("/admin/thing", func(c *gin.Context) {
		calls++
		c.String(http.StatusOK, "done")
	})
	g.GET("/admin/thing", func(c *gin.Context) {
		calls++
		c.String(http.StatusOK, "done")
	})

	do := func(method, token, form string, withSession bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/admin/thing", strings.NewReader(form))
		if form != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		if token != "" {
			req.Header.Set("X-CSRF-Token", token)
		}

		if withSession {
			req.AddCookie(&http.Cookie{Name: "session_id", Value: sess.ID})
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	tests := []struct {
		name        string
		method      string
		token       string
		form        string
		session     bool
		wantStatus  int
		wantHandler bool
	}{
		{"post no token", http.MethodPost, "", "", true, http.StatusForbidden, false},
		{"post wrong token", http.MethodPost, "nope", "", true, http.StatusForbidden, false},
		{"post header token", http.MethodPost, sess.CSRFToken, "", true, http.StatusOK, true},
		{
			"post form token",
			http.MethodPost,
			"",
			"csrf_token=" + url.QueryEscape(sess.CSRFToken),
			true,
			http.StatusOK,
			true,
		},
		{"post no session", http.MethodPost, sess.CSRFToken, "", false, http.StatusFound, false},
		{"get with session", http.MethodGet, "", "", true, http.StatusOK, true},
		{"get no session", http.MethodGet, "", "", false, http.StatusFound, false},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		t.Run(tt.name, func(t *testing.T) {
			calls = 0
			w := do(tt.method, tt.token, tt.form, tt.session)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %q)", w.Code, tt.wantStatus, w.Body.String())
			}

			if (calls > 0) != tt.wantHandler {
				t.Errorf("handler calls = %d, wantHandler %v", calls, tt.wantHandler)
			}

			if calls > 1 {
				t.Errorf("handler ran %d times", calls)
			}
		})
	}
}

func TestLoginRateLimiter(t *testing.T) {
	l := &loginRateLimiter{attempts: make(map[string]*loginAttempt)}
	now := time.Now()

	for range loginFreeAttempts - 1 {
		l.fail("1.2.3.4", now)
	}

	if l.blockedFor("1.2.3.4", now) != 0 {
		t.Fatal("blocked before limit")
	}

	l.fail("1.2.3.4", now)

	if got := l.blockedFor("1.2.3.4", now); got != loginBaseLockout {
		t.Fatalf("lockout = %v, want %v", got, loginBaseLockout)
	}

	l.fail("1.2.3.4", now)

	if got := l.blockedFor("1.2.3.4", now); got != 2*loginBaseLockout {
		t.Fatalf("lockout = %v, want %v", got, 2*loginBaseLockout)
	}

	for range 40 {
		l.fail("1.2.3.4", now)
	}

	if got := l.blockedFor("1.2.3.4", now); got != loginMaxLockout {
		t.Fatalf("lockout = %v, want cap %v", got, loginMaxLockout)
	}

	if l.blockedFor("5.6.7.8", now) != 0 {
		t.Fatal("other IP blocked")
	}

	l.reset("1.2.3.4")

	if l.blockedFor("1.2.3.4", now) != 0 {
		t.Fatal("still blocked after reset")
	}
}

// TestAuthenticateUserTargetLock: failures against one account, from any
// address, lock that account for a while: then even the right password is
// refused; other accounts aren't affected, and the lock runs out.
func TestAuthenticateUserTargetLock(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	hash, _ := database.HashSharePassword("right-pass")
	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups, features) values ('lena', ?, 'user', '', ''), ('otto', ?, 'user', '', '')",
		&hash,
		&hash,
	); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { targetLimiter.reset("user:lena"); targetLimiter.reset("user:otto") })

	for range targetLimiter.free - 1 {
		authenticateUser("lena", "wrong")
	}

	if _, ok := authenticateUser("Lena", "right-pass"); !ok {
		t.Fatal("refused before the limit")
	}

	for range targetLimiter.free {
		authenticateUser("LENA", "wrong")
	}

	if _, ok := authenticateUser("lena", "right-pass"); ok {
		t.Error("locked account let in")
	}

	if _, ok := authenticateUser("otto", "right-pass"); !ok {
		t.Error("another account locked")
	}

	if got := targetLimiter.blockedFor(
		"user:lena",
		time.Now(),
	); got <= 0 ||
		got > targetLimiter.maxLockout {
		t.Errorf("lockout %v", got)
	}

	for range 40 {
		targetLimiter.fail("user:lena", time.Now())
	}

	if got := targetLimiter.blockedFor("user:lena", time.Now()); got > targetLimiter.maxLockout {
		t.Errorf("lockout %v above the cap %v", got, targetLimiter.maxLockout)
	}

	// Share link and gallery passwords: the same per target.
	key := "gallery:test"
	t.Cleanup(func() { targetLimiter.reset(key) })

	for range targetLimiter.free {
		checkSharedPassword(key, hash, "wrong")
	}

	if checkSharedPassword(key, hash, "right-pass") {
		t.Error("locked gallery password let in")
	}

	if checkSharedPassword("share:x", "", "") {
		t.Error("a link without a password checked out")
	}
}

// TestTrustedProxies: the address behind a reverse proxy in the local
// network is the client's; from anywhere else X-Forwarded-For is ignored,
// so a forged one can't dodge the limits.
func TestTrustedProxies(t *testing.T) {
	r := gin.New()
	if err := r.SetTrustedProxies(TrustedProxies); err != nil {
		t.Fatal(err)
	}

	var got string

	r.GET("/", func(c *gin.Context) { got = c.ClientIP() })

	tcs := []struct{ remote, fwd, want string }{
		{"172.20.0.1:5000", "176.198.236.84", "176.198.236.84"},
		{"172.20.0.1:5000", "6.6.6.6, 176.198.236.84", "176.198.236.84"},
		{"192.168.1.10:5000", "", "192.168.1.10"},
		{"176.198.236.84:5000", "6.6.6.6", "176.198.236.84"},
		{"[2001:db8::1]:5000", "6.6.6.6", "2001:db8::1"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tc.remote

		if tc.fwd != "" {
			req.Header.Set("X-Forwarded-For", tc.fwd)
		}

		r.ServeHTTP(httptest.NewRecorder(), req)

		if got != tc.want {
			t.Errorf("%s via %q: %s, want %s", tc.remote, tc.fwd, got, tc.want)
		}
	}
}
