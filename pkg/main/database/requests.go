package database

import (
	"errors"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// MediaRequest is media a requestinguser asked for (media_requests). It
// waits with its Add Media call (AddRoute, AddForm) until an admin
// approves it; the approval runs the call and sets EntryID. Requests from
// before migration 57 have their entry already (held back by dont_search)
// and no AddForm.
type MediaRequest struct {
	ID         uint   `db:"id"`
	Username   string `db:"username"`
	Kind       string `db:"kind"` // movie, series, album, audiobook, book, comic
	EntryID    uint   `db:"entry_id"`
	Listname   string `db:"listname"`
	Title      string `db:"title"`
	Year       int    `db:"year"`
	ExternalID string `db:"external_id"` // source:id, e.g. tmdb:603
	AddRoute   string `db:"add_route"`
	AddForm    string `db:"add_form"` // the call's form, URL encoded
	CreatedAt  string `db:"created_at"`
	Status     string `db:"status"` // open, approved (waits for its media)
}

// Pending reports whether the request's entry is still to be created.
func (r *MediaRequest) Pending() bool { return r.EntryID == 0 && r.AddForm != "" }

const requestColumns = "id, username, kind, entry_id, listname, title, year, external_id, add_route, add_form, "

// RequestKinds maps a request kind to its list entry table.
var RequestKinds = map[string]string{
	"movie":     "movies",
	"series":    "series",
	"album":     "albums",
	"audiobook": "audiobooks",
	"book":      "books",
	"comic":     "comics",
}

// requestDBColumns is each list entry table's column of its metadata row.
var requestDBColumns = map[string]string{
	"movies":     "dbmovie_id",
	"series":     "dbserie_id",
	"albums":     "dbalbum_id",
	"audiobooks": "dbaudiobook_id",
	"books":      "dbbook_id",
	"comics":     "dbcomic_id",
}

// ErrRequestDuplicate: the target list already has the requested title.
var ErrRequestDuplicate = errors.New("the list already has this title")

// ErrRequestOpen: the title is requested already and waits for an admin.
var ErrRequestOpen = errors.New("this title is requested already")

// RequestEntryQuality is the quality profile of a request's list entry.
func RequestEntryQuality(r *MediaRequest) string {
	table, ok := RequestKinds[r.Kind]
	if !ok {
		return ""
	}

	return Getdatarow[string](
		false,
		logger.JoinStrings("select coalesce(quality_profile, '') from ", table, " where id = ?"),
		&r.EntryID,
	)
}

// GetMediaRequests returns the open requests, oldest first.
func GetMediaRequests() []MediaRequest {
	return StructscanT[MediaRequest](
		false,
		0,
		"select "+requestColumns+"created_at, status from media_requests where status = 'open' order by id",
	)
}

// UserMediaRequests are the requests of an account still open or waiting
// for their media, newest first.
func UserMediaRequests(username *string) []MediaRequest {
	return StructscanT[MediaRequest](
		false,
		8,
		"select "+requestColumns+
			"strftime('%Y-%m-%d %H:%M', created_at) as created_at, status from media_requests "+
			"where username = ? collate nocase order by id desc limit 200",
		username,
	)
}

// GetMediaRequest returns one request.
func GetMediaRequest(id *uint) (*MediaRequest, error) {
	return Structscan[MediaRequest](
		"select "+requestColumns+"created_at, status from media_requests where id = ?",
		false,
		id,
	)
}

// CountMediaRequests is the number of open requests.
func CountMediaRequests() uint {
	return Getdatarow[uint](false, "select count() from media_requests where status = 'open'")
}

// AddMediaRequest records a request; one for the same title (kind and
// external id) still open is ErrRequestOpen.
func AddMediaRequest(r *MediaRequest) error {
	if _, ok := RequestKinds[r.Kind]; !ok {
		return ErrUserInvalid
	}

	if r.ExternalID != "" && Getdatarow[bool](
		false,
		"select exists(select 1 from media_requests where status = 'open' and kind = ? and external_id = ?)",
		&r.Kind,
		&r.ExternalID,
	) {
		return ErrRequestOpen
	}

	id, err := ExecNid(
		"insert into media_requests (username, kind, entry_id, listname, title, year, external_id, add_route, add_form) "+
			"values (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		&r.Username,
		&r.Kind,
		&r.EntryID,
		&r.Listname,
		&r.Title,
		&r.Year,
		&r.ExternalID,
		&r.AddRoute,
		&r.AddForm,
	)
	if err == nil {
		r.ID = uint(id) //nolint:gosec // row ids are positive
	}

	return err
}

// SetRequestEntry links a request to the entry its approval created.
func SetRequestEntry(r *MediaRequest, entryID *uint, listname *string) error {
	if err := ExecNErr(
		"update media_requests set entry_id = ?, listname = ? where id = ?",
		entryID,
		listname,
		&r.ID,
	); err != nil {
		return err
	}

	r.EntryID, r.Listname = *entryID, *listname

	return nil
}

// ApproveMediaRequest lets the entry be searched; the request waits for
// its media (status approved).
// listname and quality ("" keeps the entry's) move it to another list or
// quality profile first; a series' episodes get the quality too.
func ApproveMediaRequest(r *MediaRequest, listname, quality *string) error {
	table, ok := RequestKinds[r.Kind]
	if !ok {
		return ErrUserInvalid
	}

	if listname != nil && *listname != "" {
		col := requestDBColumns[table]
		if Getdatarow[bool](
			false,
			logger.JoinStrings(
				"select exists(select 1 from ",
				table,
				" where ",
				col,
				" = (select ",
				col,
				" from ",
				table,
				" where id = ?) and listname = ? collate nocase and id <> ?)",
			),
			&r.EntryID,
			listname,
			&r.EntryID,
		) {
			return ErrRequestDuplicate
		}

		if err := ExecNErr(
			logger.JoinStrings("update ", table, " set listname = ? where id = ?"),
			listname,
			&r.EntryID,
		); err != nil {
			return err
		}
	}

	if quality != nil && *quality != "" {
		if err := ExecNErr(
			logger.JoinStrings("update ", table, " set quality_profile = ? where id = ?"),
			quality,
			&r.EntryID,
		); err != nil {
			return err
		}

		if r.Kind == "series" {
			if err := ExecNErr(
				"update serie_episodes set quality_profile = ? where serie_id = ?",
				quality,
				&r.EntryID,
			); err != nil {
				return err
			}
		}
	}

	if err := ExecNErr(
		logger.JoinStrings("update ", table, " set dont_search = 0 where id = ?"),
		&r.EntryID,
	); err != nil {
		return err
	}

	// Kept until its media arrives, to tell the account (TakeApprovedRequests).
	return ExecNErr("update media_requests set status = 'approved' where id = ?", &r.ID)
}

// CloseMediaRequest removes a request (approved, rejected, or its entry is
// gone).
func CloseMediaRequest(id *uint) error {
	return ExecNErr("delete from media_requests where id = ?", id)
}

// NewEntryIDs returns the ids of kind's list entries in listname created
// after afterID.
func NewEntryIDs(kind string, afterID *uint, listname *string) []uint {
	table, ok := RequestKinds[kind]
	if !ok {
		return nil
	}

	return GetrowsN[uint](
		false,
		10,
		logger.JoinStrings("select id from ", table, " where id > ? and listname = ? collate nocase order by id"),
		afterID,
		listname,
	)
}

// MaxEntryID is the highest list entry id of kind (0 for none).
func MaxEntryID(kind string) uint {
	table, ok := RequestKinds[kind]
	if !ok {
		return 0
	}

	return Getdatarow[uint](false, logger.JoinStrings("select coalesce(max(id), 0) from ", table))
}
