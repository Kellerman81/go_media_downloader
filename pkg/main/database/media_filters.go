package database

// MediaFilter is a row of media_filters (the admin table browser).
type MediaFilter struct {
	Username  string `db:"username"`
	Kind      string `db:"kind"`
	ItemID    uint   `db:"item_id"`
	Settings  string `db:"settings"`
	UpdatedAt string `db:"updated_at"`
}

// GetMediaFilter is the account's filter settings (JSON) for an item: ""
// without any.
func GetMediaFilter(user, kind *string, id *uint) string {
	return Getdatarow[string](
		false,
		"select settings from media_filters where username = ? collate nocase and kind = ? and item_id = ?",
		user,
		kind,
		id,
	)
}

// SetMediaFilter stores the account's filter settings for an item; ""
// removes them.
func SetMediaFilter(user, kind *string, id *uint, settings *string) error {
	if *settings == "" {
		return ExecNErr(
			"delete from media_filters where username = ? collate nocase and kind = ? and item_id = ?",
			user,
			kind,
			id,
		)
	}

	return ExecNErr(
		`insert into media_filters (username, kind, item_id, settings) values (?, ?, ?, ?)
		on conflict (username, kind, item_id) do update set settings = excluded.settings, updated_at = current_timestamp`,
		user,
		kind,
		id,
		settings,
	)
}
