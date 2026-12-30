package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestSelectOptionsWithCurrent(t *testing.T) {
	opts := []string{"info", "debug"}

	if got := selectOptionsWithCurrent(
		opts,
		"Info",
	); !slices.Equal(
		got,
		[]string{"info", "debug", "Info"},
	) {
		t.Errorf("unknown value not added: %v", got)
	}

	if got := selectOptionsWithCurrent(opts, "debug"); !slices.Equal(got, opts) {
		t.Errorf("known value duplicated: %v", got)
	}

	if got := selectOptionsWithCurrent(opts, ""); !slices.Equal(got, opts) {
		t.Errorf("empty value added: %v", got)
	}
}

func TestRenderFormGroupSelectUnset(t *testing.T) {
	opts := map[string][]string{"options": {"tvdb", "scraper", "none"}}

	render := func(value string) string {
		var b strings.Builder
		if err := renderFormGroup(
			"serie",
			nil,
			nil,
			"Source",
			"select",
			value,
			opts,
		).Render(&b); err != nil {
			t.Fatal(err)
		}

		return b.String()
	}

	// Unset: an empty option is selected, not the first real one.
	if out := render(
		"",
	); !strings.Contains(
		out,
		`<option value="" selected>— not set —</option>`,
	) ||
		strings.Contains(out, `value="none" selected`) {
		t.Errorf("unset select:\n%s", out)
	}

	// Set: no empty option, the value is selected.
	if out := render(
		"tvdb",
	); strings.Contains(out, "not set") ||
		!strings.Contains(out, `value="tvdb" selected`) {
		t.Errorf("set select:\n%s", out)
	}
}

// TestRenderLanguageSelect: the metadata language is picked from the ISO
// 639-1 codes by name; an unset value selects "not set", and a value that
// isn't a code stays selected instead of being lost on saving.
func TestRenderLanguageSelect(t *testing.T) {
	render := func(v string) string {
		return renderComponentToString(renderLanguageSelect("media_main_x_MetadataLanguage", v))
	}

	if out := render(
		"de",
	); !strings.Contains(out, `<option value="de" selected>German (de)</option>`) ||
		strings.Count(out, "selected") != 1 ||
		!strings.Contains(out, `name="media_main_x_MetadataLanguage"`) {
		t.Errorf("de: %.400s", out)
	}

	if out := render(
		"",
	); !strings.Contains(out, `<option value="" selected>— not set —</option>`) ||
		strings.Count(out, "selected") != 1 {
		t.Errorf("unset: %.300s", out)
	}

	if out := render(
		"de-DE",
	); !strings.Contains(
		out,
		`<option value="de-DE" selected>de-DE (not an ISO 639-1 code)</option>`,
	) {
		t.Errorf("de-DE: %.400s", out)
	}

	// Sorted by name: Afar (aa) comes before Zulu (zu), German after French.
	out := render("")
	if a, z := strings.Index(out, "Afar (aa)"), strings.Index(out, "Zulu (zu)"); a < 0 || z < a {
		t.Error("not sorted by name")
	}

	if f, g := strings.Index(
		out,
		"French (fr)",
	), strings.Index(
		out,
		"German (de)",
	); f < 0 ||
		g < f {
		t.Error("German before French")
	}
}

// TestArraySelectArrayValues: the selects save the option values, not their
// labels, and a saved label selects its value.
func TestArraySelectArrayValues(t *testing.T) {
	opts := convertSelectOptionsToMap(
		[]SelectOption{
			{Value: "3do", Label: "3DO (3do)"},
			{Value: "amiga", Label: "Amiga (amiga)"},
		},
	)
	out := renderComponentToString(
		renderFormGroupAddon("quality", nil, nil, "WantedSystem", "arrayselectarray",
			[]string{"3DO (3do)", "amiga"}, opts, nil),
	)

	if strings.Contains(out, `value="3DO (3do)"`) ||
		strings.Contains(out, `value=&#34;3DO (3do)&#34;`) {
		t.Errorf("label used as value: %s", out)
	}

	if strings.Count(out, `<option value="3do" selected>`) != 1 ||
		strings.Count(out, `<option value="amiga" selected>`) != 1 ||
		!strings.Contains(out, `&lt;option value=&#34;amiga&#34;&gt;Amiga (amiga)&lt;/option&gt;`) {
		t.Errorf("selects: %s", out)
	}
}

// TestNotificationMessageTextarea: the media notification's message is a
// multi-line field (8 rows, line breaks kept) with its helper tool button.
func TestNotificationMessageTextarea(t *testing.T) {
	out := renderComponentToString(renderFormGroupAddon("media_main_movies_0_notification_0", nil,
		map[string]string{"Message": "Notification Message Template"}, "Message", "textarea",
		"<p>{{.Title}}</p>\nline two", nil, nil))

	if !strings.Contains(
		out,
		`<textarea class="form-control font-monospace" id="media_main_movies_0_notification_0_Message"`,
	) ||
		!strings.Contains(out, `rows="8"`) ||
		!strings.Contains(out, "&lt;p&gt;{{.Title}}&lt;/p&gt;\nline two</textarea>") ||
		!strings.Contains(out, "openHelperTool") {
		t.Errorf("field: %s", out)
	}
}

// TestRenderNumberField: number settings are number inputs (no text),
// whole numbers step by 1, decimals by any and show without trailing zeros.
func TestRenderNumberField(t *testing.T) {
	s := renderComponentToString(
		renderFormGroup("paths_0", nil, nil, "UpgradeScanInterval", "number", 7, nil),
	)
	if !strings.Contains(s, `type="number"`) || !strings.Contains(s, `step="1"`) ||
		!strings.Contains(s, `value="7"`) {
		t.Errorf("int field: %s", s)
	}

	s = renderComponentToString(
		renderFormGroup("general", nil, nil, "SomeRate", "number", 0.5, nil),
	)
	if !strings.Contains(s, `type="number"`) || !strings.Contains(s, `step="any"`) ||
		!strings.Contains(s, `value="0.5"`) {
		t.Errorf("float field: %s", s)
	}
}

// TestConfigEntryState: switched-off entries and entries whose template is
// off are marked; nested entries are titled by what they are.
func TestConfigEntryState(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Indexers: []config.IndexersConfig{
			{Name: "nzbgeek", URL: "https://a.example", IndexerType: "newznab"},
			{Name: "on", Enabled: true, URL: "https://b.example", IndexerType: "newznab"},
		},
		Downloader: []config.DownloaderConfig{{Name: "sab", Enabled: true}},
		Lists: []config.ListsConfig{
			{ListBaseSettings: config.ListBaseSettings{Name: "trakt", Enabled: false}},
		},
	})

	cases := []struct {
		cfg  any
		want string
	}{
		{&config.DownloaderConfig{Enabled: true}, ""},
		{&config.DownloaderConfig{}, "disabled"},
		{&config.IndexersConfig{}, "disabled"},
		{&config.ExportConfig{Target: "m3u", ForAccounts: true}, "accounts only"},
		{&config.ExportConfig{Target: "csv", ForAccounts: true}, "disabled"},
		{&config.MediaListsConfig{}, "disabled"},
		{&config.MediaListsConfig{Enabled: true, TemplateList: "trakt"}, "list disabled"},
		{
			&config.QualityIndexerConfig{TemplateIndexer: "nzbgeek", TemplateDownloader: "sab"},
			"indexer disabled",
		},
		{&config.QualityIndexerConfig{TemplateIndexer: "on", TemplateDownloader: "sab"}, ""},
		{&config.QualityReorderConfig{}, ""},
	}
	for i := range cases {
		if got := configEntryState(cases[i].cfg); got != cases[i].want {
			t.Errorf("%d %T: %q, want %q", i, cases[i].cfg, got, cases[i].want)
		}
	}

	if got := qualityReorderTitle(
		&config.QualityReorderConfig{ReorderType: "resolution", Name: "1080p", Newpriority: 50},
	); got != "resolution 1080p → priority 50" {
		t.Errorf("reorder title %q", got)
	}

	html := renderComponentToString(
		renderMediaListsForm(
			"media_movies_0_lists",
			0,
			&config.MediaListsConfig{TemplateList: "trakt", Enabled: true},
		),
	)
	if !strings.Contains(html, ">trakt</span>") || !strings.Contains(html, "list disabled") {
		t.Errorf("list header %s", html[:min(len(html), 600)])
	}
}
