package database

import (
	"encoding/json"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// nameColumn is a column that names a media group, list or quality: a group by
// its full name (movie_EN), or with prefix by the plain name of the groups of
// that prefix.
// where limits the rows, unique are the columns that are unique together
// with it.
type nameColumn struct {
	table, column, prefix, where, unique string
}

// mediaGroupColumns are all columns naming a media group, except the lists in
// users (renameGroupsInUsers).
var mediaGroupColumns = []nameColumn{
	{table: "account_shares", column: "media_group", unique: "username, kind, value"},
	{table: "backup_files", column: "media_group"},
	{table: "import_exclusions", column: "media_group", unique: "kind, db_id"},
	{table: "r_sshistories", column: "config", unique: "list, indexer"},
	{table: "game_wanted", column: "media_group", prefix: "game_", unique: "system, igdb_id, title"},
	{table: "games", column: "media_group", prefix: "game_"},
	{table: "picture_albums", column: "media_group", prefix: "picture_"},
	{table: "picture_galleries", column: "media_group", prefix: "picture_"},
	{table: "picture_notes", column: "media_group", prefix: "picture_"},
	{table: "pictures", column: "media_group", prefix: "picture_"},
	{table: "site_downloads", column: "media_group", prefix: "movie_", where: "media_type = 'movie'"},
	{table: "site_downloads", column: "media_group", prefix: "serie_", where: "media_type = 'series'"},
	{table: "site_downloads", column: "media_group", prefix: "music_", where: "media_type = 'music'"},
	{table: "site_downloads", column: "media_group", prefix: "audiobook_", where: "media_type = 'audiobook'"},
}

// name is the group's name as the column has it, false for a group of
// another type.
func (c *nameColumn) name(group string) (string, bool) {
	return strings.CutPrefix(group, c.prefix)
}

// RenameMediaGroups puts everything stored under the names of renamed media
// groups (movie_EN, old to new) and of renamed lists under the new ones, all
// or nothing. Rows an earlier group of the new name left give way where both
// have the same entry.
func RenameMediaGroups(names map[string]string, lists []ListRename) error {
	if len(names) == 0 && len(lists) == 0 {
		return nil
	}

	users := StructscanT[User](false, 0, "select id, media_groups, settings from users")
	links := StructscanT[ShareLink](
		false, 0, "select id, selection from share_links where selection like '%\"group\"%'",
	)

	return ExecNTx(func(exec func(querystring string, args ...any) error) error {
		move, clean := columnMoves(mediaGroupColumns)
		if err := renameEntriesTx(exec, names, move, clean); err != nil {
			return err
		}

		if err := renameGroupsInUsers(exec, users, names); err != nil {
			return err
		}

		for i := range links {
			selection, ok := renameGroupInJSON(links[i].Selection, names, "picture_")
			if !ok {
				continue
			}

			if err := exec(
				"update share_links set selection = ? where id = ?", &selection, &links[i].ID,
			); err != nil {
				return err
			}
		}

		return renameLists(exec, users, lists)
	})
}

// columnMoves are the steps of renameEntriesTx for the columns.
func columnMoves(columns []nameColumn) (move, clean func(exec renameExec, from, to *string) error) {
	return func(exec renameExec, from, to *string) error {
			return moveColumns(columns, exec, from, to)
		}, func(exec renameExec, from, to *string) error {
			return cleanColumns(columns, exec, from, to)
		}
}

func moveColumns(columns []nameColumn, exec renameExec, from, to *string) error {
	for i := range columns {
		c := &columns[i]

		oldName, ok := c.name(*from)
		if !ok {
			continue
		}

		newName, _ := c.name(*to)

		q := logger.JoinStrings(
			"update ", c.table, " set ", c.column, " = ? where ", c.column, " = ? collate nocase",
		)
		if c.where != "" {
			q = logger.JoinStrings(q, " and ", c.where)
		}

		if err := exec(q, &newName, &oldName); err != nil {
			return err
		}
	}

	return nil
}

func cleanColumns(columns []nameColumn, exec renameExec, from, to *string) error {
	for i := range columns {
		c := &columns[i]

		oldName, ok := c.name(*from)
		if !ok || c.unique == "" {
			continue
		}

		newName, _ := c.name(*to)

		// The derived table is for MySQL, which can't read the table it
		// deletes from.
		if err := exec(logger.JoinStrings(
			"delete from ", c.table, " where ", c.column, " = ? collate nocase and (", c.unique,
			") in (select ", c.unique, " from (select ", c.unique, " from ", c.table,
			" where ", c.column, " = ? collate nocase) x)",
		), &newName, &oldName); err != nil {
			return err
		}
	}

	return nil
}

func renameGroupsInUsers(exec renameExec, users []User, names map[string]string) error {
	for i := range users {
		u := &users[i]

		groups := u.Groups()
		for j := range groups {
			groups[j] = renamedGroup(groups[j], names, "")
		}

		access := logger.JoinStringsSep(groups, ",")
		settings, changed := renameGroupsInSettings(u.Settings, names)

		if !changed && access == logger.JoinStringsSep(u.Groups(), ",") {
			continue
		}

		if err := exec(
			"update users set media_groups = ?, settings = ? where id = ?",
			&access,
			&settings,
			&u.ID,
		); err != nil {
			return err
		}

		// The lists are renamed in what is saved now.
		u.Settings = settings
	}

	return nil
}

// renamedGroup is the new name of a group, or its name when it has none.
// prefix completes a plain name.
func renamedGroup(name string, names map[string]string, prefix string) string {
	for from, to := range names {
		if strings.EqualFold(from, logger.JoinStrings(prefix, name)) {
			return strings.TrimPrefix(to, prefix)
		}
	}

	return name
}

// groupViewSettings start the settings that keep the last filters of a
// page per group (view_lib_movie_EN, view_photos_Family), with the prefix
// missing in the group's name there.
var groupViewSettings = [...][2]string{
	{"view_lib_", ""},
	{"view_photos_", "picture_"},
	{"view_games_", "game_"},
}

// renameGroupsInSettings renames groups in an account's settings: the last
// filters per group, the saved views and the DJ playlists. False: nothing
// changed.
func renameGroupsInSettings(raw string, names map[string]string) (string, bool) {
	var settings map[string]json.RawMessage

	if json.Unmarshal([]byte(raw), &settings) != nil {
		return raw, false
	}

	out := make(map[string]json.RawMessage, len(settings))
	moved := make(map[string]json.RawMessage)
	changed := false

	for key, value := range settings {
		if to := renamedViewSetting(key, names); to != key {
			moved[to] = value
			changed = true

			continue
		}

		var (
			text string
			ok   bool
		)

		switch key {
		case "lib-saved-views", "lib-dj-playlists":
			if json.Unmarshal(value, &text) == nil {
				text, ok = renameGroupsInEntries(text, names)
			}
		}

		if ok {
			if b, err := json.Marshal(text); err == nil {
				value, changed = b, true
			}
		}

		out[key] = value
	}

	if !changed {
		return raw, false
	}

	// Last: the filters of an earlier group of the new name give way.
	for key, value := range moved {
		out[key] = value
	}

	b, err := json.Marshal(out)
	if err != nil {
		return raw, false
	}

	return string(b), true
}

func renamedViewSetting(key string, names map[string]string) string {
	for i := range groupViewSettings {
		if group, ok := strings.CutPrefix(key, groupViewSettings[i][0]); ok {
			return logger.JoinStrings(
				groupViewSettings[i][0],
				renamedGroup(group, names, groupViewSettings[i][1]),
			)
		}
	}

	return key
}

// renameGroupsInEntries renames the group of saved views (in their URL
// parameters) and DJ playlists (JSON lists).
func renameGroupsInEntries(raw string, names map[string]string) (string, bool) {
	var entries []json.RawMessage

	if json.Unmarshal([]byte(raw), &entries) != nil {
		return raw, false
	}

	changed := false

	for i := range entries {
		if entry, ok := renameGroupInJSON(string(entries[i]), names, ""); ok {
			entries[i], changed = json.RawMessage(entry), true
		}
	}

	if !changed {
		return raw, false
	}

	b, err := json.Marshal(entries)
	if err != nil {
		return raw, false
	}

	return string(b), true
}

// renameGroupInJSON renames the group of a JSON object: its "group", and
// the one in the URL parameters "params".
func renameGroupInJSON(raw string, names map[string]string, prefix string) (string, bool) {
	var entry map[string]json.RawMessage

	if json.Unmarshal([]byte(raw), &entry) != nil {
		return raw, false
	}

	changed := false

	set := func(key string, rename func(string) string) {
		var old string

		if json.Unmarshal(entry[key], &old) != nil {
			return
		}

		if name := rename(old); name != old {
			if b, err := json.Marshal(name); err == nil {
				entry[key], changed = b, true
			}
		}
	}

	set("group", func(v string) string { return renamedGroup(v, names, prefix) })
	set("params", func(v string) string {
		return renameParam(v, "group", func(name string) string { return renamedGroup(name, names, prefix) })
	})

	if !changed {
		return raw, false
	}

	b, err := json.Marshal(entry)
	if err != nil {
		return raw, false
	}

	return string(b), true
}
