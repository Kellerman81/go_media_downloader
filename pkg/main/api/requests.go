package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// A requestinguser's Add Media call isn't run: it is stored in
// media_requests with the title, year and external id it names, and run
// (as the approving admin) when an admin approves it on the Requests page.

// requestListField is the form field naming the target list, per kind.
var requestListField = map[string][]string{
	"movie":     {"movie_list", "manualMovie_list"},
	"series":    {"series_list", "manualSeries_list"},
	"comic":     {"comic_list"},
	"book":      {"book_list", "manualBook_list"},
	"audiobook": {"audiobook_list", "manualAudiobook_list"},
	"album":     {"music_list"},
}

// requestQualityField is the form field naming the quality profile, per
// kind (the others take the list's).
var requestQualityField = map[string][]string{
	"movie":     {"movie_quality_profile", "manualMovie_quality_profile"},
	"series":    {"series_quality_profile"},
	"book":      {"book_quality_profile", "manualBook_quality_profile"},
	"audiobook": {"audiobook_quality_profile", "manualAudiobook_quality_profile"},
}

// requestHandlers are the Add Media handlers by route, to run a request's
// call when it is approved.
var requestHandlers = make(map[string]gin.HandlerFunc)

// postRequestable registers an Add Media route whose calls are requests
// for non-admins.
func postRequestable(r gin.IRoutes, path, kind string, h gin.HandlerFunc) {
	requestHandlers[path] = h
	r.POST(path, requestable(kind, path, h))
}

// bufferedWriter holds a handler's response so it can be changed before it
// is sent.
type bufferedWriter struct {
	gin.ResponseWriter
	body   bytes.Buffer
	status int
}

func (w *bufferedWriter) WriteHeader(code int)              { w.status = code }
func (w *bufferedWriter) WriteHeaderNow()                   {}
func (w *bufferedWriter) Write(b []byte) (int, error)       { return w.body.Write(b) }
func (w *bufferedWriter) WriteString(s string) (int, error) { return w.body.WriteString(s) }
func (w *bufferedWriter) Status() int                       { return w.status }
func (w *bufferedWriter) Written() bool                     { return w.body.Len() > 0 }
func (w *bufferedWriter) Size() int                         { return w.body.Len() }

// requestable wraps an Add Media handler of one kind: an admin's call runs
// it, a non-admin's (with the request feature) is stored as a request.
func requestable(kind, route string, h gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		acc := accessOf(c)
		if acc.Admin() {
			h(c)

			return
		}

		if err := c.Request.ParseForm(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

			return
		}

		form := c.Request.PostForm
		form.Del("csrf_token")

		var listname string

		items := requestListField[kind]
		for itemIndex := range items {
			f := items[itemIndex]
			if v := strings.TrimSpace(form.Get(f)); v != "" {
				listname = v
			}
		}

		if listname == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Select a list first")})

			return
		}

		if route == bookAddRoute && bookIDsFromForm(form).externalID() == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": bookIDRequiredText()})

			return
		}

		title, year, external := requestInfo(kind, form)
		if title == "" {
			title = external
		}

		r := database.MediaRequest{
			Username:   acc.Name,
			Kind:       kind,
			Listname:   listname,
			Title:      title,
			Year:       year,
			ExternalID: external,
			AddRoute:   route,
			AddForm:    form.Encode(),
		}
		if err := database.AddMediaRequest(&r); err != nil {
			msg := err.Error()
			if errors.Is(err, database.ErrRequestOpen) {
				msg = tf("%s is requested already: an admin has to approve it.", title)
			}

			c.JSON(http.StatusConflict, gin.H{"error": msg})

			return
		}

		notifyAccountEvent(
			c,
			providers.EventRequested,
			"/admin/inbox#inbox-requests",
			&accountEvent{List: listname, User: acc.Name, Type: kind, Title: title},
		)
		c.JSON(http.StatusOK, gin.H{
			"success": tf("Requested: %s. An admin has to approve it before it is added.", title),
		})
	}
}

// requestInfo is the title, year and external id ("source:id") an Add
// Media call names. The searches' add buttons send request_title and
// request_year with the id; the manual forms and comics have their own
// fields, an album its release.
func requestInfo(kind string, form url.Values) (string, int, string) {
	first := func(fields ...string) string {
		for fieldIndex := range fields {
			f := fields[fieldIndex]
			if v := strings.TrimSpace(form.Get(f)); v != "" {
				return v
			}
		}

		return ""
	}

	title := first("request_title", "manualMovie_title", "manualSeries_seriename",
		"manualBook_title", "manualAudiobook_title", "name")
	yearText := first("request_year", "manualMovie_year", "manualBook_year", "year",
		"manualSeries_firstaired")

	if len(yearText) > 4 {
		yearText = yearText[:4] // a first-aired date
	}

	year, _ := strconv.Atoi(yearText)

	if kind == "book" {
		if external := bookIDsFromForm(form).externalID(); external != "" {
			return title, year, external
		}
	}

	var external string

	switch {
	case form.Get("tmdb_id") != "":
		external = logger.JoinStrings("tmdb:", form.Get("tmdb_id"))
	case form.Get("manualMovie_imdb_id") != "":
		external = logger.JoinStrings("imdb:", form.Get("manualMovie_imdb_id"))
	case form.Get("manualSeries_thetvdb_id") != "":
		external = logger.JoinStrings("tvdb:", form.Get("manualSeries_thetvdb_id"))
	case form.Get("openlibrary_id") != "":
		external = logger.JoinStrings("openlibrary:", form.Get("openlibrary_id"))
	case first("isbn", "manualBook_isbn") != "":
		external = logger.JoinStrings("isbn:", first("isbn", "manualBook_isbn"))
	case first("asin", "manualAudiobook_asin") != "":
		external = logger.JoinStrings("asin:", first("asin", "manualAudiobook_asin"))
	case form.Get("mbid") != "":
		external = logger.JoinStrings("musicbrainz:", form.Get("mbid"))
	case form.Get("cv") != "":
		external = logger.JoinStrings("comicvine:", form.Get("cv"))
	case form.Get("anilist") != "":
		external = logger.JoinStrings("anilist:", form.Get("anilist"))
	}

	if rel := form.Get("release"); kind == "album" && rel != "" {
		var r apiexternal_v2.ReleaseSearchResult

		if json.Unmarshal([]byte(rel), &r) == nil {
			title = r.Title
			if len(r.Artists) > 0 {
				title = logger.JoinStrings(r.Artists[0].Name, " - ", r.Title)
			}

			year = r.ReleaseYear
			if year == 0 && !r.ReleaseDate.IsZero() {
				year = r.ReleaseDate.Year()
			}

			switch {
			case r.MusicBrainzID != "":
				external = logger.JoinStrings("musicbrainz:", r.MusicBrainzID)
			case r.ID != "":
				external = logger.JoinStrings(string(r.ProviderType), ":", r.ID)
			}
		}
	}

	return title, year, external
}

// requestExternalURL is the page of a request's external id ("" none).
func requestExternalURL(kind, external string) string {
	src, id, ok := strings.Cut(external, ":")
	if !ok || id == "" {
		return ""
	}

	id = url.PathEscape(id)

	switch src {
	case "tmdb":
		if kind == "series" {
			return logger.JoinStrings("https://www.themoviedb.org/tv/", id)
		}

		return logger.JoinStrings("https://www.themoviedb.org/movie/", id)

	case "imdb":
		return logger.JoinStrings("https://www.imdb.com/title/", id, "/")
	case "tvdb":
		return logger.JoinStrings("https://thetvdb.com/?tab=series&id=", id)
	case "openlibrary":
		return logger.JoinStrings("https://openlibrary.org", openLibraryBookPath(id))
	case "isbn":
		return logger.JoinStrings("https://openlibrary.org/isbn/", id)
	case "goodreads":
		return logger.JoinStrings("https://www.goodreads.com/book/show/", id)
	case "asin":
		return logger.JoinStrings("https://www.audible.com/pd/", id)
	case "musicbrainz":
		return logger.JoinStrings("https://musicbrainz.org/release/", id)
	case "comicvine":
		return logger.JoinStrings("https://comicvine.gamespot.com/volume/4050-", id, "/")
	case "anilist":
		return logger.JoinStrings("https://anilist.co/manga/", id)
	}

	return ""
}

// runRequest runs a pending request's Add Media call as the approving
// admin, into listname with quality ("" keeps the call's), and returns the
// entry it created.
func runRequest(c *gin.Context, r *database.MediaRequest, listname, quality string) (uint, error) {
	route := requestRoute(r)

	h := requestHandlers[route]
	if h == nil {
		return 0, fmt.Errorf("unknown add call %s", r.AddRoute)
	}

	form, err := url.ParseQuery(r.AddForm)
	if err != nil {
		return 0, err
	}

	if route == bookAddRoute && bookIDsFromForm(form).externalID() == "" {
		ids := bookIDsFromReference(r.ExternalID)
		if ids.externalID() == "" {
			ids = bookIDsFromReference(c.PostForm("book_identifier"))
		}

		if ids.externalID() == "" {
			return 0, errors.New(bookIDRequiredText())
		}

		ids.put(form)
	}

	items := requestListField[r.Kind]
	for itemIndex := range items {
		f := items[itemIndex]
		if form.Has(f) {
			form.Set(f, listname)
		}
	}

	if route == bookAddRoute && (quality != "" || c.Request.PostForm.Has("quality")) {
		form.Set("book_quality_profile", quality)
	}

	if quality != "" {
		values := requestQualityField[r.Kind]
		for valueIndex := range values {
			f := values[valueIndex]
			if form.Has(f) {
				form.Set(f, quality)
			}
		}
	}

	req, err := http.NewRequestWithContext(
		c.Request.Context(),
		http.MethodPost,
		route,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return 0, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	before := database.MaxEntryID(r.Kind)

	run := c.Copy()

	run.Request = req

	buf := &bufferedWriter{ResponseWriter: c.Writer, status: http.StatusOK}

	run.Writer = buf

	h(run)

	var reply struct {
		Error   string `json:"error"`
		EntryID uint   `json:"entry_id"`
	}

	if json.Unmarshal(buf.body.Bytes(), &reply) == nil {
		if reply.Error != "" {
			return 0, errors.New(reply.Error)
		}

		if buf.status == http.StatusOK && reply.EntryID != 0 {
			return reply.EntryID, nil
		}
	}

	ids := database.NewEntryIDs(r.Kind, &before, &listname)
	if len(ids) > 0 {
		return ids[0], nil
	}

	return 0, fmt.Errorf("nothing was added to %s (HTTP %d)", listname, buf.status)
}

func renderRequests(csrf, alert string) gomponents.Node {
	reqs := database.GetMediaRequests()
	if len(reqs) == 0 {
		return html.Div(
			gomponents.Raw(alert),
			html.P(html.Class("text-muted"), gomponents.Text("No open requests.")),
		)
	}

	button := func(action, class, icon, label string, id uint, confirm string) gomponents.Node {
		return html.Button(
			html.Type("button"),
			html.Class(logger.JoinStrings("btn btn-sm ", class, " me-1")),
			hx.Post(
				logger.JoinStrings("/admin/requests/", action),
			),
			hx.Vals(logger.JoinStrings(`{"id": "`, strconv.FormatUint(uint64(id), 10), `"}`)),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target("#requestsContent"),
			hx.Swap("innerHTML"),
			gomponents.If(confirm != "", hx.Confirm(confirm)),
			html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
			gomponents.Text(label),
		)
	}

	qualities := getQualityProfileNames()

	rows := make([]gomponents.Node, 0, len(reqs))
	for requestIndex := range reqs {
		r := &reqs[requestIndex]
		k := libKindByType(r.Kind)
		rowID := logger.JoinStrings("req", strconv.FormatUint(uint64(r.ID), 10))

		label := r.Title
		if r.Year > 0 {
			label = logger.JoinStrings(label, " (", strconv.Itoa(r.Year), ")")
		}

		title := gomponents.Text(label)

		switch u := requestExternalURL(r.Kind, r.ExternalID); {
		case r.Pending() && u != "":
			title = html.A(
				html.Href(u),
				html.Target("_blank"),
				html.Rel("noopener noreferrer"),
				html.Title(r.ExternalID),
				gomponents.Text(label),
				html.I(html.Class("fa-solid fa-arrow-up-right-from-square ms-1 small")),
			)

		case !r.Pending() && k != nil:
			title = html.A(
				html.Href(
					logger.JoinStrings(
						"/library#",
						r.Kind,
						"/",
						strconv.FormatUint(uint64(r.EntryID), 10),
					),
				),
				gomponents.Text(label),
			)
		}

		pendingBook := r.Pending() && requestRoute(r) == bookAddRoute
		rowQualities := qualities

		if pendingBook {
			if cfg, _ := findBookCfgpAndListID(r.Listname); cfg != nil {
				rowQualities = configQualityProfiles(cfg)
			}
		}

		var bookIdentifier gomponents.Node

		if pendingBook && bookIDsFromReference(r.ExternalID).externalID() == "" {
			if form, err := url.ParseQuery(
				r.AddForm,
			); err == nil &&
				bookIDsFromForm(form).externalID() == "" {
				bookIdentifier = html.Input(
					html.Type("text"),
					html.Class("form-control form-control-sm mt-1"),
					html.Name(
						"book_identifier",
					),
					html.Placeholder("OpenLibrary ID, ISBN or goodreads:ID"),
					gomponents.Attr("aria-label", "Book identifier"),
				)
			}
		}

		rows = append(rows, html.Tr(html.ID(rowID),
			html.Td(html.Class("small text-muted"), gomponents.Text(shortTime(r.CreatedAt))),
			html.Td(gomponents.Text(r.Username)),
			html.Td(gomponents.Text(r.Kind)),
			html.Td(title, bookIdentifier),
			html.Td(requestListSelect(r)),
			html.Td(requestQualitySelect(rowQualities, requestQuality(r), pendingBook)),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-success me-1"),
					hx.Post(
						"/admin/requests/approve",
					),
					hx.Vals(
						logger.JoinStrings(`{"id": "`, strconv.FormatUint(uint64(r.ID), 10), `"}`),
					),
					hx.Include(
						logger.JoinStrings(
							"#",
							rowID,
							" select, #",
							rowID,
							" input[name=book_identifier]",
						),
					),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#requestsContent"),
					hx.Swap("innerHTML"),
					html.I(html.Class("fa-solid fa-check me-1")),
					gomponents.Text("Approve"),
				),
				button(
					"reject",
					"btn-outline-danger",
					"fa-xmark",
					"Reject",
					r.ID,
					map[bool]string{true: logger.JoinStrings("Reject the request for ", r.Title, "?"), false: logger.JoinStrings("Remove ", r.Title, " from ", r.Listname, "?")}[r.Pending()],
				),
			)))
	}

	return html.Div(
		gomponents.Raw(alert),
		html.Div(
			html.Class("table-responsive"),
			html.Table(
				html.Class("table table-sm align-middle"),
				html.THead(
					html.Tr(
						html.Th(gomponents.Text("Requested")),
						html.Th(gomponents.Text("By")),
						html.Th(gomponents.Text("Type")),
						html.Th(
							gomponents.Text("Title"),
						),
						html.Th(gomponents.Text("List")),
						html.Th(gomponents.Text("Quality")),
						html.Th(),
					),
				),
				html.TBody(gomponents.Group(rows)),
			),
		),
	)
}

func requestFromForm(c *gin.Context) (*database.MediaRequest, bool) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		return nil, false
	}

	r, err := database.GetMediaRequest(new(uint(id)))

	return r, err == nil && r.ID != 0
}

func requestsReply(c *gin.Context, msg, level string) {
	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		renderComponentToString(renderRequests(getCSRFToken(c), renderAlert(msg, level))),
	)
}

// HandleRequestApprove lets a requested entry be searched (/admin/requests/approve).
func HandleRequestApprove(c *gin.Context) {
	r, ok := requestFromForm(c)
	if !ok {
		requestsReply(c, "The request no longer exists.", "warning")

		return
	}

	listname, quality := strings.TrimSpace(
		c.PostForm("list"),
	), strings.TrimSpace(
		c.PostForm("quality"),
	)

	if listname != "" &&
		!slices.ContainsFunc(
			requestGroupLists(r),
			func(l string) bool { return strings.EqualFold(l, listname) },
		) {
		requestsReply(
			c,
			logger.JoinStrings(
				"Not approved: ",
				listname,
				" is not a list of the media group of ",
				r.Listname,
				".",
			),
			"danger",
		)

		return
	}

	if _, ok := config.GetSettingsQualityOk(quality); quality != "" && !ok {
		requestsReply(
			c,
			logger.JoinStrings(
				"Not approved: the quality profile ",
				quality,
				" is not configured.",
			),
			"danger",
		)

		return
	}

	where := ""
	if listname != "" && !strings.EqualFold(listname, r.Listname) {
		where = logger.JoinStrings(" (moved to ", listname, ")")
	}

	// A request made since migration 57: its entry is created now.
	if r.Pending() {
		target := cmp.Or(listname, r.Listname)

		entry, err := runRequest(c, r, target, quality)
		if err != nil {
			requestsReply(c, logger.JoinStrings("Not approved: ", err.Error()), "danger")

			return
		}

		if err := database.SetRequestEntry(r, &entry, &target); err != nil {
			requestsReply(c, logger.JoinStrings("Not approved: ", err.Error()), "danger")

			return
		}

		listname = ""
	}

	if err := database.ApproveMediaRequest(r, &listname, &quality); err != nil {
		requestsReply(c, logger.JoinStrings("Not approved: ", err.Error()), "danger")

		return
	}

	providers.NotifyUserMail(
		&r.Username,
		providers.EventRequest,
		new(logger.JoinStrings("Request approved: ", r.Title)),
		new(
			logger.JoinStrings(
				r.Title,
				" was approved and will be searched. You get another message once it was downloaded.",
			),
		),
		new(
			logger.JoinStrings("/library#", r.Kind, "/", strconv.FormatUint(uint64(r.EntryID), 10)),
		),
		"request_approved",
		map[string]any{"Item": r.Title},
	)
	requestsReply(
		c,
		logger.JoinStrings(
			r.Title,
			" approved",
			where,
			": it is searched with the next scheduled search.",
		),
		"success",
	)
}

// HandleRequestReject removes a requested entry from its list (/admin/requests/reject).
func HandleRequestReject(c *gin.Context) {
	r, ok := requestFromForm(c)
	if !ok {
		requestsReply(c, "The request no longer exists.", "warning")

		return
	}

	// An older request's entry exists already.
	if k := libKindByType(r.Kind); k != nil && r.EntryID != 0 {
		if err := deleteLibraryEntry(k, new(uint64(r.EntryID))); err != nil {
			requestsReply(c, logger.JoinStrings("Not removed: ", err.Error()), "danger")

			return
		}
	}

	// Without closing it the request stays open, and declining it again
	// would mail the account a second time.
	if err := database.CloseMediaRequest(&r.ID); err != nil {
		requestsReply(c, logger.JoinStrings("Not rejected: ", err.Error()), "danger")

		return
	}

	providers.NotifyUserMail(
		&r.Username,
		providers.EventRequest,
		new(logger.JoinStrings("Request declined: ", r.Title)),
		new(logger.JoinStrings(r.Title, " was declined by an admin.")),
		new(""),
		"request_declined",
		map[string]any{"Item": r.Title},
	)

	if r.EntryID == 0 {
		requestsReply(c, logger.JoinStrings(r.Title, " rejected."), "success")

		return
	}

	requestsReply(
		c,
		logger.JoinStrings(r.Title, " rejected and removed from ", r.Listname, "."),
		"success",
	)
}

// requestQuality is the quality profile a request's entry has or gets.
func requestQuality(r *database.MediaRequest) string {
	if !r.Pending() {
		return database.RequestEntryQuality(r)
	}

	form, _ := url.ParseQuery(r.AddForm)
	items := requestQualityField[r.Kind]

	for itemIndex := range items {
		f := items[itemIndex]
		if v := form.Get(f); v != "" {
			return v
		}
	}

	return ""
}

// requestGroupLists are the lists of the media group a request's list
// belongs to: a list of another group isn't searched by this one, so the
// request stays in its group. Just its own list when the group is gone.
func requestGroupLists(r *database.MediaRequest) []string {
	prefix := requestConfigPrefix[r.Kind]

	cfgp, listid := findCfgpAndListID(
		r.Listname,
		logger.JoinStrings(prefix, "_"),
		mediaEntriesForKind(prefix),
	)
	if cfgp == nil || listid < 0 {
		return []string{r.Listname}
	}

	lists := make([]string, len(cfgp.Lists))
	for listIndex := range cfgp.Lists {
		lists[listIndex] = cfgp.Lists[listIndex].Name
	}

	return lists
}

// requestListSelect picks the list of the request's media group it goes
// to; its own list preselected.
func requestListSelect(r *database.MediaRequest) gomponents.Node {
	lists := requestGroupLists(r)

	opts := make([]gomponents.Node, 0, len(lists))
	for listIndex := range lists {
		l := lists[listIndex]

		opts = append(
			opts,
			html.Option(
				html.Value(l),
				gomponents.If(strings.EqualFold(l, r.Listname), html.Selected()),
				gomponents.Text(l),
			),
		)
	}

	return html.Select(
		html.Class("form-select form-select-sm"),
		html.Name("list"),
		gomponents.Attr("aria-label", "List"),
		gomponents.Group(opts),
	)
}

// requestQualitySelect picks the quality profile; the request's choice is preselected.
func requestQualitySelect(names []string, current string, listDefault bool) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(names)+1)
	if listDefault {
		opts = append(
			opts,
			html.Option(html.Value(""), gomponents.If(current == "", html.Selected()),
				gomponents.Text("List default")),
		)
	}

	if current != "" && !slices.Contains(names, current) {
		opts = append(
			opts,
			html.Option(html.Value(current), html.Selected(), gomponents.Text(current)),
		)
	}

	for nameIndex := range names {
		n := names[nameIndex]

		opts = append(
			opts,
			html.Option(
				html.Value(n),
				gomponents.If(n == current, html.Selected()),
				gomponents.Text(n),
			),
		)
	}

	return html.Select(
		html.Class("form-select form-select-sm"),
		html.Name("quality"),
		gomponents.Attr("aria-label", "Quality profile"),
		gomponents.Group(opts),
	)
}

// requestRoute is a request's Add Media route. Requests stored before the
// web pages moved out of /api (2026-12) name it below /admin.
func requestRoute(r *database.MediaRequest) string {
	return strings.TrimPrefix(r.AddRoute, "/admin")
}
