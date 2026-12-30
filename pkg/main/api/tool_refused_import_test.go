package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
)

func mustExec(t *testing.T, queries ...string) {
	t.Helper()

	for i := range queries {
		if err := database.ExecNErr(queries[i]); err != nil {
			t.Fatal(err)
		}
	}
}

// makeOldClip writes a 3 second video of an hour ago (the import leaves new
// files alone), or skips the test without ffmpeg.
func makeOldClip(t *testing.T, file string) {
	t.Helper()

	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "not installed")
		}
	}

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i",
		"testsrc=duration=3:size=320x240:rate=5", file).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, out)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
}

// refusedImportSetup is a movie group importing imp, with two movies.
func refusedImportSetup(t *testing.T, imp, lib string) {
	t.Helper()

	media := mediaGroup("EN")
	media[0].Structure = true
	media[0].Naming = "{{.Dbmovie.Title}}/{{.Dbmovie.Title}}"
	media[0].Data = []config.MediaDataConfig{{TemplatePath: "lib"}}
	media[0].DataImport = []config.MediaDataImportConfig{
		{TemplatePath: "outer"},
		{TemplatePath: "import"},
	}

	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}

	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: media},
		Paths: []config.PathsConfig{
			{Name: "lib", Path: lib},
			{Name: "outer", Path: filepath.Dir(imp)},
			{
				Name: "import", Path: imp, AllowedVideoExtensions: []string{".mkv"},
				CheckRuntime: true, MaxRuntimeDifference: 10,
				Disallowed: []string{"badgroup"},
			},
		},
	})

	mustExec(t,
		"insert into dbmovies (id, title, year, imdb_id, runtime) values (1, 'Dune', 2021, 'tt1160419', 155), (2, '100% Wolf', 2020, 'tt8774798', 96), (3, 'Elsewhere', 2009, 'tt1142800', 92)",
		"insert into movies (id, dbmovie_id, listname, quality_profile, missing) values (11, 1, 'EN List', 'HD', 1), (12, 2, 'EN List', 'HD', 1), (13, 3, 'Other', 'HD', 1)",
	)
}

func TestRefusedTargets(t *testing.T) {
	imp := filepath.Join(t.TempDir(), "movies")
	refusedImportSetup(t, imp, t.TempDir())

	got := refusedTargets(config.MediaTypeMovie, filepath.Join(imp, "Dune.2021", "sub", "a.mkv"))
	if len(got) != 1 || got[0].value() != "movie_EN|import" ||
		got[0].folder != filepath.Join(imp, "Dune.2021") {
		t.Errorf("targets = %+v, want the inner import path and the download's folder", got)
	}

	// A loose file's folder would be the import path itself.
	if got := refusedTargets(config.MediaTypeMovie, "/elsewhere/Dune/a.mkv"); len(got) != 0 {
		t.Errorf("file outside the import paths: %+v", got)
	}

	if got := refusedTargets(config.MediaTypeMusic, filepath.Join(imp, "x", "a.mp3")); len(got) != 0 {
		t.Errorf("music: %+v", got)
	}
}

func TestFindRefusedTitle(t *testing.T) {
	refusedImportSetup(t, filepath.Join(t.TempDir(), "movies"), t.TempDir())

	cfgp := config.GetSettingsMedia("movie_EN")

	found := searchRefusedTitles(cfgp, "100%")
	if len(found) != 1 || found[0].value() != "100% Wolf (2020), tt8774798, EN List #12" {
		t.Fatalf("search = %+v", found)
	}

	if found := searchRefusedTitles(cfgp, "tt1160419"); len(found) != 1 || found[0].ID != 11 {
		t.Errorf("search by IMDb id = %+v", found)
	}

	tests := []struct {
		value string
		id    uint
	}{
		{found[0].value(), 12},
		{"11", 11},
		{"tt1160419", 11},
		{"13", 0}, // a list of another group
		{"tt1142800", 0},
		{"Dune", 0},
	}
	for i := range tests {
		var id uint
		if r := findRefusedTitle(cfgp, tests[i].value); r != nil {
			id = r.ID
		}

		if id != tests[i].id {
			t.Errorf("%q = entry %d, want %d", tests[i].value, id, tests[i].id)
		}
	}

	// The other types' queries fit their tables.
	mustExec(t,
		"insert into dbseries (id, seriename, firstaired, imdb_id) values (1, 'Lost', '2004-09-22', 'tt0411008')",
		"insert into series (id, dbserie_id, listname) values (21, 1, 'EN List')",
		"insert into dbbooks (id, title, year) values (1, 'Emma', 1815)",
		"insert into books (id, dbbook_id, listname) values (31, 1, 'EN List')",
		"insert into dbcomics (id, title) values (1, 'Saga 1')",
		"insert into comics (id, dbcomic_id, listname) values (41, 1, 'EN List')",
	)

	types := []struct {
		isType uint
		search string
		want   string
	}{
		{config.MediaTypeSeries, "los", "Lost (2004), tt0411008, EN List #21"},
		{config.MediaTypeBook, "emma", "Emma (1815), EN List #31"},
		{config.MediaTypeComic, "saga", "Saga 1, EN List #41"},
	}
	for i := range types {
		group := *cfgp
		group.IsType = types[i].isType

		found := searchRefusedTitles(&group, types[i].search)
		if len(found) != 1 || found[0].value() != types[i].want {
			t.Errorf("%q = %+v, want %s", types[i].search, found, types[i].want)
		}
	}
}

// TestRefusedFilesImport imports a clip refused for its runtime: refused
// again with the check on, imported as the chosen movie without it.
func TestRefusedFilesImport(t *testing.T) {
	gin.SetMode(gin.TestMode)

	root := t.TempDir()
	imp, lib := filepath.Join(root, "in", "movies"), filepath.Join(root, "lib")
	refusedImportSetup(t, imp, lib)
	syncops.InitSyncOps()
	worker.RegisterWorkerSyncMaps()
	worker.InitWorkerPools(1, 1, 1, 1, 1, 1)
	t.Cleanup(worker.CloseWorkerPools)
	t.Cleanup(func() { refusedImports = nil })

	file := filepath.Join(imp, "Unknown.Film.2020", "clip.mkv")
	makeOldClip(t, file)

	r := gin.New()
	r.POST("/i", HandleRefusedFilesImport)
	r.GET("/p", func(c *gin.Context) { setClientSession(c, adminAccess) }, adminPageRefusedFiles)

	post := func(v url.Values) string {
		t.Helper()
		v.Set("type", strconv.Itoa(int(config.MediaTypeMovie)))
		v.Set("file", file)
		v.Set("target", "movie_EN|import")

		req := httptest.NewRequest(http.MethodPost, "/i", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		for i := 0; refusedImportRunning(file); i++ {
			if i > 600 {
				t.Fatal("the import doesn't finish")
			}

			time.Sleep(50 * time.Millisecond)
		}

		where, _ := url.QueryUnescape(w.Header().Get("Location"))

		return where
	}

	if got := post(url.Values{"title": {"12"}}); !strings.Contains(got, errRefusedGone.Error()) {
		t.Errorf("a file that isn't listed: %s", got)
	}

	if err := database.ExecNErr(
		"insert into movie_file_unmatcheds (listname, filepath, parsed_data, last_checked) values ('structure', ?, ' Error: wrong runtime', datetime('now','localtime'))",
		&file,
	); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/p", nil))

	if b := w.Body.String(); !strings.Contains(b, `value="movie_EN|import"`) ||
		!strings.Contains(b, "Skip the runtime check") {
		t.Error("the page has no import form")
	}

	if got := post(url.Values{"title": {"13"}}); !strings.Contains(got, errRefusedTitle.Error()) {
		t.Errorf("a title of another group: %s", got)
	}

	if post(url.Values{"title": {"12"}}); refusedImports[0].err == nil ||
		!strings.Contains(refusedImports[0].err.Error(), "wrong runtime") {
		t.Fatalf("with the runtime check: %v", refusedImports[0].err)
	}

	if _, err := os.Stat(file); err != nil {
		t.Fatal("the refused file is gone")
	}

	if got := post(url.Values{"title": {"12"}, "noruntime": {"1"}}); refusedImports[0].err != nil {
		t.Fatalf("without the runtime check: %v (%s)", refusedImports[0].err, got)
	}

	if database.Getdatarow[uint](false, "select count() from movie_files where movie_id = 12") != 1 {
		t.Error("not imported as the chosen movie")
	}

	if _, err := os.Stat(file); err == nil {
		t.Error("the file is still in the import folder")
	}

	if len(refusedFiles(config.MediaTypeMovie)) != 0 {
		t.Error("still listed as refused")
	}
}
