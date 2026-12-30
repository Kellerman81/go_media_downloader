// Package spotify searches tracks in Spotify's catalog (Web API, client
// credentials of an app from developer.spotify.com). It gives metadata
// only: Spotify's audio is DRM protected and never fetched.
package spotify

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	defaultBaseURL  = "https://api.spotify.com/v1"
	defaultTokenURL = "https://accounts.spotify.com/api/token"
)

// Provider is a Spotify Web API client.
type Provider struct {
	*base.BaseClient
	cc *clientcredentials.Config

	mu    sync.Mutex
	token *oauth2.Token
}

// NewProvider creates a client for an app's client id and secret.
func NewProvider(clientID, clientSecret string) *Provider {
	return NewProviderWithURLs(clientID, clientSecret, defaultBaseURL, defaultTokenURL)
}

// NewProviderWithURLs is NewProvider with other addresses (tests).
func NewProviderWithURLs(clientID, clientSecret, baseURL, tokenURL string) *Provider {
	return &Provider{
		BaseClient: base.NewBaseClient(base.ClientConfig{
			Name:             "spotify",
			BaseURL:          baseURL,
			Timeout:          30 * time.Second,
			RateLimitCalls:   20,
			RateLimitSeconds: 30,
		}),
		cc: &clientcredentials.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			TokenURL:     tokenURL,
		},
	}
}

// accessToken is a valid app token, fetched again when it runs out.
func (p *Provider) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.token != nil && p.token.Valid() {
		return p.token.AccessToken, nil
	}

	tok, err := p.cc.Token(context.WithValue(ctx, oauth2.HTTPClient, p.GetHTTPClient()))
	if err != nil {
		return "", err
	}

	p.token = tok

	return tok.AccessToken, nil
}

type searchResponse struct {
	Tracks searchResponseTracks `json:"tracks"`
}

type searchResponseTracks struct {
	Items []searchResponseTracksItems `json:"items"`
}

type searchResponseTracksItems struct {
	ID          string                             `json:"id"`
	Name        string                             `json:"name"`
	DurationMs  int                                `json:"duration_ms"`
	TrackNumber int                                `json:"track_number"`
	DiscNumber  int                                `json:"disc_number"`
	Artists     []searchResponseTracksItemsArtists `json:"artists"`
	Album       searchResponseTracksItemsAlbum     `json:"album"`
}

type searchResponseTracksItemsAlbum struct {
	Name        string                                 `json:"name"`
	ReleaseDate string                                 `json:"release_date"`
	Images      []searchResponseTracksItemsAlbumImages `json:"images"`
}

type searchResponseTracksItemsAlbumImages struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}

type searchResponseTracksItemsArtists struct {
	Name string `json:"name"`
}

// SearchTracks searches tracks by a free text (artist, title, album).
func (p *Provider) SearchTracks(
	ctx context.Context,
	query string,
	limit int,
) ([]apiexternal_v2.TrackSearchResult, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	token, err := p.accessToken(ctx)
	if err != nil {
		return nil, err
	}

	buf := logger.PlAddBuffer.Get()
	buf.WriteString("/search?type=track&q=")
	buf.WriteURL(query)
	buf.WriteString("&limit=")
	buf.WriteInt(limit)

	endpoint := buf.String()
	logger.PlAddBuffer.Put(buf)

	var resp searchResponse

	if err := p.MakeRequestWithHeaders(ctx, "GET", endpoint, nil, &resp, nil,
		map[string]string{"Authorization": logger.JoinStrings("Bearer ", token)}); err != nil {
		return nil, err
	}

	out := make([]apiexternal_v2.TrackSearchResult, 0, len(resp.Tracks.Items))
	for i := range resp.Tracks.Items {
		it := &resp.Tracks.Items[i]

		artists := make([]string, 0, len(it.Artists))
		for a := range it.Artists {
			artists = append(artists, it.Artists[a].Name)
		}

		cover := ""
		if len(it.Album.Images) > 0 {
			cover = it.Album.Images[0].URL // the biggest comes first
		}

		year := 0
		if len(it.Album.ReleaseDate) >= 4 {
			year, _ = strconv.Atoi(it.Album.ReleaseDate[:4])
		}

		out = append(out, apiexternal_v2.TrackSearchResult{
			ID:           it.ID,
			Title:        it.Name,
			Artists:      artists,
			Album:        it.Album.Name,
			TrackNumber:  it.TrackNumber,
			DiscNumber:   it.DiscNumber,
			DurationMs:   it.DurationMs,
			ReleaseYear:  year,
			CoverURL:     cover,
			ProviderType: apiexternal_v2.ProviderType("spotify"),
		})
	}

	return out, nil
}
