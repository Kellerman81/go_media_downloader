package api

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Detailed testing on the External Service Health Check: services that
// answered the basic test get a lookup of a known title (or, for indexers,
// their capabilities and a search), listed under the service. A failing
// lookup marks the service as an error: it answers, but not usably.

// Known titles of the lookups: The Matrix and Breaking Bad.
const (
	healthMovieIMDb  = "tt0133093"
	healthMovieTMDB  = 603
	healthSeriesTVDB = 81189
	healthSeriesIMDb = "tt0903747"
)

// newznabItem is an item of a Newznab answer (only counted).
type newznabItem struct{}

// detailedServiceChecks runs the detailed test of an online service.
func detailedServiceChecks(service *ServiceInfo, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout*3)
	defer cancel()

	var err error

	switch service.Type {
	case "Database":
		err = imdbDetailedChecks(service)
	case "Metadata":
		err = metadataDetailedChecks(ctx, service)
	case "Indexer":
		idx := config.GetSettingsIndexer(service.Name)
		if idx == nil {
			break
		}

		if err = indexerDetailedChecks(ctx, service, idx); err != nil {
			err = errors.New(maskAPIKey(err.Error(), idx.Apikey))
		}

	default:
		return
	}

	if err != nil {
		service.Status = "error"
		service.ErrorMessage = logger.JoinStrings("Detailed test: ", err.Error())
	}
}

// maskAPIKey hides key in s (an error or URL shown on the page).
func maskAPIKey(s, key string) string {
	if key == "" {
		return s
	}

	return strings.ReplaceAll(s, key, "***")
}

// imdbDetailedChecks counts the titles of the IMDB database.
func imdbDetailedChecks(service *ServiceInfo) error {
	titles := database.Getdatarow[int](true, "SELECT count() FROM imdb_titles")

	service.Checks = append(service.Checks, fmt.Sprintf("Titles: %d", titles))

	if titles == 0 {
		return errors.New("no titles imported")
	}

	return nil
}

// metadataDetailedChecks looks up a known movie or series.
func metadataDetailedChecks(ctx context.Context, service *ServiceInfo) error {
	var (
		label, title string
		err          error
	)

	switch service.Name {
	case "TMDB":
		label = fmt.Sprintf("Movie %d", healthMovieTMDB)

		p := providers.GetTMDB()

		if p == nil {
			break
		}

		m, e := p.GetMovieByID(ctx, healthMovieTMDB)
		if err = e; m != nil {
			title = m.Title
		}

	case "OMDB":
		label = "Movie " + healthMovieIMDb

		p := providers.GetOMDB()

		if p == nil {
			break
		}

		r, e := p.FindMovieByIMDbID(ctx, healthMovieIMDb)
		if err = e; r != nil && len(r.MovieResults) > 0 {
			title = r.MovieResults[0].Title
		}

	case "Trakt":
		label = "Movie " + healthMovieIMDb

		p := providers.GetTrakt()

		if p == nil {
			break
		}

		r, e := p.FindMovieByIMDbID(ctx, healthMovieIMDb)
		if err = e; r != nil && len(r.MovieResults) > 0 {
			title = r.MovieResults[0].Title
		}

	case "TVDB":
		label = fmt.Sprintf("Series %d", healthSeriesTVDB)

		p := providers.GetTVDB()

		if p == nil {
			break
		}

		r, e := p.GetSeriesByID(ctx, healthSeriesTVDB, "")
		if err = e; r != nil {
			title = r.Name
		}

	case "TVmaze":
		label = "Series " + healthSeriesIMDb

		p := providers.GetTVMaze()

		if p == nil {
			break
		}

		r, e := p.FindSeriesByIMDbID(ctx, healthSeriesIMDb)
		if err = e; r != nil && len(r.TVResults) > 0 {
			title = r.TVResults[0].Name
		}

	default:
		return nil
	}

	if err != nil {
		service.Checks = append(service.Checks, logger.JoinStrings(label, ": ", err.Error()))
		return fmt.Errorf("%s: %w", strings.ToLower(label), err)
	}

	if title == "" {
		service.Checks = append(service.Checks, logger.JoinStrings(label, ": not found"))
		return fmt.Errorf("%s not found", strings.ToLower(label))
	}

	service.Checks = append(service.Checks, logger.JoinStrings(label, ": ", title))

	return nil
}

// newznabCaps is the part of a Newznab/Torznab caps answer the test shows.
type newznabCaps struct {
	XMLName xml.Name
	// Code and Description of an <error> answer.
	Code        string                  `xml:"code,attr"`
	Description string                  `xml:"description,attr"`
	Server      newznabCapsServer       `xml:"server"`
	Searching   newznabCapsSearching    `xml:"searching"`
	Categories  []newznabCapsCategories `xml:"categories>category"`
}

type newznabCapsCategories struct {
	Name string `xml:"name,attr"`
}

type newznabCapsSearching struct {
	Search      newznabCapsMode `xml:"search"`
	TVSearch    newznabCapsMode `xml:"tv-search"`
	MovieSearch newznabCapsMode `xml:"movie-search"`
	BookSearch  newznabCapsMode `xml:"book-search"`
	AudioSearch newznabCapsMode `xml:"audio-search"`
}

type newznabCapsServer struct {
	Title string `xml:"title,attr"`
}

type newznabCapsMode struct {
	Available string `xml:"available,attr"`
}

// indexerDetailedChecks reads the indexer's capabilities and runs a search.
func indexerDetailedChecks(
	ctx context.Context,
	service *ServiceInfo,
	idx *config.IndexersConfig,
) error {
	get := func(params url.Values) ([]byte, error) {
		if idx.Apikey != "" {
			params.Set("apikey", idx.Apikey)
		}

		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			logger.JoinStrings(strings.TrimSuffix(idx.URL, "/"), "/api?", params.Encode()),
			nil,
		)
		if err != nil {
			return nil, err
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err == nil && resp.StatusCode >= 400 {
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}

		return body, err
	}

	body, err := get(url.Values{"t": {"caps"}})
	if err != nil {
		return fmt.Errorf("caps: %w", err)
	}

	var caps newznabCaps

	if err := xml.Unmarshal(body, &caps); err != nil {
		return fmt.Errorf("caps: not a Newznab answer: %w", err)
	}

	if caps.XMLName.Local == "error" {
		return fmt.Errorf("caps: error %s %s", caps.Code, caps.Description)
	}

	if caps.Server.Title != "" {
		service.Checks = append(service.Checks, logger.JoinStrings("Server: ", caps.Server.Title))
	}

	var modes []string

	items := []struct {
		name string
		mode newznabCapsMode
	}{
		{"search", caps.Searching.Search},
		{"tv-search", caps.Searching.TVSearch},
		{"movie-search", caps.Searching.MovieSearch},
		{"book-search", caps.Searching.BookSearch},
		{"audio-search", caps.Searching.AudioSearch},
	}
	for itemIndex := range items {
		m := items[itemIndex]
		if m.mode.Available == "yes" {
			modes = append(modes, m.name)
		}
	}

	if len(modes) == 0 {
		modes = append(modes, "none")
	}

	service.Checks = append(service.Checks,
		logger.JoinStrings("Searches: ", logger.JoinStringsSep(modes, ", ")),
		fmt.Sprintf("Categories: %d", len(caps.Categories)))

	body, err = get(url.Values{"t": {"search"}, "q": {"test"}, "limit": {"5"}})
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}

	var rss struct {
		XMLName     xml.Name
		Code        string        `xml:"code,attr"`
		Description string        `xml:"description,attr"`
		Items       []newznabItem `xml:"channel>item"`
	}

	if err := xml.Unmarshal(body, &rss); err != nil {
		return fmt.Errorf("search: not a Newznab answer: %w", err)
	}

	if rss.XMLName.Local == "error" {
		return fmt.Errorf("search: error %s %s", rss.Code, rss.Description)
	}

	service.Checks = append(
		service.Checks,
		fmt.Sprintf("Search \"test\": %d results", len(rss.Items)),
	)

	return nil
}
