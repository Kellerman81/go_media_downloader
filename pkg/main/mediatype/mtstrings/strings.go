// Package mtstrings provides the GetStringsMap function for retrieving
// media-type-specific strings. This package has no imports to avoid circular
// dependencies - media type packages register their string maps during init().
package mtstrings

// registry holds registered string maps by media type.
var registry = make(map[uint]map[string]string)

// Register adds a string map for the specified media type.
// This should be called from init() in each media type package.
func Register(mediaType uint, stringsMap map[string]string) {
	registry[mediaType] = stringsMap
}

// GetStringsMap returns a type-specific string for the given key and media type.
// Returns empty string if key is not found for the given type.
func GetStringsMap(isType uint, key string) string {
	if m, ok := registry[isType]; ok {
		return m[key]
	}

	return ""
}

// refusedForGood finds the files of the *_file_unmatcheds tables the import
// refuses because of the file itself (structure's errWrongRuntime and
// errCheckSubFiles end parsed_data): trying them again gives the same answer.
const refusedForGood = "(parsed_data like '% Error: wrong runtime' or parsed_data like '% Error: check sub files')"

const (
	// UnmatchedFresh ends the queries for the unmatched files that aren't tried
	// again yet: those of the last ? hours, and files refused for good a day
	// after they were first refused only every 3 days.
	UnmatchedFresh = "where (last_checked > datetime('now','-'||?||' hours') or last_checked is null" +
		" or (" + refusedForGood + " and created_at < datetime('now','-1 days') and last_checked > datetime('now','-3 days')))"

	// UnmatchedOld ends the query that drops the unmatched files not tried
	// for ? hours; the ones refused for good stay as long as UnmatchedFresh
	// needs them.
	UnmatchedOld = "where (last_checked < datetime('now','-'||?||' hours') and last_checked is not null" +
		" and (last_checked < datetime('now','-4 days') or not " + refusedForGood + "))"
)
