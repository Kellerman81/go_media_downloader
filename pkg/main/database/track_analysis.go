package database

import "database/sql"

// TrackAnalysis is how a song file sounds (track_analysis).
type TrackAnalysis struct {
	FileID     uint         `db:"file_id"`
	AnalyzedAt sql.NullTime `db:"analyzed_at"`
	FileSize   int64        `db:"file_size"`
	Status     int          `db:"status"` // TrackAnalyzed, TrackFailed
	Title      string       `db:"title"`
	Artist     string       `db:"artist"`
	Genre      string       `db:"genre"`
	Genres     int64        `db:"genres"` // musicdj.Genre
	Year       int          `db:"year"`
	BPM        float64      `db:"bpm"`
	Energy     float64      `db:"energy"`
	MusicKey   int          `db:"music_key"`
	Profile    []byte       `db:"profile"`
}

const (
	TrackAnalyzed = 0
	TrackFailed   = 1
)

// TrackToAnalyze is a song file without a current analysis.
type TrackToAnalyze struct {
	ID       uint   `db:"id"`
	Location string `db:"location"`
	Size     int64  `db:"file_size"`
	Runtime  int64  `db:"runtime_ms"`
	Album    string `db:"album"`
	Artist   string `db:"artist"`
	Genres   string `db:"genres"`
	Title    string `db:"title"`
}

const trackToAnalyze = `SELECT f.id, COALESCE(f.location, '') AS location, COALESCE(f.file_size, 0) AS file_size,
	COALESCE(f.runtime_ms, 0) AS runtime_ms, COALESCE(d.title, '') AS album, COALESCE(d.genres, '') AS genres,
	COALESCE(tr.title, '') AS title, COALESCE((SELECT ar.name FROM dbalbum_artists da INNER JOIN dbartists ar ON ar.id = da.dbartist_id
		WHERE da.dbalbum_id = d.id ORDER BY da.position LIMIT 1), '') AS artist
	FROM album_files f INNER JOIN albums e ON e.id = f.album_id INNER JOIN dbalbums d ON d.id = e.dbalbum_id
	LEFT JOIN dbtracks tr ON tr.id = f.dbtrack_id LEFT JOIN track_analysis a ON a.file_id = f.id `

// TracksToAnalyze returns the next songs from an ID on that have no
// analysis, or whose file changed since.
func TracksToAnalyze(from *uint, limit *int) []TrackToAnalyze {
	return StructscanT[TrackToAnalyze](false, uint(*limit), trackToAnalyze+
		"WHERE f.id >= ? AND (a.file_id IS NULL OR a.file_size <> COALESCE(f.file_size, 0)) ORDER BY f.id LIMIT ?", from, limit)
}

// TrackByID returns a song file as TracksToAnalyze does; ID 0 when there
// is none.
func TrackByID(id *uint) TrackToAnalyze {
	if rows := StructscanT[TrackToAnalyze](false, 1, trackToAnalyze+"WHERE f.id = ?", id); len(rows) > 0 {
		return rows[0]
	}

	return TrackToAnalyze{}
}

// SaveTrackAnalysis stores the analysis of a song.
func SaveTrackAnalysis(a *TrackAnalysis) error {
	return ExecNErr(
		`insert into track_analysis (file_id, file_size, status, title, artist, genre, genres, year, bpm, energy, music_key, profile)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict (file_id) do update set file_size = excluded.file_size, status = excluded.status, title = excluded.title,
		artist = excluded.artist, genre = excluded.genre, genres = excluded.genres, year = excluded.year, bpm = excluded.bpm,
		energy = excluded.energy, music_key = excluded.music_key, profile = excluded.profile, analyzed_at = current_timestamp`,
		&a.FileID, &a.FileSize, &a.Status, &a.Title, &a.Artist, &a.Genre, &a.Genres, &a.Year, &a.BPM, &a.Energy,
		&a.MusicKey, &a.Profile,
	)
}
