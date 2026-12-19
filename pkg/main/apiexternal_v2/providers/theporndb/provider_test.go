package theporndb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSiteScenes: the token goes as Bearer, the scenes of the site come
// newest first with the last page; a refused token and a missing one are
// their errors.
func TestSiteScenes(t *testing.T) {
	var got *http.Request

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r

		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		_, _ = w.Write(
			[]byte(`{"data":[{"id":"u1","title":"A","date":"2026-11-30","description":"d",
			"performers":[{"name":"P"}]}],"meta":{"last":3}}`),
		)
	}))
	defer srv.Close()

	old := APIURL
	APIURL = srv.URL

	defer func() { APIURL = old }()

	scenes, last, err := SiteScenes(context.Background(), "tok", 187, 2)
	if err != nil || last != 3 || len(scenes) != 1 || scenes[0].Title != "A" ||
		scenes[0].Performers[0].Name != "P" {
		t.Fatalf("%+v %d %v", scenes, last, err)
	}

	q := got.URL.Query()
	if got.URL.Path != "/scenes" || q.Get("site_id") != "187" || q.Get("page") != "2" ||
		q.Get("orderBy") != "recently_released" || q.Get("site_operation") != "Site" {
		t.Errorf("request %s", got.URL)
	}

	if _, _, err := SiteScenes(
		context.Background(),
		"bad",
		1,
		1,
	); !errors.Is(
		err,
		ErrUnauthorized,
	) {
		t.Errorf("refused token: %v", err)
	}

	if _, err := SearchSites(context.Background(), "", "x"); !errors.Is(err, ErrNoKey) {
		t.Errorf("no token: %v", err)
	}
}
