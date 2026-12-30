package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/musicbrainz"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// TestIncidents: a problem opens one incident however often it is reported,
// ends when resolved, comes back as the same incident within half an hour
// and as a new one later; the storage check ends the incidents of folders
// it no longer checks; the list survives in config/incidents.json and old
// ended ones are dropped; a service that stops answering and works again
// is announced to the admins once each.
func TestIncidents(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	s := &incidentStore{}
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return now.Add(d) }

	if !s.report(incidentConnection, "tmdb", "critical", "x", at(0)) ||
		s.report(incidentConnection, "tmdb", "critical", "y", at(time.Minute)) {
		t.Fatal("report: new / same")
	}

	if s.resolve(incidentConnection, "tmdb", at(10*time.Minute)) == nil ||
		s.resolve(incidentConnection, "tmdb", at(11*time.Minute)) != nil {
		t.Fatal("resolve once")
	}

	if s.report(incidentConnection, "tmdb", "critical", "z", at(20*time.Minute)) {
		t.Error("back within 30 minutes made a new incident")
	}

	s.resolve(incidentConnection, "tmdb", at(25*time.Minute))

	if !s.report(incidentConnection, "tmdb", "critical", "z", at(2*time.Hour)) {
		t.Error("back after 2 hours is not a new incident")
	}

	all := s.all()
	if len(all) != 2 || !all[0].open() || all[1].Returns != 1 || all[1].Detail != "z" {
		t.Fatalf("all = %+v", all)
	}

	// The storage check.
	healthy := func(p string) StoragePathInfo { return StoragePathInfo{Path: p, Status: "healthy"} }
	old := incidents
	incidents = s
	t.Cleanup(func() { incidents = old })

	incidentStorageCheck(
		[]StoragePathInfo{
			{Path: "/a", Status: "critical", FreePercent: 2},
			{Path: "/b", Status: "warning", FreePercent: 8},
		},
		at(3*time.Hour),
	)
	incidentStorageCheck([]StoragePathInfo{healthy("/a")}, at(4*time.Hour))

	open := 0
	items := s.all()
	for itemIndex := range items {
		i := items[itemIndex]
		if i.Kind == incidentStorage && i.open() {
			open++
		}
	}

	if open != 0 {
		t.Errorf("storage incidents still open: %d", open)
	}

	// Saved and read back; ended ones older than 90 days dropped.
	b, err := os.ReadFile(filepath.Join(filepath.Dir(config.Configfile), incidentsFile))
	if err != nil || len(b) < 10 {
		t.Fatalf("file: %v", err)
	}

	again := &incidentStore{}
	if n := len(again.all()); n != 4 {
		t.Errorf("read back %d incidents, want 4", n)
	}

	again.report(incidentConnection, "trakt", "critical", "x", at(100*24*time.Hour))

	if n := len(again.all()); n != 2 {
		t.Errorf("after 100 days %d incidents, want the open tmdb one and trakt", n)
	}

	// The hook path: announced once when it breaks, once when it works.
	incidents = &incidentStore{}
	count := func() int {
		return int(
			database.Getdatarow[uint](
				false,
				"select count(*) from user_notifications where title like 'Connection%'",
			),
		)
	}

	incidentConnectionChange("nzbgeek", true, at(0))
	incidentConnectionChange("nzbgeek", true, at(time.Minute))

	if count() != 1 {
		t.Errorf("notifications after the outage: %d", count())
	}

	incidentConnectionChange("nzbgeek", false, at(90*time.Minute))
	incidentConnectionChange("nzbgeek", false, at(91*time.Minute))

	if count() != 2 {
		t.Errorf("notifications after recovery: %d", count())
	}
}

// TestIncidentMute: a muted storage incident sends no alert while it stays
// at its severity or gets better, one when it gets worse, and is announced
// again when the folder is fine; only open incidents can be muted.
func TestIncidentMute(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	s := &incidentStore{}
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return now.Add(d) }

	s.report(incidentStorage, "/a", "warning", "low", at(0))
	id := s.all()[0].ID

	if s.muted(incidentStorage, "/a", "warning") {
		t.Fatal("muted before muting")
	}

	if !s.setMuted(id, true, at(time.Minute)) || !s.muted(incidentStorage, "/a", "warning") {
		t.Fatal("mute")
	}

	if s.muted(incidentStorage, "/a", "critical") {
		t.Error("worse than when muted still muted")
	}

	alerts := &storageAlertState{status: make(map[string]string)}
	muted := func(p StoragePathInfo) bool {
		return s.muted(incidentStorage, p.Path, storageSeverity(p.Status))
	}
	low := StoragePathInfo{Path: "/a", Status: "warning", FreePercent: 8}
	crit := StoragePathInfo{Path: "/a", Status: "critical", FreePercent: 2}
	fine := StoragePathInfo{Path: "/a", Status: "healthy"}

	steps := []struct {
		d        time.Duration
		p        StoragePathInfo
		announce bool
		problems int
	}{
		{time.Hour, low, false, 0},       // muted from the start
		{30 * time.Hour, low, false, 0},  // no daily repeat
		{31 * time.Hour, crit, true, 1},  // low to critical
		{32 * time.Hour, fine, true, 0},  // fine again
		{33 * time.Hour, fine, false, 0}, // nothing more
	}
	for stepIndex := range steps {
		step := steps[stepIndex]
		problems, _, announce := alerts.update([]StoragePathInfo{step.p}, at(step.d), muted)
		if announce != step.announce || len(problems) != step.problems {
			t.Errorf(
				"at %v (%s): announce %v, %d problems",
				step.d,
				step.p.Status,
				announce,
				len(problems),
			)
		}
	}

	s.setMuted(id, false, at(2*time.Hour))

	if s.muted(incidentStorage, "/a", "warning") {
		t.Error("unmute")
	}

	s.resolve(incidentStorage, "/a", at(3*time.Hour))

	if s.setMuted(id, true, at(4*time.Hour)) {
		t.Error("an ended incident was muted")
	}
}

// TestRetryConnection: Retry now tests a service that has a test (here the
// mock's MusicBrainz) and ends its incident when it answers; a service
// without a test is left to its next request.
func TestRetryConnection(t *testing.T) {
	mocktest.Run(t, func(_ string) {
		useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

		old := incidents
		incidents = &incidentStore{}
		t.Cleanup(func() { incidents = old })

		oldMB := providers.GetMusicBrainz()
		providers.SetMusicBrainz(musicbrainz.NewProviderWithConfig(
			base.ClientConfig{RateLimitCalls: 100, RateLimitSeconds: 1},
		))
		t.Cleanup(func() { providers.SetMusicBrainz(oldMB) })

		now := time.Now()
		incidents.report(incidentConnection, "musicbrainz", "critical", "x", now)

		if tested, ok, err := retryConnection("musicbrainz", now.Add(time.Minute)); !tested || !ok {
			t.Fatalf("musicbrainz: tested %v, ok %v, %v", tested, ok, err)
		}

		if incidents.all()[0].open() {
			t.Error("incident still open after a working retry")
		}

		if tested, _, _ := retryConnection("some-indexer", now); tested {
			t.Error("a service without a test was tested")
		}
	})
}
