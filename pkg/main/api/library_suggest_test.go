package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestLibrarySuggestRow: an account that switched suggestions on sees the
// unwatched titles of its group that share genres and cast with what it
// watched and rated, best first; a disliked genre and the watched ones
// stay out; without the switch there's no row.
func TestLibrarySuggestRow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	items := []string{
		"update dbmovies set genres = 'Romance,Drama', year = 2015 where id = 2",
		"insert into dbmovies (id, title, genres, year, vote_average) values " +
			"(3, 'Love Two', 'Romance', 2016, 6), (4, 'Love Three', 'Romance,Drama', 2017, 6), (5, 'Scream', 'Horror', 1990, 7), " +
			"(6, 'Unseen Love', 'Romance', 2019, 6.5), (7, 'Unseen Slasher', 'Horror', 2019, 8), (8, 'Unseen Drama', 'Drama', 2018, 6)",
		"insert into movies (id, dbmovie_id, listname) values (3, 3, 'DE List'), (4, 4, 'DE List'), (5, 5, 'DE List'), " +
			"(6, 6, 'DE List'), (7, 7, 'DE List'), (8, 8, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (13, 3, 3, '/3.mkv'), (14, 4, 4, '/4.mkv'), " +
			"(15, 5, 5, '/5.mkv'), (16, 6, 6, '/6.mkv'), (17, 7, 7, '/7.mkv'), (18, 8, 8, '/8.mkv')",
		"insert into media_cast (kind, db_id, position, person_id, name) values ('movie', 2, 0, 7, 'Lacey Chabert'), " +
			"('movie', 3, 0, 7, 'Lacey Chabert'), ('movie', 6, 0, 7, 'Lacey Chabert')",
	}
	for itemIndex := range items {
		s := items[itemIndex]
		if err := database.ExecNErr(s); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.InsertUser(
		&database.User{Username: "anna", Role: database.RoleUser, MediaGroups: "movie_DE"},
		"Secret1234",
	); err != nil {
		t.Fatal(err)
	}

	fList := []uint{12, 13, 14}
	for fIndex := range fList {
		h := database.PlayHistory{
			Username: "anna",
			Kind:     "movie",
			FileID:   fList[fIndex],
			Position: 100,
			Duration: 100,
		}
		if err := database.PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	if err := database.SetRating(new("anna"), new("movie"), new(uint(5)), new(1)); err != nil {
		t.Fatal(err)
	}

	groups := libraryGroups()
	de := &groups[slices.IndexFunc(groups, func(g libGroup) bool { return g.Name == "movie_DE" })]
	q := libQuery{User: "anna", Lang: "en"}

	if row := libSuggestRow(q, de, true); row != nil {
		t.Fatalf("row without the setting: %s", renderComponentToString(row))
	}

	if err := database.SaveUserSettings(
		new(string("anna")),
		new(string(`{"suggestions":"1"}`)),
	); err != nil {
		t.Fatal(err)
	}

	// On request only: without cached suggestions the row is a button.
	suggestionsChanged("anna")

	if b := renderComponentToString(
		libSuggestRow(q, de, false),
	); !strings.Contains(
		b,
		"/library/suggest-row?group=movie_DE",
	) {
		t.Fatalf("no button: %s", b)
	}

	if _, _, cached := cachedSuggestions(q, de); cached {
		t.Fatal("suggestions made without a request")
	}

	rows, note := scoreUserSuggestions(q, de)
	if len(rows) == 0 {
		t.Fatalf("no suggestions: %s", note)
	}

	titles := make([]string, len(rows))
	for rowIndex2 := range rows {
		titles[rowIndex2] = rows[rowIndex2].Row.Title
	}

	if titles[0] != "Unseen Love" || slices.Contains(titles, "Unseen Slasher") ||
		slices.Contains(titles, "Love Two") {
		t.Fatalf("suggestions: %v", titles)
	}

	if !slices.Contains(rows[0].Reasons, "Lacey Chabert") ||
		!slices.Contains(rows[0].Reasons, "Romance") {
		t.Errorf("reasons: %v", rows[0].Reasons)
	}

	html := plain(
		string(translateOutput([]byte(renderComponentToString(libSuggestRow(q, de, true))), "en")),
	)
	if !strings.Contains(html, "Suggested for you") || !strings.Contains(html, "Unseen Love") {
		t.Errorf("row: %s", html)
	}

	// The cards have the watched switch and the X.
	row := renderComponentToString(libSuggestRow(q, de, true))
	if !strings.Contains(row, "lib-watch") ||
		!strings.Contains(row, "libSuggestDrop(this, &#34;movie&#34;, 6)") {
		t.Errorf("card buttons: %s", row)
	}

	// X: Unseen Love goes for good (by its metadata id), and counts
	// against romance.
	anna := &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	if w := callAs(
		anna,
		HandleLibrarySuggestDrop,
		url.Values{"type": {"movie"}, "id": {"6"}},
	); w.Code != http.StatusNoContent {
		t.Fatalf("drop: %d %s", w.Code, w.Body)
	}

	if w := callAs(
		anna,
		HandleLibrarySuggestDrop,
		url.Values{"type": {"movie"}, "id": {"1"}},
	); w.Code != http.StatusNotFound {
		t.Errorf("entry of another group: %d", w.Code)
	}

	if got := suggestHidden("anna", "movie"); !slices.Equal(got, []uint{6}) {
		t.Fatalf("hidden: %v", got)
	}

	// Dismissing keeps the cached row, without the title; so does
	// marking one watched.
	cachedRows, _, cached := cachedSuggestions(q, de)
	if !cached ||
		slices.ContainsFunc(cachedRows, func(s suggestion) bool { return s.Row.ID == 6 }) {
		t.Fatalf("cache after the X: %v %d", cached, len(cachedRows))
	}

	suggestionsChanged("anna")

	rows, _ = userSuggestions(q, de)
	for rowIndex := range rows {
		r := rows[rowIndex]
		if r.Row.ID == 6 {
			t.Fatal("dismissed title suggested again")
		}
	}

	// A new rating drops the cached row.
	suggestionsChanged("anna")

	if _, ok := suggestCache.Load("anna\x00movie_DE\x00en"); ok {
		t.Error("cache kept")
	}
}
