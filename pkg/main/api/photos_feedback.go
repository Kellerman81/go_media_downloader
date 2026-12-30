package api

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// photoFeedbackPerPage is how many comments or notes a page lists.
const photoFeedbackPerPage = 100

// photoFeedbackTop is how many pictures each vote list shows.
const photoFeedbackTop = 50

// PhotoFeedbackPage is the admins' review of what people left on the
// pictures (/photos/feedback?tab=comments|notes|votes): the visitors'
// comments to moderate, the accounts' notes, and the most liked and
// disliked pictures.
func PhotoFeedbackPage(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.Redirect(http.StatusSeeOther, "/photos")

		return
	}

	tab := c.Query("tab")
	if tab != "notes" && tab != "votes" {
		tab = "comments"
	}

	q := strings.TrimSpace(c.Query("q"))
	page, _ := strconv.Atoi(c.Query("page"))

	page = max(page, 0)

	var body gomponents.Node

	switch tab {
	case "notes":
		body = photoFeedbackNotes(new(accName(accessOf(c))), &q, page)
	case "votes":
		body = photoFeedbackVotes()
	default:
		body = photoFeedbackComments(&q, page)
	}

	tabs := []pageTab{
		{
			icon:   "fa-comments",
			label:  t("Comments"),
			href:   "/photos/feedback",
			active: tab == "comments",
		},
		{
			icon:   "fa-note-sticky",
			label:  t("Notes"),
			href:   "/photos/feedback?tab=notes",
			active: tab == "notes",
		},
		{
			icon:   "fa-thumbs-up",
			label:  t("Votes"),
			href:   "/photos/feedback?tab=votes",
			active: tab == "votes",
		},
	}

	renderPageIn(c, t("Feedback"), false, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-comments",
			t("Feedback"),
			t(
				"What people left on the pictures: the visitors' comments on public albums, in group galleries and on shared links, the accounts' notes, and the most liked and disliked pictures. Hiding a picture takes it off every public page.",
			),
		),
		photosBackLink(),
		renderLinkTabs(
			t("Feedback"),
			tabs,
			html.Div(
				html.Class("card border-0 shadow-sm"),
				html.Div(html.Class("card-body"), body),
			),
		),
		html.Script(gomponents.Raw(logger.JoinStrings(`var phCsrf = `, jsString(getCSRFToken(c)), `;
function phFbPost(path, body, ask) {
	if (ask && !confirm(ask)) { return; }
	fetch(path, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': phCsrf }, body: body ? new URLSearchParams(body) : null })
		.then(function (r) { if (!r.ok) { throw new Error('HTTP ' + r.status); } location.reload(); })
		.catch(function (e) { alert(e.message); });
}
function phComAct(action, id) { phFbPost('/photos/comments/' + id + '/' + action, null, action === 'delete' ? _t('Delete this comment?') : ''); }
function phNoteDel(id) { phFbPost('/photos/note', { id: id, delete: '1' }, _t('Delete this note?')); }
function phHide(id, hidden) { phFbPost('/photos/publichide', { id: id, hidden: hidden ? '1' : '' }); }
`, photoMarkdownJS, `phMdRender();`))),
		html.StyleEl(gomponents.Raw(photoMarkdownCSS)),
	))
}

// photoFeedbackSearch is the search form and the newer/older links of a
// tab with a list.
func photoFeedbackSearch(tab, q, placeholder string) gomponents.Node {
	return html.Form(
		html.Class("d-flex gap-2 mb-3"),
		html.Method("get"),
		html.Action("/photos/feedback"),
		gomponents.If(
			tab != "comments",
			html.Input(html.Type("hidden"), html.Name("tab"), html.Value(tab)),
		),
		html.Input(
			html.Type("search"),
			html.Name("q"),
			html.Value(q),
			html.Class("form-control form-control-sm"),
			html.Placeholder(placeholder),
			gomponents.Attr("aria-label", t("Search")),
		),
		html.Button(html.Type("submit"), html.Class("btn btn-sm btn-primary text-nowrap"),
			html.I(html.Class("fa-solid fa-magnifying-glass me-1")), gomponents.Text(t("Search"))),
	)
}

func photoFeedbackPager(tab, q string, page int, more bool) gomponents.Node {
	link := func(to int, label, icon string) gomponents.Node {
		v := url.Values{}
		if tab != "comments" {
			v.Set("tab", tab)
		}

		if q != "" {
			v.Set("q", q)
		}

		if to > 0 {
			v.Set("page", strconv.Itoa(to))
		}

		return html.A(
			html.Class("btn btn-sm btn-outline-secondary"),
			html.Href(logger.JoinStrings("/photos/feedback?", v.Encode())),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	return gomponents.If(page > 0 || more, html.Div(html.Class("d-flex gap-2"),
		gomponents.If(page > 0, link(page-1, t("Newer"), "fa-arrow-left")),
		gomponents.If(more, link(page+1, t("Older"), "fa-arrow-right")),
	))
}

// photoFeedbackThumb is a picture's thumbnail, opening the picture.
func photoFeedbackThumb(id uint) gomponents.Node {
	pid := strconv.FormatUint(uint64(id), 10)

	return html.A(
		html.Href(logger.JoinStrings("/photos/view/", pid)),
		html.Target("_blank"),
		html.Img(
			html.Src(logger.JoinStrings("/photos/thumb/", pid)),
			html.Alt(""),
			html.Style("width:4rem;height:4rem;object-fit:cover"),
			html.Class("rounded"),
			gomponents.Attr("loading", "lazy"),
		),
	)
}

func photoFeedbackList(rows []gomponents.Node, empty string) gomponents.Node {
	if len(rows) == 0 {
		return html.P(html.Class("text-muted"), gomponents.Text(empty))
	}

	return html.Div(
		html.Class("table-responsive"),
		html.Table(html.Class("table align-middle"), html.TBody(rows...)),
	)
}

func photoFeedbackComments(q *string, page int) gomponents.Node {
	comments := database.SearchPictureComments(
		q,
		new(photoFeedbackPerPage+1),
		new(page*photoFeedbackPerPage),
	)
	more := len(comments) > photoFeedbackPerPage

	comments = comments[:min(len(comments), photoFeedbackPerPage)]

	rows := make([]gomponents.Node, 0, len(comments))
	sources := newCommentSources()

	for commentIndex := range comments {
		cm := comments[commentIndex]
		src := sources.of(cm)
		id := strconv.FormatUint(uint64(cm.ID), 10)

		rows = append(rows, html.Tr(
			html.Td(photoFeedbackThumb(cm.PictureID)),
			html.Td(
				html.Div(html.Class("fw-semibold"), gomponents.Text(cm.Name)),
				html.Div(
					html.Class("ph-mdsrc"),
					html.Style("white-space:pre-wrap"),
					gomponents.Text(cm.Text),
				),
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(cm.CreatedAt.Local().Format("2006-01-02 15:04"), " · "),
					),
					gomponents.If(
						src.Link != "",
						html.A(
							html.Href(src.Link),
							html.Target("_blank"),
							gomponents.Text(src.Name),
						),
					),
					gomponents.If(
						database.PicturePublicIsHidden(&cm.PictureID),
						gomponents.Text(logger.JoinStrings(" · ", t("Picture hidden"))),
					),
				),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					gomponents.Attr("onclick", logger.JoinStrings("phComAct('hide','", id, "')")),
					html.I(
						html.Class("fa-solid fa-eye-slash me-1"),
					),
					gomponents.Text(t("Hide picture")),
				),
				html.Button(html.Type("button"), html.Class("btn btn-sm btn-outline-danger"),
					gomponents.Attr("onclick", logger.JoinStrings("phComAct('delete','", id, "')")),
					html.I(html.Class("fa-solid fa-trash me-1")), gomponents.Text(t("Delete"))),
			),
		))
	}

	empty := t("No comments yet.")
	if *q != "" {
		empty = t("No comments found.")
	}

	return gomponents.Group([]gomponents.Node{
		gomponents.If(!photoPublicOn(), html.Div(html.Class("alert alert-info"),
			gomponents.Text(t("Public albums are off (photo_public in the general settings).")))),
		photoFeedbackSearch("comments", *q, t("Search the names and texts…")),
		photoFeedbackList(rows, empty),
		photoFeedbackPager("comments", *q, page, more),
	})
}

func photoFeedbackNotes(viewer, q *string, page int) gomponents.Node {
	notes := database.SearchPictureNotes(
		viewer,
		q,
		new(photoFeedbackPerPage+1),
		new(page*photoFeedbackPerPage),
	)
	more := len(notes) > photoFeedbackPerPage

	notes = notes[:min(len(notes), photoFeedbackPerPage)]

	rows := make([]gomponents.Node, 0, len(notes))

	for noteIndex := range notes {
		n := notes[noteIndex]
		id := strconv.FormatUint(uint64(n.ID), 10)
		diary := logger.JoinStrings("/photos/diary?group=", url.QueryEscape(n.MediaGroup))

		var what, about gomponents.Node

		switch n.Kind {
		case database.NotePicture:
			pid, _ := strconv.ParseUint(n.Ref, 10, 64)

			what = photoFeedbackThumb(uint(pid))
			about = gomponents.Text(t("Picture"))

		case database.NoteDay:
			what = html.I(html.Class("fa-regular fa-calendar fa-2x text-muted"))
			about = html.A(html.Href(diary), gomponents.Text(tf("Day %s", n.Ref)))

		default:
			what = html.I(html.Class("fa-regular fa-folder fa-2x text-muted"))
			about = gomponents.Text(tf("Folder %s", photoFolderLabel(n.Ref)))
		}

		edited := ""
		if n.UpdatedAt.After(n.CreatedAt) {
			edited = logger.JoinStrings(" · ", t("edited"))
		}

		text := html.Div(
			html.Class("ph-mdsrc"),
			html.Style("white-space:pre-wrap"),
			gomponents.Text(n.Text),
		)
		if n.Text == "" {
			text = html.Div(
				html.Class("text-muted fst-italic"),
				gomponents.Text(t("Only its author reads this note.")),
			)
		}

		rows = append(rows, html.Tr(
			html.Td(html.Class("text-center"), html.Style("width:5rem"), what),
			html.Td(
				html.Div(
					html.Class("fw-semibold"),
					gomponents.Text(n.Username),
					gomponents.If(n.Private, html.Span(
						html.Class("badge text-bg-secondary ms-2"),
						html.I(html.Class("fa-solid fa-lock me-1")),
						gomponents.Text(t("private")),
					)),
				),
				text,
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(
							n.CreatedAt.Local().Format("2006-01-02 15:04"),
							edited,
							" · ",
							collectionDisplayName(
								config.GetSettingsPicture(n.MediaGroup),
								n.MediaGroup,
							),
							" · ",
						),
					),
					about,
				),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Button(html.Type("button"), html.Class("btn btn-sm btn-outline-danger"),
					gomponents.Attr("onclick", logger.JoinStrings("phNoteDel('", id, "')")),
					html.I(html.Class("fa-solid fa-trash me-1")), gomponents.Text(t("Delete"))),
			),
		))
	}

	empty := t("No notes yet.")
	if *q != "" {
		empty = t("No notes found.")
	}

	return gomponents.Group([]gomponents.Node{
		photoFeedbackSearch("notes", *q, t("Search the notes and their authors…")),
		photoFeedbackList(rows, empty),
		photoFeedbackPager("notes", *q, page, more),
	})
}

func photoFeedbackVotes() gomponents.Node {
	list := func(title, icon string, down bool) gomponents.Node {
		pics := database.TopVotedPictures(down, new(photoFeedbackTop))
		rows := make([]gomponents.Node, 0, len(pics))

		for picIndex, p := range pics {
			id := strconv.FormatUint(uint64(p.PictureID), 10)
			hidden := database.PicturePublicIsHidden(&p.PictureID)
			name := filepath.Base(p.Location)

			if p.Location == "" {
				name = t("Picture removed")
			}

			rows = append(rows, html.Tr(
				html.Td(html.Class("text-muted"), gomponents.Text(strconv.Itoa(picIndex+1))),
				html.Td(photoFeedbackThumb(p.PictureID)),
				html.Td(
					html.Div(html.Class("text-break"), gomponents.Text(name)),
					html.Div(
						html.Class("small text-muted"),
						html.Span(
							html.Class("me-2 text-nowrap"),
							html.I(html.Class("fa-solid fa-thumbs-up me-1")),
							gomponents.Text(strconv.Itoa(p.Likes)),
						),
						html.Span(
							html.Class("me-2 text-nowrap"),
							html.I(html.Class("fa-solid fa-thumbs-down me-1")),
							gomponents.Text(strconv.Itoa(p.Dislikes)),
						),
						gomponents.If(hidden, gomponents.Text(t("Picture hidden"))),
					),
				),
				html.Td(
					html.Class("text-end text-nowrap"),
					gomponents.If(
						p.Location != "",
						html.Button(
							html.Type("button"),
							html.Class("btn btn-sm btn-outline-secondary"),
							gomponents.Attr(
								"onclick",
								logger.JoinStrings(
									"phHide('",
									id,
									"',",
									strconv.FormatBool(!hidden),
									")",
								),
							),
							html.I(
								html.Class(
									logger.JoinStrings(
										"fa-solid ",
										map[bool]string{true: "fa-eye", false: "fa-eye-slash"}[hidden],
										" me-1",
									),
								),
							),
							gomponents.Text(
								map[bool]string{true: t("Show again"), false: t("Hide picture")}[hidden],
							),
						),
					),
				),
			))
		}

		return html.Div(
			html.Class("col-12 col-xl-6"),
			html.H6(
				html.Class("mb-2"),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2"))),
				gomponents.Text(title),
			),
			photoFeedbackList(rows, t("No votes yet.")),
		)
	}

	return html.Div(html.Class("row g-4"),
		list(t("Most liked"), "fa-thumbs-up", false),
		list(t("Most disliked"), "fa-thumbs-down", true),
	)
}
