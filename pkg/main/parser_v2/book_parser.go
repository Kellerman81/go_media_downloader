package parser_v2

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// BookParser handles parsing of ebook filenames and metadata.
type BookParser struct {
	patterns *bookPatterns
}

// bookPatterns contains compiled regex patterns for book parsing.
type bookPatterns struct {
	isbn13     *regexp.Regexp
	isbn10     *regexp.Regexp
	asin       *regexp.Regexp
	year       *regexp.Regexp
	series     *regexp.Regexp
	seriesNum  *regexp.Regexp
	author     *regexp.Regexp
	retail     *regexp.Regexp
	format     *regexp.Regexp
	formatTag  *regexp.Regexp
	proper     *regexp.Regexp
	repack     *regexp.Regexp
	group      *regexp.Regexp
	authorDash *regexp.Regexp
}

// NewBookParser creates a new BookParser with compiled patterns.
func NewBookParser() *BookParser {
	return &BookParser{
		patterns: compileBookPatterns(),
	}
}

// Book pattern strings as constants so they can be used as cache keys.
const (
	reBookISBN13    = `(?i)(?:isbn[:\s-]*)?(97[89](?:[\s-]?\d){10})`
	reBookISBN10    = `(?i)(?:isbn[:\s-]?)?\d(?:[\s-]?\d){8}[\s-]?[\dxX]`
	reBookASIN      = `(?i)(?:asin[:\s-]?)?B0[A-Z0-9]{8}`
	reBookYear      = `[\(\[]?((?:19|20)\d{2})[\)\]]?`
	reBookSeries    = `(?i)(?:\(|\[)?\s*([^()\[\]]+?)(?:(?:\s*,\s*|\s+)(?:book|no\.?|vol\.?|volume)|\s*,?\s*#)\s*(\d+(?:\.\d+)?)\s*(?:\)|\])?`
	reBookSeriesNum = `(?i)(?:(?:^|[^a-z0-9])(?:book|no\.?|vol\.?|volume)|#)\s*(\d+(?:\.\d+)?)`
	reBookAuthor    = `^([^-]+?)\s*-\s*`
	reBookRetail    = `(?i)[\[\(]?retail[\]\)]?`
	reBookGroup     = `(?i)[\[\(]([a-z0-9_-]+)[\]\)]$`
	// Release titles carry no file extension, so the format comes from tokens
	// like "RETAIL.EPUB-GRP" or "[epub]". doc/txt/rtf/lit are left out on purpose:
	// as bare words they are too ambiguous in a title.
	reBookFormat     = `(?i)\b(epub|azw3|azw|mobi|pdf|cbz|cbr|djvu|fb2)\b`
	reBookFormatTag  = `(?i)[\[\(]\s*(?:epub|azw3|azw|mobi|pdf|cbz|cbr|djvu|fb2)\s*[\]\)]`
	reBookProper     = `(?i)\bproper\b`
	reBookRepack     = `(?i)\brepack\b`
	reBookAuthorDash = `^(.+?)\s+-\s+(.+)$`
	reBookStripASIN  = `(?i)asin[:\s-]*`
)

// compileBookPatterns returns the shared book pattern set, fetching each
// compiled regexp from the global cache (compiled once, reused on every call).
func compileBookPatterns() *bookPatterns {
	return &bookPatterns{
		isbn13:     database.GetCachedRegexp(reBookISBN13),
		isbn10:     database.GetCachedRegexp(reBookISBN10),
		asin:       database.GetCachedRegexp(reBookASIN),
		year:       database.GetCachedRegexp(reBookYear),
		series:     database.GetCachedRegexp(reBookSeries),
		seriesNum:  database.GetCachedRegexp(reBookSeriesNum),
		author:     database.GetCachedRegexp(reBookAuthor),
		retail:     database.GetCachedRegexp(reBookRetail),
		format:     database.GetCachedRegexp(reBookFormat),
		formatTag:  database.GetCachedRegexp(reBookFormatTag),
		proper:     database.GetCachedRegexp(reBookProper),
		repack:     database.GetCachedRegexp(reBookRepack),
		group:      database.GetCachedRegexp(reBookGroup),
		authorDash: database.GetCachedRegexp(reBookAuthorDash),
	}
}

// Parse parses a book filename and returns the extracted information.
func (bp *BookParser) Parse(filename string) *BookParseResult {
	result := &BookParseResult{
		ParseResult: ParseResult{
			SourceFile: filename,
			MediaType:  MediaTypeBook,
		},
	}

	// Get extension and base name
	name, ext := splitKnownExt(filename)

	result.Format = logger.ExtToFormat(ext)

	// Clean common separators
	name = strings.ReplaceAll(name, "_", " ")

	cleanedName := name

	// Extract ISBN-13
	if match := findISBN(bp.patterns.isbn13, name, ValidateISBN13); match != "" {
		result.ISBN13 = normalizeISBN(match)
		cleanedName = strings.Replace(cleanedName, match, "", 1)

		result.Confidence += 0.3
	}

	// Extract ISBN-10
	if match := findISBN(bp.patterns.isbn10, name, ValidateISBN10); match != "" &&
		result.ISBN13 == "" {
		result.ISBN10 = normalizeISBN(match)
		cleanedName = strings.Replace(cleanedName, match, "", 1)

		result.Confidence += 0.2
	}

	// Extract ASIN
	if match := bp.patterns.asin.FindString(name); match != "" {
		result.ASIN = bp.extractASIN(match)
		cleanedName = strings.Replace(cleanedName, logger.JoinStrings("[", match, "]"), "", 1)
		cleanedName = strings.Replace(cleanedName, logger.JoinStrings("(", match, ")"), "", 1)
		cleanedName = strings.Replace(cleanedName, match, "", 1)

		result.Confidence += 0.2
	}

	// Check for retail indicator
	if bp.patterns.retail.MatchString(name) {
		result.IsRetail = true
		cleanedName = bp.patterns.retail.ReplaceAllLiteralString(cleanedName, "")
	}

	if result.Format == "" {
		result.Format = bp.formatFromTokens(name)
	}

	cleanedName = bp.patterns.formatTag.ReplaceAllLiteralString(cleanedName, "")

	result.Proper = bp.patterns.proper.MatchString(name)
	result.Repack = bp.patterns.repack.MatchString(name)

	// Extract year BEFORE release group (group pattern matches digits too,
	// e.g. reBookGroup's [a-z0-9_-]+ matches a bare "(2020)" and would
	// consume/strip the year as a "release group" before year-extraction
	// ever ran, leaving Year at 0 - matches audiobook_parser.go's ordering
	// for the identical reason).
	if loc := bp.patterns.year.FindStringSubmatchIndex(cleanedName); len(loc) > 2 {
		result.Year = parseInt(cleanedName[loc[2]:loc[3]])
		// Only remove year if it's in parentheses/brackets or standalone
		fullMatch := cleanedName[loc[0]:loc[1]]
		if strings.Contains(fullMatch, "(") || strings.Contains(fullMatch, "[") {
			cleanedName = strings.Replace(cleanedName, fullMatch, "", 1)
		}
	}

	// Extract release group (typically at the end)
	if loc := bp.patterns.group.FindStringSubmatchIndex(cleanedName); len(loc) > 2 {
		result.ReleaseGroup = cleanedName[loc[2]:loc[3]]
		cleanedName = bp.patterns.group.ReplaceAllLiteralString(cleanedName, "")
	}

	// Extract series information
	if series, pos, rest, ok := extractSeries(bp.patterns.series, cleanedName); ok {
		result.Series, result.SeriesPosition, cleanedName = series, pos, rest
	} else if loc := bp.patterns.seriesNum.FindStringSubmatchIndex(cleanedName); len(loc) > 2 {
		result.SeriesPosition = cleanedName[loc[2]:loc[3]]
		cleanedName = bp.patterns.seriesNum.ReplaceAllLiteralString(cleanedName, "")
	}

	// Try to split author from title
	bp.extractAuthorTitle(cleanedName, result)

	// Clean up title
	result.Title = cleanTitle(result.Title)

	// Set confidence based on extracted data
	result.Confidence = bp.calculateConfidence(result)

	return result
}

// ParseWithPath parses a book filename with its full path for additional context.
func (bp *BookParser) ParseWithPath(fullpath string) *BookParseResult {
	filename := filepath.Base(fullpath)
	result := bp.Parse(filename)

	result.SourcePath = fullpath

	// Try to extract additional info from parent directories
	dir := filepath.Dir(fullpath)
	parentDir := filepath.Base(dir)

	// If we didn't find an author, check parent directory
	if result.Author == "" && parentDir != "." && parentDir != "" {
		// Common pattern: Author/Book Title.epub
		if !isNumericOnly(parentDir) {
			// Check if parent looks like an author name
			if bp.looksLikeAuthor(parentDir) {
				result.Author = cleanTitle(parentDir)
			}
		}
	}

	// Check if grandparent directory could be author (Author/Series/Book.epub)
	if result.Author == "" {
		grandParent := filepath.Base(filepath.Dir(dir))
		if grandParent != "." && grandParent != "" && bp.looksLikeAuthor(grandParent) {
			result.Author = cleanTitle(grandParent)
			// Parent might be series name
			if result.Series == "" && parentDir != "." && !isNumericOnly(parentDir) {
				result.Series = cleanTitle(parentDir)
			}
		}
	}

	return result
}

// formatFromTokens returns the best-scoring ebook format named in name, so a
// multi-format pack ("EPUB.MOBI.PDF") is scored by the best format it contains.
func (bp *BookParser) formatFromTokens(name string) string {
	var best string

	bestRank := -1

	mList := bp.patterns.format.FindAllStringSubmatch(name, -1)
	for mIndex := range mList {
		format := strings.ToLower(mList[mIndex][1])
		if rank := slices.Index(bookFormatPreference, format); rank != -1 &&
			(bestRank == -1 || rank < bestRank) {
			best, bestRank = format, rank
		}
	}

	return best
}

// bookFormatPreference orders the token formats best-first; it mirrors the
// format scores in parser.calculateBookFormatPriority.
var bookFormatPreference = []string{
	"epub", "azw3", "azw", "mobi", "cbz", "cbr", "pdf", "djvu", "fb2",
}

// extractAuthorTitle attempts to separate author from title in the cleaned name.
func (bp *BookParser) extractAuthorTitle(name string, result *BookParseResult) {
	name = strings.TrimSpace(name)

	// Try "Author - Title" pattern
	if loc := bp.patterns.authorDash.FindStringSubmatchIndex(name); len(loc) > 4 {
		potentialAuthor := strings.TrimSpace(name[loc[2]:loc[3]])
		potentialTitle := strings.TrimSpace(name[loc[4]:loc[5]])

		// Validate it looks like an author name
		if bp.looksLikeAuthor(potentialAuthor) {
			result.Author = potentialAuthor
			result.Title = potentialTitle

			// Check for multiple authors (comma-separated)
			if strings.Contains(result.Author, ",") {
				authors := strings.SplitSeq(result.Author, ",")
				for a := range authors {
					a = strings.TrimSpace(a)
					if a != "" {
						result.Authors = append(result.Authors, a)
					}
				}

				if len(result.Authors) > 0 {
					result.Author = result.Authors[0]
				}
			}

			return
		}
	}

	// No author found, treat entire name as title
	result.Title = name
}

// looksLikeAuthor checks if a string looks like an author name.
func (*BookParser) looksLikeAuthor(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return false
	}

	// Should contain at least one space (first + last name) or be a known format
	// Unless it's a single-name author like "Plato"
	wordCount := len(strings.Fields(s))
	if wordCount >= 2 {
		return true
	}

	// Single word - check if it's capitalized like a name
	if wordCount == 1 {
		// Should start with uppercase
		return s[0] >= 'A' && s[0] <= 'Z'
	}

	return false
}

// extractASIN extracts the ASIN from a match.
func (*BookParser) extractASIN(match string) string {
	// Remove "ASIN:" prefix if present
	return strings.ToUpper(
		strings.TrimSpace(
			database.GetCachedRegexp(reBookStripASIN).ReplaceAllLiteralString(match, ""),
		),
	)
}

// calculateConfidence calculates the confidence score based on extracted data.
func (*BookParser) calculateConfidence(result *BookParseResult) float64 {
	var conf float64

	// Title is essential
	if result.Title != "" {
		conf += 0.3
	}

	// Author is very helpful
	if result.Author != "" {
		conf += 0.2
	}

	// ISBNs are strong identifiers
	if result.ISBN13 != "" {
		conf += 0.25
	} else if result.ISBN10 != "" {
		conf += 0.2
	}

	// ASIN is a good identifier
	if result.ASIN != "" {
		conf += 0.15
	}

	// Year adds context
	if result.Year > 0 {
		conf += 0.05
	}

	// Series info adds context
	if result.Series != "" {
		conf += 0.05
	}

	// Cap at 1.0
	if conf > 1.0 {
		conf = 1.0
	}

	return conf
}

// extractSeries applies a series pattern (group 1 name, group 2 position) to
// name. Group 1 starts at the beginning of an unbracketed name, so it would
// also swallow the "Author - " part; the series name is therefore cut at the
// last " - ", and only the marker ("Vol. 3", "#2") is removed from the name so
// author and title stay available. A bracketed series ("(Mistborn Book 1)")
// is removed as a whole.
func extractSeries(re *regexp.Regexp, name string) (series, pos, rest string, ok bool) {
	loc := re.FindStringSubmatchIndex(name)
	if len(loc) < 6 || loc[2] == -1 || loc[4] == -1 {
		return "", "", name, false
	}

	raw := name[loc[2]:loc[3]]

	// "Author - Series - Book 1 - Title": the series is a segment of its own
	// (the group ends in the separator). Then the whole segment goes.
	series = strings.TrimRight(raw, " -")
	ownSegment := len(series) < len(raw) && strings.HasSuffix(strings.TrimRight(raw, " "), "-")

	segStart := loc[2]
	if idx := strings.LastIndex(series, " - "); idx != -1 {
		segStart += idx
		series = series[idx+3:]
	}

	pos = name[loc[4]:loc[5]]

	bracketed := name[loc[0]] == '(' || name[loc[0]] == '['
	if ownSegment && !bracketed {
		rest = strings.TrimLeft(
			logger.JoinStrings(name[:segStart], " ", strings.TrimLeft(name[loc[1]:], " ")),
			" -",
		)

		return strings.TrimSpace(series), pos, rest, true
	}

	cut := loc[3]
	if bracketed {
		cut = loc[0]
	}

	return strings.TrimSpace(series), pos, logger.JoinStrings(name[:cut], " ", name[loc[1]:]), true
}

// findISBN returns the first match of re in s that is not part of a longer
// digit run and whose checksum is valid. Without these checks a 13-digit ISBN
// followed by a year was read as a 17-digit "ISBN", and any digit run of the
// right length was accepted.
func findISBN(re *regexp.Regexp, s string, valid func(string) bool) string {
	locList := re.FindAllStringIndex(s, -1)
	for locIndex := range locList {
		if locList[locIndex][0] > 0 && s[locList[locIndex][0]-1] >= '0' &&
			s[locList[locIndex][0]-1] <= '9' {
			continue
		}

		if locList[locIndex][1] < len(s) && isDigitOrLetter(s[locList[locIndex][1]]) {
			continue
		}

		if match := s[locList[locIndex][0]:locList[locIndex][1]]; valid(normalizeISBN(match)) {
			return match
		}
	}

	return ""
}

// ValidateISBN13 validates an ISBN-13 checksum.
func ValidateISBN13(isbn string) bool {
	isbn = strings.ReplaceAll(isbn, "-", "")
	isbn = strings.ReplaceAll(isbn, " ", "")

	if len(isbn) != 13 {
		return false
	}

	var sum int

	for byteOffset, c := range isbn {
		if c < '0' || c > '9' {
			return false
		}

		digit := int(c - '0')
		if byteOffset%2 == 0 {
			sum += digit
		} else {
			sum += digit * 3
		}
	}

	return sum%10 == 0
}

// ValidateISBN10 validates an ISBN-10 checksum.
func ValidateISBN10(isbn string) bool {
	isbn = strings.ReplaceAll(isbn, "-", "")
	isbn = strings.ReplaceAll(isbn, " ", "")

	if len(isbn) != 10 {
		return false
	}

	var sum int

	for byteOffset, c := range isbn {
		var digit int

		switch {
		case c >= '0' && c <= '9':
			digit = int(c - '0')
		case (c == 'X' || c == 'x') && byteOffset == 9:
			digit = 10
		default:
			return false
		}

		sum += (10 - byteOffset) * digit
	}

	return sum%11 == 0
}

// cleanTitle cleans up a title string.
func cleanTitle(title string) string {
	return strings.Trim(logger.JoinStringsSepSkipEmpty(strings.Fields(title), " "), ".-_,;: ")
}

// parseInt parses a string to int, returning 0 on error.
func parseInt(s string) int {
	var result int

	for _, c := range s {
		if c >= '0' && c <= '9' {
			result = result*10 + int(c-'0')
		}
	}

	return result
}

// isNumericOnly checks if a string contains only digits.
func isNumericOnly(s string) bool {
	if s == "" {
		return false
	}

	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}
