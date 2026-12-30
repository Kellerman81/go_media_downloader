package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The music catalog: one invented album, "Placeholder Sessions" (2019) by
// "The Mock Ensemble", with three tracks. Every music service knows it
// under its own ids (MusicBrainz UUIDs below, 770001-style numbers
// elsewhere) and answers anything else with an empty result.

func init() {
	register("musicbrainz", musicBrainz, "musicbrainz.org")
	register("coverartarchive", coverArtArchive, "coverartarchive.org")
	register("acoustid", acoustID, "api.acoustid.org")
	register("lastfm", lastFM, "ws.audioscrobbler.com")
	register("discogs", discogs, "api.discogs.com")
	register("deezer", deezer, "api.deezer.com")
	register("theaudiodb", theAudioDB, "www.theaudiodb.com", "theaudiodb.com")
	register("itunes", iTunes, "itunes.apple.com")
	register("lyrics", lyrics, "api.lyrics.ovh", "lrclib.net")
}

// lyrics answers LyricsOVH (/v1/<artist>/<title>) with a line naming both;
// LRCLIB, the second source, knows no song.
func lyrics(_ *mock, w http.ResponseWriter, r *request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if r.host != "api.lyrics.ovh" || len(parts) != 3 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "No lyrics found"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"lyrics": "Mock lyrics of " + parts[2] + " by " + parts[1]})
}

const (
	musicArtist  = "The Mock Ensemble"
	musicAlbum   = "Placeholder Sessions"
	musicDate    = "2019-05-03"
	musicBarcode = "0770000770017"

	mbArtistID       = "77000000-0000-4000-8000-000000000001"
	mbReleaseID      = "77000000-0000-4000-8000-000000000002"
	mbReleaseGroupID = "77000000-0000-4000-8000-000000000003"
	mbLabelID        = "77000000-0000-4000-8000-000000000004"
)

type musicTrack struct {
	title string
	secs  int
}

var musicTracks = []musicTrack{{"Opening Test", 215}, {"Second Assertion", 187}, {"Final Teardown", 243}}

func (t musicTrack) recordingID(i int) string {
	return fmt.Sprintf("77000000-0000-4000-8000-0000000001%02d", i+1)
}

func (t musicTrack) trackID(i int) string {
	return fmt.Sprintf("77000000-0000-4000-8000-0000000002%02d", i+1)
}

func isrc(i int) string { return fmt.Sprintf("XXMCK19%05d", i+1) }

func musicTotalSecs() int {
	n := 0
	for _, t := range musicTracks {
		n += t.secs
	}

	return n
}

// albumImage is a cover URL on the image mock.
func albumImage(size string) string {
	return "https://e-cdns-images.dzcdn.net/images/cover/placeholder-sessions/" + size + ".jpg"
}

var luceneField = regexp.MustCompile(`\b[a-z_-]+:`)

// luceneText strips the field names, operators and escapes of a
// MusicBrainz search query, leaving the words.
func luceneText(q string) string {
	q = luceneField.ReplaceAllString(q, " ")
	q = strings.NewReplacer(`\`, "", `"`, " ", "(", " ", ")", " ", " AND ", " ", " OR ", " ", "~", " ").Replace(q)

	return q
}

// ---- MusicBrainz (/ws/2, JSON)

func mbArtistCredit() []map[string]any {
	return []map[string]any{{"name": musicArtist, "joinphrase": "",
		"artist": map[string]any{"id": mbArtistID, "name": musicArtist, "sort-name": "Mock Ensemble, The"}}}
}

func mbArtistJSON() map[string]any {
	return map[string]any{
		"id": mbArtistID, "name": musicArtist, "sort-name": "Mock Ensemble, The", "type": "Group",
		"country": "XW", "area": map[string]any{"name": "Mockland"}, "score": 100,
		"life-span": map[string]any{"begin": "2010", "ended": false},
		"tags":      []map[string]any{{"name": "rock", "count": 3}},
		"relations": []map[string]any{{"type": "official homepage", "url": map[string]any{"resource": "https://mock-ensemble.example.org"}}},
	}
}

func mbReleaseGroupJSON() map[string]any {
	return map[string]any{"id": mbReleaseGroupID, "title": musicAlbum, "primary-type": "Album",
		"secondary-types": []string{}, "first-release-date": musicDate}
}

// mbReleaseJSON is the release; with tracks for the lookup by id.
func mbReleaseJSON(tracks bool) map[string]any {
	medium := map[string]any{"position": 1, "format": "CD", "track-count": len(musicTracks)}
	if tracks {
		list := make([]map[string]any, 0, len(musicTracks))
		for i, t := range musicTracks {
			list = append(list, map[string]any{
				"id": t.trackID(i), "number": strconv.Itoa(i + 1), "position": i + 1, "title": t.title, "length": t.secs * 1000,
				"recording": map[string]any{"id": t.recordingID(i), "title": t.title, "length": t.secs * 1000, "isrcs": []string{isrc(i)}},
			})
		}
		medium["tracks"] = list
	}

	return map[string]any{
		"id": mbReleaseID, "title": musicAlbum, "status": "Official", "date": musicDate, "country": "XW",
		"barcode": musicBarcode, "score": 100, "release-group": mbReleaseGroupJSON(), "artist-credit": mbArtistCredit(),
		"label-info":          []map[string]any{{"catalog-number": "MOCK-001", "label": map[string]any{"id": mbLabelID, "name": "Mock Records"}}},
		"text-representation": map[string]any{"language": "eng"},
		"tags":                []map[string]any{{"name": "rock", "count": 2}},
		"media":               []map[string]any{medium},
	}
}

func mbRecordingJSON(i int) map[string]any {
	t := musicTracks[i]

	return map[string]any{
		"id": t.recordingID(i), "title": t.title, "length": t.secs * 1000, "isrcs": []string{isrc(i)},
		"artist-credit": mbArtistCredit(), "releases": []map[string]any{mbReleaseJSON(false)},
	}
}

func musicBrainz(_ *mock, w http.ResponseWriter, r *request) {
	missing := map[string]string{"error": "Not Found", "help": "For usage, please see: https://musicbrainz.org/development/mmd"}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/ws/2"), "/"), "/")
	q := r.URL.Query()
	query := luceneText(q.Get("query"))
	none := func(key string) { writeJSON(w, http.StatusOK, map[string]any{"count": 0, "offset": 0, key: []any{}}) }

	switch {
	case parts[0] == "artist" && len(parts) == 1:
		if q.Get("query") == "" || !matches(musicArtist, query) {
			none("artists")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"count": 1, "offset": 0, "artists": []any{mbArtistJSON()}})
	case parts[0] == "artist" && len(parts) == 2 && parts[1] == mbArtistID:
		writeJSON(w, http.StatusOK, mbArtistJSON())
	case parts[0] == "release" && len(parts) == 1:
		hit := false
		switch {
		case q.Get("artist") != "":
			// One page: later offsets are empty.
			hit = q.Get("artist") == mbArtistID && (q.Get("offset") == "" || q.Get("offset") == "0")
		case strings.Contains(q.Get("query"), "barcode:"):
			hit = strings.Contains(q.Get("query"), musicBarcode)
		case strings.Contains(q.Get("query"), "rgid:"):
			hit = strings.Contains(q.Get("query"), mbReleaseGroupID)
		case q.Get("query") != "":
			hit = matches(musicAlbum+" "+musicArtist, query)
		}
		if !hit {
			none("releases")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"count": 1, "offset": 0, "releases": []any{mbReleaseJSON(false)}})
	case parts[0] == "release" && len(parts) == 2 && parts[1] == mbReleaseID:
		writeJSON(w, http.StatusOK, mbReleaseJSON(true))
	case parts[0] == "release-group" && len(parts) == 2 && parts[1] == mbReleaseGroupID:
		rg := mbReleaseGroupJSON()
		rg["artist-credit"] = mbArtistCredit()
		rg["releases"] = []any{mbReleaseJSON(false)}
		rg["relations"] = []any{}
		writeJSON(w, http.StatusOK, rg)
	case parts[0] == "recording" && len(parts) == 2:
		for i, t := range musicTracks {
			if t.recordingID(i) == parts[1] {
				writeJSON(w, http.StatusOK, mbRecordingJSON(i))
				return
			}
		}
		notFound(w, missing)
	case parts[0] == "isrc" && len(parts) == 2:
		for i := range musicTracks {
			if isrc(i) == strings.ToUpper(parts[1]) {
				writeJSON(w, http.StatusOK, map[string]any{"isrc": isrc(i), "recordings": []any{mbRecordingJSON(i)}})
				return
			}
		}
		notFound(w, missing)
	case parts[0] == "label" && len(parts) == 2 && parts[1] == mbLabelID:
		writeJSON(w, http.StatusOK, map[string]any{"id": mbLabelID, "name": "Mock Records", "type": "Original Production", "country": "XW"})
	case parts[0] == "series" && len(parts) == 1:
		none("series")
	default:
		notFound(w, missing)
	}
}

// coverArtArchive: the front cover of the release, the image list of the
// release group.
func coverArtArchive(m *mock, w http.ResponseWriter, r *request) {
	switch r.URL.Path {
	case "/release/" + mbReleaseID + "/front", "/release/" + mbReleaseID + "/front-500", "/release-group/" + mbReleaseGroupID + "/front":
		images(m, w, r)
	case "/release-group/" + mbReleaseGroupID, "/release/" + mbReleaseID:
		writeJSON(w, http.StatusOK, map[string]any{"release": "https://musicbrainz.org/release/" + mbReleaseID, "images": []map[string]any{{
			"front": true, "back": false, "types": []string{"Front"}, "approved": true,
			"image":      "https://coverartarchive.org/release/" + mbReleaseID + "/front",
			"thumbnails": map[string]string{"250": "https://coverartarchive.org/release/" + mbReleaseID + "/front-250", "500": "https://coverartarchive.org/release/" + mbReleaseID + "/front-500"},
		}}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// ---- AcoustID (/v2/lookup, /v2/submit; client= is the key)

func acoustID(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		q = r.Form
	}
	if q.Get("client") == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"status": "error", "error": map[string]any{"code": 4, "message": "invalid API key"}})
		return
	}

	artists := []map[string]string{{"id": mbArtistID, "name": musicArtist}}
	release := map[string]any{
		"id": mbReleaseID, "title": musicAlbum, "country": "XW", "date": map[string]int{"year": 2019, "month": 5, "day": 3},
		"track_count": len(musicTracks), "medium_count": 1, "artists": artists,
	}
	result := func(i int) map[string]any {
		t := musicTracks[i]
		rel := map[string]any{}
		for k, v := range release {
			rel[k] = v
		}
		rel["mediums"] = []map[string]any{{"position": 1, "format": "CD", "track_count": len(musicTracks),
			"tracks": []map[string]any{{"position": i + 1, "title": t.title, "artists": artists}}}}

		return map[string]any{
			"id": fmt.Sprintf("acoustid-mock-%d", i+1), "score": 0.97,
			"recordings": []map[string]any{{
				"id": t.recordingID(i), "title": t.title, "duration": t.secs, "sources": 5, "artists": artists,
				"releasegroups": []map[string]any{{"id": mbReleaseGroupID, "title": musicAlbum, "type": "Album",
					"secondarytypes": []string{}, "artists": artists, "releases": []any{rel}}},
				"releases": []any{rel},
			}},
		}
	}
	// A fingerprint is matched by its duration, else it is the first track.
	pick := func(duration string) int {
		d, _ := strconv.Atoi(duration)
		for i, t := range musicTracks {
			if d >= t.secs-2 && d <= t.secs+2 {
				return i
			}
		}

		return 0
	}

	switch strings.TrimPrefix(r.URL.Path, "/v2") {
	case "/lookup":
		if q.Get("batch") == "1" {
			var results []map[string]any
			for i := 0; q.Get(fmt.Sprintf("fingerprint.%d", i)) != ""; i++ {
				res := result(pick(q.Get(fmt.Sprintf("duration.%d", i))))
				res["index"] = i
				results = append(results, res)
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "results": results})
			return
		}
		if q.Get("fingerprint") == "" && q.Get("trackid") == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"status": "error", "error": map[string]any{"code": 2, "message": "missing required parameter \"fingerprint\""}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "results": []any{result(pick(q.Get("duration")))}})
	case "/submit":
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "submissions": []map[string]any{{"id": 770001, "index": 0, "status": "pending"}}})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"status": "error", "error": map[string]any{"code": 1, "message": "unknown method"}})
	}
}

// ---- Last.fm (/2.0/?method=...; api_key=)

func lastFMImages() []map[string]string {
	return []map[string]string{{"#text": albumImage("small"), "size": "small"}, {"#text": albumImage("large"), "size": "extralarge"}}
}

func lastFM(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if q.Get("api_key") == "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": 10, "message": "Invalid API key - You must be granted a valid key by last.fm"})
		return
	}
	nope := func() {
		writeJSON(w, http.StatusOK, map[string]any{"error": 6, "message": "The item you supplied could not be found"})
	}
	attr := map[string]string{"page": "1", "perPage": "50", "total": "1", "totalPages": "1"}
	chartArtist := map[string]any{"name": musicArtist, "playcount": "7700", "listeners": "770", "mbid": mbArtistID,
		"url": "https://www.last.fm/music/The+Mock+Ensemble", "image": lastFMImages()}
	chartTrack := map[string]any{"name": musicTracks[0].title, "playcount": "7700", "listeners": "770", "mbid": musicTracks[0].recordingID(0),
		"duration": strconv.Itoa(musicTracks[0].secs), "artist": map[string]string{"name": musicArtist, "mbid": mbArtistID}, "image": lastFMImages()}
	albumRef := map[string]any{"name": musicAlbum, "mbid": mbReleaseID, "url": "https://www.last.fm/music/The+Mock+Ensemble/Placeholder+Sessions",
		"artist": map[string]string{"name": musicArtist, "mbid": mbArtistID}, "image": lastFMImages()}

	switch method := strings.ToLower(q.Get("method")); method {
	case "chart.gettopartists", "tag.gettopartists":
		writeJSON(w, http.StatusOK, map[string]any{"artists": map[string]any{"artist": []any{chartArtist}, "@attr": attr}})
	case "geo.gettopartists":
		writeJSON(w, http.StatusOK, map[string]any{"topartists": map[string]any{"artist": []any{chartArtist}, "@attr": attr}})
	case "chart.gettoptracks", "geo.gettoptracks":
		writeJSON(w, http.StatusOK, map[string]any{"tracks": map[string]any{"track": []any{chartTrack}, "@attr": attr}})
	case "tag.gettopalbums":
		writeJSON(w, http.StatusOK, map[string]any{"albums": map[string]any{"album": []any{albumRef}, "@attr": attr}})
	case "artist.getinfo":
		if q.Get("mbid") != mbArtistID && !strings.EqualFold(q.Get("artist"), musicArtist) {
			nope()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"artist": map[string]any{
			"name": musicArtist, "mbid": mbArtistID, "url": chartArtist["url"], "image": lastFMImages(),
			"stats":   map[string]string{"listeners": "770", "playcount": "7700"},
			"similar": map[string]any{"artist": []map[string]string{{"name": "Placeholder Quartet", "url": "https://www.last.fm/music/Placeholder+Quartet"}}},
			"tags":    map[string]any{"tag": []map[string]string{{"name": "rock", "url": "https://www.last.fm/tag/rock"}}},
			"bio":     map[string]string{"summary": "A band that only plays in tests.", "content": "A band that only plays in tests."},
		}})
	case "album.getinfo":
		if q.Get("mbid") != mbReleaseID && (!strings.EqualFold(q.Get("artist"), musicArtist) || !strings.EqualFold(q.Get("album"), musicAlbum)) {
			nope()
			return
		}
		tracks := make([]map[string]any, 0, len(musicTracks))
		for i, t := range musicTracks {
			tracks = append(tracks, map[string]any{"name": t.title, "url": "https://www.last.fm/music/The+Mock+Ensemble/_/" + strings.ReplaceAll(t.title, " ", "+"),
				"duration": t.secs, "@attr": map[string]int{"rank": i + 1}, "artist": map[string]string{"name": musicArtist, "mbid": mbArtistID}})
		}
		writeJSON(w, http.StatusOK, map[string]any{"album": map[string]any{
			"name": musicAlbum, "artist": musicArtist, "mbid": mbReleaseID, "url": albumRef["url"], "image": lastFMImages(),
			"listeners": "770", "playcount": "7700", "tracks": map[string]any{"track": tracks},
			"tags": map[string]any{"tag": []map[string]string{{"name": "rock", "url": "https://www.last.fm/tag/rock"}}},
			"wiki": map[string]string{"summary": "An album recorded for test suites.", "content": "An album recorded for test suites."},
		}})
	case "artist.search":
		var hits []any
		if matches(musicArtist, q.Get("artist")) {
			hits = append(hits, map[string]any{"name": musicArtist, "mbid": mbArtistID, "listeners": "770", "url": chartArtist["url"], "image": lastFMImages()})
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": map[string]any{"opensearch:totalResults": strconv.Itoa(len(hits)),
			"artistmatches": map[string]any{"artist": nonNil(hits)}}})
	case "album.search":
		var hits []any
		if matches(musicAlbum, q.Get("album")) {
			hits = append(hits, map[string]any{"name": musicAlbum, "artist": musicArtist, "mbid": mbReleaseID, "url": albumRef["url"], "image": lastFMImages()})
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": map[string]any{"opensearch:totalResults": strconv.Itoa(len(hits)),
			"albummatches": map[string]any{"album": nonNil(hits)}}})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"error": 3, "message": "Invalid Method - No method with that name in this package"})
	}
}

// ---- Discogs (Authorization: Discogs token=...)

const (
	discogsRelease = 770001
	discogsMaster  = 770002
	discogsArtist  = 770003
	discogsLabel   = 770004
)

func discogsTracklist() []map[string]any {
	list := make([]map[string]any, 0, len(musicTracks))
	for i, t := range musicTracks {
		list = append(list, map[string]any{"position": strconv.Itoa(i + 1), "type_": "track", "title": t.title,
			"duration": fmt.Sprintf("%d:%02d", t.secs/60, t.secs%60)})
	}

	return list
}

func discogsReleaseJSON() map[string]any {
	return map[string]any{
		"id": discogsRelease, "title": musicAlbum, "year": 2019, "country": "Mockland", "released": musicDate, "master_id": discogsMaster,
		"artists": []map[string]any{{"id": discogsArtist, "name": musicArtist, "join": ""}},
		"labels":  []map[string]any{{"id": discogsLabel, "name": "Mock Records", "catno": "MOCK-001"}},
		"formats": []map[string]any{{"name": "CD", "qty": "1", "descriptions": []string{"Album"}}},
		"genres":  []string{"Rock"}, "styles": []string{"Indie Rock"}, "tracklist": discogsTracklist(),
		"identifiers": []map[string]string{{"type": "Barcode", "value": musicBarcode}},
		"images":      []map[string]any{{"type": "primary", "uri": albumImage("600"), "uri150": albumImage("150"), "width": 600, "height": 600}},
		"community":   map[string]any{"have": 77, "want": 7, "rating": map[string]any{"count": 7, "average": 4.2}},
	}
}

func discogsSummary() map[string]any {
	return map[string]any{"id": discogsRelease, "type": "release", "title": musicArtist + " - " + musicAlbum, "year": "2019",
		"country": "Mockland", "cover_image": albumImage("600"), "thumb": albumImage("150"), "master_id": discogsMaster,
		"format": []string{"CD", "Album"}, "label": []string{"Mock Records"}, "genre": []string{"Rock"}, "style": []string{"Indie Rock"},
		"barcode": []string{musicBarcode}, "catno": "MOCK-001", "resource_url": fmt.Sprintf("https://api.discogs.com/releases/%d", discogsRelease)}
}

func discogs(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	page := map[string]int{"page": 1, "pages": 1, "per_page": 50}
	paged := func(key string, items []any) {
		p := map[string]int{"items": len(items)}
		for k, v := range page {
			p[k] = v
		}
		writeJSON(w, http.StatusOK, map[string]any{"pagination": p, key: items})
	}

	switch r.URL.Path {
	case "/database/search":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Discogs ") {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "You must authenticate to access this resource."})
			return
		}
		var hits []any
		switch {
		case q.Get("barcode") != "":
			if strings.TrimLeft(q.Get("barcode"), "0") == strings.TrimLeft(musicBarcode, "0") {
				hits = append(hits, discogsSummary())
			}
		case q.Get("type") == "artist":
			if matches(musicArtist, q.Get("q")+" "+q.Get("artist")) {
				hits = append(hits, map[string]any{"id": discogsArtist, "type": "artist", "title": musicArtist, "thumb": albumImage("150"), "cover_image": albumImage("600")})
			}
		default:
			if matches(musicArtist+" "+musicAlbum, strings.Join([]string{q.Get("q"), q.Get("artist"), q.Get("release_title")}, " ")) {
				hits = append(hits, discogsSummary())
			}
		}
		paged("results", nonNil(hits))
	case fmt.Sprintf("/releases/%d", discogsRelease):
		writeJSON(w, http.StatusOK, discogsReleaseJSON())
	case fmt.Sprintf("/masters/%d", discogsMaster):
		writeJSON(w, http.StatusOK, map[string]any{"id": discogsMaster, "title": musicAlbum, "year": 2019, "main_release": discogsRelease,
			"artists": []map[string]any{{"id": discogsArtist, "name": musicArtist}}, "genres": []string{"Rock"}, "styles": []string{"Indie Rock"},
			"tracklist": discogsTracklist(), "images": discogsReleaseJSON()["images"]})
	case fmt.Sprintf("/masters/%d/versions", discogsMaster):
		paged("versions", []any{map[string]any{"id": discogsRelease, "title": musicAlbum, "format": "CD, Album", "label": "Mock Records",
			"country": "Mockland", "released": "2019", "catno": "MOCK-001", "thumb": albumImage("150")}})
	case fmt.Sprintf("/artists/%d", discogsArtist):
		writeJSON(w, http.StatusOK, map[string]any{"id": discogsArtist, "name": musicArtist, "realname": "", "profile": "A band that only plays in tests.",
			"urls": []string{"https://mock-ensemble.example.org"}, "namevariations": []string{"Mock Ensemble"},
			"images": []map[string]any{{"type": "primary", "uri": albumImage("600"), "uri150": albumImage("150")}}})
	case fmt.Sprintf("/artists/%d/releases", discogsArtist), fmt.Sprintf("/labels/%d/releases", discogsLabel):
		paged("releases", []any{map[string]any{"id": discogsMaster, "type": "master", "main_release": discogsRelease, "title": musicAlbum,
			"artist": musicArtist, "year": 2019, "role": "Main", "format": "CD, Album", "label": "Mock Records", "thumb": albumImage("150")}})
	case fmt.Sprintf("/labels/%d", discogsLabel):
		writeJSON(w, http.StatusOK, map[string]any{"id": discogsLabel, "name": "Mock Records", "profile": "A label for test suites.", "contact_info": ""})
	default:
		notFound(w, map[string]string{"message": "Release not found."})
	}
}

// ---- Deezer (no key; errors come with HTTP 200)

const deezerAlbumID = 770001

func deezerTracks() []map[string]any {
	list := make([]map[string]any, 0, len(musicTracks))
	for i, t := range musicTracks {
		list = append(list, map[string]any{"id": 77000100 + i + 1, "title": t.title, "title_short": t.title, "isrc": isrc(i),
			"duration": t.secs, "track_position": i + 1, "disk_number": 1, "artist": map[string]any{"id": 770003, "name": musicArtist}})
	}

	return list
}

func deezer(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	album := map[string]any{"id": deezerAlbumID, "title": musicAlbum, "upc": musicBarcode, "cover_xl": albumImage("1000"), "cover_big": albumImage("500"),
		"nb_tracks": len(musicTracks), "release_date": musicDate, "record_type": "album", "genre_id": 152,
		"artist": map[string]any{"id": 770003, "name": musicArtist}, "link": "https://www.deezer.com/album/770001", "type": "album"}

	switch r.URL.Path {
	case "/search/album", "/search":
		var hits []any
		if matches(musicArtist+" "+musicAlbum, luceneText(q.Get("q"))) {
			hits = append(hits, album)
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": nonNil(hits), "total": len(hits)})
	case fmt.Sprintf("/album/%d", deezerAlbumID):
		album["label"] = "Mock Records"
		album["duration"] = musicTotalSecs()
		album["genres"] = map[string]any{"data": []map[string]any{{"id": 152, "name": "Rock"}}}
		album["tracks"] = map[string]any{"data": deezerTracks()}
		writeJSON(w, http.StatusOK, album)
	case fmt.Sprintf("/album/%d/tracks", deezerAlbumID):
		writeJSON(w, http.StatusOK, map[string]any{"data": deezerTracks(), "total": len(musicTracks)})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"error": map[string]any{"type": "DataException", "message": "no data", "code": 800}})
	}
}

// ---- TheAudioDB (/api/v1/json/{key}/...; all values strings, null for none)

func theAudioDB(_ *mock, w http.ResponseWriter, r *request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[3] == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	q := r.URL.Query()

	switch parts[4] {
	case "searchalbum.php":
		if !matches(musicArtist, q.Get("s")) || q.Get("a") != "" && !matches(musicAlbum, q.Get("a")) {
			writeJSON(w, http.StatusOK, map[string]any{"album": nil})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"album": []map[string]string{{
			"idAlbum": "770001", "idArtist": "770003", "strAlbum": musicAlbum, "strArtist": musicArtist, "intYearReleased": "2019",
			"strAlbumThumb": albumImage("700"), "strMusicBrainzID": mbReleaseGroupID, "strMusicBrainzArtistID": mbArtistID,
			"intScore": "8", "strReleaseFormat": "Album", "strLabel": "Mock Records", "strGenre": "Rock",
		}}})
	case "track.php":
		if q.Get("m") != "770001" {
			writeJSON(w, http.StatusOK, map[string]any{"track": nil})
			return
		}
		tracks := make([]map[string]string, 0, len(musicTracks))
		for i, t := range musicTracks {
			tracks = append(tracks, map[string]string{"idTrack": strconv.Itoa(77000100 + i + 1), "idAlbum": "770001", "idArtist": "770003",
				"strTrack": t.title, "strAlbum": musicAlbum, "strArtist": musicArtist, "intTrackNumber": strconv.Itoa(i + 1), "intCD": "1",
				"intDuration": strconv.Itoa(t.secs * 1000), "strMusicBrainzID": t.recordingID(i)})
		}
		writeJSON(w, http.StatusOK, map[string]any{"track": tracks})
	case "search.php":
		if !matches(musicArtist, q.Get("s")) {
			writeJSON(w, http.StatusOK, map[string]any{"artists": nil})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"artists": []map[string]string{{"idArtist": "770003", "strArtist": musicArtist,
			"strMusicBrainzID": mbArtistID, "strBiographyEN": "A band that only plays in tests.", "strArtistThumb": albumImage("artist")}}})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"album": nil})
	}
}

// ---- iTunes Search API (/search, /lookup)

const iTunesCollection = 770001

func iTunesCollectionJSON() map[string]any {
	return map[string]any{"wrapperType": "collection", "collectionType": "Album", "collectionId": iTunesCollection, "artistId": 770003,
		"artistName": musicArtist, "collectionName": musicAlbum, "artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/mock/770001/100x100bb.jpg",
		"releaseDate": musicDate + "T07:00:00Z", "trackCount": len(musicTracks), "primaryGenreName": "Rock", "country": "USA"}
}

func iTunes(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	var results []any

	switch r.URL.Path {
	case "/search":
		if matches(musicArtist+" "+musicAlbum, strings.ReplaceAll(q.Get("term"), "+", " ")) {
			results = append(results, iTunesCollectionJSON())
		}
	case "/lookup":
		if q.Get("id") == strconv.Itoa(iTunesCollection) {
			results = append(results, iTunesCollectionJSON())
			if q.Get("entity") == "song" {
				for i, t := range musicTracks {
					results = append(results, map[string]any{"wrapperType": "track", "kind": "song", "trackId": 77000100 + i + 1,
						"collectionId": iTunesCollection, "artistName": musicArtist, "collectionName": musicAlbum, "trackName": t.title,
						"trackNumber": i + 1, "discNumber": 1, "trackCount": len(musicTracks), "trackTimeMillis": t.secs * 1000,
						"releaseDate": musicDate + "T07:00:00Z", "isrc": isrc(i)})
				}
			}
		}
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resultCount": len(results), "results": nonNil(results)})
}
