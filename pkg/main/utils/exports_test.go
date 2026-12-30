package utils

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/pelletier/go-toml/v2"
)

// useExportConfig loads a config with a movie group EN (lists Mine, Other)
// and the exports, in a test database with three movies: tt1 and tt2 in
// Mine (tt1 downloaded), tt3 in Other.
func useExportConfig(
	t *testing.T,
	general config.GeneralConfig,
	lists []config.ListsConfig,
	exports []config.ExportConfig,
) {
	t.Helper()

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	general.WorkerFiles, general.WorkerParse, general.WorkerSearch = 1, 1, 1

	cfg := config.MainConfig{
		General:   general,
		Paths:     []config.PathsConfig{{Name: "p", Path: t.TempDir()}},
		Quality:   []config.QualityConfig{{Name: "Q"}},
		Scheduler: []config.SchedulerConfig{{Name: "Default"}},
		Lists: append(
			[]config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{Name: "plain"}}},
			lists...),
		Media: config.MediaConfig{Movies: []config.MediaTypeConfig{{
			Name: "EN", TemplateQuality: "Q", TemplateScheduler: "Default",
			Data: []config.MediaDataConfig{{TemplatePath: "p"}},
			Lists: []config.MediaListsConfig{
				{Name: "Mine", TemplateList: "plain", TemplateQuality: "Q", Enabled: true},
				{Name: "Other", TemplateList: "plain", TemplateQuality: "Q", Enabled: true},
			},
		}}},
		Export: exports,
	}

	b, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	oldCfg, oldState := config.Configfile, exportsStateFile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	exportsStateFile = filepath.Join(t.TempDir(), "exports_state.json")

	t.Cleanup(func() { config.Configfile, exportsStateFile = oldCfg, oldState })

	if err := os.WriteFile(config.Configfile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}

	items := []string{
		"insert into dbmovies (id, title, year, imdb_id, moviedb_id) values (1, 'One', 2001, 'tt1', 101), (2, 'Two', 2002, 'tt2', 102), (3, 'Three', 2003, 'tt3', 103)",
		"insert into movies (id, dbmovie_id, listname, missing) values (1, 1, 'Mine', 0), (2, 2, 'Mine', 1), (3, 3, 'Other', 1)",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (1, 1, 1, '/m/1.mkv')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}
}

// TestExportFiles: sources with filters into the file targets; the state
// and the interval decide what runs again.
func TestExportFiles(t *testing.T) {
	dir := t.TempDir()

	useExportConfig(t, config.GeneralConfig{}, nil, []config.ExportConfig{
		{
			Name:       "all",
			Enabled:    true,
			MediaType:  "movie",
			Source:     "database",
			Target:     "csv",
			TargetFile: filepath.Join(dir, "all.csv"),
			Interval:   "1d",
		},
		{
			Name:         "have",
			Enabled:      true,
			MediaType:    "movie",
			Source:       "media_lists",
			SourceLists:  []string{"Mine"},
			SourceFilter: "downloaded",
			Target:       "json",
			TargetFile:   filepath.Join(dir, "have.json"),
		},
		{
			Name:         "lb",
			Enabled:      true,
			MediaType:    "movie",
			Source:       "media_lists",
			SourceLists:  []string{"Mine"},
			SourceFilter: "missing",
			Target:       "letterboxd",
			TargetFile:   filepath.Join(dir, "lb.csv"),
		},
	})

	if issues := config.Issues(); len(issues) != 0 {
		t.Fatalf("config issues: %v", issues)
	}

	ctx := context.Background()

	names := []string{"all", "have", "lb"}
	for nameIndex := range names {
		name := names[nameIndex]
		if r, err := RunExport(ctx, FindExport(name)); err != nil || r.Error != "" {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
	}

	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	if got := read(
		"all.csv",
	); got != "imdb_id,tvdb_id,title,year\ntt1,,One,2001\ntt3,,Three,2003\ntt2,,Two,2002\n" {
		t.Errorf("csv:\n%s", got)
	}

	var have []map[string]any
	if err := json.Unmarshal(
		[]byte(read("have.json")),
		&have,
	); err != nil || len(have) != 1 ||
		have[0]["imdb_id"] != "tt1" {
		t.Errorf("json: %s", read("have.json"))
	}

	if got := read("lb.csv"); got != "imdbID,Title,Year\ntt2,Two,2002\n" {
		t.Errorf("letterboxd:\n%s", got)
	}

	if s := ExportStates()["all"]; s.Source != 3 || s.Time.IsZero() {
		t.Errorf("state: %+v", s)
	}

	// Only "all" has an interval, and it just ran.
	_ = os.Remove(filepath.Join(dir, "all.csv"))
	_ = RunDueExports(ctx)

	if _, err := os.Stat(filepath.Join(dir, "all.csv")); err == nil {
		t.Error("ran again within its interval")
	}

	if ExportInterval("1d") != 24*time.Hour || ExportInterval("12h") != 12*time.Hour ||
		ExportInterval("x") != 0 ||
		ExportInterval("10s") != 0 {
		t.Error("intervals")
	}
}

// TestExportServers: playlists on Plex and Jellyfin and a TMDB list, added
// to and (sync) cleaned of what the source doesn't have.
func TestExportServers(t *testing.T) {
	var (
		mu  sync.Mutex
		log []string
	)

	note := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		// Emby answers like Jellyfin, under /emby.
		server, p := "jf", r.URL.Path
		if strings.HasPrefix(p, "/emby/") {
			server, p = "emby", "/jf"+strings.TrimPrefix(p, "/emby")
		}

		switch {
		// Plex: the server has tt1 (r1), tt2 (r2), tt3 (r3); the playlist Fav holds r3.
		case p == "/plex/identity":
			io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"m1"}}`)
		case p == "/plex/library/sections":
			io.WriteString(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie"}]}}`)
		case p == "/plex/library/sections/1/all":
			io.WriteString(
				w,
				`{"MediaContainer":{"Metadata":[{"ratingKey":"r1","Guid":[{"id":"imdb://tt1"}]},`+
					`{"ratingKey":"r2","Guid":[{"id":"imdb://tt2"}]},{"ratingKey":"r3","Guid":[{"id":"imdb://tt3"}]}]}}`,
			)
		case p == "/plex/playlists" && r.Method == http.MethodGet:
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"pl1","title":"Fav"}]}}`)
		case p == "/plex/playlists/pl1/items" && r.Method == http.MethodGet:
			io.WriteString(
				w,
				`{"MediaContainer":{"Metadata":[{"ratingKey":"r3","playlistItemID":33}]}}`,
			)
		case p == "/plex/playlists/pl1/items" && r.Method == http.MethodPut:
			note("plex add " + q.Get("uri"))
		case strings.HasPrefix(p, "/plex/playlists/pl1/items/") && r.Method == http.MethodDelete:
			note("plex remove " + strings.TrimPrefix(p, "/plex/playlists/pl1/items/"))
		// Jellyfin: tt1 (j1), tt3 (j3); no playlist yet.
		case p == "/jf/Users":
			io.WriteString(w, `[{"Name":"bob","Id":"u1"}]`)
		case p == "/jf/Items":
			io.WriteString(
				w,
				`{"Items":[{"Id":"j1","Type":"Movie","ProviderIds":{"Imdb":"tt1"}},{"Id":"j3","Type":"Movie","ProviderIds":{"Imdb":"tt3"}}]}`,
			)
		case p == "/jf/Users/u1/Items":
			io.WriteString(w, `{"Items":[]}`)
		case p == "/jf/Playlists" && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			note(
				server + " create " + string(
					b,
				) + " query " + q.Get(
					"Name",
				) + " " + q.Get(
					"Ids",
				) + " " + q.Get(
					"UserId",
				),
			)
		// TMDB list 7 holds 101 and 109.
		case strings.HasPrefix(p, "/4/list/7") && r.Method == http.MethodGet:
			io.WriteString(
				w,
				`{"total_pages":1,"results":[{"id":101,"media_type":"movie"},{"id":109,"media_type":"movie"}]}`,
			)
		case p == "/4/list/7/items":
			b, _ := io.ReadAll(r.Body)
			note("tmdb " + r.Method + " " + string(b))
			io.WriteString(w, `{"success":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	g := config.GeneralConfig{}
	g.PlexServerURL, g.PlexToken = srv.URL+"/plex", "tok"
	g.JellyfinServerURL, g.JellyfinToken = srv.URL+"/jf", "key"
	g.EmbyServerURL, g.EmbyToken = srv.URL+"/emby", "ekey"

	useExportConfig(t, g, []config.ListsConfig{{
		ListBaseSettings: config.ListBaseSettings{Name: "tmdbmine", ListType: "tmdblist"},
		ListTmdbSettings: config.ListTmdbSettings{TmdbList: []int{7}},
	}}, []config.ExportConfig{
		{
			Name:         "plex",
			Enabled:      true,
			MediaType:    "movie",
			Source:       "media_lists",
			SourceLists:  []string{"Mine"},
			Target:       "plex_playlist",
			PlaylistName: "fav",
			Mode:         "sync",
		},
		{
			Name:         "jf",
			Enabled:      true,
			MediaType:    "movie",
			Source:       "database",
			Target:       "jellyfin_playlist",
			PlaylistName: "All",
			JellyfinUser: "bob",
		},
		{
			Name:         "emby",
			Enabled:      true,
			MediaType:    "movie",
			Source:       "database",
			Target:       "emby_playlist",
			PlaylistName: "All",
			JellyfinUser: "bob",
		},
		{
			Name:        "tmdb",
			Enabled:     true,
			MediaType:   "movie",
			Source:      "media_lists",
			SourceLists: []string{"Mine"},
			Target:      "list",
			TargetList:  "tmdbmine",
			Mode:        "sync",
		},
	})

	// The TMDB authorization is kept in ./config.
	t.Chdir(t.TempDir())

	if err := os.Mkdir("config", 0o700); err != nil {
		t.Fatal(err)
	}

	oldPlex, oldJF, oldTMDB := providers.GetPlex(), providers.GetJellyfin(), providers.GetTMDB()
	providers.SetMediaServers(
		plex.NewProviderWithConfig(base.ClientConfig{}),
		jellyfin.NewProviderWithConfig(base.ClientConfig{}),
	)
	providers.SetTMDB(
		tmdb.NewProviderWithConfig(base.ClientConfig{BaseURL: srv.URL + "/3"}, "readtoken"),
	)

	t.Cleanup(func() {
		providers.SetMediaServers(oldPlex, oldJF)
		providers.SetTMDB(oldTMDB)
	})

	if err := providers.SaveTMDBUserToken(
		&providers.TMDBUserToken{AccessToken: "usertoken", AccountID: "a1"},
	); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	names := []string{"plex", "jf", "emby", "tmdb"}
	for nameIndex := range names {
		name := names[nameIndex]
		if r, err := RunExport(ctx, FindExport(name)); err != nil {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
	}

	slices.Sort(log)

	want := []string{
		`emby create {"Ids":["j1","j3"],"MediaType":"Video","Name":"All","UserId":"u1"} query All j1,j3 u1`,
		`jf create {"Ids":["j1","j3"],"MediaType":"Video","Name":"All","UserId":"u1"} query All j1,j3 u1`,
		"plex add server://m1/com.plexapp.plugins.library/library/metadata/r1,r2",
		"plex remove 33",
		`tmdb DELETE {"items":[{"media_type":"movie","media_id":109}]}`,
		`tmdb POST {"items":[{"media_type":"movie","media_id":102}]}`,
	}
	if !slices.Equal(log, want) {
		t.Errorf(
			"calls:\n%s\nwant:\n%s",
			logger.JoinStringsSep(log, "\n"),
			logger.JoinStringsSep(want, "\n"),
		)
	}

	if s := ExportStates()["plex"]; s.Added != 2 || s.Removed != 1 || s.Source != 2 {
		t.Errorf("plex state %+v", s)
	}

	if s := ExportStates()["jf"]; s.Added != 2 || s.NotFound != 1 {
		t.Errorf("jellyfin state %+v", s)
	}
}

// TestExportPlaylistFiles: m3u and pls of the titles' files, the paths
// mapped to the playing system: Windows paths (a drive, a share) with
// backslashes and CRLF, POSIX with slashes; a playlist source gives every
// item in its order (here a track and a movie). A series without a TVDB
// ID (a scraped site) is in the playlist too.
func TestExportPlaylistFiles(t *testing.T) {
	dir := t.TempDir()

	useExportConfig(t, config.GeneralConfig{}, nil, []config.ExportConfig{
		{
			Name: "movies", Enabled: true, MediaType: "movie", Source: "database", Target: "m3u",
			TargetFile: filepath.Join(dir, "movies.m3u8"), PathMap: []string{"/m=Z:\\Movies"},
		},
		{
			Name:        "show",
			Enabled:     true,
			MediaType:   "series",
			Source:      "media_lists",
			SourceLists: []string{"Shows"},
			Target:      "pls",
			TargetFile: filepath.Join(
				dir,
				"show.pls",
			),
			PathMap:   []string{"/tv=/mnt/tv", "/tv/special=/srv/special"},
			PathStyle: "posix",
		},
		{
			Name:           "mix",
			Enabled:        true,
			MediaType:      "movie",
			Source:         "playlist",
			SourcePlaylist: "anna/Mix",
			Target:         "m3u",
			TargetFile: filepath.Join(
				dir,
				"mix.m3u",
			),
			PathMap: []string{"/music=\\\\nas\\music", "/m=\\\\nas\\movies"},
		},
	})

	if issues := config.Issues(); len(issues) != 0 {
		t.Fatalf("config issues: %v", issues)
	}

	items := []string{
		"insert into dbseries (id, seriename, thetvdb_id, firstaired) values (7, 'Show', 77, '2010-01-01')",
		"insert into series (id, dbserie_id, listname) values (7, 7, 'Shows')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title, season, episode) values (71, 7, 'S01E01', 'Pilot', '1', '1'), (72, 7, 'S01E02', 'Two', '1', '2')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id) values (171, 7, 7, 71), (172, 7, 7, 72)",
		"insert into serie_episode_files (id, serie_id, serie_episode_id, location) values (272, 7, 172, '/tv/show/e2.mkv'), (271, 7, 171, '/tv/show/e1.mkv')",
		"insert into dbseries (id, seriename, thetvdb_id) values (8, 'Site', 0)",
		"insert into series (id, dbserie_id, listname) values (8, 8, 'Shows')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title) values (81, 8, '26-11-20', 'Scene')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id) values (181, 8, 8, 81)",
		"insert into serie_episode_files (id, serie_id, serie_episode_id, location) values (281, 8, 181, '/tv/site/scene.mp4')",
		"insert into dbalbums (id) values (9)",
		"insert into albums (id, dbalbum_id) values (9, 9)",
		"insert into album_files (id, album_id, location) values (5, 9, '/music/band/01 Song.flac')",
		"insert into playlists (id, username, name) values (3, 'anna', 'Mix')",
		"insert into playlist_items (playlist_id, kind, entry_id, item_id, title, position) values (3, 'track', 9, 5, 'Song', 1), (3, 'movie', 1, 0, 'One', 2)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	names := []string{"movies", "show", "mix"}
	for nameIndex := range names {
		name := names[nameIndex]
		if r, err := RunExport(
			context.Background(),
			FindExport(name),
		); err != nil ||
			r.Error != "" {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
	}

	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	if got := read(
		"movies.m3u8",
	); got != "#EXTM3U\r\n#PLAYLIST:movies\r\n#EXTINF:-1,One (2001)\r\nZ:\\Movies\\1.mkv\r\n" {
		t.Errorf("m3u:\n%q", got)
	}

	if got := read(
		"show.pls",
	); got != "[playlist]\nFile1=/mnt/tv/show/e1.mkv\nTitle1=Show S01E01 Pilot\nLength1=-1\n"+
		"File2=/mnt/tv/show/e2.mkv\nTitle2=Show S01E02 Two\nLength2=-1\n"+
		"File3=/mnt/tv/site/scene.mp4\nTitle3=Site 26-11-20 Scene\nLength3=-1\nNumberOfEntries=3\nVersion=2\n" {
		t.Errorf("pls:\n%q", got)
	}

	if got := read(
		"mix.m3u",
	); got != "#EXTM3U\r\n#PLAYLIST:mix\r\n#EXTINF:-1,Song\r\n\\\\nas\\music\\band\\01 Song.flac\r\n#EXTINF:-1,One\r\n\\\\nas\\movies\\1.mkv\r\n" {
		t.Errorf("playlist source:\n%q", got)
	}

	if s := ExportStates()["mix"]; s.Added != 2 {
		t.Errorf("state: %+v", s)
	}
}

// TestExportFilters: genres, years, people, folders and the watched state
// narrow a database source, each filter's values being alternatives; music
// exports the album files and, per folder, a playlist per artist and album.
func TestExportFilters(t *testing.T) {
	dir := t.TempDir()
	movie := func(name string, f func(*config.ExportConfig)) config.ExportConfig {
		e := config.ExportConfig{
			Name: name, Enabled: true, MediaType: "movie", Source: "database", Target: "json",
			TargetFile: filepath.Join(dir, name+".json"),
		}
		f(&e)

		return e
	}

	useExportConfig(t, config.GeneralConfig{}, nil, []config.ExportConfig{
		movie(
			"genres",
			func(e *config.ExportConfig) { e.FilterGenres = []string{"Music", "musical"} },
		),
		movie("years", func(e *config.ExportConfig) { e.FilterYears = []string{"-2001", "2003-"} }),
		movie("people", func(e *config.ExportConfig) { e.FilterPeople = []string{"ann actor"} }),
		movie("folders", func(e *config.ExportConfig) { e.FilterFolders = []string{"/m/"} }),
		movie("watched", func(e *config.ExportConfig) { e.FilterWatched = "watched" }),
		movie(
			"unwatched",
			func(e *config.ExportConfig) { e.FilterWatched, e.FilterAccount = "unwatched", "Admin" },
		),
		movie("rating", func(e *config.ExportConfig) { e.FilterRating = "6-8" }),
		movie("rating_from", func(e *config.ExportConfig) { e.FilterRating = "5,2-" }),
		movie("rating_to", func(e *config.ExportConfig) { e.FilterRating = "-6" }),
		movie("both", func(e *config.ExportConfig) {
			e.FilterGenres, e.FilterYears = []string{"Music", "Musical"}, []string{"2002"}
		}),
		{
			Name:              "music",
			Enabled:           true,
			MediaType:         "music",
			Source:            "media_lists",
			SourceLists:       []string{"Albums"},
			Target:            "m3u",
			TargetFile:        filepath.Join(dir, "music.m3u8"),
			PlaylistPerFolder: true,
		},
		{
			Name:         "artists",
			Enabled:      true,
			MediaType:    "music",
			Source:       "media_lists",
			SourceLists:  []string{"Albums"},
			Target:       "csv",
			TargetFile:   filepath.Join(dir, "artists.csv"),
			FilterPeople: []string{"Band"},
		},
	})

	if issues := config.Issues(); len(issues) != 0 {
		t.Fatalf("config issues: %v", issues)
	}

	values := []string{
		"update dbmovies set genres = 'Drama, Music' where id = 1",
		"update dbmovies set genres = 'Musical' where id = 2",
		"update dbmovies set genres = 'Horror' where id = 3",
		"update dbmovies set vote_average = 7.5 where id = 1",
		// Text with a decimal comma: SQLite keeps it, MySQL's typed column can't.
		map[bool]string{false: "update dbmovies set vote_average = '5,5' where id = 2", true: "update dbmovies set vote_average = 5.5 where id = 2"}[database.IsMySQL()],
		"update dbmovies set vote_average = 0 where id = 3", // unrated
		"insert into media_cast (kind, db_id, position, person_id, name) values ('movie', 2, 0, 9, 'Ann Actor')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (2, 2, 2, '/other/2.mkv')",
		"insert into play_history (username, kind, file_id, title, position, duration, completion, plays) values ('admin', 'movie', 1, 'One', 100, 100, 1, 1)",
		"insert into dbartists (id, name) values (1, 'Band')",
		"insert into dbalbums (id, title, year, genres) values (1, 'Album A', 2020, 'Rock')",
		"insert into dbalbum_artists (dbalbum_id, dbartist_id, position) values (1, 1, 0)",
		"insert into albums (id, dbalbum_id, listname) values (1, 1, 'Albums')",
		"insert into dbtracks (id, dbalbum_id, title, track_number) values (1, 1, 'Song One', 1), (2, 1, 'Song Two', 2)",
		"insert into album_files (id, album_id, dbalbum_id, dbtrack_id, location, track_number) values " +
			"(12, 1, 1, 2, '/music/Band/Album A/02.flac', 2), (11, 1, 1, 1, '/music/Band/Album A/01.flac', 1)",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(q, err)
		}
	}

	titles := func(name string) string {
		if r, err := RunExport(
			context.Background(),
			FindExport(name),
		); err != nil ||
			r.Error != "" {
			t.Fatalf("%s: %+v %v", name, r, err)
		}

		b, _ := os.ReadFile(filepath.Join(dir, name+".json"))

		var items []struct{ Title string }
		_ = json.Unmarshal(b, &items)

		var out []string
		its := items
		for itIndex := range its {
			it := its[itIndex]
			out = append(out, it.Title)
		}

		return logger.JoinStringsSep(out, ",")
	}

	for name, want := range map[string]string{
		"genres": "One,Two", "years": "One,Three", "people": "Two", "folders": "One",
		"watched": "One", "unwatched": "Three,Two", "both": "Two",
		"rating": "One", "rating_from": "One,Two", "rating_to": "Two",
	} {
		if got := titles(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	names := []string{"music", "artists"}
	for nameIndex := range names {
		name := names[nameIndex]
		if r, err := RunExport(
			context.Background(),
			FindExport(name),
		); err != nil ||
			r.Error != "" {
			t.Fatalf("%s: %+v %v", name, r, err)
		}
	}

	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	tracks := "#EXTINF:-1,Band - Album A - Song One\n/music/Band/Album A/01.flac\n#EXTINF:-1,Band - Album A - Song Two\n/music/Band/Album A/02.flac\n"
	if got := read("music.m3u8"); got != "#EXTM3U\n#PLAYLIST:music\n"+tracks {
		t.Errorf("music:\n%q", got)
	}

	if got := read("Band.m3u8"); got != "#EXTM3U\n#PLAYLIST:Band\n"+tracks {
		t.Errorf("artist playlist:\n%q", got)
	}

	if got := read("Band - Album A.m3u8"); got != "#EXTM3U\n#PLAYLIST:Band - Album A\n"+tracks {
		t.Errorf("album playlist:\n%q", got)
	}

	if got := read("artists.csv"); got != "artist,title,year\nBand,Album A,2020\n" {
		t.Errorf("csv:\n%q", got)
	}
}

// TestExportPlaylist: an account's playlist is built with its own path map
// and style (the export's without one) and writes no file; ExportGroups are
// the groups an export's files can come from.
func TestExportPlaylist(t *testing.T) {
	dir := t.TempDir()

	useExportConfig(t, config.GeneralConfig{}, nil, []config.ExportConfig{
		{
			Name: "movies", MediaType: "movie", Source: "database", Target: "m3u",
			TargetFile: filepath.Join(dir, "movies.m3u8"), PathMap: []string{"/m=Z:\\Movies"},
		},
		{
			Name:       "csv",
			MediaType:  "movie",
			Source:     "database",
			Target:     "csv",
			TargetFile: filepath.Join(dir, "x.csv"),
		},
		{
			Name:        "lists",
			MediaType:   "movie",
			Source:      "media_lists",
			SourceLists: []string{"Nope"},
			Target:      "m3u",
		},
	})

	e := FindExport("movies")

	body, err := ExportPlaylist(context.Background(), e, nil, "")
	if err != nil || !strings.Contains(string(body), "Z:\\Movies\\1.mkv\r\n") {
		t.Errorf("export's map: %q %v", body, err)
	}

	body, err = ExportPlaylist(context.Background(), e, []string{"/m=smb://nas/movies"}, "auto")
	if err != nil || !strings.Contains(string(body), "smb://nas/movies/1.mkv\n") ||
		strings.Contains(string(body), "\r") {
		t.Errorf("account's map: %q %v", body, err)
	}

	if _, err := os.Stat(e.TargetFile); !os.IsNotExist(err) {
		t.Error("ExportPlaylist wrote the target file")
	}

	if _, err := ExportPlaylist(context.Background(), FindExport("csv"), nil, ""); err == nil {
		t.Error("csv export built as a playlist")
	}

	if g := ExportGroups(e); len(g) != 1 || g[0] != "movie_EN" {
		t.Errorf("groups of the database export: %v", g)
	}

	if g := ExportGroups(FindExport("lists")); len(g) != 0 {
		t.Errorf("groups of an export of unknown lists: %v", g)
	}
}
