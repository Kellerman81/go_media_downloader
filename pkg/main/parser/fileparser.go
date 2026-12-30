package parser

import (
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/movies" // Register movie handler
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/series" // Register series handler
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
)

type regexpattern struct {
	name string
	// REs need to have 2 sub expressions (groups), the first one is "raw", and
	// the second one for the "clean" value.
	// E.g. Epiode matching on "S01E18" will result in: raw = "E18", clean = "18".
	re       string
	getgroup int
	// Use the last matching pattern. E.g. Year.
	last bool
}

type Prioarr struct {
	QualityGroup  string
	Priority      int
	ResolutionID  uint
	QualityID     uint
	CodecID       uint
	AudioID       uint
	AudioFormatID uint
}

// priokey identifies one quality-priority combination, used only by the
// test-override path. group is the lowercased quality profile name.
type priokey struct {
	group                      string
	reso, qual, codec, aud, af uint
}

// resoQualEntry holds the (possibly reordered) resolution+quality priority and
// the wanted flag for one (resolution, quality) pair within a profile.
type resoQualEntry struct {
	prio   int
	wanted bool
}

// dimVal is an (ID, priority) pair for a single-dimension component (codec,
// audio, audio-format), kept in generation order so the full table can be
// materialized on demand for the admin API.
type dimVal struct {
	id   uint
	prio int
}

// profilePrio holds the compact priority tables for one quality profile. The
// final priority of any combination is additive — resoQual + codec + audio +
// audioFormat — so storing the per-dimension priorities (a few hundred entries)
// replaces the full Cartesian product (millions of entries, ~1 GB).
type profilePrio struct {
	name string // original-case quality group name (for materialized Prioarr)

	resoQual map[[2]uint]resoQualEntry // (resolutionID, qualityID) -> prio + wanted
	codec    map[uint]int
	audio    map[uint]int
	audioFmt map[uint]int

	// Generation order, retained only to materialize the full table on demand.
	resoQualOrder [][2]uint
	codecOrder    []dimVal
	audioOrder    []dimVal
	afOrder       []dimVal
}

// overrideTables holds explicit priority slices installed by setPrioritiesForTest.
type overrideTables struct {
	all, wanted       []Prioarr
	allIdx, wantedIdx map[priokey]int
}

// prioritySnapshot is an immutable view of the generated priority tables.
// Readers load it via one atomic pointer read; GenerateAllQualityPriorities
// builds a fresh snapshot and swaps it in, so hot-path lookups need no locks
// and stay consistent even when a config reload regenerates the tables.
//
// Production lookups compute priorities from the compact per-profile tables.
// The full []Prioarr list is materialized on demand (rare admin/debug API),
// never kept resident. Tests install explicit slices via the override field.
type prioritySnapshot struct {
	byName   map[string]*profilePrio // lowercased group name -> tables
	profiles []*profilePrio          // generation order, for materialization
	override *overrideTables         // non-nil only in tests
}

var (
	prioSnapshot atomic.Pointer[prioritySnapshot]

	// mediainfopath is lazily resolved on first use and read concurrently
	// from per-file worker-pool goroutines (WorkerPoolParse) - mediainfoOnce
	// makes that resolution safe; the plain check-then-write on the bare
	// string used to be an unsynchronized race.
	mediainfopath string
	mediainfoOnce sync.Once

	// Thread safety: Protect mutable global state.
	prioritiesMu   sync.Mutex   // Serializes priority table generation
	scanpatternsMu sync.RWMutex // Protects scanpatterns slice

	scanpatterns       []regexpattern
	globalscanpatterns = [8]regexpattern{
		{name: "season", last: false, re: `(?i)(s?(\d{1,4}))(?: )?[ex]`, getgroup: 2},
		{
			name:     "episode",
			last:     false,
			re:       `(?i)((?:\d{1,4})(?: )?[ex](?: )?(\d{1,3})(?:\b|_|e|$))`,
			getgroup: 2,
		},
		{
			name:     "identifier",
			last:     false,
			re:       `(?i)((s?\d{1,4}(?:(?:(?: )?-?(?: )?[ex-]\d{1,3})+)|\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2}))(?:\b|_)`,
			getgroup: 2,
		},
		{
			name:     logger.StrDate,
			last:     false,
			re:       `(?i)(?:\b|_)((\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2}))(?:\b|_)`,
			getgroup: 2,
		},
		{name: "year", last: true, re: `(?:\b|_)(((?:19\d|20\d)\d))(?:\b|_)`, getgroup: 2},
		{
			name:     "audio",
			last:     false,
			re:       `(?i)(?:\b|_)((dd[0-9\\.]+|dd[p+][0-9\\.]+|dts\W?hd(?:\W?ma)?))(?:\b|_)`,
			getgroup: 2,
		},
		{name: "imdb", last: false, re: `(?i)(?:\b|_)((tt[0-9]{4,9}))(?:\b|_)`, getgroup: 2},
		{name: "tvdb", last: false, re: `(?i)(?:\b|_)((tvdb[0-9]{2,9}))(?:\b|_)`, getgroup: 2},
	}
)

// GlobalScanPattern is one of the parser's fixed scan patterns.
type GlobalScanPattern struct {
	Name, Regex string
	Last        bool // the last match counts instead of the first
	Group       int  // capture group that holds the value
}

// GlobalScanPatterns returns the parser's fixed scan patterns (season,
// episode, identifier, date, year, audio, imdb, tvdb), for the regex tester.
func GlobalScanPatterns() []GlobalScanPattern {
	out := make([]GlobalScanPattern, 0, len(globalscanpatterns))
	for globalscanpatternIndex := range globalscanpatterns {
		p := &globalscanpatterns[globalscanpatternIndex]

		out = append(
			out,
			GlobalScanPattern{Name: p.name, Regex: p.re, Last: p.last, Group: p.getgroup},
		)
	}

	return out
}

// getImdbFilename returns the path to the init_imdb executable
// based on the current OS. For Windows it returns init_imdb.exe,
// for other OSes it returns ./init_imdb.
func getImdbFilename() string {
	if runtime.GOOS == "windows" {
		return "init_imdb.exe"
	}

	return "./init_imdb"
}

// emptyPrioritySnapshot is returned before the first generation so readers
// never see a nil snapshot.
var emptyPrioritySnapshot = &prioritySnapshot{}

// loadPrioSnapshot returns the current immutable priority snapshot.
func loadPrioSnapshot() *prioritySnapshot {
	if s := prioSnapshot.Load(); s != nil {
		return s
	}

	return emptyPrioritySnapshot
}

// makePriokey builds the lookup key for one combination within a quality group.
func makePriokey(group string, reso, qual, codec, aud, af uint) priokey {
	return priokey{
		group: strings.ToLower(group),
		reso:  reso,
		qual:  qual,
		codec: codec,
		aud:   aud,
		af:    af,
	}
}

// setPrioritiesForTest installs the given tables as the active snapshot via the
// override path. Only used by tests.
func setPrioritiesForTest(all, wanted []Prioarr) {
	ov := &overrideTables{
		all:       all,
		wanted:    wanted,
		allIdx:    make(map[priokey]int, len(all)),
		wantedIdx: make(map[priokey]int, len(wanted)),
	}
	for allIndex := range all {
		ov.allIdx[makePriokey(all[allIndex].QualityGroup, all[allIndex].ResolutionID, all[allIndex].QualityID, all[allIndex].CodecID, all[allIndex].AudioID, all[allIndex].AudioFormatID)] = allIndex
	}

	for wantedIndex := range wanted {
		ov.wantedIdx[makePriokey(wanted[wantedIndex].QualityGroup, wanted[wantedIndex].ResolutionID, wanted[wantedIndex].QualityID, wanted[wantedIndex].CodecID, wanted[wantedIndex].AudioID, wanted[wantedIndex].AudioFormatID)] = wantedIndex
	}

	prioSnapshot.Store(&prioritySnapshot{override: ov})
}

// lookupPriority returns the additive priority for one combination within a
// quality group. inAll is true when the combination exists at all; inWanted is
// true when it also passes the wanted filter. It mirrors the previous
// map-of-Cartesian-product behaviour without materializing it.
func (s *prioritySnapshot) lookupPriority(
	group string,
	reso, qual, codec, aud, af uint,
) (prio int, inAll, inWanted bool) {
	if s.override != nil {
		k := makePriokey(group, reso, qual, codec, aud, af)
		if idx, ok := s.override.wantedIdx[k]; ok {
			return s.override.wanted[idx].Priority, true, true
		}

		if idx, ok := s.override.allIdx[k]; ok {
			return s.override.all[idx].Priority, true, false
		}

		return 0, false, false
	}

	p := s.byName[strings.ToLower(group)]
	if p == nil {
		return 0, false, false
	}

	rq, ok := p.resoQual[[2]uint{reso, qual}]
	if !ok {
		return 0, false, false
	}

	cp, ok := p.codec[codec]
	if !ok {
		return 0, false, false
	}

	ap, ok := p.audio[aud]
	if !ok {
		return 0, false, false
	}

	fp, ok := p.audioFmt[af]
	if !ok {
		return 0, false, false
	}

	return rq.prio + cp + ap + fp, true, rq.wanted
}

// materialize builds the full []Prioarr list on demand. wantedOnly restricts it
// to combinations that pass the wanted filter. Used only by the rare admin/debug
// API endpoints, so the large slice is allocated transiently, never kept resident.
func (s *prioritySnapshot) materialize(wantedOnly bool) []Prioarr {
	if s.override != nil {
		if wantedOnly {
			return slices.Clone(s.override.wanted)
		}

		return slices.Clone(s.override.all)
	}

	var out []Prioarr

	items := s.profiles
	for itemIndex := range items {
		p := items[itemIndex]
		for rqKeyIndex := range p.resoQualOrder {
			rqKey := &p.resoQualOrder[rqKeyIndex]

			rq := p.resoQual[*rqKey]
			if wantedOnly && !rq.wanted {
				continue
			}

			values := p.codecOrder
			for valueIndex := range values {
				c := values[valueIndex]
				entries := p.audioOrder

				for entryIndex := range entries {
					a := entries[entryIndex]
					items2 := p.afOrder

					for itemIndex2 := range items2 {
						f := items2[itemIndex2]

						out = append(out, Prioarr{
							QualityGroup:  p.name,
							ResolutionID:  rqKey[0],
							QualityID:     rqKey[1],
							CodecID:       c.id,
							AudioID:       a.id,
							AudioFormatID: f.id,
							Priority:      rq.prio + c.prio + a.prio + f.prio,
						})
					}
				}
			}
		}
	}

	return out
}

// Getallprios returns all wanted quality priorities. The list is built on
// demand; prefer FindPriorityValue for single lookups. Thread-safe.
func Getallprios() []Prioarr {
	return loadPrioSnapshot().materialize(true)
}

// Getcompleteallprios returns all quality priorities (built on demand).
// Thread-safe. Useful for testing and the admin API.
func Getcompleteallprios() []Prioarr {
	return loadPrioSnapshot().materialize(false)
}

// LoadDBPatterns loads patterns from database if not already loaded.
// Thread-safe for concurrent calls using a write lock.
func LoadDBPatterns() {
	// Fast path: check if already loaded with read lock
	scanpatternsMu.RLock()

	if len(scanpatterns) >= 1 {
		scanpatternsMu.RUnlock()

		return
	}

	scanpatternsMu.RUnlock()

	// Slow path: load patterns with write lock
	scanpatternsMu.Lock()
	defer scanpatternsMu.Unlock()

	// Double-check after acquiring write lock (another goroutine may have loaded)
	if len(scanpatterns) >= 1 {
		return
	}

	capacity := len(globalscanpatterns)
	vals := database.DBConnect.GetaudiosIn

	for valIndex := range vals {
		val := vals[valIndex]
		if val.UseRegex {
			capacity++
		}
	}

	values := database.DBConnect.GetcodecsIn
	for valueIndex := range values {
		val := values[valueIndex]
		if val.UseRegex {
			capacity++
		}
	}

	entries := database.DBConnect.GetqualitiesIn
	for entryIndex := range entries {
		val := entries[entryIndex]
		if val.UseRegex {
			capacity++
		}
	}

	vals2 := database.DBConnect.GetresolutionsIn
	for vals2Index := range vals2 {
		val := vals2[vals2Index]
		if val.UseRegex {
			capacity++
		}
	}

	scanpatterns = make([]regexpattern, 0, capacity)
	scanpatterns = append(scanpatterns, globalscanpatterns[:]...)

	patterns := globalscanpatterns
	for patternIndex := range patterns {
		pattern := patterns[patternIndex]
		database.SetStaticRegexp(pattern.re)
	}

	addPatterns := func(items []database.Qualities, patternName string) {
		for itemIndex := range items {
			val := items[itemIndex]
			if val.UseRegex {
				scanpatterns = append(scanpatterns, regexpattern{
					name:     patternName,
					last:     false,
					re:       val.Regex,
					getgroup: val.Regexgroup,
				})
				database.SetStaticRegexp(val.Regex)
			}
		}
	}
	addPatterns(database.DBConnect.GetaudiosIn, "audio")
	addPatterns(database.DBConnect.GetresolutionsIn, "resolution")
	addPatterns(database.DBConnect.GetqualitiesIn, "quality")
	addPatterns(database.DBConnect.GetcodecsIn, "codec")
}

// ReloadQualities makes a change of the qualities table take effect: the
// in-memory quality lists, the priority table, the cutoff priorities and
// the regex patterns of both parsers are built again.
func ReloadQualities() {
	database.SetVars()
	GenerateAllQualityPriorities()

	config.RangeSettingsMedia(func(_ string, media *config.MediaTypeConfig) error {
		for _, lst := range media.ListsMap {
			if lst.CfgQuality != nil {
				lst.CfgQuality.CutoffPriority = 0
			}
		}

		return nil
	})
	GenerateCutoffPriorities()

	scanpatternsMu.Lock()

	scanpatterns = nil
	scanpatternsMu.Unlock()
	LoadDBPatterns()
	parser_v2.ReloadDBPatterns()
}

// GenerateCutoffPriorities iterates through the media type and list
// configurations, and sets the CutoffPriority field for any list that
// does not already have it set. It calls NewCutoffPrio to calculate
// the priority value based on the cutoff quality and resolution.
func GenerateCutoffPriorities() {
	config.RangeSettingsMedia(func(_ string, media *config.MediaTypeConfig) error {
		for _, lst := range media.ListsMap {
			// A template_quality that names no quality leaves CfgQuality nil.
			if lst.CfgQuality == nil || lst.CfgQuality.CutoffPriority != 0 {
				continue
			}

			m := database.ParseInfo{
				Quality:    lst.CfgQuality.CutoffQuality,
				Resolution: lst.CfgQuality.CutoffResolution,
			}
			// Audio priorities are looked up by AudioFormat only; without this
			// the cutoff silently became the media's default_quality format.
			if media.IsType == config.MediaTypeMusic || media.IsType == config.MediaTypeAudiobook {
				m.AudioFormat = lst.CfgQuality.CutoffQuality
			}

			GetPriorityMapQual(&m, media, lst.CfgQuality, true, false) // newCutoffPrio(media, idxi)

			lst.CfgQuality.CutoffPriority = ComparablePriority(&m, media)
		}

		return nil
	})
}

// SplitByFull splits a string into two parts by the first
// occurrence of the split rune. It returns the part before the split.
// If the split rune is not found, it returns the original string.
func splitByFull(str string, splitby rune) string {
	if idx := strings.IndexRune(str, splitby); idx != -1 {
		return str[:idx]
	}

	return str
}

// GetDBIDs retrieves the database IDs needed to locate a movie or TV episode in the database.
// It takes a FileParser struct pointer as input. This contains metadata about the media file.
// It first checks if it is a movie or TV show based on the config.
// For movies:
// It tries to lookup the movie by IMDb ID, trying prefixes if not found
// If still not found, it searches by title
// It gets the movie ID and list ID
// Returns error if not found
// For TV shows:
// Lookup by TVDB ID
// If not found, search by title and year
// Get the episode ID using other metadata
// Get the series ID and list ID
// Returns error if IDs not found
// The goal is to map the metadata from the file to the database IDs needed to locate that movie or episode. This allows further processing on the database data.
// It returns errors if it can't find the expected IDs.
func GetDBIDs(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	allowsearchtitle bool,
	addFound bool,
) error {
	if m == nil {
		return logger.ErrNotFound
	}

	m.ListID = -1

	return mediatype.Get(cfgp.IsType).GetDBIDsFull(m, cfgp, allowsearchtitle, addFound)
}

// ParseVideoFile parses metadata for a video file using ffprobe or MediaInfo.
// It first tries ffprobe, then falls back to MediaInfo if enabled.
// It takes a FileParser, path to the video file, and quality settings.
// It populates the FileParser with metadata parsed from the file.
// Returns an error if both parsing methods fail.
func ParseVideoFile(
	ctx context.Context,
	m *database.ParseInfo,
	quality *config.QualityConfig,
) error {
	if m.File == "" {
		return logger.ErrNotFound
	}

	// For supported containers (MP4/MOV, Matroska/WebM, AVI), parse the header
	// natively first to avoid an ffprobe subprocess per file. It only "wins" when
	// it confidently extracts the video codec and resolution; otherwise (and for
	// other containers like MPEG-PS) fall back to ffprobe/mediainfo below.
	if nativeProbeSupportsExt(m.File) {
		if result, nerr := nativeProbe(m.File); nerr == nil && result != nil {
			if parseffprobe(m, quality, result) == nil {
				return nil
			}
		}
	}

	err := parsemedia(ctx, !config.GetSettingsGeneral().UseMediainfo, m, quality)
	if err == nil {
		return nil
	}

	if !config.GetSettingsGeneral().UseMediaFallback {
		return err
	}

	return parsemedia(ctx, config.GetSettingsGeneral().UseMediainfo, m, quality)
}

// parsemedia reads the metadata of a video file with ffprobe (ffprobe true)
// or MediaInfo, only the one tool: whether the other one is tried after a
// failure is use_media_fallback's decision, made by ParseVideoFile.
func parsemedia(
	ctx context.Context,
	ffprobe bool,
	m *database.ParseInfo,
	quality *config.QualityConfig,
) error {
	if m.File == "" {
		return logger.ErrNotFound
	}

	if ffprobe {
		return ExecCmdJSON[ffProbeJSON](ctx, m.File, "ffprobe", m, quality)
	}

	return ExecCmdJSON[mediaInfoJSON](ctx, m.File, "mediainfo", m, quality)
}

// parseffprobe parses metadata from the ffprobe JSON output and updates the provided
// ParseInfo with the extracted data. It handles audio and video tracks, extracting
// codec, resolution, and other relevant information. It also determines the priority
// of the media based on the provided QualityConfig.
func parseffprobe(m *database.ParseInfo, quality *config.QualityConfig, result *ffProbeJSON) error {
	if len(result.Streams) == 0 {
		return logger.ErrTracksEmpty
	}

	if result.Error.Code != 0 {
		return errors.New(
			logger.JoinStrings(
				"ffprobe error code ",
				strconv.Itoa(result.Error.Code),
				" ",
				result.Error.String,
			),
		)
	}

	if duration, err := strconv.ParseFloat(result.Format.Duration, 64); err == nil {
		m.Runtime = int(math.Round(duration))
	}

	if bitrate, err := strconv.ParseFloat(result.Format.BitRate, 64); err == nil {
		m.Bitrate = int(math.Round(bitrate / 1000))
	}

	var (
		redetermineprio bool
		audio           *ffProbeStream
	)

	m.Languages = m.Languages[:0]
	for streamIndex := range result.Streams {
		stream := &result.Streams[streamIndex]
		if isAudioStream(stream) {
			if lang := stream.language(); lang != "" && !strings.EqualFold(lang, "und") {
				m.Languages = append(m.Languages, lang)
			}

			if stream.CodecName != "" && (audio == nil ||
				(audio.Disposition.Default == 0 && stream.Disposition.Default != 0)) {
				audio = stream
			}
		} else if isVideoStream(stream) && stream.Disposition.AttachedPic == 0 {
			if updateVideo(m, stream) {
				redetermineprio = true
			}
		}
	}

	if audio != nil && updateAudio(m, audio) {
		redetermineprio = true
	}

	if redetermineprio {
		updatePriority(m, quality)
	}

	return nil
}

// isAudioStream checks if the given stream is an audio stream by comparing its codec type.
// It returns true if the stream's codec type is "audio" (case-insensitive), false otherwise.
func isAudioStream(stream *ffProbeStream) bool {
	return strings.EqualFold(stream.CodecType, "audio")
}

// isVideoStream checks if the given stream is a video stream by comparing its codec type.
// It returns true if the stream's codec type is "video" (case-insensitive), false otherwise.
func isVideoStream(stream *ffProbeStream) bool {
	return strings.EqualFold(stream.CodecType, "video")
}

// normalizeDimensions ensures height is always smaller than width by swapping if necessary.
// This normalizes dimensions for consistent processing.
func normalizeDimensions(m *database.ParseInfo) {
	if m.Height > m.Width {
		m.Height, m.Width = m.Width, m.Height
	}
}

// updateAudio updates the audio metadata in the ParseInfo struct based on the provided stream information.
// It updates the audio codec and sets the corresponding audio ID using the Gettypeids method.
// Returns true if the audio codec has changed, false otherwise.
func updateAudio(m *database.ParseInfo, stream *ffProbeStream) bool {
	if m.Audio != stream.CodecName {
		m.Audio = stream.CodecName
		m.AudioID = m.Gettypeids(m.Audio, database.DBConnect.GetaudiosIn)
		return true
	}

	return false
}

// updateVideo updates the video metadata in the ParseInfo struct based on the provided stream information.
// It updates the video resolution, codec, and dimensions. If the codec or resolution changes,
// it updates the corresponding IDs using the Gettypeids method. Returns true if either the
// codec or resolution has changed, false otherwise.
func updateVideo(m *database.ParseInfo, stream *ffProbeStream) bool {
	m.Height = stream.Height
	m.Width = stream.Width

	var codecChanged bool

	// Handle special case for MPEG4/XVID
	if strings.EqualFold(stream.CodecName, "mpeg4") &&
		strings.EqualFold(stream.CodecTagString, "xvid") {
		if m.Codec == "" ||
			(stream.CodecTagString != "" && !strings.EqualFold(stream.CodecTagString, m.Codec)) {
			m.Codec = stream.CodecTagString
			codecChanged = true
		}
	} else if m.Codec == "" || (stream.CodecName != "" && !strings.EqualFold(stream.CodecName, m.Codec)) {
		m.Codec = stream.CodecName
		codecChanged = true
	}

	if codecChanged {
		m.CodecID = m.Gettypeids(m.Codec, database.DBConnect.GetcodecsIn)
	}

	// Normalize dimensions
	normalizeDimensions(m)

	var resolutionChanged bool

	if getreso := m.Parseresolution(); getreso != "" &&
		(m.Resolution == "" || !strings.EqualFold(getreso, m.Resolution)) {
		m.Resolution = getreso
		m.ResolutionID = m.Gettypeids(m.Resolution, database.DBConnect.GetresolutionsIn)
		resolutionChanged = true
	}

	return codecChanged || resolutionChanged
}

// updatePriority recomputes the priority after the probe changed the
// resolution, codec or audio, on the same basis as GetPriorityMapQual with
// useall (what the file's priority and the cutoff are computed with): codec
// and audio only where use_for_priority_codec/audio is set, plus the
// proper/extended/repack bonus. If no matching priority is found, the
// priority remains unchanged.
func updatePriority(m *database.ParseInfo, quality *config.QualityConfig) {
	var codec, aud uint

	if quality.UseForPriorityCodec {
		codec = m.CodecID
	}

	if quality.UseForPriorityAudio {
		aud = m.AudioID
	}

	if prio, found := findPriorityValue(
		m.ResolutionID, m.QualityID, codec, aud, 0, quality, true,
	); found {
		m.Priority = prio
		applyPriorityModifiers(m)
	}
}

// parsemediainfo parses media information from a mediaInfoJSON object and updates the
// provided ParseInfo with the extracted data. It handles audio and video tracks,
// extracting codec, resolution, and other relevant information. It also determines
// the priority of the media based on the provided QualityConfig.
func parsemediainfo(
	m *database.ParseInfo,
	quality *config.QualityConfig,
	info *mediaInfoJSON,
) error {
	if len(info.Media.Track) == 0 {
		return logger.ErrTracksEmpty
	}

	var (
		redetermineprio bool
		audio           *mediaInfoTrack
	)

	m.Languages = m.Languages[:0]

	for trackIndex := range info.Media.Track {
		track := &info.Media.Track[trackIndex]
		switch track.Type {
		case "General":
			if bitrate, err := strconv.ParseFloat(track.OverallBitRate, 64); err == nil {
				m.Bitrate = int(math.Round(bitrate / 1000))
			}

		case "Audio":
			if track.Language != "" && !strings.EqualFold(track.Language, "und") {
				m.Languages = append(m.Languages, track.Language)
			}

			if track.Format != "" && (audio == nil ||
				(!strings.EqualFold(audio.Default, "Yes") && strings.EqualFold(track.Default, "Yes"))) {
				audio = track
			}

		case "Video":
			if updateVideoFromMediaInfo(m, track) {
				redetermineprio = true
			}
		}
	}

	if audio != nil && updateAudioFromMediaInfo(m, audio) {
		redetermineprio = true
	}

	if redetermineprio {
		updatePriority(m, quality)
	}

	return nil
}

// updateAudioFromMediaInfo updates the ParseInfo with audio track details from MediaInfo.
// It handles audio codec and sets the corresponding audio ID.
// Returns true if the audio codec changes, false otherwise.
func updateAudioFromMediaInfo(m *database.ParseInfo, track *mediaInfoTrack) bool {
	// Compare against Format - that's also what gets assigned (comparing
	// CodecID against m.Audio mixed two different identifier spaces).
	if m.Audio == "" || (track.Format != "" && !strings.EqualFold(track.Format, m.Audio)) {
		m.Audio = track.Format
		m.AudioID = m.Gettypeids(m.Audio, database.DBConnect.GetaudiosIn)
		return true
	}

	return false
}

// updateVideoFromMediaInfo updates the ParseInfo with video track details from MediaInfo.
// It handles codec, resolution, height, width, and runtime information.
// Returns true if codec or resolution changes, false otherwise.
func updateVideoFromMediaInfo(m *database.ParseInfo, track *mediaInfoTrack) bool {
	var codecChanged bool

	// Handle special case for MPEG4/XVID
	if strings.EqualFold(track.Format, "mpeg4") &&
		strings.EqualFold(track.CodecID, "xvid") {
		if m.Codec == "" || (track.CodecID != "" && !strings.EqualFold(track.CodecID, m.Codec)) {
			m.Codec = track.CodecID
			codecChanged = true
		}
	} else if m.Codec == "" || (track.Format != "" && !strings.EqualFold(track.Format, m.Codec)) {
		m.Codec = track.Format
		codecChanged = true
	}

	if codecChanged {
		m.CodecID = m.Gettypeids(m.Codec, database.DBConnect.GetcodecsIn)
	}

	m.Height = logger.StringToInt(track.Height)
	m.Width = logger.StringToInt(track.Width)
	m.Runtime = logger.StringToInt(splitByFull(track.Duration, '.'))

	// Normalize dimensions
	normalizeDimensions(m)

	var resolutionChanged bool

	if getreso := m.Parseresolution(); getreso != "" &&
		(m.Resolution == "" || !strings.EqualFold(getreso, m.Resolution)) {
		m.Resolution = getreso
		m.ResolutionID = m.Gettypeids(m.Resolution, database.DBConnect.GetresolutionsIn)
		resolutionChanged = true
	}

	return codecChanged || resolutionChanged
}

// GetPriorityMapQual calculates priority for a ParseInfo based on its resolution,
// quality, codec, and audio IDs. It looks up missing IDs, applies defaults if configured,
// and maps IDs to names. It then calls getIDPriority to calculate the priority value.
// For music and audiobook media types, it uses audio-specific priority calculation.
func GetPriorityMapQual(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	quality *config.QualityConfig,
	useall, checkwanted bool,
) {
	// Check if this is an audio media type (music or audiobook)
	if cfgp != nil &&
		(cfgp.IsType == config.MediaTypeMusic || cfgp.IsType == config.MediaTypeAudiobook) {
		GetPriorityMapQualAudio(m, cfgp, quality, useall)

		return
	}

	// Check if this is a book type (ebooks)
	if cfgp != nil && cfgp.IsType == config.MediaTypeBook {
		GetPriorityMapQualBook(m, cfgp, quality, useall)

		return
	}

	// Comics: by their format, like books.
	if cfgp != nil && cfgp.IsType == config.MediaTypeComic {
		m.Priority = ComicFormatPriority(m.Quality)
		if quality.UseForPriorityOther || useall {
			applyPriorityModifiers(m)
		}

		return
	}

	if m.ResolutionID == 0 {
		m.ResolutionID = m.Gettypeids(m.Resolution, database.DBConnect.GetresolutionsIn)
	}

	if m.QualityID == 0 {
		m.QualityID = m.Gettypeids(m.Quality, database.DBConnect.GetqualitiesIn)
	}

	if m.CodecID == 0 {
		m.CodecID = m.Gettypeids(m.Codec, database.DBConnect.GetcodecsIn)
	}

	if m.AudioID == 0 {
		m.AudioID = m.Gettypeids(m.Audio, database.DBConnect.GetaudiosIn)
	}

	if m.ResolutionID == 0 && cfgp != nil {
		idx := database.Getqualityidxbyname(database.DBConnect.GetresolutionsIn, cfgp, true)
		if idx != -1 {
			m.ResolutionID = database.DBConnect.GetresolutionsIn[idx].ID
		}
	}

	if m.QualityID == 0 && cfgp != nil {
		idx := database.Getqualityidxbyname(database.DBConnect.GetqualitiesIn, cfgp, false)
		if idx != -1 {
			m.QualityID = database.DBConnect.GetqualitiesIn[idx].ID
		}
	}

	updateNamesFromIDs(m)

	var reso, qual, aud, codec uint

	if quality.UseForPriorityResolution || useall {
		reso = m.ResolutionID
	}

	if quality.UseForPriorityQuality || useall {
		qual = m.QualityID
	}

	// Codec and audio contribute to priority only in the useall path (structure/
	// cutoff table building). In the search/upgrade path (useall=false) for
	// movies/series, only resolution+quality are compared so a different audio
	// track or codec does not look like an upgrade and trigger a re-download.
	if useall {
		if quality.UseForPriorityAudio {
			aud = m.AudioID
		}

		if quality.UseForPriorityCodec {
			codec = m.CodecID
		}
	}

	prio, found := findPriorityValue(reso, qual, codec, aud, 0, quality, checkwanted)
	if !found {
		m.TempTitle = BuildPrioStr(reso, qual, codec, aud, 0)
		logger.Logtype("debug", 2).
			Str("in", quality.Name).
			Str("searched for", m.TempTitle).
			Msg("prio not found")

		m.Priority = 0

		return
	}

	m.Priority = prio

	if quality.UseForPriorityOther || useall {
		applyPriorityModifiers(m)
	}
}

// LosslessPriorityBonus is what prefer_lossless adds to a lossless release
// or file.
const LosslessPriorityBonus = 50

// losslessBonus is the prefer_lossless bonus of a release.
func losslessBonus(m *database.ParseInfo, quality *config.QualityConfig) int {
	if quality.PreferLossless && m.IsLossless() {
		return LosslessPriorityBonus
	}

	return 0
}

// calculateAudioBitratePriority returns priority bonus based on audio bitrate.
// Higher bitrates get higher priority, especially for lossy formats.
func calculateAudioBitratePriority(bitrate int, format string) int {
	// For lossless formats, bitrate isn't as meaningful (it varies with content)
	if parser_v2.IsLosslessFormat(format) {
		if bitrate >= 1000 {
			return 5 // Hi-res lossless
		}

		return 0
	}

	// For lossy formats, bitrate directly correlates with quality
	switch {
	case bitrate >= 320:
		return 30 // 320 kbps - highest quality lossy
	case bitrate >= 256:
		return 25 // 256 kbps - very good quality
	case bitrate >= 192:
		return 20 // 192 kbps - good quality
	case bitrate >= 160:
		return 15 // 160 kbps - acceptable quality
	case bitrate >= 128:
		return 10 // 128 kbps - standard quality
	case bitrate >= 96:
		return 5 // 96 kbps - low quality
	case bitrate > 0:
		return 0 // Very low quality
	}

	return 0 // Unknown bitrate
}

// GetPriorityMapQualBook calculates priority for book/ebook releases based on
// book-specific attributes: format (EPUB, PDF, MOBI, etc.) and source quality.
// This provides appropriate priority ranking for ebook content where video attributes don't apply.
func GetPriorityMapQualBook(
	m *database.ParseInfo,
	_ *config.MediaTypeConfig,
	quality *config.QualityConfig,
	useall bool,
) {
	m.Priority = BookFormatPriority(m.Quality)

	// Source quality bonus (retail > scan)
	if m.Retail {
		m.Priority += 20
	}

	// Apply standard modifiers (proper, repack)
	if quality.UseForPriorityOther || useall {
		applyPriorityModifiers(m)
	}
}

// BookFormatPriority is the format-only book score: the release score without
// the retail/proper/repack bonuses. book_files stores none of those, so this
// is the only part of a release score that an existing file can match.
func BookFormatPriority(format string) int {
	return 100 + calculateBookFormatPriority(format)
}

// ComparablePriority returns the part of m's priority that can be compared
// against existing-file priorities and the cutoff. For books that excludes the
// retail/proper/repack bonuses (existing book files can't carry them, so
// counting them would make every retail/proper release an endless "upgrade");
// for every other media type it is m.Priority.
func ComparablePriority(m *database.ParseInfo, cfgp *config.MediaTypeConfig) int {
	if cfgp != nil && cfgp.IsType == config.MediaTypeBook {
		return BookFormatPriority(m.Quality)
	}

	if cfgp != nil && cfgp.IsType == config.MediaTypeComic {
		return ComicFormatPriority(m.Quality)
	}

	return m.Priority
}

// ComicFormatPriority is the score of a comic's format: CBZ (zip, read
// fastest) before CBR, CB7, PDF and EPUB.
func ComicFormatPriority(format string) int {
	switch {
	case logger.ContainsI(format, "cbz"):
		return 150
	case logger.ContainsI(format, "cbr"):
		return 145
	case logger.ContainsI(format, "cb7"):
		return 140
	case logger.ContainsI(format, "pdf"):
		return 130
	case logger.ContainsI(format, "epub"):
		return 125
	}

	return 100
}

// calculateBookFormatPriority returns priority bonus based on ebook format.
// EPUB and AZW3 are generally preferred for reflow capability.
func calculateBookFormatPriority(format string) int {
	switch {
	case logger.ContainsI(format, "epub"):
		return 50 // EPUB - most versatile, best reflow
	case logger.ContainsI(format, "azw3"), logger.ContainsI(format, "azw"):
		return 45 // AZW3/AZW - Kindle format, good quality
	case logger.ContainsI(format, "fb2"):
		return 42 // FB2 - reflowable XML, below the Kindle formats
	case logger.ContainsI(format, "mobi"):
		return 40 // MOBI - older Kindle format
	case logger.ContainsI(format, "pdf"):
		return 30 // PDF - fixed layout, less flexible
	case logger.ContainsI(format, "cbz"), logger.ContainsI(format, "cbr"):
		return 35 // Comic formats
	case logger.ContainsI(format, "djvu"):
		return 25 // DjVu - good for scans but less compatible
	case logger.ContainsI(format, "txt"), logger.ContainsI(format, "rtf"):
		return 10 // Plain text/RTF - basic
	case logger.ContainsI(format, "doc"), logger.ContainsI(format, "docx"):
		return 15 // Word documents
	}

	return 0 // Unknown format
}

// updateNamesFromIDs populates the name fields of a ParseInfo struct based on its corresponding ID fields.
// It retrieves names for resolution, quality, audio, and codec by matching IDs with predefined database entries.
// If an ID is non-zero, it attempts to find and set the corresponding name from the respective database slice.
func updateNamesFromIDs(m *database.ParseInfo) {
	if m.ResolutionID != 0 {
		if idx := m.Getqualityidxbyid(database.DBConnect.GetresolutionsIn, 1); idx != -1 {
			m.Resolution = database.DBConnect.GetresolutionsIn[idx].Name
		}
	}

	if m.QualityID != 0 {
		if idx := m.Getqualityidxbyid(database.DBConnect.GetqualitiesIn, 2); idx != -1 {
			m.Quality = database.DBConnect.GetqualitiesIn[idx].Name
		}
	}

	if m.AudioID != 0 {
		if idx := m.Getqualityidxbyid(database.DBConnect.GetaudiosIn, 3); idx != -1 {
			m.Audio = database.DBConnect.GetaudiosIn[idx].Name
		}
	}

	if m.CodecID == 0 {
		return
	}

	if idx := m.Getqualityidxbyid(database.DBConnect.GetcodecsIn, 4); idx != -1 {
		m.Codec = database.DBConnect.GetcodecsIn[idx].Name
	}
}

// findPriorityValue returns the priority for the given combination, first
// checking the wanted table when checkwanted is true and falling back to the
// full table. Both lookups hit the same immutable snapshot, so the result is
// consistent even when the tables are regenerated concurrently (config reload).
func findPriorityValue(
	reso, qual, codec, aud, audioformat uint,
	quality *config.QualityConfig,
	checkwanted bool,
) (int, bool) {
	s := loadPrioSnapshot()

	prio, inAll, inWanted := s.lookupPriority(quality.Name, reso, qual, codec, aud, audioformat)
	if checkwanted && inWanted {
		return prio, true
	}

	if inAll {
		return prio, true
	}

	return 0, false
}

// FindPriorityValue returns the priority for the given combination, checking
// the wanted table first and falling back to the full table. Both lookups hit
// the same immutable snapshot, making this safe against concurrent table
// regeneration - prefer it over the Findpriorityidx*/Get*ArrPrio pairs.
func FindPriorityValue(
	reso, qual, codec, aud, audioformat uint,
	quality *config.QualityConfig,
) (int, bool) {
	return findPriorityValue(reso, qual, codec, aud, audioformat, quality, true)
}

// applyPriorityModifiers adjusts the priority of a parsed media file based on specific attributes.
// It increases the priority for proper releases, extended versions, and repacks.
// The priority is incremented by 5 for proper releases, 2 for extended versions, and 1 for repacks.
func applyPriorityModifiers(m *database.ParseInfo) {
	if m.Proper {
		m.Priority += 5
	}

	if m.Extended {
		m.Priority += 2
	}

	if m.Repack {
		m.Priority++
	}
}

// GenerateAllQualityPriorities generates all possible quality priority combinations
// by iterating through resolutions, qualities, codecs and audios. It builds up
// a target Prioarr struct containing the ID and name for each, and calculates
// the priority value based on the quality group's reorder rules. The results
// are published as one immutable snapshot, so concurrent readers are never
// affected by a regeneration (e.g. on config reload).
func GenerateAllQualityPriorities() {
	// Serialize concurrent generation; readers are lock-free via the snapshot.
	prioritiesMu.Lock()
	defer prioritiesMu.Unlock()

	regex0 := database.Qualities{Name: "", ID: 0, Priority: 0}
	// Clone before appending the zero sentinel - appending to the global
	// slices directly can write into their shared backing arrays.
	getresolutions := append(slices.Clone(database.DBConnect.GetresolutionsIn), regex0)
	getqualities := append(slices.Clone(database.DBConnect.GetqualitiesIn), regex0)
	getaudios := append(slices.Clone(database.DBConnect.GetaudiosIn), regex0)
	getcodecs := append(slices.Clone(database.DBConnect.GetcodecsIn), regex0)
	getaudioformats := append(slices.Clone(database.DBConnect.GetaudioformatsIn), regex0)

	snap := &prioritySnapshot{
		byName:   make(map[string]*profilePrio, config.GetSettingsQualityLen()),
		profiles: make([]*profilePrio, 0, config.GetSettingsQualityLen()),
	}

	config.RangeSettingsQuality(func(_ string, qual *config.QualityConfig) {
		p := &profilePrio{
			name:     qual.Name,
			resoQual: make(map[[2]uint]resoQualEntry, len(getresolutions)*len(getqualities)),
			codec:    make(map[uint]int, len(getcodecs)),
			audio:    make(map[uint]int, len(getaudios)),
			audioFmt: make(map[uint]int, len(getaudioformats)),
		}

		// Codec / audio / audio-format priorities depend only on the profile and
		// the component, so compute them once per dimension (not per combination).
		for getcodecIndex := range getcodecs {
			codec := getcodecs[getcodecIndex]
			prio := codec.Gettypeidprioritysingle("codec", qual)

			p.codec[codec.ID] = prio
			p.codecOrder = append(p.codecOrder, dimVal{id: codec.ID, prio: prio})
		}

		for getaudioIndex := range getaudios {
			audio := getaudios[getaudioIndex]
			prio := audio.Gettypeidprioritysingle("audio", qual)

			p.audio[audio.ID] = prio
			p.audioOrder = append(p.audioOrder, dimVal{id: audio.ID, prio: prio})
		}

		for getaudioformatIndex := range getaudioformats {
			af := getaudioformats[getaudioformatIndex]
			prio := af.Gettypeidprioritysingle("audio_format", qual)

			p.audioFmt[af.ID] = prio
			p.afOrder = append(p.afOrder, dimVal{id: af.ID, prio: prio})
		}

		// Resolution+quality priority (after combined reorder) and wanted-ness
		// depend on the (resolution, quality) pair.
		for getresolutionIndex := range getresolutions {
			reso := getresolutions[getresolutionIndex]
			prioresoorg := reso.Gettypeidprioritysingle("resolution", qual)

			for getqualityIndex := range getqualities {
				quality := getqualities[getqualityIndex]
				prioqualorg := quality.Gettypeidprioritysingle("quality", qual)

				prioreso, prioqual := handleCombinedReorder(
					qual,
					reso.Name,
					quality.Name,
					prioresoorg,
					prioqualorg,
				)

				pairWanted := isWantedCombination(qual, reso.Name, quality.Name)
				if !pairWanted && database.DBLogLevel == logger.StrDebug {
					logger.Logtype("debug", 3).
						Str("quality_group", qual.Name).
						Str("resolution", reso.Name).
						Str("quality", quality.Name).
						Msg("Combination excluded from wanted priorities")
				}

				key := [2]uint{reso.ID, quality.ID}

				p.resoQual[key] = resoQualEntry{prio: prioreso + prioqual, wanted: pairWanted}
				p.resoQualOrder = append(p.resoQualOrder, key)
			}
		}

		snap.profiles = append(snap.profiles, p)
		snap.byName[strings.ToLower(qual.Name)] = p
	})

	prioSnapshot.Store(snap)
}

// handleCombinedReorder processes quality reordering for combined resolution and quality configurations.
// It checks if a specific resolution and quality combination matches a reordering rule and returns
// adjusted priority values. If no matching rule is found, it returns the original priority values.
// The function supports case-insensitive matching and handles combined resolution-quality reordering.
func handleCombinedReorder(
	qual *config.QualityConfig,
	resolutionName, qualityName string,
	prioresoorg, prioqualorg int,
) (int, int) {
	for qualityReorderIndex := range qual.QualityReorder {
		reorder := &qual.QualityReorder[qualityReorderIndex]
		if reorder.ReorderType != "combined_res_qual" &&
			!strings.EqualFold(reorder.ReorderType, "combined_res_qual") {
			continue
		}

		if !strings.ContainsRune(reorder.Name, ',') {
			continue
		}

		commaIdx := strings.IndexRune(reorder.Name, ',')
		if commaIdx == -1 {
			continue
		}

		reorderRes := reorder.Name[:commaIdx]
		reorderQual := reorder.Name[commaIdx+1:]

		if strings.EqualFold(reorderRes, resolutionName) &&
			strings.EqualFold(reorderQual, qualityName) {
			return reorder.Newpriority, 0
		}
	}

	return prioresoorg, prioqualorg
}

// isWantedCombination checks if a specific resolution and quality combination is
// desired based on the quality configuration. An empty name (the zero/unknown
// sentinel) or an empty wanted list passes - filtering only applies to named
// values against a configured list. Previously this check only ran when debug
// logging was enabled, which made the wanted table contents depend on the log
// level; it is now always applied.
func isWantedCombination(qual *config.QualityConfig, resolutionName, qualityName string) bool {
	if resolutionName != "" && len(qual.WantedResolution) > 0 &&
		!logger.SlicesContainsI(qual.WantedResolution, resolutionName) {
		return false
	}

	if qualityName != "" && len(qual.WantedQuality) > 0 &&
		!logger.SlicesContainsI(qual.WantedQuality, qualityName) {
		return false
	}

	return true
}

// BuildPrioStr builds a priority string from the given resolution, quality, codec, and audio values.
// The priority string is in the format "r_q_c_a" where r is the resolution, q is the quality, c is the codec,
// and a is the audio value. This allows easy comparison of release priority.
func BuildPrioStr(r, q, c, a, af uint) string {
	bld := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(bld)

	bld.WriteUInt(r)
	bld.WriteByte('_')
	bld.WriteUInt(q)
	bld.WriteByte('_')
	bld.WriteUInt(c)
	bld.WriteByte('_')
	bld.WriteUInt(a)
	bld.WriteByte('_')
	bld.WriteUInt(af)

	return bld.String()
}

// GetPriorityMapQualAudio calculates priority for music and audiobook releases.
// It looks up AudioFormatID from the qualities table (type 5) and uses the same
// priority system as movies/series via findPriorityIndex. Bitrate, sample rate,
// and bit depth are applied as bonus modifiers on top.
func GetPriorityMapQualAudio(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	quality *config.QualityConfig,
	useall bool,
) {
	// Look up audio format from qualities table
	if m.AudioFormatID == 0 {
		m.AudioFormatID = m.Gettypeids(m.AudioFormat, database.DBConnect.GetaudioformatsIn)
	}

	// Fallback to default_quality from MediaTypeConfig if no audio format detected
	if m.AudioFormatID == 0 && cfgp != nil {
		idx := database.Getqualityidxbyname(database.DBConnect.GetaudioformatsIn, cfgp, false)
		if idx != -1 {
			m.AudioFormatID = database.DBConnect.GetaudioformatsIn[idx].ID
		}
	}

	var defaultQuality string

	if cfgp != nil {
		defaultQuality = cfgp.DefaultQuality
	}

	logger.Logtype("debug", 0).
		Str("audioformat_str", m.AudioFormat).
		Uint("audioformat_id", m.AudioFormatID).
		Int("audioformats_count", len(database.DBConnect.GetaudioformatsIn)).
		Str("quality_name", quality.Name).
		Bool("use_for_priority_audio_format", quality.UseForPriorityAudioFormat).
		Str("default_quality", defaultQuality).
		Msg("GetPriorityMapQualAudio debug")

	var audioformat uint

	if quality.UseForPriorityAudioFormat || useall {
		audioformat = m.AudioFormatID
	}

	// Use the same priority lookup as movies (resolution/quality/codec/audio all 0 for audio media)
	prio, found := findPriorityValue(0, 0, 0, 0, audioformat, quality, false)
	if !found {
		logger.Logtype("debug", 0).
			Uint("audioformat", audioformat).
			Str("quality_name", quality.Name).
			Int("profiles", len(loadPrioSnapshot().profiles)).
			Msg("GetPriorityMapQualAudio priority not found")

		m.Priority = 0

		return
	}

	m.Priority = prio

	// Bitrate bonus modifier
	if quality.UseForPriorityAudioBitrate || useall {
		m.Priority += calculateAudioBitratePriority(m.AudioBitrate, m.AudioFormat)
	}

	// prefer_lossless: a lossless release outranks every lossy one (format
	// priorities span 20 to 100, the best lossy bitrate adds 30).
	m.Priority += losslessBonus(m, quality)

	// Bit depth bonus for hi-res audio (24-bit, 32-bit)
	if m.AudioBitDepth >= 24 {
		m.Priority += (m.AudioBitDepth - 16)
	}

	// Sample rate bonus for hi-res audio (above 44.1kHz)
	if m.AudioSampleRate > 44100 {
		if m.AudioSampleRate >= 96000 {
			m.Priority += 10
		} else if m.AudioSampleRate >= 48000 {
			m.Priority += 5
		}
	}

	// Apply standard modifiers (proper, repack, extended)
	if quality.UseForPriorityOther || useall {
		applyPriorityModifiers(m)
	}
}
