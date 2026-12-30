package config

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/pelletier/go-toml/v2"
)

const (
	MediaTypeMovie uint = iota
	MediaTypeSeries
	MediaTypeBook
	MediaTypeAudiobook
	MediaTypeMusic
	MediaTypePicture
	MediaTypeGame
	MediaTypeComic
	MediaTypeCustom uint = 999
)

var (
	Configfile = "./config/config.toml"
	mu         = sync.RWMutex{}
)

// FileWatcherActive is set once the config.toml watcher runs (main): only
// then does a hand edit of the file apply without a restart.
var FileWatcherActive atomic.Bool

// GetConfigDir returns the directory path where configuration files are stored.
func GetConfigDir() string {
	return "./config"
}

// Created is set when this start created the config file: the first run.
var Created bool

// webKeyChars leaves out look-alikes (0/O, 1/l/I) so the key can be typed
// from a screen.
const webKeyChars = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewWebKey is a random web API key (REST key, admin reset key) of 20 characters.
func NewWebKey() string {
	b := make([]byte, 20)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(webKeyChars))))

		b[i] = webKeyChars[n.Int64()]
	}

	return string(b)
}

// LoadCfgDB loads the application configuration from a database file.
// It opens the configuration file, decodes the TOML data into a cache,
// and then populates various global settings maps with the configuration
// data. This allows the configuration system to be extended by adding
// new config types.
func LoadCfgDB(reload bool) error {
	if _, err := os.Stat(Configfile); errors.Is(err, os.ErrNotExist) {
		fmt.Println(
			"Config file not found. Creating a new default config file with a new random web password.",
		)

		// A fresh install may not have the config folder yet.
		if err := os.MkdirAll(filepath.Dir(Configfile), 0o755); err != nil {
			fmt.Println(err) //nolint:forbidigo // logger not initialized yet

			return err
		}

		ClearCfg("")

		if err := WriteCfg(); err != nil {
			return err
		}

		Created = true
	} else {
		fmt.Println(
			"Config file found. Loading config.",
		)
	}

	// Load all settings first (this acquires and releases the config lock)
	return Loadallsettings(reload)
}

// Loadallsettings loads all configuration settings from the TOML configuration file
// and atomically publishes the resulting snapshot. It holds the config mutex so
// file reloads, UI updates and resets never interleave their builds/stores.
// The reload flag is kept for callers; every section, schedulers included, is
// always rebuilt from the file.
func Loadallsettings(_ bool) error {
	mu.Lock()
	defer mu.Unlock()

	defaultConfig, err := Readconfigtoml()
	if err != nil {
		fmt.Println(err) //nolint:forbidigo // logger not initialized yet during config loading

		return err
	}

	// metadata_language once allowed names ("German"); the file gets codes.
	if normalizeMetadataLanguages(defaultConfig) {
		if err := rewriteConfigFile(defaultConfig); err != nil {
			fmt.Println(
				"Config warning: rewriting metadata_language as codes:",
				err,
			)
		}
	}

	snapshot, err := buildConfigSnapshot(defaultConfig)
	if err != nil {
		fmt.Println(err) //nolint:forbidigo // logger not initialized yet

		return err
	}

	// At startup the logger is not initialized yet and would drop these.
	items := snapshot.issues
	for itemIndex := range items {
		is := items[itemIndex]
		fmt.Println(
			"Config warning:",
			is.msg,
		)
	}

	logIssues(snapshot.issues)
	configSnapshot.Store(snapshot)

	return nil
}

// Readconfigtoml reads and decodes the configuration file specified by Configfile into the global settings.cachetoml struct.
// It opens the configuration file, uses a TOML decoder to parse its contents, and handles any potential errors.
// Returns an error if the file cannot be opened or decoded, otherwise returns nil.
func Readconfigtoml() (*MainConfig, error) {
	content, err := os.Open(Configfile)
	if err != nil {
		return nil, fmt.Errorf("failed to open config file '%s': %w", Configfile, err)
	}
	defer content.Close()

	decoder := toml.NewDecoder(content)

	var config MainConfig

	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("failed to decode TOML config: %w", err)
	}

	return &config, nil
}

// setupMediaTypeConfig initializes common configuration for a media type config.
func setupMediaTypeConfig(
	mediaConfig *MediaTypeConfig,
	prefix string,
	isMediaType uint,
	groupIndex int,
	snapshot *ConfigSnapshot,
	refs *refResolver,
) {
	owner := TemplateUse{
		Section: "media",
		Owner:   logger.JoinStrings(prefix, mediaConfig.Name),
		Index:   groupIndex,
	}

	// Initialize maps
	mediaConfig.DataMap = make(map[int]*MediaDataConfig, len(mediaConfig.Data))
	mediaConfig.DataImportMap = make(map[int]*MediaDataImportConfig, len(mediaConfig.DataImport))

	// Setup Data configs
	for dataIndex := range mediaConfig.Data {
		data := &mediaConfig.Data[dataIndex]

		data.CfgPath = resolveRef(
			refs,
			snapshot.Path,
			"path",
			data.TemplatePath,
			withRow(owner, "data", dataIndex),
		)
		mediaConfig.DataMap[dataIndex] = data
	}

	// Setup DataImport configs
	for dataImportIndex := range mediaConfig.DataImport {
		data := &mediaConfig.DataImport[dataImportIndex]

		data.CfgPath = resolveRef(
			refs,
			snapshot.Path,
			"path",
			data.TemplatePath,
			withRow(owner, "data_import", dataImportIndex),
		)
		mediaConfig.DataImportMap[dataImportIndex] = data
	}

	// Setup Notification configs
	for notificationIndex := range mediaConfig.Notification {
		n := &mediaConfig.Notification[notificationIndex]

		n.CfgNotification = resolveRef(
			refs,
			snapshot.Notification,
			"notification",
			n.MapNotification,
			withRow(owner, "notification", notificationIndex),
		)
	}

	// Setup main configs
	mediaConfig.CfgQuality = resolveRef(
		refs,
		snapshot.Quality,
		"quality",
		mediaConfig.TemplateQuality,
		withField(owner, "template_quality"),
	)
	mediaConfig.CfgScheduler = resolveRef(
		refs,
		snapshot.Scheduler,
		"scheduler",
		mediaConfig.TemplateScheduler,
		withField(owner, "template_scheduler"),
	)
	mediaConfig.NamePrefix = owner.Owner
	mediaConfig.IsType = isMediaType
	mediaConfig.MetadataLanguage = LanguageCode(mediaConfig.MetadataLanguage)

	// Setup Lists maps and related fields
	mediaConfig.ListsMap = make(map[string]*MediaListsConfig, len(mediaConfig.Lists))

	mediaConfig.ListsMapIdx = make(map[string]int, len(mediaConfig.Lists))
	mediaConfig.ListsQu = ""

	if len(mediaConfig.Lists) >= 1 {
		mediaConfig.ListsQu = strings.Repeat(",?", len(mediaConfig.Lists)-1)
	}

	mediaConfig.ListsLen = len(mediaConfig.Lists)
	mediaConfig.MetadataTitleLanguagesLen = len(mediaConfig.MetadataTitleLanguages)
	mediaConfig.DataLen = len(mediaConfig.Data)
	mediaConfig.ListsQualities = make([]string, 0, len(mediaConfig.Lists))

	// Pre-compute list names so handlers don't allocate []string on every lookup call.
	mediaConfig.ListsNames = make([]string, len(mediaConfig.Lists))
	for listIndex := range mediaConfig.Lists {
		mediaConfig.ListsNames[listIndex] = mediaConfig.Lists[listIndex].Name
	}
}

// setupMediaListConfig initializes configuration for a media list.
func setupMediaListConfig(
	listConfig *MediaListsConfig,
	mediaConfig *MediaTypeConfig,
	groupIndex, idxsub int,
	snapshot *ConfigSnapshot,
	refs *refResolver,
) {
	owner := TemplateUse{
		Section: "media",
		Owner:   mediaConfig.NamePrefix,
		List:    listConfig.Name,
		Index:   groupIndex,
		Row:     idxsub,
	}

	listConfig.CfgList = resolveRef(
		refs,
		snapshot.List,
		"list",
		listConfig.TemplateList,
		withField(owner, "template_list"),
	)
	listConfig.CfgQuality = resolveRef(
		refs,
		snapshot.Quality,
		"quality",
		listConfig.TemplateQuality,
		withField(owner, "template_quality"),
	)
	listConfig.CfgScheduler = resolveRef(
		refs,
		snapshot.Scheduler,
		"scheduler",
		listConfig.TemplateScheduler,
		withField(owner, "template_scheduler"),
	)

	listConfig.IgnoreMapListsQu = ""
	if len(listConfig.IgnoreMapLists) >= 1 {
		listConfig.IgnoreMapListsQu = strings.Repeat(",?", len(listConfig.IgnoreMapLists)-1)
	}

	listConfig.IgnoreMapListsLen = len(listConfig.IgnoreMapLists)
	listConfig.ReplaceMapListsLen = len(listConfig.ReplaceMapLists)

	// Unnamed and duplicate (case-insensitive) lists stay in Lists so the file
	// round-trips, but are not indexed by name.
	if !putFirst(mediaConfig.ListsMap, listConfig.Name, listConfig) {
		return
	}

	mediaConfig.ListsMapIdx[listConfig.Name] = idxsub

	// The resolved name: template_quality matches case-insensitively, while
	// GetSettingsQuality, which reads this list, looks names up exactly.
	if listConfig.CfgQuality != nil &&
		!slices.Contains(mediaConfig.ListsQualities, listConfig.CfgQuality.Name) {
		mediaConfig.ListsQualities = append(mediaConfig.ListsQualities, listConfig.CfgQuality.Name)
	}
}

// setupMediaConfigLists processes all lists for a media configuration.
func setupMediaConfigLists(
	mediaConfig *MediaTypeConfig,
	groupIndex int,
	snapshot *ConfigSnapshot,
	refs *refResolver,
) {
	for idxsub := range mediaConfig.Lists {
		setupMediaListConfig(
			&mediaConfig.Lists[idxsub],
			mediaConfig,
			groupIndex,
			idxsub,
			snapshot,
			refs,
		)
	}
}

// populateConfigsInMap adds config entries to a map with prefix for GetCfgAll.
func populateConfigsInMap(configMap map[string]any,
	snapshot *ConfigSnapshot,
) {
	// Media configs use NamePrefix
	for key := range snapshot.Media {
		configMap[snapshot.Media[key].NamePrefix] = *snapshot.Media[key]
	}

	// All other configs use standard prefixes
	for key := range snapshot.Downloader {
		configMap[logger.JoinStrings("downloader_", key)] = *snapshot.Downloader[key]
	}

	for key := range snapshot.Indexer {
		configMap[logger.JoinStrings("indexer_", key)] = *snapshot.Indexer[key]
	}

	for key := range snapshot.List {
		configMap[logger.JoinStrings("list_", key)] = *snapshot.List[key]
	}

	for key := range snapshot.Notification {
		configMap[logger.JoinStrings("notification_", key)] = *snapshot.Notification[key]
	}

	for key := range snapshot.Path {
		configMap[logger.JoinStrings("path_", key)] = *snapshot.Path[key]
	}

	for key := range snapshot.Quality {
		configMap[logger.JoinStrings("quality_", key)] = *snapshot.Quality[key]
	}

	for key := range snapshot.Regex {
		configMap[logger.JoinStrings("regex_", key)] = *snapshot.Regex[key]
	}

	for key := range snapshot.Scheduler {
		configMap[logger.JoinStrings("scheduler_", key)] = *snapshot.Scheduler[key]
	}
}

// namesWithEmpty returns "" followed by the entry names in config-file order.
func namesWithEmpty[T any](items []T, name func(*T) string) []string {
	options := make([]string, 0, len(items)+1)

	options = append(options, "")

	for itemIndex := range items {
		options = append(options, name(&items[itemIndex]))
	}

	return options
}

// getTemplateOptionsForType returns template options for a specific config
// type, in config-file order so dropdowns are stable.
func getTemplateOptionsForType(configType string) []string {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	t := &currentSnapshot.cachetoml
	switch configType {
	case "downloader":
		return namesWithEmpty(t.Downloader, func(c *DownloaderConfig) string { return c.Name })
	case "indexer":
		return namesWithEmpty(t.Indexers, func(c *IndexersConfig) string { return c.Name })
	case "list":
		return namesWithEmpty(t.Lists, func(c *ListsConfig) string { return c.Name })
	case "notification":
		return namesWithEmpty(t.Notification, func(c *NotificationConfig) string { return c.Name })
	case "path":
		return namesWithEmpty(t.Paths, func(c *PathsConfig) string { return c.Name })
	case "quality":
		return namesWithEmpty(t.Quality, func(c *QualityConfig) string { return c.Name })
	case "regex":
		return namesWithEmpty(t.Regex, func(c *RegexConfig) string { return c.Name })
	case "scheduler":
		return namesWithEmpty(t.Scheduler, func(c *SchedulerConfig) string { return c.Name })
	default:
		return nil
	}
}

// GetCfgAll returns a map containing all the application configuration settings.
// It collects the settings from the various global config variables and organizes
// them into a single map indexed by config section name prefixes.
func GetCfgAll() map[string]any {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	q := make(map[string]any)

	q["general"] = currentSnapshot.General
	q["imdb"] = currentSnapshot.Imdb
	populateConfigsInMap(q, currentSnapshot)

	return q
}

// GetSettingTemplatesFor returns template options for configuration forms.
// It generates a map containing available configuration names for a given type
// (downloader, indexer, list, notification, path, quality, regex, scheduler).
// Used to populate dropdown menus and form options in the web interface.
func GetSettingTemplatesFor(key string) map[string][]string {
	options := getTemplateOptionsForType(key)
	if options == nil {
		return nil
	}

	return map[string][]string{"options": options}
}

func GetCfgAllJson() map[string]any {
	return GetCfgAll()
}

// confData extracts the typed payload of a Conf, accepting a value or a pointer.
func confData[T any](val Conf) (T, error) {
	switch d := val.Data.(type) {
	case *T:
		if d != nil {
			return *d, nil
		}

	case T:
		return d, nil
	}

	var zero T

	return zero, fmt.Errorf("config entry %q: expected %T, got %T", val.Name, zero, val.Data)
}

func setEntry[T any](dst *T, val Conf) error {
	data, err := confData[T](val)
	if err != nil {
		return err
	}

	*dst = data

	return nil
}

// upsertEntry replaces the entry with the same (case-insensitive) name or
// appends it. Callers operate on a cloned MainConfig, so in-place assignment
// never touches a published snapshot.
func upsertEntry[T any](s *[]T, val Conf, name func(*T) string) error {
	data, err := confData[T](val)
	if err != nil {
		return err
	}

	for elementIndex := range *s {
		if strings.EqualFold(name(&(*s)[elementIndex]), name(&data)) {
			(*s)[elementIndex] = data
			return nil
		}
	}

	*s = append(*s, data)

	return nil
}

// removeEntry builds a new slice without the named entry.
func removeEntry[T any](s *[]T, entry string, name func(*T) string) error {
	for elementIndex := range *s {
		if !strings.EqualFold(name(&(*s)[elementIndex]), entry) {
			continue
		}

		out := make([]T, 0, len(*s)-1)

		out = append(out, (*s)[:elementIndex]...)
		out = append(out, (*s)[elementIndex+1:]...)
		*s = out

		return nil
	}

	return fmt.Errorf("config entry %q: %w", entry, logger.ErrNotFound)
}

func mediaName(c *MediaTypeConfig) string { return c.Name }

// PicturePrefix starts the access name of a picture group (picture_<name>).
const PicturePrefix = "picture_"

// GamePrefix starts the access name of a game group (game_<name>).
const GamePrefix = "game_"

// ComicPrefix starts the access name of a comic group (comic_<name>).
const ComicPrefix = "comic_"

// mediaSliceFor maps a media entry key (e.g. "movie_EN") to its slice and prefix.
func mediaSliceFor(t *MainConfig, name string) (*[]MediaTypeConfig, string) {
	switch {
	case strings.HasPrefix(name, logger.StrSerie):
		return &t.Media.Series, "serie_"
	case strings.HasPrefix(name, logger.StrMovie):
		return &t.Media.Movies, "movie_"
	case strings.HasPrefix(name, "book_"):
		return &t.Media.Books, "book_"
	case strings.HasPrefix(name, "audiobook_"):
		return &t.Media.AudioBooks, "audiobook_"
	case strings.HasPrefix(name, "music_"):
		return &t.Media.Music, "music_"
	case strings.HasPrefix(name, PicturePrefix):
		return &t.Media.Pictures, PicturePrefix
	case strings.HasPrefix(name, GamePrefix):
		return &t.Media.Games, GamePrefix
	case strings.HasPrefix(name, ComicPrefix):
		return &t.Media.Comics, ComicPrefix
	}

	return nil, ""
}

// updateTomlEntry updates a specific entry in the MainConfig TOML structure.
func updateTomlEntry(t *MainConfig, val Conf) error {
	switch {
	case strings.HasPrefix(val.Name, "general"):
		return setEntry(&t.General, val)
	case strings.HasPrefix(val.Name, "downloader_"):
		return upsertEntry(&t.Downloader, val, func(c *DownloaderConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, logger.StrImdb):
		return setEntry(&t.Imdbindexer, val)
	case strings.HasPrefix(val.Name, "indexer"):
		return upsertEntry(&t.Indexers, val, func(c *IndexersConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, "list"):
		return upsertEntry(&t.Lists, val, func(c *ListsConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, "notification"):
		return upsertEntry(
			&t.Notification,
			val,
			func(c *NotificationConfig) string { return c.Name },
		)

	case strings.HasPrefix(val.Name, "path"):
		return upsertEntry(&t.Paths, val, func(c *PathsConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, "quality"):
		return upsertEntry(&t.Quality, val, func(c *QualityConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, "regex"):
		return upsertEntry(&t.Regex, val, func(c *RegexConfig) string { return c.Name })
	case strings.HasPrefix(val.Name, "scheduler"):
		return upsertEntry(&t.Scheduler, val, func(c *SchedulerConfig) string { return c.Name })
	}

	if media, _ := mediaSliceFor(t, val.Name); media != nil {
		return upsertEntry(media, val, mediaName)
	}

	return fmt.Errorf("unknown config entry type %q", val.Name)
}

// deleteTomlEntry removes a specific entry from the MainConfig TOML structure.
func deleteTomlEntry(t *MainConfig, name string) error {
	switch {
	case strings.HasPrefix(name, "general"):
		t.General = GeneralConfig{}
		return nil

	case strings.HasPrefix(name, "downloader_"):
		return removeEntry(&t.Downloader, strings.TrimPrefix(name, "downloader_"),
			func(c *DownloaderConfig) string { return c.Name })

	case strings.HasPrefix(name, logger.StrImdb):
		t.Imdbindexer = ImdbConfig{}
		return nil

	case strings.HasPrefix(name, "indexer"):
		return removeEntry(&t.Indexers, strings.TrimPrefix(name, "indexer_"),
			func(c *IndexersConfig) string { return c.Name })

	case strings.HasPrefix(name, "list"):
		return removeEntry(&t.Lists, strings.TrimPrefix(name, "list_"),
			func(c *ListsConfig) string { return c.Name })

	case strings.HasPrefix(name, "notification"):
		return removeEntry(&t.Notification, strings.TrimPrefix(name, "notification_"),
			func(c *NotificationConfig) string { return c.Name })

	case strings.HasPrefix(name, "path"):
		return removeEntry(&t.Paths, strings.TrimPrefix(name, "path_"),
			func(c *PathsConfig) string { return c.Name })

	case strings.HasPrefix(name, "quality"):
		return removeEntry(&t.Quality, strings.TrimPrefix(name, "quality_"),
			func(c *QualityConfig) string { return c.Name })

	case strings.HasPrefix(name, "regex"):
		return removeEntry(&t.Regex, strings.TrimPrefix(name, "regex_"),
			func(c *RegexConfig) string { return c.Name })

	case strings.HasPrefix(name, "scheduler"):
		return removeEntry(&t.Scheduler, strings.TrimPrefix(name, "scheduler_"),
			func(c *SchedulerConfig) string { return c.Name })
	}

	if media, prefix := mediaSliceFor(t, name); media != nil {
		return removeEntry(media, strings.TrimPrefix(name, prefix), mediaName)
	}

	return fmt.Errorf("unknown config entry type %q", name)
}

// applyConfigChange runs mutate on a deep copy of the current TOML, validates
// it by building a snapshot, and only then writes the file and publishes the
// snapshot. An invalid change leaves both the file and the live config as-is.
func applyConfigChange(op, entry string, mutate func(*MainConfig) error) error {
	mu.Lock()
	defer mu.Unlock()

	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return &ConfigurationError{
			Type:    op,
			Message: "no configuration snapshot available",
		}
	}

	candidate := cloneMainConfig(&currentSnapshot.cachetoml)
	if err := mutate(candidate); err != nil {
		return &ConfigurationError{Type: op, Message: err.Error(), Cause: err}
	}

	cnt, err := marshalConfig(candidate)
	if err != nil {
		logger.Logtype(logger.StatusError, 2).Err(err).Msg("Error marshaling config")

		return err
	}

	newSnapshot, err := buildConfigSnapshot(candidate)
	if err != nil {
		logger.Logtype(logger.StatusError, 2).
			Err(err).
			Str("entry", entry).
			Msg("Rejected invalid configuration change")

		return err
	}

	// Only problems this change introduces block it; problems already in the
	// file elsewhere must not make every save fail.
	introduced, preexisting := newIssues(currentSnapshot.issues, newSnapshot.issues)
	logIssues(preexisting)

	if len(introduced) > 0 {
		msgs := make([]string, len(introduced))
		for introducedIndex := range introduced {
			msgs[introducedIndex] = introduced[introducedIndex].msg
		}

		err := &ConfigurationError{Type: "validation", Message: logger.JoinStringsSep(msgs, "; ")}
		logger.Logtype(logger.StatusError, 2).
			Err(err).
			Str("entry", entry).
			Msg("Rejected invalid configuration change")

		return err
	}

	if err := writeConfigFile(cnt); err != nil {
		logger.Logtype(logger.StatusError, 2).Err(err).Msg("Error writing config file")

		return err
	}

	configSnapshot.Store(newSnapshot)

	logger.Logtype(logger.StatusInfo, 2).
		Str("entry", entry).
		Str("operation", op).
		Msg("Configuration changed, snapshot rebuilt, and written to file")

	return nil
}

// marshalConfig is the content of config.toml for cfg, without comments or
// empty settings when its [general] config_skip_comments /
// config_skip_empty say so.
func marshalConfig(cfg *MainConfig) ([]byte, error) {
	cnt, err := toml.Marshal(cfg)
	if err != nil {
		return nil, err
	}

	return compactConfig(cnt, cfg.General.ConfigSkipComments, cfg.General.ConfigSkipEmpty), nil
}

// compactConfig drops the comment lines and/or the settings whose value is
// empty, 0 or false (with the comments above them) from encoded TOML.
// Config files are decoded into a zero MainConfig, so a missing setting
// reads exactly like one with its zero value. Lines inside a multi-line
// array are kept as they are.
func compactConfig(cnt []byte, skipComments, skipEmpty bool) []byte {
	if !skipComments && !skipEmpty {
		return cnt
	}

	lines := strings.SplitAfter(string(cnt), "\n")
	out := make([]string, 0, len(lines))

	var (
		pending []string // comments waiting for the line they describe
		depth   int      // open brackets of a multi-line array
	)

	flush := func() {
		if !skipComments {
			out = append(out, pending...)
		}

		pending = pending[:0]
	}

	for lineIndex := range lines {
		line := lines[lineIndex]
		trimmed := strings.TrimSpace(line)

		switch {
		case depth > 0:
			depth += tomlBracketDelta(trimmed)

			out = append(out, line)

		case strings.HasPrefix(trimmed, "#"):
			pending = append(pending, line)

		case trimmed == "" || strings.HasPrefix(trimmed, "["):
			flush()

			// No runs of blank lines where whole blocks were left out.
			if trimmed != "" || (len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "") {
				out = append(out, line)
			}

		default:
			key, value, ok := strings.Cut(trimmed, "=")
			if ok && skipEmpty && tomlZeroValue(strings.TrimSpace(value)) &&
				!strings.ContainsAny(key, "'\"") {
				pending = pending[:0]

				continue
			}

			flush()

			if ok {
				depth = max(0, tomlBracketDelta(value))
			}

			out = append(out, line)
		}
	}

	flush()

	return []byte(logger.JoinStringsSep(out, ""))
}

// tomlZeroValue reports whether an encoded TOML value is empty, 0 or false.
func tomlZeroValue(v string) bool {
	switch v {
	case "''", `""`, "[]", "{}", "0", "0.0", "false":
		return true
	}

	return false
}

// tomlBracketDelta counts the [ and ] of a TOML line outside its strings.
func tomlBracketDelta(s string) int {
	delta := 0

	var quote byte

	for byteOffset := 0; byteOffset < len(s); byteOffset++ {
		c := s[byteOffset]

		switch {
		case quote == '"' && c == '\\':
			byteOffset++
		case quote != 0:
			if c == quote {
				quote = 0
			}

		case c == '\'' || c == '"':
			quote = c
		case c == '#':
			return delta
		case c == '[':
			delta++
		case c == ']':
			delta--
		}
	}

	return delta
}

// writeConfigFile replaces Configfile atomically (temp file + rename in the
// same directory) so the fsnotify watcher never reads a half-written file.
// The temp name deliberately does not contain "config.toml", which the
// watcher matches on.
func writeConfigFile(cnt []byte) error {
	// Renaming over a symlink would replace the link itself.
	target := Configfile
	if resolved, err := filepath.EvalSymlinks(Configfile); err == nil {
		target = resolved
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), ".cfgwrite-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}

	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err := tmp.Write(cnt); err != nil {
		tmp.Close()

		return fmt.Errorf("write temp config file: %w", err)
	}

	if err := tmp.Sync(); err != nil {
		tmp.Close()

		return fmt.Errorf("sync temp config file: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}

	// Keep the permissions of the file being replaced: a save must not lock
	// out other users of a shared config folder. New files are owner-only.
	mode := os.FileMode(0o600)
	if st, err := os.Stat(target); err == nil {
		mode = st.Mode().Perm()
	}

	if err := os.Chmod(tmpName, mode); err != nil {
		return fmt.Errorf("chmod temp config file: %w", err)
	}

	if err := os.Rename(tmpName, target); err != nil {
		// A file bind-mounted on its own (docker -v file:file) cannot be
		// replaced by rename (EBUSY); fall back to rewriting it in place.
		logger.Logtype("warn", 0).Err(err).Str(logger.StrFile, target).
			Msg("Atomic config replace failed, rewriting in place")

		if werr := os.WriteFile(target, cnt, mode); werr != nil {
			return fmt.Errorf("replace config file: %w", errors.Join(err, werr))
		}
	}

	return nil
}

// UpdateCfgEntry updates (or adds) one configuration entry, validates the
// result, writes it to the config file and publishes the new snapshot.
func UpdateCfgEntry(configIn Conf) error {
	return applyConfigChange("update", configIn.Name, func(t *MainConfig) error {
		return updateTomlEntry(t, configIn)
	})
}

// UpdateCfgEntryAny replaces a whole config section with configIn.
func UpdateCfgEntryAny(configIn any) error {
	return applyConfigChange("update", fmt.Sprintf("%T", configIn), func(t *MainConfig) error {
		switch data := configIn.(type) {
		case GeneralConfig:
			t.General = data
		case *GeneralConfig:
			t.General = *data
		case []DownloaderConfig:
			t.Downloader = data
		case ImdbConfig:
			t.Imdbindexer = data
		case *ImdbConfig:
			t.Imdbindexer = *data
		case []IndexersConfig:
			t.Indexers = data
		case []ListsConfig:
			t.Lists = data
		case MediaConfig:
			t.Media = data
		case *MediaConfig:
			t.Media = *data
		case []NotificationConfig:
			t.Notification = data
		case []PathsConfig:
			t.Paths = data
		case []QualityConfig:
			t.Quality = data
		case []RegexConfig:
			t.Regex = data
		case []ExportConfig:
			t.Export = data
		case []SiteConfig:
			t.Sites = data
		case []BackupTargetConfig:
			t.Backup = data
		case []ConversionTemplateConfig:
			t.Conversion = data
		case []SchedulerConfig:
			t.Scheduler = data
		default:
			return fmt.Errorf("unsupported config section type %T", configIn)
		}

		return nil
	})
}

// RenameAccount changes the settings that name an account (dlna_user,
// watched_sync_user, filter_account of the exports) to its new name.
func RenameAccount(from, to string) error {
	return applyConfigChange("update", "account name", func(t *MainConfig) error {
		rename := func(setting *string) {
			if strings.EqualFold(strings.TrimSpace(*setting), from) {
				*setting = to
			}
		}

		rename(&t.General.DLNAUser)
		rename(&t.General.WatchedSyncUser)

		for i := range t.Export {
			rename(&t.Export[i].FilterAccount)
		}

		return nil
	})
}

// UpdateMediaCfg replaces the media groups. renamed holds the groups that got
// another name (old to new, movie_EN): the backup targets, external sites and
// exports follow in the same change (a target or site with an unknown group
// would be refused). lists holds the renamed lists of a group (by its new
// name), which the group's own settings and the exports refer to.
func UpdateMediaCfg(media *MediaConfig, renamed map[string]string, lists map[string]map[string]string) error {
	return applyConfigChange("update", "media", func(t *MainConfig) error {
		t.Media = *media

		renameMediaLists(t, lists)

		// A new slice: the clone shares the old one with the live snapshot.
		rename := func(old []string) []string {
			groups := slices.Clone(old)
			for groupIndex := range groups {
				if name, ok := renamed[groups[groupIndex]]; ok {
					groups[groupIndex] = name
				}
			}

			return groups
		}

		for backupIndex := range t.Backup {
			t.Backup[backupIndex].MediaGroups = rename(t.Backup[backupIndex].MediaGroups)
		}

		for exportIndex := range t.Export {
			t.Export[exportIndex].SourceGroups = rename(t.Export[exportIndex].SourceGroups)
		}

		for siteIndex := range t.Sites {
			s := &t.Sites[siteIndex]
			prefix := SiteGroupPrefix[s.MediaType]

			if name, ok := renamed[logger.JoinStrings(prefix, s.MediaGroup)]; ok {
				s.MediaGroup = strings.TrimPrefix(name, prefix)
			}
		}

		return nil
	})
}

// renameMediaLists changes the settings that name a renamed list: of its
// group (add_found_list, ignore_template_lists, replace_template_lists) and
// source_lists of the exports.
func renameMediaLists(t *MainConfig, lists map[string]map[string]string) {
	if len(lists) == 0 {
		return
	}

	kept := make(map[string]bool) // every list name there is now

	for prefix, groups := range t.Media.groupsByPrefix() {
		for i := range groups {
			g := &groups[i]
			for j := range g.Lists {
				kept[strings.ToLower(g.Lists[j].Name)] = true
			}

			names := lists[logger.JoinStrings(prefix, g.Name)]
			if len(names) == 0 {
				continue
			}

			for j := range g.Data {
				g.Data[j].AddFoundList = renamedName(g.Data[j].AddFoundList, names)
			}

			for j := range g.DataImport {
				g.DataImport[j].AddFoundList = renamedName(g.DataImport[j].AddFoundList, names)
			}

			for j := range g.Lists {
				g.Lists[j].IgnoreMapLists = renamedNames(g.Lists[j].IgnoreMapLists, names)
				g.Lists[j].ReplaceMapLists = renamedNames(g.Lists[j].ReplaceMapLists, names)
			}
		}
	}

	for i := range t.Export {
		var sources []string

		add := func(name string) {
			if !slices.Contains(sources, name) {
				sources = append(sources, name)
			}
		}

		for j := range t.Export[i].SourceLists {
			name := t.Export[i].SourceLists[j]
			found := false

			for _, names := range lists {
				if to := renamedName(name, names); to != name {
					found = true

					add(to)
				}
			}

			// Another group can still have a list of the old name.
			if !found || kept[strings.ToLower(name)] {
				add(name)
			}
		}

		t.Export[i].SourceLists = sources
	}
}

// renamedName is the new name of an entry, or its name when it has none.
func renamedName(name string, names map[string]string) string {
	for from, to := range names {
		if strings.EqualFold(from, name) {
			return to
		}
	}

	return name
}

// renamedNames returns a new slice: the clone shares the old one with the
// live snapshot.
func renamedNames(old []string, names map[string]string) []string {
	out := slices.Clone(old)
	for i := range out {
		out[i] = renamedName(out[i], names)
	}

	return out
}

// groupsByPrefix are the media groups by the prefix of their full name.
func (m *MediaConfig) groupsByPrefix() map[string][]MediaTypeConfig {
	return map[string][]MediaTypeConfig{
		"movie_": m.Movies, "serie_": m.Series, "book_": m.Books, "audiobook_": m.AudioBooks,
		"music_": m.Music, ComicPrefix: m.Comics, PicturePrefix: m.Pictures, GamePrefix: m.Games,
	}
}

// UpdateQualities replaces the quality profiles; the media groups and lists
// follow the renamed ones (old to new) in the same change, or their
// references would dangle and the change be refused.
func UpdateQualities(qualities []QualityConfig, renamed map[string]string) error {
	return applyConfigChange("update", "quality", func(t *MainConfig) error {
		t.Quality = qualities

		for _, groups := range t.Media.groupsByPrefix() {
			for i := range groups {
				g := &groups[i]

				g.TemplateQuality = renamedName(g.TemplateQuality, renamed)

				for j := range g.Lists {
					g.Lists[j].TemplateQuality = renamedName(g.Lists[j].TemplateQuality, renamed)
				}
			}
		}

		return nil
	})
}

// UpdateLists replaces the [[lists]] entries; the media groups' lists and
// the exports follow the renamed ones (old to new).
func UpdateLists(lists []ListsConfig, renamed map[string]string) error {
	return applyConfigChange("update", "lists", func(t *MainConfig) error {
		t.Lists = lists

		for _, groups := range t.Media.groupsByPrefix() {
			for i := range groups {
				for j := range groups[i].Lists {
					l := &groups[i].Lists[j]
					l.TemplateList = renamedName(l.TemplateList, renamed)
				}
			}
		}

		for i := range t.Export {
			t.Export[i].SourceList = renamedName(t.Export[i].SourceList, renamed)
			t.Export[i].TargetList = renamedName(t.Export[i].TargetList, renamed)
		}

		return nil
	})
}

// DeleteCfgEntry deletes the configuration entry with the given name (e.g.
// "quality_HD", "music_Main"), validates the result, writes the config file
// and publishes the new snapshot.
func DeleteCfgEntry(name string) error {
	return applyConfigChange("delete", name, func(t *MainConfig) error {
		return deleteTomlEntry(t, name)
	})
}

// GetToml returns a copy of the current main configuration. The copy shares no
// slice backing arrays with the live snapshot, so callers may modify it freely.
func GetToml() MainConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return MainConfig{}
	}

	return *cloneMainConfig(&currentSnapshot.cachetoml)
}

// ClearCfg replaces the configuration with the defaults; webKey is the web
// API key to keep, "" makes a new random one.
func ClearCfg(webKey string) {
	// Same lock-ordering reasoning as UpdateCfgEntry/DeleteCfgEntry: this
	// unconditionally replaces the entire snapshot with hardcoded defaults,
	// so racing it against a concurrent UpdateCfgEntry/DeleteCfgEntry could
	// have either one silently clobber the other depending on timing.
	mu.Lock()
	defer mu.Unlock()

	defaultConfig := &MainConfig{
		General: GeneralConfig{
			LoggingSettings: LoggingSettings{
				LogLevel:     "Info",
				DBLogLevel:   "Info",
				LogFileCount: 5,
				LogFileSize:  5,
				LogCompress:  false,
			},
			ServerSettings: ServerSettings{
				WebAPIKey:        cmp.Or(webKey, NewWebKey()),
				WebPort:          "9090",
				WebPortalEnabled: true,
			},
			JobSettings: JobSettings{
				WorkerMetadata:    1,
				WorkerFiles:       1,
				WorkerParse:       1,
				WorkerSearch:      1,
				WorkerIndexer:     1,
				SchedulerDisabled: true,
			},
			MetadataSources: MetadataSources{
				MovieMetaSourceImdb:               true,
				MovieMetaSourceTmdb:               true,
				MovieAlternateTitleMetaSourceImdb: true,
				MovieAlternateTitleMetaSourceTmdb: true,
				SerieMetaSourceTmdb:               true,
				SerieAlternateTitleMetaSourceImdb: true,
			},
			ProviderLimits: ProviderLimits{
				OmdbLimiterSeconds:       1,
				OmdbLimiterCalls:         1,
				TmdbLimiterSeconds:       1,
				TmdbLimiterCalls:         1,
				TraktLimiterSeconds:      1,
				TraktLimiterCalls:        1,
				TvdbLimiterSeconds:       1,
				TvdbLimiterCalls:         1,
				TvmazeLimiterSeconds:     1,
				TvmazeLimiterCalls:       1,
				PlexLimiterSeconds:       1,
				PlexLimiterCalls:         10,
				PlexTimeoutSeconds:       30,
				PlexDisableTLSVerify:     false,
				JellyfinLimiterSeconds:   1,
				JellyfinLimiterCalls:     10,
				JellyfinTimeoutSeconds:   30,
				JellyfinDisableTLSVerify: false,
			},
		},
		Scheduler: []SchedulerConfig{{
			Name:                       "Default",
			IntervalImdb:               "3d",
			IntervalFeeds:              "1d",
			IntervalFeedsRefreshSeries: "1d",
			IntervalFeedsRefreshMovies: "1d",
			IntervalIndexerMissing:     "40m",
			IntervalIndexerUpgrade:     "60m",
			IntervalIndexerRss:         "15m",
			IntervalScanData:           "1h",
			IntervalScanDataMissing:    "1d",
			IntervalScanDataimport:     "60m",
		}},
		Downloader: []DownloaderConfig{{
			Name:   "initial",
			DlType: "drone",
		}},
		Imdbindexer: ImdbConfig{
			Indexedtypes:     []string{logger.StrMovie},
			Indexedlanguages: []string{"US", "UK", "\\N"},
		},
		Indexers: []IndexersConfig{{
			Name:           "initial",
			IndexerType:    "newznab",
			URL:            "https://your-indexer-url.example.com",
			Limitercalls:   5,
			Limiterseconds: 20,
			MaxEntries:     100,
			RssEntriesloop: 2,
		}},
		Lists: []ListsConfig{
			{
				ListBaseSettings: ListBaseSettings{
					Name:     "initial",
					ListType: "traktmovieanticipated",
					Limit:    "20",
				},
			},
		},
		Media: MediaConfig{
			Movies: []MediaTypeConfig{{
				Name:              "initial",
				TemplateQuality:   "initial",
				TemplateScheduler: "Default",
				Data:              []MediaDataConfig{{TemplatePath: "initial"}},
				DataImport:        []MediaDataImportConfig{{TemplatePath: "initial"}},
				Lists: []MediaListsConfig{{
					Name:              "initial",
					TemplateList:      "initial",
					TemplateQuality:   "initial",
					TemplateScheduler: "Default",
				}},
				Notification: []MediaNotificationConfig{{MapNotification: "initial"}},
			}},
			Series: []MediaTypeConfig{{
				Name:              "initial",
				TemplateQuality:   "initial",
				TemplateScheduler: "Default",
				Data:              []MediaDataConfig{{TemplatePath: "initial"}},
				DataImport:        []MediaDataImportConfig{{TemplatePath: "initial"}},
				Lists: []MediaListsConfig{{
					Name:              "initial",
					TemplateList:      "initial",
					TemplateQuality:   "initial",
					TemplateScheduler: "Default",
				}},
				Notification: []MediaNotificationConfig{{MapNotification: "initial"}},
			}},
		},
		Notification: []NotificationConfig{{
			Name:             "initial",
			NotificationType: "csv",
		}},
		Paths: []PathsConfig{{
			Name:                   "initial",
			Upgrade:                true,
			AllowedVideoExtensions: []string{".avi", ".mkv", ".mp4"},
			AllowedOtherExtensions: []string{".idx", ".sub", ".srt"},
		}},
		Quality: []QualityConfig{{
			Name:           "initial",
			QualityReorder: []QualityReorderConfig{{}},
			Indexer: []QualityIndexerConfig{{
				TemplateIndexer:    "initial",
				TemplateDownloader: "initial",
				TemplateRegex:      "initial",
				TemplatePathNzb:    "initial",
			}},
		}},
		Regex: []RegexConfig{{
			Name: "initial",
		}},
	}

	// Build snapshot from default config
	snapshot, err := buildConfigSnapshot(defaultConfig)
	if err != nil {
		logger.Logtype(logger.StatusError, 0).
			Err(err).
			Msg("Failed to build default config snapshot")

		return
	}

	logIssues(snapshot.issues)
	configSnapshot.Store(snapshot)

	logger.Logtype(logger.StatusInfo, 0).
		Msg("Configuration reset to defaults")
}

// WriteCfg writes the current configuration to Configfile. It marshals the
// snapshot's TOML data as loaded/updated - every section, all media types,
// in config-file order - and replaces the file atomically.
func WriteCfg() error {
	mu.Lock()
	defer mu.Unlock()

	settings := getCurrentConfig()
	if settings == nil {
		return &ConfigurationError{Type: "write", Message: "no configuration snapshot available"}
	}

	cnt, err := marshalConfig(&settings.cachetoml)
	if err != nil {
		logger.Logtype("error", 1).Err(err).Msg("Error marshaling config")

		return err
	}

	if err := writeConfigFile(cnt); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, Configfile).
			Err(err).
			Msg("Failed to write config file")

		return err
	}

	return nil
}

// rewriteConfigFile writes cfg to the config file after a backup of it.
func rewriteConfigFile(cfg *MainConfig) error {
	if _, err := BackupConfig(); err != nil {
		return err
	}

	cnt, err := marshalConfig(cfg)
	if err != nil {
		return err
	}

	return writeConfigFile(cnt)
}

// BackupConfig copies the current config.toml to ./backup/ with a timestamp
// suffix, before some write is about to replace it - a manual, opt-in safety
// net separate from the app's regular database backups. Returns the backup
// file path.
func BackupConfig() (string, error) {
	if err := os.MkdirAll("./backup", 0o755); err != nil {
		return "", err
	}

	src, err := os.ReadFile(Configfile)
	if err != nil {
		return "", err
	}

	dest := logger.JoinStrings("./backup/config.toml.", time.Now().Format("20060102_150405"))

	if err := os.WriteFile(dest, src, 0o600); err != nil { //nolint:gosec // dest is ./backup plus a timestamp
		return "", err
	}

	return dest, nil
}

// CheckGroup checks if a setting key exists in the given settings group.
// It takes a group name string and a key string as parameters.
// It returns a boolean indicating if the key exists in the given group.
func CheckGroup(prefix, name string) bool {
	if name == "" {
		return false
	}

	fullName := logger.JoinStrings(prefix, name)

	snapshot := getCurrentConfig()
	if snapshot == nil {
		return false
	}

	// Check based on prefix type
	switch {
	case strings.HasPrefix(prefix, "quality_"):
		_, exists := snapshot.Quality[name]
		return exists

	case strings.HasPrefix(prefix, "path_"):
		_, exists := snapshot.Path[name]
		return exists

	case strings.HasPrefix(prefix, "media_"):
		_, exists := snapshot.Media[fullName]
		return exists

	case strings.HasPrefix(prefix, "list_"):
		_, exists := snapshot.List[name]
		return exists

	case strings.HasPrefix(prefix, "indexer_"):
		_, exists := snapshot.Indexer[name]
		return exists

	case strings.HasPrefix(prefix, "regex_"):
		_, exists := snapshot.Regex[name]
		return exists

	case strings.HasPrefix(prefix, "notification_"):
		_, exists := snapshot.Notification[name]
		return exists

	case strings.HasPrefix(prefix, "downloader_"):
		_, exists := snapshot.Downloader[name]
		return exists

	case strings.HasPrefix(prefix, "scheduler_"):
		_, exists := snapshot.Scheduler[name]
		return exists

	default:
		return false
	}
}
