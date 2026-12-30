-- How the songs sound (job Analyze Music, music_analysis), for the DJ
-- playlists and "similar songs". One row per song file; file_size tells
-- whether the file is still the analysed one. status 0: analysed, 1: the
-- file couldn't be analysed. title, artist, genre, year: from the file's
-- tags. genres: the genre families as bits (musicdj.Genre). energy: 0 calm
-- to 100 powerful. music_key: 0-11 C to B major, 12-23 C to B minor, -1
-- unknown. profile: the sound profile (musicdj.Sound).
CREATE TABLE IF NOT EXISTS "track_analysis" (
	"file_id" integer PRIMARY KEY REFERENCES album_files(id) ON DELETE CASCADE,
	"analyzed_at" datetime NOT NULL DEFAULT current_timestamp,
	"file_size" integer NOT NULL DEFAULT 0,
	"status" integer NOT NULL DEFAULT 0,
	"title" text NOT NULL DEFAULT '',
	"artist" text NOT NULL DEFAULT '',
	"genre" text NOT NULL DEFAULT '',
	"genres" integer NOT NULL DEFAULT 0,
	"year" integer NOT NULL DEFAULT 0,
	"bpm" real NOT NULL DEFAULT 0,
	"energy" real NOT NULL DEFAULT 0,
	"music_key" integer NOT NULL DEFAULT -1,
	"profile" blob
);
