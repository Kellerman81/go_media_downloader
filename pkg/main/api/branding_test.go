package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBrandDefaults: without settings the site is Go Media Downloader with
// the program's icon.
func TestBrandDefaults(t *testing.T) {
	if name, sub := brandNames(); name != "Go Media" || sub != "Downloader" {
		t.Errorf("names %q %q", name, sub)
	}

	if got := brandIconURL("48x48"); got != "/static/img/icons/icon-48x48.png" {
		t.Errorf("icon %q", got)
	}

	if brandStyle() != nil {
		t.Error("CSS without brand_css")
	}
}

// TestValidBrandIcon: a URL or an existing file.
func TestValidBrandIcon(t *testing.T) {
	file := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	for icon, want := range map[string]bool{
		"":                             true,
		"https://example.org/logo.png": true,
		file:                           true,
		filepath.Dir(file):             false,
		file + ".missing":              false,
		"ftp://example.org/logo.png":   false,
	} {
		if got := validBrandIcon(icon); got != want {
			t.Errorf("%q: %v, want %v", icon, got, want)
		}
	}
}

// TestBrandStyleEnd: own CSS can't close the <style> element.
func TestBrandStyleEnd(t *testing.T) {
	got := styleEndRe.ReplaceAllString(`a{color:red}</STYLE><script>x</script>`, `<\/style`)
	if strings.Contains(strings.ToLower(got), "</style") {
		t.Errorf("not escaped: %s", got)
	}
}
