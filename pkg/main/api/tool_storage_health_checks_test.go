package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestPerformIOTestSlowThreshold(t *testing.T) {
	dir := t.TempDir()

	if r := performIOTest(dir, 0); r.Error != "" || !r.WriteTest || !r.ReadTest {
		t.Fatalf("threshold 0: %+v", r)
	}

	// No disk does 1e12 MB/s, so this must be reported as slow.
	if r := performIOTest(dir, 1e12); !strings.Contains(r.Error, "MB/s") {
		t.Fatalf("huge threshold not reported as slow: %+v", r)
	}
}

// TestStorageThresholds: a path's overrides replace the general limits,
// -1 switches them off, and critical is never above low.
func TestStorageThresholds(t *testing.T) {
	tcs := []struct {
		low, critical         int
		wantLow, wantCritical float64
	}{
		{0, 0, 10, 5},
		{2, 1, 2, 1},
		{2, 0, 2, 2},
		{0, -1, 10, 0},
		{-1, 3, 0, 0},
		{20, 0, 20, 5},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		p := &config.PathsConfig{
			StorageLowSpacePercent:      tc.low,
			StorageCriticalSpacePercent: tc.critical,
		}

		low, critical := storageThresholds(p, 10, 5)
		if low != tc.wantLow || critical != tc.wantCritical {
			t.Errorf(
				"%d/%d: got %v/%v, want %v/%v",
				tc.low,
				tc.critical,
				low,
				critical,
				tc.wantLow,
				tc.wantCritical,
			)
		}
	}

	if low, critical := storageThresholds(nil, 10, 5); low != 10 || critical != 5 {
		t.Errorf("nil: %v/%v", low, critical)
	}
}
