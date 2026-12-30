package api

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestSiteForm: the form offers only the groups of the site's media type,
// shows the choices with their labels and reads them back.
func TestSiteForm(t *testing.T) {
	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN"), Music: mediaGroup("Songs")},
		},
	)

	out := renderComponentToString(renderSiteForm(0, &config.SiteConfig{
		Name: "Tube", MediaType: "movie", MediaGroup: "EN", MaxResolution: 1080, VideoCodec: "h264",
	}))

	for _, want := range []string{
		`<option value="EN" selected>EN</option>`,
		`<option value="1080" selected>1080p (Full HD)</option>`,
		`<option value="h264" selected>H.264 (plays everywhere)</option>`,
		`data-site-kind="video"`, `data-site-kind="audio"`, `name="sites_0_CookiesFile"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("form lacks %s", want)
		}
	}

	if strings.Contains(out, `<option value="Songs"`) {
		t.Error("a music group is offered for a movie site")
	}

	cfg, err := createSiteConfig("0", newFormContext(t, url.Values{
		"sites_0_Name":                                {"Tube"},
		"sites_0_MediaType":                           {"movie"},
		"sites_0_MediaGroup":                          {"EN"},
		"sites_0_MaxResolution":                       {"720"},
		"sites_0_Container":                           {"mp4"},
		"sites_0_AudioTracks":                         {"language"},
		"sites_0_AudioLanguages":                      {"de", "en"},
		"sites_0_AudioLanguages" + arrayPresentSuffix: {"1"},
		"sites_0_Subtitles":                           {"none"},
		"sites_0_AutoSubtitles":                       {"on"},
		"sites_0_Username":                            {"me"},
		"sites_0_Password":                            {"pw"},
	}))
	if err != nil {
		t.Fatal(err)
	}

	if cfg.MaxResolution != 720 || cfg.Container != "mp4" || cfg.AudioTracks != "language" ||
		!slices.Equal(cfg.AudioLanguages, []string{"de", "en"}) || cfg.Subtitles != "none" ||
		!cfg.AutoSubtitles || cfg.Username != "me" || cfg.Password != "pw" {
		t.Errorf("read %+v", cfg)
	}
}
