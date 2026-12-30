package games

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// ScanStats is what a scan of a group did.
type ScanStats struct {
	Group                          string
	Found, Added, Changed, Removed int
	Duration                       time.Duration
	Missing                        []string
}

// notGameFile: the file is no game of the system (a readme, picture, save,
// ...). .md is a readme, except in Mega Drive/Genesis folders: there it is
// the ROM.
func notGameFile(name, system string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".md" && system == "segaMD" {
		return false
	}

	return slices.Contains(skippedExts, ext)
}

// skippedExts are files in game folders that aren't games.
var skippedExts = []string{
	".txt",
	".nfo",
	".xml",
	".json",
	".png",
	".jpg",
	".jpeg",
	".gif",
	".bmp",
	".webp",
	".mp4",
	".mkv",
	".avi",
	".dat",
	".ini",
	".cfg",
	".db",
	".srm",
	".sav",
	".state",
	".lnk",
	".url",
	".htm",
	".html",
	".pdf",
	".md",
	".log",
	".bak",
	".tmp",
	".part",
	".ds_store",
}

// skippedDirs in a system folder are a frontend's media, not games.
var skippedDirs = []string{
	"bios",
	"backgrounds",
	"corners",
	"logos",
	"videos",
	"media",
	"images",
	"manuals",
	"snap",
	"snaps",
	"screenshots",
	"@eadir",
}

var (
	scanMu      sync.Mutex
	scanRunning atomic.Bool
	lastScan    atomic.Pointer[[]ScanStats]
)

// Scanning reports whether a scan runs.
func Scanning() bool { return scanRunning.Load() }

// LastScan is the result of the last finished scan.
func LastScan() []ScanStats {
	if p := lastScan.Load(); p != nil {
		return *p
	}

	return nil
}

// ScanAll scans every game group and drops the games of removed groups.
func ScanAll(ctx context.Context) []ScanStats {
	scanMu.Lock()
	defer scanMu.Unlock()

	scanRunning.Store(true)
	defer scanRunning.Store(false)

	groups := config.GetSettingsGameAll()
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
			Dur("took", st.Duration).
			Msg("Games: scan")
	}

	// Also the groups as they are now: one may have been renamed meanwhile.
	current := config.GetSettingsGameAll()
	for i := range current {
		names = append(names, current[i].Name)
	}

	database.DeleteGameGroupsExcept(names)
	lastScan.Store(&stats)

	return stats
}

// ScanOne scans one game group, as one scan (a running one finishes
// first).
func ScanOne(ctx context.Context, g *config.MediaTypeConfig) ScanStats {
	scanMu.Lock()
	defer scanMu.Unlock()

	scanRunning.Store(true)
	defer scanRunning.Store(false)

	st := ScanGroup(ctx, g)
	lastScan.Store(&[]ScanStats{st})

	logger.Logtype("info", 0).
		Str("group", st.Group).
		Int("found", st.Found).
		Int("added", st.Added).
		Int("changed", st.Changed).
		Int("removed", st.Removed).
		Dur("took", st.Duration).
		Msg("Games: scan")

	return st
}

// source is a folder of games of one system.
type source struct {
	dir       string
	system    string
	recursive bool
	covers    *coverIndex
}

// folder is one of a group's data paths: a ROM folder (one subfolder per
// system) or a folder of zipped games of one system.
type folder struct {
	dir    string
	roms   bool
	system string
}

// romSystemDirs are the system subfolders of a ROM folder (their roms/
// subfolder when there is one), by system id.
func romSystemDirs(root string) map[string]string {
	entries, _ := os.ReadDir(root)
	out := make(map[string]string)

	for entryIndex := range entries {
		e := entries[entryIndex]
		sys := SystemOf(e.Name())

		if !e.IsDir() || sys == nil {
			continue
		}

		dir := filepath.Join(root, e.Name())
		if st, err := os.Stat(filepath.Join(dir, "roms")); err == nil && st.IsDir() {
			dir = filepath.Join(dir, "roms")
		}

		out[sys.ID] = dir
	}

	return out
}

// folders are the group's data paths with their kind: a folder named
// after a system (eXoDOS, eXoWin3x, snes) holds that system's games; one
// with system subfolders is a ROM folder; any other holds the games of a
// system named after it (eXoScummVM: scummvm). Unreadable ones are missing.
func folders(g *config.MediaTypeConfig) ([]folder, []string) {
	var (
		out     []folder
		missing []string
	)

	for dataIndex := range g.Data {
		p := g.Data[dataIndex].CfgPath
		if p == nil || p.Path == "" {
			missing = append(missing, g.Data[dataIndex].TemplatePath)
			continue
		}

		dir := filepath.Clean(p.Path)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			missing = append(missing, dir)
			continue
		}

		base := filepath.Base(dir)

		switch sys := SystemOf(base); {
		case sys != nil:
			out = append(out, folder{dir: dir, system: sys.ID})
		case len(romSystemDirs(dir)) > 0:
			out = append(out, folder{dir: dir, roms: true})
		default:
			out = append(
				out,
				folder{dir: dir, system: strings.TrimPrefix(strings.ToLower(base), "exo")},
			)
		}
	}

	return out, missing
}

// sources are the folders of a group's games by system.
func sources(g *config.MediaTypeConfig) ([]source, []string) {
	fl, missing := folders(g)
	out := make([]source, 0, len(fl))

	for flIndex := range fl {
		f := fl[flIndex]
		if f.roms {
			for sys, dir := range romSystemDirs(f.dir) {
				out = append(out, source{dir: dir, system: sys, recursive: true})
			}

			continue
		}

		if pc := f.system == "dos" || f.system == "windows"; !pc && SystemByID(f.system).EJS != "" {
			out = append(out, source{dir: f.dir, system: f.system, recursive: true})
			continue
		}

		out = append(out, source{dir: f.dir, system: f.system, covers: launchBoxCovers(f.dir)})
	}

	return out, missing
}

// ScanGroup reads the new and changed games of a group and drops those
// whose files are gone (not when a folder can't be read).
// isLaunchFolder reports whether a folder is a collection's launch folder
// (!win3x/<game>/dosbox.conf, see LaunchOf): start files, not games.
func isLaunchFolder(path, name string) bool {
	if !strings.HasPrefix(name, "!") {
		return false
	}

	confs, _ := filepath.Glob(filepath.Join(path, "*", "dosbox.conf"))

	return len(confs) > 0
}

func ScanGroup(ctx context.Context, g *config.MediaTypeConfig) ScanStats {
	start := time.Now()
	st := ScanStats{Group: g.Name}

	known := make(map[string]database.GameFileState)
	items := database.GameFileStates(&g.Name)

	for itemIndex := range items {
		f := items[itemIndex]

		known[f.Location] = f
	}

	seen := make(map[string]bool, len(known))
	srcs, missing := sources(g)

	st.Missing = missing

	complete := len(missing) == 0

	for srcIndex := range srcs {
		src := srcs[srcIndex]
		// add stores a game: a file, or an unpacked game's folder by its
		// main file (name: the folder's, size and mtime: of all its files).
		add := func(path, name string, size, mtime int64) {
			st.Found++

			seen[path] = true

			old, had := known[path]
			if had && old.FileSize == size && old.FileMtime == mtime {
				return
			}

			n := ParseName(name)
			game := database.Game{
				MediaGroup: g.Name,
				System:     src.system,
				Location:   path,
				Title:      n.Title,
				Region:     n.Region,
				Year:       n.Year,
				Flags:      logger.JoinStringsSep(n.Flags, ","),
				FileSize:   size,
				FileMtime:  mtime,
			}

			if src.covers != nil {
				game.Cover = src.covers.find(n.Title)
			}

			if err := database.UpsertGame(&game); err != nil {
				logger.Logtype("warn", 0).Err(err).Str("file", path).Msg("Games: not stored")

				return
			}

			if had {
				st.Changed++
			} else {
				st.Added++
			}
		}

		err := filepath.WalkDir(src.dir, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			if err != nil {
				if d != nil && d.IsDir() {
					complete = false
					return fs.SkipDir
				}

				return nil
			}

			name := d.Name()

			if d.IsDir() {
				if path == src.dir {
					return nil
				}

				if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".unpacking") ||
					slices.Contains(
						skippedDirs,
						strings.ToLower(name),
					) || isLaunchFolder(path, name) {
					return fs.SkipDir
				}

				if fileExists(filepath.Join(path, unpackedMarker)) {
					if main := mainFile(path); main != "" {
						size, mtime := dirState(path)
						// The folder's name, not taken apart at a dot.
						add(main, logger.JoinStrings(name, ".zip"), size, mtime)
					}

					return fs.SkipDir
				}

				// A console dump of several files: the folder is the game.
				if SystemByID(src.system).Folders && filepath.Dir(path) == src.dir {
					if size, mtime := dirState(path); size > 0 {
						add(path, logger.JoinStrings(name, ".zip"), size, mtime)
					}

					return fs.SkipDir
				}

				if !src.recursive {
					return fs.SkipDir
				}

				return nil
			}

			if strings.HasPrefix(name, ".") || notGameFile(name, src.system) {
				return nil
			}

			info, err := d.Info()
			if err != nil || info.Size() == 0 {
				return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
			}

			add(path, name, info.Size(), info.ModTime().Unix())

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

		database.DeleteGames(gone)

		st.Removed = len(gone)
	}

	st.Duration = time.Since(start)

	return st
}

// coverIndex maps the titles of LaunchBox's box art to their files.
type coverIndex struct {
	byKey map[string]string
}

var coverNumRe = regexp.MustCompile(`-\d\d$`)

// coverKinds are LaunchBox's image folders, best first.
var coverKinds = []string{
	"Box - Front",
	"Box - Front - Reconstructed",
	"Fanart - Box - Front",
	"Screenshot - Game Title",
}

// launchBoxCovers finds the Images folder of an eXo collection (up to three
// levels above the games folder) and indexes its box art.
func launchBoxCovers(dir string) *coverIndex {
	images := ""

	for d, iteration := dir, 0; iteration < 4; d, iteration = filepath.Dir(d), iteration+1 {
		if st, err := os.Stat(filepath.Join(d, "Images")); err == nil && st.IsDir() {
			images = filepath.Join(d, "Images")
			break
		}
	}

	if images == "" {
		return nil
	}

	idx := &coverIndex{byKey: make(map[string]string)}
	platforms, _ := os.ReadDir(images)

	// Worse kinds first, so the better ones overwrite them.
	for _, coverKind := range slices.Backward(coverKinds) {
		for platformIndex := range platforms {
			p := platforms[platformIndex]
			root := filepath.Join(images, p.Name(), coverKind)

			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
				}

				ext := strings.ToLower(filepath.Ext(path))
				if ext != ".jpg" && ext != ".png" && ext != ".jpeg" && ext != ".webp" {
					return nil
				}

				base := coverNumRe.ReplaceAllString(
					strings.TrimSuffix(d.Name(), filepath.Ext(path)),
					"",
				)

				key := coverKey(base)
				if old, ok := idx.byKey[key]; ok && filepath.Dir(old) == filepath.Dir(path) &&
					old < path {
					return nil // -01 before -02
				}

				idx.byKey[key] = path

				return nil
			})
		}
	}

	return idx
}

func (c *coverIndex) find(title string) string {
	if c == nil {
		return ""
	}

	return c.byKey[coverKey(title)]
}

// DeleteGame deletes a game's file (an unpacked game's or a dump's whole
// folder) and its row. The files must lie inside one of the group's data
// paths, never be one of them.
func DeleteGame(g *database.Game) error {
	groups := config.GetSettingsGameAll()
	for groupIndex := range groups {
		if groups[groupIndex].Name == g.MediaGroup {
			return deleteGame(&groups[groupIndex], g)
		}
	}

	return fmt.Errorf("unknown game group %s", g.MediaGroup)
}

func deleteGame(cfg *config.MediaTypeConfig, g *database.Game) error {
	scanMu.Lock()
	defer scanMu.Unlock()

	target := filepath.Clean(g.Location)
	if dir := GameDir(target); dir != "" {
		target = dir
	}

	if !insideDataPath(cfg, target) {
		return fmt.Errorf("%s is not inside the group's folders", target)
	}

	if _, err := os.Lstat(target); err == nil {
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	database.DeleteGames([]uint{g.ID})

	return nil
}

// insideDataPath reports whether path lies below one of the group's data
// paths.
func insideDataPath(g *config.MediaTypeConfig, path string) bool {
	for dataIndex := range g.Data {
		p := g.Data[dataIndex].CfgPath
		if p == nil || p.Path == "" {
			continue
		}

		rel, err := filepath.Rel(filepath.Clean(p.Path), path)
		if err == nil && rel != "." && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
			!filepath.IsAbs(rel) {
			return true
		}
	}

	return false
}
