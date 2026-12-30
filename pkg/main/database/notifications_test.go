package database

import "testing"

// TestUserNotifications: messages per account, newest first, dismissed
// one by one or all; an approved request waits for its media, then is
// taken once.
func TestUserNotifications(t *testing.T) {
	useUsersTestDB(t)

	titles := []string{"one", "two", "three"}
	for titleIndex := range titles {
		title := titles[titleIndex]
		if err := AddUserNotification(new("bea"), &title, new("msg"), new("")); err != nil {
			t.Fatal(err)
		}
	}

	if err := AddUserNotification(new("cid"), new("other"), new(""), new("")); err != nil {
		t.Fatal(err)
	}

	open := OpenUserNotifications(new("bea"))
	if len(open) != 3 || open[0].Title != "three" {
		t.Fatalf("open: %+v", open)
	}

	if err := DismissUserNotification(
		new("bea"),
		&open[0].ID,
	); err != nil ||
		len(OpenUserNotifications(new("bea"))) != 2 {
		t.Errorf("after one dismiss: %v", err)
	}

	// Another account's message can't be dismissed.
	other := OpenUserNotifications(new("cid"))[0].ID
	if err := DismissUserNotification(
		new("bea"),
		&other,
	); err != nil ||
		len(OpenUserNotifications(new("cid"))) != 1 {
		t.Errorf("dismissed another account's message: %v", err)
	}

	if err := DismissUserNotification(
		new("bea"),
		new(uint(0)),
	); err != nil ||
		len(OpenUserNotifications(new("bea"))) != 0 {
		t.Errorf("after dismiss all: %v", err)
	}

	// Requests: approved ones leave the open list and are taken once.
	items := []string{
		"insert into dbmovies (id, title) values (1, 'Film')",
		"insert into movies (id, dbmovie_id, listname, dont_search) values (5, 1, 'L', 1)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	r := MediaRequest{Username: "bea", Kind: "movie", EntryID: 5, Listname: "L", Title: "Film"}
	if err := AddMediaRequest(&r); err != nil {
		t.Fatal(err)
	}

	if err := ApproveMediaRequest(&r, new(""), new("")); err != nil || CountMediaRequests() != 0 {
		t.Fatalf("approve: %v, %d open", err, CountMediaRequests())
	}

	if got := TakeApprovedRequests(
		new("movie"),
		new(uint(5)),
	); len(got) != 1 ||
		got[0].Username != "bea" {
		t.Errorf("taken: %+v", got)
	}

	if got := TakeApprovedRequests(new("movie"), new(uint(5))); len(got) != 0 {
		t.Errorf("taken twice: %+v", got)
	}
}

// TestUserNotificationsTitled: dismissed messages count too; only titles
// with one of the prefixes.
func TestUserNotificationsTitled(t *testing.T) {
	useUsersTestDB(t)

	titles := []string{
		"Request approved: A",
		"Report handled: B",
		"Now available: A",
		"Request declined: C",
	}
	for titleIndex := range titles {
		title := titles[titleIndex]
		if err := AddUserNotification(new("bea"), &title, new("msg"), new("")); err != nil {
			t.Fatal(err)
		}
	}

	if err := DismissUserNotification(new("bea"), new(uint)); err != nil {
		t.Fatal(err)
	}

	got := UserNotificationsTitled(new("bea"), "Request ", "Now available: ")
	if len(got) != 3 || got[0].Title != "Request declined: C" ||
		got[2].Title != "Request approved: A" {
		t.Errorf("request messages: %+v", got)
	}

	if got := UserNotificationsTitled(new("bea")); got != nil {
		t.Errorf("without prefixes: %+v", got)
	}
}

// TestSetUserEmailSystemAdmin: the built-in admin's address is kept in its
// settings row, created on the first save.
func TestSetUserEmailSystemAdmin(t *testing.T) {
	useUsersTestDB(t)

	if err := SetUserEmail(
		new(SystemAdmin),
		new("admin@example.org"),
	); err != nil ||
		GetUserEmail(new(SystemAdmin)) != "admin@example.org" {
		t.Fatalf("email %q, %v", GetUserEmail(new(SystemAdmin)), err)
	}

	if err := SetUserEmail(
		new("nobody"),
		new("x@example.org"),
	); err != nil ||
		GetUserEmail(new("nobody")) != "" {
		t.Fatalf("unknown account got an address: %v", err)
	}
}
