package mediatype

import (
	"slices"
	"testing"
)

// TestFilterHelpers: values split by | (years also by ,), folder patterns
// with the folder's own separator and LIKE's wildcards escaped, no
// condition for a type without people.
func TestFilterHelpers(t *testing.T) {
	if got := SplitValues(
		" 1990-1999, 2005 | -1980 ",
		true,
	); !slices.Equal(
		got,
		[]string{"1990-1999", "2005", "-1980"},
	) {
		t.Errorf("years: %q", got)
	}

	if got := SplitValues(
		"Smith, John | Ann",
		false,
	); !slices.Equal(
		got,
		[]string{"Smith, John", "Ann"},
	) {
		t.Errorf("people: %q", got)
	}

	if p := LikePrefix("/data/100%_done"); p != `/data/100\%\_done/%` {
		t.Errorf("posix: %q", p)
	}

	if p := LikePrefix(`D:\Movies`); p != `D:\\Movies\\%` {
		t.Errorf("windows: %q", p)
	}

	if c, _ := PeopleFilter("comic", "d.id", []string{"x"}); c != "" {
		t.Errorf("comic people: %q", c)
	}

	if c, a := YearsFilter(
		"year",
		[]string{"2010-", "bad"},
	); c != " AND (year >= ?)" ||
		len(a) != 1 {
		t.Errorf("years filter: %q %v", c, a)
	}
}
