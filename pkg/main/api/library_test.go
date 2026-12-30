package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

func libraryTestData(t *testing.T) {
	t.Helper()

	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN"), Series: mediaGroup("X")})

	q := []string{
		"insert into dbseries (id, seriename, overview) values (1, 'Site Show', 'Show plot')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'X List')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title, season, episode) values (1, 1, 'S01E01', 'Pilot', '1', '1')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing) values (1, 1, 1, 1, 1)",
	}

	for iteration := 1; iteration <= 50; iteration++ {
		q = append(
			q,
			fmt.Sprintf(
				"insert into dbmovies (id, title, year, overview) values (%d, 'Movie %02d', %d, 'Plot %d')",
				iteration,
				iteration,
				2000+iteration,
				iteration,
			),
			fmt.Sprintf(
				"insert into movies (id, dbmovie_id, listname, missing) values (%d, %d, 'EN List', %d)",
				iteration,
				iteration,
				iteration%2,
			),
		)
	}

	for queryIndex := range q {
		s := q[queryIndex]
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}
}

func libGet(t *testing.T, h gin.HandlerFunc, query string) (int, string) {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asAdmin(c)
	c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
	h(c)

	return w.Code, plain(w.Body.String())
}

func TestLibraryGrid(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	groups := libraryGroups()
	if len(groups) != 2 || groups[0].Name != "movie_EN" || groups[1].Name != "serie_X" {
		t.Fatalf("groups = %+v", groups)
	}

	// Without a filter only downloaded entries show; none are here.
	if _, out := libGet(
		t,
		HandleLibraryGrid,
		"group=movie_EN",
	); !strings.Contains(
		out,
		"Nothing found",
	) {
		t.Errorf("default filter isn't downloaded:\n%.300s", out)
	}

	// The default page size (100) holds all 50; so does "all".
	sizes := []string{"", "&size=all"}
	for sizeIndex := range sizes {
		size := sizes[sizeIndex]
		if _, out := libGet(
			t,
			HandleLibraryGrid,
			"group=movie_EN&filter=all"+size,
		); strings.Count(out, `class="lib-card"`) != 50 ||
			strings.Contains(out, "Page 1 of") ||
			!strings.Contains(out, `id="libPageSize"`) {
			t.Errorf("one page%s: %d cards", size, strings.Count(out, `class="lib-card"`))
		}
	}

	_, out := libGet(t, HandleLibraryGrid, "group=movie_EN&filter=all&size=48")
	if !strings.Contains(out, "50 entries") || strings.Count(out, `class="lib-card"`) != 48 ||
		!strings.Contains(
			out,
			"Page 1 of 2",
		) || !strings.Contains(out, `src="/library/cover/movie/1"`) {
		t.Errorf("first page:\n%.600s", out)
	}

	_, out = libGet(t, HandleLibraryGrid, "group=movie_EN&filter=all&page=2&sort=year&size=48")
	if strings.Count(out, `class="lib-card"`) != 2 || !strings.Contains(out, "Movie 02") {
		t.Errorf("second page by year lacks the oldest movies")
	}

	_, out = libGet(
		t,
		HandleLibraryGrid,
		"group=movie_EN&q="+url.QueryEscape(`"Movie 1"`)+"&filter=missing&view=list",
	)
	// Movie 11, 13, 15, 17, 19 match the phrase and are missing (odd ids); titles are zero-padded.
	if !strings.Contains(out, "5 entries") || !strings.Contains(out, "Plot 11") ||
		strings.Contains(out, "Movie 12") {
		t.Errorf("search + filter + list:\n%.600s", out)
	}

	// Search syntax: words all match, | and OR are alternatives, -excludes.
	for search, want := range map[string]string{
		`Movie 1`:                       "14 entries", // "Movie" and "1": 01, 10-19, 21, 31, 41
		`"Movie 07" | "Movie 09"`:       "2 entries",
		`"Movie 07" OR "Movie 09" OR x`: "2 entries",
		`Movie & 07 | Movie AND 09`:     "2 entries",
		`"Movie 1" -"Movie 11"`:         "9 entries",
		`-Movie`:                        "Nothing found",
	} {
		if _, out := libGet(
			t,
			HandleLibraryGrid,
			"group=movie_EN&filter=all&q="+url.QueryEscape(search),
		); !strings.Contains(
			out,
			want,
		) {
			t.Errorf("search %s: want %q in\n%.300s", search, want, out)
		}
	}

	// Covers with descriptions: the overview under each cover.
	_, out = libGet(t, HandleLibraryGrid, "group=movie_EN&filter=all&view=cards&q=Movie+07")
	if !strings.Contains(out, `class="lib-grid lib-desc"`) ||
		!strings.Contains(out, `<p class="lib-overview">Plot 7</p>`) ||
		!strings.Contains(out, "2007") {
		t.Errorf("cards view:\n%.600s", out)
	}

	// The plot is searched too ("Plot 3" is movie 03's overview).
	if _, out = libGet(
		t,
		HandleLibraryGrid,
		"group=movie_EN&filter=all&q=Plot+3",
	); !strings.Contains(out, "Movie 03") ||
		strings.Contains(out, "Movie 04") {
		t.Errorf("plot search:\n%.400s", out)
	}

	_, out = libGet(t, HandleLibraryGrid, "group=serie_X&filter=missing")
	if !strings.Contains(out, "1 entries") || !strings.Contains(out, "Site Show") {
		t.Errorf("series missing filter:\n%.400s", out)
	}

	if _, out = libGet(
		t,
		HandleLibraryGrid,
		"group=nope",
	); !strings.Contains(
		out,
		"Unknown media group",
	) {
		t.Errorf("unknown group: %s", out)
	}
}

func TestLibraryRandom(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	// Only odd movies are missing; every pick must match the filter.
	for range 20 {
		code, body := libGet(t, HandleLibraryRandom, "group=movie_EN&filter=missing")

		var got struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
		}

		if err := json.Unmarshal(
			[]byte(body),
			&got,
		); err != nil || code != http.StatusOK || got.Type != "movie" ||
			got.ID%2 != 1 {
			t.Fatalf("random missing movie: %d %s", code, body)
		}
	}

	if code, _ := libGet(
		t,
		HandleLibraryRandom,
		"group=movie_EN&filter=have",
	); code != http.StatusNotFound {
		t.Errorf("nothing downloaded, got %d", code)
	}

	if code, _ := libGet(t, HandleLibraryRandom, "group=nope"); code != http.StatusNotFound {
		t.Errorf("unknown group, got %d", code)
	}
}

func TestLibrarySorts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	items := []string{
		"insert into movie_histories (movie_id, dbmovie_id, title, downloaded_at) values (7, 7, 'a', '2026-01-01'), (9, 9, 'b', '2026-03-01'), (7, 7, 'c', '2026-02-01')",
		"insert into movie_files (movie_id, dbmovie_id, location, created_at) values (12, 12, '/x/12.mkv', '2026-05-01'), (3, 3, '/x/3.mkv', '2026-04-01')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	titles := func(query string) []string {
		_, out := libGet(t, HandleLibraryGrid, query)

		var got []string
		parts := strings.Split(out, `class="lib-title text-truncate" title="`)[1:]
		for partIndex := range parts {
			part := parts[partIndex]
			got = append(got, part[:strings.Index(part, `"`)])
		}

		return got
	}

	// Newest download first, entries without one at the end.
	if got := titles(
		"group=movie_EN&filter=all&sort=downloaded",
	); len(got) < 3 || got[0] != "Movie 09" ||
		got[1] != "Movie 07" {
		t.Errorf("by download: %v", got[:min(3, len(got))])
	}

	if got := titles(
		"group=movie_EN&filter=all&sort=filed",
	); len(got) < 2 || got[0] != "Movie 12" ||
		got[1] != "Movie 03" {
		t.Errorf("by file: %v", got[:min(3, len(got))])
	}

	// Random: a seed gives a stable order, and the pages hold every entry once.
	seen := map[string]bool{}
	pages := []string{"1", "2"}
	for pageIndex := range pages {
		page := pages[pageIndex]
		values := titles("group=movie_EN&filter=all&sort=random&seed=4242&size=30&page=" + page)
		for valueIndex := range values {
			title := values[valueIndex]
			if seen[title] {
				t.Errorf("%s on two pages", title)
			}

			seen[title] = true
		}
	}

	if len(seen) != 50 {
		t.Errorf("random pages show %d of 50 entries", len(seen))
	}

	// A page past the end shows the last one.
	if got := titles(
		"group=movie_EN&filter=all&sort=random&seed=4242&size=30&page=9",
	); len(
		got,
	) != 20 {
		t.Errorf("page past the end: %d entries", len(got))
	}

	a, b := titles(
		"group=movie_EN&filter=all&sort=random&seed=1",
	), titles(
		"group=movie_EN&filter=all&sort=random&seed=2",
	)
	if logger.JoinStringsSep(a, ",") == logger.JoinStringsSep(b, ",") ||
		logger.JoinStringsSep(
			a,
			",",
		) != logger.JoinStringsSep(
			titles("group=movie_EN&filter=all&sort=random&seed=1"),
			",",
		) {
		t.Error("random order doesn't follow the seed")
	}

	// The series grid still knows missing and downloaded (grouped joins).
	if err := database.ExecNErr(
		"insert into serie_episode_files (serie_id, serie_episode_id, location) values (1, 1, '/x/e.mkv')",
	); err != nil {
		t.Fatal(err)
	}

	if _, out := libGet(
		t,
		HandleLibraryGrid,
		"group=serie_X&filter=have",
	); !strings.Contains(out, "Site Show") ||
		!strings.Contains(out, "Missing") {
		t.Errorf("series downloaded + missing:\n%.400s", out)
	}
}

func TestLibraryExtraFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	items := []string{
		"update dbmovies set genres = 'Action, Horror' where id in (3, 5)",
		"update dbmovies set genres = 'Horror' where id = 8",
		"update dbmovies set genres = 'Comedy,Action' where id = 9",
		"update dbmovies set overview = '' where id = 10",
		"update dbmovies set vote_average = id where id <= 10",
		"update dbmovies set vote_average = 0 where id > 10",
		"update dbmovies set vote_average = '6,5' where id = 6", // stored as text with a comma
		"insert into movie_files (movie_id, dbmovie_id, location, resolution_id) values (5, 5, '/x/5.mkv', 6), (8, 8, '/x/8.mkv', 5)",
		"insert into media_cast (kind, db_id, position, person_id, name) values ('movie', 3, 0, 1, 'Ann Actor'), " +
			"('movie', 9, 0, 1, 'Ann Actor'), ('movie', 5, 0, 2, 'Ben B')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	count := func(query string) string {
		_, out := libGet(t, HandleLibraryGrid, "group=movie_EN&filter=all&"+query)
		if strings.Contains(out, "Nothing found") {
			return "0"
		}

		return out[strings.Index(out, `mb-2">`)+6 : strings.Index(out, " entries")]
	}

	for query, want := range map[string]string{
		"genre=Horror":          "3",
		"genre=Action":          "3", // "Action, Horror" and "Comedy,Action"
		"genre=Act":             "0", // whole genres only
		"genre=Comedy%2CHorror": "4", // several: any of them
		// The advanced filters (the exports'): several values are alternatives.
		"years=2010-2014%2C2018":           "6",
		"years=-2002":                      "2",
		"people=ann+actor%7CBen+B":         "3",
		"folders=%2Fx":                     "2",
		"folders=%2Fx%2F&years=2008":       "1",
		"people=Ann+Actor&genre=Comedy":    "1", // movie 9
		"genre=Horror&year_from=2006":      "1", // movie 8 (2008)
		"year_from=2010&year_to=2019":      "10",
		"res=6":                            "1",
		"res=6%2C5":                        "2", // several: any of them
		"res=5%2Cx%2C-1":                   "1", // junk left out
		"list=EN+List":                     "50",
		"list=Other":                       "50", // not a list of the group: ignored
		"filter=incomplete&year_from=2010": "1",
		// Rating range (vote_average = id for movies 1-10, the rest unrated).
		"rating_from=5.5&rating_to=9": "4",  // 6-9
		"rating_from=5%2C5":           "5",  // decimal comma: 6-10
		"rating_to=3":                 "3",  // 1-3, not the unrated ones
		"rating_from=x&rating_to=11":  "50", // junk ignored
	} {
		q := query
		if strings.HasPrefix(q, "filter=incomplete") {
			_, out := libGet(t, HandleLibraryGrid, "group=movie_EN&"+q)
			if !strings.Contains(out, "1 entries") || !strings.Contains(out, "Movie 10") {
				t.Errorf("%s:\n%.300s", q, out)
			}

			continue
		}

		if got := count(q); got != want {
			t.Errorf("%s: %s entries, want %s", q, got, want)
		}
	}

	// Several lists: entries of any of them; one not of the group is left out.
	if err := database.ExecNErr(
		"update movies set listname = 'Second List' where id in (1, 2)",
	); err != nil {
		t.Fatal(err)
	}

	two := *libGroupByName("movie_EN")
	two.Lists = []string{"EN List", "Second List"}

	inLists := func(lists string) int {
		where, args := libWhere(&two, libQuery{Group: "movie_EN", Filter: "all", List: lists})

		return len(database.GetrowsN[int](
			false,
			100,
			"SELECT id FROM (SELECT "+two.Kind.Select+" FROM "+two.Kind.From+") e WHERE "+where,
			args...))
	}

	if a, b, both, other := inLists(
		"Second List",
	), inLists(
		"EN List",
	), inLists(
		"EN List|second list",
	),
		inLists(
			"Second List|Other",
		); a != 2 || b != 48 || both != 50 ||
		other != 2 {
		t.Errorf("lists: second %d, EN %d, both %d, second|other %d", a, b, both, other)
	}

	out := renderComponentToString(
		renderLibraryExtraFilters(&two, libQuery{List: "EN List|Second List"}),
	)
	if !strings.Contains(out, `<input type="hidden" name="list" value="EN List|Second List">`) ||
		!strings.Contains(out, `value="Second List" checked`) {
		t.Errorf("list picker:\n%s", out)
	}

	// The second filter row offers the genres and the resolutions in use.
	g := libGroupByName("movie_EN")
	out = renderComponentToString(renderLibraryExtraFilters(g, libQuery{Genre: "Horror"}))

	wants := []string{
		`<input type="hidden" name="genre" value="Horror">`,
		`value="Horror" checked`,
		`value="Comedy" onchange`,
		`<input type="hidden" name="res" value="">`,
		`name="year_from"`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(out, want) {
			t.Errorf("filter row lacks %s:\n%s", want, out)
		}
	}
}

func TestLibraryRatingFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	if err := database.ExecNErr(
		"update dbseries set rating = '7,5', siterating = '4.0' where id = 1",
	); err != nil {
		t.Fatal(err)
	}

	g := libGroupByName("serie_X")
	found := func(q libQuery) bool {
		q.Group, q.Filter = "serie_X", "all"
		where, args := libWhere(g, q)

		return len(database.GetrowsN[int](
			false,
			10,
			"SELECT id FROM (SELECT "+g.Kind.Select+" FROM "+g.Kind.From+") e WHERE "+where,
			args...)) == 1
	}

	items := []struct {
		q    libQuery
		want bool
	}{
		{
			libQuery{RatingFrom: 5.5, RatingTo: 9},
			true,
		}, // user rating, the default
		{libQuery{RatingFrom: 5.5, RatingTo: 9, RatingBy: "site"}, false}, // site rating 4.0
		{libQuery{RatingTo: 5, RatingBy: "site"}, true},
		{libQuery{RatingFrom: 8}, false},
		{libQuery{RatingFrom: 7.4, RatingTo: 7.6}, true}, // read as 7.5, not 7
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := found(c.q); got != c.want {
			t.Errorf("%+v: found %v", c.q, got)
		}
	}

	out := renderComponentToString(
		renderLibraryExtraFilters(g, libQuery{RatingBy: "site", RatingFrom: 5.5}),
	)
	wants := []string{
		`name="rating_by"`,
		`value="site" selected`,
		`name="rating_from"`,
		`value="5.5"`,
		`name="rating_to"`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(out, want) {
			t.Errorf("series filter row lacks %s", want)
		}
	}

	// Movies have one rating: no choice.
	if out := renderComponentToString(
		renderLibraryExtraFilters(libGroupByName("movie_EN"), libQuery{}),
	); strings.Contains(
		out,
		`name="rating_by"`,
	) ||
		!strings.Contains(out, `name="rating_from"`) {
		t.Error("movie filter row: rating inputs")
	}

	// Audiobooks: average_rating, 0-5.
	useMediaConfig(t, config.MediaConfig{AudioBooks: mediaGroup("AB")})

	values := []string{
		"insert into dbaudiobooks (id, title, average_rating) values (1, 'Good', 4.5), (2, 'Meh', 2), (3, 'Unrated', 0)",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'AB List'), (2, 2, 'AB List'), (3, 3, 'AB List')",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	ab := libGroupByName("audiobook_AB")
	entries := []struct {
		q    libQuery
		want int
	}{{libQuery{RatingFrom: 4}, 1}, {libQuery{RatingTo: 3}, 1}, {libQuery{RatingFrom: 1}, 2}, {libQuery{}, 3}}
	for entryIndex := range entries {
		c := entries[entryIndex]
		q, want := c.q, c.want
		q.Group, q.Filter = "audiobook_AB", "all"
		if rows, _ := libraryRows(ab, q); len(rows) != want {
			t.Errorf("audiobooks %+v: %d rows, want %d", q, len(rows), want)
		}
	}

	if out := renderComponentToString(
		renderLibraryExtraFilters(ab, libQuery{}),
	); !strings.Contains(
		out,
		`max="5"`,
	) {
		t.Error("audiobook rating inputs: max 5")
	}
}

func TestLibraryFolderTitle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(t, config.MediaConfig{Music: mediaGroup("Music")})

	items := []string{
		"insert into dbalbums (id, title) values (1, ''), (2, 'Named')",
		"insert into albums (id, dbalbum_id, listname) values (1, 1, 'Music List'), (2, 2, 'Music List')",
		"insert into album_files (album_id, dbalbum_id, location) values (1, 1, '/music/Artist - Lost Album (1999)/01.flac')",
		"insert into dbartists (id, name) values (1, 'Someone')",
		"insert into dbalbum_artists (dbalbum_id, dbartist_id, position) values (2, 1, 0)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	_, out := libGet(t, HandleLibraryGrid, "group=music_Music&filter=all")

	// The folder stands in for the missing title, in italics, and sorts last.
	named, folder := strings.Index(out, ">Named<"), strings.Index(out, "Artist - Lost Album (1999)")
	if folder < 0 || named < 0 || folder < named || !strings.Contains(out, "fst-italic") {
		t.Errorf("folder title:\n%.1500s", out)
	}

	if _, out = libGet(
		t,
		HandleLibraryGrid,
		"group=music_Music&filter=incomplete",
	); !strings.Contains(out, "Lost Album") ||
		strings.Contains(out, ">Named<") {
		t.Errorf("incomplete albums:\n%.800s", out)
	}
}

// TestCommonGenres: spellings that differ only in case are one genre, shown
// capitalised when any spelling is, the most common first within the limit,
// sorted by name.
func TestCommonGenres(t *testing.T) {
	got := commonGenres(
		[]string{
			"Romance, Drama",
			"romance",
			"Comedy, drama",
			"drama,Romance",
			"Horror",
			"",
			" , ",
		},
		3,
	)

	if want := []string{"Comedy", "Drama", "Romance"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Tie: the capitalised spelling.
	if got := commonGenres(
		[]string{"sci-fi", "Sci-Fi"},
		5,
	); !slices.Equal(
		got,
		[]string{"Sci-Fi"},
	) {
		t.Fatalf("tie: %v", got)
	}

	// Capitalised wins even when used less; among lower case the more used.
	if got := commonGenres(
		[]string{"thriller", "thriller", "Thriller", "dokU", "doku", "doku"},
		5,
	); !slices.Equal(
		got,
		[]string{"doku", "Thriller"},
	) {
		t.Fatalf("spelling: %v", got)
	}
}

func TestLibSearchGroups(t *testing.T) {
	got := libSearchGroups(
		`bravo hits | "top 100" OR chart -xmas | -"x y" | a & b&c AND d | "Simon & Garfunkel" |`,
	)
	want := [][]libTerm{
		{{text: "bravo"}, {text: "hits"}},
		{{text: "top 100"}},
		{{text: "chart"}, {text: "xmas", not: true}},
		{{text: "x y", not: true}},
		{{text: "a"}, {text: "b"}, {text: "c"}, {text: "d"}},
		{{text: "Simon & Garfunkel"}},
	}

	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if w, _ := libSearchWhere("  |  ", nil, ""); w != "" {
		t.Fatalf("empty search: %q", w)
	}
}

// TestLibraryPlayAll: everything found, all pages, as one playlist.
func TestLibraryPlayAll(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	items := []string{
		"insert into movie_files (movie_id, dbmovie_id, location) values (7, 7, '/x/7.mkv'), (9, 9, '/x/9.mkv'), (8, 8, '')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	var res struct {
		List   []libPlaylistItem
		Entry  string
		Capped bool
	}

	code, body := libGet(
		t,
		HandleLibraryPlayAll,
		"group=movie_EN&filter=all&size=1&q="+url.QueryEscape(
			`"Movie 07" | "Movie 08" | "Movie 09"`,
		),
	)
	if err := json.Unmarshal([]byte(body), &res); err != nil || code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}

	// Both pages (size=1), in the grid's order; Movie 08's empty location is skipped.
	if len(res.List) != 2 || res.List[0].Label != "Movie 07" || res.List[1].Label != "Movie 09" ||
		res.List[0].Kind != "movie" ||
		!strings.Contains(res.Entry, "movie_EN") ||
		res.Capped {
		t.Fatalf("play all: %+v", res)
	}

	if code, _ := libGet(t, HandleLibraryPlayAll, "group=nope"); code != http.StatusNotFound {
		t.Fatalf("unknown group: %d", code)
	}
}

// TestLibraryWatched: the grid marks what the account watched (from 95%),
// audiobooks as heard, and the watched filters follow the account.
func TestLibraryWatched(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(
		t,
		config.MediaConfig{
			Movies:     mediaGroup("EN"),
			AudioBooks: mediaGroup("AB"),
			Music:      mediaGroup("MU"),
		},
	)

	items := []string{
		"insert into dbmovies (id, title) values (1, 'Seen'), (2, 'Almost'), (3, 'Not yet')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'EN List'), (3, 3, 'EN List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/a'), (12, 2, 2, '/b'), (13, 3, 3, '/c')",
		"insert into dbaudiobooks (id, title) values (1, 'Book')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'AB List')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location) values (21, 1, 1, '/p')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	values := []database.PlayHistory{
		{
			Username: "anna",
			Kind:     "movie",
			FileID:   11,
			Position: 5720,
			Duration: 6000,
		}, // 95.3%: the credits skipped
		{Username: "anna", Kind: "movie", FileID: 12, Position: 5640, Duration: 6000}, // 94%
		{Username: "anna", Kind: "audiobook", FileID: 21, Position: 3600, Duration: 3600},
		{Username: "bob", Kind: "movie", FileID: 13, Position: 6000, Duration: 6000},
	}
	for valueIndex := range values {
		h := values[valueIndex]
		if err := database.PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	groups := libraryGroups()
	group := func(name string) *libGroup {
		for groupIndex := range groups {
			if groups[groupIndex].Name == name {
				return &groups[groupIndex]
			}
		}

		t.Fatalf("no group %s", name)

		return nil
	}

	titles := func(filter string) string {
		rows, _ := libraryRows(
			group("movie_EN"),
			libQuery{User: "anna", Filter: filter, Sort: "title"},
		)

		var out []string
		for rowIndex := range rows {
			r := rows[rowIndex]
			out = append(out, r.Title+map[bool]string{true: "+"}[r.Watched])
		}

		return logger.JoinStringsSep(out, ",")
	}

	if got := titles("all"); got != "Almost,Not yet,Seen+" {
		t.Errorf("all: %s", got)
	}

	if got := titles("watched"); got != "Seen+" {
		t.Errorf("watched: %s", got)
	}

	if got := titles("unwatched"); got != "Almost,Not yet" {
		t.Errorf("unwatched: %s", got)
	}

	rows, _ := libraryRows(group("audiobook_AB"), libQuery{User: "anna"})
	if len(rows) != 1 || !rows[0].Watched ||
		!strings.Contains(renderComponentToString(libStatusBadge(&rows[0])), "Heard") {
		t.Errorf("audiobook: %+v", rows)
	}

	// An album is heard when every track was played.
	entries := []string{
		"insert into dbalbums (id, title) values (1, 'Half'), (2, 'Whole')",
		"insert into albums (id, dbalbum_id, listname) values (1, 1, 'MU List'), (2, 2, 'MU List')",
		"insert into album_files (id, album_id, dbalbum_id, location) values (31, 1, 1, '/1a'), (32, 1, 1, '/1b'), (33, 2, 2, '/2a'), (34, 2, 2, '/2b')",
	}
	for entryIndex := range entries {
		q := entries[entryIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	idList := []uint{31, 33, 34}
	for idIndex := range idList {
		if err := database.PlayProgress(
			&database.PlayHistory{
				Username: "anna",
				Kind:     "track",
				FileID:   idList[idIndex],
				Position: 200,
				Duration: 200,
			},
			true,
		); err != nil {
			t.Fatal(err)
		}
	}

	for filter, want := range map[string]string{"watched": "Whole", "unwatched": "Half"} {
		rows, _ := libraryRows(group("music_MU"), libQuery{User: "anna", Filter: filter})
		if len(rows) != 1 || rows[0].Title != want {
			t.Errorf("music %s: %+v", filter, rows)
		}
	}

	rows, _ = libraryRows(group("music_MU"), libQuery{User: "anna", Filter: "watched"})
	if len(rows) == 1 &&
		!strings.Contains(renderComponentToString(libStatusBadge(&rows[0])), "Heard") {
		t.Error("heard album without the Heard mark")
	}
}

// TestLibraryEpisodesWatched: the episode view filters by the account's
// watched episodes.
func TestLibraryEpisodesWatched(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Series: mediaGroup("X")})

	items := []string{
		"insert into dbseries (id, seriename) values (1, 'Show')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'X List')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title, season, episode) values (1, 1, 'S01E01', 'One', '1', '1'), (2, 1, 'S01E02', 'Two', '1', '2'), (3, 1, 'S01E03', 'Three', '1', '3')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing) values (1, 1, 1, 1, 0), (2, 1, 1, 2, 0), (3, 1, 1, 3, 1)",
		"insert into serie_episode_files (id, serie_episode_id, serie_id, dbserie_id, dbserie_episode_id, location) values (41, 1, 1, 1, 1, '/e1'), (42, 2, 1, 1, 2, '/e2')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.PlayProgress(
		&database.PlayHistory{
			Username: "anna",
			Kind:     "episode",
			FileID:   41,
			Position: 1500,
			Duration: 1500,
		},
		true,
	); err != nil {
		t.Fatal(err)
	}

	g := libGroupByName("serie_X")
	if g == nil {
		t.Fatal("no group serie_X")
	}

	for filter, want := range map[string]string{
		"all":       "One,Two,Three",
		"watched":   "One",
		"unwatched": "Two",
		"missing":   "Three",
	} {
		rows, total := libraryEpisodeRows(
			g,
			libQuery{User: "anna", Filter: filter, View: "episodes"},
		)

		var got []string
		for rowIndex := range rows {
			r := rows[rowIndex]
			got = append(got, r.Title)
		}

		if logger.JoinStringsSep(got, ",") != want || total != len(rows) {
			t.Errorf("%s: %v (total %d), want %s", filter, got, total, want)
		}
	}
}

// TestLibrarySearchTranslations: the search finds entries by their
// translations, in any language, and -word excludes by them too.
func TestLibrarySearchTranslations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	database.SetTranslation(
		new("dbmovie"),
		new(uint(1)),
		new("title"),
		new("de"),
		new("Unterseeboot"),
		"Movie 01",
	)
	database.SetTranslation(
		new("dbmovie"),
		new(uint(2)),
		new("overview"),
		new("fr"),
		new("Un sous-marin"),
		"Plot 2",
	)
	database.SetTranslation(
		new("dbserie"),
		new(uint(1)),
		new("title"),
		new("de"),
		new("Die Küstenwache"),
		"Site Show",
	)
	database.SetTranslation(
		new("dbserie_episode"),
		new(uint(1)),
		new("title"),
		new("de"),
		new("Pilotfolge"),
		"Pilot",
	)

	tcs := []struct{ query, want, not string }{
		{"group=movie_EN&filter=all&q=unterseeboot", "Movie 01", "Movie 02"},
		{"group=movie_EN&filter=all&q=sous-marin", "Movie 02", "Movie 01"},
		{"group=movie_EN&filter=all&q=movie+-unterseeboot", "Movie 02", "Movie 01"},
		{"group=serie_X&filter=all&q=K%C3%BCstenwache", "Site Show", "Nothing found"},
		{"group=serie_X&view=episodes&filter=all&q=pilotfolge", "Pilot", "Nothing found"},
		{"group=serie_X&view=episodes&filter=all&q=K%C3%BCstenwache", "Pilot", "Nothing found"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if _, out := libGet(
			t,
			HandleLibraryGrid,
			tc.query,
		); !strings.Contains(out, tc.want) ||
			strings.Contains(out, tc.not) {
			t.Errorf("%s: want %q, not %q:\n%.800s", tc.query, tc.want, tc.not, out)
		}
	}
}

// TestLibraryProgress: series show watched of their episodes under the
// grid filter, audiobooks heard of their parts.
func TestLibraryProgress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(
		t,
		config.MediaConfig{
			Series:     mediaGroup("X"),
			AudioBooks: mediaGroup("AB"),
			Movies:     mediaGroup("EN"),
		},
	)

	items := []string{
		"insert into dbseries (id, seriename) values (1, 'Show')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'X List')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, season, episode) values (1, 1, 'S01E01', '1', '1'), (2, 1, 'S01E02', '1', '2'), (3, 1, 'S01E03', '1', '3')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing) values (1, 1, 1, 1, 0), (2, 1, 1, 2, 0), (3, 1, 1, 3, 1)",
		"insert into serie_episode_files (id, serie_id, serie_episode_id, dbserie_id, dbserie_episode_id, location) values (11, 1, 1, 1, 1, '/e1'), (12, 1, 2, 1, 2, '/e2')",
		"insert into dbaudiobooks (id, title) values (1, 'Book')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'AB List')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location) values (21, 1, 1, '/p1'), (22, 1, 1, '/p2')",
		"insert into dbmovies (id, title) values (1, 'Film')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List')",
	}
	for itemIndex2 := range items {
		q := items[itemIndex2]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	values := []database.PlayHistory{
		{Username: "anna", Kind: "episode", FileID: 11, Position: 1800, Duration: 1800},
		{
			Username: "anna",
			Kind:     "episode",
			FileID:   12,
			Position: 60,
			Duration: 1800,
		}, // started only
		{Username: "anna", Kind: "audiobook", FileID: 21, Position: 3600, Duration: 3600},
		{Username: "bob", Kind: "audiobook", FileID: 22, Position: 3600, Duration: 3600},
	}
	for valueIndex := range values {
		h := values[valueIndex]
		if err := database.PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	group := func(name string) *libGroup {
		items := libraryGroups()
		for itemIndex := range items {
			g := items[itemIndex]
			if g.Name == name {
				return &g
			}
		}

		t.Fatalf("no group %s", name)

		return nil
	}

	for filter, want := range map[string]string{"have": "1 / 2", "all": "1 / 3", "missing": "0 / 1"} {
		rows, _ := libraryRows(group("serie_X"), libQuery{User: "anna", Filter: filter})
		if len(rows) != 1 ||
			!strings.Contains(renderComponentToString(libProgressBadge(&rows[0])), want) {
			t.Errorf("series %s: %+v, want %s", filter, rows, want)
		}
	}

	rows, _ := libraryRows(group("audiobook_AB"), libQuery{User: "anna"})
	if badge := renderComponentToString(
		libProgressBadge(&rows[0]),
	); len(rows) != 1 || !strings.Contains(badge, "1 / 2") ||
		!strings.Contains(badge, "fa-headphones") {
		t.Errorf("audiobook: %s", badge)
	}

	if rows, _ := libraryRows(
		group("movie_EN"),
		libQuery{User: "anna"},
	); len(rows) != 1 ||
		libProgressBadge(&rows[0]) != nil {
		t.Errorf("movie got a progress badge: %+v", rows)
	}
}

// TestLibraryContinueRows: the player reloads the Continue rows of the
// shown group after a file ends or stops; only the account's groups.
func TestLibraryContinueRows(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	if err := database.PlayProgress(
		&database.PlayHistory{
			Username: "anna",
			Kind:     "movie",
			FileID:   12,
			Title:    "Deutsch",
			Position: 600,
			Duration: 6000,
		},
		true,
	); err != nil {
		t.Fatal(err)
	}

	anna := &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	// The status gin set: a bare status is only written when the request
	// ends, which a handler called directly never reaches.
	get := func(group string) (int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", anna)
		c.Request = httptest.NewRequest(http.MethodGet, "/?group="+group, nil)
		HandleLibraryContinueRows(c)

		return c.Writer.Status(), w.Body.String()
	}

	if code, body := get(
		"movie_DE",
	); code != http.StatusOK || !strings.Contains(body, `id="libContinueRows"`) ||
		!strings.Contains(body, "Deutsch") {
		t.Errorf("own group: %d %s", code, body)
	}

	if code, _ := get("movie_EN"); code != http.StatusNotFound {
		t.Errorf("other group: %d", code)
	}
}

// TestLibraryAgeFilter: the age filter shows the titles rated up to the
// chosen age; an age-limited account is offered (and gets) only the ages up
// to its limit.
func TestLibraryAgeFilter(t *testing.T) {
	shareTestMovies(t)
	clearAgeCache()
	t.Cleanup(clearAgeCache)

	// Toy Story 0, Shrek 6, Alien 16, Up not known, Cars 0.
	items := []string{
		"update dbmovies set age_min = 0 where id in (1, 5)",
		"update dbmovies set age_min = 6 where id = 2",
		"update dbmovies set age_min = 16 where id = 3",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(acc *userAccess, age string) []int {
		q := libQueryOf(
			url.Values{"group": {"movie_EN"}, "filter": {"all"}, "age": {age}},
			acc,
			"en",
		)
		g := libGroupByName(q.Group)
		where, args := libWhere(g, q)

		return database.GetrowsN[int](
			false,
			10,
			"SELECT id FROM (SELECT "+g.Kind.Select+" FROM "+g.Kind.From+") e WHERE "+where+" ORDER BY id",
			args...)
	}

	free := shareAccess(t, new("free"), []string{"movie_EN"})
	if got := ids(free, "6"); !slices.Equal(got, []int{1, 2, 5}) {
		t.Errorf("up to 6: %v", got)
	}

	if got := ids(free, ""); len(got) != 5 {
		t.Errorf("any age: %v", got)
	}

	kid := shareAccess(t, new("free"), []string{"movie_EN"})
	kid.AgeLimited, kid.MaxAge = true, 12

	// 16 is above the limit: ignored, the limit still applies.
	if got := ids(kid, "16"); !slices.Equal(got, []int{1, 2, 5}) {
		t.Errorf("limited, up to 16: %v", got)
	}

	q := libQueryOf(url.Values{"group": {"movie_EN"}}, kid, "en")
	out := renderComponentToString(renderLibraryExtraFilters(libGroupByName(q.Group), q))

	if !strings.Contains(out, `name="age"`) || !strings.Contains(out, `value="12"`) ||
		strings.Contains(out, `value="16"`) {
		t.Errorf("age options of a limited account: %s", out)
	}
}

// TestLibraryPageLastGroup: without a group the page opens the one last
// shown in this browser (its cookie) when the account may see it, else the
// first; the account's shares apply to the group it opens.
func TestLibraryPageLastGroup(t *testing.T) {
	shareTestMovies(t)
	gin.SetMode(gin.TestMode)

	page := func(s *Session, cookie string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", s)
		c.Request = httptest.NewRequest(http.MethodGet, "/library?filter=all", nil)

		if cookie != "" {
			c.Request.AddCookie(&http.Cookie{Name: libGroupCookie, Value: cookie})
		}

		LibraryPage(c)

		return w.Body.String()
	}

	both := &Session{
		UserID: "anna",
		Role:   database.RoleUser,
		Groups: []string{"movie_EN", "serie_DE"},
	}

	if body := page(both, "serie_DE"); !strings.Contains(body, `name="group" value="serie_DE"`) {
		t.Error("the remembered group isn't opened")
	}

	if body := page(both, ""); !strings.Contains(body, `name="group" value="movie_EN"`) {
		t.Error("without a cookie: not the first group")
	}

	onlyEN := &Session{UserID: "bert", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	if body := page(onlyEN, "serie_DE"); !strings.Contains(body, `name="group" value="movie_EN"`) {
		t.Error("a remembered group the account may not see is opened")
	}

	// A share of the first group: only its animated movies, also when the
	// page picks the group itself.
	shareAccess(t, new("kid"), nil, [3]string{"movie_EN", "genre", "animation"})

	body := page(&Session{UserID: "kid", Role: database.RoleUser}, "")
	if !strings.Contains(body, "Toy Story") || strings.Contains(body, "Alien") {
		t.Errorf(
			"shared part of the default group: %v %v",
			strings.Contains(body, "Toy Story"),
			strings.Contains(body, "Alien"),
		)
	}
}

// TestLibWatchToggle: the cover's switch of a downloaded entry says what a
// click does, in the type's words; none without files or watched state.
func TestLibWatchToggle(t *testing.T) {
	movie, album := libKindByType("movie"), libKindByType("album")

	on := renderComponentToString(libWatchToggle(movie, &libRow{ID: 7, Have: true, Watched: true}))
	if !strings.Contains(on, `class="lib-watch on"`) || !strings.Contains(on, `data-id="7"`) ||
		!strings.Contains(on, "fa-check") || !strings.Contains(on, `aria-pressed="true"`) {
		t.Errorf("watched movie: %s", on)
	}

	off := renderComponentToString(libWatchToggle(album, &libRow{ID: 3, Have: true}))
	if !strings.Contains(off, `class="lib-watch"`) || !strings.Contains(off, "fa-headphones") ||
		!strings.Contains(off, `data-type="album"`) {
		t.Errorf("album not heard: %s", off)
	}

	if libWatchToggle(movie, &libRow{ID: 1}) != nil {
		t.Error("switch on an entry without files")
	}
}

// TestLibCoverBadge: a watched cover has the switch, not the badge; the
// list view's badge still says watched.
func TestLibCoverBadge(t *testing.T) {
	movie := libKindByType("movie")
	r := &libRow{Have: true, Watched: true}

	if out := renderComponentToString(
		libCoverBadge(movie, r),
	); strings.Contains(out, "Watched") ||
		!strings.Contains(out, "Downloaded") {
		t.Errorf("cover badge: %s", out)
	}

	if out := renderComponentToString(libStatusBadge(r)); !strings.Contains(out, "Watched") {
		t.Errorf("list badge: %s", out)
	}
}

// TestListDisplayName: the Library shows a list's display_name, else its name.
func TestListDisplayName(t *testing.T) {
	en := mediaGroup("EN")
	en[0].Lists[0].DisplayName = "Wunschliste"
	useMediaConfig(t, config.MediaConfig{Movies: en})

	if got := listDisplayName("movie_EN", en[0].Lists[0].Name); got != "Wunschliste" {
		t.Errorf("display name: %q", got)
	}

	if got := listDisplayName("movie_EN", "Other"); got != "Other" {
		t.Errorf("unknown list: %q", got)
	}
}

// TestLibStateBadge: the grid's filter hides its own badge only.
func TestLibStateBadge(t *testing.T) {
	items := []struct {
		missing, have bool
		filter, want  string
	}{
		{false, true, "have", ""},
		{true, true, "have", "Missing"}, // an album with tracks missing
		{false, true, "all", "Downloaded"},
		{true, false, "missing", ""},
		{true, true, "missing", "Downloaded"},
		{true, false, "all", "Missing"},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		out := ""
		if n := libStateBadge(c.missing, c.have, c.filter); n != nil {
			out = renderComponentToString(n)
		}

		if c.want == "" && out != "" || c.want != "" && !strings.Contains(out, c.want) {
			t.Errorf("%+v: %q", c, out)
		}
	}
}

// TestLibraryFilterCombined: several filters show the entries matching all
// of them; unknown ones are left out, none at all opens on Downloaded.
func TestLibraryFilterCombined(t *testing.T) {
	gin.SetMode(gin.TestMode)
	libraryTestData(t)

	for raw, want := range map[string]string{
		"": "have", "nonsense": "have", "all": "all", "all,have": "have",
		"unwatched,have,x": "have,unwatched", "missing,incomplete": "missing,incomplete",
	} {
		if got := libFilterOf(raw); got != want {
			t.Errorf("libFilterOf(%q) = %q, want %q", raw, got, want)
		}
	}

	if libFilterFiles("have,unwatched") != "have" || libFilterFiles("have,missing") != "all" ||
		libFilterFiles("missing,incomplete") != "missing" {
		t.Error("libFilterFiles")
	}

	// Movies 1-6 without a plot: 1, 3, 5 missing and incomplete.
	if err := database.ExecNErr("update dbmovies set overview = '' where id <= 6"); err != nil {
		t.Fatal(err)
	}

	g := libGroupByName("movie_EN")
	ids := func(filter string) map[uint]bool {
		rows, _ := libraryRows(g, libQuery{Group: "movie_EN", Filter: filter})
		out := map[uint]bool{}
		for rowIndex := range rows {
			r := rows[rowIndex]
			out[r.ID] = true
		}

		return out
	}

	missing, incomplete, both := ids("missing"), ids("incomplete"), ids("missing,incomplete")
	if len(both) != 3 || len(missing) == len(both) || len(incomplete) == len(both) {
		t.Fatalf(
			"test data: %d missing, %d incomplete, %d both",
			len(missing),
			len(incomplete),
			len(both),
		)
	}

	for id := range missing {
		if both[id] != incomplete[id] {
			t.Errorf(
				"movie %d: missing,incomplete = %v, incomplete = %v",
				id,
				both[id],
				incomplete[id],
			)
		}
	}

	for id := range both {
		if !missing[id] {
			t.Errorf("movie %d matches missing,incomplete but not missing", id)
		}
	}

	if len(ids("missing,have")) != 0 {
		t.Error("a movie both missing and downloaded")
	}

	for query, want := range map[string]string{
		"filter=missing,incomplete": `name="filter" value="missing,incomplete"`,
		"filter=all":                `name="filter" value="all"`,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodGet, "/library?group=movie_EN&"+query, nil)
		LibraryPage(c)

		if body := w.Body.String(); !strings.Contains(body, want) ||
			!strings.Contains(body, `data-none="all"`) ||
			!strings.Contains(body, `onclick="libResetFilters()"`) {
			t.Errorf("%s: filter picker without %s", query, want)
		}
	}
}

// TestPagerNav: first and last page with gaps around the current ones,
// the page line only below, nothing for one page.
func TestPagerNav(t *testing.T) {
	link := func(p int) []gomponents.Node {
		return []gomponents.Node{html.Class("page-link"), html.Href(fmt.Sprintf("?page=%d", p))}
	}

	render := func(n gomponents.Node) string {
		var b strings.Builder
		if n != nil {
			_ = n.Render(&b)
		}

		return b.String()
	}

	out := render(pagerNav(5, 10, false, link))
	wants := []string{
		`href="?page=4">‹`, `href="?page=1">1<`, "…", `href="?page=3">3<`,
		`class="page-item active"><a class="page-link" href="?page=5">5<`,
		`href="?page=7">7<`, `href="?page=10">10<`, `href="?page=6">›`, tf("Page %d of %d", 5, 10),
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(out, want) {
			t.Errorf("pager lacks %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, `href="?page=2">2<`) || strings.Contains(out, `href="?page=8">8<`) {
		t.Errorf("pages outside the window shown:\n%s", out)
	}

	top := render(pagerNav(1, 3, true, link))
	if strings.Contains(top, "Page %d of") || !strings.Contains(top, "pagination-sm") ||
		!strings.Contains(top, `class="page-item disabled"><a class="page-link" href="?page=0">‹`) {
		t.Errorf("top pager:\n%s", top)
	}

	if render(pagerNav(1, 1, false, link)) != "" {
		t.Error("pager for a single page")
	}
}

// TestLibPlayButton: the play button has the arrow that queues the file.
func TestLibPlayButton(t *testing.T) {
	var b strings.Builder

	if err := libPlayButton("track", 7, "tracks", 1, "Song", false, false).
		Render(&b); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		`onclick="libPlay(this)"`, `data-play-id="7"`, `onclick="libQueueRow(this)"`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s in %s", want, b.String())
		}
	}
}
