package api

import (
	"fmt"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestStatsGridRows: every media type's lists with their numbers, and the
// game collections with the games still wanted.
func TestStatsGridRows(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []string{
		"insert into movies (listname, missing, quality_reached) values ('EN', 1, 0), ('EN', 0, 1), ('EN', 0, 0)",
		"insert into series (id, listname) values (1, 'X')",
		"insert into serie_episodes (serie_id, missing, quality_reached) values (1, 1, 0), (1, 0, 0)",
		"insert into albums (listname, missing, quality_reached) values ('Music', 0, 1)",
		"insert into audiobooks (listname, missing, quality_reached) values ('AB', 1, 0)",
		"insert into books (listname, missing, quality_reached) values ('B', 0, 0)",
		"insert into comics (listname, missing, quality_reached) values ('C', 1, 0)",
		"insert into games (media_group, system, location, title) values ('Games', 'nes', '/a.nes', 'A'), ('Games', 'nes', '/b.nes', 'B')",
		"insert into game_wanted (media_group, system, igdb_id, title, status) values ('Games', 'nes', 1, 'C', 'wanted'), ('Games', 'nes', 2, 'D', 'done')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	var got []string
	values := statsGridRows()
	for valueIndex := range values {
		r := values[valueIndex]
		got = append(
			got,
			fmt.Sprintf(
				"%s %s %d/%d/%d/%d",
				r.kind.label,
				r.List,
				r.Total,
				r.Missing,
				r.Finished,
				r.Upgrade,
			),
		)
	}

	want := "Movies EN 3/1/1/1|Episodes X 2/1/0/1|Music Music 1/0/1/0|Audiobooks AB 1/1/0/0|Books B 1/0/0/1|Comics C 1/1/0/0|Games Games 2/1/-1/-1"
	if logger.JoinStringsSep(got, "|") != want {
		t.Errorf("rows:\n%s\nwant:\n%s", logger.JoinStringsSep(got, "|"), want)
	}
}
