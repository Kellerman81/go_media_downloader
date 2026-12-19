package suggest

import (
	"slices"
	"testing"
)

// TestProfileScore: a profile of romance titles with one actor prefers an
// unseen romance with that actor over a horror film, says why, and a badly
// rated genre counts against a title.
func TestProfileScore(t *testing.T) {
	p := NewProfile()
	p.Name("p", 7, "Lacey Chabert")
	p.Name("c", 3, "Crown Media")

	for range 4 {
		p.Add(
			&Features{
				Genres:    []string{"Romance", "Drama"},
				Year:      2015,
				People:    []int{7},
				Companies: []int{3},
			},
			1,
		)
	}

	p.Add(&Features{Genres: []string{"Horror"}, Year: 1985}, RatingWeight(1))

	// Drama is everywhere, Romance isn't.
	p.SetBase([]Features{
		{
			Genres: []string{"Drama"},
		},
		{Genres: []string{"Drama"}},
		{Genres: []string{"Drama", "Romance"}},
		{Genres: []string{"Horror"}},
	})

	romance := p.Score(
		&Features{
			Genres:    []string{"Romance"},
			Year:      2019,
			People:    []int{7},
			Companies: []int{3},
			Rating:    6,
		},
	)
	drama := p.Score(&Features{Genres: []string{"Drama"}, Year: 2019, Rating: 6})
	horror := p.Score(&Features{Genres: []string{"Horror"}, Year: 1985, Rating: 6})

	if romance.Score <= drama.Score || drama.Score <= horror.Score {
		t.Fatalf(
			"order: romance %.2f, drama %.2f, horror %.2f",
			romance.Score,
			drama.Score,
			horror.Score,
		)
	}

	wants := []string{"Romance", "Lacey Chabert", "Crown Media"}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !slices.Contains(romance.Reasons, want) {
			t.Errorf("reasons %v lack %s", romance.Reasons, want)
		}
	}

	if got := p.TopGenres(2); len(got) == 0 || got[0] != "romance" {
		t.Errorf("top genres: %v", got)
	}

	if got := p.TopPeople(3); !slices.Equal(got, []int{7}) {
		t.Errorf("top people: %v", got)
	}
}

// TestProfileOneTitlePerson: a person in one seed only doesn't count; a
// rated person does.
func TestProfileOneTitlePerson(t *testing.T) {
	p := NewProfile()
	p.Add(&Features{Genres: []string{"Comedy"}, People: []int{1}}, 1)
	p.Add(&Features{Genres: []string{"Comedy"}}, 1)

	if len(p.TopPeople(5)) != 0 {
		t.Fatalf("one-title person counted: %v", p.TopPeople(5))
	}

	p.AddPerson(2, RatingWeight(5))

	if got := p.TopPeople(5); !slices.Equal(got, []int{2}) {
		t.Fatalf("rated person: %v", got)
	}
}

func TestWeights(t *testing.T) {
	if RatingWeight(5) <= RatingWeight(4) || RatingWeight(2) >= 0 {
		t.Errorf("rating weights")
	}

	if PlayWeight(1) != 1 || PlayWeight(100) != 2 {
		t.Errorf("play weights: %v %v", PlayWeight(1), PlayWeight(100))
	}

	if got := SplitGenres(
		"Drama, Romance,,TV Movie",
	); !slices.Equal(
		got,
		[]string{"Drama", "Romance", "TV Movie"},
	) {
		t.Errorf("split: %v", got)
	}
}

// TestProfileLanguage: the language watched most scores best, an unknown
// one in between, another one least.
func TestProfileLanguage(t *testing.T) {
	p := NewProfile()
	for range 3 {
		p.Add(&Features{Genres: []string{"Romance"}, Language: "en"}, 1)
	}

	en := p.Score(&Features{Genres: []string{"Romance"}, Language: Language("EN")}).Score
	unknown := p.Score(&Features{Genres: []string{"Romance"}}).Score
	hi := p.Score(&Features{Genres: []string{"Romance"}, Language: "hi"}).Score

	if en <= unknown || unknown <= hi {
		t.Fatalf("en %.2f, unknown %.2f, hi %.2f", en, unknown, hi)
	}
}
