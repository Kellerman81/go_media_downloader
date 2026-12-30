package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// loudnessTarget is the loudness songs are evened to (LUFS): ReplayGain's
// reference, so the files' own values and measured ones agree.
const loudnessTarget = -18

// loudnessTimeout ends the measuring of one song.
const loudnessTimeout = time.Minute

var (
	loudnessPattern = regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`)

	errNoLoudness = errors.New("no loudness measured")

	gainCache sync.Map // path -> gainCacheEntry

	// gainSlots limits the songs measured at once.
	gainSlots = make(chan struct{}, 2)
)

type gainCacheEntry struct {
	modTime time.Time
	gain    float64
}

// trackGain is by how many dB a song has to be louder (negative: quieter)
// to be as loud as the others: its ReplayGain, else measured with ffmpeg.
func trackGain(ctx context.Context, file string) (float64, error) {
	st, err := os.Stat(file)
	if err != nil {
		return 0, err
	}

	if e, ok := gainCache.Load(file); ok && e.(gainCacheEntry).modTime.Equal(st.ModTime()) {
		return e.(gainCacheEntry).gain, nil
	}

	var gain float64

	if t, err := tags.ReadTags(file); err == nil && t != nil {
		gain = t.ReplayGainTrack
	}

	if gain == 0 {
		if gain, err = measureGain(ctx, file); err != nil {
			return 0, err
		}
	}

	gain = max(-24, min(24, gain))

	gainCache.Store(file, gainCacheEntry{modTime: st.ModTime(), gain: gain})

	return gain, nil
}

func measureGain(ctx context.Context, file string) (float64, error) {
	select {
	case gainSlots <- struct{}{}:
		defer func() { <-gainSlots }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithTimeout(ctx, loudnessTimeout)
	defer cancel()

	// The summary is an info message; the levels of every frame aren't.
	out, err := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-nostats", "-loglevel", "info",
		"-threads", "1", "-i", file, "-map", "0:a:0", "-af", "ebur128=framelog=verbose", "-f", "null", "-").
		CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg: %w", err)
	}

	return gainOf(string(out))
}

// gainOf reads the loudness in ffmpeg's ebur128 summary.
func gainOf(out string) (float64, error) {
	found := loudnessPattern.FindAllStringSubmatch(out, -1)
	if len(found) == 0 {
		return 0, errNoLoudness
	}

	lufs, err := strconv.ParseFloat(found[len(found)-1][1], 64)
	// -70 is the filter's silence.
	if err != nil || lufs <= -70 {
		return 0, errNoLoudness
	}

	return loudnessTarget - lufs, nil
}

// HandlePlayerGain tells how much louder or quieter (dB) the player plays a
// song so that all are equally loud (/library/play/:kind/:id/gain).
func HandlePlayerGain(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok || !pk.Audio {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	gain, err := trackGain(c.Request.Context(), path)
	if err != nil && c.Request.Context().Err() == nil {
		logger.Media(logger.MediaPlayer).Err(err).Str("file", path).Msg("loudness can't be measured")
	}

	// Not measured: the song plays as it is.
	c.JSON(http.StatusOK, gin.H{"gain": gain})
}
