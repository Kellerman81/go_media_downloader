package database

import (
	"strconv"
	"time"
)

// PictureNote is a note of the photo diary: on a picture (Ref its id), a
// day (YYYY-MM-DD) or an album folder of a picture group.
type PictureNote struct {
	ID         uint      `db:"id"`
	CreatedAt  time.Time `db:"created_at"`
	UpdatedAt  time.Time `db:"updated_at"`
	MediaGroup string    `db:"media_group"`
	Kind       string    `db:"kind"`
	Ref        string    `db:"ref"`
	Username   string    `db:"username"`
	Text       string    `db:"text"`
}

// The kinds of notes.
const (
	NotePicture = "picture"
	NoteDay     = "day"
	NoteFolder  = "folder"
)

const pictureNoteColumns = "id, created_at, updated_at, media_group, kind, ref, username, text"

// PictureNotes are the notes on refs of a kind, oldest first.
func PictureNotes(group, kind string, refs ...string) []PictureNote {
	if len(refs) == 0 {
		return nil
	}

	args := make([]any, 0, len(refs)+2)
	args = append(args, group, kind)

	in := "?"
	for i := range refs {
		if i > 0 {
			in += ",?"
		}

		args = append(args, refs[i])
	}

	return StructscanT[PictureNote](
		false,
		0,
		"select "+pictureNoteColumns+" from picture_notes where media_group = ? collate nocase and kind = ? and ref in ("+in+
			") order by created_at, id",
		args...,
	)
}

// GetPictureNote returns one note.
func GetPictureNote(id uint) (*PictureNote, error) {
	return Structscan[PictureNote]("select "+pictureNoteColumns+" from picture_notes where id = ?", false, &id)
}

// AddPictureNote stores a new note and returns its id.
func AddPictureNote(group, kind, ref, user, text string) (uint, error) {
	id := Getdatarow[uint](
		false,
		"insert into picture_notes (media_group, kind, ref, username, text) values (?, ?, ?, ?, ?) returning id",
		group, kind, ref, user, text,
	)
	if id == 0 {
		return 0, errNoteNotStored
	}

	return id, nil
}

var errNoteNotStored = errorString("note not stored")

// UpdatePictureNote changes the text of a note.
func UpdatePictureNote(id uint, text string) error {
	return ExecNErr("update picture_notes set text = ?, updated_at = current_timestamp where id = ?", text, id)
}

// DeletePictureNote removes a note.
func DeletePictureNote(id uint) error {
	return ExecNErr("delete from picture_notes where id = ?", id)
}

// pictureNoteRef is a picture's id as the ref of its notes.
func pictureNoteRef(id uint) string { return strconv.FormatUint(uint64(id), 10) }

// SearchPictureNotes are the newest notes whose text or author contain q
// ("" all), from offset on (the admin's review of the notes).
func SearchPictureNotes(q string, limit, offset int) []PictureNote {
	like := "%" + q + "%"

	return StructscanT[PictureNote](false, 0,
		"select "+pictureNoteColumns+" from picture_notes where ? = '' or text like ? or username like ? order by id desc limit ? offset ?",
		q, &like, &like, limit, offset)
}
