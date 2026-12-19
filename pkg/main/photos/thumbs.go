package photos

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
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
	suffix := ".webp"
	if revision := PreviewRevision(p.Location); revision != "" {
		suffix = logger.JoinStrings("-", revision, suffix)
	}

	return filepath.Join(
		CacheDir(),
		fmt.Sprintf("%02x", p.ID%256),
		logger.JoinStrings(strconv.FormatUint(
			uint64(p.ID),
			10,
		), "-", size, "-", strconv.FormatInt(
			p.FileMtime,
			36,
		), suffix),
	)
}

// PreviewRevision invalidates older HEIF previews on disk and in browsers.
func PreviewRevision(path string) string {
	if isHEIFExt(path) {
		return "heif3"
	}

	return ""
}

var (
	thumbLocks    sync.Map                 // path -> *sync.Mutex
	thumbSem      = make(chan struct{}, 2) // ffmpeg runs at once
	thumbFailures sync.Map                 // path -> error, until the file changes or a restart
)

// ErrThumbFailedBefore wraps the error of a picture that couldn't be made
// earlier: it isn't tried (or logged) again until the file changes.
var ErrThumbFailedBefore = errors.New("picture could not be made before")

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

	if failed, ok := thumbFailures.Load(out); ok {
		return "", fmt.Errorf("%w: %w", ErrThumbFailedBefore, failed.(error))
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

	tmp := logger.JoinStrings(out, ".part.webp")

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

		if ctx.Err() == nil {
			thumbFailures.Store(out, err)
		}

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

	if !isHEIFExt(p.Location) {
		out, err := runImageFFmpeg(ctx, ffmpeg, p.Location, p.Orientation, chain, output)
		if err == nil || ctx.Err() != nil {
			return out, err
		}

		return damagedImage(ctx, ffmpeg, p, chain, output, err)
	}

	// FFmpeg can decode a grayscale auxiliary image instead of the color
	// picture. heif-dec outputs top-level pictures with their orientation applied.
	png, cleanup, heifErr := heifDecode(ctx, p.Location)
	if heifErr == nil {
		defer cleanup()

		var out []byte

		out, heifErr = runImageFFmpeg(ctx, ffmpeg, png, 0, chain, output)
		if heifErr == nil {
			return out, nil
		}
	}

	// FFmpeg may succeed by selecting the HDR gain map when it cannot read
	// the tone-mapped primary image. Never serve that layer as the picture.
	if heifHasToneMap(p.Location) {
		return nil, fmt.Errorf(
			"HEIF tone-mapped primary image requires a working libheif decoder: %w",
			heifErr,
		)
	}

	out, err := runImageFFmpeg(ctx, ffmpeg, p.Location, p.Orientation, chain, output)
	if err != nil {
		return nil, errors.Join(heifErr, err)
	}

	return out, nil
}

// damagedImage makes the picture of a file ffmpeg can't decode (broken
// JPEG data): with decode errors ignored, else from the EXIF preview.
func damagedImage(
	ctx context.Context,
	ffmpeg string,
	p *database.Picture,
	chain string,
	output []string,
	err error,
) ([]byte, error) {
	out, tolerantErr := runImageFFmpeg(
		ctx, ffmpeg, p.Location, p.Orientation, chain, output,
		"-err_detect", "ignore_err", "-max_error_rate", "1",
	)
	if tolerantErr == nil || ctx.Err() != nil {
		return out, tolerantErr
	}

	preview := ExifThumbnail(p.Location)
	if preview == nil {
		return nil, err
	}

	tmp, tmpErr := os.CreateTemp("", "gmd-exifthumb-*.jpg")
	if tmpErr != nil {
		return nil, err
	}

	defer os.Remove(tmp.Name())

	_, tmpErr = tmp.Write(preview)
	if closeErr := tmp.Close(); tmpErr == nil {
		tmpErr = closeErr
	}

	if tmpErr != nil {
		return nil, err
	}

	out, previewErr := runImageFFmpeg(ctx, ffmpeg, tmp.Name(), p.Orientation, chain, output)
	if previewErr != nil {
		return nil, err
	}

	return out, nil
}

// heifHasToneMap checks the file type box's brands for a tone-map item.
func heifHasToneMap(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	var header [8]byte

	if _, err := io.ReadFull(f, header[:]); err != nil || string(header[4:]) != "ftyp" {
		return false
	}

	size := uint64(binary.BigEndian.Uint32(header[:4]))
	headerSize := uint64(len(header))

	if size == 1 {
		if _, err := io.ReadFull(f, header[:]); err != nil {
			return false
		}

		size = binary.BigEndian.Uint64(header[:])

		headerSize += uint64(len(header))
	}

	if size < headerSize+8 || size > 64<<10 {
		return false
	}

	// Slot 0 is the major brand, slot 1 is the version, and the rest are
	// compatible brands.
	brands := make([]byte, size-headerSize)
	if _, err := io.ReadFull(f, brands); err != nil {
		return false
	}

	for iteration := 0; iteration+4 <= len(brands); iteration += 4 {
		if iteration != 4 && string(brands[iteration:iteration+4]) == "tmap" {
			return true
		}
	}

	return false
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
	inputOptions ...string,
) ([]byte, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}

	args = append(args, inputOptions...)
	// Videos play turned by their rotation, so their frame is too.
	if !isHEIFExt(input) && !IsVideo(input) {
		args = append(args, "-noautorotate")

		if f := orientFilter[orientation]; f != "" {
			chain = logger.JoinStrings(f, ",", chain)
		}
	}

	args = append(args, "-i", input, "-vf", chain, "-frames:v", "1")
	args = append(args, output...)

	var stdout, stderr strings.Builder

	cmd := exec.CommandContext(ctx, ffmpeg, args...)

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Run(); err != nil {
		// The first line names the problem; the rest are ffmpeg's follow-up errors.
		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")

		return nil, fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}

	return []byte(stdout.String()), nil
}

// heifDecode decodes a HEIF/AVIF picture with libheif's heif-dec (older
// versions: heif-convert) into a temporary PNG, turned upright.
func heifDecode(ctx context.Context, path string) (string, func(), error) {
	var bin string

	names := []string{"heif-dec", "heif-convert"}
	for nameIndex := range names {
		name := names[nameIndex]
		if b, err := exec.LookPath(name); err == nil {
			bin = b
			break
		}
	}

	if bin == "" {
		return "", nil, errors.New("heif-dec (libheif-examples) not installed")
	}

	dir, err := os.MkdirTemp("", "gmd-heif-*")
	if err != nil {
		return "", nil, err
	}

	cleanup := func() { _ = os.RemoveAll(dir) }
	png := filepath.Join(dir, "image.png")

	if out, err := exec.CommandContext(ctx, bin, path, png).CombinedOutput(); err != nil {
		cleanup()

		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}

		return "", nil, fmt.Errorf("heif-dec: %w: %s", err, msg)
	}

	if _, err := os.Stat(png); err != nil {
		// The CLI numbers the output files when a container has multiple images.
		png = filepath.Join(dir, "image-1.png")
		if _, err := os.Stat(png); err != nil {
			cleanup()

			return "", nil, fmt.Errorf("heif-dec output: %w", err)
		}
	}

	return png, cleanup, nil
}

// ViewDirect reports whether the viewer shows the original file (a format
// browsers show, not too big) instead of a made picture.
func ViewDirect(p *database.Picture) bool {
	return Extensions[strings.ToLower(filepath.Ext(p.Location))] && p.FileSize <= viewDirectMax
}

// ViewFile is the file the viewer shows: the picture itself when browsers
// show it and it isn't huge, else the big made one.
func ViewFile(ctx context.Context, p *database.Picture) (string, error) {
	if ViewDirect(p) {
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

	for allIndex := range all {
		if ctx.Err() != nil {
			return
		}

		if _, err := os.Stat(ThumbPath(&all[allIndex], SizeGrid)); err == nil {
			continue
		}

		if _, err := Thumb(ctx, &all[allIndex], SizeGrid); err != nil {
			failed++

			if failed <= 5 && !errors.Is(err, ErrThumbFailedBefore) {
				logger.Logtype("warn", 0).
					Err(err).
					Str("file", all[allIndex].Location).
					Msg("Photos: thumbnail failed")
				logger.Media(logger.MediaPhotos).
					Err(err).
					Str("file", all[allIndex].Location).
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
	for allIndex := range all {
		want[filepath.Base(ThumbPath(&all[allIndex], SizeGrid))] = true
		want[filepath.Base(ThumbPath(&all[allIndex], SizeView))] = true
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
