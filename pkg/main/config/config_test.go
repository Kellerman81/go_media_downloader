package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/pelletier/go-toml/v2"
)

func testMedia(name, quality string) MediaTypeConfig {
	return MediaTypeConfig{
		Name:              name,
		TemplateQuality:   quality,
		TemplateScheduler: "Default",
		Data:              []MediaDataConfig{{TemplatePath: "alpha"}},
		Lists: []MediaListsConfig{{
			Name:            name + "-list",
			TemplateList:    "listA",
			TemplateQuality: quality,
		}},
	}
}

func testMainConfig() *MainConfig {
	return &MainConfig{
		General: GeneralConfig{
			JobSettings: JobSettings{WorkerFiles: 1, WorkerParse: 1, WorkerSearch: 1},
		},
		Downloader: []DownloaderConfig{{Name: "dl2"}, {Name: "dl1"}},
		Indexers:   []IndexersConfig{{Name: "idx", URL: "http://x"}},
		Lists:      []ListsConfig{{ListBaseSettings: ListBaseSettings{Name: "listA"}}},
		Paths:      []PathsConfig{{Name: "zeta"}, {Name: "alpha"}, {Name: "mid"}},
		Quality: []QualityConfig{{
			Name:    "HD",
			Indexer: []QualityIndexerConfig{{TemplateIndexer: "idx", TemplateDownloader: "dl1"}},
		}},
		Regex:        []RegexConfig{{Name: "r1"}},
		Notification: []NotificationConfig{{Name: "n1"}},
		Scheduler:    []SchedulerConfig{{Name: "Default", IntervalImdb: "3d"}, {Name: "Other"}},
		Media: MediaConfig{
			Movies:     []MediaTypeConfig{testMedia("M", "HD")},
			Series:     []MediaTypeConfig{testMedia("S", "HD")},
			Books:      []MediaTypeConfig{testMedia("B", "HD")},
			AudioBooks: []MediaTypeConfig{testMedia("A", "HD")},
			Music:      []MediaTypeConfig{testMedia("Mu", "HD")},
		},
	}
}

// useTempConfig writes cfg to a temp config file, loads it, and restores the
// previous global state afterwards.
func useTempConfig(t *testing.T, cfg *MainConfig) string {
	t.Helper()

	oldFile := Configfile
	oldSnap := getCurrentConfig()

	Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() {
		Configfile = oldFile
		if oldSnap != nil {
			configSnapshot.Store(oldSnap)
		}
	})

	cnt, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(Configfile, cnt, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Loadallsettings(false); err != nil {
		t.Fatalf("load: %v", err)
	}

	return Configfile
}

func names[T any](items []T, name func(*T) string) string {
	out := make([]string, len(items))
	for itemIndex := range items {
		out[itemIndex] = name(&items[itemIndex])
	}

	return logger.JoinStringsSep(out, ",")
}

func TestWriteCfgRoundTripPreservesAllSectionsAndOrder(t *testing.T) {
	useTempConfig(t, testMainConfig())

	// Simulate a UI save: update one entry, then WriteCfg.
	if err := UpdateCfgEntry(
		Conf{Name: "path_mid", Data: PathsConfig{Name: "mid", MinSize: 5}},
	); err != nil {
		t.Fatal(err)
	}

	if err := WriteCfg(); err != nil {
		t.Fatal(err)
	}

	got, err := Readconfigtoml()
	if err != nil {
		t.Fatal(err)
	}

	mn := func(c *MediaTypeConfig) string { return c.Name }
	checks := map[string][2]string{
		"movies":     {names(got.Media.Movies, mn), "M"},
		"series":     {names(got.Media.Series, mn), "S"},
		"books":      {names(got.Media.Books, mn), "B"},
		"audiobooks": {names(got.Media.AudioBooks, mn), "A"},
		"music":      {names(got.Media.Music, mn), "Mu"},
		"paths": {
			names(got.Paths, func(c *PathsConfig) string { return c.Name }),
			"zeta,alpha,mid",
		},
		"downloader": {
			names(got.Downloader, func(c *DownloaderConfig) string { return c.Name }),
			"dl2,dl1",
		},
		"scheduler": {
			names(got.Scheduler, func(c *SchedulerConfig) string { return c.Name }),
			"Default,Other",
		},
	}
	for section, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s: got %q, want %q", section, c[0], c[1])
		}
	}

	if got.Paths[2].MinSize != 5 {
		t.Errorf("updated path not persisted: %+v", got.Paths[2])
	}

	if opts := GetSettingTemplatesFor("path")["options"]; logger.JoinStringsSep(
		opts,
		",",
	) != ",zeta,alpha,mid" {
		t.Errorf("template options not in file order: %v", opts)
	}
}

func TestUpdateDeleteBookAudiobookMusic(t *testing.T) {
	useTempConfig(t, testMainConfig())

	prefixes := []string{"book_", "audiobook_", "music_"}
	for prefixeIndex := range prefixes {
		prefix := prefixes[prefixeIndex]
		key := prefix + "New"
		if err := UpdateCfgEntry(Conf{Name: key, Data: testMedia("New", "HD")}); err != nil {
			t.Fatalf("%s update: %v", key, err)
		}

		cfg := GetSettingsMedia(key)
		if cfg == nil || cfg.CfgQuality == nil {
			t.Fatalf("%s missing after update: %+v", key, cfg)
		}

		if err := DeleteCfgEntry(key); err != nil {
			t.Fatalf("%s delete: %v", key, err)
		}

		if GetSettingsMedia(key) != nil {
			t.Fatalf("%s still present after delete", key)
		}
	}

	file, _ := Readconfigtoml()
	if len(file.Media.Books) != 1 || len(file.Media.AudioBooks) != 1 || len(file.Media.Music) != 1 {
		t.Errorf("file media counts wrong: %d %d %d",
			len(file.Media.Books), len(file.Media.AudioBooks), len(file.Media.Music))
	}

	if err := UpdateCfgEntry(Conf{Name: "bogus_x", Data: PathsConfig{Name: "x"}}); err == nil {
		t.Error("unknown prefix: expected error")
	}

	if err := UpdateCfgEntry(Conf{Name: "path_x", Data: QualityConfig{Name: "x"}}); err == nil {
		t.Error("wrong data type: expected error")
	}

	if err := DeleteCfgEntry("music_nope"); !errors.Is(err, logger.ErrNotFound) {
		t.Errorf("delete missing: got %v, want ErrNotFound", err)
	}

	if err := UpdateCfgEntryAny(42); err == nil {
		t.Error("UpdateCfgEntryAny unsupported type: expected error")
	}
}

func TestUpdateRejectsOnlyIntroducedIssues(t *testing.T) {
	cfg := testMainConfig()
	cfg.Media.Movies[0].Lists = append(
		cfg.Media.Movies[0].Lists,
		MediaListsConfig{TemplateList: "listA"},
	)
	useTempConfig(t, cfg)

	// Unrelated entry saves fine despite the pre-existing unnamed list.
	if err := UpdateCfgEntry(
		Conf{Name: "path_mid", Data: PathsConfig{Name: "mid", MinSize: 3}},
	); err != nil {
		t.Fatalf("unrelated update blocked by pre-existing problem: %v", err)
	}

	// Re-saving the media config that already has the unnamed list is fine too.
	if err := UpdateCfgEntry(Conf{Name: "movie_M", Data: GetToml().Media.Movies[0]}); err != nil {
		t.Fatalf("re-save of entry with pre-existing problem blocked: %v", err)
	}

	snap := getCurrentConfig()

	dup := testMedia("B", "HD")
	dup.Lists = append(dup.Lists, MediaListsConfig{Name: "b-LIST"})

	empty := testMedia("B", "HD")
	empty.Lists = append(empty.Lists, MediaListsConfig{})

	rejects := map[string]Conf{
		"duplicate list name": {Name: "book_B", Data: dup},
		"empty list name":     {Name: "book_B", Data: empty},
		"empty scheduler":     {Name: "scheduler_", Data: SchedulerConfig{}},
		"dangling quality":    {Name: "music_Mu", Data: testMedia("Mu", "nope")},
	}
	for name, c := range rejects {
		if err := UpdateCfgEntry(c); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}

	if err := UpdateCfgEntryAny(append(GetToml().Regex, RegexConfig{Name: "R1"})); err == nil {
		t.Error("section save introducing a duplicate: expected rejection")
	}

	if getCurrentConfig() != snap {
		t.Error("rejected update replaced the snapshot")
	}
}

func TestConcurrentUpdatesAndReads(t *testing.T) {
	useTempConfig(t, testMainConfig())

	var wg sync.WaitGroup
	stop := make(chan struct{})

	for range 4 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for {
				select {
				case <-stop:
					return
				default:
				}

				items := GetSettingsPathAll()
				for itemIndex := range items {
					p := items[itemIndex]
					_ = p.MinSize
				}

				if m := GetSettingsMedia("movie_M"); m != nil && m.Data[0].CfgPath != nil {
					_ = m.Data[0].CfgPath.MinSize
				}

				_ = GetToml()
			}
		}()
	}

	for iteration := range 20 {
		if err := UpdateCfgEntry(
			Conf{Name: "path_alpha", Data: PathsConfig{Name: "alpha", MinSize: iteration}},
		); err != nil {
			t.Error(err)
		}

		if iteration%5 == 0 {
			if err := Loadallsettings(true); err != nil {
				t.Error(err)
			}
		}
	}

	close(stop)
	wg.Wait()
}

// useSnapshot installs snap as the current config for the test.
func useSnapshot(t *testing.T, snap *ConfigSnapshot) {
	t.Helper()

	old := getCurrentConfig()
	configSnapshot.Store(snap)

	t.Cleanup(func() {
		if old != nil {
			configSnapshot.Store(old)
		} else {
			configSnapshot.Store((*ConfigSnapshot)(nil))
		}
	})
}

func TestCheckGroup(t *testing.T) {
	useSnapshot(t, &ConfigSnapshot{
		General:      &GeneralConfig{},
		Quality:      map[string]*QualityConfig{"SD": {}},
		Path:         map[string]*PathsConfig{"movies": {}},
		Media:        map[string]*MediaTypeConfig{"movie_EN": {}},
		List:         map[string]*ListsConfig{"imdb": {}},
		Indexer:      map[string]*IndexersConfig{"nzbgeek": {}},
		Regex:        map[string]*RegexConfig{"default": {}},
		Notification: map[string]*NotificationConfig{"pushover": {}},
		Downloader:   map[string]*DownloaderConfig{"sab": {}},
		Scheduler:    map[string]*SchedulerConfig{"default": {}},
	})

	tests := []struct {
		prefix, name string
		want         bool
	}{
		{"quality_", "SD", true},
		{"path_", "movies", true},
		{"media_", "EN", false},
		{"list_", "imdb", true},
		{"indexer_", "nzbgeek", true},
		{"regex_", "default", true},
		{"notification_", "pushover", true},
		{"downloader_", "sab", true},
		{"scheduler_", "default", true},
		{"quality_", "HD", false},
		{"unknown_", "SD", false},
		{"quality_", "", false},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		if got := CheckGroup(tt.prefix, tt.name); got != tt.want {
			t.Errorf("CheckGroup(%q, %q) = %t, want %t", tt.prefix, tt.name, got, tt.want)
		}
	}

	// Media keys include the prefix itself.
	useSnapshot(t, &ConfigSnapshot{Media: map[string]*MediaTypeConfig{"media_movie_EN": {}}})

	if !CheckGroup("media_", "movie_EN") {
		t.Error("media key with prefix not found")
	}
}

func TestCheckGroupWithoutConfig(t *testing.T) {
	useSnapshot(t, nil)

	if CheckGroup("quality_", "SD") {
		t.Error("CheckGroup without a config reported true")
	}
}

func TestGetCfgAllAndTemplates(t *testing.T) {
	snap := &ConfigSnapshot{
		General:      &GeneralConfig{},
		Imdb:         &ImdbConfig{},
		Media:        map[string]*MediaTypeConfig{"movie_EN": {NamePrefix: "movie_EN"}},
		Downloader:   map[string]*DownloaderConfig{"sab": {Name: "sab"}},
		Indexer:      map[string]*IndexersConfig{"geek": {}},
		List:         map[string]*ListsConfig{"imdb": {}},
		Notification: map[string]*NotificationConfig{"push": {}},
		Path:         map[string]*PathsConfig{"movies": {}},
		Quality:      map[string]*QualityConfig{"SD": {Name: "SD"}},
		Regex:        map[string]*RegexConfig{"def": {}},
		Scheduler:    map[string]*SchedulerConfig{"daily": {}},
	}
	snap.cachetoml.Quality = []QualityConfig{{Name: "SD"}, {Name: "HD"}}
	snap.cachetoml.Downloader = []DownloaderConfig{{Name: "sab"}}
	useSnapshot(t, snap)

	all := GetCfgAll()
	keys := []string{
		"general",
		"imdb",
		"movie_EN",
		"downloader_sab",
		"indexer_geek",
		"list_imdb",
		"notification_push",
		"path_movies",
		"quality_SD",
		"regex_def",
		"scheduler_daily",
	}
	for keyIndex := range keys {
		key := keys[keyIndex]
		if _, ok := all[key]; !ok {
			t.Errorf("GetCfgAll is missing %q", key)
		}
	}

	if len(GetCfgAllJson()) != len(all) {
		t.Error("GetCfgAllJson differs from GetCfgAll")
	}

	if got := GetSettingTemplatesFor("quality")["options"]; !slices.Equal(
		got,
		[]string{"", "SD", "HD"},
	) {
		t.Errorf("quality templates = %v", got)
	}

	if GetSettingTemplatesFor("bogus") != nil {
		t.Error("unknown template type returned options")
	}

	if q, ok := GetSettingsQualityOk("SD"); !ok || q.Name != "SD" {
		t.Errorf("GetSettingsQualityOk(SD) = %v, %t", q, ok)
	}

	if _, ok := GetSettingsQualityOk("UHD"); ok {
		t.Error("missing quality reported ok")
	}

	if got := GetSettingsDownloaderAll(); len(got) != 1 || got[0].Name != "sab" {
		t.Errorf("GetSettingsDownloaderAll = %v", got)
	}

	counts := map[string]int{}
	RangeSettingsList(func(string, *ListsConfig) { counts["list"]++ })
	RangeSettingsIndexer(func(string, *IndexersConfig) { counts["indexer"]++ })
	RangeSettingsScheduler(func(string, *SchedulerConfig) { counts["scheduler"]++ })
	RangeSettingsNotification(func(string, *NotificationConfig) { counts["notification"]++ })
	RangeSettingsPath(func(string, *PathsConfig) { counts["path"]++ })
	RangeSettingsRegex(func(string, *RegexConfig) { counts["regex"]++ })
	RangeSettingsDownloader(func(string, *DownloaderConfig) { counts["downloader"]++ })

	items := []string{"list", "indexer", "scheduler", "notification", "path", "regex", "downloader"}
	for itemIndex := range items {
		k := items[itemIndex]
		if counts[k] != 1 {
			t.Errorf("RangeSettings for %s visited %d entries", k, counts[k])
		}
	}
}

func TestSetEntry(t *testing.T) {
	var dst QualityConfig

	if err := setEntry(
		&dst,
		Conf{Name: "q", Data: QualityConfig{Name: "HD"}},
	); err != nil ||
		dst.Name != "HD" {
		t.Errorf("value payload: %v %q", err, dst.Name)
	}

	if err := setEntry(
		&dst,
		Conf{Name: "q", Data: &QualityConfig{Name: "SD"}},
	); err != nil ||
		dst.Name != "SD" {
		t.Errorf("pointer payload: %v %q", err, dst.Name)
	}

	if err := setEntry(&dst, Conf{Name: "q", Data: (*QualityConfig)(nil)}); err == nil {
		t.Error("nil pointer payload accepted")
	}

	if err := setEntry(&dst, Conf{Name: "q", Data: PathsConfig{}}); err == nil || dst.Name != "SD" {
		t.Errorf("wrong payload type: %v, dst changed to %q", err, dst.Name)
	}
}

func TestWriteConfigFileKeepsPermissions(t *testing.T) {
	useTempConfig(t, testMainConfig())

	if err := os.Chmod(Configfile, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := WriteCfg(); err != nil {
		t.Fatal(err)
	}

	if st, err := os.Stat(Configfile); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("after save: %v, %v", st.Mode().Perm(), err)
	}

	// A new file is owner-only.
	if err := os.Remove(Configfile); err != nil {
		t.Fatal(err)
	}

	if err := writeConfigFile([]byte("[general]\n")); err != nil {
		t.Fatal(err)
	}

	if st, err := os.Stat(Configfile); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("new file: %v, %v", st.Mode().Perm(), err)
	}
}

// TestCompactConfig: a config written without comments and/or empty
// settings reads back exactly like the full file, keeps multi-line arrays
// and strings with brackets, # and = intact, and is shorter.
func TestCompactConfig(t *testing.T) {
	cfg := &MainConfig{
		General: GeneralConfig{
			MetadataSources: MetadataSources{
				AudiobookMetaSourcePriority: []string{"openlibrary", "audible"},
				MusicMetaSourcePenalties:    map[string]float64{"deezer": 0.05, "lastfm": 0},
				MovieMetaSourceImdb:         true,
			},
			ServerSettings: ServerSettings{WebPort: "9090", WebAPIKey: "a#b=c"},
		},
		Regex: []RegexConfig{
			{Name: "r", Required: []string{`\b(1080p|[a-z]+)\b`, "x # y"}, Rejected: nil},
		},
		Lists: []ListsConfig{{
			ListBaseSettings: ListBaseSettings{Name: "hallmark", ListType: "tmdbmoviediscover"},
			ListTmdbSettings: ListTmdbSettings{
				TmdbDiscover: []string{"a=1&with_genres=10749|35", "b=[2]"},
			},
		}},
	}

	full, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	decode := func(b []byte) MainConfig {
		t.Helper()

		var m MainConfig
		if err := toml.Unmarshal(b, &m); err != nil {
			t.Fatalf("decode: %v\n%s", err, b)
		}

		return m
	}

	want := decode(full)
	// A zero map entry is the same as none.
	delete(want.General.MusicMetaSourcePenalties, "lastfm")

	tcs := []struct{ comments, empty bool }{{true, false}, {false, true}, {true, true}}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		got := compactConfig(full, tc.comments, tc.empty)

		if len(got) >= len(full) {
			t.Errorf("%+v: not shorter (%d >= %d)", tc, len(got), len(full))
		}

		if tc.comments && bytes.Contains(got, []byte("\n#")) {
			t.Errorf("%+v: comments left", tc)
		}

		if tc.empty && bytes.Contains(got, []byte("= ''\n")) {
			t.Errorf("%+v: empty settings left", tc)
		}

		m := decode(got)
		if !tc.empty {
			delete(m.General.MusicMetaSourcePenalties, "lastfm")
		}

		if !reflect.DeepEqual(normalizeEmpty(m), normalizeEmpty(want)) {
			t.Errorf("%+v: reads back differently", tc)
		}
	}

	if got := compactConfig(full, false, false); !bytes.Equal(got, full) {
		t.Error("changed with both off")
	}
}

// nilEmpty sets the empty slices and maps of v to nil, as a missing
// setting decodes.
func nilEmpty(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			nilEmpty(v.Elem())
		}
	case reflect.Struct:
		for numFieldIndex := range v.NumField() {
			if v.Type().Field(numFieldIndex).IsExported() {
				nilEmpty(v.Field(numFieldIndex))
			}
		}
	case reflect.Slice:
		if v.Len() == 0 {
			if v.CanSet() {
				v.SetZero()
			}

			return
		}

		for lenIndex := range v.Len() {
			nilEmpty(v.Index(lenIndex))
		}
	case reflect.Map:
		if v.Len() == 0 && v.CanSet() {
			v.SetZero()
		}
	}
}

func normalizeEmpty(m MainConfig) MainConfig {
	nilEmpty(reflect.ValueOf(&m))

	return m
}

// exampleConfigHeader opens config/config.example.toml.
const exampleConfigHeader = `# Example config.toml - every setting, each with its description.
# Copy it to config/config.toml and change what you need; settings left
# empty, 0 or false keep their defaults, so you can also delete them
# (or set config_skip_empty = true and let the next save do it).
# Most settings can also be changed in the web interface (Admin > Config).
#
# Generated from exampleConfig in pkg/main/config/config_test.go:
#   cd pkg/main && GMD_WRITE_EXAMPLES=1 go test ./config -run TestExampleConfig

`

// exampleConfig is the configuration written to config/config.example.toml:
// one entry of every kind, so every section and setting shows up there.
func exampleConfig() *MainConfig {
	movieNaming := `{{.Dbmovie.Title}} ({{.Dbmovie.Year}})/{{.Dbmovie.Title}} ({{.Dbmovie.Year}}) [{{.Source.Resolution}} {{.Source.Quality}} {{.Source.Codec}} {{.Source.Audio}}{{if eq .Source.Proper true}} proper{{end}}{{if eq .Source.Extended true}} extended{{end}}] ({{.Source.Imdb}})`
	serieNaming := `{{.Dbserie.Seriename}}/Season {{.DbserieEpisode.Season}}/{{.Dbserie.Seriename}} S{{printf "%02s" .DbserieEpisode.Season}}{{range .Episodes}}E{{printf "%02d" .}}{{end}} [{{.Source.Resolution}} {{.Source.Quality}} {{.Source.Codec}} {{.Source.Audio}}{{if eq .Source.Proper true}} proper{{end}}] ({{.Source.Tvdb}})`

	group := func(name, quality, path, importPath string, lists ...MediaListsConfig) MediaTypeConfig {
		g := MediaTypeConfig{
			Name:              name,
			TemplateQuality:   quality,
			TemplateScheduler: "Default",
			MetadataLanguage:  "en",
			Structure:         true,
			Data: []MediaDataConfig{
				{TemplatePath: path, AddFound: true, AddFoundList: name},
			},
			Lists: lists,
			Notification: []MediaNotificationConfig{{
				MapNotification: "Pushover",
				Event:           "added_data",
				Title:           "New in {{.Configuration}}",
				Message:         "{{.Title}} ({{.Year}}) - {{.Targetpath}}",
			}},
		}
		if importPath != "" {
			g.DataImport = []MediaDataImportConfig{{TemplatePath: importPath}}
		}

		return g
	}
	list := func(name, template, quality string) MediaListsConfig {
		return MediaListsConfig{
			Name:            name,
			TemplateList:    template,
			TemplateQuality: quality,
			Enabled:         true,
			Addfound:        true,
		}
	}

	movies := group("EN", "HD", "en movies", "en movies import",
		list("EN", "imdb watchlist", "HD"),
		list("Trakt popular", "trakt popular movies", "HD"),
		list("Hallmark", "tmdb hallmark", "HD"))
	movies.Naming = movieNaming
	movies.DefaultQuality = "BluRay"
	movies.DefaultResolution = "1080p"
	movies.SearchmissingIncremental = 20
	movies.SearchupgradeIncremental = 20

	series := group("EN", "HD", "en series", "en series import",
		list("EN", "series config", "HD"),
		list("Trakt trending", "trakt trending series", "HD"))
	series.Naming = serieNaming
	series.SubtitleLanguages = []string{"en"}

	music := group(
		"Music",
		"Music",
		"music",
		"music import",
		list("Artists", "music config", "Music"),
	)
	books := group("Books", "Books", "books", "books import", list("Books", "book config", "Books"))
	audiobooks := group("Audiobooks", "Books", "audiobooks", "audiobooks import",
		list("Audiobooks", "audiobook config", "Books"))
	audiobooks.AudibleRegion = "us"
	comics := group("Comics", "Books", "comics", "", list("Pull list", "comic config", "Books"))

	pictures := MediaTypeConfig{Name: "Family", Data: []MediaDataConfig{{TemplatePath: "photos"}}}
	games := MediaTypeConfig{
		Name:       "Retro",
		Data:       []MediaDataConfig{{TemplatePath: "games"}},
		DataImport: []MediaDataImportConfig{{TemplatePath: "games import"}},
	}

	path := func(name, dir string) PathsConfig {
		return PathsConfig{
			Name:                   name,
			Path:                   dir,
			AllowedVideoExtensions: []string{".avi", ".mkv", ".mp4", ".m4v"},
			AllowedOtherExtensions: []string{".idx", ".sub", ".srt"},
			Blocked:                []string{"sample", "trailer"},
			Upgrade:                true,
			MinSize:                100,
			MaxSize:                20000,
			CleanupsizeMB:          50,
			AllowedLanguages:       []string{"English", "en", ""},
			Replacelower:           true,
			MissingScanInterval:    7,
			UpgradeScanInterval:    7,
			CheckRuntime:           true,
			MaxRuntimeDifference:   5,
		}
	}
	plain := func(name, dir string, ext func(*PathsConfig)) PathsConfig {
		p := PathsConfig{Name: name, Path: dir}
		ext(&p)

		return p
	}
	audio := func(p *PathsConfig) {
		p.AllowedAudioExtensions = []string{".mp3", ".flac", ".m4a", ".m4b", ".ogg", ".opus"}
	}
	book := func(p *PathsConfig) { p.AllowedBookExtensions = []string{".epub", ".pdf", ".mobi", ".azw3"} }
	comic := func(p *PathsConfig) { p.AllowedComicExtensions = []string{".cbz", ".cbr", ".cb7", ".pdf"} }
	moviePath := path("en movies", "/media/movies")
	moviePath.StorageLowSpacePercent = 5
	moviePath.StorageCriticalSpacePercent = 2

	return &MainConfig{
		General: GeneralConfig{
			ServerSettings: ServerSettings{
				TimeFormat:       "RFC3339",
				TimeZone:         "Europe/Berlin",
				WebPort:          "9090",
				WebAPIKey:        "change-me",
				WebPortalEnabled: true,
			},
			LoggingSettings: LoggingSettings{
				LogLevel:     "Info",
				DBLogLevel:   "Info",
				LogFileSize:  10,
				LogFileCount: 5,
				LogCompress:  true,
			},
			JobSettings: JobSettings{
				WorkerMetadata:         4,
				WorkerFiles:            2,
				WorkerParse:            4,
				WorkerSearch:           2,
				WorkerRSS:              2,
				WorkerIndexer:          4,
				FailedIndexerBlockTime: 5,
			},
			CacheSettings: CacheSettings{
				UseMediaCache:   true,
				UseFileCache:    true,
				UseHistoryCache: true,
				CacheDuration:   12,
				CacheAutoExtend: true,
			},
			DatabaseSettings: DatabaseSettings{MaxDatabaseBackups: 5},
			MetadataSources: MetadataSources{
				CertificationCountry:               "US",
				MovieMetaSourceImdb:                true,
				MovieMetaSourceTmdb:                true,
				MovieMetaSourceOmdb:                true,
				MovieMetaSourceTrakt:               true,
				MovieAlternateTitleMetaSourceImdb:  true,
				MovieAlternateTitleMetaSourceTmdb:  true,
				MovieAlternateTitleMetaSourceTrakt: true,
				SerieAlternateTitleMetaSourceImdb:  true,
				SerieAlternateTitleMetaSourceTrakt: true,
				MovieMetaSourcePriority:            []string{"imdb", "tmdb", "omdb", "trakt"},
				SerieMetaSourceTmdb:                true,
				SerieMetaSourceTrakt:               true,
			},
			ProviderLimits: ProviderLimits{
				TraktLimiterSeconds: 1,
				TraktLimiterCalls:   1,
				TvdbLimiterSeconds:  1,
				TvdbLimiterCalls:    1,
				TmdbLimiterSeconds:  1,
				TmdbLimiterCalls:    1,
				OmdbLimiterSeconds:  1,
				OmdbLimiterCalls:    1,
			},
			LibrarySettings: LibrarySettings{CoverCacheDir: "./cache/covers"},
			FileHandling: FileHandling{
				StorageLowSpacePercent:      10,
				StorageCriticalSpacePercent: 5,
			},
		},
		Imdbindexer: ImdbConfig{
			Indexedtypes:     []string{"movie", "tvMovie"},
			Indexedlanguages: []string{"US", "GB", "\\N"},
			Indexfull:        true,
		},
		Media: MediaConfig{
			Movies:     []MediaTypeConfig{movies},
			Series:     []MediaTypeConfig{series},
			Music:      []MediaTypeConfig{music},
			Books:      []MediaTypeConfig{books},
			AudioBooks: []MediaTypeConfig{audiobooks},
			Comics:     []MediaTypeConfig{comics},
			Pictures:   []MediaTypeConfig{pictures},
			Games:      []MediaTypeConfig{games},
		},
		Downloader: []DownloaderConfig{
			{
				Name:     "sabnzbd",
				DlType:   "sabnzbd",
				Hostname: "localhost",
				Port:     8080,
				Password: "sabnzbd-api-key",
				Priority: 0,
				Enabled:  true,
			},
			{
				Name:     "nzbget",
				DlType:   "nzbget",
				Hostname: "localhost",
				Port:     6789,
				Username: "nzbget",
				Password: "tegbzn6789",
				Enabled:  true,
			},
			{
				Name:     "qbittorrent",
				DlType:   "qbittorrent",
				Hostname: "localhost",
				Port:     8081,
				Username: "admin",
				Password: "adminadmin",
				Enabled:  true,
			},
			{
				Name:     "transmission",
				DlType:   "transmission",
				Hostname: "localhost",
				Port:     9091,
				Enabled:  true,
			},
			{
				Name:            "deluge",
				DlType:          "deluge",
				Hostname:        "localhost",
				Port:            58846,
				Username:        "localclient",
				Password:        "deluge",
				DelugeDlTo:      "/downloads/incomplete",
				DelugeMoveAfter: true,
				DelugeMoveTo:    "/downloads/complete",
				Enabled:         true,
			},
			{Name: "drone", DlType: "drone", Enabled: true},
		},
		Lists: []ListsConfig{
			{ListBaseSettings: ListBaseSettings{
				Name:         "imdb watchlist",
				ListType:     "imdbcsv",
				Enabled:      true,
				IMDBCSVFile:  "./config/watchlist.csv",
				MinVotes:     1000,
				MinRating:    5,
				Excludegenre: []string{"Horror"},
			}},
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "trakt list",
					ListType: "traktpublicmovielist",
					Enabled:  true,
				},
				ListTraktSettings: ListTraktSettings{
					TraktUsername: "username",
					TraktListName: "watchlist",
					TraktListType: "movie",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "trakt popular movies",
					ListType: "traktmoviepopular",
					Enabled:  true,
					Limit:    "20",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "trakt trending series",
					ListType: "traktseriestrending",
					Enabled:  true,
					Limit:    "20",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "tmdb hallmark",
					ListType: "tmdbmoviediscover",
					Enabled:  true,
				},
				ListTmdbSettings: ListTmdbSettings{
					TmdbDiscover: []string{
						"sort_by=primary_release_date.desc&with_companies=97346|140422&with_genres=10749|10751",
					},
					TmdbPages: 5,
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "newznab rss",
					ListType: "newznabrss",
					Enabled:  true,
					URL:      "https://indexer.example/rss?t=2000&dl=1&r=apikey",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:             "series config",
					ListType:         "seriesconfig",
					Enabled:          true,
					ManualConfigFile: "./config/series.toml",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:             "music config",
					ListType:         "musicconfig",
					Enabled:          true,
					ManualConfigFile: "./config/music.toml",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:             "book config",
					ListType:         "bookconfig",
					Enabled:          true,
					ManualConfigFile: "./config/books.toml",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:             "audiobook config",
					ListType:         "audiobookconfig",
					Enabled:          true,
					ManualConfigFile: "./config/audiobooks.toml",
				},
			},
			{
				ListBaseSettings: ListBaseSettings{
					Name:             "comic config",
					ListType:         "comicconfig",
					Enabled:          true,
					ManualConfigFile: "./config/comics.toml",
				},
			},
		},
		Indexers: []IndexersConfig{
			{
				Name:              "nzbgeek",
				IndexerType:       "newznab",
				URL:               "https://api.nzbgeek.info",
				Apikey:            "indexer-api-key",
				Enabled:           true,
				Rssenabled:        true,
				MaxEntries:        100,
				RssEntriesloop:    2,
				Limitercalls:      5,
				Limiterseconds:    20,
				LimitercallsDaily: 5000,
				MaxAge:            3000,
				TimeoutSeconds:    30,
			},
			{
				Name:           "jackett",
				IndexerType:    "torznab",
				URL:            "http://localhost:9117/api/v2.0/indexers/all/results/torznab",
				Apikey:         "jackett-api-key",
				Enabled:        true,
				Rssenabled:     true,
				MaxEntries:     100,
				RssEntriesloop: 1,
				Limitercalls:   1,
				Limiterseconds: 5,
				TimeoutSeconds: 60,
			},
		},
		Paths: []PathsConfig{
			moviePath,
			path("en movies import", "/downloads/complete/movies"),
			path("en series", "/media/series"),
			path("en series import", "/downloads/complete/series"),
			plain("music", "/media/music", audio),
			plain("music import", "/downloads/complete/music", audio),
			plain("books", "/media/books", book),
			plain("books import", "/downloads/complete/books", book),
			plain("audiobooks", "/media/audiobooks", audio),
			plain("audiobooks import", "/downloads/complete/audiobooks", audio),
			plain("comics", "/media/comics", comic),
			plain("photos", "/media/photos", func(p *PathsConfig) {
				p.AllowedOtherExtensions = []string{
					".jpg",
					".jpeg",
					".png",
					".heic",
					".mp4",
					".mov",
				}
			}),
			plain(
				"games",
				"/media/games",
				func(p *PathsConfig) { p.AllowedOtherExtensions = []string{".zip", ".7z", ".nes", ".sfc", ".gba"} },
			),
			plain(
				"games import",
				"/downloads/complete/games",
				func(p *PathsConfig) { p.AllowedOtherExtensions = []string{".zip", ".7z"} },
			),
		},
		Notification: []NotificationConfig{
			{
				Name:             "Pushover",
				NotificationType: "pushover",
				Apikey:           "pushover-app-token",
				Recipient:        "pushover-user-key",
			},
			{
				Name:             "Mail",
				NotificationType: "sendmail",
				SMTPServer:       "smtp.example.com",
				SMTPPort:         "587",
				SMTPFromEmail:    "downloader@example.com",
				SMTPToEmail:      "me@example.com",
				SMTPUsername:     "downloader@example.com",
				SMTPPassword:     "smtp-password",
			},
			{Name: "Phone", NotificationType: "ntfy", ServerURL: "https://ntfy.sh/my-downloads"},
			{Name: "Log", NotificationType: "csv", Outputto: "./logs/downloads.csv"},
		},
		Regex: []RegexConfig{{
			Name:     "en",
			Required: []string{},
			Rejected: []string{`(?i)\b(cam|ts|telesync|hdcam)\b`, `(?i)\bgerman\b`},
		}},
		Quality: []QualityConfig{
			{
				Name:                           "HD",
				WantedResolution:               []string{"720p", "1080p"},
				WantedQuality:                  []string{"hdtv", "webdl", "webrip", "bluray"},
				WantedAudio:                    []string{},
				WantedCodec:                    []string{},
				CutoffResolution:               "1080p",
				CutoffQuality:                  "bluray",
				SearchForTitleIfEmpty:          true,
				BackupSearchForTitle:           true,
				SearchForAlternateTitleIfEmpty: true,
				CheckTitle:                     true,
				CheckYear1:                     true,
				UseForPriorityResolution:       true,
				UseForPriorityQuality:          true,
				UseForPriorityMinDifference:    20,
				QualityReorder: []QualityReorderConfig{
					{Name: "1080p", ReorderType: "resolution", Newpriority: 400},
					{Name: "webdl", ReorderType: "quality", Newpriority: 60},
				},
				Indexer: []QualityIndexerConfig{
					{
						TemplateIndexer:    "nzbgeek",
						TemplateDownloader: "sabnzbd",
						TemplateRegex:      "en",
						TemplatePathNzb:    "en movies import",
						CategoryDownloader: "movies",
						CategoriesIndexer:  "2030,2040,2045",
					},
					{
						TemplateIndexer:    "jackett",
						TemplateDownloader: "qbittorrent",
						TemplateRegex:      "en",
						TemplatePathNzb:    "en movies import",
						CategoryDownloader: "movies",
						CategoriesIndexer:  "2000",
					},
				},
			},
			{
				Name:                      "Music",
				WantedAudioFormats:        []string{"flac", "mp3"},
				UseForPriorityAudioFormat: true,
				MinAudioBitrate:           256,
				PreferLossless:            true,
				Indexer: []QualityIndexerConfig{
					{
						TemplateIndexer:    "nzbgeek",
						TemplateDownloader: "sabnzbd",
						TemplateRegex:      "en",
						TemplatePathNzb:    "music import",
						CategoryDownloader: "music",
						CategoriesIndexer:  "3010,3040",
					},
				},
			},
			{
				Name: "Books",
				Indexer: []QualityIndexerConfig{
					{
						TemplateIndexer:    "nzbgeek",
						TemplateDownloader: "sabnzbd",
						TemplateRegex:      "en",
						TemplatePathNzb:    "books import",
						CategoryDownloader: "books",
						CategoriesIndexer:  "7020,3030",
					},
				},
			},
		},
		Export: []ExportConfig{
			{
				Name:           "Favorites to Trakt",
				Enabled:        true,
				MediaType:      "movie",
				Source:         "playlist",
				SourcePlaylist: "admin/Favorites",
				Target:         "list",
				TargetList:     "trakt list",
				Mode:           "add",
				Interval:       "1d",
			},
		},
		Sites: []SiteConfig{
			{
				Name:              "YouTube",
				SearchURL:         "ytsearch20:{query}",
				MediaType:         "movie",
				MediaGroup:        "EN",
				MaxResolution:     1080,
				VideoCodec:        "h264",
				Container:         "mp4",
				AudioTracks:       "language",
				AudioLanguages:    []string{"en"},
				Subtitles:         "languages",
				SubtitleLanguages: []string{"en", "de"},
			},
			{
				Name:        "Deezer songs",
				Metadata:    "deezer",
				AudioSearch: "ytsearch1:{artist} - {title} audio",
				MediaType:   "music",
				MediaGroup:  "Music",
				AudioFormat: "m4a",
			},
		},
		Conversion: []ConversionTemplateConfig{
			{
				Name:      "h264_1080p",
				Kind:      "video",
				Codec:     "h264",
				MaxHeight: 1080,
				Args:      "-c:v libx264 -preset slow -crf 18 -pix_fmt yuv420p",
			},
		},
		Backup: []BackupTargetConfig{
			{
				Name:          "Cloud",
				Enabled:       true,
				Remote:        "gdrive:media",
				MediaGroups:   []string{"movie_EN"},
				CopyAfterDays: 7,
				BwLimit:       "10M",
			},
		},
		Scheduler: []SchedulerConfig{{
			Name:                           "Default",
			IntervalImdb:                   "3d",
			IntervalFeeds:                  "2h",
			IntervalFeedsRefreshSeries:     "1d",
			IntervalFeedsRefreshMovies:     "1d",
			IntervalFeedsRefreshSeriesFull: "7d",
			IntervalFeedsRefreshMoviesFull: "10d",
			IntervalIndexerMissing:         "30m",
			IntervalIndexerUpgrade:         "45m",
			IntervalIndexerMissingFull:     "14d",
			IntervalIndexerUpgradeFull:     "30d",
			IntervalIndexerMissingTitle:    "90m",
			IntervalIndexerRss:             "15m",
			IntervalIndexerRssSeasons:      "1d",
			IntervalScanData:               "1h",
			IntervalScanDataMissing:        "3d",
			IntervalScanDataFlags:          "14d",
			IntervalScanDataimport:         "15m",
			IntervalDatabaseBackup:         "3d",
			IntervalDatabaseCheck:          "1d",
		}},
	}
}

// compactRepeatedTables keeps the comments of the first table of each kind
// and writes later ones ([[lists]], [[paths]], ...) without comments or
// empty settings, so the example shows every setting once and stays short.
func compactRepeatedTables(cnt []byte) []byte {
	var (
		out   bytes.Buffer
		block []string
		head  string
	)

	seen := map[string]bool{}
	flush := func() {
		text := []byte(logger.JoinStringsSep(block, ""))
		if seen[head] {
			text = append(bytes.TrimRight(compactConfig(text, true, true), "\n"), '\n', '\n')
		}

		seen[head] = true

		out.Write(text)
	}

	lines := strings.SplitAfter(string(cnt), "\n")
	for lineIndex := range lines {
		line := lines[lineIndex]
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[") {
			block = append(block, line)

			continue
		}

		// The comment lines right above a header describe its table.
		start := len(block)
		for start > 0 && strings.HasPrefix(strings.TrimSpace(block[start-1]), "#") {
			start--
		}

		next := append([]string{}, block[start:]...)
		block = block[:start]

		flush()

		block = append(next, line)
		head = mediaGroupKind.ReplaceAllString(trimmed, "[[media.*")
	}

	flush()

	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

// mediaGroupKind matches the media type of a media group table header:
// every group is a MediaTypeConfig, so only the first shows its comments.
var mediaGroupKind = regexp.MustCompile(`^\[\[media\.\w+`)

// TestExampleConfig keeps config/config.example.toml in step with the
// config types: it must be exactly what exampleConfig encodes to, and load
// without configuration issues. GMD_WRITE_EXAMPLES=1 rewrites the file.
func TestExampleConfig(t *testing.T) {
	cfg := exampleConfig()

	snap, err := buildConfigSnapshot(cfg)
	if err != nil {
		t.Fatalf("example config does not build: %v", err)
	}

	items := snap.issues
	for itemIndex := range items {
		issue := items[itemIndex]
		t.Errorf("example config issue %s: %s", issue.key, issue.msg)
	}

	cnt, err := marshalConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	want := append([]byte(exampleConfigHeader), compactRepeatedTables(cnt)...)
	file := filepath.Join("..", "..", "..", "config", "config.example.toml")

	if os.Getenv("GMD_WRITE_EXAMPLES") != "" {
		if err := os.WriteFile(file, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("no repository config folder")
	}

	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf(
			"%s is out of date: run GMD_WRITE_EXAMPLES=1 go test ./config -run TestExampleConfig",
			file,
		)
	}

	var decoded MainConfig
	if err := toml.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("example does not decode: %v", err)
	}
}

func TestLoadCfgDBCreatesRandomKey(t *testing.T) {
	oldFile, oldSnap, oldCreated := Configfile, getCurrentConfig(), Created
	Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() {
		Configfile, Created = oldFile, oldCreated
		if oldSnap != nil {
			configSnapshot.Store(oldSnap)
		}
	})

	Created = false
	if err := LoadCfgDB(false); err != nil {
		t.Fatal(err)
	}

	key := GetSettingsGeneral().WebAPIKey
	if !Created || len(key) != 20 || strings.Trim(key, webKeyChars) != "" {
		t.Fatalf("created %v, key %q", Created, key)
	}

	if cnt, err := os.ReadFile(Configfile); err != nil || !strings.Contains(string(cnt), key) {
		t.Fatalf("key not written: %v", err)
	}

	ClearCfg("")
	if again := GetSettingsGeneral().WebAPIKey; again == key || len(again) != 20 {
		t.Errorf("second key %q", again)
	}

	ClearCfg("kept")
	if got := GetSettingsGeneral().WebAPIKey; got != "kept" {
		t.Errorf("kept key = %q", got)
	}
}
