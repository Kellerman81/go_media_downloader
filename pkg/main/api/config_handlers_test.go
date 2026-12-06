package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestHandleTestParseGame: a game group's name is read as the game scan
// reads it, with the wanted games a release of the name fits.
func TestHandleTestParseGame(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		Quality: []config.QualityConfig{{Name: "Games", WantedSystem: []string{"snes"}}},
		Media: config.MediaConfig{
			Movies: mediaGroup("EN"),
			Games:  []config.MediaTypeConfig{{Name: "retro", TemplateQuality: "Games"}},
		},
	})

	if _, err := database.AddGameWanted(
		&database.GameWanted{
			MediaGroup: "retro",
			System:     "snes",
			Title:      "ActRaiser",
			Status:     "wanted",
		},
	); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	form := url.Values{
		"testparse_Filename":   {"ActRaiser.SNES-GoodSet"},
		"testparse_ConfigKey":  {"game_retro"},
		"testparse_QualityKey": {"Games"},
	}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	HandleTestParse(c)

	if out := w.Body.String(); !strings.Contains(out, "Fits wanted game:") ||
		!strings.Contains(out, "ActRaiser (") ||
		!strings.Contains(out, "no game of this title") {
		t.Errorf("game parse: %s", out)
	}
}
