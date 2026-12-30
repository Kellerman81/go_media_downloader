package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func setPreference(t *testing.T, user, key, value string) {
	t.Helper()

	if !accountSettingAllowed(key, value) {
		t.Errorf("%s = %q not allowed", key, value)
	}

	if err := database.SetUserSetting(&user, &key, &value); err != nil {
		t.Fatal(err)
	}
}

// TestPreferenceAllowed: every choice the page offers is taken, "" as well,
// others aren't.
func TestPreferenceAllowed(t *testing.T) {
	for key, values := range settingChoices {
		if !accountSettingAllowed(key, "") || accountSettingAllowed(key, "nope") {
			t.Errorf("%s: empty or unknown value", key)
		}

		for i := range values {
			if !accountSettingAllowed(key, values[i]) {
				t.Errorf("%s: %q refused", key, values[i])
			}
		}
	}

	for _, seconds := range jumpOptions() {
		if !accountSettingAllowed(settingJump, seconds[0]) || !accountSettingAllowed(settingJumpBook, seconds[0]) {
			t.Errorf("offered jump %q refused", seconds[0])
		}
	}

	tests := map[string]bool{"": true, "2": true, "120": true, "1": false, "121": false, "x": false, "-5": false}
	for value, want := range tests {
		if got := accountSettingAllowed(settingPhotoSlide, value); got != want {
			t.Errorf("slideshow %q: %v", value, got)
		}
	}
}

// TestStartPage: the chosen page opens after login and at "/", but only one
// the account can open; without a choice it stays as it was.
func TestStartPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role) values ('anna', 'x', 'user'), ('nora', 'x', 'user')",
	); err != nil {
		t.Fatal(err)
	}

	admin := &userAccess{Name: DefaultUsername, Role: database.RoleAdmin}
	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	nora := &userAccess{Name: "nora", Role: database.RoleUser}

	tests := []struct {
		acc        *userAccess
		page, want string
	}{
		{admin, "", "/admin"},
		{admin, "library", "/library"},
		{admin, "calendar", "/calendar"},
		{anna, "", "/library"},
		{anna, "calendar", "/calendar"},
		{anna, "photos", "/library"}, // no picture groups
		{nora, "calendar", "/library"},
	}
	for i := range tests {
		x := &tests[i]

		setPreference(t, x.acc.Name, settingStartPage, x.page)

		if got := homePath(x.acc); got != x.want {
			t.Errorf("%s with %q: %s, want %s", x.acc.Name, x.page, got, x.want)
		}
	}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		if setAppMode(c) {
			return
		}

		c.Next()
	})
	r.GET("/", handleRootRedirect)

	root := func(path string, acc *userAccess) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if acc != nil {
			req.AddCookie(&http.Cookie{Name: "session_id", Value: sessionStore.createSession(acc, "").ID})
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Header().Get("Location")
	}

	setPreference(t, admin.Name, settingStartPage, "calendar")

	if got := root("/", admin); got != "/calendar" {
		t.Errorf("/ of the admin: %s", got)
	}

	if got := root("/?app=1", admin); got != "/calendar" {
		t.Errorf("/ in the player app: %s", got)
	}

	setPreference(t, admin.Name, settingStartPage, "")

	if got := root("/", admin); got != "/admin" {
		t.Errorf("/ of the admin without a choice: %s", got)
	}

	if got := root("/?app=1", admin); got != "/library" {
		t.Errorf("/ in the player app without a choice: %s", got)
	}

	if got := root("/", nil); got != "/login" {
		t.Errorf("/ without a login: %s", got)
	}
}

// TestCalendarPreferences: view, filter, agenda and week start come from the
// account where the address leaves them open.
func TestCalendarPreferences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	state := func(query string) calendarState {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodGet, "/calendar/content?"+query, nil)

		return calendarStateFromQuery(c)
	}

	if st := state(""); st.View != "month" || st.Filter != "all" || st.WeekStart != time.Monday || st.agendaDays() != 60 {
		t.Errorf("without a choice: %+v", st)
	}

	// 2026-12-17 is a Thursday, 2026-12-20 a Sunday.
	for week, want := range map[string][2]string{
		"":    {"2026-12-14", "2026-12-14"},
		"sun": {"2026-12-13", "2026-12-20"},
		"sat": {"2026-12-12", "2026-12-19"},
	} {
		setPreference(t, DefaultUsername, settingCalendarWeek, week)

		for i, date := range []string{"2026-12-17", "2026-12-20"} {
			first, last := state("view=week&date=" + date).Range()
			if got := first.Format(time.DateOnly); got != want[i] || last.Sub(first) != 6*24*time.Hour {
				t.Errorf("week start %q, %s: from %s to %s, want from %s", week, date, got, last.Format(time.DateOnly), want[i])
			}
		}
	}

	setPreference(t, DefaultUsername, settingCalendarWeek, "")

	month := renderComponentToString(renderMonthView(state("view=month&date=2026-12-01"), nil))
	if mon, sun := strings.Index(month, "Mon"), strings.Index(month, "Sun"); mon < 0 || mon > sun {
		t.Errorf("month header: Monday at %d, Sunday at %d", mon, sun)
	}

	setPreference(t, DefaultUsername, settingCalendarView, "agenda")
	setPreference(t, DefaultUsername, settingCalendarFilter, "movies")
	setPreference(t, DefaultUsername, settingCalendarAgenda, "30")

	st := state("date=2026-12-17")
	if first, last := st.Range(); st.View != "agenda" || st.Filter != "movies" || last.Sub(first) != 29*24*time.Hour {
		t.Errorf("chosen: %+v, %s to %s", st, first, last)
	}

	if st := state("view=month&filter=all"); st.View != "month" || st.Filter != "all" {
		t.Errorf("the address goes first: %+v", st)
	}
}

// TestPlayerPreferences: the account's volume factor goes before the
// server's, only for surround sound; the diary's days likewise.
func TestPlayerPreferences(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{PlayerDownmixBoost: 1.2},
			PhotoSettings:   config.PhotoSettings{PhotoDiaryGapDays: 9},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	admin := string(DefaultUsername)
	surround := playProbe{AudioTracks: []playTrack{{Channels: 6}}}
	stereo := playProbe{AudioTracks: []playTrack{{Channels: 2}}}

	for value, want := range map[string]string{"": ",volume=1.2", "2.5": ",volume=2.5", "1": ""} {
		setPreference(t, admin, settingDownmixBoost, value)

		sel := playSel{Burn: -1, Boost: downmixBoostOf(&admin)}
		if got := downmixFilter(surround, sel); got != audioResync+want {
			t.Errorf("boost %q: %s", value, got)
		}

		if got := downmixFilter(stereo, sel); got != audioResync {
			t.Errorf("boost %q on stereo: %s", value, got)
		}
	}

	if got := photoDiaryGap(&admin); got != 9 {
		t.Errorf("server's diary days: %d", got)
	}

	setPreference(t, admin, settingPhotoDiaryGap, "3")

	if got := photoDiaryGap(&admin); got != 3 {
		t.Errorf("own diary days: %d", got)
	}
}
