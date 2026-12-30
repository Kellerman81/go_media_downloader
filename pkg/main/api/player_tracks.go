package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// Audio tracks and subtitles of videos. An audio track other than the
// first is mapped by ffmpeg (a=N, the file is repackaged or converted).
// Text subtitles, in the file or in files next to it, go to the browser as
// cues (sub endpoint) and are shown in the video's text track, shifted to
// where a converted stream starts. Picture subtitles (Blu-ray, DVD) can't be
// shown as text: they are burned into a converted stream (burn=N).

// playTrack is an audio or subtitle stream of a file; Index counts per
// stream type (ffmpeg's 0:a:N / 0:s:N).
type playTrack struct {
	Index    int
	Lang     string // two-letter code when known, else as tagged
	Title    string
	Codec    string
	Channels int
	Default  bool
	Forced   bool
}

// imageSubCodecs can only be burned in.
var imageSubCodecs = map[string]bool{
	"hdmv_pgs_subtitle": true,
	"dvd_subtitle":      true,
	"dvb_subtitle":      true,
	"xsub":              true,
}

// textSubCodecs convert to cues.
var textSubCodecs = map[string]bool{
	"subrip":   true,
	"srt":      true,
	"ass":      true,
	"ssa":      true,
	"mov_text": true,
	"webvtt":   true,
	"text":     true,
}

var subFileExts = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true}

var videoFileExts = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".m4v":  true,
	".avi":  true,
	".webm": true,
	".mov":  true,
	".wmv":  true,
	".ts":   true,
	".m2ts": true,
	".mpg":  true,
	".mpeg": true,
	".divx": true,
	".flv":  true,
}

var langNames = map[string]string{
	"en": "English",
	"de": "German",
	"fr": "French",
	"es": "Spanish",
	"it": "Italian",
	"ja": "Japanese",
	"nl": "Dutch",
	"pt": "Portuguese",
	"ru": "Russian",
	"pl": "Polish",
	"sv": "Swedish",
	"da": "Danish",
	"no": "Norwegian",
	"fi": "Finnish",
	"tr": "Turkish",
	"ko": "Korean",
	"zh": "Chinese",
	"cs": "Czech",
	"hu": "Hungarian",
	"el": "Greek",
	"ar": "Arabic",
	"he": "Hebrew",
	"hi": "Hindi",
}

// langCode normalises a language tag ("eng", "English", "en") to two
// letters; "" for undetermined.
func langCode(s string) string {
	return config.LanguageCode(s)
}

// langLabel is a language name (langNames) for the page; trackLabel's
// parameter t hides t().
func langLabel(name string) string {
	return t(name)
}

// trackNumberLabel is "Track 3" for a track without a language.
func trackNumberLabel(n int) string {
	return tf("Track %d", n)
}

// trackLabel is "English · AC3 5.1 · Director's comments".
func trackLabel(t playTrack, n int, audio bool) string {
	parts := make([]string, 0)

	switch name := langNames[t.Lang]; {
	case name != "":
		parts = append(parts, langLabel(name))
	case t.Lang != "":
		parts = append(parts, t.Lang)
	default:
		parts = append(parts, trackNumberLabel(n+1))
	}

	if audio && t.Codec != "" {
		codec := strings.ToUpper(t.Codec)
		if t.Channels > 0 {
			codec = logger.JoinStrings(
				codec,
				" ",
				map[int]string{1: "mono", 2: "stereo", 6: "5.1", 8: "7.1"}[t.Channels],
			)
		}

		parts = append(parts, strings.TrimSpace(codec))
	}

	if t.Title != "" && !strings.EqualFold(t.Title, langNames[t.Lang]) {
		parts = append(parts, t.Title)
	}

	return logger.JoinStringsSep(parts, " · ")
}

// playAudioInfo and playSubInfo are what the player lists.
type playAudioInfo struct {
	Index   int    `json:"index"`
	Label   string `json:"label"`
	Lang    string `json:"lang"`
	Default bool   `json:"default"`
}

type playSubInfo struct {
	ID     string `json:"id"` // sN: stream N of the file, xN: file N next to it
	Label  string `json:"label"`
	Lang   string `json:"lang"`
	Forced bool   `json:"forced"`
	Image  bool   `json:"image"` // burned in (the stream is converted)
}

func audioInfos(p playProbe) []playAudioInfo {
	out := make([]playAudioInfo, 0, len(p.AudioTracks))
	for audioTrackIndex := range p.AudioTracks {
		t := &p.AudioTracks[audioTrackIndex]

		out = append(
			out,
			playAudioInfo{
				Index:   t.Index,
				Label:   trackLabel(*t, audioTrackIndex, true),
				Lang:    t.Lang,
				Default: t.Default,
			},
		)
	}

	return out
}

func subInfos(path string, p playProbe) []playSubInfo {
	out := make([]playSubInfo, 0)

	for subTrackIndex := range p.SubTracks {
		t := &p.SubTracks[subTrackIndex]

		if !imageSubCodecs[t.Codec] && !textSubCodecs[t.Codec] {
			continue
		}

		label := trackLabel(*t, subTrackIndex, false)
		if t.Forced {
			label = logger.JoinStrings(label, " (forced)")
		}

		if imageSubCodecs[t.Codec] {
			label = logger.JoinStrings(label, " – burned in")
		}

		out = append(
			out,
			playSubInfo{
				ID:     logger.JoinStrings("s", strconv.Itoa(t.Index)),
				Label:  label,
				Lang:   t.Lang,
				Forced: t.Forced,
				Image:  imageSubCodecs[t.Codec],
			},
		)
	}

	fList := externalSubs(path)
	for elementIndex := range fList {
		f := &fList[elementIndex]

		label := f.Label
		if name := langNames[f.Lang]; name != "" {
			label = logger.JoinStrings(langLabel(name), " (", f.Label, ")")
		}

		out = append(
			out,
			playSubInfo{
				ID:     logger.JoinStrings("x", strconv.Itoa(elementIndex)),
				Label:  logger.JoinStrings(label, t(" – file")),
				Lang:   f.Lang,
				Forced: f.Forced,
			},
		)
	}

	return out
}

// extSub is a subtitle file next to a video.
type extSub struct {
	Path   string
	Label  string // the part of the name after the video's, e.g. "en.forced"
	Lang   string
	Forced bool
}

// externalSubs finds subtitle files of a video: named like it ("Movie.en.srt")
// in its folder or a Subs folder, all files in Subs/<video name>/, and any
// subtitle file when the folder holds only this video.
func externalSubs(video string) []extSub {
	dir := filepath.Dir(video)
	base := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	lbase := strings.ToLower(base)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	videos := 0

	var subsDir string

	for entryIndex2 := range entries {
		e := entries[entryIndex2]
		switch {
		case e.IsDir() && strings.EqualFold(e.Name(), "subs"):
			subsDir = filepath.Join(dir, e.Name())
		case !e.IsDir() && videoFileExts[strings.ToLower(filepath.Ext(e.Name()))]:
			videos++
		}
	}

	var out []extSub

	add := func(folder, name string, anyLang bool) {
		ext := strings.ToLower(filepath.Ext(name))
		if !subFileExts[ext] {
			return
		}

		stem := strings.TrimSuffix(name, filepath.Ext(name))

		rest := stem
		if strings.HasPrefix(strings.ToLower(stem), lbase) {
			rest = strings.Trim(stem[len(base):], ". _-")
		} else if !anyLang {
			return
		}

		s := extSub{Path: filepath.Join(folder, name), Label: rest}
		if s.Label == "" {
			s.Label = strings.TrimPrefix(ext, ".")
		}

		toks := strings.FieldsFunc(
			strings.ToLower(rest),
			func(r rune) bool { return r == '.' || r == '_' || r == '-' || r == ' ' },
		)
		for tokIndex := range toks {
			tok := toks[tokIndex]
			switch {
			case tok == "forced":
				s.Forced = true
			case s.Lang == "" && (config.IsLanguageName(tok) || langNames[tok] != ""):
				s.Lang = langCode(tok)
			}
		}

		out = append(out, s)
	}

	for entryIndex := range entries {
		e := entries[entryIndex]
		if !e.IsDir() {
			add(dir, e.Name(), videos <= 1)
		}
	}

	if subsDir != "" {
		if sub, err := os.ReadDir(subsDir); err == nil {
			for subIndex := range sub {
				e := sub[subIndex]
				if e.IsDir() && strings.EqualFold(e.Name(), base) {
					if inner, err := os.ReadDir(filepath.Join(subsDir, e.Name())); err == nil {
						for innerIndex := range inner {
							f := inner[innerIndex]
							if !f.IsDir() {
								add(filepath.Join(subsDir, e.Name()), f.Name(), true)
							}
						}
					}

					continue
				}

				if !e.IsDir() {
					add(subsDir, e.Name(), videos <= 1)
				}
			}
		}
	}

	slices.SortStableFunc(out, func(a, b extSub) int { return strings.Compare(a.Path, b.Path) })

	return out
}

// playSel is the audio track and burned-in subtitle of a stream.
type playSel struct {
	Audio int // 0:a:N
	Burn  int // 0:s:N burned in, -1 none
	// BurnSub: a text subtitle (sN, xN) burned in (the account's sub_burn
	// "always"), styled by SubStyle.
	BurnSub  string
	SubStyle subStyle

	// The account's choices (My Account): upscale video up to this height
	// (0: never), audio above the file's bitrate.
	UpscaleTo  int
	AudioAbove bool
	Boost      float64 // of surround mixed down to stereo (0: the server's)

	// Karaoke: music without the vocals (player_karaoke.go); KaraokeVideo
	// adds a picture with the lyrics (a TV when casting).
	Karaoke      bool
	KaraokeVideo bool
}

// defaultSel plays the first audio track without burned-in subtitles.
var defaultSel = playSel{Burn: -1}

// isDefault: the file can be sent as it is.
func (s playSel) isDefault() bool { return s.Audio == 0 && s.Burn < 0 && s.BurnSub == "" && !s.Karaoke }

// selFromQuery reads a= and burn= and checks them against the file.
func selFromQuery(c *gin.Context, p playProbe) (playSel, error) {
	s := defaultSel
	acc := accessOf(c)
	up := playUpscaleOf(acc)

	s.UpscaleTo, s.AudioAbove = up.Video, up.Audio
	s.Boost = downmixBoostOf(new(accName(acc)))

	if v := c.Query("a"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n >= max(len(p.AudioTracks), 1) {
			return s, fmt.Errorf("unknown audio track %q", v)
		}

		s.Audio = n
	}

	s.Karaoke = c.Query("karaoke") == "1"
	s.KaraokeVideo = s.Karaoke && c.Query("kvideo") == "1"

	if v := c.Query("burnsub"); v != "" {
		if !burnSubRe.MatchString(v) {
			return s, fmt.Errorf("unknown subtitle %q", v)
		}

		s.BurnSub = v
		s.SubStyle = subStyleOf(accName(accessOf(c)))
	}

	if v := c.Query("burn"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n >= len(p.SubTracks) || !imageSubCodecs[p.SubTracks[n].Codec] {
			return s, fmt.Errorf("unknown picture subtitle %q", v)
		}

		s.Burn = n
	}

	return s, nil
}

// playCue is one subtitle line, in seconds of the file.
type playCue struct {
	Start float64 `json:"s"`
	End   float64 `json:"e"`
	Text  string  `json:"t"`
	// W: karaoke lines' word start times, one per word of Text (split at
	// white space); -1 for unknown ones before fillWordTimes.
	W []float64 `json:"w,omitempty"`
}

// subCacheDir holds converted subtitles, next to the cover cache.
func subCacheDir() string {
	return filepath.Join(filepath.Dir(filepath.Clean(coverCacheDir())), "subs")
}

// HandlePlayerSub returns the cues of a text subtitle
// (/library/play/:kind/:id/sub/:sid).
func HandlePlayerSub(c *gin.Context) {
	cues, status, msg := playerSubCues(c)
	if status != http.StatusOK {
		c.JSON(status, gin.H{"error": msg})

		return
	}

	c.JSON(http.StatusOK, gin.H{"cues": cues})
}

// playerSubCues reads the text subtitle :sid of the request's :kind/:id;
// on failure the HTTP status and message.
func playerSubCues(c *gin.Context) ([]playCue, int, string) {
	path, pk, ok := playFileFor(c)
	if !ok || pk.Audio {
		return nil, http.StatusNotFound, "file not found"
	}

	return subCuesOf(c.Request.Context(), path, c.Param("sid"))
}

// subCuesOf reads the text subtitle sid (sN: stream N of the file, xN: the
// file N next to it) of the media file at path.
func subCuesOf(ctx context.Context, path, sid string) ([]playCue, int, string) {
	n, err := strconv.Atoi(sid[min(1, len(sid)):])
	if err != nil || n < 0 || len(sid) < 2 {
		return nil, http.StatusBadRequest, "unknown subtitle"
	}

	// src is the file ffmpeg reads; mapArg picks the stream, all are the
	// streams converted with it.
	var (
		src, mapArg string
		all         []string
	)

	switch sid[0] {
	case 's':
		p, err := probeMedia(ctx, path)
		if err != nil || n >= len(p.SubTracks) || !textSubCodecs[p.SubTracks[n].Codec] {
			return nil, http.StatusBadRequest, "unknown subtitle"
		}

		src, mapArg = path, logger.JoinStrings("0:s:", strconv.Itoa(n))

		items := p.SubTracks
		for itemIndex := range items {
			t := items[itemIndex]
			if textSubCodecs[t.Codec] {
				all = append(all, logger.JoinStrings("0:s:", strconv.Itoa(t.Index)))
			}
		}

	case 'x':
		subs := externalSubs(path)
		if n >= len(subs) {
			return nil, http.StatusBadRequest, "unknown subtitle"
		}

		src, mapArg = subs[n].Path, "0:s:0"

	default:
		return nil, http.StatusBadRequest, "unknown subtitle"
	}

	cues, err := subtitleCues(ctx, src, mapArg, all)
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("file", src).
			Msg("Player: subtitle conversion failed")

		return nil, http.StatusInternalServerError, tf(
			"The subtitle can't be read: %s",
			err.Error(),
		)
	}

	return cues, http.StatusOK, ""
}

// subSourceExt is the file next to a source's cached subtitles that holds
// the source path.
const subSourceExt = ".src"

// subSourceKey names the cache files of one source file.
func subSourceKey(src string) string {
	sum := sha1.Sum([]byte(src))
	return hex.EncodeToString(sum[:8])
}

// subCacheName is the cache file of stream mapArg of src as modified at
// mod: <source key>-<mod time ns>-<stream hash>.json, so the cleanup finds
// the conversions of removed and replaced files.
func subCacheName(src string, mod time.Time, mapArg string) string {
	sum := sha1.Sum([]byte(mapArg))

	return logger.JoinStrings(subSourceKey(
		src,
	), "-", strconv.FormatInt(
		mod.UnixNano(),
		10,
	), "-", hex.EncodeToString(
		sum[:6],
	), ".json")
}

// subLocks serialises the conversions of one file, so a second request
// waits for the first and then reads the cache.
var subLocks sync.Map // source path -> *sync.Mutex

// subtitleCues returns the cues of stream want of src, converted with
// ffmpeg and cached by file, modification time and stream. Reading a
// stream of a large file means reading all of it, so the streams in all
// are converted in the same pass.
func subtitleCues(ctx context.Context, src, want string, all []string) ([]playCue, error) {
	st, err := os.Stat(src)
	if err != nil {
		return nil, err
	}

	cacheFile := func(mapArg string) string {
		return filepath.Join(subCacheDir(), subCacheName(src, st.ModTime(), mapArg))
	}

	cached := func(mapArg string) ([]playCue, bool) {
		var cues []playCue

		b, err := os.ReadFile(cacheFile(mapArg))

		return cues, err == nil && json.Unmarshal(b, &cues) == nil
	}

	if cues, ok := cached(want); ok {
		return cues, nil
	}

	mu, _ := subLocks.LoadOrStore(src, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	if cues, ok := cached(want); ok {
		return cues, nil
	}

	missing := []string{want}

	for allIndex := range all {
		m := all[allIndex]
		if _, ok := cached(m); !ok && m != want {
			missing = append(missing, m)
		}
	}

	if err := os.MkdirAll(subCacheDir(), 0o755); err != nil {
		return nil, err
	}

	// The source path, for the cache cleanup (the names only hold its hash).
	if err := os.WriteFile(
		filepath.Join(subCacheDir(), logger.JoinStrings(subSourceKey(src), subSourceExt)),
		[]byte(src),
		0o644,
	); err != nil {
		return nil, err
	}

	err = convertSubs(ctx, src, missing, cacheFile)
	if err != nil && len(missing) > 1 {
		// One broken stream shouldn't keep the wanted one from working.
		err = convertSubs(ctx, src, missing[:1], cacheFile)
	}

	if err != nil {
		return nil, err
	}

	cues, ok := cached(want)
	if !ok {
		return nil, errors.New("no subtitle written")
	}

	return cues, nil
}

// convertSubs converts streams of src to SRT in one ffmpeg run and stores
// their cues in cacheFile(stream).
func convertSubs(
	ctx context.Context,
	src string,
	streams []string,
	cacheFile func(string) string,
) error {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return err
	}

	tmp, err := os.MkdirTemp(subCacheDir(), "convert-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}

	// Subtitle files are often not UTF-8 (Windows-1252 is the usual
	// European one); ffmpeg assumes UTF-8.
	if subFileExts[strings.ToLower(filepath.Ext(src))] {
		if b, err := os.ReadFile(src); err == nil && !utf8.Valid(b) {
			args = append(args, "-sub_charenc", "CP1252")
		}
	}

	args = append(args, "-i", src)
	for streamIndex := range streams {
		args = append(
			args,
			"-map",
			streams[streamIndex],
			"-f",
			"srt",
			filepath.Join(tmp, logger.JoinStrings(strconv.Itoa(streamIndex), ".srt")),
		)
	}

	// Not bound to the request: a closed player keeps the result for next time.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	defer cancel()

	if out, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}

	for streamIndex2 := range streams {
		b, err := os.ReadFile(
			filepath.Join(tmp, logger.JoinStrings(strconv.Itoa(streamIndex2), ".srt")),
		)
		if err != nil {
			return err
		}

		j, err := json.Marshal(parseSRT(string(b)))
		if err != nil {
			return err
		}

		if err := os.WriteFile(cacheFile(streams[streamIndex2]), j, 0o644); err != nil {
			return err
		}
	}

	return nil
}

var (
	srtTimeRe = regexp.MustCompile(
		`(\d+):(\d{2}):(\d{2})[,.](\d{3})\s*-->\s*(\d+):(\d{2}):(\d{2})[,.](\d{3})`,
	)
	cueTagRe = regexp.MustCompile(`</?([a-zA-Z]+)[^>]*>`)
	assTagRe = regexp.MustCompile(`\{\\[^}]*\}`)
)

func srtSeconds(h, m, s, ms string) float64 {
	hv, _ := strconv.Atoi(h)
	mv, _ := strconv.Atoi(m)
	sv, _ := strconv.Atoi(s)
	msv, _ := strconv.Atoi(ms)

	return float64(hv*3600+mv*60+sv) + float64(msv)/1000
}

// parseSRT reads ffmpeg's SRT output into cues.
func parseSRT(s string) []playCue {
	cues := make([]playCue, 0)
	sc := bufio.NewScanner(strings.NewReader(strings.ReplaceAll(s, "\r\n", "\n")))
	sc.Buffer(make([]byte, 64<<10), 1<<20)

	var (
		cur   *playCue
		lines []string
	)

	flush := func() {
		if cur != nil {
			if t := cueText(logger.JoinStringsSep(lines, "\n")); t != "" {
				cur.Text = t
				cues = append(cues, *cur)
			}
		}

		cur, lines = nil, nil
	}

	for sc.Scan() {
		line := sc.Text()

		if m := srtTimeRe.FindStringSubmatch(line); m != nil {
			// A number line ahead of the times belongs to the next cue.
			if cur != nil && len(lines) > 0 {
				if _, err := strconv.Atoi(strings.TrimSpace(lines[len(lines)-1])); err == nil {
					lines = lines[:len(lines)-1]
				}
			}

			flush()

			cur = &playCue{
				Start: srtSeconds(m[1], m[2], m[3], m[4]),
				End:   srtSeconds(m[5], m[6], m[7], m[8]),
			}

			continue
		}

		if cur == nil {
			continue
		}

		if strings.TrimSpace(line) == "" {
			flush()

			continue
		}

		lines = append(lines, line)
	}

	flush()

	return cues
}

var cueEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// cueText keeps <i>, <b> and <u> and escapes everything else, as WebVTT
// cue text expects.
func cueText(s string) string {
	s = assTagRe.ReplaceAllString(s, "")

	var b strings.Builder

	last := 0

	mList := cueTagRe.FindAllStringSubmatchIndex(s, -1)
	for mIndex := range mList {
		b.WriteString(cueEscaper.Replace(s[last:mList[mIndex][0]]))

		switch tag := strings.ToLower(s[mList[mIndex][2]:mList[mIndex][3]]); tag {
		case "i", "b", "u":
			if strings.HasPrefix(s[mList[mIndex][0]:], "</") {
				b.WriteString("</")
				b.WriteString(tag)
				b.WriteString(">")
			} else {
				b.WriteString("<")
				b.WriteString(tag)
				b.WriteString(">")
			}
		}

		last = mList[mIndex][1]
	}

	b.WriteString(cueEscaper.Replace(s[last:]))

	return strings.TrimSpace(b.String())
}
