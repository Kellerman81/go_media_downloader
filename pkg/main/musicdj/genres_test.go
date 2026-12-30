package musicdj

import (
	"slices"
	"testing"
)

func TestGenreOf(t *testing.T) {
	for tags, want := range map[string]Genre{
		"":                             0,
		"isrc":                         0,
		"Pop":                          Pop,
		"Rock/Pop":                     Rock | Pop,
		"Hip-Hop":                      HipHop,
		"rap metal":                    HipHop | Metal,
		"rapture":                      0,
		"classic rock,hard rock":       Rock,
		"classical,easy listening,pop": Classical | Chill | Pop,
		"R&B":                          Soul,
		"Drum & Bass":                  Electronic,
		"Krautrock":                    Rock,
		"christmas music":              Christmas,
		"Hörspiel":                     Spoken,
	} {
		if got := GenreOf(tags); got != want {
			t.Errorf("%q: %v, want %v", tags, got.Names(), want.Names())
		}
	}

	if !IsChristmas("Last Christmas (Remastered)") || IsChristmas("Summer of 69") {
		t.Error("IsChristmas")
	}

	if g := ParseGenres([]string{"rock", "jazz", "nosuch"}); g != Rock|Jazz || !slices.Equal(g.IDs(), []string{"rock", "jazz"}) {
		t.Errorf("ParseGenres: %v", g.IDs())
	}

	if Rock.gap(Rock) != 0 || Rock.gap(Rock|Pop) >= Rock.gap(Metal) || Rock.gap(Metal) >= Rock.gap(Classical) {
		t.Error("gaps out of order")
	}
}
