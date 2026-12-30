package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// ConfigurationError represents configuration-related errors.
type ConfigurationError struct {
	Type    string
	Message string
	Cause   error
}

func (e *ConfigurationError) Error() string {
	return fmt.Sprintf("config %s: %s", e.Type, e.Message)
}

func (e *ConfigurationError) Unwrap() error {
	return e.Cause
}

// ConfigSnapshot represents a complete, validated configuration snapshot.
// A published snapshot is never mutated by the config package: every change
// builds a new snapshot from a deep copy of the TOML data.
type ConfigSnapshot struct {
	// Immutable configuration maps
	General      *GeneralConfig
	Imdb         *ImdbConfig
	Path         map[string]*PathsConfig
	Quality      map[string]*QualityConfig
	List         map[string]*ListsConfig
	Indexer      map[string]*IndexersConfig
	Regex        map[string]*RegexConfig
	Media        map[string]*MediaTypeConfig
	Notification map[string]*NotificationConfig
	Downloader   map[string]*DownloaderConfig
	Scheduler    map[string]*SchedulerConfig
	cachetoml    MainConfig
	ValidatedAt  time.Time
	// issues are non-fatal problems found while building (see configIssue).
	issues []configIssue
	// uses are the references to each template (TemplateUses).
	uses map[string][]TemplateUse
}

var (
	// Atomic configuration storage for lock-free reads.
	configSnapshot atomic.Value // *ConfigSnapshot

	errGeneralConfigNil = errors.New("general configuration cannot be nil")
)

// getCurrentConfig returns the current configuration snapshot (thread-safe).
func getCurrentConfig() *ConfigSnapshot {
	if snapshot, ok := configSnapshot.Load().(*ConfigSnapshot); ok {
		return snapshot
	}

	return nil
}

// cloneMediaTypeConfigs copies a media slice together with the nested slices
// whose elements buildConfigSnapshot writes resolved pointers into.
func cloneMediaTypeConfigs(src []MediaTypeConfig) []MediaTypeConfig {
	dst := slices.Clone(src)
	for destinationIndex := range dst {
		dst[destinationIndex].Data = slices.Clone(dst[destinationIndex].Data)
		dst[destinationIndex].DataImport = slices.Clone(dst[destinationIndex].DataImport)
		dst[destinationIndex].Lists = slices.Clone(dst[destinationIndex].Lists)
		dst[destinationIndex].Notification = slices.Clone(dst[destinationIndex].Notification)
	}

	return dst
}

// cloneMainConfig returns a copy of src that shares no slice backing arrays
// that the config package mutates, so changes to the copy can never be seen
// through a previously published snapshot.
func cloneMainConfig(src *MainConfig) *MainConfig {
	dst := *src

	dst.Downloader = slices.Clone(src.Downloader)
	dst.Indexers = slices.Clone(src.Indexers)
	dst.Lists = slices.Clone(src.Lists)
	dst.Notification = slices.Clone(src.Notification)
	dst.Paths = slices.Clone(src.Paths)
	dst.Regex = slices.Clone(src.Regex)
	dst.Export = slices.Clone(src.Export)
	dst.Backup = slices.Clone(src.Backup)
	dst.Sites = slices.Clone(src.Sites)
	dst.Scheduler = slices.Clone(src.Scheduler)

	dst.Quality = slices.Clone(src.Quality)
	for qualityIndex := range dst.Quality {
		dst.Quality[qualityIndex].Indexer = slices.Clone(dst.Quality[qualityIndex].Indexer)
	}

	dst.Media.Movies = cloneMediaTypeConfigs(src.Media.Movies)
	dst.Media.Series = cloneMediaTypeConfigs(src.Media.Series)
	dst.Media.Books = cloneMediaTypeConfigs(src.Media.Books)
	dst.Media.AudioBooks = cloneMediaTypeConfigs(src.Media.AudioBooks)
	dst.Media.Music = cloneMediaTypeConfigs(src.Media.Music)

	dst.Media.Games = cloneMediaTypeConfigs(src.Media.Games)
	dst.Media.Comics = cloneMediaTypeConfigs(src.Media.Comics)
	dst.Media.Pictures = cloneMediaTypeConfigs(src.Media.Pictures)

	return &dst
}

func validationError(format string, args ...any) error {
	return &ConfigurationError{
		Type:    "validation",
		Message: fmt.Sprintf(format, args...),
	}
}

// configIssue is a problem that does not prevent loading a config from disk
// (configs that loaded before these checks existed must keep booting), but
// that rejects a user-initiated change which introduces it. key identifies
// the issue independent of slice positions so issues present before and
// after a change can be matched up.
type configIssue struct {
	key string
	msg string
}

type issueCollector struct {
	issues []configIssue
	seen   map[string]struct{}
}

func (c *issueCollector) addf(key, format string, args ...any) {
	if c.seen == nil {
		c.seen = make(map[string]struct{})
	}

	msg := fmt.Sprintf(format, args...)
	if _, ok := c.seen[logger.JoinStrings(key, "\x00", msg)]; ok {
		return
	}

	c.seen[logger.JoinStrings(key, "\x00", msg)] = struct{}{}
	c.issues = append(c.issues, configIssue{key: key, msg: msg})
}

// checkNames reports empty names and names that collide case-insensitively.
// Snapshot maps are keyed by name, so only the first of a duplicate set is
// indexed. emptyFatal keeps the empty-name check fatal for the sections where
// it already was before issues existed.
func checkNames[T any](
	c *issueCollector,
	section string,
	items []T,
	name func(*T) string,
	emptyFatal bool,
) error {
	seen := make(map[string]int, len(items))
	for itemIndex := range items {
		nm := name(&items[itemIndex])
		if nm == "" {
			if emptyFatal {
				return validationError("%s configuration %d missing name", section, itemIndex)
			}

			c.addf(
				logger.JoinStrings("empty|", section),
				"%s configuration %d missing name",
				section,
				itemIndex,
			)

			continue
		}

		key := strings.ToLower(nm)
		if j, ok := seen[key]; ok {
			c.addf(
				logger.JoinStrings("dup|", section, "|", key),
				"duplicate %s name '%s' (entries %d and %d; names are compared case-insensitively, only the first is used)",
				section,
				nm,
				j,
				itemIndex,
			)

			continue
		}

		seen[key] = itemIndex
	}

	return nil
}

// validateMediaTypeConfigs: legacy marks movie/series, whose empty-name and
// missing-data checks were always fatal.
func validateMediaTypeConfigs(
	c *issueCollector,
	section string,
	items []MediaTypeConfig,
	legacy bool,
) error {
	if err := checkNames(
		c,
		section,
		items,
		func(m *MediaTypeConfig) string { return m.Name },
		legacy,
	); err != nil {
		return err
	}

	for itemIndex := range items {
		if len(items[itemIndex].Data) == 0 {
			if legacy {
				return validationError(
					"%s configuration '%s' missing data paths",
					section,
					items[itemIndex].Name,
				)
			}

			c.addf(logger.JoinStrings("nodata|", section, "|", items[itemIndex].Name),
				"%s configuration '%s' missing data paths", section, items[itemIndex].Name)
		}

		_ = checkNames(
			c,
			logger.JoinStrings(section, " '", items[itemIndex].Name, "' list"),
			items[itemIndex].Lists,
			func(l *MediaListsConfig) string { return l.Name },
			false,
		)
	}

	return nil
}

// validateConfiguration validates config. A returned error is fatal; non-fatal
// issues are added to c.
func validateConfiguration(config *MainConfig, c *issueCollector) error {
	if config == nil {
		return validationError("configuration is nil")
	}

	// Auto-correct general configuration first
	if err := validateGeneralConfig(&config.General); err != nil {
		return err
	}

	// Then validate the corrected values
	if config.General.WorkerFiles < 1 || config.General.WorkerFiles > 100 {
		return validationError("invalid worker_files count, must be 1-100")
	}

	if config.General.WorkerParse < 1 || config.General.WorkerParse > 100 {
		return validationError("invalid worker_parse count, must be 1-100")
	}

	switch config.General.DatabaseType {
	case "", "sqlite":
	case "mysql":
		if config.General.DatabaseDSN == "" || config.General.ImdbDatabaseDSN == "" {
			c.addf("database_dsn", "database_type 'mysql' needs database_dsn and imdb_database_dsn")
		} else if config.General.DatabaseDSN == config.General.ImdbDatabaseDSN {
			c.addf(
				"imdb_database_dsn",
				"imdb_database_dsn must name another database than database_dsn",
			)
		}

	default:
		c.addf(
			"database_type",
			"database_type %q is not 'sqlite' or 'mysql'",
			config.General.DatabaseType,
		)
	}

	if config.General.WorkerSearch > 100 {
		c.addf(
			"worker_search",
			"invalid worker_search count %d, must be 1-100",
			config.General.WorkerSearch,
		)
	}

	media := []struct {
		section string
		items   []MediaTypeConfig
		legacy  bool
	}{
		{"movie", config.Media.Movies, true},
		{"series", config.Media.Series, true},
		{"book", config.Media.Books, false},
		{"audiobook", config.Media.AudioBooks, false},
		{"music", config.Media.Music, false},
		{"picture", config.Media.Pictures, false},
		{"game", config.Media.Games, false},
		{"comic", config.Media.Comics, false},
	}

	var (
		mediaCount                        int
		usesQuality, usesPath, usesIndexr bool
	)

	for mediaIndex := range media {
		m := media[mediaIndex]

		mediaCount += len(m.items)

		if err := validateMediaTypeConfigs(c, m.section, m.items, m.legacy); err != nil {
			return err
		}

		for itemIndex := range m.items {
			if m.items[itemIndex].TemplateQuality != "" {
				usesQuality = true
			}

			for listIndex := range m.items[itemIndex].Lists {
				if m.items[itemIndex].Lists[listIndex].TemplateQuality != "" {
					usesQuality = true
				}
			}

			for dataIndex := range m.items[itemIndex].Data {
				if m.items[itemIndex].Data[dataIndex].TemplatePath != "" {
					usesPath = true
				}
			}

			for dataImportIndex := range m.items[itemIndex].DataImport {
				if m.items[itemIndex].DataImport[dataImportIndex].TemplatePath != "" {
					usesPath = true
				}
			}
		}
	}

	if mediaCount == 0 {
		return validationError(
			"at least one media type (movies, series, books, audiobooks, music or comics) must be configured",
		)
	}

	for qualityIndex := range config.Quality {
		for indexerIndex := range config.Quality[qualityIndex].Indexer {
			if config.Quality[qualityIndex].Indexer[indexerIndex].TemplateIndexer != "" {
				usesIndexr = true
			}
		}
	}

	if usesIndexr && len(config.Indexers) == 0 {
		return validationError("at least one indexer must be configured")
	}

	if err := checkNames(
		c,
		"indexer",
		config.Indexers,
		func(c *IndexersConfig) string { return c.Name },
		true,
	); err != nil {
		return err
	}

	for indexerIndex2 := range config.Indexers {
		if config.Indexers[indexerIndex2].URL == "" {
			return validationError("indexer '%s' missing URL", config.Indexers[indexerIndex2].Name)
		}
	}

	if usesPath && len(config.Paths) == 0 {
		return validationError("at least one path configuration must be defined")
	}

	if err := checkNames(
		c,
		"path",
		config.Paths,
		func(c *PathsConfig) string { return c.Name },
		true,
	); err != nil {
		return err
	}

	if usesQuality && len(config.Quality) == 0 {
		return validationError("at least one quality profile must be configured")
	}

	if err := checkNames(
		c,
		"quality",
		config.Quality,
		func(c *QualityConfig) string { return c.Name },
		true,
	); err != nil {
		return err
	}

	_ = checkNames(c, "list", config.Lists, func(c *ListsConfig) string { return c.Name }, false)
	_ = checkNames(
		c,
		"downloader",
		config.Downloader,
		func(c *DownloaderConfig) string { return c.Name },
		false,
	)
	_ = checkNames(c, "regex", config.Regex, func(c *RegexConfig) string { return c.Name }, false)
	_ = checkNames(
		c,
		"export",
		config.Export,
		func(c *ExportConfig) string { return c.Name },
		false,
	)
	checkExports(config, c)

	_ = checkNames(c, "sites", config.Sites, func(c *SiteConfig) string { return c.Name }, false)
	checkSites(config, c)

	_ = checkNames(
		c,
		"backup",
		config.Backup,
		func(c *BackupTargetConfig) string { return c.Name },
		false,
	)
	checkBackups(config, c)
	checkConversions(config, c)
	checkProtocols(config, c)

	_ = checkNames(
		c,
		"scheduler",
		config.Scheduler,
		func(c *SchedulerConfig) string { return c.Name },
		false,
	)
	_ = checkNames(
		c,
		"notification",
		config.Notification,
		func(c *NotificationConfig) string { return c.Name },
		false,
	)

	return nil
}

// putFirst indexes v under key unless key is empty or already present
// (compared case-insensitively) - the first entry of a duplicate set wins.
func putFirst[T any](m map[string]*T, key string, v *T) bool {
	if key == "" {
		return false
	}

	if _, ok := m[key]; ok {
		return false
	}

	for mapKey := range m {
		if strings.EqualFold(mapKey, key) {
			return false
		}
	}

	m[key] = v

	return true
}

// logIssues logs every non-fatal issue of a snapshot as a warning.
func logIssues(issues []configIssue) {
	for issueIndex := range issues {
		is := issues[issueIndex]
		logger.Logtype("warn", 0).
			Str("issue", is.msg).
			Msg("config problem (not fatal when loading)")
	}
}

// newIssues returns the issues in after that were not already present in
// before (multiset comparison by key), i.e. the ones a change introduced.
func newIssues(before, after []configIssue) (introduced, preexisting []configIssue) {
	count := make(map[string]int, len(before))
	for beforeIndex := range before {
		is := before[beforeIndex]
		count[is.key]++
	}

	for afterIndex := range after {
		is := after[afterIndex]
		if count[is.key] > 0 {
			count[is.key]--

			preexisting = append(preexisting, is)

			continue
		}

		introduced = append(introduced, is)
	}

	return introduced, preexisting
}

// refResolver resolves template references, records dangling ones as
// issues and resolved ones as uses (TemplateUses).
type refResolver struct {
	issues *issueCollector
	uses   map[string][]TemplateUse
}

// TemplateUse is a reference to a template ([[paths]], [[downloader]],
// [[quality]], ...): who refers to it and with which setting.
type TemplateUse struct {
	// Section is what refers: "media" (a media group or one of its lists),
	// "quality", "general" or "export".
	Section string
	// Owner is the media group with prefix (movie_EN), the quality, export
	// or "general".
	Owner string
	// List is the media list of the group that refers ("" the group
	// itself), for a quality the indexer of its [[quality.indexers]] row.
	List string
	// Field is the setting (TOML name) holding the reference.
	Field string
	// Index is the position of the referring media group in its media
	// type's array, of the quality or of the export.
	Index int
	// Row is the position of the referring row in its sub-array: data,
	// data_import, notification, the list (List set) or the
	// [[quality.indexers]] row.
	Row int
}

// String is the referring entry the way config issues name it.
func (u TemplateUse) String() string {
	switch {
	case u.Section == "quality" && u.List != "":
		return logger.JoinStrings("quality_", u.Owner, " indexer ", u.List)
	case u.Section == "quality":
		return logger.JoinStrings("quality_", u.Owner)
	case u.Section == "export":
		return logger.JoinStrings("export '", u.Owner, "'")
	case u.List != "":
		return logger.JoinStrings(u.Owner, " list ", u.List)
	}

	return u.Owner
}

func useKey(
	kind, name string,
) string {
	return logger.JoinStrings(kind, "\x00", strings.ToLower(name))
}

// lookupRef is the template of that name (exact, else case-insensitive).
func lookupRef[T any](m map[string]*T, name string) (string, *T) {
	if v, ok := m[name]; ok {
		return name, v
	}

	for mapKey, v := range m {
		if strings.EqualFold(mapKey, name) {
			return mapKey, v
		}
	}

	return "", nil
}

// recordUse notes a reference to an existing template; dangling ones are
// reported by the checks of their section.
func recordUse[T any](r *refResolver, m map[string]*T, kind, name string, use TemplateUse) {
	if name == "" {
		return
	}

	if k, v := lookupRef(m, name); v != nil {
		if r.uses == nil {
			r.uses = make(map[string][]TemplateUse)
		}

		r.uses[useKey(kind, k)] = append(r.uses[useKey(kind, k)], use)
	}
}

// resolveRef looks a template up by exact name first and falls back to a
// case-insensitive match, mirroring the EqualFold fallbacks in the accessors.
func resolveRef[T any](r *refResolver, m map[string]*T, kind, name string, use TemplateUse) *T {
	if name == "" {
		return nil
	}

	if _, v := lookupRef(m, name); v != nil {
		recordUse(r, m, kind, name, use)

		return v
	}

	owner := use.String()
	r.issues.addf(logger.JoinStrings("ref|", kind, "|", strings.ToLower(name), "|", owner),
		"%s references %s '%s', which is not configured", owner, kind, name)

	return nil
}

// buildConfigSnapshot creates a new configuration snapshot from TOML data.
// src is deep-copied first; neither src nor any published snapshot is modified.
func buildConfigSnapshot(src *MainConfig) (*ConfigSnapshot, error) {
	if src == nil {
		return nil, &ConfigurationError{
			Type:    "build",
			Message: "TOML configuration is nil",
		}
	}

	tomlConfig := cloneMainConfig(src)

	issues := &issueCollector{}

	// Validate configuration before building snapshot
	if err := validateConfiguration(tomlConfig, issues); err != nil {
		return nil, err
	}

	refs := &refResolver{issues: issues}

	snapshot := &ConfigSnapshot{
		General:     &tomlConfig.General,
		Imdb:        &tomlConfig.Imdbindexer,
		cachetoml:   *tomlConfig,
		ValidatedAt: time.Now(),
	}

	// Initialize maps with proper capacity
	snapshot.Downloader = make(map[string]*DownloaderConfig, len(tomlConfig.Downloader))
	snapshot.Indexer = make(map[string]*IndexersConfig, len(tomlConfig.Indexers))
	snapshot.List = make(map[string]*ListsConfig, len(tomlConfig.Lists))
	snapshot.Media = make(map[string]*MediaTypeConfig)
	snapshot.Notification = make(map[string]*NotificationConfig, len(tomlConfig.Notification))
	snapshot.Path = make(map[string]*PathsConfig, len(tomlConfig.Paths))
	snapshot.Quality = make(map[string]*QualityConfig, len(tomlConfig.Quality))
	snapshot.Regex = make(map[string]*RegexConfig, len(tomlConfig.Regex))
	snapshot.Scheduler = make(map[string]*SchedulerConfig, len(tomlConfig.Scheduler))

	// Set defaults for general configuration
	if snapshot.General.CacheDuration == 0 {
		snapshot.General.CacheDuration = 12
	}

	snapshot.General.CacheDuration2 = 2 * snapshot.General.CacheDuration
	if len(snapshot.General.MovieMetaSourcePriority) == 0 {
		snapshot.General.MovieMetaSourcePriority = []string{"imdb", "tmdb", "omdb", "trakt"}
	}

	if len(snapshot.General.PlayerVideoProfiles) == 0 {
		snapshot.General.PlayerVideoProfiles = []string{
			"8K 80 Mbps|4320|80000|320",
			"4K 40 Mbps|2160|40000|320",
			"4K 25 Mbps|2160|25000|256",
			"4K 16 Mbps|2160|16000|256",
			"1440p 12 Mbps|1440|12000|192",
			"1440p 9 Mbps|1440|9000|192",
			"1080p 20 Mbps|1080|20000|192",
			"1080p 12 Mbps|1080|12000|192",
			"1080p 10 Mbps|1080|10000|192",
			"1080p|1080|8000|192",
			"720p|720|4000|160",
			"720p 3 Mbps|720|3000|160",
			"720p 2 Mbps|720|2000|128",
			"480p|480|1500|128",
			"360p|360|700|96",
		}
	}

	if len(snapshot.General.PlayerAudioBitrates) == 0 {
		snapshot.General.PlayerAudioBitrates = []int{320, 192, 128, 64}
	}

	if snapshot.General.PlayerHWAccel == "" {
		snapshot.General.PlayerHWAccel = "none"
	}

	if snapshot.General.PlayerHWDevice == "" {
		snapshot.General.PlayerHWDevice = "/dev/dri/renderD128"
	}

	if snapshot.General.PlayerMaxTranscodes <= 0 {
		snapshot.General.PlayerMaxTranscodes = 2
	}

	if snapshot.General.PlayerSpeedTestMinutes <= 0 {
		snapshot.General.PlayerSpeedTestMinutes = 30
	}

	if snapshot.General.WatchedSyncPlexDirection == "" {
		snapshot.General.WatchedSyncPlexDirection = "both"
	}

	if snapshot.General.WatchedSyncJellyfinDirection == "" {
		snapshot.General.WatchedSyncJellyfinDirection = "both"
	}

	if snapshot.General.WatchedSyncEmbyDirection == "" {
		snapshot.General.WatchedSyncEmbyDirection = "both"
	}

	if snapshot.General.WatchedSyncTraktDirection == "" {
		snapshot.General.WatchedSyncTraktDirection = "off"
	}

	if snapshot.General.GameCoverLookups <= 0 {
		snapshot.General.GameCoverLookups = 2000
	}

	if snapshot.General.StorageLowSpacePercent <= 0 {
		snapshot.General.StorageLowSpacePercent = 10
	}

	if snapshot.General.StorageCriticalSpacePercent <= 0 {
		snapshot.General.StorageCriticalSpacePercent = 5
	}

	if snapshot.General.PhotoDiaryGapDays <= 0 {
		snapshot.General.PhotoDiaryGapDays = 14
	}

	if snapshot.General.PhotoPlaceLookup == "" {
		snapshot.General.PhotoPlaceLookup = "osm"
	}

	if snapshot.General.PlayerX264Preset == "" {
		snapshot.General.PlayerX264Preset = "veryfast"
	}

	if snapshot.General.PlayerToneMapAlgorithm == "" {
		snapshot.General.PlayerToneMapAlgorithm = "hable"
	}

	if snapshot.General.PlayerDeinterlace == "" {
		snapshot.General.PlayerDeinterlace = "yadif"
	}

	if snapshot.General.PlayerDownmixBoost <= 0 {
		snapshot.General.PlayerDownmixBoost = 1
	}

	if len(snapshot.General.SerieMetaSourcePriority) == 0 {
		snapshot.General.SerieMetaSourcePriority = []string{"tvdb", "tvmaze", "tmdb", "trakt"}
	}

	// Build configuration maps
	for downloaderIndex := range tomlConfig.Downloader {
		cfg := &tomlConfig.Downloader[downloaderIndex]

		putFirst(snapshot.Downloader, cfg.Name, cfg)
	}

	for indexerIndex := range tomlConfig.Indexers {
		cfg := &tomlConfig.Indexers[indexerIndex]

		cfg.MaxEntriesStr = logger.IntToString(cfg.MaxEntries)
		putFirst(snapshot.Indexer, cfg.Name, cfg)
	}

	for listIndex := range tomlConfig.Lists {
		cfg := &tomlConfig.Lists[listIndex]

		cfg.ExcludegenreLen = len(cfg.Excludegenre)
		cfg.IncludegenreLen = len(cfg.Includegenre)
		putFirst(snapshot.List, cfg.Name, cfg)

		// Debug logging for list registration
		logger.Logtype(logger.StatusInfo, 0).
			Str("list_name", cfg.Name).
			Str("list_type", cfg.ListType).
			Msg("Registered list configuration")
	}

	for notificationIndex := range tomlConfig.Notification {
		cfg := &tomlConfig.Notification[notificationIndex]

		putFirst(snapshot.Notification, cfg.Name, cfg)
	}

	for pathIndex := range tomlConfig.Paths {
		cfg := &tomlConfig.Paths[pathIndex]

		cfg.AllowedLanguagesLen = len(cfg.AllowedLanguages)
		cfg.AllowedOtherExtensionsLen = len(cfg.AllowedOtherExtensions)
		cfg.AllowedOtherExtensionsNoRenameLen = len(cfg.AllowedOtherExtensionsNoRename)
		cfg.AllowedVideoExtensionsLen = len(cfg.AllowedVideoExtensions)
		cfg.AllowedVideoExtensionsNoRenameLen = len(cfg.AllowedVideoExtensionsNoRename)
		cfg.AllowedAudioExtensionsLen = len(cfg.AllowedAudioExtensions)
		cfg.AllowedAudioExtensionsNoRenameLen = len(cfg.AllowedAudioExtensionsNoRename)
		cfg.AllowedBookExtensionsLen = len(cfg.AllowedBookExtensions)
		cfg.AllowedBookExtensionsNoRenameLen = len(cfg.AllowedBookExtensionsNoRename)
		cfg.AllowedComicExtensionsLen = len(cfg.AllowedComicExtensions)
		cfg.AllowedComicExtensionsNoRenameLen = len(cfg.AllowedComicExtensionsNoRename)
		cfg.BlockedLen = len(cfg.Blocked)
		cfg.DisallowedLen = len(cfg.Disallowed)
		cfg.MaxSizeByte = int64(cfg.MaxSize) * 1024 * 1024
		cfg.MinSizeByte = int64(cfg.MinSize) * 1024 * 1024
		cfg.MinVideoSizeByte = int64(cfg.MinVideoSize) * 1024 * 1024
		putFirst(snapshot.Path, cfg.Name, cfg)
	}

	// CRITICAL: Process regex configs BEFORE quality configs so quality configs can reference them
	for regexIndex := range tomlConfig.Regex {
		cfg := &tomlConfig.Regex[regexIndex]

		cfg.RejectedLen = len(cfg.Rejected)
		cfg.RequiredLen = len(cfg.Required)
		putFirst(snapshot.Regex, cfg.Name, cfg)
	}

	for qualityIndex := range tomlConfig.Quality {
		cfg := &tomlConfig.Quality[qualityIndex]
		owner := TemplateUse{Section: "quality", Owner: cfg.Name, Index: qualityIndex}
		// Build indexer configuration references
		cfg.IndexerCfg = make([]*IndexersConfig, len(cfg.Indexer))
		for indexerIndex2 := range cfg.Indexer {
			ind := &cfg.Indexer[indexerIndex2]
			owner := owner

			owner.List = ind.TemplateIndexer
			owner.Row = indexerIndex2

			ind.CfgDownloader = resolveRef(
				refs,
				snapshot.Downloader,
				"downloader",
				ind.TemplateDownloader,
				withField(owner, "template_downloader"),
			)
			ind.CfgIndexer = resolveRef(
				refs,
				snapshot.Indexer,
				"indexer",
				ind.TemplateIndexer,
				withField(owner, "template_indexer"),
			)
			cfg.IndexerCfg[indexerIndex2] = ind.CfgIndexer
			ind.CfgPath = resolveRef(
				refs,
				snapshot.Path,
				"path",
				ind.TemplatePathNzb,
				withField(owner, "template_path_nzb"),
			)
			ind.CfgRegex = resolveRef(
				refs,
				snapshot.Regex,
				"regex",
				ind.TemplateRegex,
				withField(owner, "template_regex"),
			)
		}

		cfg.IndexerLen = len(cfg.Indexer)
		cfg.QualityReorderLen = len(cfg.QualityReorder)
		cfg.TitleStripPrefixForSearchLen = len(cfg.TitleStripPrefixForSearch)
		cfg.TitleStripSuffixForSearchLen = len(cfg.TitleStripSuffixForSearch)
		cfg.WantedAudioLen = len(cfg.WantedAudio)
		cfg.WantedAudioFormatsLen = len(cfg.WantedAudioFormats)
		cfg.WantedCodecLen = len(cfg.WantedCodec)
		cfg.WantedQualityLen = len(cfg.WantedQuality)
		cfg.WantedResolutionLen = len(cfg.WantedResolution)
		putFirst(snapshot.Quality, cfg.Name, cfg)
	}

	for schedulerIndex := range tomlConfig.Scheduler {
		cfg := &tomlConfig.Scheduler[schedulerIndex]

		putFirst(snapshot.Scheduler, cfg.Name, cfg)
	}

	// Setup media configurations
	media := []struct {
		items  []MediaTypeConfig
		prefix string
		isType uint
	}{
		{tomlConfig.Media.Movies, "movie_", MediaTypeMovie},
		{tomlConfig.Media.Series, "serie_", MediaTypeSeries},
		{tomlConfig.Media.Books, "book_", MediaTypeBook},
		{tomlConfig.Media.AudioBooks, "audiobook_", MediaTypeAudiobook},
		{tomlConfig.Media.Music, "music_", MediaTypeMusic},
		{tomlConfig.Media.Comics, ComicPrefix, MediaTypeComic},
	}

	for mediaIndex := range media {
		m := media[mediaIndex]
		for itemIndex := range m.items {
			cfg := &m.items[itemIndex]
			setupMediaTypeConfig(cfg, m.prefix, m.isType, itemIndex, snapshot, refs)
			setupMediaConfigLists(cfg, itemIndex, snapshot, refs)

			if cfg.Name != "" {
				putFirst(snapshot.Media, logger.JoinStrings(m.prefix, cfg.Name), cfg)
			}
		}
	}

	// Picture and game groups resolve their paths and quality like the
	// other media groups, but aren't in snapshot.Media: no jobs run for them.
	values := []struct {
		items  []MediaTypeConfig
		prefix string
		isType uint
	}{
		{tomlConfig.Media.Pictures, PicturePrefix, MediaTypePicture},
		{tomlConfig.Media.Games, GamePrefix, MediaTypeGame},
	}
	for valueIndex := range values {
		m := values[valueIndex]
		for itemIndex2 := range m.items {
			setupMediaTypeConfig(
				&m.items[itemIndex2],
				m.prefix,
				m.isType,
				itemIndex2,
				snapshot,
				refs,
			)
		}
	}

	recordOtherUses(tomlConfig, snapshot, refs)
	carryOverJobs(snapshot)

	snapshot.issues = issues.issues
	snapshot.uses = refs.uses

	return snapshot, nil
}

// carryOverJobs keeps the job function maps that utils.LoadGlobalSchedulerConfig
// and utils.LoadSchedulerConfig attach to the live snapshot. They are not part
// of the TOML, so without this every rebuild would drop them until the next
// scheduler reload.
func carryOverJobs(snapshot *ConfigSnapshot) {
	current := getCurrentConfig()
	if current == nil {
		return
	}

	if snapshot.General.Jobs == nil && current.General != nil {
		snapshot.General.Jobs = current.General.Jobs
	}

	for key, cfg := range snapshot.Media {
		if cfg.Jobs != nil {
			continue
		}

		if old := current.Media[key]; old != nil {
			cfg.Jobs = old.Jobs
		}
	}
}

// validateGeneralConfig validates general configuration settings.
func validateGeneralConfig(cfg *GeneralConfig) error {
	if cfg == nil {
		return errGeneralConfigNil
	}

	if cfg.LogLevel == "" {
		cfg.LogLevel = "info" // Set default
	}

	if cfg.WorkerSearch <= 0 {
		cfg.WorkerSearch = 1 // Set minimum
	}

	if cfg.WorkerFiles <= 0 {
		cfg.WorkerFiles = 1 // Set minimum
	}

	if cfg.WorkerParse <= 0 {
		cfg.WorkerParse = 1 // Set minimum
	}

	return nil
}

// The values an export takes (ExportConfig).
var (
	ExportSources = []string{"database", "media_lists", "list", "playlist"}
	// ExportMediaTypes are what an export exports.
	ExportMediaTypes = []string{"movie", "series", "music", "audiobook"}
	ExportTargets    = []string{
		"list",
		"csv",
		"json",
		"letterboxd",
		"m3u",
		"pls",
		"plex_playlist",
		"jellyfin_playlist",
		"emby_playlist",
	}
	// ExportPathStyles are the path styles of the m3u and pls targets.
	ExportPathStyles = []string{"auto", "windows", "posix"}
	// ExportListTypes are the [[lists]] types an export can write to.
	ExportListTypes = []string{
		"tmdblist",
		"tmdbshowlist",
		"traktpublicmovielist",
		"traktpublicshowlist",
		"plexwatchlist",
		"jellyfinwatchlist",
		"embywatchlist",
	}
)

// checkExports reports exports whose settings don't fit together.
// checkBackups reports backup targets without a remote, with negative day
// counts or unknown media groups.
// checkConversions reports conversion templates without a usable name,
// kind or arguments, and names a kind has twice.
func checkConversions(config *MainConfig, c *issueCollector) {
	seen := make(map[string]bool)

	for conversionIndex := range config.Conversion {
		t := &config.Conversion[conversionIndex]
		key := logger.JoinStrings(
			"conversion|",
			strings.ToLower(logger.JoinStrings(t.Kind, "|", t.Name)),
		)

		bad := func(format string, args ...any) {
			c.addf(
				logger.JoinStrings(key, "|", format),
				logger.JoinStrings("conversion '", t.Name, "': ", format),
				args...)
		}

		switch {
		case !conversionName.MatchString(t.Name):
			bad("name must be letters, digits, _ or - (entry %d)", conversionIndex)
		case seen[key]:
			bad("the %s template is there twice, only the first is used", t.Kind)
		}

		seen[key] = true

		if t.Kind != "video" && t.Kind != "audio" && t.Kind != "image" {
			bad("kind must be video, audio or image, not '%s'", t.Kind)
		}

		if strings.TrimSpace(t.Args) == "" {
			bad("ffmpeg_args is empty")
		}

		if t.Kind != "video" && !strings.HasPrefix(t.Extension, ".") {
			bad("extension must start with a dot, e.g. .flac or .jpg")
		}
	}
}

// conversionName is what a conversion template may be called.
var conversionName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func checkBackups(config *MainConfig, c *issueCollector) {
	groups := make(map[string]bool)

	values := []struct {
		items  []MediaTypeConfig
		prefix string
	}{
		{config.Media.Movies, "movie_"},
		{config.Media.Series, "serie_"},
		{config.Media.Books, "book_"},
		{config.Media.AudioBooks, "audiobook_"},
		{config.Media.Music, "music_"},
		{config.Media.Comics, ComicPrefix},
	}
	for valueIndex := range values {
		m := values[valueIndex]
		for itemIndex := range m.items {
			groups[strings.ToLower(logger.JoinStrings(m.prefix, m.items[itemIndex].Name))] = true
		}
	}

	for backupIndex := range config.Backup {
		b := &config.Backup[backupIndex]
		key := logger.JoinStrings("backup|", strings.ToLower(b.Name))

		bad := func(format string, args ...any) {
			c.addf(
				logger.JoinStrings(key, "|", format),
				logger.JoinStrings("backup '", b.Name, "': ", format),
				args...)
		}

		if b.Enabled && strings.TrimSpace(b.Remote) == "" {
			bad("remote is empty")
		}

		if b.CopyAfterDays < 0 || b.RemoveLocalAfterDays < 0 {
			bad("copy_after_days and remove_local_after_days must be 0 or more")
		}

		entries := b.MediaGroups
		for entryIndex := range entries {
			g := entries[entryIndex]
			if !groups[strings.ToLower(g)] {
				bad(
					"media group %q doesn't exist (movie_, serie_, music_, audiobook_, book_ or comic groups)",
					g,
				)
			}
		}
	}
}

// SiteGroupPrefix starts the full name (movie_EN) of the media groups of a
// site's media type.
var SiteGroupPrefix = map[string]string{
	"movie":     "movie_",
	"series":    "serie_",
	"music":     "music_",
	"audiobook": "audiobook_",
}

// SiteGroups are the media groups of a site's media type.
func SiteGroups(media *MediaConfig, mediaType string) []MediaTypeConfig {
	switch mediaType {
	case "movie":
		return media.Movies
	case "series":
		return media.Series
	case "music":
		return media.Music
	case "audiobook":
		return media.AudioBooks
	}

	return nil
}

// checkSites reports sites whose settings don't fit together.
func checkSites(config *MainConfig, c *issueCollector) {
	for siteIndex := range config.Sites {
		s := &config.Sites[siteIndex]
		key := logger.JoinStrings("sites|", strings.ToLower(s.Name))

		bad := func(format string, args ...any) {
			c.addf(
				logger.JoinStrings(key, "|", format),
				logger.JoinStrings("site '", s.Name, "': ", format),
				args...)
		}

		if !slices.Contains(SiteMediaTypes, s.MediaType) {
			bad(
				"media_type must be one of %s, not %q",
				logger.JoinStringsSep(SiteMediaTypes, ", "),
				s.MediaType,
			)
		}

		if !slices.Contains(SiteMetadata, s.Metadata) {
			bad("metadata must be itunes, deezer, spotify or empty, not %q", s.Metadata)
		}

		if s.Metadata != "" && s.MediaType != "music" {
			bad("metadata %s is for media_type music", s.Metadata)
		}

		if s.Metadata == "" && !strings.Contains(s.SearchURL, "{query}") {
			bad("search_url needs {query}")
		}

		if s.AudioFormat != "" && !slices.Contains(SiteAudioTypes, s.AudioFormat) {
			bad(
				"audio_format must be one of %s, not %q",
				logger.JoinStringsSep(SiteAudioTypes, ", "),
				s.AudioFormat,
			)
		}

		oneOf := func(field, value string, values []string) {
			if !slices.Contains(values, value) {
				bad(
					"%s must be one of %s, not %q",
					field,
					logger.JoinStringsSep(values[1:], ", "),
					value,
				)
			}
		}

		oneOf("video_codec", s.VideoCodec, SiteVideoCodecs)
		oneOf("audio_codec", s.AudioCodec, SiteAudioCodecs)
		oneOf("container", s.Container, SiteContainers)
		oneOf("audio_tracks", s.AudioTracks, SiteAudioTrack)
		oneOf("subtitles", s.Subtitles, SiteSubtitles)
		oneOf("audio_quality", s.AudioQuality, SiteAudioRates)

		if !slices.Contains(SiteResolutions, s.MaxResolution) {
			bad(
				"max_resolution must be 0, 2160, 1440, 1080, 720, 480 or 360, not %d",
				s.MaxResolution,
			)
		}

		if s.AudioTracks != "" && len(s.AudioLanguages) == 0 {
			bad("audio_tracks = %s needs audio_languages", s.AudioTracks)
		}

		if s.Subtitles == "languages" && len(s.SubtitleLanguages) == 0 {
			bad("subtitles = languages needs subtitle_languages")
		}

		if (s.Username == "") != (s.Password == "") {
			bad("username and password go together")
		}

		if s.CookiesFile != "" {
			if _, err := os.Stat(s.CookiesFile); err != nil {
				bad("cookies_file %q can't be read", s.CookiesFile)
			}
		}

		groups := SiteGroups(&config.Media, s.MediaType)
		if !slices.ContainsFunc(
			groups,
			func(g MediaTypeConfig) bool { return strings.EqualFold(g.Name, s.MediaGroup) },
		) {
			bad("media_group %q is no %s media group", s.MediaGroup, s.MediaType)
		}
	}
}

func checkExports(config *MainConfig, c *issueCollector) {
	list := func(name string) *ListsConfig {
		for listIndex := range config.Lists {
			if strings.EqualFold(config.Lists[listIndex].Name, name) {
				return &config.Lists[listIndex]
			}
		}

		return nil
	}

	for exportIndex := range config.Export {
		e := &config.Export[exportIndex]
		key := logger.JoinStrings("export|", strings.ToLower(e.Name))

		bad := func(format string, args ...any) {
			c.addf(
				logger.JoinStrings(key, "|", format),
				logger.JoinStrings("export '", e.Name, "': ", format),
				args...)
		}

		if !slices.Contains(ExportMediaTypes, e.MediaType) {
			bad(
				"media_type must be one of %s, not %q",
				logger.JoinStringsSep(ExportMediaTypes, ", "),
				e.MediaType,
			)
		}

		if (e.MediaType == "music" || e.MediaType == "audiobook") &&
			(!slices.Contains([]string{"database", "media_lists", "playlist"}, e.Source) ||
				!slices.Contains([]string{"csv", "json", "m3u", "pls"}, e.Target)) {
			bad(
				"media_type %s exports from database, media_lists or playlist to csv, json, m3u or pls",
				e.MediaType,
			)
		}

		if e.FilterWatched != "" && e.FilterWatched != "watched" && e.FilterWatched != "unwatched" {
			bad("filter_watched must be watched, unwatched or empty, not %q", e.FilterWatched)
		}

		items := e.FilterYears
		for itemIndex := range items {
			y := items[itemIndex]
			if _, _, ok := ExportYearRange(y); !ok {
				bad("filter_years entry %q must be a year or a range (1990-1999, -1980, 2010-)", y)
			}
		}

		if e.FilterRating != "" {
			if _, _, ok := ExportRatingRange(e.FilterRating); !ok {
				bad("filter_rating %q must be a range of ratings (5.5-9, 7-, -6)", e.FilterRating)
			}

			if e.MediaType == "music" {
				bad("filter_rating: music has no rating")
			}
		}

		if e.FilterRatingBy != "" && e.FilterRatingBy != "user" && e.FilterRatingBy != "site" {
			bad("filter_rating_by must be user, site or empty, not %q", e.FilterRatingBy)
		}

		if e.Source != "database" && e.Source != "media_lists" &&
			(len(e.FilterGenres) > 0 || len(e.FilterYears) > 0 ||
				e.FilterWatched != "" || len(e.FilterFolders) > 0 || len(e.FilterPeople) > 0 ||
				e.FilterRating != "") {
			bad("the filters apply to the database and media_lists sources only")
		}

		if !slices.Contains(ExportSources, e.Source) {
			bad(
				"source must be one of %s, not %q",
				logger.JoinStringsSep(ExportSources, ", "),
				e.Source,
			)
		}

		if !slices.Contains(ExportTargets, e.Target) {
			bad(
				"target must be one of %s, not %q",
				logger.JoinStringsSep(ExportTargets, ", "),
				e.Target,
			)
		}

		if e.PathStyle != "" && !slices.Contains(ExportPathStyles, e.PathStyle) {
			bad(
				"path_style must be one of %s, not %q",
				logger.JoinStringsSep(ExportPathStyles, ", "),
				e.PathStyle,
			)
		}

		values := e.PathMap
		for valueIndex := range values {
			m := values[valueIndex]
			if from, _, ok := strings.Cut(m, "="); !ok || strings.TrimSpace(from) == "" {
				bad("path_map entry %q must be 'server path=target path'", m)
			}
		}

		if e.Mode != "" && e.Mode != "add" && e.Mode != "sync" {
			bad("mode must be add or sync, not %q", e.Mode)
		}

		switch e.Source {
		case "list":
			if list(e.SourceList) == nil {
				bad("source_list %q is not configured", e.SourceList)
			}

		case "media_lists":
			if len(e.SourceLists) == 0 {
				bad("the media_lists source needs source_lists")
			}

		case "playlist":
			if !strings.Contains(e.SourcePlaylist, "/") {
				bad("source_playlist must be owner/name")
			}
		}

		switch e.Target {
		case "list":
			if l := list(e.TargetList); l == nil {
				bad("target_list %q is not configured", e.TargetList)
			} else if !slices.Contains(ExportListTypes, l.ListType) {
				bad(
					"target_list %q has type %q, which can't be written (%s)",
					e.TargetList,
					l.ListType,
					logger.JoinStringsSep(ExportListTypes, ", "),
				)
			}

		case "csv", "json", "letterboxd", "m3u", "pls":
			// A playlist only for the accounts' Exports tab writes no file.
			forAccountsOnly := e.ForAccounts && !e.Enabled &&
				(e.Target == "m3u" || e.Target == "pls")
			if e.TargetFile == "" && !forAccountsOnly {
				bad("the %s target needs target_file", e.Target)
			}

		case "plex_playlist", "jellyfin_playlist", "emby_playlist":
			if e.PlaylistName == "" {
				bad("the %s target needs playlist_name", e.Target)
			}

			if e.Target != "plex_playlist" && e.JellyfinUser == "" {
				bad("the %s target needs jellyfin_user (the Jellyfin or Emby user)", e.Target)
			}
		}
	}
}

// checkProtocols reports protocol settings other than usenet and torrent.
func checkProtocols(config *MainConfig, c *issueCollector) {
	ok := func(v string) bool {
		return v == "" || strings.EqualFold(v, "usenet") || strings.EqualFold(v, "torrent")
	}

	for indexerIndex := range config.Indexers {
		if !ok(config.Indexers[indexerIndex].Protocol) {
			c.addf(
				logger.JoinStrings("protocol|indexer|", config.Indexers[indexerIndex].Name),
				"indexer '%s': protocol must be usenet or torrent, not %q",
				config.Indexers[indexerIndex].Name,
				config.Indexers[indexerIndex].Protocol,
			)
		}
	}

	for qualityIndex := range config.Quality {
		if !ok(config.Quality[qualityIndex].PreferProtocol) {
			c.addf(
				logger.JoinStrings("protocol|quality|", config.Quality[qualityIndex].Name),
				"quality '%s': prefer_protocol must be usenet or torrent, not %q",
				config.Quality[qualityIndex].Name,
				config.Quality[qualityIndex].PreferProtocol,
			)
		}

		for indexerIndex := range config.Quality[qualityIndex].Indexer {
			ind := &config.Quality[qualityIndex].Indexer[indexerIndex]
			if !slices.Contains(IndexerSearchModes, strings.ToLower(ind.SearchMode)) {
				c.addf(
					logger.JoinStrings(
						"search_mode|",
						config.Quality[qualityIndex].Name,
						"|",
						ind.TemplateIndexer,
					),
					"quality '%s' indexer '%s': search_mode must be all, manual, automatic or off, not %q (used by every search)",
					config.Quality[qualityIndex].Name,
					ind.TemplateIndexer,
					ind.SearchMode,
				)
			}
		}
	}
}

func withField(u TemplateUse, field string) TemplateUse {
	u.Field = field
	return u
}

// withRow is withField for a setting of a sub-array row.
func withRow(u TemplateUse, field string, row int) TemplateUse {
	u.Field = field
	u.Row = row

	return u
}

// recordOtherUses notes the references outside the media groups and
// qualities: the notifications of [general] and the lists of the exports.
func recordOtherUses(cfg *MainConfig, snapshot *ConfigSnapshot, refs *refResolver) {
	g := &cfg.General
	general := TemplateUse{Section: "general", Owner: "general"}

	recordUse(
		refs,
		snapshot.Notification,
		"notification",
		g.UserMailNotification,
		withField(general, "user_mail_notification"),
	)
	recordUse(
		refs,
		snapshot.Notification,
		"notification",
		g.UserPushNotification,
		withField(general, "user_push_notification"),
	)

	items := g.AdminContactNotifications
	for itemIndex := range items {
		n := items[itemIndex]
		recordUse(
			refs,
			snapshot.Notification,
			"notification",
			n,
			withField(general, "admin_contact_notifications"),
		)
	}

	values := g.AdminUploadNotifications
	for valueIndex := range values {
		n := values[valueIndex]
		recordUse(
			refs,
			snapshot.Notification,
			"notification",
			n,
			withField(general, "admin_upload_notifications"),
		)
	}

	for exportIndex := range cfg.Export {
		e := TemplateUse{Section: "export", Owner: cfg.Export[exportIndex].Name, Index: exportIndex}
		recordUse(
			refs,
			snapshot.List,
			"list",
			cfg.Export[exportIndex].SourceList,
			withField(e, "source_list"),
		)
		recordUse(
			refs,
			snapshot.List,
			"list",
			cfg.Export[exportIndex].TargetList,
			withField(e, "target_list"),
		)
	}
}

// ExportRatingRange reads a filter_rating range: "5.5-9", "7-" (from),
// "-6" (up to) or one rating ("8"); 0 is an open end. A decimal comma
// counts as a point.
func ExportRatingRange(v string) (from, to float64, ok bool) {
	v = strings.TrimSpace(v)

	a, b, isRange := strings.Cut(v, "-")
	if !isRange {
		b = a
	}

	rating := func(s string) (float64, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, isRange
		}

		f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)

		return f, err == nil && f >= 0 && f <= 10
	}

	from, okA := rating(a)
	to, okB := rating(b)

	return from, to, okA && okB && (from > 0 || to > 0) && (from == 0 || to == 0 || from <= to)
}

// ExportYearRange reads a filter_years entry: a year (2005), a range
// (1990-1999) or an open one (-1980, 2010-); from, to 0 when open.
func ExportYearRange(v string) (from, to int, ok bool) {
	v = strings.TrimSpace(v)

	a, b, isRange := strings.Cut(v, "-")
	if !isRange {
		b = a
	}

	year := func(s string) (int, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, isRange
		}

		n, err := strconv.Atoi(s)

		return n, err == nil && n >= 1000 && n <= 9999
	}

	from, okA := year(a)
	to, okB := year(b)

	return from, to, okA && okB && (from > 0 || to > 0) && (from == 0 || to == 0 || from <= to)
}
