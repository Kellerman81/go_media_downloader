package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// The catalog: invented movies and series with the same ids at every
// service (IMDb, TMDB, TheTVDB, TVmaze, Trakt), so lists, metadata,
// searches and downloads fit together. The ids lie in ranges no real
// title uses (tt77..., 77xxxx; the screenshot demo has tt88 and tt99).

type movie struct {
	IMDb    string
	TMDB    int
	Trakt   int
	Title   string
	Year    int
	Date    string // release date
	Runtime int
	Genres  []string
	Plot    string
	Rating  float64
	Votes   int
	Lang    string
}

type series struct {
	IMDb    string
	TMDB    int
	TVDB    int
	TVmaze  int
	Trakt   int
	Title   string
	Year    int
	Network string
	Status  string // Continuing, Ended
	Genres  []string
	Plot    string
	Rating  float64
	Lang    string
	Seasons []int // episodes per season
}

type episode struct {
	Serie   *series
	Season  int
	Episode int
	ID      int // TVDB/TMDB/TVmaze episode id
	Title   string
	Aired   string
}

var movies = []*movie{
	{IMDb: "tt7700001", TMDB: 770001, Trakt: 770001, Title: "The Mock Heist", Year: 2021, Date: "2021-06-11", Runtime: 118,
		Genres: []string{"Action", "Crime"}, Plot: "A crew of testers breaks into a server that answers every request.", Rating: 7.4, Votes: 15400, Lang: "en"},
	{IMDb: "tt7700002", TMDB: 770002, Trakt: 770002, Title: "Placeholder Dreams", Year: 2023, Date: "2023-03-03", Runtime: 96,
		Genres: []string{"Drama", "Romance"}, Plot: "Two placeholders fall in love before the real content arrives.", Rating: 6.8, Votes: 4200, Lang: "en"},
	{IMDb: "tt7700003", TMDB: 770003, Trakt: 770003, Title: "Stub Runner", Year: 2024, Date: "2024-10-18", Runtime: 131,
		Genres: []string{"Science Fiction", "Thriller"}, Plot: "In 2049 a stub hunts the functions that were never implemented.", Rating: 8.1, Votes: 51200, Lang: "en"},
	{IMDb: "tt7700004", TMDB: 770004, Trakt: 770004, Title: "Der Testlauf", Year: 2022, Date: "2022-09-01", Runtime: 104,
		Genres: []string{"Comedy"}, Plot: "Ein Team testet ein System, das nur so tut als ob.", Rating: 6.5, Votes: 1800, Lang: "de"},
	{IMDb: "tt7700005", TMDB: 770005, Trakt: 770005, Title: "Fixture of the Future", Year: 2026, Date: "2026-12-24", Runtime: 0,
		Genres: []string{"Adventure", "Family"}, Plot: "An upcoming release that isn't out yet.", Rating: 0, Votes: 0, Lang: "en"},
}

var seriesList = []*series{
	{IMDb: "tt7700101", TMDB: 770101, TVDB: 770101, TVmaze: 770101, Trakt: 770101, Title: "Mockville", Year: 2020,
		Network: "MockNet", Status: "Continuing", Genres: []string{"Drama", "Mystery"},
		Plot: "In a small town every answer is prepared in advance.", Rating: 8.3, Lang: "en", Seasons: []int{6, 6, 4}},
	{IMDb: "tt7700102", TMDB: 770102, TVDB: 770102, TVmaze: 770102, Trakt: 770102, Title: "Breaking Stubs", Year: 2018,
		Network: "Fake TV", Status: "Ended", Genres: []string{"Crime", "Drama"},
		Plot: "A teacher turns to writing unit tests.", Rating: 9.1, Lang: "en", Seasons: []int{7, 8}},
	{IMDb: "tt7700103", TMDB: 770103, TVDB: 770103, TVmaze: 770103, Trakt: 770103, Title: "Die Attrappe", Year: 2025,
		Network: "Mock1", Status: "Continuing", Genres: []string{"Comedy"},
		Plot: "Eine Büro-Serie über eine Attrappe, die niemand bemerkt.", Rating: 7.0, Lang: "de", Seasons: []int{8}},
}

// episodes are a series' episodes, numbered and dated in order: weekly
// from January of its first year, a season a year; the last season of a
// continuing series runs into the coming weeks.
func (s *series) episodes() []episode {
	var out []episode

	for si, n := range s.Seasons {
		for e := 1; e <= n; e++ {
			year := s.Year + si
			day := 7 * (e - 1)
			aired := fmt.Sprintf("%d-%02d-%02d", year, 1+day/28, 1+day%28)

			if s.Status == "Continuing" && si == len(s.Seasons)-1 {
				aired = upcomingDate(e - n/2)
			}

			out = append(out, episode{
				Serie: s, Season: si + 1, Episode: e,
				ID:    s.TVDB*100 + (si+1)*20 + e,
				Title: fmt.Sprintf("%s %d.%d", episodeWords[(si*7+e)%len(episodeWords)], si+1, e),
				Aired: aired,
			})
		}
	}

	return out
}

var episodeWords = []string{"Pilot", "The Stub", "Mocking Bird", "Null Pointer", "Race Condition", "Fixture", "Teardown", "Assert", "The Fake", "Retry"}

func (s *series) episode(season, ep int) *episode {
	for _, e := range s.episodes() {
		if e.Season == season && e.Episode == ep {
			return &e
		}
	}

	return nil
}

func movieBy(f func(*movie) bool) *movie {
	for _, m := range movies {
		if f(m) {
			return m
		}
	}

	return nil
}

func seriesBy(f func(*series) bool) *series {
	for _, s := range seriesList {
		if f(s) {
			return s
		}
	}

	return nil
}

func movieByIMDb(id string) *movie {
	id = imdbID(id)

	return movieBy(func(m *movie) bool { return m.IMDb == id })
}

func seriesByIMDb(id string) *series {
	id = imdbID(id)

	return seriesBy(func(s *series) bool { return s.IMDb == id })
}

func movieByID(id int) *movie {
	return movieBy(func(m *movie) bool { return m.TMDB == id || m.Trakt == id })
}

func seriesByID(id int) *series {
	return seriesBy(func(s *series) bool { return s.TMDB == id || s.TVDB == id || s.TVmaze == id || s.Trakt == id })
}

// imdbID normalises "7700001" and "tt7700001" to "tt7700001".
func imdbID(id string) string {
	id = strings.TrimSpace(strings.ToLower(id))
	if id != "" && !strings.HasPrefix(id, "tt") {
		id = "tt" + strings.TrimLeft(id, "0")
		if len(id) < 9 {
			id = "tt" + strings.Repeat("0", 9-len(id)) + id[2:]
		}
	}

	return id
}

// matches reports whether a search text fits a title: every word of the
// query in the title (case ignored).
func matches(title, query string) bool {
	t := strings.ToLower(title)

	for _, w := range strings.Fields(strings.ToLower(query)) {
		w = strings.Trim(w, `"'.,:-()`)
		if w == "" {
			continue
		}

		if _, err := strconv.Atoi(w); err == nil && len(w) == 4 {
			continue // a year
		}

		if !strings.Contains(t, w) {
			return false
		}
	}

	return true
}

// dotted is a release-style name: "The Mock Heist" -> "The.Mock.Heist".
func dotted(title string) string {
	r := strings.NewReplacer(" ", ".", ":", "", "'", "", ",", "", "&", "and", "/", "")

	return r.Replace(title)
}

func itoa(i int) string { return strconv.Itoa(i) }

func unescape(s string) string {
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}

	return s
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))

	return n
}

// upcomingDate is the date weeks from now (negative: in the past).
func upcomingDate(weeks int) string {
	return nowFunc().AddDate(0, 0, 7*weeks).Format("2006-01-02")
}
