package comics

import "testing"

// TestSearchName: the whole number as releases write it; suffixes and
// halves are left to the release check, negatives search the series.
func TestSearchName(t *testing.T) {
	tcList := [][4]string{
		{"Saga", "12", "issue", "Saga 012"},
		{"Batman", "0", "issue", "Batman 000"},
		{"Wolverine", "1MU", "issue", "Wolverine 001"},
		{"Batman", "0.5", "issue", "Batman 000"},
		{"Flashpoint", "-1", "issue", "Flashpoint"},
		{"One Piece", "3", "volume", "One Piece v03"},
		{"Berserk", "350.5", "chapter", "Berserk 350.5"},
		{"Watchmen", "", "", "Watchmen"},
		{"", "1", "issue", ""},
	}
	for tcIndex := range tcList {
		tc := &tcList[tcIndex]

		if got := SearchName(tc[0], tc[1], tc[2]); got != tc[3] {
			t.Errorf("%v: %q", *tc, got)
		}
	}
}
