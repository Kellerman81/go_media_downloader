package metadata

import (
	"context"
	"errors"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// certificationCountries are the countries whose ratings are taken: the
// configured one, then the US.
func certificationCountries() []string {
	c := "US"
	if g := config.GetSettingsGeneral(); g != nil &&
		strings.TrimSpace(g.CertificationCountry) != "" {
		c = strings.ToUpper(strings.TrimSpace(g.CertificationCountry))
	}

	if c == "US" {
		return []string{"US"}
	}

	return []string{c, "US"}
}

// storeAgeRating picks and stores the rating of a movie or series ("-":
// none of the countries has one).
func storeAgeRating(series bool, id *uint, certs []apiexternal_v2.Certification) {
	country, rating, age := mediatype.PickCertification(certs, certificationCountries()...)

	text := "-"
	if rating != "" {
		text = logger.JoinStrings(country, " ", rating)
	}

	database.SetAgeRating(series, id, &text, &age)
}

// FillAgeRatings asks TMDB for the age ratings of up to limit movies and
// series each that have none yet; it returns how many it asked about.
func FillAgeRatings(ctx context.Context, limit *int) (int, error) {
	provider := providers.GetTMDB()
	if provider == nil {
		return 0, nil
	}

	todo := append(database.MoviesWithoutAge(limit), database.SeriesWithoutAge(limit)...)
	done := 0

	for todoIndex := range todo {
		row := todo[todoIndex]
		if err := ctx.Err(); err != nil {
			return done, err
		}

		var (
			certs []apiexternal_v2.Certification
			err   error
		)

		if row.IsSeries {
			certs, err = seriesCertifications(ctx, row.ExtID)
		} else {
			certs, err = movieCertifications(ctx, row.ExtID, row.ImdbID)
		}

		if err != nil && !isNotFound(err) {
			logger.Logtype("warn", 0).
				Err(err).
				Uint(logger.StrID, row.ID).
				Bool("series", row.IsSeries).
				Msg("Age ratings: TMDB failed")

			return done, err
		}

		storeAgeRating(row.IsSeries, &row.ID, certs)

		done++
	}

	if done > 0 {
		logger.Logtype("info", 0).Int("asked", done).Msg("Age ratings")
	}

	return done, nil
}

// isNotFound: TMDB doesn't know it (the base client's "HTTP 404: ...").
func isNotFound(err error) bool {
	return errors.Is(err, logger.ErrNotFound) ||
		(err != nil && strings.Contains(err.Error(), "HTTP 404"))
}

func movieCertifications(
	ctx context.Context,
	tmdbID int,
	imdbID string,
) ([]apiexternal_v2.Certification, error) {
	provider := providers.GetTMDB()

	if tmdbID == 0 {
		found, err := provider.FindMovieByIMDbID(ctx, imdbID)
		if err != nil {
			return nil, err
		}

		if found == nil || len(found.MovieResults) == 0 || found.MovieResults[0].ID == 0 {
			return nil, nil
		}

		tmdbID = found.MovieResults[0].ID
	}

	d, err := provider.GetMovieByID(ctx, tmdbID)
	if err != nil || d == nil {
		return nil, err
	}

	return d.Certifications, nil
}

func seriesCertifications(ctx context.Context, tvdbID int) ([]apiexternal_v2.Certification, error) {
	provider := providers.GetTMDB()

	found, err := provider.FindSeriesByTVDbID(ctx, tvdbID)
	if err != nil || found == nil || found.ID == 0 {
		return nil, err
	}

	d, err := provider.GetSeriesByID(ctx, found.ID)
	if err != nil || d == nil {
		return nil, err
	}

	return d.Certifications, nil
}
