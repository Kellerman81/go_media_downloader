package api

import (
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestRenderMusicAnalysis(t *testing.T) {
	clientTestData(t)

	if renderMusicAnalysis() != nil {
		t.Error("shown while switched off")
	}

	config.GetSettingsGeneral().MusicAnalysis = true

	database.ExecN("delete from track_analysis")
	database.ExecN("delete from album_files")
	database.ExecN("insert into album_files (id, album_id, dbalbum_id, location) values " +
		"(1, 1, 1, '/1.mp3'), (2, 1, 1, '/2.mp3'), (3, 1, 1, '/3.mp3'), (4, 1, 1, '/4.mp3')")
	database.ExecN("insert into track_analysis (file_id, status) values (1, 0), (2, 1)")

	has := func(want ...string) {
		t.Helper()

		s := renderComponentToString(renderMusicAnalysis())
		for i := range want {
			if !strings.Contains(s, want[i]) {
				t.Errorf("no %q in %s", want[i], s)
			}
		}
	}

	has("1 of 4 songs analysed (50.0%)", "2 open", "1 can&#39;t be analysed", "No run at the moment", "every 60s")

	run := &musicRun{start: time.Now().Add(-10 * time.Minute)}
	run.done.Store(1990)
	run.failed.Store(10)
	analyzeMusicNow.Store(run)

	defer analyzeMusicNow.Store(nil)

	has("2,000 songs", "per minute)", "minutes of running time left", "every 10s")
}

func TestMusicTimeLeft(t *testing.T) {
	for left, want := range map[int64]string{1: "1 minutes", 6000: "60 minutes", 60000: "10 hours", 600000: "4 days"} {
		if got := musicTimeLeft(time.Minute, 100, left); got != want {
			t.Errorf("%d songs: %s, want %s", left, got, want)
		}
	}
}
