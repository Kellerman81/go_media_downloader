package database

import (
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ShareLink is a time-limited download link of a library entry.
type ShareLink struct {
	ID           uint   `db:"id"`
	CreatedAt    string `db:"created_at"`
	Token        string `db:"token"`
	Kind         string `db:"kind"` // library type: movie, series, album, audiobook, book
	EntryID      uint   `db:"entry_id"`
	Title        string `db:"title"`
	PasswordHash string `db:"password_hash"`
	ExpiresAt    string `db:"expires_at"` // UTC, ShareTimeFormat
	CreatedBy    string `db:"created_by"`
	Downloads    uint   `db:"downloads"`
	LastDownload string `db:"last_download"`
	Plays        uint   `db:"plays"`
	LastPlay     string `db:"last_play"`
	// Selection is what a link of kind "pictures" shows (JSON).
	Selection string `db:"selection"`
}

// ShareTimeFormat is how share_links store times (UTC, like current_timestamp).
const ShareTimeFormat = "2006-01-02 15:04:05"

const shareColumns = "id, created_at, token, kind, entry_id, title, password_hash, expires_at, created_by, downloads, " +
	"COALESCE(last_download, '') AS last_download, selection, plays, COALESCE(last_play, '') AS last_play"

// Expires is the link's expiry; the zero time for an unreadable one. The
// driver reads datetime columns back as RFC 3339.
func (s *ShareLink) Expires() time.Time {
	if t, err := time.Parse(time.RFC3339, s.ExpiresAt); err == nil {
		return t
	}

	t, _ := time.ParseInLocation(ShareTimeFormat, s.ExpiresAt, time.UTC)

	return t
}

// AddShareLink stores a new link.
func AddShareLink(s *ShareLink) error {
	id, err := ExecNid(
		"insert into share_links (token, kind, entry_id, title, password_hash, expires_at, created_by, selection) values (?, ?, ?, ?, ?, ?, ?, ?)",
		&s.Token,
		&s.Kind,
		&s.EntryID,
		&s.Title,
		&s.PasswordHash,
		&s.ExpiresAt,
		&s.CreatedBy,
		&s.Selection,
	)
	if err == nil {
		s.ID = uint(id) //nolint:gosec // row ids are positive
	}

	return err
}

// GetShareLink returns the link of a token.
func GetShareLink(token *string) (*ShareLink, error) {
	return Structscan[ShareLink](
		"select "+shareColumns+" from share_links where token = ?",
		false,
		token,
	)
}

// GetShareLinkByID returns the link of an id.
func GetShareLinkByID(id *uint) (*ShareLink, error) {
	return Structscan[ShareLink](
		"select "+shareColumns+" from share_links where id = ?",
		false,
		id,
	)
}

// GetShareLinks returns all links, newest first.
func GetShareLinks() []ShareLink {
	return StructscanT[ShareLink](
		false,
		0,
		"select "+shareColumns+" from share_links order by id desc",
	)
}

// DeleteShareLink removes a link.
func DeleteShareLink(id *uint) error {
	return ExecNErr("delete from share_links where id = ?", id)
}

// ShareLinksBy returns the links an account created, newest first.
func ShareLinksBy(username *string) []ShareLink {
	return StructscanT[ShareLink](
		false,
		16,
		"select "+shareColumns+" from share_links where created_by = ? collate nocase "+
			"order by id desc",
		username,
	)
}

// ShareLinkCreator is who created a link ("" when there's none).
func ShareLinkCreator(id *uint) string {
	return Getdatarow[string](false, "select created_by from share_links where id = ?", id)
}

// DeleteExpiredShareLinks removes links that expired more than a week ago.
func DeleteExpiredShareLinks(now time.Time) error {
	before := now.UTC().Add(-7 * 24 * time.Hour).Format(ShareTimeFormat)
	return ExecNErr("delete from share_links where expires_at < ?", &before)
}

// CountShareDownload counts a download of the link.
func CountShareDownload(id *uint) {
	ExecN(
		"update share_links set downloads = downloads + 1, last_download = current_timestamp where id = ?",
		id,
	)
}

// CountSharePlay counts a play of a link's player.
func CountSharePlay(id *uint) {
	ExecN(
		"update share_links set plays = plays + 1, last_play = current_timestamp where id = ?",
		id,
	)
}

// SharePlayUser is the name a link's plays are recorded under in the play
// history and statistics: share:<the account that made the link>. Account
// names can't start with it.
const SharePlayUser = "share:"

// ErrSharePassword: a share password needs at least 4 characters.
var ErrSharePassword = errors.New("the password needs at least 4 characters")

// HashSharePassword is the bcrypt hash of a link's password (shorter ones
// than for accounts are fine: the link expires and failures are limited).
func HashSharePassword(password string) (string, error) {
	if len(password) < 4 {
		return "", ErrSharePassword
	}

	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)

	return string(h), err
}
