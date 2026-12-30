package api

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/nominatim"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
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

	items := config.GetSettingsPictureAll()
	for itemIndex := range items {
		g := items[itemIndex]
		if g.Name != "" && acc.AllowsGroup(logger.JoinStrings(config.PicturePrefix, g.Name)) {
			out = append(out, g.Name)
		}
	}

	return out
}

// photoQuery is the grid's filter.
type photoQuery struct {
	// Lang is the language the labels are shown in (their sort order).
	Lang string
	// User is whose favorites the grid marks and filters ("": a share link).
	User   string
	Group  string
	Search string
	// The filters of several values each (any of them).
	Folder                      []string
	Year, Month                 []string
	Tag, Person, Content, Place []string
	Camera                      []string
	Res                         []string // photoResolutions
	Fav                         bool
	Pano                        bool // only panoramas (photoPanoramaSQL)
	// From the map: the pictures of a country, or of an area.
	Country string
	Area    *photoArea
	// AlbumID: the pictures chosen into an album (palbum=).
	AlbumID uint
	// ViewAlbum: the pictures of an album whose filter the account may not
	// see, as it names a place or camera (valbum=).
	ViewAlbum uint
	Sort      string // new (default), old, added
	By        string // the date headings: month (""), week or day
	IDs       []uint // a shared selection
	Page      int

	// noInfo: the account may not see places and cameras; the choices and the
	// search leave them out.
	noInfo bool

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
	q.noInfo = !acc.CanSeePhotoInfo()

	if q.restrict == "" {
		return
	}

	q.roots = make([]string, 0)

	shared := shareValues(acc.sharesOf(pictureAccessName(q.Group)), "folder")
	items := photoRoots(q.Group)

	for itemIndex := range items {
		root := items[itemIndex]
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

// usesInfo reports whether the query filters by place or camera.
func (q *photoQuery) usesInfo() bool {
	return len(q.Place) > 0 || len(q.Camera) > 0 || q.Country != "" || q.Area != nil
}

// photoQueryFor is the query of an account's request: without the filters
// by place and camera for an account that may not see them.
func photoQueryFor(acc *userAccess, v url.Values) photoQuery {
	q := photoQueryOf(v)
	if acc.CanSeePhotoInfo() {
		return q
	}

	if id := v.Get("valbum"); id != "" {
		a := albumByID(acc, id)
		if a == nil || !strings.EqualFold(a.MediaGroup, q.Group) {
			q.IDs = []uint{0} // none

			return q
		}

		album := albumQuery(acc, a, q.Lang)

		album.Page = q.Page
		album.By = q.By

		return album
	}

	q.Place, q.Camera, q.Country, q.Area = nil, nil, "", nil

	return q
}

func photoQueryOf(v url.Values) photoQuery {
	q := photoQuery{
		Group: v.Get(
			"group",
		),
		Search:  strings.TrimSpace(v.Get("q")),
		Folder:  filterValues(v["folder"]),
		Year:    filterValues(v["year"]),
		Month:   filterValues(v["month"]),
		Tag:     filterValues(v["tag"]),
		Person:  filterValues(v["person"]),
		Content: filterValues(v["content"]),
		Place:   filterValues(v["place"]),
		Camera:  filterValues(v["camera"]),
		Res:     filterValues(v["res"]),
		Fav:     v.Get("fav") == "1",
		Pano:    v.Get("pano") == "1",
		Country: strings.TrimSpace(v.Get("country")),
		Area:    photoAreaOf(v.Get("area")),
		Sort:    v.Get("sort"),
	}

	if by := v.Get("by"); by == "week" || by == "day" {
		q.By = by
	}

	q.Page, _ = strconv.Atoi(v.Get("page"))

	if id, err := strconv.ParseUint(v.Get("palbum"), 10, 64); err == nil {
		q.AlbumID = uint(id)
	}

	return q
}

// values is the query as URL parameters (without the page).
func (q photoQuery) values() url.Values {
	v := url.Values{}

	if q.ViewAlbum > 0 {
		v.Set("group", q.Group)
		v.Set("valbum", strconv.FormatUint(uint64(q.ViewAlbum), 10))

		if q.By != "" {
			v.Set("by", q.By)
		}

		return v
	}

	for mapKey, s := range map[string]string{
		"group": q.Group, "q": q.Search, "sort": q.Sort, "by": q.By, "country": q.Country, "area": areaValue(q.Area),
	} {
		if s != "" {
			v.Set(mapKey, s)
		}
	}

	for filterKey, s := range q.filters() {
		if len(s) > 0 {
			v[filterKey] = s
		}
	}

	if q.Fav {
		v.Set("fav", "1")
	}

	if q.Pano {
		v.Set("pano", "1")
	}

	if q.AlbumID > 0 {
		v.Set("palbum", strconv.FormatUint(uint64(q.AlbumID), 10))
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

	if len(q.Folder) > 0 {
		var ors []string

		items := q.Folder
		for itemIndex := range items {
			f := items[itemIndex]
			if strings.HasPrefix(f, "/") {
				// A root folder of the group (album folders are relative to it).
				ors = append(ors, "p.location like ? escape '\\'")
				args = append(
					args,
					logger.JoinStrings(likeEscape(strings.TrimSuffix(f, "/")), "/%"),
				)

				continue
			}

			ors = append(ors, "p.folder = ? or p.folder like ? escape '\\'")
			args = append(args, f, logger.JoinStrings(likeEscape(f), "/%"))
		}

		conds = append(conds, logger.JoinStrings("(", logger.JoinStringsSep(ors, " or "), ")"))
	}

	in := func(expr string, values []string, size int) {
		var list []any

		for valueIndex := range values {
			v := values[valueIndex]
			if size == 0 || len(v) == size {
				list = append(list, v)
			}
		}

		if len(list) > 0 {
			conds = append(
				conds,
				logger.JoinStrings(expr, " in (?", strings.Repeat(",?", len(list)-1), ")"),
			)
			args = append(args, list...)
		}
	}

	in("substr(p.taken_at, 1, 4)", q.Year, 4)
	in("substr(p.taken_at, 6, 2)", q.Month, 2)
	in("p.place", q.Place, 0)

	if q.Country != "" {
		conds = append(conds, "p.country = ? and p.latitude is not null")
		args = append(args, q.Country)
	}

	if q.Area != nil {
		c, a := q.Area.cond()

		conds = append(conds, c)
		args = append(args, a...)
	}

	if q.AlbumID > 0 {
		conds = append(
			conds,
			"p.id in (select picture_id from picture_album_items where album_id = ?)",
		)
		args = append(args, q.AlbumID)
	}

	in("p.camera", q.Camera, 0)
	in(photoResolutionSQL, q.Res, 0)

	if q.Pano {
		conds = append(conds, photoPanoramaSQL)
	}

	// Several values of a kind: pictures with any of them.
	kinds := []string{"tag", "person", "content"}
	for kindIndex := range kinds {
		kind := kinds[kindIndex]
		values := q.filters()[kind]

		if len(values) == 0 {
			continue
		}

		conds = append(
			conds,
			logger.JoinStrings(
				"exists (select 1 from picture_tags t where t.picture_id = p.id and t.kind = ? and t.value collate nocase in (?",
				strings.Repeat(
					",?",
					len(values)-1,
				),
				"))",
			),
		)

		args = append(args, kind)
		for valueIndex2 := range values {
			v := values[valueIndex2]

			args = append(args, v)
		}
	}

	// The account's favorites (settings fav_photos).
	if q.Fav {
		conds = append(conds, "p.id in (select value from json_each(?))")

		user := q.User

		args = append(args, itemFavoritesJSON(&user, new(favPhotosKey)))
	}

	if len(q.IDs) > 0 {
		conds = append(
			conds,
			logger.JoinStrings("p.id in (?", strings.Repeat(",?", len(q.IDs)-1), ")"),
		)
		for idIndex := range q.IDs {
			args = append(args, q.IDs[idIndex])
		}
	}

	// Every word somewhere: file name, folder, place, country, camera or a tag.
	entries := strings.Fields(q.Search)
	for entryIndex := range entries {
		w := entries[entryIndex]
		like := logger.JoinStrings("%", likeEscape(w), "%")

		if q.noInfo {
			conds = append(
				conds,
				`(p.location like ? escape '\'
				or exists (select 1 from picture_tags t where t.picture_id = p.id and t.value like ? escape '\'))`,
			)
			args = append(args, like, like)

			continue
		}

		conds = append(
			conds,
			`(p.location like ? escape '\' or p.place like ? escape '\' or p.country like ? escape '\' or p.camera like ? escape '\'
			or exists (select 1 from picture_tags t where t.picture_id = p.id and t.value like ? escape '\'))`,
		)
		args = append(args, like, like, like, like, like)
	}

	return logger.JoinStringsSep(conds, " and "), args
}

// filters are the query's filters of several values by parameter name.
func (q photoQuery) filters() map[string][]string {
	return map[string][]string{
		"folder": q.Folder, "year": q.Year, "month": q.Month, "tag": q.Tag, "person": q.Person,
		"content": q.Content, "place": q.Place, "camera": q.Camera, "res": q.Res,
	}
}

// filterValues are a filter parameter's values without the empty ones and
// repeats.
func filterValues(v []string) []string {
	var out []string

	for elementIndex := range v {
		s := v[elementIndex]
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	return out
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
var photoColumns = logger.JoinStrings(
	"p.",
	strings.ReplaceAll(database.PictureColumns, ", ", ", p."),
)

// photoRows loads a page of the query.
func photoRows(q photoQuery) []database.Picture {
	where, args := q.where()

	args = append(args, photoPageSize, q.Page*photoPageSize)

	rows := database.StructscanT[database.Picture](
		false,
		photoPageSize,
		logger.JoinStrings(
			"select ",
			photoColumns,
			" from pictures p where ",
			where,
			q.order(),
			" limit ? offset ?",
		),
		args...)

	// Favorite is the account's (none on a share link).
	favs := make(map[uint]bool)
	if q.User != "" {
		user := q.User

		favs = itemFavoriteSet(&user, new(favPhotosKey))
	}

	for rowIndex := range rows {
		rows[rowIndex].Favorite = favs[rows[rowIndex].ID]
	}

	return rows
}

func photoCount(q photoQuery) int {
	where, args := q.where()

	return database.Getdatarow[int](
		false,
		logger.JoinStrings("select count() from pictures p where ", where),
		args...)
}

// photoOf is the picture of the request's :id when the account may see its
// group; nil (after answering 404) otherwise.
func photoOf(c *gin.Context) *database.Picture {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	p, err := database.GetPicture(new(uint(id)))
	if err != nil || p == nil || p.ID == 0 || !accessOf(c).allowsPicture(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	return p
}

// HandlePhotoThumb sends a grid picture (/photos/thumb/:id).
func HandlePhotoThumb(c *gin.Context) {
	if p := photoOf(c); p != nil {
		servePhotoSize(c, p, photos.SizeGrid)
	}
}

// photoHidesFile reports whether the account gets a made picture where others
// get the file: it may not see place and camera, and the file may hold them.
func photoHidesFile(acc *userAccess, p *database.Picture) bool {
	return !acc.CanSeePhotoInfo() && !strings.EqualFold(filepath.Ext(p.Location), ".gif")
}

// HandlePhotoView sends the picture for the viewer (/photos/view/:id).
func HandlePhotoView(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	if photoHidesFile(accessOf(c), p) {
		servePhotoMade(c, p)

		return
	}

	servePhotoView(c, p)
}

// servePhotoVideo sends a video to play on a page without a login: a copy
// that doesn't say where and with what it was taken.
func servePhotoVideo(c *gin.Context, p *database.Picture) {
	file, err := photos.PlainVideoFile(c.Request.Context(), p.Location)
	if err != nil {
		if c.Request.Context().Err() == nil {
			logger.Media(logger.MediaPhotos).
				Err(err).
				Str("file", p.Location).
				Msg("video copy without its place failed")
		}

		c.Header("Cache-Control", "no-store")
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.File(file)
}

// servePhotoMade is servePhotoView without ever sending the file itself,
// which may carry its place and camera along: for accounts that may not see
// them and the pages without a login.
func servePhotoMade(c *gin.Context, p *database.Picture) {
	// Animated, and without such data.
	if strings.EqualFold(filepath.Ext(p.Location), ".gif") {
		servePhotoView(c, p)

		return
	}

	size := photos.SizeView
	if photos.ScreenPicture(p) && c.Query("full") != "1" {
		size = photos.SizeScreen
	}

	servePhotoSize(c, p, size)
}

// HandlePhotoLive sends the clip of a live photo (/photos/live/:id).
func HandlePhotoLive(c *gin.Context) {
	if p := photoOf(c); p != nil {
		servePhotoLive(c, p)
	}
}

// editPhotoOf is photoOf for the calls of the picture editor: nil (answered)
// for an account that may not edit pictures.
func editPhotoOf(c *gin.Context) *database.Picture {
	if !accessOf(c).CanEditPhotos() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Your account may not edit pictures.")})

		return nil
	}

	return photoOf(c)
}

// HandlePhotoLiveFrames lists the times of the frames of a live photo's
// clip (/photos/live/:id/frames).
func HandlePhotoLiveFrames(c *gin.Context) {
	p := editPhotoOf(c)
	if p == nil {
		return
	}

	times, err := photos.LiveFrames(c.Request.Context(), p.Location)
	if err != nil {
		photoFrameError(c, p, err)

		return
	}

	c.JSON(http.StatusOK, gin.H{"times": times})
}

// HandlePhotoLiveFrame saves a frame of a live photo's clip as a picture of
// its own next to it, "<name> (frame 12).jpg" (POST /photos/live/:id/frame:
// frame, from 0), for accounts that may edit pictures.
func HandlePhotoLiveFrame(c *gin.Context) {
	p := editPhotoOf(c)
	if p == nil {
		return
	}

	g := config.GetSettingsPicture(p.MediaGroup)
	n, err := strconv.Atoi(c.PostForm("frame"))

	if g == nil || err != nil || n < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Choose a frame.")})

		return
	}

	base := strings.TrimSuffix(p.Location, filepath.Ext(p.Location))
	path := convert.FreeName(logger.JoinStrings(base, " (frame ", strconv.Itoa(n+1), ")"), ".jpg")

	if err := photos.SaveLiveFrame(c.Request.Context(), p.Location, n, path); err != nil {
		photoFrameError(c, p, err)

		return
	}

	// Like an edited copy: the original's file time.
	if fi, err := os.Stat(p.Location); err == nil {
		_ = os.Chtimes(path, time.Now(), fi.ModTime())
	}

	addPictureCopy(c, g, p, path, "frame of a live photo saved")
}

func photoFrameError(c *gin.Context, p *database.Picture, err error) {
	if c.Request.Context().Err() == nil {
		logger.Media(logger.MediaPhotos).Err(err).Str("file", p.Location).Msg("live photo frame failed")
	}

	c.JSON(http.StatusUnprocessableEntity, gin.H{"error": t("The frame could not be read from the clip.")})
}

// servePhotoLive sends the clip of a live photo as an MP4, for the Photos
// page and the shared links, galleries and public albums. ?warm=1 only
// converts it, in the background, for the viewer's neighbours: converting
// an iPhone clip takes 1-3 s, so the next one is ready when the viewer
// steps there.
func servePhotoLive(c *gin.Context, p *database.Picture) {
	if c.Query("warm") == "1" {
		warmLiveClip(p.Location)
		c.Status(http.StatusNoContent)

		return
	}

	file, err := photos.LiveClipFile(c.Request.Context(), p.Location)
	if err != nil {
		if c.Request.Context().Err() == nil {
			logger.Media(logger.MediaPhotos).
				Err(err).
				Str("file", p.Location).
				Msg("live photo clip failed")
		}

		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(file)
}

// liveWarmSlots limits the background conversions of warmLiveClip; a warm
// request finding them taken is dropped (the clip converts when shown).
var liveWarmSlots = make(chan struct{}, 2)

// warmLiveClip converts the clip of a live photo into the cache in the
// background unless it is there already.
func warmLiveClip(location string) {
	if photos.LiveClipCached(location) {
		return
	}

	select {
	case liveWarmSlots <- struct{}{}:
	default:
		return
	}

	go func() {
		defer func() { <-liveWarmSlots }()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		if _, err := photos.LiveClipFile(ctx, location); err != nil {
			logger.Media(logger.MediaPhotos).
				Err(err).
				Str("file", location).
				Msg("live photo clip warm-up failed")
		}
	}()
}

// castPhotoDirect reports whether a Chromecast gets the original file: what
// the viewer shows as it is, except AVIF, which older devices don't show.
func castPhotoDirect(acc *userAccess, p *database.Picture) bool {
	return !photoHidesFile(acc, p) && photos.ViewDirect(p) && !strings.EqualFold(filepath.Ext(p.Location), ".avif")
}

// HandlePhotoCast prepares a picture for a Chromecast
// (/photos/cast/:id): the URL the device loads (relative to base,
// empty: the page's address), signed for the account and this picture like
// the player's cast URLs, and its type.
func HandlePhotoCast(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	id := strconv.FormatUint(uint64(p.ID), 10)

	token := newCastToken(accessOf(c).Name, "photo", id, time.Now().Add(castTokenTTL))
	if token == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": t("unknown account")})

		return
	}

	typ := "image/webp"
	if castPhotoDirect(accessOf(c), p) {
		// .jpe and .jfif aren't in Go's built-in table.
		if typ = mime.TypeByExtension(strings.ToLower(filepath.Ext(p.Location))); typ == "" {
			typ = "image/jpeg"
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"base": strings.TrimRight(config.GetSettingsGeneral().CastURL, "/"),
		"url":  logger.JoinStrings("/cast/", token, "/photo/", id, "/view"),
		"type": typ,
	})
}

// HandleCastPhoto is a picture for the device
// (/cast/:token/photo/:id/view).
func HandleCastPhoto(c *gin.Context) {
	if c.Param("kind") != "photo" {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !castAuth(c) {
		return
	}

	p := photoOf(c)
	if p == nil {
		return
	}

	if castPhotoDirect(accessOf(c), p) {
		c.Header("Cache-Control", "private, max-age=604800")
		c.File(p.Location)

		return
	}

	servePhotoSize(c, p, photos.SizeView)
}

func servePhotoSize(c *gin.Context, p *database.Picture, size string) {
	file, err := photos.Thumb(c.Request.Context(), p, size)
	if err != nil {
		if c.Request.Context().Err() == nil && !errors.Is(err, photos.ErrThumbFailedBefore) {
			logger.Media(logger.MediaPhotos).
				Err(err).
				Str("file", p.Location).
				Str("size", size).
				Msg("thumbnail failed")
		}

		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "image/svg+xml", []byte(coverPlaceholder))

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(file)
}

// servePhotoView sends the viewer's picture: one the size of a screen, with
// ?full=1 (zoomed in) all there is.
func servePhotoView(c *gin.Context, p *database.Picture) {
	view := photos.ScreenFile
	if c.Query("full") == "1" {
		view = photos.ViewFile
	}

	file, err := view(c.Request.Context(), p)
	if err != nil {
		if c.Request.Context().Err() == nil {
			logger.Media(logger.MediaPhotos).
				Err(err).
				Str("file", p.Location).
				Msg("viewer picture failed")
		}

		c.Header("Cache-Control", "no-store")
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(file)
}

// HandlePhotoOriginal sends the file itself (/photos/original/:id),
// for accounts that may download. edit=1: for the editor, which works on
// it also without the download right and where downloads are switched off.
func HandlePhotoOriginal(c *gin.Context) {
	p := photoOf(c)
	if p == nil {
		return
	}

	if c.Query("edit") == "1" && accessOf(c).CanEditPhotos() {
		c.File(p.Location)

		return
	}

	if !refuseGroupDownload(c, pictureAccessName(p.MediaGroup)) {
		c.Header("Content-Disposition", attachment(filepath.Base(p.Location)))
		c.File(p.Location)
	}
}

// HandlePhotoZip sends chosen pictures of a group as one ZIP (/photos/zip:
// group, id), for accounts that may download.
func HandlePhotoZip(c *gin.Context) {
	acc := accessOf(c)

	q := photoQuery{Group: c.PostForm("group")}
	if !slices.Contains(photoGroups(acc), q.Group) {
		c.String(http.StatusNotFound, t("Unknown picture group"))

		return
	}

	if refuseGroupDownload(c, pictureAccessName(q.Group)) {
		return
	}

	ids := c.PostFormArray("id")
	for i := range ids {
		if n, err := strconv.ParseUint(ids[i], 10, 64); err == nil && n > 0 {
			q.IDs = append(q.IDs, uint(n))
		}
	}

	q.limitTo(acc)

	// Without ids the query would be the whole group.
	if len(q.IDs) == 0 || photoCount(q) == 0 {
		c.String(http.StatusNotFound, t("No pictures here."))

		return
	}

	writePhotoZip(c, q, logger.JoinStrings(
		collectionDisplayName(config.GetSettingsPicture(q.Group), q.Group),
		" ", time.Now().Format("2006-01-02"),
	))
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
	Manual   bool           `json:"locationManual,omitempty"`
	Rating   int            `json:"rating"`
	Favorite bool           `json:"favorite"`
	Tags     []photoInfoTag `json:"tags"`
	Path     string         `json:"path,omitempty"` // admins only
	// Faces the AI found, with the known names to pick from (admins only).
	Faces []photoInfoFace `json:"faces,omitempty"`
	Names []string        `json:"names,omitempty"`
	// The diary's notes on the picture, its day and its album.
	Notes *photoNotes `json:"notes,omitempty"`
	// PublicHidden: hidden from the public albums (admins, photo_public).
	PublicHidden *bool `json:"publicHidden,omitempty"`
	// Feedback: what visitors of public albums, galleries and share links
	// left; nil when nothing.
	Feedback *photoFeedback `json:"feedback,omitempty"`
}

// photoInfoFace is a face of the picture: Name "" is an unknown person,
// Group the faces of its person.
type photoInfoFace struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Group int    `json:"group"`
}

// HandlePhotoInfo answers a picture's details (/photos/info/:id).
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
		Manual:   p.LocationManual,
		Rating:   p.Rating,
		Favorite: itemFavoriteSet(new(accName(accessOf(c))), new(favPhotosKey))[p.ID],
		Tags:     make([]photoInfoTag, 0),
		Notes:    pictureNotesFor(accessOf(c), p),
		Feedback: photoFeedbackOf(&p.ID, accessOf(c).Admin()),
	}

	if !accessOf(c).CanSeePhotoInfo() {
		info.Camera, info.Lens, info.Place, info.Country = "", "", "", ""
		info.Lat, info.Lon, info.Manual = nil, nil, false
	}

	tgs := database.PictureTags(&p.ID)
	for tgIndex := range tgs {
		tg := tgs[tgIndex]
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

		if photoPublicOn() {
			hidden := database.PicturePublicIsHidden(&p.ID)

			info.PublicHidden = &hidden
		}

		items := database.PictureFacesOf(&p.ID)
		for itemIndex := range items {
			f := items[itemIndex]

			info.Faces = append(info.Faces, photoInfoFace{ID: f.ID, Name: f.Name, Group: f.Group})
		}

		if len(info.Faces) > 0 {
			values := database.PicturePersons()
			for valueIndex := range values {
				ps := values[valueIndex]
				if ps.Name != "" {
					info.Names = append(info.Names, ps.Name)
				}
			}
		}
	}

	c.JSON(http.StatusOK, info)
}

// photoIDs are the pictures of the form's id fields that the account may
// see.
func photoIDs(c *gin.Context) []uint {
	acc := accessOf(c)

	var ids []uint

	items := c.PostFormArray("id")
	for itemIndex := range items {
		s := items[itemIndex]

		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}

		if p, err := database.GetPicture(
			new(uint(n)),
		); err == nil && p != nil && p.ID > 0 &&
			acc.allowsPicture(p) {
			ids = append(ids, p.ID)
		}
	}

	return ids
}

// photoTagKinds are the kinds of tags that can be set by hand.
var photoTagKinds = []string{"tag", "person", "content"}

// HandlePhotoTag adds or removes a tag of pictures (/photos/tag: id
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
		database.RemovePictureTag(ids, &kind, &value)
	} else {
		database.AddPictureTag(ids, &kind, &value)
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "count": len(ids)})
}

// HandlePhotoPlaces finds places by name for setting a position
// (/photos/places?q=, admins).
func HandlePhotoPlaces(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if !accessOf(c).Admin() || q == "" || len(q) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Enter a place.")})

		return
	}

	hits, err := nominatim.Search(c.Request.Context(), q, requestLanguage(c), 8)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"places": hits})
}

// HandlePhotoPosition sets the position of pictures by hand
// (/photos/position: id (several), lat, lon, name: the searched
// place, named when the position has none), or with clear=1 drops it so
// the files' own is read again. Admins.
func HandlePhotoPosition(c *gin.Context) {
	ids := photoIDs(c)
	if !accessOf(c).Admin() || len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture")})

		return
	}

	if c.PostForm("clear") == "1" {
		database.ClearPicturesPosition(ids)
		c.JSON(http.StatusOK, gin.H{"ok": true, "count": len(ids)})

		return
	}

	lat, err1 := strconv.ParseFloat(c.PostForm("lat"), 64)
	lon, err2 := strconv.ParseFloat(c.PostForm("lon"), 64)

	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Choose a place on the map or in the search.")},
		)

		return
	}

	place, country := photos.PlaceOf(c.Request.Context(), lat, lon)
	if place == "" {
		// The search's name: its first part ("Eiffel Tower, Paris, France").
		name, _, _ := strings.Cut(strings.TrimSpace(c.PostForm("name")), ",")

		place = cmp.Or(strings.TrimSpace(name), "-")
	}

	database.SetPicturesPosition(ids, &lat, &lon, &place, &country)
	c.JSON(http.StatusOK, gin.H{"ok": true, "count": len(ids), "place": place, "country": country})
}

// HandlePhotoFavorite marks pictures as favorites of the account
// (/photos/favorite: id (several), on=1), of groups it sees.
func HandlePhotoFavorite(c *gin.Context) {
	ids := photoIDs(c)
	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture")})

		return
	}

	if err := setItemFavorites(
		new(accName(accessOf(c))),
		new(favPhotosKey),
		ids,
		c.PostForm("on") == "1",
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoDelete deletes a picture's file and its entry
// (/photos/delete/:id): admins any, accounts that upload the ones in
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

	if err := deletePicture(p, accName(acc)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoDeleteMany deletes the chosen pictures (/photos/delete: id
// repeated) with the rules of HandlePhotoDelete for each; pictures the
// account may not delete are skipped. Answers the deleted ids.
func HandlePhotoDeleteMany(c *gin.Context) {
	acc := accessOf(c)
	by := accName(acc)
	deleted := make([]uint, 0)
	skipped := 0

	var lastErr error

	items := c.PostFormArray("id")
	for itemIndex := range items {
		s := items[itemIndex]

		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}

		p, err := database.GetPicture(new(uint(n)))
		if err != nil || p == nil || p.ID == 0 || !acc.allowsPicture(p) ||
			!acc.canDeletePicture(p) {
			skipped++

			continue
		}

		if err := deletePicture(p, by); err != nil {
			lastErr = err
			skipped++

			continue
		}

		deleted = append(deleted, p.ID)
	}

	if len(deleted) == 0 && lastErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": lastErr.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": deleted, "skipped": skipped})
}

// deletePicture deletes a picture's file and its entry (by: the account,
// for the log).
func deletePicture(p *database.Picture, by string) error {
	if err := os.Remove(p.Location); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Logtype("error", 1).Err(err).Str("file", p.Location).Msg("Photos: delete")

		return err
	}

	database.DeletePictures([]uint{p.ID})
	logger.Logtype("info", 1).
		Str("user", by).
		Str("file", p.Location).
		Msg("Photos: picture deleted")

	return nil
}

// HandlePhotoScan starts a scan of all picture groups (/photos/scan),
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

// photoDiaryTripShare is the trip of acc's diary that starts on from, to
// share.
func photoDiaryTripShare(acc *userAccess, group, from string) (*photoDiaryShare, bool) {
	q := photoQuery{Group: group}
	q.limitTo(acc)

	user := accName(acc)

	trs := photoTrips(photoDiaryAllDays(q, &user), photoDiaryGap(&user))
	for trIndex := range trs {
		tr := trs[trIndex]
		if tr.from() == from {
			return &photoDiaryShare{From: tr.from(), To: tr.to(), By: accName(acc)}, true
		}
	}

	return nil, false
}

// photoShareSelection is what a picture share link shows: a group with a
// filter (new pictures matching it appear), chosen pictures or a trip of
// the photo diary.
type photoShareSelection struct {
	Group   string `json:"group"`
	Filter  string `json:"filter,omitempty"` // URL parameters of photoQuery
	IDs     []uint `json:"ids,omitempty"`
	Allowed bool   `json:"download"` // originals may be downloaded
	// Feedback: visitors may like and comment on the pictures.
	Feedback bool `json:"feedback,omitempty"`
	// Diary: the link shows a trip of its creator's photo diary.
	Diary *photoDiaryShare `json:"diary,omitempty"`
}

// photoDiaryShare is a shared trip of a photo diary: its days with notes
// from From to To as By sees them (By's private notes too, without the
// pictures By hid). Notes added later show; days after To don't.
type photoDiaryShare struct {
	From string `json:"from"`
	To   string `json:"to"`
	By   string `json:"by"`
}

func (s photoShareSelection) query() photoQuery {
	v, _ := url.ParseQuery(s.Filter)
	q := photoQueryOf(v)

	q.Group, q.IDs, q.Page = s.Group, s.IDs, 0

	if s.Diary != nil {
		q.restrict, q.restrictArgs = s.Diary.cond(s.Group)
	}

	return q
}

// days are the trip's days with notes, oldest first, with By's view of
// the group (nil: By no longer exists or sees it).
func (d *photoDiaryShare) days(group string) ([]string, *userAccess) {
	acc := accountAccess(d.By)
	if acc == nil || !slices.Contains(photoGroups(acc), group) {
		return nil, nil
	}

	q := photoQuery{Group: group}
	q.limitTo(acc)

	all := photoDiaryAllDays(q, new(accName(acc)))

	return slices.DeleteFunc(all, func(day string) bool { return day < d.From || day > d.To }), acc
}

// cond limits a share's pictures to the trip's days, what By sees of them
// and not hid.
func (d *photoDiaryShare) cond(group string) (string, []any) {
	days, acc := d.days(group)
	if len(days) == 0 {
		return "0", nil
	}

	restrict, args := acc.pictureCond(group, "p")

	conds := []string{
		logger.JoinStrings(
			"substr(p.taken_at, 1, 10) in (?",
			strings.Repeat(",?", len(days)-1),
			")",
		),
		"cast(p.id as text) not in (select ref from picture_notes where media_group = ? collate nocase and kind = '" +
			database.NoteDiaryHide + "' and username = ? collate nocase)",
	}
	if restrict != "" {
		conds = append(conds, restrict)
	}

	out := make([]any, 0, len(days)+len(args)+2)
	for dayIndex := range days {
		day := days[dayIndex]

		out = append(out, day)
	}

	out = append(out, group, accName(acc))
	out = append(out, args...)

	return logger.JoinStringsSep(conds, " and "), out
}

// HandlePhotoShare creates a share link of pictures (/photos/share:
// group, filter or id (several), title, expires, password, download,
// feedback), admins only.
func HandlePhotoShare(c *gin.Context) {
	acc := accessOf(c)
	group := c.PostForm("group")

	if config.GetSettingsPicture(group) == nil ||
		(!acc.Admin() && (!acc.CanShare() || !acc.AllowsGroup(logger.JoinStrings(config.PicturePrefix, group)))) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture group")})

		return
	}

	// Originals only for links of accounts that may download them.
	sel := photoShareSelection{
		Group:    group,
		Allowed:  c.PostForm("download") != "0" && acc.mayDownloadGroup(pictureAccessName(group)),
		Feedback: c.PostForm("feedback") == "1",
	}
	if trip := c.PostForm("diary"); trip != "" {
		d, ok := photoDiaryTripShare(acc, group, trip)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown trip")})

			return
		}

		sel.Diary = d
	} else if ids := photoIDs(c); len(ids) > 0 {
		sel.IDs = ids
	} else {
		v, _ := url.ParseQuery(c.PostForm("filter"))
		v.Set("group", group)

		hidden := !acc.CanSeePhotoInfo()
		asked := photoQueryFor(acc, v)

		if hidden && v.Get("valbum") == "" {
			v = asked.values()
		}

		v.Del("group")
		v.Del("page")

		if a := v.Get("palbum"); a != "" && albumByID(acc, a) == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown album")})

			return
		}

		sel.Filter = v.Encode()

		// With part of the group the view is shared as its pictures: a
		// filter would show the link the whole group. An album whose filter the
		// account may not see is shared as its pictures too, and a search,
		// which leaves out places and cameras only for this account.
		if !acc.wholeGroup(logger.JoinStrings(config.PicturePrefix, group)) ||
			hidden && (asked.ViewAlbum > 0 || asked.Search != "" || v.Get("valbum") != "") {
			q := sel.query()
			if asked.ViewAlbum > 0 || v.Get("valbum") != "" {
				q = asked
			}

			q.limitTo(acc)

			where, args := q.where()

			sel.IDs = database.GetrowsN[uint](
				false,
				2000,
				logger.JoinStrings(
					"select p.id from pictures p where ",
					where,
					" order by p.taken_at desc limit 2000",
				),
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

	items := pictureRoots(group)
	for itemIndex := range items {
		r := items[itemIndex]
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
// account may see it): each with the other filters applied, not its own, so
// a choice narrows the others. A chosen value stays among them. All are
// sorted by name (years newest first).
func photoFacets(pq photoQuery) map[string][]photoFacet {
	// without is the condition of the query without one of its filters.
	without := func(reset func(*photoQuery)) (string, []any) {
		qq := pq

		qq.Page = 0
		reset(&qq)

		return qq.where()
	}

	q := func(reset func(*photoQuery), sql string, args ...any) []photoFacet {
		cond, base := without(reset)

		return database.StructscanT[photoFacet](
			false,
			64,
			strings.ReplaceAll(sql, "{cond}", cond),
			append(base, args...)...)
	}

	tags := func(kind string, reset func(*photoQuery)) []photoFacet {
		return q(
			reset,
			`select t.value as value, count() as n from picture_tags t join pictures p on p.id = t.picture_id
			where {cond} and t.kind = ? group by t.value collate nocase order by n desc, value limit 500`,
			kind,
		)
	}

	// The group's root folders come first: as a whole, they are albums too.
	var folders []photoFacet

	cond, base := without(func(x *photoQuery) { x.Folder = nil })
	roots := pq.albumRoots()

	for rootIndex := range roots {
		root := roots[rootIndex]
		n := database.Getdatarow[int](
			false,
			logger.JoinStrings(
				"select count() from pictures p where ",
				cond,
				" and p.location like ? escape '\\'",
			),
			append(slices.Clone(base), logger.JoinStrings(likeEscape(root), "/%"))...,
		)

		if n > 0 {
			folders = append(folders, photoFacet{Value: root, Count: n})
		}
	}

	albums := q(func(x *photoQuery) { x.Folder = nil },
		`select folder as value, count() as n from pictures p where {cond} and folder != ''
		group by folder`)
	sortFacets(albums, nil)

	folders = append(folders, albums...)

	years := q(
		func(x *photoQuery) { x.Year = nil },
		`select substr(taken_at, 1, 4) as value, count() as n from pictures p where {cond} and taken_at != ''
		group by value order by value desc`,
	)

	out := map[string][]photoFacet{
		"folder": folders,
		"year":   years,
		"place": q(
			func(x *photoQuery) { x.Place = nil },
			`select place as value, count() as n from pictures p where {cond} and place not in ('', '-')
			group by place order by n desc, place limit 500`,
		),
		"camera": q(func(x *photoQuery) { x.Camera = nil },
			`select camera as value, count() as n from pictures p where {cond} and camera != ''
			group by camera order by n desc limit 200`),
		"res": q(
			func(x *photoQuery) { x.Res = nil },
			logger.JoinStrings(
				"select ", photoResolutionSQL, " as value, count() as n from pictures p ",
				"where {cond} and p.width * p.height > 0 group by value",
			),
		),
		"tag":     tags("tag", func(x *photoQuery) { x.Tag = nil }),
		"person":  tags("person", func(x *photoQuery) { x.Person = nil }),
		"content": tags("content", func(x *photoQuery) { x.Content = nil }),
	}

	items := []string{"place", "camera", "tag", "person"}
	for itemIndex := range items {
		k := items[itemIndex]
		sortFacets(out[k], nil)
	}

	// The content labels are translated: sorted as the account reads them.
	lang := pq.Lang
	if lang == "" {
		lang = "en"
	}

	sortFacets(out["content"], contentSortLabel(lang))

	if pq.noInfo {
		delete(out, "place")
		delete(out, "camera")
	}

	// A chosen value stays, also where the other filters leave none of it.
	for filterKey, values := range pq.filters() {
		if _, ok := out[filterKey]; !ok {
			continue
		}

		for valueIndex := range values {
			v := values[valueIndex]
			if !slices.ContainsFunc(
				out[filterKey],
				func(f photoFacet) bool { return strings.EqualFold(f.Value, v) },
			) {
				out[filterKey] = append(out[filterKey], photoFacet{Value: v})
			}
		}
	}

	slices.SortFunc(out["res"], func(a, b photoFacet) int {
		return cmp.Compare(logger.StringToInt(a.Value), logger.StringToInt(b.Value))
	})

	return out
}

// photoPanoramaSQL is the condition of a panorama (pictures as p), told by
// its shape: at least 2.4:1, or 1.8:1 with 12 megapixels and more (a phone's
// wide format, 16:9 up to 20:9, has fewer). Without a camera only a
// landscape 2.4:1 counts: a screenshot of a phone is as narrow. No videos.
var photoPanoramaSQL = func() string {
	var b strings.Builder

	b.WriteString("p.height > 0 and (p.width * 5 >= p.height * 12 or p.camera != '' and " +
		"(p.height * 5 >= p.width * 12 or p.width * p.height >= 12000000 and " +
		"(p.width * 5 >= p.height * 9 or p.height * 5 >= p.width * 9)))")

	for _, ext := range slices.Sorted(maps.Keys(photos.VideoExtensions)) {
		b.WriteString(logger.JoinStrings(" and lower(p.location) not like '%", ext, "'"))
	}

	return b.String()
}()

// photoResolution is a range of the resolution filter: from MP megapixels
// (its value in the filter) up to the next one's.
type photoResolution struct {
	MP     string
	Pixels int
}

// photoResolutions are the ranges, smallest first. They start half a
// megapixel early: the pictures of an 8 MP camera have 7.99.
var photoResolutions = []photoResolution{
	{"0", 1},
	{"1", 1_000_000},
	{"4", 3_500_000},
	{"8", 7_500_000},
	{"12", 11_500_000},
	{"16", 15_500_000},
	{"24", 23_500_000},
	{"48", 47_500_000},
}

// photoResolutionSQL is the range of a picture (pictures as p), empty when
// its size isn't known.
var photoResolutionSQL = func() string {
	var b strings.Builder

	b.WriteString("(case")

	for i := range slices.Backward(photoResolutions) {
		r := &photoResolutions[i]
		b.WriteString(logger.JoinStrings(
			" when p.width * p.height >= ", strconv.Itoa(r.Pixels), " then '", r.MP, "'",
		))
	}

	b.WriteString(" else '' end)")

	return b.String()
}()

// photoResolutionLabel is a range's text: 12–15 MP.
func photoResolutionLabel(value string) string {
	i := slices.IndexFunc(photoResolutions, func(r photoResolution) bool { return r.MP == value })

	switch i {
	case -1:
		return value
	case 0:
		return t("Under 1 MP")
	case len(photoResolutions) - 1:
		return tf("%s MP and more", value)
	}

	last := logger.StringToInt(photoResolutions[i+1].MP) - 1

	return logger.JoinStrings(value, "–", strconv.Itoa(last), " MP")
}

// contentSortLabel is a content tag's label in a language, to sort by.
func contentSortLabel(lang string) func(string) string {
	return func(v string) string { return string(translateOutput([]byte(contentLabel(v)), lang)) }
}

// sortFacets sorts facets by their name (or label), case-insensitively.
func sortFacets(f []photoFacet, label func(string) string) {
	name := func(v string) string {
		if label != nil {
			v = label(v)
		}

		return strings.ToLower(v)
	}

	slices.SortFunc(
		f,
		func(a, b photoFacet) int { return strings.Compare(name(a.Value), name(b.Value)) },
	)
}

// photoFileExists: the picture's file is still there (shared originals).
func photoFileExists(p *database.Picture) bool {
	st, err := os.Stat(p.Location)
	return err == nil && !st.IsDir()
}

// photoScanJob scans the picture groups (Scheduled Jobs: "Scan Photos",
// every interval_photo_scan).
const photoScanJob = "ScanPhotos"

func init() {
	utils.RegisterGlobalJob(photoScanJob, func(ctx context.Context) error {
		if len(config.GetSettingsPictureAll()) > 0 {
			photos.ScanAll(ctx)
		}

		return nil
	})
}

type photoFeedback struct {
	Likes    int                    `json:"likes"`
	Dislikes int                    `json:"dislikes"`
	Comments []photoFeedbackComment `json:"comments"`
}

type photoFeedbackComment struct {
	ID     uint      `json:"id"`
	Name   string    `json:"name"`
	Text   string    `json:"text"`
	When   time.Time `json:"when"`
	Source string    `json:"source"`
	Link   string    `json:"link,omitempty"` // admins only: it opens the share link or gallery
}

// photoFeedbackOf are a picture's likes, dislikes and comments of all
// visitors, for the library's details.
func photoFeedbackOf(id *uint, admin bool) *photoFeedback {
	likes, dislikes, _ := database.PictureVotes(id, new(""))
	comments := database.PictureCommentsOf(id)

	if likes == 0 && dislikes == 0 && len(comments) == 0 {
		return nil
	}

	out := &photoFeedback{
		Likes:    likes,
		Dislikes: dislikes,
		Comments: make([]photoFeedbackComment, 0, len(comments)),
	}
	sources := newCommentSources()

	for commentIndex := range comments {
		cm := comments[commentIndex]
		src := sources.of(cm)

		fc := photoFeedbackComment{
			ID:     cm.ID,
			Name:   cm.Name,
			Text:   cm.Text,
			When:   cm.CreatedAt,
			Source: src.Name,
		}
		if admin {
			fc.Link = src.Link
		}

		out.Comments = append(out.Comments, fc)
	}

	return out
}
