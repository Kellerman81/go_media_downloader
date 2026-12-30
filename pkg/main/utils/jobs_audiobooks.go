package utils

import (
	"context"
	"errors"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/audiobooks"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
)

var errNoFilesFoundForAudiobook = errors.New("no files found for audiobook")

func init() {
	audiobooks.RegisterRefresh(refreshAudiobooksWrapper)
}

func refreshAudiobooksWrapper(ctx context.Context, cfgp *config.MediaTypeConfig, data any) error {
	if arr, ok := data.([]string); ok {
		return refreshaudiobooks(ctx, cfgp, arr, false)
	}

	return nil
}

// refreshaudiobooks refreshes audiobook metadata by re-importing from Audnex for each ASIN.
// force re-reads entries updated within the last hour (manual refresh).
func refreshaudiobooks(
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
			Str("asin", arr[elementIndex]).
			Msg("Refresh Audiobook")

		listid := getrefreshaudiobooklistid(&arr[elementIndex], cfgp)
		if listid == -1 {
			continue
		}

		var errsub error
		if force {
			_, errsub = importfeed.JobRefreshAudiobooks(ctx, &arr[elementIndex], cfgp, listid)
		} else {
			_, errsub = importfeed.JobImportAudiobooks(ctx, &arr[elementIndex], cfgp, listid, false)
		}
		if errsub != nil {
			err = errsub
		}
	}

	return err
}

// getrefreshaudiobooklistid looks up the list ID for the given ASIN and media config.
func getrefreshaudiobooklistid(asin *string, cfgp *config.MediaTypeConfig) int {
	listname := database.Getdatarow[string](
		false,
		"SELECT a.listname FROM audiobooks a JOIN dbaudiobooks db ON a.dbaudiobook_id = db.id WHERE db.asin = ?",
		asin,
	)

	return cfgp.GetMediaListsEntryListID(listname)
}

// RefreshAudiobook refreshes the data for a single audiobook by its database ID.
func RefreshAudiobook(cfgp *config.MediaTypeConfig, id *string) error {
	return refreshaudiobooks(
		context.Background(),
		cfgp,
		database.GetrowsN[string](
			false,
			1,
			"select distinct dbaudiobooks.asin from dbaudiobooks inner join audiobooks on audiobooks.dbaudiobook_id = dbaudiobooks.id where dbaudiobooks.id = ?",
			id,
		),
		true, // manual single refresh forces the metadata update
	)
}

// RetagAudiobook re-writes audio tags for a single audiobook by its dbaudiobook ID.
// It uses existing DB metadata (from the original Audnex import) rather than re-matching.
func RetagAudiobook(ctx context.Context, cfgp *config.MediaTypeConfig, dbID *uint) error {
	return RetagAudiobookFiles(ctx, cfgp, dbID, &RetagOptions{})
}

// RetagAudiobookFiles is RetagAudiobook with options.
func RetagAudiobookFiles(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	dbID *uint,
	opts *RetagOptions,
) error {
	// Get audiobook metadata from DB
	var dbAudiobook database.Dbaudiobook

	if err := dbAudiobook.GetDbaudiobookByIDP(dbID); err != nil {
		return err
	}

	// Get file locations from audiobook_files
	files := database.StructscanT[retagFile](
		false,
		database.Getdatarow[uint](
			false,
			"SELECT count() FROM audiobook_files WHERE dbaudiobook_id = ?",
			dbID,
		),
		"SELECT id, COALESCE(location, '') AS location, COALESCE(track_number, 0) AS track_number, COALESCE(disc_number, 0) AS disc_number FROM audiobook_files WHERE dbaudiobook_id = ? AND (? = 0 OR audiobook_id = ?) ORDER BY disc_number, track_number",
		dbID, &opts.EntryID, &opts.EntryID,
	)
	if len(files) == 0 {
		return errNoFilesFoundForAudiobook
	}

	// Get narrator from DB
	var narrator string

	database.Scanrowsdyn(false,
		"SELECT n.name FROM dbnarrators n "+
			"JOIN dbaudiobook_narrators an ON n.id = an.dbnarrator_id "+
			"WHERE an.dbaudiobook_id = ? LIMIT 1",
		&narrator, dbID)

	// Get chapter titles from DB (keyed by chapter number)
	type chapterRow struct {
		Title         string `db:"title"`
		ChapterNumber uint16 `db:"chapter_number"`
	}

	chapters := database.StructscanT[chapterRow](
		false,
		database.Getdatarow[uint](
			false,
			"SELECT count() FROM dbaudiobook_chapters WHERE dbaudiobook_id = ?",
			dbID,
		),
		"SELECT title, chapter_number FROM dbaudiobook_chapters WHERE dbaudiobook_id = ? ORDER BY chapter_number",
		dbID,
	)

	// Track numbers restart per disc, so they cannot key chapter_number on
	// multi-disc audiobooks. When file and chapter counts match (the condition
	// the folder import enforces), pair them positionally - files are ordered
	// by disc/track, chapters by chapter_number, the same pairing
	// GetExpectedTrackRuntimes uses. Otherwise only trust track_number on
	// single-disc audiobooks.
	positional := len(chapters) == len(files)

	multiDisc := false
	for fileIndex := range files {
		if files[fileIndex].DiscNumber > 1 {
			multiDisc = true
			break
		}
	}

	var chapterMap map[int]string

	if !positional && !multiDisc {
		chapterMap = make(map[int]string, len(chapters))
		for chapterIndex := range chapters {
			chapterMap[int(chapters[chapterIndex].ChapterNumber)] = chapters[chapterIndex].Title
		}
	}

	// Build AlbumInfo from DB metadata
	album := &parser_v2.AlbumInfo{
		Title:      dbAudiobook.Title,
		Year:       int(dbAudiobook.Year),
		DatabaseID: *dbID,
		TrackCount: len(files),
		ASIN:       dbAudiobook.ASIN,
		Narrator:   narrator,
	}

	singleFile := len(files) == 1 && len(chapters) > 1

	var data *config.MediaDataConfig

	if len(cfgp.Data) > 0 {
		data = &cfgp.Data[0]
	}

	tracks := make([]parser_v2.TrackInfo, 0, len(files))
	for fileIndex2 := range files {
		track := parser_v2.TrackInfo{
			Filepath:    files[fileIndex2].Location,
			TrackNumber: int(files[fileIndex2].TrackNumber),
			DiscNumber:  int(files[fileIndex2].DiscNumber),
			ASIN:        dbAudiobook.ASIN,
			Narrator:    narrator,
		}
		// Use chapter title from DB if available, otherwise use track title from file
		var title string

		if positional {
			title = chapters[fileIndex2].Title
		} else if chapterMap != nil {
			title = chapterMap[int(files[fileIndex2].TrackNumber)]
		}

		if singleFile {
			// One file holding the whole book: its title is the book's, and
			// its chapters are named after the book's (releaseChapterList).
			track.Title = dbAudiobook.Title
			importfeed.AddReleaseChapters(
				ctx,
				&track,
				*dbID,
				dbAudiobook.ASIN,
				cfgp.AudibleRegion,
				data,
			)
		} else if title != "" {
			track.Title = title
		} else if ti, err := parser_v2.ReadAudioTags(files[fileIndex2].Location); err == nil && ti != nil {
			track.Title = ti.Title
			parser_v2.PutTrackInfo(ti)
		}

		tracks = append(tracks, track)
	}

	album.Tracks = tracks

	return retagTracks(ctx, cfgp, "audiobook_files", album, files, opts)
}

// RetagAuthorAudiobooks re-writes audio tags for all audiobooks by a given dbauthor ID.
func RetagAuthorAudiobooks(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	authorID *uint,
) error {
	ids := database.Getrowssize[uint](
		false,
		"SELECT count(DISTINCT ab.dbaudiobook_id) FROM audiobooks ab JOIN dbaudiobook_authors aba ON ab.dbaudiobook_id = aba.dbaudiobook_id WHERE aba.dbauthor_id = ?",
		"SELECT DISTINCT ab.dbaudiobook_id FROM audiobooks ab JOIN dbaudiobook_authors aba ON ab.dbaudiobook_id = aba.dbaudiobook_id WHERE aba.dbauthor_id = ?",
		authorID,
	)

	var lastErr error

	for idIndex := range ids {
		if err := RetagAudiobook(ctx, cfgp, &ids[idIndex]); err != nil {
			lastErr = err
			logger.Logtype("error", 1).
				Uint("dbaudiobook_id", ids[idIndex]).
				Err(err).
				Msg("Failed to retag audiobook")
		}
	}

	return lastErr
}

// RetagAllAudiobooks re-writes audio tags for all audiobooks that have files.
func RetagAllAudiobooks(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	if cfgp.ListsLen == 0 {
		return nil
	}

	// Scoped to this config's lists: the retag uses this config's settings.
	ids := database.Getrowssize[uint](
		false,
		logger.JoinStrings(
			"SELECT count(DISTINCT f.dbaudiobook_id) FROM audiobook_files f JOIN audiobooks a ON a.id = f.audiobook_id WHERE a.listname IN (?",
			cfgp.ListsQu,
			")",
		),
		logger.JoinStrings(
			"SELECT DISTINCT f.dbaudiobook_id FROM audiobook_files f JOIN audiobooks a ON a.id = f.audiobook_id WHERE a.listname IN (?",
			cfgp.ListsQu,
			")",
		),
		configListArgs(cfgp)...)

	var lastErr error

	for idIndex := range ids {
		if err := RetagAudiobook(ctx, cfgp, &ids[idIndex]); err != nil {
			lastErr = err
			logger.Logtype("error", 1).
				Uint("dbaudiobook_id", ids[idIndex]).
				Err(err).
				Msg("Failed to retag audiobook")
		}
	}

	return lastErr
}
