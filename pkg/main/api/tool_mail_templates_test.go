package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// TestMailTemplatesPage: the mails are a grouped dropdown (the admins'
// messages included), the subject has its own field and is saved into the
// template; the layout has no subject.
func TestMailTemplatesPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	old := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	t.Cleanup(func() { config.Configfile = old })

	get := func(query string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodGet, "/admin/mail-templates?"+query, nil)
		adminPageMailTemplates(c)

		return w.Body.String()
	}

	body := get("kind=available")
	for _, want := range []string{
		`id="mailTplKind"`, `<optgroup label="To the admins">`, `value="storage_alert"`, `value="incident"`,
		`value="admin_request"`, `name="subject"`, `now available: {{.Item}}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	if strings.Contains(body, `href="/admin/mail-templates?kind=`) {
		t.Error("still tabs")
	}

	if layout := get("kind=layout"); strings.Contains(layout, `name="subject"`) {
		t.Error("a subject field for the layout")
	}

	src, _, _ := providers.MailTemplateSource("available", "")
	_, rest, _ := providers.SplitMailSubject(src)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asAdmin(c)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{
		"kind": {"available"}, "lang": {""}, "split": {"1"}, "subject": {"Ready: {{.Item}}"}, "src": {rest},
	}.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	HandleMailTemplateSave(c)

	saved, custom, _ := providers.MailTemplateSource("available", "")
	if subject, _, ok := providers.SplitMailSubject(saved); !custom || !ok || subject != "Ready: {{.Item}}" {
		t.Fatalf("saved %v %q: %s", custom, subject, w.Body)
	}

	if !strings.Contains(get("kind=available"), "Requested title available (changed)") {
		t.Error("changed template not marked")
	}
}
