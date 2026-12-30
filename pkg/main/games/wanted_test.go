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
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/pelletier/go-toml/v2"
)

func TestReleaseScore(t *testing.T) {
	snes := &database.GameWanted{
		Title:  "The Legend of Zelda: A Link to the Past",
		System: "snes",
		Year:   1991,
	}
	pc := &database.GameWanted{Title: "Myst", System: "windows"}

	tcs := []struct {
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
		// A sequel isn't the wanted game; a year after the title is.
		{pc, "Myst.III.Exile-GOG", "4050", false},
		{pc, "Myst.2-GOG", "4050", false},
		{pc, "Myst.1993-GOG", "4050", true},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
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
	cfg.Lists = append(
		cfg.Lists,
		config.ListsConfig{ListBaseSettings: config.ListBaseSettings{Name: "listA"}},
	)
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

	SearchWanted(context.Background(), 0, "")

	if open := database.GameWantedByStatus(
		new(database.GameWantedOpen),
	); len(open) != 1 ||
		!strings.Contains(open[0].Message, "wanted_system") ||
		strings.Contains(searched, "Wild") {
		t.Errorf("unwanted system: %+v / %s", open, searched)
	}

	// The platform is searched with the title first.
	if !strings.Contains(searched, "t=search") || !strings.Contains(searched, "q=ActRaiser+snes") ||
		!strings.Contains(searched, "cat=1000") {
		t.Errorf("search: %s", searched)
	}

	got := database.GameWantedByStatus(new(database.GameWantedDownloading))
	if len(got) != 1 || got[0].ReleaseTitle != "ActRaiser.SNES-GoodSet" {
		t.Fatalf(
			"after the search: %+v / %+v",
			got,
			database.GameWantedByStatus(new(database.GameWantedOpen)),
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

	if len(database.GameWantedByStatus(new(database.GameWantedDone))) != 0 {
		t.Fatal("imported while the download is still fresh")
	}

	old := time.Now().Add(-time.Hour)
	items := []string{
		folder,
		filepath.Join(folder, "ActRaiser (U).sfc"),
		filepath.Join(folder, "release.nfo"),
	}
	for itemIndex := range items {
		p := items[itemIndex]
		_ = os.Chtimes(p, old, old)
	}

	ImportFinished(context.Background())

	if done := database.GameWantedByStatus(new(database.GameWantedDone)); len(done) != 1 {
		t.Fatalf(
			"not imported: %+v",
			database.GameWantedByStatus(new(database.GameWantedDownloading)),
		)
	}

	if _, err := os.Stat(filepath.Join(roms, "snes", "roms", "ActRaiser (U).sfc")); err != nil {
		t.Errorf("rom not moved: %v", err)
	}

	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("download folder left")
	}

	// A game the collection has now isn't searched again.
	again := database.GameWanted{MediaGroup: "retro", System: "snes", Title: "ActRaiser"}
	if _, err := database.AddGameWanted(&again); err != nil {
		t.Fatal(err)
	}

	searched = ""

	SearchWanted(context.Background(), 0, "")

	if m := database.FindGameWanted(new("retro"), new("snes"), new("ActRaiser")); m == nil ||
		m.Status != database.GameWantedDone || searched != "" {
		t.Errorf("collection game searched: %+v, query %q", m, searched)
	}

	// Search & Download: every release with its fit, the fitting first; a
	// manual download becomes a wanted game being downloaded.
	g := config.GetSettingsGame("retro")

	rels, errs := SearchReleases(context.Background(), g, "snes", "ActRaiser")
	if len(errs) > 0 || len(rels) != 2 || rels[0].Score < 0 ||
		!strings.Contains(rels[0].Title, "SNES") ||
		rels[1].Score >= 0 {
		t.Fatalf("releases %+v, errors %v", rels, errs)
	}

	if err := DownloadGameRelease(g, new("psx"), new("Wild Arms"), "admin", &rels[0]); err == nil {
		t.Error("a system outside wanted_system was downloaded")
	}

	if err := DownloadGameRelease(
		g,
		new("snes"),
		new("Soul Blazer"),
		"admin",
		&rels[0],
	); err != nil {
		t.Fatal(err)
	}

	if m := database.FindGameWanted(
		new("retro"),
		new("snes"),
		new("Soul Blazer"),
	); m == nil ||
		m.Status != database.GameWantedDownloading {
		t.Errorf("manual download: %+v", m)
	}

	if err := DownloadGameRelease(
		g,
		new("snes"),
		new("Soul Blazer"),
		"admin",
		&rels[0],
	); err == nil {
		t.Error("a game being downloaded was sent again")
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
	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		names = append(names, f.Name)
	}

	if logger.JoinStringsSep(names, ",") != "data/level.dat,myst.exe" {
		t.Errorf("zip: %v", names)
	}
}

// TestImportConsoleDump: a console dump of several files is kept whole in
// a folder of the game's name, in a new system folder of the ROM folder;
// the scan takes the folder as one game.
func TestImportConsoleDump(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	root := t.TempDir()
	roms, src := filepath.Join(root, "roms"), filepath.Join(root, "dl", "Demons.Souls.PS3-DUPLEX")
	touch(t, filepath.Join(roms, "snes", "Super Mario World (USA).sfc"))
	touch(t, filepath.Join(src, "PS3_GAME", "PARAM.SFO"))
	touch(t, filepath.Join(src, "PS3_GAME", "ICON0.PNG"))
	touch(t, filepath.Join(src, "PS3_GAME", "USRDIR", "data.dat"))
	touch(t, filepath.Join(src, "demons.souls.nfo"))
	touch(t, filepath.Join(src, "demons.souls.sfv"))

	g := &config.MediaTypeConfig{Name: "consoles", Data: dataPaths(roms)}

	dest, err := importDownload(
		g,
		&database.GameWanted{Title: "Demon's Souls", Year: 2009, System: "ps3"},
		src,
	)
	if err != nil {
		t.Fatal(err)
	}

	if want := filepath.Join(roms, "ps3", "Demon's Souls (2009)"); dest != want {
		t.Fatalf("dest %s, want %s", dest, want)
	}

	items := []string{"PS3_GAME/PARAM.SFO", "PS3_GAME/ICON0.PNG", "PS3_GAME/USRDIR/data.dat"}
	for itemIndex := range items {
		f := items[itemIndex]
		if _, err := os.Stat(filepath.Join(dest, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}

	if _, err := os.Stat(filepath.Join(dest, "demons.souls.nfo")); err == nil {
		t.Error("the nfo came along")
	}

	// A single-file dump stays a file.
	touch(t, filepath.Join(roms, "switch", "Mario Kart 8 Deluxe (USA).nsp"))

	st := ScanGroup(context.Background(), g)
	if st.Found != 3 {
		t.Fatalf("scan: %+v", st)
	}

	got := map[string]database.Game{}
	gms := database.StructscanT[database.Game](
		false,
		0,
		"select "+database.GameColumns+" from games",
	)
	for gmIndex := range gms {
		gm := gms[gmIndex]
		got[gm.Title] = gm
	}

	if d := got["Demon's Souls"]; d.System != "ps3" || d.Location != dest || d.Year != 2009 ||
		d.FileSize != 12 {
		t.Errorf("folder game: %+v", d)
	}

	if m := got["Mario Kart 8 Deluxe"]; m.System != "switch" || m.Region != "USA" {
		t.Errorf("file game: %+v", m)
	}

	if PlayAs(&database.Game{System: "ps3"}).Playable() {
		t.Error("ps3 plays in the browser")
	}
}

// TestCollectionKnows: a found game is in the collection by IGDB ID or by
// its title as the file names give it, or wanted; other systems and groups
// don't count.
func TestCollectionKnows(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []string{
		"insert into games (media_group, system, location, title, igdb_id) values ('Games', 'gbc', '/g/Tetris DX (World).gbc', 'Tetris DX', 0)," +
			" ('Games', 'gbc', '/g/Pokemon.gbc', 'Pokemon Gold', 1234), ('Games', 'gb', '/g/Tetris.gb', 'Tetris', 0), ('Other', 'gbc', '/o/Zelda.gbc', 'Zelda', 0)",
		"insert into game_wanted (media_group, system, igdb_id, title) values ('Games', 'gbc', 99, 'Magical Tetris Challenge')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	knows := CollectionKnows(new(string("Games")), new(string("gbc")))

	tcs := []struct {
		id           uint
		name         string
		have, wanted bool
	}{
		{1, "Tetris DX", true, false},
		{1234, "Pokémon Gold Version", true, false},
		{99, "Magical Tetris Challenge", false, true},
		{5, "Tetris", false, false}, // the gb one
		{6, "Zelda", false, false},  // another group
	}
	for tcIndex := range tcs {
		tc := tcs[tcIndex]
		if have, wanted := knows(tc.id, tc.name); have != tc.have || wanted != tc.wanted {
			t.Errorf("%s: have %v wanted %v", tc.name, have, wanted)
		}
	}
}

// TestImportPermissions: an imported game gets set_chmod and its new
// folders set_chmod_folder of the library folder; the wait between
// searches follows its missing_scan_interval.
func TestImportPermissions(t *testing.T) {
	root := t.TempDir()
	roms := filepath.Join(root, "roms")
	touch(t, filepath.Join(roms, "snes", "Super Mario World (USA).sfc"))
	touch(t, filepath.Join(root, "dl", "Soul Blazer (USA).sfc"))
	touch(t, filepath.Join(root, "dump", "PS3_GAME", "PARAM.SFO"))
	touch(t, filepath.Join(root, "dump", "PS3_GAME", "ICON0.PNG"))

	g := &config.MediaTypeConfig{Name: "consoles", Data: dataPaths(roms)}
	g.Data[0].CfgPath.SetChmod, g.Data[0].CfgPath.SetChmodFolder = "0600", "0700"

	if _, err := importDownload(g, &database.GameWanted{Title: "Soul Blazer", System: "snes"},
		filepath.Join(root, "dl", "Soul Blazer (USA).sfc")); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(
		filepath.Join(roms, "snes", "Soul Blazer (USA).sfc"),
	); err != nil ||
		st.Mode().Perm() != 0o600 {
		t.Errorf("file mode: %v %v", st, err)
	}

	dest, err := importDownload(
		g,
		&database.GameWanted{Title: "Demon's Souls", Year: 2009, System: "ps3"},
		filepath.Join(root, "dump"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{
		dest: 0o700, filepath.Join(dest, "PS3_GAME"): 0o700, filepath.Join(dest, "PS3_GAME", "PARAM.SFO"): 0o600,
	} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: mode %v (%v), want %v", p, st.Mode().Perm(), err, want)
		}
	}

	if w := searchWait(g); w != searchEvery {
		t.Errorf("wait without missing_scan_interval = %v", w)
	}
	g.Data[0].CfgPath.MissingScanInterval = 3
	if w := searchWait(g); w != 72*time.Hour {
		t.Errorf("wait = %v, want 72h", w)
	}
	if w := searchWait(nil); w != searchEvery {
		t.Errorf("wait of an unknown group = %v", w)
	}
}

// TestImportKeepsDownloadOnConflict: when one target exists already the
// import moves nothing, so the download stays complete for the next run.
func TestImportKeepsDownloadOnConflict(t *testing.T) {
	root := t.TempDir()
	roms, src := filepath.Join(root, "roms"), filepath.Join(root, "dl", "FF7.PSX")
	touch(t, filepath.Join(roms, "psx", "roms", "ff7.cue"))
	touch(t, filepath.Join(src, "ff7.bin"))
	touch(t, filepath.Join(src, "ff7.cue"))

	g := &config.MediaTypeConfig{Name: "retro", Data: dataPaths(roms)}

	_, err := importDownload(
		g,
		&database.GameWanted{Title: "Final Fantasy VII", System: "psx"},
		src,
	)
	if err == nil {
		t.Fatal("import over an existing file succeeded")
	}

	files := []string{"ff7.bin", "ff7.cue"}
	for fileIndex := range files {
		if _, err := os.Stat(filepath.Join(src, files[fileIndex])); err != nil {
			t.Errorf("%s left the download: %v", files[fileIndex], err)
		}
	}

	if _, err := os.Stat(filepath.Join(roms, "psx", "roms", "ff7.bin")); err == nil {
		t.Error("ff7.bin was moved")
	}
}
