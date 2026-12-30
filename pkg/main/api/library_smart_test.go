package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// useSavedViews stores saved views as the Library page does.
func useSavedViews(t *testing.T, user string, views []savedView) {
	t.Helper()

	b, _ := json.Marshal(views)
	settings, _ := json.Marshal(map[string]string{"lib-saved-views": string(b)})

	if err := database.SaveUserSettings(new(user), new(string(settings))); err != nil {
		t.Fatal(err)
	}
}

// TestSmartPlaylists: saved views are playlists of what they find, in the
// Jellyfin API, Subsonic and DLNA.
func TestSmartPlaylists(t *testing.T) {
	f := clientTestData(t)

	useSavedViews(t, "admin", []savedView{
		{Name: "Space films", Params: "group=movie_EN&filter=all&q=alien"},
		{Name: "My music", Params: "group=music_M&filter=all"},
	})

	h := jfLogin(t, f, DefaultUsername, "adminpass")

	var lists jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Items?ParentId="+jfPlaylistsViewID, &lists)

	if len(lists.Items) != 2 || lists.Items[1].Name != "My music" {
		t.Fatalf("playlists: %+v", lists)
	}

	var films jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Playlists/"+lists.Items[0].ID+"/Items", &films)

	if len(films.Items) != 1 || films.Items[0].Name != "Alien" {
		t.Fatalf("smart playlist: %+v", films)
	}

	w := f.do(t, http.MethodGet, "/subsonic/rest/getPlaylists.view?u=admin&p=adminpass", nil, nil)
	if body := w.Body.String(); !strings.Contains(body, `name="My music"`) ||
		strings.Contains(body, "Space films") {
		t.Fatalf("subsonic playlists: %s", body)
	}

	id := "sv" + strconv.FormatUint(smartID(&savedView{Name: "My music", Params: "group=music_M"}), 10)
	if body := f.do(
		t,
		http.MethodGet,
		"/subsonic/rest/getPlaylist.view?u=admin&p=adminpass&id="+id,
		nil,
		nil,
	).Body.String(); !strings.Contains(
		body,
		`<entry id="tr31"`,
	) {
		t.Fatalf("subsonic smart playlist: %s", body)
	}

	sv := "sv/" + strconv.FormatUint(smartID(&savedView{Name: "Space films", Params: "group=movie_EN"}), 10)
	if items, total := dlnaBrowse(
		t,
		f,
		sv,
		"BrowseDirectChildren",
	); total != "1" ||
		!strings.Contains(items, ">Alien<") {
		t.Fatalf("dlna (%s): %s", total, items)
	}

	// A view of a group the account can't see finds nothing.
	useSavedViews(t, "anna", []savedView{{Name: "Not mine", Params: "group=serie_X&filter=all"}})

	if code, ids := smartEntries(
		&userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"movie_EN"}},
		"en",
		&savedView{
			Name:   "Not mine",
			Params: "group=serie_X&filter=all",
		},
	); code != 0 ||
		len(ids) != 0 {
		t.Fatalf("foreign group: %d %v", code, ids)
	}
}

// TestSmartPlaylistsMusic: a saved view of music is a playlist of songs in
// the Jellyfin and Subsonic APIs, the artist view too, also when a view of
// another group has the same name or another account shares it.
func TestSmartPlaylistsMusic(t *testing.T) {
	f := clientTestData(t)

	artist := database.Getdatarow[string](false, "select name from dbartists limit 1")
	if artist == "" {
		t.Fatal("no artist in the test data")
	}

	useSavedViews(t, "admin", []savedView{
		{Name: "Best", Params: "group=movie_EN&filter=all"},
		{Name: "Best", Params: "group=music_M&filter=all"},
		{Name: "Singer", Params: "group=music_M&view=artists&q=" + url.QueryEscape(artist)},
		{Name: "Nobody", Params: "group=music_M&view=artists&q=nosuchartist"},
	})
	useSavedViews(t, "anna", []savedView{
		{Name: "Annas", Params: "group=music_M&filter=all", Shared: true},
		{Name: "Private", Params: "group=music_M&filter=all"},
	})

	h := jfLogin(t, f, DefaultUsername, "adminpass")

	// Asked for in the music library, as music apps do.
	var lists jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Items?IncludeItemTypes=Playlist&Recursive=true&ParentId="+
		jfGroupID("music_M"), &lists)

	if len(lists.Items) != 5 {
		t.Fatalf("playlists: %+v", lists)
	}

	want := []struct {
		name, media, first string
		songs              int
	}{
		{"Best", "Unknown", "Movie", 0},
		{"Best", "Audio", "Audio", 1},
		{"Singer", "Audio", "Audio", 1},
		{"Nobody", "Audio", "", 0},
		{"Annas (anna)", "Audio", "Audio", 1},
	}
	for i := range want {
		it := lists.Items[i]
		if it.Name != want[i].name || it.MediaType != want[i].media || it.ChildCount != want[i].songs {
			t.Errorf("playlist %d: %+v", i, it)
		}

		var entries jfTestResult
		jfGetJSON(t, f, h, "/jellyfin/Playlists/"+it.ID+"/Items", &entries)

		first := ""
		if len(entries.Items) > 0 {
			first = entries.Items[0].Type
		}

		if first != want[i].first {
			t.Errorf("entries of %s (%d): %+v", it.Name, i, entries)
		}
	}

	var page jfTestResult
	jfGetJSON(t, f, h, "/jellyfin/Items?IncludeItemTypes=Playlist&StartIndex=5&Limit=5", &page)

	if len(page.Items) != 0 {
		t.Errorf("page behind the end: %+v", page)
	}

	body := f.do(t, http.MethodGet, "/subsonic/rest/getPlaylists.view?u=admin&p=adminpass", nil, nil).
		Body.String()
	if strings.Count(body, "<playlist ") != 4 || strings.Contains(body, "Private") ||
		strings.Contains(body, `created=""`) ||
		!strings.Contains(body, `name="Annas (anna)" owner="anna" public="true" songCount="1"`) {
		t.Fatalf("subsonic playlists: %s", body)
	}

	id := "sv" + strconv.FormatUint(smartID(&savedView{Name: "Singer", Params: "group=music_M"}), 10)
	if body := f.do(t, http.MethodGet, "/subsonic/rest/getPlaylist.view?u=admin&p=adminpass&id="+id, nil, nil).
		Body.String(); !strings.Contains(body, `<entry id="tr31"`) {
		t.Fatalf("subsonic artist view: %s", body)
	}
}

// TestSharedViews: an account sees the views others share of its media
// groups, named with their owner, besides its own.
func TestSharedViews(t *testing.T) {
	clientTestData(t)

	useSavedViews(t, "admin", []savedView{
		{Name: "Space films", Params: "group=movie_EN&filter=all&q=alien", Shared: true},
		{Name: "Private", Params: "group=movie_EN&filter=all"},
		{Name: "My music", Params: "group=music_M&filter=all", Shared: true},
	})

	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"movie_EN"}}

	views := savedViews(bob)
	if len(views) != 1 || views[0].Name != "Space films (admin)" || views[0].Owner != "admin" {
		t.Fatalf("shared views: %+v", views)
	}

	if v, ok := smartView(bob, smartID(&views[0])); !ok || v.Params != views[0].Params {
		t.Fatalf("smart view by id: %+v %v", v, ok)
	}

	var page []map[string]string
	if err := json.Unmarshal([]byte(sharedViewsJSON(views)), &page); err != nil || len(page) != 1 ||
		page[0]["name"] != "Space films" || page[0]["owner"] != "admin" || page[0]["params"] != views[0].Params {
		t.Fatalf("page JSON: %v %+v", err, page)
	}

	if own := savedViews(adminAccess); len(own) != 3 {
		t.Fatalf("own views: %+v", own)
	}
}
