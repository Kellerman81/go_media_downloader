package plex

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// LibraryItem is a movie, show or episode of a Plex library.
type LibraryItem struct {
	WatchlistItem
	Tagline     string `json:"tagline,omitempty"`
	Studio      string `json:"studio,omitempty"`
	ParentIndex int    `json:"parentIndex,omitempty"` // season of an episode
	Index       int    `json:"index,omitempty"`       // episode number
	Genre       []Tag  `json:"Genre,omitempty"`
	// The token's account's state: plays, where it stopped (ms).
	ViewCount            int    `json:"viewCount,omitempty"`
	ViewOffset           int64  `json:"viewOffset,omitempty"`
	GrandparentRatingKey string `json:"grandparentRatingKey,omitempty"` // show of an episode
	PlaylistItemID       int    `json:"playlistItemID,omitempty"`       // the item's entry in a playlist
}

// Tag is a Plex tag such as a genre.
type Tag struct {
	Tag string `json:"tag"`
}

// TMDbID returns the item's TMDb ID or 0.
func (item *LibraryItem) TMDbID() int {
	ids := item.guidValue("tmdb://")
	for idIndex := range ids {
		id := ids[idIndex]
		if n, err := strconv.Atoi(id); err == nil {
			return n
		}
	}

	return 0
}

// Genres returns the item's genres comma-separated.
func (item *LibraryItem) Genres() string {
	names := make([]string, 0, len(item.Genre))
	items := item.Genre

	for itemIndex := range items {
		g := items[itemIndex]

		names = append(names, g.Tag)
	}

	return logger.JoinStringsSep(names, ", ")
}

type libraryResponse struct {
	MediaContainer libraryResponseMediaContainer `json:"MediaContainer"`
}

// libraryResponseMediaContainer is the MediaContainer part of libraryResponse.
type libraryResponseMediaContainer struct {
	MachineIdentifier string                                   `json:"machineIdentifier"`
	Directory         []libraryResponseMediaContainerDirectory `json:"Directory"`
	Metadata          []LibraryItem                            `json:"Metadata"`
}

// libraryResponseMediaContainerDirectory is the Directory part of libraryResponseMediaContainer.
type libraryResponseMediaContainerDirectory struct {
	Key      string                                           `json:"key"`
	Type     string                                           `json:"type"`
	Location []libraryResponseMediaContainerDirectoryLocation `json:"Location"`
}

type libraryResponseMediaContainerDirectoryLocation struct {
	Path string `json:"path"`
}

func (p *Provider) get(
	ctx context.Context,
	serverURL, token, path string,
	params url.Values,
) (*libraryResponse, error) {
	if serverURL == "" || token == "" {
		return nil, errMissingServer
	}

	if params == nil {
		params = url.Values{}
	}

	params.Set("X-Plex-Token", token)

	var response libraryResponse

	err := p.MakeRequest(
		ctx,
		http.MethodGet,
		logger.JoinStrings(strings.TrimSuffix(serverURL, "/"), path, "?", params.Encode()),
		nil,
		&response,
		nil,
	)
	if err != nil {
		return nil, err
	}

	return &response, nil
}

// LibraryItems returns all items of the server's libraries of a type
// ("movie" or "show"), with their external IDs.
func (p *Provider) LibraryItems(
	ctx context.Context,
	serverURL, token, libraryType string,
) ([]LibraryItem, error) {
	sections, err := p.get(ctx, serverURL, token, "/library/sections", nil)
	if err != nil {
		return nil, err
	}

	var items []LibraryItem

	dirs := sections.MediaContainer.Directory
	for directoryIndex := range dirs {
		dir := dirs[directoryIndex]
		if dir.Type != libraryType {
			continue
		}

		all, err := p.get(
			ctx,
			serverURL,
			token,
			logger.JoinStrings("/library/sections/", url.PathEscape(dir.Key), "/all"),
			url.Values{"includeGuids": {"1"}},
		)
		if err != nil {
			return nil, err
		}

		items = append(items, all.MediaContainer.Metadata...)
	}

	return items, nil
}

// ShowEpisodes returns all episodes of a show (by its ratingKey).
func (p *Provider) ShowEpisodes(
	ctx context.Context,
	serverURL, token, ratingKey string,
) ([]LibraryItem, error) {
	resp, err := p.get(
		ctx,
		serverURL,
		token,
		logger.JoinStrings("/library/metadata/", url.PathEscape(ratingKey), "/allLeaves"),
		nil,
	)
	if err != nil {
		return nil, err
	}

	return resp.MediaContainer.Metadata, nil
}

// MachineID returns the server's machine identifier, which Plex Web links
// (#!/server/<id>/details?key=...) need.
func (p *Provider) MachineID(ctx context.Context, serverURL, token string) (string, error) {
	response, err := p.get(ctx, serverURL, token, "/identity", nil)
	if err != nil {
		return "", err
	}

	return response.MediaContainer.MachineIdentifier, nil
}

// AllEpisodes returns the episodes of all show libraries, with their show
// (grandparentRatingKey) and the token's account's state.
func (p *Provider) AllEpisodes(
	ctx context.Context,
	serverURL, token string,
) ([]LibraryItem, error) {
	sections, err := p.get(ctx, serverURL, token, "/library/sections", nil)
	if err != nil {
		return nil, err
	}

	var items []LibraryItem

	dirs := sections.MediaContainer.Directory
	for directoryIndex := range dirs {
		dir := dirs[directoryIndex]
		if dir.Type != "show" {
			continue
		}

		all, err := p.get(
			ctx,
			serverURL,
			token,
			logger.JoinStrings("/library/sections/", url.PathEscape(dir.Key), "/all"),
			url.Values{"type": {"4"}},
		)
		if err != nil {
			return nil, err
		}

		items = append(items, all.MediaContainer.Metadata...)
	}

	return items, nil
}

// Scrobble marks an item (ratingKey) watched for the token's account.
func (p *Provider) Scrobble(ctx context.Context, serverURL, token, ratingKey string) error {
	if serverURL == "" || token == "" {
		return errMissingServer
	}

	params := url.Values{
		"key":          {ratingKey},
		"identifier":   {"com.plexapp.plugins.library"},
		"X-Plex-Token": {token},
	}

	return p.MakeRequest(
		ctx,
		http.MethodGet,
		logger.JoinStrings(strings.TrimSuffix(serverURL, "/"), "/:/scrobble?", params.Encode()),
		nil,
		nil,
		nil,
	)
}

// DiscoverURL is Plex's online service that keeps the account's watchlist
// (tests replace it).
var DiscoverURL = "https://discover.provider.plex.tv"

// AddToWatchlist adds a title to the watchlist of the token's account, by
// its Plex ID (the plex:// GUID's last part, see PlexID).
func (p *Provider) AddToWatchlist(ctx context.Context, token, plexID string) error {
	params := url.Values{}
	params.Set("ratingKey", plexID)
	params.Set("X-Plex-Token", token)

	return p.MakeRequest(
		ctx,
		http.MethodPut,
		logger.JoinStrings(DiscoverURL, "/actions/addToWatchlist?", params.Encode()),
		nil,
		nil,
		nil,
	)
}

// RemoveFromWatchlist removes a title (Plex ID) from the token's account's
// watchlist.
func (p *Provider) RemoveFromWatchlist(ctx context.Context, token, plexID string) error {
	params := url.Values{}
	params.Set("ratingKey", plexID)
	params.Set("X-Plex-Token", token)

	return p.MakeRequest(
		ctx,
		http.MethodPut,
		logger.JoinStrings(DiscoverURL, "/actions/removeFromWatchlist?", params.Encode()),
		nil,
		nil,
		nil,
	)
}

// PlexID is the item's ID on Plex's online service (its plex://movie/...
// or plex://show/... GUID); "" for an item matched by another agent.
func (item *WatchlistItem) PlexID() string {
	schemes := []string{"plex://movie/", "plex://show/"}
	for schemeIndex := range schemes {
		scheme := schemes[schemeIndex]
		if ids := item.guidValue(scheme); len(ids) > 0 {
			return ids[len(ids)-1]
		}
	}

	return ""
}

// Section is a library section of a Plex server: its key, type (movie,
// show, artist) and folders.
type Section struct {
	Key   string
	Type  string
	Paths []string
}

// Sections lists the server's library sections.
func (p *Provider) Sections(ctx context.Context, serverURL, token string) ([]Section, error) {
	r, err := p.get(ctx, serverURL, token, "/library/sections", nil)
	if err != nil {
		return nil, err
	}

	out := make([]Section, 0, len(r.MediaContainer.Directory))
	items := r.MediaContainer.Directory

	for itemIndex := range items {
		d := items[itemIndex]
		s := Section{Key: d.Key, Type: d.Type}
		values := d.Location

		for valueIndex := range values {
			l := values[valueIndex]

			s.Paths = append(s.Paths, l.Path)
		}

		out = append(out, s)
	}

	return out, nil
}

// RefreshSection asks the server to scan a library section, only the
// folder path when it isn't "".
func (p *Provider) RefreshSection(ctx context.Context, serverURL, token, key, path string) error {
	if serverURL == "" || token == "" {
		return errMissingServer
	}

	params := url.Values{"X-Plex-Token": {token}}
	if path != "" {
		params.Set("path", path)
	}

	return p.MakeRequest(
		ctx,
		http.MethodGet,
		logger.JoinStrings(strings.TrimSuffix(
			serverURL,
			"/",
		), "/library/sections/", url.PathEscape(
			key,
		), "/refresh?", params.Encode()),
		nil,
		nil,
		nil,
	)
}
