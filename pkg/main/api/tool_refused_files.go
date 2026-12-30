package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Refused Files (Library Tasks): the files in the import folders the
// structure job refused and will refuse again, with the reason.

const refusedFilesURL = "/admin/refused-files"

// refusedFilesMax is how many files of a media type the page lists.
const refusedFilesMax = 300

// refusedReasons say what the errors of the structure job mean.
var refusedReasons = map[string]string{
	"wrong runtime":       "The runtime doesn't fit the title (max_runtime_difference of the path)",
	"check sub files":     "The folder holds a second video or a disallowed file",
	"wrong language":      "Wrong audio language",
	"lower quality":       "The library already has a file at least as good",
	"small file":          "Smaller than min_video_size",
	"unwanted title":      "The title is unwanted (check_title)",
	"no valid IDs":        "No title of the library matched",
	"no dbid found":       "No title of the library matched",
	"listcfg not found":   "No list of the group has the title",
	"no ListID found":     "No list of the group has the title",
	"generating filename": "The file name couldn't be made",
}

type refusedType struct {
	label  string
	isType uint
}

var refusedTypes = []refusedType{
	{"Movies", config.MediaTypeMovie},
	{"Series", config.MediaTypeSeries},
	{"Music", config.MediaTypeMusic},
	{"Audiobooks", config.MediaTypeAudiobook},
	{"Books", config.MediaTypeBook},
	{"Comics", config.MediaTypeComic},
}

type refusedFile struct {
	CreatedAt   time.Time `db:"created_at"`
	LastChecked time.Time `db:"last_checked"`
	Filepath    string    `db:"filepath"`
	ParsedData  string    `db:"parsed_data"`
}

// reason is the error the import refused the file with.
func (f *refusedFile) reason() string {
	i := strings.LastIndex(f.ParsedData, " Error: ")
	if i < 0 {
		return ""
	}

	return f.ParsedData[i+len(" Error: "):]
}

// refusedFiles are the files of a media type the import refused that are
// still there, first refused first.
func refusedFiles(isType uint) []refusedFile {
	rows := database.StructscanT[refusedFile](
		false,
		0,
		logger.JoinStrings(
			"select created_at, last_checked, filepath, parsed_data from ",
			mtstrings.GetStringsMap(isType, "TableUnmatched"),
			" where listname = ? collate nocase and last_checked is not null and parsed_data like '% Error: %' order by created_at, id limit ?",
		),
		&logger.StrStructure,
		new(refusedFilesMax),
	)

	out := rows[:0]

	for i := range rows {
		if _, err := os.Stat(rows[i].Filepath); err == nil {
			out = append(out, rows[i])
		}
	}

	return out
}

func adminPageRefusedFiles(c *gin.Context) {
	csrf := getCSRFToken(c)
	sections := make([]gomponents.Node, 0, len(refusedTypes))

	for i := range refusedTypes {
		rt := &refusedTypes[i]

		files := refusedFiles(rt.isType)
		if len(files) == 0 {
			continue
		}

		rows := make([]gomponents.Node, 0, len(files))
		for fileIndex := range files {
			rows = append(rows, refusedFileRow(&files[fileIndex], rt.isType, fileIndex, csrf))
		}

		sections = append(sections, html.H5(
			html.Class("mt-3"),
			gomponents.Textf("%s (%d)", rt.label, len(files)),
		), html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(html.Style("min-width:17rem"), gomponents.Text("File")),
				html.Th(gomponents.Text("Why")),
				html.Th(gomponents.Text("First refused")),
				html.Th(gomponents.Text("Last try")),
				html.Th(),
			)),
			html.TBody(rows...),
		)))
	}

	if len(sections) == 0 {
		sections = append(sections, html.P(
			html.Class("text-muted"),
			gomponents.Text("No refused files in the import folders."),
		))
	}

	var done gomponents.Node

	if f := c.Query("retry"); f != "" {
		done = html.Div(
			html.Class("alert alert-info"),
			gomponents.Textf("%s is tried again when the import job of its folder runs next.", f),
		)
	}

	if f := c.Query("deleted"); f != "" {
		done = html.Div(html.Class("alert alert-success"), gomponents.Textf("Deleted: %s", f))
	}

	if e := c.Query("error"); e != "" {
		done = html.Div(html.Class("alert alert-warning"), gomponents.Text(e))
	}

	renderPageIn(c, "Refused Files", false, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-file-circle-xmark",
			"Refused Files",
			"Files in the import folders the import refused, and why. Files with a wrong runtime or a second video in their folder are tried again only every 3 days, a day after they were first refused. Correct the cause (the folder's id, the title's runtime, the extra file) and choose Try again, choose Import to set the title yourself or to leave out the runtime or language check, or choose Delete to remove the file or its whole download folder.",
		),
		done,
		html.Div(html.ID("refusedImports"), renderRefusedImports()),
		gomponents.Group(sections),
	))
}

func refusedFileRow(f *refusedFile, isType uint, index int, csrf string) gomponents.Node {
	cause := f.reason()
	reason := cause
	if r, ok := refusedReasons[reason]; ok {
		reason = r
	}

	deleteID := logger.JoinStrings("rfd-", strconv.FormatUint(uint64(isType), 10), "-", strconv.Itoa(index))

	return html.Tr(
		html.Td(
			html.Class("text-break"),
			html.Div(html.Class("fw-semibold"), gomponents.Text(filepath.Base(f.Filepath))),
			html.Div(
				html.Class("small text-muted"),
				gomponents.Text(filepath.Dir(f.Filepath)),
			),
			refusedImportForm(f, isType, index, cause, csrf),
			html.Div(html.ID(deleteID)),
		),
		html.Td(html.Class("small"), gomponents.Text(reason)),
		html.Td(
			html.Class("small text-nowrap"),
			gomponents.Text(f.CreatedAt.Local().Format("2006-01-02 15:04")),
		),
		// last_checked is stored in local time.
		html.Td(
			html.Class("small text-nowrap"),
			gomponents.Text(f.LastChecked.Format("2006-01-02 15:04")),
		),
		html.Td(html.Class("text-end"), html.Form(
			html.Method("post"),
			html.Action(refusedFilesURL+"/retry"),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Input(
				html.Type("hidden"),
				html.Name("type"),
				html.Value(strconv.FormatUint(uint64(isType), 10)),
			),
			html.Input(html.Type("hidden"), html.Name("file"), html.Value(f.Filepath)),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-sm btn-outline-primary text-nowrap"),
				html.I(html.Class("fa-solid fa-rotate-right me-1")),
				gomponents.Text("Try again"),
			),
		), refusedDeleteOpen(isType, f.Filepath, deleteID)),
	)
}

// HandleRefusedFilesRetry takes a file off the unmatched list, so the next
// import tries it (POST /admin/refused-files/retry: type, file).
func HandleRefusedFilesRetry(c *gin.Context) {
	file := c.PostForm("file")

	for i := range refusedTypes {
		if strconv.FormatUint(uint64(refusedTypes[i].isType), 10) == c.PostForm("type") && file != "" {
			database.RemoveUnmatchedUnder(refusedTypes[i].isType, file)
			c.Redirect(
				http.StatusSeeOther,
				logger.JoinStrings(
					refusedFilesURL, "?retry=", url.QueryEscape(filepath.Base(file)),
				),
			)

			return
		}
	}

	c.Redirect(http.StatusSeeOther, refusedFilesURL)
}
