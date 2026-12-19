package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The public photo library (photo_public): albums with the visibility
// public are pages without a login at /public/photos. An album shows
// what its owner sees of it, without the pictures an admin hid. Visitors
// like pictures and write comments; a visitor is a random id in a cookie.
// Positions, folders, paths and persons are left out.

const (
	publicPhotosPrefix   = "/public/photos"
	publicVisitorCookie  = "gmd_pv"
	publicCommentMinAge  = 3 * time.Second
	publicTokenMaxAge    = 2 * time.Hour
	publicCommentMaxName = 60
	publicCommentMaxText = 1000
	publicCommentLinks   = 2
)

func photoPublicOn() bool {
	g := config.GetSettingsGeneral()

	return g != nil && g.PhotoPublic
}

func publicAlbumPath(id uint) string {
	return logger.JoinStrings(publicPhotosPrefix+"/album/", strconv.FormatUint(uint64(id), 10))
}

// albumOwnerAccess is the access of an album's owner; nil for an account
// that no longer exists.
func albumOwnerAccess(a *database.PictureAlbum) *userAccess {
	return accountAccess(a.Username)
}

// accountAccess is the access of an account by name, with its shares (an
// album's owner, the creator of a shared diary trip); nil for an account
// that no longer exists.
func accountAccess(name string) *userAccess {
	if strings.EqualFold(name, DefaultUsername) {
		return adminAccess
	}

	u, err := database.GetUserByName(&name)
	if err != nil || u == nil || u.ID == 0 {
		return nil
	}

	acc := accessOfUser(u)
	if !acc.Admin() {
		acc.Shares = sharesOfAccount(&acc.Name)
	}

	return acc
}

// publicAlbum is the album with the id when it is public: photo_public is
// on, and its owner still sees the group and may share.
func publicAlbum(s string) (*database.PictureAlbum, *userAccess) {
	if !photoPublicOn() {
		return nil, nil
	}

	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil, nil
	}

	a, err := database.GetPictureAlbum(new(uint(id)))
	if err != nil || a == nil || a.ID == 0 || a.Visibility != database.AlbumPublic {
		return nil, nil
	}

	owner := albumOwnerAccess(a)
	if owner == nil || (!owner.Admin() && !owner.CanShare()) ||
		!slices.Contains(photoGroups(owner), a.MediaGroup) {
		return nil, nil
	}

	return a, owner
}

// publicAlbumQuery is the grid of a public album: what its owner sees,
// without the hidden pictures, without favorites and delete buttons.
func publicAlbumQuery(owner *userAccess, a *database.PictureAlbum, lang string) photoQuery {
	q := albumQuery(owner, a, lang)

	hidden := "p.id not in (select picture_id from picture_public_hidden)"
	if q.restrict != "" {
		q.restrict = logger.JoinStrings("(", q.restrict, ") and ", hidden)
	} else {
		q.restrict = hidden
	}

	q.User, q.del = "", nil

	return q
}

// publicPhotoOf is the request's :pid picture of the :id public album.
func publicPhotoOf(c *gin.Context) (*database.Picture, *database.PictureAlbum, bool) {
	a, owner := publicAlbum(c.Param("id"))
	if a == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, false
	}

	id, err := strconv.ParseUint(c.Param("pid"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, false
	}

	where, args := publicAlbumQuery(owner, a, "").where()

	args = append(args, id)

	if !database.Getdatarow[bool](
		false,
		logger.JoinStrings("select exists(select 1 from pictures p where ", where, " and p.id = ?)"),
		args...) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, false
	}

	p, err := database.GetPicture(new(uint(id)))
	if err != nil || p == nil || p.ID == 0 {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, nil, false
	}

	return p, a, true
}

// publicVisitor is the visitor id of the browser, made (and set) when
// create and the browser has none.
func publicVisitor(c *gin.Context, create bool) string {
	if v, err := c.Cookie(publicVisitorCookie); err == nil && len(v) == 32 {
		if _, err := hex.DecodeString(v); err == nil {
			return v
		}
	}

	if !create {
		return ""
	}

	b := make([]byte, 16)

	_, _ = rand.Read(b)

	v := hex.EncodeToString(b)

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(
		publicVisitorCookie,
		v,
		365*24*3600,
		publicPhotosPrefix,
		"",
		c.Request.TLS != nil,
		true,
	)

	return v
}

// publicToken is the form token of a visitor: when it was given, signed.
// A comment needs one that is at least a few seconds old (no bot fills
// the form that fast) and not older than two hours.
func publicToken(visitor string, now time.Time) string {
	ts := strconv.FormatInt(now.Unix(), 10)

	return logger.JoinStrings(ts, ".", hex.EncodeToString(rememberMAC(rememberServerSecret(), "photo-public", visitor, ts))[:32])
}

func publicTokenValid(token, visitor string, minAge time.Duration, now time.Time) bool {
	ts, _, ok := strings.Cut(token, ".")
	if !ok || visitor == "" {
		return false
	}

	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}

	age := now.Sub(time.Unix(n, 0))

	return age >= minAge && age <= publicTokenMaxAge &&
		token == publicToken(visitor, time.Unix(n, 0))
}

// publicLimiter counts the actions of an address in a window.
type publicLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func (l *publicLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.hits) > 10000 {
		l.hits = make(map[string][]time.Time)
	}

	kept := l.hits[key][:0]
	items := l.hits[key]
	for itemIndex := range items {
		t := items[itemIndex]
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}

	if len(kept) >= l.max {
		l.hits[key] = kept

		return false
	}

	l.hits[key] = append(kept, now)

	return true
}

var (
	publicCommentLimit = &publicLimiter{
		max:    5,
		window: 10 * time.Minute,
		hits:   make(map[string][]time.Time),
	}
	publicLikeLimit = &publicLimiter{
		max:    120,
		window: 10 * time.Minute,
		hits:   make(map[string][]time.Time),
	}
	// publicVoteLimit counts the votes on one picture from one address (key
	// "address:picture"): a new visitor cookie or gallery name doesn't make
	// a bot more likes. Room for a party on one Wi-Fi.
	publicVoteLimit = &publicLimiter{max: 30, window: time.Hour, hits: make(map[string][]time.Time)}
)

// publicVoteAllowed checks both vote limits of an address.
func publicVoteAllowed(ip string, picture uint) bool {
	now := time.Now()

	return publicLikeLimit.allow(ip, now) &&
		publicVoteLimit.allow(logger.JoinStrings(ip, ":", strconv.FormatUint(uint64(picture), 10)), now)
}

// publicCommentText checks a comment: name and text given and short
// enough, at most a few links. "" when fine, else why not.
func publicCommentText(name, text string) string {
	switch {
	case name == "" || text == "":
		return t("Give your name and a comment.")
	case utf8.RuneCountInString(name) > publicCommentMaxName:
		return tf("The name has at most %d characters.", publicCommentMaxName)
	case utf8.RuneCountInString(text) > publicCommentMaxText:
		return tf("A comment has at most %d characters.", publicCommentMaxText)
	}

	low := strings.ToLower(logger.JoinStrings(name, " ", text))
	if strings.Count(
		low,
		"http://",
	)+strings.Count(
		low,
		"https://",
	)+strings.Count(
		low,
		"www.",
	) > publicCommentLinks {
		return t("Too many links in the comment.")
	}

	return ""
}

// HandlePublicPhotos lists the public albums (/public/photos).
func HandlePublicPhotos(c *gin.Context) {
	if !photoPublicOn() {
		sharePage(
			c,
			http.StatusNotFound,
			t("Not found"),
			html.P(gomponents.Text(t("There are no public albums."))),
		)

		return
	}

	lang := requestLanguage(c)
	cards := make([]gomponents.Node, 0)

	albums := database.PublicPictureAlbums()
	for albumIndex := range albums {
		a, owner := publicAlbum(strconv.FormatUint(uint64(albums[albumIndex].ID), 10))
		if a == nil {
			continue
		}

		q := publicAlbumQuery(owner, a, lang)

		n := photoCount(q)
		if n == 0 {
			continue
		}

		where, args := q.where()
		cover := database.Getdatarow[uint](
			false,
			logger.JoinStrings("select p.id from pictures p where ", where, q.order(), " limit 1"),
			args...)
		path := publicAlbumPath(a.ID)

		cards = append(cards, html.A(
			html.Class("card border-0 shadow-sm text-reset text-decoration-none ph-album-card"),
			html.Href(path),
			html.Img(
				html.Class("card-img-top"),
				html.Src(logger.JoinStrings(path, "/thumb/", strconv.FormatUint(uint64(cover), 10))),
				html.Alt(""),
				gomponents.Attr("loading", "lazy"),
			),
			html.Div(
				html.Class("card-body p-2"),
				html.Div(html.Class("fw-semibold text-truncate"), gomponents.Text(a.Name)),
				html.Div(html.Class("small text-muted"), gomponents.Text(tf("%d pictures", n))),
			),
		))
	}

	if len(cards) == 0 {
		cards = append(
			cards,
			html.P(html.Class("text-muted"), gomponents.Text(t("There are no public albums."))),
		)
	}

	sharePageWide(c, http.StatusOK, t("Photo albums"), "80rem", gomponents.Group([]gomponents.Node{
		html.H1(html.Class("h4 mb-3"), gomponents.Text(t("Photo albums"))),
		html.Div(html.Class("ph-albums"), gomponents.Group(cards)),
	}), html.StyleEl(gomponents.Raw(photosCSS)))
}

// HandlePublicAlbum shows a public album (/public/photos/album/:id).
func HandlePublicAlbum(c *gin.Context) {
	a, owner := publicAlbum(c.Param("id"))
	if a == nil {
		sharePage(
			c,
			http.StatusNotFound,
			t("Not found"),
			html.P(gomponents.Text(t("This album doesn’t exist or isn’t public."))),
		)

		return
	}

	publicVisitor(c, true)

	base := publicAlbumPath(a.ID)
	q := publicAlbumQuery(owner, a, requestLanguage(c))

	sharePageWide(c, http.StatusOK, a.Name, "80rem", gomponents.Group([]gomponents.Node{
		html.Div(
			html.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
			html.Div(
				html.Class("flex-grow-1"),
				html.A(
					html.Class("small text-muted"),
					html.Href(publicPhotosPrefix),
					html.I(
						html.Class("fa-solid fa-arrow-left me-1"),
					),
					gomponents.Text(t("Photo albums")),
				),
				html.H1(html.Class("h4 mb-1"), gomponents.Text(a.Name)),
				gomponents.If(
					a.Description != "",
					html.P(html.Class("mb-1"), gomponents.Text(a.Description)),
				),
				html.Div(
					html.Class("text-muted small"),
					gomponents.Text(tf("%d pictures", photoCount(q))),
				),
			),
			html.Input(
				html.Type("range"),
				html.Class("form-range"),
				html.ID("phSize"),
				html.Min("90"),
				html.Max("320"),
				html.Step("10"),
				html.Style("width:7rem"),
				gomponents.Attr("aria-label", t("Picture size")),
			),
		),
		html.Div(html.ID("phGrid"), renderPhotoGrid(q, base, "")),
		renderPhotoViewer(),
		html.Script(gomponents.Raw(
			logger.JoinStrings("var phBase = ", jsString(base), ", phAdmin = false, phDownload = false, phNoInfo = false, phInteract = true, phFilterable = false, phCsrf = '', phGroup = '';\n"+photosJS),
		)),
	}), html.StyleEl(gomponents.Raw(photosCSS)), html.Script(gomponents.Raw(trJS)),
		html.Script(html.Src("https://unpkg.com/htmx.org@2.0.11/dist/htmx.min.js")))
}

// HandlePublicAlbumGrid is a further page of a public album's grid.
func HandlePublicAlbumGrid(c *gin.Context) {
	a, owner := publicAlbum(c.Param("id"))
	if a == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	q := publicAlbumQuery(owner, a, requestLanguage(c))

	q.Page, _ = strconv.Atoi(c.Query("page"))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoGrid(q, publicAlbumPath(a.ID), c.Query("prev")).Render(c.Writer)
}

// HandlePublicPhotoThumb, HandlePublicPhotoView and HandlePublicPhotoOriginal
// send a picture of a public album; the original only to play a video.
func HandlePublicPhotoThumb(c *gin.Context) {
	if p, _, ok := publicPhotoOf(c); ok {
		servePhotoSize(c, p, "t")
	}
}

func HandlePublicPhotoView(c *gin.Context) {
	if p, _, ok := publicPhotoOf(c); ok {
		servePhotoView(c, p)
	}
}

// HandlePublicPhotoLive sends the clip of a live photo of a public album.
func HandlePublicPhotoLive(c *gin.Context) {
	if p, _, ok := publicPhotoOf(c); ok {
		servePhotoLive(c, p)
	}
}

func HandlePublicPhotoOriginal(c *gin.Context) {
	p, _, ok := publicPhotoOf(c)
	if !ok {
		return
	}

	if c.Query("play") != "1" || !photos.IsVideo(p.Location) || !photoFileExists(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.File(p.Location)
}

// publicPhotoInfo is what the viewer's info panel shows on a public page.
type publicPhotoInfo struct {
	ID      uint            `json:"id"`
	Name    string          `json:"name"`
	Taken   string          `json:"taken"`
	Source  string          `json:"takenSource"`
	Width   int             `json:"width"`
	Height  int             `json:"height"`
	Size    int64           `json:"size"`
	Camera  string          `json:"camera"`
	Lens    string          `json:"lens"`
	Place   string          `json:"place"`
	Country string          `json:"country"`
	Rating  int             `json:"rating"`
	Tags    []photoInfoTag  `json:"tags"`
	Public  *publicInteract `json:"public,omitempty"` // nil: no likes and comments here
	// Uploader is who put the picture into a group gallery.
	Uploader string `json:"uploader,omitempty"`
}

type publicInteract struct {
	Likes    int             `json:"likes"`
	Dislikes int             `json:"dislikes"`
	Vote     int             `json:"vote"` // the visitor's: 1, -1 or 0
	Comments []publicComment `json:"comments"`
	Token    string          `json:"token"`
	// A group gallery's visitor comments under its name.
	Name string `json:"name,omitempty"`
}

type publicComment struct {
	Name string    `json:"name"`
	Text string    `json:"text"`
	When time.Time `json:"when"`
}

func publicInteractOf(id *uint, visitor *string) publicInteract {
	out := publicInteract{
		Comments: make([]publicComment, 0),
		Token:    publicToken(*visitor, time.Now()),
	}

	out.Likes, out.Dislikes, out.Vote = database.PictureVotes(id, visitor)

	cms := database.PictureCommentsOf(id)
	for cmIndex := range cms {
		cm := cms[cmIndex]
		out.Comments = append(
			out.Comments,
			publicComment{Name: cm.Name, Text: cm.Text, When: cm.CreatedAt},
		)
	}

	return out
}

// HandlePublicPhotoInfo answers a picture's details on a public page.
func HandlePublicPhotoInfo(c *gin.Context) {
	p, _, ok := publicPhotoOf(c)
	if !ok {
		return
	}

	info := publicPhotoInfoOf(p)
	pub := publicInteractOf(&p.ID, new(publicVisitor(c, false)))

	info.Public = &pub

	c.JSON(http.StatusOK, info)
}

// publicPhotoInfoOf is what the public pages and the group galleries show
// of a picture: no position, folder, path or persons.
func publicPhotoInfoOf(p *database.Picture) publicPhotoInfo {
	place := p.Place
	if place == "-" {
		place = ""
	}

	info := publicPhotoInfo{
		ID:      p.ID,
		Name:    p.Location[strings.LastIndexAny(p.Location, `/\`)+1:],
		Taken:   p.TakenAt,
		Source:  p.TakenSource,
		Width:   p.Width,
		Height:  p.Height,
		Size:    p.FileSize,
		Camera:  p.Camera,
		Lens:    p.Lens,
		Place:   place,
		Country: p.Country,
		Rating:  p.Rating,
		Tags:    make([]photoInfoTag, 0),
	}

	tgs := database.PictureTags(&p.ID)
	for tgIndex := range tgs {
		tg := tgs[tgIndex]
		switch tg.Kind {
		case "tag":
			info.Tags = append(
				info.Tags,
				photoInfoTag{Kind: tg.Kind, Value: tg.Value, Label: tg.Value},
			)
		case "content":
			info.Tags = append(
				info.Tags,
				photoInfoTag{Kind: tg.Kind, Value: tg.Value, Label: contentLabel(tg.Value)},
			)
		}
	}

	return info
}

// HandlePublicPhotoVote likes or dislikes a picture (POST value, token).
func HandlePublicPhotoVote(c *gin.Context) {
	p, _, ok := publicPhotoOf(c)
	if !ok {
		return
	}

	publicVote(c, &p.ID, new(publicVisitor(c, false)))
}

// publicVote sets the visitor's vote on a picture (POST value: 1 or -1; the
// same again takes it back; token from the info) and answers the counts.
func publicVote(c *gin.Context, id *uint, visitor *string) {
	if *visitor == "" || !publicTokenValid(c.PostForm("token"), *visitor, 0, time.Now()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Reload the page and try again.")})

		return
	}

	value, _ := strconv.Atoi(c.PostForm("value"))
	if value != 1 && value != -1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "value is 1 or -1"})

		return
	}

	if !publicVoteAllowed(c.ClientIP(), *id) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": t("Too many at once; try again later.")})

		return
	}

	database.VotePicture(id, visitor, &value)

	likes, dislikes, vote := database.PictureVotes(id, visitor)

	c.JSON(http.StatusOK, gin.H{"likes": likes, "dislikes": dislikes, "vote": vote})
}

// HandlePublicPhotoComment stores a visitor's comment (POST: name, text,
// token; website is the field only bots fill).
func HandlePublicPhotoComment(c *gin.Context) {
	p, a, ok := publicPhotoOf(c)
	if !ok {
		return
	}

	visitor := publicVisitor(c, false)
	if !publicTokenValid(c.PostForm("token"), visitor, publicCommentMinAge, time.Now()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Reload the page and try again.")})

		return
	}

	// A bot that filled the hidden field gets the answer of a stored
	// comment, so it doesn't learn the trick.
	if c.PostForm("website") != "" {
		c.JSON(http.StatusOK, gin.H{"ok": true})

		return
	}

	name, text := strings.TrimSpace(c.PostForm("name")), strings.TrimSpace(c.PostForm("text"))
	if msg := publicCommentText(name, text); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})

		return
	}

	if !publicCommentLimit.allow(c.ClientIP(), time.Now()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": t("Too many comments; try again later.")})

		return
	}

	cm := database.PictureComment{
		PictureID: p.ID,
		AlbumID:   a.ID,
		Name:      name,
		Text:      text,
		Visitor:   visitor,
	}
	if err := database.AddPictureComment(&cm); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoPublicHide hides a picture from the public pages or shows it
// again (/photos/publichide: id, hidden; admins).
func HandlePhotoPublicHide(c *gin.Context) {
	acc := accessOf(c)

	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil || !acc.Admin() {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown picture")})

		return
	}

	if err := database.SetPicturePublicHidden(
		new(uint(id)),
		c.PostForm("hidden") == "1",
		&acc.Name,
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandlePhotoCommentAction deletes a comment or hides its picture
// (/photos/comments/:id/:action; admins).
func HandlePhotoCommentAction(c *gin.Context) {
	acc := accessOf(c)

	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || !acc.Admin() {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown comment")})

		return
	}

	cm, err := database.GetPictureComment(new(uint(id)))
	if err != nil || cm == nil || cm.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown comment")})

		return
	}

	switch c.Param("action") {
	case "delete":
		err = database.DeletePictureComment(&cm.ID)
	case "hide":
		err = database.SetPicturePublicHidden(&cm.PictureID, true, &acc.Name)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown action"})

		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// commentSource is where a comment was written: a public album, a group
// gallery or a share link, with the admin's link to it.
type commentSource struct{ Name, Link string }

// commentSources looks up comment sources, each album, gallery and link once.
type commentSources struct {
	albums, galleries, shares map[uint]commentSource
}

func newCommentSources() *commentSources {
	return &commentSources{
		albums:    map[uint]commentSource{},
		galleries: map[uint]commentSource{},
		shares:    map[uint]commentSource{},
	}
}

func (cs *commentSources) of(cm database.PictureComment) commentSource {
	// Comments in a group gallery or on a share link have no album.
	if sid := shareVoterLink(cm.Visitor); sid > 0 {
		return cachedSource(cs.shares, sid, func() commentSource {
			if sl, err := database.GetShareLinkByID(&sid); err == nil && sl != nil && sl.ID > 0 {
				return commentSource{tf("Shared link %s", sl.Title), logger.JoinStrings("/share/", sl.Token)}
			}

			return commentSource{}
		})
	}

	if gid := galleryVoterGallery(cm.Visitor); gid > 0 {
		return cachedSource(cs.galleries, gid, func() commentSource {
			if g, err := database.GetPictureGallery(&gid); err == nil && g != nil && g.ID > 0 {
				return commentSource{tf("Gallery %s", g.Name), logger.JoinStrings(galleryPrefix, g.Token)}
			}

			return commentSource{}
		})
	}

	return cachedSource(cs.albums, cm.AlbumID, func() commentSource {
		if a, err := database.GetPictureAlbum(&cm.AlbumID); err == nil && a != nil {
			return commentSource{a.Name, publicAlbumPath(cm.AlbumID)}
		}

		return commentSource{}
	})
}

func cachedSource(m map[uint]commentSource, id uint, load func() commentSource) commentSource {
	src, ok := m[id]
	if !ok {
		src = load()
		m[id] = src
	}

	return src
}
