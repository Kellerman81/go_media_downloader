package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// OpenSubtitles.com (Api-Key header, optional login) and OpenStreetMap's
// Nominatim (reverse geocoding and place search for the photo pages).

func init() {
	register("opensubtitles", openSubtitles, "api.opensubtitles.com")
	register("nominatim", nominatim, "nominatim.openstreetmap.org")
}

const subtitleText = "1\n00:00:01,000 --> 00:00:04,000\nThis subtitle only exists in tests.\n"

func openSubtitles(_ *mock, w http.ResponseWriter, r *request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	if strings.HasPrefix(path, "/files/") {
		w.Header().Set("Content-Type", "application/x-subrip")
		_, _ = w.Write([]byte(subtitleText))

		return
	}

	if r.Header.Get("Api-Key") == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "You cannot consume this service", "status": 401})
		return
	}

	switch {
	case path == "/infos/formats" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"output_formats": []string{"srt", "vtt"}}})
	case path == "/login" && r.Method == http.MethodPost:
		var login struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		r.json(&login)
		if login.Username == "" || login.Password == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Error, invalid username/password", "status": 401})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"token": "mock-subtitle-token", "status": 200})
	case path == "/download" && r.Method == http.MethodPost:
		var req struct {
			FileID int `json:"file_id"`
		}
		r.json(&req)
		if req.FileID == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "file_id missing", "status": 400})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"link":      fmt.Sprintf("https://api.opensubtitles.com/api/v1/files/%d.srt", req.FileID),
			"file_name": fmt.Sprintf("%d.srt", req.FileID), "remaining": 99, "message": "",
		})
	case path == "/subtitles" && r.Method == http.MethodGet:
		openSubtitlesSearch(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "not found", "status": 404})
	}
}

// openSubtitlesSearch answers any IMDb id with one subtitle per language
// asked for (English when none); the file id encodes the id and language.
func openSubtitlesSearch(w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	id, release := q.Get("imdb_id"), "The.Mock.Heist.2021.1080p.WEB-DL.x264-MOCK"
	if id == "" {
		id = q.Get("parent_imdb_id")
		season, _ := strconv.Atoi(q.Get("season_number"))
		episode, _ := strconv.Atoi(q.Get("episode_number"))
		release = fmt.Sprintf("Mockville.S%02dE%02d.1080p.WEB-DL.x264-MOCK", season, episode)
	}
	num, err := strconv.Atoi(strings.TrimPrefix(id, "tt"))
	if err != nil || num <= 0 {
		writeJSON(w, http.StatusOK, map[string]any{"total_count": 0, "data": []any{}})
		return
	}

	langs := strings.Split(q.Get("languages"), ",")
	if langs[0] == "" {
		langs = []string{"en"}
	}
	data := make([]any, 0, len(langs))
	for i, lang := range langs {
		fileID := (num%100000)*100 + i + 1
		data = append(data, map[string]any{
			"id": strconv.Itoa(fileID), "type": "subtitle",
			"attributes": map[string]any{
				"language": lang, "release": release, "download_count": 100 - i,
				"hearing_impaired": false, "moviehash_match": q.Get("moviehash") != "",
				"files": []map[string]any{{"file_id": fileID, "file_name": release + "." + lang + ".srt"}},
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"total_count": len(data), "data": data})
}

func nominatim(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	switch r.URL.Path {
	case "/status", "/status.php":
		_, _ = w.Write([]byte("OK"))
	case "/reverse":
		lat, err1 := strconv.ParseFloat(q.Get("lat"), 64)
		lon, err2 := strconv.ParseFloat(q.Get("lon"), 64)
		if err1 != nil || err2 != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": 400, "message": "Parameter 'lat' or 'lon' missing."}})
			return
		}
		// Ocean: Nominatim answers 200 with an error text.
		if lat < 0 {
			writeJSON(w, http.StatusOK, map[string]string{"error": "Unable to geocode"})
			return
		}
		town, country := "Mockhausen", "Mockland"
		if lon >= 10 {
			town = "Placeholder City"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"name": town, "display_name": town + ", " + country,
			"address": map[string]string{"city": town, "state": "Mock State", "country": country, "country_code": "mk"},
		})
	case "/search":
		hits := []map[string]string{}
		for _, p := range []struct{ name, lat, lon string }{
			{"Mockhausen, Mock State, Mockland", "52.52000", "9.50000"},
			{"Placeholder City, Mock State, Mockland", "48.10000", "11.50000"},
		} {
			if matches(p.name, q.Get("q")) {
				hits = append(hits, map[string]string{"display_name": p.name, "lat": p.lat, "lon": p.lon, "category": "place", "type": "city"})
			}
		}
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && len(hits) > n {
			hits = hits[:n]
		}
		writeJSON(w, http.StatusOK, hits)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}
