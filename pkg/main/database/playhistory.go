package database

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// PlayHistory is what an account played of a file (play_history). When the
// file is deleted, the row stays for the statistics with a negative file_id
// (migration 78; play_sessions likewise), read as 0: no file.
type PlayHistory struct {
	ID         uint    `db:"id"`
	Username   string  `db:"username"`
	Kind       string  `db:"kind"` // movie, episode, track, audiobook
	FileID     uint    `db:"file_id"`
	Title      string  `db:"title"`
	Position   float64 `db:"position"`
	Duration   float64 `db:"duration"`
	Completion float64 `db:"completion"`
	Plays      int     `db:"plays"`
	StartedAt  string  `db:"started_at"`
	UpdatedAt  string  `db:"updated_at"`
}

// PlayProgress records the position an account reached in a file; started
// counts a new play.
func PlayProgress(h *PlayHistory, started bool) error {
	completion := 0.0
	if h.Duration > 0 {
		completion = min(max(h.Position/h.Duration, 0), 1)
		if completion < Watched && completion >= WatchedFrom(&h.Username, &h.Kind) {
			completion = Watched
		}
	}

	plays := 0
	if started {
		plays = 1
	}

	updated := time.Now().Format("2006-01-02 15:04:05.000000000")
	err := ExecNErr(
		`insert into play_history (username, kind, file_id, title, position, duration, completion, plays, updated_at)
		values (?, ?, ?, ?, ?, ?, ?, 1, ?)
		on conflict (username, kind, file_id) do update set
			title = case when excluded.title <> '' then excluded.title else title end,
			position = excluded.position,
			duration = case when excluded.duration > 0 then excluded.duration else duration end,
			completion = case when ? = 1 then excluded.completion else max(completion, excluded.completion) end,
			plays = plays + ?,
			started_at = case when ? = 1 then datetime('now','localtime') else started_at end,
			updated_at = excluded.updated_at`,
		&h.Username,
		&h.Kind,
		&h.FileID,
		&h.Title,
		&h.Position,
		&h.Duration,
		&completion,
		&updated,
		&plays,
		&plays,
		&plays,
	)

	if err == nil && completion >= Watched {
		shareWatched(&h.Username, &h.Kind, true, "?", &h.FileID)
	}

	return err
}

// PlayResume is the position to resume a file at for an account (0: from
// the start).
func PlayResume(username, kind *string, fileID *uint) float64 {
	return Getdatarow[float64](
		false,
		"select position from play_history where username = ? and kind = ? and file_id = ? and completion < 0.95",
		username,
		kind,
		fileID,
	)
}

// RecentPlays returns the latest plays, newest first (all accounts when
// username is empty); files only marked watched aren't plays.
func RecentPlays(username *string, limit *int) []PlayHistory {
	return StructscanT[PlayHistory](
		false,
		uint(max(*limit, 0)),
		`select id, username, kind, max(file_id, 0) as file_id, title, position, duration, completion, plays, started_at, updated_at
		from play_history where plays > 0 and (? = '' or username = ?) order by updated_at desc limit ?`,
		username,
		username,
		limit,
	)
}

// PlayTotals sum up what an account played.
type PlayTotals struct {
	Titles   int     `db:"titles"`   // files started
	Plays    int     `db:"plays"`    // plays counted
	Hours    float64 `db:"hours"`    // played time
	Finished int     `db:"finished"` // files watched/heard to the end
	Last     string  `db:"last"`
}

// UserPlayTotals sums the play history of an account.
func UserPlayTotals(username *string) PlayTotals {
	r := StructscanT[PlayTotals](
		false,
		1,
		"select count() as titles, coalesce(sum(plays), 0) as plays, "+
			"coalesce(sum(completion * duration) / 3600.0, 0) as hours, "+
			"coalesce(sum(completion >= ?), 0) as finished, coalesce(strftime('%Y-%m-%d %H:%M', max(updated_at)), '') as last "+
			"from play_history where username = ? and plays > 0",
		Watched,
		username,
	)
	if len(r) == 0 {
		return PlayTotals{}
	}

	return r[0]
}

// PlayStat is a count of plays by a key (account, kind or day).
type PlayStat struct {
	Key   string  `db:"key"`
	Plays int     `db:"plays"`
	Hours float64 `db:"hours"`
}

// PlayStatsBy sums plays and played hours by column (username, kind) or
// by day of the last days (column "day").
func PlayStatsBy(column string, days *int) []PlayStat {
	key := "username"

	switch column {
	case "kind":
		key = "kind"
	case "day":
		key = "date(updated_at)"
	}

	order := "2 desc"
	if column == "day" {
		order = "1"
	}

	return StructscanT[PlayStat](false, 32, logger.JoinStrings(
		"select ",
		key,
		" as key, sum(plays) as plays, ",
		"round(sum(completion * duration) / 3600.0, 1) as hours from play_history ",
		"where updated_at >= datetime('now','localtime', '-' || ? || ' days') group by 1 order by ",
		order,
	), days)
}

// ContinuesPlay reports whether the account started the file before and
// didn't finish it: playing it again continues that play.
func ContinuesPlay(username, kind *string, fileID *uint) bool {
	return Getdatarow[bool](
		false,
		"select exists(select 1 from play_history where username = ? and kind = ? and file_id = ? "+
			"and plays > 0 and completion < ?)",
		username,
		kind,
		fileID,
		Watched,
	)
}

// StartPlaySession records a play (play_sessions; resumed: it continues an
// unfinished one) and returns its row.
func StartPlaySession(
	username, kind *string,
	fileID *uint,
	title, mode, quality *string,
	resumed *bool,
) uint {
	id, err := ExecNid(
		"insert into play_sessions (username, kind, file_id, title, mode, quality, resumed) values (?, ?, ?, ?, ?, ?, ?)",
		username,
		kind,
		fileID,
		title,
		mode,
		quality,
		resumed,
	)
	if err != nil {
		return 0
	}

	return uint(id) // row ids are positive
}

// AddPlaySeconds adds played time to a play and moves its end to now.
func AddPlaySeconds(id *uint, seconds *float64, mode *string) {
	ExecN(
		"update play_sessions set seconds = seconds + ?, ended_at = datetime('now','localtime'), "+
			"mode = case when ? <> '' then ? else mode end where id = ?",
		seconds,
		mode,
		mode,
		id,
	)
}

// PlaySession is a play for the viewing statistics.
type PlaySession struct {
	Username  string  `db:"username"`
	Kind      string  `db:"kind"`
	Title     string  `db:"title"`
	Mode      string  `db:"mode"`
	StartedAt string  `db:"started_at"`
	EndedAt   string  `db:"ended_at"`
	Seconds   float64 `db:"seconds"`
	Resumed   bool    `db:"resumed"`
}

// PlayStatSession is a play for the statistics: the session and the list
// of what was played (a game: its game group).
type PlayStatSession struct {
	PlaySession

	List   string `db:"list"`
	FileID uint   `db:"file_id"`
}

// playSessionList is the list of a session's file, by its kind.
const playSessionList = `coalesce(case s.kind
	when 'movie' then (select m.listname from movie_files f inner join movies m on m.id = f.movie_id where f.id = s.file_id)
	when 'episode' then (select r.listname from serie_episode_files f inner join series r on r.id = f.serie_id where f.id = s.file_id)
	when 'track' then (select a.listname from album_files f inner join albums a on a.id = f.album_id where f.id = s.file_id)
	when 'audiobook' then (select a.listname from audiobook_files f inner join audiobooks a on a.id = f.audiobook_id where f.id = s.file_id)
	when 'book' then (select b.listname from book_files f inner join books b on b.id = f.book_id where f.id = s.file_id)
	when 'game' then (select g.media_group from games g where g.id = s.file_id)
	end, '')`

// PlaySessionsSince returns the plays of the last days, oldest first.
func PlaySessionsSince(days *int) []PlayStatSession {
	return StructscanT[PlayStatSession](false, 256, "select s.username, s.kind, s.title, s.mode, "+
		"strftime('%Y-%m-%d %H:%M:%S', s.started_at) as started_at, strftime('%Y-%m-%d %H:%M:%S', s.ended_at) as ended_at, "+
		"s.seconds, s.resumed, max(s.file_id, 0) as file_id, "+playSessionList+" as list "+
		"from play_sessions s where s.started_at >= datetime('now','localtime', '-' || ? || ' days') order by s.started_at", days)
}

// Watched is the completion from which a file counts as watched (or
// heard): 95%, so stopping during the credits still counts.
const Watched = 0.95

// WatchedFromSetting is the settings key of the percentage from which a
// movie or episode the account plays counts as watched ("": Watched). Its
// completion is stored as Watched then, which all pages and apps go by.
const WatchedFromSetting = "watched_from"

// WatchedFrom is the completion from which the account's play of a kind
// counts as watched.
func WatchedFrom(username, kind *string) float64 {
	if *kind != "movie" && *kind != "episode" {
		return Watched
	}

	n, err := strconv.Atoi(GetUserSetting(username, new(string(WatchedFromSetting))))
	if err != nil || n < 50 || n > 95 {
		return Watched
	}

	return float64(n) / 100
}

// PlayCompletions returns the account's completion of the files of a list
// entry (files table and its column referencing the entry), by file id.
func PlayCompletions(
	username, kind *string, filesTable, entryColumn string,
	entryID *uint64,
) map[uint]float64 {
	rows := StructscanT[struct {
		FileID     uint    `db:"file_id"`
		Completion float64 `db:"completion"`
	}](false, 32, logger.JoinStrings(
		"select h.file_id, h.completion from play_history h inner join ",
		filesTable,
		" f on f.id = h.file_id ",
		"where h.username = ? and h.kind = ? and f.",
		entryColumn,
		" = ?",
	), username, kind, entryID)

	out := make(map[uint]float64, len(rows))
	for rowIndex := range rows {
		r := rows[rowIndex]

		out[r.FileID] = r.Completion
	}

	return out
}

// SetWatched marks a file watched (completion 1, played from the start
// next time) or unwatched (its history removed) for an account.
func SetWatched(username, kind *string, fileID *uint, watched bool) error {
	shareWatched(username, kind, watched, "?", fileID)

	if !watched {
		return ExecNErr(
			"delete from play_history where username = ? and kind = ? and file_id = ?",
			username,
			kind,
			fileID,
		)
	}

	return ExecNErr(
		`insert into play_history (username, kind, file_id, completion, plays) values (?, ?, ?, 1, 0)
		on conflict (username, kind, file_id) do update set completion = 1, position = 0, updated_at = datetime('now','localtime')`,
		username,
		kind,
		fileID,
	)
}

// ShareWatched reports whether an account's watched state is shared with
// the same movie or episode in its other groups; the api package sets it
// (nil: never).
var ShareWatched func(username *string) bool

// sameTitleFiles selects the files of the same movie (dbmovie) or episode
// (dbserie_episode) in the other entries than the files of filesSQL; ""
// for kinds without such a link.
func sameTitleFiles(kind, filesSQL string) string {
	switch kind {
	case "movie":
		return logger.JoinStrings(
			"select f2.id from movie_files f inner join movie_files f2 on f2.dbmovie_id = f.dbmovie_id and f2.movie_id <> f.movie_id ",
			"where f.dbmovie_id > 0 and f.id in (",
			filesSQL,
			")",
		)

	case "episode":
		return logger.JoinStrings(
			"select f2.id from serie_episode_files f inner join serie_episode_files f2 on f2.dbserie_episode_id = f.dbserie_episode_id ",
			"and f2.serie_episode_id <> f.serie_episode_id where f.dbserie_episode_id > 0 and f.id in (",
			filesSQL,
			")",
		)
	}

	return ""
}

// shareWatched marks the same movie or episode in the account's other
// groups watched or unwatched like the files of filesSQL (args are its
// parameters), when the account shares its watched state.
func shareWatched(username, kind *string, watched bool, filesSQL string, args ...any) {
	others := sameTitleFiles(*kind, filesSQL)
	if others == "" || ShareWatched == nil || !ShareWatched(username) {
		return
	}

	params := append([]any{username, kind}, args...)

	if !watched {
		ExecN(
			logger.JoinStrings(
				"delete from play_history where username = ? and kind = ? and file_id in (",
				others,
				")",
			),
			params...)

		return
	}

	ExecN(
		logger.JoinStrings(
			"insert into play_history (username, kind, file_id, completion, plays) select ?, ?, id, 1, 0 from (",
			others,
			") where true ",
			"on conflict (username, kind, file_id) do update set completion = 1, position = 0, updated_at = datetime('now','localtime') ",
			"where completion < 1",
		),
		params...)
}

// watchedFileQueries are, per kind, the files of a movie, episode, book or
// comic entry, the files at a location, and the accounts that finished the
// same title in another entry (another media group). Finished is
// completion >= Watched (0.95), so a book read to its last pages counts.
var watchedFileQueries = map[string][3]string{
	"movie": {
		"select id from movie_files where movie_id = ?",
		"select id from movie_files where location = ?",
		"select distinct h.username from movie_files f inner join movie_files f2 on f2.dbmovie_id = f.dbmovie_id " +
			"and f2.movie_id <> f.movie_id inner join play_history h on h.file_id = f2.id and h.kind = 'movie' " +
			"where f.id = ? and f.dbmovie_id > 0 and h.completion >= 0.95",
	},
	"episode": {
		"select id from serie_episode_files where serie_episode_id = ?",
		"select id from serie_episode_files where location = ?",
		"select distinct h.username from serie_episode_files f inner join serie_episode_files f2 " +
			"on f2.dbserie_episode_id = f.dbserie_episode_id and f2.serie_episode_id <> f.serie_episode_id " +
			"inner join play_history h on h.file_id = f2.id and h.kind = 'episode' " +
			"where f.id = ? and f.dbserie_episode_id > 0 and h.completion >= 0.95",
	},
	"book": {
		"select id from book_files where book_id = ?",
		"select id from book_files where location = ?",
		"select distinct h.username from book_files f inner join book_files f2 on f2.dbbook_id = f.dbbook_id " +
			"and f2.book_id <> f.book_id inner join play_history h on h.file_id = f2.id and h.kind = 'book' " +
			"where f.id = ? and f.dbbook_id > 0 and h.completion >= 0.95",
	},
	"comic": {
		"select id from comic_files where comic_id = ?",
		"select id from comic_files where location = ?",
		"select distinct h.username from comic_files f inner join comic_files f2 on f2.dbcomic_id = f.dbcomic_id " +
			"and f2.comic_id <> f.comic_id inner join play_history h on h.file_id = f2.id and h.kind = 'comic' " +
			"where f.id = ? and f.dbcomic_id > 0 and h.completion >= 0.95",
	},
}

// WatchedUsers are the accounts that finished a file of the movie or
// episode entries (movie_id, serie_episode_id): taken before the files are
// replaced, so the new file stays watched for them (InheritWatched).
func WatchedUsers(kind *string, entryIDs ...uint) []string {
	q, ok := watchedFileQueries[*kind]
	if !ok {
		return nil
	}

	var users []string

	for entryIndex := range entryIDs {
		files := GetrowsN[uint](false, 4, q[0], &entryIDs[entryIndex])
		for fileIndex := range files {
			names := GetrowsN[string](
				false,
				4,
				"select username from play_history where kind = ? and file_id = ? and completion >= 0.95",
				kind,
				&files[fileIndex],
			)
			for nameIndex := range names {
				if !slices.Contains(users, names[nameIndex]) {
					users = append(users, names[nameIndex])
				}
			}
		}
	}

	return users
}

// InheritWatched gives the file now at location the watched state its
// title had: for the accounts in users (who finished the files it
// replaces) and for those that finished the same movie or episode in
// another media group and share their watched state across groups.
func InheritWatched(kind, location *string, users []string) {
	q, ok := watchedFileQueries[*kind]
	if !ok {
		return
	}

	files := GetrowsN[uint](false, 2, q[1], location)
	for fileIndex := range files {
		names := slices.Clone(users)

		others := GetrowsN[string](false, 4, q[2], &files[fileIndex])
		for otherIndex := range others {
			if ShareWatched != nil && ShareWatched(&others[otherIndex]) &&
				!slices.Contains(names, others[otherIndex]) {
				names = append(names, others[otherIndex])
			}
		}

		for nameIndex := range names {
			ExecN(
				`insert into play_history (username, kind, file_id, completion, plays) values (?, ?, ?, 1, 0)
				on conflict (username, kind, file_id) do update set completion = 1, position = 0 where completion < 1`,
				&names[nameIndex],
				kind,
				&files[fileIndex],
			)
		}
	}
}

// PlayStaleDays: what an account last played longer ago than this leaves
// Continue and Next up, unless it set other days.
const PlayStaleDays = "60"

const (
	// ContinueDaysSetting and NextUpDaysSetting are the settings keys of the
	// days after its last play a started title leaves Continue and a series
	// leaves Next up: "" PlayStaleDays, "0" never.
	ContinueDaysSetting = "continue_days"
	NextUpDaysSetting   = "nextup_days"
	// MaxStaleDays is the most they may be set to.
	MaxStaleDays = 3650
)

// ContinueSince is the condition on play_history h for what the account
// played recently enough to continue ("" when all is).
func ContinueSince(username *string) string {
	since := playedSince(username, ContinueDaysSetting)
	if since == "" {
		return ""
	}

	return logger.JoinStrings(" and h.updated_at >= ", since)
}

// playedSince is the SQL time from which on a play counts by the account's
// days of the setting key ("" without a limit).
func playedSince(username *string, key string) string {
	days := PlayStaleDays

	if s := GetUserSetting(username, new(key)); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= MaxStaleDays {
			days = strconv.Itoa(n)
		}
	}

	if days == "0" {
		return ""
	}

	return logger.JoinStrings("datetime('now', 'localtime', '-", days, " days')")
}

// DropContinue clears where the account stopped in the unfinished files of
// a list entry: it leaves the Continue row and plays from the start.
func DropContinue(username, kind *string, filesTable, entryColumn string, entryID *uint64) error {
	return ExecNErr(
		logger.JoinStrings(
			"update play_history set position = 0 where username = ? and kind = ? and completion < ? and file_id in ",
			"(select id from ",
			filesTable,
			" where ",
			entryColumn,
			" = ?)",
		),
		username,
		kind,
		Watched,
		entryID,
	)
}

// NextUpHiddenSetting is the settings key of the series an account removed from
// Next up: series id -> its last play then.
const NextUpHiddenSetting = "nextup_hidden"

// NextUpSeries returns the series the account watched in its days of
// NextUpDaysSetting, latest first, without those it removed from Next up and
// didn't play since.
func NextUpSeries(username *string, limit *int) []uint64 {
	having := ""
	if since := playedSince(username, NextUpDaysSetting); since != "" {
		having = logger.JoinStrings("having max(h.updated_at) >= ", since)
	}

	rows := StructscanT[struct {
		ID   uint64 `db:"serie_id"`
		Last string `db:"last"`
	}](
		false,
		uint(max(*limit, 0)),
		logger.JoinStrings(
			"select f.serie_id, max(h.updated_at) as last from play_history h inner join serie_episode_files f on f.id = h.file_id "+
				"where h.username = ? and h.kind = 'episode' group by f.serie_id ",
			having,
			" order by last desc limit ?",
		),
		username,
		limit,
	)

	hidden := nextUpHiddenOf(username)
	out := make([]uint64, 0, len(rows))

	for rowIndex := range rows {
		r := rows[rowIndex]
		if h, ok := hidden[r.ID]; !ok || r.Last > h {
			out = append(out, r.ID)
		}
	}

	return out
}

// HideNextUp removes a series from the account's Next up until it plays an
// episode of it again.
func HideNextUp(username *string, serieID *uint64) error {
	hidden := nextUpHiddenOf(username)

	hidden[*serieID] = Getdatarow[string](
		false,
		"select coalesce(max(h.updated_at), datetime('now', 'localtime')) from play_history h "+
			"inner join serie_episode_files f on f.id = h.file_id where h.username = ? and h.kind = 'episode' and f.serie_id = ?",
		username,
		serieID,
	)

	b, err := json.Marshal(hidden)
	if err != nil {
		return err
	}

	return SetUserSetting(username, new(NextUpHiddenSetting), new(string(b)))
}

func nextUpHiddenOf(username *string) map[uint64]string {
	hidden := make(map[uint64]string)
	if s := GetUserSetting(username, new(string(NextUpHiddenSetting))); s != "" {
		_ = json.Unmarshal([]byte(s), &hidden)
	}

	return hidden
}

// ContinueItem is a file the account started and didn't finish.
type ContinueItem struct {
	FileID     uint    `db:"file_id"`
	EntryID    uint    `db:"entry_id"`
	DbID       uint    `db:"db_id"`
	Title      string  `db:"title"`
	Sub        string  `db:"sub"`
	Position   float64 `db:"position"`
	Duration   float64 `db:"duration"`
	Completion float64 `db:"completion"`

	// Over the whole entry (an audiobook's parts): time left in seconds and
	// how far it got; for one file the file's.
	Left     float64 `db:"-"`
	Progress float64 `db:"-"`
	Part     int     `db:"-"` // audiobooks: the part (1-based) of Parts
	Parts    int     `db:"-"`
}

// continueQueries select the started files of a kind with their entry, its
// metadata row (for the cover) and what to show.
var continueQueries = map[string]string{
	"movie": `select h.file_id, e.id as entry_id, e.dbmovie_id as db_id, coalesce(d.title, '') as title,
		coalesce(cast(d.year as text), '') as sub, h.position, h.duration, h.completion
		from play_history h inner join movie_files f on f.id = h.file_id inner join movies e on e.id = f.movie_id
		inner join dbmovies d on d.id = e.dbmovie_id`,
	"episode": `select h.file_id, e.id as entry_id, e.dbserie_id as db_id, coalesce(d.seriename, '') as title,
		trim(coalesce(de.identifier, '') || ' ' || coalesce(de.title, '')) as sub, h.position, h.duration, h.completion
		from play_history h inner join serie_episode_files f on f.id = h.file_id inner join series e on e.id = f.serie_id
		inner join dbseries d on d.id = e.dbserie_id left join dbserie_episodes de on de.id = f.dbserie_episode_id`,
	"audiobook": `select h.file_id, e.id as entry_id, e.dbaudiobook_id as db_id, coalesce(d.title, '') as title,
		'' as sub, h.position, h.duration, h.completion
		from play_history h inner join audiobook_files f on f.id = h.file_id inner join audiobooks e on e.id = f.audiobook_id
		inner join dbaudiobooks d on d.id = e.dbaudiobook_id`,
}

// ContinuePlaying returns the account's started, unfinished files of kind
// in the lists, most recent first.
func ContinuePlaying(username, kind *string, lists []string, limit int) []ContinueItem {
	query, ok := continueQueries[*kind]
	if !ok || len(lists) == 0 {
		return nil
	}

	args := []any{username, kind, Watched}
	for listIndex := range lists {
		l := lists[listIndex]

		args = append(args, l)
	}

	// Several started files of one entry (parts, episodes): the latest only.
	args = append(args, limit*8)

	rows := StructscanT[ContinueItem](
		false,
		uint(max(limit, 0)),
		logger.JoinStrings(
			query,
			" where h.username = ? and h.kind = ? and h.completion > 0.02 and h.completion < ? and h.position > 30",
			ContinueSince(username),
			" and e.listname collate nocase in (?",
			strings.Repeat(", ?", len(lists)-1),
			") order by h.updated_at desc, h.id desc limit ?",
		),
		args...)

	seen := make(map[uint]bool)
	out := rows[:0]

	for rowIndex := range rows {
		r := rows[rowIndex]
		if seen[r.EntryID] || len(out) >= limit {
			continue
		}

		seen[r.EntryID] = true
		r.Left, r.Progress = max(r.Duration-r.Position, 0), r.Completion

		if *kind == "audiobook" {
			bookProgress(&r)
		}

		out = append(out, r)
	}

	return out
}

// bookProgress sets an audiobook item's part, the time left of the whole
// book and its progress, from the parts' running times.
func bookProgress(r *ContinueItem) {
	parts := StructscanT[struct {
		ID        uint    `db:"id"`
		RuntimeMS float64 `db:"runtime_ms"`
	}](false, 16, "select id, coalesce(runtime_ms, 0) as runtime_ms from audiobook_files where audiobook_id = ? "+
		"order by coalesce(disc_number, 0), coalesce(track_number, 0), location", &r.EntryID)
	if len(parts) < 2 {
		return
	}

	total, done := 0.0, 0.0

	for partIndex := range parts {
		p := &parts[partIndex]

		length := p.RuntimeMS / 1000

		switch {
		case p.ID == r.FileID:
			r.Part = partIndex + 1
			length = max(length, r.Duration)

			done += min(r.Position, length)

		case r.Part == 0:
			done += length // parts before the current one count as heard
		}

		total += length
	}

	r.Parts = len(parts)
	if r.Part == 0 || total <= 0 {
		r.Part, r.Parts = 0, 0
		return
	}

	r.Left, r.Progress = max(total-done, 0), done/total
}

// LastPlayedFile is the file of a list entry (files table and its column
// referencing the entry) the account played last (0: none).
func LastPlayedFile(username, kind *string, filesTable, entryColumn string, entryID *uint64) uint {
	return Getdatarow[uint](
		false,
		logger.JoinStrings(
			"select h.file_id from play_history h inner join ",
			filesTable,
			" f on f.id = h.file_id ",
			"where h.username = ? and h.kind = ? and h.plays > 0 and f.",
			entryColumn,
			" = ? order by h.updated_at desc, h.id desc limit 1",
		),
		username,
		kind,
		entryID,
	)
}

// FinishAudiobook marks every part of an audiobook heard when the account
// finished its last part (in playing order); true when it did.
func FinishAudiobook(username *string, fileID *uint) bool {
	last := Getdatarow[uint](
		false,
		`select f2.id from audiobook_files f inner join audiobook_files f2 on f2.audiobook_id = f.audiobook_id
		where f.id = ? order by coalesce(f2.disc_number, 0) desc, coalesce(f2.track_number, 0) desc, f2.location desc limit 1`,
		fileID,
	)
	if last == 0 || last != *fileID {
		return false
	}

	return ExecNErr(`insert into play_history (username, kind, file_id, completion, plays)
		select ?, 'audiobook', f2.id, 1, 0 from audiobook_files f inner join audiobook_files f2 on f2.audiobook_id = f.audiobook_id where f.id = ?
		on conflict (username, kind, file_id) do update set completion = 1, position = 0`, username, fileID) == nil
}

// SetEntryWatched marks every file of a list entry (files table and its
// column referencing the entry) watched, or removes their history.
func SetEntryWatched(
	username, kind *string, filesTable, entryColumn string,
	entryID *uint64,
	watched bool,
) error {
	shareWatched(
		username,
		kind,
		watched,
		logger.JoinStrings("select id from ", filesTable, " where ", entryColumn, " = ?"),
		entryID,
	)

	if !watched {
		return ExecNErr(
			logger.JoinStrings(
				"delete from play_history where username = ? and kind = ? and file_id in (select id from ",
				filesTable,
				" where ",
				entryColumn,
				" = ?)",
			),
			username,
			kind,
			entryID,
		)
	}

	return ExecNErr(
		logger.JoinStrings(
			"insert into play_history (username, kind, file_id, completion, plays) select ?, ?, id, 1, 0 from ",
			filesTable,
			" where ",
			entryColumn,
			" = ? on conflict (username, kind, file_id) do update set completion = 1, position = 0, ",
			"updated_at = datetime('now','localtime')",
		),
		username,
		kind,
		entryID,
	)
}

// ImportPlayPosition takes over where an account stopped in a file
// elsewhere (a media server): only when it has no history of the file, and
// not as a play of its own.
func ImportPlayPosition(username, kind *string, fileID *uint, position, duration *float64) error {
	completion := 0.0
	if *duration > 0 {
		completion = min(max(*position / *duration, 0), 1)
	}

	return ExecNErr(
		`insert or ignore into play_history (username, kind, file_id, position, duration, completion, plays)
		values (?, ?, ?, ?, ?, ?, 0)`,
		username,
		kind,
		fileID,
		position,
		duration,
		&completion,
	)
}
