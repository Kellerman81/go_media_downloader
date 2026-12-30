package plex

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Playlists of a Plex server (exports write video playlists of movies and
// shows, by the items' rating keys).

// Playlist is a playlist of the server.
type Playlist struct {
	RatingKey string
	Title     string
}

// Playlists lists the server's video playlists.
func (p *Provider) Playlists(ctx context.Context, serverURL, token string) ([]Playlist, error) {
	resp, err := p.get(ctx, serverURL, token, "/playlists", url.Values{"playlistType": {"video"}})
	if err != nil {
		return nil, err
	}

	out := make([]Playlist, 0, len(resp.MediaContainer.Metadata))
	for metadataIndex := range resp.MediaContainer.Metadata {
		out = append(
			out,
			Playlist{
				RatingKey: resp.MediaContainer.Metadata[metadataIndex].RatingKey,
				Title:     resp.MediaContainer.Metadata[metadataIndex].Title,
			},
		)
	}

	return out, nil
}

// PlaylistItems are the entries of a playlist (with PlaylistItemID).
func (p *Provider) PlaylistItems(
	ctx context.Context,
	serverURL, token, playlistKey string,
) ([]LibraryItem, error) {
	resp, err := p.get(
		ctx,
		serverURL,
		token,
		logger.JoinStrings("/playlists/", url.PathEscape(playlistKey), "/items"),
		nil,
	)
	if err != nil {
		return nil, err
	}

	return resp.MediaContainer.Metadata, nil
}

// itemsURI is the uri parameter naming library items of the server.
func itemsURI(machineID string, ratingKeys []string) string {
	return logger.JoinStrings(
		"server://",
		machineID,
		"/com.plexapp.plugins.library/library/metadata/",
		logger.JoinStringsSep(
			ratingKeys,
			",",
		),
	)
}

// send runs a request of the server that answers nothing needed.
func (p *Provider) send(
	ctx context.Context,
	method, serverURL, token, path string,
	params url.Values,
) error {
	if serverURL == "" || token == "" {
		return errMissingServer
	}

	if params == nil {
		params = url.Values{}
	}

	params.Set("X-Plex-Token", token)

	return p.MakeRequest(
		ctx,
		method,
		logger.JoinStrings(strings.TrimSuffix(serverURL, "/"), path, "?", params.Encode()),
		nil,
		nil,
		nil,
	)
}

// CreatePlaylist creates a video playlist of the items.
func (p *Provider) CreatePlaylist(
	ctx context.Context,
	serverURL, token, machineID, title string,
	ratingKeys []string,
) error {
	return p.send(ctx, http.MethodPost, serverURL, token, "/playlists", url.Values{
		"type": {
			"video",
		},
		"title": {title},
		"smart": {"0"},
		"uri":   {itemsURI(machineID, ratingKeys)},
	})
}

// AddToPlaylist adds items to a playlist.
func (p *Provider) AddToPlaylist(
	ctx context.Context,
	serverURL, token, machineID, playlistKey string,
	ratingKeys []string,
) error {
	return p.send(
		ctx,
		http.MethodPut,
		serverURL,
		token,
		logger.JoinStrings("/playlists/", url.PathEscape(playlistKey), "/items"),
		url.Values{"uri": {itemsURI(machineID, ratingKeys)}},
	)
}

// RemoveFromPlaylist removes an entry (PlaylistItemID) from a playlist.
func (p *Provider) RemoveFromPlaylist(
	ctx context.Context,
	serverURL, token, playlistKey string,
	playlistItemID int,
) error {
	return p.send(
		ctx,
		http.MethodDelete,
		serverURL,
		token,
		logger.JoinStrings(
			"/playlists/",
			url.PathEscape(playlistKey),
			"/items/",
			strconv.Itoa(playlistItemID),
		),
		nil,
	)
}
