package games

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Unpacked games: Unpack turns a game's zip into a folder of the same name
// beside it and deletes the zip. The marker file makes the folder one game:
// the scan lists its main file (mainFile), and the emulator and downloads
// get the whole folder as a zip.

const unpackedMarker = ".gmd-unpacked"

// leadExts are files that name the others of their folder (disc images,
// playlists): they lead it, best first.
var leadExts = []string{".m3u", ".cue", ".gdi", ".ccd", ".chd", ".pbp", ".iso", ".cso"}

// UnpackResult is the last unpack: the game and the error ("" done).
type UnpackResult struct {
	Title string `json:"title"`
	Error string `json:"error"`
}

var lastUnpack atomic.Pointer[UnpackResult]

// LastUnpack is the last finished unpack (nil none).
func LastUnpack() *UnpackResult { return lastUnpack.Load() }

// GameDir is the unpacked game folder a file belongs to ("" none).
func GameDir(location string) string {
	for d, iteration := filepath.Dir(location), 0; iteration < 4; d, iteration = filepath.Dir(d), iteration+1 {
		if fileExists(filepath.Join(d, unpackedMarker)) {
			return d
		}
	}

	return ""
}

// unpackedTop is the top folder of the zip an unpacked folder came from
// (its marker's top= line; "" not known).
func unpackedTop(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, unpackedMarker))
	if err != nil {
		return ""
	}

	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "top="); ok {
			return v
		}
	}

	return ""
}

// ROMName is the file name the emulator gets for a game played as sys
// (PlayWith): an unpacked game whose folder goes whole (DOS, disc images)
// is a zip.
func ROMName(g *database.Game, sys System) string {
	if dir := GameDir(g.Location); dir != "" && folderWhole(g, sys) {
		return logger.JoinStrings(filepath.Base(dir), ".zip")
	}

	return filepath.Base(g.Location)
}

// folderWhole: the game's main file needs the rest of its folder.
func folderWhole(g *database.Game, sys System) bool {
	return sys.ID == "dos" ||
		slices.Contains(leadExts, strings.ToLower(filepath.Ext(g.Location)))
}

// ServesFolder reports whether the emulator gets the game's folder as a zip
// (played as sys).
func ServesFolder(g *database.Game, sys System) bool {
	return GameDir(g.Location) != "" && folderWhole(g, sys)
}

// UnpackAndScan unpacks a game's zip and scans its group, as one scan (the
// scheduled one waits). The result is LastUnpack.
func UnpackAndScan(ctx context.Context, g *database.Game) {
	scanMu.Lock()
	defer scanMu.Unlock()

	scanRunning.Store(true)
	defer scanRunning.Store(false)

	res := UnpackResult{Title: g.Title}

	dir, err := unpack(ctx, g)
	if err != nil {
		res.Error = err.Error()
		logger.Logtype("error", 0).Err(err).Str("file", g.Location).Msg("Games: unpack")
	} else {
		logger.Logtype("info", 0).Str("file", g.Location).Str("folder", dir).Msg("Games: unpacked")
	}

	groups := config.GetSettingsGameAll()
	for groupIndex := range groups {
		if groups[groupIndex].Name == g.MediaGroup {
			ScanGroup(ctx, &groups[groupIndex])
		}
	}

	lastUnpack.Store(&res)
}

// unpack unpacks the game's zip into a folder of its name (without the
// zip's single top folder), moves the game to the folder's main file (so it
// keeps its favorite and play state) and deletes the zip.
func unpack(ctx context.Context, g *database.Game) (string, error) {
	if !strings.EqualFold(filepath.Ext(g.Location), ".zip") {
		return "", errors.New("not a zip file")
	}

	target := strings.TrimSuffix(g.Location, filepath.Ext(g.Location))
	if _, err := os.Lstat(target); err == nil {
		return "", fmt.Errorf("%s exists already", target)
	}

	tmp := logger.JoinStrings(target, ".unpacking")
	os.RemoveAll(tmp)

	top, err := unzipTo(ctx, g.Location, tmp)
	if err != nil {
		os.RemoveAll(tmp)

		return "", err
	}

	if mainFile(tmp) == "" {
		os.RemoveAll(tmp)

		return "", errors.New("the zip holds no game files")
	}

	// The marker keeps the zip's top folder: collections name a game's
	// launch config by it.
	if err := os.WriteFile(
		filepath.Join(tmp, unpackedMarker),
		[]byte(logger.JoinStrings("top=", strings.TrimSuffix(top, "/"), "\n")),
		0o644,
	); err != nil {
		os.RemoveAll(tmp)

		return "", err
	}

	if err := os.Rename(tmp, target); err != nil {
		os.RemoveAll(tmp)

		return "", err
	}

	size, mtime := dirState(target)
	if err := database.MoveGame(&g.ID, new(mainFile(target)), &size, &mtime); err != nil {
		return target, err
	}

	if err := os.Remove(g.Location); err != nil {
		return target, fmt.Errorf("unpacked, but the zip stays: %w", err)
	}

	return target, nil
}

// unzipTo writes the zip's files into dir, without a top folder all of them
// are in, and returns that folder ("X/", "" none).
func unzipTo(ctx context.Context, file, dir string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()

	top := zipTop(z.File)

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]

		if err := ctx.Err(); err != nil {
			return "", err
		}

		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), top)
		if name == "" || f.Mode()&fs.ModeSymlink != 0 {
			continue
		}

		rel := filepath.FromSlash(strings.TrimSuffix(name, "/"))
		if !filepath.IsLocal(rel) {
			return "", fmt.Errorf("unsafe path in the zip: %s", f.Name)
		}

		dst := filepath.Join(dir, rel)

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return "", err
			}

			continue
		}

		if err := unzipFile(f, dst); err != nil {
			return "", err
		}
	}

	return top, nil
}

func unzipFile(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil { //nolint:gosec // the admin's own game archives
		out.Close()

		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	if !f.Modified.IsZero() {
		os.Chtimes(dst, f.Modified, f.Modified)
	}

	return nil
}

// zipTop is the folder all of the zip's entries are in ("X/"), "" when
// they aren't in one.
func zipTop(files []*zip.File) string {
	top := ""

	for fileIndex := range files {
		f := files[fileIndex]
		name := strings.ReplaceAll(f.Name, `\`, "/")

		i := strings.Index(name, "/")
		if i <= 0 {
			return ""
		}

		if top == "" {
			top = name[:i+1]
		} else if name[:i+1] != top {
			return ""
		}
	}

	return top
}

// gameFiles are the files of an unpacked game folder that count (no
// marker, frontend media or notes), in path order.
func gameFiles(dir string) []string {
	var out []string

	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // an entry that can't be read is left out
		}

		name := d.Name()

		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") ||
				slices.Contains(skippedDirs, strings.ToLower(name))) {
				return fs.SkipDir
			}

			return nil
		}

		if !strings.HasPrefix(name, ".") &&
			!slices.Contains(skippedExts, strings.ToLower(filepath.Ext(name))) {
			out = append(out, p)
		}

		return nil
	})

	return out
}

// mainFile is the file an unpacked game is listed and started by: a disc
// image or playlist, else another system's image (disk 1 first), else a
// DOS program, else the first file ("" an empty folder).
func mainFile(dir string) string {
	files := gameFiles(dir)
	if len(files) == 0 {
		return ""
	}

	ext := func(p string) string { return strings.ToLower(filepath.Ext(p)) }

	leads := leadExts
	for leadIndex := range leads {
		lead := leads[leadIndex]
		for fileIndex3 := range files {
			f := files[fileIndex3]
			if ext(f) == lead {
				return f
			}
		}
	}

	for fileIndex := range files {
		f := files[fileIndex]
		if imageSystems[ext(f)] != "" {
			return f
		}
	}

	for fileIndex2 := range files {
		f := files[fileIndex2]
		if dosProgramName(path.Base(strings.ToLower(f))) && (ext(f) == ".com" || isDOSExeFile(f)) {
			return f
		}
	}

	return files[0]
}

// allFiles are all files of an unpacked game folder but the marker and
// hidden ones, in path order: what belongs to the game.
func allFiles(dir string) []string {
	var out []string

	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil //nolint:nilerr // an entry that can't be read is left out
		case strings.HasPrefix(d.Name(), ".") && p != dir:
			if d.IsDir() {
				return fs.SkipDir
			}

		case !d.IsDir():
			out = append(out, p)
		}

		return nil
	})

	return out
}

// dirState is the total size and newest change of an unpacked game's
// files: the scan reads the game again when they change.
func dirState(dir string) (int64, int64) {
	var size, mtime int64

	items := allFiles(dir)
	for itemIndex := range items {
		f := items[itemIndex]
		if st, err := os.Stat(f); err == nil {
			size += st.Size()

			mtime = max(mtime, st.ModTime().Unix())
		}
	}

	return size, mtime
}

// WriteDirZip writes an unpacked game's folder as a zip (stored) to w,
// first first ("" none): EmulatorJS starts the first file of an archive.
func WriteDirZip(w io.Writer, dir, first string) error {
	zw := zip.NewWriter(w)

	files := allFiles(dir)
	if i := slices.Index(files, first); i > 0 {
		files = append(append([]string{first}, files[:i]...), files[i+1:]...)
	}

	for fileIndex := range files {
		p := files[fileIndex]
		if err := addZipFile(zw, dir, p); err != nil {
			return err
		}
	}

	return zw.Close()
}

func addZipFile(zw *zip.Writer, dir, p string) error {
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()

	rel, _ := filepath.Rel(dir, p)

	hdr := &zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Store}
	if st, err := in.Stat(); err == nil {
		hdr.Modified = st.ModTime()
	} else {
		hdr.Modified = time.Now()
	}

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}

	_, err = io.Copy(w, in)

	return err
}

// CanUnpack reports whether a game can be unpacked: a zip without a
// folder of its name.
func CanUnpack(g *database.Game) bool {
	return strings.EqualFold(filepath.Ext(g.Location), ".zip") &&
		!fileExists(strings.TrimSuffix(g.Location, filepath.Ext(g.Location)))
}
