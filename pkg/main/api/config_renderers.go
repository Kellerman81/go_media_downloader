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
			hx.Target(logger.JoinStrings("#", targetID)),
			hx.Swap("innerHTML"),
			hx.Post(endpoint),
			hx.Headers(logger.JoinStrings("{\"X-CSRF-Token\": \"", csrfToken, "\"}")),
			hx.Include(logger.JoinStrings("#", formID)),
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
	itemsBuf := getNodeSlice()
	defer putNodeSlice(itemsBuf)

	for configIndex, cfg := range configs {
		*itemsBuf = append(*itemsBuf, renderItemFunc(configIndex, cfg, csrfToken))
	}

	// The append below copies the nodes, so the pooled slice is free again
	// once this returns.
	containerContent := *itemsBuf

	// Create the complete container
	return html.Div(
		html.Class("config-section-enhanced"),

		renderEnhancedPageHeader("", options.Title, options.Subtitle),
		gomponents.If(options.TypeFilter, renderTypeFilter()),
		options.Extra,
		// Without the filter the script still hides the fields of other entry kinds.
		gomponents.If(!options.TypeFilter, typeFilterScript()),
		keyPageScript(),

		html.Form(
			html.Class("config-form"),
			html.Div(
				append([]gomponents.Node{html.ID(options.FormContainer)}, containerContent...)...),
			createAddButton(
				options.AddButtonText,
				logger.JoinStrings("#", options.FormContainer),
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
	for configListIndex, cfg := range configList {
		elements = append(elements, renderForm(configListIndex, &cfg))
	}

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderPageHeaderActions(options.SectionTitle, options.SectionSubtitle),
		gomponents.If(options.TypeFilter, renderTypeFilter()),
		// Without the filter the script still hides the fields of other entry kinds.
		gomponents.If(!options.TypeFilter, typeFilterScript()),
		keyPageScript(),

		html.Form(
			html.Class("config-form"),
			html.Div(
				html.ID(options.ContainerID),
				gomponents.Group(elements),
			),
			createAddButton(
				options.AddButtonText,
				logger.JoinStrings("#", options.ContainerID),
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
// configEntryState is the badge of a switched-off config entry ("" on):
// downloaders, indexers, lists, a media group's lists, backup targets and
// exports have enabled; a media group's list and a quality's indexer are
// off too when the template they use is.
func configEntryState(cfg any) string {
	switch c := cfg.(type) {
	case *config.DownloaderConfig:
		return map[bool]string{true: "", false: "disabled"}[c.Enabled]
	case *config.IndexersConfig:
		return map[bool]string{true: "", false: "disabled"}[c.Enabled]
	case *config.ListsConfig:
		return map[bool]string{true: "", false: "disabled"}[c.Enabled]
	case *config.MediaListsConfig:
		if !c.Enabled {
			return "disabled"
		}

		if l := config.GetSettingsList(c.TemplateList); l != nil && !l.Enabled {
			return "list disabled"
		}

	case *config.QualityIndexerConfig:
		if i := config.GetSettingsIndexer(c.TemplateIndexer); i != nil && !i.Enabled {
			return "indexer disabled"
		}

		if d := config.GetSettingsDownloader(c.TemplateDownloader); d != nil && !d.Enabled {
			return "downloader disabled"
		}

	case *config.BackupTargetConfig:
		return map[bool]string{true: "", false: "disabled"}[c.Enabled]
	case *config.ExportConfig:
		if c.Enabled {
			return ""
		}

		// A playlist for the accounts is still offered to them.
		if c.ForAccounts && (c.Target == "m3u" || c.Target == "pls") {
			return "accounts only"
		}

		return "disabled"
	}

	return ""
}

// configStateBadge marks a switched-off entry in its header.
func configStateBadge(cfg any) gomponents.Node {
	state := configEntryState(cfg)
	if state == "" {
		return nil
	}

	title := "Switched off (enabled is off): not used"

	switch state {
	case "accounts only":
		title = "Not run (enabled is off), but offered to the accounts"
	case "list disabled", "indexer disabled", "downloader disabled":
		title = "The template it uses is switched off, so this entry isn't used"
	}

	return html.Span(
		html.Class("badge text-bg-secondary ms-2 config-entry-state"),
		html.Title(title),
		html.I(html.Class("fa-solid fa-power-off me-1"), gomponents.Attr("aria-hidden", "true")),
		gomponents.Text(state),
	)
}

// configEntryTitle is the header of a nested entry: its kind and what it
// is (its name, else the template it uses, else a summary of its values).
func configEntryTitle(kind, name string) gomponents.Node {
	if name == "" {
		return gomponents.Text(kind)
	}

	return gomponents.Group([]gomponents.Node{
		html.Span(html.Class("text-muted fw-normal me-2"), gomponents.Text(kind)),
		html.Span(html.Class("fw-semibold"), gomponents.Text(name)),
	})
}

func renderConfigEntryHeader(
	collapseID, icon, title string,
	badge gomponents.Node,
) gomponents.Node {
	return html.Button(
		html.Class(
			"card-header accordion-button config-entry-toggle collapsed w-100 border-0 px-3 py-3 fw-semibold",
		),
		html.Type("button"),
		html.Data("bs-toggle", "collapse"),
		html.Data("bs-target", logger.JoinStrings("#", collapseID)),
		gomponents.Attr("aria-expanded", "false"),
		gomponents.Attr("aria-controls", collapseID),
		html.I(
			html.Class(logger.JoinStrings(icon, " me-2 text-primary")),
			gomponents.Attr("aria-hidden", "true"),
		),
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
	entryName string,
	cfg any,
	fields []FormFieldDefinition,
) gomponents.Node {
	group := logger.JoinStrings(prefix, "_", strconv.Itoa(i))
	comments := logger.GetFieldComments(cfg)
	displayNames := logger.GetFieldDisplayNames(cfg)
	collapseId := logger.JoinStrings(group, "_collapse")

	// Create form groups for all fields
	formGroups := make([]gomponents.Node, 0, len(fields))
	for fieldIndex := range fields {
		field := fields[fieldIndex]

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
			gomponents.Attr("data-bs-target", logger.JoinStrings("#", collapseId)),
			gomponents.Attr("aria-expanded", "true"),
			gomponents.Attr("aria-controls", collapseId),
			html.Span(
				html.Class("me-auto"),
				configEntryTitle(headerText, entryName),
				configStateBadge(cfg),
			),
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
	entryName string,
	cfg any,
	fields []FormFieldDefinition,
) gomponents.Node {
	group := logger.JoinStrings(namePrefix, "_", mainname, "_", strconv.Itoa(i))
	comments := logger.GetFieldComments(cfg)
	displayNames := logger.GetFieldDisplayNames(cfg)
	collapseId := logger.JoinStrings(group, "_collapse")

	// Create form groups for all fields
	formGroups := make([]gomponents.Node, 0, len(fields))
	for fieldIndex := range fields {
		field := fields[fieldIndex]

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
			gomponents.Attr("data-bs-target", logger.JoinStrings("#", collapseId)),
			gomponents.Attr("aria-expanded", "true"),
			gomponents.Attr("aria-controls", collapseId),
			html.Span(
				html.Class("me-auto"),
				configEntryTitle(headerText, entryName),
				configStateBadge(cfg),
			),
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
		collapseClass = logger.JoinStrings(collapseClass, " show")
	}

	return html.Div(
		html.Class("accordion-item"),
		html.H2(
			html.Class("accordion-header"),
			html.ID(logger.JoinStrings("heading", id)),
			html.Button(
				html.Class(
					logger.JoinStrings(
						"accordion-button",
						map[bool]string{false: " collapsed"}[expanded],
					),
				),
				html.Type("button"),
				gomponents.Attr("data-bs-toggle", "collapse"),
				gomponents.Attr("data-bs-target", logger.JoinStrings("#collapse", id)),
				gomponents.Attr("aria-expanded", strconv.FormatBool(expanded)),
				gomponents.Attr("aria-controls", logger.JoinStrings("collapse", id)),
				gomponents.Text(title),
				// The type filter rewrites it to "shown of all".
				html.Span(
					html.Class("badge text-bg-secondary ms-2 cfg-count"),
					gomponents.Text(strconv.Itoa(len(fields))),
				),
			),
		),
		html.Div(
			html.ID(logger.JoinStrings("collapse", id)),
			html.Class(collapseClass),
			gomponents.Attr("aria-labelledby", logger.JoinStrings("heading", id)),
			gomponents.Attr("data-bs-parent", logger.JoinStrings("#", parentAccordion)),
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
	for fieldIndex := range fields {
		field := fields[fieldIndex]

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
			field.Note,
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
				gomponents.Text(logger.JoinStrings(current, " (not an ISO 639-1 code)")),
			),
		)
	}

	for codeIndex := range codes {
		code := codes[codeIndex]

		opts = append(
			opts,
			html.Option(html.Value(code), gomponents.If(code == current, html.Selected()),
				gomponents.Text(logger.JoinStrings(config.LanguageNames[code], " (", code, ")"))),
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
		html.Name(logger.JoinStrings(fieldName, arrayPresentSuffix)),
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
			logger.JoinStrings(
				rowInputs,
				`<button class="btn btn-danger" type="button" onclick="if(this.parentElement) this.parentElement.remove()"><i class="fa fa-trash"></i></button>`,
			),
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

	addon = withKeyPage(addon, group, name)

	if inputType == "folderpath" {
		inputType = "text"
		addon = pathBrowseAddon(logger.JoinStrings(group, "_", name))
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
			renderChoiceChips(
				logger.JoinStrings(group, "_", name),
				choiceOptionsFrom(options, true),
				values,
			),
			arrayPresentMarker(logger.JoinStrings(group, "_", name)),
		)

	case "select", "listselect":
		var optionElements []gomponents.Node

		// An unset value gets its own empty option. Without it the browser
		// preselects the first option, and saving the form writes that value.
		if current, _ := value.(string); current == "" || inputType == "listselect" {
			optionElements = append(
				optionElements,
				html.Option(
					html.Value(""),
					gomponents.If(current == "", html.Selected()),
					gomponents.Text("— not set —"),
				),
			)
		}

		if opts, ok := options["options"]; ok {
			opts2 := sort.StringSlice(selectOptionsWithCurrent(opts, value))
			opts2.Sort()

			for optionIndex := range opts2 {
				opt := opts2[optionIndex]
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
			html.ID(logger.JoinStrings(group, "_", name)),
			html.Name(logger.JoinStrings(group, "_", name)),
			gomponents.If(inputType == "listselect", html.Data("cfg-list-ref", "")),
			gomponents.Group(optionElements),
		)

	case "duration":
		input = renderSchedulerInterval(logger.JoinStrings(group, "_", name), value.(string))

	case "permissions":
		input = renderPermissionInput(logger.JoinStrings(group, "_", name), value.(string))

	case "language":
		input = renderLanguageSelect(logger.JoinStrings(group, "_", name), value)

	case "selectwithpreview":
		// Select with preview link and modal - used for template reference fields
		var optionElements []gomponents.Node

		if opts, ok := options["options"]; ok {
			opts2 := sort.StringSlice(selectOptionsWithCurrent(opts, value))
			opts2.Sort()

			for opts2Index := range opts2 {
				opt := opts2[opts2Index]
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
		selectID := logger.JoinStrings(group, "_", name)
		previewBtnID := logger.JoinStrings(selectID, "_preview_btn")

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

		if val, ok := value.(bool); ok && val {
			addnode = html.Checked()
		}

		// Use createFormField for checkbox with custom checkbox-specific styling
		if addnode != nil {
			input = html.Input(
				html.Class("form-check-input-modern"),
				html.Type("checkbox"),
				html.Role("switch"),
				html.ID(logger.JoinStrings(group, "_", name)),
				html.Name(logger.JoinStrings(group, "_", name)), addnode,
			)
		} else {
			input = html.Input(
				html.Class("form-check-input-modern"),
				html.Type("checkbox"),
				html.Role("switch"),
				html.ID(logger.JoinStrings(group, "_", name)),
				html.Name(logger.JoinStrings(group, "_", name)),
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
			html.ID(logger.JoinStrings(group, "_", name)),
			html.Name(logger.JoinStrings(group, "_", name)),
			html.Rows(rows),
			gomponents.Text(fmt.Sprintf("%v", value)),
		)

	case "text":
		// Options of a text field are suggestions; any text stays allowed.
		if suggestions := options["values"]; len(suggestions) > 0 {
			listID := logger.JoinStrings(group, "_", name, "_suggestions")
			opts := make([]gomponents.Node, 0, len(suggestions))

			for suggestionIndex := range suggestions {
				v := suggestions[suggestionIndex]

				opts = append(opts, html.Option(html.Value(v)))
			}

			input = html.Div(
				createFormField(
					"text",
					logger.JoinStrings(group, "_", name),
					value.(string),
					"",
					[]gomponents.Node{gomponents.Attr("list", listID)},
				),
				html.DataList(html.ID(listID), gomponents.Group(opts)),
			)
		} else {
			input = createFormField(
				"text",
				logger.JoinStrings(group, "_", name),
				value.(string),
				"",
				nil,
			)
		}

	case "password":
		input = createFormField(
			"password",
			logger.JoinStrings(group, "_", name),
			value.(string),
			"",
			nil,
		)

	case "number":
		var setvalue string

		switch val := value.(type) {
		case int:
			setvalue = strconv.Itoa(val)
		case int64:
			setvalue = strconv.FormatInt(val, 10)
		case int32:
			setvalue = strconv.Itoa(int(val))
		case int16:
			setvalue = strconv.Itoa(int(val))
		case int8:
			setvalue = strconv.Itoa(int(val))
		case uint:
			setvalue = strconv.FormatUint(uint64(val), 10)
		case uint64:
			setvalue = strconv.FormatUint(val, 10)
		case uint32:
			setvalue = strconv.FormatUint(uint64(val), 10)
		case uint16:
			setvalue = strconv.FormatUint(uint64(val), 10)
		case uint8:
			setvalue = strconv.FormatUint(uint64(val), 10)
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

		input = createFormField(
			"number",
			logger.JoinStrings(group, "_", name),
			setvalue,
			"",
			[]gomponents.Node{html.Step(step)},
		)

	case "array", "extensionarray":
		fieldName := logger.JoinStrings(group, "_", name)
		nodes := []gomponents.Node{
			html.ID(logger.JoinStrings(fieldName, "-container")),
			arrayPresentMarker(fieldName),
		}

		toolButton := ""
		if tool := helperToolFor(displayNames[name]); tool != "" {
			toolButton = helperToolRowButton(tool)
		}

		items, _ := value.([]string)
		for itemIndex := range items {
			v := items[itemIndex]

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
			logger.JoinStrings(
				`<input class="form-control me-2" type="text" name="`,
				html2.EscapeString(
					fieldName,
				),
				`">`,
				toolButton,
			),
		))
		if inputType == "extensionarray" {
			nodes = append(nodes, html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-secondary ms-2"),
				html.Data("extensions", string(jsonValue(options["values"]))),
				gomponents.Attr(
					"onclick",
					`var box=this.parentElement, add=this.previousElementSibling;
					box.querySelectorAll('input[type="text"]').forEach(function(input){input.parentElement.remove()});
					JSON.parse(this.dataset.extensions).forEach(function(ext){
						add.click(); add.previousElementSibling.querySelector('input').value=ext;
					});`,
				),
				gomponents.Text("Replace with common extensions"),
			))
		}

		nodes = append(nodes, playerWizardButton(name))

		input = html.Div(nodes...)

	case "arrayselectarray", "listselectarray":
		fieldName := logger.JoinStrings(group, "_", name)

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

		for optIndex := range opts {
			opt := opts[optIndex]

			optionString.WriteString("<option value=\"")
			optionString.WriteString(html2.EscapeString(opt.Value))
			optionString.WriteString("\">")
			optionString.WriteString(html2.EscapeString(opt.Label))
			optionString.WriteString("</option>")
		}

		nodes := []gomponents.Node{
			html.ID(logger.JoinStrings(fieldName, "-container")),
			arrayPresentMarker(fieldName),
		}

		entries, _ := value.([]string)
		for entryIndex := range entries {
			v := entries[entryIndex]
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
			for optIndex2 := range opts {
				opt := opts[optIndex2]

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
			logger.JoinStrings(`<select class="form-select me-2" name="`, html2.EscapeString(
				fieldName,
			), `"`, listRefAttr, `>`, optionString.String(), `</select>`),
		))...)

	case "arrayselect":
		var (
			optionElements []gomponents.Node
			optionString   string
		)

		if opts, ok := options["options"]; ok {
			var values []string

			if val, ok := value.([]string); ok {
				values = val
			}

			opts2 := sort.StringSlice(opts)
			opts2.Sort()

			for opts2Index2 := range opts2 {
				opt := opts2[opts2Index2]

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

					optionString = logger.JoinStrings(
						optionString,
						"<option value=\"",
						opt,
						"\" selected=\"\">",
						opt,
						"</option>",
					)
				} else {
					optionElements = append(optionElements, html.Option(
						html.Value(opt),
						gomponents.Text(opt),
					))

					optionString = logger.JoinStrings(
						optionString,
						"<option value=\"",
						opt,
						"\">",
						opt,
						"</option>",
					)
				}
			}
		}

		input = html.Div(
			html.ID(logger.JoinStrings(group, "_", name, "-container")),
			html.Div(
				html.Class(ClassDFlex),
				html.Select(
					html.Class(ClassFormSelect),
					html.Name(logger.JoinStrings(group, "_", name)),
					gomponents.Group(optionElements),
				),
			),
		)

	case "arrayint":
		fieldName := logger.JoinStrings(group, "_", name)
		nodes := []gomponents.Node{
			html.ID(logger.JoinStrings(fieldName, "-container")),
			arrayPresentMarker(fieldName),
		}

		vList, _ := value.([]int)
		for vIndex := range vList {
			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("number"),
					html.Name(fieldName),
					html.Value(strconv.Itoa(vList[vIndex])),
				),
				arrayRemoveRowButton(),
			))
		}

		input = html.Div(append(nodes, arrayAddRowButton(
			logger.JoinStrings(
				`<input class="form-control me-2" type="number" name="`,
				html2.EscapeString(
					fieldName,
				),
				`">`,
			),
		), playerWizardButton(name))...)

	case "keepdays":
		input = renderKeepDays(logger.JoinStrings(group, "_", name), value)

	case "choice":
		input = renderChoiceSelect(logger.JoinStrings(group, "_", name), value, options)

	case "floatmap":
		fieldName := logger.JoinStrings(group, "_", name)
		m, _ := value.(map[string]float64)

		keys := make([]string, 0, len(m))
		for mapKey := range m {
			keys = append(keys, mapKey)
		}

		slices.Sort(keys)

		nodes := []gomponents.Node{
			html.ID(logger.JoinStrings(fieldName, "-container")),
			arrayPresentMarker(logger.JoinStrings(fieldName, "_key")),
		}

		for keyIndex := range keys {
			k := keys[keyIndex]

			nodes = append(nodes, html.Div(
				html.Class(ClassDFlex+" mb-2"),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("text"),
					html.Placeholder("source"),
					html.Name(logger.JoinStrings(fieldName, "_key")),
					html.Value(k),
				),
				html.Input(
					html.Class(ClassFormControl+" me-2"),
					html.Type("number"),
					gomponents.Attr("step", "any"),
					html.Placeholder("penalty"),
					html.Name(logger.JoinStrings(fieldName, "_value")),
					html.Value(strconv.FormatFloat(m[k], 'f', -1, 64)),
				),
				arrayRemoveRowButton(),
			))
		}

		input = html.Div(append(nodes, arrayAddRowButton(
			logger.JoinStrings(
				`<input class="form-control me-2" type="text" placeholder="source" name="`,
				html2.EscapeString(logger.JoinStrings(fieldName, "_key")),
				`"><input class="form-control me-2" type="number" step="any" placeholder="penalty" name="`,
				html2.EscapeString(logger.JoinStrings(fieldName, "_value")),
				`">`,
			),
		))...)

	default:
		input = createFormField(inputType, logger.JoinStrings(group, "_", name), "", "", nil)
	}

	var commentNode gomponents.Node

	if comment := comments[name]; comment != "" {
		commentNode = renderFieldHelp(logger.JoinStrings(group, "-", name), comment)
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
		input = withHelperTool(tool, logger.JoinStrings(group, "_", name), input)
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
				createFormLabel(logger.JoinStrings(group, "_", name), displayName, true),
			),
			commentNode,
		)
	}

	return html.Div(
		html.Class("form-group mb-3"),
		createFormLabel(logger.JoinStrings(group, "_", name), displayName, false),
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
	for fieldIndex := range fields {
		field := fields[fieldIndex]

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

// renderChoiceSelect is a select of labelled values in their given order
// (options "values" and their "options" labels); a current value that
// isn't one of them stays selectable.
func renderChoiceSelect(fieldName string, value any, options map[string][]string) gomponents.Node {
	current := fmt.Sprint(value)
	values, labels := options["values"], options["options"]
	nodes := make([]gomponents.Node, 0, len(values)+1)

	if !slices.Contains(values, current) {
		nodes = append(
			nodes,
			html.Option(html.Value(current), html.Selected(), gomponents.Text(current)),
		)
	}

	for valueIndex := range values {
		label := values[valueIndex]
		if valueIndex < len(labels) {
			label = labels[valueIndex]
		}

		nodes = append(nodes, html.Option(
			html.Value(values[valueIndex]),
			gomponents.If(values[valueIndex] == current, html.Selected()),
			gomponents.Text(label),
		))
	}

	return html.Select(
		html.Class("form-select"),
		html.ID(fieldName),
		html.Name(fieldName),
		gomponents.Group(nodes),
	)
}
