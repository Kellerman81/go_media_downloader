package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestLibraryRate: an account rates a title and the detail dialog shows
// its stars; ratings are the account's own; unknown items and kinds are
// refused.
func TestLibraryRate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	anna := &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}

	if w := callAs(
		anna,
		HandleLibraryRate,
		url.Values{"kind": {"movie"}, "id": {"2"}, "rating": {"4"}},
	); w.Code != http.StatusOK {
		t.Fatalf("rate: %d %s", w.Code, w.Body)
	}

	if got := database.RatingOf("anna", "movie", 2); got != 4 {
		t.Fatalf("saved: %d", got)
	}

	if got := database.RatingOf("bob", "movie", 2); got != 0 {
		t.Fatalf("other account: %d", got)
	}

	for _, form := range []url.Values{
		{"kind": {"movie"}, "id": {"999"}, "rating": {"4"}},
		{"kind": {"game"}, "id": {"2"}, "rating": {"4"}},
		{"kind": {"movie"}, "id": {"2"}, "rating": {"9"}},
	} {
		if w := callAs(anna, HandleLibraryRate, form); w.Code == http.StatusOK {
			t.Errorf("accepted %v", form)
		}
	}

	btn := renderComponentToString(
		libRateButton("movie", 2, database.RatingOf("anna", "movie", 2), false, ""),
	)
	if !strings.Contains(btn, "btn-warning") || !strings.Contains(btn, `lib-rate-n ms-1">4<`) ||
		!strings.Contains(btn, "★★★★☆") {
		t.Errorf("button: %s", btn)
	}

	// Removing it.
	callAs(anna, HandleLibraryRate, url.Values{"kind": {"movie"}, "id": {"2"}, "rating": {"0"}})

	if got := database.RatingOf("anna", "movie", 2); got != 0 {
		t.Fatalf("removed: %d", got)
	}
}
