package providers

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// useMailSettings points the config at a temporary folder (config/mail)
// and sets the brand and address; restored afterwards.
func useMailSettings(t *testing.T, publicURL, brandName, brandIcon string) {
	t.Helper()

	oldFile := config.Configfile
	t.Cleanup(func() { config.Configfile = oldFile })

	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	loadTestConfig(t, config.Configfile, &config.MainConfig{})

	g := config.GetSettingsGeneral()
	g.PublicURL, g.BrandName, g.BrandSubtitle, g.BrandIcon = publicURL, brandName, "", brandIcon
}

// TestMailTemplates: every mail renders with the brand, the public
// address and its fields, the HTML escaped; subjects are one line.
func TestMailTemplates(t *testing.T) {
	useMailSettings(t, "https://media.example.org/", "", "")

	items := MailKinds[1:]
	for itemIndex := range items {
		k := items[itemIndex]
		fields := mailSample(k.Name)
		fields["User"] = "<b>anna</b>"

		data, _ := mailData(fields, false)

		m, err := renderMail(k.Name, data)
		if err != nil {
			t.Fatalf("%s: %v", k.Name, err)
		}

		if m.Subject == "" || strings.Contains(m.Subject, "\n") ||
			!strings.HasPrefix(m.Subject, "Go Media: ") {
			t.Errorf("%s subject: %q", k.Name, m.Subject)
		}

		wants := []string{
			"Go Media",
			"Downloader",
			`src="https://media.example.org/static/img/icons/icon-192x192.png"`,
			`href="https://media.example.org/"`,
		}
		for wantIndex := range wants {
			want := wants[wantIndex]
			if !strings.Contains(m.HTML, want) {
				t.Errorf("%s html lacks %q", k.Name, want)
			}
		}

		if strings.Contains(m.HTML, "<b>anna</b>") {
			t.Errorf("%s: field not escaped in the HTML", k.Name)
		}

		if m.Text == "" {
			t.Errorf("%s: no text", k.Name)
		}
	}

	data, _ := mailData(map[string]any{"User": "anna", "Password": "pw1"}, false)

	m, err := renderMail("account_approved", data)
	if err != nil || !strings.Contains(m.Text, "https://media.example.org/login") ||
		!strings.Contains(m.HTML, "pw1") {
		t.Fatalf("approved: %v %q", err, m.Text)
	}
}

// TestMailTemplateFiles: a saved template replaces the program's; one that
// doesn't render isn't saved; a broken file falls back; reset removes it.
func TestMailTemplateFiles(t *testing.T) {
	useMailSettings(t, "", "Family Cinema", "")

	src := `{{define "subject"}}Hi {{.User}} from {{.Brand.Name}}{{end}}{{define "text"}}plain{{end}}{{define "content"}}<p>own</p>{{end}}`
	if err := SaveMailTemplate("account_declined", "", src); err != nil {
		t.Fatal(err)
	}

	if got, custom, _ := MailTemplateSource("account_declined", ""); !custom || got != src {
		t.Fatalf("saved: %v %q", custom, got)
	}

	data, _ := mailData(map[string]any{"User": "anna"}, false)

	m, err := renderMail("account_declined", data)
	if err != nil || m.Subject != "Hi anna from Family Cinema" ||
		!strings.Contains(m.HTML, "<p>own</p>") {
		t.Fatalf("own template: %v %+v", err, m)
	}

	if err := SaveMailTemplate("account_declined", "", `{{define "subject"}}{{.User`); err == nil {
		t.Error("broken template saved")
	}

	if err := SaveMailTemplate("nope", "", src); !errors.Is(err, errUnknownMailKind) {
		t.Errorf("unknown kind: %v", err)
	}

	// A broken file (changed by hand): the program's template is used.
	if err := os.WriteFile(
		filepath.Join(mailTemplateDir(), "account_declined.tmpl"),
		[]byte(`{{define "subject"}}{{.Nope.Deeper}}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	if m, err := renderMail(
		"account_declined",
		data,
	); err != nil ||
		!strings.Contains(m.Text, "was declined") {
		t.Fatalf("fallback: %v %+v", err, m)
	}

	if err := ResetMailTemplate("account_declined", ""); err != nil {
		t.Fatal(err)
	}

	if _, custom, _ := MailTemplateSource("account_declined", ""); custom {
		t.Error("not reset")
	}
}

// TestMailIcon: the icon is linked at the public address (Gmail lists an
// embedded picture as an attachment), embedded only without one where the
// provider can; an icon URL is used as it is.
func TestMailIcon(t *testing.T) {
	icon := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(icon, []byte("\x89PNG fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	useMailSettings(t, "https://media.example.org", "", icon)

	for _, inline := range []bool{true, false} {
		if src, img := mailIcon(
			inline,
		); src != "https://media.example.org/brand/icon" ||
			img != nil {
			t.Fatalf("linked (inline %v): %q %+v", inline, src, img)
		}
	}

	m, err := buildMail(
		&config.NotificationConfig{NotificationType: "sendmail"},
		"account_approved",
		map[string]any{"User": "anna", "Password": "x"},
	)
	if err != nil || !strings.Contains(m.HTML, `src="https://media.example.org/brand/icon"`) ||
		len(m.Inline) != 0 {
		t.Fatalf("linked mail: %v %d %s", err, len(m.Inline), m.HTML)
	}

	// Without a public address the provider embeds it; the rendered HTML
	// keeps the cid: address (html/template would make it #ZgotmplZ).
	config.GetSettingsGeneral().PublicURL = ""

	src, img := mailIcon(true)
	if src != "cid:"+mailIconCID || img == nil || img.ContentType != "image/png" ||
		string(img.Data) != "\x89PNG fake" {
		t.Fatalf("embedded: %q %+v", src, img)
	}

	m, err = buildMail(
		&config.NotificationConfig{NotificationType: "sendmail"},
		"account_approved",
		map[string]any{"User": "anna", "Password": "x"},
	)
	if err != nil || !strings.Contains(m.HTML, `src="cid:`+mailIconCID+`"`) || len(m.Inline) != 1 {
		t.Fatalf("embedded mail: %v %d %s", err, len(m.Inline), m.HTML)
	}

	config.GetSettingsGeneral().BrandIcon = "https://cdn.example.org/logo.png"

	if src, img := mailIcon(true); src != "https://cdn.example.org/logo.png" || img != nil {
		t.Fatalf("url: %q", src)
	}

	// Without an address nothing to link.
	config.GetSettingsGeneral().BrandIcon = icon + ".svg"

	if src, _ := mailIcon(false); src != "" {
		t.Errorf("no address: %q", src)
	}
}

// TestMailTemplateLanguages: a mail is in the template of its language
// (changed one first, then the program's), else the default; a changed
// template of a language is saved and reset by itself.
func TestMailTemplateLanguages(t *testing.T) {
	useMailSettings(t, "https://media.example.org", "", "")

	if !slices.Contains(MailLangs(), "de") {
		t.Fatalf("languages: %v", MailLangs())
	}

	render := func(kind, lang string) RenderedMail {
		t.Helper()

		fields := mailSample(kind)
		fields["Lang"] = lang

		data, _ := mailData(fields, false)

		m, err := renderMail(kind, data)
		if err != nil {
			t.Fatal(err)
		}

		return m
	}

	if m := render("available", "de"); m.Subject != "Go Media: jetzt verfügbar: The Holiday" ||
		!strings.Contains(
			m.HTML,
			"In der Bibliothek abspielen",
		) || !strings.Contains(m.Text, "wurde heruntergeladen") {
		t.Fatalf("de: %+v", m)
	}

	// French has no template: the default (English).
	if m := render("available", "fr"); m.Subject != "Go Media: now available: The Holiday" {
		t.Fatalf("fr: %q", m.Subject)
	}

	// A changed German template wins over the program's; reset brings it back.
	own := `{{define "subject"}}Neu: {{.Item}}{{end}}{{define "text"}}{{.Item}} ist da.{{end}}{{define "content"}}<p>{{.Item}}</p>{{end}}`
	if err := SaveMailTemplate("available", "de", own); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(mailTemplateDir(), "available.de.tmpl")); err != nil {
		t.Fatal(err)
	}

	if m := render("available", "de"); m.Subject != "Neu: The Holiday" {
		t.Fatalf("own de: %q", m.Subject)
	}

	if m := render("available", "en"); m.Subject != "Go Media: now available: The Holiday" {
		t.Fatalf("en touched: %q", m.Subject)
	}

	if title, text, err := PushText(
		"available",
		map[string]any{"Item": "Elf", "Lang": "de"},
	); err != nil || title != "Neu: Elf" ||
		text != "Elf ist da." {
		t.Fatalf("push de: %q %q %v", title, text, err)
	}

	if err := ResetMailTemplate("available", "de"); err != nil {
		t.Fatal(err)
	}

	if m := render("available", "de"); m.Subject != "Go Media: jetzt verfügbar: The Holiday" {
		t.Fatalf("reset de: %q", m.Subject)
	}

	if err := SaveMailTemplate("available", "../x", own); err == nil {
		t.Error("bad language saved")
	}

	// Every German template renders.
	items := MailKinds[1:]
	for itemIndex := range items {
		k := items[itemIndex]
		render(k.Name, "de")
	}
}

// TestSplitMailSubject: the subject block of every program template comes
// out whole (nested {{if}} included) and goes back in: the same mail (the
// order of the blocks may change); the layout has none; a template
// without a comment gets it at the start.
func TestSplitMailSubject(t *testing.T) {
	useMailSettings(t, "https://media.example.org/", "", "")

	layout, _ := builtinMail(MailLayout + ".tmpl")
	entries, _ := defaultMailTemplates.ReadDir("mailtemplates")
	for entryIndex := range entries {
		e := entries[entryIndex]
		src, _ := builtinMail(e.Name())

		subject, rest, ok := SplitMailSubject(src)
		if strings.HasPrefix(e.Name(), MailLayout+".") {
			if ok {
				t.Errorf("%s: a subject in the layout", e.Name())
			}

			continue
		}

		if !ok || strings.Contains(rest, `define "subject"`) ||
			!strings.Contains(rest, `define "text"`) {
			t.Fatalf("%s: %v %q", e.Name(), ok, subject)
		}

		kind, _, _ := strings.Cut(e.Name(), ".")
		data, _ := mailData(mailSample(kind), false)

		want, err := renderMailWith(layout, src, data)
		if err != nil {
			t.Fatal(err)
		}

		if got, err := renderMailWith(
			layout,
			JoinMailSubject(subject, rest),
			data,
		); err != nil || got.Subject != want.Subject ||
			got.Text != want.Text ||
			got.HTML != want.HTML {
			t.Errorf("%s: another mail after split and join: %v %q", e.Name(), err, got.Subject)
		}
	}

	subject, rest, ok := SplitMailSubject(
		`{{- define "subject" -}}{{if .A}}a{{else}}b{{end}} x {{with .B}}{{.}}{{end}}{{end}}{{define "text"}}t{{end}}`,
	)
	if !ok || subject != `{{if .A}}a{{else}}b{{end}} x {{with .B}}{{.}}{{end}}` ||
		rest != `{{define "text"}}t{{end}}` {
		t.Errorf("nested: %v %q %q", ok, subject, rest)
	}

	if got := JoinMailSubject(
		"Hi  {{.User}}\n",
		`{{define "text"}}t{{end}}`,
	); got != "{{define \"subject\"}}Hi {{.User}}{{end}}\n\n{{define \"text\"}}t{{end}}" {
		t.Errorf("join without a comment: %q", got)
	}

	if _, _, ok := SplitMailSubject(`{{define "subject"}}{{if .A}}open`); ok {
		t.Error("an unfinished subject split")
	}
}
