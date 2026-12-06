package importfeed

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/anilist"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestComicWants: the comic list types - a config file, an AniList user's
// manga and Comic Vine volumes - and their import into a list.
func TestComicWants(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/al":
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "MediaListCollection") {
				fmt.Fprint(w, `{"data":{"MediaListCollection":{"lists":[{"entries":[
					{"status":"CURRENT","progressVolumes":2,"media":{"id":30002,"title":{"english":"Berserk"},"startDate":{"year":1989},"volumes":0}},
					{"status":"PLANNING","progressVolumes":0,"media":{"id":30013,"title":{"english":"One Piece"},"startDate":{"year":1997},"volumes":3}}
				]}]}}}`)

				return
			}

			fmt.Fprint(w, `{"data":{"Page":{"media":[]}}}`)
		case r.URL.Path == "/cv/volume/4050-18166/":
			fmt.Fprint(
				w,
				`{"status_code":1,"error":"OK","results":{"id":18166,"name":"Saga","start_year":"2012","publisher":{"name":"Image"}}}`,
			)
		case r.URL.Path == "/cv/issues/":
			fmt.Fprint(
				w,
				`{"status_code":1,"error":"OK","results":[{"id":323710,"issue_number":"1","store_date":"2012-03-14","cover_date":"2012-05-01"},{"id":330001,"issue_number":"2","cover_date":"2012-06-01"},{"issue_number":"1.MU"}]}`,
			)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldAL, oldCV := anilist.APIURL, comicvine.APIURL
	anilist.APIURL, comicvine.APIURL = srv.URL+"/al", srv.URL+"/cv"

	t.Cleanup(func() { anilist.APIURL, comicvine.APIURL = oldAL, oldCV })

	file := filepath.Join(t.TempDir(), "comics.toml")
	if err := os.WriteFile(
		file,
		[]byte(
			"[[config]]\nname = 'Watchmen'\nnumbers = '1-3, 12'\n\n[[config]]\nname = 'Akira'\nnumbers = '1-2'\nunit = 'volume'\n\n"+
				"[[config]]\nname = 'Paused'\nnumbers = '1'\ndont_search = true\n",
		),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	fromFile, err := ComicWantsFromConfig(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}

	if len(fromFile) != 2 || fromFile[0].Series.Name != "Watchmen" ||
		fmt.Sprint(fromFile[0].Numbers) != "[1 2 3 12]" ||
		fromFile[0].Unit != "issue" ||
		fromFile[1].Unit != "volume" {
		t.Fatalf("config file: %+v", fromFile)
	}

	fromAL, err := ComicWantsFromAniList(context.Background(), "someone")
	if err != nil {
		t.Fatal(err)
	}

	// Berserk still runs (no volume count): up to the one after the read ones.
	if len(fromAL) != 2 || fmt.Sprint(fromAL[0].Numbers) != "[1 2 3]" ||
		fmt.Sprint(fromAL[1].Numbers) != "[1 2 3]" ||
		fromAL[1].Series.AnilistID != "30013" {
		t.Fatalf("anilist: %+v", fromAL)
	}

	fromCV, err := ComicWantsFromComicVine(context.Background(), "k", []uint{18166})
	if err != nil {
		t.Fatal(err)
	}

	if len(fromCV) != 1 || fromCV[0].Series.Name != "Saga" ||
		fmt.Sprint(fromCV[0].Numbers) != "[1 2]" ||
		fromCV[0].Series.Publisher != "Image" {
		t.Fatalf("comic vine: %+v", fromCV)
	}

	cfgp := &config.MediaTypeConfig{
		Name: "C", NamePrefix: "comic_C", IsType: config.MediaTypeComic,
		Lists: []config.MediaListsConfig{{Name: "Comics", TemplateQuality: "Q"}},
		// What a loaded config computes of its lists.
		ListsLen: 1, ListsNames: []string{"Comics"},
	}

	if n, err := ImportComicWant(cfgp, 0, &fromCV[0]); err != nil || n != 2 {
		t.Fatalf("import: %d %v", n, err)
	}

	// Again: nothing new.
	if _, err := ImportComicWant(cfgp, 0, &fromCV[0]); err != nil {
		t.Fatal(err)
	}

	if n := database.Getdatarow[int](
		false,
		"select count() from comics where listname = 'Comics'",
	); n != 2 {
		t.Errorf("entries: %d", n)
	}

	if n := database.Getdatarow[int](
		false,
		"select count() from dbcomics where series_name = 'Saga' and publisher = 'Image'",
	); n != 2 {
		t.Errorf("comics: %d", n)
	}

	// The issues' Comic Vine ids and release dates (store date, else cover date).
	got := database.StructscanT[database.Dbcomic](
		false,
		0,
		"select "+database.DbcomicColumns+" from dbcomics where series_name = 'Saga' order by number",
	)
	if len(got) != 2 || got[0].ComicvineID != "323710" ||
		got[0].PublishDate.Time.Format("2006-01-02") != "2012-03-14" ||
		got[1].PublishDate.Time.Format("2006-01-02") != "2012-06-01" {
		t.Errorf("issues: %+v", got)
	}
}
