package main

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Plex and Jellyfin/Emby media servers (plex.mock, jellyfin.mock,
// emby.mock): their libraries hold the mock's catalog movies and series.
// Watched state, favorites, the Plex watchlist, playlists and library
// refreshes are kept per server, so a sync or an export can read back
// what it wrote; /_mock/mediaservers shows them, /_mock/reset starts
// over. The token (X-Plex-Token, api_key) may be anything but empty.

func init() {
	register("plex", plex, "discover.provider.plex.tv")
	register("jellyfin", jellyfin)
	register("emby", jellyfin)
}

// mediaState is what one media server remembers.
type mediaState struct {
	Played    map[string]bool `json:"played"`
	Favorites map[string]bool `json:"favorites,omitempty"`
	Watchlist []string        `json:"watchlist,omitempty"` // Plex: plex:// ids
	Playlists []*mediaList    `json:"playlists"`
	Refreshes []string        `json:"refreshes"`
	nextEntry int
}

type mediaList struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Items   []string `json:"items"`
	Entries []int    `json:"entries"` // playlist item ids, parallel to Items
}

type mediaServers struct {
	mu    sync.Mutex
	state map[string]*mediaState
}

// media returns the state of a server ("plex", "jellyfin", "emby"),
// created with a few watched items and favorites so an import has
// something to take over.
func (m *mock) media(server string) *mediaState {
	if m.servers.state == nil {
		m.servers.state = map[string]*mediaState{}
	}
	if s := m.servers.state[server]; s != nil {
		return s
	}

	first := seriesList[0].episodes()[0]
	s := &mediaState{Played: map[string]bool{}, Favorites: map[string]bool{}, nextEntry: 1}
	if server == "plex" {
		s.Played[strconv.Itoa(movies[0].TMDB)] = true
		s.Played[strconv.Itoa(first.ID)] = true
		s.Watchlist = []string{plexGUID("movie", movies[1].TMDB), plexGUID("show", seriesList[1].TMDB)}
	} else {
		s.Played[jfID("m", movies[0].TMDB)] = true
		s.Played[jfID("e", first.ID)] = true
		s.Favorites[jfID("m", movies[1].TMDB)] = true
		s.Favorites[jfID("s", seriesList[1].TMDB)] = true
	}
	m.servers.state[server] = s

	return s
}

func (s *mediaState) playlist(id string) *mediaList {
	for _, p := range s.Playlists {
		if p.ID == id {
			return p
		}
	}

	return nil
}

func (s *mediaState) add(p *mediaList, ids ...string) {
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			p.Items = append(p.Items, id)
			p.Entries = append(p.Entries, s.nextEntry)
			s.nextEntry++
		}
	}
}

func (s *mediaState) remove(p *mediaList, entries []string) {
	for _, e := range entries {
		n, _ := strconv.Atoi(e)
		if i := slices.Index(p.Entries, n); i >= 0 {
			p.Items = slices.Delete(p.Items, i, i+1)
			p.Entries = slices.Delete(p.Entries, i, i+1)
		}
	}
}

// mediaServerName is the server a request is for: the "<name>.mock"
// label, Plex for the Discover host.
func mediaServerName(r *request) string {
	if strings.HasSuffix(r.host, ".mock") {
		labels := strings.Split(strings.TrimSuffix(r.host, ".mock"), ".")
		return labels[len(labels)-1]
	}

	return "plex"
}

// ---- Plex (JSON with Accept: application/json; X-Plex-Token in the query)

const (
	plexMovies = "1"
	plexShows  = "2"
	plexMusic  = "3"
)

func plexGUID(kind string, id int) string { return "plex://" + kind + "/mock" + strconv.Itoa(id) }

func plexContainer(v map[string]any) map[string]any { return map[string]any{"MediaContainer": v} }

func plexMovie(s *mediaState, mv *movie) map[string]any {
	rk := strconv.Itoa(mv.TMDB)
	item := map[string]any{
		"ratingKey": rk, "key": "/library/metadata/" + rk, "guid": plexGUID("movie", mv.TMDB), "type": "movie",
		"title": mv.Title, "year": mv.Year, "summary": mv.Plot, "duration": mv.Runtime * 60000,
		"originallyAvailableAt": mv.Date, "thumb": "/library/metadata/" + rk + "/thumb/1",
		"Guid":  []map[string]string{{"id": "imdb://" + mv.IMDb}, {"id": "tmdb://" + rk}, {"id": plexGUID("movie", mv.TMDB)}},
		"Genre": plexTags(mv.Genres),
	}
	if s.Played[rk] {
		item["viewCount"] = 1
	}

	return item
}

func plexShow(se *series) map[string]any {
	rk := strconv.Itoa(se.TMDB)

	return map[string]any{
		"ratingKey": rk, "key": "/library/metadata/" + rk + "/children", "guid": plexGUID("show", se.TMDB), "type": "show",
		"title": se.Title, "year": se.Year, "summary": se.Plot, "thumb": "/library/metadata/" + rk + "/thumb/1",
		"Guid":  []map[string]string{{"id": "imdb://" + se.IMDb}, {"id": "tvdb://" + strconv.Itoa(se.TVDB)}, {"id": plexGUID("show", se.TMDB)}},
		"Genre": plexTags(se.Genres),
	}
}

func plexEpisode(s *mediaState, ep episode) map[string]any {
	rk := strconv.Itoa(ep.ID)
	item := map[string]any{
		"ratingKey": rk, "key": "/library/metadata/" + rk, "type": "episode", "title": ep.Title,
		"grandparentRatingKey": strconv.Itoa(ep.Serie.TMDB), "grandparentTitle": ep.Serie.Title,
		"parentIndex": ep.Season, "index": ep.Episode, "originallyAvailableAt": ep.Aired, "duration": 42 * 60000,
		"summary": "Episode " + strconv.Itoa(ep.Episode) + " of " + ep.Serie.Title + ".",
	}
	if s.Played[rk] {
		item["viewCount"] = 1
	}

	return item
}

func plexTags(names []string) []map[string]string {
	out := make([]map[string]string, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]string{"tag": n})
	}

	return out
}

// plexItem finds a library item by its ratingKey.
func plexItem(s *mediaState, rk string) map[string]any {
	id, _ := strconv.Atoi(rk)
	if mv := movieBy(func(mv *movie) bool { return mv.TMDB == id }); mv != nil {
		return plexMovie(s, mv)
	}
	if se := seriesBy(func(se *series) bool { return se.TMDB == id }); se != nil {
		return plexShow(se)
	}
	for _, se := range seriesList {
		for _, ep := range se.episodes() {
			if ep.ID == id {
				return plexEpisode(s, ep)
			}
		}
	}

	return nil
}

// plexWatchlistItem is a watchlist entry by its plex:// id.
func plexWatchlistItem(guid string) map[string]any {
	for _, mv := range movies {
		if plexGUID("movie", mv.TMDB) == guid {
			return map[string]any{"type": "movie", "title": mv.Title, "year": mv.Year, "guid": guid, "ratingKey": "mock" + strconv.Itoa(mv.TMDB),
				"Guid": []map[string]string{{"id": "imdb://" + mv.IMDb}, {"id": "tmdb://" + strconv.Itoa(mv.TMDB)}}}
		}
	}
	for _, se := range seriesList {
		if plexGUID("show", se.TMDB) == guid {
			return map[string]any{"type": "show", "title": se.Title, "year": se.Year, "guid": guid, "ratingKey": "mock" + strconv.Itoa(se.TMDB),
				"Guid": []map[string]string{{"id": "imdb://" + se.IMDb}, {"id": "tvdb://" + strconv.Itoa(se.TVDB)}}}
		}
	}

	return nil
}

func plex(m *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if q.Get("X-Plex-Token") == "" && r.Header.Get("X-Plex-Token") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html><head><title>Unauthorized</title></head><body><h1>401 Unauthorized</h1></body></html>"))

		return
	}

	if strings.HasPrefix(r.URL.Path, "/photo/") || strings.Contains(r.URL.Path, "/thumb/") {
		images(m, w, r)
		return
	}

	m.servers.mu.Lock()
	defer m.servers.mu.Unlock()

	s := m.media("plex")
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")

	switch {
	case r.URL.Path == "/identity":
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": 0, "machineIdentifier": "mock-" + mediaServerName(r), "version": "1.41.0"}))
	case r.URL.Path == "/actions/addToWatchlist" || r.URL.Path == "/actions/removeFromWatchlist":
		// ratingKey is the id of the plex:// guid: mock770002.
		guid := ""
		for _, kind := range []string{"movie", "show"} {
			for _, id := range append(movieIDs(), seriesIDs()...) {
				if "mock"+strconv.Itoa(id) == q.Get("ratingKey") && plexWatchlistItem(plexGUID(kind, id)) != nil {
					guid = plexGUID(kind, id)
				}
			}
		}
		if plexWatchlistItem(guid) == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.Watchlist = slices.DeleteFunc(s.Watchlist, func(g string) bool { return g == guid })
		if r.URL.Path == "/actions/addToWatchlist" {
			s.Watchlist = append(s.Watchlist, guid)
		}
		w.WriteHeader(http.StatusOK)
	case r.URL.Path == "/library/sections":
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": 3, "Directory": []map[string]any{
			{"key": plexMovies, "type": "movie", "title": "Movies", "Location": []map[string]any{{"id": 1, "path": "/media/movies"}}},
			{"key": plexShows, "type": "show", "title": "TV Shows", "Location": []map[string]any{{"id": 2, "path": "/media/tv"}}},
			{"key": plexMusic, "type": "artist", "title": "Music", "Location": []map[string]any{{"id": 3, "path": "/media/music"}}},
		}}))
	case len(parts) == 4 && parts[0] == "library" && parts[1] == "sections" && parts[3] == "all":
		var items []map[string]any
		switch {
		case parts[2] == plexMovies:
			for _, mv := range movies {
				items = append(items, plexMovie(s, mv))
			}
		case parts[2] == plexShows && q.Get("type") == "4":
			for _, se := range seriesList {
				for _, ep := range se.episodes() {
					items = append(items, plexEpisode(s, ep))
				}
			}
		case parts[2] == plexShows:
			for _, se := range seriesList {
				items = append(items, plexShow(se))
			}
		case parts[2] != plexMusic:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": len(items), "Metadata": nonNil(items)}))
	case len(parts) == 4 && parts[0] == "library" && parts[1] == "sections" && parts[3] == "refresh":
		s.Refreshes = append(s.Refreshes, strings.TrimSpace("section "+parts[2]+" "+q.Get("path")))
		w.WriteHeader(http.StatusOK)
	case len(parts) == 4 && parts[0] == "library" && parts[1] == "metadata" && parts[3] == "allLeaves":
		id, _ := strconv.Atoi(parts[2])
		se := seriesBy(func(se *series) bool { return se.TMDB == id })
		if se == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var items []map[string]any
		for _, ep := range se.episodes() {
			items = append(items, plexEpisode(s, ep))
		}
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": len(items), "Metadata": items}))
	case len(parts) == 3 && parts[0] == "library" && parts[1] == "metadata":
		item := plexItem(s, parts[2])
		if item == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": 1, "Metadata": []any{item}}))
	case r.URL.Path == "/:/scrobble" || r.URL.Path == "/:/unscrobble":
		if plexItem(s, q.Get("key")) == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.Played[q.Get("key")] = r.URL.Path == "/:/scrobble"
		w.WriteHeader(http.StatusOK)
	case r.URL.Path == "/playlists/all":
		items := make([]map[string]any, 0, len(s.Watchlist))
		for _, g := range s.Watchlist {
			items = append(items, plexWatchlistItem(g))
		}
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": len(items), "Metadata": items}))
	case r.URL.Path == "/playlists" && r.Method == http.MethodGet:
		items := make([]map[string]any, 0, len(s.Playlists))
		for _, p := range s.Playlists {
			items = append(items, map[string]any{"ratingKey": p.ID, "key": "/playlists/" + p.ID + "/items", "title": p.Name,
				"type": "playlist", "playlistType": "video", "leafCount": len(p.Items)})
		}
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": len(items), "Metadata": items}))
	case r.URL.Path == "/playlists" && r.Method == http.MethodPost:
		p := &mediaList{ID: "pl" + strconv.Itoa(len(s.Playlists)+1), Name: q.Get("title")}
		s.add(p, plexURIKeys(q.Get("uri"))...)
		s.Playlists = append(s.Playlists, p)
		writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": 1, "Metadata": []map[string]any{{"ratingKey": p.ID, "title": p.Name}}}))
	case len(parts) >= 3 && parts[0] == "playlists" && parts[2] == "items":
		p := s.playlist(parts[1])
		if p == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			items := make([]map[string]any, 0, len(p.Items))
			for i, rk := range p.Items {
				if item := plexItem(s, rk); item != nil {
					item["playlistItemID"] = p.Entries[i]
					items = append(items, item)
				}
			}
			writeJSON(w, http.StatusOK, plexContainer(map[string]any{"size": len(items), "Metadata": items}))
		case http.MethodPut:
			s.add(p, plexURIKeys(q.Get("uri"))...)
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			if len(parts) == 4 {
				s.remove(p, []string{parts[3]})
			}
			w.WriteHeader(http.StatusOK)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// plexURIKeys are the ratingKeys of a playlist uri:
// server://<machine>/com.plexapp.plugins.library/library/metadata/1,2,3.
func plexURIKeys(uri string) []string {
	_, keys, ok := strings.Cut(uri, "/library/metadata/")
	if !ok {
		return nil
	}

	return strings.Split(keys, ",")
}

func movieIDs() []int {
	out := make([]int, 0, len(movies))
	for _, mv := range movies {
		out = append(out, mv.TMDB)
	}

	return out
}

func seriesIDs() []int {
	out := make([]int, 0, len(seriesList))
	for _, se := range seriesList {
		out = append(out, se.TMDB)
	}

	return out
}

// ---- Jellyfin and Emby (same API; key in the Authorization or X-Emby-Token
// header, or the query)

func jfID(kind string, id int) string { return kind + strconv.Itoa(id) }

var jfUsers = []map[string]string{{"Name": "mock", "Id": "u1"}, {"Name": "admin", "Id": "u2"}}

func jfUserData(s *mediaState, id string) map[string]any {
	return map[string]any{"Played": s.Played[id], "PlayCount": map[bool]int{true: 1}[s.Played[id]],
		"IsFavorite": s.Favorites[id], "PlaybackPositionTicks": 0, "Key": id}
}

func jfMovie(s *mediaState, mv *movie) map[string]any {
	id := jfID("m", mv.TMDB)

	return map[string]any{
		"Id": id, "Name": mv.Title, "ServerId": "mock", "Type": "Movie", "ProductionYear": mv.Year, "Overview": mv.Plot,
		"PremiereDate": mv.Date + "T00:00:00.0000000Z", "RunTimeTicks": int64(mv.Runtime) * 600_000_000, "Genres": mv.Genres,
		"Taglines": []string{"Every answer is prepared."}, "CommunityRating": mv.Rating, "ImageTags": map[string]string{"Primary": "mock"},
		"ProviderIds": map[string]string{"Imdb": mv.IMDb, "Tmdb": strconv.Itoa(mv.TMDB)}, "UserData": jfUserData(s, id),
		"Path": "/jfmedia/movies/" + mv.Title + " (" + strconv.Itoa(mv.Year) + ")/" + mv.Title + ".mkv",
	}
}

func jfSeries(s *mediaState, se *series) map[string]any {
	id := jfID("s", se.TMDB)

	return map[string]any{
		"Id": id, "Name": se.Title, "ServerId": "mock", "Type": "Series", "ProductionYear": se.Year, "Overview": se.Plot,
		"Genres": se.Genres, "CommunityRating": se.Rating, "ImageTags": map[string]string{"Primary": "mock"},
		"ProviderIds": map[string]string{"Imdb": se.IMDb, "Tvdb": strconv.Itoa(se.TVDB), "Tmdb": strconv.Itoa(se.TMDB)},
		"UserData":    jfUserData(s, id),
	}
}

func jfEpisode(s *mediaState, ep episode) map[string]any {
	id := jfID("e", ep.ID)

	return map[string]any{
		"Id": id, "Name": ep.Title, "ServerId": "mock", "Type": "Episode", "SeriesId": jfID("s", ep.Serie.TMDB), "SeriesName": ep.Serie.Title,
		"ParentIndexNumber": ep.Season, "IndexNumber": ep.Episode, "PremiereDate": ep.Aired + "T00:00:00.0000000Z",
		"Overview": "Episode " + strconv.Itoa(ep.Episode) + " of " + ep.Serie.Title + ".", "RunTimeTicks": int64(42) * 600_000_000,
		"UserData": jfUserData(s, id),
	}
}

// jfItem finds an item by id.
func jfItem(s *mediaState, id string) map[string]any {
	if len(id) < 2 {
		return nil
	}
	n, _ := strconv.Atoi(id[1:])
	switch id[0] {
	case 'm':
		if mv := movieBy(func(mv *movie) bool { return mv.TMDB == n }); mv != nil {
			return jfMovie(s, mv)
		}
	case 's':
		if se := seriesBy(func(se *series) bool { return se.TMDB == n }); se != nil {
			return jfSeries(s, se)
		}
	case 'e':
		for _, se := range seriesList {
			for _, ep := range se.episodes() {
				if ep.ID == n {
					return jfEpisode(s, ep)
				}
			}
		}
	}

	return nil
}

// jfItems lists the library items of the asked types.
func jfItems(s *mediaState, types string) []map[string]any {
	var items []map[string]any
	for _, t := range strings.Split(types, ",") {
		switch strings.TrimSpace(t) {
		case "Movie":
			for _, mv := range movies {
				items = append(items, jfMovie(s, mv))
			}
		case "Series":
			for _, se := range seriesList {
				items = append(items, jfSeries(s, se))
			}
		case "Episode":
			for _, se := range seriesList {
				for _, ep := range se.episodes() {
					items = append(items, jfEpisode(s, ep))
				}
			}
		}
	}

	return items
}

// jfPage answers an item list with Jellyfin's paging (StartIndex, Limit).
func jfPage(w http.ResponseWriter, q map[string][]string, items []map[string]any) {
	get := func(k string) int {
		for key, v := range q {
			if strings.EqualFold(key, k) && len(v) > 0 {
				n, _ := strconv.Atoi(v[0])
				return n
			}
		}

		return 0
	}
	total := len(items)
	start, limit := min(get("StartIndex"), total), get("Limit")
	items = items[start:]
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"Items": nonNil(items), "TotalRecordCount": total, "StartIndex": start})
}

func jellyfin(m *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if q.Get("api_key") == "" && q.Get("ApiKey") == "" && r.Header.Get("X-Emby-Token") == "" &&
		!strings.Contains(r.Header.Get("Authorization"), "Token=") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 4 && parts[0] == "Items" && parts[2] == "Images" {
		images(m, w, r)
		return
	}

	m.servers.mu.Lock()
	defer m.servers.mu.Unlock()

	name := mediaServerName(r)
	s := m.media(name)
	user := func(id string) bool {
		return slices.ContainsFunc(jfUsers, func(u map[string]string) bool { return u["Id"] == id })
	}

	switch {
	case r.URL.Path == "/System/Info/Public" || r.URL.Path == "/System/Info":
		writeJSON(w, http.StatusOK, map[string]any{"Id": "mock-" + name, "ServerName": "Mock " + name, "Version": "10.10.7", "ProductName": name})
	case r.URL.Path == "/Users":
		writeJSON(w, http.StatusOK, jfUsers)
	case r.URL.Path == "/Items" && r.Method == http.MethodGet:
		jfPage(w, q, jfItems(s, q.Get("IncludeItemTypes")))
	case len(parts) == 3 && parts[0] == "Shows" && parts[2] == "Episodes":
		item := jfItem(s, parts[1])
		if item == nil || item["Type"] != "Series" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var eps []map[string]any
		for _, ep := range jfItems(s, "Episode") {
			if ep["SeriesId"] == parts[1] {
				eps = append(eps, ep)
			}
		}
		jfPage(w, q, eps)
	case len(parts) == 3 && parts[0] == "Users" && parts[2] == "Items" && user(parts[1]):
		switch {
		case q.Get("IncludeItemTypes") == "Playlist":
			var lists []map[string]any
			for _, p := range s.Playlists {
				lists = append(lists, map[string]any{"Id": p.ID, "Name": p.Name, "Type": "Playlist", "ChildCount": len(p.Items)})
			}
			jfPage(w, q, lists)
		case strings.EqualFold(q.Get("IsFavorite"), "true"):
			var favs []map[string]any
			for _, item := range jfItems(s, q.Get("IncludeItemTypes")) {
				if s.Favorites[item["Id"].(string)] {
					favs = append(favs, item)
				}
			}
			jfPage(w, q, favs)
		default:
			jfPage(w, q, jfItems(s, q.Get("IncludeItemTypes")))
		}
	case len(parts) == 4 && parts[0] == "Users" && (parts[2] == "PlayedItems" || parts[2] == "FavoriteItems") && user(parts[1]):
		if jfItem(s, parts[3]) == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		set := s.Played
		if parts[2] == "FavoriteItems" {
			set = s.Favorites
		}
		if r.Method == http.MethodDelete {
			delete(set, parts[3])
		} else {
			set[parts[3]] = true
		}
		writeJSON(w, http.StatusOK, jfUserData(s, parts[3]))
	case r.URL.Path == "/Library/Refresh" && r.Method == http.MethodPost:
		s.Refreshes = append(s.Refreshes, "all")
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Library/Media/Updated" && r.Method == http.MethodPost:
		var body struct {
			Updates []struct{ Path, UpdateType string }
		}
		if !r.json(&body) || len(body.Updates) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, u := range body.Updates {
			s.Refreshes = append(s.Refreshes, u.UpdateType+" "+u.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/Playlists" && r.Method == http.MethodPost:
		var body struct {
			Name string
			Ids  []string
		}
		r.json(&body)
		if body.Name == "" {
			body.Name = q.Get("Name")
		}
		if len(body.Ids) == 0 && q.Get("Ids") != "" {
			body.Ids = strings.Split(q.Get("Ids"), ",")
		}
		p := &mediaList{ID: "pl" + strconv.Itoa(len(s.Playlists)+1), Name: body.Name}
		s.add(p, body.Ids...)
		s.Playlists = append(s.Playlists, p)
		writeJSON(w, http.StatusOK, map[string]string{"Id": p.ID})
	case len(parts) == 3 && parts[0] == "Playlists" && parts[2] == "Items":
		p := s.playlist(parts[1])
		if p == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			var items []map[string]any
			for i, id := range p.Items {
				if item := jfItem(s, id); item != nil {
					item["PlaylistItemId"] = strconv.Itoa(p.Entries[i])
					items = append(items, item)
				}
			}
			jfPage(w, q, items)
		case http.MethodPost:
			s.add(p, strings.Split(q.Get("Ids"), ",")...)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			s.remove(p, strings.Split(q.Get("EntryIds"), ","))
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// mediaSnapshot is the state of every media server, for /_mock/mediaservers.
func (m *mock) mediaSnapshot() map[string]*mediaState {
	m.servers.mu.Lock()
	defer m.servers.mu.Unlock()

	out := map[string]*mediaState{}
	for k, v := range m.servers.state {
		c := mediaState{Played: maps.Clone(v.Played), Favorites: maps.Clone(v.Favorites),
			Watchlist: slices.Clone(v.Watchlist), Refreshes: slices.Clone(v.Refreshes)}
		for _, p := range v.Playlists {
			c.Playlists = append(c.Playlists, &mediaList{ID: p.ID, Name: p.Name, Items: slices.Clone(p.Items), Entries: slices.Clone(p.Entries)})
		}
		out[k] = &c
	}

	return out
}
