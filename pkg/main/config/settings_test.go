package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/pelletier/go-toml/v2"
)

func TestReloadAppliesSchedulerChanges(t *testing.T) {
	cfg := testMainConfig()
	file := useTempConfig(t, cfg)

	cfg.Scheduler = []SchedulerConfig{{Name: "Default", IntervalImdb: "5d"}, {Name: "New"}}

	cnt, _ := toml.Marshal(cfg)
	if err := os.WriteFile(file, cnt, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Loadallsettings(true); err != nil {
		t.Fatal(err)
	}

	if s := GetSettingsScheduler("Default"); s == nil || s.IntervalImdb != "5d" {
		t.Errorf("scheduler edit not applied on reload: %+v", s)
	}

	if GetSettingsScheduler("Other") != nil || GetSettingsScheduler("New") == nil {
		t.Error("scheduler add/delete not applied on reload")
	}

	if GetSettingsMedia("movie_M").CfgScheduler == nil {
		t.Error("media scheduler pointer nil after reload")
	}
}

func TestGetMusicMetaSourcePriority(t *testing.T) {
	useSnapshot(t, &ConfigSnapshot{General: &GeneralConfig{}})

	// Without API keys the key-bound providers are dropped from the defaults.
	want := []string{"musicbrainz", "discogs", "deezer", "theaudiodb", "itunes"}
	if got := GetMusicMetaSourcePriority(); !slices.Equal(got, want) {
		t.Errorf("defaults = %v, want %v", got, want)
	}

	useSnapshot(
		t,
		&ConfigSnapshot{
			General: &GeneralConfig{
				MetadataSources: MetadataSources{
					MusicMetaSourcePriority: []string{"lastfm", "discogs", "acoustid"},
				},
				ProviderKeys: ProviderKeys{LastFMAPIKey: "key"},
			},
		},
	)

	if got := GetMusicMetaSourcePriority(); !slices.Equal(got, []string{"lastfm", "discogs"}) {
		t.Errorf("configured = %v", got)
	}
}

func TestAudiobookMetaSources(t *testing.T) {
	tcs := []struct {
		list, want []string
		audnex     bool
	}{
		{nil, []string{"audible", "audnex", "openlibrary"}, true},
		{
			[]string{" OpenLibrary", "audible", "openlibrary"},
			[]string{"openlibrary", "audible"},
			false,
		},
		{[]string{"audible"}, []string{"audible"}, false},
		{[]string{"goodreads"}, []string{"audible", "audnex", "openlibrary"}, true},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		useSnapshot(t, &ConfigSnapshot{General: &GeneralConfig{
			MetadataSources: MetadataSources{AudiobookMetaSourcePriority: tc.list},
		}})

		if got := AudiobookMetaSources(); !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.list, got, tc.want)
		}

		if got := AudiobookMetaSourceOn("audnex"); got != tc.audnex {
			t.Errorf("%v: audnex on = %v", tc.list, got)
		}
	}
}

func TestGetMusicSourcePenalty(t *testing.T) {
	useSnapshot(
		t,
		&ConfigSnapshot{
			General: &GeneralConfig{
				MetadataSources: MetadataSources{
					MusicMetaSourcePenalties: map[string]float64{"deezer": 0.05},
				},
			},
		},
	)

	if got := GetMusicSourcePenalty("deezer"); got != 0.05 {
		t.Errorf("deezer = %v", got)
	}

	if got := GetMusicSourcePenalty("discogs"); got != 0 {
		t.Errorf("unconfigured = %v", got)
	}

	if got := GetMusicSourcePenalty(""); got != 0 {
		t.Errorf("empty source = %v", got)
	}
}

func TestSettingsRangesAndLists(t *testing.T) {
	useSnapshot(t, &ConfigSnapshot{
		General: &GeneralConfig{},
		Media: map[string]*MediaTypeConfig{
			"movie_EN": {Lists: []MediaListsConfig{{Name: "imdb"}, {Name: "trakt"}}},
			"movie_DE": {Lists: []MediaListsConfig{{Name: "imdb"}}},
			"nil":      nil,
		},
		List: map[string]*ListsConfig{
			"Rock": {ListBaseSettings: ListBaseSettings{Name: "Rock"}},
		},
		Quality: map[string]*QualityConfig{"SD": {}, "HD": {}},
	})

	all := GetSettingsMediaListAll()
	slices.Sort(all)

	if !slices.Equal(all, []string{"imdb", "trakt"}) {
		t.Errorf("GetSettingsMediaListAll = %v", all)
	}

	var lists []string

	RangeSettingsMediaLists("movie_EN", func(l *MediaListsConfig) { lists = append(lists, l.Name) })
	RangeSettingsMediaLists(
		"does-not-exist",
		func(*MediaListsConfig) { t.Error("called for a missing media key") },
	)

	if !slices.Equal(lists, []string{"imdb", "trakt"}) {
		t.Errorf("RangeSettingsMediaLists = %v", lists)
	}

	var media int

	RangeSettingsMedia(func(string, *MediaTypeConfig) error { media++; return nil })

	if media != 2 {
		t.Errorf("RangeSettingsMedia visited %d, want 2 (nil entries skipped)", media)
	}

	var stops int

	RangeSettingsMediaBreak(func(string, *MediaTypeConfig) bool { stops++; return true })

	if stops != 1 {
		t.Errorf("RangeSettingsMediaBreak visited %d after break", stops)
	}

	var quals int

	RangeSettingsQuality(func(string, *QualityConfig) { quals++ })

	if quals != 2 {
		t.Errorf("RangeSettingsQuality visited %d", quals)
	}

	if !TestSettingsList("Rock") || TestSettingsList("Pop") {
		t.Error("TestSettingsList gave a wrong answer")
	}

	if got := (&IndexersConfig{Name: "rock"}).Getlistbyindexer(); got == nil || got.Name != "Rock" {
		t.Errorf("Getlistbyindexer = %+v", got)
	}

	if got := (&IndexersConfig{Name: "jazz"}).Getlistbyindexer(); got != nil {
		t.Errorf("Getlistbyindexer(missing) = %+v", got)
	}
}

func TestFfprobeExecutable(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "ffprobe-7")

	if err := os.WriteFile(prog, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	name := "ffprobe"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	for setting, want := range map[string]string{"": name, dir: filepath.Join(dir, name), prog: prog} {
		useSnapshot(
			t,
			&ConfigSnapshot{
				General: &GeneralConfig{ExternalTools: ExternalTools{FfprobePath: setting}},
			},
		)

		if got := FfprobeExecutable(); got != want {
			t.Errorf("%q: got %q, want %q", setting, got, want)
		}
	}
}

func TestWantsSystem(t *testing.T) {
	q := &QualityConfig{WantedSystem: []string{"snes", "DOS"}}

	if !q.WantsSystem("dos") || !q.WantsSystem("SNES") || q.WantsSystem("psx") {
		t.Error("wanted_system not applied")
	}

	if !(&QualityConfig{}).WantsSystem("psx") {
		t.Error("an empty wanted_system must accept every system")
	}

	if (*QualityConfig)(nil).WantsSystem("snes") {
		t.Error("no quality profile accepts nothing")
	}
}

// TestTemplateUses: every resolved reference is found from the template's
// side, by its name in any case; dangling ones and unused templates have none.
func TestTemplateUses(t *testing.T) {
	cfg := testMainConfig()
	cfg.General.UserMailNotification = "N1"
	cfg.Export = []ExportConfig{{Name: "out", SourceList: "listA"}}
	cfg.Media.Movies[0].Notification = []MediaNotificationConfig{{}, {MapNotification: "n1"}}
	useTempConfig(t, cfg)

	// The page links to the setting by these positions.
	if us := TemplateUses(
		"notification",
		"n1",
	); len(us) == 0 || us[0].Index != 0 ||
		us[0].Row != 1 {
		t.Errorf("notification row: %+v", us)
	}

	str := func(us []TemplateUse) string {
		var out []string
		for usIndex := range us {
			u := us[usIndex]
			out = append(out, u.String()+"."+u.Field)
		}

		return logger.JoinStringsSep(out, " ")
	}

	for kind, want := range map[string]string{
		"downloader/dl1":  "quality_HD indexer idx.template_downloader",
		"downloader/dl2":  "",
		"indexer/IDX":     "quality_HD indexer idx.template_indexer",
		"path/alpha":      "movie_M.data serie_S.data book_B.data audiobook_A.data music_Mu.data",
		"list/listA":      "movie_M list M-list.template_list serie_S list S-list.template_list book_B list B-list.template_list audiobook_A list A-list.template_list music_Mu list Mu-list.template_list export 'out'.source_list",
		"notification/n1": "movie_M.notification general.user_mail_notification",
		"scheduler/Other": "",
		"quality/missing": "",
	} {
		k, n, _ := strings.Cut(kind, "/")
		if got := str(TemplateUses(k, n)); got != want {
			t.Errorf("%s:\n got  %s\n want %s", kind, got, want)
		}
	}
}

// TestPathOf: the deepest folder of the group (data or data_import) that
// holds the file gives its modes; unset or malformed modes are 0.
func TestPathOf(t *testing.T) {
	lib := &PathsConfig{Path: "/media/pics", SetChmod: "0640", SetChmodFolder: "750"}
	inner := &PathsConfig{Path: "/media/pics/inbox", SetChmod: "06400"}
	up := &PathsConfig{Path: "/media/uploads"}
	g := &MediaTypeConfig{
		Data:       []MediaDataConfig{{CfgPath: lib}},
		DataImport: []MediaDataImportConfig{{CfgPath: inner}, {CfgPath: up}},
	}

	for file, want := range map[string]*PathsConfig{
		"/media/pics/2024/a.jpg":   lib,
		"/media/pics/inbox/b.jpg":  inner,
		"/media/uploads/bea/c.jpg": up,
		"/media/picsX/d.jpg":       nil,
		"/other/e.jpg":             nil,
	} {
		if got := g.PathOf(file); got != want {
			t.Errorf("%s: got %+v, want %+v", file, got, want)
		}
	}

	if f, d := lib.Modes(); f != 0o640 || d != 0o750 {
		t.Errorf("modes %v %v", f, d)
	}
	if f, d := inner.Modes(); f != 0 || d != 0 {
		t.Errorf("malformed modes %v %v", f, d)
	}
	if f, d := (*PathsConfig)(nil).Modes(); f != 0 || d != 0 {
		t.Errorf("nil modes %v %v", f, d)
	}
}
