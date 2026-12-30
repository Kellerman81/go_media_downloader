package api

import (
	"archive/zip"
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Share links: an admin shares a library entry (a movie, a series, an album,
// an audiobook, a book) as a link that works without an account until it
// expires, optionally with a password. The page (/share/<token>) lists
// the entry's files for download, one by one or as one ZIP.

// shareDurations are the expiries offered when creating a link.
var shareDurations = map[string]time.Duration{
	"1h":  time.Hour,
	"1d":  24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"30d": 30 * 24 * time.Hour,
	"90d": 90 * 24 * time.Hour,
	"1y":  365 * 24 * time.Hour,
}

// shareMaxDuration is the latest a custom expiry may be.
const shareMaxDuration = 366 * 24 * time.Hour

// shareFile is a file of a shared entry.
type shareFile struct {
	ID       uint   `db:"id"`
	Location string `db:"location"`
}

// shareFiles are the files of the link's entry, in the Library's order.
func shareFiles(k *libKind, entryID *uint) []shareFile {
	return database.StructscanT[shareFile](
		false,
		16,
		logger.JoinStrings(
			"SELECT id, location FROM ",
			k.Files,
			" WHERE ",
			k.FilesFK,
			" = ? AND location != '' ORDER BY ",
			libFileOrder[k.Type],
		),
		entryID,
	)
}

// shareExpiry is the expiry of the form: a duration key, or a date
// (YYYY-MM-DD, end of that day UTC).
func shareExpiry(v string, now time.Time) (time.Time, bool) {
	if d, ok := shareDurations[v]; ok {
		return now.Add(d), true
	}

	day, err := time.ParseInLocation("2006-01-02", v, time.UTC)
	if err != nil {
		return time.Time{}, false
	}

	exp := day.Add(24*time.Hour - time.Second)

	return exp, exp.After(now) && exp.Sub(now) <= shareMaxDuration
}

func newShareToken() string {
	b := make([]byte, 18)

	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

// shareURL is the link's address as the admin's browser reaches the server.
func shareURL(c *gin.Context, token string) string {
	return adminPageURL(c, logger.JoinStrings("/share/", token))
}

// HandleShareCreate creates a link (/admin/shares/create: type, id,
// expires, password; a movie collection: collection and group instead of
// id) and answers with its address.
func HandleShareCreate(c *gin.Context) {
	acc := accessOf(c)
	k := libKindByType(c.PostForm("type"))
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)

	var entries []uint

	if coll := c.PostForm("collection"); coll != "" {
		g, set, _ := libSetEntries(c, acc, c.PostForm("group"), "collection", coll, "year, id")
		if k == nil || k.Type != "movie" || g == nil || g.Kind.Type != "movie" || len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown entry")})

			return
		}

		entries, id, err = set, uint64(set[0]), nil
	}

	if k == nil || err != nil || (!acc.Admin() && (!acc.CanShare() || !acc.allowsEntry(k, &id))) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown entry")})

		return
	}

	if !acc.mayShare(k, &id) && (acc.Admin() || acc.CanDownload()) {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Sharing is switched off for this media group.")},
		)

		return
	}

	// A link downloads the files: only for accounts that may download them.
	if !acc.Admin() && !acc.CanDownload() {
		c.JSON(
			http.StatusForbidden,
			gin.H{"error": t("Download links need the download right as well.")},
		)

		return
	}

	mode := c.DefaultPostForm("mode", "download")
	if mode != "download" && mode != sharePlayerMode {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown sharing mode")})

		return
	}

	selection := mediaShareSelection{Mode: mode, Entries: entries}
	if raw := c.PostForm("file_id"); raw != "" {
		if mode == sharePlayerMode && selection.playlist(k) || len(entries) > 0 {
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("Recipients choose where to start in the playlist.")},
			)

			return
		}

		fid, err := strconv.ParseUint(raw, 10, strconv.IntSize)
		if err != nil || fid == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Choose a file to share")})

			return
		}

		selection.FileID = uint(fid)
	}

	s := database.ShareLink{Kind: k.Type, EntryID: uint(id), CreatedBy: acc.Name}
	files := selectedShareFiles(k, &s, selection)

	if mode == sharePlayerMode && !selection.playlist(k) &&
		(len(files) != 1 || selection.FileID == 0 || !shareChoice(k, files[0].ID, files[0].Location).Playable) {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Choose a playable file to share")})

		return
	}

	it := loadLibraryItem(k, &id)
	if it == nil || len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("The entry has no files to share")})

		return
	}

	exp, ok := shareExpiry(c.PostForm("expires"), time.Now().UTC())
	if !ok {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("Choose when the link expires (at most a year)")},
		)

		return
	}

	s.Token, s.Title, s.ExpiresAt = newShareToken(), it.Title, exp.Format(database.ShareTimeFormat)
	if len(entries) > 0 {
		s.Title = cmp.Or(database.Getdatarow[string](
			false,
			"SELECT collection_name FROM dbmovies WHERE collection_id = ? AND collection_name != '' LIMIT 1",
			c.PostForm("collection"),
		), it.Title)
	}

	if selection.FileID != 0 || mode == sharePlayerMode || len(entries) > 0 {
		s.Selection = string(jsonValue(selection))
	}

	if pw := c.PostForm("password"); pw != "" {
		if s.PasswordHash, err = database.HashSharePassword(pw); err != nil {
			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": t("The password needs at least 4 characters")},
			)

			return
		}
	}

	if err := database.AddShareLink(&s); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	_ = database.DeleteExpiredShareLinks(time.Now())

	c.JSON(http.StatusOK, gin.H{"url": shareURL(c, s.Token), "expires": exp.Unix()})
}

// SharesPage lists the share links (/admin/shares).
func SharesPage(c *gin.Context) {
	renderPageIn(c, "Shared Links", true, html.Div(html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-share-nodes",
			t("Shared Links"),
			t(
				"Download links of library entries. Create one with the share button in an entry’s details.",
			),
		),
		html.Div(html.ID("sharesContent"), renderShares(c, getCSRFToken(c), "", false))))
}

// renderShares lists the links (owner: only those the account created).
// Expired links (kept a week for their downloads) are hidden behind a
// switch; showExpired: shown, as after a delete with the switch on.
func renderShares(c *gin.Context, csrf, owner string, showExpired bool) gomponents.Node {
	links := database.GetShareLinks()
	vals := ""

	if owner != "" {
		links, vals = database.ShareLinksBy(new(owner)), `, "mine": "1"`
	}

	if len(links) == 0 {
		return html.P(html.Class("text-muted mb-0"), gomponents.Text(t("No shared links.")))
	}

	now := time.Now()
	rows := make([]gomponents.Node, 0, len(links))
	expiredCount := 0

	for linkIndex := range links {
		if !now.Before(links[linkIndex].Expires()) {
			expiredCount++
		}
	}

	for linkIndex2 := range links {
		s := &links[linkIndex2]
		id := strconv.FormatUint(uint64(s.ID), 10)
		link := shareURL(c, s.Token)
		expired := !now.Before(s.Expires())

		state := html.Span(html.Class("badge text-bg-success"), gomponents.Text(t("active")))
		if expired {
			state = html.Span(html.Class("badge text-bg-secondary"), gomponents.Text(t("expired")))
		}

		rowClass := ""
		if expired {
			rowClass = "share-expired"
			if !showExpired {
				rowClass = logger.JoinStrings(rowClass, " d-none")
			}
		}

		details := libKindLabel(s.Kind)
		if s.Kind != shareKindPictures {
			mode := t("Download")
			if selection, ok := mediaShareOf(s); ok && !selection.downloads() {
				mode = t("Play or read in browser")
			} else if ok && selection.plays(libKindByType(s.Kind)) {
				mode = t("Play and download")
			}

			details = logger.JoinStrings(details, " · ", mode)
		}

		rows = append(rows, html.Tr(
			gomponents.If(rowClass != "", html.Class(rowClass)),
			html.Td(
				html.Div(html.Class("fw-semibold"), playTitleLinkOf(shareMediaLink(s), s.Title)),
				html.Div(
					html.Class("small text-muted"),
					gomponents.Text(
						logger.JoinStrings(
							details,
							" · ",
							s.CreatedBy,
							" · ",
							shortTime(s.CreatedAt),
						),
					),
				),
			),
			html.Td(
				html.Class("small text-nowrap"),
				state,
				gomponents.Text(
					logger.JoinStrings(" ", s.Expires().Local().Format("2006-01-02 15:04")),
				),
			),
			html.Td(
				html.Class("text-center"),
				gomponents.If(
					s.PasswordHash != "",
					html.I(html.Class("fa-solid fa-lock"), html.Title(t("Password"))),
				),
			),
			html.Td(
				html.Class("small"),
				gomponents.Text(strconv.FormatUint(uint64(s.Downloads), 10)),
				gomponents.If(
					s.LastDownload != "",
					html.Div(html.Class("text-muted"), gomponents.Text(shortTime(s.LastDownload))),
				),
			),
			html.Td(
				html.Class("small"),
				gomponents.Text(strconv.FormatUint(uint64(s.Plays), 10)),
				gomponents.If(
					s.LastPlay != "",
					html.Div(html.Class("text-muted"), gomponents.Text(shortTime(s.LastPlay))),
				),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					html.Title(t("Copy the link")),
					gomponents.Attr(
						"onclick",
						logger.JoinStrings("navigator.clipboard.writeText(", jsString(
							link,
						), ").then(function(){showToaster('success',", jsString(
							t("Link copied"),
						), ")})"),
					),
					html.I(html.Class("fa-solid fa-copy")),
				),
				html.A(
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					html.Href(link),
					html.Target("_blank"),
					html.Rel("noopener"),
					html.Title(t("Open")),
					html.I(html.Class("fa-solid fa-up-right-from-square")),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					html.Title(t("Delete the link")),
					hx.Post(
						"/admin/shares/delete",
					),
					hx.Vals(logger.JoinStrings(`{"id": "`, id, `"`, vals, `}`)),
					hx.Include("#shareShowExpired"),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target(
						"#sharesContent",
					),
					hx.Swap("innerHTML"),
					hx.Confirm(t("Delete this link? It stops working at once.")),
					html.I(html.Class("fa-solid fa-trash")),
				),
			),
		))
	}

	active := len(links) - expiredCount

	return gomponents.Group([]gomponents.Node{
		gomponents.If(expiredCount > 0, html.Div(
			html.Class("form-check form-switch mb-2"),
			html.Input(
				html.Class("form-check-input"),
				html.Type("checkbox"),
				html.Role("switch"),
				html.ID("shareShowExpired"),
				html.Name("expired"),
				html.Value("1"),
				gomponents.If(showExpired, html.Checked()),
				gomponents.Attr("onchange", `var on = this.checked;
document.querySelectorAll('#sharesContent .share-expired').forEach(function (r) { r.classList.toggle('d-none', !on); });
var e = document.getElementById('shareNoActive'); if (e) { e.classList.toggle('d-none', on); }`),
			),
			html.Label(
				html.Class("form-check-label small"),
				html.For("shareShowExpired"),
				gomponents.Text(
					tf("Show expired links (%d), with their downloads and plays", expiredCount),
				),
			),
		)),
		gomponents.If(active == 0, html.P(
			html.ID("shareNoActive"),
			html.Class(
				logger.JoinStrings(
					"text-muted mb-2",
					map[bool]string{true: " d-none", false: ""}[showExpired],
				),
			),
			gomponents.Text(t("No active links.")),
		)),
		shareTable(rows, active == 0, showExpired),
	})
}

// shareTable is the table of the link rows; with only expired links it
// shows and hides with them.
func shareTable(rows []gomponents.Node, onlyExpired, showExpired bool) gomponents.Node {
	class := "table-responsive"
	if onlyExpired {
		class = logger.JoinStrings(class, " share-expired")
		if !showExpired {
			class = logger.JoinStrings(class, " d-none")
		}
	}

	return html.Div(
		html.Class(class),
		html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(
				html.Tr(
					html.Th(gomponents.Text(t("Entry"))),
					html.Th(gomponents.Text(t("Expires"))),
					html.Th(
						html.Class("text-center"),
						gomponents.Text(t("Password")),
					),
					html.Th(gomponents.Text(t("Downloads"))),
					html.Th(gomponents.Text(t("Plays"))),
					html.Th(),
				),
			),
			html.TBody(rows...),
		),
	)
}

// libKindLabel is the label of a library type.
// shareMediaLink is where the shared media is in the app: the title in the
// Library, the pictures (their filter) on the Photos page; "" when it is
// gone.
func shareMediaLink(s *database.ShareLink) string {
	if s.Kind == shareKindPictures {
		sel, ok := shareSelection(s)
		if !ok || sel.Group == "" {
			return ""
		}

		v, _ := url.ParseQuery(sel.Filter)
		v.Set("group", sel.Group)

		return logger.JoinStrings("/photos?", v.Encode())
	}

	k := libKindByType(s.Kind)
	if k == nil {
		return ""
	}

	listname := database.Getdatarow[string](
		false,
		logger.JoinStrings("SELECT listname FROM ", k.entryTable(), " WHERE id = ?"),
		&s.EntryID,
	)

	return libEntryLink(k, s.EntryID, listname)
}

func libKindLabel(typ string) string {
	if k := libKindByType(typ); k != nil {
		return k.Label
	}

	return typ
}

// HandleShareDelete removes a link (/admin/shares/delete: id).
func HandleShareDelete(c *gin.Context) {
	acc := accessOf(c)
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	n := uint(id)

	if err != nil ||
		(!acc.Admin() && (!acc.CanShare() || !strings.EqualFold(database.ShareLinkCreator(&n), acc.Name))) {
		c.String(http.StatusBadRequest, renderAlert(t("Unknown link"), "warning"))

		return
	}

	if err := database.DeleteShareLink(&n); err != nil {
		c.String(http.StatusInternalServerError, renderAlert(err.Error(), "danger"))

		return
	}

	owner := ""
	if c.PostForm("mine") == "1" {
		owner = acc.Name
	}

	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderShares(c, getCSRFToken(c), owner, c.PostForm("expired") == "1").Render(c.Writer)
}

// shareOf is the request's valid (not expired) link; nil after answering.
func shareOf(c *gin.Context) (*database.ShareLink, *libKind) {
	s, err := database.GetShareLink(new(c.Param("token")))
	if err != nil || s == nil || s.ID == 0 || !time.Now().Before(s.Expires()) ||
		(s.Kind != shareKindPictures && libKindByType(s.Kind) == nil) {
		sharePage(
			c,
			http.StatusNotFound,
			t("Link not found"),
			html.P(gomponents.Text(t("This link doesn’t exist or has expired."))),
		)

		return nil, nil
	}

	return s, libKindByType(s.Kind)
}

// shareCookie is the name and value of the cookie a correct password sets.
func shareCookie(s *database.ShareLink) (string, string) {
	return logger.JoinStrings("gmd_share_", s.Token[:12]), hex.EncodeToString(
		rememberMAC(rememberServerSecret(), "share", s.Token, s.PasswordHash),
	)
}

// shareUnlocked: the link has no password, or the browser sent the right one.
func shareUnlocked(c *gin.Context, s *database.ShareLink) bool {
	if s.PasswordHash == "" {
		return true
	}

	name, want := shareCookie(s)
	got, err := c.Cookie(name)

	return err == nil && hmac.Equal([]byte(got), []byte(want))
}

// HandleSharePage shows a link's page (/share/:token): the password
// form, or the files.
func HandleSharePage(c *gin.Context) {
	s, k := shareOf(c)
	if s == nil {
		return
	}

	if !shareUnlocked(c, s) {
		sharePasswordForm(c, http.StatusOK, "")

		return
	}

	if s.Kind == shareKindPictures {
		sharePhotosPage(c, s)

		return
	}

	selection, ok := mediaShareOf(s)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if len(selection.Entries) > 0 {
		shareCollectionPage(c, s, k, selection)

		return
	}

	if selection.Mode == sharePlayerMode && selection.FileID != 0 {
		if playback := loadSharePlayback(s, k, selection); playback != nil {
			sharePlayerPage(c, playback)
		} else {
			sharePage(
				c,
				http.StatusNotFound,
				s.Title,
				html.P(gomponents.Text(t("The files are no longer there."))),
			)
		}

		return
	}

	shareFilesPage(c, s, k, selection)
}

// HandleSharePassword checks a link's password (POST /share/:token).
func HandleSharePassword(c *gin.Context) {
	s, _ := shareOf(c)
	if s == nil {
		return
	}

	ip, now := c.ClientIP(), time.Now()
	if loginLimiter.blockedFor(ip, now) > 0 {
		sharePasswordForm(
			c,
			http.StatusTooManyRequests,
			t("Too many failed attempts. Try again later"),
		)

		return
	}

	if !checkSharedPassword(
		logger.JoinStrings("share:", s.Token),
		s.PasswordHash,
		c.PostForm("password"),
	) {
		loginLimiter.fail(ip, now)
		sharePasswordForm(c, http.StatusUnauthorized, t("Wrong password"))

		return
	}

	loginLimiter.reset(ip)

	name, value := shareCookie(s)

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(
		name,
		value,
		int(time.Until(s.Expires()).Seconds())+60,
		logger.JoinStrings("/share/", s.Token),
		"",
		c.Request.TLS != nil,
		true,
	)
	c.Redirect(http.StatusSeeOther, logger.JoinStrings("/share/", s.Token))
}

func sharePasswordForm(c *gin.Context, status int, msg string) {
	sharePage(
		c,
		status,
		t("Shared download"),
		html.Form(
			html.Method("post"),
			html.Class("mx-auto"),
			html.Style("max-width:22rem"),
			html.P(
				html.Class("text-muted"),
				gomponents.Text(t("This download is protected by a password.")),
			),
			gomponents.If(
				msg != "",
				html.Div(html.Class("alert alert-danger py-2"), gomponents.Text(msg)),
			),
			html.Input(
				html.Type("password"),
				html.Name("password"),
				html.Class("form-control mb-3"),
				html.Required(),
				html.AutoFocus(),
				html.Placeholder(t("Password")),
				gomponents.Attr("aria-label", t("Password")),
			),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary w-100"),
				gomponents.Text(t("Open")),
			),
		),
	)
}

// sharePage is the frame of the public share pages.
func sharePage(c *gin.Context, status int, title string, body gomponents.Node) {
	sharePageWide(c, status, title, "46rem", body)
}

// sharePageWide is sharePage with another width of the content.
func sharePageWide(
	c *gin.Context,
	status int,
	title, width string,
	body gomponents.Node,
	head ...gomponents.Node,
) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Referrer-Policy", "no-referrer")
	c.Status(status)

	_ = html.Doctype(html.HTML(html.Lang(requestLanguage(c)), gomponents.Attr("data-gmd-theme-default", "auto"),
		html.Head(
			html.Meta(html.Charset("utf-8")),
			html.Meta(html.Name("viewport"), html.Content("width=device-width, initial-scale=1")),
			html.Meta(html.Name("robots"), html.Content("noindex, nofollow")),
			html.TitleEl(gomponents.Text(title)),
			faviconLinks(),
			// AdminKit and the color mode (the visitor's system without a
			// chosen one), like every page; nothing from other sites.
			themeHead(),
			gomponents.Group(head),
			brandStyle(),
		),
		html.Body(html.Main(
			html.Class("container py-4"),
			html.Style(logger.JoinStrings("max-width:", width)),
			html.Div(html.Class("card shadow-sm"), html.Div(html.Class("card-body p-4"), body)),
			html.P(
				html.Class("text-center text-muted small mt-3"),
				gomponents.Text(tf("Shared from %s", brandFullName())),
				gomponents.If(brandIsOwn(), gomponents.Text(" · powered by Go Media Downloader")),
				html.Br(),
				html.A(
					html.Href(
						"https://github.com/Kellerman81/go_media_downloader",
					),
					html.Target("_blank"),
					html.Class("text-muted me-3"),
					html.Rel("noopener noreferrer"),
					html.I(html.Class("fab fa-github me-1")),
					gomponents.Text("GitHub"),
				),
				publicLanguagePicker(c),
			),
		)),
	)).
		Render(c.Writer)
}

// publicLanguagePicker lets a visitor of a public page choose its language
// (a cookie; "Like the browser" removes it). The pages are translated on
// the server, so a choice reloads.
func publicLanguagePicker(c *gin.Context) gomponents.Node {
	if len(languages) < 2 {
		return nil
	}

	picked, err := c.Cookie(langCookie)
	if err != nil || languageNames[picked] == "" {
		picked = "auto"
	}

	option := func(value, label string) gomponents.Node {
		return html.Option(
			html.Value(value),
			gomponents.If(value == picked, html.Selected()),
			gomponents.Text(label),
		)
	}

	opts := make([]gomponents.Node, 0, 1+len(languages))

	opts = append(opts, option("auto", t("Like the browser")))

	for langIndex := range languages {
		opts = append(opts, option(languages[langIndex], languageNames[languages[langIndex]]))
	}

	return html.Span(
		html.Class("text-nowrap"),
		html.I(html.Class("fa-solid fa-language me-1"), gomponents.Attr("aria-hidden", "true")),
		html.Select(
			html.Class("form-select form-select-sm d-inline-block w-auto py-0"),
			html.ID("gmdPublicLang"),
			gomponents.Attr("aria-label", t("Language")),
			gomponents.Attr(
				"onchange",
				"document.cookie='"+langCookie+"='+(this.value==='auto'?'; max-age=0':this.value+'; max-age=31536000')+'; path=/; samesite=lax';location.reload()",
			),
			gomponents.Group(opts),
		),
	)
}

// shareDownloadGuard registers a download of the link as a stream (shown
// in Now Playing, stoppable).
func shareDownloadGuard(c *gin.Context, s *database.ShareLink, what string) (func(), bool) {
	setClientSession(c, &userAccess{Name: tf("Share link of %s", s.CreatedBy)})
	database.CountShareDownload(&s.ID)

	return streamGuard(c, "download", logger.JoinStrings(s.Kind, "-share:", what))
}

// HandleShareFile sends one file of the link (/share/:token/file/:fid).
func HandleShareFile(c *gin.Context) {
	s, k := shareOf(c)
	if s == nil {
		return
	}

	selection, valid := mediaShareOf(s)
	if k == nil || !valid || selection.Mode == sharePlayerMode {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !shareUnlocked(c, s) {
		c.Redirect(http.StatusSeeOther, logger.JoinStrings("/share/", s.Token))

		return
	}

	fid, err := strconv.ParseUint(c.Param("fid"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	var loc string

	items := selectedShareFiles(k, s, selection)
	for itemIndex := range items {
		f := items[itemIndex]
		if uint64(f.ID) == fid {
			loc = f.Location
		}
	}

	if st, err := os.Stat(loc); loc == "" || err != nil || st.IsDir() {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	// Ranges continue a broken download; only the first request counts.
	if c.GetHeader("Range") == "" {
		done, ok := shareDownloadGuard(c, s, c.Param("fid"))
		if !ok {
			return
		}

		defer done()
	}

	c.Header("Content-Disposition", attachment(filepath.Base(loc)))
	c.File(loc)
}

// HandleShareZip sends all files of the link as one ZIP (/share/:token/zip).
func HandleShareZip(c *gin.Context) {
	s, k := shareOf(c)
	if s == nil {
		return
	}

	// A gallery link has no media kind (k is nil for it): it was refused
	// below before its own ZIP was reached.
	if s.Kind == shareKindPictures {
		if !shareUnlocked(c, s) {
			c.Redirect(http.StatusSeeOther, logger.JoinStrings("/share/", s.Token))

			return
		}

		sharePhotosZip(c, s)

		return
	}

	selection, valid := mediaShareOf(s)
	if k == nil || !valid || selection.Mode == sharePlayerMode {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !shareUnlocked(c, s) {
		c.Redirect(http.StatusSeeOther, logger.JoinStrings("/share/", s.Token))

		return
	}

	files := selectedShareFiles(k, s, selection)
	if len(files) == 0 {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	done, ok := shareDownloadGuard(c, s, "all")
	if !ok {
		return
	}

	defer done()

	base := filepath.Dir(files[0].Location)

	items := files[1:]
	for itemIndex := range items {
		f := items[itemIndex]
		for !strings.HasPrefix(f.Location, logger.JoinStrings(base, string(filepath.Separator))) && filepath.Dir(base) != base {
			base = filepath.Dir(base)
		}
	}

	c.Header("Content-Type", "application/zip")
	c.Header(
		"Content-Disposition",
		attachment(logger.JoinStrings(logger.StringToSlug(s.Title), ".zip")),
	)
	c.Status(http.StatusOK)

	zw := zip.NewWriter(c.Writer)

	for fileIndex := range files {
		f := files[fileIndex]
		name, err := filepath.Rel(base, f.Location)

		if err != nil || strings.HasPrefix(name, "..") {
			name = filepath.Base(f.Location)
		}

		if err := zipFile(zw, f.Location, filepath.ToSlash(name)); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("file", f.Location).Msg("Share link: ZIP")

			return
		}
	}

	zw.Close()
}

// HandleShareCover is the entry's cover (/share/:token/cover).
func HandleShareCover(c *gin.Context) {
	s, _ := shareOf(c)
	if s == nil || !shareUnlocked(c, s) {
		return
	}

	setClientSession(c, adminAccess)

	dbID := loadLibraryItemDbID(s)

	// A movie of a collection link.
	if raw := c.Query("entry"); raw != "" {
		sel, _ := mediaShareOf(s)
		id, err := strconv.ParseUint(raw, 10, strconv.IntSize)
		k := libKindByType(s.Kind)

		if err != nil || k == nil || !slices.Contains(sel.Entries, uint(id)) {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		id64 := id
		if it := loadLibraryItem(k, &id64); it != nil {
			dbID = it.DbID
		}
	}

	c.Params = gin.Params{
		{Key: "type", Value: s.Kind},
		{Key: "id", Value: strconv.FormatUint(uint64(dbID), 10)},
	}
	HandleLibraryCover(c)
}

// loadLibraryItemDbID is the metadata id of the link's entry (covers are
// stored by it).
func loadLibraryItemDbID(s *database.ShareLink) uint {
	k := libKindByType(s.Kind)
	id := uint64(s.EntryID)

	if it := loadLibraryItem(k, &id); it != nil {
		return it.DbID
	}

	return 0
}

// renderAccountShares is My Account's list of the account's own links.
func renderAccountShares(c *gin.Context, csrf string) gomponents.Node {
	return html.Div(html.Class("card mt-3"), html.Div(
		html.Class("card-body"),
		html.H5(
			html.Class("card-title"),
			html.I(html.Class("fa-solid fa-share-nodes me-2")),
			gomponents.Text(t("My share links")),
		),
		html.P(html.Class("small text-muted"), gomponents.Text(
			t(
				"Links you created with the share button of a title or of pictures. Anyone with a link can open it until it expires.",
			),
		)),
		html.Div(html.ID("sharesContent"), renderShares(c, csrf, accName(accessOf(c)), false)),
	))
}
