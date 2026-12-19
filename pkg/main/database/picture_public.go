package database

import (
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// PictureLike is a visitor's vote on a picture: a like (1) in the public
// library or a group gallery, a dislike (-1) in a group gallery.
type PictureLike struct {
	PictureID uint      `db:"picture_id"`
	Visitor   string    `db:"visitor"`
	CreatedAt time.Time `db:"created_at"`
	Value     int       `db:"value"`
}

// PictureComment is a visitor's comment on a picture in a public album.
type PictureComment struct {
	ID        uint      `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	PictureID uint      `db:"picture_id"`
	AlbumID   uint      `db:"album_id"`
	Name      string    `db:"name"`
	Text      string    `db:"text"`
	Visitor   string    `db:"visitor"`
}

// PicturePublicHidden is a picture an admin hid from the public pages.
type PicturePublicHidden struct {
	PictureID uint      `db:"picture_id"`
	CreatedAt time.Time `db:"created_at"`
	HiddenBy  string    `db:"hidden_by"`
}

// PictureVotes are a picture's likes and dislikes and the visitor's vote
// (1, -1 or 0).
func PictureVotes(id *uint, visitor *string) (int, int, int) {
	n := StructscanT[struct {
		Likes    int `db:"likes"`
		Dislikes int `db:"dislikes"`
	}](false, 1, "select count(*) filter (where value > 0) as likes, count(*) filter (where value < 0) as dislikes "+
		"from picture_likes where picture_id = ?", id)

	var vote int

	if visitor != nil && *visitor != "" {
		vote = Getdatarow[int](
			false,
			"select value from picture_likes where picture_id = ? and visitor = ?",
			id,
			visitor,
		)
	}

	if len(n) == 0 {
		return 0, 0, vote
	}

	return n[0].Likes, n[0].Dislikes, vote
}

// VotePicture sets the visitor's vote (1 like, -1 dislike); the same vote
// again takes it back. The vote it has now.
func VotePicture(id *uint, visitor *string, value *int) int {
	if Getdatarow[int](
		false,
		"select value from picture_likes where picture_id = ? and visitor = ?",
		id,
		visitor,
	) == *value {
		ExecN("delete from picture_likes where picture_id = ? and visitor = ?", id, visitor)

		return 0
	}

	ExecN("insert into picture_likes (picture_id, visitor, value) values (?, ?, ?) "+
		"on conflict (picture_id, visitor) do update set value = excluded.value, created_at = current_timestamp",
		id, visitor, value)

	return *value
}

const pictureCommentColumns = "id, created_at, picture_id, album_id, name, text, visitor"

// PictureCommentsOf are a picture's comments, oldest first.
func PictureCommentsOf(id *uint) []PictureComment {
	return StructscanT[PictureComment](
		false,
		0,
		"select "+pictureCommentColumns+" from picture_comments where picture_id = ? order by id",
		id,
	)
}

// SearchPictureComments are the newest comments whose name or text contain
// q ("" all), from offset on (for the moderation).
func SearchPictureComments(q *string, limit, offset *int) []PictureComment {
	like := logger.JoinStrings("%", *q, "%")

	return StructscanT[PictureComment](
		false,
		0,
		"select "+pictureCommentColumns+" from picture_comments where ? = '' or name like ? or text like ? order by id desc limit ? offset ?",
		q,
		&like,
		&like,
		limit,
		offset,
	)
}

// GetPictureComment returns one comment.
func GetPictureComment(id *uint) (*PictureComment, error) {
	return Structscan[PictureComment](
		"select "+pictureCommentColumns+" from picture_comments where id = ?",
		false,
		id,
	)
}

// AddPictureComment stores a comment.
func AddPictureComment(c *PictureComment) error {
	return ExecNErr(
		"insert into picture_comments (picture_id, album_id, name, text, visitor) values (?, ?, ?, ?, ?)",
		&c.PictureID,
		&c.AlbumID,
		&c.Name,
		&c.Text,
		&c.Visitor,
	)
}

// DeletePictureComment removes a comment.
func DeletePictureComment(id *uint) error {
	return ExecNErr("delete from picture_comments where id = ?", id)
}

// PicturePublicIsHidden reports whether an admin hid the picture from the
// public pages.
func PicturePublicIsHidden(id *uint) bool {
	return Getdatarow[bool](
		false,
		"select exists(select 1 from picture_public_hidden where picture_id = ?)",
		id,
	)
}

// SetPicturePublicHidden hides a picture from the public pages or shows it
// again.
func SetPicturePublicHidden(id *uint, hidden bool, by *string) error {
	if !hidden {
		return ExecNErr("delete from picture_public_hidden where picture_id = ?", id)
	}

	return ExecNErr(
		"insert or replace into picture_public_hidden (picture_id, hidden_by) values (?, ?)",
		id,
		by,
	)
}

// PictureVoteCount is a picture's likes and dislikes.
type PictureVoteCount struct {
	PictureID  uint   `db:"picture_id"`
	Location   string `db:"location"`
	MediaGroup string `db:"media_group"`
	Likes      int    `db:"likes"`
	Dislikes   int    `db:"dislikes"`
}

// TopVotedPictures are the pictures with the most likes (or, down, the
// most dislikes), at most limit.
func TopVotedPictures(down bool, limit *int) []PictureVoteCount {
	order := "likes > 0 order by likes desc, dislikes"
	if down {
		order = "dislikes > 0 order by dislikes desc, likes"
	}

	return StructscanT[PictureVoteCount](
		false,
		0,
		logger.JoinStrings(
			"select l.picture_id, coalesce(p.location, '') as location, coalesce(p.media_group, '') as media_group, ",
			"count(*) filter (where l.value > 0) as likes, count(*) filter (where l.value < 0) as dislikes ",
			"from picture_likes l left join pictures p on p.id = l.picture_id group by l.picture_id having ",
			order,
			", l.picture_id limit ?",
		),
		limit,
	)
}
