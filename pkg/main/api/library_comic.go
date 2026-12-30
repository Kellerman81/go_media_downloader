package api

import (
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Reading comics in the Library: archives (CBZ, CBR, CB7) page by page in
// the comic reader (/library/comic/:id, a comic_files id), PDFs and
// EPUBs by the browser. The page read is the play history of kind "comic"
// (position = page, duration = pages).

// comicFile is a comic file the account may read: its location, list entry,
// list and series.
type comicFile struct {
	Location string `db:"location"`
	ComicID  uint   `db:"comic_id"`
	Listname string `db:"listname"`
	Title    string `db:"title"`
	Slug     string `db:"slug"`
	Kind     string `db:"kind"`
	Pages    int    `db:"page_count"`
}

func comicFileOf(c *gin.Context, param string) (uint64, *comicFile) {
	id, err := strconv.ParseUint(param, 10, 64)
	if err != nil || !sharedFileAllowed(c, libKindByType("comic"), id) {
		c.AbortWithStatus(http.StatusNotFound)

		return 0, nil
	}

	r := database.StructscanT[comicFile](
		false,
		1,
		`select f.location, f.comic_id, e.listname, d.title, d.slug, d.kind, f.page_count
		from comic_files f inner join comics e on e.id = f.comic_id inner join dbcomics d on d.id = f.dbcomic_id where f.id = ?`,
		&id,
	)
	if len(r) == 0 || r[0].Location == "" {
		c.AbortWithStatus(http.StatusNotFound)

		return 0, nil
	}

	if p := currentSharePlayback(
		c,
	); p != nil &&
		(p.link.EntryID != r[0].ComicID || p.file.Location != r[0].Location) {
		c.AbortWithStatus(http.StatusNotFound)

		return 0, nil
	}

	return id, &r[0]
}

// comicArchive reports whether the reader shows the file page by page.
func comicArchive(loc string) bool {
	f := comics.Extensions[strings.ToLower(filepath.Ext(loc))]
	return f == "cbz" || f == "cbr" || f == "cb7"
}

// libComicReadButton opens a comic file: archives in the reader, others in
// the browser.
func libComicReadButton(fileID uint, loc string) gomponents.Node {
	id := strconv.FormatUint(uint64(fileID), 10)

	if comicArchive(loc) {
		return html.A(
			html.Class("btn btn-sm btn-outline-success py-0 me-1"),
			html.Href(logger.JoinStrings("/library/comic/", id)),
			html.Title(t("Read")),
			html.I(html.Class("fa-solid fa-book-open")),
		)
	}

	return html.A(
		html.Class("btn btn-sm btn-outline-success py-0 me-1"),
		html.Href(logger.JoinStrings("/library/comic/", id, "/file")),
		html.Target(
			"_blank",
		),
		html.Title(t("Open")),
		html.I(html.Class("fa-solid fa-up-right-from-square")),
	)
}

// HandleLibraryComic is the comic reader (/library/comic/:id).
func HandleLibraryComic(c *gin.Context) {
	id, f := comicFileOf(c, c.Param("id"))
	if f == nil {
		return
	}

	if !comicArchive(f.Location) {
		c.Redirect(
			http.StatusFound,
			logger.JoinStrings("/library/comic/", strconv.FormatUint(id, 10), "/file"),
		)

		return
	}

	base := logger.JoinStrings("/library/comic/", strconv.FormatUint(id, 10))
	back := "/library"

	if p := currentSharePlayback(c); p != nil {
		base = logger.JoinStrings(p.base, "/player")
		back = logger.JoinStrings(p.base, "?closed=1")
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = html.Doctype(html.HTML(
		html.Lang(requestLanguage(c)),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(
				html.Name("viewport"),
				html.Content("width=device-width, initial-scale=1, viewport-fit=cover"),
			),
			html.TitleEl(gomponents.Text(f.Title)),
			faviconLinks(),
			html.StyleEl(gomponents.Raw(comicReaderCSS)),
		),
		html.Body(
			html.Div(
				html.ID("cr"),
				html.Div(
					html.Class("cr-bar"),
					html.ID("crBar"),
					html.A(
						html.ID("crBack"),
						html.Href("#"),
						html.Title(t("Back")),
						gomponents.Raw("&#x2190;"),
					),
					html.Span(html.ID("crTitle"), html.Class("cr-title")),
					html.Span(html.ID("crPos"), html.Class("cr-pos")),
					html.Button(
						html.ID("crDir"),
						html.Type("button"),
						html.Title(t("Reading direction")),
					),
					html.Button(
						html.ID("crTwo"),
						html.Type("button"),
						html.Title(t("Two pages")),
						gomponents.Text("▯▯"),
					),
					html.Button(
						html.ID("crFit"),
						html.Type("button"),
						html.Title(t("Fit to width or height")),
					),
				),
				html.Div(html.ID("crPages"), html.Class("cr-pages")),
				html.Input(
					html.Type("range"),
					html.ID("crSlider"),
					html.Min("1"),
					html.Value("1"),
					gomponents.Attr("aria-label", t("Page")),
				),
			),
			html.Script(
				gomponents.Raw(
					logger.JoinStrings(
						"var crID = ",
						strconv.FormatUint(id, 10),
						", crCsrf = ",
						jsString(getCSRFToken(c)),
						", crBase = ",
						jsString(base),
						", crBack = ",
						jsString(back),
						", crShared = ",
						strconv.FormatBool(currentSharePlayback(c) != nil),
						", crTexts = ",
						string(jsonValue(map[string]string{
							"ltr": t(
								"Left to right",
							),
							"rtl":    t("Right to left (manga)"),
							"width":  t("Fit width"),
							"height": t("Fit height"),
							"end":    t("The end."),
							"next":   t("Next"),
						})),
						";\n"+comicReaderJS,
					),
				),
			),
		),
	)).Render(c.Writer)
}

// HandleLibraryComicPages describes a file for the reader
// (/library/comic/:id/pages): pages, where to start, the series'
// files before and after, the direction and the way back.
func HandleLibraryComicPages(c *gin.Context) {
	id, f := comicFileOf(c, c.Param("id"))
	if f == nil {
		return
	}

	pages, err := comics.Pages(c.Request.Context(), f.Location)
	if err != nil || len(pages) == 0 {
		c.JSON(http.StatusOK, gin.H{"error": t("This file has no readable pages.")})

		return
	}

	if p := currentSharePlayback(c); p != nil {
		c.JSON(http.StatusOK, gin.H{
			"id": id, "pages": len(pages), "start": 0, "rtl": f.Kind == "manga",
			"title": p.link.Title, "back": logger.JoinStrings(p.base, "?closed=1"),
		})

		return
	}

	if f.Pages != len(pages) {
		n := len(pages)
		database.ExecN("update comic_files set page_count = ? where id = ?", &n, &id)
	}

	start := 0

	var pos float64

	database.GetdatarowArgs(
		"select position from play_history where username = ? and kind = 'comic' and file_id = ?",
		accName(accessOf(c)),
		&pos,
		&id,
	)

	if pos > 0 && pos < float64(len(pages)) {
		start = int(pos) - 1
	}

	// The series' files in the same list, by number.
	ids := database.GetrowsN[uint](
		false,
		0,
		`select f.id from comic_files f inner join comics e on e.id = f.comic_id
		inner join dbcomics d on d.id = f.dbcomic_id where d.slug = ? and e.listname = ? COLLATE NOCASE
		order by cast(nullif(d.number, '') as real), f.id`,
		&f.Slug,
		&f.Listname,
	)

	prev, next := uint(0), uint(0)

	for idIndex := range ids {
		if uint64(ids[idIndex]) != id {
			continue
		}

		if idIndex > 0 {
			prev = ids[idIndex-1]
		}

		if idIndex+1 < len(ids) {
			next = ids[idIndex+1]
		}
	}

	back := "/library"
	if cfg := mediaConfigOfList(f.Listname); cfg != nil {
		back = logger.JoinStrings(back, "?group=", url.QueryEscape(
			cfg.NamePrefix,
		), "#comic/", strconv.FormatUint(
			uint64(f.ComicID),
			10,
		))
	}

	c.JSON(http.StatusOK, gin.H{
		"id": id, "pages": len(pages), "start": start, "rtl": f.Kind == "manga",
		"title": f.Title, "prev": prev, "next": next, "back": back,
	})
}

// HandleLibraryComicPage sends a page (/library/comic/:id/page/:n).
func HandleLibraryComicPage(c *gin.Context) {
	_, f := comicFileOf(c, c.Param("id"))
	if f == nil {
		return
	}

	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	b, name, err := comics.Page(c.Request.Context(), f.Location, n)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ct == "" {
		ct = http.DetectContentType(b)
	}

	if currentSharePlayback(c) == nil {
		c.Header("Cache-Control", "private, max-age=604800")
	}

	c.Data(http.StatusOK, ct, b)
}

// HandleLibraryComicFile sends a comic file to the browser (PDF, EPUB)
// (/library/comic/:id/file).
func HandleLibraryComicFile(c *gin.Context) {
	_, f := comicFileOf(c, c.Param("id"))
	if f == nil {
		return
	}

	c.Header("Content-Type", mediaContentType(f.Location))
	c.Header(
		"Content-Disposition",
		logger.JoinStrings("inline; filename*=UTF-8''", url.PathEscape(filepath.Base(f.Location))),
	)
	http.ServeFile(c.Writer, c.Request, f.Location)
}

// HandleLibraryComicProgress keeps the page read
// (/library/comic/progress: id, page).
func HandleLibraryComicProgress(c *gin.Context) {
	id, f := comicFileOf(c, c.PostForm("id"))
	if f == nil {
		return
	}

	page, _ := strconv.Atoi(c.PostForm("page"))

	user := accName(accessOf(c))
	if user == "" || page < 1 {
		c.JSON(http.StatusOK, gin.H{"ok": false})

		return
	}

	pages := f.Pages
	if pages <= 0 {
		if list, err := comics.Pages(c.Request.Context(), f.Location); err == nil {
			pages = len(list)
		}
	}

	fid := uint(id)
	started := database.Getdatarow[int](
		false,
		"select count() from play_history where username = ? and kind = 'comic' and file_id = ?",
		&user,
		&fid,
	) == 0

	h := database.PlayHistory{
		Username: user, Kind: "comic", FileID: fid, Title: f.Title,
		Position: float64(min(page, max(pages, 1))), Duration: float64(max(pages, 1)),
	}

	if err := database.PlayProgress(&h, started); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
