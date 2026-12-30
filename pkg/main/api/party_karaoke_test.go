package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

func TestSingerPrep(t *testing.T) {
	for _, tc := range []struct{ stem, words, want string }{
		{singWaits, singWaits, singWorks},
		{singReady, singWorks, singWorks},
		{singAgain, singReady, singWorks},
		{singReady, singReady, singReady},
		{singFailed, singReady, singFailed},
		{singWorks, singFailed, singNoText},
	} {
		if got := (&partyRequest{stem: tc.stem, words: tc.words}).prep(); got != tc.want {
			t.Errorf("%q and %q: %s, not %s", tc.stem, tc.words, got, tc.want)
		}
	}
}

// TestPartyWork: the songs are prepared in the singers' order; those that
// wait for the host, were dropped or aren't sung are left out.
func TestPartyWork(t *testing.T) {
	now := time.Now()
	p := &party{token: "work", made: now, seen: now, separating: true, list: []*partyRequest{
		{no: 1, sing: true, state: partyQueued, partySong: partySong{ID: 1}},
		{no: 2, state: partyQueued, partySong: partySong{ID: 2}},
		{no: 3, sing: true, state: partyWaits, partySong: partySong{ID: 3}},
		{no: 4, sing: true, state: partyQueued, partySong: partySong{ID: 4}},
		{no: 5, sing: true, state: partyQueued, partySong: partySong{ID: 5}},
	}}

	parties.Lock()
	parties.m["work"] = p
	parties.Unlock()

	t.Cleanup(func() {
		parties.Lock()
		delete(parties.m, "work")
		parties.Unlock()
	})

	var did []uint

	p.work(&p.separating, func(r *partyRequest) *string { return &r.stem }, func(_ context.Context, s *partySong, _ bool) bool {
		did = append(did, s.ID)

		if s.ID == 1 {
			parties.Lock()
			p.list[3].state = partyRemoved
			parties.Unlock()
		}

		return s.ID == 1
	})

	if len(did) != 2 || did[0] != 1 || did[1] != 5 {
		t.Errorf("prepared: %v", did)
	}

	if p.separating || p.list[0].stem != singReady || p.list[4].stem != singFailed || p.list[2].stem != singWaits {
		t.Errorf("states: %q %q %q", p.list[0].stem, p.list[2].stem, p.list[4].stem)
	}
}

// TestSingerStem: the instrumental comes from the service, a failure stays
// one until the host wants another try, and a song nobody sings any more
// stops.
func TestSingerStem(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Music: mediaGroup("M")}})

	fail := true
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil || fail {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}
		defer f.Close()

		_, _ = io.Copy(w, f)
	}))
	t.Cleanup(service.Close)

	root := t.TempDir()
	g := config.GetSettingsGeneral()
	oldDir, oldURL := g.CoverCacheDir, g.KaraokeSeparationURL
	g.CoverCacheDir, g.KaraokeSeparationURL = filepath.Join(root, "covers"), service.URL

	t.Cleanup(func() { g.CoverCacheDir, g.KaraokeSeparationURL = oldDir, oldURL })

	song := &partySong{loc: filepath.Join(root, "song.wav")}
	if err := os.WriteFile(song.loc, []byte(strings.Repeat("RIFFdata", 4096)), 0o600); err != nil {
		t.Fatal(err)
	}

	if singerStem(t.Context(), song, false) {
		t.Error("ready although the service failed")
	}

	fail = false

	if singerStem(t.Context(), song, false) {
		t.Error("a failure was tried again unasked")
	}

	if !singerStem(t.Context(), song, true) {
		t.Fatal("another try didn't help")
	}

	if stem, state := karaokeStem(song.loc, false); state != karaokeReady || stem == "" {
		t.Errorf("the instrumental: %q %s", stem, state)
	}

	// The queue is taken: a singer who left doesn't wait in it.
	other := &partySong{loc: filepath.Join(root, "other.wav")}
	if err := os.WriteFile(other.loc, []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}

	karaokeSem <- struct{}{}

	defer func() { <-karaokeSem }()

	ctx, cancel := context.WithTimeoutCause(t.Context(), 50*time.Millisecond, errors.New("gone"))
	defer cancel()

	if singerStem(ctx, other, false) {
		t.Error("ready without a separation")
	}
}

// TestSingerLyrics: a text next to the song is found, and a missing one is
// looked for again only when wanted.
func TestSingerLyrics(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Music: mediaGroup("M")}})

	song := &partySong{Title: "Song", loc: filepath.Join(t.TempDir(), "song.wav")}
	if out, err := exec.CommandContext(t.Context(), ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1", song.loc).
		CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, out)
	}

	karaokeLyricsCache.Store(song.loc, karaokeLyrics{until: time.Now().Add(time.Hour)})
	t.Cleanup(func() { karaokeLyricsCache.Delete(song.loc) })

	if err := os.WriteFile(strings.TrimSuffix(song.loc, ".wav")+".lrc", []byte("[00:00.10]La\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if singerLyrics(t.Context(), song, false) {
		t.Error("the remembered answer wasn't used")
	}

	if !singerLyrics(t.Context(), song, true) {
		t.Error("the lyrics weren't found")
	}
}
