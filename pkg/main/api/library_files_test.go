package api

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func getAs(s *Session, h gin.HandlerFunc, params ...string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("session", s)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	for iteration := 0; iteration+1 < len(params); iteration += 2 {
		c.Params = append(c.Params, gin.Param{Key: params[iteration], Value: params[iteration+1]})
	}

	h(c)

	return w
}

// TestLibraryDownload: only with the download feature and only files of
// the account's groups; albums come as one ZIP.
func TestLibraryDownload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestDataWith(
		t,
		config.MediaConfig{
			Movies: append(mediaGroup("EN"), mediaGroup("DE")...),
			Series: mediaGroup("X"),
			Music:  mediaGroup("Music"),
		},
	)

	dir := t.TempDir()
	nameList := []string{"01.flac", "02.flac"}
	for elementIndex := range nameList {
		loc := filepath.Join(dir, nameList[elementIndex])
		if err := os.WriteFile(loc, []byte("track "+nameList[elementIndex]), 0o644); err != nil {
			t.Fatal(err)
		}

		if elementIndex == 0 {
			if err := database.ExecNErr(
				"update movie_files set location = ? where id = 12",
				&loc,
			); err != nil {
				t.Fatal(err)
			}
		}
	}

	items := []string{
		"insert into dbalbums (id, title) values (1, 'Album')",
		"insert into albums (id, dbalbum_id, listname) values (1, 1, 'Music List')",
		"insert into album_files (id, album_id, dbalbum_id, location, track_number) values (1, 1, 1, '" + filepath.Join(
			dir,
			"01.flac",
		) +
			"', 1), (2, 1, 1, '" + filepath.Join(
			dir,
			"02.flac",
		) + "', 2)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	plain := &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	loader := &Session{
		UserID:   "anna",
		Role:     database.RoleUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureDownload},
	}

	if w := getAs(
		plain,
		HandleLibraryDownload,
		"type",
		"movie",
		"id",
		"12",
	); w.Code != http.StatusForbidden {
		t.Errorf("without the feature: %d", w.Code)
	}

	if w := getAs(
		loader,
		HandleLibraryDownload,
		"type",
		"movie",
		"id",
		"11",
	); w.Code != http.StatusNotFound {
		t.Errorf("file of another group: %d", w.Code)
	}

	if w := getAs(
		loader,
		HandleLibraryDownload,
		"type",
		"movie",
		"id",
		"12",
	); w.Code != http.StatusOK ||
		w.Body.String() != "track 01.flac" ||
		w.Header().Get("Content-Disposition") != `attachment; filename=01.flac` {
		t.Errorf("download: %d %q %q", w.Code, w.Body, w.Header().Get("Content-Disposition"))
	}

	// The album's group is checked by kind: a movie group's list doesn't open it.
	if w := getAs(
		loader,
		HandleLibraryDownloadEntry,
		"type",
		"album",
		"id",
		"1",
	); w.Code != http.StatusNotFound {
		t.Errorf("album of a group the account doesn't have: %d", w.Code)
	}

	loader.Groups = append(loader.Groups, "music_Music")
	w := getAs(loader, HandleLibraryDownloadEntry, "type", "album", "id", "1")

	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "01.flac" ||
		zr.File[1].Name != "02.flac" {
		t.Fatalf("album ZIP: %d, %v", w.Code, err)
	}
}

// TestLibraryReport: an account with requestdelete reports a file once; an
// admin deletes it and the entry is searched again.
func TestLibraryReport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	plain := &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_DE"}}
	reporter := &Session{
		UserID:   "anna",
		Role:     database.RoleUser,
		Groups:   []string{"movie_DE"},
		Features: []string{database.FeatureRequestDelete},
	}
	form := url.Values{
		"type":   {"movie"},
		"id":     {"12"},
		"reason": {"language"},
		"note":   {strings.Repeat("ä", 501)},
	}

	if w := callAs(plain, HandleLibraryReport, form); w.Code != http.StatusForbidden {
		t.Errorf("without the feature: %d", w.Code)
	}

	if w := callAs(
		reporter,
		HandleLibraryReport,
		url.Values{"type": {"movie"}, "id": {"11"}},
	); w.Code != http.StatusNotFound {
		t.Errorf("file of another group: %d", w.Code)
	}

	if w := callAs(reporter, HandleLibraryReport, form); w.Code != http.StatusOK {
		t.Fatalf("report: %d %s", w.Code, w.Body)
	}

	if w := callAs(reporter, HandleLibraryReport, form); w.Code != http.StatusConflict {
		t.Errorf("second report: %d", w.Code)
	}

	reports := database.GetMediaReports()
	if len(reports) != 1 || reports[0].Reason != "language" || reports[0].Title != "de.mkv" {
		t.Fatalf("reports: %+v", reports)
	}

	// Cut by characters: MySQL refuses half of one.
	if reports[0].Note != strings.Repeat("ä", 500) {
		t.Errorf("note of %d bytes, valid %t", len(reports[0].Note), utf8.ValidString(reports[0].Note))
	}

	// The inbox links the reported file's entry in the Library.
	if out := renderComponentToString(
		renderReports("", ""),
	); !strings.Contains(
		out,
		`href="/library?group=movie_DE#movie/2"`,
	) {
		t.Errorf("report without a Library link: %s", out)
	}

	admin := &Session{UserID: DefaultUsername, Role: database.RoleAdmin}
	if w := callAs(
		admin,
		HandleReportResolve,
		url.Values{"id": {"1"}, "action": {"research"}},
	); w.Code != http.StatusOK {
		t.Fatalf("resolve: %d", w.Code)
	}

	if database.CountMediaReports() != 0 ||
		database.Getdatarow[int](false, "select count() from movie_files where id = 12") != 0 ||
		!database.Getdatarow[bool](false, "select missing from movies where id = 2") {
		t.Error("the file wasn't deleted, the report not closed or the movie not missing")
	}
}
