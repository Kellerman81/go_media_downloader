package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Import form of the Refused Files page: imports one refused file now,
// as a title the admin picks and/or without the runtime or language check.

// refusedImportsMax is how many imports of the form the page remembers.
const refusedImportsMax = 20

var (
	errRefusedGone   = errors.New("the file is not on the list any more")
	errRefusedGroup  = errors.New("no media group with structure on imports the file's folder")
	errRefusedTitle  = errors.New("the group has no such title: pick a suggestion, or enter a list entry id or an IMDb id")
	errRefusedQueued = errors.New("the file is being imported already")
)

// refusedTarget is a media group and its import path a refused file is in.
type refusedTarget struct {
	cfgp   *config.MediaTypeConfig
	data   *config.MediaDataImportConfig
	folder string // the file's folder directly below the import path
}

// value names the target in the form.
func (t *refusedTarget) value() string {
	return logger.JoinStrings(t.cfgp.NamePrefix, "|", t.data.TemplatePath)
}

// refusedTargets are the groups that import the folder of file. A file
// directly in the import path has none: the import takes folders, and
// cleans them up.
func refusedTargets(isType uint, file string) []refusedTarget {
	kind := mtKindOf(isType)
	if kind == nil || kind.album() {
		return nil
	}

	var (
		out     []refusedTarget
		longest int
	)

	names := kind.configs()
	for nameIndex := range names {
		cfgp := config.GetSettingsMedia(names[nameIndex])
		if cfgp == nil || !cfgp.Structure || mtDefaultTemplate(cfgp) == "" {
			continue
		}

		for i := range cfgp.DataImport {
			data := &cfgp.DataImport[i]
			if data.CfgPath == nil || data.CfgPath.Path == "" {
				continue
			}

			root := filepath.Clean(data.CfgPath.Path)

			rel, err := filepath.Rel(root, file)
			if err != nil {
				continue
			}

			first, _, below := strings.Cut(rel, string(filepath.Separator))
			if !below || first == ".." {
				continue
			}

			// With an import path inside another, the inner one has the file:
			// for the outer one its download folder would be the inner path.
			if len(root) < longest {
				continue
			}

			if len(root) > longest {
				longest, out = len(root), nil
			}

			out = append(out, refusedTarget{
				cfgp: cfgp, data: data, folder: filepath.Join(root, first),
			})
		}
	}

	return out
}

// ── Titles ───────────────────────────────────────────────────────────────────

type refusedTitle struct {
	Label    string `db:"label"`
	Year     string `db:"year"`
	Imdb     string `db:"imdb"`
	Listname string `db:"listname"`
	ID       uint   `db:"id"`
}

// value is "Dune (2021), tt1160419, EN Movies #123" (shareItemID reads the id).
func (t *refusedTitle) value() string {
	parts := []string{t.Label}
	if len(t.Year) >= 4 && t.Year != "0" {
		parts[0] = logger.JoinStrings(t.Label, " (", t.Year[:4], ")")
	}

	if t.Imdb != "" {
		parts = append(parts, t.Imdb)
	}

	return logger.JoinStrings(
		logger.JoinStringsSep(append(parts, t.Listname), ", "),
		" #",
		strconv.FormatUint(uint64(t.ID), 10),
	)
}

// refusedTitleQueries select the list entries of a type: entry e, title d.
var refusedTitleQueries = map[uint]struct{ query, label, imdb string }{
	config.MediaTypeMovie: {
		query: "select e.id, d.title as label, coalesce(d.year, 0) as year, coalesce(d.imdb_id, '') as imdb, e.listname from movies e inner join dbmovies d on d.id = e.dbmovie_id where e.listname collate nocase in (?",
		label: "d.title", imdb: "d.imdb_id",
	},
	config.MediaTypeSeries: {
		query: "select e.id, d.seriename as label, coalesce(d.firstaired, '') as year, coalesce(d.imdb_id, '') as imdb, e.listname from series e inner join dbseries d on d.id = e.dbserie_id where e.listname collate nocase in (?",
		label: "d.seriename", imdb: "d.imdb_id",
	},
	config.MediaTypeBook: {
		query: "select e.id, d.title as label, coalesce(d.year, 0) as year, '' as imdb, e.listname from books e inner join dbbooks d on d.id = e.dbbook_id where e.listname collate nocase in (?",
		label: "d.title",
	},
	config.MediaTypeComic: {
		query: "select e.id, d.title as label, coalesce(d.year, 0) as year, '' as imdb, e.listname from comics e inner join dbcomics d on d.id = e.dbcomic_id where e.listname collate nocase in (?",
		label: "d.title",
	},
}

// refusedTitles are the list entries of the group the condition (on e and
// d, with one argument) selects.
func refusedTitles(
	cfgp *config.MediaTypeConfig,
	condition string,
	arg any,
	limit int,
) []refusedTitle {
	q, ok := refusedTitleQueries[cfgp.IsType]
	if !ok || len(cfgp.Lists) == 0 {
		return nil
	}

	args := make([]any, 0, len(cfgp.Lists)+2)
	for i := range cfgp.Lists {
		args = append(args, &cfgp.Lists[i].Name)
	}

	return database.StructscanT[refusedTitle](
		false,
		0,
		logger.JoinStrings(
			q.query, strings.Repeat(",?", len(cfgp.Lists)-1), ") and ", condition,
			" order by label, e.id limit ?",
		),
		append(args, arg, &limit)...,
	)
}

// searchRefusedTitles suggests titles of the group for what was typed.
func searchRefusedTitles(cfgp *config.MediaTypeConfig, search string) []refusedTitle {
	search = strings.TrimSpace(search)
	if len(search) < 2 {
		return nil
	}

	q := refusedTitleQueries[cfgp.IsType]
	if q.imdb != "" && logger.HasPrefixI(search, "tt") {
		if out := refusedTitles(cfgp, logger.JoinStrings(q.imdb, " = ?"), &search, 50); len(out) > 0 {
			return out
		}
	}

	pattern := logger.JoinStrings("%", escapeLikePattern(search), "%")

	return refusedTitles(cfgp, logger.JoinStrings(q.label, " like ? escape '\\'"), &pattern, 50)
}

// findRefusedTitle is the list entry the form's title field names: a
// suggestion, a list entry id or an IMDb id.
func findRefusedTitle(cfgp *config.MediaTypeConfig, value string) *refusedTitle {
	var found []refusedTitle

	if id := shareItemID(value); id != 0 {
		found = refusedTitles(cfgp, "e.id = ?", &id, 1)
	} else if q := refusedTitleQueries[cfgp.IsType]; q.imdb != "" && logger.HasPrefixI(value, "tt") {
		found = refusedTitles(cfgp, logger.JoinStrings(q.imdb, " = ?"), &value, 1)
	}

	if len(found) == 0 {
		return nil
	}

	return &found[0]
}

// ── Imports ──────────────────────────────────────────────────────────────────

type refusedImport struct {
	started  time.Time
	err      error
	file     string
	title    string // the title it is imported as; empty: the matched one
	finished bool
}

var (
	refusedImportsMu sync.Mutex
	refusedImports   []*refusedImport // newest first
)

// startRefusedImport notes an import, unless one of the file is running.
func startRefusedImport(file, title string) *refusedImport {
	refusedImportsMu.Lock()
	defer refusedImportsMu.Unlock()

	if slices.ContainsFunc(refusedImports, func(r *refusedImport) bool {
		return r.file == file && !r.finished
	}) {
		return nil
	}

	r := &refusedImport{file: file, title: title, started: time.Now()}
	refusedImports = slices.Insert(refusedImports, 0, r)

	// Running ones are kept: they block a second import of their file.
	for i := len(refusedImports) - 1; i >= refusedImportsMax; i-- {
		if refusedImports[i].finished {
			refusedImports = slices.Delete(refusedImports, i, i+1)
		}
	}

	return r
}

func (r *refusedImport) finish(err error) {
	refusedImportsMu.Lock()
	defer refusedImportsMu.Unlock()

	r.finished, r.err = true, err
}

func refusedImportRunning(file string) bool {
	refusedImportsMu.Lock()
	defer refusedImportsMu.Unlock()

	return slices.ContainsFunc(refusedImports, func(r *refusedImport) bool {
		return r.file == file && !r.finished
	})
}

// HandleRefusedFilesImport imports a refused file on the Data queue
// (POST /admin/refused-files/import: type, file, target, title, noruntime,
// nolanguage).
func HandleRefusedFilesImport(c *gin.Context) {
	if err := queueRefusedImport(c); err != nil {
		c.Redirect(
			http.StatusSeeOther,
			logger.JoinStrings(refusedFilesURL, "?error=", url.QueryEscape(logger.JoinStrings(
				filepath.Base(c.PostForm("file")), ": ", err.Error(),
			))),
		)

		return
	}

	c.Redirect(http.StatusSeeOther, refusedFilesURL)
}

func queueRefusedImport(c *gin.Context) error {
	file := c.PostForm("file")

	typeID, err := strconv.ParseUint(c.PostForm("type"), 10, 32)
	if err != nil {
		return errRefusedGone
	}

	// Only files the page lists: the form can't organize any other path.
	if !slices.ContainsFunc(refusedFiles(uint(typeID)), func(f refusedFile) bool {
		return f.Filepath == file
	}) {
		return errRefusedGone
	}

	targets := refusedTargets(uint(typeID), file)

	idx := slices.IndexFunc(targets, func(t refusedTarget) bool {
		return t.value() == c.PostForm("target")
	})
	if idx < 0 {
		return errRefusedGroup
	}

	target := targets[idx]
	opts := structure.OrganizeOptions{
		SkipRuntime:  c.PostForm("noruntime") != "",
		SkipLanguage: c.PostForm("nolanguage") != "",
	}
	title := ""

	if value := strings.TrimSpace(c.PostForm("title")); value != "" {
		found := findRefusedTitle(target.cfgp, value)
		if found == nil {
			return errRefusedTitle
		}

		opts.MediaID, title = found.ID, found.value()
	}

	run := startRefusedImport(file, title)
	if run == nil {
		return errRefusedQueued
	}

	logger.Logtype("info", 0).
		Str(logger.StrFile, file).
		Str("user", accName(accessOf(c))).
		Str("title", title).
		Bool("skip_runtime", opts.SkipRuntime).
		Bool("skip_language", opts.SkipLanguage).
		Msg("import of a refused file")

	// The start makes the name unique: the queue refuses a job of the same
	// name for a while, but a refused import is tried with other options.
	err = worker.Dispatch(
		logger.JoinStrings("refused_", target.cfgp.NamePrefix, "_", file, "_",
			strconv.FormatInt(run.started.UnixNano(), 10)),
		func(_ uint32, ctx context.Context) error {
			// A panic must not leave the file "importing" for good.
			err := errors.New("the import was aborted")
			defer func() { run.finish(err) }()

			err = structure.OrganizeMediaFile(ctx, file, target.folder, target.cfgp, target.data,
				mtDefaultTemplate(target.cfgp), opts)

			return err
		},
		worker.QueueData,
	)
	if err != nil {
		run.finish(err)
	}

	return err
}

// HandleRefusedFilesImports is the polled list of imports.
func HandleRefusedFilesImports(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(renderRefusedImports()))
}

// HandleRefusedFilesTitles answers the suggestions of the title field as
// datalist options (/admin/refused-files/titles?target=&title=).
func HandleRefusedFilesTitles(c *gin.Context) {
	opts := make([]gomponents.Node, 0)

	group, _, _ := strings.Cut(c.Query("target"), "|")
	if cfgp := config.GetSettingsMedia(group); cfgp != nil {
		// A picked suggestion ends in its id: nothing more to suggest.
		if search := c.Query("title"); !strings.Contains(search, " #") {
			found := searchRefusedTitles(cfgp, search)
			for i := range found {
				opts = append(opts, html.Option(html.Value(found[i].value())))
			}
		}
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, renderComponentToString(gomponents.Group(opts)))
}

// ── Rendering ────────────────────────────────────────────────────────────────

// renderRefusedImports lists the imports started from the page; it polls
// itself while one is running.
func renderRefusedImports() gomponents.Node {
	refusedImportsMu.Lock()
	defer refusedImportsMu.Unlock()

	if len(refusedImports) == 0 {
		return nil
	}

	running := false
	rows := make([]gomponents.Node, 0, len(refusedImports))

	for i := range refusedImports {
		r := refusedImports[i]

		badge, class, text := "imported", "bg-success", r.title

		switch {
		case !r.finished:
			running = true
			badge, class = "importing", "bg-info text-dark"
		case r.err != nil:
			badge, class, text = "refused", "bg-danger", r.err.Error()
		}

		rows = append(rows, html.Li(
			html.Class("list-group-item"),
			html.Span(html.Class(logger.JoinStrings("badge me-2 ", class)), gomponents.Text(badge)),
			html.Span(
				html.Class("text-break"),
				html.Title(r.file),
				gomponents.Text(filepath.Base(r.file)),
			),
			html.Div(html.Class("small text-muted"), gomponents.Text(logger.JoinStrings(
				r.started.Format("15:04"), mtIf(text != "", " · "), text,
			))),
		))
	}

	return html.Div(
		html.Class("card mb-3"),
		gomponents.If(running, gomponents.Group([]gomponents.Node{
			hx.Get(refusedFilesURL + "/imports"),
			hx.Trigger("every 2s"),
			hx.Target("#refusedImports"),
			hx.Swap("innerHTML"),
		})),
		html.Div(
			html.Class("card-header d-flex justify-content-between align-items-center"),
			gomponents.Text("Imports from this page"),
			html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href(refusedFilesURL),
				gomponents.Text("Reload the list"),
			),
		),
		html.Ul(append([]gomponents.Node{html.Class("list-group list-group-flush")}, rows...)...),
	)
}

// refusedImportForm is the row's form to import the file now. Music and
// audiobooks are matched as a folder: the Match Tester does that.
func refusedImportForm(
	f *refusedFile,
	isType uint,
	index int,
	cause, csrf string,
) gomponents.Node {
	if isType == config.MediaTypeMusic || isType == config.MediaTypeAudiobook {
		return html.A(
			html.Class("small"),
			html.Href("/admin/matchtester"),
			gomponents.Text("Choose the album in the Match Tester"),
		)
	}

	if refusedImportRunning(f.Filepath) {
		return html.Div(html.Class("small text-info"), gomponents.Text("Being imported"))
	}

	targets := refusedTargets(isType, f.Filepath)
	if len(targets) == 0 {
		return nil
	}

	typeValue := strconv.FormatUint(uint64(isType), 10)
	id := logger.JoinStrings("rf-", typeValue, "-", strconv.Itoa(index))

	groups := make([]gomponents.Node, 0, len(targets))
	for i := range targets {
		groups = append(groups, html.Option(
			html.Value(targets[i].value()),
			gomponents.Text(logger.JoinStrings(
				targets[i].cfgp.Name, " (", targets[i].data.TemplatePath, ")",
			)),
		))
	}

	placeholder, hint := "Title or list entry id", "Empty: the title the file name matches."
	if refusedTitleQueries[isType].imdb != "" {
		placeholder = "Title, list entry id or IMDb id"
	}

	video := isType == config.MediaTypeMovie || isType == config.MediaTypeSeries
	if isType == config.MediaTypeSeries {
		hint = "Empty: the series the file name matches. The episode always comes from the file name."
	}

	return html.Details(
		html.Class("mt-1"),
		html.Summary(html.Class("small text-primary"), gomponents.Text("Import…")),
		html.Form(
			html.Class("border rounded p-2 mt-1"),
			html.Method("post"),
			html.Action(refusedFilesURL+"/import"),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Input(html.Type("hidden"), html.Name("type"), html.Value(typeValue)),
			html.Input(html.Type("hidden"), html.Name("file"), html.Value(f.Filepath)),
			html.Div(
				html.Class("row g-2"),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label small mb-0"),
						html.For(id+"-target"),
						gomponents.Text("Group"),
					),
					html.Select(
						html.Class("form-select form-select-sm"),
						html.ID(id+"-target"),
						html.Name("target"),
						gomponents.Group(groups),
					),
				),
				html.Div(
					html.Class("col-md-8"),
					html.Label(
						html.Class("form-label small mb-0"),
						html.For(id+"-title"),
						gomponents.Text("Import as"),
					),
					html.Input(
						html.Type("text"),
						html.Class("form-control form-control-sm"),
						html.ID(id+"-title"),
						html.Name("title"),
						html.Placeholder(placeholder),
						gomponents.Attr("list", id+"-titles"),
						gomponents.Attr("autocomplete", "off"),
						hx.Get(refusedFilesURL+"/titles"),
						hx.Trigger("input changed delay:300ms"),
						hx.Target(logger.JoinStrings("#", id, "-titles")),
						hx.Swap("innerHTML"),
						hx.Include(logger.JoinStrings("#", id, "-target")),
					),
					html.DataList(html.ID(id+"-titles")),
					html.Div(html.Class("form-text"), gomponents.Text(hint)),
				),
			),
			gomponents.If(video, html.Div(
				refusedCheckbox(id+"-noruntime", "noruntime", "Skip the runtime check",
					cause == "wrong runtime"),
				refusedCheckbox(id+"-nolanguage", "nolanguage", "Skip the language check",
					cause == "wrong language"),
				html.Div(html.Class("form-text"), gomponents.Text(
					"The import can still delete the file: if the library has one at least as good, or if a check left on fails (a wrong language, or a wrong runtime with delete_wrong_runtime).",
				)),
			)),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-sm btn-primary mt-2"),
				html.I(html.Class("fa-solid fa-file-import me-1")),
				gomponents.Text("Import now"),
			),
		),
	)
}

func refusedCheckbox(id, name, label string, checked bool) gomponents.Node {
	return html.Div(
		html.Class("form-check form-check-inline mt-2"),
		html.Input(
			html.Type("checkbox"),
			html.Class("form-check-input"),
			html.ID(id),
			html.Name(name),
			html.Value("1"),
			gomponents.If(checked, html.Checked()),
		),
		html.Label(html.Class("form-check-label small"), html.For(id), gomponents.Text(label)),
	)
}
