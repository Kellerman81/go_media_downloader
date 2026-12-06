package searcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/pelletier/go-toml/v2"
)

func TestVaAlternateName(t *testing.T) {
	tests := map[string]string{
		"VA":              "Various Artists",
		" v.a. ":          "Various Artists",
		"V.A":             "Various Artists",
		"various artists": "VA",
		"Various":         "",
		"Vangelis":        "",
	}

	for in, want := range tests {
		if got := vaAlternateName(in); got != want {
			t.Errorf("vaAlternateName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCalcPrioFromFiles(t *testing.T) {
	prios := []int{120, -5, 300, 80}
	locs := []string{"a.mkv", "b.mkv", "c.mkv", "d.mkv"}
	prio := func(i int) int { return prios[i] }
	loc := func(i int) string { return locs[i] }

	if p, old := calcPrioFromFiles(0, 200, true, prio, loc); p != 0 || old != nil {
		t.Errorf("no files: got %d %v", p, old)
	}

	// The best existing file sets the bar a new release has to beat.
	p, old := calcPrioFromFiles(len(prios), 200, true, prio, loc)
	if p != 300 {
		t.Errorf("prio = %d, want 300", p)
	}

	if want := []string{"a.mkv", "b.mkv", "d.mkv"}; !slices.Equal(old, want) {
		t.Errorf("old files = %q, want %q", old, want)
	}

	if _, old := calcPrioFromFiles(len(prios), 200, false, prio, loc); old != nil {
		t.Errorf("getold=false returned %q", old)
	}

	if _, old := calcPrioFromFiles(len(prios), -1, true, prio, loc); old != nil {
		t.Errorf("wantedprio=-1 returned %q", old)
	}

	// Negative priorities must not be clamped to zero.
	neg := []int{-10, -20}
	if p, _ := calcPrioFromFiles(2, -1, false, func(i int) int { return neg[i] }, loc); p != -10 {
		t.Errorf("negative prio = %d, want -10", p)
	}
}

func TestCalculateAudioBitratePriorityFromFile(t *testing.T) {
	tests := []struct {
		bitrate int
		format  string
		want    int
	}{
		{0, "flac", 5},
		{1411, "FLAC", 5},
		{320, "mp3", 30},
		{256, "mp3", 25},
		{192, "aac", 20},
		{160, "mp3", 15},
		{128, "mp3", 10},
		{96, "mp3", 5},
		{0, "mp3", 0},
	}

	for _, tt := range tests {
		if got := calculateAudioBitratePriorityFromFile(tt.bitrate, tt.format); got != tt.want {
			t.Errorf("calculateAudioBitratePriorityFromFile(%d, %q) = %d, want %d",
				tt.bitrate, tt.format, got, tt.want)
		}
	}
}

func TestGetsearchtype(t *testing.T) {
	tests := []struct {
		prio        int
		dont, force bool
		want        string
		wantErr     error
	}{
		{0, true, false, "missing", nil},
		{100, false, false, "upgrade", nil},
		{100, true, false, "", logger.ErrDisabled},
		{100, true, true, "upgrade", nil},
	}

	for _, tt := range tests {
		got, err := getsearchtype(tt.prio, tt.dont, tt.force)
		if got != tt.want || !errors.Is(err, tt.wantErr) {
			t.Errorf("getsearchtype(%d, %t, %t) = %q, %v", tt.prio, tt.dont, tt.force, got, err)
		}
	}
}

func TestFindIndexerConfig(t *testing.T) {
	s := newTestSearcher(config.MediaTypeMovie)
	s.indexerConfigMap = map[string]int{}
	s.Quality = &config.QualityConfig{Indexer: []config.QualityIndexerConfig{
		{TemplateIndexer: "nzbgeek"}, {TemplateIndexer: "DrunkenSlug"},
	}}

	if got := s.findIndexerConfig("drunkenslug"); got != 1 {
		t.Errorf("case-insensitive lookup = %d, want 1", got)
	}

	if got := s.findIndexerConfig("missing"); got != -1 {
		t.Errorf("missing = %d", got)
	}

	// Both hits and misses are cached.
	s.Quality.Indexer = nil

	if s.findIndexerConfig("drunkenslug") != 1 || s.findIndexerConfig("missing") != -1 {
		t.Error("lookups were not served from the cache")
	}
}

func TestSearcherReset(t *testing.T) {
	s := newTestSearcher(config.MediaTypeMovie)
	s.downloadedMap = map[uint]struct{}{1: {}}
	s.indexerConfigMap = map[string]int{"x": 1}
	s.processedURLs["u"] = struct{}{}
	s.Quality = &config.QualityConfig{Name: "HD"}
	s.searchActionType = "missing"
	s.isSeasonSearch = true
	s.Done = 1
	s.Accepted = make([]apiexternal_v2.Nzbwithprio, 2)
	s.Denied = make([]apiexternal_v2.Nzbwithprio, 3)

	s.reset()

	if s.Quality != nil || s.searchActionType != "" || s.isSeasonSearch || s.Done != 0 {
		t.Errorf(
			"state not cleared: quality=%v action=%q season=%t done=%d",
			s.Quality,
			s.searchActionType,
			s.isSeasonSearch,
			s.Done,
		)
	}

	if len(s.Accepted) != 0 || len(s.Denied) != 0 || cap(s.Denied) != 3 {
		t.Errorf(
			"slices not truncated in place: %d %d cap %d",
			len(s.Accepted),
			len(s.Denied),
			cap(s.Denied),
		)
	}

	if len(s.downloadedMap) != 0 || len(s.indexerConfigMap) != 0 || len(s.processedURLs) != 0 {
		t.Error("maps not cleared")
	}
}

func TestSortAcceptedByPriority(t *testing.T) {
	mk := func(title string, prio int) apiexternal_v2.Nzbwithprio {
		var e apiexternal_v2.Nzbwithprio
		e.NZB.Title = title
		e.Info.Priority = prio
		return e
	}

	accepted := []apiexternal_v2.Nzbwithprio{
		mk("low", 10),
		mk("high-a", 50),
		mk("mid", 30),
		mk("high-b", 50),
	}
	sortAcceptedByPriority(accepted)

	want := []string{"high-a", "high-b", "mid", "low"}
	for i, w := range want {
		if accepted[i].NZB.Title != w {
			t.Fatalf("index %d: got %q, want %q", i, accepted[i].NZB.Title, w)
		}
	}

	// A release matched by episode title comes after ones naming the episode
	// number, whatever its priority.
	byTitle := mk("by-title", 90)
	byTitle.Info.TitleMatched = true
	accepted = []apiexternal_v2.Nzbwithprio{
		byTitle,
		mk("s2026e39-low", 10),
		mk("s2026e39-high", 40),
	}
	sortAcceptedByPriority(accepted)

	for i, w := range []string{"s2026e39-high", "s2026e39-low", "by-title"} {
		if accepted[i].NZB.Title != w {
			t.Fatalf("title matched, index %d: got %q, want %q", i, accepted[i].NZB.Title, w)
		}
	}
}

func TestAcceptedMediaID(t *testing.T) {
	var e apiexternal_v2.Nzbwithprio
	e.NzbmovieID = 3
	e.NzbepisodeID = 4

	if got := acceptedMediaID(config.MediaTypeMovie, &e); got != 3 {
		t.Fatalf("movie id = %d", got)
	}

	if got := acceptedMediaID(config.MediaTypeSeries, &e); got != 4 {
		t.Fatalf("episode id = %d", got)
	}

	if got := acceptedMediaID(config.MediaTypeBook, &e); got != 0 {
		t.Fatalf("book id = %d", got)
	}
}

// TestWithPending covers the cases that need no priority tables: nothing
// pending keeps the file priority, and a pending download of unknown quality
// (audio types, or ids the profile does not know) blocks the entry.
func TestWithPending(t *testing.T) {
	useTestDB(t)

	qual := &config.QualityConfig{Name: "HD"}
	id := uint(1)

	exec := func(q string) {
		t.Helper()

		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if prio, ok := withPending(config.MediaTypeMovie, &id, 500, qual); prio != 500 || !ok {
		t.Errorf("nothing pending: %d, %t", prio, ok)
	}

	exec("insert into dbmovies (id, title, imdb_id) values (1, 'Heat', 'tt0113277')")
	exec("insert into movies (id, dbmovie_id, listname) values (1, 1, 'L')")
	exec(
		"insert into movie_histories (title, url, downloaded_at, movie_id, dbmovie_id, resolution_id, download_state) " +
			"values ('Heat.1995.720p', 'u', datetime('now','localtime'), 1, 1, 999, 'added')",
	)

	if _, ok := withPending(config.MediaTypeMovie, &id, 0, qual); ok {
		t.Error("pending download of unknown quality not blocking")
	}

	exec("update movie_histories set download_state = 'processed'")

	if prio, ok := withPending(config.MediaTypeMovie, &id, 0, qual); prio != 0 || !ok {
		t.Errorf("processed download still pending: %d, %t", prio, ok)
	}

	exec("insert into dbaudiobooks (id, title) values (1, 'Book')")
	exec("insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'L')")
	exec(
		"insert into audiobook_histories (title, url, downloaded_at, audiobook_id, dbaudiobook_id, download_state) " +
			"values ('Book', 'u', datetime('now','localtime'), 1, 1, 'downloading')",
	)

	if _, ok := withPending(config.MediaTypeAudiobook, &id, 0, qual); ok {
		t.Error("pending audiobook download not blocking")
	}
}

// TestHomeReleaseFrom: the earliest home release less the days before; a
// movie without one waits theatrical_to_home_days after the cinema (none
// configured: no wait).
func TestHomeReleaseFrom(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	q := &config.QualityConfig{HomeReleaseDaysBefore: 3, TheatricalToHomeDays: 60}

	for _, tc := range []struct {
		digital, physical, theatrical string
		wait                          bool
		from                          string
	}{
		{"2026-06-10", "2026-07-01", "2026-04-01", true, "2026-06-07"},
		{"", "2026-06-03", "", false, "2026-05-31"},
		{"", "", "2026-05-01", true, "2026-06-30"},
		{"", "", "2026-03-01", false, "2026-04-30"},
	} {
		from, wait := homeReleaseFrom(tc.digital, tc.physical, tc.theatrical, q, now)
		if wait != tc.wait || from.Format("2006-01-02") != tc.from {
			t.Errorf("%+v: wait %t from %s", tc, wait, from.Format("2006-01-02"))
		}
	}

	if _, wait := homeReleaseFrom("", "", "2026-05-20", &config.QualityConfig{}, now); wait {
		t.Error("waits without dates and theatrical_to_home_days")
	}
}

// TestIndexerFailBlocks: a failed query keeps the indexer out for
// failed_indexer_block_time; no results, a rate limit or a cancel don't.
func TestIndexerFailBlocks(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	useSearcherConfig(t)
	config.GetSettingsGeneral().FailedIndexerBlockTime = 30

	s := &ConfigSearcher{}
	bad, quiet := "http://bad", "http://quiet"

	recordIndexerFail(context.Background(), &bad, errors.New("HTTP 500"))
	recordIndexerFail(context.Background(), &quiet, logger.Errnoresults)

	if !s.isIndexerBlocked(&bad) || s.isIndexerBlocked(&quiet) {
		t.Errorf("blocked: bad %t quiet %t", s.isIndexerBlocked(&bad), s.isIndexerBlocked(&quiet))
	}

	config.GetSettingsGeneral().FailedIndexerBlockTime = 0
	if s.isIndexerBlocked(&bad) {
		t.Error("blocked with failed_indexer_block_time = 0")
	}
}

// useSearcherConfig loads a minimal config (a movie group) for tests that
// read [general].
func useSearcherConfig(t *testing.T) {
	t.Helper()

	old := config.Configfile
	config.Configfile = filepath.Join(t.TempDir(), "config.toml")
	t.Cleanup(func() { config.Configfile = old })

	cfg := config.MainConfig{}
	cfg.General.WorkerFiles, cfg.General.WorkerParse, cfg.General.WorkerSearch = 1, 1, 1
	cfg.Lists = []config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{Name: "listA"}}}
	cfg.Paths = []config.PathsConfig{{Name: "alpha"}}
	cfg.Quality = []config.QualityConfig{{Name: "HD"}}
	cfg.Scheduler = []config.SchedulerConfig{{Name: "Default", IntervalImdb: "3d"}}
	cfg.Media.Movies = []config.MediaTypeConfig{{
		Name: "EN", TemplateQuality: "HD", TemplateScheduler: "Default",
		Data: []config.MediaDataConfig{{TemplatePath: "alpha"}},
	}}

	b, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(config.Configfile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}
}

// TestPreferProtocol: releases of the preferred protocol come first; one
// of the other protocol waits prefer_protocol_wait_hours after the oldest
// of its media appeared.
func TestPreferProtocol(t *testing.T) {
	s := newTestSearcher(config.MediaTypeMovie)
	q := &config.QualityConfig{PreferProtocol: "usenet", PreferProtocolWaitHours: 6}

	mk := func(title string, movie uint, torrent bool, age time.Duration) apiexternal_v2.Nzbwithprio {
		e := apiexternal_v2.Nzbwithprio{}
		e.NZB.Title, e.NZB.IsTorrent, e.NzbmovieID = title, torrent, movie
		e.NZB.PubDate = time.Now().Add(-age)

		return e
	}

	s.Accepted = []apiexternal_v2.Nzbwithprio{
		mk(
			"t1",
			1,
			true,
			time.Hour,
		),
		mk("u1", 1, false, time.Hour),
		mk("t2", 2, true, 2*time.Hour),
		mk("t3", 3, true, 8*time.Hour),
	}

	preferProtocolFirst(
		s.Accepted,
		func(*apiexternal_v2.Nzbwithprio) *config.QualityConfig { return q },
	)

	var order []string
	for i := range s.Accepted {
		order = append(order, s.Accepted[i].NZB.Title)
	}

	if strings.Join(order, ",") != "u1,t1,t2,t3" {
		t.Errorf("order %v", order)
	}

	for i, want := range []bool{false, true, true, false} {
		if _, wait := s.waitForProtocol(&s.Accepted[i], q); wait != want {
			t.Errorf("%s: wait %t, want %t", s.Accepted[i].NZB.Title, wait, want)
		}
	}

	if _, wait := s.waitForProtocol(
		&s.Accepted[2],
		&config.QualityConfig{PreferProtocol: "usenet"},
	); wait {
		t.Error("waits without prefer_protocol_wait_hours")
	}

	none := []apiexternal_v2.Nzbwithprio{mk("t", 1, true, 0), mk("u", 1, false, 0)}
	preferProtocolFirst(
		none,
		func(*apiexternal_v2.Nzbwithprio) *config.QualityConfig { return nil },
	)

	if none[0].NZB.Title != "t" {
		t.Error("reordered without prefer_protocol")
	}
}
