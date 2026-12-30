package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestRenderTemplateUses: a used path lists its media group with the
// setting and a link to that setting on the media page; an unused
// downloader says so.
func TestRenderTemplateUses(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Downloader: []config.DownloaderConfig{{Name: "endeluge", DlType: "deluge"}},
		Media:      config.MediaConfig{Movies: mediaGroup("EN")},
	})

	out := renderComponentToString(renderTemplateUses("path", "alpha"))
	if !strings.Contains(
		out,
		`href="/admin/config/media#field=media_movies_0_data_0_TemplatePath"`,
	) ||
		!strings.Contains(out, "movie_EN") ||
		!strings.Contains(out, "<code class=\"ms-2 small\">data #1</code>") {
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

// TestTemplateUseFormField: each use names the form field of its setting,
// in its media group, list, row, quality or export.
func TestTemplateUseFormField(t *testing.T) {
	for want, u := range map[string]config.TemplateUse{
		"media_main_movies_1_TemplateQuality":           {Section: "media", Owner: "movie_EN", Field: "template_quality", Index: 1},
		"media_series_0_notification_2_MapNotification": {Section: "media", Owner: "serie_X", Field: "notification", Row: 2},
		"media_books_0_dataimport_1_TemplatePath":       {Section: "media", Owner: "book_B", Field: "data_import", Row: 1},
		"media_movies_2_lists_3_TemplateScheduler": {
			Section: "media", Owner: "movie_DE", List: "imdb", Field: "template_scheduler", Index: 2, Row: 3,
		},
		"media_pictures_0_data_0_TemplatePath":   {Section: "media", Owner: config.PicturePrefix + "Family", Field: "data"},
		"quality_4_indexer_1_TemplateDownloader": {Section: "quality", Owner: "HD", List: "nzbgeek", Field: "template_downloader", Index: 4, Row: 1},
		"general_UserPushNotification":           {Section: "general", Owner: "general", Field: "user_push_notification"},
		"export_1_TargetList":                    {Section: "export", Owner: "out", Field: "target_list", Index: 1},
		"":                                       {Section: "media", Owner: "unknown_X", Field: "data"},
	} {
		if got := templateUseFormField(&u); got != want {
			t.Errorf("%+v: got %q, want %q", u, got, want)
		}
	}
}
