package newznab

import (
	"slices"
	"strings"
	"testing"
)

// TestParseNZBContents: the size is the segments' bytes, the files are the
// names their subjects quote; not an NZB is an error.
func TestParseNZBContents(t *testing.T) {
	doc := `<?xml version="1.0" encoding="iso-8859-1" ?>
<!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd">
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
 <file poster="a" date="1" subject="[1/3] - &quot;Movie.2020.1080p.part01.rar&quot; yEnc (1/2)">
  <segments><segment bytes="700000" number="1">a@b</segment><segment bytes="300000" number="2">c@d</segment></segments>
 </file>
 <file poster="a" date="1" subject="[2/3] - &quot;Movie.2020.1080p.exe&quot; yEnc (1/1)">
  <segments><segment bytes="5000" number="1">e@f</segment></segments>
 </file>
 <file poster="a" date="1" subject="no quotes here">
  <segments><segment bytes="10" number="1">g@h</segment></segments>
 </file>
</nzb>`

	c, err := ParseNZBContents(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}

	if c.Size != 1005010 ||
		!slices.Equal(
			c.Files,
			[]string{"Movie.2020.1080p.part01.rar", "Movie.2020.1080p.exe", "no quotes here"},
		) {
		t.Errorf("contents: %+v", c)
	}

	if _, err := ParseNZBContents(
		strings.NewReader(`<html><body>error</body></html>`),
	); err == nil {
		t.Error("an HTML page read as an NZB")
	}
}
