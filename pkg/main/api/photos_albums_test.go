package api

import (
	"encoding/json"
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

// TestPhotoAlbums: an album keeps a filter (new pictures that match are in
// it) or chosen pictures; a private one is its owner's, a shared one every
// account's that sees the group, each seeing only its own pictures in it;
// only the owner (or an admin) changes it; a picture's album entries go
// with it; a share can't name an album the account doesn't see.
func TestPhotoAlbums(t *testing.T) {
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
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at, place) values
		('Bilder', '/data/Bilder/Urlaub/a.jpg', 'Urlaub', 1, 1, '2025-07-10 09:00:00', 'Malcesine'),
		('Bilder', '/data/Bilder/Urlaub/b.jpg', 'Urlaub', 1, 1, '2025-07-12 10:00:00', 'Riva'),
		('Bilder', '/data/Bilder/Privat/c.jpg', 'Privat', 1, 1, '2025-08-01 10:00:00', 'Malcesine')`,
	); err != nil {
		t.Fatal(err)
	}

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

	anna := &userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_Bilder"}, Features: []string{database.FeaturePhotoInfo}}
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	tiger := &userAccess{Name: "tiger", Role: database.RoleUser}
	tiger.Shares = sharesOfAccount(&tiger.Name)

	post := func(acc *userAccess, path string, h gin.HandlerFunc, form url.Values) (int, map[string]any) {
		r := gin.New()
		r.POST("/albums", func(c *gin.Context) { setClientSession(c, acc) }, h)
		r.POST("/album/:id", func(c *gin.Context) { setClientSession(c, acc) }, h)

		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		var d map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d
	}

	create := func(acc *userAccess, form url.Values) string {
		form.Set("group", "Bilder")

		code, d := post(acc, "/albums", HandlePhotoAlbumCreate, form)
		if code != http.StatusOK {
			t.Fatalf("create %v: %d %v", form, code, d)
		}

		return strconv.Itoa(int(d["id"].(float64)))
	}

	// A filter album (place Malcesine, as the Photos page sends it) and a
	// chosen one.
	byPlace := create(
		anna,
		url.Values{
			"name":       {"Malcesine"},
			"visibility": {"group"},
			"filter":     {"group=Bilder&place=Malcesine&page=3"},
		},
	)
	chosen := create(anna, url.Values{"name": {"Best of"}, "id": {id("b.jpg"), id("c.jpg")}})

	count := func(acc *userAccess, album string) int {
		a := albumByID(acc, album)
		if a == nil {
			return -1
		}

		return photoCount(albumQuery(acc, a, "en"))
	}

	items := []struct {
		acc   *userAccess
		album string
		want  int
	}{
		{anna, byPlace, 2},
		{bob, byPlace, 2},
		{tiger, byPlace, 1},
		{anna, chosen, 2},
		{bob, chosen, -1},
		{tiger, chosen, -1},
		{adminAccess, chosen, 2},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := count(c.acc, c.album); got != c.want {
			t.Errorf("%s in album %s: %d, want %d", c.acc.Name, c.album, got, c.want)
		}
	}

	if a, _ := database.GetPictureAlbum(new(mustUint(t, byPlace))); a.Filter != "place=Malcesine" {
		t.Errorf("kept filter = %q", a.Filter)
	}

	// New matching picture: in the filter album.
	_ = database.ExecNErr(
		"insert into pictures (media_group, location, folder, file_size, file_mtime, place) values ('Bilder', '/data/Bilder/Urlaub/d.jpg', 'Urlaub', 1, 1, 'Malcesine')",
	)

	if got := count(anna, byPlace); got != 3 {
		t.Errorf("filter album after a new picture: %d", got)
	}

	edit := func(acc *userAccess, album string, form url.Values) int {
		code, _ := post(acc, "/album/"+album, HandlePhotoAlbumEdit, form)
		return code
	}

	values := []struct {
		acc   *userAccess
		album string
		form  url.Values
		want  int
	}{
		{bob, byPlace, url.Values{"action": {"save"}, "name": {"mine"}}, http.StatusForbidden},
		{bob, chosen, url.Values{"action": {"add"}, "id": {id("a.jpg")}}, http.StatusNotFound},
		{anna, byPlace, url.Values{"action": {"add"}, "id": {id("a.jpg")}}, http.StatusBadRequest},
		{anna, chosen, url.Values{"action": {"add"}, "id": {id("a.jpg")}}, http.StatusOK},
		{anna, chosen, url.Values{"action": {"remove"}, "id": {id("c.jpg")}}, http.StatusOK},
		{anna, chosen, url.Values{"action": {"save"}, "name": {" "}}, http.StatusBadRequest},
		{
			anna,
			chosen,
			url.Values{"action": {"save"}, "name": {"Best of 2025"}, "visibility": {"group"}},
			http.StatusOK,
		},
		{anna, chosen, url.Values{"action": {"cover"}, "id": {id("b.jpg")}}, http.StatusOK},
	}
	for valueIndex := range values {
		c := values[valueIndex]
		if got := edit(c.acc, c.album, c.form); got != c.want {
			t.Errorf("%s %v on %s: %d, want %d", c.acc.Name, c.form, c.album, got, c.want)
		}
	}

	// Shared now: bob sees a and b; tiger too (both in Urlaub).
	if got := count(bob, chosen); got != 2 {
		t.Errorf("bob in the shared album: %d", got)
	}

	if a := albumByID(
		tiger,
		chosen,
	); a == nil ||
		albumCover(tiger, a, albumQuery(tiger, a, "en")) != mustUint(t, id("b.jpg")) {
		t.Errorf("tiger's cover of the album")
	}

	// The picture goes, its entry too.
	database.DeletePictures([]uint{mustUint(t, id("b.jpg"))})

	if got := count(anna, chosen); got != 1 {
		t.Errorf("after deleting b: %d", got)
	}

	// A share can't name an album the account doesn't see.
	private := create(anna, url.Values{"name": {"Privat"}, "id": {id("a.jpg")}})

	code, _ := post(
		bob,
		"/albums",
		HandlePhotoShare,
		url.Values{"group": {"Bilder"}, "filter": {"palbum=" + private}, "expires": {"7d"}},
	)
	if code != http.StatusBadRequest {
		t.Errorf("share of someone's private album: %d", code)
	}

	if code := edit(
		anna,
		private,
		url.Values{"action": {"delete"}},
	); code != http.StatusOK ||
		albumByID(anna, private) != nil {
		t.Errorf("delete: %d", code)
	}
}

func mustUint(t *testing.T, s string) uint {
	t.Helper()

	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	return uint(n)
}
