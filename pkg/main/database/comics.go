package database

import (
	"database/sql"
	"time"
)

// Comics ([[media.comics]]) work like books: dbcomics are the metadata of a
// comic (an issue, volume or collected edition of a series), comics the
// list entries, comic_files their files.

// Dbcomic is the metadata of a comic.
type Dbcomic struct {
	Title             string       `comment:"Comic title"                         displayname:"Comic Title"`
	OriginalTitle     string       `comment:"Original title"                      displayname:"Original Title"    db:"original_title"`
	SeriesName        string       `comment:"Series (volume) name"                displayname:"Series"            db:"series_name"`
	Number            string       `comment:"Issue, volume or chapter number"     displayname:"Number"`
	Unit              string       `comment:"issue, volume or chapter"            displayname:"Unit"`
	Kind              string       `comment:"comic or manga"                      displayname:"Kind"`
	ComicvineID       string       `comment:"Comic Vine issue identifier"         displayname:"Comic Vine ID"     db:"comicvine_id"`
	ComicvineVolumeID string       `comment:"Comic Vine volume identifier"        displayname:"Comic Vine Volume" db:"comicvine_volume_id"`
	AnilistID         string       `comment:"AniList identifier"                  displayname:"AniList ID"        db:"anilist_id"`
	Description       string       `comment:"Description"                         displayname:"Description"`
	Publisher         string       `comment:"Publisher"                           displayname:"Publisher"`
	Language          string       `comment:"Language"                            displayname:"Language"`
	Genres            string       `comment:"Genres"                              displayname:"Genres"`
	CoverURL          string       `comment:"Cover image URL"                     displayname:"Cover Image"       db:"cover_url"`
	Slug              string       `comment:"URL friendly identifier"             displayname:"URL Slug"`
	PublishDate       sql.NullTime `comment:"Release date"                        displayname:"Release Date"      db:"publish_date"        json:"publish_date" time_format:"2006-01-02" time_utc:"1"`
	CreatedAt         time.Time    `comment:"Record creation timestamp"           displayname:"Date Created"      db:"created_at"`
	UpdatedAt         time.Time    `comment:"Last modification timestamp"         displayname:"Last Updated"      db:"updated_at"`
	PageCount         int          `comment:"Number of pages"                     displayname:"Page Count"        db:"page_count"`
	AgeMin            int          `comment:"Age rating (-1 not known, 18 adult)" displayname:"Age"               db:"age_min"`
	ID                uint         `comment:"Unique comic identifier"             displayname:"Comic ID"`
	AverageRating     float32      `comment:"Average user rating"                 displayname:"Average Rating"    db:"average_rating"`
	Year              uint16       `comment:"Release year"                        displayname:"Year"`
}

// DbcomicColumns are the columns of Dbcomic.
const DbcomicColumns = "id,created_at,updated_at,title,original_title,series_name,number,unit,kind,comicvine_id,comicvine_volume_id," +
	"anilist_id,description,publisher,publish_date,page_count,language,genres,cover_url,age_min,average_rating,year,slug"

// DbcomicTitle is an alternate title of a comic.
type DbcomicTitle struct {
	Title     string    `comment:"Alternative title"         displayname:"Alternative Title"`
	Slug      string    `comment:"URL friendly identifier"   displayname:"URL Slug"`
	Region    string    `comment:"Title regional variant"    displayname:"Regional Code"`
	CreatedAt time.Time `comment:"Record creation timestamp" displayname:"Date Created"      db:"created_at"`
	UpdatedAt time.Time `comment:"Last modification time"    displayname:"Last Updated"      db:"updated_at"`
	ID        uint      `comment:"Unique title identifier"   displayname:"Title ID"`
	DbcomicID uint      `comment:"Comic reference"           displayname:"Comic Reference"   db:"dbcomic_id"`
}

// Comic is a list entry of a comic.
type Comic struct {
	Lastscan       sql.NullTime `comment:"Last scan timestamp"         displayname:"Last Scanned"`
	CreatedAt      time.Time    `comment:"Record creation timestamp"   displayname:"Date Created"    db:"created_at"`
	UpdatedAt      time.Time    `comment:"Last modification timestamp" displayname:"Last Updated"    db:"updated_at"`
	QualityProfile string       `comment:"Quality profile"             displayname:"Quality Profile" db:"quality_profile"`
	Listname       string       `comment:"List the comic belongs to"   displayname:"List Name"`
	Rootpath       string       `comment:"Root folder of the comic"    displayname:"Root Path"`
	ID             uint         `comment:"Unique entry identifier"     displayname:"Entry ID"`
	DbcomicID      uint         `comment:"Comic metadata reference"    displayname:"Comic Reference" db:"dbcomic_id"`
	Blacklisted    bool         `comment:"Entry is blacklisted"        displayname:"Is Blacklisted"`
	QualityReached bool         `comment:"Quality cutoff reached"      displayname:"Quality Reached" db:"quality_reached"`
	Missing        bool         `comment:"No file yet"                 displayname:"Is Missing"`
	DontUpgrade    bool         `comment:"Don't search for upgrades"   displayname:"Skip Upgrades"   db:"dont_upgrade"`
	DontSearch     bool         `comment:"Don't search"                displayname:"Skip Search"     db:"dont_search"`
}

// ComicFile is a file of a comic.
type ComicFile struct {
	CreatedAt      time.Time `comment:"Record creation timestamp"   db:"created_at"      displayname:"Date Created"`
	UpdatedAt      time.Time `comment:"Last modification timestamp" db:"updated_at"      displayname:"Last Updated"`
	Location       string    `comment:"File path"                                        displayname:"File Location"`
	Filename       string    `comment:"File name"                                        displayname:"File Name"`
	Extension      string    `comment:"File extension"                                   displayname:"Extension"`
	Format         string    `comment:"cbz, cbr, cb7, pdf, epub"                         displayname:"Format"`
	QualityProfile string    `comment:"Quality profile"             db:"quality_profile" displayname:"Quality Profile"`
	FileSize       int64     `comment:"File size in bytes"          db:"file_size"       displayname:"File Size"`
	PageCount      int       `comment:"Pages (counted when read)"   db:"page_count"      displayname:"Pages"`
	ID             uint      `comment:"Unique file identifier"                           displayname:"File ID"`
	ComicID        uint      `comment:"Comic entry reference"       db:"comic_id"        displayname:"Comic Entry"`
	DbcomicID      uint      `comment:"Comic metadata reference"    db:"dbcomic_id"      displayname:"Comic Reference"`
}

// GetDbcomicByIDP retrieves a Dbcomic by ID.
func (c *Dbcomic) GetDbcomicByIDP(id *uint) error {
	return structscan1("select "+DbcomicColumns+" from dbcomics where id = ?", c, id)
}

// GetComicByIDP retrieves a Comic entry by ID.
func (u *Comic) GetComicByIDP(id *uint) error {
	return structscan1(
		"select id,created_at,updated_at,lastscan,blacklisted,quality_reached,quality_profile,missing,dont_upgrade,dont_search,listname,rootpath,dbcomic_id from comics where id = ?",
		u,
		id,
	)
}

// FindDbcomic is the comic of a series and number (number "" a comic without
// one); 0 none. The series is compared by its slug.
func FindDbcomic(seriesSlug, number *string) uint {
	return Getdatarow[uint](
		false,
		"select id from dbcomics where slug = ? and number = ? order by id limit 1",
		seriesSlug,
		number,
	)
}

// FindDbcomicUnit is FindDbcomic for one unit (issue, volume, chapter)
// and, when volumeID isn't empty, one Comic Vine volume (or a comic that
// records none): "Batman" 1940 and 2011 are different comics.
func FindDbcomicUnit(seriesSlug, number, unit, volumeID *string) uint {
	return Getdatarow[uint](
		false,
		"select id from dbcomics where slug = ? and number = ? and unit = ? and (? = '' or comicvine_volume_id = '' or comicvine_volume_id = ?) order by id limit 1",
		seriesSlug,
		number,
		unit,
		volumeID,
		volumeID,
	)
}

// FindDbcomicByComicvine is the comic of a Comic Vine issue id; 0 none.
func FindDbcomicByComicvine(issueID *string) uint {
	if issueID == nil || *issueID == "" {
		return 0
	}

	return Getdatarow[uint](
		false,
		"select id from dbcomics where comicvine_id = ? order by id limit 1",
		issueID,
	)
}

// FindDbcomicByTitle is a comic of the title (or alternate title) slug; 0 none.
func FindDbcomicByTitle(slug *string) uint {
	if id := Getdatarow[uint](
		false,
		"select id from dbcomics where slug = ? order by id limit 1",
		slug,
	); id != 0 {
		return id
	}

	return Getdatarow[uint](
		false,
		"select dbcomic_id from dbcomic_titles where slug = ? order by id limit 1",
		slug,
	)
}

// ComicHistory represents download history for comics.
type ComicHistory struct {
	Title          string    `comment:"Release title name"            displayname:"Release Title"`
	URL            string    `comment:"Download source URL"           displayname:"Download URL"`
	Indexer        string    `comment:"Source indexer name"           displayname:"Source Indexer"`
	HistoryType    string    `comment:"Comic category type"           displayname:"Media Type"       db:"type"`
	Target         string    `comment:"Download target path"          displayname:"Target Path"`
	QualityProfile string    `comment:"Quality settings used"         displayname:"Quality Settings" db:"quality_profile"`
	CreatedAt      time.Time `comment:"Record creation timestamp"     displayname:"Date Created"     db:"created_at"`
	UpdatedAt      time.Time `comment:"Last modification timestamp"   displayname:"Last Updated"     db:"updated_at"`
	DownloadedAt   time.Time `comment:"Download completion timestamp" displayname:"Download Date"    db:"downloaded_at"`
	ID             uint      `comment:"Unique history identifier"     displayname:"History ID"`
	ComicID        uint      `comment:"Parent comic reference"        displayname:"Parent Comic"     db:"comic_id"`
	DbcomicID      uint      `comment:"Database comic reference"      displayname:"Comic Reference"  db:"dbcomic_id"`
	Blacklisted    bool      `comment:"Entry is blacklisted"          displayname:"Is Blacklisted"`
}

// ComicFileUnmatched represents an unmatched comic file.
type ComicFileUnmatched struct {
	Listname    string       `comment:"Configuration list name"     displayname:"Configuration List"`
	Filepath    string       `comment:"Unmatched file location"     displayname:"File Location"`
	ParsedData  string       `comment:"File parsing results"        displayname:"Parse Results"      db:"parsed_data"`
	LastChecked sql.NullTime `comment:"Last check timestamp"        displayname:"Last Check"         db:"last_checked"`
	CreatedAt   time.Time    `comment:"Record creation timestamp"   displayname:"Date Created"       db:"created_at"`
	UpdatedAt   time.Time    `comment:"Last modification timestamp" displayname:"Last Updated"       db:"updated_at"`
	ID          uint         `comment:"Unique record identifier"    displayname:"Record ID"`
}
