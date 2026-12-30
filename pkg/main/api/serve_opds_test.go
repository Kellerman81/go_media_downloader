package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"net/http"
	"strings"
	"testing"
)

func TestOPDS(t *testing.T) {
	f := clientTestData(t)
	admin := basicHeader(DefaultUsername, "adminpass")

	if w := f.do(t, http.MethodGet, "/opds", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("without login: %d", w.Code)
	}

	w := f.do(t, http.MethodGet, "/opds", nil, admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/opds/group/book_B"`) ||
		!strings.Contains(
			w.Body.String(),
			"Recently added",
		) || strings.ContainsRune(w.Body.String(), trOpen) {
		t.Fatalf("root: %d %s", w.Code, w.Body)
	}

	w = f.do(t, http.MethodGet, "/opds/group/book_B", nil, admin)
	body := w.Body.String()

	wants := []string{
		"<title>Novel</title>",
		"<name>Writer</name>",
		`href="/opds/file/51/novel.epub"`,
		`type="application/epub+zip"`,
		`href="/opds/cover/1"`,
		"A story",
		"<opensearch:totalResults>1<",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(body, want) {
			t.Errorf("group feed lacks %s: %s", want, body)
		}
	}

	// Comics: their group, in the search and recently added, downloads.
	w = f.do(t, http.MethodGet, "/opds/group/comic_C", nil, admin)
	items := []string{
		"<title>Saga #2</title>",
		`href="/opds/file/c61/saga%202.cbz"`,
		`type="application/vnd.comicbook+zip"`,
		`href="/opds/cover/c1"`,
		"<dc:publisher>Image<",
		"urn:gmd:comic:1",
	}
	for itemIndex := range items {
		want := items[itemIndex]
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("comic feed lacks %s: %s", want, w.Body)
		}
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/search?q=saga",
		nil,
		admin,
	); !strings.Contains(
		w.Body.String(),
		"<title>Saga #2</title>",
	) ||
		strings.Contains(w.Body.String(), "Novel") {
		t.Errorf("comic search: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/new",
		nil,
		admin,
	); !strings.Contains(
		w.Body.String(),
		"Saga #2",
	) ||
		!strings.Contains(w.Body.String(), "Novel") {
		t.Errorf("recently added: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/file/c61/saga%202.cbz",
		nil,
		admin,
	); w.Code != http.StatusOK ||
		w.Body.String() != "data of saga 2.cbz" {
		t.Errorf("comic download: %d %q", w.Code, w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/file/c61/x.cbz",
		nil,
		basicHeader("anna", "Secret1234"),
	); w.Code != http.StatusNotFound {
		t.Errorf("anna downloads the comic: %d", w.Code)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/search?q=nov",
		nil,
		admin,
	); !strings.Contains(
		w.Body.String(),
		"<title>Novel</title>",
	) {
		t.Errorf("search: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/search?q=nothing",
		nil,
		admin,
	); strings.Contains(
		w.Body.String(),
		"<entry>",
	) {
		t.Errorf("search without hits: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/authors",
		nil,
		admin,
	); !strings.Contains(
		w.Body.String(),
		"<title>Writer</title>",
	) {
		t.Errorf("authors: %s", w.Body)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/file/51/novel.epub",
		nil,
		admin,
	); w.Code != http.StatusOK ||
		w.Body.String() != "data of novel.epub" {
		t.Fatalf("download: %d %q", w.Code, w.Body)
	}

	// The group's disable_download covers the reader apps too.
	if g := config.GetSettingsMedia("book_B"); g != nil {
		g.DisableDownload = true

		w := f.do(t, http.MethodGet, "/opds/file/51/novel.epub", nil, admin)

		g.DisableDownload = false

		if w.Code != http.StatusNotFound {
			t.Errorf("download with disable_download: %d", w.Code)
		}
	} else {
		t.Error("no group book_B")
	}

	// anna has no book group.
	anna := basicHeader("anna", "Secret1234")
	if w := f.do(
		t,
		http.MethodGet,
		"/opds/file/51/novel.epub",
		nil,
		anna,
	); w.Code != http.StatusNotFound {
		t.Fatalf("anna downloads: %d", w.Code)
	}

	if w := f.do(
		t,
		http.MethodGet,
		"/opds/new",
		nil,
		anna,
	); strings.Contains(
		w.Body.String(),
		"Novel",
	) {
		t.Fatalf("anna sees the book: %s", w.Body)
	}
}
