package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestRefusedFiles: the page lists what the import refused and is still
// there, and Try again takes a file off the list.
func TestRefusedFiles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	dir := t.TempDir()
	file := filepath.Join(dir, "Dune (tt0142032).mkv")

	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	add := func(list, path, data string) {
		t.Helper()

		if err := database.ExecNErr(
			"insert into movie_file_unmatcheds (listname, filepath, parsed_data, last_checked) values (?, ?, ?, datetime('now','localtime'))",
			&list, &path, &data,
		); err != nil {
			t.Fatal(err)
		}
	}

	add("structure", file, " Title: Dune Error: wrong runtime")
	add("structure", filepath.Join(dir, "gone.mkv"), " Error: wrong runtime")
	add("EN", file, " Title: Dune Error: no dbid found")

	files := refusedFiles(config.MediaTypeMovie)
	if len(files) != 1 || files[0].Filepath != file || files[0].reason() != "wrong runtime" {
		t.Fatalf("refused = %+v", files)
	}

	r := gin.New()
	r.POST("/r", HandleRefusedFilesRetry)
	r.GET("/p", func(c *gin.Context) { setClientSession(c, adminAccess) }, adminPageRefusedFiles)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/p", nil))

	if b := w.Body.String(); !strings.Contains(b, "Dune (tt0142032).mkv") ||
		!strings.Contains(b, "The runtime doesn&#39;t fit") || strings.Contains(b, "gone.mkv") {
		t.Error("the page doesn't list the refused file, or lists a missing one")
	}

	req := httptest.NewRequest(http.MethodPost, "/r", strings.NewReader(
		url.Values{"type": {strconv.Itoa(int(config.MediaTypeMovie))}, "file": {file}}.Encode(),
	))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusSeeOther || len(refusedFiles(config.MediaTypeMovie)) != 0 {
		t.Error("still refused after Try again")
	}
}
