package games

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/downloader"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Wanted games: searched on the group's indexers (by title, in its search
// categories), the best release sent to its download client, and a
// finished download moved from download_path into the collection (the ROM
// folder of the system, the first DOS or Windows folder).

// searchEvery is how often a wanted game is searched again.
const searchEvery = 12 * time.Hour

// platformWords are words of release names that name a system.
var platformWords = map[string][]string{
	"nes": {
		"nes",
		"famicom",
	},
	"snes": {"snes", "super nintendo", "sfc", "super famicom"},
	"n64":  {"n64", "nintendo 64"},
	"gb": {
		"gb",
		"gameboy",
		"game boy",
	},
	"gbc": {"gbc", "game boy color", "gameboy color"},
	"gba": {"gba", "game boy advance", "gameboy advance"},
	"nds": {
		"nds",
		"ds",
	},
	"vb":  {"virtual boy", "vb"},
	"psx": {"psx", "ps1", "psone", "playstation"},
	"psp": {"psp"},
	"segaMS": {
		"sms",
		"master system",
	},
	"segaSG": {"sg1000", "sg 1000"},
	"segaMD": {"genesis", "mega drive", "megadrive", "md"},
	"segaGG": {
		"game gear",
		"gamegear",
		"gg",
	},
	"segaCD":  {"sega cd", "mega cd", "segacd", "megacd"},
	"sega32x": {"32x"},
	"segaSaturn": {
		"saturn",
	},
	"atari2600": {"2600"},
	"atari5200": {"5200"},
	"atari7800": {"7800"},
	"lynx":      {"lynx"},
	"jaguar": {
		"jaguar",
	},
	"3do":    {"3do"},
	"arcade": {"mame", "arcade", "fbneo"},
	"pce":    {"pce", "pc engine", "turbografx", "tg16"},
	"ngp": {
		"ngp",
		"neo geo pocket",
	},
	"ws":     {"wonderswan", "wsc"},
	"coleco": {"coleco", "colecovision"},
	"amiga":  {"amiga"},
	"c64": {
		"c64",
		"commodore 64",
	},
	"dos":     {"dos", "msdos"},
	"windows": {"pc", "windows", "win", "gog", "steam", "repack"},
	"msx":     {"msx"},
	"vectrex": {"vectrex"},
}

// rejectWords mark releases that aren't the game itself.
var rejectWords = []string{
	"update",
	"patch",
	"trainer",
	"crackfix",
	"dlc",
	"soundtrack",
	"ost",
	"artbook",
	"manual",
	"guide",
	"mod",
}

// releaseWords are the lower-case words of a release name.
func releaseWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r <= 127
	})
}

// containsPhrase: the words contain the phrase's words in a row.
func containsPhrase(words []string, phrase string) bool {
	p := releaseWords(phrase)
	for i := 0; i+len(p) <= len(words); i++ {
		if slices.Equal(words[i:i+len(p)], p) {
			return true
		}
	}

	return false
}

// titleWords are the words of a title that a release must contain
// (articles and short filler left out).
func titleWords(title string) []string {
	var out []string

	for _, w := range releaseWords(title) {
		if !slices.Contains(
			[]string{"the", "a", "an", "of", "and", "der", "die", "das", "und"},
			w,
		) {
			out = append(out, w)
		}
	}

	return out
}

// ReleaseScore rates a release for a wanted game: <0 it doesn't fit, else
// higher is better (the platform named, few extra words).
func ReleaseScore(w *database.GameWanted, nzb *apiexternal_v2.Nzb) int {
	words := releaseWords(nzb.Title)

	for _, t := range titleWords(w.Title) {
		if !slices.Contains(words, t) {
			return -1
		}
	}

	wanted := strings.Join(titleWords(w.Title), " ")
	for _, r := range rejectWords {
		if slices.Contains(words, r) && !strings.Contains(" "+wanted+" ", " "+r+" ") {
			return -1
		}
	}

	platform := slices.ContainsFunc(
		platformWords[w.System],
		func(p string) bool { return containsPhrase(words, p) },
	)
	pcCategory := strings.HasPrefix(nzb.Category, "4")

	switch {
	case w.System == "windows" && (platform || pcCategory):
	case w.System != "windows" && platform:
	default:
		return -1
	}

	score := 100 - (len(words) - len(titleWords(w.Title)))
	if w.Year > 0 && slices.Contains(words, fmt.Sprint(w.Year)) {
		score += 5
	}

	return score
}

// SearchWanted searches the wanted games due (or one by id, at once) and
// sends the best releases to the download clients.
func SearchWanted(ctx context.Context, onlyID uint) {
	for _, w := range database.GameWantedByStatus(database.GameWantedOpen) {
		if ctx.Err() != nil {
			return
		}

		if onlyID != 0 && w.ID != onlyID {
			continue
		}

		if onlyID == 0 && w.SearchedAt != "" {
			if t, err := time.Parse(
				time.RFC3339,
				w.SearchedAt,
			); err == nil &&
				time.Since(t) < searchEvery {
				continue
			}
		}

		searchOne(ctx, &w)
	}
}

func searchOne(ctx context.Context, w *database.GameWanted) {
	g := config.GetSettingsGame(w.MediaGroup)
	if g == nil || g.CfgQuality == nil || len(g.CfgQuality.Indexer) == 0 {
		w.Message = "the game group has no quality profile with indexers"
		database.SetGameWanted(w, true)

		return
	}

	if !g.CfgQuality.WantsSystem(w.System) {
		w.Message = "the system " + w.System + " is not in wanted_system of the quality profile " + g.CfgQuality.Name
		database.SetGameWanted(w, true)

		return
	}

	var (
		best      *apiexternal_v2.Nzbwithprio
		bestQI    *config.QualityIndexerConfig
		bestScore = -1
		errs      []string
	)

	for i := range g.CfgQuality.Indexer {
		qi := &g.CfgQuality.Indexer[i]

		idx := qi.CfgIndexer
		if idx == nil {
			errs = append(errs, "unknown indexer "+qi.TemplateIndexer)
			continue
		}

		if !idx.Enabled {
			continue
		}

		cats := qi.CategoriesIndexer
		if cats == "" {
			cats = "1000,4000"
		}

		results, err := providers.EnsureIndexer(idx).QuerySearch(ctx, idx, w.Title, cats)
		if err != nil {
			errs = append(errs, idx.Name+": "+err.Error())
			continue
		}

		for j := range results {
			if !regexFits(qi.CfgRegex, results[j].NZB.Title) {
				continue
			}

			if s := ReleaseScore(w, &results[j].NZB); s > bestScore {
				best, bestQI, bestScore = &results[j], qi, s
			}
		}
	}

	if best == nil {
		w.Message = "no fitting release found"
		if len(errs) > 0 {
			w.Message += " (" + strings.Join(errs, "; ") + ")"
		}

		database.SetGameWanted(w, true)

		return
	}

	dl := bestQI.CfgDownloader
	if dl == nil {
		w.Message = "unknown download client " + bestQI.TemplateDownloader
		database.SetGameWanted(w, true)

		return
	}

	category := bestQI.CategoryDownloader
	if category == "" {
		category = "games"
	}

	dronePath := ""
	if bestQI.CfgPath != nil {
		dronePath = bestQI.CfgPath.Path
	}

	if dl.DlType == "drone" && dronePath == "" {
		w.Message = "the indexer of the quality profile has no template_path_nzb for " + dl.Name
		database.SetGameWanted(w, true)

		return
	}

	id, err := downloader.DownloadRelease(
		dl,
		bestQI.CfgIndexer,
		category,
		best.NZB.Title,
		dronePath,
		best,
	)
	if err != nil {
		w.Message = "sending to " + dl.Name + " failed: " + err.Error()
		database.SetGameWanted(w, true)

		return
	}

	w.Status, w.ReleaseTitle, w.DownloadID, w.Message = database.GameWantedDownloading, best.NZB.Title, id, "sent to "+dl.Name
	database.SetGameWanted(w, true)
	logger.Logtype("info", 0).
		Str("game", w.Title).
		Str("release", best.NZB.Title).
		Str("downloader", dl.Name).
		Msg("Games: release sent")
}

// stableAge is how long a finished download must be unchanged before it is
// moved (the client may still be unpacking).
const stableAge = 2 * time.Minute

// ImportFinished moves the finished downloads of wanted games into the
// collection and scans the group.
func ImportFinished(ctx context.Context) {
	scanned := make(map[string]bool)

	for _, w := range database.GameWantedByStatus(database.GameWantedDownloading) {
		if ctx.Err() != nil {
			return
		}

		g := config.GetSettingsGame(w.MediaGroup)
		if g == nil {
			continue
		}

		src := ""
		for i := range g.DataImport {
			if p := g.DataImport[i].CfgPath; p != nil && p.Path != "" && src == "" {
				src = findDownload(p.Path, w.ReleaseTitle)
			}
		}

		if src == "" || !stable(src) {
			continue
		}

		dest, err := importDownload(g, &w, src)
		if err != nil {
			w.Message = "moving the download failed: " + err.Error()
			database.SetGameWanted(&w, false)

			continue
		}

		w.Status, w.Message = database.GameWantedDone, "moved to "+dest
		database.SetGameWanted(&w, false)
		logger.Logtype("info", 0).
			Str("game", w.Title).
			Str("to", dest).
			Msg("Games: download imported")

		scanned[g.Name] = true
	}

	// The new games show up at once (one scan at a time, like ScanAll).
	for name := range scanned {
		g := config.GetSettingsGame(name)
		if g == nil || ctx.Err() != nil {
			continue
		}

		scanMu.Lock()
		ScanGroup(ctx, g)
		scanMu.Unlock()
	}
}

// findDownload is the file or folder of the download path named like the
// release (clients replace some characters, so names are compared by their
// letters and digits).
func findDownload(dir, release string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	want := coverKey(release)

	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			name = strings.TrimSuffix(name, filepath.Ext(name))
		}

		if coverKey(name) == want {
			return filepath.Join(dir, e.Name())
		}
	}

	return ""
}

// stable: nothing in the download changed for stableAge and no client part
// files are left.
func stable(path string) bool {
	ok := true

	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			ok = false
			return fs.SkipAll
		}

		low := strings.ToLower(d.Name())
		if strings.HasSuffix(low, ".part") || strings.HasSuffix(low, ".!qb") ||
			strings.HasSuffix(low, ".tmp") {
			ok = false
			return fs.SkipAll
		}

		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) < stableAge {
			ok = false
			return fs.SkipAll
		}

		return nil
	})

	return ok
}

// targetDir is where a game of the system goes: the first folder of the
// system, else the system's folder in the first ROM folder (made for a
// system the browser plays).
func targetDir(g *config.MediaTypeConfig, system string) (string, error) {
	fl, _ := folders(g)

	for _, f := range fl {
		if !f.roms && f.system == system {
			return f.dir, nil
		}
	}

	for _, f := range fl {
		if !f.roms {
			continue
		}

		if dir, ok := romSystemDirs(f.dir)[system]; ok {
			return dir, nil
		}

		if SystemByID(system).EJS != "" && system != "dos" {
			return filepath.Join(f.dir, system, "roms"), nil
		}
	}

	return "", errors.New("no folder for system " + system)
}

// regexFits: the release matches one of the required expressions (when
// there are any) and none of the rejected ones.
func regexFits(rx *config.RegexConfig, title string) bool {
	if rx == nil {
		return true
	}

	for _, r := range rx.Rejected {
		if database.RegexGetMatchesFind(r, title, 1) {
			return false
		}
	}

	if len(rx.Required) == 0 {
		return true
	}

	for _, r := range rx.Required {
		if database.RegexGetMatchesFind(r, title, 1) {
			return true
		}
	}

	return false
}

// importDownload moves a download into the collection and returns where.
// A ROM download's game files are moved one by one; a PC game folder is
// packed as "Title (Year).zip" like the eXo collections.
func importDownload(g *config.MediaTypeConfig, w *database.GameWanted, src string) (string, error) {
	dest, err := targetDir(g, w.System)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}

	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}

	if !st.IsDir() {
		return dest, moveFile(src, filepath.Join(dest, filepath.Base(src)))
	}

	var files []string

	_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() &&
			!slices.Contains(skippedExts, strings.ToLower(filepath.Ext(p))) &&
			!slices.Contains(
				[]string{".sfv", ".nzb", ".par2", ".srr"},
				strings.ToLower(filepath.Ext(p)),
			) {
			files = append(files, p)
		}

		return nil
	})

	if len(files) == 0 {
		return "", errors.New("no game files in " + src)
	}

	pc := w.System == "windows" || w.System == "dos"
	if pc && (len(files) != 1 || !strings.EqualFold(filepath.Ext(files[0]), ".zip")) {
		name := w.Title
		if w.Year > 0 {
			name += fmt.Sprintf(" (%d)", w.Year)
		}

		target := filepath.Join(
			dest,
			strings.NewReplacer("/", "-", ":", " -", "?", "", "*", "", "\"", "'").
				Replace(name)+
				".zip",
		)
		if err := zipFolder(src, target); err != nil {
			return "", err
		}

		return dest, os.RemoveAll(src)
	}

	for _, f := range files {
		if err := moveFile(f, filepath.Join(dest, filepath.Base(f))); err != nil {
			return "", err
		}
	}

	_ = os.RemoveAll(src)

	return dest, nil
}

// moveFile moves a file, copying across file systems; an existing target
// is not overwritten.
func moveFile(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s exists already", dst)
	}

	if err := os.Rename(src, dst); err == nil {
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst + ".part")

		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	if err := os.Rename(dst+".part", dst); err != nil {
		return err
	}

	return os.Remove(src)
}

// zipFolder packs a folder (stored, games don't shrink much) into target.
func zipFolder(dir, target string) error {
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s exists already", target)
	}

	f, err := os.Create(target + ".part")
	if err != nil {
		return err
	}

	zw := zip.NewWriter(f)

	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, _ := filepath.Rel(dir, p)

		w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Store})
		if err != nil {
			return err
		}

		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()

		_, err = io.Copy(w, in)

		return err
	})
	if err == nil {
		err = zw.Close()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		os.Remove(target + ".part")

		return err
	}

	return os.Rename(target+".part", target)
}
