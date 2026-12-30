package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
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

// TestGameRows: one game per title shows its best file (complete dumps,
// the page language's region first); bad dumps and hacks only when asked.
func TestGameRows(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []database.Game{
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/ActRaiser (U).sfc",
			Title:      "ActRaiser",
			Region:     "USA",
		},
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/ActRaiser (E).sfc",
			Title:      "ActRaiser",
			Region:     "Europe",
		},
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/ActRaiser (G) [b1].sfc",
			Title:      "ActRaiser",
			Region:     "Germany",
			Flags:      "bad",
		},
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/SMW Hack.sfc",
			Title:      "SMW Hack",
			Flags:      "hack",
		},
		{MediaGroup: "retro", System: "nes", Location: "/r/ActRaiser.nes", Title: "ActRaiser"},
		{MediaGroup: "other", System: "snes", Location: "/o/Zelda.sfc", Title: "Zelda"},
	}
	for itemIndex2 := range items {
		g := items[itemIndex2]
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}
	}

	locs := func(q gameQuery) []string {
		var out []string
		items := gameRows(q)
		for itemIndex := range items {
			g := items[itemIndex]
			out = append(out, g.Location)
		}

		return out
	}

	q := gameQuery{Group: "retro", Lang: "de"}
	if got := locs(
		q,
	); !slices.Equal(got, []string{"/r/ActRaiser.nes", "/r/ActRaiser (E).sfc"}) ||
		gameCount(q) != 2 {
		t.Errorf("best per title (de): %v", got)
	}

	q.Lang = "en"
	if got := locs(q); got[1] != "/r/ActRaiser (U).sfc" {
		t.Errorf("best per title (en): %v", got)
	}

	q.Hidden = true
	if gameCount(q) != 3 {
		t.Errorf("with hidden: %d", gameCount(q))
	}

	q.Variants, q.Hidden = true, false
	if gameCount(q) != 3 {
		t.Errorf("all variants without hidden: %d", gameCount(q))
	}

	if got := locs(
		gameQuery{Group: "retro", System: []string{"nes"}},
	); !slices.Equal(
		got,
		[]string{"/r/ActRaiser.nes"},
	) {
		t.Errorf("system filter: %v", got)
	}

	if got := locs(
		gameQuery{Group: "retro", Search: "act e).sfc", Variants: true},
	); !slices.Equal(
		got,
		[]string{"/r/ActRaiser (E).sfc"},
	) {
		t.Errorf("search: %v", got)
	}
}

// TestGameAccess: an account sees only its game groups' games.
func TestGameAccess(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{
				Movies: mediaGroup("EN"),
				Games:  []config.MediaTypeConfig{{Name: "retro"}, {Name: "other"}},
			},
		},
	)

	g := database.Game{
		MediaGroup: "other",
		System:     "snes",
		Location:   "/o/Zelda.sfc",
		Title:      "Zelda",
	}
	if err := database.UpsertGame(&g); err != nil {
		t.Fatal(err)
	}

	id := database.Getdatarow[uint](false, "select id from games")
	gin.SetMode(gin.TestMode)

	tcs := []struct {
		groups []string
		want   int
	}{{[]string{"game_retro"}, http.StatusNotFound}, {[]string{"game_other"}, http.StatusOK}}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Set("session", &Session{UserID: "kid", Role: database.RoleUser, Groups: tc.groups})
		c.Params = gin.Params{{Key: "id", Value: strconv.FormatUint(uint64(id), 10)}}

		if found := gameOf(c) != nil; found != (tc.want == http.StatusOK) {
			t.Errorf("%v: found %v", tc.groups, found)
		}

		if got := gameGroups(accessOf(c)); len(got) != 1 {
			t.Errorf("%v: groups %v", tc.groups, got)
		}
	}
}

// TestGameMetaFilters: genre, release year, age rating and the description
// in the search.
func TestGameMetaFilters(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	items := []database.Game{
		{MediaGroup: "retro", System: "snes", Location: "/r/a.sfc", Title: "Alpha", Year: 1990},
		{MediaGroup: "retro", System: "snes", Location: "/r/b.sfc", Title: "Bravo"},
		{MediaGroup: "retro", System: "snes", Location: "/r/c.sfc", Title: "Charlie", Year: 1995},
	}
	for itemIndex2 := range items {
		g := items[itemIndex2]
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}
	}

	set := func(loc string, m database.GameMeta) {
		id := database.Getdatarow[uint](false, "select id from games where location = ?", loc)
		m.MetaState = database.GameMetaFound
		database.SetGameMeta(&id, new(uint(0)), &m, new(""))
	}

	set(
		"/r/a.sfc",
		database.GameMeta{
			Genres:      "Platform, Adventure",
			ReleaseDate: "1991-08-23",
			AgeMin:      3,
			Summary:     "Dinosaurs and plumbers.",
		},
	)
	set("/r/b.sfc", database.GameMeta{Genres: "Shooter", ReleaseDate: "1994-01-01", AgeMin: 16})

	titles := func(q gameQuery) []string {
		var out []string
		items := gameRows(q)
		for itemIndex := range items {
			g := items[itemIndex]
			out = append(out, g.Title)
		}

		return out
	}

	for name, tc := range map[string]struct {
		q    gameQuery
		want []string
	}{
		"genre":         {gameQuery{Group: "retro", Age: -1, Genre: []string{"adventure"}}, []string{"Alpha"}},
		"part of genre": {gameQuery{Group: "retro", Age: -1, Genre: []string{"Adv"}}, nil},
		"release year":  {gameQuery{Group: "retro", Age: -1, YearFrom: 1991, YearTo: 1993}, []string{"Alpha"}},
		"file year":     {gameQuery{Group: "retro", Age: -1, YearFrom: 1995}, []string{"Charlie"}},
		"age":           {gameQuery{Group: "retro", Age: 12}, []string{"Alpha", "Charlie"}},
		"description":   {gameQuery{Group: "retro", Age: -1, Search: "plumbers"}, []string{"Alpha"}},
	} {
		if got := titles(tc.q); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}

	if g := gameGenres(
		gameQuery{Group: "retro", Age: -1},
	); len(g) != 3 || g[0].Value != "Adventure" ||
		g[0].Count != 1 {
		t.Errorf("genres %+v", g)
	}
}

// TestGameROMPack: a DOS game's zip goes to EmulatorJS as .dosz in a zip,
// packed once into the cache and sent with its size.
func TestGameROMPack(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	t.Chdir(t.TempDir())

	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Games: []config.MediaTypeConfig{{Name: "retro"}}},
		},
	)

	loc, _ := filepath.Abs("Doom (1993).zip")

	f, err := os.Create(loc)
	if err != nil {
		t.Fatal(err)
	}

	zw := zip.NewWriter(f)
	w, _ := zw.Create("DOOM/DOOM.EXE")
	w.Write([]byte("MZ program"))
	zw.Close()
	f.Close()

	st, _ := os.Stat(loc)

	g := database.Game{
		MediaGroup: "retro",
		System:     "dos",
		Location:   loc,
		Title:      "Doom",
		FileSize:   st.Size(),
		FileMtime:  st.ModTime().Unix(),
	}
	if err := database.UpsertGame(&g); err != nil {
		t.Fatal(err)
	}

	id := strconv.FormatUint(uint64(database.Getdatarow[uint](false, "select id from games")), 10)
	gin.SetMode(gin.TestMode)

	get := func(method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/games/rom/"+id+"/Doom.zip", nil)
		c.Set("session", &Session{UserID: "admin", Role: database.RoleAdmin})
		c.Params = gin.Params{{Key: "id", Value: id}}

		HandleGameROM(c)

		return w
	}

	head := get(http.MethodHead)
	if head.Code != http.StatusOK || head.Header().Get("Content-Length") == "" {
		t.Fatalf("HEAD: %d %v", head.Code, head.Header())
	}

	body := get(http.MethodGet)

	zr, err := zip.NewReader(bytes.NewReader(body.Body.Bytes()), int64(body.Body.Len()))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != "Doom (1993).dosz" ||
		strconv.Itoa(body.Body.Len()) != head.Header().Get("Content-Length") {
		t.Fatalf("pack: %v %d %v", err, body.Body.Len(), head.Header())
	}

	packs, _ := filepath.Glob(filepath.Join("cache", "gamepacks", "*.zip"))
	if len(packs) != 1 {
		t.Errorf("cached packs: %v", packs)
	}
}

// TestGameGridPages: the grid shows a page of the chosen size with the
// count, the size choice and the pagers; "all" shows every game.
func TestGameGridPages(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	for iteration := 1; iteration <= 5; iteration++ {
		g := database.Game{
			MediaGroup: "retro",
			System:     "snes",
			Location:   fmt.Sprintf("/r/Game %d.sfc", iteration),
			Title:      fmt.Sprintf("Game %d", iteration),
		}
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}
	}

	page := func(query string) string {
		v, _ := url.ParseQuery(query)
		return string(
			translateOutput(
				[]byte(renderComponentToString(renderGameGrid(gameQueryOf(v, "en")))),
				"en",
			),
		)
	}

	out := page("group=retro&size=2&page=2&sort=title")
	if strings.Count(out, `class="gm-card"`) != 2 || !strings.Contains(out, "Game 3") ||
		strings.Contains(out, "Game 1<") ||
		!strings.Contains(out, "5 games") ||
		!strings.Contains(out, "Page 2 of 3") ||
		strings.Count(out, `class="pagination`) != 2 ||
		!strings.Contains(out, `id="gmPageSize"`) {
		t.Errorf("page 2: %s", out)
	}

	if all := page(
		"group=retro&size=all",
	); strings.Count(all, `class="gm-card"`) != 5 ||
		strings.Contains(all, "pagination") {
		t.Errorf("all: %s", all)
	}

	// Past the end: the last page.
	if last := page(
		"group=retro&size=2&page=9&sort=title",
	); strings.Count(
		last,
		`class="gm-card"`,
	) != 1 ||
		!strings.Contains(last, "Page 3 of 3") {
		t.Errorf("past the end: %s", last)
	}
}

// TestGameFilterChoices: the system and genre choices count the games that
// match the search and the other filters; a chosen value stays; a grid page
// asked for by the page brings the new choices along.
func TestGameFilterChoices(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{
				Movies: mediaGroup("EN"),
				Games:  []config.MediaTypeConfig{{Name: "retro"}},
			},
		},
	)

	items := []struct{ system, title, genres string }{
		{"snes", "Mario World", "Platform"},
		{"snes", "Zelda Link", "Adventure"},
		{"nes", "Zelda", "Adventure, Action"},
	}
	for itemIndex := range items {
		g := items[itemIndex]
		game := database.Game{
			MediaGroup: "retro",
			System:     g.system,
			Location:   "/r/" + g.title,
			Title:      g.title,
		}
		if err := database.UpsertGame(&game); err != nil {
			t.Fatal(err)
		}

		if err := database.ExecNErr(
			"update games set genres = ? where title = ?",
			&g.genres,
			&g.title,
		); err != nil {
			t.Fatal(err)
		}
	}

	facets := func(f []photoFacet) string {
		var out []string
		for elementIndex := range f {
			x := f[elementIndex]
			out = append(out, fmt.Sprintf("%s:%d", x.Value, x.Count))
		}

		return logger.JoinStringsSep(out, ",")
	}

	zelda := gameQuery{Group: "retro", Age: -1, Search: "zelda"}
	if got := facets(gameSystems(zelda)); got != "nes:1,snes:1" {
		t.Errorf("systems for zelda: %s", got)
	}

	if got := facets(gameGenres(zelda)); got != "Action:1,Adventure:2" {
		t.Errorf("genres for zelda: %s", got)
	}

	nes := zelda
	nes.System = []string{"nes"}

	if got := facets(gameGenres(nes)); got != "Action:1,Adventure:1" {
		t.Errorf("genres for zelda on nes: %s", got)
	}

	// The chosen genre stays a choice when the search no longer has it.
	mario := gameQuery{Group: "retro", Age: -1, Search: "mario", Genre: []string{"Action"}}
	if out := renderComponentToString(
		gameGenreSelect(mario, false),
	); !strings.Contains(
		out,
		`name="genre" value="Action" checked`,
	) ||
		!strings.Contains(
			out,
			`<span>Platform</span><span class="ms-auto ps-2 small text-muted">1</span>`,
		) {
		t.Errorf("genre select: %s", out)
	}

	// Several values: games of any of them.
	both := zelda
	both.System = []string{"nes", "snes"}

	if got := facets(gameGenres(both)); got != "Action:1,Adventure:2" {
		t.Errorf("genres for zelda on nes or snes: %s", got)
	}

	q := gameQueryOf(
		url.Values{"group": {"retro"}, "q": {"zelda"}, "genre": {"Action", "Adventure", ""}},
		"",
	)
	if got := facets(gameSystems(q)); got != "nes:1,snes:1" || len(q.Genre) != 2 ||
		q.values().Encode() != "genre=Action&genre=Adventure&group=retro&q=zelda" {
		t.Errorf("systems for action or adventure: %s %v %s", got, q.Genre, q.values().Encode())
	}

	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodGet,
		"/games/grid?group=retro&q=zelda",
		nil,
	)
	c.Request.Header.Set("HX-Request", "true")
	c.Set("session", &Session{UserID: "admin", Role: database.RoleAdmin})

	HandleGameGrid(c)

	body := w.Body.String()
	if !strings.Contains(
		body,
		`id="gmSel-system" class="dropdown lib-multi-pick" style="max-width:18rem" hx-swap-oob="outerHTML"`,
	) ||
		!strings.Contains(body, `hx-swap-oob="outerHTML"`) ||
		strings.Contains(body, "Mario") {
		t.Errorf("grid page: %s", body)
	}
}

// TestGameDelete: only admins delete, and the game's file and row go.
func TestGameDelete(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "roms", Path: dir}},
		Media: config.MediaConfig{Games: []config.MediaTypeConfig{
			{Name: "retro", Data: []config.MediaDataConfig{{TemplatePath: "roms"}}},
		}},
	})

	loc := filepath.Join(dir, "Zelda.sfc")
	if err := os.WriteFile(loc, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := database.Game{MediaGroup: "retro", System: "snes", Location: loc, Title: "Zelda"}
	if err := database.UpsertGame(&g); err != nil {
		t.Fatal(err)
	}

	id := strconv.FormatUint(uint64(database.Getdatarow[uint](false, "select id from games")), 10)
	gin.SetMode(gin.TestMode)

	del := func(role string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Set("session", &Session{UserID: role, Role: role, Groups: []string{"game_retro"}})
		c.Params = gin.Params{{Key: "id", Value: id}}

		HandleGameDelete(c)

		return w.Code
	}

	if code := del(database.RoleUser); code != http.StatusForbidden {
		t.Errorf("user: %d", code)
	}

	if code := del(database.RoleAdmin); code != http.StatusOK {
		t.Fatalf("admin: %d", code)
	}

	if _, err := os.Stat(loc); !os.IsNotExist(err) {
		t.Error("file left")
	}

	if n := database.Getdatarow[int](false, "select count(*) from games"); n != 0 {
		t.Errorf("rows left: %d", n)
	}
}

// TestGameDeleteMany: only admins delete; the chosen games' files and rows
// go, the others stay, unknown ids count as skipped.
func TestGameDeleteMany(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	dir := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "roms", Path: dir}},
		Media: config.MediaConfig{Games: []config.MediaTypeConfig{
			{Name: "retro", Data: []config.MediaDataConfig{{TemplatePath: "roms"}}},
		}},
	})

	ids := map[string]string{}

	titles := []string{"Zelda", "Mario", "Metroid"}
	for titleIndex := range titles {
		title := titles[titleIndex]
		loc := filepath.Join(dir, title+".sfc")
		if err := os.WriteFile(loc, []byte("rom"), 0o644); err != nil {
			t.Fatal(err)
		}

		g := database.Game{MediaGroup: "retro", System: "snes", Location: loc, Title: title}
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}

		ids[title] = strconv.FormatUint(
			uint64(
				database.Getdatarow[uint](false, "select id from games where title = ?", &title),
			),
			10,
		)
	}

	gin.SetMode(gin.TestMode)

	del := func(role string, id ...string) (int, map[string]any) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/games/delete",
			strings.NewReader(url.Values{"id": id}.Encode()),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c.Set("session", &Session{UserID: role, Role: role, Groups: []string{"game_retro"}})

		HandleGameDeleteMany(c)

		var d map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d
	}

	if code, _ := del(database.RoleUser, ids["Zelda"]); code != http.StatusForbidden {
		t.Errorf("user: %d", code)
	}

	if code, d := del(
		database.RoleAdmin,
		ids["Zelda"],
		ids["Metroid"],
		"999",
	); code != http.StatusOK ||
		len(d["deleted"].([]any)) != 2 ||
		d["skipped"] != float64(1) {
		t.Fatalf("admin: %d %v", code, d)
	}

	for title, want := range map[string]bool{"Zelda": false, "Mario": true, "Metroid": false} {
		if _, err := os.Stat(filepath.Join(dir, title+".sfc")); (err == nil) != want {
			t.Errorf("%s file exists = %v", title, err == nil)
		}
	}

	if got := database.Getdatarow[string](
		false,
		"select group_concat(title) from games",
	); got != "Mario" {
		t.Errorf("rows left: %s", got)
	}
}
