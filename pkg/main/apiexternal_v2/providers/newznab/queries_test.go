package newznab

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestBuildURL(t *testing.T) {
	qual := &config.QualityConfig{
		Name:    "q",
		Indexer: []config.QualityIndexerConfig{{TemplateIndexer: "ind", CategoriesIndexer: "2000"}},
	}

	tests := []struct {
		name      string
		rss       bool
		indexerid int
		row       config.IndexersConfig
		want      string
	}{
		{
			name: "default api",
			row:  config.IndexersConfig{Name: "ind", URL: "http://h", Apikey: "k"},
			want: "http://h/api?apikey=k&cat=2000&dl=1&t=search",
		},
		{
			name:      "missing indexer drops category but still searches",
			indexerid: -1,
			row:       config.IndexersConfig{Name: "ind", URL: "http://h", Apikey: "k"},
			want:      "http://h/api?apikey=k&dl=1&t=search",
		},
		{
			name:      "out of range indexer id",
			indexerid: 5,
			row:       config.IndexersConfig{Name: "ind", URL: "http://h", Apikey: "k"},
			want:      "http://h/api?apikey=k&dl=1&t=search",
		},
		{
			name: "custom url without query",
			row:  config.IndexersConfig{Name: "ind", Customurl: "http://c/search"},
			want: "http://c/search?dl=1&cat=2000&t=search",
		},
		{
			name: "custom url with query",
			row:  config.IndexersConfig{Name: "ind", Customurl: "http://c/search?x=1"},
			want: "http://c/search?x=1&cat=2000&dl=1&t=search",
		},
		{
			name: "custom url path below indexer url gets the api key",
			row: config.IndexersConfig{
				Name:      "ind",
				URL:       "http://h/",
				Apikey:    "k",
				Customurl: "/newznab/api",
			},
			want: "http://h/newznab/api?apikey=k&cat=2000&dl=1&t=search",
		},
		{
			name: "custom url path with custom api parameter",
			row: config.IndexersConfig{
				Name: "ind", URL: "http://h", Apikey: "k", Customapi: "token", Customurl: "api/v2",
			},
			want: "http://h/api/v2?token=k&cat=2000&dl=1&t=search",
		},
		{
			name: "full custom url gets the api key",
			row: config.IndexersConfig{
				Name:      "ind",
				URL:       "http://h",
				Apikey:    "k",
				Customurl: "https://c/api?x=1",
			},
			want: "https://c/api?x=1&apikey=k&cat=2000&dl=1&t=search",
		},
		{
			name: "full custom url already carrying the key",
			row: config.IndexersConfig{
				Name:      "ind",
				URL:       "http://h",
				Apikey:    "k",
				Customurl: "https://c/api?apikey=zz",
			},
			want: "https://c/api?apikey=zz&cat=2000&dl=1&t=search",
		},
		{
			name: "custom rss path below indexer url",
			rss:  true,
			row:  config.IndexersConfig{Name: "ind", URL: "http://h", Customrssurl: "/feed"},
			want: "http://h/feed?dl=1&t=2000&t=search",
		},
		{
			name: "customapi rss adds user id",
			rss:  true,
			row: config.IndexersConfig{
				Name: "ind", URL: "http://h", Apikey: "k", Customapi: "key", Userid: "u",
			},
			want: "http://h/rss?key=k&i=u&t=2000&dl=1&t=search",
		},
	}

	for testIndex := range tests {
		tt := tests[testIndex]
		var cats string
		if tt.indexerid >= 0 && tt.indexerid < len(qual.Indexer) {
			cats = qual.Indexer[tt.indexerid].CategoriesIndexer
		}

		got := buildURL(tt.rss, tt.indexerid, qual, &tt.row, cats, []byte("&t=search"))
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestGetaddstr: movie title searches carry the year unless the quality
// excludes it; series their identifier; the others the title as given.
func TestGetaddstr(t *testing.T) {
	movie := &config.MediaTypeConfig{IsType: config.MediaTypeMovie}
	serie := &config.MediaTypeConfig{IsType: config.MediaTypeSeries}
	music := &config.MediaTypeConfig{IsType: config.MediaTypeMusic}
	e := &apiexternal_v2.Nzbwithprio{}
	e.Info.Year = 2019

	items := []struct {
		cfgp *config.MediaTypeConfig
		qual *config.QualityConfig
		want string
	}{
		{movie, &config.QualityConfig{}, "1917 2019"},
		{movie, nil, "1917 2019"},
		{movie, &config.QualityConfig{ExcludeYearFromTitleSearch: true}, "1917"},
		{music, &config.QualityConfig{}, "1917"},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := getaddstr(c.cfgp, c.qual, "1917", e); got != c.want {
			t.Errorf("%v %+v: %q, want %q", c.cfgp.IsType, c.qual, got, c.want)
		}
	}

	ep := &apiexternal_v2.Nzbwithprio{}
	ep.Info.Identifier = "S01E05"
	if got := getaddstr(
		serie,
		&config.QualityConfig{ExcludeYearFromTitleSearch: true},
		"Show",
		ep,
	); got != "Show S01E05" {
		t.Errorf("series: %q", got)
	}
}

// TestQueryTitleNeedsTextSearch: an indexer whose caps offer no t=search
// isn't asked a title search; with it the query is sent.
func TestQueryTitleNeedsTextSearch(t *testing.T) {
	for _, c := range []struct {
		caps string
		want bool
	}{
		{`<caps><searching><search available="no" supportedParams="q"/><tv-search available="yes" supportedParams="q,tvdbid"/></searching></caps>`, false},
		{`<caps><searching><search available="yes" supportedParams="q"/></searching></caps>`, true},
	} {
		searched := false
		p := newTestProvider(
			t,
			ProviderConfig{Enabled: true},
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("t") == "search" {
					searched = true
					_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))

					return
				}

				_, _ = w.Write([]byte(c.caps))
			},
		)

		qual := &config.QualityConfig{
			Name:    "q",
			Indexer: []config.QualityIndexerConfig{{TemplateIndexer: "ind"}},
		}
		cfgind := &config.IndexersConfig{Name: "ind", URL: p.baseURL}

		var res apiexternal_v2.NzbSlice

		_, _, _ = p.QueryTitle(
			context.Background(),
			&config.MediaTypeConfig{},
			&apiexternal_v2.Nzbwithprio{},
			cfgind,
			qual,
			"Heat",
			0,
			&res,
		)

		if searched != c.want {
			t.Errorf(
				"caps %s: searched %v, want %v",
				strings.SplitN(c.caps, "/>", 2)[0],
				searched,
				c.want,
			)
		}
	}
}

// TestQueryURLSkipsUnlistedCategories: a search in categories the indexer
// doesn't list isn't sent; listed ones go out without the others.
func TestQueryURLSkipsUnlistedCategories(t *testing.T) {
	p := newTestProvider(
		t,
		ProviderConfig{Enabled: true},
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(capsWithCategories))
		},
	)

	row := &config.IndexersConfig{Name: "ind", URL: "http://h", Apikey: "k"}

	qual := &config.QualityConfig{
		Name: "q",
		Indexer: []config.QualityIndexerConfig{
			{TemplateIndexer: "ind", CategoriesIndexer: "2045,2050"},
		},
	}
	if urlv, ok := p.queryURL(false, 0, qual, row, nil); ok {
		t.Errorf("unlisted categories searched: %s", urlv)
	}

	qual.Indexer[0].CategoriesIndexer = "2040,2050"
	if urlv, ok := p.queryURL(
		false,
		0,
		qual,
		row,
		nil,
	); !ok ||
		!strings.Contains(urlv, "&cat=2040&") {
		t.Errorf("listed category: %q %v", urlv, ok)
	}
}
