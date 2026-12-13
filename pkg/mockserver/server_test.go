package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// call sends a request as pkg/main's mock transport does: to the mock, with
// the host it was meant for in the header.
func call(t *testing.T, m *mock, method, target, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(hostHeader, req.Host)
	req.Host = "127.0.0.1:9800"

	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}

	w := httptest.NewRecorder()
	m.ServeHTTP(w, req)

	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()

	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

func newTestMock(t *testing.T) *mock {
	t.Helper()

	return newMock(mockOptions{downloads: t.TempDir(), complete: time.Hour})
}

func TestRoute(t *testing.T) {
	m := newTestMock(t)

	for host, want := range map[string]string{
		"api.themoviedb.org": "tmdb",
		"sabnzbd.mock":       "sabnzbd",
		"my.sabnzbd.mock":    "sabnzbd",
		"indexer.mock":       "indexer",
		"hooks.slack.com":    "slack",
		"unknown.example":    "",
		"nothing.mock":       "",
	} {
		s := m.route(&request{host: host})

		got := ""
		if s != nil {
			got = s.name
		}

		if got != want {
			t.Errorf("route(%s) = %q, want %q", host, got, want)
		}
	}
}

func TestServeHTTPRecordsAndRejectsUnknown(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodGet, "http://unknown.example/x", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown host: status %d, want 404", w.Code)
	}

	call(t, m, http.MethodPost, "http://api.pushover.net/1/messages.json", "title=Hi&message=There",
		"Content-Type", "application/x-www-form-urlencoded")

	if len(m.log) != 2 || m.log[0].Service != "?" || m.log[1].Service != "pushover" {
		t.Errorf("log = %+v", m.log)
	}

	if len(m.msgs) != 1 || m.msgs[0].Title != "Hi" || m.msgs[0].Text != "There" {
		t.Errorf("messages = %+v", m.msgs)
	}
}

func TestDashboard(t *testing.T) {
	m := newTestMock(t)
	m.notify("gotify", "Title <b>", "Text")
	m.dls.add("sabnzbd", "Some.Release", "movies", "http://x/y.nzb", 0)

	srv := httptest.NewServer(m)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/_mock")
	if err != nil {
		t.Fatal(err)
	}

	body, _ := io.ReadAll(res.Body)
	res.Body.Close()

	for _, want := range []string{"Title &lt;b&gt;", "Some.Release", "sabnzbd"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("dashboard lacks %q", want)
		}
	}

	res, err = http.Post(srv.URL+"/_mock/reset", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	if len(m.msgs) != 0 || len(m.dls.list) != 0 {
		t.Errorf("reset left %d messages, %d downloads", len(m.msgs), len(m.dls.list))
	}
}
