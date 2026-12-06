package database

import (
	"errors"
	"testing"
)

// TestRatings: a rating is saved per account and item, replaced, removed
// with 0, averaged over the accounts; unknown kinds and stars are refused.
func TestRatings(t *testing.T) {
	useUsersTestDB(t)

	for _, r := range []struct {
		user   string
		kind   string
		id     uint
		rating int
	}{{"anna", "movie", 1, 5}, {"Bob", "movie", 1, 2}, {"anna", "movie", 2, 4}, {"anna", "person", 99, 3}} {
		if err := SetRating(r.user, r.kind, r.id, r.rating); err != nil {
			t.Fatal(err)
		}
	}

	if got := RatingOf("ANNA", "movie", 1); got != 5 {
		t.Fatalf("rating: %d", got)
	}

	if err := SetRating("anna", "movie", 1, 3); err != nil || RatingOf("anna", "movie", 1) != 3 {
		t.Fatalf("replaced: %v %d", err, RatingOf("anna", "movie", 1))
	}

	if got := RatingsOf("anna", "movie"); len(got) != 2 || got[2] != 4 {
		t.Fatalf("ratings: %v", got)
	}

	if got := AverageRatings("movie"); got[1] != 2.5 {
		t.Fatalf("average: %v", got)
	}

	if err := SetRating("anna", "movie", 2, 0); err != nil || RatingOf("anna", "movie", 2) != 0 {
		t.Fatalf("removed: %v", err)
	}

	for _, bad := range []error{
		SetRating("anna", "game", 1, 3),
		SetRating("anna", "movie", 1, 6),
		SetRating("", "movie", 1, 3),
		SetRating("anna", "movie", 0, 3),
	} {
		if !errors.Is(bad, ErrRatingInvalid) {
			t.Errorf("not refused: %v", bad)
		}
	}
}
