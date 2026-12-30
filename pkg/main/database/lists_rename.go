package database

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// ListRename is a renamed list of a media group ([[media.*.lists]]). Group is
// the group's name with its type (movie_EN; the new one when the group is
// renamed too). SharedAuthors: books and audiobooks both have a list of the
// old name, so the authors of the other type keep it.
type ListRename struct {
	Group, From, To string
	SharedAuthors   bool
}

// listColumns are the columns naming a list, by the prefix of the media
// groups whose lists they name. account_shares is moved by group
// (moveSharedList).
var listColumns = map[string][]nameColumn{
	"movie_": {
		{table: "movies", column: "listname"},
		{table: "movie_collections", column: "listname", unique: "collection_id"},
		{table: "movie_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'movie'"},
	},
	"serie_": {
		{table: "series", column: "listname"},
		{table: "serie_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'series'"},
	},
	"music_": {
		{table: "albums", column: "listname"},
		{table: "artists", column: "listname"},
		{table: "album_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'album'"},
	},
	"book_": {
		{table: "books", column: "listname"},
		{table: "authors", column: "listname"},
		{table: "book_series", column: "listname"},
		{table: "book_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'book'"},
	},
	"audiobook_": {
		{table: "audiobooks", column: "listname"},
		{table: "authors", column: "listname"},
		{table: "audiobook_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'audiobook'"},
	},
	"comic_": {
		{table: "comics", column: "listname"},
		{table: "comic_file_unmatcheds", column: "listname"},
		{table: "media_requests", column: "listname", where: "kind = 'comic'"},
	},
}

// otherAuthors limits the authors moved with a list both types have to those
// without entries of the other type.
var otherAuthors = map[string]string{
	"book_":      "id not in (select author_id from audiobooks where author_id is not null)",
	"audiobook_": "id not in (select author_id from books where author_id is not null)",
}

// qualityColumns are the columns naming a [[quality]] profile. The files of
// music and audiobooks hold the measured quality there (lossless, high).
var qualityColumns = []nameColumn{
	{table: "movies", column: "quality_profile"},
	{table: "movie_files", column: "quality_profile"},
	{table: "movie_histories", column: "quality_profile"},
	{table: "movie_collections", column: "quality_profile"},
	{table: "series", column: "quality_profile"},
	{table: "serie_episodes", column: "quality_profile"},
	{table: "serie_episode_files", column: "quality_profile"},
	{table: "serie_episode_histories", column: "quality_profile"},
	{table: "albums", column: "quality_profile"},
	{table: "album_histories", column: "quality_profile"},
	{table: "audiobooks", column: "quality_profile"},
	{table: "audiobook_histories", column: "quality_profile"},
	{table: "books", column: "quality_profile"},
	{table: "book_files", column: "quality_profile"},
	{table: "book_histories", column: "quality_profile"},
	{table: "comics", column: "quality_profile"},
	{table: "comic_files", column: "quality_profile"},
	{table: "comic_histories", column: "quality_profile"},
	{table: "r_sshistories", column: "list", unique: "config, indexer"},
}

// RenameQualities puts everything stored under the names of renamed quality
// profiles (old to new) under the new ones, all or nothing.
func RenameQualities(names map[string]string) error {
	if len(names) == 0 {
		return nil
	}

	pending := StructscanT[MediaRequest](
		false, 0, "select id, add_form from media_requests where add_form like '%quality_profile=%'",
	)

	return ExecNTx(func(exec func(querystring string, args ...any) error) error {
		move, clean := columnMoves(qualityColumns)
		if err := renameEntriesTx(exec, names, move, clean); err != nil {
			return err
		}

		for i := range pending {
			form := renameQualityInForm(pending[i].AddForm, names)
			if form == pending[i].AddForm {
				continue
			}

			if err := exec(
				"update media_requests set add_form = ? where id = ?", &form, &pending[i].ID,
			); err != nil {
				return err
			}
		}

		return nil
	})
}

// renameQualityInForm renames the quality profile in the Add Media form of a
// request that waits for approval (movie_quality_profile, ...).
func renameQualityInForm(form string, names map[string]string) string {
	values, err := url.ParseQuery(form)
	if err != nil {
		return form
	}

	for key := range values {
		if strings.HasSuffix(key, "quality_profile") {
			form = renameParam(form, key, func(name string) string {
				return renamedGroup(name, names, "")
			})
		}
	}

	return form
}

// RenameFeeds keeps the last seen entry of the RSS feeds of renamed
// [[lists]] entries (old to new name).
func RenameFeeds(names map[string]string) error {
	move, clean := columnMoves([]nameColumn{
		{table: "r_sshistories", column: "config", unique: "list, indexer"},
	})

	return renameEntries(names, move, clean)
}

// renameLists puts the entries of renamed lists under the new names, with
// the shared lists and the lists in the accounts' last filters and saved
// views.
func renameLists(exec renameExec, users []User, lists []ListRename) error {
	byGroup := make(map[string]map[string]string)
	byType := make(map[string]map[string]string)
	shared := make(map[string]bool)

	for i := range lists {
		l := &lists[i]
		prefix := groupPrefix(l.Group)

		if byGroup[l.Group] == nil {
			byGroup[l.Group] = make(map[string]string)
		}

		if byType[prefix] == nil {
			byType[prefix] = make(map[string]string)
		}

		byGroup[l.Group][l.From], byType[prefix][l.From] = l.To, l.To
		shared[prefix] = shared[prefix] || l.SharedAuthors
	}

	for prefix, names := range byType {
		columns := listColumns[prefix]
		if shared[prefix] {
			columns = append([]nameColumn(nil), columns...)
			for i := range columns {
				if columns[i].table == "authors" {
					columns[i].where = otherAuthors[prefix]
				}
			}
		}

		move, clean := columnMoves(columns)
		if err := renameEntriesTx(exec, names, move, clean); err != nil {
			return err
		}
	}

	for group, names := range byGroup {
		if err := renameEntriesTx(exec, names, func(exec renameExec, from, to *string) error {
			return exec(
				"update account_shares set value = ? where value = ? collate nocase and kind = 'list' and media_group = ? collate nocase",
				to, from, &group,
			)
		}, func(exec renameExec, from, to *string) error {
			// The derived table is for MySQL (see columnMoves).
			return exec(
				"delete from account_shares where value = ? collate nocase and kind = 'list' and media_group = ? collate nocase "+
					"and username in (select username from (select username from account_shares "+
					"where value = ? collate nocase and kind = 'list' and media_group = ? collate nocase) x)",
				to, &group, from, &group,
			)
		}); err != nil {
			return err
		}
	}

	for i := range users {
		settings, changed := renameListsInSettings(users[i].Settings, byGroup)
		if !changed {
			continue
		}

		if err := exec(
			"update users set settings = ? where id = ?", &settings, &users[i].ID,
		); err != nil {
			return err
		}
	}

	return nil
}

// groupPrefix is the type of a group's full name (movie_ of movie_EN).
func groupPrefix(group string) string {
	prefix, _, _ := strings.Cut(group, "_")

	return logger.JoinStrings(prefix, "_")
}

// renameListsInSettings renames lists in an account's last filters of a
// group and in its saved views. False: nothing changed.
func renameListsInSettings(raw string, byGroup map[string]map[string]string) (string, bool) {
	var settings map[string]json.RawMessage

	if json.Unmarshal([]byte(raw), &settings) != nil {
		return raw, false
	}

	changed := false

	for key, value := range settings {
		var text, renamed string

		if json.Unmarshal(value, &text) != nil {
			continue
		}

		if key == "lib-saved-views" {
			renamed = renameListsInViews(text, byGroup)
		} else if group, ok := strings.CutPrefix(key, "view_lib_"); ok {
			renamed = renameParam(text, "list", func(name string) string {
				return renamedList(name, group, byGroup)
			})
		} else {
			continue
		}

		if renamed == text {
			continue
		}

		if b, err := json.Marshal(renamed); err == nil {
			settings[key], changed = b, true
		}
	}

	if !changed {
		return raw, false
	}

	b, err := json.Marshal(settings)
	if err != nil {
		return raw, false
	}

	return string(b), true
}

// renameListsInViews renames the lists in the URL parameters of saved views
// (a JSON list), each by the view's group.
func renameListsInViews(raw string, byGroup map[string]map[string]string) string {
	var views []map[string]json.RawMessage

	if json.Unmarshal([]byte(raw), &views) != nil {
		return raw
	}

	changed := false

	for i := range views {
		var params string

		if json.Unmarshal(views[i]["params"], &params) != nil {
			continue
		}

		v, err := url.ParseQuery(params)
		if err != nil {
			continue
		}

		renamed := renameParam(params, "list", func(name string) string {
			return renamedList(name, v.Get("group"), byGroup)
		})
		if renamed == params {
			continue
		}

		if b, err := json.Marshal(renamed); err == nil {
			views[i]["params"], changed = b, true
		}
	}

	if !changed {
		return raw
	}

	b, err := json.Marshal(views)
	if err != nil {
		return raw
	}

	return string(b)
}

func renamedList(name, group string, byGroup map[string]map[string]string) string {
	for g, names := range byGroup {
		if strings.EqualFold(g, group) {
			return renamedGroup(name, names, "")
		}
	}

	return name
}

// renameParam renames the values of a URL parameter, part by part: the page
// compares the parameters as they are.
func renameParam(params, key string, rename func(string) string) string {
	parts := strings.Split(params, "&")
	for i := range parts {
		value, ok := strings.CutPrefix(parts[i], logger.JoinStrings(key, "="))
		if !ok {
			continue
		}

		name, err := url.QueryUnescape(value)
		if err != nil {
			continue
		}

		if to := rename(name); to != name {
			parts[i] = logger.JoinStrings(key, "=", url.QueryEscape(to))
		}
	}

	return logger.JoinStringsSep(parts, "&")
}
