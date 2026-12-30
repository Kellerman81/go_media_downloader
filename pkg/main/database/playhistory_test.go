package database

import (
	"slices"
	"testing"
)

// TestPlayProgress: one row per account and file; a new play counts and
// restarts, completion keeps the furthest point, and resume skips files
// that were (nearly) finished.
func TestPlayProgress(t *testing.T) {
	useUsersTestDB(t)

	h := PlayHistory{
		Username: "bea",
		Kind:     "movie",
		FileID:   7,
		Title:    "Film",
		Position: 0,
		Duration: 1000,
	}
	steps := []struct {
		pos     float64
		started bool
	}{{0, true}, {600, false}, {300, false}}
	for stepIndex := range steps {
		step := steps[stepIndex]
		h.Position = step.pos
		if err := PlayProgress(&h, step.started); err != nil {
			t.Fatal(err)
		}
	}

	rows := RecentPlays(new("bea"), new(10))
	if len(rows) != 1 || rows[0].Plays != 1 || rows[0].Position != 300 ||
		rows[0].Completion != 0.6 {
		t.Fatalf("history after one play: %+v", rows)
	}

	if got := PlayResume(new("bea"), new("movie"), new(uint(7))); got != 300 {
		t.Errorf("resume at %v, want 300", got)
	}

	h.Position = 990
	if err := PlayProgress(&h, false); err != nil {
		t.Fatal(err)
	}

	if got := PlayResume(new("bea"), new("movie"), new(uint(7))); got != 0 {
		t.Errorf("resume of a finished file at %v", got)
	}

	h.Position = 0
	if err := PlayProgress(&h, true); err != nil {
		t.Fatal(err)
	}

	if rows := RecentPlays(
		new(""),
		new(10),
	); len(rows) != 1 || rows[0].Plays != 2 ||
		rows[0].Completion != 0 {
		t.Errorf("history after the second play: %+v", rows)
	}

	if stats := PlayStatsBy(
		"username",
		new(30),
	); len(stats) != 1 || stats[0].Key != "bea" ||
		stats[0].Plays != 2 {
		t.Errorf("stats by account: %+v", stats)
	}
}

// TestWatchedAndContinue: watched marks, the completions of an entry's
// files, and the Continue list (started, unfinished, in the given lists).
func TestWatchedAndContinue(t *testing.T) {
	useUsersTestDB(t)

	values := []string{
		"insert into dbmovies (id, title, year) values (1, 'A', 2020), (2, 'B', 2021), (3, 'C', 2022)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'EN List'), (3, 3, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/a'), (12, 2, 2, '/b'), (13, 3, 3, '/c')",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	entries := []PlayHistory{
		{Username: "bea", Kind: "movie", FileID: 11, Title: "A", Position: 1200, Duration: 6000},
		{Username: "bea", Kind: "movie", FileID: 12, Title: "B", Position: 5900, Duration: 6000},
		{Username: "bea", Kind: "movie", FileID: 13, Title: "C", Position: 900, Duration: 6000},
	}
	for entryIndex := range entries {
		h := entries[entryIndex]
		if err := PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	if items := ContinuePlaying(
		new("bea"),
		new("movie"),
		[]string{"EN List"},
		10,
	); len(items) != 1 || items[0].FileID != 11 ||
		items[0].Title != "A" || items[0].Sub != "2020" ||
		items[0].DbID != 1 {
		t.Fatalf("continue: %+v", items)
	}

	if err := SetWatched(new("bea"), new("movie"), new(uint(11)), true); err != nil {
		t.Fatal(err)
	}

	if items := ContinuePlaying(
		new("bea"),
		new("movie"),
		[]string{"EN List", "DE List"},
		10,
	); len(items) != 1 ||
		items[0].FileID != 13 {
		t.Errorf("continue after watching A: %+v", items)
	}

	if c := PlayCompletions(
		new("bea"),
		new("movie"),
		"movie_files",
		"movie_id",
		new(uint64(1)),
	); c[11] != 1 {
		t.Errorf("completions of A: %v", c)
	}

	if err := SetWatched(new("bea"), new("movie"), new(uint(11)), false); err != nil {
		t.Fatal(err)
	}

	if c := PlayCompletions(
		new("bea"),
		new("movie"),
		"movie_files",
		"movie_id",
		new(uint64(1)),
	); len(
		c,
	) != 0 {
		t.Errorf("completions after unwatching: %v", c)
	}
}

// TestPlaySessions: a play collects its time; the stats read it back.
func TestPlaySessions(t *testing.T) {
	useUsersTestDB(t)

	id := StartPlaySession(
		new("bea"),
		new("movie"),
		new(uint(11)),
		new("A"),
		new("direct"),
		new("original"),
		new(false),
	)
	if id == 0 {
		t.Fatal("no session row")
	}

	AddPlaySeconds(&id, new(float64(10)), new(""))
	AddPlaySeconds(&id, new(float64(5)), new("transcode"))

	s := PlaySessionsSince(new(1))
	if len(s) != 1 || s[0].Seconds != 15 || s[0].Mode != "transcode" || s[0].Title != "A" {
		t.Errorf("sessions: %+v", s)
	}
}

// TestLastPlayedFile: the part of an entry the account played last; marks
// set by hand don't count as playing.
func TestLastPlayedFile(t *testing.T) {
	useUsersTestDB(t)

	items := []string{
		"insert into dbaudiobooks (id, title) values (1, 'Book')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'L')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location) values (1, 1, 1, '/p1'), (2, 1, 1, '/p2'), (3, 1, 1, '/p3')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	last := func() uint {
		return LastPlayedFile(
			new("bea"),
			new("audiobook"),
			"audiobook_files",
			"audiobook_id",
			new(uint64(1)),
		)
	}
	if last() != 0 {
		t.Fatal("played something before playing")
	}

	idList := []uint{1, 2}
	for idIndex := range idList {
		if err := PlayProgress(
			&PlayHistory{
				Username: "bea",
				Kind:     "audiobook",
				FileID:   idList[idIndex],
				Position: 60,
				Duration: 3600,
			},
			true,
		); err != nil {
			t.Fatal(err)
		}

		if err := ExecNErr(
			"update play_history set updated_at = datetime('now', '-' || ? || ' minutes') where file_id = ?",
			10-idList[idIndex],
			&idList[idIndex],
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := SetWatched(new("bea"), new("audiobook"), new(uint(3)), true); err != nil {
		t.Fatal(err)
	}

	if got := last(); got != 2 {
		t.Errorf("last played %d, want 2 (part 3 was only marked)", got)
	}
}

// TestFinishAudiobook: finishing the last part marks every part heard;
// a middle part doesn't finish the book.
func TestFinishAudiobook(t *testing.T) {
	useUsersTestDB(t)

	items := []string{
		"insert into dbaudiobooks (id, title) values (1, 'Book')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'L')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location, track_number) values (1, 1, 1, '/p1', 1), (2, 1, 1, '/p2', 2), (3, 1, 1, '/p3', 3)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if FinishAudiobook(new("bea"), new(uint(2))) {
		t.Error("a middle part finished the book")
	}

	if !FinishAudiobook(new("bea"), new(uint(3))) {
		t.Fatal("the last part didn't finish the book")
	}

	if c := PlayCompletions(
		new("bea"),
		new("audiobook"),
		"audiobook_files",
		"audiobook_id",
		new(uint64(1)),
	); len(c) != 3 || c[1] != 1 ||
		c[3] != 1 {
		t.Errorf("completions %v", c)
	}
}

// TestContinueAudiobook: a book with two started parts is listed once, at
// the part played last, with the time left of the whole book.
func TestContinueAudiobook(t *testing.T) {
	useUsersTestDB(t)

	values := []string{
		"insert into dbaudiobooks (id, title) values (1, 'Book')",
		"insert into audiobooks (id, dbaudiobook_id, listname) values (1, 1, 'L')",
		"insert into audiobook_files (id, audiobook_id, dbaudiobook_id, location, track_number, runtime_ms) values " +
			"(1, 1, 1, '/p1', 1, 3600000), (2, 1, 1, '/p2', 2, 3600000), (3, 1, 1, '/p3', 3, 1800000)",
	}
	for valueIndex := range values {
		q := values[valueIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	for elementIndex, h := range []PlayHistory{
		{Username: "bea", Kind: "audiobook", FileID: 1, Position: 600, Duration: 3600},
		{Username: "bea", Kind: "audiobook", FileID: 2, Position: 1800, Duration: 3600},
	} {
		if err := PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}

		if err := ExecNErr(
			"update play_history set updated_at = datetime('now', '-' || ? || ' minutes') where file_id = ?",
			10-elementIndex,
			&h.FileID,
		); err != nil {
			t.Fatal(err)
		}
	}

	items := ContinuePlaying(new("bea"), new("audiobook"), []string{"L"}, 10)
	if len(items) != 1 {
		t.Fatalf("items: %+v", items)
	}

	// Part 2 at 30 of 60 minutes: 1.5 h of 2.5 h done, 1 h left.
	if it := items[0]; it.FileID != 2 || it.Part != 2 || it.Parts != 3 || it.Left != 3600 ||
		it.Progress != 0.6 {
		t.Errorf("item %+v", it)
	}
}

// TestUserPlayTotals: files, plays, hours and finished files of one
// account only.
func TestUserPlayTotals(t *testing.T) {
	useUsersTestDB(t)

	if got := UserPlayTotals(new("bea")); got != (PlayTotals{}) {
		t.Fatalf("totals without plays: %+v", got)
	}

	items := []PlayHistory{
		{Username: "bea", Kind: "movie", FileID: 1, Duration: 3600, Position: 3600},
		{Username: "bea", Kind: "episode", FileID: 2, Duration: 3600, Position: 1800},
		{Username: "cid", Kind: "movie", FileID: 1, Duration: 3600, Position: 3600},
	}
	for itemIndex := range items {
		h := items[itemIndex]
		if err := PlayProgress(&h, true); err != nil {
			t.Fatal(err)
		}
	}

	got := UserPlayTotals(new("BEA"))
	if got.Titles != 2 || got.Plays != 2 || got.Hours != 1.5 || got.Finished != 1 ||
		got.Last == "" {
		t.Errorf("totals: %+v", got)
	}
}

// TestShareWatched: for accounts that share their watched state, the same
// movie (dbmovie) and episode (dbserie_episode) in other groups follow a
// file marked watched or unwatched or played to the end; progress isn't
// shared, nor the state of accounts that don't share.
func TestShareWatched(t *testing.T) {
	useUsersTestDB(t)

	items := []string{
		"insert into dbmovies (id, title, year) values (1, 'A', 2020), (3, 'C', 2022)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List'), (3, 3, 'EN List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/en/a'), (21, 2, 1, '/de/a'), (22, 2, 1, '/de/a2'), (31, 3, 3, '/en/c')",
		"insert into dbseries (id, seriename) values (1, 'S')",
		"insert into dbserie_episodes (id, dbserie_id, season, episode, identifier) values (1, 1, '1', '1', 'S01E01'), (2, 1, '1', '2', 'S01E02')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id) values (1, 1, 1, 1), (2, 2, 1, 1), (3, 2, 1, 2)",
		"insert into serie_episode_files (id, location, serie_id, serie_episode_id, dbserie_episode_id, dbserie_id) values " +
			"(101, '/en/s1', 1, 1, 1, 1), (201, '/de/s1', 2, 2, 1, 1), (202, '/de/s2', 2, 3, 2, 1)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := ExecNErr(q); err != nil {
			t.Fatal(q, err)
		}
	}

	old := ShareWatched
	t.Cleanup(func() { ShareWatched = old })

	ShareWatched = func(user *string) bool { return *user == "bea" }

	watched := func(user, kind string, file uint) bool {
		return Getdatarow[bool](
			false,
			"select exists(select 1 from play_history where username = ? and kind = ? and file_id = ? and completion >= ?)",
			user,
			kind,
			file,
			Watched,
		)
	}

	f11 := uint(11)
	if err := SetWatched(new("bea"), new("movie"), &f11, true); err != nil {
		t.Fatal(err)
	}

	if !watched("bea", "movie", 21) || !watched("bea", "movie", 22) || watched("bea", "movie", 31) {
		t.Error("marking watched isn't shared with the same movie only")
	}

	f21 := uint(21)
	if err := SetWatched(new("bea"), new("movie"), &f21, false); err != nil {
		t.Fatal(err)
	}

	if watched("bea", "movie", 11) || watched("bea", "movie", 21) {
		t.Error("unwatched isn't shared")
	}

	if err := SetWatched(new("cy"), new("movie"), &f11, true); err != nil {
		t.Fatal(err)
	}

	if watched("cy", "movie", 21) {
		t.Error("shared for an account that doesn't share")
	}

	if err := PlayProgress(
		&PlayHistory{Username: "bea", Kind: "movie", FileID: 21, Position: 3000, Duration: 6000},
		true,
	); err != nil {
		t.Fatal(err)
	}

	if watched("bea", "movie", 11) {
		t.Error("progress shared")
	}

	if err := PlayProgress(
		&PlayHistory{Username: "bea", Kind: "movie", FileID: 21, Position: 5900, Duration: 6000},
		false,
	); err != nil {
		t.Fatal(err)
	}

	if !watched("bea", "movie", 11) {
		t.Error("played to the end isn't shared")
	}

	serie := uint64(1)
	if err := SetEntryWatched(
		new("bea"),
		new("episode"),
		"serie_episode_files",
		"serie_id",
		&serie,
		true,
	); err != nil {
		t.Fatal(err)
	}

	if !watched("bea", "episode", 201) || watched("bea", "episode", 202) {
		t.Error("a series marked watched isn't shared episode by episode")
	}
}

// TestInheritWatched: a new file of a movie or episode stays watched for
// the accounts that finished the files it replaces, and takes the watched
// state of the same title in another group for accounts that share it.
func TestInheritWatched(t *testing.T) {
	useUsersTestDB(t)

	items := []string{
		"insert into dbmovies (id, title, year) values (1, 'A', 2020)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/en/a'), (21, 2, 1, '/de/old')",
		"insert into dbseries (id, seriename) values (1, 'S')",
		"insert into dbserie_episodes (id, dbserie_id, season, episode, identifier) values (1, 1, '1', '1', 'S01E01')",
		"insert into series (id, dbserie_id, listname) values (1, 1, 'EN List'), (2, 1, 'DE List')",
		"insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id) values (1, 1, 1, 1), (2, 2, 1, 1)",
		"insert into serie_episode_files (id, location, serie_id, serie_episode_id, dbserie_episode_id, dbserie_id) values (101, '/en/s1', 1, 1, 1, 1)",
		"insert into play_history (username, kind, file_id, completion) values " +
			"('bea', 'movie', 11, 1), ('cid', 'movie', 11, 1), ('dan', 'movie', 21, 1), ('eve', 'movie', 21, 0.5), ('bea', 'episode', 101, 1)",
	}
	for itemIndex := range items {
		if err := ExecNErr(items[itemIndex]); err != nil {
			t.Fatal(items[itemIndex], err)
		}
	}

	old := ShareWatched
	t.Cleanup(func() { ShareWatched = old })

	ShareWatched = func(user *string) bool { return *user == "bea" }

	users := WatchedUsers(new("movie"), 2)
	if len(users) != 1 || users[0] != "dan" {
		t.Fatalf("watched users of the replaced files: %v", users)
	}

	// The upgrade: the old file's row goes, the new one comes.
	upgrade := []string{
		"delete from movie_files where id = 21",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (22, 2, 1, '/de/new')",
		"insert into serie_episode_files (id, location, serie_id, serie_episode_id, dbserie_episode_id, dbserie_id) values (201, '/de/s1', 2, 2, 1, 1)",
	}
	for upgradeIndex := range upgrade {
		if err := ExecNErr(upgrade[upgradeIndex]); err != nil {
			t.Fatal(upgrade[upgradeIndex], err)
		}
	}

	InheritWatched(new("movie"), new("/de/new"), users)
	InheritWatched(new("episode"), new("/de/s1"), nil)

	got := GetrowsN[string](
		false,
		4,
		"select username || ':' || kind || ':' || file_id from play_history where file_id in (22, 201) and completion >= 1 order by 1",
	)
	want := []string{"bea:episode:201", "bea:movie:22", "dan:movie:22"}
	if !slices.Equal(got, want) {
		t.Errorf("watched after the new files: %v, want %v", got, want)
	}
}

// TestInheritWatchedBook: an upgraded book stays read for an account that
// read the replaced file to its last pages (95%).
func TestInheritWatchedBook(t *testing.T) {
	useUsersTestDB(t)

	items := []string{
		"insert into dbbooks (id, title) values (1, 'B')",
		"insert into books (id, dbbook_id, listname) values (1, 1, 'Books')",
		"insert into book_files (id, book_id, dbbook_id, location) values (31, 1, 1, '/b/old.pdf')",
		"insert into play_history (username, kind, file_id, completion) values ('ann', 'book', 31, 0.96), ('ben', 'book', 31, 0.4)",
	}
	for itemIndex := range items {
		if err := ExecNErr(items[itemIndex]); err != nil {
			t.Fatal(items[itemIndex], err)
		}
	}

	users := WatchedUsers(new("book"), 1)
	if len(users) != 1 || users[0] != "ann" {
		t.Fatalf("readers of the replaced file: %v", users)
	}

	if err := ExecNErr("insert into book_files (id, book_id, dbbook_id, location) values (32, 1, 1, '/b/new.epub')"); err != nil {
		t.Fatal(err)
	}

	InheritWatched(new("book"), new("/b/new.epub"), users)

	if got := GetrowsN[string](false, 2,
		"select username from play_history where kind = 'book' and file_id = 32 and completion >= 1"); len(got) != 1 || got[0] != "ann" {
		t.Errorf("read after the upgrade: %v", got)
	}
}

// TestDeletedEntryRows: what belongs to a deleted file, entry or title goes
// with it (migration 78); the play history stays, without its file, so a
// new file that gets the old id doesn't take it over.
func TestDeletedEntryRows(t *testing.T) {
	useUsersTestDB(t)

	stmts := []string{
		"insert into dbmovies (id, title) values (5, 'Film')",
		"insert into movies (id, dbmovie_id, listname) values (6, 5, 'EN')",
		"insert into movie_files (id, location, movie_id, dbmovie_id) values (7, '/m/film.mkv', 6, 5)",
		"insert into play_history (username, kind, file_id, title, position, plays) values ('bea', 'movie', 7, 'Film', 60, 2), ('cid', 'movie', 7, 'Film', 0, 1), ('bea', 'episode', 7, 'Show', 5, 1)",
		"insert into play_sessions (username, kind, file_id, title) values ('bea', 'movie', 7, 'Film')",
		"insert into media_filters (username, kind, item_id, settings) values ('bea', 'movie', 7, '{}'), ('bea', 'episode', 7, '{}')",
		"insert into media_reports (username, kind, file_id) values ('bea', 'movie', 7), ('bea', 'series', 7)",
		"insert into ratings (username, kind, item_id, rating) values ('bea', 'movie', 5, 4), ('bea', 'person', 5, 4)",
		"insert into share_links (token, kind, entry_id, expires_at) values ('a', 'movie', 6, '2099-01-01'), ('b', 'pictures', 0, '2099-01-01')",
		"insert into media_requests (username, kind, entry_id) values ('bea', 'movie', 6), ('bea', 'movie', 0)",
		"insert into playlists (id, username, name) values (1, 'bea', 'Mix')",
		"insert into playlist_items (playlist_id, kind, entry_id) values (1, 'movie', 6), (1, 'series', 6)",
	}
	for i := range stmts {
		if err := ExecNErr(stmts[i]); err != nil {
			t.Fatalf("%s: %v", stmts[i], err)
		}
	}

	count := func(table string, want uint) {
		t.Helper()

		if got := Getdatarow[uint](false, "select count() from "+table); got != want {
			t.Errorf("%s: %d rows, want %d", table, got, want)
		}
	}

	if err := ExecNErr("delete from movie_files where id = 7"); err != nil {
		t.Fatal(err)
	}

	count("media_filters", 1)
	count("media_reports", 1)
	count("play_history where file_id = 7", 1) // the episode's
	count("play_history where file_id < 0", 2)
	count("play_sessions where file_id < 0", 1)

	plays := RecentPlays(new("bea"), new(10))
	if len(plays) != 2 {
		t.Fatalf("plays: %+v", plays)
	}

	for i := range plays {
		if plays[i].Kind == "movie" && (plays[i].FileID != 0 || plays[i].Plays != 2) {
			t.Errorf("play of the deleted file: %+v", plays[i])
		}
	}

	if s := PlaySessionsSince(new(2)); len(s) != 1 || s[0].FileID != 0 || s[0].Title != "Film" {
		t.Errorf("sessions: %+v", s)
	}

	if at := PlayResume(new("bea"), new("movie"), new(uint(7))); at != 0 {
		t.Errorf("a new file 7 resumes at %v", at)
	}

	// The table browser reads the detached rows too.
	d := GetTableDefaults("play_history")
	if rows := GetrowsType(d.Object, false, 10, "select "+d.DefaultColumns+" from play_history"); len(rows) != 3 {
		t.Errorf("table page: %d rows, want 3", len(rows))
	}

	count("share_links", 2)

	if err := ExecNErr("delete from movies where id = 6"); err != nil {
		t.Fatal(err)
	}

	count("share_links", 1)
	count("media_requests", 1)
	count("playlist_items", 1)
	count("ratings", 2)

	if err := ExecNErr("delete from dbmovies where id = 5"); err != nil {
		t.Fatal(err)
	}

	count("ratings", 1)
}

// TestContinueDays: a started title leaves Continue after the account's own
// days (unset or not valid: 60, 0: never).
func TestContinueDays(t *testing.T) {
	useUsersTestDB(t)

	queries := []string{
		"insert into dbmovies (id, title, year) values (1, 'A', 2020)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'L')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/a')",
		"insert into users (username, password_hash, role) values ('bea', 'x', 'user')",
	}
	for i := range queries {
		if err := ExecNErr(queries[i]); err != nil {
			t.Fatal(err)
		}
	}

	if err := PlayProgress(
		&PlayHistory{Username: "bea", Kind: "movie", FileID: 11, Title: "A", Position: 1200, Duration: 6000},
		true,
	); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		days, age string
		want      int
	}{
		{"", "59", 1},
		{"", "61", 0},
		{"x", "61", 0},
		{"7", "6", 1},
		{"7", "8", 0},
		{"90", "80", 1},
		{"0", "900", 1},
	}
	for i := range tests {
		x := &tests[i]

		if err := SetUserSetting(new("bea"), new(string(ContinueDaysSetting)), &x.days); err != nil {
			t.Fatal(err)
		}

		if err := ExecNErr(
			"update play_history set updated_at = datetime('now', 'localtime', '-" + x.age + " days')",
		); err != nil {
			t.Fatal(err)
		}

		if got := len(ContinuePlaying(new("bea"), new("movie"), []string{"L"}, 10)); got != x.want {
			t.Errorf("setting %q, played %s days ago: %d entries, want %d", x.days, x.age, got, x.want)
		}
	}
}

// TestWatchedFrom: a movie the account stops after its own mark is watched
// and not in Continue; tracks and other accounts keep the 95%.
func TestWatchedFrom(t *testing.T) {
	useUsersTestDB(t)

	for _, name := range []string{"bea", "carl"} {
		if err := ExecNErr("insert into users (username, password_hash, role) values (?, 'x', 'user')", &name); err != nil {
			t.Fatal(err)
		}
	}

	if err := SetUserSetting(new("bea"), new(string(WatchedFromSetting)), new("85")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		user, kind string
		file       uint
		position   float64
		watched    bool
	}{
		{"bea", "movie", 1, 860, true},
		{"bea", "movie", 2, 840, false},
		{"bea", "episode", 3, 850, true},
		{"bea", "track", 4, 860, false},
		{"carl", "movie", 1, 860, false},
		{"carl", "movie", 2, 950, true},
	}
	for i := range tests {
		x := &tests[i]

		if err := PlayProgress(
			&PlayHistory{Username: x.user, Kind: x.kind, FileID: x.file, Position: x.position, Duration: 1000},
			true,
		); err != nil {
			t.Fatal(err)
		}

		resume := PlayResume(&x.user, &x.kind, &x.file)
		if (resume == 0) != x.watched {
			t.Errorf("%s, %s at %v of 1000: resumes at %v, watched should be %v", x.user, x.kind, x.position, resume, x.watched)
		}
	}
}
