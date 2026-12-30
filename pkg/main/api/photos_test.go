package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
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

// TestPhotoResolutionFilter: the pictures by megapixels, either way up; a
// camera's nominal resolution is in its range, an unknown size in none.
func TestPhotoResolutionFilter(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{
		Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{Name: "Bilder"}},
	}})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, width, height) values
		('Bilder', '/small.jpg', 604, 453), ('Bilder', '/fullhd.mp4', 1920, 1080),
		('Bilder', '/8.jpg', 3264, 2448), ('Bilder', '/12.jpg', 4032, 3024),
		('Bilder', '/12up.jpg', 3024, 4032), ('Bilder', '/16.jpg', 4608, 3456),
		('Bilder', '/24.jpg', 5712, 4284), ('Bilder', '/48.jpg', 8064, 6048),
		('Bilder', '/unknown.jpg', 0, 0)`,
	); err != nil {
		t.Fatal(err)
	}

	list := func(q photoQuery) string {
		var out []string

		f := photoFacets(q)["res"]
		for i := range f {
			out = append(out, logger.JoinStrings(f[i].Value, ":", strconv.Itoa(f[i].Count)))
		}

		return logger.JoinStringsSep(out, " ")
	}

	q := photoQueryOf(url.Values{"group": {"Bilder"}})
	if got := list(q); got != "0:1 1:1 8:1 12:2 16:1 24:1 48:1" {
		t.Errorf("ranges: %s", got)
	}

	// Several ranges; the filter doesn't narrow itself, and goes along to
	// the next page. A chosen one without pictures keeps its place.
	q = photoQueryOf(url.Values{"group": {"Bilder"}, "res": {"12", "4"}})
	if n := photoCount(q); n != 2 {
		t.Errorf("12 and 4 MP: %d pictures", n)
	}

	if got := list(q); got != "0:1 1:1 4:0 8:1 12:2 16:1 24:1 48:1" {
		t.Errorf("ranges with a choice: %s", got)
	}

	if got := q.values().Encode(); got != "group=Bilder&res=12&res=4" {
		t.Errorf("values: %s", got)
	}

	for value, want := range map[string]string{"12": "12–15 MP", "24": "24–47 MP", "x": "x"} {
		if got := photoResolutionLabel(value); got != want {
			t.Errorf("label of %s: %s", value, got)
		}
	}
}

// TestPhotoPanoramaFilter: panoramas by their shape, either way up; phone
// screenshots, wide phone pictures and videos are none.
func TestPhotoPanoramaFilter(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{
		Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{Name: "Bilder"}},
	}})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, width, height, camera) values
		('Bilder', '/yes/pano.heic', 8764, 3838, 'iPhone'), ('Bilder', '/yes/short.heic', 6976, 3848, 'iPhone'),
		('Bilder', '/yes/tall.jpg', 3788, 9734, 'iPhone'), ('Bilder', '/yes/old.jpg', 1600, 500, 'Samsung'),
		('Bilder', '/yes/received.jpg', 1600, 536, ''),
		('Bilder', '/no/photo.heic', 4032, 3024, 'iPhone'), ('Bilder', '/no/16to9.jpg', 6000, 3376, 'Sony'),
		('Bilder', '/no/20to9.jpg', 4000, 1800, 'Pixel'), ('Bilder', '/no/screenshot.png', 1206, 2622, ''),
		('Bilder', '/no/turned.png', 2622, 1206, ''), ('Bilder', '/no/crop.jpg', 613, 1600, ''),
		('Bilder', '/no/clip.MOV', 3840, 1600, 'iPhone'), ('Bilder', '/no/unknown.jpg', 0, 0, 'iPhone')`,
	); err != nil {
		t.Fatal(err)
	}

	q := photoQueryOf(url.Values{"group": {"Bilder"}, "pano": {"1"}})
	rows := photoRows(q)

	for i := range rows {
		if !strings.HasPrefix(rows[i].Location, "/yes/") {
			t.Errorf("%s is no panorama", rows[i].Location)
		}
	}

	if n := photoCount(q); n != 5 || len(rows) != 5 {
		t.Errorf("%d panoramas, %d rows, want 5", n, len(rows))
	}

	if got := q.values().Encode(); got != "group=Bilder&pano=1" {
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

		if p, _ := database.GetPicture(
			new(uint(elementIndex + 1)),
		); (p != nil && p.ID > 0) != wantList[elementIndex] {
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
		return database.Getdatarow[uint](
			false,
			"select id from pictures where location like ?",
			"%/"+name,
		)
	}

	// Notes on 07-10, 07-12 and in Norway; 07-13 has none.
	days := []string{"2025-07-10", "2025-07-12", "2026-06-01"}
	for i := range days {
		if _, err := database.AddPictureNote(
			new("Bilder"),
			new(database.NoteDay),
			&days[i],
			new("anna"),
			new("x"),
			new(false),
		); err != nil {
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

	if want := []uint{
		id("a.jpg"),
		id("c.jpg"),
	}; !slices.Equal(
		slices.Sorted(slices.Values(got)),
		want,
	) {
		t.Errorf("shared pictures = %v, want %v (a, c)", got, want)
	}
}

// TestPhotoLiveFrame: a frame of a live photo becomes a picture of its own
// with the still's details; only for accounts that see the picture.
func TestPhotoLiveFrame(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	gin.SetMode(gin.TestMode)

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)

	pics := t.TempDir()
	still := filepath.Join(pics, "IMG_1.jpg")

	for _, args := range [][]string{{"-frames:v", "1", still}, {"-t", "1", filepath.Join(pics, "IMG_1.mp4")}} {
		if out, err := exec.CommandContext(t.Context(), ffmpeg, append([]string{"-loglevel", "error", "-f", "lavfi", "-i",
			"testsrc=s=320x240:r=10"}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("ffmpeg: %v %s", err, out)
		}
	}

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "family", Data: []config.MediaDataConfig{{TemplatePath: "pics"}},
		}}},
	})

	lat, lon := 52.5, 13.4

	id, err := database.UpsertPicture(&database.Picture{
		MediaGroup: "family", Location: still, Width: 320, Height: 240,
		TakenAt: "2025-07-10 09:00:00", TakenSource: "exif", Camera: "Cam", Latitude: &lat, Longitude: &lon,
	})
	if err != nil {
		t.Fatal(err)
	}

	do := func(acc *userAccess, method, path, frame string) *httptest.ResponseRecorder {
		r := gin.New()
		set := func(c *gin.Context) { setClientSession(c, acc) }
		r.GET("/photos/live/:id/frames", set, HandlePhotoLiveFrames)
		r.POST("/photos/live/:id/frame", set, HandlePhotoLiveFrame)

		return serve(r, method, "/photos/live/"+strconv.FormatUint(uint64(id), 10)+path, "", url.Values{"frame": {frame}})
	}
	admin := &userAccess{Name: "root", Role: database.RoleAdmin}
	edit := []string{database.FeaturePhotoEdit}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"movie_EN"}, Features: edit}

	if w := do(admin, http.MethodGet, "/frames", ""); w.Code != http.StatusOK || strings.Count(w.Body.String(), ",") != 9 {
		t.Fatalf("frames: %d %s", w.Code, w.Body)
	}

	if w := do(bob, http.MethodGet, "/frames", ""); w.Code != http.StatusNotFound {
		t.Errorf("without the group: %d", w.Code)
	}

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_family"}}
	if anna.allowsPath(http.MethodPost, "/photos/live/1/frame") ||
		do(anna, http.MethodGet, "/frames", "").Code != http.StatusForbidden ||
		do(anna, http.MethodPost, "/frame", "4").Code != http.StatusForbidden {
		t.Error("an account without the right may save frames")
	}

	eve := &userAccess{Name: "eve", Role: database.RoleUser, Groups: []string{"picture_family"}, Features: edit}
	if w := do(eve, http.MethodPost, "/frame", "1"); !eve.allowsPath(http.MethodPost, "/photos/live/1/frame") ||
		w.Code != http.StatusOK {
		t.Errorf("with the right: %d %s", w.Code, w.Body)
	}

	for _, frame := range []string{"", "-1", "x"} {
		if w := do(admin, http.MethodPost, "/frame", frame); w.Code != http.StatusBadRequest {
			t.Errorf("frame %q: %d", frame, w.Code)
		}
	}

	if w := do(admin, http.MethodPost, "/frame", "10"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("frame after the end: %d %s", w.Code, w.Body)
	}

	if w := do(admin, http.MethodPost, "/frame", "4"); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "IMG_1 (frame 5).jpg") {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	if w := do(admin, http.MethodPost, "/frame", "4"); !strings.Contains(w.Body.String(), "IMG_1 (frame 5) (2).jpg") {
		t.Errorf("a second save: %s", w.Body)
	}

	if n := database.Getdatarow[int](false, "select count() from pictures where taken_at like '2025-07-10%' and camera = 'Cam' "+
		"and latitude = 52.5 and location like '%(frame 5)%'"); n != 2 {
		t.Errorf("%d new pictures with the details, not 2", n)
	}

	if photos.LiveClip(filepath.Join(pics, "IMG_1 (frame 5).jpg")) != "" {
		t.Error("the frame is a live photo itself")
	}
}

// TestHandlePhotoZip: the chosen pictures as one ZIP, two of the same name
// both; without the download right, without a choice and for pictures the
// account may not see there is none.
func TestHandlePhotoZip(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: dir}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{
			{Name: "Bilder", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}}},
			{Name: "Privat", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}}},
		}},
	})

	items := []struct{ group, folder, file string }{
		{"Bilder", "Norwegen", "Norwegen/a.jpg"},
		{"Bilder", "Norwegen", "Norwegen/sub/a.jpg"},
		{"Bilder", "Italien", "Italien/b.jpg"},
		{"Privat", "", "c.jpg"},
		{"Bilder", "Italien", "Italien/gone.jpg"},
	}
	for i := range items {
		f := filepath.Join(dir, items[i].file)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}

		if items[i].file != "Italien/gone.jpg" {
			if err := os.WriteFile(f, []byte(items[i].file), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		if err := database.ExecNErr(
			"insert into pictures (id, media_group, location, folder, file_size, file_mtime) values (?, ?, ?, ?, 1, 1)",
			new(i+1), &items[i].group, &f, &items[i].folder,
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.ExecNErr(
		"insert into account_shares (username, media_group, kind, value) values ('eve', 'picture_Bilder', 'folder', ?)",
		new(filepath.Join(dir, "Italien")),
	); err != nil {
		t.Fatal(err)
	}

	clearShareCache()
	t.Cleanup(clearShareCache)

	// The files of the ZIP with their content, or the status code.
	post := func(acc *userAccess, group string, ids ...string) string {
		t.Helper()

		r := gin.New()
		r.POST("/photos/zip", func(c *gin.Context) { setClientSession(c, acc) }, HandlePhotoZip)

		req := httptest.NewRequest(
			http.MethodPost,
			"/photos/zip",
			strings.NewReader(url.Values{"group": {group}, "id": ids}.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			return strconv.Itoa(w.Code)
		}

		if d := w.Header().Get("Content-Disposition"); !strings.Contains(d, ".zip") {
			t.Errorf("disposition %q", d)
		}

		zr, err := zip.NewReader(strings.NewReader(w.Body.String()), int64(w.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}

		var out []string

		for _, f := range zr.File {
			b, err := fs.ReadFile(zr, f.Name)
			if err != nil {
				t.Fatal(err)
			}

			out = append(out, logger.JoinStrings(f.Name, "=", string(b)))
		}

		slices.Sort(out)

		return logger.JoinStringsSep(out, " ")
	}

	feature := []string{database.FeatureDownload}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}, Features: feature}
	noDownload := &userAccess{Name: "ann", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	eve := &userAccess{Name: "eve", Role: database.RoleUser, Features: feature}

	tests := []struct {
		name, group string
		acc         *userAccess
		ids         []string
		want        string
	}{
		{"two of a name", "Bilder", adminAccess, []string{"1", "2"}, "Norwegen/a (2).jpg=Norwegen/a.jpg Norwegen/a.jpg=Norwegen/sub/a.jpg"},
		{"a missing file", "Bilder", bob, []string{"3", "5"}, "Italien/b.jpg=Italien/b.jpg"},
		{"another group's", "Bilder", bob, []string{"3", "4"}, "Italien/b.jpg=Italien/b.jpg"},
		{"a group without access", "Privat", bob, []string{"4"}, "404"},
		{"nothing chosen", "Bilder", bob, nil, "404"},
		{"no numbers", "Bilder", bob, []string{"x", "0"}, "404"},
		{"no download right", "Bilder", noDownload, []string{"1"}, "403"},
		{"a shared folder", "Bilder", eve, []string{"1", "3"}, "Italien/b.jpg=Italien/b.jpg"},
		{"outside the shared folder", "Bilder", eve, []string{"1"}, "404"},
	}
	for i := range tests {
		if got := post(tests[i].acc, tests[i].group, tests[i].ids...); got != tests[i].want {
			t.Errorf("%s: %s, want %s", tests[i].name, got, tests[i].want)
		}
	}
}

// TestPhotoInfoRight: an account without the right gets no place and camera:
// not in the details, the filters, the search, the map, the picture's file
// and the address of an album chosen by place.
func TestPhotoInfoRight(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	pics := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "family", Data: []config.MediaDataConfig{{TemplatePath: "pics"}},
		}}},
	})

	data := cameraJPEG(t)
	lat, lon := 68.3, 14.2
	ids := make([]string, 0, 2)

	for i, place := range []string{"Vagan", "Berlin"} {
		file := filepath.Join(pics, strconv.Itoa(i)+".jpg")
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}

		id, err := database.UpsertPicture(&database.Picture{
			MediaGroup: "family", Location: file, FileSize: int64(len(data)), FileMtime: 1, Width: 64, Height: 48,
			TakenAt: "2025-05-05 20:52:00", TakenSource: "exif", Camera: "SECRETCAM", Lens: "Lens", Latitude: &lat, Longitude: &lon,
		})
		if err != nil {
			t.Fatal(err)
		}

		database.SetPicturePlace(&id, &place, new("Norge"))

		ids = append(ids, strconv.FormatUint(uint64(id), 10))
	}

	group := []string{"picture_family"}
	eve := &userAccess{Name: "eve", Role: database.RoleUser, Groups: group, Features: []string{database.FeaturePhotoInfo, database.FeatureShare}}
	kid := &userAccess{Name: "kid", Role: database.RoleUser, Groups: group, Features: []string{database.FeatureShare}}

	get := func(acc *userAccess, path string) *httptest.ResponseRecorder {
		r := gin.New()
		set := func(c *gin.Context) { setClientSession(c, acc) }
		r.GET("/photos/info/:id", set, HandlePhotoInfo)
		r.GET("/photos/view/:id", set, HandlePhotoView)
		r.GET("/photos/map", set, HandlePhotoMap)
		r.GET("/photos/grid", set, HandlePhotoGrid)
		r.GET("/photos/album/:id", set, PhotoAlbumPage)
		r.GET("/photos", set, PhotosPage)

		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("HX-Request", "true")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w
	}

	album := &database.PictureAlbum{MediaGroup: "family", Name: "North", Username: "eve", Visibility: database.AlbumGroup, Filter: "place=Vagan"}
	aid, err := database.AddPictureAlbum(album)
	if err != nil {
		t.Fatal(err)
	}

	albumID := strconv.FormatUint(uint64(aid), 10)
	secrets := []string{"SECRETCAM", "Vagan", "Norge", "68.3", "Berlin"}
	has := func(w *httptest.ResponseRecorder) bool {
		return slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(w.Body.String(), s) })
	}

	for _, path := range []string{
		"/photos/info/" + ids[0], "/photos/view/" + ids[0], "/photos/view/" + ids[0] + "?full=1",
		"/photos/map?group=family&zoom=1", "/photos/grid?group=family", "/photos/album/" + albumID, "/photos?group=family",
	} {
		if w := get(eve, path); w.Code != http.StatusOK || !has(w) {
			t.Errorf("%s with the right: %d", path, w.Code)
		}

		if w := get(kid, path); has(w) || w.Code != http.StatusOK && !strings.Contains(path, "/map") {
			t.Errorf("%s without the right: %d", path, w.Code)
		}
	}

	if w := get(kid, "/photos/map?group=family"); w.Code != http.StatusForbidden {
		t.Errorf("map: %d", w.Code)
	}

	count := func(acc *userAccess, query string) int {
		v, _ := url.ParseQuery("group=family&" + query)
		q := photoQueryFor(acc, v)
		q.limitTo(acc)

		return photoCount(q)
	}

	for _, tc := range []struct {
		query    string
		eve, kid int
	}{
		{"q=norge", 2, 0},
		{"q=secretcam", 2, 0},
		{"q=1.jpg", 1, 1},
		{"place=Vagan", 1, 2}, // the filter is dropped: it tells nothing
		{"country=Norge", 2, 2},
		{"area=0,0,1,1", 0, 2},
		{"valbum=" + albumID, 2, 1},
		{"valbum=999", 2, 0},
	} {
		if e, k := count(eve, tc.query), count(kid, tc.query); e != tc.eve || k != tc.kid {
			t.Errorf("%s: %d and %d, not %d and %d", tc.query, e, k, tc.eve, tc.kid)
		}
	}

	// An album made or shared from such an album keeps to its pictures.
	if f := albumFilter(kid, "group=family&valbum="+albumID); f != "place=Vagan" {
		t.Errorf("album of an album: %q", f)
	}

	if f := albumFilter(kid, "group=family&place=Vagan&year=2025"); f != "year=2025" {
		t.Errorf("album by a place that isn't shown: %q", f)
	}

	r := gin.New()
	r.POST("/photos/share", func(c *gin.Context) { setClientSession(c, kid) }, HandlePhotoShare)

	w := serve(r, http.MethodPost, "/photos/share", "", url.Values{"group": {"family"}, "expires": {"7d"}, "filter": {"valbum=" + albumID}})
	sel := database.Getdatarow[string](false, "select selection from share_links order by id desc limit 1")

	if w.Code != http.StatusOK || !strings.Contains(sel, "["+ids[0]+"]") || strings.Contains(sel, "Vagan") {
		t.Errorf("share: %d %s %s", w.Code, w.Body, sel)
	}
}

// cameraJPEG is a small JPEG that names its camera, SECRETCAM.
func cameraJPEG(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		t.Fatal(err)
	}

	exif := append([]byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x0f\x01\x02\x00\x0a\x00\x00\x00\x1a\x00\x00\x00\x00\x00\x00\x00"), "SECRETCAM\x00"...)
	data := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)

	return append(data, buf.Bytes()[2:]...)
}

// TestVisitorPhotos: the pages without a login tell neither the place nor
// the camera of a picture: not in the details, the picture and the address
// of the next page; the original goes only where downloading is allowed.
func TestVisitorPhotos(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useRememberSecret(t)

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}

	pics := t.TempDir()
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{PhotoSettings: config.PhotoSettings{PhotoPublic: true}},
		Paths:   []config.PathsConfig{{Name: "pics", Path: pics}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "family", Data: []config.MediaDataConfig{{TemplatePath: "pics"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	file := filepath.Join(pics, "a.jpg")
	if err := os.WriteFile(file, cameraJPEG(t), 0o644); err != nil {
		t.Fatal(err)
	}

	clip := filepath.Join(pics, "1.mov") // the second picture

	if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=d=1:s=64x48",
		"-c:v", "mpeg4", "-metadata:s:v:0", "handler_name=SECRETCAM", clip).CombinedOutput(); err != nil {
		t.Fatalf("test video: %v %s", err, out)
	}

	id, clipID := uint(0), uint(0)

	for i := range photoPageSize + 1 {
		location := file
		if i > 0 {
			location = filepath.Join(pics, strconv.Itoa(i)+".jpg")
		}

		if i == 1 {
			location = clip
		}

		n, err := database.UpsertPicture(&database.Picture{
			MediaGroup: "family", Location: location, FileSize: 900, FileMtime: 1, Width: 64, Height: 48,
			TakenAt: "2025-05-05 20:52:00", TakenSource: "exif", Camera: "SECRETCAM", Lens: "Lens", Latitude: new(68.3), Longitude: new(14.2),
		})
		if err != nil {
			t.Fatal(err)
		}

		database.SetPicturePlace(&n, new("Vagan"), new("Norge"))

		switch i {
		case 0:
			id = n
		case 1:
			clipID = n
		}
	}

	if err := database.ExecNErr(
		"insert into users (username, password_hash, role, media_groups, features) values ('anna', 'x', 'user', 'picture_family', 'share,photoinfo')",
	); err != nil {
		t.Fatal(err)
	}

	album, err := database.AddPictureAlbum(&database.PictureAlbum{
		MediaGroup: "family", Username: "anna", Name: "North", Visibility: database.AlbumPublic, Filter: "place=Vagan",
	})
	if err != nil {
		t.Fatal(err)
	}

	link := func(download string) string {
		s := &database.ShareLink{
			Token: newShareToken(), Kind: shareKindPictures, Title: "Trip", CreatedBy: "admin",
			Selection: `{"group":"family","filter":"place=Vagan","feedback":true,"download":` + download + `}`,
			ExpiresAt: time.Now().UTC().Add(time.Hour).Format(database.ShareTimeFormat),
		}
		if err := database.AddShareLink(s); err != nil {
			t.Fatal(err)
		}

		return "/share/" + s.Token
	}

	r := gin.New()
	r.GET("/share/:token", HandleSharePage)
	r.GET("/share/:token/grid", HandleSharePhotoGrid)
	r.GET("/share/:token/info/:id", HandleSharePhotoInfo)
	r.GET("/share/:token/view/:id", HandleSharePhotoView)
	r.GET("/share/:token/original/:id", HandleSharePhotoOriginal)
	r.GET("/public/photos/album/:id", HandlePublicAlbum)
	r.GET("/public/photos/album/:id/grid", HandlePublicAlbumGrid)
	r.GET("/public/photos/album/:id/info/:pid", HandlePublicPhotoInfo)
	r.GET("/public/photos/album/:id/view/:pid", HandlePublicPhotoView)
	r.GET("/public/photos/album/:id/original/:pid", HandlePublicPhotoOriginal)

	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w.Code, w.Body.String()
	}

	pic := strconv.FormatUint(uint64(id), 10)

	for _, base := range []string{link("false"), "/public/photos/album/" + strconv.FormatUint(uint64(album), 10)} {
		for _, path := range []string{"", "/grid?page=0", "/info/" + pic, "/view/" + pic, "/view/" + pic + "?full=1"} {
			code, body := get(base + path)
			if code != http.StatusOK || body == "" || strings.HasPrefix(body, "<svg") {
				t.Errorf("%s: %d", path, code)
			}

			for _, secret := range []string{"SECRETCAM", "Vagan", "Norge", "68.3"} {
				if strings.Contains(body, secret) {
					t.Errorf("%s%s tells %s", base, path, secret)
				}
			}
		}

		if _, body := get(base + "/grid?page=0"); !strings.Contains(body, "/grid?page=1") {
			t.Errorf("%s: no next page", base)
		}

		if _, body := get(base + "/grid?page=1"); strings.Count(body, "data-id=") != 1 {
			t.Errorf("%s: %d pictures on the second page, not 1", base, strings.Count(body, "data-id="))
		}
	}

	video := "/original/" + strconv.FormatUint(uint64(clipID), 10)

	for _, base := range []string{link("false"), "/public/photos/album/" + strconv.FormatUint(uint64(album), 10)} {
		code, body := get(base + video + "?play=1")
		if code != http.StatusOK || !strings.Contains(body, "moov") || strings.Contains(body, "SECRETCAM") {
			t.Errorf("%s: playing a video: %d, %d bytes", base, code, len(body))
		}

		if code, _ := get(base + video); code == http.StatusOK {
			t.Errorf("%s: the video's original without downloading", base)
		}
	}

	if code, body := get(link("true") + video); code != http.StatusOK || !strings.Contains(body, "SECRETCAM") {
		t.Errorf("the video's original with downloading: %d", code)
	}

	if code, _ := get(link("false") + "/original/" + pic); code == http.StatusOK {
		t.Error("the original without downloading")
	}

	if code, body := get(link("true") + "/original/" + pic); code != http.StatusOK || !strings.Contains(body, "SECRETCAM") {
		t.Errorf("the original with downloading: %d", code)
	}
}
