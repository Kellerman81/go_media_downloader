package api

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	ghtml "maragu.dev/gomponents/html"
)

// Mail Templates (Configuration): the mails to accounts as templates
// (providers.MailKinds) to change, preview, test and reset; a changed
// one is a file in config/mail/.

func mailKindOf(name string) (providers.MailKind, bool) {
	for _, k := range providers.MailKinds {
		if k.Name == name {
			return k, true
		}
	}

	return providers.MailKind{}, false
}

func adminPageMailTemplates(c *gin.Context) {
	csrf := getCSRFToken(c)

	kind, ok := mailKindOf(c.Query("kind"))
	if !ok {
		kind = providers.MailKinds[1]
	}

	langs := mailTemplateLangs()

	lang := c.Query("lang")
	if !slices.Contains(langs, lang) {
		lang = ""
	}

	src, custom, err := providers.MailTemplateSource(kind.Name, lang)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())

		return
	}

	subject, body, hasSubject := providers.SplitMailSubject(src)

	g := config.GetSettingsGeneral()

	pushCfg, pushOption := providers.PushNotification()
	pushOK := pushCfg != nil

	var notes []gomponents.Node

	if providers.MailNotification() == nil {
		notes = append(notes, ghtml.Div(
			ghtml.Class("alert alert-warning"),
			gomponents.Text(
				"No mail is sent yet: user_mail_notification (General) must name a [[notification]] of type sendmail, mailgun or sendgrid.",
			),
		))
	}

	if strings.TrimSpace(g.PublicURL) == "" {
		addr := providers.PublicURL()
		if addr == "" {
			addr = "not known yet"
		}

		notes = append(notes, ghtml.Div(
			ghtml.Class("alert alert-info"),
			gomponents.Text(
				"Links in mails use the address the web interface was last reached at ("+addr+"). Behind a reverse proxy, set ",
			),
			ghtml.A(ghtml.Href("/admin/config/general"), gomponents.Text("public_url")),
			gomponents.Text(" (General) to the address people use."),
		))
	}

	var buf strings.Builder

	page("Mail Templates", false, false, true, ghtml.Div(
		ghtml.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-envelope",
			"Mail Templates",
			"Every mail the program sends: to accounts (account requests, temporary passwords, requests, reports, answers) and to the admins "+
				"(account requests, requests, reports, messages, uploads, storage alerts, connection problems). Each has a subject, a text "+
				"and an HTML part ({{define \"text\"}}, {{define \"content\"}}; the subject has its own field); the HTML is framed by the layout with the "+
				"brand's icon, name and subtitle (brand_icon, brand_name, brand_subtitle). The messages to accounts also go as push "+
				"messages (user_push_notification): their subject is the title, their text the message. Go templates: {{.User}} inserts a field, "+
				"{{if .LoginURL}}...{{end}} only when it is set. A changed template is saved in config/mail/ and stays over updates.",
		),
		gomponents.Group(notes),
		ghtml.Div(
			ghtml.Class("d-flex align-items-center gap-2 mb-2"),
			ghtml.Label(
				ghtml.Class("small text-muted"),
				ghtml.For("mailTplLang"),
				gomponents.Text("Language"),
			),
			ghtml.Select(
				ghtml.ID("mailTplLang"),
				ghtml.Class("form-select form-select-sm w-auto"),
				gomponents.Attr(
					"onchange",
					"location.href='/admin/mail-templates?kind="+kind.Name+"&lang='+this.value",
				),
				gomponents.Group(mailLangOptions(langs, lang)),
			),
			ghtml.Span(
				ghtml.Class("small text-muted"),
				gomponents.Text(
					"An account gets its mails and push messages in its language (My Account), else its browser's; "+
						"a language without its own template uses the default (English).",
				),
			),
		),
		ghtml.Div(
			ghtml.Class("d-flex align-items-center gap-2 mb-3"),
			ghtml.Label(ghtml.Class("small text-muted"), ghtml.For("mailTplKind"), gomponents.Text("Mail")),
			ghtml.Select(
				ghtml.ID("mailTplKind"),
				ghtml.Class("form-select w-auto"),
				gomponents.Attr("onchange", "location.href='/admin/mail-templates?kind='+this.value+'&lang='+"+jsString(lang)),
				gomponents.Group(mailKindOptions(kind.Name, lang)),
			),
		),
		ghtml.Form(
			ghtml.ID("mailTplForm"),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("kind"), ghtml.Value(kind.Name)),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("lang"), ghtml.Value(lang)),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("csrf_token"), ghtml.Value(csrf)),
			gomponents.If(hasSubject, gomponents.Group([]gomponents.Node{
				ghtml.Input(ghtml.Type("hidden"), ghtml.Name("split"), ghtml.Value("1")),
				ghtml.Label(ghtml.Class("form-label small mb-1"), ghtml.For("mailTplSubject"), gomponents.Text("Subject")),
				ghtml.Input(
					ghtml.ID("mailTplSubject"),
					ghtml.Type("text"),
					ghtml.Class("form-control font-monospace small mb-1"),
					ghtml.Name("subject"),
					ghtml.Value(subject),
					gomponents.Attr("spellcheck", "false"),
				),
				ghtml.P(
					ghtml.Class("small text-muted mb-3"),
					gomponents.Text(`One line, with the fields like the text. {{if not .Push}}{{.Brand.Name}}: {{end}} puts the brand's name in front of mails, not of push messages (their title).`),
				),
			})),
			ghtml.P(
				ghtml.Class("small text-muted mb-1"),
				gomponents.Text(
					"Fields: "+kind.Fields+map[bool]string{true: "", false: " and those of the layout"}[kind.Name == providers.MailLayout]+". ",
				),
				gomponents.If(
					custom,
					gomponents.Text(
						"This template is changed (config/mail/"+mailTplFile(kind.Name, lang)+").",
					),
				),
				gomponents.If(
					!custom,
					gomponents.Text("Not changed: this is the template the language uses now ("+
						map[bool]string{true: "the program's or the default", false: "the program's"}[lang != ""]+"); saving makes it config/mail/"+
						mailTplFile(kind.Name, lang)+"."),
				),
			),
			ghtml.Textarea(
				ghtml.Class(
					"form-control font-monospace small mb-2",
				),
				ghtml.Name("src"),
				ghtml.Rows("22"),
				gomponents.Attr("spellcheck", "false"),
				gomponents.Attr("aria-label", "Template"),
				gomponents.Text(body),
			),
			ghtml.Div(
				ghtml.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
				mailTplButton(
					"btn-outline-primary",
					"fa-eye",
					"Preview",
					"/admin/mail-templates/preview",
					csrf,
					"",
				),
				mailTplButton(
					"btn-primary",
					"fa-floppy-disk",
					"Save",
					"/admin/mail-templates/save",
					csrf,
					"",
				),
				mailTplButton(
					"btn-outline-danger",
					"fa-rotate-left",
					"Remove my change",
					"/admin/mail-templates/reset",
					csrf,
					"Remove your changes of this template?",
				),
				ghtml.Div(
					ghtml.Class("input-group input-group-sm ms-auto"),
					ghtml.Style("max-width:22rem"),
					ghtml.Input(
						ghtml.Type("email"),
						ghtml.Class("form-control"),
						ghtml.Name("to"),
						ghtml.Placeholder("Send a test mail to ..."),
					),
					mailTplButton(
						"btn-outline-secondary",
						"fa-paper-plane",
						"Test",
						"/admin/mail-templates/test",
						csrf,
						"",
					),
				),
				gomponents.If(
					pushOK,
					ghtml.Div(
						ghtml.Class("input-group input-group-sm"),
						ghtml.Style("max-width:22rem"),
						ghtml.Input(
							ghtml.Type("text"),
							ghtml.Class("form-control"),
							ghtml.Name("push_to"),
							ghtml.Placeholder("Push a test to ("+pushOption+") ..."),
						),
						mailTplButton(
							"btn-outline-secondary",
							"fa-mobile-screen",
							"Push",
							"/admin/mail-templates/push-test",
							csrf,
							"",
						),
					),
				),
			),
		),
		ghtml.Div(ghtml.ID("mailTplResult")),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

func mailTplButton(class, icon, label, post, csrf, confirm string) gomponents.Node {
	return ghtml.Button(
		ghtml.Type("button"),
		ghtml.Class("btn btn-sm "+class),
		hx.Post(post),
		hx.Include("#mailTplForm"),
		hx.Headers(wizardCSRFHeader(csrf)),
		hx.Target("#mailTplResult"),
		gomponents.If(confirm != "", hx.Confirm(confirm)),
		ghtml.I(ghtml.Class("fa-solid "+icon+" me-1")),
		gomponents.Text(label),
	)
}

// mailTemplateLangs are the languages templates are edited in: "" (the
// default, English), the web interface's and those the program has
// templates of.
func mailTemplateLangs() []string {
	out := []string{""}

	for l := range languageNames {
		if l != "en" {
			out = append(out, l)
		}
	}

	for _, l := range providers.MailLangs() {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}

	slices.Sort(out[1:])

	return out
}

func mailLangOptions(langs []string, cur string) []gomponents.Node {
	out := make([]gomponents.Node, 0, len(langs))
	for _, l := range langs {
		label := "English (default)"
		if l != "" {
			label = cmp.Or(languageNames[l], l) + " (" + l + ")"
		}

		out = append(
			out,
			ghtml.Option(
				ghtml.Value(l),
				gomponents.If(l == cur, ghtml.Selected()),
				gomponents.Text(label),
			),
		)
	}

	return out
}

// mailTplFile is a template's file name in config/mail/.
func mailTplFile(kind, lang string) string {
	if lang == "" {
		return kind + ".tmpl"
	}

	return kind + "." + lang + ".tmpl"
}

// renderMailPreview shows a rendered mail: subject, the HTML in a frame
// and the text.
func renderMailPreview(m providers.RenderedMail) string {
	return renderComponentToString(ghtml.Div(
		ghtml.Div(
			ghtml.Class("mb-2"),
			ghtml.Strong(gomponents.Text("Subject: ")),
			gomponents.Text(m.Subject),
		),
		ghtml.Div(ghtml.Class("row g-3"),
			ghtml.Div(
				ghtml.Class("col-lg-7"),
				ghtml.Div(ghtml.Class("small text-muted mb-1"), gomponents.Text("HTML")),
				// srcdoc keeps the mail's styles away from the page; no
				// scripts run in it.
				gomponents.El(
					"iframe",
					gomponents.Attr("sandbox", ""),
					gomponents.Attr("srcdoc", m.HTML),
					ghtml.Style(
						"width:100%;height:560px;border:1px solid var(--bs-border-color);border-radius:.5rem;background:#fff",
					),
				),
			),
			ghtml.Div(
				ghtml.Class("col-lg-5"),
				ghtml.Div(
					ghtml.Class("small text-muted mb-1"),
					gomponents.Text(
						"Text (also the push message: Pushover, ntfy, Telegram, with the subject as its title)",
					),
				),
				ghtml.Pre(
					ghtml.Class("border rounded p-2 small"),
					ghtml.Style("white-space:pre-wrap"),
					gomponents.Text(m.Text),
				),
			),
		),
	))
}

func mailTplAlert(c *gin.Context, msg, level string) {
	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, renderAlert(msg, level))
}

// mailTplPosted is the edited template: the text with the subject of its
// own field put back (split).
func mailTplPosted(c *gin.Context) string {
	src := strings.ReplaceAll(c.PostForm("src"), "\r\n", "\n")
	if c.PostForm("split") == "1" {
		return providers.JoinMailSubject(c.PostForm("subject"), src)
	}

	return src
}

// mailKindOptions are the mails of the dropdown, grouped: the layout, to
// accounts, to the admins; a changed one (in the language) marked.
func mailKindOptions(cur, lang string) []gomponents.Node {
	groups := []struct {
		label string
		kinds []gomponents.Node
	}{{label: "Frame"}, {label: "To accounts"}, {label: "To the admins"}}

	for _, k := range providers.MailKinds {
		g, label := 1, k.Label
		if k.Name == providers.MailLayout {
			g = 0
		} else if l, ok := strings.CutSuffix(label, " (to the admins)"); ok {
			g, label = 2, l
		}

		if _, own, _ := providers.MailTemplateSource(k.Name, lang); own {
			label += " (changed)"
		}

		groups[g].kinds = append(groups[g].kinds, ghtml.Option(
			ghtml.Value(k.Name),
			gomponents.If(k.Name == cur, ghtml.Selected()),
			gomponents.Text(label),
		))
	}

	out := make([]gomponents.Node, 0, len(groups))
	for _, g := range groups {
		out = append(out, gomponents.El("optgroup", gomponents.Attr("label", g.label), gomponents.Group(g.kinds)))
	}

	return out
}

// HandleMailTemplatePreview renders the edited template with example
// fields (/admin/mail-templates/preview: kind, src, subject).
func HandleMailTemplatePreview(c *gin.Context) {
	m, err := providers.PreviewMailTemplate(
		c.PostForm("kind"),
		c.PostForm("lang"),
		mailTplPosted(c),
	)
	if err != nil {
		mailTplAlert(c, "The template doesn't work: "+err.Error(), "danger")

		return
	}

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, renderMailPreview(m))
}

// HandleMailTemplateSave saves the edited template when it renders
// (/admin/mail-templates/save: kind, src).
func HandleMailTemplateSave(c *gin.Context) {
	if err := providers.SaveMailTemplate(
		c.PostForm("kind"),
		c.PostForm("lang"),
		mailTplPosted(c),
	); err != nil {
		mailTplAlert(c, "Not saved: "+err.Error(), "danger")

		return
	}

	mailTplAlert(c, "Saved. The mails use it from now on.", "success")
}

// HandleMailTemplateReset goes back to the program's template
// (/admin/mail-templates/reset: kind).
func HandleMailTemplateReset(c *gin.Context) {
	if err := providers.ResetMailTemplate(c.PostForm("kind"), c.PostForm("lang")); err != nil {
		mailTplAlert(c, err.Error(), "danger")

		return
	}

	c.Header("HX-Refresh", "true")
	mailTplAlert(c, "The program's template is used again.", "success")
}

// HandleMailTemplatePushTest pushes an example
// (/admin/mail-templates/push-test: kind, push_to).
func HandleMailTemplatePushTest(c *gin.Context) {
	to := strings.TrimSpace(c.PostForm("push_to"))
	if to == "" {
		mailTplAlert(c, "Enter the recipient to push the test to.", "warning")

		return
	}

	if err := providers.SendTestPushTemplate(
		to,
		c.PostForm("kind"),
		c.PostForm("lang"),
	); err != nil {
		mailTplAlert(c, "Not sent: "+err.Error(), "danger")

		return
	}

	mailTplAlert(c, "Pushed to "+to+" (the saved template, with example values).", "success")
}

// HandleMailTemplateTest mails an example (/admin/mail-templates/test:
// kind, to). The saved template is used, not the edited text.
func HandleMailTemplateTest(c *gin.Context) {
	to := strings.TrimSpace(c.PostForm("to"))
	if to == "" || strings.ContainsAny(to, "\r\n ,;") || !strings.Contains(to, "@") {
		mailTplAlert(c, "Enter one mail address to send the test to.", "warning")

		return
	}

	if err := providers.SendTestMail(to, c.PostForm("kind"), c.PostForm("lang")); err != nil {
		mailTplAlert(c, "Not sent: "+err.Error(), "danger")

		return
	}

	mailTplAlert(c, "Sent to "+to+" (the saved template, with example values).", "success")
}
