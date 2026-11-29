package api

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestHandleAccountSetting: a known setting is stored in the account's
// settings, unknown keys and values are refused.
func TestHandleAccountSetting(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	s := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}

	for _, tc := range []struct {
		key, value string
		want       int
	}{
		{"theme", "dark", http.StatusOK}, // 204 is only written when the request ends
		{"theme", "purple", http.StatusBadRequest},
		{"lp-vol", "1", http.StatusBadRequest},
	} {
		w := callAs(s, HandleAccountSetting, url.Values{"key": {tc.key}, "value": {tc.value}})
		if w.Code != tc.want {
			t.Errorf("%s=%s: status %d, want %d", tc.key, tc.value, w.Code, tc.want)
		}
	}

	if got := database.GetUserSettings(DefaultUsername); got != `{"theme":"dark"}` {
		t.Errorf("stored settings: %s", got)
	}
}

// TestAccountSettingUpscale: My Account's upscaling takes the heights of
// the video profiles (or nothing), the audio switch on or off.
func TestAccountSettingUpscale(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				PlayerVideoProfiles: []string{"1080p|1080|8000|192", "720p|720|4000|160"},
			},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	for _, tc := range []struct {
		key, value string
		ok         bool
	}{
		{settingUpscaleVideo, "", true},
		{settingUpscaleVideo, "1080", true},
		{settingUpscaleVideo, "2160", false},
		{settingUpscaleVideo, "x", false},
		{settingUpscaleAudio, "1", true},
		{settingUpscaleAudio, "", true},
		{settingUpscaleAudio, "yes", false},
		{settingQualityInternet, "720p", true},
		{settingQualityInternet, "", true},
		{settingQualityInternet, "4K", false},
		{settingQualityHome, "1080p", true},
		{settingQualityAuto, "1", true},
		{settingQualitySmall, "on", false},
		{settingTracksAuto, "1", true},
		{settingAudioLang, "de", true},
		{settingAudioLang, "ger", false},
		{settingSubLang, "", true},
		{settingSubMode, "foreign", true},
		{settingSubMode, "sometimes", false},
	} {
		if got := accountSettingAllowed(tc.key, tc.value); got != tc.ok {
			t.Errorf("%s=%q: %v", tc.key, tc.value, got)
		}
	}
}
