package utils

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestFeedsRSSMapped: a mapped feed gives a movie group the IMDb ids of
// its items (up to the limit) and a series group the series by TVDB id.
func TestFeedsRSSMapped(t *testing.T) {
	useTestDB(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss><channel>
<item><title>Heat</title><link>https://www.imdb.com/title/tt0113277/</link><tvdb>81189</tvdb></item>
<item><title>Matrix</title><guid>tt0133093</guid><tvdb>121361</tvdb></item>
<item><title>Third</title><guid>tt0000003</guid></item>
</channel></rss>`))
	}))
	defer srv.Close()

	list := &config.MediaListsConfig{
		Name: "rss",
		CfgList: &config.ListsConfig{
			ListBaseSettings: config.ListBaseSettings{
				ListType: "rssmapped",
				URL:      srv.URL,
				Limit:    "2",
			},
			ListRSSSettings: config.ListRSSSettings{RSSTvdbField: "tvdb"},
		},
	}

	d, err := Feeds(
		context.Background(),
		&config.MediaTypeConfig{IsType: config.MediaTypeMovie},
		list,
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"tt0113277", "tt0133093"}; !reflect.DeepEqual(d.Movies, want) {
		t.Errorf("movies = %v, want %v", d.Movies, want)
	}

	d, err = Feeds(
		context.Background(),
		&config.MediaTypeConfig{IsType: config.MediaTypeSeries},
		list,
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(d.Series) != 2 || d.Series[0].TvdbID != 81189 || d.Series[1].TvdbID != 121361 {
		t.Errorf("series = %+v", d.Series)
	}
}
