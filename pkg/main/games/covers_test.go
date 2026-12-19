package games

import (
	"archive/zip"
	"context"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/screenscraper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestLookupCovers: the CRC of a zipped ROM comes from the zip's
// directory, a found game gets its box art, an unknown one is marked
// looked up (not asked again).
func TestLookupCovers(t *testing.T) {
	root := t.TempDir()

	rom := []byte("super mario world rom")
	zpath := filepath.Join(root, "snes", "roms", "Super Mario World (USA).zip")
	_ = os.MkdirAll(filepath.Dir(zpath), 0o755)

	f, _ := os.Create(zpath)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("Super Mario World (USA).sfc")
	_, _ = w.Write(rom)
	_ = zw.Close()
	_ = f.Close()

	other := filepath.Join(root, "snes", "roms", "Unknown (USA).sfc")
	_ = os.WriteFile(other, []byte("nothing"), 0o644)

	crc, name, size, err := romIdentity(zpath)
	if err != nil || name != "Super Mario World (USA).sfc" || size != int64(len(rom)) || crc == "" {
		t.Fatalf("identity: %s %s %d %v", crc, name, size, err)
	}

	wantCRC := crc
	asked := 0

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/box.png" {
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
			return
		}

		asked++

		if r.URL.Query().Get("crc") != wantCRC {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		_, _ = io.WriteString(
			w,
			`{"response":{"jeu":{"id":"55","noms":[{"region":"eu","text":"Super Mario World"}],"medias":[{"type":"box-2D","region":"eu","url":"`+
				srv.URL+`/box.png"}]}}}`,
		)
	}))
	defer srv.Close()

	old := screenscraper.APIURL
	screenscraper.APIURL = srv.URL
	t.Cleanup(func() { screenscraper.APIURL = old })

	useConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				CoverCacheDir: filepath.Join(root, "cache", "covers"),
			},
			GameSettings: config.GameSettings{
				ScreenScraperDevID:       "d",
				ScreenScraperDevPassword: "p",
			},
		},
		Paths: []config.PathsConfig{{Name: "roms", Path: root}},
		Media: config.MediaConfig{
			Games: []config.MediaTypeConfig{
				{Name: "retro", Data: []config.MediaDataConfig{{TemplatePath: "roms"}}},
			},
		},
	})

	ScanGroup(context.Background(), config.GetSettingsGame("retro"))
	LookupCovers(context.Background())

	games := database.StructscanT[database.Game](
		false,
		0,
		"select "+database.GameColumns+" from games order by title",
	)
	if len(games) != 2 {
		t.Fatalf("games: %d", len(games))
	}

	smw, unknown := games[0], games[1]
	if smw.SsID != 55 || smw.Cover == "" || smw.CRC != wantCRC {
		t.Errorf("found game: %+v", smw)
	}

	if _, err := os.Stat(smw.Cover); err != nil {
		t.Errorf("cover file: %v", err)
	}

	if unknown.SsID != 0 || unknown.CRC == "" || unknown.Cover != "" {
		t.Errorf("unknown game: %+v", unknown)
	}

	if got := crc32.ChecksumIEEE([]byte("nothing")); unknown.CRC != formatCRC(got) {
		t.Errorf("crc of a plain file: %s", unknown.CRC)
	}

	// Both were looked up: nothing is asked again.
	before := asked
	LookupCovers(context.Background())

	if asked != before {
		t.Errorf("asked again: %d", asked-before)
	}
}

func formatCRC(v uint32) string {
	const hex = "0123456789ABCDEF"

	b := make([]byte, 8)
	for iteration := 7; iteration >= 0; iteration-- {
		b[iteration] = hex[v&0xF]
		v >>= 4
	}

	return string(b)
}
