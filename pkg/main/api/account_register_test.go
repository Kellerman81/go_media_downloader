package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestRegisterProblem(t *testing.T) {
	ok := map[string]string{
		"username": "jörg.k-1",
		"name":     "Jörg",
		"email":    "jk@example.org",
		"reason":   "family",
	}
	if p := registerProblem(ok); p != "" {
		t.Errorf("valid request refused: %s", p)
	}

	for name, change := range map[string][2]string{
		"empty":     {"reason", ""},
		"slash":     {"username", "a/b"},
		"space":     {"username", "a b"},
		"admin":     {"username", "Admin"},
		"too long":  {"username", strings.Repeat("x", 51)},
		"bad mail":  {"email", "nobody"},
		"mail name": {"email", "Jörg <jk@example.org>"},
	} {
		form := map[string]string{}
		for okKey, v := range ok {
			form[okKey] = v
		}

		form[change[0]] = change[1]
		if registerProblem(form) == "" {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRegisterAllowed(t *testing.T) {
	now := time.Now()
	for registerPerHourIndex := range registerPerHour {
		if !registerAllowed("198.51.100.9", now) {
			t.Fatalf("request %d refused", registerPerHourIndex+1)
		}
	}

	if registerAllowed("198.51.100.9", now) ||
		!registerAllowed("198.51.100.9", now.Add(61*time.Minute)) {
		t.Error("limit per hour")
	}
}

// TestAccountRequestLifecycle: a request is no account and can't log in;
// approving needs the mail notification; an approved one logs in.
func TestAccountRequestLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if err := database.InsertAccountRequest(
		"jörg",
		new("jk@example.org"),
		new("Jörg"),
		new("family"),
	); err != nil {
		t.Fatal(err)
	}

	if err := database.InsertAccountRequest(
		"Jörg",
		new("x@example.org"),
		new("X"),
		new("y"),
	); err == nil {
		t.Error("a taken name was accepted")
	}

	reqs := database.GetAccountRequests()
	if len(reqs) != 1 || reqs[0].Reason != "family" || reqs[0].Email != "jk@example.org" ||
		database.CountAccountRequests() != 1 || len(database.GetUsers()) != 0 {
		t.Fatalf("requests %+v, users %+v", reqs, database.GetUsers())
	}

	if _, ok := authenticateUser("jörg", ""); ok {
		t.Error("a request logged in")
	}

	// Without a mail notification nothing is approved.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodPost,
		"/admin/account-requests/approve",
		strings.NewReader(
			url.Values{
				"id":   {strconv.FormatUint(uint64(reqs[0].ID), 10)},
				"role": {"user"},
			}.Encode(),
		),
	)
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	HandleAccountRequestApprove(c)

	if !strings.Contains(w.Body.String(), "Not approved") || database.CountAccountRequests() != 1 {
		t.Errorf("approve without mail: %s", w.Body.String())
	}

	if err := database.ApproveAccountRequest(
		&reqs[0].ID,
		new(string(database.RoleAdmin+"x")),
		"Secret1234",
	); err == nil {
		t.Error("an unknown role was accepted")
	}

	if err := database.ApproveAccountRequest(
		&reqs[0].ID,
		new(string(database.RoleUser)),
		"Secret1234",
	); err != nil {
		t.Fatal(err)
	}

	if acc, ok := authenticateUser("jörg", "Secret1234"); !ok || acc.Role != database.RoleUser ||
		database.CountAccountRequests() != 0 || len(database.GetUsers()) != 1 {
		t.Errorf("approved account: %+v %v", acc, ok)
	}
}
