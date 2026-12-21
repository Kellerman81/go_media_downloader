package database

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Picture is a file of a pictures group (pictures table).
type Picture struct {
	ID          uint     `db:"id"`
	MediaGroup  string   `db:"media_group"` // group name without picture_
	Location    string   `db:"location"`
	Folder      string   `db:"folder"` // below its root folder, "/"-separated; "" the root
	FileSize    int64    `db:"file_size"`
	FileMtime   int64    `db:"file_mtime"` // unix seconds
	Width       int      `db:"width"`
	Height      int      `db:"height"`
	Orientation int      `db:"orientation"`
	TakenAt     string   `db:"taken_at"` // "2006-01-02 15:04:05", the camera's local time
	TakenSource string   `db:"taken_source"`
	Camera      string   `db:"camera"`
	Lens        string   `db:"lens"`
	Latitude    *float64 `db:"latitude"`
	Longitude   *float64 `db:"longitude"`
	Place       string   `db:"place"`
	Country     string   `db:"country"`
	Rating      int      `db:"rating"`
	Favorite    bool     `db:"favorite"`
	AIState     int      `db:"ai_state"`
	CreatedAt   string   `db:"created_at"`
	// LocationManual: the position was set by hand (rescans keep it).
	LocationManual bool `db:"location_manual"`
}

// PictureColumns are the columns of Picture.
const PictureColumns = "id, media_group, location, folder, file_size, file_mtime, width, height, orientation, taken_at, taken_source, " +
	"camera, lens, latitude, longitude, place, country, rating, favorite, ai_state, created_at, location_manual"

// PictureFileState is what a scan compares to see whether a file changed.
type PictureFileState struct {
	ID        uint   `db:"id"`
	Location  string `db:"location"`
	FileSize  int64  `db:"file_size"`
	FileMtime int64  `db:"file_mtime"`
}

// PictureFileStates are the files of a group as last scanned.
func PictureFileStates(group *string) []PictureFileState {
	return StructscanT[PictureFileState](
		false,
		0,
		"select id, location, file_size, file_mtime from pictures where media_group = ?",
		group,
	)
}

// UpsertPicture stores a scanned file (by location) and returns its id. The
// favorite and manual tags stay; the place is asked again when the
// position changed.
func UpsertPicture(p *Picture) (uint, error) {
	id := Getdatarow[uint](
		false,
		`insert into pictures (media_group, location, folder, file_size, file_mtime, width, height, orientation,
		taken_at, taken_source, camera, lens, latitude, longitude, rating)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict(location) do update set media_group = excluded.media_group, folder = excluded.folder,
			file_size = excluded.file_size, file_mtime = excluded.file_mtime, width = excluded.width, height = excluded.height,
			orientation = excluded.orientation, taken_at = excluded.taken_at, taken_source = excluded.taken_source,
			camera = excluded.camera, lens = excluded.lens, rating = excluded.rating,
			place = case when location_manual = 1 or (latitude is excluded.latitude and longitude is excluded.longitude) then place else '' end,
			country = case when location_manual = 1 or (latitude is excluded.latitude and longitude is excluded.longitude) then country else '' end,
			latitude = case when location_manual = 1 then latitude else excluded.latitude end,
			longitude = case when location_manual = 1 then longitude else excluded.longitude end
		returning id`,
		&p.MediaGroup,
		&p.Location,
		&p.Folder,
		&p.FileSize,
		&p.FileMtime,
		&p.Width,
		&p.Height,
		&p.Orientation,
		&p.TakenAt,
		&p.TakenSource,
		&p.Camera,
		&p.Lens,
		p.Latitude,
		p.Longitude,
		&p.Rating,
	)
	if id == 0 {
		return 0, ErrNoPictureID
	}

	return id, nil
}

// ErrNoPictureID: the picture couldn't be stored.
var ErrNoPictureID = errorString("picture not stored")

type errorString string

func (e errorString) Error() string { return string(e) }

// SetPictureTags replaces the tags of one source (xmp, ai) of a picture.
func SetPictureTags(id *uint, source, kind *string, values []string) {
	ExecN(
		"delete from picture_tags where picture_id = ? and source = ? and kind = ?",
		id,
		source,
		kind,
	)

	for valueIndex := range values {
		if values[valueIndex] = strings.TrimSpace(values[valueIndex]); values[valueIndex] != "" {
			ExecN(
				"insert or ignore into picture_tags (picture_id, kind, value, source) values (?, ?, ?, ?)",
				id,
				kind,
				&values[valueIndex],
				source,
			)
		}
	}
}

// AddPictureTag adds a tag (manual) to pictures.
func AddPictureTag(ids []uint, kind, value *string) {
	for idIndex := range ids {
		ExecN(
			"insert or ignore into picture_tags (picture_id, kind, value, source) values (?, ?, ?, 'manual')",
			&ids[idIndex],
			kind,
			value,
		)
	}
}

// RemovePictureTag removes a tag from pictures, whatever set it.
func RemovePictureTag(ids []uint, kind, value *string) {
	for idIndex := range ids {
		ExecN(
			"delete from picture_tags where picture_id = ? and kind = ? and value = ? collate nocase",
			&ids[idIndex],
			kind,
			value,
		)
	}
}

// PictureTag is a tag of a picture.
type PictureTag struct {
	Kind   string `db:"kind"   json:"kind"`
	Value  string `db:"value"  json:"value"`
	Source string `db:"source" json:"source"`
}

// PictureTags are the tags of a picture.
func PictureTags(id *uint) []PictureTag {
	return StructscanT[PictureTag](
		false,
		8,
		"select kind, value, source from picture_tags where picture_id = ? order by kind, value collate nocase",
		id,
	)
}

// DeletePictures removes pictures (gone from disk) with their tags, faces,
// notes, album entries and filter settings.
func DeletePictures(ids []uint) {
	for idIndex := range ids {
		ExecN("delete from picture_tags where picture_id = ?", &ids[idIndex])
		ExecN("delete from picture_faces where picture_id = ?", &ids[idIndex])
		ExecN(
			"delete from picture_notes where kind in ('picture', 'diaryhide') and ref = ?",
			pictureNoteRef(ids[idIndex]),
		)
		ExecN("delete from picture_album_items where picture_id = ?", &ids[idIndex])
		ExecN("delete from picture_likes where picture_id = ?", &ids[idIndex])
		ExecN("delete from picture_comments where picture_id = ?", &ids[idIndex])
		ExecN("delete from picture_public_hidden where picture_id = ?", &ids[idIndex])
		ExecN("delete from media_filters where kind = 'picture' and item_id = ?", &ids[idIndex])
		ExecN("delete from pictures where id = ?", &ids[idIndex])
	}
}

// DeletePictureGroupsExcept removes the pictures of groups no longer configured.
func DeletePictureGroupsExcept(groups []string) {
	keep := make(map[string]bool, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]
		keep[strings.ToLower(g)] = true
	}

	var gone []uint

	items := StructscanT[Picture](false, 0, "select id, media_group from pictures")
	for itemIndex := range items {
		s := items[itemIndex]
		if !keep[strings.ToLower(s.MediaGroup)] {
			gone = append(gone, s.ID)
		}
	}

	DeletePictures(gone)
}

// GetPicture returns one picture.
func GetPicture(id *uint) (*Picture, error) {
	return Structscan[Picture]("select "+PictureColumns+" from pictures where id = ?", false, id)
}

// GetPictureByLocation is the picture of a file.
func GetPictureByLocation(location *string) (*Picture, error) {
	return Structscan[Picture]("select "+PictureColumns+" from pictures where location = ?", false, location)
}

// SetPictureFileDate stores a new modification time of a picture's file
// and its taken date.
func SetPictureFileDate(id *uint, mtime *int64, takenAt *string) {
	ExecN("update pictures set file_mtime = ?, taken_at = ? where id = ?", mtime, takenAt, id)
}

// SetPictureFavorite marks or unmarks pictures as favorites.
func SetPictureFavorite(ids []uint, on *bool) {
	for idIndex := range ids {
		ExecN("update pictures set favorite = ? where id = ?", on, &ids[idIndex])
	}
}

// PicturePosition is a picture with a position but no place name yet.
type PicturePosition struct {
	ID        uint    `db:"id"`
	Latitude  float64 `db:"latitude"`
	Longitude float64 `db:"longitude"`
}

// PicturesWithoutPlace are pictures with a position but no place name.
func PicturesWithoutPlace(limit *int) []PicturePosition {
	return StructscanT[PicturePosition](
		false,
		uint(max(*limit, 0)),
		"select id, latitude, longitude from pictures where latitude is not null and place = '' limit ?",
		limit,
	)
}

// GeoPlace is a cached place name of a position (rounded to 0.01°).
type GeoPlace struct {
	Place   string `db:"place"`
	Country string `db:"country"`
}

// GetGeoPlace returns the cached place of a rounded position.
func GetGeoPlace(latKey, lonKey *int) (*GeoPlace, bool) {
	g, err := Structscan[GeoPlace](
		"select place, country from geo_places where lat_key = ? and lon_key = ?",
		false,
		latKey,
		lonKey,
	)

	return g, err == nil && g != nil
}

// SetGeoPlace caches the place of a rounded position.
func SetGeoPlace(latKey, lonKey *int, place, country *string) {
	ExecN(
		"insert or replace into geo_places (lat_key, lon_key, place, country) values (?, ?, ?, ?)",
		latKey,
		lonKey,
		place,
		country,
	)
}

// SetPicturesPosition gives pictures a position by hand (kept through
// rescans) with its place name.
func SetPicturesPosition(ids []uint, lat, lon *float64, place, country *string) {
	for idIndex := range ids {
		ExecN(
			`update pictures set latitude = ?, longitude = ?, place = ?, country = ?, location_manual = 1
			where id = ?`,
			lat,
			lon,
			place,
			country,
			&ids[idIndex],
		)
	}
}

// ClearPicturesPosition drops positions set by hand; the next scan reads
// the files' own again.
func ClearPicturesPosition(ids []uint) {
	for idIndex := range ids {
		ExecN(
			`update pictures set latitude = null, longitude = null, place = '', country = '', location_manual = 0,
			file_mtime = 0 where id = ? and location_manual = 1`,
			&ids[idIndex],
		)
	}
}

// SetPicturePlace stores the place name of a picture ("-": none was found,
// so it isn't asked again).
func SetPicturePlace(id *uint, place, country *string) {
	ExecN("update pictures set place = ?, country = ? where id = ?", place, country, id)
}

// PicturesToAnalyze are pictures the AI service hasn't looked at.
func PicturesToAnalyze(limit *int) []Picture {
	return StructscanT[Picture](
		false,
		uint(max(*limit, 0)),
		"select "+PictureColumns+" from pictures where ai_state = 0 order by taken_at desc limit ?",
		limit,
	)
}

// RetryFailedAnalysis lets pictures the service failed on be tried again.
func RetryFailedAnalysis() {
	ExecN("update pictures set ai_state = 0 where ai_state = 2")
}

// SetPictureAIState marks a picture analysed (1) or failed (2).
func SetPictureAIState(id *uint, state *int) {
	ExecN("update pictures set ai_state = ? where id = ?", state, id)
}

// PictureFace is a face the AI found: box relative to the upright picture
// ("x1,y1,x2,y2", 0..1), embedding as little-endian float32.
type PictureFace struct {
	ID        uint    `db:"id"`
	PictureID uint    `db:"picture_id"`
	PersonID  uint    `db:"person_id"`
	Box       string  `db:"box"`
	Score     float64 `db:"score"`
	Embedding []byte  `db:"embedding"`
}

// ReplacePictureFaces stores the faces of a picture.
func ReplacePictureFaces(pictureID *uint, faces []PictureFace) {
	ExecN("delete from picture_faces where picture_id = ?", pictureID)

	for faceIndex := range faces {
		f := &faces[faceIndex]
		ExecN(
			"insert into picture_faces (picture_id, person_id, box, score, embedding) values (?, ?, ?, ?, ?)",
			pictureID,
			&f.PersonID,
			&f.Box,
			&f.Score,
			f.Embedding,
		)
	}
}

// GetPictureFace returns one face.
func GetPictureFace(id *uint) (*PictureFace, error) {
	return Structscan[PictureFace](
		"select id, picture_id, person_id, box, score, embedding from picture_faces where id = ?",
		false,
		id,
	)
}

// PicturePerson is a group of faces that look alike; Name is "" until an
// admin names it.
type PicturePerson struct {
	ID        uint   `db:"id"`
	Name      string `db:"name"`
	Faces     int    `db:"faces"`
	Embedding []byte `db:"embedding"`
	// FaceID is the face shown for the person (the best one).
	FaceID uint `db:"face_id"`
}

// PicturePersons are the persons with their face count and best face.
func PicturePersons() []PicturePerson {
	return StructscanT[PicturePerson](
		false,
		0,
		`select p.id, p.name, (select count() from picture_faces f where f.person_id = p.id) as faces,
		p.embedding, coalesce((select f.id from picture_faces f where f.person_id = p.id order by f.score desc limit 1), 0) as face_id
		from picture_persons p order by p.name = '', faces desc, p.name collate nocase`,
	)
}

// AddPicturePerson starts a person with a face's embedding.
func AddPicturePerson(embedding []byte) uint {
	id, err := ExecNid("insert into picture_persons (embedding, faces) values (?, 1)", embedding)
	if err != nil {
		return 0
	}

	return uint(id) //nolint:gosec // row ids are positive
}

// UpdatePicturePerson stores a person's mean embedding.
func UpdatePicturePerson(id *uint, embedding []byte, faces *int) {
	ExecN(
		"update picture_persons set embedding = ?, faces = ? where id = ?",
		embedding,
		faces,
		id,
	)
}

// NamePicturePerson names a person (or merges it into the person who has
// that name already) and tags the person's pictures with the name.
func NamePicturePerson(id *uint, name *string) uint {
	var old string

	GetdatarowArgs("select name from picture_persons where id = ?", id, &old)

	if other := Getdatarow[uint](
		false,
		"select id from picture_persons where name = ? collate nocase and id != ?",
		name,
		id,
	); other > 0 &&
		name != nil && *name != "" {
		ExecN("update picture_faces set person_id = ? where person_id = ?", &other, id)
		ExecN("delete from picture_persons where id = ?", id)

		id = &other
	} else {
		ExecN("update picture_persons set name = ? where id = ?", name, id)
	}

	if old != "" && !strings.EqualFold(old, *name) {
		ExecN(
			`delete from picture_tags where kind = 'person' and source = 'ai' and value = ? collate nocase
			and picture_id in (select picture_id from picture_faces where person_id = ?)`,
			&old,
			id,
		)
	}

	if name != nil && *name != "" {
		ExecN(`insert or ignore into picture_tags (picture_id, kind, value, source)
			select distinct picture_id, 'person', ?, 'ai' from picture_faces where person_id = ?`, name, id)
	}

	return *id
}

// PictureFaceInfo is a face of a picture with its person: Name is "" for
// an unknown one, Group the faces of the person.
type PictureFaceInfo struct {
	ID       uint   `db:"id"`
	PersonID uint   `db:"person_id"`
	Name     string `db:"name"`
	Group    int    `db:"grp"`
}

// PictureFacesOf are the faces of a picture from left to right.
func PictureFacesOf(pictureID *uint) []PictureFaceInfo {
	return StructscanT[PictureFaceInfo](
		false,
		0,
		`select f.id, f.person_id, coalesce(p.name, '') as name,
		(select count() from picture_faces g where g.person_id = f.person_id and f.person_id > 0) as grp
		from picture_faces f left join picture_persons p on p.id = f.person_id
		where f.picture_id = ? order by cast(f.box as real)`,
		pictureID,
	)
}

// PicturePersonByName is the id of the person with the name (0: none).
func PicturePersonByName(name *string) uint {
	return Getdatarow[uint](
		false,
		"select id from picture_persons where name = ? collate nocase",
		name,
	)
}

// PicturePersonEmbeddings are the embeddings of a person's faces.
func PicturePersonEmbeddings(personID *uint) [][]byte {
	type row struct {
		Embedding []byte `db:"embedding"`
	}

	rows := StructscanT[row](
		false,
		0,
		"select embedding from picture_faces where person_id = ?",
		personID,
	)
	out := make([][]byte, 0, len(rows))

	for rowIndex := range rows {
		r := rows[rowIndex]
		out = append(out, r.Embedding)
	}

	return out
}

// SetPictureFacePerson moves a face to another person: the picture's AI
// person tag follows, and a person left without faces is removed.
func SetPictureFacePerson(faceID, personID *uint) {
	var pictureID, oldID uint

	GetdatarowArgs(
		"select picture_id, coalesce(person_id, 0) from picture_faces where id = ?",
		faceID,
		&pictureID,
		&oldID,
	)

	if pictureID == 0 || oldID == *personID {
		return
	}

	var oldName, newName string

	GetdatarowArgs("select name from picture_persons where id = ?", &oldID, &oldName)
	GetdatarowArgs("select name from picture_persons where id = ?", personID, &newName)

	ExecN("update picture_faces set person_id = ? where id = ?", personID, faceID)

	// The old name stays while another face of that person is in the picture.
	if oldName != "" && Getdatarow[int](
		false,
		"select count() from picture_faces where picture_id = ? and person_id = ?",
		&pictureID,
		&oldID,
	) == 0 {
		ExecN(
			"delete from picture_tags where picture_id = ? and kind = 'person' and source = 'ai' and value = ? collate nocase",
			&pictureID,
			&oldName,
		)
	}

	if newName != "" {
		ExecN(
			"insert or ignore into picture_tags (picture_id, kind, value, source) values (?, 'person', ?, 'ai')",
			&pictureID,
			&newName,
		)
	}

	if Getdatarow[int](
		false,
		"select count() from picture_faces where person_id = ?",
		&oldID,
	) == 0 {
		ExecN("delete from picture_persons where id = ?", &oldID)
	}
}

// PictureAIStats counts the pictures by AI analysis state and the faces
// and persons found.
type PictureAIStats struct {
	Total   int `db:"total"`
	Done    int `db:"done"`
	Failed  int `db:"failed"`
	Faces   int `db:"faces"`
	Persons int `db:"persons"`
}

// Open is the number of pictures not analyzed yet.
func (s PictureAIStats) Open() int { return s.Total - s.Done - s.Failed }

// GetPictureAIStats counts the pictures by ai_state (1 done, 2 failed).
func GetPictureAIStats() PictureAIStats {
	r := StructscanT[PictureAIStats](
		false,
		1,
		"select count() as total, coalesce(sum(ai_state = 1), 0) as done, "+
			"coalesce(sum(ai_state = 2), 0) as failed, (select count() from picture_faces) as faces, "+
			"(select count() from picture_persons) as persons from pictures",
	)
	if len(r) == 0 {
		return PictureAIStats{}
	}

	return r[0]
}

// PictureGroupStat is what the Statistics page shows of a picture group.
type PictureGroupStat struct {
	Group     string `db:"media_group"`
	Pictures  int    `db:"pictures"`
	Bytes     int64  `db:"bytes"`
	Albums    int    `db:"albums"`
	Oldest    string `db:"oldest"`
	Newest    string `db:"newest"`
	WithPlace int    `db:"with_place"`
	Favorites int    `db:"favorites"`
	Analyzed  int    `db:"analyzed"`
	Tagged    int    `db:"tagged"`
	Persons   int    `db:"persons"`
}

// PictureGroupStats are the statistics of every picture group.
func PictureGroupStats() []PictureGroupStat {
	return StructscanT[PictureGroupStat](false, 4, "select p.media_group, count() as pictures, "+
		"coalesce(sum(p.file_size), 0) as bytes, count(distinct p.folder) as albums, "+
		"coalesce(min(nullif(substr(p.taken_at, 1, 10), '')), '') as oldest, coalesce(max(substr(p.taken_at, 1, 10)), '') as newest, "+
		"coalesce(sum(p.place <> ''), 0) as with_place, "+
		// Favorites are per account (settings fav_photos): the pictures any marked.
		"(select count(distinct f.value) from users u, json_each(case when json_valid(u.settings) then (case when json_valid(json_extract(u.settings, '$.fav_photos')) "+
		"then json_extract(u.settings, '$.fav_photos') else '[]' end) else '[]' end) f inner join pictures x on x.id = f.value "+
		"where x.media_group = p.media_group) as favorites, "+
		"coalesce(sum(p.ai_state = 1), 0) as analyzed, "+
		"(select count(distinct t.picture_id) from picture_tags t inner join pictures q on q.id = t.picture_id "+
		"where q.media_group = p.media_group and t.kind in ('tag', 'content')) as tagged, "+
		"(select count(distinct t.value) from picture_tags t inner join pictures q on q.id = t.picture_id "+
		"where q.media_group = p.media_group and t.kind = 'person') as persons "+
		"from pictures p group by p.media_group order by p.media_group")
}

// PictureTop is a value of a picture group with its count (camera, place).
type PictureTop struct {
	Value string `db:"value"`
	Count int    `db:"count"`
}

// PictureTopValues are the most common cameras or places of a group.
func PictureTopValues(group *string, column string, limit *int) []PictureTop {
	if column != "camera" && column != "place" {
		return nil
	}

	return StructscanT[PictureTop](
		false,
		uint(*limit),
		logger.JoinStrings(
			"select ",
			column,
			" as value, count() as count from pictures ",
			"where media_group = ? and ",
			column,
			" <> '' group by ",
			column,
			" order by 2 desc limit ?",
		),
		group,
		limit,
	)
}
