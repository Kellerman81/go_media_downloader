package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// The download clients, each under "<name>.mock" (the downloader's
// hostname in the config): SABnzbd, NZBGet, qBittorrent, Transmission (and
// Vuze, which speaks its RPC), Deluge, rTorrent and aria2. They accept any
// credentials, keep what they were given in the shared download list and
// report it as downloading until -complete has passed, then as finished
// (pkg/main/apiexternal_v2/providers/<name>).

func init() {
	register("sabnzbd", sabnzbd)
	register("nzbget", nzbget)
	register("qbittorrent", qbittorrent)
	register("transmission", transmission)
	register("vuze", transmission)
	register("deluge", deluge)
	register("rtorrent", rtorrent)
	register("aria2", aria2)
}

// ---- SABnzbd: GET /api?mode=...&output=json

func sabnzbd(m *mock, w http.ResponseWriter, r *request) {
	f := r.form()

	switch f["mode"] {
	case "addurl", "addfile", "addlocalfile":
		name := f["nzbname"]
		if name == "" && f["mode"] == "addurl" {
			name = nameOfSource(f["name"])
		}

		if name == "" && r.MultipartForm != nil {
			for _, fh := range r.MultipartForm.File {
				if len(fh) > 0 {
					name = strings.TrimSuffix(fh[0].Filename, ".nzb")
				}
			}
		}

		dl := m.dls.add("sabnzbd", name, f["cat"], f["name"], 0)
		dl.ID = "SABnzbd_nzo_" + dl.Hash[:12]
		writeJSON(w, http.StatusOK, map[string]any{"status": true, "nzo_ids": []string{dl.ID}})
	case "queue":
		if f["name"] == "delete" {
			m.dls.remove("sabnzbd", f["value"])
			writeJSON(w, http.StatusOK, map[string]any{"status": true})

			return
		}

		var slots []map[string]any

		for i, dl := range m.dls.of("sabnzbd") {
			if m.dls.done(dl) {
				continue
			}

			left, eta := m.dls.left(dl)
			status := "Downloading"

			if dl.Paused {
				status = "Paused"
			}

			slots = append(slots, map[string]any{
				"index": i, "nzo_id": dl.ID, "filename": dl.Name, "cat": dl.Category, "status": status,
				"mb": mb(dl.Size), "mbleft": mb(left), "size": gb(dl.Size), "sizeleft": gb(left),
				"percentage": fmt.Sprintf("%.0f", 100*m.dls.progress(dl)), "timeleft": hms(eta), "eta": "unknown",
				"priority": "Normal", "kbpersec": "10240.00",
			})
		}

		writeJSON(w, http.StatusOK, map[string]any{"queue": map[string]any{
			"version": "4.5.1", "status": "Downloading", "paused": false, "noofslots": len(slots),
			"speedlimit": "100", "speedlimit_abs": "", "diskspace1": "500.00", "diskspace2": "500.00",
			"timeleft": "0:00:00", "mb": "0", "mbleft": "0", "kbpersec": "10240.00", "slots": nonNil(slots),
		}})
	case "history":
		if f["name"] == "delete" {
			m.dls.remove("sabnzbd", f["value"])
			writeJSON(w, http.StatusOK, map[string]any{"status": true})

			return
		}

		var slots []map[string]any

		for _, dl := range m.dls.of("sabnzbd") {
			if !m.dls.done(dl) {
				continue
			}

			slots = append(slots, map[string]any{
				"nzo_id": dl.ID, "name": dl.Name, "category": dl.Category, "status": "Completed",
				"fail_message": "", "storage": dl.Path, "bytes": dl.Size,
			})
		}

		writeJSON(w, http.StatusOK, map[string]any{"history": map[string]any{"noofslots": len(slots), "slots": nonNil(slots)}})
	case "get_config":
		writeJSON(w, http.StatusOK, map[string]any{"config": map[string]any{
			"misc": map[string]any{"complete_dir": m.dls.root(), "download_dir": m.dls.root() + "/incomplete"},
		}})
	case "version":
		writeJSON(w, http.StatusOK, map[string]any{"version": "4.5.1"})
	case "get_cats":
		writeJSON(w, http.StatusOK, map[string]any{"categories": []string{"*", "movies", "tv", "audio", "books"}})
	default:
		// pause, resume, change_cat, priority, ...
		writeJSON(w, http.StatusOK, map[string]any{"status": true})
	}
}

// ---- NZBGet: POST /jsonrpc {"method","params","id"}

func nzbget(m *mock, w http.ResponseWriter, r *request) {
	var call struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
		ID     any               `json:"id"`
	}
	if !r.json(&call) {
		// The URL form /jsonrpc/<method> without a body.
		call.Method = r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
	}

	param := func(i int, v any) {
		if i < len(call.Params) {
			_ = json.Unmarshal(call.Params[i], v)
		}
	}

	var result any

	switch call.Method {
	case "version":
		result = "24.3"
	case "append":
		var file, content, cat string
		var paused bool

		param(0, &file)
		param(1, &content)
		param(2, &cat)
		param(5, &paused)

		source := content
		if !strings.HasPrefix(content, "http") {
			if b, err := base64.StdEncoding.DecodeString(content); err == nil {
				source = nzbName(string(b))
			}
		}

		// The NZB's own name first: NZBGet's file name may be the URL's.
		name := ""
		if strings.HasPrefix(source, "name=") {
			name = nameOfSource(source)
		}

		if name == "" {
			name = strings.TrimSuffix(file, ".nzb")
		}

		dl := m.dls.add("nzbget", name, cat, source, 0)
		dl.Paused = paused
		dl.ID = itoa(dl.Num)
		result = dl.Num
	case "listgroups":
		var out []map[string]any

		for _, dl := range m.dls.of("nzbget") {
			if m.dls.done(dl) {
				continue
			}

			left, _ := m.dls.left(dl)
			status := "DOWNLOADING"

			if dl.Paused {
				status = "PAUSED"
			}

			out = append(out, map[string]any{
				"NZBID": dl.Num, "NZBFilename": dl.Name + ".nzb", "NZBName": dl.Name, "Category": dl.Category,
				"FileSizeMB": dl.Size >> 20, "RemainingSizeMB": left >> 20, "PausedSizeMB": 0, "Status": status,
			})
		}

		result = nonNil(out)
	case "history":
		var out []map[string]any

		for _, dl := range m.dls.of("nzbget") {
			if m.dls.done(dl) {
				out = append(out, map[string]any{
					"NZBID": dl.Num, "Name": dl.Name, "Category": dl.Category, "Status": "SUCCESS/ALL",
					"DestDir": dl.Path, "FileSizeMB": dl.Size >> 20,
				})
			}
		}

		result = nonNil(out)
	case "editqueue":
		var cmd string
		var ids []int

		param(0, &cmd)
		param(3, &ids)

		for _, id := range ids {
			dl := m.dls.find("nzbget", itoa(id))
			switch {
			case dl == nil:
			case strings.Contains(cmd, "Delete"):
				m.dls.remove("nzbget", itoa(id))
			case strings.Contains(cmd, "Pause"):
				dl.Paused = true
			case strings.Contains(cmd, "Resume"):
				dl.Paused = false
			}
		}

		result = true
	case "status":
		result = map[string]any{"DownloadRate": 10 << 20, "RemainingSizeMB": 0, "ServerStandBy": false, "DownloadPaused": false}
	case "config":
		result = []map[string]string{{"Name": "DestDir", "Value": m.dls.root()}}
	default:
		result = true
	}

	writeJSON(w, http.StatusOK, map[string]any{"version": "1.1", "id": call.ID, "result": result})
}

// nzbName is the <meta type="name"> of an NZB.
func nzbName(nzb string) string {
	const open = `<meta type="name">`

	if i := strings.Index(nzb, open); i >= 0 {
		rest := nzb[i+len(open):]
		if j := strings.Index(rest, "<"); j >= 0 {
			return "name=" + rest[:j]
		}
	}

	return "upload"
}

// ---- qBittorrent: /api/v2/...

func qbittorrent(m *mock, w http.ResponseWriter, r *request) {
	path := r.URL.Path[strings.Index(r.URL.Path, "/api/v2/")+len("/api/v2"):]
	if !strings.Contains(r.URL.Path, "/api/v2/") {
		path = r.URL.Path
	}

	f := r.form()

	switch path {
	case "/auth/login":
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "mock-sid", Path: "/"})
		_, _ = w.Write([]byte("Ok."))
	case "/auth/logout":
		_, _ = w.Write([]byte("Ok."))
	case "/app/version":
		_, _ = w.Write([]byte("v5.0.2"))
	case "/app/webapiVersion":
		_, _ = w.Write([]byte("2.11.2"))
	case "/app/preferences":
		writeJSON(w, http.StatusOK, map[string]any{"save_path": m.dls.root(), "temp_path": m.dls.root() + "/incomplete"})
	case "/app/defaultSavePath":
		_, _ = w.Write([]byte(m.dls.root()))
	case "/transfer/info":
		writeJSON(w, http.StatusOK, map[string]any{"dl_info_speed": 10 << 20, "up_info_speed": 0, "connection_status": "connected"})
	case "/torrents/categories":
		writeJSON(w, http.StatusOK, map[string]any{})
	case "/torrents/add":
		urls := strings.Fields(f["urls"])
		if len(urls) == 0 && r.MultipartForm != nil {
			for _, fh := range r.MultipartForm.File {
				for _, h := range fh {
					urls = append(urls, "name="+strings.TrimSuffix(h.Filename, ".torrent"))
				}
			}
		}

		if len(urls) == 0 {
			_, _ = w.Write([]byte("Fails."))

			return
		}

		for _, u := range urls {
			dl := m.dls.add("qbittorrent", f["rename"], f["category"], u, 0)
			dl.Paused = f["paused"] == "true" || f["stopped"] == "true"
		}

		_, _ = w.Write([]byte("Ok."))
	case "/torrents/info":
		hashes := strings.Split(strings.ToLower(f["hashes"]), "|")

		out := []map[string]any{}

		for _, dl := range m.dls.of("qbittorrent") {
			if f["hashes"] != "" && !contains(hashes, dl.Hash) {
				continue
			}

			if f["category"] != "" && f["category"] != dl.Category {
				continue
			}

			p := m.dls.progress(dl)
			left, eta := m.dls.left(dl)
			state := "downloading"

			switch {
			case p >= 1:
				state = "stalledUP"
			case dl.Paused:
				state = "pausedDL"
			}

			out = append(out, map[string]any{
				"hash": dl.Hash, "name": dl.Name, "size": dl.Size, "total_size": dl.Size, "progress": p,
				"state": state, "category": dl.Category, "save_path": m.dls.root(), "content_path": m.dls.folder(dl),
				"amount_left": left, "eta": eta, "dlspeed": 10 << 20, "added_on": dl.Added.Unix(), "num_seeds": 42,
			})
		}

		writeJSON(w, http.StatusOK, out)
	case "/torrents/delete":
		for _, h := range strings.Split(f["hashes"], "|") {
			m.dls.remove("qbittorrent", h)
		}
	case "/torrents/pause", "/torrents/stop", "/torrents/resume", "/torrents/start":
		for _, h := range strings.Split(f["hashes"], "|") {
			if dl := m.dls.find("qbittorrent", h); dl != nil {
				dl.Paused = strings.HasSuffix(path, "pause") || strings.HasSuffix(path, "stop")
			}
		}
	default:
		// setCategory, createCategory, setShareLimits, ...
		_, _ = w.Write([]byte("Ok."))
	}
}

// ---- Transmission: POST /transmission/rpc {"method","arguments"}

const transmissionSession = "mock-transmission-session"

func transmission(m *mock, w http.ResponseWriter, r *request) {
	if r.Header.Get("X-Transmission-Session-Id") != transmissionSession {
		w.Header().Set("X-Transmission-Session-Id", transmissionSession)
		http.Error(w, "409: Conflict", http.StatusConflict)

		return
	}

	var call struct {
		Method    string         `json:"method"`
		Arguments map[string]any `json:"arguments"`
		Tag       any            `json:"tag"`
	}
	r.json(&call)

	args := call.Arguments
	out := map[string]any{}

	switch call.Method {
	case "torrent-add":
		source, _ := args["filename"].(string)
		if source == "" {
			source = "upload"
		}

		dl := m.dls.add("transmission", "", "", source, 0)
		dl.Paused, _ = args["paused"].(bool)
		dl.ID = itoa(dl.Num)
		out["torrent-added"] = map[string]any{"id": dl.Num, "hashString": dl.Hash, "name": dl.Name}
	case "torrent-get":
		var list []map[string]any

		for _, dl := range m.dls.of("transmission") {
			if !idsMatch(args["ids"], dl) {
				continue
			}

			p := m.dls.progress(dl)
			left, eta := m.dls.left(dl)
			status := 4 // downloading

			switch {
			case p >= 1:
				status = 6 // seeding
			case dl.Paused:
				status = 0
			}

			list = append(list, map[string]any{
				"id": dl.Num, "hashString": dl.Hash, "name": dl.Name, "status": status, "percentDone": p,
				"totalSize": dl.Size, "leftUntilDone": left, "eta": eta, "error": 0, "errorString": "",
				"downloadDir": m.dls.root(), "rateDownload": 10 << 20, "addedDate": dl.Added.Unix(),
				"isFinished": p >= 1, "labels": []string{},
			})
		}

		out["torrents"] = nonNil(list)
	case "torrent-remove":
		for _, dl := range m.dls.of("transmission") {
			if idsMatch(args["ids"], dl) {
				m.dls.remove("transmission", dl.ID)
			}
		}
	case "torrent-stop", "torrent-start", "torrent-start-now":
		for _, dl := range m.dls.of("transmission") {
			if idsMatch(args["ids"], dl) {
				dl.Paused = call.Method == "torrent-stop"
			}
		}
	case "session-get":
		out = map[string]any{"version": "4.0.6 (mock)", "rpc-version": 17, "download-dir": m.dls.root()}
	case "session-stats":
		out = map[string]any{"downloadSpeed": 10 << 20, "uploadSpeed": 0, "torrentCount": len(m.dls.of("transmission"))}
	case "free-space":
		out = map[string]any{"path": args["path"], "size-bytes": int64(500) << 30}
	}

	writeJSON(w, http.StatusOK, map[string]any{"result": "success", "arguments": out, "tag": call.Tag})
}

// idsMatch reports whether a Transmission "ids" argument (absent, a
// number, a hash or a list of them) selects a download.
func idsMatch(ids any, dl *download) bool {
	switch v := ids.(type) {
	case nil:
		return true
	case []any:
		for _, id := range v {
			if idsMatch(id, dl) {
				return true
			}
		}

		return false
	case float64:
		return int(v) == dl.Num
	case string:
		return v == "recently-active" || strings.EqualFold(v, dl.Hash) || v == itoa(dl.Num)
	}

	return false
}

// ---- Deluge: POST /json {"method","params","id"}

func deluge(m *mock, w http.ResponseWriter, r *request) {
	var call struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
		ID     any               `json:"id"`
	}
	r.json(&call)

	str := func(i int) string {
		var s string
		if i < len(call.Params) {
			_ = json.Unmarshal(call.Params[i], &s)
		}

		return s
	}

	var result any = true

	switch call.Method {
	case "auth.login":
		http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "mock-deluge", Path: "/"})
	case "web.get_hosts":
		result = [][]any{{"mockhost", "127.0.0.1", 58846, "Online"}}
	case "web.get_host_status":
		result = []any{"mockhost", "Online", "2.1.1"}
	case "daemon.info", "daemon.get_version":
		result = "2.1.1"
	case "core.add_torrent_magnet", "core.add_torrent_url", "core.add_torrent_file":
		source := str(0)
		if call.Method == "core.add_torrent_file" {
			source = "name=" + strings.TrimSuffix(source, ".torrent")
		}

		dl := m.dls.add("deluge", "", "", source, 0)
		result = dl.Hash
	case "core.get_enabled_plugins":
		result = []string{"Label"}
	case "label.get_labels":
		result = []string{"movies", "tv", "music", "books"}
	case "label.set_torrent":
		if dl := m.dls.find("deluge", str(0)); dl != nil {
			dl.Category = str(1)
		}
	case "core.get_torrents_status", "web.update_ui":
		torrents := map[string]any{}

		for _, dl := range m.dls.of("deluge") {
			p := m.dls.progress(dl)
			_, eta := m.dls.left(dl)
			state := "Downloading"

			switch {
			case p >= 1:
				state = "Seeding"
			case dl.Paused:
				state = "Paused"
			}

			torrents[dl.Hash] = map[string]any{
				"hash": dl.Hash, "name": dl.Name, "state": state, "progress": 100 * p, "message": "OK",
				"total_size": dl.Size, "eta": eta, "save_path": m.dls.root(), "label": dl.Category,
				"download_payload_rate": 10 << 20, "is_finished": p >= 1,
			}
		}

		result = torrents
		if call.Method == "web.update_ui" {
			result = map[string]any{"torrents": torrents, "connected": true}
		}
	case "core.get_torrent_status":
		if dl := m.dls.find("deluge", str(0)); dl != nil {
			result = map[string]any{"hash": dl.Hash, "name": dl.Name, "progress": 100 * m.dls.progress(dl)}
		} else {
			result = map[string]any{}
		}
	case "core.remove_torrent":
		result = m.dls.remove("deluge", str(0))
	case "core.pause_torrent", "core.resume_torrent":
		var hashes []string
		if len(call.Params) > 0 {
			_ = json.Unmarshal(call.Params[0], &hashes)
		}

		for _, h := range hashes {
			if dl := m.dls.find("deluge", h); dl != nil {
				dl.Paused = call.Method == "core.pause_torrent"
			}
		}
	case "core.get_config_value":
		result = m.dls.root()
	case "core.get_free_space":
		result = int64(500) << 30
	}

	writeJSON(w, http.StatusOK, map[string]any{"id": call.ID, "result": result, "error": nil})
}

// ---- rTorrent: XML-RPC POST /RPC2

func rtorrent(m *mock, w http.ResponseWriter, r *request) {
	method, params := parseXMLRPC(r.body)

	var result string

	switch method {
	case "system.api_version":
		result = "<value><i8>10</i8></value>"
	case "system.client_version":
		result = "<value><string>0.9.8</string></value>"
	case "load.start", "load.start_verbose", "load.raw_start", "load.normal", "load.verbose", "load.raw":
		source, label := "upload", ""

		if len(params) > 1 && method != "load.raw_start" && method != "load.raw" {
			source = params[1]
		}

		for _, p := range params {
			if v, ok := strings.CutPrefix(p, "d.custom1.set="); ok {
				label = v
			}
		}

		dl := m.dls.add("rtorrent", "", label, source, 0)
		dl.Paused = !strings.Contains(method, "start")
		result = "<value><i8>0</i8></value>"
	case "d.multicall2":
		var b strings.Builder

		b.WriteString("<value><array><data>")

		for _, dl := range m.dls.of("rtorrent") {
			p := m.dls.progress(dl)
			complete, active := 0, 1

			if p >= 1 {
				complete = 1
			}

			if dl.Paused {
				active = 0
			}

			fmt.Fprintf(&b, "<value><array><data><value><string>%s</string></value><value><string>%s</string></value>"+
				"<value><i8>%d</i8></value><value><i8>%d</i8></value><value><i8>%d</i8></value>"+
				"<value><string></string></value><value><i8>%d</i8></value></data></array></value>",
				strings.ToUpper(dl.Hash), esc(dl.Name), complete, int64(p*float64(dl.Size)), dl.Size, active)
		}

		b.WriteString("</data></array></value>")
		result = b.String()
	case "d.erase", "d.stop", "d.start", "d.close", "d.pause", "d.resume":
		if len(params) > 0 {
			if method == "d.erase" {
				m.dls.remove("rtorrent", params[0])
			} else if dl := m.dls.find("rtorrent", params[0]); dl != nil {
				dl.Paused = method == "d.stop" || method == "d.pause" || method == "d.close"
			}
		}

		result = "<value><i8>0</i8></value>"
	case "directory.default":
		result = "<value><string>" + esc(m.dls.root()) + "</string></value>"
	default:
		result = "<value><i8>0</i8></value>"
	}

	w.Header().Set("Content-Type", "text/xml")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><methodResponse><params><param>%s</param></params></methodResponse>`, result)
}

// parseXMLRPC is the method name and the scalar parameters of a
// methodCall, as text.
func parseXMLRPC(body []byte) (string, []string) {
	s := string(body)
	method := between(s, "<methodName>", "</methodName>")

	var params []string

	for _, p := range strings.Split(s, "<param>")[1:] {
		v := between(p, "<value>", "</value>")
		for _, t := range []string{"string", "i4", "i8", "int", "base64"} {
			if inner := between(v, "<"+t+">", "</"+t+">"); inner != "" {
				v = inner

				break
			}
		}

		if strings.HasPrefix(v, "<") {
			v = ""
		}

		params = append(params, unescapeXML(v))
	}

	return method, params
}

func between(s, open, close string) string {
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}

	s = s[i+len(open):]
	if j := strings.Index(s, close); j >= 0 {
		return s[:j]
	}

	return ""
}

var xmlUnescaper = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#39;", "'", "&#34;", `"`)

func unescapeXML(s string) string { return xmlUnescaper.Replace(s) }

// ---- aria2: POST /jsonrpc {"jsonrpc":"2.0","id","method","params":["token:..", ...]}

func aria2(m *mock, w http.ResponseWriter, r *request) {
	var call struct {
		ID     any               `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	r.json(&call)

	// The secret token comes first when set; drop it.
	params := call.Params
	if len(params) > 0 && strings.HasPrefix(string(params[0]), `"token:`) {
		params = params[1:]
	}

	status := func(dl *download) map[string]any {
		p := m.dls.progress(dl)
		st := "active"

		switch {
		case p >= 1:
			st = "complete"
		case dl.Paused:
			st = "paused"
		}

		return map[string]any{
			"gid": dl.ID, "status": st, "totalLength": fmt.Sprint(dl.Size),
			"completedLength": fmt.Sprint(int64(p * float64(dl.Size))), "downloadSpeed": fmt.Sprint(10 << 20),
			"infoHash": dl.Hash, "dir": m.dls.root(), "errorCode": "0", "errorMessage": "",
			"bittorrent": map[string]any{"info": map[string]any{"name": dl.Name}},
			"files":      []map[string]any{{"path": m.dls.folder(dl) + "/" + dl.Name, "length": fmt.Sprint(dl.Size)}},
		}
	}

	list := func(want func(*download) bool) []map[string]any {
		out := []map[string]any{}

		for _, dl := range m.dls.of("aria2") {
			if want(dl) {
				out = append(out, status(dl))
			}
		}

		return out
	}

	gidParam := func() string {
		var gid string
		if len(params) > 0 {
			_ = json.Unmarshal(params[0], &gid)
		}

		return gid
	}

	var result any = "OK"

	switch call.Method {
	case "aria2.getVersion":
		result = map[string]any{"version": "1.37.0", "enabledFeatures": []string{"BitTorrent", "Metalink"}}
	case "aria2.addUri", "aria2.addTorrent":
		var uris []string
		var opts map[string]any

		if len(params) > 0 {
			_ = json.Unmarshal(params[0], &uris)
		}

		if len(params) > 1 {
			_ = json.Unmarshal(params[1], &opts)
		}

		source := "upload"
		if len(uris) > 0 {
			source = uris[0]
		}

		dl := m.dls.add("aria2", "", "", source, 0)
		dl.ID = dl.Hash[:16]
		dl.Paused = fmt.Sprint(opts["pause"]) == "true"
		result = dl.ID
	case "aria2.tellActive":
		result = list(func(dl *download) bool { return !m.dls.done(dl) && !dl.Paused })
	case "aria2.tellWaiting":
		result = list(func(dl *download) bool { return !m.dls.done(dl) && dl.Paused })
	case "aria2.tellStopped":
		result = list(func(dl *download) bool { return m.dls.done(dl) })
	case "aria2.tellStatus":
		if dl := m.dls.find("aria2", gidParam()); dl != nil {
			result = status(dl)
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": call.ID,
				"error": map[string]any{"code": 1, "message": "GID " + gidParam() + " is not found"}})

			return
		}
	case "aria2.remove", "aria2.forceRemove", "aria2.removeDownloadResult":
		m.dls.remove("aria2", gidParam())
		result = gidParam()
	case "aria2.pause", "aria2.forcePause", "aria2.unpause":
		if dl := m.dls.find("aria2", gidParam()); dl != nil {
			dl.Paused = call.Method != "aria2.unpause"
		}

		result = gidParam()
	case "aria2.getGlobalStat":
		result = map[string]any{"downloadSpeed": fmt.Sprint(10 << 20), "numActive": "0", "numWaiting": "0", "numStopped": "0"}
	case "aria2.getGlobalOption":
		result = map[string]any{"dir": m.dls.root()}
	}

	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": result})
}

// ---- helpers

func mb(b int64) string { return fmt.Sprintf("%.2f", float64(b)/(1<<20)) }

func gb(b int64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

func hms(sec int) string { return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}

	return false
}

// nonNil keeps an empty list a JSON array instead of null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}
