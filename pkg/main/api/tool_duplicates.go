package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The duplicate finder (/admin/duplicates): files of movies, series, music
// and photos that are the same title, recording or shot, or the same bytes,
// in sets with the best one marked; deleting goes through the Library's
// and Photos' own deletion.

// dupFile is a file of a duplicate set.
type dupFile struct {
	ID       uint   `db:"id"`
	Entry    uint   `db:"entry"` // the list entry (movies, series, albums) for the group's switches
	Key      string `db:"k"`
	Title    string `db:"title"`
	Location string `db:"location"`
	Listname string `db:"listname"`
	Size     int64  `db:"size"`
	Seconds  int64  `db:"seconds"`
	Width    int    `db:"width"`
	Height   int    `db:"height"`
	Bitrate  int64  `db:"bitrate"`
	Codec    string `db:"codec"`
	Extra    string `db:"extra"`
	Rank     int64  `db:"rank"` // more is better beyond size and bitrate (bit depth, sample rate)
	CoverID  uint   `db:"cover_id"`
	Mtime    int64  `db:"mtime"` // photos: the file's change time (thumbnail, hash cache)
	Best     bool   `db:"-"`
}

// dupKind is a media type of the finder with its ways to match.
type dupKind struct {
	Type   string // movie, series, album, photo
	Label  string
	Modes  []dupMode
	Lib    *libKind // nil for photos
	Select string   // the columns of dupFile, without k
	From   string
	Group  string // the condition of a media group, one ? with its lists or name
}

type dupMode struct {
	Name, Label string
	Key         string // the expression rows match on ("" for none)
	Content     bool   // equal sizes on disk, then the bytes
	Similar     bool   // photos: pictures that look alike (dupPrecisions)
}

const dupSizeKey = "CAST(f.file_size AS TEXT)"

var dupKinds = []dupKind{
	{
		Type:  "movie",
		Label: t("Movies"),
		Modes: []dupMode{
			{"title", t("Same movie"), "CAST(f.dbmovie_id AS TEXT)", false, false},
			{"content", t("Identical content"), dupSizeKey, true, false},
		},
		Select: `f.id, f.movie_id AS entry, d.title || CASE WHEN COALESCE(d.year, 0) > 0 THEN ' (' || d.year || ')' ELSE '' END AS title,
			f.location, e.listname, COALESCE(f.file_size, 0) AS size, CAST(COALESCE(f.runtime_seconds, 0) AS INTEGER) AS seconds,
			COALESCE(f.width, 0) AS width, COALESCE(f.height, 0) AS height, COALESCE(f.bitrate, 0) AS bitrate,
			COALESCE(qc.name, '') AS codec, COALESCE(qr.name, '') AS extra, 0 AS rank, d.id AS cover_id, 0 AS mtime`,
		From: `movie_files f INNER JOIN movies e ON e.id = f.movie_id INNER JOIN dbmovies d ON d.id = f.dbmovie_id
			LEFT JOIN qualities qc ON qc.id = f.codec_id LEFT JOIN qualities qr ON qr.id = f.resolution_id`,
		Group: "e.listname IN (SELECT value FROM json_each(?))",
	},
	{
		Type:  "series",
		Label: t("Series"),
		Modes: []dupMode{
			{"title", t("Same episode"), "CAST(f.dbserie_episode_id AS TEXT)", false, false},
			{"content", t("Identical content"), dupSizeKey, true, false},
		},
		Select: `f.id, f.serie_id AS entry, ds.seriename || ' ' || COALESCE(de.identifier, '') ||
			CASE WHEN COALESCE(de.title, '') <> '' THEN ' - ' || de.title ELSE '' END AS title,
			f.location, e.listname, COALESCE(f.file_size, 0) AS size, CAST(COALESCE(f.runtime_seconds, 0) AS INTEGER) AS seconds,
			COALESCE(f.width, 0) AS width, COALESCE(f.height, 0) AS height, COALESCE(f.bitrate, 0) AS bitrate,
			COALESCE(qc.name, '') AS codec, COALESCE(qr.name, '') AS extra, 0 AS rank, f.id AS cover_id, 0 AS mtime`,
		From: `serie_episode_files f INNER JOIN series e ON e.id = f.serie_id
			INNER JOIN dbserie_episodes de ON de.id = f.dbserie_episode_id INNER JOIN dbseries ds ON ds.id = de.dbserie_id
			LEFT JOIN qualities qc ON qc.id = f.codec_id LEFT JOIN qualities qr ON qr.id = f.resolution_id`,
		Group: "e.listname IN (SELECT value FROM json_each(?))",
	},
	{
		Type:  "album",
		Label: t("Music"),
		Modes: []dupMode{
			{
				"title",
				t("Same track"),
				"CASE WHEN f.dbtrack_id > 0 THEN CAST(f.dbtrack_id AS TEXT) END",
				false,
				false,
			},
			{
				"recording",
				t("Same recording (MusicBrainz, AcoustID)"),
				"COALESCE(NULLIF(t.musicbrainz_recording_id, ''), NULLIF(f.acoustid, ''), NULLIF(t.acoustid, ''))",
				false,
				false,
			},
			{"content", t("Identical content"), dupSizeKey, true, false},
		},
		Select: `f.id, f.album_id AS entry, COALESCE(NULLIF(t.title, ''), f.filename) || ' (' || COALESCE(da.title, '') || ')' AS title,
			f.location, e.listname, COALESCE(f.file_size, 0) AS size, COALESCE(f.runtime_ms, 0) / 1000 AS seconds,
			0 AS width, 0 AS height, COALESCE(f.bitrate, 0) AS bitrate,
			upper(COALESCE(NULLIF(f.format, ''), f.extension, '')) AS codec,
			CASE WHEN COALESCE(f.sample_rate, 0) > 0 THEN printf('%.1f kHz', f.sample_rate / 1000.0) ELSE '' END ||
			CASE WHEN COALESCE(f.bit_depth, 0) > 0 THEN ' / ' || f.bit_depth || ' bit' ELSE '' END AS extra,
			COALESCE(f.bit_depth, 0) * 1000000 + COALESCE(f.sample_rate, 0) AS rank, COALESCE(f.dbalbum_id, 0) AS cover_id, 0 AS mtime`,
		From: `album_files f INNER JOIN albums e ON e.id = f.album_id LEFT JOIN dbtracks t ON t.id = f.dbtrack_id
			LEFT JOIN dbalbums da ON da.id = f.dbalbum_id`,
		Group: "e.listname IN (SELECT value FROM json_each(?))",
	},
	{
		Type:  "photo",
		Label: t("Photos"),
		Modes: []dupMode{
			{"content", t("Identical content"), dupSizeKey, true, false},
			{
				"shot",
				t("Same shot (time, camera, size)"),
				"CASE WHEN f.taken_at IS NOT NULL AND f.taken_at <> '' AND f.taken_source = 'exif' " +
					"THEN f.taken_at || '|' || COALESCE(f.camera, '') || '|' || MAX(f.width, f.height) || 'x' || MIN(f.width, f.height) END",
				false,
				false,
			},
			{
				Name:    "similar",
				Label:   t("Similar pictures (resized or re-saved copies)"),
				Similar: true,
			},
		},
		Select: `f.id, 0 AS entry, f.folder AS title, f.location, f.media_group AS listname, COALESCE(f.file_size, 0) AS size,
			0 AS seconds, COALESCE(f.width, 0) AS width, COALESCE(f.height, 0) AS height, 0 AS bitrate,
			COALESCE(f.camera, '') AS codec, COALESCE(f.taken_at, '') AS extra, 0 AS rank, f.id AS cover_id,
			COALESCE(f.file_mtime, 0) AS mtime`,
		From:  "pictures f",
		Group: "f.media_group = ?",
	},
}

func init() {
	for dupKindIndex := range dupKinds {
		if dupKinds[dupKindIndex].Type != "photo" {
			dupKinds[dupKindIndex].Lib = libKindByType(dupKinds[dupKindIndex].Type)
		}
	}
}

func dupKindOf(name string) *dupKind {
	for dupKindIndex := range dupKinds {
		if dupKinds[dupKindIndex].Type == name {
			return &dupKinds[dupKindIndex]
		}
	}

	return &dupKinds[0]
}

func (k *dupKind) mode(name string) dupMode {
	items := k.Modes
	for itemIndex := range items {
		m := items[itemIndex]
		if m.Name == name {
			return m
		}
	}

	return k.Modes[0]
}

// groups are the media groups of the kind: name and the value of Group.
func (k *dupKind) groups() [][2]string {
	var out [][2]string

	if k.Lib == nil {
		items := config.GetSettingsPictureAll()
		for itemIndex := range items {
			g := items[itemIndex]
			if g.Name != "" {
				out = append(out, [2]string{g.Name, g.Name})
			}
		}

		return out
	}

	values := libraryGroups()
	for valueIndex := range values {
		g := values[valueIndex]
		if g.Kind == k.Lib {
			lists, _ := json.Marshal(g.Lists)

			out = append(out, [2]string{g.Name, string(lists)})
		}
	}

	return out
}

// dupProgress counts the files a search has checked, for the page.
type dupProgress struct {
	done, total atomic.Int64
}

// dupSets finds the sets of the kind's mode, in the group (its Group
// value; "" all), largest files first. Content sets are files of the same
// size on disk with the same bytes (photos and smaller files whole, larger
// ones at their start, middle and end); similar sets are pictures within
// the precision's distance (dupPrecisions).
func dupSets(
	ctx context.Context,
	k *dupKind,
	m dupMode,
	group string,
	precision int,
	pr *dupProgress,
) [][]dupFile {
	if pr == nil {
		pr = &dupProgress{}
	}

	where, args := "", make([]any, 0)
	if group != "" {
		where, args = logger.JoinStrings(" WHERE ", k.Group), append(args, group)
	}

	if m.Similar {
		return similarSets(ctx, oneRowPerFile(dupFiles(ctx, k, where, args)), precision, pr)
	}

	if m.Content {
		return contentSets(ctx, oneRowPerFile(dupFiles(ctx, k, where, args)), pr)
	}

	// Sets stay together: ordered by their largest file, then the key.
	q := logger.JoinStrings(
		"SELECT * FROM (SELECT *, count() OVER (PARTITION BY k) AS n, max(size) OVER (PARTITION BY k) AS setsize FROM (SELECT ",
		k.Select,
		", ",
		m.Key,
		" AS k FROM ",
		k.From,
		where,
		") WHERE k IS NOT NULL AND k <> '' AND k <> '0') WHERE n > 1 ORDER BY setsize DESC, k, id",
	)

	var rows []struct {
		dupFile
		N       int   `db:"n"`
		SetSize int64 `db:"setsize"`
	}

	if err := database.Getdb(false).SelectContext(ctx, &rows, q, args...); err != nil {
		logger.Logtype("error", 0).Err(err).Str("type", k.Type).Msg("Duplicates: query")

		return nil
	}

	pr.total.Store(int64(len(rows)))
	pr.done.Store(int64(len(rows)))

	var sets [][]dupFile

	for rowIndex := 0; rowIndex < len(rows); {
		j := rowIndex
		set := make([]dupFile, 0)

		for ; j < len(rows) && rows[j].Key == rows[rowIndex].Key; j++ {
			set = append(set, rows[j].dupFile)
		}

		rowIndex = j

		if set = oneRowPerFile(set); len(set) > 1 {
			sets = append(sets, markBest(set))
		}
	}

	return sets
}

// dupFiles are all files of the kind in the group (where, args).
func dupFiles(ctx context.Context, k *dupKind, where string, args []any) []dupFile {
	var rows []dupFile

	if err := database.Getdb(false).SelectContext(ctx, &rows,
		logger.JoinStrings("SELECT ", k.Select, ", '' AS k FROM ", k.From, where, " ORDER BY f.id"),
		args...); err != nil {
		logger.Logtype("error", 0).Err(err).Str("type", k.Type).Msg("Duplicates: query")

		return nil
	}

	return rows
}

// oneRowPerFile keeps the first row of each path: two rows of the same
// file are no copy, and deleting one would delete the other's file.
func oneRowPerFile(files []dupFile) []dupFile {
	seen := make(map[string]struct{}, len(files))
	out := files[:0]

	for fileIndex := range files {
		f := files[fileIndex]
		p := filepath.Clean(f.Location)

		if _, ok := seen[p]; ok {
			continue
		}

		seen[p] = struct{}{}

		out = append(out, f)
	}

	return out
}

// contentSets groups files by their size on disk (the stored size can be
// outdated or missing), then splits each size by the bytes, largest first.
// Files that can't be read drop out.
func contentSets(ctx context.Context, files []dupFile, pr *dupProgress) [][]dupFile {
	pr.total.Store(int64(len(files)))

	bySize := make(map[int64][]dupFile)
	stats := make(map[int64][]os.FileInfo)

	for fileIndex := range files {
		f := files[fileIndex]

		if ctx.Err() != nil {
			return nil
		}

		pr.done.Add(1)

		st, err := os.Stat(f.Location)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			continue
		}

		// Hard or symbolic links to one file free nothing when deleted.
		if slices.ContainsFunc(
			stats[st.Size()],
			func(o os.FileInfo) bool { return os.SameFile(o, st) },
		) {
			continue
		}

		f.Size = st.Size()
		bySize[f.Size] = append(bySize[f.Size], f)
		stats[f.Size] = append(stats[f.Size], st)
	}

	sizes := make([]int64, 0, len(bySize))
	for size, set := range bySize {
		if len(set) > 1 {
			sizes = append(sizes, size)
		}
	}

	slices.SortFunc(sizes, func(a, b int64) int { return cmp.Compare(b, a) })

	var sets [][]dupFile

	for sizeIndex := range sizes {
		sList := splitByContent(ctx, bySize[sizes[sizeIndex]])
		for sIndex := range sList {
			sets = append(sets, markBest(sList[sIndex]))
		}
	}

	return sets
}

// splitByContent splits files of equal size into the ones with the same
// bytes; files that can't be read drop out.
func splitByContent(ctx context.Context, set []dupFile) [][]dupFile {
	by := make(map[string][]dupFile)
	order := make([]string, 0)

	for setIndex := range set {
		f := set[setIndex]

		if ctx.Err() != nil {
			return nil
		}

		sum := fileFingerprint(f.Location, f.Size)
		if sum == "" {
			continue
		}

		if _, ok := by[sum]; !ok {
			order = append(order, sum)
		}

		by[sum] = append(by[sum], f)
	}

	var out [][]dupFile

	for orderIndex := range order {
		sum := order[orderIndex]
		if len(by[sum]) > 1 {
			out = append(out, by[sum])
		}
	}

	return out
}

// dupFullHashLimit: files up to this size are hashed whole, larger ones
// at their start, middle and end (the size is equal already).
const dupFullHashLimit = 64 << 20

const dupSample = 1 << 20

// fileFingerprint is the SHA-256 of the file's bytes, or of three
// samples of a large one; "" when it can't be read or its size changed.
func fileFingerprint(path string, size int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil || st.Size() != size {
		return ""
	}

	h := sha256.New()

	if size <= dupFullHashLimit {
		if _, err := io.Copy(h, f); err != nil {
			return ""
		}

		return hex.EncodeToString(h.Sum(nil))
	}

	atList := []int64{0, size/2 - dupSample/2, size - dupSample}
	for atIndex := range atList {
		if _, err := io.Copy(h, io.NewSectionReader(f, atList[atIndex], dupSample)); err != nil {
			return ""
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

// markBest sorts a set best first and marks that one: the larger picture,
// then the higher bit depth and sample rate, the higher bitrate, the
// larger file, the older entry.
func markBest(set []dupFile) []dupFile {
	slices.SortStableFunc(set, func(a, b dupFile) int {
		return cmp.Or(
			cmp.Compare(b.Width*b.Height, a.Width*a.Height),
			cmp.Compare(b.Rank, a.Rank),
			cmp.Compare(b.Bitrate, a.Bitrate),
			cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.ID, b.ID),
		)
	})

	for setIndex := range set {
		set[setIndex].Best = setIndex == 0
	}

	return set
}

// dupDeletable reports whether the file's media group allows deleting files.
func dupDeletable(k *dupKind, f *dupFile) bool {
	if k.Lib == nil {
		return true
	}

	entry := uint64(f.Entry)

	return !groupDisables(k.Lib, &entry, groupFileDelete)
}

const dupSetsPerPage = 25

// dupSearchLimit stops a search that takes longer; its sets so far stay.
const dupSearchLimit = time.Hour

// dupResult is a finished search.
type dupResult struct {
	Sets       [][]dupFile
	Started    time.Time
	Finished   time.Time
	Incomplete bool // stopped by dupSearchLimit
}

// dupSearch is a search running in the background or finished (result
// set). Searches are kept per setting (dupQuery.key) until searched again
// or the program restarts.
type dupSearch struct {
	started time.Time
	pr      dupProgress
	result  atomic.Pointer[dupResult]
}

var dupSearches = syncops.NewSyncMap[*dupSearch](8)

// dupQuery is a setting of the finder: kind, mode, group, precision.
type dupQuery struct {
	k                *dupKind
	m                dupMode
	groupName, group string // the group's name and its Group value ("" all)
	precision        string
	distance         int
	groups           [][2]string
}

func dupQueryOf(get func(string) string) dupQuery {
	q := dupQuery{k: dupKindOf(get("type"))}

	q.m = q.k.mode(get("mode"))
	q.groups = q.k.groups()

	for _, g := range q.groups {
		if g[0] == get("group") {
			q.groupName, q.group = g[0], g[1]
		}
	}

	if q.m.Similar {
		q.precision, q.distance = dupPrecision(get("precision"))
	}

	return q
}

func (q *dupQuery) key() string {
	return logger.JoinStrings(q.k.Type, "|", q.m.Name, "|", q.groupName, "|", q.precision)
}

func (q *dupQuery) values() url.Values {
	v := url.Values{"type": {q.k.Type}, "mode": {q.m.Name}}
	if q.groupName != "" {
		v.Set("group", q.groupName)
	}

	if q.precision != "" {
		v.Set("precision", q.precision)
	}

	return v
}

// dupStart starts the search of q, unless it is running already; a
// finished one is replaced.
func dupStart(q dupQuery) {
	s := &dupSearch{started: time.Now()}

	if !dupSearches.AddIfAbsent(q.key(), s, 0) {
		cur := dupSearches.GetVal(q.key())
		if cur != nil && cur.result.Load() == nil {
			return // running
		}

		dupSearches.DeleteIfMatch(q.key(), func(v *dupSearch) bool { return v == cur })

		if !dupSearches.AddIfAbsent(q.key(), s, 0) {
			return
		}
	}

	go func(q dupQuery) {
		ctx, cancel := context.WithTimeout(context.Background(), dupSearchLimit)
		defer cancel()

		sets := dupSets(ctx, q.k, q.m, q.group, q.distance, &s.pr)
		s.result.Store(
			&dupResult{
				Sets:       sets,
				Started:    s.started,
				Finished:   time.Now(),
				Incomplete: ctx.Err() != nil,
			},
		)

		logger.Logtype("info", 0).
			Str("type", q.k.Type).
			Str("mode", q.m.Name).
			Int("sets", len(sets)).
			Dur("took", time.Since(s.started)).
			Msg("Duplicates: search finished")
	}(q)
}

// dupExisting keeps the files of the sets whose rows still exist (deleted
// elsewhere, or from another search's list) and the sets left with two.
func dupExisting(k *dupKind, sets [][]dupFile) [][]dupFile {
	table := "pictures"
	if k.Lib != nil {
		table = k.Lib.Files
	}

	var ids []any

	for setIndex3 := range sets {
		for setIndex2 := range sets[setIndex3] {
			f := sets[setIndex3][setIndex2]

			ids = append(ids, f.ID)
		}
	}

	if len(ids) == 0 {
		return sets
	}

	have := make(map[uint]bool)
	idList := database.GetrowsN[uint](
		false,
		uint(len(ids)),
		logger.JoinStrings(
			"SELECT id FROM ",
			table,
			" WHERE id IN (?",
			strings.Repeat(", ?", len(ids)-1),
			")",
		),
		ids...)

	for idIndex := range idList {
		have[idList[idIndex]] = true
	}

	out := sets[:0:0]

	for setIndex4 := range sets {
		var keep []dupFile

		for setIndex := range sets[setIndex4] {
			f := sets[setIndex4][setIndex]
			if have[f.ID] {
				keep = append(keep, f)
			}
		}

		if len(keep) > 1 {
			out = append(out, markBest(keep))
		}
	}

	return out
}

// adminPageDuplicates is the duplicate finder (/admin/duplicates):
// ?type=&mode=&group=&precision=&page=; run=1 starts the search.
func adminPageDuplicates(c *gin.Context) {
	q := dupQueryOf(c.Query)

	if c.Query("run") == "1" {
		dupStart(q)
		c.Redirect(
			http.StatusSeeOther,
			logger.JoinStrings("/admin/duplicates?", q.values().Encode()),
		)

		return
	}

	s := dupSearches.GetVal(q.key())

	var res *dupResult

	if s != nil {
		res = s.result.Load()
	}

	var body []gomponents.Node

	switch {
	case s == nil:
		body = append(body, html.Div(html.Class("alert alert-secondary my-3"),
			gomponents.Text(t("Not searched yet: choose what to compare and click Search."))))

	case res == nil:
		body = append(
			body,
			html.Div(
				html.ID("dupRunning"),
				html.Class("alert alert-info my-3 d-flex align-items-center gap-2"),
				html.Span(
					html.Class("spinner-border spinner-border-sm"),
					gomponents.Attr("aria-hidden", "true"),
				),
				html.Span(html.ID("dupProgressText"), gomponents.Text(dupProgressText(s))),
			),
		)

	default:
		body = append(body, dupResultNodes(c, q, res)...)
	}

	renderPageIn(c, t("Duplicate Files"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(`.dup-set{border-top:2px solid var(--bs-border-color)}
.dup-set td{vertical-align:middle}
.dup-thumb{width:6rem;height:4rem;object-fit:cover;border-radius:.25rem;background:var(--bs-secondary-bg)}
.dup-best{background:rgba(25,135,84,.08)}
.dup-path{word-break:break-all}
body:not(.dup-deleting) .dup-del{display:none}`)),
		renderEnhancedPageHeader(
			"fa-solid fa-clone",
			t("Duplicate Files"),
			t(
				"Files of movies, series, music and photos that are the same title, recording or shot, the same bytes, or pictures that look alike. The best file of each set is marked; the others can be deleted with their entry rows, like in the Library.",
			),
		),
		dupForm(q, s != nil),
		gomponents.Group(body),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings(
					"var dupType = ",
					jsString(q.k.Type),
					", dupCsrf = ",
					jsString(getCSRFToken(c)),
					", dupStatus = ",
					jsString(logger.JoinStrings("/admin/duplicates/status?", q.values().Encode())),
					", dupSearching = ",
					strconv.FormatBool(s != nil && res == nil),
					";\n"+dupJS,
				),
			),
		),
	))
}

func dupProgressText(s *dupSearch) string {
	done, total := s.pr.done.Load(), s.pr.total.Load()
	if total == 0 {
		return tf("Searching… (%s)", time.Since(s.started).Round(time.Second).String())
	}

	return tf(
		"Searching… %d of %d files checked (%s)",
		done,
		total,
		time.Since(s.started).Round(time.Second).String(),
	)
}

// HandleDuplicatesStatus answers the running state of a search (the page
// polls it): running, the progress text.
func HandleDuplicatesStatus(c *gin.Context) {
	q := dupQueryOf(c.Query)

	s := dupSearches.GetVal(q.key())
	if s == nil {
		c.JSON(http.StatusOK, gin.H{"running": false})

		return
	}

	c.JSON(http.StatusOK, gin.H{"running": s.result.Load() == nil, "text": dupProgressText(s)})
}

func dupResultNodes(c *gin.Context, q dupQuery, res *dupResult) []gomponents.Node {
	sets := res.Sets

	page, _ := strconv.Atoi(c.Query("page"))
	pages := max(1, (len(sets)+dupSetsPerPage-1)/dupSetsPerPage)

	page = min(max(page, 1), pages)

	shown := dupExisting(
		q.k,
		sets[min((page-1)*dupSetsPerPage, len(sets)):min(page*dupSetsPerPage, len(sets))],
	)

	files := 0
	for sIndex := range sets {
		files += len(sets[sIndex]) - 1
	}

	query := func(p int) []gomponents.Node {
		v := q.values()
		v.Set("page", strconv.Itoa(p))

		return []gomponents.Node{
			html.Class("page-link"),
			html.Href(logger.JoinStrings("/admin/duplicates?", v.Encode())),
		}
	}

	return []gomponents.Node{
		html.Div(
			html.Class("d-flex flex-wrap align-items-center gap-3 my-3"),
			html.Div(
				gomponents.Text(
					tf(
						"%d sets of duplicates found (%d files beyond the best of each set).",
						len(sets),
						files,
					),
				),
				html.Span(
					html.Class("small text-muted ms-2"),
					gomponents.Text(
						tf(
							"Searched %s ago, took %s.",
							time.Since(res.Finished).Round(time.Minute).String(),
							res.Finished.Sub(res.Started).Round(time.Second).String(),
						),
					),
				),
				gomponents.If(res.Incomplete, html.Div(
					html.Class("text-warning small"),
					gomponents.Text(
						t("The search took too long and stopped; the list is incomplete."),
					),
				)),
			),
			gomponents.If(len(sets) > 0, html.Div(
				html.Class("d-flex flex-wrap gap-2 ms-auto"),
				html.Input(
					html.Type("text"),
					html.Class("form-control form-control-sm"),
					html.ID("dupPrefer"),
					html.Style("width:16rem"),
					html.Placeholder(t("Preferred folders, comma-separated")),
					html.Title(
						t(
							"Select all but the best keeps the file in the first of these folders that a set has a file in, the best one there; a set with no file in them keeps its best. A name is a folder of the path (Movies) or a part of it (data2/Movies).",
						),
					),
					gomponents.Attr("onchange", "localStorage.setItem('dupPrefer', this.value)"),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary"),
					gomponents.Attr("onclick", "dupSelectAllButBest()"),
					gomponents.Text(t("Select all but the best")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary"),
					gomponents.Attr("onclick", "dupSelectNone()"),
					gomponents.Text(t("Select none")),
				),
				html.Div(
					html.Class("form-check form-switch m-0 align-self-center"),
					html.Input(
						html.Type("checkbox"),
						html.Class("form-check-input"),
						html.ID("dupDeleting"),
						gomponents.Attr(
							"onchange",
							"document.body.classList.toggle('dup-deleting', this.checked)",
						),
					),
					html.Label(
						html.Class("form-check-label"),
						html.For("dupDeleting"),
						gomponents.Text(t("Allow deleting")),
					),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-danger dup-del"),
					gomponents.Attr("onclick", "dupDeleteSelected()"),
					html.I(
						html.Class("fa-solid fa-trash me-1"),
					),
					gomponents.Text(t("Delete selected")),
					html.Span(html.ID("dupFree"), html.Class("ms-1")),
				),
			)),
		),
		pagerNav(page, pages, true, query),
		gomponents.If(len(shown) > 0, dupTable(q.k, shown)),
		pagerNav(page, pages, false, query),
	}
}

func dupForm(q dupQuery, searched bool) gomponents.Node {
	opt := func(value, label string, on bool) gomponents.Node {
		return html.Option(
			html.Value(value),
			gomponents.If(on, html.Selected()),
			gomponents.Text(label),
		)
	}

	kinds := make([]gomponents.Node, 0, len(dupKinds))
	dks := dupKinds

	for dkIndex := range dks {
		dk := dks[dkIndex]

		kinds = append(kinds, opt(dk.Type, dk.Label, dk.Type == q.k.Type))
	}

	modes := make([]gomponents.Node, 0, len(q.k.Modes))
	dms := q.k.Modes

	for dmIndex := range dms {
		dm := dms[dmIndex]

		modes = append(modes, opt(dm.Name, dm.Label, dm.Name == q.m.Name))
	}

	groupOpts := make([]gomponents.Node, 0, 1+len(q.groups))

	groupOpts = append(groupOpts, opt("", t("All groups"), q.groupName == ""))

	for gIndex := range q.groups {
		g := &q.groups[gIndex]

		groupOpts = append(groupOpts, opt(g[0], g[0], g[0] == q.groupName))
	}

	precisions := make([]gomponents.Node, 0, len(dupPrecisions))
	current, _ := dupPrecision(q.precision)

	items := dupPrecisions
	for itemIndex := range items {
		p := items[itemIndex]

		precisions = append(precisions, opt(p.Name, p.Label, p.Name == current))
	}

	field := func(id, label string, sel gomponents.Node, extra ...gomponents.Node) gomponents.Node {
		return html.Div(
			html.Class("col-auto"),
			gomponents.Group(extra),
			html.Label(
				html.Class("form-label small mb-1"),
				html.For(id),
				gomponents.Text(label),
			),
			sel,
		)
	}

	label := t("Search")
	if searched {
		label = t("Search again")
	}

	// Another type has other modes and groups, another mode maybe the
	// precision: changing them reloads with the new choice (its last result).
	return html.Form(
		html.Class("row g-3 align-items-end"),
		html.Method("get"),
		html.Action("/admin/duplicates"),
		html.Input(html.Type("hidden"), html.Name("run"), html.Value("1")),
		field(
			"dupType",
			t("Media"),
			html.Select(
				html.ID("dupType"),
				html.Name("type"),
				html.Class("form-select form-select-sm"),
				gomponents.Attr(
					"onchange",
					"location.href='/admin/duplicates?type='+this.value",
				),
				gomponents.Group(kinds),
			),
		),
		field(
			"dupGroup",
			t("Media group"),
			html.Select(
				html.ID("dupGroup"),
				html.Name("group"),
				html.Class("form-select form-select-sm"),
				gomponents.Attr("onchange", "dupReload(this.form)"),
				gomponents.Group(groupOpts),
			),
		),
		field(
			"dupMode",
			t("Match"),
			html.Select(
				html.ID("dupMode"),
				html.Name("mode"),
				html.Class("form-select form-select-sm"),
				gomponents.Attr("onchange", "dupReload(this.form)"),
				gomponents.Group(modes),
			),
		),
		gomponents.If(
			q.m.Similar,
			field("dupPrecision", t("Precision"), html.Select(
				html.ID("dupPrecision"),
				html.Name("precision"),
				html.Class(
					"form-select form-select-sm",
				),
				gomponents.Attr("onchange", "dupReload(this.form)"),
				gomponents.Group(precisions),
			)),
		),
		html.Div(
			html.Class("col-auto"),
			html.Button(html.Type("submit"), html.Class("btn btn-sm btn-primary"),
				html.I(html.Class("fa-solid fa-magnifying-glass me-1")), gomponents.Text(label)),
		),
		html.Div(html.Class("col-12 small text-muted"), gomponents.Text(
			t(
				"Searches run in the background and their result is kept until you search again. Identical content compares files of the same size on disk: photos and smaller files whole, larger ones at their start, middle and end. Similar pictures compares small versions of the photos; Exact finds only copies that look the same, Low also quite different ones. Both read the files and can take a while.",
			),
		)),
	)
}

func dupTable(k *dupKind, sets [][]dupFile) gomponents.Node {
	video := k.Type == "movie" || k.Type == "series"

	head := []string{"", "", t("Details"), t("Size")}
	switch {
	case video:
		head = append(head, t("Duration"), t("Resolution"), t("Bit Rate"), t("Video Codec"))
	case k.Type == "album":
		head = append(head, t("Duration"), t("Format"), t("Quality"), t("Bit Rate"))
	default:
		head = append(head, t("Dimensions"), t("Camera"), t("Taken"))
	}

	head = append(head, "")

	ths := make([]gomponents.Node, 0, len(head))
	for headIndex := range head {
		h := head[headIndex]

		ths = append(ths, html.Th(html.Class("text-nowrap"), gomponents.Text(h)))
	}

	bodies := make([]gomponents.Node, 0, len(sets))

	for setIndex2 := range sets {
		rows := make([]gomponents.Node, 0, len(sets[setIndex2]))

		for setIndex := range sets[setIndex2] {
			f := &sets[setIndex2][setIndex]
			id := strconv.FormatUint(uint64(f.ID), 10)
			deletable := dupDeletable(k, f)

			cells := []gomponents.Node{
				html.Td(
					html.Input(
						html.Type("checkbox"),
						html.Class("form-check-input dup-check"),
						html.Value(id),
						gomponents.Attr(
							"aria-label",
							t("Select"),
						),
						gomponents.If(f.Best, html.Data("best", "1")),
						gomponents.If(!deletable, html.Disabled()),
					),
				),
				html.Td(
					html.Img(
						html.Class("dup-thumb"),
						html.Src(dupThumb(k, f)),
						html.Alt(""),
						gomponents.Attr("loading", "lazy"),
					),
				),
				html.Td(
					html.Div(
						html.Class("fw-semibold"),
						gomponents.Text(f.Title),
						gomponents.If(
							f.Best,
							html.Span(
								html.Class("badge bg-success ms-2"),
								gomponents.Text(t("Best")),
							),
						),
					),
					html.Div(html.Class("small dup-path"), gomponents.Text(f.Location)),
					html.Div(html.Class("small text-muted"), gomponents.Text(f.Listname)),
				),
				html.Td(html.Class("text-nowrap"), gomponents.Text(formatFileSize(f.Size))),
			}

			switch {
			case video:
				cells = append(
					cells,
					dupCell(dupDuration(f.Seconds)),
					dupCell(dupDims(f)),
					dupCell(dupRate(f.Bitrate)),
					dupCell(f.Codec),
				)

			case k.Type == "album":
				cells = append(
					cells,
					dupCell(dupDuration(f.Seconds)),
					dupCell(f.Codec),
					dupCell(f.Extra),
					dupCell(dupRate(f.Bitrate)),
				)

			default:
				cells = append(cells, dupCell(dupDims(f)), dupCell(f.Codec), dupCell(f.Extra))
			}

			cells = append(cells, html.Td(
				html.Class("text-end"),
				gomponents.If(
					deletable,
					html.Button(
						html.Type("button"),
						html.Class("btn btn-sm btn-danger dup-del"),
						gomponents.Attr(
							"onclick",
							logger.JoinStrings("dupDelete([", id, "])"),
						),
						gomponents.Text(t("Delete")),
					),
				),
				gomponents.If(
					!deletable,
					html.Span(
						html.Class("small text-muted"),
						html.Title(t("Deleting files is switched off for this media group.")),
						html.I(html.Class("fa-solid fa-lock")),
					),
				),
			))

			rows = append(
				rows,
				html.Tr(
					html.Class(map[bool]string{true: "dup-best", false: ""}[f.Best]),
					html.Data("id", id),
					html.Data("path", f.Location),
					html.Data("size", strconv.FormatInt(f.Size, 10)),
					gomponents.Group(cells),
				),
			)
		}

		bodies = append(bodies, html.TBody(html.Class("dup-set"), gomponents.Group(rows)))
	}

	return html.Div(html.Class("table-responsive"), html.Table(html.Class("table table-sm"),
		html.THead(html.Tr(gomponents.Group(ths))), gomponents.Group(bodies)))
}

func dupCell(s string) gomponents.Node {
	return html.Td(html.Class("text-nowrap"), gomponents.Text(s))
}

func dupThumb(k *dupKind, f *dupFile) string {
	id := strconv.FormatUint(uint64(f.CoverID), 10)

	switch k.Type {
	case "series":
		return logger.JoinStrings("/library/thumb/episode/", id)
	case "photo":
		return logger.JoinStrings("/photos/thumb/", id)
	}

	return logger.JoinStrings("/library/cover/", k.Type, "/", id)
}

func dupDuration(s int64) string {
	if s <= 0 {
		return ""
	}

	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}

	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func dupDims(f *dupFile) string {
	if f.Width == 0 || f.Height == 0 {
		return ""
	}

	return logger.JoinStrings(strconv.Itoa(f.Width), "×", strconv.Itoa(f.Height))
}

// dupRate is a bitrate in bit/s as kbit/s or Mbit/s.
func dupRate(b int64) string {
	switch {
	case b <= 0:
		return ""
	case b >= 1000000:
		return fmt.Sprintf("%.2f Mbit/s", float64(b)/1e6)
	}

	return fmt.Sprintf("%d kbit/s", b/1000)
}

// HandleDuplicatesDelete deletes files of the finder (POST type, id...):
// the file on disk and its row (the Library's deletion of a file), a
// picture with its entry. Answers the deleted IDs and the errors.
func HandleDuplicatesDelete(c *gin.Context) {
	k := dupKindOf(c.PostForm("type"))
	acc := accessOf(c)

	deleted := make([]uint64, 0)
	errs := make([]string, 0)

	items := c.PostFormArray("id")
	for itemIndex := range items {
		v := items[itemIndex]

		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			continue
		}

		if err := dupDeleteFile(k, &id, accName(acc)); err != nil {
			errs = append(errs, err.Error())

			continue
		}

		deleted = append(deleted, id)
	}

	// The search's kept result loses them too (counts, pages).
	if q := dupQueryOf(c.PostForm); len(deleted) > 0 {
		if s := dupSearches.GetVal(q.key()); s != nil {
			if res := s.result.Load(); res != nil {
				gone := make(map[uint]bool)
				for idIndex := range deleted {
					gone[uint(deleted[idIndex])] = true
				}

				var sets [][]dupFile

				for setIndex := range res.Sets {
					keep := slices.DeleteFunc(
						slices.Clone(res.Sets[setIndex]),
						func(f dupFile) bool { return gone[f.ID] },
					)
					if len(keep) > 1 {
						sets = append(sets, markBest(keep))
					}
				}

				next := *res

				next.Sets = sets
				s.result.CompareAndSwap(res, &next)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"deleted": deleted, "errors": errs})
}

func dupDeleteFile(k *dupKind, id *uint64, by string) error {
	if k.Lib == nil {
		p, err := database.GetPicture(new(uint(*id)))
		if err != nil || p == nil || p.ID == 0 {
			return fmt.Errorf("%s: %d", t("The file no longer exists."), *id)
		}

		return deletePicture(p, by)
	}

	if database.Getdatarow[int](
		false,
		logger.JoinStrings("SELECT count() FROM ", k.Lib.Files, " WHERE id = ?"),
		id,
	) == 0 {
		return fmt.Errorf("%s: %d", t("The file no longer exists."), *id)
	}

	if _, _, err := removeEntryFiles(k.Lib, "file", id); err != nil {
		return err
	}

	if _, err := database.DeleteRow(k.Lib.Files, "id = ?", id); err != nil {
		return err
	}

	logger.Logtype("info", 0).
		Str("type", k.Type).
		Uint64(logger.StrID, *id).
		Str("user", by).
		Msg("Duplicates: file deleted")

	return nil
}

const dupJS = `
function dupChecks() { return Array.prototype.slice.call(document.querySelectorAll('.dup-check:not(:disabled)')); }
function dupSize(n) {
	var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
	while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
	return (i ? n.toFixed(1) : n) + ' ' + u[i];
}
// The space the selected files free, on the Delete selected button.
function dupFreeUpdate() {
	var el = document.getElementById('dupFree');
	if (!el) { return; }
	var sum = 0, n = 0;
	dupChecks().forEach(function (c) { if (c.checked) { n++; sum += Number(c.closest('tr').dataset.size || 0); } });
	el.textContent = n ? '(' + n + ', ' + dupSize(sum) + ')' : '';
}
document.addEventListener('change', function (e) { if (e.target.classList && e.target.classList.contains('dup-check')) { dupFreeUpdate(); } });
// The folder names of #dupPrefer, first preferred.
function dupPreferred() {
	var el = document.getElementById('dupPrefer');
	if (!el) { return []; }
	return el.value.split(',').map(function (n) { return n.trim().replace(/^\/+|\/+$/g, '').toLowerCase(); }).filter(Boolean);
}
// The row of a set to keep: the best one in the first preferred folder that
// has one (rows come best first), else the set's best.
function dupKeepRow(set, prefer) {
	var rows = Array.prototype.slice.call(set.querySelectorAll('tr[data-id]'));
	for (var i = 0; i < prefer.length; i++) {
		for (var j = 0; j < rows.length; j++) {
			var p = '/' + (rows[j].dataset.path || '').replace(/\\/g, '/').toLowerCase() + '/';
			if (p.indexOf('/' + prefer[i] + '/') >= 0) { return rows[j]; }
		}
	}
	return set.querySelector('tr.dup-best') || rows[0];
}
function dupSelectAllButBest() {
	var prefer = dupPreferred();
	document.querySelectorAll('tbody.dup-set').forEach(function (set) {
		var keep = dupKeepRow(set, prefer);
		set.querySelectorAll('.dup-check:not(:disabled)').forEach(function (c) { c.checked = c.closest('tr') !== keep; });
	});
	dupFreeUpdate();
}
(function () {
	var el = document.getElementById('dupPrefer');
	if (el) { el.value = localStorage.getItem('dupPrefer') || ''; }
})();
function dupSelectNone() { dupChecks().forEach(function (c) { c.checked = false; }); dupFreeUpdate(); }
// Another group, mode or precision shows its kept result (no new search).
function dupReload(form) {
	var p = new URLSearchParams(new FormData(form));
	p.delete('run');
	location.href = '/admin/duplicates?' + p.toString();
}
// A running search: the progress, then the result.
if (dupSearching) {
	(function poll() {
		fetch(dupStatus, { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (d) {
			if (!d.running) { location.reload(); return; }
			var el = document.getElementById('dupProgressText');
			if (el && d.text) { el.textContent = d.text; }
			setTimeout(poll, 2000);
		}).catch(function () { setTimeout(poll, 5000); });
	})();
}
function dupDeleteSelected() {
	var ids = dupChecks().filter(function (c) { return c.checked; }).map(function (c) { return c.value; });
	if (!ids.length) { alert(_t('Select files first.')); return; }
	dupDelete(ids);
}
function dupDelete(ids) {
	var go = function () {
		var body = new URLSearchParams(dupStatus.split('?')[1]);
		body.set('csrf_token', dupCsrf);
		ids.forEach(function (id) { body.append('id', id); });
		fetch('/admin/duplicates/delete', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': dupCsrf } })
			.then(function (r) { return r.json(); })
			.then(function (d) {
				(d.deleted || []).forEach(function (id) {
					var tr = document.querySelector('tr[data-id="' + id + '"]');
					if (!tr) { return; }
					var set = tr.parentNode;
					tr.remove();
					if (set.querySelectorAll('tr').length < 2) { set.remove(); }
				});
				dupFreeUpdate();
				if ((d.errors || []).length) { alert(d.errors.join('\n')); }
				else if (typeof showToaster === 'function') { showToaster('success', _tf('%d files deleted', (d.deleted || []).length)); }
			})
			.catch(function (e) { alert(e.message); });
	};
	var msg = _tf('Delete %d files from the disk? This cannot be undone.', ids.length);
	if (typeof confirmAction === 'function') { confirmAction(_t('Delete files'), msg, go, { confirmLabel: _t('Delete') }); } else if (confirm(msg)) { go(); }
}
`
