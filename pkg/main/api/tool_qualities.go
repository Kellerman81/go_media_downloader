package api

import (
	"cmp"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The Qualities page (Config Helpers → Qualities): the rows of the
// qualities table, which name the resolutions, sources, codecs and audio
// formats found in release and file names. Listed per type, best first,
// edited in a form that checks the entry against a test name, reordered by
// dragging.

// qdTypeLabel is the name of a qualities type.
func qdTypeLabel(typ int) string {
	items := qualityTypes
	for itemIndex := range items {
		t := items[itemIndex]
		if t.value == strconv.Itoa(typ) {
			return t.label
		}
	}

	return logger.JoinStrings("Type ", strconv.Itoa(typ))
}

// qdAll returns the qualities table, by type and then best first.
func qdAll() []database.Qualities {
	return database.StructscanT[database.Qualities](
		false,
		database.Getdatarow[uint](false, "select count() from qualities"),
		"select * from qualities order by type, priority desc, name",
	)
}

func adminPageQualities(c *gin.Context) {
	renderToolPage(c, "Qualities", renderQualitiesPage(getCSRFToken(c)))
}

func renderQualitiesPage(csrf string) gomponents.Node {
	return html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-ranking-star",
			"Qualities",
			"The resolutions, sources, codecs and audio formats the parser recognizes in release and file names, "+
				"and their priority (higher is better). Quality profiles choose from these entries and can reorder them with their reorder rules.",
		),
		html.StyleEl(gomponents.Raw(qpStyles)),
		helperToolScript(),
		renderQualitiesPanel(csrf, &database.Qualities{QualityType: 1}, ""),
		html.Script(gomponents.Raw(qpScript)),
	)
}

// renderQualitiesPanel is the form and the lists; message (HTML) is shown
// above them.
func renderQualitiesPanel(csrf string, edit *database.Qualities, message string) gomponents.Node {
	all := qdAll()

	// One tab per type; the edited entry's type is open (the address's
	// tab wins after a reload).
	tabs := make([]pageTab, 0, len(qualityTypes))
	items := qualityTypes

	for itemIndex := range items {
		t := items[itemIndex]
		typ, _ := strconv.Atoi(t.value)

		var rows []database.Qualities

		for allIndex := range all {
			if all[allIndex].QualityType == typ {
				rows = append(rows, all[allIndex])
			}
		}

		tabs = append(tabs, pageTab{
			id:     logger.JoinStrings("qdTab", t.value),
			label:  t.label,
			active: typ == edit.QualityType,
			badge: html.Span(
				html.Class("badge text-bg-secondary"),
				gomponents.Text(strconv.Itoa(len(rows))),
			),
			body: renderQualitiesTypeCard(csrf, typ, rows),
		})
	}

	return html.Div(
		html.ID("qdPanel"),
		gomponents.If(message != "", gomponents.Raw(message)),
		html.Div(html.ID("qdForm"), renderQualityEntryForm(csrf, edit)),
		renderHorizontalTabs("Quality types", tabs),
	)
}

func renderQualitiesTypeCard(csrf string, typ int, rows []database.Qualities) gomponents.Node {
	items := make([]gomponents.Node, 0, len(rows))
	for rowIndex := range rows {
		q := &rows[rowIndex]

		match := html.Span(
			html.Class("small"),
			gomponents.Text(strings.ReplaceAll(q.Strings, ",", ", ")),
		)
		if q.UseRegex {
			match = html.Div(
				match,
				html.Div(
					rtBadge("bg-info text-dark me-1", "regex"),
					html.Code(html.Class("small"), gomponents.Text(q.Regex)),
				),
			)
		}

		items = append(items, html.Tr(
			html.Class("qp-item"),
			gomponents.Attr("draggable", "true"),
			html.Td(
				html.Class("text-nowrap"),
				html.I(html.Class("fas fa-grip-vertical text-muted me-2")),
				html.Button(html.Type("button"), html.Class("btn btn-sm btn-link p-0 me-1 qp-up"),
					gomponents.Attr("aria-label", "Move up"), gomponents.Text("↑")),
				html.Button(html.Type("button"), html.Class("btn btn-sm btn-link p-0 qp-down"),
					gomponents.Attr("aria-label", "Move down"), gomponents.Text("↓")),
				html.Input(
					html.Type("hidden"),
					html.Name("id"),
					html.Value(strconv.FormatUint(uint64(q.ID), 10)),
				),
			),
			html.Td(html.Class("fw-semibold"), gomponents.Text(q.Name)),
			html.Td(
				html.Class("text-end font-monospace"),
				gomponents.Text(strconv.Itoa(q.Priority)),
			),
			html.Td(match),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-primary"),
					hx.Get(
						logger.JoinStrings(
							"/admin/qualities/form?id=",
							strconv.FormatUint(uint64(q.ID), 10),
						),
					),
					hx.Target("#qdForm"),
					gomponents.Attr(
						"onclick",
						"document.getElementById('qdForm').scrollIntoView({behavior:'smooth'})",
					),
					html.I(html.Class("fa-solid fa-pen me-1")),
					gomponents.Text("Edit"),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger ms-1"),
					hx.Post("/admin/qualities/delete"),
					hx.Vals(
						string(
							jsonValue(
								map[string]string{"id": strconv.FormatUint(uint64(q.ID), 10)},
							),
						),
					),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#qdPanel"),
					hx.Swap("outerHTML"),
					hx.Confirm(
						logger.JoinStrings("Delete the ", qdTypeLabel(
							typ,
						), " entry ", q.Name, "? Files and releases with it are no longer recognized as ", q.Name, "."),
					),
					html.I(html.Class("fa-solid fa-trash")),
				),
			),
		))
	}

	list := html.P(html.Class("text-muted small mb-0"), gomponents.Text("No entries."))

	if len(items) > 0 {
		list = html.Div(
			html.Class("table-responsive"),
			html.Table(
				html.Class("table table-sm align-middle mb-2"),
				html.THead(html.Tr(
					html.Th(html.Style("width:6em")),
					html.Th(gomponents.Text("Name")),
					html.Th(html.Class("text-end"), gomponents.Text("Priority")),
					html.Th(gomponents.Text("Recognized by")),
					html.Th(),
				)),
				html.TBody(gomponents.Attr("data-qp-sortable", ""), gomponents.Group(items)),
			),
		)
	}

	return html.Div(
		html.Class("card border-0 shadow-sm"),
		html.ID(logger.JoinStrings("qdType", strconv.Itoa(typ))),
		html.Div(
			html.Class("card-body qp-list"),
			html.Div(
				html.Class("d-flex align-items-center mb-2"),
				html.H5(
					html.Class("mb-0 me-auto"),
					gomponents.Text(qdTypeLabel(typ)),
					html.Small(
						html.Class("text-muted ms-2"),
						gomponents.Textf("%d entries, best first", len(rows)),
					),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-success me-2"),
					hx.Get(logger.JoinStrings("/admin/qualities/form?type=", strconv.Itoa(typ))),
					hx.Target("#qdForm"),
					gomponents.Attr(
						"onclick",
						"document.getElementById('qdForm').scrollIntoView({behavior:'smooth'})",
					),
					html.I(html.Class("fa-solid fa-plus me-1")),
					gomponents.Text("Add"),
				),
				gomponents.If(len(rows) > 1, html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-primary"),
					html.Title(
						"Saves the order of the list: the entries get this type's priorities from the highest down",
					),
					hx.Post("/admin/qualities/order"),
					hx.Include(logger.JoinStrings("#qdType", strconv.Itoa(typ), " [name=id]")),
					hx.Vals(string(jsonValue(map[string]string{"type": strconv.Itoa(typ)}))),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#qdPanel"),
					hx.Swap("outerHTML"),
					html.I(
						html.Class("fa-solid fa-floppy-disk me-1"),
					),
					gomponents.Text("Save order"),
				)),
			),
			gomponents.If(len(rows) > 1, html.P(
				html.Class("small text-muted"),
				gomponents.Text(
					"Drag the entries (or use ↑ ↓) into the wanted order, best first, then Save order.",
				),
			)),
			list,
		),
	)
}

// renderQualityEntryForm is the form for a new entry (ID 0) or an existing one.
func renderQualityEntryForm(csrf string, q *database.Qualities) gomponents.Node {
	title := "Add an entry"
	if q.ID != 0 {
		title = logger.JoinStrings("Edit ", qdTypeLabel(q.QualityType), " ", q.Name)
	}

	typeOpts := make([]gomponents.Node, 0, len(qualityTypes))
	items := qualityTypes

	for itemIndex := range items {
		t := items[itemIndex]

		typeOpts = append(typeOpts, html.Option(html.Value(t.value), gomponents.Text(t.label),
			gomponents.If(t.value == strconv.Itoa(q.QualityType), html.Selected())))
	}

	sample := ""
	if names := rtSampleNames(); len(names) > 0 {
		sample = names[0]
	}

	field := func(label, help string, input gomponents.Node, col string) gomponents.Node {
		return html.Div(
			html.Class(logger.JoinStrings(col, " mb-3")),
			html.Label(html.Class("form-label fw-semibold"), gomponents.Text(label)),
			input,
			gomponents.If(
				help != "",
				html.Small(html.Class("form-text text-muted d-block"), gomponents.Text(help)),
			),
		)
	}

	return html.Div(
		html.Class("card border-0 shadow-sm mb-4"),
		html.Div(
			html.Class("card-body"),
			html.H5(html.Class("mb-3"), gomponents.Text(title)),
			html.Form(
				html.ID("qdEdit"),
				hx.Post("/admin/qualities/check"),
				hx.Trigger("load, input delay:400ms, change"),
				hx.Target("#qdCheck"),
				hx.Headers(wizardCSRFHeader(csrf)),
				html.Input(
					html.Type("hidden"),
					html.Name("qid"),
					html.Value(strconv.FormatUint(uint64(q.ID), 10)),
				),
				html.Div(
					html.Class("row"),
					field(
						"Type",
						"",
						html.Select(
							html.Class("form-select"),
							html.Name("type"),
							gomponents.Group(typeOpts),
						),
						"col-md-4",
					),
					field(
						"Name",
						"As quality profiles and naming templates use it, e.g. 1080p, webdl, h265, FLAC.",
						html.Input(
							html.Class("form-control"),
							html.Name("name"),
							html.Value(q.Name),
						),
						"col-md-4",
					),
					field(
						"Priority",
						"Higher is better. A release's priority is the sum of its resolution, source, codec and audio.",
						html.Input(
							html.Class("form-control"),
							html.Type("number"),
							html.Name("priority"),
							html.Step("1"),
							html.Value(strconv.Itoa(q.Priority)),
						),
						"col-md-4",
					),
				),
				field(
					"Strings",
					"Comma-separated words that mean this entry, found as whole words in a name, case ignored (e.g. 1080p,1080i,fhd).",
					html.Input(
						html.Class("form-control font-monospace"),
						html.Name("strings"),
						html.Value(q.Strings),
						gomponents.Attr("spellcheck", "false"),
					),
					"",
				),
				html.Div(
					html.Class("row"),
					field(
						"Regex",
						"Go regular expression (RE2), searched in the whole name; start it with (?i) to ignore case. The wand opens the regex tester to build and try it.",
						html.Div(
							html.Class("input-group"),
							html.Input(
								html.Class("form-control font-monospace"),
								html.ID("qdRegex"),
								html.Name("regex"),
								html.Value(q.Regex),
								gomponents.Attr("spellcheck", "false"),
							),
							html.Button(
								html.Type("button"),
								html.Class("btn btn-outline-primary"),
								html.Title("Open the regex tester"),
								gomponents.Attr("aria-label", "Open the regex tester"),
								gomponents.Attr(
									"onclick",
									"openHelperTool('regex', document.getElementById('qdRegex'))",
								),
								html.I(html.Class("fa-solid fa-wand-magic-sparkles")),
							),
						),
						"col-md-8",
					),
					field(
						"Regex group",
						"Capture group whose text counts (0: the whole match).",
						html.Input(
							html.Class("form-control"),
							html.Type("number"),
							html.Min("0"),
							html.Name("regexgroup"),
							html.Value(strconv.Itoa(q.Regexgroup)),
						),
						"col-md-2",
					),
					html.Div(
						html.Class("col-md-2 mb-3 d-flex align-items-end"),
						html.Div(
							html.Class("form-check"),
							html.Input(
								html.Class("form-check-input"),
								html.Type("checkbox"),
								html.ID("qdUseRegex"),
								html.Name("use_regex"),
								html.Value("1"),
								gomponents.If(q.UseRegex, html.Checked()),
							),
							html.Label(
								html.Class("form-check-label"),
								html.For("qdUseRegex"),
								gomponents.Text("Use regex"),
							),
						),
					),
				),
				field(
					"Test name",
					"A release or file name to check the entry with.",
					html.Input(
						html.Class("form-control font-monospace"),
						html.Name("sample"),
						html.Value(sample),
						gomponents.Attr("spellcheck", "false"),
					),
					"",
				),
				html.Div(html.ID("qdCheck"), html.Class("mb-3")),
				html.Div(
					html.Class("d-flex gap-2"),
					html.Button(
						html.Type("button"),
						html.Class("btn btn-success"),
						hx.Post("/admin/qualities/save"),
						hx.Include("#qdEdit"),
						hx.Target("#qdPanel"),
						hx.Swap("outerHTML"),
						html.I(html.Class("fa-solid fa-check me-1")),
						gomponents.If(q.ID == 0, gomponents.Text("Add entry")),
						gomponents.If(q.ID != 0, gomponents.Text("Save entry")),
					),
					gomponents.If(q.ID != 0, html.Button(
						html.Type("button"),
						html.Class("btn btn-outline-secondary"),
						hx.Get(
							logger.JoinStrings(
								"/admin/qualities/form?type=",
								strconv.Itoa(q.QualityType),
							),
						),
						hx.Target("#qdForm"),
						gomponents.Text("Cancel"),
					)),
				),
			),
		),
	)
}

// HandleQualityForm returns the form for ?id= (edit) or ?type= (new).
func HandleQualityForm(c *gin.Context) {
	q := database.Qualities{QualityType: 1}

	if id, _ := strconv.ParseUint(c.Query("id"), 10, 64); id > 0 {
		uid := uint(id)

		rows := database.StructscanT[database.Qualities](
			false,
			1,
			"select * from qualities where id = ?",
			&uid,
		)
		if len(rows) == 0 {
			c.String(http.StatusOK, renderAlert("The entry no longer exists.", "warning"))

			return
		}

		q = rows[0]
	} else if typ, err := strconv.Atoi(c.Query("type")); err == nil && typ > 0 {
		q.QualityType = typ
	}

	c.String(http.StatusOK, renderComponentToString(renderQualityEntryForm(getCSRFToken(c), &q)))
}

// qdPosted reads the form into a qualities row.
func qdPosted(c *gin.Context) database.Qualities {
	id, _ := strconv.ParseUint(c.PostForm("qid"), 10, 64)
	typ, _ := strconv.Atoi(c.PostForm("type"))
	prio, _ := strconv.Atoi(strings.TrimSpace(c.PostForm("priority")))
	group, _ := strconv.Atoi(strings.TrimSpace(c.PostForm("regexgroup")))

	words := strings.Split(c.PostForm("strings"), ",")
	kept := words[:0]

	for wordIndex := range words {
		w := words[wordIndex]
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(kept, w) {
			kept = append(kept, w)
		}
	}

	return database.Qualities{
		ID:          uint(id),
		QualityType: typ,
		Name:        strings.TrimSpace(c.PostForm("name")),
		Priority:    prio,
		Strings:     logger.JoinStringsSep(kept, ","),
		Regex:       strings.TrimSpace(c.PostForm("regex")),
		Regexgroup:  max(group, 0),
		UseRegex:    c.PostForm("use_regex") != "",
	}
}

// qdProblems are the reasons an entry can't be saved (errors) and things
// worth a look (warnings).
func qdProblems(q *database.Qualities, all []database.Qualities) (errs, warns []string) {
	if q.Name == "" {
		errs = append(errs, "The name is empty.")
	}

	if qdTypeLabel(q.QualityType) == logger.JoinStrings("Type ", strconv.Itoa(q.QualityType)) {
		errs = append(errs, "Choose a type.")
	}

	if q.Strings == "" && (!q.UseRegex || q.Regex == "") {
		errs = append(
			errs,
			"Give strings or a regex (with Use regex on), else nothing is recognized as this entry.",
		)
	}

	if q.Regex != "" {
		re, err := regexp.Compile(q.Regex)

		switch {
		case err != nil:
			errs = append(errs, logger.JoinStrings("The regex is invalid: ", err.Error()))
		case q.Regexgroup > re.NumSubexp():
			errs = append(
				errs,
				logger.JoinStrings("The regex has only ", strconv.Itoa(
					re.NumSubexp(),
				), " groups, not ", strconv.Itoa(
					q.Regexgroup,
				), "."),
			)

		case !strings.HasPrefix(q.Regex, "(?i)"):
			warns = append(warns, "The regex doesn't start with (?i), so it is case-sensitive.")
		}

		if !q.UseRegex {
			warns = append(warns, "Use regex is off: the regex is kept but not used.")
		}
	}

	words := strings.Split(strings.ToLower(q.Strings), ",")

	for allIndex := range all {
		o := &all[allIndex]
		if o.ID == q.ID || o.QualityType != q.QualityType {
			continue
		}

		if strings.EqualFold(o.Name, q.Name) {
			errs = append(
				errs,
				logger.JoinStrings(
					qdTypeLabel(q.QualityType),
					" already has an entry ",
					o.Name,
					".",
				),
			)
		}

		if o.Priority == q.Priority {
			warns = append(
				warns,
				logger.JoinStrings(
					o.Name,
					" has the same priority; the parser can't tell them apart in rankings.",
				),
			)
		}

		items := strings.Split(strings.ToLower(o.Strings), ",")
		for itemIndex := range items {
			w := items[itemIndex]
			if w != "" && slices.Contains(words, w) {
				warns = append(
					warns,
					logger.JoinStrings("The string “", w, "” is also one of ", o.Name, "."),
				)
			}
		}
	}

	return errs, warns
}

// HandleQualityCheck checks the form: problems, and how the entry and the
// saved table read the test name.
func HandleQualityCheck(c *gin.Context) {
	q := qdPosted(c)
	errs, warns := qdProblems(&q, qdAll())

	out := make([]gomponents.Node, 0, 8)
	for errIndex := range errs {
		e := errs[errIndex]

		out = append(
			out,
			html.Div(
				html.Class("text-danger small"),
				html.I(html.Class("fa-solid fa-circle-xmark me-1")),
				gomponents.Text(e),
			),
		)
	}

	for warnIndex := range warns {
		w := warns[warnIndex]

		out = append(
			out,
			html.Div(
				html.Class("text-warning-emphasis small"),
				html.I(html.Class("fa-solid fa-triangle-exclamation me-1")),
				gomponents.Text(w),
			),
		)
	}

	if len(errs) == 0 && len(warns) == 0 {
		out = append(
			out,
			html.Div(
				html.Class("text-success small"),
				html.I(html.Class("fa-solid fa-circle-check me-1")),
				gomponents.Text("No problems found."),
			),
		)
	}

	if s := strings.TrimSpace(c.PostForm("sample")); s != "" {
		var found []gomponents.Node

		items := strings.Split(strings.ToLower(q.Strings), ",")
		for itemIndex := range items {
			w := items[itemIndex]
			if start, end := rtWordIndex(s, w); start >= 0 {
				found = append(
					found,
					html.Div(
						rtBadge("bg-primary me-2", logger.JoinStrings("string “", w, "”")),
						rtHighlight(s, start, end),
					),
				)

				break
			}
		}

		if q.Regex != "" {
			if m := rtFind(q.Regex, s, false, q.Regexgroup); m.matched() {
				label := "regex"
				if !q.UseRegex {
					label = logger.JoinStrings(label, " (not used)")
				}

				if m.Value != "" {
					label = logger.JoinStrings(label, " → “", m.Value, "”")
				}

				found = append(
					found,
					html.Div(
						rtBadge("bg-info text-dark me-2", label),
						rtHighlight(s, m.Start, m.End),
					),
				)
			}
		}

		if len(found) == 0 {
			found = append(
				found,
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text("This entry doesn't recognize the test name."),
				),
			)
		}

		out = append(
			out,
			html.Div(
				html.Class("fw-semibold small mt-2"),
				gomponents.Text("This entry in the test name"),
			),
			gomponents.Group(found),
			html.Details(
				html.Class("mt-2"),
				html.Summary(
					html.Class("small"),
					gomponents.Text("What the saved qualities recognize in it"),
				),
				rtQualities(s),
			),
		)
	}

	c.String(
		http.StatusOK,
		renderComponentToString(html.Div(html.Class("border rounded p-2"), gomponents.Group(out))),
	)
}

// qdApply makes a change of the table take effect and answers with the
// panel.
func qdApply(c *gin.Context, edit *database.Qualities, msg string) {
	parser.ReloadQualities()
	c.String(
		http.StatusOK,
		renderComponentToString(
			renderQualitiesPanel(getCSRFToken(c), edit, renderAlert(msg, "success")),
		),
	)
}

// HandleQualitySave adds or updates the posted entry.
func HandleQualitySave(c *gin.Context) {
	q := qdPosted(c)

	if errs, _ := qdProblems(&q, qdAll()); len(errs) > 0 {
		c.String(http.StatusOK, renderComponentToString(renderQualitiesPanel(
			getCSRFToken(c),
			&q,
			renderAlert(
				logger.JoinStrings("Not saved: ", logger.JoinStringsSep(errs, " ")),
				"danger",
			),
		)))

		return
	}

	cols := []string{"type", "name", "regex", "strings", "priority", "use_regex", "regexgroup"}

	var err error

	if q.ID == 0 {
		_, err = database.InsertArray("qualities", cols,
			&q.QualityType, &q.Name, &q.Regex, &q.Strings, &q.Priority, &q.UseRegex, &q.Regexgroup)
	} else {
		_, err = database.UpdateArray(
			"qualities",
			cols,
			"id = ?",
			&q.QualityType,
			&q.Name,
			&q.Regex,
			&q.Strings,
			&q.Priority,
			&q.UseRegex,
			&q.Regexgroup,
			&q.ID,
		)
	}

	if err != nil {
		logger.Logtype("error", 0).Err(err).Str("name", q.Name).Msg("Qualities: save failed")
		c.String(http.StatusOK, renderComponentToString(renderQualitiesPanel(getCSRFToken(c), &q,
			renderAlert(logger.JoinStrings("Not saved: ", err.Error()), "danger"))))

		return
	}

	verb := "updated"
	if q.ID == 0 {
		verb = "added"
	}

	qdApply(
		c,
		&database.Qualities{QualityType: q.QualityType},
		logger.JoinStrings(qdTypeLabel(q.QualityType), " ", q.Name, " ", verb, "."),
	)
}

// HandleQualityDelete deletes an entry.
func HandleQualityDelete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64)
	uid := uint(id)

	name := database.Getdatarow[string](false, "select name from qualities where id = ?", &uid)
	typ := cmp.Or(
		database.Getdatarow[int](false, "select type from qualities where id = ?", &uid),
		1,
	)

	if _, err := database.DeleteRow("qualities", "id = ?", &uid); err != nil || name == "" {
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderQualitiesPanel(getCSRFToken(c), &database.Qualities{QualityType: typ},
					renderAlert("Not deleted: the entry no longer exists.", "warning")),
			),
		)

		return
	}

	qdApply(c, &database.Qualities{QualityType: typ}, logger.JoinStrings(name, " deleted."))
}

// qdOrderPriorities gives the entries in their new order (best first) the
// type's priorities from the highest down, kept strictly falling.
func qdOrderPriorities(current []int) []int {
	out := slices.Clone(current)
	slices.SortFunc(out, func(a, b int) int { return cmp.Compare(b, a) })

	for iteration := len(out) - 2; iteration >= 0; iteration-- {
		if out[iteration] <= out[iteration+1] {
			out[iteration] = out[iteration+1] + 1
		}
	}

	return out
}

// HandleQualityOrder saves the dragged order of one type.
func HandleQualityOrder(c *gin.Context) {
	typ, _ := strconv.Atoi(c.PostForm("type"))

	byID := make(map[uint]*database.Qualities)

	all := qdAll()
	for allIndex := range all {
		if all[allIndex].QualityType == typ {
			byID[all[allIndex].ID] = &all[allIndex]
		}
	}

	ids := c.PostFormArray("id")
	order := make([]*database.Qualities, 0, len(ids))
	prios := make([]int, 0, len(ids))

	for idIndex := range ids {
		s := ids[idIndex]
		id, _ := strconv.ParseUint(s, 10, 64)

		if q := byID[uint(id)]; q != nil {
			order = append(order, q)
			prios = append(prios, q.Priority)
		}
	}

	if len(order) != len(byID) {
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderQualitiesPanel(getCSRFToken(c), &database.Qualities{QualityType: typ},
					renderAlert("Not saved: the list changed meanwhile, try again.", "warning")),
			),
		)

		return
	}

	changed := 0

	for elementIndex, p := range qdOrderPriorities(prios) {
		if order[elementIndex].Priority == p {
			continue
		}

		if _, err := database.UpdateArray(
			"qualities",
			[]string{"priority"},
			"id = ?",
			&p,
			&order[elementIndex].ID,
		); err != nil {
			logger.Logtype("error", 0).
				Err(err).
				Str("name", order[elementIndex].Name).
				Msg("Qualities: order failed")

			continue
		}

		changed++
	}

	qdApply(
		c,
		&database.Qualities{QualityType: typ},
		logger.JoinStrings(
			"Order of ",
			qdTypeLabel(typ),
			" saved (",
			strconv.Itoa(changed),
			" priorities changed).",
		),
	)
}
