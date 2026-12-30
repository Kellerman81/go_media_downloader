package tmdb

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/slidingwindow"
	"github.com/goccy/go-json"
)

//
// TMDB Provider - Fully Typed Implementation
// Zero interface{} or any in public methods
//

// Provider implements the MetadataProvider interface for TMDB.
type Provider struct {
	baseClient *base.BaseClient
	baseURL    string
	apiKey     string
	headers    map[string]string // pre-allocated, constant across all requests
	language   string            // added to every GET as language= (WithLanguage); "" TMDB's default, English
	fallback   string            // asked again in this language when TMDB finds nothing (WithFallbackLanguage)
}

// WithFallbackLanguage returns the provider that, when a lookup finds
// nothing (HTTP 404 or no results), asks TMDB once more in lang: a media
// group's metadata_language. English and "" ask only once.
func (p *Provider) WithFallbackLanguage(lang string) *Provider {
	if p == nil {
		return nil
	}

	cp := *p
	if !strings.HasPrefix(lang, "en") {
		cp.fallback = lang
	}

	return &cp
}

// WithLanguage returns the provider asking for texts in lang (ISO 639-1
// such as "de", or "de-DE"): titles, overviews and taglines come in that
// language where TMDB has them. The copy shares the client and its limits.
func (p *Provider) WithLanguage(lang string) *Provider {
	if p == nil {
		return nil
	}

	cp := *p

	cp.language = lang

	return &cp
}

// NewProviderWithConfig creates a new TMDB metadata provider with full configuration including
// rate limiting, timeout settings, circuit breaker, and TLS verification options.
func NewProviderWithConfig(config base.ClientConfig, apiKey string) *Provider {
	// Set default timeout if not specified
	if config.Timeout == 0 {
		config.Timeout = 30 * time.Second
	}

	// Set default base URL if not specified
	if config.BaseURL == "" {
		config.BaseURL = "https://api.themoviedb.org/3"
	}

	// TMDB has two credentials: the API Read Access Token (a JWT, sent as
	// Bearer; the v4 list calls need it) and the short API Key, which TMDB
	// refuses as Bearer and takes only as the api_key parameter.
	headers := map[string]string{"Accept": "application/json"}

	if IsReadAccessToken(apiKey) {
		headers["Authorization"] = logger.JoinStrings("Bearer ", apiKey)
	} else if apiKey != "" {
		config.AuthType = base.AuthAPIKeyURL
		config.APIKey = apiKey
		config.APIKeyParam = "api_key"
	}

	// Create base client with full infrastructure (rate limiting, circuit breaker, etc.)
	baseClient := base.NewBaseClient(config)

	return &Provider{
		apiKey:     apiKey,
		baseClient: baseClient,
		baseURL:    config.BaseURL,
		headers:    headers,
	}
}

// IsReadAccessToken reports whether key is TMDB's API Read Access Token (a
// JWT: three dot-separated parts), not the short API Key.
func IsReadAccessToken(key string) bool {
	return strings.HasPrefix(key, "eyJ") && strings.Count(key, ".") == 2
}

// GetProviderType returns the provider type.
func (*Provider) GetProviderType() apiexternal_v2.ProviderType {
	return apiexternal_v2.ProviderTMDb
}

// GetProviderName returns the provider name.
func (*Provider) GetProviderName() string {
	return "tmdb"
}

//
// Movie Methods - Fully Typed
//

// SearchMovies searches for movies by title and optional year.
func (p *Provider) SearchMovies(
	ctx context.Context,
	query string,
	year int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	reqURL := fmt.Sprintf("%s/search/movie?query=%s", p.baseURL, url.QueryEscape(query))
	if year > 0 {
		reqURL = logger.JoinStrings(reqURL, fmt.Sprintf("&year=%d", year))
	}

	var response struct {
		Results []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertMovieSearchResults(response.Results), nil
}

// GetMovieByID retrieves detailed movie information by TMDB ID.
func (p *Provider) GetMovieByID(ctx context.Context, id int) (*apiexternal_v2.MovieDetails, error) {
	reqURL := fmt.Sprintf(
		"%s/movie/%d?append_to_response=alternative_titles,credits,recommendations,similar,release_dates",
		p.baseURL,
		id,
	)

	var response tmdbMovieDetails

	if err := p.request(ctx, reqURL, &response, nil); err != nil {
		return nil, err
	}

	return convertMovieDetails(&response), nil
}

// FindMovieByIMDbID finds movies by IMDb ID.
func (p *Provider) FindMovieByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	reqURL := fmt.Sprintf("%s/find/%s?external_source=imdb_id", p.baseURL, url.PathEscape(imdbID))

	var response struct {
		MovieResults []tmdbMovieSearchResult  `json:"movie_results"`
		TVResults    []tmdbSeriesSearchResult `json:"tv_results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.MovieResults) == 0 && len(response.TVResults) == 0 },
	); err != nil {
		return nil, err
	}

	return &apiexternal_v2.FindByIMDbResult{
		MovieResults: convertMovieSearchResults(response.MovieResults),
		TVResults:    convertSeriesSearchResults(response.TVResults),
	}, nil
}

// GetMovieExternalIDs retrieves external IDs for a movie.
func (p *Provider) GetMovieExternalIDs(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ExternalIDs, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/external_ids", p.baseURL, id)

	var response tmdbExternalIDs

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertExternalIDs(&response, id), nil
}

//
// TV Series Methods - Fully Typed
//

// SearchSeries searches for TV series by title and optional year.
func (p *Provider) SearchSeries(
	ctx context.Context,
	query string,
	year int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	reqURL := fmt.Sprintf("%s/search/tv?query=%s", p.baseURL, url.QueryEscape(query))
	if year > 0 {
		reqURL = logger.JoinStrings(reqURL, fmt.Sprintf("&first_air_date_year=%d", year))
	}

	var response struct {
		Results []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertSeriesSearchResults(response.Results), nil
}

// GetSeriesByID retrieves detailed series information by TMDB ID.
func (p *Provider) GetSeriesByID(
	ctx context.Context,
	id int,
) (*apiexternal_v2.SeriesDetails, error) {
	reqURL := fmt.Sprintf(
		"%s/tv/%d?append_to_response=alternative_titles,credits,external_ids,recommendations,similar,content_ratings",
		p.baseURL,
		id,
	)

	var response tmdbSeriesDetails

	if err := p.request(ctx, reqURL, &response, nil); err != nil {
		return nil, err
	}

	return convertSeriesDetails(&response), nil
}

// FindSeriesByIMDbID finds TV series by IMDb ID.
func (p *Provider) FindSeriesByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	// Use the same find endpoint as movies
	return p.FindMovieByIMDbID(ctx, imdbID)
}

// FindSeriesByTVDbID finds TV series by TVDb ID.
func (p *Provider) FindSeriesByTVDbID(
	ctx context.Context,
	tvdbID int,
) (*apiexternal_v2.SeriesDetails, error) {
	reqURL := fmt.Sprintf("%s/find/%d?external_source=tvdb_id", p.baseURL, tvdbID)

	var response struct {
		TVResults []tmdbSeriesSearchResult `json:"tv_results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.TVResults) == 0 },
	); err != nil {
		return nil, err
	}

	if len(response.TVResults) == 0 {
		return nil, fmt.Errorf("no series found with TVDb ID %d: %w", tvdbID, logger.ErrNotFound)
	}

	// Get full details for the first result
	return p.GetSeriesByID(ctx, response.TVResults[0].ID)
}

// GetSeriesExternalIDs retrieves external IDs for a TV series.
func (p *Provider) GetSeriesExternalIDs(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ExternalIDs, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/external_ids", p.baseURL, id)

	var response tmdbExternalIDs

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertExternalIDs(&response, id), nil
}

// TVExternalIDs represents external IDs for a TV show from TMDB.
type TVExternalIDs struct {
	ID          int    `json:"id"`
	IMDbID      string `json:"imdb_id"`
	TVDbID      int    `json:"tvdb_id"`
	FacebookID  string `json:"facebook_id,omitempty"`
	InstagramID string `json:"instagram_id,omitempty"`
	TwitterID   string `json:"twitter_id,omitempty"`
}

// GetTVExternal retrieves external IDs (IMDB, TVDB, etc.) for a TV show
// Maps to TMDB API v3 endpoint: /tv/{tv_id}/external_ids.
func (p *Provider) GetTVExternal(ctx context.Context, tvID int) (*TVExternalIDs, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/external_ids", p.baseURL, tvID)

	var response tmdbExternalIDs

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, errors.New(logger.JoinStrings("failed to get TV external IDs: ", err.Error()))
	}

	return &TVExternalIDs{
		ID:          tvID,
		IMDbID:      response.IMDbID,
		TVDbID:      response.TVDbID,
		FacebookID:  response.FacebookID,
		InstagramID: response.InstagramID,
		TwitterID:   response.TwitterID,
	}, nil
}

//
// Episode Methods
//

// GetEpisodeDetails retrieves detailed information about an episode.
func (p *Provider) GetEpisodeDetails(
	ctx context.Context,
	seriesID int,
	seasonNumber int,
	episodeNumber int,
) (*apiexternal_v2.Episode, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/season/%d/episode/%d?append_to_response=credits",
		p.baseURL, seriesID, seasonNumber, episodeNumber)

	var response tmdbEpisode

	if err := p.request(ctx, reqURL, &response, nil); err != nil {
		return nil, err
	}

	return convertEpisode(&response), nil
}

//
// Popular/Trending Methods
//

// GetPopularMovies retrieves popular movies.
func (p *Provider) GetPopularMovies(
	ctx context.Context,
	page int,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	reqURL := fmt.Sprintf("%s/movie/popular?page=%d", p.baseURL, page)

	var response struct {
		Page         int                     `json:"page"`
		TotalPages   int                     `json:"total_pages"`
		TotalResults int                     `json:"total_results"`
		Results      []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularMoviesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertMovieSearchResults(response.Results),
	}, nil
}

// GetPopularSeries retrieves popular TV series.
func (p *Provider) GetPopularSeries(
	ctx context.Context,
	page int,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	reqURL := fmt.Sprintf("%s/tv/popular?page=%d", p.baseURL, page)

	var response struct {
		Page         int                      `json:"page"`
		TotalPages   int                      `json:"total_pages"`
		TotalResults int                      `json:"total_results"`
		Results      []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularSeriesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertSeriesSearchResults(response.Results),
	}, nil
}

// GetTrendingMovies retrieves trending movies.
func (p *Provider) GetTrendingMovies(
	ctx context.Context,
	page int,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	reqURL := fmt.Sprintf("%s/trending/movie/week?page=%d", p.baseURL, page)

	var response struct {
		Page         int                     `json:"page"`
		TotalPages   int                     `json:"total_pages"`
		TotalResults int                     `json:"total_results"`
		Results      []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularMoviesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertMovieSearchResults(response.Results),
	}, nil
}

// GetTrendingSeries retrieves trending TV series.
func (p *Provider) GetTrendingSeries(
	ctx context.Context,
	page int,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	reqURL := fmt.Sprintf("%s/trending/tv/week?page=%d", p.baseURL, page)

	var response struct {
		Page         int                      `json:"page"`
		TotalPages   int                      `json:"total_pages"`
		TotalResults int                      `json:"total_results"`
		Results      []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularSeriesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertSeriesSearchResults(response.Results),
	}, nil
}

// GetUpcomingMovies retrieves upcoming movies.
func (p *Provider) GetUpcomingMovies(
	ctx context.Context,
	page int,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	reqURL := fmt.Sprintf("%s/movie/upcoming?page=%d", p.baseURL, page)

	var response struct {
		Page         int                     `json:"page"`
		TotalPages   int                     `json:"total_pages"`
		TotalResults int                     `json:"total_results"`
		Results      []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularMoviesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertMovieSearchResults(response.Results),
	}, nil
}

//
// Alternative Titles
//

// GetMovieAlternativeTitles retrieves alternative titles for a movie.
func (p *Provider) GetMovieAlternativeTitles(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.AlternativeTitle, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/alternative_titles", p.baseURL, id)

	var response struct {
		Titles []tmdbAlternativeTitle `json:"titles"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertAlternativeTitles(response.Titles), nil
}

// GetSeriesAlternativeTitles retrieves alternative titles for a TV series.
func (p *Provider) GetSeriesAlternativeTitles(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.AlternativeTitle, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/alternative_titles", p.baseURL, id)

	var response struct {
		Results []tmdbAlternativeTitle `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return convertAlternativeTitles(response.Results), nil
}

//
// Credits
//

// GetMovieCredits retrieves credits for a movie.
func (p *Provider) GetMovieCredits(ctx context.Context, id int) (*apiexternal_v2.Credits, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/credits", p.baseURL, id)

	var response tmdbCredits

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Cast) == 0 && len(response.Crew) == 0 },
	); err != nil {
		return nil, err
	}

	return convertCredits(&response), nil
}

// GetSeriesCredits retrieves credits for a TV series.
func (p *Provider) GetSeriesCredits(ctx context.Context, id int) (*apiexternal_v2.Credits, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/credits", p.baseURL, id)

	var response tmdbCredits

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Cast) == 0 && len(response.Crew) == 0 },
	); err != nil {
		return nil, err
	}

	return convertCredits(&response), nil
}

//
// Media Resources
//

// GetMovieImages retrieves images for a movie.
func (p *Provider) GetMovieImages(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ImageCollection, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/images", p.baseURL, id)

	var response tmdbImageCollection

	if err := p.request(ctx, reqURL, &response, func() bool {
		return len(response.Backdrops) == 0 && len(response.Posters) == 0 &&
			len(response.Logos) == 0
	}); err != nil {
		return nil, err
	}

	return convertImageCollection(&response), nil
}

// GetSeriesImages retrieves images for a TV series.
func (p *Provider) GetSeriesImages(
	ctx context.Context,
	id int,
) (*apiexternal_v2.ImageCollection, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/images", p.baseURL, id)

	var response tmdbImageCollection

	if err := p.request(ctx, reqURL, &response, func() bool {
		return len(response.Backdrops) == 0 && len(response.Posters) == 0 &&
			len(response.Logos) == 0
	}); err != nil {
		return nil, err
	}

	return convertImageCollection(&response), nil
}

// videoLanguages is the query asking for videos in these languages.
func videoLanguages(languages []string) string {
	if len(languages) == 0 {
		return ""
	}

	return logger.JoinStrings(
		"?include_video_language=",
		url.QueryEscape(logger.JoinStringsSep(languages, ",")),
	)
}

// GetMovieVideos retrieves videos for a movie, in the given languages
// (ISO 639-1; TMDB's default without).
func (p *Provider) GetMovieVideos(
	ctx context.Context,
	id int,
	languages ...string,
) ([]apiexternal_v2.Video, error) {
	reqURL := logger.JoinStrings(
		fmt.Sprintf("%s/movie/%d/videos", p.baseURL, id),
		videoLanguages(languages),
	)

	var response struct {
		Results []tmdbVideo `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertVideos(response.Results), nil
}

// GetSeriesVideos retrieves videos for a TV series, in the given languages
// (ISO 639-1; TMDB's default without).
func (p *Provider) GetSeriesVideos(
	ctx context.Context,
	id int,
	languages ...string,
) ([]apiexternal_v2.Video, error) {
	reqURL := logger.JoinStrings(
		fmt.Sprintf("%s/tv/%d/videos", p.baseURL, id),
		videoLanguages(languages),
	)

	var response struct {
		Results []tmdbVideo `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertVideos(response.Results), nil
}

//
// Recommendations and Similar
//

// GetSimilarMovies retrieves similar movies.
func (p *Provider) GetSimilarMovies(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/similar", p.baseURL, id)

	var response struct {
		Results []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertMovieSearchResults(response.Results), nil
}

// GetSimilarSeries retrieves similar TV series.
func (p *Provider) GetSimilarSeries(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/similar", p.baseURL, id)

	var response struct {
		Results []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertSeriesSearchResults(response.Results), nil
}

// GetMovieRecommendations retrieves movie recommendations.
func (p *Provider) GetMovieRecommendations(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.MovieSearchResult, error) {
	reqURL := fmt.Sprintf("%s/movie/%d/recommendations", p.baseURL, id)

	var response struct {
		Results []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertMovieSearchResults(response.Results), nil
}

// GetSeriesRecommendations retrieves TV series recommendations.
func (p *Provider) GetSeriesRecommendations(
	ctx context.Context,
	id int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	reqURL := fmt.Sprintf("%s/tv/%d/recommendations", p.baseURL, id)

	var response struct {
		Results []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return convertSeriesSearchResults(response.Results), nil
}

//
// Provider-Specific Methods (not in base MetadataProvider interface)
// These can be accessed via type assertion
//

// GetTMDBList retrieves a TMDB list by ID
// This is a provider-specific method not in the base interface.
func (p *Provider) GetTMDBList(
	ctx context.Context,
	listID int,
	page int,
) (*TMDBListResponse, error) {
	if page < 1 {
		page = 1
	}

	// Auth is sent as a header, so this is the only query string on the URL.
	reqURL := fmt.Sprintf("%s/list/%d?page=%d", p.baseURL, listID, page)

	var response TMDBListResponse

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	return &response, nil
}

// RemoveFromTMDBList removes a movie from a TMDB list
// This is a provider-specific method not in the base interface.
func (p *Provider) RemoveFromTMDBList(ctx context.Context, listID int, mediaID int) error {
	reqURL := fmt.Sprintf("%s/list/%d/remove_item", p.baseURL, listID)

	// Create request body
	requestBody := map[string]any{
		"media_id": mediaID,
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return errors.New(logger.JoinStrings("failed to marshal request: ", err.Error()))
	}

	headers := map[string]string{"Content-Type": "application/json"}
	maps.Copy(headers, p.headers)

	return p.baseClient.MakeRequestWithHeaders(
		ctx,
		"POST",
		reqURL,
		bytes.NewReader(bodyBytes),
		nil,
		func(resp *http.Response) error {
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
				return errors.New(
					logger.JoinStrings("TMDB API returned status ", strconv.Itoa(resp.StatusCode)),
				)
			}

			return nil
		},
		headers,
	)
}

//
// Discover Methods - Provider-specific methods for dynamic content discovery
//

// DiscoverMovies searches for movies using TMDB Discover API with filter parameters.
// The params string should be in URL query format (e.g., "sort_by=popularity.desc&vote_average.gte=7").
// Returns paginated results matching the discover criteria.
//
// Common discover parameters include:
//   - sort_by: popularity.desc, vote_average.desc, release_date.desc, etc.
//   - with_genres: Comma-separated genre IDs (28=Action, 12=Adventure, etc.)
//   - vote_average.gte/lte: Filter by vote average rating
//   - vote_count.gte: Minimum vote count
//   - release_date.gte/lte: Filter by release date
//   - primary_release_year: Filter by specific year
//
// See TMDB API docs: https://developer.themoviedb.org/reference/discover-movie
func (p *Provider) DiscoverMovies(
	ctx context.Context,
	params string,
	page int,
) (*apiexternal_v2.PopularMoviesResponse, error) {
	// Build the discover URL with pagination
	reqURL := fmt.Sprintf("%s/discover/movie?page=%d", p.baseURL, page)

	// Append custom filter parameters if provided
	if params != "" {
		// Remove leading & or ? if present
		params = strings.TrimPrefix(params, "&")
		params = strings.TrimPrefix(params, "?")

		reqURL = logger.JoinStrings(reqURL, "&", params)
	}

	var response struct {
		Page         int                     `json:"page"`
		TotalPages   int                     `json:"total_pages"`
		TotalResults int                     `json:"total_results"`
		Results      []tmdbMovieSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularMoviesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertMovieSearchResults(response.Results),
	}, nil
}

// DiscoverTV searches for TV shows using TMDB Discover API with filter parameters.
// The params string should be in URL query format (e.g., "sort_by=popularity.desc&vote_average.gte=7").
// Returns paginated results matching the discover criteria.
//
// Common discover parameters include:
//   - sort_by: popularity.desc, vote_average.desc, first_air_date.desc, etc.
//   - with_genres: Comma-separated genre IDs (28=Action, 12=Adventure, etc.)
//   - vote_average.gte/lte: Filter by vote average rating
//   - vote_count.gte: Minimum vote count
//   - first_air_date.gte/lte: Filter by first air date
//   - first_air_date_year: Filter by specific year
//
// See TMDB API docs: https://developer.themoviedb.org/reference/discover-tv
func (p *Provider) DiscoverTV(
	ctx context.Context,
	params string,
	page int,
) (*apiexternal_v2.PopularSeriesResponse, error) {
	// Build the discover URL with pagination
	reqURL := fmt.Sprintf("%s/discover/tv?page=%d", p.baseURL, page)

	// Append custom filter parameters if provided
	if params != "" {
		// Remove leading & or ? if present
		params = strings.TrimPrefix(params, "&")
		params = strings.TrimPrefix(params, "?")

		reqURL = logger.JoinStrings(reqURL, "&", params)
	}

	var response struct {
		Page         int                      `json:"page"`
		TotalPages   int                      `json:"total_pages"`
		TotalResults int                      `json:"total_results"`
		Results      []tmdbSeriesSearchResult `json:"results"`
	}

	if err := p.request(
		ctx,
		reqURL,
		&response,
		func() bool { return len(response.Results) == 0 },
	); err != nil {
		return nil, err
	}

	return &apiexternal_v2.PopularSeriesResponse{
		Page:         response.Page,
		TotalPages:   response.TotalPages,
		TotalResults: response.TotalResults,
		Results:      convertSeriesSearchResults(response.Results),
	}, nil
}

//
// HTTP Helper
//

// request is makeRequest asking again in the fallback language when the
// answer is a 404 or empty (empty: nil for "only a 404 is nothing"). The
// target is cleared before the second answer is read into it.
func (p *Provider) request(
	ctx context.Context,
	reqURL string,
	target any,
	empty func() bool,
) error {
	err := p.makeRequest(ctx, reqURL, target)
	if p.fallback == "" || p.language != "" {
		return err
	}

	switch {
	case err != nil && !strings.Contains(err.Error(), "HTTP 404"):
		return err
	case err == nil && (empty == nil || !empty()):
		return nil
	}

	reflect.ValueOf(target).Elem().SetZero()

	return p.WithLanguage(p.fallback).makeRequest(ctx, reqURL, target)
}

// makeRequest performs an HTTP GET request and decodes the JSON response
// Uses the base client for rate limiting, circuit breaker, and other infrastructure
// Automatically adds Bearer token authentication via Authorization header.
func (p *Provider) makeRequest(ctx context.Context, reqURL string, target any) error {
	// Extract just the path from the full URL
	// TMDB URLs come in as full URLs like "https://api.themoviedb.org/3/search/movie?..."
	// We need to extract the path AFTER "/3/" since BaseURL already includes "/3"
	endpoint := reqURL
	if _, after, ok := strings.Cut(reqURL, "/3/"); ok {
		// Extract everything AFTER "/3/", not including "/3/"
		endpoint = after // +3 to skip over "/3/"
	}

	if p.language != "" && !strings.Contains(endpoint, "?language=") &&
		!strings.Contains(endpoint, "&language=") {
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}

		endpoint = logger.JoinStrings(endpoint, sep, "language=", url.QueryEscape(p.language))
	}

	return p.baseClient.MakeRequestWithHeaders(
		ctx,
		"GET",
		logger.JoinStrings("/", endpoint),
		nil,
		target,
		nil,
		p.headers,
	)
}

// GetRateLimiter returns the underlying hourly sliding-window rate limiter.
// Callers can use Check() on it to determine how long to wait before the next request.
func (p *Provider) GetRateLimiter() *slidingwindow.Limiter {
	return p.baseClient.GetRateLimiter()
}

// Helper function to convert year from release date.
func extractYear(dateStr string) int {
	if dateStr == "" {
		return 0
	}

	if len(dateStr) >= 4 {
		if year, err := strconv.Atoi(dateStr[:4]); err == nil {
			return year
		}
	}

	return 0
}

// MovieCollection is a TMDB collection (a film series) with its movies.
type MovieCollection struct {
	ID    int              `json:"id"`
	Name  string           `json:"name"`
	Parts []CollectionPart `json:"parts"`
}

// CollectionPart is a movie of a collection.
type CollectionPart struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	ReleaseDate string `json:"release_date"`
}

// GetMovieCollectionID returns the collection a movie belongs to (0: none).
func (p *Provider) GetMovieCollectionID(ctx context.Context, movieID int) (int, string, error) {
	type responseCollection struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}

	var response struct {
		Collection *responseCollection `json:"belongs_to_collection"`
	}

	if err := p.makeRequest(
		ctx,
		fmt.Sprintf("%s/movie/%d", p.baseURL, movieID),
		&response,
	); err != nil {
		return 0, "", err
	}

	if response.Collection == nil {
		return 0, "", nil
	}

	return response.Collection.ID, response.Collection.Name, nil
}

// GetCollection returns a collection with its movies, oldest first.
func (p *Provider) GetCollection(ctx context.Context, id int) (*MovieCollection, error) {
	var response MovieCollection

	if err := p.makeRequest(
		ctx,
		fmt.Sprintf("%s/collection/%d", p.baseURL, id),
		&response,
	); err != nil {
		return nil, err
	}

	slices.SortStableFunc(response.Parts, func(a, b CollectionPart) int {
		// Unreleased parts (no date yet) go last.
		return strings.Compare(cmp.Or(a.ReleaseDate, "9999"), cmp.Or(b.ReleaseDate, "9999"))
	})

	return &response, nil
}

// Review is a user review of a movie or series.
type Review struct {
	Author    string  `json:"author"`
	Rating    float64 `json:"rating"` // 0-10, 0 = none
	Content   string  `json:"content"`
	CreatedAt string  `json:"created_at"`
	URL       string  `json:"url"`
}

// GetMovieReviews retrieves the reviews of a movie (first page).
func (p *Provider) GetMovieReviews(ctx context.Context, id int) ([]Review, error) {
	return p.reviews(ctx, fmt.Sprintf("%s/movie/%d/reviews", p.baseURL, id))
}

// GetSeriesReviews retrieves the reviews of a TV series (first page).
func (p *Provider) GetSeriesReviews(ctx context.Context, id int) ([]Review, error) {
	return p.reviews(ctx, fmt.Sprintf("%s/tv/%d/reviews", p.baseURL, id))
}

func (p *Provider) reviews(ctx context.Context, reqURL string) ([]Review, error) {
	type responseResultsAuthorDetails struct {
		Rating *float64 `json:"rating"`
	}

	type responseResults struct {
		Author        string                       `json:"author"`
		AuthorDetails responseResultsAuthorDetails `json:"author_details"`
		Content       string                       `json:"content"`
		CreatedAt     string                       `json:"created_at"`
		URL           string                       `json:"url"`
	}

	var response struct {
		Results []responseResults `json:"results"`
	}

	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	out := make([]Review, 0, len(response.Results))
	items := response.Results

	for itemIndex := range items {
		r := items[itemIndex]
		rv := Review{Author: r.Author, Content: r.Content, CreatedAt: r.CreatedAt, URL: r.URL}

		if r.AuthorDetails.Rating != nil {
			rv.Rating = *r.AuthorDetails.Rating
		}

		out = append(out, rv)
	}

	return out, nil
}
