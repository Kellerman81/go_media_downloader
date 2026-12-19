package database

import (
	"errors"
	"testing"
)

// TestUserMediaRequests: the requests of one account, open or waiting for
// their media, newest first.
func TestUserMediaRequests(t *testing.T) {
	useUsersTestDB(t)

	ExecN("insert into media_requests (username, kind, entry_id, title, status) values " +
		"('bea', 'movie', 1, 'first', 'approved'), ('cid', 'movie', 2, 'other', 'open'), ('Bea', 'album', 3, 'second', 'open')")

	got := UserMediaRequests(new("bea"))
	if len(got) != 2 || got[0].Title != "second" || got[0].Status != "open" ||
		got[1].Status != "approved" {
		t.Errorf("requests of bea: %+v", got)
	}
}

// TestAddMediaRequest: a request waits without an entry; the same title
// isn't requested twice while open; approval links its entry.
func TestAddMediaRequest(t *testing.T) {
	useUsersTestDB(t)

	r := MediaRequest{
		Username: "bea", Kind: "movie", Listname: "L", Title: "Film", Year: 1999,
		ExternalID: "tmdb:603", AddRoute: "/add/movie", AddForm: "tmdb_id=603&movie_list=L",
	}
	if err := AddMediaRequest(&r); err != nil || r.ID == 0 {
		t.Fatalf("add: %v", err)
	}

	got, err := GetMediaRequest(&r.ID)
	if err != nil || !got.Pending() || got.Year != 1999 || got.AddForm != r.AddForm {
		t.Fatalf("stored: %v %+v", err, got)
	}

	again := r
	if err := AddMediaRequest(&again); !errors.Is(err, ErrRequestOpen) {
		t.Errorf("second request: %v", err)
	}

	if err := SetRequestEntry(&r, new(uint(7)), new("M")); err != nil {
		t.Fatal(err)
	}

	if got, _ := GetMediaRequest(&r.ID); got.Pending() || got.EntryID != 7 || got.Listname != "M" {
		t.Errorf("linked: %+v", got)
	}
}
