package main

import (
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"time"
)

// dashboard answers /_mock (the page), /_mock/requests, /_mock/messages,
// /_mock/downloads (JSON) and POST /_mock/reset.
func (m *mock) dashboard(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	reqs := slices.Clone(m.log)
	msgs := slices.Clone(m.msgs)
	m.mu.Unlock()

	m.dls.mu.Lock()
	dls := slices.Clone(m.dls.list)
	m.dls.mu.Unlock()

	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "/_mock/requests":
		writeJSON(w, http.StatusOK, reqs)

		return
	case "/_mock/messages":
		writeJSON(w, http.StatusOK, msgs)

		return
	case "/_mock/mediaservers":
		writeJSON(w, http.StatusOK, m.mediaSnapshot())

		return
	case "/_mock/downloads":
		for _, d := range dls {
			m.dls.progress(d)
		}

		writeJSON(w, http.StatusOK, dls)

		return
	case "/_mock/reset":
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)

			return
		}

		m.mu.Lock()
		m.log, m.msgs = nil, nil
		m.mu.Unlock()
		m.dls.mu.Lock()
		m.dls.list = nil
		m.dls.mu.Unlock()
		m.servers.mu.Lock()
		m.servers.state = nil
		m.servers.mu.Unlock()
		http.Redirect(w, r, "/_mock", http.StatusSeeOther)

		return
	case "", "/_mock":
	default:
		http.NotFound(w, r)

		return
	}

	var b strings.Builder

	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="5">
<title>go_media_downloader mock</title><style>
body{font:14px system-ui,sans-serif;margin:1.5rem;color:#222}h2{margin-top:1.5rem}
table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #ddd;padding:.25rem .5rem;text-align:left;vertical-align:top}
td.u{font-family:monospace;word-break:break-all}.e{color:#b00}.ok{color:#080}.muted{color:#777}
</style></head><body><h1>go_media_downloader mock server</h1>
<form method="post" action="/_mock/reset"><button>Clear everything</button>
<span class="muted"> refreshes every 5 s · JSON: <a href="/_mock/requests">requests</a>, <a href="/_mock/messages">messages</a>, <a href="/_mock/downloads">downloads</a>, <a href="/_mock/mediaservers">media servers</a></span></form>`)

	fmt.Fprintf(&b, "<h2>Messages (%d)</h2><table><tr><th>Time</th><th>Service</th><th>Title</th><th>Text</th></tr>", len(msgs))

	for i := len(msgs) - 1; i >= 0 && i >= len(msgs)-100; i-- {
		x := msgs[i]
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>",
			x.Time.Format(time.TimeOnly), esc(x.Service), esc(x.Title), esc(x.Text))
	}

	fmt.Fprintf(&b, "</table><h2>Downloads (%d)</h2><table><tr><th>Added</th><th>Client</th><th>Name</th><th>Category</th><th>State</th><th>Folder</th></tr>", len(dls))

	for i := len(dls) - 1; i >= 0; i-- {
		d := dls[i]
		state := fmt.Sprintf("%.0f%%", 100*m.dls.progress(d))

		if m.dls.done(d) {
			state = `<span class="ok">complete</span>`
		}

		fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td class=u>%s</td></tr>",
			d.Added.Format(time.TimeOnly), esc(d.Client), esc(d.Name), esc(d.Category), state, esc(d.Path))
	}

	fmt.Fprintf(&b, "</table><h2>Requests (last %d)</h2><table><tr><th>Time</th><th>Service</th><th>Status</th><th>Request</th></tr>", min(len(reqs), 300))

	for i := len(reqs) - 1; i >= 0 && i >= len(reqs)-300; i-- {
		x := reqs[i]

		cls := ""
		if x.Status >= 400 || x.Service == "?" {
			cls = ` class="e"`
		}

		fmt.Fprintf(&b, "<tr%s><td>%s</td><td>%s</td><td>%d</td><td class=u>%s %s%s</td></tr>",
			cls, x.Time.Format(time.TimeOnly), esc(x.Service), x.Status, esc(x.Method), esc(x.Host), esc(x.URI))
	}

	b.WriteString("</table></body></html>")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func esc(s string) string { return html.EscapeString(s) }
