package itunes

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

//
// iTunes Search API Provider - Music metadata (completely free, no auth required)
// API: https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI
// Rate limit: ~20 requests/min recommended; no official limit published
//

const defaultBaseURL = "https://itunes.apple.com"

// Provider implements the music metadata provider for the iTunes Search API.
type Provider struct {
	*base.BaseClient
}

// NewProvider creates a new iTunes provider using rate limits from the application config.
func NewProvider() *Provider {
	cfg := config.GetSettingsGeneral()
	rateSec := cfg.ITunesLimiterSeconds
	rateCalls := cfg.ITunesLimiterCalls

	if rateSec == 0 {
		rateSec = 60
	}

	if rateCalls == 0 {
		rateCalls = 20
	}

	return NewProviderWithConfig(base.ClientConfig{
		RateLimitSeconds: int(rateSec),
		RateLimitCalls:   rateCalls,
	})
}

// NewProviderWithConfig creates a new iTunes provider with custom config.
func NewProviderWithConfig(cfg base.ClientConfig) *Provider {
	cfg.Name = "itunes"
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}

	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}

	if cfg.RateLimitCalls == 0 {
		cfg.RateLimitCalls = 20
	}

	if cfg.RateLimitSeconds == 0 {
		cfg.RateLimitSeconds = 60
	}

	return &Provider{BaseClient: base.NewBaseClient(cfg)}
}

// GetProviderType returns the provider type.
func (*Provider) GetProviderType() apiexternal_v2.ProviderType {
	return apiexternal_v2.ProviderITunes
}

// GetProviderName returns the provider name.
func (*Provider) GetProviderName() string {
	return "itunes"
}

// SearchAlbums searches for albums by artist and album name.
// Returns up to limit results.
func (p *Provider) SearchAlbums(
	ctx context.Context,
	artist, album string,
	limit int,
) ([]apiexternal_v2.ReleaseSearchResult, error) {
	if limit <= 0 {
		limit = 5
	}

	buf := logger.PlAddBuffer.Get()
	buf.WriteString("/search?term=")
	buf.WriteURL(artist)
	// "+" is the query-string-encoded space (what WriteURL would itself
	// produce for a lone " "), not a literal space - a raw space here would
	// still be sitting mid-URL when this is later placed in the HTTP request
	// line, which requires a space to separate the method/URI/version and so
	// silently truncates the request there, breaking every search that has
	// both an artist and an album.
	buf.WriteString("+")
	buf.WriteURL(album)
	buf.WriteString("&entity=album")
	buf.WriteString("&limit=")
	buf.WriteInt(limit)

	endpoint := buf.String()
	logger.PlAddBuffer.Put(buf)

	var resp itunesSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &resp, nil); err != nil {
		return nil, err
	}

	return convertSearchToReleases(resp.Results), nil
}

// GetAlbumTracks fetches the full track listing for a given iTunes collection ID.
func (p *Provider) GetAlbumTracks(
	ctx context.Context,
	collectionID int,
) (*apiexternal_v2.ReleaseDetails, error) {
	buf := logger.PlAddBuffer.Get()
	buf.WriteString("/lookup?id=")
	buf.WriteInt(collectionID)
	buf.WriteString("&entity=song")

	endpoint := buf.String()
	logger.PlAddBuffer.Put(buf)

	var resp itunesLookupResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &resp, nil); err != nil {
		return nil, err
	}

	return convertLookupToDetails(resp.Results), nil
}

// SearchTracks searches songs by a free text (artist, title, album).
func (p *Provider) SearchTracks(
	ctx context.Context,
	term string,
	limit int,
) ([]apiexternal_v2.TrackSearchResult, error) {
	if limit <= 0 {
		limit = 20
	}

	buf := logger.PlAddBuffer.Get()
	buf.WriteString("/search?term=")
	buf.WriteURL(term)
	buf.WriteString("&entity=song&limit=")
	buf.WriteInt(limit)

	endpoint := buf.String()
	logger.PlAddBuffer.Put(buf)

	var resp itunesLookupResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &resp, nil); err != nil {
		return nil, err
	}

	out := make([]apiexternal_v2.TrackSearchResult, 0, len(resp.Results))
	for i := range resp.Results {
		r := &resp.Results[i]
		if r.WrapperType != "track" || r.TrackName == "" {
			continue
		}

		out = append(out, apiexternal_v2.TrackSearchResult{
			ID:           strconv.Itoa(r.TrackID),
			Title:        r.TrackName,
			Artists:      []string{r.ArtistName},
			Album:        r.CollectionName,
			TrackNumber:  r.TrackNumber,
			DiscNumber:   r.DiscNumber,
			DurationMs:   int(r.TrackTimeMillis),
			ReleaseYear:  yearOf(r.ReleaseDate),
			Genre:        r.PrimaryGenre,
			CoverURL:     strings.Replace(r.ArtworkURL100, "100x100", "600x600", 1),
			ProviderType: apiexternal_v2.ProviderITunes,
		})
	}

	return out, nil
}

// yearOf is the year of an ISO date ("2001-05-04T07:00:00Z"), 0 without.
func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}

	y, _ := strconv.Atoi(date[:4])

	return y
}
