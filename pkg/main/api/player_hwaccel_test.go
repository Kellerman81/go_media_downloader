package api

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// TestHWEncoderArgs: each GPU encoder gets its device setup, upload and
// codec; NVENC takes the CPU's frames without a device.
func TestHWEncoderArgs(t *testing.T) {
	for hw, want := range map[string][]string{
		"vaapi": {"-vaapi_device /dev/dri/renderD128", "hwupload", "-c:v h264_vaapi"},
		"qsv":   {"qsv=qs@va", "hwupload=extra_hw_frames=64", "-c:v h264_qsv"},
		"nvenc": {"format=yuv420p", "-c:v h264_nvenc -preset p4"},
	} {
		init, upload, codec := hwEncoder(hw, "/dev/dri/renderD128")
		joined := logger.JoinStringsSep(slices.Concat(init, []string{upload}, codec), " ")

		for wantIndex := range want {
			w := want[wantIndex]
			if !strings.Contains(joined, w) {
				t.Errorf("%s lacks %q: %s", hw, w, joined)
			}
		}

		if hw == "nvenc" && len(init) != 0 {
			t.Errorf("nvenc needs no device: %v", init)
		}
	}

	if _, _, codec := hwEncoder("none", ""); codec != nil {
		t.Errorf("none: %v", codec)
	}
}

// TestDetectHWAccel: every encoder is tested; the one found works, an
// unknown one is refused; auto plays with what the test found.
func TestDetectHWAccel(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	g := config.GetSettingsGeneral()
	g.PlayerHWDevice = "/dev/dri/renderD128"

	found, results := detectHWAccel(t.Context())
	if len(results) != len(hwEncoders) {
		t.Fatalf("results: %v", results)
	}

	if found != "none" && results[found] != nil {
		t.Fatalf("found %s but it failed: %v", found, results[found])
	}

	t.Logf("found %q: %v", found, results)

	if err := testHWEncoder(t.Context(), "bogus"); !errors.Is(err, errUnknownEncoder) {
		t.Errorf("unknown encoder: %v", err)
	}

	g.PlayerHWAccel = "auto"
	if hw := playerHWAccel(); hw != "none" && !slices.Contains(hwEncoders, hw) {
		t.Errorf("auto: %q", hw)
	}
}

// TestPlayerStreamGPUEncoders: the player converts with every GPU encoder
// that works on this machine (H.264 at the quality's height), without
// falling back to the CPU.
func TestPlayerStreamGPUEncoders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	playerFixtures(t)

	g := config.GetSettingsGeneral()
	oldHW, oldDev := g.PlayerHWAccel, g.PlayerHWDevice
	t.Cleanup(
		func() { g.PlayerHWAccel, g.PlayerHWDevice = oldHW, oldDev; hwFailedAt = time.Time{} },
	)

	g.PlayerHWDevice = "/dev/dri/renderD128"

	tested := 0

	hws := hwEncoders
	for hwIndex := range hws {
		hw := hws[hwIndex]
		if err := testHWEncoder(t.Context(), hw); err != nil {
			t.Logf("%s not here: %v", hw, err)
			continue
		}

		tested++
		g.PlayerHWAccel = hw
		hwFailedAt = time.Time{}

		w := playerRequest(t, HandlePlayerStream, "movie", "2", "q=480p", nil)
		if v, _, h, _ := probeBytes(t, w.Body.Bytes()); v != "h264" || h != 480 {
			t.Errorf("%s stream: %s/%d", hw, v, h)
		}

		if !hwFailedAt.IsZero() {
			t.Errorf("%s fell back to the CPU", hw)
		}
	}

	if tested == 0 {
		t.Skip("no GPU encoder on this machine")
	}
}
