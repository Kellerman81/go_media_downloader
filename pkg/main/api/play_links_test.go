package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestPlayLibraryLink: a played file leads to its entry in its group's
// Library grid, a game to its collection; unknown files to nothing.
func TestPlayLibraryLink(t *testing.T) {
	shareTestMovies(t)

	if err := database.ExecNErr(
		`insert into games (id, media_group, system, location, title) values (7, 'retro', 'snes', '/r/a.sfc', 'Act Raiser')`,
	); err != nil {
		t.Fatal(err)
	}

	tcs := []struct {
		kind string
		id   uint
		want string
	}{
		{"movie", 12, "/library?group=movie_EN#movie/2"},
		{"movie", 99, ""},
		{"game", 7, "/games?group=retro&q=Act+Raiser"},
		{"photo", 1, ""},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := playLibraryLink(tc.kind, &tc.id); got != tc.want {
			t.Errorf("%s %d: %q, want %q", tc.kind, tc.id, got, tc.want)
		}
	}
}

// TestGroupDisplayName: the display name of a media group, else its name.
func TestGroupDisplayName(t *testing.T) {
	shareTestMovies(t)

	if got := groupDisplayName("movie_EN"); got != "movie_EN" {
		t.Errorf("without one: %q", got)
	}

	config.GetSettingsMedia("movie_EN").DisplayName = "Movies (English)"

	t.Cleanup(func() { config.GetSettingsMedia("movie_EN").DisplayName = "" })

	if got := groupDisplayName("movie_EN"); got != "Movies (English)" {
		t.Errorf("with one: %q", got)
	}

	if got := groupTitle(libGroupByName("movie_EN"), "en"); got != "Movies (English)" {
		t.Errorf("app title: %q", got)
	}
}
