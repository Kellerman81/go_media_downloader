package utils

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openlibrary"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/pelletier/go-toml/v2"
)

func TestListJobEnabled(t *testing.T) {
	tests := []struct {
		name string
		list config.MediaListsConfig
		want bool
	}{
		{
			"disabled media list",
			config.MediaListsConfig{
				Enabled: false,
				CfgList: &config.ListsConfig{
					ListBaseSettings: config.ListBaseSettings{Enabled: true},
				},
			},
			false,
		},
		{"no template list", config.MediaListsConfig{Enabled: true}, false},
		{
			"disabled template list",
			config.MediaListsConfig{
				Enabled: true,
				CfgList: &config.ListsConfig{
					ListBaseSettings: config.ListBaseSettings{Enabled: false},
				},
			},
			false,
		},
		{
			"enabled",
			config.MediaListsConfig{
				Enabled: true,
				CfgList: &config.ListsConfig{
					ListBaseSettings: config.ListBaseSettings{Enabled: true},
				},
			},
			true,
		},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := listJobEnabled(&tt.list); got != tt.want {
			t.Errorf("%s: listJobEnabled = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRunjobAllListsSkipsDisabledAndHonoursCancel(t *testing.T) {
	cfgp := &config.MediaTypeConfig{
		Lists: []config.MediaListsConfig{
			{
				Name:    "a",
				Enabled: false,
				CfgList: &config.ListsConfig{
					ListBaseSettings: config.ListBaseSettings{Enabled: true},
				},
			},
			{Name: "b", Enabled: true},
		},
	}

	// Every list is skipped, so no per-list job (and no DB access) runs.
	if err := runjobAllLists(context.Background(), "checkmissing", cfgp, 0); err != nil {
		t.Fatalf("all lists disabled: got %v, want nil", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := runjobAllLists(ctx, "checkmissing", cfgp, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: got %v, want context.Canceled", err)
	}
}

func TestMBTitleCompatible(t *testing.T) {
	tests := []struct {
		local, mb string
		want      bool
	}{
		{"Greatest Hits", "Greatest Hits", true},
		{"Greatest Hits", "greatest hits (Deluxe Edition)", true},
		{"Album [Remastered]", "Album", true},
		{"Greatest Hits", "Greatest Hits II", false},
		{"Greatest Hits", "Greatest Hits Live", false},
		{"", "Anything", false},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := mbTitleCompatible(tt.local, tt.mb); got != tt.want {
			t.Errorf("mbTitleCompatible(%q, %q) = %v; want %v", tt.local, tt.mb, got, tt.want)
		}
	}
}

// Filename fallback numbers per disc, so a two-disc album sorted by name
// validates instead of putting disc 2 at 4..6.
func TestVerifyAndSortTracksFilenameFallbackPerDisc(t *testing.T) {
	album := &parser_v2.AlbumInfo{Tracks: []parser_v2.TrackInfo{
		{Filepath: "/a/CD2/b.flac", DiscNumber: 2, TrackNumber: 9},
		{Filepath: "/a/CD1/a.flac", DiscNumber: 1, TrackNumber: 7},
		{Filepath: "/a/CD1/b.flac", DiscNumber: 1, TrackNumber: 7},
		{Filepath: "/a/CD2/a.flac", DiscNumber: 2, TrackNumber: 9},
	}}

	if !verifyAndSortTracks(album) {
		t.Fatal("verifyAndSortTracks = false; want per-disc positional numbering to validate")
	}

	want := []struct{ disc, track int }{{1, 1}, {1, 2}, {2, 1}, {2, 2}}
	for wantIndex := range want {
		w := &want[wantIndex]

		if album.Tracks[wantIndex].DiscNumber != w.disc ||
			album.Tracks[wantIndex].TrackNumber != w.track {
			t.Errorf(
				"track %d = disc %d track %d; want %d/%d",
				wantIndex,
				album.Tracks[wantIndex].DiscNumber,
				album.Tracks[wantIndex].TrackNumber,
				w.disc,
				w.track,
			)
		}
	}
}

// When no strategy validates, the tagged numbers must survive - the music path
// imports anyway and would otherwise store positional guesses.
func TestVerifyAndSortTracksRestoresTaggedNumbers(t *testing.T) {
	album := &parser_v2.AlbumInfo{Tracks: []parser_v2.TrackInfo{
		{Filepath: "/a/x.flac", DiscNumber: 1, TrackNumber: 3},
		{Filepath: "/a/y.flac", DiscNumber: 1, TrackNumber: 3},
		{Filepath: "/a/z.flac", DiscNumber: 0, TrackNumber: 3},
	}}

	if verifyAndSortTracks(album) {
		t.Fatal("verifyAndSortTracks = true; want false for duplicate tagged numbers")
	}

	for trackIndex := range album.Tracks {
		if album.Tracks[trackIndex].TrackNumber != 3 {
			t.Errorf(
				"track %d number = %d; want the tagged 3",
				trackIndex,
				album.Tracks[trackIndex].TrackNumber,
			)
		}
	}
}

// TestIncrementalLimit: missing searches take search_missing_incremental,
// upgrade searches search_upgrade_incremental, 20 when unset, full ones all.
func TestIncrementalLimit(t *testing.T) {
	cfgp := &config.MediaTypeConfig{SearchmissingIncremental: 100, SearchupgradeIncremental: 15}

	for job, want := range map[string]uint16{
		logger.StrSearchMissingInc:       100,
		logger.StrSearchMissingIncTitle:  100,
		logger.StrSearchUpgradeInc:       15,
		logger.StrSearchUpgradeIncTitle:  15,
		logger.StrSearchUpgradeFull:      0,
		logger.StrSearchMissingFullTitle: 0,
	} {
		if got := incrementalLimit(job, cfgp); got != want {
			t.Errorf("%s: %d, want %d", job, got, want)
		}
	}

	if got := incrementalLimit(logger.StrSearchUpgradeInc, &config.MediaTypeConfig{}); got != 20 {
		t.Errorf("default: %d", got)
	}
}

// TestUpgradeSearchFollowsPath: a group whose library path has upgrade =
// false runs no upgrade search; its missing search still runs (and here
// fails for want of lists).
func TestUpgradeSearchFollowsPath(t *testing.T) {
	cfgp := &config.MediaTypeConfig{
		Data: []config.MediaDataConfig{
			{TemplatePath: "lib", CfgPath: &config.PathsConfig{Name: "lib"}},
		},
		DataLen: 1,
	}

	if err := jobsearchmedia(context.Background(), cfgp, false, false, 0); err != nil {
		t.Errorf("upgrade search with upgrade = false: %v", err)
	}

	if err := jobsearchmedia(
		context.Background(),
		cfgp,
		true,
		false,
		0,
	); !errors.Is(
		err,
		errNoLists,
	) {
		t.Errorf("missing search: %v", err)
	}

	cfgp.Data[0].CfgPath.Upgrade = true
	if err := jobsearchmedia(
		context.Background(),
		cfgp,
		false,
		false,
		0,
	); !errors.Is(
		err,
		errNoLists,
	) {
		t.Errorf("upgrade search with upgrade = true: %v", err)
	}
}

// TestBooksScanAddFound: a scan of a book folder with add_found adds a book
// that isn't in the database yet (found on OpenLibrary by the file's title
// and author) to the folder's add_found_list, with its file. Before, the
// file stopped at "book not found".
func TestBooksScanAddFound(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		restore, err := database.UseMigratedTestDB("../schema/db")
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(restore)

		old := providers.GetOpenLibrary()
		t.Cleanup(func() { providers.SetOpenLibrary(old) })
		providers.SetOpenLibrary(openlibrary.NewProvider())

		root := t.TempDir()
		book := filepath.Join(
			root,
			"A",
			"Ada Placeholder",
			"The Mock Manuscript",
			"Ada Placeholder - The Mock Manuscript.epub",
		)
		if err := os.MkdirAll(filepath.Dir(book), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(book, []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}

		cfg := config.MainConfig{
			General: config.GeneralConfig{
				JobSettings: config.JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
			},
			Paths:   []config.PathsConfig{{Name: "bookpath", Path: root}},
			Quality: []config.QualityConfig{{Name: "Q"}},
			Lists: []config.ListsConfig{
				{ListBaseSettings: config.ListBaseSettings{Name: "listA"}},
			},
			Scheduler: []config.SchedulerConfig{{Name: "Default"}},
			Media: config.MediaConfig{Books: []config.MediaTypeConfig{
				{
					Name:              "B",
					TemplateQuality:   "Q",
					TemplateScheduler: "Default",
					Data: []config.MediaDataConfig{
						{TemplatePath: "bookpath", AddFound: true, AddFoundList: "Book Library"},
					},
					Lists: []config.MediaListsConfig{
						{
							Name:            "Book Library",
							TemplateList:    "listA",
							TemplateQuality: "Q",
							Enabled:         true,
						},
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

		cfgp := config.GetSettingsMedia("book_B")
		if cfgp == nil {
			t.Fatal("book_B is not a media group")
		}

		if err := newfilesloop(context.Background(), cfgp, &cfgp.Data[0]); err != nil {
			t.Fatal(err)
		}

		files := database.Getdatarow[int](false, `select count() from book_files f
			inner join books e on e.id = f.book_id and e.listname = 'Book Library'
			inner join dbbooks d on d.id = e.dbbook_id and d.title = 'The Mock Manuscript'`)
		if files != 1 {
			t.Fatalf("book with its file in the add_found_list: %d", files)
		}
	})
}
