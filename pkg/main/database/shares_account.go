package database

// AccountShare gives an account part of a media group it doesn't have as a
// whole (account_shares): Kind is folder (pictures), genre, year (from-to),
// list, or single titles: title (metadata row id), collection (TMDB
// collection id), artist or author (dbartists/dbauthors id). Values of one
// kind are alternatives, kinds must all match; the single-title kinds are
// alternatives of each other.
type AccountShare struct {
	ID         uint   `db:"id"`
	CreatedAt  string `db:"created_at"`
	Username   string `db:"username"`
	MediaGroup string `db:"media_group"`
	Kind       string `db:"kind"`
	Value      string `db:"value"`
}

// AccountShareKinds are the filters a share can have.
var AccountShareKinds = []string{
	"folder",
	"genre",
	"year",
	"rating",
	"list",
	"title",
	"collection",
	"artist",
	"author",
}

// AccountSharesOf returns an account's shares.
func AccountSharesOf(username *string) []AccountShare {
	return StructscanT[AccountShare](
		false,
		16,
		"select id, created_at, username, media_group, kind, value from account_shares "+
			"where username = ? order by media_group, kind, value",
		username,
	)
}

// AllAccountShares returns every account's shares (for the Users page).
func AllAccountShares() []AccountShare {
	return StructscanT[AccountShare](
		false,
		64,
		"select id, created_at, username, media_group, kind, value from account_shares "+
			"order by username, media_group, kind, value",
	)
}

// AddAccountShare gives an account part of a media group; an existing one
// is kept.
func AddAccountShare(username, group, kind, value *string) error {
	return ExecNErr(
		"insert or ignore into account_shares (username, media_group, kind, value) values (?, ?, ?, ?)",
		username,
		group,
		kind,
		value,
	)
}

// DeleteAccountShare removes one share of an account.
func DeleteAccountShare(username *string, id *uint) {
	ExecN("delete from account_shares where id = ? and username = ?", id, username)
}

// DeleteAccountShares removes all shares of an account (it was deleted or
// renamed).
func DeleteAccountShares(username *string) {
	ExecN("delete from account_shares where username = ?", username)
}

// RenameAccountShares moves the shares of a renamed account.
func RenameAccountShares(from, to *string) {
	ExecN("update account_shares set username = ? where username = ?", to, from)
}

// PictureFolders are the folders with pictures of a group (absolute, with
// their parent folders up to the group's roots), for choosing a share.
func PictureFolders(group *string) []string {
	return GetrowsN[string](
		false,
		1000,
		"select distinct rtrim(location, replace(location, '/', '')) from pictures "+
			"where media_group = ? collate nocase order by 1 limit 5000",
		group,
	)
}
