package api

import (
	"encoding/json"
	"hash/crc32"
	"net/url"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Smart playlists are the account's saved views of the Library (a search
// and filters under a name, kept in its settings by the page): the apps
// show each as a playlist of what the view finds now.

// smartMax caps the entries of a smart playlist.
const smartMax = 500

// savedView is a saved view of the Library page. A shared one is offered
// to the other accounts that see its media group, named with its owner.
type savedView struct {
	Name   string `json:"name"`
	Params string `json:"params"`
	Shared bool   `json:"shared,omitempty"`
	Owner  string `json:"-"`
}

// accountViews returns the saved views kept in an account's settings.
func accountViews(settingsJSON string) []savedView {
	var settings map[string]any

	if json.Unmarshal([]byte(settingsJSON), &settings) != nil {
		return nil
	}

	raw, _ := settings["lib-saved-views"].(string)

	var views []savedView

	if json.Unmarshal([]byte(raw), &views) != nil {
		return nil
	}

	return views
}

// viewGroup is the media group a saved view shows.
func viewGroup(v *savedView) string {
	params, err := url.ParseQuery(v.Params)
	if err != nil {
		return ""
	}

	return params.Get("group")
}

// savedViews returns the account's saved views, then the ones other
// accounts share of the media groups it sees.
func savedViews(acc *userAccess) []savedView {
	user := accName(acc)
	views := accountViews(database.GetUserSettings(&user))

	return append(views, sharedViews(acc)...)
}

// sharedViews returns the views other accounts share of the media groups
// the account sees, as "name (owner)".
func sharedViews(acc *userAccess) []savedView {
	var out []savedView

	settings := sharingSettings(acc)
	for i := range settings {
		views := accountViews(settings[i].Settings)

		for viewIndex := range views {
			v := views[viewIndex]
			if !v.Shared || !acc.AllowsGroup(viewGroup(&v)) {
				continue
			}

			v.Owner = settings[i].Username
			v.Name = logger.JoinStrings(v.Name, " (", v.Owner, ")")
			out = append(out, v)
		}
	}

	return out
}

// sharingSettings are the names and settings of the other accounts that
// share something in them.
func sharingSettings(acc *userAccess) []database.User {
	user := accName(acc)

	return database.StructscanT[database.User](
		false,
		0,
		"select username, settings from users where username <> ? collate nocase and settings like '%shared%'",
		&user,
	)
}

// sharedViewsJSON is the views others share, for the Library page.
func sharedViewsJSON(views []savedView) string {
	type shared struct {
		Name   string `json:"name"`
		Owner  string `json:"owner"`
		Params string `json:"params"`
	}

	out := make([]shared, 0, len(views))
	for viewIndex := range views {
		v := views[viewIndex]

		out = append(
			out,
			shared{
				Name:   strings.TrimSuffix(v.Name, logger.JoinStrings(" (", v.Owner, ")")),
				Owner:  v.Owner,
				Params: v.Params,
			},
		)
	}

	b, err := json.Marshal(out)
	if err != nil {
		return "[]"
	}

	return string(b)
}

// smartID is a saved view's ID: a hash of its media group and name, which
// names the owner of another account's view (each group has its own views,
// two may have the same name).
func smartID(v *savedView) uint64 {
	return uint64(crc32.ChecksumIEEE([]byte(logger.JoinStrings(viewGroup(v), "/", v.Name))))
}

// smartView returns the saved view with the ID the account sees.
func smartView(acc *userAccess, id uint64) (*savedView, bool) {
	items := savedViews(acc)
	for itemIndex := range items {
		v := items[itemIndex]
		if smartID(&v) == id {
			return &v, true
		}
	}

	return nil, false
}

// smartEntries returns what a saved view finds for the account, at most
// smartMax: the item kind (movies, series, albums, audiobooks; episodes for
// the episode view) and the IDs in the view's order; for the artist view
// the albums of the artists it finds. Book groups give nothing.
func smartEntries(acc *userAccess, lang string, v *savedView) (byte, []any) {
	params, err := url.ParseQuery(v.Params)
	if err != nil {
		return 0, nil
	}

	q := libQueryOf(params, acc, lang)

	q.Page, q.Size = 1, smartMax

	g := libGroupByName(q.Group)
	if q.Group == "" || g == nil {
		return 0, nil
	}

	if q.View == "artists" && g.Kind.Type == "album" {
		cond, args := "", make([]any, 0, 1)
		if q.Search != "" {
			cond, args = " AND x.artist LIKE ?", append(args, logger.JoinStrings("%", q.Search, "%"))
		}

		rows, _ := jfRows(jfKinds[jfAlbum], jfQuery{
			Groups:  []libGroup{*g},
			Cond:    cond,
			Args:    args,
			Order:   "x.artist COLLATE NOCASE, x.year, x.name COLLATE NOCASE",
			Limit:   smartMax,
			NoTotal: true,
		})

		ids := make([]any, 0, len(rows))
		for rowIndex := range rows {
			ids = append(ids, rows[rowIndex].ID)
		}

		return jfAlbum, ids
	}

	if q.View == "episodes" && g.Kind.Type == "series" {
		rows, _ := libraryEpisodeRows(g, q)

		ids := make([]any, 0, len(rows))
		for rowIndex := range rows {
			ids = append(ids, uint64(rows[rowIndex].ID))
		}

		return jfEpisode, ids
	}

	code := map[string]byte{"movie": jfMovie, "series": jfSeries, "album": jfAlbum, "audiobook": jfBook}[g.Kind.Type]
	if code == 0 {
		return 0, nil
	}

	rows, _ := libraryRows(g, q)

	ids := make([]any, 0, len(rows))
	for rowIndex2 := range rows {
		ids = append(ids, uint64(rows[rowIndex2].ID))
	}

	return code, ids
}

// smartRows loads the rows of a saved view's entries in its order (only
// those with files: the apps play them).
func smartRows(acc *userAccess, lang string, v *savedView) (byte, []jfRow) {
	code, ids := smartEntries(acc, lang, v)
	if code == 0 || len(ids) == 0 {
		return code, nil
	}

	rows, _ := jfRows(
		jfKinds[code],
		jfQuery{
			Groups:  groupsOf(acc),
			Cond:    logger.JoinStrings(" AND x.id IN (?", strings.Repeat(", ?", len(ids)-1), ")"),
			Args:    ids,
			NoTotal: true,
		},
	)

	byID := make(map[uint64]jfRow, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]

		byID[r.ID] = r
	}

	out := make([]jfRow, 0, len(rows))

	for idIndex := range ids {
		if r, ok := byID[ids[idIndex].(uint64)]; ok {
			out = append(out, r)
		}
	}

	return code, out
}

// smartAlbums returns the albums a saved view of music plays, as many as
// give libPlayAllMax songs; false for views of other media.
func smartAlbums(acc *userAccess, lang string, v *savedView) ([]jfRow, bool) {
	if g := libGroupByName(viewGroup(v)); g == nil || g.Kind.Type != "album" {
		return nil, false
	}

	code, rows := smartRows(acc, lang, v)
	if code != jfAlbum {
		return nil, false
	}

	songs := 0

	for rowIndex := range rows {
		if songs >= libPlayAllMax {
			return rows[:rowIndex], true
		}

		songs += rows[rowIndex].Children
	}

	return rows, true
}

// smartTotals are the songs of albums and their duration in seconds.
func smartTotals(albums []jfRow) (int, float64) {
	songs, seconds := 0, 0.0

	for albumIndex := range albums {
		songs += albums[albumIndex].Children
		seconds += albums[albumIndex].Runtime
	}

	return songs, seconds
}

// smartSongs returns the songs of albums, album by album.
func smartSongs(acc *userAccess, albums []jfRow) []jfRow {
	if len(albums) == 0 {
		return nil
	}

	ids := make([]any, 0, len(albums))
	for albumIndex := range albums {
		ids = append(ids, albums[albumIndex].ID)
	}

	rows, _ := jfRows(jfKinds[jfTrack], jfQuery{
		Groups: groupsOf(acc, "album"),
		Cond: logger.JoinStrings(
			" AND x.parent_id IN (?", strings.Repeat(", ?", len(ids)-1), ")",
		),
		Args:    ids,
		Order:   subTrackOrder,
		NoTotal: true,
	})

	order := make(map[uint64]int, len(albums))
	for albumIndex := range albums {
		order[albums[albumIndex].ID] = albumIndex
	}

	slices.SortStableFunc(rows, func(a, b jfRow) int {
		return order[a.ParentID] - order[b.ParentID]
	})

	return rows
}
