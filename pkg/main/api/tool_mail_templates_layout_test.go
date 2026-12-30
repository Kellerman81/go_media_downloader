package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// TestMailLayoutVisual: the program's layout opens with the default
// settings, which write a layout that renders the same mail; a written
// layout reads back, one changed as code doesn't; bad values are refused.
func TestMailLayoutVisual(t *testing.T) {
	def, err := providers.DefaultMailTemplate(providers.MailLayout, "")
	if err != nil {
		t.Fatal(err)
	}

	m, err := mailLayoutImport(def)
	if err != nil {
		t.Fatal(err)
	}

	out, err := mailLayoutSource(m)
	if err != nil {
		t.Fatal(err)
	}

	want, err := providers.PreviewMailTemplate(providers.MailLayout, "", def)
	if err != nil {
		t.Fatal(err)
	}

	got, err := providers.PreviewMailTemplate(providers.MailLayout, "", out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if got.HTML != want.HTML {
		t.Errorf("default settings render differently:\n%s\n----\n%s", got.HTML, want.HTML)
	}

	back, err := mailLayoutImport(out)
	if err != nil {
		t.Fatal(err)
	}

	back.HeaderBack, back.ShowSubtitle, back.Width = "#123456", false, 700
	back.Footer = []mailSpan{{T: "Sent by */ "}, {F: "Brand.Name"}}

	changed, err := mailLayoutSource(back)
	if err != nil {
		t.Fatal(err)
	}

	r, err := providers.PreviewMailTemplate(providers.MailLayout, "", changed)
	if err != nil {
		t.Fatalf("%v\n%s", err, changed)
	}

	for _, w := range []string{"background:#123456", "max-width:700px", "Sent by */ "} {
		if !strings.Contains(r.HTML, w) {
			t.Errorf("layout lacks %q", w)
		}
	}

	if again, err := mailLayoutImport(changed); err != nil || again.Width != 700 {
		t.Errorf("read back %+v %v", again, err)
	}

	if _, err := mailLayoutImport(
		strings.Replace(changed, "max-width:700px", "max-width:701px", 1),
	); err == nil {
		t.Error("a layout changed as code was read as visual")
	}

	back.Accent = "red;x"
	if _, err := mailLayoutSource(back); err == nil {
		t.Error("a bad color was written")
	}
}
