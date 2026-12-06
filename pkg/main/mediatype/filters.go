package mediatype

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// The filters the exports and the Library share: an entry's people, years
// and folders. Several values of one filter are alternatives (any of them).

// PeopleCond is the condition "the entry with metadata row dbID has the
// person ?" (cast for movies and series, artists for albums, authors for
// audiobooks and books), with one argument, the name (case ignored). ""
// for a type without people.
func PeopleCond(libType, dbID string) string {
	var names string

	switch libType {
	case "movie", "series":
		names = "SELECT mc.name AS n FROM media_cast mc WHERE mc.kind = '" + libType + "' AND mc.db_id = " + dbID
	case "album":
		names = "SELECT ar.name AS n FROM dbalbum_artists aa INNER JOIN dbartists ar ON ar.id = aa.dbartist_id WHERE aa.dbalbum_id = " + dbID
	case "audiobook":
		names = "SELECT au.name AS n FROM dbaudiobook_authors ba INNER JOIN dbauthors au ON au.id = ba.dbauthor_id " +
			"WHERE ba.dbaudiobook_id = " + dbID
	case "book":
		names = "SELECT au.name AS n FROM dbbooks bk INNER JOIN dbauthors au ON au.id = bk.dbauthor_id WHERE bk.id = " + dbID
	default:
		return ""
	}

	return "EXISTS (SELECT 1 FROM (" + names + ") WHERE lower(n) = lower(?))"
}

// AnyOf joins conditions as alternatives: " AND (a OR b)", "" for none.
func AnyOf(conds []string) string {
	if len(conds) == 0 {
		return ""
	}

	return " AND (" + strings.Join(conds, " OR ") + ")"
}

// PeopleFilter is the filter "one of these people" for the type.
func PeopleFilter(libType, dbID string, people []string) (string, []any) {
	cond := PeopleCond(libType, dbID)
	if cond == "" {
		return "", nil
	}

	var (
		conds []string
		args  []any
	)

	for _, p := range people {
		if p = strings.TrimSpace(p); p != "" {
			conds = append(conds, cond)
			args = append(args, p)
		}
	}

	return AnyOf(conds), args
}

// YearsFilter is the filter "in one of these years or ranges" (2005,
// 1990-1999, -1980, 2010-; config.ExportYearRange) on the year expression.
func YearsFilter(year string, years []string) (string, []any) {
	var (
		conds []string
		args  []any
	)

	for _, y := range years {
		from, to, ok := config.ExportYearRange(y)
		if !ok {
			continue
		}

		switch {
		case from > 0 && to > 0:
			conds = append(conds, year+" BETWEEN ? AND ?")
			args = append(args, from, to)
		case from > 0:
			conds = append(conds, year+" >= ?")
			args = append(args, from)
		default:
			conds = append(conds, "("+year+" > 0 AND "+year+" <= ?)")
			args = append(args, to)
		}
	}

	return AnyOf(conds), args
}

// FoldersFilter is the filter "with a file below one of these folders" on
// the files table (its column fk = the entry id expression).
func FoldersFilter(files, fk, id string, folders []string) (string, []any) {
	var (
		conds []string
		args  []any
	)

	for _, d := range folders {
		if d = strings.TrimRight(strings.TrimSpace(d), `/\`); d != "" {
			conds = append(conds, "EXISTS (SELECT 1 FROM "+files+" f WHERE f."+fk+" = "+id+" AND f.location LIKE ? ESCAPE '\\')")
			args = append(args, LikePrefix(d))
		}
	}

	return AnyOf(conds), args
}

// LikePrefix is the LIKE pattern of the paths below the folder d.
func LikePrefix(d string) string {
	esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(d)

	// Windows installs store backslashes.
	if strings.Contains(d, `\`) && !strings.Contains(d, "/") {
		return esc + `\\%`
	}

	return esc + "/%"
}

// SplitValues splits a filter value of the Library's address: entries
// separated by "|" (names and folders) or, for years, also by ",".
func SplitValues(v string, years bool) []string {
	sep := func(r rune) bool { return r == '|' || (years && r == ',') }

	var out []string

	for _, p := range strings.FieldsFunc(v, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}
