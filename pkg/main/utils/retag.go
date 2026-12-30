package utils

import (
	"context"
	"errors"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
)

var errRetagFileNotFound = errors.New("no such file of the entry")

// RetagOptions narrow a retag to files and add to it. The zero value is all
// files of the metadata row, with the covers and lyrics the config embeds.
type RetagOptions struct {
	EntryID uint // only the files of this list entry (albums, audiobooks)
	FileID  uint // only this file

	// All embeds cover and, for music, lyrics whatever the config says.
	All bool
	// CoverData is the cover to embed instead of the metadata's.
	CoverData []byte
	CoverMIME string
}

// retagFile is a file row as the retag reads it.
type retagFile struct {
	ID          uint   `db:"id"`
	Location    string `db:"location"`
	TrackNumber uint16 `db:"track_number"`
	DiscNumber  uint16 `db:"disc_number"`
	AcoustID    string `db:"acoustid"`
	DbtrackID   uint   `db:"dbtrack_id"`
}

// retagTracks writes the tags of an album's tracks, which belong to files in
// the same order, and stores the new file sizes.
func retagTracks(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	table string,
	album *parser_v2.AlbumInfo,
	files []retagFile,
	opts *RetagOptions,
) error {
	tracks := make([]parser_v2.TrackInfo, 0, len(files))
	ids := make([]uint, 0, len(files))

	for i := range files {
		if opts.FileID != 0 && files[i].ID != opts.FileID {
			continue
		}

		tracks = append(tracks, album.Tracks[i])
		ids = append(ids, files[i].ID)
	}

	if len(tracks) == 0 {
		return errRetagFileNotFound
	}

	album.Tracks = tracks

	tagOpts := structure.TagOptions{
		EmbedArt:    opts.All,
		EmbedLyrics: opts.All && cfgp.IsType == config.MediaTypeMusic,
		CoverData:   opts.CoverData,
		CoverMIME:   opts.CoverMIME,
	}

	for dataIndex := range cfgp.Data {
		tagOpts.EmbedArt = tagOpts.EmbedArt || cfgp.Data[dataIndex].EmbedArt
		tagOpts.EmbedLyrics = tagOpts.EmbedLyrics || cfgp.Data[dataIndex].EmbedLyrics
	}

	err := structure.TagAlbumFiles(ctx, cfgp.IsType, &tagOpts, album)

	for i := range ids {
		if sizeErr := database.UpdateRetaggedFile(table, &ids[i], &tracks[i].Filepath); sizeErr != nil {
			logger.Logtype("debug", 0).
				Err(sizeErr).
				Str(logger.StrFile, tracks[i].Filepath).
				Msg("Size of the retagged file not stored")
		}

		if table != "album_files" {
			continue
		}

		if artist, readErr := parser_v2.ReadSongArtist(ctx, tracks[i].Filepath); readErr == nil {
			_ = database.SetSongArtists([]database.UnreadSong{{ID: ids[i], Artist: artist}})
		}
	}

	return err
}
