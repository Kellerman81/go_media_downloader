package database

import (
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/pool"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

// Package-level constants for music/audiobook matching — allocated once, not per call.
var (
	variousArtistNames = []string{
		"Various Artists",
		"Various",
		"VA",
		"V.A.",
		"V/A",
		"Soundtrack",
		"Original Soundtrack",
		"OST",
	}

	variousAuthorNames = []string{
		"Various Authors",
		"Various",
		"VA",
		"V.A.",
		"Anthology",
		"Multiple Authors",
	}

	// multiArtistSeparators are already lowercase — no ToLower needed at runtime.
	multiArtistSeparators = []string{
		" & ",
		" and ",
		" + ",
		" feat. ",
		" feat ",
		" ft. ",
		" ft ",
		" featuring ",
		" with ",
		" vs ",
		" vs. ",
		" x ",
		"  ", // double space (missing separator)
	}

	vaForms = []string{"va", "v.a.", "v.a"}

	sceneTagKeywords = []string{
		"FLAC", "MP3", "AAC", "OGG", "WAV", "ALAC", "APE", "WMA",
		"WEB", "CD", "VINYL", "HDTV", "SAT", "DVDRIP", "BDRIP",
		"OST", "EP", "LP", "SINGLE", "ALBUM", "LIVE", "BOOTLEG",
		"PROPER", "REPACK", "INT", "INTERNAL", "RETAIL",
		"DELUXE", "REMASTERED", "LIMITED",
	}

	// cleanPatterns are quality/format indicators stripped from the end of NZB titles.
	// All entries are uppercase; comparison uses strings.ToUpper on the title.
	cleanPatterns = []string{
		"FLAC", "MP3", "AAC", "OGG", "OPUS", "WAV", "ALAC", "APE", "WMA", "M4A",
		"320", "256", "192", "128", "V0", "V2", "24BIT", "16BIT", "24-BIT", "16-BIT",
		"WEB", "CD", "VINYL", "TAPE", "CABLE", "HDTV", "SAT",
		"OST", "EP", "LP", "SINGLE", "ALBUM", "LIVE", "BOOTLEG", "DEMO", "REMIX",
		"DELUXE", "REMASTERED", "REMASTER", "LIMITED", "EDITION",
		"PROPER", "REPACK", "READNFO", "INT",
	}

	// titleWordCleanPatterns are cleanPatterns that are also common title words
	// ("The Black Album", "Classics Live", "Bravo Hits 128"). They are only
	// stripped as dash-joined scene tags, never after a space.
	titleWordCleanPatterns = map[string]struct{}{
		"ALBUM": {}, "LIVE": {}, "DEMO": {}, "REMIX": {}, "BOOTLEG": {}, "TAPE": {},
		"320": {}, "256": {}, "192": {}, "128": {},
	}

	// sceneSepReplacer converts scene-format separators (. and _) to spaces in one pass.
	sceneSepReplacer = strings.NewReplacer("_", " ", ".", " ")

	// htmlEntityReplacer replaces common HTML entities in NZB titles in one pass.
	htmlEntityReplacer = strings.NewReplacer(
		"&amp;", "&",
		"&nbsp;", " ",
		"&quot;", "\"",
		"&apos;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&#39;", "'",
		"&#34;", "\"",
		"&#x27;", "'",
		"&#x22;", "\"",
		" amp; ", " & ",
		" amp ", " & ",
	)

	// mojibakeReplacer fixes UTF-8 characters incorrectly decoded as Latin-1 in one pass.
	mojibakeReplacer = strings.NewReplacer(
		"Ã©", "é",
		"Ã¨", "è",
		"Ã ", "à",
		"Ã¢", "â",
		"Ã§", "ç",
		"Ã´", "ô",
		"Ã»", "û",
		"Ã¼", "ü",
		"Ã¶", "ö",
		"Ã¤", "ä",
		"Ã±", "ñ",
		"Ã\u00ad", "í",
		"Ã³", "ó",
		"Ãº", "ú",
		"Ã¡", "á",
		"Ã¯", "ï",
		"Ã«", "ë",
		"Ã¿", "ÿ",
	)

	titleCleanSeps       = []string{" ", "-"}
	losslessAudioFormats = []string{
		"flac",
		"alac",
		"wav",
		"aiff",
		"ape",
		"wv",
		"wavpack",
		"dsd",
		"dsf",
	}

	// Pre-computed slugs — parallel to the name slices above, populated in init().
	variousArtistSlugs []string
	variousAuthorSlugs []string

	// PLParseInfo pools ParseInfo objects. ListID -1 means "no list"; 0 is a
	// real list index, so objects created on a pool miss must start at -1 just like recycled ones.
	PLParseInfo = pool.NewPool(
		100,
		10,
		func(b *ParseInfo) { b.ListID = -1 },
		func(b *ParseInfo) bool {
			clear(b.Languages)
			clear(b.Episodes)

			*b = ParseInfo{ListID: -1}

			return false
		},
	)
	mapSlugged = map[string]mapslugged{
		"dbmovies": {
			Slugged: "select id from dbmovies where slug = ?",
			Default: "select id from dbmovies where title = ? COLLATE NOCASE",
		},
		"dbmoviesalt": {
			Slugged: "select dbmovie_id from dbmovie_titles where slug = ?",
			Default: "select dbmovie_id from dbmovie_titles where title = ? COLLATE NOCASE",
		},
		"dbseries": {
			Slugged: "select id from dbseries where slug = ?",
			Default: "select id from dbseries where seriename = ? COLLATE NOCASE",
		},
		"dbseriesalt": {
			Slugged: "select dbserie_id from dbserie_alternates where slug = ?",
			Default: "select dbserie_id from dbserie_alternates where title = ? COLLATE NOCASE",
		},
	}
	catalogPattern     = regexp.MustCompile(`\s*\([A-Z0-9][A-Z0-9\s\-]*\)`)
	releaseTypePattern = regexp.MustCompile(
		`(?i)(?:^|\s|-|_)(DELUXE\s*EDITION|DELUXE|REMASTERED|REMASTER|EXPANDED|LIMITED\s*EDITION|SPECIAL\s*EDITION|BONUS\s*TRACKS?)(?:\s|-|_|$)`,
	)
	sceneReleasePattern = regexp.MustCompile(
		`(?i)(?:^|\s|-|_)(REISSUE|RETAIL|ADVANCE|PROMO|PROPER|REPACK|INT|INTERNAL)(?:\s|-|_|$)`,
	)
	anniversaryPattern = regexp.MustCompile(
		`(?i)(?:^|\s|-|_)(\d+(?:st|nd|rd|th)\s*Anniversary\s*Edition)(?:\s|-|_|$)`,
	)
	countryCodePattern = regexp.MustCompile(
		`(?i)(?:^|\s)(DE|US|UK|EU|JP|AU|CA|FR|IT|ES|NL|SE|NO|DK|FI|AT|CH|BE)(?:\s|$)`,
	)
	yearPattern = regexp.MustCompile(`(?:^|\s)(19\d{2}|20\d{2})(?:\s|$)`)
)

func init() {
	variousArtistSlugs = make([]string, len(variousArtistNames))
	for variousArtistNameIndex := range variousArtistNames {
		variousArtistSlugs[variousArtistNameIndex] = logger.StringToSlugCached(variousArtistNames[variousArtistNameIndex])
	}

	variousAuthorSlugs = make([]string, len(variousAuthorNames))
	for variousAuthorNameIndex := range variousAuthorNames {
		variousAuthorSlugs[variousAuthorNameIndex] = logger.StringToSlugCached(variousAuthorNames[variousAuthorNameIndex])
	}
}

// ParseInfo is a struct containing parsed information about media files.
type ParseInfo struct {
	Episodes []DbstaticTwoUint `json:"-"`
	// Languages is a list of language codes
	Languages []string `json:"languages,omitempty"`
	Str       string   // used internally
	// File is the path to the media file
	File string
	// SeasonStr is the season number as a string, if applicable
	SeasonStr string `json:"seasonstr,omitempty"`
	// EpisodeStr is the episode number as a string, if applicable
	EpisodeStr string `json:"episodestr,omitempty"`
	// Title is the title of the media
	Title string
	// Resolution is the video resolution
	Resolution string `json:"resolution,omitempty"`
	// Quality is the video quality description
	Quality string `json:"quality,omitempty"`
	// Codec is the video codec
	Codec string `json:"codec,omitempty"`
	// Audio is the audio description
	Audio      string `json:"audio,omitempty"`
	RuntimeStr string `json:"-"`
	TempTitle  string
	// ComicInfo: Title (and Year) of a comic come from the archive's
	// ComicInfo.xml, not from the file name.
	ComicInfo bool
	// Identifier is an identifier string
	Identifier string `json:"identifier,omitempty"`
	// TitleMatched: the episode was found by its title (MatchEpisodeByTitle),
	// the release names no usable episode number.
	TitleMatched bool `json:"titlematched,omitempty"`
	// Date is the release date
	Date string `json:"date,omitempty"`
	// Imdb is the IMDB ID
	Imdb string `json:"imdb,omitempty"`
	// Tvdb is the TVDB ID
	Tvdb string `json:"tvdb,omitempty"`
	// Priority is the priority for downloading
	Priority int `json:"priority,omitempty"`
	// Season is the season number, if applicable
	Season int `json:"season,omitempty"`
	// Episode is the episode number, if applicable
	Episode int `json:"episode,omitempty"`
	// AbsoluteEpisode is the absolute episode number (for anime and shows with continuous numbering)
	AbsoluteEpisode int `json:"absolute_episode,omitempty"`
	// Runtime is the runtime in seconds once the file is probed
	Runtime int `json:"runtime,omitempty"`
	// Bitrate is the probed overall bitrate in kbit/s, 0 when unknown
	Bitrate int `json:"bitrate,omitempty"`
	// ListID is the ID of the list this came from
	ListID       int
	FirstIDX     int
	FirstYearIDX int
	// Height is the video height in pixels
	Height int `json:"height,omitempty"`
	// Width is the video width in pixels
	Width  int `json:"width,omitempty"`
	TempID uint
	// ResolutionID is the database ID of the resolution
	ResolutionID uint `json:"resolutionid,omitempty"`
	// QualityID is the database ID of the quality
	QualityID uint `json:"qualityid,omitempty"`
	// CodecID is the database ID of the codec
	CodecID uint `json:"codecid,omitempty"`
	// AudioID is the database ID of the audio
	AudioID uint `json:"audioid,omitempty"`
	// DbmovieID is the database ID of the movie
	DbmovieID uint `json:"dbmovieid,omitempty"`
	// MovieID is the application ID of the movie
	MovieID uint `json:"movieid,omitempty"`
	// DbserieID is the database ID of the TV series
	DbserieID uint `json:"dbserieid,omitempty"`
	// DbserieEpisodeID is the database ID of the episode
	DbserieEpisodeID uint `json:"dbserieepisodeid,omitempty"`
	// SerieID is the application ID of the TV series
	SerieID uint `json:"serieid,omitempty"`
	// SerieEpisodeID is the application ID of the episode
	SerieEpisodeID uint `json:"serieepisodeid,omitempty"`
	// DbbookID is the database ID of the book
	DbbookID uint `json:"dbbookid,omitempty"`
	// BookID is the application ID of the book
	BookID uint `json:"bookid,omitempty"`
	// DbcomicID is the database ID of the comic
	DbcomicID uint `json:"dbcomicid,omitempty"`
	// ComicID is the application ID of the comic
	ComicID uint `json:"comicid,omitempty"`
	// DbaudiobookID is the database ID of the audiobook
	DbaudiobookID uint `json:"dbaudiobookid,omitempty"`
	// AudiobookID is the application ID of the audiobook
	AudiobookID uint `json:"audiobookid,omitempty"`
	// DbalbumID is the database ID of the music album
	DbalbumID uint `json:"dbalbumid,omitempty"`
	// AlbumID is the application ID of the music album
	AlbumID uint `json:"albumid,omitempty"`
	// Year is the year of release
	Year uint16 `json:"year,omitempty"`
	// ISBN is the ISBN-13 or ISBN-10 identifier for books
	ISBN string `json:"isbn,omitempty"`
	// ASIN is the Amazon ASIN identifier for audiobooks
	ASIN string `json:"asin,omitempty"`
	// MusicBrainzID is the MusicBrainz release ID for music
	MusicBrainzID string `json:"musicbrainz_id,omitempty"`
	// UPC is the Universal Product Code for music
	UPC string `json:"upc,omitempty"`
	// Artist is the artist name for music
	Artist string `json:"artist,omitempty"`
	// AudioFormat is the audio codec/format (mp3, flac, aac, etc.) for music/audiobooks
	AudioFormat string `json:"audio_format,omitempty"`
	// AudioBitrate is the audio bitrate in kbps for music/audiobooks
	AudioBitrate int `json:"audio_bitrate,omitempty"`
	// AudioSampleRate is the sample rate in Hz for music/audiobooks
	AudioSampleRate int `json:"audio_sample_rate,omitempty"`
	// AudioBitDepth is the bit depth (16, 24, 32) for lossless audio
	AudioBitDepth int `json:"audio_bit_depth,omitempty"`
	// AudioFormatID is the database ID for the audio format
	AudioFormatID uint `json:"audio_format_id,omitempty"`
	// Extended is a flag indicating if it is an extended version
	Extended bool `json:"extended,omitempty"`
	// Proper is a flag indicating if it is a proper release
	Proper bool `json:"proper,omitempty"`
	// Repack is a flag indicating if it is a repack release
	Repack bool `json:"repack,omitempty"`
	// Retail is a flag indicating a retail ebook release (books only)
	Retail bool `json:"retail,omitempty"`

	// SluggedTitle     string
	// Listname         string   `json:"listname,omitempty"`
	// ListCfg *config.ListsConfig
	// Group           string   `json:"group,omitempty"`
	// Region          string   `json:"region,omitempty"`
	// Hardcoded       bool     `json:"hardcoded,omitempty"`
	// Container       string   `json:"container,omitempty"`
	// Widescreen      bool     `json:"widescreen,omitempty"`
	// Website         string   `json:"website,omitempty"`
	// Sbs             string   `json:"sbs,omitempty"`
	// Unrated         bool     `json:"unrated,omitempty"`
	// Subs            string   `json:"subs,omitempty"`
	// ThreeD          bool     `json:"3d,omitempty"`
}
type mapslugged struct {
	Slugged string
	Default string
}

// StripTitlePrefixPostfixGetQual removes any prefix and suffix from the title
// string that match the configured title strip patterns, and returns the
// resulting title. This is used to normalize the title for search and
// matching purposes.
func (m *ParseInfo) StripTitlePrefixPostfixGetQual(quality *config.QualityConfig) {
	if m.Title == "" {
		return
	}

	for titleStripSuffixForSearchIndex := range quality.TitleStripSuffixForSearch {
		if idx := logger.IndexI(m.Title, quality.TitleStripSuffixForSearch[titleStripSuffixForSearchIndex]); idx != -1 {
			if newTitle := m.Title[:idx]; newTitle != "" {
				switch newTitle[len(newTitle)-1] {
				case '-', '.', ' ':
					m.Title = logger.TrimRight(newTitle, '-', '.', ' ')
				default:
					m.Title = newTitle
				}
			}

			break // Only process first match
		}
	}

	for titleStripPrefixForSearchIndex := range quality.TitleStripPrefixForSearch {
		if logger.HasPrefixI(m.Title, quality.TitleStripPrefixForSearch[titleStripPrefixForSearchIndex]) {
			if idx := logger.IndexI(m.Title, quality.TitleStripPrefixForSearch[titleStripPrefixForSearchIndex]); idx != -1 {
				if newTitle := m.Title[idx+len(quality.TitleStripPrefixForSearch[titleStripPrefixForSearchIndex]):]; newTitle != "" {
					switch newTitle[0] {
					case '-', '.', ' ':
						m.Title = logger.TrimLeft(newTitle, '-', '.', ' ')
					default:
						m.Title = newTitle
					}
				}
			}

			break // Only process first match
		}
	}
}

// moviegetimdbtitle checks if the movie year in the ParseInfo struct matches the year
// retrieved from the database or cache. It returns true if the years match or are
// within one year of each other, and false otherwise.
func (m *ParseInfo) moviegetimdbtitle(dbid *uint) bool {
	if m.Year == 0 {
		return false
	}

	var year uint16

	if config.GetSettingsGeneral().UseMediaCache {
		year = CacheThreeStringIntIndexFuncGetYearFast(logger.CacheDBMovie, *dbid)
	} else {
		year = Getdatarow[uint16](false, "select year from dbmovies where id = ?", dbid)
	}

	if year == 0 {
		return false
	}

	// Check if years match within ±1 year
	return m.Year >= year-1 && m.Year <= year+1
}

// Findmoviedbidbytitle queries the database to find the movie ID for the given title.
// If the UseMediaCache setting is enabled, it retrieves the movie ID from the cache using the Getdbmovieidbytitleincache method.
// Otherwise, it queries the dbmovies table directly to find the movie ID for the given title, and if not found, it queries the dbmovie_titles table.
// If a movie ID is found, it attempts to retrieve the IMDB title using the Moviegetimdbtitleparser method.
// If the IMDB title is not found, the DbmovieID is set to 0.
func (m *ParseInfo) Findmoviedbidbytitle(slugged bool) {
	if m == nil {
		return
	}

	if m.TempTitle == "" {
		m.DbmovieID = 0
		return
	}

	if slugged {
		m.TempTitle = logger.StringToSlugCached(m.Title)
		if m.TempTitle == "" {
			// An empty slug would match every row whose slug was never populated.
			m.DbmovieID = 0
			return
		}
	}

	if config.GetSettingsGeneral().UseMediaCache {
		m.findMovieInCache()

		return
	}

	m.findMovieInDB(slugged)
}

// findMovieInCache searches for a movie in the media cache by checking both the main movie cache
// and the movie titles cache. It attempts to match the movie title and verify the year.
// If a matching movie is found, it sets the DbmovieID to the found movie's ID.
// If no match is found, it sets DbmovieID to 0.
func (m *ParseInfo) findMovieInCache() {
	// Search in main movie cache
	c := GetCachedThreeStringArr(logger.CacheDBMovie, false, true)
	for elementIndex := range c {
		if m.matchesTitle(c[elementIndex].Str1, c[elementIndex].Str2) && m.moviegetimdbtitle(&c[elementIndex].Num2) {
			m.DbmovieID = c[elementIndex].Num2
			return
		}
	}

	// Search in movie titles cache
	d := GetCachedTwoStringArr(logger.CacheTitlesMovie, false, true)
	for elementIndex2 := range d {
		if m.matchesTitle(d[elementIndex2].Str1, d[elementIndex2].Str2) && m.moviegetimdbtitle(&d[elementIndex2].Num) {
			m.DbmovieID = d[elementIndex2].Num
			return
		}
	}

	m.DbmovieID = 0
}

// findMovieInDB searches for a movie ID in the database by checking the main movies table and alternate titles table.
// It uses the provided slugged parameter to determine how to match the title.
// If a movie ID is found and its IMDB title can be retrieved, it sets the DbmovieID.
// If no matching movie is found, it sets DbmovieID to 0.
func (m *ParseInfo) findMovieInDB(slugged bool) {
	// Same-titled movies (remakes) are common, so every candidate gets the year
	// check - as in findMovieInCache - instead of only the first row returned.
	tables := [2]string{"dbmovies", "dbmoviesalt"}
	for tableIndex := range tables {
		table := tables[tableIndex]
		ids := GetrowsN[uint](false, 4, GetSluggedMap(slugged, table), &m.TempTitle)
		for idIndex := range ids {
			if ids[idIndex] != 0 && m.moviegetimdbtitle(&ids[idIndex]) {
				m.DbmovieID = ids[idIndex]
				return
			}
		}
	}

	m.DbmovieID = 0
}

// matchesTitle checks if temp title matches either string (case-insensitive).
func (m *ParseInfo) matchesTitle(str1, str2 string) bool {
	return strings.EqualFold(m.TempTitle, str1) || strings.EqualFold(m.TempTitle, str2)
}

// Parseresolution determines the video resolution based on the height and width of the media.
// It returns a string representation of the resolution (e.g., "4k", "1080p", "720p").
// If the resolution cannot be determined, it returns "Unknown Resolution".
func (m *ParseInfo) Parseresolution() string {
	switch c := ResolutionClass(m.Width, m.Height); c {
	case 0:
		return "SD"
	default:
		return logger.JoinStrings(strconv.Itoa(c), "p")
	}
}

// resolutionWidths are the frame widths of the resolution classes; above
// 2.5:1 (ultra-wide) the width decides the class.
var resolutionWidths = []struct{ width, class int }{
	{7680, 4320}, {5120, 2880}, {3840, 2160}, {2560, 1440}, {1920, 1080}, {1280, 720}, {720, 480},
}

// filmWidths are the widths of 16:9 film masters: a wider video of such a
// width is the master cropped (scope 2.39:1, flat 1.85:1) and has its
// class, as the releases name it: 1920×800 is 1080p, 720×300 480p (up to
// 3% narrower: 704 wide DVDs, cropped edges).
var filmWidths = []struct{ width, class int }{
	{7680, 4320}, {3840, 2160}, {1920, 1080}, {1280, 720}, {720, 480},
}

// resolutionHeights are the line counts of the classes; a video missing
// one line (1079) is the lower class, 1081 stays 1080p.
var resolutionHeights = []int{4320, 2880, 2160, 1440, 1080, 720, 576, 480, 360, 240}

// ResolutionClass is the resolution class of a video (its lines: 1080 for
// 1080p, 0 for SD), shared by the file detection and the player's
// qualities: a cropped film master by its width, ultra-wide video (above
// 2.5:1) by its width, else by its height (a 2560×1080 ultra-wide screen
// recording is 1080p). Portrait video counts like landscape.
func ResolutionClass(width, height int) int {
	if height > width {
		width, height = height, width
	}

	if height <= 0 {
		return 0
	}

	aspect := float64(width) / float64(height)
	if aspect > 1.79 {
		items := filmWidths
		for itemIndex := range items {
			f := items[itemIndex]
			if width*100 >= f.width*97 && width*100 <= f.width*101 {
				return f.class
			}
		}
	}

	if aspect > 2.5 {
		values := resolutionWidths
		for valueIndex := range values {
			r := values[valueIndex]
			if width >= r.width {
				return r.class
			}
		}
	}

	for hIndex := range resolutionHeights {
		if height >= resolutionHeights[hIndex] {
			return resolutionHeights[hIndex]
		}
	}

	return 0
}

// MovieFindDBIDByImdbParser queries the database to find the movie ID for the given IMDB ID.
// If the IMDB ID is empty, it sets the DbmovieID to 0 and returns.
// If the UseMediaCache setting is enabled, it uses the CacheThreeStringIntIndexFunc to retrieve the movie ID from the cache.
// Otherwise, it queries the dbmovies table directly to find the movie ID for the given IMDB ID.
func (m *ParseInfo) MovieFindDBIDByImdbParser() {
	if m.Imdb == "" {
		m.DbmovieID = 0
		return
	}

	m.Imdb = logger.AddImdbPrefix(m.Imdb)
	if config.GetSettingsGeneral().UseMediaCache {
		m.DbmovieID = CacheThreeStringIntIndexFuncFast(logger.CacheDBMovie, &m.Imdb)
		return
	}

	Scanrowsdyn(false, "select id from dbmovies where imdb_id = ?", &m.DbmovieID, &m.Imdb)
}

// Getepisodestoimport retrieves a slice of DbstaticTwoUint values representing the episode IDs to import for the given series ID and database series ID.
// If the episode array is empty, it returns an ErrNotFoundEpisode error.
// If there is only one episode and the SerieEpisodeID and DbserieEpisodeID are set, it returns a single-element slice with those values.
// Otherwise, it populates the episode IDs into the returned slice.
func (m *ParseInfo) Getepisodestoimport() error {
	if Getdatarow[string](false, QueryDbseriesGetIdentifiedByID, &m.DbserieID) == logger.StrDate {
		if m.DbserieEpisodeID != 0 && m.SerieEpisodeID != 0 {
			m.Episodes = []DbstaticTwoUint{{Num1: m.SerieEpisodeID, Num2: m.DbserieEpisodeID}}
			return nil
		}

		return logger.ErrNotFoundEpisode
	}

	str1, str2 := RegexGetMatchesStr1Str2(true, strRegexSeriesIdentifier, m.Identifier)
	if str1 == "" && str2 == "" {
		return logger.ErrNotFoundEpisode
	}

	episodes := parseEpisodeList(str1)
	if len(episodes) == 0 {
		return logger.ErrNotFoundEpisode
	}

	if m.DbserieEpisodeID != 0 && m.SerieEpisodeID != 0 && len(episodes) == 1 {
		m.Episodes = []DbstaticTwoUint{{Num1: m.SerieEpisodeID, Num2: m.DbserieEpisodeID}}
		return nil
	}

	// SetDBEpisodeIDfromM matches on SeasonStr/EpisodeStr/Identifier, which
	// hold the values parsed from the release ("01", "S01E01E02"). Those match
	// neither the unpadded season/episode columns nor any single episode's
	// identifier, so every episode of a multi-episode file resolved to the
	// same row (or none). Look each one up by its own number instead.
	origSeason, origEpisode, origIdentifier := m.SeasonStr, m.EpisodeStr, m.Identifier
	defer func() {
		m.SeasonStr, m.EpisodeStr, m.Identifier = origSeason, origEpisode, origIdentifier
	}()

	season := unpadSeason(origSeason)

	m.Episodes = m.Episodes[:0]
	for epIndex := range episodes {
		m.Episode = episodes[epIndex]
		if season != "" {
			m.SeasonStr = season
			m.EpisodeStr = strconv.Itoa(episodes[epIndex])
			m.Identifier = logger.JoinStrings("S", padEpisodeNumber(
				logger.StringToInt(season),
			), "E", padEpisodeNumber(
				episodes[epIndex],
			))
		}

		m.SetDBEpisodeIDfromM()

		if m.DbserieEpisodeID == 0 {
			continue
		}

		m.SetEpisodeIDfromM()

		if m.SerieEpisodeID == 0 {
			continue
		}

		m.Episodes = append(
			m.Episodes,
			DbstaticTwoUint{Num1: m.SerieEpisodeID, Num2: m.DbserieEpisodeID},
		)
	}

	return nil
}

// unpadSeason strips the leading zeros of a parsed season ("01" → "1") to
// match the dbserie_episodes.season column; season zero ("00") becomes "0".
// (logger.TrimLeft returns an all-zero string unchanged, which left
// specials as "00".)
func unpadSeason(season string) string {
	s := strings.TrimLeft(season, "0")
	if s == "" && season != "" {
		return "0"
	}

	return s
}

// EpisodeNumbers returns the unpadded season and the episode numbers of the
// parsed identifier ("S01E01E02" → "1", [1 2]), the way Getepisodestoimport
// looks a file's episodes up. Without a parsed season (date identifiers like
// "2024-01-31", whose "01-31" would read as a range) it returns nothing.
func (m *ParseInfo) EpisodeNumbers() (string, []int) {
	if m.SeasonStr == "" {
		return "", nil
	}

	str1, _ := RegexGetMatchesStr1Str2(true, strRegexSeriesIdentifier, m.Identifier)

	return unpadSeason(m.SeasonStr), parseEpisodeList(str1)
}

// maxEpisodeRange caps how far a dash range is expanded, so a malformed
// identifier cannot produce hundreds of episode lookups.
const maxEpisodeRange = 50

// parseEpisodeList returns the episode numbers of an identifier's episode part
// ("E01E02", "E01-E03", "x05", "E01-03"). A dash between two numbers is an
// inclusive range, so "E01-E03" yields 1, 2, 3; "E01E02E03" stays a list.
func parseEpisodeList(str string) []int {
	var episodes []int

	prevEnd := 0
	for byteOffset := 0; byteOffset < len(str); {
		if str[byteOffset] < '0' || str[byteOffset] > '9' {
			byteOffset++
			continue
		}

		start := byteOffset
		for byteOffset < len(str) && str[byteOffset] >= '0' && str[byteOffset] <= '9' {
			byteOffset++
		}

		n, err := strconv.Atoi(str[start:byteOffset])
		if err != nil {
			return nil
		}

		if last := len(episodes) - 1; last >= 0 &&
			strings.ContainsRune(str[prevEnd:start], '-') &&
			n > episodes[last] && n-episodes[last] <= maxEpisodeRange {
			for ep := episodes[last] + 1; ep <= n; ep++ {
				episodes = append(episodes, ep)
			}
		} else {
			episodes = append(episodes, n)
		}

		prevEnd = byteOffset
	}

	return episodes
}

// padEpisodeNumber formats n with at least two digits, as identifiers do.
func padEpisodeNumber(n int) string {
	if n >= 0 && n < 10 {
		return logger.JoinStrings("0", strconv.Itoa(n))
	}

	return strconv.Itoa(n)
}

// Checktitle checks if the given wanted title and year match the parsed title and year
// from the media file. It compares the wanted title against any alternate titles for the
// media entry from the database. Returns true if the title is unwanted and should be skipped.
func (m *ParseInfo) Checktitle(
	cfgp *config.MediaTypeConfig,
	qualcfg *config.QualityConfig,
	title string,
) bool {
	if qualcfg == nil {
		logger.Logtype("debug", 0).
			Msg("qualcfg empty")

		return true
	}

	if !qualcfg.CheckTitle {
		return false
	}

	var (
		wantedTitle string
		wantedslug  string
		year        uint16
		id          uint
	)

	id = GetDBIDofType(cfgp.IsType, m)

	GetdatarowArgs(
		mtstrings.GetStringsMap(cfgp.IsType, logger.DBMediaTitlesID),
		&id,
		&year,
		&wantedTitle,
		&wantedslug,
	)

	if wantedTitle == "" {
		logger.Logtype("debug", 0).
			Msg("wanttitle empty")

		return true
	}

	if qualcfg.Name != "" {
		m.StripTitlePrefixPostfixGetQual(qualcfg)
	}

	if m.Title == "" {
		logger.Logtype("debug", 0).
			Msg("m Title empty")

		return true
	}

	if m.Year != 0 && year != 0 {
		if (m.Year != year && !qualcfg.CheckYear1) ||
			(qualcfg.CheckYear1 && (m.Year != year && m.Year != year+1 && m.Year != year-1)) {
			logger.Logtype("debug", 4).
				Uint16(logger.StrFound, m.Year).
				Uint16(logger.StrWanted, year).
				Msg("year different")

			return true
		}
	}

	if wantedTitle != "" {
		if qualcfg.CheckTitle &&
			ChecknzbtitleB(wantedTitle, wantedslug, title, qualcfg.CheckYear1, m.Year) {
			return false
		}
	}

	if !qualcfg.CheckTitle {
		logger.Logtype("debug", 1).
			Str(logger.StrTitle, m.Title).
			Msg("no alternate title check allowed") // , "checked", arr - better use string array

		return true
	}

	if config.GetSettingsGeneral().UseMediaCache {
		return m.checkalternatetitles(GetCachedTwoStringArr(
			mtstrings.GetStringsMap(cfgp.IsType, logger.CacheMediaTitles),
			false,
			true,
		), id, qualcfg, title)
	}

	return m.checkalternatetitles(
		Getentryalternatetitlesdirect(&id, cfgp.IsType),
		id,
		qualcfg,
		title,
	)
}

func GetDBIDofType(isType uint, m *ParseInfo) uint {
	switch isType {
	case config.MediaTypeMovie:
		return m.DbmovieID
	case config.MediaTypeSeries:
		return m.DbserieID
	case config.MediaTypeBook:
		return m.DbbookID
	case config.MediaTypeComic:
		return m.DbcomicID
	case config.MediaTypeAudiobook:
		return m.DbaudiobookID
	case config.MediaTypeMusic:
		return m.DbalbumID
	}

	return 0
}

// checkalternatetitles checks if the given title matches any alternate titles for a specific media item.
// It takes an array of alternate titles, an ID, quality configuration, and the title to check.
// Returns true if no matching alternate title is found, false otherwise.
func (m *ParseInfo) checkalternatetitles(
	arr []syncops.DbstaticTwoStringOneInt,
	id uint,
	qualcfg *config.QualityConfig,
	title string,
) bool {
	if len(arr) == 0 {
		logger.Logtype("debug", 1).
			Str(logger.StrTitle, m.Title).
			Msg("no alternate titles found") // , "checked", arr - better use string array

		return true
	}

	for sequenceItem := range FilterDbstaticTwoStringOneInt(arr, id) {
		if sequenceItem.Str1 == "" {
			continue
		}

		if ChecknzbtitleB(sequenceItem.Str1, sequenceItem.Str2, title, qualcfg.CheckYear1, m.Year) {
			return false
		}
	}

	logger.Logtype("debug", 3).
		Str(logger.StrTitle, m.Title).
		Uint16("Year", m.Year).
		Interface("Titles", GetDbstaticTwoStringOneInt(arr, id)).
		Msg("no alternate title match found")

	return true
}

// AddUnmatched records an unmatched file in the unmatched table of the media
// type, or refreshes parsed_data and last_checked of its existing record. A file
// already in the unmatched cache still goes to ExecParsed: returning early there
// left last_checked stale, so the expiry cleanup treated it as never re-checked.
func (m *ParseInfo) AddUnmatched(cfgp *config.MediaTypeConfig, listname *string, err error) {
	m.ExecParsed(cfgp, err, listname)
}

// RemoveUnmatchedUnder drops the unmatched rows of folder and of the
// files below it, from the table and the cache.
func RemoveUnmatchedUnder(isType uint, rawFolder string) {
	table := mtstrings.GetStringsMap(isType, "TableUnmatched")
	if table == "" || rawFolder == "" {
		return
	}

	// length() counts characters like substr(), not bytes like len().
	folder := strings.TrimRight(rawFolder, `/\`)

	prefix := logger.JoinStrings(folder, string(filepath.Separator))
	where := logger.JoinStrings(" from ", table, " where filepath = ? or substr(filepath, 1, length(?)) = ?")

	if config.GetSettingsGeneral().UseFileCache {
		cacheKey := mtstrings.GetStringsMap(isType, logger.CacheUnmatched)
		items := GetrowsN[string](false, 1000, logger.JoinStrings("select filepath", where), &folder, &prefix, &prefix)
		for itemIndex := range items {
			p := items[itemIndex]
			SlicesCacheContainsDelete(cacheKey, p)
		}
	}

	ExecN(logger.JoinStrings("delete", where), &folder, &prefix, &prefix)
}

// ExecParsed adds an unmatched file to the database or updates an existing unmatched file record. It constructs a string representation of the parsed file information and inserts a new record or updates an existing record in the appropriate table (movie_file_unmatcheds or serie_file_unmatcheds).
func (m *ParseInfo) ExecParsed(cfgp *config.MediaTypeConfig, err error, listname *string) {
	id := Getdatarow[uint](
		false,
		mtstrings.GetStringsMap(cfgp.IsType, logger.DBIDUnmatchedPathList),
		&m.TempTitle,
		listname,
	) // testing

	bld := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(bld)

	if m.AudioID != 0 {
		bld.WriteString(" Audioid: ")
		bld.WriteUInt(m.AudioID)
	}

	if m.CodecID != 0 {
		bld.WriteString(" Codecid: ")
		bld.WriteUInt(m.CodecID)
	}

	if m.QualityID != 0 {
		bld.WriteString(" Qualityid: ")
		bld.WriteUInt(m.QualityID)
	}

	if m.ResolutionID != 0 {
		bld.WriteString(" Resolutionid: ")
		bld.WriteUInt(m.ResolutionID)
	}

	if m.EpisodeStr != "" {
		bld.WriteString(" Episode: ")
		bld.WriteString(m.EpisodeStr)
	}

	if m.Identifier != "" {
		bld.WriteString(" Identifier: ")
		bld.WriteString(m.Identifier)
	}

	if m.ListID != -1 {
		bld.WriteString(" Listname: ")
		bld.WriteInt(m.ListID)
	}

	if m.SeasonStr != "" {
		bld.WriteString(" Season: ")
		bld.WriteString(m.SeasonStr)
	}

	if m.Title != "" {
		bld.WriteString(" Title: ")
		bld.WriteString(m.Title)
	}

	if m.Tvdb != "" {
		bld.WriteString(" Tvdb: ")
		bld.WriteString(m.Tvdb)
	}

	if m.Imdb != "" {
		bld.WriteString(" Imdb: ")
		bld.WriteString(m.Imdb)
	}

	if m.Year != 0 {
		bld.WriteString(" Year: ")
		bld.WriteUInt16(m.Year)
	}

	if err != nil {
		bld.WriteString(" Error: ")
		bld.WriteString(err.Error())
	}

	str := bld.String()

	if id == 0 {
		if config.GetSettingsGeneral().UseFileCache {
			cacheKey := mtstrings.GetStringsMap(cfgp.IsType, logger.CacheUnmatched)
			if !slices.Contains(GetCachedStringArr(cacheKey, false, true), m.TempTitle) {
				AppendCache(cacheKey, m.TempTitle)
			}
		}

		ExecN(mtstrings.GetStringsMap(cfgp.IsType, "InsertUnmatched"), &str, listname, &m.TempTitle)
	} else {
		ExecN(mtstrings.GetStringsMap(cfgp.IsType, "UpdateUnmatched"), &str, &id)
	}
}

// FindDbserieByName looks up the database series ID by the title of the media.
// It first checks the media cache for the series ID, and if not found, it
// attempts to find the series ID by the title or a slugged version of the title.
// If the series ID is still not found, it checks the alternate titles in the
// database. This function is used to populate the DbserieID field on the
// ParseInfo struct.
func (m *ParseInfo) FindDbserieByName(slugged bool) {
	if m.TempTitle == "" {
		return
	}

	if slugged {
		m.TempTitle = logger.StringToSlugCached(m.TempTitle)
		if m.TempTitle == "" {
			// An empty slug would match every row whose slug was never populated.
			m.DbserieID = 0
			return
		}
	}

	if config.GetSettingsGeneral().UseMediaCache {
		// Main titles take precedence over alternate titles (same order as the
		// DB path below): another series' alias must not shadow an exact name.
		arr := GetCachedThreeStringArr(logger.CacheDBSeries, false, true)
		for elementIndex := range arr {
			if strings.EqualFold(arr[elementIndex].Str1, m.TempTitle) ||
				strings.EqualFold(arr[elementIndex].Str2, m.TempTitle) {
				m.DbserieID = arr[elementIndex].Num2
				return
			}
		}

		if config.GetSettingsGeneral().UseIndexedCache {
			if id := FindSeriesIDByTitleFast(m.TempTitle); id != 0 {
				m.DbserieID = id
				return
			}
		}

		brr := GetCachedTwoStringArr(logger.CacheDBSeriesAlt, false, true)
		// Fallback to linear search if indexed lookup not enabled or not found
		for brrIndex := range brr {
			if strings.EqualFold(brr[brrIndex].Str1, m.TempTitle) ||
				strings.EqualFold(brr[brrIndex].Str2, m.TempTitle) {
				m.DbserieID = brr[brrIndex].Num
				return
			}
		}

		m.DbserieID = 0

		return
	}

	if m.DbserieID != 0 {
		return
	}

	Scanrowsdyn(false, GetSluggedMap(slugged, "dbseries"), &m.DbserieID, &m.TempTitle)

	if m.DbserieID != 0 {
		return
	}

	Scanrowsdyn(false, GetSluggedMap(slugged, "dbseriesalt"), &m.DbserieID, &m.TempTitle)
}

// RegexGetMatchesStr1 extracts the series name from the filename
// by using a regular expression match. It looks for the series name substring
// in the filename, trims extra characters, and calls findDbserieByName
// to look up the series ID.
func (m *ParseInfo) RegexGetMatchesStr1(cfgp *config.MediaTypeConfig) {
	matchfor := filepath.Base(m.File)

	runrgx := strRegexSeriesTitle
	switch cfgp.IsType {
	case config.MediaTypeSeries:
		{
			if m.Date != "" {
				runrgx = strRegexSeriesTitleDate
			}
		}
	}

	matches := RunRetRegex(runrgx, matchfor, false)

	if len(matches) == 0 {
		switch cfgp.IsType {
		case config.MediaTypeSeries:
			{
				if m.Date != "" {
					matches = RunRetRegex(strRegexSeriesTitle, matchfor, false)
				}
			}
		}
	}

	if len(matches) == 0 || len(matches) < 4 || matches[3] == -1 {
		return
	}

	titleStr := matchfor[matches[2]:matches[3]]

	var title string

	if strings.ContainsRune(titleStr, '.') {
		title = logger.TrimRight(
			logger.StringReplaceWith(titleStr, '.', ' '),
			'-',
			'.',
			' ',
		)
	} else {
		title = logger.TrimRight(titleStr, '-', '.', ' ')
	}

	if title != m.Title {
		m.FindDbserieByNameWithSlug(title)
		m.PreferOriginalDbserie(&title)
	}
}

// FindDbserieByNameWithSlug attempts to find a database series by the provided title string.
// It first trims any leading or trailing whitespace from the title, then calls FindDbserieByName
// with the trimmed title. If no series is found, it calls FindDbserieByName again with the
// slugged version of the title.
func (m *ParseInfo) FindDbserieByNameWithSlug(title string) {
	m.TempTitle = logger.TrimSpace(title)
	m.FindDbserieByName(false)

	if m.DbserieID == 0 {
		m.FindDbserieByName(true)
	}
}

// querySharedTitleSeries finds the series a title or alias names exactly
// (?1 title, ?2 its slug) and keeps those that are also known by the title
// qualified with their own first-aired year ("Charmed (2018)", "Charmed
// 1998" both slug to "charmed-<year>"). Those year-qualified names mark a
// real original/remake pair; a title shared only through a stray alias (TVDB
// lists "Quantico" as an alias of Criminal Minds) has none and returns no row.
// At least two such series must exist; then the one aired in the release year
// (?3) wins, otherwise the oldest.
const querySharedTitleSeries = `with shared as (
	select id from dbseries where seriename = ?1 or slug = ?2
	union select dbserie_id from dbserie_alternates where title = ?1 or slug = ?2
), dated as (
	select d.id, d.firstaired from shared s cross join dbseries d on d.id = s.id
	where d.firstaired != '' and (
		d.slug = ?2 || '-' || substr(d.firstaired, 1, 4)
		or d.id in (select dbserie_id from dbserie_alternates where slug = ?2 || '-' || substr(d.firstaired, 1, 4)))
)
select id from dated where (select count(*) from dated) > 1
order by substr(firstaired, 1, 4) = ?3 desc, firstaired limit 1`

// PreferOriginalDbserie re-resolves a series found by title when that title is
// shared by an original and its remake ("Charmed" 1998 and 2018). The name
// lookups take the first hit, which is the remake whenever its main name is
// the bare title. Releases follow the scene rule: the later show carries a
// year ("Charmed.2018.S02E03") and the bare name means the original. So the
// series aired in the release's year wins, otherwise the oldest.
func (m *ParseInfo) PreferOriginalDbserie(title *string) {
	if m.DbserieID == 0 || title == nil || *title == "" {
		return
	}

	// An empty slug would match every row whose slug was never populated.
	slug := logger.StringToSlugCached(*title)
	if slug == "" {
		return
	}

	year := logger.IntToString(m.Year)

	var id uint

	Scanrowsdyn(false, querySharedTitleSeries, &id, title, &slug, &year)

	if id != 0 {
		m.DbserieID = id
	}
}

// FindDbbookByAuthorFirst implements author-first lookup for books.
// Similar to FindDbalbumByArtistFirst, it tries to find an author in the database
// first, then searches for books by that author.
func (m *ParseInfo) FindDbbookByAuthorFirst() {
	// Use the original raw title (m.File) before parsing modified it
	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbbookID = 0
		return
	}

	// Clean up common NZB formatting from raw title
	rawTitle = cleanRawNZBTitle(rawTitle)

	var authorCache authorMiniCache

	// Try " - " first (standard format: "Author - Title")
	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialAuthor := strings.TrimSpace(before)

		potentialTitle := strings.TrimSpace(after)
		if m.tryFindAuthorAndBook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// The author at the end: "Title - Author", "Title, by Author".
	for _, sp := range authorLastSplits(rawTitle) {
		if m.tryFindAuthorAndBook(cachedResolveAuthor(&authorCache, sp[0]), &sp[1]) {
			return
		}
	}

	// Try "-" without spaces (scene format: "Author-Title-Quality-Year-Group")
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialAuthor := strings.TrimSpace(before)
		potentialTitle := strings.TrimSpace(after)

		potentialAuthor = sceneSepReplacer.Replace(potentialAuthor)
		potentialTitle = sceneSepReplacer.Replace(potentialTitle)
		// Clean up scene group from title
		potentialTitle = cleanSceneGroupFromAlbum(potentialTitle)
		if m.tryFindAuthorAndBook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// Try comma separator (some formats use "Author, Title")
	if before, after, ok := strings.Cut(rawTitle, ","); ok {
		potentialAuthor := strings.TrimSpace(before)

		potentialTitle := strings.TrimSpace(after)
		if m.tryFindAuthorAndBook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// If no split worked, try treating first two words as author (common for "FirstName LastName Title")
	if i1 := strings.IndexByte(rawTitle, ' '); i1 > 0 {
		if rest := rawTitle[i1+1:]; rest != "" {
			if i2 := strings.IndexByte(rest, ' '); i2 > 0 {
				potentialAuthor := logger.JoinStrings(rawTitle[:i1], " ", rest[:i2])

				potentialTitle := rest[i2+1:]
				if m.tryFindAuthorAndBook(
					cachedResolveAuthor(&authorCache, potentialAuthor),
					&potentialTitle,
				) {
					return
				}
			}
		}
	}

	// Try "Various Authors" for anthologies
	if m.tryFindVariousAuthorsBook(&rawTitle) {
		return
	}

	m.DbbookID = 0
}

// resolvedAuthor pairs a single resolved author name with its matching dbauthor IDs.
type resolvedAuthor struct {
	name string
	ids  []uint
}

// resolvedArtist pairs a single resolved artist name with its matching dbartist IDs.
type resolvedArtist struct {
	name string
	ids  []uint
}

// artistMiniCache is a small fixed-size linear cache for resolved artist lookups.
// It avoids the heap cost of a map for the ≤4 distinct artist names tried per FindDb call.
type artistMiniCache struct {
	keys [4]string
	vals [4][]resolvedArtist
	n    int
}

func (c *artistMiniCache) get(name string) ([]resolvedArtist, bool) {
	for iteration := range c.n {
		if c.keys[iteration] == name {
			return c.vals[iteration], true
		}
	}

	return nil, false
}

func (c *artistMiniCache) put(name string, val []resolvedArtist) {
	if !(c.n < len(c.keys)) {
		return
	}

	c.keys[c.n] = name
	c.vals[c.n] = val
	c.n++
}

// authorMiniCache is a small fixed-size linear cache for resolved author lookups.
type authorMiniCache struct {
	keys [4]string
	vals [4][]resolvedAuthor
	n    int
}

func (c *authorMiniCache) get(name string) ([]resolvedAuthor, bool) {
	for iteration := range c.n {
		if c.keys[iteration] == name {
			return c.vals[iteration], true
		}
	}

	return nil, false
}

func (c *authorMiniCache) put(name string, val []resolvedAuthor) {
	if !(c.n < len(c.keys)) {
		return
	}

	c.keys[c.n] = name
	c.vals[c.n] = val
	c.n++
}

// cachedResolveArtist wraps resolveArtistNamesForAlbum with a per-call cache so that
// repeated lookups for the same name within one search do not hit the DB twice.
func cachedResolveArtist(cache *artistMiniCache, name string) []resolvedArtist {
	if r, ok := cache.get(name); ok {
		return r
	}

	r := resolveArtistNamesForAlbum(name)

	cache.put(name, r)

	return r
}

// cachedResolveAuthor wraps resolveAuthorNames with a per-call cache.
func cachedResolveAuthor(cache *authorMiniCache, name string) []resolvedAuthor {
	if r, ok := cache.get(name); ok {
		return r
	}

	r := resolveAuthorNames(name)

	cache.put(name, r)

	return r
}

// for a (possibly multi-artist) name. Shared by tryFindArtistAndAlbum and
// tryFindArtistAndAlbumFromWantedList so that the artist DB lookups are not repeated
// when they fall back to their respective Stripped variants with the same artistName.
func resolveArtistNamesForAlbum(artistName string) []resolvedArtist {
	single, names := splitMultiArtist(artistName)
	if single != "" {
		var singleBuf [1]string

		singleBuf[0] = single
		names = singleBuf[:]
	}

	names = expandVANames(names)

	out := make([]resolvedArtist, 0, len(names))

	var (
		slug          string
		withPeriods   string
		ids, aliasIDs []uint
	)

	for nameIndex := range names {
		slug = logger.StringToSlugCached(names[nameIndex])
		withPeriods = addPeriodsToInitials(names[nameIndex])
		ids = Getrowssize[uint](
			false,
			"select count() from dbartists where name = ? COLLATE NOCASE or sort_name = ? COLLATE NOCASE or slug = NULLIF(?, '') or name = ? COLLATE NOCASE",
			"select id from dbartists where name = ? COLLATE NOCASE or sort_name = ? COLLATE NOCASE or slug = NULLIF(?, '') or name = ? COLLATE NOCASE",
			&names[nameIndex],
			&names[nameIndex],
			&slug,
			&withPeriods,
		)
		aliasIDs = Getrowssize[uint](
			false,
			"select count() from dbartist_aliases where alias = ? COLLATE NOCASE or slug = NULLIF(?, '')",
			"select dbartist_id from dbartist_aliases where alias = ? COLLATE NOCASE or slug = NULLIF(?, '')",
			&names[nameIndex],
			&slug,
		)

		ids = append(ids, aliasIDs...)
		if len(ids) > 0 {
			out = append(out, resolvedArtist{name: names[nameIndex], ids: ids})
		}
	}

	return out
}

// resolveAuthorNames splits a (possibly multi-author) string, computes slug and
// period-initial variant for each part, queries dbauthors, and returns only the
// parts that were actually found in the database.
// Shared by tryFindAuthorAndBook, tryFindAuthorAndBookFromWantedList,
// tryFindAuthorAndAudiobook, and tryFindAuthorAndAudiobookFromWantedList so that
// StringToSlug + addPeriodsToInitials + GetrowsN are not repeated per function.
func resolveAuthorNames(authorName string) []resolvedAuthor {
	if out := resolveAuthorNamesAsIs(authorName); len(out) > 0 {
		return out
	}

	// Catalogue order: "Follett, Ken", "Follett  Ken" (the double space
	// would otherwise make two authors).
	if swapped := swappedAuthorName(authorName); swapped != "" {
		if ids := authorIDsByName(swapped); len(ids) > 0 {
			return []resolvedAuthor{{name: swapped, ids: ids}}
		}
	}

	return nil
}

func resolveAuthorNamesAsIs(authorName string) []resolvedAuthor {
	single, parts := splitMultiArtist(authorName)

	if single != "" {
		if ids := authorIDsByName(single); len(ids) > 0 {
			return []resolvedAuthor{{name: single, ids: ids}}
		}

		return nil
	}

	out := make([]resolvedAuthor, 0, len(parts))

	for partIndex := range parts {
		if ids := authorIDsByName(parts[partIndex]); len(ids) > 0 {
			out = append(out, resolvedAuthor{name: parts[partIndex], ids: ids})
		}
	}

	return out
}

var (
	// bookTitleTags are what release names add after a book's title:
	// "(v5.0)", "[epub]", ".ebook.german.epub", " (Retail)".
	bookTitleTags = regexp.MustCompile(
		`(?i)(?:[\s.]*[\(\[]\s*(?:v\d+(?:\.\d+)?[a-z]?|retail|neu|html|epub|mobi|azw3?|pdf|uk|us)\s*[\)\]]` +
			`|[\s.]+(?:ebook|german|deutsch|epub|mobi|azw3?|pdf|retail|html|rar|yenc|v\d+(?:\.\d+)?))+\s*$`,
	)
	// bookTitleLead is a series and number, or a year, before a title part:
	// "[Century Trilogy 02]", "Kingsbridge 01", "021", "1978".
	bookTitleLead = regexp.MustCompile(`^\s*(?:\[[^\]]*\]|\d+)\s*`)
)

// bookTitleCandidates are the titles the title part of a release name may
// name a book by, the whole first: without the tags at its end, then each
// of its " - " parts (the series and number, the year and the subtitle
// around the title: "Kingsbridge 03 - Das Fundament der Ewigkeit",
// "1978 - Die Nadel", "Never - Die letzte Entscheidung"). Each also with
// and without a leading "The" ("Hammer of Eden The" too). Matched exactly,
// so a part that is only a series name matches no book unless a book has
// that title.
func bookTitleCandidates(title string) []string {
	out := make([]string, 0, 4)
	add := func(t string) {
		t = logger.JoinStringsSep(
			strings.Fields(stripTrailingBrackets(bookTitleTags.ReplaceAllString(t, ""))),
			" ",
		)
		if t == "" || isNumericTitle(t) || slices.Contains(out, t) {
			return
		}

		out = append(out, t)
		if rest, ok := strings.CutSuffix(t, " The"); ok && rest != "" {
			t = logger.JoinStrings("The ", rest)
			out = append(out, t)
		}

		// With and without a leading "The": "The Armor of Light" is
		// "Armor of Light", "Pillars of the Earth" is "The Pillars of the Earth".
		if rest, ok := strings.CutPrefix(t, "The "); ok || logger.HasPrefixI(t, "the ") {
			if !ok {
				rest = t[4:]
			}

			if !slices.Contains(out, rest) {
				out = append(out, rest)
			}
		} else if !slices.Contains(out, logger.JoinStrings("The ", t)) {
			out = append(out, logger.JoinStrings("The ", t))
		}
	}

	add(title)
	add(bookTitleLead.ReplaceAllString(title, ""))

	if parts := strings.Split(bookTitleTags.ReplaceAllString(title, ""), " - "); len(parts) > 1 {
		for partIndex := range parts {
			p := parts[partIndex]
			add(p)
			add(bookTitleLead.ReplaceAllString(p, ""))
		}
	}

	return out
}

// authorLastSplits splits a release name with the author at the end into
// author and title: at the last " - " and at a last " by ".
func authorLastSplits(raw string) [][2]string {
	var out [][2]string

	if i := strings.LastIndex(raw, " - "); i > 0 {
		out = append(out, [2]string{strings.TrimSpace(raw[i+3:]), strings.TrimSpace(raw[:i])})
	}

	if i := logger.LastIndexI(raw, " by "); i > 0 {
		out = append(
			out,
			[2]string{
				strings.TrimSpace(raw[i+4:]),
				strings.TrimRight(strings.TrimSpace(raw[:i]), " ,"),
			},
		)
	}

	return out
}

func isNumericTitle(t string) bool {
	return strings.Trim(t, "0123456789. ") == ""
}

// authorIDsByName returns the dbauthors named name (also by slug or with
// periods after initials).
func authorIDsByName(name string) []uint {
	slug := logger.StringToSlugCached(name)
	withPeriods := addPeriodsToInitials(name)

	return Getrowssize[uint](
		false,
		"select count() from dbauthors where name = ? COLLATE NOCASE or slug = NULLIF(?, '') or name = ? COLLATE NOCASE",
		"select id from dbauthors where name = ? COLLATE NOCASE or slug = NULLIF(?, '') or name = ? COLLATE NOCASE",
		name,
		&slug,
		&withPeriods,
	)
}

// swappedAuthorName turns a name in catalogue order into first name, last
// name: "Follett, Ken", "Follett  Ken" and "Follett Ken" are "Ken Follett".
// "" for anything else (one word, several commas, three or more words
// without a comma).
func swappedAuthorName(name string) string {
	if last, first, ok := strings.Cut(name, ","); ok {
		last, first = logger.JoinStringsSep(
			strings.Fields(last),
			" ",
		), logger.JoinStringsSep(
			strings.Fields(first),
			" ",
		)
		if last == "" || first == "" || strings.Contains(first, ",") {
			return ""
		}

		return logger.JoinStrings(first, " ", last)
	}

	if f := strings.Fields(name); len(f) == 2 {
		return logger.JoinStrings(f[1], " ", f[0])
	}

	return ""
}

// tryFindVariousAuthorsBook attempts to find a book with "Various Authors" or similar.
// This is a fallback for anthology collections where no author is in the title.
func (m *ParseInfo) tryFindVariousAuthorsBook(bookTitle *string) bool {
	if (*bookTitle) == "" {
		return false
	}

	sluggedTitle := logger.StringToSlugCached(*bookTitle)

	for variousAuthorNameIndex := range variousAuthorNames {
		var authorID uint

		// Try to find this author variation
		Scanrowsdyn(
			false,
			"select id from dbauthors where name = ? COLLATE NOCASE or slug = NULLIF(?, '')",
			&authorID,
			&variousAuthorNames[variousAuthorNameIndex],
			&variousAuthorSlugs[variousAuthorNameIndex],
		)

		if authorID == 0 {
			continue
		}

		// Try to find book by this author
		Scanrowsdyn(false,
			`SELECT b.id FROM dbbooks b
			 JOIN dbbook_authors ba ON b.id = ba.dbbook_id
			 WHERE ba.dbauthor_id = ?
			 AND (b.title = ? COLLATE NOCASE OR b.slug = NULLIF(?, ''))
			 LIMIT 1`,
			&m.DbbookID, &authorID, bookTitle, &sluggedTitle)

		if m.DbbookID != 0 {
			m.Artist = variousAuthorNames[variousAuthorNameIndex]
			return true
		}

		// Try partial match
		Scanrowsdyn(false,
			`SELECT b.id FROM dbbooks b
			 JOIN dbbook_authors ba ON b.id = ba.dbbook_id
			 WHERE ba.dbauthor_id = ?
			 AND (b.title LIKE ? COLLATE NOCASE OR b.slug LIKE NULLIF(?, '%%'))
			 LIMIT 1`,
			&m.DbbookID, &authorID, logger.JoinStrings("%", (*bookTitle), "%"), logger.JoinStrings("%", sluggedTitle, "%"))

		if m.DbbookID != 0 {
			m.Artist = variousAuthorNames[variousAuthorNameIndex]
			return true
		}
	}

	return false
}

// tryFindAuthorAndBook attempts to find an author in the database and then find their book.
// Also handles multi-author names by splitting and trying each author individually.
func (m *ParseInfo) tryFindAuthorAndBook(resolved []resolvedAuthor, bookTitle *string) bool {
	if len(resolved) == 0 || (*bookTitle) == "" {
		return false
	}

	sluggedTitle := logger.StringToSlugCached(*bookTitle)
	doPrefixMatch := strings.Count(*bookTitle, " ") >= 2
	candidates := bookTitleCandidates(*bookTitle)

	for resolvedIndex := range resolved {
		for idIndex := range resolved[resolvedIndex].ids {
			// The title or one of its parts, by the title or an alternate title.
			for c := range candidates {
				slug := logger.StringToSlugCached(candidates[c])
				Scanrowsdyn(
					false,
					`SELECT b.id FROM dbbooks b
					 JOIN dbbook_authors ba ON b.id = ba.dbbook_id
					 WHERE ba.dbauthor_id = ?
					 AND (b.title = ? COLLATE NOCASE OR b.slug = NULLIF(?, ''))
					 UNION ALL
					 SELECT bt.dbbook_id FROM dbbook_titles bt
					 JOIN dbbook_authors ba ON bt.dbbook_id = ba.dbbook_id
					 WHERE ba.dbauthor_id = ?
					 AND (bt.title = ? COLLATE NOCASE OR bt.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbbookID,
					&resolved[resolvedIndex].ids[idIndex],
					&candidates[c],
					&slug,
					&resolved[resolvedIndex].ids[idIndex],
					&candidates[c],
					&slug,
				)

				if m.DbbookID != 0 {
					m.Artist = resolved[resolvedIndex].name
					return true
				}
			}

			// Try word-skipping: fetch all book titles for this author once, then
			// match word-prefixes of bookTitle in Go (same rules as albums/audiobooks).
			if !doPrefixMatch {
				continue
			}

			candidates := Getrowssize[syncops.DbstaticTwoStringOneInt](
				false,
				`SELECT count() FROM dbbooks b JOIN dbbook_authors ba ON b.id = ba.dbbook_id WHERE ba.dbauthor_id = ?`,
				`SELECT b.title, b.slug, b.id FROM dbbooks b
					 JOIN dbbook_authors ba ON b.id = ba.dbbook_id
					 WHERE ba.dbauthor_id = ?`,
				&resolved[resolvedIndex].ids[idIndex],
			)

			candidates = append(candidates, Getrowssize[syncops.DbstaticTwoStringOneInt](
				false,
				`SELECT count() FROM dbbook_titles bt JOIN dbbook_authors ba ON bt.dbbook_id = ba.dbbook_id WHERE ba.dbauthor_id = ?`,
				`SELECT bt.title, bt.slug, bt.dbbook_id FROM dbbook_titles bt
					 JOIN dbbook_authors ba ON bt.dbbook_id = ba.dbbook_id
					 WHERE ba.dbauthor_id = ?`,
				&resolved[resolvedIndex].ids[idIndex],
			)...)

			l := longestPrefixMatch(
				*bookTitle,
				sluggedTitle,
				len(candidates),
				func(l int) (string, string) {
					return candidates[l].Str1, candidates[l].Str2
				},
			)
			if l == -1 {
				continue
			}

			m.DbbookID = candidates[l].Num
			m.Artist = resolved[resolvedIndex].name

			return true
		}
	}

	if stripped := stripTrailingBrackets(*bookTitle); stripped != "" && stripped != (*bookTitle) {
		return m.tryFindAuthorAndBook(resolved, &stripped)
	}

	return false
}

// FindDbbookByAuthorFirstFromWantedList searches for a book by author name,
// prioritizing dbbooks that are already in the user's wanted list (books table).
func (m *ParseInfo) FindDbbookByAuthorFirstFromWantedList(listnames []string) {
	if len(listnames) == 0 {
		m.DbbookID = 0
		return
	}

	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbbookID = 0
		return
	}

	rawTitle = cleanRawNZBTitle(rawTitle)

	var authorCache authorMiniCache

	// Try " - " first (standard format: "Author - Title")
	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialAuthor := strings.TrimSpace(before)

		potentialTitle := strings.TrimSpace(after)
		if m.tryFindAuthorAndBookFromWantedList(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
			listnames,
		) {
			return
		}
	}

	// The author at the end: "Title - Author", "Title, by Author".
	for _, sp := range authorLastSplits(rawTitle) {
		if m.tryFindAuthorAndBookFromWantedList(
			cachedResolveAuthor(&authorCache, sp[0]),
			&sp[1],
			listnames,
		) {
			return
		}
	}

	// Try "-" without spaces (scene format)
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialAuthor := strings.TrimSpace(before)
		potentialTitle := strings.TrimSpace(after)

		potentialAuthor = sceneSepReplacer.Replace(potentialAuthor)
		potentialTitle = sceneSepReplacer.Replace(potentialTitle)

		potentialTitle = cleanSceneGroupFromAlbum(potentialTitle)
		if m.tryFindAuthorAndBookFromWantedList(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
			listnames,
		) {
			return
		}
	}

	m.DbbookID = 0
}

// tryFindAuthorAndBookFromWantedList attempts to find a book by author name,
// prioritizing dbbooks that are in the user's wanted list.
func (m *ParseInfo) tryFindAuthorAndBookFromWantedList(
	resolved []resolvedAuthor,
	bookTitle *string,
	listnames []string,
) bool {
	if len(resolved) == 0 || (*bookTitle) == "" || len(listnames) == 0 {
		return false
	}

	sluggedTitle := logger.StringToSlugCached(*bookTitle)
	doPrefixMatch := strings.Count(*bookTitle, " ") >= 2
	candidates := bookTitleCandidates(*bookTitle)

	for resolvedIndex := range resolved {
		for idIndex := range resolved[resolvedIndex].ids {
			for listnameIndex := range listnames {
				// The title or one of its parts, by the title or an alternate
				// title (the German one of an English book).
				for c := range candidates {
					slug := logger.StringToSlugCached(candidates[c])
					Scanrowsdyn(
						false,
						`SELECT bk.dbbook_id FROM books bk
						 JOIN dbbook_authors ba ON bk.dbbook_id = ba.dbbook_id
						 JOIN dbbooks db ON db.id = bk.dbbook_id
						 WHERE ba.dbauthor_id = ?
						 AND bk.listname = ? COLLATE NOCASE
						 AND (db.title = ? COLLATE NOCASE OR db.slug = NULLIF(?, '')
						   OR EXISTS (SELECT 1 FROM dbbook_titles bt WHERE bt.dbbook_id = db.id
						     AND (bt.title = ? COLLATE NOCASE OR bt.slug = NULLIF(?, ''))))
						 LIMIT 1`,
						&m.DbbookID,
						&resolved[resolvedIndex].ids[idIndex],
						&listnames[listnameIndex],
						&candidates[c],
						&slug,
						&candidates[c],
						&slug,
					)

					if m.DbbookID == 0 {
						continue
					}

					m.Artist = resolved[resolvedIndex].name
					m.BookID = m.getBookIDByDbbookAndList(&listnames[listnameIndex])

					return true
				}

				// Try word-skipping: fetch the author's books on this list once,
				// then match word-prefixes of bookTitle in Go.
				if !doPrefixMatch {
					continue
				}

				candidates := Getrowssize[syncops.DbstaticTwoStringOneInt](
					false,
					`SELECT count() FROM books bk JOIN dbbook_authors ba ON bk.dbbook_id = ba.dbbook_id JOIN dbbooks db ON db.id = bk.dbbook_id WHERE ba.dbauthor_id = ? AND bk.listname = ? COLLATE NOCASE`,
					`SELECT db.title, db.slug, db.id FROM books bk
					 JOIN dbbook_authors ba ON bk.dbbook_id = ba.dbbook_id
					 JOIN dbbooks db ON db.id = bk.dbbook_id
					 WHERE ba.dbauthor_id = ? AND bk.listname = ? COLLATE NOCASE`,
					&resolved[resolvedIndex].ids[idIndex],
					&listnames[listnameIndex],
				)

				l := longestPrefixMatch(
					*bookTitle,
					sluggedTitle,
					len(candidates),
					func(l int) (string, string) {
						return candidates[l].Str1, candidates[l].Str2
					},
				)
				if l == -1 {
					continue
				}

				m.DbbookID = candidates[l].Num
				m.Artist = resolved[resolvedIndex].name
				m.BookID = m.getBookIDByDbbookAndList(&listnames[listnameIndex])

				return true
			}
		}
	}

	if stripped := stripTrailingBrackets(*bookTitle); stripped != "" && stripped != (*bookTitle) {
		return m.tryFindAuthorAndBookFromWantedList(resolved, &stripped, listnames)
	}

	return false
}

// getBookIDByDbbookAndList retrieves the book ID from the books table.
func (m *ParseInfo) getBookIDByDbbookAndList(listname *string) uint {
	var bookID uint

	Scanrowsdyn(false,
		"SELECT id FROM books WHERE dbbook_id = ? AND listname = ? COLLATE NOCASE",
		&bookID, &m.DbbookID, listname)

	return bookID
}

// FindDbbookByTitle searches for a book by title in the database or cache.
// It looks for matches in both the main dbbooks table and dbbook_titles table.
// If Artist field is populated, it also filters by author name.
func (m *ParseInfo) FindDbbookByTitle() {
	if m.Title == "" {
		m.DbbookID = 0
		return
	}

	sluggedTitle := logger.StringToSlugCached(m.Title)

	// If artist (author) is provided, search by both title and author
	if m.Artist != "" {
		if config.GetSettingsGeneral().UseMediaCache {
			// Search in main book cache with author filtering
			books := GetCachedThreeStringArr(logger.CacheDBBook, false, true)
			for bookIndex := range books {
				if !titleOrSlugEqual(books[bookIndex].Str1, books[bookIndex].Str2, m.Title, sluggedTitle) {
					continue
				}

				if m.bookHasAuthor(&books[bookIndex].Num2) {
					m.DbbookID = books[bookIndex].Num2
					return
				}
			}

			// Search in book titles cache with author filtering
			bookTitles := GetCachedTwoStringArr(logger.CacheTitlesBook, false, true)
			for bookTitleIndex := range bookTitles {
				if !titleOrSlugEqual(
					bookTitles[bookTitleIndex].Str1,
					bookTitles[bookTitleIndex].Str2,
					m.Title,
					sluggedTitle,
				) {
					continue
				}

				if m.bookHasAuthor(&bookTitles[bookTitleIndex].Num) {
					m.DbbookID = bookTitles[bookTitleIndex].Num
					return
				}
			}

			m.DbbookID = 0

			return
		}

		// Try main books table with author join
		Scanrowsdyn(false,
			`SELECT b.id FROM dbbooks b
			 WHERE (b.title = ? COLLATE NOCASE OR b.slug = NULLIF(?, ''))
			 AND `+bookAuthorMatchSQL+`
			 LIMIT 1`,
			&m.DbbookID, &m.Title, &sluggedTitle, &m.Artist)

		if m.DbbookID != 0 {
			return
		}

		// Try alternate titles with author join
		Scanrowsdyn(false,
			`SELECT bt.dbbook_id FROM dbbook_titles bt
			 JOIN dbbooks b ON bt.dbbook_id = b.id
			 WHERE (bt.title = ? COLLATE NOCASE OR bt.slug = NULLIF(?, ''))
			 AND `+bookAuthorMatchSQL+`
			 LIMIT 1`,
			&m.DbbookID, &m.Title, &sluggedTitle, &m.Artist)

		return
	}

	// Fallback to title-only search if no artist provided
	if config.GetSettingsGeneral().UseMediaCache {
		// Search in main book cache
		arr := GetCachedThreeStringArr(logger.CacheDBBook, false, true)
		for elementIndex := range arr {
			if titleOrSlugEqual(arr[elementIndex].Str1, arr[elementIndex].Str2, m.Title, sluggedTitle) {
				m.DbbookID = arr[elementIndex].Num2
				return
			}
		}

		// Search in book titles cache
		bookTitles := GetCachedTwoStringArr(logger.CacheTitlesBook, false, true)
		for bookTitleIndex2 := range bookTitles {
			if titleOrSlugEqual(bookTitles[bookTitleIndex2].Str1, bookTitles[bookTitleIndex2].Str2, m.Title, sluggedTitle) {
				m.DbbookID = bookTitles[bookTitleIndex2].Num
				return
			}
		}

		m.DbbookID = 0

		return
	}

	// Try main books table
	Scanrowsdyn(
		false,
		"select id from dbbooks where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbbookID,
		&m.Title,
		&sluggedTitle,
	)

	if m.DbbookID != 0 {
		return
	}

	// Try alternate titles
	Scanrowsdyn(
		false,
		"select dbbook_id from dbbook_titles where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbbookID,
		&m.Title,
		&sluggedTitle,
	)
}

// FindDbaudiobookByTitle searches for an audiobook by title in the database or cache.
// It looks for matches in both the main dbaudiobooks table and dbaudiobook_titles table.
// If Artist field is populated, it also filters by author name.
func (m *ParseInfo) FindDbaudiobookByTitle() {
	if m.Title == "" {
		m.DbaudiobookID = 0
		return
	}

	sluggedTitle := logger.StringToSlugCached(m.Title)

	// If artist (author) is provided, search by both title and author
	if m.Artist != "" {
		if config.GetSettingsGeneral().UseMediaCache {
			// Search in main audiobook cache with author filtering
			audiobooks := GetCachedThreeStringArr(logger.CacheDBAudiobook, false, true)
			for audiobookIndex := range audiobooks {
				if !titleOrSlugEqual(
					audiobooks[audiobookIndex].Str1,
					audiobooks[audiobookIndex].Str2,
					m.Title,
					sluggedTitle,
				) {
					continue
				}

				// Verify author matches
				var authorMatches bool

				Scanrowsdyn(false,
					`SELECT EXISTS(
						SELECT 1 FROM dbaudiobook_authors aa
						JOIN dbauthors a ON aa.dbauthor_id = a.id
						WHERE aa.dbaudiobook_id = ? AND a.name = ? COLLATE NOCASE
					)`,
					&authorMatches, &audiobooks[audiobookIndex].Num2, &m.Artist)

				if authorMatches {
					m.DbaudiobookID = audiobooks[audiobookIndex].Num2
					return
				}
			}

			// Search in audiobook titles cache with author filtering
			audiobookTitles := GetCachedTwoStringArr(logger.CacheTitlesAudiobook, false, true)
			for audiobookTitleIndex := range audiobookTitles {
				if !titleOrSlugEqual(
					audiobookTitles[audiobookTitleIndex].Str1,
					audiobookTitles[audiobookTitleIndex].Str2,
					m.Title,
					sluggedTitle,
				) {
					continue
				}

				// Verify author matches
				var authorMatches bool

				Scanrowsdyn(false,
					`SELECT EXISTS(
						SELECT 1 FROM dbaudiobook_authors aa
						JOIN dbauthors a ON aa.dbauthor_id = a.id
						WHERE aa.dbaudiobook_id = ? AND a.name = ? COLLATE NOCASE
					)`,
					&authorMatches, &audiobookTitles[audiobookTitleIndex].Num, &m.Artist)

				if authorMatches {
					m.DbaudiobookID = audiobookTitles[audiobookTitleIndex].Num
					return
				}
			}

			m.DbaudiobookID = 0

			return
		}

		// Try main audiobooks table with author join
		Scanrowsdyn(false,
			`SELECT ab.id FROM dbaudiobooks ab
			 JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id
			 JOIN dbauthors a ON aa.dbauthor_id = a.id
			 WHERE (ab.title = ? COLLATE NOCASE OR ab.slug = NULLIF(?, ''))
			 AND a.name = ? COLLATE NOCASE
			 LIMIT 1`,
			&m.DbaudiobookID, &m.Title, &sluggedTitle, &m.Artist)

		if m.DbaudiobookID != 0 {
			return
		}

		// Try alternate titles with author join
		Scanrowsdyn(false,
			`SELECT abt.dbaudiobook_id FROM dbaudiobook_titles abt
			 JOIN dbaudiobook_authors aa ON abt.dbaudiobook_id = aa.dbaudiobook_id
			 JOIN dbauthors a ON aa.dbauthor_id = a.id
			 WHERE (abt.title = ? COLLATE NOCASE OR abt.slug = NULLIF(?, ''))
			 AND a.name = ? COLLATE NOCASE
			 LIMIT 1`,
			&m.DbaudiobookID, &m.Title, &sluggedTitle, &m.Artist)

		return
	}

	// Fallback to title-only search if no artist provided
	if config.GetSettingsGeneral().UseMediaCache {
		// Search in main audiobook cache
		audiobooks := GetCachedThreeStringArr(logger.CacheDBAudiobook, false, true)
		for audiobookIndex2 := range audiobooks {
			if titleOrSlugEqual(audiobooks[audiobookIndex2].Str1, audiobooks[audiobookIndex2].Str2, m.Title, sluggedTitle) {
				m.DbaudiobookID = audiobooks[audiobookIndex2].Num2
				return
			}
		}

		// Search in audiobook titles cache
		audiobookTitles := GetCachedTwoStringArr(logger.CacheTitlesAudiobook, false, true)
		for audiobookTitleIndex2 := range audiobookTitles {
			if titleOrSlugEqual(
				audiobookTitles[audiobookTitleIndex2].Str1,
				audiobookTitles[audiobookTitleIndex2].Str2,
				m.Title,
				sluggedTitle,
			) {
				m.DbaudiobookID = audiobookTitles[audiobookTitleIndex2].Num
				return
			}
		}

		m.DbaudiobookID = 0

		return
	}

	// Try main audiobooks table
	Scanrowsdyn(
		false,
		"select id from dbaudiobooks where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbaudiobookID,
		&m.Title,
		&sluggedTitle,
	)

	if m.DbaudiobookID != 0 {
		return
	}

	// Try alternate titles
	Scanrowsdyn(
		false,
		"select dbaudiobook_id from dbaudiobook_titles where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbaudiobookID,
		&m.Title,
		&sluggedTitle,
	)
}

// FindDbalbumByTitle searches for an album by title in the database or cache.
// It looks for matches in both the main dbalbums table and dbalbum_titles table.
func (m *ParseInfo) FindDbalbumByTitle() {
	if m.Title == "" {
		m.DbalbumID = 0
		return
	}

	sluggedTitle := logger.StringToSlugCached(m.Title)

	// If artist is provided, search by both artist and album. The artist may be
	// a name, sort name or alias - the cache and DB paths accept the same set.
	if m.Artist != "" {
		if config.GetSettingsGeneral().UseMediaCache {
			// Search in main album cache with artist filtering
			albums := GetCachedThreeStringArr(logger.CacheDBAlbum, false, true)
			for albumIndex := range albums {
				if titleOrSlugEqual(albums[albumIndex].Str1, albums[albumIndex].Str2, m.Title, sluggedTitle) &&
					m.albumHasArtist(&albums[albumIndex].Num2) {
					m.DbalbumID = albums[albumIndex].Num2
					return
				}
			}

			// Search in album titles cache with artist filtering
			albumTitles := GetCachedTwoStringArr(logger.CacheTitlesAlbum, false, true)
			for albumTitleIndex := range albumTitles {
				if titleOrSlugEqual(
					albumTitles[albumTitleIndex].Str1,
					albumTitles[albumTitleIndex].Str2,
					m.Title,
					sluggedTitle,
				) &&
					m.albumHasArtist(&albumTitles[albumTitleIndex].Num) {
					m.DbalbumID = albumTitles[albumTitleIndex].Num
					return
				}
			}

			m.DbalbumID = 0

			return
		}

		// Try main albums table with artist join
		Scanrowsdyn(false,
			`SELECT a.id FROM dbalbums a
			 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
			 WHERE (a.title = ? COLLATE NOCASE OR a.slug = NULLIF(?, ''))
			 AND aa.dbartist_id IN (`+albumArtistIDsSQL+`)
			 LIMIT 1`,
			&m.DbalbumID, &m.Title, &sluggedTitle, &m.Artist, &m.Artist, &m.Artist)

		if m.DbalbumID != 0 {
			return
		}

		// Try alternate titles with artist join
		Scanrowsdyn(false,
			`SELECT at.dbalbum_id FROM dbalbum_titles at
			 JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id
			 WHERE (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
			 AND aa.dbartist_id IN (`+albumArtistIDsSQL+`)
			 LIMIT 1`,
			&m.DbalbumID, &m.Title, &sluggedTitle, &m.Artist, &m.Artist, &m.Artist)

		return
	}

	// Fallback to title-only search if no artist provided
	if config.GetSettingsGeneral().UseMediaCache {
		// Search in main album cache
		albums := GetCachedThreeStringArr(logger.CacheDBAlbum, false, true)
		for albumIndex2 := range albums {
			if titleOrSlugEqual(albums[albumIndex2].Str1, albums[albumIndex2].Str2, m.Title, sluggedTitle) {
				m.DbalbumID = albums[albumIndex2].Num2
				return
			}
		}

		// Search in album titles cache
		albumTitles := GetCachedTwoStringArr(logger.CacheTitlesAlbum, false, true)
		for albumTitleIndex2 := range albumTitles {
			if titleOrSlugEqual(albumTitles[albumTitleIndex2].Str1, albumTitles[albumTitleIndex2].Str2, m.Title, sluggedTitle) {
				m.DbalbumID = albumTitles[albumTitleIndex2].Num
				return
			}
		}

		m.DbalbumID = 0

		return
	}

	// Try main albums table
	Scanrowsdyn(
		false,
		"select id from dbalbums where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbalbumID,
		&m.Title,
		&sluggedTitle,
	)

	if m.DbalbumID != 0 {
		return
	}

	// Try alternate titles
	Scanrowsdyn(
		false,
		"select dbalbum_id from dbalbum_titles where title = ? COLLATE NOCASE or slug = NULLIF(?, '')",
		&m.DbalbumID,
		&m.Title,
		&sluggedTitle,
	)
}

// bookAuthorMatchSQL is true when the book aliased "b" is credited to the
// author named by its single parameter - as primary author (dbbooks.dbauthor_id)
// or via dbbook_authors (co-authors, editors, ...).
const bookAuthorMatchSQL = `EXISTS(SELECT 1 FROM dbauthors a WHERE a.name = ? COLLATE NOCASE
	AND (a.id = b.dbauthor_id OR a.id IN (SELECT dbauthor_id FROM dbbook_authors WHERE dbbook_id = b.id)))`

// bookHasAuthor reports whether dbbookID is credited to m.Artist.
func (m *ParseInfo) bookHasAuthor(dbbookID *uint) bool {
	var ok bool

	Scanrowsdyn(false,
		`SELECT `+bookAuthorMatchSQL+` FROM dbbooks b WHERE b.id = ?`,
		&ok, &m.Artist, dbbookID)

	return ok
}

// albumArtistIDsSQL selects the dbartist IDs an artist string refers to: by
// name, sort name or alias. It takes the artist three times.
const albumArtistIDsSQL = `SELECT id FROM dbartists WHERE name = ? COLLATE NOCASE OR sort_name = ? COLLATE NOCASE
	UNION SELECT dbartist_id FROM dbartist_aliases WHERE alias = ? COLLATE NOCASE`

// albumHasArtist reports whether dbalbumID is credited to m.Artist.
func (m *ParseInfo) albumHasArtist(dbalbumID *uint) bool {
	var ok bool

	Scanrowsdyn(
		false,
		`SELECT EXISTS(SELECT 1 FROM dbalbum_artists WHERE dbalbum_id = ? AND dbartist_id IN (`+albumArtistIDsSQL+`))`,
		&ok,
		dbalbumID,
		&m.Artist,
		&m.Artist,
		&m.Artist,
	)

	return ok
}

// titleOrSlugEqual reports whether a cached title/slug pair matches the wanted
// title or slug. An empty wanted slug never matches: unpopulated slug columns
// are "" too, so it would otherwise match an arbitrary row.
func titleOrSlugEqual(title, slug, wantTitle, wantSlug string) bool {
	return strings.EqualFold(title, wantTitle) ||
		(wantSlug != "" && strings.EqualFold(slug, wantSlug))
}

// collapseSpaces reduces consecutive spaces to a single space in one pooled-buffer
// pass, avoiding the repeated-ReplaceAll loop that allocates on every iteration.
func collapseSpaces(s string) string {
	if !strings.Contains(s, "  ") {
		return s
	}

	buf := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(buf)

	prevSpace := false
	for iteration := range len(s) {
		c := s[iteration]
		if c == ' ' {
			if !prevSpace {
				buf.WriteByte(' ')
			}

			prevSpace = true
		} else {
			buf.WriteByte(c)

			prevSpace = false
		}
	}

	return buf.String()
}

// decodeHTMLEntities decodes common HTML entities found in NZB titles.
func decodeHTMLEntities(s string) string {
	return htmlEntityReplacer.Replace(s)
}

// fixMojibake fixes common UTF-8 characters that were incorrectly decoded as Latin-1.
// This happens when UTF-8 bytes are interpreted as ISO-8859-1/Windows-1252.
func fixMojibake(s string) string {
	return mojibakeReplacer.Replace(s)
}

// cleanRawNZBTitle cleans up common NZB formatting from a raw title string.
// It removes quality indicators, format tags, year patterns, and scene tags
// to get a cleaner "Artist - Album" string for database lookup.
func cleanRawNZBTitle(title string) string {
	// Decode HTML entities (common in NZB titles)
	title = decodeHTMLEntities(title)

	// Fix common mojibake/encoding issues (UTF-8 displayed as Latin-1)
	title = fixMojibake(title)

	// Replace underscores and dots with spaces (scene format)
	if !strings.Contains(title, " ") && strings.ContainsAny(title, "_.") {
		title = sceneSepReplacer.Replace(title)
	}

	// Remove common quality/format indicators at the end
	for cleanPatternIndex := range cleanPatterns {
		_, titleWord := titleWordCleanPatterns[cleanPatterns[cleanPatternIndex]]

		for titleCleanSepIndex := range titleCleanSeps {
			if titleWord && titleCleanSeps[titleCleanSepIndex] == " " {
				continue
			}

			idx := logger.LastIndexI(title, logger.JoinStrings(titleCleanSeps[titleCleanSepIndex], cleanPatterns[cleanPatternIndex]))
			if idx == -1 {
				continue
			}

			// "Artist-Live" keeps its album; only strip when an artist part remains.
			if titleWord && !strings.ContainsRune(title[:idx], '-') {
				continue
			}

			endIdx := idx + len(titleCleanSeps[titleCleanSepIndex]) + len(cleanPatterns[cleanPatternIndex])
			if endIdx == len(title) ||
				(endIdx < len(title) && (title[endIdx] == ' ' || title[endIdx] == '-')) {
				title = title[:idx]
				break
			}
		}
	}

	// Remove year pattern at end like (2020) or [2020] or -2020
	if loc := globalCache.setRegexp(`[\s\-\[\(]*(19|20)\d{2}[\]\)]*\s*$`, 0).
		FindStringIndex(title); loc != nil {
		title = title[:loc[0]]
	}

	// Remove common audiobook/music markers
	if loc := globalCache.setRegexp(`(?i)\s*\[(?:audiobook|audio\s*book|ebook|e-book)\]\s*$`, 0).
		FindStringIndex(title); loc != nil {
		title = title[:loc[0]]
	}

	// Normalize "Vol.N" / "Vol N" / "Volume N" volume indicators (scene releases often use "Vol.58"
	// while the DB stores "58" as the album number). Replace with just the number.
	if loc := globalCache.setRegexp(`(?i)\bVol(?:ume)?\.?\s*(\d+)\b`, 0).
		FindStringSubmatchIndex(title); loc != nil {
		title = logger.JoinStrings(title[:loc[0]], title[loc[2]:loc[3]], title[loc[1]:])
	}

	// Note: Don't remove scene groups here - they're handled during artist/album splitting
	// The tryFindArtistAndAlbum function uses partial matching for album titles

	return strings.TrimSpace(collapseSpaces(title))
}

// FindDbalbumByArtistFirst implements artist-first lookup for music albums.
// Instead of relying on perfect parsing, it tries to find an artist in the database
// first using different parts of the title string, then searches for albums by that artist.
// This approach is more robust for NZB titles that may not parse cleanly.
func (m *ParseInfo) FindDbalbumByArtistFirst() {
	// Use the original raw title (m.File) before parsing modified it
	// Fall back to m.Title if m.File is empty
	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbalbumID = 0
		return
	}

	// Clean up common NZB formatting from raw title
	rawTitle = cleanRawNZBTitle(rawTitle)

	var artistCache artistMiniCache

	var potentialArtist, potentialAlbum string

	// Try " - " first (standard format: "Artist - Album")
	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialArtist = strings.TrimSpace(before)

		potentialAlbum = strings.TrimSpace(after)
		if m.tryFindArtistAndAlbum(
			cachedResolveArtist(&artistCache, potentialArtist),
			&potentialAlbum,
		) {
			return
		}
	}

	// Try "-" without spaces (scene format: "Artist-Album-Quality-Year-Group")
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialArtist = strings.TrimSpace(before)
		potentialAlbum = strings.TrimSpace(after)
		// Replace dots with spaces for scene format
		potentialArtist = sceneSepReplacer.Replace(potentialArtist)
		potentialAlbum = sceneSepReplacer.Replace(potentialAlbum)
		// Clean up scene group from album (short alphanumeric string after last dash)
		potentialAlbum = cleanSceneGroupFromAlbum(potentialAlbum)
		if m.tryFindArtistAndAlbum(
			cachedResolveArtist(&artistCache, potentialArtist),
			&potentialAlbum,
		) {
			return
		}
	}

	// Try comma separator (some formats use "Artist, Album")
	if before, after, ok := strings.Cut(rawTitle, ","); ok {
		potentialArtist = strings.TrimSpace(before)

		potentialAlbum = strings.TrimSpace(after)
		if m.tryFindArtistAndAlbum(
			cachedResolveArtist(&artistCache, potentialArtist),
			&potentialAlbum,
		) {
			return
		}
	}

	// If no split worked, try treating first two words as artist.
	// IndexByte avoids strings.Fields []string alloc; rest[i2+1:] is a zero-copy substring.
	if i1 := strings.IndexByte(rawTitle, ' '); i1 > 0 {
		if rest := rawTitle[i1+1:]; rest != "" {
			if i2 := strings.IndexByte(rest, ' '); i2 > 0 {
				potentialArtist = logger.JoinStrings(rawTitle[:i1], " ", rest[:i2])

				potentialAlbum = rest[i2+1:]
				if m.tryFindArtistAndAlbum(
					cachedResolveArtist(&artistCache, potentialArtist),
					&potentialAlbum,
				) {
					return
				}
			}
		}
	}

	// If no artist found, try with "Various Artists" (for compilations/soundtracks)
	// Use the entire title as album name
	if m.tryFindVariousArtistsAlbum(&rawTitle) {
		return
	}

	m.DbalbumID = 0
}

// tryFindVariousArtistsAlbum attempts to find an album with "Various Artists" or similar as artist.
// This is a fallback for compilation albums, soundtracks, etc. where no artist is in the title.
func (m *ParseInfo) tryFindVariousArtistsAlbum(albumTitle *string) bool {
	if albumTitle == nil || *albumTitle == "" {
		return false
	}

	sluggedAlbumWild := logger.StringToSlugWild(*albumTitle)
	sluggedAlbum := sluggedAlbumWild[1 : len(sluggedAlbumWild)-1]
	albumTitleWild := logger.JoinStrings("%", *albumTitle, "%")

	var artistID uint

	for variousArtistNameIndex := range variousArtistNames {
		artistID = 0
		// Try to find this artist variation
		Scanrowsdyn(
			false,
			"select id from dbartists where name = ? COLLATE NOCASE or sort_name = ? COLLATE NOCASE or slug = NULLIF(?, '')",
			&artistID,
			&variousArtistNames[variousArtistNameIndex],
			&variousArtistNames[variousArtistNameIndex],
			&variousArtistSlugs[variousArtistNameIndex],
		)

		if artistID == 0 {
			continue
		}

		// Try to find album by this artist
		Scanrowsdyn(false,
			`SELECT a.id FROM dbalbums a
			 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
			 WHERE aa.dbartist_id = ?
			 AND (a.title = ? COLLATE NOCASE OR a.slug = NULLIF(?, ''))
			 LIMIT 1`,
			&m.DbalbumID, &artistID, albumTitle, &sluggedAlbum)

		if m.DbalbumID != 0 {
			m.Artist = variousArtistNames[variousArtistNameIndex]
			return true
		}

		// Try alternate album titles
		Scanrowsdyn(false,
			`SELECT at.dbalbum_id FROM dbalbum_titles at
			 JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id
			 WHERE aa.dbartist_id = ?
			 AND (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
			 LIMIT 1`,
			&m.DbalbumID, &artistID, albumTitle, &sluggedAlbum)

		if m.DbalbumID != 0 {
			m.Artist = variousArtistNames[variousArtistNameIndex]
			return true
		}

		// Try partial match
		Scanrowsdyn(false,
			`SELECT a.id FROM dbalbums a
			 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
			 WHERE aa.dbartist_id = ?
			 AND (a.title LIKE ? COLLATE NOCASE OR a.slug LIKE NULLIF(?, '%%'))
			 LIMIT 1`,
			&m.DbalbumID, &artistID, &albumTitleWild, &sluggedAlbumWild)

		if m.DbalbumID != 0 {
			m.Artist = variousArtistNames[variousArtistNameIndex]
			return true
		}
	}

	return false
}

// splitMultiArtist splits a multi-artist string into individual artist names.
// Handles common separators like "&", " and ", "+", "feat.", "ft.", and double spaces.
// Returns (single, nil) when there is exactly one artist (no heap allocation),
// or ("", many) when multiple artists are found.
func splitMultiArtist(artistStr string) (string, []string) {
	// Normalize separators to a common delimiter
	normalized := artistStr

	// Fast path: skip replacement loop if no separator is present.
	hasSep := false
	for multiArtistSeparatorIndex := range multiArtistSeparators {
		if logger.ContainsI(normalized, multiArtistSeparators[multiArtistSeparatorIndex]) {
			hasSep = true
			break
		}
	}

	if !hasSep {
		trimmed := strings.TrimSpace(artistStr)
		if len(trimmed) >= 2 {
			return trimmed, nil
		}

		return "", nil
	}

	// Search case-insensitively (lowerNormalized) but replace in original-case (normalized).
	// Both strings are kept in sync so lowerNormalized is only computed once.
	for multiArtistSeparatorIndex2 := range multiArtistSeparators {
		for {
			idx := logger.IndexI(normalized, multiArtistSeparators[multiArtistSeparatorIndex2])
			if idx == -1 {
				break
			}

			normalized = logger.JoinStrings(
				normalized[:idx],
				"|",
				normalized[idx+len(multiArtistSeparators[multiArtistSeparatorIndex2]):],
			)
		}
	}

	// Split by pipe and clean up
	var artists []string

	parts := strings.SplitSeq(normalized, "|")
	for part := range parts {
		part = strings.TrimSpace(part)
		if part != "" && len(part) >= 2 {
			artists = append(artists, part)
		}
	}

	if len(artists) == 0 {
		artists = append(artists, strings.TrimSpace(artistStr))
	}

	return "", artists
}

// expandVANames expands VA/V.A. to "Various Artists" and vice versa in an artist name list.
// This enables bidirectional matching between abbreviated and full forms.
func expandVANames(artists []string) []string {
	const fullForm = "Various Artists"

	// Fast path: skip allocation when no VA forms are present.
	needsExpansion := false
	for artistIndex := range artists {
		trimmed := strings.TrimSpace(artists[artistIndex])
		for vaFormIndex := range vaForms {
			if strings.EqualFold(trimmed, vaForms[vaFormIndex]) {
				needsExpansion = true
				break
			}
		}

		if !needsExpansion && strings.EqualFold(artists[artistIndex], fullForm) {
			needsExpansion = true
		}

		if needsExpansion {
			break
		}
	}

	if !needsExpansion {
		return artists
	}

	expanded := make([]string, 0, len(artists)*2)
	for artistIndex2 := range artists {
		expanded = append(expanded, artists[artistIndex2])

		trimmed := strings.TrimSpace(artists[artistIndex2])
		for vaFormIndex2 := range vaForms {
			if strings.EqualFold(trimmed, vaForms[vaFormIndex2]) {
				expanded = append(expanded, fullForm)
				break
			}
		}

		if strings.EqualFold(artists[artistIndex2], fullForm) {
			expanded = append(expanded, "VA")
		}
	}

	return expanded
}

// tryFindArtistAndAlbum attempts to find an artist in the database and then find their album.
// Returns true if both artist and album were found.
// Note: Gets ALL matching artists (case variations) and tries each one until album is found.
// Also handles multi-artist names by splitting and trying each artist individually.
func (m *ParseInfo) tryFindArtistAndAlbum(resolved []resolvedArtist, albumTitle *string) bool {
	if len(resolved) == 0 || albumTitle == nil || *albumTitle == "" {
		return false
	}

	sluggedAlbum := logger.StringToSlugCachedP(albumTitle)
	doPrefixMatch := strings.Count(*albumTitle, " ") >= 2

	for resolveid := range resolved {
		for raid := range resolved[resolveid].ids {
			// Try main albums table with artist filter
			Scanrowsdyn(false,
				`SELECT a.id FROM dbalbums a
				 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
				 WHERE aa.dbartist_id = ?
				 AND (a.title = ? COLLATE NOCASE OR a.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbalbumID, &resolved[resolveid].ids[raid], albumTitle, &sluggedAlbum)

			if m.DbalbumID != 0 {
				m.Artist = resolved[resolveid].name
				return true
			}

			// Try alternate album titles
			Scanrowsdyn(false,
				`SELECT at.dbalbum_id FROM dbalbum_titles at
				 JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id
				 WHERE aa.dbartist_id = ?
				 AND (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbalbumID, &resolved[resolveid].ids[raid], albumTitle, &sluggedAlbum)

			if m.DbalbumID != 0 {
				m.Artist = resolved[resolveid].name
				return true
			}

			// Try word-skipping: fetch all album titles for this artist once,
			// then match word-prefixes of albumTitle in Go (replaces O(Nx2) SQL queries).
			if !doPrefixMatch {
				continue
			}

			prefixCandidates := Getrowssize[DbstaticOneStringOneUInt](
				false,
				`SELECT count() FROM dbalbums a JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id WHERE aa.dbartist_id = ?`,
				`SELECT a.title, a.id FROM dbalbums a
					 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
					 WHERE aa.dbartist_id = ?`,
				&resolved[resolveid].ids[raid],
			)
			altPrefixCandidates := Getrowssize[DbstaticOneStringOneUInt](
				false,
				`SELECT count() FROM dbalbum_titles at JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id WHERE aa.dbartist_id = ?`,
				`SELECT at.title, at.dbalbum_id FROM dbalbum_titles at
					 JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id
					 WHERE aa.dbartist_id = ?`,
				&resolved[resolveid].ids[raid],
			)

			prefixCandidates = append(prefixCandidates, altPrefixCandidates...)

			i := longestPrefixMatch(
				*albumTitle,
				sluggedAlbum,
				len(prefixCandidates),
				func(i int) (string, string) {
					return prefixCandidates[i].Str, logger.StringToSlugCached(
						prefixCandidates[i].Str,
					)
				},
			)

			if i == -1 {
				continue
			}

			m.DbalbumID = prefixCandidates[i].Num
			m.Artist = resolved[resolveid].name

			return true
		}
	}

	// Fallback with stripped title — reuse already-resolved artists, no repeated DB lookups.
	strippedAlbum := stripReleaseType(albumTitle)
	if strippedAlbum != *albumTitle && strippedAlbum != "" {
		return m.tryFindArtistAndAlbumStripped(resolved, &strippedAlbum)
	}

	return false
}

// tryFindArtistAndAlbumStripped is like tryFindArtistAndAlbum but for stripped titles.
// It accepts pre-resolved artists so the DB lookups are not repeated.
func (m *ParseInfo) tryFindArtistAndAlbumStripped(
	resolved []resolvedArtist,
	albumTitle *string,
) bool {
	if len(resolved) == 0 || albumTitle == nil || *albumTitle == "" {
		return false
	}

	sluggedAlbum := logger.StringToSlugCachedP(albumTitle)

	for resolvedIndex := range resolved {
		for artistID := range resolved[resolvedIndex].ids {
			Scanrowsdyn(false,
				`SELECT a.id FROM dbalbums a
				 JOIN dbalbum_artists aa ON a.id = aa.dbalbum_id
				 WHERE aa.dbartist_id = ?
				 AND (a.title = ? COLLATE NOCASE OR a.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbalbumID, &resolved[resolvedIndex].ids[artistID], albumTitle, &sluggedAlbum)

			if m.DbalbumID != 0 {
				m.Artist = resolved[resolvedIndex].name
				return true
			}

			Scanrowsdyn(false,
				`SELECT at.dbalbum_id FROM dbalbum_titles at
				 JOIN dbalbum_artists aa ON at.dbalbum_id = aa.dbalbum_id
				 WHERE aa.dbartist_id = ?
				 AND (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbalbumID, &resolved[resolvedIndex].ids[artistID], albumTitle, &sluggedAlbum)

			if m.DbalbumID != 0 {
				m.Artist = resolved[resolvedIndex].name
				return true
			}
		}
	}

	return false
}

// FindDbalbumByArtistFirstFromWantedList searches for an album by artist name,
// prioritizing dbalbums that are already in the user's wanted list (albums table).
// This ensures that when there are multiple releases of the same album, we find
// the one the user actually wants.
func (m *ParseInfo) FindDbalbumByArtistFirstFromWantedList(listnames []string) {
	if len(listnames) == 0 {
		m.DbalbumID = 0
		return
	}

	// Use the original raw title (m.File) before parsing modified it
	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbalbumID = 0
		return
	}

	// Clean up common NZB formatting from raw title
	rawTitle = cleanRawNZBTitle(rawTitle)

	var artistCache artistMiniCache

	var potentialArtist, potentialAlbum string

	// Try " - " first (standard format: "Artist - Album")
	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialArtist = strings.TrimSpace(before)

		potentialAlbum = strings.TrimSpace(after)
		if m.tryFindArtistAndAlbumFromWantedList(
			cachedResolveArtist(&artistCache, potentialArtist),
			&potentialAlbum,
			listnames,
		) {
			return
		}
	}

	// Try "-" without spaces (scene format: "Artist-Album-Quality-Year-Group")
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialArtist = strings.TrimSpace(before)
		potentialAlbum = strings.TrimSpace(after)

		potentialArtist = sceneSepReplacer.Replace(potentialArtist)
		potentialAlbum = sceneSepReplacer.Replace(potentialAlbum)

		potentialAlbum = cleanSceneGroupFromAlbum(potentialAlbum)
		if m.tryFindArtistAndAlbumFromWantedList(
			cachedResolveArtist(&artistCache, potentialArtist),
			&potentialAlbum,
			listnames,
		) {
			return
		}
	}

	m.DbalbumID = 0
}

// tryFindArtistAndAlbumFromWantedList attempts to find an album by artist name,
// prioritizing dbalbums that are in the user's wanted list.
func (m *ParseInfo) tryFindArtistAndAlbumFromWantedList(
	resolved []resolvedArtist,
	albumTitle *string,
	listnames []string,
) bool {
	if len(resolved) == 0 || albumTitle == nil || *albumTitle == "" || len(listnames) == 0 {
		return false
	}

	sluggedAlbum := logger.StringToSlugCachedP(albumTitle)
	// Hoist constants out of the triple loop — albumTitle never changes.
	doPrefixMatch := strings.Count(*albumTitle, " ") >= 2

	for resolvedIndex := range resolved {
		// Try each artist ID until we find an album in the wanted list.
		// Use index-based range so &resolved[i].ids[k] points into the backing array already
		// on the heap, avoiding the range-copy variable escaping to heap.
		for idIndex := range resolved[resolvedIndex].ids {
			for listnameIndex := range listnames {
				// Try exact match first
				Scanrowsdyn(false,
					`SELECT a.dbalbum_id FROM albums a
					 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
					 JOIN dbalbums db ON db.id = a.dbalbum_id
					 WHERE aa.dbartist_id = ?
					 AND a.listname = ? COLLATE NOCASE
					 AND (db.title = ? COLLATE NOCASE OR db.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbalbumID, &resolved[resolvedIndex].ids[idIndex], &listnames[listnameIndex], albumTitle, &sluggedAlbum)

				if m.DbalbumID != 0 {
					m.Artist = resolved[resolvedIndex].name
					m.AlbumID = m.getAlbumIDByDbalbumAndList(&listnames[listnameIndex])
					return true
				}

				// Try alternate album titles
				Scanrowsdyn(false,
					`SELECT a.dbalbum_id FROM albums a
					 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
					 JOIN dbalbum_titles at ON at.dbalbum_id = a.dbalbum_id
					 WHERE aa.dbartist_id = ?
					 AND a.listname = ? COLLATE NOCASE
					 AND (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbalbumID, &resolved[resolvedIndex].ids[idIndex], &listnames[listnameIndex], albumTitle, &sluggedAlbum)

				if m.DbalbumID != 0 {
					m.Artist = resolved[resolvedIndex].name
					m.AlbumID = m.getAlbumIDByDbalbumAndList(&listnames[listnameIndex])
					return true
				}

				// Try word-skipping approach: fetch all album titles for this artist+listname
				// once (2 queries), then match word-prefixes of albumTitle in Go.
				// Replaces O(N×2) SQL queries (one per word-prefix) with Go comparisons.
				if !doPrefixMatch {
					continue
				}

				prefixCandidates := Getrowssize[syncops.DbstaticTwoStringOneInt](
					false,
					`SELECT count() FROM albums a JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id JOIN dbalbums db ON db.id = a.dbalbum_id WHERE aa.dbartist_id = ? AND a.listname = ? COLLATE NOCASE`,
					`SELECT db.title, db.slug, db.id FROM albums a
						 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
						 JOIN dbalbums db ON db.id = a.dbalbum_id
						 WHERE aa.dbartist_id = ? AND a.listname = ? COLLATE NOCASE`,
					&resolved[resolvedIndex].ids[idIndex],
					&listnames[listnameIndex],
				)
				altPrefixCandidates := Getrowssize[syncops.DbstaticTwoStringOneInt](
					false,
					`SELECT count() FROM albums a JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id JOIN dbalbum_titles at ON at.dbalbum_id = a.dbalbum_id WHERE aa.dbartist_id = ? AND a.listname = ? COLLATE NOCASE`,
					`SELECT at.title, at.slug, at.dbalbum_id FROM albums a
						 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
						 JOIN dbalbum_titles at ON at.dbalbum_id = a.dbalbum_id
						 WHERE aa.dbartist_id = ? AND a.listname = ? COLLATE NOCASE`,
					&resolved[resolvedIndex].ids[idIndex],
					&listnames[listnameIndex],
				)

				prefixCandidates = append(prefixCandidates, altPrefixCandidates...)

				l := longestPrefixMatch(
					*albumTitle,
					sluggedAlbum,
					len(prefixCandidates),
					func(l int) (string, string) {
						return prefixCandidates[l].Str1, prefixCandidates[l].Str2
					},
				)

				if l == -1 {
					continue
				}

				m.DbalbumID = prefixCandidates[l].Num
				m.Artist = resolved[resolvedIndex].name
				m.AlbumID = m.getAlbumIDByDbalbumAndList(&listnames[listnameIndex])

				return true
			}
		}
	}

	// Fallback: try with release type stripped (e.g., "Deluxe Edition" removed)
	strippedAlbum := stripReleaseType(albumTitle)
	if strippedAlbum != *albumTitle && strippedAlbum != "" {
		return m.tryFindArtistAndAlbumFromWantedListStripped(resolved, &strippedAlbum, listnames)
	}

	return false
}

// tryFindArtistAndAlbumFromWantedListStripped is like tryFindArtistAndAlbumFromWantedList but for stripped titles.
// It accepts pre-resolved artists so the DB lookups are not repeated.
func (m *ParseInfo) tryFindArtistAndAlbumFromWantedListStripped(
	resolved []resolvedArtist,
	albumTitle *string,
	listnames []string,
) bool {
	if len(resolved) == 0 || albumTitle == nil || *albumTitle == "" || len(listnames) == 0 {
		return false
	}

	sluggedAlbum := logger.StringToSlugCachedP(albumTitle)

	for resolvedIndex := range resolved {
		for raid := range resolved[resolvedIndex].ids {
			for listnameIndex := range listnames {
				Scanrowsdyn(false,
					`SELECT a.dbalbum_id FROM albums a
					 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
					 JOIN dbalbums db ON db.id = a.dbalbum_id
					 WHERE aa.dbartist_id = ?
					 AND a.listname = ? COLLATE NOCASE
					 AND (db.title = ? COLLATE NOCASE OR db.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbalbumID, &resolved[resolvedIndex].ids[raid], &listnames[listnameIndex], albumTitle, &sluggedAlbum)

				if m.DbalbumID != 0 {
					m.Artist = resolved[resolvedIndex].name
					m.AlbumID = m.getAlbumIDByDbalbumAndList(&listnames[listnameIndex])
					return true
				}

				Scanrowsdyn(false,
					`SELECT a.dbalbum_id FROM albums a
					 JOIN dbalbum_artists aa ON a.dbalbum_id = aa.dbalbum_id
					 JOIN dbalbum_titles at ON at.dbalbum_id = a.dbalbum_id
					 WHERE aa.dbartist_id = ?
					 AND a.listname = ? COLLATE NOCASE
					 AND (at.title = ? COLLATE NOCASE OR at.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbalbumID, &resolved[resolvedIndex].ids[raid], &listnames[listnameIndex], albumTitle, &sluggedAlbum)

				if m.DbalbumID == 0 {
					continue
				}

				m.Artist = resolved[resolvedIndex].name
				m.AlbumID = m.getAlbumIDByDbalbumAndList(&listnames[listnameIndex])

				return true
			}
		}
	}

	return false
}

// getAlbumIDByDbalbumAndList retrieves the album ID from the albums table for the current DbalbumID and listname.
func (m *ParseInfo) getAlbumIDByDbalbumAndList(listname *string) uint {
	return ScanRowVal2[*uint, *string, uint](
		"SELECT id FROM albums WHERE dbalbum_id = ? AND listname = ? COLLATE NOCASE",
		&m.DbalbumID, listname)
}

// FindDbaudiobookByAuthorFirst implements author-first lookup for audiobooks.
// Similar to FindDbalbumByArtistFirst, it tries to find an author in the database
// first, then searches for audiobooks by that author.
func (m *ParseInfo) FindDbaudiobookByAuthorFirst() {
	// Use the original raw title (m.File) before parsing modified it
	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbaudiobookID = 0
		return
	}

	// Clean up common NZB formatting from raw title
	rawTitle = cleanRawNZBTitle(rawTitle)

	var authorCache authorMiniCache

	// Try " - " first (standard format: "Author - Title")
	var potentialAuthor, potentialTitle string

	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialAuthor = strings.TrimSpace(before)

		potentialTitle = strings.TrimSpace(after)
		if m.tryFindAuthorAndAudiobook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// Try "-" without spaces (scene format: "Author-Title-Quality-Year-Group")
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialAuthor = strings.TrimSpace(before)
		potentialTitle = strings.TrimSpace(after)

		potentialAuthor = sceneSepReplacer.Replace(potentialAuthor)
		potentialTitle = sceneSepReplacer.Replace(potentialTitle)
		// Clean up scene group from title
		potentialTitle = cleanSceneGroupFromAlbum(potentialTitle)
		if m.tryFindAuthorAndAudiobook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// Try comma separator (some formats use "Author, Title")
	if before, after, ok := strings.Cut(rawTitle, ","); ok {
		potentialAuthor = strings.TrimSpace(before)

		potentialTitle = strings.TrimSpace(after)
		if m.tryFindAuthorAndAudiobook(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
		) {
			return
		}
	}

	// If no split worked, try treating first two words as author (common for "FirstName LastName Title")
	if i1 := strings.IndexByte(rawTitle, ' '); i1 > 0 {
		if rest := rawTitle[i1+1:]; rest != "" {
			if i2 := strings.IndexByte(rest, ' '); i2 > 0 {
				potentialAuthor = logger.JoinStrings(rawTitle[:i1], " ", rest[:i2])

				potentialTitle = rest[i2+1:]
				if m.tryFindAuthorAndAudiobook(
					cachedResolveAuthor(&authorCache, potentialAuthor),
					&potentialTitle,
				) {
					return
				}
			}
		}
	}

	// Try "Various Authors" for anthologies
	if m.tryFindVariousAuthorsAudiobook(&rawTitle) {
		return
	}

	m.DbaudiobookID = 0
}

// tryFindVariousAuthorsAudiobook attempts to find an audiobook with "Various Authors" or similar.
// This is a fallback for anthology collections where no author is in the title.
func (m *ParseInfo) tryFindVariousAuthorsAudiobook(bookTitle *string) bool {
	if bookTitle == nil || *bookTitle == "" {
		return false
	}

	sluggedTitle := logger.StringToSlugCachedP(bookTitle)

	var authorID uint

	for variousAuthorNameIndex := range variousAuthorNames {
		Scanrowsdyn(false,
			"select id from dbauthors where name = ? COLLATE NOCASE or slug = NULLIF(?, '')",
			&authorID, &variousAuthorNames[variousAuthorNameIndex], &variousAuthorSlugs[variousAuthorNameIndex],
		)

		if authorID == 0 {
			continue
		}

		// Try to find audiobook by this author
		Scanrowsdyn(false,
			`SELECT ab.id FROM dbaudiobooks ab
			 JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id
			 WHERE aa.dbauthor_id = ?
			 AND (ab.title = ? COLLATE NOCASE OR ab.slug = NULLIF(?, ''))
			 LIMIT 1`,
			&m.DbaudiobookID, &authorID, bookTitle, &sluggedTitle)

		if m.DbaudiobookID != 0 {
			m.Artist = variousAuthorNames[variousAuthorNameIndex]
			return true
		}

		// Try partial match
		bookTitleWild := logger.JoinStrings("%", *bookTitle, "%")
		sluggedTitleWild := logger.JoinStrings("%", sluggedTitle, "%")
		Scanrowsdyn(false,
			`SELECT ab.id FROM dbaudiobooks ab
			 JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id
			 WHERE aa.dbauthor_id = ?
			 AND (ab.title LIKE ? COLLATE NOCASE OR ab.slug LIKE NULLIF(?, '%%'))
			 LIMIT 1`,
			&m.DbaudiobookID, &authorID, &bookTitleWild, &sluggedTitleWild)

		if m.DbaudiobookID != 0 {
			m.Artist = variousAuthorNames[variousAuthorNameIndex]
			return true
		}
	}

	return false
}

// tryFindAuthorAndAudiobook attempts to find an author in the database and then find their audiobook.
// Also handles multi-author names by splitting and trying each author individually.
func (m *ParseInfo) tryFindAuthorAndAudiobook(resolved []resolvedAuthor, bookTitle *string) bool {
	if len(resolved) == 0 || bookTitle == nil || *bookTitle == "" {
		return false
	}

	sluggedTitle := logger.StringToSlugCachedP(bookTitle)
	doPrefixMatch := strings.Count(*bookTitle, " ") >= 2

	var (
		prefixCandidates    []syncops.DbstaticTwoStringOneInt
		altPrefixCandidates []syncops.DbstaticTwoStringOneInt
	)

	for resolvedid := range resolved {
		for idIndex := range resolved[resolvedid].ids {
			// Try main audiobooks table with author filter
			Scanrowsdyn(false,
				`SELECT ab.id FROM dbaudiobooks ab
				 JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id
				 WHERE aa.dbauthor_id = ?
				 AND (ab.title = ? COLLATE NOCASE OR ab.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbaudiobookID, &resolved[resolvedid].ids[idIndex], bookTitle, &sluggedTitle)

			if m.DbaudiobookID != 0 {
				m.Artist = resolved[resolvedid].name
				return true
			}

			// Try alternate titles
			Scanrowsdyn(false,
				`SELECT abt.dbaudiobook_id FROM dbaudiobook_titles abt
				 JOIN dbaudiobook_authors aa ON abt.dbaudiobook_id = aa.dbaudiobook_id
				 WHERE aa.dbauthor_id = ?
				 AND (abt.title = ? COLLATE NOCASE OR abt.slug = NULLIF(?, ''))
				 LIMIT 1`,
				&m.DbaudiobookID, &resolved[resolvedid].ids[idIndex], bookTitle, &sluggedTitle)

			if m.DbaudiobookID != 0 {
				m.Artist = resolved[resolvedid].name
				return true
			}

			// Try word-skipping: fetch all audiobook titles for this author once,
			// then match word-prefixes of bookTitle in Go (replaces O(Nx2) SQL queries).
			if !doPrefixMatch {
				continue
			}

			prefixCandidates = Getrowssize[syncops.DbstaticTwoStringOneInt](
				false,
				`SELECT count() FROM dbaudiobooks ab JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id WHERE aa.dbauthor_id = ?`,
				`SELECT ab.title, ab.slug, ab.id FROM dbaudiobooks ab
					 JOIN dbaudiobook_authors aa ON ab.id = aa.dbaudiobook_id
					 WHERE aa.dbauthor_id = ?`,
				&resolved[resolvedid].ids[idIndex],
			)
			altPrefixCandidates = Getrowssize[syncops.DbstaticTwoStringOneInt](
				false,
				`SELECT count() FROM dbaudiobook_titles abt JOIN dbaudiobook_authors aa ON abt.dbaudiobook_id = aa.dbaudiobook_id WHERE aa.dbauthor_id = ?`,
				`SELECT abt.title, abt.slug, abt.dbaudiobook_id FROM dbaudiobook_titles abt
					 JOIN dbaudiobook_authors aa ON abt.dbaudiobook_id = aa.dbaudiobook_id
					 WHERE aa.dbauthor_id = ?`,
				&resolved[resolvedid].ids[idIndex],
			)

			prefixCandidates = append(prefixCandidates, altPrefixCandidates...)

			l := longestPrefixMatch(
				*bookTitle,
				sluggedTitle,
				len(prefixCandidates),
				func(l int) (string, string) {
					return prefixCandidates[l].Str1, prefixCandidates[l].Str2
				},
			)

			if l == -1 {
				continue
			}

			m.DbaudiobookID = prefixCandidates[l].Num
			m.Artist = resolved[resolvedid].name

			return true
		}
	}

	if stripped := stripTrailingBrackets(*bookTitle); stripped != "" && stripped != *bookTitle {
		return m.tryFindAuthorAndAudiobook(resolved, &stripped)
	}

	return false
}

// FindDbaudiobookByAuthorFirstFromWantedList searches for an audiobook by author name,
// prioritizing dbaudiobooks that are already in the user's wanted list (audiobooks table).
func (m *ParseInfo) FindDbaudiobookByAuthorFirstFromWantedList(listnames []string) {
	if len(listnames) == 0 {
		m.DbaudiobookID = 0
		return
	}

	rawTitle := m.File
	if rawTitle == "" {
		rawTitle = m.Title
	}

	if rawTitle == "" {
		m.DbaudiobookID = 0
		return
	}

	rawTitle = cleanRawNZBTitle(rawTitle)

	var authorCache authorMiniCache

	var potentialAuthor, potentialTitle string

	// Try " - " first (standard format: "Author - Title")
	if before, after, ok := strings.Cut(rawTitle, " - "); ok {
		potentialAuthor = strings.TrimSpace(before)

		potentialTitle = strings.TrimSpace(after)
		if m.tryFindAuthorAndAudiobookFromWantedList(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
			listnames,
		) {
			return
		}
	}

	// Try "-" without spaces (scene format)
	if before, after, ok := strings.Cut(rawTitle, "-"); ok {
		potentialAuthor = strings.TrimSpace(before)
		potentialTitle = strings.TrimSpace(after)

		potentialAuthor = sceneSepReplacer.Replace(potentialAuthor)
		potentialTitle = sceneSepReplacer.Replace(potentialTitle)

		potentialTitle = cleanSceneGroupFromAlbum(potentialTitle)
		if m.tryFindAuthorAndAudiobookFromWantedList(
			cachedResolveAuthor(&authorCache, potentialAuthor),
			&potentialTitle,
			listnames,
		) {
			return
		}
	}

	m.DbaudiobookID = 0
}

// tryFindAuthorAndAudiobookFromWantedList attempts to find an audiobook by author name,
// prioritizing dbaudiobooks that are in the user's wanted list.
func (m *ParseInfo) tryFindAuthorAndAudiobookFromWantedList(
	resolved []resolvedAuthor,
	bookTitle *string,
	listnames []string,
) bool {
	if len(resolved) == 0 || bookTitle == nil || *bookTitle == "" || len(listnames) == 0 {
		return false
	}

	sluggedTitle := logger.StringToSlugCachedP(bookTitle)
	doPrefixMatch := strings.Count(*bookTitle, " ") >= 2

	for resolvedIndex := range resolved {
		for raid := range resolved[resolvedIndex].ids {
			for listnameIndex := range listnames {
				// Try exact match in wanted list
				Scanrowsdyn(
					false,
					`SELECT a.dbaudiobook_id FROM audiobooks a
					 JOIN dbaudiobook_authors aa ON a.dbaudiobook_id = aa.dbaudiobook_id
					 JOIN dbaudiobooks db ON db.id = a.dbaudiobook_id
					 WHERE aa.dbauthor_id = ?
					 AND a.listname = ? COLLATE NOCASE
					 AND (db.title = ? COLLATE NOCASE OR db.slug = NULLIF(?, ''))
					 LIMIT 1`,
					&m.DbaudiobookID,
					&resolved[resolvedIndex].ids[raid],
					&listnames[listnameIndex],
					bookTitle,
					&sluggedTitle,
				)

				if m.DbaudiobookID != 0 {
					m.Artist = resolved[resolvedIndex].name
					m.AudiobookID = m.getAudiobookIDByDbaudiobookAndList(&listnames[listnameIndex])
					return true
				}

				// Try word-skipping: fetch all audiobook titles for this author+listname once,
				// then match word-prefixes of bookTitle in Go (replaces O(N) SQL queries).
				if !doPrefixMatch {
					continue
				}

				prefixCandidates := Getrowssize[syncops.DbstaticTwoStringOneInt](
					false,
					`SELECT count() FROM audiobooks a JOIN dbaudiobook_authors aa ON a.dbaudiobook_id = aa.dbaudiobook_id JOIN dbaudiobooks db ON db.id = a.dbaudiobook_id WHERE aa.dbauthor_id = ? AND a.listname = ? COLLATE NOCASE`,
					`SELECT db.title, db.slug, db.id FROM audiobooks a
						 JOIN dbaudiobook_authors aa ON a.dbaudiobook_id = aa.dbaudiobook_id
						 JOIN dbaudiobooks db ON db.id = a.dbaudiobook_id
						 WHERE aa.dbauthor_id = ? AND a.listname = ? COLLATE NOCASE`,
					&resolved[resolvedIndex].ids[raid],
					&listnames[listnameIndex],
				)
				l := longestPrefixMatch(
					*bookTitle,
					sluggedTitle,
					len(prefixCandidates),
					func(l int) (string, string) {
						return prefixCandidates[l].Str1, prefixCandidates[l].Str2
					},
				)

				if l == -1 {
					continue
				}

				m.DbaudiobookID = prefixCandidates[l].Num
				m.Artist = resolved[resolvedIndex].name
				m.AudiobookID = m.getAudiobookIDByDbaudiobookAndList(&listnames[listnameIndex])

				return true
			}
		}
	}

	if stripped := stripTrailingBrackets(*bookTitle); stripped != "" && stripped != *bookTitle {
		return m.tryFindAuthorAndAudiobookFromWantedList(resolved, &stripped, listnames)
	}

	return false
}

// getAudiobookIDByDbaudiobookAndList retrieves the audiobook ID from the audiobooks table.
func (m *ParseInfo) getAudiobookIDByDbaudiobookAndList(listname *string) uint {
	return ScanRowVal2[*uint, *string, uint](
		"SELECT id FROM audiobooks WHERE dbaudiobook_id = ? AND listname = ? COLLATE NOCASE",
		&m.DbaudiobookID, listname)
}

// SetEpisodeIDfromM sets the SerieEpisodeID field of the ParseInfo struct based on the SerieID and DbserieEpisodeID fields.
// If SerieID or DbserieEpisodeID is 0, SerieEpisodeID is set to 0.
// Otherwise, it queries the database to find the corresponding serie_episodes record and sets SerieEpisodeID.
func (m *ParseInfo) SetEpisodeIDfromM() {
	if m.SerieID == 0 || m.DbserieEpisodeID == 0 {
		m.SerieEpisodeID = 0
		return
	}

	Scanrowsdyn(
		false,
		"select id from serie_episodes where dbserie_episode_id = ? and serie_id = ?",
		&m.SerieEpisodeID,
		&m.DbserieEpisodeID,
		&m.SerieID,
	)
}

// SetDBEpisodeIDfromM sets the DbserieEpisodeID field on the FileParser struct by looking
// up the episode ID in the database based on the season, episode, and identifier fields.
func (m *ParseInfo) SetDBEpisodeIDfromM() {
	if m.DbserieID == 0 {
		m.DbserieEpisodeID = 0
		return
	}

	// Only match by season+episode when they were actually parsed from the title.
	// Matching on empty SeasonStr/EpisodeStr would hit every scraper-imported episode
	// (which has season='' and episode='' by default), returning a wrong random episode.
	if m.SeasonStr != "" && m.EpisodeStr != "" {
		Scanrowsdyn(
			false,
			`select id from dbserie_episodes where dbserie_id = ? and (
				(season = ? and episode = ?) or
				identifier = NULLIF(?, '') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), '.', ' ') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), '.', '-') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), ' ', '-') COLLATE NOCASE
			) limit 1`,
			&m.DbserieEpisodeID,
			&m.DbserieID,
			&m.SeasonStr, &m.EpisodeStr,
			&m.Identifier, &m.Identifier, &m.Identifier, &m.Identifier,
		)
	} else {
		Scanrowsdyn(
			false,
			`select id from dbserie_episodes where dbserie_id = ? and (
				identifier = NULLIF(?, '') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), '.', ' ') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), '.', '-') COLLATE NOCASE or
				identifier = REPLACE(NULLIF(?, ''), ' ', '-') COLLATE NOCASE
			) limit 1`,
			&m.DbserieEpisodeID,
			&m.DbserieID,
			&m.Identifier, &m.Identifier, &m.Identifier, &m.Identifier,
		)
	}
}

// GenerateIdentifierString generates an identifier string for a movie or episode
// in the format "S{season}E{episode}", where {season} and {episode} are the
// season and episode numbers formatted as strings.
func (m *ParseInfo) GenerateIdentifierString() {
	m.Identifier = (logger.JoinStrings("S", m.SeasonStr, "E", m.EpisodeStr))
}

// ClearArr resets the Languages field of the ParseInfo struct to nil, effectively clearing the array.
func (m *ParseInfo) ClearArr() {
	if m == nil {
		return
	}

	clear(m.Languages)

	m.Languages = nil
	clear(m.Episodes)

	m.Episodes = nil
}

// Close resets the ParseInfo struct to its initial state by setting the Languages field to nil and
// initializing the struct to its zero value.
func (m *ParseInfo) Close() {
	PLParseInfo.Put(m)
}

// Cleanimdbdbmovie clears the Imdb and DbmovieID fields in the FileParser struct to empty values.
// This is used to reset the state when a lookup fails.
func (m *ParseInfo) Cleanimdbdbmovie() {
	m.Imdb = ""
	m.DbmovieID = 0
}

// CacheThreeStringIntIndexFuncGetImdb retrieves the IMDB value from a cached array of DbstaticThreeStringTwoInt objects that match the provided string and uint values. If a matching object is found, the IMDB value is stored in the ParseInfo struct. If no matching object is found, this method does nothing.
func (m *ParseInfo) CacheThreeStringIntIndexFuncGetImdb() {
	movies := GetCachedThreeStringArr(logger.CacheDBMovie, false, true)
	for movyIndex := range movies {
		if movies[movyIndex].Num2 == m.DbmovieID {
			m.Imdb = movies[movyIndex].Str3
			return
		}
	}
}

// Getqualityidxbyid searches the given quality table tbl by ID
// and returns the index of the matching entry, or -1 if no match is found.
func (m *ParseInfo) Getqualityidxbyid(tbl []Qualities, i uint8) int {
	var id uint

	switch i {
	case 1:
		id = m.ResolutionID
	case 2:
		id = m.QualityID
	case 3:
		id = m.AudioID
	case 4:
		id = m.CodecID
	case 5:
		id = m.AudioFormatID
	}

	for tblIndex := range tbl {
		if tbl[tblIndex].ID == id {
			return tblIndex
		}
	}

	return -1
}

// IsAudioFormatWanted checks if the audio format is in the wanted list.
// Returns true if the format is wanted or if the wanted list is empty (allow all).
func (m *ParseInfo) IsAudioFormatWanted(quality *config.QualityConfig) bool {
	if quality == nil || quality.WantedAudioFormatsLen == 0 {
		return true // No filter, allow all
	}

	if m.AudioFormat == "" {
		return false // No format detected, reject
	}

	for wantedAudioFormatIndex := range quality.WantedAudioFormats {
		if strings.EqualFold(m.AudioFormat, quality.WantedAudioFormats[wantedAudioFormatIndex]) {
			return true
		}
	}

	return false
}

// IsAudioBitrateAcceptable checks if the audio bitrate meets the minimum
// requirement (min_audio_bitrate). No minimum, a lossless release (its
// bitrate varies with the content) and a release that names no bitrate pass.
func (m *ParseInfo) IsAudioBitrateAcceptable(quality *config.QualityConfig) bool {
	if quality == nil || quality.MinAudioBitrate <= 0 || m.AudioBitrate <= 0 {
		return true
	}

	if m.IsLossless() {
		return true
	}

	return m.AudioBitrate >= quality.MinAudioBitrate
}

// losslessWordRe finds a lossless format named in a release or file name.
var losslessWordRe = regexp.MustCompile(
	`(?i)(?:^|[^a-z0-9])(?:flac|alac|wav|aiff|ape|wavpack|dsd|dsf|lossless)(?:[^a-z0-9]|$)`,
)

// IsLossless reports whether the release is lossless: by its audio format,
// else by a lossless format its name mentions.
func (m *ParseInfo) IsLossless() bool {
	if m.AudioFormat != "" {
		return logger.SlicesContainsI(losslessAudioFormats, m.AudioFormat)
	}

	return losslessWordRe.MatchString(m.File)
}

// Gettypeids searches through the provided qualitytype slice to find a match for
// the given input string inval. It checks the Strings and Regex fields of each
// QualitiesRegex struct, returning the ID if a match is found. 0 is returned if no
// match is found.
func (*ParseInfo) Gettypeids(inval string, qualitytype []Qualities) uint {
	stringMatch := !config.GetSettingsGeneral().DisableParserStringMatch

	for qualitytypeIndex := range qualitytype {
		qual := &qualitytype[qualitytypeIndex]
		if qual.Strings != "" && stringMatch &&
			logger.SlicesContainsI(qual.StringsLowerSplitted, inval) {
			if qual.ID != 0 {
				return qual.ID
			}
		}

		if qual.UseRegex && qual.Regex != "" &&
			RegexGetMatchesFind(qual.Regex, inval, 2) {
			return qual.ID
		}
	}

	return 0
}

// Parsegroup parses a group of strings from the input string and updates the corresponding fields in the ParseInfo struct.
// The function takes a name string, a boolean onlyifempty, and a slice of group strings as input. It searches for each group string in the input string and extracts the matched substring.
// If the matched substring is not empty and is not part of a larger word, the function updates the corresponding field in the ParseInfo struct based on the name parameter. If onlyifempty is true, the function will only update the field if it is currently empty.
// The function supports the following names: "audio", "codec", "quality", "resolution", "extended", "proper", and "repack".
func (m *ParseInfo) Parsegroup(name string, onlyifempty bool, group []string) {
	for groupIndex := range group {
		index := logger.IndexI(m.Str, group[groupIndex])
		if index == -1 {
			continue
		}

		indexmax := index + len(group[groupIndex])

		if m.Str[index:indexmax] == "" {
			continue
		}

		if indexmax < len(m.Str) && checkDigitLetter(m.Str[indexmax]) {
			continue
		}

		if index > 0 && checkDigitLetter(m.Str[index-1]) {
			continue
		}

		if m.FirstIDX == 0 || index < m.FirstIDX {
			m.FirstIDX = index
		}

		switch name {
		case "audio":
			if onlyifempty && m.Audio != "" {
				continue
			}

			m.Audio = m.getstrvalue(index, indexmax)

		case "codec":
			if onlyifempty && m.Codec != "" {
				continue
			}

			m.Codec = m.getstrvalue(index, indexmax)

		case "quality":
			if onlyifempty && m.Quality != "" {
				continue
			}

			m.Quality = m.getstrvalue(index, indexmax)

		case "resolution":
			if onlyifempty && m.Resolution != "" {
				continue
			}

			m.Resolution = m.getstrvalue(index, indexmax)

		case "extended":
			m.Extended = true
		case "proper":
			m.Proper = true
		case "repack":
			m.Repack = true
		}
	}
}

// getstrvalue returns the substring of m.Str between the given index and indexmax.
func (m *ParseInfo) getstrvalue(index, indexmax int) string {
	return m.Str[index:indexmax]
}

// GetSluggedMap returns the appropriate SQL query string based on whether the
// caller wants to use a slugged or default lookup. The returned string can be
// used to query the database for a record matching the provided type string.
func GetSluggedMap(slugged bool, typestr string) string {
	if slugged {
		return mapSlugged[typestr].Slugged
	}

	return mapSlugged[typestr].Default
}

// FilterDbstaticTwoStringOneInt filters a slice of DbstaticTwoStringOneInt structs by the provided id. It returns a sequence that yields the filtered elements.
func FilterDbstaticTwoStringOneInt(
	s []syncops.DbstaticTwoStringOneInt,
	id uint,
) iter.Seq[syncops.DbstaticTwoStringOneInt] {
	return func(yield func(syncops.DbstaticTwoStringOneInt) bool) {
		for elementIndex := range s {
			if s[elementIndex].Num != id {
				continue
			}

			if !yield(s[elementIndex]) {
				return
			}
		}
	}
}

// Getqualityidxbyname searches the given quality table tbl by name
// and returns the index of the matching entry, or -1 if no match is found.
func Getqualityidxbyname(tbl []Qualities, cfgp *config.MediaTypeConfig, reso bool) int {
	var str string

	switch reso {
	case true:
		str = cfgp.DefaultResolution
	case false:
		str = cfgp.DefaultQuality
	}

	for tblIndex := range tbl {
		if strings.EqualFold(tbl[tblIndex].Name, str) {
			return tblIndex
		}
	}

	return -1
}

// addPeriodsToInitials converts names like "A Zavarelli" to "A. Zavarelli"
// by adding periods after single-letter words (initials).
// This helps match author names that lost their periods during scene format conversion.
func addPeriodsToInitials(name string) string {
	// Fast path: scan raw string for an isolated single letter before allocating.
	found := false
	for nameIndex := range len(name) {
		b := name[nameIndex]
		if !((b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')) {
			continue
		}

		before := nameIndex == 0 || name[nameIndex-1] == ' '

		after := nameIndex+1 == len(name) || name[nameIndex+1] == ' '
		if before && after {
			found = true
			break
		}
	}

	if !found {
		return name
	}

	buf := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(buf)

	first := true
	for word := range strings.FieldsSeq(name) {
		if !first {
			buf.WriteByte(' ')
		}

		buf.WriteString(word)

		if len(word) == 1 &&
			((word[0] >= 'A' && word[0] <= 'Z') || (word[0] >= 'a' && word[0] <= 'z')) {
			buf.WriteByte('.')
		}

		first = false
	}

	return buf.String()
}

// cleanSceneGroupFromAlbum removes scene group names from album titles.
// Scene format: "Album Title-Quality-Year-GROUP" → "Album Title"
// It removes short alphanumeric segments after dashes that look like scene tags.
func cleanSceneGroupFromAlbum(album string) string {
	if !strings.ContainsRune(album, '-') {
		return album
	}

	// Stack array avoids a heap allocation for the common case (≤16 dash-separated parts).
	var buf [16]string

	cleanParts := buf[:0]

	i := 0

	rest := album
	for {
		idx := strings.IndexByte(rest, '-')

		var part string

		if idx == -1 {
			part = strings.TrimSpace(rest)
			if part != "" {
				if i == 0 || !looksLikeSceneTag(part) {
					cleanParts = append(cleanParts, part)
				}
			}

			break
		}

		part = strings.TrimSpace(rest[:idx])
		rest = rest[idx+1:]

		if part == "" {
			continue
		}

		if i > 0 && looksLikeSceneTag(part) {
			break
		}

		cleanParts = append(cleanParts, part)
		i++
	}

	return logger.JoinStringsSepSkipEmpty(cleanParts, " - ")
}

// looksLikeSceneTag checks if a string looks like a scene release tag.
// Scene tags are typically short (2-10 chars), alphanumeric, and often all uppercase.
func looksLikeSceneTag(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 || len(s) > 12 {
		return false
	}

	// EqualFold-based check: no ToUpper allocation.
	if logger.SlicesContainsI(sceneTagKeywords, s) {
		return true
	}

	// Year: 4 digits starting with 19 or 20.
	if len(s) == 4 && (strings.HasPrefix(s, "19") || strings.HasPrefix(s, "20")) {
		allDigits := true
		for iteration := range len(s) {
			if s[iteration] < '0' || s[iteration] > '9' {
				allDigits = false
				break
			}
		}

		if allDigits {
			return true
		}
	}

	// Short all-uppercase alphanumeric string (likely a group name).
	if len(s) <= 10 {
		allUpperAlnum := true

		hasLetter := false
		for iteration2 := range len(s) {
			c := s[iteration2]
			if c >= 'A' && c <= 'Z' {
				hasLetter = true
			} else if c < '0' || c > '9' {
				allUpperAlnum = false
				break
			}
		}

		if allUpperAlnum && hasLetter {
			return true
		}
	}

	return false
}

// checkDigitLetter checks if the given byte is an alphanumeric character.
// It returns true if the byte is a digit (0-9) or a letter (uppercase or lowercase), otherwise false.
func checkDigitLetter(b byte) bool {
	return ((b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z'))
}

// stripReleaseType returns album with release type indicators removed, for
// fallback matching when exact title match fails. *album is left unchanged:
// callers compare the result against it and still need the original title.
func stripReleaseType(album *string) string {
	s := *album

	// Remove catalog numbers in parentheses
	if catalogPattern.MatchString(s) {
		s = catalogPattern.ReplaceAllLiteralString(s, "")
	}

	patterns := []*regexp.Regexp{
		releaseTypePattern,
		sceneReleasePattern,
		anniversaryPattern,
		countryCodePattern,
		yearPattern,
	}

	for range 3 {
		changed := false
		for patternIndex := range patterns {
			p := patterns[patternIndex]
			if p.MatchString(s) {
				s = p.ReplaceAllLiteralString(s, " ")
				changed = true
			}
		}

		if !changed {
			break
		}
	}

	return strings.TrimSpace(collapseSpaces(s))
}

// prefixVolumeWords mark the release as a numbered part of a series.
var prefixVolumeWords = map[string]struct{}{
	"vol": {}, "volume": {}, "part": {}, "pt": {}, "teil": {}, "folge": {}, "episode": {},
	"chapter": {}, "book": {}, "band": {}, "nr": {}, "no": {},
}

// prefixTitleMatch reports whether a release title starting with a stored
// title (as written or as slug) is that item. The words right after the stored
// title, up to the next "-", "(" or "[", must not hold a volume word or a
// number that isn't a year: "Bravo Hits 130", "Progressive Trance Awakening
// Vol. 15" and "Memory Man 07" are other volumes of a series, which would
// otherwise be grabbed for the shorter title over and over without ever
// completing it. Edition, catalog and scene tags behind a separator
// ("All Killer No Filler-25th Anniversary Edition-FLAC") still match. The slug
// only decides when the written title isn't a prefix, since a slug has lost
// the separators.
func prefixTitleMatch(title, slug, candTitle, candSlug string) bool {
	cl := len(candTitle)
	if len(title) >= cl && strings.EqualFold(title[:cl], candTitle) &&
		(len(title) == cl || title[cl] == ' ') {
		rest := title[cl:]
		if i := strings.IndexAny(rest, "-([_"); i != -1 {
			rest = rest[:i]
		}

		return !hasVolumeMarker(strings.Fields(strings.ToLower(rest)))
	}

	if candSlug == "" || !strings.HasPrefix(slug, candSlug) ||
		(len(slug) != len(candSlug) && slug[len(candSlug)] != '-') {
		return false
	}

	words := strings.Split(strings.Trim(slug[len(candSlug):], "-"), "-")

	// strings.Split always returns at least one element.
	return !hasVolumeMarker(words[:1]) ||
		(len(words) > 1 && words[1] == "kbps")
}

// longestPrefixMatch returns the index of the longest of n candidates (title
// and slug from get) that prefixTitleMatch accepts for title, or -1. Taking
// the longest keeps "The Dome Summer 2006" on "The Dome: Summer 2006" instead
// of whichever shorter "The Dome" the query happened to return first.
// Single-word stored titles are skipped: they prefix far too many releases.
func longestPrefixMatch(title, slug string, n int, get func(int) (string, string)) int {
	best, bestLen := -1, 0
	for iteration := range n {
		candTitle, candSlug := get(iteration)
		if len(candTitle) <= bestLen || !strings.Contains(candTitle, " ") {
			continue
		}

		if prefixTitleMatch(title, slug, candTitle, candSlug) {
			best, bestLen = iteration, len(candTitle)
		}
	}

	return best
}

// stripTrailingBrackets removes trailing "(...)" and "[...]" groups such as
// "(Unabridged)" or "[ungekürzt]", so a single-word title can still match
// exactly. Groups naming a volume ("(Part Two)", "[Folge 3]") are kept: they
// identify a different release.
func stripTrailingBrackets(title string) string {
	for {
		title = strings.TrimSpace(title)
		if title == "" {
			return title
		}

		var open int

		switch title[len(title)-1] {
		case ')':
			open = strings.LastIndexByte(title, '(')
		case ']':
			open = strings.LastIndexByte(title, '[')
		default:
			return title
		}

		if open <= 0 ||
			hasVolumeMarker(strings.Fields(strings.ToLower(title[open+1:len(title)-1]))) {
			return title
		}

		title = title[:open]
	}
}

// hasVolumeMarker reports whether words holds a volume word or a 1-3 digit
// number - volume numbers. Longer numbers are years or catalog numbers
// ("672884-2"), and a number followed by "kbps" is a bitrate.
func hasVolumeMarker(words []string) bool {
	for wordIndex, w := range words {
		w = strings.Trim(w, ".,:;!?#")
		if _, ok := prefixVolumeWords[w]; ok {
			return true
		}

		if w != "" && len(w) <= 3 && strings.Trim(w, "0123456789") == "" &&
			(wordIndex+1 >= len(words) || words[wordIndex+1] != "kbps") {
			return true
		}
	}

	return false
}

// FileDetails returns the size of the file at path, the overall bitrate in
// kbit/s (probed, else size / runtime) and the audio languages, for the
// *_files rows.
func (m *ParseInfo) FileDetails(path string) (size int64, bitrate int, languages string) {
	if fi, err := os.Stat(path); err == nil {
		size = fi.Size()
	}

	bitrate = m.Bitrate
	if bitrate == 0 && size > 0 && m.Runtime > 0 {
		bitrate = int(size * 8 / int64(m.Runtime) / 1000)
	}

	return size, bitrate, logger.JoinStringsSep(m.Languages, ",")
}
