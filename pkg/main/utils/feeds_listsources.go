package utils

import (
	"context"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/listsources"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// getlistsource reads the lists of other services (radarrlist, sonarrlist,
// kitsuanime, myanimelist, tvdbfavorites): movies by IMDb id, series by
// TVDB id, else by title.
func (d *feedResults) getlistsource(ctx context.Context, list *config.MediaListsConfig) error {
	l := list.CfgList

	var (
		items []listsources.Item
		err   error
	)

	switch l.ListType {
	case "radarrlist":
		items, err = listsources.Radarr(ctx, l.URL, l.APIKey)
	case "sonarrlist":
		items, err = listsources.Sonarr(ctx, l.URL, l.APIKey)
	case "kitsuanime":
		items, err = listsources.Kitsu(ctx, l.User)
	case "myanimelist":
		items, err = listsources.MyAnimeList(ctx, l.APIKey, l.User)
	case "tvdbfavorites":
		items, err = listsources.TVDBFavorites(ctx, l.APIKey, l.User)
	}

	if err != nil {
		return err
	}

	added := 0

	for i := range items {
		it := &items[i]

		switch {
		case l.ListType == "radarrlist":
			if it.ImdbID != "" && checkaddimdbfeed(&it.ImdbID, list, d) {
				added++
			}

		case it.TvdbID != 0 || it.Title != "":
			if checkaddtvdbfeed(it.TvdbID, it.Title, list, d) {
				added++
			}
		}
	}

	logger.Logtype("info", 1).Str(logger.StrListname, list.Name).Str("type", l.ListType).
		Int("items", len(items)).Int("new", added).Msg("list read")

	return nil
}
