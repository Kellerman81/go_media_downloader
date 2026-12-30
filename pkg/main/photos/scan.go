package photos

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// ScanStats is what a scan did.
type ScanStats struct {
	Group                 string
	Found, Added, Changed int
	Removed, Failed       int
	// Deferred: new uploads to convert that were still being written.
	Deferred     int
	Duration     time.Duration
	RootsMissing []string
}

// skippedDirs are always left out: tools' thumbnail and trash folders.
var skippedDirs = []string{
	"@eadir",
	"#recycle",
	"#snapshot",
	"$recycle.bin",
	"system volume information",
	".thumbnails",
	"lost+found",
}

var (
	scanMu      sync.Mutex
	scanRunning atomic.Bool
	lastScan    atomic.Pointer[[]ScanStats]
)

// Scanning reports whether a scan runs.
func Scanning() bool { return scanRunning.Load() }

// LastScan is the result of the last finished scan (nil before one).
func LastScan() []ScanStats {
	if p := lastScan.Load(); p != nil {
		return *p
	}

	return nil
}

// ScanAll scans every picture group, removes the pictures of groups no
// longer configured, then names places and makes thumbnails ahead. Only one
// scan runs at a time; a second call waits for it.
func ScanAll(ctx context.Context) []ScanStats {
	scanMu.Lock()
	defer scanMu.Unlock()

	scanRunning.Store(true)
	defer scanRunning.Store(false)

	groups := config.GetSettingsPictureAll()
	names := make([]string, 0, len(groups))
	stats := make([]ScanStats, 0, len(groups))

	for groupIndex := range groups {
		if groups[groupIndex].Name == "" {
			continue
		}

		names = append(names, groups[groupIndex].Name)

		st := ScanGroup(ctx, &groups[groupIndex])

		stats = append(stats, st)

		logger.Logtype("info", 0).
			Str("group", st.Group).
			Int("found", st.Found).
			Int("added", st.Added).
			Int("changed", st.Changed).
			Int("removed", st.Removed).
			Int("failed", st.Failed).
			Dur("took", st.Duration).
			Msg("Photos: scan")
	}

	// Also the groups as they are now: one may have been renamed meanwhile.
	current := config.GetSettingsPictureAll()
	for i := range current {
		names = append(names, current[i].Name)
	}

	database.DeletePictureGroupsExcept(names)
	lastScan.Store(&stats)

	if ctx.Err() == nil &&
		slices.ContainsFunc(stats, func(s ScanStats) bool { return s.Deferred > 0 }) &&
		rescanPending.CompareAndSwap(false, true) {
		time.AfterFunc(convertSettle+15*time.Second, func() {
			rescanPending.Store(false)
			ScanAll(context.Background())
		})
	}

	if ctx.Err() == nil {
		LookupPlaces(ctx)
	}

	if ctx.Err() == nil {
		AnalyzeAll(ctx)
	}

	if ctx.Err() == nil {
		MakeThumbs(ctx)
	}

	return stats
}

// pictureRoot is a folder of a picture group: its data paths and its
// upload paths (data_import: the accounts' albums).
type pictureRoot struct {
	template string
	path     *config.PathsConfig
	upload   bool
	// rules: the conversion of new files (upload paths).
	rules convert.Rules
}

func pictureRoots(g *config.MediaTypeConfig) []pictureRoot {
	out := make([]pictureRoot, 0, len(g.Data)+len(g.DataImport))
	for dataIndex := range g.Data {
		out = append(
			out,
			pictureRoot{template: g.Data[dataIndex].TemplatePath, path: g.Data[dataIndex].CfgPath},
		)
	}

	for dataImportIndex := range g.DataImport {
		out = append(
			out,
			pictureRoot{
				template: g.DataImport[dataImportIndex].TemplatePath,
				path:     g.DataImport[dataImportIndex].CfgPath,
				upload:   true,
				rules:    convert.RulesOf(&g.DataImport[dataImportIndex]),
			},
		)
	}

	return out
}

// knownUnder reports whether a known picture lies in the folder.
func knownUnder(known map[string]database.PictureFileState, root string) bool {
	for l := range known {
		if strings.HasPrefix(l, logger.JoinStrings(root, "/")) {
			return true
		}
	}

	return false
}

// UploadRoot is the folder accounts upload pictures of the group to (its
// first data_import path; "" without one).
func UploadRoot(g *config.MediaTypeConfig) string {
	for dataImportIndex := range g.DataImport {
		if p := g.DataImport[dataImportIndex].CfgPath; p != nil && p.Path != "" {
			return filepath.Clean(p.Path)
		}
	}

	return ""
}

// ScanGroup reads the new and changed files of a group's folders and drops
// the pictures whose files are gone (not when a folder can't be read: a
// share that is down must not empty the group).
func ScanGroup(ctx context.Context, g *config.MediaTypeConfig) ScanStats {
	start := time.Now()
	st := ScanStats{Group: g.Name}

	known := make(map[string]database.PictureFileState)
	items := database.PictureFileStates(&g.Name)

	for itemIndex := range items {
		f := items[itemIndex]

		known[f.Location] = f
	}

	seen := make(map[string]bool, len(known))
	complete := true

	values := pictureRoots(g)
	for valueIndex := range values {
		r := values[valueIndex]
		p := r.path

		if p == nil || p.Path == "" {
			st.RootsMissing = append(st.RootsMissing, r.template)
			complete = false

			continue
		}

		root := filepath.Clean(p.Path)

		// The path's blocked words skip folders and files containing them.
		blocked := make([]string, 0, len(p.Blocked))
		entries := p.Blocked

		for entryIndex := range entries {
			b := entries[entryIndex]
			if b = strings.ToLower(strings.TrimSpace(b)); b != "" {
				blocked = append(blocked, b)
			}
		}

		isBlocked := func(name string) bool {
			low := strings.ToLower(name)

			return slices.ContainsFunc(
				blocked,
				func(b string) bool { return strings.Contains(low, b) },
			)
		}

		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			// An upload folder nobody uploaded to yet isn't missing.
			if r.upload && !knownUnder(known, root) {
				continue
			}

			st.RootsMissing = append(st.RootsMissing, root)
			complete = false

			continue
		}

		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			if err != nil {
				// An unreadable subfolder: what was in it stays.
				if d != nil && d.IsDir() {
					complete = false
					return fs.SkipDir
				}

				return nil
			}

			name := d.Name()

			if d.IsDir() {
				if path != root &&
					(strings.HasPrefix(name, ".") || slices.Contains(skippedDirs, strings.ToLower(name)) || isBlocked(name)) {
					return fs.SkipDir
				}

				return nil
			}

			if _, ok := Extensions[strings.ToLower(filepath.Ext(name))]; !ok && !IsVideo(name) ||
				strings.HasPrefix(name, ".") ||
				strings.Contains(name, ".converting.") ||
				isBlocked(name) ||
				isLiveClip(path) {
				return nil
			}

			// A new upload is converted first (convert_image, convert_video);
			// one written to just now (WebDAV writes in place) waits for
			// the scan after this one.
			if _, had := known[path]; !had && r.upload && r.rules.Any() {
				if fi, err := d.Info(); err == nil && logger.ModifiedWithin(fi.ModTime(), convertSettle) &&
					convertible(path, r.rules) {
					st.Deferred++

					return nil
				}

				path = convertUpload(ctx, path, r.rules)
			}

			info, err := os.Stat(path)
			if err != nil || info.Size() < p.MinSizeByte || info.Size() == 0 {
				return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
			}

			st.Found++

			seen[path] = true

			old, had := known[path]
			if had && old.FileSize == info.Size() && old.FileMtime == info.ModTime().Unix() {
				return nil
			}

			if err := storePicture(g.Name, root, path, info); err != nil {
				st.Failed++

				logger.Logtype("warn", 0).Err(err).Str("file", path).Msg("Photos: file not read")

				return nil
			}

			if had {
				st.Changed++
			} else {
				st.Added++
			}

			return nil
		})
		if err != nil {
			complete = false
		}
	}

	if complete {
		var gone []uint

		for loc, f := range known {
			if !seen[loc] {
				gone = append(gone, f.ID)
			}
		}

		database.DeletePictures(gone)

		st.Removed = len(gone)
	}

	st.Duration = time.Since(start)

	return st
}

// AddFile stores a new file in one of group g's folders in the pictures
// table at once, without waiting for the next scan, and returns its id.
func AddFile(g *config.MediaTypeConfig, path string) (uint, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}

	roots := pictureRoots(g)
	for rootIndex := range roots {
		r := &roots[rootIndex]
		if r.path == nil || r.path.Path == "" {
			continue
		}

		root := filepath.Clean(r.path.Path)
		if strings.HasPrefix(path, logger.JoinStrings(root, string(filepath.Separator))) {
			if err := storePicture(g.Name, root, path, info); err != nil {
				return 0, err
			}

			return database.Getdatarow[uint](
				false,
				"select id from pictures where location = ?",
				new(path),
			), nil
		}
	}

	return 0, errNotInGroup
}

var errNotInGroup = errors.New("the file isn't in a folder of the picture group")

// storePicture reads a file's metadata into the pictures table.
func storePicture(group, root, path string, info fs.FileInfo) error {
	var (
		m   Meta
		err error
	)

	if IsVideo(path) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

		m, err = videoMeta(ctx, path)

		cancel()
	} else {
		m, err = ReadMeta(path)
	}

	if err != nil {
		return err
	}

	folder, _ := filepath.Rel(root, filepath.Dir(path))
	if folder == "." {
		folder = ""
	}

	p := database.Picture{
		MediaGroup:  group,
		Location:    path,
		Folder:      filepath.ToSlash(folder),
		FileSize:    info.Size(),
		FileMtime:   info.ModTime().Unix(),
		Width:       m.Width,
		Height:      m.Height,
		Orientation: m.Orientation,
		TakenAt:     m.Taken.Format(time.DateTime),
		TakenSource: m.TakenSource,
		Camera:      m.Camera,
		Lens:        m.Lens,
		Rating:      m.Rating,
	}

	if m.HasGPS {
		p.Latitude, p.Longitude = &m.Lat, &m.Lon
	}

	id, err := database.UpsertPicture(&p)
	if err != nil {
		return err
	}

	database.SetPictureTags(&id, new("xmp"), new("tag"), m.Tags)
	database.SetPictureTags(&id, new("xmp"), new("person"), m.Persons)

	return nil
}

// SetFileDate brings a new modification time of a file already in the
// library (a client sending the photo's date after the upload) into its
// row without reading the file again: the taken date follows when it came
// from the file, and the made pictures are renamed rather than made again.
// It reports whether the picture is up to date now; false leaves it to the
// scan (not in the library, or the content changed too).
func SetFileDate(path *string) bool {
	st, err := os.Stat(*path)
	if err != nil {
		return false
	}

	p, err := database.GetPictureByLocation(path)
	if err != nil || p.FileSize != st.Size() {
		return false
	}

	mtime := st.ModTime().Unix()
	if p.FileMtime == mtime {
		return true
	}

	oldGrid, oldView := ThumbPath(p, SizeGrid), ThumbPath(p, SizeView)
	oldScreen := ThumbPath(p, SizeScreen)

	taken := p.TakenAt
	if p.TakenSource == "file" {
		taken = wallClock(st.ModTime()).Format(time.DateTime)
	}

	database.SetPictureFileDate(&p.ID, &mtime, &taken)

	p.FileMtime = mtime
	_ = os.Rename(oldGrid, ThumbPath(p, SizeGrid))
	_ = os.Rename(oldView, ThumbPath(p, SizeView))
	_ = os.Rename(oldScreen, ThumbPath(p, SizeScreen))

	return true
}
