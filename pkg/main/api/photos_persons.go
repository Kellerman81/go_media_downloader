package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The persons the AI grouped faces into: admins name them on
// /photos/persons; a name tags the person's pictures (and merges the
// group into another one of that name).

// photoContentLabels are the content tags (photos.ContentLabels keys) in
// the page language.
var photoContentLabels = map[string]string{
	"beach": t(
		"Beach",
	),
	"mountains": t("Mountains"),
	"lake":      t("Lake"),
	"sea":       t("Sea"),
	"river":     t("River"),
	"forest":    t("Forest"),
	"snow": t(
		"Snow",
	),
	"sunset":   t("Sunset"),
	"sky":      t("Sky"),
	"city":     t("City"),
	"street":   t("Street"),
	"building": t("Building"),
	"church": t(
		"Church",
	),
	"castle":    t("Castle"),
	"bridge":    t("Bridge"),
	"night":     t("Night"),
	"fireworks": t("Fireworks"),
	"garden": t(
		"Garden",
	),
	"flowers": t("Flowers"),
	"tree":    t("Tree"),
	"field":   t("Field"),
	"desert":  t("Desert"),
	"waterfall": t(
		"Waterfall",
	),
	"dog":     t("Dog"),
	"cat":     t("Cat"),
	"horse":   t("Horse"),
	"bird":    t("Bird"),
	"animals": t("Animals"),
	"car": t(
		"Car",
	),
	"bicycle":    t("Bicycle"),
	"motorcycle": t("Motorcycle"),
	"train":      t("Train"),
	"airplane":   t("Airplane"),
	"boat": t(
		"Boat",
	),
	"food":    t("Food"),
	"cake":    t("Cake"),
	"drinks":  t("Drinks"),
	"party":   t("Party"),
	"wedding": t("Wedding"),
	"birthday": t(
		"Birthday",
	),
	"christmas": t("Christmas"),
	"baby":      t("Baby"),
	"children":  t("Children"),
	"group":     t("Group of people"),
	"portrait": t(
		"Portrait",
	),
	"selfie":     t("Selfie"),
	"sports":     t("Sports"),
	"pool":       t("Swimming pool"),
	"playground": t("Playground"),
	"concert": t(
		"Concert",
	),
	"museum":  t("Museum"),
	"kitchen": t("Kitchen"),
	"room":    t("Living room"),
	"office":  t("Office"),
	"document": t(
		"Document",
	),
	"screenshot": t("Screenshot"),
	"map":        t("Map"),
	"drawing":    t("Drawing"),
	"text":       t("Text"),
}

// contentLabel is a content tag as shown.
func contentLabel(key string) string {
	if l, ok := photoContentLabels[key]; ok {
		return l
	}

	return key
}

// PhotoPersonsPage lists the face groups to name (/photos/persons).
func PhotoPersonsPage(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.Redirect(http.StatusFound, "/photos")

		return
	}

	var cards []gomponents.Node

	items := database.PicturePersons()
	for itemIndex := range items {
		p := items[itemIndex]
		// Single faces are mostly strangers in the background.
		if p.Faces < 2 && p.Name == "" || p.FaceID == 0 {
			continue
		}

		id := strconv.FormatUint(uint64(p.ID), 10)

		cards = append(cards, html.Div(
			html.Class("ph-person card border-0 shadow-sm"),
			html.Img(
				html.Src(
					logger.JoinStrings("/photos/face/", strconv.FormatUint(uint64(p.FaceID), 10)),
				),
				html.Alt(""),
				html.Class("card-img-top"),
				gomponents.Attr("loading", "lazy"),
			),
			html.Div(
				html.Class("card-body p-2"),
				html.Div(
					html.Class("small text-muted mb-1"),
					gomponents.Text(tf("%d pictures", p.Faces)),
				),
				html.Form(
					html.Class("d-flex gap-1"),
					gomponents.Attr("onsubmit", "return phNamePerson(this)"),
					html.Input(html.Type("hidden"), html.Name("id"), html.Value(id)),
					html.Input(
						html.Class("form-control form-control-sm"),
						html.Name("name"),
						html.Value(p.Name),
						html.Placeholder(t("Name")),
						gomponents.Attr(
							"list",
							"phPersonNames",
						),
						gomponents.Attr("aria-label", t("Name")),
					),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-sm btn-primary"),
						html.Title(t("Save")),
						html.I(html.Class("fa-solid fa-check")),
					),
				),
				gomponents.If(
					p.Name != "",
					html.A(
						html.Class("small"),
						html.Href(logger.JoinStrings("/photos?person=", p.Name)),
						gomponents.Text(t("Show pictures")),
					),
				),
			),
		))
	}

	names := make([]gomponents.Node, 0)
	values := database.PicturePersons()

	for valueIndex := range values {
		p := values[valueIndex]
		if p.Name != "" {
			names = append(names, html.Option(html.Value(p.Name)))
		}
	}

	content := html.P(
		html.Class("text-muted"),
		gomponents.Text(
			t(
				"No faces found yet. They are found when photo_ai_url is set (General configuration) and the pictures were scanned.",
			),
		),
	)

	if len(cards) > 0 {
		content = html.Div(html.Class("ph-persons"), gomponents.Group(cards))
	}

	renderPageIn(c, t("Persons"), false, html.Div(
		html.Class("config-section-enhanced"),
		html.StyleEl(
			gomponents.Raw(
				photosCSS+`.ph-persons{display:grid;grid-template-columns:repeat(auto-fill,minmax(160px,1fr));gap:.75rem}
.ph-person img{aspect-ratio:1;object-fit:cover}`,
			),
		),
		renderEnhancedPageHeader(
			"fa-solid fa-user-group",
			t("Persons"),
			t(
				"Faces the AI found, grouped by who they look like. Name a group to tag its pictures; the same name for two groups joins them.",
			),
		),
		photosBackLink(),
		html.DataList(html.ID("phPersonNames"), gomponents.Group(names)),
		renderPhotoAIStatus(getCSRFToken(c), ""),
		content,
		html.Script(
			gomponents.Raw(logger.JoinStrings("var phCsrf = ", jsString(getCSRFToken(c)), ";\n"+`
function phNamePerson(f) {
	var body = new URLSearchParams(new FormData(f));
	body.append('csrf_token', phCsrf);
	fetch('/photos/person', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': phCsrf } })
		.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
		.then(function (d) { if (d.merged) { location.reload(); } else if (typeof showToaster === 'function') { showToaster('success', _t('Saved')); } })
		.catch(function (e) { alert(e.message); });
	return false;
}`)),
		),
	))
}

// HandlePhotoFace sends the picture of a face (/photos/face/:id).
func HandlePhotoFace(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	f, err := database.GetPictureFace(new(uint(id)))
	if err != nil || f == nil || f.ID == 0 {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	path, err := photos.FaceImage(c.Request.Context(), f)
	if err != nil {
		c.Data(http.StatusOK, "image/svg+xml", []byte(coverPlaceholder))

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(path)
}

// HandlePhotoPersonName names a person (/photos/person: id, name).
func HandlePhotoPersonName(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	name := strings.TrimSpace(c.PostForm("name"))

	if err != nil || !accessOf(c).Admin() || len(name) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown person")})

		return
	}

	kept := database.NamePicturePerson(new(uint(id)), &name)
	c.JSON(http.StatusOK, gin.H{"ok": true, "merged": kept != uint(id)})
}

// HandlePhotoFaceName names a face of the info panel
// (/photos/facename: id, name): an unknown face names its person,
// all faces that look alike; a named one moves alone to the person of the
// name, or to a new unknown person for an empty name.
func HandlePhotoFaceName(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	name := strings.TrimSpace(c.PostForm("name"))

	if err != nil || !accessOf(c).Admin() || len(name) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown person")})

		return
	}

	f, err := database.GetPictureFace(new(uint(id)))
	if err != nil || f == nil || f.ID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown person")})

		return
	}

	var current string

	database.GetdatarowArgs("select name from picture_persons where id = ?", &f.PersonID, &current)

	switch {
	case current == "" && name != "" && f.PersonID > 0:
		database.NamePicturePerson(&f.PersonID, &name)
	default:
		err := photos.MoveFace(&f.ID, &name)
		if err == nil {
			break
		}

		msg := err.Error()
		if errors.Is(err, photos.ErrAnalyzing) {
			msg = t("The picture analysis is running; try again when it is done.")
		}

		c.JSON(http.StatusConflict, gin.H{"error": msg})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// photoAIEnabled: an AI service is configured.
func photoAIEnabled() bool {
	g := config.GetSettingsGeneral()
	return g != nil && g.PhotoAIURL != ""
}

// renderPhotoAIStatus is how far the AI analysis is, with a button to start
// it; while it runs the box reloads itself.
func renderPhotoAIStatus(csrf, note string) gomponents.Node {
	st := database.GetPictureAIStats()
	running, doneRun, lastErr := photos.AIStatus()

	pct := 0
	if st.Total > 0 {
		pct = st.Done * 100 / st.Total
	}

	state := html.Span(
		html.Class("text-muted"),
		gomponents.Text(t("The analysis runs after each photo scan, and here on request.")),
	)
	if running {
		state = html.Span(
			html.Class("text-primary"),
			html.Span(html.Class("spinner-border spinner-border-sm me-1")),
			gomponents.Text(tf("Analyzing: %d pictures done in this run", doneRun)),
		)
	}

	return html.Div(
		html.ID("phAI"),
		html.Class("card border-0 shadow-sm mb-3"),
		gomponents.If(
			running,
			gomponents.Group(
				[]gomponents.Node{
					hx.Get("/photos/ai"),
					hx.Trigger("every 5s"),
					hx.Swap("outerHTML"),
				},
			),
		),
		html.Div(
			html.Class("card-body"),
			html.Div(
				html.Class("d-flex flex-wrap align-items-center gap-2 mb-2"),
				html.Strong(
					html.I(html.Class("fa-solid fa-wand-magic-sparkles me-1")),
					gomponents.Text(t("AI analysis")),
				),
				html.Span(
					html.Class("text-muted small"),
					gomponents.Text(tf("%d of %d pictures analyzed", st.Done, st.Total)),
				),
				html.Span(html.Class("flex-grow-1")),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-primary"),
					gomponents.If(running, html.Disabled()),
					hx.Post(
						"/photos/ai",
					),
					hx.Target("#phAI"),
					hx.Swap("outerHTML"),
					hx.Headers(wizardCSRFHeader(csrf)),
					html.I(
						html.Class("fa-solid fa-play me-1"),
					),
					gomponents.Text(t("Analyze now")),
				),
			),
			html.Div(
				html.Class("progress mb-2"),
				html.Style("height:.6rem"),
				gomponents.Attr("role", "progressbar"),
				gomponents.Attr(
					"aria-valuenow",
					strconv.Itoa(pct),
				),
				gomponents.Attr("aria-valuemin", "0"),
				gomponents.Attr("aria-valuemax", "100"),
				html.Div(
					html.Class("progress-bar"),
					html.Style(logger.JoinStrings("width:", strconv.Itoa(pct), "%")),
				),
			),
			html.Div(
				html.Class("small d-flex flex-wrap gap-3"),
				html.Span(gomponents.Text(tf("%d open", st.Open()))),
				gomponents.If(
					st.Failed > 0,
					html.Span(
						html.Class("text-warning"),
						gomponents.Text(tf("%d failed (tried again at the next start)", st.Failed)),
					),
				),
				html.Span(gomponents.Text(tf("%d faces, %d persons", st.Faces, st.Persons))),
				state,
			),
			gomponents.If(
				lastErr != "" && !running,
				html.Div(
					html.Class("small text-danger mt-1"),
					gomponents.Text(tf("Last run stopped: %s", lastErr)),
				),
			),
			gomponents.If(note != "", html.Div(html.Class("small mt-1"), gomponents.Text(note))),
		),
	)
}

// HandlePhotoAI shows the AI analysis state (GET /photos/ai) or
// starts the analysis as a job (POST), admins only.
func HandlePhotoAI(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	note := ""

	if c.Request.Method == http.MethodPost {
		running, _, _ := photos.AIStatus()

		switch {
		case !photoAIEnabled():
			note = t("No AI service is set (photo_ai_url in the General configuration).")
		case running:
			note = t("The analysis is already running.")
		default:
			if err := worker.Dispatch("Analyze Photos", func(_ uint32, ctx context.Context) error {
				photos.AnalyzeAll(ctx)

				return nil
			}, worker.QueueData); err != nil {
				note = err.Error()
			} else {
				note = t("The analysis was started; it shows under Jobs as Analyze Photos.")
			}
		}
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderPhotoAIStatus(getCSRFToken(c), note).Render(c.Writer)
}

// photosBackLink leads from a Photos admin page back to the library.
func photosBackLink() gomponents.Node {
	return html.A(
		html.Class("btn btn-sm btn-outline-secondary mb-3"),
		html.Href("/photos"),
		html.I(html.Class("fa-solid fa-arrow-left me-1")),
		gomponents.Text(t("Photos")),
	)
}
