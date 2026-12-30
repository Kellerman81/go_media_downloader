package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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

	return p.items(
		ctx,
		serverURL,
		apiKey,
		logger.JoinStrings("/Users/", url.PathEscape(uid), "/Items"),
		url.Values{
			"Recursive": {"true"}, "IncludeItemTypes": {"Playlist"},
		},
	)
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
		logger.JoinStrings("/Playlists/", url.PathEscape(playlistID), "/Items"),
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

	body, err := json.Marshal(
		map[string]any{"Name": name, "Ids": ids, "UserId": uid, "MediaType": "Video"},
	)
	if err != nil {
		return err
	}

	// Jellyfin reads the JSON body, Emby the query: both are sent.
	q := url.Values{
		"Name":      {name},
		"Ids":       {logger.JoinStringsSep(ids, ",")},
		"UserId":    {uid},
		"MediaType": {"Video"},
	}

	return p.request(
		ctx,
		http.MethodPost,
		logger.JoinStrings(serverURL, "/Playlists?", q.Encode()),
		apiKey,
		bytes.NewReader(body),
		nil,
		map[string]string{"Content-Type": "application/json"},
	)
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

	return p.request(
		ctx,
		http.MethodPost,
		logger.JoinStrings(
			serverURL,
			"/Playlists/",
			url.PathEscape(playlistID),
			"/Items?",
			url.Values{
				"Ids": {logger.JoinStringsSep(ids, ",")}, "UserId": {uid},
			}.Encode(),
		),
		apiKey,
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

	return p.request(
		ctx,
		http.MethodDelete,
		logger.JoinStrings(
			serverURL,
			"/Playlists/",
			url.PathEscape(playlistID),
			"/Items?",
			url.Values{
				"EntryIds": {logger.JoinStringsSep(entryIDs, ",")},
			}.Encode(),
		),
		apiKey,
		nil,
		nil,
		nil,
	)
}
