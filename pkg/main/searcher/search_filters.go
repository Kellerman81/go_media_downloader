package searcher

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
)

// filterTestQualityWanted checks if the quality attributes of the
// Nzbwithprio entry match the wanted quality configuration. It returns
// true if any unwanted quality is found to stop further processing of
// the entry.
//
// Optimized: Removed slice allocation by inlining checks directly.
// This avoids creating a temporary slice struct on every call.
func (s *ConfigSearcher) filterTestQualityWanted(
	entry *apiexternal_v2.Nzbwithprio,
	quality *config.QualityConfig,
) bool {
	if quality == nil {
		return false
	}

	// delay_minutes: a release younger than that waits for a later search.
	if quality.DelayMinutes > 0 && !entry.NZB.PubDate.IsZero() &&
		time.Since(entry.NZB.PubDate) < time.Duration(quality.DelayMinutes)*time.Minute {
		entry.Reason = "release too new (delay_minutes)"
		s.logdenied("", entry)

		return true
	}

	// min_seeders: a torrent the indexer reports too few seeders for.
	if quality.MinSeeders > 0 && entry.NZB.SeedersKnown && entry.NZB.Seeders < quality.MinSeeders {
		entry.Reason = "too few seeders (min_seeders)"
		s.logdenied("", entry)

		return true
	}

	// Check Resolution
	if quality.WantedResolutionLen >= 1 && entry.Info.Resolution != "" {
		if !logger.SlicesContainsI(quality.WantedResolution, entry.Info.Resolution) {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "unwanted Resolution").
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrFound, entry.Info.Resolution).
				Strs(logger.StrWanted, quality.WantedResolution).
				Msg(skippedstr)

			entry.Reason = "unwanted Resolution"
			s.logdenied("", entry)

			return true
		}
	}

	// Check Quality
	if quality.WantedQualityLen >= 1 && entry.Info.Quality != "" {
		if !logger.SlicesContainsI(quality.WantedQuality, entry.Info.Quality) {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "unwanted Quality").
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrFound, entry.Info.Quality).
				Strs(logger.StrWanted, quality.WantedQuality).
				Msg(skippedstr)

			entry.Reason = "unwanted Quality"
			s.logdenied("", entry)

			return true
		}
	}

	// Check Audio
	if quality.WantedAudioLen >= 1 && entry.Info.Audio != "" {
		if !logger.SlicesContainsI(quality.WantedAudio, entry.Info.Audio) {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "unwanted Audio").
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrFound, entry.Info.Audio).
				Strs(logger.StrWanted, quality.WantedAudio).
				Msg(skippedstr)

			entry.Reason = "unwanted Audio"
			s.logdenied("", entry)

			return true
		}
	}

	// Check Codec
	if quality.WantedCodecLen >= 1 && entry.Info.Codec != "" {
		if !logger.SlicesContainsI(quality.WantedCodec, entry.Info.Codec) {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "unwanted Codec").
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrFound, entry.Info.Codec).
				Strs(logger.StrWanted, quality.WantedCodec).
				Msg(skippedstr)

			entry.Reason = "unwanted Codec"
			s.logdenied("", entry)

			return true
		}
	}

	// Check Audio Format (for music/audiobooks)
	if quality.WantedAudioFormatsLen >= 1 && entry.Info.AudioFormat != "" {
		if !audioFormatWanted(quality, &entry.Info) {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "unwanted AudioFormat").
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrFound, entry.Info.AudioFormat).
				Strs(logger.StrWanted, quality.WantedAudioFormats).
				Msg(skippedstr)

			entry.Reason = "unwanted AudioFormat"
			s.logdenied("", entry)

			return true
		}
	}

	// min_audio_bitrate: a release naming a lower bitrate (not a lossless one).
	if !entry.Info.IsAudioBitrateAcceptable(quality) {
		logger.Logtype("debug", 0).
			Str(logger.StrReason, "audio bitrate too low").
			Str(logger.StrTitle, entry.NZB.Title).
			Int(logger.StrFound, entry.Info.AudioBitrate).
			Int(logger.StrWanted, quality.MinAudioBitrate).
			Msg(skippedstr)

		entry.Reason = "audio bitrate too low"
		s.logdenied("", entry)

		return true
	}

	return false
}

// audioFormatFromCategory infers an audio format string from a Newznab category ID.
// Standard Newznab music categories:
//
//	3010 = MP3
//	3040 = Lossless (typically FLAC)
//
// Returns empty string for unknown/generic categories.
// audioFormatWanted reports whether the release's audio format is in
// wanted_audio_formats, by name or as the same audio quality ("m4a" for a
// wanted "aac": both are the AAC quality).
func audioFormatWanted(quality *config.QualityConfig, info *database.ParseInfo) bool {
	if logger.SlicesContainsI(quality.WantedAudioFormats, info.AudioFormat) {
		return true
	}

	id := info.Gettypeids(info.AudioFormat, database.DBConnect.GetaudioformatsIn)
	if id == 0 {
		return false
	}

	for i := range quality.WantedAudioFormats {
		if info.Gettypeids(quality.WantedAudioFormats[i], database.DBConnect.GetaudioformatsIn) == id {
			return true
		}
	}

	return false
}

func audioFormatFromCategory(category string) string {
	switch category {
	case "3010":
		return "mp3"
	case "3040":
		return "flac"
	}

	return ""
}

// resolutionFromCategory infers a video resolution string from a Newznab category ID.
// Standard Newznab video categories:
//
//	2030/5030 = SD  → "480p"
//	2040/5040 = HD  → "1080p" only when the indexer also reports UHD categories (2045/5045),
//	                  confirming the release is not UHD
//	2045/5045 = UHD → "2160p"
//
// supportedCategories should be the Provider.SupportedCategories for the source indexer.
// Returns empty string when resolution cannot be reliably determined.
func resolutionFromCategory(category string, supportedCategories []string) string {
	switch category {
	case "2045", "5045":
		return "2160p"
	case "2040", "5040":
		// Only map HD to 1080p when we know the indexer distinguishes UHD;
		// if the indexer has no UHD category, HD could mean anything ≥720p.
		for supportedCategoryIndex := range supportedCategories {
			if supportedCategories[supportedCategoryIndex] == "2045" ||
				supportedCategories[supportedCategoryIndex] == "5045" {
				return "1080p"
			}
		}

		return ""

	case "2030", "5030":
		return "480p"
	}

	return ""
}

// validateSize checks if an NZB entry meets size-related validation criteria.
// It verifies whether the entry should be skipped based on empty size configuration
// and performs additional size filtering.
//
// Parameters:
//   - entry: The NZB entry to validate
//
// Returns:
//   - true if the entry should be filtered out due to size constraints, false otherwise
func (s *ConfigSearcher) validateSize(entry *apiexternal_v2.Nzbwithprio) bool {
	if entry.NZB.Indexer == nil {
		return false
	}

	skipemptysize := s.Quality.QualityIndexerByQualityAndTemplateSkipEmpty(entry.NZB.Indexer)
	if !skipemptysize {
		// A custom RSS-list search builds a synthetic indexer whose name is
		// the list's own name (never a real quality-profile TemplateIndexer
		// value, so the lookup above always misses) - resolve the list's own
		// SkipEmptySize instead of borrowing an unrelated indexer's setting.
		if listcfg := entry.NZB.Indexer.Getlistbyindexer(); listcfg != nil {
			skipemptysize = listcfg.SkipEmptySize
		}
	}

	if skipemptysize && entry.NZB.Size == 0 {
		s.logdenied("no size", entry)

		return true
	}

	return s.filterSizeNzbs(entry)
}

// singleTrackExts are audio extensions that mark a release title as a single
// posted file. m4b is left out: one m4b file is usually a complete audiobook.
var singleTrackExts = map[string]struct{}{
	".mp3":  {},
	".flac": {},
	".m4a":  {},
	".ogg":  {},
	".opus": {},
	".aac":  {},
	".wav":  {},
	".wma":  {},
}

// checksingletrack rejects music and audiobook releases whose title is one
// posted audio file ("Artist - Album - 05 - Song.flac", `[06/17] - "06-x.flac"`).
// They resolve to the right album or book but hold one track, so the item stays
// missing and the next search grabs the next track. Returns true to skip.
func (s *ConfigSearcher) checksingletrack(entry *apiexternal_v2.Nzbwithprio) bool {
	if s.Cfgp.IsType != config.MediaTypeMusic && s.Cfgp.IsType != config.MediaTypeAudiobook {
		return false
	}

	if _, ok := singleTrackExts[logger.FileExt(strings.TrimRight(entry.NZB.Title, `" `))]; !ok {
		return false
	}

	s.logdenied("single track", entry)

	return true
}

// minAudiobookBytesPerHour is the smallest plausible size of one hour of
// audiobook audio: 10 MiB/h is ~23 kbps, below the 32 kbps mono floor that
// spoken-word encodes go down to.
const minAudiobookBytesPerHour = 10 << 20

// checkruntimesize rejects audiobook releases far too small for the book's
// known runtime - sample posts of a few MB that the import later moves to
// wrong_runtime, after which the book is searched and grabbed again.
// Returns true to skip.
func (s *ConfigSearcher) checkruntimesize(entry *apiexternal_v2.Nzbwithprio) bool {
	if s.Cfgp.IsType != config.MediaTypeAudiobook || entry.NZB.Size <= 0 ||
		entry.Info.DbaudiobookID == 0 {
		return false
	}

	runtime := database.Getdatarow[int64](
		false,
		"select runtime_minutes from dbaudiobooks where id = ?",
		&entry.Info.DbaudiobookID,
	)
	if runtime < 30 || entry.NZB.Size >= runtime*minAudiobookBytesPerHour/60 {
		return false
	}

	s.logdenied1Int64("too small for runtime", entry)

	return true
}

// validateEntry combines multiple validation steps.
func (s *ConfigSearcher) validateEntry(
	e, entry *apiexternal_v2.Nzbwithprio,
	qual *config.QualityConfig,
) bool {
	// History check
	if s.checkhistory(entry, qual) {
		return true
	}

	if s.checkruntimesize(entry) {
		return true
	}

	// Episode check for series
	if s.searchActionType != logger.StrRss && s.checkepisode(e, entry) {
		return true
	}

	// Reject multi-episode packs for date-identified series.
	// A title containing 2+ date patterns is a pack, not a single episode.
	if entry.Info.Date != "" &&
		entry.Info.DbserieID != 0 &&
		database.Getdatarow[string](
			false,
			database.QueryDbseriesGetIdentifiedByID,
			&entry.Info.DbserieID,
		) == logger.StrDate &&
		database.RegexGetMatchesFind(
			`\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2}`,
			entry.NZB.Title,
			2,
		) {
		s.logdenied("multi-date pack", entry)

		return true
	}

	// Regex filtering
	if s.filterRegexNzbs(entry, qual) {
		return true
	}

	// Priority calculation
	if entry.Info.Priority == 0 {
		parser.GetPriorityMapQual(&entry.Info, s.Cfgp, qual, false, true)

		if entry.Info.Priority == 0 {
			s.logdenied1Str("unknown Prio", entry, logger.StrFound, entry.Info.Title)

			return true
		}
	}

	entry.Info.StripTitlePrefixPostfixGetQual(qual)

	// Quality validation
	if s.filterTestQualityWanted(entry, qual) {
		return true
	}

	// Priority validation
	if s.getminimumpriority(entry, qual) {
		return true
	}

	// Existing files are compared on the comparable scale (books: format only).
	// entry.Info.Priority keeps the full score for ranking releases.
	cmpPrio := parser.ComparablePriority(&entry.Info, s.Cfgp)

	if entry.MinimumPriority != 0 && entry.MinimumPriority == cmpPrio {
		s.logdenied("same Prio", entry)

		return true
	}

	if entry.MinimumPriority != 0 {
		minDiff := qual.UseForPriorityMinDifference

		threshold := entry.MinimumPriority
		if minDiff != 0 {
			threshold += minDiff
		}

		if cmpPrio <= threshold {
			logger.Logtype("debug", 0).
				Str(logger.StrReason, "lower Prio").
				Str(logger.StrTitle, entry.NZB.Title).
				Int(logger.StrFound, cmpPrio).
				Int(logger.StrWanted, entry.MinimumPriority).
				Msg(skippedstr)

			entry.Reason = "lower Prio"
			s.logdenied("", entry)

			return true
		}
	}

	// Year check for movies
	if s.searchActionType != logger.StrRss && s.checkyear(e, entry, qual) {
		return true
	}

	// Title check
	if s.checktitle(entry, qual) {
		return true
	}

	logger.Logtype("debug", 4).
		Str(logger.StrQuality, qual.Name).
		Str(logger.StrTitle, entry.NZB.Title).
		Int(logger.StrMinPrio, entry.MinimumPriority).
		Int(logger.StrPriority, entry.Info.Priority).
		Msg("Release ok")

	return false
}

// filterSizeNzbs checks if the NZB entry size is within the configured
// minimum and maximum size limits, and returns true if it should be
// rejected based on its size.
func (s *ConfigSearcher) filterSizeNzbs(entry *apiexternal_v2.Nzbwithprio) bool {
	if entry.NZB.Size == 0 {
		return false // Skip size check if no size info
	}

	for _, dataimport := range s.Cfgp.DataImportMap {
		if dataimport == nil || dataimport.CfgPath == nil {
			continue
		}

		if dataimport.CfgPath.MinSize != 0 && entry.NZB.Size < dataimport.CfgPath.MinSizeByte {
			s.logdenied1Int64("too small", entry)

			return true
		}

		if dataimport.CfgPath.MaxSize != 0 && entry.NZB.Size > dataimport.CfgPath.MaxSizeByte {
			s.logdenied1Int64("too big", entry)

			return true
		}
	}

	for _, data := range s.Cfgp.DataMap {
		if data == nil || data.CfgPath == nil {
			continue
		}

		if data.CfgPath.MinSize != 0 && entry.NZB.Size < data.CfgPath.MinSizeByte {
			s.logdenied1Int64("too small", entry)

			return true
		}

		if data.CfgPath.MaxSize != 0 && entry.NZB.Size > data.CfgPath.MaxSizeByte {
			s.logdenied1Int64("too big", entry)

			return true
		}
	}

	return false
}

// filterRegexNzbs checks if the given NZB entry matches the required regexes
// and does not match any rejected regexes from the quality configuration.
// Returns true if the entry fails the regex checks, false if it passes.
func (s *ConfigSearcher) filterRegexNzbs(
	entry *apiexternal_v2.Nzbwithprio,
	qual *config.QualityConfig,
) bool {
	regexcfg := entry.Getregexcfg(qual)
	if regexcfg == nil {
		s.logdenied1Str("Denied by Regex", entry, strRegexEmpty, "")

		return true
	}

	if regexcfg.RequiredLen >= 1 {
		var bl bool

		for requiredIndex := range regexcfg.Required {
			if database.RegexGetMatchesFind(regexcfg.Required[requiredIndex], entry.NZB.Title, 1) {
				bl = true
				break
			}
		}

		if !bl {
			s.logdenied1Str("not matched required", entry, strCheckedFor, regexcfg.Required[0])

			return true
		}
	}

	for idxr := range regexcfg.Rejected {
		if !database.RegexGetMatchesFind(regexcfg.Rejected[idxr], entry.NZB.Title, 1) {
			continue
		}

		// Check if wanted title matches (allowed)
		if database.RegexGetMatchesFind(regexcfg.Rejected[idxr], entry.WantedTitle, 1) {
			continue
		}

		bl := false
		for wantedAlternateIndex := range entry.WantedAlternates {
			if entry.WantedTitle != entry.WantedAlternates[wantedAlternateIndex].Str1 &&
				database.RegexGetMatchesFind(
					regexcfg.Rejected[idxr],
					entry.WantedAlternates[wantedAlternateIndex].Str1,
					1,
				) {
				bl = true
				break
			}
		}

		if !bl {
			s.logdenied1Str(
				"Denied by Regex",
				entry,
				strRejectedby,
				regexcfg.Rejected[idxr],
			)

			return true
		}
	}

	return false
}

// checkhistory checks if the given entry is already in the history cache
// to avoid duplicate downloads. It checks based on the download URL and title.
// Returns true if a duplicate is found, false otherwise.
func (s *ConfigSearcher) checkhistory(
	entry *apiexternal_v2.Nzbwithprio,
	qual *config.QualityConfig,
) bool {
	if entry.NZB.DownloadURL != "" &&
		database.CheckcachedURLHistory(s.Cfgp.IsType, &entry.NZB.DownloadURL) {
		s.logdenied("already downloaded url", entry)

		return true
	}

	if entry.NZB.Indexer == nil ||
		!qual.QualityIndexerByQualityAndTemplateCheckTitle(entry.NZB.Indexer) {
		return false
	}

	if entry.NZB.Title != "" &&
		database.CheckcachedTitleHistory(s.Cfgp.IsType, &entry.NZB.Title) {
		s.logdenied("already downloaded title", entry)

		return true
	}

	return false
}

// normalizedTitleKey builds a case-insensitive dedupe key from a release title
// and its size bucketed to 10 MiB, so the same release listed by multiple
// indexers (differing URL, case, or slightly different reported size) is only
// parsed once.
func normalizedTitleKey(title string, size int64) string {
	return logger.JoinStrings(
		strings.ToLower(strings.TrimSpace(title)),
		"|",
		strconv.FormatInt(size/(10<<20), 10),
	)
}

// checkprocessed checks if the given entry is already processed using O(1) map lookups
// instead of O(n) loops through denied and accepted lists for better performance.
// Returns true if a match is found on the download URL, exact title, or the
// normalized title+size key (cross-indexer duplicates of the same release).
func (s *ConfigSearcher) checkprocessed(entry *apiexternal_v2.Nzb) bool {
	// O(1) lookup for URL duplicates
	if entry.DownloadURL != "" {
		if _, exists := s.processedURLs[entry.DownloadURL]; exists {
			return true
		}
	}

	// O(1) lookup for title duplicates
	if entry.Title != "" {
		if _, exists := s.processedTitles[entry.Title]; exists {
			return true
		}

		if _, exists := s.processedNorm[normalizedTitleKey(entry.Title, entry.Size)]; exists {
			return true
		}
	}

	return false
}

// checkcorrectid checks if the entry matches the expected ID based on
// whether it is a movie or series. For movies it checks the IMDB ID,
// trimming any "t0" prefix. For series it checks the TVDB ID. If the
// IDs don't match, it logs a message and returns true to skip the entry.
func (s *ConfigSearcher) checkcorrectid(sourceentry, entry *apiexternal_v2.Nzbwithprio) bool {
	if s.searchActionType == logger.StrRss || sourceentry == nil {
		return false
	}

	handler := mediatype.Get(s.Cfgp.IsType)
	if handler == nil {
		return false
	}

	skip, foundID, wantedID := handler.CheckCorrectID(sourceentry, entry)
	if skip {
		logger.Logtype("debug", 0).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Str(logger.StrFound, foundID).
			Str(logger.StrWanted, wantedID).
			Msg(skippedstr)

		s.logdenied("", entry)
	}

	return skip
}

// checkyear validates the year in the entry title against the year
// configured for the wanted entry. It returns false if a match is found,
// or true to skip the entry if no match is found. This is used during
// search result processing to filter entries by year.
func (s *ConfigSearcher) checkyear(
	sourceentry, entry *apiexternal_v2.Nzbwithprio,
	qual *config.QualityConfig,
) bool {
	// Skip year check for media types that don't require it or for RSS searches
	if !mediatype.RequiresYearCheck(s.Cfgp.IsType) ||
		s.searchActionType == logger.StrRss ||
		sourceentry == nil {
		return false
	}

	if !qual.CheckYear && !qual.CheckYear1 {
		return false
	}

	if sourceentry.Info.Year == 0 {
		s.logdenied("no year", entry)

		return true
	}

	targetYear := sourceentry.Info.Year

	if logger.ContainsInt(entry.NZB.Title, targetYear) {
		return false
	}

	if qual.CheckYear1 {
		if logger.ContainsInt(entry.NZB.Title, targetYear+1) ||
			logger.ContainsInt(entry.NZB.Title, targetYear-1) {
			return false
		}
	}

	s.logdenied1UInt16("unwanted Year", entry, sourceentry.Info.Year)

	return true
}

// checkdownloaded checks if the entry at index idx has already been downloaded
// using O(1) map lookup instead of O(n) slice iteration for better performance.
// It returns true if the entry's movie ID or episode ID is in the downloadedMap.
//
// Optimized: Removed unused 'downloaded' slice parameter since downloadedMap
// provides the same functionality with O(1) lookups.
func (s *ConfigSearcher) checkdownloaded(idx int) bool {
	entry := &s.Accepted[idx]

	// Check movie ID for movies
	if entry.NzbmovieID != 0 {
		if _, exists := s.downloadedMap[entry.NzbmovieID]; exists {
			return true
		}
	}

	// Check episode ID for series
	if entry.NzbepisodeID != 0 {
		if _, exists := s.downloadedMap[entry.NzbepisodeID]; exists {
			return true
		}
	}

	// For new media types (books, audiobooks, music), use the handler's GetNzbID
	if !mediatype.SupportsIDSearch(s.Cfgp.IsType) {
		if h := mediatype.Get(s.Cfgp.IsType); h != nil {
			nzbID := h.GetNzbID(entry)
			if nzbID != 0 {
				if _, exists := s.downloadedMap[nzbID]; exists {
					return true
				}
			}
		}
	}

	return false
}

// checktitle validates the title and alternate titles of the entry against
// the wanted title and quality configuration. It returns false if a match is
// found, or true to skip the entry if no match is found. This is an internal
// function used during search result processing.
func (s *ConfigSearcher) checktitle(
	entry *apiexternal_v2.Nzbwithprio,
	qual *config.QualityConfig,
) bool {
	// Checktitle
	if !qual.CheckTitle {
		return false
	}

	if !qual.CheckTitleOnIDSearch && entry.IDSearched {
		return false
	}

	if entry.NZB.Indexer != nil && !entry.NZB.Indexer.CheckTitleOnIDSearch && entry.IDSearched {
		return false
	}

	entry.Info.StripTitlePrefixPostfixGetQual(qual)

	wantedslug := logger.StringToSlugCached(entry.WantedTitle)
	if entry.WantedTitle != "" && qual.CheckTitle &&
		database.ChecknzbtitleB(
			entry.WantedTitle,
			wantedslug,
			entry.NZB.Title,
			qual.CheckYear1,
			entry.Info.Year,
		) {
		return false
	}

	var trytitle string

	if entry.WantedTitle != "" && strings.ContainsRune(entry.Info.Title, ']') {
		if idx := strings.LastIndexByte(entry.Info.Title, ']'); idx != -1 &&
			idx < len(entry.Info.Title)-1 {
			trytitle = logger.TrimLeft(entry.Info.Title[idx+1:], '-', '.', ' ')
			if qual.CheckTitle && entry.WantedTitle != "" &&
				database.ChecknzbtitleB(
					entry.WantedTitle,
					wantedslug,
					trytitle,
					qual.CheckYear1,
					entry.Info.Year,
				) {
				return false
			}
		}
	}

	if entry.Dbid != 0 && len(entry.WantedAlternates) == 0 {
		entry.WantedAlternates = database.GetDbstaticTwoStringOneInt(
			database.Getentryalternatetitlesdirect(&entry.Dbid, s.Cfgp.IsType),
			entry.Dbid,
		)
	}

	if entry.Info.Title == "" || len(entry.WantedAlternates) == 0 {
		s.logdenied("unwanted Title", entry)

		return true
	}

	// Optimized: Removed redundant bounds check (idx >= len is never true in range loop)
	// and use pointer to avoid copying struct on each iteration
	for wantedAlternateIndex := range entry.WantedAlternates {
		alt := &entry.WantedAlternates[wantedAlternateIndex]
		if alt.Str1 == "" {
			continue
		}

		if database.ChecknzbtitleB(
			alt.Str1,
			alt.Str2,
			entry.NZB.Title,
			qual.CheckYear1,
			entry.Info.Year,
		) {
			return false
		}

		if trytitle == "" || trytitle == alt.Str1 || trytitle == entry.WantedTitle {
			continue
		}

		if database.ChecknzbtitleB(
			alt.Str1,
			alt.Str2,
			trytitle,
			qual.CheckYear1,
			entry.Info.Year,
		) {
			return false
		}
	}

	s.logdenied("unwanted Title and alternate", entry)

	return true
}

// checkepisode validates the episode identifier in the entry against the
// season and episode values. It returns false if the identifier matches the
// expected format, or true to skip the entry if the identifier is invalid.
func (s *ConfigSearcher) checkepisode(sourceentry, entry *apiexternal_v2.Nzbwithprio) bool {
	// Only series need episode validation - other types skip this check entirely
	// (return false = don't skip the entry).
	if !mediatype.SupportsSeasonSearch(s.Cfgp.IsType) {
		return false
	}

	// Series-specific episode validation
	if sourceentry == nil {
		s.logdenied("no sourceentry", entry)

		return true
	}

	if sourceentry.Info.Identifier == "" {
		s.logdenied("no identifier", entry)

		return true
	}

	if logger.ContainsI(entry.NZB.Title, sourceentry.Info.Identifier) {
		return false
	}

	if s.checkAlternativeFormats(sourceentry, entry) {
		return false
	}

	if s.checkAlternativeIdentifier(sourceentry, entry) {
		return false
	}

	// Final validation for season/episode format
	if sourceentry.NZB.Season == "" || sourceentry.NZB.Episode == "" {
		s.logdenied1StrNo("unwanted Identifier", entry, &sourceentry.Info)

		return true
	}

	return s.checkEpisodeFormat(sourceentry, entry, entry.Info.Identifier)
}

// checkEpisodeFormat validates the release's parsed episode identifier against
// the wanted season and episode (sourceentry.NZB.Season/Episode).
// Returns false if the identifier is valid, true if the entry should be skipped.
//
// Optimized: Reduced string allocations by building patterns once and reusing them.
// Combined suffix pattern checks to minimize iterations.
func (s *ConfigSearcher) checkEpisodeFormat(
	sourceentry, entry *apiexternal_v2.Nzbwithprio,
	identifier string,
) bool {
	sprefix, eprefix := "s", "e"
	if logger.ContainsI(identifier, "x") {
		sprefix = ""
		eprefix = "x"
	} else if !logger.ContainsI(identifier, "s") && !logger.ContainsI(identifier, "e") {
		s.logdenied1StrNo("unwanted Identifier", entry, &sourceentry.Info)

		return true
	}

	// The parser zero-pads the release identifier (S01E05) while the wanted
	// season may be stored unpadded ("1"); requiring the episode prefix right
	// after the season keeps season 1 from matching S10/S11.
	season := sourceentry.NZB.Season
	if !logger.HasPrefixI(identifier, logger.JoinStrings(sprefix, season, eprefix)) &&
		!logger.HasPrefixI(identifier, logger.JoinStrings(sprefix, "0", season, eprefix)) {
		s.logdenied1StrNo("unwanted Season", entry, &sourceentry.Info)

		return true
	}

	episode := sourceentry.NZB.Episode
	if !logger.ContainsI(identifier, episode) {
		s.logdenied1StrNo("unwanted Identifier", entry, &sourceentry.Info)

		return true
	}

	// Check episode suffixes with all prefix combinations
	// episodePrefixes = {"", " ", "0", " 0"}
	for episodePrefixeIndex := range episodePrefixes {
		suffix := logger.JoinStrings(eprefix, episodePrefixes[episodePrefixeIndex], episode)
		if logger.HasSuffixI(identifier, suffix) {
			return false
		}
	}

	// Multi-episode identifiers (S01E05E06, S01E05-E06): the wanted episode
	// followed by a separator anywhere in the identifier.
	for episodePrefixeIndex2 := range episodePrefixes {
		base := logger.JoinStrings(eprefix, episodePrefixes[episodePrefixeIndex2], episode)
		if logger.ContainsI(identifier, logger.JoinStrings(base, eprefix)) ||
			logger.ContainsI(identifier, logger.JoinStrings(base, logger.StrSpace)) ||
			logger.ContainsI(identifier, logger.JoinStrings(base, logger.StrDash)) {
			return false
		}
	}

	s.logdenied1StrNo("unwanted Identifier", entry, &sourceentry.Info)

	return true
}

// checkAlternativeFormats checks for alternative identifier formats when season and episode are not explicitly specified.
// It handles cases where the original identifier uses a hyphen separator, and checks if the entry title
// contains the same identifier with dot or space separators instead.
// Returns true if an alternative format match is found, otherwise false.
func (*ConfigSearcher) checkAlternativeFormats(
	sourceentry, entry *apiexternal_v2.Nzbwithprio,
) bool {
	if sourceentry.NZB.Season == "" && sourceentry.NZB.Episode == "" &&
		strings.ContainsRune(sourceentry.Info.Identifier, '-') {
		// Check dot separator
		if strings.ContainsRune(entry.NZB.Title, '.') &&
			logger.ContainsI(entry.NZB.Title,
				logger.StringReplaceWith(sourceentry.Info.Identifier, '-', '.')) {
			return true
		}

		// Check space separator
		if strings.ContainsRune(entry.NZB.Title, ' ') &&
			logger.ContainsI(entry.NZB.Title,
				logger.StringReplaceWith(sourceentry.Info.Identifier, '-', ' ')) {
			return true
		}
	}

	return false
}

// checkAlternativeIdentifier checks for alternative identifier formats by converting and transforming the source identifier.
// It handles cases like removing leading 's/S', converting 'E/e' to 'x' format, and checking for alternative separators.
// Returns true if an alternative identifier match is found in the entry title, otherwise false.
func (*ConfigSearcher) checkAlternativeIdentifier(
	sourceentry, entry *apiexternal_v2.Nzbwithprio,
) bool {
	// S01E05 -> 1x05; season 0 keeps its zero (S00E05 -> 0x05).
	altIdentifier := logger.TrimLeft(sourceentry.Info.Identifier, 's', 'S')
	for len(altIdentifier) > 1 && altIdentifier[0] == '0' && altIdentifier[1] >= '0' &&
		altIdentifier[1] <= '9' {
		altIdentifier = altIdentifier[1:]
	}

	// Convert E/e to x format
	if strings.ContainsRune(altIdentifier, 'E') {
		logger.StringReplaceWithP(&altIdentifier, 'E', 'x')
	} else if strings.ContainsRune(altIdentifier, 'e') {
		logger.StringReplaceWithP(&altIdentifier, 'e', 'x')
	}

	if containsNumberTokenI(entry.NZB.Title, altIdentifier) {
		return true
	}

	// Check alternative separators for converted identifier
	if sourceentry.NZB.Season == "" && sourceentry.NZB.Episode == "" &&
		strings.ContainsRune(sourceentry.Info.Identifier, '-') {
		if strings.ContainsRune(entry.NZB.Title, '.') &&
			containsNumberTokenI(entry.NZB.Title, logger.StringReplaceWith(altIdentifier, '-', '.')) {
			return true
		}

		if strings.ContainsRune(entry.NZB.Title, ' ') &&
			containsNumberTokenI(entry.NZB.Title, logger.StringReplaceWith(altIdentifier, '-', ' ')) {
			return true
		}
	}

	return false
}

// containsNumberTokenI reports whether title contains token (case-insensitive)
// with no digit right before or after it, so "1x05" does not match "11x05"
// or "1x050".
func containsNumberTokenI(title, token string) bool {
	if token == "" {
		return false
	}

	lower, tok := strings.ToLower(title), strings.ToLower(token)

	for from := 0; ; {
		i := strings.Index(lower[from:], tok)
		if i < 0 {
			return false
		}

		start, end := from+i, from+i+len(tok)
		if (start == 0 || !isASCIIDigit(lower[start-1])) &&
			(end == len(lower) || !isASCIIDigit(lower[end])) {
			return true
		}

		from = start + 1
	}
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

// titleToWordSet converts a title string into a sorted slice of lowercase words.
// A sorted []string is cheaper than map[string]struct{} for the small word counts
// typical in titles: one slice allocation vs. map header + bucket allocations.
func titleToWordSet(title string) []string {
	words := strings.Fields(strings.ToLower(title))
	slices.Sort(words)

	return words
}

// isWordSetRedundant checks if the given word set is a subset or superset
// of any already-searched word set. If so, the search would be redundant.
func isWordSetRedundant(words []string, searchedSets [][]string) bool {
	for searchedSetIndex := range searchedSets {
		if isSubsetOrSuperset(words, searchedSets[searchedSetIndex]) {
			return true
		}
	}

	return false
}

// isSubsetOrSuperset returns true if a is a subset of b, or b is a subset of a.
// Both slices must be sorted. Uses a merge-scan so no extra allocations are needed.
func isSubsetOrSuperset(a, b []string) bool {
	return sortedIsSubset(a, b) || sortedIsSubset(b, a)
}

// sortedIsSubset returns true if every element of sub appears in super.
// Both must be sorted ascending.
func sortedIsSubset(sub, super []string) bool {
	j := 0
	for subIndex := range sub {
		for j < len(super) && super[j] < sub[subIndex] {
			j++
		}

		if j >= len(super) || super[j] != sub[subIndex] {
			return false
		}
	}

	return true
}
