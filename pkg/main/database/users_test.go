package database

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func useUsersTestDB(t *testing.T) {
	t.Helper()

	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
}

// TestUserFeaturesAndSettings: features are kept known and in order, the
// built-in admin's settings row is created on first save, can't log in and
// isn't listed, and its name stays reserved.
func TestUserFeaturesAndSettings(t *testing.T) {
	useUsersTestDB(t)

	u := User{Username: "bea", Role: RoleUser, Features: "download, bogus,requestdelete"}
	if err := InsertUser(&u, "Password123"); err != nil {
		t.Fatal(err)
	}

	got, err := GetUserByName(&u.Username)
	if err != nil || got.Features != "download,requestdelete" || got.Settings != "{}" {
		t.Fatalf("stored user %+v, %v", got, err)
	}

	if err := SaveUserSettings(
		new(string("bea")),
		new(string(`{"lp-vol":"0.5"}`)),
	); err != nil ||
		GetUserSettings(new(string("bea"))) != `{"lp-vol":"0.5"}` {
		t.Fatalf("settings of bea: %q, %v", GetUserSettings(new(string("bea"))), err)
	}

	if GetUserSettings(new(string(SystemAdmin))) != "{}" {
		t.Fatalf("admin settings before saving: %q", GetUserSettings(new(string(SystemAdmin))))
	}

	if err := SaveUserSettings(
		new(string(SystemAdmin)),
		new(string(`{"lib-page-size":"50"}`)),
	); err != nil ||
		GetUserSettings(new(string(SystemAdmin))) != `{"lib-page-size":"50"}` {
		t.Fatalf("admin settings: %q, %v", GetUserSettings(new(string(SystemAdmin))), err)
	}

	admin, _ := GetUserByName(new(SystemAdmin))
	if CheckPassword(admin.PasswordHash, "!") || CheckPassword(admin.PasswordHash, "") {
		t.Error("the admin settings row accepts a password")
	}

	if users := GetUsers(); len(users) != 1 || users[0].Username != "bea" {
		t.Errorf("listed users: %+v", users)
	}

	if err := InsertUser(
		&User{Username: "Admin", Role: RoleUser},
		"Password123",
	); !errors.Is(
		err,
		ErrUserReserved,
	) {
		t.Errorf("account named Admin: %v", err)
	}
}

// TestUserActivities: plays, open reports and requests are counted per
// account, whatever case its name was stored in.
func TestUserActivities(t *testing.T) {
	useUsersTestDB(t)

	items := []PlayHistory{
		{Username: "Bea", Kind: "movie", FileID: 1, Duration: 100, Position: 50},
		{Username: "bea", Kind: "track", FileID: 2, Duration: 100, Position: 50},
		{Username: "cid", Kind: "movie", FileID: 1, Duration: 100, Position: 50},
	}
	for itemIndex := range items {
		h := items[itemIndex]
		if err := PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	if err := AddMediaReport(
		&MediaReport{Username: "bea", Kind: "movie", FileID: 1, Reason: "quality"},
	); err != nil {
		t.Fatal(err)
	}

	ExecN(
		"insert into media_requests (username, kind, entry_id, title) values ('BEA', 'movie', 3, 'x'), ('bea', 'album', 4, 'y')",
	)

	got := UserActivities()
	if got["bea"] != (UserActivity{Plays: 2, Reports: 1, Requests: 2}) ||
		got["cid"] != (UserActivity{Plays: 1}) {
		t.Errorf("activities: %+v", got)
	}
}

// TestSetUserSetting: one value changes, the others stay; the built-in
// admin's row is created on first use; a broken JSON starts over.
func TestSetUserSetting(t *testing.T) {
	useUsersTestDB(t)

	if err := InsertUser(&User{Username: "bea", Role: RoleUser}, "Password123"); err != nil {
		t.Fatal(err)
	}

	if err := SaveUserSettings(new(string("bea")), new(string(`{"lp-vol":"0.5"}`))); err != nil {
		t.Fatal(err)
	}

	if err := SetUserSetting(
		new("bea"),
		new("theme"),
		new("dark"),
	); err != nil ||
		!sameJSON(GetUserSettings(new(string("bea"))), `{"lp-vol":"0.5","theme":"dark"}`) {
		t.Fatalf("settings of bea: %s, %v", GetUserSettings(new(string("bea"))), err)
	}

	if err := SetUserSetting(
		new(SystemAdmin),
		new("theme"),
		new("auto"),
	); err != nil ||
		!sameJSON(GetUserSettings(new(string(SystemAdmin))), `{"theme":"auto"}`) {
		t.Fatalf("admin settings: %s, %v", GetUserSettings(new(string(SystemAdmin))), err)
	}

	ExecN("update users set settings = 'broken' where username = 'bea'")

	if err := SetUserSetting(
		new("bea"),
		new("theme"),
		new("light"),
	); err != nil ||
		!sameJSON(GetUserSettings(new(string("bea"))), `{"theme":"light"}`) {
		t.Errorf("after broken settings: %s, %v", GetUserSettings(new(string("bea"))), err)
	}
}

// TestCheckPasswordRules: by default 10 characters and 3 of the 4 kinds.
func TestCheckPasswordRules(t *testing.T) {
	for pw, ok := range map[string]bool{
		"Password123":  true,  // lower, upper, digit
		"password-123": true,  // lower, other, digit
		"Kennwort äÖ!": true,  // letters of any script count
		"password123":  false, // two kinds
		"Pass-12":      false, // too short
		"ÄÖÜäöü12345":  true,
	} {
		err := CheckPasswordRules(pw)
		if (err == nil) != ok {
			t.Errorf("%q: %v", pw, err)
		}

		if err != nil && !errors.Is(err, ErrUserPassword) {
			t.Errorf("%q: not ErrUserPassword: %v", pw, err)
		}
	}

	if _, err := HashPassword("short"); !errors.Is(err, ErrUserPassword) {
		t.Errorf("HashPassword accepted a weak password: %v", err)
	}
}

// sameJSON compares JSON objects regardless of spacing and key order (MySQL
// reorders the keys of a JSON column).
func sameJSON(got, want string) bool {
	var g, w map[string]any
	if json.Unmarshal([]byte(got), &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return false
	}

	return reflect.DeepEqual(g, w)
}
