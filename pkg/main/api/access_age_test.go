package api

import (
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestAgeLimit: an account with an age limit sees the movies up to it in
// the grid, the per-id checks and the client APIs; titles without a known
// rating only when the setting allows; the whole group no longer counts as
// whole (calendar, requests).
func TestAgeLimit(t *testing.T) {
	shareTestMovies(t)
	clearAgeCache()
	t.Cleanup(clearAgeCache)

	// Toy Story 0, Shrek 6, Alien 16, Up not known, Cars 0.
	items := []string{
		"update dbmovies set age_min = 0, certification = 'DE 0' where id in (1, 5)",
		"update dbmovies set age_min = 6, certification = 'DE 6' where id = 2",
		"update dbmovies set age_min = 16, certification = 'DE 16' where id = 3",
		"insert into users (username, password_hash, role, media_groups) values ('kid', 'x', 'user', 'movie_EN')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	database.SetUserMaxAge(new("kid"), new(12))

	if got := database.UserMaxAge(new("kid")); got != 12 {
		t.Fatalf("stored limit %d", got)
	}

	kid := shareAccess(t, new("kid"), []string{"movie_EN"})
	kid.setAgeLimit()

	if got := visibleMovies(kid); !slices.Equal(got, []int{1, 2, 5}) {
		t.Errorf("grid %v, want [1 2 5]", got)
	}

	k := libKindByType("movie")
	if !kid.allowsEntry(k, 2) || kid.allowsEntry(k, 3) || kid.allowsFile(k, 13) ||
		!kid.allowsFile(k, 11) {
		t.Error("per-id checks don't follow the age limit")
	}

	sql, args := withGroups(
		"SELECT e.id FROM movies e INNER JOIN dbmovies d ON d.id = e.dbmovie_id WHERE e.listname",
		groupsOf(kid, "movie"),
	)
	if got := database.GetrowsN[int](
		false,
		10,
		sql+" ORDER BY e.id",
		args...); !slices.Equal(
		got,
		[]int{1, 2, 5},
	) {
		t.Errorf("client API rows %v", got)
	}

	if kid.wholeGroup("movie_EN") || !kid.AllowsGroup("movie_EN") {
		t.Error("an age-limited group is a part of it")
	}

	// The limit never adds a group the account doesn't have.
	if kid.AllowsGroup("movie_DE") || kid.AllowsGroup("serie_EN") ||
		kid.sharesOf("movie_DE") != nil {
		t.Error("the age limit opens groups the account doesn't have")
	}

	// Unrated titles when the setting shows them.
	config.GetSettingsGeneral().AgeLimitShowUnrated = true

	t.Cleanup(func() { config.GetSettingsGeneral().AgeLimitShowUnrated = false })

	if got := visibleMovies(kid); !slices.Equal(got, []int{1, 2, 4, 5}) {
		t.Errorf("with unrated: %v, want [1 2 4 5]", got)
	}

	// Without a limit nothing changes.
	database.SetUserMaxAge(new("kid"), new(-1))
	clearAgeCache()

	free := shareAccess(t, new("kid"), []string{"movie_EN"})
	free.setAgeLimit()

	if got := visibleMovies(free); len(got) != 5 || !free.wholeGroup("movie_EN") {
		t.Errorf("without a limit: %v", got)
	}
}
