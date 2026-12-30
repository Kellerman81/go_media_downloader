package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestHandlePartyTV: the TV's page opens without a login next to the guests'
// pages, and is the page, not a party named "screen".
func TestHandlePartyTV(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if needsLogin("/party/screen") {
		t.Error("the TV's hidden tab has no login")
	}

	r := gin.New()
	r.GET("/party/screen", HandlePartyTV)
	r.GET("/party/:token", HandlePartyPage)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/party/screen", nil))

	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `id="lpScreen"`) || !strings.Contains(body, "function lpBars") {
		t.Errorf("%d %.200s", w.Code, body)
	}
}
