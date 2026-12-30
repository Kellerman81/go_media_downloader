package searcher

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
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

	for testIndex := range tests {
		tt := tests[testIndex]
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

	for testIndex := range tests {
		tt := tests[testIndex]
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
	for wantIndex := range want {
		if accepted[wantIndex].NZB.Title != want[wantIndex] {
			t.Fatalf(
				"index %d: got %q, want %q",
				wantIndex,
				accepted[wantIndex].NZB.Title,
				want[wantIndex],
			)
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

	wList := []string{"s2026e39-high", "s2026e39-low", "by-title"}
	for elementIndex := range wList {
		if accepted[elementIndex].NZB.Title != wList[elementIndex] {
			t.Fatalf(
				"title matched, index %d: got %q, want %q",
				elementIndex,
				accepted[elementIndex].NZB.Title,
				wList[elementIndex],
			)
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

// TestSearchedMovieTitle: a release of the searched movie whose title has
// an article more than the movie's is taken for it; another title, another
// year, an RSS search or another error are not.
func TestSearchedMovieTitle(t *testing.T) {
	s := &ConfigSearcher{
		Cfgp:    &config.MediaTypeConfig{IsType: config.MediaTypeMovie},
		Quality: &config.QualityConfig{},
	}

	var e apiexternal_v2.Nzbwithprio
	e.Dbid, e.NzbmovieID, e.WantedTitle = 9653, 18985, "Thank God: Christmas at Keller Ranch"
	e.Info.Year, e.Info.ListID = 2025, 1

	release := func(title string) *apiexternal_v2.Nzbwithprio {
		var entry apiexternal_v2.Nzbwithprio
		entry.NZB.Title = title

		return &entry
	}

	entry := release("thank.god.christmas.at.the.keller.ranch.2025.720p.web.h264-jff")
	if !s.searchedMovieTitle(&e, entry, false, logger.ErrNotFoundDbmovie) ||
		entry.Info.MovieID != 18985 || entry.Info.DbmovieID != 9653 || entry.Info.ListID != 1 {
		t.Fatalf("release not taken: %+v", entry.Info)
	}

	cases := []struct {
		title string
		rss   bool
		err   error
	}{
		{"thank.god.christmas.at.the.keller.ranch.2025.720p", true, logger.ErrNotFoundDbmovie},
		{"thank.god.christmas.at.the.keller.ranch.2025.720p", false, logger.ErrNotFoundMovie},
		{"thank.god.christmas.at.the.keller.ranch.2019.720p", false, logger.ErrNotFoundDbmovie},
		{"thank.god.easter.at.the.keller.ranch.2025.720p", false, logger.ErrNotFoundDbmovie},
	}
	for caseIndex := range cases {
		c := &cases[caseIndex]
		if s.searchedMovieTitle(&e, release(c.title), c.rss, c.err) {
			t.Errorf("%s (rss %v, %v) taken", c.title, c.rss, c.err)
		}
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

	tcs := []struct {
		digital, physical, theatrical string
		wait                          bool
		from                          string
	}{
		{"2026-06-10", "2026-07-01", "2026-04-01", true, "2026-06-07"},
		{"", "2026-06-03", "", false, "2026-05-31"},
		{"", "", "2026-05-01", true, "2026-06-30"},
		{"", "", "2026-03-01", false, "2026-04-30"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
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
	for acceptedIndex := range s.Accepted {
		order = append(order, s.Accepted[acceptedIndex].NZB.Title)
	}

	if logger.JoinStringsSep(order, ",") != "u1,t1,t2,t3" {
		t.Errorf("order %v", order)
	}

	wantList := []bool{false, true, true, false}
	for elementIndex := range wantList {
		if _, wait := s.waitForProtocol(
			&s.Accepted[elementIndex],
			q,
		); wait != wantList[elementIndex] {
			t.Errorf(
				"%s: wait %t, want %t",
				s.Accepted[elementIndex].NZB.Title,
				wait,
				wantList[elementIndex],
			)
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

// TestMediaSearchThroughMock runs one search the whole way: the indexer
// query (the mock's Newznab), parsing and filtering its releases by the
// quality profile, and the download to the client (the mock's SABnzbd).
func TestMediaSearchThroughMock(t *testing.T) {
	mocktest.Run(t, func(mockURL string) {
		useTestDB(t)

		if n := database.Getdatarow[int](false, "select count() from qualities"); n == 0 {
			t.Fatal("the test database has no qualities")
		}

		old := config.Configfile
		config.Configfile = filepath.Join(t.TempDir(), "config.toml")
		t.Cleanup(func() { config.Configfile = old })

		nzbDir := t.TempDir()
		cfg := config.MainConfig{}
		cfg.General.WorkerFiles, cfg.General.WorkerParse, cfg.General.WorkerSearch = 1, 1, 1
		cfg.Indexers = []config.IndexersConfig{
			{
				Name:        "MockNZB",
				IndexerType: "newznab",
				URL:         "http://indexer.mock",
				Apikey:      "mock",
				Enabled:     true,
			},
		}
		cfg.Downloader = []config.DownloaderConfig{
			{
				Name:     "MockSABnzbd",
				DlType:   "sabnzbd",
				Hostname: "sabnzbd.mock",
				Port:     8080,
				Password: "mock",
				Enabled:  true,
			},
		}
		cfg.Regex = []config.RegexConfig{{Name: "R"}}
		cfg.Lists = []config.ListsConfig{{ListBaseSettings: config.ListBaseSettings{Name: "listA"}}}
		cfg.Paths = []config.PathsConfig{{Name: "alpha"}, {Name: "nzb", Path: nzbDir}}
		cfg.Quality = []config.QualityConfig{{
			Name:                     "HD",
			WantedResolution:         []string{"1080p"},
			WantedQuality:            []string{"webdl", "bluray"},
			UseForPriorityResolution: true,
			UseForPriorityQuality:    true,
			Indexer: []config.QualityIndexerConfig{
				{
					TemplateIndexer:    "MockNZB",
					TemplateDownloader: "MockSABnzbd",
					TemplatePathNzb:    "nzb",
					TemplateRegex:      "R",
					CategoryDownloader: "movies",
					CategoriesIndexer:  "2000",
				},
			},
		}}
		cfg.Scheduler = []config.SchedulerConfig{{Name: "Default", IntervalImdb: "3d"}}
		cfg.Media.Movies = []config.MediaTypeConfig{
			{
				Name:              "EN",
				TemplateQuality:   "HD",
				TemplateScheduler: "Default",
				Data:              []config.MediaDataConfig{{TemplatePath: "alpha"}},
				Lists: []config.MediaListsConfig{
					{Name: "EN List", TemplateList: "listA", TemplateQuality: "HD", Enabled: true},
				},
			},
		}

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

		parser.ReloadQualities()
		providers.ReloadClientProviders()
		worker.InitWorkerPools(1, 1, 1, 1, 1, 1)
		t.Cleanup(worker.CloseWorkerPools)
		Init()

		items := []string{
			"insert into dbmovies (id, title, year, imdb_id, moviedb_id) values (1, 'The Mock Heist', 2021, 'tt7700001', 770001)",
			"insert into movies (id, dbmovie_id, listname, missing, quality_profile) values (1, 1, 'EN List', 1, 'HD')",
		}
		for itemIndex := range items {
			q := items[itemIndex]
			if err := database.ExecNErr(q); err != nil {
				t.Fatal(err)
			}
		}

		cfgp := config.GetSettingsMedia("movie_EN")
		s := NewSearcher(cfgp, nil, "", nil)
		t.Cleanup(s.Close)

		if err := s.MediaSearch(t.Context(), cfgp, 1, false, false, false); err != nil {
			t.Fatal(err)
		}

		if len(s.Accepted) == 0 {
			reasons := make([]string, 0, len(s.Denied))
			values := s.Denied
			for valueIndex := range values {
				d := values[valueIndex]
				reasons = append(reasons, d.NZB.Title+": "+d.Reason+" "+d.AdditionalReasonStr)
			}

			t.Fatalf("no release accepted; denied:\n%s", logger.JoinStringsSep(reasons, "\n"))
		}

		entries := s.Accepted
		for entryIndex := range entries {
			a := entries[entryIndex]
			if !strings.Contains(a.NZB.Title, "1080p") || strings.Contains(a.NZB.Title, "German") {
				t.Errorf("accepted %q against the profile (1080p WEB-DL or BluRay)", a.NZB.Title)
			}
		}

		s.Download()

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		for {
			var downloads []struct {
				Client, Name, Category string
			}
			mocktest.GetJSON(t, ctx, mockURL, "/_mock/downloads", &downloads)

			if len(downloads) > 0 {
				if downloads[0].Client != "sabnzbd" ||
					!strings.HasPrefix(downloads[0].Name, "The.Mock.Heist.2021.1080p") ||
					downloads[0].Category != "movies" {
					t.Fatalf("download: %+v", downloads[0])
				}

				break
			}

			select {
			case <-ctx.Done():
				t.Fatal("nothing reached the download client")
			case <-time.After(100 * time.Millisecond):
			}
		}

		if n := database.Getdatarow[int](
			false,
			"select count() from movie_histories where movie_id = 1",
		); n != 1 {
			t.Errorf("%d history rows, want 1", n)
		}
	})
}

// TestIDSearchFallback: an empty ID search falls back to the titles, or
// with only search_for_alternate_title_if_empty to the alternate titles.
func TestIDSearchFallback(t *testing.T) {
	items := []struct {
		q          config.QualityConfig
		found      int
		title, alt bool
	}{
		{config.QualityConfig{SearchForTitleIfEmpty: true}, 0, true, false},
		{
			config.QualityConfig{
				SearchForTitleIfEmpty:          true,
				SearchForAlternateTitleIfEmpty: true,
				BackupSearchForAlternateTitle:  true,
			},
			0,
			true,
			false,
		},
		{
			config.QualityConfig{
				SearchForAlternateTitleIfEmpty: true,
				BackupSearchForAlternateTitle:  true,
			},
			0,
			false,
			true,
		},
		{config.QualityConfig{SearchForAlternateTitleIfEmpty: true}, 0, false, false},
		{
			config.QualityConfig{
				SearchForTitleIfEmpty:          true,
				SearchForAlternateTitleIfEmpty: true,
				BackupSearchForAlternateTitle:  true,
			},
			3,
			false,
			false,
		},
		{config.QualityConfig{}, 0, false, false},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if title, alt := idSearchFallback(&c.q, c.found); title != c.title || alt != c.alt {
			t.Errorf(
				"%+v found %d: title %v alt %v, want %v %v",
				c.q,
				c.found,
				title,
				alt,
				c.title,
				c.alt,
			)
		}
	}
}

// TestIDSearchPossible: the indexer's caps decide whether movies and series
// are searched by ID there (a Jackett-like answer: no imdbid, no tvdbid);
// an earlier "not supported" answer counts too; other media types are not
// affected.
func TestIDSearchPossible(t *testing.T) {
	newIndexer := func(name, caps string) *config.IndexersConfig {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(caps))
		}))
		t.Cleanup(srv.Close)

		return &config.IndexersConfig{Name: name, URL: srv.URL, Enabled: true}
	}

	jackett := newIndexer(
		"idcaps-jackett",
		`<caps><searching><search available="yes" supportedParams="q"/>
<tv-search available="yes" supportedParams="q,season,ep"/><movie-search available="yes" supportedParams="q"/></searching></caps>`,
	)
	full := newIndexer(
		"idcaps-full",
		`<caps><searching><tv-search available="yes" supportedParams="q,tvdbid,season,ep"/>
<movie-search available="yes" supportedParams="q,imdbid"/></searching></caps>`,
	)

	if idSearchPossible(jackett, config.MediaTypeMovie, "", "") ||
		idSearchPossible(jackett, config.MediaTypeSeries, "", "") {
		t.Error("jackett: ID search allowed")
	}

	if !idSearchPossible(jackett, config.MediaTypeMusic, "", "") {
		t.Error("jackett: music refused")
	}

	if !idSearchPossible(full, config.MediaTypeMovie, "", "") ||
		!idSearchPossible(full, config.MediaTypeSeries, "1", "2") {
		t.Error("full: ID search refused")
	}

	// tvdbid without season/ep: a whole-series search works, an episode or
	// season search would come back unfiltered.
	noEp := newIndexer(
		"idcaps-noep",
		`<caps><searching><tv-search available="yes" supportedParams="q,tvdbid"/></searching></caps>`,
	)

	if !idSearchPossible(noEp, config.MediaTypeSeries, "", "") ||
		idSearchPossible(
			noEp,
			config.MediaTypeSeries,
			"1",
			"2",
		) || tvSearchPossible(noEp, "1", "") {
		t.Error("noEp: season/ep filter not checked")
	}

	setNoIDSearch(full, config.MediaTypeMovie)
	t.Cleanup(func() { noIDSearchSeen.Delete(noIDSearchKey(full, config.MediaTypeMovie)) })

	if idSearchPossible(full, config.MediaTypeMovie, "", "") ||
		!idSearchPossible(full, config.MediaTypeSeries, "", "") {
		t.Error("full after a not-supported answer")
	}
}

// TestSearchnameidModes: "Search by ID" asks only the IMDb id, "by ID and
// title" the id and then the title (before, the title only), "by ID and
// alternate title" the id and then exactly the chosen titles.
func TestSearchnameidModes(t *testing.T) {
	var (
		mu      sync.Mutex
		queries []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("t") {
		case "caps":
			_, _ = w.Write([]byte(`<caps><searching><search available="yes" supportedParams="q"/>
<movie-search available="yes" supportedParams="q,imdbid"/></searching></caps>`))

			return
		case "movie":
			mu.Lock()
			queries = append(queries, "imdb:"+q.Get("imdbid"))
			mu.Unlock()
		case "search":
			mu.Lock()
			queries = append(queries, "q:"+q.Get("q"))
			mu.Unlock()
		}

		_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
	}))
	t.Cleanup(srv.Close)

	indcfg := &config.IndexersConfig{
		Name:           "modes-idx",
		URL:            srv.URL,
		Enabled:        true,
		Limitercalls:   100,
		Limiterseconds: 1,
	}
	quality := &config.QualityConfig{
		Name:    "modes",
		Indexer: []config.QualityIndexerConfig{{TemplateIndexer: "modes-idx"}},
	}

	run := func(titlesearch bool, chosen ...string) []string {
		queries = nil
		s := &ConfigSearcher{
			Cfgp:    &config.MediaTypeConfig{IsType: config.MediaTypeMovie},
			Quality: quality,
		}
		s.SetSearchTitles(chosen)

		p := &searchParams{titlesearch: titlesearch || len(chosen) > 0}
		p.e.Info.Imdb = "tt0113277"
		p.e.WantedTitle = "Heat"
		p.e.Info.Year = 1995

		if err := s.searchnameid(context.Background(), p, indcfg); err != nil {
			t.Fatal(err)
		}

		return queries
	}

	for name, c := range map[string]struct {
		titlesearch bool
		chosen      []string
		want        []string
	}{
		"id only":       {false, nil, []string{"imdb:0113277"}},
		"id and title":  {true, nil, []string{"imdb:0113277", "q:Heat 1995"}},
		"id and chosen": {false, []string{"Heat (Mann)", " ", "Hitze"}, []string{"imdb:0113277", "q:Heat Mann 1995", "q:Hitze 1995"}},
	} {
		if got := run(c.titlesearch, c.chosen...); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// TestAllSearchTitles: allTitles searches the title and every alternate
// title once; one whose words another already covers is left out.
func TestAllSearchTitles(t *testing.T) {
	alts := []syncops.DbstaticTwoStringOneInt{
		{Str1: "Hitze"},
		{Str1: "heat"},        // same words as the title
		{Str1: "Heat (1995)"}, // covers the title's words
		{Str1: "Fuoco & Ghiaccio"},
		{Str1: ""},
	}

	got := allSearchTitles("Heat", alts)
	if want := []string{"Heat", "Hitze", "Fuoco Ghiaccio"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestCalculateAudioFilePriorityPreferLossless: an existing lossless file
// gets the prefer_lossless bonus a lossless release gets.
func TestCalculateAudioFilePriorityPreferLossless(t *testing.T) {
	file := database.AudioFilePrio{Format: "flac"}

	off := calculateAudioFilePriority(&file, &config.QualityConfig{}, false)
	on := calculateAudioFilePriority(&file, &config.QualityConfig{PreferLossless: true}, false)

	if on-off != parser.LosslessPriorityBonus {
		t.Errorf("lossless bonus on file = %d, want %d", on-off, parser.LosslessPriorityBonus)
	}

	mp3 := database.AudioFilePrio{Format: "mp3"}
	if calculateAudioFilePriority(&mp3, &config.QualityConfig{PreferLossless: true}, false) !=
		calculateAudioFilePriority(&mp3, &config.QualityConfig{}, false) {
		t.Error("lossy file got the lossless bonus")
	}
}
