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

	if err := SetRating(new("anna"), new("movie"), new(uint(1)), new(3)); err != nil || RatingOf(new("anna"), new("movie"), new(uint(1))) != 3 {
		t.Fatalf("replaced: %v %d", err, RatingOf(new("anna"), new("movie"), new(uint(1))))
	}

	if got := RatingsOf(new("anna"), new("movie")); len(got) != 2 || got[2] != 4 {
		t.Fatalf("ratings: %v", got)
	}

	if got := AverageRatings(new("movie")); got[1] != 2.5 {
		t.Fatalf("average: %v", got)
	}

	if err := SetRating(new("anna"), new("movie"), new(uint(2)), new(0)); err != nil || RatingOf(new("anna"), new("movie"), new(uint(2))) != 0 {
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
