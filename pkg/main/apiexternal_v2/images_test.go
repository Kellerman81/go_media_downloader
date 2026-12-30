package apiexternal_v2

import "testing"

// TestImageURLs: paths become full URLs when imported; display code loads
// a stored TMDB URL in its own size and still completes relative paths of
// older rows.
func TestImageURLs(t *testing.T) {
	for in, want := range map[string]string{
		"/6wXWsqSXF3wCsGcwVqiszy6RX9X.jpg": "https://image.tmdb.org/t/p/original/6wXWsqSXF3wCsGcwVqiszy6RX9X.jpg",
		"https://static.tvmaze.com/a.jpg":  "https://static.tvmaze.com/a.jpg",
		"":                                 "",
	} {
		if got := TMDBImage(in); got != want {
			t.Errorf("TMDBImage(%q) = %q, want %q", in, got, want)
		}
	}

	if got := TVDBImage(
		"posters/310882-2.jpg",
	); got != "https://artworks.thetvdb.com/banners/posters/310882-2.jpg" {
		t.Errorf("TVDBImage = %q", got)
	}

	w185 := TMDBImageBase + "w185"
	for _, tc := range []struct{ stored, base, want string }{
		{"https://image.tmdb.org/t/p/original/x.jpg", w185, "https://image.tmdb.org/t/p/w185/x.jpg"},
		{"https://image.tmdb.org/t/p/original/x.jpg", TVDBImageBase, "https://image.tmdb.org/t/p/original/x.jpg"},
		{"https://image.tmdb.org/t/p/original/x.jpg", "", "https://image.tmdb.org/t/p/original/x.jpg"},
		{"/x.jpg", w185, "https://image.tmdb.org/t/p/w185/x.jpg"},
		{"posters/1.jpg", TVDBImageBase, "https://artworks.thetvdb.com/banners/posters/1.jpg"},
		{"https://artworks.thetvdb.com/banners/posters/1.jpg", w185, "https://artworks.thetvdb.com/banners/posters/1.jpg"},
		{"/x.jpg", "", ""},
		{"", w185, ""},
	} {
		if got := ImageURL(tc.stored, tc.base); got != tc.want {
			t.Errorf("ImageURL(%q, %q) = %q, want %q", tc.stored, tc.base, got, tc.want)
		}
	}
}
