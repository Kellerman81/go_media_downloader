package api

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
	items := providers.MailKinds
	for itemIndex := range items {
		k := items[itemIndex]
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

	// The visual editor: a mail made of its blocks, or the layout's
	// settings.
	isLayout := kind.Name == providers.MailLayout
	canVisual := true
	visualJSON, visualErr := []byte("null"), ""

	if m, err := mailVisualModel(kind.Name, src); err == nil {
		visualJSON, _ = json.Marshal(m)
	} else {
		visualErr = err.Error()
	}

	mode := "code"
	if canVisual && visualErr == "" {
		mode = "visual"
	}

	brandName, brandSubtitle := providers.BrandNames()

	editorData, _ := json.Marshal(map[string]any{
		"model":         json.RawMessage(visualJSON),
		"fields":        mailFieldsOf(&kind),
		"brand":         brandName,
		"error":         visualErr,
		"mode":          mode,
		"layout":        isLayout,
		"fonts":         mailLayoutFontNames,
		"layoutDefault": mailLayoutDefault(),
		"fontCSS":       mailLayoutFonts,
		"icon":          brandIconURL("192x192"),
		"subtitle":      brandSubtitle,
	})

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
				logger.JoinStrings(
					"Links in mails use the address the web interface was last reached at (",
					addr,
					"). Behind a reverse proxy, set ",
				),
			),
			ghtml.A(ghtml.Href("/admin/config/general"), gomponents.Text("public_url")),
			gomponents.Text(" (General) to the address people use."),
		))
	}

	var buf strings.Builder

	page(c, "Mail Templates", false, false, true, ghtml.Div(
		ghtml.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-envelope",
			"Mail Templates",
			"Every mail the program sends: to accounts (account requests, temporary passwords, requests, reports, answers) and to the admins "+
				"(account requests, requests, reports, messages, uploads, storage alerts, connection problems). The visual editor shows the mail "+
				"as it looks: change the texts, put in the mail's fields (the user name, the title, a link, ...), add or move parts (heading, text, badge, "+
				"table, button, ...) and show parts only when a field is set. The preview below follows every change. The HTML is framed by the layout with "+
				"the brand's icon, name and subtitle (brand_icon, brand_name, brand_subtitle). The messages to accounts also go as push messages "+
				"(user_push_notification): the subject is their title, the mail's text their message. Template code (Go templates) is for everything "+
				"else. A changed template is saved in config/mail/ and stays over updates.",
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
					logger.JoinStrings(
						"location.href='/admin/mail-templates?kind=",
						kind.Name,
						"&lang='+this.value",
					),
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
			ghtml.Label(
				ghtml.Class("small text-muted"),
				ghtml.For("mailTplKind"),
				gomponents.Text("Mail"),
			),
			ghtml.Select(
				ghtml.ID("mailTplKind"),
				ghtml.Class("form-select w-auto"),
				gomponents.Attr(
					"onchange",
					logger.JoinStrings(
						"location.href='/admin/mail-templates?kind='+this.value+'&lang='+",
						jsString(
							lang,
						),
					),
				),
				gomponents.Group(mailKindOptions(kind.Name, lang)),
			),
		),
		ghtml.Form(
			ghtml.ID("mailTplForm"),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("kind"), ghtml.Value(kind.Name)),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("lang"), ghtml.Value(lang)),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("csrf_token"), ghtml.Value(csrf)),
			ghtml.Input(ghtml.Type("hidden"), ghtml.Name("mode"), ghtml.Value(mode)),
			ghtml.Input(
				ghtml.Type("hidden"),
				ghtml.Name("visual"),
				ghtml.Value(string(visualJSON)),
			),
			ghtml.P(
				ghtml.Class("small text-muted mb-2"),
				gomponents.If(
					custom,
					gomponents.Text(
						logger.JoinStrings(
							"This template is changed (config/mail/",
							mailTplFile(kind.Name, lang),
							").",
						),
					),
				),
				gomponents.If(
					!custom,
					gomponents.Text(
						logger.JoinStrings(
							"Not changed: this is the template the language uses now (",
							map[bool]string{true: "the program's or the default", false: "the program's"}[lang != ""],
							"); saving makes it config/mail/",
							mailTplFile(kind.Name, lang),
							".",
						),
					),
				),
			),
			gomponents.If(canVisual, ghtml.Ul(
				ghtml.Class("nav nav-tabs mb-3"),
				ghtml.Li(ghtml.Class("nav-item"), ghtml.Button(
					ghtml.Type("button"),
					ghtml.ID("mailTabVisual"),
					ghtml.Class(
						map[bool]string{true: "nav-link active", false: "nav-link"}[mode == "visual"],
					),
					ghtml.I(
						ghtml.Class("fa-solid fa-pen-ruler me-1"),
					),
					gomponents.Text("Visual editor"),
				)),
				ghtml.Li(ghtml.Class("nav-item"), ghtml.Button(
					ghtml.Type("button"),
					ghtml.ID("mailTabCode"),
					ghtml.Class(
						map[bool]string{true: "nav-link active", false: "nav-link"}[mode == "code"],
					),
					ghtml.I(ghtml.Class("fa-solid fa-code me-1")),
					gomponents.Text("Template code"),
				)),
			)),
			gomponents.If(canVisual, ghtml.Div(
				ghtml.ID("mailVisPane"),
				gomponents.If(mode != "visual", ghtml.Style("display:none")),
			)),
			ghtml.Div(
				ghtml.ID("mailCodePane"),
				gomponents.If(mode != "code", ghtml.Style("display:none")),
				gomponents.If(visualErr != "", ghtml.Div(
					ghtml.Class(
						"alert alert-secondary small d-flex flex-wrap align-items-center gap-2",
					),
					gomponents.Text(
						"This template uses things the visual editor doesn't have (own functions, other HTML), so it can only be changed as code here.",
					),
					ghtml.Button(
						ghtml.Type("button"),
						ghtml.ID("mailVisFromDefault"),
						ghtml.Class("btn btn-sm btn-outline-primary ms-auto"),
						gomponents.Text(
							"Start over in the visual editor from the program's template",
						),
					),
				)),
				gomponents.If(hasSubject, gomponents.Group([]gomponents.Node{
					ghtml.Input(ghtml.Type("hidden"), ghtml.Name("split"), ghtml.Value("1")),
					ghtml.Label(
						ghtml.Class("form-label small mb-1"),
						ghtml.For("mailTplSubject"),
						gomponents.Text("Subject"),
					),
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
						gomponents.Text(
							`One line, with the fields like the text. {{if not .Push}}{{.Brand.Name}}: {{end}} puts the brand's name in front of mails, not of push messages (their title).`,
						),
					),
				})),
				ghtml.P(
					ghtml.Class("small text-muted mb-1"),
					gomponents.Text(
						logger.JoinStrings(
							"Fields: ",
							kind.Fields,
							map[bool]string{true: "", false: " and those of the layout"}[kind.Name == providers.MailLayout],
							". ",
						),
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
			),
			ghtml.Div(
				ghtml.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
				mailTplButton(
					"btn-outline-primary mail-tpl-preview",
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
							ghtml.Placeholder(
								logger.JoinStrings("Push a test to (", pushOption, ") ..."),
							),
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
		ghtml.Div(ghtml.ID("mailTplStatus")),
		ghtml.Div(ghtml.ID("mailTplResult")),
		gomponents.If(canVisual, gomponents.Group([]gomponents.Node{
			ghtml.Script(
				ghtml.Type("application/json"),
				ghtml.ID("mailVisData"),
				gomponents.Raw(string(editorData)),
			),
			ghtml.StyleEl(gomponents.Raw(mailVisualCSS)),
			ghtml.Script(gomponents.Raw(mailVisualJS)),
		})),
	)).Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

// mailTplButton posts the form; the preview shows in #mailTplResult, the
// other answers above it (the live preview doesn't replace them).
func mailTplButton(class, icon, label, post, csrf, confirm string) gomponents.Node {
	target := "#mailTplStatus"
	if strings.HasSuffix(post, "/preview") {
		target = "#mailTplResult"
	}

	return ghtml.Button(
		ghtml.Type("button"),
		ghtml.Class(logger.JoinStrings("btn btn-sm ", class)),
		hx.Post(post),
		hx.Include("#mailTplForm"),
		hx.Headers(wizardCSRFHeader(csrf)),
		hx.Target(target),
		gomponents.If(confirm != "", hx.Confirm(confirm)),
		ghtml.I(ghtml.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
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

	items := providers.MailLangs()
	for itemIndex := range items {
		l := items[itemIndex]
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}

	slices.Sort(out[1:])

	return out
}

func mailLangOptions(langs []string, cur string) []gomponents.Node {
	out := make([]gomponents.Node, 0, len(langs))
	for langIndex := range langs {
		l := langs[langIndex]
		label := "English (default)"

		if l != "" {
			label = logger.JoinStrings(cmp.Or(languageNames[l], l), " (", l, ")")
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
		return logger.JoinStrings(kind, ".tmpl")
	}

	return logger.JoinStrings(kind, ".", lang, ".tmpl")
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

// mailTplPosted is the edited template: the visual editor's mail
// (mode visual), else the text with the subject of its own field put back
// (split).
func mailTplPosted(c *gin.Context) (string, error) {
	if c.PostForm("mode") == "visual" {
		return mailVisualPosted(c.PostForm("kind"), c.PostForm("visual"))
	}

	src := strings.ReplaceAll(c.PostForm("src"), "\r\n", "\n")
	if c.PostForm("split") == "1" {
		return providers.JoinMailSubject(c.PostForm("subject"), src), nil
	}

	return src, nil
}

// mailVisualModel is what the visual editor edits of a template: the
// layout's settings, or the blocks of a mail.
func mailVisualModel(kind, src string) (any, error) {
	if kind == providers.MailLayout {
		return mailLayoutImport(src)
	}

	return mailVisualImport(src)
}

// mailVisualPosted is the template of the visual editor's JSON.
func mailVisualPosted(kind, visual string) (string, error) {
	if kind == providers.MailLayout {
		var m mailLayoutVisual

		if err := json.Unmarshal([]byte(visual), &m); err != nil {
			return "", err
		}

		return mailLayoutSource(&m)
	}

	var m mailVisual

	if err := json.Unmarshal([]byte(visual), &m); err != nil {
		return "", err
	}

	return mailVisualSource(&m)
}

// HandleMailVisualSource is the template code of the visual editor's mail
// (/admin/mail-templates/visual/source: visual), split into subject and
// the rest.
func HandleMailVisualSource(c *gin.Context) {
	src, err := mailVisualPosted(c.PostForm("kind"), c.PostForm("visual"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	subject, body, _ := providers.SplitMailSubject(src)
	c.JSON(http.StatusOK, gin.H{"subject": subject, "body": body})
}

// HandleMailVisualImport reads template code into the visual editor
// (/admin/mail-templates/visual/import: src, subject, split; or kind,
// lang and default=1: the program's template).
func HandleMailVisualImport(c *gin.Context) {
	var src string

	if c.PostForm("default") == "1" {
		if c.PostForm("kind") == providers.MailLayout {
			c.JSON(http.StatusOK, gin.H{"model": mailLayoutDefault()})

			return
		}

		var err error

		if src, err = providers.DefaultMailTemplate(
			c.PostForm("kind"),
			c.PostForm("lang"),
		); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

			return
		}
	} else {
		src, _ = mailTplPosted(c)
	}

	m, err := mailVisualModel(c.PostForm("kind"), src)
	if err != nil {
		c.JSON(
			http.StatusOK,
			gin.H{
				"error": logger.JoinStrings(
					"The visual editor can't show this template: ",
					err.Error(),
				),
			},
		)

		return
	}

	c.JSON(http.StatusOK, gin.H{"model": m})
}

// mailKindOptions are the mails of the dropdown, grouped: the layout, to
// accounts, to the admins; a changed one (in the language) marked.
func mailKindOptions(cur, lang string) []gomponents.Node {
	groups := []struct {
		label string
		kinds []gomponents.Node
	}{{label: "Frame"}, {label: "To accounts"}, {label: "To the admins"}}

	items := providers.MailKinds
	for itemIndex := range items {
		k := items[itemIndex]
		g, label := 1, k.Label

		if k.Name == providers.MailLayout {
			g = 0
		} else if l, ok := strings.CutSuffix(label, " (to the admins)"); ok {
			g, label = 2, l
		}

		if _, own, _ := providers.MailTemplateSource(k.Name, lang); own {
			label = logger.JoinStrings(label, " (changed)")
		}

		groups[g].kinds = append(groups[g].kinds, ghtml.Option(
			ghtml.Value(k.Name),
			gomponents.If(k.Name == cur, ghtml.Selected()),
			gomponents.Text(label),
		))
	}

	out := make([]gomponents.Node, 0, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]

		out = append(
			out,
			gomponents.El("optgroup", gomponents.Attr("label", g.label), gomponents.Group(g.kinds)),
		)
	}

	return out
}

// HandleMailTemplatePreview renders the edited template with example
// fields (/admin/mail-templates/preview: kind, src, subject).
func HandleMailTemplatePreview(c *gin.Context) {
	src, err := mailTplPosted(c)
	if err != nil {
		mailTplAlert(c, logger.JoinStrings("The template doesn't work: ", err.Error()), "danger")

		return
	}

	m, err := providers.PreviewMailTemplate(
		c.PostForm("kind"),
		c.PostForm("lang"),
		src,
	)
	if err != nil {
		mailTplAlert(c, logger.JoinStrings("The template doesn't work: ", err.Error()), "danger")

		return
	}

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, renderMailPreview(m))
}

// HandleMailTemplateSave saves the edited template when it renders
// (/admin/mail-templates/save: kind, src).
func HandleMailTemplateSave(c *gin.Context) {
	src, err := mailTplPosted(c)
	if err != nil {
		mailTplAlert(c, logger.JoinStrings("Not saved: ", err.Error()), "danger")

		return
	}

	if err := providers.SaveMailTemplate(
		c.PostForm("kind"),
		c.PostForm("lang"),
		src,
	); err != nil {
		mailTplAlert(c, logger.JoinStrings("Not saved: ", err.Error()), "danger")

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
		mailTplAlert(c, logger.JoinStrings("Not sent: ", err.Error()), "danger")

		return
	}

	mailTplAlert(
		c,
		logger.JoinStrings("Pushed to ", to, " (the saved template, with example values)."),
		"success",
	)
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
		mailTplAlert(c, logger.JoinStrings("Not sent: ", err.Error()), "danger")

		return
	}

	mailTplAlert(
		c,
		logger.JoinStrings("Sent to ", to, " (the saved template, with example values)."),
		"success",
	)
}
