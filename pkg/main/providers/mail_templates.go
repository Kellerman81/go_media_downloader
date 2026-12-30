package providers

import (
	"bytes"
	"embed"
	"errors"
	htmltemplate "html/template"
	"maps"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	texttemplate "text/template"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The mails to accounts (account approved or declined, temporary
// password, the account's messages) are templates: a subject, a text and
// an HTML part each, the HTML inside a common layout with the brand's
// icon, name and subtitle. The program's templates (mailtemplates/) are
// replaced by files of the same name in config/mail/ (the Mail Templates
// page writes them), so they can be changed without the code.

//go:embed mailtemplates/*.tmpl
var defaultMailTemplates embed.FS

// MailLayout is the template every HTML mail is framed by.
const MailLayout = "layout"

// MailKind is a mail the program sends.
type MailKind struct {
	Name   string
	Label  string
	Fields string // the fields it has besides the layout's
}

// MailKinds are the mails, the layout first.
var MailKinds = []MailKind{
	{
		MailLayout,
		"Layout (frame of every HTML mail)",
		".Brand.Name .Brand.Subtitle .Brand.Icon .URL .LoginURL .AccountURL .Push",
	},
	{"account_approved", "Account request approved", ".User .Password"},
	{"account_declined", "Account request declined", ".User"},
	{"password_reset", "Temporary password", ".User .Password .Hours"},
	{"request_approved", "Request approved", ".Item .Title .Message .Link .Lang"},
	{"request_declined", "Request declined", ".Item .Title .Message .Lang"},
	{"available", "Requested title available", ".Item .Title .Message .Link .Lang"},
	{"report_reviewed", "Report reviewed (file kept)", ".Item .Title .Message .Lang"},
	{"report_handled", "Report handled (file removed)", ".Item .Searched .Title .Message .Lang"},
	{"message_answer", "Answer to a message", ".Answer .Question .Title .Message .Link .Lang"},
	{
		"account_request",
		"Account request (to the admins)",
		".Name .Email .User .Reason .Link .Lang",
	},
	{AdminEventUpload, "File upload (to the admins)", ".User .Files .Link .Lang"},
	{MailAdminRequest, "New request (to the admins)", ".User .Item .Link .Lang"},
	{MailAdminReport, "File report (to the admins)", ".User .Item .Reason .Note .Link .Lang"},
	{
		AdminEventContact,
		"Message from an account (to the admins)",
		".User .Reason .Text .Link .Lang",
	},
	{AdminEventStorage, "Storage alert (to the admins)", ".Problems .Fine .Link .Lang"},
	{
		AdminEventIncident,
		"Connection problem (to the admins)",
		".Client .Recovered .Duration .Link .Lang",
	},
	{
		"notification",
		"Other messages (admin messages to accounts, anything without its own template)",
		".Title .Message .Link .Lang",
	},
}

// The mail kinds of the admins' requests and reports (their events are
// EventRequested and EventReported).
const (
	MailAdminRequest = "admin_request"
	MailAdminReport  = "admin_report"
)

// Brand is the name and icon the mails show.
type Brand struct {
	Name, Subtitle string
	// Icon is the image's address ("cid:..." when embedded), "" none. It is
	// the program's own (brand_icon or the default), so a template.URL:
	// html/template would replace a cid: address by #ZgotmplZ.
	Icon htmltemplate.URL
}

// Default brand of the program (brand_name and brand_subtitle empty).
const (
	DefaultBrandName     = "Go Media"
	DefaultBrandSubtitle = "Downloader"
	// DefaultBrandIcon is the program's icon, a file below the program's
	// folder and its address.
	DefaultBrandIcon = "/static/img/icons/icon-192x192.png"
)

// BrandNames are the brand's name and subtitle: brand_name and
// brand_subtitle, else the program's.
func BrandNames() (string, string) {
	g := config.GetSettingsGeneral()
	name, sub := strings.TrimSpace(g.BrandName), strings.TrimSpace(g.BrandSubtitle)

	if name == "" {
		name = DefaultBrandName

		if sub == "" {
			sub = DefaultBrandSubtitle
		}
	}

	return name, sub
}

// PublicURL is the web interface's address for links (public_url, else
// where it was last reached; "" not known yet).
func PublicURL() string {
	if u := strings.TrimRight(
		strings.TrimSpace(config.GetSettingsGeneral().PublicURL),
		"/",
	); u != "" {
		return u
	}

	u, _ := portalURL.Load().(string)

	return strings.TrimRight(u, "/")
}

// mailTemplateDir holds the changed templates, next to the config file.
func mailTemplateDir() string {
	return filepath.Join(filepath.Dir(config.Configfile), "mail")
}

var errUnknownMailKind = errors.New("unknown mail template")

func knownMailKind(kind string) bool {
	return slices.ContainsFunc(MailKinds, func(k MailKind) bool { return k.Name == kind })
}

var langRe = regexp.MustCompile(`^[a-z]{2,3}$`)

// mailFile is a template's file name: "<kind>.tmpl", in a language
// "<kind>.<lang>.tmpl" (lang "" or "en": the default).
func mailFile(kind, lang string) string {
	if lang == "" || lang == "en" || !langRe.MatchString(lang) {
		return logger.JoinStrings(kind, ".tmpl")
	}

	return logger.JoinStrings(kind, ".", lang, ".tmpl")
}

// customMail and builtinMail read the changed and the program's file.
func customMail(name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(mailTemplateDir(), name))
	return string(b), err == nil
}

func builtinMail(name string) (string, bool) {
	b, err := defaultMailTemplates.ReadFile(logger.JoinStrings("mailtemplates/", name))
	return string(b), err == nil
}

// MailTemplateSource is the template a mail of a language uses, in this
// order: the changed one of the language, the program's of the language,
// the changed default, the program's default. custom: the first exists
// (a changed template of exactly this language).
func MailTemplateSource(kind, lang string) (src string, custom bool, err error) {
	if !knownMailKind(kind) {
		return "", false, errUnknownMailKind
	}

	own := mailFile(kind, lang)
	if src, ok := customMail(own); ok {
		return src, true, nil
	}

	if src, ok := builtinMail(own); ok {
		return src, false, nil
	}

	if src, ok := customMail(logger.JoinStrings(kind, ".tmpl")); ok {
		return src, false, nil
	}

	if src, ok := builtinMail(logger.JoinStrings(kind, ".tmpl")); ok {
		return src, false, nil
	}

	return "", false, errUnknownMailKind
}

// DefaultMailTemplate is the program's template of a language (else its
// default).
func DefaultMailTemplate(kind, lang string) (string, error) {
	if !knownMailKind(kind) {
		return "", errUnknownMailKind
	}

	if src, ok := builtinMail(mailFile(kind, lang)); ok {
		return src, nil
	}

	if src, ok := builtinMail(logger.JoinStrings(kind, ".tmpl")); ok {
		return src, nil
	}

	return "", errUnknownMailKind
}

// MailLangs are the languages the program has templates of besides the
// default (English).
func MailLangs() []string {
	var out []string

	entries, _ := defaultMailTemplates.ReadDir("mailtemplates")
	for entryIndex := range entries {
		e := entries[entryIndex]
		parts := strings.Split(e.Name(), ".")

		if len(parts) == 3 && !slices.Contains(out, parts[1]) {
			out = append(out, parts[1])
		}
	}

	slices.Sort(out)

	return out
}

// dataLang is the language of template data (.Lang).
func dataLang(data map[string]any) string {
	l, _ := data["Lang"].(string)
	return l
}

// RenderedMail is a mail ready to send.
type RenderedMail struct {
	Subject, Text, HTML string
	Inline              []apiexternal_v2.InlineImage
}

// renderMailWith renders a mail from the given layout and template texts.
func renderMailWith(layout, src string, data map[string]any) (RenderedMail, error) {
	var m RenderedMail

	tt, err := texttemplate.New("mail").Parse(src)
	if err != nil {
		return m, err
	}

	var b bytes.Buffer

	if err := tt.ExecuteTemplate(&b, "subject", data); err != nil {
		return m, err
	}

	// A subject is one line.
	m.Subject = logger.JoinStringsSep(strings.Fields(b.String()), " ")

	b.Reset()

	if err := tt.ExecuteTemplate(&b, "text", data); err != nil {
		return m, err
	}

	m.Text = strings.TrimSpace(b.String())

	ht, err := htmltemplate.New("layout").Parse(layout)
	if err != nil {
		return m, err
	}

	if _, err := ht.New("mail").Parse(src); err != nil {
		return m, err
	}

	b.Reset()

	if err := ht.ExecuteTemplate(&b, "layout", data); err != nil {
		return m, err
	}

	m.HTML = b.String()

	return m, nil
}

// renderMail renders a mail with the current templates; a changed
// template that fails falls back to the program's (the mail still goes).
func renderMail(kind string, data map[string]any) (RenderedMail, error) {
	lang := dataLang(data)

	layout, _, err := MailTemplateSource(MailLayout, lang)
	if err != nil {
		return RenderedMail{}, err
	}

	src, _, err := MailTemplateSource(kind, lang)
	if err != nil {
		return RenderedMail{}, err
	}

	m, err := renderMailWith(layout, src, data)
	if err == nil {
		return m, nil
	}

	defLayout, _ := DefaultMailTemplate(MailLayout, lang)
	defSrc, _ := DefaultMailTemplate(kind, lang)

	if m2, err2 := renderMailWith(defLayout, defSrc, data); err2 == nil {
		return m2, nil
	}

	return m, err
}

// renderTextWith renders the subject and text of a template text.
func renderTextWith(src string, data map[string]any) (string, string, error) {
	tt, err := texttemplate.New("mail").Parse(src)
	if err != nil {
		return "", "", err
	}

	var b bytes.Buffer

	if err := tt.ExecuteTemplate(&b, "subject", data); err != nil {
		return "", "", err
	}

	subject := logger.JoinStringsSep(strings.Fields(b.String()), " ")

	b.Reset()

	if err := tt.ExecuteTemplate(&b, "text", data); err != nil {
		return "", "", err
	}

	return subject, strings.TrimSpace(b.String()), nil
}

// PushText is the title and text of a message kind for text-only
// channels (Pushover, ntfy, Telegram): the template's subject and text,
// the program's when the changed one fails.
func PushText(kind string, fields map[string]any) (string, string, error) {
	data, _ := mailData(fields, false)

	data["Push"] = true

	src, _, err := MailTemplateSource(kind, dataLang(data))
	if err != nil {
		return "", "", err
	}

	title, text, err := renderTextWith(src, data)
	if err == nil {
		return title, text, nil
	}

	if def, derr := DefaultMailTemplate(kind, dataLang(data)); derr == nil {
		if t2, x2, err2 := renderTextWith(def, data); err2 == nil {
			return t2, x2, nil
		}
	}

	return "", "", err
}

// maxMailIcon caps an embedded icon.
const maxMailIcon = 1 << 20

// mailIconCID is the Content-ID of the embedded icon.
const mailIconCID = "gmd-icon"

// mailIcon is the icon's address in a mail, and the image to embed:
// linked at the public address when there is one, embedded (inline) only
// without one and where the mail provider can. Gmail lists every embedded
// picture as an attachment; data: URIs it doesn't show at all. SVG isn't
// shown by most mail programs: linked or left out.
func mailIcon(inline bool) (string, *apiexternal_v2.InlineImage) {
	icon := strings.TrimSpace(config.GetSettingsGeneral().BrandIcon)
	if strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://") {
		return icon, nil
	}

	file, link := icon, "/brand/icon"
	if icon == "" {
		file, link = "."+DefaultBrandIcon, DefaultBrandIcon
	}

	base := PublicURL()
	if base != "" {
		return logger.JoinStrings(base, link), nil
	}

	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(file)))

	ct, _, _ = strings.Cut(ct, ";")

	if inline && strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" {
		if st, err := os.Stat(file); err == nil && st.Size() <= maxMailIcon {
			if data, err := os.ReadFile(file); err == nil {
				return "cid:" + mailIconCID, &apiexternal_v2.InlineImage{
					CID:         mailIconCID,
					Name:        logger.JoinStrings("icon", filepath.Ext(file)),
					ContentType: ct,
					Data:        data,
				}
			}
		}
	}

	return "", nil
}

// previewIcon is the icon's web address (the preview in the browser).
func previewIcon() string {
	icon := strings.TrimSpace(config.GetSettingsGeneral().BrandIcon)

	switch {
	case icon == "":
		return DefaultBrandIcon
	case strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://"):
		return icon
	}

	return "/brand/icon"
}

// mailData is the template data: the given fields and the layout's.
func mailData(
	fields map[string]any,
	inlineIcon bool,
) (map[string]any, *apiexternal_v2.InlineImage) {
	name, sub := BrandNames()
	icon, img := mailIcon(inlineIcon)

	data := map[string]any{
		//nolint:gosec // icon is the app's own brand icon address
		"Brand": Brand{
			Name:     name,
			Subtitle: sub,
			Icon:     htmltemplate.URL(icon),
		},
		"URL":        "",
		"LoginURL":   "",
		"AccountURL": "",
		"Push":       false, // rendering a push message (PushText), not a mail
	}

	if base := PublicURL(); base != "" {
		data["URL"], data["LoginURL"], data["AccountURL"] = logger.JoinStrings(
			base,
			"/",
		), logger.JoinStrings(
			base,
			"/login",
		), logger.JoinStrings(
			base,
			"/account",
		)
	}

	maps.Copy(data, fields)

	return data, img
}

// inlineMailTypes can embed images in their mails.
var inlineMailTypes = map[string]bool{"sendmail": true, "sendgrid": true}

// buildMail renders a mail of a kind for the mail notification cfg.
func buildMail(
	cfg *config.NotificationConfig,
	kind string,
	fields map[string]any,
) (RenderedMail, error) {
	data, img := mailData(fields, inlineMailTypes[cfg.NotificationType])

	m, err := renderMail(kind, data)
	if err != nil {
		return m, err
	}

	if img != nil && strings.Contains(m.HTML, "cid:"+mailIconCID) {
		m.Inline = append(m.Inline, *img)
	}

	return m, nil
}

// mailSample are example fields of each kind (preview, test mail).
func mailSample(kind string) map[string]any {
	link := ""
	if base := PublicURL(); base != "" {
		link = logger.JoinStrings(base, "/library")
	}

	title, message := "Now available: The Holiday", "The Holiday you requested was downloaded and can be played in the Library."

	switch kind {
	case "request_approved":
		title, message = "Request approved: The Holiday", "The Holiday was approved and will be searched."
	case "request_declined":
		title, message = "Request declined: The Holiday", "The Holiday was declined by an admin."
	case "report_reviewed":
		title, message = "Report reviewed: The Holiday", "An admin checked The Holiday you reported and kept the file."
	case "report_handled":
		title, message = "Report handled: The Holiday", "The Holiday you reported was removed and is searched again."
	case "message_answer":
		title, message = "Answer to your message: Problem with a file", "Thanks, the German audio track is fixed now."
	case "account_request":
		title, message = "Account request", "Anna Example (anna@example.org) asks for the account anna."
	case AdminEventUpload:
		title, message = "anna uploaded 3 files", "They wait in the upload folder to be screened."

		if base := PublicURL(); base != "" {
			link = logger.JoinStrings(base, "/admin/inbox#inbox-uploads")
		}

	case MailAdminRequest:
		title, message = "New media request", "anna requested The Holiday."
	case MailAdminReport:
		title, message = "New file report", "anna reported The Holiday: Wrong language"
	case AdminEventContact:
		title, message = "Message from anna: Problem with a file", "The Holiday has no German audio."
	case AdminEventStorage:
		title, message = "Storage: 1 folders need attention", "/data/movies: 4.2 % free (low)"
	case AdminEventIncident:
		title, message = "Connection problem: TMDb", "Requests failed repeatedly and are paused; they are tried again in a while."
	}

	out := map[string]any{
		"User":     "anna",
		"Password": "V6R.XQBVjLCG3A",
		"Hours":    1,
		"Files":    3,
		"Item":     "The Holiday",
		"Searched": true,
		"Title":    title,
		"Message":  message,
		"Link":     link,
		"Lang":     "en",
		"Answer":   "Thanks, the German audio track is fixed now.",
		"Question": "The Holiday has no German audio.",
		"Name":     "Anna Example",
		"Email":    "anna@example.org",
		"Reason":   "I'm a friend of the family and would like to watch the movies.",
	}

	switch kind {
	case MailAdminReport:
		out["Reason"], out["Note"] = "Wrong language", "The audio is Spanish."
	case AdminEventContact:
		out["Reason"], out["Text"] = "Problem with a file", "The Holiday has no German audio."
	case AdminEventStorage:
		out["Problems"], out["Fine"] = []string{
			"/data/movies: 4.2 % free (low)",
		}, []string{
			"/data/series",
		}

	case AdminEventIncident:
		out["Client"], out["Recovered"], out["Duration"] = "TMDb", false, ""
	}

	return out
}

// PreviewMailTemplate renders a template text (unsaved) with example
// fields; layout "" uses the current layout, the layout itself is shown
// around the message mail.
func PreviewMailTemplate(kind, lang, src string) (RenderedMail, error) {
	if !knownMailKind(kind) {
		return RenderedMail{}, errUnknownMailKind
	}

	layout, _, err := MailTemplateSource(MailLayout, lang)
	if err != nil {
		return RenderedMail{}, err
	}

	mailKind := kind
	if kind == MailLayout {
		layout = src
		mailKind = "notification"

		if src, _, err = MailTemplateSource(mailKind, lang); err != nil {
			return RenderedMail{}, err
		}
	}

	fields := mailSample(mailKind)

	fields["Lang"] = cmpLang(lang)

	data, _ := mailData(fields, false)

	// The preview is shown in the browser: the icon at its web address.
	if b, ok := data["Brand"].(Brand); ok {
		b.Icon = htmltemplate.URL(previewIcon()) //nolint:gosec // the app's own brand icon address
		data["Brand"] = b
	}

	return renderMailWith(layout, src, data)
}

// SaveMailTemplate checks a template (it must render) and saves it as the
// changed one.
func SaveMailTemplate(kind, lang, src string) error {
	if lang != "" && !langRe.MatchString(lang) {
		return errUnknownMailKind
	}

	if _, err := PreviewMailTemplate(kind, lang, src); err != nil {
		return err
	}

	if err := os.MkdirAll(mailTemplateDir(), 0o755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(mailTemplateDir(), mailFile(kind, lang)), []byte(src), 0o644)
}

// cmpLang is a language for .Lang ("" the default: English).
func cmpLang(lang string) string {
	if lang == "" {
		return "en"
	}

	return lang
}

// ResetMailTemplate removes the changed template: the program's is used.
func ResetMailTemplate(kind, lang string) error {
	if !knownMailKind(kind) || (lang != "" && !langRe.MatchString(lang)) {
		return errUnknownMailKind
	}

	err := os.Remove(filepath.Join(mailTemplateDir(), mailFile(kind, lang)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	return err
}

// SendTestMail mails an example of a kind to an address.
func SendTestMail(to, kind, lang string) error {
	cfg := MailNotification()
	if cfg == nil {
		return errNotificationNotRegistered
	}

	if kind == MailLayout {
		kind = "notification"
	}

	fields := mailSample(kind)

	fields["Lang"] = cmpLang(lang)

	m, err := buildMail(cfg, kind, fields)
	if err != nil {
		return err
	}

	return sendMail(cfg, to, m)
}

// SendTestPushTemplate pushes an example of a kind to a recipient through
// the push notification (user_push_notification).
func SendTestPushTemplate(target, kind, lang string) error {
	if kind == MailLayout {
		kind = "notification"
	}

	fields := mailSample(kind)

	fields["Lang"] = cmpLang(lang)

	title, text, err := PushText(kind, fields)
	if err != nil {
		return err
	}

	link, _ := mailSample(kind)["Link"].(string)

	return sendPush(target, title, text, link)
}

// sendMail sends a rendered mail to an address.
func sendMail(cfg *config.NotificationConfig, to string, m RenderedMail) error {
	return sendRenderedMail(cfg, m, map[string]string{"to": to})
}

// sendRenderedMail uses the configured recipients when options is nil.
func sendRenderedMail(
	cfg *config.NotificationConfig,
	m RenderedMail,
	options map[string]string,
) error {
	cm, ok := apiexternal_v2.GetGlobalClientManager()
	if !ok {
		return errNotificationNotRegistered
	}

	provider, ok := cm.GetNotificationProvider(cfg.Name)
	if !ok {
		return errNotificationNotRegistered
	}

	ctx, cancel := sendContext()
	defer cancel()

	_, err := provider.SendNotification(ctx, apiexternal_v2.NotificationRequest{
		Title:   m.Subject,
		Message: m.Text,
		HTML:    m.HTML,
		Inline:  m.Inline,
		Options: options,
	})

	return err
}

// subjectDefineRe finds the start of a template's subject block.
var subjectDefineRe = regexp.MustCompile(`\{\{-?\s*define\s+"subject"\s*-?\}\}`)

// actionRe is a template action ({{...}}) and its words.
var actionRe = regexp.MustCompile(`\{\{-?\s*(.*?)\s*-?\}\}`)

// SplitMailSubject takes the subject block ({{define "subject"}}) out of a
// template, for the page's own subject field: its body, the rest and true;
// false when the template has none (the layout) or it doesn't end.
func SplitMailSubject(src string) (string, string, bool) {
	loc := subjectDefineRe.FindStringIndex(src)
	if loc == nil {
		return "", src, false
	}

	depth := 0

	mList := actionRe.FindAllStringSubmatchIndex(src[loc[1]:], -1)
	for mIndex := range mList {
		words := src[loc[1]+mList[mIndex][2] : loc[1]+mList[mIndex][3]]
		first, _, _ := strings.Cut(words, " ")

		switch first {
		case "if", "range", "with", "block", "define":
			depth++
		case "end":
			if depth == 0 {
				subject := src[loc[1] : loc[1]+mList[mIndex][0]]
				rest := logger.JoinStrings(
					src[:loc[0]],
					strings.TrimLeft(src[loc[1]+mList[mIndex][1]:], "\n"),
				)

				return subject, rest, true
			}

			depth--
		}
	}

	return "", src, false
}

// JoinMailSubject puts a subject block into a template: after its leading
// comment ({{- /* ... */ -}}), else at the start.
func JoinMailSubject(subject, rest string) string {
	block := logger.JoinStrings(
		`{{define "subject"}}`,
		logger.JoinStringsSep(strings.Fields(subject), " "),
		"{{end}}\n\n",
	)

	if strings.HasPrefix(rest, "{{- /*") || strings.HasPrefix(rest, "{{/*") {
		if end := strings.Index(rest, "*/"); end >= 0 {
			if stop := strings.Index(rest[end:], "}}"); stop >= 0 {
				at := end + stop + 2
				head := rest[:at]

				return logger.JoinStrings(head, "\n", block, strings.TrimLeft(rest[at:], "\n"))
			}
		}
	}

	return logger.JoinStrings(block, rest)
}
