package convert

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// waitFor polls cond up to 10 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()

	for range 1000 {
		if cond() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for %s", what)
}

func TestTurnWaitingRunningCancel(t *testing.T) {
	tpl := Get("flac", KindAudio)

	ctx1, done1, err := Turn(context.Background(), "/m/first.wav", tpl, SourceLibrary)
	if err != nil {
		t.Fatal(err)
	}

	got := make(chan error, 1)

	go func() {
		_, done, err := Turn(context.Background(), "/m/second.wav", tpl, SourceImport)
		if done != nil {
			done()
		}
		got <- err
	}()

	waitFor(t, "the second conversion to wait", func() bool { return len(Jobs()) == 2 })

	jobs := Jobs()
	if !jobs[0].Running() || jobs[0].Path != "/m/first.wav" || jobs[0].Source != SourceLibrary ||
		jobs[1].Running() || jobs[1].Path != "/m/second.wav" || jobs[1].Template != "flac" {
		t.Fatalf("jobs: %+v", jobs)
	}

	// Cancelled while waiting: ErrCanceled, gone from the list.
	if !Cancel(jobs[1].ID) {
		t.Fatal("cancel of the waiting conversion failed")
	}

	if err := <-got; !errors.Is(err, ErrCanceled) {
		t.Fatalf("waiting conversion ended with %v", err)
	}

	if n := len(Jobs()); n != 1 {
		t.Fatalf("%d jobs after cancelling the waiting one", n)
	}

	// Cancelled while running: its context ends with ErrCanceled.
	Cancel(jobs[0].ID)

	select {
	case <-ctx1.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("running conversion's context didn't end")
	}

	if err := Cause(ctx1); !errors.Is(err, ErrCanceled) {
		t.Fatalf("cause %v", err)
	}

	done1()

	if len(Jobs()) != 0 || Cancel(jobs[0].ID) {
		t.Fatal("a finished conversion is still listed")
	}

	// The turn is free again.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, done, err := Turn(ctx, "/m/third.wav", tpl, SourcePhotos); err != nil {
		t.Fatalf("turn not freed: %v", err)
	} else {
		done()
	}

	// An ended job context (not a cancel) keeps its own error.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()

	_, done2, _ := Turn(context.Background(), "/m/busy.wav", tpl, SourceLibrary)
	if _, _, err := Turn(
		ctx,
		"/m/fourth.wav",
		tpl,
		SourceLibrary,
	); !errors.Is(err, context.Canceled) ||
		errors.Is(err, ErrCanceled) {
		t.Errorf("ended context: %v", err)
	}

	done2()
}

func testMedia(t *testing.T, name string, args ...string) string {
	t.Helper()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	path := filepath.Join(t.TempDir(), name)
	args = append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), path)

	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", name, err, out)
	}

	return path
}

func TestFileProgress(t *testing.T) {
	path := testMedia(t, "song.wav", "-f", "lavfi", "-i", "sine=duration=3")
	tpl := Get("flac", KindAudio)

	ctx, done, err := Turn(context.Background(), path, tpl, SourceLibrary)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	if _, err := File(ctx, path, tpl, Options{}); err != nil {
		t.Fatal(err)
	}

	j := Jobs()[0]
	if j.Duration < 2900*time.Millisecond || j.Duration > 3100*time.Millisecond ||
		j.Position < 2*time.Second {
		t.Errorf("progress: duration %v, position %v", j.Duration, j.Position)
	}
}

func TestFileCancelled(t *testing.T) {
	path := testMedia(
		t,
		"movie.avi",
		"-f",
		"lavfi",
		"-i",
		"testsrc=size=1280x720:rate=25:duration=60",
		"-c:v",
		"mpeg4",
		"-q:v",
		"5",
	)
	tpl := Get("h265", KindVideo)
	if tpl == nil {
		tpl = Get("h264_720p", KindVideo)
	}

	ctx, done, err := Turn(context.Background(), path, tpl, SourceImport)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	// Cancel once ffmpeg reports progress (no t.Fatal in a goroutine).
	go func() {
		for range 1000 {
			if j := Jobs(); len(j) == 1 && j[0].Position > 0 {
				Cancel(j[0].ID)

				return
			}

			time.Sleep(10 * time.Millisecond)
		}
	}()

	if _, err := File(ctx, path, tpl, Options{}); !errors.Is(err, ErrCanceled) {
		t.Fatalf("cancelled conversion ended with %v", err)
	}

	entries, _ := os.ReadDir(filepath.Dir(path))
	for i := range entries {
		if strings.Contains(entries[i].Name(), ".converting.") || entries[i].Name() != "movie.avi" {
			t.Errorf("left behind: %s", entries[i].Name())
		}
	}
}
