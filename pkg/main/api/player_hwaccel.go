package api

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// GPU encoding of the player's converted video (player_hwaccel). The GPU
// only encodes: decoding, tone mapping, subtitles and scaling stay on the
// CPU, which works for every source. "auto" tests the encoders once, like
// Stash does at its start: a tenth of a second of a black picture through
// each, the first that works is used.

// hwEncoders are the GPU encoders, in the order auto tries them (NVIDIA's
// first: where it is there, it is the one meant).
var hwEncoders = []string{"nvenc", "qsv", "vaapi"}

// hwEncoder is what ffmpeg needs for an encoder: arguments before the
// input, the end of the video filter chain (the frames onto the GPU) and
// the codec arguments; dev is player_hwaccel_device (VA-API, Quick Sync).
func hwEncoder(hw, dev string) (init []string, upload string, codec []string) {
	switch hw {
	case "vaapi":
		return []string{
			"-vaapi_device",
			dev,
		}, ",format=nv12,hwupload", []string{
			"-c:v",
			"h264_vaapi",
		}

	case "qsv":
		return []string{
				"-init_hw_device",
				logger.JoinStrings("vaapi=va:", dev),
				"-init_hw_device",
				"qsv=qs@va",
				"-filter_hw_device",
				"qs",
			},
			",format=nv12,hwupload=extra_hw_frames=64", []string{
				"-c:v",
				"h264_qsv",
				"-preset",
				"veryfast",
			}

	case "nvenc":
		// NVENC takes the CPU's frames itself.
		return nil, ",format=yuv420p", []string{
			"-c:v",
			"h264_nvenc",
			"-preset",
			"p4",
			"-profile:v",
			"high",
		}
	}

	return nil, "", nil
}

// hwTestTimeout is how long one encoder test may take (a missing driver
// can hang).
const hwTestTimeout = 10 * time.Second

// testHWEncoder reports why an encoder doesn't work here (nil: it does).
func testHWEncoder(ctx context.Context, hw string) error {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return err
	}

	init, upload, codec := hwEncoder(hw, config.GetSettingsGeneral().PlayerHWDevice)
	if codec == nil {
		return errUnknownEncoder
	}

	ctx, cancel := context.WithTimeout(ctx, hwTestTimeout)
	defer cancel()

	args := append([]string{"-hide_banner", "-loglevel", "error"}, init...)

	args = append(
		args,
		"-f",
		"lavfi",
		"-i",
		"color=c=black:s=1280x720:d=0.1",
		"-vf",
		logger.JoinStrings("scale=-2:720", upload),
	)
	args = append(args, codec...)
	args = append(args, "-f", "null", "-")

	cmd := exec.CommandContext(ctx, ffmpeg, args...)

	cmd.WaitDelay = time.Second

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(lastLine(msg))
		}

		return err
	}

	return nil
}

var errUnknownEncoder = errors.New("unknown encoder")

// lastLine is the last line of ffmpeg's output (its conclusion).
func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}

	return s
}

// detectHWAccel tests the encoders in order and returns the first that
// works ("none" without one), with each one's result.
func detectHWAccel(ctx context.Context) (string, map[string]error) {
	results := make(map[string]error, len(hwEncoders))
	found := "none"

	hws := hwEncoders
	for hwIndex := range hws {
		hw := hws[hwIndex]

		results[hw] = testHWEncoder(ctx, hw)

		if results[hw] == nil && found == "none" {
			found = hw
		}
	}

	return found, results
}

var (
	autoHWOnce sync.Once
	autoHWMu   sync.Mutex
	autoHW     = "none"
)

// autoHWAccel is the encoder player_hwaccel = "auto" uses: "none" until
// the test started by the first call is done, then what it found.
func autoHWAccel() string {
	autoHWOnce.Do(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()

			hw, results := detectHWAccel(ctx)

			ev := logger.Logtype("info", 0).Str("encoder", hw)
			for name, err := range results {
				if err != nil {
					ev = ev.Str(name, err.Error())
				}
			}

			ev.Msg("Player GPU encoding (player_hwaccel auto)")

			autoHWMu.Lock()

			autoHW = hw
			autoHWMu.Unlock()
		}()
	})

	autoHWMu.Lock()
	defer autoHWMu.Unlock()

	return autoHW
}
