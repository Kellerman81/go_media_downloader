package nzbget

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

// TestHistoryState: warnings that leave no usable files are failures.
func TestHistoryState(t *testing.T) {
	tcs := map[string]string{
		"SUCCESS/ALL":      apiexternal_v2.DownloadCompleted,
		"WARNING/SCRIPT":   apiexternal_v2.DownloadCompleted,
		"WARNING/PASSWORD": apiexternal_v2.DownloadFailed,
		"WARNING/DAMAGED":  apiexternal_v2.DownloadFailed,
		"WARNING/SPACE":    apiexternal_v2.DownloadFailed,
		"WARNING/SKIPPED":  apiexternal_v2.DownloadFailed,
		"FAILURE/PAR":      apiexternal_v2.DownloadFailed,
	}
	for status, want := range tcs {
		if got := historyState(status); got != want {
			t.Errorf("%s: %s, want %s", status, got, want)
		}
	}
}
