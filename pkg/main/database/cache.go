package database

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/dgraph-io/ristretto/v2"
	"github.com/jmoiron/sqlx"
)

// globalcache is a struct that stores configuration values for the cache
// including the default cache expiration time and a logger instance.
type globalcache struct {
	// defaultextension is the default cache expiration duration
	defaultextension time.Duration
	// mu protects concurrent access to defaultextension
	mu sync.RWMutex
}

type tcache struct {
	interval         time.Duration
	itemsstring      *syncops.SyncMap[[]uint64] // cacheHash of each cached string
	itemstwoint      *syncops.SyncMap[[]syncops.DbstaticOneStringTwoInt]
	itemsthreestring *syncops.SyncMap[[]syncops.DbstaticThreeStringTwoInt]
	itemstwostring   *syncops.SyncMap[[]syncops.DbstaticTwoStringOneInt]

	// NEW: Ristretto caches for high-performance lookups
	ristrettoStmt  *ristretto.Cache[string, *sqlx.Stmt]
	ristrettoRegex *ristretto.Cache[string, *regexp.Regexp]

	// NEW: Hybrid indexes for O(1) lookups on struct arrays
	indexThreeStringByStr3 *syncops.SyncMap[map[string]*syncops.DbstaticThreeStringTwoInt] // IMDB ID -> entry
	indexThreeStringByNum2 *syncops.SyncMap[map[uint]*syncops.DbstaticThreeStringTwoInt]   // DB ID -> entry
	indexTwoIntComposite   *syncops.SyncMap[map[string]*syncops.DbstaticOneStringTwoInt]   // "mediaID:listname" -> entry
	indexTwoStringByStr1   *syncops.SyncMap[map[string][]*syncops.DbstaticTwoStringOneInt] // title -> entries (one-to-many)
	indexStringSet         *syncops.SyncMap[map[uint64]struct{}]                           // hashKey(string) -> exists

	janitor       *time.Timer
	janitorCtx    context.Context
	janitorCancel context.CancelFunc
}

var (
	strquery = "query"
	strcache = "cache"
	cache    = tcache{
		itemsstring:      syncops.NewSyncMap[[]uint64](20),
		itemstwoint:      syncops.NewSyncMap[[]syncops.DbstaticOneStringTwoInt](20),
		itemsthreestring: syncops.NewSyncMap[[]syncops.DbstaticThreeStringTwoInt](20),
		itemstwostring:   syncops.NewSyncMap[[]syncops.DbstaticTwoStringOneInt](20),
		interval:         10 * time.Minute, // Set default interval to 10 minutes
	}
	globalCache      *globalcache
	initOnce         sync.Once // To make sure that the cache is only initialized once
	janitorActive    bool
	cacheDispatchMap = map[string]cacheDispatchEntry{
		// Movies
		logger.CacheMovie: {
			config.MediaTypeMovie,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBMovie: {
			config.MediaTypeMovie,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheTitlesMovie: {
			config.MediaTypeMovie,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedMovie: {
			config.MediaTypeMovie,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesMovie: {
			config.MediaTypeMovie,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexNone,
		},
		logger.CacheHistoryURLMovie: {
			config.MediaTypeMovie,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleMovie: {
			config.MediaTypeMovie,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		// Series (CacheDBSeriesAlt resolves from CacheMediaTitles via series StringsMap)
		logger.CacheSeries: {
			config.MediaTypeSeries,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBSeries: {
			config.MediaTypeSeries,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheDBSeriesAlt: {
			config.MediaTypeSeries,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedSeries: {
			config.MediaTypeSeries,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesSeries: {
			config.MediaTypeSeries,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexNone,
		},
		logger.CacheHistoryURLSeries: {
			config.MediaTypeSeries,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleSeries: {
			config.MediaTypeSeries,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		// Books
		logger.CacheBook: {
			config.MediaTypeBook,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBBook: {
			config.MediaTypeBook,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheTitlesBook: {
			config.MediaTypeBook,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedBook: {
			config.MediaTypeBook,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesBook: {
			config.MediaTypeBook,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexNone,
		},
		logger.CacheHistoryURLBook: {
			config.MediaTypeBook,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleBook: {
			config.MediaTypeBook,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		// Comics
		logger.CacheComic: {
			config.MediaTypeComic,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBComic: {
			config.MediaTypeComic,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheTitlesComic: {
			config.MediaTypeComic,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedComic: {
			config.MediaTypeComic,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesComic: {
			config.MediaTypeComic,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexNone,
		},
		logger.CacheHistoryURLComic: {
			config.MediaTypeComic,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleComic: {
			config.MediaTypeComic,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		// Audiobooks
		logger.CacheAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheTitlesAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexStringSet,
		},
		logger.CacheHistoryURLAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		// Music / Albums
		logger.CacheAlbum: {
			config.MediaTypeMusic,
			logger.CacheMedia,
			logger.DBCountMedia,
			logger.DBCacheMedia,
			varKindOneStringTwoInt,
			guardMedia,
			"",
			indexNone,
		},
		logger.CacheDBAlbum: {
			config.MediaTypeMusic,
			logger.CacheDBMedia,
			logger.DBCountDBMedia,
			logger.DBCacheDBMedia,
			varKindThreeString,
			guardMedia,
			"",
			indexThreeString,
		},
		logger.CacheTitlesAlbum: {
			config.MediaTypeMusic,
			logger.CacheMediaTitles,
			logger.DBCountDBTitles,
			logger.DBCacheDBTitles,
			varKindTwoString,
			guardMedia,
			"",
			indexTwoString,
		},
		logger.CacheUnmatchedAlbum: {
			config.MediaTypeMusic,
			logger.CacheUnmatched,
			logger.DBCountUnmatched,
			logger.DBCacheUnmatched,
			varKindString,
			guardFile,
			"DBRemoveUnmatched",
			indexNone,
		},
		logger.CacheFilesAlbum: {
			config.MediaTypeMusic,
			logger.CacheFiles,
			logger.DBCountFiles,
			logger.DBCacheFiles,
			varKindString,
			guardFile,
			"",
			indexStringSet,
		},
		logger.CacheHistoryURLAlbum: {
			config.MediaTypeMusic,
			logger.CacheHistoryURL,
			logger.DBCountHistoriesURL,
			logger.DBHistoriesURL,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheHistoryTitleAlbum: {
			config.MediaTypeMusic,
			logger.CacheHistoryTitle,
			logger.DBCountHistoriesTitle,
			logger.DBHistoriesTitle,
			varKindString,
			guardHistory,
			"",
			indexStringSet,
		},
		logger.CacheRootpathAlbum: {
			config.MediaTypeMusic,
			logger.CacheRootpath,
			logger.DBCountRootpath,
			logger.DBCacheRootpath,
			varKindString,
			guardFile,
			"",
			indexStringSet,
		},
		logger.CacheRootpathAudiobook: {
			config.MediaTypeAudiobook,
			logger.CacheRootpath,
			logger.DBCountRootpath,
			logger.DBCacheRootpath,
			varKindString,
			guardFile,
			"",
			indexStringSet,
		},
	}
)

// getexpiressql returns the expiry time in nanoseconds for cached statements.
// It checks the defaultextension field, and if greater than 0, sets the expiry to that duration from the current time.
// Otherwise it returns 0 indicating no expiry.
func (c *globalcache) getexpiressql(static bool) int64 {
	if static {
		return 0
	}

	c.mu.RLock()

	defaultExt := c.defaultextension
	c.mu.RUnlock()

	if defaultExt > 0 {
		return time.Now().Add(defaultExt).UnixNano()
	}

	return 0
}

// addStaticXStmt adds a prepared SQL statement to the Ristretto cache with the given key.
// If the statement already exists in the cache, it returns without doing anything.
// Static statements are cached permanently. Falls back to old implementation if Ristretto not initialized.
func (*globalcache) addStaticXStmt(key string, imdb bool) {
	// Check if already in Ristretto cache
	if _, found := cache.ristrettoStmt.Get(key); found {
		return
	}

	stmt, _ := preparestmt(imdb, key)
	if stmt != nil {
		cache.ristrettoStmt.Set(key, stmt, 1) // Static statements never expire
		cache.ristrettoStmt.Wait()
	}
}

// getXStmt retrieves a cached SQL statement using Ristretto cache.
// If the statement is not found, it prepares the statement and caches it.
// cached is false when Ristretto refused the entry (Set drops items under
// contention); the caller then owns the statement and must Close it after use.
func (*globalcache) getXStmt(key string, imdb bool) (stmt *sqlx.Stmt, cached bool) {
	// Try Ristretto cache first
	if stmt, found := cache.ristrettoStmt.Get(key); found {
		return stmt, true
	}

	// Cache miss - prepare statement and cache it
	stmt, err := preparestmt(imdb, key)
	if stmt != nil {
		if !cache.ristrettoStmt.Set(key, stmt, 1) {
			return stmt, false
		}

		cache.ristrettoStmt.Wait()
	} else {
		// preparestmt already reported why; re-preparing here just to obtain an
		// error hit the database a second time and leaked the statement on the
		// (rare) second success.
		logger.Logtype("error", 1).
			Str(strQuery, key).
			Err(err).
			Msg("stmt failed")
	}

	return stmt, true
}

// preparestmt prepares a SQL statement using the provided database connection and SQL query key.
// It returns nil plus the failure reason when the statement could not be prepared.
func preparestmt(imdb bool, key string) (*sqlx.Stmt, error) {
	db := Getdb(imdb)
	if db == nil {
		return nil, errors.New("database not open")
	}

	sq, err := db.Preparex(key)
	if err != nil || sq == nil {
		return nil, err
	}

	return sq, nil
}

// setStaticRegexp sets a cached regular expression with the given key. If the cached regular expression
// does not exist, it compiles and caches it using Ristretto. This function is used to cache regular
// expressions that are used statically throughout the application.
func (*globalcache) setStaticRegexp(key string) {
	// Check if already cached in Ristretto
	if _, found := cache.ristrettoRegex.Get(key); found {
		return
	}

	rgx := getregexP(key)
	cache.ristrettoRegex.Set(key, rgx, 1) // Static patterns never expire (cost=1)
	cache.ristrettoRegex.Wait()
}

// setRegexp sets a cached regular expression with the given key using Ristretto cache.
// If the cached regular expression does not exist, it creates a new one and adds it to the cache.
// The function takes a key string and a duration time.Duration for TTL.
// If duration is 0, patterns are cached permanently. Returns the compiled regexp.
func (*globalcache) setRegexp(key string, duration time.Duration) *regexp.Regexp {
	// Try Ristretto cache first
	if rgx, found := cache.ristrettoRegex.Get(key); found {
		return rgx
	}

	// Cache miss - compile and cache
	rgx := getregexP(key)

	if duration > 0 {
		// Cache with TTL
		cache.ristrettoRegex.SetWithTTL(key, rgx, 1, duration)
	} else {
		// Cache permanently
		cache.ristrettoRegex.Set(key, rgx, 1)
	}

	cache.ristrettoRegex.Wait() // Ensure write completes

	return rgx
}

// InitCache initializes the global cache by creating a new Cache instance
// with the provided expiration times and logger. It is called on startup
// to initialize the cache before it is used.
func InitCache() {
	hours := 24
	if s := config.GetSettingsGeneral(); s != nil {
		hours = s.CacheDuration
	}

	NewCache(1*time.Hour, time.Duration(hours)*time.Hour)
}

// ClearCaches iterates over the cached string, three string two int, and two string int arrays, sets the Expire field on each cached array object to two hours in the past based on the config cache duration, and updates the cache with the expired array object. This effectively clears those cached arrays by expiring all entries.
func ClearCaches() {
	syncops.QueueSyncMapDeleteFunc(syncops.MapTypeHash, func(item []uint64) bool {
		clear(item)

		return true
	})
	syncops.QueueSyncMapDeleteFunc(
		syncops.MapTypeThreeString,
		func(item []syncops.DbstaticThreeStringTwoInt) bool {
			clear(item)

			return true
		},
	)
	syncops.QueueSyncMapDeleteFunc(
		syncops.MapTypeTwoInt,
		func(item []syncops.DbstaticOneStringTwoInt) bool {
			clear(item)

			return true
		},
	)
	syncops.QueueSyncMapDeleteFunc(
		syncops.MapTypeTwoString,
		func(item []syncops.DbstaticTwoStringOneInt) bool {
			clear(item)

			return true
		},
	)

	// Clear all index maps
	cache.indexThreeStringByStr3.DeleteFunc(
		func(_ map[string]*syncops.DbstaticThreeStringTwoInt) bool { return true },
	)
	cache.indexThreeStringByNum2.DeleteFunc(
		func(_ map[uint]*syncops.DbstaticThreeStringTwoInt) bool { return true },
	)
	cache.indexTwoStringByStr1.DeleteFunc(
		func(_ map[string][]*syncops.DbstaticTwoStringOneInt) bool { return true },
	)
	cache.indexStringSet.DeleteFunc(func(_ map[uint64]struct{}) bool { return true })
	cache.indexTwoIntComposite.DeleteFunc(
		func(_ map[string]*syncops.DbstaticOneStringTwoInt) bool { return true },
	)

	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	InvalidateImdbStmt()
}

// AppendCache adds the hash of v to the cached string set a, and to its
// index if it has one, so lookups stay consistent without a full rebuild.
func AppendCache(a string, v string) {
	key := cacheHash(a, v)
	syncops.QueueAtomicAppendHash(syncops.MapTypeHash, a, key)

	if entry, ok := cacheDispatchMap[a]; ok && entry.indexKind == indexStringSet {
		cache.indexStringSet.ModifyInPlace(a, func(m map[uint64]struct{}) {
			m[key] = struct{}{}
		})
	}
}

// AppendCacheThreeString appends the given syncops.DbstaticThreeStringTwoInt value v to the cached array
// for the given key a. This function uses sequential SyncMap operations which may create race conditions
// if called concurrently. It should only be called from single-threaded contexts or with external synchronization.
func AppendCacheThreeString(a string, v syncops.DbstaticThreeStringTwoInt) {
	if !cache.itemsthreestring.Check(a) {
		return
	}

	syncopsValue := syncops.DbstaticThreeStringTwoInt{
		Str1: v.Str1,
		Str2: v.Str2,
		Str3: v.Str3,
		Num1: v.Num1,
		Num2: v.Num2,
	}
	syncops.QueueSliceAppend(syncops.MapTypeThreeString, a, syncopsValue)
	appendIndexThreeString(a, syncopsValue)
}

// AppendCacheTwoInt appends the given syncops.DbstaticOneStringTwoInt value v to the cached array
// for the given key a. This function uses sequential SyncMap operations which may create race conditions
// if called concurrently. It should only be called from single-threaded contexts or with external synchronization.
func AppendCacheTwoInt(a string, v syncops.DbstaticOneStringTwoInt) {
	if !cache.itemstwoint.Check(a) {
		return
	}

	syncopsValue := syncops.DbstaticOneStringTwoInt{
		Str:  v.Str,
		Num1: v.Num1,
		Num2: v.Num2,
	}
	syncops.QueueSliceAppend(syncops.MapTypeTwoInt, a, syncopsValue)
	appendIndexTwoInt(a, syncopsValue)
}

// AppendCacheTwoString appends the given syncops.DbstaticTwoStringOneInt value v to the cached array
// for the given key a. This function uses sequential SyncMap operations which may create race conditions
// if called concurrently. It should only be called from single-threaded contexts or with external synchronization.
func AppendCacheTwoString(a string, v syncops.DbstaticTwoStringOneInt) {
	if !cache.itemstwostring.Check(a) {
		return
	}

	syncopsValue := syncops.DbstaticTwoStringOneInt{
		Str1: v.Str1,
		Str2: v.Str2,
		Num:  v.Num,
	}
	syncops.QueueSliceAppend(syncops.MapTypeTwoString, a, syncopsValue)
	appendIndexTwoString(a, syncopsValue)
}

// AppendCacheMap appends a value to the cache map for the given query string.
// If isType is true, it appends to the logger.Mapstringsseries map, otherwise it appends to the logger.Mapstringsmovies map.
// The value is appended using the AppendCache function.
func AppendCacheMap(isType uint, query string, v string) {
	AppendCache(mtstrings.GetStringsMap(isType, query), v)
}

// SlicesCacheContains reports whether w is in the cached string set query of
// media type isType. It uses the hash index when indexed caching built one,
// otherwise it scans the cached hashes.
func SlicesCacheContains(isType uint, query string, w *string) bool {
	if w == nil || *w == "" {
		return false
	}

	return cachedSetContains(mtstrings.GetStringsMap(isType, query), *w)
}

// cachedSetContains reports whether v is in the cached string set mapvar.
func cachedSetContains(mapvar, v string) bool {
	key := cacheHash(mapvar, v)

	if config.GetSettingsGeneral().UseIndexedCache {
		var exists, indexed bool

		cache.indexStringSet.ReadInPlace(mapvar, func(indexMap map[uint64]struct{}) {
			if indexMap != nil {
				indexed = true
				_, exists = indexMap[key]
			}
		})

		if indexed {
			return exists
		}
	}

	return slices.Contains(GetCachedHashArr(mapvar, false, true), key)
}

// SlicesCacheContainsDelete removes v from the cached string set s and from
// its index, if it has one.
func SlicesCacheContainsDelete(s, v string) {
	key := cacheHash(s, v)
	syncops.QueueAtomicRemoveHash(syncops.MapTypeHash, s, key)

	if entry, ok := cacheDispatchMap[s]; ok && entry.indexKind == indexStringSet {
		cache.indexStringSet.ModifyInPlace(s, func(m map[uint64]struct{}) {
			delete(m, key)
		})
	}
}

// CacheOneStringTwoIntIndexFunc looks up the cached one string two int array
// identified by s and calls the passed in function f on each element.
// Returns true if f returns true for any element.
func CacheOneStringTwoIntIndexFunc(s string, f func(*syncops.DbstaticOneStringTwoInt) bool) bool {
	arr := GetCachedTwoIntArr(s, false, true)
	for elementIndex := range arr {
		if f(&arr[elementIndex]) {
			return true
		}
	}

	return false
}

// CacheOneStringTwoIntIndexFuncRet searches the cached one string two int array
// identified by s by applying the passed in function f to each element. If f returns
// true for any element, the Num2 field of that element is returned. If no match is
// found, 0 is returned.
func CacheOneStringTwoIntIndexFuncRet(s string, id uint, listname string) uint {
	arr := GetCachedTwoIntArr(s, false, true)
	for elementIndex := range arr {
		if arr[elementIndex].Num1 == id && strings.EqualFold(arr[elementIndex].Str, listname) {
			return arr[elementIndex].Num2
		}
	}

	return 0
}

// CacheOneStringTwoIntIndexFuncStr looks up the cached one string, two int array
// identified by s and returns the string value for the entry where the
// second int matches the passed in uint i. It stores the returned string in
// listname. If no match is found, it sets listname to an empty string.
func CacheOneStringTwoIntIndexFuncStr(isType uint, query string, i uint) string {
	arr := GetCachedTwoIntArr(mtstrings.GetStringsMap(isType, query), false, true)
	for elementIndex := range arr {
		if arr[elementIndex].Num2 == i {
			return arr[elementIndex].Str
		}
	}

	return ""
}

// CacheThreeStringIntIndexFunc looks up the cached three string, two int array
// identified by s and returns the second int value for the entry where the
// third string matches the string str. Returns 0 if no match found.
func CacheThreeStringIntIndexFunc(s string, u *string) uint {
	if u == nil || *u == "" {
		return 0
	}

	t := *u

	arr := GetCachedThreeStringArr(s, false, true)
	for elementIndex := range arr {
		if arr[elementIndex].Str3 == t || strings.EqualFold(arr[elementIndex].Str3, t) {
			return arr[elementIndex].Num2
		}
	}

	return 0
}

// CacheThreeStringIntIndexFuncGetYear looks up the cached three string, two int array
// identified by s and returns the first int value for the entry where the second int
// matches the int str. Returns 0 if no match found.
func CacheThreeStringIntIndexFuncGetYear(s string, i uint) uint16 {
	arr := GetCachedThreeStringArr(s, false, true)
	for elementIndex := range arr {
		if arr[elementIndex].Num2 == i {
			return uint16(
				arr[elementIndex].Num1,
			)
		}
	}

	return 0
}

// refreshCacheDBInternal is a generic function that refreshes a cache for a specific type of data.
// It handles locking the cache, checking if a refresh is needed, and updating the cache
// with new data from the database. The function supports different cache types based on
// the generic type parameter and allows forcing a refresh.
// This function should only be called from the single cache writer goroutine.
//
// Parameters:
//   - isType: Determines whether to use series-specific or movie-specific data
//   - force: If true, forces a cache refresh regardless of existing cache state
//   - maptypestr: String identifier for the map type
//   - mapcountsql: SQL query to get the count of items in the cache
//   - mapsql: SQL query to retrieve the cache items
//   - cachevar: Synchronized map to store the cache items
func refreshCacheDBInternal[t comparable](
	isType uint,
	force bool,
	maptypestr string,
	mapcountsql string,
	mapsql string,
	cachevar *syncops.SyncMap[[]t],
	load func(count uint, query string) []t,
) {
	mapvar := mtstrings.GetStringsMap(isType, maptypestr)
	item := getCachedArrayDirect(cachevar, mapvar, true, false)

	count := Getdatarow[uint](
		false,
		mtstrings.GetStringsMap(isType, mapcountsql),
		&config.GetSettingsGeneral().CacheDuration,
	)
	if !force && len(item) == int(count) {
		return
	}

	if count == 0 {
		// force also re-stores an existing empty entry: an expired empty entry
		// (item == nil) would otherwise never get a new expiry, and the
		// expiry-aware getters would refresh it again on every call.
		if len(item) > 0 || force || !cachevar.Check(mapvar) {
			storeMapType(
				cachevar,
				mapvar,
				make([]t, 0, 100),
				time.Now().
					Add(time.Duration(config.GetSettingsGeneral().CacheDuration)*time.Hour).
					UnixNano(),
				time.Now().UnixNano(),
			)
		}

		return
	}

	lastscan := cachevar.GetLastScan(mapvar)
	if !force && lastscan != 0 && lastscan > time.Now().Add(-1*time.Minute).UnixNano() {
		return
	}

	logger.Logtype("debug", 1).
		Str(strcache, mapvar).
		Msg("refresh cache")

	data := load(count, mtstrings.GetStringsMap(isType, mapsql))
	if len(data) > 0 {
		storeMapType(
			cachevar,
			mapvar,
			data,
			time.Now().
				Add(time.Duration(config.GetSettingsGeneral().CacheDuration)*time.Hour).
				UnixNano(),
			time.Now().UnixNano(),
		)
	} else {
		logger.Logtype("debug", 1).
			Str(strcache, mapvar).
			Msg("refresh cache empty")
	}
}

// loadCacheRows reads the rows of a cache query. The cache duration is the
// argument of the unmatched queries (hours since the last check).
func loadCacheRows[t any](count uint, query string) []t {
	return GetrowsN[t](false, count+100, query, &config.GetSettingsGeneral().CacheDuration)
}

// RefreshMediaCacheList refreshes the media caches for movies and series.
// It will refresh the caches based on the isType parameter:
// Operations are queued to the single cache writer to prevent concurrent access issues.
func RefreshMediaCacheList(isType uint, force bool) {
	RefreshCached(mtstrings.GetStringsMap(isType, logger.CacheMedia), force)
}

// Refreshfilescached refreshes the cached file location arrays for movies or series.
// The isType parameter determines if it refreshes the cache for series or movies.
// Operations are queued to the single cache writer to prevent concurrent access issues.
func Refreshfilescached(isType uint, force bool) {
	RefreshCached(mtstrings.GetStringsMap(isType, logger.CacheFiles), force)
}

// Refreshunmatchedcached refreshes the cached string array of unmatched files for movies or series.
// The isType parameter determines if it refreshes the cache for series or movies.
// Operations are queued to the single cache writer to prevent concurrent access issues.
func Refreshunmatchedcached(isType uint, force bool) {
	RefreshCached(mtstrings.GetStringsMap(isType, logger.CacheUnmatched), force)
}

// varKind selects which SyncMap is used for a cache entry.
const (
	varKindThreeString     uint8 = iota // cache.itemsthreestring
	varKindTwoString                    // cache.itemstwostring
	varKindOneStringTwoInt              // cache.itemstwoint
	varKindString                       // cache.itemsstring
)

// guardXxx selects which enabled-setting guards a cache refresh.
const (
	guardMedia uint8 = iota
	guardHistory
	guardFile
)

// indexXxx selects which index (if any) to build after a data refresh.
const (
	indexNone        uint8 = iota
	indexThreeString       // indexThreeStringByStr3 + indexThreeStringByNum2
	indexTwoString         // indexTwoStringByStr1
	indexStringSet         // indexStringSet
)

// cacheDispatchEntry holds everything RefreshCached needs to refresh one cache key.
// cacheKey/countKey/dataKey are GENERIC keys resolved via mtstrings.GetStringsMap(isType, …)
// inside refreshCacheDBInternal, so they are identical across all media types.
type cacheDispatchEntry struct {
	isType    uint
	cacheKey  string // generic cache key (also used for lastScan lookup)
	countKey  string // generic count-SQL key
	dataKey   string // generic data-SQL key
	varKind   uint8
	guard     uint8
	removeKey string // if non-empty, ExecNMap is called before refresh (unmatched only)
	indexKind uint8
}

// doRefreshInternal calls refreshCacheDBInternal with the SyncMap selected by e.varKind.
func doRefreshInternal(e cacheDispatchEntry, force bool) {
	switch e.varKind {
	case varKindThreeString:
		refreshCacheDBInternal(
			e.isType,
			force,
			e.cacheKey,
			e.countKey,
			e.dataKey,
			cache.itemsthreestring,
			loadCacheRows[syncops.DbstaticThreeStringTwoInt],
		)

	case varKindTwoString:
		refreshCacheDBInternal(
			e.isType,
			force,
			e.cacheKey,
			e.countKey,
			e.dataKey,
			cache.itemstwostring,
			loadCacheRows[syncops.DbstaticTwoStringOneInt],
		)

	case varKindOneStringTwoInt:
		refreshCacheDBInternal(
			e.isType,
			force,
			e.cacheKey,
			e.countKey,
			e.dataKey,
			cache.itemstwoint,
			loadCacheRows[syncops.DbstaticOneStringTwoInt],
		)

	case varKindString:
		exact := exactHashCache(e.cacheKey)
		refreshCacheDBInternal(
			e.isType,
			force,
			e.cacheKey,
			e.countKey,
			e.dataKey,
			cache.itemsstring,
			func(count uint, query string) []uint64 {
				rows := loadCacheRows[string](count, query)
				hashes := make([]uint64, len(rows))

				for rowIndex := range rows {
					if exact {
						hashes[rowIndex] = hashExact(rows[rowIndex])
					} else {
						hashes[rowIndex] = hashKey(rows[rowIndex])
					}
				}

				return hashes
			},
		)
	}
}

// RefreshCached refreshes the cached data for the specified key.
// Guard check, optional pre-step, data refresh, and index build are all handled here.
func RefreshCached(key string, force bool) {
	entry, ok := cacheDispatchMap[key]
	if !ok {
		return
	}

	switch entry.guard {
	case guardMedia:
		if !config.GetSettingsGeneral().UseMediaCache {
			return
		}

	case guardHistory:
		if !config.GetSettingsGeneral().UseHistoryCache {
			return
		}

	case guardFile:
		if !config.GetSettingsGeneral().UseFileCache {
			return
		}
	}

	if entry.removeKey != "" {
		ExecNMap(entry.isType, entry.removeKey, &config.GetSettingsGeneral().CacheDuration2)
	}

	if entry.indexKind == indexNone {
		doRefreshInternal(entry, force)

		return
	}

	mapvar := mtstrings.GetStringsMap(entry.isType, entry.cacheKey)
	lastScanBefore := getLastScanForKind(entry.indexKind, mapvar)
	doRefreshInternal(entry, force)

	if !config.GetSettingsGeneral().UseIndexedCache {
		return
	}

	kind := entry.indexKind
	syncops.QueueFunc(func() {
		if !force && lastScanBefore != 0 && getLastScanForKind(kind, mapvar) == lastScanBefore {
			return
		}

		buildAndStoreIndex(kind, mapvar)
	})
}

// GetCachedTwoStringArr retrieves the cached array of syncops.DbstaticTwoStringOneInt objects associated with the given key.
// If no cached object is found for the key, or the cached object has expired, it returns nil.
// The checkexpire parameter determines whether to check if the cached object has expired.
// The retry parameter determines whether to refresh the cached object if it is empty or the zero value.
func GetCachedTwoStringArr(
	key string,
	checkexpire bool,
	retry bool,
) []syncops.DbstaticTwoStringOneInt {
	if cache.itemstwostring.Check(key) {
		if checkexpire && syncops.QueueSyncMapCheckExpires(
			syncops.MapTypeTwoString,
			key,
			config.GetSettingsGeneral().CacheAutoExtend,
			config.GetSettingsGeneral().CacheDuration,
		) {
			return expiredResult(cache.itemstwostring, key, retry)
		}

		return cache.itemstwostring.GetVal(key)
	}

	if retry {
		return getrefresh(cache.itemstwostring, key, retry)
	}

	return nil
}

// GetCachedTwoIntArr retrieves the cached array of syncops.DbstaticOneStringTwoInt objects associated with the given key.
// If no cached object is found for the key, or the cached object has expired, it returns nil.
// The checkexpire parameter determines whether to check if the cached object has expired.
// The retry parameter determines whether to refresh the cached object if it is empty or the zero value.
func GetCachedTwoIntArr(
	key string,
	checkexpire bool,
	retry bool,
) []syncops.DbstaticOneStringTwoInt {
	if cache.itemstwoint.Check(key) {
		if checkexpire && syncops.QueueSyncMapCheckExpires(
			syncops.MapTypeTwoInt,
			key,
			config.GetSettingsGeneral().CacheAutoExtend,
			config.GetSettingsGeneral().CacheDuration,
		) {
			return expiredResult(cache.itemstwoint, key, retry)
		}

		return cache.itemstwoint.GetVal(key)
	}

	if retry {
		return getrefresh(cache.itemstwoint, key, retry)
	}

	return nil
}

// GetCachedThreeStringArr retrieves the cached array of syncops.DbstaticThreeStringTwoInt objects associated with the given key.
// If no cached object is found for the key, or the cached object has expired, it returns nil.
// The checkexpire parameter determines whether to check if the cached object has expired.
// The retry parameter determines whether to refresh the cached object if it is empty or the zero value.
func GetCachedThreeStringArr(
	key string,
	checkexpire bool,
	retry bool,
) []syncops.DbstaticThreeStringTwoInt {
	if cache.itemsthreestring.Check(key) {
		if checkexpire && syncops.QueueSyncMapCheckExpires(
			syncops.MapTypeThreeString,
			key,
			config.GetSettingsGeneral().CacheAutoExtend,
			config.GetSettingsGeneral().CacheDuration,
		) {
			return expiredResult(cache.itemsthreestring, key, retry)
		}

		return cache.itemsthreestring.GetVal(key)
	}

	if retry {
		return getrefresh(cache.itemsthreestring, key, retry)
	}

	return nil
}

// GetCachedHashArr retrieves the hashes of a cached string set (see cacheHash).
// If the key exists and checkexpire is true, it checks for cache expiration.
// If the cache is expired or not found, it attempts to refresh the cache based on the retry flag.
// Returns the cached hashes or nil if not found or expired.
func GetCachedHashArr(key string, checkexpire bool, retry bool) []uint64 {
	if cache.itemsstring.Check(key) {
		if checkexpire && syncops.QueueSyncMapCheckExpires(
			syncops.MapTypeHash,
			key,
			config.GetSettingsGeneral().CacheAutoExtend,
			config.GetSettingsGeneral().CacheDuration,
		) {
			return expiredResult(cache.itemsstring, key, retry)
		}

		return cache.itemsstring.GetVal(key)
	}

	if retry {
		return getrefresh(cache.itemsstring, key, retry)
	}

	return nil
}

// expiredResult is what the cached getters return for an expired key: a fresh
// copy when the caller allows a refresh, otherwise nothing - mirroring
// getCachedArrayDirect instead of serving the stale slice.
func expiredResult[T comparable](s *syncops.SyncMap[[]T], key string, retry bool) []T {
	if retry {
		return forcerefresh(s, key)
	}

	return nil
}

// getCachedArrayDirect retrieves a cached array directly from a SyncMap without
// going through the syncops queue system. This is used internally by the cache
// refresh system and should not be used by external callers.
func getCachedArrayDirect[t comparable](
	c *syncops.SyncMap[[]t],
	key string,
	checkexpire bool,
	retry bool,
) []t {
	if c.Check(key) {
		if checkexpire {
			// For internal cache operations, we don't need to queue the operation
			// since this is likely being called from within the cache refresh system
			expired := c.CheckExpires(
				key,
				config.GetSettingsGeneral().CacheAutoExtend,
				config.GetSettingsGeneral().CacheDuration,
			)
			if expired {
				return nil
			}
		}

		return c.GetVal(key)
	}

	if retry {
		return getrefresh(c, key, retry)
	}

	return nil
}

// getrefresh retrieves the value associated with the given key from the SyncMap, and refreshes the
// cached value if the retry flag is set and the cached value is empty or the zero value of the
// generic type T.
func getrefresh[T comparable](s *syncops.SyncMap[[]T], key string, retry bool) []T {
	t := s.GetVal(key)
	if retry {
		if len(t) == 0 {
			return forcerefresh(s, key)
		}

		var x T

		if t[0] == x {
			return forcerefresh(s, key)
		}
	}

	return t
}

// forcerefresh retrieves and refreshes the cached value for a given key in a SyncMap.
// It triggers a cache refresh for the specified key and returns the updated value.
// The function is generic and works with any slice type that is comparable.
func forcerefresh[T comparable](s *syncops.SyncMap[[]T], key string) []T {
	RefreshCached(key, true)

	return s.GetVal(key)
}

// storeMapType updates or adds a value to a SyncMap with the given key, updating expiration time, value, and last scan timestamp.
// If the key already exists in the map, it updates the existing entry; otherwise, it adds a new entry.
// The function is generic and works with any slice type, logging a debug message during the process.
// This function should only be called from the single cache writer goroutine.
func storeMapType[t any](
	c *syncops.SyncMap[[]t],
	s string,
	val []t,
	expires, lastscan int64,
) {
	logger.Logtype("debug", 1).
		Str(strquery, s).
		Msg("refresh cache store")

	// WARNING: This function uses sequential SyncMap operations which may create race conditions
	// if called concurrently. It should only be called from single-threaded contexts.
	if c.Check(s) {
		// Use syncops for atomic operations to prevent race conditions
		mapType := getMapTypeForSyncMap(c)
		if mapType != "" {
			if !syncops.QueueSyncMapUpdateExpire(mapType, s, expires) ||
				!syncops.QueueSyncMapUpdateVal(mapType, s, val) ||
				!syncops.QueueSyncMapUpdateLastscan(mapType, s, lastscan) {
				logger.Logtype("error", 1).
					Str("key", s).
					Msg("refresh cache store failed - cached value not updated")
			}
		} else {
			// Log error if map type cannot be determined
			logger.Logtype("error", 1).
				Str("key", s).
				Msg("Unable to determine MapType for SyncMap in storeMapType")
		}

		return
	}

	// Use syncops for Add operation as well
	mapType := getMapTypeForSyncMap(c)
	if mapType != "" {
		if !syncops.QueueSyncMapAdd(mapType, s, val, expires, false, lastscan) {
			logger.Logtype("error", 1).
				Str("key", s).
				Msg("refresh cache store failed - cached value not added")
		}
	} else {
		// Log error if map type cannot be determined
		logger.Logtype("error", 1).
			Str("key", s).
			Msg("Unable to determine MapType for SyncMap in storeMapType Add")
	}
}

// getMapTypeForSyncMap determines the MapType for a given SyncMap pointer.
func getMapTypeForSyncMap(c any) syncops.MapType {
	switch c {
	case cache.itemsstring:
		return syncops.MapTypeHash
	case cache.itemstwostring:
		return syncops.MapTypeTwoString
	case cache.itemsthreestring:
		return syncops.MapTypeThreeString
	case cache.itemstwoint:
		return syncops.MapTypeTwoInt
	default:
		return ""
	}
}

// CheckcachedTitleHistory checks if the given title exists in the
// movie_histories table. It first checks the file cache if enabled,
// otherwise queries the database. Returns true if the title exists, false
// otherwise.
func CheckcachedTitleHistory(isType uint, file *string) bool {
	if config.GetSettingsGeneral().UseHistoryCache {
		return SlicesCacheContains(isType, logger.CacheHistoryTitle, file)
	}

	return Getdatarow[uint](
		false,
		mtstrings.GetStringsMap(isType, logger.DBCountHistoriesByTitle),
		file,
	) >= 1
}

// CheckcachedURLHistory checks if the given URL exists in the
// movie_histories table. It first checks the file cache if enabled,
// otherwise queries the database. Returns true if the URL exists, false
// otherwise.
func CheckcachedURLHistory(isType uint, file *string) bool {
	if config.GetSettingsGeneral().UseHistoryCache {
		return SlicesCacheContains(isType, logger.CacheHistoryURL, file)
	}

	return Getdatarow[uint](
		false,
		mtstrings.GetStringsMap(isType, logger.DBCountHistoriesByURL),
		file,
	) >= 1
}

// InvalidateImdbStmt clears all cached prepared statements.
// Since we use Ristretto which doesn't track IMDB vs non-IMDB statements,
// we clear all statements and let them be re-prepared on demand.
//
// The caller must hold the readWriteMu write lock: Clear closes every cached
// statement (OnEvict), and every user of a cached statement holds the read
// lock from getXStmt until its rows are consumed, so the write lock is what
// guarantees no goroutine is between fetching a statement and using it.
func InvalidateImdbStmt() {
	if cache.ristrettoStmt != nil {
		cache.ristrettoStmt.Clear()
	}
}

// getregexP returns a compiled regular expression based on the provided key.
// It supports the following keys:
//
// "RegexSeriesTitle": Matches a series title with optional season and episode information.
// "RegexSeriesTitleDate": Matches a series title with a date.
// "RegexSeriesIdentifier": Matches a series identifier (season and episode or date).
// For any other key, it returns a regular expression compiled from the key string.
func getregexP(key string) *regexp.Regexp {
	switch key {
	case "RegexSeriesTitle":
		return regexp.MustCompile(
			`^(.*)(?i)(?:(?:\.| - |-)s?[0-9]{1,4}((?:(?:(?: )?-?(?: )?[ex-][0-9]{1,3})+))|(\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2})(?:[^0-9]|$))`,
		)

	case "RegexSeriesTitleDate":
		return regexp.MustCompile(
			`^(.*)(?i)(?:\.|-| |_)(\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2})(?:[^0-9]|$)`,
		)

	case "RegexSeriesIdentifier":
		return regexp.MustCompile(
			`(?i)s?[0-9]{1,4}((?:(?:(?: )?-?(?: )?[ex-][0-9]{1,3})+))|(\d{2,4}(?:\.|-| |_)\d{1,2}(?:\.|-| |_)\d{1,2})(?:\b|_)`,
		)

	default:
		return regexp.MustCompile(key)
	}
}

// RunRetRegex returns the indexes of the last submatch found in matchfor
// using the compiled regular expression stored in the global cache under key.
// If useall is true, it returns the indexes of the last submatch from all
// matches found, otherwise it returns the indexes of the first submatch.
// If no matches are found, it returns nil.
func RunRetRegex(key string, matchfor string, useall bool) []int {
	if useall {
		matches := findAllStringSubmatchIndex(key, matchfor)
		if len(matches) < 1 || len(matches[len(matches)-1]) < 1 {
			return nil
		}

		return matches[len(matches)-1]
	}

	return findStringSubmatchIndex(key, matchfor)
}

// findAllStringSubmatchIndex returns all string submatch indexes for a given key and matchfor string
// with a maximum of 10 matches. It first attempts to use a cached precompiled
// regular expression, falling back to compiling a new regular expression if needed.
// Returns a slice of string submatch indexes or nil if no matches are found.
func findAllStringSubmatchIndex(key string, matchfor string) [][]int {
	rgx := globalCache.setRegexp(key, globalCache.defaultextension)
	return rgx.FindAllStringSubmatchIndex(matchfor, 10)
}

// findStringSubmatchIndex returns the first string submatch index for a given key and matchfor string.
// It first attempts to use a cached precompiled regular expression, falling back to
// compiling a new regular expression if needed. Returns a slice of string submatch indexes
// or nil if no matches are found.
func findStringSubmatchIndex(key string, matchfor string) []int {
	rgx := globalCache.setRegexp(key, globalCache.defaultextension)
	return rgx.FindStringSubmatchIndex(matchfor)
}

// RegexGetMatchesFind checks if the regular expression matches the input
// string at least mincount times. It returns true if there are at least
// mincount matches, false otherwise. The regular expression is retrieved
// from the global cache.
func RegexGetMatchesFind(key, matchfor string, mincount int) bool {
	if mincount == 1 {
		return len(findStringIndex(key, matchfor)) >= 1
	}

	return len(findAllStringIndex(key, matchfor, mincount)) >= mincount
}

// findStringIndex returns the first string index match for a given key and matchfor string.
// It first attempts to use a cached precompiled regular expression, falling back to
// compiling a new regular expression if needed. Returns a slice of string index matches
// or nil if no matches are found.
func findStringIndex(key string, matchfor string) []int {
	rgx := globalCache.setRegexp(key, globalCache.defaultextension)
	return rgx.FindStringIndex(matchfor)
}

// findAllStringIndex returns all string index matches for a given key and matchfor string
// with a minimum count of matches specified. It first attempts to use a cached precompiled
// regular expression, falling back to compiling a new regular expression if needed.
// Returns a slice of string index matches or nil if no matches are found.
func findAllStringIndex(key string, matchfor string, mincount int) [][]int {
	rgx := globalCache.setRegexp(key, globalCache.defaultextension)
	return rgx.FindAllStringIndex(matchfor, mincount)
}

// getmatches returns the indexes of the first submatch found in matchfor
// using the compiled regular expression stored in cache under key. If cached
// is false, it will compile the regex and find matches without caching.
func getmatches(cached bool, key, matchfor string) []int {
	if !cached {
		return regexp.MustCompile(key).FindStringSubmatchIndex(matchfor)
	}

	return RunRetRegex(key, matchfor, false)
}

// RegexGetMatchesStr1Str2 returns the first and second submatches found in the
// input string 'matchfor' using the regular expression stored in the cache
// under the key 'key'. If 'cached' is true, the cached regular expression is
// used, otherwise a new one is compiled. The function returns the first and
// second submatches as strings, or empty strings if no matches or less than
// two submatches are found.
func RegexGetMatchesStr1Str2(cached bool, key, matchfor string) (string, string) {
	matches := getmatches(cached, key, matchfor)
	switch {
	case len(matches) == 0:
		return "", ""
	case len(matches) >= 6:
		if matches[3] != -1 && matches[5] != -1 {
			return matchfor[matches[2]:matches[3]], matchfor[matches[4]:matches[5]]
		}

		if matches[3] == -1 && matches[5] != -1 {
			return "", matchfor[matches[4]:matches[5]]
		}

		if matches[3] != -1 {
			return matchfor[matches[2]:matches[3]], ""
		}

	case len(matches) >= 4:
		if matches[3] != -1 {
			return matchfor[matches[2]:matches[3]], ""
		}

	default:
		return "", ""
	}

	return "", ""
}

// startJanitor starts the background cache janitor goroutine with proper cleanup.
func startJanitor() {
	if janitorActive {
		return
	}

	//nolint:fatcontext // a fresh context from Background, nothing nested
	cache.janitorCtx, cache.janitorCancel = context.WithCancel(
		context.Background(),
	)
	cache.janitor = time.NewTimer(cache.interval)
	janitorActive = true

	go func() {
		defer func() {
			janitorActive = false

			if cache.janitor != nil {
				cache.janitor.Stop()
			}
		}()

		for {
			select {
			case <-cache.janitorCtx.Done():
				return
			case <-cache.janitor.C:
				now := time.Now().UnixNano()
				syncops.QueueSyncMapDeleteFuncExpires(syncops.MapTypeHash, func(d int64) bool {
					return d != 0 && now >= d
				})
				syncops.QueueSyncMapDeleteFuncExpires(
					syncops.MapTypeThreeString,
					func(d int64) bool {
						return d != 0 && now >= d
					},
				)
				syncops.QueueSyncMapDeleteFuncExpires(syncops.MapTypeTwoInt, func(d int64) bool {
					return d != 0 && now >= d
				})
				syncops.QueueSyncMapDeleteFuncExpires(syncops.MapTypeTwoString, func(d int64) bool {
					return d != 0 && now >= d
				})
				dropOrphanedIndexes()

				select {
				case <-cache.janitorCtx.Done():
					return
				default:
					cache.janitor.Reset(cache.interval)
				}
			}
		}
	}()
}

// dropOrphanedIndexes removes index entries whose cached slice is gone (e.g.
// expired by the janitor). Lookups treat an existing index as authoritative,
// so an orphaned one would keep answering from data that was dropped.
func dropOrphanedIndexes() {
	cache.indexThreeStringByStr3.DeleteKeyFunc(
		func(k string) bool { return !cache.itemsthreestring.Check(k) },
	)
	cache.indexThreeStringByNum2.DeleteKeyFunc(
		func(k string) bool { return !cache.itemsthreestring.Check(k) },
	)
	cache.indexTwoStringByStr1.DeleteKeyFunc(
		func(k string) bool { return !cache.itemstwostring.Check(k) },
	)
	cache.indexStringSet.DeleteKeyFunc(func(k string) bool { return !cache.itemsstring.Check(k) })
	cache.indexTwoIntComposite.DeleteKeyFunc(
		func(k string) bool { return !cache.itemstwoint.Check(k) },
	)
}

// getexpireskey returns the expiration time in nanoseconds for the given cache key
// and duration. Special cases like 0 duration or predefined keys will not expire.
// func getexpireskey(duration time.Duration) int64 {
// 	return time.Now().Add(duration).UnixNano()
// }

// startCacheWriter starts the single cache writer goroutine to serialize cache operations
// Old cache writer functions removed - functionality moved to syncops package

// NewCache creates a new cache instance with proper initialization.
// cleaningInterval specifies the interval to clean up expired cache entries.
// extension specifies the default expiration duration to use for cached items.
// It initializes the cache and starts a goroutine to clean up expired entries
// based on the cleaningInterval. Uses sync.Once to ensure single initialization.
func NewCache(cleaningInterval, extension time.Duration) {
	initOnce.Do(func() {
		if cleaningInterval >= 1 {
			cache.interval = cleaningInterval

			startJanitor() // for cache items
		}

		// Initialize Ristretto caches for regex and SQL statements
		var err error

		// Regex cache. Entries are stored with cost 1, so MaxCost is an entry
		// count (~10M) - effectively unbounded; eviction never triggers in practice.
		cache.ristrettoRegex, err = ristretto.NewCache(&ristretto.Config[string, *regexp.Regexp]{
			NumCounters: 100_000,  // 10x expected items
			MaxCost:     10 << 20, // 10MB
			BufferItems: 64,
			Metrics:     false,
			OnEvict: func(_ *ristretto.Item[*regexp.Regexp]) {
				// Regex patterns don't need cleanup
			},
		})
		if err != nil {
			logger.Logtype("error", 1).Err(err).Msg("Failed to initialize Ristretto regex cache")
		}

		// SQL statement cache. Entries are stored with cost 1, so MaxCost is an
		// entry count (~10M) - effectively unbounded; eviction never triggers in
		// practice (which also avoids closing a statement while it is in use).
		cache.ristrettoStmt, err = ristretto.NewCache(&ristretto.Config[string, *sqlx.Stmt]{
			NumCounters: 100_000,
			MaxCost:     10 << 20,
			BufferItems: 64,
			Metrics:     false,
			OnEvict: func(item *ristretto.Item[*sqlx.Stmt]) {
				// Close SQL statement on eviction
				if item.Value != nil {
					item.Value.Close()
				}
			},
		})
		if err != nil {
			logger.Logtype("error", 1).Err(err).Msg("Failed to initialize Ristretto stmt cache")
		}

		// Initialize hybrid index SyncMaps
		cache.indexThreeStringByStr3 = syncops.NewSyncMap[map[string]*syncops.DbstaticThreeStringTwoInt](
			20,
		)
		cache.indexThreeStringByNum2 = syncops.NewSyncMap[map[uint]*syncops.DbstaticThreeStringTwoInt](
			20,
		)
		cache.indexTwoIntComposite = syncops.NewSyncMap[map[string]*syncops.DbstaticOneStringTwoInt](
			20,
		)
		cache.indexTwoStringByStr1 = syncops.NewSyncMap[map[string][]*syncops.DbstaticTwoStringOneInt](
			20,
		)
		cache.indexStringSet = syncops.NewSyncMap[map[uint64]struct{}](20)

		// Initialize syncops and register all SyncMaps
		syncops.InitSyncOps()
		syncops.RegisterSyncMap(syncops.MapTypeHash, cache.itemsstring)
		syncops.RegisterSyncMap(syncops.MapTypeTwoInt, cache.itemstwoint)
		syncops.RegisterSyncMap(syncops.MapTypeThreeString, cache.itemsthreestring)
		syncops.RegisterSyncMap(syncops.MapTypeTwoString, cache.itemstwostring)

		globalCache = &globalcache{
			defaultextension: extension,
		}
	})
}

// SetStaticRegexp sets a static regular expression in the global cache.
// The regular expression can be used for fast matching without compiling it every time.
// This function pre-compiles regex patterns and stores them in the global cache to avoid
// the overhead of compilation during media processing. Used extensively for parsing
// movie/series titles, quality detection, and file pattern matching.
func SetStaticRegexp(key string) {
	globalCache.setStaticRegexp(key)
}

// GetCachedRegexp returns the compiled regexp for the given pattern,
// compiling and caching it permanently on first call.
func GetCachedRegexp(pattern string) *regexp.Regexp {
	return globalCache.setRegexp(pattern, 0)
}

// StopCache gracefully shuts down the cache janitor goroutine and cleans up resources.
// This function should be called during application shutdown to prevent goroutine leaks.
func StopCache() {
	if cache.janitorCancel != nil {
		cache.janitorCancel()
	}

	if cache.janitor != nil {
		cache.janitor.Stop()
	}

	// Close Ristretto caches
	if cache.ristrettoRegex != nil {
		cache.ristrettoRegex.Close()
	}

	if cache.ristrettoStmt != nil {
		cache.ristrettoStmt.Close()
	}

	// Shutdown syncops manager
	syncops.Shutdown()
}

// DeleteCacheEntry removes a specific key from all cache types.
// This function is thread-safe and uses the syncops system.
func DeleteCacheEntry(key string) {
	// Delete from all SyncMaps
	syncops.QueueSyncMapDelete(syncops.MapTypeHash, key)
	syncops.QueueSyncMapDelete(syncops.MapTypeTwoInt, key)
	syncops.QueueSyncMapDelete(syncops.MapTypeThreeString, key)
	syncops.QueueSyncMapDelete(syncops.MapTypeTwoString, key)

	// Delete from all index maps
	cache.indexThreeStringByStr3.Delete(key)
	cache.indexThreeStringByNum2.Delete(key)
	cache.indexTwoStringByStr1.Delete(key)
	cache.indexStringSet.Delete(key)
	cache.indexTwoIntComposite.Delete(key)

	if cache.ristrettoStmt != nil {
		cache.ristrettoStmt.Del(key)
	}
}

// ClearCacheType drops one cache (a cacheDispatchMap key such as
// logger.CacheMovie) together with its indexes; it is reloaded on next use.
// Only that cache is touched: clearing every entry of the same SyncMap kind
// would also wipe unrelated caches (e.g. all file and history caches).
func ClearCacheType(cacheType string) {
	if _, ok := cacheDispatchMap[cacheType]; !ok {
		return
	}

	DeleteCacheEntry(cacheType)
}
