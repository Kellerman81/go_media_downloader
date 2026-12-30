package base

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// TestMockTransport: a request to another host reaches the mock with its
// path and query, its host and scheme in the headers; loopback addresses
// and the mock itself stay untouched.
func TestMockTransport(t *testing.T) {
	var got *http.Request

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = io.WriteString(w, "mock")
	}))
	defer srv.Close()

	mock, _ := url.Parse(srv.URL)
	c := &http.Client{Transport: &mockTransport{next: http.DefaultTransport, mock: mock}}

	resp, err := c.Get("https://api.themoviedb.org/3/movie/550?api_key=k")
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if got == nil || got.URL.Path != "/3/movie/550" || got.URL.RawQuery != "api_key=k" ||
		got.Header.Get(
			MockHostHeader,
		) != "api.themoviedb.org" || got.Header.Get(MockSchemeHeader) != "https" {
		t.Fatalf("redirected request: %+v", got)
	}

	items := []string{
		"http://localhost:9090/x",
		"http://127.0.0.1:3003/x",
		"http://[::1]:80/x",
		srv.URL + "/x",
	}
	for itemIndex := range items {
		u := items[itemIndex]
		p, _ := url.Parse(u)
		if redirectToMock(p, mock) {
			t.Errorf("%s goes to the mock", u)
		}
	}

	values := []string{
		"http://sabnzbd.mock:8080/api",
		"http://192.168.1.59:8080/",
		"https://api.trakt.tv/",
	}
	for valueIndex := range values {
		u := values[valueIndex]
		p, _ := url.Parse(u)
		if !redirectToMock(p, mock) {
			t.Errorf("%s doesn't go to the mock", u)
		}
	}

	if parseMockURL("") != nil || parseMockURL("nonsense") != nil ||
		parseMockURL("http://127.0.0.1:9800") == nil {
		t.Error("parseMockURL")
	}
}
