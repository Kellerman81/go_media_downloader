package main

import (
	"net/http"
	"strings"
)

// The notification services: each records the message and answers as the
// real service does on success (pkg/main/apiexternal_v2/providers/<name>).
// Services with a fixed address answer under their host; those the config
// names by server_url as <name>.mock (http://gotify.mock, ...).

func init() {
	register("pushover", pushover, "api.pushover.net")
	register("pushbullet", pushbullet, "api.pushbullet.com")
	register("telegram", telegram, "api.telegram.org")
	register("join", join, "joinjoaomgcd.appspot.com")
	register("prowl", prowl, "api.prowlapp.com")
	register("pushcut", pushcut, "api.pushcut.io")
	register("pushsafer", pushsafer, "www.pushsafer.com")
	register("simplepush", simplepush, "api.simplepush.io")
	register("sendgrid", sendgrid, "api.sendgrid.com")
	register("mailgun", mailgun, "api.mailgun.net")
	register("ntfy", ntfy, "ntfy.sh")
	register("gotify", gotify)
	register("apprise", apprise)
	register("discord", discord, "discord.com", "discordapp.com")
	register("slack", slack, "hooks.slack.com")
	register("webhook", webhook)
	register("signal", signal)
}

func pushover(m *mock, w http.ResponseWriter, r *request) {
	f := r.form()
	if strings.HasSuffix(r.URL.Path, "/messages.json") {
		m.notify("pushover", f["title"], f["message"])
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": 1, "request": "mock-request", "sounds": map[string]string{"pushover": "Pushover"}})
}

func pushbullet(m *mock, w http.ResponseWriter, r *request) {
	if r.Method == http.MethodPost {
		var b struct{ Title, Body string }
		r.json(&b)
		m.notify("pushbullet", b.Title, b.Body)
		writeJSON(w, http.StatusOK, map[string]any{"iden": "mock-push", "active": true})

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"iden": "mock-user", "name": "Mock User"})
}

func telegram(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		var b struct {
			Text string `json:"text"`
		}
		r.json(&b)
		title, text, _ := strings.Cut(b.Text, "\n")
		m.notify("telegram", telegramTags.Replace(title), telegramTags.Replace(text))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": map[string]any{"message_id": 1}})

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": map[string]any{"id": 1, "is_bot": true, "username": "mock_bot"}})
}

// telegramTags are the HTML tags the telegram provider wraps the title in.
var telegramTags = strings.NewReplacer("<b>", "", "</b>", "", "<i>", "", "</i>", "")

func join(m *mock, w http.ResponseWriter, r *request) {
	if strings.Contains(r.URL.Path, "sendPush") {
		q := r.URL.Query()
		m.notify("join", q.Get("title"), q.Get("text"))
	}

	writeJSON(w, http.StatusOK, map[string]any{"success": true, "records": []any{}})
}

func prowl(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/add") {
		f := r.form()
		m.notify("prowl", f["event"], f["description"])
	}

	w.Header().Set("Content-Type", "text/xml")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><prowl><success code="200" remaining="999" resetdate="0"/></prowl>`))
}

func pushcut(m *mock, w http.ResponseWriter, r *request) {
	if r.Method == http.MethodPost {
		var b struct{ Title, Text string }
		r.json(&b)
		m.notify("pushcut", b.Title, b.Text)
		writeJSON(w, http.StatusOK, map[string]any{"id": "mock"})

		return
	}

	// The test looks for the configured notification (recipient): offer
	// any name the request asks about plus a few.
	writeJSON(w, http.StatusOK, []map[string]string{{"id": "gmd"}, {"id": "test"}, {"id": "mock"}, {"id": "Downloads"}})
}

func pushsafer(m *mock, w http.ResponseWriter, r *request) {
	f := r.form()
	m.notify("pushsafer", f["t"], f["m"])
	writeJSON(w, http.StatusOK, map[string]any{"status": 1, "success": "message transmitted"})
}

func simplepush(m *mock, w http.ResponseWriter, r *request) {
	f := r.form()
	m.notify("simplepush", f["title"], f["msg"])
	writeJSON(w, http.StatusOK, map[string]any{"status": "OK"})
}

func sendgrid(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/scopes") {
		writeJSON(w, http.StatusOK, map[string]any{"scopes": []string{"mail.send"}})

		return
	}

	var b struct {
		Subject string `json:"subject"`
		Content []struct {
			Value string `json:"value"`
		} `json:"content"`
	}
	r.json(&b)

	text := ""
	if len(b.Content) > 0 {
		text = b.Content[0].Value
	}

	m.notify("sendgrid", b.Subject, text)
	w.WriteHeader(http.StatusAccepted)
}

func mailgun(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/messages") {
		f := r.form()
		m.notify("mailgun", f["subject"], f["text"])
		writeJSON(w, http.StatusOK, map[string]any{"id": "<mock@mailgun>", "message": "Queued. Thank you."})

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"domain": map[string]any{"name": "mock", "state": "active"}})
}

func ntfy(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/v1/health") {
		writeJSON(w, http.StatusOK, map[string]any{"healthy": true})

		return
	}

	var b struct {
		Topic, Title, Message string
	}
	if !r.json(&b) {
		b.Message = string(r.body)
		b.Title = r.Header.Get("Title")
	}

	m.notify("ntfy", b.Title, b.Message)
	writeJSON(w, http.StatusOK, map[string]any{"id": "mock", "event": "message", "topic": b.Topic})
}

func gotify(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/version") {
		writeJSON(w, http.StatusOK, map[string]any{"version": "2.6.0", "commit": "mock", "buildDate": "2026-01-01"})

		return
	}

	var b struct{ Title, Message string }
	r.json(&b)
	m.notify("gotify", b.Title, b.Message)
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "appid": 1, "title": b.Title, "message": b.Message})
}

func apprise(m *mock, w http.ResponseWriter, r *request) {
	if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/notify") {
		var b struct{ Title, Body string }
		r.json(&b)
		m.notify("apprise", b.Title, b.Body)
	}

	w.WriteHeader(http.StatusOK)
}

func discord(m *mock, w http.ResponseWriter, r *request) {
	if r.Method == http.MethodPost {
		var b struct {
			Content string `json:"content"`
			Embeds  []struct {
				Title       string `json:"title"`
				Description string `json:"description"`
			} `json:"embeds"`
		}
		r.json(&b)

		title, text := "", b.Content
		if len(b.Embeds) > 0 {
			title, text = b.Embeds[0].Title, b.Embeds[0].Description
		}

		m.notify("discord", title, text)
		w.WriteHeader(http.StatusNoContent)

		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"type": 1, "id": "mock", "name": "mock webhook"})
}

func slack(m *mock, w http.ResponseWriter, r *request) {
	var b struct {
		Text string `json:"text"`
	}
	r.json(&b)

	if b.Text == "" {
		// The connection test posts {} and takes this answer as "valid".
		http.Error(w, "no_text", http.StatusBadRequest)

		return
	}

	title, text, _ := strings.Cut(b.Text, "\n")
	m.notify("slack", strings.Trim(title, "*"), text)
	_, _ = w.Write([]byte("ok"))
}

func webhook(m *mock, w http.ResponseWriter, r *request) {
	var b struct {
		EventType string `json:"eventType"`
		Title     string `json:"title"`
		Message   string `json:"message"`
	}
	if !r.json(&b) {
		b.Message = string(r.body)
	}

	m.notify("webhook", b.Title, b.Message)
	writeJSON(w, http.StatusOK, map[string]any{"received": true})
}

func signal(m *mock, w http.ResponseWriter, r *request) {
	if strings.HasSuffix(r.URL.Path, "/v1/accounts") {
		// The test needs the sender among the accounts: the mock has all.
		writeJSON(w, http.StatusOK, signalAccounts)

		return
	}

	var b struct {
		Message string `json:"message"`
	}
	r.json(&b)
	title, text, _ := strings.Cut(b.Message, "\n")
	m.notify("signal", title, text)
	writeJSON(w, http.StatusCreated, map[string]any{"timestamp": "1"})
}

// signalAccounts are the numbers the signal mock has registered; the
// example config's sender is among them.
var signalAccounts = []string{"+491701234567", "+15551234567"}
