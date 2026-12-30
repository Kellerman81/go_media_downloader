// Package nominatim names places of GPS positions with OpenStreetMap's
// Nominatim service (reverse geocoding). Its usage policy allows at most one
// request per second and asks callers to cache: the client is limited to
// that, the caller keeps the answers.
package nominatim

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

const baseURL = "https://nominatim.openstreetmap.org"

var client = sync.OnceValue(func() *base.BaseClient {
	return base.NewBaseClient(base.ClientConfig{
		Name:             "nominatim",
		BaseURL:          baseURL,
		Timeout:          15 * time.Second,
		RateLimitCalls:   1,
		RateLimitSeconds: 1,
		UserAgent:        "go_media_downloader/photos (+https://github.com/Kellerman81/go_media_downloader)",
	})
})

type reverseResponse struct {
	Name    string                 `json:"name"`
	Error   string                 `json:"error"`
	Address reverseResponseAddress `json:"address"`
}

// reverseResponseAddress is the Address part of reverseResponse.
type reverseResponseAddress struct {
	City         string `json:"city"`
	Town         string `json:"town"`
	Village      string `json:"village"`
	Municipality string `json:"municipality"`
	Hamlet       string `json:"hamlet"`
	County       string `json:"county"`
	State        string `json:"state"`
	Country      string `json:"country"`
}

// Place is the town (city, town, village, ...; else county or state) and
// the country of a position, in the language lang (two-letter code).
func Place(ctx context.Context, lat, lon float64, lang string) (place, country string, err error) {
	q := url.Values{
		"format": {
			"jsonv2",
		},
		"lat":            {strconv.FormatFloat(lat, 'f', 5, 64)},
		"lon":            {strconv.FormatFloat(lon, 'f', 5, 64)},
		"zoom":           {"10"},
		"addressdetails": {"1"},
	}
	if lang != "" {
		q.Set("accept-language", lang)
	}

	var r reverseResponse

	if err := client().MakeRequest(ctx, "GET", logger.JoinStrings("/reverse?", q.Encode()), nil, &r, nil); err != nil {
		return "", "", err
	}

	a := r.Address
	items := []string{
		a.City,
		a.Town,
		a.Village,
		a.Municipality,
		a.Hamlet,
		a.County,
		a.State,
		r.Name,
	}

	for itemIndex := range items {
		v := items[itemIndex]
		if v = strings.TrimSpace(v); v != "" {
			return v, strings.TrimSpace(a.Country), nil
		}
	}

	return "", strings.TrimSpace(a.Country), nil
}

// Hit is a place of a search.
type Hit struct {
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Category string  `json:"category,omitempty"`
}

// Search finds places by name (a town, an address, a sight), best first,
// at most limit.
func Search(ctx context.Context, query, lang string, limit int) ([]Hit, error) {
	q := url.Values{
		"format": {"jsonv2"},
		"q":      {query},
		"limit":  {strconv.Itoa(limit)},
	}
	if lang != "" {
		q.Set("accept-language", lang)
	}

	var rows []struct {
		DisplayName string `json:"display_name"`
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
		Category    string `json:"category"`
		Type        string `json:"type"`
	}

	if err := client().MakeRequest(ctx, "GET", logger.JoinStrings("/search?", q.Encode()), nil, &rows, nil); err != nil {
		return nil, err
	}

	hits := make([]Hit, 0, len(rows))
	items := rows

	for itemIndex := range items {
		r := items[itemIndex]
		lat, err1 := strconv.ParseFloat(r.Lat, 64)
		lon, err2 := strconv.ParseFloat(r.Lon, 64)

		if err1 == nil && err2 == nil {
			hits = append(hits, Hit{Name: r.DisplayName, Lat: lat, Lon: lon, Category: r.Type})
		}
	}

	return hits, nil
}
