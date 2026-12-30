package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/sites"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
)

// TestRenderSiteDownloads: the section lists the running downloads with
// their progress and the history; rows left queued or running by an
// earlier start become interrupted, and a waiting download whose job left
// the queue becomes cancelled.
func TestRenderSiteDownloads(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	ins := func(created, status, title, files string) int64 {
		id, err := database.ExecNid(
			"insert into site_downloads (created_at, started_at, ended_at, site, media_type, media_group, title, url, uploader, username, status, files) values (?, ?, ?, 'YouTube', 'movie', 'EN', ?, 'https://example.com/v', 'Channel', 'admin', ?, ?)",
			&created,
			&created,
			&created,
			&title,
			&status,
			&files,
		)
		if err != nil {
			t.Fatal(err)
		}

		return id
	}

	old := ins("2020-01-01 10:00:00", siteDLRunning, "Old Run", "")
	ins(
		"2020-01-02 10:00:00",
		siteDLDone,
		"Finished Clip",
		"/data/import/Finished Clip/Finished Clip.mkv",
	)
	now := "2099-01-01 10:00:00"
	running := ins(now, siteDLRunning, "Now Running", "")
	gone := ins(now, siteDLQueued, "Left The Queue", "")

	sites.Track(running, "Download YouTube: Now Running")
	sites.Update(
		running,
		sites.Progress{
			Phase:   sites.PhaseDownload,
			Percent: 42,
			Speed:   "3.00MiB/s",
			ETA:     "00:10",
			Done:    42 << 20,
			Total:   100 << 20,
		},
	)
	sites.Track(gone, "Download YouTube: Left The Queue")

	t.Cleanup(func() { sites.Untrack(running); sites.Untrack(gone) })

	html := renderComponentToString(renderSiteDownloads("csrf"))

	for _, want := range []string{"Now Running", "42 %", "3.00MiB/s", "00:10 left", "42.0 MiB of 100.0 MiB", "Finished Clip.mkv", "movie → EN", "interrupted", "Removed from the queue"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}

	status := func(id int64) string {
		return database.Getdatarow[string](
			false,
			"select status from site_downloads where id = ?",
			&id,
		)
	}

	if s := status(old); s != siteDLInterrupted {
		t.Errorf("old run: %s", s)
	}

	if s := status(gone); s != siteDLCancelled {
		t.Errorf("left the queue: %s", s)
	}

	if s := status(running); s != siteDLRunning {
		t.Errorf("running: %s", s)
	}

	if _, ok := sites.Downloads()[gone]; ok {
		t.Error("left the queue: still tracked")
	}

	database.ExecN("delete from site_downloads where status not in ('queued', 'running')")

	if n := database.Getdatarow[int](false, "select count(*) from site_downloads"); n != 1 {
		t.Errorf("after clearing: %d rows, want the running one", n)
	}
}

// TestSiteDownloadJobCancelled: a download cancelled before its turn ends
// as cancelled without calling yt-dlp.
func TestSiteDownloadJobCancelled(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	id, err := database.ExecNid("insert into site_downloads (title) values ('X')")
	if err != nil {
		t.Fatal(err)
	}

	sites.Track(id, "Download S: X")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := siteDownloadJob(
		ctx,
		0,
		id,
		&config.SiteConfig{Name: "S"},
		&sites.Result{Title: "X"},
		"movie_EN",
	); err == nil {
		t.Fatal("no error")
	}

	if s := database.Getdatarow[string](
		false,
		"select status from site_downloads where id = ?",
		&id,
	); s != siteDLCancelled {
		t.Errorf("status %s", s)
	}

	if _, ok := sites.Downloads()[id]; ok {
		t.Error("still tracked")
	}
}

func TestSiteDownloadFolders(t *testing.T) {
	got := siteDownloadFolders(
		"/imp",
		[]string{
			"/imp/A (2026)/A.mkv",
			"/imp/A (2026)/A.de.srt",
			"/imp/Artist/Album/01.m4a",
			"/imp/loose.mkv",
			"/elsewhere/x.mkv",
		},
	)
	if !slices.Equal(got, []string{"/imp/A (2026)", "/imp/Artist"}) {
		t.Errorf("%q", got)
	}
}

// TestSiteDownloadOutcome: what the history says the import did.
func TestSiteDownloadOutcome(t *testing.T) {
	wrong := errors.New("wrong language")

	tests := []struct {
		name                  string
		results               []structure.ImportResult
		status, msg, imported string
	}{
		{
			"nothing reported",
			nil,
			siteDLNotImported,
			"The import didn't take it yet (another import was running? see the log): the next run of the group's structure job will",
			"",
		},
		{
			"imported",
			[]structure.ImportResult{{File: "/imp/A/A.mkv", Target: "/lib/A (2026)"}},
			siteDLDone,
			"",
			"/lib/A (2026)",
		},
		{
			"deleted",
			[]structure.ImportResult{
				{File: "/imp/A/A.mkv", Reason: "wrong_language", Err: wrong, Deleted: true},
			},
			siteDLDeleted,
			"The import deleted it: wrong audio language (wrong language)",
			"",
		},
		{
			"left",
			[]structure.ImportResult{{File: "/imp/A/A.mkv", Reason: "no_match"}},
			siteDLNotImported, "Left in the import folder: no list entry matched", "",
		},
		{
			"unknown reason",
			[]structure.ImportResult{{File: "/imp/A/A.mkv", Reason: "odd"}},
			siteDLNotImported, "Left in the import folder: odd", "",
		},
	}

	for i := range tests {
		status, msg, imported := siteDownloadOutcome(tests[i].results)
		if status != tests[i].status || msg != tests[i].msg || imported != tests[i].imported {
			t.Errorf("%s: %q %q %q", tests[i].name, status, msg, imported)
		}
	}
}
