package utils

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// List review: a media list without add_found isn't imported by itself;
// the List Review page shows what its source holds (ListReview) and adds
// the entries one by one (AddListReviewItem), each through the list import
// itself, so its checks (already in a list of the group, ignored lists,
// ...) apply.

// ListReviewItem is an entry of a list's source.
type ListReviewItem struct {
	Kind   string // movie, series, book, audiobook, album, comic
	Title  string
	Sub    string // author, artist, network, ...
	Year   int
	ImdbID string
	TvdbID int
	DbID   uint // the metadata row, if there is one (cover)
	Have   int  // 1 in a list of the group, 0 not, -1 not known
	Entry  string
}

var errNoSuchList = errors.New("no such list")

// reviewList is the media group's list listid.
func reviewList(cfgp *config.MediaTypeConfig, listid int) (*config.MediaListsConfig, error) {
	if cfgp == nil || listid < 0 || listid >= len(cfgp.Lists) || cfgp.Lists[listid].CfgList == nil {
		return nil, errNoSuchList
	}

	return &cfgp.Lists[listid], nil
}

// groupListArgs are "listname in (...)" for the group's lists.
func groupListArgs(cfgp *config.MediaTypeConfig) (string, []any) {
	if len(cfgp.Lists) == 0 {
		return "0 = 1", nil
	}

	args := make([]any, 0, len(cfgp.Lists))
	for listIndex := range cfgp.Lists {
		args = append(args, cfgp.Lists[listIndex].Name)
	}

	return logger.JoinStrings(
		"listname COLLATE NOCASE IN (?",
		strings.Repeat(", ?", len(args)-1),
		")",
	), args
}

type reviewRow struct {
	ID    uint   `db:"id"`
	Title string `db:"title"`
	Sub   string `db:"sub"`
	Year  int    `db:"year"`
	Have  bool   `db:"have"`
}

// ListReview fetches the source of the group's list listid.
func ListReview(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	listid int,
) ([]ListReviewItem, error) {
	list, err := reviewList(cfgp, listid)
	if err != nil {
		return nil, err
	}

	// AddAll: everything the source holds, also what the list already has
	// or its filters would skip.
	feed, err := Feeds(ctx, cfgp, list, true)
	if feed != nil {
		// IRC announce lines stay for the import.
		defer func() {
			feed.requeueIRC(false)
			plfeeds.Put(feed)
		}()
	}

	if err != nil {
		return nil, err
	}

	in, inArgs := groupListArgs(cfgp)

	var out []ListReviewItem

	seen := make(map[string]bool)

	imdbs := feed.Movies
	for imdbIndex := range imdbs {
		imdb := imdbs[imdbIndex]
		if imdb == "" || seen[imdb] {
			continue
		}

		seen[imdb] = true

		entry, err := json.Marshal(imdb)
		if err != nil {
			continue
		}

		it := ListReviewItem{Kind: "movie", ImdbID: imdb, Entry: string(entry), Title: imdb}

		row, _ := database.Structscan[reviewRow](
			logger.JoinStrings(
				"SELECT id, title, '' AS sub, COALESCE(year, 0) AS year, ",
				"EXISTS (SELECT 1 FROM movies WHERE dbmovie_id = dbmovies.id AND ",
				in,
				") AS have FROM dbmovies WHERE imdb_id = ?",
			),
			false,
			append(inArgs, imdb)...)

		switch {
		case row != nil && row.ID != 0:
			it.DbID, it.Title, it.Year, it.Have = row.ID, row.Title, row.Year, map[bool]int{true: 1, false: 0}[row.Have]
		case database.Getdb(true) != nil:
			if t, _ := database.Structscan[reviewRow](
				"SELECT 0 AS id, primary_title AS title, '' AS sub, COALESCE(start_year, 0) AS year, 0 AS have "+
					"FROM imdb_titles WHERE tconst = ?",
				true,
				&imdb,
			); t != nil &&
				t.Title != "" {
				it.Title, it.Year = t.Title, t.Year
			}
		}

		out = append(out, it)
	}

	items := feed.Series
	for itemIndex := range items {
		s := items[itemIndex]

		entry, err := json.Marshal(s)
		if err != nil {
			continue
		}

		it := ListReviewItem{
			Kind:   "series",
			Title:  s.Name,
			TvdbID: s.TvdbID,
			Entry:  string(entry),
			Have:   -1,
		}

		if s.TvdbID != 0 {
			it.Have = 0

			row, _ := database.Structscan[reviewRow](
				logger.JoinStrings(
					"SELECT id, seriename AS title, COALESCE(network, '') AS sub, ",
					"CAST(COALESCE(substr(firstaired, 1, 4), '0') AS INTEGER) AS year, ",
					"EXISTS (SELECT 1 FROM series WHERE dbserie_id = dbseries.id AND ",
					in,
					") AS have FROM dbseries WHERE thetvdb_id = ?",
				),
				false,
				append(inArgs, s.TvdbID)...)
			if row != nil && row.ID != 0 {
				it.DbID, it.Sub, it.Year, it.Have = row.ID, row.Sub, row.Year, map[bool]int{true: 1, false: 0}[row.Have]
				if it.Title == "" {
					it.Title = row.Title
				}
			}
		}

		out = append(out, it)
	}

	for kind, entries := range map[string][]config.ManualConfig{"book": feed.Books, "audiobook": feed.Audiobooks, "album": feed.Albums} {
		for entryIndex := range entries {
			m := entries[entryIndex]

			entry, err := json.Marshal(m)
			if err != nil {
				continue
			}

			sub := m.AuthorName

			if kind == "album" {
				sub = m.ArtistName
			}

			out = append(
				out,
				ListReviewItem{Kind: kind, Title: m.Name, Sub: sub, Entry: string(entry), Have: -1},
			)
		}
	}

	values := feed.Comics
	for valueIndex := range values {
		w := values[valueIndex]

		entry, err := json.Marshal(w)
		if err != nil {
			continue
		}

		out = append(out, ListReviewItem{
			Kind:  "comic",
			Title: w.Series.Name,
			Sub:   w.Series.Publisher,
			Year:  w.Series.Year,
			Entry: string(entry),
			Have:  -1,
		})
	}

	return out, nil
}

// AddListReviewItem imports one entry (ListReviewItem.Entry) of the
// group's list listid.
func AddListReviewItem(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	listid int,
	kind, entry string,
) error {
	list, err := reviewList(cfgp, listid)
	if err != nil {
		return err
	}

	feed := plfeeds.Get()
	defer plfeeds.Put(feed)

	feed.AddAll = true // asked for by hand

	switch kind {
	case "movie":
		var imdb string

		if err := json.Unmarshal([]byte(entry), &imdb); err != nil || imdb == "" {
			return errors.New("bad entry")
		}

		feed.Movies = append(feed.Movies, imdb)

	case "series", "book", "audiobook", "album":
		var m config.ManualConfig

		if err := json.Unmarshal([]byte(entry), &m); err != nil {
			return errors.New("bad entry")
		}

		target := map[string]*[]config.ManualConfig{
			"series": &feed.Series, "book": &feed.Books, "audiobook": &feed.Audiobooks, "album": &feed.Albums,
		}[kind]

		*target = append(*target, m)

	case "comic":
		var w importfeed.ComicWant

		if err := json.Unmarshal([]byte(entry), &w); err != nil {
			return errors.New("bad entry")
		}

		feed.Comics = append(feed.Comics, w)

	default:
		return errors.New("bad entry")
	}

	return importFeedEntries(ctx, cfgp, list, listid, feed)
}
