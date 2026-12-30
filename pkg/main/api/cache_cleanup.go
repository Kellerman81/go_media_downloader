package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
)

// The file cache cleanup removes cached covers, episode thumbnails and
// converted subtitles nothing refers to any more. Everything it removes is
// rebuilt on demand.

// cacheCleanupJob is the scheduler's name of the cleanup.
const cacheCleanupJob = "CleanupFileCache"

// tempMaxAge: temporary files and conversion folders older than this are
// left over from a crash or restart.
const tempMaxAge = time.Hour

// coverOwners are the tables whose rows a cached cover belongs to, by the
// kind in its file name (<kind>-<id>-<hash>.<ext>): the list entries of a
// db* row (the library, calendar and player only show those), or the
// episode file of a thumbnail.
var coverOwners = map[string]struct{ table, column string }{
	"movie":     {"movies", "dbmovie_id"},
	"series":    {"series", "dbserie_id"},
	"album":     {"albums", "dbalbum_id"},
	"audiobook": {"audiobooks", "dbaudiobook_id"},
	"book":      {"books", "dbbook_id"},
	"comic":     {"comics", "dbcomic_id"},
	"epthumb":   {"serie_episode_files", "id"},
}

func init() {
	utils.RegisterGlobalJob(cacheCleanupJob, func(ctx context.Context) error {
		_, err := CleanupFileCache(ctx)
		return err
	})
}

// @Summary      Clean up the file cache
// @Description  Removes cached covers and episode thumbnails no list entry or episode file has any more, converted subtitles of removed or replaced files, and leftover temporary files. Everything removed is rebuilt when needed. The request waits until done.
// @Tags         cache
// @Param        apikey query     string    true  "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsondata{data=cacheCleanupResult}  "Removed files per kind (aged: past their folder's cache_keep_days) and the bytes freed"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      500  {object}  Jsonerror  "The cache folder can't be read"
// @Router       /api/cache/cleanupfiles [get].
func apiCacheCleanupFiles(ctx *gin.Context) {
	res, err := CleanupFileCache(ctx)
	if err != nil {
		sendJSONError(ctx, http.StatusInternalServerError, err.Error())

		return
	}

	sendJSONResponse(ctx, http.StatusOK, res)
}

// cacheCleanupResult counts what a cleanup removed.
type cacheCleanupResult struct {
	Covers    int   `json:"covers"`
	Subtitles int   `json:"subtitles"`
	Temp      int   `json:"temp"`
	Aged      int   `json:"aged"` // files past their folder's cache_keep_days
	Bytes     int64 `json:"bytes"`
}

// CleanupFileCache removes orphaned cover and subtitle cache files.
func CleanupFileCache(ctx context.Context) (cacheCleanupResult, error) {
	var res cacheCleanupResult

	if err := cleanupCovers(ctx, &res); err != nil {
		return res, err
	}

	err := cleanupSubs(ctx, &res)

	cleanupSprites(ctx, &res)
	cleanupAged(ctx, &res, time.Now())

	logger.Logtype("info", 0).
		Int("covers", res.Covers).
		Int("subtitles", res.Subtitles).
		Int("temp", res.Temp).
		Int("aged", res.Aged).
		Int64("bytes", res.Bytes).
		Msg("File cache cleanup finished")

	return res, err
}

// removeCached deletes a cache file or folder and counts its size.
func removeCached(path string, info os.FileInfo, res *cacheCleanupResult) bool {
	size := info.Size()
	if info.IsDir() {
		size = 0
		filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					size += fi.Size()
				}
			}

			return nil
		})
	}

	if err := os.RemoveAll(path); err != nil {
		logger.Logtype("warn", 1).Err(err).Str("file", path).Msg("File cache cleanup: can't remove")

		return false
	}

	res.Bytes += size

	return true
}

// coverOwnerIDs returns the ids a kind's covers may belong to; ok is false
// when they couldn't be read completely (nothing is removed then).
func coverOwnerIDs(kind string) (map[uint64]struct{}, bool) {
	o := coverOwners[kind]
	query := logger.JoinStrings(
		"SELECT DISTINCT ",
		o.column,
		" FROM ",
		o.table,
		" WHERE ",
		o.column,
		" > 0",
	)

	want := database.Getdatarow[uint](
		false,
		logger.JoinStrings("SELECT count() FROM (", query, ")"),
	)
	ids := database.GetrowsN[uint64](false, want, query)

	if uint(len(ids)) != want {
		return nil, false
	}

	set := make(map[uint64]struct{}, len(ids))
	for idIndex := range ids {
		set[ids[idIndex]] = struct{}{}
	}

	return set, true
}

// parseCoverName splits <kind>-<id>.<ext> and its thumbnail
// <kind>-<id>-t400.jpg (cachedCoverWith, coverThumb).
func parseCoverName(name string) (string, uint64, bool) {
	if filepath.Ext(name) == ".tmp" {
		return "", 0, false
	}

	kind, id, ok := strings.Cut(
		strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "-t400"),
		"-",
	)
	if !ok {
		return "", 0, false
	}

	n, err := strconv.ParseUint(id, 10, 64)

	return kind, n, err == nil
}

func cleanupCovers(ctx context.Context, res *cacheCleanupResult) error {
	entries, err := os.ReadDir(coverCacheDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	owners := make(map[string]map[uint64]struct{})
	skip := make(map[string]bool)

	for entryIndex := range entries {
		e := entries[entryIndex]

		if err := ctx.Err(); err != nil {
			return err
		}

		info, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}

		path := filepath.Join(coverCacheDir(), e.Name())

		// storeCover's partial downloads.
		if filepath.Ext(e.Name()) == ".tmp" {
			if time.Since(info.ModTime()) > tempMaxAge && removeCached(path, info, res) {
				res.Temp++
			}

			continue
		}

		kind, id, ok := parseCoverName(e.Name())
		if _, known := coverOwners[kind]; !ok || !known || skip[kind] {
			continue
		}

		set, loaded := owners[kind]
		if !loaded {
			if set, ok = coverOwnerIDs(kind); !ok {
				logger.Logtype("warn", 0).
					Str("type", kind).
					Msg("File cache cleanup: can't read the entries, covers kept")

				skip[kind] = true

				continue
			}

			owners[kind] = set
		}

		if _, used := set[id]; !used && removeCached(path, info, res) {
			res.Covers++
		}
	}

	// Chosen covers of entries that are gone.
	chosen, _ := os.ReadDir(coverChosenDir())
	for chosenIndex := range chosen {
		e := chosen[chosenIndex]
		kind, id, ok := parseCoverName(e.Name())
		set, loaded := owners[kind]

		if !ok || e.IsDir() || skip[kind] {
			continue
		}

		if _, known := coverOwners[kind]; !known {
			continue
		}

		if !loaded {
			if set, ok = coverOwnerIDs(kind); !ok {
				skip[kind] = true
				continue
			}

			owners[kind] = set
		}

		info, err := e.Info()
		if _, used := set[id]; !used && err == nil &&
			removeCached(filepath.Join(coverChosenDir(), e.Name()), info, res) {
			res.Covers++
		}
	}

	return nil
}

// subGroup is the cache of one subtitle source.
type subGroup struct {
	src   string   // from the .src file
	files []string // <key>-<mod ns>-<stream>.json
}

func cleanupSubs(ctx context.Context, res *cacheCleanupResult) error {
	dir := subCacheDir()

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	groups := make(map[string]*subGroup)
	group := func(key string) *subGroup {
		if groups[key] == nil {
			groups[key] = &subGroup{}
		}

		return groups[key]
	}

	infos := make(map[string]os.FileInfo)

	for entryIndex := range entries {
		e := entries[entryIndex]

		info, err := e.Info()
		if err != nil {
			continue
		}

		name, path := e.Name(), filepath.Join(dir, e.Name())

		infos[name] = info

		switch {
		case e.IsDir():
			// convertSubs' work folders.
			if strings.HasPrefix(name, "convert-") && time.Since(info.ModTime()) > tempMaxAge &&
				removeCached(path, info, res) {
				res.Temp++
			}

		case filepath.Ext(name) == subSourceExt:
			if b, err := os.ReadFile(path); err == nil {
				group(strings.TrimSuffix(name, subSourceExt)).src = string(b)
			}

		case filepath.Ext(name) == ".json":
			key, _, ok := strings.Cut(name, "-")
			if !ok {
				// Named by a hash of everything before 2026-11-15: not
				// traceable to its file.
				if removeCached(path, info, res) {
					res.Subtitles++
				}

				continue
			}

			group(key).files = append(group(key).files, name)
		}
	}

	for key, g := range groups {
		if err := ctx.Err(); err != nil {
			return err
		}

		current := subCurrentPrefix(key, &g.src)

		kept := 0

		names := g.files
		for nameIndex := range names {
			name := names[nameIndex]
			if current != "" && strings.HasPrefix(name, current) {
				kept++
				continue
			}

			if removeCached(filepath.Join(dir, name), infos[name], res) {
				res.Subtitles++
			}
		}

		// The source note of a source without conversions; a fresh one may
		// belong to a conversion still running.
		srcName := logger.JoinStrings(key, subSourceExt)
		if info := infos[srcName]; kept == 0 && info != nil &&
			(len(g.files) > 0 || time.Since(info.ModTime()) > tempMaxAge) {
			removeCached(filepath.Join(dir, srcName), info, res)
		}
	}

	return nil
}

// subCurrentPrefix is the name prefix of the still valid conversions of a
// source ("" for none): the file exists unchanged and, unless it is a
// subtitle file next to a video, is a downloaded movie or episode.
func subCurrentPrefix(key string, src *string) string {
	if *src == "" || subSourceKey(*src) != key {
		return ""
	}

	st, err := os.Stat(*src)
	if err != nil {
		return ""
	}

	if !subFileExts[strings.ToLower(filepath.Ext(*src))] && !database.Getdatarow[bool](
		false,
		"SELECT EXISTS(SELECT 1 FROM movie_files WHERE location = ?) OR EXISTS(SELECT 1 FROM serie_episode_files WHERE location = ?)",
		src,
		src,
	) {
		return ""
	}

	return logger.JoinStrings(key, "-", strconv.FormatInt(st.ModTime().UnixNano(), 10), "-")
}

// cacheKeepDays are the days of cache_keep_days by folder key; entries
// without a positive number are left out.
func cacheKeepDays() map[string]int {
	out := make(map[string]int)

	entries := config.GetSettingsGeneral().CacheKeepDays
	for entryIndex := range entries {
		entry := entries[entryIndex]
		key, value, ok := strings.Cut(entry, "=")

		if n, err := strconv.Atoi(strings.TrimSpace(value)); ok && err == nil && n > 0 {
			out[strings.ToLower(strings.TrimSpace(key))] = n
		}
	}

	return out
}

// cleanupAged removes the files of the cache folders with a retention
// (cache_keep_days) that were made longer ago, leaving kept subfolders.
// Karaoke instrumentals count from their last play and leave a mark
// (karaokeAgedMark).
func cleanupAged(ctx context.Context, res *cacheCleanupResult, now time.Time) {
	cleanupAgedFolder(ctx, res, now, "")
}

// cleanupAgedFolder is cleanupAged for the folder of that key ("" all).
func cleanupAgedFolder(ctx context.Context, res *cacheCleanupResult, now time.Time, only string) {
	days := cacheKeepDays()
	if len(days) == 0 {
		return
	}

	cd := currentCacheDirs()

	entries, err := os.ReadDir(cd.root)
	if err != nil {
		return
	}

	for entryIndex := range entries {
		e := entries[entryIndex]
		f, known := cd.folderOf(e.Name())

		if !e.IsDir() || !known || f.key == "" || days[f.key] == 0 ||
			(only != "" && f.key != only) {
			continue
		}

		root := filepath.Join(cd.root, e.Name())
		cutoff := now.AddDate(0, 0, -days[f.key])

		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return ctx.Err()
			}

			if d.IsDir() {
				if filepath.Dir(path) == root && logger.SlicesContainsI(f.keep, d.Name()) {
					return filepath.SkipDir
				}

				return nil
			}

			if f.key == "karaoke" && strings.HasSuffix(path, ".aged") {
				return nil
			}

			if info, err := d.Info(); err == nil && info.Mode().IsRegular() &&
				info.ModTime().Before(cutoff) &&
				removeCached(path, info, res) {
				res.Aged++

				if f.key == "karaoke" && strings.HasSuffix(path, ".audio") {
					_ = os.WriteFile(karaokeAgedMark(path), nil, 0o644)
				}
			}

			return nil
		})
	}
}
