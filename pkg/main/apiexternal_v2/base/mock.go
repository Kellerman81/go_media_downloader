package base

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// MockServerEnv names the environment variable with the address of a mock
// server (pkg/mockserver, e.g. http://127.0.0.1:9800). When set, every
// outgoing HTTP request goes there instead of to its host, which travels
// in MockHostHeader: the program runs against the mock as against the live
// services. Requests to loopback addresses (the program itself, local
// tools) and to the mock stay as they are. Meant for test systems only.
const MockServerEnv = "GMD_MOCK_SERVER"

// MockHostHeader carries the host (with port) a request was meant for;
// MockSchemeHeader its scheme.
const (
	MockHostHeader   = "X-Gmd-Mock-Host"
	MockSchemeHeader = "X-Gmd-Mock-Scheme"
)

var mockURL = parseMockURL(os.Getenv(MockServerEnv))

func parseMockURL(v string) *url.URL {
	if v == "" {
		return nil
	}

	u, err := url.Parse(v)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}

	return u
}

func init() {
	if mockURL != nil {
		http.DefaultTransport = MockTransport(http.DefaultTransport)
	}
}

// MockServer is the mock server's address, "" when the program talks to
// the live services.
func MockServer() string {
	if mockURL == nil {
		return ""
	}

	return mockURL.String()
}

// MockTransport sends next's requests to the mock server when one is set;
// otherwise it is next.
func MockTransport(next http.RoundTripper) http.RoundTripper {
	if mockURL == nil {
		return next
	}

	return &mockTransport{next: next, mock: mockURL}
}

type mockTransport struct {
	next http.RoundTripper
	mock *url.URL
}

func (m *mockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !redirectToMock(req.URL, m.mock) {
		return m.next.RoundTrip(req)
	}

	r := req.Clone(req.Context())

	r.URL.Scheme = m.mock.Scheme
	r.URL.Host = m.mock.Host
	r.URL.Path = logger.JoinStrings(strings.TrimSuffix(m.mock.Path, "/"), req.URL.Path)

	if req.URL.RawPath != "" {
		r.URL.RawPath = logger.JoinStrings(strings.TrimSuffix(m.mock.Path, "/"), req.URL.RawPath)
	}

	r.Host = m.mock.Host
	r.Header.Set(MockHostHeader, req.URL.Host)
	r.Header.Set(MockSchemeHeader, req.URL.Scheme)

	return m.next.RoundTrip(r)
}

// redirectToMock reports whether a request to u goes to the mock: all but
// those to the mock itself and to loopback addresses.
func redirectToMock(u, mock *url.URL) bool {
	if u.Host == "" || strings.EqualFold(u.Host, mock.Host) {
		return false
	}

	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return false
	}

	ip := net.ParseIP(host)

	return ip == nil || !ip.IsLoopback()
}
