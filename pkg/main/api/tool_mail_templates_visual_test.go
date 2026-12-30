package api

import (
	"bytes"
	"html"
	htmltemplate "html/template"
	"reflect"
	"regexp"
	"strings"
	"testing"
	texttemplate "text/template"

	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// mailVisualData are two sets of fields: everything set, and nothing.
func mailVisualData() []map[string]any {
	full := map[string]any{
		"User":      "anna",
		"Password":  "pw<1>",
		"Hours":     1,
		"Files":     1,
		"Item":      "The Holiday",
		"Searched":  true,
		"Title":     "Title",
		"Message":   "Line 1\nLine 2",
		"Link":      "https://x.example/l",
		"Lang":      "en",
		"Answer":    "Answer",
		"Question":  "Question",
		"Name":      "Anna",
		"Email":     "a@example.org",
		"Reason":    "Reason",
		"Note":      "Note",
		"Text":      "Text",
		"Problems":  []string{"/a: low", "/b: gone"},
		"Fine":      []string{"/c"},
		"Client":    "TMDb",
		"Recovered": true,
		"Duration":  "5m",
		"Brand": map[string]string{
			"Name": "Brand",
		},
		"URL":        "https://x.example",
		"LoginURL":   "https://x.example/login",
		"AccountURL": "https://x.example/account",
		"Push":       false,
	}
	empty := map[string]any{
		"Hours":     3,
		"Files":     3,
		"Searched":  false,
		"Recovered": false,
		"Problems":  []string{},
		"Fine":      []string{},
		"Brand":     map[string]string{"Name": "Brand"},
		"Push":      true,
	}

	return []map[string]any{full, empty}
}

var mailTagsRe = regexp.MustCompile(`<[^>]+>`)

// mailVisible is what an HTML part shows: its text, white space folded.
func mailVisible(t *testing.T, src string, data map[string]any) (string, string) {
	t.Helper()

	ht, err := htmltemplate.New("m").Parse(src)
	if err != nil {
		t.Fatal(err)
	}

	var b bytes.Buffer
	if err := ht.ExecuteTemplate(&b, "content", data); err != nil {
		t.Fatal(err)
	}

	visible := strings.Join(
		strings.Fields(html.UnescapeString(mailTagsRe.ReplaceAllString(b.String(), " "))),
		" ",
	)

	tt, err := texttemplate.New("m").Parse(src)
	if err != nil {
		t.Fatal(err)
	}

	b.Reset()

	if err := tt.ExecuteTemplate(&b, "subject", data); err != nil {
		t.Fatal(err)
	}

	return visible, strings.Join(strings.Fields(b.String()), " ")
}

// TestMailVisualDefaults: every template of the program (but the layout)
// opens in the visual editor, and what the editor writes from it shows
// the same subject and the same text in the HTML part, with all fields
// set and with none; reading the written template gives the same mail.
func TestMailVisualDefaults(t *testing.T) {
	for i := range providers.MailKinds {
		kind := providers.MailKinds[i].Name
		if kind == providers.MailLayout {
			continue
		}

		for _, lang := range []string{"", "de"} {
			src, err := providers.DefaultMailTemplate(kind, lang)
			if err != nil {
				t.Fatal(err)
			}

			m, err := mailVisualImport(src)
			if err != nil {
				t.Errorf("%s %s: not visual: %v", kind, lang, err)

				continue
			}

			out, err := mailVisualSource(m)
			if err != nil {
				t.Errorf("%s %s: %v", kind, lang, err)

				continue
			}

			for _, data := range mailVisualData() {
				wantHTML, wantSubject := mailVisible(t, src, data)
				gotHTML, gotSubject := mailVisible(t, out, data)

				if gotHTML != wantHTML {
					t.Errorf("%s %s: HTML\n got %s\nwant %s", kind, lang, gotHTML, wantHTML)
				}

				if gotSubject != wantSubject {
					t.Errorf("%s %s: subject %q, want %q", kind, lang, gotSubject, wantSubject)
				}
			}

			again, err := mailVisualImport(out)
			if err != nil {
				t.Errorf("%s %s: written template not visual: %v\n%s", kind, lang, err, out)

				continue
			}

			if !reflect.DeepEqual(again, m) {
				t.Errorf("%s %s: read back differently:\n%+v\n%+v", kind, lang, again, m)
			}

			if _, err := providers.PreviewMailTemplate(kind, lang, out); err != nil {
				t.Errorf("%s %s: written template doesn't render: %v", kind, lang, err)
			}
		}
	}
}

// TestMailVisualSource: the blocks' HTML, the text part made from them,
// texts escaped, and templates that aren't made of blocks refused.
func TestMailVisualSource(t *testing.T) {
	m := &mailVisual{
		Brand: true,
		Subject: []mailSpan{
			{T: "hello "},
			{F: "User"},
			{If: &mailCond{F: "Files", Op: "notone"}, Kids: []mailSpan{{T: "s"}}},
		},
		Blocks: []mailBlock{
			{Type: "badge", Color: "#198754", Spans: []mailSpan{{T: "New"}}},
			{
				Type: "text",
				Spans: []mailSpan{
					{T: "a <b> {{x}} "},
					{B: true, Kids: []mailSpan{{F: "Item"}}},
					{BR: true},
					{Href: "AccountURL", Kids: []mailSpan{{T: "here"}}},
				},
			},
			{
				Type: "details",
				Rows: []mailRow{
					{Label: []mailSpan{{T: "Mail"}}, Value: []mailSpan{{F: "Email"}}},
					{
						If:    &mailCond{F: "Note", Op: "set"},
						Label: []mailSpan{{T: "Note"}},
						Value: []mailSpan{{F: "Note"}},
						Mono:  true,
					},
				},
			},
			{Type: "list", Field: "Problems", If: &mailCond{F: "Problems", Op: "set"}},
			{Type: "button", Field: "Link", Spans: []mailSpan{{T: "Open"}}},
		},
	}

	src, err := mailVisualSource(m)
	if err != nil {
		t.Fatal(err)
	}

	r, err := providers.PreviewMailTemplate("notification", "", src)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}

	for _, want := range []string{"a &lt;b&gt; {{x}} <strong>", "background:#198754", ">here</a>"} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("HTML lacks %q:\n%s", want, r.HTML)
		}
	}

	if !strings.Contains(r.Text, "a <b> {{x}} The Holiday\nhere (") ||
		!strings.Contains(r.Text, "Mail: anna@example.org") {
		t.Errorf("text %q", r.Text)
	}

	if !strings.HasSuffix(r.Subject, "hello annas") {
		t.Errorf("subject %q", r.Subject)
	}

	back, err := mailVisualImport(src)
	if err != nil || !reflect.DeepEqual(back, m) {
		t.Errorf("read back %+v %v", back, err)
	}

	for _, bad := range []string{
		`{{define "subject"}}x{{end}}{{define "text"}}x{{end}}{{define "content"}}<p>{{printf "%d" .Files}}</p>{{end}}`,
		`{{define "subject"}}x{{end}}{{define "text"}}x{{end}}{{define "content"}}<section>x</section>{{end}}`,
		`{{define "subject"}}x{{end}}{{define "text"}}x{{end}}{{define "content"}}<p>{{if and .A .B}}x{{end}}</p>{{end}}`,
	} {
		if _, err := mailVisualImport(bad); err == nil {
			t.Errorf("visual: %s", bad)
		}
	}

	if _, err := mailVisualSource(
		&mailVisual{Blocks: []mailBlock{{Type: "list", Field: "x}}{{evil"}}},
	); err == nil {
		t.Error("a bad field name was written")
	}
}
