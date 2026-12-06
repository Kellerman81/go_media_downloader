package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// Playlists of a Jellyfin user (exports write playlists of movies and
// series by the items' IDs).

// Playlists lists the user's playlists (Id, Name).
func (p *Provider) Playlists(
	ctx context.Context,
	serverURL, apiKey, username string,
) ([]LibraryItem, error) {
	uid, err := p.userID(ctx, strings.TrimSuffix(serverURL, "/"), apiKey, username)
	if err != nil {
		return nil, err
	}

	return p.items(ctx, serverURL, apiKey, "/Users/"+url.PathEscape(uid)+"/Items", url.Values{
		"Recursive": {"true"}, "IncludeItemTypes": {"Playlist"},
	})
}

// PlaylistItems are the entries of a playlist (with PlaylistItemID and the
// provider IDs).
func (p *Provider) PlaylistItems(
	ctx context.Context,
	serverURL, apiKey, username, playlistID string,
) ([]LibraryItem, error) {
	uid, err := p.userID(ctx, strings.TrimSuffix(serverURL, "/"), apiKey, username)
	if err != nil {
		return nil, err
	}

	return p.items(
		ctx,
		serverURL,
		apiKey,
		"/Playlists/"+url.PathEscape(playlistID)+"/Items",
		url.Values{
			"UserId": {uid}, "Fields": {"ProviderIds"},
		},
	)
}

// CreatePlaylist creates a playlist of the items for the user.
func (p *Provider) CreatePlaylist(
	ctx context.Context,
	serverURL, apiKey, username, name string,
	ids []string,
) error {
	serverURL = strings.TrimSuffix(serverURL, "/")

	uid, err := p.userID(ctx, serverURL, apiKey, username)
	if err != nil {
		return err
	}

	body, _ := json.Marshal(
		map[string]any{"Name": name, "Ids": ids, "UserId": uid, "MediaType": "Video"},
	)

	// Jellyfin reads the JSON body, Emby the query: both are sent.
	q := url.Values{
		"api_key":   {apiKey},
		"Name":      {name},
		"Ids":       {strings.Join(ids, ",")},
		"UserId":    {uid},
		"MediaType": {"Video"},
	}

	return p.MakeRequestWithHeaders(ctx, http.MethodPost, serverURL+"/Playlists?"+q.Encode(),
		bytes.NewReader(body), nil, nil, map[string]string{"Content-Type": "application/json"})
}

// AddToPlaylist adds items to a playlist.
func (p *Provider) AddToPlaylist(
	ctx context.Context,
	serverURL, apiKey, username, playlistID string,
	ids []string,
) error {
	serverURL = strings.TrimSuffix(serverURL, "/")

	uid, err := p.userID(ctx, serverURL, apiKey, username)
	if err != nil {
		return err
	}

	return p.MakeRequest(
		ctx,
		http.MethodPost,
		serverURL+"/Playlists/"+url.PathEscape(playlistID)+"/Items?"+url.Values{
			"Ids": {strings.Join(ids, ",")}, "UserId": {uid}, "api_key": {apiKey},
		}.Encode(),
		nil,
		nil,
		nil,
	)
}

// RemoveFromPlaylist removes entries (PlaylistItemID) from a playlist.
func (p *Provider) RemoveFromPlaylist(
	ctx context.Context,
	serverURL, apiKey, playlistID string,
	entryIDs []string,
) error {
	serverURL = strings.TrimSuffix(serverURL, "/")

	return p.MakeRequest(
		ctx,
		http.MethodDelete,
		serverURL+"/Playlists/"+url.PathEscape(playlistID)+"/Items?"+url.Values{
			"EntryIds": {strings.Join(entryIDs, ",")}, "api_key": {apiKey},
		}.Encode(),
		nil,
		nil,
		nil,
	)
}
