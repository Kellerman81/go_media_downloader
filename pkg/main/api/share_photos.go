package api

import (
	"archive/zip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Share links of pictures (kind "pictures"): a gallery with the Photos
// page's grid and viewer, the originals to download when the link allows
// it. The selection is a group with a filter (pictures added later show up
// too) or chosen pictures.

const shareKindPictures = "pictures"

// shareSelection reads a link's selection; false for a broken one.
//
// Where the group has downloads switched off, a link doesn't hand out the
// originals either.
func shareSelection(s *database.ShareLink) (photoShareSelection, bool) {
	var sel photoShareSelection

	err := json.Unmarshal([]byte(s.Selection), &sel)

	sel.Allowed = sel.Allowed && !groupNameDisables(pictureAccessName(sel.Group), groupDownload)

	return sel, err == nil && sel.Group != ""
}

// sharedPhotoOf is the request's :id picture when the link shows it.
func sharedPhotoOf(c *gin.Context) (*database.Picture, photoShareSelection, bool) {
	s, _ := shareOf(c)
	if s == nil {
		return nil, photoShareSelection{}, false
	}

	sel, ok := shareSelection(s)
	if s.Kind != shareKindPictures || !ok || !shareUnlocked(c, s) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	where, args := sel.query().where()

	args = append(args, id)

	if !database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"select exists(select 1 from pictures p where ",
			where,
			" and p.id = ?)",
		),
		args...) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	p, err := database.GetPicture(new(uint(id)))
	if err != nil || p == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	return p, sel, true
}

// sharedDiary is a shared trip of a photo diary: its days with notes as its
// creator sees them, oldest first, 20 a page (?page=), the notes read-only.
func sharedDiary(c *gin.Context, q photoQuery, base string, d *photoDiaryShare) gomponents.Node {
	days, acc := d.days(q.Group)

	page, _ := strconv.Atoi(c.Query("page"))
	pages := max(1, (len(days)+photoDiaryDays-1)/photoDiaryDays)

	page = min(max(page, 0), pages-1)
	days = days[min(page*photoDiaryDays, len(days)):min((page+1)*photoDiaryDays, len(days))]

	pager := func(p int, label, icon string) gomponents.Node {
		return html.A(
			html.Class("btn btn-sm btn-outline-secondary"),
			html.Href(logger.JoinStrings(base, "?page=", strconv.Itoa(p))),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	return html.Div(
		html.Div(html.ID("phGrid"), gomponents.Group(photoDiaryCards(q, base, acc, days, false))),
		html.Div(
			html.Class("d-flex gap-2"),
			gomponents.If(page > 0, pager(page-1, t("Older days"), "fa-arrow-left")),
			gomponents.If(page < pages-1, pager(page+1, t("Newer days"), "fa-arrow-right")),
		),
	)
}

func sharePhotosPage(c *gin.Context, s *database.ShareLink) {
	sel, ok := shareSelection(s)
	if !ok {
		sharePage(
			c,
			http.StatusNotFound,
			t("Link not found"),
			html.P(gomponents.Text(t("This link doesn’t exist or has expired."))),
		)

		return
	}

	base := logger.JoinStrings("/share/", s.Token)
	q := sel.query()
	total := photoCount(q)

	grid := html.Div(html.ID("phGrid"), renderPhotoGrid(q, base, ""))
	if sel.Diary != nil {
		grid = sharedDiary(c, q, base, sel.Diary)
	}

	sharePageWide(c, http.StatusOK, s.Title, "80rem", gomponents.Group([]gomponents.Node{
		html.Div(
			html.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
			html.Div(
				html.Class("flex-grow-1"),
				html.H1(html.Class("h4 mb-1"), gomponents.Text(s.Title)),
				html.Div(
					html.Class("text-muted small"),
					gomponents.Text(
						logger.JoinStrings(
							tf("%d pictures", total),
							" · ",
							tf(
								"Available until %s",
								s.Expires().Local().Format("2006-01-02 15:04"),
							),
						),
					),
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
			gomponents.If(
				sel.Allowed && total > 0,
				html.A(
					html.Class("btn btn-primary btn-sm"),
					html.Href(logger.JoinStrings(base, "/zip")),
					gomponents.Attr("download"),
					html.I(
						html.Class("fa-solid fa-file-zipper me-2"),
					),
					gomponents.Text(t("Download all as ZIP")),
				),
			),
		),
		grid,
		renderPhotoViewer(),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings("var phBase = ", jsString(
					base,
				), ", phAdmin = false, phDownload = ", strconv.FormatBool(
					sel.Allowed,
				), ", phNoInfo = ", strconv.FormatBool(!sel.Feedback), ", phInteract = ", strconv.FormatBool(sel.Feedback), ", phFilterable = false, phCsrf = '', phGroup = '';\n"+photosJS),
			),
		),
	}), html.StyleEl(gomponents.Raw(photosCSS)), html.Script(gomponents.Raw(trJS)),
		html.Script(html.Src("https://unpkg.com/htmx.org@2.0.11/dist/htmx.min.js")))
}

// HandleSharePhotoGrid is a further page of a picture link's grid.
func HandleSharePhotoGrid(c *gin.Context) {
	s, _ := shareOf(c)
	if s == nil {
		return
	}

	sel, ok := shareSelection(s)
	if s.Kind != shareKindPictures || !ok || !shareUnlocked(c, s) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	q := sel.query()

	q.Page, _ = strconv.Atoi(c.Query("page"))

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoGrid(q, logger.JoinStrings("/share/", s.Token), c.Query("prev")).Render(c.Writer)
}

// HandleSharePhotoThumb, HandleSharePhotoView and HandleSharePhotoOriginal
// send a shared picture.
func HandleSharePhotoThumb(c *gin.Context) {
	if p, _, ok := sharedPhotoOf(c); ok {
		servePhotoSize(c, p, "t")
	}
}

func HandleSharePhotoView(c *gin.Context) {
	if p, _, ok := sharedPhotoOf(c); ok {
		servePhotoMade(c, p)
	}
}

// HandleSharePhotoLive sends the clip of a shared live photo.
func HandleSharePhotoLive(c *gin.Context) {
	if p, _, ok := sharedPhotoOf(c); ok {
		servePhotoLive(c, p)
	}
}

func HandleSharePhotoOriginal(c *gin.Context) {
	p, sel, ok := sharedPhotoOf(c)
	if !ok {
		return
	}

	// play=1: a video for the viewer, shown like the pictures without the
	// download right.
	play := c.Query("play") == "1" && photos.IsVideo(p.Location)
	if !sel.Allowed && !play || !photoFileExists(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	// Who may download gets the file anyway: no copy.
	if !sel.Allowed {
		servePhotoVideo(c, p)

		return
	}

	if !play {
		c.Header("Content-Disposition", attachment(filepath.Base(p.Location)))
	}

	c.File(p.Location)
}

// sharePhotosZip sends the pictures of a link as one ZIP (stored, in
// folders by album).
func sharePhotosZip(c *gin.Context, s *database.ShareLink) {
	sel, ok := shareSelection(s)
	if !ok || !sel.Allowed {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	done, ok := shareDownloadGuard(c, s, "all")
	if !ok {
		return
	}

	defer done()

	writePhotoZip(c, sel.query(), s.Title)
}

// writePhotoZip sends the pictures of a query as one ZIP named after the
// title (stored, in folders by album).
func writePhotoZip(c *gin.Context, q photoQuery, title string) {
	where, args := q.where()
	rows := database.StructscanT[database.Picture](
		false,
		0,
		logger.JoinStrings("select ", photoColumns, " from pictures p where ", where, q.order()),
		args...)

	c.Header("Content-Type", "application/zip")
	c.Header(
		"Content-Disposition",
		attachment(logger.JoinStrings(logger.StringToSlug(title), ".zip")),
	)
	c.Status(http.StatusOK)

	zw := zip.NewWriter(c.Writer)
	used := make(map[string]bool)

	for rowIndex := range rows {
		name := filepath.Base(rows[rowIndex].Location)
		if rows[rowIndex].Folder != "" {
			name = logger.JoinStrings(rows[rowIndex].Folder, "/", name)
		}

		for n := 2; used[strings.ToLower(name)]; n++ {
			ext := filepath.Ext(name)

			name = logger.JoinStrings(
				strings.TrimSuffix(name, ext),
				" (",
				strconv.Itoa(n),
				")",
				ext,
			)
		}

		used[strings.ToLower(name)] = true

		if err := zipFile(zw, rows[rowIndex].Location, name); err != nil {
			// The download was cancelled.
			if c.Request.Context().Err() != nil {
				return
			}

			logger.Logtype("warn", 0).
				Err(err).
				Str("file", rows[rowIndex].Location).
				Msg("Photos: ZIP")

			continue
		}
	}

	zw.Close()
}

// shareVisitorCookie keeps a share link visitor's random id (likes and
// comments are once per visitor, as on the public albums).
const shareVisitorCookie = "gmd_sv"

// shareVoter is the key of a share link visitor's likes and comments:
// "share:<link id>:<random id>"; "" for one without the cookie unless
// create sets it.
func shareVoter(c *gin.Context, s *database.ShareLink, create bool) string {
	v, err := c.Cookie(shareVisitorCookie)
	if _, herr := hex.DecodeString(v); err != nil || len(v) != 32 || herr != nil {
		if !create {
			return ""
		}

		b := make([]byte, 16)

		_, _ = rand.Read(b)
		v = hex.EncodeToString(b)

		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(shareVisitorCookie, v, 365*24*3600, "/share/", "", c.Request.TLS != nil, true)
	}

	return logger.JoinStrings("share:", strconv.FormatUint(uint64(s.ID), 10), ":", v)
}

// shareVoterLink is the share link id of a shareVoter key, 0 for others.
func shareVoterLink(visitor string) uint {
	rest, ok := strings.CutPrefix(visitor, "share:")
	if !ok {
		return 0
	}

	id, _, _ := strings.Cut(rest, ":")
	n, _ := strconv.ParseUint(id, 10, 64)

	return uint(n)
}

// sharedFeedbackPhoto is the request's picture of a link that allows
// likes and comments.
func sharedFeedbackPhoto(c *gin.Context) (*database.Picture, *database.ShareLink, bool) {
	p, sel, ok := sharedPhotoOf(c)
	if !ok {
		return nil, nil, false
	}

	if !sel.Feedback {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Likes and comments are off here.")})

		return nil, nil, false
	}

	s, _ := shareOf(c)

	return p, s, s != nil
}

// HandleSharePhotoInfo answers a shared picture's likes and comments (the
// link shows no other details).
func HandleSharePhotoInfo(c *gin.Context) {
	p, s, ok := sharedFeedbackPhoto(c)
	if !ok {
		return
	}

	pub := publicInteractOf(&p.ID, new(shareVoter(c, s, true)))

	c.JSON(http.StatusOK, publicPhotoInfo{ID: p.ID, Tags: make([]photoInfoTag, 0), Public: &pub})
}

// HandleSharePhotoVote likes or dislikes a shared picture (POST value,
// token).
func HandleSharePhotoVote(c *gin.Context) {
	p, s, ok := sharedFeedbackPhoto(c)
	if !ok {
		return
	}

	publicVote(c, &p.ID, new(shareVoter(c, s, false)))
}

// HandleSharePhotoComment stores a visitor's comment on a shared picture
// (POST name, text, token; website is the field only bots fill).
func HandleSharePhotoComment(c *gin.Context) {
	p, s, ok := sharedFeedbackPhoto(c)
	if !ok {
		return
	}

	voter := shareVoter(c, s, false)
	if voter == "" ||
		!publicTokenValid(c.PostForm("token"), voter, publicCommentMinAge, time.Now()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Reload the page and try again.")})

		return
	}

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

	cm := database.PictureComment{PictureID: p.ID, Name: name, Text: text, Visitor: voter}
	if err := database.AddPictureComment(&cm); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
