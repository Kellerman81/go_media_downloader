// Package cloudbackup copies new library files to cloud storages with rclone
// ([[backup]] targets): queued from the media groups' file tables, copied
// with their files of the same name, and optionally removed locally later,
// the item then marked don't search and don't upgrade.
package cloudbackup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
)

const (
	queuePerRun  = 500
	uploadPerRun = 200
)

// fileTable is a media type's table of library files, its item table and
// the column between them.
type fileTable struct{ table, parent, fk string }

var fileTables = map[uint]fileTable{
	config.MediaTypeMovie:     {"movie_files", "movies", "movie_id"},
	config.MediaTypeSeries:    {"serie_episode_files", "serie_episodes", "serie_episode_id"},
	config.MediaTypeMusic:     {"album_files", "albums", "album_id"},
	config.MediaTypeAudiobook: {"audiobook_files", "audiobooks", "audiobook_id"},
	config.MediaTypeBook:      {"book_files", "books", "book_id"},
	config.MediaTypeComic:     {"comic_files", "comics", "comic_id"},
}

// Result is what a run did for a target.
type Result struct {
	At                                time.Time
	Queued, Uploaded, Removed, Failed int
	Err                               string
}

var (
	runMu   sync.Mutex
	results sync.Map // target name -> Result
)

// LastResult is the target's last run.
func LastResult(name string) (Result, bool) {
	v, ok := results.Load(name)
	if !ok {
		return Result{}, false
	}

	r, ok := v.(Result)

	return r, ok
}

// RenameTargets moves the records and last runs of renamed targets (old to
// new name).
func RenameTargets(names map[string]string) error {
	if err := database.RenameBackupTargets(names); err != nil {
		return err
	}

	last := make(map[string]any, len(names))

	for from, to := range names {
		if v, ok := results.LoadAndDelete(from); ok {
			last[to] = v
		}
	}

	for name, v := range last {
		results.Store(name, v)
	}

	return nil
}

// Run queues, copies and removes the files of every enabled target. Only
// one run goes at a time; a second call waits for it.
func Run(ctx context.Context) error {
	runMu.Lock()
	defer runMu.Unlock()

	var errs []error

	items := config.GetSettingsBackupAll()
	for itemIndex := range items {
		t := items[itemIndex]
		if !t.Enabled || ctx.Err() != nil {
			continue
		}

		r := runTarget(ctx, &t)
		results.Store(t.Name, r)

		logger.Logtype("info", 0).
			Str("target", t.Name).
			Int("queued", r.Queued).
			Int("uploaded", r.Uploaded).
			Int("removed", r.Removed).
			Int("failed", r.Failed).
			Str("error", r.Err).
			Msg("Backup")

		if r.Err != "" {
			errs = append(errs, fmt.Errorf("%s: %s", t.Name, r.Err))
		}
	}

	return errors.Join(errs...)
}

// groupOf is a target's media group by name with its library roots.
type groupOf struct {
	name  string
	ft    fileTable
	cfgp  *config.MediaTypeConfig
	roots []string
}

func groupsOf(t *config.BackupTargetConfig) []groupOf {
	var out []groupOf

	names := t.MediaGroups
	for nameIndex := range names {
		name := names[nameIndex]
		cfgp := config.GetSettingsMedia(name)

		if cfgp == nil {
			continue
		}

		ft, ok := fileTables[cfgp.IsType]
		if !ok {
			continue
		}

		g := groupOf{name: cfgp.NamePrefix, ft: ft, cfgp: cfgp}

		for dataIndex := range cfgp.Data {
			if p := cfgp.Data[dataIndex].CfgPath; p != nil && p.Path != "" {
				g.roots = append(g.roots, filepath.Clean(p.Path))
			}
		}

		out = append(out, g)
	}

	return out
}

func runTarget(ctx context.Context, t *config.BackupTargetConfig) Result {
	r := Result{At: time.Now()}

	if strings.TrimSpace(t.Remote) == "" {
		r.Err = "no remote"

		return r
	}

	since := database.BackupTargetSince(&t.Name)
	if t.BackupExisting {
		since = ""
	}

	groups := groupsOf(t)
	until := time.Now().AddDate(0, 0, -t.CopyAfterDays)

	for groupIndex2 := range groups {
		g := groups[groupIndex2]
		items := g.roots

		for itemIndex := range items {
			root := items[itemIndex]
			if r.Queued < queuePerRun {
				r.Queued += database.QueueBackupFiles(
					t.Name,
					g.name,
					g.ft.table,
					root,
					since,
					until,
					queuePerRun-r.Queued,
				)
			}
		}
	}

	byName := make(map[string]groupOf)
	for groupIndex := range groups {
		g := groups[groupIndex]

		byName[strings.ToLower(g.name)] = g
	}

	values := database.PendingBackupFiles(&t.Name, new(int(uploadPerRun)))
	for valueIndex := range values {
		f := values[valueIndex]

		if ctx.Err() != nil {
			break
		}

		g, ok := byName[strings.ToLower(f.MediaGroup)]

		fi, err := os.Stat(f.Location)
		if !ok || err != nil {
			// Replaced by an upgrade or deleted before the copy.
			database.DeleteBackupFile(&f.ID)

			continue
		}

		remote, err := upload(ctx, t, g, f.Location)
		if err != nil {
			if ctx.Err() != nil {
				break
			}

			r.Failed++

			database.MarkBackupFailed(&f.ID, new(err.Error()))
			logger.Logtype("warn", 0).
				Err(err).
				Str("target", t.Name).
				Str(logger.StrFile, f.Location).
				Msg("Backup: copy failed")

			continue
		}

		database.MarkBackupUploaded(&f.ID, &remote, new(fi.Size()))

		r.Uploaded++
	}

	if t.RemoveLocal && ctx.Err() == nil {
		// One second of slack: a file copied in this run counts as copied
		// "now" with remove_local_after_days 0.
		before := time.Now().AddDate(0, 0, -t.RemoveLocalAfterDays).Add(time.Second)

		entries := database.BackupFilesToRemove(&t.Name, before, new(int(uploadPerRun)))
		for entryIndex := range entries {
			f := entries[entryIndex]

			if ctx.Err() != nil {
				break
			}

			g, ok := byName[strings.ToLower(f.MediaGroup)]
			if !ok {
				continue
			}

			if err := removeLocal(ctx, t, g, f); err != nil {
				r.Failed++

				database.MarkBackupFailed(&f.ID, new(logger.JoinStrings("remove: ", err.Error())))
				logger.Logtype("warn", 0).
					Err(err).
					Str("target", t.Name).
					Str(logger.StrFile, f.Location).
					Msg("Backup: local file not removed")

				continue
			}

			database.MarkBackupRemoved(&f.ID)

			r.Removed++
		}
	}

	return r
}

// remotePath is where a file of the group goes: the target's remote, the
// group's name, the path below the group's library folder.
func remotePath(t *config.BackupTargetConfig, g groupOf, location string) (string, error) {
	items := g.roots
	for itemIndex := range items {
		root := items[itemIndex]
		rel, err := filepath.Rel(root, location)

		if err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return joinRemote(t.Remote, logger.JoinStrings(g.name, "/", filepath.ToSlash(rel))), nil
		}
	}

	return "", fmt.Errorf("%s isn't below a library folder of %s", location, g.name)
}

func joinRemote(remote, rel string) string {
	remote = strings.TrimSpace(remote)
	if strings.HasSuffix(remote, ":") || strings.HasSuffix(remote, "/") {
		return logger.JoinStrings(remote, rel)
	}

	return logger.JoinStrings(remote, "/", rel)
}

// companions are a file and the files beside it that share its name
// (subtitles, .nfo, lyrics).
func companions(location string) []string {
	out := []string{location}

	dir := filepath.Dir(location)
	stem := logger.JoinStrings(
		strings.TrimSuffix(filepath.Base(location), filepath.Ext(location)),
		".",
	)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}

	for entryIndex := range entries {
		e := entries[entryIndex]
		n := e.Name()

		// "Movie.Extended.mkv" beside "Movie.mkv" is a media file of its
		// own (its own record), not a companion.
		if !e.IsDir() && strings.HasPrefix(n, stem) && n != filepath.Base(location) &&
			!parser_v2.IsVideoExtension(filepath.Ext(n)) && !parser_v2.IsAudioExtension(filepath.Ext(n)) &&
			!parser_v2.IsAudiobookExtension(filepath.Ext(n)) && !parser_v2.IsBookExtension(filepath.Ext(n)) {
			out = append(out, filepath.Join(dir, n))
		}
	}

	return out
}

// upload copies a file and its companions; the remote path of the file.
func upload(
	ctx context.Context,
	t *config.BackupTargetConfig,
	g groupOf,
	location string,
) (string, error) {
	remote, err := remotePath(t, g, location)
	if err != nil {
		return "", err
	}

	remoteDir := remote[:strings.LastIndex(remote, "/")+1]

	items := companions(location)
	for itemIndex := range items {
		if err := copyTo(ctx, t, items[itemIndex], remoteDir); err != nil {
			return "", err
		}
	}

	return remote, nil
}

// copyTo copies one file into the remote folder remoteDir.
func copyTo(ctx context.Context, t *config.BackupTargetConfig, file, remoteDir string) error {
	args := []string{"copyto", file, logger.JoinStrings(remoteDir, filepath.Base(file))}

	if t != nil && t.BwLimit != "" {
		args = append(args, "--bwlimit", t.BwLimit)
	}

	_, err := runRclone(ctx, args...)

	return err
}

// removeLocal deletes a copied file and its companions after checking the
// remote copy, then drops its library record.
func removeLocal(
	ctx context.Context,
	t *config.BackupTargetConfig,
	g groupOf,
	f database.BackupFile,
) error {
	fi, err := os.Stat(f.Location)
	if errors.Is(err, os.ErrNotExist) {
		// Gone already (deleted by hand): only the record goes.
		dropRecord(g, f.Location)

		return nil
	}

	if err != nil {
		// Unreadable for now (e.g. the share is gone): keep the record.
		return err
	}

	size, err := RemoteSize(ctx, f.Remote)
	if err != nil {
		return err
	}

	if size != fi.Size() {
		return fmt.Errorf("remote copy has %d bytes, the file %d", size, fi.Size())
	}

	// A companion may have come after the upload (subtitles are fetched for
	// minutes after an import): only one with a remote copy is removed;
	// a missing or different one is copied first.
	items := companions(f.Location)
	remoteDir := f.Remote[:strings.LastIndex(f.Remote, "/")+1]

	for itemIndex := 1; itemIndex < len(items); itemIndex++ {
		c := items[itemIndex]

		ci, err := os.Stat(c)
		if err != nil {
			continue
		}

		if rs, err := RemoteSize(ctx, logger.JoinStrings(remoteDir, filepath.Base(c))); err == nil &&
			rs == ci.Size() {
			continue
		}

		if err := copyTo(ctx, t, c, remoteDir); err != nil {
			return fmt.Errorf("companion %s: %w", filepath.Base(c), err)
		}
	}

	for itemIndex := range items {
		c := items[itemIndex]
		if err := os.Remove(c); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	dropRecord(g, f.Location)

	return nil
}

func dropRecord(g groupOf, location string) {
	if gen := config.GetSettingsGeneral(); gen != nil && gen.UseFileCache {
		database.SlicesCacheContainsDelete(
			mtstrings.GetStringsMap(g.cfgp.IsType, logger.CacheFiles),
			location,
		)
	}

	database.DropLibraryFile(g.ft.table, g.ft.parent, g.ft.fk, new(location))
}

// RemoteSize is the size of a remote file.
func RemoteSize(ctx context.Context, remote string) (int64, error) {
	out, err := runRclone(ctx, "lsjson", "--stat", remote)
	if err != nil {
		return 0, err
	}

	var v struct {
		Size  int64 `json:"Size"`
		IsDir bool  `json:"IsDir"`
	}

	if err := json.Unmarshal(out, &v); err != nil {
		return 0, err
	}

	if v.IsDir {
		return 0, errors.New("remote is a folder")
	}

	return v.Size, nil
}

// Test checks a target's remote: rclone can create and list it.
func Test(ctx context.Context, remote string) error {
	if strings.TrimSpace(remote) == "" {
		return errors.New("no remote")
	}

	if _, err := runRclone(ctx, "mkdir", remote); err != nil {
		return err
	}

	_, err := runRclone(ctx, "lsjson", "--max-depth", "1", remote)

	return err
}

// Executable is the rclone program (rclone_path, else PATH).
func Executable() string {
	if g := config.GetSettingsGeneral(); g != nil && strings.TrimSpace(g.RclonePath) != "" {
		return g.RclonePath
	}

	return "rclone"
}

// runRclone runs rclone with the config file (ConfigFile); the output, or
// an error with rclone's last message line. A variable for the tests.
var runRclone = func(ctx context.Context, args ...string) ([]byte, error) {
	if file := ConfigFile(); file != "" {
		return runRcloneNamed(ctx, args[0], append([]string{"--config", file}, args...)...)
	}

	return runRcloneNamed(ctx, args[0], args...)
}

// runRcloneArgs runs rclone without a config file (questions about rclone
// itself).
func runRcloneArgs(ctx context.Context, args ...string) ([]byte, error) {
	return runRcloneNamed(ctx, args[0], args...)
}

func runRcloneNamed(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stderr strings.Builder

	cmd := exec.CommandContext(ctx, Executable(), args...)

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}

		return nil, fmt.Errorf("rclone %s: %w: %s", name, err, msg)
	}

	return out, nil
}
