package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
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

	for _, g := range []database.Game{
		{MediaGroup: "retro", System: "snes", Location: "/r/ActRaiser (U).sfc", Title: "ActRaiser", Region: "USA"},
		{MediaGroup: "retro", System: "snes", Location: "/r/ActRaiser (E).sfc", Title: "ActRaiser", Region: "Europe"},
		{MediaGroup: "retro", System: "snes", Location: "/r/ActRaiser (G) [b1].sfc", Title: "ActRaiser", Region: "Germany", Flags: "bad"},
		{MediaGroup: "retro", System: "snes", Location: "/r/SMW Hack.sfc", Title: "SMW Hack", Flags: "hack"},
		{MediaGroup: "retro", System: "nes", Location: "/r/ActRaiser.nes", Title: "ActRaiser"},
		{MediaGroup: "other", System: "snes", Location: "/o/Zelda.sfc", Title: "Zelda"},
	} {
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}
	}

	locs := func(q gameQuery) []string {
		var out []string
		for _, g := range gameRows(q) {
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
		gameQuery{Group: "retro", System: "nes"},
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

	for _, tc := range []struct {
		groups []string
		want   int
	}{{[]string{"game_retro"}, http.StatusNotFound}, {[]string{"game_other"}, http.StatusOK}} {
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
