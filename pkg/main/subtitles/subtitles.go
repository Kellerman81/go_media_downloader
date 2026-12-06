// Package subtitles downloads missing subtitles of imported movies and
// episodes from OpenSubtitles.com (subtitle_languages of a media group).
package subtitles

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// one runs the fetches one after another (the API's rate limit).
var one sync.Mutex

// AfterImport fetches, in the background, the subtitles of the group's
// subtitle_languages an imported movie or episode file lacks.
func AfterImport(cfgp *config.MediaTypeConfig, m *database.ParseInfo, path string) {
	if cfgp == nil || len(cfgp.SubtitleLanguages) == 0 || providers.GetOpenSubtitles() == nil ||
		(cfgp.IsType != config.MediaTypeMovie && cfgp.IsType != config.MediaTypeSeries) {
		return
	}

	q, ok := queryOf(cfgp.IsType, m)
	if !ok {
		return
	}

	langs := slices.Clone(cfgp.SubtitleLanguages)

	go func() {
		one.Lock()
		defer one.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		n, err := Fetch(ctx, providers.GetOpenSubtitles(), path, q, langs)
		if err != nil {
			logger.Logtype("warn", 0).Err(err).Str(logger.StrFile, path).Msg("subtitles")
		} else if n > 0 {
			logger.Logtype("info", 0).
				Str(logger.StrFile, path).
				Int("count", n).
				Msg("subtitles downloaded")
		}
	}()
}

// queryOf is the search of a movie (its IMDb id) or an episode (its
// series' IMDb id, season and episode).
func queryOf(isType uint, m *database.ParseInfo) (opensubtitles.Query, bool) {
	var q opensubtitles.Query

	if isType == config.MediaTypeMovie {
		q.ImdbID = database.Getdatarow[string](
			false,
			"select coalesce(imdb_id, '') from dbmovies where id = ?",
			&m.DbmovieID,
		)

		return q, q.ImdbID != ""
	}

	epID := m.DbserieEpisodeID
	if epID == 0 && len(m.Episodes) > 0 {
		epID = m.Episodes[0].Num2
	}

	q.ParentImdbID = database.Getdatarow[string](
		false,
		"select coalesce(imdb_id, '') from dbseries where id = ?",
		&m.DbserieID,
	)

	var season, episode string

	database.GetdatarowArgs(
		"select coalesce(season, ''), coalesce(episode, '') from dbserie_episodes where id = ?",
		&epID,
		&season,
		&episode,
	)

	q.Season, q.Episode = logger.StringToInt(season), logger.StringToInt(episode)

	return q, q.ParentImdbID != "" && q.Season > 0 && q.Episode > 0
}

// searcher is the part of the client Fetch uses.
type searcher interface {
	Search(ctx context.Context, q opensubtitles.Query) ([]opensubtitles.Subtitle, error)
	Download(ctx context.Context, fileID int) ([]byte, error)
}

// Fetch downloads, for each language without a subtitle beside the video,
// the best one (timed for this file by its hash, then not for the hearing
// impaired, then the most downloaded) as NAME.LANGUAGE.srt; it returns how
// many it saved.
func Fetch(
	ctx context.Context,
	c searcher,
	video string,
	q opensubtitles.Query,
	langs []string,
) (int, error) {
	var missing []string

	for _, l := range langs {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" && !hasSubtitle(video, l) {
			missing = append(missing, l)
		}
	}

	if len(missing) == 0 || c == nil {
		return 0, nil
	}

	q.Languages = missing
	q.MovieHash, _ = Hash(video)

	subs, err := c.Search(ctx, q)
	if err != nil {
		return 0, err
	}

	saved := 0

	for _, l := range missing {
		best := pick(subs, l)
		if best == nil {
			continue
		}

		data, err := c.Download(ctx, best.FileID)
		if err != nil {
			return saved, err
		}

		target := strings.TrimSuffix(video, filepath.Ext(video)) + "." + l + ".srt"
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return saved, err
		}

		saved++
	}

	return saved, nil
}

// pick is the best subtitle of a language (nil none).
func pick(subs []opensubtitles.Subtitle, lang string) *opensubtitles.Subtitle {
	var best *opensubtitles.Subtitle

	better := func(a, b *opensubtitles.Subtitle) bool {
		if a.HashMatch != b.HashMatch {
			return a.HashMatch
		}

		if a.HearingImpaired != b.HearingImpaired {
			return !a.HearingImpaired
		}

		return a.Downloads > b.Downloads
	}

	for i := range subs {
		if subs[i].Language != lang && !strings.HasPrefix(subs[i].Language, lang+"-") {
			continue
		}

		if best == nil || better(&subs[i], best) {
			best = &subs[i]
		}
	}

	return best
}

// subtitleExts are the subtitle files that count as present.
var subtitleExts = []string{".srt", ".ass", ".ssa", ".sub", ".vtt"}

// hasSubtitle reports whether a subtitle of the language is beside the
// video (NAME.LANGUAGE.EXT, also NAME.LANGUAGE.forced.EXT and the like).
func hasSubtitle(video, lang string) bool {
	base := strings.TrimSuffix(video, filepath.Ext(video))

	matches, _ := filepath.Glob(globEscape(base) + "." + lang + "*")
	for _, f := range matches {
		if slices.Contains(subtitleExts, strings.ToLower(filepath.Ext(f))) {
			return true
		}
	}

	return false
}

// globEscape quotes the glob characters of a file name.
func globEscape(s string) string {
	return strings.NewReplacer(`[`, `\[`, `*`, `\*`, `?`, `\?`).Replace(s)
}

// Hash is the OpenSubtitles hash of a file: its size plus the 64-bit words
// of its first and last 64 KB.
func Hash(path string) (string, error) {
	const chunk = 64 << 10

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return "", err
	}

	if st.Size() < chunk*2 {
		return "", fmt.Errorf("%s is too small to hash", path)
	}

	h := uint64(st.Size()) //nolint:gosec // a file size

	buf := make([]byte, chunk)

	for _, off := range []int64{0, st.Size() - chunk} {
		if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
			return "", err
		}

		for i := 0; i < chunk; i += 8 {
			h += binary.LittleEndian.Uint64(buf[i:])
		}
	}

	return fmt.Sprintf("%016x", h), nil
}
