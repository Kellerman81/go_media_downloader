package utils

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Lists that read another service's list (tmdblist, tmdbshowlist,
// traktpublicmovielist, traktpublicshowlist, plexwatchlist,
// jellyfinwatchlist) sync their media list with it in the direction of
// list_sync: import (that list's titles into the media list, as before),
// export (the media list's titles into that list) or both. Exports write as
// the authorized TMDB or Trakt account; Plex and Jellyfin only take titles
// their server has. Removals aren't passed on.

// errTMDBNotAuthorized: exporting needs the TMDB account's authorization.
var errTMDBNotAuthorized = errors.New("TMDB isn't authorized (TMDB Authenticate)")

// tmdbSeriesIDs caches the TMDB IDs of series by TVDB ID.
var tmdbSeriesIDs sync.Map // TVDB ID -> TMDB ID (0: not found)

// listSync runs a list in its sync direction: imp reads the other list into
// the media list, exp adds the media list's titles to the other list (how
// many); service names it in the log.
func (d *feedResults) listSync(
	cfglist *config.MediaListsConfig,
	service string,
	imp func() error,
	exp func(context.Context) (int, error),
) error {
	mode := cfglist.CfgList.ListSync

	var err error

	if mode != "export" {
		err = imp()
	}

	if mode == "export" || mode == "both" {
		n, xerr := exp(context.Background())
		if xerr != nil {
			logger.Logtype("warn", 0).
				Err(xerr).
				Str(logger.StrListname, cfglist.Name).
				Msg(logger.JoinStrings(service, " list export"))

			err = errors.Join(err, xerr)
		} else if n > 0 {
			logger.Logtype("info", 0).
				Int("added", n).
				Str(logger.StrListname, cfglist.Name).
				Msg(logger.JoinStrings(service, " list export"))
		}
	}

	return err
}

// mediaListIDs are the IMDb IDs of a media list's movies and the TVDB IDs
// of its series.
func mediaListIDs(listname *string) ([]string, []int) {
	imdb := database.GetrowsN[string](
		false,
		256,
		"select distinct d.imdb_id from movies m inner join dbmovies d on d.id = m.dbmovie_id "+
			"where m.listname = ? COLLATE NOCASE and d.imdb_id like 'tt%'",
		listname,
	)
	tvdb := database.GetrowsN[int](
		false,
		256,
		"select distinct d.thetvdb_id from series s inner join dbseries d on d.id = s.dbserie_id "+
			"where s.listname = ? COLLATE NOCASE and d.thetvdb_id > 0",
		listname,
	)

	return imdb, tvdb
}

// exportTraktList adds the media list's movies or series the Trakt list
// (trakt_username's trakt_list_name, or the watchlist) lacks, as the
// authorized account.
func exportTraktList(
	ctx context.Context,
	cfglist *config.MediaListsConfig,
	series bool,
) (int, error) {
	tp := providers.GetTrakt()
	if tp == nil || tp.GetCurrentToken() == nil {
		return 0, errors.New("trakt isn't authorized (Trakt Authenticate)")
	}

	user, list := cfglist.CfgList.TraktUsername, cfglist.CfgList.TraktListName
	if user == "" || list == "" {
		return 0, errors.New("trakt_username and trakt_list_name are needed")
	}

	typ := map[bool]string{false: "movie", true: "show"}[series]
	if list == "watchlist" {
		typ = logger.JoinStrings(typ, "s")
	}

	have, err := tp.GetTraktUserList(ctx, user, list, typ)
	if err != nil {
		return 0, err
	}

	onList := make(map[string]bool)

	for haveIndex := range have {
		it := have[haveIndex]
		if it.Movie != nil && it.Movie.IDs.IMDB != "" {
			onList[it.Movie.IDs.IMDB] = true
		}

		if it.Show != nil && it.Show.IDs.TVDB > 0 {
			onList[logger.JoinStrings("tvdb:", strconv.Itoa(it.Show.IDs.TVDB))] = true
		}
	}

	imdb, tvdb := mediaListIDs(&cfglist.Name)

	var (
		addMovies []string
		addShows  []int
	)

	if series {
		for idIndex := range tvdb {
			if !onList[logger.JoinStrings("tvdb:", strconv.Itoa(tvdb[idIndex]))] {
				addShows = append(addShows, tvdb[idIndex])
			}
		}
	} else {
		for imdbIndex := range imdb {
			id := imdb[imdbIndex]
			if !onList[id] {
				addMovies = append(addMovies, id)
			}
		}
	}

	return tp.AddToTraktList(ctx, user, list, addMovies, addShows)
}

// exportPlexWatchlist adds the media list's movies and series that the Plex
// server has and the watchlist lacks (Plex's watchlist takes titles by their
// Plex ID, which only the server's items give).
func exportPlexWatchlist(ctx context.Context, cfglist *config.MediaListsConfig) (int, error) {
	server, token := cfglist.CfgList.PlexServerURL, cfglist.CfgList.PlexToken

	pp := providers.GetPlex()
	if pp == nil || server == "" || token == "" {
		return 0, errPlexConfigMissing
	}

	have, err := pp.GetWatchlist(ctx, server, token)
	if err != nil {
		return 0, err
	}

	onList := make(map[string]bool)
	for haveIndex := range have {
		onList[have[haveIndex].IMDbID()] = true
		onList[logger.JoinStrings("tvdb:", strconv.Itoa(have[haveIndex].TVDbID()))] = true
	}

	plexIDs := make(map[string]string) // imdb ID / "tvdb:N" -> Plex ID

	typs := []string{"movie", "show"}
	for typIndex := range typs {
		typ := typs[typIndex]

		items, err := pp.LibraryItems(ctx, server, token, typ)
		if err != nil {
			return 0, err
		}

		for itemIndex := range items {
			id := items[itemIndex].PlexID()
			if id == "" {
				continue
			}

			if imdb := items[itemIndex].IMDbID(); imdb != "" {
				plexIDs[imdb] = id
			}

			if tvdb := items[itemIndex].TVDbID(); tvdb > 0 {
				plexIDs[logger.JoinStrings("tvdb:", strconv.Itoa(tvdb))] = id
			}
		}
	}

	imdb, tvdb := mediaListIDs(&cfglist.Name)

	keys := imdb
	for idIndex := range tvdb {
		keys = append(keys, logger.JoinStrings("tvdb:", strconv.Itoa(tvdb[idIndex])))
	}

	added := 0

	for keyIndex := range keys {
		key := keys[keyIndex]
		id := plexIDs[key]

		if id == "" || onList[key] {
			continue
		}

		if err := pp.AddToWatchlist(ctx, token, id); err != nil {
			return added, err
		}

		onList[key] = true
		added++
	}

	return added, nil
}

// exportJellyfinFavorites marks the media list's movies and series that the
// Jellyfin server has favorites of the user (the jellyfinwatchlist list).
func exportJellyfinFavorites(ctx context.Context, cfglist *config.MediaListsConfig) (int, error) {
	server, key, user := cfglist.CfgList.JellyfinServerURL, cfglist.CfgList.JellyfinToken, cfglist.CfgList.JellyfinUsername

	jp := providers.GetJellyfin()
	if jp == nil || server == "" || key == "" || user == "" {
		return 0, errJellyfinConfigMissing
	}

	have, err := jp.GetWatchlist(ctx, server, key, user)
	if err != nil {
		return 0, err
	}

	fav := make(map[string]bool)
	for haveIndex := range have {
		fav[have[haveIndex].Id] = true
	}

	itemIDs := make(map[string]string) // imdb ID / "tvdb:N" -> Jellyfin ID

	typs := []string{"Movie", "Series"}
	for typIndex := range typs {
		typ := typs[typIndex]

		items, err := jp.LibraryItems(ctx, server, key, typ)
		if err != nil {
			return 0, err
		}

		for itemIndex := range items {
			if imdb := items[itemIndex].IMDbID(); imdb != "" {
				itemIDs[imdb] = items[itemIndex].Id
			}

			if tvdb := items[itemIndex].TVDbID(); tvdb > 0 {
				itemIDs[logger.JoinStrings("tvdb:", strconv.Itoa(tvdb))] = items[itemIndex].Id
			}
		}
	}

	imdb, tvdb := mediaListIDs(&cfglist.Name)

	keys := imdb
	for idIndex := range tvdb {
		keys = append(keys, logger.JoinStrings("tvdb:", strconv.Itoa(tvdb[idIndex])))
	}

	added := 0

	for keyIndex := range keys {
		k := keys[keyIndex]
		id := itemIDs[k]

		if id == "" || fav[id] {
			continue
		}

		if err := jp.MarkFavorite(ctx, server, key, user, id); err != nil {
			return added, err
		}

		fav[id] = true
		added++
	}

	return added, nil
}

// exportTMDBList adds the titles of the media list the TMDB list (its first
// tmdb_list) doesn't have; it returns how many.
func exportTMDBList(
	ctx context.Context,
	cfglist *config.MediaListsConfig,
	series bool,
) (int, error) {
	if len(cfglist.CfgList.TmdbList) == 0 {
		return 0, nil
	}

	p := providers.GetTMDB()
	if p == nil {
		return 0, errors.New("TMDB isn't set up")
	}

	token := providers.GetTMDBUserToken()
	if token == nil {
		return 0, errTMDBNotAuthorized
	}

	listID := cfglist.CfgList.TmdbList[0]

	have, err := p.V4ListItems(ctx, listID, token.AccessToken)
	if err != nil {
		return 0, err
	}

	onList := make(map[string]bool, len(have))
	for haveIndex := range have {
		it := have[haveIndex]

		onList[logger.JoinStrings(it.MediaType, ":", strconv.Itoa(it.MediaID))] = true
	}

	var add []tmdb.V4ListItem

	idList := mediaListTMDBIDs(ctx, p, &cfglist.Name, series)
	for idIndex := range idList {
		item := tmdb.V4ListItem{MediaType: "movie", MediaID: idList[idIndex]}
		if series {
			item.MediaType = "tv"
		}

		if !onList[logger.JoinStrings(item.MediaType, ":", strconv.Itoa(idList[idIndex]))] {
			onList[logger.JoinStrings(item.MediaType, ":", strconv.Itoa(idList[idIndex]))] = true
			add = append(add, item)
		}
	}

	if len(add) == 0 {
		return 0, nil
	}

	return len(add), p.V4AddListItems(ctx, listID, token.AccessToken, add)
}

// mediaListTMDBIDs are the TMDB IDs of a media list's movies, or of its
// series (looked up by TVDB ID, cached).
func mediaListTMDBIDs(ctx context.Context, p *tmdb.Provider, listname *string, series bool) []int {
	if !series {
		return database.GetrowsN[int](
			false,
			256,
			"select distinct d.moviedb_id from movies m inner join dbmovies d on d.id = m.dbmovie_id "+
				"where m.listname = ? COLLATE NOCASE and d.moviedb_id > 0",
			listname,
		)
	}

	tvdbIDs := database.GetrowsN[int](
		false,
		256,
		"select distinct d.thetvdb_id from series s inner join dbseries d on d.id = s.dbserie_id "+
			"where s.listname = ? COLLATE NOCASE and d.thetvdb_id > 0",
		listname,
	)

	out := make([]int, 0, len(tvdbIDs))

	for tvdbIndex := range tvdbIDs {
		if ctx.Err() != nil {
			break
		}

		if v, ok := tmdbSeriesIDs.Load(tvdbIDs[tvdbIndex]); ok {
			if id, ok := v.(int); ok && id > 0 {
				out = append(out, id)
			}

			continue
		}

		s, err := p.FindSeriesByTVDbID(ctx, tvdbIDs[tvdbIndex])
		if err != nil {
			// A failed lookup (timeout, rate limit) is tried again next run;
			// only "TMDB has no such series" is remembered.
			continue
		}

		id := 0
		if s != nil {
			id = s.ID
		}

		tmdbSeriesIDs.Store(tvdbIDs[tvdbIndex], id)

		if id > 0 {
			out = append(out, id)
		}
	}

	return out
}
