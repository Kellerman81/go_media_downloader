package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestConfigAPISections: a section whose name holds an underscore and every
// kind of media group can be updated; a type lists all of its entries.
func TestConfigAPISections(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN"), Series: mediaGroup("X")})

	call := func(h gin.HandlerFunc, param, value, body string) (int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: param, Value: value}}
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		h(c)

		return w.Code, w.Body.String()
	}

	if code, out := call(
		apiConfigUpdate, StrName, "quality_EN_HD", `{"Name":"EN_HD"}`,
	); code != http.StatusOK || config.GetSettingsQuality("EN_HD") == nil {
		t.Errorf("name with an underscore: %d %s", code, out)
	}

	groups := []string{"book", "audiobook", "music", "comic", "picture", "game"}
	for groupIndex := range groups {
		if code, out := call(
			apiConfigUpdate, StrName, groups[groupIndex]+"_New",
			`{"Name":"New","Data":[{"TemplatePath":"alpha"}],"TemplateQuality":"HD","TemplateScheduler":"Default"}`,
		); code != http.StatusOK {
			t.Errorf("%s: %d %s", groups[groupIndex], code, out)
		}
	}

	m := config.GetToml().Media
	if len(m.Books) != 1 || len(m.AudioBooks) != 1 || len(m.Music) != 1 ||
		len(m.Comics) != 1 || len(m.Pictures) != 1 || len(m.Games) != 1 {
		t.Errorf("media groups not saved: %+v", m)
	}

	if code, _ := call(apiConfigUpdate, StrName, "nothing_x", `{}`); code != http.StatusBadRequest {
		t.Errorf("unknown section: %d", code)
	}

	lists := map[string]string{
		"quality": `"quality_HD"`, "quality_EN": `"quality_EN_HD"`, "movie": `"movie_EN"`,
		"serie": `"serie_X"`, "music": `"music_New"`, "general": `"general"`,
	}
	for typ, want := range lists {
		if _, out := call(apiListConfigType, "type", typ, ""); !strings.Contains(out, want) {
			t.Errorf("type %s lacks %s: %.200s", typ, want, out)
		}
	}

	if _, out := call(apiConfigAll, "", "", ""); !strings.Contains(out, `"movie_EN"`) {
		t.Errorf("all sections: %.200s", out)
	}

	if _, out := call(apiListConfigType, "type", "movie", ""); strings.Contains(out, "serie_X") {
		t.Error("type movie lists a series group")
	}
}

func TestRedactConfigSecrets(t *testing.T) {
	in := map[string]any{
		"general": config.GeneralConfig{
			ServerSettings:   config.ServerSettings{WebAPIKey: "webkey", WebPort: "9090"},
			ProviderKeys:     config.ProviderKeys{TheMovieDBApiKey: "tmdb"},
			DatabaseSettings: config.DatabaseSettings{DatabaseDSN: "gmd:pw@tcp(db)/gmd"},
		},
		"notification_d": config.NotificationConfig{
			NotificationType: "discord", ServerURL: "https://discord.com/api/webhooks/1/secret",
		},
		"notification_g": config.NotificationConfig{
			NotificationType: "gotify", ServerURL: "http://gotify",
		},
		"downloader_qbit": config.DownloaderConfig{Name: "qbit", Password: "pw", Username: "user"},
		"indexer_x":       config.IndexersConfig{Name: "x", Apikey: "idxkey", URL: "http://x"},
	}

	out, ok := redactConfigSecrets(in).(map[string]any)
	if !ok {
		t.Fatalf("unexpected result type %T", redactConfigSecrets(in))
	}

	field := func(section, name string) any { return out[section].(map[string]any)[name] }

	tcs := []struct {
		section, name string
		want          any
	}{
		{"general", "WebAPIKey", configRedacted},
		{"general", "TheMovieDBApiKey", configRedacted},
		{"general", "WebPort", "9090"},
		{"general", "DatabaseDSN", configRedacted},
		{"notification_d", "ServerURL", configRedacted},
		{"notification_g", "ServerURL", "http://gotify"},
		{"downloader_qbit", "Password", configRedacted},
		{"downloader_qbit", "Username", "user"},
		{"indexer_x", "Apikey", configRedacted},
		{"indexer_x", "URL", "http://x"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := field(tc.section, tc.name); got != tc.want {
			t.Errorf("%s.%s = %v, want %v", tc.section, tc.name, got, tc.want)
		}
	}
}

func TestMergeRedactedRestoresStoredSecrets(t *testing.T) {
	cur := map[string]any{
		"Name":     "x",
		"Password": configRedacted,
		"Nested":   []any{map[string]any{"Apikey": configRedacted}},
	}
	old := map[string]any{
		"Name":     "x",
		"Password": "real",
		"Nested":   []any{map[string]any{"Apikey": "k1"}},
	}
	if !mergeRedacted(cur, old) {
		t.Fatal("expected a replacement")
	}
	if cur["Password"] != "real" || cur["Nested"].([]any)[0].(map[string]any)["Apikey"] != "k1" {
		t.Fatalf("not restored: %#v", cur)
	}
	plain := map[string]any{"Password": "new"}
	if mergeRedacted(plain, old) || plain["Password"] != "new" {
		t.Fatalf("explicit new value must be kept: %#v", plain)
	}
}

func TestAffectsScheduler(t *testing.T) {
	for name, want := range map[string]bool{
		"general":           true,
		"scheduler_Default": true,
		"serie_EN":          true,
		"movie_EN":          true,
		"book_X":            true,
		"audiobook_X":       true,
		"music_X":           true,
		"downloader_qbit":   false,
		"indexer_nzb":       false,
		"quality_SD":        false,
		"list_trakt":        false,
		"imdb":              false,
	} {
		if got := affectsScheduler(name); got != want {
			t.Errorf("affectsScheduler(%q) = %v, want %v", name, got, want)
		}
	}
}
