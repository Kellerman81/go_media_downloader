package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

func newFormContext(t *testing.T, form url.Values) *gin.Context {
	t.Helper()

	gin.SetMode(gin.TestMode)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Request = req

	if err := c.Request.ParseForm(); err != nil {
		t.Fatal(err)
	}

	return c
}

func TestParseMediaListsCheckboxOn(t *testing.T) {
	c := newFormContext(t, url.Values{
		"media_movies_0_lists_1_Name":     {"second"},
		"media_movies_0_lists_1_Enabled":  {"on"},
		"media_movies_0_lists_0_Name":     {"first"},
		"media_movies_0_lists_0_Enabled":  {"on"},
		"media_movies_0_lists_0_Addfound": {"on"},
	})

	got := parseMediaListsConfigs(c, "movies", "0")

	if len(got) != 2 || got[0].Name != "first" || got[1].Name != "second" {
		t.Fatalf("unexpected lists/order: %+v", got)
	}

	if !got[0].Enabled || !got[0].Addfound {
		t.Errorf("checked boxes not parsed as true: %+v", got[0])
	}

	if !got[1].Enabled || got[1].Addfound {
		t.Errorf("unchecked Addfound must be false: %+v", got[1])
	}
}

func TestParseConfigFromFormNames(t *testing.T) {
	c := newFormContext(t, url.Values{
		"downloader_0_Name":   {"nzb_geek"},
		"downloader_0_DlType": {"sabnzbd"},
		"downloader_0_Port":   {"8080"},
		"downloader_1_Name":   {"second"},
	})

	got, err := parseConfigFromForm(c, "downloader", createDownloaderConfig)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 || got[0].Name != "nzb_geek" || got[0].Port != 8080 ||
		got[1].Name != "second" {
		t.Fatalf("unexpected result: %+v", got)
	}

	c = newFormContext(t, url.Values{"downloader_0_Name": {""}})
	if _, err := parseConfigFromForm(c, "downloader", createDownloaderConfig); err == nil {
		t.Fatal("cleared name must produce an error")
	}

	c = newFormContext(t, url.Values{
		"downloader_0_Name": {"x"},
		"downloader_0_Port": {"80a"},
	})
	if _, err := parseConfigFromForm(c, "downloader", createDownloaderConfig); err == nil {
		t.Fatal("unparseable port must produce an error")
	}
}

// TestParseGeneralClientSettings: the Apps and Devices fields are read
// from the form; unchecked boxes switch a protocol off.
func TestParseGeneralClientSettings(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	c := newFormContext(t, url.Values{
		"general_ServerName": {
			"Home",
		},
		"general_ServeWebDAV":         {"on"},
		"general_ServeJellyfin":       {"on"},
		"general_ServeAudiobookshelf": {"on"},
		"general_ServeDLNA": {
			"on",
		},
		"general_DLNAUser": {"family"},
		"general_DLNAURL":  {"http://192.168.1.10:9090"},
	})

	got, _ := parseGeneralConfig(c)
	if got.ServerName != "Home" || !got.ServeWebDAV || !got.ServeJellyfin ||
		!got.ServeAudiobookshelf ||
		got.ServeSubsonic ||
		got.ServeOPDS ||
		!got.ServeDLNA ||
		got.DLNAUser != "family" ||
		got.DLNAURL != "http://192.168.1.10:9090" {
		t.Fatalf("parsed: %+v", got)
	}
}

func TestSchedulerIntervalControls(t *testing.T) {
	form := url.Values{
		"scheduler_0_Name":                      {"Custom"},
		"scheduler_0_IntervalFeeds_amount":      {"30"},
		"scheduler_0_IntervalFeeds_unit":        {"m"},
		"scheduler_0_IntervalIndexerRss_amount": {"2"},
		"scheduler_0_IntervalIndexerRss_unit":   {"d"},
		"scheduler_0_IntervalDatabaseBackup":    {"1w2d3h"},
		"scheduler_0_CronImdb":                  {"0 6 * * *"},
	}
	got, err := parseSchedulerConfigs(newFormContext(t, form))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].IntervalFeeds != "30m" || got[0].IntervalIndexerRss != "2d" ||
		got[0].IntervalDatabaseBackup != "1w2d3h" || got[0].CronImdb != "0 6 * * *" {
		t.Fatalf("unexpected scheduler values: %+v", got)
	}

	form.Set("scheduler_0_IntervalDatabaseBackup_unit", "custom")
	form.Set("scheduler_0_IntervalDatabaseBackup_custom", "1w2d3h")
	form.Del("scheduler_0_IntervalDatabaseBackup")
	got, err = parseSchedulerConfigs(newFormContext(t, form))
	if err != nil || len(got) != 1 || got[0].IntervalDatabaseBackup != "1w2d3h" {
		t.Fatalf("lost selected custom interval: %+v, %v", got, err)
	}

	form.Set("scheduler_0_IntervalDatabaseBackup_unit", "")
	form.Set("scheduler_0_IntervalFeeds_amount", "")
	form.Set("scheduler_0_IntervalIndexerRss_amount", "0")
	got, err = parseSchedulerConfigs(newFormContext(t, form))
	if err != nil || len(got) != 1 || got[0].IntervalFeeds != "" ||
		got[0].IntervalIndexerRss != "" ||
		got[0].IntervalDatabaseBackup != "" ||
		got[0].CronImdb != "0 6 * * *" {
		t.Fatalf("cleared intervals or cron did not save: %+v, %v", got, err)
	}

	form.Set("scheduler_0_IntervalIndexerRss_amount", "1.5")
	if _, err := parseSchedulerConfigs(newFormContext(t, form)); err == nil {
		t.Fatal("fractional days must be rejected")
	}
}

func TestParsePathFreeSpace(t *testing.T) {
	form := url.Values{
		"paths_0_Name":           {"Library"},
		"paths_0_Path":           {"/library"},
		"paths_0_MinFreeSpaceGB": {"25"},
		"paths_1_Name":           {"Import"},
		"paths_1_Path":           {"/import"},
	}
	got, err := parsePathsConfigs(newFormContext(t, form))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].MinFreeSpaceGB != 25 || got[1].MinFreeSpaceGB != 0 {
		t.Fatalf("unexpected path reserves: %+v", got)
	}
}

// TestGeneralFieldsInFormAndParser: every [general] setting is on the
// General page and read back when it is saved (else saving the page drops
// a value set in the file).
func TestGeneralFieldsInFormAndParser(t *testing.T) {
	parsers, err := os.ReadFile("config_parsers.go")
	if err != nil {
		t.Fatal(err)
	}

	form, err := os.ReadFile("config_form_general.go")
	if err != nil {
		t.Fatal(err)
	}

	var walk func(rt reflect.Type)

	walk = func(rt reflect.Type) {
		for numFieldIndex := range rt.NumField() {
			f := rt.Field(numFieldIndex)
			if f.Anonymous {
				walk(f.Type)

				continue
			}

			if tag := f.Tag.Get("toml"); tag == "" || tag == "-" {
				continue
			}

			name := `"` + f.Name + `"`
			if !strings.Contains(string(parsers), name) {
				t.Errorf("%s (%s) isn't read in config_parsers.go", f.Name, f.Tag.Get("toml"))
			}

			if !strings.Contains(string(form), name) {
				t.Errorf(
					"%s (%s) isn't on the General page (config_form_general.go)",
					f.Name,
					f.Tag.Get("toml"),
				)
			}
		}
	}

	walk(reflect.TypeFor[config.GeneralConfig]())
}
