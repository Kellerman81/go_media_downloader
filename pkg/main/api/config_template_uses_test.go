package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestRenderTemplateUses: a used path lists its media group with the
// setting and a link to the media page; an unused downloader says so.
func TestRenderTemplateUses(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Downloader: []config.DownloaderConfig{{Name: "endeluge", DlType: "deluge"}},
		Media:      config.MediaConfig{Movies: mediaGroup("EN")},
	})

	out := renderComponentToString(renderTemplateUses("path", "alpha"))
	if !strings.Contains(out, `href="/api/admin/config/media"`) ||
		!strings.Contains(out, "movie_EN") ||
		!strings.Contains(out, "<code class=\"ms-2 small\">data</code>") {
		t.Errorf("path: %s", out)
	}

	if out := renderComponentToString(
		templateUsesBadge("path", "alpha"),
	); !strings.Contains(
		out,
		"used 1×",
	) {
		t.Errorf("badge: %s", out)
	}

	if out := renderComponentToString(
		renderTemplateUses("downloader", "endeluge"),
	); !strings.Contains(
		out,
		"Not used",
	) {
		t.Errorf("unused: %s", out)
	}

	if templateUsesBadge("path", "") != nil || renderTemplateUses("", "x") != nil {
		t.Error("an unnamed entry got a use line")
	}
}
