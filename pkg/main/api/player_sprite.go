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
	// A zero time is a running sprite; otherwise retry after the stored time.
	spriteJobs sync.Map
)

// spriteName is the sprite file of a video: a hash of its path, and its
// modification time (a replaced file gets a new one).
func spriteName(path string, mod time.Time) string {
	sum := sha1.Sum([]byte(path))

	return logger.JoinStrings(
		hex.EncodeToString(sum[:8]),
		"-",
		strconv.FormatInt(mod.Unix(), 10),
		".jpg",
	)
}

// HandlePlayerSprite answers the timeline preview of a video
// (/library/play/:kind/:id/sprite): the sprite, or 202 while it is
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
		if currentSharePlayback(c) == nil {
			c.Header("Cache-Control", "private, max-age=86400")
		}

		c.File(out)

		return
	}

	claimed, failed := claimSprite(out)
	if claimed {
		go func() {
			if err := buildSprite(context.Background(), path, out); err != nil {
				logger.Media(logger.MediaPlayer).
					Err(err).
					Str("file", path).
					Msg("timeline preview not made")
			}
		}()
	}

	if failed {
		c.AbortWithStatus(http.StatusNoContent)

		return
	}

	c.AbortWithStatus(http.StatusAccepted)
}

var errNoVideo = errors.New("no video stream")

func claimSprite(out string) (claimed, failed bool) {
	value, loaded := spriteJobs.LoadOrStore(out, time.Time{})
	if !loaded {
		return true, false
	}

	retry, _ := value.(time.Time)
	if retry.IsZero() {
		return false, false
	}

	if time.Now().Before(retry) {
		return false, true
	}

	return spriteJobs.CompareAndSwap(out, retry, time.Time{}), false
}

func buildSprite(ctx context.Context, path, out string) error {
	if _, err := os.Stat(out); err == nil {
		spriteJobs.Delete(out)

		return nil
	}

	err := makeSprite(ctx, path, out)
	if err != nil && ctx.Err() == nil {
		spriteJobs.Store(out, time.Now().Add(time.Hour))
	} else {
		spriteJobs.Delete(out)
	}

	return err
}

// makeSprite grabs the frames of path and tiles them into out.
func makeSprite(parent context.Context, path, out string) error {
	select {
	case spriteSlot <- struct{}{}:
	case <-parent.Done():
		return parent.Err()
	}

	defer func() { <-spriteSlot }()

	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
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

	for worker := range spriteSeeks {
		wg.Go(func() {
			for workerIndex := worker; workerIndex < spriteFrames && ctx.Err() == nil; workerIndex += spriteSeeks {
				at := p.Duration * (float64(workerIndex) + 0.5) / spriteFrames
				// -ss before -i: a fast seek to the keyframe before the time.
				_ = exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-filter_threads", "1",
					"-threads", "1", "-ss", strconv.FormatFloat(at, 'f', 2, 64),
					"-i", path, "-frames:v", "1", "-an", "-sn", "-vf", scale, "-threads", "1", "-q:v", "6", frame(workerIndex)).
					Run()
			}
		})
	}

	wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// A frame that failed (e.g. a seek past the last keyframe) repeats the
	// one before, so the tiles keep their times.
	got := 0

	for spriteFrameIndex := range spriteFrames {
		if _, err := os.Stat(frame(spriteFrameIndex)); err == nil {
			got++
			continue
		}

		src := ""
		for iteration := spriteFrameIndex - 1; iteration >= 0 && src == ""; iteration-- {
			if _, err := os.Stat(frame(iteration)); err == nil {
				src = frame(iteration)
			}
		}

		if src == "" {
			continue
		}

		if b, err := os.ReadFile(src); err == nil {
			//nolint:gosec // a frame file in the sprite cache folder
			_ = os.WriteFile(
				frame(spriteFrameIndex),
				b,
				0o644,
			)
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

	for firstIndex := range first {
		if b, err := os.ReadFile(frame(first)); err == nil {
			//nolint:gosec // a frame file in the sprite cache folder
			_ = os.WriteFile(
				frame(firstIndex),
				b,
				0o644,
			)
		}
	}

	part := filepath.Join(tmp, "sprite.jpg")

	if msg, err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-filter_threads", "1",
		"-threads", "1", "-i", filepath.Join(tmp, "f%03d.jpg"),
		"-vf", fmt.Sprintf("tile=%dx%d", spriteCols, spriteRows), "-frames:v", "1", "-threads", "1", "-q:v", "5", part).
		CombinedOutput(); err != nil {
		return fmt.Errorf("tile: %w: %s", err, strings.TrimSpace(string(msg)))
	}

	if err := os.Rename(part, out); err != nil {
		return err
	}

	// Sprites of the file before it was replaced go.
	prefix := out[:strings.LastIndexByte(out, '-')+1]
	if old, err := filepath.Glob(logger.JoinStrings(prefix, "*.jpg")); err == nil {
		for oldIndex := range old {
			o := old[oldIndex]
			if o != out {
				os.Remove(o)
			}
		}
	}

	return nil
}

// cleanupSprites removes timeline previews not made for spriteMaxAge (the
// file cache cleanup).
func cleanupSprites(ctx context.Context, res *cacheCleanupResult) {
	entries, err := os.ReadDir(spriteCacheDir())
	if err != nil {
		return
	}

	for entryIndex := range entries {
		e := entries[entryIndex]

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
