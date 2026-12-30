package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Incidents (/admin/incidents): problems the program noticed by itself - a
// folder low on space or not reachable (the storage check), an outside
// service that stopped answering (its requests paused after repeated
// failures) - with when they began and ended. Kept in config/incidents.json
// (90 days, at most 500). Connection problems are announced to the admins
// (event incident); storage ones go out as storage alerts.

const (
	incidentStorage    = "storage"
	incidentConnection = "connection"

	incidentsFile   = "incidents.json"
	incidentKeep    = 90 * 24 * time.Hour
	incidentMax     = 500
	incidentReopen  = 30 * time.Minute
	incidentsAdmURL = "/admin/incidents"
)

type incident struct {
	ID       int       `json:"id"`
	Kind     string    `json:"kind"`
	Subject  string    `json:"subject"`
	Severity string    `json:"severity"` // warning, critical
	Detail   string    `json:"detail"`
	Started  time.Time `json:"started"`
	LastSeen time.Time `json:"last_seen"`
	Ended    time.Time `json:"ended,omitzero"`
	Returns  int       `json:"returns,omitempty"` // came back soon after it ended
	// Muted is the severity the incident had when an admin muted it: no
	// more notifications for it unless it gets worse (warning to critical).
	Muted string `json:"muted,omitempty"`
}

func (i *incident) open() bool { return i.Ended.IsZero() }

type incidentStore struct {
	mu     sync.Mutex
	path   string // "" until loaded
	list   []incident
	nextID int
}

var incidents = &incidentStore{}

func init() {
	h := func(client string, open bool) {
		// Not on the request's goroutine: announcing may send requests itself.
		go func() {
			defer logger.HandlePanic()

			incidentConnectionChange(client, open, time.Now())
		}()
	}

	base.BreakerHook.Store(&h)
}

// loadLocked reads the file of the current config folder once.
func (s *incidentStore) loadLocked() {
	p := filepath.Join(filepath.Dir(config.Configfile), incidentsFile)
	if s.path == p {
		return
	}

	s.path, s.list, s.nextID = p, nil, 0

	b, err := os.ReadFile(p)
	if err == nil {
		_ = json.Unmarshal(b, &s.list)
	}

	items := s.list
	for itemIndex := range items {
		i := items[itemIndex]

		s.nextID = max(s.nextID, i.ID)
	}
}

// saveLocked drops old ended incidents and writes the file (not when the
// config folder doesn't exist).
func (s *incidentStore) saveLocked(now time.Time) {
	s.list = slices.DeleteFunc(
		s.list,
		func(i incident) bool { return !i.open() && now.Sub(i.Ended) > incidentKeep },
	)

	if extra := len(s.list) - incidentMax; extra > 0 {
		s.list = slices.Delete(s.list, 0, extra)
	}

	b, err := json.Marshal(s.list)
	if err != nil {
		return
	}

	tmp := logger.JoinStrings(s.path, ".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logger.Logtype("warn", 0).Err(err).Str("file", s.path).Msg("Incidents not saved")
		}

		return
	}

	if err := os.Rename(tmp, s.path); err != nil {
		logger.Logtype("warn", 0).Err(err).Str("file", s.path).Msg("Incidents not saved")
	}
}

func (s *incidentStore) find(kind, subject string, ok func(*incident) bool) *incident {
	for iteration := len(s.list) - 1; iteration >= 0; iteration-- {
		if i := &s.list[iteration]; i.Kind == kind && i.Subject == subject && ok(i) {
			return i
		}
	}

	return nil
}

// report records a problem: the open incident updated, one that ended less
// than incidentReopen ago opened again, or a new one (true).
func (s *incidentStore) report(kind, subject, severity, detail string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	i := s.find(
		kind,
		subject,
		func(i *incident) bool { return i.open() || now.Sub(i.Ended) < incidentReopen },
	)

	created := i == nil
	if created {
		s.nextID++

		s.list = append(s.list, incident{ID: s.nextID, Kind: kind, Subject: subject, Started: now})
		i = &s.list[len(s.list)-1]
	} else if !i.open() {
		i.Ended = time.Time{}
		i.Returns++
	}

	i.Severity, i.Detail, i.LastSeen = severity, detail, now

	s.saveLocked(now)

	return created
}

// severityRank orders the severities: warning below critical.
func severityRank(s string) int {
	if s == "warning" {
		return 1
	}

	return 2
}

// muted reports whether the open incident of a subject is muted at this
// severity or a worse one.
func (s *incidentStore) muted(kind, subject, severity string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	i := s.find(kind, subject, (*incident).open)

	return i != nil && i.Muted != "" && severityRank(severity) <= severityRank(i.Muted)
}

// setMuted mutes an open incident at its current severity, or unmutes it.
func (s *incidentStore) setMuted(id int, mute bool, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	for listIndex := range s.list {
		i := &s.list[listIndex]
		if i.ID != id || !i.open() {
			continue
		}

		i.Muted = ""
		if mute {
			i.Muted = i.Severity
		}

		s.saveLocked(now)

		return true
	}

	return false
}

// resolve ends the open incident of a subject and returns it (nil without
// one).
func (s *incidentStore) resolve(kind, subject string, now time.Time) *incident {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	i := s.find(kind, subject, (*incident).open)
	if i == nil {
		return nil
	}

	i.Ended = now

	out := *i

	s.saveLocked(now)

	return &out
}

// resolveOthers ends the open incidents of a kind whose subject isn't in
// subjects (a folder no longer configured).
func (s *incidentStore) resolveOthers(kind string, subjects []string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	changed := false

	for listIndex := range s.list {
		if i := &s.list[listIndex]; i.Kind == kind && i.open() &&
			!slices.Contains(subjects, i.Subject) {
			i.Ended, changed = now, true
		}
	}

	if changed {
		s.saveLocked(now)
	}
}

// all are the incidents, open ones first, then newest first.
func (s *incidentStore) all() []incident {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	out := slices.Clone(s.list)
	slices.SortStableFunc(out, func(a, b incident) int {
		if a.open() != b.open() {
			if a.open() {
				return -1
			}

			return 1
		}

		return b.Started.Compare(a.Started)
	})

	return out
}

// clearEnded removes the ended incidents.
func (s *incidentStore) clearEnded(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loadLocked()

	s.list = slices.DeleteFunc(s.list, func(i incident) bool { return !i.open() })
	s.saveLocked(now)
}

// incidentConnectionChange records and announces a service that stopped
// answering (open) or answers again.
func incidentConnectionChange(client string, open bool, now time.Time) {
	if open {
		if incidents.report(
			incidentConnection,
			client,
			"critical",
			t("Requests failed repeatedly and are paused; they are tried again in a while."),
			now,
		) {
			providers.NotifyAdmins(providers.AdminEventIncident, providers.AdminMessage{
				Title: adminNotificationText(tf("Connection problem: %s", client)),
				Message: adminNotificationText(
					t(
						"Requests failed repeatedly and are paused; they are tried again in a while.",
					),
				),
				Link:       incidentsAdmURL,
				MailKind:   providers.AdminEventIncident,
				MailFields: map[string]any{"Client": client, "Recovered": false, "Duration": ""},
			})
		}

		return
	}

	if i := incidents.resolve(incidentConnection, client, now); i != nil && i.Muted == "" {
		providers.NotifyAdmins(providers.AdminEventIncident, providers.AdminMessage{
			Title: adminNotificationText(tf("Connection works again: %s", client)),
			Message: adminNotificationText(
				tf("The problem lasted %s.", incidentDuration(i.Started, now)),
			),
			Link:     incidentsAdmURL,
			MailKind: providers.AdminEventIncident,
			MailFields: map[string]any{
				"Client":    client,
				"Recovered": true,
				"Duration":  adminNotificationText(incidentDuration(i.Started, now)),
			},
		})
	}
}

// incidentStorageCheck records the storage check's folders.
func incidentStorageCheck(paths []StoragePathInfo, now time.Time) {
	subjects := make([]string, 0, len(paths))

	for pathIndex := range paths {
		p := paths[pathIndex]

		subjects = append(subjects, p.Path)

		switch p.Status {
		case "warning", "critical", "error":
			incidents.report(
				incidentStorage,
				p.Path,
				storageSeverity(p.Status),
				storageProblem(p),
				now,
			)

		default:
			incidents.resolve(incidentStorage, p.Path, now)
		}
	}

	incidents.resolveOthers(incidentStorage, subjects, now)
}

// incidentDuration is a short duration: minutes, hours or days.
func incidentDuration(from, to time.Time) string {
	d := to.Sub(from)

	switch {
	case d < time.Hour:
		return tf("%d min", max(1, int(d.Minutes())))
	case d < 48*time.Hour:
		return tf("%d h", int(d.Hours()))
	default:
		return tf("%d days", int(d.Hours()/24))
	}
}

// IncidentsPage lists the incidents (/admin/incidents).
func IncidentsPage(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	now := time.Now()
	list := incidents.all()
	rows := make([]gomponents.Node, 0, len(list))
	openCount := 0

	for listIndex := range list {
		i := list[listIndex]
		status := html.Span(html.Class("badge text-bg-secondary"), gomponents.Text(t("ended")))
		until := i.Ended

		if i.open() {
			openCount++

			until = now

			cls := "badge text-bg-danger"

			if i.Severity == "warning" {
				cls = "badge text-bg-warning"
			}

			status = html.Span(html.Class(cls), gomponents.Text(t("open")))
		}

		kind := t("Storage")
		if i.Kind == incidentConnection {
			kind = t("Connection")
		}

		ended := ""
		if !i.open() {
			ended = i.Ended.Local().Format("2006-01-02 15:04")
		}

		detail := i.Detail
		if i.Returns > 0 {
			detail = logger.JoinStrings(detail, " · ", tf("came back %d times", i.Returns))
		}

		var mute, retry gomponents.Node

		if i.open() {
			label, title, value, icon := t("Mute"),
				t(
					"No more notifications for this incident unless it gets worse",
				), "1", "fa-solid fa-bell-slash me-1"
			if i.Muted != "" {
				label, title, value, icon = t(
					"Unmute",
				), t(
					"Notify again for this incident",
				), "0", "fa-solid fa-bell me-1"
			}

			if i.Kind == incidentConnection {
				retry = html.Form(
					html.Method("post"),
					html.Action(incidentsAdmURL+"/retry"),
					html.Class("d-inline me-1"),
					html.Input(
						html.Type("hidden"),
						html.Name("csrf_token"),
						html.Value(c.GetString("csrf_token")),
					),
					html.Input(
						html.Type("hidden"),
						html.Name("id"),
						html.Value(strconv.Itoa(i.ID)),
					),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-sm btn-outline-primary text-nowrap"),
						html.Title(
							t("Try the service now; when it answers, its requests run again"),
						),
						html.I(html.Class("fa-solid fa-rotate-right me-1")),
						gomponents.Text(t("Retry now")),
					),
				)
			}

			mute = html.Form(
				html.Method("post"),
				html.Action(incidentsAdmURL+"/mute"),
				html.Class("d-inline"),
				html.Input(
					html.Type("hidden"),
					html.Name("csrf_token"),
					html.Value(c.GetString("csrf_token")),
				),
				html.Input(html.Type("hidden"), html.Name("id"), html.Value(strconv.Itoa(i.ID))),
				html.Input(html.Type("hidden"), html.Name("mute"), html.Value(value)),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-outline-secondary text-nowrap"),
					html.Title(title),
					html.I(html.Class(icon)),
					gomponents.Text(label),
				),
			)

			if i.Muted != "" {
				status = html.Span(
					status,
					html.Span(
						html.Class("badge bg-body-tertiary text-body border ms-1"),
						html.Title(t("Muted: notifications only when it gets worse")),
						html.I(html.Class("fa-solid fa-bell-slash me-1")),
						gomponents.Text(t("muted")),
					),
				)
			}
		}

		rows = append(rows, html.Tr(
			html.Td(status),
			html.Td(gomponents.Text(kind)),
			html.Td(html.Class("text-break fw-semibold"), gomponents.Text(i.Subject)),
			html.Td(html.Class("small text-break"), gomponents.Text(detail)),
			html.Td(
				html.Class("small text-nowrap"),
				gomponents.Text(i.Started.Local().Format("2006-01-02 15:04")),
			),
			html.Td(html.Class("small text-nowrap"), gomponents.Text(ended)),
			html.Td(
				html.Class("small text-nowrap"),
				gomponents.Text(incidentDuration(i.Started, until)),
			),
			html.Td(html.Class("text-end text-nowrap"), retry, mute),
		))
	}

	content := html.P(html.Class("text-muted"), gomponents.Text(t("No incidents.")))

	if len(rows) > 0 {
		content = html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle"),
			html.THead(html.Tr(
				html.Th(gomponents.Text(t("Status"))),
				html.Th(gomponents.Text(t("Kind"))),
				html.Th(gomponents.Text(t("What"))),
				html.Th(gomponents.Text(t("Details"))),
				html.Th(gomponents.Text(t("Began"))),
				html.Th(gomponents.Text(t("Ended"))),
				html.Th(gomponents.Text(t("Duration"))),
				html.Th(),
			)),
			html.TBody(rows...),
		))
	}

	renderPageIn(c, t("Incidents"), false, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-triangle-exclamation",
			t("Incidents"),
			t(
				"Problems the program noticed by itself: folders low on space or not reachable (the storage check), outside services that stopped answering. Kept 90 days. Mute an open incident to get no more notifications for it unless it gets worse.",
			),
		),
		html.Div(
			html.Class("d-flex gap-2 align-items-center mb-3"),
			html.Span(
				html.Class("text-muted small flex-grow-1"),
				gomponents.Text(tf("%d open", openCount)),
			),
			gomponents.If(len(rows) > openCount, html.Form(
				html.Method("post"),
				html.Action(incidentsAdmURL+"/clear"),
				html.Input(
					html.Type("hidden"),
					html.Name("csrf_token"),
					html.Value(c.GetString("csrf_token")),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-sm btn-outline-secondary"),
					gomponents.Text(t("Remove the ended ones")),
				),
			)),
		),
		incidentRetryAlert(c),
		content,
	))
}

// HandleIncidentsClear removes the ended incidents (POST /admin/incidents/clear).
func HandleIncidentsClear(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	incidents.clearEnded(time.Now())
	c.Redirect(http.StatusSeeOther, incidentsAdmURL)
}

// HandleIncidentsMute mutes or unmutes an open incident (POST
// /admin/incidents/mute, id, mute=1|0).
func HandleIncidentsMute(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	id, err := strconv.Atoi(c.PostForm("id"))
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	incidents.setMuted(id, c.PostForm("mute") == "1", time.Now())
	c.Redirect(http.StatusSeeOther, incidentsAdmURL)
}

// retryConnection lets the paused requests of a client be tried again now
// and tests it where Service Health has a test for it. ok: the test worked
// (the incident is ended); tested false: no test, the next real request
// decides.
func retryConnection(client string, now time.Time) (tested, ok bool, err error) {
	base.RetryBreaker(client)

	const timeout = 20 * time.Second

	var probes []func() error

	switch client {
	case "omdb", "tmdb", "tvdb", "tvmaze":
		probes = append(probes, func() error { return pingMetadataProvider(client, timeout) })
	case "trakt":
		probes = append(probes, func() error {
			_, err := traktTrendingMovies(timeout, 1)

			return err
		})
	}

	mps := collectMediaProbes()
	for mpIndex := range mps {
		mp := mps[mpIndex]
		if mp.client == client {
			probes = append(probes, func() error {
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				defer cancel()

				return mp.probe(ctx)
			})
		}
	}

	if len(probes) == 0 {
		return false, false, nil
	}

	for probeIndex := range probes {
		if err = probes[probeIndex](); err == nil {
			// The breaker's hook does the same in the background; the one
			// that comes second finds nothing open.
			incidentConnectionChange(client, false, now)

			return true, true, nil
		}
	}

	return true, false, err
}

// HandleIncidentsRetry tries a paused service again (POST
// /admin/incidents/retry, id).
func HandleIncidentsRetry(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusForbidden)

		return
	}

	id, _ := strconv.Atoi(c.PostForm("id"))

	var client string

	items := incidents.all()
	for itemIndex := range items {
		i := items[itemIndex]
		if i.ID == id && i.open() && i.Kind == incidentConnection {
			client = i.Subject
		}
	}

	if client == "" {
		c.Redirect(http.StatusSeeOther, incidentsAdmURL)

		return
	}

	tested, ok, err := retryConnection(client, time.Now())

	result := "next"

	switch {
	case ok:
		result = "ok"
	case tested:
		result = "failed"

		logger.Logtype("info", 0).
			Err(err).
			Str("client", client).
			Msg("Retry of a paused service failed")
	}

	c.Redirect(
		http.StatusSeeOther,
		logger.JoinStrings(incidentsAdmURL+"?retry=", result, "&client=", url.QueryEscape(client)),
	)
}

// incidentRetryAlert is the message after Retry now.
func incidentRetryAlert(c *gin.Context) gomponents.Node {
	client := c.Query("client")

	switch c.Query("retry") {
	case "ok":
		return html.Div(
			html.Class("alert alert-success"),
			gomponents.Text(tf("%s answers again: its requests run again.", client)),
		)

	case "failed":
		return html.Div(
			html.Class("alert alert-danger"),
			gomponents.Text(tf("%s still doesn't answer: its requests stay paused.", client)),
		)

	case "next":
		return html.Div(
			html.Class("alert alert-info"),
			gomponents.Text(
				tf(
					"%s: the next request is sent at once; when it works, the requests run again.",
					client,
				),
			),
		)
	}

	return nil
}
