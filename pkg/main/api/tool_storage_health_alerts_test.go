package api

import (
	"strings"
	"testing"
	"time"
)

// TestStorageAlertUpdate: a new or changed problem is announced at once,
// the same problems again only after a day, a folder that is fine again
// once; nothing while all is fine.
func TestStorageAlertUpdate(t *testing.T) {
	s := &storageAlertState{status: make(map[string]string)}
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)

	check := func(at time.Duration, want bool, wantProblems, wantRecovered int, paths ...StoragePathInfo) {
		t.Helper()

		problems, recovered, announce := s.update(paths, now.Add(at), nil)
		if announce != want || len(problems) != wantProblems || len(recovered) != wantRecovered {
			t.Errorf("at %v: announce %v, %d problems, %d recovered; want %v, %d, %d",
				at, announce, len(problems), len(recovered), want, wantProblems, wantRecovered)
		}
	}

	ok := func(p string) StoragePathInfo { return StoragePathInfo{Path: p, Status: "healthy"} }
	st := func(p, status string) StoragePathInfo {
		return StoragePathInfo{Path: p, Status: status, FreePercent: 4.25}
	}

	check(0, false, 0, 0, ok("/a"), ok("/b"))
	check(time.Hour, true, 1, 0, st("/a", "warning"), ok("/b"))
	check(2*time.Hour, false, 1, 0, st("/a", "warning"), ok("/b"))
	check(3*time.Hour, true, 1, 0, st("/a", "critical"), ok("/b"))
	check(4*time.Hour, true, 2, 0, st("/a", "critical"), st("/b", "error"))
	check(20*time.Hour, false, 2, 0, st("/a", "critical"), st("/b", "error"))
	check(28*time.Hour, true, 2, 0, st("/a", "critical"), st("/b", "error"))
	check(29*time.Hour, true, 1, 1, st("/a", "critical"), ok("/b"))
	check(30*time.Hour, true, 0, 1, ok("/a"), ok("/b"))
	check(31*time.Hour, false, 0, 0, ok("/a"), ok("/b"))

	title, msg := storageAlertText(
		[]StoragePathInfo{
			st("/a", "critical"),
			st("/c", "warning"),
			{Path: "/b", Status: "error", ErrorMessage: "gone"},
		},
		[]string{"/d"},
	)
	plain := func(s string) string { return string(translateOutput([]byte(s), "en")) }

	if got := plain(title); got != "Storage: 3 folders need attention" {
		t.Errorf("title = %q", got)
	}

	want := "/a: 4.2 % free (critical)\n/c: 4.2 % free (low)\n/b: not reachable (gone)\n/d: fine again"
	if got := plain(msg); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}

	if title, _ := storageAlertText(
		nil,
		[]string{"/d"},
	); !strings.Contains(
		plain(title),
		"all folders fine again",
	) {
		t.Errorf("recovery title = %q", plain(title))
	}
}
