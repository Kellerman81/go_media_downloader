package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestMediaServerRefresh: imported folders go, mapped to the servers'
// paths (each server's own map, else media_server_path_map), to Plex (the section holding them, only that folder; else every
// section of the type) and to Jellyfin and Emby (their folders).
func TestMediaServerRefresh(t *testing.T) {
	var (
		mu   sync.Mutex
		hits []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path+"?"+r.URL.Query().Get("path")+" "+string(body))
		mu.Unlock()

		if r.URL.Path == "/plex/library/sections" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"MediaContainer":{"Directory":[
				{"key":"1","type":"movie","Location":[{"path":"/media/movies"}]},
				{"key":"2","type":"show","Location":[{"path":"/media/tv"}]},
				{"key":"3","type":"show","Location":[{"path":"/media/anime"}]}]}}`)
		}
	}))
	defer srv.Close()

	oldFile := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = oldFile })

	loadTestConfig(t, config.Configfile, &config.MainConfig{})

	g := config.GetSettingsGeneral()
	g.RefreshMediaServers = true
	g.PlexServerURL, g.PlexToken = srv.URL+"/plex", "pt"
	g.JellyfinServerURL, g.JellyfinToken = srv.URL+"/jf", "jt"
	g.EmbyServerURL, g.EmbyToken = srv.URL+"/emby", "et"
	g.MediaServerPathMap = []string{"/data2=/media", "/data2/tv=/media/tv"}
	g.JellyfinPathMap = []string{"/data2=/jfmedia"}

	SetMediaServers(plex.NewProviderWithConfig(mediaServerClientConfig(0, 0, false, 0)),
		jellyfin.NewProviderWithConfig(mediaServerClientConfig(0, 0, false, 0)))

	movies := &config.MediaTypeConfig{IsType: config.MediaTypeMovie}
	series := &config.MediaTypeConfig{IsType: config.MediaTypeSeries}

	MediaImported(movies, "/data2/movies/Heat (1995)/Heat.mkv")
	MediaImported(series, "/elsewhere/Show/S01/e1.mkv")
	refreshMediaServers(context.Background())

	got := logger.JoinStringsSep(hits, "\n")
	wants := []string{
		"GET /plex/library/sections/1/refresh?/media/movies/Heat (1995) ",
		"GET /plex/library/sections/2/refresh?",
		"GET /plex/library/sections/3/refresh?",
		`POST /jf/Library/Media/Updated? {"Updates":[{"Path":"/elsewhere/Show/S01","UpdateType":"Created"},{"Path":"/jfmedia/movies/Heat (1995)","UpdateType":"Created"}]}`,
		`POST /emby/Library/Media/Updated? {"Updates":[{"Path":"/elsewhere/Show/S01","UpdateType":"Created"},{"Path":"/media/movies/Heat (1995)","UpdateType":"Created"}]}`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}

	if strings.Count(got, "sections/1/refresh") != 1 {
		t.Error("the movie section scanned whole besides its folder")
	}

	if MapPathPrefix([]string{"/data2=/media", "/data2/tv=/tv"}, "/data2/tv/x") != "/tv/x" ||
		MapPathPrefix([]string{"/data2=/media"}, "/data22/x") != "/data22/x" {
		t.Error("path mapping")
	}
}
