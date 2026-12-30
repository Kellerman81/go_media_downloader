package api

import (
	"math"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

func TestGainOf(t *testing.T) {
	const summary = "Summary:\n\n  Integrated loudness:\n    I:         -9.5 LUFS\n    Threshold: -19.6 LUFS\n"

	if g, err := gainOf(summary); err != nil || g != -8.5 {
		t.Errorf("a loud song: %v %v", g, err)
	}

	for _, out := range []string{"", "I:         -70.0 LUFS"} {
		if g, err := gainOf(out); err == nil {
			t.Errorf("%q gave %v", out, g)
		}
	}
}

// TestTrackGain: a loud and a quiet tone end up equally loud, and a file's
// ReplayGain wins over measuring.
func TestTrackGain(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	tone := func(name, volume string, args ...string) string {
		file := filepath.Join(t.TempDir(), name)

		args = append([]string{
			"-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=1000:duration=5",
			"-af", "volume=" + volume,
		}, append(args, file)...)
		if out, err := exec.CommandContext(t.Context(), ffmpeg, args...).CombinedOutput(); err != nil {
			t.Skipf("ffmpeg: %v %s", err, out)
		}

		return file
	}

	loud, err := trackGain(t.Context(), tone("loud.flac", "0dB"))
	if err != nil {
		t.Fatal(err)
	}

	quiet, err := trackGain(t.Context(), tone("quiet.flac", "-12dB"))
	if err != nil {
		t.Fatal(err)
	}

	if math.Abs(quiet-loud-12) > 0.3 {
		t.Errorf("12 dB apart gave %.1f and %.1f", loud, quiet)
	}

	tagged := tone("tagged.flac", "0dB", "-metadata", "REPLAYGAIN_TRACK_GAIN=-3.25 dB")
	if g, err := trackGain(t.Context(), tagged); err != nil || g != -3.25 {
		t.Errorf("ReplayGain -3.25 gave %v %v", g, err)
	}
}
