package main

import (
	"encoding/xml"
	"net/http"
	"strings"
)

// The book catalog: one invented book (OpenLibrary, Goodreads) and one
// audiobook (Audible, Audnex) with its author, series and chapters.

const (
	audiobookASIN = "MOCK770001"
	authorASIN    = "MOCKA77001"
)

func init() {
	register("openlibrary", openLibrary, "openlibrary.org")
	register("audible", audible, "api.audible.com")
	register("audnex", audnex, "api.audnex.us")
	register("goodreads", goodreads, "www.goodreads.com", "goodreads.com")
}

func openLibrary(_ *mock, w http.ResponseWriter, r *request) {
	if r.Method != http.MethodGet || r.URL.Path != "/search.json" {
		notFound(w, map[string]string{"error": "not found"})
		return
	}

	docs := []map[string]any{}
	q := r.URL.Query()
	if matches("The Mock Manuscript", q.Get("q")) && matches("Ada Placeholder", q.Get("author")) {
		docs = append(docs, map[string]any{
			"key": "/works/OL770001W", "title": "The Mock Manuscript",
			"author_name": []string{"Ada Placeholder"}, "first_publish_year": 2021,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"docs": docs, "numFound": len(docs)})
}

func audible(_ *mock, w http.ResponseWriter, r *request) {
	if r.Method != http.MethodGet || r.URL.Path != "/1.0/catalog/products" {
		notFound(w, map[string]string{"message": "not found"})
		return
	}

	products := []map[string]any{}
	q := r.URL.Query()
	if matches("The Mock Recording", q.Get("keywords")) && matches("Parker Example", q.Get("author")) {
		products = append(products, map[string]any{
			"asin": "MOCK770001", "title": "The Mock Recording", "subtitle": "A test audiobook",
			"authors":            []map[string]string{{"name": "Parker Example"}},
			"narrators":          []map[string]string{{"name": "Robin Sample"}},
			"runtime_length_min": 180, "release_date": "2022-01-19", "language": "english",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": products, "total_results": len(products)})
}

// ---- Audnex: /books/{asin}[/chapters], /authors/{asin}[/books], /authors?name=

func audnexBook() map[string]any {
	return map[string]any{
		"asin": audiobookASIN, "title": "The Mock Recording", "subtitle": "A test audiobook",
		"description":      "<p>A narrator reads the requests of a test suite aloud.</p>",
		"summary":          "A narrator reads the requests of a test suite aloud.",
		"image":            "https://m.media-amazon.com/images/I/mock770001.jpg",
		"runtimeLengthMin": 180, "releaseDate": "2022-01-19T00:00:00.000Z", "language": "english",
		"publisherName": "Mock Audio", "isbn": "9780000770017", "region": "us", "rating": "4.4",
		"authors":       []map[string]string{{"asin": authorASIN, "name": "Parker Example"}},
		"narrators":     []map[string]string{{"name": "Robin Sample"}},
		"seriesPrimary": map[string]string{"asin": "MOCKS77001", "name": "The Mock Tapes", "position": "1"},
		"genres":        []map[string]string{{"asin": "MOCKG1", "name": "Mystery", "type": "genre"}},
	}
}

func audnex(_ *mock, w http.ResponseWriter, r *request) {
	missing := map[string]any{"statusCode": 404, "error": "Not Found", "message": "Item not available"}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")

	switch {
	case r.Method != http.MethodGet:
		notFound(w, missing)
	case len(parts) == 2 && parts[0] == "books" && parts[1] == audiobookASIN:
		writeJSON(w, http.StatusOK, audnexBook())
	case len(parts) == 3 && parts[0] == "books" && parts[1] == audiobookASIN && parts[2] == "chapters":
		chapters := []map[string]any{}
		for i, title := range []string{"Opening Credits", "Chapter 1", "Chapter 2", "Chapter 3", "End Credits"} {
			length := 2_670_000
			if i == 0 || i == 4 {
				length = 30_000
			}
			chapters = append(chapters, map[string]any{"title": title, "startOffsetMs": chapterStart(i), "lengthMs": length})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"asin": audiobookASIN, "runtimeLengthMs": 10_800_000, "chapters": chapters,
		})
	case len(parts) == 1 && parts[0] == "authors":
		hits := []map[string]string{}
		if matches("Parker Example", r.URL.Query().Get("name")) {
			hits = append(hits, map[string]string{"asin": authorASIN, "name": "Parker Example"})
		}
		writeJSON(w, http.StatusOK, hits)
	case len(parts) == 2 && parts[0] == "authors" && parts[1] == authorASIN:
		writeJSON(w, http.StatusOK, map[string]any{
			"asin": authorASIN, "name": "Parker Example", "region": "us",
			"description": "Parker Example writes audiobooks for test suites.",
			"image":       "https://m.media-amazon.com/images/I/mocka77001.jpg",
		})
	case len(parts) == 3 && parts[0] == "authors" && parts[1] == authorASIN && parts[2] == "books":
		b := audnexBook()
		writeJSON(w, http.StatusOK, map[string]any{
			"asin": authorASIN, "name": "Parker Example",
			"books": []map[string]any{{
				"asin": b["asin"], "title": b["title"], "subtitle": b["subtitle"], "image": b["image"],
				"runtimeLengthMin": b["runtimeLengthMin"], "releaseDate": b["releaseDate"],
				"authors": b["authors"], "narrators": b["narrators"], "seriesPrimary": b["seriesPrimary"],
			}},
		})
	default:
		notFound(w, missing)
	}
}

// chapterStart is where chapter i of the mock audiobook starts (ms).
func chapterStart(i int) int {
	switch i {
	case 0:
		return 0
	case 4:
		return 10_770_000
	default:
		return 30_000 + (i-1)*2_670_000
	}
}

// ---- Goodreads (XML, key=): search, book by id or ISBN, author, author
// books, series. The book is OpenLibrary's: The Mock Manuscript.

type grAuthor struct {
	ID   int    `xml:"id"`
	Name string `xml:"name"`
}

type grBestBook struct {
	ID       int      `xml:"id"`
	Title    string   `xml:"title"`
	Author   grAuthor `xml:"author"`
	ImageURL string   `xml:"image_url"`
}

const grImage = "https://images.gr-assets.com/books/770001.jpg"

func goodreads(_ *mock, w http.ResponseWriter, r *request) {
	q := r.URL.Query()
	if q.Get("key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Invalid API key."))
		return
	}

	type resp struct {
		XMLName xml.Name `xml:"GoodreadsResponse"`
		Inner   any
	}
	author := grAuthor{ID: 770001, Name: "Ada Placeholder"}
	best := grBestBook{ID: 770001, Title: "The Mock Manuscript", Author: author, ImageURL: grImage}
	path := strings.TrimSuffix(r.URL.Path, ".xml")

	switch {
	case path == "/search/index":
		type work struct {
			Year int        `xml:"original_publication_year"`
			Best grBestBook `xml:"best_book"`
		}
		var works []work
		if matches("The Mock Manuscript", q.Get("q")) || matches("Ada Placeholder", q.Get("q")) {
			works = append(works, work{Year: 2021, Best: best})
		}
		writeXML(w, http.StatusOK, resp{Inner: struct {
			XMLName xml.Name `xml:"search"`
			Works   []work   `xml:"results>work"`
		}{Works: works}})
	case path == "/book/show/770001" || path == "/book/isbn/9780000770010":
		type seriesWork struct {
			Position string `xml:"user_position"`
			ID       int    `xml:"series>id"`
			Title    string `xml:"series>title"`
		}
		writeXML(w, http.StatusOK, resp{Inner: struct {
			XMLName    xml.Name     `xml:"book"`
			ID         int          `xml:"id"`
			Title      string       `xml:"title"`
			Plain      string       `xml:"title_without_series"`
			ISBN       string       `xml:"isbn"`
			ISBN13     string       `xml:"isbn13"`
			ImageURL   string       `xml:"image_url"`
			Year       int          `xml:"publication_year"`
			Month      int          `xml:"publication_month"`
			Day        int          `xml:"publication_day"`
			Publisher  string       `xml:"publisher"`
			Lang       string       `xml:"language_code"`
			Desc       string       `xml:"description"`
			Rating     string       `xml:"average_rating"`
			Ratings    int          `xml:"ratings_count"`
			Pages      int          `xml:"num_pages"`
			Authors    []grAuthor   `xml:"authors>author"`
			SeriesWork []seriesWork `xml:"series_works>series_work"`
		}{
			ID: 770001, Title: "The Mock Manuscript (Mock Chronicles, #1)", Plain: "The Mock Manuscript",
			ISBN: "000077001X", ISBN13: "9780000770010", ImageURL: grImage, Year: 2021, Month: 4, Day: 1,
			Publisher: "Mock Press", Lang: "eng", Desc: "A manuscript that only exists in tests.",
			Rating: "4.10", Ratings: 77, Pages: 320, Authors: []grAuthor{author},
			SeriesWork: []seriesWork{{Position: "1", ID: 770001, Title: "Mock Chronicles"}},
		}})
	case path == "/author/show/770001":
		writeXML(w, http.StatusOK, resp{Inner: struct {
			XMLName xml.Name `xml:"author"`
			ID      int      `xml:"id"`
			Name    string   `xml:"name"`
			Image   string   `xml:"image_url"`
			About   string   `xml:"about"`
			Works   int      `xml:"works_count"`
			Born    string   `xml:"born_at"`
		}{ID: 770001, Name: "Ada Placeholder", Image: grImage, About: "Writes books for test suites.", Works: 1, Born: "1980/01/01"}})
	case path == "/author/list/770001":
		type book struct {
			ID     int    `xml:"id"`
			ISBN13 string `xml:"isbn13"`
			Title  string `xml:"title"`
			Image  string `xml:"image_url"`
			Year   int    `xml:"publication_year"`
		}
		writeXML(w, http.StatusOK, resp{Inner: struct {
			XMLName xml.Name `xml:"author"`
			ID      int      `xml:"id"`
			Name    string   `xml:"name"`
			Books   struct {
				Start int    `xml:"start,attr"`
				End   int    `xml:"end,attr"`
				Total int    `xml:"total,attr"`
				Book  []book `xml:"book"`
			} `xml:"books"`
		}{ID: 770001, Name: "Ada Placeholder", Books: struct {
			Start int    `xml:"start,attr"`
			End   int    `xml:"end,attr"`
			Total int    `xml:"total,attr"`
			Book  []book `xml:"book"`
		}{1, 1, 1, []book{{770001, "9780000770010", "The Mock Manuscript", grImage, 2021}}}}})
	case path == "/series/770001":
		type seriesWork struct {
			Position string     `xml:"user_position"`
			WorkID   int        `xml:"work>id"`
			Best     grBestBook `xml:"work>best_book"`
		}
		writeXML(w, http.StatusOK, resp{Inner: struct {
			XMLName xml.Name     `xml:"series"`
			ID      int          `xml:"id"`
			Title   string       `xml:"title"`
			Desc    string       `xml:"description"`
			Count   int          `xml:"series_works_count"`
			Works   []seriesWork `xml:"series_works>series_work"`
		}{ID: 770001, Title: "Mock Chronicles", Desc: "Books that only exist in tests.", Count: 1,
			Works: []seriesWork{{Position: "1", WorkID: 770001, Best: best}}}})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<error>Page not found</error>"))
	}
}
