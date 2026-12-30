package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/whisper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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

	for wantIndex := range want {
		if got[wantIndex].Text != want[wantIndex].Text ||
			got[wantIndex].Start-want[wantIndex].Start > 1e-9 ||
			want[wantIndex].Start-got[wantIndex].Start > 1e-9 ||
			got[wantIndex].End-want[wantIndex].End > 1e-9 ||
			want[wantIndex].End-got[wantIndex].End > 1e-9 {
			t.Errorf("%d: %+v, want %+v", wantIndex, got[wantIndex], want[wantIndex])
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
	if err != nil || !strings.Contains(logger.JoinStringsSep(args, " "), karaokeFilter) {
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
		logger.JoinStringsSep(args, " "),
		"pan=",
	) {
		t.Error("filter on a mono file")
	}

	stem := karaokeStemPath(song)
	_ = os.MkdirAll(filepath.Dir(stem), 0o755)
	_ = os.WriteFile(stem, []byte("instrumental"), 0o644)

	args, _, _ = ffmpegArgs(song, playKinds["track"], p, "original", 0, "none", sel)
	if joined := logger.JoinStringsSep(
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

// TestKaraokePrefetch: the next track's lyrics are loaded in the
// background into the cache the player reads them from.
func TestKaraokePrefetch(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Music: mediaGroup("M")}})
	t.Chdir(t.TempDir())

	track, _ := filepath.Abs("song.mp3")
	if err := os.WriteFile(track, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		"song.lrc",
		[]byte("[00:01.00]First line\n[00:03.00]Second line\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { karaokeLyricsCache.Delete(track) })

	karaokePrefetch(track, playMeta{}, 10)

	for range 100 {
		if v, ok := karaokeLyricsCache.Load(track); ok {
			if l := v.(karaokeLyrics); !l.Synced || len(l.Lines) != 2 || l.Source != "lrc" {
				t.Fatalf("lyrics: %+v", l)
			}

			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatal("the lyrics weren't loaded ahead")
}

// TestKaraokeVideo: casting karaoke music makes a video of the lyrics: the
// words get \kf times, and ffmpeg (when installed) renders the stream.
func TestKaraokeVideo(t *testing.T) {
	line := playCue{Start: 1, End: 3, Text: "Hello big world", W: []float64{1.2, 1.8, 2.4}}
	if got := karaokeASSWords(line); got != `{\k20}{\kf60}Hello {\kf60}big {\kf60}world` {
		t.Errorf("words: %s", got)
	}

	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				CoverCacheDir: filepath.Join(dir, "cache", "covers"),
			},
		},
		Media: config.MediaConfig{Music: mediaGroup("M")},
	})

	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}

	song := filepath.Join(dir, "song.wav")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-ac", "2", song).
		CombinedOutput(); err != nil {
		t.Fatalf("test song: %v %s", err, out)
	}

	karaokeLyricsCache.Store(
		song,
		karaokeLyrics{
			Synced: true,
			Lines:  []playCue{line, {Start: 3, End: 4, Text: "Bye"}},
			until:  time.Now().Add(time.Hour),
		},
	)
	t.Cleanup(func() { karaokeLyricsCache.Delete(song) })

	sel := defaultSel
	sel.Karaoke, sel.KaraokeVideo = true, true

	p := playProbe{ACodec: "pcm_s16le", AudioTracks: []playTrack{{Channels: 2}}, Duration: 4}

	args, _, err := ffmpegArgs(song, playKinds["track"], p, "original", 0, "none", sel)
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "k.mp4")
	args[len(args)-1] = out

	if b, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}

	frame := filepath.Join(dir, "f.png")
	if b, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-ss", "2", "-i", out, "-frames:v", "1", frame).
		CombinedOutput(); err != nil {
		t.Fatalf("frame: %v %s", err, b)
	}

	if st, err := os.Stat(frame); err != nil || st.Size() < 3000 {
		t.Errorf("the frame has no lyrics: %v %v", st, err)
	}
}

// TestLoadLyricsCancelled: what a listener who left early got isn't kept.
func TestLoadLyricsCancelled(t *testing.T) {
	t.Chdir(t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	loadLyrics(ctx, "gone.mp3", playMeta{}, 10, false)

	if _, ok := karaokeLyricsCache.Load("gone.mp3\x00quick"); ok {
		t.Error("the lyrics of a cancelled request were cached")
	}

	fetchLyrics(ctx, "file|gone.mp3", func() string { return "" })

	if _, ok := lyricsCache.Load("file|gone.mp3"); ok {
		t.Error("the app's lyrics of a cancelled request were cached")
	}
}

// TestLoadLyricsQuick: the Lyrics button's lookup finds the lyrics file
// without Whisper and keeps its cache apart from karaoke's.
func TestLoadLyricsQuick(t *testing.T) {
	t.Chdir(t.TempDir())

	track, _ := filepath.Abs("tune.mp3")
	if err := os.WriteFile(track, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("tune.lrc", []byte("[00:02.00]Only line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		karaokeLyricsCache.Delete(track)
		karaokeLyricsCache.Delete(track + "\x00quick")
	})

	if l := loadLyrics(
		context.Background(),
		track,
		playMeta{},
		10,
		false,
	); l.Source != "lrc" || len(l.Lines) != 1 ||
		!l.Synced {
		t.Fatalf("quick lyrics: %+v", l)
	}

	if _, ok := karaokeLyricsCache.Load(track); ok {
		t.Error("the quick lookup filled karaoke's cache entry")
	}

	if _, ok := karaokeLyricsCache.Load(track + "\x00quick"); !ok {
		t.Error("the quick lookup wasn't cached")
	}
}
