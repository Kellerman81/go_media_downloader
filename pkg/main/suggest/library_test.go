package suggest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func useTestDB(t *testing.T) {
	t.Helper()

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
}

// TestFindRelated: without TMDB the recommendations saved with the
// metadata are offered, more for those recommended by more and better
// liked titles; titles in the database, deleted with "don't add again"
// or dismissed are left out; the result is saved and an added title
// leaves it.
func TestFindRelated(t *testing.T) {
	useTestDB(t)

	items := []string{
		"insert into dbmovies (id, title, genres, year, moviedb_id, imdb_id) values (1, 'A', 'Romance', 2015, 101, 'tt1'), " +
			"(2, 'B', 'Romance', 2016, 102, 'tt2'), (3, 'C', 'Horror', 1990, 103, 'tt3'), (4, 'D', 'Romance', 2018, 104, 'tt4')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'L'), (2, 2, 'L'), (3, 3, 'L'), (4, 4, 'L')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/a.mkv'), (12, 2, 2, '/b.mkv')",
		"insert into media_related (kind, db_id, relation, position, tmdb_id, title, year) values " +
			"('movie', 1, 'recommended', 0, 500, 'Liked Twice', 2019), ('movie', 2, 'recommended', 0, 500, 'Liked Twice', 2019), " +
			"('movie', 3, 'recommended', 0, 600, 'From Disliked', 2019), " +
			"('movie', 1, 'similar', 0, 104, 'D', 2018), " +
			"('movie', 4, 'recommended', 0, 700, 'Dismissed', 2020), ('movie', 4, 'recommended', 1, 800, 'Once', 2020)",
	}
	for itemIndex := range items {
		s := items[itemIndex]
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.SetRating(new("anna"), new("movie"), new(uint(3)), new(1)); err != nil {
		t.Fatal(err)
	}

	run, err := Find(context.Background(), new("movie"), []string{"movie:t700"})
	if err != nil {
		t.Fatal(err)
	}

	got := map[int]int{}
	for itemIndex2 := range run.Items {
		c := &run.Items[itemIndex2]

		got[c.TMDB] = itemIndex2 + 1
	}

	switch {
	case got[500] != 1:
		t.Fatalf("best not first: %+v", run.Items)
	case got[104] > 0:
		t.Errorf("title in the database offered")
	case got[700] > 0:
		t.Errorf("dismissed title offered")
	case got[800] == 0:
		t.Errorf("recommended once missing")
	}

	if run.Items[0].Reasons[len(run.Items[0].Reasons)-1] != "like A, B" &&
		run.Items[0].Reasons[len(run.Items[0].Reasons)-1] != "like B, A" {
		t.Errorf("reasons: %v", run.Items[0].Reasons)
	}

	if got[600] > 0 && got[600] < got[800] {
		t.Errorf("a disliked title's recommendation before a liked one's: %v", got)
	}

	// Saved state, Dismiss and Taken.
	t.Chdir(t.TempDir())

	if err := FindAll(context.Background()); err != nil {
		t.Fatal(err)
	}

	if s := LoadState(); s.Runs["movie"] == nil || len(s.Runs["movie"].Items) == 0 ||
		s.Runs["series"] == nil {
		t.Fatalf("state: %+v", s)
	}

	Taken("movie:t500")

	if err := Dismiss("movie:t800"); err != nil {
		t.Fatal(err)
	}

	s := LoadState()
	values := s.Runs["movie"].Items
	for valueIndex := range values {
		c := values[valueIndex]
		if c.TMDB == 500 || c.TMDB == 800 {
			t.Errorf("left in the state: %d", c.TMDB)
		}
	}

	if len(s.Dismissed) != 1 || s.Dismissed[0] != "movie:t800" {
		t.Errorf("dismissed: %v", s.Dismissed)
	}
}

// fakeTMDB answers the TMDB calls of a run.
type fakeTMDB struct{ discovered []string }

func (f *fakeTMDB) DiscoverMovies(
	_ context.Context,
	params string,
	_ int,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	f.discovered = append(f.discovered, params)
	if strings.Contains(params, "release_date.gte") {
		return &apiexternal_v2.PopularMoviesResponse{Results: []apiexternal_v2.MovieSearchResult{
			{ID: 2, Title: "Coming", ReleaseDate: time.Now().AddDate(0, 2, 0)},
		}}, nil
	}

	return &apiexternal_v2.PopularMoviesResponse{Results: []apiexternal_v2.MovieSearchResult{
		{
			ID:          1,
			Title:       "Studio Film",
			ReleaseDate: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
			VoteAverage: 7,
		},
	}}, nil
}

func (f *fakeTMDB) DiscoverTV(
	context.Context,
	string,
	int,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	return &apiexternal_v2.PopularSeriesResponse{}, nil
}

func (f *fakeTMDB) GetMovieByID(_ context.Context, id int) (*apiexternal_v2.MovieDetails, error) {
	return &apiexternal_v2.MovieDetails{
		ID:               id,
		IMDbID:           "tt99",
		OriginalLanguage: "en",
		Genres:           []apiexternal_v2.Genre{{Name: "Science Fiction"}, {Name: "Romance"}},
		Credits: &apiexternal_v2.Credits{
			Cast: []apiexternal_v2.CastMember{{ID: 7, Name: "Lacey"}},
		},
		ProductionCompanies: []apiexternal_v2.ProductionCompany{{ID: 3, Name: "Crown"}},
		ReleaseDate:         time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}, nil
}

func (f *fakeTMDB) GetSeriesByID(context.Context, int) (*apiexternal_v2.SeriesDetails, error) {
	return nil, errors.New("none")
}

func (f *fakeTMDB) FindMovieByIMDbID(
	context.Context,
	string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	return &apiexternal_v2.FindByIMDbResult{
		MovieResults: []apiexternal_v2.MovieSearchResult{{ID: 42, PosterPath: "/p.jpg"}},
	}, nil
}

func (f *fakeTMDB) FindSeriesByIMDbID(
	context.Context,
	string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	return &apiexternal_v2.FindByIMDbResult{}, nil
}

func (f *fakeTMDB) FindSeriesByTVDbID(context.Context, int) (*apiexternal_v2.SeriesDetails, error) {
	return nil, errors.New("none")
}

// TestDiscoverAndEnrich: Discover asks for the top companies' and cast's
// titles and their upcoming ones, naming why; the details fill in genres
// (in IMDb's names), cast and companies; an IMDb title gets its TMDB id
// and poster.
func TestDiscoverAndEnrich(t *testing.T) {
	p := NewProfile()
	p.Name("c", 3, "Crown")
	p.Name("p", 7, "Lacey")

	for range 3 {
		p.Add(&Features{Genres: []string{"Romance"}, People: []int{7}, Companies: []int{3}}, 1)
	}

	f := &fakeTMDB{}
	got := map[int]*Candidate{}

	discoverCandidates(
		context.Background(),
		new("movie"),
		f,
		p,
		func(c *Candidate, source, reason string) {
			if old := got[c.TMDB]; old != nil {
				c = old
			}

			got[c.TMDB] = c
			c.Sources = append(c.Sources, source)

			if reason != "" {
				c.why = append(c.why, reason)
			}
		},
	)

	if len(f.discovered) != 4 {
		t.Fatalf("discover calls: %v", f.discovered)
	}

	if c := got[1]; c == nil || !slices.Contains(c.why, "Crown") ||
		!slices.Contains(c.why, "Lacey") {
		t.Fatalf("studio film: %+v", c)
	}

	if c := got[2]; c == nil || !c.Upcoming || !slices.Contains(c.Sources, "upcoming") {
		t.Fatalf("upcoming: %+v", c)
	}

	c := got[1]
	enrich(context.Background(), f, c)

	if !c.known || c.IMDb != "tt99" ||
		!slices.Equal(c.feats.Genres, []string{"Sci-Fi", "Romance"}) ||
		!slices.Equal(c.feats.People, []int{7}) ||
		!slices.Equal(c.feats.Companies, []int{3}) {
		t.Fatalf("enriched: %+v", c)
	}

	im := &Candidate{
		Kind:    "movie",
		IMDb:    "tt5",
		Sources: []string{"imdb"},
		feats:   Features{Genres: []string{"Romance"}},
	}
	enrich(context.Background(), f, im)

	if im.TMDB != 42 || im.Poster != "/p.jpg" || im.Key() != "movie:t42" ||
		!slices.Equal(im.feats.Genres, []string{"Romance"}) ||
		im.feats.Language != "en" {
		t.Fatalf("imdb title: %+v", im)
	}
}
