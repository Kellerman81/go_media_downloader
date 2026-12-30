package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
)

const (
	precacheJob           = "PrecacheMediaFiles"
	precacheEpisodeThumbs = "episode-thumbs"
	precachePhotoFaces    = "photo-faces"
	precacheBatchSize     = 8
	precacheRunTime       = 25 * time.Minute
)

type precacheTask struct {
	key   string
	kind  string
	query string // ends with the cursor and LIMIT placeholders
	// args are the media group or list names, then two slots the batch
	// fills with the cursor and the limit.
	args []any
	lib  *libKind
}

type precacheItem struct {
	ID   uint64 `db:"id"`
	Path string `db:"location"`
}

var precacheProgress struct {
	sync.Mutex
	after map[string]uint64
	next  string
}

// precacheRestarts are the kinds whose cursors the next run sets back to
// the start (the Cache Manager's "Empty and rebuild"). A run holds
// precacheProgress for up to precacheRunTime, so they wait here.
var precacheRestarts struct {
	sync.Mutex
	kinds map[string]bool
}

// precacheSubKinds are the tasks that fill the same folder as a kind.
var precacheSubKinds = map[string]string{
	precacheEpisodeThumbs: config.PrecacheCovers,
	precachePhotoFaces:    config.PrecachePhotos,
}

// restartPrecache makes the next run fill kind's folder from the start.
func restartPrecache(kind string) {
	precacheRestarts.Lock()
	defer precacheRestarts.Unlock()

	if precacheRestarts.kinds == nil {
		precacheRestarts.kinds = make(map[string]bool)
	}

	precacheRestarts.kinds[kind] = true
}

// takePrecacheRestarts returns the kinds to start over and forgets them.
func takePrecacheRestarts() map[string]bool {
	precacheRestarts.Lock()
	defer precacheRestarts.Unlock()

	kinds := precacheRestarts.kinds

	precacheRestarts.kinds = nil

	return kinds
}

// precacheCursors carries the cursors of the tasks over from the last run;
// tasks of the restarted kinds start at the beginning.
func precacheCursors(
	tasks []precacheTask,
	last map[string]uint64,
	restart map[string]bool,
) map[string]uint64 {
	after := make(map[string]uint64, len(tasks))
	for taskIndex := range tasks {
		task := tasks[taskIndex]
		if !restart[cmp.Or(precacheSubKinds[task.kind], task.kind)] {
			after[task.key] = last[task.key]
		}
	}

	return after
}

// precachedKinds are the kinds some media group precaches.
func precachedKinds() map[string]bool {
	kinds := make(map[string]bool)
	tasks := precacheTasks()

	for taskIndex := range tasks {
		task := tasks[taskIndex]

		kinds[cmp.Or(precacheSubKinds[task.kind], task.kind)] = true
	}

	return kinds
}

func init() {
	utils.RegisterGlobalJob(precacheJob, precacheMediaFiles)
}

// precacheTasks expands each selection into queries scoped to that group's
// library lists or scanner group. Only table names from the app enter SQL.
func precacheTasks() []precacheTask {
	var tasks []precacheTask

	groups := config.PrecacheGroups()
	for groupIndex := range groups {
		group := groups[groupIndex]

		var lib *libKind

		for libKindIndex := range libKinds {
			if strings.HasPrefix(group.NamePrefix, libKinds[libKindIndex].Prefix) {
				lib = &libKinds[libKindIndex]
				break
			}
		}

		// The list names are written into each query once here instead of
		// expanding "IN (?)" for every batch.
		listArgs := make([]any, len(group.ListsNames))
		for nameIndex := range group.ListsNames {
			listArgs[nameIndex] = &group.ListsNames[nameIndex]
		}

		inLists := logger.JoinStrings(" IN (?", group.ListsQu, ")")
		add := func(kind, query string, names []any) {
			tasks = append(tasks, precacheTask{
				key:   logger.JoinStrings(group.NamePrefix, "\x00", kind),
				kind:  kind,
				query: query,
				args:  append(slices.Clip(names), nil, nil),
				lib:   lib,
			})
		}
		files := func(columns string) string {
			return logger.JoinStrings(
				"SELECT ",
				columns,
				" FROM ",
				lib.Files,
				" f JOIN ",
				lib.entryTable(),
				" e ON e.id = f.",
				lib.FilesFK,
				" WHERE e.listname",
				inLists,
				" AND f.id > ? ORDER BY f.id LIMIT ?",
			)
		}

		seen := make(map[string]bool)
		kinds := group.Precache

		for kindIndex := range kinds {
			kind := kinds[kindIndex]
			if seen[kind] || !config.CanPrecache(kind, group.IsType) {
				continue
			}

			seen[kind] = true
			switch kind {
			case config.PrecacheGameCover:
				add(
					kind,
					"SELECT id FROM games WHERE media_group = ? COLLATE NOCASE AND cover <> '' AND id > ? ORDER BY id LIMIT ?",
					[]any{&group.Name},
				)

			case config.PrecachePhotos:
				add(
					kind,
					"SELECT id FROM pictures WHERE media_group = ? COLLATE NOCASE AND id > ? ORDER BY id LIMIT ?",
					[]any{&group.Name},
				)
				add(
					precachePhotoFaces,
					"SELECT f.id FROM picture_faces f JOIN pictures p ON p.id = f.picture_id"+
						" WHERE p.media_group = ? COLLATE NOCASE AND f.id > ? ORDER BY f.id LIMIT ?",
					[]any{&group.Name},
				)

			default:
				if lib == nil || len(group.ListsNames) == 0 {
					continue
				}

				switch kind {
				case config.PrecacheCovers:
					column := lib.dbColumn()
					add(kind, logger.JoinStrings(
						"SELECT DISTINCT ",
						column,
						" AS id FROM ",
						lib.entryTable(),
						" WHERE listname",
						inLists,
						" AND ",
						column,
						" > ? ORDER BY id LIMIT ?",
					), listArgs)

					if lib.is(episodic) {
						add(precacheEpisodeThumbs, files("f.id"), listArgs)
					}

				case config.PrecacheKaraoke:
					if config.GetSettingsGeneral().KaraokeSeparationURL != "" {
						add(
							kind,
							files("f.id, COALESCE(f.location, '') AS location"),
							listArgs,
						)
					}

				case config.PrecacheSubtitles, config.PrecacheSprites:
					add(kind, files("f.id, COALESCE(f.location, '') AS location"), listArgs)
				}
			}
		}
	}

	return tasks
}

// precacheMediaFiles warms a batch from each selection in turn, with at
// most one file running at a time. An unfinished pass resumes next run.
func precacheMediaFiles(parent context.Context) error {
	if !precacheProgress.TryLock() {
		return nil
	}

	defer precacheProgress.Unlock()

	tasks := precacheTasks()
	after := precacheCursors(tasks, precacheProgress.after, takePrecacheRestarts())

	precacheProgress.after = after

	index := slices.IndexFunc(
		tasks,
		func(t precacheTask) bool { return t.key == precacheProgress.next },
	)

	index = max(index, 0)

	ctx, cancel := context.WithTimeout(parent, precacheRunTime)

	defer cancel()

	var runErr error

	for len(tasks) > 0 && ctx.Err() == nil {
		done, err := precacheBatch(ctx, tasks[index], after)

		switch {
		case ctx.Err() != nil:
			// Give another selection the first batch next run.
			index++
		case done || err != nil:
			tasks = slices.Delete(tasks, index, index+1)

			if err != nil {
				runErr = errors.Join(runErr, err)
			}

		default:
			index++
		}

		if index == len(tasks) {
			index = 0
		}
	}

	precacheProgress.next = ""
	if len(tasks) != 0 {
		precacheProgress.next = tasks[index].key
	}

	return errors.Join(runErr, parent.Err())
}

func precacheBatch(ctx context.Context, task precacheTask, after map[string]uint64) (bool, error) {
	cursor, limit := after[task.key], precacheBatchSize
	args := task.args

	args[len(args)-2], args[len(args)-1] = &cursor, &limit

	var items []precacheItem

	if err := database.Getdb(false).SelectContext(ctx, &items, task.query, args...); err != nil {
		return false, fmt.Errorf("precache %s: %w", task.key, err)
	}

	values := items
	for valueIndex := range values {
		item := values[valueIndex]

		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		err := precacheFile(ctx, task, item)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		if err != nil && !errors.Is(err, errNoCover) && !errors.Is(err, os.ErrNotExist) {
			logger.Logtype("debug", 0).
				Err(err).
				Str("cache", task.kind).
				Uint64("id", item.ID).
				Msg("Media precache skipped a file")
		}

		after[task.key] = item.ID
	}

	if len(items) < precacheBatchSize {
		delete(after, task.key)

		return true, nil
	}

	return false, nil
}

func precacheFile(ctx context.Context, task precacheTask, item precacheItem) error {
	switch task.kind {
	case config.PrecacheCovers:
		path, err := libraryCoverFile(task.lib.Type, new(item.ID))
		if err == nil && ctx.Err() == nil {
			coverThumb(path)
		}

		return err

	case precacheEpisodeThumbs:
		_, err := episodeThumbFile(new(item.ID))
		return err

	case config.PrecacheGameCover:
		game, err := database.GetGame(new(uint(item.ID)))
		if err != nil || game == nil || game.ID == 0 {
			return err
		}

		_, err = games.CoverThumb(ctx, game)

		return err

	case config.PrecachePhotos:
		pic, err := database.GetPicture(new(uint(item.ID)))
		if err != nil || pic == nil || pic.ID == 0 {
			return err
		}

		_, gridErr := photos.Thumb(ctx, pic, photos.SizeGrid)
		_, viewErr := photos.ScreenFile(ctx, pic)

		return errors.Join(gridErr, viewErr)

	case precachePhotoFaces:
		face, err := database.GetPictureFace(new(uint(item.ID)))
		if err != nil || face == nil || face.ID == 0 {
			return err
		}

		_, err = photos.FaceImage(ctx, face)

		return err

	case config.PrecacheKaraoke:
		if stem := karaokeStemPath(item.Path); stem == "" || fileExists(karaokeAgedMark(stem)) {
			return nil
		}

		stem, _, service := planKaraokeStem(item.Path, true)
		if service != "" {
			return separateKaraoke(ctx, service, item.Path, stem)
		}

	case config.PrecacheSubtitles:
		return precacheSubtitles(ctx, item.Path)
	case config.PrecacheSprites:
		st, err := os.Stat(item.Path)
		if err != nil {
			return err
		}

		out := filepath.Join(spriteCacheDir(), spriteName(item.Path, st.ModTime()))
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			return err
		}

		if claimed, _ := claimSprite(out); claimed {
			return buildSprite(ctx, item.Path, out)
		}
	}

	return nil
}

func precacheSubtitles(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}

	probe, err := probeMedia(ctx, path)

	var tracks []string

	items := probe.SubTracks
	for itemIndex := range items {
		track := items[itemIndex]
		if textSubCodecs[track.Codec] {
			tracks = append(tracks, logger.JoinStrings("0:s:", strconv.Itoa(track.Index)))
		}
	}

	for trackIndex := range tracks {
		track := tracks[trackIndex]
		_, trackErr := subtitleCues(ctx, path, track, tracks)

		err = errors.Join(err, trackErr)
	}

	subs := externalSubs(path)
	for subIndex := range subs {
		sub := subs[subIndex]
		_, subErr := subtitleCues(ctx, sub.Path, "0:s:0", nil)

		err = errors.Join(err, subErr)
	}

	return err
}
