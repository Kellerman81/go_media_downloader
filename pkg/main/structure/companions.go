package structure

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
)

// fileStem returns the file name without directory and extension.
func fileStem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// stemSuffix returns what follows mediaStem in stem ("" or ".en") when stem
// belongs to the media file: identical, or continued after one of seps.
func stemSuffix(stem, mediaStem, seps string) (string, bool) {
	if len(stem) < len(mediaStem) || !strings.EqualFold(stem[:len(mediaStem)], mediaStem) {
		return "", false
	}

	rest := stem[len(mediaStem):]
	if rest != "" && !strings.ContainsRune(seps, rune(rest[0])) {
		return "", false
	}

	return rest, true
}

// companionsOf lists the files next to mediafile that belong to it: an
// extension from exts and the same name, optionally followed by ".something"
// ("Movie.srt", "Movie.en.srt", "Movie.forced.idx").
func companionsOf(mediafile string, exts []string) []string {
	entries, err := os.ReadDir(filepath.Dir(mediafile))
	if err != nil {
		return nil
	}

	stem := fileStem(mediafile)

	var out []string

	for entryIndex := range entries {
		e := entries[entryIndex]
		if e.IsDir() || !logger.SlicesContainsI(exts, filepath.Ext(e.Name())) {
			continue
		}

		path := filepath.Join(filepath.Dir(mediafile), e.Name())
		if path == mediafile {
			continue
		}

		if _, ok := stemSuffix(fileStem(e.Name()), stem, "."); ok {
			out = append(out, path)
		}
	}

	return out
}

// moveCompanionFiles moves the download's subtitle/other files (the source
// path's allowed_other_extensions) next to the imported media file and names
// them after it. A part after the original media name is kept
// ("heat.1080p.en.srt" -> "Heat (1995).en.srt"); a file with another name keeps
// its own name as suffix only when several files share its extension, so a
// lone "Subs/English.srt" or an idx/sub pair still matches the media name.
//
// Movies and books take every such file of their release folder. Series only
// take the episode's own companions, since a season pack holds other episodes,
// and so does a file lying directly in the download root.
func (s *Organizer) moveCompanionFiles(o *Organizerdata) {
	exts := s.sourcepathCfg.AllowedOtherExtensions
	if len(exts) == 0 || o.MediaFile == "" || o.TargetPath == "" || o.Filename == "" {
		return
	}

	mediaStem := fileStem(o.MediaFile)
	mediaDir := filepath.Dir(o.MediaFile)
	wholeFolder := s.Cfgp.IsType != config.MediaTypeSeries && o.Folder != "" &&
		filepath.Clean(o.Folder) != filepath.Clean(s.sourcepathCfg.Path) &&
		strings.HasPrefix(
			logger.JoinStrings(filepath.Clean(mediaDir), string(filepath.Separator)),
			logger.JoinStrings(filepath.Clean(o.Folder), string(filepath.Separator)),
		)

	var files []string

	if wholeFolder {
		_ = filepath.WalkDir(o.Folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || path == o.MediaFile {
				return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
			}

			if !logger.SlicesContainsI(exts, filepath.Ext(path)) {
				return nil
			}

			if s.sourcepathCfg.BlockedLen >= 1 &&
				logger.SlicesContainsPart2I(s.sourcepathCfg.Blocked, path) {
				return nil
			}

			files = append(files, path)

			return nil
		})
	} else {
		entries, _ := os.ReadDir(mediaDir)
		for entryIndex := range entries {
			e := entries[entryIndex]
			path := filepath.Join(mediaDir, e.Name())

			if e.IsDir() || path == o.MediaFile ||
				!logger.SlicesContainsI(exts, filepath.Ext(e.Name())) {
				continue
			}

			if _, ok := stemSuffix(fileStem(e.Name()), mediaStem, "._- "); ok {
				files = append(files, path)
			}
		}
	}

	perExt := make(map[string]int, len(files))
	items := files

	for itemIndex := range items {
		f := items[itemIndex]
		perExt[strings.ToLower(filepath.Ext(f))]++
	}

	opts := scanner.MoveFileOptions{
		UseBufferCopy:  config.GetSettingsGeneral().UseFileBufferCopy,
		Chmod:          s.targetpathCfg.SetChmod,
		ChmodFolder:    s.targetpathCfg.SetChmodFolder,
		MinFreeSpaceGB: s.targetpathCfg.MinFreeSpaceGB,
		UseOther:       true,
		MediaType:      s.Cfgp.IsType,
	}

	// Files named after the video keep what follows its name (only its
	// language and kind when it tells them: ".German.forced" ->
	// ".de.forced"); they are named first, so another file never takes
	// their name.
	suffixes := make([]string, len(files))
	matched := make([]bool, len(files))
	used := make(map[string]bool, len(files))

	for fileIndex := range files {
		suffix, ok := stemSuffix(fileStem(files[fileIndex]), mediaStem, "._- ")
		if !ok {
			continue
		}

		if tags := subtitleTags(suffix); tags != "" {
			suffix = tags
		} else if suffix != "" {
			suffix = logger.JoinStrings(".", strings.TrimLeft(suffix, "._- "))
		}

		suffixes[fileIndex], matched[fileIndex] = suffix, true
		used[strings.ToLower(logger.JoinStrings(suffix, filepath.Ext(files[fileIndex])))] = true
	}

	// Another name gives its language and kind (".de.forced"); without them
	// a file shares the plain name only when it is the only one of its
	// extension, else it keeps its own name, as when its tags are taken.
	for fileIndex := range files {
		if matched[fileIndex] {
			continue
		}

		f := files[fileIndex]
		ext := strings.ToLower(filepath.Ext(f))
		stem := fileStem(f)

		suffix := subtitleTags(stem)
		if suffix == "" && perExt[ext] > 1 ||
			used[strings.ToLower(logger.JoinStrings(suffix, ext))] {
			suffix = logger.JoinStrings(".", stem)
		}

		suffixes[fileIndex] = suffix
		used[strings.ToLower(logger.JoinStrings(suffix, ext))] = true
	}

	for fileIndex := range files {
		f := files[fileIndex]
		suffix := suffixes[fileIndex]

		newpath, err := scanner.MoveFile(
			f,
			s.sourcepathCfg,
			o.TargetPath,
			logger.JoinStrings(o.Filename, suffix),
			opts,
		)
		if err != nil {
			if !errors.Is(err, logger.ErrNotFound) {
				logger.Logtype("error", 1).
					Str(logger.StrFile, f).
					Err(err).
					Msg("companion file move")
			}

			continue
		}

		o.RenamedFiles = append(
			o.RenamedFiles,
			RenameEntry{OldName: filepath.Base(f), NewName: filepath.Base(newpath)},
		)
	}
}

// subtitleKinds are the kinds of subtitles players read from a file name.
var subtitleKinds = map[string]bool{"forced": true, "sdh": true, "hi": true, "cc": true}

// subtitleTags is the language and kind a subtitle's own name tells, as a
// name suffix (".de.forced" for "movie.2021.german.bdrip.x264-grp-forced",
// "" for none). Language names count anywhere; codes and kinds only in the
// run of tags the name ends with, where "it" or "to" aren't title words.
func subtitleTags(stem string) string {
	words := strings.FieldsFunc(strings.ToLower(stem), func(r rune) bool {
		return strings.ContainsRune("._- []()", r)
	})

	var (
		lang  string
		kinds []string
	)

	end := len(words)

tags:
	for ; end > 0; end-- {
		w := words[end-1]

		switch {
		case subtitleKinds[w]:
			kinds = append(kinds, w)
		case lang == "" && len(w) == 2 && config.LanguageNames[w] != "":
			lang = w
		case lang == "" && config.IsLanguageName(w):
			lang = config.LanguageCode(w)
		default:
			break tags
		}
	}

	for wordIndex := 0; lang == "" && wordIndex < end; wordIndex++ {
		if len(words[wordIndex]) > 3 && config.IsLanguageName(words[wordIndex]) {
			lang = config.LanguageCode(words[wordIndex])
		}
	}

	parts := make([]string, 0, len(kinds)+2)

	parts = append(parts, "")

	if lang != "" {
		parts = append(parts, lang)
	}

	for _, kind := range slices.Backward(kinds) {
		parts = append(parts, kind)
	}

	if len(parts) == 1 {
		return ""
	}

	return logger.JoinStringsSep(parts, ".")
}

// retireOldAlbumFolders finishes replacing an album: once the folders that
// held the retired files contain no audio anymore, their leftovers (cover,
// nfo, cue, subtitles, ...) are moved to the replaced folder (move) or
// deleted, and the emptied folders are removed - disc subfolders and their
// album folder included. Library roots, the new target folder (and its
// parents) and the download folder are never touched.
func (s *Organizer) retireOldAlbumFolders(o *Organizerdata, retired []string, move bool) {
	protected := []string{o.TargetPath, s.targetpathCfg.Path, s.sourcepathCfg.Path, o.Folder}
	if s.targetpathCfg.MoveReplacedTargetPath != "" {
		protected = append(protected, s.targetpathCfg.MoveReplacedTargetPath)
	}

	for _, d := range s.Cfgp.DataMap {
		if d != nil && d.CfgPath != nil {
			protected = append(protected, d.CfgPath.Path)
		}
	}

	sep := string(filepath.Separator)
	isProtected := func(dir string) bool {
		dir = filepath.Clean(dir)
		if dir == "." || dir == sep ||
			(o.TargetPath != "" && strings.HasPrefix(dir, logger.JoinStrings(filepath.Clean(o.TargetPath), sep))) {
			return true
		}

		for protectedIndex := range protected {
			p := protected[protectedIndex]
			if p == "" {
				continue
			}

			// The folder itself, or a parent of it (the album folder above a
			// disc folder of the new target, the artist folder, ...).
			p = filepath.Clean(p)
			if dir == p || strings.HasPrefix(p, logger.JoinStrings(dir, sep)) {
				return true
			}
		}

		return false
	}

	dirs := make(map[string]struct{})

	for retiredIndex := range retired {
		f := retired[retiredIndex]
		dir := filepath.Dir(f)
		// A disc folder's album folder is retired with it.
		if isDiscFolderName(filepath.Base(dir)) {
			dir = filepath.Dir(dir)
		}

		dirs[dir] = struct{}{}
	}

	opts := s.replacedMoveOptions()

	for dir := range dirs {
		if isProtected(dir) || !scanner.CheckFileExist(dir) {
			continue
		}

		var leftovers []string

		hasAudio := false

		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
			}

			if parser_v2.HasExtension(path, parser_v2.AudioExtensions) {
				hasAudio = true
				return fs.SkipAll
			}

			leftovers = append(leftovers, path)

			return nil
		})

		if hasAudio {
			logger.Logtype("info", 1).
				Str(logger.StrPath, dir).
				Msg("old album folder still holds audio files - left in place")

			continue
		}

		items := leftovers
		for itemIndex := range items {
			f := items[itemIndex]

			var err error

			if move {
				rel, _ := filepath.Rel(filepath.Dir(dir), filepath.Dir(f))

				_, err = scanner.MoveFile(
					f,
					nil,
					filepath.Join(s.targetpathCfg.MoveReplacedTargetPath, rel),
					"",
					opts,
				)
			} else {
				_, err = scanner.RemoveFile(f)
			}

			if err != nil {
				logger.Logtype("error", 1).Str(logger.StrFile, f).Err(err).Msg("old album leftover")
			}
		}

		removeEmptyDirs(dir)

		if parent := filepath.Dir(dir); !isProtected(parent) {
			_ = os.Remove(parent) // only succeeds when the artist folder is now empty
		}
	}
}

// removeEmptyDirs removes dir and its subfolders bottom-up as long as they are
// empty; folders that still hold files are kept.
func removeEmptyDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for entryIndex := range entries {
		e := entries[entryIndex]
		if e.IsDir() {
			removeEmptyDirs(filepath.Join(dir, e.Name()))
		}
	}

	_ = os.Remove(dir)
}

// isDiscFolderName reports whether name is a disc/side subfolder ("CD1",
// "Disc 2", "Disk 03").
func isDiscFolderName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	items := []string{"cd", "disc", "disk"}

	for itemIndex := range items {
		p := items[itemIndex]
		if rest, ok := strings.CutPrefix(n, p); ok {
			rest = strings.TrimLeft(rest, " ._-")
			return rest != "" && strings.Trim(rest, "0123456789") == ""
		}
	}

	return false
}
