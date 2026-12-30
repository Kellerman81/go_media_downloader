package games

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
)

// TestLookupMetadata: IGDB gives the details of a game it knows (release
// date of the platform and region, ratings, cover); TheGamesDB those IGDB
// doesn't know; a game nobody knows is not asked again.
func TestLookupMetadata(t *testing.T) {
	root := t.TempDir()

	// One game a batch: a run goes on batch after batch.
	batch := metaBatch
	metaBatch = 1

	t.Cleanup(func() { metaBatch = batch })
	unix := func(d string) int64 { tm, _ := time.Parse(time.DateOnly, d); return tm.Unix() }

	var igdbQueries []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			fmt.Fprint(w, `{"access_token":"tok","expires_in":3600}`)
		case r.URL.Path == "/games":
			b, _ := io.ReadAll(r.Body)
			igdbQueries = append(igdbQueries, string(b))

			if !strings.Contains(string(b), "Mario") {
				fmt.Fprint(w, `[]`)

				return
			}

			fmt.Fprintf(w, `[{"id":7,"name":"Mario Paint","release_dates":[]},
				{"id":1070,"name":"Super Mario World","summary":"Dinosaurs.","cover":{"image_id":"co1"},"platforms":[19,58],
				"genres":[{"name":"Platform"},{"name":"Adventure"}],
				"release_dates":[{"date":%d,"platform":58,"release_region":{"region":"japan"}},
					{"date":%d,"platform":19,"release_region":{"region":"north_america"}},
					{"date":%d,"platform":19,"release_region":{"region":"europe"}}],
				"age_ratings":[{"organization":{"name":"ESRB"},"rating_category":{"rating":"E"}},
					{"organization":{"name":"PEGI"},"rating_category":{"rating":"Three"}}]}]`,
				unix("1990-11-21"), unix("1991-08-23"), unix("1992-04-11"))
		case r.URL.Path == "/v1/API/Limit":
			fmt.Fprint(
				w,
				`{"code":200,"status":"Success","remaining_monthly_allowance":10,"extra_allowance":0,"allowance_refresh_timer":99}`,
			)
		case r.URL.Path == "/v1/Platforms":
			fmt.Fprint(
				w,
				`{"code":200,"remaining_monthly_allowance":9,"extra_allowance":0,"allowance_refresh_timer":99,
				"data":{"platforms":{"18":{"id":18,"name":"Sega Genesis","alias":"sega-genesis"},"36":{"id":36,"name":"Sega Mega Drive","alias":"sega-mega-drive"}}}}`,
			)
		case r.URL.Path == "/v1/Genres":
			fmt.Fprint(
				w,
				`{"code":200,"remaining_monthly_allowance":8,"extra_allowance":0,"allowance_refresh_timer":99,
				"data":{"genres":{"1":{"id":1,"name":"Action"}}}}`,
			)
		case r.URL.Path == "/v1.1/Games/ByGameName":
			if r.URL.Query().Get("filter[platform]") != "18,36" &&
				r.URL.Query().Get("filter[platform]") != "36,18" {
				t.Errorf("platform filter %q", r.URL.Query().Get("filter[platform]"))
			}

			games := `[]`
			if r.URL.Query().Get("name") == "Unknown Quest" {
				games = `[{"id":99,"game_title":"Unknown Quest","release_date":"1993-02-01","platform":18,"overview":"A quest.",
					"rating":"T - Teen","genres":[1]}]`
			}

			fmt.Fprint(
				w,
				`{"code":200,"remaining_monthly_allowance":7,"extra_allowance":0,"allowance_refresh_timer":99,"data":{"games":`+games+`}}`,
			)
		case r.URL.Path == "/co1.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("\xff\xd8\xff\xe0 cover"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldToken, oldAPI, oldTGDB := igdb.TokenURL, igdb.APIURL, thegamesdb.APIURL
	igdb.TokenURL, igdb.APIURL, thegamesdb.APIURL = srv.URL+"/token", srv.URL, srv.URL

	t.Cleanup(func() { igdb.TokenURL, igdb.APIURL, thegamesdb.APIURL = oldToken, oldAPI, oldTGDB })

	useConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				CoverCacheDir: filepath.Join(root, "cache", "covers"),
			},
			GameSettings: config.GameSettings{
				IGDBClientID:     "id-" + t.Name(),
				IGDBClientSecret: "s",
				TheGamesDBKey:    "key-" + t.Name(),
			},
		},
	})

	items := []database.Game{
		// Inserted first, looked up last: it takes the USA file's details.
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/smw-eu.sfc",
			Title:      "Super Mario World",
			Region:     "Europe",
		},
		{
			MediaGroup: "retro",
			System:     "snes",
			Location:   "/r/smw.sfc",
			Title:      "Super Mario World",
			Region:     "USA",
			Year:       1991,
		},
		{
			MediaGroup: "retro",
			System:     "segaMD",
			Location:   "/r/uq.md",
			Title:      "Unknown Quest",
			Region:     "Europe",
		},
		{MediaGroup: "retro", System: "snes", Location: "/r/nothing.sfc", Title: "Nothing Here"},
	}
	for itemIndex := range items {
		g := items[itemIndex]
		if err := database.UpsertGame(&g); err != nil {
			t.Fatal(err)
		}
	}

	// The cover comes from the fake server.
	igdbCover := igdbCoverURL
	igdbCoverURL = func(id string) string { return srv.URL + "/" + id + ".jpg" }

	t.Cleanup(func() { igdbCoverURL = igdbCover })

	LookupMetadata(context.Background())

	byTitle := map[string]database.Game{}
	values := database.StructscanT[database.Game](
		false,
		0,
		"select "+database.GameColumns+" from games order by id desc",
	)
	for valueIndex := range values {
		g := values[valueIndex]
		if _, ok := byTitle[g.Title]; !ok {
			byTitle[g.Title] = g
		} else if g.IgdbID != 1070 || g.Genres != "Platform, Adventure" || g.Cover == "" {
			t.Errorf("other file of %s: %+v", g.Title, g)
		}
	}

	mario := 0
	entries := igdbQueries
	for entryIndex := range entries {
		q := entries[entryIndex]
		if strings.Contains(q, "Mario") {
			mario++
		}
	}

	if mario != 1 {
		t.Errorf("IGDB asked %d times about Mario", mario)
	}

	smw := byTitle["Super Mario World"]
	if smw.IgdbID != 1070 || smw.Genres != "Platform, Adventure" || smw.Summary != "Dinosaurs." ||
		smw.ReleaseDate != "1991-08-23" || smw.AgeRating != "PEGI 3, ESRB E" || smw.AgeMin != 3 ||
		smw.MetaState != database.GameMetaFound || !strings.HasSuffix(smw.Cover, ".jpg") {
		t.Errorf("Super Mario World: %+v", smw.GameMeta)
		t.Errorf("igdb %d cover %q", smw.IgdbID, smw.Cover)
	}

	if !strings.Contains(igdbQueries[0], "where platforms = (19,58)") {
		t.Errorf("IGDB query: %s", igdbQueries[0])
	}

	uq := byTitle["Unknown Quest"]
	if uq.TgdbID != 99 || uq.Genres != "Action" || uq.AgeRating != "ESRB T" || uq.AgeMin != 13 ||
		uq.ReleaseDate != "1993-02-01" || uq.MetaState != database.GameMetaFound {
		t.Errorf("Unknown Quest: %+v", uq.GameMeta)
	}

	if n := byTitle["Nothing Here"]; n.MetaState != database.GameMetaNotFound {
		t.Errorf("Nothing Here: %+v", n.GameMeta)
	}

	asked := len(igdbQueries)
	LookupMetadata(context.Background())

	if len(igdbQueries) != asked {
		t.Errorf("asked again: %d", len(igdbQueries)-asked)
	}

	// A refresh that finds nothing keeps what was found before.
	nothing := byTitle["Nothing Here"]
	database.ExecN(
		"update games set summary = 'Kept.', genres = 'Puzzle' where id = ?",
		&nothing.ID,
	)

	if err := LookupGame(context.Background(), &nothing.ID); err != nil {
		t.Fatal(err)
	}

	if g, err := database.GetGame(&nothing.ID); err != nil || g.Summary != "Kept." ||
		g.Genres != "Puzzle" || g.MetaState == database.GameMetaNone {
		t.Errorf("refresh without a match: %+v %v", g, err)
	}
}

// TestLookupMetadataThroughMock looks games up at the mock's IGDB (with
// its Twitch login) and TheGamesDB and fetches their covers.
func TestLookupMetadataThroughMock(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		root := t.TempDir()
		useConfig(t, config.MainConfig{
			General: config.GeneralConfig{
				LibrarySettings: config.LibrarySettings{
					CoverCacheDir: filepath.Join(root, "cache", "covers"),
				},
				GameSettings: config.GameSettings{
					IGDBClientID:     "mock-" + t.Name(),
					IGDBClientSecret: "mock",
					TheGamesDBKey:    "mock-" + t.Name(),
				},
			},
		})
		items := []database.Game{
			{
				MediaGroup: "retro",
				System:     "snes",
				Location:   "/r/smw.sfc",
				Title:      "Super Mock World",
				Region:     "USA",
			},
			{
				MediaGroup: "retro",
				System:     "segaMD",
				Location:   "/r/sq.md",
				Title:      "Stub Quest",
				Region:     "Europe",
			},
		}
		for itemIndex := range items {
			g := items[itemIndex]
			if err := database.UpsertGame(&g); err != nil {
				t.Fatal(err)
			}
		}

		LookupMetadata(t.Context())

		byTitle := map[string]database.Game{}
		values := database.StructscanT[database.Game](
			false,
			0,
			"select "+database.GameColumns+" from games",
		)
		for valueIndex := range values {
			g := values[valueIndex]
			byTitle[g.Title] = g
		}
		smw := byTitle["Super Mock World"]
		if smw.IgdbID != 770001 || smw.Genres != "Platform, Adventure" ||
			smw.ReleaseDate != "1991-08-23" ||
			smw.AgeRating != "PEGI 3, ESRB E" ||
			smw.MetaState != database.GameMetaFound ||
			smw.Cover == "" {
			t.Errorf("Super Mock World: %+v", smw.GameMeta)
		}
		sq := byTitle["Stub Quest"]
		if sq.TgdbID != 770002 || sq.Genres != "Action" || sq.AgeRating != "ESRB T" ||
			sq.ReleaseDate != "1993-02-01" ||
			sq.MetaState != database.GameMetaFound ||
			sq.Cover == "" {
			t.Errorf("Stub Quest: %+v", sq.GameMeta)
		}
	})
}

// TestAgeRatings: the ratings of IGDB and TheGamesDB as text and age.
func TestAgeRatings(t *testing.T) {
	tcs := []struct {
		in   []AgeRating
		text string
		age  int
	}{
		{[]AgeRating{{"ESRB", "T"}, {"PEGI", "Twelve"}}, "PEGI 12, ESRB T", 12},
		{[]AgeRating{{"CERO", "CERO_B"}, {"USK", "USK_16"}}, "USK 16, CERO B", 16},
		{[]AgeRating{{"ESRB", "RP"}, {"ESRB", "M"}}, "ESRB RP, ESRB M", 17},
		{[]AgeRating{{"ACB", "MA15+"}}, "ACB MA15+", 15},
		{[]AgeRating{{"ESRB", "E10"}}, "ESRB E10+", 10},
		{nil, "", 0},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if text, age := ageRatings(tc.in); text != tc.text || age != tc.age {
			t.Errorf("%v: %q %d, want %q %d", tc.in, text, age, tc.text, tc.age)
		}
	}
}

// TestTitleFit: names that fit a game's title.
func TestTitleFit(t *testing.T) {
	tcs := []struct {
		title, name string
		want        int
	}{
		{"Legend of Zelda, The - A Link to the Past", "The Legend of Zelda: A Link to the Past", 3},
		{"Super Mario World", "Super Mario World", 3},
		{"Sonic the Hedgehog", "Sonic the Hedgehog: Genesis", 2},
		{"Street Fighter II", "Street Fighter II Turbo", 1},
		{"Super Mario World", "Mario Paint", 0},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := titleFit(tc.title, tc.name); got != tc.want {
			t.Errorf("%q / %q: %d, want %d", tc.title, tc.name, got, tc.want)
		}
	}
}
