package games

import (
	"strconv"
	"strings"
	"unicode"
)

// AgeRating is the rating of a game by an organization: Organization
// "PEGI", "USK", "ESRB", "CERO", "ACB", "CLASS_IND" or "GRAC", Rating its
// category as IGDB or TheGamesDB name it ("Twelve", "12", "T", "CERO_B").
type AgeRating struct {
	Organization string
	Rating       string
}

// ageOrgs is the order ratings are shown in; the first with a known age
// gives the game's age.
var ageOrgs = []string{"PEGI", "USK", "ESRB", "ACB", "CERO", "CLASS_IND", "GRAC"}

var ageWords = map[string]string{
	"zero":     "0",
	"three":    "3",
	"six":      "6",
	"seven":    "7",
	"ten":      "10",
	"twelve":   "12",
	"fourteen": "14",
	"fifteen":  "15",
	"sixteen":  "16",
	"eighteen": "18",
}

// letterAges are the ages of the letter ratings.
var letterAges = map[string]map[string]int{
	"ESRB": {"EC": 3, "E": 0, "E10": 10, "E10+": 10, "T": 13, "M": 17, "AO": 18},
	"CERO": {"A": 0, "B": 12, "C": 15, "D": 17, "Z": 18},
	"ACB": {
		"G":     0,
		"PG":    8,
		"M":     15,
		"MA15":  15,
		"MA15+": 15,
		"R18":   18,
		"R18+":  18,
		"RC":    18,
	},
	"CLASS_IND": {"L": 0},
	"GRAC":      {"ALL": 0},
}

// cleanRating is a rating as shown: without the organization's prefix,
// number words as digits ("Twelve" 12, "CERO_B" B).
func cleanRating(org, rating string) string {
	r := strings.TrimSpace(rating)
	if p := org + "_"; len(r) > len(p) && strings.EqualFold(r[:len(p)], p) {
		r = r[len(p):]
	}

	if d, ok := ageWords[strings.ToLower(r)]; ok {
		return d
	}

	if strings.EqualFold(r, "E10") {
		return "E10+"
	}

	return r
}

// ageOf is the age of a rating, -1 unknown (pending, testing).
func ageOf(org, rating string) int {
	r := cleanRating(org, rating)

	if a, ok := letterAges[org][strings.ToUpper(r)]; ok {
		return a
	}

	digits := strings.TrimFunc(strings.Map(func(c rune) rune {
		if unicode.IsDigit(c) {
			return c
		}

		return ' '
	}, r), unicode.IsSpace)

	if f := strings.Fields(digits); len(f) > 0 {
		if n, err := strconv.Atoi(f[0]); err == nil {
			return n
		}
	}

	return -1
}

// ageRatings are the ratings as text ("PEGI 12, ESRB T") and the age of
// the first organization of ageOrgs that has a known one (0 none).
func ageRatings(ratings []AgeRating) (string, int) {
	var (
		parts []string
		age   = -1
	)

	add := func(r AgeRating, org string) {
		text := org + " " + cleanRating(org, r.Rating)
		for _, p := range parts {
			if p == text {
				return
			}
		}

		parts = append(parts, text)

		if a := ageOf(org, r.Rating); age < 0 && a >= 0 {
			age = a
		}
	}

	for _, org := range ageOrgs {
		for _, r := range ratings {
			if strings.EqualFold(r.Organization, org) {
				add(r, org)
			}
		}
	}

	for _, r := range ratings {
		known := false
		for _, org := range ageOrgs {
			known = known || strings.EqualFold(r.Organization, org)
		}

		if !known && r.Organization != "" {
			add(r, strings.ToUpper(r.Organization))
		}
	}

	return strings.Join(parts, ", "), max(age, 0)
}
