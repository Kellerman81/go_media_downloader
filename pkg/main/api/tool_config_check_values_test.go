package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestConfigCheckValues: each kind of broken setting is reported once,
// and a complete setup gives nothing.
func TestConfigCheckValues(t *testing.T) {
	group := config.MediaTypeConfig{
		Name:              "BAD",
		TemplateQuality:   "Q2",
		TemplateScheduler: "Default",
		Naming:            "{{.Dbmovie.Title",
		Data:              []config.MediaDataConfig{{TemplatePath: "beta"}},
		Lists: []config.MediaListsConfig{
			{Name: "BAD List", TemplateList: "listA", TemplateQuality: "Q2", Enabled: true},
		},
		Notification: []config.MediaNotificationConfig{
			{Event: "added_data", Title: "ok {{.Title}}", Message: "{{range .Replaced}}"},
		},
	}

	cfg := config.MainConfig{
		Media: config.MediaConfig{Movies: []config.MediaTypeConfig{group}},
		Regex: []config.RegexConfig{
			{Name: "r", Required: []string{"(unclosed"}, Rejected: []string{`\bcam\b`}},
		},
		Scheduler: []config.SchedulerConfig{
			{
				Name:             "S",
				IntervalFeeds:    "2x",
				CronIndexerRss:   "61 * * * *",
				IntervalScanData: "1d12h",
				CronImdb:         "0 4 * * *",
			},
		},
		Indexers: []config.IndexersConfig{
			{
				Name:        "noscheme",
				IndexerType: "newznab",
				Enabled:     true,
				URL:         "indexer.example",
				Apikey:      "k",
			},
			{
				Name:              "slow",
				IndexerType:       "newznab",
				Enabled:           true,
				URL:               "https://x",
				Apikey:            "k",
				LimitercallsDaily: 10,
				TimeoutSeconds:    5,
			},
			{Name: "fine", IndexerType: "newznab", Enabled: true, URL: "https://y", Apikey: "k"},
		},
		Downloader: []config.DownloaderConfig{
			{Name: "sab", DlType: "sabnzbd", Hostname: "h", Enabled: true},
			{
				Name:            "del",
				DlType:          "deluge",
				Hostname:        "h",
				Password:        "p",
				DelugeMoveAfter: true,
				Enabled:         true,
			},
			{Name: "nzb", DlType: "nzbget", Hostname: "h", Enabled: true},
			{Name: "drone", DlType: "drone", Enabled: true},
		},
		Notification: []config.NotificationConfig{
			{Name: "push", NotificationType: "pushover"},
			{Name: "file", NotificationType: "csv"},
			{Name: "ok", NotificationType: "pushover", Apikey: "a", Recipient: "r"},
		},
		Quality: []config.QualityConfig{
			{
				Name:             "Q2",
				WantedResolution: []string{"720p"},
				WantedQuality:    []string{"bluray"},
				CutoffResolution: "1080p",
				CutoffQuality:    "bluray",
			},
		},
		Paths: []config.PathsConfig{
			{Name: "beta", Path: "/tmp", Usepresort: true, SetChmod: "abc", SetChmodFolder: "0775"},
		},
	}
	cfg.General.MovieMetaSourceTmdb = true
	cfg.General.PlexServerURL = "http://plex"

	useTestConfig(t, cfg)

	var all []configFinding
	fnList := []func() []configFinding{
		checkTemplates, checkRegexes, checkSchedulers, checkProviderKeys, checkIndexerSettings,
		checkDownloaderSettings, checkNotificationSettings, checkQualitySettings, checkPathSettings,
	}
	for fnIndex := range fnList {
		all = append(all, fnList[fnIndex]()...)
	}

	text := make([]string, len(all))
	for allIndex := range all {
		f := &all[allIndex]

		text[allIndex] = f.Area + "|" + f.Subject + "|" + f.Message
	}

	joined := logger.JoinStringsSep(text, "\n")

	wants := []string{
		"Templates|movie_BAD naming|",
		"Templates|movie_BAD notification added_data message|",
		"Regex|r (required)|(unclosed",
		"Scheduler|S interval_feeds|2x",
		"Scheduler|S cron_indexer_rss|61",
		"Services|TMDb|movie_meta_source_tmdb is on but themoviedb_apikey is empty",
		"Services|Plex|Only one",
		"Indexers|noscheme|indexer.example: the url must start",
		"Indexers|slow|limiter_calls_daily is 10",
		"Indexers|slow|timeout_seconds is 5",
		"Download clients|sab|No password: for sabnzbd it holds the API key",
		"Download clients|del|deluge_move_after",
		"Notifications|push (pushover)|Not sent: apikey: empty",
		"Notifications|file (csv)|Not sent: output_to: empty",
		"Qualities|Q2|cutoff_resolution 1080p isn't in wanted_resolution",
		"Qualities|Q2|No indexer",
		"Qualities|Q2|Every use_for_priority_* is off",
		"Paths|beta|use_presort",
		`Paths|beta|set_chmod "abc"`,
		"Paths|beta|allowed_video_extensions is empty",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}

	unwanteds := []string{
		"cam",
		"interval_scan_data",
		"Services|OMDb",
		"Services|Trakt",
		"cron_imdb",
		"Indexers|fine",
		"Notifications|ok",
		"nzb|",
		"drone",
		"set_chmod_folder",
		"title template",
	}
	for unwantedIndex := range unwanteds {
		unwanted := unwanteds[unwantedIndex]
		if strings.Contains(joined, unwanted) {
			t.Errorf("reported %q:\n%s", unwanted, joined)
		}
	}
}

// TestConfigCheckValuesOK: a correct configuration shows one OK row per
// area of the setting checks, saying what was checked.
func TestConfigCheckValuesOK(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			MetadataSources: config.MetadataSources{MovieMetaSourceImdb: true},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Regex: []config.RegexConfig{
			{Name: "r", Required: []string{`\b1080p\b`}, Rejected: []string{`\bcam\b`}},
		},
	})

	areas, other := map[string]string{}, map[string]bool{}

	items := checkSettingValues()
	for itemIndex := range items {
		f := items[itemIndex]
		if f.Level == checkOK {
			areas[f.Area] = f.Message
		} else {
			other[f.Area] = true
		}
	}

	// The test path has no allowed_video_extensions: a warning, no OK row.
	if areas["Paths"] != "" || !other["Paths"] {
		t.Errorf("paths: ok %q, warned %v", areas["Paths"], other["Paths"])
	}

	values := []string{
		"Templates",
		"Regex",
		"Scheduler",
		"Services",
		"Indexers",
		"Download clients",
		"Notifications",
	}
	for valueIndex := range values {
		area := values[valueIndex]
		if areas[area] == "" {
			t.Errorf("no OK row for %s: %v", area, areas)
		}
	}

	if !strings.Contains(areas["Regex"], "2 expressions of 1 [[regex]] entries compile") {
		t.Errorf("regex row: %q", areas["Regex"])
	}
}

// TestConfigCheckMovieSourcesOff: movies whose source lists only name
// switched-off sources get a warning per list.
func TestConfigCheckMovieSourcesOff(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	var got []string

	items := checkSettingValues()
	for itemIndex := range items {
		f := items[itemIndex]
		if f.Area == "Services" && f.Level == checkWarning {
			got = append(got, f.Subject)
		}
	}

	wants := []string{
		"movie_meta_source_priority",
		"movie_rss_meta_source_priority",
		"movie_parse_meta_source_priority",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !slices.Contains(got, want) {
			t.Errorf("no warning for %s: %v", want, got)
		}
	}
}

// TestConfigCheckLastfmList: a Last.fm list without lastfm_apikey fails on
// every run and is an error; with the key, or disabled, it is none.
func TestConfigCheckLastfmList(t *testing.T) {
	found := func(key string, enabled bool) bool {
		useTestConfig(t, config.MainConfig{
			General: config.GeneralConfig{ProviderKeys: config.ProviderKeys{LastFMAPIKey: key}},
			Lists: []config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{
				Name: "top", ListType: "lastfmtopartists", Enabled: true,
			}}},
			Media: config.MediaConfig{Music: []config.MediaTypeConfig{{
				Name:  "Music",
				Lists: []config.MediaListsConfig{{Name: "Top", TemplateList: "top", Enabled: enabled}},
			}}},
		})

		return slices.ContainsFunc(checkProviderKeys(), func(f configFinding) bool {
			return f.Level == checkError && f.Subject == "Top"
		})
	}

	if !found("", true) {
		t.Error("no error for a Last.fm list without the key")
	}

	if found("k", true) || found("", false) {
		t.Error("an error although the key is set or the list is off")
	}
}
