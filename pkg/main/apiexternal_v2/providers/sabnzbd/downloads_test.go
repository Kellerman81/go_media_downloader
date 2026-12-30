package sabnzbd

import (
	"context"
	"net/http"
	"testing"
)

func TestAddNZBURLPaused(t *testing.T) {
	tcs := []struct {
		priority int
		paused   bool
		want     string
	}{
		{1, true, "-2"},
		{0, true, "-2"},
		{1, false, "1"},
		{0, false, ""},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		var got string

		p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query().Get("priority")
			_, _ = w.Write([]byte(`{"status":true,"nzo_ids":["SABnzbd_nzo_1"]}`))
		})

		id, err := p.AddNZBURL(
			context.Background(),
			"http://x/a.nzb",
			"",
			"n",
			tc.priority,
			tc.paused,
		)
		if err != nil || id != "SABnzbd_nzo_1" {
			t.Fatalf("add: %q %v", id, err)
		}

		if got != tc.want {
			t.Errorf(
				"priority %d paused %t: sent %q, want %q",
				tc.priority,
				tc.paused,
				got,
				tc.want,
			)
		}
	}
}

// TestDownloadStatesBadKey: SABnzbd's HTTP 200 answer to a wrong API key
// is an error, not an empty queue.
func TestDownloadStatesBadKey(t *testing.T) {
	p := newTestProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":false,"error":"API Key Incorrect"}`))
	})

	if states, err := p.DownloadStates(context.Background()); err == nil {
		t.Errorf("no error, states %v", states)
	}
}

// TestRemoveDownloadReachesHistory: the history delete runs even when the
// queue delete answers status true for an id it doesn't have.
func TestRemoveDownloadReachesHistory(t *testing.T) {
	var modes []string

	p := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		modes = append(modes, r.URL.Query().Get("mode"))
		_, _ = w.Write([]byte(`{"status":true}`))
	})

	if err := p.RemoveDownload(context.Background(), "SABnzbd_nzo_x", true); err != nil {
		t.Fatal(err)
	}

	if len(modes) != 2 || modes[1] != "history" {
		t.Errorf("modes %v", modes)
	}
}
