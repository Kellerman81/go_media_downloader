package mediatype

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// PlaylistFile is a file a playlist item plays.
type PlaylistFile struct {
	ID       uint   `db:"id"`
	Location string `db:"location"`
	Label    string `db:"label"` // episode identifier and title ("" others)
}

// fileOrder is the order of a library type's files.
func fileOrder(t string) string {
	if lt := LibraryTypeOf(t); lt != nil && lt.FileOrder != "" {
		return lt.FileOrder
	}

	return "location"
}

// PlaylistItemFiles are the files a playlist item plays, in their order,
// with the player's kind of them: a movie's, series', album's or
// audiobook's files, an episode's file, a track (found again by its track
// when its file was replaced). entryTitle labels a movie's files. At most
// limit files.
func PlaylistItemFiles(
	it *database.PlaylistItem,
	entryTitle *string,
	limit *uint,
) (string, []PlaylistFile) {
	const episodeFiles = `SELECT f.id, f.location,
		TRIM(COALESCE(dse.identifier, '') || ' ' || COALESCE(dse.title, '')) AS label
		FROM serie_episode_files f INNER JOIN serie_episodes se ON se.id = f.serie_episode_id
		INNER JOIN dbserie_episodes dse ON dse.id = se.dbserie_episode_id `

	switch it.Kind {
	case "movie":
		return "movie", database.StructscanT[PlaylistFile](
			false,
			min(*limit, 4),
			logger.JoinStrings(
				"SELECT id, location, ? AS label FROM movie_files WHERE movie_id = ? AND location != '' ORDER BY ",
				fileOrder(
					"movie",
				),
				" LIMIT ?",
			),
			entryTitle,
			&it.EntryID,
			limit,
		)

	case "series":
		return "episode", database.StructscanT[PlaylistFile](false, min(*limit, 64), episodeFiles+
			`WHERE se.serie_id = ? AND f.location != ''
			ORDER BY CAST(dse.season AS INTEGER), CAST(dse.episode AS INTEGER), dse.identifier, f.id LIMIT ?`, &it.EntryID, limit)

	case "episode":
		return "episode", database.StructscanT[PlaylistFile](false, 1, episodeFiles+
			`WHERE se.id = ? AND se.serie_id = ? AND f.location != '' ORDER BY f.id LIMIT 1`, &it.ItemID, &it.EntryID)

	case "album":
		return "track", database.StructscanT[PlaylistFile](
			false,
			min(*limit, 32),
			logger.JoinStrings(
				"SELECT id, location, '' AS label FROM album_files WHERE album_id = ? AND location != '' ORDER BY ",
				fileOrder(
					"album",
				),
				" LIMIT ?",
			),
			&it.EntryID,
			limit,
		)

	case "track":
		return "track", database.StructscanT[PlaylistFile](false, 1,
			"SELECT id, location, '' AS label FROM album_files WHERE album_id = ? "+
				"AND location != '' AND (id = ? OR (? > 0 AND dbtrack_id = ?)) ORDER BY id = ? DESC LIMIT 1",
			&it.EntryID, &it.ItemID, &it.RefID, &it.RefID, &it.ItemID)

	case "audiobook":
		return "audiobook", database.StructscanT[PlaylistFile](
			false,
			min(*limit, 32),
			logger.JoinStrings(
				"SELECT id, location, '' AS label FROM audiobook_files WHERE audiobook_id = ? AND location != '' ORDER BY ",
				fileOrder(
					"audiobook",
				),
				" LIMIT ?",
			),
			&it.EntryID,
			limit,
		)
	}

	return "", nil
}
