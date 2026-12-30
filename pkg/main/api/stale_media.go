package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Stale media (/admin/stale): movies, series, albums and audiobooks added
// long ago and not played since (by any account, in the Library player
// or an app), biggest first, to archive or delete in bulk. Archiving moves
// the entry's folder to the media group's archive_path, keeping its place
// below the group's data path.

// staleTypes are the kinds the view offers: what is played, not read.
var staleTypes = []string{"movie", "series", "album", "audiobook"}

// staleMaxRows caps the list.
const staleMaxRows = 500

// staleRow is an entry of the stale list.
type staleRow struct {
	ID       uint   `db:"id"`
	Title    string `db:"title"`
	Listname string `db:"listname"`
	Rootpath string `db:"rootpath"`
	Added    string `db:"added"`
	LastPlay string `db:"last_play"`
	Plays    int    `db:"plays"`
	Files    int    `db:"files"`
	Size     int64  `db:"size"`
}

// staleQuery is what the view lists.
type staleQuery struct {
	Type         string
	Group        string // media group name ("" all of the type)
	AddedMonths  int    // newest file older than this
	PlayedMonths int    // last play older than this (0: never played)
}

func staleQueryOf(c *gin.Context) staleQuery {
	q := staleQuery{
		Type:         c.DefaultQuery("type", "movie"),
		Group:        c.Query("group"),
		AddedMonths:  12,
		PlayedMonths: 12,
	}

	if v, err := strconv.Atoi(c.Query("added")); err == nil && v >= 0 && v <= 600 {
		q.AddedMonths = v
	}

	if v, err := strconv.Atoi(c.Query("played")); err == nil && v >= 0 && v <= 600 {
		q.PlayedMonths = v
	}

	if !slices.Contains(staleTypes, q.Type) {
		q.Type = "movie"
	}

	return q
}

// staleGroups are the media groups of a kind.
func staleGroups(k *libKind) []*config.MediaTypeConfig {
	var out []*config.MediaTypeConfig

	config.RangeSettingsMedia(func(_ string, cfgp *config.MediaTypeConfig) error {
		if strings.HasPrefix(cfgp.NamePrefix, k.Media.Prefix) {
			out = append(out, cfgp)
		}

		return nil
	})

	return out
}

// staleRows are the stale entries of the query, biggest first.
func staleRows(k *libKind, q staleQuery, now time.Time) []staleRow {
	title := "d.title"
	if k.Type == "series" {
		title = "d.seriename"
	}

	added := now.AddDate(0, -q.AddedMonths, 0).Format(time.DateTime)
	played := now.AddDate(0, -q.PlayedMonths, 0).Format(time.DateTime)
	args := []any{&k.Media.PlayKind, &added}

	playedCond := "x.last_play = ''"
	if q.PlayedMonths > 0 {
		playedCond = "(x.last_play = '' OR x.last_play < ?)"

		args = append(args, &played)
	}

	listCond := ""

	if q.Group != "" {
		var lists []string

		groups := staleGroups(k)
		for i := range groups {
			if !strings.EqualFold(groups[i].Name, q.Group) {
				continue
			}

			for li := range groups[i].Lists {
				lists = append(lists, groups[i].Lists[li].Name)
			}
		}

		if len(lists) == 0 {
			return nil
		}

		listCond = logger.JoinStrings(
			" AND e.listname COLLATE NOCASE IN (?",
			strings.Repeat(",?", len(lists)-1),
			")",
		)
		for i := range lists {
			args = append(args, &lists[i])
		}
	}

	limit := staleMaxRows

	args = append(args, &limit)

	return database.StructscanT[staleRow](false, 64, logger.JoinStrings(
		"SELECT e.id, COALESCE(",
		title,
		", '') AS title, COALESCE(e.listname, '') AS listname, COALESCE(e.rootpath, '') AS rootpath, ",
		"x.added, x.last_play, x.plays, x.files, x.size FROM ",
		k.From,
		" INNER JOIN (SELECT f.",
		k.Media.FilesFK,
		" AS eid, MAX(f.created_at) AS added, COALESCE(MAX(lp.last), '') AS last_play, ",
		"COALESCE(SUM(lp.plays), 0) AS plays, COUNT(*) AS files, COALESCE(SUM(f.file_size), 0) AS size FROM ",
		k.Media.FilesTable,
		" f ",
		"LEFT JOIN (SELECT file_id, MAX(updated_at) AS last, SUM(plays) AS plays FROM play_history WHERE kind = ? GROUP BY file_id) lp ",
		"ON lp.file_id = f.id GROUP BY f.",
		k.Media.FilesFK,
		") x ON x.eid = e.id ",
		"WHERE x.added < ? AND ",
		playedCond,
		listCond,
		" ORDER BY x.size DESC LIMIT ?",
	), args...)
}

// StaleMediaPage is the stale view (/admin/stale).
func StaleMediaPage(c *gin.Context) {
	q := staleQueryOf(c)
	k := libKindByType(q.Type)

	if k == nil || k.Media == nil {
		c.String(http.StatusNotFound, "unknown media type")

		return
	}

	rows := staleRows(k, q, time.Now())
	groups := staleGroups(k)

	archives := make(map[string]bool)
	for i := range groups {
		if strings.TrimSpace(groups[i].ArchivePath) == "" {
			continue
		}

		for li := range groups[i].Lists {
			archives[strings.ToLower(groups[i].Lists[li].Name)] = true
		}
	}

	typeOpts := make([]gomponents.Node, 0, len(staleTypes))
	for i := range staleTypes {
		kk := libKindByType(staleTypes[i])

		typeOpts = append(
			typeOpts,
			html.Option(
				html.Value(staleTypes[i]),
				gomponents.If(staleTypes[i] == q.Type, html.Selected()),
				gomponents.Text(kk.Label),
			),
		)
	}

	groupOpts := []gomponents.Node{html.Option(html.Value(""), gomponents.Text("All groups"))}
	for i := range groups {
		groupOpts = append(groupOpts, html.Option(
			html.Value(groups[i].Name),
			gomponents.If(
				strings.EqualFold(groups[i].Name, q.Group),
				html.Selected(),
			),
			gomponents.Text(groups[i].Name),
		))
	}

	var total int64

	trs := make([]gomponents.Node, 0, len(rows))
	for i := range rows {
		r := &rows[i]

		total += r.Size

		archive := archives[strings.ToLower(r.Listname)]
		last := shortTime(r.LastPlay)

		if last == "" {
			last = "never"
		}

		trs = append(trs, html.Tr(
			html.Td(html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input st-pick"),
				html.Value(
					strconv.FormatUint(uint64(r.ID), 10),
				),
				gomponents.If(archive, html.Data("archive", "1")),
				gomponents.Attr("aria-label", r.Title),
			)),
			html.Td(html.Title(r.Rootpath), gomponents.Text(r.Title)),
			html.Td(html.Class("small"), gomponents.Text(r.Listname), gomponents.If(archive, html.I(
				html.Class(
					"fa-solid fa-box-archive text-muted ms-1",
				),
				html.Title("The group has an archive folder"),
			))),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(shortTime(r.Added))),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(last)),
			html.Td(html.Class("text-end"), gomponents.Text(strconv.Itoa(r.Plays))),
			html.Td(html.Class("text-end"), gomponents.Text(strconv.Itoa(r.Files))),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Data("size", strconv.FormatInt(r.Size, 10)),
				gomponents.Text(formatFileSize(r.Size)),
			),
		))
	}

	numberField := func(name, label string, v int, help string) gomponents.Node {
		return html.Div(
			html.Class("col-auto"),
			html.Label(
				html.Class("form-label small mb-0"),
				html.For("st-"+name),
				gomponents.Text(label),
			),
			html.Input(
				html.Type("number"),
				html.Class("form-control form-control-sm"),
				html.Style("width:7rem"),
				html.ID("st-"+name),
				html.Name(
					name,
				),
				html.Min("0"),
				html.Max("600"),
				html.Value(strconv.Itoa(v)),
				html.Title(help),
			),
		)
	}

	body := html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-hourglass-end",
			"Stale Media",
			"Entries added long ago that nobody has played since (Library player and apps, every account), biggest first. "+
				"Archive moves an entry's folder to its media group's archive folder (archive_path); Delete removes the files. Both remove the entry from its list.",
		),
		html.Form(
			html.Method(
				"get",
			),
			html.Action("/admin/stale"),
			html.Class("row g-2 align-items-end mb-3"),
			html.Div(
				html.Class("col-auto"),
				html.Label(
					html.Class("form-label small mb-0"),
					html.For("st-type"),
					gomponents.Text("Type"),
				),
				html.Select(
					html.Class("form-select form-select-sm"),
					html.ID("st-type"),
					html.Name("type"),
					gomponents.Group(typeOpts),
				),
			),
			html.Div(
				html.Class("col-auto"),
				html.Label(
					html.Class("form-label small mb-0"),
					html.For("st-group"),
					gomponents.Text("Media group"),
				),
				html.Select(
					html.Class("form-select form-select-sm"),
					html.ID("st-group"),
					html.Name("group"),
					gomponents.Group(groupOpts),
				),
			),
			numberField(
				"added",
				"Added more than … months ago",
				q.AddedMonths,
				"The newest file of the entry is older than this",
			),
			numberField("played", "Not played for … months", q.PlayedMonths, "0: never played"),
			html.Div(
				html.Class("col-auto"),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-primary"),
					gomponents.Text("Show"),
				),
			),
		),
		html.Div(html.Class("card"), html.Div(
			html.Class("card-body"),
			html.Div(
				html.Class("d-flex flex-wrap align-items-center gap-2 mb-2"),
				html.Strong(
					gomponents.Text(
						fmt.Sprintf("%d entries, %s", len(rows), formatFileSize(total)),
					),
				),
				gomponents.If(
					len(rows) == staleMaxRows,
					html.Span(
						html.Class("text-muted small"),
						gomponents.Text(fmt.Sprintf("(the %d biggest)", staleMaxRows)),
					),
				),
				html.Span(html.Class("flex-grow-1")),
				html.Span(
					html.ID("stSel"),
					html.Class("small text-muted"),
					gomponents.Text("none selected"),
				),
				html.Div(
					html.Class("form-check form-check-inline mb-0"),
					html.Input(
						html.Type("checkbox"),
						html.Class("form-check-input"),
						html.ID("stExclude"),
						html.Checked(),
					),
					html.Label(
						html.Class("form-check-label small"),
						html.For("stExclude"),
						gomponents.Text("Keep out of the lists (exclude)"),
					),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-primary"),
					html.ID("stArchive"),
					html.Disabled(),
					gomponents.Attr(
						"onclick",
						"staleApply('archive')",
					),
					html.I(html.Class("fa-solid fa-box-archive me-1")),
					gomponents.Text("Archive"),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					html.ID("stDelete"),
					html.Disabled(),
					gomponents.Attr(
						"onclick",
						"staleApply('delete')",
					),
					html.I(html.Class("fa-solid fa-trash me-1")),
					gomponents.Text("Delete"),
				),
			),
			gomponents.If(
				len(rows) == 0,
				html.P(html.Class("text-muted mb-0"), gomponents.Text("Nothing matches.")),
			),
			gomponents.If(len(rows) > 0, html.Div(html.Class("table-responsive"), html.Table(
				html.Class("table table-sm table-hover align-middle mb-0"),
				html.THead(html.Tr(
					html.Th(
						html.Input(
							html.Type("checkbox"),
							html.Class("form-check-input"),
							html.ID("stAll"),
							gomponents.Attr("aria-label", "Select all"),
						),
					),
					html.Th(
						gomponents.Text("Title"),
					),
					html.Th(gomponents.Text("List")),
					html.Th(gomponents.Text("Added")),
					html.Th(
						gomponents.Text("Last played"),
					),
					html.Th(html.Class("text-end"), gomponents.Text("Plays")),
					html.Th(
						html.Class("text-end"),
						gomponents.Text("Files"),
					),
					html.Th(html.Class("text-end"), gomponents.Text("Size")),
				)),
				html.TBody(gomponents.Group(trs)),
			))),
		)),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings(
					"var staleType = ",
					jsString(k.Type),
					", staleCsrf = ",
					jsString(getCSRFToken(c)),
					";\n",
					staleJS,
				),
			),
		),
	)

	renderPageIn(c, "Stale Media", true, body)
}

const staleJS = `
function staleFmt(n) { var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return n.toFixed(i ? 1 : 0) + ' ' + u[i]; }
function staleUpdate() {
	var picks = Array.prototype.slice.call(document.querySelectorAll('.st-pick:checked'));
	var size = picks.reduce(function (s, c) { return s + (+c.closest('tr').querySelector('[data-size]').dataset.size); }, 0);
	document.getElementById('stSel').textContent = picks.length ? picks.length + ' selected, ' + staleFmt(size) : 'none selected';
	document.getElementById('stDelete').disabled = !picks.length;
	document.getElementById('stArchive').disabled = !picks.length || picks.some(function (c) { return !c.dataset.archive; });
	document.getElementById('stArchive').title = picks.some(function (c) { return !c.dataset.archive; }) ? 'Some selected groups have no archive folder (archive_path)' : '';
}
document.addEventListener('change', function (e) {
	if (e.target.id === 'stAll') { document.querySelectorAll('.st-pick').forEach(function (c) { c.checked = e.target.checked; }); }
	if (e.target.id === 'stAll' || e.target.classList.contains('st-pick')) { staleUpdate(); }
});
function staleApply(action) {
	var ids = Array.prototype.map.call(document.querySelectorAll('.st-pick:checked'), function (c) { return c.value; });
	if (!ids.length) { return; }
	var what = action === 'archive' ? 'Move ' + ids.length + ' entries to the archive folder?' : 'Delete the files of ' + ids.length + ' entries? This can\'t be undone.';
	var go = function () {
		var body = new URLSearchParams({ type: staleType, action: action, ids: ids.join(','), exclude: document.getElementById('stExclude').checked ? '1' : '' });
		fetch('/admin/stale/apply', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': staleCsrf }, body: body })
			.then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); })
			.then(function (j) {
				if (typeof showToaster === 'function') { showToaster('success', (action === 'archive' ? 'Archiving ' : 'Deleting ') + j.queued + ' entries in the background (job "' + j.job + '").'); }
				document.querySelectorAll('.st-pick:checked').forEach(function (c) { c.closest('tr').classList.add('opacity-50'); c.checked = false; c.disabled = true; });
				staleUpdate();
			})
			.catch(function (e) { alert(e.message); });
	};
	if (typeof confirmAction === 'function') { confirmAction(action === 'archive' ? 'Archive' : 'Delete', what, go, { confirmLabel: action === 'archive' ? 'Archive' : 'Delete', danger: action !== 'archive' }); } else if (confirm(what)) { go(); }
}
`

// HandleStaleApply archives or deletes the chosen entries in a job
// (/admin/stale/apply: type, action, ids, exclude).
func HandleStaleApply(c *gin.Context) {
	k := libKindByType(c.PostForm("type"))
	action := c.PostForm("action")

	if k == nil || k.Media == nil || !slices.Contains(staleTypes, k.Type) ||
		(action != "archive" && action != "delete") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown type or action"})

		return
	}

	var ids []uint64

	for s := range strings.SplitSeq(c.PostForm("ids"), ",") {
		if id, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}

	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing selected"})

		return
	}

	exclude := c.PostForm("exclude") == "1"
	name := logger.JoinStrings(
		"stale_",
		action,
		"_",
		k.Type,
		"_",
		strconv.FormatInt(time.Now().Unix(), 10),
	)

	if err := worker.Dispatch(name, func(_ uint32, ctx context.Context) error {
		return staleRun(ctx, k, ids, action, exclude)
	}, worker.QueueData); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"queued": len(ids), "job": name})
}

// staleRun archives or deletes entries one after the other; an entry
// whose files can't be moved or deleted stays in its list.
func staleRun(ctx context.Context, k *libKind, ids []uint64, action string, exclude bool) error {
	done, failed := 0, 0

	for i := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		id := &ids[i]

		var err error

		if action == "archive" {
			err = staleArchive(k, id)
		} else {
			err = staleDelete(k, id)
		}

		if err == nil && exclude {
			err = excludeLibraryEntry(k, id)
		}

		if err == nil {
			err = deleteLibraryEntry(k, id)
		}

		if err != nil {
			failed++

			logger.Logtype("error", 0).
				Err(err).
				Str("type", k.Type).
				Uint64(logger.StrID, *id).
				Str("action", action).
				Msg("Stale media")

			continue
		}

		done++
	}

	logger.Logtype("info", 0).
		Str("type", k.Type).
		Str("action", action).
		Int("done", done).
		Int("failed", failed).
		Msg("Stale media")

	if failed > 0 {
		return fmt.Errorf("stale media: %d of %d entries failed", failed, len(ids))
	}

	return nil
}

// staleFiles are the entry's file locations.
func staleFiles(k *libKind, id *uint64) []string {
	return database.GetrowsN[string](
		false,
		16,
		logger.JoinStrings(
			"SELECT location FROM ",
			k.Media.FilesTable,
			" WHERE ",
			k.Media.FilesFK,
			" = ?",
		),
		id,
	)
}

// staleDelete removes the entry's files (not when its group switches file
// deletion off).
func staleDelete(k *libKind, id *uint64) error {
	if groupDisables(k, id, groupFileDelete) {
		return errors.New("deleting files is switched off for this media group")
	}

	locs := staleFiles(k, id)
	for i := range locs {
		if _, err := scanner.RemoveFile(locs[i]); err != nil {
			return fmt.Errorf("delete %s: %w", locs[i], err)
		}
	}

	return nil
}

var errNoArchive = errors.New("the media group has no archive folder (archive_path)")

// staleArchive moves the entry's folder (with its subtitles, artwork and
// other files) into the group's archive folder, at its place below the
// group's data path; files outside that folder move one by one.
func staleArchive(k *libKind, id *uint64) error {
	row, err := database.Structscan[staleRow](
		logger.JoinStrings(
			"SELECT id, COALESCE(listname, '') AS listname, COALESCE(rootpath, '') AS rootpath FROM ",
			k.entryTable(),
			" WHERE id = ?",
		),
		false,
		id,
	)
	if err != nil {
		return err
	}

	cfgp := mediaConfigOfList(row.Listname)
	if cfgp == nil || strings.TrimSpace(cfgp.ArchivePath) == "" {
		return errNoArchive
	}

	archive := filepath.Clean(cfgp.ArchivePath)
	roots := staleDataRoots(cfgp)
	locs := staleFiles(k, id)

	root := filepath.Clean(row.Rootpath)
	whole := row.Rootpath != "" && !slices.Contains(roots, root)

	for i := range locs {
		if !strings.HasPrefix(locs[i], logger.JoinStrings(root, string(filepath.Separator))) {
			whole = false
		}
	}

	if whole {
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			whole = false
		}
	}

	if whole {
		// A folder shared with other entries stays; their files move singly.
		prefix := logger.JoinStrings(root, string(filepath.Separator), "%")

		whole = database.Getdatarow[int](
			false,
			logger.JoinStrings("SELECT COUNT(*) FROM ", k.Media.FilesTable,
				" WHERE location LIKE ? AND ", k.Media.FilesFK, " != ?"),
			&prefix,
			id,
		) == 0
	}

	if whole {
		dst := staleFree(filepath.Join(archive, staleRel(roots, root)))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}

		return scanner.MoveFolder(root, dst, scanner.MoveFileOptions{})
	}

	for i := range locs {
		dir := filepath.Join(archive, filepath.Dir(staleRel(roots, locs[i])))
		if _, err := os.Lstat(filepath.Join(dir, filepath.Base(locs[i]))); err == nil {
			return fmt.Errorf("archive %s: the archive folder already has that file", locs[i])
		}

		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}

		if _, err := scanner.MoveFile(
			locs[i],
			nil,
			dir,
			"",
			scanner.MoveFileOptions{UseNil: true},
		); err != nil {
			return fmt.Errorf("archive %s: %w", locs[i], err)
		}
	}

	return nil
}

// staleDataRoots are the folders of the group's data paths.
func staleDataRoots(cfgp *config.MediaTypeConfig) []string {
	out := make([]string, 0, len(cfgp.Data))
	for i := range cfgp.Data {
		if p := cfgp.Data[i].CfgPath; p != nil && p.Path != "" {
			out = append(out, filepath.Clean(p.Path))
		}
	}

	return out
}

// staleRel is path below the data root it is in, else its last two parts
// (the folder and the name).
func staleRel(roots []string, path string) string {
	for i := range roots {
		if rel, err := filepath.Rel(
			roots[i],
			path,
		); err == nil && rel != "." &&
			!strings.HasPrefix(rel, "..") {
			return rel
		}
	}

	return filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
}

// staleFree is the folder path, or path with " (2)", " (3)", ... when it
// is taken.
func staleFree(path string) string {
	out := path

	for n := 2; ; n++ {
		if _, err := os.Lstat(out); errors.Is(err, os.ErrNotExist) {
			return out
		}

		out = logger.JoinStrings(path, " (", strconv.Itoa(n), ")")
	}
}
