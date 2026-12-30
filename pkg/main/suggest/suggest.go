// Package suggest scores titles against what someone likes: a profile of
// genres, decades, people (cast, artists, authors) and companies built
// from weighted seed titles (watched, played, rated, kept). The Library's
// "Suggested for you" row and the admin's suggestions of titles to add use
// it.
package suggest

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Features are what a title is scored by.
type Features struct {
	Genres    []string
	Year      int
	Rating    float64 // 0-10, 0 unknown
	People    []int   // TMDB person ids (movies, series), artist or author ids
	Companies []int   // TMDB company ids
	Language  string  // original language ("en"; "" not known)
}

// Profile is what someone likes, built from seeds (Add).
type Profile struct {
	genres    map[string]float64
	base      map[string]float64 // share of the genre among all titles (SetBase)
	people    map[int]float64
	peopleN   map[int]int // seeds with the person
	companies map[int]float64
	companyN  map[int]int
	decades   map[int]float64
	languages map[string]float64
	names     map[string]string // "p<id>" / "c<id>": a person's or company's name
	weight    float64           // the sum of the seeds' absolute weights
	seeds     int
}

// NewProfile is an empty profile.
func NewProfile() *Profile {
	return &Profile{
		genres:    make(map[string]float64),
		people:    make(map[int]float64),
		peopleN:   make(map[int]int),
		companies: make(map[int]float64),
		companyN:  make(map[int]int),
		decades:   make(map[int]float64),
		languages: make(map[string]float64),
		names:     make(map[string]string),
	}
}

// Seeds is the number of seed titles added.
func (p *Profile) Seeds() int { return p.seeds }

// Add counts a seed title with a weight: positive liked (watched, rated
// well), negative disliked (rated badly).
func (p *Profile) Add(f *Features, w float64) {
	if w == 0 || f == nil {
		return
	}

	p.seeds++

	p.weight += math.Abs(w)

	items := f.Genres
	for itemIndex := range items {
		g := items[itemIndex]

		p.genres[normGenre(g)] += w
	}

	if f.Year > 0 {
		p.decades[f.Year/10*10] += w
	}

	if f.Language != "" {
		p.languages[f.Language] += w
	}

	for idIndex := range f.People {
		p.people[f.People[idIndex]] += w
		p.peopleN[f.People[idIndex]]++
	}

	for idIndex2 := range f.Companies {
		p.companies[f.Companies[idIndex2]] += w
		p.companyN[f.Companies[idIndex2]]++
	}
}

// AddPerson counts a rated person, artist or author by itself: w as for
// Add; it counts like two seeds with them.
func (p *Profile) AddPerson(id int, w float64) {
	p.people[id] += 2 * w
	p.peopleN[id] += 2
}

// Name names a person ("p") or company ("c") for the reasons.
func (p *Profile) Name(kind string, id int, name string) {
	if name != "" {
		p.names[logger.JoinStrings(kind, strconv.Itoa(id))] = name
	}
}

// SetBase sets how common each genre is among all titles (share 0..1), so
// a genre that everything has (Drama) counts less than one the seeds have
// far more often than the rest (Romance).
func (p *Profile) SetBase(all []Features) {
	if len(all) == 0 {
		return
	}

	p.base = make(map[string]float64)
	for allIndex := range all {
		items := all[allIndex].Genres
		for itemIndex := range items {
			g := items[itemIndex]
			p.base[normGenre(g)]++
		}
	}

	for g := range p.base {
		p.base[g] /= float64(len(all))
	}
}

// genrePref is how much the profile prefers a genre: its share among the
// seeds, less half its share among all titles.
func (p *Profile) genrePref(g string) float64 {
	if p.weight == 0 {
		return 0
	}

	return p.genres[g]/p.weight - p.base[g]/2
}

// minSeeds is how many seeds a person or company must be in to count (one
// title says little about liking an actor).
const minSeeds = 2

// TopPeople are the people liked most (ids), at most n.
func (p *Profile) TopPeople(n int) []int { return top(p.people, p.peopleN, n) }

// TopCompanies are the companies liked most (ids), at most n.
func (p *Profile) TopCompanies(n int) []int { return top(p.companies, p.companyN, n) }

func top(w map[int]float64, count map[int]int, n int) []int {
	ids := make([]int, 0, len(w))
	for id, v := range w {
		if v > 0 && count[id] >= minSeeds {
			ids = append(ids, id)
		}
	}

	slices.SortFunc(
		ids,
		func(a, b int) int { return cmp.Or(cmp.Compare(w[b], w[a]), cmp.Compare(a, b)) },
	)

	return ids[:min(n, len(ids))]
}

// TopGenres are the genres preferred most, at most n.
func (p *Profile) TopGenres(n int) []string {
	gs := slices.Collect(maps.Keys(p.genres))

	gs = slices.DeleteFunc(gs, func(g string) bool { return p.genrePref(g) <= 0 })
	slices.SortFunc(gs, func(a, b string) int {
		return cmp.Or(cmp.Compare(p.genrePref(b), p.genrePref(a)), strings.Compare(a, b))
	})

	return gs[:min(n, len(gs))]
}

// Result is a title's score and why.
type Result struct {
	Score   float64
	Reasons []string // genres, people, companies it shares with the profile
}

// The weights of the parts of a score.
const (
	weightGenre   = 2.0
	weightPeople  = 1.2
	weightCompany = 1.0
	weightDecade  = 0.6
	weightRating  = 0.6
	weightLang    = 1.0
)

// Score rates a title against the profile.
func (p *Profile) Score(f *Features) Result {
	var r Result

	if len(f.Genres) > 0 {
		sum := 0.0

		type pref struct {
			name string
			v    float64
		}

		var liked []pref

		items := f.Genres
		for itemIndex := range items {
			g := items[itemIndex]
			v := p.genrePref(normGenre(g))

			sum += v

			if v > 0.1 {
				liked = append(liked, pref{g, v})
			}
		}

		r.Score += weightGenre * sum / math.Sqrt(float64(len(f.Genres)))

		slices.SortFunc(liked, func(a, b pref) int { return cmp.Compare(b.v, a.v) })

		values := liked[:min(2, len(liked))]
		for valueIndex := range values {
			l := values[valueIndex]

			r.Reasons = append(r.Reasons, l.name)
		}
	}

	r.Score += weightPeople * p.shared(f.People, p.people, p.peopleN, "p", &r.Reasons)
	r.Score += weightCompany * p.shared(f.Companies, p.companies, p.companyN, "c", &r.Reasons)

	if f.Year > 0 && p.weight > 0 {
		r.Score += weightDecade * max(p.decades[f.Year/10*10], 0) / p.weight
	}

	// An unknown language counts as half of the most watched one's.
	if lw := p.langWeight(); lw > 0 {
		share := 0.5 * p.langMax() / lw
		if f.Language != "" {
			share = max(p.languages[f.Language], 0) / lw
		}

		r.Score += weightLang * share
	}

	// Above 7.5 a rating says little more (some audiences rate everything
	// high).
	rating := 0.5
	if f.Rating > 0 {
		rating = min(f.Rating, 7.5) / 10
	}

	r.Score += weightRating * rating

	return r
}

func (p *Profile) langWeight() float64 {
	sum := 0.0
	for _, v := range p.languages {
		sum += max(v, 0)
	}

	return sum
}

func (p *Profile) langMax() float64 {
	m := 0.0
	for _, v := range p.languages {
		m = max(m, v)
	}

	return m
}

// shared scores the people or companies a title shares with the profile
// (each up to 1 at three seeds' worth, together up to 2) and names the
// strongest.
func (p *Profile) shared(
	ids []int,
	w map[int]float64,
	count map[int]int,
	kind string,
	reasons *[]string,
) float64 {
	sum, best, bestID := 0.0, 0.0, 0

	for idIndex := range ids {
		if count[ids[idIndex]] < minSeeds {
			continue
		}

		v := min(w[ids[idIndex]]/3, 1)

		sum += v

		if v > best {
			best, bestID = v, ids[idIndex]
		}
	}

	if bestID != 0 && best >= 0.3 {
		if name := p.names[logger.JoinStrings(kind, strconv.Itoa(bestID))]; name != "" {
			*reasons = append(*reasons, name)
		}
	}

	return max(min(sum, 2), -2)
}

func normGenre(g string) string { return strings.ToLower(strings.TrimSpace(g)) }

// SplitGenres splits a genre column ("A, B" or "A,B").
func SplitGenres(s string) []string {
	var out []string

	for g := range strings.SplitSeq(s, ",") {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}

	return out
}

// RatingWeight is a seed weight of a 1-5 star rating: 5 +2.5 ... 1 -1.5.
func RatingWeight(stars int) float64 { return float64(stars) - 2.5 }

// PlayWeight is a seed weight of watching: 1 for once, a little more for
// each repeat, at most 2.
func PlayWeight(plays int) float64 { return min(1+0.25*float64(max(plays-1, 0)), 2) }
