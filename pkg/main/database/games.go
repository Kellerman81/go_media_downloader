package database

import "github.com/Kellerman81/go_media_downloader/pkg/main/logger"

// Game is a game file of a games group (games table).
type Game struct {
	ID         uint   `db:"id"`
	MediaGroup string `db:"media_group"` // group name without game_
	System     string `db:"system"`      // snes, gba, dos, windows, ...
	Location   string `db:"location"`
	Title      string `db:"title"`
	Region     string `db:"region"`
	Year       int    `db:"year"`
	Flags      string `db:"flags"` // comma-separated: bad, hack, translation, beta, proto, demo, pirate, unlicensed, alt, verified
	FileSize   int64  `db:"file_size"`
	FileMtime  int64  `db:"file_mtime"`
	Cover      string `db:"cover"`
	Favorite   bool   `db:"favorite"`
	IgdbID     uint   `db:"igdb_id"`
	SsID       uint   `db:"ss_id"`
	CRC        string `db:"crc"`
	CreatedAt  string `db:"created_at"`
	GameMeta
}

// GameMeta is what IGDB or TheGamesDB tell about a game.
type GameMeta struct {
	Genres      string `db:"genres"`       // comma-separated names
	Summary     string `db:"summary"`      // description
	ReleaseDate string `db:"release_date"` // YYYY-MM-DD
	AgeRating   string `db:"age_rating"`   // "PEGI 12, ESRB T"
	AgeMin      int    `db:"age_min"`      // the age of the preferred rating, 0 none
	TgdbID      uint   `db:"tgdb_id"`
	MetaState   int    `db:"meta_state"` // 0 not looked up, 1 found, 2 not found
}

// GameColumns are the columns of Game.
const GameColumns = "id, media_group, system, location, title, region, year, flags, file_size, file_mtime, cover, favorite, igdb_id, ss_id, crc, created_at, " +
	"genres, summary, release_date, age_rating, age_min, tgdb_id, meta_state"

// Game metadata states.
const (
	GameMetaNone     = 0
	GameMetaFound    = 1
	GameMetaNotFound = 2
	GameMetaTGDB     = 3 // not on IGDB, TheGamesDB still to ask (its allowance was used up)
)

// GamesWithoutMeta are games not looked up yet, the newest first; with
// tgdb also those only TheGamesDB is still to be asked about.
func GamesWithoutMeta(limit *int, tgdb *bool) []Game {
	return StructscanT[Game](
		false,
		0,
		"select "+GameColumns+" from games where meta_state = 0 or (? and meta_state = 3) order by id desc limit ?",
		tgdb,
		limit,
	)
}

// SetGameMeta stores what was found (state 1) or that nothing was (2);
// the cover only when given, the ids only when found.
func SetGameMeta(id *uint, igdbID *uint, m *GameMeta, cover *string) {
	ExecN(
		`update games set genres = ?, summary = ?, release_date = ?, age_rating = ?, age_min = ?, tgdb_id = ?, meta_state = ?,
		igdb_id = case when ? > 0 then ? else igdb_id end, cover = case when ? <> '' then ? else cover end where id = ?`,
		&m.Genres,
		&m.Summary,
		&m.ReleaseDate,
		&m.AgeRating,
		&m.AgeMin,
		&m.TgdbID,
		&m.MetaState,
		igdbID,
		igdbID,
		cover,
		cover,
		id,
	)
}

// SetGameMetaState marks a game looked up without a match; what an earlier
// lookup found stays.
func SetGameMetaState(id *uint, state *int) {
	ExecN("update games set meta_state = ? where id = ?", state, id)
}

// GameMetaSibling is another file of the same game (system and title)
// whose metadata was found, nil none.
func GameMetaSibling(g *Game) *Game {
	r := StructscanT[Game](false, 1, "select "+GameColumns+
		" from games where system = ? and lower(title) = lower(?) and meta_state = 1 and id != ? limit 1",
		&g.System, &g.Title, &g.ID)
	if len(r) == 0 {
		return nil
	}

	return &r[0]
}

// ResetGameMeta has a game looked up again.
func ResetGameMeta(id *uint) {
	ExecN("update games set meta_state = 0 where id = ?", id)
}

// GameFileState is what a scan compares to see whether a file changed.
type GameFileState struct {
	ID        uint   `db:"id"`
	Location  string `db:"location"`
	FileSize  int64  `db:"file_size"`
	FileMtime int64  `db:"file_mtime"`
}

// GameFileStates are the files of a group as last scanned.
func GameFileStates(group *string) []GameFileState {
	return StructscanT[GameFileState](
		false,
		0,
		"select id, location, file_size, file_mtime from games where media_group = ?",
		group,
	)
}

// UpsertGame stores a scanned file (by location); the favorite and the
// matched ids stay.
func UpsertGame(g *Game) error {
	return ExecNErr(
		`insert into games (media_group, system, location, title, region, year, flags, file_size, file_mtime, cover)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict(location) do update set media_group = excluded.media_group, system = excluded.system, title = excluded.title,
			region = excluded.region, year = excluded.year, flags = excluded.flags, file_size = excluded.file_size,
			file_mtime = excluded.file_mtime, cover = case when excluded.cover <> '' then excluded.cover else cover end`,
		&g.MediaGroup,
		&g.System,
		&g.Location,
		&g.Title,
		&g.Region,
		&g.Year,
		&g.Flags,
		&g.FileSize,
		&g.FileMtime,
		&g.Cover,
	)
}

// MoveGame points a game at another file (its zip was unpacked), keeping
// its favorite and play state.
func MoveGame(id *uint, location *string, size, mtime *int64) error {
	return ExecNErr("update games set location = ?, file_size = ?, file_mtime = ? where id = ?",
		location, size, mtime, id)
}

// DeleteGames removes games whose files are gone.
func DeleteGames(ids []uint) {
	for idIndex := range ids {
		ExecN("delete from games where id = ?", &ids[idIndex])
	}
}

// DeleteGameGroupsExcept removes the games of groups no longer configured.
func DeleteGameGroupsExcept(groups []string) {
	if len(groups) == 0 {
		ExecN("delete from games")

		return
	}

	args := make([]any, len(groups))
	for groupIndex := range groups {
		args[groupIndex] = &groups[groupIndex]
	}

	ExecN(
		logger.JoinStrings(
			"delete from games where lower(media_group) not in (lower(?)",
			repeatString(
				",lower(?)",
				len(groups)-1,
			),
			")",
		),
		args...)
}

func repeatString(s string, n int) string {
	out := ""
	for range n {
		out = logger.JoinStrings(out, s)
	}

	return out
}

// GetGame returns one game.
func GetGame(id *uint) (*Game, error) {
	return Structscan[Game]("select "+GameColumns+" from games where id = ?", false, id)
}

// GameWanted is a wanted game (game_wanted).
type GameWanted struct {
	ID           uint   `db:"id"`
	MediaGroup   string `db:"media_group"`
	System       string `db:"system"`
	IgdbID       uint   `db:"igdb_id"`
	Title        string `db:"title"`
	Year         int    `db:"year"`
	CoverURL     string `db:"cover_url"`
	Status       string `db:"status"` // wanted, downloading, done, failed
	ReleaseTitle string `db:"release_title"`
	DownloadID   string `db:"download_id"`
	Message      string `db:"message"`
	SearchedAt   string `db:"searched_at"`
	AddedBy      string `db:"added_by"`
	CreatedAt    string `db:"created_at"`
}

// The states of a wanted game.
const (
	GameWantedOpen        = "wanted"
	GameWantedDownloading = "downloading"
	GameWantedDone        = "done"
)

const gameWantedColumns = "id, media_group, system, igdb_id, title, year, cover_url, status, release_title, download_id, message, " +
	"coalesce(searched_at, '') as searched_at, added_by, created_at"

// AddGameWanted adds a wanted game; false when it is wanted already.
func AddGameWanted(w *GameWanted) (bool, error) {
	n := Getdatarow[int](
		false,
		"select count() from game_wanted where media_group = ? and system = ? and igdb_id = ? and title = ?",
		&w.MediaGroup,
		&w.System,
		&w.IgdbID,
		&w.Title,
	)
	if n > 0 {
		return false, nil
	}

	return true, ExecNErr(
		"insert into game_wanted (media_group, system, igdb_id, title, year, cover_url, added_by) values (?, ?, ?, ?, ?, ?, ?)",
		&w.MediaGroup,
		&w.System,
		&w.IgdbID,
		&w.Title,
		&w.Year,
		&w.CoverURL,
		&w.AddedBy,
	)
}

// FindGameWanted is a group's wanted game of a system by its title (one
// added without IGDB); nil none.
func FindGameWanted(group, system, title *string) *GameWanted {
	list := StructscanT[GameWanted](
		false,
		1,
		"select "+gameWantedColumns+" from game_wanted where media_group = ? and system = ? "+
			"and igdb_id = 0 and title = ? limit 1",
		group,
		system,
		title,
	)
	if len(list) == 0 {
		return nil
	}

	return &list[0]
}

// GameWantedList returns the wanted games of a group (all states), newest first.
func GameWantedList(group *string) []GameWanted {
	return StructscanT[GameWanted](
		false,
		32,
		"select "+gameWantedColumns+" from game_wanted where media_group = ? collate nocase order by id desc",
		group,
	)
}

// GameWantedByStatus returns the wanted games in a state.
func GameWantedByStatus(status *string) []GameWanted {
	return StructscanT[GameWanted](
		false,
		32,
		"select "+gameWantedColumns+" from game_wanted where status = ? order by searched_at nulls first, id",
		status,
	)
}

// GetGameWanted returns one wanted game.
func GetGameWanted(id *uint) (*GameWanted, error) {
	return Structscan[GameWanted](
		"select "+gameWantedColumns+" from game_wanted where id = ?",
		false,
		id,
	)
}

// SetGameWanted stores the state of a wanted game.
func SetGameWanted(w *GameWanted, searched bool) {
	searchedSQL := ""
	if searched {
		searchedSQL = ", searched_at = current_timestamp"
	}

	ExecN(
		logger.JoinStrings(
			"update game_wanted set status = ?, release_title = ?, download_id = ?, message = ?",
			searchedSQL,
			" where id = ?",
		),
		&w.Status,
		&w.ReleaseTitle,
		&w.DownloadID,
		&w.Message,
		&w.ID,
	)
}

// DeleteGameWanted removes a wanted game.
func DeleteGameWanted(id *uint) {
	ExecN("delete from game_wanted where id = ?", id)
}

// GamesWithoutCover are the best-looking games (no hidden flags, no cover,
// not looked up yet: no crc) of ROM systems, for the cover lookup.
func GamesWithoutCover(limit *int) []Game {
	return StructscanT[Game](
		false,
		uint(max(*limit, 0)),
		"select "+GameColumns+` from games where cover = '' and crc = ''
		and system not in ('windows', 'dos', 'scummvm') and instr(',' || flags || ',', ',bad,') = 0 and instr(',' || flags || ',', ',hack,') = 0
		order by instr(',' || flags || ',', ',verified,') = 0, id limit ?`,
		limit,
	)
}

// SetGameMatch stores what ScreenScraper said about a game: its id (0 not
// found), the CRC ("-" when it couldn't be read; a CRC marks the game as
// looked up) and the cover file.
func SetGameMatch(id, ssID *uint, crc, cover *string) {
	ExecN(
		"update games set ss_id = ?, crc = ?, cover = case when ? <> '' then ? else cover end where id = ?",
		ssID,
		crc,
		cover,
		cover,
		id,
	)
}

// GameGroupStat is what the Statistics page shows of a game group.
type GameGroupStat struct {
	Group     string `db:"media_group"`
	Games     int    `db:"games"`
	Bytes     int64  `db:"bytes"`
	Systems   int    `db:"systems"`
	Favorites int    `db:"favorites"`
	Covers    int    `db:"covers"`
	Wanted    int    `db:"wanted"`
}

// GameGroupStats are the statistics of every game group.
func GameGroupStats() []GameGroupStat {
	return StructscanT[GameGroupStat](false, 4, "select g.media_group, count() as games, "+
		"coalesce(sum(g.file_size), 0) as bytes, count(distinct g.system) as systems, "+
		// Favorites are per account (settings fav_games): the games any marked.
		"(select count(distinct f.value) from users u, json_each(case when json_valid(u.settings) then (case when json_valid(json_extract(u.settings, '$.fav_games')) "+
		"then json_extract(u.settings, '$.fav_games') else '[]' end) else '[]' end) f inner join games x on x.id = f.value "+
		"where x.media_group = g.media_group) as favorites, coalesce(sum(g.cover <> ''), 0) as covers, "+
		"(select count() from game_wanted w where w.media_group = g.media_group and w.status <> 'done') as wanted "+
		"from games g group by g.media_group order by g.media_group")
}

// GameSystemStat is a system of a game group with its games.
type GameSystemStat struct {
	System string `db:"system"`
	Games  int    `db:"games"`
	Bytes  int64  `db:"bytes"`
}

// GameSystemStats are the systems of a game group, the biggest first.
func GameSystemStats(group *string) []GameSystemStat {
	return StructscanT[GameSystemStat](
		false,
		32,
		"select system, count() as games, coalesce(sum(file_size), 0) as bytes "+
			"from games where media_group = ? group by system order by 2 desc",
		group,
	)
}
