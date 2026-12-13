package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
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

	if !s.report(incidentConnection, "tmdb", "critical", "x", at(0)) || s.report(incidentConnection, "tmdb", "critical", "y", at(time.Minute)) {
		t.Fatal("report: new / same")
	}

	if s.resolve(incidentConnection, "tmdb", at(10*time.Minute)) == nil || s.resolve(incidentConnection, "tmdb", at(11*time.Minute)) != nil {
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

	incidentStorageCheck([]StoragePathInfo{{Path: "/a", Status: "critical", FreePercent: 2}, {Path: "/b", Status: "warning", FreePercent: 8}}, at(3*time.Hour))
	incidentStorageCheck([]StoragePathInfo{healthy("/a")}, at(4*time.Hour))

	open := 0
	for _, i := range s.all() {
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
		return int(database.Getdatarow[uint](false, "select count(*) from user_notifications where title like 'Connection%'"))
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
