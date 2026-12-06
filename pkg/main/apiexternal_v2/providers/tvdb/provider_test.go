package tvdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
)

func TestTVDBLanguage(t *testing.T) {
	langs := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		langs[r.URL.Path] = r.Header.Get("Accept-Language")

		switch r.URL.Path {
		case "/series/81189":
			_, _ = w.Write([]byte(`{"data":{"id":81189,"seriesName":"Breaking Bad"}}`))
		default:
			_, _ = w.Write([]byte(`{"data":[],"links":{"next":null}}`))
		}
	}))
	defer srv.Close()

	p := NewProviderWithConfig(
		base.ClientConfig{BaseURL: srv.URL, Timeout: 5 * time.Second},
		"",
		"",
		"",
	)

	if _, err := p.GetSeriesByID(context.Background(), 81189, "de"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := p.GetAllEpisodes(context.Background(), 81189, "de"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if langs["/series/81189"] != "de" || langs["/series/81189/episodes"] != "de" {
		t.Errorf("Accept-Language not sent: %v", langs)
	}

}
