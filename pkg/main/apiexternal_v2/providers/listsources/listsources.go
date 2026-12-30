// Package listsources reads the lists of other services: the Radarr and
// Sonarr libraries, Kitsu and MyAnimeList anime lists, TheTVDB favorites
// and RSS or Atom feeds mapped by the list's settings.
package listsources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Item is a title of a list: a movie by its IMDb id, a series by its TVDB
// id, or (no id known) by its title.
type Item struct {
	Title  string
	ImdbID string
	TvdbID int
	Year   int
}

// Endpoints are the services' addresses (tests point them elsewhere).
var (
	KitsuURL       = "https://kitsu.io/api/edge"
	MyAnimeListURL = "https://api.myanimelist.net/v2"
	TVDBURL        = "https://api4.thetvdb.com/v4"
)

func client(name string) *base.BaseClient {
	return base.NewBaseClient(base.ClientConfig{
		Name:                      name,
		Timeout:                   60 * time.Second,
		AuthType:                  base.AuthNone,
		RateLimitCalls:            5,
		RateLimitSeconds:          1,
		CircuitBreakerThreshold:   5,
		CircuitBreakerTimeout:     time.Minute,
		CircuitBreakerHalfOpenMax: 1,
	})
}

func getJSON(
	ctx context.Context,
	c *base.BaseClient,
	endpoint string,
	headers map[string]string,
	target any,
) error {
	return c.MakeRequestWithHeaders(ctx, http.MethodGet, endpoint, nil, target, nil, headers)
}

// Radarr is the movies of a Radarr library (serverURL, API key).
func Radarr(ctx context.Context, serverURL, apiKey string) ([]Item, error) {
	if serverURL == "" || apiKey == "" {
		return nil, errors.New("radarr: the list needs url and api_key")
	}

	var movies []struct {
		Title  string `json:"title"`
		ImdbID string `json:"imdbId"`
	}

	if err := getJSON(
		ctx,
		client("radarr"),
		logger.JoinStrings(strings.TrimSuffix(serverURL, "/"), "/api/v3/movie"),
		map[string]string{"X-Api-Key": apiKey},
		&movies,
	); err != nil {
		return nil, err
	}

	out := make([]Item, 0, len(movies))
	items := movies

	for itemIndex := range items {
		m := items[itemIndex]

		out = append(out, Item{Title: m.Title, ImdbID: m.ImdbID})
	}

	return out, nil
}

// Sonarr is the series of a Sonarr library (serverURL, API key).
func Sonarr(ctx context.Context, serverURL, apiKey string) ([]Item, error) {
	if serverURL == "" || apiKey == "" {
		return nil, errors.New("sonarr: the list needs url and api_key")
	}

	var series []struct {
		Title  string `json:"title"`
		TvdbID int    `json:"tvdbId"`
		ImdbID string `json:"imdbId"`
	}

	if err := getJSON(
		ctx,
		client("sonarr"),
		logger.JoinStrings(strings.TrimSuffix(serverURL, "/"), "/api/v3/series"),
		map[string]string{"X-Api-Key": apiKey},
		&series,
	); err != nil {
		return nil, err
	}

	out := make([]Item, 0, len(series))
	items := series

	for itemIndex := range items {
		s := items[itemIndex]

		out = append(out, Item{Title: s.Title, TvdbID: s.TvdbID, ImdbID: s.ImdbID})
	}

	return out, nil
}

// kitsuDoc is a JSON:API page of Kitsu.
type kitsuDoc struct {
	Data     []kitsuDocData     `json:"data"`
	Included []kitsuDocIncluded `json:"included"`
	Links    kitsuDocLinks      `json:"links"`
}

type kitsuDocIncluded struct {
	ID            string                        `json:"id"`
	Type          string                        `json:"type"`
	Attributes    kitsuDocIncludedAttributes    `json:"attributes"`
	Relationships kitsuDocIncludedRelationships `json:"relationships"`
}

type kitsuDocData struct {
	ID            string                    `json:"id"`
	Type          string                    `json:"type"`
	Relationships kitsuDocDataRelationships `json:"relationships"`
}

type kitsuDocIncludedRelationships struct {
	Mappings kitsuDocIncludedRelationshipsMappings `json:"mappings"`
}

type kitsuDocDataRelationships struct {
	Anime kitsuDocDataRelationshipsAnime `json:"anime"`
}

type kitsuDocIncludedRelationshipsMappings struct {
	Data []kitsuDocIncludedRelationshipsMappingsData `json:"data"`
}

type kitsuDocDataRelationshipsAnime struct {
	Data *kitsuDocDataRelationshipsAnimeData `json:"data"`
}

type kitsuDocLinks struct {
	Next string `json:"next"`
}

type kitsuDocIncludedRelationshipsMappingsData struct {
	ID string `json:"id"`
}

type kitsuDocIncludedAttributes struct {
	CanonicalTitle string `json:"canonicalTitle"`
	ExternalSite   string `json:"externalSite"`
	ExternalID     string `json:"externalId"`
}

type kitsuDocDataRelationshipsAnimeData struct {
	ID string `json:"id"`
}

type kitsuUsersData struct {
	ID string `json:"id"`
}

// Kitsu is the anime a Kitsu user watches or plans to watch, with the TVDB
// id of Kitsu's mapping where it has one.
func Kitsu(ctx context.Context, user string) ([]Item, error) {
	if user == "" {
		return nil, errors.New("kitsu: the list needs user")
	}

	c := client("kitsu")
	headers := map[string]string{"Accept": "application/vnd.api+json"}

	var users struct {
		Data []kitsuUsersData `json:"data"`
	}

	if err := getJSON(
		ctx,
		c,
		logger.JoinStrings(KitsuURL, "/users?filter[name]=", url.QueryEscape(user)),
		headers,
		&users,
	); err != nil {
		return nil, err
	}

	if len(users.Data) == 0 {
		return nil, errors.New(logger.JoinStrings("kitsu: no user ", user))
	}

	next := logger.JoinStrings(
		KitsuURL,
		"/library-entries?filter[userId]=",
		users.Data[0].ID,
		"&filter[kind]=anime&filter[status]=current,planned&include=anime,anime.mappings&page[limit]=20",
	)

	var out []Item

	for page := 0; next != "" && page < 100; page++ {
		var doc kitsuDoc

		if err := getJSON(ctx, c, next, headers, &doc); err != nil {
			return out, err
		}

		// The anime name their mappings; the mappings (anywhere in the
		// page) hold the TVDB ids.
		titles := make(map[string]string)
		animeMaps := make(map[string][]string)
		tvdbOf := make(map[string]int)
		tvdb := make(map[string]int)

		incs := doc.Included
		for incIndex := range incs {
			inc := incs[incIndex]
			switch inc.Type {
			case "anime":
				titles[inc.ID] = inc.Attributes.CanonicalTitle

				items := inc.Relationships.Mappings.Data

				for itemIndex := range items {
					m := items[itemIndex]

					animeMaps[inc.ID] = append(animeMaps[inc.ID], m.ID)
				}

			case "mappings":
				if !strings.HasPrefix(inc.Attributes.ExternalSite, "thetvdb") {
					break
				}

				// "thetvdb/season" ids read "81797/1": the series is before the slash.
				if id, _ := strconv.Atoi(
					strings.SplitN(inc.Attributes.ExternalID, "/", 2)[0],
				); id > 0 {
					tvdbOf[inc.ID] = id
				}
			}
		}

		for anime, maps := range animeMaps {
			for mapIndex := range maps {
				m := maps[mapIndex]
				if tvdbOf[m] > 0 {
					tvdb[anime] = tvdbOf[m]

					break
				}
			}
		}

		values := doc.Data
		for valueIndex := range values {
			e := values[valueIndex]
			if e.Relationships.Anime.Data == nil {
				continue
			}

			id := e.Relationships.Anime.Data.ID

			out = append(out, Item{Title: titles[id], TvdbID: tvdb[id]})
		}

		next = doc.Links.Next
	}

	return out, nil
}

type myAnimeListRPaging struct {
	Next string `json:"next"`
}

type myAnimeListRDataNode struct {
	Title string `json:"title"`
}

type myAnimeListRData struct {
	Node myAnimeListRDataNode `json:"node"`
}

// MyAnimeList is the anime a MyAnimeList user watches or plans to watch
// (clientID: an API client of myanimelist.net); by title, MAL has no TVDB ids.
func MyAnimeList(ctx context.Context, clientID, user string) ([]Item, error) {
	if clientID == "" || user == "" {
		return nil, errors.New("myanimelist: the list needs api_key (client id) and user")
	}

	c := client("myanimelist")
	headers := map[string]string{"X-MAL-CLIENT-ID": clientID}

	var out []Item

	items := []string{"watching", "plan_to_watch"}
	for itemIndex := range items {
		status := items[itemIndex]
		next := logger.JoinStrings(MyAnimeListURL, "/users/", url.PathEscape(
			user,
		), "/animelist?status=", status, "&limit=1000")

		for page := 0; next != "" && page < 20; page++ {
			var r struct {
				Data   []myAnimeListRData `json:"data"`
				Paging myAnimeListRPaging `json:"paging"`
			}

			if err := getJSON(ctx, c, next, headers, &r); err != nil {
				return out, err
			}

			values := r.Data
			for valueIndex := range values {
				d := values[valueIndex]

				out = append(out, Item{Title: d.Node.Title})
			}

			next = r.Paging.Next
		}
	}

	return out, nil
}

type tvdbFavoritesFavsData struct {
	Series []int `json:"series"`
}

type tvdbFavoritesLoginData struct {
	Token string `json:"token"`
}

// TVDBFavorites is the favorite series of a TheTVDB subscriber (the v4
// API key of a project and the subscriber's PIN).
func TVDBFavorites(ctx context.Context, apiKey, pin string) ([]Item, error) {
	if apiKey == "" || pin == "" {
		return nil, errors.New(
			"tvdbfavorites: the list needs api_key and user (the subscriber PIN)",
		)
	}

	c := client("tvdbfavorites")

	body, err := json.Marshal(map[string]string{"apikey": apiKey, "pin": pin})
	if err != nil {
		return nil, err
	}

	var login struct {
		Data tvdbFavoritesLoginData `json:"data"`
	}

	if err := c.MakeRequestWithHeaders(
		ctx,
		http.MethodPost,
		logger.JoinStrings(TVDBURL, "/login"),
		bytes.NewReader(body),
		&login,
		nil,
		map[string]string{"Content-Type": "application/json"},
	); err != nil {
		return nil, err
	}

	var favs struct {
		Data tvdbFavoritesFavsData `json:"data"`
	}

	if err := getJSON(
		ctx,
		c,
		logger.JoinStrings(TVDBURL, "/user/favorites"),
		map[string]string{"Authorization": logger.JoinStrings("Bearer ", login.Data.Token)},
		&favs,
	); err != nil {
		return nil, err
	}

	out := make([]Item, 0, len(favs.Data.Series))
	for idIndex := range favs.Data.Series {
		out = append(out, Item{TvdbID: favs.Data.Series[idIndex]})
	}

	return out, nil
}
