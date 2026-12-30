package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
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
	whisperSem  = make(chan struct{}, 1) // one recognition at a time: others would run into its timeout
)

// karaokeAgedMark is the empty file left for an instrumental the
// retention (cache_keep_days) removed: the precache job doesn't separate
// that song again, only playing it in karaoke mode does.
func karaokeAgedMark(stem string) string {
	return logger.JoinStrings(strings.TrimSuffix(stem, ".audio"), ".aged")
}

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
			logger.JoinStrings(path, "|", strconv.FormatInt(
				st.Size(),
				10,
			), "|", st.ModTime().
				UTC().
				Format(time.RFC3339Nano)),
		),
	)

	return filepath.Join(karaokeCacheDir(), logger.JoinStrings(hex.EncodeToString(h[:]), ".audio"))
}

// karaokeStem is the separated instrumental of a file ("" while there is
// none) and its state; start begins the separation when it is due.
func karaokeStem(path string, start bool) (string, string) {
	stem, state, service := planKaraokeStem(path, start)
	if service != "" {
		go func() { _ = separateKaraoke(context.Background(), service, path, stem) }()
	}

	if state == karaokeReady {
		return stem, state
	}

	return "", state
}

// planKaraokeStem reserves a separation for exactly one caller. A service
// URL is returned only to the caller that owns the reservation.
func planKaraokeStem(path string, start bool) (stem, state, service string) {
	stem = karaokeStemPath(path)
	if stem == "" {
		return "", karaokeOff, ""
	}

	if st, err := os.Stat(stem); err == nil && st.Size() > 0 {
		return stem, karaokeReady, ""
	}

	service = config.GetSettingsGeneral().KaraokeSeparationURL
	if service == "" {
		return "", karaokeOff, ""
	}

	job := karaokeJob{state: karaokeWorking, at: time.Now()}
	for {
		value, loaded := karaokeJobs.Load(stem)
		if loaded {
			current, _ := value.(karaokeJob)
			if current.state == karaokeWorking || time.Since(current.at) < karaokeRetry {
				return "", current.state, ""
			}

			if start && karaokeJobs.CompareAndSwap(stem, current, job) {
				return stem, karaokeWorking, service
			}
		} else if start {
			if _, loaded := karaokeJobs.LoadOrStore(stem, job); !loaded {
				return stem, karaokeWorking, service
			}
		}

		if !start {
			return "", karaokeOff, ""
		}
	}
}

func separateKaraoke(parent context.Context, service, path, stem string) error {
	select {
	case karaokeSem <- struct{}{}:
	case <-parent.Done():
		karaokeJobs.Delete(stem)

		return parent.Err()
	}

	defer func() { <-karaokeSem }()

	// Playback may have finished the work between the first disk check and
	// this reservation.
	if st, err := os.Stat(stem); err == nil && st.Size() > 0 {
		karaokeJobs.Delete(stem)

		return nil
	}

	ctx, cancel := context.WithTimeout(parent, separator.Timeout)
	defer cancel()

	err := separator.Instrumental(ctx, service, path, stem)
	if err != nil && parent.Err() == nil {
		logger.Logtype("warn", 0).Err(err).Str("file", path).Msg("Karaoke: separation failed")
		karaokeJobs.Store(stem, karaokeJob{state: karaokeFailed, at: time.Now()})
	} else {
		karaokeJobs.Delete(stem)
	}

	if err == nil {
		_ = os.Remove(karaokeAgedMark(stem))

		// An instrumental is as big as the song: with a retention the old
		// ones go as new ones come, not only in the daily cache cleanup.
		var res cacheCleanupResult

		cleanupAgedFolder(parent, &res, time.Now(), "karaoke")
	}

	return err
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
	failed bool // Whisper couldn't be asked: there may be lyrics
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
		for tIndex := range times {
			out = append(out, playCue{Start: times[tIndex], Text: text, W: words})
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

	for outIndex := range out {
		if outIndex+1 < len(out) {
			out[outIndex].End = out[outIndex+1].Start
		} else {
			out[outIndex].End = out[outIndex].Start + 5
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

		wList := strings.Fields(chunk)
		for fieldIndex := range wList {
			words = append(words, wList[fieldIndex])

			if fieldIndex == 0 {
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

	return logger.JoinStringsSep(words, " "), times
}

// whisperLine is a Whisper segment as a karaoke line with its words'
// times when the service sent them.
func whisperLine(s whisper.Segment, text string) playCue {
	cue := playCue{Start: s.Start, End: s.End, Text: text}

	words := strings.Fields(text)
	if len(s.Words) == len(words) {
		cue.W = make([]float64, len(words))
		for wordIndex := range s.Words {
			w := &s.Words[wordIndex]

			cue.W[wordIndex] = w.Start
		}
	}

	return cue
}

// fillWordTimes gives every word of the synced lines a start time: the
// known ones (enhanced LRC, Whisper) stay, the others are spread over the
// line by their length; a line is sung at most about three words a
// second, so a pause before the next line doesn't stretch it.
func fillWordTimes(lines []playCue) {
	for lineIndex := range lines {
		l := &lines[lineIndex]

		words := strings.Fields(l.Text)
		if len(words) == 0 {
			l.W = nil
			continue
		}

		if len(l.W) != len(words) {
			l.W = make([]float64, len(words))
			for elementIndex := range l.W {
				l.W[elementIndex] = -1
			}
		}

		weights := make([]float64, len(words))
		chars := 0

		for wordIndex := range words {
			n := utf8.RuneCountInString(words[wordIndex])

			chars += n

			weights[wordIndex] = float64(n) + 2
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
			for iteration := a; iteration < b; iteration++ {
				total += weights[iteration]
			}

			acc := 0.0
			for iteration2 := a + 1; iteration2 < b; iteration2++ {
				acc += weights[iteration2-1]

				l.W[iteration2] = l.W[a] + (stop-l.W[a])*acc/total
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
	return loadLyrics(ctx, path, m, duration, true)
}

// loadLyrics is loadKaraokeLyrics; without whisper only the lyrics found
// quickly (files, tags, the lyrics services), cached apart.
func loadLyrics(
	ctx context.Context,
	path string,
	m playMeta,
	duration float64,
	useWhisper bool,
) karaokeLyrics {
	key := path
	if !useWhisper {
		key = logger.JoinStrings(key, "\x00quick")
	}

	if v, ok := karaokeLyricsCache.Load(key); ok && time.Now().Before(v.(karaokeLyrics).until) {
		out, _ := v.(karaokeLyrics)
		return out
	}

	res := findKaraokeLyrics(ctx, path, m, duration, useWhisper)

	res.until = time.Now().Add(lyricsCacheTime)
	if res.failed {
		res.until = time.Now().Add(5 * time.Minute)
	}

	if res.Synced {
		fillWordTimes(res.Lines)
	}

	if res.Lines == nil {
		res.Lines = make([]playCue, 0)
	}

	// The listener left while they were loading: nothing found then doesn't
	// mean there are none.
	if ctx.Err() == nil {
		karaokeLyricsCache.Store(key, res)
	}

	return res
}

func findKaraokeLyrics(
	ctx context.Context,
	path string,
	m playMeta,
	duration float64,
	useWhisper bool,
) karaokeLyrics {
	if b, err := os.ReadFile(
		logger.JoinStrings(strings.TrimSuffix(path, filepath.Ext(path)), ".lrc"),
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

	failed := false

	if w := providers.GetWhisper(); w != nil && useWhisper {
		if st, err := os.Stat(path); err == nil && st.Size() < 100<<20 {
			if audio, err := os.ReadFile(path); err == nil {
				select {
				case whisperSem <- struct{}{}:
				case <-ctx.Done():
					return karaokeLyrics{}
				}

				wctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				segs, err := w.Transcribe(wctx, audio, filepath.Base(path), "")

				cancel()

				<-whisperSem

				if err != nil {
					failed = true

					logger.Logtype("warn", 0).
						Err(err).
						Str("file", path).
						Msg("Karaoke: Whisper transcription failed")
				}

				var lines []playCue

				for segIndex := range segs {
					s := segs[segIndex]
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
		return karaokeLyrics{Lines: plainLines(tag), Source: "tag", failed: failed}
	}

	lctx, cancel = context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if text := lyrics.Fetch(lctx, m.Artist, m.Title, m.Album); text != "" {
		return karaokeLyrics{Lines: plainLines(text), Source: "web", failed: failed}
	}

	return karaokeLyrics{failed: failed}
}

// karaokePrefetching are the files whose lyrics are being loaded ahead.
var karaokePrefetching sync.Map // path -> true

// karaokePrefetch starts the separation of a track and loads its lyrics in
// the background (the next track of the player's list, while the current
// one plays), once at a time per file.
func karaokePrefetch(path string, m playMeta, duration float64) {
	karaokeStem(path, true)

	if v, ok := karaokeLyricsCache.Load(path); ok && time.Now().Before(v.(karaokeLyrics).until) {
		return
	}

	if _, busy := karaokePrefetching.LoadOrStore(path, true); busy {
		return
	}

	go func(m playMeta) {
		defer karaokePrefetching.Delete(path)

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		loadKaraokeLyrics(ctx, path, m, duration)
	}(m)
}

// HandlePlayerKaraoke answers a track's karaoke data
// (/library/play/:kind/:id/karaoke): the lyrics and the state of the
// separated instrumental (starting the separation); with state=1 only the
// state; with prefetch=1 it starts both in the background and answers at
// once (the player's next tracks); with ready=1 it starts both and answers
// whether they are there (the player waits for them).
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

	if c.Query("prefetch") == "1" || c.Query("ready") == "1" {
		karaokePrefetch(
			path,
			playMetaOf(c.Param("kind"), new(c.Param("id")), path, requestLanguage(c), p),
			p.Duration,
		)

		if c.Query("ready") == "1" {
			_, state := karaokeStem(path, false)
			words := karaokeWorking

			if v, ok := karaokeLyricsCache.Load(path); ok && time.Now().Before(v.(karaokeLyrics).until) {
				words = karaokeReady
				if len(v.(karaokeLyrics).Lines) == 0 {
					words = karaokeOff
				}
			}

			c.JSON(http.StatusOK, gin.H{"stem": state, "words": words})

			return
		}

		c.Status(http.StatusAccepted)

		return
	}

	// Lyrics alone (the Lyrics button): the song keeps its vocals, so no
	// separation; Whisper only when asked (it takes minutes).
	if c.Query("lyrics") == "1" {
		m := playMetaOf(c.Param("kind"), new(c.Param("id")), path, requestLanguage(c), p)
		l := loadLyrics(c.Request.Context(), path, m, p.Duration, c.Query("whisper") == "1")

		c.JSON(http.StatusOK, gin.H{
			"lines":   l.Lines,
			"synced":  l.Synced,
			"source":  l.Source,
			"whisper": providers.GetWhisper() != nil,
		})

		return
	}

	_, state := karaokeStem(path, true)
	out := gin.H{"stem": state, "stereo": karaokeStereo(p)}

	if c.Query("state") == "1" {
		c.JSON(http.StatusOK, out)

		return
	}

	m := playMetaOf(c.Param("kind"), new(c.Param("id")), path, requestLanguage(c), p)
	l := loadKaraokeLyrics(c.Request.Context(), path, m, p.Duration)

	out["lines"], out["synced"], out["source"] = l.Lines, l.Synced, l.Source

	c.JSON(http.StatusOK, out)
}

// karaokeVideo* is the picture of a karaoke video (casting to a TV): the
// lyrics on a dark background.
const (
	karaokeVideoSize = "1280x720"
	karaokeVideoBG   = "0x101018"
)

// karaokeVideoArgs ends ffmpeg's arguments (args: up to the song's input)
// for a karaoke video: the lyrics the player loaded drawn on a background,
// the song (through af, the vocal filter, when set) as AAC, as fragmented
// MP4.
func karaokeVideoArgs(
	args []string,
	path string,
	start float64,
	kbps int,
	af string,
) ([]string, bool, error) {
	ass, err := karaokeASSFile(path, start)
	if err != nil {
		return nil, false, err
	}

	graph, audio := logger.JoinStrings("[1:v]ass=", ffFilterPath(ass), "[v]"), "0:a:0"
	if af != "" {
		graph = logger.JoinStrings(graph, ";[0:a:0]", af, "[a]")

		audio = "[a]"
	}

	return append(
		args,
		"-f",
		"lavfi",
		"-i",
		"color=c="+karaokeVideoBG+":s="+karaokeVideoSize+":r=25",
		"-filter_complex",
		graph,
		"-map",
		"[v]",
		"-map",
		audio,
		"-c:v",
		"libx264",
		"-preset",
		"veryfast",
		"-tune",
		"stillimage",
		"-pix_fmt",
		"yuv420p",
		"-g",
		"50",
		"-c:a",
		"aac",
		"-b:a",
		logger.JoinStrings(strconv.Itoa(min(max(kbps, 128), 320)), "k"),
		"-ar",
		"44100",
		"-ac",
		"2",
		"-shortest",
		"-f",
		"mp4",
		"-movflags",
		"frag_keyframe+empty_moov+default_base_moof",
		"pipe:1",
	), false, nil
}

// karaokeASSFile writes the karaoke video's lyrics as ASS for a stream
// that starts at start: the line being sung large, its words lighting up as
// they are sung (\kf), the next line below it. Without synced lyrics (the
// player loads them when karaoke starts) the picture stays empty.
func karaokeASSFile(path string, start float64) (string, error) {
	var lines []playCue

	if v, ok := karaokeLyricsCache.Load(path); ok {
		if l, ok := v.(karaokeLyrics); ok && l.Synced {
			lines = l.Lines
		}
	}

	var b strings.Builder

	b.WriteString(
		"[Script Info]\nScriptType: v4.00+\nPlayResX: 1280\nPlayResY: 720\nScaledBorderAndShadow: yes\nWrapStyle: 0\n\n",
	)
	b.WriteString(
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, " +
			"Bold, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV\n",
	)
	// Sung words turn gold (Primary) from white (Secondary).
	b.WriteString(
		"Style: Sing,Sans,62,&H0000D7FF,&H00FFFFFF,&H00000000,&H80000000,1,1,3,1,5,60,60,0\n",
	)
	b.WriteString(
		"Style: Next,Sans,42,&H00A0A0A0,&H00A0A0A0,&H00000000,&H80000000,0,1,2,0,5,60,60,0\n\n",
	)
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Text\n")

	for lineIndex := range lines {
		l := &lines[lineIndex]

		if l.End-start <= 0 {
			continue
		}

		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Sing,{\\pos(640,330)}%s\n",
			assTime(l.Start-start), assTime(l.End-start), karaokeASSWords(*l))

		if lineIndex+1 < len(lines) {
			fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Next,{\\pos(640,450)}%s\n",
				assTime(l.Start-start), assTime(l.End-start), assText(lines[lineIndex+1].Text))
		}
	}

	sum := sha1.Sum(fmt.Appendf(nil, "karaoke|%s|%.3f|%d", path, start, len(lines)))
	out := filepath.Join(
		subCacheDir(),
		logger.JoinStrings("karaoke-", hex.EncodeToString(sum[:10]), ".ass"),
	)

	if err := os.MkdirAll(subCacheDir(), 0o755); err != nil {
		return "", err
	}

	return out, os.WriteFile(out, []byte(b.String()), 0o644)
}

// karaokeASSWords is a line with a \kf tag per word: the time from the
// word's start to the next one's (the line's end for the last), after a
// pause until the first word.
func karaokeASSWords(l playCue) string {
	words := strings.Fields(l.Text)
	if len(words) == 0 || len(l.W) != len(words) {
		return assText(l.Text)
	}

	cs := func(sec float64) int { return max(int(sec*100+0.5), 0) }

	var b strings.Builder

	if lead := cs(l.W[0] - l.Start); lead > 0 {
		fmt.Fprintf(&b, "{\\k%d}", lead)
	}

	for wordIndex := range words {
		end := l.End
		if wordIndex+1 < len(words) {
			end = l.W[wordIndex+1]
		}

		if wordIndex > 0 {
			b.WriteString(" ")
		}

		fmt.Fprintf(&b, "{\\kf%d}%s", cs(end-l.W[wordIndex]), assText(words[wordIndex]))
	}

	return b.String()
}
