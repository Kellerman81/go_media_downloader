package api

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// ---------------------------------------------------------------------------
// Single source of truth for the generic SQLite admin table browser's
// per-table filters.
//
// This used to be split across three independently hand-maintained lists
// that had already drifted out of sync at least once (see FINDINGS_LOG.md,
// "api/ — Generic SQLite table browser"):
//   - getFilterableFieldsForTable (web.go)                 — UI inputs
//   - renderCustomFilters's fallback switch (web_grids.go) — more UI inputs
//   - buildCustomFilters's filterMappings + switch (web_database.go) — SQL
//
// filterFieldDefs is now the one place a table's filter fields are defined.
// renderCustomFilters (UI) and buildCustomFilters (SQL) both read from it
// instead of maintaining their own list.
//
// Where the old code applied more than one SQL fragment for the very same
// field on the very same table (the generic map and the legacy switch often
// both fired — sometimes with identical columns, sometimes with a
// differently-qualified column, sometimes with a different operator), this
// is preserved verbatim as multiple entries in that field's Clauses slice
// rather than "simplified" to a single net-effect clause — that keeps this a
// pure, provably-equivalent refactor instead of a behavior change disguised
// as one.
// ---------------------------------------------------------------------------

// filterOp identifies how a filterClause turns a submitted value into a SQL
// WHERE fragment.
type filterOp int

const (
	opLike      filterOp = iota // Column LIKE '%value%'
	opEq                        // Column = value
	opGte                       // Column >= value
	opDateEq                    // DATE(Column) = value
	opNullPair                  // value "1" -> Column IS NOT NULL, "0" -> Column IS NULL (no bind arg)
	opLiteral01                 // value "1" -> Column = 1, "0" -> Column = 0 (literal, no bind arg)
	opRaw                       // RawSQL template; RawArgs(value) supplies the bind args
)

// filterClause is one SQL WHERE fragment applied when its field's query
// parameter is non-empty.
type filterClause struct {
	Column  string
	Op      filterOp
	RawSQL  string
	RawArgs func(value string) []any

	// Legacy marks a clause that originated in the old generic filterMappings
	// map (as opposed to the old "legacy switch"). buildCustomFilters's
	// dynamic generic "_id" catch-all only skipped fields that were already
	// present in that old map — this flag reproduces that exact, narrower
	// exclusion set so the catch-all's behavior is unchanged too.
	Legacy bool
}

func like(column string) filterClause      { return filterClause{Column: column, Op: opLike} }
func eqCol(column string) filterClause     { return filterClause{Column: column, Op: opEq} }
func gte(column string) filterClause       { return filterClause{Column: column, Op: opGte} }
func dateEq(column string) filterClause    { return filterClause{Column: column, Op: opDateEq} }
func nullPair(column string) filterClause  { return filterClause{Column: column, Op: opNullPair} }
func literal01(column string) filterClause { return filterClause{Column: column, Op: opLiteral01} }

func rawClause(sql string, args func(string) []any) filterClause {
	return filterClause{Op: opRaw, RawSQL: sql, RawArgs: args}
}

// legacyClause marks c as having originated in the old filterMappings map.
func legacyClause(c filterClause) filterClause {
	c.Legacy = true
	return c
}

// apply evaluates the clause for a submitted value, returning the SQL
// fragment and its bind args. ok is false when the clause does not fire for
// this value (opNullPair/opLiteral01 with a value other than "1"/"0").
func (c filterClause) apply(value string) (cond string, args []any, ok bool) {
	switch c.Op {
	case opLike:
		return logger.JoinStrings(
			c.Column,
			" LIKE ?",
		), []any{
			logger.JoinStrings("%", value, "%"),
		}, true

	case opEq:
		return logger.JoinStrings(c.Column, " = ?"), []any{value}, true
	case opGte:
		return logger.JoinStrings(c.Column, " >= ?"), []any{value}, true
	case opDateEq:
		return logger.JoinStrings("DATE(", c.Column, ") = ?"), []any{value}, true
	case opNullPair:
		switch value {
		case "1":
			return logger.JoinStrings(c.Column, " IS NOT NULL"), nil, true
		case "0":
			return logger.JoinStrings(c.Column, " IS NULL"), nil, true
		default:
			return "", nil, false
		}

	case opLiteral01:
		switch value {
		case "1":
			return logger.JoinStrings(c.Column, " = 1"), nil, true
		case "0":
			return logger.JoinStrings(c.Column, " = 0"), nil, true
		default:
			return "", nil, false
		}

	case opRaw:
		return c.RawSQL, c.RawArgs(value), true
	default:
		return "", nil, false
	}
}

// tableFilterField is one filterable field for one admin DB browser table:
// how to render its filter UI (if any — some fields are SQL-only, reachable
// only via a crafted query string, exactly as before this refactor) and how
// to translate a submitted value into one or more SQL WHERE fragments.
type tableFilterField struct {
	Field string // matches the "filter-<Field>" query param / input id

	// UI. Label == "" means: render no input for this field (it only ever
	// affected SQL before this refactor too — several such gaps existed
	// pre-existing between the old UI list and the old SQL list).
	Label        string
	Widget       string // "text","number","datetime-local","date","select","select-quality"
	Placeholder  string
	Options      []string // static <select> values, parallel to OptionLabels
	OptionLabels []string

	Clauses []filterClause
}

// yesNoOptions/yesNoLabels is the "All/No/Yes" select shape repeated across
// most boolean columns.
var (
	yesNoOptions = []string{"", "0", "1"}
	yesNoLabels  = []string{"All", "No", "Yes"}

	downloadStateOptions = []string{
		"", "added", "downloading", "completed", "processed", "failed", "rejected", "removed",
	}
	downloadStateLabels = []string{
		"All", "Added", "Downloading", "Completed", "Processed", "Failed", "Rejected", "Removed",
	}
)

// downloadStateFilter filters a history table by its download state.
func downloadStateFilter(table string) tableFilterField {
	return tableFilterField{
		Field:        "download_state",
		Label:        "Download State",
		Widget:       "select",
		Options:      downloadStateOptions,
		OptionLabels: downloadStateLabels,
		Clauses: []filterClause{
			legacyClause(eqCol(logger.JoinStrings(table, ".download_state"))),
			eqCol(logger.JoinStrings(table, ".download_state")),
		},
	}
}

// filterFieldDefs is the single source of truth described above.
var filterFieldDefs = map[string][]tableFilterField{
	"dbmovies": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{legacyClause(like("title"))},
		},
		{
			Field:       "year",
			Label:       "Year",
			Widget:      "number",
			Placeholder: "Year...",
			Clauses:     []filterClause{legacyClause(eqCol("year"))},
		},
		{
			Field:       "imdb_id",
			Label:       "IMDB ID",
			Widget:      "text",
			Placeholder: "tt1234567...",
			Clauses:     []filterClause{legacyClause(like("imdb_id"))},
		},
		{
			Field:       "vote_average",
			Label:       "Vote Average",
			Widget:      "number",
			Placeholder: "Rating...",
			Clauses:     []filterClause{legacyClause(gte("vote_average"))},
		},
		{
			Field:       "runtime",
			Label:       "Runtime",
			Widget:      "number",
			Placeholder: "Minutes...",
			Clauses:     []filterClause{legacyClause(gte("runtime"))},
		},
		{
			Field:       "original_language",
			Label:       "Language",
			Widget:      "text",
			Placeholder: "en, de, fr...",
			Clauses:     []filterClause{legacyClause(eqCol("original_language"))},
		},
		{
			Field:        "adult",
			Label:        "Adult Content",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("adult"))},
		},
		{
			Field:       "status",
			Label:       "Status",
			Widget:      "text",
			Placeholder: "Status...",
			Clauses:     []filterClause{legacyClause(like("status"))},
		},
	},
	"movies": {
		{
			Field:       "title",
			Label:       "Movie Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbmovies.title")},
		},
		{
			Field:       "imdb_id",
			Label:       "IMDB ID",
			Widget:      "text",
			Placeholder: "Filter by IMDB ID...",
			Clauses:     []filterClause{like("dbmovies.imdb_id")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality profile...",
			Clauses: []filterClause{
				legacyClause(like("quality_profile")),
				eqCol("movies.quality_profile"),
			},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("movies.listname")},
		},
		{
			Field:       "rootpath",
			Label:       "Root Path",
			Widget:      "text",
			Placeholder: "Path...",
			Clauses:     []filterClause{legacyClause(like("rootpath")), like("movies.rootpath")},
		},
		{
			Field:        "quality_reached",
			Label:        "Quality Reached",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("quality_reached")),
				eqCol("movies.quality_reached"),
			},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("missing")), eqCol("movies.missing")},
		},
		// SQL-only (no live UI input — the dead renderCustomFilters fallback
		// for "movies" never renders because getFilterableFieldsForTable
		// already had entries for this table).
		{Field: "year", Clauses: []filterClause{eqCol("dbmovies.year")}},
	},
	"dbseries": {
		{
			Field:       "seriename",
			Label:       "Series Name",
			Widget:      "text",
			Placeholder: "Filter by series name...",
			Clauses:     []filterClause{legacyClause(like("seriename")), like("seriename")},
		},
		{
			Field:       "status",
			Label:       "Status",
			Widget:      "text",
			Placeholder: "Status...",
			Clauses:     []filterClause{legacyClause(like("status"))},
		},
		{
			Field:       "genre",
			Label:       "Genre",
			Widget:      "text",
			Placeholder: "Genre...",
			Clauses:     []filterClause{legacyClause(like("genre"))},
		},
		{
			Field:       "imdb_id",
			Label:       "IMDB ID",
			Widget:      "text",
			Placeholder: "tt1234567...",
			Clauses:     []filterClause{legacyClause(like("imdb_id"))},
		},
		{
			Field:       "thetvdb_id",
			Label:       "TVDB ID",
			Widget:      "number",
			Placeholder: "TVDB ID...",
			Clauses:     []filterClause{legacyClause(eqCol("thetvdb_id")), eqCol("thetvdb_id")},
		},
	},
	"qualities": {
		{
			Field:        "type",
			Label:        "Type",
			Widget:       "select",
			Options:      qualityTypeFilter(true),
			OptionLabels: qualityTypeFilter(false),
			Clauses:      []filterClause{legacyClause(eqCol("type")), eqCol("type")},
		},
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Quality name...",
			Clauses:     []filterClause{legacyClause(like("name")), like("name")},
		},
		{
			Field:       "regex",
			Label:       "Regex",
			Widget:      "text",
			Placeholder: "Regular expression...",
			Clauses:     []filterClause{legacyClause(like("regex"))},
		},
		{
			Field:       "strings",
			Label:       "Strings",
			Widget:      "text",
			Placeholder: "String patterns...",
			Clauses:     []filterClause{legacyClause(like("strings"))},
		},
		{
			Field:       "priority",
			Label:       "Priority",
			Widget:      "number",
			Placeholder: "Priority...",
			Clauses:     []filterClause{legacyClause(eqCol("priority")), eqCol("priority")},
		},
		{
			Field:        "use_regex",
			Label:        "Use Regex",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("use_regex")), eqCol("use_regex")},
		},
	},
	"series": {
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("series.listname")},
		},
		{
			Field:       "rootpath",
			Label:       "Root Path",
			Widget:      "text",
			Placeholder: "Path...",
			Clauses:     []filterClause{legacyClause(like("rootpath")), like("series.rootpath")},
		},
		// SQL-only (dead UI — "series" already has entries above, so
		// renderCustomFilters's dynamic fallback for it never renders).
		{Field: "seriename", Clauses: []filterClause{like("dbseries.seriename")}},
		{Field: "dont_upgrade", Clauses: []filterClause{eqCol("series.dont_upgrade")}},
		{Field: "dont_search", Clauses: []filterClause{eqCol("series.dont_search")}},
		{Field: "search_specials", Clauses: []filterClause{eqCol("series.search_specials")}},
		{Field: "ignore_runtime", Clauses: []filterClause{eqCol("series.ignore_runtime")}},
	},
	"movie_files": {
		{
			Field:       "movie_id",
			Label:       "Movie ID",
			Widget:      "text",
			Placeholder: "Movie ID...",
			Clauses:     []filterClause{eqCol("movie_files.movie_id")},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("movie_files.filename"),
			},
		},
		{
			Field:       "extension",
			Label:       "Extension",
			Widget:      "text",
			Placeholder: "Extension...",
			Clauses:     []filterClause{legacyClause(eqCol("extension"))},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses: []filterClause{
				legacyClause(like("quality_profile")),
				like("movie_files.quality_profile"),
			},
		},
		// SQL-only (dead UI text field from the unreachable renderCustomFilters fallback).
		{
			Field: "resolution",
			Clauses: []filterClause{
				rawClause(
					"movie_files.resolution_id IN (SELECT id FROM qualities WHERE type = 1 AND name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
	},
	"serie_episode_files": {
		{
			Field:       "serie_episode_id",
			Label:       "Episode ID",
			Widget:      "text",
			Placeholder: "Episode ID...",
			Clauses:     []filterClause{eqCol("serie_episode_files.serie_episode_id")},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("serie_episode_files.filename"),
			},
		},
		{
			Field:       "extension",
			Label:       "Extension",
			Widget:      "text",
			Placeholder: "Extension...",
			Clauses:     []filterClause{legacyClause(eqCol("extension"))},
		},
		// SQL-only.
		{
			Field:   "quality_profile",
			Clauses: []filterClause{like("serie_episode_files.quality_profile")},
		},
		{
			Field: "resolution",
			Clauses: []filterClause{
				rawClause(
					"serie_episode_files.resolution_id IN (SELECT id FROM qualities WHERE type = 1 AND name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
	},
	"dbmovie_titles": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses: []filterClause{
				legacyClause(like("dbmovie_titles.title")),
				like("dbmovie_titles.title"),
			},
		},
		{
			Field:       "movie_title",
			Label:       "Movie Name",
			Widget:      "text",
			Placeholder: "Filter by movie name...",
			Clauses: []filterClause{
				legacyClause(like("dbmovies.title")),
				like("dbmovies.title"),
			},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses: []filterClause{
				legacyClause(like("dbmovie_titles.region")),
				like("dbmovie_titles.region"),
			},
		},
	},
	"job_histories": {
		{
			Field:       "job_type",
			Label:       "Job Type",
			Widget:      "text",
			Placeholder: "Job type...",
			Clauses:     []filterClause{legacyClause(like("job_type")), like("job_type")},
		},
		{
			Field:       "job_group",
			Label:       "Job Group",
			Widget:      "text",
			Placeholder: "Job group...",
			Clauses:     []filterClause{legacyClause(like("job_group")), like("job_group")},
		},
		{
			Field:       "job_category",
			Label:       "Job Category",
			Widget:      "text",
			Placeholder: "Job category...",
			Clauses:     []filterClause{legacyClause(like("job_category")), like("job_category")},
		},
		{
			Field:       "started",
			Label:       "Started After",
			Widget:      "datetime-local",
			Placeholder: "Start date...",
			Clauses:     []filterClause{legacyClause(gte("started"))},
		},
		{
			Field:       "ended",
			Label:       "Ended After",
			Widget:      "datetime-local",
			Placeholder: "End date...",
			Clauses:     []filterClause{legacyClause(gte("ended")), nullPair("ended")},
		},
		// SQL-only (different query param than "started"; no live UI).
		{Field: "started_date", Clauses: []filterClause{dateEq("started")}},
	},
	// Book tables
	"dbcomics": {
		{
			Field:       "title",
			Label:       "Comic Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:       "series_name",
			Label:       "Series",
			Widget:      "text",
			Placeholder: "Series...",
			Clauses:     []filterClause{like("series_name")},
		},
		{
			Field:       "kind",
			Label:       "Kind",
			Widget:      "text",
			Placeholder: "comic or manga",
			Clauses:     []filterClause{like("kind")},
		},
		{
			Field:       "publisher",
			Label:       "Publisher",
			Widget:      "text",
			Placeholder: "Publisher...",
			Clauses:     []filterClause{like("publisher")},
		},
	},
	"comics": {
		{
			Field:       "title",
			Label:       "Comic Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbcomics.title")},
		},

		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("comics.listname")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("missing")), eqCol("comics.missing")},
		},
		{
			Field:        "quality_reached",
			Label:        "Quality Reached",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("quality_reached")),
				eqCol("comics.quality_reached"),
			},
		},
		// SQL-only.
		{Field: "rootpath", Clauses: []filterClause{legacyClause(like("rootpath"))}},
		{Field: "dont_upgrade", Clauses: []filterClause{legacyClause(eqCol("dont_upgrade"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
		{Field: "blacklisted", Clauses: []filterClause{legacyClause(eqCol("blacklisted"))}},
	},
	"comic_files": {
		{
			Field:       "comic_id",
			Label:       "Comic ID",
			Widget:      "text",
			Placeholder: "Comic ID...",
			Clauses:     []filterClause{eqCol("comic_files.comic_id")},
		},
		{
			Field:       "title",
			Label:       "Comic Title",
			Widget:      "text",
			Placeholder: "Comic title...",
			Clauses:     []filterClause{like("dbcomics.title")},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("comic_files.filename"),
			},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		// SQL-only.
		{Field: "extension", Clauses: []filterClause{legacyClause(eqCol("extension"))}},
		{Field: "format", Clauses: []filterClause{legacyClause(eqCol("format"))}},
		{Field: "quality_profile", Clauses: []filterClause{legacyClause(like("quality_profile"))}},
	},
	"comic_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "File Path",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("filepath")), like("filepath")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), like("listname")},
		},
	},
	"comic_histories": {
		downloadStateFilter("comic_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Release title...",
			Clauses: []filterClause{
				legacyClause(like("comic_histories.title")),
				like("comic_histories.title"),
			},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Indexer...",
			Clauses:     []filterClause{legacyClause(like("indexer")), like("indexer")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		// SQL-only.
		{Field: "downloaded_date", Clauses: []filterClause{dateEq("downloaded_at")}},
	},
	"dbcomic_titles": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses: []filterClause{
				legacyClause(like("dbcomic_titles.title")),
				like("dbcomic_titles.title"),
			},
		},
		{
			Field:       "comic_title",
			Label:       "Comic Title",
			Widget:      "text",
			Placeholder: "Comic title...",
			Clauses: []filterClause{
				legacyClause(like("dbcomics.title")),
				like("dbcomics.title"),
			},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses: []filterClause{
				legacyClause(like("dbcomic_titles.region")),
				like("dbcomic_titles.region"),
			},
		},
	},
	"dbbooks": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{legacyClause(like("title")), like("title")},
		},
		{
			Field:       "isbn",
			Label:       "ISBN",
			Widget:      "text",
			Placeholder: "ISBN-10 or ISBN-13...",
			Clauses: []filterClause{
				rawClause(
					"(isbn_13 LIKE ? OR isbn_10 LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%"), logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "author",
			Label:       "Author",
			Widget:      "text",
			Placeholder: "Author name...",
			Clauses:     []filterClause{like("dbauthors.name")},
		},
		{
			Field:       "publisher",
			Label:       "Publisher",
			Widget:      "text",
			Placeholder: "Publisher...",
			Clauses:     []filterClause{legacyClause(like("publisher")), like("publisher")},
		},
		{
			Field:       "language",
			Label:       "Language",
			Widget:      "text",
			Placeholder: "Language...",
			Clauses:     []filterClause{legacyClause(eqCol("language"))},
		},
		{
			Field:       "year",
			Label:       "Year",
			Widget:      "number",
			Placeholder: "Year...",
			Clauses:     []filterClause{legacyClause(eqCol("year"))},
		},
		// SQL-only.
		{Field: "genres", Clauses: []filterClause{legacyClause(like("genres"))}},
		{
			Field:   "goodreads_id",
			Clauses: []filterClause{legacyClause(like("dbbooks.goodreads_id"))},
		},
		{
			Field:   "openlibrary_id",
			Clauses: []filterClause{legacyClause(like("dbbooks.openlibrary_id"))},
		},
		{Field: "page_count", Clauses: []filterClause{legacyClause(gte("page_count"))}},
		{Field: "series_position", Clauses: []filterClause{legacyClause(like("series_position"))}},
	},
	"dbauthors": {
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Author name...",
			Clauses:     []filterClause{legacyClause(like("name")), like("name")},
		},
		{
			Field:       "goodreads_id",
			Label:       "Goodreads ID",
			Widget:      "text",
			Placeholder: "Goodreads ID...",
			Clauses:     []filterClause{legacyClause(like("goodreads_id"))},
		},
		{Field: "openlibrary_id", Clauses: []filterClause{legacyClause(like("openlibrary_id"))}},
	},
	"dbbook_titles": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses: []filterClause{
				legacyClause(like("dbbook_titles.title")),
				like("dbbook_titles.title"),
			},
		},
		{
			Field:       "book_title",
			Label:       "Book Title",
			Widget:      "text",
			Placeholder: "Book title...",
			Clauses:     []filterClause{legacyClause(like("dbbooks.title")), like("dbbooks.title")},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses: []filterClause{
				legacyClause(like("dbbook_titles.region")),
				like("dbbook_titles.region"),
			},
		},
	},
	"dbbook_series": {
		{
			Field:       "name",
			Label:       "Series Name",
			Widget:      "text",
			Placeholder: "Series name...",
			Clauses:     []filterClause{legacyClause(like("name")), like("name")},
		},
		{
			Field:       "goodreads_id",
			Label:       "Goodreads ID",
			Widget:      "text",
			Placeholder: "Goodreads ID...",
			Clauses:     []filterClause{legacyClause(like("goodreads_id"))},
		},
		{Field: "openlibrary_id", Clauses: []filterClause{legacyClause(like("openlibrary_id"))}},
	},
	"books": {
		{
			Field:       "title",
			Label:       "Book Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbbooks.title")},
		},
		{
			Field: "author", Label: "Author Name", Widget: "text", Placeholder: "Author name...",
			Clauses: []filterClause{
				rawClause(
					"(books.author_id IN (SELECT authors.id FROM authors JOIN dbauthors ON authors.dbauthor_id = dbauthors.id WHERE dbauthors.name LIKE ?) OR dbbooks.dbauthor_id IN (SELECT id FROM dbauthors WHERE name LIKE ?))",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%"), logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("books.listname")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("missing")), eqCol("books.missing")},
		},
		{
			Field:        "quality_reached",
			Label:        "Quality Reached",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("quality_reached")),
				eqCol("books.quality_reached"),
			},
		},
		// SQL-only.
		{Field: "rootpath", Clauses: []filterClause{legacyClause(like("rootpath"))}},
		{Field: "dont_upgrade", Clauses: []filterClause{legacyClause(eqCol("dont_upgrade"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
		{Field: "blacklisted", Clauses: []filterClause{legacyClause(eqCol("blacklisted"))}},
		{
			Field: "author_id",
			Clauses: []filterClause{
				legacyClause(eqCol("books.author_id")),
				eqCol("books.author_id"),
			},
		},
		{
			Field: "dbauthor_id",
			Clauses: []filterClause{
				rawClause(
					"books.author_id IN (SELECT id FROM authors WHERE dbauthor_id = ?)",
					func(v string) []any { return []any{v} },
				),
			},
		},
	},
	"book_files": {
		{
			Field:       "book_id",
			Label:       "Book ID",
			Widget:      "text",
			Placeholder: "Book ID...",
			Clauses:     []filterClause{eqCol("book_files.book_id")},
		},
		{
			Field:       "title",
			Label:       "Book Title",
			Widget:      "text",
			Placeholder: "Book title...",
			Clauses:     []filterClause{like("dbbooks.title")},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("book_files.filename"),
			},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		// SQL-only.
		{Field: "extension", Clauses: []filterClause{legacyClause(eqCol("extension"))}},
		{Field: "format", Clauses: []filterClause{legacyClause(eqCol("format"))}},
		{Field: "quality_profile", Clauses: []filterClause{legacyClause(like("quality_profile"))}},
	},
	"authors": {
		{
			Field:       "name",
			Label:       "Author Name",
			Widget:      "text",
			Placeholder: "Author name...",
			Clauses:     []filterClause{like("dbauthors.name")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("authors.listname")},
		},
		// SQL-only.
		{Field: "track_mode", Clauses: []filterClause{legacyClause(eqCol("track_mode"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
	},
	"book_series": {
		{
			Field:       "name",
			Label:       "Series Name",
			Widget:      "text",
			Placeholder: "Series name...",
			Clauses:     []filterClause{like("dbbook_series.name")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses: []filterClause{
				legacyClause(like("listname")),
				eqCol("book_series.listname"),
			},
		},
		// SQL-only.
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
	},
	"book_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "File Path",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("filepath")), like("filepath")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), like("listname")},
		},
	},
	"book_histories": {
		downloadStateFilter("book_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Release title...",
			Clauses: []filterClause{
				legacyClause(like("book_histories.title")),
				like("book_histories.title"),
			},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Indexer...",
			Clauses:     []filterClause{legacyClause(like("indexer")), like("indexer")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		// SQL-only.
		{Field: "downloaded_date", Clauses: []filterClause{dateEq("downloaded_at")}},
	},
	// Audiobook tables
	"dbaudiobooks": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{legacyClause(like("title")), like("title")},
		},
		{
			Field:       "asin",
			Label:       "ASIN",
			Widget:      "text",
			Placeholder: "Amazon ASIN...",
			Clauses:     []filterClause{legacyClause(like("asin")), like("asin")},
		},
		{
			Field: "narrator", Label: "Narrator", Widget: "text", Placeholder: "Narrator name...",
			Clauses: []filterClause{
				rawClause(
					"dbaudiobooks.id IN (SELECT dbaudiobook_narrators.dbaudiobook_id FROM dbaudiobook_narrators JOIN dbnarrators ON dbaudiobook_narrators.dbnarrator_id = dbnarrators.id WHERE dbnarrators.name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "publisher",
			Label:       "Publisher",
			Widget:      "text",
			Placeholder: "Publisher...",
			Clauses:     []filterClause{legacyClause(like("publisher")), like("publisher")},
		},
		{
			Field:       "language",
			Label:       "Language",
			Widget:      "text",
			Placeholder: "Language...",
			Clauses:     []filterClause{legacyClause(eqCol("language"))},
		},
		{
			Field:       "year",
			Label:       "Year",
			Widget:      "number",
			Placeholder: "Year...",
			Clauses:     []filterClause{legacyClause(eqCol("year"))},
		},
		// SQL-only.
		{Field: "audible_id", Clauses: []filterClause{legacyClause(like("audible_id"))}},
		{Field: "runtime_minutes", Clauses: []filterClause{legacyClause(gte("runtime_minutes"))}},
		{Field: "abridged", Clauses: []filterClause{legacyClause(eqCol("abridged"))}},
	},
	"dbnarrators": {
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Narrator name...",
			Clauses:     []filterClause{legacyClause(like("name")), like("name")},
		},
		{
			Field:       "audible_id",
			Label:       "Audible ID",
			Widget:      "text",
			Placeholder: "Audible ID...",
			Clauses:     []filterClause{legacyClause(like("audible_id"))},
		},
	},
	"dbaudiobook_titles": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses: []filterClause{
				legacyClause(like("dbaudiobook_titles.title")),
				like("dbaudiobook_titles.title"),
			},
		},
		{
			Field:       "audiobook_title",
			Label:       "Audiobook Title",
			Widget:      "text",
			Placeholder: "Audiobook title...",
			Clauses: []filterClause{
				legacyClause(like("dbaudiobooks.title")),
				like("dbaudiobooks.title"),
			},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses: []filterClause{
				legacyClause(like("dbaudiobook_titles.region")),
				like("dbaudiobook_titles.region"),
			},
		},
	},
	"audiobooks": {
		{
			Field:       "title",
			Label:       "Audiobook Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbaudiobooks.title")},
		},
		{
			Field: "narrator", Label: "Narrator", Widget: "text", Placeholder: "Narrator name...",
			Clauses: []filterClause{
				rawClause(
					"audiobooks.dbaudiobook_id IN (SELECT dbaudiobook_narrators.dbaudiobook_id FROM dbaudiobook_narrators JOIN dbnarrators ON dbaudiobook_narrators.dbnarrator_id = dbnarrators.id WHERE dbnarrators.name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses: []filterClause{
				legacyClause(like("listname")),
				eqCol("audiobooks.listname"),
			},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("missing")),
				eqCol("audiobooks.missing"),
			},
		},
		{
			Field:        "quality_reached",
			Label:        "Quality Reached",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("quality_reached")),
				eqCol("audiobooks.quality_reached"),
			},
		},
		// SQL-only.
		{Field: "rootpath", Clauses: []filterClause{legacyClause(like("rootpath"))}},
		{Field: "dont_upgrade", Clauses: []filterClause{legacyClause(eqCol("dont_upgrade"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
		{Field: "blacklisted", Clauses: []filterClause{legacyClause(eqCol("blacklisted"))}},
		{
			Field: "author_id",
			Clauses: []filterClause{
				legacyClause(eqCol("audiobooks.author_id")),
				eqCol("audiobooks.author_id"),
			},
		},
		{
			Field: "dbauthor_id",
			Clauses: []filterClause{
				rawClause(
					"audiobooks.author_id IN (SELECT id FROM authors WHERE dbauthor_id = ?)",
					func(v string) []any { return []any{v} },
				),
			},
		},
	},
	"audiobook_files": {
		{
			Field:       "audiobook_id",
			Label:       "Audiobook ID",
			Widget:      "text",
			Placeholder: "Audiobook ID...",
			Clauses:     []filterClause{eqCol("audiobook_files.audiobook_id")},
		},
		{
			Field:       "title",
			Label:       "Audiobook Title",
			Widget:      "text",
			Placeholder: "Audiobook title...",
			Clauses:     []filterClause{like("dbaudiobooks.title")},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("audiobook_files.filename"),
			},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		// SQL-only.
		{Field: "extension", Clauses: []filterClause{legacyClause(eqCol("extension"))}},
		{Field: "format", Clauses: []filterClause{legacyClause(eqCol("format"))}},
		{Field: "quality_profile", Clauses: []filterClause{legacyClause(like("quality_profile"))}},
		{Field: "bitrate", Clauses: []filterClause{legacyClause(gte("bitrate"))}},
	},
	"audiobook_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "File Path",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("filepath")), like("filepath")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), like("listname")},
		},
	},
	"audiobook_histories": {
		downloadStateFilter("audiobook_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Release title...",
			Clauses: []filterClause{
				legacyClause(like("audiobook_histories.title")),
				like("audiobook_histories.title"),
			},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Indexer...",
			Clauses:     []filterClause{legacyClause(like("indexer")), like("indexer")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		// SQL-only.
		{Field: "downloaded_date", Clauses: []filterClause{dateEq("downloaded_at")}},
	},
	// Music tables
	"dbalbums": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{legacyClause(like("title")), like("title")},
		},
		{
			Field: "artist", Label: "Artist", Widget: "text", Placeholder: "Artist name...",
			Clauses: []filterClause{
				rawClause(
					"id IN (SELECT dbalbum_artists.dbalbum_id FROM dbalbum_artists JOIN dbartists ON dbalbum_artists.dbartist_id = dbartists.id WHERE dbartists.name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "label",
			Label:       "Label",
			Widget:      "text",
			Placeholder: "Record label...",
			Clauses:     []filterClause{legacyClause(like("label")), like("label")},
		},
		{
			Field:       "year",
			Label:       "Year",
			Widget:      "number",
			Placeholder: "Year...",
			Clauses:     []filterClause{legacyClause(eqCol("year"))},
		},
		{
			Field:       "release_type",
			Label:       "Release Type",
			Widget:      "text",
			Placeholder: "album, ep, single...",
			Clauses:     []filterClause{legacyClause(eqCol("release_type"))},
		},
		{
			Field:       "format",
			Label:       "Format",
			Widget:      "text",
			Placeholder: "cd, vinyl, digital...",
			Clauses:     []filterClause{legacyClause(eqCol("format"))},
		},
		{
			Field:       "country",
			Label:       "Country",
			Widget:      "text",
			Placeholder: "Country...",
			Clauses:     []filterClause{legacyClause(eqCol("country"))},
		},
		{
			Field:       "musicbrainz_id",
			Label:       "MusicBrainz ID",
			Widget:      "text",
			Placeholder: "MusicBrainz release ID...",
			Clauses:     []filterClause{legacyClause(like("musicbrainz_release_id"))},
		},
		{
			Field:       "discogs_id",
			Label:       "Discogs ID",
			Widget:      "text",
			Placeholder: "Discogs release ID...",
			Clauses:     []filterClause{legacyClause(like("discogs_release_id"))},
		},
	},
	"dbartists": {
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Artist name...",
			Clauses:     []filterClause{legacyClause(like("name")), like("name")},
		},
		{
			Field:       "country",
			Label:       "Country",
			Widget:      "text",
			Placeholder: "Country...",
			Clauses:     []filterClause{legacyClause(eqCol("country"))},
		},
		{
			Field:       "artist_type",
			Label:       "Artist Type",
			Widget:      "text",
			Placeholder: "Person, Group...",
			Clauses:     []filterClause{legacyClause(eqCol("artist_type"))},
		},
		{
			Field:       "musicbrainz_id",
			Label:       "MusicBrainz ID",
			Widget:      "text",
			Placeholder: "MusicBrainz artist ID...",
			Clauses:     []filterClause{legacyClause(like("musicbrainz_id"))},
		},
		{
			Field:       "discogs_id",
			Label:       "Discogs ID",
			Widget:      "text",
			Placeholder: "Discogs artist ID...",
			Clauses:     []filterClause{legacyClause(like("discogs_id"))},
		},
	},
	"dbalbum_titles": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses: []filterClause{
				legacyClause(like("dbalbum_titles.title")),
				like("dbalbum_titles.title"),
			},
		},
		{
			Field:       "album_title",
			Label:       "Album Title",
			Widget:      "text",
			Placeholder: "Album title...",
			Clauses: []filterClause{
				legacyClause(like("dbalbums.title")),
				like("dbalbums.title"),
			},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses: []filterClause{
				legacyClause(like("dbalbum_titles.region")),
				like("dbalbum_titles.region"),
			},
		},
	},
	"dbtracks": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Track title...",
			Clauses: []filterClause{
				legacyClause(like("dbtracks.title")),
				like("dbtracks.title"),
			},
		},
		{
			Field:       "album_title",
			Label:       "Album Title",
			Widget:      "text",
			Placeholder: "Album title...",
			Clauses:     []filterClause{like("dbalbums.title")},
		},
		{
			Field:       "track_number",
			Label:       "Track Number",
			Widget:      "number",
			Placeholder: "Track #...",
			Clauses:     []filterClause{legacyClause(eqCol("track_number")), eqCol("track_number")},
		},
		// SQL-only.
		{Field: "disc_number", Clauses: []filterClause{legacyClause(eqCol("disc_number"))}},
		{Field: "explicit", Clauses: []filterClause{legacyClause(eqCol("explicit"))}},
	},
	"artists": {
		{
			Field:       "name",
			Label:       "Artist Name",
			Widget:      "text",
			Placeholder: "Artist name...",
			Clauses:     []filterClause{like("dbartists.name")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("artists.listname")},
		},
		// SQL-only.
		{Field: "track_mode", Clauses: []filterClause{legacyClause(eqCol("track_mode"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
	},
	"albums": {
		{
			Field:       "title",
			Label:       "Album Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbalbums.title")},
		},
		{
			Field: "artist", Label: "Artist", Widget: "text", Placeholder: "Artist name...",
			Clauses: []filterClause{
				rawClause(
					"albums.artist_id IN (SELECT artists.id FROM artists JOIN dbartists ON artists.dbartist_id = dbartists.id WHERE dbartists.name LIKE ?)",
					func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
				),
			},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), eqCol("albums.listname")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{legacyClause(eqCol("missing")), eqCol("albums.missing")},
		},
		{
			Field:        "quality_reached",
			Label:        "Quality Reached",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses: []filterClause{
				legacyClause(eqCol("quality_reached")),
				eqCol("albums.quality_reached"),
			},
		},
		// SQL-only.
		{Field: "rootpath", Clauses: []filterClause{legacyClause(like("rootpath"))}},
		{Field: "dont_upgrade", Clauses: []filterClause{legacyClause(eqCol("dont_upgrade"))}},
		{Field: "dont_search", Clauses: []filterClause{legacyClause(eqCol("dont_search"))}},
		{Field: "blacklisted", Clauses: []filterClause{legacyClause(eqCol("blacklisted"))}},
		{
			Field: "artist_id",
			Clauses: []filterClause{
				legacyClause(eqCol("albums.artist_id")),
				eqCol("albums.artist_id"),
			},
		},
		{
			Field: "dbartist_id",
			Clauses: []filterClause{
				rawClause(
					"albums.artist_id IN (SELECT id FROM artists WHERE dbartist_id = ?)",
					func(v string) []any { return []any{v} },
				),
			},
		},
	},
	"album_files": {
		{
			Field:       "album_id",
			Label:       "Album ID",
			Widget:      "text",
			Placeholder: "Album ID...",
			Clauses:     []filterClause{eqCol("album_files.album_id")},
		},
		{
			Field:       "title",
			Label:       "Album Title",
			Widget:      "text",
			Placeholder: "Album title...",
			Clauses:     []filterClause{like("dbalbums.title")},
		},
		{
			Field:       "artist",
			Label:       "Artist",
			Widget:      "text",
			Placeholder: "Song artist...",
			Clauses:     []filterClause{like("album_files.artist")},
		},
		{
			Field:       "filename",
			Label:       "Filename",
			Widget:      "text",
			Placeholder: "Filename...",
			Clauses: []filterClause{
				legacyClause(like("filename")),
				like("album_files.filename"),
			},
		},
		{
			Field:       "location",
			Label:       "Location",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("location"))},
		},
		// SQL-only.
		{Field: "extension", Clauses: []filterClause{legacyClause(eqCol("extension"))}},
		{Field: "format", Clauses: []filterClause{legacyClause(eqCol("album_files.format"))}},
		{Field: "quality_profile", Clauses: []filterClause{legacyClause(like("quality_profile"))}},
		{Field: "bitrate", Clauses: []filterClause{legacyClause(gte("bitrate"))}},
		{Field: "sample_rate", Clauses: []filterClause{legacyClause(gte("sample_rate"))}},
	},
	"album_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "File Path",
			Widget:      "text",
			Placeholder: "File path...",
			Clauses:     []filterClause{legacyClause(like("filepath")), like("filepath")},
		},
		{
			Field:       "listname",
			Label:       "List Name",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{legacyClause(like("listname")), like("listname")},
		},
	},
	"album_histories": {
		downloadStateFilter("album_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Release title...",
			Clauses: []filterClause{
				legacyClause(like("album_histories.title")),
				like("album_histories.title"),
			},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Indexer...",
			Clauses:     []filterClause{legacyClause(like("indexer")), like("indexer")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{legacyClause(like("quality_profile"))},
		},
		// SQL-only.
		{Field: "downloaded_date", Clauses: []filterClause{dateEq("downloaded_at")}},
	},

	// The following tables had no entry in the old getFilterableFieldsForTable
	// map at all — their UI came only from renderCustomFilters's fallback
	// switch (which was reachable for them, unlike for the tables above), and
	// their SQL came only from buildCustomFilters's legacy switch. There is
	// no old generic-map/legacy-switch duplication to preserve here, so each
	// field has exactly one clause.
	"dbserie_alternates": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("dbserie_alternates.title")},
		},
		{
			Field:       "series_name",
			Label:       "Series Name",
			Widget:      "text",
			Placeholder: "Filter by series name...",
			Clauses:     []filterClause{like("dbseries.seriename")},
		},
		{
			Field:       "region",
			Label:       "Region",
			Widget:      "text",
			Placeholder: "Region...",
			Clauses:     []filterClause{like("dbserie_alternates.region")},
		},
	},
	"dbserie_episodes": {
		{
			Field:       "title",
			Label:       "Episode Title",
			Widget:      "text",
			Placeholder: "Filter by episode title...",
			Clauses:     []filterClause{like("dbserie_episodes.title")},
		},
		{
			Field:       "series_name",
			Label:       "Series Name",
			Widget:      "text",
			Placeholder: "Filter by series name...",
			Clauses:     []filterClause{like("dbseries.seriename")},
		},
		{
			Field:       "season",
			Label:       "Season",
			Widget:      "number",
			Placeholder: "Season...",
			Clauses:     []filterClause{eqCol("dbserie_episodes.season")},
		},
		{
			Field:       "episode",
			Label:       "Episode",
			Widget:      "number",
			Placeholder: "Episode...",
			Clauses:     []filterClause{eqCol("dbserie_episodes.episode")},
		},
		{
			Field:       "identifier",
			Label:       "Identifier",
			Widget:      "text",
			Placeholder: "Identifier...",
			Clauses:     []filterClause{eqCol("dbserie_episodes.identifier")},
		},
	},
	"serie_episodes": {
		{
			Field:       "tvdb_id",
			Label:       "TVDB ID",
			Widget:      "text",
			Placeholder: "Filter by TVDB ID...",
			Clauses: []filterClause{rawClause(
				"serie_episodes.dbserie_id IN (SELECT id FROM dbseries WHERE thetvdb_id LIKE ?)",
				func(v string) []any { return []any{logger.JoinStrings("%", v, "%")} },
			)},
		},
		{
			Field:       "episode_title",
			Label:       "Episode Title",
			Widget:      "text",
			Placeholder: "Filter by episode title...",
			Clauses:     []filterClause{like("dbserie_episodes.title")},
		},
		{
			Field:   "quality_profile",
			Label:   "Quality Profile",
			Widget:  "select-quality",
			Clauses: []filterClause{like("serie_episodes.quality_profile")},
		},
		{
			Field:        "missing",
			Label:        "Missing",
			Widget:       "select",
			Options:      []string{"", "1", "0"},
			OptionLabels: []string{"All", "Missing", "Available"},
			Clauses:      []filterClause{literal01("serie_episodes.missing")},
		},
	},
	"movie_histories": {
		downloadStateFilter("movie_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("movie_histories.title")},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Filter by indexer...",
			Clauses:     []filterClause{like("movie_histories.indexer")},
		},
		{
			Field:   "quality_profile",
			Label:   "Quality Profile",
			Widget:  "select-quality",
			Clauses: []filterClause{like("movie_histories.quality_profile")},
		},
		{
			Field:       "downloaded_date",
			Label:       "Downloaded Date",
			Widget:      "date",
			Placeholder: "Downloaded date...",
			Clauses:     []filterClause{dateEq("movie_histories.downloaded_at")},
		},
	},
	"movie_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "Filepath",
			Widget:      "text",
			Placeholder: "Filter by filepath...",
			Clauses:     []filterClause{like("movie_file_unmatcheds.filepath")},
		},
		{
			Field:       "listname",
			Label:       "Listname",
			Widget:      "text",
			Placeholder: "Filter by listname...",
			Clauses:     []filterClause{like("movie_file_unmatcheds.listname")},
		},
		{
			Field:       "movie_quality_profile",
			Label:       "Quality Profile",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{like("movies.quality_profile")},
		},
	},
	"serie_file_unmatcheds": {
		{
			Field:       "filepath",
			Label:       "Filepath",
			Widget:      "text",
			Placeholder: "Filter by filepath...",
			Clauses:     []filterClause{like("serie_file_unmatcheds.filepath")},
		},
		{
			Field:       "listname",
			Label:       "Listname",
			Widget:      "text",
			Placeholder: "Filter by listname...",
			Clauses:     []filterClause{like("serie_file_unmatcheds.listname")},
		},
		{
			Field:       "series_rootpath",
			Label:       "Root Path",
			Widget:      "text",
			Placeholder: "Root path...",
			Clauses:     []filterClause{like("series.rootpath")},
		},
	},
	"serie_episode_histories": {
		downloadStateFilter("serie_episode_histories"),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("serie_episode_histories.title")},
		},
		{
			Field:       "episode_title",
			Label:       "Episode Title",
			Widget:      "text",
			Placeholder: "Filter by episode title...",
			Clauses:     []filterClause{like("dbserie_episodes.title")},
		},
		{
			Field:       "indexer",
			Label:       "Indexer",
			Widget:      "text",
			Placeholder: "Indexer...",
			Clauses:     []filterClause{like("serie_episode_histories.indexer")},
		},
		{
			Field:       "quality_profile",
			Label:       "Quality",
			Widget:      "text",
			Placeholder: "Quality...",
			Clauses:     []filterClause{like("serie_episode_histories.quality_profile")},
		},
	},
	// Accounts, requests and playback (migrations 38-41)
	"users": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		{
			Field: "role", Label: "Role", Widget: "select",
			Options:      []string{"", "user", "searchinguser", "requestinguser", "admin"},
			OptionLabels: []string{"All", "User", "Searching user", "Requesting user", "Admin"},
			Clauses:      []filterClause{eqCol("role")},
		},
		{
			Field:       "features",
			Label:       "Feature",
			Widget:      "text",
			Placeholder: "search, request, download...",
			Clauses:     []filterClause{like("features")},
		},
		{
			Field:       "media_groups",
			Label:       "Media Group",
			Widget:      "text",
			Placeholder: "Media group...",
			Clauses:     []filterClause{like("media_groups")},
		},
		{
			Field:   "last_login",
			Label:   "Logged In After",
			Widget:  "datetime-local",
			Clauses: []filterClause{gte("last_login")},
		},
	},
	"media_requests": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		requestKindFilter(),
		{
			Field:  "status",
			Label:  "Status",
			Widget: "select",
			Options: []string{
				"",
				"open",
				"approved",
			},
			OptionLabels: []string{"All", "Open", "Approved"},
			Clauses:      []filterClause{eqCol("status")},
		},
		{
			Field:       "listname",
			Label:       "List",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{like("listname")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
	},
	"play_history": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		playKindFilter(),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:       "completion",
			Label:       "Completion From",
			Widget:      "number",
			Placeholder: "0 to 1...",
			Clauses:     []filterClause{gte("completion")},
		},
		{
			Field:   "updated_at",
			Label:   "Played After",
			Widget:  "datetime-local",
			Clauses: []filterClause{gte("updated_at")},
		},
	},
	"track_analysis": {
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:       "artist",
			Label:       "Artist",
			Widget:      "text",
			Placeholder: "Artist...",
			Clauses:     []filterClause{like("artist")},
		},
		{
			Field:        "status",
			Label:        "Result",
			Widget:       "select",
			Options:      []string{"", "0", "1"},
			OptionLabels: []string{"All", "Analysed", "Failed"},
			Clauses:      []filterClause{eqCol("status")},
		},
		{
			Field:       "bpm",
			Label:       "BPM From",
			Widget:      "number",
			Placeholder: "BPM...",
			Clauses:     []filterClause{gte("bpm")},
		},
	},
	"site_downloads": {
		{
			Field:  "status",
			Label:  "Result",
			Widget: "select",
			Options: []string{
				"",
				"queued",
				"running",
				"done",
				"not_imported",
				"deleted",
				"failed",
				"cancelled",
				"interrupted",
			},
			OptionLabels: []string{
				"All",
				"Queued",
				"Running",
				"Imported",
				"Not imported",
				"Deleted by the import",
				"Failed",
				"Cancelled",
				"Interrupted",
			},
			Clauses: []filterClause{eqCol("status")},
		},
		{
			Field:       "site",
			Label:       "Site",
			Widget:      "text",
			Placeholder: "Site name...",
			Clauses:     []filterClause{like("site")},
		},
		{
			Field:       "media_group",
			Label:       "Media Group",
			Widget:      "text",
			Placeholder: "Group name...",
			Clauses:     []filterClause{like("media_group")},
		},
		{
			Field:   "created_at",
			Label:   "Added After",
			Widget:  "datetime-local",
			Clauses: []filterClause{gte("created_at")},
		},
	},
	"share_links": {
		requestKindFilter(),
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:       "created_by",
			Label:       "Created By",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("created_by")},
		},
		{
			Field:   "expires_at",
			Label:   "Expires After",
			Widget:  "datetime-local",
			Clauses: []filterClause{gte("expires_at")},
		},
	},
	"media_reports": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		requestKindFilter(),
		{
			Field:   "reason",
			Label:   "Reason",
			Widget:  "select",
			Options: []string{"", "quality", "language", "content", "other"},
			OptionLabels: []string{
				"All",
				"Bad quality",
				"Wrong language",
				"Wrong content",
				"Other",
			},
			Clauses: []filterClause{eqCol("reason")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
	},
	"import_exclusions": {
		requestKindFilter(),
		{
			Field:       "media_group",
			Label:       "Media Group",
			Widget:      "text",
			Placeholder: "Media group...",
			Clauses:     []filterClause{like("media_group")},
		},
		{
			Field:       "ext_id",
			Label:       "External ID",
			Widget:      "text",
			Placeholder: "IMDb, TVDB, ASIN...",
			Clauses:     []filterClause{like("ext_id")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
	},
	"media_cast": {
		{
			Field:        "kind",
			Label:        "Kind",
			Widget:       "select",
			Options:      []string{"", "movie", "series"},
			OptionLabels: []string{"All", "Movie", "Series"},
			Clauses:      []filterClause{eqCol("kind")},
		},
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Actor name...",
			Clauses:     []filterClause{like("name")},
		},
		{
			Field:       "character",
			Label:       "Character",
			Widget:      "text",
			Placeholder: "Role...",
			Clauses:     []filterClause{like("character")},
		},
	},
	"media_related": {
		{
			Field:        "kind",
			Label:        "Kind",
			Widget:       "select",
			Options:      []string{"", "movie", "series"},
			OptionLabels: []string{"All", "Movie", "Series"},
			Clauses:      []filterClause{eqCol("kind")},
		},
		{
			Field:        "relation",
			Label:        "Relation",
			Widget:       "select",
			Options:      []string{"", "recommended", "similar"},
			OptionLabels: []string{"All", "Recommended", "Similar"},
			Clauses:      []filterClause{eqCol("relation")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
	},
	"media_companies": {
		{
			Field:        "kind",
			Label:        "Kind",
			Widget:       "select",
			Options:      []string{"", "movie", "series"},
			OptionLabels: []string{"All", "Movie", "Series"},
			Clauses:      []filterClause{eqCol("kind")},
		},
		{
			Field:        "role",
			Label:        "Role",
			Widget:       "select",
			Options:      []string{"", "production", "network"},
			OptionLabels: []string{"All", "Production", "Network"},
			Clauses:      []filterClause{eqCol("role")},
		},
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Company name...",
			Clauses:     []filterClause{like("name")},
		},
	},
	"ratings": {
		{
			Field:       "username",
			Label:       "Account",
			Widget:      "text",
			Placeholder: "Account...",
			Clauses:     []filterClause{like("username")},
		},
		{
			Field:  "kind",
			Label:  "Kind",
			Widget: "select",
			Options: []string{
				"",
				"movie",
				"series",
				"episode",
				"album",
				"track",
				"artist",
				"audiobook",
				"book",
				"author",
				"comic",
				"person",
			},
			OptionLabels: []string{
				"All",
				"Movie",
				"Series",
				"Episode",
				"Album",
				"Track",
				"Artist",
				"Audiobook",
				"Book",
				"Author",
				"Comic",
				"Person",
			},
			Clauses: []filterClause{eqCol("kind")},
		},
	},
	"movie_collections": {
		{
			Field:       "name",
			Label:       "Collection",
			Widget:      "text",
			Placeholder: "Collection name...",
			Clauses:     []filterClause{like("name")},
		},
		{
			Field:       "listname",
			Label:       "List",
			Widget:      "text",
			Placeholder: "List name...",
			Clauses:     []filterClause{like("listname")},
		},
		{
			Field:        "last_check",
			Label:        "Checked",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{nullPair("last_check")},
		},
	},
	"play_sessions": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		playKindFilter(),
		{
			Field: "mode", Label: "Mode", Widget: "select",
			Options:      []string{"", "direct", "remux", "transcode", "hls"},
			OptionLabels: []string{"All", "Direct", "Remux", "Transcode", "HLS"},
			Clauses:      []filterClause{eqCol("mode")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:        "resumed",
			Label:        "Resumed",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{literal01("resumed")},
		},
		{
			Field:   "started_at",
			Label:   "Started After",
			Widget:  "datetime-local",
			Clauses: []filterClause{gte("started_at")},
		},
	},
	"playlists": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		{
			Field:       "name",
			Label:       "Name",
			Widget:      "text",
			Placeholder: "Playlist name...",
			Clauses:     []filterClause{like("name")},
		},
		{
			Field:        "shared",
			Label:        "Shared",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{literal01("shared")},
		},
	},
	"playlist_items": {
		{
			Field:   "kind",
			Label:   "Kind",
			Widget:  "select",
			Options: []string{"", "movie", "series", "album", "audiobook", "episode", "track"},
			OptionLabels: []string{
				"All",
				"Movie",
				"Series",
				"Album",
				"Audiobook",
				"Episode",
				"Track",
			},
			Clauses: []filterClause{eqCol("kind")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
	},
	"metadata_translations": {
		{
			Field:  "media_type",
			Label:  "Type",
			Widget: "select",
			Options: []string{
				"",
				"dbmovie",
				"dbserie",
				"dbserie_episode",
				"dbbook",
				"dbaudiobook",
				"dbbook_series",
				"dbartist",
				"dbauthor",
				"dbnarrator",
			},
			OptionLabels: []string{
				"All",
				"Movie",
				"Series",
				"Episode",
				"Book",
				"Audiobook",
				"Book series",
				"Artist",
				"Author",
				"Narrator",
			},
			Clauses: []filterClause{eqCol("media_type")},
		},
		{
			Field:       "media_id",
			Label:       "ID",
			Widget:      "text",
			Placeholder: "Metadata ID...",
			Clauses:     []filterClause{eqCol("media_id")},
		},
		{
			Field:       "language",
			Label:       "Language",
			Widget:      "text",
			Placeholder: "de, en...",
			Clauses:     []filterClause{eqCol("language")},
		},
		{
			Field: "field", Label: "Field", Widget: "select",
			Options:      []string{"", "title", "overview", "description", "tagline", "bio"},
			OptionLabels: []string{"All", "Title", "Overview", "Description", "Tagline", "Bio"},
			Clauses:      []filterClause{eqCol("field")},
		},
		{
			Field:        "manual",
			Label:        "Edited by hand",
			Widget:       "select",
			Options:      []string{"", "1", "0"},
			OptionLabels: []string{"All", "Yes", "No"},
			Clauses:      []filterClause{eqCol("manual")},
		},
		{
			Field:       "translation",
			Label:       "Text",
			Widget:      "text",
			Placeholder: "Filter by text...",
			Clauses:     []filterClause{like("translation")},
		},
	},
	"user_notifications": {
		{
			Field:       "username",
			Label:       "Username",
			Widget:      "text",
			Placeholder: "Username...",
			Clauses:     []filterClause{like("username")},
		},
		{
			Field:       "title",
			Label:       "Title",
			Widget:      "text",
			Placeholder: "Filter by title...",
			Clauses:     []filterClause{like("title")},
		},
		{
			Field:        "dismissed_at",
			Label:        "Dismissed",
			Widget:       "select",
			Options:      yesNoOptions,
			OptionLabels: yesNoLabels,
			Clauses:      []filterClause{nullPair("dismissed_at")},
		},
	},
}

// requestKindFilter filters by the library type of a request, report or
// exclusion.
func requestKindFilter() tableFilterField {
	return tableFilterField{
		Field: "kind", Label: "Kind", Widget: "select",
		Options:      []string{"", "movie", "series", "album", "audiobook", "book", "comic"},
		OptionLabels: []string{"All", "Movie", "Series", "Album", "Audiobook", "Book", "Comic"},
		Clauses:      []filterClause{eqCol("kind")},
	}
}

// playKindFilter filters by the player's file kind.
func playKindFilter() tableFilterField {
	return tableFilterField{
		Field:  "kind",
		Label:  "Kind",
		Widget: "select",
		Options: []string{
			"",
			"movie",
			"episode",
			"track",
			"audiobook",
			"book",
			"comic",
			"game",
		},
		OptionLabels: []string{
			"All",
			"Movie",
			"Episode",
			"Track",
			"Audiobook",
			"Book",
			"Comic",
			"Game",
		},
		Clauses: []filterClause{eqCol("kind")},
	}
}

// renderStaticSelect renders a <select> with a fixed set of options.
func renderStaticSelect(label, field string, options, optionLabels []string) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(options))

	for optionIndex := range options {
		lbl := options[optionIndex]
		if optionIndex < len(optionLabels) {
			lbl = optionLabels[optionIndex]
		}

		opts = append(opts, createOption(options[optionIndex], lbl, false))
	}

	return html.Div(
		html.Label(html.Class("form-label"), gomponents.Text(label)),
		html.Select(
			append([]gomponents.Node{
				html.Class("form-control custom-filter"),
				html.ID(logger.JoinStrings("filter-", field)),
			}, opts...)...),
	)
}

// renderQualitySelect renders a <select> populated from the currently
// configured quality profiles.
func renderQualitySelect(label, field string) gomponents.Node {
	qualityConfigs := config.GetSettingsQualityAll()
	opts := make([]gomponents.Node, 0, 3+len(qualityConfigs))

	opts = append(opts, html.Class("form-control custom-filter"))
	opts = append(opts, html.ID(logger.JoinStrings("filter-", field)))
	opts = append(opts, createOption("", "All Profiles", false))

	for qualityConfigIndex := range qualityConfigs {
		qc := qualityConfigs[qualityConfigIndex]

		opts = append(opts, createOption(qc.Name, qc.Name, false))
	}

	return html.Div(
		html.Label(html.Class("form-label"), gomponents.Text(label)),
		html.Select(opts...),
	)
}

// renderInputField renders a plain <input> filter field (text/number/date/datetime-local).
func renderInputField(label, field, widget, placeholder string) gomponents.Node {
	typ := widget
	if typ == "" {
		typ = "text"
	}

	return html.Div(
		html.Label(html.Class("form-label"), gomponents.Text(label)),
		html.Input(html.Class("form-control custom-filter"), html.Type(typ),
			html.ID(logger.JoinStrings("filter-", field)), html.Placeholder(placeholder)),
	)
}

// renderFilterField renders one field's filter UI from its unified definition.
func renderFilterField(def tableFilterField) gomponents.Node {
	switch def.Widget {
	case "select":
		return renderStaticSelect(def.Label, def.Field, def.Options, def.OptionLabels)
	case "select-quality":
		return renderQualitySelect(def.Label, def.Field)
	default:
		return renderInputField(def.Label, def.Field, def.Widget, def.Placeholder)
	}
}

// renderFilterInputs builds the filter <input>/<select> nodes for a table
// from filterFieldDefs, skipping SQL-only entries (Label == "").
func renderFilterInputs(tableName string) []gomponents.Node {
	var nodes []gomponents.Node

	defs := filterFieldDefs[tableName]
	for defIndex := range defs {
		def := defs[defIndex]
		if def.Label == "" {
			continue
		}

		nodes = append(nodes, renderFilterField(def))
	}

	return nodes
}

// applyDefinedFilterClauses evaluates every field in filterFieldDefs[tableName]
// against ctx and returns the SQL fragments (and their bind args) for every
// clause that fired. It also returns legacyHandled: the set of fields that
// had at least one clause originating in the old filterMappings map, which
// buildCustomFilters's generic "_id" catch-all uses to reproduce the old
// code's (narrower) exclusion set exactly.
//
// Split out from buildCustomFilters so it can be exercised directly in tests
// without the DB dependency the "_id" catch-all has via getColumnTypes.
func applyDefinedFilterClauses(
	tableName string,
	ctx *gin.Context,
) (conditions []string, args []any, legacyHandled map[string]struct{}) {
	defs := filterFieldDefs[tableName]

	legacyHandled = make(map[string]struct{}, len(defs))

	for defIndex2 := range defs {
		def := defs[defIndex2]
		cls := def.Clauses

		for clIndex := range cls {
			cl := cls[clIndex]
			if cl.Legacy {
				legacyHandled[def.Field] = struct{}{}
				break
			}
		}
	}

	for defIndex := range defs {
		def := defs[defIndex]
		value := getParamValue(ctx, logger.JoinStrings("filter-", def.Field))

		if value == "" {
			continue
		}

		items := def.Clauses
		for itemIndex := range items {
			cl := items[itemIndex]
			cond, clauseArgs, ok := cl.apply(value)

			if !ok {
				continue
			}

			conditions = append(conditions, cond)
			args = append(args, clauseArgs...)
		}
	}

	return conditions, args, legacyHandled
}

// buildCustomFilters builds the SQL WHERE fragment + bind args for a table's
// submitted custom filters from filterFieldDefs. It also preserves the
// universal exact-match "id" filter and the dynamic generic "_id" catch-all
// that this function already applied on top of the old per-table lists —
// neither of those is part of the hand-maintained-list drift problem this
// refactor addresses, so both are kept exactly as they were.
func buildCustomFilters(tableName string, ctx *gin.Context) (string, []any) {
	var (
		conditions []string
		args       []any
	)

	// Universal id filter (used by ID links, e.g. ?id=71718). Every
	// GetTableDefaults(...).Table string's leading/base table is literally
	// tableName itself, so qualifying with tableName is always correct and
	// unambiguous, including for joined tables.
	if idValue := getParamValue(ctx, "filter-id"); idValue != "" {
		conditions = append(conditions, logger.JoinStrings(tableName, ".id = ?"))
		args = append(args, idValue)
	}

	definedConditions, definedArgs, legacyHandled := applyDefinedFilterClauses(tableName, ctx)

	conditions = append(conditions, definedConditions...)
	args = append(args, definedArgs...)

	idConditions, idArgs := genericIDFilters(
		tableName,
		getColumnTypes(new(tableName)),
		legacyHandled,
		ctx,
	)

	conditions = append(conditions, idConditions...)
	args = append(args, idArgs...)

	if len(conditions) == 0 {
		return "", nil
	}

	return logger.JoinStringsSep(conditions, " AND "), args
}

// genericIDFilters applies any filter-*_id query param whose column exists in
// the base table (validCols, from pragma_table_info) and is not already
// handled by filterFieldDefs as an exact-match condition. Column names come
// from validCols, never from the request. They are qualified with the base
// table because several tables join a sibling that has the same FK column
// (e.g. serie_episodes and dbserie_episodes both carry dbserie_id).
func genericIDFilters(
	tableName string,
	validCols map[string]string,
	legacyHandled map[string]struct{},
	ctx *gin.Context,
) (conditions []string, args []any) {
	for col := range validCols {
		if !strings.HasSuffix(col, "_id") {
			continue
		}

		if _, handled := legacyHandled[col]; handled {
			continue
		}

		// Skip external IDs that are not FK row references.
		if getReferenceTable(col) == "" {
			continue
		}

		val := getParamValue(ctx, logger.JoinStrings("filter-", col))
		if val == "" {
			continue
		}

		conditions = append(conditions, logger.JoinStrings(tableName, ".", col, " = ?"))
		args = append(args, val)
	}

	return conditions, args
}

// renderCustomFilters creates table-specific filter fields for enhanced
// searching, rendered from the single filterFieldDefs source of truth
// (above) shared with buildCustomFilters.
func renderCustomFilters(tableName string) gomponents.Node {
	filterFields := renderFilterInputs(tableName)

	if len(filterFields) == 0 {
		return html.Div()
	}

	// Add clear filters button
	filterFields = append(filterFields,
		html.Div(html.Class("d-flex align-items-end"),
			html.Button(html.Class("btn btn-secondary me-2"), html.ID("apply-filters"),
				gomponents.Text("Apply Filters")),
			html.Button(html.Class("btn btn-outline-secondary"), html.ID("clear-filters"),
				gomponents.Text("Clear")),
		),
	)

	return html.Div(html.Class("filters-card-enhanced"),
		html.Button(
			html.Class(
				"filters-header accordion-button collapsed w-100 border-0 px-3 py-2 fw-semibold",
			),
			html.Type("button"),
			gomponents.Attr("data-bs-toggle", "collapse"),
			gomponents.Attr("data-bs-target", "#filters-content"),
			gomponents.Attr("aria-expanded", "false"),
			gomponents.Attr("aria-controls", "filters-content"),
			html.I(html.Class("fas fa-filter me-2 text-primary")),
			gomponents.Text("Advanced Filters"),
		),
		html.Div(
			html.Class("collapse"),
			html.ID("filters-content"),
			html.Div(
				html.Class("filters-body p-3"),
				html.Div(html.Class("filters-grid"),
					gomponents.Group(filterFields),
				),
			),
		),
		html.Script(gomponents.Raw(logger.JoinStrings(`
			$(document).ready(function() {
				var FILTER_KEY = 'tableFilters_`, tableName, `';
				function saveFilters() {
					var data = {};
					$('.custom-filter').each(function(){ if (this.id) data[this.id] = $(this).val(); });
					try { localStorage.setItem(FILTER_KEY, JSON.stringify(data)); } catch(e){}
				}
				// Restore previously used filter values for this table - not on
				// a link to rows (?id= / filter-*): added to the link's filter,
				// a remembered one could hide the very rows it points to.
				var linkParams = new URLSearchParams(window.location.search);
				var linked = linkParams.has('id');
				linkParams.forEach(function(value, key) {
					if (key.indexOf('filter-') === 0) { linked = true; }
				});
				try {
					var savedFilters = linked ? {} : JSON.parse(localStorage.getItem(FILTER_KEY) || '{}');
					var restoredAny = false;
					$('.custom-filter').each(function(){
						if (this.id && savedFilters[this.id]) { $(this).val(savedFilters[this.id]); restoredAny = true; }
					});
					if (restoredAny) {
						$('#filters-content').addClass('show');
						$('[data-bs-target="#filters-content"]').attr('aria-expanded', 'true');
						// The table's first request went out before this restore.
						if (typeof oTable !== 'undefined') { oTable.ajax.reload(); }
					}
				} catch(e){}

				// Whether the filters are open, per table like their values.
				var OPEN_KEY = 'filtersCollapsed_`, tableName, `';
				try {
					if (localStorage.getItem(OPEN_KEY) === 'false') {
						$('#filters-content').addClass('show');
						$('[data-bs-target="#filters-content"]').attr('aria-expanded', 'true');
					}
				} catch(e){}

				// Save state when collapse is toggled
				$('#filters-content').on('shown.bs.collapse', function () {
					try { localStorage.setItem(OPEN_KEY, 'false'); } catch(e){}
				});

				$('#filters-content').on('hidden.bs.collapse', function () {
					try { localStorage.setItem(OPEN_KEY, 'true'); } catch(e){}
				});
				
				// Enhanced refresh functionality
				$('#refresh-table').click(function() {
					const btn = $(this);
					const icon = btn.find('i');
					
					// Add loading state
					icon.addClass('fa-spin');
					btn.prop('disabled', true);
					
					if (typeof oTable !== 'undefined') {
						oTable.ajax.reload(function() {
							// Remove loading state after reload
							setTimeout(() => {
								icon.removeClass('fa-spin');
								btn.prop('disabled', false);
							}, 500);
						});
					}
				});
				
				// Apply filters button
				$('#apply-filters').click(function() {
					saveFilters();
					if (typeof oTable !== 'undefined') {
						oTable.ajax.reload();
					}
				});

				// Clear filters button
				$('#clear-filters').click(function() {
					$('.custom-filter').val('');
					saveFilters();
					if (typeof oTable !== 'undefined') {
						oTable.ajax.reload();
					}
				});

				// Apply filters on Enter key
				$('.custom-filter').keypress(function(e) {
					if (e.which === 13) {
						saveFilters();
						if (typeof oTable !== 'undefined') {
							oTable.ajax.reload();
						}
					}
				});
				
				// Enhanced table loading states
				if (typeof oTable !== 'undefined') {
					oTable.on('processing.dt', function(e, settings, processing) {
						if (processing) {
							$('#table-loading').show();
						} else {
							$('#table-loading').hide();
						}
					});
				}
			});
		`))),
	)
}

// qualityTypeFilter are the values (or labels) of the qualities type filter.
func qualityTypeFilter(values bool) []string {
	out := []string{""}
	if !values {
		out[0] = "All"
	}

	qts := qualityTypes
	for qtIndex := range qts {
		qt := qts[qtIndex]
		if values {
			out = append(out, qt.value)
		} else {
			out = append(out, qt.label)
		}
	}

	return out
}
