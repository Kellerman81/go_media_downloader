package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// TestConversionConfig: [[conversion]] entries replace built-in templates of
// their name and kind and add new ones (the first of a name counts); the
// page marks changed built-ins, Change prefills the form, saving writes
// the section.
func TestConversionConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Conversion: []config.ConversionTemplateConfig{
			{
				Name:      "h265_1080p",
				Kind:      "video",
				Codec:     "hevc",
				MaxHeight: 1080,
				Args:      "-c:v libx265 -crf 18",
			},
			{
				Name:      "aac_128",
				Kind:      "audio",
				Extension: ".m4a",
				Codec:     "aac",
				Args:      "-c:a aac  -b:a 128k",
			},
			{
				Name:      "aac_128",
				Kind:      "audio",
				Extension: ".m4a",
				Codec:     "aac",
				Args:      "-c:a aac -b:a 96k",
			},
		},
	})

	if tp := convert.Get(
		"h265_1080p",
		convert.KindVideo,
	); tp == nil || !slices.Contains(tp.Args, "18") ||
		!convert.IsCustom(tp) {
		t.Errorf("override: %+v", tp)
	}

	if tp := convert.Get(
		"aac_128",
		convert.KindAudio,
	); tp == nil ||
		logger.JoinStringsSep(tp.Args, " ") != "-c:a aac -b:a 128k" {
		t.Errorf("added: %+v", tp)
	}

	if names := convert.Names(
		convert.KindAudio,
	); !slices.Contains(names, "aac_128") ||
		!slices.Contains(names, "flac") {
		t.Errorf("names: %v", names)
	}

	if tp := convert.Get("h264", convert.KindVideo); tp == nil || convert.IsCustom(tp) {
		t.Errorf("built-in: %+v", tp)
	}

	r := gin.New()
	r.Use(func(c *gin.Context) { asAdmin(c) })
	r.GET("/admin/config/:configtype", adminPageConfig)
	r.POST("/admin/config/:configtype/update", HandleConfigUpdate)
	r.POST("/form", func(ctx *gin.Context) {
		idx, _ := nextRowIndexFromForm(ctx, "conversion_", "_Name")
		cfg := conversionFormDefaults(ctx.Query("from"), idx)
		renderAddedRow(ctx, renderConversionForm(idx, &cfg))
	})

	do := func(method, path string, form url.Values) string {
		t.Helper()

		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d", method, path, w.Code)
		}

		return w.Body.String()
	}

	page := do("GET", "/admin/config/conversion", nil)
	wants := []string{
		"Conversion Templates",
		"Built-in templates",
		"changed above",
		"from=audio:flac",
		`value="-c:v libx265 -crf 18"`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(page, want) {
			t.Errorf("page without %q", want)
		}
	}

	form := do(
		"POST",
		"/form?from=audio:flac",
		url.Values{"conversion_0_Name": {"x"}, "conversion_1_Name": {"y"}},
	)
	if !strings.Contains(form, `name="conversion_2_Name"`) ||
		!strings.Contains(form, `value="flac"`) ||
		!strings.Contains(form, "compression_level 8") {
		t.Errorf("prefilled form: %s", form)
	}

	saved := do("POST", "/admin/config/conversion/update", url.Values{
		"conversion_0_Name": {
			"opus_96",
		},
		"conversion_0_Kind":      {"audio"},
		"conversion_0_Extension": {".opus"},
		"conversion_0_Codec":     {"opus"},
		"conversion_0_Args":      {" -c:a libopus   -b:a 96k "},
	})
	if !strings.Contains(saved, "updated successfully") {
		t.Fatalf("save: %s", saved)
	}

	if all := config.GetSettingsConversionAll(); len(all) != 1 ||
		all[0].Args != "-c:a libopus -b:a 96k" {
		t.Errorf("saved section: %+v", all)
	}

	if convert.Get("aac_128", convert.KindAudio) != nil ||
		convert.Get("opus_96", convert.KindAudio) == nil {
		t.Error("templates not taken from the saved config")
	}

	if bad := do("POST", "/admin/config/conversion/update", url.Values{
		"conversion_0_Name": {"x"}, "conversion_0_Kind": {"audio"},
	}); !strings.Contains(bad, "no ffmpeg arguments") {
		t.Errorf("empty args saved: %s", bad)
	}
}
