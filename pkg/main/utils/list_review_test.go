package utils

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/pelletier/go-toml/v2"
)

// TestListReview: a list without add_found isn't imported by the job; the
// review shows the source with what the group has, and adds one entry.
func TestListReview(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	csvFile := filepath.Join(t.TempDir(), "list.csv")
	if err := os.WriteFile(
		csvFile,
		[]byte("Position,Const,Title\n1,tt0000001,One\n2,tt0000002,Two\n3,tt0000002,Two\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	cfg := config.MainConfig{
		General: config.GeneralConfig{
			JobSettings: config.JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
		},
		Paths:     []config.PathsConfig{{Name: "p", Path: t.TempDir()}},
		Quality:   []config.QualityConfig{{Name: "Q"}},
		Scheduler: []config.SchedulerConfig{{Name: "Default"}},
		Lists: []config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{
			Name: "csv", ListType: "imdbfile", IMDBCSVFile: csvFile, Enabled: true,
		}}},
		Media: config.MediaConfig{Movies: []config.MediaTypeConfig{{
			Name: "EN", TemplateQuality: "Q", TemplateScheduler: "Default",
			Data: []config.MediaDataConfig{{TemplatePath: "p"}},
			Lists: []config.MediaListsConfig{
				{
					Name:            "Have",
					TemplateList:    "csv",
					TemplateQuality: "Q",
					Enabled:         true,
					Addfound:        true,
				},
				{Name: "Review", TemplateList: "csv", TemplateQuality: "Q", Enabled: true},
			},
		}}},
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

	Init()
	worker.InitWorkerPools(1, 1, 1, 1, 1, 1)
	t.Cleanup(worker.CloseWorkerPools)

	values := []string{
		"insert into dbmovies (id, title, year, imdb_id) values (1, 'One', 2001, 'tt0000001'), (2, 'Two', 2002, 'tt0000002')",
		"insert into movies (id, dbmovie_id, listname, quality_profile) values (1, 1, 'Have', 'Q')",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	cfgp := config.GetSettingsMedia("movie_EN")
	ctx := context.Background()

	// The job leaves the list without add_found alone.
	if err := importnewsingle(ctx, cfgp, &cfgp.Lists[1], 1, false); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](
		false,
		"select count(*) from movies where listname = 'Review'",
	); n != 0 {
		t.Fatalf("the job imported %d entries", n)
	}

	items, err := ListReview(ctx, cfgp, 1)
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 2 || items[0].Title != "One" || items[0].Year != 2001 || items[0].Have != 1 ||
		items[0].DbID != 1 ||
		items[1].Title != "Two" ||
		items[1].Have != 0 ||
		items[1].Kind != "movie" {
		t.Fatalf("review: %+v", items)
	}

	if err := AddListReviewItem(ctx, cfgp, 1, "movie", items[1].Entry); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](
		false,
		"select count(*) from movies where listname = 'Review' and dbmovie_id = 2",
	); n != 1 {
		t.Errorf("added %d", n)
	}

	if err := AddListReviewItem(ctx, cfgp, 1, "movie", "{"); err == nil {
		t.Error("a bad entry was accepted")
	}
}
