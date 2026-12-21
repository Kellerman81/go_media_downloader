package api

import (
	"testing"
	"time"
)

// TestAdminProxyTimeout: searches get minutes (they wait for every indexer),
// the other proxied calls 30 seconds.
func TestAdminProxyTimeout(t *testing.T) {
	for path, want := range map[string]time.Duration{
		"/api/movies/search/list/15749":      10 * time.Minute,
		"/api/series/episodes/search/list/1": 10 * time.Minute,
		"/api/series/searchrss/seasons/id/3": 10 * time.Minute,
		"/api/movies/search/rss/missing/x":   10 * time.Minute,
		"/api/queue/cancel/abc":              30 * time.Second,
		"/api/scheduler/start/2":             30 * time.Second,
		"/api/movies/refresh/12":             30 * time.Second,
	} {
		if got := adminProxyTimeout(path); got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
}
