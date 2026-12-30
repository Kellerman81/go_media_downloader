package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestAccountContact: an account's message is kept (also without a
// notification set); reason and text are checked, the built-in admin
// can't write itself, more than 10 an hour wait; the admin marks done and
// deletes.
func TestAccountContact(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	post := func(h gin.HandlerFunc, sess *Session, target string, form url.Values, params gin.Params) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("session", sess)
		c.Params = params
		h(c)

		return string(translateOutput(w.Body.Bytes(), "en"))
	}

	bea := &Session{UserID: "bea", Role: database.RoleUser}
	send := func(sess *Session, reason, text string) string {
		return post(
			HandleAccountContact,
			sess,
			"/",
			url.Values{"reason": {reason}, "message": {text}},
			nil,
		)
	}

	if out := send(
		bea,
		"problem",
		"The movie A has no sound.",
	); !strings.Contains(
		out,
		"Your message was sent",
	) {
		t.Fatalf("send: %s", out)
	}

	msgs := database.ContactMessages(new(10))
	if len(msgs) != 1 || msgs[0].Username != "bea" || msgs[0].Reason != "problem" ||
		msgs[0].Message != "The movie A has no sound." {
		t.Fatalf("stored: %+v", msgs)
	}

	tcs := []struct {
		sess         *Session
		reason, text string
		want         string
	}{
		{bea, "nope", "x", "Choose a reason"},
		{bea, "other", "  ", "at most 4000 characters"},
		{bea, "other", strings.Repeat("x", 4001), "at most 4000 characters"},
		{
			&Session{UserID: DefaultUsername, Role: database.RoleAdmin},
			"other",
			"x",
			"can’t write to itself",
		},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if out := send(tc.sess, tc.reason, tc.text); !strings.Contains(out, tc.want) {
			t.Errorf("%q/%q: %s", tc.reason, tc.text[:min(len(tc.text), 20)], out)
		}
	}

	for range 9 {
		send(bea, "question", "again")
	}

	if out := send(
		bea,
		"question",
		"one too many",
	); !strings.Contains(out, "please wait") ||
		database.OpenContactMessages() != 10 {
		t.Errorf("rate limit: %d open, %s", database.OpenContactMessages(), out)
	}

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
	idp := gin.Params{{Key: "id", Value: "1"}}

	if out := post(
		HandleContactMessage,
		admin,
		"/?action=done",
		nil,
		idp,
	); !strings.Contains(out, "Mark open") ||
		database.OpenContactMessages() != 9 {
		t.Errorf("done: %d open", database.OpenContactMessages())
	}

	post(HandleContactMessage, admin, "/?action=delete", nil, idp)

	if len(database.ContactMessages(new(100))) != 9 {
		t.Error("not deleted")
	}

	if !accessOf(withSession(bea)).allowsPath(http.MethodPost, "/account/contact") ||
		accessOf(withSession(bea)).allowsPath(http.MethodGet, "/admin/messages") {
		t.Error("access: accounts may write but not read the messages")
	}
}

func withSession(s *Session) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Set("session", s)

	return c
}

// TestContactNotificationText: a CSV notification gets the message as
// plain text (no translation markers) in the admin's language.
func TestContactNotificationText(t *testing.T) {
	gin.SetMode(gin.TestMode)

	out := filepath.Join(t.TempDir(), "contact.csv")
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			UserNotifications: config.UserNotifications{
				AdminContactNotifications: []string{"file"},
			},
		},
		Notification: []config.NotificationConfig{
			{Name: "file", NotificationType: "csv", Outputto: out},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	loadTestLanguages(t)

	if err := database.SetUserSetting(new(DefaultUsername), new("lang"), new("de")); err != nil {
		t.Fatal(err)
	}

	c := withSession(&Session{UserID: "bea", Role: database.RoleUser})
	sendContactNotifications(c, "bea", "problem", "Kein Ton\nbei Film A")

	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	if s := string(
		b,
	); !strings.Contains(
		s,
		"Nachricht von bea: Etwas funktioniert nicht: Kein Ton bei Film A",
	) ||
		strings.ContainsAny(s, "") {
		t.Errorf("csv: %q", s)
	}
}

// TestContactReplies: the admin answers a message (done, the account told
// in its messages), the account sees it on My Account and answers back
// (open again); another account can't answer it.
func TestContactReplies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	post := func(h gin.HandlerFunc, sess *Session, target string, form url.Values, params gin.Params) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("session", sess)
		c.Params = params
		h(c)

		return string(translateOutput(w.Body.Bytes(), "en"))
	}

	bea := &Session{UserID: "bea", Role: database.RoleUser}
	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}

	if err := database.AddContactMessage(
		new("bea"),
		new("problem"),
		new("No sound in film A"),
	); err != nil {
		t.Fatal(err)
	}

	id := database.ContactMessages(new(1))[0].ID
	idp := gin.Params{{Key: "id", Value: strconv.FormatUint(uint64(id), 10)}}

	if out := post(
		HandleContactMessage,
		admin,
		"/?action=reply",
		url.Values{"message": {"Fixed, please try again."}},
		idp,
	); !strings.Contains(
		out,
		"Fixed, please try again.",
	) {
		t.Fatalf("admin reply: %s", out)
	}

	if database.OpenContactMessages() != 0 {
		t.Error("answered message still open")
	}

	if n := database.OpenUserNotifications(
		new("bea"),
	); len(n) != 1 ||
		!strings.Contains(n[0].Title, "Answer to your message") {
		t.Errorf("bea's messages: %+v", n)
	}

	if out := renderComponentToString(
		renderContactForm("", new("bea"), ""),
	); !strings.Contains(out, "Fixed, please try again.") ||
		!strings.Contains(out, "No sound in film A") {
		t.Errorf("My Account thread: %s", out)
	}

	form := url.Values{"id": {strconv.FormatUint(uint64(id), 10)}, "message": {"Still no sound."}}
	if out := post(
		HandleAccountContactReply,
		&Session{UserID: "cy", Role: database.RoleUser},
		"/",
		form,
		nil,
	); !strings.Contains(
		out,
		"no longer exists",
	) {
		t.Errorf("someone else's message: %s", out)
	}

	if out := post(
		HandleAccountContactReply,
		bea,
		"/",
		form,
		nil,
	); !strings.Contains(out, "Your answer was sent") ||
		!strings.Contains(out, "Still no sound.") {
		t.Errorf("follow-up: %s", out)
	}

	if database.OpenContactMessages() != 1 {
		t.Error("follow-up didn't open the message again")
	}

	if r := database.ContactRepliesOf([]uint{id})[id]; len(r) != 2 || !r[0].FromAdmin ||
		r[1].FromAdmin {
		t.Errorf("replies: %+v", r)
	}

	database.DeleteContactMessage(&id)

	if len(database.ContactRepliesOf([]uint{id})[id]) != 0 {
		t.Error("replies left after deleting the message")
	}
}
