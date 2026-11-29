package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/whisper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestParseLRC(t *testing.T) {
	got := parseLRC(
		"[ar:Someone]\n[00:12.50]First <00:13.00>line\n[00:05.00][01:00.1]Chorus\n\n[00:20]Last",
	)

	want := []playCue{
		{Start: 5, End: 12.5, Text: "Chorus"},
		{Start: 12.5, End: 20, Text: "First line"},
		{Start: 20, End: 60.1, Text: "Last"},
		{Start: 60.1, End: 65.1, Text: "Chorus"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}

	for i := range want {
		if got[i].Text != want[i].Text || got[i].Start-want[i].Start > 1e-9 ||
			want[i].Start-got[i].Start > 1e-9 ||
			got[i].End-want[i].End > 1e-9 ||
			want[i].End-got[i].End > 1e-9 {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}

	// Enhanced LRC: the word time is kept for its word.
	if w := got[1].W; len(w) != 2 || w[0] != -1 || w[1] != 13 {
		t.Errorf("word times %v", w)
	}

	if hasLRCTimes("Plain\nlyrics [00:01.00] inside") || !hasLRCTimes("intro\n [00:01.00]x") {
		t.Error("hasLRCTimes")
	}
}

// TestKaraokeArgs: karaoke converts with the vocal filter, or streams the
// separated instrumental when there is one.
func TestKaraokeArgs(t *testing.T) {
	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				CoverCacheDir: filepath.Join(dir, "cache", "covers"),
			},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	song := filepath.Join(dir, "song.flac")
	_ = os.WriteFile(song, []byte("x"), 0o644)

	p := playProbe{ACodec: "flac", AudioTracks: []playTrack{{Channels: 2}}}
	sel := defaultSel
	sel.Karaoke = true

	if sel.isDefault() {
		t.Error("karaoke counts as the file as it is")
	}

	args, _, err := ffmpegArgs(song, playKinds["track"], p, "original", 0, "none", sel)
	if err != nil || !strings.Contains(strings.Join(args, " "), karaokeFilter) {
		t.Errorf("filter missing: %v %v", args, err)
	}

	mono := playProbe{ACodec: "flac", AudioTracks: []playTrack{{Channels: 1}}}
	if args, _, _ := ffmpegArgs(
		song,
		playKinds["track"],
		mono,
		"original",
		0,
		"none",
		sel,
	); strings.Contains(
		strings.Join(args, " "),
		"pan=",
	) {
		t.Error("filter on a mono file")
	}

	stem := karaokeStemPath(song)
	_ = os.MkdirAll(filepath.Dir(stem), 0o755)
	_ = os.WriteFile(stem, []byte("instrumental"), 0o644)

	args, _, _ = ffmpegArgs(song, playKinds["track"], p, "original", 0, "none", sel)
	if joined := strings.Join(
		args,
		" ",
	); !strings.Contains(joined, "-i "+stem) ||
		strings.Contains(joined, "pan=") {
		t.Errorf("instrumental not used: %v", args)
	}

	if _, state := karaokeStem(song, false); state != karaokeReady {
		t.Errorf("state %s", state)
	}

	// A changed file gets a new instrumental.
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(song, later, later)

	if karaokeStemPath(song) == stem {
		t.Error("same stem after the file changed")
	}
}

// TestFillWordTimes: known word times stay, the others are spread by
// length, a long pause before the next line doesn't stretch the words;
// Whisper's words are taken over.
func TestFillWordTimes(t *testing.T) {
	lines := []playCue{
		{Start: 10, End: 14, Text: "I love you", W: nil},
		{Start: 14, End: 40, Text: "so much baby", W: nil},
		{Start: 40, End: 44, Text: "hold me tight now", W: []float64{-1, -1, 42, -1}},
	}

	fillWordTimes(lines)

	if w := lines[0].W; len(w) != 3 || w[0] != 10 || !(w[1] > 10 && w[2] > w[1] && w[2] < 14) {
		t.Errorf("line 1: %v", w)
	}

	// Three short words are sung in a couple of seconds, not over 26.
	if w := lines[1].W; len(w) != 3 || w[2] > 17 {
		t.Errorf("line 2 stretched over the pause: %v", w)
	}

	if w := lines[2].W; w[0] != 40 || w[2] != 42 || !(w[1] > 40 && w[1] < 42) ||
		!(w[3] > 42 && w[3] < 44) {
		t.Errorf("line 3 around the known time: %v", w)
	}

	seg := whisper.Segment{
		Start: 1,
		End:   3,
		Text:  " Hello world",
		Words: []whisper.Word{{Word: " Hello", Start: 1.1}, {Word: " world", Start: 2.2}},
	}
	if c := whisperLine(seg, "Hello world"); len(c.W) != 2 || c.W[1] != 2.2 {
		t.Errorf("whisper words: %+v", c)
	}
}
