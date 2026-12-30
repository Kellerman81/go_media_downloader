package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/whisper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

const (
	langClipSeconds = 30
	// langMinConfidence drops clips Whisper is unsure about; music or credits
	// typically come back below 0.5 (a German film's English end-credits song
	// scored 0.44 as English in testing), speech above 0.8.
	langMinConfidence = 0.7
	// langMinVotes is how many confident clips must agree on a language.
	langMinVotes = 2
)

// langClipPositions are where clips are cut, as a share of the runtime.
// Openings and end credits are avoided: they are often music only.
var langClipPositions = []float64{0.25, 0.5, 0.7}

// langDetector is what the detection needs from the Whisper client.
type langDetector interface {
	DetectLanguage(ctx context.Context, wav []byte) (*whisper.Detection, error)
}

// getLangDetector returns the configured Whisper client, or nil. Tests
// replace it.
var getLangDetector = func() langDetector {
	//nolint:revive // returning a nil *Whisper directly would give a non-nil interface
	if p := providers.GetWhisper(); p != nil {
		return p
	}

	return nil
}

// languageAliases maps ISO 639-1 codes to the other names a language appears
// under in allowed_languages and in audio track tags: ISO 639-2/B, 639-2/T,
// English name and native name.
var languageAliases = map[string][]string{
	"ar": {"ara", "Arabic"},
	"cs": {"cze", "ces", "Czech", "Čeština"},
	"da": {"dan", "Danish", "Dansk"},
	"de": {"ger", "deu", "German", "Deutsch"},
	"el": {"gre", "ell", "Greek"},
	"en": {"eng", "English"},
	"es": {"spa", "Spanish", "Español"},
	"fi": {"fin", "Finnish", "Suomi"},
	"fr": {"fre", "fra", "French", "Français"},
	"he": {"heb", "Hebrew"},
	"hi": {"hin", "Hindi"},
	"hu": {"hun", "Hungarian", "Magyar"},
	"it": {"ita", "Italian", "Italiano"},
	"ja": {"jpn", "Japanese"},
	"ko": {"kor", "Korean"},
	"nl": {"dut", "nld", "Dutch", "Nederlands"},
	"no": {"nor", "Norwegian", "Norsk"},
	"pl": {"pol", "Polish", "Polski"},
	"pt": {"por", "Portuguese", "Português"},
	"ro": {"rum", "ron", "Romanian", "Română"},
	"ru": {"rus", "Russian"},
	"sv": {"swe", "Swedish", "Svenska"},
	"th": {"tha", "Thai"},
	"tr": {"tur", "Turkish", "Türkçe"},
	"uk": {"ukr", "Ukrainian"},
	"zh": {"chi", "zho", "Chinese"},
}

// languageNames returns code with all its aliases; for a code without an
// entry, code and the English name Whisper reported.
func languageNames(code, name string) []string {
	if a, ok := languageAliases[code]; ok {
		return append([]string{code}, a...)
	}

	if name == "" {
		return []string{code}
	}

	return []string{code, name}
}

// trackLanguageTag returns how a detected language is recorded as the track's
// language: the ISO 639-2/B code most files are tagged with (e.g. "ger"), or
// the ISO 639-1 code for a language without an entry.
func trackLanguageTag(code string) string {
	if a, ok := languageAliases[code]; ok {
		return a[0]
	}

	return code
}

// untaggedLanguage reports whether an audio track tag says nothing about the
// language.
func untaggedLanguage(tag string) bool {
	return tag == "" || strings.EqualFold(tag, "und")
}

// DetectAudioLanguages identifies the audio tracks of file that have no
// language tag (or "und") by listening, through the Whisper service from
// whisper_url; with preferListening every track, the tag only where
// Whisper isn't sure (audio_language_source = whisper: tags are often
// wrong). languages is the file's track language list with each
// identified track tagged (see trackLanguageTag); names are all names of the
// identified languages (see languageAliases), for matching allowed_languages
// in whatever form it lists them. Both are nil when no track was identified:
// no untagged tracks, no whisper_url, or no confident result.
func DetectAudioLanguages(
	ctx context.Context,
	file string,
	preferListening bool,
) (languages, names []string, err error) {
	client := getLangDetector()
	if client == nil {
		return nil, nil, nil
	}

	duration, tags, err := probeAudioTags(ctx, file)
	if err != nil {
		return nil, nil, err
	}

	for track := range tags {
		if !untaggedLanguage(tags[track]) && !preferListening {
			languages = append(languages, tags[track])
			continue
		}

		code, name, err := detectTrackLanguage(ctx, client, file, track, duration)
		if err != nil {
			return nil, nil, err
		}

		if code == "" {
			if !untaggedLanguage(tags[track]) {
				languages = append(languages, tags[track])
			}

			continue
		}

		logger.Logtype("info", 1).
			Str(logger.StrFile, file).
			Int("track", track).
			Str("language", code).
			Str("tag", tags[track]).
			Msg("Detected audio language")

		languages = append(languages, trackLanguageTag(code))
		names = append(names, languageNames(code, name)...)
	}

	if len(names) == 0 {
		return nil, nil, nil
	}

	return languages, names, nil
}

// probeAudioTags returns the runtime in seconds and the language tag of each
// audio track, in stream order.
func probeAudioTags(ctx context.Context, file string) (float64, []string, error) {
	out, err := exec.CommandContext(ctx, getFFProbeFilename(), "-v", "error",
		"-select_streams", "a", "-show_entries", "stream_tags=language:format=duration",
		"-of", "json", file).Output()
	if err != nil {
		return 0, nil, fmt.Errorf("ffprobe audio tracks: %w", err)
	}

	var res ffProbeJSON

	if err := json.Unmarshal(out, &res); err != nil {
		return 0, nil, fmt.Errorf("ffprobe audio tracks: %w", err)
	}

	duration, _ := strconv.ParseFloat(res.Format.Duration, 64)

	tags := make([]string, len(res.Streams))
	for streamIndex := range res.Streams {
		tags[streamIndex] = res.Streams[streamIndex].language()
	}

	return duration, tags, nil
}

// detectTrackLanguage cuts clips from audio track track and returns the
// language at least langMinVotes confident clips agree on, or "" when there
// is none.
func detectTrackLanguage(
	ctx context.Context,
	client langDetector,
	file string,
	track int,
	duration float64,
) (code, name string, err error) {
	starts := clipStarts(duration)

	clips := make([]langClip, len(starts))
	for startIndex := range starts {
		clips[startIndex] = langClip{file: file, track: track, start: starts[startIndex]}
	}

	return voteLanguage(ctx, client, clips)
}

// langClip is where one clip is cut: an audio track of a file and the start
// offset in seconds.
type langClip struct {
	file  string
	track int
	start float64
}

// voteLanguage sends each clip to Whisper and returns the language at least
// langMinVotes confident clips agree on, or "" when there is none.
func voteLanguage(
	ctx context.Context,
	client langDetector,
	clips []langClip,
) (code, name string, err error) {
	votes := make(map[string]int, len(clips))
	names := make(map[string]string, len(clips))

	for clipIndex := range clips {
		c := clips[clipIndex]

		wav, err := extractClip(ctx, c.file, c.track, c.start)
		if err != nil {
			return "", "", err
		}

		det, err := client.DetectLanguage(ctx, wav)
		if err != nil {
			return "", "", fmt.Errorf("whisper: %w", err)
		}

		if det.Confidence < langMinConfidence {
			continue
		}

		votes[det.Code]++

		names[det.Code] = det.Name
	}

	// A short file gives one clip only; it cannot be outvoted then.
	code = pickLanguage(votes, min(langMinVotes, len(clips)))

	return code, names[code], nil
}

// DetectBookLanguages returns the spoken language of an audiobook held in
// files (in reading order). The language tags of a file from the middle of
// the book are used when it has any. Otherwise, with listen and a Whisper
// client (whisper_url), clips are identified by listening: for one file at
// langClipPositions of its runtime, for several files one clip from the
// middle of each of the files at langClipPositions of the book - chapter
// files are often too short for separate clips. languages and names are as
// for DetectAudioLanguages; both nil when the language stays unknown. With
// preferListening (audio_language_source = whisper) the book is listened to
// first and the tags only count when Whisper isn't sure.
func DetectBookLanguages(
	ctx context.Context,
	files []string,
	listen, preferListening bool,
) (languages, names []string, err error) {
	if len(files) == 0 {
		return nil, nil, nil
	}

	sample := bookSampleFiles(files)

	duration, tags, err := probeAudioTags(ctx, sample[len(sample)/2])
	if err != nil {
		return nil, nil, err
	}

	var tagged []string

	for tagIndex := range tags {
		tag := tags[tagIndex]
		if !untaggedLanguage(tag) {
			tagged = append(tagged, tag)
		}
	}

	client := getLangDetector()
	if !listen || client == nil || (tagged != nil && !preferListening) {
		return tagged, nil, nil
	}

	var clips []langClip

	if len(sample) == 1 {
		startList := clipStarts(duration)
		for startIndex := range startList {
			clips = append(clips, langClip{file: sample[0], start: startList[startIndex]})
		}
	} else {
		for sampleIndex := range sample {
			f := sample[sampleIndex]
			d := duration

			if f != sample[len(sample)/2] {
				if d, _, err = probeAudioTags(ctx, f); err != nil {
					return nil, nil, err
				}
			}

			clips = append(clips, langClip{file: f, start: max(d/2-langClipSeconds/2, 0)})
		}
	}

	code, name, err := voteLanguage(ctx, client, clips)
	if err != nil || code == "" {
		// Not sure (or not reachable): the tags, when the files have any.
		if tagged != nil {
			return tagged, nil, nil
		}

		return nil, nil, err
	}

	logger.Logtype("info", 1).
		Str(logger.StrFile, sample[0]).
		Str("language", code).
		Msg("Detected audiobook language")

	return []string{trackLanguageTag(code)}, languageNames(code, name), nil
}

// bookSampleFiles returns the distinct files at langClipPositions of files.
func bookSampleFiles(files []string) []string {
	out := make([]string, 0, len(langClipPositions))

	for pIndex := range langClipPositions {
		f := files[int(langClipPositions[pIndex]*float64(len(files)-1)+0.5)]
		if len(out) == 0 || out[len(out)-1] != f {
			out = append(out, f)
		}
	}

	return out
}

// pickLanguage returns the language with the most votes if it has at least
// need and no other language has as many.
func pickLanguage(votes map[string]int, need int) string {
	var best string

	most, tie := 0, false

	for code, n := range votes {
		switch {
		case n > most:
			best, most, tie = code, n, false
		case n == most:
			tie = true
		}
	}

	if most < max(need, 1) || tie {
		return ""
	}

	return best
}

// clipStarts returns the start offsets in seconds of the clips to cut from a
// file of duration seconds. Files too short for separate clips get one clip
// from the start.
func clipStarts(duration float64) []float64 {
	if duration < float64(len(langClipPositions)*langClipSeconds*2) {
		return []float64{0}
	}

	starts := make([]float64, len(langClipPositions))
	for langClipPositionIndex := range langClipPositions {
		starts[langClipPositionIndex] = duration * langClipPositions[langClipPositionIndex]
	}

	return starts
}

// extractClip returns langClipSeconds of audio track track starting at start
// seconds as 16 kHz mono WAV, the format Whisper works on.
func extractClip(ctx context.Context, file string, track int, start float64) ([]byte, error) {
	var stderr bytes.Buffer

	cmd := exec.CommandContext(
		ctx,
		ffmpegFilename(),
		"-nostdin",
		"-v",
		"error",
		"-ss",
		strconv.FormatFloat(start, 'f', 0, 64),
		"-t",
		strconv.Itoa(langClipSeconds),
		"-i",
		file,
		"-map",
		logger.JoinStrings("0:a:", strconv.Itoa(track)),
		"-ac",
		"1",
		"-ar",
		"16000",
		"-f",
		"wav",
		"pipe:1",
	)

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf(
			"ffmpeg clip at %.0fs of track %d: %w: %s",
			start,
			track,
			err,
			strings.TrimSpace(stderr.String()),
		)
	}

	return out, nil
}

// ffmpegFilename returns ffmpeg from the folder of the configured ffprobe,
// which is just "ffmpeg" (looked up in PATH) when ffprobe_path is empty.
func ffmpegFilename() string {
	executable := "ffmpeg"
	if runtime.GOOS == "windows" {
		executable = logger.JoinStrings(executable, ".exe")
	}

	return filepath.Join(filepath.Dir(getFFProbeFilename()), executable)
}
