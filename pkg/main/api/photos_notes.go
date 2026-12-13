package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The photo diary: notes on a picture, a day or an album folder. Everyone
// who sees the pictures reads and writes them; a note is changed by its
// author or an admin.

// maxPhotoNote caps a note's text (in characters).
const maxPhotoNote = 5000

// photoNote is a note as the viewer and the diary show it.
type photoNote struct {
	ID   uint   `json:"id"`
	User string `json:"user"`
	Text string `json:"text"`
	When string `json:"when"` // RFC 3339
	Edit bool   `json:"edit,omitempty"`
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

func photoNotesOf(acc *userAccess, notes []database.PictureNote) []photoNote {
	out := make([]photoNote, 0, len(notes))

	for _, n := range notes {
		out = append(out, photoNote{
			ID:   n.ID,
			User: n.Username,
			Text: n.Text,
			When: n.CreatedAt.Format(time.RFC3339),
			Edit: acc.Admin() || (acc.Name != "" && n.Username == acc.Name),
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
		Picture:   photoNotesOf(acc, database.PictureNotes(p.MediaGroup, database.NotePicture, strconv.FormatUint(uint64(p.ID), 10))),
		DayRef:    photoDayOf(p.TakenAt),
		FolderRef: p.Folder,
	}

	n.Day = photoNotesOf(acc, database.PictureNotes(p.MediaGroup, database.NoteDay, n.DayRef))
	n.Folder = photoNotesOf(acc, database.PictureNotes(p.MediaGroup, database.NoteFolder, n.FolderRef))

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
		where += extra
		args = append(args, extraArg)
	}

	return database.Getdatarow[int](false, "select count() from pictures p where "+where+" limit 1", args...) > 0
}

// HandlePhotoNote adds a note (/photos/note: group, kind, ref, text),
// changes one (id, text) or removes one (id, delete=1).
func HandlePhotoNote(c *gin.Context) {
	acc := accessOf(c)
	text := strings.TrimSpace(c.PostForm("text"))

	if acc.Name == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Sign in to write notes.")})

		return
	}

	if id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64); id > 0 {
		n, err := database.GetPictureNote(uint(id))
		// Admins see every note, also one whose folder or day has no pictures any more.
		if err != nil || n.ID == 0 || (!acc.Admin() && !photoNoteVisible(acc, n.MediaGroup, n.Kind, n.Ref)) {
			c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown note")})

			return
		}

		if !acc.Admin() && n.Username != acc.Name {
			c.JSON(http.StatusForbidden, gin.H{"error": t("Only its author changes a note.")})

			return
		}

		if c.PostForm("delete") == "1" {
			err = database.DeletePictureNote(n.ID)
		} else if text == "" || utf8.RuneCountInString(text) > maxPhotoNote {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Write a note of at most 5000 characters.")})

			return
		} else {
			err = database.UpdatePictureNote(n.ID, text)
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

	id, err := database.AddPictureNote(group, kind, ref, acc.Name, text)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "id": id})
}

// photoDiaryDays is how many days a diary page shows.
const photoDiaryDays = 20

// photoDiaryDaysOf are the days with notes (on the day or a picture of it)
// of which the account sees pictures, newest first: a page and one more
// (to tell whether there are older ones).
func photoDiaryDaysOf(q photoQuery, page int) []string {
	where, args := q.where()

	args = append(args, q.Group, q.Group, photoDiaryDays+1, page*photoDiaryDays)

	return database.GetrowsN[string](
		false,
		photoDiaryDays+1,
		`with visible as (select p.id, substr(p.taken_at, 1, 10) as day from pictures p where `+where+`)
		select day from (
			select n.ref as day from picture_notes n
			where n.media_group = ? collate nocase and n.kind = 'day' and n.ref in (select day from visible)
			union
			select v.day from picture_notes n join visible v on n.kind = 'picture' and n.ref = cast(v.id as text)
			where n.media_group = ? collate nocase
		) where day != '' order by day desc limit ? offset ?`,
		args...,
	)
}

// photoDayPictures are all pictures of a day the account sees.
func photoDayPictures(q photoQuery, day string) []database.Picture {
	where, args := q.where()

	args = append(args, day)

	return database.StructscanT[database.Picture](
		false,
		48,
		"select "+photoColumns+" from pictures p where "+where+" and substr(p.taken_at, 1, 10) = ? order by p.taken_at, p.id",
		args...,
	)
}

// photoNotesData is notes as the data attribute the page's script shows.
func photoNotesData(acc *userAccess, notes []database.PictureNote) gomponents.Node {
	b, err := json.Marshal(photoNotesOf(acc, notes))
	if err != nil {
		b = []byte("[]")
	}

	return html.Data("notes", string(b))
}

// PhotoDiaryPage is the photo diary (/photos/diary?group=&page=): the
// days with notes, newest first, each with its pictures and their notes.
func PhotoDiaryPage(c *gin.Context) {
	acc := accessOf(c)
	groups := photoGroups(acc)

	group := c.Query("group")
	if !slices.Contains(groups, group) && len(groups) > 0 {
		group = groups[0]
	}

	page, _ := strconv.Atoi(c.Query("page"))
	page = max(page, 0)

	var content gomponents.Node = html.Div(html.Class("alert alert-info"), gomponents.Text(t("No picture folders are set up.")))

	if group != "" {
		content = renderPhotoDiary(acc, groups, group, page)
	}

	renderPageIn(c, t("Photo diary"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(gomponents.Raw(photosCSS+ctxMenuCSS)),
		renderEnhancedPageHeader(
			"fa-solid fa-book-open",
			t("Photo diary"),
			t("The days with notes, newest first. Add notes to a picture, its day or its folder in the picture's details (I)."),
		),
		content,
		renderPhotoViewer(),
		photoPageScript(c, acc, group),
	))
}

func renderPhotoDiary(acc *userAccess, groups []string, group string, page int) gomponents.Node {
	q := photoQuery{Group: group, User: accName(acc)}
	q.limitTo(acc)

	days := photoDiaryDaysOf(q, page)
	older := len(days) > photoDiaryDays

	if older {
		days = days[:photoDiaryDays]
	}

	tabs := make([]pageTab, 0, len(groups))
	for _, g := range groups {
		tabs = append(tabs, pageTab{
			icon:   "fa-book-open",
			label:  collectionDisplayName(config.GetSettingsPicture(g), g),
			href:   "/photos/diary?group=" + url.QueryEscape(g),
			active: g == group,
		})
	}

	cards := make([]gomponents.Node, 0, len(days)+2)

	for _, day := range days {
		pics := photoDayPictures(q, day)

		refs := make([]string, 0, len(pics))
		byID := make(map[string]*database.Picture, len(pics))

		tiles := make([]gomponents.Node, 0, len(pics))
		for i := range pics {
			ref := strconv.FormatUint(uint64(pics[i].ID), 10)
			refs = append(refs, ref)
			byID[ref] = &pics[i]
			tiles = append(tiles, renderPhotoTile(q, "/photos", &pics[i]))
		}

		notesOf := map[string][]database.PictureNote{}
		for _, n := range database.PictureNotes(group, database.NotePicture, refs...) {
			notesOf[n.Ref] = append(notesOf[n.Ref], n)
		}

		var pictureNotes []gomponents.Node

		for _, ref := range refs {
			if len(notesOf[ref]) == 0 {
				continue
			}

			pictureNotes = append(pictureNotes, html.Div(
				html.Class("d-flex gap-2 mt-2 ph-diary-pic"),
				html.Button(
					html.Type("button"),
					html.Class("btn p-0 border-0 flex-shrink-0"),
					gomponents.Attr("onclick", "phOpen(document.querySelector('#phGrid .ph-tile[data-id=\""+ref+"\"]'), event)"),
					gomponents.Attr("aria-label", t("Open the picture")),
					html.Img(
						html.Class("rounded"),
						html.Src("/photos/thumb/"+ref),
						html.Alt(""),
						html.Style("width:4.5rem;height:4.5rem;object-fit:cover"),
						gomponents.Attr("loading", "lazy"),
					),
				),
				html.Div(
					html.Class("ph-notes flex-grow-1"),
					html.Data("kind", database.NotePicture),
					html.Data("ref", ref),
					photoNotesData(acc, notesOf[ref]),
				),
			))
		}

		cards = append(cards, html.Div(
			html.Class("card border-0 shadow-sm mb-3"),
			html.Div(
				html.Class("card-body"),
				html.H5(html.Class("ph-diary-date mb-2"), html.Data("day", day), gomponents.Text(day)),
				html.Div(
					html.Class("ph-notes mb-2"),
					html.Data("kind", database.NoteDay),
					html.Data("ref", day),
					photoNotesData(acc, database.PictureNotes(group, database.NoteDay, day)),
				),
				html.Div(html.Class("ph-grid ph-diary-grid"), gomponents.Group(tiles)),
				gomponents.Group(pictureNotes),
			),
		))
	}

	if len(days) == 0 {
		cards = append(cards, html.P(html.Class("text-muted"), gomponents.Text(
			t("No notes yet. Open a picture on the Photos page and add one in its details (I): on the picture, its day or its folder."),
		)))
	}

	pager := func(p int, label, icon string) gomponents.Node {
		return html.A(
			html.Class("btn btn-sm btn-outline-secondary"),
			html.Href("/photos/diary?group="+url.QueryEscape(group)+"&page="+strconv.Itoa(p)),
			html.I(html.Class("fa-solid "+icon+" me-1")),
			gomponents.Text(label),
		)
	}

	return renderLinkTabs(t("Picture groups"), tabs, html.Div(
		html.Div(
			html.Class("d-flex gap-2 mb-3"),
			html.A(
				html.Class("btn btn-sm btn-outline-secondary"),
				html.Href("/photos?group="+url.QueryEscape(group)),
				html.I(html.Class("fa-solid fa-images me-1")),
				gomponents.Text(t("Photos")),
			),
		),
		// The tiles of all days: the viewer goes through them.
		html.Div(html.ID("phGrid"), gomponents.Group(cards)),
		html.Div(
			html.Class("d-flex gap-2"),
			gomponents.If(page > 0, pager(page-1, t("Newer days"), "fa-arrow-left")),
			gomponents.If(older, pager(page+1, t("Older days"), "fa-arrow-right")),
		),
	))
}
