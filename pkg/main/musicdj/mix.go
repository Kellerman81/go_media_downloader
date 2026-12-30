package musicdj

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Song is a song to place in a mix.
type Song struct {
	ID     uint
	Title  string
	Artist string
	Year   int
	Genre  Genre
	Sound
}

// The styles of a mix.
const (
	StyleFlow     = "flow"     // what fits best to the song before
	StyleGenre    = "genre"    // stay in the genre of the first song
	StyleEra      = "era"      // stay in the years of the first song
	StyleBeat     = "beat"     // the same tempo, matching keys
	StyleSound    = "sound"    // songs that sound alike
	StyleContrast = "contrast" // every other song a little different
	StyleSurprise = "surprise" // every fifth song from somewhere else
	StyleBlocks   = "blocks"   // a few songs of a genre, then another
	StyleDecades  = "decades"  // a few songs of a decade, then another
	StyleTimeline = "timeline" // from the oldest song to the newest
)

// Styles are all styles in the order they are offered.
var Styles = []string{
	StyleFlow, StyleGenre, StyleEra, StyleBeat, StyleSound,
	StyleContrast, StyleSurprise, StyleBlocks, StyleDecades, StyleTimeline,
}

// The courses of the energy over a mix.
const (
	CourseSteady = "steady"
	CourseUp     = "up"
	CourseDown   = "down"
	CourseWave   = "wave"
)

// Courses are all courses in the order they are offered.
var Courses = []string{CourseSteady, CourseUp, CourseDown, CourseWave}

const (
	blockSongs    = 5
	surpriseEvery = 5
	waveSongs     = 12
	artistRest    = 6 // songs before an artist may come again
)

// weights say how much each difference of two songs counts.
type weights struct{ tempo, energy, genre, year, key, sound float64 }

var styleWeights = map[string]weights{
	StyleFlow:     {1, 0.8, 0.9, 0.4, 0.3, 0.7},
	StyleGenre:    {0.8, 0.6, 1.5, 0.2, 0.3, 0.6},
	StyleEra:      {0.7, 0.6, 0.6, 1.5, 0.2, 0.5},
	StyleBeat:     {4, 0.5, 0.5, 0.1, 1.5, 0.3},
	StyleSound:    {0.8, 0.8, 0.6, 0.2, 0.2, 3},
	StyleTimeline: {0.8, 0.7, 0.6, 0, 0.3, 0.6},
}

// Options say how to mix.
type Options struct {
	Style  string
	Course string
	Count  int
	Seed   uint64
	// Start is the song the mix follows (it isn't in the mix).
	Start *Song
	// Guests are the songs "contrast" and "surprise" take the different
	// songs from; the pool when empty.
	Guests []Song
}

// Mix picks up to Count songs of the pool and puts them in order. The same
// pool and options give the same mix.
func Mix(pool []Song, opt Options) []Song {
	m := &mixer{opt: opt, rng: rand.New(rand.NewPCG(opt.Seed, 7)), songs: pool}
	m.guests = m.songs

	if len(opt.Guests) > 0 {
		m.guests = opt.Guests
	}

	// The course and the timeline end with the last song there is.
	m.opt.Count = min(opt.Count, len(pool)+len(opt.Guests))

	return m.run()
}

type mixer struct {
	opt      Options
	rng      *rand.Rand
	songs    []Song
	guests   []Song
	used     map[string]bool // songs (by artist and title) and IDs in the mix
	usedID   map[uint]bool
	artists  map[string]int // times in the mix
	out      []Song
	energies []float64
	years    []int
}

func (m *mixer) run() []Song {
	m.used, m.usedID, m.artists = make(map[string]bool), make(map[uint]bool), make(map[string]int)

	for i := range m.songs {
		m.energies = append(m.energies, m.songs[i].Energy)
		if m.songs[i].Year > 0 {
			m.years = append(m.years, m.songs[i].Year)
		}
	}

	slices.Sort(m.energies)
	slices.Sort(m.years)

	if m.opt.Start != nil {
		m.usedID[m.opt.Start.ID] = true
		m.used[songKeyOf(m.opt.Start)] = true
	}

	for len(m.out) < m.opt.Count {
		from := m.songs
		if m.guestTurn() {
			from = m.guests
		}

		next := m.next(from)
		if next == nil {
			break
		}

		m.out = append(m.out, *next)
		m.usedID[next.ID] = true
		m.used[songKeyOf(next)] = true
		m.artists[artistKey(next.Artist)]++
	}

	return m.out
}

// guestTurn reports whether the next song is one of the different ones.
func (m *mixer) guestTurn() bool {
	switch n := len(m.out); m.opt.Style {
	case StyleContrast:
		return n%2 == 1
	case StyleSurprise:
		return n%surpriseEvery == surpriseEvery-1
	}

	return false
}

func (m *mixer) next(from []Song) *Song {
	var best *Song

	bestCost := math.Inf(1)

	for i := range from {
		s := &from[i]
		if m.usedID[s.ID] {
			continue
		}

		if c := m.cost(s) + 0.2*m.rng.Float64(); c < bestCost && !m.used[songKeyOf(s)] {
			best, bestCost = s, c
		}
	}

	return best
}

// cost is how badly a song fits next.
func (m *mixer) cost(s *Song) float64 {
	n := len(m.out)
	total := m.courseCost(s, n) + m.artistCost(s)

	w, ok := styleWeights[m.opt.Style]
	if !ok {
		w = styleWeights[StyleFlow]
	}

	first := m.opt.Start
	if first == nil && n > 0 {
		first = &m.out[0]
	}

	if first == nil {
		if m.opt.Style == StyleTimeline {
			return total + m.yearTarget(s, n)
		}

		// Any song can be the first: the noise decides.
		return total + 2*m.rng.Float64()
	}

	prev := first
	if n > 0 {
		prev = &m.out[n-1]
	}

	switch m.opt.Style {
	case StyleGenre:
		return total + gap(prev, s, w) + 4*first.Genre.gap(s.Genre)

	case StyleEra:
		return total + gap(prev, s, w) + 4*yearGap(first.Year, s.Year)

	case StyleSound:
		return total + gap(prev, s, w) + gap(first, s, w)

	case StyleTimeline:
		return total + gap(prev, s, w) + m.yearTarget(s, n)

	case StyleContrast:
		if m.guestTurn() {
			// A little different from the song before: not the same, not
			// another world. The tempo stays.
			return total + 5*math.Abs(difference(prev, s)-0.35) + tempoGap(prev.BPM, s.BPM) +
				0.5*energyGap(prev, s)
		}

		// The main line goes on from its last song.
		main := prev
		if n > 1 {
			main = &m.out[n-2]
		}

		return total + gap(main, s, w) + 0.3*tempoGap(prev.BPM, s.BPM)

	case StyleSurprise:
		if m.guestTurn() {
			return total + 3*(1-prev.Genre.gap(s.Genre)) + tempoGap(prev.BPM, s.BPM) + energyGap(prev, s)
		}

		if n > 1 && n%surpriseEvery == 0 {
			prev = &m.out[n-2]
		}

		return total + gap(prev, s, w)

	case StyleBlocks, StyleDecades:
		return total + gap(prev, s, w) + m.blockCost(s, n)
	}

	return total + gap(prev, s, w)
}

// blockCost keeps the songs of a block together and makes the next block
// another one.
func (m *mixer) blockCost(s *Song, n int) float64 {
	if n == 0 {
		return 0
	}

	apart := func(o *Song) float64 {
		if m.opt.Style == StyleBlocks {
			return o.Genre.gap(s.Genre)
		}

		if o.Year == 0 || s.Year == 0 {
			return 0.5
		}

		return min(math.Abs(float64(o.Year/10-s.Year/10)), 1)
	}

	if n%blockSongs != 0 {
		return 5 * apart(&m.out[n-n%blockSongs])
	}

	return 5 * (1 - min(apart(&m.out[n-blockSongs])*2, 1))
}

// yearTarget is how far the song is from the year the timeline has reached.
func (m *mixer) yearTarget(s *Song, n int) float64 {
	if s.Year == 0 || len(m.years) == 0 {
		return 5
	}

	at := float64(n) / float64(max(m.opt.Count-1, 1))
	year := m.years[int(min(at, 1)*float64(len(m.years)-1))]

	return min(math.Abs(float64(s.Year-year))*0.8, 8)
}

func (m *mixer) courseCost(s *Song, n int) float64 {
	at := float64(n) / float64(max(m.opt.Count-1, 1))

	var share float64

	switch m.opt.Course {
	case CourseUp:
		share = 0.05 + 0.9*at
	case CourseDown:
		share = 0.95 - 0.9*at
	case CourseWave:
		share = 0.5 - 0.42*math.Cos(2*math.Pi*float64(n)/waveSongs)
	default:
		if m.opt.Start != nil {
			return 0.8 * energyGap(m.opt.Start, s)
		}

		if n == 0 {
			// Not from the edges: there is little to go on with.
			share = 0.5
		} else {
			return 0.8 * energyGap(&m.out[0], s)
		}
	}

	target := m.energies[int(min(max(share, 0), 1)*float64(len(m.energies)-1))]

	return 3 * min(math.Abs(s.Energy-target)/40, 1)
}

func (m *mixer) artistCost(s *Song) float64 {
	a := artistKey(s.Artist)
	if a == "" {
		return 0
	}

	c := 0.25 * float64(m.artists[a])

	for i := max(0, len(m.out)-artistRest); i < len(m.out); i++ {
		if artistKey(m.out[i].Artist) == a {
			return c + 10
		}
	}

	if len(m.out) < artistRest && m.opt.Start != nil && artistKey(m.opt.Start.Artist) == a {
		return c + 1
	}

	return c
}

// gap is the weighted difference of two songs that follow each other.
func gap(a, b *Song, w weights) float64 {
	return w.tempo*tempoGap(a.BPM, b.BPM) + w.energy*energyGap(a, b) + w.genre*a.Genre.gap(b.Genre) +
		w.year*yearGap(a.Year, b.Year) + w.key*keyGap(a.Key, b.Key) + w.sound*soundGap(a, b)
}

// difference is how different two songs are in kind, 0 to 1.
func difference(a, b *Song) float64 {
	return (2*a.Genre.gap(b.Genre) + yearGap(a.Year, b.Year) + 2*soundGap(a, b)) / 5
}

// tempoGap is 0 for the same tempo and 1 from 20% apart; half and double
// the tempo go together too.
func tempoGap(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 0.5
	}

	octaves := math.Abs(math.Log2(a / b))
	octaves = min(octaves, math.Abs(octaves-1)+0.05)

	return min(octaves/0.263, 1)
}

func energyGap(a, b *Song) float64 { return min(math.Abs(a.Energy-b.Energy)/40, 1) }

func yearGap(a, b int) float64 {
	if a == 0 || b == 0 {
		return 0.5
	}

	return min(math.Abs(float64(a-b))/15, 1)
}

// keyGap is the distance on the circle of fifths: a key goes with its
// neighbours and its relative minor or major.
func keyGap(a, b int) float64 {
	if a < 0 || b < 0 {
		return 0.5
	}

	place := func(k int) int {
		if k >= 12 {
			k += 3 // the relative major
		}

		return k % 12 * 7 % 12
	}

	steps := place(a) - place(b)
	if steps < 0 {
		steps = -steps
	}

	return max(0, float64(min(steps, 12-steps)-1)) / 5
}

func soundGap(a, b *Song) float64 {
	var sum float64

	for i := range a.Profile {
		d := float64(a.Profile[i]) - float64(b.Profile[i])

		sum += d * d
	}

	return min(math.Sqrt(sum/ProfileSize)/40, 1)
}

func artistKey(s string) string {
	s = strings.ToLower(s)

	for _, sep := range [...]string{" feat", " ft.", " & ", " vs", ";", "/", ", "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}

	if s = strings.TrimSpace(s); strings.HasPrefix(s, "various") {
		return ""
	}

	return s
}

// songKeyOf is the same for the same song on several albums, also with
// "(Radio Edit)" and the like.
func songKeyOf(s *Song) string {
	title := strings.ToLower(s.Title)
	if i := strings.IndexAny(title, "(["); i > 0 {
		title = title[:i]
	}

	return logger.JoinStrings(artistKey(s.Artist), "\x00", strings.TrimSpace(title))
}
