package api

import (
	"archive/zip"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
func shareSelection(s *database.ShareLink) (photoShareSelection, bool) {
	var sel photoShareSelection

	err := json.Unmarshal([]byte(s.Selection), &sel)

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
		"select exists(select 1 from pictures p where "+where+" and p.id = ?)",
		args...) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	p, err := database.GetPicture(uint(id))
	if err != nil || p == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil, sel, false
	}

	return p, sel, true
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

	base := "/api/share/" + s.Token
	q := sel.query()
	total := photoCount(q)

	sharePageWide(c, http.StatusOK, s.Title, "80rem", gomponents.Group([]gomponents.Node{
		html.Div(
			html.Class("d-flex flex-wrap gap-2 align-items-center mb-3"),
			html.Div(
				html.Class("flex-grow-1"),
				html.H1(html.Class("h4 mb-1"), gomponents.Text(s.Title)),
				html.Div(
					html.Class("text-muted small"),
					gomponents.Text(tf("%d pictures", total)+" · "+
						tf("Available until %s", s.Expires().Local().Format("2006-01-02 15:04"))),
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
					html.Href(base+"/zip"),
					gomponents.Attr("download"),
					html.I(
						html.Class("fa-solid fa-file-zipper me-2"),
					),
					gomponents.Text(t("Download all as ZIP")),
				),
			),
		),
		html.Div(html.ID("phGrid"), renderPhotoGrid(q, base, "")),
		renderPhotoViewer(),
		html.Script(
			gomponents.Raw(
				"var phBase = " + jsString(
					base,
				) + ", phAdmin = false, phDownload = " + strconv.FormatBool(
					sel.Allowed,
				) +
					", phNoInfo = true, phFilterable = false, phCsrf = '', phGroup = '';\n" + photosJS,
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

	_ = renderPhotoGrid(q, "/api/share/"+s.Token, c.Query("prev")).Render(c.Writer)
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
		servePhotoView(c, p)
	}
}

func HandleSharePhotoOriginal(c *gin.Context) {
	p, sel, ok := sharedPhotoOf(c)
	if !ok {
		return
	}

	if !sel.Allowed || !photoFileExists(p) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Content-Disposition", attachment(filepath.Base(p.Location)))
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

	q := sel.query()
	where, args := q.where()
	rows := database.StructscanT[database.Picture](
		false,
		0,
		"select "+photoColumns+" from pictures p where "+where+q.order(),
		args...)

	done, ok := shareDownloadGuard(c, s, "all")
	if !ok {
		return
	}

	defer done()

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", attachment(logger.StringToSlug(s.Title)+".zip"))
	c.Status(http.StatusOK)

	zw := zip.NewWriter(c.Writer)
	used := make(map[string]bool)

	for i := range rows {
		name := filepath.Base(rows[i].Location)
		if rows[i].Folder != "" {
			name = rows[i].Folder + "/" + name
		}

		for n := 2; used[strings.ToLower(name)]; n++ {
			ext := filepath.Ext(name)

			name = strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(n) + ")" + ext
		}

		used[strings.ToLower(name)] = true

		if err := zipFile(zw, rows[i].Location, name); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", rows[i].Location).Msg("Share link: ZIP")

			continue
		}
	}

	zw.Close()
}
