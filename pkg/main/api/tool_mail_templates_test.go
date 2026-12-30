package api

import (
	"encoding/json"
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
	wants := []string{
		`id="mailTplKind"`,
		`<optgroup label="To the admins">`,
		`value="storage_alert"`,
		`value="incident"`,
		`value="admin_request"`,
		`name="subject"`,
		`now available: {{.Item}}`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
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
		"kind": {
			"available",
		},
		"lang":    {""},
		"split":   {"1"},
		"subject": {"Ready: {{.Item}}"},
		"src":     {rest},
	}.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	HandleMailTemplateSave(c)

	saved, custom, _ := providers.MailTemplateSource("available", "")
	if subject, _, ok := providers.SplitMailSubject(
		saved,
	); !custom || !ok ||
		subject != "Ready: {{.Item}}" {
		t.Fatalf("saved %v %q: %s", custom, subject, w.Body)
	}

	if !strings.Contains(get("kind=available"), "Requested title available (changed)") {
		t.Error("changed template not marked")
	}
}

// TestMailTemplatesVisual: a mail opens in the visual editor, its mail is
// previewed and saved as a template, and the editor's mail and the code
// are turned into each other; the layout has no visual editor.
func TestMailTemplatesVisual(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	old := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	t.Cleanup(func() { config.Configfile = old })

	call := func(h gin.HandlerFunc, method, query string, form url.Values) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(method, "/?"+query, strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w.Body.String()
	}

	page := call(adminPageMailTemplates, http.MethodGet, "kind=account_approved", nil)
	for _, want := range []string{`id="mailVisData"`, `"mode":"visual"`, `name="mode" value="visual"`, `"name":"Password"`, `id="mailTabCode"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	// The layout: its settings.
	if layout := call(
		adminPageMailTemplates,
		http.MethodGet,
		"kind=layout",
		nil,
	); !strings.Contains(layout, `"layout":true`) ||
		!strings.Contains(layout, `"mode":"visual"`) {
		t.Error("no visual editor for the layout")
	}

	lay := mailLayoutDefault()
	lay.HeaderBack = "#654321"
	layJSON, _ := json.Marshal(lay)
	layForm := url.Values{
		"kind":   {"layout"},
		"lang":   {""},
		"mode":   {"visual"},
		"visual": {string(layJSON)},
	}

	if prev := call(
		HandleMailTemplatePreview,
		http.MethodPost,
		"",
		layForm,
	); !strings.Contains(
		prev,
		"#654321",
	) {
		t.Errorf("layout preview %s", prev)
	}

	if def := call(
		HandleMailVisualImport,
		http.MethodPost,
		"",
		url.Values{"default": {"1"}, "kind": {"layout"}},
	); !strings.Contains(
		def,
		`"headerBack":"#222e3c"`,
	) {
		t.Errorf("layout default %s", def)
	}

	visual := `{"brand":true,"subject":[{"t":"hi "},{"f":"User"}],"blocks":[{"type":"heading","spans":[{"t":"Welcome"}]},` +
		`{"type":"button","field":"LoginURL","spans":[{"t":"Sign in"}]}]}`
	form := url.Values{
		"kind":   {"account_approved"},
		"lang":   {""},
		"mode":   {"visual"},
		"visual": {visual},
	}

	if prev := call(
		HandleMailTemplatePreview,
		http.MethodPost,
		"",
		form,
	); !strings.Contains(prev, "Welcome") ||
		!strings.Contains(prev, "hi anna") {
		t.Errorf("preview %s", prev)
	}

	call(HandleMailTemplateSave, http.MethodPost, "", form)

	saved, custom, _ := providers.MailTemplateSource("account_approved", "")
	if !custom || !strings.Contains(saved, "Welcome") ||
		!strings.Contains(saved, "{{if .LoginURL}}") {
		t.Fatalf("saved %v: %s", custom, saved)
	}

	src := call(HandleMailVisualSource, http.MethodPost, "", url.Values{"visual": {visual}})
	if !strings.Contains(src, `"subject":"{{if not .Push}}{{.Brand.Name}}: {{end}}hi {{.User}}"`) {
		t.Errorf("source %s", src)
	}

	back := call(
		HandleMailVisualImport,
		http.MethodPost,
		"",
		url.Values{"split": {"1"}, "subject": {"x {{.User}}"}, "src": {
			`{{define "text"}}t{{end}}{{define "content"}}<p style="margin:0">Hello <strong>{{.User}}</strong></p>{{end}}`,
		}},
	)
	if !strings.Contains(back, `"model"`) || !strings.Contains(back, `"f":"User"`) {
		t.Errorf("import %s", back)
	}

	if bad := call(
		HandleMailVisualImport,
		http.MethodPost,
		"",
		url.Values{
			"src": {
				`{{define "subject"}}x{{end}}{{define "text"}}t{{end}}{{define "content"}}<section></section>{{end}}`,
			},
		},
	); !strings.Contains(
		bad,
		`"error"`,
	) {
		t.Errorf("import of other HTML %s", bad)
	}

	if def := call(
		HandleMailVisualImport,
		http.MethodPost,
		"",
		url.Values{"default": {"1"}, "kind": {"account_approved"}},
	); !strings.Contains(
		def,
		"Your account request was approved",
	) {
		t.Errorf("program's template %s", def)
	}
}
