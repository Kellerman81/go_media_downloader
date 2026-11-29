package trakt

import (
	"bytes"
	"context"
	"encoding/json"
)

// WatchedItem is a movie or episode the Trakt account watched: by the
// movie's IDs, an episode by its show's IDs with season and number.
type WatchedItem struct {
	Episode        bool
	IMDB           string
	TMDB, TVDB     int
	Season, Number int
}

// historyBatch is how many items one /sync/history request adds.
const historyBatch = 100

// GetWatched returns the account's watched movies and episodes
// (/sync/watched/movies and /shows; needs the OAuth token).
func (p *Provider) GetWatched(ctx context.Context) ([]WatchedItem, error) {
	type moviesMovie struct {
		IDs TraktIDs `json:"ids"`
	}

	var movies []struct {
		Movie moviesMovie `json:"movie"`
	}

	if err := p.MakeRequest(ctx, "GET", "/sync/watched/movies", nil, &movies); err != nil {
		return nil, err
	}

	type showsShow struct {
		IDs TraktIDs `json:"ids"`
	}

	type showsSeasonsEpisodes struct {
		Number int `json:"number"`
	}

	type showsSeasons struct {
		Number   int                    `json:"number"`
		Episodes []showsSeasonsEpisodes `json:"episodes"`
	}

	var shows []struct {
		Show    showsShow      `json:"show"`
		Seasons []showsSeasons `json:"seasons"`
	}

	if err := p.MakeRequest(ctx, "GET", "/sync/watched/shows", nil, &shows); err != nil {
		return nil, err
	}

	out := make([]WatchedItem, 0, len(movies))
	for _, m := range movies {
		out = append(out, WatchedItem{IMDB: m.Movie.IDs.IMDB, TMDB: m.Movie.IDs.TMDB})
	}

	for _, s := range shows {
		for _, se := range s.Seasons {
			for _, e := range se.Episodes {
				out = append(out, WatchedItem{
					Episode: true,
					IMDB:    s.Show.IDs.IMDB,
					TMDB:    s.Show.IDs.TMDB,
					TVDB:    s.Show.IDs.TVDB,
					Season:  se.Number,
					Number:  e.Number,
				})
			}
		}
	}

	return out, nil
}

// historyIDs are the IDs Trakt finds an item by (the ones known).
type historyIDs struct {
	IMDB string `json:"imdb,omitempty"`
	TMDB int    `json:"tmdb,omitempty"`
	TVDB int    `json:"tvdb,omitempty"`
}

type historyEpisode struct {
	Number int `json:"number"`
}

type historySeason struct {
	Number   int              `json:"number"`
	Episodes []historyEpisode `json:"episodes"`
}

type historyShow struct {
	IDs     historyIDs      `json:"ids"`
	Seasons []historySeason `json:"seasons"`
}

type historyMovie struct {
	IDs historyIDs `json:"ids"`
}

// historyBody is a /sync/history request: movies, and episodes grouped by
// show and season.
func historyBody(items []WatchedItem) any {
	body := struct {
		Movies []historyMovie `json:"movies,omitempty"`
		Shows  []historyShow  `json:"shows,omitempty"`
	}{}

	shows := make(map[historyIDs]int)

	for _, it := range items {
		if !it.Episode {
			body.Movies = append(
				body.Movies,
				historyMovie{IDs: historyIDs{IMDB: it.IMDB, TMDB: it.TMDB}},
			)

			continue
		}

		ids := historyIDs{IMDB: it.IMDB, TVDB: it.TVDB}

		i, ok := shows[ids]
		if !ok {
			i = len(body.Shows)
			shows[ids] = i
			body.Shows = append(body.Shows, historyShow{IDs: ids})
		}

		sh := &body.Shows[i]

		j := -1
		for k := range sh.Seasons {
			if sh.Seasons[k].Number == it.Season {
				j = k
			}
		}

		if j == -1 {
			sh.Seasons = append(sh.Seasons, historySeason{Number: it.Season})
			j = len(sh.Seasons) - 1
		}

		sh.Seasons[j].Episodes = append(sh.Seasons[j].Episodes, historyEpisode{Number: it.Number})
	}

	return body
}

// AddToHistory marks movies and episodes watched on Trakt (/sync/history),
// historyBatch per request. It returns how many Trakt added.
func (p *Provider) AddToHistory(ctx context.Context, items []WatchedItem) (int, error) {
	added := 0

	for start := 0; start < len(items); start += historyBatch {
		b, err := json.Marshal(historyBody(items[start:min(start+historyBatch, len(items))]))
		if err != nil {
			return added, err
		}

		type resAdded struct {
			Movies   int `json:"movies"`
			Episodes int `json:"episodes"`
		}

		var res struct {
			Added resAdded `json:"added"`
		}

		if err := p.MakeRequest(
			ctx,
			"POST",
			"/sync/history",
			bytes.NewReader(b),
			&res,
		); err != nil {
			return added, err
		}

		added += res.Added.Movies + res.Added.Episodes
	}

	return added, nil
}
