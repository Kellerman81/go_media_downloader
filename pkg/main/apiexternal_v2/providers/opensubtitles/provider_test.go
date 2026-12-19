package opensubtitles

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestProvider: the search sends the API key and the episode's series id
// with season and episode; a download logs in and follows the link.
func TestProvider(t *testing.T) {
	var seen []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(
			seen,
			r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" key="+r.Header.Get(
				"Api-Key",
			)+" auth="+r.Header.Get(
				"Authorization",
			)+" "+string(
				body,
			),
		)
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/subtitles":
			_, _ = io.WriteString(
				w,
				`{"data":[{"attributes":{"language":"EN","release":"Show.S01E02","download_count":7,"moviehash_match":true,"files":[{"file_id":42,"file_name":"s.srt"}]}}]}`,
			)
		case "/login":
			_, _ = io.WriteString(w, `{"token":"tok"}`)
		case "/download":
			_, _ = io.WriteString(w, `{"link":"`+"http://"+r.Host+`/file/42"}`)
		case "/file/42":
			_, _ = io.WriteString(w, "SUB")
		}
	}))
	defer srv.Close()

	p := NewProvider(
		base.ClientConfig{BaseURL: srv.URL, APIKey: "k", RateLimitCalls: 100, RateLimitSeconds: 1},
		"u",
		"pw",
	)

	subs, err := p.Search(
		context.Background(),
		Query{ParentImdbID: "tt0903747", Season: 1, Episode: 2, Languages: []string{"en"}},
	)
	if err != nil || len(subs) != 1 || subs[0].FileID != 42 || subs[0].Language != "en" ||
		!subs[0].HashMatch {
		t.Fatalf("search: %v %+v", err, subs)
	}

	data, err := p.Download(context.Background(), 42)
	if err != nil || string(data) != "SUB" {
		t.Fatalf("download: %v %q", err, data)
	}

	got := logger.JoinStringsSep(seen, "\n")
	wants := []string{
		"GET /subtitles?episode_number=2&languages=en&parent_imdb_id=903747&season_number=1 key=k",
		`POST /login? key=k auth= {"password":"pw","username":"u"}`,
		`POST /download? key=k auth=Bearer tok {"file_id":42}`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}
