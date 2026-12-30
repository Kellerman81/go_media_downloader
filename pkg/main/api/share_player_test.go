package api

import (
	"archive/zip"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestSharedPlayers(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)

	dir := t.TempDir()
	movie, audio, book, comic := filepath.Join(dir, "film.mp4"), filepath.Join(dir, "track.mp3"),
		filepath.Join(dir, "book.pdf"), filepath.Join(dir, "issue.cbz")
	nextTrack, episodeOne, episodeTwo, outsider := filepath.Join(
		dir,
		"next.mp3",
	), filepath.Join(
		dir,
		"zz-episode-one.mp4",
	),
		filepath.Join(
			dir,
			"aa-episode-two.mp4",
		), filepath.Join(
			dir,
			"unshared.mp3",
		)
	items := []string{movie, audio, book, nextTrack, episodeOne, episodeTwo, outsider}
	for itemIndex := range items {
		f := items[itemIndex]
		if err := os.WriteFile(f, []byte(filepath.Base(f)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Create(comic)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	page, err := z.Create("01.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(page, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	sqls := []string{
		"INSERT INTO dbmovies (id, title) VALUES (1, 'Film')",
		"INSERT INTO movies (id, dbmovie_id) VALUES (1, 1)",
		"INSERT INTO movie_files (id, movie_id, dbmovie_id, location) VALUES (10, 1, 1, '" + movie + "')",
		"INSERT INTO dbalbums (id, title) VALUES (1, 'Album'), (2, 'Outsider')",
		"INSERT INTO albums (id, dbalbum_id) VALUES (1, 1), (2, 2)",
		"INSERT INTO album_files (id, album_id, dbalbum_id, track_number, location) VALUES (10, 1, 1, 1, '" + audio + "'), (11, 1, 1, 2, '" + nextTrack + "'), (12, 2, 2, 1, '" + outsider + "')",
		"INSERT INTO dbseries (id, seriename) VALUES (1, 'Show')",
		"INSERT INTO series (id, dbserie_id) VALUES (1, 1), (2, 1)",
		"INSERT INTO dbserie_episodes (id, dbserie_id, season, episode) VALUES (1, 1, '1', '1'), (2, 1, '1', '2')",
		"INSERT INTO serie_episode_files (id, serie_id, dbserie_episode_id, location) VALUES (10, 1, 1, '" + episodeOne + "'), (11, 1, 2, '" + episodeTwo + "')",
		"INSERT INTO dbaudiobooks (id, title) VALUES (1, 'Audiobook')",
		"INSERT INTO audiobooks (id, dbaudiobook_id) VALUES (1, 1)",
		"INSERT INTO audiobook_files (id, audiobook_id, dbaudiobook_id, track_number, location) VALUES (10, 1, 1, 1, '" + audio + "'), (11, 1, 1, 2, '" + nextTrack + "')",
		"INSERT INTO dbbooks (id, title) VALUES (1, 'Book')",
		"INSERT INTO books (id, dbbook_id) VALUES (1, 1)",
		"INSERT INTO book_files (id, book_id, dbbook_id, location) VALUES (10, 1, 1, '" + book + "')",
		"INSERT INTO dbcomics (id, title) VALUES (1, 'Comic')",
		"INSERT INTO comics (id, dbcomic_id) VALUES (1, 1)",
		"INSERT INTO comic_files (id, comic_id, dbcomic_id, location) VALUES (10, 1, 1, '" + comic + "')",
	}
	for sqlIndex := range sqls {
		sql := sqls[sqlIndex]
		if err := database.ExecNErr(sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	AddWebRoutes(r.Group(""))
	r.POST("/create", func(c *gin.Context) {
		c.Set("session", &Session{UserID: "share-test", Role: database.RoleAdmin})
		HandleShareCreate(c)
	})
	create := func(kind, mode, fileID, password string, status int) string {
		t.Helper()
		w := serve(r, http.MethodPost, "/create", "", url.Values{
			"type": {kind}, "id": {"1"}, "mode": {mode}, "file_id": {fileID},
			"expires": {"1h"}, "password": {password},
		})
		if w.Code != status {
			t.Fatalf("create %s %s: %d %s", kind, mode, w.Code, w.Body)
		}
		if status != http.StatusOK {
			return ""
		}
		items := database.ShareLinksBy(new(string("share-test")))
		for itemIndex2 := range items {
			s := items[itemIndex2]
			if strings.Contains(w.Body.String(), s.Token) {
				return "/share/" + s.Token
			}
		}
		t.Fatal("response contains no saved token")
		return ""
	}
	get := func(path, cookie string, status int, contains string) *httptest.ResponseRecorder {
		t.Helper()
		w := serve(r, http.MethodGet, path, cookie, nil)
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			body := w.Body.String()
			t.Fatalf("%s: %d, want %d with %q, got %.400s", path, w.Code, status, contains, body)
		}
		return w
	}

	values := []string{
		"UPDATE dbmovies SET overview = 'A film about films.', genres = 'Drama,Comedy', runtime = 120, tagline = 'Roll it.' WHERE id = 1",
		"UPDATE dbserie_episodes SET identifier = 'S01E01', title = 'Pilot', overview = 'The first one.', first_aired = '2020-01-05' WHERE id = 1",
	}
	for valueIndex := range values {
		sql := values[valueIndex]
		if err := database.ExecNErr(sql); err != nil {
			t.Fatal(err)
		}
	}

	// The details of the entry, as in the Library.
	movieURL := create("movie", "player", "10", "", http.StatusOK)
	movieMarkup := get(movieURL, "", http.StatusOK, "lpShareRoot").Body.String()
	wants := []string{
		"A film about films.",
		"Roll it.",
		"120 min",
		">Drama<",
		">Comedy<",
		"film.mp4",
		"share-cover",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(movieMarkup, want) {
			t.Fatalf("movie page lacks %q:\n%.3000s", want, movieMarkup)
		}
	}
	episodeURL := create("series", "download", "10", "", http.StatusOK)
	get(episodeURL, "", http.StatusOK, "share-episode")
	get(episodeURL, "", http.StatusOK, "The first one.")
	seriesURL := create("series", "player", "", "geheim", http.StatusOK)
	get(seriesURL+"/play/10/info", "", http.StatusNotFound, "")
	seriesUnlock := serve(
		r,
		http.MethodPost,
		seriesURL,
		"",
		url.Values{"password": {"geheim"}},
	).Result().
		Cookies()
	if len(seriesUnlock) == 0 {
		t.Fatal("unlocking the series share did not set a cookie")
	}
	seriesCookie := seriesUnlock[0].Name + "=" + seriesUnlock[0].Value
	tcs := []struct{ path, cookie, first, second string }{
		{seriesURL, seriesCookie, "S01E01 · Pilot", "aa-episode-two.mp4"},
		{create("album", "player", "", "", http.StatusOK), "", "track.mp3", "next.mp3"},
		{create("audiobook", "player", "", "", http.StatusOK), "", "track.mp3", "next.mp3"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		markup := get(tc.path, tc.cookie, http.StatusOK, "lpPlayList(lpShareItems,1,").Body.String()
		if i, j := strings.Index(
			markup,
			tc.first,
		), strings.Index(
			markup,
			tc.second,
		); i == -1 || j <= i ||
			strings.Contains(markup, "unshared.mp3") {
			t.Fatal("playlist does not list just the entry's files in order")
		}
		get(tc.path+"/play/12/info", tc.cookie, http.StatusNotFound, "")
		get(tc.path+"/player/info", tc.cookie, http.StatusNotFound, "")
		get(tc.path+"/file/10", tc.cookie, http.StatusNotFound, "")
		get(tc.path+"/zip", tc.cookie, http.StatusNotFound, "")
	}
	create("album", "player", "10", "", http.StatusBadRequest)

	// The link's player reports like the Library's: each visitor's play
	// counts from 5% on, on the link and under share:<its account>.
	albumURL := create("album", "player", "", "", http.StatusOK)
	report := func(sid, kind, id, state string, status int) {
		t.Helper()
		w := serve(r, http.MethodPost, albumURL+"/progress", "", url.Values{
			"sid": {
				sid,
			},
			"kind":  {kind},
			"id":    {id},
			"state": {state},
			"pos":   {"10"},
			"dur":   {"100"},
		})
		if w.Code != status {
			t.Fatalf("progress %s %s %s: %d %s", sid, id, state, w.Code, w.Body)
		}
	}
	plays := func() (link, history int) {
		return database.Getdatarow[int](
				false,
				"select plays from share_links where token = ?",
				strings.TrimPrefix(albumURL, "/share/"),
			),
			database.Getdatarow[int](
				false,
				"select plays from play_history where username = 'share:share-test' and kind = 'track' and file_id = 10",
			)
	}
	resetNowPlaying()
	sidList := []string{"visitorone1", "visitortwo2"}
	for elementIndex := range sidList {
		report(sidList[elementIndex], "track", "10", "start", http.StatusOK)
		playedFor(t, "share"+sidList[elementIndex], 10*time.Second)
		report(sidList[elementIndex], "track", "10", "play", http.StatusOK)
		if link, history := plays(); link != elementIndex+1 || history != elementIndex+1 {
			t.Fatalf("after visitor %d: link %d, history %d plays", elementIndex+1, link, history)
		}
	}
	report("visitorone1", "track", "12", "play", http.StatusBadRequest)
	report("visitorone1", "movie", "10", "play", http.StatusBadRequest)
	if err := database.InsertUser(
		&database.User{Username: "Share:x", Role: database.RoleUser},
		"Secret1234",
	); err == nil {
		t.Fatal("an account name starting with share: was accepted")
	}
	legacy := database.ShareLink{
		Token:     "legacy-player-000001",
		Kind:      "album",
		EntryID:   1,
		Title:     "Album",
		Selection: `{"mode":"player","file_id":10}`,
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(database.ShareTimeFormat),
	}
	if err := database.AddShareLink(&legacy); err != nil {
		t.Fatal(err)
	}
	legacyURL := "/share/" + legacy.Token
	if w := get(
		legacyURL,
		"",
		http.StatusOK,
		"track.mp3",
	); strings.Contains(
		w.Body.String(),
		"next.mp3",
	) {
		t.Fatal("an existing single-track link now lists other tracks")
	}
	get(legacyURL+"/play/11/info", "", http.StatusNotFound, "")
	download := create("album", "download", "10", "", http.StatusOK)
	get(download+"/file/10", "", http.StatusOK, "track.mp3")
	get(download+"/file/11", "", http.StatusNotFound, "")
	// A download link plays its files too, and nothing else.
	get(download, "", http.StatusOK, "lpPlayList(lpShareItems,0,")
	// Found, though no real song (500, not 404).
	get(download+"/play/10/stream", "", http.StatusInternalServerError, "")
	get(download+"/play/11/stream", "", http.StatusNotFound, "")
	get(download+"/play/12/stream", "", http.StatusNotFound, "")

	for _, kind := range []string{"movie", "series", "album", "audiobook"} {
		link := create(kind, "download", "", "", http.StatusOK)
		markup := get(link, "", http.StatusOK, "lpPlayList(lpShareItems,0,").Body.String()
		if !strings.Contains(markup, link+"/file/10") {
			t.Errorf("%s: no download next to play", kind)
		}
		get(link+"/play/12/stream", "", http.StatusNotFound, "")
		w := serve(r, http.MethodPost, link+"/progress", "", url.Values{
			"sid": {"visitordl" + kind}, "kind": {libPlayKinds[kind]}, "id": {"10"}, "state": {"start"}, "pos": {"0"}, "dur": {"100"},
		})
		if w.Code != http.StatusOK {
			t.Errorf("%s: progress %d %s", kind, w.Code, w.Body)
		}
	}

	locked := create("album", "download", "", "geheim", http.StatusOK)
	get(locked+"/play/10/stream", "", http.StatusNotFound, "")

	for _, kind := range []string{"book", "comic"} {
		link := create(kind, "download", "", "", http.StatusOK)
		if strings.Contains(get(link, "", http.StatusOK, link+"/file/10").Body.String(), "lpShareItems") {
			t.Errorf("%s: a download link got a player", kind)
		}
		get(link+"/play/10/content", "", http.StatusNotFound, "")
		get(link+"/player/content", "", http.StatusNotFound, "")
		get(link+"/player/pages", "", http.StatusNotFound, "")
	}

	bookURL := create("book", "player", "10", "geheim", http.StatusOK)
	get(bookURL+"/player/content", "", http.StatusNotFound, "")
	w := serve(r, http.MethodPost, bookURL, "", url.Values{"password": {"geheim"}})
	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("unlock: %d %.400s", w.Code, w.Body.String())
	}
	cookie := cookies[0].Name + "=" + cookies[0].Value
	get(bookURL, cookie, http.StatusOK, "libShareReaderURL")
	w = get(bookURL+"/player/content?id=11", cookie, http.StatusOK, "book.pdf")
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Error("shared ebook should not be cached")
	}
	req := httptest.NewRequest(http.MethodGet, bookURL+"/player/content", nil)
	req.Header.Set("Range", "bytes=0-3")
	req.Header.Set("Cookie", cookie)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent || w.Body.String() != "book" {
		t.Errorf("ebook range: %d %q", w.Code, w.Body)
	}

	comicURL := create("comic", "player", "10", "", http.StatusOK)
	get(comicURL, "", http.StatusOK, "crShared = true")
	get(comicURL+"/player/pages", "", http.StatusOK, `"pages":1`)
	get(comicURL+"/player/page/0", "", http.StatusOK, "PNG")
	get(comicURL+"/player/page/2", "", http.StatusNotFound, "")

	token := strings.TrimPrefix(movieURL, "/share/")
	s, err := database.GetShareLink(&token)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U"), 0o600); err != nil {
		t.Fatal(err)
	}
	hlsSessions.Store("shared-test", &hlsSession{shareID: s.ID, kind: "movie", id: "10", dir: dir})
	t.Cleanup(func() { hlsSessions.Delete("shared-test") })
	get(movieURL+"/player/segment/shared-test/index.m3u8", "", http.StatusOK, "#EXTM3U")
	otherMovieURL := create("movie", "player", "10", "", http.StatusOK)
	get(otherMovieURL+"/player/segment/shared-test/index.m3u8", "", http.StatusNotFound, "")
	series, err := database.GetShareLink(new(strings.TrimPrefix(seriesURL, "/share/")))
	if err != nil {
		t.Fatal(err)
	}
	hlsSessions.Store(
		"shared-episode",
		&hlsSession{shareID: series.ID, kind: "episode", id: "11", dir: dir},
	)
	t.Cleanup(func() { hlsSessions.Delete("shared-episode") })
	get(seriesURL+"/player/segment/shared-episode/index.m3u8", "", http.StatusNotFound, "")
	get(
		seriesURL+"/player/segment/shared-episode/index.m3u8",
		seriesCookie,
		http.StatusOK,
		"#EXTM3U",
	)
	get(movieURL+"/player/segment/shared-episode/index.m3u8", "", http.StatusNotFound, "")
	if err := database.ExecNErr(
		"UPDATE serie_episode_files SET serie_id = 2 WHERE id = 11",
	); err != nil {
		t.Fatal(err)
	}
	get(
		seriesURL+"/player/segment/shared-episode/index.m3u8",
		seriesCookie,
		http.StatusNotFound,
		"",
	)
	if hlsOwnedBy(
		withSession(&Session{Role: database.RoleUser, UserID: "share-test"}),
		"shared-test",
	) {
		t.Fatal("an account could access a standalone HLS session")
	}
	past := time.Now().Add(-time.Hour).UTC().Format(database.ShareTimeFormat)
	if err := database.ExecNErr("UPDATE share_links SET expires_at = ? WHERE token = ?",
		&past, &token); err != nil {
		t.Fatal(err)
	}
	get(movieURL+"/player/segment/shared-test/index.m3u8", "", http.StatusNotFound, "")
}
