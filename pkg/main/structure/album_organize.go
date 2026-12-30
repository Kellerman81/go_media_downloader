package structure

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/lyrics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/Kellerman81/go_media_downloader/pkg/main/searcher"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// CollectAlbumFolders returns the album folders below folderPath, in walk
// order: a folder holding audio files or a disc set (CD1, CD2, …) is one
// album; any other folder is searched further (Artist/Album nesting). When
// there is none, folderPath itself is returned: organizing it unpacks its
// archives, or moves it to move_unprocessed as no_files (leftover covers and
// NFOs, an empty folder). Otherwise such folders would stay in the import
// path forever.
func CollectAlbumFolders(
	ctx context.Context,
	folderPath string,
	cfgp *config.MediaTypeConfig,
	pathCfg *config.PathsConfig,
) []string {
	var out []string

	var walk func(string)

	walk = func(dir string) {
		if ctx.Err() != nil {
			return
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}

		var (
			hasAudioFiles, hasMultiDisc, hasOwnUnpack bool
			subDirs                                   []string
			subNames                                  []string
		)

		for entryIndex := range entries {
			if entries[entryIndex].IsDir() {
				if importfeed.IsDiscSubfolder(entries[entryIndex].Name(), filepath.Base(dir)) {
					hasMultiDisc = true
				}

				// An "<archive>_unpack" folder is what organizing dir
				// extracted: dir stays the album (OrganizeSingleFolder skips
				// the _unpack folder itself, and its archive goes with dir).
				if logger.HasSuffixI(entries[entryIndex].Name(), "_unpack") &&
					!logger.HasPrefixI(entries[entryIndex].Name(), "_unpack") {
					hasOwnUnpack = true
				}

				subDirs = append(subDirs, filepath.Join(dir, entries[entryIndex].Name()))
				subNames = append(subNames, entries[entryIndex].Name())

				continue
			}

			if ok, _ := scanner.CheckExtensionsType(
				cfgp.IsType, false, pathCfg, filepath.Ext(entries[entryIndex].Name()),
			); ok {
				hasAudioFiles = true
			}
		}

		if !hasMultiDisc && len(subDirs) >= 2 {
			hasMultiDisc = importfeed.IsDiscSet(subNames)
		}

		if hasAudioFiles || hasMultiDisc || hasOwnUnpack {
			out = append(out, dir)
			return
		}

		for subDirIndex := range subDirs {
			walk(subDirs[subDirIndex])
		}
	}

	walk(folderPath)

	if len(out) == 0 && ctx.Err() == nil {
		return []string{folderPath}
	}

	return out
}

// moveUnprocessedFolder moves a folder to the MoveUnprocessed target path under a reason subfolder.
// The resulting path is: moveUnprocessedPath/reason/basename(folder)/
// If moveUnprocessedPath is empty, this is a no-op.
// chmod and chmodFolder apply file/folder permissions after the move (like performMove does).
// The folder's unmatched rows are dropped: they name paths that no longer
// exist, and the folder is the reader's to check now. Reports whether the
// folder was moved.
func moveUnprocessedFolder(
	isType uint,
	folder, moveUnprocessedPath, reason, chmod, chmodFolder string,
	report *importfeed.MatchReport,
) bool {
	if moveUnprocessedPath == "" || reason == "" {
		return false
	}

	var folderMode, fileMode fs.FileMode

	if len(chmodFolder) == 4 {
		folderMode = logger.StringToFileMode(chmodFolder)
	}

	if len(chmod) == 4 {
		fileMode = logger.StringToFileMode(chmod)
	}

	reasonDir := filepath.Join(moveUnprocessedPath, reason)
	if err := os.MkdirAll(reasonDir, 0o777); err != nil {
		logger.Logtype("error", 1).
			Str("path", reasonDir).
			Err(err).
			Msg("Failed to create unprocessed reason directory")

		return false
	}

	if folderMode != 0 {
		os.Chmod(reasonDir, folderMode)
	}

	target := filepath.Join(reasonDir, filepath.Base(folder))
	if err := scanner.MoveFolder(
		folder,
		target,
		scanner.MoveFileOptions{Chmod: chmod, ChmodFolder: chmodFolder},
	); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, folder).
			Str("target", target).
			Str("reason", reason).
			Err(err).
			Msg("Failed to move unprocessed folder")

		return false
	}

	database.RemoveUnmatchedUnder(isType, folder)

	logger.Logtype("info", 1).
		Str(logger.StrFile, folder).
		Str("target", target).
		Str("reason", reason).
		Msg("Moved unprocessed folder")

	if report != nil {
		writeMatchReportFile(target, report)
	}

	// Apply chmod to moved files and folders
	if folderMode != 0 || fileMode != 0 {
		filepath.WalkDir(target, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
			}

			if d.IsDir() {
				if folderMode != 0 {
					os.Chmod(path, folderMode)
				}
			} else {
				if fileMode != 0 {
					os.Chmod(path, fileMode)
				}
			}

			return nil
		})
	}

	return true
}

// writeMatchReportFile writes a human-readable _match_report.txt into targetFolder.
// rptColInt writes n left-aligned in a field of width bytes followed by a space separator.
func rptColInt(buf *logger.AddBuffer, n, width int) {
	s := strconv.Itoa(n)
	buf.WriteString(s)

	for widthIndex := len(s); widthIndex < width; widthIndex++ {
		buf.WriteByte(' ')
	}

	buf.WriteByte(' ')
}

// rptColStr writes s left-aligned in a field of width bytes followed by a space separator.
func rptColStr(buf *logger.AddBuffer, s string, width int) {
	s = truncateUTF8(s, width)

	n := len(s)
	buf.WriteString(s)

	for widthIndex := n; widthIndex < width; widthIndex++ {
		buf.WriteByte(' ')
	}

	buf.WriteByte(' ')
}

func writeMatchReportFile(targetFolder string, report *importfeed.MatchReport) {
	reportPath := filepath.Join(targetFolder, "_match_report.txt")

	f, err := os.Create(reportPath)
	if err != nil {
		logger.Logtype("error", 1).
			Str("path", reportPath).
			Err(err).
			Msg("Failed to write match report")

		return
	}
	defer f.Close()

	buf := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(buf)

	buf.WriteString("Match Report\n============\n")
	buf.WriteString("Denial:      ")
	buf.WriteString(report.DenialReason)
	buf.WriteString("\nLocal:       ")
	buf.WriteInt(report.ActualTracks)
	buf.WriteString(" tracks, ")
	buf.WriteString(matchReportDuration(report.ActualRuntimeMS))
	buf.WriteString(" runtime\n\n")

	for candidateIndex := range report.Candidates {
		buf.WriteString("Candidate ")
		buf.WriteInt(candidateIndex + 1)
		buf.WriteString("  (album dist: ")
		buf.WriteString(
			strconv.FormatFloat(report.Candidates[candidateIndex].AlbumDist, 'f', 3, 64),
		)

		if report.Candidates[candidateIndex].FullDist > 0 {
			buf.WriteString(", full dist: ")
			buf.WriteString(
				strconv.FormatFloat(report.Candidates[candidateIndex].FullDist, 'f', 3, 64),
			)
		}

		buf.WriteString(")\n  Title:    ")
		buf.WriteString(report.Candidates[candidateIndex].Title)
		buf.WriteString("\n  Artist:   ")
		buf.WriteString(report.Candidates[candidateIndex].Artist)
		buf.WriteByte('\n')

		if report.Candidates[candidateIndex].MBID != "" {
			buf.WriteString("  ID:       ")
			buf.WriteString(report.Candidates[candidateIndex].MBID)
			buf.WriteByte('\n')
		}

		if report.Candidates[candidateIndex].Year > 0 {
			buf.WriteString("  Year:     ")
			buf.WriteInt(report.Candidates[candidateIndex].Year)
			buf.WriteByte('\n')
		}

		buf.WriteString("  Expected: ")
		buf.WriteInt(report.Candidates[candidateIndex].ExpectedTracks)
		buf.WriteString(" tracks, ")
		buf.WriteString(
			matchReportDuration(int64(report.Candidates[candidateIndex].ExpectedRuntimeMS)),
		)
		buf.WriteString(" runtime\n")

		if len(report.Candidates[candidateIndex].Tracks) > 0 {
			buf.WriteString("  ")
			rptColStr(buf, "Track", 5)
			rptColStr(buf, "Disc", 4)
			rptColStr(buf, "Title", 32)
			rptColStr(buf, "DB Runtime", 11)
			rptColStr(buf, "Local", 11)
			buf.WriteString("Dist\n")

			for trackIndex := range report.Candidates[candidateIndex].Tracks {
				title := report.Candidates[candidateIndex].Tracks[trackIndex].Title
				if len(title) > 32 {
					title = logger.JoinStrings(truncateUTF8(title, 29), "...")
				}

				buf.WriteString("  ")
				rptColInt(buf, report.Candidates[candidateIndex].Tracks[trackIndex].TrackNumber, 5)
				rptColInt(buf, report.Candidates[candidateIndex].Tracks[trackIndex].DiscNumber, 4)
				rptColStr(buf, title, 32)

				switch {
				case report.Candidates[candidateIndex].Tracks[trackIndex].LocalOnly:
					rptColStr(buf, "---", 11)
					rptColStr(
						buf,
						matchReportDuration(
							report.Candidates[candidateIndex].Tracks[trackIndex].LocalRuntimeMS,
						),
						11,
					)
					buf.WriteString("(local only)")

				case report.Candidates[candidateIndex].Tracks[trackIndex].Unmatched:
					rptColStr(
						buf,
						matchReportDuration(
							report.Candidates[candidateIndex].Tracks[trackIndex].DBRuntimeMS,
						),
						11,
					)
					rptColStr(
						buf,
						matchReportDuration(
							report.Candidates[candidateIndex].Tracks[trackIndex].LocalRuntimeMS,
						),
						11,
					)
					buf.WriteString(
						strconv.FormatFloat(
							report.Candidates[candidateIndex].Tracks[trackIndex].TrackDist,
							'f',
							3,
							64,
						),
					)
					buf.WriteString(" (unmatched)")

				default:
					rptColStr(
						buf,
						matchReportDuration(
							report.Candidates[candidateIndex].Tracks[trackIndex].DBRuntimeMS,
						),
						11,
					)
					rptColStr(
						buf,
						matchReportDuration(
							report.Candidates[candidateIndex].Tracks[trackIndex].LocalRuntimeMS,
						),
						11,
					)
					buf.WriteString(
						strconv.FormatFloat(
							report.Candidates[candidateIndex].Tracks[trackIndex].TrackDist,
							'f',
							3,
							64,
						),
					)
				}

				buf.WriteByte('\n')
			}
		}

		buf.WriteByte('\n')
	}

	if _, err := f.Write(buf.Bytes()); err != nil {
		logger.Logtype("error", 1).
			Str("path", reportPath).
			Err(err).
			Msg("Failed to write match report")
	}
}

// albumLocks serializes imports of the same album (keyed by media type and
// db id); see organizeAlbumFolderViaAPI.
var albumLocks sync.Map

// lockAlbum takes the import lock of one album and returns its release.
func lockAlbum(mediaType, dbid uint) func() {
	mu, _ := albumLocks.LoadOrStore([2]uint{mediaType, dbid}, &sync.Mutex{})
	m, ok := mu.(*sync.Mutex)

	if !ok {
		m = &sync.Mutex{}
	}

	m.Lock()

	return m.Unlock
}

// truncateUTF8 cuts s to at most n bytes without splitting a UTF-8 sequence.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}

	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n]
}

// matchReportDuration formats milliseconds as M:SS or H:MM:SS.
func matchReportDuration(ms int64) string {
	if ms <= 0 {
		return "0:00"
	}

	s := ms / 1000
	h := s / 3600
	m := (s % 3600) / 60

	sec := s % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}

	return fmt.Sprintf("%d:%02d", m, sec)
}

// AlbumDataConfig converts a MediaDataImportConfig into the MediaDataConfig
// expected by importfeed, then merges any unset matching parameters from the media
// type's data configs (cfgp.Data). Settings from data_import take precedence; the
// per-data merge fills gaps for track weights, tolerances, release types, and the
// add_found / alternative-release behaviour. Centralising this prevents the match
// configuration from drifting between the normal organize path and force-match.
func AlbumDataConfig(
	data *config.MediaDataImportConfig,
	cfgp *config.MediaTypeConfig,
) *config.MediaDataConfig {
	dataCfg := &config.MediaDataConfig{}
	if data != nil {
		dataCfg.EnableUnpacking = data.EnableUnpacking
		dataCfg.CfgPath = data.CfgPath
		dataCfg.PerTrackToleranceSeconds = data.PerTrackToleranceSeconds
		dataCfg.MaxTotalDifferenceSeconds = data.MaxTotalDifferenceSeconds
		dataCfg.AllowMissingTracks = data.AllowMissingTracks
		dataCfg.AllowExtraTracks = data.AllowExtraTracks
		dataCfg.AllowCountMismatchIfTotalMatch = data.AllowCountMismatchIfTotalMatch
		dataCfg.ReplaceEmbeddedChapters = data.ReplaceEmbeddedChapters
		dataCfg.AllowAllFormatsWhenStructuring = data.AllowAllFormatsWhenStructuring
		dataCfg.AllowAlternativeReleases = data.AllowAlternativeReleases
		dataCfg.TrackArtistWeight = data.TrackArtistWeight
		dataCfg.TrackTitleWeight = data.TrackTitleWeight
		dataCfg.TrackLengthWeight = data.TrackLengthWeight
		dataCfg.TrackIdWeight = data.TrackIdWeight
		dataCfg.TrackIndexWeight = data.TrackIndexWeight
		dataCfg.PerTrackToleranceSecondsMax = data.PerTrackToleranceSecondsMax
		dataCfg.MBMediaFormats = data.MBMediaFormats
		dataCfg.AllowedReleaseTypes = data.AllowedReleaseTypes
		dataCfg.EmbedArt = data.EmbedArt
		dataCfg.ExceedToleranceIfTotalMatch = data.ExceedToleranceIfTotalMatch
		dataCfg.DiscoverSeriesAlbums = data.DiscoverSeriesAlbums
		dataCfg.StrongRecThresh = data.StrongRecThresh
		dataCfg.MediumRecThresh = data.MediumRecThresh
		// Use add_found settings directly from the import config if set.
		if data.AddFound {
			dataCfg.AddFound = true
			dataCfg.AddFoundList = data.AddFoundList
		}
	}

	// Copy AddFound and AllowAlternativeReleases settings from the media type's data configs so that
	// searchAndImportAlternativeRelease can find matching releases.
	// data_import.add_found (set above) takes precedence when present.
	for dataIndex := range cfgp.Data {
		if cfgp.Data[dataIndex].AddFound && !dataCfg.AddFound {
			dataCfg.AddFound = true
			dataCfg.AddFoundList = cfgp.Data[dataIndex].AddFoundList
		}

		if !dataCfg.WriteRenameLog && cfgp.Data[dataIndex].WriteRenameLog {
			dataCfg.WriteRenameLog = true
		}

		if !dataCfg.EmbedArt && cfgp.Data[dataIndex].EmbedArt {
			dataCfg.EmbedArt = true
		}

		if !dataCfg.AllowAllFormatsWhenStructuring &&
			cfgp.Data[dataIndex].AllowAllFormatsWhenStructuring {
			dataCfg.AllowAllFormatsWhenStructuring = true
		}

		if !dataCfg.AllowMissingTracks && cfgp.Data[dataIndex].AllowMissingTracks {
			dataCfg.AllowMissingTracks = true
		}

		if !dataCfg.AllowExtraTracks && cfgp.Data[dataIndex].AllowExtraTracks {
			dataCfg.AllowExtraTracks = true
		}

		if !dataCfg.AllowCountMismatchIfTotalMatch &&
			cfgp.Data[dataIndex].AllowCountMismatchIfTotalMatch {
			dataCfg.AllowCountMismatchIfTotalMatch = true
		}

		if !dataCfg.ReplaceEmbeddedChapters && cfgp.Data[dataIndex].ReplaceEmbeddedChapters {
			dataCfg.ReplaceEmbeddedChapters = true
		}

		if len(dataCfg.MBMediaFormats) == 0 && len(cfgp.Data[dataIndex].MBMediaFormats) > 0 {
			dataCfg.MBMediaFormats = cfgp.Data[dataIndex].MBMediaFormats
		}

		if len(dataCfg.AllowedReleaseTypes) == 0 &&
			len(cfgp.Data[dataIndex].AllowedReleaseTypes) > 0 {
			dataCfg.AllowedReleaseTypes = cfgp.Data[dataIndex].AllowedReleaseTypes
		}

		if dataCfg.StrongRecThresh == 0 && cfgp.Data[dataIndex].StrongRecThresh > 0 {
			dataCfg.StrongRecThresh = cfgp.Data[dataIndex].StrongRecThresh
		}

		if dataCfg.MediumRecThresh == 0 && cfgp.Data[dataIndex].MediumRecThresh > 0 {
			dataCfg.MediumRecThresh = cfgp.Data[dataIndex].MediumRecThresh
		}

		if dataCfg.TrackArtistWeight == 0 && cfgp.Data[dataIndex].TrackArtistWeight > 0 {
			dataCfg.TrackArtistWeight = cfgp.Data[dataIndex].TrackArtistWeight
		}

		if dataCfg.TrackTitleWeight == 0 && cfgp.Data[dataIndex].TrackTitleWeight > 0 {
			dataCfg.TrackTitleWeight = cfgp.Data[dataIndex].TrackTitleWeight
		}

		if dataCfg.TrackLengthWeight == 0 && cfgp.Data[dataIndex].TrackLengthWeight > 0 {
			dataCfg.TrackLengthWeight = cfgp.Data[dataIndex].TrackLengthWeight
		}

		if dataCfg.TrackIdWeight == 0 && cfgp.Data[dataIndex].TrackIdWeight > 0 {
			dataCfg.TrackIdWeight = cfgp.Data[dataIndex].TrackIdWeight
		}

		if dataCfg.TrackIndexWeight == 0 && cfgp.Data[dataIndex].TrackIndexWeight > 0 {
			dataCfg.TrackIndexWeight = cfgp.Data[dataIndex].TrackIndexWeight
		}

		if dataCfg.PerTrackToleranceSecondsMax == 0 &&
			cfgp.Data[dataIndex].PerTrackToleranceSecondsMax > 0 {
			dataCfg.PerTrackToleranceSecondsMax = cfgp.Data[dataIndex].PerTrackToleranceSecondsMax
		}

		if dataCfg.PerTrackToleranceSeconds == 0 &&
			cfgp.Data[dataIndex].PerTrackToleranceSeconds > 0 {
			dataCfg.PerTrackToleranceSeconds = cfgp.Data[dataIndex].PerTrackToleranceSeconds
		}

		if dataCfg.MaxTotalDifferenceSeconds == 0 &&
			cfgp.Data[dataIndex].MaxTotalDifferenceSeconds > 0 {
			dataCfg.MaxTotalDifferenceSeconds = cfgp.Data[dataIndex].MaxTotalDifferenceSeconds
		}

		if !cfgp.Data[dataIndex].AllowAlternativeReleases {
			continue
		}

		dataCfg.AllowAlternativeReleases = true
		// Ensure we have a list to import alternative releases into
		if dataCfg.AddFoundList == "" {
			dataCfg.AddFoundList = cfgp.Data[dataIndex].AddFoundList
		}
	}

	return dataCfg
}

// organizeAlbumFolderViaAPI processes multi-file media (music, audiobooks) using API matching.
// It uses importfeed.MatchAudioFolderAsAlbum to match the album, then organizes the matched files.
// Workflow: Match via API → Upgrade check against old files → Tag and rename → Move →
// Retire old files → Add to DB.
// Returns the rejection reason from matching (empty on success) and any error.
func (s *Organizer) organizeAlbumFolderViaAPI(
	ctx context.Context,
	folder string,
	cfgp *config.MediaTypeConfig,
	data *config.MediaDataImportConfig,
) (reason string, report *importfeed.MatchReport, err error) {
	// Convert MediaDataImportConfig to MediaDataConfig for importfeed.
	dataCfg := AlbumDataConfig(data, cfgp)

	// Check for multi-episode audiobook folder (each file is a separate episode).
	// A forced match names the one release the whole folder belongs to.
	if cfgp.IsType == config.MediaTypeAudiobook && !s.forced.set() {
		files, filesErr := parser_v2.CollectFilesOnly(folder, parser_v2.AudioExtensions)
		if filesErr == nil && len(files) > 1 &&
			parser_v2.IsMultiEpisodeAudiobookFolder(folder, files) {
			r, e := s.organizeMultiEpisodeFolder(ctx, folder, files, cfgp, data, dataCfg)
			return r, nil, e
		}
	}

	// Step 1: Match album via API (without adding to database yet).
	// Use the forced release when set (supplied by ForceMatchAlbumFolder run mode).
	album, matchReason, matchReport := s.forced.match(ctx, folder, cfgp, dataCfg)
	// A zero DatabaseID is a failed match however the matcher labelled it:
	// everything below this point looks up or writes rows keyed by that id, so
	// accepting one burns the old-file queries, the
	// listname/rootpath lookups, the Organizerdata allocation and the whole
	// naming pass before dying in GenerateNamingTemplate.
	if matchReason != "" || album == nil || album.DatabaseID == 0 {
		logger.Logtype("debug", 0).
			Str("folder", folder).
			Str("reason", matchReason).
			Msg("Failed to match album via API - skipping")

		if matchReason == "" {
			matchReason = "no_match"
		}

		um := database.ParseInfo{TempTitle: folder}
		um.AddUnmatched(cfgp, &logger.StrStructure, errors.New(matchReason))

		return matchReason, matchReport, errUnprocessed
	}

	logger.Logtype("info", 1).
		Str("folder", folder).
		Str("title", album.Title).
		Str("artist", album.Artist).
		Uint("album_id", album.DatabaseID).
		Int("tracks", len(album.Tracks)).
		Msg("Matched album via API")

	// One import per album at a time: disc folders of one set (or the same
	// folder submitted twice) resolve to the same album and files, and
	// running them in parallel moved and retired each other's tracks.
	unlock := lockAlbum(cfgp.IsType, album.DatabaseID)
	defer unlock()

	for trackIndex := range album.Tracks {
		if !scanner.CheckFileExist(album.Tracks[trackIndex].Filepath) {
			logger.Logtype("info", 1).
				Str("folder", folder).
				Str(logger.StrFile, album.Tracks[trackIndex].Filepath).
				Msg("album files were organized by another run meanwhile - skipping")

			return "already_organized", matchReport, nil
		}
	}

	if cfgp.IsType == config.MediaTypeAudiobook {
		if err := s.validateAudiobookLanguage(ctx, album, data.MoveUnprocessed != ""); err != nil {
			um := database.ParseInfo{TempTitle: folder}
			um.AddUnmatched(cfgp, &logger.StrStructure, err)

			return "wrong_language", matchReport, errUnprocessed
		}
	}

	// Step 2: Create ParseInfo for template generation and resolve the list
	// entry (albums.id / audiobooks.id) of the list this import targets.
	// album.DatabaseID is the dbalbums/dbaudiobooks id; everything keyed by
	// the list entry (files' album_id, missing/quality_reached) needs the
	// list entry id instead.
	m := database.ParseInfo{}

	m.Title = album.Title
	m.Year = uint16(album.Year) // safe: value within target type range

	// Get list ID and rootpath for this album
	var listname, rootpath string

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		database.GetdatarowArgs(
			"SELECT listname, rootpath FROM audiobooks WHERE dbaudiobook_id = ? LIMIT 1",
			&album.DatabaseID,
			&listname, &rootpath)

	case config.MediaTypeMusic:
		database.GetdatarowArgs(
			"SELECT listname, rootpath FROM albums WHERE dbalbum_id = ? LIMIT 1",
			&album.DatabaseID,
			&listname, &rootpath)
	}

	listid := cfgp.GetMediaListsEntryListID(listname)
	listEntryID := albumListEntryID(cfgp, listid, &album.DatabaseID)

	defer func() {
		recordOrganized(cfgp.IsType, []uint{listEntryID}, folder, "", reason, err)
	}()

	if listEntryID == 0 {
		listid, listEntryID = unlistedEntry(cfgp, dataCfg, &album.DatabaseID)
	}

	// In no list of this media group and not added (add_found off): moved
	// files would have no list entry to record them under.
	if listEntryID == 0 {
		m.TempTitle = folder
		m.AddUnmatched(cfgp, &logger.StrStructure, errNoListIDFound)

		return "no_list", nil, errUnprocessed
	}

	// Set the database ID based on media type
	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		m.DbaudiobookID = album.DatabaseID
		m.AudiobookID = listEntryID

	case config.MediaTypeMusic:
		m.DbalbumID = album.DatabaseID
		m.AlbumID = listEntryID
	}

	// Create Organizerdata structure
	o := &Organizerdata{
		Folder:     folder,
		MediaFiles: make([]string, len(album.Tracks)),
		Listid:     listid,
		Rootpath:   rootpath,
	}

	// Populate MediaFiles array with track filepaths
	for trackIndex2 := range album.Tracks {
		track := &album.Tracks[trackIndex2]

		o.MediaFiles[trackIndex2] = track.Filepath
	}

	// Set first file as MediaFile for compatibility
	if len(o.MediaFiles) > 0 {
		o.MediaFile = o.MediaFiles[0]
	}

	// Step 3: Only replace what is already in the library when the new files
	// are an upgrade. Nothing is touched yet - tagging comes later, and old
	// files are only retired after the new ones are in place.
	oldFiles := oldAlbumFiles(cfgp.IsType, &album.DatabaseID)
	if !albumUpgradeCheck(cfgp, listid, album, oldFiles).Allowed {
		logger.Logtype("info", 1).
			Str("folder", folder).
			Uint("album_id", album.DatabaseID).
			Msg("Existing album files are of equal or better quality - skipping import")

		m.TempTitle = folder
		m.AddUnmatched(cfgp, &logger.StrStructure, errLowerQuality)

		return "lower_quality", nil, errUnprocessed
	}

	// Step 4: Generate naming template for folder and filename
	s.GenerateNamingTemplate(o, &m, &album.DatabaseID)

	if o.Foldername == "" && (o.Rootpath == "" || o.Rootpath == s.targetpathCfg.Path) {
		logger.Logtype("error", 1).
			Str("folder", folder).
			Msg("Failed to generate folder name")

		m.TempTitle = folder
		m.AddUnmatched(cfgp, &logger.StrStructure, errGeneratingFilename)

		return "naming_failed", nil, errGeneratingFilename
	}

	if o.Filename == "" {
		logger.Logtype("error", 1).
			Str("folder", folder).
			Msg("Failed to generate file name")

		m.TempTitle = folder
		m.AddUnmatched(cfgp, &logger.StrStructure, errGeneratingFilename)

		return "naming_failed", nil, errGeneratingFilename
	}

	// Step 4b: Generate filenames for each track
	o.Filenames = s.generateTrackFilenames(o, &m, album, cfgp)

	// From tagging to the database rows the import runs to its end, even
	// when the program stops meanwhile (scanner.BeginFileOperation).
	endOp, ok := scanner.BeginFileOperation()
	if !ok {
		return "", nil, context.Canceled
	}
	defer endOp()

	ctx = context.WithoutCancel(ctx)

	// Step 5: Tag files with proper metadata
	if err := s.tagAlbumFiles(ctx, album); err != nil {
		logger.Logtype("error", 1).
			Str("folder", folder).
			Err(err).
			Msg("Failed to tag album files")
	}

	// Apply presort path if configured — redirect target to the staging folder.
	s.applyPresort(o)
	s.setTargetPath(o)

	// Step 6: Move files to target location, then retire the old files
	newpath, err := s.moveAlbumIntoPlace(ctx, folder, o, oldFiles, true)
	if err != nil {
		logger.Logtype("error", 1).
			Str("folder", folder).
			Err(err).
			Msg("Failed to move album files")

		m.TempTitle = folder
		m.AddUnmatched(cfgp, &logger.StrStructure, err)

		return "move_failed", nil, err
	}

	// Step 7: Update album struct with new file paths after move
	targetPath := s.updateAlbumTrackPaths(o, album)

	logger.Logtype("info", 1).
		Str("folder", folder).
		Str("newpath", newpath).
		Str("target", targetPath).
		Int("tracks", len(album.Tracks)).
		Msg("Moved album files")

	// Write rename log right after the file move.
	if dataCfg.WriteRenameLog {
		s.writeRenameLog(ctx, targetPath, folder, album, o, cfgp)
	}

	// Step 8: Add new files to database and mark the list entry found
	s.recordImportedAlbum(ctx, targetPath, album, cfgp, listid, &listEntryID, &m, folder, oldFiles)

	s.cleanUpAlbumFolder(folder)

	return "", nil, nil
}

// organizeMultiEpisodeFolder processes a folder containing multiple distinct
// audiobook episodes (each file is a separate audiobook). Each file is matched,
// named, and moved individually.
func (s *Organizer) organizeMultiEpisodeFolder(
	ctx context.Context,
	folder string,
	files []string,
	cfgp *config.MediaTypeConfig,
	data *config.MediaDataImportConfig,
	dataCfg *config.MediaDataConfig,
) (string, error) {
	logger.Logtype("info", 1).
		Str("folder", folder).
		Int("fileCount", len(files)).
		Msg("Processing multi-episode audiobook folder - each file as individual audiobook")

	var matchedCount, unmatchedCount int

	for fileIndex := range files {
		if err := ctx.Err(); err != nil {
			return "cancelled", err
		}

		// Match this single file as its own audiobook
		album, matchReason := importfeed.MatchSingleAudiobookFile(
			ctx,
			files[fileIndex],
			cfgp,
			dataCfg,
			false,
		)
		if matchReason != "" || album == nil {
			logger.Logtype("debug", 0).
				Str("file", files[fileIndex]).
				Str("reason", matchReason).
				Msg("Multi-episode: file not matched - skipping")

			unmatchedCount++

			um := database.ParseInfo{TempTitle: files[fileIndex]}
			um.AddUnmatched(
				cfgp,
				&logger.StrStructure,
				errors.New(logger.JoinStrings("multi_episode_", matchReason)),
			)

			continue
		}

		logger.Logtype("info", 1).
			Str("file", files[fileIndex]).
			Str("title", album.Title).
			Str("artist", album.Artist).
			Uint("dbID", album.DatabaseID).
			Msg("Multi-episode: matched audiobook")

		if len(album.Tracks) == 0 {
			logger.Logtype("warn", 1).
				Str("file", files[fileIndex]).
				Msg("Multi-episode: matched audiobook has no tracks - skipping")

			unmatchedCount++

			continue
		}

		moveUnprocessed := data != nil && data.MoveUnprocessed != ""
		if s.organizeEpisodeFile(ctx, folder, files[fileIndex], album, cfgp, dataCfg, moveUnprocessed) != nil {
			unmatchedCount++
			continue
		}

		matchedCount++
	}

	logger.Logtype("info", 1).
		Str("folder", folder).
		Int("matched", matchedCount).
		Int("unmatched", unmatchedCount).
		Int("total", len(files)).
		Msg("Multi-episode audiobook folder processing complete")

	// Clean up the source folder only if all files were processed: the size
	// based cleanup would otherwise delete the unmatched episodes with it.
	if matchedCount > 0 && unmatchedCount == 0 {
		s.cleanUpFolder(folder)
	}

	if matchedCount == 0 {
		return "no_match", errUnprocessed
	}

	return "", nil
}

// organizeEpisodeFile names, tags and moves one matched file of a
// multi-episode audiobook folder and records it as album's only file.
func (s *Organizer) organizeEpisodeFile(
	ctx context.Context,
	folder, file string,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
	dataCfg *config.MediaDataConfig,
	moveUnprocessed bool,
) error {
	// As in organizeAlbumFolderViaAPI: one import per audiobook at a time,
	// and the language check before anything is moved.
	unlock := lockAlbum(cfgp.IsType, album.DatabaseID)
	defer unlock()

	if !scanner.CheckFileExist(file) {
		return nil
	}

	if err := s.validateAudiobookLanguage(ctx, album, moveUnprocessed); err != nil {
		um := database.ParseInfo{TempTitle: file}
		um.AddUnmatched(cfgp, &logger.StrStructure, err)

		return err
	}

	// Create ParseInfo for template generation
	m := database.ParseInfo{}

	m.Title = album.Title
	m.Year = uint16(album.Year) // safe: value within target type range

	// Get list ID and rootpath for this audiobook
	var listname, rootpath string

	database.GetdatarowArgs(
		"SELECT listname, rootpath FROM audiobooks WHERE dbaudiobook_id = ? LIMIT 1",
		&album.DatabaseID,
		&listname, &rootpath)

	listid := cfgp.GetMediaListsEntryListID(listname)
	listEntryID := albumListEntryID(cfgp, listid, &album.DatabaseID)

	if listEntryID == 0 {
		listid, listEntryID = unlistedEntry(cfgp, dataCfg, &album.DatabaseID)
	}

	if listEntryID == 0 {
		logger.Logtype("info", 1).
			Str("file", file).
			Uint("dbID", album.DatabaseID).
			Msg("Multi-episode: audiobook is in no list - skipping")

		return errNoListIDFound
	}

	m.DbaudiobookID = album.DatabaseID
	m.AudiobookID = listEntryID

	// Create Organizerdata for this single file
	o := &Organizerdata{
		Folder:     folder,
		MediaFiles: []string{album.Tracks[0].Filepath},
		MediaFile:  album.Tracks[0].Filepath,
		Listid:     listid,
		Rootpath:   rootpath,
	}

	// Only replace existing library files with an upgrade.
	oldFiles := oldAlbumFiles(cfgp.IsType, &album.DatabaseID)
	if !albumUpgradeCheck(cfgp, listid, album, oldFiles).Allowed {
		logger.Logtype("info", 1).
			Str("file", file).
			Uint("dbID", album.DatabaseID).
			Msg("Multi-episode: existing files are of equal or better quality - skipping")

		return errLowerQuality
	}

	// Generate naming template
	s.GenerateNamingTemplate(o, &m, &album.DatabaseID)

	if o.Foldername == "" && (o.Rootpath == "" || o.Rootpath == s.targetpathCfg.Path) {
		logger.Logtype("error", 1).
			Str("file", file).
			Msg("Multi-episode: failed to generate folder name")

		return errGeneratingFilename
	}

	if o.Filename == "" {
		logger.Logtype("error", 1).
			Str("file", file).
			Msg("Multi-episode: failed to generate file name")

		return errGeneratingFilename
	}

	// Generate filename for the single track
	o.Filenames = s.generateTrackFilenames(o, &m, album, cfgp)

	// Runs to its end like an album import (organizeAlbumFolderViaAPI).
	endOp, ok := scanner.BeginFileOperation()
	if !ok {
		return context.Canceled
	}
	defer endOp()

	ctx = context.WithoutCancel(ctx)

	// Tag the file
	if err := s.tagAlbumFiles(ctx, album); err != nil {
		logger.Logtype("error", 1).
			Str("file", file).
			Err(err).
			Msg("Multi-episode: failed to tag file")
	}

	s.applyPresort(o)
	s.setTargetPath(o)

	// Move the file, then retire this audiobook's old files. Episodes can
	// share a target folder, so no sweep of other audio files there.
	newpath, err := s.moveAlbumIntoPlace(ctx, folder, o, oldFiles, false)
	if err != nil {
		logger.Logtype("error", 1).
			Str("file", file).
			Err(err).
			Msg("Multi-episode: failed to move file")

		return err
	}

	// Update track paths after move
	targetPath := s.updateAlbumTrackPaths(o, album)

	logger.Logtype("info", 1).
		Str("file", file).
		Str("newpath", newpath).
		Str("title", album.Title).
		Msg("Multi-episode: organized audiobook")

	// Write rename log if configured
	if dataCfg.WriteRenameLog {
		s.writeRenameLog(ctx, targetPath, folder, album, o, cfgp)
	}

	// Add file to database, clear missing and score what was just imported.
	s.recordImportedAlbum(ctx, targetPath, album, cfgp, listid, &listEntryID, &m, file, oldFiles)

	return nil
}

// writeRenameLog writes a small text file into the target folder documenting
// the original filenames and what they were renamed to during organization.
func (*Organizer) writeRenameLog(
	ctx context.Context,
	targetPath, sourceFolder string,
	album *parser_v2.AlbumInfo,
	o *Organizerdata,
	cfgp *config.MediaTypeConfig,
) {
	logPath := filepath.Join(targetPath, "_rename_log.txt")

	var b strings.Builder

	b.WriteString("Organized: ")
	b.WriteString(time.Now().Format("2006-01-02 15:04:05"))
	b.WriteByte('\n')

	b.WriteString("Album: ")
	b.WriteString(album.Artist)
	b.WriteString(" - ")
	b.WriteString(album.Title)

	if album.Year > 0 {
		b.WriteString(" (")
		b.WriteString(strconv.Itoa(album.Year))
		b.WriteByte(')')
	}

	b.WriteByte('\n')

	b.WriteString("Source: ")
	b.WriteString(sourceFolder)
	b.WriteByte('\n')
	b.WriteString("Target: ")
	b.WriteString(targetPath)
	b.WriteByte('\n')

	if cfgp.IsType == config.MediaTypeMusic && album.DatabaseID > 0 {
		var mbid string

		database.Scanrowsdyn(
			false,
			"SELECT musicbrainz_release_id FROM dbalbums WHERE id = ?",
			&mbid,
			&album.DatabaseID,
		)

		if mbid != "" {
			b.WriteString("MusicBrainz: ")
			b.WriteString(mbid)
			b.WriteByte('\n')
		}
	} else if album.ASIN != "" {
		b.WriteString("ASIN: ")
		b.WriteString(album.ASIN)
		b.WriteByte('\n')
	}

	b.WriteString("Tracks: actual=")
	b.WriteString(strconv.Itoa(album.TrackCount))

	if album.ExpectedTracks > 0 {
		b.WriteString(" expected=")
		b.WriteString(strconv.Itoa(album.ExpectedTracks))
	}

	if album.ChapterNote != "" {
		b.WriteString("\nChapters: ")
		b.WriteString(album.ChapterNote)
	}

	b.WriteString("\n\nRenamed files:\n")

	// Build a position→runtime map from Last.fm if any track is missing ExpectedRuntimeMS.
	// Last.fm positions run across the whole album, so they only line up with
	// per-disc track numbers on a single-disc album.
	var lfmRuntimeByPos map[int]int64

	if cfgp.IsType == config.MediaTypeMusic && album.Artist != "" && album.Title != "" {
		needsLFM := false
		for trackIndex := range album.Tracks {
			if album.Tracks[trackIndex].DiscNumber > 1 {
				needsLFM = false
				break
			}

			if album.Tracks[trackIndex].ExpectedRuntimeMS == 0 {
				needsLFM = true
			}
		}

		if needsLFM {
			if lfm := providers.GetLastFM(); lfm != nil {
				if rel, err := lfm.GetAlbumInfo(
					ctx,
					album.Artist,
					album.Title,
					"",
				); err == nil &&
					rel != nil {
					lfmRuntimeByPos = make(map[int]int64, len(rel.Tracks))
					for trackIndex2 := range rel.Tracks {
						t := &rel.Tracks[trackIndex2]

						pos := t.Position
						if pos == 0 {
							pos = trackIndex2 + 1
						}

						lfmRuntimeByPos[pos] = t.Duration.Milliseconds()
					}
				}
			}
		}
	}

	for mediaFileIndex := range o.MediaFiles {
		oldName := filepath.Base(o.MediaFiles[mediaFileIndex])

		var newName string

		if mediaFileIndex < len(album.Tracks) &&
			album.Tracks[mediaFileIndex].GeneratedFilename != "" {
			newName = album.Tracks[mediaFileIndex].GeneratedFilename
		} else {
			newName = oldName
		}

		b.WriteString("  ")
		b.WriteString(oldName)

		if oldName == newName {
			b.WriteString(" (unchanged)")
		} else {
			b.WriteString(" -> ")
			b.WriteString(newName)
		}

		if mediaFileIndex < len(album.Tracks) {
			track := &album.Tracks[mediaFileIndex]

			expectedMs := track.ExpectedRuntimeMS
			if expectedMs == 0 && lfmRuntimeByPos != nil {
				expectedMs = lfmRuntimeByPos[track.TrackNumber]
			}

			b.WriteString("  [disc=")
			b.WriteString(strconv.Itoa(track.DiscNumber))
			b.WriteString(" track=")
			b.WriteString(strconv.Itoa(track.TrackNumber))
			b.WriteString(" actual=")
			b.WriteString(strconv.FormatFloat(float64(track.RuntimeMS)/1000, 'f', 1, 64))
			b.WriteString("s")

			if expectedMs > 0 {
				b.WriteString(" expected=")
				b.WriteString(
					strconv.FormatFloat(float64(expectedMs)/1000, 'f', 1, 64),
				)
				b.WriteString("s diff=")

				diff := track.RuntimeMS - expectedMs
				if diff < 0 {
					diff = -diff
				}

				b.WriteString(strconv.FormatFloat(float64(diff)/1000, 'f', 1, 64))
				b.WriteString("s")
			}

			writeChapterSpan(&b, track, album.ChapterTitles)

			b.WriteByte(']')
		}

		b.WriteByte('\n')
	}

	appendRenameLog(logPath, b.String())
}

// writeChapterSpan writes the chapters track covers, e.g.
// ` chapter=12 "Kapitel 12"` or ` chapters=12-14 "Kapitel 12" .. "Kapitel 14"`.
func writeChapterSpan(b *strings.Builder, track *parser_v2.TrackInfo, titles []string) {
	first, last := track.ChapterFirst, track.ChapterLast
	if first < 1 || last < first || last > len(titles) {
		return
	}

	if first == last {
		fmt.Fprintf(b, " chapter=%d %q", first, titles[first-1])

		return
	}

	fmt.Fprintf(b, " chapters=%d-%d %q .. %q", first, last, titles[first-1], titles[last-1])
}

// appendRenameLog appends one entry to the folder's rename log. Appending
// keeps earlier entries when several imports share a folder (season folders,
// multi-episode audiobooks) instead of each overwriting the last.
func appendRenameLog(logPath, entry string) {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		if fi, serr := f.Stat(); serr == nil && fi.Size() > 0 {
			entry = logger.JoinStrings("\n", entry)
		}

		_, err = f.WriteString(entry)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}

	if err != nil {
		logger.Logtype("error", 1).
			Str("path", logPath).
			Err(err).
			Msg("Failed to write rename log")
	}
}

// writeRenameLogSingle writes a rename log for single-file media (movies, series).
// It uses the collected RenamedFiles entries from Organizerdata to document
// all old->new filename mappings including additional files (subtitles, NFOs, etc.).
func (*Organizer) writeRenameLogSingle(
	targetPath, sourceFolder string,
	o *Organizerdata,
	m *database.ParseInfo,
) {
	logPath := filepath.Join(targetPath, "_rename_log.txt")

	var b strings.Builder

	b.WriteString("Organized: ")
	b.WriteString(time.Now().Format("2006-01-02 15:04:05"))
	b.WriteByte('\n')

	b.WriteString("Title: ")
	b.WriteString(m.Title)

	if m.Year > 0 {
		b.WriteString(" (")
		b.WriteString(strconv.Itoa(int(m.Year)))
		b.WriteByte(')')
	}

	if m.SeasonStr != "" || m.EpisodeStr != "" {
		b.WriteString(" - S")
		b.WriteString(m.SeasonStr)
		b.WriteByte('E')
		b.WriteString(m.EpisodeStr)
	}

	b.WriteByte('\n')

	b.WriteString("Source: ")
	b.WriteString(sourceFolder)
	b.WriteByte('\n')
	b.WriteString("Target: ")
	b.WriteString(targetPath)
	b.WriteString("\n\nRenamed files:\n")

	for renamedFileIndex := range o.RenamedFiles {
		b.WriteString("  ")
		b.WriteString(o.RenamedFiles[renamedFileIndex].OldName)

		if o.RenamedFiles[renamedFileIndex].OldName == o.RenamedFiles[renamedFileIndex].NewName {
			b.WriteString(" (unchanged)")
		} else {
			b.WriteString(" -> ")
			b.WriteString(o.RenamedFiles[renamedFileIndex].NewName)
		}

		b.WriteByte('\n')
	}

	appendRenameLog(logPath, b.String())
}

// unlistedEntry adds a matched album or audiobook that is in no list - for
// music typically a synthetic album the fallback providers built from a
// non-MusicBrainz source - to the add_found list, so the moved files can be
// recorded for it. It returns that list and the new entry; 0 entry when
// add_found is off.
func unlistedEntry(
	cfgp *config.MediaTypeConfig,
	dataCfg *config.MediaDataConfig,
	dbid *uint,
) (int, uint) {
	listid := -1
	if dataCfg != nil && dataCfg.AddFound {
		listid = cfgp.GetMediaListsEntryListID(dataCfg.AddFoundList)
	}

	table := "albums"

	var listEntryID uint

	switch cfgp.IsType {
	case config.MediaTypeMusic:
		listEntryID = importfeed.EnsureAlbumListEntry(dbid, cfgp, listid)
	case config.MediaTypeAudiobook:
		table = "audiobooks"
		listEntryID = importfeed.EnsureAudiobookListEntry(dbid, cfgp, listid)

	default:
		return -1, 0
	}

	if listEntryID > 0 && listid == -1 {
		listid = cfgp.GetMediaListsEntryListID(database.Getdatarow[string](
			false,
			logger.JoinStrings("SELECT listname FROM ", table, " WHERE id = ?"),
			&listEntryID,
		))
	}

	return listid, listEntryID
}

// albumListEntryID resolves the albums.id / audiobooks.id list entry of dbid
// in the list the import targets (0 when there is none).
func albumListEntryID(cfgp *config.MediaTypeConfig, listid int, dbid *uint) uint {
	if listid < 0 || listid >= len(cfgp.Lists) {
		return 0
	}

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		return database.GetAudiobookListEntryID(dbid, &cfgp.Lists[listid].Name)
	case config.MediaTypeMusic:
		return database.GetAlbumListEntryID(dbid, &cfgp.Lists[listid].Name)
	}

	return 0
}

// oldAlbumFiles returns the files the database already holds for the album /
// audiobook (dbalbum_id / dbaudiobook_id, across all lists), with the columns
// the audio priority scorer needs.
func oldAlbumFiles(mediaType uint, dbid *uint) []database.AudioFilePrio {
	if dbid == nil || *dbid == 0 {
		return nil
	}

	switch mediaType {
	case config.MediaTypeMusic:
		return database.Getrowssize[database.AudioFilePrio](
			false,
			"SELECT count() FROM album_files WHERE dbalbum_id = ?",
			"SELECT location, album_id, id, format, bitrate, sample_rate, bit_depth FROM album_files WHERE dbalbum_id = ?",
			dbid,
		)

	case config.MediaTypeAudiobook:
		return database.Getrowssize[database.AudioFilePrio](
			false,
			"SELECT count() FROM audiobook_files WHERE dbaudiobook_id = ?",
			"SELECT location, audiobook_id, id, format, bitrate, 0, 0 FROM audiobook_files WHERE dbaudiobook_id = ?",
			dbid,
		)
	}

	return nil
}

// AlbumLibraryFile is a library file the upgrade check compared against.
type AlbumLibraryFile struct {
	Location string `json:"location"`
	Format   string `json:"format"`
	Bitrate  int    `json:"bitrate"`
}

// AlbumUpgradeCheck is the outcome of albumUpgradeCheck. Priorities are 0
// when nothing was compared (no existing files or no quality profile).
type AlbumUpgradeCheck struct {
	Existing    []AlbumLibraryFile `json:"existing"`
	OldPriority int                `json:"old_priority"`
	NewPriority int                `json:"new_priority"`
	NewFiles    int                `json:"new_files"`
	Allowed     bool               `json:"allowed"`
}

// albumUpgradeCheck reports whether the incoming album may replace the files
// already in the library, mirroring the movie/series errLowerQuality rule: the
// new files must score higher than the existing ones. Equal quality is still
// accepted when it brings more tracks (completing an incomplete album). Old
// rows that are the very files being imported (in-place reorganize) or whose
// files are gone are not "existing" files. Without a quality config there is nothing to compare, so
// the import proceeds as before.
func albumUpgradeCheck(
	cfgp *config.MediaTypeConfig,
	listid int,
	album *parser_v2.AlbumInfo,
	old []database.AudioFilePrio,
) AlbumUpgradeCheck {
	sources := make(map[string]struct{}, len(album.Tracks))
	for trackIndex := range album.Tracks {
		sources[album.Tracks[trackIndex].Filepath] = struct{}{}
	}

	// Stale rows of files no longer on disk must not block a re-download.
	existing := make([]database.AudioFilePrio, 0, len(old))
	for oldIndex := range old {
		if _, ok := sources[old[oldIndex].Location]; ok {
			continue
		}

		if _, err := os.Lstat(old[oldIndex].Location); errors.Is(err, fs.ErrNotExist) {
			continue
		}

		existing = append(existing, old[oldIndex])
	}

	check := AlbumUpgradeCheck{
		Existing: make([]AlbumLibraryFile, len(existing)),
		NewFiles: len(album.Tracks),
		Allowed:  true,
	}
	for existingIndex := range existing {
		check.Existing[existingIndex] = AlbumLibraryFile{
			Location: existing[existingIndex].Location,
			Format:   existing[existingIndex].Format,
			Bitrate:  existing[existingIndex].Bitrate,
		}
	}

	if len(existing) == 0 || listid < 0 || listid >= len(cfgp.Lists) ||
		cfgp.Lists[listid].CfgQuality == nil {
		return check
	}

	qual := cfgp.Lists[listid].CfgQuality

	incoming := make([]database.AudioFilePrio, len(album.Tracks))
	for trackIndex2 := range album.Tracks {
		incoming[trackIndex2] = database.AudioFilePrio{
			Location: album.Tracks[trackIndex2].Filepath,
			Format:   album.Tracks[trackIndex2].Format,
			Bitrate:  album.Tracks[trackIndex2].Bitrate,
		}
		// audiobook_files has no sample rate / bit depth, so score the new
		// files without them as well.
		if cfgp.IsType == config.MediaTypeMusic {
			incoming[trackIndex2].SampleRate = album.Tracks[trackIndex2].SampleRate
			incoming[trackIndex2].BitDepth = album.Tracks[trackIndex2].BitDepth
		}
	}

	oldPrio := searcher.AudioFilesPriority(existing, qual)
	newPrio := searcher.AudioFilesPriority(incoming, qual)

	logger.Logtype("debug", 1).
		Int("old_priority", oldPrio).
		Int("new_priority", newPrio).
		Int("old_files", len(existing)).
		Int("new_files", len(incoming)).
		Msg("album upgrade check")

	check.OldPriority = oldPrio
	check.NewPriority = newPrio
	check.Allowed = oldPrio == 0 || newPrio > oldPrio ||
		(newPrio == oldPrio && len(incoming) > len(existing))

	return check
}

// audioFilesAtTarget lists the audio files currently under o.TargetPath (never
// the library root itself).
func (s *Organizer) audioFilesAtTarget(o *Organizerdata) []string {
	if o.TargetPath == "" || o.TargetPath == s.targetpathCfg.Path ||
		!scanner.CheckFileExist(o.TargetPath) {
		return nil
	}

	var files []string

	err := filepath.WalkDir(o.TargetPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() && parser_v2.HasExtension(path, parser_v2.AudioExtensions) {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		logger.Logtype("error", 1).
			Str("path", o.TargetPath).
			Err(err).
			Msg("Failed to walk target directory")
	}

	return files
}

// moveAlbumIntoPlace moves the album's files to o.TargetPath (already set)
// and only afterwards retires the files they replace: the album's old DB
// files and, when sweepTarget is set and the import is not in place, other
// audio files already in the target folder. Retiring honours MoveReplaced
// (move to the replaced folder) and Replacelower (delete); with neither set
// old files stay on disk. Files that are part of this import (source or new
// path) are never removed - only their stale DB rows are dropped. An old file
// at the exact path a new file takes is stashed in the replaced folder first
// when MoveReplaced is set, and restored if the move fails.
func (s *Organizer) moveAlbumIntoPlace(
	ctx context.Context,
	folder string,
	o *Organizerdata,
	old []database.AudioFilePrio,
	sweepTarget bool,
) (string, error) {
	candidates := make([]string, 0, len(old))
	for oldIndex := range old {
		candidates = append(candidates, old[oldIndex].Location)
	}

	if sweepTarget && filepath.Clean(folder) != filepath.Clean(o.TargetPath) {
		candidates = append(candidates, s.audioFilesAtTarget(o)...)
	}

	keep := make(map[string]struct{}, 2*len(o.MediaFiles))
	opts := scanner.MoveFileOptions{MediaType: s.Cfgp.IsType}
	useGenerated := len(o.Filenames) == len(o.MediaFiles)

	for mediaFileIndex := range o.MediaFiles {
		name := filepath.Base(o.MediaFiles[mediaFileIndex])
		if useGenerated && o.Filenames[mediaFileIndex] != "" {
			name = o.Filenames[mediaFileIndex]
		}

		keep[o.MediaFiles[mediaFileIndex]] = struct{}{}
		keep[scanner.PlannedMovePath(o.MediaFiles[mediaFileIndex], s.sourcepathCfg, o.TargetPath, name, opts)] = struct{}{}
	}

	moveReplaced := s.targetpathCfg.MoveReplaced && s.targetpathCfg.MoveReplacedTargetPath != ""

	type stash struct{ from, to string }

	var stashed []stash

	restore := func() {
		for stashedIndex := range stashed {
			s.restoreStashedFile(stashed[stashedIndex].to, stashed[stashedIndex].from)
		}
	}

	if moveReplaced {
		sources := make(map[string]struct{}, len(o.MediaFiles))
		mediaFiles := o.MediaFiles

		for mediaFileIndex2 := range mediaFiles {
			mediaFile := mediaFiles[mediaFileIndex2]

			sources[mediaFile] = struct{}{}
		}

		seen := make(map[string]struct{}, len(candidates))
		for candidateIndex := range candidates {
			c := candidates[candidateIndex]
			if _, ok := seen[c]; ok {
				continue
			}

			seen[c] = struct{}{}

			_, isTarget := keep[c]
			_, isSource := sources[c]

			if !isTarget || isSource || !scanner.CheckFileExist(c) {
				continue
			}

			to, err := s.stashReplacedFile(c)
			if err != nil {
				restore()

				return "", fmt.Errorf("move replaced file out of the way: %w", err)
			}

			stashed = append(stashed, stash{from: c, to: to})
		}
	}

	newpath, err := s.moveMediaFile(o)
	if err != nil {
		restore()

		return "", err
	}

	retired := make([]string, 0, len(candidates))

	seen := make(map[string]struct{}, len(candidates))
	for candidateIndex2 := range candidates {
		c := candidates[candidateIndex2]

		if ctx.Err() != nil {
			break
		}

		if _, ok := seen[c]; ok {
			continue
		}

		seen[c] = struct{}{}

		if _, ok := keep[c]; ok {
			// The path holds a file of this import now (or held its source):
			// only the old row pointing at it goes.
			s.dropOldFileRecord(c, &c, nil)

			continue
		}

		var rerr error

		switch {
		case moveReplaced:
			rerr = s.moveRemoveOldMediaFile(c, &c, nil, true)
		case s.targetpathCfg.Replacelower:
			rerr = s.moveRemoveOldMediaFile(c, &c, nil, false)
		default:
			// Old files are kept; only rows of files already gone are dropped.
			if _, lerr := os.Lstat(c); errors.Is(lerr, fs.ErrNotExist) {
				s.dropOldFileRecord(c, &c, nil)
			}
		}

		if rerr != nil {
			logger.Logtype("error", 1).
				Str("file", c).
				Err(rerr).
				Msg("Failed to retire replaced album file")

			continue
		}

		retired = append(retired, c)
	}

	// The whole old album goes: leftovers and emptied folders as well.
	if (moveReplaced || s.targetpathCfg.Replacelower) && ctx.Err() == nil {
		s.retireOldAlbumFolders(o, retired, moveReplaced)
	}

	return newpath, nil
}

// updateAlbumTrackPaths points album.Tracks at the files moveMediaFile wrote
// and returns the target folder. The names MoveFile actually used win over the
// generated ones: it keeps the original name for no-rename extensions, and
// recording the planned name would leave the DB and rename log pointing at a
// file that does not exist.
func (*Organizer) updateAlbumTrackPaths(o *Organizerdata, album *parser_v2.AlbumInfo) string {
	targetPath := o.TargetPath

	useMovedNames := len(o.RenamedFiles) == len(album.Tracks)
	useGeneratedFilenames := len(o.Filenames) == len(album.Tracks)

	for trackIndex := range album.Tracks {
		var trackFilename string

		switch {
		case useMovedNames && o.RenamedFiles[trackIndex].NewName != "":
			trackFilename = o.RenamedFiles[trackIndex].NewName
		case useGeneratedFilenames && o.Filenames[trackIndex] != "":
			trackFilename = o.Filenames[trackIndex]
		default:
			trackFilename = filepath.Base(album.Tracks[trackIndex].Filepath)
		}

		album.Tracks[trackIndex].Filepath = filepath.Join(targetPath, trackFilename)
		album.Tracks[trackIndex].Filename = trackFilename
		album.Tracks[trackIndex].GeneratedFilename = trackFilename
	}

	album.SourceFolder = targetPath

	return targetPath
}

// recordImportedAlbum inserts the moved files for the list entry and updates
// its missing / quality_reached flags, scoring the files just added (m is a
// naming carrier, its Priority is always 0).
func (s *Organizer) recordImportedAlbum(
	ctx context.Context,
	targetPath string,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
	listid int,
	listEntryID *uint,
	m *database.ParseInfo,
	source string,
	oldFiles []database.AudioFilePrio,
) {
	presort := s.targetpathCfg != nil && s.targetpathCfg.Usepresort &&
		s.targetpathCfg.PresortFolderPath != ""

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		addAudiobookFilesToDatabase(ctx, targetPath, album, cfgp, *listEntryID, presort)
	case config.MediaTypeMusic:
		addAlbumFilesToDatabase(ctx, targetPath, album, cfgp, *listEntryID, presort)
	}

	providers.MediaImported(cfgp, targetPath)

	if *listEntryID == 0 {
		return
	}

	var reached int

	if listid >= 0 && listid < len(cfgp.Lists) {
		if qual := cfgp.Lists[listid].CfgQuality; qual != nil {
			prio, _ := searcher.GetpriobyfilesAudio(
				cfgp.IsType,
				listEntryID,
				false,
				-1,
				qual,
				false,
			)
			if prio >= qual.CutoffPriority {
				reached = 1
			}
		}
	}

	database.ExecN(
		mtstrings.GetStringsMap(cfgp.IsType, "UpdateMissingReached"),
		&reached,
		listEntryID,
	)

	notifyImportedAlbum(targetPath, album, cfgp, listid, listEntryID, m, source, oldFiles)
}

// notifyImportedAlbum does for an album or audiobook what Organizer.notify
// does for a single file: approved requests are told it arrived, and the
// added_data / upgraded_data notifications are sent.
func notifyImportedAlbum(
	targetPath string,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
	listid int,
	listEntryID *uint,
	m *database.ParseInfo,
	source string,
	oldFiles []database.AudioFilePrio,
) {
	kind := "album"
	if cfgp.IsType == config.MediaTypeAudiobook {
		kind = "audiobook"
	}

	providers.RequestMediaArrived(&kind, listEntryID)

	handler := mediatype.Get(cfgp.IsType)
	if handler == nil || listid < 0 || listid >= len(cfgp.Lists) {
		return
	}

	if m == nil {
		m = &database.ParseInfo{}
	}

	notify := inputNotifier{
		Targetpath:    targetPath,
		SourcePath:    source,
		Configuration: cfgp.Lists[listid].Name,
		Source:        m,
		Time:          logger.TimeGetNow().Format(logger.GetTimeFormat()),
	}

	for i := range oldFiles {
		notify.Replaced = append(notify.Replaced, oldFiles[i].Location)
	}

	var firstFile string
	if len(album.Tracks) > 0 {
		firstFile = album.Tracks[0].Filepath
	}

	namingData := &mediatype.NamingData{}
	if _, ok := handler.FillNamingData(&album.DatabaseID, firstFile, m, namingData); ok {
		notify.Dbaudiobook = namingData.Dbaudiobook
		notify.Dbalbum = namingData.Dbalbum
		notify.Author = namingData.Author
		notify.BookSeries = namingData.BookSeries
		notify.Artist = namingData.Artist
		notify.AlbumArtist = namingData.AlbumArtist
	}

	title, year, externalID, series, season, episode, identifier, ok := handler.FillNotifyData(
		&album.DatabaseID,
	)
	if !ok {
		return
	}

	notify.Title, notify.Year, notify.Tvdb = title, year, externalID
	notify.Series, notify.Season, notify.Episode, notify.Identifier = series, season, episode, identifier

	event := providers.EventAddedData
	if len(notify.Replaced) > 0 {
		event = providers.EventUpgradedData
	}

	providers.NotifyEvent(cfgp, event, &notify, func(n *config.MediaNotificationConfig) {
		notify.ReplacedPrefix = n.ReplacedPrefix
	})
}

// generateTrackFilenames generates filenames for each track using the naming template.
func (s *Organizer) generateTrackFilenames(
	_ *Organizerdata,
	m *database.ParseInfo,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
) []string {
	if len(album.Tracks) == 0 {
		return nil
	}

	// Get the filename template from the naming config
	_, filenameTemplate := logger.SplitByLR(s.Cfgp.Naming, checksplit(s.Cfgp.Naming))
	if filenameTemplate == "" {
		// Fallback to original filenames
		filenames := make([]string, len(album.Tracks))
		for trackIndex := range album.Tracks {
			track := &album.Tracks[trackIndex]

			filenames[trackIndex] = filepath.Base(track.Filepath)
		}

		return filenames
	}

	handler := mediatype.Get(cfgp.IsType)
	if handler == nil {
		return nil
	}

	// Fetch track/chapter titles from authoritative sources
	var (
		dbTrackTitles []string
		dbtracks      []database.Dbtrack
	)

	// dbtrackByNum: (disc_number*10000 + track_number) → Dbtrack, populated for
	// music so title/track lookup is by track number rather than by position.
	// Positional indexing breaks when unmatched DB tracks are skipped — every
	// subsequent idx maps to the wrong dbtracks entry (one off per skipped track).
	var dbtrackByNum map[int64]database.Dbtrack

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		// Fetch chapter titles from Audnex
		audnexProvider := providers.GetAudnex()
		if audnexProvider == nil {
			break
		}

		var dbaudiobook database.Dbaudiobook

		if dbaudiobook.GetDbaudiobookByIDP(&album.DatabaseID) != nil || dbaudiobook.ASIN == "" {
			break
		}

		chaptersT, errT := audnexProvider.GetChaptersByASIN(
			context.Background(), dbaudiobook.ASIN, cfgp.AudibleRegion,
		)
		if errT != nil {
			break
		}

		dbTrackTitles, album.ChapterNote = assignAudiobookChapters(chaptersT, album.Tracks)
		if len(album.Tracks) == 1 {
			if note := embeddedChapterNote(&album.Tracks[0], len(chaptersT)); note != "" {
				album.ChapterNote = logger.JoinStrings(album.ChapterNote, "; ", note)
			}
		}

		album.ChapterTitles = make([]string, len(chaptersT))
		for chaptersTIndex := range chaptersT {
			album.ChapterTitles[chaptersTIndex] = chaptersT[chaptersTIndex].Title
		}

	case config.MediaTypeMusic:
		// Fetch track titles from dbtracks (MusicBrainz/Discogs data)
		dbtracks = database.Getrowssize[database.Dbtrack](
			false,
			"SELECT count() FROM dbtracks WHERE dbalbum_id = ?",
			"SELECT id, title, track_number, disc_number, dbalbum_id, runtime_ms FROM dbtracks WHERE dbalbum_id = ? ORDER BY disc_number, track_number",
			&album.DatabaseID,
		)
		if len(dbtracks) == 0 {
			break
		}

		dbtrackByNum = make(map[int64]database.Dbtrack, len(dbtracks))
		for dbtrackIndex := range dbtracks {
			disc := int64(dbtracks[dbtrackIndex].DiscNumber)
			if disc == 0 {
				disc = 1
			}

			dbtrackByNum[disc*10000+int64(dbtracks[dbtrackIndex].TrackNumber)] = dbtracks[dbtrackIndex]
		}
	}

	// Compute total disc count once — it is the same for every track in the album.
	// Priority: album.DiscCount → count distinct non-zero DiscNumber values across tracks.
	totalDiscs := album.DiscCount
	if totalDiscs == 0 {
		seen := make(map[int]struct{}, 4)
		for trackIndex2 := range album.Tracks {
			if album.Tracks[trackIndex2].DiscNumber > 0 {
				seen[album.Tracks[trackIndex2].DiscNumber] = struct{}{}
			}
		}

		totalDiscs = len(seen)
	}

	// Hoist per-track temporaries outside the loop so they escape to heap once
	// (at function entry) rather than once per track.
	var (
		trackM     database.ParseInfo
		forparser  parsertype
		namingData mediatype.NamingData
	)

	filenames := make([]string, len(album.Tracks))
	for trackIndex3, track := range album.Tracks {
		trackM = *m
		trackM.Episode = track.TrackNumber

		forparser = parsertype{Source: &trackM}
		namingData = mediatype.NamingData{}

		_, ok := handler.FillNamingData(&album.DatabaseID, track.Filepath, &trackM, &namingData)
		if !ok {
			// Fallback to original filename
			filenames[trackIndex3] = filepath.Base(track.Filepath)
			continue
		}

		// Copy naming data to forparser
		forparser.Dbalbum = namingData.Dbalbum
		forparser.Dbtrack = namingData.Dbtrack
		forparser.Artist = namingData.Artist
		forparser.AlbumArtist = namingData.AlbumArtist

		forparser.Title = track.Title
		if cfgp.IsType == config.MediaTypeAudiobook {
			forparser.Track = trackIndex3 + 1
		} else {
			forparser.Track = track.TrackNumber
		}

		forparser.Disc = track.DiscNumber
		// Prefer the DB-queried disc count (stored in trackM.Season by FillNamingData);
		// fall back to the pre-computed totalDiscs (album.DiscCount or distinct-disc count).
		if trackM.Season > 0 {
			forparser.TotalDiscs = trackM.Season
		} else {
			forparser.TotalDiscs = totalDiscs
		}

		forparser.Dbaudiobook = namingData.Dbaudiobook
		forparser.DbaudiobookChapter = namingData.DbaudiobookChapter
		forparser.Author = namingData.Author

		// Use database track data / title.
		// Music: look up by (disc, track) number — album.Tracks is the matched
		// subset and may have gaps where DB tracks were unmatched, so positional
		// indexing would assign the wrong title to every track after a gap.
		// Audiobook: chapter title per track (see assignAudiobookChapters).
		if dbtrackByNum != nil {
			disc := int64(track.DiscNumber)
			if disc == 0 {
				disc = 1
			}

			key := disc*10000 + int64(track.TrackNumber)
			if dt, ok := dbtrackByNum[key]; ok {
				forparser.Dbtrack = dt
				if dt.Title != "" {
					forparser.Title = dt.Title
				}
			}
		} else if trackIndex3 < len(dbTrackTitles) && dbTrackTitles[trackIndex3] != "" {
			forparser.Title = dbTrackTitles[trackIndex3]
		}

		// Parse the filename template
		_, filename, err := logger.ParseStringTemplate(filenameTemplate, &forparser)
		if err != nil || filename == "" {
			// Fallback to original filename
			filenames[trackIndex3] = filepath.Base(track.Filepath)
			album.Tracks[trackIndex3].GeneratedFilename = filenames[trackIndex3]
			continue
		}

		// Add extension from original file
		ext := filepath.Ext(track.Filepath)

		logger.Path(&filename, false)

		filename = cleanPathName(filename)

		filenames[trackIndex3] = logger.JoinStrings(filename, ext)
		album.Tracks[trackIndex3].GeneratedFilename = filenames[trackIndex3]
	}

	return filenames
}

// chapterStartSlackMs lets a file that starts just before a chapter boundary
// (rounding, a few ms of silence) be named after that chapter, and one that
// ends just after a boundary not count the next chapter.
const chapterStartSlackMs = 2_000

// assignAudiobookChapters sets ChapterFirst/ChapterLast of each track and
// returns the chapter title each track is named after, plus a note for the
// rename log on how the files were mapped. With as many tracks as chapters it
// is by position, and a single file covers all chapters under the first
// title. Files cut differently than the chapters cover the chapters their
// time span falls into - the summed runtime of the files before each one,
// scaled to the chapters' total - and are named after the chapter they start
// in.
func assignAudiobookChapters(
	chapters []apiexternal_v2.AudiobookChapter,
	tracks []parser_v2.TrackInfo,
) (titles []string, note string) {
	n := len(chapters)
	if n == 0 || len(tracks) == 0 {
		return nil, ""
	}

	titles = make([]string, len(tracks))

	if len(tracks) == n {
		for trackIndex := range tracks {
			tracks[trackIndex].ChapterFirst, tracks[trackIndex].ChapterLast = trackIndex+1, trackIndex+1
			titles[trackIndex] = chapters[trackIndex].Title
		}

		return titles, fmt.Sprintf("one file per chapter (%d chapters)", n)
	}

	if len(tracks) == 1 {
		tracks[0].ChapterFirst, tracks[0].ChapterLast = 1, n
		titles[0] = chapters[0].Title

		return titles, fmt.Sprintf("one file for all %d chapters", n)
	}

	starts := make([]int64, n)

	var chaptersMs int64

	for chapterIndex := range chapters {
		starts[chapterIndex] = chaptersMs

		length := chapters[chapterIndex].LengthMs
		if length <= 0 {
			length = chapters[chapterIndex].Duration.Milliseconds()
		}

		chaptersMs += length
	}

	var localMs int64

	for trackIndex2 := range tracks {
		localMs += tracks[trackIndex2].RuntimeMS
	}

	if chaptersMs <= 0 || localMs <= 0 {
		return nil, ""
	}

	// chapterAt returns the index of the chapter position ms falls into.
	chapterAt := func(ms int64) int {
		ch := 0
		for ch+1 < n && starts[ch+1] <= ms {
			ch++
		}

		return ch
	}

	var before int64

	for trackIndex3 := range tracks {
		first := chapterAt(before*chaptersMs/localMs + chapterStartSlackMs)

		before += tracks[trackIndex3].RuntimeMS

		last := max(chapterAt(before*chaptersMs/localMs-chapterStartSlackMs), first)

		tracks[trackIndex3].ChapterFirst, tracks[trackIndex3].ChapterLast = first+1, last+1
		titles[trackIndex3] = chapters[first].Title
	}

	diff := localMs - chaptersMs
	if diff < 0 {
		diff = -diff
	}

	return titles, fmt.Sprintf(
		"%d files for %d chapters, mapped by runtime (files %s, chapters %s, difference %.1fs); each file is named after the chapter it starts in",
		len(tracks),
		n,
		formatHMS(localMs),
		formatHMS(chaptersMs),
		float64(diff)/1000,
	)
}

// embeddedChapterNote describes for the rename log what happens to the
// chapter list inside a single file holding a book of bookChapters chapters.
func embeddedChapterNote(t *parser_v2.TrackInfo, bookChapters int) string {
	n := len(t.Chapters)

	switch {
	case t.ReleaseChapters == nil && n == 0:
		return ""
	case t.ReleaseChapters == nil:
		return fmt.Sprintf("its %d embedded chapters are kept", n)
	case len(t.ReleaseChapters) != n || !sameChapterStarts(t.ReleaseChapters, t.Chapters):
		return fmt.Sprintf(
			"its %d embedded chapters are replaced by the book's %d, start times scaled to the file's runtime",
			n,
			len(t.ReleaseChapters),
		)

	case n == bookChapters:
		return fmt.Sprintf("its %d embedded chapters get the book's chapter titles", n)
	default:
		return fmt.Sprintf(
			"its %d embedded chapters are kept, each titled after the book chapter it starts in", n)
	}
}

// sameChapterStarts reports whether two chapter lists start at the same times.
func sameChapterStarts(a, b []tags.Chapter) bool {
	return slices.EqualFunc(a, b, func(x, y tags.Chapter) bool { return x.StartMS == y.StartMS })
}

// formatHMS formats ms as h:mm:ss.
func formatHMS(ms int64) string {
	s := ms / 1000

	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// addAudiobookFilesToDatabase is a local wrapper that calls importfeed's add function.
func addAudiobookFilesToDatabase(
	ctx context.Context,
	folder string,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
	audiobookListID uint,
	presort bool,
) {
	if album.DatabaseID == 0 {
		return
	}

	// audiobookListID is the audiobooks.id list entry (albumListEntryID)
	if audiobookListID == 0 {
		logger.Logtype("error", 1).
			Str("folder", folder).
			Uint("dbaudiobookID", album.DatabaseID).
			Msg("Could not find audiobook list entry for dbaudiobook_id")

		return
	}

	// Update rootpath; not to a presort folder, as for single files: the
	// item is moved on from there, and an upgrade would land in it again.
	if !presort {
		if err := database.UpdateAudiobookRootpath(new(audiobookListID), new(folder)); err != nil {
			logger.Logtype("error", 1).
				Str("folder", folder).
				Err(err).
				Msg("Failed to update audiobook rootpath")
		}
	}

	// Add each file to the database
	filesAdded := 0
	for trackIndex := range album.Tracks {
		if err := ctx.Err(); err != nil {
			return
		}

		// Skip files already in database
		if database.AudiobookFileExists(&album.Tracks[trackIndex].Filepath) {
			continue
		}

		// Insert file record (audiobookListID = audiobooks.id, album.DatabaseID = dbaudiobook_id)
		if err := database.InsertAudiobookFile(
			new(audiobookListID),
			&album.Tracks[trackIndex].Filepath,
			&album.Tracks[trackIndex].Filename,
			&album.Tracks[trackIndex].Extension,
			&album.Tracks[trackIndex].Format,
			&album.Tracks[trackIndex].QualityProfile,
			&album.Tracks[trackIndex].FileSize,
			&album.Tracks[trackIndex].Bitrate,
			&album.Tracks[trackIndex].RuntimeMS,
			&album.Tracks[trackIndex].TrackNumber,
			&album.Tracks[trackIndex].DiscNumber,
			&album.DatabaseID,
		); err != nil {
			logger.Logtype("error", 1).
				Str("file", album.Tracks[trackIndex].Filepath).
				Err(err).
				Msg("Failed to insert audiobook file")

			continue
		}

		filesAdded++

		// Tag file if added (add to cache)
		if config.GetSettingsGeneral().UseFileCache {
			database.AppendCacheMap(
				cfgp.IsType,
				logger.CacheFiles,
				album.Tracks[trackIndex].Filepath,
			)
		}
	}

	if filesAdded > 0 {
		logger.Logtype("info", 1).
			Str("folder", folder).
			Str("title", album.Title).
			Uint("audiobook_id", album.DatabaseID).
			Int("files_added", filesAdded).
			Msg("Added audiobook files to database")
	}
}

// addAlbumFilesToDatabase is a local wrapper that calls importfeed's add function.
func addAlbumFilesToDatabase(
	ctx context.Context,
	folder string,
	album *parser_v2.AlbumInfo,
	cfgp *config.MediaTypeConfig,
	albumListID uint,
	presort bool,
) {
	// This would ideally call importfeed.AddAlbumFilesToDatabase
	// but since that function is not exported, we duplicate the logic here
	if album.DatabaseID == 0 {
		return
	}

	// albumListID is the albums.id list entry (albumListEntryID); album.DatabaseID
	// is dbalbum_id, NOT albums.id
	if albumListID == 0 {
		logger.Logtype("warn", 1).
			Str("folder", folder).
			Uint("dbalbumID", album.DatabaseID).
			Msg("Could not find album list entry for dbalbum_id")

		return
	}

	// Update rootpath using the correct albums.id (not to a presort folder,
	// see addAudiobookFilesToDatabase)
	if !presort {
		if err := database.UpdateAlbumRootpath(new(albumListID), new(folder)); err != nil {
			logger.Logtype("error", 1).
				Str("folder", folder).
				Err(err).
				Msg("Failed to update album rootpath")
		}
	}

	// Add each file to the database
	filesAdded := 0
	for trackIndex := range album.Tracks {
		if err := ctx.Err(); err != nil {
			return
		}

		// Skip files already in database
		if database.AlbumFileExists(&album.Tracks[trackIndex].Filepath) {
			continue
		}

		// Insert file record — albumListID is albums.id, album.DatabaseID is dbalbum_id
		trackFile := &database.TrackFileInfo{
			Filepath:       album.Tracks[trackIndex].Filepath,
			Filename:       album.Tracks[trackIndex].Filename,
			Extension:      album.Tracks[trackIndex].Extension,
			Format:         album.Tracks[trackIndex].Format,
			QualityProfile: album.Tracks[trackIndex].QualityProfile,
			Artist:         strings.TrimSpace(album.Tracks[trackIndex].Artist),
			FileSize:       album.Tracks[trackIndex].FileSize,
			Bitrate:        album.Tracks[trackIndex].Bitrate,
			SampleRate:     album.Tracks[trackIndex].SampleRate,
			BitDepth:       album.Tracks[trackIndex].BitDepth,
			RuntimeMS:      album.Tracks[trackIndex].RuntimeMS,
			TrackNumber:    album.Tracks[trackIndex].TrackNumber,
			DiscNumber:     album.Tracks[trackIndex].DiscNumber,
		}
		if err := database.InsertAlbumFile(
			albumListID,
			trackFile,
			album.Tracks[trackIndex].AcoustID,
			album.DatabaseID,
			0,
		); err != nil {
			logger.Logtype("error", 1).
				Str("file", album.Tracks[trackIndex].Filepath).
				Err(err).
				Msg("Failed to insert album file")

			continue
		}

		filesAdded++

		// Tag file if added (add to cache)
		if config.GetSettingsGeneral().UseFileCache {
			database.AppendCacheMap(
				cfgp.IsType,
				logger.CacheFiles,
				album.Tracks[trackIndex].Filepath,
			)
		}
	}

	if filesAdded > 0 {
		logger.Logtype("info", 1).
			Str("folder", folder).
			Str("title", album.Title).
			Uint("album_id", album.DatabaseID).
			Int("files_added", filesAdded).
			Msg("Added album files to database")
	}
}

// fetchCoverArt downloads cover art from a URL and returns the image data and MIME type.
func fetchCoverArt(coverURL string) ([]byte, string) {
	if coverURL == "" {
		return nil, ""
	}

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		coverURL,
		nil,
	)
	if err != nil {
		logger.Logtype("warn", 1).
			Str("url", coverURL).
			Err(err).
			Msg("Failed to create cover art request")

		return nil, ""
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		logger.Logtype("warn", 1).Str("url", coverURL).Err(err).Msg("Failed to fetch cover art")

		return nil, ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, ""
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20)) // 10MB max
	if err != nil {
		return nil, ""
	}

	mime := resp.Header.Get("Content-Type")
	if mime == "" {
		mime = http.DetectContentType(data)
	}

	return data, mime
}

// tagAlbumFiles writes proper metadata tags to all tracks in an album.
// It uses the tags package to write tags based on the album and track information.
func (s *Organizer) tagAlbumFiles(ctx context.Context, album *parser_v2.AlbumInfo) error {
	embedArt := false

	embedLyrics := false
	for dataIndex := range s.Cfgp.Data {
		if s.Cfgp.Data[dataIndex].EmbedArt {
			embedArt = true
		}

		if s.Cfgp.Data[dataIndex].EmbedLyrics {
			embedLyrics = true
		}
	}

	return TagAlbumFiles(
		ctx,
		s.Cfgp.IsType,
		&TagOptions{EmbedArt: embedArt, EmbedLyrics: embedLyrics},
		album,
	)
}

// TagOptions is what TagAlbumFiles embeds besides the texts.
type TagOptions struct {
	EmbedArt    bool
	EmbedLyrics bool
	// CoverData is the cover to embed; without it EmbedArt loads the album's.
	CoverData []byte
	CoverMIME string
}

// trackArtist is the artist of a track that has none from the database: the
// one in the file, else the album's.
func trackArtist(path, albumArtist string) string {
	if t, err := tags.ReadTags(path); err == nil && t != nil && t.Artist != "" {
		return t.Artist
	}

	if albumArtist == "Various Artists" {
		return ""
	}

	return albumArtist
}

// TagAlbumFiles writes metadata tags to all audio files in an album. Files
// that fail don't stop the others; the error counts them.
// It looks up artist/author, album metadata, and cover art from the database,
// then writes tags to each track file. This is exported so it can be called
// from API endpoints for re-tagging existing files.
func TagAlbumFiles(
	ctx context.Context,
	mediaType uint,
	opts *TagOptions,
	album *parser_v2.AlbumInfo,
) error {
	// Determine album artist from DB first (more reliable than file tags),
	// then fall back to file tags.
	var (
		albumArtist                                                 string
		mbReleaseID, mbReleaseGroupID, mbArtistID, dbLabel, dbGenre string
	)

	if album.DatabaseID > 0 {
		switch mediaType {
		case config.MediaTypeAudiobook:
			// For audiobooks, query dbaudiobook_authors/dbauthors
			database.Scanrowsdyn(false,
				"SELECT au.name FROM dbauthors au "+
					"JOIN dbaudiobook_authors aa ON au.id = aa.dbauthor_id "+
					"WHERE aa.dbaudiobook_id = ? LIMIT 1",
				&albumArtist, &album.DatabaseID)

		case config.MediaTypeMusic:
			// For music, query dbalbum_artists/dbartists
			var artistCount int

			database.Scanrowsdyn(false,
				"SELECT count() FROM dbalbum_artists WHERE dbalbum_id = ?",
				&artistCount, &album.DatabaseID)

			if artistCount > 3 {
				albumArtist = "Various Artists"
			} else {
				database.Scanrowsdyn(false,
					"SELECT ar.name FROM dbartists ar "+
						"JOIN dbalbum_artists aa ON ar.id = aa.dbartist_id "+
						"WHERE aa.dbalbum_id = ? ORDER BY aa.position LIMIT 1",
					&albumArtist, &album.DatabaseID)
			}

			// Look up album-level metadata
			var dbAlbum database.Dbalbum

			if err := dbAlbum.GetDbalbumByIDP(&album.DatabaseID); err == nil {
				mbReleaseID = dbAlbum.MusicbrainzReleaseID
				mbReleaseGroupID = dbAlbum.MusicbrainzReleaseGroupID
				dbLabel = dbAlbum.Label
				dbGenre = dbAlbum.Genres
			}

			// Get primary artist MusicBrainz ID via album-artist relationship
			database.Scanrowsdyn(false,
				"SELECT ar.musicbrainz_id FROM dbartists ar "+
					"JOIN dbalbum_artists aa ON ar.id = aa.dbartist_id "+
					"WHERE aa.dbalbum_id = ? ORDER BY aa.position LIMIT 1",
				&mbArtistID, &album.DatabaseID)
		}
	}

	// Fall back to file tags if DB lookup didn't produce a result
	if albumArtist == "" {
		albumArtist = album.AlbumArtist
	}

	if albumArtist == "" {
		albumArtist = album.Artist
	}

	// Resolve genre: prefer album info from file tags, fall back to database
	genre := album.Genre
	if genre == "" {
		genre = dbGenre
	}

	// Resolve label: prefer database (more reliable), fall back to AlbumInfo
	label := dbLabel
	if label == "" {
		label = album.Label
	}

	// Fetch and embed cover art if enabled
	coverData, coverMIME := opts.CoverData, opts.CoverMIME

	if len(coverData) == 0 && opts.EmbedArt && album.DatabaseID > 0 {
		var coverURL string

		switch mediaType {
		case config.MediaTypeAudiobook:
			database.Scanrowsdyn(false,
				"SELECT cover_url FROM dbaudiobooks WHERE id = ?",
				&coverURL, &album.DatabaseID)

		case config.MediaTypeMusic:
			database.Scanrowsdyn(false,
				"SELECT cover_url FROM dbalbums WHERE id = ?",
				&coverURL, &album.DatabaseID)
		}

		// Fall back to Cover Art Archive for MusicBrainz releases without a stored cover URL
		if coverURL == "" && mbReleaseID != "" {
			coverURL = logger.JoinStrings("https://coverartarchive.org/release/", url.PathEscape(
				mbReleaseID,
			), "/front")
		}

		if coverURL != "" {
			coverData, coverMIME = fetchCoverArt(coverURL)
			if len(coverData) > 0 {
				logger.Logtype("debug", 0).
					Str("url", coverURL).
					Int("size", len(coverData)).
					Str("mime", coverMIME).
					Msg("Fetched cover art for embedding")
			}
		}
	}

	var (
		failed  int
		lastErr error
	)

	for trackIndex := range album.Tracks {
		if err := ctx.Err(); err != nil {
			return err
		}

		// Create AudioTags struct from track info
		audioTags := &tags.AudioTags{
			Title:            album.Tracks[trackIndex].Title,
			Artist:           album.Tracks[trackIndex].Artist,
			Album:            album.Title,
			AlbumArtist:      albumArtist,
			Genre:            genre,
			Year:             album.Year,
			TrackNumber:      album.Tracks[trackIndex].TrackNumber,
			TotalTracks:      album.TrackCount,
			DiscNumber:       album.Tracks[trackIndex].DiscNumber,
			TotalDiscs:       album.DiscCount,
			Label:            label,
			CatalogNum:       album.CatalogNumber,
			MBReleaseID:      mbReleaseID,
			MBReleaseGroupID: mbReleaseGroupID,
			MBArtistID:       mbArtistID,
			MBAlbumArtistID:  mbArtistID,
		}

		if audioTags.Artist == "" {
			audioTags.Artist = trackArtist(album.Tracks[trackIndex].Filepath, albumArtist)
		}

		// Add track-level MusicBrainz IDs if available
		if album.Tracks[trackIndex].MusicBrainzID != "" {
			audioTags.MBRecordingID = album.Tracks[trackIndex].MusicBrainzID
		}

		if album.Tracks[trackIndex].AcoustID != "" {
			audioTags.AcoustID = album.Tracks[trackIndex].AcoustID
		}

		if album.Tracks[trackIndex].ISRC != "" {
			audioTags.ISRC = album.Tracks[trackIndex].ISRC
		}

		// Add audiobook-specific fields
		if album.Tracks[trackIndex].Narrator != "" {
			audioTags.Composer = album.Tracks[trackIndex].Narrator // Store narrator in composer field
		}

		if album.Tracks[trackIndex].ASIN != "" {
			audioTags.CatalogNum = album.Tracks[trackIndex].ASIN // Store ASIN in catalog number field
		}

		// A single-file audiobook gets chapters named after the book's
		// (importfeed.releaseChapterList; MP4 only).
		audioTags.Chapters = album.Tracks[trackIndex].ReleaseChapters

		// Embed cover art if available. Without one, WriteTags keeps the
		// cover already embedded (tags.TestWriteTagsKeepsCover).
		if len(coverData) > 0 {
			audioTags.CoverData = coverData
			audioTags.CoverMIME = coverMIME
		}

		// Fetch and embed lyrics when enabled.
		if opts.EmbedLyrics && audioTags.Title != "" {
			lyrCtx, lyrCancel := context.WithTimeout(context.Background(), 15*time.Second)
			lyr := lyrics.Fetch(lyrCtx, audioTags.Artist, audioTags.Title, audioTags.Album)

			lyrCancel()

			if lyr != "" {
				audioTags.Lyrics = lyr
				logger.Logtype("debug", 0).
					Str("file", album.Tracks[trackIndex].Filepath).
					Str("title", audioTags.Title).
					Msg("Fetched lyrics for embedding")
			}
		}

		// Write tags to file; a started write runs to its end.
		if err := tags.WriteTags(context.WithoutCancel(ctx), album.Tracks[trackIndex].Filepath, audioTags); err != nil {
			logger.Logtype("error", 1).
				Str("file", album.Tracks[trackIndex].Filepath).
				Err(err).
				Msg("Failed to write tags to file")

			// Continue with other files even if one fails
			failed++

			lastErr = err

			continue
		}

		logger.Logtype("debug", 0).
			Str("file", album.Tracks[trackIndex].Filepath).
			Str("title", album.Tracks[trackIndex].Title).
			Int("track", album.Tracks[trackIndex].TrackNumber).
			Msg("Successfully wrote tags to file")
	}

	if failed > 0 {
		return fmt.Errorf("%d of %d files not tagged: %w", failed, len(album.Tracks), lastErr)
	}

	return nil
}

// ---------------------------------------------------------------------------
// ForceMatchAlbumFolder — force-match a folder against a known MBID / ASIN
// ---------------------------------------------------------------------------

// AlbumForce names the release ForceMatchAlbumFolder matches a folder to.
type AlbumForce struct {
	// ID is a MusicBrainz release ID (music) or ASIN (audiobook), imported
	// through AddFound when it is not in the database yet.
	ID string
	// DBID is a dbalbums (music) or dbaudiobooks (audiobook) row; it takes
	// precedence over ID.
	DBID uint
	// File restricts the match to one file of a multi-episode audiobook
	// folder, organized as its own audiobook. Requires DBID.
	File string
}

func (f *AlbumForce) set() bool {
	return f.ID != "" || f.DBID != 0
}

// match matches folder to the forced release, or runs the normal matcher
// when nothing is forced.
func (f *AlbumForce) match(
	ctx context.Context,
	folder string,
	cfgp *config.MediaTypeConfig,
	dataCfg *config.MediaDataConfig,
) (*parser_v2.AlbumInfo, string, *importfeed.MatchReport) {
	switch {
	case f.File != "":
		album := importfeed.SingleAudiobookFileByDBID(f.File, f.DBID)
		if album == nil {
			return nil, "no_match", nil
		}

		return album, "", nil

	case f.DBID != 0:
		return importfeed.MatchAudioFolderAsAlbumByDBID(ctx, folder, cfgp, dataCfg, false, f.DBID)
	default:
		return importfeed.MatchAudioFolderAsAlbumForced(ctx, folder, cfgp, dataCfg, false, &f.ID)
	}
}

// AlbumForceMatchTrack holds the per-track rename plan returned in preview mode.
type AlbumForceMatchTrack struct {
	Source      string `json:"source"` // current file path (basename)
	Target      string `json:"target"` // target filename after rename
	TrackNumber int    `json:"track_number"`
	DiscNumber  int    `json:"disc_number"`
	Title       string `json:"title"`
	DBRuntimeMS int64  `json:"db_runtime_ms"`
}

// AlbumForceMatchPreview is the response body for preview mode.
type AlbumForceMatchPreview struct {
	FolderTarget string                 `json:"folder_target"` // computed target folder path
	Title        string                 `json:"title"`
	Artist       string                 `json:"artist"`
	Year         int                    `json:"year"`
	Tracks       []AlbumForceMatchTrack `json:"tracks"`
	// Upgrade is the check that decides whether the run replaces what the
	// library already holds or stops with lower_quality.
	Upgrade AlbumUpgradeCheck `json:"upgrade"`
}

// ForceMatchAlbumFolder matches folder against the forced release and either
// previews the rename plan or executes the full organize workflow.
//
// When preview is true the function returns a filled *AlbumForceMatchPreview and a
// nil error without touching any files.  When preview is false it runs the full
// organize pipeline (tag → move → DB insert) and returns nil, nil on success.
func (s *Organizer) ForceMatchAlbumFolder(
	ctx context.Context,
	folder string,
	cfgp *config.MediaTypeConfig,
	data *config.MediaDataImportConfig,
	force AlbumForce,
	preview bool,
) (*AlbumForceMatchPreview, error) {
	if !force.set() || (force.File != "" && force.DBID == 0) {
		return nil, errors.New("no release to match against")
	}

	// Build the MediaDataConfig the same way organizeAlbumFolderViaAPI does so that
	// force-match uses identical weights, tolerances, and release-type filters.
	dataCfg := AlbumDataConfig(data, cfgp)

	// Match — always skip adding to DB at this stage so preview can inspect first.
	album, reason, _ := force.match(ctx, folder, cfgp, dataCfg)
	if reason != "" || album == nil {
		return nil, fmt.Errorf("match failed: %s", reason)
	}

	// Build the ParseInfo / Organizerdata needed for naming.
	m := database.ParseInfo{}

	m.Title = album.Title

	m.Year = uint16(album.Year)

	var listname, rootpath string

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		database.GetdatarowArgs(
			"SELECT listname, rootpath FROM audiobooks WHERE dbaudiobook_id = ? LIMIT 1",
			&album.DatabaseID, &listname, &rootpath)

	case config.MediaTypeMusic:
		database.GetdatarowArgs(
			"SELECT listname, rootpath FROM albums WHERE dbalbum_id = ? LIMIT 1",
			&album.DatabaseID, &listname, &rootpath)
	}

	listid := cfgp.GetMediaListsEntryListID(listname)
	listEntryID := albumListEntryID(cfgp, listid, &album.DatabaseID)

	if listEntryID == 0 && !preview {
		listid, listEntryID = unlistedEntry(cfgp, dataCfg, &album.DatabaseID)
		if listEntryID == 0 {
			return nil, fmt.Errorf("%w: the release is in no list of this media group (add_found is off)", errNoListIDFound)
		}
	}

	switch cfgp.IsType {
	case config.MediaTypeAudiobook:
		m.DbaudiobookID = album.DatabaseID
		m.AudiobookID = listEntryID

	case config.MediaTypeMusic:
		m.DbalbumID = album.DatabaseID
		m.AlbumID = listEntryID
	}

	o := &Organizerdata{
		Folder:     folder,
		MediaFiles: make([]string, len(album.Tracks)),
		Listid:     listid,
		Rootpath:   rootpath,
	}
	for trackIndex := range album.Tracks {
		track := &album.Tracks[trackIndex]

		o.MediaFiles[trackIndex] = track.Filepath
	}

	if len(o.MediaFiles) > 0 {
		o.MediaFile = o.MediaFiles[0]
	}

	s.GenerateNamingTemplate(o, &m, &album.DatabaseID)

	// GenerateNamingTemplate clears Foldername on purpose when the album
	// already has a rootpath (that is the full album folder), so only an
	// empty Foldername without a rootpath is a naming failure.
	if o.Foldername == "" && (o.Rootpath == "" || o.Rootpath == s.targetpathCfg.Path) {
		return nil, errors.New("failed to generate folder name")
	}

	o.Filenames = s.generateTrackFilenames(o, &m, album, cfgp)

	// Compute the target folder exactly as the organize run will.
	s.applyPresort(o)
	s.setTargetPath(o)

	targetFolder := o.TargetPath

	if preview {
		// Without a list entry the run creates one in the add_found list
		// (unlistedEntry); preview must not write it, so only pick that list.
		checkList := listid
		if listEntryID == 0 {
			checkList = -1
			if dataCfg != nil && dataCfg.AddFound {
				checkList = cfgp.GetMediaListsEntryListID(dataCfg.AddFoundList)
			}
		}

		result := &AlbumForceMatchPreview{
			FolderTarget: targetFolder,
			Title:        album.Title,
			Artist:       album.Artist,
			Year:         album.Year,
			Tracks:       make([]AlbumForceMatchTrack, 0, len(album.Tracks)),
			Upgrade: albumUpgradeCheck(cfgp, checkList, album,
				oldAlbumFiles(cfgp.IsType, &album.DatabaseID)),
		}
		for trackIndex2 := range album.Tracks {
			track := &album.Tracks[trackIndex2]

			targetName := ""
			if trackIndex2 < len(o.Filenames) {
				targetName = o.Filenames[trackIndex2]
			}

			result.Tracks = append(result.Tracks, AlbumForceMatchTrack{
				Source:      filepath.Base(track.Filepath),
				Target:      targetName,
				TrackNumber: track.TrackNumber,
				DiscNumber:  track.DiscNumber,
				Title:       track.Title,
				DBRuntimeMS: track.ExpectedRuntimeMS,
			})
		}

		return result, nil
	}

	if force.File != "" {
		if err := s.organizeEpisodeFile(
			ctx,
			filepath.Dir(force.File),
			force.File,
			album,
			cfgp,
			dataCfg,
			false,
		); err != nil {
			if errors.Is(err, errLowerQuality) {
				return nil, fmt.Errorf("not organized: %s", skipReasonText["lower_quality"])
			}

			return nil, fmt.Errorf("organize failed: %w", err)
		}

		return nil, nil
	}

	// Run mode — hand off to the normal organize pipeline via organizeAlbumFolderViaAPI.
	// Store the forced release on the Organizer so organizeAlbumFolderViaAPI uses it.
	s.forced = force

	matchReason, _, err := s.organizeAlbumFolderViaAPI(ctx, folder, cfgp, data)

	s.forced = AlbumForce{} // reset after use

	if err != nil {
		if text, ok := skipReasonText[matchReason]; ok {
			return nil, fmt.Errorf("not organized: %s", text)
		}

		return nil, fmt.Errorf("organize failed: %s: %w", matchReason, err)
	}

	return nil, nil
}

// skipReasonText explains the move_unprocessed reasons a forced organize can
// stop with.
var skipReasonText = map[string]string{
	"lower_quality": "the library already has files of equal or better quality",
	"no_match":      "the files did not match the chosen release",
}
