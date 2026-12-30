package providers

import (
	"context"
	"errors"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TraktMovieByIMDb looks a movie up on Trakt by IMDB ID and returns its full
// details.
func TraktMovieByIMDb(ctx context.Context, imdbID string) (*apiexternal_v2.MovieDetails, error) {
	provider := GetTrakt()
	if provider == nil || imdbID == "" {
		return nil, logger.ErrNotFound
	}

	found, err := provider.FindMovieByIMDbID(ctx, imdbID)
	if err != nil {
		return nil, err
	}

	if found == nil || len(found.MovieResults) == 0 {
		return nil, logger.ErrNotFound
	}

	return provider.GetMovieByID(ctx, found.MovieResults[0].ID)
}

// TraktSerieByIMDb looks a show up on Trakt by IMDB ID and returns its full
// details; ID is the Trakt ID.
func TraktSerieByIMDb(ctx context.Context, imdbID string) (*apiexternal_v2.SeriesDetails, error) {
	provider := GetTrakt()
	if provider == nil || imdbID == "" {
		return nil, logger.ErrNotFound
	}

	found, err := provider.FindSeriesByIMDbID(ctx, imdbID)
	if err != nil {
		return nil, err
	}

	if found == nil || len(found.TVResults) == 0 {
		return nil, logger.ErrNotFound
	}

	return provider.GetSeriesByID(ctx, found.TVResults[0].ID)
}

// TraktSerieAliases returns the show's alternative titles, nil when Trakt is
// not set up, the Trakt ID is unknown or the request fails.
func TraktSerieAliases(ctx context.Context, traktID int) []apiexternal_v2.AlternativeTitle {
	provider := GetTrakt()
	if provider == nil || traktID == 0 {
		return nil
	}

	titles, err := provider.GetSeriesAlternativeTitles(ctx, traktID)
	if err != nil {
		return nil
	}

	return titles
}

// TMDBMovieIMDbID searches TMDB for a movie by exact title (or original
// title) and returns its IMDB ID. With year > 0 only a candidate whose
// release year confirms it is accepted.
func TMDBMovieIMDbID(ctx context.Context, title string, year int) (string, error) {
	provider := GetTMDB()
	if provider == nil || title == "" {
		return "", logger.ErrNotFound
	}

	results, err := provider.SearchMovies(ctx, title, 0)
	if err != nil {
		return "", err
	}

	bestID := 0

	for resultIndex := range results {
		r := &results[resultIndex]
		if !strings.EqualFold(r.Title, title) && !strings.EqualFold(r.OriginalTitle, title) {
			continue
		}

		// A candidate without release date can't confirm a requested year.
		if year > 0 && (r.ReleaseDate.IsZero() || r.ReleaseDate.Year() != year) {
			continue
		}

		bestID = r.ID

		break
	}

	if bestID == 0 {
		return "", logger.ErrNotFound
	}

	ids, err := provider.GetMovieExternalIDs(ctx, bestID)
	if err != nil {
		return "", err
	}

	if ids == nil || ids.IMDbID == "" {
		return "", logger.ErrNotFound
	}

	return ids.IMDbID, nil
}

// TVDB's search needs a login (an API key the config doesn't have); its
// lookups by ID don't. Shows are found by name on Trakt or TMDB instead,
// whose results carry the TVDB ID.

// ErrNoTVDBSearch: neither Trakt nor TMDB is set up to find TVDB IDs.
var ErrNoTVDBSearch = errors.New(
	"a Trakt client ID or a TMDB API key is needed to find TVDB IDs (TVDB's search needs a login)",
)

// TMDBSeriesTVDB finds shows by name on TMDB and returns the first max of
// them with their TVDB ID (TVDbID; one request per show), shows without
// one left out.
func TMDBSeriesTVDB(
	ctx context.Context,
	name string,
	limit int,
) ([]apiexternal_v2.SeriesSearchResult, error) {
	tm := GetTMDB()
	if tm == nil || config.GetSettingsGeneral().TheMovieDBApiKey == "" {
		return nil, ErrNoTVDBSearch
	}

	res, err := tm.SearchSeries(ctx, name, 0)
	if err != nil {
		return nil, err
	}

	out := make([]apiexternal_v2.SeriesSearchResult, 0, min(len(res), limit))

	items := res[:min(len(res), limit)]
	for itemIndex := range items {
		r := items[itemIndex]

		ext, err := tm.GetTVExternal(ctx, r.ID)
		if err != nil {
			return out, err
		}

		if ext.TVDbID > 0 {
			r.TVDbID = ext.TVDbID
			out = append(out, r)
		}
	}

	return out, nil
}

// SeriesTVDBSearch finds shows by name with their TVDB ID (TVDbID): on
// Trakt when it is set up (one request), else on TMDB (the first max).
// source names the one asked.
func SeriesTVDBSearch(
	ctx context.Context,
	name string,
	limit int,
) (results []apiexternal_v2.SeriesSearchResult, source string, err error) {
	if tr := GetTrakt(); tr != nil && config.GetSettingsGeneral().TraktClientID != "" {
		res, err := tr.SearchSeries(ctx, name, 0)
		if err != nil {
			return nil, "Trakt", err
		}

		for reIndex := range res {
			r := res[reIndex]
			if r.TVDbID > 0 {
				results = append(results, r)
			}
		}

		return results, "Trakt", nil
	}

	results, err = TMDBSeriesTVDB(ctx, name, limit)

	return results, "TMDB", err
}
