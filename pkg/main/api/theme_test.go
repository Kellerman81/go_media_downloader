package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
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

	tcs := []struct {
		key, value string
		want       int
	}{
		{"theme", "dark", http.StatusOK}, // 204 is only written when the request ends
		{"theme", "purple", http.StatusBadRequest},
		{"lp-vol", "1", http.StatusBadRequest},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		w := callAs(s, HandleAccountSetting, url.Values{"key": {tc.key}, "value": {tc.value}})
		if w.Code != tc.want {
			t.Errorf("%s=%s: status %d, want %d", tc.key, tc.value, w.Code, tc.want)
		}
	}

	if got := database.GetUserSettings(
		new(string(DefaultUsername)),
	); strings.ReplaceAll(
		got,
		" ",
		"",
	) != `{"theme":"dark"}` {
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

	tcs := []struct {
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
		{settingPlayerSize, "", true},
		{settingPlayerSize, "mini", true},
		{settingPlayerSize, "fullscreen", true},
		{settingPlayerSize, "huge", false},
		{settingSkipIntro, "1", true},
		{settingSkipIntro, "", true},
		{settingSkipIntro, "yes", false},
		{settingPhotoStopped, "1", true},
		{settingPhotoStopped, "", true},
		{settingPhotoStopped, "0", false},
		{settingPhotoFull, "1", true},
		{settingPhotoFull, "", true},
		{settingPhotoFull, "0", false},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := accountSettingAllowed(tc.key, tc.value); got != tc.ok {
			t.Errorf("%s=%q: %v", tc.key, tc.value, got)
		}
	}
}

// TestRenderPlayerSizeSetting: the saved size is preselected, the bigger
// player (the default) stores as "".
func TestRenderPlayerSizeSetting(t *testing.T) {
	out := renderComponentToString(renderPlayerSizeSetting("fullwin", "save()"))
	if !strings.Contains(out, `<option value="fullwin" selected>`) ||
		!strings.Contains(out, `<option value="">`) ||
		!strings.Contains(out, `name="player_size"`) {
		t.Errorf("size select: %s", out)
	}

	if out := renderComponentToString(
		renderPlayerSizeSetting("", "save()"),
	); !strings.Contains(
		out,
		`<option value="" selected>`,
	) {
		t.Errorf("default not selected: %s", out)
	}
}

// TestLastGridView: a page opened with only the group takes the account's
// saved state of that group; with other parameters (a link) it doesn't.
func TestLastGridView(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	gin.SetMode(gin.TestMode)

	if !accountSettingAllowed("view_lib_movie_EN", "filter=missing&sort=year&view=list") ||
		accountSettingAllowed("view_other_x", "a=b") || accountSettingAllowed("view_lib_", "a=b") {
		t.Fatal("view keys")
	}

	database.ExecN("insert into users (username, password_hash, role) values ('anna', 'x', 'user')")

	if err := database.SetUserSetting(
		new("anna"),
		new("view_lib_movie_EN"),
		new("filter=missing&sort=year&page=4"),
	); err != nil {
		t.Fatal(err)
	}

	open := func(query string) (url.Values, bool) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/library?"+query, nil)
		c.Set(
			"session",
			&Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_EN"}},
		)

		return lastGridView(c, "lib", "movie_EN")
	}

	if v, ok := open(
		"group=movie_EN",
	); !ok || v.Get("sort") != "year" || v.Get("group") != "movie_EN" ||
		v.Has("page") {
		t.Errorf("saved view: %v %v", ok, v)
	}

	if v, ok := open(""); !ok || v.Get("filter") != "missing" {
		t.Errorf("without a group in the address: %v %v", ok, v)
	}

	if _, ok := open("group=movie_EN&filter=all"); ok {
		t.Error("a link with filters took the saved view")
	}
}
