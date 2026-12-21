package tags

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testMP3VBRSample = "testdata/sample-vbr.mp3"

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}

	return d
}

// frameWalkDuration computes duration purely by counting MPEG frames (ignoring
// any Xing/Info header), to validate the VBR frame-walk path against ground truth.
func frameWalkDuration(tb testing.TB, path string) (time.Duration, int64) {
	tb.Helper()

	f, err := os.Open(path)
	if err != nil {
		tb.Fatalf("open: %v", err)
	}
	defer f.Close()

	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		tb.Fatalf("read header: %v", err)
	}

	var audioStart int64
	if string(hdr[0:3]) == "ID3" {
		size := int64(hdr[6]&0x7f)<<21 | int64(hdr[7]&0x7f)<<14 |
			int64(hdr[8]&0x7f)<<7 | int64(hdr[9]&0x7f)
		if hdr[5]&0x10 != 0 {
			size += 10
		}

		audioStart = 10 + size
	}

	if _, err := f.Seek(audioStart, io.SeekStart); err != nil {
		tb.Fatalf("seek: %v", err)
	}

	buf := make([]byte, 8192)

	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	off := -1

	var fh mp3FrameHeader

	for iteration := 0; iteration+4 <= len(buf); iteration++ {
		if buf[iteration] == 0xFF && buf[iteration+1]&0xE0 == 0xE0 {
			if h, ok := parseMP3FrameHeader(buf[iteration : iteration+4]); ok {
				fh = h
				off = iteration

				break
			}
		}
	}

	if off < 0 {
		tb.Fatal("no MPEG frame found")
	}

	frames, _ := mp3CountFrames(bufio.NewReaderSize(nil, 64*1024), f, audioStart+int64(off))

	return framesToDuration(frames, fh.samplesPerFrame(), fh.sampleRate), frames
}

// TestMP3VBRDuration checks the header (Xing) path on a real VBR file.
// ffprobe reports exactly 60.000000s for this sample.
func TestMP3VBRDuration(t *testing.T) {
	if _, err := os.Stat(testMP3VBRSample); err != nil {
		t.Skipf("sample %s not available - skipping", testMP3VBRSample)
	}

	d, err := mp3Duration(testMP3VBRSample)
	if err != nil {
		t.Fatalf("mp3Duration: %v", err)
	}

	t.Logf("VBR duration (Xing header): %s", d)

	if absDur(d-60*time.Second) > 500*time.Millisecond {
		t.Errorf("duration %s, want ~60s (ffprobe ground truth)", d)
	}
}

// TestMP3VBRFrameWalk forces the frame-counting path on real VBR audio and
// confirms it agrees with both the Xing header and ffprobe — the case where a
// first-frame-bitrate estimate would be wrong.
func TestMP3VBRFrameWalk(t *testing.T) {
	if _, err := os.Stat(testMP3VBRSample); err != nil {
		t.Skipf("sample %s not available - skipping", testMP3VBRSample)
	}

	header, err := mp3Duration(testMP3VBRSample)
	if err != nil {
		t.Fatalf("mp3Duration: %v", err)
	}

	walk, frames := frameWalkDuration(t, testMP3VBRSample)
	t.Logf("VBR header=%s frameWalk=%s (%d frames)", header, walk, frames)

	if absDur(walk-header) > time.Second {
		t.Errorf(
			"frame-walk %s differs from Xing header %s by %s",
			walk,
			header,
			absDur(walk-header),
		)
	}

	if absDur(walk-60*time.Second) > time.Second {
		t.Errorf("frame-walk %s differs from ffprobe 60s", walk)
	}
}

func TestMP3NativeDuration(t *testing.T) {
	if _, err := os.Stat(testMP3Sample); err != nil {
		t.Skipf("sample %s not available - skipping", testMP3Sample)
	}

	d, err := mp3Duration(testMP3Sample)
	if err != nil {
		t.Fatalf("mp3Duration: %v", err)
	}

	t.Logf("MP3 native duration: %s", d)

	if d < 30*time.Second || d > 30*time.Minute {
		t.Errorf("duration %s outside sane range for a music track", d)
	}
}

func TestMP3DurationWithID3v1Trailer(t *testing.T) {
	tag := append([]byte("TAG"), make([]byte, 125)...)
	p := writeTemp(t, append(synthMP3(1000), tag...))

	d, err := mp3Duration(p)
	if err != nil {
		t.Fatal(err)
	}

	want := framesToDuration(1000, 1152, 44100)
	if d != want {
		t.Errorf("duration = %v; want %v", d, want)
	}
}

// TestMP3CountFramesExcludesXing covers A13: a Xing frame without a frame
// count must not be counted as audio.
func TestMP3CountFramesExcludesXing(t *testing.T) {
	xing := mpegFrame()
	copy(xing[4+32:], "Xing") // flags = 0: no frame-count field

	const audioFrames = 20

	data := append(xing, bytes.Repeat(mpegFrame(), audioFrames)...)

	path := filepath.Join(t.TempDir(), "x.mp3")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	d, err := mp3Duration(path)
	if err != nil {
		t.Fatal(err)
	}

	if want := framesToDuration(audioFrames, 1152, 44100); d != want {
		t.Fatalf("duration %v, want %v", d, want)
	}
}
