package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestValidateImdbConfigTitleTypes(t *testing.T) {
	ok := &config.ImdbConfig{
		ImdbIDSize:   1,
		Indexedtypes: []string{"movie", "tvMiniSeries", "tvSpecial"},
	}
	if err := validateImdbConfig(ok); err != nil {
		t.Errorf("valid IMDb types rejected: %v", err)
	}

	err := validateImdbConfig(
		&config.ImdbConfig{ImdbIDSize: 1, Indexedtypes: []string{"movie", "tvmovie"}},
	)
	if err == nil || !strings.Contains(err.Error(), `IMDb's type is "tvMovie"`) {
		t.Errorf("wrongly cased type: %v", err)
	}

	if err := validateImdbConfig(
		&config.ImdbConfig{ImdbIDSize: 1, Indexedtypes: []string{"cartoon"}},
	); err == nil {
		t.Error("unknown type accepted")
	}
}

// TestValidateGeneralConfigLogFileSize: 0 is the documented default (10 MB)
// and must not block saving the general settings; a negative size does.
func TestValidateGeneralConfigLogFileSize(t *testing.T) {
	g := config.GeneralConfig{
		ServerSettings:  config.ServerSettings{TimeFormat: "rfc3339", WebPort: "9090"},
		LoggingSettings: config.LoggingSettings{LogLevel: "info"},
	}
	if err := validateGeneralConfig(&g); err != nil {
		t.Errorf("log_file_size 0: %v", err)
	}

	// An empty time format is the default too (a new install's config).
	if err := validateGeneralConfig(
		&config.GeneralConfig{
			LoggingSettings: config.LoggingSettings{LogLevel: "info"},
			ServerSettings:  config.ServerSettings{WebPort: "9090"},
		},
	); err != nil {
		t.Errorf("empty time_format: %v", err)
	}

	if err := validateGeneralConfig(
		&config.GeneralConfig{
			ServerSettings:  config.ServerSettings{TimeFormat: "unix", WebPort: "9090"},
			LoggingSettings: config.LoggingSettings{LogLevel: "info"},
		},
	); err == nil {
		t.Error("unknown time_format accepted")
	}

	g.LogFileSize = -1
	if err := validateGeneralConfig(&g); err == nil {
		t.Error("negative log_file_size accepted")
	}
}

// TestValidatePlayerConfig: the transcoder settings take their ranges and
// choices only.
func TestValidatePlayerConfig(t *testing.T) {
	ok := config.GeneralConfig{
		LibrarySettings: config.LibrarySettings{
			PlayerX264Preset:       "slow",
			PlayerCRF:              23,
			PlayerToneMapAlgorithm: "hable",
			PlayerDeinterlace:      "off",
			PlayerDownmixBoost:     2,
		},
		WatchedSyncSettings: config.WatchedSyncSettings{
			WatchedSyncPlexDirection:     "both",
			WatchedSyncJellyfinDirection: "import",
			WatchedSyncTraktDirection:    "export",
		},
	}
	if err := validatePlayerConfig(&ok); err != nil {
		t.Errorf("valid settings: %v", err)
	}

	lib := func(l config.LibrarySettings) config.GeneralConfig { return config.GeneralConfig{LibrarySettings: l} }
	sync := func(s config.WatchedSyncSettings) config.GeneralConfig {
		return config.GeneralConfig{WatchedSyncSettings: s}
	}

	bads := []config.GeneralConfig{
		lib(config.LibrarySettings{PlayerCRF: 52}),
		lib(config.LibrarySettings{PlayerThreads: -1}),
		lib(
			config.LibrarySettings{PlayerThrottleSeconds: -5},
		),
		lib(config.LibrarySettings{PlayerDownmixBoost: 11}),
		lib(
			config.LibrarySettings{PlayerX264Preset: "placebo"},
		),
		lib(config.LibrarySettings{PlayerToneMapAlgorithm: "bt2390"}),
		lib(config.LibrarySettings{PlayerDeinterlace: "w3fdif"}),
		sync(
			config.WatchedSyncSettings{WatchedSyncPlexDirection: "off"},
		),
		sync(config.WatchedSyncSettings{WatchedSyncJellyfinDirection: "sideways"}),
		sync(config.WatchedSyncSettings{WatchedSyncTraktDirection: "two-way"}),
	}
	for badIndex := range bads {
		bad := bads[badIndex]
		if err := validatePlayerConfig(&bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// TestValidatePathsAudioLanguageSource: audio_language_source takes tags
// or whisper (empty: tags).
func TestValidatePathsAudioLanguageSource(t *testing.T) {
	for src, ok := range map[string]bool{"": true, "tags": true, "whisper": true, "both": false} {
		err := validatePathsConfig(
			[]config.PathsConfig{{Name: "p", Path: "/data", AudioLanguageSource: src}},
		)
		if (err == nil) != ok {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// TestValidCastURL: cast_url is a scheme and host (with port), nothing more.
func TestValidCastURL(t *testing.T) {
	for v, ok := range map[string]bool{
		"https://media.example.org": true, "https://media.example.org:44301/": true, "http://192.168.1.10:9090": true,
		"media.example.org": false, "https://media.example.org/api": false, "ftp://x": false, "https://x?a=1": false,
	} {
		if validCastURL(v) != ok {
			t.Errorf("%q: want %v", v, ok)
		}
	}
}
