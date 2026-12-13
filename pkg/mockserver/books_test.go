package main

import (
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
)

func TestAudnex(t *testing.T) {
	m := newTestMock(t)

	var book struct {
		ASIN    string `json:"asin"`
		Runtime int    `json:"runtimeLengthMin"`
		Series  struct {
			Name string `json:"name"`
		} `json:"seriesPrimary"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.audnex.us/books/MOCK770001?region=us", ""), &book)
	if book.ASIN != audiobookASIN || book.Runtime != 180 || book.Series.Name != "The Mock Tapes" {
		t.Fatalf("book = %+v", book)
	}

	var chapters struct {
		Runtime  int `json:"runtimeLengthMs"`
		Chapters []struct {
			Start  int `json:"startOffsetMs"`
			Length int `json:"lengthMs"`
		} `json:"chapters"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.audnex.us/books/MOCK770001/chapters", ""), &chapters)
	last := chapters.Chapters[len(chapters.Chapters)-1]
	if len(chapters.Chapters) != 5 || last.Start+last.Length != chapters.Runtime {
		t.Fatalf("chapters do not add up: %+v", chapters)
	}

	var authors []struct {
		ASIN string `json:"asin"`
	}
	decode(t, call(t, m, http.MethodGet, "http://api.audnex.us/authors?name=parker+example", ""), &authors)
	if len(authors) != 1 || authors[0].ASIN != authorASIN {
		t.Fatalf("authors = %+v", authors)
	}
	decode(t, call(t, m, http.MethodGet, "http://api.audnex.us/authors?name=nobody", ""), &authors)
	if len(authors) != 0 {
		t.Fatalf("unknown author found: %+v", authors)
	}

	if w := call(t, m, http.MethodGet, "http://api.audnex.us/books/B000000000", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown book: status %d", w.Code)
	}
}

func TestGoodreads(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodGet, "https://www.goodreads.com/search/index.xml?q=mock", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("missing key: status %d", w.Code)
	}

	w := call(t, m, http.MethodGet, "https://www.goodreads.com/search/index.xml?key=k&q=Mock+Manuscript", "")
	var search struct {
		XMLName xml.Name `xml:"GoodreadsResponse"`
		Titles  []string `xml:"search>results>work>best_book>title"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &search); err != nil || len(search.Titles) != 1 || search.Titles[0] != "The Mock Manuscript" {
		t.Fatalf("search = %+v, %v\n%s", search, err, w.Body)
	}

	w = call(t, m, http.MethodGet, "https://www.goodreads.com/book/isbn/9780000770010?key=k", "")
	var book struct {
		ID     int    `xml:"book>id"`
		Series string `xml:"book>series_works>series_work>series>title"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &book); err != nil || book.ID != 770001 || book.Series != "Mock Chronicles" {
		t.Fatalf("book = %+v, %v\n%s", book, err, w.Body)
	}

	w = call(t, m, http.MethodGet, "https://www.goodreads.com/author/list/770001?format=xml&key=k", "")
	if !strings.Contains(w.Body.String(), `<books start="1" end="1" total="1">`) {
		t.Fatalf("author books:\n%s", w.Body)
	}

	if w := call(t, m, http.MethodGet, "https://www.goodreads.com/book/show/1.xml?key=k", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown book: status %d", w.Code)
	}
}
