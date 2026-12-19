package theporndb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tpdb "github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theporndb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// fakeAPI serves one site and two pages of its scenes.
func fakeAPI(t *testing.T) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/sites":
			_, _ = w.Write(
				[]byte(
					`{"data":[{"id":9,"name":"Other Site"},{"id":187,"name":"Moms Teach Sex","short_name":"mts"}]}`,
				),
			)
		case r.URL.Path == "/scenes" && r.URL.Query().Get("site_id") == "187" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"data":[
				{"id":"u1","title":"Brand New","date":"2026-12-01","description":"plot","performers":[{"name":"A"},{"name":"B"}]},
				{"id":"u2","title":"Same Title!","date":"2026-11-20"},
				{"id":"u3","title":"Renamed On TPDB","date":"2026-11-10","description":"filled"}
			],"meta":{"last":2}}`))
		case r.URL.Path == "/scenes" && r.URL.Query().Get("page") == "2":
			_, _ = w.Write(
				[]byte(
					`{"data":[{"id":"u4","title":"Old","date":"2020-01-05"}],"meta":{"last":2}}`,
				),
			)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	old := tpdb.APIURL
	tpdb.APIURL = srv.URL

	t.Cleanup(func() { tpdb.APIURL = old })
}

// TestScrape: the site is found by the series name; scenes a site scraper
// already wrote (same date, same or only title) are filled, not doubled;
// an update reads only the first page.
func TestScrape(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	fakeAPI(t)

	items := []string{
		"insert into dbseries (id, seriename) values (1, 'Moms Teach Sex')",
		"insert into dbserie_episodes (dbserie_id, identifier, title, overview, scraper_url) values " +
			"(1, '26-11-20', 'Same Title', '', 'https://site/a'), (1, '26-11-10', 'Old site title', '', 'https://site/b')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	s, err := NewScraper(&Config{SerieName: "Moms Teach Sex", APIKey: "tok"})
	if err != nil {
		t.Fatal(err)
	}

	if n, err := s.Scrape(context.Background(), true); err != nil || n != 3 {
		t.Fatalf("first page: %d %v", n, err)
	}

	rows := logger.JoinStringsSep(database.GetrowsN[string](
		false,
		8,
		"select identifier || '|' || title || '|' || coalesce(overview, '') || '|' || coalesce(scraper_id, '') "+
			"from dbserie_episodes order by identifier",
	), "\n")

	want := "26-11-10|Old site title|filled|u3\n" +
		"26-11-20|Same Title||u2\n" +
		"26-12-01|Brand New|plot\n\nActors: A, B|u1"
	if rows != want {
		t.Errorf("episodes:\n%s\nwant:\n%s", rows, want)
	}

	if n, err := s.Scrape(context.Background(), false); err != nil || n != 4 {
		t.Fatalf("all pages: %d %v", n, err)
	}

	if c := database.Getdatarow[int](false, "select count(*) from dbserie_episodes"); c != 4 {
		t.Errorf("%d episodes after a second run, want 4", c)
	}
}

// TestFindSite: a configured site is taken as is; without one the name
// must match a site, otherwise the error names what was found.
func TestFindSite(t *testing.T) {
	fakeAPI(t)

	if s, err := FindSite(
		context.Background(),
		"tok",
		"",
		"moms-teach-sex",
	); err != nil ||
		s.ID != 187 {
		t.Errorf("by name: %+v %v", s, err)
	}

	if _, err := FindSite(context.Background(), "tok", "", "Nothing Like It"); err == nil ||
		!strings.Contains(err.Error(), "Moms Teach Sex (187)") {
		t.Errorf("no match: %v", err)
	}
}
