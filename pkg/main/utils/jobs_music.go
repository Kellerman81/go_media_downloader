package utils

import (
	"cmp"
	"context"
	"errors"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/music"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
)

var errNoFilesFoundForAlbum = errors.New("no files found for album")

func init() {
	music.RegisterRefresh(refreshMusicWrapper)
}

func refreshMusicWrapper(ctx context.Context, cfgp *config.MediaTypeConfig, data any) error {
	if arr, ok := data.([]string); ok {
		return refreshmusic(ctx, cfgp, arr, false)
	}

	return nil
}

// refreshmusic refreshes album metadata by re-importing from MusicBrainz for each release ID.
// force re-reads entries updated within the last hour (manual refresh).
func refreshmusic(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	arr []string,
	force bool,
) error {
	if len(arr) == 0 {
		return nil
	}

	var err error

	for elementIndex := range arr {
		if err := logger.CheckContextEnded(ctx); err != nil {
			return err
		}

		logger.Logtype("info", 1).
			Str("musicbrainz_id", arr[elementIndex]).
			Msg("Refresh Album")

		listid := getrefreshalbumlistid(&arr[elementIndex], cfgp)
		if listid == -1 {
			continue
		}

		var errsub error
		if force {
			_, errsub = importfeed.JobRefreshAlbums(ctx, &arr[elementIndex], cfgp, listid)
		} else {
			_, errsub = importfeed.JobImportAlbums(ctx, &arr[elementIndex], cfgp, listid, false)
		}
		if errsub != nil {
			err = errsub
		}
	}

	return err
}

// getrefreshalbumlistid looks up the list ID for the given MusicBrainz release ID and media config.
func getrefreshalbumlistid(mbid *string, cfgp *config.MediaTypeConfig) int {
	// An empty id would match any album with an empty upc.
	if mbid == nil || *mbid == "" {
		return -1
	}

	listname := database.Getdatarow[string](
		false,
		"SELECT a.listname FROM albums a JOIN dbalbums db ON a.dbalbum_id = db.id WHERE db.musicbrainz_release_id = ? OR db.upc = ?",
		mbid,
		mbid,
	)

	return cfgp.GetMediaListsEntryListID(listname)
}

// RefreshAlbum refreshes the data for a single album by its database ID.
func RefreshAlbum(cfgp *config.MediaTypeConfig, id *string) error {
	return refreshmusic(
		context.Background(),
		cfgp,
		database.GetrowsN[string](
			false,
			1,
			"select distinct dbalbums.musicbrainz_release_id from dbalbums inner join albums on albums.dbalbum_id = dbalbums.id where dbalbums.id = ? and dbalbums.musicbrainz_release_id != ''",
			id,
		),
		true, // manual single refresh forces the metadata update
	)
}

// songArtistBatch is how many song files' artists are stored at once.
const songArtistBatch = 200

// readSongArtists stores the artists from the tags of the song files that
// have none stored: files from before the column existed, and those imported
// without one. A file that can't be read stays for the next run.
func readSongArtists(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	if cfgp.IsType != config.MediaTypeMusic || cfgp.ListsLen == 0 {
		return nil
	}

	query := logger.JoinStrings(
		"SELECT f.id, f.location, '' AS artist FROM album_files f INNER JOIN albums a ON a.id = f.album_id ",
		"WHERE f.artist IS NULL AND f.location != '' AND a.listname IN (?", cfgp.ListsQu,
		") AND f.id > ? ORDER BY f.id LIMIT ?",
	)
	limit := songArtistBatch
	stored, failed := 0, 0

	var last uint

	for {
		if err := logger.CheckContextEnded(ctx); err != nil {
			return err
		}

		songs := database.StructscanT[database.UnreadSong](
			false, songArtistBatch, query, append(configListArgs(cfgp), &last, &limit)...)
		if len(songs) == 0 {
			break
		}

		next := songs[len(songs)-1].ID
		read := make([]bool, len(songs))
		pl := worker.WorkerPoolParse().NewGroupContext(ctx)

		for i := range songs {
			pl.Submit(func() {
				defer logger.HandlePanic()

				artist, err := parser_v2.ReadSongArtist(ctx, songs[i].Location)
				if err != nil {
					logger.Logtype("debug", 0).
						Err(err).
						Str(logger.StrFile, songs[i].Location).
						Msg("Artist of the song not read")

					return
				}

				songs[i].Artist, read[i] = artist, true
			})
		}

		if err := pl.Wait(); err != nil {
			return err
		}

		done := make([]database.UnreadSong, 0, len(songs))

		for i := range songs {
			if read[i] {
				done = append(done, songs[i])
			}
		}

		if err := database.SetSongArtists(done); err != nil {
			return err
		}

		stored += len(done)
		failed += len(songs) - len(done)
		last = next
	}

	if stored > 0 || failed > 0 {
		logger.Logtype("info", 1).
			Str(logger.StrConfig, cfgp.NamePrefix).
			Int("stored", stored).
			Int("failed", failed).
			Msg("Read the artists of songs from their tags")
	}

	return nil
}

// RetagAlbum re-writes audio tags for a single album by its dbalbum ID.
// It uses existing DB metadata (from the original MusicBrainz import) rather than re-matching.
func RetagAlbum(ctx context.Context, cfgp *config.MediaTypeConfig, dbID *uint) error {
	return RetagAlbumFiles(ctx, cfgp, dbID, &RetagOptions{})
}

// RetagAlbumFiles is RetagAlbum with options.
func RetagAlbumFiles(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	dbID *uint,
	opts *RetagOptions,
) error {
	// Get album metadata from DB
	var dbAlbum database.Dbalbum

	if err := dbAlbum.GetDbalbumByIDP(dbID); err != nil {
		return err
	}

	// Get file locations from album_files (joined with dbtracks for track metadata)
	files := database.StructscanT[retagFile](
		false,
		database.Getdatarow[uint](
			false,
			"SELECT count() FROM album_files WHERE dbalbum_id = ?",
			dbID,
		),
		"SELECT id, COALESCE(location, '') AS location, COALESCE(track_number, 0) AS track_number, COALESCE(disc_number, 0) AS disc_number, COALESCE(acoustid, '') AS acoustid, COALESCE(dbtrack_id, 0) AS dbtrack_id FROM album_files WHERE dbalbum_id = ? AND (? = 0 OR album_id = ?) ORDER BY disc_number, track_number",
		dbID, &opts.EntryID, &opts.EntryID,
	)
	if len(files) == 0 {
		return errNoFilesFoundForAlbum
	}

	// Get track metadata from dbtracks (keyed by ID)
	type trackMeta struct {
		ID                     uint   `db:"id"`
		Title                  string `db:"title"`
		MusicbrainzRecordingID string `db:"musicbrainz_recording_id"`
		ISRC                   string `db:"isrc"`
		AcoustID               string `db:"acoustid"`
		TrackNumber            uint16 `db:"track_number"`
		DiscNumber             uint16 `db:"disc_number"`
	}

	dbTracks := database.StructscanT[trackMeta](
		false,
		database.Getdatarow[uint](
			false,
			"SELECT count() FROM dbtracks WHERE dbalbum_id = ?",
			dbID,
		),
		"SELECT id, title, musicbrainz_recording_id, isrc, acoustid, track_number, disc_number FROM dbtracks WHERE dbalbum_id = ?",
		dbID,
	)

	trackMap := make(map[uint]*trackMeta, len(dbTracks))
	for dbTrackIndex := range dbTracks {
		trackMap[dbTracks[dbTrackIndex].ID] = &dbTracks[dbTrackIndex]
	}

	// Build AlbumInfo from DB metadata
	album := &parser_v2.AlbumInfo{
		Title:       dbAlbum.Title,
		Year:        int(dbAlbum.Year),
		DatabaseID:  *dbID,
		TrackCount:  dbAlbum.TotalTracks,
		Label:       dbAlbum.Label,
		Genre:       dbAlbum.Genres,
		ReleaseType: dbAlbum.ReleaseType,
		Country:     dbAlbum.Country,
	}
	if album.TrackCount == 0 {
		album.TrackCount = len(files)
	}

	tracks := make([]parser_v2.TrackInfo, 0, len(files))
	for fileIndex := range files {
		track := parser_v2.TrackInfo{
			Filepath:    files[fileIndex].Location,
			TrackNumber: int(files[fileIndex].TrackNumber),
			DiscNumber:  int(files[fileIndex].DiscNumber),
			AcoustID:    files[fileIndex].AcoustID,
		}

		// Use track metadata from DB (from the original MusicBrainz import)
		if tm, ok := trackMap[files[fileIndex].DbtrackID]; ok {
			track.Title = tm.Title
			track.TrackNumber = cmp.Or(track.TrackNumber, int(tm.TrackNumber))
			track.DiscNumber = cmp.Or(track.DiscNumber, int(tm.DiscNumber))
			track.MusicBrainzID = tm.MusicbrainzRecordingID

			track.ISRC = tm.ISRC
			if tm.AcoustID != "" {
				track.AcoustID = tm.AcoustID
			}
		} else if ti, err := parser_v2.ReadAudioTags(files[fileIndex].Location); err == nil && ti != nil {
			// Fallback to file tags if no DB track found
			track.Title = ti.Title
			track.Artist = ti.Artist
			track.MusicBrainzID = ti.MusicBrainzID
			track.ISRC = ti.ISRC
			parser_v2.PutTrackInfo(ti)
		}

		tracks = append(tracks, track)
	}

	album.Tracks = tracks

	return retagTracks(ctx, cfgp, "album_files", album, files, opts)
}

// RetagArtistAlbums re-writes audio tags for all albums by a given dbartist ID.
func RetagArtistAlbums(ctx context.Context, cfgp *config.MediaTypeConfig, artistID *uint) error {
	ids := database.Getrowssize[uint](
		false,
		"SELECT count(DISTINCT a.dbalbum_id) FROM albums a JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id WHERE aa.dbartist_id = ?",
		"SELECT DISTINCT a.dbalbum_id FROM albums a JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id WHERE aa.dbartist_id = ?",
		artistID,
	)

	var lastErr error

	for idIndex := range ids {
		if err := RetagAlbum(ctx, cfgp, &ids[idIndex]); err != nil {
			lastErr = err
			logger.Logtype("error", 1).
				Uint("dbalbum_id", ids[idIndex]).
				Err(err).
				Msg("Failed to retag album")
		}
	}

	return lastErr
}

// RetagAllAlbums re-writes audio tags for all albums that have files.
func RetagAllAlbums(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	if cfgp.ListsLen == 0 {
		return nil
	}

	// Scoped to this config's lists: the retag uses this config's settings.
	ids := database.Getrowssize[uint](
		false,
		logger.JoinStrings(
			"SELECT count(DISTINCT f.dbalbum_id) FROM album_files f JOIN albums a ON a.id = f.album_id WHERE a.listname IN (?",
			cfgp.ListsQu,
			")",
		),
		logger.JoinStrings(
			"SELECT DISTINCT f.dbalbum_id FROM album_files f JOIN albums a ON a.id = f.album_id WHERE a.listname IN (?",
			cfgp.ListsQu,
			")",
		),
		configListArgs(cfgp)...)

	var lastErr error

	for idIndex := range ids {
		if err := RetagAlbum(ctx, cfgp, &ids[idIndex]); err != nil {
			lastErr = err
			logger.Logtype("error", 1).
				Uint("dbalbum_id", ids[idIndex]).
				Err(err).
				Msg("Failed to retag album")
		}
	}

	return lastErr
}
