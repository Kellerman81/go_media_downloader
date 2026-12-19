package database

import "database/sql"

// SiteDownload is a row of site_downloads: a download of the External
// Sites page (the admin table browser).
type SiteDownload struct {
	CreatedAt  sql.NullTime `db:"created_at"`
	StartedAt  sql.NullTime `db:"started_at"`
	EndedAt    sql.NullTime `db:"ended_at"`
	Site       string       `db:"site"`
	MediaType  string       `db:"media_type"`
	MediaGroup string       `db:"media_group"`
	Title      string       `db:"title"`
	URL        string       `db:"url"`
	Uploader   string       `db:"uploader"`
	Username   string       `db:"username"`
	Status     string       `db:"status"`
	Files      string       `db:"files"`
	Error      string       `db:"error"`
	Imported   string       `db:"imported"`
	ID         int64        `db:"id"`
}
