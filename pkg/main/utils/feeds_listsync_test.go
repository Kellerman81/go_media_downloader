package utils

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/trakt"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// TestTMDBListExport: export adds the media list's movies the TMDB list
// lacks, as the authorized account; without the authorization it fails;
// in export mode nothing is imported.
func TestTMDBListExport(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	t.Chdir(t.TempDir())

	if err := os.Mkdir("config", 0o700); err != nil {
		t.Fatal(err)
	}

	var added []tmdb.V4ListItem

	auth := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")

		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/4/list/77"):
			io.WriteString(w, `{"total_pages":1,"results":[{"id":550,"media_type":"movie"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/4/list/77/items":
			var body struct {
				Items []tmdb.V4ListItem `json:"items"`
			}

			_ = json.NewDecoder(r.Body).Decode(&body)
			added = append(added, body.Items...)
			io.WriteString(w, `{"success":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	old := providers.GetTMDB()
	providers.SetTMDB(
		tmdb.NewProviderWithConfig(base.ClientConfig{BaseURL: srv.URL + "/3"}, "readtoken"),
	)

	t.Cleanup(func() { providers.SetTMDB(old) })

	items := []string{
		"insert into dbmovies (id, title, moviedb_id) values (1, 'Fight Club', 550), (2, 'Alien', 348), (3, 'No ID', 0)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'Mine'), (2, 2, 'Mine'), (3, 3, 'Mine')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	cfglist := &config.MediaListsConfig{Name: "Mine", CfgList: &config.ListsConfig{
		ListBaseSettings: config.ListBaseSettings{
			Name:     "tmdb",
			ListType: "tmdblist",
			ListSync: "export",
		},
		ListTmdbSettings: config.ListTmdbSettings{TmdbList: []int{77}},
	}}

	d := &feedResults{}
	if err := d.listSync(
		cfglist,
		"TMDB",
		func() error { return d.gettmdblist(cfglist) },
		func(ctx context.Context) (int, error) { return exportTMDBList(ctx, cfglist, false) },
	); err == nil ||
		!strings.Contains(err.Error(), "authorized") {
		t.Fatalf("without the authorization: %v", err)
	}

	if err := providers.SaveTMDBUserToken(
		&providers.TMDBUserToken{AccessToken: "usertoken", AccountID: "a1"},
	); err != nil {
		t.Fatal(err)
	}

	if err := d.listSync(
		cfglist,
		"TMDB",
		func() error { return d.gettmdblist(cfglist) },
		func(ctx context.Context) (int, error) { return exportTMDBList(ctx, cfglist, false) },
	); err != nil {
		t.Fatal(err)
	}

	if len(added) != 1 || added[0] != (tmdb.V4ListItem{MediaType: "movie", MediaID: 348}) ||
		auth != "Bearer usertoken" {
		t.Errorf("added %v with %q", added, auth)
	}

	if len(d.Movies) != 0 {
		t.Errorf("export imported %v", d.Movies)
	}
}

// TestServiceListExports: export adds the media list's titles the Trakt
// list lacks (as the authorized account), and those the Plex server and the
// Jellyfin server have to the Plex watchlist and the Jellyfin favorites.
func TestServiceListExports(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	t.Chdir(t.TempDir())

	items := []string{
		"insert into dbmovies (id, title, imdb_id) values (1, 'One', 'tt1'), (2, 'Two', 'tt2'), (3, 'Three', 'tt3')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'Mine'), (2, 2, 'Mine'), (3, 3, 'Mine')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	var (
		traktAdded string
		plexAdded  []string
		jfAdded    []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		// Trakt: tt1 is on the list.
		case r.Method == http.MethodGet && p == "/trakt/users/me/lists/mine/items/movie":
			io.WriteString(w, `[{"type":"movie","movie":{"ids":{"imdb":"tt1"}}}]`)
		case r.Method == http.MethodPost && p == "/trakt/users/me/lists/mine/items":
			b, _ := io.ReadAll(r.Body)
			traktAdded = string(b)
			io.WriteString(w, `{"added":{"movies":2}}`)
		// Plex: the server has tt1 and tt2, tt1 is on the watchlist.
		case p == "/plex/playlists/all":
			io.WriteString(
				w,
				`{"MediaContainer":{"Metadata":[{"guid":"plex://movie/p1","Guid":[{"id":"imdb://tt1"}]}]}}`,
			)
		case p == "/plex/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie"}]}}`)
		case p == "/plex/library/sections/1/all":
			io.WriteString(
				w,
				`{"MediaContainer":{"Metadata":[{"guid":"plex://movie/p1","Guid":[{"id":"imdb://tt1"}]},`+
					`{"guid":"plex://movie/p2","Guid":[{"id":"imdb://tt2"}]}]}}`,
			)
		case r.Method == http.MethodPut && p == "/discover/actions/addToWatchlist":
			plexAdded = append(plexAdded, r.URL.Query().Get("ratingKey"))
		// Jellyfin: the server has tt2 and tt3, tt3 is a favorite.
		case p == "/jf/Users":
			io.WriteString(w, `[{"Name":"bob","Id":"u1"}]`)
		case p == "/jf/Users/u1/Items":
			io.WriteString(w, `{"Items":[{"Id":"j3","Type":"Movie","ProviderIds":{"Imdb":"tt3"}}]}`)
		case p == "/jf/Items":
			if r.URL.Query().Get("IncludeItemTypes") == "Movie" {
				io.WriteString(
					w,
					`{"Items":[{"Id":"j2","Type":"Movie","ProviderIds":{"Imdb":"tt2"}},{"Id":"j3","Type":"Movie","ProviderIds":{"Imdb":"tt3"}}]}`,
				)
			} else {
				io.WriteString(w, `{"Items":[]}`)
			}
		case r.Method == http.MethodPost && strings.HasPrefix(p, "/jf/Users/u1/FavoriteItems/"):
			jfAdded = append(jfAdded, strings.TrimPrefix(p, "/jf/Users/u1/FavoriteItems/"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldTrakt := providers.GetTrakt()
	tp := trakt.NewProviderWithConfig(
		base.ClientConfig{BaseURL: srv.URL + "/trakt"},
		"cid",
		"secret",
		"",
	)
	_ = tp.SetToken(&apiexternal_v2.OAuthToken{AccessToken: "user"})
	providers.SetTrakt(tp)

	oldPlex, oldJF := providers.GetPlex(), providers.GetJellyfin()
	providers.SetMediaServers(
		plex.NewProviderWithConfig(base.ClientConfig{}),
		jellyfin.NewProviderWithConfig(base.ClientConfig{}),
	)

	oldDiscover := plex.DiscoverURL
	plex.DiscoverURL = srv.URL + "/discover"

	t.Cleanup(func() {
		providers.SetTrakt(oldTrakt)
		providers.SetMediaServers(oldPlex, oldJF)
		plex.DiscoverURL = oldDiscover
	})

	list := func(typ string, s config.ListsConfig) *config.MediaListsConfig {
		s.Name, s.ListType, s.ListSync = typ, typ, "export"
		return &config.MediaListsConfig{Name: "Mine", CfgList: &s}
	}

	ctx := context.Background()

	if n, err := exportTraktList(ctx, list("traktpublicmovielist", config.ListsConfig{
		ListTraktSettings: config.ListTraktSettings{TraktUsername: "me", TraktListName: "mine"},
	}), false); err != nil || n != 2 || !strings.Contains(traktAdded, `"tt2"`) || strings.Contains(traktAdded, `"tt1"`) {
		t.Errorf("trakt: %d %v %s", n, err, traktAdded)
	}

	if n, err := exportPlexWatchlist(ctx, list("plexwatchlist", config.ListsConfig{
		ListServerSettings: config.ListServerSettings{
			PlexServerURL: srv.URL + "/plex",
			PlexToken:     "tok",
			PlexUsername:  "me",
		},
	})); err != nil || n != 1 || len(plexAdded) != 1 || plexAdded[0] != "p2" {
		t.Errorf("plex: %d %v %v", n, err, plexAdded)
	}

	if n, err := exportJellyfinFavorites(ctx, list("jellyfinwatchlist", config.ListsConfig{
		ListServerSettings: config.ListServerSettings{
			JellyfinServerURL: srv.URL + "/jf",
			JellyfinToken:     "key",
			JellyfinUsername:  "bob",
		},
	})); err != nil || n != 1 || len(jfAdded) != 1 || jfAdded[0] != "j2" {
		t.Errorf("jellyfin: %d %v %v", n, err, jfAdded)
	}
}
