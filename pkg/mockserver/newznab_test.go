package main

import (
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
)

type rssFeed struct {
	Items []struct {
		Title string `xml:"title"`
		Link  string `xml:"link"`
		Attrs []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value,attr"`
		} `xml:"http://www.newznab.com/DTD/2010/feeds/attributes/ attr"`
	} `xml:"channel>item"`
}

func search(t *testing.T, m *mock, target string) rssFeed {
	t.Helper()

	var feed rssFeed
	if err := xml.Unmarshal(call(t, m, http.MethodGet, target, "").Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}

	return feed
}

func TestNewznabMovieSearch(t *testing.T) {
	m := newTestMock(t)

	feed := search(t, m, "http://indexer.mock/api?t=movie&imdbid=7700001&apikey=x")
	if len(feed.Items) != len(qualities) {
		t.Fatalf("%d items", len(feed.Items))
	}

	it := feed.Items[1]
	if it.Title != "The.Mock.Heist.2021.1080p.BluRay.x264-MOCK" || !strings.HasPrefix(it.Link, "http://indexer.mock/getnzb/") {
		t.Errorf("item = %+v", it)
	}

	found := false

	for _, a := range it.Attrs {
		if a.Name == "imdb" && a.Value == "7700001" {
			found = true
		}
	}

	if !found {
		t.Errorf("no imdb attr: %+v", it.Attrs)
	}
}

func TestNewznabTVSearchAndTorznab(t *testing.T) {
	m := newTestMock(t)

	feed := search(t, m, "http://torznab.mock/api?t=tvsearch&tvdbid=770101&season=2&ep=3")
	if len(feed.Items) != len(qualities) || !strings.HasPrefix(feed.Items[0].Link, "magnet:?xt=urn:btih:") ||
		!strings.Contains(feed.Items[0].Title, "Mockville.S02E03") {
		t.Fatalf("items = %+v", feed.Items)
	}
}

func TestNewznabQueryFallbackAndCaps(t *testing.T) {
	m := newTestMock(t)

	feed := search(t, m, "http://indexer.mock/api?t=search&q=Some+Author+Some+Book&cat=7020")
	if len(feed.Items) != 2 || !strings.HasSuffix(feed.Items[0].Title, "EPUB-MOCK") {
		t.Fatalf("items = %+v", feed.Items)
	}

	if w := call(t, m, http.MethodGet, "http://indexer.mock/api?t=caps", ""); !strings.Contains(w.Body.String(), "<caps>") {
		t.Errorf("caps: %s", w.Body.String())
	}
}
