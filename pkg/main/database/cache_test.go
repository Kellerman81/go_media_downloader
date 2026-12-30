package database

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
)

// TestGlobalCacheRaceConditions tests the thread safety of globalCache operations
// Run with: go test -race -run TestGlobalCacheRaceConditions
func TestGlobalCacheRaceConditions(t *testing.T) {
	// Initialize a test global cache
	testCache := &globalcache{
		defaultextension: time.Hour,
	}

	t.Run("ConcurrentDefaultExtensionAccess", func(t *testing.T) {
		var wg sync.WaitGroup
		numGoroutines := 50
		iterations := 100

		// Test concurrent reads and writes to defaultextension
		for numGoroutineIndex := range numGoroutines {
			wg.Add(2)

			// Reader goroutine
			go func(id int) {
				defer wg.Done()
				for range iterations {
					// This should use thread-safe getexpiressql
					_ = testCache.getexpiressql(false)
					_ = testCache.getexpiressql(true)
				}
			}(numGoroutineIndex)

			// Writer goroutine (simulates configuration updates)
			go func(id int) {
				defer wg.Done()
				for iterationIndex := range iterations {
					// Simulate updating the default extension
					func() {
						testCache.mu.Lock()
						testCache.defaultextension = time.Duration(id+iterationIndex) * time.Minute
						testCache.mu.Unlock()
					}()
				}
			}(numGoroutineIndex)
		}

		wg.Wait()
	})

	t.Run("ConcurrentRegexCacheAccess", func(t *testing.T) {
		// Skip this test if it requires full system initialization
		t.Skip("Skipping regex cache test - requires full database initialization")
	})

	t.Run("MixedCacheOperations", func(t *testing.T) {
		// Initialize cache if not already done
		NewCache(time.Hour, time.Hour)

		var wg sync.WaitGroup
		numOperations := 1000

		// Mix of different cache operations (only test safe operations)
		for numOperationIndex := range numOperations {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				switch id % 2 {
				case 0:
					// Test getexpiressql
					if globalCache != nil {
						_ = globalCache.getexpiressql(id%2 == 0)
					}
				case 1:
					// Test configuration read/write
					if globalCache != nil {
						globalCache.mu.Lock()
						old := globalCache.defaultextension
						globalCache.defaultextension = old + time.Millisecond
						globalCache.mu.Unlock()
					}
				}
			}(numOperationIndex)
		}

		wg.Wait()
	})
}

// TestGlobalCacheStress performs stress testing under high load
func TestGlobalCacheStress(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping stress test in short mode")
	}

	// Initialize cache
	NewCache(time.Minute, time.Hour)

	var wg sync.WaitGroup
	duration := 2 * time.Second

	// Start multiple goroutines doing different operations
	for iteration := range 10 {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			start := time.Now()
			operations := 0

			for time.Since(start) < duration && globalCache != nil {
				switch operations % 3 {
				case 0:
					_ = globalCache.getexpiressql(false)
				case 1:
					_ = globalCache.getexpiressql(true)
				case 2:
					// Configuration read/write
					globalCache.mu.Lock()
					globalCache.defaultextension = time.Duration(operations) * time.Millisecond
					globalCache.mu.Unlock()
				}
				operations++
			}

			t.Logf("Worker %d completed %d operations", workerID, operations)
		}(iteration)
	}

	wg.Wait()
}

// BenchmarkGlobalCacheConcurrency benchmarks concurrent access to globalCache
func BenchmarkGlobalCacheConcurrency(b *testing.B) {
	NewCache(time.Hour, time.Hour)

	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() && globalCache != nil {
			switch i % 2 {
			case 0:
				_ = globalCache.getexpiressql(false)
			case 1:
				globalCache.mu.RLock()
				_ = globalCache.defaultextension
				globalCache.mu.RUnlock()
			}
			i++
		}
	})
}

// TestGlobalCacheDataRaces specifically tests for data races in field access
func TestGlobalCacheDataRaces(t *testing.T) {
	testCache := &globalcache{
		defaultextension: time.Hour,
	}

	var wg sync.WaitGroup

	// Start readers
	for range 10 {
		wg.Go(func() {
			for range 1000 {
				// Safe read
				testCache.mu.RLock()
				_ = testCache.defaultextension
				testCache.mu.RUnlock()
			}
		})
	}

	// Start writers
	for iteration := range 5 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for iteration2 := range 500 {
				// Safe write
				testCache.mu.Lock()
				testCache.defaultextension = time.Duration(id*iteration2) * time.Millisecond
				testCache.mu.Unlock()
			}
		}(iteration)
	}

	wg.Wait()
}

func TestClearCacheTypeOnlyClearsTargetKey(t *testing.T) {
	NewCache(time.Hour, time.Hour)

	cache.itemstwoint.Add(
		logger.CacheMovie,
		[]syncops.DbstaticOneStringTwoInt{{Str: "l", Num1: 1, Num2: 2}},
		0,
		false,
		0,
	)
	cache.itemsstring.Add(logger.CacheFilesMovie, []uint64{hashExact("/a")}, 0, false, 0)

	t.Cleanup(func() {
		cache.itemstwoint.Delete(logger.CacheMovie)
		cache.itemsstring.Delete(logger.CacheFilesMovie)
	})

	ClearCacheType(logger.CacheMovie)

	if cache.itemstwoint.Check(logger.CacheMovie) {
		t.Error("CacheMovie still cached after ClearCacheType(CacheMovie)")
	}

	if !cache.itemsstring.Check(logger.CacheFilesMovie) {
		t.Error("ClearCacheType(CacheMovie) also wiped CacheFilesMovie")
	}
}

func TestDropOrphanedIndexes(t *testing.T) {
	NewCache(time.Hour, time.Hour)

	const live, gone = "zzLiveKey", "zzGoneKey"

	cache.itemsstring.Add(live, []uint64{hashKey("a")}, 0, false, 0)
	cache.indexStringSet.Add(live, map[uint64]struct{}{hashKey("a"): {}}, 0, false, 0)
	cache.indexStringSet.Add(gone, map[uint64]struct{}{hashKey("b"): {}}, 0, false, 0)

	t.Cleanup(func() {
		cache.itemsstring.Delete(live)
		cache.indexStringSet.Delete(live)
		cache.indexStringSet.Delete(gone)
	})

	dropOrphanedIndexes()

	if !cache.indexStringSet.Check(live) {
		t.Error("index of a live cache entry was dropped")
	}

	if cache.indexStringSet.Check(gone) {
		t.Error("index without cache entry survived")
	}
}

// TestStringCacheHashes checks that the string caches answer by hash: paths
// compare exactly, history titles ignore case, and appends and deletes keep
// the lookups right.
func TestStringCacheHashes(t *testing.T) {
	NewCache(time.Hour, time.Hour)

	files, titles := logger.CacheFilesMovie, logger.CacheHistoryTitleMovie

	cache.itemsstring.Add(files, []uint64{cacheHash(files, "/m/Heat (1995).mkv")}, 0, false, 0)
	cache.itemsstring.Add(titles, []uint64{cacheHash(titles, "Heat.1995.1080p")}, 0, false, 0)

	t.Cleanup(func() {
		cache.itemsstring.Delete(files)
		cache.itemsstring.Delete(titles)
	})

	if !cachedSetContains(files, "/m/Heat (1995).mkv") {
		t.Error("cached path not found")
	}

	if cachedSetContains(files, "/m/heat (1995).mkv") {
		t.Error("path differing in case counted as cached")
	}

	if !cachedSetContains(titles, "heat.1995.1080P") {
		t.Error("history title lookup is no longer case-insensitive")
	}

	AppendCache(files, "/m/Ronin (1998).mkv")

	if !cachedSetContains(files, "/m/Ronin (1998).mkv") {
		t.Error("appended path not found")
	}

	SlicesCacheContainsDelete(files, "/m/Heat (1995).mkv")

	if cachedSetContains(files, "/m/Heat (1995).mkv") {
		t.Error("deleted path still found")
	}

	if n := len(GetCachedHashArr(files, false, false)); n != 1 {
		t.Errorf("cache holds %d hashes, want 1", n)
	}
}

// TestUnmatchedRetry: unmatched files are tried again after the cache
// duration; files refused for good (wrong runtime, other files in the
// folder) only every 3 days from their second day on.
func TestUnmatchedRetry(t *testing.T) {
	restore, err := UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	defer restore()

	rows := []struct {
		file, data        string
		created, checked  string // hours ago
		waits, staysInTab bool
	}{
		{"new", "Error: no dbid found", "-2 hours", "-2 hours", true, true},
		{"due", "Error: no dbid found", "-90 hours", "-12 hours", false, true},
		{"old", "Error: no dbid found", "-90 hours", "-30 hours", false, false},
		{"runtime day 1", " Error: wrong runtime", "-20 hours", "-12 hours", false, true},
		{"runtime later", " Error: wrong runtime", "-90 hours", "-50 hours", true, true},
		{"subfiles later", " Error: check sub files", "-90 hours", "-50 hours", true, true},
		{"runtime due", " Error: wrong runtime", "-200 hours", "-80 hours", false, true},
		{"runtime gone", " Error: wrong runtime", "-300 hours", "-120 hours", false, false},
	}
	for i := range rows {
		if err := ExecNErr(
			"insert into movie_file_unmatcheds (filepath, parsed_data, created_at, last_checked) values (?, ?, datetime('now','"+
				rows[i].created+"'), datetime('now','"+rows[i].checked+"'))",
			&rows[i].file, &rows[i].data,
		); err != nil {
			t.Fatal(err)
		}
	}

	waiting := GetrowsN[string](
		false, 20, "select filepath from movie_file_unmatcheds "+mtstrings.UnmatchedFresh, new(8),
	)

	ExecN("delete from movie_file_unmatcheds "+mtstrings.UnmatchedOld, new(16))

	left := GetrowsN[string](false, 20, "select filepath from movie_file_unmatcheds")

	for i := range rows {
		if got := slices.Contains(waiting, rows[i].file); got != rows[i].waits {
			t.Errorf("%s: waits = %v, want %v", rows[i].file, got, rows[i].waits)
		}

		if got := slices.Contains(left, rows[i].file); got != rows[i].staysInTab {
			t.Errorf("%s: kept = %v, want %v", rows[i].file, got, rows[i].staysInTab)
		}
	}
}
