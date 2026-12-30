package api

import (
	"errors"
	"html"
	"regexp"
	"strconv"
	"strings"
	texttemplate "text/template"
	"text/template/parse"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// The visual editor of Mail Templates: a mail is a list of blocks
// (heading, text, badge, ...) whose texts hold fields, bold parts, links
// and parts shown only under a condition. mailVisualSource writes the
// template of such a mail (subject, text part and HTML part, the text part
// made from the blocks); mailVisualImport reads a template back when it
// is made of the same building blocks, as the program's templates are.

// mailSpan is a piece of text: exactly one of text (T), a field (F, with
// Fn "count" for the number of entries of a list), a line break (BR), or
// a group of Kids: bold (B), a link to the address in the field Href, or
// shown only when If holds.
type mailSpan struct {
	T    string     `json:"t,omitempty"`
	F    string     `json:"f,omitempty"`
	Fn   string     `json:"fn,omitempty"`
	BR   bool       `json:"br,omitempty"`
	B    bool       `json:"b,omitempty"`
	Href string     `json:"href,omitempty"`
	If   *mailCond  `json:"if,omitempty"`
	Kids []mailSpan `json:"kids,omitempty"`
}

// mailCond shows a part only when the field F is set (Op "set"), not set
// ("unset"), is 1 ("one") or isn't 1 ("notone", for plurals).
type mailCond struct {
	F  string `json:"f"`
	Op string `json:"op"`
}

// mailRow is a line of a details table.
type mailRow struct {
	If    *mailCond  `json:"if,omitempty"`
	Label []mailSpan `json:"label"`
	Value []mailSpan `json:"value"`
	Mono  bool       `json:"mono,omitempty"`
}

// mailBlock is a part of the mail. Type: heading, text (Style "", muted,
// small, caption), badge (Color), details (Rows), value (Spans the label,
// Value the value), note (Style "", accent, muted), button (Spans the
// label, Field the address), list (Field), divider.
type mailBlock struct {
	Type  string     `json:"type"`
	If    *mailCond  `json:"if,omitempty"`
	Spans []mailSpan `json:"spans,omitempty"`
	Value []mailSpan `json:"value,omitempty"`
	Rows  []mailRow  `json:"rows,omitempty"`
	Style string     `json:"style,omitempty"`
	Color string     `json:"color,omitempty"`
	Field string     `json:"field,omitempty"`
}

// mailVisual is a mail of the visual editor; Brand puts the brand's name
// in front of the subject of mails (not of push titles).
type mailVisual struct {
	Brand   bool        `json:"brand"`
	Subject []mailSpan  `json:"subject"`
	Blocks  []mailBlock `json:"blocks"`
}

// mailField is a field the templates of a kind can use.
type mailField struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
	// Kind: text, link (an address), list, flag (true or false), number.
	Kind string `json:"kind"`
}

// mailFieldInfo describes the fields of the mails (providers.MailKinds).
var mailFieldInfo = map[string]mailField{
	"User":           {Desc: "the account's user name", Kind: "text"},
	"Password":       {Desc: "the password", Kind: "text"},
	"Hours":          {Desc: "how many hours the password works", Kind: "number"},
	"Item":           {Desc: "the title (movie, series, album, ...)", Kind: "text"},
	"Title":          {Desc: "the message's title", Kind: "text"},
	"Message":        {Desc: "the message's text", Kind: "text"},
	"Link":           {Desc: "the page it is about", Kind: "link"},
	"Lang":           {Desc: "the language code of the recipient (en, de, ...)", Kind: "text"},
	"Searched":       {Desc: "set when the title is searched again", Kind: "flag"},
	"Answer":         {Desc: "the admin's answer", Kind: "text"},
	"Question":       {Desc: "the account's message that was answered", Kind: "text"},
	"Name":           {Desc: "the name the person entered", Kind: "text"},
	"Email":          {Desc: "the mail address the person entered", Kind: "text"},
	"Reason":         {Desc: "the reason given", Kind: "text"},
	"Note":           {Desc: "the account's own words (may be empty)", Kind: "text"},
	"Text":           {Desc: "the message (shortened)", Kind: "text"},
	"Files":          {Desc: "the number of files", Kind: "number"},
	"Problems":       {Desc: "the paths with a problem (path: state)", Kind: "list"},
	"Fine":           {Desc: "the paths that are fine again", Kind: "list"},
	"Client":         {Desc: "the outside service", Kind: "text"},
	"Recovered":      {Desc: "set when the service works again", Kind: "flag"},
	"Duration":       {Desc: "how long the problem lasted (when recovered)", Kind: "text"},
	"Brand.Name":     {Desc: "the brand's name (brand_name)", Kind: "text"},
	"Brand.Subtitle": {Desc: "the brand's subtitle (brand_subtitle)", Kind: "text"},
	"Brand.Icon":     {Desc: "the address of the brand's icon (brand_icon)", Kind: "link"},
	"URL":            {Desc: "the web interface's address", Kind: "link"},
	"LoginURL":       {Desc: "the sign-in page", Kind: "link"},
	"AccountURL":     {Desc: "the account page (My Account)", Kind: "link"},
	"Push":           {Desc: "set when the text goes as a push message, not a mail", Kind: "flag"},
}

// mailLayoutFields are the fields every mail has (from the layout).
var mailLayoutFields = []string{"Brand.Name", "URL", "LoginURL", "AccountURL", "Push"}

// mailFieldsOf are the fields of a kind: its own, then the layout's.
func mailFieldsOf(kind *providers.MailKind) []mailField {
	names := strings.Fields(kind.Fields)

	out := make([]mailField, 0, len(names)+len(mailLayoutFields))
	seen := make(map[string]bool)

	add := func(name string) {
		if seen[name] {
			return
		}

		seen[name] = true

		f := mailFieldInfo[name]

		f.Name = name

		if f.Kind == "" {
			f.Kind = "text"
		}

		out = append(out, f)
	}

	for i := range names {
		add(strings.TrimPrefix(names[i], "."))
	}

	for i := range mailLayoutFields {
		add(mailLayoutFields[i])
	}

	return out
}

// Badge colors and the styles of the blocks.
const (
	mailBlueColor  = "#3b7ddd"
	mailMutedColor = "#6c757d"
	mailBoxBack    = "#f8f9fa"
	mailMono       = "font-family:Consolas,Menlo,monospace"
	mailButtonCSS  = "display:inline-block;background:" + mailBlueColor + ";color:#ffffff;text-decoration:none;padding:10px 20px;border-radius:6px;font-weight:600"
	mailBadgeCSS   = "display:inline-block;padding:3px 10px;border-radius:999px;font-size:12px;font-weight:600;color:#ffffff;background:"
)

var (
	mailTextStyles = map[string]string{
		"":        "margin:0 0 16px;white-space:pre-line",
		"muted":   "margin:0 0 16px;white-space:pre-line;color:" + mailMutedColor,
		"small":   "margin:0 0 16px;white-space:pre-line;color:" + mailMutedColor + ";font-size:13px",
		"caption": "margin:0 0 4px;font-size:12px;color:" + mailMutedColor,
	}
	mailNoteStyles = map[string]string{
		"":       "margin:0 0 16px;padding:8px 12px;border-left:4px solid #dee2e6;white-space:pre-line",
		"accent": "margin:0 0 16px;padding:12px 16px;border-left:4px solid " + mailBlueColor + ";background:" + mailBoxBack + ";white-space:pre-line",
		"muted":  "margin:0 0 16px;padding:8px 12px;border-left:4px solid #dee2e6;color:" + mailMutedColor + ";font-size:13px;white-space:pre-line",
	}
	mailColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
	mailFieldRe = regexp.MustCompile(`^[A-Z][A-Za-z]*(\.[A-Z][A-Za-z]*)?$`)
)

var errMailNotVisual = errors.New("not made of the visual editor's blocks")

// mailCondAction is the {{if}} of a condition.
func mailCondAction(c *mailCond) (string, error) {
	if c == nil || !mailFieldRe.MatchString(c.F) {
		return "", errors.New("a condition without a field")
	}

	switch c.Op {
	case "", "set":
		return logger.JoinStrings("{{if .", c.F, "}}"), nil
	case "unset":
		return logger.JoinStrings("{{if not .", c.F, "}}"), nil
	case "one":
		return logger.JoinStrings("{{if eq .", c.F, " 1}}"), nil
	case "notone":
		return logger.JoinStrings("{{if ne .", c.F, " 1}}"), nil
	}

	return "", errors.New(logger.JoinStrings("unknown condition ", c.Op))
}

// mailWrap wraps s in the condition c (none: s).
func mailWrap(c *mailCond, s string) (string, error) {
	if c == nil || s == "" {
		return s, nil
	}

	open, err := mailCondAction(c)
	if err != nil {
		return "", err
	}

	return logger.JoinStrings(open, s, "{{end}}"), nil
}

// mailTplText is literal text in a template: "{{" can't stand there.
func mailTplText(s string) string {
	return strings.ReplaceAll(s, "{{", `{{"{{"}}`)
}

func mailFieldAction(f, fn string) (string, error) {
	if !mailFieldRe.MatchString(f) {
		return "", errors.New(logger.JoinStrings("unknown field ", f))
	}

	if fn == "count" {
		return logger.JoinStrings("{{len .", f, "}}"), nil
	}

	return logger.JoinStrings("{{.", f, "}}"), nil
}

// mailSpansSource writes spans for the HTML part (asHTML) or the text part.
func mailSpansSource(spans []mailSpan, asHTML bool) (string, error) {
	return mailSpansSourceLink(spans, asHTML, "color:"+mailBlueColor)
}

// mailSpansSourceLink is mailSpansSource with the style of its links.
func mailSpansSourceLink(spans []mailSpan, asHTML bool, linkStyle string) (string, error) {
	var b strings.Builder

	for i := range spans {
		s := &spans[i]

		switch {
		case s.F != "":
			a, err := mailFieldAction(s.F, s.Fn)
			if err != nil {
				return "", err
			}

			b.WriteString(a)

		case s.BR:
			b.WriteString(map[bool]string{true: "<br>", false: "\n"}[asHTML])
		case s.If != nil:
			kids, err := mailSpansSourceLink(s.Kids, asHTML, linkStyle)
			if err != nil {
				return "", err
			}

			w, err := mailWrap(s.If, kids)
			if err != nil {
				return "", err
			}

			b.WriteString(w)

		case s.Href != "":
			kids, err := mailSpansSourceLink(s.Kids, asHTML, linkStyle)
			if err != nil {
				return "", err
			}

			a, err := mailFieldAction(s.Href, "")
			if err != nil {
				return "", err
			}

			if asHTML {
				b.WriteString(
					logger.JoinStrings(`<a href="`, a, `" style="`, linkStyle, `">`, kids, "</a>"),
				)
			} else {
				b.WriteString(logger.JoinStrings(kids, " (", a, ")"))
			}

		case s.B:
			kids, err := mailSpansSourceLink(s.Kids, asHTML, linkStyle)
			if err != nil {
				return "", err
			}

			if asHTML {
				kids = logger.JoinStrings("<strong>", kids, "</strong>")
			}

			b.WriteString(kids)

		default:
			t := s.T
			if asHTML {
				t = html.EscapeString(t)
			}

			b.WriteString(mailTplText(t))
		}
	}

	return b.String(), nil
}

// mailBlockSource is a block's HTML and its text ("" none: badges,
// dividers).
func mailBlockSource(bl *mailBlock) (string, string, error) {
	spans := func(s []mailSpan) (string, string, error) {
		h, err := mailSpansSource(s, true)
		if err != nil {
			return "", "", err
		}

		t, err := mailSpansSource(s, false)

		return h, t, err
	}

	h, t, err := spans(bl.Spans)
	if err != nil {
		return "", "", err
	}

	switch bl.Type {
	case "heading":
		return logger.JoinStrings(
			`<p style="margin:0 0 8px;font-size:18px;font-weight:600">`,
			h,
			"</p>",
		), t, nil

	case "text":
		css, ok := mailTextStyles[bl.Style]
		if !ok {
			return "", "", errors.New(logger.JoinStrings("unknown text style ", bl.Style))
		}

		return logger.JoinStrings(`<p style="`, css, `">`, h, "</p>"), t, nil

	case "badge":
		color := bl.Color
		if !mailColorRe.MatchString(color) {
			color = mailBlueColor
		}

		return logger.JoinStrings(
			`<p style="margin:0 0 12px"><span style="`,
			mailBadgeCSS,
			color,
			`">`,
			h,
			"</span></p>",
		), "", nil

	case "note":
		css, ok := mailNoteStyles[bl.Style]
		if !ok {
			return "", "", errors.New(logger.JoinStrings("unknown note style ", bl.Style))
		}

		return logger.JoinStrings(`<div style="`, css, `">`, h, "</div>"), t, nil

	case "value":
		vh, vt, err := spans(bl.Value)
		if err != nil {
			return "", "", err
		}

		return logger.JoinStrings(
			`<p style="margin:0 0 16px;padding:12px 16px;background:`,
			mailBoxBack,
			`;border-radius:8px"><span style="color:`,
			mailMutedColor,
			`">`,
			h,
			`</span><br><span style="font-size:18px;font-weight:600;`,
			mailMono,
			`">`,
			vh,
			"</span></p>",
		), logger.JoinStrings(t, ": ", vt), nil

	case "details":
		var hb, tb strings.Builder

		hb.WriteString(
			`<table role="presentation" cellpadding="0" cellspacing="0" style="margin:0 0 16px;background:` + mailBoxBack + `;border-radius:8px;width:100%">`,
		)

		for i := range bl.Rows {
			r := &bl.Rows[i]

			lh, lt, err := spans(r.Label)
			if err != nil {
				return "", "", err
			}

			vh, vt, err := spans(r.Value)
			if err != nil {
				return "", "", err
			}

			mono := ""
			if r.Mono {
				mono = ";" + mailMono
			}

			row, err := mailWrap(r.If, logger.JoinStrings(
				`<tr><td style="padding:6px 16px;color:`, mailMutedColor, `;width:110px">`, lh,
				`</td><td style="padding:6px 16px`, mono, `">`, vh, "</td></tr>",
			))
			if err != nil {
				return "", "", err
			}

			hb.WriteString(row)

			line, err := mailWrap(r.If, logger.JoinStrings(lt, ": ", vt, "\n"))
			if err != nil {
				return "", "", err
			}

			tb.WriteString(line)
		}

		hb.WriteString("</table>")

		return hb.String(), strings.TrimSuffix(tb.String(), "\n"), nil

	case "button":
		a, err := mailFieldAction(bl.Field, "")
		if err != nil {
			return "", "", err
		}

		// A button shows only when it has an address.
		bh, _ := mailWrap(
			&mailCond{F: bl.Field},
			logger.JoinStrings(
				`<p style="margin:0 0 16px"><a href="`,
				a,
				`" style="`,
				mailButtonCSS,
				`">`,
				h,
				"</a></p>",
			),
		)
		bt, _ := mailWrap(&mailCond{F: bl.Field}, logger.JoinStrings(t, ": ", a))

		return bh, bt, nil

	case "list":
		if !mailFieldRe.MatchString(bl.Field) {
			return "", "", errors.New("a list without a field")
		}

		return logger.JoinStrings(
				`<ul style="margin:0 0 16px;padding-left:20px">{{range .`,
				bl.Field,
				"}}<li>{{.}}</li>{{end}}</ul>",
			),
			logger.JoinStrings(
				"{{range .",
				bl.Field,
				"}}- {{.}}\n{{end}}",
			), nil

	case "divider":
		return `<hr style="margin:0 0 16px;border:0;border-top:1px solid #e9ecef">`, "", nil
	}

	return "", "", errors.New(logger.JoinStrings("unknown block ", bl.Type))
}

// mailVisualSource is the template of a visual mail.
func mailVisualSource(m *mailVisual) (string, error) {
	subject, err := mailSpansSource(m.Subject, false)
	if err != nil {
		return "", err
	}

	if m.Brand {
		subject = logger.JoinStrings("{{if not .Push}}{{.Brand.Name}}: {{end}}", subject)
	}

	var hb, tb strings.Builder

	for i := range m.Blocks {
		h, t, err := mailBlockSource(&m.Blocks[i])
		if err != nil {
			return "", err
		}

		if h, err = mailWrap(m.Blocks[i].If, h); err != nil {
			return "", err
		}

		if hb.Len() > 0 {
			hb.WriteString("\n")
		}

		hb.WriteString(h)

		// The text part: the blocks a blank line apart (the text is
		// trimmed, so a leading one does no harm).
		if t != "" {
			if t, err = mailWrap(m.Blocks[i].If, logger.JoinStrings("\n\n", t)); err != nil {
				return "", err
			}

			tb.WriteString(t)
		}
	}

	return logger.JoinStrings(
		"{{- /* Made with the visual editor of Mail Templates. */ -}}\n",
		`{{define "subject"}}`, strings.ReplaceAll(subject, "\n", " "), "{{end}}\n\n",
		`{{define "text"}}`, tb.String(), "{{end}}\n\n",
		`{{define "content"}}`, hb.String(), "{{end}}\n",
	), nil
}

// ---- reading a template back ----

// mailNode is a template's HTML part as a tree: an element (Tag, Attrs
// with fields as \x00n\x00), text, a field, a condition (Then, Else) or a
// range over a list.
type mailNode struct {
	Tag    string
	Attrs  string
	Text   string
	Field  string
	Fn     string
	Dot    bool
	If     *mailCond
	Range  string
	Kids   []*mailNode
	Else   []*mailNode
	inElse bool
}

// mailActionRef is a field or control action standing in an HTML string.
type mailActionRef struct {
	kind  string // field, dot, if, else, end, range
	field string
	fn    string
	cond  *mailCond
}

// mailCondOf reads an {{if}}'s pipe: .X, not .X, eq .X 1, ne .X 1.
func mailCondOf(p *parse.PipeNode) (*mailCond, error) {
	if p == nil || len(p.Cmds) != 1 || len(p.Decl) > 0 {
		return nil, errMailNotVisual
	}

	args := p.Cmds[0].Args

	switch len(args) {
	case 1:
		if f, ok := mailFieldName(args[0]); ok {
			return &mailCond{F: f, Op: "set"}, nil
		}

	case 2:
		id, ok := args[0].(*parse.IdentifierNode)
		if !ok || id.Ident != "not" {
			break
		}

		if f, ok := mailFieldName(args[1]); ok {
			return &mailCond{F: f, Op: "unset"}, nil
		}

	case 3:
		id, ok := args[0].(*parse.IdentifierNode)
		num, isNum := args[2].(*parse.NumberNode)

		if !ok || !isNum || num.Text != "1" || (id.Ident != "eq" && id.Ident != "ne") {
			break
		}

		if f, ok := mailFieldName(args[1]); ok {
			return &mailCond{
				F:  f,
				Op: map[bool]string{true: "one", false: "notone"}[id.Ident == "eq"],
			}, nil
		}
	}

	return nil, errMailNotVisual
}

func mailFieldName(n parse.Node) (string, bool) {
	f, ok := n.(*parse.FieldNode)
	if !ok {
		return "", false
	}

	return strings.Join(f.Ident, "."), true
}

// mailInvert is the opposite of a condition (an {{else}}).
func mailInvert(c *mailCond) *mailCond {
	op := map[string]string{"set": "unset", "unset": "set", "one": "notone", "notone": "one"}[c.Op]

	return &mailCond{F: c.F, Op: op}
}

// mailFlatten writes the nodes of a template as one string, actions as
// \x00n\x00 into refs; {{template}} calls are written out.
func mailFlatten(
	t *texttemplate.Template,
	nodes []parse.Node,
	refs *[]mailActionRef,
	b *strings.Builder,
	depth int,
) error {
	if depth > 5 {
		return errMailNotVisual
	}

	ref := func(r mailActionRef) {
		*refs = append(*refs, r)
		b.WriteString(logger.JoinStrings("\x00", strconv.Itoa(len(*refs)-1), "\x00"))
	}

	for i := range nodes {
		switch n := nodes[i].(type) {
		case *parse.TextNode:
			if strings.ContainsRune(string(n.Text), 0) {
				return errMailNotVisual
			}

			b.Write(n.Text)

		case *parse.CommentNode:
		case *parse.ActionNode:
			if len(n.Pipe.Decl) > 0 || len(n.Pipe.Cmds) != 1 {
				return errMailNotVisual
			}

			args := n.Pipe.Cmds[0].Args

			switch {
			case len(args) == 1:
				if _, ok := args[0].(*parse.DotNode); ok {
					ref(mailActionRef{kind: "dot"})

					continue
				}

				if s, ok := args[0].(*parse.StringNode); ok {
					b.WriteString(s.Text)

					continue
				}

				f, ok := mailFieldName(args[0])
				if !ok {
					return errMailNotVisual
				}

				ref(mailActionRef{kind: "field", field: f})

			case len(args) == 2:
				id, ok := args[0].(*parse.IdentifierNode)
				f, isField := mailFieldName(args[1])

				if !ok || id.Ident != "len" || !isField {
					return errMailNotVisual
				}

				ref(mailActionRef{kind: "field", field: f, fn: "count"})

			default:
				return errMailNotVisual
			}

		case *parse.IfNode:
			c, err := mailCondOf(n.Pipe)
			if err != nil {
				return err
			}

			ref(mailActionRef{kind: "if", cond: c})

			if err := mailFlatten(t, n.List.Nodes, refs, b, depth); err != nil {
				return err
			}

			if n.ElseList != nil {
				ref(mailActionRef{kind: "else"})

				if err := mailFlatten(t, n.ElseList.Nodes, refs, b, depth); err != nil {
					return err
				}
			}

			ref(mailActionRef{kind: "end"})

		case *parse.RangeNode:
			if n.ElseList != nil || len(n.Pipe.Decl) > 0 || len(n.Pipe.Cmds) != 1 ||
				len(n.Pipe.Cmds[0].Args) != 1 {
				return errMailNotVisual
			}

			f, ok := mailFieldName(n.Pipe.Cmds[0].Args[0])
			if !ok {
				return errMailNotVisual
			}

			ref(mailActionRef{kind: "range", field: f})

			if err := mailFlatten(t, n.List.Nodes, refs, b, depth); err != nil {
				return err
			}

			ref(mailActionRef{kind: "end"})

		case *parse.TemplateNode:
			sub := t.Lookup(n.Name)
			if sub == nil || sub.Tree == nil {
				return errMailNotVisual
			}

			if err := mailFlatten(t, sub.Root.Nodes, refs, b, depth+1); err != nil {
				return err
			}

		default:
			return errMailNotVisual
		}
	}

	return nil
}

var (
	mailTagRe = regexp.MustCompile(`<(/?)([a-zA-Z0-9]+)([^>]*)>`)
	mailRefRe = regexp.MustCompile("\x00([0-9]+)\x00")
)

// mailVoid are elements without an end tag.
var mailVoid = map[string]bool{"br": true, "hr": true, "img": true}

// mailTree builds the tree of a template's flattened HTML part.
func mailTree(s string, refs []mailActionRef) ([]*mailNode, error) {
	root := &mailNode{Tag: "#root"}
	stack := []*mailNode{root}

	add := func(n *mailNode) {
		top := stack[len(stack)-1]
		if top.inElse {
			top.Else = append(top.Else, n)
		} else {
			top.Kids = append(top.Kids, n)
		}
	}

	text := func(t string) error {
		for t != "" {
			loc := mailRefRe.FindStringSubmatchIndex(t)
			if loc == nil {
				add(&mailNode{Text: html.UnescapeString(t)})

				return nil
			}

			if loc[0] > 0 {
				add(&mailNode{Text: html.UnescapeString(t[:loc[0]])})
			}

			idx, _ := strconv.Atoi(t[loc[2]:loc[3]])
			r := refs[idx]

			switch r.kind {
			case "field":
				add(&mailNode{Field: r.field, Fn: r.fn})
			case "dot":
				add(&mailNode{Dot: true})
			case "if":
				n := &mailNode{If: r.cond}
				add(n)

				stack = append(stack, n)

			case "range":
				n := &mailNode{Range: r.field}
				add(n)

				stack = append(stack, n)

			case "else":
				top := stack[len(stack)-1]
				if top.If == nil || top.inElse {
					return errMailNotVisual
				}

				top.inElse = true

			case "end":
				top := stack[len(stack)-1]
				if top.If == nil && top.Range == "" {
					return errMailNotVisual
				}

				stack = stack[:len(stack)-1]
			}

			t = t[loc[1]:]
		}

		return nil
	}

	pos := 0
	tags := mailTagRe.FindAllStringSubmatchIndex(s, -1)

	for ti := range tags {
		m := tags[ti]
		if err := text(s[pos:m[0]]); err != nil {
			return nil, err
		}

		pos = m[1]

		closing, tag, attrs := s[m[2]:m[3]] == "/", strings.ToLower(s[m[4]:m[5]]), s[m[6]:m[7]]

		if closing {
			top := stack[len(stack)-1]
			if top.Tag != tag {
				return nil, errMailNotVisual
			}

			stack = stack[:len(stack)-1]

			continue
		}

		n := &mailNode{Tag: tag, Attrs: attrs}
		add(n)

		if !mailVoid[tag] && !strings.HasSuffix(attrs, "/") {
			stack = append(stack, n)
		}
	}

	if err := text(s[pos:]); err != nil {
		return nil, err
	}

	if len(stack) != 1 {
		return nil, errMailNotVisual
	}

	return root.Kids, nil
}

// mailStyle is an element's style attribute.
func mailStyle(attrs string) string {
	_, after, ok := strings.Cut(attrs, `style="`)
	if !ok {
		return ""
	}

	style, _, _ := strings.Cut(after, `"`)

	return style
}

// mailHrefField is the field an element's href is ("" none).
func mailHrefField(attrs string, refs []mailActionRef) string {
	_, after, ok := strings.Cut(attrs, `href="`)
	if !ok {
		return ""
	}

	href, _, _ := strings.Cut(after, `"`)

	m := mailRefRe.FindStringSubmatch(href)
	if m == nil || m[0] != href {
		return ""
	}

	idx, _ := strconv.Atoi(m[1])
	if refs[idx].kind != "field" || refs[idx].fn != "" {
		return ""
	}

	return refs[idx].field
}

// mailBlank reports whether nodes are only white space.
func mailBlank(nodes []*mailNode) bool {
	for _, n := range nodes {
		if n.Tag != "" || n.Field != "" || n.Dot || n.If != nil || n.Range != "" ||
			strings.TrimSpace(n.Text) != "" {
			return false
		}
	}

	return true
}

// mailInline reads the inside of a block as spans.
func mailInline(nodes []*mailNode, refs []mailActionRef) ([]mailSpan, error) {
	var out []mailSpan

	for _, n := range nodes {
		switch {
		case n.Field != "":
			out = append(out, mailSpan{F: n.Field, Fn: n.Fn})
		case n.Dot, n.Range != "":
			return nil, errMailNotVisual
		case n.If != nil:
			kids, err := mailInline(n.Kids, refs)
			if err != nil {
				return nil, err
			}

			if len(kids) > 0 {
				out = append(out, mailSpan{If: n.If, Kids: kids})
			}

			if len(n.Else) == 0 {
				break
			}

			other, err := mailInline(n.Else, refs)
			if err != nil {
				return nil, err
			}

			out = append(out, mailSpan{If: mailInvert(n.If), Kids: other})

		case n.Tag == "br":
			out = append(out, mailSpan{BR: true})
		case n.Tag == "strong" || n.Tag == "b":
			kids, err := mailInline(n.Kids, refs)
			if err != nil {
				return nil, err
			}

			out = append(out, mailSpan{B: true, Kids: kids})

		case n.Tag == "a":
			f := mailHrefField(n.Attrs, refs)
			if f == "" {
				return nil, errMailNotVisual
			}

			kids, err := mailInline(n.Kids, refs)
			if err != nil {
				return nil, err
			}

			out = append(out, mailSpan{Href: f, Kids: kids})

		case n.Tag == "span" || n.Tag == "em" || n.Tag == "i":
			kids, err := mailInline(n.Kids, refs)
			if err != nil {
				return nil, err
			}

			out = append(out, kids...)

		case n.Tag != "":
			return nil, errMailNotVisual
		default:
			if n.Text == "" {
				continue
			}

			if l := len(out); l > 0 && out[l-1].T != "" {
				out[l-1].T += n.Text
			} else {
				out = append(out, mailSpan{T: n.Text})
			}
		}
	}

	return out, nil
}

// mailElems are the element children of nodes (white space skipped);
// false when there is something else.
func mailElems(nodes []*mailNode) ([]*mailNode, bool) {
	var out []*mailNode

	for _, n := range nodes {
		if n.Tag != "" {
			out = append(out, n)
		} else if !mailBlank([]*mailNode{n}) {
			return nil, false
		}
	}

	return out, true
}

// mailBlockOf reads one element of the HTML part as a block.
func mailBlockOf(n *mailNode, refs []mailActionRef) (mailBlock, error) {
	style := mailStyle(n.Attrs)

	switch n.Tag {
	case "hr":
		return mailBlock{Type: "divider"}, nil
	case "ul":
		var rng *mailNode

		for _, k := range n.Kids {
			if k.Range != "" {
				rng = k
			} else if !mailBlank([]*mailNode{k}) {
				return mailBlock{}, errMailNotVisual
			}
		}

		if rng == nil {
			return mailBlock{}, errMailNotVisual
		}

		li, ok := mailElems(rng.Kids)
		if !ok || len(li) != 1 || li[0].Tag != "li" || len(li[0].Kids) != 1 || !li[0].Kids[0].Dot {
			return mailBlock{}, errMailNotVisual
		}

		return mailBlock{Type: "list", Field: rng.Range}, nil

	case "div":
		spans, err := mailInline(n.Kids, refs)
		if err != nil {
			return mailBlock{}, err
		}

		st := ""
		if strings.Contains(style, mailBlueColor) {
			st = "accent"
		} else if strings.Contains(style, "color:"+mailMutedColor) {
			st = "muted"
		}

		return mailBlock{Type: "note", Style: st, Spans: spans}, nil

	case "table":
		return mailDetailsOf(n, refs)
	case "p":
	default:
		return mailBlock{}, errMailNotVisual
	}

	elems, onlyElems := mailElems(n.Kids)

	// A badge or a button: one span or link alone in the paragraph.
	if onlyElems && len(elems) == 1 {
		e := elems[0]
		es := mailStyle(e.Attrs)

		if e.Tag == "span" && strings.Contains(es, "border-radius:999px") {
			spans, err := mailInline(e.Kids, refs)
			if err != nil {
				return mailBlock{}, err
			}

			color := mailBlueColor
			if _, c, ok := strings.Cut(es, "background:"); ok {
				c, _, _ = strings.Cut(c, ";")
				if mailColorRe.MatchString(c) {
					color = c
				}
			}

			return mailBlock{Type: "badge", Color: color, Spans: spans}, nil
		}

		if e.Tag == "a" && strings.Contains(es, "display:inline-block") {
			f := mailHrefField(e.Attrs, refs)
			if f == "" {
				return mailBlock{}, errMailNotVisual
			}

			spans, err := mailInline(e.Kids, refs)
			if err != nil {
				return mailBlock{}, err
			}

			return mailBlock{Type: "button", Field: f, Spans: spans}, nil
		}
	}

	// A highlighted value: label <br> value in a box.
	if strings.Contains(style, "background:") && onlyElems && len(elems) == 3 &&
		elems[0].Tag == "span" &&
		elems[1].Tag == "br" &&
		elems[2].Tag == "span" {
		label, err := mailInline(elems[0].Kids, refs)
		if err != nil {
			return mailBlock{}, err
		}

		value, err := mailInline(elems[2].Kids, refs)
		if err != nil {
			return mailBlock{}, err
		}

		return mailBlock{Type: "value", Spans: label, Value: value}, nil
	}

	spans, err := mailInline(n.Kids, refs)
	if err != nil {
		return mailBlock{}, err
	}

	switch {
	case strings.Contains(style, "font-weight:600") && (strings.Contains(style, "font-size:17px") || strings.Contains(style, "font-size:18px")):
		return mailBlock{Type: "heading", Spans: spans}, nil
	case strings.Contains(style, "font-size:12px"):
		return mailBlock{Type: "text", Style: "caption", Spans: spans}, nil
	case strings.Contains(style, "font-size:13px"):
		return mailBlock{Type: "text", Style: "small", Spans: spans}, nil
	case strings.Contains(style, "color:"+mailMutedColor):
		return mailBlock{Type: "text", Style: "muted", Spans: spans}, nil
	}

	return mailBlock{Type: "text", Spans: spans}, nil
}

// mailDetailsOf reads a table of label and value rows.
func mailDetailsOf(n *mailNode, refs []mailActionRef) (mailBlock, error) {
	bl := mailBlock{Type: "details"}

	var rows func(nodes []*mailNode, cond *mailCond) error

	rows = func(nodes []*mailNode, cond *mailCond) error {
		for _, k := range nodes {
			switch {
			case k.If != nil:
				if cond != nil {
					return errMailNotVisual
				}

				if err := rows(k.Kids, k.If); err != nil {
					return err
				}

				if err := rows(k.Else, mailInvert(k.If)); err != nil {
					return err
				}

			case k.Tag == "tbody":
				if err := rows(k.Kids, cond); err != nil {
					return err
				}

			case k.Tag == "tr":
				tds, ok := mailElems(k.Kids)
				if !ok || len(tds) != 2 || tds[0].Tag != "td" || tds[1].Tag != "td" {
					return errMailNotVisual
				}

				label, err := mailInline(tds[0].Kids, refs)
				if err != nil {
					return err
				}

				value, err := mailInline(tds[1].Kids, refs)
				if err != nil {
					return err
				}

				vs := mailStyle(tds[1].Attrs)
				if strings.Contains(vs, "font-weight:600") && len(value) > 0 {
					value = []mailSpan{{B: true, Kids: value}}
				}

				bl.Rows = append(bl.Rows, mailRow{
					If: cond, Label: label, Value: value,
					Mono: strings.Contains(vs, "monospace"),
				})

			case k.Tag != "" || !mailBlank([]*mailNode{k}):
				return errMailNotVisual
			}
		}

		return nil
	}

	if err := rows(n.Kids, nil); err != nil {
		return bl, err
	}

	return bl, nil
}

// mailBlocksOf reads the HTML part's top level as blocks; cond is the
// condition around them.
func mailBlocksOf(nodes []*mailNode, cond *mailCond, refs []mailActionRef) ([]mailBlock, error) {
	var out []mailBlock

	for _, n := range nodes {
		switch {
		case n.If != nil:
			if cond != nil {
				return nil, errMailNotVisual
			}

			then, err := mailBlocksOf(n.Kids, n.If, refs)
			if err != nil {
				return nil, err
			}

			other, err := mailBlocksOf(n.Else, mailInvert(n.If), refs)
			if err != nil {
				return nil, err
			}

			out = append(append(out, then...), other...)

		case n.Tag != "":
			bl, err := mailBlockOf(n, refs)
			if err != nil {
				return nil, err
			}

			bl.If = cond
			// A button shows only with its address anyway.
			if bl.Type == "button" && cond != nil && cond.F == bl.Field && cond.Op == "set" {
				bl.If = nil
			}

			out = append(out, bl)

		case !mailBlank([]*mailNode{n}):
			return nil, errMailNotVisual
		}
	}

	return out, nil
}

// mailVisualImport reads a template as a visual mail.
func mailVisualImport(src string) (*mailVisual, error) {
	t, err := texttemplate.New("mail").Parse(src)
	if err != nil {
		return nil, err
	}

	subject, content := t.Lookup("subject"), t.Lookup("content")
	if subject == nil || content == nil || t.Lookup("text") == nil {
		return nil, errMailNotVisual
	}

	m := &mailVisual{}

	// The subject: the brand's name in front (not of push titles), then
	// text, fields and conditions.
	nodes := subject.Root.Nodes
	if len(nodes) > 0 {
		if n, ok := nodes[0].(*parse.IfNode); ok && n.ElseList == nil {
			c, err := mailCondOf(n.Pipe)
			if err == nil && c.F == "Push" && c.Op == "unset" &&
				strings.TrimSpace(n.List.String()) == "{{.Brand.Name}}:" {
				m.Brand = true
				nodes = nodes[1:]
			}
		}
	}

	var refs []mailActionRef

	var b strings.Builder

	if err := mailFlatten(t, nodes, &refs, &b, 0); err != nil {
		return nil, err
	}

	if strings.ContainsAny(b.String(), "<>") {
		return nil, errMailNotVisual
	}

	tree, err := mailTree(b.String(), refs)
	if err != nil {
		return nil, err
	}

	if m.Subject, err = mailInline(tree, refs); err != nil {
		return nil, err
	}

	for i := range m.Subject {
		if m.Subject[i].B || m.Subject[i].Href != "" || m.Subject[i].BR {
			return nil, errMailNotVisual
		}
	}

	refs = nil

	b.Reset()

	if err := mailFlatten(t, content.Root.Nodes, &refs, &b, 0); err != nil {
		return nil, err
	}

	if tree, err = mailTree(b.String(), refs); err != nil {
		return nil, err
	}

	if m.Blocks, err = mailBlocksOf(tree, nil, refs); err != nil {
		return nil, err
	}

	if m.Subject == nil {
		m.Subject = make([]mailSpan, 0)
	}

	if m.Blocks == nil {
		m.Blocks = make([]mailBlock, 0)
	}

	return m, nil
}
