// Package comics scans the comic and manga collections of the
// [[media.comics]] groups, reads their archives page by page and looks
// the series up on Comic Vine and AniList.
package comics

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Extensions are the files of a collection: the archives read page by
// page and the documents the browser shows.
var Extensions = map[string]string{
	".cbz": "cbz", ".zip": "cbz",
	".cbr": "cbr", ".rar": "cbr",
	".cb7": "cb7", ".7z": "cb7",
	".pdf": "pdf", ".epub": "epub",
}

// Name is what a file or folder name tells.
type Name struct {
	Title  string // the name without number, year and tags
	Number string // issue, volume or chapter (NormNumber; "" none)
	Unit   string // issue, volume, chapter ("" none)
	Volume string // the volume of an issue ("Batman Vol. 2 #3": 2; "" none)
	Year   int
}

var (
	tagRe = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	// yearRe: "(2016)", "(May 2016)", "(2016-05)".
	yearRe  = regexp.MustCompile(`\((?:[A-Za-z]+\.?\s+)?((?:19|20)\d{2})(?:-\d{1,2})?\)`)
	parenRe = regexp.MustCompile(`\([^)]*\)`)
	// ofRe is a count after the number: "03 of 06" (in brackets already gone).
	ofRe = regexp.MustCompile(`(?i)\s+of\s+\d+\b`)
	// volYearRe: a volume named by its start year ("Batman v2016 001").
	volYearRe = regexp.MustCompile(`(?i)(?:^|[\s_\-])v((?:19|20)\d{2})\b`)
	volumeRe  = regexp.MustCompile(
		`(?i)(?:^|[\s_.\-])(?:v|vol\.?|volume|band|tome|t)\s*(\d+(?:\.\d+)?)\b`,
	)
	chapterRe = regexp.MustCompile(
		`(?i)(?:^|[\s_.\-])(?:c|ch\.?|chapter|chap\.?|kapitel)\s*(\d+(?:\.\d+)?)\b`,
	)
	// An issue number: negative ("-1"), with decimals ("12.5"), a half
	// ("½", "1/2"), or a letter suffix ("001.MU", "1AU", "001.NOW", "5A").
	issueNum = `(-?\d{1,4}(?:\.\d+)?(?:\.?[A-Za-z]{1,4})?|\d*\s?½|1/2)`
	hashRe   = regexp.MustCompile(logger.JoinStrings(`#\s*`, issueNum))
	numberRe = regexp.MustCompile(logger.JoinStrings(`(?:^|[\s_\-])`, issueNum, `(?:$|[\s_\-])`))
	spaceRe  = regexp.MustCompile(`[\s_]+`)
	// sceneDotRe are the dots of "Batman.001.2016": not between digits (a
	// decimal) unless a year follows.
	sceneDotRe = regexp.MustCompile(`(\d)\.((?:19|20)\d{2})(?:\.|$)`)
	sceneSepRe = regexp.MustCompile(`([^\d])\.|\.([^\d])`)
	plainYear  = regexp.MustCompile(`^(?:19|20)\d{2}$`)
)

// NormNumber is an issue number as compared and stored: no leading zeros,
// no trailing decimal zeros, halves as .5, a letter suffix upper case and
// without a dot ("001" 1, "000" 0, "-01" -1, "12.50" 12.5, "½" 0.5,
// "001.MU" 1MU, "1.au" 1AU); "" for none.
func NormNumber(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if s == "" {
		return ""
	}

	s = strings.ReplaceAll(strings.ReplaceAll(s, "1/2", "½"), ",", ".")

	half := strings.Contains(s, "½")

	s = strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "½", "")

	neg := strings.HasPrefix(s, "-")

	s = strings.TrimPrefix(s, "-")

	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}

	whole, rest := s[:i], s[i:]

	frac := ""
	if strings.HasPrefix(rest, ".") {
		j := 1
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}

		frac, rest = rest[1:j], rest[j:]
	}

	suffix := strings.ToUpper(strings.TrimPrefix(rest, "."))
	for _, r := range suffix {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return strings.ToUpper(strings.TrimSpace(s)) // not a number we know
		}
	}

	if whole == "" && !half {
		return suffix
	}

	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}

	if half {
		if frac == "" || strings.Trim(frac, "0") == "" {
			frac = "5"
		}
	}

	frac = strings.TrimRight(frac, "0")

	out := whole
	if frac != "" {
		out = logger.JoinStrings(out, ".", frac)
	}

	if neg && out != "0" {
		out = logger.JoinStrings("-", out)
	}

	return logger.JoinStrings(out, suffix)
}

// ParseName reads a file name (with or without extension) or folder name:
// "Batman 001 (2016).cbz", "One Piece v01.cbz", "Berserk - Chapter 350",
// "Saga #12 (2013) (Digital) [Zone-Empire].cbr", "Batman v2016 003 (of 06)",
// "Wolverine 001.MU (2016)", "Batman.001.2016.cbz".
func ParseName(name string) Name {
	base := name
	if _, ok := Extensions[strings.ToLower(filepath.Ext(base))]; ok {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}

	// Scene names with dots instead of spaces.
	if !strings.ContainsAny(base, " _") && strings.Count(base, ".") >= 2 {
		base = sceneDotRe.ReplaceAllString(base, "$1 ($2) ")
		base = sceneSepRe.ReplaceAllString(base, "$1 $2")
	}

	var n Name

	if m := yearRe.FindStringSubmatch(base); m != nil {
		n.Year, _ = strconv.Atoi(m[1])
	}

	clean := parenRe.ReplaceAllString(tagRe.ReplaceAllString(base, " "), " ")

	clean = ofRe.ReplaceAllString(clean, " ")

	if loc := volYearRe.FindStringSubmatchIndex(clean); loc != nil {
		if n.Year == 0 {
			n.Year, _ = strconv.Atoi(clean[loc[2]:loc[3]])
		}

		clean = logger.JoinStrings(clean[:loc[0]], " ", clean[loc[1]:])
	}

	cut := len(clean)

	items := []struct {
		re   *regexp.Regexp
		unit string
	}{{volumeRe, "volume"}, {chapterRe, "chapter"}, {hashRe, "issue"}, {numberRe, "issue"}}
	for itemIndex := range items {
		p := items[itemIndex]
		loc := p.re.FindStringSubmatchIndex(clean)

		if p.re == numberRe {
			// A plain number: the last one ("2000 AD 2150"); a year after
			// an issue number is the year ("Batman 001 2016").
			all := allNumbers(clean)
			if len(all) > 1 && plainYear.MatchString(clean[all[len(all)-1][2]:all[len(all)-1][3]]) {
				if n.Year == 0 {
					n.Year, _ = strconv.Atoi(clean[all[len(all)-1][2]:all[len(all)-1][3]])
				}

				all = all[:len(all)-1]
			}

			if len(all) > 0 {
				loc = all[len(all)-1]
			}
		}

		if loc == nil {
			continue
		}

		n.Number = NormNumber(clean[loc[2]:loc[3]])
		n.Unit = p.unit
		cut = loc[0]

		// "Batman Vol. 2 #3" is issue 3 of the second volume, not volume 2.
		if p.re == volumeRe {
			if h := hashRe.FindStringSubmatchIndex(clean[loc[1]:]); h != nil {
				n.Volume = n.Number
				n.Number = NormNumber(clean[loc[1]+h[2] : loc[1]+h[3]])
				n.Unit = "issue"
			}
		}

		break
	}

	title := strings.Trim(spaceRe.ReplaceAllString(clean[:cut], " "), " -_.,")
	if title == "" {
		title = strings.Trim(spaceRe.ReplaceAllString(clean, " "), " -_.,")
	}

	// A year between title and number ("Batman 2016 001") is the year, not
	// part of the title; a later one is ("Spider-Man 2099 001").
	if i := strings.LastIndexByte(title, ' '); n.Number != "" && i > 0 &&
		plainYear.MatchString(title[i+1:]) {
		if y, _ := strconv.Atoi(title[i+1:]); y <= time.Now().Year()+1 {
			if n.Year == 0 {
				n.Year = y
			}

			title = strings.TrimRight(title[:i], " -_.,")
		}
	}

	n.Title = title

	return n
}

// allNumbers finds every plain number (numberRe), also those sharing a
// separator ("001 2016": the space after 001 is the one before 2016).
func allNumbers(s string) [][]int {
	var out [][]int

	for pos := 0; pos < len(s); {
		loc := numberRe.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			break
		}

		for locIndex := range loc {
			if loc[locIndex] >= 0 {
				loc[locIndex] += pos
			}
		}

		out = append(out, loc)

		next := loc[1]
		if next > loc[3] {
			next-- // give the trailing separator back
		}

		if next <= pos {
			next = pos + 1
		}

		pos = next
	}

	return out
}

// SeriesName is the name and year of a series folder ("Batman (2016)").
func SeriesName(folder string) (string, int) {
	year := 0
	if m := yearRe.FindStringSubmatch(folder); m != nil {
		year, _ = strconv.Atoi(m[1])
	}

	name := strings.Trim(
		spaceRe.ReplaceAllString(
			parenRe.ReplaceAllString(tagRe.ReplaceAllString(folder, " "), " "),
			" ",
		),
		" -_.,",
	)
	if name == "" {
		name = folder
	}

	return name, year
}

// Number is a number of a range ("1-12") as stored ("0", "1", "12.5").
func Number(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// ComicTitle is a comic's title: its series with the number ("Saga #12",
// "One Piece Vol. 3", "Berserk Ch. 350").
func ComicTitle(series, number, unit string) string {
	switch {
	case number == "":
		return series
	case unit == "volume":
		return logger.JoinStrings(series, " Vol. ", number)
	case unit == "chapter":
		return logger.JoinStrings(series, " Ch. ", number)
	}

	return logger.JoinStrings(series, " #", number)
}

// ParseNumbers reads numbers like "1-12, 15, 20.5" (at most 1000).
func ParseNumbers(s string) []float64 {
	var out []float64

	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		if a, b, ok := strings.Cut(part, "-"); ok {
			from, err1 := strconv.Atoi(strings.TrimSpace(a))
			to, err2 := strconv.Atoi(strings.TrimSpace(b))

			if err1 != nil || err2 != nil || from < 0 || to < from {
				continue
			}

			for n := from; n <= to && len(out) < 1000; n++ {
				out = append(out, float64(n))
			}

			continue
		}

		if n, err := strconv.ParseFloat(part, 64); err == nil && n >= 0 && len(out) < 1000 {
			out = append(out, n)
		}
	}

	return out
}
