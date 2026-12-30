// Package convert converts imported files to a chosen format: videos and
// audio files when the organizer takes a folder of a data_import path, new
// pictures and videos of a picture group's upload folder before the photo
// scan reads them. The templates (convert_video, convert_audio,
// convert_image) are built in, and [[conversion]] entries of the config
// add templates or replace built-in ones; convert_from limits which formats are converted, and a
// file that already has the template's format (and size) is left alone.
package convert

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// Kinds of files.
const (
	KindVideo = "video"
	KindAudio = "audio"
	KindImage = "image"
)

// Template is a target format.
type Template struct {
	Name string
	Kind string
	// Ext is the output's extension (videos: the container's, set by the
	// caller).
	Ext string
	// Codec is the target as ffprobe names it; Exts the extensions of
	// files already in the format (images).
	Codec string
	Exts  []string
	// MaxHeight (videos) and MaxSide (pictures): larger ones are scaled
	// down, smaller ones never up.
	MaxHeight int
	MaxSide   int
	// Args are ffmpeg's encoder arguments.
	Args []string
	// source is "config" for [[conversion]] entries.
	source string
}

var (
	x264 = []string{"-c:v", "libx264", "-preset", "medium", "-crf", "20", "-pix_fmt", "yuv420p"}
	x265 = []string{"-c:v", "libx265", "-preset", "medium", "-crf", "22", "-tag:v", "hvc1"}
	av1  = []string{"-c:v", "libsvtav1", "-preset", "8", "-crf", "30"}
)

// Builtin are the built-in target formats.
var Builtin = []Template{
	{Name: "h264", Kind: KindVideo, Codec: "h264", Args: x264},
	{Name: "h264_1080p", Kind: KindVideo, Codec: "h264", MaxHeight: 1080, Args: x264},
	{Name: "h264_720p", Kind: KindVideo, Codec: "h264", MaxHeight: 720, Args: x264},
	{Name: "h265", Kind: KindVideo, Codec: "hevc", Args: x265},
	{Name: "h265_2160p", Kind: KindVideo, Codec: "hevc", MaxHeight: 2160, Args: x265},
	{Name: "h265_1080p", Kind: KindVideo, Codec: "hevc", MaxHeight: 1080, Args: x265},
	{Name: "h265_720p", Kind: KindVideo, Codec: "hevc", MaxHeight: 720, Args: x265},
	{Name: "av1", Kind: KindVideo, Codec: "av1", Args: av1},
	{Name: "av1_1080p", Kind: KindVideo, Codec: "av1", MaxHeight: 1080, Args: av1},

	{
		Name:  "flac",
		Kind:  KindAudio,
		Ext:   ".flac",
		Codec: "flac",
		Args:  []string{"-c:a", "flac", "-compression_level", "8"},
	},
	{
		Name:  "mp3_320",
		Kind:  KindAudio,
		Ext:   ".mp3",
		Codec: "mp3",
		Args:  []string{"-c:a", "libmp3lame", "-b:a", "320k"},
	},
	{
		Name:  "mp3_v0",
		Kind:  KindAudio,
		Ext:   ".mp3",
		Codec: "mp3",
		Args:  []string{"-c:a", "libmp3lame", "-q:a", "0"},
	},
	{
		Name:  "aac_256",
		Kind:  KindAudio,
		Ext:   ".m4a",
		Codec: "aac",
		Args:  []string{"-c:a", "aac", "-b:a", "256k"},
	},
	{
		Name:  "opus_128",
		Kind:  KindAudio,
		Ext:   ".opus",
		Codec: "opus",
		Args:  []string{"-c:a", "libopus", "-b:a", "128k"},
	},
	{
		Name:  "ac3_640",
		Kind:  KindAudio,
		Ext:   ".ac3",
		Codec: "ac3",
		Args:  []string{"-c:a", "ac3", "-b:a", "640k"},
	},

	{
		Name:  "jpg",
		Kind:  KindImage,
		Ext:   ".jpg",
		Codec: "mjpeg",
		Exts:  []string{".jpg", ".jpeg"},
		Args:  []string{"-c:v", "mjpeg", "-q:v", "2"},
	},
	{
		Name:    "jpg_3840",
		Kind:    KindImage,
		Ext:     ".jpg",
		Codec:   "mjpeg",
		Exts:    []string{".jpg", ".jpeg"},
		MaxSide: 3840,
		Args:    []string{"-c:v", "mjpeg", "-q:v", "2"},
	},
	{
		Name:    "jpg_1920",
		Kind:    KindImage,
		Ext:     ".jpg",
		Codec:   "mjpeg",
		Exts:    []string{".jpg", ".jpeg"},
		MaxSide: 1920,
		Args:    []string{"-c:v", "mjpeg", "-q:v", "2"},
	},
	{
		Name:  "png",
		Kind:  KindImage,
		Ext:   ".png",
		Codec: "png",
		Exts:  []string{".png"},
		Args:  []string{"-c:v", "png"},
	},
}

// Templates are the built-in templates with the config's [[conversion]]
// entries: an entry with a built-in's name and kind replaces it, others
// are added.
func Templates() []Template {
	out := slices.Clone(Builtin)

	items := config.GetSettingsConversionAll()
	for itemIndex := range items {
		c := items[itemIndex]
		t := FromConfig(&c)

		if t.Name == "" || (t.Kind != KindVideo && t.Kind != KindAudio && t.Kind != KindImage) ||
			len(t.Args) == 0 {
			continue
		}

		if i := slices.IndexFunc(
			out,
			func(b Template) bool { return b.Name == t.Name && b.Kind == t.Kind },
		); i >= 0 {
			if IsCustom(&out[i]) {
				continue // the first entry of a name counts
			}

			out[i] = t
		} else {
			out = append(out, t)
		}
	}

	return out
}

// custom marks templates that come from the config.
const custom = "config"

// IsCustom reports whether a template comes from the config.
func IsCustom(t *Template) bool { return t.source == custom }

// FromConfig is the template of a [[conversion]] entry.
func FromConfig(c *config.ConversionTemplateConfig) Template {
	t := Template{
		Name:      strings.TrimSpace(c.Name),
		Kind:      strings.ToLower(strings.TrimSpace(c.Kind)),
		Ext:       strings.ToLower(strings.TrimSpace(c.Extension)),
		Codec:     strings.TrimSpace(c.Codec),
		MaxHeight: max(c.MaxHeight, 0),
		MaxSide:   max(c.MaxSide, 0),
		Args:      strings.Fields(c.Args),
		source:    custom,
	}

	items := c.Extensions
	for itemIndex := range items {
		e := items[itemIndex]
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			if !strings.HasPrefix(e, ".") {
				e = logger.JoinStrings(".", e)
			}

			t.Exts = append(t.Exts, e)
		}
	}

	return t
}

// ToConfig is a template as a [[conversion]] entry (to change a built-in
// one).
func ToConfig(t *Template) config.ConversionTemplateConfig {
	return config.ConversionTemplateConfig{
		Name:       t.Name,
		Kind:       t.Kind,
		Extension:  t.Ext,
		Codec:      t.Codec,
		Extensions: slices.Clone(t.Exts),
		MaxHeight:  t.MaxHeight,
		MaxSide:    t.MaxSide,
		Args:       logger.JoinStringsSep(t.Args, " "),
	}
}

// Names are the templates of a kind.
func Names(kind string) []string {
	var out []string

	items := Templates()
	for itemIndex := range items {
		t := items[itemIndex]
		if t.Kind == kind {
			out = append(out, t.Name)
		}
	}

	return out
}

// Get is the template of the name and kind; nil for "" or an unknown one.
func Get(name, kind string) *Template {
	all := Templates()
	for allIndex := range all {
		if all[allIndex].Name == name && all[allIndex].Kind == kind {
			return &all[allIndex]
		}
	}

	return nil
}

var (
	videoExts = []string{
		".mkv",
		".mp4",
		".m4v",
		".avi",
		".mov",
		".wmv",
		".mpg",
		".mpeg",
		".ts",
		".m2ts",
		".webm",
		".flv",
		".vob",
		".3gp",
		".divx",
		".ogm",
	}
	audioExts = []string{
		".mp3",
		".flac",
		".m4a",
		".m4b",
		".aac",
		".ogg",
		".oga",
		".opus",
		".wav",
		".wma",
		".ape",
		".aif",
		".aiff",
		".wv",
		".ac3",
		".dts",
		".mka",
	}
	imageExts = []string{
		".jpg",
		".jpeg",
		".png",
		".heic",
		".heif",
		".avif",
		".webp",
		".tif",
		".tiff",
		".bmp",
	}
)

// KindOf is the kind of a file by its extension; "" for other files.
func KindOf(path string) string {
	ext := strings.ToLower(filepath.Ext(path))

	switch {
	case slices.Contains(videoExts, ext):
		return KindVideo
	case slices.Contains(audioExts, ext):
		return KindAudio
	case slices.Contains(imageExts, ext):
		return KindImage
	}

	return ""
}

// Rules are a data_import's conversion settings.
type Rules struct {
	Video, Audio, Image *Template
	// From: only files of these formats (codecs or extensions); empty:
	// every file not in the template's format.
	From []string
	// Originals: the folder the originals are moved to; "": removed.
	Originals string
}

// RulesOf are the conversion settings of a data_import entry.
func RulesOf(d *config.MediaDataImportConfig) Rules {
	if d == nil {
		return Rules{}
	}

	return Rules{
		Video:     Get(d.ConvertVideo, KindVideo),
		Audio:     Get(d.ConvertAudio, KindAudio),
		Image:     Get(d.ConvertImage, KindImage),
		From:      d.ConvertFrom,
		Originals: d.ConvertOriginals,
	}
}

// Any reports whether a template is set.
func (r Rules) Any() bool { return r.Video != nil || r.Audio != nil || r.Image != nil }

// Info is what a file is: its main stream's codec and size.
type Info struct {
	Codec         string
	Width, Height int
}

// Needed is the template the file is converted with; nil when none is set
// for its kind, it isn't one of convert_from or already in the format.
func (r Rules) Needed(path string, info Info) *Template {
	var t *Template

	switch KindOf(path) {
	case KindVideo:
		t = r.Video
	case KindAudio:
		t = r.Audio
	case KindImage:
		t = r.Image
	}

	if t == nil {
		return nil
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")

	if len(r.From) > 0 && !slices.ContainsFunc(r.From, func(f string) bool {
		f = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(f)), ".")
		return f != "" && (f == ext || f == strings.ToLower(info.Codec))
	}) {
		return nil
	}

	same := strings.EqualFold(info.Codec, t.Codec)
	if t.Kind == KindImage {
		same = slices.Contains(t.Exts, logger.JoinStrings(".", ext))
	}

	fits := (t.MaxHeight == 0 || info.Height <= t.MaxHeight) &&
		(t.MaxSide == 0 || max(info.Width, info.Height) <= t.MaxSide)

	if same && fits {
		return nil
	}

	return t
}

type probeVStreamsDisposition struct {
	AttachedPic int `json:"attached_pic"`
}

type probeVStreams struct {
	Type        string                   `json:"codec_type"`
	Codec       string                   `json:"codec_name"`
	Width       int                      `json:"width"`
	Height      int                      `json:"height"`
	Disposition probeVStreamsDisposition `json:"disposition"`
}

// Probe reads the codec and size of a file's main stream (the first video
// stream that isn't a cover; audio files: the first audio stream).
func Probe(ctx context.Context, path string) (Info, error) {
	out, err := exec.CommandContext(
		ctx,
		config.FfprobeExecutable(),
		"-loglevel",
		"error",
		"-print_format",
		"json",
		"-show_entries",
		"stream=codec_type,codec_name,width,height:stream_disposition=attached_pic",
		path,
	).Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe: %w", err)
	}

	var v struct {
		Streams []probeVStreams `json:"streams"`
	}

	if err := json.Unmarshal(out, &v); err != nil {
		return Info{}, err
	}

	want := "video"
	if KindOf(path) == KindAudio {
		want = "audio"
	}

	items := v.Streams
	for itemIndex := range items {
		s := items[itemIndex]
		if s.Type == want && s.Disposition.AttachedPic == 0 {
			return Info{Codec: s.Codec, Width: s.Width, Height: s.Height}, nil
		}
	}

	return Info{}, fmt.Errorf("no %s stream", want)
}

// failures are the files a conversion failed for (path, size, time): not
// tried again until the file changes or the program restarts.
var failures sync.Map

func failureKey(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return path
	}

	return logger.JoinStrings(path, "|", strconv.FormatInt(
		fi.Size(),
		10,
	), "|", strconv.FormatInt(
		fi.ModTime().UnixNano(),
		10,
	))
}

// FailedBefore reports whether converting the file failed before.
func FailedBefore(path string) bool {
	_, ok := failures.Load(failureKey(path))

	return ok
}

// MarkFailed keeps a failed conversion in mind.
func MarkFailed(path string) { failures.Store(failureKey(path), true) }

// sem lets one conversion run at a time: they use every core.
var sem = make(chan struct{}, 1)

// Target is the output of a file: its name with ext beside it, "name
// (2).ext" when another file has the name already. A file of the same
// name and extension as the original is replaced (the original goes).
func Target(path, ext string) string {
	base := strings.TrimSuffix(path, filepath.Ext(path))

	if out := logger.JoinStrings(base, ext); strings.EqualFold(out, path) {
		return out
	}

	return FreeName(base, ext)
}

// FreeName is base+ext, or "base (2)ext" and so on when a file has the
// name already.
func FreeName(base, ext string) string {
	out := logger.JoinStrings(base, ext)

	for n := 2; ; n++ {
		if _, err := os.Stat(out); errors.Is(err, os.ErrNotExist) {
			return out
		}

		out = logger.JoinStrings(base, " (", strconv.Itoa(n), ")", ext)
	}
}

// Temp is the file a conversion writes into before it's done; ffmpeg picks
// the format by its extension.
func Temp(path, ext string) string {
	return logger.JoinStrings(strings.TrimSuffix(path, filepath.Ext(path)), ".converting", ext)
}

// Finish puts a done conversion in place: the original is moved to
// originals (or removed), the temporary file takes the target's name.
// When a file of the target name is there already with the same content
// (the same file converted before), the new one is dropped. keep leaves
// the original where it is; the new file then never takes its name.
func Finish(original, tmp, ext, originals string, keep bool) (string, error) {
	base := logger.JoinStrings(strings.TrimSuffix(original, filepath.Ext(original)), ext)
	if !strings.EqualFold(base, original) && sameContent(base, tmp) {
		os.Remove(tmp)

		if keep {
			return base, nil
		}

		return base, dropOriginal(original, originals)
	}

	if keep {
		target := FreeName(strings.TrimSuffix(original, filepath.Ext(original)), ext)
		if err := os.Rename(tmp, target); err != nil {
			os.Remove(tmp)

			return "", err
		}

		return target, nil
	}

	if err := dropOriginal(original, originals); err != nil {
		os.Remove(tmp)

		return "", err
	}

	target := Target(original, ext)
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}

	return target, nil
}

func dropOriginal(original, originals string) error {
	if originals == "" {
		return os.Remove(original)
	}

	if err := os.MkdirAll(originals, 0o755); err != nil {
		return err
	}

	dst := Target(filepath.Join(originals, filepath.Base(original)), filepath.Ext(original))
	if err := os.Rename(original, dst); err == nil {
		return nil
	}

	// Another drive: copy, then remove.
	if err := copyFile(original, dst); err != nil {
		os.Remove(dst)

		return err
	}

	return os.Remove(original)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()

		return err
	}

	return out.Close()
}

func fileHash(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil
	}

	return h.Sum(nil)
}

func sameContent(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)

	if errA != nil || errB != nil || fa.Size() != fb.Size() {
		return false
	}

	ha := fileHash(a)

	return ha != nil && string(ha) == string(fileHash(b))
}

// Options of a video or audio conversion.
type Options struct {
	// MP4: videos as MP4 with AAC sound (the picture groups, for
	// browsers); else Matroska with every audio and subtitle stream kept.
	MP4 bool
	// Originals: where the original goes ("": removed).
	Originals string
	// Keep leaves the original in place.
	Keep bool
}

// File converts a video or audio file with the template and returns the
// new file.
func File(ctx context.Context, path string, t *Template, opt Options) (string, error) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return "", err
	}

	ext := t.Ext
	if t.Kind == KindVideo {
		ext = ".mkv"
		if opt.MP4 {
			ext = ".mp4"
		}
	}

	tmp := Temp(path, ext)

	attempts := argSets(t, opt)

	// Listed on the Conversions page (Turn): its length for the progress.
	listed := ctx.Value(jobKey{}) != nil
	if listed {
		setProgress(ctx, probeDuration(ctx, path), 0)
	}

	var runErr error

	for extraIndex := range attempts {
		args := append(
			[]string{"-hide_banner", "-loglevel", "error", "-y", "-i", path},
			attempts[extraIndex]...)

		args = append(args, t.Args...)
		if listed {
			args = append(args, "-progress", "pipe:1", "-nostats")
		}

		args = append(args, tmp)

		var stderr strings.Builder

		cmd := exec.CommandContext(ctx, ffmpeg, args...)

		cmd.Stderr = &stderr

		runErr = runWithProgress(ctx, cmd, listed)
		if runErr == nil {
			break
		}

		os.Remove(tmp)

		if ctx.Err() != nil {
			return "", Cause(ctx)
		}

		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")

		runErr = fmt.Errorf("ffmpeg: %w: %s", runErr, msg)
	}

	if runErr != nil {
		return "", runErr
	}

	if fi, err := os.Stat(tmp); err != nil || fi.Size() == 0 {
		os.Remove(tmp)

		return "", errors.New("ffmpeg wrote nothing")
	}

	out, err := Finish(path, tmp, ext, opt.Originals, opt.Keep)
	if err != nil {
		return "", err
	}

	logger.Logtype("info", 1).
		Str(logger.StrFile, path).
		Str("target", out).
		Str("template", t.Name).
		Msg("converted")

	return out, nil
}

// runWithProgress runs ffmpeg; with progress it reads ffmpeg's -progress
// lines (out_time_us) into the job's position.
func runWithProgress(ctx context.Context, cmd *exec.Cmd, progress bool) error {
	if !progress {
		return cmd.Run()
	}

	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	sc := bufio.NewScanner(out)
	for sc.Scan() {
		v, ok := strings.CutPrefix(sc.Text(), "out_time_us=")
		if !ok {
			continue
		}

		if us, err := strconv.ParseInt(v, 10, 64); err == nil && us >= 0 {
			setProgress(ctx, 0, time.Duration(us)*time.Microsecond)
		}
	}

	return cmd.Wait()
}

// probeDuration is a file's length (0 when ffprobe can't tell).
func probeDuration(ctx context.Context, path string) time.Duration {
	out, err := exec.CommandContext(
		ctx,
		config.FfprobeExecutable(),
		"-loglevel", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err != nil {
		return 0
	}

	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || sec <= 0 {
		return 0
	}

	return time.Duration(sec * float64(time.Second))
}

// argSets are the stream choices to try one after the other: with
// subtitles (videos) or cover (audio), then without, for formats that
// can't hold them.
func argSets(t *Template, opt Options) [][]string {
	var scale []string

	if t.MaxHeight > 0 {
		scale = []string{
			"-vf",
			logger.JoinStrings("scale=-2:'min(", strconv.Itoa(t.MaxHeight), ",ih)'"),
		}
	}

	switch {
	case t.Kind == KindVideo && opt.MP4:
		return [][]string{
			slices.Concat(
				[]string{
					"-map",
					"0:v:0",
					"-map",
					"0:a:0?",
					"-c:a",
					"aac",
					"-b:a",
					"160k",
					"-movflags",
					"+faststart",
					"-map_metadata",
					"0",
				},
				scale,
			),
		}

	case t.Kind == KindVideo:
		base := []string{"-map", "0:v:0", "-map", "0:a?", "-c:a", "copy", "-map_metadata", "0"}

		return [][]string{
			slices.Concat(base, []string{"-map", "0:s?", "-c:s", "copy"}, scale),
			slices.Concat(base, []string{"-sn"}, scale),
		}
	}

	base := []string{"-map", "0:a:0", "-map_metadata", "0"}
	if t.Ext == ".flac" || t.Ext == ".mp3" || t.Ext == ".m4a" {
		return [][]string{
			slices.Concat(
				base,
				[]string{"-map", "0:v?", "-c:v", "copy", "-disposition:v", "attached_pic"},
			),
			slices.Concat(base, []string{"-vn"}),
		}
	}

	return [][]string{slices.Concat(base, []string{"-vn"})}
}

// Folder converts the video and audio files of a folder (and its
// subfolders) that the rules ask for, before the organizer takes them.
// Files below minSize and in folders whose name has a skip word are left
// alone. Failed files are logged and left as they are.
func Folder(ctx context.Context, folder string, r Rules, minSize int64, skip func(string) bool) {
	if r.Video == nil && r.Audio == nil {
		return
	}

	var files []string

	_ = filepath.WalkDir(folder, func(path string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil //nolint:nilerr // an unreadable entry is skipped
		}

		if d.IsDir() {
			if path != folder && skip != nil && skip(d.Name()) {
				return filepath.SkipDir
			}

			return nil
		}

		k := KindOf(path)
		if k != KindVideo && k != KindAudio || strings.Contains(d.Name(), ".converting.") {
			return nil
		}

		if info, err := d.Info(); err != nil || info.Size() < minSize {
			return nil //nolint:nilerr // too small or gone
		}

		files = append(files, path)

		return nil
	})

	paths := files
	for pathIndex := range paths {
		path := paths[pathIndex]

		if ctx.Err() != nil {
			return
		}

		if FailedBefore(path) {
			continue
		}

		info, err := Probe(ctx, path)
		if err != nil {
			continue
		}

		t := r.Needed(path, info)
		if t == nil {
			continue
		}

		cctx, done, err := Turn(ctx, path, t, SourceImport)
		if errors.Is(err, ErrCanceled) {
			continue
		}

		if err != nil {
			return
		}

		_, err = File(cctx, path, t, Options{Originals: r.Originals})

		done()

		// Cancelled on the Conversions page: the file goes on unconverted.
		if err != nil && !errors.Is(err, ErrCanceled) && ctx.Err() == nil {
			MarkFailed(path)
			logger.Logtype("error", 0).
				Err(err).
				Str(logger.StrFile, path).
				Str("template", t.Name).
				Msg("conversion failed")
		}
	}
}
