package parser_v2

import (
	"cmp"
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// VideoParser handles parsing of video filenames for movies and TV series.
// It maintains compatibility with the original parser package functionality.
type VideoParser struct {
	patterns     *videoPatterns
	patternStore *DBPatternStore // Database patterns (optional)
	isMovie      bool
	strictMode   bool
	useDBPattern bool // Whether to use database patterns
}

// videoPatterns contains compiled regex patterns for video parsing.
type videoPatterns struct {
	year              *regexp.Regexp
	imdb              *regexp.Regexp
	tvdb              *regexp.Regexp
	seasonEpisode     *regexp.Regexp
	seasonEpisodeAlt  *regexp.Regexp
	seasonEpisodeDate *regexp.Regexp
	episodeOnly       *regexp.Regexp
	resolution        *regexp.Regexp
	quality           *regexp.Regexp
	codec             *regexp.Regexp
	audio             *regexp.Regexp
	group             *regexp.Regexp
	extended          *regexp.Regexp
	proper            *regexp.Regexp
	repack            *regexp.Regexp
	remux             *regexp.Regexp
	hdr               *regexp.Regexp
	complete          *regexp.Regexp
	multiSeason       *regexp.Regexp
	language          *regexp.Regexp
}

// NewVideoParser creates a new VideoParser.
func NewVideoParser() *VideoParser {
	return &VideoParser{
		patterns:     compileVideoPatterns(),
		strictMode:   false,
		useDBPattern: true,
	}
}

// NewVideoParserWithPatternStore creates a new VideoParser that uses database patterns.
func NewVideoParserWithPatternStore(ps *DBPatternStore) *VideoParser {
	return &VideoParser{
		patterns:     compileVideoPatterns(),
		patternStore: ps,
		useDBPattern: true,
	}
}

// SetPatternStore sets the database pattern store for this parser.
func (vp *VideoParser) SetPatternStore(ps *DBPatternStore) {
	vp.patternStore = ps
	vp.useDBPattern = ps != nil && ps.IsLoaded()
}

// SetMovieMode sets the parser to expect movie files.
func (vp *VideoParser) SetMovieMode() {
	vp.isMovie = true
}

// SetSeriesMode sets the parser to expect TV series files.
func (vp *VideoParser) SetSeriesMode() {
	vp.isMovie = false
}

// SetStrictMode enables stricter pattern matching.
func (vp *VideoParser) SetStrictMode(strict bool) {
	vp.strictMode = strict
}

// Video pattern strings as constants so they can be used as cache keys.
const (
	reVideoYear = `(?:[\(\[]|\s|\.|_)((?:19|20)\d{2})(?:[\)\]]|\s|\.|_|$)`
	reVideoIMDB = `(?i)(?:imdb[:\s-]?)?tt\d{7,8}`
	reVideoTVDB = `(?i)tvdb[\s-]?(\d+)`
	// The bare NxNN alternative needs a non-digit on its left: without it,
	// "Movie.1920x1080" matched "20x108" and parsed as season 20 episode 108.
	// (?:^|[^0-9]) adds no capture group, so the group indices used by
	// extractEpisodeInfo stay the same.
	// The optional second episode (group 3) must carry its own "e" marker so a
	// trailing "-720p" is not read as an episode range; extractEpisodeInfo
	// additionally checks that it ends on a token boundary.
	reVideoSeasonEpisode     = `(?i)(?:s|season\s?)(\d{1,2}|(?:19|20)\d{2})[\s._-]*(?:e|episode\s?|x)(\d{1,3})(?:-?e(\d{1,3}))?|(?:^|[^0-9])(\d{1,2})x(\d{2,3})`
	reVideoSeasonEpisodeAlt  = `(?i)season\s*(\d{1,2})\s*episode\s*(\d{1,3})`
	reVideoSeasonEpisodeDate = `(\d{2,4})[\s._-](\d{2})[\s._-](\d{2})`
	// Both need token boundaries: unanchored, "Se7en" yielded episode 7 and the
	// "sd"/"hd"/"720p" alternatives matched inside words ("Wednesday",
	// "Wisdom") and numbers, truncating the title at that point.
	reVideoEpisodeOnly = `(?i)(?:^|[\s._\-\[\(])(?:e|ep|episode\s?)(\d{1,3})(?:$|[^0-9])`
	reVideoResolution  = `(?i)(?:^|[\s._\-\[\(])(\d{3,4}[pi]|8k|4k|uhd|hd|sd)(?:$|[\s._\-\]\)])`
	// "m1080p"/"m720p" are "mini" encodes: smaller files at the full
	// resolution. The "m" glued to the digits defeats every token-boundary
	// match, so without this they fell back to default_resolution and were
	// ranked (and grabbed) as SD, then rejected by the organizer once ffprobe
	// saw the real resolution.
	reVideoMiniResolution = `(?i)(^|[\s._\-\[\(])m(\d{3,4}p)`
	// Tokens must be whole words (delimited by a separator or string boundary) so
	// short source tags like "nf"/"ts"/"cam" can't match inside a title word
	// (for example "nf" inside the word "Unforgettable").
	reVideoQuality = `(?i)(?:^|[\s._-])(blu[\s-]?ray|bdrip|brrip|web[\s-]?dl|web[\s-]?rip|webrip|web|hdtv|dvd[\s-]?rip|dvd[\s-]?scr|hdcam|hdrip|hd[\s-]?ts|tele[\s-]?sync|ts|cam|r5|ppv[\s-]?rip|pdtv|dsr|sat[\s-]?rip|vod[\s-]?rip|amazon|amzn|nf|netflix|dsnp|disney\+?|hmax|hulu|atvp|atv\+?|pcok|peacock|hbo[\s-]?max|itunes)(?:[\s._-]|$)`
	// Whole tokens like reVideoQuality ("DD" is not taken from "Addams", "AVC"
	// not from a title word); audio may carry its channels ("DDP5.1").
	reVideoCodec       = `(?i)(?:^|[\s._\-\[\(])(x264|x\.264|h\.?264|avc|x265|x\.265|h\.?265|hevc|xvid|divx|av1|mpeg[\s-]?2|vc[\s-]?1)(?:[\s._\-\]\)]|$)`
	reVideoAudio       = `(?i)(?:^|[\s._\-\[\(])(dts[\s-]?hd[\s-]?ma|dts[\s-]?hd|dts[\s-]?x|dts|dolby[\s-]?atmos|atmos|truehd|ddp?\+?|dd[\s-]?5\.1|dd|eac[\s-]?3|ac[\s-]?3|aac[\s-]?2\.0|aac|flac|mp3|lpcm|pcm|opus|vorbis)(?:\d\.\d)?(?:[\s._\-\]\)]|$)`
	reVideoGroup       = `(?:-|\[)([a-zA-Z0-9]+)(?:\])?$`
	reVideoExtended    = `(?i)(?:[\[\(\s]|\.)(extended|uncut|unrated|directors?[\s._-]?cut|theatrical)(?:[\]\)\s]|\.)`
	reVideoProper      = `(?i)(?:[\[\(\s]|\.)(proper|real)(?:[\]\)\s]|\.)`
	reVideoRepack      = `(?i)(?:[\[\(\s]|\.)(repack|rerip)(?:[\]\)\s]|\.)`
	reVideoRemux       = `(?i)(remux)`
	reVideoHDR         = `(?i)(hdr10\+?|dolby[\s-]?vision|(?:^|[\s._-])dv(?:$|[\s._-])|hlg|hdr)`
	reVideoComplete    = `(?i)(?:[\[\(\s]|\.)(complete|full[\s._-]?series)(?:[\]\)\s]|\.)`
	reVideoMultiSeason = `(?i)s(\d{1,2})[\s._-]*[-–][\s._-]*s(\d{1,2})`
	reVideoLanguage    = `(?i)[\s._](german|deutsch|french|francais|spanish|espanol|italiano|portuguese|portuguese|russian|japanese|korean|chinese|mandarin|hindi|arabic|dutch|polish|swedish|norwegian|danish|finnish|turkish|greek|hebrew|czech|hungarian|romanian|thai|vietnamese|indonesian|malay|tagalog|multi|dual[\s._-]?audio|dubbed|subbed|subs?)[\s._](?:(?:19|20)\d{2}[\s._]|$)`
)

var (
	sharedVideoPatterns    *videoPatterns
	sharedVideoPatternOnce sync.Once
)

// compileVideoPatterns returns the shared video pattern set.
// The struct is built once and reused; the individual regexps inside are
// already cached by the database package, so this eliminates the per-call
// struct allocation that showed up in heap profiles.
func compileVideoPatterns() *videoPatterns {
	sharedVideoPatternOnce.Do(func() {
		sharedVideoPatterns = &videoPatterns{
			year:              database.GetCachedRegexp(reVideoYear),
			imdb:              database.GetCachedRegexp(reVideoIMDB),
			tvdb:              database.GetCachedRegexp(reVideoTVDB),
			seasonEpisode:     database.GetCachedRegexp(reVideoSeasonEpisode),
			seasonEpisodeAlt:  database.GetCachedRegexp(reVideoSeasonEpisodeAlt),
			seasonEpisodeDate: database.GetCachedRegexp(reVideoSeasonEpisodeDate),
			episodeOnly:       database.GetCachedRegexp(reVideoEpisodeOnly),
			resolution:        database.GetCachedRegexp(reVideoResolution),
			quality:           database.GetCachedRegexp(reVideoQuality),
			codec:             database.GetCachedRegexp(reVideoCodec),
			audio:             database.GetCachedRegexp(reVideoAudio),
			group:             database.GetCachedRegexp(reVideoGroup),
			extended:          database.GetCachedRegexp(reVideoExtended),
			proper:            database.GetCachedRegexp(reVideoProper),
			repack:            database.GetCachedRegexp(reVideoRepack),
			remux:             database.GetCachedRegexp(reVideoRemux),
			hdr:               database.GetCachedRegexp(reVideoHDR),
			complete:          database.GetCachedRegexp(reVideoComplete),
			multiSeason:       database.GetCachedRegexp(reVideoMultiSeason),
			language:          database.GetCachedRegexp(reVideoLanguage),
		}
	})

	return sharedVideoPatterns
}

// Parse parses a video filename and returns extracted information.
func (vp *VideoParser) Parse(filename string) *VideoParseResult {
	result := &VideoParseResult{
		ParseResult: ParseResult{
			SourceFile: filename,
		},
	}

	// Get extension and base name - only strip if it's a valid video extension
	ext := filepath.Ext(filename)

	name := filename
	if IsVideoExtension(ext) {
		name = strings.TrimSuffix(filename, ext)
	}

	// Replace common separators with spaces for parsing
	cleanName := strings.ReplaceAll(name, ".", " ")

	cleanName = strings.ReplaceAll(cleanName, "_", " ")

	// Preserve original for pattern matching
	originalName := name

	// Extract IMDB ID first
	if loc := vp.patterns.imdb.FindStringSubmatchIndex(originalName); len(loc) > 0 {
		result.Imdb = normalizeIMDB(originalName[loc[0]:loc[1]])
	}

	// Extract TVDB ID
	if loc := vp.patterns.tvdb.FindStringSubmatchIndex(originalName); len(loc) > 2 {
		result.Tvdb = originalName[loc[2]:loc[3]]
	}

	// Detect media type and extract season/episode info
	result.MediaType = vp.detectMediaType(originalName, result)

	// Extract year
	if year, _ := vp.selectYear(originalName); year > 0 {
		result.Year = year
	}

	// Extract quality attributes
	vp.extractQualityInfo(originalName, result)

	// Extract release group
	if loc := vp.patterns.group.FindStringSubmatchIndex(originalName); len(loc) > 2 {
		result.ReleaseGroup = originalName[loc[2]:loc[3]]
	}

	// Extract title
	result.Title = vp.extractTitle(cleanName, result)

	// Set quality IDs if database available
	result.ResolutionID = Gettypeids(result.Resolution, database.DBConnect.GetresolutionsIn)
	result.QualityID = Gettypeids(result.Quality, database.DBConnect.GetqualitiesIn)
	result.CodecID = Gettypeids(result.Codec, database.DBConnect.GetcodecsIn)
	result.AudioID = Gettypeids(result.Audio, database.DBConnect.GetaudiosIn)

	// Calculate confidence
	result.Confidence = vp.calculateConfidence(result)

	return result
}

// ParseWithPath parses a video file with its full path for additional context.
func (vp *VideoParser) ParseWithPath(fullpath string) *VideoParseResult {
	filename := filepath.Base(fullpath)
	result := vp.Parse(filename)

	result.SourcePath = fullpath

	// Try to extract additional info from parent directory
	dir := filepath.Dir(fullpath)
	parentDir := filepath.Base(dir)

	// If we didn't find a year, check parent directory
	if result.Year == 0 {
		if loc := vp.patterns.year.FindStringSubmatchIndex(parentDir); len(loc) > 2 {
			result.Year = parseInt(parentDir[loc[2]:loc[3]])
		}
	}

	// For series, parent directory might be series name
	if result.MediaType == MediaTypeSeries {
		if result.Title == "" || len(result.Title) < len(parentDir) {
			// Clean parent directory name
			dirName := strings.ReplaceAll(parentDir, ".", " ")

			dirName = strings.ReplaceAll(dirName, "_", " ")

			// Remove year if present
			if loc := vp.patterns.year.FindStringSubmatchIndex(dirName); len(loc) > 0 {
				dirName = strings.Replace(dirName, dirName[loc[0]:loc[1]], "", 1)
			}

			cleaned := cleanTitle(dirName)
			if len(cleaned) > len(result.Title) {
				result.Title = cleaned
			}
		}
	}

	return result
}

// ParseFile parses a video file and returns parsed information.
// It retrieves a ParseInfo object from the pool, populates it with parsed data,
// and returns the populated ParseInfo.
//
// Parameters:
//   - videofile: the path to the video file to be parsed
//   - usepath: whether to use the file path in parsing
//   - usefolder: whether to use the folder name in parsing
//   - cfgp: pointer to MediaTypeConfig containing parsing configuration
//   - listid: the ID of the list associated with this parse operation
//
// Returns:
//   - a pointer to database.ParseInfo containing the parsed video file information
func ParseFile(
	videofile string,
	usepath, usefolder bool,
	cfgp *config.MediaTypeConfig,
	listid int,
) *database.ParseInfo {
	m := database.PLParseInfo.Get()
	ParseFileP(videofile, usepath, usefolder, cfgp, listid, m)

	return m
}

// ParseFileP parses a video file to extract metadata, populating an existing ParseInfo struct.
// This is a drop-in replacement for parser.ParseFileP with the same signature.
// It accepts the video file path, booleans to determine parsing behavior,
// a media type config, list ID, and existing ParseInfo to populate.
func ParseFileP(
	videofile string,
	usepath, usefolder bool,
	cfgp *config.MediaTypeConfig,
	listid int,
	m *database.ParseInfo,
) {
	if m == nil {
		return
	}

	// Handle audiobooks specially - they need ASIN from folder path
	if cfgp != nil && cfgp.IsType == config.MediaTypeAudiobook {
		parseAudiobookFileToParseInfo(videofile, usepath, usefolder, cfgp, listid, m)

		return
	}

	// Handle books specially
	if cfgp != nil && cfgp.IsType == config.MediaTypeBook {
		parseBookFileToParseInfo(videofile, usepath, usefolder, cfgp, listid, m)

		return
	}

	// Comics: the series and number of the name, as their title ("Saga #12"),
	// so a release fits only the comic of its number.
	if cfgp != nil && cfgp.IsType == config.MediaTypeComic {
		parseComicFileToParseInfo(videofile, usepath, listid, m)

		return
	}

	// Handle music specially
	if cfgp != nil && cfgp.IsType == config.MediaTypeMusic {
		parseMusicFileToParseInfo(videofile, usepath, usefolder, cfgp, listid, m)

		return
	}

	filename := videofile
	if usepath {
		filename = filepath.Base(videofile)
	}

	// Parse the filename
	parseFileToParseInfo(filename, false, cfgp, listid, m)

	// If quality and resolution are already set, we're done
	if m.Quality != "" && m.Resolution != "" {
		return
	}

	// Try folder name if enabled
	if usefolder && usepath {
		parseFileToParseInfo(filepath.Base(filepath.Dir(videofile)), true, cfgp, listid, m)
	}
}

// parseAudiobookFileToParseInfo parses an audiobook file to extract metadata.
// It extracts ASIN from folder paths and uses AudiobookParser for proper parsing.
func parseAudiobookFileToParseInfo(
	filepath_ string,
	usepath, usefolder bool,
	_ *config.MediaTypeConfig,
	listid int,
	m *database.ParseInfo,
) {
	m.ListID = listid

	filename := filepath_
	if usepath {
		filename = filepath.Base(filepath_)
	}

	m.File = filename

	// Create audiobook parser
	ap := NewAudiobookParser()

	// Parse the filename
	result := ap.Parse(filename)

	// If usefolder and usepath, also parse the folder name for additional info
	if usefolder && usepath {
		dirPath := filepath.Dir(filepath_)
		dirName := filepath.Base(dirPath)
		dirResult := ap.Parse(dirName)

		// Merge directory info (prefer directory for ASIN and title if filename lacks them)
		if dirResult.ASIN != "" && result.ASIN == "" {
			result.ASIN = dirResult.ASIN
		}

		if dirResult.Title != "" &&
			(result.Title == "" || len(dirResult.Title) > len(result.Title)) {
			result.Title = dirResult.Title
		}

		if dirResult.Author != "" && result.Author == "" {
			result.Author = dirResult.Author
		}

		if dirResult.Series != "" && result.Series == "" {
			result.Series = dirResult.Series
			result.SeriesPosition = dirResult.SeriesPosition
		}

		// Also check parent directories for ASIN (audiobooks often have ASIN in folder name) //nolint:gosec // safe: value within target type range
		if result.ASIN == "" {
			result.ASIN = extractASINFromPath(filepath_)
		}
	}

	// Populate ParseInfo from AudiobookParseResult
	m.Title = result.Title
	m.Artist = result.Author

	m.ASIN = result.ASIN
	if result.Year > 0 {
		m.Year = uint16(result.Year)
	}

	m.AudioBitrate = result.Bitrate
	m.AudioSampleRate = result.SampleRate

	// A release name has no extension; its format is a tag ("[M4B]", "MP3").
	m.AudioFormat = result.Format
	if m.AudioFormat == "" {
		m.AudioFormat = audioFormatTag(filename)
	}
}

// audioFormatTag returns the first audio format named as a word in name,
// lower case, or "".
func audioFormatTag(name string) string {
	loc := database.GetCachedRegexp(reAudioFormatTag).FindStringSubmatchIndex(name)
	if len(loc) < 4 {
		return ""
	}

	return strings.ToLower(name[loc[2]:loc[3]])
}

// extractASINFromPath attempts to extract ASIN from an audiobook folder path.
// ASINs are 10-character alphanumeric codes starting with 'B' (for Audible).
func extractASINFromPath(folderPath string) string {
	// Split path into parts (handle both Unix and Windows paths)
	var parts []string

	if strings.Contains(folderPath, "/") {
		parts = strings.Split(folderPath, "/")
	} else {
		parts = strings.Split(folderPath, "\\")
	}

	// Check each path component for ASIN (starting from the end)
	for _, part := range slices.Backward(parts) {
		if asin := extractASINFromString(part); asin != "" {
			return asin
		}
	}

	return ""
}

// parseBookFileToParseInfo parses a book file to extract metadata.
func parseBookFileToParseInfo(
	filepath_ string,
	usepath, usefolder bool,
	_ *config.MediaTypeConfig,
	listid int,
	m *database.ParseInfo,
) {
	m.ListID = listid

	filename := filepath_
	if usepath {
		filename = filepath.Base(filepath_)
	}

	m.File = filename

	// Create book parser
	bp := NewBookParser()

	// Parse the filename
	result := bp.Parse(filename)

	// If usefolder and usepath, also parse the folder name for additional info
	if usefolder && usepath {
		dirPath := filepath.Dir(filepath_)
		dirName := filepath.Base(dirPath)
		dirResult := bp.Parse(dirName)

		// Merge directory info
		if dirResult.ISBN13 != "" && result.ISBN13 == "" {
			result.ISBN13 = dirResult.ISBN13
		}

		if dirResult.ISBN10 != "" && result.ISBN10 == "" {
			result.ISBN10 = dirResult.ISBN10
		}

		if dirResult.ASIN != "" && result.ASIN == "" {
			result.ASIN = dirResult.ASIN
		}

		if dirResult.Title != "" &&
			(result.Title == "" || len(dirResult.Title) > len(result.Title)) {
			result.Title = dirResult.Title
		}

		if dirResult.Author != "" && result.Author == "" {
			result.Author = dirResult.Author
		}

		if dirResult.Format != "" && result.Format == "" {
			result.Format = dirResult.Format
		}

		result.IsRetail = result.IsRetail || dirResult.IsRetail
		result.Proper = result.Proper || dirResult.Proper
		result.Repack = result.Repack || dirResult.Repack
	}

	// Populate ParseInfo from BookParseResult //nolint:gosec // safe: value within target type range
	m.Title = result.Title
	m.Artist = result.Author

	// The book scorer (parser.GetPriorityMapQualBook) ranks on these.
	m.Quality = result.Format
	m.Retail = result.IsRetail
	m.Proper = result.Proper
	m.Repack = result.Repack

	m.ASIN = result.ASIN
	if result.ISBN13 != "" {
		m.ISBN = result.ISBN13
	} else if result.ISBN10 != "" {
		m.ISBN = result.ISBN10
	}

	if result.Year > 0 {
		m.Year = uint16(result.Year)
	}
}

// parseComicFileToParseInfo parses a comic file or release name: its title
// is the series with the number, its quality the format (CBZ, CBR, ...).
func parseComicFileToParseInfo(path string, usepath bool, listid int, m *database.ParseInfo) {
	m.ListID = listid

	name := path
	if usepath {
		name = filepath.Base(path)
	}

	m.File = name

	n := comics.ParseName(name)

	m.Title = comics.ComicTitle(n.Title, n.Number, n.Unit)

	if n.Year > 0 {
		m.Year = uint16(n.Year) // a year
	}

	// A file (not a release name) tagged with ComicInfo.xml is what its tags
	// say; with a Comic Vine issue id it is that comic.
	if usepath {
		comicInfoToParseInfo(path, n, m)
	}

	// The format: the extension, else a word of the release name.
	m.Quality = strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")

	if _, ok := comics.Extensions[logger.JoinStrings(".", m.Quality)]; ok {
		return
	}

	m.Quality = ""

	items := []string{"cbz", "cbr", "cb7", "pdf", "epub"}
	for itemIndex := range items {
		f := items[itemIndex]
		if logger.ContainsI(name, f) {
			m.Quality = f

			break
		}
	}
}

// comicInfoToParseInfo takes series, number and year from the archive's
// ComicInfo.xml, and the comic of its Comic Vine issue id.
func comicInfoToParseInfo(path string, n comics.Name, m *database.ParseInfo) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cbz", ".cbr", ".cb7", ".zip", ".rar", ".7z":
	default:
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ci, err := comics.ReadComicInfo(ctx, path)
	if err != nil || ci.Series == "" {
		return
	}

	number := comics.NormNumber(ci.Number)

	unit := "issue"
	if n.Unit != "" && n.Number == number {
		unit = n.Unit // the name says volume or chapter
	}

	m.Title = comics.ComicTitle(ci.Series, number, unit)
	m.ComicInfo = true

	if year := cmp.Or(ci.Year, ci.VolumeYear()); year > 0 {
		m.Year = uint16(year) // a year
	}

	if id := database.FindDbcomicByComicvine(new(ci.ComicVineIssueID())); id != 0 {
		m.DbcomicID = id
	}
}

// parseMusicFileToParseInfo parses a music file to extract metadata.
// For NZB titles like "Alabama Shakes - At The Loveless Barn (2014) FLAC",
// this uses ParseAlbumTitle to properly extract artist, album, year, and format.
func parseMusicFileToParseInfo(
	filepath_ string,
	usepath, usefolder bool,
	_ *config.MediaTypeConfig,
	listid int,
	m *database.ParseInfo,
) {
	m.ListID = listid

	filename := filepath_
	if usepath {
		filename = filepath.Base(filepath_)
	}

	m.File = filename

	// Create music parser
	mp := NewMusicParser()

	// Parse the filename as an album title (handles "Artist - Album (Year) Format" patterns)
	result := mp.ParseAlbumTitle(filename)

	// If usefolder and usepath, also parse the folder name for additional info
	if usefolder && usepath {
		dirPath := filepath.Dir(filepath_)
		dirName := filepath.Base(dirPath)
		dirResult := mp.ParseAlbumTitle(dirName)

		// Merge directory info (folder often has album/artist info)
		if dirResult.Album != "" && result.Album == "" {
			result.Album = dirResult.Album
		}

		if dirResult.Artist != "" && result.Artist == "" {
			result.Artist = dirResult.Artist
		}

		if dirResult.Year > 0 && result.Year == 0 {
			result.Year = dirResult.Year
		}

		if dirResult.MusicBrainzReleaseID != "" && result.MusicBrainzReleaseID == "" {
			result.MusicBrainzReleaseID = dirResult.MusicBrainzReleaseID
		}

		if dirResult.UPC != "" && result.UPC == "" {
			result.UPC = dirResult.UPC
		}
	}

	// Populate ParseInfo from MusicParseResult
	m.Title = result.Album
	m.Artist = result.Artist

	if result.Year > 0 {
		m.Year = uint16(result.Year)
	}

	// Set MusicBrainz ID and UPC if parsed
	m.MusicBrainzID = result.MusicBrainzReleaseID
	m.UPC = result.UPC

	m.AudioBitrate = result.Bitrate
	m.AudioFormat = result.Format
	m.AudioBitDepth = result.BitDepth
	m.AudioSampleRate = result.SampleRate
}

// parseFileToParseInfo parses a filename and populates a ParseInfo struct.
// If onlyIfEmpty is true, only empty fields will be populated.
func parseFileToParseInfo(
	filename string,
	onlyIfEmpty bool,
	_ *config.MediaTypeConfig,
	listid int,
	m *database.ParseInfo,
) {
	m.ListID = listid
	if !onlyIfEmpty || m.File == "" {
		m.File = filename
	}

	ps := GetPatternStore()
	ps.LoadDBPatterns()

	// Parse using VideoParser
	vp := NewVideoParserWithPatternStore(ps)

	// Get extension and base name - only strip if it's a valid video
	// extension, matching Parse() above. This is also called with a folder
	// name (not a real filename) via ParseFileP's usefolder path
	// (filepath.Base(filepath.Dir(videofile))), where filepath.Ext would
	// otherwise grab trailing dotted content (e.g. ".x264-GROUP" or a bare
	// year like ".2020") and strip real title/year/codec data before the
	// rest of this function ever sees it.
	ext := filepath.Ext(filename)

	name := filename
	if IsVideoExtension(ext) {
		name = strings.TrimSuffix(filename, ext)
	}

	// Replace common separators with spaces for parsing
	cleanName := strings.ReplaceAll(name, ".", " ")

	cleanName = strings.ReplaceAll(cleanName, "_", " ")

	// Preserve original for pattern matching
	originalName := name

	// Extract IMDB ID
	if !onlyIfEmpty || m.Imdb == "" {
		if loc := vp.patterns.imdb.FindStringSubmatchIndex(originalName); len(loc) > 0 {
			m.Imdb = normalizeIMDB(originalName[loc[0]:loc[1]])
		}
	}

	// Extract TVDB ID
	if !onlyIfEmpty || m.Tvdb == "" {
		if loc := vp.patterns.tvdb.FindStringSubmatchIndex(originalName); len(loc) > 2 {
			m.Tvdb = originalName[loc[2]:loc[3]]
		}
	}

	// Extract season/episode info
	if !onlyIfEmpty || (m.Season == 0 && m.Episode == 0) {
		extractEpisodeInfo(vp, originalName, m)
	}

	// Extract year
	if !onlyIfEmpty || m.Year == 0 {
		if year, _ := vp.selectYear(originalName); year > 0 {
			m.Year = uint16(year)
		}
	}

	// Extract quality attributes using database patterns if available
	extractQualityToParseInfo(vp, originalName, m, onlyIfEmpty)

	// Extract title
	if onlyIfEmpty && m.Title != "" {
		return
	}

	// Build a temporary result to use extractTitle
	tempResult := &VideoParseResult{
		Season:     m.Season,
		Episode:    m.Episode,
		Identifier: m.Identifier,
	}

	tempResult.Year = int(m.Year)
	m.Title = vp.extractTitle(cleanName, tempResult)
}

// extractEpisodeInfo extracts season/episode information from a filename.
func extractEpisodeInfo(vp *VideoParser, name string, m *database.ParseInfo) {
	// Check for season/episode pattern
	if loc := vp.patterns.seasonEpisode.FindStringSubmatchIndex(name); len(loc) > 0 {
		if loc[2] != -1 && loc[4] != -1 {
			// Standard SxxExx format
			m.SeasonStr = name[loc[2]:loc[3]]
			m.EpisodeStr = name[loc[4]:loc[5]]
			m.Season = parseInt(m.SeasonStr)
			m.Episode = parseInt(m.EpisodeStr)
			m.Identifier = formatIdentifier(m.Season, m.Episode)

			m.Identifier = logger.JoinStrings(
				m.Identifier,
				multiEpisodeSuffix(name, loc[5], m.Episode),
			)
		} else if len(loc) > 10 && loc[8] != -1 && loc[10] != -1 {
			// NxNN format
			m.SeasonStr = name[loc[8]:loc[9]]
			m.EpisodeStr = name[loc[10]:loc[11]]
			m.Season = parseInt(m.SeasonStr)
			m.Episode = parseInt(m.EpisodeStr)
			m.Identifier = formatIdentifier(m.Season, m.Episode)
		}

		return
	}

	// Check alternative format
	if loc := vp.patterns.seasonEpisodeAlt.FindStringSubmatchIndex(name); len(loc) > 4 {
		m.SeasonStr = name[loc[2]:loc[3]]
		m.EpisodeStr = name[loc[4]:loc[5]]
		m.Season = parseInt(m.SeasonStr)
		m.Episode = parseInt(m.EpisodeStr)
		m.Identifier = formatIdentifier(m.Season, m.Episode)

		return
	}

	// Check date-based episodes
	if loc := vp.patterns.seasonEpisodeDate.FindStringSubmatchIndex(name); len(loc) > 6 {
		year := name[loc[2]:loc[3]]
		month := name[loc[4]:loc[5]]
		day := name[loc[6]:loc[7]]

		m.Date = logger.JoinStrings(year, "-", month, "-", day)
		m.Identifier = m.Date

		return
	}

	// Check for episode-only pattern (e.g., "E02", "E643")
	loc := vp.patterns.episodeOnly.FindStringSubmatchIndex(name)
	if len(loc) <= 2 {
		return
	}

	epStr := name[loc[2]:loc[3]]
	epNum := parseInt(epStr)

	m.Episode = epNum
	m.EpisodeStr = epStr
	// Only populate AbsoluteEpisode when no season was found
	if m.Season == 0 {
		m.AbsoluteEpisode = epNum
	}
}

// multiEpisodeSuffix reads the additional episodes that follow the first
// episode number of an SxxEyy match ("S01E01E02E03", "S01E01-E03") starting
// at pos, and returns them in identifier form ("E02E03", "-E03") so that
// database.ParseInfo.Getepisodestoimport and the searcher's episode check see
// every episode. Each further episode needs its own "E" marker, must end on a
// token boundary (or the next "E" marker) and must be higher than the previous
// one, so "S01E02-720p"
// or "S01E01x264" are not read as ranges.
func multiEpisodeSuffix(name string, pos, prev int) string {
	var suffix string

	for pos < len(name) {
		i := pos
		dash := false

		if name[i] == '-' {
			dash = true
			i++
		}

		bare := false
		if i >= len(name) || name[i]|0x20 != 'e' {
			// "S04E04-05": a dash followed directly by the end episode. Only
			// accepted when the number is a plausible range end below, so
			// "S01E02-720p" (a letter follows) and "-2019" (4 digits) don't match.
			if !dash || i >= len(name) || name[i] < '0' || name[i] > '9' {
				break
			}

			bare = true
		} else {
			i++
		}

		start := i
		for i < len(name) && i-start < 3 && name[i] >= '0' && name[i] <= '9' {
			i++
		}

		if i == start || (i < len(name) && isDigitOrLetter(name[i]) && name[i]|0x20 != 'e') {
			break
		}

		ep := parseInt(name[start:i])
		if ep <= prev || (bare && (ep > prev+50 || (i < len(name) && isDigitOrLetter(name[i])))) {
			break
		}

		if dash {
			suffix = logger.JoinStrings(suffix, "-")
		}

		if bare {
			suffix = logger.JoinStrings(suffix, padInt(ep))
		} else {
			suffix = logger.JoinStrings(suffix, "E", padInt(ep))
		}

		prev = ep
		pos = i
	}

	return suffix
}

// matchDBField looks up a single pattern field (resolution/quality/codec/audio)
// in the database pattern store, trying the fast string match first and falling
// back to the configured regexes. Returns the matched name and its database ID.
func matchDBField(ps *DBPatternStore, name string, pt PatternType) (string, uint) {
	if n, _, _ := ps.MatchString(name, pt); n != "" {
		return n, ps.GetPatternID(n, pt)
	}

	if n, _, _, _ := ps.MatchRegex(name, pt); n != "" {
		return n, ps.GetPatternID(n, pt)
	}

	return "", 0
}

// extractQualityToParseInfo extracts quality info from a filename to ParseInfo.
//
// Resolution/quality/codec/audio are detected from the database-configured
// patterns (the same source as the legacy parser's GetresolutionsIn/
// GetqualitiesIn/GetcodecsIn/GetaudiosIn) when the pattern store is loaded, so
// config changes take effect without code edits. The hardcoded reVideo*
// regexes are used as a per-field fallback when the store is unavailable or
// has no match, so detection can never regress below the builtin coverage.
func extractQualityToParseInfo(
	vp *VideoParser,
	name string,
	m *database.ParseInfo,
	onlyIfEmpty bool,
) {
	useDB := vp.useDBPattern && vp.patternStore != nil

	// Resolution
	if !onlyIfEmpty || m.Resolution == "" {
		resName := stripMiniResolution(name)
		if useDB {
			if n, id := matchDBField(vp.patternStore, resName, PatternTypeResolution); n != "" {
				m.Resolution, m.ResolutionID = n, id
			}
		}

		if m.Resolution == "" {
			if loc := vp.patterns.resolution.FindStringSubmatchIndex(resName); len(loc) > 2 {
				m.Resolution = normalizeResolution(resName[loc[2]:loc[3]])
			}
		}
	}

	// Quality source
	if !onlyIfEmpty || m.Quality == "" {
		if useDB {
			if n, id := matchDBField(vp.patternStore, name, PatternTypeQuality); n != "" {
				m.Quality, m.QualityID = n, id
			}
		}

		if m.Quality == "" {
			if loc := vp.patterns.quality.FindStringSubmatchIndex(name); len(loc) > 2 {
				m.Quality = normalizeQuality(name[loc[2]:loc[3]])
			}
		}
	}

	// REMUX is a builtin high-quality indicator that overrides the source.
	if vp.patterns.remux.MatchString(name) {
		m.Quality = "REMUX"
	}

	// Codec
	if !onlyIfEmpty || m.Codec == "" {
		if useDB {
			if n, id := matchDBField(vp.patternStore, name, PatternTypeCodec); n != "" {
				m.Codec, m.CodecID = n, id
			}
		}

		if m.Codec == "" {
			if loc := vp.patterns.codec.FindStringSubmatchIndex(name); len(loc) > 2 {
				m.Codec = normalizeCodec(name[loc[2]:loc[3]])
			}
		}
	}

	// Audio
	if !onlyIfEmpty || m.Audio == "" {
		if useDB {
			if n, id := matchDBField(vp.patternStore, name, PatternTypeAudio); n != "" {
				m.Audio, m.AudioID = n, id
			}
		}

		if m.Audio == "" {
			if loc := vp.patterns.audio.FindStringSubmatchIndex(name); len(loc) > 2 {
				m.Audio = normalizeAudio(name[loc[2]:loc[3]])
			}
		}
	}

	// Extended/proper/repack are always builtin.
	if !onlyIfEmpty || !m.Extended {
		m.Extended = vp.patterns.extended.MatchString(name)
	}

	if !onlyIfEmpty || !m.Proper {
		m.Proper = vp.patterns.proper.MatchString(name)
	}

	if !onlyIfEmpty || !m.Repack {
		m.Repack = vp.patterns.repack.MatchString(name)
	}
}

// detectMediaType determines if content is movie or series and extracts episode info.
func (vp *VideoParser) detectMediaType(name string, result *VideoParseResult) MediaType {
	// Check for season/episode pattern
	if loc := vp.patterns.seasonEpisode.FindStringSubmatchIndex(name); len(loc) > 0 {
		// Pattern has two capture groups: standard S01E02 format OR NxNN format
		if loc[2] != -1 && loc[4] != -1 {
			// Standard SxxExx format
			result.Season = parseInt(name[loc[2]:loc[3]])
			result.Episode = parseInt(name[loc[4]:loc[5]])
		} else if len(loc) > 10 && loc[8] != -1 && loc[10] != -1 {
			// NxNN format (e.g., 1x01)
			result.Season = parseInt(name[loc[8]:loc[9]])
			result.Episode = parseInt(name[loc[10]:loc[11]])
		}

		if result.Season > 0 || result.Episode > 0 {
			result.Identifier = vp.buildIdentifier(result.Season, result.Episode)

			// Check for multi-episode
			if len(loc) > 6 && loc[6] != -1 {
				endEp := parseInt(name[loc[6]:loc[7]])
				if endEp > result.Episode {
					result.Identifier = vp.buildMultiIdentifier(
						result.Season,
						result.Episode,
						endEp,
					)
				}
			}

			return MediaTypeSeries
		}
	}

	// Check alternative pattern
	if loc := vp.patterns.seasonEpisodeAlt.FindStringSubmatchIndex(name); len(loc) > 4 {
		result.Season = parseInt(name[loc[2]:loc[3]])
		result.Episode = parseInt(name[loc[4]:loc[5]])
		result.Identifier = vp.buildIdentifier(result.Season, result.Episode)
		return MediaTypeSeries
	}

	// Check for date-based episode
	if loc := vp.patterns.seasonEpisodeDate.FindStringSubmatchIndex(name); len(loc) > 6 {
		result.Identifier = logger.JoinStrings(
			name[loc[2]:loc[3]],
			"-",
			name[loc[4]:loc[5]],
			"-",
			name[loc[6]:loc[7]],
		)

		return MediaTypeSeries
	}

	// Check for TVDB ID (strong series indicator)
	if result.Tvdb != "" {
		return MediaTypeSeries
	}

	// Check for multi-season indicator
	if vp.patterns.multiSeason.MatchString(name) {
		return MediaTypeSeries
	}

	// Check for complete series indicator
	if vp.patterns.complete.MatchString(name) {
		return MediaTypeSeries
	}

	// Check for episode-only pattern (less reliable)
	if loc := vp.patterns.episodeOnly.FindStringSubmatchIndex(name); len(loc) > 2 {
		epNum := parseInt(name[loc[2]:loc[3]])

		result.Episode = epNum
		// Only populate AbsoluteEpisode when no season was found
		if result.Season == 0 {
			result.AbsoluteEpisode = epNum
		}

		return MediaTypeSeries
	}

	// Default to movie if explicit mode set
	if vp.isMovie {
		return MediaTypeMovie
	}

	// Heuristics for detection when no clear indicators
	if result.Imdb != "" && strings.HasPrefix(result.Imdb, "tt") {
		return MediaTypeMovie // IMDB ID more common for movies
	}

	// Default based on no episode info
	return MediaTypeMovie
}

// extractQualityInfo extracts resolution, quality, codec, and audio information.
func (vp *VideoParser) extractQualityInfo(name string, result *VideoParseResult) {
	// Use database patterns if available, otherwise use hardcoded patterns
	if vp.useDBPattern && vp.patternStore != nil {
		vp.extractQualityInfoFromDB(name, result)
	} else {
		vp.extractQualityInfoBuiltin(name, result)
	}

	// Check for HDR (always use builtin pattern)
	if loc := vp.patterns.hdr.FindStringSubmatchIndex(name); len(loc) > 2 {
		hdr := normalizeHDR(name[loc[2]:loc[3]])
		if hdr != "" && result.Resolution != "" {
			result.Resolution = logger.JoinStrings(result.Resolution, " ", hdr)
		}
	}

	// Check for extended/proper/repack (always use builtin patterns)
	result.Extended = vp.patterns.extended.MatchString(name)
	result.Proper = vp.patterns.proper.MatchString(name)
	result.Repack = vp.patterns.repack.MatchString(name)
}

// extractQualityInfoBuiltin uses the hardcoded regex patterns.
func (vp *VideoParser) extractQualityInfoBuiltin(name string, result *VideoParseResult) {
	// Extract resolution
	resName := stripMiniResolution(name)
	if loc := vp.patterns.resolution.FindStringSubmatchIndex(resName); len(loc) > 2 {
		result.Resolution = normalizeResolution(resName[loc[2]:loc[3]])
	}

	// Extract quality source
	if loc := vp.patterns.quality.FindStringSubmatchIndex(name); len(loc) > 2 {
		result.Quality = normalizeQuality(name[loc[2]:loc[3]])
	}

	// Check for REMUX (high quality indicator)
	if vp.patterns.remux.MatchString(name) {
		result.Quality = "REMUX"
	}

	// Extract codec
	if loc := vp.patterns.codec.FindStringSubmatchIndex(name); len(loc) > 2 {
		result.Codec = normalizeCodec(name[loc[2]:loc[3]])
	}

	// Extract audio
	if loc := vp.patterns.audio.FindStringSubmatchIndex(name); len(loc) > 2 {
		result.Audio = normalizeAudio(name[loc[2]:loc[3]])
	}
}

// extractQualityInfoFromDB uses the database patterns (similar to Parsegroup).
func (vp *VideoParser) extractQualityInfoFromDB(name string, result *VideoParseResult) {
	ps := vp.patternStore

	resInput := stripMiniResolution(name)

	// Try string matching first (fast path)
	if resName, _, _ := ps.MatchString(resInput, PatternTypeResolution); resName != "" {
		result.Resolution = resName
		result.ResolutionID = ps.GetPatternID(resName, PatternTypeResolution)
	}

	if qualName, _, _ := ps.MatchString(name, PatternTypeQuality); qualName != "" {
		result.Quality = qualName
		result.QualityID = ps.GetPatternID(qualName, PatternTypeQuality)
	}

	if codecName, _, _ := ps.MatchString(name, PatternTypeCodec); codecName != "" {
		result.Codec = codecName
		result.CodecID = ps.GetPatternID(codecName, PatternTypeCodec)
	}

	if audioName, _, _ := ps.MatchString(name, PatternTypeAudio); audioName != "" {
		result.Audio = audioName
		result.AudioID = ps.GetPatternID(audioName, PatternTypeAudio)
	}

	// Try regex matching for any empty fields
	if result.Resolution == "" {
		if resName, _, _, _ := ps.MatchRegex(resInput, PatternTypeResolution); resName != "" {
			result.Resolution = resName
			result.ResolutionID = ps.GetPatternID(resName, PatternTypeResolution)
		}
	}

	if result.Quality == "" {
		if qualName, _, _, _ := ps.MatchRegex(name, PatternTypeQuality); qualName != "" {
			result.Quality = qualName
			result.QualityID = ps.GetPatternID(qualName, PatternTypeQuality)
		}
	}

	if result.Codec == "" {
		if codecName, _, _, _ := ps.MatchRegex(name, PatternTypeCodec); codecName != "" {
			result.Codec = codecName
			result.CodecID = ps.GetPatternID(codecName, PatternTypeCodec)
		}
	}

	if result.Audio == "" {
		if audioName, _, _, _ := ps.MatchRegex(name, PatternTypeAudio); audioName != "" {
			result.Audio = audioName
			result.AudioID = ps.GetPatternID(audioName, PatternTypeAudio)
		}
	}

	// Check for REMUX
	if vp.patterns.remux.MatchString(name) {
		result.Quality = "REMUX"
	}
}

// selectYear picks the release year from name and returns it together with the
// start index of its match (the separator before it), or 0 and -1.
//
// Titles can contain year-like numbers ("Blade Runner 2049 (2017)",
// "Movie 1917 2019"), so the leftmost match is not reliable. Among the years
// that appear before the first non-title anchor (SxxEyy, resolution, codec),
// a bracketed year wins, otherwise the last one. When no year precedes an
// anchor, the first year found is used. A year at the very start of the name
// never matches the pattern (it needs a separator before it), so it stays part
// of the title ("2001.A.Space.Odyssey.1968").
func (vp *VideoParser) selectYear(name string) (int, int) {
	cutoff := len(name)
	items := []*regexp.Regexp{
		vp.patterns.seasonEpisode,
		vp.patterns.seasonEpisodeAlt,
		vp.patterns.resolution,
		vp.patterns.codec,
	}

	for itemIndex := range items {
		pattern := items[itemIndex]
		if loc := pattern.FindStringIndex(name); loc != nil && loc[0] < cutoff {
			cutoff = loc[0]
		}
	}

	firstYear, firstIdx := 0, -1
	lastYear, lastIdx := 0, -1
	bracketYear, bracketIdx := 0, -1

	// Matches are collected manually because adjacent years ("1917.2019")
	// share a separator, which FindAll would consume with the first match.
	for off := 0; off < len(name); {
		loc := vp.patterns.year.FindStringSubmatchIndex(name[off:])
		if len(loc) < 4 {
			break
		}

		start, yStart, yEnd := off+loc[0], off+loc[2], off+loc[3]
		year := parseInt(name[yStart:yEnd])

		if firstIdx == -1 {
			firstYear, firstIdx = year, start
		}

		if yStart < cutoff {
			lastYear, lastIdx = year, start
			if name[start] == '(' || name[start] == '[' {
				bracketYear, bracketIdx = year, start
			}
		}

		off = yEnd
	}

	switch {
	case bracketIdx != -1:
		return bracketYear, bracketIdx
	case lastIdx != -1:
		return lastYear, lastIdx
	default:
		return firstYear, firstIdx
	}
}

// extractTitle attempts to extract the title from the cleaned name.
func (vp *VideoParser) extractTitle(cleanName string, _ *VideoParseResult) string {
	// Structural anchors reliably mark the end of the title in standard naming:
	// the title comes before the season/episode marker, the year, the
	// resolution or a trailing language tag. These are checked first.
	// The language pattern only matches a language word immediately followed by
	// a year or end-of-string, so genuine title words ("The Italian Job") are
	// never treated as a boundary.
	anchorPatterns := []*regexp.Regexp{
		vp.patterns.seasonEpisode,
		vp.patterns.seasonEpisodeAlt,
		vp.patterns.seasonEpisodeDate,
		vp.patterns.episodeOnly,
		vp.patterns.resolution,
		vp.patterns.language,
	}

	minIdx := len(cleanName)
	if _, idx := vp.selectYear(cleanName); idx >= 0 {
		minIdx = idx
	}

	for anchorPatternIndex := range anchorPatterns {
		pattern := anchorPatterns[anchorPatternIndex]
		if loc := pattern.FindStringIndex(cleanName); loc != nil && loc[0] < minIdx {
			minIdx = loc[0]
		}
	}

	// The quality/source token is only used as a boundary when no structural
	// anchor was found. Otherwise a source word that is genuinely part of the
	// title (e.g. "Amazon" in "Love on the Amazon 2026") would wrongly truncate
	// the title before the year, since the quality pattern matches "amazon".
	if minIdx == len(cleanName) {
		if loc := vp.patterns.quality.FindStringIndex(cleanName); loc != nil && loc[0] < minIdx {
			minIdx = loc[0]
		}
	}

	title := cleanName
	if minIdx > 0 && minIdx < len(cleanName) {
		title = cleanName[:minIdx]
	}

	// Strip any remaining language codes from the title
	title = vp.patterns.language.ReplaceAllLiteralString(title, " ")

	return cleanTitle(title)
}

// buildIdentifier creates an episode identifier string.
func (*VideoParser) buildIdentifier(season, episode int) string {
	return formatIdentifier(season, episode)
}

// formatIdentifier creates an episode identifier string (e.g., "S01E05").
func formatIdentifier(season, episode int) string {
	return logger.JoinStrings("S", padInt(season), "E", padInt(episode))
}

// buildMultiIdentifier creates a multi-episode identifier string.
func (*VideoParser) buildMultiIdentifier(season, startEp, endEp int) string {
	return logger.JoinStrings("S", padInt(season), "E", padInt(startEp), "-E", padInt(endEp))
}

// calculateConfidence calculates the confidence score for the parse.
func (*VideoParser) calculateConfidence(result *VideoParseResult) float64 {
	var conf float64

	// Title is essential
	if result.Title != "" {
		conf += 0.25
	}

	// External identifiers are strong
	if result.Imdb != "" {
		conf += 0.2
	}

	if result.Tvdb != "" {
		conf += 0.15
	}

	// Year adds confidence
	if result.Year > 0 {
		conf += 0.1
	}

	// Quality info adds confidence
	if result.Resolution != "" {
		conf += 0.1
	}

	if result.Quality != "" {
		conf += 0.05
	}

	// For series, episode info is important
	if result.MediaType == MediaTypeSeries {
		if result.Season > 0 || result.Episode > 0 || result.Identifier != "" {
			conf += 0.15
		}
	}

	if conf > 1.0 {
		conf = 1.0
	}

	return conf
}

// normalizeIMDB normalizes an IMDB ID to the tt0000000 format.
func normalizeIMDB(imdb string) string {
	// Extract just the ttNNNNNNN part
	if loc := database.GetCachedRegexp(`(?i)(tt\d{7,8})`).
		FindStringSubmatchIndex(imdb); len(loc) > 2 {
		m := imdb[loc[2]:loc[3]]
		// Only the leading two bytes can differ in case ('t' vs 'T').
		// Digits that follow have no case, so check directly instead of strings.ToLower.
		if m[0] == 't' && m[1] == 't' {
			return m // already canonical, no allocation
		}

		return logger.JoinStrings("tt", m[2:])
	}

	return strings.ToLower(strings.TrimSpace(imdb))
}

// stripMiniResolution rewrites mini-encode tags ("m1080p") to the plain
// resolution ("1080p") so resolution matching sees them. The name is returned
// unchanged when it has no such tag.
func stripMiniResolution(name string) string {
	re := database.GetCachedRegexp(reVideoMiniResolution)
	if !re.MatchString(name) {
		return name
	}

	return re.ReplaceAllString(name, "${1}${2}")
}

// normalizeResolution normalizes resolution strings.
func normalizeResolution(res string) string {
	switch {
	case logger.ContainsI(res, "4320") || logger.ContainsI(res, "8k"):
		return "4320p"
	case logger.ContainsI(res, "2160") || logger.ContainsI(res, "4k") || logger.ContainsI(res, "uhd"):
		return "2160p"
	case logger.ContainsI(res, "1080"):
		return "1080p"
	case logger.ContainsI(res, "720"):
		return "720p"
	case logger.ContainsI(res, "576"):
		return "576p"
	case logger.ContainsI(res, "480"):
		return "480p"
	case logger.ContainsI(res, "sd"):
		return "SD"
	case logger.ContainsI(res, "hd"):
		return "HD"
	default:
		return strings.ToUpper(strings.TrimSpace(res))
	}
}

// normalizeQuality normalizes quality source strings.
func normalizeQuality(quality string) string {
	switch {
	case logger.ContainsI(quality, "bluray") || logger.ContainsI(quality, "blu-ray") ||
		logger.ContainsI(quality, "blu ray") || logger.ContainsI(quality, "blu_ray"):
		return "BluRay"
	case logger.ContainsI(quality, "bdrip") || logger.ContainsI(quality, "brrip"):
		return "BDRip"
	case logger.ContainsI(quality, "web-dl") || logger.ContainsI(quality, "webdl") ||
		logger.ContainsI(quality, "web dl") || logger.ContainsI(quality, "web_dl"):
		return "WEB-DL"
	case logger.ContainsI(quality, "webrip") || logger.ContainsI(quality, "web-rip") ||
		logger.ContainsI(quality, "web rip") || logger.ContainsI(quality, "web_rip"):
		return "WEBRip"
	case logger.ContainsI(quality, "hdtv"):
		return "HDTV"
	case logger.ContainsI(quality, "dvdrip") || logger.ContainsI(quality, "dvd-rip") ||
		logger.ContainsI(quality, "dvd rip") || logger.ContainsI(quality, "dvd_rip"):
		return "DVDRip"
	case logger.ContainsI(quality, "amzn") || logger.ContainsI(quality, "amazon"):
		return "AMZN"
	case logger.ContainsI(quality, "netflix") || logger.ContainsI(quality, "nf"):
		return "NF"
	case logger.ContainsI(quality, "dsnp") || logger.ContainsI(quality, "disney"):
		return "DSNP"
	case logger.ContainsI(quality, "hmax") || logger.ContainsI(quality, "hbo"):
		return "HMAX"
	default:
		q := strings.ToUpper(strings.TrimSpace(quality))

		q = strings.ReplaceAll(q, " ", "-")
		q = strings.ReplaceAll(q, "_", "-")

		return q
	}
}

// normalizeCodec normalizes codec strings.
func normalizeCodec(codec string) string {
	switch {
	case logger.ContainsI(codec, "x264") || logger.ContainsI(codec, "x.264") || logger.ContainsI(codec, "x 264") ||
		logger.ContainsI(
			codec,
			"h264",
		) || logger.ContainsI(codec, "h.264") || logger.ContainsI(codec, "h 264") ||
		logger.ContainsI(codec, "avc"):
		return "x264"
	case logger.ContainsI(codec, "x265") || logger.ContainsI(codec, "x.265") || logger.ContainsI(codec, "x 265") ||
		logger.ContainsI(
			codec,
			"h265",
		) || logger.ContainsI(codec, "h.265") || logger.ContainsI(codec, "h 265") ||
		logger.ContainsI(codec, "hevc"):
		return "x265"
	case logger.ContainsI(codec, "xvid"):
		return "XviD"
	case logger.ContainsI(codec, "divx"):
		return "DivX"
	case logger.ContainsI(codec, "av1"):
		return "AV1"
	default:
		c := strings.ToUpper(strings.TrimSpace(codec))

		c = strings.ReplaceAll(c, ".", "")
		c = strings.ReplaceAll(c, " ", "")

		return c
	}
}

// normalizeAudio normalizes audio codec strings.
func normalizeAudio(audio string) string {
	switch {
	case logger.ContainsI(audio, "dts-hd-ma") || logger.ContainsI(audio, "dtshdma") ||
		logger.ContainsI(audio, "dts hd ma") || logger.ContainsI(audio, "dts-hd ma") ||
		logger.ContainsI(audio, "dts hd-ma"):
		return "DTS-HD MA"
	case logger.ContainsI(audio, "dts-hd") || logger.ContainsI(audio, "dtshd") ||
		logger.ContainsI(audio, "dts hd"):
		return "DTS-HD"
	case logger.ContainsI(audio, "dts-x") || logger.ContainsI(audio, "dtsx") ||
		logger.ContainsI(audio, "dts x"):
		return "DTS:X"
	case logger.ContainsI(audio, "dts"):
		return "DTS"
	case logger.ContainsI(audio, "atmos"):
		return "Atmos"
	case logger.ContainsI(audio, "truehd"):
		return "TrueHD"
	case logger.ContainsI(audio, "dd+") || logger.ContainsI(audio, "ddp") || logger.ContainsI(audio, "eac3"):
		return "DD+"
	case logger.ContainsI(audio, "dd") || logger.ContainsI(audio, "ac3"):
		return "DD"
	case logger.ContainsI(audio, "aac"):
		return "AAC"
	case logger.ContainsI(audio, "flac"):
		return "FLAC"
	default:
		a := strings.ToUpper(strings.TrimSpace(audio))

		a = strings.ReplaceAll(a, " ", "-")
		return a
	}
}

// normalizeHDR normalizes HDR format strings.
func normalizeHDR(hdr string) string {
	switch {
	case logger.ContainsI(hdr, "hdr10+") || logger.ContainsI(hdr, "hdr10plus"):
		return "HDR10+"
	case logger.ContainsI(hdr, "hdr10"):
		return "HDR10"
	case logger.ContainsI(hdr, "dolby") || logger.ContainsI(hdr, "vision") ||
		strings.EqualFold(strings.Trim(strings.TrimSpace(hdr), "._- "), "DV"):
		return "DV"
	case logger.ContainsI(hdr, "hlg"):
		return "HLG"
	case logger.ContainsI(hdr, "hdr"):
		return "HDR"
	default:
		return strings.ToUpper(strings.Trim(strings.TrimSpace(hdr), "._- "))
	}
}

// padInt pads an integer to 2 digits with a leading zero.
func padInt(n int) string {
	if n >= 0 && n < 10 {
		return logger.JoinStrings("0", strconv.Itoa(n))
	}

	return strconv.Itoa(n)
}
