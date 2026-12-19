package database

import "testing"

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

	if c := PlayCompletions(new("bea"), new("movie"), "movie_files", "movie_id", new(uint64(1))); c[11] != 1 {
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

	id := StartPlaySession(new("bea"), new("movie"), new(uint(11)), new("A"), new("direct"), new("original"), new(false))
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
		return LastPlayedFile(new("bea"), new("audiobook"), "audiobook_files", "audiobook_id", new(uint64(1)))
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
