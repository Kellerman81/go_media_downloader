package api

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Account settings (My Account) that replace a value which else is the same
// for everyone; "" is that value.
const (
	settingStartPage      = "start_page"
	settingCalendarWeek   = "cal_week" // first day of the week: "" Monday, sat, sun
	settingCalendarView   = "cal_view"
	settingCalendarFilter = "cal_filter"
	settingCalendarAgenda = "cal_agenda_days"
	settingPhotoSlide     = "photo_slide_seconds"
	settingPhotoDiaryGap  = "photo_diary_gap_days"
	// autoplay_stop: the videos of a list played in a row before the player
	// closes ("1": no next one starts by itself).
	settingAutoplayStop = "autoplay_stop"
	// jump_seconds, jump_book_seconds: the player's jump buttons and arrow
	// keys, in videos and music and in audiobooks.
	settingJump         = "jump_seconds"
	settingJumpBook     = "jump_book_seconds"
	settingDownmixBoost = "downmix_boost"

	defaultAgendaDays   = 60
	defaultSlideSeconds = 5
)

// settingChoices are the values of the settings with a fixed choice, next
// to "".
var settingChoices = map[string][]string{
	settingStartPage:            {"library", "photos", "games", "calendar"},
	settingCalendarWeek:         {"sat", "sun"},
	settingCalendarView:         {"week", "agenda"},
	settingCalendarFilter:       calendarFilters[1:],
	settingAutoplayStop:         {"1", "2", "3", "5"},
	settingJump:                 {"5", "15", "20", "30", "60"},
	settingJumpBook:             {"5", "15", "20", "30", "60"},
	settingDownmixBoost:         {"1", "1.5", "2", "2.5", "3"},
	database.WatchedFromSetting: {"80", "85", "90"},
}

// settingRanges are the least and the most of the settings with a number.
// The agenda starts a week back: with fewer days it had no future.
var settingRanges = map[string][2]int{
	database.ContinueDaysSetting: {0, database.MaxStaleDays},
	database.NextUpDaysSetting:   {0, database.MaxStaleDays},
	settingCalendarAgenda:        {14, 365},
	settingPhotoSlide:            {2, 120},
	settingPhotoDiaryGap:         {1, 365},
}

// preferenceAllowed checks a value of settingChoices and settingRanges;
// known is false for other keys.
func preferenceAllowed(key, value string) (allowed, known bool) {
	if choices, ok := settingChoices[key]; ok {
		return value == "" || slices.Contains(choices, value), true
	}

	if r, ok := settingRanges[key]; ok {
		n, err := strconv.Atoi(value)

		return value == "" || (err == nil && n >= r[0] && n <= r[1]), true
	}

	return false, false
}

// accountChoice is the account's value of a setting with a fixed choice,
// "" for one that isn't offered any more.
func accountChoice(user *string, key string) string {
	if *user == "" {
		return ""
	}

	v := database.GetUserSetting(user, new(key))
	if ok, _ := preferenceAllowed(key, v); !ok {
		return ""
	}

	return v
}

// accountNumber is the account's value of a setting with a number, def
// without one.
func accountNumber(user *string, key string, def int) int {
	n, err := strconv.Atoi(accountChoice(user, key))
	if err != nil {
		return def
	}

	return n
}

// photoDiaryGap is how many days without notes start a new trip in the
// account's photo diary.
func photoDiaryGap(user *string) int {
	return accountNumber(
		user,
		settingPhotoDiaryGap,
		config.GetSettingsGeneral().PhotoDiaryGapDays,
	)
}

// downmixBoostOf is the account's volume factor of surround sound mixed
// down to stereo (0: the server's).
func downmixBoostOf(user *string) float64 {
	f, _ := strconv.ParseFloat(accountChoice(user, settingDownmixBoost), 64)

	return f
}

// startPageAddress is the address of a start_page the account can open,
// else "".
func startPageAddress(acc *userAccess, page string) string {
	switch page {
	case "library", "calendar":
		if acc.Admin() || slices.ContainsFunc(
			libraryGroups(),
			func(g libGroup) bool { return acc.AllowsGroup(g.Name) },
		) {
			return logger.JoinStrings("/", page)
		}

	case "photos":
		if len(photoGroups(acc)) > 0 {
			return "/photos"
		}

	case "games":
		if len(gameGroups(acc)) > 0 {
			return "/games"
		}
	}

	return ""
}

// preferenceSelect is the choice of a setting; opts are value and label.
func preferenceSelect(key, label, help, value, save string, opts [][2]string) gomponents.Node {
	nodes := make([]gomponents.Node, 0, len(opts))
	for i := range opts {
		nodes = append(nodes, html.Option(
			html.Value(opts[i][0]),
			gomponents.If(opts[i][0] == value, html.Selected()),
			gomponents.Text(opts[i][1]),
		))
	}

	return preferenceField(key, label, help, html.Select(
		html.Class("form-select"),
		html.ID(logger.JoinStrings("acc_", key)),
		html.Name(key),
		gomponents.Attr("onchange", save),
		gomponents.Group(nodes),
	))
}

// preferenceNumber is the input of a setting of settingRanges; def shows
// while it is empty.
func preferenceNumber(key, label, help, value, save string, def int) gomponents.Node {
	r := settingRanges[key]

	return preferenceField(key, label, help, html.Input(
		html.Type("number"),
		html.Class("form-control"),
		html.ID(logger.JoinStrings("acc_", key)),
		html.Name(key),
		html.Min(strconv.Itoa(r[0])),
		html.Max(strconv.Itoa(r[1])),
		html.Step("1"),
		html.Placeholder(strconv.Itoa(def)),
		html.Value(value),
		gomponents.Attr("onchange", save),
	))
}

func preferenceField(key, label, help string, input gomponents.Node) gomponents.Node {
	return html.Div(
		html.Class("mb-3"),
		html.Label(
			html.Class("form-label"),
			html.For(logger.JoinStrings("acc_", key)),
			gomponents.Text(label),
		),
		input,
		gomponents.If(help != "", html.Div(html.Class("form-text"), gomponents.Text(help))),
	)
}

// accountSaveJS stores the setting an input is named after when it changes.
const accountSaveJS = "var s=this; gmdSetSetting(s.name, s.type === 'checkbox' ? (s.checked ? '1' : '') : s.value)" +
	".then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } s.classList.add('is-valid'); setTimeout(function () { s.classList.remove('is-valid'); }, 1500); })" +
	".catch(function (e) { alert(e.message); })"

// renderPagesForm is My Account's tab about the pages: where the account
// lands after login and how its calendar opens.
func renderPagesForm(acc *userAccess) gomponents.Node {
	name := accName(acc)
	setting := func(key string) string { return accountChoice(&name, key) }

	start := [][2]string{{"", t("Automatic")}}
	pages := [][2]string{
		{"library", t("Library")},
		{"photos", t("Photos")},
		{"games", t("Games")},
		{"calendar", t("Calendar")},
	}

	for i := range pages {
		if startPageAddress(acc, pages[i][0]) != "" {
			start = append(start, pages[i])
		}
	}

	return html.Div(html.Style("max-width: 40rem"),
		preferenceSelect(settingStartPage, t("Start page"),
			t("The page that opens after login and at the program’s plain address. Automatic: the dashboard for admins, the Library for everyone else."),
			setting(settingStartPage), accountSaveJS, start),
		html.H6(
			html.Class("mt-4 pb-1 border-bottom fw-semibold"),
			gomponents.Text(t("Calendar")),
		),
		preferenceSelect(settingCalendarWeek, t("First day of the week"), "",
			setting(settingCalendarWeek), accountSaveJS, [][2]string{
				{"", t("Monday")},
				{"sat", t("Saturday")},
				{"sun", t("Sunday")},
			}),
		preferenceSelect(settingCalendarView, t("The calendar opens with"), "",
			setting(settingCalendarView), accountSaveJS, [][2]string{
				{"", t("Month")},
				{"week", t("Week")},
				{"agenda", t("Agenda")},
			}),
		preferenceSelect(settingCalendarFilter, t("The calendar shows first"), "",
			setting(settingCalendarFilter), accountSaveJS, [][2]string{
				{"", t("All")},
				{"movies", t("Movies")},
				{"series", t("Series")},
				{"albums", t("Albums")},
				{"audiobooks", t("Audiobooks")},
				{"books", t("Books")},
				{"comics", t("Comics")},
			}),
		preferenceNumber(settingCalendarAgenda, t("Length of the agenda (days)"),
			tf("The agenda starts a week back. Empty: %d days.", defaultAgendaDays),
			setting(settingCalendarAgenda), accountSaveJS, defaultAgendaDays),
	)
}

// jumpOptions are the choices of the two jump settings.
func jumpOptions() [][2]string {
	seconds := []int{5, 10, 15, 20, 30, 60}
	out := make([][2]string, 0, len(seconds))

	for i := range seconds {
		value := strconv.Itoa(seconds[i])
		if seconds[i] == 10 {
			value = "" // the default
		}

		out = append(out, [2]string{value, tf("%d seconds", seconds[i])})
	}

	return out
}

// renderPlayerPreferences are the player settings of this file.
func renderPlayerPreferences(setting func(string) string) gomponents.Node {
	server := strconv.FormatFloat(cmp.Or(config.GetSettingsGeneral().PlayerDownmixBoost, 1), 'f', -1, 64)
	boost := [][2]string{{"", tf("Like the server setting (%s)", logger.JoinStrings(server, "×"))}}

	for _, v := range settingChoices[settingDownmixBoost] {
		boost = append(boost, [2]string{v, logger.JoinStrings(v, "×")})
	}

	return gomponents.Group([]gomponents.Node{
		preferenceSelect(settingAutoplayStop, t("Play the next episode automatically"),
			t("Also for other videos that play one after another. When the player stops, it closes; an entry added with “Play next” still plays."),
			setting(settingAutoplayStop), accountSaveJS, [][2]string{
				{"", t("Always")},
				{"5", tf("Stop after %d in a row", 5)},
				{"3", tf("Stop after %d in a row", 3)},
				{"2", tf("Stop after %d in a row", 2)},
				{"1", t("Never")},
			}),
		preferenceSelect(settingJump, t("Jump back and forward in videos and music"),
			t("With the player’s buttons and the keys ← and →."),
			setting(settingJump), accountSaveJS, jumpOptions()),
		preferenceSelect(settingJumpBook, t("Jump back and forward in audiobooks"), "",
			setting(settingJumpBook), accountSaveJS, jumpOptions()),
		preferenceSelect(settingDownmixBoost, t("Volume of surround sound on stereo"),
			t("Surround sound mixed down to stereo is often quiet, voices most of all. Works where the player converts the sound."),
			setting(settingDownmixBoost), accountSaveJS, boost),
	})
}
