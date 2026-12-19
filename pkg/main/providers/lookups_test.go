package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestSeriesTVDBSearch: without Trakt the shows come from TMDB with the
// TVDB IDs of their external IDs (the first max, shows without one left
// out); with neither it says what is needed.
func TestSeriesTVDBSearch(t *testing.T) {
	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = oldFile })

	loadTestConfig(t, config.Configfile, &config.MainConfig{})

	if _, _, err := SeriesTVDBSearch(
		context.Background(),
		"Breaking Bad",
		6,
	); !errors.Is(
		err,
		ErrNoTVDBSearch,
	) {
		t.Errorf("no source: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/3/search/tv":
			fmt.Fprint(
				w,
				`{"results":[{"id":1396,"name":"Breaking Bad","first_air_date":"2008-01-20"},`+
					`{"id":999,"name":"Fan Show"},{"id":5,"name":"Third"}]}`,
			)
		case "/3/tv/1396/external_ids":
			fmt.Fprint(w, `{"id":1396,"tvdb_id":81189}`)
		case "/3/tv/5/external_ids":
			t.Errorf("asked beyond max: %s", r.URL.Path)
		default:
			fmt.Fprint(w, `{"id":999}`)
		}
	}))
	defer srv.Close()

	SetTMDB(
		tmdb.NewProviderWithConfig(base.ClientConfig{Name: "tmdb", BaseURL: srv.URL + "/3"}, "key"),
	)
	t.Cleanup(func() { SetTMDB(nil) })

	config.GetSettingsGeneral().TheMovieDBApiKey = "key"

	res, source, err := SeriesTVDBSearch(context.Background(), "Breaking Bad", 2)
	if err != nil || source != "TMDB" || len(res) != 1 || res[0].TVDbID != 81189 ||
		res[0].ID != 1396 ||
		res[0].FirstAirDate.Year() != 2008 {
		t.Fatalf("%s %+v %v", source, res, err)
	}
}
