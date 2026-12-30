package api

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// Jellyfin's web client (jellyfin-web) under /jellyfin/web: the browser,
// the Jellyfin app for LG TVs and the official iPhone app show it. It isn't
// part of this program (GPL, 60 MB): while the Jellyfin API is on, it is
// loaded once from Jellyfin's server package of the version the API
// answers as, into a folder next to the cover cache.

const jfWebPrefix = "jellyfin/jellyfin-web/"

// jfWebURL replaces Jellyfin's server package in tests.
var jfWebURL string

// jfWebSource is Jellyfin's server package of a version, with the web client.
func jfWebSource(version string) string {
	if jfWebURL != "" {
		return jfWebURL
	}

	return logger.JoinStrings(
		"https://repo.jellyfin.org/files/server/portable/stable/v",
		version,
		"/any/jellyfin_",
		version,
		".tar.gz",
	)
}

// jfWebVersionFile names the web client version the Cache Manager installed.
func jfWebVersionFile() string {
	return filepath.Join(filepath.Dir(filepath.Clean(coverCacheDir())), "jellyfin-web.version")
}

// jfWebVersion is the Jellyfin version of the web client and the one the
// API answers as: the installed one, else jfVersion. An installed version
// whose folder is gone (emptied) falls back too.
func jfWebVersion() string {
	if b, err := os.ReadFile(jfWebVersionFile()); err == nil {
		v := strings.TrimSpace(string(b))
		if _, ok := cacheVersionParts(
			v,
		); ok &&
			fileExists(filepath.Join(jfWebDirOf(v), "index.html")) {
			return v
		}
	}

	return jfVersion
}

// jfWebDirOf is the folder of a version's web client (next to the cover
// cache, like the HLS conversions).
func jfWebDirOf(version string) string {
	return filepath.Join(
		filepath.Dir(filepath.Clean(coverCacheDir())),
		logger.JoinStrings("jellyfin-web-", version),
	)
}

// jfWebDir is the web client's folder.
func jfWebDir() string { return jfWebDirOf(jfWebVersion()) }

// installJellyfinWeb loads the web client of another Jellyfin version and
// switches to it (the Cache Manager's update).
func installJellyfinWeb(ctx context.Context, version string) error {
	if _, ok := cacheVersionParts(version); !ok || strings.ContainsAny(version, "/\\") {
		return fmt.Errorf("jellyfin: bad version %q", version)
	}

	if !fileExists(filepath.Join(jfWebDirOf(version), "index.html")) {
		if err := downloadJellyfinWebVersion(ctx, version); err != nil {
			return err
		}
	}

	return os.WriteFile(jfWebVersionFile(), []byte(logger.JoinStrings(version, "\n")), 0o644)
}

// jfWebReady reports whether the web client is there.
func jfWebReady() bool {
	_, err := os.Stat(filepath.Join(jfWebDir(), "index.html"))
	return err == nil
}

var (
	jfWebOnce    sync.Once
	jfWebLoading atomic.Bool
)

// StartJellyfinWeb loads the web client while the Jellyfin API is on and it
// is missing (checked every 10 minutes, so a failed download is retried).
func StartJellyfinWeb() {
	jfWebOnce.Do(func() {
		go func() {
			for {
				if config.GetSettingsGeneral().ServeJellyfin && !jfWebReady() {
					jfWebLoading.Store(true)

					if err := downloadJellyfinWeb(context.Background()); err != nil {
						logger.Logtype("warn", 0).
							Err(err).
							Str("url", jfWebSource(jfWebVersion())).
							Msg("Jellyfin web client not loaded, retried in 10 minutes")
					} else {
						logger.Logtype("info", 0).
							Str("dir", jfWebDir()).
							Msg("Jellyfin web client loaded")
					}

					jfWebLoading.Store(false)
				}

				time.Sleep(10 * time.Minute)
			}
		}()
	})
}

// downloadJellyfinWeb extracts the web client of the server package into a
// new folder, then moves it in place.
func downloadJellyfinWeb(ctx context.Context) error {
	return downloadJellyfinWebVersion(ctx, jfWebVersion())
}

// downloadJellyfinWebVersion loads the web client of a Jellyfin version.
func downloadJellyfinWebVersion(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jfWebSource(version), nil)
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errors.New(logger.JoinStrings("download: ", resp.Status))
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return err
	}

	dest := jfWebDirOf(version)
	tmp := logger.JoinStrings(dest, ".tmp")

	_ = os.RemoveAll(tmp)

	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}

	tr := tar.NewReader(gz)
	files := 0

	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			os.RemoveAll(tmp)

			return err
		}

		rel, ok := strings.CutPrefix(h.Name, jfWebPrefix)
		if !ok || rel == "" || h.Typeflag != tar.TypeReg {
			continue
		}

		// Only plain paths inside the folder.
		clean := path.Clean(logger.JoinStrings("/", rel))
		if clean != logger.JoinStrings("/", rel) || strings.Contains(rel, "..") {
			continue
		}

		target := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			os.RemoveAll(tmp)

			return err
		}

		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			os.RemoveAll(tmp)

			return err
		}

		_, err = io.Copy(f, io.LimitReader(tr, 64<<20))
		f.Close()

		if err != nil {
			os.RemoveAll(tmp)

			return err
		}

		files++
	}

	if _, err := os.Stat(filepath.Join(tmp, "index.html")); err != nil || files == 0 {
		os.RemoveAll(tmp)

		return errors.New("no web client in the package")
	}

	_ = os.RemoveAll(dest)

	return os.Rename(tmp, dest)
}

// jfWeb serves the web client (/jellyfin/web/...), or explains why it
// isn't there.
func jfWeb(c *gin.Context, _ map[string]string) {
	if !jfWebReady() {
		jfNoWebClient(c, nil)

		return
	}

	// The client's files are relative to /web/.
	if strings.HasSuffix(strings.ToLower(c.Request.URL.Path), "/web") {
		c.Redirect(http.StatusMovedPermanently, logger.JoinStrings(c.Request.URL.Path, "/"))

		return
	}

	rel := strings.TrimPrefix(
		strings.TrimPrefix(strings.TrimPrefix(c.Request.URL.Path, "/jellyfin"), "/emby"),
		"/",
	)

	rel = strings.TrimPrefix(strings.TrimPrefix(rel, "web"), "/")

	name := path.Clean(logger.JoinStrings("/", rel))
	if name == "/" {
		name = "/index.html"
	}

	file := filepath.Join(jfWebDir(), filepath.FromSlash(name))
	if st, err := os.Stat(file); err != nil || st.IsDir() {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if name == "/index.html" || name == "/config.json" {
		c.Header("Cache-Control", "no-cache")
	} else {
		c.Header("Cache-Control", "public, max-age=604800")
	}

	http.ServeFile(c.Writer, c.Request, file)
}

// jfWebRoot sends the server's root to the web client, like Jellyfin.
func jfWebRoot(c *gin.Context, _ map[string]string) {
	if !jfWebReady() {
		jfNoWebClient(c, nil)

		return
	}

	c.Redirect(http.StatusFound, "/jellyfin/web/")
}
