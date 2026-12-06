package thegamesdb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeTGDB answers like TheGamesDB with left calls; each counted call
// takes one.
func fakeTGDB(t *testing.T, left *int, calls *[]string) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.URL.Path+"?"+r.URL.RawQuery)

		if r.URL.Path != "/v1/API/Limit" {
			if *left <= 0 {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(
					w,
					`{"code":403,"status":"limit","remaining_monthly_allowance":0,"extra_allowance":0,"allowance_refresh_timer":3600}`,
				)

				return
			}

			*left--
		}

		head := fmt.Sprintf(
			`"code":200,"status":"Success","remaining_monthly_allowance":%d,"extra_allowance":0,"allowance_refresh_timer":3600`,
			*left,
		)

		switch r.URL.Path {
		case "/v1/API/Limit":
			fmt.Fprint(w, "{"+head+"}")
		case "/v1.1/Games/ByGameName":
			fmt.Fprint(
				w,
				"{"+head+`,"data":{"count":1,"games":[{"id":53,"game_title":"Sonic the Hedgehog","release_date":"1991-06-23",
				"platform":18,"overview":"Fast.","rating":"E - Everyone","genres":[8]}]},
				"include":{"boxart":{"base_url":{"original":"https://cdn/o/","medium":"https://cdn/m/"},
				"data":{"53":[{"type":"boxart","side":"back","filename":"b.jpg"},{"type":"boxart","side":"front","filename":"boxart/front/53-1.jpg"}]}}}}`,
			)
		case "/v1/Genres":
			fmt.Fprint(w, "{"+head+`,"data":{"count":1,"genres":{"8":{"id":8,"name":"Platform"}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	old := APIURL
	APIURL = srv.URL

	t.Cleanup(func() { APIURL = old })
}

// TestSearchGames: the allowance comes from the free limit call and the
// answers; at zero nothing is asked any more.
func TestSearchGames(t *testing.T) {
	left := 2

	var calls []string

	fakeTGDB(t, &left, &calls)

	c := &Client{Key: "k", HTTP: http.DefaultClient}

	games, err := c.SearchGames(context.Background(), "Sonic", []int{18, 36})
	if err != nil {
		t.Fatal(err)
	}

	if len(games) != 1 || games[0].BoxArt != "https://cdn/m/boxart/front/53-1.jpg" ||
		games[0].Rating != "E - Everyone" ||
		len(games[0].Genres) != 1 {
		t.Fatalf("games %+v", games)
	}

	if len(calls) != 2 || !strings.HasPrefix(calls[0], "/v1/API/Limit") ||
		!strings.Contains(calls[1], "filter%5Bplatform%5D=18%2C36") {
		t.Fatalf("calls %v", calls)
	}

	if g, err := c.Genres(
		context.Background(),
	); err != nil || len(g) != 1 ||
		g[0].Name != "Platform" {
		t.Fatalf("genres %v %v", g, err)
	}

	// Nothing left: no further request.
	n := len(calls)
	if _, err := c.SearchGames(
		context.Background(),
		"Sonic",
		nil,
	); !errors.Is(err, ErrAllowance) ||
		len(calls) != n {
		t.Fatalf("at zero: %v, %d calls", err, len(calls)-n)
	}
}
