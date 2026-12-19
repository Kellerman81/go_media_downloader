package parser_v2

import (
	"os"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Parser is the unified parser that handles all media types.
type Parser struct {
	videoParser     *VideoParser
	bookParser      *BookParser
	audiobookParser *AudiobookParser
	musicParser     *MusicParser
	nzbPreprocessor *NZBPreprocessor

	// Configuration
	defaultVideoType    MediaType
	audiobookExtensions map[string]bool
}

// ParserConfig contains configuration options for the unified parser.
type ParserConfig struct {
	// DefaultVideoType is the default type when video type cannot be determined.
	DefaultVideoType MediaType
	// RuntimeMatcher provides custom runtime matching settings.
	RuntimeMatcher *RuntimeMatcher
}

// NewParser creates a new unified Parser with default configuration.
func NewParser() *Parser {
	return NewParserWithConfig(ParserConfig{})
}

// NewParserWithConfig creates a new unified Parser with custom configuration.
func NewParserWithConfig(cfg ParserConfig) *Parser {
	p := &Parser{
		videoParser:      NewVideoParser(),
		bookParser:       NewBookParser(),
		audiobookParser:  NewAudiobookParser(),
		musicParser:      NewMusicParser(),
		nzbPreprocessor:  NewNZBPreprocessor(),
		defaultVideoType: cfg.DefaultVideoType,
	}

	// Set runtime matcher if provided
	if cfg.RuntimeMatcher != nil {
		p.audiobookParser = NewAudiobookParserWithMatcher(cfg.RuntimeMatcher)
		p.musicParser = NewMusicParserWithMatcher(cfg.RuntimeMatcher)
	}

	// Build audiobook extensions map for quick lookup
	p.audiobookExtensions = make(map[string]bool)
	for audiobookExtensionIndex := range AudiobookExtensions {
		p.audiobookExtensions[AudiobookExtensions[audiobookExtensionIndex]] = true
	}

	return p
}

// UnifiedParseResult is a union type for all parser results.
type UnifiedParseResult struct {
	MediaType MediaType
	Video     *VideoParseResult
	Book      *BookParseResult
	Audiobook *AudiobookParseResult
	Music     *MusicParseResult
}

// GetTitle returns the title from whichever result is populated.
func (u *UnifiedParseResult) GetTitle() string {
	switch u.MediaType {
	case MediaTypeMovie, MediaTypeSeries:
		if u.Video != nil {
			return u.Video.Title
		}

	case MediaTypeBook:
		if u.Book != nil {
			return u.Book.Title
		}

	case MediaTypeAudiobook:
		if u.Audiobook != nil {
			return u.Audiobook.Title
		}

	case MediaTypeMusic:
		if u.Music != nil {
			return u.Music.Title
		}

	default:
		// MediaTypeUnknown: no title available
	}

	return ""
}

// GetYear returns the year from whichever result is populated.
func (u *UnifiedParseResult) GetYear() int {
	switch u.MediaType {
	case MediaTypeMovie, MediaTypeSeries:
		if u.Video != nil {
			return u.Video.Year
		}

	case MediaTypeBook:
		if u.Book != nil {
			return u.Book.Year
		}

	case MediaTypeAudiobook:
		if u.Audiobook != nil {
			return u.Audiobook.Year
		}

	case MediaTypeMusic:
		if u.Music != nil {
			return u.Music.Year
		}

	default:
		// MediaTypeUnknown: no year available
	}

	return 0
}

// GetConfidence returns the confidence from whichever result is populated.
func (u *UnifiedParseResult) GetConfidence() float64 {
	switch u.MediaType {
	case MediaTypeMovie, MediaTypeSeries:
		if u.Video != nil {
			return u.Video.Confidence
		}

	case MediaTypeBook:
		if u.Book != nil {
			return u.Book.Confidence
		}

	case MediaTypeAudiobook:
		if u.Audiobook != nil {
			return u.Audiobook.Confidence
		}

	case MediaTypeMusic:
		if u.Music != nil {
			return u.Music.Confidence
		}

	default:
		// MediaTypeUnknown: no confidence available
	}

	return 0
}

// Parse parses a file and auto-detects the media type based on extension.
// Automatically handles NZB/Usenet-style subject lines by preprocessing them first.
func (p *Parser) Parse(filename string) *UnifiedParseResult {
	// Preprocess NZB-style filenames
	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	ext := logger.FileExt(cleanFilename)

	result := &UnifiedParseResult{}

	switch {
	case IsVideoExtension(ext):
		result.Video = p.videoParser.Parse(cleanFilename)
		result.MediaType = result.Video.MediaType

	case IsBookExtension(ext):
		result.Book = p.bookParser.Parse(cleanFilename)
		result.MediaType = MediaTypeBook

	case p.isAudiobookFile(cleanFilename, ext):
		result.Audiobook = p.audiobookParser.Parse(cleanFilename)
		result.MediaType = MediaTypeAudiobook

	case IsAudioExtension(ext):
		result.Music = p.musicParser.Parse(cleanFilename)
		result.MediaType = MediaTypeMusic

	default:
		// Unknown type, try video parsing as fallback
		result.Video = p.videoParser.Parse(cleanFilename)
		result.MediaType = MediaTypeUnknown
	}

	return result
}

// ParseWithPath parses a file with its full path for additional context.
func (p *Parser) ParseWithPath(fullpath string) *UnifiedParseResult {
	filename := filepath.Base(fullpath)
	ext := logger.FileExt(filename)

	result := &UnifiedParseResult{}

	switch {
	case IsVideoExtension(ext):
		result.Video = p.videoParser.ParseWithPath(fullpath)
		result.MediaType = result.Video.MediaType

	case IsBookExtension(ext):
		result.Book = p.bookParser.ParseWithPath(fullpath)
		result.MediaType = MediaTypeBook

	case p.isAudiobookFile(filename, ext):
		result.Audiobook = p.audiobookParser.Parse(filename)
		result.Audiobook.SourcePath = fullpath
		result.MediaType = MediaTypeAudiobook

	case IsAudioExtension(ext):
		result.Music = p.musicParser.Parse(filename)
		result.MediaType = MediaTypeMusic

	default:
		result.Video = p.videoParser.ParseWithPath(fullpath)
		result.MediaType = MediaTypeUnknown
	}

	return result
}

// ParseAsType parses a file as a specific media type.
func (p *Parser) ParseAsType(filename string, mediaType MediaType) *UnifiedParseResult {
	result := &UnifiedParseResult{MediaType: mediaType}

	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	switch mediaType {
	case MediaTypeMovie:
		// Use a per-call parser - mutating the shared videoParser's mode would
		// leak into later Parse calls and race when the Parser is shared.
		vp := NewVideoParser()
		vp.SetMovieMode()

		result.Video = vp.Parse(cleanFilename)

	case MediaTypeSeries:
		vp := NewVideoParser()
		vp.SetSeriesMode()

		result.Video = vp.Parse(cleanFilename)

	case MediaTypeBook:
		result.Book = p.bookParser.Parse(cleanFilename)
	case MediaTypeAudiobook:
		result.Audiobook = p.audiobookParser.Parse(cleanFilename)
	case MediaTypeMusic:
		result.Music = p.musicParser.Parse(cleanFilename)
	default:
		return p.Parse(cleanFilename)
	}

	return result
}

// ParseVideo parses a file as a video (movie or series).
// Automatically handles NZB/Usenet-style subject lines.
func (p *Parser) ParseVideo(filename string) *VideoParseResult {
	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return p.videoParser.Parse(cleanFilename)
}

// ParseVideoPath parses a video file with full path.
func (p *Parser) ParseVideoPath(fullpath string) *VideoParseResult {
	return p.videoParser.ParseWithPath(fullpath)
}

// ParseMovie parses a file as a movie.
func (p *Parser) ParseMovie(filename string) *VideoParseResult {
	// Per-call parser - see ParseAsType for why the shared one isn't mutated.
	vp := NewVideoParser()
	vp.SetMovieMode()

	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return vp.Parse(cleanFilename)
}

// ParseSeries parses a file as a TV series episode.
func (p *Parser) ParseSeries(filename string) *VideoParseResult {
	vp := NewVideoParser()
	vp.SetSeriesMode()

	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return vp.Parse(cleanFilename)
}

// ParseBook parses a file as an ebook.
func (p *Parser) ParseBook(filename string) *BookParseResult {
	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return p.bookParser.Parse(cleanFilename)
}

// ParseBookPath parses an ebook file with full path.
func (p *Parser) ParseBookPath(fullpath string) *BookParseResult {
	cleanFilename := fullpath
	if p.nzbPreprocessor.IsNZBFormat(fullpath) {
		cleanFilename = p.nzbPreprocessor.Clean(fullpath)
	}

	return p.bookParser.ParseWithPath(cleanFilename)
}

// ParseAudiobook parses a file as an audiobook.
func (p *Parser) ParseAudiobook(filename string) *AudiobookParseResult {
	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return p.audiobookParser.Parse(cleanFilename)
}

// ParseMusic parses a file as a music track.
func (p *Parser) ParseMusic(filename string) *MusicParseResult {
	cleanFilename := filename
	if p.nzbPreprocessor.IsNZBFormat(filename) {
		cleanFilename = p.nzbPreprocessor.Clean(filename)
	}

	return p.musicParser.Parse(cleanFilename)
}

// audiobookIndicators are filename substrings that suggest audiobook content.
var audiobookIndicators = []string{
	"audiobook", "audio book",
	"read by", "narrated by", "narrator",
	"unabridged", "abridged",
	"chapter", "ch.", "part",
}

// isAudiobookFile determines if an audio file is likely an audiobook.
func (*Parser) isAudiobookFile(filename, ext string) bool {
	// M4B is definitively audiobook
	if ext == ".m4b" || ext == ".aax" {
		return true
	}

	for audiobookIndicatorIndex := range audiobookIndicators {
		if logger.ContainsI(filename, audiobookIndicators[audiobookIndicatorIndex]) {
			return true
		}
	}

	return false
}

// DetectMediaType attempts to detect the media type from a file path.
func (p *Parser) DetectMediaType(fullpath string) MediaType {
	ext := logger.FileExt(fullpath)
	filename := filepath.Base(fullpath)

	switch {
	case IsVideoExtension(ext):
		// Parse to detect movie vs series
		result := p.videoParser.Parse(filename)
		return result.MediaType

	case IsBookExtension(ext):
		return MediaTypeBook
	case p.isAudiobookFile(filename, ext):
		return MediaTypeAudiobook
	case IsAudioExtension(ext):
		return MediaTypeMusic
	default:
		return MediaTypeUnknown
	}
}

// DetectMediaTypeFromDirectory detects media type from directory contents.
func (p *Parser) DetectMediaTypeFromDirectory(dirPath string) MediaType {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return MediaTypeUnknown
	}

	var (
		hasVideo     bool
		hasAudio     bool
		hasBooks     bool
		audioCount   int
		videoCount   int
		audiobookish bool
	)

	for entryIndex := range entries {
		if entries[entryIndex].IsDir() {
			continue
		}

		ext := logger.FileExt(entries[entryIndex].Name())

		switch {
		case IsVideoExtension(ext):
			hasVideo = true
			videoCount++

		case IsBookExtension(ext):
			hasBooks = true
		case IsAudioExtension(ext):
			hasAudio = true
			audioCount++

			if p.isAudiobookFile(entries[entryIndex].Name(), ext) {
				audiobookish = true
			}
		}
	}

	// Prioritize based on content
	switch {
	case hasVideo && !hasAudio:
		if videoCount == 1 {
			return MediaTypeMovie
		}

		return MediaTypeSeries // Multiple video files suggest series

	case hasBooks && !hasAudio && !hasVideo:
		return MediaTypeBook
	case hasAudio && audiobookish:
		return MediaTypeAudiobook
	case hasAudio:
		return MediaTypeMusic
	case hasVideo:
		return MediaTypeMovie
	default:
		return MediaTypeUnknown
	}
}

// MatchAudiobookByRuntime matches an audiobook to a database entry by runtime.
func (p *Parser) MatchAudiobookByRuntime(
	expectedRuntimeMS int64,
	files []AudiobookFileInfo,
) (bool, float64) {
	return p.audiobookParser.MatchByRuntime(expectedRuntimeMS, files)
}

// MatchMusicAlbumByRuntime matches a music album to a database entry by runtime.
func (p *Parser) MatchMusicAlbumByRuntime(
	expectedRuntimeMS int64,
	tracks []TrackInfo,
) (bool, float64) {
	return p.musicParser.MatchByRuntime(expectedRuntimeMS, tracks)
}

// SetRuntimeMatcher sets a custom runtime matcher for audio parsing.
func (p *Parser) SetRuntimeMatcher(rm *RuntimeMatcher) {
	p.audiobookParser = NewAudiobookParserWithMatcher(rm)
	p.musicParser = NewMusicParserWithMatcher(rm)
}

func Gettypeids(inval string, qualitytype []database.Qualities) uint {
	var disableParserStringMatch bool

	if general := config.GetSettingsGeneral(); general != nil {
		disableParserStringMatch = general.DisableParserStringMatch
	}

	for qualitytypeIndex := range qualitytype {
		qual := &qualitytype[qualitytypeIndex]
		if qual.Strings != "" && !disableParserStringMatch &&
			logger.SlicesContainsI(qual.StringsLowerSplitted, inval) {
			if qual.ID != 0 {
				return qual.ID
			}
		}

		if qual.UseRegex && qual.Regex != "" &&
			database.RegexGetMatchesFind(qual.Regex, inval, 2) {
			return qual.ID
		}
	}

	return 0
}
