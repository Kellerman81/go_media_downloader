package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestExportsPageAndConfig: the export section saves from its form, the
// Exports page runs an export and shows the result.
func TestExportsPageAndConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	file := filepath.Join(t.TempDir(), "out.csv")

	post := func(h gin.HandlerFunc, form url.Values) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w.Body.String()
	}

	body := post(HandleExportConfigUpdate, url.Values{
		"export_0_Name":      {"films"},
		"export_0_Enabled":   {"on"},
		"export_0_MediaType": {"movie"},
		"export_0_Source": {
			"media_lists",
		},
		"export_0_SourceLists":  {"EN List"},
		"export_0_SourceFilter": {"all"},
		"export_0_Target":       {"csv"},
		"export_0_TargetFile":   {file},
		"export_0_Mode":         {"add"},
	})

	exports := config.GetSettingsExportAll()
	if !strings.Contains(body, "updated successfully") || len(exports) != 1 ||
		exports[0].SourceLists[0] != "EN List" ||
		!exports[0].Enabled ||
		exports[0].TargetFile != file {
		t.Fatalf("saved %+v: %s", exports, body)
	}

	items := []string{
		"insert into dbmovies (id, title, year, imdb_id) values (1, 'Alien', 1979, 'tt0078748')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(t.TempDir())
	_ = os.Mkdir("config", 0o700)

	body = post(HandleExportRun, url.Values{"name": {"films"}})

	b, _ := os.ReadFile(file)
	if !strings.Contains(body, "films: done.") || !strings.Contains(body, "1 titles, 1 added") ||
		string(b) != "imdb_id,tvdb_id,title,year\ntt0078748,,Alien,1979\n" {
		t.Errorf("run: %s\nfile: %s", body, b)
	}
}
