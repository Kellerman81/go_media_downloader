package api

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// userAccess is what the logged-in account may do: admins everything,
// other accounts view and play the media groups they were given, plus
// their features (search, request, download, requestdelete; the role
// pre-sets them).
type userAccess struct {
	Name     string
	Role     string
	Groups   []string // media configs (movie_DE); not used for admins
	Features []string // database.Feature*; not used for admins
	// Shares: parts of media groups the account doesn't have as a whole
	// (account_shares; access_shares.go).
	Shares []database.AccountShare
	// App: the request comes from the desktop player (app mode, gmd_app
	// cookie): only the end-user pages, compact layout.
	App bool
	// TV: a TV's browser (TV mode, gmd_tv cookie): app mode for the remote
	// control.
	TV bool
	// AgeLimited: the account sees movies and series only up to MaxAge
	// (users.max_age; access_age.go).
	AgeLimited bool
	MaxAge     int
}

var adminAccess = &userAccess{Name: DefaultUsername, Role: database.RoleAdmin}

// accessOf returns the access of the request's session; none (no groups,
// no rights) without one.
func accessOf(c *gin.Context) *userAccess {
	acc := &userAccess{}

	if v, ok := c.Get("session"); ok {
		if s, ok := v.(*Session); ok {
			acc = s.access()
			if !acc.Admin() && acc.Name != "" {
				acc.Shares = sharesOfAccount(&acc.Name)
				acc.setAgeLimit()
			}
		}
	}

	acc.App = appMode(c)
	acc.TV = tvMode(c)

	return acc
}

func (a *userAccess) Admin() bool { return a.Role == database.RoleAdmin }

// Has reports whether the account has the feature (admins have all).
func (a *userAccess) Has(feature string) bool {
	return a.Admin() || slices.Contains(a.Features, feature)
}

// CanSearch: may start searches and downloads.
func (a *userAccess) CanSearch() bool { return a.Has(database.FeatureSearch) }

// CanRequest: may add new media to the wanted lists.
func (a *userAccess) CanRequest() bool { return a.Has(database.FeatureRequest) }

// CanDownload: may download media files.
func (a *userAccess) CanDownload() bool { return a.Has(database.FeatureDownload) }

// CanUseApps: may log in from apps and devices.
func (a *userAccess) CanUseApps() bool { return a.Has(database.FeatureApps) }

// CanUpload: may upload pictures into an album of its own.
func (a *userAccess) CanUpload() bool { return a.Has(database.FeatureUpload) }

// CanShare: may create temporary share links of what it may see.
func (a *userAccess) CanShare() bool { return a.Has(database.FeatureShare) }

// CanEditPhotos: may use the picture editor and save edited pictures and
// frames of live photos as new pictures.
func (a *userAccess) CanEditPhotos() bool { return a.Has(database.FeaturePhotoEdit) }

// CanSeePhotoInfo: may see where and with which camera a picture was taken.
func (a *userAccess) CanSeePhotoInfo() bool { return a.Has(database.FeaturePhotoInfo) }

// CanReport: may report files as wrong (requestdelete).
func (a *userAccess) CanReport() bool { return a.Has(database.FeatureRequestDelete) }

// AllowsGroup reports whether the account may see the media config, as a
// whole or a share of it (the listings then filter by the share).
func (a *userAccess) AllowsGroup(name string) bool {
	return a.wholeGroup(name) || len(a.sharesOf(name)) > 0
}

// Lists are the list names of the media groups the account has as a whole
// (nil for admins: all); shared parts of groups aren't in them.
func (a *userAccess) Lists() []string {
	if a.Admin() {
		return nil
	}

	var out []string

	items := a.Groups
	for itemIndex := range items {
		g := items[itemIndex]
		cfgp := config.GetSettingsMedia(g)

		if cfgp == nil {
			continue
		}

		for listIndex := range cfgp.Lists {
			out = append(out, cfgp.Lists[listIndex].Name)
		}
	}

	return out
}

// AllowsList reports whether the list belongs to an allowed media group.
func (a *userAccess) AllowsList(listname string) bool {
	return a.Admin() ||
		slices.ContainsFunc(
			a.Lists(),
			func(l string) bool { return strings.EqualFold(l, listname) },
		)
}

// entryTable is the list entry table of a media kind (movies, series, ...).
func (k *libKind) entryTable() string {
	t, _, _ := strings.Cut(k.From, " ")
	return t
}

// dbColumn is the list entry column referencing the metadata row
// (dbmovie_id, ...).
func (k *libKind) dbColumn() string {
	return logger.JoinStrings(strings.TrimSuffix(k.DbTable, "s"), "_id")
}

// allowsEntry reports whether the list entry (movies.id, series.id, ...)
// belongs to an allowed media group.
func (a *userAccess) allowsEntry(k *libKind, id any) bool {
	if a.Admin() {
		return true
	}

	cond, args := a.entryCond(k, "e")

	return database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"SELECT EXISTS(SELECT 1 FROM ",
			k.entryTable(),
			" e WHERE e.id = ? AND ",
			cond,
			")",
		),
		append([]any{id}, args...)...)
}

// allowsDB reports whether a metadata row (dbmovies.id, ...) has a list
// entry in an allowed media group; it may have entries in several groups.
func (a *userAccess) allowsDB(k *libKind, dbID any) bool {
	if a.Admin() {
		return true
	}

	cond, args := a.entryCond(k, "e")

	return database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"SELECT EXISTS(SELECT 1 FROM ",
			k.entryTable(),
			" e WHERE e.",
			k.dbColumn(),
			" = ? AND ",
			cond,
			")",
		),
		append([]any{dbID}, args...)...)
}

// allowsFile reports whether a file row (movie_files.id, ...) belongs to a
// list entry of an allowed media group.
func (a *userAccess) allowsFile(k *libKind, fileID any) bool {
	if a.Admin() {
		return true
	}

	cond, args := a.entryCond(k, "e")

	return database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"SELECT EXISTS(SELECT 1 FROM ",
			k.Files,
			" f INNER JOIN ",
			k.entryTable(),
			" e ON e.id = f.",
			k.FilesFK,
			" WHERE f.id = ? AND ",
			cond,
			")",
		),
		append([]any{fileID}, args...)...)
}

// allowsEpisode reports whether a serie_episodes row belongs to an allowed
// media group.
func (a *userAccess) allowsEpisode(episodeID any) bool {
	if a.Admin() {
		return true
	}

	cond, args := a.entryCond(libKindByType("series"), "e")

	return database.Getdatarow[bool](
		false,
		logger.JoinStrings(
			"SELECT EXISTS(SELECT 1 FROM serie_episodes se INNER JOIN series e ON e.id = se.serie_id WHERE se.id = ? AND ",
			cond,
			")",
		),
		append([]any{episodeID}, args...)...)
}

// userPaths are the pages and calls every account may use (GET and HEAD, by path or
// path prefix ending in "/"); their handlers limit the data to the
// account's media groups.
var userPaths = []string{
	"/library",
	"/library/grid",
	"/library/item",
	"/library/random",
	"/library/filters",
	"/library/links",
	"/library/playlist",
	"/library/trailer",
	"/library/extras",
	"/library/playlists",
	"/library/playlists/",
	"/library/playall",
	"/library/party",
	"/library/cover/",
	"/library/thumb/",
	"/library/artist-image/",
	"/library/read/",
	"/library/comic/", // the handlers check the account's media groups
	"/library/play/",
	"/library/download/",
	"/library/download-entry/", // the handlers check the download feature
	"/library/continue-rows",
	"/library/suggest-row",
	"/library/entry-menu",
	"/library/set-menu",
	"/photos",
	"/photos/", // the handlers check the picture groups; changes are admins only
	"/games",
	"/games/", // the handlers check the game groups; changes are admins only
	"/calendar",
	"/calendar/content",
	"/calendar/events",
	"/calendar/day-events",
	"/calendar/ical",
	"/help",
	"/help/wiki",
	"/help/wiki/", // the handler limits other accounts to the user guide
}

// requestPaths are the "Add media" page and its search and add calls.
// Only additions of one search result: they become requests an admin
// approves. The bulk additions (an author's books, an artist's albums, a
// music series) and manual entries stay with admins.
var requestPaths = []string{
	"/metadata-search",
	"/search/",
	"/add/movie",
	"/add/series",
	"/add/book",
	"/add/audiobook",
	"/add/album",
	"/add/comic",
}

// requestListFields are the form fields the Add Media calls name their
// target list in, with its media kind (mediaEntriesForKind).
var requestListFields = map[string]string{
	"movie_list": "movie", "manualMovie_list": "movie",
	"series_list": "serie", "manualSeries_list": "serie",
	"book_list": "book", "manualBook_list": "book",
	"audiobook_list": "audiobook", "manualAudiobook_list": "audiobook",
	"music_list": "music",
	"comic_list": "comic",
}

// allowsRequestTarget reports whether an add call names only lists of the
// account's media groups. A list resolves to its media group the way the
// add handlers resolve it (findCfgpAndListID); a call naming none is
// refused.
func (a *userAccess) allowsRequestTarget(c *gin.Context) bool {
	if a.Admin() {
		return true
	}

	found := false

	for field, kind := range requestListFields {
		name := c.PostForm(field)
		if name == "" {
			continue
		}

		// Only the group's default list, the one Add Media offers them.
		cfgp, listid := findCfgpAndListID(
			name,
			logger.JoinStrings(kind, "_"),
			mediaEntriesForKind(kind),
		)
		if cfgp == nil || listid < 0 || !a.wholeGroup(cfgp.NamePrefix) ||
			!strings.EqualFold(cfgp.Lists[listid].Name, defaultRequestList(cfgp)) {
			return false
		}

		found = true
	}

	return found
}

func pathIn(path string, paths []string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		return path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p))
	})
}

// allowsPath reports whether the account may call the admin path at all.
func (a *userAccess) allowsPath(method, path string) bool {
	switch {
	case a.Admin():
		return true
	case path == "/account", strings.HasPrefix(path, "/account/"):
		return true // own password, settings, messages and mail address
	case method == http.MethodPost && (path == "/games/played" || path == "/games/favorite" ||
		path == "/photos/favorite"):
		return true // the handlers check the group; favorites are the account's own
	case method == http.MethodPost && path == "/games/wanted/add":
		return a.CanRequest()
	case method == http.MethodPost && path == "/library/comic/progress":
		return true // the handler checks the file
	case method == http.MethodPost && (path == "/library/play/fx" ||
		(strings.HasPrefix(path, "/photos/fx/") && !strings.HasSuffix(path, "/save"))):
		return true // the account's own filter settings; the handlers check the file
	case method == http.MethodPost && ((strings.HasPrefix(path, "/photos/fx/") && strings.HasSuffix(path, "/save")) ||
		strings.HasPrefix(path, "/photos/live/") || strings.HasPrefix(path, "/photos/edit/")):
		return a.CanEditPhotos() // the handlers check the picture
	case method == http.MethodPost && (path == "/library/play/progress" || path == "/library/watched" ||
		path == "/library/watched-entry" || path == "/library/read/progress" ||
		path == "/library/continue-drop" || path == "/library/rate" ||
		path == "/library/suggest-drop"):
		return true
	case method == http.MethodPost && strings.HasPrefix(path, "/library/playlists/"):
		return true // own playlists only: the handlers check the owner and the entries
	case method == http.MethodPost && strings.HasPrefix(path, "/library/party/"):
		return a.CanShare() // the handlers check that the party is the account's own
	case method == http.MethodPost && path == "/library/report":
		return a.CanReport()
	case method == http.MethodPost && (path == "/admin/shares/create" || path == "/admin/shares/delete" || path == "/photos/share"):
		return a.CanShare() // the handlers check the entry, the pictures and the link's owner
	case method == http.MethodPost && path == "/photos/upload":
		return a.CanUpload() // the handler checks the group's upload folder
	case (method == http.MethodGet || method == http.MethodHead) && pathIn(path, userPaths):
		return true
	case path == "/admin/proxy":
		return a.CanSearch() // the proxied path is checked by the proxy
	case pathIn(path, requestPaths):
		return a.CanRequest()
	}

	return false
}

// addsMedia reports whether the call adds media (needs allowsRequestTarget).
func addsMedia(path string) bool {
	return strings.HasPrefix(path, "/add/")
}

// authorizeAccount keeps non-admin accounts on the pages of their role: a
// page load elsewhere goes to the Library, anything else gets 403.
func authorizeAccount(c *gin.Context) {
	a := accessOf(c)
	if a.allowsPath(c.Request.Method, c.Request.URL.Path) &&
		(!addsMedia(c.Request.URL.Path) || a.allowsRequestTarget(c)) {
		return
	}

	if c.Request.Method == http.MethodGet && c.GetHeader("HX-Request") == "" &&
		c.GetHeader("X-Requested-With") == "" {
		c.Redirect(http.StatusFound, homePath(a))
	} else {
		c.String(http.StatusForbidden, "not allowed for this account")
	}

	c.Abort()
}

// calendarEvents keeps the calendar entries of the account's media groups;
// an event left without entries is dropped.
func (a *userAccess) calendarEvents(events []calendarEvent) []calendarEvent {
	if a.Admin() {
		return events
	}

	lists := a.Lists()
	allowed := func(en calendarEntry) bool {
		return slices.ContainsFunc(
			lists,
			func(l string) bool { return strings.EqualFold(l, en.List) },
		)
	}

	today := calendarToday()
	out := events[:0]

	for eventIndex := range events {
		e := events[eventIndex]
		if !slices.ContainsFunc(e.Entries, func(en calendarEntry) bool { return !allowed(en) }) {
			out = append(out, e)
			continue
		}

		e.Entries = slices.DeleteFunc(
			slices.Clone(e.Entries),
			func(en calendarEntry) bool { return !allowed(en) },
		)
		if len(e.Entries) == 0 {
			continue
		}

		e.settle(today)

		out = append(out, e)
	}

	return out
}

// playFileFor is playFile for the request's :kind/:id, when the file
// belongs to one of the account's media groups.
func playFileFor(c *gin.Context) (string, playKind, bool) {
	kind, id := c.Param("kind"), c.Param("id")

	if p := currentSharePlayback(c); p != nil {
		pk, ok := playKinds[kind]
		return p.file.Location, pk, ok && kind == libPlayKinds[p.kind.Type] && id == p.fileID()
	}

	n, err := strconv.ParseUint(id, 10, 64)

	// A video of a picture folder: the account's picture groups decide.
	if kind == "picture" {
		p, perr := database.GetPicture(new(uint(n)))
		if err != nil || perr != nil || p == nil || p.ID == 0 || !photos.IsVideo(p.Location) ||
			!accessOf(c).allowsPicture(p) {
			return "", playKind{}, false
		}

		return p.Location, playKinds[kind], true
	}

	if k := libKindByType(
		playLibKinds[kind],
	); err != nil || k == nil ||
		!accessOf(c).allowsFile(k, &n) {
		return "", playKind{}, false
	}

	return playFile(kind, id)
}

// userProxySearches are the proxy paths a searching account may use: the
// search of one list entry (or episode), with the kind it belongs to.
var userProxySearches = []struct {
	re   *regexp.Regexp
	kind string // libKind type; "episode": a serie_episodes id
}{
	{regexp.MustCompile(`^/api/movies/search/list/(\d+)$`), "movie"},
	{regexp.MustCompile(`^/api/series/episodes/search/list/(\d+)$`), "episode"},
	{regexp.MustCompile(`^/api/series/search/id/(\d+)$`), "series"},
	{regexp.MustCompile(`^/api/music/search/list/(\d+)$`), "album"},
	{regexp.MustCompile(`^/api/audiobooks/search/list/(\d+)$`), "audiobook"},
	{regexp.MustCompile(`^/api/books/search/list/(\d+)$`), "book"},
	{regexp.MustCompile(`^/api/comics/search/list/(\d+)$`), "comic"},
}

// allowsProxyPath reports whether a non-admin may call the proxied API
// path: only searching accounts, only the search of one entry of their
// media groups (no bulk searches, refreshes, queue or scheduler).
func (a *userAccess) allowsProxyPath(path string) bool {
	if a.Admin() {
		return true
	}

	if !a.CanSearch() {
		return false
	}

	items := userProxySearches
	for itemIndex := range items {
		s := items[itemIndex]
		m := s.re.FindStringSubmatch(path)

		if m == nil {
			continue
		}

		id, err := strconv.ParseUint(m[1], 10, 64)
		if err != nil {
			return false
		}

		if s.kind == "episode" {
			return a.allowsEpisode(&id)
		}

		return a.allowsEntry(libKindByType(s.kind), &id)
	}

	return false
}

// accName is the account's name for the browser (the built-in admin:
// "admin").
func accName(acc *userAccess) string {
	if acc == nil || acc.Name == "" {
		return DefaultUsername
	}

	return acc.Name
}

// Media group switches (disable_download, disable_share,
// disable_file_delete): they apply to every account, admins too, on top of
// the account's own rights.
const (
	groupDownload   = "download"
	groupShare      = "share"
	groupFileDelete = "filedelete"
)

func mediaDisables(media *config.MediaTypeConfig, what string) bool {
	switch what {
	case groupDownload:
		return media.DisableDownload
	case groupShare:
		return media.DisableShare
	case groupFileDelete:
		return media.DisableFileDelete
	}

	return false
}

// groupNameDisables reports whether the media group (movie_EN) switches what off.
func groupNameDisables(group, what string) bool {
	// Picture and game groups aren't among those of RangeSettingsMedia.
	switch {
	case strings.HasPrefix(group, config.PicturePrefix):
		g := config.GetSettingsPicture(group)
		return g != nil && mediaDisables(g, what)
	case strings.HasPrefix(group, config.GamePrefix):
		g := config.GetSettingsGame(group)
		return g != nil && mediaDisables(g, what)
	}

	off := false

	config.RangeSettingsMedia(func(name string, media *config.MediaTypeConfig) error {
		if strings.EqualFold(name, group) {
			off = mediaDisables(media, what)
		}

		return nil
	})

	return off
}

// groupDisables reports whether the media group of a list entry switches
// what off; the group is the one with the entry's list.
func groupDisables(k *libKind, id any, what string) bool {
	list := database.Getdatarow[string](
		false,
		logger.JoinStrings("SELECT listname FROM ", k.entryTable(), " WHERE id = ?"),
		id,
	)
	off := false

	config.RangeSettingsMedia(func(name string, media *config.MediaTypeConfig) error {
		if !strings.HasPrefix(name, k.Prefix) {
			return nil
		}

		for listIndex := range media.Lists {
			if strings.EqualFold(media.Lists[listIndex].Name, list) && mediaDisables(media, what) {
				off = true
			}
		}

		return nil
	})

	return off
}

// fileDisables is groupDisables for a file of a play kind (movie, episode,
// track, audiobook, ...).
func fileDisables(playKind string, fileID uint64, what string) bool {
	k := libKindByType(playEntryTypes[playKind])
	if k == nil {
		return false
	}

	return fileEntryDisables(k, new(fileID), what)
}

// fileEntryDisables is groupDisables for the entry a file of kind k belongs to.
func fileEntryDisables(k *libKind, fileID *uint64, what string) bool {
	entry := database.Getdatarow[uint64](
		false,
		logger.JoinStrings("SELECT ", k.FilesFK, " FROM ", k.Files, " WHERE id = ?"),
		fileID,
	)

	return entry != 0 && groupDisables(k, &entry, what)
}

// mayDownload: the account may download the entry's files.
func (a *userAccess) mayDownload(k *libKind, id any) bool {
	return a.CanDownload() && !groupDisables(k, id, groupDownload)
}

// mayDownloadGroup is mayDownload for the pictures or games of a media group,
// by its full name (picture_Family).
func (a *userAccess) mayDownloadGroup(group string) bool {
	return a.CanDownload() && !groupNameDisables(group, groupDownload)
}

// refuseGroupDownload answers a download the account may not make from the
// media group (its full name), and reports whether it did.
func refuseGroupDownload(c *gin.Context, group string) bool {
	switch {
	case !accessOf(c).CanDownload():
		c.String(http.StatusForbidden, t("downloads are not enabled for this account"))
	case groupNameDisables(group, groupDownload):
		c.String(http.StatusForbidden, t("Downloads are switched off for this media group."))
	default:
		return false
	}

	return true
}

// mayShare: the account may create share links of the entry (they hand
// out its files, so downloading must be allowed too).
func (a *userAccess) mayShare(k *libKind, id any) bool {
	return (a.Admin() || a.CanShare() && a.CanDownload()) &&
		!groupDisables(k, id, groupShare) && !groupDisables(k, id, groupDownload)
}
