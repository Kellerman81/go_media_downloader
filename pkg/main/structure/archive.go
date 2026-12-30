package structure

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/nwaples/rardecode/v2"
)

var (
	errUnsupportedArchiveFormat = errors.New("unsupported archive format")
	errExtractSizeExceeded      = errors.New("extracted size exceeds limit")

	// extractTimeout bounds a single archive extraction so a hung or malicious
	// archive cannot block the import pipeline indefinitely. Generous enough for
	// legitimate large archives over slow storage.
	extractTimeout = 60 * time.Minute

	// maxStreamExtractBytes caps the output of streaming decompressors
	// (gzip/bzip2/xz) to defend against decompression bombs. Far above any
	// legitimate single decompressed media stream, so no false positives.
	maxStreamExtractBytes int64 = 50 << 30 // 50 GiB
)

// IsArchiveFile checks if a file is a supported archive format.
func IsArchiveFile(filename string) bool {
	// Check for compound extensions like .tar.gz
	for ext := range archiveExtensions {
		if logger.HasSuffixI(filename, ext) {
			return true
		}
	}

	return false
}

// IsMainArchiveFile checks if this is the main archive file to extract for multipart archives.
func IsMainArchiveFile(filename string) bool {
	// For RAR multipart archives (name.part1.rar, name.part01.rar, ...) only the
	// first volume is extracted. ".Part" elsewhere in the name ("Dune.Part.Two.rar")
	// is part of the title, not a volume number.
	if vol, ok := rarVolumeNumber(filename); ok {
		return vol == 1
	}

	// For ZIP multipart archives, look for .z01, .z02, etc. - only extract .zip
	if logger.HasSuffixI(filename, ".zip") && !logger.ContainsI(filename, ".z0") {
		return true
	}

	// For 7z multipart archives (name.7z.001, name.7z.002, ...) only extract the
	// first volume; there is no bare .7z file in a split set.
	if logger.ContainsI(filename, ".7z.") && !logger.HasSuffixI(filename, ".7z") {
		return logger.HasSuffixI(filename, ".7z.001")
	}

	// For generic raw split archives (name.001, name.002, ...) only extract the
	// first part. 7-Zip reads the remaining volumes automatically.
	if ext := filepath.Ext(filename); len(ext) == 4 && isAllDigits(ext[1:]) {
		return logger.HasSuffixI(filename, ".001")
	}

	// For all other formats, extract normally
	return IsArchiveFile(filename)
}

// rarVolumeNumber returns the volume number of a "name.partN.rar" file.
func rarVolumeNumber(filename string) (int, bool) {
	if !logger.HasSuffixI(filename, ".rar") {
		return 0, false
	}

	base := filename[:len(filename)-len(".rar")]

	idx := logger.LastIndexI(base, ".part")
	if idx == -1 || !isAllDigits(base[idx+len(".part"):]) {
		return 0, false
	}

	n, err := strconv.Atoi(base[idx+len(".part"):])

	return n, err == nil
}

// isAllDigits reports whether s is non-empty and contains only ASCII digits.
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}

	for iteration := range len(s) {
		if s[iteration] < '0' || s[iteration] > '9' {
			return false
		}
	}

	return true
}

func compressedTarFlag(filename string) string {
	switch {
	case logger.HasSuffixI(filename, ".tar.gz") || logger.HasSuffixI(filename, ".tgz"):
		return "-xzf"
	case logger.HasSuffixI(filename, ".tar.bz2") || logger.HasSuffixI(filename, ".tbz2"):
		return "-xjf"
	case logger.HasSuffixI(filename, ".tar.xz") || logger.HasSuffixI(filename, ".txz"):
		return "-xJf"
	}

	return ""
}

// getUnpackCommand determines the appropriate unpacking command for a given archive file.
func getUnpackCommand(archivePath, extractPath string) (string, []string, error) {
	generalCfg := config.GetSettingsGeneral()

	tarFlag := compressedTarFlag(archivePath)
	if logger.HasSuffixI(archivePath, ".tar") {
		tarFlag = "-xf"
	}

	if tarFlag != "" {
		if generalCfg.TarPath != "" {
			return generalCfg.TarPath, []string{tarFlag, archivePath, "-C", extractPath}, nil
		}

		if generalCfg.SevenZipPath != "" {
			command, args := sevenZipUnpackCommand(archivePath, extractPath)
			return command, args, nil
		}

		return "tar", []string{tarFlag, archivePath, "-C", extractPath}, nil
	}

	switch {
	case logger.HasSuffixI(archivePath, ".rar"):
		if generalCfg.UnrarPath != "" {
			return generalCfg.UnrarPath, []string{"x", "-o+", archivePath, extractPath}, nil
		}

		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "unrar", []string{"x", "-o+", archivePath, extractPath}, nil

	case logger.HasSuffixI(archivePath, ".zip"):
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		if generalCfg.UnzipPath != "" {
			return generalCfg.UnzipPath, []string{"-o", archivePath, "-d", extractPath}, nil
		}

		return "unzip", []string{"-o", archivePath, "-d", extractPath}, nil

	case logger.HasSuffixI(archivePath, ".7z"):
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "7z", []string{"x", logger.JoinStrings("-o", extractPath), "-y", archivePath}, nil

	case logger.HasSuffixI(archivePath, ".001"):
		// Split archive (name.7z.001 or generic name.001). 7-Zip opens the
		// first volume and reads the remaining parts automatically.
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "7z", []string{"x", logger.JoinStrings("-o", extractPath), "-y", archivePath}, nil

	case logger.HasSuffixI(archivePath, ".gz"):
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "gzip", []string{"-d", "-c", archivePath}, nil

	case logger.HasSuffixI(archivePath, ".bz2"):
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "bzip2", []string{"-d", "-c", archivePath}, nil

	case logger.HasSuffixI(archivePath, ".xz"):
		if generalCfg.SevenZipPath != "" {
			return generalCfg.SevenZipPath, []string{
				"x",
				logger.JoinStrings("-o", extractPath),
				"-y",
				archivePath,
			}, nil
		}

		return "xz", []string{"-d", "-c", archivePath}, nil
	}

	return "", nil, errUnsupportedArchiveFormat
}

// limitedWriter wraps an io.Writer and returns errExtractSizeExceeded once more
// than limit bytes have been written. Used to abort decompression bombs mid-stream.
type limitedWriter struct {
	ctx     context.Context
	w       io.Writer
	limit   int64
	written int64
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if err := lw.ctx.Err(); err != nil {
		return 0, err
	}

	if lw.written+int64(len(p)) > lw.limit {
		return 0, errExtractSizeExceeded
	}

	n, err := lw.w.Write(p)

	lw.written += int64(n)

	return n, err
}

// streamsToStdout reports whether the unpack command emits decompressed data on
// stdout (gzip/bzip2/xz invoked with -c) rather than writing files itself.
func streamsToStdout(args []string) bool {
	return slices.Contains(args, "-c")
}

// extractArchive extracts a single archive file to the specified directory.
func extractArchive(ctx context.Context, archivePath, extractPath string) error {
	archivePath, err := filepath.Abs(archivePath)
	if err != nil {
		return err
	}

	extractPath, err = filepath.Abs(extractPath)
	if err != nil {
		return err
	}

	// Create extraction directory if it doesn't exist
	if err := os.MkdirAll(extractPath, 0o755); err != nil {
		return err
	}

	command, args, err := getUnpackCommand(archivePath, extractPath)
	if err != nil {
		return err
	}

	// Bound the extraction so a hung or malicious archive cannot stall the pipeline.
	ctx, cancel := context.WithTimeout(ctx, extractTimeout)
	defer cancel()

	logger.Logtype("info", 1).
		Str(logger.StrFile, archivePath).
		Msg("Extracting archive")

	szCmd, szArgs := sevenZipUnpackCommand(archivePath, extractPath)
	usingSevenZip := command == szCmd && slices.Equal(args, szArgs)

	var output []byte

	if usingSevenZip {
		output, err = runSevenZipUnpack(ctx, archivePath, extractPath, szCmd, szArgs)
	} else {
		output, err = runUnpack(ctx, archivePath, extractPath, command, args)
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			logger.Logtype("warn", 1).
				Str(logger.StrFile, archivePath).
				Str("missing", command).
				Str("fallback", szCmd).
				Msg("Extractor unavailable, retrying with 7-Zip")

			usingSevenZip = true
			output, err = runSevenZipUnpack(ctx, archivePath, extractPath, szCmd, szArgs)
		}
	}

	// Some 7-Zip installations ship without a RAR codec. Only retry into an
	// empty directory so files from a partial 7-Zip extraction never get mixed in.
	if err != nil && usingSevenZip && ctx.Err() == nil && logger.HasSuffixI(archivePath, ".rar") {
		if entries, readErr := os.ReadDir(extractPath); readErr == nil && len(entries) == 0 {
			rarErr := extractRAR(ctx, archivePath, extractPath)
			if rarErr == nil {
				err = nil
			} else {
				err = errors.Join(err, fmt.Errorf("built-in RAR extraction: %w", rarErr))
			}
		}
	}

	if err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, archivePath).
			Err(err).
			Msg("Archive extraction failed")

		if len(output) > 0 {
			logger.Logtype("debug", 1).
				Str("output", string(output)).
				Msg("Extraction output")
		}

		return err
	}

	logger.Logtype("info", 1).
		Str(logger.StrFile, archivePath).
		Msg("Archive extracted successfully")

	return nil
}

// sevenZipUnpackCommand uses the configured SevenZipPath or "7z" on PATH.
func sevenZipUnpackCommand(archivePath, extractPath string) (string, []string) {
	szCmd := config.GetSettingsGeneral().SevenZipPath
	if szCmd == "" {
		szCmd = "7z"
	}

	return szCmd, []string{"x", logger.JoinStrings("-o", extractPath), "-y", archivePath}
}

func runSevenZipUnpack(
	ctx context.Context,
	archivePath, extractPath, command string,
	args []string,
) ([]byte, error) {
	if compressedTarFlag(archivePath) == "" {
		return runUnpack(ctx, archivePath, extractPath, command, args)
	}

	// 7-Zip extracts one layer per invocation. Keep the intermediate tar
	// outside the output directory so only its members become import candidates.
	tmp, err := os.MkdirTemp(filepath.Dir(extractPath), ".gmd_unpack-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	tarPath := filepath.Join(tmp, "archive.tar")

	out, err := os.Create(tarPath)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, command, "x", "-so", "-y", archivePath)

	cmd.Dir = filepath.Dir(archivePath)

	output, err := runUnpackStream(ctx, cmd, out)
	if err != nil {
		return output, err
	}

	return runUnpack(
		ctx,
		tarPath,
		extractPath,
		command,
		[]string{"x", "-ttar", logger.JoinStrings("-o", extractPath), "-y", tarPath},
	)
}

func extractRAR(ctx context.Context, archivePath, extractPath string) error {
	archive, err := rardecode.OpenReader(archivePath, rardecode.MaxDictionarySize(256<<20))
	if err != nil {
		return err
	}
	defer archive.Close()

	root, err := os.OpenRoot(extractPath)
	if err != nil {
		return err
	}
	defer root.Close()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		entry, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		name := filepath.FromSlash(entry.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("invalid RAR path %q", entry.Name)
		}

		if entry.LinkType != 0 || (!entry.IsDir && !entry.Mode().IsRegular()) {
			continue
		}

		if entry.IsDir {
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}

			continue
		}

		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}

		out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}

		_, err = io.Copy(&limitedWriter{ctx: ctx, w: out, limit: maxStreamExtractBytes}, archive)
		if err := errors.Join(err, out.Close()); err != nil {
			return err
		}

		if entry.ModificationTime.IsZero() {
			continue
		}

		if err := root.Chtimes(
			name,
			entry.ModificationTime,
			entry.ModificationTime,
		); err != nil {
			return err
		}
	}
}

// runUnpack executes one extraction command, handling both directory extractors
// (unzip/unrar/7z/tar) and streaming decompressors (gzip/bzip2/xz) that write the
// payload to stdout. Returns the captured output and the command error.
func runUnpack(
	ctx context.Context,
	archivePath, extractPath, command string,
	args []string,
) ([]byte, error) {
	cmd := exec.CommandContext(ctx, command, args...)

	cmd.Dir = filepath.Dir(archivePath)

	if !streamsToStdout(args) {
		return cmd.CombinedOutput()
	}

	// Streaming decompressors write the decompressed payload to stdout; capture
	// it to a file in extractPath (otherwise nothing is extracted), bounded by
	// maxStreamExtractBytes to defend against decompression bombs.
	outName := strings.TrimSuffix(filepath.Base(archivePath), filepath.Ext(archivePath))
	if outName == "" || outName == filepath.Base(archivePath) {
		outName = logger.JoinStrings(filepath.Base(archivePath), ".out")
	}

	outPath := filepath.Join(extractPath, outName)

	outFile, ferr := os.Create(outPath)
	if ferr != nil {
		return nil, ferr
	}

	output, err := runUnpackStream(ctx, cmd, outFile)
	// Remove the partial output if extraction failed (including bomb abort).
	if err != nil {
		os.Remove(outPath)
	}

	return output, err
}

func runUnpackStream(ctx context.Context, cmd *exec.Cmd, out *os.File) ([]byte, error) {
	var stderr bytes.Buffer

	cmd.Stdout = &limitedWriter{ctx: ctx, w: out, limit: maxStreamExtractBytes}
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stderr.Bytes(), errors.Join(err, out.Close())
}

func legacyUnpackPath(archivePath string) string {
	stem := strings.TrimSuffix(archivePath, filepath.Ext(archivePath))

	stem = logger.TrimSuffixI(stem, ".tar")
	stem = logger.TrimSuffixI(stem, ".part1")
	stem = logger.TrimSuffixI(stem, ".part01")

	return logger.JoinStrings(stem, "_unpack")
}

func legacyUnpackComplete(archivePath, legacyPath string) bool {
	if _, err := os.Lstat(legacyPath); err != nil {
		return false
	}

	if compressedTarFlag(archivePath) != "" {
		entries, err := os.ReadDir(legacyPath)
		if err == nil && len(entries) == 1 && entries[0].Type().IsRegular() &&
			logger.HasSuffixI(entries[0].Name(), ".tar") {
			// Older 7-Zip runs may have extracted only the compression layer.
			return false
		}
	}

	return true
}

// unpackArchivesInFolder scans a folder for archive files and extracts them.
func unpackArchivesInFolder(
	ctx context.Context,
	folder string,
	data *config.MediaDataImportConfig,
) ([]string, error) {
	if !data.EnableUnpacking {
		return nil, nil
	}

	logger.Logtype("info", 1).
		Str(logger.StrPath, folder).
		Msg("Scanning for archives to unpack")

	var archiveFiles, extracted []string

	// Find all archive files in the folder (only main archives for multipart)
	err := filepath.WalkDir(folder, func(fpath string, info fs.DirEntry, errw error) error {
		if errw != nil {
			return errw
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if info.IsDir() {
			return nil
		}

		// Skip files in _unpack directories to avoid recursive unpacking
		if logger.ContainsI(fpath, "_unpack") {
			return nil
		}

		// Only extract main archive files (handles multipart archives correctly)
		if IsMainArchiveFile(info.Name()) {
			archiveFiles = append(archiveFiles, fpath)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	if len(archiveFiles) == 0 {
		return nil, nil
	}

	logger.Logtype("info", 1).
		Str(logger.StrPath, folder).
		Msg("Found archives to extract")

	// Older directories only identify a stem. With multiple matching archives
	// there is no record of which succeeded, so extract each to its own path.
	destinations := make(map[string]struct{}, len(archiveFiles))
	legacyCounts := make(map[string]int, len(archiveFiles))

	archivePaths := archiveFiles
	for archivePathIndex := range archivePaths {
		archivePath := archivePaths[archivePathIndex]

		destinations[logger.JoinStrings(archivePath, "_unpack")] = struct{}{}
		legacyCounts[legacyUnpackPath(archivePath)]++
	}

	items := archiveFiles
	for itemIndex := range items {
		archivePath := items[itemIndex]

		if err := ctx.Err(); err != nil {
			return extracted, err
		}

		extractPath := logger.JoinStrings(archivePath, "_unpack")
		legacyPath := legacyUnpackPath(archivePath)
		_, reserved := destinations[legacyPath]

		if legacyCounts[legacyPath] == 1 && !reserved &&
			legacyUnpackComplete(archivePath, legacyPath) {
			logger.Logtype("info", 1).
				Str(logger.StrFile, archivePath).
				Msg("Archive already extracted, skipping")

			continue
		}

		if _, active := activeUnpacks.LoadOrStore(extractPath, struct{}{}); active {
			continue
		}

		// Reserve the directory before extracting. Only its creator may
		// remove it on failure.
		if err := os.Mkdir(extractPath, 0o755); err != nil {
			activeUnpacks.Delete(extractPath)

			if !errors.Is(err, fs.ErrExist) {
				logger.Logtype("error", 1).
					Str(logger.StrFile, archivePath).
					Err(err).
					Msg("Failed to create archive extraction directory")
			}

			continue
		}

		err := extractArchive(ctx, archivePath, extractPath)
		if err != nil {
			logger.Logtype("error", 1).
				Str(logger.StrFile, archivePath).
				Err(err).
				Msg("Failed to extract archive")

			// Remove the partial extraction so the next run retries instead
			// of treating it as "already extracted" (and organizing half of
			// it) forever.
			if rerr := os.RemoveAll(extractPath); rerr != nil {
				logger.Logtype("error", 1).
					Str(logger.StrPath, extractPath).
					Err(rerr).
					Msg("Failed to remove partial extraction")
			}

			activeUnpacks.Delete(extractPath)

			continue
		}

		activeUnpacks.Delete(extractPath)

		extracted = append(extracted, extractPath)
	}

	return extracted, nil
}

// activeUnpacks holds the <name>_unpack folders an extraction of this
// process is writing into.
var activeUnpacks sync.Map

// unpackActiveWindow is how recently an _unpack folder must have changed to
// count as still being written by another program.
const unpackActiveWindow = time.Minute

// unpackInProgress reports whether an unpack is still being written below
// folder: a <name>_unpack folder (or NZBGet's _unpack) that this process is
// extracting into, or one that changed within unpackActiveWindow and that
// this run did not just finish itself (extracted) - another program, e.g. a
// download client, still unpacking. Such a folder is left for a later run.
// An older _unpack folder, empty or not, is no reason to wait: the folder is
// organized as it is (and goes to no_files when it holds no audio).
func unpackInProgress(folder string, extracted []string) bool {
	active := false

	_ = filepath.WalkDir(folder, func(fpath string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || !logger.HasSuffixI(d.Name(), "_unpack") {
			return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
		}

		if _, ok := activeUnpacks.Load(fpath); ok {
			active = true
			return fs.SkipAll
		}

		if slices.Contains(extracted, fpath) {
			return fs.SkipDir
		}

		if info, infoErr := d.Info(); infoErr == nil &&
			logger.ModifiedWithin(info.ModTime(), unpackActiveWindow) {
			active = true
			return fs.SkipAll
		}

		return nil
	})

	return active
}

// unpackedArchives are the main archives below folder that are unpacked:
// by this run (extracted) or an earlier one (their <archive>_unpack
// folder, or the older <stem>_unpack, is there).
func unpackedArchives(folder string, extracted []string) []string {
	var out []string

	_ = filepath.WalkDir(folder, func(fpath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || logger.ContainsI(fpath, "_unpack") ||
			!IsMainArchiveFile(d.Name()) {
			return nil //nolint:nilerr // an entry that can't be read is skipped; the walk goes on
		}

		unpack := logger.JoinStrings(fpath, "_unpack")
		if slices.Contains(extracted, unpack) || scanner.CheckFileExist(unpack) ||
			legacyUnpackComplete(fpath, legacyUnpackPath(fpath)) {
			out = append(out, fpath)
		}

		return nil
	})

	return out
}

// archiveSetFiles are the files of the archive set main starts: main and
// its volumes next to it (name.r00..., name.partNN.rar, name.z01...,
// name.7z.002..., name.002...).
func archiveSetFiles(main string) []string {
	dir, base := filepath.Split(main)
	lower := strings.ToLower(base)

	var (
		stem   string
		volume func(rest string) bool
	)

	switch {
	case strings.HasSuffix(lower, ".rar"):
		if idx := strings.LastIndex(
			lower,
			".part",
		); idx != -1 &&
			isAllDigits(lower[idx+5:len(lower)-4]) {
			stem = lower[:idx+5]
			volume = func(rest string) bool { return strings.HasSuffix(rest, ".rar") && isAllDigits(rest[:len(rest)-4]) }
		} else {
			stem = lower[:len(lower)-4]
			volume = func(rest string) bool {
				return rest == ".rar" || len(rest) > 2 && rest[:2] == ".r" && isAllDigits(rest[2:])
			}
		}

	case strings.HasSuffix(lower, ".zip"):
		stem = lower[:len(lower)-4]
		volume = func(rest string) bool {
			return rest == ".zip" || len(rest) > 2 && rest[:2] == ".z" && isAllDigits(rest[2:])
		}

	case strings.HasSuffix(lower, ".001"):
		stem = lower[:len(lower)-3]
		volume = isAllDigits

	default:
		return []string{main}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{main}
	}

	var out []string

	for entryIndex := range entries {
		name := strings.ToLower(entries[entryIndex].Name())
		if entries[entryIndex].IsDir() || !strings.HasPrefix(name, stem) {
			continue
		}

		if volume(name[len(stem):]) {
			out = append(out, filepath.Join(dir, entries[entryIndex].Name()))
		}
	}

	if !slices.Contains(out, main) {
		out = append(out, main)
	}

	return out
}

// removeUnpackedArchives deletes the archive sets of archives (unpacked
// ones, see unpackedArchives) once media of folder was imported, and
// cleans the folder up again: the size-based cleanup kept every folder
// whose leftover archives were larger than cleanup_size_mb. The download
// root itself is never cleaned up.
func (s *Organizer) removeUnpackedArchives(folder string, archives []string) {
	removed := 0

	for archiveIndex := range archives {
		files := archiveSetFiles(archives[archiveIndex])
		for fileIndex := range files {
			ok, err := scanner.RemoveFile(files[fileIndex])
			if err != nil {
				logger.Logtype("error", 1).
					Str(logger.StrFile, files[fileIndex]).
					Err(err).
					Msg("unpacked archive not removed")

				continue
			}

			if ok {
				removed++
			}
		}
	}

	if removed == 0 {
		return
	}

	logger.Logtype("info", 1).
		Str(logger.StrPath, folder).
		Int("files", removed).
		Msg("unpacked archives removed after import")

	if filepath.Clean(folder) == filepath.Clean(s.sourcepathCfg.Path) ||
		!scanner.CheckFileExist(folder) {
		return
	}

	if err := s.cleanUpFolder(folder); err != nil && !errors.Is(err, errCleanupFolderNotFound) {
		logger.Logtype("error", 1).Str(logger.StrPath, folder).Err(err).Msg("folder cleanup")
	}
}
