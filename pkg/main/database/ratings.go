package database

import (
	"errors"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// An account's own ratings, 1 to 5 stars, of metadata rows (ratings): the
// Library shows and sets them, the suggestions weigh by them.

// RatingKinds are the kinds a rating can be of, with their metadata table
// ("" for person: the TMDB person id of media_cast).
var RatingKinds = map[string]string{
	"movie":     "dbmovies",
	"series":    "dbseries",
	"episode":   "dbserie_episodes",
	"album":     "dbalbums",
	"track":     "dbtracks",
	"artist":    "dbartists",
	"audiobook": "dbaudiobooks",
	"book":      "dbbooks",
	"author":    "dbauthors",
	"comic":     "dbcomics",
	"person":    "",
}

// MaxRating is the most stars a rating has.
const MaxRating = 5

var ErrRatingInvalid = errors.New("unknown rating kind or a rating outside 0-5")

// RatingRow is a ratings row as the admin database browser shows it.
type RatingRow struct {
	ID        uint      `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
	Username  string    `db:"username"`
	Kind      string    `db:"kind"`
	ItemID    uint      `db:"item_id"`
	Rating    int       `db:"rating"`
}

// SetRating saves an account's rating of an item; 0 removes it.
func SetRating(username, kind *string, itemID *uint, rating *int) error {
	if _, ok := RatingKinds[*kind]; !ok || username == nil || *username == "" || itemID == nil ||
		*itemID == 0 ||
		rating == nil ||
		*rating < 0 ||
		*rating > MaxRating {
		return ErrRatingInvalid
	}

	if *rating == 0 {
		return ExecNErr(
			"DELETE FROM ratings WHERE username = ? AND kind = ? AND item_id = ?",
			username, kind, itemID,
		)
	}

	return ExecNErr(
		`INSERT INTO ratings (username, kind, item_id, rating) VALUES (?, ?, ?, ?)
		ON CONFLICT (username, kind, item_id) DO UPDATE SET rating = excluded.rating`,
		username, kind, itemID, rating,
	)
}

// TrackRating is an account's rating of an album's track, by its place and
// title: kept while the album's tracks are replaced.
type TrackRating struct {
	Username string `db:"username"`
	Title    string `db:"title"`
	Disc     int    `db:"disc_number"`
	Track    int    `db:"track_number"`
	Rating   int    `db:"rating"`
}

// AlbumTrackRatings are all accounts' ratings of an album's tracks (the
// ratings go when the tracks are deleted).
func AlbumTrackRatings(albumID *uint) []TrackRating {
	return StructscanT[TrackRating](
		false,
		0,
		"SELECT r.username, COALESCE(t.title, '') AS title, COALESCE(t.disc_number, 0) AS disc_number, "+
			"COALESCE(t.track_number, 0) AS track_number, r.rating FROM dbtracks t "+
			"INNER JOIN ratings r ON r.kind = 'track' AND r.item_id = t.id WHERE t.dbalbum_id = ?",
		albumID,
	)
}

// RestoreTrackRatings gives the album's new tracks the ratings of the old
// ones with the same title.
func RestoreTrackRatings(albumID *uint, ratings []TrackRating) {
	for i := range ratings {
		r := &ratings[i]

		id := Getdatarow[uint](
			false,
			"SELECT id FROM dbtracks WHERE dbalbum_id = ? AND title = ? COLLATE NOCASE "+
				"ORDER BY CASE WHEN disc_number = ? AND track_number = ? THEN 0 ELSE 1 END, id LIMIT 1",
			albumID, &r.Title, &r.Disc, &r.Track,
		)
		if id == 0 || r.Title == "" {
			continue
		}

		if err := SetRating(&r.Username, new("track"), &id, &r.Rating); err != nil {
			logger.Logtype("error", 0).Err(err).Uint("track", id).Msg("Ratings: keep a track's rating")
		}
	}
}

// RatingOf is an account's rating of an item (0: not rated).
func RatingOf(username, kind *string, itemID *uint) int {
	if username == nil || *username == "" {
		return 0
	}

	return Getdatarow[int](
		false,
		"SELECT rating FROM ratings WHERE username = ? AND kind = ? AND item_id = ?",
		username, kind, itemID,
	)
}

// RatingsOf is an account's ratings of a kind, by item id.
func RatingsOf(username, kind *string) map[uint]int {
	out := make(map[uint]int)
	if username == nil || *username == "" {
		return out
	}

	items := StructscanT[struct {
		ItemID uint `db:"item_id"`
		Rating int  `db:"rating"`
	}](false, 0, "SELECT item_id, rating FROM ratings WHERE username = ? AND kind = ?", username, kind)
	for itemIndex := range items {
		r := items[itemIndex]

		out[r.ItemID] = r.Rating
	}

	return out
}

// AverageRatings is every account's average rating of the items of a
// kind, by item id (the suggestions of titles to add).
func AverageRatings(kind *string) map[uint]float64 {
	out := make(map[uint]float64)
	items := StructscanT[struct {
		ItemID uint    `db:"item_id"`
		Rating float64 `db:"rating"`
	}](false, 0, "SELECT item_id, AVG(rating) AS rating FROM ratings WHERE kind = ? GROUP BY item_id", kind)

	for itemIndex := range items {
		r := items[itemIndex]

		out[r.ItemID] = r.Rating
	}

	return out
}
