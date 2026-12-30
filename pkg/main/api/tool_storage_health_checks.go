package api

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// StorageHealthResults holds the results of storage health checks.
type StorageHealthResults struct {
	TotalPaths    int
	HealthyPaths  int
	WarningPaths  int
	CriticalPaths int
	ErrorPaths    int
	PathsDetails  []StoragePathInfo
	OverallStatus string
	CheckDuration time.Duration
}

// StoragePathInfo contains details about a storage path.
type StoragePathInfo struct {
	Path         string
	Exists       bool
	Accessible   bool
	FreeBytes    uint64
	TotalBytes   uint64
	FreePercent  float64
	Status       string // "healthy", "warning", "critical", "error"
	ErrorMessage string
	IOTest       IOTestResult
}

// IOTestResult contains I/O performance test results.
type IOTestResult struct {
	ReadTest  bool
	WriteTest bool
	ReadTime  time.Duration
	WriteTime time.Duration
	Error     string
}

// performStorageHealthCheck performs comprehensive storage health checks.
func performStorageHealthCheck(
	checkDiskSpace, checkPermissions, _, checkIOHealth bool,
	lowSpaceThreshold, criticalSpaceThreshold, slowIOThreshold float64,
) *StorageHealthResults {
	startTime := time.Now()

	results := &StorageHealthResults{
		PathsDetails: make([]StoragePathInfo, 0),
	}

	// Get configured media paths
	mediaPaths := getConfiguredMediaPaths()

	results.TotalPaths = len(mediaPaths)

	for mediaPathIndex := range mediaPaths {
		sp := mediaPaths[mediaPathIndex]
		mediaPath := sp.path
		low, critical := storageThresholds(sp.cfg, lowSpaceThreshold, criticalSpaceThreshold)

		pathInfo := StoragePathInfo{
			Path: mediaPath,
		}

		// Check if path exists and is accessible
		if stat, err := os.Stat(mediaPath); err != nil {
			pathInfo.Exists = false
			pathInfo.Accessible = false
			pathInfo.Status = "error"
			pathInfo.ErrorMessage = fmt.Sprintf("Path not accessible: %v", err)
		} else {
			pathInfo.Exists = true
			pathInfo.Accessible = stat.IsDir()

			if checkDiskSpace {
				// Get disk space information
				if freeBytes, totalBytes, err := getDiskUsage(mediaPath); err != nil {
					pathInfo.Status = "error"
					pathInfo.ErrorMessage = fmt.Sprintf("Failed to get disk usage: %v", err)
				} else if totalBytes == 0 {
					pathInfo.Status = "error"
					pathInfo.ErrorMessage = "Failed to get disk usage: filesystem reports zero size"
				} else {
					pathInfo.FreeBytes = freeBytes
					pathInfo.TotalBytes = totalBytes
					pathInfo.FreePercent = float64(freeBytes) / float64(totalBytes) * 100

					// Determine status based on free space
					if pathInfo.FreePercent < critical {
						pathInfo.Status = "critical"
					} else if pathInfo.FreePercent < low {
						pathInfo.Status = "warning"
					}
				}
			}

			if checkPermissions {
				// Test read/write permissions
				if !testPathPermissions(mediaPath) && pathInfo.Status != "error" {
					if pathInfo.Status != "critical" {
						pathInfo.Status = "warning"
					}

					pathInfo.ErrorMessage = "Limited permissions"
				}
			}

			if checkIOHealth {
				// Perform I/O performance test
				pathInfo.IOTest = performIOTest(mediaPath, slowIOThreshold)
				if pathInfo.IOTest.Error != "" && pathInfo.Status == "" {
					pathInfo.Status = "warning"
				}
			}
		}

		// Count only once every check has had its say; counting at the first
		// verdict left later downgrades (permissions, I/O) out of the totals
		// and paths with disk-space checking disabled out of them entirely.
		switch pathInfo.Status {
		case "error":
			results.ErrorPaths++
		case "critical":
			results.CriticalPaths++
		case "warning":
			results.WarningPaths++
		default:
			pathInfo.Status = "healthy"
			results.HealthyPaths++
		}

		results.PathsDetails = append(results.PathsDetails, pathInfo)
	}

	// Determine overall status
	switch {
	case results.CriticalPaths > 0 || results.ErrorPaths > 0:
		results.OverallStatus = "critical"
	case results.WarningPaths > 0:
		results.OverallStatus = "warning"
	case results.HealthyPaths > 0:
		results.OverallStatus = "healthy"
	default:
		// No paths at all
		results.OverallStatus = "critical"
	}

	results.CheckDuration = time.Since(startTime)

	return results
}

// storagePath is a folder of the storage check and the [[paths]] entry it
// came from first (its alert thresholds).
type storagePath struct {
	path string
	cfg  *config.PathsConfig
}

// storageThresholds are the low and critical free-space limits of a
// folder: the path entry's overrides (0 = the given ones, -1 = off), with
// critical never above low.
func storageThresholds(p *config.PathsConfig, low, critical float64) (float64, float64) {
	if p != nil {
		switch {
		case p.StorageLowSpacePercent < 0:
			return 0, 0
		case p.StorageLowSpacePercent > 0:
			low = float64(p.StorageLowSpacePercent)
		}

		switch {
		case p.StorageCriticalSpacePercent < 0:
			critical = 0
		case p.StorageCriticalSpacePercent > 0:
			critical = float64(p.StorageCriticalSpacePercent)
		}
	}

	return low, min(critical, low)
}

// getConfiguredMediaPaths returns all configured media paths from the application config.
func getConfiguredMediaPaths() []storagePath {
	pathSet := make(map[string]bool)

	uniquePaths := make([]storagePath, 0)

	add := func(cfg *config.PathsConfig) {
		if cfg == nil || cfg.Path == "" || pathSet[cfg.Path] {
			return
		}

		pathSet[cfg.Path] = true
		uniquePaths = append(uniquePaths, storagePath{path: cfg.Path, cfg: cfg})
	}

	// Cover every configured media type (movies, series, music, books,
	// audiobooks) and their import paths, not just movies/series - mirrors
	// config.RangeSettingsMedia's usage in getStorageStatistics (statistics.go).
	config.RangeSettingsMedia(func(_ string, mediaConfig *config.MediaTypeConfig) error {
		dataConfigs := mediaConfig.Data
		for dataConfigIndex := range dataConfigs {
			dataConfig := dataConfigs[dataConfigIndex]
			add(dataConfig.CfgPath)
		}

		importConfigs := mediaConfig.DataImport
		for importConfigIndex := range importConfigs {
			importConfig := importConfigs[importConfigIndex]
			add(importConfig.CfgPath)
		}

		return nil
	})

	// The picture and game groups aren't media groups of RangeSettingsMedia.
	groupsList := [][]config.MediaTypeConfig{
		config.GetSettingsPictureAll(),
		config.GetSettingsGameAll(),
	}
	for groupsIndex := range groupsList {
		for groupIndex := range groupsList[groupsIndex] {
			items := groupsList[groupsIndex][groupIndex].Data
			for itemIndex := range items {
				d := items[itemIndex]
				add(d.CfgPath)
			}

			values := groupsList[groupsIndex][groupIndex].DataImport
			for valueIndex := range values {
				d := values[valueIndex]
				add(d.CfgPath)
			}
		}
	}

	return uniquePaths
}

// getDiskUsage returns free and total disk space for the given path.
func getDiskUsage(path string) (free uint64, total uint64, err error) {
	// Check if path exists
	if _, err := os.Stat(path); err != nil {
		return 0, 0, fmt.Errorf("path not accessible: %w", err)
	}

	// Get absolute path
	absPath, err := filepath.Abs(path)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get absolute path: %w", err)
	}

	switch runtime.GOOS {
	case "windows":
		return getDiskUsageWindows(absPath)
	case "linux", "darwin", "freebsd", "openbsd", "netbsd":
		return getDiskUsageUnix(absPath)
	default:
		// Fallback for unsupported systems
		return getDiskUsageFallback(absPath)
	}
}

// getDiskUsageWindows gets disk usage on Windows systems
// Implementation is provided by platform-specific files:
// - tool_storage_health_checks_windows.go for Windows systems

// getDiskUsageUnix gets disk usage on Unix-like systems (Linux, macOS, BSD)
// Implementation is provided by platform-specific files:
// - tool_storage_health_checks_unix.go for Unix-like systems
// - tool_storage_health_checks_windows.go for Windows systems

// getDiskUsageFallback provides basic disk usage estimation as fallback.
func getDiskUsageFallback(path string) (free uint64, total uint64, err error) {
	// The platform-specific syscall failed or is unsupported here; we have no
	// real way to learn disk usage on this path. Previously this fabricated a
	// plausible-looking 100GB-free/500GB-total (or 1GB/100GB) reading, which
	// could report a genuinely full disk as "healthy" or vice versa. Report
	// disk usage as unknown instead of inventing numbers - callers already
	// treat a non-nil error as an unusable reading (see performStorageHealthCheck).
	testFile := filepath.Join(path, ".diskcheck_temp")
	if file, createErr := os.Create(testFile); createErr == nil {
		file.Close()
		os.Remove(testFile)

		return 0, 0, errors.New("disk usage unavailable on this platform (path is writable)")
	}

	return 0, 0, errors.New("disk usage unavailable on this platform (path is not writable)")
}

// testPathPermissions tests if a path has read/write permissions.
func testPathPermissions(path string) bool {
	// Test read permission
	f, err := os.Open(path)
	if err != nil {
		return false
	}

	f.Close()

	// Test write permission by creating a temporary file
	testFile := filepath.Join(path, ".permission_test_temp")

	file, err := os.Create(testFile)
	if err != nil {
		return false
	}

	file.Close()
	os.Remove(testFile) // Clean up

	return true
}

// performIOTest performs basic I/O performance tests. slowMBps is the
// threshold below which a read or write is reported as slow.
func performIOTest(path string, slowMBps float64) IOTestResult {
	result := IOTestResult{}

	testFile := filepath.Join(path, ".io_test_temp")
	testData := make([]byte, 1024*1024) // 1MB test data

	// Test write performance
	writeStart := time.Now()
	if file, err := os.Create(testFile); err != nil {
		result.Error = fmt.Sprintf("Write test failed: %v", err)
		return result
	} else {
		defer os.Remove(testFile)

		if _, err := file.Write(testData); err != nil {
			result.Error = fmt.Sprintf("Write test failed: %v", err)

			file.Close()

			return result
		}

		file.Close()

		result.WriteTime = time.Since(writeStart)
		result.WriteTest = true
	}

	// Test read performance
	readStart := time.Now()
	if file, err := os.Open(testFile); err != nil {
		result.Error = fmt.Sprintf("Read test failed: %v", err)
		return result
	} else {
		buffer := make([]byte, len(testData))
		if _, err := file.Read(buffer); err != nil {
			result.Error = fmt.Sprintf("Read test failed: %v", err)

			file.Close()

			return result
		}

		file.Close()

		result.ReadTime = time.Since(readStart)
		result.ReadTest = true
	}

	testMB := float64(len(testData)) / (1024 * 1024)
	if slowMBps > 0 {
		items := []struct {
			name string
			d    time.Duration
		}{{"Write", result.WriteTime}, {"Read", result.ReadTime}}
		for itemIndex := range items {
			t := items[itemIndex]
			if t.d <= 0 {
				continue
			}

			if speed := testMB / t.d.Seconds(); speed < slowMBps {
				result.Error = fmt.Sprintf(
					"%s speed %.1f MB/s is below %.1f MB/s",
					t.name,
					speed,
					slowMBps,
				)

				break
			}
		}
	}

	return result
}
