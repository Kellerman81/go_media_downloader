package downloadstate

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestFailedDownloads: failed, removed and rejected downloads of all
// history tables with their entry; a later download marks one resolved.
func TestFailedDownloads(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []string{
		"insert into dbmovies (id, title) values (1, 'Alien'), (2, 'Heat')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN'), (2, 2, 'EN')",
		"insert into movie_histories (id, movie_id, title, indexer, download_state, download_message, state_changed_at) values " +
			"(1, 1, 'Alien.1979.1080p', 'geek', 'failed', 'par2 repair failed', datetime('now','localtime','-1 hour'))," +
			"(2, 1, 'Alien.1979.720p', 'geek', 'processed', '', datetime('now','localtime'))," +
			"(3, 2, 'Heat.1995.1080p', 'tracker', 'rejected', 'runtime', datetime('now','localtime','-2 hours'))," +
			"(4, 2, 'Heat.old', 'tracker', 'failed', '', datetime('now','localtime','-40 days'))",
		"insert into dbseries (id, seriename) values (1, 'Show')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'TV')",
		"insert into dbserie_episodes (id, dbserie_id, identifier) values (1, 1, 'S01E02')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id) values (5, 1, 1, 1)",
		"insert into serie_episode_histories (id, serie_episode_id, title, download_state, state_changed_at) values " +
			"(1, 5, 'Show.S01E02', 'removed', datetime('now','localtime','-3 hours'))",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	rows := FailedDownloads(30, nil, nil, 100)
	if len(rows) != 3 ||
		rows[0].Entry != "Alien" || !rows[0].Resolved || rows[0].Message != "par2 repair failed" || rows[0].MediaID != 1 ||
		rows[1].Entry != "Heat" || rows[1].Resolved || rows[1].State != Rejected ||
		rows[2].Kind != "episode" || rows[2].Entry != "Show S01E02" || rows[2].List != "TV" {
		t.Fatalf("rows: %+v", rows)
	}

	if rows := FailedDownloads(30, []string{"episode"}, nil, 100); len(rows) != 1 {
		t.Errorf("episodes only: %+v", rows)
	}

	if rows := FailedDownloads(60, []string{"movie"}, []string{Failed}, 100); len(rows) != 2 {
		t.Errorf("failed movies of 60 days: %+v", rows)
	}
}
