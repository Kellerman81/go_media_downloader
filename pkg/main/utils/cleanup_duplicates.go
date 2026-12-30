package utils

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/searcher"
)

// dupTableSpec describes one per-config item table and the child rows that hang
// off it. Foreign-key cascade is disabled in this database (optional reference
// columns store 0 instead of NULL), so child rows must be deleted explicitly
// before the parent row — otherwise they linger as orphans until CleanupOrphans.
type dupTableSpec struct {
	label      string // log label: "movie" / "series" / ...
	table      string // parent table:  movies / series / books / audiobooks / albums
	idCol      string // db-item id column: dbmovie_id / dbserie_id / ...
	fileTable  string // child files table (used to detect a "real" row and to delete)
	fileFK     string // FK column in fileTable -> parent id
	histTable  string // child histories table
	histFK     string // FK column in histTable -> parent id
	childTable string // optional extra child rows (serie_episodes); "" if none
	childFK    string // FK column in childTable -> parent id
	// refs are tables that reference this row's id (e.g. audiobooks.author_id ->
	// authors.id). Before a duplicate row is deleted, these references are
	// repointed to the kept row so nothing is orphaned. Each entry is {table, column}.
	refs [][2]string
}

// specForType returns the table layout for a media group type. The second
// return is false for unknown types (nothing to clean).
func specForType(isType uint) (dupTableSpec, bool) {
	switch isType {
	case config.MediaTypeMovie:
		return dupTableSpec{
			label: "movie", table: "movies", idCol: "dbmovie_id",
			fileTable: "movie_files", fileFK: "movie_id",
			histTable: "movie_histories", histFK: "movie_id",
		}, true

	case config.MediaTypeSeries:
		return dupTableSpec{
			label: "series", table: "series", idCol: "dbserie_id",
			fileTable: "serie_episode_files", fileFK: "serie_id",
			histTable: "serie_episode_histories", histFK: "serie_id",
			childTable: "serie_episodes", childFK: "serie_id",
		}, true

	case config.MediaTypeBook:
		return dupTableSpec{
			label: "book", table: "books", idCol: "dbbook_id",
			fileTable: "book_files", fileFK: "book_id",
			histTable: "book_histories", histFK: "book_id",
		}, true

	case config.MediaTypeAudiobook:
		return dupTableSpec{
			label: "audiobook", table: "audiobooks", idCol: "dbaudiobook_id",
			fileTable: "audiobook_files", fileFK: "audiobook_id",
			histTable: "audiobook_histories", histFK: "audiobook_id",
		}, true

	case config.MediaTypeMusic:
		return dupTableSpec{
			label: "album", table: "albums", idCol: "dbalbum_id",
			fileTable: "album_files", fileFK: "album_id",
			histTable: "album_histories", histFK: "album_id",
		}, true

	case config.MediaTypeComic:
		return dupTableSpec{
			label: "comic", table: "comics", idCol: "dbcomic_id",
			fileTable: "comic_files", fileFK: "comic_id",
			histTable: "comic_histories", histFK: "comic_id",
		}, true
	}

	return dupTableSpec{}, false
}

// trackerSpecForType returns the author/artist/book_series tracker tables that
// also live per-config for a media group type, or false when the type has none.
// These rows carry no files but are referenced by items (audiobooks/books/albums),
// so their refs are repointed to the keeper before a duplicate is removed.
func trackerSpecForType(isType uint) ([]dupTableSpec, bool) {
	switch isType {
	case config.MediaTypeBook, config.MediaTypeAudiobook:
		return []dupTableSpec{
			{
				label: "author", table: "authors", idCol: "dbauthor_id",
				refs: [][2]string{
					{"books", "author_id"},
					{"audiobooks", "author_id"},
					{"book_series", "author_id"},
				},
			},
			{
				label: "book_series", table: "book_series", idCol: "dbbook_series_id",
				refs: [][2]string{
					{"books", "book_series_id"},
					{"audiobooks", "book_series_id"},
				},
			},
		}, true

	case config.MediaTypeMusic:
		return []dupTableSpec{
			{
				label: "artist", table: "artists", idCol: "dbartist_id",
				refs: [][2]string{
					{"albums", "artist_id"},
				},
			},
		}, true
	}

	return nil, false
}

// CleanupListDuplicates removes rows that exist more than once for the same
// media item within a single media group config — the same db-item (dbmovie /
// dbserie / dbbook / dbaudiobook / dbalbum) appearing under two sibling lists of
// the same group. Exactly one row is kept per (config, item): a row that has
// downloaded files is preferred, otherwise the oldest (lowest id); all other
// rows (and their files/histories) are deleted. It also collapses exact
// duplicate serie_episodes (same serie_id + dbserie_episode_id).
//
// When apply is false nothing is written — every group that would be changed is
// logged so the result can be reviewed first. Cross-group duplicates (the same
// item in config "DE" and config "EN") are intentionally left untouched.
func CleanupListDuplicates(apply bool) {
	var totalGroups, totalDeleted int

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		// Need at least two sibling lists for an intra-config duplicate.
		if cfgp.ListsLen < 2 {
			return nil
		}

		if spec, ok := specForType(cfgp.IsType); ok {
			g, d := dedupTableForConfig(spec, cfgp, cfgp.IsType, apply)

			totalGroups += g
			totalDeleted += d
		}

		// Author/artist/book_series tracker rows also live per-config for
		// book/audiobook/music.
		if specs, ok := trackerSpecForType(cfgp.IsType); ok {
			for specIndex := range specs {
				spec := specs[specIndex]
				g, d := dedupTableForConfig(spec, cfgp, cfgp.IsType, apply)

				totalGroups += g
				totalDeleted += d
			}
		}

		return nil
	})

	eg, ed := cleanupDuplicateEpisodes(apply)

	totalGroups += eg
	totalDeleted += ed

	mode := "DRY-RUN (no changes written)"
	if apply {
		mode = "APPLIED"
	}

	logger.Logtype("info", 0).
		Int("duplicate_groups", totalGroups).
		Int("rows_deleted", totalDeleted).
		Str("mode", mode).
		Msg("List duplicate cleanup finished")
}

// dedupTableForConfig finds and collapses duplicate rows of one table across a
// single media group's sibling lists. Returns the number of duplicate groups
// found and the number of rows deleted.
func dedupTableForConfig(
	spec dupTableSpec,
	cfgp *config.MediaTypeConfig,
	isType uint,
	apply bool,
) (int, int) {
	listargs := make([]any, 0, cfgp.ListsLen)
	for listsNameIndex := range cfgp.ListsNames {
		listargs = append(listargs, &cfgp.ListsNames[listsNameIndex])
	}

	inClause := logger.JoinStrings("listname in (?", cfgp.ListsQu, ")")

	// Distinct db-item ids that have more than one row across this group's lists.
	dupIDs := database.Getrowssize[uint](false,
		logger.JoinStrings(
			"select count() from (select ",
			spec.idCol,
			" from ",
			spec.table,
			" where ",
			inClause,
			" group by ",
			spec.idCol,
			" having count(*) > 1)",
		),
		logger.JoinStrings(
			"select ",
			spec.idCol,
			" from ",
			spec.table,
			" where ",
			inClause,
			" group by ",
			spec.idCol,
			" having count(*) > 1",
		),
		listargs...)

	var groups, deleted int

	for dupIDIndex := range dupIDs {
		if g, d := dedupeGroup(
			spec,
			cfgp.Name,
			inClause,
			dupIDs[dupIDIndex],
			listargs,
			isType,
			apply,
		); g {
			groups++

			deleted += d
		}
	}

	return groups, deleted
}

// dedupeGroup keeps one row for a single (config, db-item) and removes the rest.
// Returns whether a duplicate group was found and how many rows were deleted.
func dedupeGroup(
	spec dupTableSpec,
	cfgName, inClause string,
	dbid uint,
	listargs []any,
	isType uint,
	apply bool,
) (bool, int) {
	args := make([]any, 0, len(listargs)+1)

	args = append(args, &dbid)
	args = append(args, listargs...)

	ids := database.Getrowssize[uint](
		false,
		logger.JoinStrings(
			"select count() from ",
			spec.table,
			" where ",
			spec.idCol,
			" = ? and ",
			inClause,
		),
		logger.JoinStrings(
			"select id from ",
			spec.table,
			" where ",
			spec.idCol,
			" = ? and ",
			inClause,
			" order by id",
		),
		args...)
	if len(ids) < 2 {
		return false, 0
	}

	keeper := pickKeeper(spec, ids, isType)

	var deleted int

	for id := range ids {
		if ids[id] == keeper {
			continue
		}

		if apply {
			// Repoint anything referencing the doomed row to the keeper first,
			// then remove the row and its children.
			for refIndex := range spec.refs {
				ref := &spec.refs[refIndex]

				database.ExecN(
					logger.JoinStrings(
						"update ",
						ref[0],
						" set ",
						ref[1],
						" = ? where ",
						ref[1],
						" = ?",
					),
					&keeper,
					&ids[id],
				)
			}

			deleteParentRow(spec, &ids[id])
		}

		deleted++
	}

	logger.Logtype("info", 0).
		Str("type", spec.label).
		Str("config", cfgName).
		Uint(spec.idCol, dbid).
		Uint("kept_id", keeper).
		Int("deleted", deleted).
		Bool("applied", apply).
		Msg("Duplicate list entry group")

	return true, deleted
}

// pickKeeper chooses the row to retain. Among rows that have downloaded
// files, it prefers the one whose files score highest under its own
// quality profile (via searcher.Getpriobyfiles/GetpriobyfilesAudio) -
// previously this just took the first (lowest id) row with files, ignoring
// quality entirely, so two sibling lists that each independently downloaded
// the same item at different qualities could keep the worse one. Falls back
// to the first row with files (then the lowest id) when no candidate can be
// scored (e.g. no quality profile configured on either row). ids must be
// sorted ascending.
func pickKeeper(spec dupTableSpec, ids []uint, isType uint) uint {
	if spec.fileTable == "" {
		return ids[0]
	}

	var withFiles []uint

	for _, id := range ids {
		if database.Getdatarow[uint](
			false,
			logger.JoinStrings(
				"select count() from ",
				spec.fileTable,
				" where ",
				spec.fileFK,
				" = ?",
			),
			&id,
		) > 0 {
			withFiles = append(withFiles, id)
		}
	}

	if len(withFiles) == 0 {
		return ids[0]
	}

	if len(withFiles) == 1 {
		return withFiles[0]
	}

	// Types without video files (books, comics, audiobooks, music) are
	// scored by GetpriobyfilesAudio; movies/series on resolution/quality/codec.
	audio := !mediatype.SupportsVideoFile(isType)

	best := withFiles[0]
	bestPrio := -1
	bestEpisodes := 0
	scored := false

	for id := range withFiles {
		profile := database.Getdatarow[string](
			false,
			logger.JoinStrings(
				"select quality_profile from ",
				spec.table,
				" where id = ?",
			),
			&withFiles[id],
		)
		if profile == "" {
			continue
		}

		qualcfg := config.GetSettingsQuality(profile)
		if qualcfg == nil {
			continue
		}

		var (
			prio     int
			episodes int
		)

		switch {
		case isType == config.MediaTypeSeries && spec.childTable != "":
			// A series row; serie_episodes rows (episodeDupSpec) fall through
			// to the per-episode Getpriobyfiles below.
			episodes, prio = seriesFileScore(&withFiles[id], qualcfg)
		case audio:
			prio, _ = searcher.GetpriobyfilesAudio(isType, &withFiles[id], true, -1, qualcfg, false)
		default:
			prio, _ = searcher.Getpriobyfiles(isType, &withFiles[id], true, -1, qualcfg, false)
		}

		// For series, coverage (episodes with files) wins over quality so the
		// row that loses the most data is never the one kept.
		if !(!scored || episodes > bestEpisodes || (episodes == bestEpisodes && prio > bestPrio)) {
			continue
		}

		scored = true
		bestPrio = prio
		bestEpisodes = episodes
		best = withFiles[id]
	}

	if !scored {
		return withFiles[0]
	}

	return best
}

// seriesFileScore scores a series row for pickKeeper. Getpriobyfiles works
// per episode (serie_episode_files.serie_episode_id), so passing the series id
// to it would score an unrelated episode. Returns the number of episodes with
// files and the sum of their best-file priorities.
func seriesFileScore(serieID *uint, qualcfg *config.QualityConfig) (int, int) {
	episodeIDs := database.Getrowssize[uint](false,
		"select count(distinct serie_episode_id) from serie_episode_files where serie_id = ?",
		"select distinct serie_episode_id from serie_episode_files where serie_id = ?",
		serieID)

	var sum int

	for episodeIDIndex := range episodeIDs {
		prio, _ := searcher.Getpriobyfiles(
			config.MediaTypeSeries,
			&episodeIDs[episodeIDIndex],
			true,
			-1,
			qualcfg,
			false,
		)

		sum += prio
	}

	return len(episodeIDs), sum
}

// deleteParentRow removes a parent row and all of its child rows (files,
// histories and, for series, serie_episodes). FK cascade is disabled, so each
// is deleted explicitly.
func deleteParentRow(spec dupTableSpec, id *uint) {
	if spec.fileTable != "" {
		database.ExecN(
			logger.JoinStrings("delete from ", spec.fileTable, " where ", spec.fileFK, " = ?"),
			id,
		)
	}

	if spec.histTable != "" {
		database.ExecN(
			logger.JoinStrings("delete from ", spec.histTable, " where ", spec.histFK, " = ?"),
			id,
		)
	}

	if spec.childTable != "" {
		database.ExecN(
			logger.JoinStrings("delete from ", spec.childTable, " where ", spec.childFK, " = ?"),
			id,
		)
	}

	database.ExecN(logger.JoinStrings("delete from ", spec.table, " where id = ?"), id)
}

// episodeDupSpec lets pickKeeper compare duplicate serie_episodes rows by
// their files' quality.
var episodeDupSpec = dupTableSpec{
	label: "episode", table: "serie_episodes",
	fileTable: "serie_episode_files", fileFK: "serie_episode_id",
}

// cleanupDuplicateEpisodes collapses exact duplicate episode rows: the same
// dbserie_episode_id linked to the same serie_id more than once. The row
// pickKeeper picks (best-scoring files, else the lowest id) is kept; the rest
// and their files/histories go.
func cleanupDuplicateEpisodes(apply bool) (int, int) {
	pairs := database.Getrowssize[database.DbstaticTwoUint](false,
		"select count() from (select serie_id, dbserie_episode_id from serie_episodes"+
			" group by serie_id, dbserie_episode_id having count(*) > 1)",
		"select serie_id, dbserie_episode_id from serie_episodes"+
			" group by serie_id, dbserie_episode_id having count(*) > 1")

	var groups, deleted int

	for pairIndex := range pairs {
		ids := database.Getrowssize[uint](
			false,
			"select count() from serie_episodes where serie_id = ? and dbserie_episode_id = ?",
			"select id from serie_episodes where serie_id = ? and dbserie_episode_id = ? order by id",
			&pairs[pairIndex].Num1,
			&pairs[pairIndex].Num2,
		)
		if len(ids) < 2 {
			continue
		}

		keeper := pickKeeper(episodeDupSpec, ids, config.MediaTypeSeries)

		for _, id := range ids {
			if id == keeper {
				continue
			}

			if apply {
				database.ExecN("delete from serie_episode_files where serie_episode_id = ?", &id)
				database.ExecN(
					"delete from serie_episode_histories where serie_episode_id = ?",
					&id,
				)
				database.ExecN("delete from serie_episodes where id = ?", &id)
			}

			deleted++
		}

		groups++
	}

	if groups > 0 {
		logger.Logtype("info", 0).
			Int("episode_groups", groups).
			Int("episodes_deleted", deleted).
			Bool("applied", apply).
			Msg("Duplicate serie_episodes cleanup")
	}

	return groups, deleted
}
