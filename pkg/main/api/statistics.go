package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
)

var serverStartTime = time.Now()

// Statistics data structures

// MovieStatistics contains movie-related statistics.
type MovieStatistics struct {
	TotalMovies      int            `json:"total_movies"`
	AvailableMovies  int            `json:"available_movies"`
	MissingMovies    int            `json:"missing_movies"`
	QualityReached   int            `json:"quality_reached"`
	UpgradeAvailable int            `json:"upgrade_available"`
	ByQuality        map[string]int `json:"by_quality"`
	ByList           map[string]int `json:"by_list"`
	TotalSizeBytes   int64          `json:"total_size_bytes"`
}

// SeriesStatistics contains series-related statistics.
type SeriesStatistics struct {
	TotalSeries       int            `json:"total_series"`
	AvailableSeries   int            `json:"available_series"`
	MissingSeries     int            `json:"missing_series"`
	TotalEpisodes     int            `json:"total_episodes"`
	AvailableEpisodes int            `json:"available_episodes"`
	MissingEpisodes   int            `json:"missing_episodes"`
	QualityReached    int            `json:"quality_reached"`
	UpgradeAvailable  int            `json:"upgrade_available"`
	ByQuality         map[string]int `json:"by_quality"`
	ByList            map[string]int `json:"by_list"`
	TotalSizeBytes    int64          `json:"total_size_bytes"`
	TotalSeasons      int            `json:"total_seasons"`
}

// StorageStatistics contains storage-related statistics.
type StorageStatistics struct {
	TotalPaths     int                      `json:"total_paths"`
	ByPath         map[string]PathStatistic `json:"by_path"`
	TotalFileCount int64                    `json:"total_file_count"`
	// Partial is set when at least one path walk hit the scan's time limit,
	// so the counts are lower bounds.
	Partial bool `json:"partial,omitempty"`
	// ScannedAt is when the scan finished (zero: never scanned since the
	// start); Took how long it ran.
	ScannedAt time.Time     `json:"scanned_at,omitzero"`
	Took      time.Duration `json:"took_ns,omitempty"`
	// Scanning is set while a scan runs; ScannedFiles counts its media
	// files so far.
	Scanning     bool  `json:"scanning,omitempty"`
	ScannedFiles int64 `json:"scanned_files,omitempty"`
}

// PathStatistic contains statistics for a single storage path.
type PathStatistic struct {
	Path        string `json:"path"`
	FileCount   int64  `json:"file_count"`
	FolderCount int64  `json:"folder_count"`
	TotalSize   int64  `json:"total_size"`
	Partial     bool   `json:"partial,omitempty"`
	// Error is why the path couldn't be walked (missing, no access);
	// Unreadable counts the entries below it that couldn't be read.
	Error      string `json:"error,omitempty"`
	Unreadable int64  `json:"unreadable,omitempty"`
}

// HTTPStatistics contains HTTP client statistics.
type HTTPStatistics struct {
	TotalClients  int                    `json:"total_clients"`
	ClientStats   map[string]ClientStats `json:"client_stats"`
	TotalRequests int64                  `json:"total_requests"`
	SuccessRate   float64                `json:"success_rate"`
}

// ProviderStatistics contains provider statistics (reused for metadata, notification, downloader).
type ProviderStatistics struct {
	TotalProviders int                    `json:"total_providers"`
	ProviderStats  map[string]ClientStats `json:"provider_stats"`
	TotalRequests  int64                  `json:"total_requests"`
	SuccessRate    float64                `json:"success_rate"`
}

// ClientStats contains per-client HTTP statistics.
type ClientStats struct {
	Name                string    `json:"name"`
	Requests1h          int64     `json:"requests_1h"`
	Requests24h         int64     `json:"requests_24h"`
	RequestsTotal       int64     `json:"requests_total"`
	AvgResponseTimeMs   float64   `json:"avg_response_time_ms"`
	LastRequestAt       time.Time `json:"last_request_at"`
	LastErrorAt         time.Time `json:"last_error_at"`
	LastErrorMessage    string    `json:"last_error_message"`
	NextAvailableAt     time.Time `json:"next_available_at"`
	SuccessCount        int64     `json:"success_count"`
	FailureCount        int64     `json:"failure_count"`
	CircuitBreakerState string    `json:"circuit_breaker_state"`
}

// SystemStatistics contains system performance statistics.
type SystemStatistics struct {
	GOOS          string    `json:"goos"`
	GOARCH        string    `json:"goarch"`
	NumCPU        int       `json:"num_cpu"`
	NumGoroutine  int       `json:"num_goroutine"`
	GoRoutines    int       `json:"go_routines"` // Alias for JavaScript compatibility
	UptimeSeconds int64     `json:"uptime_seconds"`
	MemoryAllocMB float64   `json:"memory_alloc_mb"`
	MemorySysMB   float64   `json:"memory_sys_mb"`
	GCCount       uint32    `json:"gc_count"`
	LastGCTime    time.Time `json:"last_gc_time"`
}

// OverallStatistics aggregates all statistics.
type OverallStatistics struct {
	Movies     MovieStatistics   `json:"movies"`
	Series     SeriesStatistics  `json:"series"`
	Music      MediaLibraryStats `json:"music"`
	Books      MediaLibraryStats `json:"books"`
	Comics     MediaLibraryStats `json:"comics"`
	Audiobooks MediaLibraryStats `json:"audiobooks"`
	Storage    StorageStatistics `json:"storage"`
	HTTP       HTTPStatistics    `json:"http"`
	Workers    worker.Stats      `json:"workers"`
	System     SystemStatistics  `json:"system"`
}

// Statistics collection functions

// getMovieStatistics retrieves movie statistics from the database.
func getMovieStatistics(_ context.Context) (MovieStatistics, error) {
	stats := MovieStatistics{
		ByQuality: make(map[string]int),
		ByList:    make(map[string]int),
	}

	// Total movies
	stats.TotalMovies = int(
		database.Getdatarow[uint](false, "SELECT COUNT(*) FROM movies"),
	)

	// Available movies (with files)
	stats.AvailableMovies = int(
		database.Getdatarow[uint](false,
			`SELECT COUNT(DISTINCT m.id) FROM movies m
		INNER JOIN movie_files mf ON mf.movie_id = m.id`),
	)
	stats.MissingMovies = stats.TotalMovies - stats.AvailableMovies

	// Quality reached
	stats.QualityReached = int(
		database.Getdatarow[uint](false,
			"SELECT COUNT(*) FROM movies WHERE quality_reached = 1"),
	)

	// Upgrade available
	stats.UpgradeAvailable = int(
		database.Getdatarow[uint](false,
			"SELECT COUNT(*) FROM movies WHERE quality_reached = 0 AND missing = 0"),
	)

	// Movies by quality profile
	qualityData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		`SELECT mf.quality_profile, COUNT(*) as count
		FROM movie_files mf
		WHERE mf.quality_profile IS NOT NULL AND mf.quality_profile != ''
		GROUP BY mf.quality_profile
		ORDER BY count DESC`)
	for qualityDataIndex := range qualityData {
		q := qualityData[qualityDataIndex]
		if q.Str != "" {
			stats.ByQuality[q.Str] = int(
				q.Num,
			)
		}
	}

	// Movies by list
	listData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		`SELECT listname, COUNT(*) as count
		FROM movies
		WHERE listname IS NOT NULL AND listname != ''
		GROUP BY listname
		ORDER BY count DESC`)
	for listDataIndex := range listData {
		l := listData[listDataIndex]
		if l.Str != "" {
			stats.ByList[l.Str] = int(l.Num)
		}
	}

	// Total storage size - removed: size column doesn't exist in movie_files table
	stats.TotalSizeBytes = 0

	return stats, nil
}

// getSeriesStatistics retrieves series statistics from the database.
func getSeriesStatistics(_ context.Context) (SeriesStatistics, error) {
	stats := SeriesStatistics{
		ByQuality: make(map[string]int),
		ByList:    make(map[string]int),
	}

	// Total series
	stats.TotalSeries = int(
		database.Getdatarow[uint](false, "SELECT COUNT(*) FROM series"),
	)

	// Available series (with at least one episode file)
	stats.AvailableSeries = int(
		database.Getdatarow[uint](false,
			`SELECT COUNT(DISTINCT s.id) FROM series s
		INNER JOIN serie_episodes se ON se.serie_id = s.id
		INNER JOIN serie_episode_files sef ON sef.serie_episode_id = se.id`),
	)
	stats.MissingSeries = stats.TotalSeries - stats.AvailableSeries

	// Total episodes
	stats.TotalEpisodes = int(
		database.Getdatarow[uint](false, "SELECT COUNT(*) FROM serie_episodes"),
	)

	// Available episodes (with files)
	stats.AvailableEpisodes = int(
		database.Getdatarow[uint](false,
			`SELECT COUNT(DISTINCT se.id) FROM serie_episodes se
		INNER JOIN serie_episode_files sef ON sef.serie_episode_id = se.id`),
	)
	stats.MissingEpisodes = stats.TotalEpisodes - stats.AvailableEpisodes

	// Quality reached
	stats.QualityReached = int(
		database.Getdatarow[uint](false,
			"SELECT COUNT(*) FROM serie_episodes WHERE quality_reached = 1"),
	)

	// Upgrade available
	stats.UpgradeAvailable = int(
		database.Getdatarow[uint](false,
			"SELECT COUNT(*) FROM serie_episodes WHERE quality_reached = 0 AND missing = 0"),
	)

	// Episodes by quality profile
	qualityData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		`SELECT sef.quality_profile, COUNT(*) as count
		FROM serie_episode_files sef
		WHERE sef.quality_profile IS NOT NULL AND sef.quality_profile != ''
		GROUP BY sef.quality_profile
		ORDER BY count DESC`)
	for qualityDataIndex := range qualityData {
		q := qualityData[qualityDataIndex]
		if q.Str != "" {
			stats.ByQuality[q.Str] = int(
				q.Num,
			)
		}
	}

	// Series by list
	listData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		`SELECT listname, COUNT(*) as count
		FROM series
		WHERE listname IS NOT NULL AND listname != ''
		GROUP BY listname
		ORDER BY count DESC`)
	for listDataIndex := range listData {
		l := listData[listDataIndex]
		if l.Str != "" {
			stats.ByList[l.Str] = int(l.Num)
		}
	}

	// Total storage size - removed: size column doesn't exist in serie_episode_files table
	stats.TotalSizeBytes = 0

	// Total seasons
	stats.TotalSeasons = int(
		database.Getdatarow[uint](false,
			`SELECT COUNT(DISTINCT identifier) FROM dbserie_episodes
		WHERE identifier != '' AND identifier IS NOT NULL`),
	)

	return stats, nil
}

// MediaLibraryStats is a generic library breakdown shared by music, books and
// audiobooks (which all have the same total/available/missing/quality shape).
type MediaLibraryStats struct {
	Total            int            `json:"total"`
	Available        int            `json:"available"`
	Missing          int            `json:"missing"`
	QualityReached   int            `json:"quality_reached"`
	UpgradeAvailable int            `json:"upgrade_available"`
	ByQuality        map[string]int `json:"by_quality"`
	ByList           map[string]int `json:"by_list"`
}

// getLibraryStatistics computes a generic media-library breakdown. table is the
// list table (e.g. "albums"), fileTable its files table (e.g. "album_files") and
// fk the foreign-key column on the files table (e.g. "album_id"). Identifiers are
// internal constants, never user input.
func getLibraryStatistics(table, fileTable, fk string) MediaLibraryStats {
	stats := MediaLibraryStats{
		ByQuality: make(map[string]int),
		ByList:    make(map[string]int),
	}

	stats.Total = int(database.Getdatarow[uint](false,
		fmt.Sprintf("SELECT COUNT(*) FROM %s", table)))

	stats.Available = int(database.Getdatarow[uint](false,
		fmt.Sprintf(
			"SELECT COUNT(DISTINCT t.id) FROM %s t INNER JOIN %s f ON f.%s = t.id",
			table, fileTable, fk,
		)))
	stats.Missing = stats.Total - stats.Available

	stats.QualityReached = int(database.Getdatarow[uint](false,
		fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE quality_reached = 1", table)))

	stats.UpgradeAvailable = int(database.Getdatarow[uint](false,
		fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE quality_reached = 0 AND missing = 0", table)))

	qualityData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		fmt.Sprintf(
			`SELECT quality_profile, COUNT(*) as count FROM %s
			WHERE quality_profile IS NOT NULL AND quality_profile != ''
			GROUP BY quality_profile ORDER BY count DESC`, table))
	for qualityDataIndex := range qualityData {
		q := qualityData[qualityDataIndex]
		if q.Str != "" {
			stats.ByQuality[q.Str] = int(q.Num)
		}
	}

	listData := database.GetrowsN[database.DbstaticOneStringOneUInt](false, 0,
		fmt.Sprintf(
			`SELECT listname, COUNT(*) as count FROM %s
			WHERE listname IS NOT NULL AND listname != ''
			GROUP BY listname ORDER BY count DESC`, table))
	for listDataIndex := range listData {
		l := listData[listDataIndex]
		if l.Str != "" {
			stats.ByList[l.Str] = int(l.Num)
		}
	}

	return stats
}

// getMusicStatistics returns album library statistics.
func getMusicStatistics() MediaLibraryStats {
	return getLibraryStatistics("albums", "album_files", "album_id")
}

// getBookStatistics returns book library statistics.
func getBookStatistics() MediaLibraryStats {
	return getLibraryStatistics("books", "book_files", "book_id")
}

// getComicStatistics returns comic library statistics.
func getComicStatistics() MediaLibraryStats {
	return getLibraryStatistics("comics", "comic_files", "comic_id")
}

// getAudiobookStatistics returns audiobook library statistics.
func getAudiobookStatistics() MediaLibraryStats {
	return getLibraryStatistics("audiobooks", "audiobook_files", "audiobook_id")
}

// mediaTypeConfigured reports whether any media group of the given kind
// ("music", "book", "audiobook") is configured, so the dashboard can hide
// unused library types.
func mediaTypeConfigured(kind string) bool {
	allMedia := config.GetSettingsMediaAll()
	if allMedia == nil {
		return false
	}

	switch kind {
	case "music":
		return len(allMedia.Music) > 0
	case "book":
		return len(allMedia.Books) > 0
	case "comic":
		return len(allMedia.Comics) > 0
	case "audiobook":
		return len(allMedia.AudioBooks) > 0
	}

	return false
}

// The storage statistics walk every configured media folder, which on a
// large library over network shares takes minutes. So they never run inside
// a request: a scan starts on demand (the Scan button, or the JSON API when
// the last one is too old) and runs in the background; the requests answer
// with the last finished scan and the progress of a running one.
//
// Each unique path is walked concurrently, so one very large path doesn't
// take the time of the others.

// storageScanTimeout ends a scan that hangs (a dead mount); its counts are
// then partial.
const storageScanTimeout = 30 * time.Minute

// storageScanMaxAge is how old the last scan may be before the JSON API
// starts a new one.
const storageScanMaxAge = time.Hour

var storageScan struct {
	mu      sync.Mutex
	running bool
	last    StorageStatistics // the last finished scan
	files   atomic.Int64      // media files the running scan counted
}

// startStorageScan starts a scan unless one runs; it reports whether it
// started one.
func startStorageScan() bool {
	storageScan.mu.Lock()
	defer storageScan.mu.Unlock()

	if storageScan.running {
		return false
	}

	storageScan.running = true
	storageScan.files.Store(0)

	go func() {
		defer logger.HandlePanic()

		start := time.Now()

		ctx, cancel := context.WithTimeout(context.Background(), storageScanTimeout)
		defer cancel()

		stats := collectStorageStatistics(ctx, &storageScan.files)

		stats.ScannedAt, stats.Took = time.Now(), time.Since(start).Round(time.Second)

		storageScan.mu.Lock()

		storageScan.last, storageScan.running = stats, false
		storageScan.mu.Unlock()
	}()

	return true
}

// storageStatus is the last finished scan, with the progress of a running
// one.
func storageStatus() StorageStatistics {
	storageScan.mu.Lock()
	defer storageScan.mu.Unlock()

	stats := storageScan.last
	if storageScan.running {
		stats.Scanning, stats.ScannedFiles = true, storageScan.files.Load()
	}

	return stats
}

// getStorageStatistics is the last scan for the JSON API, starting a new one
// when there is none or it is older than storageScanMaxAge.
func getStorageStatistics() StorageStatistics {
	if st := storageStatus(); st.ScannedAt.IsZero() ||
		time.Since(st.ScannedAt) > storageScanMaxAge {
		startStorageScan()
	}

	return storageStatus()
}

func collectStorageStatistics(ctx context.Context, progress *atomic.Int64) StorageStatistics {
	stats := StorageStatistics{
		ByPath: make(map[string]PathStatistic),
	}

	type pathJob struct {
		key       string
		path      string
		mediaType uint
	}

	var jobs []pathJob

	// Track unique paths to avoid duplicates.
	processedPaths := make(map[string]bool)

	addPath := func(key, path string, mediaType uint) {
		if path == "" || processedPaths[path] {
			return
		}

		processedPaths[path] = true
		jobs = append(jobs, pathJob{key: key, path: path, mediaType: mediaType})
	}

	config.RangeSettingsMedia(func(mediaName string, mediaConfig *config.MediaTypeConfig) error {
		dataConfigs := mediaConfig.Data
		for dataConfigIndex := range dataConfigs {
			dataConfig := dataConfigs[dataConfigIndex]
			if dataConfig.CfgPath == nil {
				continue
			}

			addPath(
				logger.JoinStrings(mediaName, " (", dataConfig.CfgPath.Name, ")"),
				dataConfig.CfgPath.Path,
				mediaConfig.IsType,
			)
		}

		importConfigs := mediaConfig.DataImport
		for importConfigIndex := range importConfigs {
			importConfig := importConfigs[importConfigIndex]
			if importConfig.CfgPath == nil {
				continue
			}

			addPath(
				logger.JoinStrings(mediaName, " Import (", importConfig.CfgPath.Name, ")"),
				importConfig.CfgPath.Path,
				mediaConfig.IsType,
			)
		}

		return nil
	})

	jobs = dropNestedPathJobs(jobs, func(j pathJob) (string, uint) { return j.path, j.mediaType })

	// Walk every path concurrently; each is independent filesystem I/O.
	results := make([]PathStatistic, len(jobs))

	var wg sync.WaitGroup

	for jobIndex := range jobs {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()
			defer logger.HandlePanic()

			results[i] = walkPath(ctx, jobs[i].path, jobs[i].mediaType, progress)
		}(jobIndex)
	}

	wg.Wait()

	for jobIndex2 := range jobs {
		ps := results[jobIndex2]
		if ps.Partial {
			stats.Partial = true
		}

		// Paths that failed stay in, with the reason.
		stats.ByPath[jobs[jobIndex2].key] = ps

		stats.TotalFileCount += ps.FileCount
		stats.TotalPaths++
	}

	return stats
}

// dropNestedPathJobs removes jobs whose path lies inside another job's path
// of the same media type, so overlapping configured paths aren't walked and
// counted twice.
func dropNestedPathJobs[T any](jobs []T, key func(T) (string, uint)) []T {
	out := jobs[:0:0]

	for jobIndex := range jobs {
		pi, ti := key(jobs[jobIndex])
		nested := false

		for jobIndex2 := range jobs {
			if jobIndex == jobIndex2 {
				continue
			}

			pj, tj := key(jobs[jobIndex2])
			if tj != ti || filepath.Clean(pj) == filepath.Clean(pi) {
				continue
			}

			if pathWithinAny(filepath.Clean(pi), []string{filepath.Clean(pj)}) {
				nested = true
				break
			}
		}

		if !nested {
			out = append(out, jobs[jobIndex])
		}
	}

	return out
}

// walkPath walks a filesystem path and returns statistics, counting files that
// match the media type stored at that path (video, audio, audiobook or ebook);
// progress counts them as they're found.
func walkPath(
	ctx context.Context,
	rootPath string,
	mediaType uint,
	progress *atomic.Int64,
) PathStatistic {
	stat := PathStatistic{
		Path: rootPath,
	}

	if _, err := os.Stat(rootPath); err != nil {
		stat.Error = err.Error()
		if errors.Is(err, fs.ErrNotExist) {
			stat.Error = "folder not found"
		}

		return stat
	}

	// Walk the directory tree
	err := filepath.WalkDir(rootPath, func(path string, d fs.DirEntry, err error) error {
		// Check context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if err != nil {
			stat.Unreadable++

			logger.Logtype(logger.StatusDebug, 3).
				Str("path", path).
				Err(err).
				Msg("Error accessing path during storage stats")

			return nil
		}

		if d.IsDir() {
			stat.FolderCount++
		} else {
			// Count media files appropriate for this path's media type.
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if isMediaFileForType(ext, mediaType) {
				stat.FileCount++

				progress.Add(1)

				if info, err := d.Info(); err == nil {
					stat.TotalSize += info.Size()
				}
			}
		}

		return nil
	})

	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		stat.Partial = true
	} else if err != nil {
		stat.Error = err.Error()
		logger.Logtype(logger.StatusError, 1).
			Str("path", rootPath).
			Err(err).
			Msg("Failed to walk storage path")
	}

	return stat
}

// Media file extension sets used by the storage walker, keyed by file extension
// (lowercase, including the leading dot).
var (
	videoExtensions = map[string]bool{
		".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".mov": true,
		".wmv": true, ".flv": true, ".webm": true, ".mpg": true, ".mpeg": true,
		".m2ts": true, ".ts": true, ".vob": true, ".3gp": true, ".divx": true,
		".xvid": true, ".ogv": true,
	}
	audioExtensions = map[string]bool{
		".mp3": true, ".flac": true, ".m4a": true, ".aac": true, ".ogg": true,
		".opus": true, ".wav": true, ".wma": true, ".alac": true, ".aiff": true,
		".aif": true, ".ape": true, ".wv": true, ".dsf": true, ".dff": true,
		".mka": true,
	}
	audiobookExtensions = map[string]bool{
		".m4b": true, ".mp3": true, ".m4a": true, ".aax": true, ".aa": true,
		".ogg": true, ".opus": true, ".flac": true,
	}
	bookExtensions = map[string]bool{
		".epub": true, ".mobi": true, ".azw": true, ".azw3": true, ".azw4": true,
		".pdf": true, ".cbz": true, ".cbr": true, ".cb7": true, ".fb2": true,
		".djvu": true, ".txt": true, ".lit": true, ".pdb": true, ".rtf": true,
		".kepub": true,
	}
)

// isMediaFileForType reports whether ext is a relevant media file for the given
// media type. Unknown/custom types accept any known media extension so nothing is
// missed.
func isMediaFileForType(ext string, mediaType uint) bool {
	switch mediaType {
	case config.MediaTypeMovie, config.MediaTypeSeries:
		return videoExtensions[ext] || parser_v2.IsVideoExtension(ext)
	case config.MediaTypeMusic:
		return audioExtensions[ext] || parser_v2.IsAudioExtension(ext)
	case config.MediaTypeAudiobook:
		return audiobookExtensions[ext]
	case config.MediaTypeBook:
		return bookExtensions[ext] || parser_v2.IsBookExtension(ext)
	case config.MediaTypeComic:
		return bookExtensions[ext]
	case config.MediaTypePicture:
		_, ok := photos.Extensions[ext]
		return ok

	default:
		_, picture := photos.Extensions[ext]
		return picture || videoExtensions[ext] || audioExtensions[ext] ||
			audiobookExtensions[ext] || bookExtensions[ext] ||
			parser_v2.IsVideoExtension(
				ext,
			) || parser_v2.IsAudioExtension(ext) || parser_v2.IsBookExtension(ext)
	}
}

// getHTTPStatistics retrieves HTTP client statistics.
func getHTTPStatistics() HTTPStatistics {
	stats := HTTPStatistics{
		ClientStats: make(map[string]ClientStats),
	}

	// Get all indexer clients
	allIndexers := providers.GetAllIndexers()

	stats.TotalClients = len(allIndexers)

	var totalSuccess, totalFailure int64

	for name, provider := range allIndexers {
		clientStats := provider.GetStats()
		cs := ClientStats{
			Name:                name,
			Requests1h:          clientStats.Requests1h,
			Requests24h:         clientStats.Requests24h,
			RequestsTotal:       clientStats.RequestsTotal,
			AvgResponseTimeMs:   float64(clientStats.AvgResponseTimeMs),
			LastRequestAt:       clientStats.LastRequestAt,
			LastErrorAt:         clientStats.LastErrorAt,
			LastErrorMessage:    clientStats.LastErrorMessage,
			NextAvailableAt:     clientStats.NextAvailableAt,
			SuccessCount:        clientStats.SuccessCount,
			FailureCount:        clientStats.FailureCount,
			CircuitBreakerState: clientStats.CircuitBreakerState,
		}

		stats.ClientStats[name] = cs

		stats.TotalRequests += clientStats.RequestsTotal
		totalSuccess += clientStats.SuccessCount
		totalFailure += clientStats.FailureCount
	}

	// Calculate overall success rate
	if totalSuccess+totalFailure > 0 {
		stats.SuccessRate = float64(totalSuccess) / float64(totalSuccess+totalFailure) * 100
	}

	return stats
}

// getMetadataProviderStatistics retrieves metadata provider statistics.
func getMetadataProviderStatistics() ProviderStatistics {
	stats := ProviderStatistics{
		ProviderStats: make(map[string]ClientStats),
	}

	allProviders := providers.GetAllMetadataProviders()

	stats.TotalProviders = len(allProviders)

	var totalSuccess, totalFailure int64

	for name, provider := range allProviders {
		// Each metadata provider has a BaseClient field, use reflection or type assertion
		// to get stats. They embed *base.BaseClient
		var baseStats base.ClientStats

		switch p := provider.(type) {
		case interface{ GetStats() base.ClientStats }:
			baseStats = p.GetStats()
		default:
			continue
		}

		cs := ClientStats{
			Name:                name,
			Requests1h:          baseStats.Requests1h,
			Requests24h:         baseStats.Requests24h,
			RequestsTotal:       baseStats.RequestsTotal,
			AvgResponseTimeMs:   float64(baseStats.AvgResponseTimeMs),
			LastRequestAt:       baseStats.LastRequestAt,
			LastErrorAt:         baseStats.LastErrorAt,
			LastErrorMessage:    baseStats.LastErrorMessage,
			NextAvailableAt:     baseStats.NextAvailableAt,
			SuccessCount:        baseStats.SuccessCount,
			FailureCount:        baseStats.FailureCount,
			CircuitBreakerState: baseStats.CircuitBreakerState,
		}

		stats.ProviderStats[name] = cs

		stats.TotalRequests += baseStats.RequestsTotal
		totalSuccess += baseStats.SuccessCount
		totalFailure += baseStats.FailureCount
	}

	// Calculate overall success rate
	if totalSuccess+totalFailure > 0 {
		stats.SuccessRate = float64(totalSuccess) / float64(totalSuccess+totalFailure) * 100
	}

	return stats
}

// getNotificationProviderStatistics retrieves notification provider statistics.
func getNotificationProviderStatistics() ProviderStatistics {
	stats := ProviderStatistics{
		ProviderStats: make(map[string]ClientStats),
	}

	// Get the global client manager for notification providers
	manager, ok := apiexternal_v2.GetGlobalClientManager()
	if !ok {
		return stats
	}

	allProviders := manager.GetAllNotificationProviders()

	stats.TotalProviders = len(allProviders)

	var totalSuccess, totalFailure int64

	for name, provider := range allProviders {
		// Notification providers embed *base.BaseClient
		var baseStats base.ClientStats

		switch p := provider.(type) {
		case interface{ GetStats() base.ClientStats }:
			baseStats = p.GetStats()
		default:
			continue
		}

		cs := ClientStats{
			Name:                name,
			Requests1h:          baseStats.Requests1h,
			Requests24h:         baseStats.Requests24h,
			RequestsTotal:       baseStats.RequestsTotal,
			AvgResponseTimeMs:   float64(baseStats.AvgResponseTimeMs),
			LastRequestAt:       baseStats.LastRequestAt,
			LastErrorAt:         baseStats.LastErrorAt,
			LastErrorMessage:    baseStats.LastErrorMessage,
			NextAvailableAt:     baseStats.NextAvailableAt,
			SuccessCount:        baseStats.SuccessCount,
			FailureCount:        baseStats.FailureCount,
			CircuitBreakerState: baseStats.CircuitBreakerState,
		}

		stats.ProviderStats[name] = cs

		stats.TotalRequests += baseStats.RequestsTotal
		totalSuccess += baseStats.SuccessCount
		totalFailure += baseStats.FailureCount
	}

	// Calculate overall success rate
	if totalSuccess+totalFailure > 0 {
		stats.SuccessRate = float64(totalSuccess) / float64(totalSuccess+totalFailure) * 100
	}

	return stats
}

// getDownloadProviderStatistics retrieves download provider statistics.
func getDownloadProviderStatistics() ProviderStatistics {
	stats := ProviderStatistics{
		ProviderStats: make(map[string]ClientStats),
	}

	allProviders := providers.GetAllDownloadProviders()

	stats.TotalProviders = len(allProviders)

	var totalSuccess, totalFailure int64

	for name, provider := range allProviders {
		// Download providers embed *base.BaseClient
		var baseStats base.ClientStats

		switch p := provider.(type) {
		case interface{ GetStats() base.ClientStats }:
			baseStats = p.GetStats()
		default:
			continue
		}

		cs := ClientStats{
			Name:                name,
			Requests1h:          baseStats.Requests1h,
			Requests24h:         baseStats.Requests24h,
			RequestsTotal:       baseStats.RequestsTotal,
			AvgResponseTimeMs:   float64(baseStats.AvgResponseTimeMs),
			LastRequestAt:       baseStats.LastRequestAt,
			LastErrorAt:         baseStats.LastErrorAt,
			LastErrorMessage:    baseStats.LastErrorMessage,
			NextAvailableAt:     baseStats.NextAvailableAt,
			SuccessCount:        baseStats.SuccessCount,
			FailureCount:        baseStats.FailureCount,
			CircuitBreakerState: baseStats.CircuitBreakerState,
		}

		stats.ProviderStats[name] = cs

		stats.TotalRequests += baseStats.RequestsTotal
		totalSuccess += baseStats.SuccessCount
		totalFailure += baseStats.FailureCount
	}

	// Calculate overall success rate
	if totalSuccess+totalFailure > 0 {
		stats.SuccessRate = float64(totalSuccess) / float64(totalSuccess+totalFailure) * 100
	}

	return stats
}

// getSystemStatistics retrieves system performance statistics.
func getSystemStatistics() SystemStatistics {
	var mem runtime.MemStats

	runtime.ReadMemStats(&mem)

	var gc debug.GCStats

	debug.ReadGCStats(&gc)

	numGoroutines := runtime.NumGoroutine()
	uptimeSeconds := int64(time.Since(serverStartTime).Seconds())

	stats := SystemStatistics{
		GOOS:          runtime.GOOS,
		GOARCH:        runtime.GOARCH,
		NumCPU:        runtime.NumCPU(),
		NumGoroutine:  numGoroutines,
		GoRoutines:    numGoroutines,
		UptimeSeconds: uptimeSeconds,
		MemoryAllocMB: float64(mem.Alloc) / 1024 / 1024,
		MemorySysMB:   float64(mem.Sys) / 1024 / 1024,
		GCCount:       mem.NumGC,
	}

	if len(gc.PauseEnd) > 0 {
		stats.LastGCTime = gc.PauseEnd[0]
	}

	return stats
}

// gatherAllStatistics collects all statistics.
func gatherAllStatistics(ctx context.Context) (OverallStatistics, error) {
	var (
		overall OverallStatistics
		err     error
	)

	overall.Movies, err = getMovieStatistics(ctx)
	if err != nil {
		return overall, fmt.Errorf("failed to get movie statistics: %w", err)
	}

	overall.Series, err = getSeriesStatistics(ctx)
	if err != nil {
		return overall, fmt.Errorf("failed to get series statistics: %w", err)
	}

	overall.Music = getMusicStatistics()
	overall.Books = getBookStatistics()
	overall.Comics = getComicStatistics()
	overall.Audiobooks = getAudiobookStatistics()
	overall.Storage = getStorageStatistics()
	overall.HTTP = getHTTPStatistics()
	overall.Workers = worker.GetStats()
	overall.System = getSystemStatistics()

	return overall, nil
}

// API Handlers

// @Summary      All statistics
// @Description  Returns all statistics in one response: movies, series, music, books, audiobooks, storage, HTTP requests, workers and system. Gathered with a 30 second limit. Storage is the last scan of the media folders, which runs in the background: a new one starts when there is none or it is older than an hour, and scanning is set while it runs.
// @Tags         statistics
// @Produce      json
// @Param        apikey query string true "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  OverallStatistics  "Statistics"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      500  {object}  Jsonerror  "Query failed"
// @Router       /api/statistics [get].
func apiStatistics(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stats, err := gatherAllStatistics(requestCtx)
	if err != nil {
		logger.Logtype(logger.StatusError, 0).Err(err).Msg("Failed to gather statistics")
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	ctx.JSON(http.StatusOK, stats)
}

// webStatisticsData returns statistics data for the web admin interface (uses session auth).
func webStatisticsData(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stats, err := gatherAllStatistics(requestCtx)
	if err != nil {
		logger.Logtype(logger.StatusError, 1).Err(err).Msg("Failed to gather statistics")
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	ctx.JSON(http.StatusOK, stats)
}

// @Summary      Movie statistics
// @Description  Returns the movie library statistics: total, available and missing movies, quality reached, upgrades available, counts per quality and per list, and total size.
// @Tags         statistics
// @Produce      json
// @Param        apikey query string true "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  MovieStatistics  "Statistics"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      500  {object}  Jsonerror  "Query failed"
// @Router       /api/statistics/movies [get].
func apiMovieStatistics(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stats, err := getMovieStatistics(requestCtx)
	if err != nil {
		logger.Logtype(logger.StatusError, 0).Err(err).Msg("Failed to get movie statistics")
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	ctx.JSON(http.StatusOK, stats)
}

// @Summary      Series statistics
// @Description  Returns the series library statistics: series, seasons and episodes (total, available, missing), quality reached, upgrades available, counts per quality and per list, and total size.
// @Tags         statistics
// @Produce      json
// @Param        apikey query string true "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  SeriesStatistics  "Statistics"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      500  {object}  Jsonerror  "Query failed"
// @Router       /api/statistics/series [get].
func apiSeriesStatistics(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stats, err := getSeriesStatistics(requestCtx)
	if err != nil {
		logger.Logtype(logger.StatusError, 0).Err(err).Msg("Failed to get series statistics")
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	ctx.JSON(http.StatusOK, stats)
}

// @Summary      Worker statistics
// @Description  Returns the statistics of the worker pools (queued, running and finished jobs per pool).
// @Tags         statistics
// @Produce      json
// @Param        apikey query string true "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  worker.Stats  "Worker pool statistics"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/statistics/workers [get].
func apiWorkerStatistics(ctx *gin.Context) {
	stats := worker.GetStats()
	ctx.JSON(http.StatusOK, stats)
}

// Web-specific HTMX handlers for individual sections

func webStatisticsMovies(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stats, err := getMovieStatistics(requestCtx)
	if err != nil {
		ctx.String(
			http.StatusInternalServerError,
			`<div class="alert alert-danger">Error loading movie statistics: %s</div>`,
			err.Error(),
		)

		return
	}

	// Check if this is a summary card or detail section based on query param or header
	cardType := ctx.Query("type")
	if cardType == "" {
		cardType = ctx.GetHeader("HX-Card-Type")
	}

	var component gomponents.Node

	if cardType == "summary" {
		component = renderMovieCard(stats)
	} else {
		component = renderMovieDetails(stats)
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsSeries(ctx *gin.Context) {
	requestCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stats, err := getSeriesStatistics(requestCtx)
	if err != nil {
		ctx.String(
			http.StatusInternalServerError,
			`<div class="alert alert-danger">Error loading series statistics: %s</div>`,
			err.Error(),
		)

		return
	}

	cardType := ctx.Query("type")
	if cardType == "" {
		cardType = ctx.GetHeader("HX-Card-Type")
	}

	var component gomponents.Node

	if cardType == "summary" {
		component = renderSeriesCard(stats)
	} else {
		component = renderSeriesDetails(stats)
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

// statTypeParam resolves the summary/detail selector from query or HX header.
func statTypeParam(ctx *gin.Context) string {
	t := ctx.Query("type")
	if t == "" {
		t = ctx.GetHeader("HX-Card-Type")
	}

	return t
}

func webStatisticsMusic(ctx *gin.Context) {
	stats := getMusicStatistics()

	var component gomponents.Node

	if statTypeParam(ctx) == "summary" {
		component = renderLibraryCard(
			stats,
			"Total Albums",
			"fa-solid fa-compact-disc",
			"text-danger",
		)
	} else {
		component = renderLibraryDetails(stats,
			"card-header bg-danger text-white", "badge text-bg-danger",
			"fa-solid fa-compact-disc me-2", "Music Details")
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsComics(ctx *gin.Context) {
	stats := getComicStatistics()

	var component gomponents.Node

	if statTypeParam(ctx) == "summary" {
		component = renderLibraryCard(
			stats,
			"Total Comics",
			"fa-solid fa-book-open",
			"text-secondary",
		)
	} else {
		component = renderLibraryDetails(stats,
			"card-header bg-secondary text-white", "badge text-bg-secondary",
			"fa-solid fa-book-open me-2", "Comic Details")
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsBooks(ctx *gin.Context) {
	stats := getBookStatistics()

	var component gomponents.Node

	if statTypeParam(ctx) == "summary" {
		component = renderLibraryCard(stats, "Total Books", "fa-solid fa-book", "text-warning")
	} else {
		component = renderLibraryDetails(stats,
			"card-header bg-warning text-dark", "badge text-bg-warning",
			"fa-solid fa-book me-2", "Book Details")
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsAudiobooks(ctx *gin.Context) {
	stats := getAudiobookStatistics()

	var component gomponents.Node

	if statTypeParam(ctx) == "summary" {
		component = renderLibraryCard(
			stats,
			"Total Audiobooks",
			"fa-solid fa-headphones",
			"text-info",
		)
	} else {
		component = renderLibraryDetails(stats,
			"card-header bg-secondary text-white", "badge text-bg-secondary",
			"fa-solid fa-headphones me-2", "Audiobook Details")
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

// webStatisticsStorage shows the last storage scan (?type=summary the card,
// else the details); ?scan=1 starts a scan first, which the other part
// follows (the storageScan event).
func webStatisticsStorage(ctx *gin.Context) {
	if ctx.Query("scan") == "1" && startStorageScan() {
		ctx.Header("HX-Trigger", "storageScan")
	}

	stats := storageStatus()

	cardType := ctx.Query("type")
	if cardType == "" {
		cardType = ctx.GetHeader("HX-Card-Type")
	}

	var component gomponents.Node

	if cardType == "summary" {
		component = renderStorageCard(stats)
	} else {
		component = renderStorageDetails(stats)
	}

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsWorkers(ctx *gin.Context) {
	stats := worker.GetStats()
	component := renderWorkerPoolStats(stats)

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsHTTP(ctx *gin.Context) {
	stats := getHTTPStatistics()
	component := renderHTTPClientStats(stats)

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsMetadata(ctx *gin.Context) {
	stats := getMetadataProviderStatistics()
	component := renderProviderStats(stats, "Metadata Providers", "primary")

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsNotification(ctx *gin.Context) {
	stats := getNotificationProviderStatistics()
	component := renderProviderStats(stats, "Notification Providers", "info")

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsDownloader(ctx *gin.Context) {
	stats := getDownloadProviderStatistics()
	component := renderProviderStats(stats, "Downloader Providers", "success")

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}

func webStatisticsSystem(ctx *gin.Context) {
	stats := getSystemStatistics()
	component := renderSystemCard(stats)

	ctx.Header("Content-Type", "text/html; charset=utf-8")

	_ = component.Render(ctx.Writer)
}
