package database

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// userNameColumn is a column that holds an account's name. unique are the
// columns that are unique together with it, personal the rows that go with a
// deleted account (a condition; "" none, they stay under deletedUserName).
type userNameColumn struct {
	table, column, unique, personal string
}

const allRows = "1 = 1"

// DeletedUser starts the name under which a deleted account's kept data
// stays: "deleted:anna #12", with the account's id. Account names can't start
// with it, so a new account of the same name gets none of it.
const DeletedUser = "deleted:"

func deletedUserName(id uint, name string) string {
	return logger.JoinStrings(DeletedUser, name, " #", strconv.FormatUint(uint64(id), 10))
}

// userNameColumns are all columns naming an account, except users itself and
// the gallery members and voters (RenameUserData handles them apart).
var userNameColumns = []userNameColumn{
	{table: "account_shares", column: "username", unique: "media_group, kind, value", personal: allRows},
	{table: "contact_messages", column: "username"},
	{table: "contact_replies", column: "username"},
	{table: "game_wanted", column: "added_by"},
	{table: "media_filters", column: "username", unique: "kind, item_id", personal: allRows},
	{table: "media_reports", column: "username"},
	{table: "media_requests", column: "username"},
	{table: "picture_albums", column: "username", personal: "visibility = 'private'"},
	{table: "picture_galleries", column: "created_by"},
	{table: "picture_notes", column: "username", personal: allRows},
	{table: "picture_public_hidden", column: "hidden_by"},
	{table: "play_history", column: "username", unique: "kind, file_id"},
	{table: "play_sessions", column: "username"},
	{table: "playlists", column: "username", unique: "name", personal: allRows},
	{table: "ratings", column: "username", unique: "kind, item_id", personal: allRows},
	{table: "share_links", column: "created_by"},
	{table: "site_downloads", column: "username"},
	{table: "user_notifications", column: "username", personal: allRows},
}

// RenameUserData moves everything stored under an account's name to its new
// name, all or nothing. No account has the new name, so rows already under it
// are leftovers of a deleted one: they give way where both have the same
// entry (a playlist name, a title's play state).
func RenameUserData(from, to *string) error {
	if *from == *to {
		return nil
	}

	galleries := galleriesWithMembers()

	return ExecNTx(func(exec func(querystring string, args ...any) error) error {
		return renameUserRows(exec, galleries, from, to)
	})
}

// DeleteAccount deletes an account with its personal data (playlists,
// ratings, title settings, private albums, photo notes, folder shares,
// notifications), all or nothing. Its play history stays for the statistics,
// and what others use (share links, galleries, shared albums, requests,
// messages) too, under deletedUserName.
func DeleteAccount(id *uint, name *string) error {
	galleries := galleriesWithMembers()
	kept := deletedUserName(*id, *name)

	return ExecNTx(func(exec func(querystring string, args ...any) error) error {
		// SQLite's foreign keys would do this, MySQL has none.
		for _, q := range [...]string{
			"delete from playlist_items where playlist_id in (select id from playlists where username = ? collate nocase)",
			"delete from picture_comments where album_id in (select id from picture_albums where username = ? collate nocase and visibility = 'private')",
		} {
			if err := exec(q, name); err != nil {
				return err
			}
		}

		for i := range userNameColumns {
			c := &userNameColumns[i]
			if c.personal == "" {
				continue
			}

			if err := exec(logger.JoinStrings(
				"delete from ", c.table, " where ", c.column, " = ? collate nocase and ", c.personal,
			), name); err != nil {
				return err
			}
		}

		if err := renameUserRows(exec, galleries, name, &kept); err != nil {
			return err
		}

		for _, q := range [...]string{
			"delete from user_passkeys where user_id = ?",
			"delete from user_twofactor where user_id = ?",
			"delete from users where id = ?",
		} {
			if err := exec(q, id); err != nil {
				return err
			}
		}

		return nil
	})
}

func galleriesWithMembers() []PictureGallery {
	return StructscanT[PictureGallery](
		false,
		0,
		"select "+pictureGalleryColumns+" from picture_galleries where members != ''",
	)
}

func renameUserRows(
	exec func(querystring string, args ...any) error,
	galleries []PictureGallery,
	from, to *string,
) error {
	for i := range userNameColumns {
		c := &userNameColumns[i]

		if c.unique != "" && !strings.EqualFold(*from, *to) {
			if err := exec(logger.JoinStrings(
				"delete from ", c.table, " where ", c.column, " = ? collate nocase and (", c.unique,
				") in (select ", c.unique, " from (select ", c.unique, " from ", c.table,
				" where ", c.column, " = ? collate nocase) x)",
			), to, from); err != nil {
				return err
			}
		}

		if err := exec(logger.JoinStrings(
			"update ", c.table, " set ", c.column, " = ? where ", c.column, " = ? collate nocase",
		), to, from); err != nil {
			return err
		}
	}

	for i := range galleries {
		if galleries[i].IsMember(*from) {
			if err := renameGalleryMember(exec, &galleries[i], from, to); err != nil {
				return err
			}
		}
	}

	return nil
}

// renameGalleryMember renames a member of a gallery with its votes and
// comments there, whose visitor key is GalleryVoter. A deleted account leaves
// the gallery; its comments keep the name they were written under.
func renameGalleryMember(
	exec func(querystring string, args ...any) error,
	g *PictureGallery,
	from, to *string,
) error {
	deleted := strings.HasPrefix(*to, DeletedUser)

	members := g.MemberList()
	if deleted {
		members = slices.DeleteFunc(members, func(m string) bool {
			return strings.EqualFold(m, *from)
		})
	}

	for i := range members {
		if strings.EqualFold(members[i], *from) {
			members[i] = *to
		}
	}

	if err := exec(
		"update picture_galleries set members = ? where id = ?",
		new(logger.JoinStringsSep(members, "\n")),
		&g.ID,
	); err != nil {
		return err
	}

	oldVoter, newVoter := GalleryVoter(g.ID, *from), GalleryVoter(g.ID, *to)

	if !strings.EqualFold(*from, *to) {
		if err := exec(
			"delete from picture_likes where visitor = ? and picture_id in (select picture_id from (select picture_id from picture_likes where visitor = ?) x)",
			&newVoter,
			&oldVoter,
		); err != nil {
			return err
		}
	}

	if err := exec(
		"update picture_likes set visitor = ? where visitor = ?", &newVoter, &oldVoter,
	); err != nil {
		return err
	}

	if deleted {
		return exec("update picture_comments set visitor = ? where visitor = ?", &newVoter, &oldVoter)
	}

	return exec(
		"update picture_comments set visitor = ?, name = ? where visitor = ?", &newVoter, to, &oldVoter,
	)
}

// GalleryVoter is the visitor key of name's votes and comments in a gallery.
func GalleryVoter(gallery uint, name string) string {
	return logger.JoinStrings("gallery:", strconv.FormatUint(uint64(gallery), 10), ":", name)
}
