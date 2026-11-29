package games

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/pelletier/go-toml/v2"
)

func TestReleaseScore(t *testing.T) {
	snes := &database.GameWanted{
		Title:  "The Legend of Zelda: A Link to the Past",
		System: "snes",
		Year:   1991,
	}
	pc := &database.GameWanted{Title: "Myst", System: "windows"}

	for _, tc := range []struct {
		w     *database.GameWanted
		title string
		cat   string
		fits  bool
	}{
		{snes, "Legend.of.Zelda.A.Link.to.the.Past.SNES-GoodSet", "1000", true},
		{snes, "Legend of Zelda A Link to the Past (1991) Super Nintendo", "1000", true},
		{snes, "Legend.of.Zelda.A.Link.to.the.Past.GBA-Venom", "1000", false},
		{snes, "Legend.of.Zelda.SNES", "1000", false},
		{snes, "Legend.of.Zelda.A.Link.to.the.Past.SNES.Manual", "1000", false},
		{pc, "Myst.Masterpiece.Edition-GOG", "4050", true},
		{pc, "Myst-PROPHET", "4050", true},
		{pc, "Myst-PROPHET", "1000", false},
		{pc, "Myst.Update.v1.2-PLAZA", "4050", false},
	} {
		if got := ReleaseScore(
			tc.w,
			&apiexternal_v2.Nzb{Title: tc.title, Category: tc.cat},
		) >= 0; got != tc.fits {
			t.Errorf("%s / %s: fits %v", tc.w.Title, tc.title, got)
		}
	}

	exact := ReleaseScore(
		snes,
		&apiexternal_v2.Nzb{Title: "Legend of Zelda A Link to the Past (1991) SNES"},
	)
	longer := ReleaseScore(
		snes,
		&apiexternal_v2.Nzb{
			Title: "Legend of Zelda A Link to the Past SNES Hack Collection Deluxe Edition",
		},
	)

	if exact <= longer {
		t.Errorf("the closer release isn't preferred: %d <= %d", exact, longer)
	}
}

// useConfig loads a config with a movie group (required) and the given
// parts, and a migrated test DB.
func useConfig(t *testing.T, cfg config.MainConfig) {
	t.Helper()

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	old := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = old })

	cfg.General.WorkerFiles, cfg.General.WorkerParse, cfg.General.WorkerSearch = 1, 1, 1
	cfg.Lists = append(cfg.Lists, config.ListsConfig{Name: "listA"})
	cfg.Paths = append(cfg.Paths, config.PathsConfig{Name: "alpha"})
	cfg.Quality = append(cfg.Quality, config.QualityConfig{Name: "HD"})
	cfg.Scheduler = append(
		cfg.Scheduler,
		config.SchedulerConfig{Name: "Default", IntervalImdb: "3d"},
	)
	cfg.Media.Movies = []config.MediaTypeConfig{{
		Name: "EN", TemplateQuality: "HD", TemplateScheduler: "Default",
		Data: []config.MediaDataConfig{{TemplatePath: "alpha"}},
	}}

	b, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(config.Configfile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}
}

// TestWantedFlow: a wanted game is searched on the indexer of the group's
// quality profile, the fitting release (not the GBA one) goes to its
// blackhole downloader, and the finished download is moved from the import
// path into the system's ROM folder.
func TestWantedFlow(t *testing.T) {
	var searched string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".nzb") {
			_, _ = io.WriteString(w, "<nzb/>")
			return
		}

		searched = r.URL.RawQuery
		base := "http://" + r.Host

		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprintf(
			w,
			`<?xml version="1.0"?><rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/"><channel>
<item><title>ActRaiser.GBA-Venom</title><guid>a1</guid><link>%[1]s/get/a1.nzb</link><newznab:attr name="category" value="1000"/><newznab:attr name="size" value="1000"/></item>
<item><title>ActRaiser.SNES-GoodSet</title><guid>a2</guid><link>%[1]s/get/a2.nzb</link><newznab:attr name="category" value="1000"/><newznab:attr name="size" value="2000"/></item>
</channel></rss>`,
			base,
		)
	}))
	defer srv.Close()

	root := t.TempDir()
	roms, dl := filepath.Join(root, "roms"), filepath.Join(root, "downloads")
	_ = os.MkdirAll(filepath.Join(roms, "snes", "roms"), 0o755)
	_ = os.MkdirAll(dl, 0o755)

	useConfig(t, config.MainConfig{
		Indexers: []config.IndexersConfig{
			{Name: "fake", IndexerType: "newznab", URL: srv.URL, Apikey: "k", Enabled: true},
		},
		Downloader: []config.DownloaderConfig{{Name: "hole", DlType: "drone", Enabled: true}},
		Paths: []config.PathsConfig{
			{Name: "roms", Path: roms},
			{Name: "game nzb", Path: dl},
			{Name: "game import", Path: dl},
		},
		Quality: []config.QualityConfig{
			{
				Name:         "Games",
				WantedSystem: []string{"snes", "dos"},
				Indexer: []config.QualityIndexerConfig{
					{
						TemplateIndexer:    "fake",
						TemplateDownloader: "hole",
						TemplatePathNzb:    "game nzb",
						CategoryDownloader: "games",
						CategoriesIndexer:  "1000",
					},
				},
			},
		},
		Media: config.MediaConfig{Games: []config.MediaTypeConfig{
			{
				Name:            "retro",
				TemplateQuality: "Games",
				Data: []config.MediaDataConfig{
					{TemplatePath: "roms"},
				},
				DataImport: []config.MediaDataImportConfig{{TemplatePath: "game import"}},
			},
		}},
	})

	w := database.GameWanted{
		MediaGroup: "retro",
		System:     "snes",
		IgdbID:     7,
		Title:      "ActRaiser",
		Year:       1990,
	}
	if added, err := database.AddGameWanted(&w); !added || err != nil {
		t.Fatal(added, err)
	}

	// Not in the profile's wanted_system: not searched.
	psx := database.GameWanted{
		MediaGroup: "retro",
		System:     "psx",
		IgdbID:     8,
		Title:      "Wild Arms",
		Year:       1996,
	}
	if added, err := database.AddGameWanted(&psx); !added || err != nil {
		t.Fatal(added, err)
	}

	SearchWanted(context.Background(), 0)

	if open := database.GameWantedByStatus(
		database.GameWantedOpen,
	); len(open) != 1 ||
		!strings.Contains(open[0].Message, "wanted_system") ||
		strings.Contains(searched, "Wild") {
		t.Errorf("unwanted system: %+v / %s", open, searched)
	}

	if !strings.Contains(searched, "t=search") || !strings.Contains(searched, "q=ActRaiser") ||
		!strings.Contains(searched, "cat=1000") {
		t.Errorf("search: %s", searched)
	}

	got := database.GameWantedByStatus(database.GameWantedDownloading)
	if len(got) != 1 || got[0].ReleaseTitle != "ActRaiser.SNES-GoodSet" {
		t.Fatalf(
			"after the search: %+v / %+v",
			got,
			database.GameWantedByStatus(database.GameWantedOpen),
		)
	}

	if _, err := os.Stat(filepath.Join(dl, "ActRaiser.SNES-GoodSet.nzb")); err != nil {
		t.Errorf("blackhole file: %v", err)
	}

	// The client unpacked it into a folder; it is moved once it is old enough.
	folder := filepath.Join(dl, "ActRaiser SNES-GoodSet")
	_ = os.MkdirAll(folder, 0o755)
	_ = os.WriteFile(filepath.Join(folder, "ActRaiser (U).sfc"), []byte("rom"), 0o644)
	_ = os.WriteFile(filepath.Join(folder, "release.nfo"), []byte("nfo"), 0o644)

	ImportFinished(context.Background())

	if len(database.GameWantedByStatus(database.GameWantedDone)) != 0 {
		t.Fatal("imported while the download is still fresh")
	}

	old := time.Now().Add(-time.Hour)
	for _, p := range []string{folder, filepath.Join(folder, "ActRaiser (U).sfc"), filepath.Join(folder, "release.nfo")} {
		_ = os.Chtimes(p, old, old)
	}

	ImportFinished(context.Background())

	if done := database.GameWantedByStatus(database.GameWantedDone); len(done) != 1 {
		t.Fatalf("not imported: %+v", database.GameWantedByStatus(database.GameWantedDownloading))
	}

	if _, err := os.Stat(filepath.Join(roms, "snes", "roms", "ActRaiser (U).sfc")); err != nil {
		t.Errorf("rom not moved: %v", err)
	}

	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("download folder left")
	}
}

// TestImportPCGame: a PC game folder is packed as "Title (Year).zip" into
// the folder named after the system (eXoWin3x).
func TestImportPCGame(t *testing.T) {
	root := t.TempDir()
	win, src := filepath.Join(root, "eXoWin3x"), filepath.Join(root, "Myst-GOG")
	_ = os.MkdirAll(win, 0o755)
	_ = os.MkdirAll(filepath.Join(src, "data"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "myst.exe"), []byte("exe"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "data", "level.dat"), []byte("dat"), 0o644)

	g := &config.MediaTypeConfig{Name: "pc", Data: dataPaths(win)}

	dest, err := importDownload(
		g,
		&database.GameWanted{Title: "Myst: Masterpiece", Year: 1993, System: "windows"},
		src,
	)
	if err != nil {
		t.Fatal(err)
	}

	z, err := zip.OpenReader(filepath.Join(dest, "Myst - Masterpiece (1993).zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()

	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}

	if strings.Join(names, ",") != "data/level.dat,myst.exe" {
		t.Errorf("zip: %v", names)
	}
}
