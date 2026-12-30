package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// asAdmin gives a test request the session of the built-in admin, as
// protectAdminRoutes does for a logged-in admin.
func asAdmin(c *gin.Context) {
	c.Set("session", &Session{UserID: DefaultUsername, Role: database.RoleAdmin})
}

func asUser(c *gin.Context, role string, groups ...string) {
	c.Set("session", &Session{UserID: "anna", Role: role, Groups: groups})
}

// accessTestData: movie groups EN and DE, one movie with a file in each
// list, and a series group X.
func accessTestData(t *testing.T) {
	t.Helper()

	accessTestDataWith(
		t,
		config.MediaConfig{
			Movies: append(mediaGroup("EN"), mediaGroup("DE")...),
			Series: mediaGroup("X"),
		},
	)
}

// accessTestDataWith is accessTestData with other media groups.
func accessTestDataWith(t *testing.T, media config.MediaConfig) {
	t.Helper()

	useMediaConfig(t, media)

	items := []string{
		"insert into dbmovies (id, title) values (1, 'English'), (2, 'Deutsch')",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/en.mkv'), (12, 2, 2, '/de.mkv')",
		"insert into dbseries (id, seriename) values (1, 'Show')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'X List')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title, season, episode) values (1, 1, 'S01E01', 'Pilot', '1', '1')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing) values (5, 1, 1, 1, 1)",
	}
	for itemIndex := range items {
		s := items[itemIndex]
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUserAccessData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	de := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	movies, series := libKindByType("movie"), libKindByType("series")

	for name, tc := range map[string]struct{ got, want bool }{
		"group DE":           {de.AllowsGroup("movie_de"), true},
		"group EN":           {de.AllowsGroup("movie_EN"), false},
		"list DE":            {de.AllowsList("de list"), true},
		"entry DE":           {de.allowsEntry(movies, new(uint(2))), true},
		"entry EN":           {de.allowsEntry(movies, new(uint(1))), false},
		"metadata row DE":    {de.allowsDB(movies, new(uint(2))), true},
		"metadata row EN":    {de.allowsDB(movies, new(uint(1))), false},
		"file DE":            {de.allowsFile(movies, new(uint(12))), true},
		"file EN":            {de.allowsFile(movies, new(uint(11))), false},
		"episode of X":       {de.allowsEpisode(new(uint(5))), false},
		"series of X":        {de.allowsEntry(series, new(uint(1))), false},
		"admin sees EN":      {adminAccess.allowsFile(movies, new(uint(11))), true},
		"no groups, no list": {(&userAccess{Role: database.RoleUser}).allowsEntry(movies, new(uint(2))), false},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %v, want %v", name, tc.got, tc.want)
		}
	}

	// Library: only the allowed group, and nothing of the other.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asUser(c, database.RoleUser, "movie_DE")
	c.Request = httptest.NewRequest(http.MethodGet, "/library?group=movie_EN", nil)
	LibraryPage(c)

	if body := w.Body.String(); !strings.Contains(body, "movie_DE") ||
		strings.Contains(body, "group=movie_EN") ||
		!strings.Contains(
			body,
			".lib-admin, .lib-search, .lib-download, .lib-report { display: none",
		) {
		t.Errorf("library page: groups or hidden actions wrong")
	}

	tcs := []struct {
		handler gin.HandlerFunc
		query   string
		params  gin.Params
		want    int
	}{
		{HandleLibraryItem, "type=movie&id=2", nil, http.StatusOK},
		{HandleLibraryItem, "type=movie&id=1", nil, http.StatusNotFound},
		{HandleLibraryPlaylist, "type=movie&id=1", nil, http.StatusNotFound},
		{
			HandleLibraryCover,
			"",
			gin.Params{{Key: "type", Value: "movie"}, {Key: "id", Value: "1"}},
			http.StatusNotFound,
		},
		{
			HandlePlayerInfo,
			"",
			gin.Params{{Key: "kind", Value: "movie"}, {Key: "id", Value: "11"}},
			http.StatusNotFound,
		},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asUser(c, database.RoleUser, "movie_DE")
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil)
		c.Params = tc.params
		tc.handler(c)

		if w.Code != tc.want {
			t.Errorf("%s %v: %d, want %d", tc.query, tc.params, w.Code, tc.want)
		}
	}

	// Calendar: entries of other groups are dropped, mixed events keep theirs.
	events := de.calendarEvents([]calendarEvent{
		{
			Title: "both",
			Entries: []calendarEntry{
				{ID: 1, List: "EN List"},
				{ID: 2, List: "DE List", LibraryURL: "/de"},
			},
		},
		{Title: "english", Entries: []calendarEntry{{ID: 1, List: "EN List"}}},
	})
	if len(events) != 1 || events[0].ID != 2 || events[0].LibraryURL != "/de" ||
		events[0].Listname != "DE List" {
		t.Errorf("calendar events: %+v", events)
	}
}

func TestUserAccessPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	user := &userAccess{Name: "u", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	searcher := &userAccess{
		Name:     "s",
		Role:     database.RoleSearchingUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureSearch},
	}
	requester := &userAccess{
		Name:     "r",
		Role:     database.RoleRequestingUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureRequest},
	}

	tcs := []struct {
		acc          *userAccess
		method, path string
		want         bool
	}{
		{user, http.MethodGet, "/library", true},
		{user, http.MethodGet, "/library/play/movie/12/stream", true},
		{user, http.MethodGet, "/calendar/content", true},
		{user, http.MethodGet, "/help", true},
		{user, http.MethodGet, "/admin/paths/browse", false},
		{user, http.MethodHead, "/games/rom/5/x.gba", true},
		{user, http.MethodHead, "/admin/paths/browse", false},
		{user, http.MethodGet, "/admin/paths/files", false},
		{user, http.MethodPost, "/admin/findtool", false},
		{user, http.MethodPost, "/library/continue-drop", true},
		{user, http.MethodPost, "/library/delete", false},
		{user, http.MethodPost, "/library/retag", false},
		{user, http.MethodPost, "/games/favorite", true},
		{user, http.MethodPost, "/library/rate", true},
		{user, http.MethodPost, "/admin/suggestions/run", false},
		{user, http.MethodPost, "/photos/favorite", true},
		{user, http.MethodPost, "/photos/tag", false},
		{user, http.MethodGet, "/admin/tableedit/movies/2", false},
		{user, http.MethodGet, "/admin/config/general", false},
		{user, http.MethodGet, "/admin/users", false},
		{user, http.MethodPost, "/admin/proxy", false},
		{user, http.MethodGet, "/metadata-search", false},
		{user, http.MethodPost, "/account", true},
		{searcher, http.MethodPost, "/admin/proxy", true},
		{searcher, http.MethodGet, "/metadata-search", false},
		{requester, http.MethodGet, "/metadata-search", true},
		{requester, http.MethodPost, "/add/movie", true},
		{requester, http.MethodPost, "/add/comic", true},
		{user, http.MethodGet, "/library/comic/7/pages", true},
		{user, http.MethodGet, "/library/comic/7/page/2", true},
		{requester, http.MethodPost, "/add/movie/manual", false},
		{requester, http.MethodPost, "/add/audiobook/manual", false},
		{requester, http.MethodPost, "/add/book/author", false},
		{requester, http.MethodPost, "/add/artist-albums", false},
		{requester, http.MethodPost, "/admin/discover/series-albums", false},
		{requester, http.MethodGet, "/admin/requests", false},
		{requester, http.MethodGet, "/admin/inbox", false},
		{requester, http.MethodPost, "/admin/proxy", false},
		{adminAccess, http.MethodGet, "/admin/config/general", true},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := tc.acc.allowsPath(tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s %s: %v, want %v", tc.acc.Role, tc.method, tc.path, got, tc.want)
		}
	}

	// The proxy: one entry of the own groups only.
	for path, want := range map[string]bool{
		"/api/movies/search/list/2":               true,
		"/api/movies/search/list/1":               false,
		"/api/series/episodes/search/list/5":      false,
		"/api/movies/search/all/missing/movie_DE": false,
		"/api/movies/refresh/2":                   false,
	} {
		if got := searcher.allowsProxyPath(path); got != want {
			t.Errorf("proxy %s: %v, want %v", path, got, want)
		}
	}

	if user.allowsProxyPath("/api/movies/search/list/2") {
		t.Error("a viewing account may search")
	}

	// Add Media: only lists of the own groups, and the list must be named.
	for form, want := range map[string]bool{
		"movie_list=DE+List":                    true,
		"movie_list=EN+List":                    false,
		"tmdb_id=5":                             false,
		"movie_list=DE+List&series_list=X+List": false,
		"manualMovie_list=de+list":              true,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/add/movie",
			strings.NewReader(form),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		if got := requester.allowsRequestTarget(c); got != want {
			t.Errorf("add %s: %v, want %v", form, got, want)
		}
	}

	// The Add Media page lists only the own groups' lists.
	_, _, body := metadataSearchBodyAs(t, requester)
	if !strings.Contains(body, "DE List") || strings.Contains(body, "EN List") {
		t.Error("Add Media lists other groups' lists")
	}

	if !strings.Contains(body, ".meta-manual") {
		t.Error("manual entry not hidden for a requesting user")
	}

	if _, _, admin := metadataSearchBodyAs(
		t,
		adminAccess,
	); strings.Contains(
		admin,
		".meta-manual, ",
	) {
		t.Error("manual entry hidden for the admin")
	}
}

func metadataSearchBodyAs(t *testing.T, acc *userAccess) (int, string, string) {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("session", &Session{UserID: acc.Name, Role: acc.Role, Groups: acc.Groups})
	c.Request = httptest.NewRequest(http.MethodGet, "/metadata-search", nil)
	MetadataSearchPage(c)

	return w.Code, "", w.Body.String()
}

func TestUserAccounts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	post := func(h gin.HandlerFunc, form url.Values) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w.Body.String()
	}

	if body := post(
		HandleUserSave,
		url.Values{"username": {"Admin"}, "role": {"user"}, "password": {"Secret12345"}},
	); !strings.Contains(
		body,
		"built-in admin",
	) {
		t.Error("the admin name was accepted")
	}

	if body := post(
		HandleUserSave,
		url.Values{"username": {"anna"}, "role": {"user"}, "password": {"short"}},
	); !strings.Contains(
		body,
		"at least 10 characters and 3 of",
	) {
		t.Error("a short password was accepted")
	}

	post(
		HandleUserSave,
		url.Values{
			"username": {"anna"},
			"role":     {"searchinguser"},
			"password": {"Secret12345"},
			"groups":   {"movie_DE", "serie_X"},
		},
	)

	if body := post(
		HandleUserSave,
		url.Values{"username": {"ANNA"}, "role": {"user"}, "password": {"Secret12345"}},
	); !strings.Contains(
		body,
		"already exists",
	) {
		t.Error("a second anna was accepted")
	}

	acc, ok := authenticateUser("Anna", "Secret12345")
	if !ok || acc.Name != "anna" || acc.Role != database.RoleSearchingUser || len(acc.Groups) != 2 {
		t.Fatalf("login: %+v %v", acc, ok)
	}

	if _, ok := authenticateUser("anna", "wrong-password"); ok {
		t.Error("a wrong password logged in")
	}

	if _, ok := authenticateUser(DefaultUsername, webPassword()); !ok {
		t.Error("the built-in admin can't log in")
	}

	// A new password ends the sessions and the remembered logins.
	sess := sessionStore.createSession(acc, "")
	key, _ := rememberKeyFor("anna")
	token := newRememberToken(key, "anna", sess.ExpiresAt)

	u, _ := database.GetUserByName(new("anna"))
	post(
		HandleUserPassword,
		url.Values{"id": {strconv.FormatUint(uint64(u.ID), 10)}, "password": {"Another12345"}},
	)

	if _, ok := sessionStore.getSession(sess.ID); ok {
		t.Error("session kept after a password reset")
	}

	if key2, _ := rememberKeyFor("anna"); string(key2) == string(key) {
		t.Error("remember key unchanged after a password reset")
	} else if _, ok := parseRememberToken(key2, token, sess.CreatedAt); ok {
		t.Error("old remembered login still valid")
	}

	if _, ok := authenticateUser("anna", "Another12345"); !ok {
		t.Error("the new password doesn't work")
	}

	// A renamed account keeps its notes, private ones stay private.
	if err := database.SetUserSetting(
		new("anna"), new(database.NotePrivateSetting), new("1"),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := database.AddPictureNote(
		new("Bilder"), new(database.NoteDay), new("2025-07-10"), new("anna"), new("secret"), new(false),
	); err != nil {
		t.Fatal(err)
	}

	notes := func(viewer string) []database.PictureNote {
		return database.PictureNotes(&viewer, new("Bilder"), new(database.NoteDay), "2025-07-10")
	}

	post(HandleUserSave, url.Values{
		"id": {strconv.FormatUint(uint64(u.ID), 10)}, "username": {"annika"}, "role": {"user"},
	})

	if got := notes("annika"); len(got) != 1 || got[0].Username != "annika" {
		t.Errorf("notes after the rename = %+v", got)
	}

	if got := notes("bob"); len(got) != 0 {
		t.Errorf("private notes shown to others after the rename: %+v", got)
	}

	// The settings that name the account follow, others stay.
	general := *config.GetSettingsGeneral()
	general.DLNAUser, general.WatchedSyncUser = "Annika", "bob"

	if err := config.UpdateCfgEntryAny(&general); err != nil {
		t.Fatal(err)
	}

	if err := config.UpdateCfgEntryAny([]config.ExportConfig{
		{Name: "mine", MediaType: "movie", Source: "database", Target: "csv", TargetFile: "/tmp/x.csv", FilterAccount: "annika"},
	}); err != nil {
		t.Fatal(err)
	}

	if body := post(HandleUserSave, url.Values{
		"id": {strconv.FormatUint(uint64(u.ID), 10)}, "username": {"anne"}, "role": {"user"},
	}); !strings.Contains(body, "dlna_user, filter_account of export mine") {
		t.Error("the changed settings aren't named")
	}

	if g := config.GetSettingsGeneral(); g.DLNAUser != "anne" || g.WatchedSyncUser != "bob" ||
		config.GetSettingsExportAll()[0].FilterAccount != "anne" {
		t.Errorf("settings after the rename: %q %q %+v", g.DLNAUser, g.WatchedSyncUser, config.GetSettingsExportAll())
	}

	if body := post(
		HandleUserDelete, url.Values{"id": {strconv.FormatUint(uint64(u.ID), 10)}},
	); !strings.Contains(body, "These settings still name it: dlna_user") {
		t.Error("the settings naming a deleted account aren't named")
	}

	if _, ok := authenticateUser("anne", "Another12345"); ok {
		t.Error("a deleted account logged in")
	}

	if n := database.Getdatarow[int](false, "select count() from picture_notes"); n != 0 {
		t.Errorf("%d notes left of a deleted account", n)
	}
}

// TestRequestDefaultList: a requesting user adds to the group's default list
// (add_found_list, else the first list) and to no other.
func TestRequestDefaultList(t *testing.T) {
	gin.SetMode(gin.TestMode)

	group := mediaGroup("DE")
	group[0].Lists = append(
		group[0].Lists,
		config.MediaListsConfig{
			Name:            "DE Wishes",
			TemplateList:    "listA",
			TemplateQuality: "HD",
			Enabled:         true,
		},
	)
	group[0].Data[0].AddFoundList = "de wishes"
	useMediaConfig(t, config.MediaConfig{Movies: append(group, mediaGroup("EN")...)})

	requester := &userAccess{
		Name:     "r",
		Role:     database.RoleRequestingUser,
		Groups:   []string{"movie_DE", "movie_EN"},
		Features: []string{database.FeatureRequest},
	}

	if got := getMediaListsByType(
		requester,
		"movie",
	); logger.JoinStringsSep(
		got,
		",",
	) != "DE Wishes,EN List" {
		t.Errorf("offered lists: %v", got)
	}

	if got := getMediaListsByType(adminAccess, "movie"); len(got) != 3 {
		t.Errorf("admin lists: %v", got)
	}

	for form, want := range map[string]bool{"movie_list=DE+Wishes": true, "movie_list=DE+List": false, "movie_list=EN+List": true} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/add/movie",
			strings.NewReader(form),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		if got := requester.allowsRequestTarget(c); got != want {
			t.Errorf("%s: %v, want %v", form, got, want)
		}
	}
}

// TestGroupSwitches: a media group's disable_download, disable_share and
// disable_file_delete apply to admins too, and only to that group.
func TestGroupSwitches(t *testing.T) {
	gin.SetMode(gin.TestMode)

	de := mediaGroup("DE")
	de[0].DisableDownload, de[0].DisableShare, de[0].DisableFileDelete = true, true, true
	accessTestDataWith(t, config.MediaConfig{Movies: append(mediaGroup("EN"), de...)})

	movies := libKindByType("movie")
	for name, tc := range map[string]struct{ got, want bool }{
		"download DE":  {groupDisables(movies, new(uint(2)), groupDownload), true},
		"download EN":  {groupDisables(movies, new(uint(1)), groupDownload), false},
		"file DE":      {fileDisables("movie", 12, groupDownload), true},
		"file EN":      {fileDisables("movie", 11, groupDownload), false},
		"group name":   {groupNameDisables("movie_DE", groupShare), true},
		"admin shares": {adminAccess.mayShare(movies, new(uint(2))), false},
		"admin EN":     {adminAccess.mayShare(movies, new(uint(1))), true},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", name, tc.got, tc.want)
		}
	}

	post := func(h gin.HandlerFunc, form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w
	}

	if w := post(
		HandleLibraryDelete,
		url.Values{"type": {"movie"}, "id": {"2"}, "files": {"1"}},
	); w.Code != http.StatusForbidden {
		t.Errorf("delete with files in DE: %d %s", w.Code, w.Body)
	}

	if w := post(
		HandleLibraryDeletePart,
		url.Values{"type": {"movie"}, "part": {"file"}, "id": {"12"}, "files": {"1"}},
	); w.Code != http.StatusForbidden {
		t.Errorf("delete a file in DE: %d %s", w.Code, w.Body)
	}

	if w := post(
		HandleShareCreate,
		url.Values{"type": {"movie"}, "id": {"2"}, "expires": {"1h"}},
	); w.Code != http.StatusForbidden {
		t.Errorf("share in DE: %d %s", w.Code, w.Body)
	}

	if _, out := libGet(
		t,
		HandleLibraryEntryMenu,
		"type=movie&id=2",
	); strings.Contains(out, `"download"`) ||
		!strings.Contains(out, `"files":0`) ||
		!strings.Contains(out, `"canShare":false`) {
		t.Errorf("menu in DE: %s", out)
	}

	if _, out := libGet(
		t,
		HandleLibraryEntryMenu,
		"type=movie&id=1",
	); !strings.Contains(out, `"download"`) ||
		!strings.Contains(out, `"files":1`) ||
		!strings.Contains(out, `"canShare":true`) {
		t.Errorf("menu in EN: %s", out)
	}
}

// TestGroupDownloadSwitch: disable_download of a picture or game group stops
// every way to the originals, for admins and on existing links too; the
// pictures still show and the editor gets its file.
func TestGroupDownloadSwitch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useRememberSecret(t)

	dir := t.TempDir()
	for _, name := range []string{"Party/ann/a.jpg", "game.sfc"} {
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(f, []byte("original"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	r := gin.New()
	admin := r.Group("", asAdmin)
	admin.GET("/photos/original/:id", HandlePhotoOriginal)
	admin.POST("/photos/zip", HandlePhotoZip)
	admin.POST("/photos/share", HandlePhotoShare)
	admin.GET("/photos", PhotosPage)
	admin.GET("/games/download/:id", HandleGameDownload)
	r.GET("/share/:token/zip", HandleShareZip)
	r.GET("/share/:token/original/:id", HandleSharePhotoOriginal)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	for _, off := range []bool{false, true} {
		useTestConfig(t, config.MainConfig{
			Paths: []config.PathsConfig{{Name: "p", Path: dir}},
			Media: config.MediaConfig{
				Movies: mediaGroup("EN"),
				Pictures: []config.MediaTypeConfig{{
					Name: "Bilder", DisableDownload: off,
					Data:       []config.MediaDataConfig{{TemplatePath: "p"}},
					DataImport: []config.MediaDataImportConfig{{TemplatePath: "p"}},
				}},
				Games: []config.MediaTypeConfig{{
					Name: "retro", DisableDownload: off, Data: []config.MediaDataConfig{{TemplatePath: "p"}},
				}},
			},
		})
		clearShareCache()

		if err := database.ExecNErr(
			"insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (1, 'Bilder', ?, '', 1, 1)",
			new(filepath.Join(dir, "Party/ann/a.jpg")),
		); err != nil {
			t.Fatal(err)
		}

		if err := database.UpsertGame(&database.Game{
			MediaGroup: "retro", System: "snes", Title: "Game", Location: filepath.Join(dir, "game.sfc"),
		}); err != nil {
			t.Fatal(err)
		}

		game := database.Getdatarow[string](false, "select id from games")

		// A link of before the switch.
		link := &database.ShareLink{
			Token: newShareToken(), Kind: shareKindPictures, Title: "Old", CreatedBy: "admin",
			Selection: `{"group":"Bilder","download":true}`,
			ExpiresAt: time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat),
		}
		if err := database.AddShareLink(link); err != nil {
			t.Fatal(err)
		}

		for name, path := range map[string]string{
			"original":        "/photos/original/1",
			"game":            "/games/download/" + game,
			"shared original": "/share/" + link.Token + "/original/1",
			"shared ZIP":      "/share/" + link.Token + "/zip",
		} {
			if code := do(http.MethodGet, path, "").Code; (code == http.StatusOK) == off {
				t.Errorf("off %v: %s: %d", off, name, code)
			}
		}

		if code := do(http.MethodPost, "/photos/zip", "group=Bilder&id=1").Code; (code == http.StatusOK) == off {
			t.Errorf("off %v: ZIP: %d", off, code)
		}

		if w := do(http.MethodGet, "/photos/original/1?edit=1", ""); w.Code != http.StatusOK ||
			w.Header().Get("Content-Disposition") != "" {
			t.Errorf("off %v: the editor's file: %d", off, w.Code)
		}

		if page := do(http.MethodGet, "/photos?group=Bilder", "").Body.String(); strings.Contains(page, `onclick="phZipSelected()"`) == off ||
			strings.Contains(page, "phDownload = true") == off {
			t.Errorf("off %v: the page's download buttons", off)
		}

		if w := do(http.MethodPost, "/photos/share", "group=Bilder&id=1&expires=1d&title=New&download=1"); w.Code != http.StatusOK {
			t.Errorf("off %v: share: %d %s", off, w.Code, w.Body)
		}

		if sel := database.Getdatarow[string](
			false, "select selection from share_links where title = 'New'",
		); strings.Contains(sel, `"download":true`) == off {
			t.Errorf("off %v: new link %s", off, sel)
		}

		g := &database.PictureGallery{
			MediaGroup: "Bilder", Name: "Party", Folder: "Party", Token: newShareToken(), AllowDownload: true,
		}
		if _, err := database.AddPictureGallery(g); err != nil {
			t.Fatal(err)
		}

		// The others' folders of the gallery and the picture folders over WebDAV.
		g, err := galleryByToken(&g.Token)
		if err != nil || g.AllowDownload == off || (len(galleryFS(g, "bob").dirs["/"]) == 1) == off {
			t.Errorf("off %v: gallery %+v, %v", off, g, err)
		}

		fsys := &davFS{dirs: map[string][]string{"/": nil}, roots: map[string]string{}, writable: map[string]bool{}}
		davAddPictures(fsys, adminAccess)

		if slices.Contains(fsys.dirs["/"], "picture_Bilder") == off {
			t.Errorf("off %v: WebDAV folders %v", off, fsys.dirs["/"])
		}
	}

	// The editor's address gives the file only to accounts that may edit.
	for feature, want := range map[string]int{
		database.FeatureDownload:  http.StatusForbidden,
		database.FeaturePhotoEdit: http.StatusOK,
	} {
		kid := gin.New()
		kid.GET("/photos/original/:id", func(c *gin.Context) {
			setClientSession(c, &userAccess{Name: "kid", Role: database.RoleUser, Groups: []string{"picture_Bilder"},
				Features: []string{feature}})
		}, HandlePhotoOriginal)

		w := httptest.NewRecorder()
		kid.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/photos/original/1?edit=1", nil))

		if w.Code != want {
			t.Errorf("edit=1 with only the right %s: %d", feature, w.Code)
		}
	}
}

// TestCanEditPhotos: the right opens the calls of the picture editor and
// nothing else; the account's own filters need none.
func TestCanEditPhotos(t *testing.T) {
	plain := &userAccess{Name: "a", Role: database.RoleUser}
	editor := &userAccess{Name: "b", Role: database.RoleUser, Features: []string{database.FeaturePhotoEdit}}

	for _, path := range []string{"/photos/fx/1/save", "/photos/live/1/frame", "/photos/edit/1/ai"} {
		if plain.allowsPath(http.MethodPost, path) || !editor.allowsPath(http.MethodPost, path) {
			t.Errorf("%s: without the right %v, with it %v", path,
				plain.allowsPath(http.MethodPost, path), editor.allowsPath(http.MethodPost, path))
		}
	}

	if !plain.allowsPath(http.MethodPost, "/photos/fx/1") {
		t.Error("own filters need the right")
	}

	if editor.allowsPath(http.MethodPost, "/photos/delete") || editor.allowsPath(http.MethodPost, "/photos/upload") {
		t.Error("the right allows more than editing")
	}
}
