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

func TestRefusedFolder(t *testing.T) {
	root := t.TempDir()
	outer, imp := filepath.Join(root, "in"), filepath.Join(root, "in", "movies")
	refusedImportSetup(t, imp, filepath.Join(outer, "library"))

	tests := map[string]string{
		filepath.Join(imp, "Dune", "sub", "a.mkv"):       filepath.Join(imp, "Dune"),
		filepath.Join(outer, "Dune", "a.mkv"):            filepath.Join(outer, "Dune"),
		filepath.Join(imp, "a.mkv"):                      "", // its folder is the import path
		filepath.Join(outer, "library", "Dune", "a.mkv"): "", // a library inside the import path
		filepath.Join(root, "else", "a.mkv"):             "",
		filepath.Join(imp, "..", "..", "x", "a.mkv"):     "",
	}
	for file, want := range tests {
		if got := refusedFolder(config.MediaTypeMovie, file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

// TestRefusedFilesDelete: only listed files go, the folder only as shown.
func TestRefusedFilesDelete(t *testing.T) {
	gin.SetMode(gin.TestMode)

	imp := filepath.Join(t.TempDir(), "in", "movies")
	refusedImportSetup(t, imp, t.TempDir())
	t.Cleanup(func() { refusedImports = nil })

	add := func(name string, refused bool) string {
		t.Helper()

		file := filepath.Join(imp, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		if refused {
			if err := database.ExecNErr(
				"insert into movie_file_unmatcheds (listname, filepath, parsed_data, last_checked) values ('structure', ?, ' Error: wrong runtime', datetime('now','localtime'))",
				&file,
			); err != nil {
				t.Fatal(err)
			}
		}

		return file
	}
	there := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}

	r := gin.New()
	r.GET("/d", HandleRefusedFilesDeleteForm)
	r.POST("/d", HandleRefusedFilesDelete)

	typ := strconv.Itoa(int(config.MediaTypeMovie))
	del := func(file, folder string) string {
		req := httptest.NewRequest(http.MethodPost, "/d", strings.NewReader(
			url.Values{"type": {typ}, "file": {file}, "folder": {folder}}.Encode(),
		))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		where, _ := url.QueryUnescape(w.Header().Get("Location"))

		return where
	}

	one, sub, nfo := add("One/one.mkv", true), add("Two/cd1/two.mkv", true), add("Two/two.nfo", false)
	loose, other := add("loose.mkv", true), add("Other/other.mkv", false)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/d?type="+typ+"&file="+url.QueryEscape(sub), nil))

	if b := w.Body.String(); !strings.Contains(b, "two.nfo") || !strings.Contains(b, "(2 files") ||
		!strings.Contains(b, `value="`+filepath.Join(imp, "Two")+`"`) {
		t.Errorf("confirmation: %s", b)
	}

	if got := del(other, ""); !strings.Contains(got, errRefusedGone.Error()) || !there(other) {
		t.Errorf("a file that isn't refused: %s", got)
	}

	for _, folder := range []string{imp, filepath.Dir(other), filepath.Dir(sub)} {
		if got := del(sub, folder); !strings.Contains(got, errRefusedFolder.Error()) || !there(folder) {
			t.Errorf("folder %s: %s", folder, got)
		}
	}

	refusedImports = []*refusedImport{{file: sub}}

	if got := del(sub, filepath.Join(imp, "Two")); !strings.Contains(got, errRefusedBusy.Error()) || !there(sub) {
		t.Errorf("while importing: %s", got)
	}

	refusedImports = nil

	// The file alone: its emptied folder goes too, the import path stays.
	if got := del(one, ""); !strings.Contains(got, "?deleted=") || there(filepath.Dir(one)) || !there(imp) {
		t.Errorf("file: %s", got)
	}

	if got := del(loose, ""); !strings.Contains(got, "?deleted=") || there(loose) || !there(imp) {
		t.Errorf("loose file: %s", got)
	}

	if got := del(sub, filepath.Join(imp, "Two")); !strings.Contains(got, "?deleted=") || there(nfo) || !there(other) {
		t.Errorf("folder: %s", got)
	}

	if n := database.Getdatarow[uint](false, "select count() from movie_file_unmatcheds"); n != 0 {
		t.Errorf("%d rows left on the list", n)
	}
}
