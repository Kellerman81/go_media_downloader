package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestItemFavorites: favorites are per account; an admin starts with the
// shared ones of before; a whole-settings save keeps the server's lists;
// the games grid filters and marks the account's.
func TestItemFavorites(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{
		Movies: mediaGroup("EN"),
		Games:  []config.MediaTypeConfig{{Name: "retro"}},
	}})

	items := []string{
		"insert into users (username, password_hash, role) values ('boss', 'x', 'admin'), ('anna', 'x', 'user')",
		"insert into games (id, media_group, system, location, title, favorite) values (1, 'retro', 'snes', '/a', 'A', 1), (2, 'retro', 'snes', '/b', 'B', 0)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if got := itemFavorites(new("boss"), new(favGamesKey)); len(got) != 1 || got[0] != 1 {
		t.Errorf("admin starts with the shared favorites: %v", got)
	}

	if got := itemFavorites(new("anna"), new(favGamesKey)); len(got) != 0 {
		t.Errorf("account starts empty: %v", got)
	}

	if err := setItemFavorites(new("anna"), new(favGamesKey), []uint{2}, true); err != nil {
		t.Fatal(err)
	}

	if s := itemFavoriteSet(new("anna"), new(favGamesKey)); !s[2] || s[1] {
		t.Errorf("anna's favorites: %v", s)
	}

	// A page's stale settings copy doesn't change the lists.
	obj := map[string]any{favGamesKey: "[]", "theme": "dark"}
	keepOwnedSettings("anna", obj)

	if obj[favGamesKey] != "[2]" || obj["theme"] != "dark" {
		t.Errorf("kept settings: %v", obj)
	}

	// Nor does it bring back a dismissed suggestion or a series taken out
	// of Next up.
	if err := hideSuggestion(new("anna"), "movie", 7); err != nil {
		t.Fatal(err)
	}

	if err := database.HideNextUp(new("anna"), new(uint64(3))); err != nil {
		t.Fatal(err)
	}

	obj = map[string]any{"volume": "0.5"}
	keepOwnedSettings("anna", obj)

	if obj[settingSuggestHidden] != `{"movie":[7]}` ||
		!strings.Contains(fmt.Sprint(obj[database.NextUpHiddenSetting]), `"3"`) {
		t.Errorf("dismissed titles lost: %v", obj)
	}

	rows := gameRows(
		gameQuery{Group: "retro", Fav: true, User: "anna", Hidden: true, Variants: true},
	)
	if len(rows) != 1 || rows[0].ID != 2 || !rows[0].Favorite {
		t.Errorf("anna's favorite games: %+v", rows)
	}

	if rows := gameRows(
		gameQuery{Group: "retro", Fav: true, User: "boss", Hidden: true, Variants: true},
	); len(rows) != 1 ||
		rows[0].ID != 1 {
		t.Errorf("boss's favorite games: %+v", rows)
	}

	_ = setItemFavorites(new("anna"), new(favGamesKey), []uint{2}, false)
	if len(itemFavorites(new("anna"), new(favGamesKey))) != 0 {
		t.Error("removed favorite kept")
	}
}
