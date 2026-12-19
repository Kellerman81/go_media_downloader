package api

import (
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestStatisticsLinks: the dashboard's upgrade candidates and items
// downloaded again and again link to their Library entries (an episode to
// its series).
func TestStatisticsLinks(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN"), Series: mediaGroup("X")},
		},
	)

	now := time.Now().Format("2006-01-02 15:04:05")

	items := []string{
		"insert into dbmovies (id, title) values (1, 'Alien')",
		"insert into movies (id, dbmovie_id, listname, missing, quality_reached, dont_upgrade) values (5, 1, 'EN List', 0, 0, 0)",
		"insert into dbseries (id, seriename) values (1, 'Show')",
		"insert into series (id, dbserie_id, listname) values (3, 1, 'X List')",
		"insert into dbserie_episodes (id, dbserie_id, identifier) values (1, 1, 'S01E01')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing, quality_reached, dont_upgrade) values (7, 3, 1, 1, 0, 0, 0)",
		"insert into movie_histories (movie_id, title, downloaded_at) values (5, 'a', '" + now + "'), (5, 'b', '" + now + "'), (5, 'c', '" + now + "')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	links := map[string]string{}
	values := getLibraryQuality().BelowCutoff
	for valueIndex := range values {
		b := values[valueIndex]
		its := b.Items
		for itIndex := range its {
			it := its[itIndex]
			links[b.Label] = it.Link
		}
	}

	if links["Movies"] != "/library?group=movie_EN#movie/5" ||
		links["Episodes"] != "/library?group=serie_X#series/3" {
		t.Errorf("cutoff links: %v", links)
	}

	// The dashboard's recent downloads (an episode opens its series).
	if err := database.ExecNErr(
		"insert into serie_episode_histories (serie_id, serie_episode_id, title, downloaded_at) values (3, 7, 'Show.S01E01', '" + now + "')",
	); err != nil {
		t.Fatal(err)
	}

	recent := renderComponentToString(dashboardRecentDownloads())
	if !strings.Contains(recent, `href="/library?group=serie_X#series/3"`) ||
		!strings.Contains(recent, `href="/library?group=movie_EN#movie/5"`) {
		t.Errorf("recent downloads: %s", recent)
	}

	a := getDownloadActivity(findActivityRange("30d"))
	if len(a.Looping) != 1 || a.Looping[0].Link != "/library?group=movie_EN#movie/5" {
		t.Errorf("looping: %+v", a.Looping)
	}
}
