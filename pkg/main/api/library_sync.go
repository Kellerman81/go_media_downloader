package api

import (
	"context"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/trakt"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
)

// The watched state of one account (watched_sync_user) is synced with a
// Plex server (as plex_token's account), a Jellyfin or Emby server (as
// watched_sync_jellyfin_user, watched_sync_emby_user) and Trakt (the authorized account), each in
// the direction configured (watched_sync_*_direction): both, import (to
// the app) or export (from the app). What is watched on one side becomes
// watched on the other; unwatching isn't passed on. Where the server stopped in a
// film is taken over when the account has no history of it. Movies match
// by IMDb or TMDB ID, episodes by their series' TVDB or IMDb ID with season
// and episode number.

const watchedSyncJob = "SyncWatchedState"

func init() {
	utils.RegisterGlobalJob(watchedSyncJob, func(ctx context.Context) error {
		syncWatchedState(ctx)

		return nil
	})
}

// syncItem is a movie or episode of a media server with its state.
type syncItem struct {
	Key             string // the server's ID of it
	Episode         bool
	Imdb            string // the movie's, or the series' of an episode
	Tmdb, Tvdb      int    // the same
	Season, Number  int    // of an episode
	Watched         bool
	Position, Total float64 // seconds; Position > 0: stopped there
}

// syncKeys are the keys an item matches by.
func syncKeys(episode bool, imdb string, tmdb, tvdb, season, number int) []string {
	var keys []string

	suffix := ""
	if episode {
		suffix = ":" + strconv.Itoa(season) + ":" + strconv.Itoa(number)
	}

	if strings.HasPrefix(imdb, "tt") {
		keys = append(keys, "imdb:"+imdb+suffix)
	}

	if tmdb > 0 && !episode {
		keys = append(keys, "tmdb:"+strconv.Itoa(tmdb))
	}

	if tvdb > 0 && episode {
		keys = append(keys, "tvdb:"+strconv.Itoa(tvdb)+suffix)
	}

	return keys
}

// syncLocal is a movie or episode of the library: its entry (movies or
// serie_episodes row) and first file.
type syncLocal struct {
	Entry   uint64  `db:"entry"`
	File    uint    `db:"file"`
	Imdb    string  `db:"imdb"`
	Tmdb    int     `db:"tmdb"`
	Tvdb    int     `db:"tvdb"`
	Season  int     `db:"season"`
	Number  int     `db:"number"`
	Watched bool    `db:"watched"`
	Started bool    `db:"started"`
	Runtime float64 `db:"runtime"`
	Episode bool    `db:"-"`
}

// syncLocals loads the account's movies or episodes with files and its
// state of them.
func syncLocals(user string, groups []libGroup, episode bool) []syncLocal {
	w := strconv.FormatFloat(database.Watched, 'f', 2, 64)

	if !episode {
		cond, args := groupsCond(groupsOfType(groups, "movie"), "e")

		return database.StructscanT[syncLocal](
			false,
			1024,
			`SELECT e.id AS entry, min(f.id) AS file, COALESCE(d.imdb_id, '') AS imdb,
			COALESCE(d.moviedb_id, 0) AS tmdb, 0 AS tvdb, 0 AS season, 0 AS number,
			EXISTS (SELECT 1 FROM play_history h INNER JOIN movie_files hf ON hf.id = h.file_id WHERE hf.movie_id = e.id
				AND h.username = ? AND h.kind = 'movie' AND h.completion >= `+w+`) AS watched,
			EXISTS (SELECT 1 FROM play_history h INNER JOIN movie_files hf ON hf.id = h.file_id WHERE hf.movie_id = e.id
				AND h.username = ? AND h.kind = 'movie') AS started, COALESCE(max(f.runtime_seconds), 0) AS runtime
			FROM movie_files f INNER JOIN movies e ON e.id = f.movie_id INNER JOIN dbmovies d ON d.id = e.dbmovie_id
			WHERE `+cond+` GROUP BY e.id`,
			append([]any{user, user}, args...)...)
	}

	cond, args := groupsCond(groupsOfType(groups, "series"), "s")

	return database.StructscanT[syncLocal](
		false,
		4096,
		`SELECT se.id AS entry, min(f.id) AS file, COALESCE(d.imdb_id, '') AS imdb, 0 AS tmdb,
		COALESCE(d.thetvdb_id, 0) AS tvdb, CAST(COALESCE(de.season, '0') AS INTEGER) AS season,
		CAST(COALESCE(de.episode, '0') AS INTEGER) AS number,
		EXISTS (SELECT 1 FROM play_history h INNER JOIN serie_episode_files hf ON hf.id = h.file_id WHERE hf.serie_episode_id = se.id
			AND h.username = ? AND h.kind = 'episode' AND h.completion >= `+w+`) AS watched,
		EXISTS (SELECT 1 FROM play_history h INNER JOIN serie_episode_files hf ON hf.id = h.file_id WHERE hf.serie_episode_id = se.id
			AND h.username = ? AND h.kind = 'episode') AS started, COALESCE(max(f.runtime_seconds), 0) AS runtime
		FROM serie_episode_files f INNER JOIN serie_episodes se ON se.id = f.serie_episode_id
		INNER JOIN series s ON s.id = se.serie_id INNER JOIN dbseries d ON d.id = s.dbserie_id
		INNER JOIN dbserie_episodes de ON de.id = se.dbserie_episode_id
		WHERE `+cond+` GROUP BY se.id`,
		append([]any{user, user}, args...)...)
}

func groupsOfType(groups []libGroup, typ string) []libGroup {
	var out []libGroup

	for _, g := range groups {
		if g.Kind.Type == typ {
			out = append(out, g)
		}
	}

	return out
}

// syncDir is which way a sync goes: in (the other side to the app), out
// (the app to the other side).
type syncDir struct{ in, out bool }

// syncDirOf reads a watched_sync_*_direction: both (the default), import,
// export or off.
func syncDirOf(s string) syncDir {
	switch s {
	case "import":
		return syncDir{in: true}
	case "export":
		return syncDir{out: true}
	case "off":
		return syncDir{}
	}

	return syncDir{in: true, out: true}
}

// syncWatched merges the other side's state with the account's, in the
// directions of dir: watched there becomes watched here (in) and the other
// way (out, mark on a server), a position there is taken over when the
// account has no history (in). missing, when set (Trakt, which lists only
// what was watched), gets the account's watched items the other side
// doesn't list (out). It returns how many items were marked here and
// there.
func syncWatched(ctx context.Context, user string, groups []libGroup, items []syncItem, dir syncDir,
	mark func(context.Context, string) error, missing func([]*syncLocal) (int, error),
) (int, int) {
	locals := make(map[string]*syncLocal)

	var all []*syncLocal

	for _, episode := range []bool{false, true} {
		rows := syncLocals(user, groups, episode)
		for i := range rows {
			r := &rows[i]

			r.Episode = episode
			all = append(all, r)

			for _, k := range syncKeys(episode, r.Imdb, r.Tmdb, r.Tvdb, r.Season, r.Number) {
				locals[k] = r
			}
		}
	}

	imported, exported := 0, 0
	seen := make(map[*syncLocal]bool)

	for _, it := range items {
		if ctx.Err() != nil {
			break
		}

		var l *syncLocal

		for _, k := range syncKeys(it.Episode, it.Imdb, it.Tmdb, it.Tvdb, it.Season, it.Number) {
			if l = locals[k]; l != nil {
				break
			}
		}

		if l == nil || seen[l] {
			continue
		}

		seen[l] = true

		kind, table, column := "movie", "movie_files", "movie_id"
		if it.Episode {
			kind, table, column = "episode", "serie_episode_files", "serie_episode_id"
		}

		switch {
		case it.Watched && !l.Watched:
			if dir.in &&
				database.SetEntryWatched(user, kind, table, column, &l.Entry, true) == nil {
				imported++
			}

		case l.Watched && !it.Watched:
			if !dir.out || mark == nil {
				continue
			}

			if err := mark(ctx, it.Key); err == nil {
				exported++
			} else {
				logger.Logtype("debug", 0).
					Err(err).
					Str("item", it.Key).
					Msg("Watched sync: not marked on the server")
			}

		case dir.in && !l.Started && it.Position > 0:
			total := it.Total
			if total <= 0 {
				total = l.Runtime
			}

			if total > 0 &&
				database.ImportPlayPosition(user, kind, &l.File, it.Position, total) == nil {
				imported++
			}
		}
	}

	if dir.out && missing != nil && ctx.Err() == nil {
		var send []*syncLocal

		for _, l := range all {
			if l.Watched && !seen[l] {
				send = append(send, l)
			}
		}

		if len(send) > 0 {
			n, err := missing(send)
			if err != nil {
				logger.Logtype("warn", 0).
					Err(err).
					Msg("Watched sync: not all marked on the other side")
			}

			exported += n
		}
	}

	return imported, exported
}

// syncWatchedState runs the sync with the configured servers.
func syncWatchedState(ctx context.Context) {
	g := config.GetSettingsGeneral()

	user := strings.TrimSpace(g.WatchedSyncUser)
	if user == "" {
		return
	}

	acc := adminAccess
	if !strings.EqualFold(user, DefaultUsername) {
		u, err := database.GetUserByName(&user)
		if err != nil || u.ID == 0 {
			logger.Logtype("warn", 0).Str("user", user).Msg("Watched sync: unknown account")

			return
		}

		acc = accessOfUser(u)
	}

	groups := groupsOf(acc, "movie", "series")

	if d := syncDirOf(
		g.WatchedSyncPlexDirection,
	); g.WatchedSyncPlex && g.PlexServerURL != "" && g.PlexToken != "" &&
		providers.GetPlex() != nil {
		items, err := plexSyncItems(ctx, g.PlexServerURL, g.PlexToken)
		if err != nil {
			logger.Logtype("warn", 0).Err(err).Msg("Watched sync: Plex not read")
		} else {
			in, out := syncWatched(
				ctx,
				accName(acc),
				groups,
				items,
				d,
				func(ctx context.Context, key string) error {
					return providers.GetPlex().Scrobble(ctx, g.PlexServerURL, g.PlexToken, key)
				},
				nil,
			)
			logger.Logtype("info", 0).
				Int("from_plex", in).
				Int("to_plex", out).
				Msg("Watched sync with Plex")
		}
	}

	// Emby's API is Jellyfin's: the same sync with the Emby server.
	syncWatchedJellyfin(ctx, accName(acc), groups, "Jellyfin", g.JellyfinServerURL, g.JellyfinToken,
		g.WatchedSyncJellyfinUser, g.WatchedSyncJellyfinDirection)
	syncWatchedJellyfin(ctx, accName(acc), groups, "Emby", g.EmbyServerURL, g.EmbyToken,
		g.WatchedSyncEmbyUser, g.WatchedSyncEmbyDirection)

	if d := syncDirOf(g.WatchedSyncTraktDirection); d.in || d.out {
		syncWatchedTrakt(ctx, accName(acc), groups, d)
	}
}

// syncWatchedJellyfin syncs with a user of a Jellyfin or Emby server.
func syncWatchedJellyfin(
	ctx context.Context,
	user string,
	groups []libGroup,
	name, server, token, serverUser, dir string,
) {
	su := strings.TrimSpace(serverUser)
	if su == "" || server == "" || token == "" || providers.GetJellyfin() == nil {
		return
	}

	items, err := jellyfinSyncItems(ctx, server, token, su)
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str("server", name).Msg("Watched sync: server not read")

		return
	}

	in, out := syncWatched(ctx, user, groups, items, syncDirOf(dir),
		func(ctx context.Context, key string) error {
			return providers.GetJellyfin().MarkPlayed(ctx, server, token, su, key)
		},
		nil,
	)

	logger.Logtype("info", 0).
		Str("server", name).
		Int("in", in).
		Int("out", out).
		Msg("Watched sync with " + name)
}

// syncWatchedTrakt syncs with the authorized Trakt account: its history in,
// the account's watched movies and episodes out (by IMDb, TMDB, TVDB ID).
func syncWatchedTrakt(ctx context.Context, user string, groups []libGroup, d syncDir) {
	tp := providers.GetTrakt()
	if tp == nil || tp.GetCurrentToken() == nil {
		logger.Logtype("warn", 0).
			Msg("Watched sync: Trakt isn't authorized (Configuration, Trakt authorization)")

		return
	}

	watched, err := tp.GetWatched(ctx)
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Msg("Watched sync: Trakt not read")

		return
	}

	items := make([]syncItem, 0, len(watched))
	for _, w := range watched {
		items = append(
			items,
			syncItem{
				Episode: w.Episode,
				Imdb:    w.IMDB,
				Tmdb:    w.TMDB,
				Tvdb:    w.TVDB,
				Season:  w.Season,
				Number:  w.Number,
				Watched: true,
			},
		)
	}

	in, out := syncWatched(ctx, user, groups, items, d, nil, func(ls []*syncLocal) (int, error) {
		return tp.AddToHistory(ctx, traktHistoryOf(ls))
	})
	logger.Logtype("info", 0).
		Int("from_trakt", in).
		Int("to_trakt", out).
		Msg("Watched sync with Trakt")
}

// traktHistoryOf are the account's watched items as Trakt history entries:
// those with an ID Trakt can find them by.
func traktHistoryOf(ls []*syncLocal) []trakt.WatchedItem {
	out := make([]trakt.WatchedItem, 0, len(ls))

	for _, l := range ls {
		if !strings.HasPrefix(l.Imdb, "tt") && l.Tmdb == 0 && l.Tvdb == 0 {
			continue
		}

		out = append(
			out,
			trakt.WatchedItem{
				Episode: l.Episode,
				IMDB:    l.Imdb,
				TMDB:    l.Tmdb,
				TVDB:    l.Tvdb,
				Season:  l.Season,
				Number:  l.Number,
			},
		)
	}

	return out
}

// plexSyncItems reads the movies and episodes of a Plex server.
func plexSyncItems(ctx context.Context, serverURL, token string) ([]syncItem, error) {
	p := providers.GetPlex()

	movies, err := p.LibraryItems(ctx, serverURL, token, "movie")
	if err != nil {
		return nil, err
	}

	shows, err := p.LibraryItems(ctx, serverURL, token, "show")
	if err != nil {
		return nil, err
	}

	episodes, err := p.AllEpisodes(ctx, serverURL, token)
	if err != nil {
		return nil, err
	}

	out := make([]syncItem, 0, len(movies)+len(episodes))
	for i := range movies {
		out = append(out, plexSyncItem(&movies[i], nil))
	}

	byKey := make(map[string]*plex.LibraryItem, len(shows))
	for i := range shows {
		byKey[shows[i].RatingKey] = &shows[i]
	}

	for i := range episodes {
		if show := byKey[episodes[i].GrandparentRatingKey]; show != nil {
			out = append(out, plexSyncItem(&episodes[i], show))
		}
	}

	return out, nil
}

func plexSyncItem(it *plex.LibraryItem, show *plex.LibraryItem) syncItem {
	s := syncItem{
		Key:      it.RatingKey,
		Watched:  it.ViewCount > 0,
		Position: float64(it.ViewOffset) / 1000,
		Total:    float64(it.Duration) / 1000,
		Imdb:     it.IMDbID(),
		Tmdb:     it.TMDbID(),
	}

	if show != nil {
		s.Episode, s.Season, s.Number = true, it.ParentIndex, it.Index
		s.Imdb, s.Tvdb, s.Tmdb = show.IMDbID(), show.TVDbID(), 0
	}

	return s
}

// jellyfinSyncItems reads the movies and episodes of a Jellyfin server as
// a user sees them.
func jellyfinSyncItems(
	ctx context.Context,
	serverURL, apiKey, username string,
) ([]syncItem, error) {
	p := providers.GetJellyfin()

	var out []syncItem

	movies, err := p.UserItems(ctx, serverURL, apiKey, username, "Movie")
	if err != nil {
		return nil, err
	}

	for i := range movies {
		out = append(out, jellyfinSyncItem(&movies[i], nil))
	}

	series, err := p.UserItems(ctx, serverURL, apiKey, username, "Series")
	if err != nil {
		return nil, err
	}

	byID := make(map[string]*jellyfin.LibraryItem, len(series))
	for i := range series {
		byID[series[i].Id] = &series[i]
	}

	episodes, err := p.UserItems(ctx, serverURL, apiKey, username, "Episode")
	if err != nil {
		return nil, err
	}

	for i := range episodes {
		if s := byID[episodes[i].SeriesID]; s != nil {
			out = append(out, jellyfinSyncItem(&episodes[i], s))
		}
	}

	return out, nil
}

func jellyfinSyncItem(it *jellyfin.LibraryItem, series *jellyfin.LibraryItem) syncItem {
	ids := it.ProviderIds
	if series != nil {
		ids = series.ProviderIds
	}

	providerID := func(name string) string {
		for k, v := range ids {
			if strings.EqualFold(k, name) {
				return v
			}
		}

		return ""
	}

	tmdb, _ := strconv.Atoi(providerID("Tmdb"))
	tvdb, _ := strconv.Atoi(providerID("Tvdb"))

	s := syncItem{
		Key:      it.Id,
		Watched:  it.UserData.Played,
		Position: float64(it.UserData.PlaybackPositionTicks) / 1e7,
		Total:    float64(it.RunTimeTicks) / 1e7,
		Imdb:     providerID("Imdb"),
		Tmdb:     tmdb,
	}

	if series != nil {
		s.Episode, s.Season, s.Number, s.Tvdb, s.Tmdb = true, it.ParentIndexNumber, it.IndexNumber, tvdb, 0
	}

	return s
}
