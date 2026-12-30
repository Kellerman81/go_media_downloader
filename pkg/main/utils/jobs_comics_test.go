package utils

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/anilist"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/pelletier/go-toml/v2"
)

// TestComicsScanAddFound: a scan of a comics folder with add_found adds a
// comic for each series and number of the file names (the manga's series
// from AniList), the group's list entry and its file; a second scan adds
// nothing.
func TestComicsScanAddFound(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked++

		media := `[]`
		if strings.Contains(string(b), "Berserk") {
			media = `[{"id":30002,"title":{"english":"Berserk"},"startDate":{"year":1989},"genres":["Action"],
				"description":"Guts.","status":"RELEASING","isAdult":false,"coverImage":{"large":"https://x/c.jpg"}}]`
		}

		fmt.Fprint(w, `{"data":{"Page":{"media":`+media+`}}}`)
	}))
	defer srv.Close()

	old := anilist.APIURL
	anilist.APIURL = srv.URL

	t.Cleanup(func() { anilist.APIURL = old })

	root := t.TempDir()
	rels := []string{
		"Berserk/Berserk v01.cbz",
		"Berserk/Berserk v02.cbz",
		"Saga/Saga 001 (2012).cbz",
		"Saga/cover.jpg",
	}
	for relIndex := range rels {
		rel := rels[relIndex]
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)

		if err := os.WriteFile(p, []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.MainConfig{
		General: config.GeneralConfig{
			JobSettings: config.JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
		},
		Paths:     []config.PathsConfig{{Name: "comicpath", Path: root}},
		Quality:   []config.QualityConfig{{Name: "Q"}},
		Lists:     []config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{Name: "listA"}}},
		Scheduler: []config.SchedulerConfig{{Name: "Default"}},
		Media: config.MediaConfig{Comics: []config.MediaTypeConfig{
			{
				Name:              "C",
				TemplateQuality:   "Q",
				TemplateScheduler: "Default",
				Data: []config.MediaDataConfig{
					{TemplatePath: "comicpath", AddFound: true, AddFoundList: "Comics"},
				},
				Lists: []config.MediaListsConfig{
					{Name: "Comics", TemplateList: "listA", TemplateQuality: "Q", Enabled: true},
				},
			},
		}},
	}

	b, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	oldCfg := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")

	t.Cleanup(func() { config.Configfile = oldCfg })

	if err := os.WriteFile(config.Configfile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}

	worker.InitWorkerPools(1, 1, 1, 1, 1, 1)
	t.Cleanup(worker.CloseWorkerPools)

	cfgp := config.GetSettingsMedia("comic_C")
	if cfgp == nil {
		t.Fatal("comic_C is not a media group")
	}

	if err := newfilesloop(context.Background(), cfgp, &cfgp.Data[0]); err != nil {
		t.Fatal(err)
	}

	type row struct {
		Title, Series, Number, Kind, Genres string
		Files                               int
	}

	rows := database.StructscanT[row](
		false,
		0,
		`select d.title, d.series_name as series, d.number, d.kind, d.genres,
		(select count() from comic_files f where f.comic_id = c.id) as files
		from dbcomics d inner join comics c on c.dbcomic_id = d.id and c.listname = 'Comics' order by d.title`,
	)

	got := make([]string, 0, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]
		got = append(
			got,
			fmt.Sprintf(
				"%s|%s|%s|%s|%s|%d",
				r.Title,
				r.Series,
				r.Number,
				r.Kind,
				r.Genres,
				r.Files,
			),
		)
	}

	want := []string{
		"Berserk Vol. 1|Berserk|1|manga|Action|1",
		"Berserk Vol. 2|Berserk|2|manga|Action|1",
		"Saga #1|Saga|1|||1",
	}

	if logger.JoinStringsSep(got, "\n") != logger.JoinStringsSep(want, "\n") {
		t.Errorf(
			"comics:\n%s\nwant:\n%s",
			logger.JoinStringsSep(got, "\n"),
			logger.JoinStringsSep(want, "\n"),
		)
	}

	// One lookup per series (a run's lookups are kept).
	if asked != 2 {
		t.Errorf("AniList asked %d times, want 2", asked)
	}

	if err := newfilesloop(context.Background(), cfgp, &cfgp.Data[0]); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](false, "select count() from comic_files"); n != 3 {
		t.Errorf("files after a second scan: %d", n)
	}
}
