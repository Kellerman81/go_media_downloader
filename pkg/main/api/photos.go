package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
)

// The Photos page: the picture groups ([[media.pictures]]) an account may
// see (picture_<name> among its media groups), as a grid by date with
// filters, a viewer, tags and persons (admins edit them) and share links.

// photoPageSize is how many pictures a grid request loads.
const photoPageSize = 120

// photoGroups are the picture groups of the account, in config order.
func photoGroups(acc *userAccess) []string {
	var out []string

	for _, g := range config.GetSettingsPictureAll() {
		if g.Name != "" && acc.AllowsGroup(config.PicturePrefix+g.Name) {
			out = append(out, g.Name)
		}
	}

	return out
}

// photoQuery is the grid's filter.
type photoQuery struct {
	Group                       string
	Search                      string
	Folder                      string
	Year, Month                 string
	Tag, Person, Content, Place string
	Camera                      string
	Fav                         bool
	Sort                        string // new (default), old, added
	IDs                         []uint // a shared selection
	Page                        int

	// restrict: the account's share of the group (pictureCond; "": all).
	restrict     string
	restrictArgs []any
	// roots: the group's root folders the account has as albums (nil: all;
	// with a share only the shared ones, not the folders around a share).
	roots []string
	// del reports whether the account may delete a picture (nil: nobody, the
	// share pages).
	del func(*database.Picture) bool
}

// limitTo restricts the query to what the account may see of the group.
func (q *photoQuery) limitTo(acc *userAccess) {
	q.restrict, q.restrictArgs = acc.pictureCond(q.Group, "p")
	q.del = acc.canDeletePicture

	if q.restrict == "" {
		return
	}

	q.roots = make([]string, 0)

	shared := shareValues(acc.sharesOf(pictureAccessName(q.Group)), "folder")
	for _, root := range photoRoots(q.Group) {
		if slices.ContainsFunc(shared, func(f string) bool { return path.Clean(f) == root }) {
			q.roots = append(q.roots, root)
		}
	}
}

// albumRoots are the root folders offered as albums.
func (q photoQuery) albumRoots() []string {
	if q.roots != nil {
		return q.roots
	}

	return photoRoots(q.Group)
}

func photoQueryOf(v url.Values) photoQuery {
	q := photoQuery{
		Group: v.Get(
			"group",
		),
		Search: strings.TrimSpace(v.Get("q")),
		Folder: v.Get("folder"),
		Year:   v.Get("year"),
		Month:  v.Get("month"),
		Tag: v.Get(
			"tag",
		),
		Person:  v.Get("person"),
		Content: v.Get("content"),
		Place:   v.Get("place"),
		Camera:  v.Get("camera"),
		Fav:     v.Get("fav") == "1",
		Sort:    v.Get("sort"),
	}

	q.Page, _ = strconv.Atoi(v.Get("page"))

	return q
}

// values is the query as URL parameters (without the page).
func (q photoQuery) values() url.Values {
	v := url.Values{}

	for k, s := range map[string]string{
		"group": q.Group, "q": q.Search, "folder": q.Folder, "year": q.Year, "month": q.Month, "tag": q.Tag, "person": q.Person,
		"content": q.Content, "place": q.Place, "camera": q.Camera, "sort": q.Sort,
	} {
		if s != "" {
			v.Set(k, s)
		}
	}

	if q.Fav {
		v.Set("fav", "1")
	}

	return v
}

// where is the SQL condition of the query (pictures as p).
func (q photoQuery) where() (string, []any) {
	conds := []string{"p.media_group = ? collate nocase"}
	args := []any{q.Group}

	if q.restrict != "" {
		conds = append(conds, q.restrict)
		args = append(args, q.restrictArgs...)
	}

	switch {
	case strings.HasPrefix(q.Folder, "/"):
		// A root folder of the group (album folders are relative to it).
		conds = append(conds, "p.location like ? escape '\\'")
		args = append(args, likeEscape(strings.TrimSuffix(q.Folder, "/"))+"/%")

	case q.Folder != "":
		conds = append(conds, "(p.folder = ? or p.folder like ? escape '\\')")
		args = append(args, q.Folder, likeEscape(q.Folder)+"/%")
	}

	if len(q.Year) == 4 {
		conds = append(conds, "substr(p.taken_at, 1, 4) = ?")
		args = append(args, q.Year)
	}

	if len(q.Month) == 2 {
		conds = append(conds, "substr(p.taken_at, 6, 2) = ?")
		args = append(args, q.Month)
	}

	for kind, v := range map[string]string{"tag": q.Tag, "person": q.Person, "content": q.Content} {
		if v != "" {
			conds = append(
				conds,
				"exists (select 1 from picture_tags t where t.picture_id = p.id and t.kind = ? and t.value = ? collate nocase)",
			)
			args = append(args, kind, v)
		}
	}

	if q.Place != "" {
		conds = append(conds, "p.place = ?")
		args = append(args, q.Place)
	}

	if q.Camera != "" {
		conds = append(conds, "p.camera = ?")
		args = append(args, q.Camera)
	}

	if q.Fav {
		conds = append(conds, "p.favorite = 1")
	}

	if len(q.IDs) > 0 {
		conds = append(conds, "p.id in (?"+strings.Repeat(",?", len(q.IDs)-1)+")")
		for _, id := range q.IDs {
			args = append(args, id)
		}
	}

	// Every word somewhere: file name, folder, place, country, camera or a tag.
	for _, w := range strings.Fields(q.Search) {
		like := "%" + likeEscape(w) + "%"

		conds = append(
			conds,
			`(p.location like ? escape '\' or p.place like ? escape '\' or p.country like ? escape '\' or p.camera like ? escape '\'
			or exists (select 1 from picture_tags t where t.picture_id = p.id and t.value like ? escape '\'))`,
		)
		args = append(args, like, like, like, like, like)
	}

	return strings.Join(conds, " and "), args
}

func (q photoQuery) order() string {
	switch q.Sort {
	case "old":
		return " order by p.taken_at, p.id"
	case "added":
		return " order by p.id desc"
	}

	return " order by p.taken_at desc, p.id desc"
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// photoColumns are database.PictureColumns of the table as p.
var photoColumns = "p." + strings.ReplaceAll(database.PictureColumns, ", ", ", p.")

// photoRows loads a page of the query.
func photoRows(q photoQuery) []database.Picture {
	where, args := q.where()

	args = append(args, photoPageSize, q.Page*photoPageSize)

	return database.StructscanT[database.Picture](
		false,
		photoPageSize,
		"select "+photoColumns+" from pictures p where "+where+q.order()+" limit ? offset ?",
		args...)
}

func photoCount(q photoQuery) int {
	where, args := q.where()
	return database.Getdatarow[int](false, "select count() from pictures p where "+where, args...)
}

// photoOf is the picture of the request's :id when the account may see its
// group; nil (after answering 404) otherwise.
func photoOf(c *gin.Context) *database.Picture {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	p, err := database.GetPicture(uint(id))
	if err != nil || p == nil || p.ID == 0 || !accessOf(c).allowsPicture(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	return p
}

// HandlePhotoThumb sends a grid picture (/admin/photos/thumb/:id).
func HandlePhotoThumb(c *gin.Context) {
	if p := photoOf(c); p != nil {
		servePhotoSize(c, p, photos.SizeGrid)
	}
}

// HandlePhotoView sends the picture for the viewer (/admin/photos/view/:id).
func HandlePhotoView(c *gin.Context) {
	if p := photoOf(c); p != nil {
		servePhotoView(c, p)
	}
}

func servePhotoSize(c *gin.Context, p *database.Picture, size string) {
	path, err := photos.Thumb(c.Request.Context(), p, size)
	if err != nil {
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "image/svg+xml", []byte(coverPlaceholder))

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(path)
}

func servePhotoView(c *gin.Context, p *database.Picture) {
	path, err := photos.ViewFile(c.Request.Context(), p)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(path)
}

// HandlePhotoOriginal sends the file itself (/admin/photos/original/:id),
// for accounts that may download.
func HandlePhotoOriginal(c *gin.Context) {
	if !accessOf(c).CanDownload() {
		c.String(http.StatusForbidden, t("downloads are not enabled for this account"))

		return
	}

	if p := photoOf(c); p != nil {
		c.Header("Content-Disposition", attachment(filepath.Base(p.Location)))
		c.File(p.Location)
	}
}

// photoInfoTag is a tag with its label (content tags in the page language).
type photoInfoTag struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Source string `json:"source"`
	Label  string `json:"label"`
}

// photoInfo is what the viewer's info panel shows.
type photoInfo struct {
	ID       uint           `json:"id"`
	Name     string         `json:"name"`
	Folder   string         `json:"folder"`
	Taken    string         `json:"taken"`
	Source   string         `json:"takenSource"`
	Width    int            `json:"width"`
	Height   int            `json:"height"`
	Size     int64          `json:"size"`
	Camera   string         `json:"camera"`
	Lens     string         `json:"lens"`
	Place    string         `json:"place"`
	Country  string         `json:"country"`
	Lat      *float64       `json:"lat"`
	Lon      *float64       `json:"lon"`
	Rating   int            `json:"rating"`
	Favorite bool           `json:"favorite"`
	Tags     []photoInfoTag `json:"tags"`
	Path     string         `json:"path,omitempty"` // admins only
}

// HandlePhotoInfo answers a picture's details (/admin/photos/info/:id).
func HandlePhotoInfo(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	place := p.Place
	if place == "-" {
		place = ""
	}

	info := photoInfo{
		ID:       p.ID,
		Name:     filepath.Base(p.Location),
		Folder:   p.Folder,
		Taken:    p.TakenAt,
		Source:   p.TakenSource,
		Width:    p.Width,
		Height:   p.Height,
		Size:     p.FileSize,
		Camera:   p.Camera,
		Lens:     p.Lens,
		Place:    place,
		Country:  p.Country,
		Lat:      p.Latitude,
		Lon:      p.Longitude,
		Rating:   p.Rating,
		Favorite: p.Favorite,
		Tags:     make([]photoInfoTag, 0),
	}

	for _, tg := range database.PictureTags(p.ID) {
		label := tg.Value
		if tg.Kind == "content" {
			label = contentLabel(tg.Value)
		}

		info.Tags = append(
			info.Tags,
			photoInfoTag{Kind: tg.Kind, Value: tg.Value, Source: tg.Source, Label: label},
		)
	}

	if accessOf(c).Admin() {
		info.Path = p.Location
	}

	c.JSON(http.StatusOK, info)
}

// photoIDs are the pictures of the form's id fields that the account may
// see.
func photoIDs(c *gin.Context) []uint {
	acc := accessOf(c)

	var ids []uint

	for _, s := range c.PostFormArray("id") {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}

		if p, err := database.GetPicture(
			uint(n),
		); err == nil && p != nil && p.ID > 0 &&
			acc.allowsPicture(p) {
			ids = append(ids, p.ID)
		}
	}

	return ids
}

// photoTagKinds are the kinds of tags that can be set by hand.
var photoTagKinds = []string{"tag", "person", "content"}

// HandlePhotoTag adds or removes a tag of pictures (/admin/photos/tag: id
// (several), kind, value, remove=1), admins only.
func HandlePhotoTag(c *gin.Context) {
	kind, value := c.PostForm("kind"), strings.TrimSpace(c.PostForm("value"))
	ids := photoIDs(c)

	if !accessOf(c).Admin() || !slices.Contains(photoTagKinds, kind) || value == "" ||
		len(value) > 100 ||
		len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture or tag")})

		return
	}

	if c.PostForm("remove") == "1" {
		database.RemovePictureTag(ids, kind, value)
	} else {
		database.AddPictureTag(ids, kind, value)
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "count": len(ids)})
}

// HandlePhotoFavorite marks pictures as favorites (/admin/photos/favorite:
// id (several), on=1), admins only.
func HandlePhotoFavorite(c *gin.Context) {
	ids := photoIDs(c)
	if !accessOf(c).Admin() || len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture")})

		return
	}

	database.SetPictureFavorite(ids, c.PostForm("on") == "1")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoDelete deletes a picture's file and its entry
// (/admin/photos/delete/:id): admins any, accounts that upload the ones in
// their own album.
func HandlePhotoDelete(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	acc := accessOf(c)
	if !acc.canDeletePicture(p) {
		c.JSON(http.StatusForbidden, gin.H{"error": t("You may not delete this picture.")})

		return
	}

	if err := os.Remove(p.Location); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Logtype("error", 0).Err(err).Str("file", p.Location).Msg("Photos: delete")
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	database.DeletePictures([]uint{p.ID})
	logger.Logtype("info", 0).
		Str("user", accName(acc)).
		Str("file", p.Location).
		Msg("Photos: picture deleted")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoScan starts a scan of all picture groups (/admin/photos/scan),
// admins only; GET answers the state.
func HandlePhotoScan(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		if !accessOf(c).Admin() {
			c.JSON(http.StatusForbidden, gin.H{"error": "admins only"})

			return
		}

		if !photos.Scanning() {
			go photos.ScanAll(context.Background())
		}
	}

	c.JSON(http.StatusOK, gin.H{"running": photos.Scanning(), "last": photos.LastScan()})
}

// photoShareSelection is what a picture share link shows: a group with a
// filter (new pictures matching it appear) or chosen pictures.
type photoShareSelection struct {
	Group   string `json:"group"`
	Filter  string `json:"filter,omitempty"` // URL parameters of photoQuery
	IDs     []uint `json:"ids,omitempty"`
	Allowed bool   `json:"download"` // originals may be downloaded
}

func (s photoShareSelection) query() photoQuery {
	v, _ := url.ParseQuery(s.Filter)
	q := photoQueryOf(v)

	q.Group, q.IDs, q.Page = s.Group, s.IDs, 0

	return q
}

// HandlePhotoShare creates a share link of pictures (/admin/photos/share:
// group, filter or id (several), title, expires, password), admins only.
func HandlePhotoShare(c *gin.Context) {
	acc := accessOf(c)
	group := c.PostForm("group")

	if config.GetSettingsPicture(group) == nil ||
		(!acc.Admin() && (!acc.CanShare() || !acc.AllowsGroup(config.PicturePrefix+group))) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture group")})

		return
	}

	// Originals only for links of accounts that may download them.
	sel := photoShareSelection{
		Group:   group,
		Allowed: c.PostForm("download") != "0" && (acc.Admin() || acc.CanDownload()),
	}
	if ids := photoIDs(c); len(ids) > 0 {
		sel.IDs = ids
	} else {
		v, _ := url.ParseQuery(c.PostForm("filter"))
		v.Del("group")
		v.Del("page")

		sel.Filter = v.Encode()

		// With part of the group the view is shared as its pictures: a
		// filter would show the link the whole group.
		if !acc.wholeGroup(config.PicturePrefix + group) {
			q := sel.query()
			q.limitTo(acc)

			where, args := q.where()

			sel.IDs = database.GetrowsN[uint](
				false,
				2000,
				"select p.id from pictures p where "+where+" order by p.taken_at desc limit 2000",
				args...)
			sel.Filter = ""

			if len(sel.IDs) == 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": t("No pictures to share")})

				return
			}
		}
	}

	if photoCount(sel.query()) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("No pictures to share")})

		return
	}

	exp, ok := shareExpiry(c.PostForm("expires"), time.Now().UTC())
	if !ok {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Choose when the link expires (at most a year)")},
		)

		return
	}

	b := jsonValue(sel)

	title := strings.TrimSpace(c.PostForm("title"))
	if title == "" {
		title = group
	}

	s := database.ShareLink{
		Token:     newShareToken(),
		Kind:      shareKindPictures,
		Title:     title,
		ExpiresAt: exp.Format(database.ShareTimeFormat),
		CreatedBy: acc.Name,
		Selection: string(b),
	}

	if pw := c.PostForm("password"); pw != "" {
		var err error

		if s.PasswordHash, err = database.HashSharePassword(pw); err != nil {
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("The password needs at least 4 characters")},
			)

			return
		}
	}

	if err := database.AddShareLink(&s); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"url": shareURL(c, s.Token), "expires": exp.Unix()})
}

// photoRoots are the group's root folders, each once.
func photoRoots(group string) []string {
	var out []string

	for _, r := range pictureRoots(group) {
		if r != "/" && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}

	return out
}

// photoFolderLabel is an album's name in the album choice: a root folder
// by its name.
func photoFolderLabel(folder string) string {
	if strings.HasPrefix(folder, "/") {
		return tf("%s (whole folder)", path.Base(folder))
	}

	return folder
}

// photoFacet is a value to filter by with its number of pictures.
type photoFacet struct {
	Value string `db:"value"`
	Count int    `db:"n"`
}

// photoFacets are the filter choices of the query's group (as far as the
// account may see it).
func photoFacets(pq photoQuery) map[string][]photoFacet {
	cond, base := "p.media_group = ? collate nocase", []any{pq.Group}
	if pq.restrict != "" {
		cond += " and " + pq.restrict

		base = append(base, pq.restrictArgs...)
	}

	q := func(sql string, args ...any) []photoFacet {
		return database.StructscanT[photoFacet](
			false,
			64,
			sql,
			append(slices.Clone(base), args...)...)
	}

	tags := func(kind string) []photoFacet {
		return q(
			`select t.value as value, count() as n from picture_tags t join pictures p on p.id = t.picture_id
			where `+cond+` and t.kind = ? group by t.value collate nocase order by n desc, value limit 500`,
			kind,
		)
	}

	// The group's root folders come first: as a whole, they are albums too.
	var folders []photoFacet

	for _, root := range pq.albumRoots() {
		n := database.Getdatarow[int](
			false,
			"select count() from pictures p where "+cond+" and p.location like ? escape '\\'",
			append(slices.Clone(base), likeEscape(root)+"/%")...,
		)
		if n > 0 {
			folders = append(folders, photoFacet{Value: root, Count: n})
		}
	}

	folders = append(folders, q(
		`select folder as value, count() as n from pictures p where `+cond+` and folder != ''
		group by folder order by folder collate nocase`,
	)...)

	return map[string][]photoFacet{
		"folder": folders,
		"year": q(
			`select substr(taken_at, 1, 4) as value, count() as n from pictures p where ` + cond + ` and taken_at != ''
			group by value order by value desc`,
		),
		"place": q(
			`select place as value, count() as n from pictures p where ` + cond + ` and place not in ('', '-')
			group by place order by n desc, place limit 500`,
		),
		"camera": q(
			`select camera as value, count() as n from pictures p where ` + cond + ` and camera != ''
			group by camera order by n desc limit 200`,
		),
		"tag":     tags("tag"),
		"person":  tags("person"),
		"content": tags("content"),
	}
}

// photoFileExists: the picture's file is still there (shared originals).
func photoFileExists(p *database.Picture) bool {
	st, err := os.Stat(p.Location)
	return err == nil && !st.IsDir()
}

// photoScanJob scans the picture groups (Scheduled Jobs: "Scan Photos",
// every photo_scan_hours).
const photoScanJob = "ScanPhotos"

func init() {
	utils.RegisterGlobalJob(photoScanJob, func(ctx context.Context) error {
		if len(config.GetSettingsPictureAll()) > 0 {
			photos.ScanAll(ctx)
		}

		return nil
	})
}
