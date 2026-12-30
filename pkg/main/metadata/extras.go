package metadata

import (
	"context"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// The cast, recommendations, similar titles and companies of movies and series are
// saved with their metadata (database.SaveMediaExtras). Movies get them
// with the TMDB details the import loads anyway (append_to_response);
// series, whose metadata comes from TVDB, cost two TMDB requests (find by
// TVDB id, details), made whenever a TMDB key is set.

// CastFrom converts TMDB credits for saving (at most database.MaxStoredCast).
func CastFrom(c *apiexternal_v2.Credits) []database.MediaCast {
	if c == nil {
		return nil
	}

	out := make([]database.MediaCast, 0, min(len(c.Cast), database.MaxStoredCast))
	items := c.Cast[:min(len(c.Cast), database.MaxStoredCast)]

	for itemIndex := range items {
		m := items[itemIndex]

		out = append(
			out,
			database.MediaCast{
				PersonID:  m.ID,
				Name:      m.Name,
				Character: m.Character,
				Profile:   apiexternal_v2.TMDBImage(m.ProfilePath),
			},
		)
	}

	return out
}

func yearOf(t time.Time) int {
	if t.IsZero() {
		return 0
	}

	return t.Year()
}

// CompaniesFrom converts TMDB production companies and networks for saving
// (never nil: an empty list clears the saved ones).
func CompaniesFrom(
	production []apiexternal_v2.ProductionCompany,
	networks []apiexternal_v2.Network,
) []database.MediaCompany {
	out := make([]database.MediaCompany, 0, len(production)+len(networks))
	for productionIndex := range production {
		c := production[productionIndex]

		out = append(out, database.MediaCompany{
			Role:      database.CompanyProduction,
			CompanyID: c.ID,
			Name:      c.Name,
			Logo:      apiexternal_v2.TMDBImage(c.LogoPath),
			Country:   c.OriginCountry,
		})
	}

	for networkIndex := range networks {
		n := networks[networkIndex]

		out = append(out, database.MediaCompany{
			Role:      database.CompanyNetwork,
			CompanyID: n.ID,
			Name:      n.Name,
			Logo:      apiexternal_v2.TMDBImage(n.LogoPath),
			Country:   n.OriginCountry,
		})
	}

	return out
}

// RelatedMovies converts TMDB movie results for saving.
func RelatedMovies(rs []apiexternal_v2.MovieSearchResult) []database.MediaRelated {
	out := make([]database.MediaRelated, 0, len(rs))
	for resultIndex := range rs {
		r := rs[resultIndex]

		out = append(
			out,
			database.MediaRelated{
				TMDB:   r.ID,
				Title:  r.Title,
				Year:   yearOf(r.ReleaseDate),
				Rating: r.VoteAverage,
				Poster: apiexternal_v2.TMDBImage(r.PosterPath),
			},
		)
	}

	return out
}

// RelatedSeries converts TMDB series results for saving.
func RelatedSeries(rs []apiexternal_v2.SeriesSearchResult) []database.MediaRelated {
	out := make([]database.MediaRelated, 0, len(rs))
	for resultIndex := range rs {
		r := rs[resultIndex]

		out = append(
			out,
			database.MediaRelated{
				TMDB:   r.ID,
				Title:  r.Name,
				Year:   yearOf(r.FirstAirDate),
				Rating: r.VoteAverage,
				Poster: apiexternal_v2.TMDBImage(r.PosterPath),
			},
		)
	}

	return out
}

// SaveMovieExtras saves the cast and related titles of a dbmovies row from
// its TMDB details.
func SaveMovieExtras(dbmovieID *uint, d *apiexternal_v2.MovieDetails) {
	if d == nil {
		return
	}

	if err := database.SaveMediaExtras(
		new("movie"),
		dbmovieID,
		CastFrom(d.Credits),
		RelatedMovies(d.Recommendations),
		RelatedMovies(d.Similar),
		CompaniesFrom(d.ProductionCompanies, nil),
	); err != nil {
		logger.Logtype("warn", 1).
			Err(err).
			Uint(logger.StrID, *dbmovieID).
			Msg("Movie cast not saved")
	}
}

// serieSaveTmdbExtras loads the cast and related titles of a series from
// TMDB and saves them; lang is the group's metadata language, asked when
// TMDB finds nothing in English.
func serieSaveTmdbExtras(serie *database.Dbserie, lang string) {
	provider := providers.GetTMDB()
	if provider == nil || serie.ID == 0 || serie.ThetvdbID == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	// The find returns the full details, cast and related titles included.
	d, err := provider.WithFallbackLanguage(lang).FindSeriesByTVDbID(ctx, serie.ThetvdbID)
	if err != nil || d == nil || d.ID == 0 {
		logger.Logtype("debug", 1).
			Err(err).
			Uint(logger.StrID, serie.ID).
			Msg("Series cast not loaded")

		return
	}

	// The age rating comes along, as it does for movies.
	storeAgeRating(true, &serie.ID, d.Certifications)

	if err := database.SaveMediaExtras(
		new("series"),
		&serie.ID,
		CastFrom(d.Credits),
		RelatedSeries(d.Recommendations),
		RelatedSeries(d.Similar),
		CompaniesFrom(d.ProductionCompanies, d.Networks),
	); err != nil {
		logger.Logtype("warn", 1).Err(err).Uint(logger.StrID, serie.ID).Msg("Series cast not saved")
	}
}
