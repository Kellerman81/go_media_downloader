package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// hostHeader carries the host a redirected request was meant for (set by
// pkg/main's mock transport, apiexternal_v2/base.MockHostHeader).
const hostHeader = "X-Gmd-Mock-Host"

type mockOptions struct {
	downloads string        // finished downloads go here ("" = report only)
	sample    string        // content of a finished video file
	complete  time.Duration // time a download takes
}

// service answers the requests of one impersonated service.
type service struct {
	name    string
	handler func(m *mock, w http.ResponseWriter, r *request)
}

// request is an incoming request with its body read.
type request struct {
	*http.Request
	host string // the host it was meant for, without port
	port string
	body []byte
}

type mock struct {
	opt  mockOptions
	mu   sync.Mutex
	log  []logEntry
	msgs []message
	dls  *downloads
	// session ids and tokens handed out (transmission, qbittorrent, deluge)
	sessions map[string]bool
	servers  mediaServers
}

// logEntry is one handled request.
type logEntry struct {
	Time    time.Time `json:"time"`
	Service string    `json:"service"`
	Method  string    `json:"method"`
	Host    string    `json:"host"`
	URI     string    `json:"uri"`
	Status  int       `json:"status"`
	Body    string    `json:"body,omitempty"`
}

// message is a notification or mail that arrived.
type message struct {
	Time    time.Time `json:"time"`
	Service string    `json:"service"`
	Title   string    `json:"title"`
	Text    string    `json:"text"`
}

const maxLog = 1000

func newMock(opt mockOptions) *mock {
	if opt.complete <= 0 {
		opt.complete = 20 * time.Second
	}

	return &mock{opt: opt, dls: newDownloads(opt), sessions: map[string]bool{}}
}

// statusWriter keeps the status code for the log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}

	return s.ResponseWriter.Write(b)
}

func (m *mock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	full := r.Header.Get(hostHeader)
	if full == "" {
		full = r.Host
	}

	if full == "" || strings.HasPrefix(r.URL.Path, "/_mock") && r.Header.Get(hostHeader) == "" {
		m.dashboard(w, r)

		return
	}

	host, port, err := net.SplitHostPort(full)
	if err != nil {
		host = full
	}

	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	r.Body = io.NopCloser(bytes.NewReader(body))

	req := &request{Request: r, host: strings.ToLower(host), port: port, body: body}
	sw := &statusWriter{ResponseWriter: w}

	svc := m.route(req)
	if svc == nil {
		http.Error(sw, "not mocked: "+full+r.URL.Path, http.StatusNotFound)
		m.record("?", req, sw.status)

		return
	}

	svc.handler(m, sw, req)
	m.record(svc.name, req, sw.status)
}

// route finds the service of a request: by the known host of a public
// service, else by the first label of a "<service>.mock" host.
func (m *mock) route(r *request) *service {
	if s, ok := services[r.host]; ok {
		return s
	}

	for suffix, s := range hostSuffixes {
		if strings.HasSuffix(r.host, suffix) {
			return s
		}
	}

	if name, ok := strings.CutSuffix(r.host, ".mock"); ok {
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			name = name[i+1:]
		}

		if s, ok := services[name]; ok {
			return s
		}
	}

	return nil
}

// services by host or by the name of a "<name>.mock" host; filled by the
// register calls of the service files.
var (
	services     = map[string]*service{}
	hostSuffixes = map[string]*service{}
)

// register adds a service under its name and the hosts it answers for.
func register(name string, handler func(m *mock, w http.ResponseWriter, r *request), hosts ...string) {
	s := &service{name: name, handler: handler}
	services[name] = s

	for _, h := range hosts {
		if strings.HasPrefix(h, ".") {
			hostSuffixes[h] = s

			continue
		}

		services[h] = s
	}
}

func (m *mock) record(svc string, r *request, status int) {
	body := string(r.body)
	if len(body) > 2000 {
		body = body[:2000] + "…"
	}

	e := logEntry{
		Time: time.Now(), Service: svc, Method: r.Method, Host: r.Header.Get(hostHeader),
		URI: r.URL.RequestURI(), Status: status, Body: body,
	}
	if e.Host == "" {
		e.Host = r.Host
	}

	m.mu.Lock()
	m.log = append(m.log, e)
	if len(m.log) > maxLog {
		m.log = m.log[len(m.log)-maxLog:]
	}
	m.mu.Unlock()

	log.Printf("%-12s %d %s %s%s", svc, status, r.Method, e.Host, e.URI)
}

// notify records a message that arrived.
func (m *mock) notify(svc, title, text string) {
	m.mu.Lock()
	m.msgs = append(m.msgs, message{Time: time.Now(), Service: svc, Title: title, Text: text})
	if len(m.msgs) > maxLog {
		m.msgs = m.msgs[len(m.msgs)-maxLog:]
	}
	m.mu.Unlock()

	log.Printf("%-12s message %q", svc, title)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeXML(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(v)
}

// form is the request's form values: query plus a urlencoded or multipart
// body.
func (r *request) form() map[string]string {
	_ = r.ParseMultipartForm(32 << 20)
	if r.Form == nil {
		_ = r.ParseForm()
	}

	out := map[string]string{}
	for k, v := range r.Form {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}

	return out
}

// json decodes the body into v; false when it isn't JSON.
func (r *request) json(v any) bool {
	return json.Unmarshal(r.body, v) == nil
}
