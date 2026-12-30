package api

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/trakt"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// TestSyncWatched: watched on the server becomes watched here, watched
// here is marked there, a position there is taken over without history.
func TestSyncWatched(t *testing.T) {
	clientTestData(t)

	if err := database.ExecNErr("update dbseries set thetvdb_id = 555 where id = 1"); err != nil {
		t.Fatal(err)
	}

	fid := uint(22)
	if err := database.SetWatched(new("admin"), new("episode"), &fid, true); err != nil {
		t.Fatal(err)
	}

	items := []syncItem{
		{Key: "m1", Imdb: "tt0078748", Watched: true},
		{Key: "e1", Episode: true, Tvdb: 555, Season: 1, Number: 1, Position: 300, Total: 1200},
		{Key: "e2", Episode: true, Tvdb: 555, Season: 1, Number: 2},
		{Key: "x", Imdb: "tt9999999", Watched: true},
	}

	var marked []string

	in, out := syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items,
		syncDirOf("both"),
		func(_ context.Context, key string) error {
			marked = append(marked, key)
			return nil
		},
		nil,
	)

	if in != 2 || out != 1 || len(marked) != 1 || marked[0] != "e2" {
		t.Fatalf("imported %d, exported %d, marked %v", in, out, marked)
	}

	if c := database.PlayCompletions(
		new("admin"),
		new("movie"),
		"movie_files",
		"movie_id",
		new(uint64(1)),
	); c[11] < database.Watched {
		t.Fatalf("movie not watched: %v", c)
	}

	if p := database.PlayResume(new("admin"), new("episode"), new(uint(21))); p != 300 {
		t.Fatalf("position: %v", p)
	}

	// Again: nothing left to do, the position isn't taken over twice.
	in, out = syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items,
		syncDirOf("both"),
		func(context.Context, string) error { return nil },
		nil,
	)
	if in != 0 || out != 1 {
		t.Fatalf("second run: %d %d", in, out)
	}
}

// TestSyncWatchedDirections: import only takes the other side's state and
// marks nothing there; export only marks there and takes nothing; a side
// that lists only what was watched (Trakt) gets the rest by missing.
func TestSyncWatchedDirections(t *testing.T) {
	clientTestData(t)

	if err := database.ExecNErr("update dbseries set thetvdb_id = 555 where id = 1"); err != nil {
		t.Fatal(err)
	}

	fid := uint(22)
	if err := database.SetWatched(new("admin"), new("episode"), &fid, true); err != nil {
		t.Fatal(err)
	}

	items := []syncItem{
		{Key: "m1", Imdb: "tt0078748", Watched: true},
		{Key: "e1", Episode: true, Tvdb: 555, Season: 1, Number: 1, Position: 300, Total: 1200},
		{Key: "e2", Episode: true, Tvdb: 555, Season: 1, Number: 2},
	}

	marks := 0
	mark := func(context.Context, string) error { marks++; return nil }

	if in, out := syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items,
		syncDirOf("export"),
		mark,
		nil,
	); in != 0 || out != 1 ||
		marks != 1 {
		t.Fatalf("export: in %d, out %d, marks %d", in, out, marks)
	}

	if c := database.PlayCompletions(
		new("admin"),
		new("movie"),
		"movie_files",
		"movie_id",
		new(uint64(1)),
	); c[11] > 0 {
		t.Errorf("export took the movie over: %v", c)
	}

	if in, out := syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items,
		syncDirOf("import"),
		mark,
		nil,
	); in != 2 || out != 0 ||
		marks != 1 {
		t.Fatalf("import: in %d, out %d, marks %d", in, out, marks)
	}

	// Trakt lists only the watched movie: the watched episode goes by missing.
	var sent []*syncLocal

	missing := func(ls []*syncLocal) (int, error) { sent = ls; return len(ls), nil }

	_, out := syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items[:1],
		syncDirOf("export"),
		nil,
		missing,
	)
	if out != len(sent) || len(sent) == 0 ||
		!slices.ContainsFunc(
			sent,
			func(l *syncLocal) bool { return l.Episode && l.Tvdb == 555 && l.Number == 2 },
		) {
		t.Fatalf("missing: out %d, sent %+v", out, sent)
	}

	if h := traktHistoryOf(
		sent,
	); len(h) == 0 ||
		!slices.ContainsFunc(
			h,
			func(w trakt.WatchedItem) bool { return w.Episode && w.TVDB == 555 && w.Season == 1 && w.Number == 2 },
		) {
		t.Errorf("history: %+v", h)
	}

	sent = nil
	if syncWatched(
		context.Background(),
		new("admin"),
		groupsOf(adminAccess),
		items[:1],
		syncDirOf("import"),
		nil,
		missing,
	); sent != nil {
		t.Error("import sent the missing items")
	}

	if d := syncDirOf(""); !d.in || !d.out {
		t.Error("default isn't both ways")
	}

	if d := syncDirOf("off"); d.in || d.out {
		t.Error("off syncs")
	}
}

// TestSyncItemsThroughMock reads the watched state of the mock's Plex,
// Jellyfin and Emby: the catalog's first movie and Mockville S01E01 are
// watched there, and episodes carry their series' ids.
func TestSyncItemsThroughMock(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		old, oldJF := providers.GetPlex(), providers.GetJellyfin()
		t.Cleanup(func() { providers.SetMediaServers(old, oldJF) })
		cfg := base.ClientConfig{Timeout: 3 * time.Second, RateLimitCalls: 100, RateLimitSeconds: 1}
		providers.SetMediaServers(
			plex.NewProviderWithConfig(cfg),
			jellyfin.NewProviderWithConfig(cfg),
		)

		check := func(name string, items []syncItem, err error) {
			t.Helper()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var watched []string
			for itemIndex := range items {
				it := items[itemIndex]
				if it.Watched {
					watched = append(
						watched,
						logger.JoinStringsSep(
							syncKeys(it.Episode, it.Imdb, it.Tmdb, it.Tvdb, it.Season, it.Number),
							"|",
						),
					)
				}
			}
			if len(items) != 5+39 || len(watched) != 2 ||
				!strings.Contains(
					watched[0],
					"tt7700001",
				) || !strings.Contains(watched[1], "770101") {
				t.Errorf("%s: %d items, watched %q", name, len(items), watched)
			}
		}

		items, err := plexSyncItems(t.Context(), "http://plex.mock:32400", "mock")
		check("plex", items, err)
		items, err = jellyfinSyncItems(t.Context(), "http://jellyfin.mock:8096", "mock", "Mock")
		check("jellyfin", items, err)
		items, err = jellyfinSyncItems(t.Context(), "http://emby.mock:8096", "mock", "admin")
		check("emby", items, err)
	})
}

// TestSyncWatchedAllGroups: a title in two groups gets the server's watched
// state in both when watched state is shared, whichever entry already has it.
func TestSyncWatchedAllGroups(t *testing.T) {
	watchedList := []uint{11, 12}
	for watchedIndex := range watchedList {
		useTestConfig(t, config.MainConfig{
			General: config.GeneralConfig{
				WatchedSyncSettings: config.WatchedSyncSettings{WatchedAcrossGroups: true},
			},
			Media: config.MediaConfig{Movies: append(mediaGroup("EN"), mediaGroup("DE")...)},
		})

		values := []string{
			"insert into dbmovies (id, title, year, imdb_id) values (1, 'Alien', 1979, 'tt0078748')",
			"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List')",
			"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/en/alien.mkv'), (12, 2, 1, '/de/alien.mkv')",
		}
		for valueIndex := range values {
			if err := database.ExecNErr(values[valueIndex]); err != nil {
				t.Fatal(err)
			}
		}

		completion := func(movie uint64, file uint) float64 {
			return database.PlayCompletions(new("admin"), new("movie"), "movie_files", "movie_id", &movie)[file]
		}

		// One entry is watched, set while sharing was off.
		if err := database.SetUserSetting(
			new("admin"),
			new(settingWatchedGroups),
			new("0"),
		); err != nil {
			t.Fatal(err)
		}

		if err := database.SetWatched(
			new("admin"),
			new("movie"),
			&watchedList[watchedIndex],
			true,
		); err != nil {
			t.Fatal(err)
		}

		if completion(1, 11) >= database.Watched && completion(2, 12) >= database.Watched {
			t.Fatal("both watched before the sync")
		}

		if err := database.SetUserSetting(
			new("admin"),
			new(settingWatchedGroups),
			new("1"),
		); err != nil {
			t.Fatal(err)
		}

		in, _ := syncWatched(
			context.Background(),
			new("admin"),
			groupsOf(adminAccess),
			[]syncItem{{Key: "m1", Imdb: "tt0078748", Watched: true}},
			syncDirOf("both"),
			nil,
			nil,
		)
		if in != 1 || completion(1, 11) < database.Watched || completion(2, 12) < database.Watched {
			t.Fatalf("file %d watched first: imported %d, EN %v, DE %v",
				watchedList[watchedIndex], in, completion(1, 11), completion(2, 12))
		}
	}
}
