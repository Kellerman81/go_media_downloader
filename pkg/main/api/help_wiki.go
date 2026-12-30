package api

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

const (
	// helpWikiDefault is the project's GitHub wiki (help_wiki_url empty).
	helpWikiDefault = "https://raw.githubusercontent.com/wiki/Kellerman81/go_media_downloader/"
	// helpWikiBrowse is the wiki on GitHub, linked when a page can't load.
	helpWikiBrowse = "https://github.com/Kellerman81/go_media_downloader/wiki"
	// helpWikiUserPage is the only wiki page accounts without the admin
	// role see: the end-user pages without the admin parts.
	helpWikiUserPage = "User-Guide"
	helpWikiMaxAge   = 24 * time.Hour
	helpWikiMaxBytes = 4 << 20
)

var (
	helpWikiPageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,60}$`)
	errHelpWikiOff   = errors.New("the help wiki is off (help_wiki_url = off)")
	helpWikiClient   = &http.Client{Timeout: 15 * time.Second}
)

// helpWikiPages are the admins' wiki pages in the order of the page picker.
var helpWikiPages = [][2]string{
	{"Home", "Overview"},
	{helpWikiUserPage, "User guide (end-user pages)"},
	{"Install", "Installation"},
	{"Web", "Web interface"},
	{"General", "General settings"},
	{"Groups", "Media groups"},
	{"Path", "Paths"},
	{"Qualities", "Qualities"},
	{"Regex", "Regex"},
	{"Lists", "Lists"},
	{"Indexers", "Indexers"},
	{"Downloader", "Download clients"},
	{"Notification", "Notifications"},
	{"Scheduler", "Scheduler"},
	{"Sites", "External sites"},
	{"Photos", "Photos"},
	{"Games", "Games"},
	{"Comics", "Comics"},
	{"Apps", "Apps and devices"},
	{"Backup", "Backup"},
	{"API", "REST API"},
}

// helpWikiSource is where the wiki pages come from: an http(s) address the
// page name and ".md" are appended to, a folder with the .md files, or ""
// when the wiki help is off.
func helpWikiSource() string {
	v := strings.TrimSpace(config.GetSettingsGeneral().HelpWikiURL)
	switch {
	case v == "":
		return helpWikiDefault
	case strings.EqualFold(v, "off"):
		return ""
	case strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://"):
		if !strings.HasSuffix(v, "/") {
			v = logger.JoinStrings(v, "/")
		}
	}

	return v
}

func helpWikiAllowed(acc *userAccess, page string) bool {
	if !helpWikiPageName.MatchString(page) || helpWikiSource() == "" {
		return false
	}

	return page == helpWikiUserPage || acc != nil && acc.Admin()
}

func helpWikiStartPage(acc *userAccess) string {
	if acc != nil && acc.Admin() {
		return "Home"
	}

	return helpWikiUserPage
}

func helpWikiCacheDir(src string) string {
	sum := sha1.Sum([]byte(src))

	return filepath.Join(
		filepath.Dir(filepath.Clean(coverCacheDir())),
		"wiki",
		hex.EncodeToString(sum[:4]),
	)
}

// helpWikiMarkdown is a wiki page's Markdown. Pages from an address are kept
// a day in the cache folder "wiki"; when the wiki can't be reached, the
// kept copy serves however old it is.
func helpWikiMarkdown(ctx context.Context, page string) ([]byte, error) {
	src := helpWikiSource()
	if src == "" {
		return nil, errHelpWikiOff
	}

	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return os.ReadFile(filepath.Join(src, logger.JoinStrings(page, ".md")))
	}

	cached := filepath.Join(helpWikiCacheDir(src), logger.JoinStrings(page, ".md"))
	if st, err := os.Stat(cached); err == nil && time.Since(st.ModTime()) < helpWikiMaxAge {
		if md, err := os.ReadFile(cached); err == nil {
			return md, nil
		}
	}

	md, err := helpWikiFetch(ctx, logger.JoinStrings(src, page, ".md"))
	if err != nil {
		if old, readErr := os.ReadFile(cached); readErr == nil {
			logger.Logtype("warn", 0).Err(err).Str("page", page).Msg("help wiki: kept copy used")

			return old, nil
		}

		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err == nil {
		_ = os.WriteFile(cached, md, 0o644)
	}

	return md, nil
}

func helpWikiFetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "go_media_downloader")

	resp, err := helpWikiClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, logger.ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("help wiki: %s: %s", url, resp.Status)
	}

	return io.ReadAll(io.LimitReader(resp.Body, helpWikiMaxBytes))
}

// helpWikiSlug is GitHub's anchor of a heading: lower case, spaces become
// dashes, other characters than letters, digits, - and _ are dropped.
func helpWikiSlug(s string) string {
	var b strings.Builder

	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_':
			b.WriteRune(r)
		}
	}

	return b.String()
}

// helpWikiIDs gives the headings GitHub's anchors, numbered when repeated.
type helpWikiIDs struct{ seen map[string]int }

func (s *helpWikiIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	slug := helpWikiSlug(helpWikiLinkText.ReplaceAllString(string(value), "$1"))
	if slug == "" {
		slug = "section"
	}

	n := s.seen[slug]
	s.seen[slug]++

	if n > 0 {
		slug = logger.JoinStrings(slug, "-", strconv.Itoa(n))
	}

	return []byte(slug)
}

func (s *helpWikiIDs) Put(value []byte) { s.seen[string(value)]++ }

var helpWikiLinkText = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

var helpWikiMarkdownParser = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

// helpWikiHeading is an entry of a page's table of contents.
type helpWikiHeading struct {
	level       int
	id, caption string
}

// helpWikiDoc is a rendered wiki page (or one section of it).
type helpWikiDoc struct {
	title    string
	headings []helpWikiHeading
	body     string
}

func helpWikiNodeText(n ast.Node, src []byte) string {
	var b strings.Builder

	var walk func(ast.Node)

	walk = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch v := c.(type) {
			case *ast.Text:
				b.Write(v.Segment.Value(src))

				if v.SoftLineBreak() {
					b.WriteByte(' ')
				}

			case *ast.String:
				b.Write(v.Value)
			default:
				walk(c)
			}
		}
	}
	walk(n)

	return b.String()
}

// renderHelpWiki renders a wiki page for an account: links to other wiki
// pages stay in the web interface (and become text when the account may
// not open them), pictures load lazily, tables get Bootstrap's look. With a
// section only that heading and what follows up to the next heading of
// its level or higher.
func renderHelpWiki(acc *userAccess, page string, md []byte, section string) (helpWikiDoc, error) {
	ctx := parser.NewContext(parser.WithIDs(&helpWikiIDs{seen: make(map[string]int)}))
	doc := helpWikiMarkdownParser.Parser().Parse(text.NewReader(md), parser.WithContext(ctx))

	var out helpWikiDoc

	src := helpWikiSource()
	partial := section != ""

	var unlink []*ast.Link

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch v := n.(type) {
		case *ast.Heading:
			id, _ := v.AttributeString("id")
			idText, _ := id.([]byte)

			caption := helpWikiNodeText(v, md)
			if v.Level == 1 && out.title == "" {
				out.title = caption
			}

			if v.Level >= 2 && v.Level <= 3 {
				out.headings = append(
					out.headings,
					helpWikiHeading{level: v.Level, id: string(idText), caption: caption},
				)
			}

		case *ast.Link:
			dest := string(v.Destination)

			switch {
			case strings.HasPrefix(dest, logger.JoinStrings(helpWikiBrowse, "/")):
				helpWikiLocalLink(
					acc,
					v,
					strings.TrimPrefix(dest, logger.JoinStrings(helpWikiBrowse, "/")),
					&unlink,
				)

			case strings.HasPrefix(dest, "#"):
				if partial {
					v.Destination = []byte(logger.JoinStrings("/help/wiki/", page, dest))
				}

			case strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:"):
				v.SetAttributeString("target", []byte("_blank"))
				v.SetAttributeString("rel", []byte("noopener noreferrer"))

			case strings.HasPrefix(dest, "/"):
			default:
				helpWikiLocalLink(acc, v, dest, &unlink)
			}

		case *ast.Image:
			v.SetAttributeString("loading", []byte("lazy"))
			v.SetAttributeString("class", []byte("img-fluid rounded border my-2"))

			dest := string(v.Destination)
			if !strings.Contains(dest, "://") && !strings.HasPrefix(dest, "/") &&
				(strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://")) {
				v.Destination = []byte(logger.JoinStrings(src, dest))
			}

		case *east.Table:
			v.SetAttributeString("class", []byte("table table-sm table-bordered"))
		}

		return ast.WalkContinue, nil
	})

	for i := range unlink {
		l := unlink[i]
		parent := l.Parent()

		for c := l.FirstChild(); c != nil; {
			next := c.NextSibling()
			parent.InsertBefore(parent, l, c)

			c = next
		}

		parent.RemoveChild(parent, l)
	}

	if partial {
		var nodes []ast.Node

		level := 0

		for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
			h, isHeading := c.(*ast.Heading)
			if level == 0 {
				if isHeading {
					if id, _ := h.AttributeString("id"); string(asBytes(id)) == section {
						level = h.Level
						out.title = helpWikiNodeText(h, md)

						nodes = append(nodes, c)
					}
				}

				continue
			}

			if isHeading && h.Level <= level {
				break
			}

			nodes = append(nodes, c)
		}

		if len(nodes) == 0 {
			return out, logger.ErrNotFound
		}

		part := ast.NewDocument()
		for i := range nodes {
			part.AppendChild(part, nodes[i])
		}

		doc = part
	}

	var buf bytes.Buffer

	if err := helpWikiMarkdownParser.Renderer().Render(&buf, md, doc); err != nil {
		return out, err
	}

	out.body = buf.String()
	if out.title == "" {
		out.title = page
	}

	return out, nil
}

// helpWikiLocalLink points a link to a wiki page ("Page" or "Page#anchor")
// at /help/wiki, or marks it to become text when the account may not open
// the page.
func helpWikiLocalLink(acc *userAccess, l *ast.Link, dest string, unlink *[]*ast.Link) {
	name, frag, _ := strings.Cut(dest, "#")
	if !helpWikiAllowed(acc, name) {
		*unlink = append(*unlink, l)

		return
	}

	if frag != "" {
		frag = logger.JoinStrings("#", frag)
	}

	l.Destination = []byte(logger.JoinStrings("/help/wiki/", name, frag))
}

func asBytes(v any) []byte {
	b, _ := v.([]byte)

	return b
}

// HandleHelpWiki shows a wiki page (/help/wiki/:page) with its contents;
// part=1 answers the page alone for the Help page's tab, panel=1 the page
// or one section of it (section=<anchor>) for the context help's panel.
func HandleHelpWiki(c *gin.Context) {
	acc := accessOf(c)
	page := c.Param("page")

	if page == "" {
		c.Redirect(http.StatusFound, logger.JoinStrings("/help/wiki/", helpWikiStartPage(acc)))

		return
	}

	panel := c.Query("panel") == "1"
	part := panel || c.Query("part") == "1"

	section := ""
	if panel {
		section = c.Query("section")
	}

	if !helpWikiAllowed(acc, page) {
		if helpWikiSource() == "" {
			helpWikiReply(c, part, page, renderHelpWikiError(errHelpWikiOff))

			return
		}

		c.Redirect(http.StatusFound, logger.JoinStrings("/help/wiki/", helpWikiStartPage(acc)))

		return
	}

	md, err := helpWikiMarkdown(c.Request.Context(), page)

	var doc helpWikiDoc

	if err == nil {
		doc, err = renderHelpWiki(acc, page, md, section)
	}

	if err != nil {
		logger.Logtype("debug", 0).Err(err).Str("page", page).Msg("help wiki")
		helpWikiReply(c, part, page, renderHelpWikiError(err))

		return
	}

	if panel {
		whole := logger.JoinStrings("/help/wiki/", page)
		if section != "" {
			whole = logger.JoinStrings(whole, "#", section)
		}

		c.Header("Content-Type", "text/html")
		c.String(http.StatusOK, renderComponentToString(html.Div(
			html.Class("gmd-wiki"),
			gomponents.Raw(doc.body),
			html.Div(html.Class("mt-3 border-top pt-2"), html.A(
				html.Href(whole),
				html.I(html.Class("fa-solid fa-book-open me-1")),
				gomponents.Text(t("Open the whole page")),
			)),
		)))

		return
	}

	helpWikiReply(c, part, page, renderHelpWikiPage(page, &doc))
}

func helpWikiReply(c *gin.Context, part bool, page string, body gomponents.Node) {
	if part {
		c.Header("Content-Type", "text/html")
		c.String(http.StatusOK, renderComponentToString(body))

		return
	}

	renderPageIn(c, logger.JoinStrings(t("Help"), ": ", page), false, html.Div(
		html.Class("config-section-enhanced"),
		html.Style("max-width: 90rem"),
		html.Div(html.Class("d-flex flex-wrap align-items-center gap-2 mb-3"),
			html.A(html.Class("btn btn-sm btn-outline-secondary"), html.Href("/help"),
				html.I(html.Class("fa-solid fa-arrow-left me-1")), gomponents.Text(t("Help"))),
			helpWikiPicker(accessOf(c), page),
		),
		body,
	))
}

// helpWikiPicker is the admins' choice of the wiki page.
func helpWikiPicker(acc *userAccess, page string) gomponents.Node {
	if acc == nil || !acc.Admin() {
		return nil
	}

	options := make([]gomponents.Node, 0, len(helpWikiPages))
	for i := range helpWikiPages {
		options = append(options, html.Option(
			html.Value(helpWikiPages[i][0]),
			gomponents.If(helpWikiPages[i][0] == page, html.Selected()),
			gomponents.Text(helpWikiPages[i][1]),
		))
	}

	return html.Select(
		html.Class("form-select form-select-sm w-auto"),
		gomponents.Attr("aria-label", "Wiki page"),
		gomponents.Attr("onchange", "location.href='/help/wiki/'+this.value"),
		gomponents.Group(options),
	)
}

func renderHelpWikiPage(page string, doc *helpWikiDoc) gomponents.Node {
	toc := make([]gomponents.Node, 0, len(doc.headings))
	for i := range doc.headings {
		h := &doc.headings[i]
		class := "d-block text-truncate small py-1"

		if h.level == 3 {
			class = "d-block text-truncate small py-1 ps-3 text-muted"
		}

		toc = append(toc, html.A(
			html.Class(class),
			html.Href(logger.JoinStrings("#", h.id)),
			html.Title(h.caption),
			gomponents.Text(h.caption),
		))
	}

	source := logger.JoinStrings(helpWikiBrowse, "/", page)
	if helpWikiSource() != helpWikiDefault {
		source = ""
	}

	withToc := len(toc) > 2
	contentClass := "col-12"

	if withToc {
		contentClass = "col-lg-9"
	}

	return html.Div(html.Class("row g-4"),
		gomponents.If(withToc, html.Nav(
			html.Class("col-lg-3 d-none d-lg-block"),
			html.Div(
				html.Class("position-sticky overflow-auto"),
				html.Style("top: 1rem; max-height: calc(100vh - 2rem)"),
				html.Div(
					html.Class("fw-semibold small text-uppercase text-muted mb-2"),
					gomponents.Text(t("Contents")),
				),
				gomponents.Group(toc),
			),
		)),
		html.Div(
			html.Class(contentClass),
			html.Div(html.Class("card"), html.Div(
				html.Class("card-body gmd-wiki"),
				gomponents.Raw(doc.body),
				gomponents.If(
					source != "",
					html.Div(
						html.Class("mt-4 small text-muted border-top pt-2"),
						html.A(
							html.Href(source),
							html.Target("_blank"),
							html.Rel("noopener noreferrer"),
							html.I(
								html.Class("fa-brands fa-github me-1"),
							),
							gomponents.Text(t("This page in the wiki on GitHub")),
						),
					),
				),
			)),
		),
		html.StyleEl(gomponents.Raw(helpWikiStyle)),
	)
}

const helpWikiStyle = `.gmd-wiki h1{font-size:1.6rem;margin-top:1.5rem}.gmd-wiki h1:first-child,.gmd-wiki h2:first-child{margin-top:0}
.gmd-wiki h2{font-size:1.35rem;margin-top:1.75rem;padding-bottom:.25rem;border-bottom:1px solid var(--bs-border-color)}
.gmd-wiki h3{font-size:1.1rem;margin-top:1.25rem}.gmd-wiki h4{font-size:1rem;margin-top:1rem}
.gmd-wiki :is(h1,h2,h3,h4){scroll-margin-top:1rem}.gmd-wiki pre{background:var(--bs-tertiary-bg);padding:.75rem;border-radius:.375rem;font-size:.85em}
.gmd-wiki code{word-break:break-word}.gmd-wiki table{width:auto;max-width:100%;display:block;overflow-x:auto}
.gmd-wiki blockquote{border-left:4px solid var(--bs-border-color);padding-left:1rem;color:var(--bs-secondary-color)}`

func renderHelpWikiError(err error) gomponents.Node {
	msg := t("The help wiki can’t be loaded right now. Try again later.")

	switch {
	case errors.Is(err, errHelpWikiOff):
		msg = t("The help wiki is switched off.")
	case errors.Is(err, logger.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		msg = t("This help page doesn’t exist (yet).")
	}

	return gomponents.Raw(renderAlert(msg, "warning"))
}

// helpWikiTab is the Help page's tab with the wiki: an admin's overview
// page or the user guide, loaded when the tab is opened.
func helpWikiTab(acc *userAccess) *helpSection {
	if helpWikiSource() == "" {
		return nil
	}

	page := helpWikiStartPage(acc)

	return &helpSection{
		id:    "help-wiki",
		icon:  "fa-book-open",
		title: t("Documentation"),
		intro: t("The documentation from the project’s wiki."),
		body: html.Div(
			gomponents.Attr("hx-get", logger.JoinStrings("/help/wiki/", page, "?part=1")),
			gomponents.Attr("hx-trigger", "intersect once"),
			html.Div(
				html.Class("d-flex flex-wrap gap-2 mb-3"),
				html.A(
					html.Class("btn btn-sm btn-primary"),
					html.Href(logger.JoinStrings("/help/wiki/", page)),
					html.I(
						html.Class("fa-solid fa-up-right-from-square me-1"),
					),
					gomponents.Text(t("Open as a page")),
				),
			),
			html.Div(
				html.Class("text-muted"),
				html.I(html.Class("fa-solid fa-spinner fa-spin me-2")),
				gomponents.Text(t("Loading…")),
			),
		),
	}
}

// helpWikiContext maps a page path to the wiki section the top bar's
// question mark opens there; the longest matching path wins.
type helpWikiContext struct {
	Path    string `json:"path"`
	Page    string `json:"page"`
	Section string `json:"section"`
	Exact   bool   `json:"exact,omitempty"`
}

var helpWikiUserContexts = []helpWikiContext{
	{Path: "/library", Page: helpWikiUserPage, Section: "library"},
	{Path: "/photos", Page: helpWikiUserPage, Section: "photos"},
	{Path: "/games", Page: helpWikiUserPage, Section: "games"},
	{Path: "/calendar", Page: helpWikiUserPage, Section: "calendar"},
	{Path: "/metadata-search", Page: helpWikiUserPage, Section: "add-media-and-requests"},
	{Path: "/account", Page: helpWikiUserPage, Section: "my-account"},
}

var helpWikiAdminContexts = []helpWikiContext{
	{Path: "/admin", Page: "Web", Section: "dashboard", Exact: true},
	{Path: "/library", Page: "Web", Section: "library"},
	{Path: "/photos", Page: "Photos", Section: "the-photos-page"},
	{Path: "/games", Page: "Games", Section: "playing-in-the-browser"},
	{Path: "/calendar", Page: "Web", Section: "calendar"},
	{Path: "/metadata-search", Page: "Web", Section: "add-media"},
	{Path: "/account", Page: "Web", Section: "my-account"},
	{Path: "/admin/config", Page: "Web", Section: "configuration-pages"},
	{Path: "/admin/config/general", Page: "General"},
	{Path: "/admin/config/media", Page: "Groups"},
	{Path: "/admin/config/paths", Page: "Path"},
	{Path: "/admin/config/quality", Page: "Qualities"},
	{Path: "/admin/config/regex", Page: "Regex"},
	{Path: "/admin/config/lists", Page: "Lists"},
	{Path: "/admin/config/indexers", Page: "Indexers"},
	{Path: "/admin/config/downloader", Page: "Downloader"},
	{Path: "/admin/config/notifications", Page: "Notification"},
	{Path: "/admin/config/scheduler", Page: "Scheduler"},
	{Path: "/admin/config/sites", Page: "Sites"},
	{Path: "/admin/config/backup", Page: "Backup"},
	{Path: "/admin/config/export", Page: "Lists", Section: "exports"},
	{Path: "/admin/config/conversion", Page: "Web", Section: "conversion"},
	{Path: "/admin/config/imdb", Page: "General", Section: "imdb-indexer-configuration"},
	{Path: "/admin/seriesconfig", Page: "Web", Section: "series-config"},
	{Path: "/admin/wizard", Page: "Web", Section: "setup-wizard"},
	{Path: "/admin/wanted", Page: "Web", Section: "wanted"},
	{Path: "/admin/inbox", Page: "Web", Section: "users-and-requests"},
	{Path: "/admin/users", Page: "Web", Section: "users-and-requests"},
	{Path: "/admin/shares", Page: "Web", Section: "share-links"},
	{Path: "/admin/sites", Page: "Web", Section: "external-sites"},
	{Path: "/admin/duplicates", Page: "Web", Section: "duplicate-files"},
	{Path: "/admin/stale", Page: "Web", Section: "stale-media"},
	{Path: "/admin/exclusions", Page: "Web", Section: "import-exclusions"},
	{Path: "/admin/missing-episodes", Page: "Web", Section: "missing-episodes"},
	{Path: "/admin/searchdownload", Page: "Web", Section: "search--download"},
	{Path: "/admin/grid/queue", Page: "Web", Section: "queue"},
	{Path: "/admin/conversions", Page: "Web", Section: "conversions"},
	{Path: "/admin/grid/scheduler", Page: "Web", Section: "scheduler"},
	{Path: "/admin/nowplaying", Page: "Web", Section: "now-playing"},
	{Path: "/admin/grid/stats", Page: "Web", Section: "media-statistics"},
	{Path: "/admin/cache", Page: "Web", Section: "cache-manager"},
	{Path: "/admin/statistics", Page: "Web", Section: "statistics-dashboard"},
	{Path: "/admin/debugstats", Page: "Web", Section: "debug-statistics"},
	{Path: "/admin/logviewer", Page: "Web", Section: "log-viewer"},
	{Path: "/admin/log-analysis", Page: "Web", Section: "log-analysis"},
	{Path: "/admin/failed-downloads", Page: "Web", Section: "failed-downloads"},
	{Path: "/admin/refused-files", Page: "Web", Section: "refused-files"},
	{Path: "/admin/list-review", Page: "Web", Section: "list-review"},
	{Path: "/admin/suggestions", Page: "Web", Section: "suggestions"},
	{Path: "/admin/exports", Page: "Web", Section: "exports"},
	{Path: "/admin/backups", Page: "Web", Section: "backups"},
	{Path: "/admin/mail-templates", Page: "Web", Section: "mail-templates"},
	{Path: "/admin/config-check", Page: "Web", Section: "config-check"},
	{Path: "/admin/connection-check", Page: "Web", Section: "connection-check"},
	{Path: "/admin/storage-health", Page: "Web", Section: "storage-health--service-health"},
	{Path: "/admin/service-health", Page: "Web", Section: "storage-health--service-health"},
	{Path: "/admin/incidents", Page: "Web", Section: "incidents"},
	{Path: "/admin/changelog", Page: "Web", Section: "changelog"},
	{Path: "/admin/crongen", Page: "Web", Section: "1-cron-generator"},
	{Path: "/admin/naming-generator", Page: "Web", Section: "2-naming-generator"},
	{Path: "/admin/qualities", Page: "Web", Section: "21-qualities"},
	{Path: "/admin/quality-reorder", Page: "Web", Section: "3-quality-reorder"},
	{Path: "/admin/quality-priorities", Page: "Web", Section: "31-quality-priorities"},
	{Path: "/admin/testparse", Page: "Web", Section: "4-test-parsing"},
	{Path: "/admin/namingtest", Page: "Web", Section: "5-test-naming"},
	{Path: "/admin/moviemetadata", Page: "Web", Section: "6-test-metadata"},
	{Path: "/admin/traktauth", Page: "Web", Section: "7-trakt-authentication"},
	{Path: "/admin/tmdbauth", Page: "Web", Section: "71-tmdb-authentication"},
	{Path: "/admin/matchtester", Page: "Web", Section: "8-match-tester-beta"},
	{Path: "/admin/feedparse", Page: "Web", Section: "9-feed-parser"},
	{Path: "/admin/folderstructure", Page: "Web", Section: "10-folder-organizer"},
	{Path: "/admin/regex-tester", Page: "Web", Section: "11-regex-tester"},
	{Path: "/admin/tmdb-discover", Page: "Web", Section: "111-tmdb-discover-builder"},
	{Path: "/admin/pushovertest", Page: "Web", Section: "12-notification-test"},
	{Path: "/admin/media-cleanup", Page: "Web", Section: "13-media-cleanup"},
	{Path: "/admin/api-testing", Page: "Web", Section: "14-api-testing"},
	{Path: "/admin/jobmanagement", Page: "Web", Section: "job-management"},
	{Path: "/admin/dbmaintenance", Page: "Web", Section: "database-maintenance"},
	{Path: "/admin/database", Page: "Web", Section: "database-management"},
}

// helpWikiContexts are the context help's pages for an account; nil counts
// as an admin.
func helpWikiContexts(acc *userAccess) []helpWikiContext {
	if helpWikiSource() == "" {
		return nil
	}

	if acc == nil || acc.Admin() {
		return helpWikiAdminContexts
	}

	return helpWikiUserContexts
}

// helpWikiButton is the top bar's question mark and its side panel; the
// page script shows it where helpWikiContexts has the page.
func helpWikiButton(acc *userAccess) gomponents.Node {
	contexts := helpWikiContexts(acc)
	if len(contexts) == 0 {
		return nil
	}

	return gomponents.Group([]gomponents.Node{
		html.Li(html.Class("nav-item d-none"), html.ID("gmdWikiHelpItem"),
			html.A(
				html.Class("nav-link"),
				html.Href("#"),
				html.ID("gmdWikiHelpBtn"),
				html.Title(
					t("Help for this page"),
				),
				gomponents.Attr("aria-label", t("Help for this page")),
				html.I(html.Class("fa-solid fa-circle-question")),
			)),
		html.Div(
			html.Class("offcanvas offcanvas-end"), html.ID("gmdWikiHelp"), html.TabIndex("-1"),
			html.Style("--bs-offcanvas-width: min(40rem, 100vw)"),
			gomponents.Attr("aria-labelledby", "gmdWikiHelpTitle"),
			html.Div(
				html.Class("offcanvas-header border-bottom"),
				html.H5(
					html.Class("offcanvas-title"),
					html.ID("gmdWikiHelpTitle"),
					html.I(
						html.Class("fa-solid fa-circle-question me-2 text-primary"),
					),
					gomponents.Text(t("Help")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn-close"),
					html.Data("bs-dismiss", "offcanvas"),
					gomponents.Attr("aria-label", t("Close")),
				),
			),
			html.Div(html.Class("offcanvas-body"), html.ID("gmdWikiHelpBody")),
		),
		html.StyleEl(gomponents.Raw(helpWikiStyle)),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings(
					"window.gmdWikiHelp=",
					string(jsonValue(contexts)),
					";",
					helpWikiScript,
				),
			),
		),
	})
}

const helpWikiScript = `(function(){
var p=location.pathname,best=null;
(window.gmdWikiHelp||[]).forEach(function(c){
 var hit=c.exact?p===c.path:(p===c.path||p.indexOf(c.path+'/')===0);
 if(hit&&(!best||c.path.length>best.path.length))best=c;
});
if(!best)return;
var item=document.getElementById('gmdWikiHelpItem');item.classList.remove('d-none');
// Out of the navbar: Bootstrap shows an offcanvas in a navbar-expand inline.
var panel=document.getElementById('gmdWikiHelp');document.body.appendChild(panel);
var url='/help/wiki/'+best.page+'?panel=1'+(best.section?'&section='+encodeURIComponent(best.section):'');
document.getElementById('gmdWikiHelpBtn').addEventListener('click',function(e){
 e.preventDefault();
 var body=document.getElementById('gmdWikiHelpBody');
 if(!body.dataset.loaded){
  body.innerHTML='<div class="text-muted"><i class="fa-solid fa-spinner fa-spin me-2"></i></div>';
  fetch(url,{credentials:'same-origin'}).then(function(r){return r.text()}).then(function(h){body.innerHTML=h;body.dataset.loaded='1'})
  .catch(function(){body.textContent='-'});
 }
 bootstrap.Offcanvas.getOrCreateInstance(panel).show();
});
})();`
