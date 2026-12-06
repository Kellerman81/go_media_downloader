package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// Timeline previews, like Stash's scrubber thumbnails: a sprite of
// spriteCols x spriteRows frames at even steps through a video, the
// player shows the one under the pointer. Made on the first request (one
// fast seek per frame, a few at once, one video at a time) and kept next
// to the cover cache, named by the file and its modification time.

const (
	spriteCols   = 10
	spriteRows   = 10
	spriteFrames = spriteCols * spriteRows
	spriteW      = 160
	spriteH      = 90
	// spriteSeeks is how many frames are grabbed at once.
	spriteSeeks = 4
	// spriteMaxAge: the cleanup removes sprites not made again for this
	// long (they are made again when needed).
	spriteMaxAge = 90 * 24 * time.Hour
)

// spriteCacheDir holds the timeline previews, next to the cover cache.
func spriteCacheDir() string {
	return filepath.Join(filepath.Dir(filepath.Clean(coverCacheDir())), "sprites")
}

var (
	// spriteSlot lets one sprite be made at a time.
	spriteSlot = make(chan struct{}, 1)
	// spriteBusy are the sprites being made or waiting (by file name).
	spriteBusy sync.Map
)

// spriteName is the sprite file of a video: a hash of its path, and its
// modification time (a replaced file gets a new one).
func spriteName(path string, mod time.Time) string {
	sum := sha1.Sum([]byte(path))
	return hex.EncodeToString(sum[:8]) + "-" + strconv.FormatInt(mod.Unix(), 10) + ".jpg"
}

// HandlePlayerSprite answers the timeline preview of a video
// (/admin/library/play/:kind/:id/sprite): the sprite, or 202 while it is
// being made.
func HandlePlayerSprite(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok || pk.Audio {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	st, err := os.Stat(path)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	name := spriteName(path, st.ModTime())

	out := filepath.Join(spriteCacheDir(), name)
	if _, err := os.Stat(out); err == nil {
		c.Header("Cache-Control", "private, max-age=86400")
		c.File(out)

		return
	}

	if _, busy := spriteBusy.LoadOrStore(name, true); !busy {
		go func() {
			defer spriteBusy.Delete(name)

			if err := makeSprite(path, out); err != nil {
				logger.Media(logger.MediaPlayer).
					Err(err).
					Str("file", path).
					Msg("timeline preview not made")
				// Not asked again for this file until the program restarts.
				spriteBusy.Store(name+"\x00failed", true)
			}
		}()
	}

	if _, failed := spriteBusy.Load(name + "\x00failed"); failed {
		c.AbortWithStatus(http.StatusNoContent)

		return
	}

	c.AbortWithStatus(http.StatusAccepted)
}

var errNoVideo = errors.New("no video stream")

// makeSprite grabs the frames of path and tiles them into out.
func makeSprite(path, out string) error {
	spriteSlot <- struct{}{}
	defer func() { <-spriteSlot }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	p, err := probeMedia(ctx, path)
	if err != nil {
		return err
	}

	if p.VCodec == "" || p.Duration <= 0 {
		return errNoVideo
	}

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}

	tmp, err := os.MkdirTemp(filepath.Dir(out), ".sprite-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	// Fit each frame into the tile, black bars around it.
	scale := fmt.Sprintf(
		"scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2",
		spriteW,
		spriteH,
		spriteW,
		spriteH,
	)
	frame := func(i int) string { return filepath.Join(tmp, fmt.Sprintf("f%03d.jpg", i)) }

	var wg sync.WaitGroup

	sem := make(chan struct{}, spriteSeeks)

	for i := range spriteFrames {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			at := p.Duration * (float64(i) + 0.5) / spriteFrames
			// -ss before -i: a fast seek to the keyframe before the time.
			_ = exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(at, 'f', 2, 64),
				"-i", path, "-frames:v", "1", "-an", "-sn", "-vf", scale, "-q:v", "6", frame(i)).
				Run()
		})
	}

	wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// A frame that failed (e.g. a seek past the last keyframe) repeats the
	// one before, so the tiles keep their times.
	got := 0

	for i := range spriteFrames {
		if _, err := os.Stat(frame(i)); err == nil {
			got++
			continue
		}

		src := ""
		for j := i - 1; j >= 0 && src == ""; j-- {
			if _, err := os.Stat(frame(j)); err == nil {
				src = frame(j)
			}
		}

		if src == "" {
			continue
		}

		if b, err := os.ReadFile(src); err == nil {
			_ = os.WriteFile(frame(i), b, 0o644)
		}
	}

	if got < spriteFrames/2 {
		return fmt.Errorf("only %d of %d frames", got, spriteFrames)
	}

	// The first frames may be missing too: start the sequence at the first.
	first := 0
	for first < spriteFrames {
		if _, err := os.Stat(frame(first)); err == nil {
			break
		}

		first++
	}

	for i := range first {
		if b, err := os.ReadFile(frame(first)); err == nil {
			_ = os.WriteFile(frame(i), b, 0o644)
		}
	}

	part := out + ".part.jpg"

	if msg, err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-i", filepath.Join(tmp, "f%03d.jpg"),
		"-vf", fmt.Sprintf("tile=%dx%d", spriteCols, spriteRows), "-frames:v", "1", "-q:v", "5", part).
		CombinedOutput(); err != nil {
		return fmt.Errorf("tile: %w: %s", err, strings.TrimSpace(string(msg)))
	}

	// Sprites of the file before it was replaced go.
	prefix := out[:strings.LastIndexByte(out, '-')+1]
	if old, err := filepath.Glob(prefix + "*.jpg"); err == nil {
		for _, o := range old {
			if o != part {
				os.Remove(o)
			}
		}
	}

	return os.Rename(part, out)
}

// cleanupSprites removes timeline previews not made for spriteMaxAge (the
// file cache cleanup).
func cleanupSprites(ctx context.Context, res *cacheCleanupResult) {
	entries, err := os.ReadDir(spriteCacheDir())
	if err != nil {
		return
	}

	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}

		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < spriteMaxAge {
			continue
		}

		if removeCached(filepath.Join(spriteCacheDir(), e.Name()), info, res) {
			res.Temp++
		}
	}
}
