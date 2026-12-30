package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// First run: while nothing is configured yet, the start prints a link with
// a random one-time token that logs in as the built-in admin and opens the
// Setup Wizard, which shows the generated password. Only who can read the
// console or the log gets in, so it is safe with a published port too.

// firstRunTTL is how long the link works.
const firstRunTTL = 24 * time.Hour

var firstRun struct {
	sync.Mutex
	token   string
	expires time.Time
}

// StartFirstRun makes the one-time login link while the config is still
// the untouched default ("" otherwise) and opens it in a browser when
// this start created the config and runs on a desktop.
func StartFirstRun(port string) string {
	if !wizardConfigLooksDefault() {
		return ""
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}

	firstRun.Lock()

	firstRun.token = hex.EncodeToString(b)
	firstRun.expires = time.Now().Add(firstRunTTL)

	url := logger.JoinStrings("http://localhost:", port, "/login/first?token=", firstRun.token)
	firstRun.Unlock()

	if config.Created {
		openBrowser(url)
	}

	return url
}

// takeFirstRunToken reports whether token is the valid link token, and
// uses it up.
func takeFirstRunToken(token string, now time.Time) bool {
	firstRun.Lock()
	defer firstRun.Unlock()

	if firstRun.token == "" || now.After(firstRun.expires) ||
		subtle.ConstantTimeCompare([]byte(token), []byte(firstRun.token)) != 1 {
		return false
	}

	firstRun.token = ""

	return true
}

// HandleFirstRunLogin logs in with the one-time link (/login/first).
func HandleFirstRunLogin(c *gin.Context) {
	ip := c.ClientIP()
	if loginLimiter.blockedFor(ip, time.Now()) > 0 {
		c.Redirect(http.StatusFound, "/login?error=Too+many+failed+attempts.+Try+again+later")

		return
	}

	if !takeFirstRunToken(c.Query("token"), time.Now()) {
		loginLimiter.fail(ip, time.Now())
		c.Redirect(
			http.StatusFound,
			"/login?error=The+setup+link+is+used+up+or+expired.+Sign+in+with+the+password",
		)

		return
	}

	logger.Logtype("info", 0).Str("ip", ip).Msg("First run: signed in with the setup link")
	finishLogin(c, adminAccess, false, false)
	c.Redirect(http.StatusFound, "/admin/wizard?first=1")
}

// openBrowser shows url in the desktop's browser; nothing in a container
// or without a desktop.
func openBrowser(url string) {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(
			context.Background(),
			"rundll32",
			"url.dll,FileProtocolHandler",
			url,
		)

	case "darwin":
		cmd = exec.CommandContext(context.Background(), "open", url)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return
		}

		for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
			if _, err := os.Stat(f); err == nil {
				return
			}
		}

		cmd = exec.CommandContext(context.Background(), "xdg-open", url)
	}

	if err := cmd.Start(); err != nil {
		logger.Logtype("debug", 0).Err(err).Msg("First run: no browser opened")

		return
	}

	go cmd.Wait() //nolint:errcheck // only reaps the process
}
