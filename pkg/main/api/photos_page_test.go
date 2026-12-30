package api

import (
	"net/url"
	"strings"
	"testing"
)

func TestPhotoHeadOf(t *testing.T) {
	items := []struct {
		by, taken, key string
		week           int
	}{
		{"", "2026-11-28 10:00:00", "2026-11", 0},
		{"day", "2026-11-28 10:00:00", "2026-11-28", 0},
		// Saturday 2026-11-28 is in ISO week 48, which starts on Monday 2026-11-23.
		{"week", "2026-11-28 10:00:00", "2026-11-23", 48},
		{"week", "2026-11-23 00:00:01", "2026-11-23", 48},
		{"week", "2026-11-29 23:59:59", "2026-11-23", 48},
		// A week across the year: Friday 2027-01-01 is in week 53 of 2026.
		{"week", "2027-01-01 12:00:00", "2026-12-28", 53},
		// Without a date: the month heading (empty).
		{"week", "", "", 0},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		h := photoHeadOf(c.by, c.taken)
		if h.key != c.key || h.week != c.week {
			t.Errorf(
				"%s %q: %q week %d, want %q week %d",
				c.by,
				c.taken,
				h.key,
				h.week,
				c.key,
				c.week,
			)
		}
	}

	var b strings.Builder
	_ = photoHeadOf("week", "2026-11-28 10:00:00").node().Render(&b)

	if !strings.Contains(b.String(), `data-week="2026-11-23"`) ||
		!strings.Contains(b.String(), `data-weeknum="48"`) {
		t.Errorf("week heading: %s", b.String())
	}

	// The grouping goes with the grid's parameters, but not into an album's filter.
	if q := photoQueryOf(url.Values{"by": {"day"}}); q.values().Get("by") != "day" {
		t.Error("by=day lost")
	}

	if q := photoQueryOf(url.Values{"by": {"year"}}); q.By != "" {
		t.Errorf("by=year accepted: %q", q.By)
	}

	if f := albumFilter(adminAccess, "by=week&person=Anna"); strings.Contains(f, "by=") {
		t.Errorf("album filter keeps the grouping: %s", f)
	}
}
