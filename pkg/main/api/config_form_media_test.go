package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestMediaFormArchiveFolder: the archive folder has the folder browser.
func TestMediaFormArchiveFolder(t *testing.T) {
	s := renderComponentToString(renderMediaForm("movies", 0, &config.MediaTypeConfig{Name: "M"}, "tok"))
	if !strings.Contains(s, `gmdPathBrowse(&#34;media_main_movies_0_ArchivePath&#34;)`) {
		t.Error("no Browse button for ArchivePath")
	}
}
