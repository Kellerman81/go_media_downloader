package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestComputeViewStats: overlapping plays count as concurrent, back to back
// ones don't; titles are ranked by plays within their media group, modes
// counted, starts placed by weekday and hour.
func TestComputeViewStats(t *testing.T) {
	s := func(title, mode, start, end string, secs float64) database.PlayStatSession {
		return database.PlayStatSession{PlaySession: database.PlaySession{
			Kind:      "game",
			Title:     title,
			Mode:      mode,
			StartedAt: start,
			EndedAt:   end,
			Seconds:   secs,
		}, List: "Games"}
	}

	v := computeViewStats([]database.PlayStatSession{
		s("A", "direct", "2026-11-16 20:00:00", "2026-11-16 21:00:00", 3600), // Monday
		s("B", "transcode", "2026-11-16 20:30:00", "2026-11-16 20:45:00", 900),
		s("A", "direct", "2026-11-16 20:40:00", "2026-11-16 20:50:00", 600),
		s("C", "", "2026-11-16 21:00:00", "2026-11-16 21:30:00", 1800), // starts as A ends
		{
			PlaySession: database.PlaySession{
				Kind:      "movie",
				Title:     "M",
				Mode:      "direct",
				StartedAt: "2026-11-17 10:00:00",
				EndedAt:   "2026-11-17 11:00:00",
				Seconds:   3600,
			},
		},
	})

	if v.Peak != 3 || v.PeakAt != "2026-11-16 20:40" {
		t.Errorf("peak %d at %q, want 3 at 20:40", v.Peak, v.PeakAt)
	}

	top := v.Top["game_Games"]
	if len(v.Groups) != 2 || len(top) != 3 || top[0].Title != "A" || top[0].Plays != 2 ||
		top[0].Hours != 7.0/6 {
		t.Errorf("top: %v %+v", v.Groups, v.Top)
	}

	// A play whose list is gone counts under its kind.
	if len(v.Top["Movies"]) != 1 || v.Top["Movies"][0].Title != "M" {
		t.Errorf("movie without list: %v", v.Groups)
	}

	if v.Modes["direct"] != 3 || v.Modes["transcode"] != 1 || v.Modes["unknown"] != 1 {
		t.Errorf("modes: %v", v.Modes)
	}

	if v.Heat[1][20] != 3 || v.Heat[1][21] != 1 {
		t.Errorf("heat Monday 20h %d, 21h %d", v.Heat[1][20], v.Heat[1][21])
	}
}

// TestPlayKindLabels: every kind the play history holds (the player's and
// the reader's) has a label in the play statistics.
func TestPlayKindLabels(t *testing.T) {
	for _, kind := range watchKinds {
		if playKindLabels[kind] == "" {
			t.Errorf("play kind %q has no label", kind)
		}
	}
}
