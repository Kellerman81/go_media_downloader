package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestDuplicates(t *testing.T) {
	gin.SetMode(gin.TestMode)

	de := mediaGroup("DE")
	de[0].DisableFileDelete = true
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{
			Movies: append(mediaGroup("EN"), de...),
			Pictures: []config.MediaTypeConfig{
				{Name: "Fam", Data: []config.MediaDataConfig{{TemplatePath: "alpha"}}},
			},
		},
	})

	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		return p
	}

	a, b, c, d := write(
		"a.mkv",
		"same-bytes",
	), write(
		"b.mkv",
		"same-bytes",
	), write(
		"c.mkv",
		"diff-bytes",
	), write(
		"d.mkv",
		"x",
	)
	e := write("e.mkv", "one file, two rows")

	items := []string{
		"insert into dbmovies (id, title, year) values (1, 'Heat', 1995), (2, 'Alien', 1979), (3, 'Brazil', 1985)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List'), (3, 2, 'EN List'), (4, 3, 'EN List')",
		// Brazil has two rows of the same file: no duplicate in any mode.
		"insert into movie_files (id, movie_id, dbmovie_id, location, file_size) values (5, 4, 3, '" + e + "', 18), (6, 4, 3, '" + e + "', 18)",
		// Heat twice (EN 720p, DE 1080p); a, b and c have the same size on disk (b's stored size is
		// outdated), a and b the same bytes.
		"insert into movie_files (id, movie_id, dbmovie_id, location, file_size, width, height, bitrate) values " +
			"(1, 1, 1, '" + a + "', 10, 1280, 720, 4000000), (2, 2, 1, '" + b + "', 999, 1920, 1080, 6000000), " +
			"(3, 3, 2, '" + c + "', 10, 1920, 1080, 0), (4, 3, 2, '" + d + "', 1, 640, 480, 0)",
		"insert into pictures (id, media_group, location, folder, file_size, file_mtime, width, height, taken_at, taken_source, camera) values " +
			"(1, 'Fam', '" + a + "', 'x', 10, 1, 4000, 3000, '2025-07-01 10:00:00', 'exif', 'Pixel'), " +
			"(2, 'Fam', '" + c + "', 'y', 10, 1, 3000, 4000, '2025-07-01 10:00:00', 'exif', 'Pixel')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(sets [][]dupFile) [][]uint {
		out := [][]uint{}
		for sIndex := range sets {
			row := []uint{}
			for elementIndex := range sets[sIndex] {
				f := sets[sIndex][elementIndex]
				row = append(row, f.ID)
			}

			out = append(out, row)
		}

		return out
	}

	movies := dupKindOf("movie")
	ctx := context.Background()

	// The same movie: the 1080p file first (the best).
	if got := ids(
		dupSets(ctx, movies, movies.mode("title"), "", 0, nil),
	); len(got) != 2 || got[0][0] != 2 ||
		got[0][1] != 1 {
		t.Errorf("same movie: %v", got)
	}

	// Within one group Heat is there once.
	if got := dupSets(
		ctx,
		movies,
		movies.mode("title"),
		`["EN List"]`,
		0,
		nil,
	); len(got) != 1 ||
		got[0][0].ID != 3 {
		t.Errorf("same movie in EN: %v", ids(got))
	}

	// Identical content: a and b (by the size on disk), not c (same size, other bytes).
	if got := ids(
		dupSets(ctx, movies, movies.mode("content"), "", 0, nil),
	); len(got) != 1 || len(got[0]) != 2 ||
		got[0][0] != 2 {
		t.Errorf("identical content: %v", got)
	}

	// Photos: other bytes, but the same shot (time, camera, size turned).
	photos := dupKindOf("photo")
	if got := dupSets(ctx, photos, photos.mode("content"), "", 0, nil); len(got) != 0 {
		t.Errorf("photo content: %v", ids(got))
	}

	if g := photos.groups(); len(g) != 1 || g[0] != [2]string{"Fam", "Fam"} {
		t.Errorf("photo groups: %v", g)
	}

	if got := ids(
		dupSets(ctx, photos, photos.mode("shot"), "Fam", 0, nil),
	); len(got) != 1 ||
		len(got[0]) != 2 {
		t.Errorf("same shot: %v", got)
	}

	// The page: not searched yet; run=1 searches in the background, the
	// status says when it is done, then the page lists the kept sets (a DE
	// file can't be deleted).
	r := gin.New()
	admin := func(c *gin.Context) { setClientSession(c, adminAccess) }
	r.GET("/admin/duplicates", admin, adminPageDuplicates)
	r.GET("/admin/duplicates/status", admin, HandleDuplicatesStatus)
	r.POST("/admin/duplicates/delete", admin, HandleDuplicatesDelete)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w
	}

	dupSearches.Delete("movie|title||")

	if body := get(
		"/admin/duplicates?type=movie&mode=title",
	).Body.String(); !strings.Contains(
		body,
		"Not searched yet",
	) {
		t.Error("page before a search")
	}

	if w := get("/admin/duplicates?type=movie&mode=title&run=1"); w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") != "/admin/duplicates?mode=title&type=movie" {
		t.Fatalf("run: %d %q", w.Code, w.Header().Get("Location"))
	}

	for iteration := 0; ; iteration++ {
		var st struct{ Running bool }
		_ = json.Unmarshal(get("/admin/duplicates/status?type=movie&mode=title").Body.Bytes(), &st)

		if !st.Running {
			break
		}

		if iteration > 200 {
			t.Fatal("search doesn't finish")
		}

		time.Sleep(10 * time.Millisecond)
	}

	w := get("/admin/duplicates?type=movie&mode=title")

	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Heat (1995)") ||
		!strings.Contains(body, `data-best="1" disabled`) ||
		strings.Count(body, `class="dup-set"`) != 2 ||
		!strings.Contains(body, `data-size="999"`) ||
		!strings.Contains(body, `data-path="`+a+`"`) ||
		!strings.Contains(body, `id="dupPrefer"`) {
		t.Errorf("page: %d", w.Code)
	}

	del := func(id string) map[string][]any {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/admin/duplicates/delete",
			strings.NewReader(
				url.Values{"type": {"movie"}, "mode": {"title"}, "id": {id}}.Encode(),
			),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.ServeHTTP(w, req)

		var out map[string][]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		return out
	}

	if out := del("2"); len(out["deleted"]) != 0 || len(out["errors"]) != 1 {
		t.Errorf("delete in DE: %v", out)
	}

	if _, err := os.Stat(b); err != nil {
		t.Errorf("DE file gone: %v", err)
	}

	if out := del("1"); len(out["deleted"]) != 1 {
		t.Errorf("delete in EN: %v", out)
	}

	if _, err := os.Stat(
		a,
	); !os.IsNotExist(err) ||
		database.Getdatarow[int](false, "select count() from movie_files where id = 1") != 0 {
		t.Errorf("EN file still there: %v", err)
	}

	// The kept result lost the file: Heat has one file left, no set.
	if body := get(
		"/admin/duplicates?type=movie&mode=title",
	).Body.String(); strings.Count(
		body,
		`class="dup-set"`,
	) != 1 ||
		strings.Contains(body, "Heat (1995)") {
		t.Error("kept result after deleting")
	}
}

func TestContentSetsSameFile(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.mkv"), filepath.Join(dir, "b.mkv")

	items := []string{a, b}
	for itemIndex := range items {
		p := items[itemIndex]
		if err := os.WriteFile(p, []byte("same-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	link := filepath.Join(dir, "link.mkv")
	if err := os.Link(a, link); err != nil {
		t.Skip("no hard links:", err)
	}

	sets := func(files ...dupFile) [][]dupFile {
		return contentSets(context.Background(), oneRowPerFile(files), &dupProgress{})
	}

	// Two rows of one path and a hard link: one file, no set.
	if got := sets(
		dupFile{ID: 1, Location: a},
		dupFile{ID: 2, Location: a},
		dupFile{ID: 3, Location: link},
	); len(
		got,
	) != 0 {
		t.Errorf("one file: %d sets", len(got))
	}

	got := sets(
		dupFile{ID: 1, Location: a},
		dupFile{ID: 2, Location: dir + "/./a.mkv"},
		dupFile{ID: 3, Location: b},
	)
	if len(got) != 1 || len(got[0]) != 2 {
		t.Fatalf("a twice and its copy b: %v", got)
	}

	if ids := []uint{
		got[0][0].ID,
		got[0][1].ID,
	}; !slices.Contains(ids, 1) ||
		!slices.Contains(ids, 3) {
		t.Errorf("kept rows %v, want 1 and 3", ids)
	}
}
