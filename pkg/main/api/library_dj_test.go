package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/musicdj"
)

// useAnalysedSongs adds songs with an analysis: 40 rock songs of the 80s
// (files 100-139), 40 jazz songs of the 60s (200-239) and a Christmas song
// (300).
func useAnalysedSongs(t *testing.T) {
	t.Helper()

	database.ExecN("insert into dbalbums (id, title, year) values (10, 'Eighties', 1985), (20, 'Sixties', 1965), (30, 'Holidays', 1985)")
	database.ExecN("insert into albums (id, dbalbum_id, listname) values (10, 10, 'M List'), (20, 20, 'M List'), (30, 30, 'M List')")

	add := func(id, album uint, genres musicdj.Genre, bpm, energy float64) {
		database.ExecN(
			"insert into album_files (id, album_id, dbalbum_id, location, runtime_ms, file_size) values (?, ?, ?, ?, 200000, 9)",
			&id, &album, &album, new("/m/"+strconv.Itoa(int(id))+".mp3"),
		)

		if err := database.SaveTrackAnalysis(&database.TrackAnalysis{
			FileID: id, FileSize: 9, Title: "Song " + strconv.Itoa(int(id)), Artist: "Artist " + strconv.Itoa(int(id)),
			Genres: int64(genres), BPM: bpm, Energy: energy, MusicKey: 3, Profile: make([]byte, musicdj.ProfileSize),
		}); err != nil {
			t.Fatal(err)
		}
	}

	for i := range uint(40) {
		add(100+i, 10, musicdj.Rock, 110+float64(i), 70)
		add(200+i, 20, musicdj.Jazz, 80+float64(i), 30)
	}

	add(300, 30, musicdj.Rock|musicdj.Christmas, 120, 70)
}

// useDJLists stores DJ playlists as the Library page does.
func useDJLists(t *testing.T, user string, lists []djList) {
	t.Helper()

	b, _ := json.Marshal(lists)
	settings, _ := json.Marshal(map[string]string{djSetting: string(b)})

	if err := database.SaveUserSettings(new(user), new(string(settings))); err != nil {
		t.Fatal(err)
	}
}

func TestDJRules(t *testing.T) {
	clientTestData(t)
	useAnalysedSongs(t)

	for name, tt := range map[string]struct {
		list djList
		from uint // the hundreds of all file IDs, 0 for mixed
		n    int
	}{
		"all but Christmas": {djList{}, 0, 80},
		"genre":             {djList{Genres: []string{"rock"}}, 1, 40},
		"years":             {djList{YearFrom: 1960, YearTo: 1969}, 2, 40},
		"tempo":             {djList{BPMFrom: 140}, 1, 10},
		"calm":              {djList{MoodFrom: 1, MoodTo: 2}, 2, 40},
		"count":             {djList{Genres: []string{"jazz"}, Count: 7}, 2, 7},
		"Christmas genre":   {djList{Genres: []string{"christmas"}}, 3, 1},
		"keywords":          {djList{Keywords: `"song 11" -"song 115"`}, 1, 9},
		"album keyword":     {djList{Keywords: "sixties | nothing"}, 2, 40},
		"nothing":           {djList{Keywords: "nothing"}, 0, 0},
	} {
		tt.list.Name = name
		tt.list.normalize()

		ids := djMix(adminAccess, &tt.list, musicdj.StyleFlow)
		if len(ids) != tt.n {
			t.Errorf("%s: %d songs, want %d", name, len(ids), tt.n)
		}

		if tt.from > 0 && slices.ContainsFunc(ids, func(id uint) bool { return id/100 != tt.from }) {
			t.Errorf("%s: %v", name, ids)
		}
	}

	// The same mix all day, another one after "New mix"; shared or not.
	l := djList{Name: "Mine"}
	l.normalize()

	first := djMix(adminAccess, &l, musicdj.StyleFlow)

	l.Shared, l.Owner = true, "admin"
	if !slices.Equal(first, djMix(adminAccess, &l, musicdj.StyleFlow)) {
		t.Error("the mix changed")
	}

	if l.Round++; slices.Equal(first, djMix(adminAccess, &l, musicdj.StyleFlow)) {
		t.Error("a new mix is the old one")
	}

	// Every other song from a related genre: jazz is near blues, trance isn't.
	l = djList{Name: "Contrast", Genres: []string{"blues"}}
	l.normalize()

	guests := l.guests(musicdj.StyleContrast)
	if !slices.Contains(guests.Genres, "jazz") || slices.Contains(guests.Genres, "trance") {
		t.Errorf("guests of blues: %v", guests.Genres)
	}

	// An account without the music group gets nothing.
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"movie_EN"}}
	if ids := djMix(bob, &l, musicdj.StyleFlow); len(ids) != 0 || len(djPlaylists(bob, "en")) != 0 {
		t.Errorf("without the group: %v", ids)
	}
}

// TestDJApps: the apps list each style of a DJ playlist as a playlist, with
// the same songs as in its entries, and find similar songs.
func TestDJApps(t *testing.T) {
	f := clientTestData(t)
	useAnalysedSongs(t)
	useDJLists(t, "admin", []djList{
		{Name: "Rock", Genres: []string{"rock"}, Count: 10, Styles: []string{"flow", "beat"}},
		{Name: "Jazz", Genres: []string{"jazz"}, Count: 10},
	})
	useDJLists(t, "anna", []djList{{Name: "Hers", Shared: true, Count: 5}, {Name: "Private"}})

	h := jfLogin(t, f, DefaultUsername, "adminpass")

	var lists jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Items?IncludeItemTypes=Playlist", &lists)

	names := make([]string, 0, len(lists.Items))
	for i := range lists.Items {
		names = append(names, lists.Items[i].Name)
	}

	if want := []string{"Rock – Smooth flow", "Rock – Same beat", "Jazz", "Hers (anna)"}; !slices.Equal(names, want) {
		t.Fatalf("Jellyfin playlists: %q", names)
	}

	var songs jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Playlists/"+lists.Items[0].ID+"/Items?Limit=4", &songs)

	if lists.Items[0].ChildCount != 10 || lists.Items[0].MediaType != "Audio" ||
		len(songs.Items) != 4 || songs.Items[0].Type != "Audio" {
		t.Fatalf("Jellyfin songs: %+v of %+v", songs, lists.Items[0])
	}

	var mix jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Items/"+jfID(jfTrack, 110)+"/InstantMix?Limit=10", &mix)

	if len(mix.Items) != 10 || mix.Items[0].ID != jfID(jfTrack, 110) {
		t.Fatalf("instant mix: %d %+v", len(mix.Items), mix.Items)
	}

	sub := func(call string) string {
		return f.do(t, http.MethodGet, "/subsonic/rest/"+call+"&u=admin&p=adminpass", nil, nil).Body.String()
	}

	body := sub("getPlaylists.view?c=x")
	if strings.Count(body, "<playlist ") != 4 ||
		!strings.Contains(body, `name="Hers (anna)" owner="anna" public="true" songCount="5" duration="1000"`) {
		t.Fatalf("Subsonic playlists: %s", body)
	}

	list := djPlaylists(adminAccess, "en")[2]
	body = sub("getPlaylist.view?id=dj" + strconv.FormatUint(list.ID, 10))

	at := -1

	for _, id := range djMix(adminAccess, list.List, list.Style) {
		next := strings.Index(body, `<entry id="tr`+strconv.Itoa(int(id))+`"`)
		if next <= at {
			t.Fatalf("song %d is missing or out of order: %s", id, body)
		}

		at = next
	}

	for _, id := range []string{"tr210", "al20"} {
		if body = sub("getSimilarSongs2.view?count=5&id=" + id); strings.Count(body, "<song ") != 5 ||
			!strings.Contains(body, `id="tr2`) {
			t.Errorf("songs like %s: %s", id, body)
		}
	}

	if body = sub("getPlaylist.view?id=dj1"); !strings.Contains(body, `code="70"`) {
		t.Errorf("no such list: %s", body)
	}

	items, total := dlnaBrowse(t, f, "dj/"+strconv.FormatUint(list.ID, 10), "BrowseDirectChildren")
	if total != "10" || !strings.Contains(items, "audioItem") {
		t.Errorf("DLNA (%s): %s", total, items)
	}
}

func TestDJPage(t *testing.T) {
	clientTestData(t)
	useAnalysedSongs(t)
	useDJLists(t, "anna", []djList{{Name: "Hers", Shared: true}})

	var info struct {
		Genres []struct {
			ID    string `json:"id"`
			Songs int    `json:"songs"`
		} `json:"genres"`
		Styles   []any    `json:"styles"`
		Shared   []djList `json:"shared"`
		Analysed int      `json:"analysed"`
		Songs    int      `json:"songs"`
	}

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
	if err := json.Unmarshal(queryAs(admin, HandleDJInfo, "").Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}

	if len(info.Genres) != 3 || info.Genres[0].Songs != 41 || len(info.Styles) != len(musicdj.Styles) ||
		len(info.Shared) != 1 || info.Shared[0].Owner != "anna" || info.Analysed != 81 || info.Songs != 82 {
		t.Errorf("info: %+v", info)
	}

	var mix struct {
		List []djItem `json:"list"`
	}

	w := callAs(admin, HandleDJMix, url.Values{"list": {`{"name":"x","genres":["jazz"],"count":3}`}, "style": {"nosuch"}})
	if err := json.Unmarshal(w.Body.Bytes(), &mix); err != nil || len(mix.List) != 3 {
		t.Fatalf("mix: %v %s", err, w.Body)
	}

	if it := mix.List[0]; it.Entry != 20 || it.Year != 1965 || it.Key != "E♭" ||
		!strings.HasPrefix(it.Label, "Artist 2") || !strings.Contains(it.Mood, "Calm") {
		t.Errorf("song: %+v", it)
	}

	if w := callAs(admin, HandleDJMix, url.Values{"list": {"no json"}}); w.Code != http.StatusBadRequest {
		t.Errorf("bad rules: %d", w.Code)
	}

	w = queryAs(admin, HandleDJSimilar, "id=110")
	if err := json.Unmarshal(w.Body.Bytes(), &mix); err != nil || len(mix.List) != 39 {
		t.Fatalf("similar: %v %d %s", err, len(mix.List), w.Body)
	}
}
