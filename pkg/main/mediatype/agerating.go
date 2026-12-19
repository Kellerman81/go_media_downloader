package mediatype

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

// Age ratings of movies and series: the certifications of a country turned
// into the age an account must have (the accounts' age limit compares it).

// letterRatings are the ages of the countries' letter ratings; ratings with
// a number ("12", "FSK 16", "MA15+") need no entry.
var letterRatings = map[string]map[string]int{
	"US": {
		"G": 0, "PG": 6, "PG-13": 13, "R": 17, "NC-17": 18,
		"TV-Y": 0, "TV-G": 0, "TV-Y7": 7, "TV-Y7-FV": 7, "TV-PG": 10, "TV-14": 14, "TV-MA": 17,
	},
	"GB": {"U": 0, "UC": 0, "PG": 8, "12A": 12, "R18": 18},
	"AU": {"E": 0, "G": 0, "PG": 8, "M": 15, "R18+": 18, "X18+": 18},
	"FR": {"U": 0, "TP": 0},
	"NL": {"AL": 0},
	"CA": {"G": 0, "PG": 8, "14A": 14, "18A": 18, "R": 18},
	"BR": {"L": 0, "LIVRE": 0},
	"ES": {"APTA": 0, "TP": 0},
	"IT": {"T": 0},
	"JP": {"G": 0, "PG12": 12, "R15+": 15, "R18+": 18},
}

// unrated are answers that say there is no rating.
var unrated = []string{"NR", "UR", "UNRATED", "NOT RATED", "TBA", "TBC", "E", "EXEMPT"}

// CertificationAge is the age of a country's rating, -1 not known.
func CertificationAge(country, rating string) int {
	r := strings.ToUpper(strings.TrimSpace(rating))
	if r == "" {
		return -1
	}

	if a, ok := letterRatings[strings.ToUpper(country)][r]; ok {
		return a
	}

	items := unrated
	for itemIndex := range items {
		u := items[itemIndex]
		if r == u {
			return -1
		}
	}

	// The first number: "12", "FSK 16", "MA15+", "-12" (France).
	digits := strings.FieldsFunc(r, func(c rune) bool { return !unicode.IsDigit(c) })
	if len(digits) > 0 {
		if n, err := strconv.Atoi(digits[0]); err == nil && n <= 21 {
			return n
		}
	}

	return -1
}

// PickCertification is the rating of the first of the countries that has
// one with a known age: its country, rating and age ("", "", -1 none).
func PickCertification(
	certs []apiexternal_v2.Certification,
	countries ...string,
) (string, string, int) {
	for countryIndex := range countries {
		country := countries[countryIndex]
		for certIndex := range certs {
			c := certs[certIndex]
			if !strings.EqualFold(c.Country, country) {
				continue
			}

			if age := CertificationAge(c.Country, c.Rating); age >= 0 {
				return strings.ToUpper(c.Country), c.Rating, age
			}
		}
	}

	return "", "", -1
}
