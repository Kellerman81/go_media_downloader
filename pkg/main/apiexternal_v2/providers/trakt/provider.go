package trakt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/goccy/go-json"
)

//
// Trakt Provider - Social tracking and discovery
// Fully typed implementation with BaseClient infrastructure
//

const (
	// tokenFileName is the name of the file where the Trakt OAuth token is stored.
	tokenFileName = "trakt_token.json"
)

// Provider implements both MetadataProvider and OAuthProvider interfaces for Trakt.
type Provider struct {
	*base.BaseClient
	clientID     string
	clientSecret string
	redirectURI  string
	token        *apiexternal_v2.OAuthToken
	tokenMutex   sync.RWMutex
	// refreshMu serializes EnsureValidToken's whole check-then-refresh
	// sequence. tokenMutex alone only guards individual field reads/writes -
	// without a lock spanning the decision-to-refresh and the refresh call
	// itself, two goroutines racing an expiring token (plausible: this
	// provider is shared across concurrent worker-pool operations) could
	// each read the same soon-to-be-consumed refresh token and both call
	// RefreshToken concurrently. Trakt's refresh tokens are single-use/
	// rotating, so one call succeeds and the other fails with invalid_grant
	// even though the credential was valid moments before.
	refreshMu sync.Mutex
}

// NewProviderWithConfig creates a new Trakt provider with custom config.
func NewProviderWithConfig(
	cfg base.ClientConfig,
	clientID, clientSecret, redirectURI string,
) *Provider {
	cfg.Name = "trakt"
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.trakt.tv"
	}

	p := &Provider{
		BaseClient:   base.NewBaseClient(cfg),
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURI:  redirectURI,
	}

	// Load token from disk on initialization
	p.loadTokenFromDisk()

	return p
}

// GetProviderType returns the provider type.
func (*Provider) GetProviderType() apiexternal_v2.ProviderType {
	return apiexternal_v2.ProviderTrakt
}

// GetProviderName returns the provider name.
func (*Provider) GetProviderName() string {
	return "trakt"
}

//
// Request Method Override for Auto Token Refresh
//

// MakeRequest overrides the BaseClient MakeRequest. Public endpoints (search,
// lookups, popular/trending/anticipated) only need the trakt-api-key header;
// user endpoints need a valid OAuth token, which is refreshed here if needed.
func (p *Provider) MakeRequest(
	ctx context.Context,
	method, endpoint string,
	body io.Reader,
	target any,
) error {
	auth := requiresAuth(endpoint)
	if auth {
		if err := p.EnsureValidToken(ctx); err != nil {
			return fmt.Errorf("trakt endpoint %s requires OAuth authentication: %w", endpoint, err)
		}
	}

	return p.makeRequestWithHeaders(ctx, method, endpoint, body, target, auth)
}

// requiresAuth reports whether a Trakt endpoint needs the user's OAuth token.
func requiresAuth(endpoint string) bool {
	return strings.HasPrefix(endpoint, "/users/") ||
		strings.HasPrefix(endpoint, "/sync/") ||
		strings.HasPrefix(endpoint, "/recommendations")
}

// makeRequestWithHeaders makes a request with Trakt-specific headers.
func (p *Provider) makeRequestWithHeaders(
	ctx context.Context,
	method, endpoint string,
	body io.Reader,
	target any,
	auth bool,
) error {
	// Build custom headers for Trakt API
	headers := map[string]string{
		"trakt-api-version": "2",
		"trakt-api-key":     p.clientID,
		"Content-Type":      "application/json",
	}

	if general := config.GetSettingsGeneral(); general != nil {
		headers["User-Agent"] = general.UserAgent
	}

	// Public endpoints get no Authorization header: a stale token would turn
	// a request that needs none into a 401.
	if auth {
		if token := p.GetCurrentToken(); token != nil && token.AccessToken != "" {
			headers["Authorization"] = fmt.Sprintf("Bearer %s", token.AccessToken)
		}
	}

	// Use BaseClient's MakeRequestWithHeaders for full infrastructure support
	return p.MakeRequestWithHeaders(
		ctx,
		method,
		endpoint,
		body,
		target,
		nil,
		headers,
	)
}

//
// Movie Methods
//

// SearchMovies searches for movies by title and optional year.
func (p *Provider) SearchMovies(
	ctx context.Context,
	query string,
	year int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	endpoint := fmt.Sprintf("/search/movie?query=%s", url.QueryEscape(query))
	if year > 0 {
		endpoint = logger.JoinStrings(endpoint, fmt.Sprintf("&years=%d", year))
	}

	var response traktSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertSearchResults(response, "trakt"), nil
}

// GetMovieByID retrieves detailed movie information by Trakt ID.
func (p *Provider) GetMovieByID(ctx context.Context, id int) (*apiexternal_v2.MovieDetails, error) {
	endpoint := fmt.Sprintf("/movies/%d?extended=full", id)

	var response traktMovieResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertMovieToDetails(&response), nil
}

// FindMovieByIMDbID finds movies by IMDb ID.
func (p *Provider) FindMovieByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	endpoint := fmt.Sprintf("/search/imdb/%s?type=movie", url.PathEscape(imdbID))

	var response traktSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	result := &apiexternal_v2.FindByIMDbResult{
		MovieResults: convertSearchResults(response, "trakt"),
	}

	return result, nil
}

// GetMovieExternalIDs retrieves external IDs for a movie.
func (p *Provider) GetMovieExternalIDs(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ExternalIDs, error) {
	endpoint := fmt.Sprintf("/movies/%d?extended=full", id)

	var response traktMovieResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertIDsToExternalIDs(response.IDs), nil
}

// GetMovieAlternativeTitles retrieves alternative titles (aliases) for a movie.
func (p *Provider) GetMovieAlternativeTitles(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.AlternativeTitle, error) {
	endpoint := fmt.Sprintf("/movies/%d/aliases", id)

	var response []traktAlias

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	// Convert Trakt aliases to AlternativeTitle format
	results := make([]apiexternal_v2.AlternativeTitle, len(response))
	for responseIndex := range response {
		alias := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.AlternativeTitle{
			Title:     alias.Title,
			ISO3166_1: alias.Country,
			Type:      "",
		}
	}

	return results, nil
}

// GetSeriesAlternativeTitles retrieves alternative titles (aliases) for a TV series.
func (p *Provider) GetSeriesAlternativeTitles(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.AlternativeTitle, error) {
	endpoint := fmt.Sprintf("/shows/%d/aliases", id)

	var response []traktAlias

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	// Convert Trakt aliases to AlternativeTitle format
	results := make([]apiexternal_v2.AlternativeTitle, len(response))
	for responseIndex := range response {
		alias := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.AlternativeTitle{
			Title:     alias.Title,
			ISO3166_1: alias.Country,
			Type:      "",
		}
	}

	return results, nil
}

//
// TV Series Methods
//

// SearchSeries searches for TV series by title and optional year.
func (p *Provider) SearchSeries(
	ctx context.Context,
	query string,
	year int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	endpoint := fmt.Sprintf("/search/show?query=%s", url.QueryEscape(query))
	if year > 0 {
		endpoint = logger.JoinStrings(endpoint, fmt.Sprintf("&years=%d", year))
	}

	var response traktSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertSearchToSeriesResults(response, "trakt"), nil
}

// GetSeriesByID retrieves detailed series information by Trakt ID.
func (p *Provider) GetSeriesByID(
	ctx context.Context,
	id int,
) (*apiexternal_v2.SeriesDetails, error) {
	endpoint := fmt.Sprintf("/shows/%d?extended=full", id)

	var response traktShowResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertShowToDetails(&response), nil
}

// FindSeriesByIMDbID finds TV series by IMDb ID.
func (p *Provider) FindSeriesByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	endpoint := fmt.Sprintf("/search/imdb/%s?type=show", url.PathEscape(imdbID))

	var response traktSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	result := &apiexternal_v2.FindByIMDbResult{
		TVResults: convertSearchToSeriesResults(response, "trakt"),
	}

	return result, nil
}

// FindSeriesByTVDbID finds TV series by TVDb ID.
func (p *Provider) FindSeriesByTVDbID(
	ctx context.Context,
	tvdbID int,
) (*apiexternal_v2.SeriesDetails, error) {
	endpoint := fmt.Sprintf("/search/tvdb/%d?type=show", tvdbID)

	var response traktSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	if len(response) == 0 || response[0].Show == nil {
		return nil, errors.New("show not found")
	}

	// Get full details using Trakt ID
	return p.GetSeriesByID(ctx, response[0].Show.IDs.Trakt)
}

// GetSeriesExternalIDs retrieves external IDs for a series.
func (p *Provider) GetSeriesExternalIDs(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ExternalIDs, error) {
	endpoint := fmt.Sprintf("/shows/%d?extended=full", id)

	var response traktShowResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertIDsToExternalIDs(response.IDs), nil
}

//
// Episode Methods
//

// GetAllSeasons retrieves all seasons for a series.
func (p *Provider) GetAllSeasons(
	ctx context.Context,
	seriesID int,
) ([]*apiexternal_v2.Season, error) {
	endpoint := fmt.Sprintf("/shows/%d/seasons?extended=full", seriesID)

	var response []traktSeasonResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	seasons := make([]*apiexternal_v2.Season, 0, len(response))
	for responseIndex := range response {
		seasons = append(seasons, convertSeasonToDetails(&response[responseIndex]))
	}

	return seasons, nil
}

// GetEpisodeDetails retrieves detailed information about an episode.
func (p *Provider) GetEpisodeDetails(
	ctx context.Context,
	seriesID int,
	seasonNumber int,
	episodeNumber int,
) (*apiexternal_v2.Episode, error) {
	endpoint := fmt.Sprintf(
		"/shows/%d/seasons/%d/episodes/%d?extended=full",
		seriesID,
		seasonNumber,
		episodeNumber,
	)

	var response traktEpisode

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertEpisodeToDetails(&response), nil
}

// GetSeasonEpisodes retrieves all episodes for a specific season.
func (p *Provider) GetSeasonEpisodes(
	ctx context.Context,
	seriesID int,
	seasonNumber int,
) ([]*apiexternal_v2.Episode, error) {
	endpoint := fmt.Sprintf("/shows/%d/seasons/%d?extended=full,episodes", seriesID, seasonNumber)

	var response []traktEpisode

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	episodes := make([]*apiexternal_v2.Episode, 0, len(response))
	for responseIndex := range response {
		episodes = append(episodes, convertEpisodeToDetails(&response[responseIndex]))
	}

	return episodes, nil
}

//
// Popular/Trending Methods
//

// GetPopularMovies retrieves popular movies.
func (p *Provider) GetPopularMovies(
	ctx context.Context,
	page, limit int,
	extraParams string,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/movies/popular?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertPopularMovies(response, page), nil
}

// GetPopularSeries retrieves popular TV series.
func (p *Provider) GetPopularSeries(
	ctx context.Context,
	page, limit int,
	extraParams string,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/shows/popular?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertPopularSeries(response, page), nil
}

// GetTrendingMovies retrieves trending movies.
func (p *Provider) GetTrendingMovies(
	ctx context.Context,
	page, limit int,
	extraParams string,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/movies/trending?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertPopularMovies(response, page), nil
}

// GetTrendingSeries retrieves trending TV series.
func (p *Provider) GetTrendingSeries(
	ctx context.Context,
	page, limit int,
	extraParams string,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/shows/trending?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertPopularSeries(response, page), nil
}

// GetUpcomingMovies retrieves upcoming movies.
func (p *Provider) GetUpcomingMovies(
	ctx context.Context,
	page, limit int,
	extraParams string,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/movies/anticipated?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertPopularMovies(response, page), nil
}

//
// Credits
//

// GetMovieCredits retrieves cast and crew information for a movie.
func (p *Provider) GetMovieCredits(ctx context.Context, id int) (*apiexternal_v2.Credits, error) {
	endpoint := fmt.Sprintf("/movies/%d/people", id)

	var response traktCreditsResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertCredits(&response), nil
}

// GetSeriesCredits retrieves cast and crew information for a series.
func (p *Provider) GetSeriesCredits(ctx context.Context, id int) (*apiexternal_v2.Credits, error) {
	endpoint := fmt.Sprintf("/shows/%d/people", id)

	var response traktCreditsResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return convertCredits(&response), nil
}

//
// Media Resources (Not supported by Trakt)
//

// GetMovieImages - Trakt doesn't provide images.
func (*Provider) GetMovieImages(
	_ context.Context,
	_ int,
) (*apiexternal_v2.ImageCollection, error) {
	return nil, errors.New("trakt does not provide image listings")
}

// GetSeriesImages - Trakt doesn't provide images.
func (*Provider) GetSeriesImages(
	_ context.Context,
	_ int,
) (*apiexternal_v2.ImageCollection, error) {
	return nil, errors.New("trakt does not provide image listings")
}

// GetMovieVideos retrieves the videos (trailers, clips, ...) of a movie.
func (p *Provider) GetMovieVideos(ctx context.Context, id int) ([]apiexternal_v2.Video, error) {
	return p.videos(ctx, fmt.Sprintf("/movies/%d/videos", id))
}

// GetSeriesVideos retrieves the videos (trailers, clips, ...) of a show.
func (p *Provider) GetSeriesVideos(ctx context.Context, id int) ([]apiexternal_v2.Video, error) {
	return p.videos(ctx, fmt.Sprintf("/shows/%d/videos", id))
}

// videos reads Trakt's video list; YouTube links become video keys.
func (p *Provider) videos(ctx context.Context, endpoint string) ([]apiexternal_v2.Video, error) {
	var response []struct {
		Title       string    `json:"title"`
		URL         string    `json:"url"`
		Site        string    `json:"site"`
		Type        string    `json:"type"`
		Official    bool      `json:"official"`
		Language    string    `json:"language"`
		PublishedAt time.Time `json:"published_at"`
	}

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	out := make([]apiexternal_v2.Video, 0, len(response))
	items := response
	for itemIndex := range items {
		v := items[itemIndex]
		key := youTubeKey(v.URL)
		if key == "" {
			continue
		}

		// Trakt's types are lower case ("trailer"); TMDB's capitalized.
		typ := logger.JoinStrings(strings.ToUpper(v.Type[:min(1, len(v.Type))]), v.Type[min(1, len(v.Type)):])

		out = append(out, apiexternal_v2.Video{
			Key: key, Name: v.Title, Site: "YouTube", Type: typ, Language: v.Language,
			Official: v.Official, PublishedAt: v.PublishedAt,
		})
	}

	return out, nil
}

// youTubeKey is the video id of a YouTube link ("" for other sites).
func youTubeKey(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}

	switch strings.TrimPrefix(u.Hostname(), "www.") {
	case "youtube.com", "m.youtube.com":
		return u.Query().Get("v")
	case "youtu.be":
		return strings.Trim(u.Path, "/")
	}

	return ""
}

//
// Recommendations
//

// GetSimilarMovies retrieves similar movies.
func (p *Provider) GetSimilarMovies(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	endpoint := fmt.Sprintf("/movies/%d/related?extended=full", id)

	var response []TraktMovie

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	results := make([]apiexternal_v2.MovieSearchResult, len(response))
	for responseIndex := range response {
		m := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.MovieSearchResult{
			ID:           m.IDs.Trakt,
			Title:        m.Title,
			Year:         m.Year,
			ReleaseDate:  parseTraktDate(m.Released),
			Overview:     m.Overview,
			VoteAverage:  m.Rating,
			ProviderName: "trakt",
		}
	}

	return results, nil
}

// GetSimilarSeries retrieves similar TV series.
func (p *Provider) GetSimilarSeries(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	endpoint := fmt.Sprintf("/shows/%d/related?extended=full", id)

	var response []TraktShow

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	results := make([]apiexternal_v2.SeriesSearchResult, len(response))
	for responseIndex := range response {
		s := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.SeriesSearchResult{
			ID:           s.IDs.Trakt,
			Name:         s.Title,
			FirstAirDate: parseTraktDate(s.FirstAired),
			Overview:     s.Overview,
			VoteAverage:  s.Rating,
			ProviderName: "trakt",
			TVDbID:       s.IDs.TVDB,
			IMDbID:       s.IDs.IMDB,
		}
	}

	return results, nil
}

// GetMovieRecommendations retrieves movie recommendations.
func (p *Provider) GetMovieRecommendations(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	endpoint := fmt.Sprintf("/movies/%d/recommendations?extended=full", id)

	var response []TraktMovie

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	results := make([]apiexternal_v2.MovieSearchResult, len(response))
	for responseIndex := range response {
		m := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.MovieSearchResult{
			ID:           m.IDs.Trakt,
			Title:        m.Title,
			Year:         m.Year,
			ReleaseDate:  parseTraktDate(m.Released),
			Overview:     m.Overview,
			VoteAverage:  m.Rating,
			ProviderName: "trakt",
		}
	}

	return results, nil
}

// GetSeriesRecommendations retrieves TV series recommendations.
func (p *Provider) GetSeriesRecommendations(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	endpoint := fmt.Sprintf("/shows/%d/recommendations?extended=full", id)

	var response []TraktShow

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	results := make([]apiexternal_v2.SeriesSearchResult, len(response))
	for responseIndex := range response {
		s := &response[responseIndex]

		results[responseIndex] = apiexternal_v2.SeriesSearchResult{
			ID:           s.IDs.Trakt,
			Name:         s.Title,
			FirstAirDate: parseTraktDate(s.FirstAired),
			Overview:     s.Overview,
			VoteAverage:  s.Rating,
			ProviderName: "trakt",
			TVDbID:       s.IDs.TVDB,
			IMDbID:       s.IDs.IMDB,
		}
	}

	return results, nil
}

//
// Trakt-specific methods (not in base MetadataProvider interface)
// These can be accessed via type assertion
//

// GetWatchlist retrieves user's watchlist (requires OAuth).
func (p *Provider) GetWatchlist(
	ctx context.Context,
	userID string,
	mediaType string,
) ([]TraktUserListItem, error) {
	endpoint := fmt.Sprintf("/users/%s/watchlist/%s?extended=full", userID, mediaType)

	var response traktPopularResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	results := make([]TraktUserListItem, 0, len(response))

	for responseIndex := range response {
		results = append(results, TraktUserListItem{
			Movie: response[responseIndex].Movie,
			Show:  response[responseIndex].Show,
		})
	}

	return results, nil
}

// GetTraktUserList retrieves items from a specific Trakt user list
// This is a provider-specific method not in the base interface.
func (p *Provider) GetTraktUserList(
	ctx context.Context,
	username, listname, listtype string,
) ([]TraktUserListItem, error) {
	endpoint := fmt.Sprintf("/users/%s/lists/%s/items/%s", username, listname, listtype)
	if listname == "watchlist" {
		endpoint = fmt.Sprintf("/users/%s/watchlist/%s?extended=full", username, listtype)
	}

	var response []TraktUserListItem

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return response, nil
}

// GetTraktSerieAnticipated retrieves anticipated TV series from Trakt
// This is a provider-specific method not in the base interface.
func (p *Provider) GetTraktSerieAnticipated(
	ctx context.Context,
	page, limit int,
	extraParams string,
) ([]traktAnticipatedItem, error) {
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("/shows/anticipated?page=%d&limit=%d&extended=full", page, limit)
	if extraParams != "" {
		endpoint = logger.JoinStrings(endpoint, "&", extraParams)
	}

	var response []traktAnticipatedItem

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response); err != nil {
		return nil, err
	}

	return response, nil
}

// RemoveMovieFromTraktUserList removes a movie from a Trakt user list
// This is a provider-specific method not in the base interface.
func (p *Provider) RemoveMovieFromTraktUserList(
	ctx context.Context,
	username, listname, imdbID string,
) error {
	endpoint := fmt.Sprintf("/users/%s/lists/%s/items/remove", username, listname)

	requestBody := map[string]any{
		"movies": []map[string]any{
			{
				"ids": map[string]any{
					"imdb": imdbID,
				},
			},
		},
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return errors.New(logger.JoinStrings("failed to marshal request body: ", err.Error()))
	}

	var response map[string]any

	if err := p.MakeRequest(
		ctx,
		"POST",
		endpoint,
		bytes.NewReader(bodyBytes),
		&response,
	); err != nil {
		return err
	}

	return nil
}

// RemoveSerieFromTraktUserList removes a TV series from a Trakt user list
// This is a provider-specific method not in the base interface.
func (p *Provider) RemoveSerieFromTraktUserList(
	ctx context.Context,
	username, listname string,
	tvdbID int,
) error {
	endpoint := fmt.Sprintf("/users/%s/lists/%s/items/remove", username, listname)

	requestBody := map[string]any{
		"shows": []map[string]any{
			{
				"ids": map[string]any{
					"tvdb": tvdbID,
				},
			},
		},
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return errors.New(logger.JoinStrings("failed to marshal request body: ", err.Error()))
	}

	var response map[string]any

	if err := p.MakeRequest(
		ctx,
		"POST",
		endpoint,
		bytes.NewReader(bodyBytes),
		&response,
	); err != nil {
		return err
	}

	return nil
}

//
// Token Persistence Methods
// These methods handle loading and saving tokens from/to disk
//

// getTokenFilePath returns the full path to the token file.
func (*Provider) getTokenFilePath() string {
	// Store token file in the config directory (same directory as config.toml)
	configDir := filepath.Dir(config.Configfile)
	return filepath.Join(configDir, tokenFileName)
}

// loadTokenFromDisk loads the OAuth token from disk on startup.
func (p *Provider) loadTokenFromDisk() {
	tokenPath := p.getTokenFilePath()

	// Check if token file exists
	if _, err := os.Stat(tokenPath); os.IsNotExist(err) {
		logger.Logtype(logger.StatusDebug, 1).
			Str("path", tokenPath).
			Msg("No existing Trakt token file found")

		return
	}

	// Read token file
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		logger.Logtype(logger.StatusWarning, 0).
			Err(err).
			Str("path", tokenPath).
			Msg("Failed to read Trakt token file")

		return
	}

	// Parse token
	var token apiexternal_v2.OAuthToken

	if err := json.Unmarshal(data, &token); err != nil {
		logger.Logtype(logger.StatusWarning, 0).
			Err(err).
			Str("path", tokenPath).
			Msg("Failed to parse Trakt token file")

		return
	}

	// Validate token has required fields
	if token.AccessToken == "" {
		logger.Logtype(logger.StatusWarning, 0).
			Str("path", tokenPath).
			Msg("Trakt token file contains empty access token")

		return
	}

	// Store token in memory
	p.tokenMutex.Lock()

	p.token = &token
	p.tokenMutex.Unlock()

	if token.IsValid() {
		logger.Logtype(logger.StatusInfo, 0).
			Time("expiry", token.Expiry).
			Str("path", tokenPath).
			Msg("Loaded valid Trakt token from disk")
	} else {
		logger.Logtype(logger.StatusWarning, 0).
			Time("expiry", token.Expiry).
			Str("path", tokenPath).
			Msg("Loaded expired Trakt token from disk - will refresh on first use")
	}
}

// saveTokenToDisk saves the OAuth token to disk for persistence.
func (p *Provider) saveTokenToDisk(token *apiexternal_v2.OAuthToken) error {
	if token == nil {
		return errors.New("cannot save nil token")
	}

	tokenPath := p.getTokenFilePath()

	// Ensure config directory exists
	configDir := filepath.Dir(tokenPath)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		logger.Logtype(logger.StatusError, 0).
			Err(err).
			Str("dir", configDir).
			Msg("Failed to create config directory for Trakt token")

		return errors.New(logger.JoinStrings("failed to create config directory: ", err.Error()))
	}

	// Marshal token to JSON with indentation for readability
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		logger.Logtype(logger.StatusError, 0).
			Err(err).
			Msg("Failed to marshal Trakt token to JSON")

		return errors.New(logger.JoinStrings("failed to marshal token: ", err.Error()))
	}

	// Write token to file with restricted permissions (0600 = owner read/write only)
	if err := os.WriteFile(tokenPath, data, 0o600); err != nil {
		logger.Logtype(logger.StatusError, 0).
			Err(err).
			Str("path", tokenPath).
			Msg("Failed to write Trakt token to disk")

		return errors.New(logger.JoinStrings("failed to write token file: ", err.Error()))
	}

	logger.Logtype(logger.StatusDebug, 1).
		Time("expiry", token.Expiry).
		Str("path", tokenPath).
		Msg("Saved Trakt token to disk")

	return nil
}

//
// OAuth Provider Interface Implementation
// These methods implement the OAuthProvider interface
//

// GetAuthorizationURL returns the URL to initiate OAuth authorization
//
// The state parameter should be a random string to prevent CSRF attacks.
// Store this state and verify it matches when the callback is received.
func (p *Provider) GetAuthorizationURL(state string) string {
	params := url.Values{}

	params.Set("response_type", "code")
	params.Set("client_id", p.clientID)
	params.Set("redirect_uri", p.redirectURI)

	if state != "" {
		params.Set("state", state)
	}

	return logger.JoinStrings("https://trakt.tv/oauth/authorize?", params.Encode())
}

// doTokenRequest makes a direct HTTP POST to Trakt's /oauth/token endpoint.
// It bypasses the circuit breaker and rate limiter because token operations
// are rare, user-initiated auth actions — not regular API calls.
// Returning the real Trakt error body on failure is intentional.
func (p *Provider) doTokenRequest(ctx context.Context, bodyBytes []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		"POST",
		"https://api.trakt.tv/oauth/token",
		bytes.NewReader(bodyBytes),
	)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("failed to create token request: ", err.Error()))
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("trakt-api-key", p.clientID)

	resp, err := p.GetHTTPClient().Do(req)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("token request failed: ", err.Error()))
	}

	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("failed to read token response: ", err.Error()))
	}

	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(
			logger.JoinStrings(
				"token request failed (HTTP ",
				strconv.Itoa(resp.StatusCode),
				"): ",
				string(respBody),
			),
		)
	}

	return respBody, nil
}

// ExchangeCodeForToken exchanges an authorization code for an access token.
func (p *Provider) ExchangeCodeForToken(
	ctx context.Context,
	code string,
) (*apiexternal_v2.OAuthToken, error) {
	requestBody := map[string]string{
		"code":          code,
		"client_id":     p.clientID,
		"client_secret": p.clientSecret,
		"redirect_uri":  p.redirectURI,
		"grant_type":    "authorization_code",
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("failed to marshal request: ", err.Error()))
	}

	respBody, err := p.doTokenRequest(ctx, bodyBytes)
	if err != nil {
		return nil, err
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
		CreatedAt    int64  `json:"created_at"`
	}

	if err := json.Unmarshal(respBody, &tokenResp); err != nil {
		return nil, errors.New(logger.JoinStrings("failed to decode token response: ", err.Error()))
	}

	// Calculate expiry time
	var expiry time.Time

	if tokenResp.ExpiresIn > 0 {
		expiry = time.Unix(tokenResp.CreatedAt, 0).
			Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
	}

	token := &apiexternal_v2.OAuthToken{
		AccessToken:  tokenResp.AccessToken,
		TokenType:    tokenResp.TokenType,
		RefreshToken: tokenResp.RefreshToken,
		Expiry:       expiry,
		Scope:        tokenResp.Scope,
	}

	// Store the token in memory
	if err := p.SetToken(token); err != nil {
		return nil, errors.New(logger.JoinStrings("failed to store token: ", err.Error()))
	}

	// Reset circuit breaker so previous auth failures don't block API calls
	p.ResetCircuitBreaker()

	// Save token to disk for persistence
	if err := p.saveTokenToDisk(token); err != nil {
		logger.Logtype(logger.StatusWarning, 0).
			Err(err).
			Msg("Failed to save Trakt token to disk after exchange")

		// Don't fail the exchange if save fails - token is still valid in memory
	}

	logger.Logtype(logger.StatusInfo, 0).
		Time("expiry", token.Expiry).
		Msg("Trakt token exchanged and saved successfully")

	return token, nil
}

// RefreshToken refreshes an expired access token using the refresh token.
func (p *Provider) RefreshToken(
	ctx context.Context,
	refreshToken string,
) (*apiexternal_v2.OAuthToken, error) {
	requestBody := map[string]string{
		"refresh_token": refreshToken,
		"client_id":     p.clientID,
		"client_secret": p.clientSecret,
		"redirect_uri":  p.redirectURI,
		"grant_type":    "refresh_token",
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return nil, errors.New(logger.JoinStrings("failed to marshal request: ", err.Error()))
	}

	respBody, err := p.doTokenRequest(ctx, bodyBytes)
	if err != nil {
		return nil, err
	}

	var tokenResp struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
		CreatedAt    int64  `json:"created_at"`
	}

	if err := json.Unmarshal(respBody, &tokenResp); err != nil {
		return nil, errors.New(logger.JoinStrings("failed to decode token response: ", err.Error()))
	}

	// Calculate expiry time
	var expiry time.Time

	if tokenResp.ExpiresIn > 0 {
		expiry = time.Unix(tokenResp.CreatedAt, 0).
			Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
	}

	token := &apiexternal_v2.OAuthToken{
		AccessToken:  tokenResp.AccessToken,
		TokenType:    tokenResp.TokenType,
		RefreshToken: tokenResp.RefreshToken,
		Expiry:       expiry,
		Scope:        tokenResp.Scope,
	}

	// Store the new token in memory
	if err := p.SetToken(token); err != nil {
		return nil, errors.New(logger.JoinStrings("failed to store refreshed token: ", err.Error()))
	}

	// Save token to disk for persistence
	if err := p.saveTokenToDisk(token); err != nil {
		logger.Logtype(logger.StatusWarning, 0).
			Err(err).
			Msg("Failed to save refreshed Trakt token to disk")

		// Don't fail the refresh if save fails - token is still valid in memory
	}

	logger.Logtype(logger.StatusInfo, 0).
		Time("expiry", token.Expiry).
		Msg("Trakt token refreshed and saved successfully")

	return token, nil
}

// RevokeToken revokes an access token.
func (p *Provider) RevokeToken(_ context.Context, _ string) error {
	// Trakt doesn't have a dedicated revoke endpoint in their public API
	// Clear the token locally
	p.tokenMutex.Lock()

	p.token = nil
	p.tokenMutex.Unlock()

	// Remove token file from disk
	tokenPath := p.getTokenFilePath()
	if err := os.Remove(tokenPath); err != nil && !os.IsNotExist(err) {
		logger.Logtype(logger.StatusWarning, 0).
			Err(err).
			Str("path", tokenPath).
			Msg("Failed to remove Trakt token file")

		// Don't fail the revoke if file removal fails
	} else {
		logger.Logtype(logger.StatusDebug, 1).
			Str("path", tokenPath).
			Msg("Removed Trakt token file")
	}

	logger.Logtype(logger.StatusInfo, 0).Msg("Trakt token revoked (cleared locally)")

	return nil
}

// GetCurrentToken returns the current OAuth token.
func (p *Provider) GetCurrentToken() *apiexternal_v2.OAuthToken {
	p.tokenMutex.RLock()
	defer p.tokenMutex.RUnlock()

	return p.token
}

// SetToken sets the OAuth token.
func (p *Provider) SetToken(token *apiexternal_v2.OAuthToken) error {
	p.tokenMutex.Lock()
	defer p.tokenMutex.Unlock()

	p.token = token

	return nil
}

// IsAuthenticated checks if the provider has a valid token.
func (p *Provider) IsAuthenticated() bool {
	token := p.GetCurrentToken()
	return token != nil && token.IsValid()
}

// EnsureValidToken checks if the current token is valid and refreshes if needed
//
// This is a helper method that should be called before making authenticated API requests.
func (p *Provider) EnsureValidToken(ctx context.Context) error {
	token := p.GetCurrentToken()
	if token == nil {
		return errors.New("no token available - please authenticate first")
	}

	if token.IsValid() && !token.NeedsRefresh() {
		return nil
	}

	// Serialize the whole check-then-refresh sequence - see refreshMu's doc
	// comment. Re-check after acquiring the lock in case a racing caller
	// already refreshed the token while this one was waiting.
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	token = p.GetCurrentToken()
	if token == nil {
		return errors.New("no token available - please authenticate first")
	}

	if !token.IsValid() {
		if token.RefreshToken == "" {
			return errors.New("token expired and no refresh token available")
		}

		// Token is expired, try to refresh
		_, err := p.RefreshToken(ctx, token.RefreshToken)

		return err
	}

	// Check if token still needs refresh soon (may already have been
	// refreshed by a racing caller between the first check and this lock).
	if token.NeedsRefresh() && token.RefreshToken != "" {
		// Attempt to refresh proactively
		_, err := p.RefreshToken(ctx, token.RefreshToken)
		if err != nil {
			logger.Logtype(logger.StatusWarning, 0).
				Err(err).
				Msg("Failed to proactively refresh Trakt token")

			// Don't fail - current token is still valid
		}
	}

	return nil
}

// AddToTraktList adds movies (by IMDb ID) and shows (by TVDB ID) to a list
// of the authorized user, or to its watchlist (listname "watchlist"). It
// returns how many Trakt added.
func (p *Provider) AddToTraktList(
	ctx context.Context,
	username, listname string,
	imdbIDs []string,
	tvdbIDs []int,
) (int, error) {
	endpoint := fmt.Sprintf("/users/%s/lists/%s/items", username, listname)
	if listname == "watchlist" {
		endpoint = "/sync/watchlist"
	}

	body := map[string]any{}

	if len(imdbIDs) > 0 {
		movies := make([]map[string]any, 0, len(imdbIDs))
		for imdbIDIndex := range imdbIDs {
			id := imdbIDs[imdbIDIndex]
			movies = append(movies, map[string]any{"ids": map[string]any{"imdb": id}})
		}

		body["movies"] = movies
	}

	if len(tvdbIDs) > 0 {
		shows := make([]map[string]any, 0, len(tvdbIDs))
		for idIndex := range tvdbIDs {
			shows = append(shows, map[string]any{"ids": map[string]any{"tvdb": tvdbIDs[idIndex]}})
		}

		body["shows"] = shows
	}

	if len(body) == 0 {
		return 0, nil
	}

	b, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}

	var response struct {
		Added struct {
			Movies int `json:"movies"`
			Shows  int `json:"shows"`
		} `json:"added"`
	}

	if err := p.MakeRequest(ctx, "POST", endpoint, bytes.NewReader(b), &response); err != nil {
		return 0, err
	}

	return response.Added.Movies + response.Added.Shows, nil
}
