package database

import "time"

// PictureAlbum is an album of a picture group: a saved filter (Filter, the
// grid's URL parameters) or pictures chosen by hand (Filter "").
type PictureAlbum struct {
	ID          uint      `db:"id"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
	MediaGroup  string    `db:"media_group"`
	Username    string    `db:"username"`
	Name        string    `db:"name"`
	Description string    `db:"description"`
	Filter      string    `db:"filter"`
	CoverID     uint      `db:"cover_id"`
	Visibility  string    `db:"visibility"`
}

// PictureAlbumItem is a picture chosen into an album.
type PictureAlbumItem struct {
	AlbumID   uint      `db:"album_id"`
	PictureID uint      `db:"picture_id"`
	CreatedAt time.Time `db:"created_at"`
}

// The visibilities of an album.
const (
	AlbumPrivate = "private" // the owner
	AlbumGroup   = "group"   // every account that sees the group
	AlbumPublic  = "public"  // also everyone without an account (photo_public)
)

const pictureAlbumColumns = "id, created_at, updated_at, media_group, username, name, description, filter, cover_id, visibility"

// PictureAlbums are the albums of a group the account sees (its own and
// the group's; all for an admin), by name.
func PictureAlbums(group, user *string, admin *bool) []PictureAlbum {
	return StructscanT[PictureAlbum](
		false,
		0,
		"select "+pictureAlbumColumns+" from picture_albums where media_group = ? collate nocase and (? or username = ? or visibility in ('group', 'public')) "+
			"order by name collate nocase, id",
		group,
		admin,
		user,
	)
}

// PublicPictureAlbums are the albums every visitor sees (photo_public).
func PublicPictureAlbums() []PictureAlbum {
	return StructscanT[PictureAlbum](
		false,
		0,
		"select "+pictureAlbumColumns+" from picture_albums where visibility = 'public' order by name collate nocase, id",
	)
}

// GetPictureAlbum returns one album.
func GetPictureAlbum(id *uint) (*PictureAlbum, error) {
	return Structscan[PictureAlbum](
		"select "+pictureAlbumColumns+" from picture_albums where id = ?",
		false,
		id,
	)
}

// AddPictureAlbum stores a new album and returns its id.
func AddPictureAlbum(a *PictureAlbum) (uint, error) {
	id := Getdatarow[uint](
		false,
		"insert into picture_albums (media_group, username, name, description, filter, cover_id, visibility) values (?, ?, ?, ?, ?, ?, ?) returning id",
		&a.MediaGroup,
		&a.Username,
		&a.Name,
		&a.Description,
		&a.Filter,
		&a.CoverID,
		&a.Visibility,
	)
	if id == 0 {
		return 0, errAlbumNotStored
	}

	return id, nil
}

var errAlbumNotStored = errorString("album not stored")

// UpdatePictureAlbum stores an album's name, description, visibility and
// cover.
func UpdatePictureAlbum(a *PictureAlbum) error {
	return ExecNErr(
		"update picture_albums set name = ?, description = ?, visibility = ?, cover_id = ?, updated_at = current_timestamp where id = ?",
		&a.Name,
		&a.Description,
		&a.Visibility,
		&a.CoverID,
		&a.ID,
	)
}

// DeletePictureAlbum removes an album (not its pictures).
func DeletePictureAlbum(id *uint) error {
	if err := ExecNErr("delete from picture_album_items where album_id = ?", id); err != nil {
		return err
	}

	return ExecNErr("delete from picture_albums where id = ?", id)
}

// AddPictureAlbumItems puts pictures into an album (once each).
func AddPictureAlbumItems(album *uint, ids []uint) {
	for idIndex := range ids {
		ExecN(
			"insert or ignore into picture_album_items (album_id, picture_id) values (?, ?)",
			album,
			&ids[idIndex],
		)
	}
}

// RemovePictureAlbumItems takes pictures out of an album.
func RemovePictureAlbumItems(album *uint, ids []uint) {
	for idIndex := range ids {
		ExecN(
			"delete from picture_album_items where album_id = ? and picture_id = ?",
			album,
			&ids[idIndex],
		)
	}
}
