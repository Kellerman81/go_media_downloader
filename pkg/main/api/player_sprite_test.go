package api

import (
	"bytes"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPlayerSprite: the first request starts the timeline preview (202),
// then the sprite of 10 x 10 frames comes; a cleanup keeps a new one.
func TestPlayerSprite(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	accessTestData(t)
	t.Chdir(t.TempDir())

	video := filepath.Join(t.TempDir(), "movie.mkv")
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=10:duration=20",
		"-g", "10", "-c:v", "libx264", video).
		CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, out)
	}

	if err := database.ExecNErr(
		"update movie_files set location = ? where id = 12",
		video,
	); err != nil {
		t.Fatal(err)
	}

	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Params = gin.Params{{Key: "kind", Value: "movie"}, {Key: "id", Value: "12"}}
		c.Request = httptest.NewRequest(
			http.MethodGet,
			"/api/admin/library/play/movie/12/sprite",
			nil,
		)
		HandlePlayerSprite(c)

		return w
	}

	if w := get(); w.Code != http.StatusAccepted {
		t.Fatalf("first request: %d", w.Code)
	}

	var w *httptest.ResponseRecorder
	for range 120 {
		if w = get(); w.Code != http.StatusAccepted {
			break
		}

		time.Sleep(250 * time.Millisecond)
	}

	if w.Code != http.StatusOK {
		t.Fatalf("sprite: %d", w.Code)
	}

	cfg, err := jpeg.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
	if err != nil || cfg.Width != spriteCols*spriteW || cfg.Height != spriteRows*spriteH {
		t.Fatalf("sprite %dx%d: %v", cfg.Width, cfg.Height, err)
	}

	var res cacheCleanupResult

	cleanupSprites(t.Context(), &res)

	if files, _ := os.ReadDir(spriteCacheDir()); len(files) != 1 || res.Temp != 0 {
		t.Fatalf("cleanup removed a new sprite: %d left, %d removed", len(files), res.Temp)
	}
}
