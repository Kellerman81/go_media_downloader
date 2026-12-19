package games

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Name is what a game file's name says: No-Intro ("Super Mario World
// (USA)"), GoodTools ("Mario Kart 64 (U) [!]", "[b1]", "[h1C]", "[T+Ger]")
// or eXo ("1942 - The Pacific Air War Gold (1994)").
type Name struct {
	Title  string
	Region string
	Year   int
	Flags  []string
}

var (
	nameGroupRe = regexp.MustCompile(`\(([^)]*)\)|\[([^\]]*)\]`)
	yearRe      = regexp.MustCompile(`^(19[5-9]\d|20[0-4]\d)(-\d\d(-\d\d)?)?$`)
)

// regionCodes are GoodTools' one-letter regions and No-Intro's names.
var regionCodes = map[string]string{
	"u":           "USA",
	"usa":         "USA",
	"e":           "Europe",
	"europe":      "Europe",
	"j":           "Japan",
	"japan":       "Japan",
	"w":           "World",
	"world":       "World",
	"g":           "Germany",
	"germany":     "Germany",
	"f":           "France",
	"france":      "France",
	"i":           "Italy",
	"italy":       "Italy",
	"s":           "Spain",
	"spain":       "Spain",
	"k":           "Korea",
	"korea":       "Korea",
	"a":           "Australia",
	"australia":   "Australia",
	"b":           "Brazil",
	"brazil":      "Brazil",
	"c":           "China",
	"china":       "China",
	"h":           "Netherlands",
	"netherlands": "Netherlands",
	"sw":          "Sweden",
	"sweden":      "Sweden",
	"ue":          "USA, Europe",
	"ju":          "Japan, USA",
	"jue":         "World",
	"uk":          "UK",
	"asia":        "Asia",
	"canada":      "Canada",
}

// ParseName reads a game file name.
func ParseName(file string) Name {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))

	var n Name

	cut := len(base)
	if loc := nameGroupRe.FindStringIndex(base); loc != nil {
		cut = loc[0]
	}

	n.Title = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(base[:cut]), "-_,"))
	if n.Title == "" {
		n.Title = base
	}

	flag := func(f string) {
		if !slices.Contains(n.Flags, f) {
			n.Flags = append(n.Flags, f)
		}
	}

	mList := nameGroupRe.FindAllStringSubmatch(base, -1)
	for mIndex := range mList {
		if mList[mIndex][2] != "" || strings.HasPrefix(mList[mIndex][0], "[") {
			// GoodTools codes in brackets.
			code := strings.ToLower(mList[mIndex][2])

			switch {
			case code == "!":
				flag("verified")
			case strings.HasPrefix(code, "b"):
				flag("bad")
			case strings.HasPrefix(code, "h"):
				flag("hack")
			case strings.HasPrefix(code, "t"):
				flag("translation")
			case strings.HasPrefix(code, "a"):
				flag("alt")
			case strings.HasPrefix(code, "p"):
				flag("pirate")
			case strings.HasPrefix(code, "o"):
				flag("overdump")
			case strings.HasPrefix(code, "f"):
				flag("fixed")
			}

			continue
		}

		for part := range strings.SplitSeq(mList[mIndex][1], ",") {
			part = strings.TrimSpace(part)

			low := strings.ToLower(part)

			switch {
			case yearRe.MatchString(part):
				if n.Year == 0 {
					n.Year, _ = strconv.Atoi(part[:4])
				}

			case regionCodes[low] != "" && n.Region == "":
				n.Region = regionCodes[low]
			case strings.Contains(low, "hack"):
				flag("hack")
			case strings.HasPrefix(low, "beta"):
				flag("beta")
			case strings.HasPrefix(low, "proto"):
				flag("proto")
			case strings.HasPrefix(low, "demo") || strings.HasPrefix(low, "sample") || low == "kiosk":
				flag("demo")
			case low == "unl" || low == "unlicensed" || low == "pirate":
				flag("unlicensed")
			case strings.HasPrefix(low, "pd"):
				flag("homebrew")
			}
		}
	}

	n.Title = articleFirst(n.Title)

	return n
}

// articles No-Intro moves behind the title ("Legend of Zelda, The - A Link
// to the Past").
var articles = []string{"The", "A", "An", "Der", "Die", "Das", "Le", "La", "Les"}

// articleFirst puts a moved article back in front of the main title.
func articleFirst(title string) string {
	main, sub, hasSub := strings.Cut(title, " - ")

	items := articles
	for itemIndex := range items {
		a := items[itemIndex]
		if strings.HasSuffix(main, logger.JoinStrings(", ", a)) {
			main = logger.JoinStrings(a, " ", strings.TrimSuffix(main, logger.JoinStrings(", ", a)))
			break
		}
	}

	if hasSub {
		return logger.JoinStrings(main, " - ", sub)
	}

	return main
}

// Hidden are the flags of files that are left out unless asked for (bad
// dumps, hacks, pirate and overdumped copies).
var Hidden = []string{"bad", "hack", "pirate", "overdump"}

// coverKey is how a title is compared with cover file names: letters and
// digits only (LaunchBox writes ':' and '?' as '_').
func coverKey(s string) string {
	var b strings.Builder

	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}

	return b.String()
}
