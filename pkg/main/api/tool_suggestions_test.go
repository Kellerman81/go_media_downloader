package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/suggest"
	"github.com/gin-gonic/gin"
)

// TestSuggestionsPage: off, the page says where to switch it on; on, it
// shows the saved suggestions with the movie lists to add to; Add refuses
// a list of another kind; Dismiss takes a suggestion out.
func TestSuggestionsPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(
		t,
		config.MainConfig{
			Media: config.MediaConfig{Movies: mediaGroup("EN"), Series: mediaGroup("X")},
		},
	)
	t.Chdir(t.TempDir())

	get := func() string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/admin/suggestions", nil)
		adminPageSuggestions(c)

		return w.Body.String()
	}

	post := func(h gin.HandlerFunc, form url.Values) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w.Body.String()
	}

	if body := get(); !strings.Contains(body, "Suggestions are off") {
		t.Fatalf("off: %s", body)
	}

	cfg := config.GetSettingsGeneral()
	cfg.SuggestionsEnabled = true

	if err := config.UpdateCfgEntryAny(*cfg); err != nil {
		t.Fatal(err)
	}

	state := suggest.State{Runs: map[string]*suggest.Run{"movie": {
		Updated:   time.Now(),
		Seeds:     12,
		TopGenres: []string{"romance"},
		Items: []suggest.Candidate{
			{
				Kind:    "movie",
				TMDB:    500,
				Title:   "Liked Twice",
				Year:    2019,
				Sources: []string{"related"},
				Reasons: []string{"like A, B"},
			},
		},
	}}}

	b, _ := json.Marshal(state)
	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("config/suggestions.json", b, 0o644); err != nil {
		t.Fatal(err)
	}

	body := get()
	wants := []string{
		"Liked Twice (2019)",
		"like A, B",
		"TMDB recommendations",
		"genres: romance",
		`data-key="movie:t500"`,
		"EN List",
		"Not looked for yet",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	if strings.Contains(body, "X List") {
		t.Error("a series list offered for movies")
	}

	if got := post(
		HandleSuggestionAdd,
		url.Values{"kind": {"movie"}, "tmdb": {"500"}, "list": {"serie_X|0"}},
	); !strings.Contains(
		got,
		"unknown list",
	) {
		t.Errorf("series list taken: %s", got)
	}

	post(HandleSuggestionDismiss, url.Values{"key": {"movie:t500"}})

	if s := suggest.LoadState(); len(s.Runs["movie"].Items) != 0 || len(s.Dismissed) != 1 {
		t.Errorf("dismissed: %+v", s)
	}
}
