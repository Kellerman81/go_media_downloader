package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPublicPhotos: a public album is seen without a login when
// photo_public is on and its owner may share; it shows what the owner sees
// without the hidden pictures and without positions; visitors like and
// comment with a valid form token; the honeypot, links and the rate limit
// keep spam out; admins delete comments and hide pictures.
func TestPublicPhotos(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useRememberSecret(t)

	cfg := config.MainConfig{
		General: config.GeneralConfig{PhotoSettings: config.PhotoSettings{PhotoPublic: true}},
		Paths:   []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	}
	useTestConfig(t, cfg)

	publicCommentLimit.hits = make(map[string][]time.Time)
	publicLikeLimit.hits = make(map[string][]time.Time)

	items := []string{
		`insert into pictures (media_group, location, folder, file_size, file_mtime, taken_at, latitude, longitude) values
		('Bilder', '/data/Bilder/Urlaub/a.jpg', 'Urlaub', 1, 1, '2025-07-10 09:00:00', 45.7, 10.8),
		('Bilder', '/data/Bilder/Urlaub/b.jpg', 'Urlaub', 1, 1, '2025-07-12 10:00:00', null, null),
		('Bilder', '/data/Bilder/Privat/c.jpg', 'Privat', 1, 1, '2025-08-01 10:00:00', null, null)`,
		"insert into users (username, password_hash, role, media_groups, features) values ('anna', 'x', 'user', 'picture_Bilder', 'share')",
		"insert into users (username, password_hash, role, media_groups, features) values ('bob', 'x', 'user', 'picture_Bilder', '')",
		"insert into users (username, password_hash, role, media_groups, features) values ('tiger', 'x', 'user', '', 'share')",
		"insert into account_shares (username, media_group, kind, value) values ('tiger', 'picture_Bilder', 'folder', '/data/Bilder/Urlaub')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	pid := func(name string) uint {
		return database.Getdatarow[uint](
			false,
			"select id from pictures where location like ?",
			"%/"+name,
		)
	}

	album := func(owner, visibility string, ids ...uint) string {
		id, err := database.AddPictureAlbum(
			&database.PictureAlbum{
				MediaGroup: "Bilder",
				Username:   owner,
				Name:       owner + " " + visibility,
				Visibility: visibility,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		database.AddPictureAlbumItems(&id, ids)

		return strconv.FormatUint(uint64(id), 10)
	}

	all := []uint{pid("a.jpg"), pid("b.jpg"), pid("c.jpg")}
	annaPub := album("anna", database.AlbumPublic, all...)
	tigerPub := album("tiger", database.AlbumPublic, all...)
	bobPub := album("bob", database.AlbumPublic, all...)
	annaGroup := album("anna", database.AlbumGroup, all...)

	r := gin.New()
	r.GET("/public/photos/album/:id", HandlePublicAlbum)
	r.GET("/public/photos/album/:id/thumb/:pid", func(c *gin.Context) {
		if _, _, ok := publicPhotoOf(c); ok {
			c.Status(http.StatusOK)
		}
	})
	r.GET("/public/photos/album/:id/info/:pid", HandlePublicPhotoInfo)
	r.POST("/public/photos/album/:id/vote/:pid", HandlePublicPhotoVote)
	r.POST("/public/photos/album/:id/comment/:pid", HandlePublicPhotoComment)

	visitor := ""

	do := func(method, path string, form url.Values) (int, map[string]any) {
		var body *strings.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}

		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		if visitor != "" {
			req.AddCookie(&http.Cookie{Name: publicVisitorCookie, Value: visitor})
		}

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		cks := w.Result().Cookies()
		for ckIndex := range cks {
			ck := cks[ckIndex]
			if ck.Name == publicVisitorCookie {
				visitor = ck.Value
			}
		}

		var d map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d
	}

	base := func(album string) string { return "/public/photos/album/" + album }
	thumb := func(album, name string) int {
		code, _ := do(
			http.MethodGet,
			base(album)+"/thumb/"+strconv.FormatUint(uint64(pid(name)), 10),
			nil,
		)
		return code
	}

	// Who sees what: the owner's share (tiger: Urlaub only), nothing of
	// an owner without the share right or of a group album.
	values := []struct {
		album, name string
		want        int
	}{
		{annaPub, "c.jpg", http.StatusOK},
		{tigerPub, "a.jpg", http.StatusOK},
		{tigerPub, "c.jpg", http.StatusNotFound},
		{bobPub, "a.jpg", http.StatusNotFound},
		{annaGroup, "a.jpg", http.StatusNotFound},
	}
	for valueIndex := range values {
		c := values[valueIndex]
		if got := thumb(c.album, c.name); got != c.want {
			t.Errorf("album %s picture %s: %d, want %d", c.album, c.name, got, c.want)
		}
	}

	if code, _ := do(http.MethodGet, base(annaPub), nil); code != http.StatusOK || visitor == "" {
		t.Fatalf("album page: %d, visitor %q", code, visitor)
	}

	// Hidden by an admin: gone from the public pages only.
	_ = database.SetPicturePublicHidden(new(pid("b.jpg")), true, new("admin"))

	if got := thumb(annaPub, "b.jpg"); got != http.StatusNotFound {
		t.Errorf("hidden picture: %d", got)
	}

	if a, owner := publicAlbum(annaPub); photoCount(publicAlbumQuery(owner, a, "en")) != 2 {
		t.Error("hidden picture still counted")
	}

	// The details: no position, folder or path.
	a := strconv.FormatUint(uint64(pid("a.jpg")), 10)

	code, info := do(http.MethodGet, base(annaPub)+"/info/"+a, nil)
	if code != http.StatusOK {
		t.Fatalf("info: %d", code)
	}

	entries := []string{"lat", "lon", "folder", "path"}
	for entryIndex := range entries {
		k := entries[entryIndex]
		if _, ok := info[k]; ok {
			t.Errorf("info has %s", k)
		}
	}

	token := info["public"].(map[string]any)["token"].(string)

	// Likes and dislikes: one vote per visitor, the same again takes it
	// back; a forged token is refused.
	if code, d := do(
		http.MethodPost,
		base(annaPub)+"/vote/"+a,
		url.Values{"value": {"1"}, "token": {token}},
	); code != http.StatusOK || d["vote"] != 1.0 ||
		d["likes"] != 1.0 {
		t.Errorf("like: %d %v", code, d)
	}

	if code, d := do(
		http.MethodPost,
		base(annaPub)+"/vote/"+a,
		url.Values{"value": {"-1"}, "token": {token}},
	); code != http.StatusOK || d["vote"] != -1.0 || d["likes"] != 0.0 ||
		d["dislikes"] != 1.0 {
		t.Errorf("dislike: %d %v", code, d)
	}

	if code, d := do(
		http.MethodPost,
		base(annaPub)+"/vote/"+a,
		url.Values{"value": {"-1"}, "token": {token}},
	); code != http.StatusOK || d["vote"] != 0.0 ||
		d["dislikes"] != 0.0 {
		t.Errorf("take back: %d %v", code, d)
	}

	if code, _ := do(
		http.MethodPost,
		base(annaPub)+"/vote/"+a,
		url.Values{"value": {"1"}, "token": {"1." + strings.Repeat("0", 32)}},
	); code != http.StatusBadRequest {
		t.Errorf("forged token: %d", code)
	}

	// Comments: too fast, honeypot, links, fine, rate limit.
	comment := func(tok, name, text, website string) int {
		code, _ := do(http.MethodPost, base(annaPub)+"/comment/"+a,
			url.Values{"token": {tok}, "name": {name}, "text": {text}, "website": {website}})

		return code
	}

	old := publicToken(visitor, time.Now().Add(-time.Minute))

	items2 := []struct {
		tok, name, text, website string
		want                     int
	}{
		{token, "Eva", "Too fast", "", http.StatusBadRequest},
		{old, "Bot", "Buy now", "http://spam.example", http.StatusOK},
		{
			old,
			"Eva",
			"see http://a.example https://b.example www.c.example",
			"",
			http.StatusBadRequest,
		},
		{old, "", "no name", "", http.StatusBadRequest},
		{old, "Eva", "Wonderful <b>light</b>", "", http.StatusOK},
	}
	for items2Index := range items2 {
		c := items2[items2Index]
		if got := comment(c.tok, c.name, c.text, c.website); got != c.want {
			t.Errorf("comment %q: %d, want %d", c.text, got, c.want)
		}
	}

	comments := database.PictureCommentsOf(new(pid("a.jpg")))
	if len(comments) != 1 || comments[0].Text != "Wonderful <b>light</b>" ||
		comments[0].Name != "Eva" {
		t.Fatalf("stored comments: %+v", comments)
	}

	for range 4 {
		comment(old, "Eva", "again", "")
	}

	if got := comment(old, "Eva", "one too many", ""); got != http.StatusTooManyRequests {
		t.Errorf("rate limit: %d", got)
	}

	// Moderation: admins only.
	mod := func(acc *userAccess, id uint, action string) int {
		mr := gin.New()
		mr.POST(
			"/comments/:id/:action",
			func(c *gin.Context) { setClientSession(c, acc) },
			HandlePhotoCommentAction,
		)

		w := httptest.NewRecorder()
		mr.ServeHTTP(
			w,
			httptest.NewRequest(
				http.MethodPost,
				"/comments/"+strconv.FormatUint(uint64(id), 10)+"/"+action,
				nil,
			),
		)

		return w.Code
	}

	anna := &userAccess{
		Name:     "anna",
		Role:     database.RoleUser,
		Groups:   []string{"picture_Bilder"},
		Features: []string{database.FeatureShare},
	}

	if got := mod(anna, comments[0].ID, "delete"); got != http.StatusBadRequest {
		t.Errorf("delete by a user: %d", got)
	}

	if got := mod(
		adminAccess,
		comments[0].ID,
		"hide",
	); got != http.StatusOK ||
		!database.PicturePublicIsHidden(new(pid("a.jpg"))) {
		t.Errorf("hide: %d", got)
	}

	if got := mod(adminAccess, comments[0].ID, "delete"); got != http.StatusOK {
		t.Errorf("delete: %d", got)
	}

	// A deleted picture takes its likes and comments along.
	database.VotePicture(new(pid("c.jpg")), &visitor, new(1))
	_ = database.AddPictureComment(
		&database.PictureComment{PictureID: pid("c.jpg"), Name: "x", Text: "y"},
	)
	database.DeletePictures([]uint{pid("c.jpg")})

	if n := database.Getdatarow[int](
		false,
		"select (select count(*) from picture_likes) + (select count(*) from picture_comments where name = 'x')",
	); n != 0 {
		t.Errorf("left after delete: %d", n)
	}

	// Who may set public: those who share, only with photo_public.
	bob := &userAccess{Name: "bob", Role: database.RoleUser, Groups: []string{"picture_Bilder"}}
	if albumVisibility(anna, "public") != database.AlbumPublic ||
		albumVisibility(bob, "public") != database.AlbumGroup {
		t.Error("albumVisibility with photo_public on")
	}

	config.GetSettingsGeneral().PhotoPublic = false

	if albumVisibility(anna, "public") != database.AlbumGroup {
		t.Error("albumVisibility with photo_public off")
	}

	if a, _ := publicAlbum(annaPub); a != nil {
		t.Error("public album with photo_public off")
	}
}

// TestPublicVoteAllowed: one address votes on one picture a limited number
// of times, whatever visitor cookies or gallery names it uses; other
// pictures and addresses are not affected.
func TestPublicVoteAllowed(t *testing.T) {
	publicLikeLimit.hits = make(map[string][]time.Time)
	publicVoteLimit.hits = make(map[string][]time.Time)

	t.Cleanup(func() {
		publicLikeLimit.hits = make(map[string][]time.Time)
		publicVoteLimit.hits = make(map[string][]time.Time)
	})

	for maxIndex := range publicVoteLimit.max {
		if !publicVoteAllowed("198.51.100.7", 1) {
			t.Fatalf("vote %d refused", maxIndex+1)
		}
	}

	if publicVoteAllowed("198.51.100.7", 1) {
		t.Error("vote over the limit")
	}

	if !publicVoteAllowed("198.51.100.7", 2) || !publicVoteAllowed("198.51.100.8", 1) {
		t.Error("another picture or address limited")
	}
}
