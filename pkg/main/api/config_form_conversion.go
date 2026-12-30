package api

import (
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The [[conversion]] section: own conversion templates and changed
// built-in ones (convert package), chosen by convert_video, convert_audio
// and convert_image of the import paths.

func renderConversionForm(idx int, configv *config.ConversionTemplateConfig) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("conversion_", strconv.Itoa(idx))
	accordionID := logger.JoinStrings("conversionConfigAccordion-", strconv.Itoa(idx))

	title := configv.Name
	if configv.Kind != "" {
		title = logger.JoinStrings(configv.Kind, " ", configv.Name)
	}

	return renderOptimizedArrayItemForm("conversion", title, "Conversion", configv, html.Div(
		html.Class("accordion"),
		html.ID(accordionID),
		renderConfigGroupWithParent(
			"Template",
			logger.JoinStrings("basic-conversion-", strconv.Itoa(idx)),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton"},
				{Name: "Name", Type: "text", Value: configv.Name},
				{
					Name:    "Kind",
					Type:    "select",
					Value:   configv.Kind,
					Options: configChoices(convert.KindVideo, convert.KindAudio, convert.KindImage),
				},
				{Name: "Args", Type: "text", Value: configv.Args},
				{Name: "Codec", Type: "text", Value: configv.Codec},
				{Name: "Extension", Type: "text", Value: configv.Extension},
				{Name: "Extensions", Type: "array", Value: configv.Extensions},
				{Name: "MaxHeight", Type: "number", Value: configv.MaxHeight},
				{Name: "MaxSide", Type: "number", Value: configv.MaxSide},
			},
			group,
			comments,
			displayNames,
			accordionID,
		),
	))
}

func renderConversionConfig(
	configv []config.ConversionTemplateConfig,
	csrfToken string,
) gomponents.Node {
	return html.Div(
		renderGenericConfigSection(configv, csrfToken, RenderConfigOptions{
			Title: "Conversion Templates",
			Subtitle: "The formats convert_video, convert_audio and convert_image of the import paths convert files to with ffmpeg. " +
				"Add own templates, or change a built-in one: an entry with its name and kind replaces it.",
			Icon:           "right-left",
			FormContainer:  "conversionContainer",
			AddButtonText:  "Add Template",
			AddEndpoint:    "/admin/manage/conversion/form",
			SubmitEndpoint: "/admin/config/conversion/update",
		}, func(i int, cfg config.ConversionTemplateConfig, _ string) gomponents.Node {
			return renderConversionForm(i, &cfg)
		}),
		renderBuiltinConversions(configv, csrfToken),
	)
}

// renderBuiltinConversions lists the built-in templates; Change adds a
// form with one's settings to the section (saved, it replaces it).
func renderBuiltinConversions(
	configv []config.ConversionTemplateConfig,
	csrfToken string,
) gomponents.Node {
	changed := make(map[string]bool, len(configv))
	for configvIndex := range configv {
		changed[logger.JoinStrings(configv[configvIndex].Kind, "|", configv[configvIndex].Name)] = true
	}

	rows := make([]gomponents.Node, 0, len(convert.Builtin))

	for builtinIndex := range convert.Builtin {
		t := &convert.Builtin[builtinIndex]

		size := ""
		switch {
		case t.MaxHeight > 0:
			size = logger.JoinStrings("up to ", strconv.Itoa(t.MaxHeight), "p")
		case t.MaxSide > 0:
			size = logger.JoinStrings("up to ", strconv.Itoa(t.MaxSide), " px")
		}

		out := t.Ext
		if t.Kind == convert.KindVideo {
			out = ".mkv"
		}

		action := html.Button(
			html.Type("button"),
			html.Class("btn btn-sm btn-outline-primary"),
			hx.Post(logger.JoinStrings("/admin/manage/conversion/form?from=", t.Kind, ":", t.Name)),
			hx.Include(".config-form"),
			hx.Target("#conversionContainer"),
			hx.Swap("beforeend"),
			hx.Headers(createHTMXHeaders(csrfToken)),
			html.I(html.Class("fa-solid fa-pen me-1")), gomponents.Text("Change"),
		)

		if changed[logger.JoinStrings(t.Kind, "|", t.Name)] {
			action = rtBadge("bg-warning text-dark", "changed above")
		}

		rows = append(rows, html.Tr(
			html.Td(gomponents.Text(t.Kind)),
			html.Td(html.Class("fw-semibold"), gomponents.Text(t.Name)),
			html.Td(gomponents.Text(logger.JoinStrings(t.Codec, " ", out))),
			html.Td(gomponents.Text(size)),
			html.Td(
				html.Code(html.Class("small"), gomponents.Text(logger.JoinStringsSep(t.Args, " "))),
			),
			html.Td(html.Class("text-end"), action),
		))
	}

	return html.Div(
		html.Class("card border-0 shadow-sm mt-4"),
		html.Div(
			html.Class("card-body"),
			html.H5(gomponents.Text("Built-in templates")),
			html.P(html.Class("small text-muted"), gomponents.Text(
				"Change adds the template to the list above with its settings; edit it there and save. "+
					"Removing the entry again brings back the built-in one.",
			)),
			html.Div(
				html.Class("table-responsive"),
				html.Table(
					html.Class("table table-sm align-middle mb-0"),
					html.THead(html.Tr(
						html.Th(
							gomponents.Text("Kind"),
						),
						html.Th(gomponents.Text("Name")),
						html.Th(gomponents.Text("Result")),
						html.Th(
							gomponents.Text("Size"),
						),
						html.Th(gomponents.Text("ffmpeg arguments")),
						html.Th(),
					)),
					html.TBody(gomponents.Group(rows)),
				),
			),
		),
	)
}

// conversionFormDefaults is the new entry of the add form: a copy of the
// built-in template ?from=kind:name, else an empty video template.
func conversionFormDefaults(from string, idx int) config.ConversionTemplateConfig {
	if kind, name, ok := strings.Cut(from, ":"); ok {
		if t := builtinConversion(name, kind); t != nil {
			return convert.ToConfig(t)
		}
	}

	return config.ConversionTemplateConfig{
		Name: logger.JoinStrings("new", strconv.Itoa(idx)),
		Kind: convert.KindVideo,
	}
}

func builtinConversion(name, kind string) *convert.Template {
	for builtinIndex := range convert.Builtin {
		if convert.Builtin[builtinIndex].Name == name &&
			convert.Builtin[builtinIndex].Kind == kind {
			return &convert.Builtin[builtinIndex]
		}
	}

	return nil
}

// createConversionConfig reads a conversion template from the form.
func createConversionConfig(index string, c *gin.Context) (config.ConversionTemplateConfig, error) {
	var cfg config.ConversionTemplateConfig

	builder := NewConfigBuilder(c, "conversion_"+index, "")

	builder.
		SetStringRequired(&cfg.Name, "Name").
		SetString(&cfg.Kind, "Kind").
		SetString(&cfg.Args, "Args").
		SetString(&cfg.Codec, "Codec").
		SetString(&cfg.Extension, "Extension").
		SetStringArrayFromForm(&cfg.Extensions, "Extensions").
		SetInt(&cfg.MaxHeight, "MaxHeight").
		SetInt(&cfg.MaxSide, "MaxSide")

	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.Args = logger.JoinStringsSep(strings.Fields(cfg.Args), " ")

	return cfg, builder.Err()
}

// HandleConversionConfigUpdate saves the [[conversion]] section.
func HandleConversionConfigUpdate(c *gin.Context) {
	configs, err := parseConfigFromForm(c, "conversion", createConversionConfig)
	if err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to parse conversion templates: ", err.Error()),
				"danger",
			),
		)

		return
	}

	for configIndex := range configs {
		if strings.TrimSpace(configs[configIndex].Args) == "" {
			c.String(
				200,
				renderAlert(
					logger.JoinStrings(
						"Not saved: template ",
						configs[configIndex].Name,
						" has no ffmpeg arguments.",
					),
					"danger",
				),
			)

			return
		}
	}

	if err := saveConfig(configs); err != nil {
		c.String(
			200,
			renderAlert(
				logger.JoinStrings("Failed to save conversion templates: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(200, renderAlert("Conversion templates updated successfully!", "success"))
}
