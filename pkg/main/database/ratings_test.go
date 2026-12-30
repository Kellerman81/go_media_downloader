package database

import (
	"errors"
	"testing"
)

// TestRatings: a rating is saved per account and item, replaced, removed
// with 0, averaged over the accounts; unknown kinds and stars are refused.
func TestRatings(t *testing.T) {
	useUsersTestDB(t)

	items := []struct {
		user   string
		kind   string
		id     uint
		rating int
	}{{"anna", "movie", 1, 5}, {"Bob", "movie", 1, 2}, {"anna", "movie", 2, 4}, {"anna", "person", 99, 3}}
	for itemIndex := range items {
		r := items[itemIndex]
		if err := SetRating(&r.user, &r.kind, &r.id, &r.rating); err != nil {
			t.Fatal(err)
		}
	}

	if got := RatingOf(new("ANNA"), new("movie"), new(uint(1))); got != 5 {
		t.Fatalf("rating: %d", got)
	}

	if err := SetRating(
		new("anna"),
		new("movie"),
		new(uint(1)),
		new(3),
	); err != nil ||
		RatingOf(new("anna"), new("movie"), new(uint(1))) != 3 {
		t.Fatalf("replaced: %v %d", err, RatingOf(new("anna"), new("movie"), new(uint(1))))
	}

	if got := RatingsOf(new("anna"), new("movie")); len(got) != 2 || got[2] != 4 {
		t.Fatalf("ratings: %v", got)
	}

	if got := AverageRatings(new("movie")); got[1] != 2.5 {
		t.Fatalf("average: %v", got)
	}

	if err := SetRating(
		new("anna"),
		new("movie"),
		new(uint(2)),
		new(0),
	); err != nil ||
		RatingOf(new("anna"), new("movie"), new(uint(2))) != 0 {
		t.Fatalf("removed: %v", err)
	}

	badList := []error{
		SetRating(new("anna"), new("game"), new(uint(1)), new(3)),
		SetRating(new("anna"), new("movie"), new(uint(1)), new(6)),
		SetRating(new(""), new("movie"), new(uint(1)), new(3)),
		SetRating(new("anna"), new("movie"), new(uint(0)), new(3)),
	}
	for badIndex := range badList {
		if !errors.Is(badList[badIndex], ErrRatingInvalid) {
			t.Errorf("not refused: %v", badList[badIndex])
		}
	}
}

// TestRestoreTrackRatings: replacing an album's tracks keeps their ratings
// by title, the same place first.
func TestRestoreTrackRatings(t *testing.T) {
	useUsersTestDB(t)

	stmts := []string{
		"insert into dbalbums (id, title) values (1, 'Album')",
		"insert into dbtracks (id, dbalbum_id, title, disc_number, track_number) values (3, 1, 'Intro', 1, 1), (4, 1, 'Intro', 2, 1), (5, 1, 'Gone', 1, 2)",
		"insert into ratings (username, kind, item_id, rating) values ('bea', 'track', 4, 5), ('bea', 'track', 5, 2)",
	}
	for i := range stmts {
		if err := ExecNErr(stmts[i]); err != nil {
			t.Fatalf("%s: %v", stmts[i], err)
		}
	}

	album := uint(1)
	kept := AlbumTrackRatings(&album)

	stmts = []string{
		"delete from dbtracks",
		"insert into dbtracks (id, dbalbum_id, title, disc_number, track_number) values (13, 1, 'intro', 1, 1), (14, 1, 'intro', 2, 1), (15, 1, 'Other', 1, 2)",
	}
	for i := range stmts {
		if err := ExecNErr(stmts[i]); err != nil {
			t.Fatalf("%s: %v", stmts[i], err)
		}
	}

	RestoreTrackRatings(&album, kept)

	if got := RatingsOf(new("bea"), new("track")); len(got) != 1 || got[14] != 5 {
		t.Errorf("ratings after the replace: %v, want track 14 with 5", got)
	}
}
