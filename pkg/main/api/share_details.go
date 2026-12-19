package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The details of a shared entry, as in the Library's dialog: cover,
// title, facts, genres and description, with the link's play or download
// buttons. A collection shows its movies as covers; each opens these
// details in an overlay.

const shareCSS = `
.share-cover{width:200px;aspect-ratio:2/3;object-fit:cover;align-self:flex-start;background:var(--bs-tertiary-bg);flex-shrink:0}
.share-cover.share-square{aspect-ratio:1/1}
.share-tagline{font-style:italic;color:var(--bs-secondary-color);margin-bottom:.5rem}
.share-episode{border-left:3px solid var(--bs-primary,#3b7ddd);background:var(--bs-tertiary-bg);border-radius:.4rem;padding:.75rem 1rem;margin:.75rem 0}
.share-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:1rem}
.share-card{all:unset;cursor:pointer;display:block;min-width:0}
.share-card:focus-visible{outline:2px solid var(--bs-primary,#3b7ddd);outline-offset:3px;border-radius:.5rem}
.share-card-cover{position:relative;aspect-ratio:2/3;border-radius:.5rem;overflow:hidden;background:var(--bs-tertiary-bg);box-shadow:0 1px 3px rgba(0,0,0,.15);transition:transform .15s,box-shadow .15s}
.share-card:hover .share-card-cover{transform:translateY(-2px);box-shadow:0 6px 16px rgba(0,0,0,.25)}
.share-card-cover img{width:100%;height:100%;object-fit:cover;display:block}
.share-card-badge{position:absolute;top:.4rem;right:.4rem}
.share-card-meta{position:absolute;left:0;right:0;bottom:0;padding:2.5rem .6rem .5rem;color:#fff;background:linear-gradient(transparent,rgba(0,0,0,.85));text-shadow:0 1px 2px rgba(0,0,0,.6)}
.share-card-title{font-weight:600;font-size:.9rem;line-height:1.2;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.share-card-sub{font-size:.75rem;opacity:.85}
.share-overlay{position:fixed;inset:0;z-index:1050;background:rgba(0,0,0,.6);overflow-y:auto;padding:2rem 1rem}
.share-overlay-box{max-width:56rem;margin:0 auto;position:relative}
.share-overlay-close{position:absolute;top:.75rem;right:.75rem;z-index:2}
@media (max-width:575px){.share-cover{width:140px}.share-grid{grid-template-columns:repeat(auto-fill,minmax(42vw,1fr))}.share-overlay{padding:.5rem}}
`

const shareJS = `
function shareOpen(id) {
	shareClose();
	var o = document.getElementById(id);
	if (!o) { return; }
	o.classList.remove('d-none');
	document.body.style.overflow = 'hidden';
	var b = o.querySelector('.share-overlay-close');
	if (b) { b.focus(); }
}
function shareClose() {
	document.querySelectorAll('.share-overlay').forEach(function (o) { o.classList.add('d-none'); });
	document.body.style.overflow = '';
}
document.addEventListener('keydown', function (e) { if (e.key === 'Escape') { shareClose(); } });
`

// shareHead is the share pages' style and script.
func shareHead() gomponents.Node {
	return gomponents.Group([]gomponents.Node{
		html.StyleEl(gomponents.Raw(shareCSS)),
		html.Script(gomponents.Raw(shareJS)),
	})
}

// shareEntry is an entry of a link with its metadata in the visitor's
// language.
type shareEntry struct {
	*libItem
	Runtime int    `db:"runtime"`
	Tagline string `db:"tagline"`
	Network string `db:"network"`
	Status  string `db:"status"`
}

func loadShareEntry(c *gin.Context, k *libKind, entryID uint) *shareEntry {
	id := uint64(entryID)

	it := loadLibraryItem(k, &id)
	if it == nil {
		return nil
	}

	rows := []libRow{it.libRow}
	libTranslate(k, rows, requestLanguage(c))

	it.libRow = rows[0]

	e := &shareEntry{libItem: it}

	var query string

	switch k.Type {
	case "movie":
		query = `SELECT COALESCE(runtime, 0) AS runtime, COALESCE(tagline, '') AS tagline, '' AS network,
			COALESCE(status, '') AS status FROM dbmovies WHERE id = ?`

	case "series":
		query = `SELECT COALESCE(CAST(runtime AS INTEGER), 0) AS runtime, '' AS tagline,
			COALESCE(network, '') AS network, COALESCE(status, '') AS status FROM dbseries WHERE id = ?`
	}

	if query != "" {
		if m := database.StructscanT[shareEntry](false, 1, query, &it.DbID); len(m) > 0 {
			e.Runtime, e.Tagline, e.Network, e.Status = m[0].Runtime, m[0].Tagline, m[0].Network, m[0].Status
		}
	}

	return e
}

// shareCoverURL is the cover of the link's entry, or of a movie of its
// collection.
func shareCoverURL(s *database.ShareLink, entryID uint) string {
	u := logger.JoinStrings("/share/", s.Token, "/cover")
	if entryID != 0 && entryID != s.EntryID {
		u = logger.JoinStrings(u, "?entry=", strconv.FormatUint(uint64(entryID), 10))
	}

	return u
}

// shareFacts is the entry's line of artist, year, length, network and
// status.
func shareFacts(e *shareEntry) string {
	facts := make([]string, 0, 5)
	if e.Sub != "" {
		facts = append(facts, e.Sub)
	}

	if e.Year > 0 {
		facts = append(facts, strconv.Itoa(e.Year))
	}

	if e.Runtime > 0 {
		facts = append(facts, tf("%d min", e.Runtime))
	}

	if e.Network != "" && e.Network != e.Sub {
		facts = append(facts, e.Network)
	}

	if e.Status != "" && e.Status != "Released" {
		facts = append(facts, e.Status)
	}

	return logger.JoinStringsSep(facts, " · ")
}

// shareGenres are the genres as plain badges (the Library's open a filter).
func shareGenres(genres string) gomponents.Node {
	names := splitGenres(genres)
	if len(names) == 0 {
		return nil
	}

	badges := make([]gomponents.Node, 0, len(names))
	for nameIndex := range names {
		g := names[nameIndex]
		badges = append(
			badges,
			html.Span(html.Class("badge rounded-pill bg-secondary"), gomponents.Text(g)),
		)
	}

	return html.Div(html.Class("d-flex flex-wrap gap-1 mb-2"), gomponents.Group(badges))
}

// shareHero is the details of an entry: cover, badges, title, facts,
// genres and description; body (buttons, episode, files) below them.
func shareHero(
	s *database.ShareLink,
	k *libKind,
	e *shareEntry,
	body ...gomponents.Node,
) gomponents.Node {
	overview := e.Overview
	if overview == "" {
		overview = t("No description available.")
	}

	cover := "share-cover rounded shadow-sm"
	if k.Square {
		cover = logger.JoinStrings(cover, " share-square")
	}

	return html.Div(
		html.Class("d-flex flex-column flex-sm-row gap-4"),
		html.Img(html.Class(cover), html.Src(shareCoverURL(s, e.ID)), html.Alt(""),
			gomponents.Attr("onerror", "this.style.visibility='hidden'")),
		html.Div(
			html.Class("flex-grow-1"),
			html.Style("min-width:0"),
			html.Div(
				html.Class("mb-2 d-flex gap-2 align-items-center flex-wrap"),
				html.Span(
					html.Class("badge bg-primary"),
					html.I(html.Class(logger.JoinStrings("fa-solid ", k.Icon, " me-1"))),
					gomponents.Text(k.Label),
				),
				libRatingBadge(k, &e.DbID),
				libAgeBadge(k, &e.DbID),
			),
			html.H1(html.Class("h3 mb-1"), gomponents.Text(e.Title)),
			gomponents.If(
				e.Tagline != "",
				html.Div(html.Class("share-tagline"), gomponents.Text(e.Tagline)),
			),
			gomponents.If(shareFacts(e) != "",
				html.Div(html.Class("text-muted small mb-2"), gomponents.Text(shareFacts(e)))),
			shareGenres(e.Genre),
			html.P(
				html.Class("mb-0"),
				html.Style("white-space:pre-line"),
				gomponents.Text(overview),
			),
			gomponents.Group(body),
		),
	)
}

// shareAvailable is the line with the files, their size and the expiry.
func shareAvailable(s *database.ShareLink, label string, count int, total int64) gomponents.Node {
	parts := make([]string, 0, 4)
	if label != "" {
		parts = append(parts, label)
	}

	if count > 0 {
		parts = append(
			parts,
			map[bool]string{true: t("1 file"), false: tf("%d files", count)}[count == 1],
		)
	}

	if total > 0 {
		parts = append(parts, formatFileSize(total))
	}

	parts = append(parts, tf("Available until %s", s.Expires().Local().Format("2006-01-02 15:04")))

	return html.Div(
		html.Class("text-muted small mt-2"),
		gomponents.Text(logger.JoinStringsSep(parts, " · ")),
	)
}

// shareEpisode is the episode of a file of a series.
type shareEpisode struct {
	FileID   uint   `db:"file_id"`
	DbID     uint   `db:"db_id"`
	Ident    string `db:"identifier"`
	Title    string `db:"title"`
	Aired    string `db:"aired"`
	Overview string `db:"overview"`
	Runtime  int    `db:"runtime"`
}

// shareEpisodes are the episodes of the series files, by file id, with
// titles and descriptions in the visitor's language.
func shareEpisodes(c *gin.Context, entryID uint, fileID uint) map[uint]*shareEpisode {
	query := `SELECT f.id AS file_id, COALESCE(e.id, 0) AS db_id, COALESCE(e.identifier, '') AS identifier,
			COALESCE(e.title, '') AS title, COALESCE(substr(e.first_aired, 1, 10), '') AS aired,
			COALESCE(e.overview, '') AS overview, COALESCE(CAST(e.runtime AS INTEGER), 0) AS runtime
		FROM serie_episode_files f
		LEFT JOIN serie_episodes se ON se.id = f.serie_episode_id
		LEFT JOIN dbserie_episodes e ON e.id = COALESCE(NULLIF(f.dbserie_episode_id, 0), se.dbserie_episode_id)
		WHERE f.serie_id = ?`
	args := []any{&entryID}

	if fileID != 0 {
		query = logger.JoinStrings(query, " AND f.id = ?")

		args = append(args, &fileID)
	}

	eps := database.StructscanT[shareEpisode](false, 16, query, args...)

	ids := make([]uint, 0, len(eps))
	for epIndex := range eps {
		ids = append(ids, eps[epIndex].DbID)
	}

	trs := database.TranslationsIn("dbserie_episode", requestLanguage(c), ids)

	out := make(map[uint]*shareEpisode, len(eps))
	for epIndex2 := range eps {
		eps[epIndex2].Title = firstText(trs[eps[epIndex2].DbID]["title"], eps[epIndex2].Title)
		eps[epIndex2].Overview = firstText(trs[eps[epIndex2].DbID]["overview"], eps[epIndex2].Overview)
		out[eps[epIndex2].FileID] = &eps[epIndex2]
	}

	return out
}

// label is "S01E02 · Title" (the file name without an episode).
func (ep *shareEpisode) label(loc string) string {
	if ep == nil || ep.Ident == "" && ep.Title == "" {
		return filepath.Base(loc)
	}

	return strings.TrimPrefix(logger.JoinStrings(ep.Ident, " · ", ep.Title), " · ")
}

// shareEpisodeBox is the shared episode: its number, title, air date,
// length and description, with the button.
func shareEpisodeBox(ep *shareEpisode, button gomponents.Node) gomponents.Node {
	if ep == nil || ep.Ident == "" && ep.Title == "" {
		return button
	}

	facts := make([]string, 0, 2)
	if ep.Aired != "" {
		facts = append(facts, tf("Aired %s", ep.Aired))
	}

	if ep.Runtime > 0 {
		facts = append(facts, tf("%d min", ep.Runtime))
	}

	return html.Div(
		html.Class("share-episode"),
		html.Div(html.Class("fw-semibold"), gomponents.Text(ep.label(""))),
		gomponents.If(len(facts) > 0,
			html.Div(html.Class("text-muted small"), gomponents.Text(logger.JoinStringsSep(facts, " · ")))),
		gomponents.If(
			ep.Overview != "",
			html.P(
				html.Class("small mb-2 mt-2"),
				html.Style("white-space:pre-line"),
				gomponents.Text(ep.Overview),
			),
		),
		html.Div(html.Class("mt-2"), button),
	)
}

// shareListedFile is a file the page lists: its label, size and the click
// or address it opens.
type shareListedFile struct {
	id    uint
	label string
	name  string
	size  int64
	click string // play (player links)
	href  string // download (download links)
}

// shareFileList lists files to play or download.
func shareFileList(files []shareListedFile) gomponents.Node {
	if len(files) == 0 {
		return nil
	}

	rows := make([]gomponents.Node, 0, len(files)+1)

	rows = append(rows, html.Class("list-group mt-3"))

	for fileIndex := range files {
		f := files[fileIndex]
		icon := "fa-play"
		attrs := []gomponents.Node{gomponents.Attr("onclick", f.click), html.Type("button")}

		if f.href != "" {
			icon = "fa-download"
			attrs = []gomponents.Node{html.Href(f.href), gomponents.Attr("download")}
		}

		inner := []gomponents.Node{
			html.Class("list-group-item list-group-item-action d-flex align-items-center gap-2"),
			gomponents.Group(attrs),
			html.I(
				html.Class(logger.JoinStrings("fa-solid ", icon, " text-primary")),
				gomponents.Attr("aria-hidden", "true"),
			),
			html.Span(
				html.Class("flex-grow-1 text-break"),
				gomponents.Text(f.label),
				gomponents.If(
					f.label != f.name,
					html.Span(
						html.Class("d-block small text-muted text-break"),
						gomponents.Text(f.name),
					),
				),
			),
			html.Span(
				html.Class("small text-muted text-nowrap"),
				gomponents.Text(formatFileSize(f.size)),
			),
		}

		if f.href != "" {
			rows = append(rows, html.A(inner...))
		} else {
			rows = append(rows, html.Button(inner...))
		}
	}

	return html.Div(rows...)
}

// shareListFiles are the files of an entry that are still there, labeled
// (episodes by number and title).
func shareListFiles(
	c *gin.Context,
	k *libKind,
	entryID uint,
	files []shareFile,
) ([]shareListedFile, int64) {
	var eps map[uint]*shareEpisode

	if k.Type == "series" {
		eps = shareEpisodes(c, entryID, 0)
	}

	out := make([]shareListedFile, 0, len(files))

	var total int64

	for fileIndex := range files {
		f := files[fileIndex]
		st, err := os.Stat(f.Location)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}

		name := filepath.Base(f.Location)

		out = append(
			out,
			shareListedFile{id: f.ID, label: eps[f.ID].label(name), name: name, size: st.Size()},
		)

		total += st.Size()
	}

	return out, total
}

// shareCollectionPage shows the movies of a collection link as covers;
// each opens its details with its files to play or download.
func shareCollectionPage(
	c *gin.Context,
	s *database.ShareLink,
	k *libKind,
	sel mediaShareSelection,
) {
	base := logger.JoinStrings("/share/", s.Token)
	player := sel.Mode == sharePlayerMode

	type item struct {
		Kind  string `json:"kind"`
		ID    string `json:"id"`
		Label string `json:"label"`
	}

	playlist := make([]item, 0)
	cards := make([]gomponents.Node, 0, len(sel.Entries)+1)

	cards = append(cards, html.Class("share-grid mt-3"))

	overlays := make([]gomponents.Node, 0, len(sel.Entries))

	var (
		count int
		total int64
	)

	for _, id := range sel.Entries {
		e := loadShareEntry(c, k, id)
		if e == nil {
			continue
		}

		files, size := shareListFiles(c, k, id, shareFiles(k, &id))
		if len(files) == 0 {
			continue
		}

		count += len(files)
		total += size

		for fileIndex := range files {
			if player {
				idx := strconv.Itoa(len(playlist))

				playlist = append(
					playlist,
					item{
						libPlayKinds[k.Type],
						strconv.FormatUint(uint64(files[fileIndex].id), 10),
						e.Title,
					},
				)
				files[fileIndex].click = logger.JoinStrings("shareClose();lpPlayList(lpShareItems,", idx, ",", jsString(
					e.Title,
				), ",", jsString(
					shareCoverURL(s, id),
				), ")")
			} else {
				files[fileIndex].href = logger.JoinStrings(base, "/file/", strconv.FormatUint(uint64(files[fileIndex].id), 10))
			}
		}

		overlayID := logger.JoinStrings("shareEntry", strconv.FormatUint(uint64(id), 10))
		sub := strconv.Itoa(e.Year)

		if e.Year == 0 {
			sub = ""
		}

		cards = append(cards, html.Button(
			html.Type("button"),
			html.Class("share-card"),
			html.Title(e.Title),
			gomponents.Attr("onclick", logger.JoinStrings("shareOpen(", jsString(overlayID), ")")),
			html.Div(
				html.Class("share-card-cover"),
				html.Img(
					html.Src(shareCoverURL(s, id)),
					html.Alt(""),
					gomponents.Attr("loading", "lazy"),
				),
				html.Div(html.Class("share-card-badge"), libRatingBadge(k, &e.DbID)),
				html.Div(
					html.Class("share-card-meta"),
					html.Div(html.Class("share-card-title"), gomponents.Text(e.Title)),
					gomponents.If(
						sub != "",
						html.Div(html.Class("share-card-sub"), gomponents.Text(sub)),
					),
				),
			),
		))

		var first gomponents.Node

		if player {
			first = html.Button(html.Type("button"), html.Class("btn btn-primary mt-2"),
				gomponents.Attr("onclick", files[0].click),
				html.I(html.Class("fa-solid fa-play me-2")), gomponents.Text(t("Play")))
		}

		overlays = append(overlays, html.Div(
			html.ID(overlayID),
			html.Class("share-overlay d-none"),
			html.Role("dialog"),
			gomponents.Attr("aria-modal", "true"),
			gomponents.Attr("aria-label", e.Title),
			gomponents.Attr("onclick", "if(event.target===this){shareClose()}"),
			html.Div(html.Class("share-overlay-box card shadow"),
				html.Button(html.Type("button"), html.Class("btn-close share-overlay-close"),
					html.Title(t("Close")), gomponents.Attr("aria-label", t("Close")),
					gomponents.Attr("onclick", "shareClose()")),
				html.Div(html.Class("card-body p-4"),
					shareHero(s, k, e, first, shareFileList(files)),
				),
			),
		))
	}

	c.Header("Cache-Control", "private, no-store")

	if count == 0 {
		sharePage(
			c,
			http.StatusNotFound,
			s.Title,
			html.P(gomponents.Text(t("The files are no longer there."))),
		)

		return
	}

	var dock gomponents.Node

	if player {
		dock = gomponents.Group([]gomponents.Node{
			pageScripts(),
			sharedPlayerDock(base, logger.JoinStrings("window.lpShareFileRoot=", jsString(logger.JoinStrings(base, "/play/")), ";\n"+"window.lpShareItems=", string(jsonValue(playlist)), ";\n")),
		})
	}

	sharePageWide(c, http.StatusOK, s.Title, "72rem", gomponents.Group([]gomponents.Node{
		html.H1(html.Class("h3 mb-1"), gomponents.Text(s.Title)),
		shareAvailable(s, logger.JoinStrings(t("Collection"), " · ", tf("%d movies", len(cards)-1)), count, total),
		gomponents.If(!player && count > 1, html.A(
			html.Class("btn btn-primary mt-3"),
			html.Href(logger.JoinStrings(base, "/zip")),
			gomponents.Attr("download"),
			html.I(html.Class("fa-solid fa-file-zipper me-2")),
			gomponents.Text(t("Download all as ZIP")),
		)),
		html.Div(cards...),
		gomponents.Group(overlays),
		dock,
	}), shareHead())
}

// shareDownloadPage is a download link of one entry: its details with its
// files and a ZIP of all.
func shareDownloadPage(c *gin.Context, s *database.ShareLink, k *libKind, sel mediaShareSelection) {
	base := logger.JoinStrings("/share/", s.Token)
	files, total := shareListFiles(c, k, s.EntryID, selectedShareFiles(k, s, sel))

	if len(files) == 0 {
		sharePage(
			c,
			http.StatusOK,
			s.Title,
			html.P(gomponents.Text(t("The files are no longer there."))),
		)

		return
	}

	for fileIndex := range files {
		files[fileIndex].href = logger.JoinStrings(base, "/file/", strconv.FormatUint(uint64(files[fileIndex].id), 10))
	}

	var episode gomponents.Node

	if k.Type == "series" && sel.FileID != 0 {
		episode = shareEpisodeBox(shareEpisodes(c, s.EntryID, sel.FileID)[sel.FileID], nil)
	}

	sharePageWide(
		c,
		http.StatusOK,
		s.Title,
		"60rem",
		shareEntryBody(c, s, k, gomponents.Group([]gomponents.Node{
			shareAvailable(s, "", len(files), total),
			episode,
			gomponents.If(len(files) > 1, html.A(
				html.Class("btn btn-primary mt-3"),
				html.Href(logger.JoinStrings(base, "/zip")),
				gomponents.Attr("download"),
				html.I(html.Class("fa-solid fa-file-zipper me-2")),
				gomponents.Text(t("Download all as ZIP")),
			)),
			shareFileList(files),
		})),
		shareHead(),
	)
}

// shareEntryBody is the link's entry with body in its details; the title
// alone when the entry is gone.
func shareEntryBody(
	c *gin.Context,
	s *database.ShareLink,
	k *libKind,
	body gomponents.Node,
) gomponents.Node {
	e := loadShareEntry(c, k, s.EntryID)
	if e == nil {
		return gomponents.Group(
			[]gomponents.Node{html.H1(html.Class("h4"), gomponents.Text(s.Title)), body},
		)
	}

	return shareHero(s, k, e, body)
}
