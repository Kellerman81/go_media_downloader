package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/cloudbackup"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The cloud storages of the backups (Configuration → Backup): the remotes
// of rclone's config file listed, tested, deleted and added with a form
// built from the settings rclone describes for each storage type.

// rcCommonTypes are offered first in the type list.
var rcCommonTypes = []string{
	"s3",
	"b2",
	"webdav",
	"sftp",
	"ftp",
	"smb",
	"drive",
	"onedrive",
	"dropbox",
	"pcloud",
	"box",
	"mega",
	"azureblob",
	"swift",
}

// rcOptPrefix marks the form fields of a type's settings.
const rcOptPrefix = "opt_"

func rcContext(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// HandleBackupRemotes is the remotes panel (GET /admin/backups/remotes).
func HandleBackupRemotes(c *gin.Context) {
	rcPanel(c, nil)
}

// rcPanel answers the panel, with a message above it.
func rcPanel(c *gin.Context, msg gomponents.Node) {
	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderBackupRemotes(getCSRFToken(c), msg).Render(c.Writer)
}

func renderBackupRemotes(csrf string, msg gomponents.Node) gomponents.Node {
	ctx, cancel := rcContext(30 * time.Second)
	defer cancel()

	providers, err := cloudbackup.Providers(ctx)
	if err != nil {
		return html.Div(
			html.ID("rcPanel"),
			msg,
			html.Div(
				html.Class("alert alert-warning"),
				gomponents.Text(
					logger.JoinStrings(
						"rclone doesn't run: ",
						err.Error(),
						". Install it or set its path under General → External Tools (rclone_path).",
					),
				),
			),
		)
	}

	file := cloudbackup.ConfigFile()
	fileLabel := file

	if file == "" {
		fileLabel = "rclone's default config file"
	}

	remotes, rerr := cloudbackup.Remotes(ctx)

	rows := make([]gomponents.Node, 0, len(remotes))
	for remoteIndex := range remotes {
		r := remotes[remoteIndex]

		rows = append(rows, html.Tr(
			html.Td(html.Strong(gomponents.Text(r.Name))),
			html.Td(gomponents.Text(r.Type)),
			html.Td(
				html.Code(
					html.Class("user-select-all"),
					gomponents.Text(logger.JoinStrings(r.Name, ":Backup")),
				),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				rcButton(csrf, "test", r.Name, "fa-plug", "Test", "btn-outline-secondary", ""),
				rcButton(
					csrf,
					"delete",
					r.Name,
					"fa-trash",
					"Delete",
					"btn-outline-danger ms-1",
					logger.JoinStrings(
						"Delete the remote ",
						r.Name,
						" from the rclone config? Backup targets using it stop working.",
					),
				),
			),
		))
	}

	list := html.P(
		html.Class("text-muted small"),
		gomponents.Text("No remotes yet: add one below."),
	)

	if rerr != nil {
		list = html.Div(html.Class("alert alert-warning"), gomponents.Text(rerr.Error()))
	} else if len(rows) > 0 {
		list = html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(gomponents.Text("Remote")), html.Th(gomponents.Text("Type")),
				html.Th(gomponents.Text("Use in a target as, e.g.")), html.Th(),
			)),
			html.TBody(rows...),
		))
	}

	common := make([]gomponents.Node, 0, len(rcCommonTypes))
	other := make([]gomponents.Node, 0, len(providers))

	for providerIndex := range providers {
		p := providers[providerIndex]
		opt := html.Option(
			html.Value(p.Name),
			gomponents.Text(logger.JoinStrings(p.Name, " - ", p.Description)),
		)

		if slices.Contains(rcCommonTypes, p.Name) {
			common = append(common, opt)
		} else {
			other = append(other, opt)
		}
	}

	return html.Div(
		html.ID("rcPanel"),
		html.Div(
			html.Class("card border-0 shadow-sm mt-4"),
			html.Div(
				html.Class("card-body"),
				html.H5(
					html.Class("card-title"),
					html.I(html.Class("fa-solid fa-cloud me-2")),
					gomponents.Text("Cloud storages (rclone remotes)"),
				),
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(
						"The storages the backup targets copy to. A target's Remote is a remote of this list and a folder, e.g. ",
					),
					html.Code(gomponents.Text("mys3:media-backup")),
					gomponents.Text(". Remotes are kept in "),
					html.Code(gomponents.Text(fileLabel)),
					gomponents.Text(
						" (rclone_config under General → External Tools; empty: config/rclone.conf next to the config file). Passwords are stored obscured, as rclone does.",
					),
				),
				msg,
				list,
				html.H6(html.Class("mt-3"), gomponents.Text("Add a remote")),
				html.Form(
					html.ID("rcForm"),
					gomponents.Attr("onsubmit", "return false"),
					html.Div(
						html.Class("row g-2 align-items-end mb-2"),
						html.Div(
							html.Class("col-md-3"),
							html.Label(
								html.Class("form-label small mb-1"),
								html.For("rcName"),
								gomponents.Text("Name"),
							),
							html.Input(
								html.ID("rcName"),
								html.Class("form-control form-control-sm"),
								html.Name("name"),
								html.Placeholder(
									"e.g. mys3",
								),
								html.Pattern(`[A-Za-z0-9][A-Za-z0-9_.\-]{0,63}`),
								html.Required(),
							),
						),
						html.Div(
							html.Class("col-md-6"),
							html.Label(
								html.Class("form-label small mb-1"),
								html.For("rcType"),
								gomponents.Text("Storage type"),
							),
							html.Select(
								html.ID("rcType"),
								html.Class("form-select form-select-sm"),
								html.Name("type"),
								hx.Get("/admin/backups/remotes/fields"),
								hx.Target("#rcFields"),
								hx.Trigger("change"),
								html.Option(html.Value(""), gomponents.Text("Choose ...")),
								gomponents.El(
									"optgroup",
									gomponents.Attr("label", "Common"),
									gomponents.Group(common),
								),
								gomponents.El(
									"optgroup",
									gomponents.Attr("label", "All others"),
									gomponents.Group(other),
								),
							),
						),
					),
					html.Div(html.ID("rcFields")),
				),
			),
		),
	)
}

func rcButton(csrf, action, name, icon, label, cls, confirm string) gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class(logger.JoinStrings("btn btn-sm ", cls)),
		hx.Post(logger.JoinStrings("/admin/backups/remotes/", action)),
		hx.Vals(string(jsonValue(map[string]string{"name": name}))),
		hx.Headers(wizardCSRFHeader(csrf)),
		hx.Target("#rcPanel"),
		hx.Swap("outerHTML"),
		gomponents.If(confirm != "", hx.Confirm(confirm)),
		html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
		gomponents.Text(label),
	)
}

// rcFirstParagraph is the start of a setting's help.
func rcFirstParagraph(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n\n")

	return logger.JoinStringsSep(strings.Fields(s), " ")
}

// HandleBackupRemoteFields is the settings form of a storage type (GET
// /admin/backups/remotes/fields: type, provider).
func HandleBackupRemoteFields(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")

	typ := c.Query("type")
	if typ == "" {
		return
	}

	ctx, cancel := rcContext(30 * time.Second)
	defer cancel()

	p, err := cloudbackup.FindProvider(ctx, typ)
	if err != nil {
		_, _ = c.Writer.WriteString(renderAlert(err.Error(), "danger"))

		return
	}

	_ = renderRemoteFields(getCSRFToken(c), p, c.Query(rcOptPrefix+"provider")).Render(c.Writer)
}

func renderRemoteFields(csrf string, p *cloudbackup.Provider, provider string) gomponents.Node {
	// The provider choice (S3: AWS, Minio, Wasabi, ...) decides which
	// settings apply: it comes first and reloads the form.
	if po := p.Option("provider"); po != nil && provider == "" && len(po.Examples) > 0 {
		provider = po.DefaultString()
	}

	var basic, advanced []gomponents.Node

	for optionIndex := range p.Options {
		o := &p.Options[optionIndex]
		if o.Hide != 0 || !o.ForProvider(provider) {
			continue
		}

		field := rcField(o, provider, p.Name)

		switch {
		case o.Name == "token" || o.Required || !o.Advanced:
			basic = append(basic, field)
		default:
			advanced = append(advanced, field)
		}
	}

	var oauth gomponents.Node

	if p.OAuth() {
		oauth = html.Div(
			html.Class("alert alert-info small"),
			html.Strong(gomponents.Text("This storage signs in through a browser. ")),
			gomponents.Text(
				"On a computer with a browser, install rclone (rclone.org/downloads) and run",
			),
			html.Pre(
				html.Class("my-2 user-select-all"),
				gomponents.Text(logger.JoinStrings(`rclone authorize "`, p.Name, `"`)),
			),
			gomponents.Text(
				"Sign in in the browser window that opens; rclone then prints a token between two lines of arrows. "+
					"Copy everything from { to } into token below. Leave client_id and client_secret empty to use rclone's own, or enter your own app's.",
			),
		)
	}

	return html.Div(
		html.P(
			html.Class("small text-muted mb-2"),
			gomponents.Text(
				logger.JoinStrings(
					p.Description,
					". Empty settings use rclone's default (shown as placeholder).",
				),
			),
		),
		oauth,
		html.Div(html.Class("row g-2"), gomponents.Group(basic)),
		gomponents.If(len(advanced) > 0, html.Details(
			html.Class("mt-2"),
			html.Summary(
				html.Class("small"),
				gomponents.Textf("Advanced settings (%d)", len(advanced)),
			),
			html.Div(html.Class("row g-2 mt-1"), gomponents.Group(advanced)),
		)),
		html.Div(
			html.Class("mt-3"),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-primary"),
				hx.Post("/admin/backups/remotes/create"),
				hx.Include("#rcForm"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target("#rcPanel"),
				hx.Swap("outerHTML"),
				html.I(html.Class("fa-solid fa-plus me-1")),
				gomponents.Text("Create remote"),
			),
		),
	)
}

// rcField is the input of a setting: a list for fixed choices, a password
// field for secrets, else text with the examples as suggestions.
func rcField(o *cloudbackup.Option, provider, typ string) gomponents.Node {
	name := logger.JoinStrings(rcOptPrefix, o.Name)
	id := logger.JoinStrings("rc_", o.Name)
	def := o.DefaultString()

	var examples []gomponents.Node

	items := o.Examples
	for itemIndex := range items {
		e := items[itemIndex]
		if !cloudbackup.ProviderMatches(e.Provider, provider) {
			continue
		}

		label := e.Value
		if h := rcFirstParagraph(e.Help); h != "" && h != e.Value {
			label = logger.JoinStrings(label, " - ", h)
		}

		examples = append(examples, html.Option(
			html.Value(e.Value),
			gomponents.If(
				o.Name == "provider" && e.Value == provider,
				html.Selected(),
			),
			gomponents.Text(label),
		))
	}

	var input gomponents.Node

	switch {
	case o.Name == "provider" && len(examples) > 0:
		input = html.Select(
			html.ID(id), html.Class("form-select form-select-sm"), html.Name(name),
			hx.Get(logger.JoinStrings("/admin/backups/remotes/fields?type=", typ)),
			hx.Include("this"),
			hx.Target("#rcFields"),
			hx.Trigger("change"),
			gomponents.Group(examples),
		)

	case o.Exclusive && len(examples) > 0:
		input = html.Select(
			html.ID(id), html.Class("form-select form-select-sm"), html.Name(name),
			html.Option(html.Value(""), gomponents.Text(rcDefaultLabel(def))),
			gomponents.Group(examples),
		)

	case o.IsPassword:
		input = html.Input(
			html.ID(id),
			html.Type("password"),
			html.Class("form-control form-control-sm"),
			html.Name(name),
			gomponents.Attr("autocomplete", "new-password"),
		)

	case o.Name == "token":
		input = html.Textarea(
			html.ID(id),
			html.Class("form-control form-control-sm font-monospace"),
			html.Name(name),
			html.Rows("3"),
			html.Placeholder(
				`{"access_token":"...","token_type":"Bearer","refresh_token":"...","expiry":"..."}`,
			),
		)

	default:
		var list gomponents.Node

		if len(examples) > 0 {
			list = gomponents.El(
				"datalist",
				html.ID(logger.JoinStrings(id, "_list")),
				gomponents.Group(examples),
			)
		}

		input = gomponents.Group([]gomponents.Node{
			html.Input(
				html.ID(id),
				html.Type("text"),
				html.Class("form-control form-control-sm"),
				html.Name(name),
				gomponents.If(def != "", html.Placeholder(def)),
				gomponents.If(
					len(examples) > 0,
					gomponents.Attr("list", logger.JoinStrings(id, "_list")),
				),
				gomponents.Attr("spellcheck", "false"),
			),
			list,
		})
	}

	width := "col-md-6"
	if o.Name == "token" {
		width = "col-12"
	}

	return html.Div(
		html.Class(width),
		html.Label(
			html.Class("form-label small mb-1"),
			html.For(id),
			html.Code(gomponents.Text(o.Name)),
			gomponents.If(
				o.Required,
				html.Span(html.Class("text-danger ms-1"), gomponents.Text("*")),
			),
		),
		input,
		gomponents.If(
			o.Help != "",
			html.Div(html.Class("form-text small"), gomponents.Text(rcFirstParagraph(o.Help))),
		),
	)
}

func rcDefaultLabel(def string) string {
	if def == "" {
		return "(rclone's default)"
	}

	return logger.JoinStrings("(default: ", def, ")")
}

// HandleBackupRemoteAction creates, tests or deletes a remote (POST
// /admin/backups/remotes/:action) and answers the panel.
func HandleBackupRemoteAction(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))

	var (
		err error
		ok  string
	)

	switch c.Param("action") {
	case "create":
		settings := make(map[string]string)

		for postFormKey, v := range c.Request.PostForm {
			if opt, found := strings.CutPrefix(postFormKey, rcOptPrefix); found && len(v) > 0 {
				settings[opt] = v[0]
			}
		}

		ctx, cancel := rcContext(time.Minute)
		defer cancel()

		err = cloudbackup.CreateRemote(ctx, name, c.PostForm("type"), settings)
		ok = logger.JoinStrings(
			"Remote ",
			name,
			" created. Test it, then use it in a backup target as ",
			name,
			":<folder>.",
		)

	case "test":
		ctx, cancel := rcContext(time.Minute)
		defer cancel()

		err = cloudbackup.TestRemote(ctx, name)
		ok = logger.JoinStrings("rclone reaches ", name, ".")

	case "delete":
		ctx, cancel := rcContext(30 * time.Second)
		defer cancel()

		err = cloudbackup.DeleteRemote(ctx, name)
		ok = logger.JoinStrings("Remote ", name, " deleted.")

	default:
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if err != nil {
		rcPanel(c, gomponents.Raw(renderAlert(err.Error(), "danger")))

		return
	}

	rcPanel(c, gomponents.Raw(renderAlert(ok, "success")))
}
