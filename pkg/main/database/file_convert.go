package database

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// errFileTable: the table isn't one of the library's file tables.
var errFileTable = errors.New("not a file table")

// UpdateConvertedVideoFile points the movie_files or serie_episode_files
// rows of the file old (a file of several episodes has a row per
// episode) at the converted file path, with what the probe found in it
// (m; nil: only the name and size). proper, repack, extended and the
// quality profile stay.
func UpdateConvertedVideoFile(table string, old, path *string, m *ParseInfo) error {
	if table != "movie_files" && table != "serie_episode_files" {
		return errFileTable
	}

	filename, ext := filepath.Base(*path), filepath.Ext(*path)

	if m == nil {
		fi, err := os.Stat(*path)
		if err != nil {
			return err
		}

		size := fi.Size()

		return ExecNErr(
			logger.JoinStrings(
				"UPDATE ",
				table,
				` SET location = ?, filename = ?, extension = ?, file_size = ?,
				updated_at = current_timestamp WHERE location = ?`,
			),
			path,
			&filename,
			&ext,
			&size,
			old,
		)
	}

	size, bitrate, languages := m.FileDetails(*path)

	return ExecNErr(
		logger.JoinStrings("UPDATE ", table, ` SET location = ?, filename = ?, extension = ?,
			resolution_id = ?, quality_id = ?, codec_id = ?, audio_id = ?, height = ?, width = ?,
			file_size = ?, runtime_seconds = ?, bitrate = ?, languages = ?, updated_at = current_timestamp
			WHERE location = ?`),
		path, &filename, &ext,
		&m.ResolutionID, &m.QualityID, &m.CodecID, &m.AudioID, &m.Height, &m.Width,
		&size, &m.Runtime, &bitrate, &languages,
		old,
	)
}

// UpdateConvertedAudioFile points an album_files or audiobook_files row
// at the converted file path: its name, format, size and bitrate (from
// the size and the stored length).
func UpdateConvertedAudioFile(table string, id *uint, path *string) error {
	if table != "album_files" && table != "audiobook_files" {
		return errFileTable
	}

	fi, err := os.Stat(*path)
	if err != nil {
		return err
	}

	filename, ext := filepath.Base(*path), filepath.Ext(*path)
	format, size := logger.ExtToFormat(ext), fi.Size()

	// Bytes * 8 / milliseconds is kbit/s.
	return ExecNErr(
		logger.JoinStrings(
			"UPDATE ",
			table,
			` SET location = ?, filename = ?, extension = ?, format = ?,
			file_size = ?, bitrate = CASE WHEN runtime_ms > 0 THEN ? * 8 / runtime_ms ELSE bitrate END,
			updated_at = current_timestamp WHERE id = ?`,
		),
		path,
		&filename,
		&ext,
		&format,
		&size,
		&size,
		id,
	)
}

// UpdateRetaggedFile stores the size an album_files or audiobook_files row's
// file has after its tags were written. The song's sound is the same, so its
// analysis (track_analysis) stays valid.
func UpdateRetaggedFile(table string, id *uint, path *string) error {
	if table != "album_files" && table != "audiobook_files" {
		return errFileTable
	}

	fi, err := os.Stat(*path)
	if err != nil {
		return err
	}

	size := fi.Size()

	if table == "album_files" {
		if err := ExecNErr(
			`UPDATE track_analysis SET file_size = ? WHERE file_id = ? AND
			file_size = (SELECT COALESCE(file_size, 0) FROM album_files WHERE id = ?)`,
			&size, id, id,
		); err != nil {
			return err
		}
	}

	return ExecNErr(
		logger.JoinStrings(
			"UPDATE ", table, " SET file_size = ?, updated_at = current_timestamp WHERE id = ?",
		),
		&size, id,
	)
}
