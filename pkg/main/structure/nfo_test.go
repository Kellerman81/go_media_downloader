package structure

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestIdsFromNfo: the IMDb id of an .nfo beside the file (an IMDb link or
// Kodi XML), series also the TVDB id; a name's own id stays, other types
// and folders without .nfo find nothing.
func TestIdsFromNfo(t *testing.T) {
	dir := t.TempDir()
	movie := filepath.Join(dir, "m", "Some.Release.mkv")
	show := filepath.Join(dir, "s", "ep.mkv")

	for path, text := range map[string]string{
		filepath.Join(dir, "m", "release.NFO"): "Info: https://www.imdb.com/title/tt0113277/ - enjoy",
		filepath.Join(dir, "s", "tvshow.nfo"):  `<tvshow><uniqueid type="tvdb" default="true">81189</uniqueid><imdbid>tt0903747</imdbid></tvshow>`,
	} {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	m := &database.ParseInfo{}
	if !idsFromNfo(m, movie, config.MediaTypeMovie) || m.Imdb != "tt0113277" {
		t.Errorf("movie: %q", m.Imdb)
	}

	m = &database.ParseInfo{}
	if !idsFromNfo(m, show, config.MediaTypeSeries) || m.Tvdb != "81189" || m.Imdb != "tt0903747" {
		t.Errorf("series: imdb %q tvdb %q", m.Imdb, m.Tvdb)
	}

	m = &database.ParseInfo{Imdb: "tt1"}
	if idsFromNfo(m, movie, config.MediaTypeMovie) || m.Imdb != "tt1" {
		t.Errorf("own id replaced: %q", m.Imdb)
	}

	if idsFromNfo(&database.ParseInfo{}, movie, config.MediaTypeMusic) ||
		idsFromNfo(
			&database.ParseInfo{},
			filepath.Join(t.TempDir(), "x.mkv"),
			config.MediaTypeMovie,
		) {
		t.Error("found ids where there are none")
	}
}
