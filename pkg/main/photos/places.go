package photos

import (
	"context"
	"math"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/nominatim"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// noPlace marks a picture whose position has no place name (so it isn't
// asked again).
const noPlace = "-"

// placeKey rounds a coordinate to 0.01° (about 1 km): pictures taken close
// together share one lookup.
func placeKey(v float64) int { return int(math.Round(v * 100)) }

// LookupPlaces names the places of pictures with a position
// (photo_place_lookup osm): from the cache of rounded positions, else
// asking Nominatim once per second.
func LookupPlaces(ctx context.Context) {
	if g := config.GetSettingsGeneral(); g == nil || g.PhotoPlaceLookup != "osm" {
		return
	}

	// Places are named as they are called there (München, Reykjavík): one
	// name for every account, whatever its language.
	lang := ""
	asked, failed := 0, 0

	for ctx.Err() == nil {
		batch := database.PicturesWithoutPlace(new(200))
		if len(batch) == 0 {
			break
		}

		for batchIndex := range batch {
			p := batch[batchIndex]
			if ctx.Err() != nil {
				return
			}

			latKey, lonKey := placeKey(p.Latitude), placeKey(p.Longitude)

			if g, cached := database.GetGeoPlace(&latKey, &lonKey); cached {
				database.SetPicturePlace(&p.ID, new(orNoPlace(g.Place)), &g.Country)

				continue
			}

			place, country, err := nominatim.Place(
				ctx,
				float64(latKey)/100,
				float64(lonKey)/100,
				lang,
			)
			asked++

			if err != nil {
				failed++

				logger.Logtype("warn", 0).Err(err).Msg("Photos: place lookup failed")

				// The service is down: the rest waits for the next scan.
				if failed >= 3 {
					return
				}

				continue
			}

			database.SetGeoPlace(&latKey, &lonKey, &place, &country)
			database.SetPicturePlace(&p.ID, new(orNoPlace(place)), &country)
		}
	}

	if asked > 0 {
		logger.Logtype("info", 0).
			Int("asked", asked).
			Int("failed", failed).
			Msg("Photos: place names")
	}
}

// PlaceOf names a position set by hand like the scan does (cached per
// ~1 km, Nominatim with photo_place_lookup osm); "" without a name.
func PlaceOf(ctx context.Context, lat, lon float64) (place, country string) {
	latKey, lonKey := placeKey(lat), placeKey(lon)
	if g, cached := database.GetGeoPlace(&latKey, &lonKey); cached {
		return g.Place, g.Country
	}

	if g := config.GetSettingsGeneral(); g == nil || g.PhotoPlaceLookup != "osm" {
		return "", ""
	}

	place, country, err := nominatim.Place(ctx, float64(latKey)/100, float64(lonKey)/100, "")
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Msg("Photos: place lookup failed")

		return "", ""
	}

	database.SetGeoPlace(&latKey, &lonKey, &place, &country)

	return place, country
}

func orNoPlace(s string) string {
	if s == "" {
		return noPlace
	}

	return s
}
