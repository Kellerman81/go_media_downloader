package omdb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

//
// OMDB Provider - Open Movie Database
// Fully typed implementation with BaseClient infrastructure
//

// Provider implements the MetadataProvider interface for OMDB.
type Provider struct {
	*base.BaseClient
}

// NewProviderWithConfig creates a new OMDB provider with custom config.
func NewProviderWithConfig(config base.ClientConfig) *Provider {
	config.Name = "omdb"
	if config.BaseURL == "" {
		config.BaseURL = "https://www.omdbapi.com"
	}

	return &Provider{
		BaseClient: base.NewBaseClient(config),
	}
}

// GetProviderType returns the provider type.
func (*Provider) GetProviderType() apiexternal_v2.ProviderType {
	return apiexternal_v2.ProviderOMDb
}

// GetProviderName returns the provider name.
func (*Provider) GetProviderName() string {
	return "omdb"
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
	endpoint := logger.JoinStrings("/?s=", url.QueryEscape(query), "&type=movie")
	if year > 0 {
		endpoint = logger.JoinStrings(endpoint, logger.JoinStrings("&y=", strconv.Itoa(year)))
	}

	var response omdbSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response, nil); err != nil {
		return nil, err
	}

	if response.Response == "False" {
		return make([]apiexternal_v2.MovieSearchResult, 0), omdbError(response.Error)
	}

	return convertSearchResults(response.Search, "omdb"), nil
}

// GetMovieByID retrieves detailed movie information by OMDB/IMDb ID.
func (p *Provider) GetMovieByID(_ context.Context, _ int) (*apiexternal_v2.MovieDetails, error) {
	// OMDB uses IMDb ID format, so convert if needed
	// For now, return error as OMDB doesn't use numeric IDs
	return nil, errors.New("OMDB requires IMDb ID (use FindMovieByIMDbID instead)")
}

// FindMovieByIMDbID finds movies by IMDb ID.
func (p *Provider) FindMovieByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	endpoint := logger.JoinStrings("/?i=", url.QueryEscape(imdbID), "&plot=full")

	var response omdbDetailsResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response, nil); err != nil {
		return nil, err
	}

	if response.Response == "False" {
		if err := omdbError(response.Error); err != nil {
			return nil, err
		}

		return &apiexternal_v2.FindByIMDbResult{}, nil
	}

	result := &apiexternal_v2.FindByIMDbResult{}

	if strings.EqualFold(response.Type, "movie") {
		result.MovieResults = []apiexternal_v2.MovieSearchResult{
			convertDetailsToSearchResult(&response),
		}
	} else if strings.EqualFold(response.Type, "series") {
		result.TVResults = []apiexternal_v2.SeriesSearchResult{
			convertDetailsToSeriesSearchResult(&response),
		}
	}

	return result, nil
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
	endpoint := logger.JoinStrings("/?s=", url.QueryEscape(query), "&type=series")
	if year > 0 {
		endpoint = logger.JoinStrings(endpoint, logger.JoinStrings("&y=", strconv.Itoa(year)))
	}

	var response omdbSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response, nil); err != nil {
		return nil, err
	}

	if response.Response == "False" {
		return make([]apiexternal_v2.SeriesSearchResult, 0), omdbError(response.Error)
	}

	return convertSearchToSeriesResults(response.Search, "omdb"), nil
}

// GetSeriesByID retrieves detailed series information (OMDB requires IMDb ID).
func (*Provider) GetSeriesByID(
	_ context.Context,
	_ int,
) (*apiexternal_v2.SeriesDetails, error) {
	return nil, errors.New("OMDB requires IMDb ID (use FindSeriesByIMDbID instead)")
}

// FindSeriesByIMDbID finds TV series by IMDb ID.
func (p *Provider) FindSeriesByIMDbID(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.FindByIMDbResult, error) {
	return p.FindMovieByIMDbID(ctx, imdbID) // Same endpoint
}

//
// OMDB-specific convenience methods
//

// GetDetailsByIMDb retrieves full details using IMDb ID (recommended for OMDB).
func (p *Provider) GetDetailsByIMDb(
	ctx context.Context,
	imdbID string,
) (*apiexternal_v2.MovieDetails, error) {
	endpoint := logger.JoinStrings("/?i=", url.QueryEscape(imdbID), "&plot=full")

	var response omdbDetailsResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response, nil); err != nil {
		return nil, err
	}

	if response.Response == "False" {
		if err := omdbError(response.Error); err != nil {
			return nil, err
		}

		return nil, fmt.Errorf("%w: %s", logger.ErrNotFound, response.Error)
	}

	return convertDetailsToMovieDetails(&response), nil
}

// SearchByTitle is a convenience method for OMDB's primary search that returns raw OMDB results with IMDb IDs.
func (p *Provider) SearchByTitle(
	ctx context.Context,
	title string,
	year int,
	mediaType string,
) ([]OmdbSearchResult, error) {
	endpoint := logger.JoinStrings("/?s=", url.QueryEscape(title))
	if year > 0 {
		endpoint = logger.JoinStrings(endpoint, logger.JoinStrings("&y=", strconv.Itoa(year)))
	}

	if mediaType != "" {
		endpoint = logger.JoinStrings(endpoint, logger.JoinStrings(
			"&type=",
			url.QueryEscape(mediaType),
		)) // movie, series, episode
	}

	var response omdbSearchResponse

	if err := p.MakeRequest(ctx, "GET", endpoint, nil, &response, nil); err != nil {
		return nil, err
	}

	if response.Response == "False" {
		return make([]OmdbSearchResult, 0), omdbError(response.Error)
	}

	return response.Search, nil
}

// omdbError is the error of an OMDb answer with Response "False": nil when
// it only found nothing ("Movie not found!", "Series not found!", "Incorrect
// IMDb ID.", "Too many results."), else the message, so an invalid key or a
// used-up limit isn't taken for "no match".
func omdbError(msg string) error {
	low := strings.ToLower(msg)
	if msg == "" || strings.Contains(low, "not found") || strings.Contains(low, "too many results") ||
		strings.Contains(low, "incorrect imdb id") {
		return nil
	}

	return errors.New(logger.JoinStrings("omdb: ", msg))
}

// Helper function to parse year from string.
func parseYear(yearStr string) int {
	// Handle formats like "2020", "2020-2023", "2020-"; series ranges use an
	// en dash ("2011–2019").
	if idx := strings.IndexAny(yearStr, "-–"); idx >= 0 {
		yearStr = yearStr[:idx]
	}

	if year, err := strconv.Atoi(strings.TrimSpace(yearStr)); err == nil {
		return year
	}

	return 0
}

// Helper function to parse runtime.
func parseRuntime(runtimeStr string) int {
	// Format: "142 min"
	parts := strings.Fields(runtimeStr)
	if len(parts) > 0 {
		if runtime, err := strconv.Atoi(parts[0]); err == nil {
			return runtime
		}
	}

	return 0
}

// Helper function to parse rating.
func parseRating(ratingStr string) float64 {
	if rating, err := strconv.ParseFloat(ratingStr, 64); err == nil {
		return rating
	}

	return 0.0
}
