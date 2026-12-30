package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestAudiobookshelfPlayback(t *testing.T) {
	f := clientTestData(t)
	const prefix = "/audiobookshelf"

	if err := database.ExecNErr(
		"INSERT INTO audiobook_files (id, audiobook_id, dbaudiobook_id, location, track_number, runtime_ms) VALUES (42, 1, 1, ?, 2, 300000)",
		filepath.Join(f.dir, "01 - Song.mp3"),
	); err != nil {
		t.Fatal(err)
	}
	if err := database.InsertUser(&database.User{
		Username:    "reader",
		Role:        database.RoleUser,
		MediaGroups: "audiobook_A",
		Features:    database.FeatureApps,
	}, "Secret1234"); err != nil {
		t.Fatal(err)
	}

	request := func(method, path, body string, header http.Header, status int, out any) {
		t.Helper()

		h := header.Clone()
		if h == nil {
			h = make(http.Header)
		}
		h.Set("Content-Type", "application/json")
		w := f.do(t, method, prefix+path, strings.NewReader(body), h)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatalf("%s: %v: %s", path, err, w.Body)
			}
		}
	}

	var status struct {
		App    string `json:"app"`
		IsInit bool   `json:"isInit"`
	}
	request(http.MethodGet, "/status", "", nil, http.StatusOK, &status)
	if status.App != "audiobookshelf" || !status.IsInit {
		t.Errorf("status: %+v", status)
	}
	request(http.MethodGet, "/ping", "", nil, http.StatusOK, nil)
	request(http.MethodGet, "/api/libraries", "", nil, http.StatusUnauthorized, nil)
	request(
		http.MethodPost,
		"/login",
		`{"username":"noapps","password":"Secret1234"}`,
		nil,
		http.StatusForbidden,
		nil,
	)
	request(
		http.MethodPost,
		"/login",
		`{"username":"reader","password":"wrong"}`,
		nil,
		http.StatusUnauthorized,
		nil,
	)

	type authResponse struct {
		UserDefaultLibraryID string
		User                 struct {
			Token                           string
			CreatedAt                       int64
			IsLocked                        *bool
			SeriesHideFromContinueListening []string
			MediaProgress                   []absProgress
			Permissions                     struct{ AccessAllTags, AccessExplicitContent bool }
		}
		ServerSettings struct {
			ID                    string
			AuthActiveAuthMethods []string
			ChromecastEnabled     *bool
		}
		EreaderDevices []json.RawMessage
	}

	login := func(user string) http.Header {
		t.Helper()

		var reply authResponse
		request(
			http.MethodPost,
			"/login",
			`{"username":"`+user+`","password":"Secret1234"}`,
			nil,
			http.StatusOK,
			&reply,
		)
		if reply.User.Token == "" || reply.User.CreatedAt == 0 || reply.User.IsLocked == nil || *reply.User.IsLocked ||
			reply.User.SeriesHideFromContinueListening == nil ||
			reply.User.MediaProgress == nil ||
			!reply.User.Permissions.AccessAllTags ||
			!reply.User.Permissions.AccessExplicitContent ||
			reply.ServerSettings.ID == "" ||
			reply.ServerSettings.ChromecastEnabled == nil ||
			len(reply.ServerSettings.AuthActiveAuthMethods) != 1 ||
			reply.ServerSettings.AuthActiveAuthMethods[0] != "local" ||
			reply.EreaderDevices == nil {
			t.Fatalf(
				"login returned an incomplete Audiobookshelf response for %s (createdAt=%d, serverSettings=%+v)",
				user,
				reply.User.CreatedAt,
				reply.ServerSettings,
			)
		}
		return http.Header{"Authorization": {"Bearer " + reply.User.Token}}
	}

	h, anna := login("reader"), login("anna")

	// The tokens of servers from 2.26: access token for the API, refresh
	// token (asked for in the answer) for new ones; neither stands in for
	// the other.
	type tokens struct {
		User struct{ Token, AccessToken, RefreshToken string }
	}
	var issued tokens
	request(http.MethodPost, "/login", `{"username":"reader","password":"Secret1234"}`,
		http.Header{"X-Return-Tokens": {"true"}}, http.StatusOK, &issued)
	if issued.User.AccessToken == "" || issued.User.RefreshToken == "" || issued.User.Token == "" ||
		strings.Count(issued.User.AccessToken, ".") != 2 {
		t.Fatalf("login tokens: %+v", issued.User)
	}
	bearer := func(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }
	request(
		http.MethodGet,
		"/api/libraries",
		"",
		bearer(issued.User.AccessToken),
		http.StatusOK,
		nil,
	)
	request(
		http.MethodGet,
		"/api/libraries",
		"",
		bearer(issued.User.RefreshToken),
		http.StatusUnauthorized,
		nil,
	)
	var refreshed tokens
	request(
		http.MethodPost,
		"/auth/refresh",
		"",
		http.Header{"X-Refresh-Token": {issued.User.RefreshToken}},
		http.StatusOK,
		&refreshed,
	)
	if refreshed.User.AccessToken == "" || refreshed.User.RefreshToken == "" {
		t.Fatalf("refresh tokens: %+v", refreshed.User)
	}
	request(http.MethodGet, "/api/me", "", bearer(refreshed.User.AccessToken), http.StatusOK, nil)
	request(
		http.MethodPost,
		"/auth/refresh",
		"",
		http.Header{"X-Refresh-Token": {issued.User.AccessToken}},
		http.StatusUnauthorized,
		nil,
	)
	// The first character of the signature, changed for certain.
	at := strings.LastIndex(issued.User.AccessToken, ".") + 1
	other := "A"
	if issued.User.AccessToken[at] == 'A' {
		other = "B"
	}
	tampered := issued.User.AccessToken[:at] + other + issued.User.AccessToken[at+1:]
	request(http.MethodGet, "/api/libraries", "", bearer(tampered), http.StatusUnauthorized, nil)
	var auth authResponse
	request(http.MethodPost, "/api/authorize", "", h, http.StatusOK, &auth)
	library := jfGroupID("audiobook_A")
	if auth.UserDefaultLibraryID != library {
		t.Fatalf("default library = %q, want %q", auth.UserDefaultLibraryID, library)
	}

	type item struct {
		ID    string
		Media struct {
			Metadata struct{ Title, AuthorName string }
		}
	}
	var libraries struct{ Libraries []item }
	request(http.MethodGet, "/api/libraries", "", h, http.StatusOK, &libraries)
	if len(libraries.Libraries) != 1 || libraries.Libraries[0].ID != library {
		t.Fatalf("libraries = %+v", libraries)
	}
	request(http.MethodGet, "/api/libraries/"+library, "", anna, http.StatusNotFound, nil)

	var full struct {
		Libraries []struct {
			Folders []struct {
				AddedAt *int64
			}
			Settings struct {
				CoverAspectRatio   *int
				MetadataPrecedence []string
			}
		}
	}
	request(http.MethodGet, "/api/libraries", "", h, http.StatusOK, &full)
	if len(full.Libraries) != 1 || len(full.Libraries[0].Folders) != 1 ||
		full.Libraries[0].Folders[0].AddedAt == nil ||
		full.Libraries[0].Settings.CoverAspectRatio == nil ||
		len(full.Libraries[0].Settings.MetadataPrecedence) == 0 {
		t.Errorf("library without the settings plappa decodes: %+v", full)
	}

	var sessions struct {
		Total        int
		ItemsPerPage int
		Sessions     []json.RawMessage
	}
	request(
		http.MethodGet,
		"/api/me/listening-sessions?itemsPerPage=10000",
		"",
		h,
		http.StatusOK,
		&sessions,
	)
	if sessions.Sessions == nil || sessions.ItemsPerPage != 10000 {
		t.Errorf("listening sessions: %+v", sessions)
	}

	var books struct {
		Total   int
		Results []item
	}
	libraryPath := "/api/libraries/" + library
	request(http.MethodGet, libraryPath+"/items?limit=1&page=0", "", h, http.StatusOK, &books)
	if books.Total != 1 || len(books.Results) != 1 ||
		books.Results[0].Media.Metadata.Title != "Tale" ||
		books.Results[0].Media.Metadata.AuthorName != "Writer" {
		t.Fatalf("books = %+v", books)
	}
	request(http.MethodGet, libraryPath+"/items?limit=1&page=1", "", h, http.StatusOK, &books)
	if books.Total != 1 || len(books.Results) != 0 {
		t.Fatalf("second page = %+v", books)
	}
	var search struct{ Book []struct{ LibraryItem item } }
	request(http.MethodGet, libraryPath+"/search?q=Writer", "", h, http.StatusOK, &search)
	if len(search.Book) != 1 || search.Book[0].LibraryItem.ID != absBookID(1) {
		t.Fatalf("search = %+v", search)
	}

	bookPath := "/api/items/" + absBookID(1)
	request(http.MethodGet, bookPath, "", anna, http.StatusNotFound, nil)
	jellyfin := jfLogin(t, f, "reader", "Secret1234")
	var grouped jfTestResult
	jfGetJSON(t, f, jellyfin, "/jellyfin/Items?IncludeItemTypes=AudioBook&Recursive=true", &grouped)
	if len(grouped.Items) != 1 || grouped.Items[0].Name != "Tale" || !grouped.Items[0].IsFolder {
		t.Fatalf("Jellyfin multipart books = %+v", grouped)
	}
	var files jfTestResult
	jfGetJSON(t, f, jellyfin, "/jellyfin/Items?ParentId="+grouped.Items[0].ID, &files)
	if len(files.Items) != 2 {
		t.Fatalf("Jellyfin parts = %+v", files)
	}

	var session struct {
		ID          string
		AudioTracks []absTrack
		Chapters    []absChapter
		CurrentTime float64
	}
	request(http.MethodPost, bookPath+"/play", "{}", h, http.StatusOK, &session)
	if session.ID == "" || session.CurrentTime != 0 || len(session.AudioTracks) != 2 ||
		len(session.Chapters) != 2 ||
		session.AudioTracks[1].StartOffset != 600 ||
		session.AudioTracks[1].Duration != 300 {
		t.Fatalf("session = %+v", session)
	}

	token := strings.TrimPrefix(h.Get("Authorization"), "Bearer ")
	stream := prefix + session.AudioTracks[0].ContentURL
	w := f.do(t, http.MethodGet, stream+"?token="+token, nil, http.Header{"Range": {"bytes=0-3"}})
	if w.Code != http.StatusPartialContent || w.Header().Get("Content-Type") != "audio/mpeg" ||
		w.Body.String() != "data" {
		t.Fatalf("range = %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	request(http.MethodGet, session.AudioTracks[0].ContentURL, "", anna, http.StatusNotFound, nil)

	// BookPlayer streams /public/session/{session}/track/{index from 1}
	// without a login: the session id names the account.
	w = f.do(
		t,
		http.MethodGet,
		prefix+"/public/session/"+session.ID+"/track/2",
		nil,
		http.Header{"Range": {"bytes=0-3"}},
	)
	if w.Code != http.StatusPartialContent || w.Body.String() != "data" {
		t.Fatalf("public track = %d %q", w.Code, w.Body)
	}
	paths := []string{
		"/public/session/" + session.ID + "/track/3",
		"/public/session/" + session.ID + "/track/0",
		"/public/session/" + session.ID + "x/track/1",
		"/public/session/" + token + "/track/1",
	}
	for pathIndex := range paths {
		path := paths[pathIndex]
		if w := f.do(t, http.MethodGet, prefix+path, nil, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}

	// BookPlayer: the expanded item's tracks carry their ino, streamed from
	// api/items/{id}/file/{ino} with the Bearer header.
	var expanded struct {
		Media struct {
			Tracks     []struct{ Ino, ContentURL string }
			AudioFiles []struct {
				Ino      string
				Duration float64
				Metadata struct {
					Filename, Ext, Path string
					Size                int64
				}
			}
		}
		LibraryFiles []struct{ Ino, FileType string }
	}
	request(http.MethodGet, bookPath+"?expanded=1", "", h, http.StatusOK, &expanded)
	if len(expanded.Media.Tracks) != 2 || expanded.Media.Tracks[0].Ino == "" ||
		expanded.Media.Tracks[0].ContentURL != bookPath+"/file/"+expanded.Media.Tracks[0].Ino ||
		len(expanded.Media.AudioFiles) != 2 || expanded.Media.AudioFiles[0].Metadata.Ext == "" ||
		expanded.Media.AudioFiles[0].Metadata.Path == "" || len(expanded.LibraryFiles) != 2 {
		t.Fatalf("expanded item = %+v", expanded)
	}
	request(
		http.MethodGet,
		bookPath+"/file/"+expanded.Media.Tracks[0].Ino,
		"",
		h,
		http.StatusOK,
		nil,
	)
	request(
		http.MethodGet,
		bookPath+"/file/"+expanded.Media.Tracks[0].Ino,
		"",
		anna,
		http.StatusNotFound,
		nil,
	)

	var batch struct{ LibraryItems []item }
	request(
		http.MethodPost,
		"/api/items/batch/get",
		`{"libraryItemIds":["`+absBookID(1)+`","nope"]}`,
		h,
		http.StatusOK,
		&batch,
	)
	if len(batch.LibraryItems) != 1 || batch.LibraryItems[0].ID != absBookID(1) {
		t.Fatalf("batch = %+v", batch)
	}
	request(http.MethodGet, libraryPath+"/filterdata", "", h, http.StatusOK, nil)
	request(http.MethodGet, bookPath+"/file/31", "", h, http.StatusNotFound, nil)
	request(
		http.MethodPost,
		"/api/session/"+session.ID+"/sync",
		`{"currentTime":650}`,
		anna,
		http.StatusNotFound,
		nil,
	)
	request(
		http.MethodPost,
		"/api/session/"+session.ID+"/sync",
		`{"currentTime":200}`,
		h,
		http.StatusOK,
		nil,
	)
	// The play counts from 5% of the file listened (15 of its 300 s).
	plays := func() int {
		return database.Getdatarow[int](
			false,
			"select plays from play_history where username = 'reader' and kind = 'audiobook' and file_id = 42",
		)
	}
	request(
		http.MethodPost,
		"/api/session/"+session.ID+"/sync",
		`{"currentTime":640,"timeListened":5}`,
		h,
		http.StatusOK,
		nil,
	)
	if n := plays(); n != 0 {
		t.Fatalf("plays after 5 s = %d, want 0", n)
	}
	request(
		http.MethodPost,
		"/api/session/"+session.ID+"/sync",
		`{"currentTime":650,"timeListened":10}`,
		h,
		http.StatusOK,
		nil,
	)
	if n := plays(); n != 1 {
		t.Fatalf("plays after 15 s = %d, want 1", n)
	}
	if n := database.Getdatarow[int](
		false,
		"select count(*) from play_sessions where username = 'reader' and file_id = 42",
	); n != 1 {
		t.Fatalf("play sessions = %d, want 1", n)
	}

	var p absProgress
	progressPath := "/api/me/progress/" + absBookID(1)
	request(http.MethodGet, progressPath, "", h, http.StatusOK, &p)
	if p.CurrentTime != 650 || p.Duration != 900 || p.IsFinished {
		t.Fatalf("progress = %+v", p)
	}
	request(http.MethodPost, "/api/authorize", "", h, http.StatusOK, &auth)
	if len(auth.User.MediaProgress) != 1 ||
		auth.User.MediaProgress[0].UserID != jfUserID("reader") ||
		auth.User.MediaProgress[0].MediaItemType != "book" ||
		auth.User.MediaProgress[0].StartedAt == 0 {
		t.Fatalf("authorize progress = %+v", auth.User.MediaProgress)
	}
	request(http.MethodPost, bookPath+"/play", "{}", h, http.StatusOK, &session)
	if session.CurrentTime != 650 {
		t.Fatalf("resume = %v", session.CurrentTime)
	}
	request(
		http.MethodPost,
		"/api/session/"+session.ID+"/close",
		`{"currentTime":300}`,
		h,
		http.StatusOK,
		nil,
	)
	request(http.MethodPost, "/api/session/"+session.ID+"/close", "", h, http.StatusOK, nil)
	request(http.MethodGet, progressPath, "", h, http.StatusOK, &p)
	if p.CurrentTime != 300 {
		t.Fatalf("progress after seeking to an earlier file = %+v", p)
	}

	// Offline sessions (plappa): older than the server's progress are left
	// out, unknown items fail on their own.
	var synced struct {
		Results []struct {
			ID             string
			Success        bool
			ProgressSynced bool
			Error          string
		}
	}
	request(http.MethodPost, "/api/session/local-all", `{"sessions":[`+
		`{"id":"play_local_1","libraryItemId":"`+absBookID(1)+`","currentTime":120,"updatedAt":1},`+
		`{"id":"play_local_2","libraryItemId":"nope","currentTime":5}]}`, h, http.StatusOK, &synced)
	if len(synced.Results) != 2 || !synced.Results[0].Success || synced.Results[0].ProgressSynced ||
		synced.Results[1].Success || synced.Results[1].Error == "" {
		t.Fatalf("local-all = %+v", synced)
	}
	request(http.MethodPost, "/api/session/local-all", "", h, http.StatusOK, nil)

	// Plappa-style sessions: a bare array, numbers with fractions and as
	// strings, the date in Swift seconds (2001: older than the server's).
	request(http.MethodPost, "/api/session/local-all", `[{"id":7,"libraryItemId":"`+absBookID(1)+
		`","currentTime":"130.5","updatedAt":12.25}]`, h, http.StatusOK, &synced)
	if len(synced.Results) != 1 || synced.Results[0].ID != "7" || !synced.Results[0].Success ||
		synced.Results[0].ProgressSynced {
		t.Fatalf("lenient local-all = %+v", synced)
	}
	request(
		http.MethodPost,
		"/api/session/local-all",
		`{"sessions":"x"}`,
		h,
		http.StatusBadRequest,
		nil,
	)
	request(
		http.MethodPost,
		"/api/session/local",
		`{"id":"play_local_3","libraryItemId":"`+absBookID(
			1,
		)+`","currentTime":120,"updatedAt":99999999999999}`,
		h,
		http.StatusOK,
		nil,
	)
	request(http.MethodGet, progressPath, "", h, http.StatusOK, &p)
	if p.CurrentTime != 120 {
		t.Fatalf("progress after a local session = %+v", p)
	}
	request(
		http.MethodPost,
		"/api/session/local",
		`{"id":"x","libraryItemId":"nope"}`,
		h,
		http.StatusInternalServerError,
		nil,
	)

	// The ZIP needs the download right, which reader hasn't.
	request(http.MethodGet, bookPath+"/download", "", h, http.StatusNotFound, nil)
	if err := database.InsertUser(&database.User{
		Username: "loader", Role: database.RoleUser, MediaGroups: "audiobook_A",
		Features: database.FeatureApps + "," + database.FeatureDownload,
	}, "Secret1234"); err != nil {
		t.Fatal(err)
	}
	zipped := f.do(t, http.MethodGet, prefix+bookPath+"/download", nil, login("loader"))
	if zipped.Code != http.StatusOK || zipped.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("download = %d %q", zipped.Code, zipped.Header().Get("Content-Type"))
	}

	var shelves []struct{ ID string }
	request(http.MethodGet, libraryPath+"/personalized", "", h, http.StatusOK, &shelves)
	if len(shelves) != 2 || shelves[0].ID != "continue-listening" {
		t.Fatalf("shelves = %+v", shelves)
	}
	request(http.MethodPatch, progressPath, `{"isFinished":true}`, h, http.StatusOK, nil)
	request(http.MethodGet, progressPath, "", h, http.StatusOK, &p)
	if !p.IsFinished || p.CurrentTime != 900 || p.FinishedAt == nil || *p.FinishedAt == 0 {
		t.Fatalf("completion = %+v", p)
	}
	request(http.MethodDelete, progressPath, "", h, http.StatusOK, nil)
	request(http.MethodGet, progressPath, "", h, http.StatusNotFound, nil)

	cfg := config.GetSettingsGeneral()
	cfg.ServeAudiobookshelf = false
	request(http.MethodGet, "/status", "", nil, http.StatusNotFound, nil)
}

// TestAudiobookshelfAppRequests replays requests as the apps send them,
// beyond the bare ones of TestAudiobookshelfPlayback: NovelWave's server
// check and token login, the official app's play and sync bodies, and a
// form-encoded login.
func TestAudiobookshelfAppRequests(t *testing.T) {
	f := clientTestData(t)
	const prefix = "/audiobookshelf"

	if err := database.InsertUser(&database.User{
		Username:    "listener",
		Role:        database.RoleUser,
		MediaGroups: "audiobook_A",
		Features:    database.FeatureApps,
	}, "Secret1234"); err != nil {
		t.Fatal(err)
	}

	send := func(method, path, contentType, body string, header http.Header, status int, out any) {
		t.Helper()

		h := header.Clone()
		if h == nil {
			h = make(http.Header)
		}
		if contentType != "" {
			h.Set("Content-Type", contentType)
		}
		w := f.do(t, method, prefix+path, strings.NewReader(body), h)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatalf("%s: %v: %s", path, err, w.Body)
			}
		}
	}
	const jsonType = "application/json"

	// NovelWave: /status must name the app, a server from 2.26 and the
	// local login, then it logs in for access and refresh tokens.
	var status struct {
		App, ServerVersion string
		AuthMethods        []string
	}
	send(http.MethodGet, "/status", "", "", nil, http.StatusOK, &status)
	version := strings.SplitN(status.ServerVersion, ".", 3)
	major, _ := strconv.Atoi(version[0])
	minor := 0
	if len(version) > 1 {
		minor, _ = strconv.Atoi(version[1])
	}
	if status.App != "audiobookshelf" || major < 2 || major == 2 && minor < 26 ||
		len(status.AuthMethods) == 0 || status.AuthMethods[0] != "local" {
		t.Fatalf("status NovelWave refuses: %+v", status)
	}
	var tokens struct {
		User struct{ AccessToken, RefreshToken string }
	}
	send(http.MethodPost, "/login", jsonType, `{"username":"listener","password":"Secret1234"}`,
		http.Header{"X-Return-Tokens": {"true"}}, http.StatusOK, &tokens)
	if tokens.User.AccessToken == "" || tokens.User.RefreshToken == "" {
		t.Fatalf("NovelWave login without tokens: %+v", tokens.User)
	}
	h := http.Header{
		"Authorization": {"Bearer " + tokens.User.AccessToken},
		"User-Agent":    {"AudiobookshelfApp/0.9.81 (Android 14)"},
	}

	// A form-encoded login is accepted like the JSON one.
	var form struct{ User struct{ Token string } }
	send(
		http.MethodPost,
		"/login",
		"application/x-www-form-urlencoded",
		url.Values{
			"username": {"listener"},
			"password": {"Secret1234"},
		}.Encode(),
		nil,
		http.StatusOK,
		&form,
	)
	if form.User.Token == "" {
		t.Fatal("form login without a token")
	}

	// The official app's play request: device, player and the formats it
	// plays; the session echoes the device with the server's additions.
	var session struct {
		ID          string
		MediaPlayer string
		DeviceInfo  map[string]any
		AudioTracks []absTrack
		Duration    float64
	}
	bookPath := "/api/items/" + absBookID(1)
	send(
		http.MethodPost,
		bookPath+"/play",
		jsonType,
		`{"deviceInfo":{"deviceId":"a1b2c3","clientName":"Abs Android",`+
			`"clientVersion":"0.9.81-beta","manufacturer":"Google","model":"Pixel 8","sdkVersion":34},`+
			`"forceDirectPlay":false,"forceTranscode":false,"supportedMimeTypes":["audio/flac","audio/mpeg","audio/mp4"],`+
			`"mediaPlayer":"exo-player"}`,
		h,
		http.StatusOK,
		&session,
	)
	if session.ID == "" || session.MediaPlayer != "exo-player" ||
		session.DeviceInfo["clientName"] != "Abs Android" ||
		session.DeviceInfo["deviceId"] != "a1b2c3" ||
		session.DeviceInfo["serverVersion"] != absVersion ||
		len(session.AudioTracks) != 1 ||
		session.Duration != 600 {
		t.Fatalf("play session = %+v", session)
	}

	// Its sync carries duration and timeListened; Now Playing names the app.
	send(http.MethodPost, "/api/session/"+session.ID+"/sync", jsonType,
		`{"currentTime":45.5,"timeListened":45.5,"duration":600}`, h, http.StatusOK, nil)
	found := false
	items := nowPlayingList()
	for itemIndex := range items {
		p := items[itemIndex]
		if p.User == "listener" {
			found = true
			if !strings.HasPrefix(p.Client, "AudiobookshelfApp/0.9.81") || p.Kind != "audiobook" {
				t.Errorf("now playing = %+v", p)
			}
		}
	}
	if !found {
		t.Fatal("the app's sync is not in Now Playing")
	}
	var progress absProgress
	send(http.MethodGet, "/api/me/progress/"+absBookID(1), "", "", h, http.StatusOK, &progress)
	if progress.CurrentTime != 45.5 || progress.Duration != 600 {
		t.Fatalf("progress after the app's sync = %+v", progress)
	}
	send(http.MethodPost, "/api/session/"+session.ID+"/close", jsonType,
		`{"currentTime":50,"timeListened":4.5,"duration":600}`, h, http.StatusOK, nil)
	send(http.MethodGet, "/api/me/progress/"+absBookID(1), "", "", h, http.StatusOK, &progress)
	if progress.CurrentTime != 50 {
		t.Fatalf("progress after closing = %+v", progress)
	}
}
