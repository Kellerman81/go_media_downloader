package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The photo diary: notes on a picture, a day or an album folder. Everyone
// who sees the pictures reads and writes them; only its author changes a
// note, admins can delete it.

// maxPhotoNote caps a note's text (in characters).
const maxPhotoNote = 5000

// photoNote is a note as the viewer and the diary show it.
type photoNote struct {
	ID   uint   `json:"id"`
	User string `json:"user"`
	Text string `json:"text"`
	When string `json:"when"` // RFC 3339
	Edit bool   `json:"edit,omitempty"`
	Del  bool   `json:"del,omitempty"`
	// Private: only its author sees it.
	Private bool `json:"private,omitempty"`
}

// photoNotes are a picture's notes with those of its day and its album.
type photoNotes struct {
	Picture []photoNote `json:"picture"`
	Day     []photoNote `json:"day"`
	Folder  []photoNote `json:"folder"`
	// The refs of the day and the album ("": the picture has none).
	DayRef    string `json:"dayRef"`
	FolderRef string `json:"folderRef"`
}

// photoNoteMine reports whether the account wrote the note.
func photoNoteMine(acc *userAccess, n *database.PictureNote) bool {
	return acc.Name != "" && strings.EqualFold(n.Username, acc.Name)
}

func photoNotesOf(acc *userAccess, notes []database.PictureNote) []photoNote {
	out := make([]photoNote, 0, len(notes))

	for noteIndex := range notes {
		n := &notes[noteIndex]
		mine := photoNoteMine(acc, n)

		out = append(out, photoNote{
			ID:      n.ID,
			User:    n.Username,
			Text:    n.Text,
			When:    n.CreatedAt.Format(time.RFC3339),
			Edit:    mine,
			Del:     mine || acc.Admin(),
			Private: n.Private,
		})
	}

	return out
}

// photoDayOf is the day of a taken date ("2026-11-28 10:00:00"): "" without
// one.
func photoDayOf(taken string) string {
	if len(taken) < 10 {
		return ""
	}

	if _, err := time.Parse("2006-01-02", taken[:10]); err != nil {
		return ""
	}

	return taken[:10]
}

// pictureNotesFor are the notes the viewer shows with a picture.
func pictureNotesFor(acc *userAccess, p *database.Picture) *photoNotes {
	n := &photoNotes{
		Picture: photoNotesOf(
			acc,
			database.PictureNotes(
				new(accName(acc)),
				&p.MediaGroup,
				new(database.NotePicture),
				strconv.FormatUint(uint64(p.ID), 10),
			),
		),
		DayRef:    photoDayOf(p.TakenAt),
		FolderRef: p.Folder,
	}

	n.Day = photoNotesOf(
		acc,
		database.PictureNotes(new(accName(acc)), &p.MediaGroup, new(database.NoteDay), n.DayRef),
	)
	n.Folder = photoNotesOf(
		acc,
		database.PictureNotes(
			new(accName(acc)),
			&p.MediaGroup,
			new(database.NoteFolder),
			n.FolderRef,
		),
	)

	return n
}

// photoNoteVisible reports whether the account sees a picture the note's
// ref names: the picture, one of the day, one of the album.
func photoNoteVisible(acc *userAccess, group, kind, ref string) bool {
	if !slices.Contains(photoGroups(acc), group) {
		return false
	}

	q := photoQuery{Group: group}
	q.limitTo(acc)

	extra, extraArg := "", ""

	switch kind {
	case database.NotePicture:
		id, err := strconv.ParseUint(ref, 10, 64)
		if err != nil || strconv.FormatUint(id, 10) != ref {
			return false
		}

		q.IDs = []uint{uint(id)}

	case database.NoteDay:
		if photoDayOf(ref) != ref {
			return false
		}

		extra, extraArg = " and substr(p.taken_at, 1, 10) = ?", ref

	case database.NoteFolder:
		if ref == "" || strings.HasPrefix(ref, "/") {
			return false
		}

		extra, extraArg = " and p.folder = ?", ref

	default:
		return false
	}

	where, args := q.where()
	if extra != "" {
		where = logger.JoinStrings(where, extra)

		args = append(args, extraArg)
	}

	return database.Getdatarow[int](
		false,
		logger.JoinStrings("select count() from pictures p where ", where, " limit 1"),
		args...) > 0
}

// HandlePhotoNote adds a note (/photos/note: group, kind, ref, text),
// changes one (id, text; its author) or removes one (id, delete=1; its author
// or an admin); private=1 shows the note to its author only.
func HandlePhotoNote(c *gin.Context) {
	acc := accessOf(c)
	text := strings.TrimSpace(c.PostForm("text"))
	private := c.PostForm("private") == "1"

	if acc.Name == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Sign in to write notes.")})

		return
	}

	if id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64); id > 0 {
		n, err := database.GetPictureNote(new(uint(id)))
		// Admins see every note, also one whose folder or day has no pictures any more.
		if err != nil || n.ID == 0 ||
			(!acc.Admin() && !photoNoteVisible(acc, n.MediaGroup, n.Kind, n.Ref)) {
			c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown note")})

			return
		}

		remove := c.PostForm("delete") == "1"
		if !photoNoteMine(acc, n) && (!remove || !acc.Admin()) {
			c.JSON(http.StatusForbidden, gin.H{"error": t("Only its author changes a note.")})

			return
		}

		switch {
		case remove:
			err = database.DeletePictureNote(&n.ID)
		case text == "" || utf8.RuneCountInString(text) > maxPhotoNote:
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("Write a note of at most 5000 characters.")},
			)

			return

		default:
			err = database.UpdatePictureNote(&n.ID, &text, &private)
		}

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})

		return
	}

	group, kind, ref := c.PostForm("group"), c.PostForm("kind"), c.PostForm("ref")
	if !photoNoteVisible(acc, group, kind, ref) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown picture")})

		return
	}

	if text == "" || utf8.RuneCountInString(text) > maxPhotoNote {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Write a note of at most 5000 characters.")})

		return
	}

	id, err := database.AddPictureNote(&group, &kind, &ref, &acc.Name, &text, &private)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "id": id})
}

// photoDiaryDays is how many days a diary page shows.
const photoDiaryDays = 20

// photoDiaryAllDays are the days with notes (on the day or a picture of it)
// of which the account sees pictures, oldest first.
func photoDiaryAllDays(q photoQuery, viewer *string) []string {
	where, args := q.where()

	visible, vargs := database.NoteVisibleCond("n", viewer)

	args = append(args, q.Group)
	args = append(args, vargs...)
	args = append(args, q.Group)
	args = append(args, vargs...)

	return database.GetrowsN[string](
		false,
		64,
		logger.JoinStrings(
			`with visible as (select p.id, substr(p.taken_at, 1, 10) as day from pictures p where `,
			where,
			`)
		select day from (
			select n.ref as day from picture_notes n
			where n.media_group = ? collate nocase and `,
			visible,
			` and n.kind = 'day' and n.ref in (select day from visible)
			union
			select v.day from picture_notes n join visible v on n.kind = 'picture' and n.ref = cast(v.id as text)
			where n.media_group = ? collate nocase and `,
			visible,
			`
		) where day != '' order by day`,
		),
		args...,
	)
}

// photoTrip is a run of diary days without a gap of more than
// photo_diary_gap_days between two of them.
type photoTrip struct {
	Days   []string // oldest first
	Folder string   // the folder most of its pictures are in
}

func (tr *photoTrip) from() string { return tr.Days[0] }
func (tr *photoTrip) to() string   { return tr.Days[len(tr.Days)-1] }

// photoTrips splits days (oldest first) into trips where two days are
// more than gap days apart.
func photoTrips(days []string, gap int) []photoTrip {
	var (
		trips []photoTrip
		last  time.Time
	)

	for dayIndex := range days {
		day := days[dayIndex]

		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			continue
		}

		if len(trips) == 0 || d.Sub(last) > time.Duration(gap)*24*time.Hour {
			trips = append(trips, photoTrip{})
		}

		trips[len(trips)-1].Days = append(trips[len(trips)-1].Days, day)
		last = d
	}

	return trips
}

// photoTripFolder is the folder (its last part) most pictures of the days
// are in, for the trip list.
func photoTripFolder(q photoQuery, days []string) string {
	where, args := q.where()

	in := make([]any, 0, len(days))
	for dayIndex := range days {
		d := days[dayIndex]

		in = append(in, d)
	}

	folder := database.Getdatarow[string](
		false,
		logger.JoinStrings(
			"select p.folder from pictures p where ",
			where,
			" and substr(p.taken_at, 1, 10) in (?",
			strings.Repeat(",?", len(days)-1),
			") group by p.folder order by count(*) desc limit 1",
		),
		append(args, in...)...,
	)

	return path.Base(strings.TrimSuffix(folder, "/"))
}

// photoDayPictures are all pictures of a day the account sees.
func photoDayPictures(q photoQuery, day string) []database.Picture {
	where, args := q.where()

	args = append(args, day)

	return database.StructscanT[database.Picture](
		false,
		48,
		logger.JoinStrings(
			"select ",
			photoColumns,
			" from pictures p where ",
			where,
			" and substr(p.taken_at, 1, 10) = ? order by p.taken_at, p.id",
		),
		args...,
	)
}

// photoDiaryCards are the diary's days: each with its notes and its
// pictures, a picture with notes on its own row with them, between the
// others (in the order they were taken). acc is whose diary it is: the notes
// it sees (private ones of others aren't) and the pictures it hid
// (showHidden: shown dimmed, to show them again). base is the page the
// tiles open in (/photos, a share link); a share link's notes can't be
// changed.
func photoDiaryCards(
	q photoQuery,
	base string,
	acc *userAccess,
	days []string,
	showHidden bool,
) []gomponents.Node {
	viewer := accName(acc)

	editor := acc
	if base != "/photos" {
		editor = &userAccess{}
	}

	hidden := photoDiaryHidden(new(q.Group), &viewer)
	cards := make([]gomponents.Node, 0, len(days))

	for dayIndex := range days {
		day := days[dayIndex]
		pics := photoDayPictures(q, day)

		refs := make([]string, 0, len(pics))
		for picIndex := range pics {
			refs = append(refs, strconv.FormatUint(uint64(pics[picIndex].ID), 10))
		}

		notesOf := make(map[string][]database.PictureNote)
		items := database.PictureNotes(&viewer, &q.Group, new(database.NotePicture), refs...)

		for itemIndex := range items {
			n := items[itemIndex]

			notesOf[n.Ref] = append(notesOf[n.Ref], n)
		}

		var (
			parts []gomponents.Node
			tiles []gomponents.Node
		)

		flush := func() {
			if len(tiles) > 0 {
				parts = append(
					parts,
					html.Div(html.Class("ph-grid ph-diary-grid mb-2"), gomponents.Group(tiles)),
				)
				tiles = nil
			}
		}

		for picIndex2 := range pics {
			ref := refs[picIndex2]

			tile := renderPhotoTile(q, base, &pics[picIndex2])
			if hidden[ref] {
				if !showHidden {
					continue
				}

				tile = html.Div(
					html.Class("ph-diary-hidden"),
					html.Title(t("Hidden from the diary")),
					tile,
				)
			}

			if len(notesOf[ref]) == 0 {
				tiles = append(tiles, tile)

				continue
			}

			flush()

			parts = append(parts, html.Div(
				html.Class("d-flex flex-wrap gap-3 mb-3 ph-diary-pic"),
				html.Div(html.Class("ph-grid ph-diary-one flex-shrink-0"), tile),
				html.Div(
					html.Class("ph-notes flex-grow-1"),
					html.Data("kind", database.NotePicture),
					html.Data("ref", ref),
					photoNotesData(editor, notesOf[ref]),
				),
			))
		}

		flush()

		cards = append(cards, html.Div(
			html.Class("card border-0 shadow-sm mb-3"),
			html.Div(
				html.Class("card-body"),
				html.H5(
					html.Class("ph-diary-date mb-2"),
					html.Data("day", day),
					gomponents.Text(day),
				),
				html.Div(
					html.Class("ph-notes mb-2"),
					html.Data("kind", database.NoteDay),
					html.Data("ref", day),
					photoNotesData(
						editor,
						database.PictureNotes(&viewer, &q.Group, new(database.NoteDay), day),
					),
				),
				gomponents.Group(parts),
			),
		))
	}

	return cards
}

// photoDiaryHidden are the pictures (their ids) user hid from the diary.
func photoDiaryHidden(group *string, user *string) map[string]bool {
	refs := database.GetrowsN[string](
		false,
		16,
		"select ref from picture_notes where media_group = ? collate nocase and kind = ? and username = ? collate nocase",
		group,
		database.NoteDiaryHide,
		user,
	)

	out := make(map[string]bool, len(refs))
	for referenceIndex := range refs {
		r := refs[referenceIndex]

		out[r] = true
	}

	return out
}

// HandlePhotoDiaryHide keeps a picture out of the account's diary or shows
// it there again (/photos/diaryhide/:id: hide 1 or "").
func HandlePhotoDiaryHide(c *gin.Context) {
	acc := accessOf(c)

	p := photoOf(c)
	if p == nil {
		return
	}

	if err := database.SetDiaryHidden(
		&p.MediaGroup,
		p.ID,
		new(accName(acc)),
		c.PostForm("hide") == "1",
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// photoNotesData is notes as the data attribute the page's script shows.
func photoNotesData(acc *userAccess, notes []database.PictureNote) gomponents.Node {
	b, err := json.Marshal(photoNotesOf(acc, notes))
	if err != nil {
		b = []byte("[]")
	}

	return html.Data("notes", string(b))
}

// PhotoDiaryPage is the photo diary (/photos/diary?group=&trip=&order=&page=):
// the days with notes of one trip (photo_diary_gap_days), oldest or newest
// first, each with its pictures and their notes.
func PhotoDiaryPage(c *gin.Context) {
	acc := accessOf(c)
	groups := photoGroups(acc)

	group := c.Query("group")
	if !slices.Contains(groups, group) && len(groups) > 0 {
		group = groups[0]
	}

	page, _ := strconv.Atoi(c.Query("page"))
	view := photoDiaryView{
		Trip:   c.Query("trip"),
		Newest: c.Query("order") == "newest",
		Page:   max(page, 0),
		Hidden: c.Query("hidden") == "1",
	}

	content := html.Div(
		html.Class("alert alert-info"),
		gomponents.Text(t("No picture folders are set up.")),
	)

	if group != "" {
		content = renderPhotoDiary(acc, groups, group, view)
	}

	renderPageIn(c, t("Photo diary"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(photosCSS+ctxMenuCSS)),
		renderEnhancedPageHeader(
			"fa-solid fa-book-open",
			t("Photo diary"),
			t(
				"The days with notes, by trip: a longer gap between two days starts a new one. Add notes to a picture, its day or its folder in the picture's details (I).",
			),
		),
		content,
		renderPhotoViewer(),
		photoPageScript(c, acc, group),
	))
}

// photoDiaryView is what the diary shows: the trip (its first day; empty:
// the newest), oldest or newest day first, and the page.
type photoDiaryView struct {
	Trip   string
	Newest bool
	Page   int
	Hidden bool // also the pictures hidden from the diary (to show them again)
}

func (v photoDiaryView) url(group string) string {
	q := url.Values{"group": {group}}
	if v.Trip != "" {
		q.Set("trip", v.Trip)
	}

	if v.Newest {
		q.Set("order", "newest")
	}

	if v.Page > 0 {
		q.Set("page", strconv.Itoa(v.Page))
	}

	if v.Hidden {
		q.Set("hidden", "1")
	}

	return logger.JoinStrings("/photos/diary?", q.Encode())
}

func renderPhotoDiary(
	acc *userAccess,
	groups []string,
	group string,
	view photoDiaryView,
) gomponents.Node {
	q := photoQuery{Group: group, User: accName(acc)}
	q.limitTo(acc)

	trips := photoTrips(
		photoDiaryAllDays(q, &q.User),
		photoDiaryGap(&q.User),
	)

	var trip *photoTrip

	for tripIndex := range trips {
		if trips[tripIndex].from() == view.Trip {
			trip = &trips[tripIndex]
		}
	}

	if trip == nil && len(trips) > 0 {
		trip = &trips[len(trips)-1]
	}

	var days []string

	if trip != nil {
		view.Trip = trip.from()
		days = slices.Clone(trip.Days)

		if view.Newest {
			slices.Reverse(days)
		}
	}

	pages := max(1, (len(days)+photoDiaryDays-1)/photoDiaryDays)

	view.Page = min(view.Page, pages-1)
	days = days[min(view.Page*photoDiaryDays, len(days)):min((view.Page+1)*photoDiaryDays, len(days))]

	tabs := make([]pageTab, 0, len(groups))
	for groupIndex := range groups {
		g := groups[groupIndex]

		tabs = append(tabs, pageTab{
			icon:   "fa-book-open",
			label:  collectionDisplayName(config.GetSettingsPicture(g), g),
			href:   logger.JoinStrings("/photos/diary?group=", url.QueryEscape(g)),
			active: g == group,
		})
	}

	cards := photoDiaryCards(q, "/photos", acc, days, view.Hidden)

	if len(days) == 0 {
		cards = append(cards, html.P(html.Class("text-muted"), gomponents.Text(
			t(
				"No notes yet. Open a picture on the Photos page and add one in its details (I): on the picture, its day or its folder.",
			),
		)))
	}

	pager := func(p int, label, icon string) gomponents.Node {
		v := view

		v.Page = p

		return html.A(
			html.Class("btn btn-sm btn-outline-secondary"),
			html.Href(v.url(group)),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	// Older days come next oldest first, newer ones newest first.
	prevLabel, nextLabel := t("Older days"), t("Newer days")
	if view.Newest {
		prevLabel, nextLabel = nextLabel, prevLabel
	}

	return renderLinkTabs(t("Picture groups"), tabs, html.Div(
		html.Form(
			html.Class("d-flex flex-wrap align-items-center gap-2 mb-3"),
			html.Method("get"),
			html.Action("/photos/diary"),
			html.Input(html.Type("hidden"), html.Name("group"), html.Value(group)),
			html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href(logger.JoinStrings("/photos?group=", url.QueryEscape(group))),
				html.I(html.Class("fa-solid fa-images me-1")),
				gomponents.Text(t("Photos")),
			),
			gomponents.If(len(trips) > 0, photoTripSelect(q, trips, view.Trip)),
			gomponents.If(len(trips) > 0, html.Select(
				html.Class("form-select form-select-sm w-auto"),
				html.Name("order"),
				gomponents.Attr("aria-label", t("Order")),
				gomponents.Attr("onchange", "this.form.submit()"),
				html.Option(html.Value("oldest"), gomponents.Text(t("Oldest day first")),
					gomponents.If(!view.Newest, html.Selected())),
				html.Option(html.Value("newest"), gomponents.Text(t("Newest day first")),
					gomponents.If(view.Newest, html.Selected())),
			)),
			photoDiaryHiddenToggle(view, group),
			photoDiaryPrivacy(acc),
			gomponents.If(trip != nil && (acc.Admin() || acc.CanShare()), html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-primary"),
				gomponents.Attr("onclick", "phShareDialog(null)"),
				html.I(html.Class("fa-solid fa-share-nodes me-1")),
				gomponents.Text(t("Share this trip")),
			)),
		),
		html.Script(gomponents.Raw(photoDiaryScript(q, trip))),
		// The tiles of all days: the viewer goes through them.
		html.Div(html.ID("phGrid"), gomponents.Group(cards)),
		html.Div(
			html.Class("d-flex gap-2"),
			gomponents.If(view.Page > 0, pager(view.Page-1, prevLabel, "fa-arrow-left")),
			gomponents.If(view.Page < pages-1, pager(view.Page+1, nextLabel, "fa-arrow-right")),
		),
	))
}

// photoDiaryScript marks the page as the diary (the picture menu hides
// pictures from it) and names the trip "Share this trip" shares.
func photoDiaryScript(q photoQuery, trip *photoTrip) string {
	js := "window.phDiary = true;"
	if trip != nil {
		js = logger.JoinStrings(
			js,
			" window.phDiaryTrip = ",
			jsString(trip.from()),
			"; window.phShareTitle = ",
			jsString(photoTripFolder(q, trip.Days)),
			";",
		)
	}

	return js
}

// photoDiaryHiddenToggle switches between leaving out and showing the
// pictures hidden from the diary (shown faded, to show them again).
func photoDiaryHiddenToggle(view photoDiaryView, group string) gomponents.Node {
	v := view

	v.Hidden = !view.Hidden
	v.Page = 0

	label, icon := t("Show hidden pictures"), "fa-eye"
	if view.Hidden {
		label, icon = t("Leave out hidden pictures"), "fa-eye-slash"
	}

	return html.A(
		html.Class("btn btn-sm btn-outline-secondary"),
		html.Href(v.url(group)),
		html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
		gomponents.Text(label),
	)
}

// photoDiaryPrivacy chooses who sees the account's notes: everyone who
// sees the pictures, or only the account.
func photoDiaryPrivacy(acc *userAccess) gomponents.Node {
	private := database.GetUserSetting(
		new(accName(acc)),
		new(string(database.NotePrivateSetting)),
	) == "1"

	return html.Select(
		html.Class("form-select form-select-sm w-auto"),
		gomponents.Attr("aria-label", t("Who sees my notes")),
		gomponents.Attr(
			"onchange",
			"gmdSetSetting('"+database.NotePrivateSetting+"', this.value).then(function () { location.reload(); })",
		),
		html.Option(html.Value(""), gomponents.Text(t("My notes: everyone who sees the pictures")),
			gomponents.If(!private, html.Selected())),
		html.Option(html.Value("1"), gomponents.Text(t("My notes: only me")),
			gomponents.If(private, html.Selected())),
	)
}

// photoTripSelect is the diary's trip list, newest trip first: each with
// its folder, dates and number of days with notes.
func photoTripSelect(q photoQuery, trips []photoTrip, selected string) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(trips))

	for iteration := len(trips) - 1; iteration >= 0; iteration-- {
		tr := &trips[iteration]

		dates := tr.from()
		if tr.to() != tr.from() {
			dates = logger.JoinStrings(dates, " – ", tr.to())
		}

		label := tf("%s · %s · %d days", photoTripFolder(q, tr.Days), dates, len(tr.Days))
		if len(tr.Days) == 1 {
			label = tf("%s · %s · 1 day", photoTripFolder(q, tr.Days), dates)
		}

		opts = append(opts, html.Option(
			html.Value(tr.from()),
			gomponents.Text(label),
			gomponents.If(tr.from() == selected, html.Selected()),
		))
	}

	return html.Select(
		html.Class("form-select form-select-sm w-auto"),
		html.Name("trip"),
		gomponents.Attr("aria-label", t("Trip")),
		gomponents.Attr("onchange", "this.form.submit()"),
		gomponents.Group(opts),
	)
}
