package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPhotoNotes: accounts that see a picture write notes on it, its day
// and its album; only the author (or an admin) changes one; an account
// with part of the group can't write on what it doesn't see; the diary
// lists the days with notes, newest first; a deleted picture loses its
// notes.
func TestPhotoNotes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values
		('Bilder', '/data/Bilder/Urlaub/a.jpg', 'Urlaub', 1, 1, '2025-07-10 09:00:00'),
		('Bilder', '/data/Bilder/Urlaub/b.jpg', 'Urlaub', 1, 1, '2025-07-12 10:00:00'),
		('Bilder', '/data/Bilder/Privat/c.jpg', 'Privat', 1, 1, '2025-08-01 10:00:00')`,
	); err != nil {
		t.Fatal(err)
	}

	// The handler reads the account's shares from the database.
	if err := database.ExecNErr(
		"insert into account_shares (username, media_group, kind, value) values ('tiger', 'picture_Bilder', 'folder', '/data/Bilder/Urlaub')",
	); err != nil {
		t.Fatal(err)
	}

	id := func(name string) string {
		return strconv.Itoa(int(database.Getdatarow[uint](false, "select id from pictures where location like ?", "%/"+name)))
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	// tiger sees the Urlaub folder only.
	tiger := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: []database.AccountShare{
		{Username: "tiger", MediaGroup: "picture_Bilder", Kind: "folder", Value: "/data/Bilder/Urlaub"},
	}}

	post := func(acc *userAccess, form url.Values) (int, string) {
		r := gin.New()
		r.POST("/n", func(c *gin.Context) { setClientSession(c, acc) }, HandlePhotoNote)

		req := httptest.NewRequest(http.MethodPost, "/n", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Code, w.Body.String()
	}

	note := func(acc *userAccess, kind, ref, text string) int {
		code, _ := post(acc, url.Values{"group": {"Bilder"}, "kind": {kind}, "ref": {ref}, "text": {text}})
		return code
	}

	for _, c := range []struct {
		acc             *userAccess
		kind, ref, text string
		want            int
	}{
		{anna, "picture", id("a.jpg"), "Am See", http.StatusOK},
		{anna, "day", "2025-07-10", "Erster Tag", http.StatusOK},
		{bob, "folder", "Urlaub", "Schöne Reise", http.StatusOK},
		{tiger, "day", "2025-07-12", "Regen", http.StatusOK},
		{anna, "day", "2025-07-11", "no pictures that day", http.StatusNotFound},
		{anna, "day", "2025-7-10", "bad day", http.StatusNotFound},
		{anna, "folder", "/data/Bilder", "a root", http.StatusNotFound},
		{anna, "tag", "x", "bad kind", http.StatusNotFound},
		{anna, "picture", id("a.jpg"), "  ", http.StatusBadRequest},
		{anna, "picture", id("a.jpg"), strings.Repeat("x", maxPhotoNote+1), http.StatusBadRequest},
		{tiger, "picture", id("c.jpg"), "not shared", http.StatusNotFound},
		{tiger, "folder", "Privat", "not shared", http.StatusNotFound},
		{tiger, "day", "2025-08-01", "not shared", http.StatusNotFound},
	} {
		if got := note(c.acc, c.kind, c.ref, c.text); got != c.want {
			t.Errorf("%s %s %s %.20q: %d, want %d", c.acc.Name, c.kind, c.ref, c.text, got, c.want)
		}
	}

	var p database.Picture

	p.ID = database.Getdatarow[uint](false, "select id from pictures where location like '%/a.jpg'")
	p.MediaGroup, p.Folder, p.TakenAt = "Bilder", "Urlaub", "2025-07-10 09:00:00"

	n := pictureNotesFor(bob, &p)
	if len(n.Picture) != 1 || n.Picture[0].Text != "Am See" || n.Picture[0].Edit ||
		len(n.Day) != 1 || n.DayRef != "2025-07-10" || len(n.Folder) != 1 || !pictureNotesFor(bob, &p).Folder[0].Edit {
		t.Fatalf("notes = %+v", n)
	}

	noteID := strconv.Itoa(int(n.Picture[0].ID))

	if code, _ := post(bob, url.Values{"id": {noteID}, "text": {"mine now"}}); code != http.StatusForbidden {
		t.Errorf("someone else's note changed: %d", code)
	}

	if code, _ := post(anna, url.Values{"id": {noteID}, "text": {"Am Gardasee"}}); code != http.StatusOK {
		t.Errorf("own note: %d", code)
	}

	if got := pictureNotesFor(anna, &p).Picture[0].Text; got != "Am Gardasee" {
		t.Errorf("changed = %q", got)
	}

	// The diary: the account's days with notes, newest first.
	days := func(acc *userAccess) string {
		q := photoQuery{Group: "Bilder"}
		q.limitTo(acc)

		return strings.Join(photoDiaryDaysOf(q, 0), ",")
	}

	if got := days(anna); got != "2025-07-12,2025-07-10" {
		t.Errorf("diary = %s", got)
	}

	// A day shows all its pictures, not a first few.
	for i := range 60 {
		database.ExecN("insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values ('Bilder', ?, 'Urlaub', 1, 1, ?)",
			"/data/Bilder/Urlaub/many"+strconv.Itoa(i)+".jpg", fmt.Sprintf("2025-07-20 10:%02d:00", i))
	}

	if got := len(photoDayPictures(photoQuery{Group: "Bilder"}, "2025-07-20")); got != 60 {
		t.Errorf("pictures of a day with 60: %d", got)
	}

	if code, _ := post(adminAccess, url.Values{"id": {noteID}, "delete": {"1"}}); code != http.StatusOK {
		t.Errorf("admin delete: %d", code)
	}

	day10 := strconv.Itoa(int(pictureNotesFor(anna, &p).Day[0].ID))
	if code, _ := post(anna, url.Values{"id": {day10}, "delete": {"1"}}); code != http.StatusOK {
		t.Errorf("own delete: %d", code)
	}

	if got := days(anna); got != "2025-07-12" {
		t.Errorf("diary after deleting = %s", got)
	}

	// A picture's notes go with it.
	if note(anna, "picture", id("b.jpg"), "weg") != http.StatusOK {
		t.Fatal("note on b")
	}

	bID := database.Getdatarow[uint](false, "select id from pictures where location like '%/b.jpg'")
	database.DeletePictures([]uint{bID})

	if n := database.Getdatarow[int](false, "select count() from picture_notes where kind = 'picture'"); n != 0 {
		t.Errorf("%d picture notes left", n)
	}
}
