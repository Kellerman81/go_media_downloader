package database

import (
	"strings"
	"time"
)

// PictureGallery is a group gallery of a picture group: a link where guests
// (by name) and members (by account) see the pictures of Folder, below the
// group's upload folder, and upload into a subfolder named after them.
type PictureGallery struct {
	ID            uint      `db:"id"`
	CreatedAt     time.Time `db:"created_at"`
	MediaGroup    string    `db:"media_group"`
	Name          string    `db:"name"`
	Folder        string    `db:"folder"`
	Token         string    `db:"token"`
	PasswordHash  string    `db:"password_hash"`
	Members       string    `db:"members"` // usernames, one per line
	AllowUpload   bool      `db:"allow_upload"`
	AllowDownload bool      `db:"allow_download"`
	AllowFeedback bool      `db:"allow_feedback"` // likes, dislikes and comments
	ExpiresAt     string    `db:"expires_at"`     // "" never, else UTC ShareTimeFormat
	CreatedBy     string    `db:"created_by"`
}

const pictureGalleryColumns = "id, created_at, media_group, name, folder, token, password_hash, members, allow_upload, allow_download, allow_feedback, expires_at, created_by"

// MemberList is the gallery's members.
func (g *PictureGallery) MemberList() []string {
	var out []string

	items := strings.Split(g.Members, "\n")
	for itemIndex := range items {
		m := items[itemIndex]
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}

	return out
}

// IsMember reports whether the username is a member (case ignored).
func (g *PictureGallery) IsMember(user string) bool {
	items := g.MemberList()
	for itemIndex := range items {
		m := items[itemIndex]
		if strings.EqualFold(m, user) {
			return true
		}
	}

	return false
}

// Expired reports whether the gallery's time is over.
func (g *PictureGallery) Expired(now time.Time) bool {
	if g.ExpiresAt == "" {
		return false
	}

	t, err := time.Parse(ShareTimeFormat, g.ExpiresAt)

	return err != nil || !now.UTC().Before(t)
}

// PictureGalleries are all galleries, by name.
func PictureGalleries() []PictureGallery {
	return StructscanT[PictureGallery](false, 0,
		"select "+pictureGalleryColumns+" from picture_galleries order by name collate nocase, id")
}

// GetPictureGallery returns one gallery.
func GetPictureGallery(id *uint) (*PictureGallery, error) {
	return Structscan[PictureGallery](
		"select "+pictureGalleryColumns+" from picture_galleries where id = ?",
		false,
		id,
	)
}

// GetPictureGalleryByToken returns the gallery of a link.
func GetPictureGalleryByToken(token *string) (*PictureGallery, error) {
	return Structscan[PictureGallery](
		"select "+pictureGalleryColumns+" from picture_galleries where token = ?",
		false,
		token,
	)
}

// AddPictureGallery stores a new gallery and returns its id.
func AddPictureGallery(g *PictureGallery) (uint, error) {
	id := Getdatarow[uint](
		false,
		"insert into picture_galleries (media_group, name, folder, token, password_hash, members, allow_upload, allow_download, allow_feedback, expires_at, created_by) "+
			"values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) returning id",
		&g.MediaGroup,
		&g.Name,
		&g.Folder,
		&g.Token,
		&g.PasswordHash,
		&g.Members,
		&g.AllowUpload,
		&g.AllowDownload,
		&g.AllowFeedback,
		&g.ExpiresAt,
		&g.CreatedBy,
	)
	if id == 0 {
		return 0, errGalleryNotStored
	}

	return id, nil
}

var errGalleryNotStored = errorString("gallery not stored")

// UpdatePictureGallery stores a gallery's settings (not its token).
func UpdatePictureGallery(g *PictureGallery) error {
	return ExecNErr(
		"update picture_galleries set media_group = ?, name = ?, folder = ?, password_hash = ?, members = ?, allow_upload = ?, allow_download = ?, allow_feedback = ?, expires_at = ? where id = ?",
		&g.MediaGroup,
		&g.Name,
		&g.Folder,
		&g.PasswordHash,
		&g.Members,
		&g.AllowUpload,
		&g.AllowDownload,
		&g.AllowFeedback,
		&g.ExpiresAt,
		&g.ID,
	)
}

// DeletePictureGallery removes a gallery (not its folder).
func DeletePictureGallery(id *uint) error {
	return ExecNErr("delete from picture_galleries where id = ?", id)
}
