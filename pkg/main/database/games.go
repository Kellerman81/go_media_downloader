package database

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
}

// GameColumns are the columns of Game.
const GameColumns = "id, media_group, system, location, title, region, year, flags, file_size, file_mtime, cover, favorite, igdb_id, ss_id, crc, created_at"

// GameFileState is what a scan compares to see whether a file changed.
type GameFileState struct {
	ID        uint   `db:"id"`
	Location  string `db:"location"`
	FileSize  int64  `db:"file_size"`
	FileMtime int64  `db:"file_mtime"`
}

// GameFileStates are the files of a group as last scanned.
func GameFileStates(group string) []GameFileState {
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
func MoveGame(id uint, location string, size, mtime int64) error {
	return ExecNErr("update games set location = ?, file_size = ?, file_mtime = ? where id = ?",
		location, size, mtime, id)
}

// DeleteGames removes games whose files are gone.
func DeleteGames(ids []uint) {
	for i := range ids {
		ExecN("delete from games where id = ?", &ids[i])
	}
}

// DeleteGameGroupsExcept removes the games of groups no longer configured.
func DeleteGameGroupsExcept(groups []string) {
	if len(groups) == 0 {
		ExecN("delete from games")

		return
	}

	args := make([]any, len(groups))
	for i := range groups {
		args[i] = groups[i]
	}

	ExecN(
		"delete from games where lower(media_group) not in (lower(?)"+repeatString(
			",lower(?)",
			len(groups)-1,
		)+")",
		args...)
}

func repeatString(s string, n int) string {
	out := ""
	for range n {
		out += s
	}

	return out
}

// GetGame returns one game.
func GetGame(id uint) (*Game, error) {
	return Structscan[Game]("select "+GameColumns+" from games where id = ?", false, &id)
}

// SetGameFavorite marks or unmarks a game as favorite.
func SetGameFavorite(id uint, on bool) {
	ExecN("update games set favorite = ? where id = ?", &on, &id)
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

// GameWantedList returns the wanted games of a group (all states), newest first.
func GameWantedList(group string) []GameWanted {
	return StructscanT[GameWanted](
		false,
		32,
		"select "+gameWantedColumns+" from game_wanted where media_group = ? collate nocase order by id desc",
		group,
	)
}

// GameWantedByStatus returns the wanted games in a state.
func GameWantedByStatus(status string) []GameWanted {
	return StructscanT[GameWanted](
		false,
		32,
		"select "+gameWantedColumns+" from game_wanted where status = ? order by searched_at nulls first, id",
		status,
	)
}

// GetGameWanted returns one wanted game.
func GetGameWanted(id uint) (*GameWanted, error) {
	return Structscan[GameWanted](
		"select "+gameWantedColumns+" from game_wanted where id = ?",
		false,
		&id,
	)
}

// SetGameWanted stores the state of a wanted game.
func SetGameWanted(w *GameWanted, searched bool) {
	searchedSQL := ""
	if searched {
		searchedSQL = ", searched_at = current_timestamp"
	}

	ExecN(
		"update game_wanted set status = ?, release_title = ?, download_id = ?, message = ?"+searchedSQL+" where id = ?",
		&w.Status,
		&w.ReleaseTitle,
		&w.DownloadID,
		&w.Message,
		&w.ID,
	)
}

// DeleteGameWanted removes a wanted game.
func DeleteGameWanted(id uint) {
	ExecN("delete from game_wanted where id = ?", &id)
}

// GamesWithoutCover are the best-looking games (no hidden flags, no cover,
// not looked up yet: no crc) of ROM systems, for the cover lookup.
func GamesWithoutCover(limit int) []Game {
	return StructscanT[Game](
		false,
		uint(max(limit, 0)),
		"select "+GameColumns+` from games where cover = '' and crc = ''
		and system not in ('windows', 'dos', 'scummvm') and instr(',' || flags || ',', ',bad,') = 0 and instr(',' || flags || ',', ',hack,') = 0
		order by instr(',' || flags || ',', ',verified,') = 0, id limit ?`,
		&limit,
	)
}

// SetGameMatch stores what ScreenScraper said about a game: its id (0 not
// found), the CRC ("-" when it couldn't be read; a CRC marks the game as
// looked up) and the cover file.
func SetGameMatch(id, ssID uint, crc, cover string) {
	ExecN(
		"update games set ss_id = ?, crc = ?, cover = case when ? <> '' then ? else cover end where id = ?",
		&ssID,
		&crc,
		&cover,
		&cover,
		&id,
	)
}
