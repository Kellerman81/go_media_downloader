package comics

import "testing"

// TestParseName: number, unit, year and title of comic and manga names.
func TestParseName(t *testing.T) {
	tcs := []struct {
		in    string
		title string
		num   string
		unit  string
		year  int
	}{
		{"Batman 001 (2016).cbz", "Batman", "1", "issue", 2016},
		{"Saga #12 (2013) (Digital) [Zone-Empire].cbr", "Saga", "12", "issue", 2013},
		{"One Piece v01.cbz", "One Piece", "1", "volume", 0},
		{"Berserk - Chapter 350.5.cbz", "Berserk", "350.5", "chapter", 0},
		{"Asterix Band 12.pdf", "Asterix", "12", "volume", 0},
		{"Watchmen.cbz", "Watchmen", "", "", 0},
		{"2000 AD 2150.cbz", "2000 AD", "2150", "issue", 0},
		// The cases Mylar's file checker handles.
		{"Batman 000 (2011).cbz", "Batman", "0", "issue", 2011},
		{"Batman #0 (1994).cbr", "Batman", "0", "issue", 1994},
		{"Flashpoint -1 (2011).cbz", "Flashpoint", "-1", "issue", 2011},
		{"Batman v2016 001 (2016).cbz", "Batman", "1", "issue", 2016},
		{"Batman v2016 003.cbz", "Batman", "3", "issue", 2016},
		{"Batman 03 of 06 (2016).cbz", "Batman", "3", "issue", 2016},
		{"Batman 03 (of 06) (2016).cbz", "Batman", "3", "issue", 2016},
		{"Wolverine 001.MU (2016).cbz", "Wolverine", "1MU", "issue", 2016},
		{"Avengers 1AU (2013).cbz", "Avengers", "1AU", "issue", 2013},
		{"Uncanny X-Men 001.NOW (2013).cbz", "Uncanny X-Men", "1NOW", "issue", 2013},
		{"Batman 5A (2016).cbz", "Batman", "5A", "issue", 2016},
		{"Batman 1/2 (1995).cbz", "Batman", "0.5", "issue", 1995},
		{"Batman ½ (1995).cbz", "Batman", "0.5", "issue", 1995},
		{"Batman 001 (May 2016).cbz", "Batman", "1", "issue", 2016},
		{"Batman 001 (2016-05).cbz", "Batman", "1", "issue", 2016},
		{"Batman.001.2016.cbz", "Batman", "1", "issue", 2016},
		{"Batman 001 2016.cbz", "Batman", "1", "issue", 2016},
		{"100 Bullets 050 (2004).cbz", "100 Bullets", "50", "issue", 2004},
		{"Batman Annual 001 (2017).cbz", "Batman Annual", "1", "issue", 2017},
		// A year before the number is the year; a future one is the title.
		{"Batman 2016 001.cbz", "Batman", "1", "issue", 2016},
		{"Spider-Man 2099 001 (1992).cbz", "Spider-Man 2099", "1", "issue", 1992},
		// An issue of a volume is the issue.
		{"Batman Vol. 2 #3 (2012).cbz", "Batman", "3", "issue", 2012},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		n := ParseName(tc.in)
		if n.Title != tc.title || n.Number != tc.num || n.Unit != tc.unit || n.Year != tc.year {
			t.Errorf("%q: %+v", tc.in, n)
		}
	}

	if n := ParseName("Batman Vol. 2 #3.cbz"); n.Volume != "2" {
		t.Errorf("volume of an issue: %+v", n)
	}

	if name, year := SeriesName("Batman (2016) [DC]"); name != "Batman" || year != 2016 {
		t.Errorf("series: %q %d", name, year)
	}
}

// TestNormNumber: the forms an issue number comes in compare equal.
func TestNormNumber(t *testing.T) {
	for in, want := range map[string]string{
		"001": "1", "1": "1", "000": "0", "0": "0", "-01": "-1", "-0": "0", "12.50": "12.5", "12.0": "12",
		"½": "0.5", "1/2": "0.5", "#7": "7", "001.MU": "1MU", "1.mu": "1MU", "1AU": "1AU", "005a": "5A",
		"": "", "  ": "", "Infinity": "INFINITY",
	} {
		if got := NormNumber(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
