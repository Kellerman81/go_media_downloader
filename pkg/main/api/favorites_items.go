package api

import (
	"encoding/json"
	"slices"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// The favorite games and pictures of an account are kept in its settings
// (a JSON list of ids per kind); the server owns these keys, the pages'
// own settings saves keep them (accountOwnedSettings).
const (
	favGamesKey  = "fav_games"
	favPhotosKey = "fav_photos"
)

// accountOwnedSettings are the settings a page never changes in the copy
// it sends whole: the server writes them, or a call of their own does.
var accountOwnedSettings = []string{
	favGamesKey,
	favPhotosKey,
	photoSyncGenKey,
	photoSyncSkipKnownKey,
	settingSuggestHidden,
	settingMessagesRead,
	database.NextUpHiddenSetting,
	providers.PushTargetSetting,
}

// favoriteColumnTable is the table whose favorite column held the shared
// favorites before they were per account.
var favoriteColumnTable = map[string]string{favGamesKey: "games", favPhotosKey: "pictures"}

// itemFavorites are an account's favorite ids of a kind. An admin account
// without its own list starts with the favorites everyone shared before.
func itemFavorites(user, key *string) []uint {
	raw := database.GetUserSetting(user, key)

	var ids []uint

	if raw != "" && json.Unmarshal([]byte(raw), &ids) == nil {
		return ids
	}

	if raw == "" && isAdminAccount(user) {
		ids = database.GetrowsN[uint](
			false,
			0,
			logger.JoinStrings(
				"select id from ",
				favoriteColumnTable[*key],
				" where favorite = 1 order by id",
			),
		)
		if len(ids) > 0 {
			_ = saveItemFavorites(user, key, ids)
		}
	}

	return ids
}

// itemFavoriteSet is itemFavorites as a set.
func itemFavoriteSet(user, key *string) map[uint]bool {
	ids := itemFavorites(user, key)

	set := make(map[uint]bool, len(ids))
	for idIndex := range ids {
		set[ids[idIndex]] = true
	}

	return set
}

// itemFavoritesJSON is the account's favorites of a kind as a JSON list,
// for "id in (select value from json_each(?))".
func itemFavoritesJSON(user, key *string) string {
	b, err := json.Marshal(itemFavorites(user, key))
	if err != nil || string(b) == "null" {
		return "[]"
	}

	return string(b)
}

// setItemFavorites adds (on) or removes ids from an account's favorites.
func setItemFavorites(user, key *string, ids []uint, on bool) error {
	cur := itemFavorites(user, key)

	for _, id := range ids {
		has := slices.Contains(cur, id)

		switch {
		case on && !has:
			cur = append(cur, id)
		case !on && has:
			cur = slices.DeleteFunc(cur, func(x uint) bool { return x == id })
		}
	}

	slices.Sort(cur)

	return saveItemFavorites(user, key, cur)
}

func saveItemFavorites(user, key *string, ids []uint) error {
	if ids == nil {
		ids = make([]uint, 0)
	}

	b, err := json.Marshal(ids)
	if err != nil {
		return err
	}

	return database.SetUserSetting(user, key, new(string(b)))
}

// isAdminAccount reports whether an account name is an admin (the
// built-in login included).
func isAdminAccount(user *string) bool {
	if *user == "" {
		return false
	}

	if *user == database.SystemAdmin {
		return true
	}

	return database.Getdatarow[string](
		false,
		"select role from users where username = ?",
		user,
	) == database.RoleAdmin
}

// keepOwnedSettings puts the account's stored server-owned settings into a
// settings object a page sends whole (its copy may be older).
func keepOwnedSettings(user string, obj map[string]any) {
	items := accountOwnedSettings
	for itemIndex := range items {
		k := items[itemIndex]
		if v := database.GetUserSetting(new(user), &k); v != "" {
			obj[k] = v
		} else {
			delete(obj, k)
		}
	}
}
