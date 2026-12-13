package main

import (
	"net/http"
	"testing"
)

func TestTMDBFindAndDetails(t *testing.T) {
	m := newTestMock(t)

	var find struct {
		Movies []struct {
			ID int `json:"id"`
		} `json:"movie_results"`
		TV []struct {
			ID int `json:"id"`
		} `json:"tv_results"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.themoviedb.org/3/find/tt7700001?external_source=imdb_id", ""), &find)

	if len(find.Movies) != 1 || find.Movies[0].ID != 770001 || len(find.TV) != 0 {
		t.Fatalf("find = %+v", find)
	}

	var details struct {
		IMDb        string `json:"imdb_id"`
		ExternalIDs struct {
			TVDB int `json:"tvdb_id"`
		} `json:"external_ids"`
		Seasons []struct {
			Count int `json:"episode_count"`
		} `json:"seasons"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.themoviedb.org/3/tv/770101?append_to_response=external_ids", ""), &details)

	if details.ExternalIDs.TVDB != 770101 || len(details.Seasons) != 3 || details.Seasons[2].Count != 4 {
		t.Fatalf("tv details = %+v", details)
	}

	if w := call(t, m, http.MethodGet, "http://api.themoviedb.org/3/movie/1", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown movie: status %d", w.Code)
	}
}

func TestTVDBEpisodesPaging(t *testing.T) {
	m := newTestMock(t)

	var res struct {
		Links struct {
			Next *int `json:"next"`
			Last int  `json:"last"`
		} `json:"links"`
		Data []struct {
			Season  int    `json:"airedSeason"`
			Episode int    `json:"airedEpisodeNumber"`
			Series  int    `json:"seriesId"`
			Width   string `json:"thumbWidth"`
		} `json:"data"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.thetvdb.com/series/770102/episodes?page=1", ""), &res)

	if len(res.Data) != 15 || res.Links.Next != nil || res.Links.Last != 1 || res.Data[14].Season != 2 || res.Data[14].Episode != 8 {
		t.Fatalf("episodes = %+v", res)
	}

	if w := call(t, m, http.MethodGet, "http://api.thetvdb.com/series/770102/episodes?page=2", ""); w.Code != http.StatusNotFound {
		t.Errorf("page past the end: status %d", w.Code)
	}
}

func TestOMDbNotFoundIs200(t *testing.T) {
	m := newTestMock(t)

	var res map[string]any

	w := call(t, m, http.MethodGet, "http://www.omdbapi.com/?i=tt0000001&apikey=x", "")
	decode(t, w, &res)

	if w.Code != http.StatusOK || res["Response"] != "False" {
		t.Fatalf("status %d, %v", w.Code, res)
	}

	decode(t, call(t, m, http.MethodGet, "http://www.omdbapi.com/?i=tt7700001&apikey=x", ""), &res)

	if res["Title"] != "The Mock Heist" || res["Released"] != "11 Jun 2021" || res["imdbVotes"] != "15,400" {
		t.Fatalf("details = %v", res)
	}
}

func TestTraktSearchByIMDb(t *testing.T) {
	m := newTestMock(t)

	var res []struct {
		Type string `json:"type"`
		Show struct {
			IDs struct {
				TVDB int `json:"tvdb"`
			} `json:"ids"`
		} `json:"show"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.trakt.tv/search/imdb/tt7700103?type=show", ""), &res)

	if len(res) != 1 || res[0].Type != "show" || res[0].Show.IDs.TVDB != 770103 {
		t.Fatalf("search = %+v", res)
	}
}

func TestImagesAreJPEG(t *testing.T) {
	m := newTestMock(t)

	w := call(t, m, http.MethodGet, "http://image.tmdb.org/t/p/w500/mock-movie-770001.jpg", "")
	if w.Header().Get("Content-Type") != "image/jpeg" || w.Body.Len() < 100 || w.Body.Bytes()[0] != 0xFF {
		t.Fatalf("image: %s, %d bytes", w.Header().Get("Content-Type"), w.Body.Len())
	}
}
