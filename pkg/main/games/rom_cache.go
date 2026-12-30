package games

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// A game EmulatorJS gets packed (DOSBox Pure's .dosz in a zip, an unpacked
// folder as a zip) is built once into the cache folder "gamepacks" beside
// the cover cache and sent from there: with its size, so the browser shows
// the progress and proxies see a plain file, and resumable. A package
// unused for packMaxAge is deleted.

// packFormat is part of the cache key: raise it when the packing changes.
const packFormat = "2"

const packMaxAge = 30 * 24 * time.Hour

var packLocks sync.Map // cache file -> *sync.Mutex

// packDir is the cache folder of the packages.
func packDir() string {
	dir := "./cache/covers"
	if g := config.GetSettingsGeneral(); g != nil && g.CoverCacheDir != "" {
		dir = g.CoverCacheDir
	}

	return filepath.Join(filepath.Dir(filepath.Clean(dir)), "gamepacks")
}

// PackKey is the cache key of a package: the game file's state, the
// launch config's (when there is one) and how it is packed (as).
func PackKey(location string, size, mtime int64, as, launchConf string) string {
	h := sha256.New()

	fmt.Fprintf(h, "%s|%s|%d|%d|%s|%s", packFormat, location, size, mtime, as, launchConf)

	if launchConf != "" {
		if st, err := os.Stat(launchConf); err == nil {
			fmt.Fprintf(h, "|%d|%d", st.Size(), st.ModTime().UnixNano())
		}
	}

	return hex.EncodeToString(h.Sum(nil))[:32]
}

// CachedPack returns the package of key, built by build when it isn't
// there yet (once at a time per package).
func CachedPack(key string, build func(io.Writer) error) (string, error) {
	dir := packDir()
	path := filepath.Join(dir, logger.JoinStrings(key, ".zip"))

	v, _ := packLocks.LoadOrStore(path, &sync.Mutex{})
	mu, ok := v.(*sync.Mutex)

	if !ok {
		mu = &sync.Mutex{}
	}

	mu.Lock()
	defer mu.Unlock()

	if _, err := os.Stat(path); err == nil {
		now := time.Now()

		_ = os.Chtimes(path, now, now)

		return path, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(dir, logger.JoinStrings(key, "-*.tmp"))
	if err != nil {
		return "", err
	}

	if err := build(tmp); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())

		return "", err
	}

	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())

		return "", err
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())

		return "", err
	}

	go prunePacks(dir)

	return path, nil
}

// prunePacks deletes the packages not used for packMaxAge and leftovers of
// builds that didn't finish.
func prunePacks(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for entryIndex := range entries {
		e := entries[entryIndex]
		info, err := e.Info()

		if err != nil || e.IsDir() {
			continue
		}

		age := time.Since(info.ModTime())
		if (filepath.Ext(e.Name()) != ".tmp" || age <= 24*time.Hour) && age <= packMaxAge {
			continue
		}

		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			logger.Logtype("debug", 0).
				Err(err).
				Str(logger.StrFile, e.Name()).
				Msg("Games: old package not removed")
		}
	}
}
