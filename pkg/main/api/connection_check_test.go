package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestHandleIndexerCaps: the capabilities of the indexer in the form (not
// saved yet), as JSON; an unknown saved indexer and no URL are refused.
func TestHandleIndexerCaps(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("apikey")
		_, _ = w.Write(
			[]byte(
				`<caps><server title="Test"/><limits max="100" default="50"/><apilimits apimax="2000" apicurrent="5"/>` +
					`<searching><movie-search available="yes" supportedParams="q,imdbid"/></searching>` +
					`<categories><category id="2000" name="Movies"><subcat id="2040" name="HD"/></category></categories></caps>`,
			),
		)
	}))
	defer srv.Close()

	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		HandleIndexerCaps(c)

		return w
	}

	w := post(url.Values{"url": {srv.URL}, "apikey": {"secret"}})

	var scan struct {
		MaxResults int `json:"maxResults"`
		APIMax     int `json:"apiMax"`
		Categories []struct {
			ID   string `json:"id"`
			Subs []struct {
				ID string `json:"id"`
			} `json:"subs"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &scan); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	if scan.MaxResults != 100 || scan.APIMax != 2000 || len(scan.Categories) != 1 ||
		scan.Categories[0].Subs[0].ID != "2040" ||
		gotKey != "secret" {
		t.Errorf("scan %+v, key %q", scan, gotKey)
	}

	if w := post(url.Values{"name": {"nope"}}); w.Code != http.StatusNotFound {
		t.Errorf("unknown indexer: %d", w.Code)
	}

	if w := post(url.Values{}); w.Code != http.StatusBadRequest {
		t.Errorf("no URL: %d", w.Code)
	}
}
