package musicdj

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func testPool(genres ...Genre) []Song {
	rng := rand.New(rand.NewPCG(3, 4))
	pool := make([]Song, 1500)

	for i := range pool {
		pool[i] = Song{
			ID: uint(i + 1), Title: fmt.Sprint("Song ", i), Artist: fmt.Sprint("Artist ", i%200),
			Year: 1960 + rng.IntN(60), Genre: genres[rng.IntN(len(genres))],
			Sound: Sound{BPM: 70 + 90*rng.Float64(), Energy: 100 * rng.Float64(), Key: rng.IntN(24)},
		}
		for p := range pool[i].Profile {
			pool[i].Profile[p] = byte(100 + rng.IntN(60))
		}
	}

	return pool
}

// meanStep is the mean of a gap between neighbours.
func meanStep(songs []Song, step int, f func(a, b *Song) float64) float64 {
	var sum float64
	for i := step; i < len(songs); i++ {
		sum += f(&songs[i-step], &songs[i])
	}

	return sum / float64(len(songs)-step)
}

func TestMixStyles(t *testing.T) {
	pool := testPool(Rock, Pop, Metal, Jazz, Classical, Rock|Pop)
	tempo := func(a, b *Song) float64 { return tempoGap(a.BPM, b.BPM) }
	genre := func(a, b *Song) float64 { return a.Genre.gap(b.Genre) }
	mix := func(style, course string) []Song {
		songs := Mix(pool, Options{Style: style, Course: course, Count: 60, Seed: 5})
		if len(songs) != 60 {
			t.Fatalf("%s: %d songs", style, len(songs))
		}

		seen := map[uint]bool{}

		for i := range songs {
			if seen[songs[i].ID] {
				t.Fatalf("%s: song %d twice", style, songs[i].ID)
			}

			seen[songs[i].ID] = true

			for back := 1; back <= artistRest && back <= i; back++ {
				if songs[i].Artist == songs[i-back].Artist {
					t.Fatalf("%s: %s again after %d songs", style, songs[i].Artist, back)
				}
			}
		}

		return songs
	}

	shuffled := meanStep(pool, 1, tempo)

	for _, style := range Styles {
		songs := mix(style, CourseSteady)
		if got := meanStep(songs, 1, tempo); got > shuffled/2 {
			t.Errorf("%s: tempo steps %.2f, a shuffle has %.2f", style, got, shuffled)
		}

		switch style {
		case StyleGenre:
			for i := range songs {
				if songs[0].Genre.gap(songs[i].Genre) > 0.2 {
					t.Errorf("genre: %v after %v", songs[i].Genre.Names(), songs[0].Genre.Names())
				}
			}

		case StyleEra:
			for i := range songs {
				if d := songs[i].Year - songs[0].Year; d < -6 || d > 6 {
					t.Errorf("era: %d in a mix of %d", songs[i].Year, songs[0].Year)
				}
			}

		case StyleBeat:
			if got := meanStep(songs, 1, tempo); got > 0.08 {
				t.Errorf("beat: tempo steps %.2f", got)
			}

		case StyleContrast:
			// The neighbour differs, the next but one goes on.
			near, main := meanStep(songs, 1, difference), meanStep(songs[:59], 2, genre)
			if near < 0.2 || near > 0.5 || main > 0.35 {
				t.Errorf("contrast: neighbours %.2f, main line %.2f", near, main)
			}

		case StyleSurprise:
			for i := surpriseEvery - 1; i < len(songs); i += surpriseEvery {
				if songs[i].Genre.gap(songs[i-1].Genre) < 0.5 {
					t.Errorf("surprise %d is no surprise", i)
				}
			}

		case StyleBlocks:
			for i := range songs {
				same := songs[i].Genre.gap(songs[i-i%blockSongs].Genre) <= 0.25
				if !same || i >= blockSongs && i%blockSongs == 0 && songs[i].Genre.gap(songs[i-1].Genre) < 0.5 {
					t.Errorf("blocks: song %d %v", i, songs[i].Genre.Names())
				}
			}

		case StyleDecades:
			for i := range songs {
				if songs[i].Year/10 != songs[i-i%blockSongs].Year/10 {
					t.Errorf("decades: song %d of %d", i, songs[i].Year)
				}
			}

		case StyleTimeline:
			if songs[0].Year > 1964 || songs[59].Year < 2015 ||
				!slices.IsSortedFunc([]int{songs[0].Year, songs[20].Year, songs[40].Year, songs[59].Year}, func(a, b int) int { return a - b }) {
				t.Errorf("timeline: %d %d %d %d", songs[0].Year, songs[20].Year, songs[40].Year, songs[59].Year)
			}
		}
	}

	up, down := mix(StyleFlow, CourseUp), mix(StyleFlow, CourseDown)
	if up[0].Energy > 30 || up[59].Energy < 70 || down[0].Energy < 70 || down[59].Energy > 30 {
		t.Errorf("courses: up %.0f-%.0f, down %.0f-%.0f", up[0].Energy, up[59].Energy, down[0].Energy, down[59].Energy)
	}

	if again := mix(StyleFlow, CourseUp); again[7].ID != up[7].ID || again[59].ID != up[59].ID {
		t.Error("the same options give another mix")
	}
}

func TestMix(t *testing.T) {
	pool := []Song{
		{ID: 1, Title: "Song", Artist: "A", Sound: Sound{BPM: 120}},
		{ID: 2, Title: "Song (Radio Edit)", Artist: "A feat. B", Sound: Sound{BPM: 120}}, // the same song
		{ID: 3, Title: "Other", Artist: "Various Artists", Sound: Sound{BPM: 60}},
	}
	if songs := Mix(pool, Options{Count: 10, Seed: 1}); len(songs) != 2 {
		t.Errorf("a song twice or one missing: %+v", songs)
	}

	if songs := Mix(pool, Options{Style: StyleSound, Count: 10, Start: &pool[0]}); len(songs) != 1 || songs[0].ID != 3 {
		t.Errorf("similar songs hold the song itself: %+v", songs)
	}

	// Fewer songs than asked for: the timeline still reaches the last year.
	years := testPool(Rock)[:30]
	if songs := Mix(years, Options{Style: StyleTimeline, Count: 200, Seed: 1}); len(songs) != 30 ||
		songs[29].Year-songs[0].Year < 45 {
		t.Errorf("short timeline: %d songs, %d to %d", len(songs), songs[0].Year, songs[len(songs)-1].Year)
	}

	if songs := Mix(nil, Options{Count: 10}); len(songs) != 0 {
		t.Errorf("no pool: %+v", songs)
	}

	// Half the tempo goes together, neighbours on the circle of fifths too.
	if g := tempoGap(140, 70); g > 0.25 || tempoGap(100, 125) != 1 {
		t.Errorf("tempo gaps: %v", g)
	}

	if keyGap(0, 7) != 0 || keyGap(0, 21) != 0 || math.Abs(keyGap(0, 6)-1) > 0.01 { // C-G, C-Am, C-F#
		t.Errorf("key gaps: %v %v %v", keyGap(0, 7), keyGap(0, 21), keyGap(0, 6))
	}
}
