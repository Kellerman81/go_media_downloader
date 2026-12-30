package api

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// The visual editor of the Layout, the frame of every HTML mail: its
// colors, width, corners, font, the brand's icon and subtitle and the
// footer line. mailLayoutSource writes the layout from these settings and
// keeps them in a comment at its top; mailLayoutImport reads them back
// when the layout is still exactly what they make (a layout changed as
// code stays code).

// mailLayoutVisual are the settings of the layout.
type mailLayoutVisual struct {
	Background   string     `json:"background"`
	Card         string     `json:"card"`
	Text         string     `json:"text"`
	HeaderBack   string     `json:"headerBack"`
	HeaderText   string     `json:"headerText"`
	SubtitleText string     `json:"subtitleText"`
	Accent       string     `json:"accent"`
	FooterText   string     `json:"footerText"`
	Font         string     `json:"font"`
	Footer       []mailSpan `json:"footer"`
	Width        int        `json:"width"`
	Radius       int        `json:"radius"`
	FontSize     int        `json:"fontSize"`
	IconSize     int        `json:"iconSize"`
	ShowIcon     bool       `json:"showIcon"`
	ShowSubtitle bool       `json:"showSubtitle"`
}

// mailLayoutFonts are the fonts to choose from.
var mailLayoutFonts = map[string]string{
	"system":   "-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif",
	"serif":    "Georgia,'Times New Roman',serif",
	"humanist": "'Trebuchet MS',Verdana,Helvetica,Arial,sans-serif",
	"mono":     "Consolas,Menlo,'Courier New',monospace",
}

// mailLayoutFontNames name the fonts in the editor.
var mailLayoutFontNames = map[string]string{
	"system":   "System (like the device)",
	"serif":    "Serif (Georgia)",
	"humanist": "Humanist (Trebuchet, Verdana)",
	"mono":     "Typewriter",
}

const mailLayoutMarker = "{{- /* gmd-layout: "

// mailLayoutDefault are the settings of the program's layout.
func mailLayoutDefault() *mailLayoutVisual {
	return &mailLayoutVisual{
		Background:   "#f1f3f5",
		Card:         "#ffffff",
		Text:         "#212529",
		HeaderBack:   "#222e3c",
		HeaderText:   "#ffffff",
		SubtitleText: "#adb5bd",
		Accent:       mailBlueColor,
		FooterText:   mailMutedColor,
		Font:         "system",
		Width:        560,
		Radius:       10,
		FontSize:     15,
		IconSize:     40,
		ShowIcon:     true,
		ShowSubtitle: true,
		Footer: []mailSpan{
			{
				If:   &mailCond{F: "URL", Op: "set"},
				Kids: []mailSpan{{Href: "URL", Kids: []mailSpan{{F: "URL"}}}},
			},
			{If: &mailCond{F: "URL", Op: "unset"}, Kids: []mailSpan{{F: "Brand.Name"}}},
		},
	}
}

var errMailLayoutValue = errors.New("a layout setting is out of range")

// mailLayoutSource is the layout of the settings.
func mailLayoutSource(m *mailLayoutVisual) (string, error) {
	colors := []string{
		m.Background,
		m.Card,
		m.Text,
		m.HeaderBack,
		m.HeaderText,
		m.SubtitleText,
		m.Accent,
		m.FooterText,
	}
	for i := range colors {
		if !mailColorRe.MatchString(colors[i]) {
			return "", errors.New(logger.JoinStrings("not a color: ", colors[i]))
		}
	}

	font, ok := mailLayoutFonts[m.Font]
	if !ok || m.Width < 320 || m.Width > 960 || m.Radius < 0 || m.Radius > 40 ||
		m.FontSize < 11 || m.FontSize > 22 || m.IconSize < 16 || m.IconSize > 96 {
		return "", errMailLayoutValue
	}

	footer, err := mailSpansSourceLink(
		m.Footer,
		true,
		logger.JoinStrings("color:", m.Accent, ";text-decoration:none"),
	)
	if err != nil {
		return "", err
	}

	settings, err := json.Marshal(m)
	if err != nil {
		return "", err
	}

	px := func(n int) string { return logger.JoinStrings(strconv.Itoa(n), "px") }

	var b strings.Builder

	b.WriteString(logger.JoinStrings(
		mailLayoutMarker, strings.ReplaceAll(string(settings), "*/", `*\/`), " */ -}}\n",
		`{{- /*
  The frame of every HTML mail, made with the visual editor of Mail
  Templates. "content" is the mail's own part.
*/ -}}
<!DOCTYPE html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="margin:0;padding:0;background:`, m.Background, ";font-family:", font, ";color:", m.Text, `">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:`, m.Background, `">
<tr><td align="center" style="padding:24px 12px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:`, px(m.Width), ";background:", m.Card,
		";border-radius:", px(m.Radius), `;overflow:hidden;box-shadow:0 1px 3px rgba(0,0,0,.08)">
<tr><td style="background:`, m.HeaderBack, `;padding:16px 24px">
<table role="presentation" cellpadding="0" cellspacing="0"><tr>`,
	))

	if m.ShowIcon {
		b.WriteString(logger.JoinStrings(
			"\n{{- if .Brand.Icon}}<td style=\"padding-right:12px\"><img src=\"{{.Brand.Icon}}\" width=\"",
			strconv.Itoa(m.IconSize),
			"\" height=\"",
			strconv.Itoa(m.IconSize),
			"\" alt=\"\" style=\"display:block;border:0;border-radius:8px\"></td>{{end}}",
		))
	}

	b.WriteString(logger.JoinStrings(
		"\n<td style=\"color:",
		m.HeaderText,
		";line-height:1.2\"><div style=\"font-size:19px;font-weight:600\">{{.Brand.Name}}</div>",
	))

	if m.ShowSubtitle {
		b.WriteString(
			logger.JoinStrings(
				"{{with .Brand.Subtitle}}<div style=\"font-size:12px;color:",
				m.SubtitleText,
				"\">{{.}}</div>{{end}}",
			),
		)
	}

	b.WriteString(logger.JoinStrings(`</td>
</tr></table>
</td></tr>
<tr><td style="padding:24px;font-size:`, px(m.FontSize), `;line-height:1.55">{{template "content" .}}</td></tr>`))

	if len(m.Footer) > 0 {
		b.WriteString(logger.JoinStrings(
			"\n<tr><td style=\"padding:14px 24px;border-top:1px solid #e9ecef;font-size:12px;color:",
			m.FooterText,
			"\">",
			footer,
			"\n</td></tr>",
		))
	}

	b.WriteString(`
</table>
</td></tr>
</table>
</body>
</html>
`)

	return b.String(), nil
}

// mailLayoutImport reads the settings of a layout: of one the visual
// editor made and nobody changed since, or the program's.
func mailLayoutImport(src string) (*mailLayoutVisual, error) {
	if rest, ok := strings.CutPrefix(src, mailLayoutMarker); ok {
		settings, _, ok := strings.Cut(rest, " */ -}}\n")
		if !ok {
			return nil, errMailNotVisual
		}

		var m mailLayoutVisual

		if err := json.Unmarshal([]byte(settings), &m); err != nil {
			return nil, errMailNotVisual
		}

		if out, err := mailLayoutSource(&m); err != nil || out != src {
			return nil, errors.New("the layout was changed as code")
		}

		return &m, nil
	}

	if def, err := providers.DefaultMailTemplate(
		providers.MailLayout,
		"",
	); err == nil &&
		strings.TrimSpace(def) == strings.TrimSpace(src) {
		return mailLayoutDefault(), nil
	}

	return nil, errors.New("not made with the visual editor")
}
