package photos

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// VideoExtensions are the video files of picture folders: listed with the
// pictures, their grid and viewer pictures are a frame, the viewer plays
// them through the player.
var VideoExtensions = map[string]bool{
	".mp4": true, ".m4v": true, ".mov": true, ".3gp": true, ".webm": true,
	".mkv": true, ".avi": true, ".mts": true, ".m2ts": true, ".mpg": true,
}

// IsVideo reports whether a picture folder's file is a video.
func IsVideo(path string) bool { return VideoExtensions[strings.ToLower(filepath.Ext(path))] }

// liveStillExts and liveClipExts pair a live photo: the still (an iPhone's
// HEIC or JPEG) and its short clip of the same name.
var (
	liveStillExts = []string{".heic", ".HEIC", ".heif", ".HEIF", ".jpg", ".JPG", ".jpeg", ".JPEG"}
	liveClipExts  = []string{".mov", ".MOV", ".mp4", ".MP4"}
)

func sameNameFile(path string, exts []string) string {
	base := strings.TrimSuffix(path, filepath.Ext(path))
	names := dirFiles(filepath.Dir(path))
	name := filepath.Base(base)

	for extIndex := range exts {
		ext := exts[extIndex]
		if names[logger.JoinStrings(name, ext)] {
			return logger.JoinStrings(base, ext)
		}
	}

	return ""
}

// dirListTTL is how long dirFiles keeps a folder's listing: long enough
// for one page (the diary shows thousands of pictures from a few folders),
// short enough that a new clip shows up on the next page.
const dirListTTL = 10 * time.Second

type dirList struct {
	files map[string]bool
	read  time.Time
}

var (
	dirListMu sync.Mutex
	dirLists  = map[string]dirList{}
)

// dirFiles are the names of the files (not folders) in dir, read once per
// dirListTTL: a page checking every picture for a live clip asked the disk
// up to four times per picture before (.mov, .MOV, .mp4, .MP4), slow on a
// network or Unraid share.
func dirFiles(dir string) map[string]bool {
	now := time.Now()

	dirListMu.Lock()
	l, ok := dirLists[dir]
	dirListMu.Unlock()

	if ok && now.Sub(l.read) < dirListTTL {
		return l.files
	}

	files := map[string]bool{}

	entries, _ := os.ReadDir(dir)
	for entryIndex := range entries {
		e := entries[entryIndex]
		if !e.IsDir() {
			files[e.Name()] = true
		}
	}

	dirListMu.Lock()
	defer dirListMu.Unlock()

	for d, old := range dirLists {
		if now.Sub(old.read) >= dirListTTL {
			delete(dirLists, d)
		}
	}

	dirLists[dir] = dirList{files: files, read: now}

	return files
}

// LiveClip is the clip of a live photo still ("" none).
func LiveClip(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".heic" && ext != ".heif" && ext != ".jpg" && ext != ".jpeg" {
		return ""
	}

	return sameNameFile(path, liveClipExts)
}

// isLiveClip reports whether a video is the clip of a live photo, listed
// with its still instead of on its own.
func isLiveClip(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))

	return (ext == ".mov" || ext == ".mp4") && sameNameFile(path, liveStillExts) != ""
}

// iso6709 is a QuickTime location: +52.5200+013.4050+034.000/.
var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// videoMeta reads what the pictures table keeps of a video with ffprobe:
// picture size (turned like it plays), when (QuickTime's local creation
// date, else the UTC creation time, the name, the file time), camera and
// place.
func videoMeta(ctx context.Context, path string) (Meta, error) {
	var m Meta

	out, err := exec.CommandContext(ctx, config.FfprobeExecutable(), "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", "-select_streams", "v:0", path).
		Output()
	if err != nil {
		return m, fmt.Errorf("ffprobe: %w", err)
	}

	var probe struct {
		Streams []struct {
			Width    int               `json:"width"`
			Height   int               `json:"height"`
			Tags     map[string]string `json:"tags"`
			SideData []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
	}

	if err := json.Unmarshal(out, &probe); err != nil {
		return m, err
	}

	if len(probe.Streams) == 0 {
		return m, errors.New("no video stream")
	}

	s := probe.Streams[0]

	m.Width, m.Height, m.Orientation = s.Width, s.Height, 1

	rotation, _ := strconv.Atoi(s.Tags["rotate"])
	sds := s.SideData
	for sdIndex := range sds {
		sd := sds[sdIndex]
		if sd.Rotation != 0 {
			rotation = int(sd.Rotation)
		}
	}

	if rotation%180 != 0 {
		m.Width, m.Height = m.Height, m.Width
	}

	ft := probe.Format.Tags
	tag := func(names ...string) string {
		for nameIndex := range names {
			n := names[nameIndex]
			if v := strings.TrimSpace(ft[n]); v != "" {
				return v
			}
		}

		return ""
	}

	if v := tag("com.apple.quicktime.creationdate"); v != "" {
		if t, err := time.Parse("2006-01-02T15:04:05-0700", v); err == nil {
			m.Taken, m.TakenSource = wallClock(t), "exif"
		}
	}

	if m.Taken.IsZero() {
		if v := tag("creation_time"); v != "" {
			if t, err := time.Parse(time.RFC3339Nano, v); err == nil && t.Year() > 1970 {
				m.Taken, m.TakenSource = wallClock(t.Local()), "exif"
			}
		}
	}

	if m.Taken.IsZero() {
		if t, ok := DateFromName(filepath.Base(path)); ok {
			m.Taken, m.TakenSource = t, "name"
		}
	}

	if m.Taken.IsZero() {
		if st, err := os.Stat(path); err == nil {
			m.Taken, m.TakenSource = wallClock(st.ModTime()), "file"
		}
	}

	m.Camera = cameraName(
		tag("com.apple.quicktime.make", "make"),
		tag("com.apple.quicktime.model", "model"),
	)

	if sm := iso6709.FindStringSubmatch(
		tag("com.apple.quicktime.location.ISO6709", "location"),
	); sm != nil {
		lat, err1 := strconv.ParseFloat(sm[1], 64)
		lon, err2 := strconv.ParseFloat(sm[2], 64)

		if err1 == nil && err2 == nil && (lat != 0 || lon != 0) {
			m.Lat, m.Lon, m.HasGPS = lat, lon, true
		}
	}

	return m, nil
}

// wallClock keeps a time's clock reading, stored without a zone like the
// pictures' EXIF times.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

var liveLocks sync.Map // output path -> *sync.Mutex

// liveClipPaths are the clip of a live photo and its converted copy in the
// cache (named by the clip and its time, so a changed clip converts again).
func liveClipPaths(stillPath string) (clip, out string, err error) {
	clip = LiveClip(stillPath)
	if clip == "" {
		return "", "", errors.New("no live photo clip")
	}

	st, err := os.Stat(clip)
	if err != nil {
		return "", "", err
	}

	return clip, filepath.Join(CacheDir(), "live",
		fmt.Sprintf("%x-%d.mp4", sha1.Sum([]byte(clip)), st.ModTime().Unix())), nil
}

// LiveClipCached reports whether the clip of a live photo needs no
// converting: it is in the cache already, or there is no clip.
func LiveClipCached(stillPath string) bool {
	_, out, err := liveClipPaths(stillPath)
	if err != nil {
		return true
	}

	_, err = os.Stat(out)

	return err == nil
}

// LiveClipFile is a live photo's clip as an H.264 MP4 every browser plays
// (iPhones record HEVC), converted once into the cache.
func LiveClipFile(ctx context.Context, stillPath string) (string, error) {
	clip, out, err := liveClipPaths(stillPath)
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	lock, _ := liveLocks.LoadOrStore(out, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}

	tmp := logger.JoinStrings(out, ".part.mp4")

	var stderr strings.Builder

	cmd := exec.CommandContext(
		ctx,
		ffmpeg,
		"-hide_banner",
		"-loglevel",
		"error",
		"-y",
		"-i",
		clip,
		"-map",
		"0:v:0",
		"-map",
		"0:a:0?",
		"-vf",
		"scale='min(1280,iw)':-2",
		"-c:v",
		"libx264",
		"-preset",
		"veryfast",
		"-crf",
		"23",
		"-pix_fmt",
		"yuv420p",
		"-c:a",
		"aac",
		"-b:a",
		"128k",
		"-movflags",
		"+faststart",
		tmp,
	)

	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		os.Remove(tmp)

		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")

		return "", fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}

	return out, os.Rename(tmp, out)
}
