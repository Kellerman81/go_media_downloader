package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
)

// TestPhotoNotes: accounts that see a picture write notes on it, its day
// and its album; only the author changes one, an admin can delete it; an account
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
		return strconv.Itoa(
			int(
				database.Getdatarow[uint](
					false,
					"select id from pictures where location like ?",
					"%/"+name,
				),
			),
		)
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	// tiger sees the Urlaub folder only.
	tiger := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: []database.AccountShare{
		{
			Username:   "tiger",
			MediaGroup: "picture_Bilder",
			Kind:       "folder",
			Value:      "/data/Bilder/Urlaub",
		},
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
		code, _ := post(
			acc,
			url.Values{"group": {"Bilder"}, "kind": {kind}, "ref": {ref}, "text": {text}},
		)
		return code
	}

	items := []struct {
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
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := note(c.acc, c.kind, c.ref, c.text); got != c.want {
			t.Errorf("%s %s %s %.20q: %d, want %d", c.acc.Name, c.kind, c.ref, c.text, got, c.want)
		}
	}

	var p database.Picture

	p.ID = database.Getdatarow[uint](false, "select id from pictures where location like '%/a.jpg'")
	p.MediaGroup, p.Folder, p.TakenAt = "Bilder", "Urlaub", "2025-07-10 09:00:00"

	n := pictureNotesFor(bob, &p)
	if len(n.Picture) != 1 || n.Picture[0].Text != "Am See" || n.Picture[0].Edit ||
		len(
			n.Day,
		) != 1 || n.DayRef != "2025-07-10" || len(n.Folder) != 1 || !pictureNotesFor(bob, &p).Folder[0].Edit {
		t.Fatalf("notes = %+v", n)
	}

	noteID := strconv.Itoa(int(n.Picture[0].ID))

	if code, _ := post(
		bob,
		url.Values{"id": {noteID}, "text": {"mine now"}},
	); code != http.StatusForbidden {
		t.Errorf("someone else's note changed: %d", code)
	}

	if code, _ := post(
		anna,
		url.Values{"id": {noteID}, "text": {"Am Gardasee"}},
	); code != http.StatusOK {
		t.Errorf("own note: %d", code)
	}

	if got := pictureNotesFor(anna, &p).Picture[0].Text; got != "Am Gardasee" {
		t.Errorf("changed = %q", got)
	}

	// An admin neither rewrites someone else's note nor changes its privacy.
	boss := &userAccess{Name: "boss", Role: database.RoleAdmin}
	if code, _ := post(
		boss,
		url.Values{"id": {noteID}, "text": {"rewritten"}, "private": {"1"}},
	); code != http.StatusForbidden {
		t.Errorf("an admin changed someone else's note: %d", code)
	}

	if got := pictureNotesFor(boss, &p).Picture; len(got) != 1 || got[0].Text != "Am Gardasee" ||
		got[0].Private || got[0].Edit || !got[0].Del {
		t.Errorf("anna's note for an admin = %+v", got)
	}

	if got := pictureNotesFor(anna, &p).Picture[0]; !got.Edit || !got.Del {
		t.Errorf("own note = %+v", got)
	}

	if code, _ := post(
		bob,
		url.Values{"id": {noteID}, "delete": {"1"}},
	); code != http.StatusForbidden {
		t.Errorf("someone else's note deleted: %d", code)
	}

	// The diary: the account's days with notes, oldest first.
	days := func(acc *userAccess) string {
		q := photoQuery{Group: "Bilder"}
		q.limitTo(acc)

		return logger.JoinStringsSep(photoDiaryAllDays(q, new(accName(acc))), ",")
	}

	if got := days(anna); got != "2025-07-10,2025-07-12" {
		t.Errorf("diary = %s", got)
	}

	// A day shows all its pictures, not a first few.
	for iteration := range 60 {
		database.ExecN(
			"insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values ('Bilder', ?, 'Urlaub', 1, 1, ?)",
			"/data/Bilder/Urlaub/many"+strconv.Itoa(
				iteration,
			)+".jpg",
			fmt.Sprintf("2025-07-20 10:%02d:00", iteration),
		)
	}

	if got := len(photoDayPictures(photoQuery{Group: "Bilder"}, "2025-07-20")); got != 60 {
		t.Errorf("pictures of a day with 60: %d", got)
	}

	if code, _ := post(
		adminAccess,
		url.Values{"id": {noteID}, "delete": {"1"}},
	); code != http.StatusOK {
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

	if n := database.Getdatarow[int](
		false,
		"select count() from picture_notes where kind = 'picture'",
	); n != 0 {
		t.Errorf("%d picture notes left", n)
	}
}

// TestPhotoTrips: a gap of more than gap days between two noted days
// starts a new trip; exactly gap days apart stays one.
func TestPhotoTrips(t *testing.T) {
	days := []string{
		"2025-06-01", "2025-06-03", "2025-06-17", // 14 days: still the same trip
		"2025-07-02", // 15 days later: a new one
		"bad",
		"2026-07-01", "2026-07-02",
	}

	var got []string
	trs := photoTrips(days, 14)
	for trIndex := range trs {
		tr := trs[trIndex]
		got = append(got, logger.JoinStringsSep(tr.Days, ","))
	}

	want := []string{"2025-06-01,2025-06-03,2025-06-17", "2025-07-02", "2026-07-01,2026-07-02"}
	if !slices.Equal(got, want) {
		t.Errorf("trips = %q, want %q", got, want)
	}

	if len(photoTrips(nil, 14)) != 0 {
		t.Error("trips without days")
	}
}

// TestPhotoDiaryHideAndPrivate: a picture hidden from an account's diary
// leaves only that account's diary; a picture's notes show next to it, in
// the order of the day; an account with private notes keeps them (and its
// days) from the others.
func TestPhotoDiaryHideAndPrivate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values
		('Bilder', '/data/Bilder/Reise/a.jpg', 'Reise', 1, 1, '2025-07-10 09:00:00'),
		('Bilder', '/data/Bilder/Reise/b.jpg', 'Reise', 1, 1, '2025-07-10 10:00:00'),
		('Bilder', '/data/Bilder/Reise/c.jpg', 'Reise', 1, 1, '2025-07-10 11:00:00'),
		('Bilder', '/data/Bilder/Reise/d.jpg', 'Reise', 1, 1, '2025-07-11 11:00:00')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups) values ('anna', 'x', 'user', 'picture_Bilder'), ('bob', 'x', 'user', 'picture_Bilder')",
	); err != nil {
		t.Fatal(err)
	}

	id := func(name string) uint {
		return database.Getdatarow[uint](
			false,
			"select id from pictures where location like ?",
			"%/"+name,
		)
	}
	ref := func(name string) string { return strconv.FormatUint(uint64(id(name)), 10) }

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}

	notes := []struct{ kind, ref, user, text string }{
		{"picture", ref("b.jpg"), "anna", "Note on b"},
		{"day", "2025-07-10", "anna", "Day one"},
		{"day", "2025-07-11", "bob", "Bob's day"},
	}
	for i := range notes {
		n := &notes[i]
		if _, err := database.AddPictureNote(
			new("Bilder"),
			&n.kind,
			&n.ref,
			&n.user,
			&n.text,
			new(false),
		); err != nil {
			t.Fatal(err)
		}
	}

	hide := func(acc *userAccess, name, on string) int {
		r := gin.New()
		r.POST("/h/:id", func(c *gin.Context) { setClientSession(c, acc) }, HandlePhotoDiaryHide)

		req := httptest.NewRequest(
			http.MethodPost,
			"/h/"+ref(name),
			strings.NewReader(url.Values{"hide": {on}}.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Code
	}

	cards := func(acc *userAccess, showHidden bool) string {
		q := photoQuery{Group: "Bilder"}
		q.limitTo(acc)

		return renderComponentToString(
			gomponents.Group(
				photoDiaryCards(q, "/photos", acc, []string{"2025-07-10"}, showHidden),
			),
		)
	}

	// b's note comes after a's tile and before c's.
	page := cards(anna, false)
	a, b, c := strings.Index(
		page,
		"/view/"+ref("a.jpg"),
	), strings.Index(
		page,
		"Note on b",
	), strings.Index(
		page,
		"/view/"+ref("c.jpg"),
	)
	if a < 0 || b < 0 || c < 0 || a >= b || b >= c {
		t.Fatalf("order a %d, note on b %d, c %d", a, b, c)
	}

	if code := hide(anna, "a.jpg", "1"); code != http.StatusOK {
		t.Fatalf("hide: %d", code)
	}

	if strings.Contains(cards(anna, false), "/view/"+ref("a.jpg")) {
		t.Error("a hidden picture shows in the diary")
	}

	if !strings.Contains(cards(anna, true), "ph-diary-hidden") {
		t.Error("with hidden pictures shown, a isn't marked hidden")
	}

	if !strings.Contains(cards(bob, false), "/view/"+ref("a.jpg")) {
		t.Error("anna's hiding hid a from bob")
	}

	if code := hide(
		anna,
		"a.jpg",
		"",
	); code != http.StatusOK ||
		!strings.Contains(cards(anna, false), "/view/"+ref("a.jpg")) {
		t.Errorf("shown again: %d", code)
	}

	// Private notes: anna's notes and days leave bob's diary, not hers.
	days := func(acc *userAccess) string {
		q := photoQuery{Group: "Bilder"}
		q.limitTo(acc)

		return strings.Join(photoDiaryAllDays(q, new(accName(acc))), ",")
	}

	if got := days(bob); got != "2025-07-10,2025-07-11" {
		t.Fatalf("bob's diary = %s", got)
	}

	if err := database.SetUserSetting(
		new("anna"),
		new(database.NotePrivateSetting),
		new("1"),
	); err != nil {
		t.Fatal(err)
	}

	if got := days(bob); got != "2025-07-11" {
		t.Errorf("bob's diary with anna's notes private = %s", got)
	}

	if got := days(anna); got != "2025-07-10,2025-07-11" {
		t.Errorf("anna's own diary = %s", got)
	}

	if strings.Contains(cards(bob, false), "Note on b") ||
		!strings.Contains(cards(anna, false), "Note on b") {
		t.Error("a private note shows to someone else or not to its author")
	}

	// One private note: anna's notes are public again, only "Note on b" isn't.
	if err := database.SetUserSetting(
		new("anna"),
		new(database.NotePrivateSetting),
		new(""),
	); err != nil {
		t.Fatal(err)
	}

	noteID := database.Getdatarow[uint](
		false,
		"select id from picture_notes where text = 'Note on b'",
	)
	r := gin.New()
	r.POST("/note", func(c *gin.Context) { setClientSession(c, anna) }, HandlePhotoNote)

	req := httptest.NewRequest(http.MethodPost, "/note", strings.NewReader(url.Values{
		"id": {strconv.FormatUint(uint64(noteID), 10)}, "text": {"Note on b"}, "private": {"1"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("make private: %d %s", w.Code, w.Body)
	}

	if strings.Contains(cards(bob, false), "Note on b") ||
		!strings.Contains(cards(anna, false), "Note on b") {
		t.Error("the private note shows to bob or not to anna")
	}

	if !strings.Contains(cards(bob, false), "Day one") {
		t.Error("anna's other notes left bob's diary")
	}

	if !strings.Contains(cards(anna, false), `private&#34;:true`) {
		t.Error("the note's private flag isn't in anna's page")
	}
}
