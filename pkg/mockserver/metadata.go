package main

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strings"
	"time"
)

// The metadata services, under their real hosts: TMDB, TheTVDB (v2),
// OMDb, TVmaze and Trakt answer from the catalog; the image hosts answer
// every picture with a generated placeholder. Unknown ids get the
// service's "not found".

func init() {
	register("tmdb", tmdb, "api.themoviedb.org")
	register("tvdb", tvdb, "api.thetvdb.com")
	register("omdb", omdb, "www.omdbapi.com", "omdbapi.com")
	register("tvmaze", tvmaze, "api.tvmaze.com")
	register("trakt", trakt, "api.trakt.tv")
	register("images", images, "image.tmdb.org", "artworks.thetvdb.com", "thetvdb.com", "static.tvmaze.com",
		"m.media-amazon.com", "walter.trakt.tv", "walter-r2.trakt.tv", "img.omdbapi.com",
		// music, books, comics, games
		"e-cdns-images.dzcdn.net", "is1-ssl.mzstatic.com", "lastfm.freetls.fastly.net", "i.discogs.com",
		"r2.theaudiodb.com", "images.gr-assets.com", "s4.anilist.co", "images.igdb.com", "cdn.thegamesdb.net")
}

// segments splits a path: "/3/movie/770001" -> ["3", "movie", "770001"].
func segments(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
}

func notFound(w http.ResponseWriter, v any) { writeJSON(w, http.StatusNotFound, v) }

// ---- TMDB: /3/...

func tmdbMovie(mv *movie) map[string]any {
	return map[string]any{
		"id": mv.TMDB, "title": mv.Title, "original_title": mv.Title, "release_date": mv.Date,
		"overview": mv.Plot, "poster_path": fmt.Sprintf("/mock-movie-%d.jpg", mv.TMDB),
		"backdrop_path": fmt.Sprintf("/mock-movie-%d-backdrop.jpg", mv.TMDB), "vote_average": mv.Rating,
		"vote_count": mv.Votes, "popularity": 10 + mv.Rating, "adult": false, "original_language": mv.Lang,
		"genre_ids": []int{28},
	}
}

func tmdbSeries(s *series) map[string]any {
	eps := s.episodes()

	return map[string]any{
		"id": s.TMDB, "name": s.Title, "original_name": s.Title, "first_air_date": eps[0].Aired,
		"overview": s.Plot, "poster_path": fmt.Sprintf("/mock-tv-%d.jpg", s.TMDB),
		"backdrop_path": fmt.Sprintf("/mock-tv-%d-backdrop.jpg", s.TMDB), "vote_average": s.Rating,
		"vote_count": 1000, "popularity": 10 + s.Rating, "original_language": s.Lang, "origin_country": []string{"US"},
		"genre_ids": []int{18},
	}
}

func genres(names []string) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for i, n := range names {
		out = append(out, map[string]any{"id": 9000 + i, "name": n})
	}

	return out
}

func page(results any, n int) map[string]any {
	return map[string]any{"page": 1, "total_pages": 1, "total_results": n, "results": results}
}

var tmdbCredits = map[string]any{
	"cast": []map[string]any{
		{"id": 99001, "name": "Alex Mockingbird", "character": "The Lead", "order": 0, "profile_path": "/mock-person-1.jpg", "gender": 2},
		{"id": 99002, "name": "Sam Stubbs", "character": "The Sidekick", "order": 1, "profile_path": "/mock-person-2.jpg", "gender": 1},
	},
	"crew": []map[string]any{
		{"id": 99003, "name": "Jo Fixture", "job": "Director", "department": "Directing", "profile_path": "", "gender": 1},
		{"id": 99004, "name": "Kim Teardown", "job": "Screenplay", "department": "Writing", "profile_path": "", "gender": 2},
	},
}

func tmdbMovieDetails(mv *movie) map[string]any {
	d := tmdbMovie(mv)
	status := "Released"

	if mv.Date > nowFunc().Format("2006-01-02") {
		status = "Post Production"
	}

	cert := "12"
	if mv.Lang == "en" {
		cert = "PG-13"
	}

	for k, v := range map[string]any{
		"imdb_id": mv.IMDb, "runtime": mv.Runtime, "genres": genres(mv.Genres), "status": status,
		"tagline": "Nothing here is real.", "budget": 1_000_000, "revenue": 5_000_000, "homepage": "",
		"belongs_to_collection": nil,
		"spoken_languages":      []map[string]any{{"iso_639_1": mv.Lang, "english_name": mv.Lang, "name": mv.Lang}},
		"production_companies":  []map[string]any{{"id": 99100, "name": "Mock Pictures", "origin_country": "US", "logo_path": ""}},
		"production_countries":  []map[string]any{{"iso_3166_1": "US", "name": "United States of America"}},
		"alternative_titles":    map[string]any{"titles": []map[string]any{{"iso_3166_1": "DE", "title": mv.Title + " (DE)", "type": ""}}},
		"credits":               tmdbCredits,
		"recommendations":       page([]any{}, 0),
		"similar":               page([]any{}, 0),
		"external_ids":          map[string]any{"imdb_id": mv.IMDb},
		"release_dates": map[string]any{"results": []map[string]any{
			{"iso_3166_1": "US", "release_dates": []map[string]any{{"certification": cert, "release_date": mv.Date + "T00:00:00.000Z", "type": 3}}},
			{"iso_3166_1": "DE", "release_dates": []map[string]any{{"certification": "12", "release_date": mv.Date + "T00:00:00.000Z", "type": 3}}},
		}},
	} {
		d[k] = v
	}

	return d
}

func tmdbSeriesDetails(s *series) map[string]any {
	d := tmdbSeries(s)
	eps := s.episodes()

	seasons := make([]map[string]any, 0, len(s.Seasons))
	for i, n := range s.Seasons {
		seasons = append(seasons, map[string]any{
			"id": s.TMDB*10 + i + 1, "season_number": i + 1, "episode_count": n, "name": fmt.Sprintf("Season %d", i+1),
			"air_date": s.episode(i+1, 1).Aired, "poster_path": "", "overview": "",
		})
	}

	status := "Returning Series"
	if s.Status == "Ended" {
		status = "Ended"
	}

	for k, v := range map[string]any{
		"status": status, "number_of_seasons": len(s.Seasons), "number_of_episodes": len(eps),
		"episode_run_time": []int{45}, "genres": genres(s.Genres), "seasons": seasons, "in_production": s.Status != "Ended",
		"last_air_date":        eps[len(eps)-1].Aired,
		"networks":             []map[string]any{{"id": 99200, "name": s.Network, "origin_country": "US", "logo_path": ""}},
		"production_companies": []map[string]any{{"id": 99100, "name": "Mock Pictures", "origin_country": "US", "logo_path": ""}},
		"alternative_titles":   map[string]any{"results": []map[string]any{{"iso_3166_1": "DE", "title": s.Title + " (DE)", "type": ""}}},
		"credits":              tmdbCredits,
		"external_ids":         map[string]any{"imdb_id": s.IMDb, "tvdb_id": s.TVDB},
		"recommendations":      page([]any{}, 0),
		"similar":              page([]any{}, 0),
		"content_ratings":      map[string]any{"results": []map[string]any{{"iso_3166_1": "US", "rating": "TV-14"}, {"iso_3166_1": "DE", "rating": "12"}}},
	} {
		d[k] = v
	}

	return d
}

func tmdbEpisode(e *episode) map[string]any {
	return map[string]any{
		"id": e.ID, "name": e.Title, "season_number": e.Season, "episode_number": e.Episode, "air_date": e.Aired,
		"overview": "An episode of " + e.Serie.Title + ".", "runtime": 45, "vote_average": 7.5, "vote_count": 50,
		"still_path": fmt.Sprintf("/mock-still-%d.jpg", e.ID), "crew": tmdbCredits["crew"], "guest_stars": []any{},
	}
}

func tmdb(_ *mock, w http.ResponseWriter, r *request) {
	seg := segments(r.URL.Path)
	if len(seg) > 0 && (seg[0] == "3" || seg[0] == "4") {
		seg = seg[1:]
	}

	q := r.URL.Query()
	missing := map[string]any{"success": false, "status_code": 34, "status_message": "The resource you requested could not be found."}

	if len(seg) == 0 {
		notFound(w, missing)

		return
	}

	allMovies := func() []map[string]any {
		out := []map[string]any{}
		for _, mv := range movies {
			out = append(out, tmdbMovie(mv))
		}

		return out
	}
	allSeries := func() []map[string]any {
		out := []map[string]any{}
		for _, s := range seriesList {
			out = append(out, tmdbSeries(s))
		}

		return out
	}

	switch seg[0] {
	case "configuration":
		writeJSON(w, http.StatusOK, map[string]any{"images": map[string]any{
			"base_url": "http://image.tmdb.org/t/p/", "secure_base_url": "https://image.tmdb.org/t/p/",
			"poster_sizes": []string{"w92", "w185", "w500", "original"}, "backdrop_sizes": []string{"w300", "w1280", "original"},
		}})
	case "search":
		if len(seg) < 2 {
			break
		}

		query := q.Get("query")

		switch seg[1] {
		case "movie", "multi":
			out := []map[string]any{}
			for _, mv := range movies {
				if matches(mv.Title, query) && (q.Get("year") == "" || q.Get("year") == itoa(mv.Year)) {
					out = append(out, tmdbMovie(mv))
				}
			}

			writeJSON(w, http.StatusOK, page(out, len(out)))
		case "tv":
			out := []map[string]any{}
			for _, s := range seriesList {
				if matches(s.Title, query) {
					out = append(out, tmdbSeries(s))
				}
			}

			writeJSON(w, http.StatusOK, page(out, len(out)))
		default:
			writeJSON(w, http.StatusOK, page([]any{}, 0))
		}

		return
	case "find":
		res := map[string]any{"movie_results": []any{}, "tv_results": []any{}, "person_results": []any{}, "tv_episode_results": []any{}}

		if len(seg) > 1 {
			id := seg[1]

			switch q.Get("external_source") {
			case "tvdb_id":
				if s := seriesBy(func(s *series) bool { return itoa(s.TVDB) == id }); s != nil {
					res["tv_results"] = []any{tmdbSeries(s)}
				}
			default:
				if mv := movieByIMDb(id); mv != nil {
					res["movie_results"] = []any{tmdbMovie(mv)}
				}

				if s := seriesByIMDb(id); s != nil {
					res["tv_results"] = []any{tmdbSeries(s)}
				}
			}
		}

		writeJSON(w, http.StatusOK, res)

		return
	case "trending":
		if len(seg) > 1 && seg[1] == "tv" {
			writeJSON(w, http.StatusOK, page(allSeries(), len(seriesList)))
		} else {
			writeJSON(w, http.StatusOK, page(allMovies(), len(movies)))
		}

		return
	case "discover":
		if len(seg) > 1 && seg[1] == "tv" {
			writeJSON(w, http.StatusOK, page(allSeries(), len(seriesList)))
		} else {
			writeJSON(w, http.StatusOK, page(allMovies(), len(movies)))
		}

		return
	case "list":
		items := append(allMovies(), allSeries()...)
		for _, it := range items[len(movies):] {
			it["media_type"] = "tv"
		}

		for _, it := range items[:len(movies)] {
			it["media_type"] = "movie"
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"id": seg[len(seg)-1], "name": "Mock list", "items": items, "results": items,
			"page": 1, "total_pages": 1, "total_results": len(items), "item_count": len(items),
		})

		return
	case "collection":
		writeJSON(w, http.StatusOK, map[string]any{"id": atoi(seg[len(seg)-1]), "name": "Mock Collection", "parts": allMovies()})

		return
	case "genre":
		writeJSON(w, http.StatusOK, map[string]any{"genres": genres([]string{"Action", "Drama", "Comedy"})})

		return
	case "movie":
		if len(seg) > 1 {
			switch seg[1] {
			case "popular", "top_rated", "now_playing", "upcoming", "latest":
				writeJSON(w, http.StatusOK, page(allMovies(), len(movies)))

				return
			}

			mv := movieByID(atoi(seg[1]))
			if mv == nil {
				break
			}

			if len(seg) == 2 {
				writeJSON(w, http.StatusOK, tmdbMovieDetails(mv))

				return
			}

			tmdbSub(w, seg[2], tmdbMovieDetails(mv), mv.Title, mv.Plot)

			return
		}
	case "tv":
		if len(seg) > 1 {
			switch seg[1] {
			case "popular", "top_rated", "on_the_air", "airing_today", "latest":
				writeJSON(w, http.StatusOK, page(allSeries(), len(seriesList)))

				return
			}

			s := seriesByID(atoi(seg[1]))
			if s == nil {
				break
			}

			switch {
			case len(seg) == 2:
				writeJSON(w, http.StatusOK, tmdbSeriesDetails(s))
			case seg[2] == "season" && len(seg) >= 4:
				season := atoi(seg[3])

				if len(seg) >= 6 && seg[4] == "episode" {
					if e := s.episode(season, atoi(seg[5])); e != nil {
						writeJSON(w, http.StatusOK, tmdbEpisode(e))
					} else {
						notFound(w, missing)
					}

					return
				}

				var eps []map[string]any

				for _, e := range s.episodes() {
					if e.Season == season {
						eps = append(eps, tmdbEpisode(&e))
					}
				}

				if eps == nil {
					notFound(w, missing)

					return
				}

				writeJSON(w, http.StatusOK, map[string]any{"id": s.TMDB*10 + season, "season_number": season,
					"name": fmt.Sprintf("Season %d", season), "air_date": eps[0]["air_date"], "episodes": eps})
			default:
				tmdbSub(w, seg[2], tmdbSeriesDetails(s), s.Title, s.Plot)
			}

			return
		}
	case "person":
		writeJSON(w, http.StatusOK, map[string]any{"id": atoi(seg[len(seg)-1]), "name": "Alex Mockingbird",
			"biography": "Invented.", "profile_path": "/mock-person-1.jpg", "cast": []any{}, "crew": []any{}})

		return
	}

	notFound(w, missing)
}

// tmdbSub answers /movie/{id}/<sub> and /tv/{id}/<sub>.
func tmdbSub(w http.ResponseWriter, sub string, details map[string]any, title, plot string) {
	switch sub {
	case "external_ids", "credits", "alternative_titles", "release_dates", "content_ratings", "recommendations", "similar":
		v := details[sub]
		if sub == "content_ratings" && v == nil {
			v = map[string]any{"results": []any{}}
		}

		writeJSON(w, http.StatusOK, v)
	case "videos":
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
	case "reviews", "lists", "keywords":
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{}, "keywords": []any{}, "page": 1, "total_pages": 0})
	case "images":
		writeJSON(w, http.StatusOK, map[string]any{"posters": []any{}, "backdrops": []any{}, "logos": []any{}})
	case "translations":
		writeJSON(w, http.StatusOK, map[string]any{"translations": []map[string]any{
			{"iso_3166_1": "US", "iso_639_1": "en", "name": "English", "english_name": "English",
				"data": map[string]any{"title": title, "name": title, "overview": plot, "tagline": ""}},
			{"iso_3166_1": "DE", "iso_639_1": "de", "name": "Deutsch", "english_name": "German",
				"data": map[string]any{"title": title + " (DE)", "name": title + " (DE)", "overview": "Deutsche Beschreibung: " + plot, "tagline": ""}},
		}})
	case "watch":
		writeJSON(w, http.StatusOK, map[string]any{"results": map[string]any{}})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
	}
}

// ---- TheTVDB v2: /series/{id}, /series/{id}/episodes?page=N

func tvdb(_ *mock, w http.ResponseWriter, r *request) {
	seg := segments(r.URL.Path)
	missing := map[string]any{"Error": "Resource not found"}

	if len(seg) >= 2 && seg[0] == "login" {
		writeJSON(w, http.StatusOK, map[string]any{"token": "mock-token"})

		return
	}

	if len(seg) < 2 || seg[0] != "series" {
		notFound(w, missing)

		return
	}

	s := seriesBy(func(s *series) bool { return itoa(s.TVDB) == seg[1] })
	if s == nil {
		notFound(w, missing)

		return
	}

	eps := s.episodes()

	if len(seg) == 2 {
		aliases := []string{s.Title + " (DE)"}

		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
			"id": s.TVDB, "seriesId": itoa(s.TVDB), "seriesName": s.Title, "aliases": aliases, "season": itoa(len(s.Seasons)),
			"poster": fmt.Sprintf("posters/%d-1.jpg", s.TVDB), "banner": fmt.Sprintf("graphical/%d-g.jpg", s.TVDB),
			"fanart": fmt.Sprintf("fanart/original/%d-1.jpg", s.TVDB), "status": s.Status, "firstAired": eps[0].Aired,
			"network": s.Network, "networkId": "99200", "runtime": "45", "language": s.Lang, "genre": s.Genres,
			"overview": s.Plot, "lastUpdated": nowFunc().Add(-time.Hour).Unix(), "airsDayOfWeek": "Sunday",
			"airsTime": "9:00 PM", "rating": "TV-14", "imdbId": s.IMDb, "zap2itId": "", "added": "2020-01-01 00:00:00",
			"addedBy": 1, "siteRating": s.Rating, "siteRatingCount": 1000, "slug": strings.ToLower(dotted(s.Title)),
		}})

		return
	}

	if seg[2] != "episodes" {
		notFound(w, missing)

		return
	}

	const perPage = 100

	pg := max(atoi(r.URL.Query().Get("page")), 1)
	last := max((len(eps)+perPage-1)/perPage, 1)
	from, to := (pg-1)*perPage, min(pg*perPage, len(eps))

	if from >= len(eps) {
		notFound(w, missing)

		return
	}

	data := make([]map[string]any, 0, to-from)
	for i, e := range eps[from:to] {
		data = append(data, map[string]any{
			"id": e.ID, "airedSeason": e.Season, "airedSeasonID": s.TVDB*10 + e.Season, "airedEpisodeNumber": e.Episode,
			"absoluteNumber": from + i + 1, "episodeName": e.Title, "firstAired": e.Aired,
			"overview": "An episode of " + s.Title + ".", "filename": fmt.Sprintf("episodes/%d/%d.jpg", s.TVDB, e.ID),
			"language": map[string]string{"episodeName": "en", "overview": "en"}, "seriesId": s.TVDB, "lastUpdated": 0,
			"guestStars": []string{}, "directors": []string{"Jo Fixture"}, "writers": []string{"Kim Teardown"},
			"dvdSeason": e.Season, "dvdEpisodeNumber": e.Episode, "isMovie": 0, "thumbAuthor": 1, "thumbWidth": "640",
			"thumbHeight": "360", "siteRating": 7.5, "siteRatingCount": 10, "imdbId": "", "contentRating": "TV-14",
		})
	}

	var next, prev any
	if pg < last {
		next = pg + 1
	}

	if pg > 1 {
		prev = pg - 1
	}

	writeJSON(w, http.StatusOK, map[string]any{"links": map[string]any{"first": 1, "last": last, "next": next, "prev": prev}, "data": data})
}

// ---- OMDb: /?i=tt..., /?t=..., /?s=...

func omdb(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	notFoundOMDb := map[string]any{"Response": "False", "Error": "Incorrect IMDb ID."}

	details := func(imdb, title string, year int, date, kind string, runtime int, genres []string, plot string, rating float64, votes int, lang string) map[string]any {
		released := "N/A"
		if t, err := time.Parse("2006-01-02", date); err == nil {
			released = t.Format("02 Jan 2006")
		}

		return map[string]any{
			"Title": title, "Year": itoa(year), "Rated": "PG-13", "Released": released, "Runtime": fmt.Sprintf("%d min", runtime),
			"Genre": strings.Join(genres, ", "), "Director": "Jo Fixture", "Writer": "Kim Teardown",
			"Actors": "Alex Mockingbird, Sam Stubbs", "Plot": plot, "Language": langName(lang), "Country": "United States",
			"Awards": "N/A", "Poster": "https://m.media-amazon.com/images/M/" + imdb + ".jpg",
			"Ratings":   []map[string]string{{"Source": "Internet Movie Database", "Value": fmt.Sprintf("%.1f/10", rating)}},
			"Metascore": "70", "imdbRating": fmt.Sprintf("%.1f", rating), "imdbVotes": commas(votes), "imdbID": imdb,
			"Type": kind, "DVD": "N/A", "BoxOffice": "N/A", "Production": "N/A", "Website": "N/A", "Response": "True",
		}
	}

	movieDetails := func(mv *movie) map[string]any {
		return details(mv.IMDb, mv.Title, mv.Year, mv.Date, "movie", mv.Runtime, mv.Genres, mv.Plot, mv.Rating, mv.Votes, mv.Lang)
	}
	seriesDetails := func(s *series) map[string]any {
		d := details(s.IMDb, s.Title, s.Year, s.episodes()[0].Aired, "series", 45, s.Genres, s.Plot, s.Rating, 1000, s.Lang)
		d["totalSeasons"] = itoa(len(s.Seasons))

		return d
	}

	switch {
	case q.Get("i") != "":
		if mv := movieByIMDb(q.Get("i")); mv != nil {
			writeJSON(w, http.StatusOK, movieDetails(mv))
		} else if s := seriesByIMDb(q.Get("i")); s != nil {
			writeJSON(w, http.StatusOK, seriesDetails(s))
		} else {
			writeJSON(w, http.StatusOK, notFoundOMDb)
		}
	case q.Get("t") != "":
		if mv := movieBy(func(mv *movie) bool { return matches(mv.Title, q.Get("t")) }); mv != nil && q.Get("type") != "series" {
			writeJSON(w, http.StatusOK, movieDetails(mv))
		} else if s := seriesBy(func(s *series) bool { return matches(s.Title, q.Get("t")) }); s != nil {
			writeJSON(w, http.StatusOK, seriesDetails(s))
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"Response": "False", "Error": "Movie not found!"})
		}
	case q.Get("s") != "":
		var out []map[string]any

		if q.Get("type") != "series" {
			for _, mv := range movies {
				if matches(mv.Title, q.Get("s")) && (q.Get("y") == "" || q.Get("y") == itoa(mv.Year)) {
					out = append(out, map[string]any{"Title": mv.Title, "Year": itoa(mv.Year), "imdbID": mv.IMDb, "Type": "movie",
						"Poster": "https://m.media-amazon.com/images/M/" + mv.IMDb + ".jpg"})
				}
			}
		}

		if q.Get("type") != "movie" {
			for _, s := range seriesList {
				if matches(s.Title, q.Get("s")) {
					out = append(out, map[string]any{"Title": s.Title, "Year": itoa(s.Year) + "–", "imdbID": s.IMDb, "Type": "series",
						"Poster": "https://m.media-amazon.com/images/M/" + s.IMDb + ".jpg"})
				}
			}
		}

		if len(out) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"Response": "False", "Error": "Movie not found!"})

			return
		}

		writeJSON(w, http.StatusOK, map[string]any{"Search": out, "totalResults": itoa(len(out)), "Response": "True"})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"Response": "False", "Error": "No API key provided."})
	}
}

func langName(code string) string {
	if code == "de" {
		return "German"
	}

	return "English"
}

// commas formats 15400 as "15,400".
func commas(n int) string {
	s := itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}

	return s
}

// ---- TVmaze: /lookup/shows, /shows/{id}, /search/shows, /singlesearch/shows

func tvmazeShow(s *series) map[string]any {
	status := "Running"
	ended := any(nil)
	eps := s.episodes()

	if s.Status == "Ended" {
		status = "Ended"
		ended = eps[len(eps)-1].Aired
	}

	return map[string]any{
		"id": s.TVmaze, "url": fmt.Sprintf("https://www.tvmaze.com/shows/%d/mock", s.TVmaze), "name": s.Title,
		"type": "Scripted", "language": langName(s.Lang), "genres": s.Genres, "status": status, "runtime": 45,
		"averageRuntime": 45, "premiered": eps[0].Aired, "ended": ended, "officialSite": nil,
		"schedule": map[string]any{"time": "21:00", "days": []string{"Sunday"}}, "rating": map[string]any{"average": s.Rating},
		"weight": 90, "network": map[string]any{"id": 99200, "name": s.Network, "officialSite": nil,
			"country": map[string]any{"name": "United States", "code": "US", "timezone": "America/New_York"}},
		"webChannel": nil, "dvdCountry": nil,
		"externals": map[string]any{"tvrage": nil, "thetvdb": s.TVDB, "imdb": s.IMDb},
		"image": map[string]any{
			"medium":   fmt.Sprintf("https://static.tvmaze.com/uploads/images/medium_portrait/%d.jpg", s.TVmaze),
			"original": fmt.Sprintf("https://static.tvmaze.com/uploads/images/original_untouched/%d.jpg", s.TVmaze),
		},
		"summary": "<p>" + s.Plot + "</p>", "updated": nowFunc().Add(-time.Hour).Unix(),
		"_links": map[string]any{"self": map[string]any{"href": fmt.Sprintf("https://api.tvmaze.com/shows/%d", s.TVmaze)}},
	}
}

func tvmaze(_ *mock, w http.ResponseWriter, r *request) {
	seg := segments(r.URL.Path)
	q := r.URL.Query()
	missing := map[string]any{"name": "Not Found", "message": "", "code": 0, "status": 404}

	var s *series

	switch {
	case len(seg) >= 2 && seg[0] == "lookup":
		switch {
		case q.Get("thetvdb") != "":
			s = seriesBy(func(s *series) bool { return itoa(s.TVDB) == q.Get("thetvdb") })
		case q.Get("imdb") != "":
			s = seriesByIMDb(q.Get("imdb"))
		}
	case len(seg) >= 2 && seg[0] == "search":
		out := []map[string]any{}
		for _, x := range seriesList {
			if matches(x.Title, q.Get("q")) {
				out = append(out, map[string]any{"score": 0.9, "show": tvmazeShow(x)})
			}
		}

		writeJSON(w, http.StatusOK, out)

		return
	case len(seg) >= 2 && seg[0] == "singlesearch":
		s = seriesBy(func(x *series) bool { return matches(x.Title, q.Get("q")) })
	case len(seg) >= 2 && seg[0] == "shows":
		s = seriesBy(func(x *series) bool { return itoa(x.TVmaze) == seg[1] })
		if s != nil && len(seg) >= 3 && seg[2] == "episodes" {
			out := []map[string]any{}
			for _, e := range s.episodes() {
				out = append(out, map[string]any{"id": e.ID, "name": e.Title, "season": e.Season, "number": e.Episode,
					"airdate": e.Aired, "runtime": 45, "type": "regular", "summary": "<p>An episode.</p>"})
			}

			writeJSON(w, http.StatusOK, out)

			return
		}
	}

	if s == nil {
		notFound(w, missing)

		return
	}

	writeJSON(w, http.StatusOK, tvmazeShow(s))
}

// ---- Trakt

func traktMovie(mv *movie) map[string]any {
	return map[string]any{
		"title": mv.Title, "year": mv.Year, "overview": mv.Plot, "released": mv.Date, "runtime": mv.Runtime,
		"rating": mv.Rating, "votes": mv.Votes, "language": mv.Lang, "genres": lower(mv.Genres), "certification": "PG-13",
		"tagline": "Nothing here is real.", "country": "us", "status": "released",
		"ids": map[string]any{"trakt": mv.Trakt, "slug": strings.ToLower(strings.ReplaceAll(mv.Title, " ", "-")), "imdb": mv.IMDb, "tmdb": mv.TMDB},
	}
}

func traktShow(s *series) map[string]any {
	eps := s.episodes()
	status := "returning series"

	if s.Status == "Ended" {
		status = "ended"
	}

	aired := 0
	today := nowFunc().Format("2006-01-02")

	for _, e := range eps {
		if e.Aired <= today {
			aired++
		}
	}

	return map[string]any{
		"title": s.Title, "year": s.Year, "overview": s.Plot, "first_aired": eps[0].Aired + "T01:00:00.000Z",
		"runtime": 45, "certification": "TV-14", "network": s.Network, "country": "us", "status": status,
		"rating": s.Rating, "votes": 1000, "language": s.Lang, "aired_episodes": aired, "genres": lower(s.Genres),
		"ids": map[string]any{"trakt": s.Trakt, "slug": strings.ToLower(strings.ReplaceAll(s.Title, " ", "-")),
			"imdb": s.IMDb, "tmdb": s.TMDB, "tvdb": s.TVDB},
	}
}

func traktEpisode(e *episode) map[string]any {
	return map[string]any{
		"season": e.Season, "number": e.Episode, "title": e.Title, "overview": "An episode of " + e.Serie.Title + ".",
		"first_aired": e.Aired + "T01:00:00.000Z", "runtime": 45, "rating": 7.5, "votes": 50,
		"ids": map[string]any{"trakt": e.ID, "tvdb": e.ID, "tmdb": e.ID},
	}
}

func lower(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToLower(s)
	}

	return out
}

func traktMovieByID(id string) *movie {
	if mv := movieByIMDb(id); mv != nil && strings.HasPrefix(id, "tt") {
		return mv
	}

	return movieBy(func(mv *movie) bool {
		return itoa(mv.Trakt) == id || strings.EqualFold(strings.ReplaceAll(mv.Title, " ", "-"), id)
	})
}

func traktShowByID(id string) *series {
	if s := seriesByIMDb(id); s != nil && strings.HasPrefix(id, "tt") {
		return s
	}

	return seriesBy(func(s *series) bool {
		return itoa(s.Trakt) == id || strings.EqualFold(strings.ReplaceAll(s.Title, " ", "-"), id)
	})
}

func trakt(_ *mock, w http.ResponseWriter, r *request) {
	seg := segments(r.URL.Path)
	q := r.URL.Query()
	missing := map[string]any{"error": "not found"}

	if len(seg) == 0 {
		notFound(w, missing)

		return
	}

	allMovies := func(wrap string) []map[string]any {
		out := []map[string]any{}
		for i, mv := range movies {
			if wrap == "" {
				out = append(out, traktMovie(mv))
			} else {
				out = append(out, map[string]any{wrap: 100 - i, "movie": traktMovie(mv)})
			}
		}

		return out
	}
	allShows := func(wrap string) []map[string]any {
		out := []map[string]any{}
		for i, s := range seriesList {
			if wrap == "" {
				out = append(out, traktShow(s))
			} else {
				out = append(out, map[string]any{wrap: 100 - i, "show": traktShow(s)})
			}
		}

		return out
	}
	listItems := func(kind string) []map[string]any {
		out := []map[string]any{}
		listed := nowFunc().Add(-24 * time.Hour).UTC().Format(time.RFC3339)

		if kind == "" || strings.HasPrefix(kind, "movie") {
			for i, mv := range movies {
				out = append(out, map[string]any{"rank": i + 1, "listed_at": listed, "type": "movie", "movie": traktMovie(mv)})
			}
		}

		if kind == "" || strings.HasPrefix(kind, "show") {
			for i, s := range seriesList {
				out = append(out, map[string]any{"rank": len(movies) + i + 1, "listed_at": listed, "type": "show", "show": traktShow(s)})
			}
		}

		return out
	}

	switch seg[0] {
	case "oauth":
		writeJSON(w, http.StatusOK, map[string]any{"access_token": "mock-access", "token_type": "bearer", "expires_in": 7776000,
			"refresh_token": "mock-refresh", "scope": "public", "created_at": nowFunc().Unix()})

		return
	case "search":
		if len(seg) >= 3 && (seg[1] == "imdb" || seg[1] == "tvdb" || seg[1] == "tmdb" || seg[1] == "trakt") {
			out := []map[string]any{}
			id := seg[2]

			if q.Get("type") != "show" {
				mv := movieByIMDb(id)
				if seg[1] != "imdb" {
					mv = movieByID(atoi(id))
				}

				if mv != nil {
					out = append(out, map[string]any{"type": "movie", "score": 1000, "movie": traktMovie(mv)})
				}
			}

			if q.Get("type") != "movie" {
				s := seriesByIMDb(id)
				if seg[1] != "imdb" {
					s = seriesByID(atoi(id))
				}

				if s != nil {
					out = append(out, map[string]any{"type": "show", "score": 1000, "show": traktShow(s)})
				}
			}

			writeJSON(w, http.StatusOK, out)

			return
		}

		if len(seg) >= 2 {
			out := []map[string]any{}
			text := q.Get("query")

			if strings.Contains(seg[1], "movie") {
				for _, mv := range movies {
					if matches(mv.Title, text) && (q.Get("years") == "" || q.Get("years") == itoa(mv.Year)) {
						out = append(out, map[string]any{"type": "movie", "score": 100, "movie": traktMovie(mv)})
					}
				}
			}

			if strings.Contains(seg[1], "show") {
				for _, s := range seriesList {
					if matches(s.Title, text) {
						out = append(out, map[string]any{"type": "show", "score": 100, "show": traktShow(s)})
					}
				}
			}

			writeJSON(w, http.StatusOK, out)

			return
		}
	case "movies":
		if len(seg) < 2 {
			break
		}

		switch seg[1] {
		case "popular":
			writeJSON(w, http.StatusOK, allMovies(""))

			return
		case "trending":
			writeJSON(w, http.StatusOK, allMovies("watchers"))

			return
		case "anticipated":
			writeJSON(w, http.StatusOK, allMovies("list_count"))

			return
		case "watched", "played", "collected":
			writeJSON(w, http.StatusOK, allMovies("watcher_count"))

			return
		}

		mv := traktMovieByID(seg[1])
		if mv == nil {
			break
		}

		if len(seg) == 2 {
			writeJSON(w, http.StatusOK, traktMovie(mv))

			return
		}

		traktSub(w, seg[2], mv.Title)

		return
	case "shows":
		if len(seg) < 2 {
			break
		}

		switch seg[1] {
		case "popular":
			writeJSON(w, http.StatusOK, allShows(""))

			return
		case "trending":
			writeJSON(w, http.StatusOK, allShows("watchers"))

			return
		case "anticipated":
			writeJSON(w, http.StatusOK, allShows("list_count"))

			return
		case "watched", "played", "collected":
			writeJSON(w, http.StatusOK, allShows("watcher_count"))

			return
		}

		s := traktShowByID(seg[1])
		if s == nil {
			break
		}

		switch {
		case len(seg) == 2:
			writeJSON(w, http.StatusOK, traktShow(s))
		case seg[2] == "seasons" && len(seg) == 3:
			out := []map[string]any{}
			today := nowFunc().Format("2006-01-02")

			for i, n := range s.Seasons {
				aired := 0

				for _, e := range s.episodes() {
					if e.Season == i+1 && e.Aired <= today {
						aired++
					}
				}

				out = append(out, map[string]any{"number": i + 1, "ids": map[string]any{"trakt": s.Trakt*10 + i + 1, "tvdb": s.TVDB*10 + i + 1},
					"episode_count": n, "aired_episodes": aired, "title": fmt.Sprintf("Season %d", i+1),
					"first_aired": s.episode(i+1, 1).Aired + "T01:00:00.000Z", "network": s.Network, "rating": s.Rating, "votes": 100})
			}

			writeJSON(w, http.StatusOK, out)
		case seg[2] == "seasons" && len(seg) == 4:
			out := []map[string]any{}

			for _, e := range s.episodes() {
				if e.Season == atoi(seg[3]) {
					out = append(out, traktEpisode(&e))
				}
			}

			writeJSON(w, http.StatusOK, out)
		case seg[2] == "seasons" && len(seg) >= 6:
			if e := s.episode(atoi(seg[3]), atoi(seg[5])); e != nil {
				writeJSON(w, http.StatusOK, traktEpisode(e))
			} else {
				notFound(w, missing)
			}
		default:
			traktSub(w, seg[2], s.Title)
		}

		return
	case "users":
		// /users/{u}/lists/{l}/items[/{type}], /users/{u}/watchlist[/{type}], .../items/remove
		if r.Method == http.MethodPost {
			traktChanged(w, strings.HasSuffix(r.URL.Path, "/remove"))

			return
		}

		kind := ""
		if n := len(seg); n >= 4 && (seg[n-1] == "movies" || seg[n-1] == "shows" || seg[n-1] == "movie" || seg[n-1] == "show") {
			kind = seg[n-1]
		}

		if len(seg) >= 3 && seg[2] == "lists" && len(seg) == 3 {
			writeJSON(w, http.StatusOK, []map[string]any{{"name": "Mock list", "item_count": len(movies) + len(seriesList),
				"ids": map[string]any{"trakt": 9900, "slug": "mock-list"}}})

			return
		}

		writeJSON(w, http.StatusOK, listItems(kind))

		return
	case "sync":
		if r.Method == http.MethodPost {
			traktChanged(w, strings.HasSuffix(r.URL.Path, "/remove"))

			return
		}

		writeJSON(w, http.StatusOK, []any{})

		return
	case "recommendations":
		if len(seg) > 1 && seg[1] == "shows" {
			writeJSON(w, http.StatusOK, allShows(""))
		} else {
			writeJSON(w, http.StatusOK, allMovies(""))
		}

		return
	case "lists":
		writeJSON(w, http.StatusOK, listItems(""))

		return
	}

	notFound(w, missing)
}

func traktSub(w http.ResponseWriter, sub, title string) {
	switch sub {
	case "aliases":
		writeJSON(w, http.StatusOK, []map[string]string{{"title": title, "country": "us"}, {"title": title + " (DE)", "country": "de"}})
	case "translations":
		writeJSON(w, http.StatusOK, []map[string]string{{"title": title + " (DE)", "overview": "Deutsche Beschreibung.", "language": "de", "country": "de"}})
	case "people":
		writeJSON(w, http.StatusOK, map[string]any{
			"cast": []map[string]any{{"character": "The Lead", "person": map[string]any{"name": "Alex Mockingbird", "ids": map[string]any{"trakt": 99001, "slug": "alex-mockingbird"}}}},
			"crew": map[string]any{"directing": []map[string]any{{"job": "Director", "person": map[string]any{"name": "Jo Fixture", "ids": map[string]any{"trakt": 99003, "slug": "jo-fixture"}}}}},
		})
	default:
		// related, recommendations, videos, ratings, ...
		writeJSON(w, http.StatusOK, []any{})
	}
}

func traktChanged(w http.ResponseWriter, removed bool) {
	zero := map[string]int{"movies": 0, "shows": 0, "seasons": 0, "episodes": 0, "people": 0}
	one := map[string]int{"movies": 1, "shows": 0, "seasons": 0, "episodes": 0, "people": 0}
	key := "added"

	if removed {
		key = "deleted"
	}

	writeJSON(w, http.StatusCreated, map[string]any{key: one, "existing": zero,
		"not_found": map[string]any{"movies": []any{}, "shows": []any{}, "seasons": []any{}, "episodes": []any{}, "people": []any{}}})
}

// ---- image hosts: a placeholder JPEG, colored after the path

func images(_ *mock, w http.ResponseWriter, r *request) {
	sum := crc32.ChecksumIEEE([]byte(r.URL.Path))
	c := color.RGBA{R: uint8(sum), G: uint8(sum >> 8), B: uint8(sum >> 16), A: 255}

	wd, ht := 300, 450
	if strings.Contains(r.URL.Path, "backdrop") || strings.Contains(r.URL.Path, "fanart") || strings.Contains(r.URL.Path, "still") ||
		strings.Contains(r.URL.Path, "episodes/") {
		wd, ht = 640, 360
	}

	img := image.NewRGBA(image.Rect(0, 0, wd, ht))
	for y := range ht {
		for x := range wd {
			shade := uint8(40 * y / ht)
			img.Set(x, y, color.RGBA{R: c.R - min(c.R, shade), G: c.G - min(c.G, shade), B: c.B - min(c.B, shade), A: 255})
		}
	}

	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 70}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(b.Bytes())
}
