package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Comics (AniList, Comic Vine) and games (IGDB with its Twitch login,
// TheGamesDB, ScreenScraper). The comic catalog: the manga "Stub Hunter"
// (AniList 770001, 2012, still running) and "Placeholder Quest" (770002,
// 2008, three volumes) - both on the AniList list of user "mock" - and
// the comic "Mock Saga" (Comic Vine volume 770001, 2015, Mock Comics,
// three issues). The game catalog: "Super Mock World" (SNES, 1991) on
// IGDB and ScreenScraper, "Stub Quest" (Sega Genesis, 1993) only on
// TheGamesDB.

func init() {
	register("anilist", aniList, "graphql.anilist.co")
	register("comicvine", comicVine, "comicvine.gamespot.com")
	register("twitch", twitchToken, "id.twitch.tv")
	register("igdb", igdb, "api.igdb.com")
	register("thegamesdb", theGamesDB, "api.thegamesdb.net")
	register("screenscraper", screenScraper, "api.screenscraper.fr", "www.screenscraper.fr", "screenscraper.fr")
}

// ---- AniList (GraphQL: POST / with {"query", "variables"})

type aniManga struct {
	id       int
	title    string
	native   string
	year     int
	status   string
	volumes  int
	genres   []string
	summary  string
	listRead int // volumes read on the user's list
	list     string
}

var aniMangas = []aniManga{
	{770001, "Stub Hunter", "スタブハンター", 2012, "RELEASING", 0, []string{"Action", "Fantasy"},
		"A hunter tracks down the <i>stubs</i> nobody implemented.", 2, "CURRENT"},
	{770002, "Placeholder Quest", "プレースホルダー", 2008, "FINISHED", 3, []string{"Adventure"},
		"A quest for the content that was promised.", 0, "PLANNING"},
}

func (a aniManga) json() map[string]any {
	return map[string]any{
		"id": a.id, "title": map[string]any{"english": a.title, "romaji": a.title, "native": a.native}, "synonyms": []string{},
		"startDate": map[string]any{"year": a.year}, "genres": a.genres, "description": a.summary, "status": a.status,
		"isAdult": false, "volumes": a.volumes,
		"coverImage": map[string]any{"extraLarge": "https://s4.anilist.co/file/anilistcdn/media/manga/cover/large/bx" + strconv.Itoa(a.id) + ".jpg",
			"large": "https://s4.anilist.co/file/anilistcdn/media/manga/cover/medium/bx" + strconv.Itoa(a.id) + ".jpg"},
	}
}

func aniList(_ *mock, w http.ResponseWriter, r *request) {
	var req struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if r.Method != http.MethodPost || !r.json(&req) || req.Query == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"errors": []map[string]any{{"message": "Must provide query string.", "status": 400}}, "data": nil})
		return
	}
	str := func(k string) string { s, _ := req.Variables[k].(string); return s }

	if strings.Contains(req.Query, "MediaListCollection") {
		if !strings.EqualFold(str("u"), "mock") {
			writeJSON(w, http.StatusNotFound, map[string]any{"errors": []map[string]any{{"message": "User not found", "status": 404}},
				"data": map[string]any{"MediaListCollection": nil}})
			return
		}
		entries := make([]map[string]any, 0, len(aniMangas))
		for _, a := range aniMangas {
			entries = append(entries, map[string]any{"status": a.list, "progressVolumes": a.listRead, "media": a.json()})
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"MediaListCollection": map[string]any{
			"lists": []map[string]any{{"entries": entries}}}}})
		return
	}

	media := []any{}
	for _, a := range aniMangas {
		if str("s") != "" && matches(a.title, str("s")) {
			media = append(media, a.json())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"Page": map[string]any{"media": media}}})
}

// ---- Comic Vine (/api/..., api_key= and format=json; the envelope's
// status_code tells errors: 100 bad key)

const comicVolume = 770001

var comicIssues = []struct{ id, number, store, cover string }{
	{"7700011", "1", "2015-03-11", "2015-05-01"},
	{"7700012", "2", "2015-04-08", "2015-06-01"},
	{"7700013", "3", "", "2015-07-01"},
}

func comicVolumeJSON() map[string]any {
	return map[string]any{
		"id": comicVolume, "name": "Mock Saga", "start_year": "2015", "deck": "A saga told only in tests.",
		"description": "<p>A saga told <b>only</b> in tests.</p>", "count_of_issues": len(comicIssues),
		"publisher": map[string]any{"id": 7701, "name": "Mock Comics"},
		"image": map[string]any{"medium_url": "https://comicvine.gamespot.com/a/uploads/scale_medium/mock/770001.jpg",
			"original_url": "https://comicvine.gamespot.com/a/uploads/original/mock/770001.jpg"},
	}
}

func comicVine(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasPrefix(r.URL.Path, "/a/uploads/") {
		images(m, w, r)
		return
	}

	q := r.URL.Query()
	envelope := func(status int, results any, total int) {
		writeJSON(w, http.StatusOK, map[string]any{"status_code": status, "error": map[int]string{1: "OK", 101: "Object Not Found"}[status],
			"number_of_total_results": total, "number_of_page_results": total, "limit": 100, "offset": 0, "results": results})
	}
	if q.Get("api_key") == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"status_code": 100, "error": "Invalid API Key", "results": []any{}})
		return
	}

	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "/api/search":
		results := []any{}
		if matches("Mock Saga", q.Get("query")) {
			results = append(results, comicVolumeJSON())
		}
		envelope(1, results, len(results))
	case "/api/volume/4050-" + strconv.Itoa(comicVolume):
		envelope(1, comicVolumeJSON(), 1)
	case "/api/issues":
		results := []any{}
		offset, _ := strconv.Atoi(q.Get("offset"))
		if q.Get("filter") == "volume:"+strconv.Itoa(comicVolume) && offset == 0 {
			for _, is := range comicIssues {
				id, _ := strconv.Atoi(is.id)
				results = append(results, map[string]any{"id": id, "issue_number": is.number, "store_date": nilIfEmpty(is.store), "cover_date": is.cover})
			}
		}
		envelope(1, results, len(results))
	default:
		envelope(101, []any{}, 0)
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}

	return s
}

// ---- IGDB: the Twitch token (POST id.twitch.tv/oauth2/token), then
// POST api.igdb.com/v4/games with an apicalypse body

func twitchToken(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if r.Method != http.MethodPost || r.URL.Path != "/oauth2/token" {
		writeJSON(w, http.StatusNotFound, map[string]any{"status": 404, "message": "not found"})
		return
	}
	if q.Get("client_id") == "" || q.Get("client_secret") == "" || q.Get("grant_type") != "client_credentials" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"status": 400, "message": "invalid client"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": "mock-igdb-token", "expires_in": 5_000_000, "token_type": "bearer"})
}

var (
	apicalypseSearch    = regexp.MustCompile(`search\s+"((?:[^"\\]|\\.)*)"`)
	apicalypsePlatforms = regexp.MustCompile(`platforms\s*=\s*\(([^)]*)\)`)
)

func igdb(_ *mock, w http.ResponseWriter, r *request) {
	if r.Header.Get("Client-ID") == "" || r.Header.Get("Authorization") != "Bearer mock-igdb-token" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Authorization Failure. Have you tried:", "Tip": "Check your Client-ID and Bearer token"})
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/v4/games" {
		writeJSON(w, http.StatusNotFound, []any{})
		return
	}

	body := string(r.body)
	name := ""
	if m := apicalypseSearch.FindStringSubmatch(body); m != nil {
		name = strings.ReplaceAll(m[1], `\"`, `"`)
	}
	var platforms []int
	if m := apicalypsePlatforms.FindStringSubmatch(body); m != nil {
		for _, p := range strings.Split(m[1], ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
				platforms = append(platforms, n)
			}
		}
	}

	games := []any{}
	snes := []int{19}
	if name != "" && matches("Super Mock World", name) && (platforms == nil || slices.ContainsFunc(platforms, func(p int) bool { return slices.Contains(snes, p) })) {
		game := map[string]any{
			"id": 770001, "name": "Super Mock World", "summary": "A plumber tests every pipe.", "first_release_date": 682905600,
			"cover": map[string]any{"id": 1, "image_id": "mock770001"}, "platforms": snes,
			"release_dates": []map[string]any{
				{"date": 682905600, "platform": 19, "release_region": map[string]any{"region": "north_america"}},
				{"date": 701049600, "platform": 19, "release_region": map[string]any{"region": "europe"}},
			},
		}
		if strings.Contains(body, "genres.name") {
			game["genres"] = []map[string]any{{"id": 8, "name": "Platform"}, {"id": 31, "name": "Adventure"}}
			game["age_ratings"] = []map[string]any{
				{"organization": map[string]any{"name": "ESRB"}, "rating_category": map[string]any{"rating": "E"}},
				{"organization": map[string]any{"name": "PEGI"}, "rating_category": map[string]any{"rating": "Three"}},
			}
		}
		games = append(games, game)
	}
	writeJSON(w, http.StatusOK, games)
}

// ---- TheGamesDB (apikey=; every answer carries the key's allowance)

func theGamesDB(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if q.Get("apikey") == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "status": "This route requires and API key and no API key was provided."})
		return
	}
	answer := func(data map[string]any, include map[string]any) {
		out := map[string]any{"code": 200, "status": "Success", "data": data,
			"remaining_monthly_allowance": 2977, "extra_allowance": 0, "allowance_refresh_timer": 2_000_000}
		if include != nil {
			out["include"] = include
		}
		writeJSON(w, http.StatusOK, out)
	}

	switch r.URL.Path {
	case "/v1/API/Limit":
		answer(nil, nil)
	case "/v1/Platforms":
		answer(map[string]any{"count": 3, "platforms": map[string]any{
			"6":  map[string]any{"id": 6, "name": "Super Nintendo (SNES)", "alias": "snes"},
			"18": map[string]any{"id": 18, "name": "Sega Genesis", "alias": "sega-genesis"},
			"36": map[string]any{"id": 36, "name": "Sega Mega Drive", "alias": "sega-mega-drive"},
		}}, nil)
	case "/v1/Genres":
		answer(map[string]any{"count": 2, "genres": map[string]any{
			"1":  map[string]any{"id": 1, "name": "Action"},
			"15": map[string]any{"id": 15, "name": "Platform"},
		}}, nil)
	case "/v1.1/Games/ByGameName", "/v1/Games/ByGameName":
		games := []any{}
		filter := strings.Split(q.Get("filter[platform]"), ",")
		if matches("Stub Quest", q.Get("name")) && (q.Get("filter[platform]") == "" || slices.Contains(filter, "18") || slices.Contains(filter, "36")) {
			games = append(games, map[string]any{"id": 770002, "game_title": "Stub Quest", "release_date": "1993-02-01", "platform": 18,
				"overview": "A hero quests for the missing functions.", "rating": "T - Teen", "genres": []int{1}})
		}
		answer(map[string]any{"count": len(games), "games": games}, map[string]any{"boxart": map[string]any{
			"base_url": map[string]string{"original": "https://cdn.thegamesdb.net/images/original/", "medium": "https://cdn.thegamesdb.net/images/medium/"},
			"data":     map[string]any{"770002": []map[string]any{{"id": 1, "type": "boxart", "side": "front", "filename": "boxart/front/770002-1.jpg"}}},
		}})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "status": "Not Found"})
	}
}

// ---- ScreenScraper (/api2/jeuInfos.php by the ROM's file name; devid
// and devpassword required)

func screenScraper(m *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	path := strings.TrimPrefix(r.URL.Path, "/api2")
	if path == "/mediaJeu.php" || strings.HasPrefix(r.URL.Path, "/medias/") {
		images(m, w, r)
		return
	}
	if q.Get("devid") == "" || q.Get("devpassword") == "" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("Erreur de login : Vérifier vos identifiants développeur !"))

		return
	}

	switch path {
	case "/ssuserInfos.php":
		writeJSON(w, http.StatusOK, map[string]any{"response": map[string]any{"ssuser": map[string]any{
			"id": q.Get("ssid"), "niveau": "1", "maxthreads": "1", "requeststoday": "7", "maxrequestsperday": "20000"}}})
	case "/jeuInfos.php":
		name := strings.NewReplacer("_", " ", ".", " ").Replace(q.Get("romnom"))
		if !matches(name, "Super Mock World") || q.Get("systemeid") != "" && q.Get("systemeid") != "4" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Erreur : Rom/Iso/Dossier non trouvée !  "))

			return
		}
		media := func(typ, region string) map[string]string {
			return map[string]string{"type": typ, "region": region, "format": "jpg",
				"url": "https://api.screenscraper.fr/api2/mediaJeu.php?gameid=770001&media=" + typ + "(" + region + ")"}
		}
		raw, _ := json.Marshal(map[string]any{"response": map[string]any{"jeu": map[string]any{
			"id": "770001", "noms": []map[string]string{{"region": "us", "text": "Super Mock World"}, {"region": "eu", "text": "Super Mock World"}},
			"systeme": map[string]string{"id": "4", "text": "Super Nintendo"},
			"medias":  []map[string]string{media("ss", "wor"), media("box-2D", "us"), media("box-2D", "eu")},
		}}})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
