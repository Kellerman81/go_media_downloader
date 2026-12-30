package downloadstate

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// FailedStates are the states of downloads that went wrong.
var FailedStates = []string{Failed, Removed, Rejected}

// FailedRow is a download that failed, was removed from its client or was
// rejected by the structure job, with the list entry it was for.
type FailedRow struct {
	Kind     string `db:"kind"` // movie, episode, book, audiobook, album, comic
	ID       uint   `db:"id"`   // the history row
	MediaID  uint   `db:"media_id"`
	Entry    string `db:"entry"`
	List     string `db:"list"`
	Release  string `db:"release"`
	Indexer  string `db:"indexer"`
	Client   string `db:"client"`
	State    string `db:"state"`
	Message  string `db:"message"`
	When     string `db:"at"`
	Resolved bool   `db:"resolved"` // a later download of the entry was sent or organized
}

// failedEntry are the entry title and list of each kind's history row h.
var failedEntry = map[uint][3]string{ // kind, entry, list
	config.MediaTypeMovie: {
		"movie",
		"(SELECT d.title FROM movies m INNER JOIN dbmovies d ON d.id = m.dbmovie_id WHERE m.id = h.movie_id)",
		"(SELECT listname FROM movies WHERE id = h.movie_id)",
	},
	config.MediaTypeSeries: {
		"episode",
		"(SELECT ds.seriename || ' ' || de.identifier FROM serie_episodes se INNER JOIN dbseries ds ON ds.id = se.dbserie_id " +
			"INNER JOIN dbserie_episodes de ON de.id = se.dbserie_episode_id WHERE se.id = h.serie_episode_id)",
		"(SELECT s.listname FROM serie_episodes se INNER JOIN series s ON s.id = se.serie_id WHERE se.id = h.serie_episode_id)",
	},
	config.MediaTypeBook: {
		"book",
		"(SELECT d.title FROM books e INNER JOIN dbbooks d ON d.id = e.dbbook_id WHERE e.id = h.book_id)",
		"(SELECT listname FROM books WHERE id = h.book_id)",
	},
	config.MediaTypeComic: {
		"comic",
		"(SELECT d.title FROM comics e INNER JOIN dbcomics d ON d.id = e.dbcomic_id WHERE e.id = h.comic_id)",
		"(SELECT listname FROM comics WHERE id = h.comic_id)",
	},
	config.MediaTypeAudiobook: {
		"audiobook",
		"(SELECT d.title FROM audiobooks e INNER JOIN dbaudiobooks d ON d.id = e.dbaudiobook_id WHERE e.id = h.audiobook_id)",
		"(SELECT listname FROM audiobooks WHERE id = h.audiobook_id)",
	},
	config.MediaTypeMusic: {
		"album",
		"(SELECT d.title FROM albums e INNER JOIN dbalbums d ON d.id = e.dbalbum_id WHERE e.id = h.album_id)",
		"(SELECT listname FROM albums WHERE id = h.album_id)",
	},
}

// FailedDownloads lists the failed downloads of the last days (only these
// kinds and states; empty: all), newest first, at most limit.
func FailedDownloads(days int, only []string, states []string, limit int) []FailedRow {
	if len(states) == 0 {
		states = FailedStates
	}

	var (
		parts []string
		args  []any
	)

	items := kinds
	for itemIndex := range items {
		k := items[itemIndex]
		e := failedEntry[k.isType]

		if len(only) > 0 &&
			!strings.Contains(
				logger.JoinStrings(",", logger.JoinStringsSep(only, ","), ","),
				logger.JoinStrings(",", e[0], ","),
			) {
			continue
		}

		in := logger.JoinStrings("(?", strings.Repeat(", ?", len(states)-1), ")")

		parts = append(
			parts,
			logger.JoinStrings(
				"SELECT '",
				e[0],
				"' AS kind, h.id, h.",
				k.mediaCol,
				" AS media_id, COALESCE(",
				e[1],
				", '') AS entry, ",
				"COALESCE(",
				e[2],
				", '') AS list, COALESCE(h.title, '') AS release, COALESCE(h.indexer, '') AS indexer, ",
				"COALESCE(h.download_client, '') AS client, h.download_state AS state, COALESCE(h.download_message, '') AS message, ",
				"COALESCE(h.state_changed_at, h.updated_at) AS at, ",
				"EXISTS (SELECT 1 FROM ",
				k.history,
				" h2 WHERE h2.",
				k.mediaCol,
				" = h.",
				k.mediaCol,
				" AND h2.id > h.id ",
				"AND h2.download_state IN ('added', 'downloading', 'completed', 'processed')) AS resolved ",
				"FROM ",
				k.history,
				" h WHERE h.download_state IN ",
				in,
				" AND COALESCE(h.state_changed_at, h.updated_at) > datetime('now', 'localtime', '-' || ? || ' days')",
			),
		)

		for stateIndex := range states {
			s := states[stateIndex]

			args = append(args, s)
		}

		args = append(args, max(days, 1))
	}

	if len(parts) == 0 {
		return nil
	}

	args = append(args, max(limit, 1))

	return database.StructscanT[FailedRow](
		false,
		64,
		logger.JoinStrings(
			"SELECT * FROM (",
			logger.JoinStringsSep(parts, " UNION ALL "),
			") ORDER BY at DESC LIMIT ?",
		),
		args...)
}
