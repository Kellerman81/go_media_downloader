package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestQualitiesPage: the page lists the types best first; the check names
// a bad regex, a taken name and shared strings; an entry is added (and
// known to the parser at once), reordered and deleted.
func TestQualitiesPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	r := gin.New()
	r.Use(func(c *gin.Context) { asAdmin(c) })
	r.GET("/q", adminPageQualities)
	r.GET("/form", HandleQualityForm)
	r.POST("/check", HandleQualityCheck)
	r.POST("/save", HandleQualitySave)
	r.POST("/delete", HandleQualityDelete)
	r.POST("/order", HandleQualityOrder)

	do := func(method, path string, form url.Values) string {
		t.Helper()

		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}

		return w.Body.String()
	}

	page := do("GET", "/q", nil)
	wants := []string{
		"Resolution",
		"Quality (source)",
		"Audio format (music, audiobooks)",
		"Save order",
		"openHelperTool",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(page, want) {
			t.Errorf("page without %q", want)
		}
	}

	if i, j := strings.Index(
		page,
		">2160p<",
	), strings.Index(
		page,
		">720p<",
	); i < 0 || j < 0 ||
		i > j {
		t.Errorf("resolutions not best first: 2160p at %d, 720p at %d", i, j)
	}

	check := do("POST", "/check", url.Values{
		"type": {
			"1",
		},
		"name":      {"1080P"},
		"strings":   {"1080p,uhd9"},
		"regex":     {"(?i)(uhd9"},
		"use_regex": {"1"},
		"priority":  {"1"},
		"sample":    {"Film.2024.UHD9.WEB.x264-GRP"},
	})
	items := []string{
		"regex is invalid",
		"already has an entry 1080p",
		"also one of 1080p",
		"string “uhd9”",
	}
	for itemIndex := range items {
		want := items[itemIndex]
		if !strings.Contains(check, want) {
			t.Errorf("check without %q: %s", want, check)
		}
	}

	added := do("POST", "/save", url.Values{
		"type": {
			"1",
		},
		"name":     {"9k"},
		"strings":  {"9k, 9k ,uhd9"},
		"priority": {"95000"},
		"sample":   {""},
	})
	if !strings.Contains(added, "Resolution 9k added") {
		t.Fatalf("save: %s", added)
	}

	q := database.StructscanT[database.Qualities](
		false,
		1,
		"select * from qualities where type = 1 and name = '9k'",
	)
	if len(q) != 1 || q[0].Strings != "9k,uhd9" {
		t.Fatalf("saved row: %+v", q)
	}

	if !slices.ContainsFunc(
		database.DBConnect.GetresolutionsIn,
		func(r database.Qualities) bool { return r.Name == "9k" },
	) {
		t.Error("parser lists not reloaded")
	}

	if bad := do(
		"POST",
		"/save",
		url.Values{"type": {"1"}, "name": {"9K"}, "strings": {"x"}},
	); !strings.Contains(
		bad,
		"Not saved",
	) {
		t.Errorf("duplicate saved: %s", bad)
	}

	// Move 9k from the top to the bottom.
	rows := database.StructscanT[database.Qualities](
		false,
		20,
		"select * from qualities where type = 1 order by priority desc",
	)
	ids := url.Values{"type": {"1"}}
	prios := make([]int, 0, len(rows))

	values := rows[1:]
	for valueIndex := range values {
		row := values[valueIndex]
		ids.Add("id", itoaU(row.ID))
		prios = append(prios, row.Priority)
	}

	ids.Add("id", itoaU(rows[0].ID))
	prios = append(prios, rows[0].Priority)

	if out := do("POST", "/order", ids); !strings.Contains(out, "Order of Resolution saved") {
		t.Fatalf("order: %s", out)
	}

	after := database.StructscanT[database.Qualities](
		false,
		20,
		"select * from qualities where type = 1 order by priority desc",
	)
	if after[len(after)-1].Name != "9k" || after[0].Priority != rows[0].Priority {
		t.Errorf(
			"order not saved: first %s %d, last %s",
			after[0].Name,
			after[0].Priority,
			after[len(after)-1].Name,
		)
	}

	if out := do(
		"POST",
		"/delete",
		url.Values{"id": {itoaU(q[0].ID)}},
	); !strings.Contains(
		out,
		"9k deleted",
	) {
		t.Errorf("delete: %s", out)
	}

	// The types are tabs; the saved or deleted entry's type stays open.
	if !strings.Contains(page, `class="nav-link active" href="#qdTab1"`) ||
		!strings.Contains(page, `id="qdTab5"`) {
		t.Error("page without the type tabs, Resolution open")
	}
	codec := do(
		"POST",
		"/save",
		url.Values{"type": {"3"}, "name": {"zz9"}, "strings": {"zz9"}, "priority": {"1"}},
	)
	if !strings.Contains(codec, `class="nav-link active" href="#qdTab3"`) {
		t.Errorf("Codec tab not open after saving a codec: %s", codec)
	}
	zz := database.Getdatarow[uint](
		false,
		"select id from qualities where type = 3 and name = 'zz9'",
	)
	if out := do(
		"POST",
		"/delete",
		url.Values{"id": {itoaU(zz)}},
	); !strings.Contains(
		out,
		`class="nav-link active" href="#qdTab3"`,
	) {
		t.Errorf("Codec tab not open after deleting a codec: %s", out)
	}

	if form := do(
		"GET",
		"/form?id="+itoaU(rows[1].ID),
		nil,
	); !strings.Contains(
		form,
		"Edit Resolution "+rows[1].Name,
	) {
		t.Errorf("edit form: %s", form)
	}
}

func itoaU(v uint) string { return strconv.FormatUint(uint64(v), 10) }

func TestQdOrderPriorities(t *testing.T) {
	got := qdOrderPriorities([]int{100, 300, 200, 200})
	if !slices.Equal(got, []int{300, 201, 200, 100}) {
		t.Errorf("got %v", got)
	}
}
