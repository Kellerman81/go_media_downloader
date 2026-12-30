package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestPhotoFeedbackPage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{PhotoSettings: config.PhotoSettings{PhotoPublic: true}},
		Paths:   []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "Bilder", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	items := []string{
		`insert into pictures (id, media_group, location, folder, file_size, file_mtime, taken_at) values
		(1, 'Bilder', '/data/Bilder/Urlaub/liked.jpg', 'Urlaub', 1, 1, '2025-07-10 09:00:00'),
		(2, 'Bilder', '/data/Bilder/Urlaub/disliked.jpg', 'Urlaub', 1, 1, '2025-07-11 09:00:00'),
		(3, 'Bilder', '/data/Bilder/Urlaub/mixed.jpg', 'Urlaub', 1, 1, '2025-07-12 09:00:00')`,
		`insert into picture_likes (picture_id, visitor, value) values
		(1, 'v1', 1), (1, 'v2', 1), (1, 'v3', 1), (2, 'v1', -1), (2, 'v2', -1), (3, 'v1', 1), (3, 'v2', -1)`,
		"insert into picture_comments (picture_id, album_id, name, text, visitor) values (1, 0, 'Eva', 'Wonderful <b>light</b>', 'x'), (2, 0, 'Max', 'again', 'y')",
		`insert into picture_notes (media_group, kind, ref, username, text) values
		('Bilder', 'picture', '1', 'anna', 'Am See'), ('Bilder', 'day', '2025-07-11', 'bob', 'Regentag'),
		('Bilder', 'folder', 'Urlaub', 'anna', 'Sommer 2025')`,
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	get := func(acc *userAccess, query string) *httptest.ResponseRecorder {
		r := gin.New()
		r.GET(
			"/photos/feedback",
			func(c *gin.Context) { setClientSession(c, acc) },
			PhotoFeedbackPage,
		)

		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/photos/feedback?"+query, nil))

		return w
	}

	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	if w := get(bob, ""); w.Code != http.StatusSeeOther {
		t.Errorf("non-admin: %d, want a redirect", w.Code)
	}

	// Comments: searched by name and text, escaped.
	if body := get(
		adminAccess,
		"q="+url.QueryEscape("light"),
	).Body.String(); !strings.Contains(body, "Wonderful &lt;b&gt;light&lt;/b&gt;") ||
		strings.Contains(body, ">again<") {
		t.Error("comments: search for light")
	}

	if body := get(
		adminAccess,
		"q=nothing",
	).Body.String(); strings.Contains(body, "Wonderful") ||
		!strings.Contains(body, "No comments found.") {
		t.Error("comments: search without hits")
	}

	// Notes: every kind, newest first, searched by text and author.
	body := get(adminAccess, "tab=notes").Body.String()
	if !strings.Contains(body, "Am See") || !strings.Contains(body, `/photos/diary?group=Bilder`) ||
		!strings.Contains(body, "2025-07-11") ||
		!strings.Contains(body, "fa-folder") ||
		strings.Index(body, "Sommer 2025") > strings.Index(body, "Am See") ||
		!strings.Contains(body, `/photos/thumb/1"`) {
		t.Error("notes: kinds or order")
	}

	if body := get(
		adminAccess,
		"tab=notes&q=bob",
	).Body.String(); !strings.Contains(body, "Regentag") ||
		strings.Contains(body, "Am See") {
		t.Error("notes: search by author")
	}

	// Private notes are listed without their text and not found by it.
	database.ExecN(
		"insert into picture_notes (media_group, kind, ref, username, text, private) values ('Bilder', 'day', '2025-07-12', 'carl', 'Geheimnis', 1)",
	)

	if body := get(adminAccess, "tab=notes").Body.String(); strings.Contains(body, "Geheimnis") ||
		!strings.Contains(body, "carl") || !strings.Contains(body, "Only its author reads") ||
		!strings.Contains(body, "Am See") {
		t.Error("notes: a private note shows its text to admins or isn't listed")
	}

	if body := get(adminAccess, "tab=notes&q=Geheim").Body.String(); strings.Contains(body, "carl") {
		t.Error("notes: the search finds a private note by its text")
	}

	// An admin deletes a note whose folder has no pictures any more.
	database.ExecN(
		"insert into picture_notes (id, media_group, kind, ref, username, text) values (99, 'Bilder', 'folder', 'Gone', 'anna', 'old')",
	)

	pr := gin.New()
	pr.POST(
		"/photos/note",
		func(c *gin.Context) { setClientSession(c, adminAccess) },
		HandlePhotoNote,
	)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/photos/note", strings.NewReader("id=99&delete=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	pr.ServeHTTP(w, req)

	if w.Code != http.StatusOK ||
		database.Getdatarow[int](false, "select count() from picture_notes where id = 99") != 0 {
		t.Errorf("orphaned note not deleted: %d %s", w.Code, w.Body.String())
	}

	// Votes: most liked and most disliked.
	if top := database.TopVotedPictures(
		false,
		new(10),
	); len(top) != 2 || top[0].PictureID != 1 || top[0].Likes != 3 ||
		top[1].PictureID != 3 {
		t.Errorf("most liked: %+v", top)
	}

	if top := database.TopVotedPictures(
		true,
		new(10),
	); len(top) != 2 || top[0].PictureID != 2 || top[0].Dislikes != 2 ||
		top[1].PictureID != 3 {
		t.Errorf("most disliked: %+v", top)
	}

	body = get(adminAccess, "tab=votes").Body.String()
	if !strings.Contains(body, "Most liked") || !strings.Contains(body, "liked.jpg") ||
		!strings.Contains(body, "disliked.jpg") ||
		!strings.Contains(body, `phHide(&#39;1&#39;,true)`) {
		t.Error("votes tab")
	}
}
