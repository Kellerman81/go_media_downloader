package importfeed

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// discFolderRe matches folder names that contain a disc/side/volume indicator
// anywhere in the name, e.g. "CD1", "CD 1", "Disc A", "Side B", "Vol. 2",
// "Part 3", "Chapter 2", "Book 1", "Tape 2".
var discFolderRe = regexp.MustCompile(
	`(?i)(^|[\s\-_.(\[])((cd|disc|disk|side|part|chapter|book|tape)[\s._-]?[0-9a-z]|vol(ume)?[\s._-]?\d)`,
)

func looksLikeDiscFolder(name string) bool {
	return discFolderRe.MatchString(name)
}

// discSubfolderRe / discSubfolderTailRe are the strict forms used where a
// false positive turns an artist folder into an album folder (library scan,
// rootpath). The disc token must open the name ("CD1", "Disc 2 - Bonus"), or
// close it when the rest repeats the album folder's name ("Play/Play CD2"); a
// letter disc ("Side A") needs a separator. So "Party", "Tapes", "Dark Side of
// the Moon", "Greatest Hits, Part 2" or an album folder "Moonflower (Disc 1)"
// directly below its artist do not match.
var (
	discSubfolderRe     = regexp.MustCompile(`(?i)^` + discToken + `(?:$|[\s._)\]-])`)
	discSubfolderTailRe = regexp.MustCompile(`(?i)[\s._-]*[(\[]?\s*` + discToken + `\s*[)\]]?\s*$`)
	// albumFolderTailRe matches the "(Year)" / "(ASIN)" / "(ISBN)" suffix of a
	// complete album or audiobook folder, which a disc subfolder never has.
	albumFolderTailRe = regexp.MustCompile(
		`\s*\((?:19|20)\d{2}\)\s*$|\s*\((?:B0[0-9A-Z]{8}|\d{9}[\dX])\)\s*$`,
	)
)

const discToken = `(?:(?:cd|disc|disk|part|chapter|book|tape|vol(?:ume)?)[\s._-]*\d{1,3}|(?:cd|disc|disk|side|tape)[\s._-]+[a-f])`

// IsDiscSubfolder reports whether name is a disc/part subfolder of the album
// or audiobook folder named parent (e.g. "CD1", "Disc 2", "Side A", or
// "Play CD2" inside "Play (1999)"). parent may be empty when unknown.
func IsDiscSubfolder(name, parent string) bool {
	if albumFolderTailRe.MatchString(name) {
		return false
	}

	if discSubfolderRe.MatchString(name) {
		return true
	}

	loc := discSubfolderTailRe.FindStringIndex(name)
	if loc == nil || loc[0] == 0 || parent == "" {
		return false
	}

	album := strings.TrimSpace(albumFolderTailRe.ReplaceAllString(parent, ""))

	return album != "" && strings.EqualFold(strings.TrimRight(name[:loc[0]], " -_.(["), album)
}

// discSetTokenRe finds a numbered disc token anywhere in a folder name:
// "Box disk1 - Title", "Box CD 2 (Bonus)", "Box-Disc_03".
var discSetTokenRe = regexp.MustCompile(
	`(?i)(?:^|[\s._([-])(?:cd|disc|disk)[\s._-]*(\d{1,2})(?:$|[^\d])`,
)

// IsDiscSet reports whether sibling folder names are the discs of one set:
// at least two of them are identical up to a numbered disc token and carry
// different disc numbers ("Box disk1 - Part A", "Box disk2 - Part B"). This
// catches disc folders whose token sits mid-name, which IsDiscSubfolder
// rejects on its own to keep artist folders from turning into albums.
func IsDiscSet(names []string) bool {
	byPrefix := make(map[string]map[string]struct{})

	for nameIndex := range names {
		name := names[nameIndex]
		loc := discSetTokenRe.FindStringSubmatchIndex(name)

		if loc == nil {
			continue
		}

		prefix := strings.ToLower(strings.TrimRight(name[:loc[0]], " ._-"))
		if prefix == "" {
			continue // "CD1", "Disc 2": IsDiscSubfolder already handles these
		}

		num := strings.TrimLeft(name[loc[2]:loc[3]], "0")

		if byPrefix[prefix] == nil {
			byPrefix[prefix] = make(map[string]struct{})
		}

		byPrefix[prefix][num] = struct{}{}
	}

	for _, nums := range byPrefix {
		if len(nums) >= 2 {
			return true
		}
	}

	return false
}

var (
	seriesPrefixKeywords = []string{
		"folge", "episode", "chapter", "band", "teil",
		"volume", "vol.", "book", "buch", "nr.", "no.",
	}
	seriesSuffixKeywords = []string{
		"folge", "reihe", "chapter", "episode", "band", "teil",
		"volume", "vol.", "book", "buch", "nr.", "nr ", "no.", "no ",
	}
)

// ── Shared types ─────────────────────────────────────────────────────────────

// folderMetadata holds everything that can be derived from a folder path, the
// first filename, the parent directory, and audio-file tags.  It is built once
// by parseFolderMetadata and passed as a value to sub-functions of both
// matchMusicFolder and matchAudiobookFolder.
type folderMetadata struct {
	FolderBase        string
	FolderArtist      string
	FolderAlbum       string
	Year              int
	RawArtist         string // from a raw hyphen-split when the parser found no artist
	RawAlbum          string
	FilenameArtist    string
	FilenameAlbum     string
	ParentDir         string
	ParentArtist      string
	ParentAlbum       string
	GrandparentArtist string
	IsDiscFolder      bool
	TagArtist         string
	TagAlbumArtist    string
	TagAlbum          string
	TagTitle          string // single-file folders only: the file's title is the book's title
	TagGenre          string
	TagMusicBrainzID  string // populated for music only
	TagASIN           string // populated for audiobooks only (from file tags)
	FilenameASIN      string // populated for audiobooks only (from first filename)
}

// musicQuery returns the artist and album a music folder is matched as. Tags
// take priority because they are authoritative; folder-name parsing is a
// fallback for files with no tags.
func (meta *folderMetadata) musicQuery() (artist, album string) {
	if meta.IsDiscFolder {
		artist = coalesceStr(
			meta.TagAlbumArtist,
			meta.TagArtist,
			meta.GrandparentArtist,
			meta.ParentArtist,
		)
		album = coalesceStr(meta.TagAlbum, meta.ParentAlbum, meta.FilenameAlbum)

		return artist, album
	}

	artist = coalesceStr(
		meta.TagAlbumArtist,
		meta.TagArtist,
		meta.FolderArtist,
		meta.FilenameArtist,
		meta.ParentArtist,
	)
	album = coalesceStr(meta.TagAlbum, meta.FolderAlbum, meta.FilenameAlbum, meta.ParentAlbum)

	return artist, album
}

// audiobookQuery returns the author and title an audiobook folder is matched
// as; unlike music, a single file's title tag counts as the book title.
func (meta *folderMetadata) audiobookQuery() (author, title string) {
	if meta.IsDiscFolder {
		return meta.musicQuery()
	}

	author, _ = meta.musicQuery()
	title = coalesceStr(
		meta.TagAlbum, meta.TagTitle, meta.FolderAlbum, meta.FilenameAlbum, meta.ParentAlbum,
	)

	return author, title
}

// musicSearchPair is a unique artist+album combination tried against the DB.
type musicSearchPair struct {
	artist string
	album  string
	source string
}

// preScoredC couples a music album candidate with its pre-computed album-only
// distance so the candidates can be sorted before expensive track resolution.
type preScoredC struct {
	c    *database.AlbumSearchResult
	dist float64
}

// musicValidMatch is a music candidate that passed the full track-matching pipeline.
type musicValidMatch struct {
	c             *database.AlbumSearchResult
	fullDist      float64
	matchedTracks []parser_v2.TrackInfo
}

// audiobookValidMatch is an audiobook candidate that passed the full track-matching pipeline.
type audiobookValidMatch struct {
	c             *database.AudiobookSearchResult
	fullDist      float64
	matchedTracks []parser_v2.TrackInfo
}

// ── Shared helpers ────────────────────────────────────────────────────────────

// parseFolderMetadata extracts all available metadata from the folder path, the
// first audio filename, the parent directory, and file tags.  The result is used
// by both matchMusicFolder and matchAudiobookFolder.
func parseFolderMetadata(
	folder string,
	files []string,
	data *config.MediaDataConfig,
) folderMetadata {
	var m folderMetadata

	m.FolderBase = filepath.Base(folder)
	m.FolderArtist, m.FolderAlbum, m.Year = parser_v2.ParseAudioFolder(folder)

	// Raw hyphen-split for "Artist - Album" patterns the structured parser missed.
	if idx := strings.Index(m.FolderBase, "-"); idx > 0 &&
		idx < len(m.FolderBase)-1 &&
		m.FolderArtist == "" {
		r := strings.NewReplacer("_", " ", ".", " ")

		m.RawArtist = r.Replace(strings.TrimSpace(m.FolderBase[:idx]))
		m.RawAlbum = r.Replace(strings.TrimSpace(m.FolderBase[idx+1:]))
	}

	// First filename.
	if len(files) > 0 {
		first := parser_v2.ParseAudioFilename(files[0])

		m.FilenameArtist = first.Artist
		m.FilenameAlbum = first.Album
		m.FilenameASIN = first.ASIN
	}

	// Parent directory — suppressed when it equals the configured walk path.
	m.ParentDir = filepath.Dir(folder)

	m.ParentArtist, m.ParentAlbum, _ = parser_v2.ParseAudioFolder(m.ParentDir)
	if data != nil && data.CfgPath != nil && data.CfgPath.Path != "" {
		walkBase := filepath.Base(data.CfgPath.Path)

		parentBase := filepath.Base(m.ParentDir)
		if strings.EqualFold(parentBase, walkBase) ||
			strings.EqualFold(m.ParentDir, data.CfgPath.Path) {
			m.ParentArtist = ""
			m.ParentAlbum = ""
		}
	}

	// Disc/volume folder detection (CD1, Disc 2, Vol 3, Side A, …).
	m.IsDiscFolder = looksLikeDiscFolder(m.FolderBase)

	if m.IsDiscFolder && m.ParentAlbum != "" {
		m.GrandparentArtist, _, _ = parser_v2.ParseAudioFolder(filepath.Dir(m.ParentDir))
	}

	// File tags.
	if tagData := parser_v2.ReadTagsForFirstFile(files); tagData != nil {
		m.TagArtist = tagData.Artist
		m.TagAlbumArtist = tagData.AlbumArtist
		m.TagAlbum = tagData.Album

		if len(files) == 1 {
			m.TagTitle = tagData.Title
		}

		m.TagGenre = tagData.Genre
		m.TagMusicBrainzID = tagData.MusicBrainzID
		m.TagASIN = tagData.ASIN
	}

	return m
}

// stripLeadingEpisodeNumber removes a leading run of digits + separator from
// title, e.g. "001 - Der Super-Papagei" → "Der Super-Papagei".
// Returns "" when no leading number is found.
func stripLeadingEpisodeNumber(title string) string {
	for byteOffset, c := range title {
		if c >= '0' && c <= '9' {
			continue
		}

		if byteOffset > 0 {
			rest := strings.TrimLeft(title[byteOffset:], " .-_")
			if rest != "" && len(rest) < len(title) {
				return rest
			}
		}

		break
	}

	return ""
}

// stripSeriesPrefix removes a known series keyword + number + separator from the
// start of title, e.g. "Folge 09: Das leere Grab" → "Das leere Grab".
// Returns "" when no match is found.  Audiobook-specific.
func stripSeriesPrefix(title string) string {
	for seriesPrefixKeywordIndex := range seriesPrefixKeywords {
		if !logger.HasPrefixI(title, seriesPrefixKeywords[seriesPrefixKeywordIndex]) {
			continue
		}

		rest := title[len(seriesPrefixKeywords[seriesPrefixKeywordIndex]):]

		i := 0
		for i < len(rest) && (rest[i] == ' ' || (rest[i] >= '0' && rest[i] <= '9')) {
			i++
		}

		if !(i > 0 && i < len(rest)) {
			continue
		}

		if trimmed := strings.TrimLeft(rest[i:], ":.- "); trimmed != "" {
			return trimmed
		}
	}

	return ""
}

// stripSeriesSuffix removes a trailing parenthetical that contains a series
// keyword or a digit, e.g. "Der Fall Jane Eyre (Thursday Next 1)" → "Der Fall Jane Eyre".
// Returns "" when no match is found.  Audiobook-specific.
func stripSeriesSuffix(title string) string {
	idx := strings.LastIndex(title, "(")
	if idx <= 0 {
		return ""
	}

	suffix := title[idx:]
	for seriesSuffixKeywordIndex := range seriesSuffixKeywords {
		if logger.ContainsI(suffix, seriesSuffixKeywords[seriesSuffixKeywordIndex]) {
			return strings.TrimSpace(title[:idx])
		}
	}

	for _, c := range suffix {
		if c >= '0' && c <= '9' {
			return strings.TrimSpace(title[:idx])
		}
	}

	return ""
}

// applyTrackDBOverrides copies track-number, disc-number, title, and expected
// runtime from dbTracks[i] into result[i] for every matched entry, and computes
// TrackDist.  isAudiobook controls which matching rules trackDistance applies.
func applyTrackDBOverrides(
	result []parser_v2.TrackInfo,
	matched []bool,
	dbTracks []database.DbtrackWithArtist,
	isVA, isAudiobook bool,
	data *config.MediaDataConfig,
) []parser_v2.TrackInfo {
	out := make([]parser_v2.TrackInfo, 0, len(result))
	for resultIndex, tr := range result {
		if !matched[resultIndex] {
			continue
		}

		if dbTracks[resultIndex].TrackNumber > 0 {
			tr.TrackNumber = int(dbTracks[resultIndex].TrackNumber)
		}

		if dbTracks[resultIndex].DiscNumber > 0 {
			tr.DiscNumber = int(dbTracks[resultIndex].DiscNumber)
		}

		if dbTracks[resultIndex].Title != "" {
			tr.Title = dbTracks[resultIndex].Title
		}

		if dbTracks[resultIndex].RuntimeMs > 0 {
			tr.ExpectedRuntimeMS = dbTracks[resultIndex].RuntimeMs
		}

		tr.TrackDist = trackDistance(
			&result[resultIndex],
			&dbTracks[resultIndex],
			isVA,
			isAudiobook,
			data,
		)
		out = append(out, tr)
	}

	return out
}

// releaseArtistName returns the best artist name and MBID to use when linking a
// synthetic dbalbum. It prefers the name from the API response (more reliable
// than folder/tag parsing which can mis-identify years as artist names) and
// falls back to the locally-parsed artist only when the API provides nothing.
func releaseArtistName(
	apiArtists []apiexternal_v2.ArtistRef,
	localArtist *string,
) (name, mbid string) {
	for apiArtistIndex := range apiArtists {
		if apiArtists[apiArtistIndex].Name != "" {
			return apiArtists[apiArtistIndex].Name, apiArtists[apiArtistIndex].ID
		}
	}

	if localArtist != nil {
		return *localArtist, ""
	}

	return "", ""
}

// releaseTitleName returns the best album title to use when inserting a
// synthetic dbalbum. It prefers the title from the API response (which is
// clean and correctly formatted) over the locally-parsed folder title (which
// may include the artist name as a prefix, e.g. "Stef Bos - In Een Ander Licht").
func releaseTitleName(apiTitle string, localTitle *string) string {
	if apiTitle != "" {
		return apiTitle
	}

	if localTitle != nil {
		return *localTitle
	}

	return ""
}

// insertSyntheticTracks inserts a slice of tracks into dbtracks for a newly
// created synthetic dbalbum. It detects (disc, track_number) collisions caused
// by providers that number tracks per-disc (1-5, 1-5 for a 2-disc album) but
// return no disc indicator, and auto-increments the disc number on collision so
// every row gets a unique (disc, track_number) pair.
func insertSyntheticTracks(dbalbumID *uint, tracks []apiexternal_v2.Track) {
	seen := make(map[uint32]bool, len(tracks))

	var (
		tn, dn    int
		key       uint32
		runtimeMs int64
	)

	for trackIndex := range tracks {
		runtimeMs = tracks[trackIndex].Duration.Milliseconds()

		tn = tracks[trackIndex].TrackNumber
		if tn == 0 {
			tn = tracks[trackIndex].Position
		}

		if tn == 0 {
			tn = trackIndex + 1
		}

		dn = tracks[trackIndex].DiscNumber
		if dn == 0 {
			dn = 1
		}

		// Resolve collision: if (dn, tn) already used, increment disc until free.
		key = uint32(dn)*10000 + uint32(tn) // safe: value within target type range
		for seen[key] {
			dn++

			key = uint32(
				dn,
			)*10000 + uint32(
				tn,
			)
		}

		seen[key] = true
		_, _ = database.ExecNid(
			`INSERT INTO dbtracks (dbalbum_id, title, track_number, disc_number, runtime_ms, acoustid)
			 VALUES (?, ?, ?, ?, ?, '')`,
			dbalbumID,
			&tracks[trackIndex].Title,
			&tn,
			&dn,
			&runtimeMs,
		)
	}
}

// insertSequentialTracks inserts tracks using their slice index as the track
// number on disc 1. Used for providers (Last.fm) that sometimes number tracks
// per-disc without returning disc info.
func insertSequentialTracks(dbalbumID *uint, tracks []apiexternal_v2.Track) {
	var (
		runtimeMs int64
		trackNum  int
	)

	for trackIndex := range tracks {
		runtimeMs = tracks[trackIndex].Duration.Milliseconds()
		trackNum = trackIndex + 1

		_, _ = database.ExecNid(
			`INSERT INTO dbtracks (dbalbum_id, title, track_number, disc_number, runtime_ms, acoustid)
			 VALUES (?, ?, ?, 1, ?, '')`,
			dbalbumID,
			&tracks[trackIndex].Title,
			&trackNum,
			&runtimeMs,
		)
	}
}

// fallbackRuntimeWithinTolerance returns true when the provider's total runtime
// is within the per-track tolerance of the local files' total runtime, or when
// the provider returned no durations at all (providerTotalMs <= 0). Shared by
// all music fallback providers; logs the mismatch under the provider label.
func fallbackRuntimeWithinTolerance(
	providerTotalMs, localTotalMs int64,
	fileCount int,
	data *config.MediaDataConfig,
	folder, provider string,
) bool {
	if providerTotalMs <= 0 {
		return true
	}

	toleranceSec := 10
	if data != nil && data.PerTrackToleranceSecondsMax > 0 {
		toleranceSec = data.PerTrackToleranceSecondsMax
	} else if data != nil && data.PerTrackToleranceSeconds > 0 {
		toleranceSec = data.PerTrackToleranceSeconds
	}

	toleranceMs := int64(toleranceSec) * int64(fileCount) * 1000

	diff := providerTotalMs - localTotalMs
	if diff < 0 {
		diff = -diff
	}

	if diff > toleranceMs {
		logger.Logtype("debug", 1).
			Str("folder", folder).
			Str("provider", provider).
			Int64("providerTotalMs", providerTotalMs).
			Int64("localTotalMs", localTotalMs).
			Int64("toleranceMs", toleranceMs).
			Msg("Music fallback: runtime mismatch")

		return false
	}

	return true
}

// syntheticAlbumsKey carries the *syntheticAlbums of one folder match.
type syntheticAlbumsKey struct{}

// syntheticAlbums collects the synthetic dbalbums rows inserted while one
// folder is matched. The fallback providers each insert their candidate
// before scoring picks one, so the others must be removed again afterwards -
// otherwise every match leaves orphan albums that belong to no list.
type syntheticAlbums struct {
	mu  sync.Mutex
	ids []uint
}

// withSyntheticAlbums returns ctx with a fresh collector.
func withSyntheticAlbums(ctx context.Context) (context.Context, *syntheticAlbums) {
	s := &syntheticAlbums{}
	return context.WithValue(ctx, syntheticAlbumsKey{}, s), s
}

// noteSyntheticAlbum records a synthetic album inserted under ctx; without a
// collector (imports outside a folder match) it does nothing.
func noteSyntheticAlbum(ctx context.Context, id uint) {
	s, ok := ctx.Value(syntheticAlbumsKey{}).(*syntheticAlbums)
	if !ok || id == 0 {
		return
	}

	s.mu.Lock()

	s.ids = append(s.ids, id)
	s.mu.Unlock()
}

// dropExcept deletes the collected albums other than keep. A row that gained
// a list entry, files or history in the meantime is left alone.
func (s *syntheticAlbums) dropExcept(keep uint) {
	s.mu.Lock()

	ids := s.ids

	s.ids = nil
	s.mu.Unlock()

	for idIndex := range ids {
		if ids[idIndex] == keep || database.Getdatarow[uint](false,
			`SELECT EXISTS (SELECT 1 FROM albums WHERE dbalbum_id = ?1)
			     OR EXISTS (SELECT 1 FROM album_files WHERE dbalbum_id = ?1)
			     OR EXISTS (SELECT 1 FROM album_histories WHERE dbalbum_id = ?1)`,
			&ids[idIndex],
		) > 0 {
			continue
		}

		// MySQL enforces no foreign keys, so the children go explicitly.
		database.ExecN("DELETE FROM dbtracks WHERE dbalbum_id = ?", &ids[idIndex])
		database.ExecN("DELETE FROM dbalbum_artists WHERE dbalbum_id = ?", &ids[idIndex])
		database.ExecN("DELETE FROM dbalbum_titles WHERE dbalbum_id = ?", &ids[idIndex])
		database.ExecN("DELETE FROM dbalbums WHERE id = ?", &ids[idIndex])

		logger.Logtype("debug", 1).
			Uint("dbalbumID", ids[idIndex]).
			Msg("Music fallback: removed synthetic album that lost the match")
	}
}

// syntheticAlbum describes a provider release to insert as a synthetic
// dbalbums row (one without a MusicBrainz release ID). Unused identifier
// fields stay empty/zero and are stored as such.
type syntheticAlbum struct {
	title            string
	mbReleaseGroupID string
	mbReleaseID      string
	discogsReleaseID string
	discogsMasterID  string
	upc              string
	year             int
	format           string
	label            string
	country          string
	totalRuntimeMs   int64
	coverURL         string
	deezerID         string
	theaudiodbID     string
	itunesID         string
}

// insertSyntheticAlbum inserts a synthetic dbalbums row, links the best artist
// (API-provided name preferred over the locally parsed one), and inserts the
// provider's tracks. sequentialTrackNumbers selects index-based numbering
// (insertSequentialTracks) over the collision-resolving insertSyntheticTracks.
// Returns the new dbalbum ID, or 0 on failure (already logged).
func insertSyntheticAlbum(
	ctx context.Context,
	sa *syntheticAlbum,
	apiArtists []apiexternal_v2.ArtistRef,
	localArtist *string,
	tracks []apiexternal_v2.Track,
	sequentialTrackNumbers bool,
	fileCount *int,
	folder, provider string,
) uint {
	slug := logger.StringToSlugCached(sa.title)

	result, insertErr := database.ExecNid(
		`INSERT INTO dbalbums (title, musicbrainz_release_group_id, musicbrainz_release_id,
		  discogs_release_id, discogs_master_id, upc, slug, year, release_type, format,
		  label, country, total_tracks, total_runtime_ms, genres, cover_url, deezer_id,
		  theaudiodb_id, itunes_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, '', ?, ?, ?, ?)`,
		&sa.title,
		&sa.mbReleaseGroupID,
		&sa.mbReleaseID,
		&sa.discogsReleaseID,
		&sa.discogsMasterID,
		&sa.upc,
		&slug,
		&sa.year,
		&sa.format,
		&sa.label,
		&sa.country,
		fileCount,
		&sa.totalRuntimeMs,
		&sa.coverURL,
		&sa.deezerID,
		&sa.theaudiodbID,
		&sa.itunesID,
	)
	if insertErr != nil {
		logger.Logtype("debug", 1).
			Str("folder", folder).
			Str("provider", provider).
			Err(insertErr).
			Msg("Music fallback: failed to insert synthetic dbalbum")

		return 0
	}

	albumID := logger.Int64ToUint(result)
	noteSyntheticAlbum(ctx, albumID)

	artistName, artistMBID := releaseArtistName(apiArtists, localArtist)
	if artistID := addOrGetArtist(&artistName, &artistMBID); artistID > 0 {
		position := 0

		_, _ = database.ExecNid(
			`INSERT INTO dbalbum_artists (dbalbum_id, dbartist_id, position) VALUES (?, ?, ?)`,
			&albumID,
			&artistID,
			&position,
		)
	}

	if sequentialTrackNumbers {
		insertSequentialTracks(&albumID, tracks)
	} else {
		insertSyntheticTracks(&albumID, tracks)
	}

	logger.Logtype("info", 1).
		Str("folder", folder).
		Str("provider", provider).
		Str("artist", artistName).
		Str("album", sa.title).
		Uint("dbalbumID", albumID).
		Msg("Music fallback: inserted synthetic album into database")

	return albumID
}

// countUnmatched returns the number of unmatched DB entries and unused local
// tracks from the boolean slices produced by matchTracksByDistance.
func countUnmatched(matched, used []bool) (unmatchedDB, unusedLocal int) {
	for matchedIndex := range matched {
		if !matched[matchedIndex] {
			unmatchedDB++
		}
	}

	for usedIndex := range used {
		if !used[usedIndex] {
			unusedLocal++
		}
	}

	return
}

// trackCountAllowed reports whether a release that leaves unmatchedDB of its
// tracks without a local file and unusedLocal local files without a track is
// acceptable: missing tracks need allow_missing_tracks, extra files
// allow_extra_tracks.
func trackCountAllowed(data *config.MediaDataConfig, unmatchedDB, unusedLocal int) bool {
	if unmatchedDB > 0 && (data == nil || !data.AllowMissingTracks) {
		return false
	}

	return unusedLocal == 0 || (data != nil && data.AllowExtraTracks)
}

// countMismatchTotalMatch reports whether allow_count_mismatch_if_total_match
// accepts a release despite missing or extra tracks: its tags match on their
// own (metaDist, the distance without track-count penalties, within
// medium_rec_thresh) and the local total runtime localMs matches its total
// expectedMs (see runtimeDiffWithinTolerance, per track of the release).
func countMismatchTotalMatch(
	data *config.MediaDataConfig,
	metaDist float64,
	localMs, expectedMs int64,
	releaseTracks int,
) bool {
	if data == nil || !data.AllowCountMismatchIfTotalMatch || localMs <= 0 {
		return false
	}

	if _, medium := recThresholds(data); metaDist > medium {
		return false
	}

	return runtimeDiffWithinTolerance(localMs, expectedMs, releaseTracks, data)
}

// withCountMismatchAllowed returns a copy of data with allow_missing_tracks
// and allow_extra_tracks on, for one release countMismatchTotalMatch accepted.
func withCountMismatchAllowed(data *config.MediaDataConfig) *config.MediaDataConfig {
	relaxed := *data

	relaxed.AllowMissingTracks = true
	relaxed.AllowExtraTracks = true

	return &relaxed
}

// dbTracksTotalMs is the summed runtime of a release's tracks.
func dbTracksTotalMs(dbTracks []database.DbtrackWithArtist) int64 {
	var total int64

	for dbTrackIndex := range dbTracks {
		total += dbTracks[dbTrackIndex].RuntimeMs
	}

	return total
}

// tracksTotalMs is the summed runtime of local files.
func tracksTotalMs(tracks []parser_v2.TrackInfo) int64 {
	var total int64

	for trackIndex := range tracks {
		total += tracks[trackIndex].RuntimeMS
	}

	return total
}

// runtimeDiffWithinTolerance returns true when |localMs - expectedMs| is within
// the configured tolerance (per-track or max-total).
func runtimeDiffWithinTolerance(
	localMs, expectedMs int64,
	fileCount int,
	data *config.MediaDataConfig,
) bool {
	if data == nil || expectedMs <= 0 {
		return false
	}

	perTrackMs := int64(3000)
	if data.PerTrackToleranceSeconds > 0 {
		perTrackMs = int64(data.PerTrackToleranceSeconds) * 1000
	}

	toleranceMs := int64(fileCount) * perTrackMs
	if data.MaxTotalDifferenceSeconds > 0 {
		toleranceMs = int64(data.MaxTotalDifferenceSeconds) * 1000
	}

	diff := localMs - expectedMs
	if diff < 0 {
		diff = -diff
	}

	return diff <= toleranceMs
}

// ── Music search-pair builder ─────────────────────────────────────────────────

// buildMusicSearchPairs returns all unique artist+album combinations to try
// against the database, derived from the parsed folder metadata.
func buildMusicSearchPairs(meta folderMetadata) []musicSearchPair {
	pairs := make([]musicSearchPair, 0, 32)
	seen := make(map[string]bool, 32)

	// Single pooled buffer reused across all add() calls — 1 alloc per key (buf.String())
	// instead of 3 (ToLower×2 + concatenation).
	keybuf := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(keybuf)

	add := func(artist, album, source string) {
		if artist == "" || album == "" {
			return
		}

		keybuf.Reset()

		for artistIndex := range len(artist) {
			c := artist[artistIndex]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}

			keybuf.WriteByte(c)
		}

		keybuf.WriteByte('|')

		for albumIndex := range len(album) {
			c := album[albumIndex]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}

			keybuf.WriteByte(c)
		}

		key := keybuf.String()

		if seen[key] {
			return
		}

		seen[key] = true

		pairs = append(pairs, musicSearchPair{artist, album, source})
	}

	add(meta.FolderArtist, meta.FolderAlbum, "folder")
	add(meta.FolderArtist, meta.FilenameAlbum, "folder+filename")
	add(meta.FilenameArtist, meta.FilenameAlbum, "filename")
	add(meta.FilenameArtist, meta.FolderAlbum, "filename+folder")
	add(meta.RawArtist, meta.RawAlbum, "raw-folder")
	add(meta.RawAlbum, meta.RawArtist, "raw-folder-swapped")
	add(meta.ParentArtist, meta.FolderAlbum, "parent+folder")
	add(meta.ParentArtist, meta.FilenameAlbum, "parent+filename")
	add(meta.ParentArtist, meta.TagAlbum, "parent+tag")
	add(meta.ParentArtist, meta.ParentAlbum, "parent")

	if meta.IsDiscFolder {
		add(meta.GrandparentArtist, meta.ParentAlbum, "grandparent+parent")
	}

	add(meta.FolderArtist, meta.ParentAlbum, "folder+parent")
	add(meta.FilenameArtist, meta.ParentAlbum, "filename+parent")
	add(meta.TagAlbumArtist, meta.TagAlbum, "tag-albumartist")
	add(meta.TagArtist, meta.TagAlbum, "tag-artist")
	add(meta.TagAlbumArtist, meta.FolderAlbum, "tag-albumartist+folder")
	add(meta.TagAlbumArtist, meta.FilenameAlbum, "tag-albumartist+filename")
	add(meta.TagAlbumArtist, meta.ParentAlbum, "tag-albumartist+parent")
	add(meta.TagArtist, meta.FolderAlbum, "tag-artist+folder")
	add(meta.TagArtist, meta.FilenameAlbum, "tag-artist+filename")
	add(meta.TagArtist, meta.ParentAlbum, "tag-artist+parent")

	// Expand common VA abbreviations.
	if strings.EqualFold(meta.FolderArtist, "VA") ||
		strings.EqualFold(meta.FolderArtist, "V.A.") {
		add(VariousArtistsName, meta.FolderAlbum, "va-expanded+folder")
		add(VariousArtistsName, meta.FilenameAlbum, "va-expanded+filename")
		add(VariousArtistsName, meta.TagAlbum, "va-expanded+tag")
		add(VariousArtistsName, meta.ParentAlbum, "va-expanded+parent")
	}

	// Compound artist variants — when the artist is "A & B", also try "B" alone.
	// This handles cases such as "Frank Zappa & The Mothers Of Invention" where
	// the DB may store the album under "The Mothers of Invention" (Discogs/MB credit).
	compounds := []string{
		meta.TagArtist, meta.TagAlbumArtist, meta.FolderArtist, meta.FilenameArtist,
	}
	for compoundIndex := range compounds {
		compound := compounds[compoundIndex]
		idx := strings.Index(compound, " & ")

		if idx <= 0 {
			continue
		}

		alt := strings.TrimSpace(compound[idx+3:])
		albums := []string{meta.FolderAlbum, meta.TagAlbum, meta.FilenameAlbum}

		for albumIndex2 := range albums {
			album := albums[albumIndex2]
			add(alt, album, "compound-alt")
		}
	}

	// Stripped episode-number variants.
	titles := []string{
		meta.FolderAlbum, meta.FilenameAlbum, meta.TagAlbum, meta.ParentAlbum,
	}
	for titleIndex := range titles {
		title := titles[titleIndex]
		stripped := stripLeadingEpisodeNumber(title)

		if stripped == "" {
			continue
		}

		add(meta.FolderArtist, stripped, "stripped-ep+folder")
		add(meta.FilenameArtist, stripped, "stripped-ep+filename")
		add(meta.TagAlbumArtist, stripped, "stripped-ep+tag")
		add(meta.TagArtist, stripped, "stripped-ep+tag-artist")
		add(meta.ParentArtist, stripped, "stripped-ep+parent")

		idx := strings.Index(stripped, " - ")
		if idx <= 0 {
			continue
		}

		potArtist := strings.TrimSpace(stripped[:idx])
		potAlbum := strings.TrimSpace(stripped[idx+3:])
		add(potArtist, potAlbum, "stripped-ep-reparsed")
		add(meta.TagArtist, potAlbum, "tag-artist+stripped-ep-reparsed")
		add(meta.TagAlbumArtist, potAlbum, "tag-albumartist+stripped-ep-reparsed")
	}

	return pairs
}

// ── Audiobook search-pair builder ─────────────────────────────────────────────

// buildAudiobookSearchPairs returns all unique author+title combinations to try
// against the database, derived from the parsed folder metadata.
// In addition to the base combinations used by music, it also generates
// series-prefix and series-suffix stripped variants.
func buildAudiobookSearchPairs(meta folderMetadata) []searchPair {
	pairs := make([]searchPair, 0, 48)
	seen := make(map[string]bool, 48)

	keybuf2 := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(keybuf2)

	add := func(author, title, source string) {
		if author == "" || title == "" {
			return
		}

		keybuf2.Reset()

		for authorIndex := range len(author) {
			c := author[authorIndex]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}

			keybuf2.WriteByte(c)
		}

		keybuf2.WriteByte('|')

		for titleIndex := range len(title) {
			c := title[titleIndex]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}

			keybuf2.WriteByte(c)
		}

		key := keybuf2.String()

		if seen[key] {
			return
		}

		seen[key] = true

		pairs = append(pairs, searchPair{author: author, title: title, source: source})
	}

	add(meta.FolderArtist, meta.FolderAlbum, "folder")
	add(meta.FolderArtist, meta.FilenameAlbum, "folder+filename")
	add(meta.FilenameArtist, meta.FilenameAlbum, "filename")
	add(meta.FilenameArtist, meta.FolderAlbum, "filename+folder")
	add(meta.RawArtist, meta.RawAlbum, "raw-folder")
	add(meta.RawAlbum, meta.RawArtist, "raw-folder-swapped")
	add(meta.ParentArtist, meta.FolderAlbum, "parent+folder")
	add(meta.ParentArtist, meta.FilenameAlbum, "parent+filename")
	add(meta.ParentArtist, meta.TagAlbum, "parent+tag")
	add(meta.ParentArtist, meta.ParentAlbum, "parent")

	if meta.IsDiscFolder {
		add(meta.GrandparentArtist, meta.ParentAlbum, "grandparent+parent")
	}

	add(meta.FolderArtist, meta.ParentAlbum, "folder+parent")
	add(meta.FilenameArtist, meta.ParentAlbum, "filename+parent")
	add(meta.TagAlbumArtist, meta.TagAlbum, "tag-albumartist")
	add(meta.TagArtist, meta.TagAlbum, "tag-artist")
	add(meta.TagAlbumArtist, meta.FolderAlbum, "tag-albumartist+folder")
	add(meta.TagAlbumArtist, meta.FilenameAlbum, "tag-albumartist+filename")
	add(meta.TagAlbumArtist, meta.ParentAlbum, "tag-albumartist+parent")
	add(meta.TagArtist, meta.FolderAlbum, "tag-artist+folder")
	add(meta.TagArtist, meta.FilenameAlbum, "tag-artist+filename")
	add(meta.TagArtist, meta.ParentAlbum, "tag-artist+parent")
	add(meta.TagAlbumArtist, meta.TagTitle, "tag-albumartist+title")
	add(meta.TagArtist, meta.TagTitle, "tag-artist+title")
	add(meta.FolderArtist, meta.TagTitle, "folder+tag-title")

	// Co-author variants — "A & B" (or "A and B") may be stored under either
	// author alone, like the music path's compound-artist variants.
	compounds := []string{
		meta.TagArtist, meta.TagAlbumArtist, meta.FolderArtist, meta.FilenameArtist,
	}
	for compoundIndex := range compounds {
		compound := compounds[compoundIndex]
		seps := []string{" & ", " and ", " und "}

		for sepIndex := range seps {
			sep := seps[sepIndex]
			idx := strings.Index(strings.ToLower(compound), sep)

			if idx <= 0 {
				continue
			}

			first := strings.TrimSpace(compound[:idx])
			second := strings.TrimSpace(compound[idx+len(sep):])

			titles := []string{meta.FolderAlbum, meta.TagAlbum, meta.FilenameAlbum}
			for titleIndex2 := range titles {
				title := titles[titleIndex2]
				add(first, title, "coauthor-first")
				add(second, title, "coauthor-second")
			}

			break
		}
	}

	// Episode-number prefix variants.
	items := []string{
		meta.FolderAlbum, meta.FilenameAlbum, meta.TagAlbum, meta.TagTitle, meta.ParentAlbum,
	}
	for itemIndex := range items {
		title := items[itemIndex]
		stripped := stripLeadingEpisodeNumber(title)

		if stripped == "" {
			continue
		}

		add(meta.FolderArtist, stripped, "stripped-ep+folder")
		add(meta.FilenameArtist, stripped, "stripped-ep+filename")
		add(meta.TagAlbumArtist, stripped, "stripped-ep+tag")
		add(meta.TagArtist, stripped, "stripped-ep+tag-artist")
		add(meta.ParentArtist, stripped, "stripped-ep+parent")

		idx := strings.Index(stripped, " - ")
		if idx <= 0 {
			continue
		}

		potAuthor := strings.TrimSpace(stripped[:idx])
		potTitle := strings.TrimSpace(stripped[idx+3:])
		add(potAuthor, potTitle, "stripped-ep-reparsed")
		add(meta.TagArtist, potTitle, "tag-artist+stripped-ep-reparsed")
		add(meta.TagAlbumArtist, potTitle, "tag-albumartist+stripped-ep-reparsed")
	}

	// Series-keyword prefix and suffix variants (audiobook-specific).
	values := []string{
		meta.FolderAlbum, meta.FilenameAlbum, meta.TagAlbum, meta.TagTitle, meta.ParentAlbum,
	}
	for valueIndex := range values {
		title := values[valueIndex]
		if stripped := stripSeriesPrefix(title); stripped != "" {
			add(meta.FolderArtist, stripped, "stripped-prefix+folder")
			add(meta.FilenameArtist, stripped, "stripped-prefix+filename")
			add(meta.TagAlbumArtist, stripped, "stripped-prefix+tag")
			add(meta.TagArtist, stripped, "stripped-prefix+tag-artist")
			add(meta.ParentArtist, stripped, "stripped-prefix+parent")
		}

		stripped := stripSeriesSuffix(title)
		if stripped == "" {
			continue
		}

		add(meta.FolderArtist, stripped, "stripped-series+folder")
		add(meta.FilenameArtist, stripped, "stripped-series+filename")
		add(meta.TagAlbumArtist, stripped, "stripped-series+tag")
		add(meta.TagArtist, stripped, "stripped-series+tag-artist")
		add(meta.ParentArtist, stripped, "stripped-series+parent")
	}

	return pairs
}

// ── Music candidate matching ──────────────────────────────────────────────────

// relaxedAlbumThresh is the wider album-distance cap used in the second
// candidate pass when the strict pass found no valid matches.
const relaxedAlbumThresh = 0.6

// runMusicCandidateMatchingLoop runs a single pass over preScored candidates
// within (skipBelow, maxDist].  Candidates with dist ≤ skipBelow are skipped
// (already handled by a prior pass); candidates with dist > maxDist stop the
// loop (list is sorted ascending).
//
// withTierTwo enables the ExceedToleranceIfTotalMatch total-runtime fallback
// when per-track matching fails (only for the strict first pass).
func runMusicCandidateMatchingLoop(
	ctx context.Context,
	preScored []preScoredC,
	albumTracks []parser_v2.TrackInfo,
	localTotalMs int64,
	isVA bool,
	albumTitle, artist, musicBrainzID string,
	year, fileCount int,
	data *config.MediaDataConfig,
	skipBelow, maxDist float64,
	withTierTwo bool,
) []musicValidMatch {
	var validMatches []musicValidMatch

	for preScoredIndex := range preScored {
		if preScored[preScoredIndex].dist <= skipBelow {
			continue
		}

		// The list is sorted by dist, but with allow_count_mismatch_if_total_match
		// a release over maxDist only for its track count may still qualify.
		metaDist := -1.0
		if preScored[preScoredIndex].dist > maxDist {
			if data == nil || !data.AllowCountMismatchIfTotalMatch {
				break
			}

			metaDist = albumMetaDistance(
				preScored[preScoredIndex].c,
				artist,
				albumTitle,
				musicBrainzID,
				year,
				data,
			)
			if metaDist > maxDist {
				continue
			}
		}

		dbTracks := resolveTracksForMatching(
			ctx,
			&preScored[preScoredIndex].c.ID,
			preScored[preScoredIndex].c.MusicBrainzReleaseID,
			preScored[preScoredIndex].c.Title,
			preScored[preScoredIndex].c.Artist,
		)
		if len(dbTracks) == 0 {
			continue
		}

		result, matched, used := matchTracksByDistance(albumTracks, dbTracks, isVA, false, data)
		unmatchedDB, unusedLocal := countUnmatched(matched, used)

		candData := data
		if !trackCountAllowed(data, unmatchedDB, unusedLocal) {
			if metaDist < 0 {
				metaDist = albumMetaDistance(
					preScored[preScoredIndex].c,
					artist,
					albumTitle,
					musicBrainzID,
					year,
					data,
				)
			}

			switch {
			case countMismatchTotalMatch(data, metaDist, localTotalMs, dbTracksTotalMs(dbTracks), len(dbTracks)):
				candData = withCountMismatchAllowed(data)
			case preScored[preScoredIndex].dist <= maxDist && withTierTwo &&
				tierTwoRuntimeAccepted(preScored[preScoredIndex].c, dbTracks, localTotalMs, fileCount, data):
			default:
				continue
			}
		} else if preScored[preScoredIndex].dist > maxDist {
			// Only the track count put it over maxDist, and it was not verified.
			continue
		}

		matchedTracks := applyTrackDBOverrides(result, matched, dbTracks, isVA, false, candData)
		fullDist := albumDistanceWithTracks(
			preScored[preScoredIndex].c, artist, albumTitle, musicBrainzID, year,
			albumTracks, dbTracks, isVA, candData,
		)

		validMatches = append(
			validMatches,
			musicValidMatch{preScored[preScoredIndex].c, fullDist, matchedTracks},
		)
	}

	return validMatches
}

// tierTwoRuntimeAccepted returns true when ExceedToleranceIfTotalMatch is set
// and the total album runtime difference is within tolerance.
func tierTwoRuntimeAccepted(
	c *database.AlbumSearchResult,
	dbTracks []database.DbtrackWithArtist,
	localTotalMs int64,
	fileCount int,
	data *config.MediaDataConfig,
) bool {
	if data == nil || !data.ExceedToleranceIfTotalMatch {
		return false
	}

	expectedMs := int64(c.TotalRuntime)
	if expectedMs == 0 {
		for dbTrackIndex := range dbTracks {
			expectedMs += dbTracks[dbTrackIndex].RuntimeMs
		}
	}

	return runtimeDiffWithinTolerance(localTotalMs, expectedMs, fileCount, data)
}

// runMusicCandidatePasses runs the two-pass candidate matching strategy:
//
//   - Pass 1 (strict):  albumDist ≤ mediumRecThresh with tier-2 fallback.
//   - Pass 2 (relaxed): only when pass 1 yields nothing; wider dist cap (0.6).
//
// Returns valid matches sorted by fullDist ascending.
func runMusicCandidatePasses(
	ctx context.Context,
	preScored []preScoredC,
	albumTracks []parser_v2.TrackInfo,
	localTotalMs int64,
	isVA bool,
	albumTitle, artist, musicBrainzID string,
	year, fileCount int,
	data *config.MediaDataConfig,
) []musicValidMatch {
	_, mediumThresh := recThresholds(data)

	validMatches := runMusicCandidateMatchingLoop(
		ctx, preScored, albumTracks, localTotalMs, isVA,
		albumTitle, artist, musicBrainzID, year, fileCount, data,
		-1, mediumThresh, true,
	)
	if len(validMatches) > 0 {
		slices.SortStableFunc(validMatches, func(a, b musicValidMatch) int {
			return cmp.Compare(a.fullDist, b.fullDist)
		})

		return validMatches
	}

	validMatches = runMusicCandidateMatchingLoop(
		ctx, preScored, albumTracks, localTotalMs, isVA,
		albumTitle, artist, musicBrainzID, year, fileCount, data,
		mediumThresh, relaxedAlbumThresh, false,
	)
	slices.SortStableFunc(validMatches, func(a, b musicValidMatch) int {
		return cmp.Compare(a.fullDist, b.fullDist)
	})

	return validMatches
}

// ── Audiobook candidate matching ──────────────────────────────────────────────

// runAudiobookCandidatePass runs the candidate matching loop for audiobooks.
// Candidates with albumDist > mediumRecThresh are skipped.
// Returns valid matches sorted by fullDist ascending.
func runAudiobookCandidatePass(
	ctx context.Context,
	bestCandidates []*database.AudiobookSearchResult,
	albumTracks []parser_v2.TrackInfo,
	isVA bool,
	albumTitle, artist string,
	fileCount int,
	asinID uint,
	data *config.MediaDataConfig,
	cfgp *config.MediaTypeConfig,
) []audiobookValidMatch {
	_, mediumThresh := recThresholds(data)

	var validMatches []audiobookValidMatch

	for bestCandidateIndex := range bestCandidates {
		// The book the folder's ASIN names is compared by its own title: a
		// German folder title must not sink "The Hobbit" found by its ASIN.
		// Author, chapters and runtime still decide.
		albumTitle := albumTitle
		if asinID != 0 && bestCandidates[bestCandidateIndex].ID == asinID {
			albumTitle = bestCandidates[bestCandidateIndex].Title
		}

		// A chapter count other than the file count is no reason to skip when
		// the files may be cut differently; repackedAudiobookTracks decides.
		if audiobookMatchDistance(
			bestCandidates[bestCandidateIndex],
			albumTitle,
			artist,
			fileCount,
		) > mediumThresh &&
			(fileCount < 2 || bestCandidates[bestCandidateIndex].ChapterCount == fileCount ||
				audiobookMetaDistance(bestCandidates[bestCandidateIndex], albumTitle, artist) > mediumThresh) {
			continue
		}

		dbTracks := resolveChaptersForMatching(
			ctx,
			&bestCandidates[bestCandidateIndex].ID,
			bestCandidates[bestCandidateIndex].ASIN,
			cfgp.AudibleRegion,
		)
		if len(dbTracks) == 0 {
			continue
		}

		if len(albumTracks) == 1 && len(dbTracks) > 1 {
			if tr, ok := singleFileAudiobookTrack(
				bestCandidates[bestCandidateIndex],
				&albumTracks[0],
				dbTracks,
				data,
			); ok {
				validMatches = append(validMatches, audiobookValidMatch{
					bestCandidates[bestCandidateIndex],
					audiobookDistanceWithTracks(
						bestCandidates[bestCandidateIndex],
						albumTitle,
						artist,
						albumTracks,
						dbTracks,
						data,
					),
					[]parser_v2.TrackInfo{tr},
				})
			}

			continue
		}

		if tr, ok := repackedAudiobookTracks(
			bestCandidates[bestCandidateIndex],
			albumTracks,
			dbTracks,
			data,
		); ok {
			validMatches = append(validMatches, audiobookValidMatch{
				bestCandidates[bestCandidateIndex],
				audiobookDistanceWithTracks(
					bestCandidates[bestCandidateIndex],
					albumTitle,
					artist,
					albumTracks,
					dbTracks,
					data,
				),
				tr,
			})

			continue
		}

		result, matched, used := matchTracksByDistance(albumTracks, dbTracks, isVA, true, data)

		unmatchedDB, unusedLocal := countUnmatched(matched, used)

		candData := data
		if !trackCountAllowed(data, unmatchedDB, unusedLocal) {
			if !countMismatchTotalMatch(
				data,
				audiobookMetaDistance(bestCandidates[bestCandidateIndex], albumTitle, artist),
				tracksTotalMs(albumTracks),
				dbTracksTotalMs(dbTracks),
				len(dbTracks),
			) {
				continue
			}

			candData = withCountMismatchAllowed(data)
		}

		matchedTracks := applyTrackDBOverrides(result, matched, dbTracks, isVA, true, candData)
		fullDist := audiobookDistanceWithTracks(
			bestCandidates[bestCandidateIndex], albumTitle, artist, albumTracks, dbTracks, candData,
		)

		validMatches = append(
			validMatches,
			audiobookValidMatch{bestCandidates[bestCandidateIndex], fullDist, matchedTracks},
		)
	}

	slices.SortStableFunc(validMatches, func(a, b audiobookValidMatch) int {
		return cmp.Compare(a.fullDist, b.fullDist)
	})

	return validMatches
}

// repackedAudiobookTracks verifies files cut differently than the candidate's
// chapters (see repackedTotalMatch) by total runtime and returns them in disc
// and track order, numbered 1..n. A file keeps its own title; one without
// gets the book title and its number.
func repackedAudiobookTracks(
	c *database.AudiobookSearchResult,
	local []parser_v2.TrackInfo,
	dbTracks []database.DbtrackWithArtist,
	data *config.MediaDataConfig,
) ([]parser_v2.TrackInfo, bool) {
	var chaptersMs int64

	for dbTrackIndex := range dbTracks {
		chaptersMs += dbTracks[dbTrackIndex].RuntimeMs
	}

	ok, diffMs, toleranceMs := repackedTotalMatch(local, chaptersMs, len(dbTracks), data)
	if !ok {
		return nil, false
	}

	out := slices.Clone(local)
	slices.SortStableFunc(out, func(a, b parser_v2.TrackInfo) int {
		if a.DiscNumber != b.DiscNumber {
			return a.DiscNumber - b.DiscNumber
		}

		return a.TrackNumber - b.TrackNumber
	})

	for outIndex := range out {
		out[outIndex].TrackNumber = outIndex + 1
		out[outIndex].DiscNumber = 1
		out[outIndex].ExpectedRuntimeMS = 0 // no chapter corresponds to the file
		out[outIndex].TrackDist = float64(diffMs) / float64(toleranceMs)

		if out[outIndex].Title == "" {
			out[outIndex].Title = fmt.Sprintf("%s - %03d", c.Title, outIndex+1)
		}
	}

	return out, true
}

// readEmbeddedChapters loads the chapter list of a single-file audiobook into
// tracks[0].Chapters, so that audiobookDistanceWithTracks can compare the file
// chapter by chapter. Folders with more than one file are left alone: their
// files are the chapters.
func readEmbeddedChapters(ctx context.Context, tracks []parser_v2.TrackInfo) {
	if len(tracks) != 1 || tracks[0].Filepath == "" {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	chapters, err := parser_v2.ReadEmbeddedChapters(ctx, tracks[0].Filepath)
	if err != nil {
		logger.Logtype("debug", 1).
			Err(err).
			Str(logger.StrFile, tracks[0].Filepath).
			Msg("Reading embedded chapters failed")

		return
	}

	if len(chapters) > 1 {
		tracks[0].Chapters = chapters
	}
}

// AddReleaseChapters reads the chapters embedded in track, the one file of
// single-file audiobook dbID, and sets track.ReleaseChapters from the
// audiobook's chapters (releaseChapterList), which TagAlbumFiles then writes
// into the file.
func AddReleaseChapters(
	ctx context.Context,
	track *parser_v2.TrackInfo,
	dbID uint,
	asin, region string,
	data *config.MediaDataConfig,
) {
	tracks := []parser_v2.TrackInfo{*track}

	readEmbeddedChapters(ctx, tracks)

	track.Chapters = tracks[0].Chapters
	track.ReleaseChapters = releaseChapterList(
		track, resolveChaptersForMatching(ctx, new(dbID), asin, region), data,
	)
}

// embeddedChapterTracks returns the embedded chapters of local as one track
// each, for scoring against a candidate's chapters.
func embeddedChapterTracks(local *parser_v2.TrackInfo) []parser_v2.TrackInfo {
	out := make([]parser_v2.TrackInfo, len(local.Chapters))
	for chapterIndex := range local.Chapters {
		out[chapterIndex] = parser_v2.TrackInfo{
			Filepath:    local.Filepath,
			Filename:    local.Filename,
			Extension:   local.Extension,
			Title:       local.Chapters[chapterIndex].Title,
			Artist:      local.Artist,
			AlbumArtist: local.AlbumArtist,
			Album:       local.Album,
			TrackNumber: chapterIndex + 1,
			DiscNumber:  1,
			RuntimeMS:   local.Chapters[chapterIndex].RuntimeMS,
			Runtime:     time.Duration(local.Chapters[chapterIndex].RuntimeMS) * time.Millisecond,
			IsChapter:   true,
			ChapterNum:  chapterIndex + 1,
		}
	}

	return out
}

// singleFileAudiobookTrack verifies one local file holding a whole book against
// the candidate's chapters by total runtime, and returns the file as the
// book's only track, carrying the chapter list to write into it
// (releaseChapterList).
func singleFileAudiobookTrack(
	c *database.AudiobookSearchResult,
	local *parser_v2.TrackInfo,
	dbTracks []database.DbtrackWithArtist,
	data *config.MediaDataConfig,
) (parser_v2.TrackInfo, bool) {
	var chaptersMs int64

	for dbTrackIndex := range dbTracks {
		chaptersMs += dbTracks[dbTrackIndex].RuntimeMs
	}

	ok, diffMs, toleranceMs := singleFileTotalMatch(
		local.RuntimeMS,
		chaptersMs,
		len(dbTracks),
		data,
	)
	if !ok {
		return parser_v2.TrackInfo{}, false
	}

	tr := *local

	tr.TrackNumber = 1
	tr.DiscNumber = 1
	tr.Title = c.Title
	tr.ExpectedRuntimeMS = chaptersMs
	tr.TrackDist = float64(diffMs) / float64(toleranceMs)
	tr.ReleaseChapters = releaseChapterList(local, dbTracks, data)

	return tr, true
}

// selectAudiobookCandidatesWithRefresh calls selectBestAudiobookMatches and, if no
// chapter-count match is found, refreshes missing chapter counts from Audnex and retries.
// Returns (bestCandidates, initial dbMatch).
func selectAudiobookCandidatesWithRefresh(
	ctx context.Context,
	allMatches []*database.AudiobookSearchResult,
	fileCount int,
	localTotalMs int64,
	data *config.MediaDataConfig,
	albumTitle, artist string,
	cfgp *config.MediaTypeConfig,
) ([]*database.AudiobookSearchResult, *database.AudiobookSearchResult) {
	if len(allMatches) == 0 {
		return nil, nil
	}

	bestCandidates := selectBestAudiobookMatches(
		allMatches,
		fileCount,
		localTotalMs,
		data,
		albumTitle,
		artist,
	)
	if len(bestCandidates) > 0 {
		return bestCandidates, bestCandidates[0]
	}

	// No exact chapter count match. Check if any candidate has ChapterCount=0
	// (missing data) and try to refresh from Audnex.
	audnexProvider := providers.GetAudnex()

	refreshed := false

	var chaptercount int

	for allMatchIndex := range allMatches {
		if allMatches[allMatchIndex].ChapterCount != 0 || allMatches[allMatchIndex].ASIN == "" ||
			audnexProvider == nil {
			continue
		}

		audnexChapters, err := audnexProvider.GetChaptersByASIN(
			ctx,
			allMatches[allMatchIndex].ASIN,
			cfgp.AudibleRegion,
		)
		if err != nil || len(audnexChapters) == 0 {
			continue
		}

		allMatches[allMatchIndex].ChapterCount = len(audnexChapters)
		refreshed = true
		chaptercount = len(audnexChapters)
		database.ExecN(
			"UPDATE dbaudiobooks SET chapter_count = ? WHERE id = ?",
			&chaptercount, &allMatches[allMatchIndex].ID,
		)
	}

	if refreshed {
		bestCandidates = selectBestAudiobookMatches(
			allMatches,
			fileCount,
			localTotalMs,
			data,
			albumTitle,
			artist,
		)
		if len(bestCandidates) > 0 {
			return bestCandidates, bestCandidates[0]
		}
	}

	return nil, nil
}

// pickSeriesAudiobookFallback picks the first series audiobook from allMatches whose
// runtime is ≤ 60 minutes when SkipSeriesTrackMatch is enabled.
func pickSeriesAudiobookFallback(
	allMatches []*database.AudiobookSearchResult,
	data *config.MediaDataConfig,
	fileCount int,
	folder string,
) (*database.AudiobookSearchResult, bool) {
	if data == nil || !data.SkipSeriesTrackMatch {
		return nil, false
	}

	for allMatchIndex := range allMatches {
		if allMatches[allMatchIndex].Series != "" && allMatches[allMatchIndex].Runtime > 0 &&
			allMatches[allMatchIndex].Runtime <= 60 {
			logger.Logtype("info", 1).
				Str("folder", folder).
				Uint("id", allMatches[allMatchIndex].ID).
				Str("title", allMatches[allMatchIndex].Title).
				Str("series", allMatches[allMatchIndex].Series).
				Str("seriesNum", allMatches[allMatchIndex].SeriesNum).
				Int("dbChapters", allMatches[allMatchIndex].ChapterCount).
				Int("localFiles", fileCount).
				Int("runtimeMin", allMatches[allMatchIndex].Runtime).
				Msg("Skipped chapter count match for series audiobook")

			return allMatches[allMatchIndex], true
		}
	}

	return nil, false
}

// audnexAddFoundPreFlight verifies chapter count via Audnex before an addFound import.
// Returns true when import should proceed.
func audnexAddFoundPreFlight(
	ctx context.Context,
	asin string,
	trackCount int,
	tracks []parser_v2.TrackInfo,
	cfgp *config.MediaTypeConfig,
	data *config.MediaDataConfig,
	folder string,
) bool {
	audnexProvider := providers.GetAudnex()
	if audnexProvider == nil {
		return true
	}

	chapters, err := audnexProvider.GetChaptersByASIN(ctx, asin, cfgp.AudibleRegion)
	if err != nil || len(chapters) == 0 {
		return true
	}

	if trackCount == 1 && len(chapters) > 1 && len(tracks) == 1 {
		ok, diffMs, toleranceMs := singleFileTotalMatch(
			tracks[0].RuntimeMS, audnexChaptersTotalMs(chapters), len(chapters), data,
		)
		logger.Logtype("debug", 0).
			Str("folder", folder).
			Int("audnexChapters", len(chapters)).
			Int64("diffMs", diffMs).
			Int64("toleranceMs", toleranceMs).
			Bool("proceed", ok).
			Msg("Single local file - total runtime check against Audnex chapters")

		return ok
	}

	if trackCount < len(chapters) && len(tracks) == trackCount {
		if ok, diffMs, toleranceMs := repackedTotalMatch(
			tracks, audnexChaptersTotalMs(chapters), len(chapters), data,
		); ok {
			logger.Logtype("debug", 0).
				Str("folder", folder).
				Int("localTracks", trackCount).
				Int("audnexChapters", len(chapters)).
				Int64("diffMs", diffMs).
				Int64("toleranceMs", toleranceMs).
				Msg("Fewer local tracks than Audnex chapters - total runtime matches, proceeding with import")

			return true
		}
	}

	if trackCount < len(chapters) {
		if !((data.AllowMissingTracks && data.ExceedToleranceIfTotalMatch) ||
			data.AllowCountMismatchIfTotalMatch) {
			logger.Logtype("debug", 0).
				Str("folder", folder).
				Int("localTracks", trackCount).
				Int("audnexChapters", len(chapters)).
				Msg("Fewer local tracks than Audnex chapters - skipping addFound import")

			return false
		}

		// audnexSubsetMs: the first trackCount chapters, what present files
		// of a book with missing chapters cover (as verifyASINChapterCount).
		var audnexTotalMs, audnexSubsetMs int64

		for chapterIndex := range chapters {
			ms := chapters[chapterIndex].LengthMs
			if ms <= 0 {
				ms = chapters[chapterIndex].Duration.Milliseconds()
			}

			audnexTotalMs += ms
			if chapterIndex < trackCount {
				audnexSubsetMs += ms
			}
		}

		var localTotalMs int64

		for trackIndex := range tracks {
			localTotalMs += tracks[trackIndex].RuntimeMS
		}

		totalToleranceMs := int64(trackCount) * 3000
		if data.PerTrackToleranceSeconds > 0 {
			totalToleranceMs = int64(trackCount) * int64(data.PerTrackToleranceSeconds) * 1000
		}

		if data.MaxTotalDifferenceSeconds > 0 {
			totalToleranceMs = int64(data.MaxTotalDifferenceSeconds) * 1000
		}

		diff := localTotalMs - audnexTotalMs
		if diff < 0 {
			diff = -diff
		}

		subsetDiff := localTotalMs - audnexSubsetMs
		if subsetDiff < 0 {
			subsetDiff = -subsetDiff
		}

		// Count mismatch: the files hold every chapter, split differently.
		// Missing tracks: they hold the first chapters only.
		proceed := (data.AllowCountMismatchIfTotalMatch && diff <= totalToleranceMs) ||
			(data.AllowMissingTracks && data.ExceedToleranceIfTotalMatch &&
				subsetDiff <= totalToleranceMs)
		logger.Logtype("debug", 0).
			Str("folder", folder).
			Int("localTracks", trackCount).
			Int("audnexChapters", len(chapters)).
			Int64("localTotalMs", localTotalMs).
			Int64("audnexTotalMs", audnexTotalMs).
			Int64("diffMs", diff).
			Int64("toleranceMs", totalToleranceMs).
			Bool("proceed", proceed).
			Msg("Fewer local tracks than Audnex chapters - total runtime check")

		if !proceed {
			return false
		}
	} else if trackCount > len(chapters) {
		logger.Logtype("debug", 0).
			Str("folder", folder).
			Int("localTracks", trackCount).
			Int("audnexChapters", len(chapters)).
			Msg("More local tracks than Audnex chapters - split files, proceeding with import")
	}

	return true
}

// importAudiobookWithAddFound tries to import the audiobook via addFound (either by
// replacing an existing alternative release or importing fresh from Audible).
// Returns the new database ID, expected chapter count, updated candidates slice, and
// the imported entry (nil when nothing was imported).
func importAudiobookWithAddFound(
	ctx context.Context,
	asin, albumTitle string,
	allMatches []*database.AudiobookSearchResult,
	bestCandidates []*database.AudiobookSearchResult,
	cfgp *config.MediaTypeConfig,
	listid int,
	data *config.MediaDataConfig,
	folder string,
) (dbID uint, expectedTracks int, newBestCandidates []*database.AudiobookSearchResult, addFoundEntry *database.AudiobookSearchResult) {
	newBestCandidates = bestCandidates

	if data.AllowAlternativeReleases && len(allMatches) > 0 {
		for allMatchIndex := range allMatches {
			if allMatches[allMatchIndex].ASIN == asin {
				continue
			}

			// allMatches comes from a LIKE '%title%' search that also returns other
			// books of the author; only a row for the same title may be overwritten.
			if !namesMatch(allMatches[allMatchIndex].Title, albumTitle) {
				continue
			}

			candidateID := allMatches[allMatchIndex].ID

			fc := database.Getdatarow[int](
				false,
				"SELECT COUNT(*) FROM audiobook_files WHERE dbaudiobook_id = ?",
				&candidateID,
			)
			if fc > 0 {
				continue
			}

			replacedID, ok := replaceExistingAudiobookRelease(
				ctx,
				&allMatches[allMatchIndex].ID,
				new(asin),
				cfgp,
				listid,
			)
			if ok {
				if imported, _ := database.FindAudiobookByASIN(new(asin)); imported != nil {
					newBestCandidates = append(newBestCandidates, imported)
					addFoundEntry = imported
					expectedTracks = imported.ChapterCount
					dbID = replacedID

					logger.Logtype("info", 1).
						Str("folder", folder).
						Uint("replacedID", allMatches[allMatchIndex].ID).
						Str("oldASIN", allMatches[allMatchIndex].ASIN).
						Str("newASIN", asin).
						Uint("databaseID", replacedID).
						Msg("Replaced existing audiobook with alternative edition")
				}

				return dbID, expectedTracks, newBestCandidates, addFoundEntry
			}
		}
	}

	importedID, importErr := JobImportAudiobooks(ctx, new(asin), cfgp, listid, true)
	if importErr == nil && importedID != 0 {
		if imported, _ := database.FindAudiobookByASIN(new(asin)); imported != nil {
			newBestCandidates = append(newBestCandidates, imported)
			addFoundEntry = imported
			expectedTracks = imported.ChapterCount
			dbID = importedID

			logger.Logtype("debug", 0).
				Str("folder", folder).
				Uint("databaseID", importedID).
				Msg("DEBUG: Successfully imported audiobook")
		}
	}

	return dbID, expectedTracks, newBestCandidates, addFoundEntry
}

// applyAudiobookRecommendation applies the beets recommendation logic to the sorted
// valid matches.  Returns the winning database ID, chapter count, matched tracks, and
// whether a match was accepted.
func applyAudiobookRecommendation(
	validABMatches []audiobookValidMatch,
	data *config.MediaDataConfig,
) (dbID uint, expectedTracks int, matchedTracks []parser_v2.TrackInfo, sortSuccess bool) {
	if len(validABMatches) == 0 {
		return
	}

	fullDists := make([]float64, len(validABMatches))
	for validABMatchIndex := range validABMatches {
		vm := &validABMatches[validABMatchIndex]

		fullDists[validABMatchIndex] = vm.fullDist
	}

	if recommendation(fullDists, data) >= recMedium {
		best := validABMatches[0]

		dbID = best.c.ID
		expectedTracks = best.c.ChapterCount
		matchedTracks = best.matchedTracks
		sortSuccess = true
	}

	return
}

// buildAudiobookFailureReport constructs a MatchReport for the "wrong_runtime" denial
// path, including per-candidate track details for the top bestCandidates.
func buildAudiobookFailureReport(
	ctx context.Context,
	bestCandidates []*database.AudiobookSearchResult,
	validABMatches []audiobookValidMatch,
	albumTracks []parser_v2.TrackInfo,
	albumTitle, artist string,
	actualRuntimeMS int64,
	isVA bool,
	data *config.MediaDataConfig,
	cfgp *config.MediaTypeConfig,
) *MatchReport {
	report := &MatchReport{
		DenialReason:    "wrong_runtime",
		ActualTracks:    len(albumTracks),
		ActualRuntimeMS: actualRuntimeMS,
	}

	vmByID := make(map[uint]audiobookValidMatch, len(validABMatches))
	for validABMatchIndex := range validABMatches {
		vmByID[validABMatches[validABMatchIndex].c.ID] = validABMatches[validABMatchIndex]
	}

	limit := min(len(bestCandidates), 3)
	for limitIndex := range limit {
		c := bestCandidates[limitIndex]
		cr := CandidateReport{
			Title:             c.Title,
			Artist:            c.Author,
			MBID:              c.ASIN,
			ExpectedTracks:    c.ChapterCount,
			ExpectedRuntimeMS: c.Runtime * 60000,
			AlbumDist:         audiobookMatchDistance(c, albumTitle, artist, len(albumTracks)),
		}

		if vm, ok := vmByID[c.ID]; ok {
			cr.FullDist = vm.fullDist
			for matchedTrackIndex := range vm.matchedTracks {
				cr.Tracks = append(cr.Tracks, CandidateTrackReport{
					Title:          vm.matchedTracks[matchedTrackIndex].Title,
					TrackNumber:    vm.matchedTracks[matchedTrackIndex].TrackNumber,
					DiscNumber:     vm.matchedTracks[matchedTrackIndex].DiscNumber,
					DBRuntimeMS:    vm.matchedTracks[matchedTrackIndex].ExpectedRuntimeMS,
					LocalRuntimeMS: vm.matchedTracks[matchedTrackIndex].RuntimeMS,
					TrackDist:      vm.matchedTracks[matchedTrackIndex].TrackDist,
				})
			}
		} else {
			rptTracks := resolveChaptersForMatching(
				ctx,
				&c.ID,
				c.ASIN,
				cfgp.AudibleRegion,
			)
			if len(rptTracks) > 0 {
				rptResult, rptMatched, _ := matchTracksByDistance(
					albumTracks,
					rptTracks,
					isVA,
					true,
					data,
				)
				for rptResultIndex := range rptResult {
					if !rptMatched[rptResultIndex] {
						continue
					}

					if rptTracks[rptResultIndex].TrackNumber > 0 {
						rptResult[rptResultIndex].TrackNumber = int(
							rptTracks[rptResultIndex].TrackNumber,
						)
					}

					if rptTracks[rptResultIndex].DiscNumber > 0 {
						rptResult[rptResultIndex].DiscNumber = int(
							rptTracks[rptResultIndex].DiscNumber,
						)
					}

					if rptResult[rptResultIndex].Title == "" &&
						rptTracks[rptResultIndex].Title != "" {
						rptResult[rptResultIndex].Title = rptTracks[rptResultIndex].Title
					}

					if rptTracks[rptResultIndex].RuntimeMs > 0 {
						rptResult[rptResultIndex].ExpectedRuntimeMS = rptTracks[rptResultIndex].RuntimeMs
					}

					cr.Tracks = append(cr.Tracks, CandidateTrackReport{
						Title:          rptResult[rptResultIndex].Title,
						TrackNumber:    rptResult[rptResultIndex].TrackNumber,
						DiscNumber:     rptResult[rptResultIndex].DiscNumber,
						DBRuntimeMS:    rptResult[rptResultIndex].ExpectedRuntimeMS,
						LocalRuntimeMS: rptResult[rptResultIndex].RuntimeMS,
						TrackDist: trackDistance(
							&rptResult[rptResultIndex],
							&rptTracks[rptResultIndex],
							isVA,
							true,
							data,
						),
					})
				}
			}
		}

		if cr.ExpectedRuntimeMS == 0 {
			for trackIndex := range cr.Tracks {
				cr.ExpectedRuntimeMS += int(cr.Tracks[trackIndex].DBRuntimeMS)
			}
		}

		report.Candidates = append(report.Candidates, cr)
	}

	return report
}

// verifyAndImportMusicBrainzAddFound fetches the MusicBrainz release, verifies track
// count and lengths against local files, then imports it via AddFound.
// Returns the new database ID, expected track count, updated candidates, and imported
// entry; dbID == 0 when nothing was imported.
func verifyAndImportMusicBrainzAddFound(
	ctx context.Context,
	musicBrainzID *string,
	albumTracks []parser_v2.TrackInfo,
	bestCandidates []*database.AlbumSearchResult,
	artist string,
	fileCount int,
	cfgp *config.MediaTypeConfig,
	listid int,
	data *config.MediaDataConfig,
	folder string,
) (dbID uint, expectedTracks int, newBestCandidates []*database.AlbumSearchResult, addFoundEntry *database.AlbumSearchResult) {
	newBestCandidates = bestCandidates

	isVAEarly := IsVariousArtists(artist)

	shouldImport := false
	if mbProvider := providers.GetMusicBrainz(); mbProvider != nil {
		release, err := retryOnRateLimit(
			ctx,
			func() (*apiexternal_v2.ReleaseDetails, error) {
				return mbProvider.GetReleaseByID(ctx, *musicBrainzID)
			},
		)
		if err == nil && release != nil && release.TrackCount > 0 {
			if release.TrackCount != fileCount {
				logger.Logtype("debug", 0).
					Str("folder", folder).
					Int("localTracks", fileCount).
					Int("mbTracks", release.TrackCount).
					Msg("Track count mismatch - skipping addFound import")
			} else {
				mbDbTracks := mbTracksToDbTracks(release.Tracks)
				_, matched, used := matchTracksByDistance(
					albumTracks,
					mbDbTracks,
					isVAEarly,
					false,
					data,
				)

				unmatchedDB, unusedLocal := countUnmatched(matched, used)
				if unmatchedDB == 0 && unusedLocal == 0 {
					shouldImport = true
				} else {
					logger.Logtype("debug", 0).
						Str("folder", folder).
						Int("unmatchedDB", unmatchedDB).
						Int("unusedLocal", unusedLocal).
						Msg("Track length mismatch against MusicBrainz - skipping addFound import")
				}
			}
		}
	}

	if !shouldImport {
		return dbID, expectedTracks, newBestCandidates, addFoundEntry
	}

	importedID, importErr := JobImportAlbums(ctx, musicBrainzID, cfgp, listid, true)
	if importErr != nil || importedID == 0 {
		return dbID, expectedTracks, newBestCandidates, addFoundEntry
	}

	imported, _ := database.FindAlbumByMusicBrainzID(musicBrainzID)
	if imported == nil {
		return dbID, expectedTracks, newBestCandidates, addFoundEntry
	}

	dbID = importedID
	expectedTracks = imported.TotalTracks
	newBestCandidates = append([]*database.AlbumSearchResult{imported}, bestCandidates...)
	addFoundEntry = imported

	logger.Logtype("info", 1).
		Str("folder", folder).
		Str("musicBrainzID", *musicBrainzID).
		Uint("databaseID", importedID).
		Msg("AddFound: imported and verified album via MusicBrainzID")

	return dbID, expectedTracks, newBestCandidates, addFoundEntry
}

// importMusicAddFoundTextSearch searches MusicBrainz by artist+title text and imports
// the best matching release via AddFound.
// Returns the new database ID, expected track count, updated candidates, and imported
// entry; dbID == 0 when nothing was found/imported.
func importMusicAddFoundTextSearch(
	ctx context.Context,
	albumTitle, tagAlbum string,
	artist *string,
	tagArtist string,
	bestCandidates []*database.AlbumSearchResult,
	totalRuntimeMs int64,
	fileCount *int,
	cfgp *config.MediaTypeConfig,
	listid int,
	data *config.MediaDataConfig,
	folder string,
) (dbID uint, expectedTracks int, newBestCandidates []*database.AlbumSearchResult, addFoundEntry *database.AlbumSearchResult) {
	newBestCandidates = bestCandidates

	searchTitle := albumTitle
	if tagAlbum != "" {
		searchTitle = tagAlbum
	} else if stripped := stripLeadingEpisodeNumber(albumTitle); stripped != "" {
		searchTitle = stripped
	}

	importedID, found := searchAndImportAlternativeRelease(
		ctx, artist, &searchTitle, fileCount, totalRuntimeMs, cfgp, listid, nil, data,
	)

	// When the primary artist search failed, try each component of a compound
	// artist name such as "Frank Zappa & The Mothers Of Invention".  The MB
	// release may be credited to the band alone ("The Mothers of Invention"),
	// so the primary "Frank Zappa" query never returns it.
	if (!found || importedID == 0) && tagArtist != "" && *artist != tagArtist {
		if idx := strings.Index(tagArtist, " & "); idx > 0 {
			alt := strings.TrimSpace(tagArtist[idx+3:])

			importedID, found = searchAndImportAlternativeRelease(
				ctx, &alt, &searchTitle, fileCount, totalRuntimeMs, cfgp, listid, nil, data,
			)
		}
	}

	if !found || importedID == 0 {
		return dbID, expectedTracks, newBestCandidates, addFoundEntry
	}

	dbID = importedID

	var newTrackCount int

	database.Scanrowsdyn(
		false,
		"SELECT COUNT(*) FROM dbtracks WHERE dbalbum_id = ?",
		&newTrackCount,
		&importedID,
	)

	expectedTracks = newTrackCount

	var ab database.Dbalbum

	if err := ab.GetDbalbumByIDP(&importedID); err == nil {
		imported := &database.AlbumSearchResult{
			ID:                   importedID,
			Title:                ab.Title,
			TotalTracks:          ab.TotalTracks,
			TotalRuntime:         int(ab.TotalRuntimeMs),
			Year:                 int(ab.Year),
			MusicBrainzReleaseID: ab.MusicbrainzReleaseID,
			Label:                ab.Label,
			Country:              ab.Country,
		}

		newBestCandidates = append([]*database.AlbumSearchResult{imported}, bestCandidates...)
		addFoundEntry = imported
	}

	logger.Logtype("info", 1).
		Str("folder", folder).
		Str("artist", *artist).
		Str("album", albumTitle).
		Uint("databaseID", importedID).
		Msg("AddFound: imported album via text search (no MBID)")

	return dbID, expectedTracks, newBestCandidates, addFoundEntry
}

// applyMusicRecommendation applies the beets recommendation logic (and tier-2 runtime
// tolerance) to the sorted valid matches.  Returns the winning ID, track count, matched
// tracks, and whether a match was accepted.
func applyMusicRecommendation(
	validMatches []musicValidMatch,
	localTotalMs int64,
	fileCount int,
	data *config.MediaDataConfig,
) (dbID uint, expectedTracks int, matchedTracks []parser_v2.TrackInfo, sortSuccess bool) {
	if len(validMatches) == 0 {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	fullDists := make([]float64, len(validMatches))
	for validMatchIndex := range validMatches {
		vm := &validMatches[validMatchIndex]

		fullDists[validMatchIndex] = vm.fullDist
	}

	if recommendation(fullDists, data) >= recMedium {
		best := validMatches[0]

		dbID = best.c.ID
		expectedTracks = best.c.TotalTracks
		matchedTracks = best.matchedTracks
		sortSuccess = true

		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	if data == nil || !data.ExceedToleranceIfTotalMatch {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	best := validMatches[0]

	expectedBestRuntime := int64(best.c.TotalRuntime)
	if expectedBestRuntime == 0 {
		for matchedTrackIndex := range best.matchedTracks {
			expectedBestRuntime += best.matchedTracks[matchedTrackIndex].ExpectedRuntimeMS
		}
	}

	if expectedBestRuntime == 0 {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	perTrackMs := int64(3000)
	if data.PerTrackToleranceSeconds > 0 {
		perTrackMs = int64(data.PerTrackToleranceSeconds) * 1000
	}

	totalToleranceMs := int64(fileCount) * perTrackMs
	if data.MaxTotalDifferenceSeconds > 0 {
		totalToleranceMs = int64(data.MaxTotalDifferenceSeconds) * 1000
	}

	diff := localTotalMs - expectedBestRuntime
	if diff < 0 {
		diff = -diff
	}

	if diff <= totalToleranceMs {
		dbID = best.c.ID
		expectedTracks = best.c.TotalTracks
		matchedTracks = best.matchedTracks
		sortSuccess = true
	}

	return dbID, expectedTracks, matchedTracks, sortSuccess
}

// tryMusicAlternativeRelease searches MusicBrainz for an alternative release when no
// candidate passed distance matching.  Returns the winning database ID, expected track
// count, matched tracks, and whether a match was accepted.
func tryMusicAlternativeRelease(
	ctx context.Context,
	albumTracks []parser_v2.TrackInfo,
	bestCandidates []*database.AlbumSearchResult,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	isVA bool,
	cfgp *config.MediaTypeConfig,
	listid int,
	data *config.MediaDataConfig,
	folder string,
) (dbID uint, expectedTracks int, matchedTracks []parser_v2.TrackInfo, sortSuccess bool) {
	if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	// AddFound requires a valid list; AllowAlternativeReleases can proceed with
	// listid=-1 because JobImportAlbums resolves the list from the existing DB entry.
	if data.AddFound && !data.AllowAlternativeReleases && listid == -1 {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	importedID, found := searchAndImportAlternativeRelease(
		ctx, artist, albumTitle, fileCount, localTotalMs, cfgp, listid, bestCandidates, data,
	)
	if !found || importedID == 0 {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	var newTrackCount int

	database.Scanrowsdyn(
		false,
		"SELECT COUNT(*) FROM dbtracks WHERE dbalbum_id = ?",
		&newTrackCount,
		&importedID,
	)

	var altMBID string

	database.Scanrowsdyn(
		false,
		"SELECT musicbrainz_release_id FROM dbalbums WHERE id = ?",
		&altMBID,
		&importedID,
	)

	altDbTracks := resolveTracksForMatching(ctx, &importedID, altMBID, *albumTitle, *artist)
	if len(altDbTracks) == 0 {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	altResult, altMatched, altUsed := matchTracksByDistance(
		albumTracks,
		altDbTracks,
		isVA,
		false,
		data,
	)

	// Load title/artist/runtime of the imported row: a bare ID would score the
	// album and artist components as full mismatches in albumDistanceWithTracks.
	altCandidate := database.FillAlbumResult(&database.AlbumSearchResult{ID: importedID}, "")

	altUnmatchedDB, altUnusedLocal := countUnmatched(altMatched, altUsed)

	altData := data
	if !trackCountAllowed(data, altUnmatchedDB, altUnusedLocal) {
		// Mirror runMusicCandidateMatchingLoop: try the total-runtime fallbacks before giving up.
		switch {
		case countMismatchTotalMatch(data, albumMetaDistance(altCandidate, *artist, *albumTitle, "", 0, data),
			localTotalMs, dbTracksTotalMs(altDbTracks), len(altDbTracks)):
			altData = withCountMismatchAllowed(data)
		case tierTwoRuntimeAccepted(altCandidate, altDbTracks, localTotalMs, *fileCount, data):
		default:
			return dbID, expectedTracks, matchedTracks, sortSuccess
		}
	}

	// Mirror runMusicCandidateMatchingLoop: gate on fullDist recommendation.
	fullDist := albumDistanceWithTracks(
		altCandidate, *artist, *albumTitle, "", 0,
		albumTracks, altDbTracks, isVA, altData,
	)
	if recommendation([]float64{fullDist}, data) < recMedium {
		return dbID, expectedTracks, matchedTracks, sortSuccess
	}

	altMatchedTracks := applyTrackDBOverrides(
		altResult,
		altMatched,
		altDbTracks,
		isVA,
		false,
		altData,
	)

	logger.Logtype("info", 1).
		Str("folder", folder).
		Uint("databaseID", importedID).
		Float64("fullDist", fullDist).
		Msg("Successfully matched to alternative MusicBrainz release")

	dbID = importedID
	expectedTracks = newTrackCount
	matchedTracks = altMatchedTracks
	sortSuccess = true

	return dbID, expectedTracks, matchedTracks, sortSuccess
}

// buildMusicFailureReport constructs a MatchReport for the "wrong_runtime" denial path,
// including per-candidate track details for the top pre-scored candidates.
func buildMusicFailureReport(
	ctx context.Context,
	preScored []preScoredC,
	bestCandidates []*database.AlbumSearchResult,
	albumTracks []parser_v2.TrackInfo,
	actualRuntimeMS int64,
	isVA bool,
	data *config.MediaDataConfig,
	folder string,
) *MatchReport {
	logger.Logtype("debug", 0).
		Str("folder", folder).
		Int("candidatesTried", len(bestCandidates)).
		Msg("Track distance matching failed for all candidates - skipping")

	report := &MatchReport{
		DenialReason:    "wrong_runtime",
		ActualTracks:    len(albumTracks),
		ActualRuntimeMS: actualRuntimeMS,
	}

	limit := min(len(preScored), 3)
	for limitIndex := range limit {
		ps := preScored[limitIndex]
		cr := CandidateReport{
			Title:          ps.c.Title,
			Artist:         ps.c.Artist,
			MBID:           ps.c.MusicBrainzReleaseID,
			Year:           ps.c.Year,
			ExpectedTracks: ps.c.TotalTracks,
			AlbumDist:      ps.dist,
		}

		rptTracks := resolveTracksForMatching(
			ctx,
			&ps.c.ID,
			ps.c.MusicBrainzReleaseID,
			ps.c.Title,
			ps.c.Artist,
		)
		if len(rptTracks) > 0 {
			var dbTotalMs int64

			for rptTrackIndex := range rptTracks {
				dbTotalMs += rptTracks[rptTrackIndex].RuntimeMs
			}

			if ps.c.TotalRuntime > 0 {
				cr.ExpectedRuntimeMS = ps.c.TotalRuntime
			} else {
				cr.ExpectedRuntimeMS = int(dbTotalMs)
			}

			rptResult, rptMatched, rptUsed := matchTracksByDistance(
				albumTracks,
				rptTracks,
				isVA,
				false,
				data,
			)
			for rptTrackIndex2 := range rptTracks {
				if rptMatched[rptTrackIndex2] {
					tr := rptResult[rptTrackIndex2]
					if rptTracks[rptTrackIndex2].TrackNumber > 0 {
						tr.TrackNumber = int(rptTracks[rptTrackIndex2].TrackNumber)
					}

					if rptTracks[rptTrackIndex2].DiscNumber > 0 {
						tr.DiscNumber = int(rptTracks[rptTrackIndex2].DiscNumber)
					}

					if tr.Title == "" && rptTracks[rptTrackIndex2].Title != "" {
						tr.Title = rptTracks[rptTrackIndex2].Title
					}

					if rptTracks[rptTrackIndex2].RuntimeMs > 0 {
						tr.ExpectedRuntimeMS = rptTracks[rptTrackIndex2].RuntimeMs
					}

					cr.Tracks = append(cr.Tracks, CandidateTrackReport{
						Title:          tr.Title,
						TrackNumber:    tr.TrackNumber,
						DiscNumber:     tr.DiscNumber,
						DBRuntimeMS:    tr.ExpectedRuntimeMS,
						LocalRuntimeMS: tr.RuntimeMS,
						TrackDist: trackDistance(
							&rptResult[rptTrackIndex2],
							&rptTracks[rptTrackIndex2],
							isVA,
							false,
							data,
						),
					})
				} else {
					bestDist := math.MaxFloat64

					var bestLocalMs int64

					for albumTrackIndex := range albumTracks {
						d := trackDistance(
							&albumTracks[albumTrackIndex],
							&rptTracks[rptTrackIndex2],
							isVA,
							false,
							data,
						)
						if d < bestDist {
							bestDist = d
							bestLocalMs = albumTracks[albumTrackIndex].RuntimeMS
						}
					}

					if bestDist == math.MaxFloat64 {
						bestDist = 0
					}

					cr.Tracks = append(cr.Tracks, CandidateTrackReport{
						Title:          rptTracks[rptTrackIndex2].Title,
						TrackNumber:    int(rptTracks[rptTrackIndex2].TrackNumber),
						DiscNumber:     int(rptTracks[rptTrackIndex2].DiscNumber),
						DBRuntimeMS:    rptTracks[rptTrackIndex2].RuntimeMs,
						LocalRuntimeMS: bestLocalMs,
						TrackDist:      bestDist,
						Unmatched:      true,
					})
				}
			}

			for albumTrackIndex2 := range albumTracks {
				localTrack := &albumTracks[albumTrackIndex2]

				if rptUsed[albumTrackIndex2] {
					continue
				}

				cr.Tracks = append(cr.Tracks, CandidateTrackReport{
					Title:          localTrack.Title,
					TrackNumber:    localTrack.TrackNumber,
					DiscNumber:     localTrack.DiscNumber,
					LocalRuntimeMS: localTrack.RuntimeMS,
					LocalOnly:      true,
				})
			}
		}

		report.Candidates = append(report.Candidates, cr)
	}

	return report
}

// discoverAddFoundArtistAlbums triggers deferred artist or series discovery after a
// successful addFound import and track/runtime verification.
//
// The imported row is looked up by its dbalbum ID: the folder's tag MBID is empty
// after a text-search import, and matching an empty musicbrainz_release_id would pick an
// arbitrary synthetic album.
func discoverAddFoundArtistAlbums(
	ctx context.Context,
	albumTitle string, artist *string,
	dbalbumID *uint,
	cfgp *config.MediaTypeConfig,
	listid int,
	data *config.MediaDataConfig,
	_ string,
) {
	isVariousArtists := IsVariousArtists(*artist)

	if isVariousArtists {
		// Artist discovery for "Various Artists" would import unrelated compilations.
		if !data.DiscoverSeriesAlbums {
			return
		}

		releaseGroupID := database.Getdatarow[string](false,
			"SELECT musicbrainz_release_group_id FROM dbalbums WHERE id = ?",
			dbalbumID,
		)

		if releaseGroupID == "" {
			return
		}

		// If a series name is known and other albums in the series are already in the DB,
		// discovery was already triggered for this series — skip to avoid redundant API calls.
		seriesName := database.Getdatarow[string](false,
			"SELECT series_name FROM dbalbums WHERE id = ?",
			dbalbumID,
		)
		if seriesName != "" {
			otherCount := database.Getdatarow[int](
				false,
				"SELECT COUNT(*) FROM dbalbums WHERE series_name = ? AND id != ?",
				&seriesName,
				dbalbumID,
			)
			if otherCount > 0 {
				logger.Logtype("debug", 1).
					Str("series", seriesName).
					Int("existing", otherCount).
					Msg("Series already discovered, skipping")

				return
			}
		}

		albumsAdded := DiscoverAndAddSeriesAlbums(
			ctx,
			releaseGroupID,
			albumTitle,
			cfgp,
			listid,
			data.AllowedReleaseTypes,
			data.MBMediaFormats,
		)
		if albumsAdded > 0 {
			logger.Logtype("info", 1).
				Str("series", albumTitle).
				Int("albums_added", albumsAdded).
				Msg("Added other albums in series")
		}
	} else if artist != nil && *artist != "" {
		// Only discover if this is the first album we have for this artist.
		// If the artist already has more than one album in the DB, discovery was already run.
		artistAlbumCount := database.Getdatarow[int](false,
			`SELECT COUNT(DISTINCT aa.dbalbum_id) FROM dbalbum_artists aa
			 JOIN dbartists ar ON ar.id = aa.dbartist_id
			 WHERE ar.name = ? COLLATE NOCASE`,
			artist,
		)
		if artistAlbumCount > 1 {
			logger.Logtype("debug", 1).
				Str("artist", *artist).
				Int("existing", artistAlbumCount).
				Msg("Artist already has albums, skipping discovery")

			return
		}

		albumsAdded := DiscoverAndAddArtistAlbums(
			ctx,
			artist,
			cfgp,
			listid,
			50,
			data.AllowedReleaseTypes,
			data.MBMediaFormats,
		)
		if albumsAdded > 0 {
			logger.Logtype("info", 1).
				Str("artist", *artist).
				Int("albums_added", albumsAdded).
				Msg("Added other albums by artist")
		}
	}
}

// logParsedMetadata emits a debug log of all fields from a parsed folderMetadata struct.
// idKey/idValue carry the media-type-specific identifier (e.g. "asin"/"B001..." or
// "musicBrainzID"/"...").
func logParsedMetadata(folder string, meta folderMetadata, idKey, idValue string) {
	logger.Logtype("debug", 0).
		Str("folder", folder).
		Str("folderArtist", meta.FolderArtist).
		Str("folderAlbum", meta.FolderAlbum).
		Str("rawArtist", meta.RawArtist).
		Str("rawAlbum", meta.RawAlbum).
		Str("filenameArtist", meta.FilenameArtist).
		Str("filenameAlbum", meta.FilenameAlbum).
		Str("tagArtist", meta.TagArtist).
		Str("tagAlbumArtist", meta.TagAlbumArtist).
		Str("tagAlbum", meta.TagAlbum).
		Str("parentArtist", meta.ParentArtist).
		Str("parentAlbum", meta.ParentAlbum).
		Str("grandparentArtist", meta.GrandparentArtist).
		Bool("isDiscFolder", meta.IsDiscFolder).
		Str(idKey, idValue).
		Int("year", meta.Year).
		Msg("DEBUG: Parsed metadata from all sources")
}

// tryMusicFallbacks queries all configured fallback providers in priority order,
// collects every DB row they find or insert, and returns them as candidates for
// the normal scoring pipeline (albumMatchDistance → runMusicCandidatePasses →
// applyMusicRecommendation). Unlike the old approach, it does NOT stop at the
// first result and does NOT perform track matching itself.
func tryMusicFallbacks(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []*database.AlbumSearchResult {
	seenIDs := make(map[uint]bool)

	var candidates []*database.AlbumSearchResult

	addIDs := func(src string, ids []uint) {
		for idIndex := range ids {
			if ids[idIndex] == 0 || seenIDs[ids[idIndex]] {
				continue
			}

			seenIDs[ids[idIndex]] = true
			if c := database.FillAlbumResult(
				&database.AlbumSearchResult{ID: ids[idIndex]}, src,
			); c != nil &&
				c.ID > 0 {
				candidates = append(candidates, c)
			}
		}
	}

	sources := config.GetMusicMetaSourcePriority()
	for sourceIndex := range sources {
		source := sources[sourceIndex]
		switch source {
		case "lastfm":
			addIDs(source,
				tryMusicLastFMFallback(
					ctx,
					albumTitle,
					artist,
					localTotalMs,
					fileCount,
					data,
					folder,
				),
			)

		case "discogs":
			addIDs(source,
				tryMusicDiscogsFallback(
					ctx,
					albumTitle,
					artist,
					localTotalMs,
					fileCount,
					data,
					folder,
				),
			)

		case "deezer":
			addIDs(source,
				tryMusicDeezerFallback(
					ctx,
					albumTitle,
					artist,
					localTotalMs,
					fileCount,
					data,
					folder,
				),
			)

		case "theaudiodb":
			addIDs(source,
				tryMusicTheAudioDBFallback(
					ctx,
					albumTitle,
					artist,
					localTotalMs,
					fileCount,
					data,
					folder,
				),
			)

		case "itunes":
			addIDs(source,
				tryMusicItunesFallback(
					ctx,
					albumTitle,
					artist,
					localTotalMs,
					fileCount,
					data,
					folder,
				),
			)
		}
	}

	return candidates
}

// tryMusicLastFMFallback queries Last.fm for album info when the primary MusicBrainz
// lookup resulted in no_match or wrong_runtime. If Last.fm returns track data with a
// runtime close enough to the local files, it inserts a synthetic dbalbum+dbtracks row
// (no MusicBrainz ID) and performs track matching so the folder can be organised.
//
// Returns (dbID, expectedTracks, matchedTracks, true) on success; zero values on failure.
// tryMusicLastFMFallback queries Last.fm for album info.
// It finds/inserts all matching DB rows and returns their IDs.
// Track matching is handled by the caller via the normal scoring pipeline.
func tryMusicLastFMFallback(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []uint {
	lfm := providers.GetLastFM()
	if lfm == nil {
		return nil
	}

	release, err := lfm.GetAlbumInfo(ctx, *artist, *albumTitle, "")
	if err != nil || release == nil || len(release.Tracks) == 0 {
		return nil
	}

	// Track count must match file count exactly.
	if len(release.Tracks) != *fileCount {
		logger.Logtype("debug", 1).
			Str("folder", folder).
			Int("lfmTracks", len(release.Tracks)).
			Int("fileCount", *fileCount).
			Msg("Last.fm fallback: track count mismatch")

		return nil
	}

	// Compute total runtime from Last.fm tracks.
	var lfmTotalMs int64

	for trackIndex := range release.Tracks {
		lfmTotalMs += release.Tracks[trackIndex].Duration.Milliseconds()
	}

	// Runtime check when Last.fm returned durations.
	if !fallbackRuntimeWithinTolerance(
		lfmTotalMs,
		localTotalMs,
		*fileCount,
		data,
		folder,
		"lastfm",
	) {
		return nil
	}

	// Prefer the MusicBrainz ID returned by Last.fm for DB lookups.
	lfmMBID := release.MusicBrainzID
	slug := logger.StringToSlugCachedP(albumTitle)

	var existingID uint

	if lfmMBID != "" {
		// Last.fm's album.getInfo mbid is a MusicBrainz release ID (checked live:
		// it resolves under /release, 404s under /release-group). Older code
		// stored it as a release-group ID, so match either column.
		database.Scanrowsdyn(
			false,
			`SELECT id FROM dbalbums WHERE musicbrainz_release_id = ? OR musicbrainz_release_group_id = ?
			 ORDER BY (musicbrainz_release_id = ?) DESC LIMIT 1`,
			&existingID,
			&lfmMBID,
			&lfmMBID,
			&lfmMBID,
		)
	} else {
		database.Scanrowsdyn(false,
			`SELECT a.id FROM dbalbums a
			  JOIN dbalbum_artists aa ON aa.dbalbum_id = a.id
			  JOIN dbartists ar ON ar.id = aa.dbartist_id
			 WHERE (a.title = ? COLLATE NOCASE OR a.slug = ?)
			   AND ar.name = ? COLLATE NOCASE
			   AND (a.musicbrainz_release_id = '' OR a.musicbrainz_release_id IS NULL)
			 LIMIT 1`,
			&existingID, albumTitle, &slug, artist,
		)
	}

	if existingID == 0 {
		if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
			return nil
		}

		// Sequential track numbering — Last.fm sometimes numbers per-disc.
		existingID = insertSyntheticAlbum(
			ctx,
			&syntheticAlbum{
				title:          releaseTitleName(release.Title, albumTitle),
				mbReleaseID:    lfmMBID,
				totalRuntimeMs: lfmTotalMs,
			},
			release.Artists, artist, release.Tracks, true, fileCount, folder, "lastfm",
		)
		if existingID == 0 {
			return nil
		}
	}

	return []uint{existingID}
}

// tryMusicDiscogsFallback queries Discogs for album info.
// It finds/inserts all matching DB rows and returns their IDs.
// Track matching is handled by the caller via the normal scoring pipeline.
func tryMusicDiscogsFallback(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []uint {
	dg := providers.GetDiscogs()
	if dg == nil {
		return nil
	}

	query := logger.JoinStrings(*artist, " ", *albumTitle)

	results, err := dg.SearchReleases(ctx, query, 5)
	if err != nil || len(results) == 0 {
		return nil
	}

	var (
		ids         []uint
		masterIDStr string
		dgTotalMs   int64
		existingID  uint
	)

	// Validate every candidate and collect all that pass.

	for resultIndex := range results {
		release, fetchErr := dg.GetReleaseByID(ctx, results[resultIndex].DiscogsID)
		if fetchErr != nil || release == nil || len(release.Tracks) == 0 {
			continue
		}

		// Track count must match file count exactly.
		if len(release.Tracks) != *fileCount {
			logger.Logtype("debug", 1).
				Str("folder", folder).
				Int("dgTracks", len(release.Tracks)).
				Int("fileCount", *fileCount).
				Msg("Discogs fallback: track count mismatch")

			continue
		}

		// Runtime check — only when Discogs returned actual durations.
		dgTotalMs = 0
		for trackIndex := range release.Tracks {
			dgTotalMs += release.Tracks[trackIndex].Duration.Milliseconds()
		}

		if !fallbackRuntimeWithinTolerance(
			dgTotalMs,
			localTotalMs,
			*fileCount,
			data,
			folder,
			"discogs",
		) {
			continue
		}

		// Check if a DB entry already exists for this Discogs release / master.
		existingID = 0
		if release.DiscogsID != "" {
			database.Scanrowsdyn(
				false,
				`SELECT id FROM dbalbums WHERE discogs_release_id = ? LIMIT 1`,
				&existingID,
				&release.DiscogsID,
			)
		}

		if existingID == 0 && release.MasterID > 0 {
			masterIDStr = strconv.Itoa(release.MasterID)
			database.Scanrowsdyn(false,
				`SELECT id FROM dbalbums WHERE discogs_master_id = ? LIMIT 1`,
				&existingID,
				&masterIDStr,
			)
		}

		if existingID == 0 {
			// Only insert new content when the user has opted in via AddFound or AllowAlternativeReleases.
			if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
				continue
			}

			masterIDStr = ""
			if release.MasterID > 0 {
				masterIDStr = strconv.Itoa(release.MasterID)
			}

			existingID = insertSyntheticAlbum(
				ctx,
				&syntheticAlbum{
					title:            releaseTitleName(release.Title, albumTitle),
					discogsReleaseID: release.DiscogsID,
					discogsMasterID:  masterIDStr,
					year:             release.ReleaseYear,
					format:           release.Format,
					label:            release.Label,
					country:          release.Country,
					totalRuntimeMs:   dgTotalMs,
					coverURL:         release.CoverURL,
				},
				release.Artists, artist, release.Tracks, false, fileCount, folder, "discogs",
			)
			if existingID == 0 {
				continue
			}
		}

		ids = append(ids, existingID)
	}

	return ids
}

// tryMusicDeezerFallback queries Deezer for album info.
// It finds/inserts all matching DB rows and returns their IDs.
// Track matching is handled by the caller via the normal scoring pipeline.
func tryMusicDeezerFallback(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []uint {
	dz := providers.GetDeezer()
	if dz == nil {
		return nil
	}

	query := logger.JoinStrings(*artist, " ", *albumTitle)

	results, err := dz.SearchAlbums(ctx, query, 5)
	if err != nil || len(results) == 0 {
		return nil
	}

	var ids []uint

	for resultIndex := range results {
		if results[resultIndex].TrackCount != *fileCount {
			logger.Logtype("debug", 1).
				Str("folder", folder).
				Int("dzTracks", results[resultIndex].TrackCount).
				Int("fileCount", *fileCount).
				Msg("Deezer fallback: track count mismatch")

			continue
		}

		release, fetchErr := dz.GetAlbumByID(ctx, results[resultIndex].DeezerID)
		if fetchErr != nil || release == nil || len(release.Tracks) == 0 {
			continue
		}

		if len(release.Tracks) != *fileCount {
			continue
		}

		var dzTotalMs int64

		for trackIndex := range release.Tracks {
			dzTotalMs += release.Tracks[trackIndex].Duration.Milliseconds()
		}

		if !fallbackRuntimeWithinTolerance(
			dzTotalMs,
			localTotalMs,
			*fileCount,
			data,
			folder,
			"deezer",
		) {
			continue
		}

		// Check for existing DB entry by Deezer ID.
		deezerIDStr := release.DeezerID

		var existingID uint

		if deezerIDStr != "" {
			database.Scanrowsdyn(false,
				`SELECT id FROM dbalbums WHERE deezer_id = ? LIMIT 1`,
				&existingID, &deezerIDStr,
			)
		}

		if existingID == 0 {
			if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
				continue
			}

			existingID = insertSyntheticAlbum(
				ctx,
				&syntheticAlbum{
					title:          releaseTitleName(release.Title, albumTitle),
					upc:            release.Barcode,
					year:           release.ReleaseYear,
					label:          release.Label,
					totalRuntimeMs: dzTotalMs,
					coverURL:       release.CoverURL,
					deezerID:       deezerIDStr,
				},
				release.Artists, artist, release.Tracks, false, fileCount, folder, "deezer",
			)
			if existingID == 0 {
				continue
			}
		}

		ids = append(ids, existingID)
	}

	return ids
}

// tryMusicTheAudioDBFallback queries TheAudioDB for album info.
// It finds/inserts all matching DB rows and returns their IDs.
// Track matching is handled by the caller via the normal scoring pipeline.
func tryMusicTheAudioDBFallback(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []uint {
	tadb := providers.GetTheAudioDB()
	if tadb == nil {
		return nil
	}

	results, err := tadb.SearchAlbums(ctx, *artist, *albumTitle)
	if err != nil || len(results) == 0 {
		return nil
	}

	var ids []uint

	for resultIndex := range results {
		tadID := results[resultIndex].TheAudioDBID
		if tadID == "" {
			continue
		}

		release, fetchErr := tadb.GetTracksByAlbumID(ctx, tadID)
		if fetchErr != nil || release == nil || len(release.Tracks) == 0 {
			continue
		}

		if len(release.Tracks) != *fileCount {
			logger.Logtype("debug", 1).
				Str("folder", folder).
				Int("tadbTracks", len(release.Tracks)).
				Int("fileCount", *fileCount).
				Msg("TheAudioDB fallback: track count mismatch")

			continue
		}

		var tadbTotalMs int64

		for trackIndex := range release.Tracks {
			tadbTotalMs += release.Tracks[trackIndex].Duration.Milliseconds()
		}

		if !fallbackRuntimeWithinTolerance(
			tadbTotalMs,
			localTotalMs,
			*fileCount,
			data,
			folder,
			"theaudiodb",
		) {
			continue
		}

		// Check for existing DB entry by TheAudioDB ID.
		var existingID uint

		database.Scanrowsdyn(false,
			`SELECT id FROM dbalbums WHERE theaudiodb_id = ? LIMIT 1`,
			&existingID, &tadID,
		)

		if existingID == 0 {
			if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
				continue
			}

			existingID = insertSyntheticAlbum(
				ctx,
				&syntheticAlbum{
					title:          releaseTitleName(results[resultIndex].Title, albumTitle),
					year:           results[resultIndex].ReleaseYear,
					label:          results[resultIndex].Label,
					totalRuntimeMs: tadbTotalMs,
					coverURL:       results[resultIndex].CoverURL,
					theaudiodbID:   tadID,
				},
				release.Artists, artist, release.Tracks, false, fileCount, folder, "theaudiodb",
			)
			if existingID == 0 {
				continue
			}
		}

		ids = append(ids, existingID)
	}

	return ids
}

// tryMusicItunesFallback queries the iTunes Search API for album info.
// It finds/inserts all matching DB rows and returns their IDs.
// Track matching is handled by the caller via the normal scoring pipeline.
func tryMusicItunesFallback(
	ctx context.Context,
	albumTitle, artist *string,
	localTotalMs int64,
	fileCount *int,
	data *config.MediaDataConfig,
	folder string,
) []uint {
	it := providers.GetITunes()
	if it == nil {
		return nil
	}

	results, err := it.SearchAlbums(ctx, *artist, *albumTitle, 5)
	if err != nil || len(results) == 0 {
		return nil
	}

	var ids []uint

	for resultIndex := range results {
		itunesID := results[resultIndex].ITunesID
		if itunesID == 0 {
			continue
		}

		release, fetchErr := it.GetAlbumTracks(ctx, itunesID)
		if fetchErr != nil || release == nil || len(release.Tracks) == 0 {
			continue
		}

		// Use the actual track count from the lookup, not the search result metadata —
		// iTunes' trackCount in search can differ from the purchasable song count
		// (e.g. music videos counted separately, catalog inconsistencies).
		if len(release.Tracks) != *fileCount {
			logger.Logtype("debug", 1).
				Str("folder", folder).
				Int("itunesTracks", len(release.Tracks)).
				Int("fileCount", *fileCount).
				Msg("iTunes fallback: track count mismatch")

			continue
		}

		var itunessTotalMs int64

		for trackIndex := range release.Tracks {
			itunessTotalMs += release.Tracks[trackIndex].Duration.Milliseconds()
		}

		if !fallbackRuntimeWithinTolerance(
			itunessTotalMs,
			localTotalMs,
			*fileCount,
			data,
			folder,
			"itunes",
		) {
			continue
		}

		// Check for existing DB entry by iTunes collection ID.
		itunesIDStr := release.ITunesID

		var existingID uint

		if itunesIDStr != "" {
			database.Scanrowsdyn(false,
				`SELECT id FROM dbalbums WHERE itunes_id = ? LIMIT 1`,
				&existingID, &itunesIDStr,
			)
		}

		if existingID == 0 {
			if data == nil || (!data.AddFound && !data.AllowAlternativeReleases) {
				continue
			}

			existingID = insertSyntheticAlbum(
				ctx,
				&syntheticAlbum{
					title:          releaseTitleName(release.Title, albumTitle),
					year:           release.ReleaseYear,
					totalRuntimeMs: itunessTotalMs,
					coverURL:       release.CoverURL,
					itunesID:       itunesIDStr,
				},
				release.Artists, artist, release.Tracks, false, fileCount, folder, "itunes",
			)
			if existingID == 0 {
				continue
			}
		}

		ids = append(ids, existingID)
	}

	return ids
}

// buildMatchedTracksWithFallback builds a matched-tracks slice from LAP results.
// For each DB track left unmatched, it assigns the closest unused local file by
// track distance ("next-best" fallback).  isAudiobook controls whether
// trackDistance treats the content as an audiobook.
func buildMatchedTracksWithFallback(
	albumTracks []parser_v2.TrackInfo,
	dbTracks []database.DbtrackWithArtist,
	result []parser_v2.TrackInfo,
	matched, used []bool,
	isVA, isAudiobook bool,
	data *config.MediaDataConfig,
) []parser_v2.TrackInfo {
	var matchedTracks []parser_v2.TrackInfo

	for dbTrackIndex := range dbTracks {
		tr := result[dbTrackIndex]
		if !matched[dbTrackIndex] {
			bestDist := math.MaxFloat64

			bestK := -1
			for albumTrackIndex := range albumTracks {
				if used[albumTrackIndex] {
					continue
				}

				d := trackDistance(
					&albumTracks[albumTrackIndex],
					&dbTracks[dbTrackIndex],
					isVA,
					isAudiobook,
					data,
				)
				if d < bestDist {
					bestDist = d
					bestK = albumTrackIndex
				}
			}

			if bestK < 0 {
				continue
			}

			tr = albumTracks[bestK]
			used[bestK] = true
		}

		// Score the local file as found, before the DB values below overwrite
		// its title/number (which would make the title component always 0).
		trackDist := trackDistance(&tr, &dbTracks[dbTrackIndex], isVA, isAudiobook, data)

		if dbTracks[dbTrackIndex].TrackNumber > 0 {
			tr.TrackNumber = int(dbTracks[dbTrackIndex].TrackNumber)
		}

		if dbTracks[dbTrackIndex].DiscNumber > 0 {
			tr.DiscNumber = int(dbTracks[dbTrackIndex].DiscNumber)
		}

		if dbTracks[dbTrackIndex].Title != "" {
			tr.Title = dbTracks[dbTrackIndex].Title
		}

		if dbTracks[dbTrackIndex].RuntimeMs > 0 {
			tr.ExpectedRuntimeMS = dbTracks[dbTrackIndex].RuntimeMs
		}

		tr.TrackDist = trackDist
		matchedTracks = append(matchedTracks, tr)
	}

	return matchedTracks
}
