package api

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/musicdj"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
)

// The job Analyze Music (music_analysis): listens to the songs that have
// no analysis yet, for the DJ playlists (library_dj.go).

const (
	analyzeMusicJob     = "AnalyzeMusic"
	analyzeMusicRunTime = 29 * time.Minute
	analyzeMusicBatch   = 40
	analyzeMusicWorkers = 2
	analyzeMusicLog     = 1000 // songs between two messages of a run
)

var (
	analyzeMusicMu  sync.Mutex
	analyzeMusicNow atomic.Pointer[musicRun] // nil when no run is on
)

// musicRun counts the songs of a run.
type musicRun struct {
	start        time.Time
	done, failed atomic.Int64
}

// add counts a song and logs every analyzeMusicLog songs.
func (r *musicRun) add(failed bool) {
	if failed {
		r.failed.Add(1)
	} else {
		r.done.Add(1)
	}

	if (r.done.Load()+r.failed.Load())%analyzeMusicLog == 0 {
		r.log("Music analysis running")
	}
}

func (r *musicRun) log(msg string) {
	logger.Logtype("info", 0).
		Int64("songs", r.done.Load()).
		Int64("failed", r.failed.Load()).
		Msg(msg)
}

func init() {
	utils.RegisterGlobalJob(analyzeMusicJob, func(ctx context.Context) error {
		if _, err := tags.ResolveFFmpeg(); err != nil {
			return err
		}

		// Beside the job queue: it has one worker by default, and the first
		// run over a large library takes days.
		go func() {
			if err := analyzeMusic(context.WithoutCancel(ctx)); err != nil {
				logger.Logtype("error", 0).Err(err).Msg("Music analysis")
			}
		}()

		return nil
	})
}

// analyzeMusic analyses songs until none is left or the run time is over.
// It starts at a random song, so that from the first run on the analysed
// songs are a mix of the whole library.
func analyzeMusic(parent context.Context) error {
	general := config.GetSettingsGeneral()
	if !general.MusicAnalysis || !analyzeMusicMu.TryLock() {
		return nil
	}

	defer analyzeMusicMu.Unlock()

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(parent, analyzeMusicRunTime)
	defer cancel()

	last := database.Getdatarow[uint](false, "SELECT COALESCE(max(id), 0) FROM album_files")
	if last == 0 {
		return nil
	}

	run := &musicRun{start: time.Now()}

	analyzeMusicNow.Store(run)
	defer analyzeMusicNow.Store(nil)

	workers := cmp.Or(max(general.MusicAnalysisWorkers, 0), analyzeMusicWorkers)
	songs := make(chan database.TrackToAnalyze)

	var wg sync.WaitGroup

	for range workers {
		wg.Go(func() {
			for song := range songs {
				// An error isn't the song's fault (or the end of the run):
				// again next time.
				if a, err := analyzeTrack(ctx, ffmpeg, &song); err == nil {
					run.add(a.Status == database.TrackFailed)
				}
			}
		})
	}

	start := 1 + rand.N(last)
	limit := analyzeMusicBatch

	for _, part := range [...][2]uint{{start, last}, {1, start - 1}} {
		for from := part[0]; from <= part[1] && ctx.Err() == nil &&
			config.GetSettingsGeneral().MusicAnalysis; {
			batch := database.TracksToAnalyze(&from, &limit)
			for i := range batch {
				if batch[i].ID > part[1] {
					break
				}

				select {
				case songs <- batch[i]:
				case <-ctx.Done():
				}
			}

			if len(batch) < limit {
				break
			}

			from = batch[len(batch)-1].ID + 1
		}
	}

	close(songs)
	wg.Wait()

	if run.done.Load()+run.failed.Load() > 0 {
		run.log("Music analysed")
	}

	return parent.Err()
}

// analyzeTrack analyses a song and stores the result; a file that can't be
// analysed is stored as failed and left alone until it changes. An error
// is one of the moment (the folder isn't reachable, the run ended).
func analyzeTrack(
	ctx context.Context,
	ffmpeg string,
	song *database.TrackToAnalyze,
) (*database.TrackAnalysis, error) {
	if _, err := os.Stat(song.Location); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logger.Logtype("debug", 0).Err(err).Str("file", song.Location).Msg("Music analysis")
		}

		return nil, err
	}

	a := &database.TrackAnalysis{
		FileID: song.ID, FileSize: song.Size, Status: database.TrackFailed,
		Title: song.Title, Artist: song.Artist, MusicKey: musicdj.KeyUnknown,
		// Not NULL for a failed one.
		Profile: make([]byte, 0),
	}

	if tag, err := tags.ReadTags(song.Location); err == nil && tag != nil {
		a.Title = cmp.Or(a.Title, strings.TrimSpace(tag.Title))
		a.Artist = cmp.Or(strings.TrimSpace(tag.Artist), a.Artist)
		a.Genre = strings.TrimSpace(tag.Genre)

		if tag.Year > 1900 && tag.Year < 2200 {
			a.Year = tag.Year
		}
	}

	if a.Title == "" {
		file := path.Base(strings.ReplaceAll(song.Location, "\\", "/"))

		a.Title = subTrackNumberRe.ReplaceAllString(strings.TrimSuffix(file, path.Ext(file)), "")
	}

	// The album's genres too: the same song has better tags on one album
	// than on another.
	genres := musicdj.GenreOf(a.Genre) | musicdj.GenreOf(song.Genres)
	if musicdj.IsChristmas(a.Title) || musicdj.IsChristmas(song.Album) {
		genres |= musicdj.Christmas
	}

	a.Genres = int64(genres)

	sound, err := musicdj.Analyze(ctx, ffmpeg, song.Location, float64(song.Runtime)/1000)

	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()

	case err != nil:
		logger.Logtype("debug", 0).Err(err).Str("file", song.Location).Msg("Music analysis")

	default:
		a.Status = database.TrackAnalyzed
		a.BPM, a.Energy, a.MusicKey, a.Profile = sound.BPM, sound.Energy, sound.Key, sound.Profile[:]
	}

	return a, database.SaveTrackAnalysis(a)
}
