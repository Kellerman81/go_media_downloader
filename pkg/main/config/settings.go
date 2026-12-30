package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TemplateUses are the references to the template of that kind ("path",
// "downloader", "indexer", "list", "notification", "quality", "regex",
// "scheduler") and name, in config order: where it is used.
func TemplateUses(kind, name string) []TemplateUse {
	snap := getCurrentConfig()
	if snap == nil {
		return nil
	}

	return slices.Clone(snap.uses[useKey(kind, name)])
}

// Issues are the problems the loaded config has that don't stop it from
// loading (dangling template references, duplicate names, ...), as the log
// reports them at start.
func Issues() []string {
	snap := getCurrentConfig()
	if snap == nil {
		return nil
	}

	out := make([]string, 0, len(snap.issues))
	items := snap.issues

	for itemIndex := range items {
		is := items[itemIndex]

		out = append(out, is.msg)
	}

	return out
}

// GetSettingsGeneral returns the general settings. Before a config is loaded
// (startup, tests) it returns a zero-value config rather than nil: ~190 call
// sites read fields off it directly, and a fresh value per call means no caller
// can mutate shared state through it.
func GetSettingsGeneral() *GeneralConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil || currentSnapshot.General == nil {
		return &GeneralConfig{}
	}

	return currentSnapshot.General
}

func GetSettingsImdb() *ImdbConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Imdb
}

func GetSettingsMedia(name string) *MediaTypeConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Media[name]
}

func GetSettingsMediaAll() *MediaConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return &currentSnapshot.cachetoml.Media
}

// GetSettingsGameAll returns the game groups ([[media.games]]).
func GetSettingsGameAll() []MediaTypeConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Media.Games
}

// GetSettingsGame returns a game group by its access name (game_<name>)
// or name; nil for an unknown one.
func GetSettingsGame(name string) *MediaTypeConfig {
	name = strings.TrimPrefix(name, GamePrefix)

	all := GetSettingsGameAll()
	for allIndex := range all {
		if strings.EqualFold(all[allIndex].Name, name) {
			return &all[allIndex]
		}
	}

	return nil
}

// GetSettingsComicAll returns the comic groups ([[media.comics]]).
func GetSettingsComicAll() []MediaTypeConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Media.Comics
}

// GetSettingsComic returns a comic group by its access name (comic_<name>)
// or name; nil for an unknown one.
func GetSettingsComic(name string) *MediaTypeConfig {
	name = strings.TrimPrefix(name, ComicPrefix)

	all := GetSettingsComicAll()
	for allIndex := range all {
		if strings.EqualFold(all[allIndex].Name, name) {
			return &all[allIndex]
		}
	}

	return nil
}

// GetSettingsPictureAll returns the picture groups ([[media.pictures]]).
func GetSettingsPictureAll() []MediaTypeConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Media.Pictures
}

// GetSettingsPicture returns a picture group by its access name
// (picture_<name>) or name; nil for an unknown one.
func GetSettingsPicture(name string) *MediaTypeConfig {
	name = strings.TrimPrefix(name, PicturePrefix)

	all := GetSettingsPictureAll()
	for allIndex := range all {
		if strings.EqualFold(all[allIndex].Name, name) {
			return &all[allIndex]
		}
	}

	return nil
}

// QualityChecks returns check_runtime and delete_wrong_language for an
// import from the import path into the library path: set on either path,
// they count.
func QualityChecks(importPath, libraryPath string) (checkRuntime, deleteWrongLanguage bool) {
	names := [...]string{importPath, libraryPath}
	for nameIndex := range names {
		name := names[nameIndex]
		if p := GetSettingsPath(name); p != nil {
			checkRuntime = checkRuntime || p.CheckRuntime
			deleteWrongLanguage = deleteWrongLanguage || p.DeleteWrongLanguage
		}
	}

	return checkRuntime, deleteWrongLanguage
}

func GetSettingsPath(name string) *PathsConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Path[name]
}

func GetSettingsPathAll() []PathsConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Paths
}

func GetSettingsDownloaderAll() []DownloaderConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Downloader
}

// GetSettingsConversionAll returns the conversion templates of the config.
func GetSettingsConversionAll() []ConversionTemplateConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Conversion
}

// GetSettingsBackupAll returns the backup targets.
func GetSettingsBackupAll() []BackupTargetConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Backup
}

// GetSettingsSiteAll returns the external sites.
func GetSettingsSiteAll() []SiteConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Sites
}

// GetSettingsExportAll returns the exports.
func GetSettingsExportAll() []ExportConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Export
}

func GetSettingsRegexAll() []RegexConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Regex
}

func GetSettingsQuality(name string) *QualityConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Quality[name]
}

func GetSettingsQualityAll() []QualityConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Quality
}

func GetSettingsQualityOk(name string) (*QualityConfig, bool) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil, false
	}

	val, ok := currentSnapshot.Quality[name]

	return val, ok
}

func GetSettingsQualityLen() int {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return 0
	}

	return len(currentSnapshot.Quality)
}

func GetSettingsScheduler(name string) *SchedulerConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Scheduler[name]
}

func GetSettingsSchedulerAll() []SchedulerConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Scheduler
}

func GetSettingsList(name string) *ListsConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.List[name]
}

func GetSettingsListAll() []ListsConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Lists
}

func GetSettingsMediaListAll() []string {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	retlists := make([]string, 0, 50)
	for _, cfg := range currentSnapshot.Media {
		if cfg == nil {
			continue
		}

		for listIndex := range cfg.Lists {
			if slices.Contains(retlists, cfg.Lists[listIndex].Name) {
				continue
			}

			retlists = append(retlists, cfg.Lists[listIndex].Name)
		}
	}

	return retlists
}

func TestSettingsList(name string) bool {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return false
	}

	_, ok := currentSnapshot.List[name]

	return ok
}

func GetSettingsIndexer(name string) *IndexersConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Indexer[name]
}

func GetSettingsIndexerAll() []IndexersConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Indexers
}

func GetSettingsNotification(name string) *NotificationConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Notification[name]
}

func GetSettingsNotificationAll() []NotificationConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.cachetoml.Notification
}

func RangeSettingsMedia(fn func(string, *MediaTypeConfig) error) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Media {
		if cfg == nil {
			continue
		}

		fn(key, cfg)
	}
}

func RangeSettingsMediaLists(media string, fn func(*MediaListsConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	// media is caller-supplied (e.g. a raw URL path segment in api/series.go's
	// job dispatcher) and not guaranteed to be a valid key - unlike every
	// other RangeSettingsX helper here, this one does a two-level lookup, so
	// a miss would nil-dereference on .Lists instead of just ranging zero times.
	cfg, ok := currentSnapshot.Media[media]
	if !ok || cfg == nil {
		return
	}

	items := cfg.Lists
	for itemIndex := range items {
		l := items[itemIndex]
		fn(&l)
	}
}

func RangeSettingsMediaBreak(fn func(string, *MediaTypeConfig) bool) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Media {
		if cfg == nil {
			continue
		}

		if fn(key, cfg) {
			break
		}
	}
}

func RangeSettingsQuality(fn func(string, *QualityConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Quality {
		fn(key, cfg)
	}
}

func RangeSettingsList(fn func(string, *ListsConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.List {
		fn(key, cfg)
	}
}

func RangeSettingsIndexer(fn func(string, *IndexersConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Indexer {
		fn(key, cfg)
	}
}

func RangeSettingsScheduler(fn func(string, *SchedulerConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Scheduler {
		fn(key, cfg)
	}
}

func RangeSettingsNotification(fn func(string, *NotificationConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Notification {
		fn(key, cfg)
	}
}

func RangeSettingsPath(fn func(string, *PathsConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Path {
		fn(key, cfg)
	}
}

func RangeSettingsRegex(fn func(string, *RegexConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Regex {
		fn(key, cfg)
	}
}

// defaultMusicMetaSourcePriority is used when MusicMetaSourcePriority is empty.
var defaultMusicMetaSourcePriority = []string{
	"musicbrainz",
	"acoustid",
	"lastfm",
	"discogs",
	"deezer",
	"theaudiodb",
	"itunes",
}

// GetMusicMetaSourcePriority returns the ordered list of music metadata providers to use.
// When MusicMetaSourcePriority is empty all providers are returned in the default order.
// Providers that require an API key ("acoustid", "lastfm") are excluded when their key
// is not configured, regardless of their position in the list.
// "musicbrainz" and "discogs" have no key requirement and are never auto-excluded.
func GetMusicMetaSourcePriority() []string {
	cfg := GetSettingsGeneral()
	if cfg == nil {
		return defaultMusicMetaSourcePriority
	}

	base := cfg.MusicMetaSourcePriority
	if len(base) == 0 {
		base = defaultMusicMetaSourcePriority
	}

	// Only filter providers whose required credentials are absent.
	// "musicbrainz" and "discogs" are unconditional — no key needed.
	out := make([]string, 0, len(base))
	for baseIndex := range base {
		p := base[baseIndex]
		switch p {
		case "acoustid":
			if cfg.AcoustIDAPIKey == "" {
				continue
			}

		case "lastfm":
			if cfg.LastFMAPIKey == "" {
				continue
			}
		}

		out = append(out, p)
	}

	return out
}

// defaultAudiobookMetaSources is used when AudiobookMetaSourcePriority is
// empty: Audible's description first, as before the setting existed.
var defaultAudiobookMetaSources = []string{"audible", "audnex", "openlibrary"}

// AudiobookMetaSources is audiobook_meta_source_priority: the sources besides
// Audible's own lookup (which always runs: it identifies the book), and the
// order their descriptions are preferred in. Unknown names are dropped;
// empty means the default.
func AudiobookMetaSources() []string {
	cfg := GetSettingsGeneral()
	if cfg == nil || len(cfg.AudiobookMetaSourcePriority) == 0 {
		return defaultAudiobookMetaSources
	}

	out := make([]string, 0, len(cfg.AudiobookMetaSourcePriority))
	items := cfg.AudiobookMetaSourcePriority

	for itemIndex := range items {
		s := items[itemIndex]

		s = strings.ToLower(strings.TrimSpace(s))

		if slices.Contains(defaultAudiobookMetaSources, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	if len(out) == 0 {
		return defaultAudiobookMetaSources
	}

	return out
}

// AudiobookMetaSourceOn reports whether an audiobook source (audnex,
// openlibrary) is in audiobook_meta_source_priority.
func AudiobookMetaSourceOn(source string) bool {
	return slices.Contains(AudiobookMetaSources(), source)
}

// GetMusicSourcePenalty returns the configured distance penalty for a metadata provider.
// Returns 0 if no penalty is configured for the given source.
func GetMusicSourcePenalty(source string) float64 {
	if source == "" {
		return 0
	}

	cfg := GetSettingsGeneral()
	if cfg == nil || len(cfg.MusicMetaSourcePenalties) == 0 {
		return 0
	}

	return cfg.MusicMetaSourcePenalties[source]
}

// GetSettingsDownloader returns the downloader config named name, or nil.
func GetSettingsDownloader(name string) *DownloaderConfig {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return nil
	}

	return currentSnapshot.Downloader[name]
}

func RangeSettingsDownloader(fn func(string, *DownloaderConfig)) {
	currentSnapshot := getCurrentConfig()
	if currentSnapshot == nil {
		return
	}

	for key, cfg := range currentSnapshot.Downloader {
		fn(key, cfg)
	}
}

// FfprobeExecutable is the ffprobe the app runs: ffprobe_path is the folder
// that holds it, or the program itself; empty means ffprobe from the PATH.
// Every caller uses it, so a changed path applies without a restart.
func FfprobeExecutable() string {
	name := "ffprobe"
	if runtime.GOOS == "windows" {
		name = logger.JoinStrings(name, ".exe")
	}

	g := GetSettingsGeneral()
	if g == nil || g.FfprobePath == "" {
		return name
	}

	if st, err := os.Stat(g.FfprobePath); err == nil && !st.IsDir() {
		return g.FfprobePath
	}

	return filepath.Join(g.FfprobePath, name)
}

// WantsSystem reports whether wanted games of the game system may be added
// and searched with this quality profile (no wanted_system: all).
func (q *QualityConfig) WantsSystem(system string) bool {
	return q != nil && (len(q.WantedSystem) == 0 ||
		slices.ContainsFunc(q.WantedSystem, func(s string) bool { return strings.EqualFold(s, system) }))
}

// Modes are the path's set_chmod and set_chmod_folder; a mode that isn't
// set (or not 3 or 4 octal digits) is 0: the caller keeps its default.
func (p *PathsConfig) Modes() (file, folder fs.FileMode) {
	if p == nil {
		return 0, 0
	}

	mode := func(s string) fs.FileMode {
		if l := len(s); l != 3 && l != 4 {
			return 0
		}

		return logger.StringToFileMode(s)
	}

	return mode(p.SetChmod), mode(p.SetChmodFolder)
}

// PathOf is the path of the group's folder (data or data_import) that
// holds file, the deepest one when they nest; nil when none does.
func (c *MediaTypeConfig) PathOf(file string) *PathsConfig {
	var (
		best *PathsConfig
		n    int
	)

	file = filepath.Clean(file)

	check := func(p *PathsConfig) {
		if p == nil || p.Path == "" {
			return
		}

		dir := filepath.Clean(p.Path)
		if (file == dir || strings.HasPrefix(file, logger.JoinStrings(dir, string(filepath.Separator)))) &&
			len(dir) > n {
			best, n = p, len(dir)
		}
	}

	for dataIndex := range c.Data {
		check(c.Data[dataIndex].CfgPath)
	}

	for dataImportIndex := range c.DataImport {
		check(c.DataImport[dataImportIndex].CfgPath)
	}

	return best
}
