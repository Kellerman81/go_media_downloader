package games

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// The browser emulator is EmulatorJS (libretro cores compiled to
// WebAssembly). Its files (loader, scripts, the core of a system: ~1-30 MB
// each) are fetched from its CDN the first time a browser asks for them,
// kept next to the cover cache and served from there: nothing large in the
// repository or image, and after the first game of a system no internet.

// EJSVersion is the EmulatorJS release used until the Cache Manager
// installs another (EJSActiveVersion).
const EJSVersion = "4.2.3"

// ejsCDN is EmulatorJS's data folder of a release.
func ejsCDN(version string) string {
	return logger.JoinStrings("https://cdn.emulatorjs.org/", version, "/data/")
}

// EJSActiveVersion is the EmulatorJS release in use.
func EJSActiveVersion() string { return activeVersion("emulatorjs", EJSVersion) }

// InstallEJS switches to another EmulatorJS release once its loader is
// downloaded; the other files follow when a game asks for them.
func InstallEJS(ctx context.Context, version string) error {
	if !versionNameRe.MatchString(version) {
		return fmt.Errorf("emulatorjs: bad version %q", version)
	}

	dir := filepath.Join(filepath.Dir(ejsDir()), version)
	if _, err := cachedFetch(
		ctx,
		ejsClient,
		logger.JoinStrings(ejsCDN(version), "loader.js"),
		filepath.Join(dir, "loader.js"),
	); err != nil {
		return fmt.Errorf("emulatorjs %s: %w", version, err)
	}

	return setActiveVersion("emulatorjs", version)
}

// ejsPathRe are the file paths of EmulatorJS's data folder.
var ejsPathRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]+(/[A-Za-z0-9_.\-]+)*$`)

var (
	ejsClient = &http.Client{Timeout: 10 * time.Minute}
	ejsLocks  sync.Map // path -> *sync.Mutex
)

// ErrNoFile: the player has no such file (EmulatorJS asks for optional ones).
var ErrNoFile = errors.New("no such emulator file")

// ejsDir is where the files are kept.
func ejsDir() string {
	dir := "./cache/covers"
	if g := config.GetSettingsGeneral(); g != nil && g.CoverCacheDir != "" {
		dir = g.CoverCacheDir
	}

	return filepath.Join(filepath.Dir(filepath.Clean(dir)), "emulatorjs", EJSActiveVersion())
}

// EJSFile returns the local copy of a file of EmulatorJS's data folder,
// fetching it first when it isn't there.
func EJSFile(ctx context.Context, rel string) (string, error) {
	if !ejsPathRe.MatchString(rel) || strings.Contains(rel, "..") {
		return "", ErrNoFile
	}

	return cachedFetch(
		ctx,
		ejsClient,
		logger.JoinStrings(ejsCDN(EJSActiveVersion()), rel),
		filepath.Join(ejsDir(), filepath.FromSlash(rel)),
	)
}

// cachedFetch returns local, downloading src into it first when it isn't
// there. ErrNoFile: the server doesn't have it (remembered for a day).
func cachedFetch(ctx context.Context, client *http.Client, src, local string) (string, error) {
	if _, err := os.Stat(local); err == nil {
		return local, nil
	}

	// A file the server didn't have is remembered for a while.
	missing := logger.JoinStrings(local, ".missing")
	if st, err := os.Stat(missing); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		return "", ErrNoFile
	}

	lock, _ := ejsLocks.LoadOrStore(local, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()

	defer func() {
		lock.(*sync.Mutex).Unlock()
		ejsLocks.Delete(local)
	}()

	if _, err := os.Stat(local); err == nil {
		return local, nil
	}

	// The download goes on when the browser gives up: the next one gets it.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		return "", err
	}

	if resp.StatusCode == http.StatusNotFound {
		_ = os.WriteFile(missing, nil, 0o644)
		return "", ErrNoFile
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d for %s", resp.StatusCode, src)
	}

	tmp, err := os.CreateTemp(filepath.Dir(local), ".part-*")
	if err != nil {
		return "", err
	}

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())

		return "", err
	}

	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())

		return "", err
	}

	_ = os.Chmod(tmp.Name(), 0o644)

	return local, os.Rename(tmp.Name(), local)
}

// BiosFile is the BIOS archive of a game's system: <system folder>/bios/
// <folder name>.zip, else the only file there ("" none).
func BiosFile(location string) string {
	for d, iteration := filepath.Dir(location), 0; iteration < 3; d, iteration = filepath.Dir(d), iteration+1 {
		bios := filepath.Join(d, "bios")

		entries, err := os.ReadDir(bios)
		if err != nil {
			continue
		}

		var files []fs.DirEntry

		for entryIndex := range entries {
			e := entries[entryIndex]
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				files = append(files, e)
			}
		}

		for fileIndex := range files {
			e := files[fileIndex]
			if strings.EqualFold(
				strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())),
				filepath.Base(d),
			) {
				return filepath.Join(bios, e.Name())
			}
		}

		if len(files) == 1 {
			return filepath.Join(bios, files[0].Name())
		}

		return ""
	}

	return ""
}

// CoverThumb is a 360 px WebP of a game's cover, made once in the cache
// (never next to the collection's files).
func CoverThumb(ctx context.Context, g *database.Game) (string, error) {
	if g.Cover == "" {
		return "", ErrNoFile
	}

	st, err := os.Stat(g.Cover)
	if err != nil {
		return "", err
	}

	out := filepath.Join(filepath.Dir(ejsDir()), "..", "gamecovers", fmt.Sprintf("%02x", g.ID%256),
		fmt.Sprintf("%d-%x.webp", g.ID, st.ModTime().Unix()))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}

	dir, err := os.MkdirTemp(filepath.Dir(out), ".game-cover-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	tmp := filepath.Join(dir, "preview.webp")

	cmd := exec.CommandContext(
		ctx,
		ffmpeg,
		"-hide_banner",
		"-loglevel",
		"error",
		"-y",
		"-filter_threads", "1",
		"-threads", "1",
		"-i",
		g.Cover,
		"-vf",
		"scale=360:360:force_original_aspect_ratio=decrease:flags=lanczos",
		"-frames:v",
		"1",
		"-threads", "1",
		"-c:v",
		"libwebp",
		"-quality",
		"80",
		tmp,
	)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(msg)))
	}

	return out, os.Rename(tmp, out)
}
