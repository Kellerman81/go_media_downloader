package parser_v2

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// AudiobookParser handles parsing of audiobook filenames and multi-file collections.
type AudiobookParser struct {
	patterns       *audiobookPatterns
	runtimeMatcher *RuntimeMatcher
}

// audiobookPatterns contains compiled regex patterns for audiobook parsing.
type audiobookPatterns struct {
	asin            *regexp.Regexp
	isbn            *regexp.Regexp
	year            *regexp.Regexp
	series          *regexp.Regexp
	seriesNum       *regexp.Regexp
	narrator        *regexp.Regexp
	author          *regexp.Regexp
	abridged        *regexp.Regexp
	unabridged      *regexp.Regexp
	group           *regexp.Regexp
	authorDash      *regexp.Regexp
	bitrate         *regexp.Regexp
	sampleRate      *regexp.Regexp
	titleClean      *regexp.Regexp
	sceneAuthorDash *regexp.Regexp
}

// NewAudiobookParser creates a new AudiobookParser with compiled patterns.
func NewAudiobookParser() *AudiobookParser {
	return &AudiobookParser{
		patterns:       compileAudiobookPatterns(),
		runtimeMatcher: DefaultRuntimeMatcher(),
	}
}

// NewAudiobookParserWithMatcher creates a new AudiobookParser with a custom runtime matcher.
func NewAudiobookParserWithMatcher(rm *RuntimeMatcher) *AudiobookParser {
	return &AudiobookParser{
		patterns:       compileAudiobookPatterns(),
		runtimeMatcher: rm,
	}
}

// Audiobook pattern strings as constants so they can be used as cache keys.
const (
	reAudioASIN      = `(?i)(?:asin[:\s-]?)?B0[A-Z0-9]{8}`
	reAudioISBN      = `(?i)(?:isbn[:\s-]?)?97[89](?:[\s-]?\d){10}`
	reAudioYear      = `(?:^|\D)([\(\[])?((?:19|20)\d{2})([\)\]])?(?:$|\D)`
	reAudioSeries    = `(?i)(?:\(|\[)?\s*([^()\[\]]+?)(?:(?:\s*,\s*|\s+)(?:book|no\.?|vol\.?|volume)|\s*,?\s*#)\s*(\d+(?:\.\d+)?)\s*(?:\)|\])?`
	reAudioSeriesNum = `(?i)(?:(?:^|[^a-z0-9])(?:book|no\.?|vol\.?|volume)|#)\s*(\d+(?:\.\d+)?)`
	reAudioNarrator  = `(?i)(?:read\s+by|narrated\s+by|narrator[:\s]+)[\s,:]*([^,\[\]\(\)]+)`
	reAudioAuthor    = `(?i)(?:\bby\b|\bauthor[:\s]+)[\s,:]*([^,\[\]\(\)-]+)`
	reAudioAbridged  = `(?i)[\[\(\s]abr(?:idged)?[\]\)\s]`
	// "un" is mandatory here (was `(?:un)?abr...`, an optional prefix that
	// made this pattern also match plain "abridged" - since this check runs
	// after reAudioAbridged below, Abridged was unconditionally reset back
	// to false for every genuinely-abridged filename).
	reAudioUnabridged      = `(?i)[\[\(\s]unabr(?:idged)?[\]\)\s]`
	reAudioGroup           = `(?i)[\[\(]([a-z0-9_-]+)[\]\)]$`
	reAudioAuthorDash      = `^(.+?)\s+-\s+(.+)$`
	reAudioBitrate         = `(?i)(\d+)\s*(?:kbps|kb\/s|kbit)`
	reAudioSampleRate      = `(?i)(\d+(?:\.\d+)?)\s*(?:khz|k?hz)`
	reAudioTitleClean      = `(?i)[\[\(](?:audiobook|audio\s*book|unabridged|abridged)[\]\)]`
	reAudioSceneAuthorDash = `^([A-Za-z][A-Za-z\s\.]+)-([^-].*)$`
	reAudioStripASIN       = `(?i)asin[:\s-]*`
	reStripISBN            = `(?i)isbn[:\s-]*`
)

// compileAudiobookPatterns returns the shared audiobook pattern set, fetching each
// compiled regexp from the global cache (compiled once, reused on every call).
func compileAudiobookPatterns() *audiobookPatterns {
	return &audiobookPatterns{
		asin:            database.GetCachedRegexp(reAudioASIN),
		isbn:            database.GetCachedRegexp(reAudioISBN),
		year:            database.GetCachedRegexp(reAudioYear),
		series:          database.GetCachedRegexp(reAudioSeries),
		seriesNum:       database.GetCachedRegexp(reAudioSeriesNum),
		narrator:        database.GetCachedRegexp(reAudioNarrator),
		author:          database.GetCachedRegexp(reAudioAuthor),
		abridged:        database.GetCachedRegexp(reAudioAbridged),
		unabridged:      database.GetCachedRegexp(reAudioUnabridged),
		group:           database.GetCachedRegexp(reAudioGroup),
		authorDash:      database.GetCachedRegexp(reAudioAuthorDash),
		bitrate:         database.GetCachedRegexp(reAudioBitrate),
		sampleRate:      database.GetCachedRegexp(reAudioSampleRate),
		titleClean:      database.GetCachedRegexp(reAudioTitleClean),
		sceneAuthorDash: database.GetCachedRegexp(reAudioSceneAuthorDash),
	}
}

// Parse parses a single audiobook filename.
func (ap *AudiobookParser) Parse(filename string) *AudiobookParseResult {
	result := &AudiobookParseResult{
		ParseResult: ParseResult{
			SourceFile: filename,
			MediaType:  MediaTypeAudiobook,
		},
	}

	// Get extension and base name
	name, ext := splitKnownExt(filename)

	result.Format = logger.ExtToFormat(ext)

	// Clean common separators
	name = strings.ReplaceAll(name, "_", " ")

	// Normalize scene format separator ".-." to " - " for proper author/title splitting
	// This handles titles like "Paul.K.Lunow.-.Riaru.-.Willkommen.im.modernsten.Unternehmen.der.Welt"
	name = strings.ReplaceAll(name, ".-.", " - ")

	cleanedName := name

	// Extract ASIN (also remove surrounding brackets if present)
	if match := ap.patterns.asin.FindString(name); match != "" {
		result.ASIN = ap.extractASIN(match)
		// Remove ASIN with surrounding brackets/parens if present
		cleanedName = strings.Replace(cleanedName, logger.JoinStrings("[", match, "]"), "", 1)
		cleanedName = strings.Replace(cleanedName, logger.JoinStrings("(", match, ")"), "", 1)
		cleanedName = strings.Replace(cleanedName, match, "", 1)
	}

	// Extract ISBN
	if match := findISBN(ap.patterns.isbn, name, ValidateISBN13); match != "" {
		result.ISBN13 = normalizeISBN(match)
		cleanedName = strings.Replace(cleanedName, match, "", 1)
	}

	// Check for abridged/unabridged
	if ap.patterns.abridged.MatchString(name) {
		result.Abridged = true
		cleanedName = ap.patterns.abridged.ReplaceAllLiteralString(cleanedName, " ")
	}

	if ap.patterns.unabridged.MatchString(name) {
		result.Abridged = false
		cleanedName = ap.patterns.unabridged.ReplaceAllLiteralString(cleanedName, " ")
	}

	// Extract year BEFORE release group (group pattern matches digits too)
	// Like the book parser, only a bracketed year - or a trailing one that
	// leaves a title in front of it - is stripped: a bare year can be the
	// whole title ("George Orwell - 1984"). Groups: 1 opening bracket,
	// 2 year, 3 closing bracket.
	if loc := ap.patterns.year.FindStringSubmatchIndex(cleanedName); len(loc) > 7 {
		start, end := loc[4], loc[5]

		result.Year = parseInt(cleanedName[start:end])

		strip := loc[2] != -1 || loc[6] != -1
		if strip {
			if loc[2] != -1 {
				start = loc[2]
			}

			if loc[6] != -1 {
				end = loc[7]
			}
		} else if strings.TrimSpace(cleanedName[end:]) == "" {
			strip = !yearIsLastSegment(strings.TrimSpace(cleanedName[:start]))
		}

		if strip {
			cleanedName = logger.JoinStrings(cleanedName[:start], " ", cleanedName[end:])
		}
	}

	// Extract release group
	if loc := ap.patterns.group.FindStringSubmatchIndex(cleanedName); len(loc) > 2 {
		result.ReleaseGroup = cleanedName[loc[2]:loc[3]]
		cleanedName = ap.patterns.group.ReplaceAllLiteralString(cleanedName, "")
	}

	// Extract narrator
	if loc := ap.patterns.narrator.FindStringSubmatchIndex(cleanedName); len(loc) > 2 {
		// The name ends at the next " - " ("read by John Smith - Part 1");
		// what follows stays in the name.
		end := loc[3]
		if idx := strings.Index(cleanedName[loc[2]:loc[3]], " - "); idx != -1 {
			end = loc[2] + idx
		}

		result.Narrator = strings.TrimSpace(cleanedName[loc[2]:end])
		cleanedName = logger.JoinStrings(cleanedName[:loc[0]], " ", cleanedName[end:])
		// "(narrated by Jane Doe)" leaves its brackets behind.
		cleanedName = database.GetCachedRegexp(`[\(\[]\s*[\)\]]`).ReplaceAllLiteralString(cleanedName, " ")
	}

	// Extract series information
	if series, pos, rest, ok := extractSeries(ap.patterns.series, cleanedName); ok {
		result.Series, result.SeriesPosition, cleanedName = series, pos, rest
	}

	// Extract bitrate
	if loc := ap.patterns.bitrate.FindStringSubmatchIndex(name); len(loc) > 2 {
		result.Bitrate = parseInt(name[loc[2]:loc[3]])
	}

	// Extract sample rate
	if loc := ap.patterns.sampleRate.FindStringSubmatchIndex(name); len(loc) > 2 {
		rate := parseFloat(name[loc[2]:loc[3]])
		// Convert kHz to Hz if needed
		if rate < 1000 {
			result.SampleRate = int(rate * 1000)
		} else {
			result.SampleRate = int(rate)
		}
	}

	// Clean up audiobook-specific tags
	if ap.patterns.titleClean.MatchString(cleanedName) {
		cleanedName = ap.patterns.titleClean.ReplaceAllLiteralString(cleanedName, "")
	}

	// Try to extract author and title
	ap.extractAuthorTitle(cleanedName, result)

	// Clean up title
	result.Title = cleanTitle(result.Title)

	// Calculate confidence
	result.Confidence = ap.calculateConfidence(result)

	return result
}

// yearIsLastSegment reports whether a trailing year preceded by before is the
// title itself: "George Orwell - 1984" (before = "George Orwell -") has no
// other title segment, while in "Author - Title - 2001" or the scene form
// "Author-Title-MP3-2001" a title precedes the year.
func yearIsLastSegment(before string) bool {
	if before == "" {
		return true
	}

	rest, ok := strings.CutSuffix(before, "-")
	if !ok {
		return false
	}

	if strings.HasSuffix(rest, " ") {
		return !strings.Contains(rest, " - ")
	}

	return !strings.Contains(rest, "-")
}

// extractAuthorTitle attempts to separate author from title.
func (ap *AudiobookParser) extractAuthorTitle(name string, result *AudiobookParseResult) {
	name = strings.TrimSpace(name)

	// Try "Author - Title" pattern
	if loc := ap.patterns.authorDash.FindStringSubmatchIndex(name); len(loc) > 4 {
		potentialAuthor := strings.TrimSpace(name[loc[2]:loc[3]])
		potentialTitle := strings.TrimSpace(name[loc[4]:loc[5]])

		// If author or title contains dots without spaces, it's likely scene format
		// (e.g., "Paul.K.Lunow - Riaru - Willkommen.im.modernsten")
		isSceneFormat := (strings.Contains(potentialAuthor, ".") && !strings.Contains(potentialAuthor, " ")) ||
			(strings.Contains(potentialTitle, ".") && !strings.Contains(potentialTitle, " "))

		if isSceneFormat {
			potentialAuthor = strings.ReplaceAll(potentialAuthor, ".", " ")
			potentialAuthor = logger.JoinStringsSepSkipEmpty(strings.Fields(potentialAuthor), " ")
			potentialTitle = strings.ReplaceAll(potentialTitle, ".", " ")
			potentialTitle = logger.JoinStringsSepSkipEmpty(strings.Fields(potentialTitle), " ")
		}

		// Clean scene tags from title (DE, AUDIOBOOK, FLAC, year, release group, etc.)
		potentialTitle = cleanAudiobookSceneTags(potentialTitle, isSceneFormat)

		// Validate it looks like an author name
		if looksLikePersonName(potentialAuthor) {
			result.Author = potentialAuthor
			result.Title = potentialTitle

			// Check for multiple authors
			if strings.Contains(result.Author, ",") || strings.Contains(result.Author, "&") {
				authors := splitAuthors(result.Author)

				result.Authors = authors
				if len(authors) > 0 {
					result.Author = authors[0]
				}
			}

			return
		}
	}

	// Try scene format "Author-Title-..." pattern (no spaces around dash)
	if loc := ap.patterns.sceneAuthorDash.FindStringSubmatchIndex(name); len(loc) > 4 {
		potentialAuthor := strings.TrimSpace(name[loc[2]:loc[3]])
		potentialTitle := strings.TrimSpace(name[loc[4]:loc[5]])

		// For scene format, replace dots with spaces (e.g., "Paul.K.Lunow" -> "Paul K Lunow")
		potentialAuthor = strings.ReplaceAll(potentialAuthor, ".", " ")
		potentialAuthor = logger.JoinStringsSepSkipEmpty(
			strings.Fields(potentialAuthor),
			" ",
		) // Clean up extra spaces

		// Clean scene tags first (before replacing dots/dashes, to preserve structure)
		potentialTitle = cleanAudiobookSceneTags(potentialTitle, true)
		potentialTitle = strings.ReplaceAll(potentialTitle, ".", " ")
		potentialTitle = strings.ReplaceAll(potentialTitle, "-", " ")
		potentialTitle = logger.JoinStringsSepSkipEmpty(
			strings.Fields(potentialTitle),
			" ",
		) // Clean up extra spaces

		// Validate it looks like an author name
		if looksLikePersonName(potentialAuthor) {
			result.Author = potentialAuthor
			result.Title = potentialTitle

			return
		}
	}

	// Try "by Author" pattern
	if loc := ap.patterns.author.FindStringSubmatchIndex(name); len(loc) > 2 {
		result.Author = strings.TrimSpace(name[loc[2]:loc[3]])
		// Remove the author part from name for title
		result.Title = ap.patterns.author.ReplaceAllLiteralString(name, "")
		result.Title = strings.TrimSpace(result.Title)

		return
	}

	// No author found, treat entire name as title
	result.Title = name
}

// extractASIN extracts the ASIN from a match.
func (*AudiobookParser) extractASIN(match string) string {
	return strings.ToUpper(
		strings.TrimSpace(
			database.GetCachedRegexp(reAudioStripASIN).ReplaceAllLiteralString(match, ""),
		),
	)
}

// calculateConfidence calculates the confidence score.
func (*AudiobookParser) calculateConfidence(result *AudiobookParseResult) float64 {
	var conf float64

	// Title is essential
	if result.Title != "" {
		conf += 0.25
	}

	// Author is very helpful
	if result.Author != "" {
		conf += 0.2
	}

	// ASIN is a strong identifier
	if result.ASIN != "" {
		conf += 0.25
	}

	// Narrator adds confidence
	if result.Narrator != "" {
		conf += 0.1
	}

	// Multi-file completeness
	if result.IsMultiFile {
		if len(result.MissingParts) == 0 && result.TotalParts > 0 {
			conf += 0.1 // Complete set
		}

		if len(result.Files) > 1 {
			conf += 0.05
		}
	}

	// Year adds context
	if result.Year > 0 {
		conf += 0.05
	}

	if conf > 1.0 {
		conf = 1.0
	}

	return conf
}

// MatchByRuntime attempts to match an audiobook to a database entry by total runtime.
func (ap *AudiobookParser) MatchByRuntime(
	expectedRuntimeMS int64,
	files []AudiobookFileInfo,
) (bool, float64) {
	return ap.runtimeMatcher.MatchTotalRuntime(expectedRuntimeMS, filesToTracks(files))
}

// UpdateFileRuntimes updates the runtime information for audiobook files.
func (*AudiobookParser) UpdateFileRuntimes(
	result *AudiobookParseResult,
	runtimes map[string]int64,
) {
	var totalRuntime int64

	for fileIndex := range result.Files {
		if runtime, ok := runtimes[result.Files[fileIndex].Filename]; ok {
			result.Files[fileIndex].RuntimeMS = runtime

			totalRuntime += runtime
		}
	}

	result.RuntimeMS = totalRuntime
}

// filesToTracks converts AudiobookFileInfo slice to TrackInfo slice for runtime matching.
func filesToTracks(files []AudiobookFileInfo) []TrackInfo {
	tracks := make([]TrackInfo, len(files))
	for fileIndex := range files {
		f := &files[fileIndex]

		tracks[fileIndex] = TrackInfo{
			Filename:    f.Filename,
			TrackNumber: f.PartNumber,
			RuntimeMS:   f.RuntimeMS,
		}
	}

	return tracks
}

// looksLikePersonName checks if a string looks like a person's name.
// This is case-insensitive to handle NZB titles with lowercase names.
func looksLikePersonName(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return false
	}

	// Should contain at least one space (first + last name) typically
	wordCount := len(strings.Fields(s))
	if wordCount >= 2 && wordCount <= 5 {
		// Check first character is a letter (case-insensitive)
		first := s[0]
		return (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z')
	}

	// Single word could still be valid (mononyms like "Plato")
	if wordCount == 1 {
		first := s[0]
		return (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z')
	}

	return false
}

// splitAuthors splits an author string by common separators.
func splitAuthors(s string) []string {
	// Replace & with comma for uniform splitting
	s = strings.ReplaceAll(s, " & ", ", ")
	s = strings.ReplaceAll(s, " and ", ", ")

	parts := strings.Split(s, ",")

	var authors []string

	for partIndex := range parts {
		p := strings.TrimSpace(parts[partIndex])
		if p != "" {
			authors = append(authors, p)
		}
	}

	return authors
}

// audiobookSceneTags contains common scene tags to strip from audiobook titles.
// Stored as a slice so logger.SlicesContainsI can match case-insensitively without
// a strings.ToUpper allocation on every part.
var audiobookSceneTags = []string{
	// Audio formats
	"FLAC", "MP3", "AAC", "OGG", "OPUS",
	"WAV", "ALAC", "APE", "WMA", "M4A", "M4B",
	// Country codes
	"DE", "US", "UK", "EU", "JP", "AU",
	"CA", "FR", "IT", "ES", "NL", "SE",
	"NO", "DK", "FI", "AT", "CH", "BE",
	// Media types
	"AUDIOBOOK", "EBOOK", "CD", "DVD",
	// Scene tags
	"RETAIL", "WEB", "PROPER", "REPACK", "INT",
	"INTERNAL", "READNFO",
}

// cleanAudiobookSceneTags removes common scene tags from audiobook titles.
// It handles formats like "Title-DE-AUDIOBOOK-CD-FLAC-2001-oNePiEcE". Only a
// scene name (scene) has a release group at the end: in "Dune - Messiah" or
// "Catch-22" the last word is part of the title. A title without tags is
// returned as it is.
func cleanAudiobookSceneTags(title string, scene bool) string {
	// Split by common separators
	parts := strings.FieldsFunc(title, func(r rune) bool {
		return r == '-' || r == '_'
	})

	if len(parts) <= 1 {
		return title
	}

	// Find where the actual title ends and scene tags begin
	// Work backwards from the end, removing known tags
	lastValidIdx := len(parts) - 1

	for partIndex, part := range slices.Backward(parts) {
		part := strings.TrimSpace(part)

		// Check if it's a known scene tag
		if logger.SlicesContainsI(audiobookSceneTags, part) {
			lastValidIdx = partIndex - 1
			continue
		}

		// Check if it's a year (4 digits starting with 19 or 20)
		if len(part) == 4 && (logger.HasPrefixI(part, "19") || logger.HasPrefixI(part, "20")) {
			if _, err := strconv.Atoi(part); err == nil {
				lastValidIdx = partIndex - 1
				continue
			}
		}

		// Check if it looks like a release group (all caps/mixed, short, at the end)
		if scene && partIndex == len(parts)-1 && len(part) <= 12 && isAlphanumeric(part) {
			// Likely a release group - skip it
			lastValidIdx = partIndex - 1
			continue
		}

		// This part looks like actual title content, stop here
		break
	}

	if lastValidIdx == len(parts)-1 {
		return title
	}

	if lastValidIdx < 0 {
		lastValidIdx = 0
	}

	return logger.JoinStringsSepSkipEmpty(parts[:lastValidIdx+1], " ")
}

// isAlphanumeric checks if a string contains only alphanumeric characters.
func isAlphanumeric(s string) bool {
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}

	return len(s) > 0
}

// normalizeISBN strips the "ISBN:" prefix, hyphens, and spaces, and uppercases
// any trailing 'x' (the only letter that appears in a valid ISBN).
func normalizeISBN(isbn string) string {
	isbn = database.GetCachedRegexp(reStripISBN).ReplaceAllLiteralString(isbn, "")
	isbn = strings.ReplaceAll(isbn, "-", "")

	isbn = strings.ReplaceAll(isbn, " ", "")
	if len(isbn) > 0 && isbn[len(isbn)-1] == 'x' {
		isbn = logger.JoinStrings(isbn[:len(isbn)-1], "X")
	}

	return isbn
}

// parseFloat parses a string to float64, returning 0 on error.
func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}

	return f
}
