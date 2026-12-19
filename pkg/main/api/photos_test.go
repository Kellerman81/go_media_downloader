package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// TestPhotoFacetsRoots: a group's root folders are albums as a whole (the
// pictures right in a root have no album of their own); an account with a
// share sees only the roots it was given whole, and the albums of the
// folders shared to it.
func TestPhotoFacetsRoots(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "bilder", Path: "/data/Bilder"},
			{Name: "balkan", Path: "/data/Balkan"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}, {TemplatePath: "balkan"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values
		('Bilder', '/data/Bilder/Norwegen/a.jpg', 'Norwegen', 1, 1),
		('Bilder', '/data/Bilder/Privat/b.jpg', 'Privat', 1, 1),
		('Bilder', '/data/Balkan/c.jpg', '', 1, 1),
		('Bilder', '/data/Balkan/d.jpg', '', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	albums := func(acc *userAccess) string {
		q := photoQueryOf(url.Values{"group": {"Bilder"}})
		q.limitTo(acc)

		var out []string
		items := photoFacets(q)["folder"]
		for itemIndex := range items {
			f := items[itemIndex]
			out = append(out, f.Value+":"+string(rune('0'+f.Count)))
		}

		return logger.JoinStringsSep(out, ",")
	}

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}
	if got := albums(admin); got != "/data/Bilder:2,/data/Balkan:2,Norwegen:1,Privat:1" {
		t.Errorf("admin: %s", got)
	}

	tiger := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: []database.AccountShare{
		{
			Username:   "tiger",
			MediaGroup: "picture_Bilder",
			Kind:       "folder",
			Value:      "/data/Bilder/Norwegen",
		},
		{Username: "tiger", MediaGroup: "picture_Bilder", Kind: "folder", Value: "/data/Balkan"},
	}}
	if got := albums(tiger); got != "/data/Balkan:2,Norwegen:1" {
		t.Errorf("share: %s", got)
	}
}

// TestPhotoFacetsNarrow: a chosen album narrows the other filters (not
// itself), a chosen value stays among the choices, and all are sorted.
func TestPhotoFacetsNarrow(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, place, taken_at, file_size, file_mtime) values
		('Bilder', '/data/Bilder/Norwegen/a.jpg', 'Norwegen', 'Tromsø', '2023-07-01', 1, 1),
		('Bilder', '/data/Bilder/Norwegen/b.jpg', 'Norwegen', 'Bergen', '2023-07-02', 1, 1),
		('Bilder', '/data/Bilder/Italien/c.jpg', 'Italien', 'Rom', '2021-05-01', 1, 1),
		('Bilder', '/data/Bilder/Italien/d.jpg', 'Italien', 'Rom', '2021-05-02', 1, 1),
		('Bilder', '/data/Bilder/Italien/e.jpg', 'Italien', 'Amalfi', '2021-05-03', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	values := func(f []photoFacet) string {
		var out []string
		for elementIndex := range f {
			x := f[elementIndex]
			out = append(out, x.Value)
		}

		return logger.JoinStringsSep(out, ",")
	}

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}

	q := photoQueryOf(url.Values{"group": {"Bilder"}})
	q.limitTo(admin)

	f := photoFacets(q)
	if got := values(f["place"]); got != "Amalfi,Bergen,Rom,Tromsø" {
		t.Errorf("places sorted: %s", got)
	}

	q = photoQueryOf(url.Values{"group": {"Bilder"}, "folder": {"Norwegen"}})
	q.limitTo(admin)

	f = photoFacets(q)
	if got := values(f["place"]); got != "Bergen,Tromsø" {
		t.Errorf("places of Norwegen: %s", got)
	}

	if got := values(f["year"]); got != "2023" {
		t.Errorf("years of Norwegen: %s", got)
	}

	// The album choice itself isn't narrowed by the album.
	if got := values(
		f["folder"],
	); !strings.Contains(got, "Italien") ||
		!strings.Contains(got, "Norwegen") {
		t.Errorf("albums: %s", got)
	}

	// A place of another album, chosen: it stays, without pictures.
	q = photoQueryOf(url.Values{"group": {"Bilder"}, "folder": {"Norwegen"}, "place": {"Rom"}})
	q.limitTo(admin)

	if got := values(photoFacets(q)["place"]); got != "Bergen,Tromsø,Rom" {
		t.Errorf("chosen place kept: %s", got)
	}

	// Several values of a filter: pictures with any of them; the filters
	// still narrow each other.
	q = photoQueryOf(
		url.Values{
			"group": {"Bilder"},
			"place": {"Rom", "Bergen", "Rom", ""},
			"year":  {"2021", "2023"},
		},
	)
	q.limitTo(admin)

	if n := photoCount(q); n != 3 || len(q.Place) != 2 {
		t.Errorf("Rom or Bergen: %d pictures, places %v", n, q.Place)
	}

	if got := values(
		photoFacets(q)["folder"],
	); !strings.Contains(got, "Italien") ||
		!strings.Contains(got, "Norwegen") {
		t.Errorf("albums of Rom or Bergen: %s", got)
	}

	q = photoQueryOf(
		url.Values{
			"group":  {"Bilder"},
			"folder": {"Norwegen", "/data/Bilder/Italien"},
			"place":  {"Amalfi", "Tromsø"},
		},
	)
	q.limitTo(admin)

	if n := photoCount(q); n != 2 {
		t.Errorf("two albums, two places: %d pictures", n)
	}

	if got := q.values().
		Encode(); got != "folder=Norwegen&folder=%2Fdata%2FBilder%2FItalien&group=Bilder&place=Amalfi&place=Troms%C3%B8" {
		t.Errorf("values: %s", got)
	}
}

// TestContentFacetsSortedTranslated: the contents are sorted as the account
// reads them, in its language.
func TestContentFacetsSortedTranslated(t *testing.T) {
	loadLanguages(testLanguagesDir)

	order := func(lang string) string {
		f := []photoFacet{{Value: "map"}, {Value: "drawing"}, {Value: "text"}}
		sortFacets(f, contentSortLabel(lang))

		return f[0].Value + "," + f[1].Value + "," + f[2].Value
	}

	if got := order("en"); got != "drawing,map,text" {
		t.Errorf("en: %s", got)
	}

	if got := order("de"); got != "map,text,drawing" { // Karte, Text, Zeichnung
		t.Errorf("de: %s", got)
	}
}

// TestPhotoCast: the viewer gets a device URL signed for one picture; the
// device loads the picture with it, but not another picture nor with the
// token of a player file.
func TestPhotoCast(t *testing.T) {
	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: dir}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	jpg := []byte("\xff\xd8\xff\xe0 not really a jpeg")
	items := []string{"a.jpg", "b.jfif"}
	for itemIndex := range items {
		n := items[itemIndex]
		if err := os.WriteFile(filepath.Join(dir, n), jpg, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values ('Bilder', ?, '', 30, 1), ('Bilder', ?, '', 30, 1)`,
		filepath.Join(dir, "a.jpg"),
		filepath.Join(dir, "b.jfif"),
	); err != nil {
		t.Fatal(err)
	}

	var ids []uint
	values := []string{"a.jpg", "b.jfif"}
	for valueIndex := range values {
		n := values[valueIndex]
		ids = append(
			ids,
			database.Getdatarow[uint](
				false,
				"select id from pictures where location = ?",
				filepath.Join(dir, n),
			),
		)
	}

	gin.SetMode(gin.TestMode)

	r := gin.New()
	g := r.Group("")
	g.GET(
		"/photos/cast/:id",
		func(c *gin.Context) { setClientSession(c, adminAccess) },
		HandlePhotoCast,
	)
	g.GET("/cast/:token/:kind/:id/view", HandleCastPhoto)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w
	}

	var d struct{ URL, Type string }

	w := get("/photos/cast/" + strconv.Itoa(int(ids[1])))
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || w.Code != http.StatusOK {
		t.Fatalf("cast: %d %s", w.Code, w.Body)
	}

	if d.Type != "image/jpeg" ||
		!strings.HasSuffix(d.URL, "/photo/"+strconv.Itoa(int(ids[1]))+"/view") {
		t.Errorf("cast = %+v", d)
	}

	if w := get(d.URL); w.Code != http.StatusOK || w.Body.String() != string(jpg) ||
		w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("device: %d %q", w.Code, w.Body)
	}

	other := strings.Replace(
		d.URL,
		"/photo/"+strconv.Itoa(int(ids[1]))+"/",
		"/photo/"+strconv.Itoa(int(ids[0]))+"/",
		1,
	)
	movie := strings.Replace(d.URL, "/photo/", "/movie/", 1)

	paths := []string{other, movie}
	for pathIndex := range paths {
		path := paths[pathIndex]
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// TestPhotoVideoPlayFile: the player plays a picture folder's video for
// accounts that see it, never a still picture through that kind.
func TestPhotoVideoPlayFile(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values
		('Bilder', '/data/Bilder/a.mp4', '', 1, 1), ('Bilder', '/data/Bilder/b.jpg', '', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	id := func(loc string) string {
		return strconv.Itoa(
			int(
				database.Getdatarow[uint](false, "select id from pictures where location = ?", loc),
			),
		)
	}

	gin.SetMode(gin.TestMode)

	play := func(picture string, set func(*gin.Context)) (string, bool) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		set(c)
		c.Params = gin.Params{{Key: "kind", Value: "picture"}, {Key: "id", Value: picture}}
		loc, _, ok := playFileFor(c)

		return loc, ok
	}

	if loc, ok := play(id("/data/Bilder/a.mp4"), asAdmin); !ok || loc != "/data/Bilder/a.mp4" {
		t.Errorf("video = %q %v", loc, ok)
	}

	if _, ok := play(id("/data/Bilder/b.jpg"), asAdmin); ok {
		t.Error("a still picture plays")
	}

	if _, ok := play(
		id("/data/Bilder/a.mp4"),
		func(c *gin.Context) { asUser(c, database.RoleUser, "movie_EN") },
	); ok {
		t.Error("an account without the picture group plays the video")
	}
}

// TestPhotoPosition: an admin sets the position of pictures by hand (named
// after the searched place when the position has no known one), a rescan
// keeps it, and clearing it brings back the file's own on the next scan.
func TestPhotoPosition(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	fileLat, fileLon := 52.5, 13.4
	scan := func() {
		if _, err := database.UpsertPicture(&database.Picture{
			MediaGroup: "Bilder", Location: "/data/Bilder/a.jpg", FileSize: 1, FileMtime: 2,
			Latitude: &fileLat, Longitude: &fileLon,
		}); err != nil {
			t.Fatal(err)
		}
	}
	scan()

	id := database.Getdatarow[uint](
		false,
		"select id from pictures where location = '/data/Bilder/a.jpg'",
	)

	gin.SetMode(gin.TestMode)

	post := func(acc *userAccess, form url.Values) int {
		r := gin.New()
		r.POST("/p", func(c *gin.Context) { setClientSession(c, acc) }, HandlePhotoPosition)
		form.Set("id", strconv.Itoa(int(id)))
		req := httptest.NewRequest(http.MethodPost, "/p", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Code
	}

	state := func() string {
		p, err := database.GetPicture(&id)
		if err != nil {
			t.Fatal(err)
		}

		lat := "-"
		if p.Latitude != nil {
			lat = strconv.FormatFloat(*p.Latitude, 'f', 2, 64)
		}

		return lat + " " + p.Place + " " + strconv.FormatBool(p.LocationManual)
	}

	user := &userAccess{Name: "u", Role: database.RoleUser}
	if code := post(
		user,
		url.Values{"lat": {"48.85"}, "lon": {"2.29"}},
	); code != http.StatusBadRequest {
		t.Errorf("user: %d", code)
	}

	if code := post(
		adminAccess,
		url.Values{"lat": {"91"}, "lon": {"2.29"}},
	); code != http.StatusBadRequest {
		t.Errorf("bad latitude: %d", code)
	}

	if code := post(
		adminAccess,
		url.Values{"lat": {"-48.85"}, "lon": {"-122.29"}, "name": {"Point Nemo, Pacific"}},
	); code != http.StatusOK {
		t.Fatalf("set: %d", code)
	}

	if got := state(); got != "-48.85 Point Nemo true" {
		t.Errorf("set = %q", got)
	}

	scan()

	if got := state(); got != "-48.85 Point Nemo true" {
		t.Errorf("after the scan = %q", got)
	}

	if code := post(adminAccess, url.Values{"clear": {"1"}}); code != http.StatusOK {
		t.Fatalf("clear: %d", code)
	}

	if got := state(); got != "-  false" {
		t.Errorf("cleared = %q", got)
	}

	scan()

	if got := state(); got != "52.50  false" {
		t.Errorf("rescanned = %q", got)
	}
}

// The library's details show every visitor's likes and comments with
// where they came from; only admins get the link there.
func TestPhotoFeedbackOf(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if err := database.ExecNErr(
		"insert into pictures (media_group, location, folder, file_size, file_mtime) values ('Bilder', '/p/a.jpg', 'p', 1, 1), ('Bilder', '/p/b.jpg', 'p', 1, 1)",
	); err != nil {
		t.Fatal(err)
	}

	a := database.Getdatarow[uint](false, "select id from pictures where location = '/p/a.jpg'")
	b := database.Getdatarow[uint](false, "select id from pictures where location = '/p/b.jpg'")

	sl := &database.ShareLink{
		Token:     newShareToken(),
		Kind:      shareKindPictures,
		Title:     "Holiday",
		Selection: "{}",
	}
	if err := database.AddShareLink(sl); err != nil {
		t.Fatal(err)
	}

	visitor := "share:" + strconv.FormatUint(uint64(sl.ID), 10) + ":abc"
	database.VotePicture(&a, &visitor, new(1))
	database.VotePicture(&a, new("pv:x"), new(-1))

	if err := database.AddPictureComment(
		&database.PictureComment{PictureID: a, Name: "Oma", Text: "Schön", Visitor: visitor},
	); err != nil {
		t.Fatal(err)
	}

	if f := photoFeedbackOf(&b, true); f != nil {
		t.Errorf("nothing left: %+v", f)
	}

	f := photoFeedbackOf(&a, true)
	if f == nil || f.Likes != 1 || f.Dislikes != 1 || len(f.Comments) != 1 {
		t.Fatalf("feedback: %+v", f)
	}

	if c := f.Comments[0]; c.Name != "Oma" || c.Source != tf("Shared link %s", "Holiday") ||
		c.Link != "/share/"+sl.Token {
		t.Errorf("comment: %+v", c)
	}

	if c := photoFeedbackOf(&a, false).Comments[0]; c.Link != "" || c.Source == "" {
		t.Errorf("comment for a user: %+v", c)
	}
}

// TestHandlePhotoDeleteMany: an admin deletes the chosen pictures, files
// and rows; an account without upload rights deletes none of them.
func TestHandlePhotoDeleteMany(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: dir}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "Bilder", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	for iteration := 1; iteration <= 3; iteration++ {
		f := filepath.Join(dir, "p"+strconv.Itoa(iteration)+".jpg")
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := database.ExecNErr(
			"insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (?, 'Bilder', ?, '', 1, 1)",
			&iteration,
			&f,
		); err != nil {
			t.Fatal(err)
		}
	}

	post := func(acc *userAccess, ids ...string) (int, map[string]any) {
		r := gin.New()
		r.POST(
			"/photos/delete",
			func(c *gin.Context) { setClientSession(c, acc) },
			HandlePhotoDeleteMany,
		)

		req := httptest.NewRequest(
			http.MethodPost,
			"/photos/delete",
			strings.NewReader(url.Values{"id": ids}.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		var d map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d
	}

	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	if code, d := post(
		bob,
		"1",
		"2",
	); code != http.StatusOK || len(d["deleted"].([]any)) != 0 ||
		d["skipped"] != float64(2) {
		t.Errorf("bob: %d %v", code, d)
	}

	if code, d := post(
		adminAccess,
		"1",
		"3",
		"99",
	); code != http.StatusOK || len(d["deleted"].([]any)) != 2 ||
		d["skipped"] != float64(1) {
		t.Errorf("admin: %d %v", code, d)
	}

	wantList := []bool{false, true, false}
	for elementIndex := range wantList {
		f := filepath.Join(dir, "p"+strconv.Itoa(elementIndex+1)+".jpg")
		if _, err := os.Stat(f); (err == nil) != wantList[elementIndex] {
			t.Errorf("%s exists = %v, want %v", f, err == nil, wantList[elementIndex])
		}

		if p, _ := database.GetPicture(new(uint(elementIndex + 1))); (p != nil && p.ID > 0) != wantList[elementIndex] {
			t.Errorf("picture %d row exists, want %v", elementIndex+1, wantList[elementIndex])
		}
	}
}

// TestPhotoDiaryShare: a shared trip shows the pictures of its days with
// notes, without those its creator hid, and keeps out the days of other
// trips; an unknown trip can't be shared.
func TestPhotoDiaryShare(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at) values
		('Bilder', '/data/Bilder/Balkan/a.jpg', 'Balkan', 1, 1, '2025-07-10 09:00:00'),
		('Bilder', '/data/Bilder/Balkan/b.jpg', 'Balkan', 1, 1, '2025-07-10 10:00:00'),
		('Bilder', '/data/Bilder/Balkan/c.jpg', 'Balkan', 1, 1, '2025-07-12 10:00:00'),
		('Bilder', '/data/Bilder/Balkan/d.jpg', 'Balkan', 1, 1, '2025-07-13 10:00:00'),
		('Bilder', '/data/Bilder/Norwegen/e.jpg', 'Norwegen', 1, 1, '2026-06-01 10:00:00')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups) values ('anna', 'x', 'user', 'picture_Bilder')",
	); err != nil {
		t.Fatal(err)
	}

	id := func(name string) uint {
		return database.Getdatarow[uint](false, "select id from pictures where location like ?", "%/"+name)
	}

	// Notes on 07-10, 07-12 and in Norway; 07-13 has none.
	days := []string{"2025-07-10", "2025-07-12", "2026-06-01"}
	for i := range days {
		if _, err := database.AddPictureNote(new("Bilder"), new(database.NoteDay), &days[i], new("anna"), new("x"), new(false)); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.SetDiaryHidden(new("Bilder"), id("b.jpg"), new("anna"), true); err != nil {
		t.Fatal(err)
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}

	if _, ok := photoDiaryTripShare(anna, "Bilder", "2025-07-12"); ok {
		t.Error("a day inside a trip was shared as a trip")
	}

	d, ok := photoDiaryTripShare(anna, "Bilder", "2025-07-10")
	if !ok || d.To != "2025-07-12" || d.By != "anna" {
		t.Fatalf("trip = %+v, %v", d, ok)
	}

	sel := photoShareSelection{Group: "Bilder", Diary: d}

	var got []uint

	rows := photoRows(sel.query())
	for i := range rows {
		got = append(got, rows[i].ID)
	}

	if want := []uint{id("a.jpg"), id("c.jpg")}; !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("shared pictures = %v, want %v (a, c)", got, want)
	}
}
