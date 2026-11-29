package trakt

import (
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/goccy/go-json"
)

//
// Trakt Internal Types - Used for JSON unmarshaling (Trakt API v2)
//

type traktSearchResponse []traktSearchResult

type traktSearchResult struct {
	Type  string      `json:"type"`
	Score float64     `json:"score"`
	Movie *TraktMovie `json:"movie,omitempty"`
	Show  *TraktShow  `json:"show,omitempty"`
}

// TraktMovie represents a movie from Trakt API.
type TraktMovie struct {
	Title         string   `json:"title"`
	Year          int      `json:"year"`
	IDs           TraktIDs `json:"ids"`
	Tagline       string   `json:"tagline,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	Released      string   `json:"released,omitempty"`
	Runtime       int      `json:"runtime,omitempty"`
	Trailer       string   `json:"trailer,omitempty"`
	Homepage      string   `json:"homepage,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Votes         int      `json:"votes,omitempty"`
	Language      string   `json:"language,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Certification string   `json:"certification,omitempty"`
}

// TraktShow represents a TV show from Trakt API.
type TraktShow struct {
	Title         string   `json:"title"`
	Year          int      `json:"year"`
	IDs           TraktIDs `json:"ids"`
	Overview      string   `json:"overview,omitempty"`
	FirstAired    string   `json:"first_aired,omitempty"`
	Runtime       int      `json:"runtime,omitempty"`
	Certification string   `json:"certification,omitempty"`
	Network       string   `json:"network,omitempty"`
	Country       string   `json:"country,omitempty"`
	Trailer       string   `json:"trailer,omitempty"`
	Homepage      string   `json:"homepage,omitempty"`
	Status        string   `json:"status,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Votes         int      `json:"votes,omitempty"`
	Language      string   `json:"language,omitempty"`
	AiredEpisodes int      `json:"aired_episodes,omitempty"`
	Genres        []string `json:"genres,omitempty"`
}

// TraktIDs represents external IDs for a Trakt item.
type TraktIDs struct {
	Trakt int    `json:"trakt"`
	Slug  string `json:"slug"`
	IMDB  string `json:"imdb,omitempty"`
	TMDB  int    `json:"tmdb,omitempty"`
	TVDB  int    `json:"tvdb,omitempty"`
}

type traktMovieResponse struct {
	Title         string   `json:"title"`
	Year          int      `json:"year"`
	IDs           TraktIDs `json:"ids"`
	Tagline       string   `json:"tagline,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	Released      string   `json:"released,omitempty"`
	Runtime       int      `json:"runtime,omitempty"`
	Trailer       string   `json:"trailer,omitempty"`
	Homepage      string   `json:"homepage,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Votes         int      `json:"votes,omitempty"`
	Language      string   `json:"language,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Certification string   `json:"certification,omitempty"`
}

type traktShowResponse struct {
	Title         string   `json:"title"`
	Year          int      `json:"year"`
	IDs           TraktIDs `json:"ids"`
	Overview      string   `json:"overview,omitempty"`
	FirstAired    string   `json:"first_aired,omitempty"`
	Runtime       int      `json:"runtime,omitempty"`
	Certification string   `json:"certification,omitempty"`
	Network       string   `json:"network,omitempty"`
	Country       string   `json:"country,omitempty"`
	Trailer       string   `json:"trailer,omitempty"`
	Homepage      string   `json:"homepage,omitempty"`
	Status        string   `json:"status,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Votes         int      `json:"votes,omitempty"`
	Language      string   `json:"language,omitempty"`
	AiredEpisodes int      `json:"aired_episodes,omitempty"`
	Genres        []string `json:"genres,omitempty"`
}

type traktSeasonResponse struct {
	Number        int            `json:"number"`
	IDs           TraktIDs       `json:"ids"`
	Rating        float64        `json:"rating,omitempty"`
	Votes         int            `json:"votes,omitempty"`
	EpisodeCount  int            `json:"episode_count,omitempty"`
	AiredEpisodes int            `json:"aired_episodes,omitempty"`
	Title         string         `json:"title,omitempty"`
	Overview      string         `json:"overview,omitempty"`
	FirstAired    string         `json:"first_aired,omitempty"`
	Network       string         `json:"network,omitempty"`
	Episodes      []traktEpisode `json:"episodes,omitempty"`
}

type traktEpisode struct {
	Season     int      `json:"season"`
	Number     int      `json:"number"`
	Title      string   `json:"title"`
	IDs        TraktIDs `json:"ids"`
	NumberAbs  int      `json:"number_abs,omitempty"`
	Overview   string   `json:"overview,omitempty"`
	Rating     float64  `json:"rating,omitempty"`
	Votes      int      `json:"votes,omitempty"`
	FirstAired string   `json:"first_aired,omitempty"`
	Runtime    int      `json:"runtime,omitempty"`
}

type traktPopularResponse []traktPopularItem

type traktPopularItem struct {
	WatcherCount   int         `json:"watcher_count,omitempty"`
	PlayCount      int         `json:"play_count,omitempty"`
	CollectedCount int         `json:"collected_count,omitempty"`
	Movie          *TraktMovie `json:"movie,omitempty"`
	Show           *TraktShow  `json:"show,omitempty"`
}

// UnmarshalJSON accepts both item shapes: trending/anticipated wrap the
// object ({"watchers":..,"movie":{..}}) while popular returns it bare.
func (it *traktPopularItem) UnmarshalJSON(b []byte) error {
	type wrapped traktPopularItem

	var w wrapped

	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}

	*it = traktPopularItem(w)
	if it.Movie != nil || it.Show != nil {
		return nil
	}

	// The endpoint decides whether a bare object is a movie or a show; the
	// converters read only the one they need.
	var movie TraktMovie

	if err := json.Unmarshal(b, &movie); err != nil {
		return err
	}

	if movie.IDs.Trakt == 0 && movie.Title == "" {
		return nil
	}

	var show TraktShow

	if err := json.Unmarshal(b, &show); err != nil {
		return err
	}

	it.Movie = &movie
	it.Show = &show

	return nil
}

type traktCastMember struct {
	Character string      `json:"character"`
	Person    traktPerson `json:"person"`
}

type traktCrewMember struct {
	Job    string      `json:"job"`
	Person traktPerson `json:"person"`
}

type traktPerson struct {
	Name string   `json:"name"`
	IDs  TraktIDs `json:"ids"`
}

type traktCreditsResponse struct {
	Cast []traktCastMember            `json:"cast"`
	Crew map[string][]traktCrewMember `json:"crew"`
}

// TraktUserListItem represents an item in a Trakt user list.
type TraktUserListItem struct {
	Rank     int         `json:"rank,omitempty"`
	ListedAt string      `json:"listed_at,omitempty"`
	Type     string      `json:"type"`
	Movie    *TraktMovie `json:"movie,omitempty"`
	Show     *TraktShow  `json:"show,omitempty"`
}

// traktAnticipatedItem represents an anticipated item response.
type traktAnticipatedItem struct {
	ListCount int         `json:"list_count"`
	Show      *TraktShow  `json:"show,omitempty"`
	Movie     *TraktMovie `json:"movie,omitempty"`
}

// traktAlias represents an alternative title from Trakt.
type traktAlias struct {
	Title   string `json:"title"`
	Country string `json:"country"`
}

//
// Conversion Functions
//

func convertSearchResults(
	traktResults []traktSearchResult,
	provider string,
) []apiexternal_v2.MovieSearchResult {
	results := make([]apiexternal_v2.MovieSearchResult, 0, len(traktResults))

	for i := range traktResults {
		if traktResults[i].Type == "movie" && traktResults[i].Movie != nil {
			results = append(results, apiexternal_v2.MovieSearchResult{
				ID:           traktResults[i].Movie.IDs.Trakt,
				Title:        traktResults[i].Movie.Title,
				Year:         traktResults[i].Movie.Year,
				ReleaseDate:  parseTraktDate(traktResults[i].Movie.Released),
				Overview:     traktResults[i].Movie.Overview,
				VoteAverage:  traktResults[i].Movie.Rating,
				IMDbID:       traktResults[i].Movie.IDs.IMDB,
				ProviderName: provider,
			})
		}
	}

	return results
}

func convertSearchToSeriesResults(
	traktResults []traktSearchResult,
	provider string,
) []apiexternal_v2.SeriesSearchResult {
	results := make([]apiexternal_v2.SeriesSearchResult, 0, len(traktResults))

	for i := range traktResults {
		if traktResults[i].Type == "show" && traktResults[i].Show != nil {
			results = append(results, apiexternal_v2.SeriesSearchResult{
				ID:           traktResults[i].Show.IDs.Trakt,
				Name:         traktResults[i].Show.Title,
				FirstAirDate: parseTraktDate(traktResults[i].Show.FirstAired),
				Overview:     traktResults[i].Show.Overview,
				VoteAverage:  traktResults[i].Show.Rating,
				ProviderName: provider,
				TVDbID:       traktResults[i].Show.IDs.TVDB,
				IMDbID:       traktResults[i].Show.IDs.IMDB,
			})
		}
	}

	return results
}

func convertMovieToDetails(movie *traktMovieResponse) *apiexternal_v2.MovieDetails {
	// Convert genres
	genres := make([]apiexternal_v2.Genre, len(movie.Genres))
	for i, g := range movie.Genres {
		genres[i] = apiexternal_v2.Genre{
			ID:   i + 1,
			Name: g,
		}
	}

	return &apiexternal_v2.MovieDetails{
		ID:            movie.IDs.Trakt,
		IMDbID:        movie.IDs.IMDB,
		Title:         movie.Title,
		OriginalTitle: movie.Title,
		Overview:      movie.Overview,
		Year:          movie.Year,
		ReleaseDate:   parseTraktDate(movie.Released),
		Runtime:       movie.Runtime,
		VoteAverage:   movie.Rating,
		VoteCount:     movie.Votes,
		Genres:        genres,
		Homepage:      movie.Homepage,
		ProviderName:  "trakt",
	}
}

func convertShowToDetails(show *traktShowResponse) *apiexternal_v2.SeriesDetails {
	// Convert genres
	genres := make([]apiexternal_v2.Genre, len(show.Genres))
	for i, g := range show.Genres {
		genres[i] = apiexternal_v2.Genre{
			ID:   i + 1,
			Name: g,
		}
	}

	// Convert network
	networks := make([]apiexternal_v2.Network, 0)
	if show.Network != "" {
		networks = append(networks, apiexternal_v2.Network{
			ID:            1,
			Name:          show.Network,
			OriginCountry: show.Country,
		})
	}

	return &apiexternal_v2.SeriesDetails{
		ID:               show.IDs.Trakt,
		TVDbID:           show.IDs.TVDB,
		IMDbID:           show.IDs.IMDB,
		Name:             show.Title,
		OriginalName:     show.Title,
		Overview:         show.Overview,
		FirstAirDate:     parseTraktDate(show.FirstAired),
		Status:           show.Status,
		NumberOfEpisodes: show.AiredEpisodes,
		VoteAverage:      show.Rating,
		VoteCount:        show.Votes,
		Genres:           genres,
		Networks:         networks,
		Homepage:         show.Homepage,
		ProviderName:     "trakt",
	}
}

func convertSeasonToDetails(season *traktSeasonResponse) *apiexternal_v2.Season {
	return &apiexternal_v2.Season{
		ID:           season.IDs.Trakt,
		SeasonNumber: season.Number,
		Name:         season.Title,
		Overview:     season.Overview,
		AirDate:      parseTraktDate(season.FirstAired),
		EpisodeCount: season.EpisodeCount,
	}
}

func convertEpisodeToDetails(episode *traktEpisode) *apiexternal_v2.Episode {
	return &apiexternal_v2.Episode{
		ID:             episode.IDs.Trakt,
		EpisodeNumber:  episode.Number,
		SeasonNumber:   episode.Season,
		AbsoluteNumber: episode.NumberAbs,
		Name:           episode.Title,
		Overview:       episode.Overview,
		AirDate:        parseTraktDate(episode.FirstAired),
		Runtime:        episode.Runtime,
		VoteAverage:    episode.Rating,
		VoteCount:      episode.Votes,
	}
}

func convertPopularMovies(
	items []traktPopularItem,
	page int,
) *apiexternal_v2.PopularMoviesResponse {
	results := make([]apiexternal_v2.MovieSearchResult, 0, len(items))

	for i := range items {
		if items[i].Movie != nil {
			results = append(results, apiexternal_v2.MovieSearchResult{
				ID:           items[i].Movie.IDs.Trakt,
				Title:        items[i].Movie.Title,
				Year:         items[i].Movie.Year,
				ReleaseDate:  parseTraktDate(items[i].Movie.Released),
				Overview:     items[i].Movie.Overview,
				VoteAverage:  items[i].Movie.Rating,
				IMDbID:       items[i].Movie.IDs.IMDB,
				ProviderName: "trakt",
			})
		}
	}

	return &apiexternal_v2.PopularMoviesResponse{
		Page:         page,
		Results:      results,
		TotalPages:   1, // Trakt doesn't provide total pages
		TotalResults: len(results),
	}
}

func convertPopularSeries(
	items []traktPopularItem,
	page int,
) *apiexternal_v2.PopularSeriesResponse {
	results := make([]apiexternal_v2.SeriesSearchResult, 0, len(items))

	for i := range items {
		if items[i].Show != nil {
			results = append(results, apiexternal_v2.SeriesSearchResult{
				ID:           items[i].Show.IDs.Trakt,
				Name:         items[i].Show.Title,
				FirstAirDate: parseTraktDate(items[i].Show.FirstAired),
				Overview:     items[i].Show.Overview,
				VoteAverage:  items[i].Show.Rating,
				ProviderName: "trakt",
				TVDbID:       items[i].Show.IDs.TVDB,
				IMDbID:       items[i].Show.IDs.IMDB,
			})
		}
	}

	return &apiexternal_v2.PopularSeriesResponse{
		Page:         page,
		Results:      results,
		TotalPages:   1, // Trakt doesn't provide total pages
		TotalResults: len(results),
	}
}

func convertCredits(credits *traktCreditsResponse) *apiexternal_v2.Credits {
	cast := make([]apiexternal_v2.CastMember, len(credits.Cast))
	for i := range credits.Cast {
		cast[i] = apiexternal_v2.CastMember{
			ID:        credits.Cast[i].Person.IDs.Trakt,
			Name:      credits.Cast[i].Person.Name,
			Character: credits.Cast[i].Character,
			Order:     i,
		}
	}

	crew := make([]apiexternal_v2.CrewMember, 0)
	for department := range credits.Crew {
		for i := range credits.Crew[department] {
			crew = append(crew, apiexternal_v2.CrewMember{
				ID:         credits.Crew[department][i].Person.IDs.Trakt,
				Name:       credits.Crew[department][i].Person.Name,
				Job:        credits.Crew[department][i].Job,
				Department: department,
			})
		}
	}

	return &apiexternal_v2.Credits{
		Cast: cast,
		Crew: crew,
	}
}

func convertIDsToExternalIDs(ids TraktIDs) *apiexternal_v2.ExternalIDs {
	return &apiexternal_v2.ExternalIDs{
		IMDbID: ids.IMDB,
		TMDbID: ids.TMDB,
		TVDbID: ids.TVDB,
	}
}

//
// Helper Functions
//

func parseTraktDate(dateStr string) time.Time {
	if dateStr == "" {
		return time.Time{}
	}

	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05.000Z",
		"2006-01-02",
	}

	for i := range layouts {
		if t, err := time.Parse(layouts[i], dateStr); err == nil {
			return t
		}
	}

	return time.Time{}
}

// func traktIDToString(id int) string {
// 	if id == 0 {
// 		return ""
// 	}
// 	return strconv.Itoa(id)
// }
