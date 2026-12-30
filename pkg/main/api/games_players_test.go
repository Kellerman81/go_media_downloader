package api

import (
	"strings"
	"testing"
)

// TestInjectBoxedwinePage: the setup follows the shell script in the page
// of 26R1 (quoted src) and 26R2 (minified), the bar opens the body.
func TestInjectBoxedwinePage(t *testing.T) {
	pages := []string{
		`<html><body><div></div><script src="boxedwine-shell.js"></script>` +
			`<script async type="text/javascript" src="boxedwine.js"></script></body></html>`,
		`<!doctypehtml><body><div id=app></div><script src=fsfs.js></script>` +
			`<script src=boxedwine-shell.js></script><script src=boxedwine.js async></script></body></html>`,
	}

	for pageIndex := range pages {
		got, ok := injectBoxedwinePage([]byte(pages[pageIndex]), []byte("<script>SETUP</script>"), []byte("<nav>BAR</nav>"))
		if !ok {
			t.Fatalf("page %d not recognised", pageIndex)
		}

		s := string(got)
		if !strings.Contains(s, "boxedwine-shell.js\"></script>\n<script>SETUP</script>") &&
			!strings.Contains(s, "boxedwine-shell.js></script>\n<script>SETUP</script>") {
			t.Errorf("page %d: setup not after the shell: %s", pageIndex, s)
		}

		if !strings.Contains(s, "<body>\n<nav>BAR</nav>") {
			t.Errorf("page %d: bar missing: %s", pageIndex, s)
		}
	}

	if _, ok := injectBoxedwinePage([]byte("<body>no shell</body>"), nil, nil); ok {
		t.Error("a page without the shell was accepted")
	}
}
