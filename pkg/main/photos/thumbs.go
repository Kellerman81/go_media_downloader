package photos

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// Pictures are shown from WebP files made with ffmpeg (WebP keeps the
// transparency of PNGs and GIFs): a small one for the grid, and for files
// browsers can't show (HEIC, TIFF, BMP) or that are very large a big one
// for the viewer. They live in a folder next to the cover cache, named by
// the picture and its file's modification time.

// Sizes of the made pictures (longest side).
const (
	SizeGrid = "t" // the grid
	SizeView = "v" // the viewer
)

var sizePixels = map[string]int{SizeGrid: 480, SizeView: 2560}

// viewDirectMax is the largest file the viewer gets as it is.
const viewDirectMax = 15 << 20

// CacheDir is where the made pictures are kept.
func CacheDir() string {
	dir := "./cache/covers"
	if g := config.GetSettingsGeneral(); g != nil && g.CoverCacheDir != "" {
		dir = g.CoverCacheDir
	}

	return filepath.Join(filepath.Dir(filepath.Clean(dir)), "photos")
}

// ThumbPath is where a made picture of size is kept.
func ThumbPath(p *database.Picture, size string) string {
	return filepath.Join(
		CacheDir(),
		fmt.Sprintf("%02x", p.ID%256),
		strconv.FormatUint(
			uint64(p.ID),
			10,
		)+"-"+size+"-"+strconv.FormatInt(
			p.FileMtime,
			36,
		)+".webp",
	)
}

var (
	thumbLocks sync.Map                 // path -> *sync.Mutex
	thumbSem   = make(chan struct{}, 2) // ffmpeg runs at once
)

// orientFilter turns the picture upright by its EXIF orientation.
var orientFilter = map[int]string{
	2: "hflip",
	3: "hflip,vflip",
	4: "vflip",
	5: "transpose=0",
	6: "transpose=1",
	7: "transpose=3",
	8: "transpose=2",
}

// isHEIF: HEIF/AVIF carry their turn in the container (irot), which ffmpeg
// applies itself; the EXIF orientation of other files is applied here, so
// the result doesn't depend on the ffmpeg version.
func isHEIFExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".heic", ".heif", ".avif":
		return true
	}

	return false
}

// Thumb returns the made picture of size, making it when it isn't there.
func Thumb(ctx context.Context, p *database.Picture, size string) (string, error) {
	px, ok := sizePixels[size]
	if !ok {
		return "", errors.New("unknown size")
	}

	out := ThumbPath(p, size)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	lock, _ := thumbLocks.LoadOrStore(out, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()

	defer func() {
		lock.(*sync.Mutex).Unlock()
		thumbLocks.Delete(out)
	}()

	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	select {
	case thumbSem <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}

	defer func() { <-thumbSem }()

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}

	tmp := out + ".part.webp"

	if _, err := renderImage(
		ctx,
		p,
		fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos", px, px),
		[]string{
			"-c:v",
			"libwebp",
			"-quality",
			map[string]string{SizeGrid: "75", SizeView: "85"}[size],
			"-pix_fmt",
			"yuva420p",
			tmp,
		},
	); err != nil {
		os.Remove(tmp)

		return "", err
	}

	return out, os.Rename(tmp, out)
}

// renderImage runs ffmpeg on the first frame of a picture turned upright,
// with the filter chain after that and the output arguments (a file, or
// "pipe:1" whose bytes are returned).
func renderImage(
	ctx context.Context,
	p *database.Picture,
	chain string,
	output []string,
) ([]byte, error) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return nil, err
	}

	out, err := runImageFFmpeg(ctx, ffmpeg, p.Location, p.Orientation, chain, output)
	if err == nil || !isHEIFExt(p.Location) {
		return out, err
	}

	// ffmpeg refuses some HEIF files (iPhone pictures whose thumbnail item
	// it can't place: "HEIF thumbnail doesn't reference a stream"). libheif's
	// heif-dec reads them; its picture is already turned upright.
	png, derr := heifDecode(ctx, p.Location)
	if derr != nil {
		return nil, fmt.Errorf("%w; %w", err, derr)
	}

	defer os.Remove(png)

	return runImageFFmpeg(ctx, ffmpeg, png, 0, chain, output)
}

// runImageFFmpeg runs ffmpeg on the first frame of input: the EXIF
// orientation applied here for files other than HEIF (which carry their
// turn in the container, applied by ffmpeg), then chain, then output.
func runImageFFmpeg(
	ctx context.Context,
	ffmpeg, input string,
	orientation int,
	chain string,
	output []string,
) ([]byte, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	if !isHEIFExt(input) {
		args = append(args, "-noautorotate")

		if f := orientFilter[orientation]; f != "" {
			chain = f + "," + chain
		}
	}

	args = append(args, "-i", input, "-vf", chain, "-frames:v", "1")
	args = append(args, output...)

	var stdout, stderr strings.Builder

	cmd := exec.CommandContext(ctx, ffmpeg, args...)

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return []byte(stdout.String()), nil
}

// heifDecode decodes a HEIF/AVIF picture with libheif's heif-dec (older
// versions: heif-convert) into a temporary PNG, turned upright; the caller
// removes it.
func heifDecode(ctx context.Context, path string) (string, error) {
	var bin string

	for _, name := range []string{"heif-dec", "heif-convert"} {
		if b, err := exec.LookPath(name); err == nil {
			bin = b
			break
		}
	}

	if bin == "" {
		return "", errors.New("heif-dec (libheif-examples) not installed")
	}

	f, err := os.CreateTemp("", "gmd-heif-*.png")
	if err != nil {
		return "", err
	}

	png := f.Name()
	f.Close()

	if out, err := exec.CommandContext(ctx, bin, path, png).CombinedOutput(); err != nil {
		os.Remove(png)

		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}

		return "", fmt.Errorf("heif-dec: %w: %s", err, msg)
	}

	return png, nil
}

// ViewFile is the file the viewer shows: the picture itself when browsers
// show it and it isn't huge, else the big made one.
func ViewFile(ctx context.Context, p *database.Picture) (string, error) {
	if Extensions[strings.ToLower(filepath.Ext(p.Location))] && p.FileSize <= viewDirectMax {
		return p.Location, nil
	}

	return Thumb(ctx, p, SizeView)
}

// MakeThumbs makes the grid pictures that are missing, newest first, so
// the Photos page shows them at once.
func MakeThumbs(ctx context.Context) {
	all := database.StructscanT[database.Picture](
		false,
		0,
		"select "+database.PictureColumns+" from pictures order by taken_at desc",
	)

	made, failed := 0, 0

	for i := range all {
		if ctx.Err() != nil {
			return
		}

		if _, err := os.Stat(ThumbPath(&all[i], SizeGrid)); err == nil {
			continue
		}

		if _, err := Thumb(ctx, &all[i], SizeGrid); err != nil {
			failed++

			if failed <= 5 {
				logger.Logtype("warn", 0).
					Err(err).
					Str("file", all[i].Location).
					Msg("Photos: thumbnail failed")
				logger.Media(logger.MediaPhotos).
					Err(err).
					Str("file", all[i].Location).
					Msg("thumbnail failed")
			}

			continue
		}

		made++
	}

	if made > 0 || failed > 0 {
		logger.Logtype("info", 0).Int("made", made).Int("failed", failed).Msg("Photos: thumbnails")
	}

	removeStaleThumbs(all)
}

// removeStaleThumbs deletes made pictures of files that changed or are gone.
func removeStaleThumbs(all []database.Picture) {
	want := make(map[string]bool, len(all)*2)
	for i := range all {
		want[filepath.Base(ThumbPath(&all[i], SizeGrid))] = true
		want[filepath.Base(ThumbPath(&all[i], SizeView))] = true
	}

	_ = filepath.WalkDir(CacheDir(), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".webp") &&
			!strings.HasSuffix(path, ".part.webp") &&
			!want[d.Name()] {
			os.Remove(path)
		}

		return nil
	})
}
