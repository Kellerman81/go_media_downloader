package database

import (
	"strconv"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
	// Private: only its author sees it.
	Private bool `db:"private"`
}

// The kinds of notes. NoteDiaryHide isn't a note: its row (no text) keeps
// the picture Ref out of its author's photo diary.
const (
	NotePicture   = "picture"
	NoteDay       = "day"
	NoteFolder    = "folder"
	NoteDiaryHide = "diaryhide"
)

// NotePrivateSetting is the account setting ("1") that shows the account's
// notes to itself only, not to the others who see the pictures.
const NotePrivateSetting = "diary_private"

// NoteVisibleCond is the SQL condition that a note (table alias) is shown to
// viewer: its own, or one that isn't private, of an author whose notes
// aren't private.
func NoteVisibleCond(alias string, viewer *string) (string, []any) {
	return logger.JoinStrings(
		"(",
		alias,
		".username = ? collate nocase or (",
		alias,
		".private = 0 and ",
		alias,
		".username not in (select username from users "+"where json_valid(settings) and json_extract(settings, '$."+NotePrivateSetting+"') = '1')))",
	), []any{
		viewer,
	}
}

// SetDiaryHidden keeps a picture out of user's photo diary (hide) or
// shows it there again.
func SetDiaryHidden(group *string, picture uint, user *string, hide bool) error {
	ref := pictureNoteRef(picture)
	if err := ExecNErr(
		"delete from picture_notes where media_group = ? collate nocase and kind = ? and ref = ? and username = ? collate nocase",
		group,
		new(NoteDiaryHide),
		&ref,
		user,
	); err != nil || !hide {
		return err
	}

	_, err := AddPictureNote(group, new(NoteDiaryHide), &ref, user, new(""), new(false))

	return err
}

const pictureNoteColumns = "id, created_at, updated_at, media_group, kind, ref, username, text, private"

// PictureNotes are the notes on refs of a kind that viewer sees, oldest
// first.
func PictureNotes(viewer, group, kind *string, refs ...string) []PictureNote {
	if len(refs) == 0 {
		return nil
	}

	visible, args := NoteVisibleCond("n", viewer)

	args = append(args, group, kind)

	in := "?"
	for referenceIndex := range refs {
		if referenceIndex > 0 {
			in = logger.JoinStrings(in, ",?")
		}

		args = append(args, refs[referenceIndex])
	}

	return StructscanT[PictureNote](
		false,
		0,
		logger.JoinStrings(
			"select ",
			pictureNoteColumns,
			" from picture_notes n where ",
			visible,
			" and media_group = ? collate nocase and kind = ? and ref in (",
			in,
			") order by created_at, id",
		),
		args...,
	)
}

// GetPictureNote returns one note.
func GetPictureNote(id *uint) (*PictureNote, error) {
	return Structscan[PictureNote](
		"select "+pictureNoteColumns+" from picture_notes where id = ?",
		false,
		id,
	)
}

// AddPictureNote stores a new note and returns its id.
func AddPictureNote(group, kind, ref, user, text *string, private *bool) (uint, error) {
	id := Getdatarow[uint](
		false,
		"insert into picture_notes (media_group, kind, ref, username, text, private) values (?, ?, ?, ?, ?, ?) returning id",
		group,
		kind,
		ref,
		user,
		text,
		private,
	)
	if id == 0 {
		return 0, errNoteNotStored
	}

	return id, nil
}

var errNoteNotStored = errorString("note not stored")

// UpdatePictureNote changes the text of a note and whether it is private.
func UpdatePictureNote(id *uint, text *string, private *bool) error {
	return ExecNErr(
		"update picture_notes set text = ?, private = ?, updated_at = current_timestamp where id = ?",
		text,
		private,
		id,
	)
}

// DeletePictureNote removes a note.
func DeletePictureNote(id *uint) error {
	return ExecNErr("delete from picture_notes where id = ?", id)
}

// pictureNoteRef is a picture's id as the ref of its notes.
func pictureNoteRef(id uint) string { return strconv.FormatUint(uint64(id), 10) }

// SearchPictureNotes are the newest notes whose text or author contain q
// ("" all), from offset on (the admin's review of the notes). Notes viewer
// may not read come without their text, marked private; q doesn't find them
// by it.
func SearchPictureNotes(viewer, q *string, limit, offset *int) []PictureNote {
	like := logger.JoinStrings("%", *q, "%")
	visible, viewerArgs := NoteVisibleCond("n", viewer)

	args := make([]any, 0, 3*len(viewerArgs)+5)

	args = append(args, viewerArgs...)
	args = append(args, viewerArgs...)
	args = append(args, q, &like)
	args = append(args, viewerArgs...)
	args = append(args, &like, limit, offset)

	return StructscanT[PictureNote](
		false,
		0,
		logger.JoinStrings(
			"select id, created_at, updated_at, media_group, kind, ref, username, case when ",
			visible,
			" then text else '' end as text, case when ",
			visible,
			" then private else 1 end as private from picture_notes n where kind != '"+NoteDiaryHide+
				"' and (? = '' or username like ? or (",
			visible,
			" and text like ?)) order by id desc limit ? offset ?",
		),
		args...,
	)
}
