package photos

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// XMP (embedded or the sidecar of darktable, digiKam, Lightroom, Picasa,
// ...): date, rating, GPS, keywords and the persons of face regions. Read
// with patterns rather than a full RDF parser: tools write the same
// property as attribute or as element.

var (
	xmpBagRe = regexp.MustCompile(
		`(?s)<(dc:subject|lr:hierarchicalSubject|digiKam:TagsList|mediapro:CatalogSets|Iptc4xmpExt:PersonInImage|MicrosoftPhoto:LastKeywordXMP)>\s*<rdf:(?:Bag|Seq)>(.*?)</rdf:(?:Bag|Seq)>`,
	)
	xmpLiRe = regexp.MustCompile(`(?s)<rdf:li[^>]*>([^<]*)</rdf:li>`)
	// Face regions: MWG (mwg-rs:Name with Type="Face") and Microsoft's.
	xmpRegionNameRe = regexp.MustCompile(
		`(?:mwg-rs:Name|MPReg:PersonDisplayName)(?:="([^"]*)"|>([^<]*)<)`,
	)
)

// xmpValue is a property written as attribute (prop="v") or element.
func xmpValue(b, prop string) string {
	if i := strings.Index(b, logger.JoinStrings(prop, `="`)); i >= 0 {
		rest := b[i+len(prop)+2:]
		if before, _, ok := strings.Cut(rest, "\""); ok {
			return html.UnescapeString(before)
		}
	}

	if i := strings.Index(b, logger.JoinStrings("<", prop, ">")); i >= 0 {
		rest := b[i+len(prop)+2:]
		if j := strings.Index(rest, logger.JoinStrings("</", prop, ">")); j >= 0 {
			return html.UnescapeString(strings.TrimSpace(rest[:j]))
		}
	}

	return ""
}

// peopleRoots are the keyword hierarchy roots tools put persons under.
var peopleRoots = []string{"people", "persons", "personen", "person", "leute", "who"}

// readXMP adds what an XMP packet says to m: tags and persons always, the
// date, rating and position only where the file had none.
func readXMP(b []byte, m *Meta, source string) {
	s := string(b)

	if m.Taken.IsZero() || m.TakenSource == "name" || m.TakenSource == "file" ||
		m.TakenSource == "exifmod" {
		props := []string{"exif:DateTimeOriginal", "photoshop:DateCreated", "xmp:CreateDate"}
		for propIndex := range props {
			prop := props[propIndex]
			if t, ok := parseExifTime(xmpValue(s, prop)); ok {
				m.Taken, m.TakenSource = t, source
				break
			}
		}
	}

	if r, err := strconv.Atoi(
		xmpValue(s, "xmp:Rating"),
	); err == nil && m.Rating == 0 && r > 0 &&
		r <= 5 {
		m.Rating = r
	}

	if !m.HasGPS {
		if la, ok1 := xmpCoord(xmpValue(s, "exif:GPSLatitude")); ok1 {
			if lo, ok2 := xmpCoord(xmpValue(s, "exif:GPSLongitude")); ok2 && (la != 0 || lo != 0) {
				m.Lat, m.Lon, m.HasGPS = la, lo, true
			}
		}
	}

	add := func(list *[]string, v string) {
		v = strings.TrimSpace(html.UnescapeString(v))
		if v != "" &&
			!slices.ContainsFunc(*list, func(x string) bool { return strings.EqualFold(x, v) }) {
			*list = append(*list, v)
		}
	}

	bagList := xmpBagRe.FindAllStringSubmatch(s, -1)
	for bagIndex := range bagList {
		liList := xmpLiRe.FindAllStringSubmatch(bagList[bagIndex][2], -1)
		for liIndex := range liList {
			v := liList[liIndex][1]

			switch bagList[bagIndex][1] {
			case "Iptc4xmpExt:PersonInImage":
				add(&m.Persons, v)

				continue

			case "dc:subject":
				// Flat keywords: "AC/DC" is one tag, not the tag "DC".
				add(&m.Tags, v)

				continue

			case "lr:hierarchicalSubject", "mediapro:CatalogSets":
				v = strings.ReplaceAll(v, "|", "/")
			}

			// A hierarchy: "People/Anna" is a person, "Places/Berlin/Mitte" the tag "Mitte".
			parts := strings.Split(v, "/")
			if len(parts) > 1 &&
				slices.Contains(peopleRoots, strings.ToLower(strings.TrimSpace(parts[0]))) {
				add(&m.Persons, parts[len(parts)-1])

				continue
			}

			add(&m.Tags, parts[len(parts)-1])
		}
	}

	nList := xmpRegionNameRe.FindAllStringSubmatch(s, -1)
	for nIndex := range nList {
		add(&m.Persons, logger.JoinStrings(nList[nIndex][1], nList[nIndex][2]))
	}

	// A keyword that names a person isn't also a tag.
	m.Tags = slices.DeleteFunc(m.Tags, func(t string) bool {
		return slices.ContainsFunc(
			m.Persons,
			func(p string) bool { return strings.EqualFold(p, t) },
		)
	})
}

// xmpCoord reads XMP's GPS form "51,30.1234N" or "51,30,7.4N".
func xmpCoord(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return 0, false
	}

	ref := s[len(s)-1]
	if !strings.ContainsRune("NSEW", rune(ref)) {
		return 0, false
	}

	var v, div float64 = 0, 1

	items := strings.Split(s[:len(s)-1], ",")
	for itemIndex := range items {
		p := items[itemIndex]

		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return 0, false
		}

		v += f / div

		div *= 60
	}

	if ref == 'S' || ref == 'W' {
		v = -v
	}

	return v, true
}
