package tmdb

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDateAndYear(t *testing.T) {
	for in, want := range map[string]time.Time{
		"":                     {},
		"2008-07-16":           time.Date(2008, 7, 16, 0, 0, 0, 0, time.UTC),
		"2008-07-16T10:00:00Z": time.Date(2008, 7, 16, 10, 0, 0, 0, time.UTC),
		"July 2008":            {},
	} {
		if got := parseDate(in); !got.Equal(want) {
			t.Errorf("parseDate(%q) = %v, want %v", in, got, want)
		}
	}

	for in, want := range map[string]int{"": 0, "2008-07-16": 2008, "2008": 2008, "08": 0, "TBA-01-01": 0} {
		if got := extractYear(in); got != want {
			t.Errorf("extractYear(%q) = %d, want %d", in, got, want)
		}
	}
}

// TestConvertMovieDetailsCollection: the movie details bring the collection
// along (saved by the metadata import).
func TestConvertMovieDetailsCollection(t *testing.T) {
	var in tmdbMovieDetails
	if err := json.Unmarshal(
		[]byte(
			`{"id":584,"title":"2 Fast 2 Furious","belongs_to_collection":{"id":9485,"name":"The Fast and the Furious Collection","poster_path":"/x.jpg"}}`,
		),
		&in,
	); err != nil {
		t.Fatal(err)
	}

	if d := convertMovieDetails(
		&in,
	); d.Collection == nil || d.Collection.ID != 9485 ||
		d.Collection.Name != "The Fast and the Furious Collection" {
		t.Fatalf("collection: %+v", d.Collection)
	}

	var full tmdbMovieDetails
	if err := json.Unmarshal(
		[]byte(
			`{"id":584,"credits":{"cast":[{"id":8167,"name":"Paul Walker","character":"Brian O'Conner"}]},`+
				`"recommendations":{"results":[{"id":9799,"title":"The Fast and the Furious"}]},"similar":{"results":[{"id":1,"title":"A"},{"id":2,"title":"B"}]}}`,
		),
		&full,
	); err != nil {
		t.Fatal(err)
	}

	if d := convertMovieDetails(
		&full,
	); d.Credits == nil || d.Credits.Cast[0].Name != "Paul Walker" || len(d.Recommendations) != 1 ||
		d.Recommendations[0].ID != 9799 ||
		len(d.Similar) != 2 {
		t.Fatalf("appended: %+v %+v %+v", d.Credits, d.Recommendations, d.Similar)
	}

	if d := convertMovieDetails(&tmdbMovieDetails{ID: 1}); d.Collection != nil {
		t.Fatalf("no collection: %+v", d.Collection)
	}
}

// TestCertifications: the age ratings of release_dates (movies, the first
// one a country names) and content_ratings (series).
func TestCertifications(t *testing.T) {
	var m tmdbMovieDetails
	if err := json.Unmarshal([]byte(`{"id":1,"release_dates":{"results":[
		{"iso_3166_1":"DE","release_dates":[{"certification":"","type":1},{"certification":"12","type":3}]},
		{"iso_3166_1":"US","release_dates":[{"certification":"PG-13","type":3}]},
		{"iso_3166_1":"FR","release_dates":[{"certification":""}]}]}}`), &m); err != nil {
		t.Fatal(err)
	}

	got := convertMovieDetails(&m).Certifications
	if len(got) != 2 || got[0].Country != "DE" || got[0].Rating != "12" ||
		got[1].Rating != "PG-13" {
		t.Errorf("movie: %+v", got)
	}

	var s tmdbSeriesDetails
	if err := json.Unmarshal(
		[]byte(
			`{"id":2,"content_ratings":{"results":[{"iso_3166_1":"US","rating":"TV-MA"},{"iso_3166_1":"DE","rating":"16"}]}}`,
		),
		&s,
	); err != nil {
		t.Fatal(err)
	}

	if got := convertSeriesDetails(
		&s,
	).Certifications; len(got) != 2 || got[0].Rating != "TV-MA" ||
		got[1].Country != "DE" {
		t.Errorf("series: %+v", got)
	}
}

// TestConvertMovieHomeRelease: the earliest digital (4) and physical (5)
// release of any country; theatrical releases don't count.
func TestConvertMovieHomeRelease(t *testing.T) {
	var d tmdbMovieDetails
	if err := json.Unmarshal([]byte(`{"id":1,"release_dates":{"results":[
		{"iso_3166_1":"US","release_dates":[{"type":3,"release_date":"2025-01-10T00:00:00.000Z"},{"type":4,"release_date":"2025-03-04T00:00:00.000Z","certification":"R"},{"type":5,"release_date":"2025-04-01T00:00:00.000Z"}]},
		{"iso_3166_1":"DE","release_dates":[{"type":4,"release_date":"2025-02-20T00:00:00.000Z"},{"type":5,"release_date":"2025-05-01T00:00:00.000Z"}]}]}}`), &d); err != nil {
		t.Fatal(err)
	}

	got := convertMovieDetails(&d)
	if got.DigitalRelease != "2025-02-20" || got.PhysicalRelease != "2025-04-01" ||
		len(got.Certifications) != 1 {
		t.Errorf(
			"digital %q physical %q certifications %v",
			got.DigitalRelease,
			got.PhysicalRelease,
			got.Certifications,
		)
	}
}
