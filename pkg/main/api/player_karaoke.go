package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/lyrics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/separator"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/whisper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// Karaoke (music in the player): the stream without the vocals, and the
// lyrics line by line in time with the song.
//
// Vocals: ffmpeg cancels what sits in the middle of the stereo mix
// (karaokeFilter) at once. With karaoke_separation_url the first karaoke
// play also has an AI service separate the song; its instrumental is kept
// in the cache folder and streamed from then on (karaokeStem).
//
// Lyrics, the first that has them: an .lrc file next to the track, a
// lyrics tag with LRC times, LRCLIB's synced lyrics, Whisper (whisper_url)
// listening to the song; else the plain lyrics without times.

// karaokeFilter removes the centre of a stereo mix above 150 Hz (the
// vocals, usually) and keeps the bass below it, which sits in the centre
// too.
const karaokeFilter = "aformat=channel_layouts=stereo,asplit=2[k1][k2];[k1]pan=stereo|c0=c0-c1|c1=c1-c0,highpass=f=150[side];" +
	"[k2]lowpass=f=150[bass];[side][bass]amix=inputs=2:normalize=0"

// The state of a track's separated instrumental.
const (
	karaokeOff     = "off"     // no separation service
	karaokeWorking = "working" // being separated
	karaokeReady   = "ready"   // separated, streamed instead of the filter
	karaokeFailed  = "failed"  // the service failed (retried after an hour)
)

// karaokeRetry is when a failed separation is tried again.
const karaokeRetry = time.Hour

type karaokeJob struct {
	state string
	at    time.Time
}

var (
	karaokeJobs sync.Map                 // stem path -> karaokeJob
	karaokeSem  = make(chan struct{}, 1) // one separation at a time
)

func karaokeCacheDir() string {
	return filepath.Join(filepath.Dir(filepath.Clean(coverCacheDir())), "karaoke")
}

// karaokeStemPath is where the instrumental of a file is kept: named by
// path, size and modification time, so a replaced file is separated again.
func karaokeStemPath(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}

	h := sha1.Sum(
		[]byte(
			path + "|" + strconv.FormatInt(
				st.Size(),
				10,
			) + "|" + st.ModTime().
				UTC().
				Format(time.RFC3339Nano),
		),
	)

	return filepath.Join(karaokeCacheDir(), hex.EncodeToString(h[:])+".audio")
}

// karaokeStem is the separated instrumental of a file ("" while there is
// none) and its state; start begins the separation when it is due.
func karaokeStem(path string, start bool) (string, string) {
	stem := karaokeStemPath(path)
	if stem == "" {
		return "", karaokeOff
	}

	if st, err := os.Stat(stem); err == nil && st.Size() > 0 {
		return stem, karaokeReady
	}

	service := config.GetSettingsGeneral().KaraokeSeparationURL
	if service == "" {
		return "", karaokeOff
	}

	if v, ok := karaokeJobs.Load(stem); ok {
		j, _ := v.(karaokeJob)
		if j.state == karaokeWorking || time.Since(j.at) < karaokeRetry {
			return "", j.state
		}
	}

	if !start {
		return "", karaokeOff
	}

	karaokeJobs.Store(stem, karaokeJob{state: karaokeWorking, at: time.Now()})

	go func() {
		karaokeSem <- struct{}{}
		defer func() { <-karaokeSem }()

		ctx, cancel := context.WithTimeout(context.Background(), separator.Timeout)
		defer cancel()

		if err := separator.Instrumental(ctx, service, path, stem); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", path).Msg("Karaoke: separation failed")
			karaokeJobs.Store(stem, karaokeJob{state: karaokeFailed, at: time.Now()})

			return
		}

		karaokeJobs.Delete(stem)
	}()

	return "", karaokeWorking
}

// karaokeStereo: ffmpeg can only take the vocals out of a stereo mix.
func karaokeStereo(p playProbe) bool {
	return len(p.AudioTracks) > 0 && p.AudioTracks[0].Channels >= 2
}

// karaokeLyrics is what HandlePlayerKaraoke answers about the lyrics.
type karaokeLyrics struct {
	Lines  []playCue `json:"lines"`
	Synced bool      `json:"synced"`
	Source string    `json:"source"`
	until  time.Time
}

var karaokeLyricsCache sync.Map // path -> karaokeLyrics

var (
	lrcTimeRe = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	lrcWordRe = regexp.MustCompile(`<(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?>`)
)

// hasLRCTimes: the text has lines starting with an LRC time.
func hasLRCTimes(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		if loc := lrcTimeRe.FindStringIndex(strings.TrimSpace(line)); loc != nil && loc[0] == 0 {
			return true
		}
	}

	return false
}

// parseLRC reads LRC lyrics ("[01:23.45]line", several times per line
// allowed, word times "<01:23.45>" dropped) into lines in time order; a
// line lasts until the next one starts.
func parseLRC(s string) []playCue {
	var out []playCue

	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())

		var times []float64

		for {
			m := lrcTimeRe.FindStringSubmatchIndex(line)
			if m == nil || m[0] != 0 {
				break
			}

			mins, _ := strconv.Atoi(line[m[2]:m[3]])
			secs, _ := strconv.Atoi(line[m[4]:m[5]])
			t := float64(mins*60 + secs)

			if m[6] >= 0 {
				frac := line[m[6]:m[7]]
				f, _ := strconv.Atoi(frac)

				t += float64(f) / float64(map[int]int{1: 10, 2: 100, 3: 1000}[len(frac)])
			}

			times = append(times, t)
			line = strings.TrimSpace(line[m[1]:])
		}

		text, words := lrcWords(line)
		for _, t := range times {
			out = append(out, playCue{Start: t, Text: text, W: words})
		}
	}

	slices.SortStableFunc(out, func(a, b playCue) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}

		return 0
	})

	for i := range out {
		if i+1 < len(out) {
			out[i].End = out[i+1].Start
		} else {
			out[i].End = out[i].Start + 5
		}
	}

	return out
}

// lrcTime is the seconds of an LRC time's minutes, seconds, fraction.
func lrcTime(mins, secs, frac string) float64 {
	m, _ := strconv.Atoi(mins)
	s, _ := strconv.Atoi(secs)
	t := float64(m*60 + s)

	if frac != "" {
		f, _ := strconv.Atoi(frac)

		t += float64(f) / float64(map[int]int{1: 10, 2: 100, 3: 1000}[len(frac)])
	}

	return t
}

// lrcWords is a line's text without the word times of enhanced LRC
// ("<00:12.34>word") and the start of each word (-1: none given).
func lrcWords(line string) (string, []float64) {
	if !lrcWordRe.MatchString(line) {
		return strings.TrimSpace(line), nil
	}

	var (
		words []string
		times []float64
	)

	next := -1.0
	rest := line

	for rest != "" {
		m := lrcWordRe.FindStringSubmatchIndex(rest)

		chunk := rest
		if m != nil {
			chunk = rest[:m[0]]
		}

		for i, w := range strings.Fields(chunk) {
			words = append(words, w)

			if i == 0 {
				times = append(times, next)
			} else {
				times = append(times, -1)
			}
		}

		if m == nil {
			break
		}

		frac := ""
		if m[6] >= 0 {
			frac = rest[m[6]:m[7]]
		}

		next = lrcTime(rest[m[2]:m[3]], rest[m[4]:m[5]], frac)

		rest = rest[m[1]:]
	}

	return strings.Join(words, " "), times
}

// whisperLine is a Whisper segment as a karaoke line with its words'
// times when the service sent them.
func whisperLine(s whisper.Segment, text string) playCue {
	cue := playCue{Start: s.Start, End: s.End, Text: text}

	words := strings.Fields(text)
	if len(s.Words) == len(words) {
		cue.W = make([]float64, len(words))
		for i, w := range s.Words {
			cue.W[i] = w.Start
		}
	}

	return cue
}

// fillWordTimes gives every word of the synced lines a start time: the
// known ones (enhanced LRC, Whisper) stay, the others are spread over the
// line by their length; a line is sung at most about three words a
// second, so a pause before the next line doesn't stretch it.
func fillWordTimes(lines []playCue) {
	for i := range lines {
		l := &lines[i]

		words := strings.Fields(l.Text)
		if len(words) == 0 {
			l.W = nil
			continue
		}

		if len(l.W) != len(words) {
			l.W = make([]float64, len(words))
			for k := range l.W {
				l.W[k] = -1
			}
		}

		weights := make([]float64, len(words))
		chars := 0

		for k, w := range words {
			n := utf8.RuneCountInString(w)

			chars += n

			weights[k] = float64(n) + 2
		}

		end := min(l.End, l.Start+0.35*float64(len(words))+0.05*float64(chars)+0.3)
		if end <= l.Start {
			end = l.Start + 0.3*float64(len(words))
		}

		if l.W[0] < 0 {
			l.W[0] = l.Start
		}

		// Between two known times (the last one: the line's end) the words
		// get times by their weight.
		for a := 0; a < len(words); {
			b := a + 1
			for b < len(words) && l.W[b] < 0 {
				b++
			}

			stop := end
			if b < len(words) {
				stop = l.W[b]
			}

			total := 0.0
			for k := a; k < b; k++ {
				total += weights[k]
			}

			acc := 0.0
			for k := a + 1; k < b; k++ {
				acc += weights[k-1]

				l.W[k] = l.W[a] + (stop-l.W[a])*acc/total
			}

			a = b
		}
	}
}

// plainLines are lyrics without times, one cue per line.
func plainLines(s string) []playCue {
	var out []playCue

	for line := range strings.SplitSeq(strings.ReplaceAll(s, "\r", ""), "\n") {
		out = append(out, playCue{Text: strings.TrimSpace(line)})
	}

	return out
}

// loadKaraokeLyrics finds the lyrics of a track (cached for a day).
func loadKaraokeLyrics(
	ctx context.Context,
	path string,
	m playMeta,
	duration float64,
) karaokeLyrics {
	if v, ok := karaokeLyricsCache.Load(path); ok && time.Now().Before(v.(karaokeLyrics).until) {
		out, _ := v.(karaokeLyrics)
		return out
	}

	res := findKaraokeLyrics(ctx, path, m, duration)

	res.until = time.Now().Add(lyricsCacheTime)

	if res.Synced {
		fillWordTimes(res.Lines)
	}

	if res.Lines == nil {
		res.Lines = make([]playCue, 0)
	}

	karaokeLyricsCache.Store(path, res)

	return res
}

func findKaraokeLyrics(
	ctx context.Context,
	path string,
	m playMeta,
	duration float64,
) karaokeLyrics {
	if b, err := os.ReadFile(
		strings.TrimSuffix(path, filepath.Ext(path)) + ".lrc",
	); err == nil &&
		hasLRCTimes(string(b)) {
		return karaokeLyrics{Lines: parseLRC(string(b)), Synced: true, Source: "lrc"}
	}

	tag := tagLyrics(ctx, path)
	if hasLRCTimes(tag) {
		return karaokeLyrics{Lines: parseLRC(tag), Synced: true, Source: "tag"}
	}

	lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	synced := lyrics.FetchSynced(lctx, m.Artist, m.Title, m.Album, int(duration+0.5))

	cancel()

	if hasLRCTimes(synced) {
		return karaokeLyrics{Lines: parseLRC(synced), Synced: true, Source: "lrclib"}
	}

	if w := providers.GetWhisper(); w != nil {
		if st, err := os.Stat(path); err == nil && st.Size() < 100<<20 {
			if audio, err := os.ReadFile(path); err == nil {
				wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				segs, err := w.Transcribe(wctx, audio, filepath.Base(path), "")

				cancel()

				if err != nil {
					logger.Logtype("warn", 0).
						Err(err).
						Str("file", path).
						Msg("Karaoke: Whisper transcription failed")
				}

				var lines []playCue

				for _, s := range segs {
					if text := strings.TrimSpace(s.Text); text != "" {
						lines = append(lines, whisperLine(s, text))
					}
				}

				if len(lines) > 0 {
					return karaokeLyrics{Lines: lines, Synced: true, Source: "whisper"}
				}
			}
		}
	}

	if tag != "" {
		return karaokeLyrics{Lines: plainLines(tag), Source: "tag"}
	}

	lctx, cancel = context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if text := lyrics.Fetch(lctx, m.Artist, m.Title, m.Album); text != "" {
		return karaokeLyrics{Lines: plainLines(text), Source: "web"}
	}

	return karaokeLyrics{}
}

// HandlePlayerKaraoke answers a track's karaoke data
// (/admin/library/play/:kind/:id/karaoke): the lyrics and the state of the
// separated instrumental (starting the separation); with state=1 only the
// state.
func HandlePlayerKaraoke(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok || !pk.Audio {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	p, err := probeMedia(c.Request.Context(), path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": t("the file can't be read")})

		return
	}

	_, state := karaokeStem(path, true)
	out := gin.H{"stem": state, "stereo": karaokeStereo(p)}

	if c.Query("state") == "1" {
		c.JSON(http.StatusOK, out)

		return
	}

	m := playMetaOf(c.Param("kind"), c.Param("id"), path, requestLanguage(c), p)
	l := loadKaraokeLyrics(c.Request.Context(), path, m, p.Duration)

	out["lines"], out["synced"], out["source"] = l.Lines, l.Synced, l.Source

	c.JSON(http.StatusOK, out)
}
