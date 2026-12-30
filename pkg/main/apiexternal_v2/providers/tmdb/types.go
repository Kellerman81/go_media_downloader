package tmdb

import (
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

//
// TMDB Internal Types - Used only for JSON unmarshaling
// These are internal to the package and converted to apiexternal_v2 types
//

type tmdbMovieSearchResult struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	ReleaseDate   string  `json:"release_date"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	Overview      string  `json:"overview"`
	VoteAverage   float64 `json:"vote_average"`
	VoteCount     int     `json:"vote_count"`
	Popularity    float64 `json:"popularity"`
	Adult         bool    `json:"adult"`
}

type tmdbSeriesSearchResult struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	OriginalName string  `json:"original_name"`
	FirstAirDate string  `json:"first_air_date"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	Overview     string  `json:"overview"`
	VoteAverage  float64 `json:"vote_average"`
	VoteCount    int     `json:"vote_count"`
	Popularity   float64 `json:"popularity"`
}

type tmdbMovieDetails struct {
	ReleaseDates        *tmdbMovieDetailsReleaseDates      `json:"release_dates,omitempty"`
	ID                  int                                `json:"id"`
	IMDbID              string                             `json:"imdb_id"`
	Title               string                             `json:"title"`
	OriginalTitle       string                             `json:"original_title"`
	OriginalLanguage    string                             `json:"original_language"`
	Tagline             string                             `json:"tagline"`
	Overview            string                             `json:"overview"`
	ReleaseDate         string                             `json:"release_date"`
	Runtime             int                                `json:"runtime"`
	Budget              int64                              `json:"budget"`
	Revenue             int64                              `json:"revenue"`
	VoteAverage         float64                            `json:"vote_average"`
	VoteCount           int                                `json:"vote_count"`
	Popularity          float64                            `json:"popularity"`
	Adult               bool                               `json:"adult"`
	PosterPath          string                             `json:"poster_path"`
	BackdropPath        string                             `json:"backdrop_path"`
	Homepage            string                             `json:"homepage"`
	Status              string                             `json:"status"`
	Genres              []tmdbGenre                        `json:"genres"`
	Collection          *apiexternal_v2.MovieCollectionRef `json:"belongs_to_collection"`
	ProductionCompanies []tmdbProductionCompany            `json:"production_companies"`
	SpokenLanguages     []tmdbSpokenLanguage               `json:"spoken_languages"`
	AlternativeTitles   *tmdbAlternativeTitlesResp         `json:"alternative_titles"`
	Credits             *tmdbCredits                       `json:"credits"`
	Recommendations     *tmdbMovieResults                  `json:"recommendations"`
	Similar             *tmdbMovieResults                  `json:"similar"`
}

type tmdbMovieDetailsReleaseDates struct {
	Results []tmdbMovieDetailsReleaseDatesResults `json:"results"`
}

type tmdbMovieDetailsReleaseDatesResults struct {
	Country      string                                            `json:"iso_3166_1"`
	ReleaseDates []tmdbMovieDetailsReleaseDatesResultsReleaseDates `json:"release_dates"`
}

type tmdbMovieDetailsReleaseDatesResultsReleaseDates struct {
	Certification string `json:"certification"`
	ReleaseDate   string `json:"release_date"`
	Type          int    `json:"type"`
}

// tmdbMovieResults and tmdbSeriesResults are a page of titles appended to
// the details (recommendations, similar).
type tmdbMovieResults struct {
	Results []tmdbMovieSearchResult `json:"results"`
}

type tmdbSeriesResults struct {
	Results []tmdbSeriesSearchResult `json:"results"`
}

type tmdbSeriesDetails struct {
	ContentRatings      *tmdbSeriesDetailsContentRatings `json:"content_ratings,omitempty"`
	ID                  int                              `json:"id"`
	Name                string                           `json:"name"`
	OriginalName        string                           `json:"original_name"`
	OriginalLanguage    string                           `json:"original_language"`
	Overview            string                           `json:"overview"`
	FirstAirDate        string                           `json:"first_air_date"`
	LastAirDate         string                           `json:"last_air_date"`
	Status              string                           `json:"status"`
	Type                string                           `json:"type"`
	NumberOfSeasons     int                              `json:"number_of_seasons"`
	NumberOfEpisodes    int                              `json:"number_of_episodes"`
	EpisodeRunTime      []int                            `json:"episode_run_time"`
	VoteAverage         float64                          `json:"vote_average"`
	VoteCount           int                              `json:"vote_count"`
	Popularity          float64                          `json:"popularity"`
	PosterPath          string                           `json:"poster_path"`
	BackdropPath        string                           `json:"backdrop_path"`
	Homepage            string                           `json:"homepage"`
	Genres              []tmdbGenre                      `json:"genres"`
	Networks            []tmdbNetwork                    `json:"networks"`
	ProductionCompanies []tmdbProductionCompany          `json:"production_companies"`
	Seasons             []tmdbSeason                     `json:"seasons"`
	AlternativeTitles   *tmdbAlternativeTitlesResp       `json:"alternative_titles"`
	Credits             *tmdbCredits                     `json:"credits"`
	ExternalIDs         *tmdbExternalIDs                 `json:"external_ids"`
	Recommendations     *tmdbSeriesResults               `json:"recommendations"`
	Similar             *tmdbSeriesResults               `json:"similar"`
}

type tmdbSeriesDetailsContentRatings struct {
	Results []tmdbSeriesDetailsContentRatingsResults `json:"results"`
}

type tmdbSeriesDetailsContentRatingsResults struct {
	Country string `json:"iso_3166_1"`
	Rating  string `json:"rating"`
}

type tmdbGenre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type tmdbProductionCompany struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	LogoPath      string `json:"logo_path"`
	OriginCountry string `json:"origin_country"`
}

type tmdbNetwork struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	LogoPath      string `json:"logo_path"`
	OriginCountry string `json:"origin_country"`
}

type tmdbSpokenLanguage struct {
	ISO639_1    string `json:"iso_639_1"`
	Name        string `json:"name"`
	EnglishName string `json:"english_name"`
}

type tmdbAlternativeTitlesResp struct {
	Titles  []tmdbAlternativeTitle `json:"titles"`
	Results []tmdbAlternativeTitle `json:"results"`
}

type tmdbAlternativeTitle struct {
	Title     string `json:"title"`
	ISO3166_1 string `json:"iso_3166_1"`
	Type      string `json:"type"`
}

type tmdbSeason struct {
	ID           int    `json:"id"`
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	AirDate      string `json:"air_date"`
	EpisodeCount int    `json:"episode_count"`
	PosterPath   string `json:"poster_path"`
}

type tmdbEpisode struct {
	ID            int        `json:"id"`
	EpisodeNumber int        `json:"episode_number"`
	SeasonNumber  int        `json:"season_number"`
	Name          string     `json:"name"`
	Overview      string     `json:"overview"`
	AirDate       string     `json:"air_date"`
	Runtime       int        `json:"runtime"`
	VoteAverage   float64    `json:"vote_average"`
	VoteCount     int        `json:"vote_count"`
	StillPath     string     `json:"still_path"`
	Crew          []tmdbCrew `json:"crew"`
	GuestStars    []tmdbCast `json:"guest_stars"`
}

type tmdbCredits struct {
	Cast []tmdbCast `json:"cast"`
	Crew []tmdbCrew `json:"crew"`
}

type tmdbCast struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Order       int    `json:"order"`
	ProfilePath string `json:"profile_path"`
	Gender      int    `json:"gender"`
}

type tmdbCrew struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path"`
	Gender      int    `json:"gender"`
}

type tmdbExternalIDs struct {
	IMDbID      string `json:"imdb_id"`
	TVDbID      int    `json:"tvdb_id"`
	FacebookID  string `json:"facebook_id"`
	InstagramID string `json:"instagram_id"`
	TwitterID   string `json:"twitter_id"`
}

type tmdbImageCollection struct {
	Backdrops []tmdbImage `json:"backdrops"`
	Posters   []tmdbImage `json:"posters"`
	Logos     []tmdbImage `json:"logos"`
}

type tmdbImage struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	AspectRatio float64 `json:"aspect_ratio"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	ISO639_1    string  `json:"iso_639_1"`
}

type tmdbVideo struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Site        string `json:"site"`
	Size        int    `json:"size"`
	Type        string `json:"type"`
	Language    string `json:"iso_639_1"`
	Official    bool   `json:"official"`
	PublishedAt string `json:"published_at"`
}

// TMDBListResponse represents a TMDB list response (movies and TV).
// The list "id" is not decoded: it is unused, and v3 lists send it as a
// string while newer ones send a number - a typed field failed the whole
// decode for the other shape.
type TMDBListResponse struct {
	CreatedBy     string         `json:"created_by"`
	Description   string         `json:"description"`
	FavoriteCount int            `json:"favorite_count"`
	Items         []tmdbListItem `json:"items"`
	ItemCount     int            `json:"item_count"`
	Page          int            `json:"page"`
	TotalPages    int            `json:"total_pages"`
	ISO6391       string         `json:"iso_639_1"`
	Name          string         `json:"name"`
	PosterPath    string         `json:"poster_path"`
}

// tmdbListItem is a list entry; TV entries carry name/first_air_date
// instead of title/release_date.
type tmdbListItem struct {
	tmdbMovieSearchResult

	MediaType    string `json:"media_type"`
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	FirstAirDate string `json:"first_air_date"`
}

//
// Conversion Functions - Convert TMDB types to apiexternal_v2 types
//

func convertMovieSearchResults(
	tmdbResults []tmdbMovieSearchResult,
) []apiexternal_v2.MovieSearchResult {
	results := make([]apiexternal_v2.MovieSearchResult, len(tmdbResults))
	for tmdbResultIndex := range tmdbResults {
		r := &tmdbResults[tmdbResultIndex]

		results[tmdbResultIndex] = apiexternal_v2.MovieSearchResult{
			ID:            r.ID,
			Title:         r.Title,
			OriginalTitle: r.OriginalTitle,
			Year:          extractYear(r.ReleaseDate),
			ReleaseDate:   parseDate(r.ReleaseDate),
			PosterPath:    r.PosterPath,
			BackdropPath:  r.BackdropPath,
			Overview:      r.Overview,
			VoteAverage:   r.VoteAverage,
			VoteCount:     r.VoteCount,
			Popularity:    r.Popularity,
			Adult:         r.Adult,
			ProviderName:  "tmdb",
		}
	}

	return results
}

func convertSeriesSearchResults(
	tmdbResults []tmdbSeriesSearchResult,
) []apiexternal_v2.SeriesSearchResult {
	results := make([]apiexternal_v2.SeriesSearchResult, len(tmdbResults))
	for tmdbResultIndex := range tmdbResults {
		r := &tmdbResults[tmdbResultIndex]

		results[tmdbResultIndex] = apiexternal_v2.SeriesSearchResult{
			ID:           r.ID,
			Name:         r.Name,
			OriginalName: r.OriginalName,
			FirstAirDate: parseDate(r.FirstAirDate),
			PosterPath:   r.PosterPath,
			BackdropPath: r.BackdropPath,
			Overview:     r.Overview,
			VoteAverage:  r.VoteAverage,
			VoteCount:    r.VoteCount,
			Popularity:   r.Popularity,
			ProviderName: "tmdb",
		}
	}

	return results
}

func convertMovieDetails(tmdb *tmdbMovieDetails) *apiexternal_v2.MovieDetails {
	details := &apiexternal_v2.MovieDetails{
		ID:                  tmdb.ID,
		IMDbID:              tmdb.IMDbID,
		Title:               tmdb.Title,
		OriginalTitle:       tmdb.OriginalTitle,
		OriginalLanguage:    tmdb.OriginalLanguage,
		Tagline:             tmdb.Tagline,
		Overview:            tmdb.Overview,
		Year:                extractYear(tmdb.ReleaseDate),
		ReleaseDate:         parseDate(tmdb.ReleaseDate),
		Runtime:             tmdb.Runtime,
		Budget:              tmdb.Budget,
		Revenue:             tmdb.Revenue,
		VoteAverage:         tmdb.VoteAverage,
		VoteCount:           tmdb.VoteCount,
		Popularity:          tmdb.Popularity,
		Adult:               tmdb.Adult,
		PosterPath:          tmdb.PosterPath,
		BackdropPath:        tmdb.BackdropPath,
		Homepage:            tmdb.Homepage,
		Status:              tmdb.Status,
		Genres:              convertGenres(tmdb.Genres),
		Collection:          tmdb.Collection,
		ProductionCompanies: convertProductionCompanies(tmdb.ProductionCompanies),
		SpokenLanguages:     convertSpokenLanguages(tmdb.SpokenLanguages),
		ProviderName:        "tmdb",
	}

	if tmdb.AlternativeTitles != nil {
		details.AlternativeTitles = convertAlternativeTitles(tmdb.AlternativeTitles.Titles)
	}

	if tmdb.Credits != nil {
		details.Credits = convertCredits(tmdb.Credits)
	}

	if tmdb.Recommendations != nil {
		details.Recommendations = convertMovieSearchResults(tmdb.Recommendations.Results)
	}

	if tmdb.Similar != nil {
		details.Similar = convertMovieSearchResults(tmdb.Similar.Results)
	}

	// The earliest digital (type 4) and physical (type 5) release anywhere.
	if tmdb.ReleaseDates != nil {
		items := tmdb.ReleaseDates.Results
		for itemIndex := range items {
			r := items[itemIndex]
			values := r.ReleaseDates

			for valueIndex := range values {
				d := values[valueIndex]
				day := d.ReleaseDate[:min(len(d.ReleaseDate), 10)]

				if len(day) != 10 {
					continue
				}

				switch d.Type {
				case 4:
					if details.DigitalRelease == "" || day < details.DigitalRelease {
						details.DigitalRelease = day
					}

				case 5:
					if details.PhysicalRelease == "" || day < details.PhysicalRelease {
						details.PhysicalRelease = day
					}
				}
			}
		}
	}

	// The first certification a country's releases name.
	if tmdb.ReleaseDates != nil {
		entries := tmdb.ReleaseDates.Results
		for entryIndex := range entries {
			r := entries[entryIndex]
			items2 := r.ReleaseDates

			for items2Index := range items2 {
				d := items2[items2Index]
				if c := strings.TrimSpace(d.Certification); c != "" {
					details.Certifications = append(details.Certifications,
						apiexternal_v2.Certification{Country: r.Country, Rating: c})

					break
				}
			}
		}
	}

	return details
}

func convertSeriesDetails(tmdb *tmdbSeriesDetails) *apiexternal_v2.SeriesDetails {
	imdbID := ""

	tvdbID := 0
	if tmdb.ExternalIDs != nil {
		imdbID = tmdb.ExternalIDs.IMDbID
		tvdbID = tmdb.ExternalIDs.TVDbID
	}

	details := &apiexternal_v2.SeriesDetails{
		ID:                  tmdb.ID,
		TVDbID:              tvdbID,
		IMDbID:              imdbID,
		Name:                tmdb.Name,
		OriginalName:        tmdb.OriginalName,
		OriginalLanguage:    tmdb.OriginalLanguage,
		Overview:            tmdb.Overview,
		FirstAirDate:        parseDate(tmdb.FirstAirDate),
		LastAirDate:         parseDate(tmdb.LastAirDate),
		Status:              tmdb.Status,
		Type:                tmdb.Type,
		NumberOfSeasons:     tmdb.NumberOfSeasons,
		NumberOfEpisodes:    tmdb.NumberOfEpisodes,
		EpisodeRunTime:      tmdb.EpisodeRunTime,
		VoteAverage:         tmdb.VoteAverage,
		VoteCount:           tmdb.VoteCount,
		Popularity:          tmdb.Popularity,
		PosterPath:          tmdb.PosterPath,
		BackdropPath:        tmdb.BackdropPath,
		Homepage:            tmdb.Homepage,
		Genres:              convertGenres(tmdb.Genres),
		Networks:            convertNetworks(tmdb.Networks),
		ProductionCompanies: convertProductionCompanies(tmdb.ProductionCompanies),
		Seasons:             convertSeasons(tmdb.Seasons),
		ProviderName:        "tmdb",
	}

	if tmdb.AlternativeTitles != nil {
		titles := tmdb.AlternativeTitles.Titles
		if len(titles) == 0 {
			titles = tmdb.AlternativeTitles.Results
		}

		details.AlternativeTitles = convertAlternativeTitles(titles)
	}

	if tmdb.Credits != nil {
		details.Credits = convertCredits(tmdb.Credits)
	}

	if tmdb.Recommendations != nil {
		details.Recommendations = convertSeriesSearchResults(tmdb.Recommendations.Results)
	}

	if tmdb.Similar != nil {
		details.Similar = convertSeriesSearchResults(tmdb.Similar.Results)
	}

	if tmdb.ContentRatings != nil {
		items := tmdb.ContentRatings.Results
		for itemIndex := range items {
			r := items[itemIndex]
			if c := strings.TrimSpace(r.Rating); c != "" {
				details.Certifications = append(details.Certifications,
					apiexternal_v2.Certification{Country: r.Country, Rating: c})
			}
		}
	}

	return details
}

func convertGenres(tmdbGenres []tmdbGenre) []apiexternal_v2.Genre {
	genres := make([]apiexternal_v2.Genre, len(tmdbGenres))
	for tmdbGenreIndex := range tmdbGenres {
		g := &tmdbGenres[tmdbGenreIndex]

		genres[tmdbGenreIndex] = apiexternal_v2.Genre{
			ID:   g.ID,
			Name: g.Name,
		}
	}

	return genres
}

func convertProductionCompanies(
	tmdbCompanies []tmdbProductionCompany,
) []apiexternal_v2.ProductionCompany {
	companies := make([]apiexternal_v2.ProductionCompany, len(tmdbCompanies))
	for tmdbCompanyIndex := range tmdbCompanies {
		c := &tmdbCompanies[tmdbCompanyIndex]

		companies[tmdbCompanyIndex] = apiexternal_v2.ProductionCompany{
			ID:            c.ID,
			Name:          c.Name,
			LogoPath:      c.LogoPath,
			OriginCountry: c.OriginCountry,
		}
	}

	return companies
}

func convertNetworks(tmdbNetworks []tmdbNetwork) []apiexternal_v2.Network {
	networks := make([]apiexternal_v2.Network, len(tmdbNetworks))
	for tmdbNetworkIndex := range tmdbNetworks {
		n := &tmdbNetworks[tmdbNetworkIndex]

		networks[tmdbNetworkIndex] = apiexternal_v2.Network{
			ID:            n.ID,
			Name:          n.Name,
			LogoPath:      n.LogoPath,
			OriginCountry: n.OriginCountry,
		}
	}

	return networks
}

func convertSpokenLanguages(tmdbLangs []tmdbSpokenLanguage) []apiexternal_v2.SpokenLanguage {
	langs := make([]apiexternal_v2.SpokenLanguage, len(tmdbLangs))
	for tmdbLangIndex := range tmdbLangs {
		l := &tmdbLangs[tmdbLangIndex]

		langs[tmdbLangIndex] = apiexternal_v2.SpokenLanguage{
			ISO639_1:    l.ISO639_1,
			Name:        l.Name,
			EnglishName: l.EnglishName,
		}
	}

	return langs
}

func convertAlternativeTitles(tmdbTitles []tmdbAlternativeTitle) []apiexternal_v2.AlternativeTitle {
	titles := make([]apiexternal_v2.AlternativeTitle, len(tmdbTitles))
	for tmdbTitleIndex := range tmdbTitles {
		t := &tmdbTitles[tmdbTitleIndex]

		titles[tmdbTitleIndex] = apiexternal_v2.AlternativeTitle{
			Title:     t.Title,
			ISO3166_1: t.ISO3166_1,
			Type:      t.Type,
		}
	}

	return titles
}

func convertSeasons(tmdbSeasons []tmdbSeason) []apiexternal_v2.Season {
	seasons := make([]apiexternal_v2.Season, len(tmdbSeasons))
	for tmdbSeasonIndex := range tmdbSeasons {
		s := &tmdbSeasons[tmdbSeasonIndex]

		seasons[tmdbSeasonIndex] = apiexternal_v2.Season{
			ID:           s.ID,
			SeasonNumber: s.SeasonNumber,
			Name:         s.Name,
			Overview:     s.Overview,
			AirDate:      parseDate(s.AirDate),
			EpisodeCount: s.EpisodeCount,
			PosterPath:   s.PosterPath,
		}
	}

	return seasons
}

func convertEpisode(tmdbEp *tmdbEpisode) *apiexternal_v2.Episode {
	return &apiexternal_v2.Episode{
		ID:            tmdbEp.ID,
		EpisodeNumber: tmdbEp.EpisodeNumber,
		SeasonNumber:  tmdbEp.SeasonNumber,
		Name:          tmdbEp.Name,
		Overview:      tmdbEp.Overview,
		AirDate:       parseDate(tmdbEp.AirDate),
		Runtime:       tmdbEp.Runtime,
		VoteAverage:   tmdbEp.VoteAverage,
		VoteCount:     tmdbEp.VoteCount,
		StillPath:     tmdbEp.StillPath,
		Crew:          convertCrewMembers(tmdbEp.Crew),
		GuestStars:    convertCastMembers(tmdbEp.GuestStars),
	}
}

func convertCredits(tmdbCredits *tmdbCredits) *apiexternal_v2.Credits {
	return &apiexternal_v2.Credits{
		Cast: convertCastMembers(tmdbCredits.Cast),
		Crew: convertCrewMembers(tmdbCredits.Crew),
	}
}

func convertCastMembers(tmdbCast []tmdbCast) []apiexternal_v2.CastMember {
	cast := make([]apiexternal_v2.CastMember, len(tmdbCast))
	for tmdbCastIndex := range tmdbCast {
		c := &tmdbCast[tmdbCastIndex]

		cast[tmdbCastIndex] = apiexternal_v2.CastMember{
			ID:          c.ID,
			Name:        c.Name,
			Character:   c.Character,
			Order:       c.Order,
			ProfilePath: c.ProfilePath,
			Gender:      c.Gender,
		}
	}

	return cast
}

func convertCrewMembers(tmdbCrew []tmdbCrew) []apiexternal_v2.CrewMember {
	crew := make([]apiexternal_v2.CrewMember, len(tmdbCrew))
	for tmdbCrewIndex := range tmdbCrew {
		c := &tmdbCrew[tmdbCrewIndex]

		crew[tmdbCrewIndex] = apiexternal_v2.CrewMember{
			ID:          c.ID,
			Name:        c.Name,
			Job:         c.Job,
			Department:  c.Department,
			ProfilePath: c.ProfilePath,
			Gender:      c.Gender,
		}
	}

	return crew
}

func convertExternalIDs(tmdbIDs *tmdbExternalIDs, tmdbID int) *apiexternal_v2.ExternalIDs {
	return &apiexternal_v2.ExternalIDs{
		IMDbID:      tmdbIDs.IMDbID,
		TVDbID:      tmdbIDs.TVDbID,
		TMDbID:      tmdbID,
		FacebookID:  tmdbIDs.FacebookID,
		InstagramID: tmdbIDs.InstagramID,
		TwitterID:   tmdbIDs.TwitterID,
	}
}

func convertImageCollection(tmdbImages *tmdbImageCollection) *apiexternal_v2.ImageCollection {
	return &apiexternal_v2.ImageCollection{
		Backdrops: convertImages(tmdbImages.Backdrops),
		Posters:   convertImages(tmdbImages.Posters),
		Logos:     convertImages(tmdbImages.Logos),
	}
}

func convertImages(tmdbImages []tmdbImage) []apiexternal_v2.Image {
	images := make([]apiexternal_v2.Image, len(tmdbImages))
	for tmdbImageIndex := range tmdbImages {
		img := &tmdbImages[tmdbImageIndex]

		images[tmdbImageIndex] = apiexternal_v2.Image{
			FilePath:    img.FilePath,
			Width:       img.Width,
			Height:      img.Height,
			AspectRatio: img.AspectRatio,
			VoteAverage: img.VoteAverage,
			VoteCount:   img.VoteCount,
			ISO639_1:    img.ISO639_1,
		}
	}

	return images
}

func convertVideos(tmdbVideos []tmdbVideo) []apiexternal_v2.Video {
	videos := make([]apiexternal_v2.Video, len(tmdbVideos))
	for tmdbVideoIndex := range tmdbVideos {
		v := &tmdbVideos[tmdbVideoIndex]

		videos[tmdbVideoIndex] = apiexternal_v2.Video{
			ID:          v.ID,
			Key:         v.Key,
			Name:        v.Name,
			Site:        v.Site,
			Size:        v.Size,
			Type:        v.Type,
			Language:    v.Language,
			Official:    v.Official,
			PublishedAt: parseDate(v.PublishedAt),
		}
	}

	return videos
}

//
// Helper Functions
//

func parseDate(dateStr string) time.Time {
	if dateStr == "" {
		return time.Time{}
	}

	// Try full datetime format first
	if t, err := time.Parse(time.RFC3339, dateStr); err == nil {
		return t
	}

	// Try date-only format
	if t, err := time.Parse("2006-01-02", dateStr); err == nil {
		return t
	}

	return time.Time{}
}
