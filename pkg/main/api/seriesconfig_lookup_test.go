package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	tpdb "github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theporndb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// TestSeriesConfigDetect: the start page's card list is offered with its
// XPaths and samples; a page without a list says why.
func TestSeriesConfigDetect(t *testing.T) {
	page := `<html><body><ul class="nav"><li><a href="/">Home</a></li><li><a href="/x">X</a></li><li><a href="/y">Y</a></li></ul>
<div class="grid">` + strings.Repeat(
		`<article class="scene"><a href="/v/N"><h2>Episode N Title</h2></a><time datetime="2024-01-0N">Jan N</time></article>`,
		1,
	) +
		`<article class="scene"><a href="/v/1"><h2>First Episode</h2></a><time datetime="2024-01-01">Jan 1</time></article>
<article class="scene"><a href="/v/2"><h2>Second Episode</h2></a><time datetime="2024-01-02">Jan 2</time></article></div></body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/empty" {
			_, _ = w.Write([]byte("<html><body><p>Nothing here</p></body></html>"))
			return
		}

		_, _ = w.Write([]byte(page))
	}))
	defer srv.Close()

	post := func(u string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodPost,
			"/admin/seriesconfig/detect",
			strings.NewReader(url.Values{"url": {u}}.Encode()),
		)
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		HandleSeriesConfigDetect(c)

		return w.Body.String()
	}

	out := post(srv.URL + "/list")
	wants := []string{
		"3 entries",
		"best guess",
		"Use these",
		"First Episode",
		"/v/2",
		"2024-01-02",
		`data-date=".//time/@datetime"`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}

	if out := post(srv.URL + "/empty"); !strings.Contains(out, "No list of entries found") {
		t.Errorf("empty page: %s", out)
	}

	if out := post("ftp://x"); !strings.Contains(out, "Enter the Start URL") {
		t.Errorf("bad url: %s", out)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodGet,
		"/admin/seriesconfig/lookup?kind=nope&q=x",
		nil,
	)
	HandleSeriesConfigLookup(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown kind: %d", w.Code)
	}
}

// TestSeriesConfigTVDBLookup: the TVDB ID search of the editor finds the
// shows on TMDB and offers their TVDB IDs (shows without one left out),
// filling only the ID field; without TMDB or Trakt it says what it needs.
func TestSeriesConfigTVDBLookup(t *testing.T) {
	lookup := func() string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodGet,
			"/admin/seriesconfig/lookup?kind=tvdb&q=Breaking+Bad",
			nil,
		)
		HandleSeriesConfigLookup(c)

		return w.Body.String()
	}

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	if out := lookup(); !strings.Contains(out, "TMDB API key") {
		t.Errorf("without a source: %s", out)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/3/search/tv":
			fmt.Fprint(
				w,
				`{"results":[{"id":1396,"name":"Breaking Bad","first_air_date":"2008-01-20","overview":"A chemistry teacher."},`+
					`{"id":999,"name":"Breaking Bad Fan Show","first_air_date":"2020-01-01"}]}`,
			)
		case "/3/tv/1396/external_ids":
			fmt.Fprint(w, `{"id":1396,"tvdb_id":81189,"imdb_id":"tt0903747"}`)
		default:
			fmt.Fprint(w, `{"id":999}`)
		}
	}))
	defer srv.Close()

	providers.SetTMDB(
		tmdb.NewProviderWithConfig(base.ClientConfig{Name: "tmdb", BaseURL: srv.URL + "/3"}, "key"),
	)
	t.Cleanup(func() { providers.SetTMDB(nil) })

	config.GetSettingsGeneral().TheMovieDBApiKey = "key"

	out := lookup()
	wants := []string{"Breaking Bad", "81189", "2008", `data-idfield="serie_TvdbID"`}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "Fan Show") || strings.Contains(out, "data-namefield") {
		t.Errorf("show without TVDB ID or a name field:\n%s", out)
	}
}

// TestSeriesConfigThePornDB: the form offers source "theporndb" and the
// site field with its Search, which lists ThePornDB's sites and fills
// only the site ID; the field is saved.
func TestSeriesConfigThePornDB(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	comments, names := getSerieConfigMetadata()

	form := renderComponentToString(
		renderSeriesConfigSections(&config.ManualConfig{}, "series", "serie", comments, names),
	)
	wants := []string{
		`value="theporndb"`,
		`name="serie_ThePornDBSite"`,
		`scLookup(this, &#34;theporndb&#34;`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(form, want) {
			t.Errorf("form lacks %s", want)
		}
	}

	lookup := func() string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(
			http.MethodGet,
			"/admin/seriesconfig/lookup?kind=theporndb&q=Moms+Teach+Sex",
			nil,
		)
		HandleSeriesConfigLookup(c)

		return w.Body.String()
	}

	if out := lookup(); !strings.Contains(out, "theporndb_apikey") {
		t.Errorf("without a token: %s", out)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(
			w,
			`{"data":[{"id":187,"name":"Moms Teach Sex","url":"https://momsteachsex.com","network":{"name":"Nubiles"}}]}`,
		)
	}))
	defer srv.Close()

	old := tpdb.APIURL
	tpdb.APIURL = srv.URL

	t.Cleanup(func() { tpdb.APIURL = old })

	config.GetSettingsGeneral().ThePornDBAPIKey = "tok"

	out := lookup()
	items := []string{"Moms Teach Sex", "187", "Nubiles", `data-idfield="serie_ThePornDBSite"`}
	for itemIndex := range items {
		want := items[itemIndex]
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{
		"serie_Name": {
			"Moms Teach Sex",
		},
		"serie_Source":        {"theporndb"},
		"serie_ThePornDBSite": {" 187 "},
	}.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	if s := parseSerieConfigForm(c); s.Source != "theporndb" || s.ThePornDBSite != "187" {
		t.Errorf("saved %q %q", s.Source, s.ThePornDBSite)
	}
}
