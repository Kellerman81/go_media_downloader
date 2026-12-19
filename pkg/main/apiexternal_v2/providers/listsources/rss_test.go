package listsources

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// TestRSS: RSS and Atom items become list items by the mapping: IMDb ids
// found anywhere or in the named field, titles cut by the regex or the
// "(year)" at their end, TVDB ids from a field, attributes by element@attr.
func TestRSS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")

		switch r.URL.Path {
		case "/rss":
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="ISO-8859-1"?>
<rss version="2.0" xmlns:imdb="http://example.org/imdb"><channel><title>Feed tt0000001</title>
<item><title>The Matrix (1999)</title><link>https://www.imdb.com/title/tt0133093/</link></item>
<item><title>New: Heat [1995] 1080p</title><imdb:id>tt0113277</imdb:id><tvdb>id 81189</tvdb></item>
<item><title>No Id Movie</title><enclosure url="https://x/y/tt9999999.torrent"/></item>
</channel></rss>`)
		case "/atom":
			_, _ = io.WriteString(w, `<feed xmlns="http://www.w3.org/2005/Atom">
<entry><title type="text">Dune</title><summary>Released 2021</summary><link href="https://example.org/dune"/></entry>
</feed>`)
		}
	}))
	defer srv.Close()

	ctx := context.Background()

	got, err := RSS(ctx, srv.URL+"/rss", RSSMapping{})
	if err != nil {
		t.Fatal(err)
	}

	want := []Item{
		{Title: "The Matrix", ImdbID: "tt0133093", Year: 1999},
		{Title: "New: Heat [1995] 1080p", ImdbID: "tt0113277"},
		{Title: "No Id Movie", ImdbID: "tt9999999"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("defaults:\n got %+v\nwant %+v", got, want)
	}

	got, err = RSS(ctx, srv.URL+"/rss", RSSMapping{
		TitleRegex: `^(?:New: )?(?P<title>.+?) \[(?P<year>\d{4})\]`,
		ImdbField:  "imdb:id, link",
		TvdbField:  "tvdb",
	})
	if err != nil {
		t.Fatal(err)
	}

	if got[1] != (Item{Title: "Heat", ImdbID: "tt0113277", TvdbID: 81189, Year: 1995}) ||
		got[2].ImdbID != "" {
		t.Errorf("mapped: %+v", got)
	}

	got, err = RSS(ctx, srv.URL+"/atom", RSSMapping{YearField: "summary", ImdbField: "link@href"})
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got[0] != (Item{Title: "Dune", Year: 2021}) {
		t.Errorf("atom: %+v", got)
	}

	if _, err := RSS(ctx, srv.URL+"/rss", RSSMapping{TitleRegex: "("}); err == nil {
		t.Error("bad regex accepted")
	}
}
