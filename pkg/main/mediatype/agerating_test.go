package mediatype

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

// TestCertificationAge: ratings of several countries as ages.
func TestCertificationAge(t *testing.T) {
	tcs := []struct {
		country, rating string
		want            int
	}{
		{"DE", "12", 12},
		{"DE", "FSK 16", 16},
		{"DE", "0", 0},
		{"US", "PG-13", 13},
		{"US", "R", 17},
		{"US", "TV-MA", 17},
		{"US", "TV-Y7", 7},
		{"US", "NR", -1},
		{"GB", "12A", 12},
		{"GB", "15", 15},
		{"FR", "U", 0},
		{"FR", "-12", 12},
		{"AU", "MA15+", 15},
		{"XX", "Unknown", -1},
		{"DE", "", -1},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := CertificationAge(tc.country, tc.rating); got != tc.want {
			t.Errorf("%s %q: %d, want %d", tc.country, tc.rating, got, tc.want)
		}
	}
}

// TestPickCertification: the first country with a known age.
func TestPickCertification(t *testing.T) {
	certs := []apiexternal_v2.Certification{
		{Country: "US", Rating: "PG-13"},
		{Country: "DE", Rating: "NR"},
		{Country: "GB", Rating: "12A"},
	}

	if c, r, a := PickCertification(certs, "DE", "US"); c != "US" || r != "PG-13" || a != 13 {
		t.Errorf("DE then US: %s %s %d", c, r, a)
	}

	if c, _, a := PickCertification(certs, "GB"); c != "GB" || a != 12 {
		t.Errorf("GB: %s %d", c, a)
	}

	if _, _, a := PickCertification(certs, "FR"); a != -1 {
		t.Errorf("FR: %d", a)
	}
}
