package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSABnzbd(t *testing.T) {
	m := newTestMock(t)

	var added struct {
		Status bool     `json:"status"`
		IDs    []string `json:"nzo_ids"`
	}
	decode(t, call(t, m, http.MethodGet,
		"http://sabnzbd.mock:8080/api?mode=addurl&output=json&cat=movies&name=http%3A%2F%2Fx%2Fy.nzb%3Fname%3DMovie.2021&nzbname=Movie.2021", ""), &added)

	if !added.Status || len(added.IDs) != 1 {
		t.Fatalf("addurl = %+v", added)
	}

	var queue struct {
		Queue struct {
			Slots []struct {
				ID       string `json:"nzo_id"`
				Filename string `json:"filename"`
				MB       string `json:"mb"`
			} `json:"slots"`
		} `json:"queue"`
	}
	decode(t, call(t, m, http.MethodGet, "http://sabnzbd.mock:8080/api?mode=queue&output=json", ""), &queue)

	if len(queue.Queue.Slots) != 1 || queue.Queue.Slots[0].ID != added.IDs[0] || queue.Queue.Slots[0].Filename != "Movie.2021" {
		t.Fatalf("queue = %+v", queue)
	}

	m.dls.of("sabnzbd")[0].Added = time.Now().Add(-2 * time.Hour)

	var history struct {
		History struct {
			Slots []struct {
				ID     string `json:"nzo_id"`
				Status string `json:"status"`
			} `json:"slots"`
		} `json:"history"`
	}
	decode(t, call(t, m, http.MethodGet, "http://sabnzbd.mock:8080/api?mode=history&output=json", ""), &history)

	if len(history.History.Slots) != 1 || history.History.Slots[0].Status != "Completed" {
		t.Fatalf("history = %+v", history)
	}

	call(t, m, http.MethodGet, "http://sabnzbd.mock:8080/api?mode=history&name=delete&value="+added.IDs[0], "")

	if len(m.dls.of("sabnzbd")) != 0 {
		t.Error("delete left the download")
	}
}

func TestTransmissionSessionAndAdd(t *testing.T) {
	m := newTestMock(t)
	target := "http://transmission.mock:9091/transmission/rpc"
	body := `{"method":"torrent-add","arguments":{"filename":"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=X"}}`

	w := call(t, m, http.MethodPost, target, body)
	if w.Code != http.StatusConflict || w.Header().Get("X-Transmission-Session-Id") == "" {
		t.Fatalf("no session: status %d", w.Code)
	}

	session := w.Header().Get("X-Transmission-Session-Id")

	var res struct {
		Result    string `json:"result"`
		Arguments struct {
			Added struct {
				Hash string `json:"hashString"`
			} `json:"torrent-added"`
			Torrents []struct {
				Hash   string  `json:"hashString"`
				Status int     `json:"status"`
				Done   float64 `json:"percentDone"`
			} `json:"torrents"`
		} `json:"arguments"`
	}
	decode(t, call(t, m, http.MethodPost, target, body, "X-Transmission-Session-Id", session), &res)

	if res.Result != "success" || res.Arguments.Added.Hash != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("torrent-add = %+v", res)
	}

	decode(t, call(t, m, http.MethodPost, target, `{"method":"torrent-get","arguments":{"fields":["hashString"]}}`,
		"X-Transmission-Session-Id", session), &res)

	if len(res.Arguments.Torrents) != 1 || res.Arguments.Torrents[0].Status != 4 {
		t.Fatalf("torrent-get = %+v", res.Arguments.Torrents)
	}
}

func TestQBittorrent(t *testing.T) {
	m := newTestMock(t)

	w := call(t, m, http.MethodPost, "http://qbittorrent.mock:8080/api/v2/auth/login", "username=a&password=b",
		"Content-Type", "application/x-www-form-urlencoded")
	if w.Body.String() != "Ok." || !strings.Contains(w.Header().Get("Set-Cookie"), "SID=") {
		t.Fatalf("login: %q %q", w.Body.String(), w.Header().Get("Set-Cookie"))
	}

	w = call(t, m, http.MethodPost, "http://qbittorrent.mock:8080/api/v2/torrents/add",
		"urls=http%3A%2F%2Fx%2FSome.Release.torrent&category=tv", "Content-Type", "application/x-www-form-urlencoded")
	if w.Body.String() != "Ok." {
		t.Fatalf("add: %q", w.Body.String())
	}

	var list []struct {
		Name     string  `json:"name"`
		State    string  `json:"state"`
		Category string  `json:"category"`
		Progress float64 `json:"progress"`
	}
	decode(t, call(t, m, http.MethodGet, "http://qbittorrent.mock:8080/api/v2/torrents/info", ""), &list)

	if len(list) != 1 || list[0].Name != "Some.Release" || list[0].Category != "tv" || list[0].State != "downloading" {
		t.Fatalf("info = %+v", list)
	}
}

func TestRTorrentMulticall(t *testing.T) {
	m := newTestMock(t)
	add := `<?xml version="1.0"?><methodCall><methodName>load.start_verbose</methodName><params>` +
		`<param><value><string></string></value></param>` +
		`<param><value><string>magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&amp;dn=R</string></value></param>` +
		`<param><value><string>d.custom1.set=movies</string></value></param></params></methodCall>`
	call(t, m, http.MethodPost, "http://rtorrent.mock/RPC2", add)

	dls := m.dls.of("rtorrent")
	if len(dls) != 1 || dls[0].Name != "R" || dls[0].Category != "movies" || dls[0].Paused {
		t.Fatalf("downloads = %+v", dls)
	}

	w := call(t, m, http.MethodPost, "http://rtorrent.mock/RPC2",
		`<methodCall><methodName>d.multicall2</methodName><params></params></methodCall>`)
	if !strings.Contains(w.Body.String(), "<string>0123456789ABCDEF0123456789ABCDEF01234567</string>") {
		t.Errorf("multicall: %s", w.Body.String())
	}
}

func TestAria2(t *testing.T) {
	m := newTestMock(t)

	var add struct {
		Result string `json:"result"`
	}
	decode(t, call(t, m, http.MethodPost, "http://aria2.mock:6800/jsonrpc",
		`{"jsonrpc":"2.0","id":"1","method":"aria2.addUri","params":["token:s",["http://x/A.Release.nzb"],{"dir":"/d"}]}`), &add)

	if add.Result == "" {
		t.Fatal("no gid")
	}

	var active struct {
		Result []struct {
			GID    string `json:"gid"`
			Status string `json:"status"`
		} `json:"result"`
	}
	decode(t, call(t, m, http.MethodPost, "http://aria2.mock:6800/jsonrpc",
		`{"jsonrpc":"2.0","id":"2","method":"aria2.tellActive","params":["token:s",["gid","status"]]}`), &active)

	if len(active.Result) != 1 || active.Result[0].GID != add.Result || active.Result[0].Status != "active" {
		t.Fatalf("tellActive = %+v", active)
	}
}

func TestNZBGetAppendNamesFromNZB(t *testing.T) {
	m := newTestMock(t)

	// base64 of an NZB whose name is "From.The.NZB".
	nzb := `<nzb><head><meta type="name">From.The.NZB</meta></head></nzb>`
	b64 := "PG56Yj48aGVhZD48bWV0YSB0eXBlPSJuYW1lIj5Gcm9tLlRoZS5OWkI8L21ldGE+PC9oZWFkPjwvbnpiPg=="

	if !strings.Contains(nzbName(nzb), "From.The.NZB") {
		t.Fatalf("nzbName = %s", nzbName(nzb))
	}

	var res struct {
		Result int `json:"result"`
	}
	decode(t, call(t, m, http.MethodPost, "http://nzbget.mock:6789/jsonrpc",
		`{"method":"append","params":["url.nzb","`+b64+`","movies",0,false,false,"",0,"SCORE",null],"id":1}`), &res)

	dl := m.dls.find("nzbget", itoa(res.Result))
	if dl == nil || dl.Name != "From.The.NZB" {
		t.Fatalf("download = %+v", dl)
	}
}
