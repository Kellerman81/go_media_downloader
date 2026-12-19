package utils

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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

	for itemIndex := range items {
		it := &items[itemIndex]

		switch {
		case l.ListType == "radarrlist":
			if it.ImdbID != "" && checkaddimdbfeed(&it.ImdbID, list, d) {
				added++
			}

		case it.TvdbID != 0 || it.Title != "":
			if checkaddtvdbfeed(&it.TvdbID, it.Title, list, d) {
				added++
			}
		}
	}

	logger.Logtype("info", 1).Str(logger.StrListname, list.Name).Str("type", l.ListType).
		Int("items", len(items)).Int("new", added).Msg("list read")

	return nil
}

// getrssmapped reads an RSS or Atom feed whose items are mapped by the
// list's rss_* settings: movies by IMDb id, else by title and year; series
// by TVDB id, else by title.
func (d *feedResults) getrssmapped(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	list *config.MediaListsConfig,
) error {
	l := list.CfgList

	items, err := listsources.RSS(ctx, strings.TrimSpace(l.URL), listsources.RSSMapping{
		TitleField: l.RSSTitleField,
		TitleRegex: l.RSSTitleRegex,
		YearField:  l.RSSYearField,
		ImdbField:  l.RSSImdbField,
		TvdbField:  l.RSSTvdbField,
	})
	if err != nil {
		return err
	}

	limit, _ := strconv.Atoi(strings.TrimSpace(l.Limit))
	series := cfgp.IsType == config.MediaTypeSeries

	var (
		added     int
		unmatched []string
	)

	for itemIndex := range items {
		if limit > 0 && itemIndex >= limit {
			break
		}

		it := &items[itemIndex]

		if series {
			if (it.TvdbID != 0 || it.Title != "") &&
				checkaddtvdbfeed(&it.TvdbID, it.Title, list, d) {
				added++
			}

			continue
		}

		imdb := it.ImdbID
		if imdb == "" && it.Title != "" {
			imdb = movieImdbByTitle(it.Title, it.Year, cfgp)
		}

		if imdb == "" {
			unmatched = append(unmatched, fmt.Sprintf("%s (%d)", it.Title, it.Year))
			continue
		}

		if checkaddimdbfeed(&imdb, list, d) {
			added++
		}
	}

	logger.Logtype("info", 1).Str(logger.StrListname, list.Name).Str("type", l.ListType).
		Int("items", len(items)).
		Int("new", added).Strs("unmatched_titles", unmatched).Msg("list read")

	return nil
}
