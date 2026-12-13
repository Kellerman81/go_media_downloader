package api

import (
	"fmt"
	html2 "html"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// templateConfigInfo maps template field names to their configuration page URLs and types.
type templateConfigInfo struct {
	URL  string // The config page URL
	Type string // The config type for the preview endpoint
}

// getTemplateConfigInfo returns the config URL and type for a template field name.
// Returns empty struct if the field is not a template reference field.
func getTemplateConfigInfo(fieldName string) templateConfigInfo {
	mapping := map[string]templateConfigInfo{
		"TemplatePath":       {URL: "/admin/config/paths", Type: "path"},
		"TemplatePathNzb":    {URL: "/admin/config/paths", Type: "path"},
		"TemplateList":       {URL: "/admin/config/lists", Type: "list"},
		"TemplateQuality":    {URL: "/admin/config/quality", Type: "quality"},
		"TemplateScheduler":  {URL: "/admin/config/scheduler", Type: "scheduler"},
		"TemplateIndexer":    {URL: "/admin/config/indexers", Type: "indexer"},
		"TemplateDownloader": {URL: "/admin/config/downloader", Type: "downloader"},
		"TemplateRegex":      {URL: "/admin/config/regex", Type: "regex"},
		"MapNotification":    {URL: "/admin/config/notifications", Type: "notification"},
	}

	return mapping[fieldName]
}

// isTemplateField returns true if the field name is a template reference field.
// func isTemplateField(fieldName string) bool {
// 	info := getTemplateConfigInfo(fieldName)
// 	return info.URL != ""
// }

// renderConfigPreviewReadonly wraps a config form in a readonly preview container.
// This is used for the modal preview of template configurations.
// Note: The JavaScript to expand collapsed sections is in page_frame.go (expandAllCollapsedSections)
// and runs after the fetch completes, since inline scripts don't execute when inserted via innerHTML.
// CSS disables form inputs while keeping collapse buttons and scrolling interactive.
func renderConfigPreviewReadonly(title string, content gomponents.Node) gomponents.Node {
	return html.Div(
		html.Class("config-preview-readonly"),
		html.Div(
			html.Class("preview-header mb-3 pb-2 border-bottom"),
			html.H5(
				html.Class("text-primary mb-0"),
				html.I(html.Class("fas fa-eye me-2")),
				gomponents.Text(title),
			),
			html.Small(
				html.Class("text-muted"),
				gomponents.Text("Read-only preview - click headers to expand/collapse"),
			),
		),
		html.Div(
			html.Class("preview-content"),
			html.Style("max-height: 60vh; overflow-y: auto;"),
			content,
		),
		// CSS to disable form inputs but keep collapse buttons and scrolling working
		html.StyleEl(
			gomponents.Raw(`
				.config-preview-readonly input,
				.config-preview-readonly select,
				.config-preview-readonly textarea,
				.config-preview-readonly .btn-danger,
				.config-preview-readonly .btn-primary,
				.config-preview-readonly .btn-secondary:not([data-bs-toggle="collapse"]),
				.config-preview-readonly .selectwithpreview button {
					pointer-events: none;
					opacity: 0.7;
				}
				.config-preview-readonly .accordion-button,
				.config-preview-readonly [data-bs-toggle="collapse"] {
					pointer-events: auto;
					cursor: pointer;
				}
			`),
		),
	)
}

// renderEnhancedPageHeader is a page's heading the template's way: the
// title and a muted line below. iconClass is no longer shown.
func renderEnhancedPageHeader(_, title, subtitle string) gomponents.Node {
	return renderPageHeaderActions(title, subtitle)
}

// renderPageHeaderActions is a page's heading with buttons on its right
// (Refresh, ...).
func renderPageHeaderActions(title, subtitle string, actions ...gomponents.Node) gomponents.Node {
	return html.Div(
		html.Class("gmd-page-header d-flex flex-wrap flex-md-nowrap align-items-start gap-2 mb-3"),
		html.Div(
			html.Class("flex-grow-1"),
			html.H1(html.Class("h3 mb-1"), gomponents.Text(title)),
			gomponents.If(
				subtitle != "",
				html.P(html.Class("text-muted mb-0"), gomponents.Text(subtitle)),
			),
		),
		gomponents.Group(actions),
	)
}

// renderHTMXSubmitButton creates a standardized HTMX form submit button.
func renderHTMXSubmitButton(
	buttonText, targetID, endpoint, formID, csrfToken string,
) gomponents.Node {
	return html.Div(
		html.Class("form-group submit-group"),
		html.Button(
			html.Class("btn btn-primary"),
			gomponents.Text(buttonText),
			html.Type("button"),
			hx.Target("#"+targetID),
			hx.Swap("innerHTML"),
			hx.Post(endpoint),
			hx.Headers("{\"X-CSRF-Token\": \""+csrfToken+"\"}"),
			hx.Include("#"+formID),
		),
	)
}

// renderGenericConfigSection creates a standardized config section.
func renderGenericConfigSection[T any](
	configs []T,
	csrfToken string,
	options RenderConfigOptions,
	renderItemFunc func(int, T, string) gomponents.Node,
) gomponents.Node {
	items := getNodeSlice()
	defer putNodeSlice(items)

	for i, cfg := range configs {
		items = append(items, renderItemFunc(i, cfg, csrfToken))
	}

	containerContent := getNodeSlice()
	defer putNodeSlice(containerContent)

	// Add existing items
	containerContent = append(containerContent, items...)

	// Create the complete container
	return html.Div(
		html.Class("config-section-enhanced"),

		renderEnhancedPageHeader("", options.Title, options.Subtitle),
		gomponents.If(options.TypeFilter, renderTypeFilter()),
		options.Extra,
		// Without the filter the script still hides the fields of other entry kinds.
		gomponents.If(!options.TypeFilter, typeFilterScript()),

		html.Form(
			html.Class("config-form"),
			html.Div(
				append([]gomponents.Node{html.ID(options.FormContainer)}, containerContent...)...),
			createAddButton(
				options.AddButtonText,
				"#"+options.FormContainer,
				options.AddEndpoint,
				csrfToken,
			),

			createFormSubmitGroup(
				"Save Configuration",
				"#addalert",
				options.SubmitEndpoint,
				csrfToken,
			),
			html.Div(html.ID("addalert")),
		),
	)
}

// renderConfigSection creates a generic config section with form elements.
func renderConfigSection[T any](
	configList []T,
	csrfToken string,
	options ConfigSectionOptions,
	renderForm func(int, *T) gomponents.Node,
) gomponents.Node {
	elements := make([]gomponents.Node, 0, len(configList))
	for i, cfg := range configList {
		elements = append(elements, renderForm(i, &cfg))
	}

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderPageHeaderActions(options.SectionTitle, options.SectionSubtitle),
		gomponents.If(options.TypeFilter, renderTypeFilter()),
		// Without the filter the script still hides the fields of other entry kinds.
		gomponents.If(!options.TypeFilter, typeFilterScript()),

		html.Form(
			html.Class("config-form"),
			html.Div(
				html.ID(options.ContainerID),
				gomponents.Group(elements),
			),
			createAddButton(
				options.AddButtonText,
				"#"+options.ContainerID,
				options.AddFormPath,
				csrfToken,
			),
			createFormSubmitGroup(
				"Save Configuration",
				"#addalert",
				options.UpdatePath,
				csrfToken,
			),
			html.Div(html.ID("addalert")),
		),
	)
}

// renderConfigEntryHeader keeps the usage badge next to the entry title
// while the chevron follows Bootstrap's expanded state.
func renderConfigEntryHeader(collapseID, icon, title string, badge gomponents.Node) gomponents.Node {
	return html.Button(
		html.Class("card-header accordion-button config-entry-toggle collapsed w-100 border-0 px-3 py-3 fw-semibold"),
		html.Type("button"),
		html.Data("bs-toggle", "collapse"),
		html.Data("bs-target", "#"+collapseID),
		gomponents.Attr("aria-expanded", "false"),
		gomponents.Attr("aria-controls", collapseID),
		html.I(html.Class(icon+" me-2 text-primary"), gomponents.Attr("aria-hidden", "true")),
		gomponents.Text(title),
		badge,
		html.I(html.Class("fa-solid fa-chevron-right config-entry-chevron ms-auto text-muted"),
			gomponents.Attr("aria-hidden", "true")),
	)
}

func renderArrayItemFormWithIndex(
	prefix string,
	i int,
	headerText string,
	cfg any,
	fields []FormFieldDefinition,
) gomponents.Node {
	group := prefix + "_" + strconv.Itoa(i)
	comments := logger.GetFieldComments(cfg)
	displayNames := logger.GetFieldDisplayNames(cfg)
	collapseId := group + "_collapse"

	// Create form groups for all fields
	formGroups := make([]gomponents.Node, 0, len(fields))
	for _, field := range fields {
		formGroups = append(
			formGroups,
			html.Div(fieldTypesAttr(group, field.Name), renderFormGroup(
				group,
				comments,
				displayNames,
				field.Name,
				field.Type,
				field.Value,
				convertSelectOptionsToMap(field.Options),
			)),
		)
	}

	return html.Div(
		html.Class(ClassArrayItem),
		html.Div(
			html.Class(ClassCardHeader+" d-flex justify-content-between align-items-center"),
			html.Style("cursor: pointer;"),
			gomponents.Attr("data-bs-toggle", "collapse"),
			gomponents.Attr("data-bs-target", "#"+collapseId),
			gomponents.Attr("aria-expanded", "true"),
			gomponents.Attr("aria-controls", collapseId),
			gomponents.Text(headerText),
			html.I(
				html.Class("fa-solid fa-chevron-down text-muted"),
				gomponents.Attr("aria-hidden", "true"),
			),
		),
		html.Div(
			html.ID(collapseId),
			html.Class(ClassCollapse),
			html.Div(
				html.Class(ClassCardBody),
				// createRemoveButton(true),
				gomponents.Group(formGroups),
			),
		),
	)
}

func renderArrayItemFormWithNameAndIndex(
	namePrefix string,
	mainname string,
	i int,
	headerText string,
	cfg any,
	fields []FormFieldDefinition,
) gomponents.Node {
	group := namePrefix + "_" + mainname + "_" + strconv.Itoa(i)
	comments := logger.GetFieldComments(cfg)
	displayNames := logger.GetFieldDisplayNames(cfg)
	collapseId := group + "_collapse"

	// Create form groups for all fields
	formGroups := make([]gomponents.Node, 0, len(fields))
	for _, field := range fields {
		formGroups = append(
			formGroups,
			renderFormGroup(
				group,
				comments,
				displayNames,
				field.Name,
				field.Type,
				field.Value,
				convertSelectOptionsToMap(field.Options),
			),
		)
	}

	return html.Div(
		html.Class(ClassArrayItem),
		html.Div(
			html.Class(ClassCardHeader+" d-flex justify-content-between align-items-center"),
			html.Style("cursor: pointer;"),
			gomponents.Attr("data-bs-toggle", "collapse"),
			gomponents.Attr("data-bs-target", "#"+collapseId),
			gomponents.Attr("aria-expanded", "true"),
			gomponents.Attr("aria-controls", collapseId),
			gomponents.Text(headerText+" "+mainname),
			html.I(
				html.Class("fa-solid fa-chevron-down text-muted"),
				gomponents.Attr("aria-hidden", "true"),
			),
		),
		html.Div(
			html.ID(collapseId),
			html.Class(ClassCollapse),
			html.Div(
				html.Class(ClassCardBody),
				// createRemoveButton(true),
				gomponents.Group(formGroups),
			),
		),
	)
}

// renderConfigGroup creates a collapsible group of configuration fields.
func renderConfigGroup(
	title, id string,
	expanded bool,
	fields []FormFieldDefinition,
	group string,
	comments map[string]string,
	displayNames map[string]string,
) gomponents.Node {
	return renderConfigGroupWithParent(
		title,
		id,
		expanded,
		fields,
		group,
		comments,
		displayNames,
		"generalConfigAccordion",
	)
}

// renderConfigGroupWithParent creates a collapsible group with specified parent accordion.
func renderConfigGroupWithParent(
	title, id string,
	expanded bool,
	fields []FormFieldDefinition,
	group string,
	comments map[string]string,
	displayNames map[string]string,
	parentAccordion string,
) gomponents.Node {
	collapseClass := "accordion-collapse collapse"
	if expanded {
		collapseClass += " show"
	}

	return html.Div(
		html.Class("accordion-item"),
		html.H2(
			html.Class("accordion-header"),
			html.ID("heading"+id),
			html.Button(
				html.Class("accordion-button"+map[bool]string{false: " collapsed"}[expanded]),
				html.Type("button"),
				gomponents.Attr("data-bs-toggle", "collapse"),
				gomponents.Attr("data-bs-target", "#collapse"+id),
				gomponents.Attr("aria-expanded", fmt.Sprintf("%t", expanded)),
				gomponents.Attr("aria-controls", "collapse"+id),
				gomponents.Text(title),
				// The type filter rewrites it to "shown of all".
				html.Span(
					html.Class("badge text-bg-secondary ms-2 cfg-count"),
					gomponents.Text(fmt.Sprintf("%d", len(fields))),
				),
			),
		),
		html.Div(
			html.ID("collapse"+id),
			html.Class(collapseClass),
			gomponents.Attr("aria-labelledby", "heading"+id),
			gomponents.Attr("data-bs-parent", "#"+parentAccordion),
			html.Div(
				html.Class("accordion-body"),
				// Use compact grid layout for fields
				renderCompactFormFields(group, comments, displayNames, fields),
			),
		),
	)
}

// renderCompactFormFields creates a more compact grid layout for configuration fields.
func renderCompactFormFields(
	group string,
	comments map[string]string,
	displayNames map[string]string,
	fields []FormFieldDefinition,
) gomponents.Node {
	// One wrapping row of half-width fields: a field hidden for another
	// media type leaves no gap.
	cols := make([]gomponents.Node, 0, len(fields))
	for _, field := range fields {
		cols = append(cols, html.Div(
			html.Class("col-md-6 mb-3"),
			fieldTypesAttr(group, field.Name),
			renderFormGroupAddon(
				group,
				comments,
				displayNames,
				field.Name,
				field.Type,
				field.Value,
				convertSelectOptionsToMap(field.Options),
				field.Addon,
			),
		))
	}

	return html.Div(html.Class("row"), gomponents.Group(cols))
}

// renderAlert creates a dismissible alert with icons using optimized createAlert.
func renderAlert(message string, typev string) string {
	return renderComponentToString(createAlert(message, typev))
}

// renderAlertNode is renderAlert with any content.
func renderAlertNode(content gomponents.Node, typev string) string {
	return renderComponentToString(createAlertWith(content, typev))
}

// jsString returns s as a JavaScript string literal. The result is meant for
// attribute values (onclick etc.), which gomponents HTML-escapes on output.
func jsString(s string) string {
	b := jsonValue(s)
	return string(b)
}

// selectOptionsWithCurrent returns opts plus the current value when it is not
// one of them, so a saved value outside the hard-coded list is shown and
// posted back unchanged instead of the browser submitting the first option.
// An empty current value is not added; call sites where empty is a legal value
// list "" among their options instead.
func selectOptionsWithCurrent(opts []string, value any) []string {
	current, _ := value.(string)
	if current == "" || slices.Contains(opts, current) {
		return slices.Clone(opts)
	}

	return append(slices.Clone(opts), current)
}

// renderLanguageSelect is a dropdown of the ISO 639-1 languages ("German
// (de)", sorted by name) saving the two-letter code. A value that isn't a
// code (an older "de-DE") stays selectable, so saving doesn't drop it.
func renderLanguageSelect(fieldName string, value any) gomponents.Node {
	current, _ := value.(string)

	codes := make([]string, 0, len(config.LanguageNames)+1)
	for code := range config.LanguageNames {
		codes = append(codes, code)
	}

	slices.SortFunc(
		codes,
		func(a, b string) int { return strings.Compare(config.LanguageNames[a], config.LanguageNames[b]) },
	)

	opts := []gomponents.Node{
		html.Option(
			html.Value(""),
			gomponents.If(current == "", html.Selected()),
			gomponents.Text("— not set —"),
		),
	}

	if current != "" && config.LanguageNames[current] == "" {
		opts = append(
			opts,
			html.Option(
				html.Value(current),
				html.Selected(),
				gomponents.Text(current+" (not an ISO 639-1 code)"),
			),
		)
	}

	for _, code := range codes {
		opts = append(
			opts,
			html.Option(html.Value(code), gomponents.If(code == current, html.Selected()),
				gomponents.Text(config.LanguageNames[code]+" ("+code+")")),
		)
	}

	return html.Select(
		html.Class("form-select"),
		html.ID(fieldName),
		html.Name(fieldName),
		gomponents.Group(opts),
	)
}

// arrayPresentMarker renders the hidden marker that tells the parser an array
// widget was on the form even when all of its entries were removed.
func arrayPresentMarker(fieldName string) gomponents.Node {
	return html.Input(
		html.Type("hidden"),
		html.Name(fieldName+arrayPresentSuffix),
		html.Value("1"),
	)
}

func arrayRemoveRowButton() gomponents.Node {
	return html.Button(
		html.Class(ClassBtnDanger),
		html.Type("button"),
		gomponents.Attr("onclick", "if(this.parentElement) this.parentElement.remove()"),
		html.I(html.Class("fa fa-trash")),
	)
}

// arrayAddRowButton renders the "Add Item" button of an array widget. The new
// row's markup travels in the button's own data attribute, so every widget
// instance adds inputs with its own field name (no shared global function).
// rowInputs must already be HTML-escaped where it embeds values.
func arrayAddRowButton(rowInputs string) gomponents.Node {
	return html.Button(
		html.Class(ClassBtnPrimary),
		html.Type("button"),
		html.Data(
			"row-html",
			rowInputs+`<button class="btn btn-danger" type="button" onclick="if(this.parentElement) this.parentElement.remove()"><i class="fa fa-trash"></i></button>`,
		),
		gomponents.Attr(
			"onclick",
			"var r=document.createElement('div');r.className='d-flex mb-2';r.innerHTML=this.dataset.rowHtml;this.parentElement.insertBefore(r,this);",
		),
		gomponents.Text("Add Item"),
	)
}

// renderFormGroup renders a form group with label and input.
func renderFormGroup(
	group string,
	comments map[string]string,
	displayNames map[string]string,
	name, inputType string,
	value any,
	options map[string][]string,
) gomponents.Node {
	return renderFormGroupAddon(group, comments, displayNames, name, inputType, value, options, nil)
}

// renderFormGroupAddon is a config field the template's way: the label
// above, the input (with addon: in an input group with that button), the
// help below. The wrapper's form-group class is what the config search
// looks for.
func renderFormGroupAddon(
	group string,
	comments map[string]string,
	displayNames map[string]string,
	name, inputType string,
	value any,
	options map[string][]string,
	addon gomponents.Node,
) gomponents.Node {
	var input gomponents.Node

	// General: a Test button for the services, the folder browser for
	// upload_dir (config_general_tests.go).
	if group == "general" && addon == nil {
		addon = generalFieldAddon(name)
	}

	if inputType == "folderpath" {
		inputType = "text"
		addon = pathBrowseAddon(group + "_" + name)
	}

	switch inputType {
	case "removebutton":
		return createRemoveButton(false)
	case "custom":
		// Value carries a pre-built gomponents.Node through the generic
		// FormFieldDefinition pipeline (e.g. renderPathCheckControl) instead
		// of a scalar - the caller's col-md-6 wrapper still applies.
		if node, ok := value.(gomponents.Node); ok {
			return node
		}

		return gomponents.Text("")

	case "selectarray":
		values, _ := value.([]string)

		input = html.Div(
			renderChoiceChips(group+"_"+name, choiceOptionsFrom(options, true), values),
			arrayPresentMarker(group+"_"+name),
		)

	case "select", "listselect":
		var optionElements []gomponents.Node

		// An unset value gets its own empty option. Without it the browser
		// preselects the first option, and saving the form writes that value.
		if current, _ := value.(string); current == "" || inputType == "listselect" {
			optionElements = append(
				optionElements,
				html.Option(html.Value(""), gomponents.If(current == "", html.Selected()), gomponents.Text("— not set —")),
			)
		}

		if opts, ok := options["options"]; ok {
			opts2 := sort.StringSlice(selectOptionsWithCurrent(opts, value))
			opts2.Sort()

			for _, opt := range opts2 {
				selected := opt == value.(string)
				if selected {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
						html.Selected(),
					))
				} else {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
					))
				}
			}
		}

		input = html.Select(
			html.Class("form-select"),
			html.ID(group+"_"+name),
			html.Name(group+"_"+name),
			gomponents.If(inputType == "listselect", html.Data("cfg-list-ref", "")),
			gomponents.Group(optionElements),
		)

	case "duration":
		input = renderSchedulerInterval(group+"_"+name, value.(string))

	case "permissions":
		input = renderPermissionInput(group+"_"+name, value.(string))

	case "language":
		input = renderLanguageSelect(group+"_"+name, value)

	case "selectwithpreview":
		// Select with preview link and modal - used for template reference fields
		var optionElements []gomponents.Node

		if opts, ok := options["options"]; ok {
			opts2 := sort.StringSlice(selectOptionsWithCurrent(opts, value))
			opts2.Sort()

			for _, opt := range opts2 {
				selected := opt == value.(string)
				if selected {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
						html.Selected(),
					))
				} else {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
					))
				}
			}
		}

		// Get template config info for the link and preview
		templateInfo := getTemplateConfigInfo(name)
		selectID := group + "_" + name
		previewBtnID := selectID + "_preview_btn"

		// Create the select with preview buttons
		input = html.Div(
			html.Class("input-group"),
			html.Select(
				html.Class("form-select"),
				html.ID(selectID),
				html.Name(selectID),
				gomponents.Group(optionElements),
			),
			// Preview button - opens modal with readonly preview
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-info"),
				html.ID(previewBtnID),
				html.Title("Preview configuration"),
				gomponents.Attr(
					"onclick",
					fmt.Sprintf(
						"showConfigPreview(%s, document.getElementById(%s).value, %s)",
						jsString(templateInfo.Type),
						jsString(selectID),
						jsString(name),
					),
				),
				html.I(html.Class("fas fa-eye")),
			),
			// Link button - opens config page in new tab with hash anchor to auto-expand
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-secondary"),
				html.Title("Open configuration page"),
				gomponents.Attr(
					"onclick",
					fmt.Sprintf(
						"openConfigPage(%s, document.getElementById(%s).value)",
						jsString(templateInfo.URL),
						jsString(selectID),
					),
				),
				html.I(html.Class("fas fa-external-link-alt")),
			),
		)

	case "checkbox":
		var addnode gomponents.Node

		switch val := value.(type) {
		case bool:
			if val {
				addnode = html.Checked()
			}
		}

		// Use createFormField for checkbox with custom checkbox-specific styling
		if addnode != nil {
			input = html.Input(
				html.Class("form-check-input-modern"),
				html.Type("checkbox"),
				html.Role("switch"),
				html.ID(group+"_"+name),
				html.Name(group+"_"+name), addnode,
			)
		} else {
			input = html.Input(
				html.Class("form-check-input-modern"),
				html.Type("checkbox"),
				html.Role("switch"),
				html.ID(group+"_"+name),
				html.Name(group+"_"+name),
			)
		}

	case "textarea":
		// Message templates (also HTML mails) get room for several lines.
		rows := "3"
		if helperToolFor(displayNames[name]) == "notification" {
			rows = "8"
		}

		input = html.Textarea(
			html.Class(ClassFormControl+" font-monospace"),
			html.ID(group+"_"+name),
			html.Name(group+"_"+name),
			html.Rows(rows),
			gomponents.Text(fmt.Sprintf("%v", value)),
		)

	case "text":
		// Options of a text field are suggestions; any text stays allowed.
		if suggestions := options["values"]; len(suggestions) > 0 {
			listID := group + "_" + name + "_suggestions"
			opts := make([]gomponents.Node, 0, len(suggestions))

			for _, v := range suggestions {
				opts = append(opts, html.Option(html.Value(v)))
			}

			input = html.Div(
				createFormField(
					"text",
					group+"_"+name,
					value.(string),
					"",
					[]gomponents.Node{gomponents.Attr("list", listID)},
				),
				html.DataList(html.ID(listID), gomponents.Group(opts)),
			)
		} else {
			input = createFormField("text", group+"_"+name, value.(string), "", nil)
		}

	case "password":
		input = createFormField("password", group+"_"+name, value.(string), "", nil)
	case "number":
		var setvalue string

		switch val := value.(type) {
		case int:
			setvalue = fmt.Sprintf("%d", val)
		case int64:
			setvalue = fmt.Sprintf("%d", val)
		case int32:
			setvalue = fmt.Sprintf("%d", val)
		case int16:
			setvalue = fmt.Sprintf("%d", val)
		case int8:
			setvalue = fmt.Sprintf("%d", val)
		case uint:
			setvalue = fmt.Sprintf("%d", val)
		case uint64:
			setvalue = fmt.Sprintf("%d", val)
		case uint32:
			setvalue = fmt.Sprintf("%d", val)
		case uint16:
			setvalue = fmt.Sprintf("%d", val)
		case uint8:
			setvalue = fmt.Sprintf("%d", val)
		case float64:
			setvalue = strconv.FormatFloat(val, 'f', -1, 64)
		case float32:
			setvalue = strconv.FormatFloat(float64(val), 'f', -1, 32)
		}

		// Whole numbers step by 1, decimals by anything.
		step := "1"
		switch value.(type) {
		case float64, float32:
			step = "any"
		}

		input = createFormField("number", group+"_"+name, setvalue, "", []gomponents.Node{html.Step(step)})

	case "array", "extensionarray":
		fieldName := group + "_" + name
		nodes := []gomponents.Node{
			html.ID(fieldName + "-container"),
			arrayPresentMarker(fieldName),
		}

		toolButton := ""
		if tool := helperToolFor(displayNames[name]); tool != "" {
			toolButton = helperToolRowButton(tool)
		}

		for _, v := range value.([]string) {
			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("text"),
					html.Name(fieldName),
					html.Value(v),
				),
				gomponents.Raw(toolButton),
				arrayRemoveRowButton(),
			))
		}

		nodes = append(nodes, arrayAddRowButton(
			`<input class="form-control me-2" type="text" name="`+html2.EscapeString(
				fieldName,
			)+`">`+toolButton,
		))
		if inputType == "extensionarray" {
			nodes = append(nodes, html.Button(
				html.Type("button"), html.Class("btn btn-sm btn-outline-secondary ms-2"),
				html.Data("extensions", string(jsonValue(options["values"]))),
				gomponents.Attr("onclick", `var box=this.parentElement, add=this.previousElementSibling;
					box.querySelectorAll('input[type="text"]').forEach(function(input){input.parentElement.remove()});
					JSON.parse(this.dataset.extensions).forEach(function(ext){
						add.click(); add.previousElementSibling.querySelector('input').value=ext;
					});`),
				gomponents.Text("Replace with common extensions"),
			))
		}

		nodes = append(nodes, playerWizardButton(name))

		input = html.Div(nodes...)

	case "arrayselectarray", "listselectarray":
		fieldName := group + "_" + name

		// "values" are what is saved, "options" their labels
		// (convertSelectOptionsToMap); without "values" both are the same.
		opts := choiceOptionsFrom(options, false)
		slices.SortFunc(
			opts,
			func(a, b choiceOption) int { return strings.Compare(a.Label, b.Label) },
		)

		var optionString strings.Builder
		listRefAttr := ""
		if inputType == "listselectarray" {
			listRefAttr = ` data-cfg-list-ref=""`
			optionString.WriteString(`<option value=""></option>`)
		}

		for _, opt := range opts {
			optionString.WriteString("<option value=\"")
			optionString.WriteString(html2.EscapeString(opt.Value))
			optionString.WriteString("\">")
			optionString.WriteString(html2.EscapeString(opt.Label))
			optionString.WriteString("</option>")
		}

		nodes := []gomponents.Node{
			html.ID(fieldName + "-container"),
			arrayPresentMarker(fieldName),
		}

		for _, v := range value.([]string) {
			// A saved label (an older form saved those) selects its value,
			// so the next save stores the value again.
			cur := v
			if i := slices.IndexFunc(
				opts,
				func(o choiceOption) bool { return o.Value == v || o.Label == v },
			); i >= 0 {
				cur = opts[i].Value
			}

			optionElements := make([]gomponents.Node, 0, len(opts)+1)
			for _, opt := range opts {
				optionElements = append(optionElements, html.Option(
					html.Value(opt.Value),
					gomponents.Text(opt.Label),
					gomponents.If(opt.Value == cur, html.Selected()),
				))
			}

			if !slices.ContainsFunc(opts, func(o choiceOption) bool { return o.Value == cur }) &&
				cur != "" {
				optionElements = append(
					optionElements,
					html.Option(html.Value(cur), gomponents.Text(cur), html.Selected()),
				)
			}

			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex),
				html.Select(
					html.Class(ClassFormSelect),
					html.Name(fieldName),
					gomponents.If(listRefAttr != "", html.Data("cfg-list-ref", "")),
					gomponents.Group(optionElements),
				),
				arrayRemoveRowButton(),
			))
		}

		input = html.Div(append(nodes, arrayAddRowButton(
			`<select class="form-select me-2" name="`+html2.EscapeString(fieldName)+`"`+listRefAttr+`>`+
				optionString.String()+`</select>`,
		))...)

	case "arrayselect":
		var (
			optionElements []gomponents.Node
			optionString   string
		)

		if opts, ok := options["options"]; ok {
			var values []string

			switch val := value.(type) {
			case []string:
				values = val
			}

			opts2 := sort.StringSlice(opts)
			opts2.Sort()

			for _, opt := range opts2 {
				var selected bool

				switch val := value.(type) {
				case []string:
					selected = slices.Contains(values, opt)
				case string:
					selected = opt == val
				}

				if selected {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
						html.Selected(),
					))

					optionString += "<option value=\"" + opt + "\" selected=\"\">" + opt + "</option>"
				} else {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
					))

					optionString += "<option value=\"" + opt + "\">" + opt + "</option>"
				}
			}
		}

		input = html.Div(
			html.ID(group+"_"+name+"-container"),
			html.Div(
				html.Class(ClassDFlex),
				html.Select(
					html.Class(ClassFormSelect),
					html.Name(group+"_"+name),
					gomponents.Group(optionElements),
				),
			),
		)

	case "arrayint":
		fieldName := group + "_" + name
		nodes := []gomponents.Node{
			html.ID(fieldName + "-container"),
			arrayPresentMarker(fieldName),
		}

		for _, v := range value.([]int) {
			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("number"),
					html.Name(fieldName),
					html.Value(strconv.Itoa(v)),
				),
				arrayRemoveRowButton(),
			))
		}

		input = html.Div(append(nodes, arrayAddRowButton(
			`<input class="form-control me-2" type="number" name="`+html2.EscapeString(
				fieldName,
			)+`">`,
		), playerWizardButton(name))...)

	case "floatmap":
		fieldName := group + "_" + name
		m, _ := value.(map[string]float64)

		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}

		slices.Sort(keys)

		nodes := []gomponents.Node{
			html.ID(fieldName + "-container"),
			arrayPresentMarker(fieldName + "_key"),
		}

		for _, k := range keys {
			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex+" mb-2"),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("text"),
					html.Placeholder("source"),
					html.Name(fieldName+"_key"),
					html.Value(k),
				),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("number"),
					gomponents.Attr("step", "any"),
					html.Placeholder("penalty"),
					html.Name(fieldName+"_value"),
					html.Value(strconv.FormatFloat(m[k], 'f', -1, 64)),
				),
				arrayRemoveRowButton(),
			))
		}

		input = html.Div(append(nodes, arrayAddRowButton(
			`<input class="form-control me-2" type="text" placeholder="source" name="`+
				html2.EscapeString(fieldName+"_key")+
				`"><input class="form-control me-2" type="number" step="any" placeholder="penalty" name="`+
				html2.EscapeString(fieldName+"_value")+`">`,
		))...)

	default:
		input = createFormField(inputType, group+"_"+name, "", "", nil)
	}

	var commentNode gomponents.Node

	if comment := comments[name]; comment != "" {
		commentNode = renderFieldHelp(group+"-"+name, comment)
	}

	// Get the display name from the displayNames map, fallback to fieldNameToUserFriendly
	displayName := displayNames[name]
	if displayName == "" {
		displayName = fieldNameToUserFriendly(name)
	}

	if tool := helperToolFor(
		displayName,
	); tool != "" &&
		(inputType == "text" || inputType == "textarea") {
		input = withHelperTool(tool, group+"_"+name, input)
	}

	if addon != nil {
		input = html.Div(html.Class("input-group"), input, addon)
	}

	if inputType == "checkbox" {
		return html.Div(
			html.Class("form-group mb-3"),
			html.Div(
				html.Class("form-check form-switch"),
				input,
				createFormLabel(group+"_"+name, displayName, true),
			),
			commentNode,
		)
	}

	return html.Div(
		html.Class("form-group mb-3"),
		createFormLabel(group+"_"+name, displayName, false),
		input,
		commentNode,
	)
}

// renderFormFields renders multiple form fields using FormFieldDefinition array.
func renderFormFields(
	group string,
	comments map[string]string,
	displayNames map[string]string,
	fields []FormFieldDefinition,
) []gomponents.Node {
	formGroups := make([]gomponents.Node, 0, len(fields))
	for _, field := range fields {
		formGroups = append(
			formGroups,
			html.Div(fieldTypesAttr(group, field.Name), renderFormGroup(
				group,
				comments,
				displayNames,
				field.Name,
				field.Type,
				field.Value,
				convertSelectOptionsToMap(field.Options),
			)),
		)
	}

	return formGroups
}

// renderComponentToString renders a gomponents Node to a string using pooled string builder.
func renderComponentToString(node gomponents.Node) string {
	sb := getStringBuilder()
	defer putStringBuilder(sb)

	node.Render(sb)

	return sb.String()
}
