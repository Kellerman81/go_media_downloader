-- An account's own ratings, 1 to 5 stars. kind and item_id name the
-- metadata row, so a rating counts in every media group that has the
-- title: movie (dbmovies), series (dbseries), episode (dbserie_episodes),
-- album (dbalbums), track (dbtracks), artist (dbartists), audiobook
-- (dbaudiobooks), book (dbbooks), author (dbauthors), comic (dbcomics),
-- person (the TMDB person id of media_cast).
CREATE TABLE IF NOT EXISTS ratings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at DATETIME NOT NULL DEFAULT current_timestamp,
	updated_at DATETIME NOT NULL DEFAULT current_timestamp,
	username TEXT NOT NULL COLLATE NOCASE,
	kind TEXT NOT NULL,
	item_id INTEGER NOT NULL,
	rating INTEGER NOT NULL,
	UNIQUE (username, kind, item_id)
);
CREATE INDEX IF NOT EXISTS idx_ratings_item ON ratings (kind, item_id);
CREATE TRIGGER IF NOT EXISTS tg_ratings_updated_at AFTER UPDATE ON ratings FOR EACH ROW BEGIN UPDATE ratings SET updated_at = current_timestamp WHERE id = old.id; END;

-- The production companies (role 'production') and TV networks (role
-- 'network') of a movie (kind 'movie', dbmovies id) or series (kind
-- 'series', dbseries id), saved from TMDB with the cast: the suggestions
-- read them.
CREATE TABLE IF NOT EXISTS media_companies (
	id INTEGER PRIMARY KEY,
	created_at DATETIME NOT NULL DEFAULT current_timestamp,
	updated_at DATETIME NOT NULL DEFAULT current_timestamp,
	kind TEXT NOT NULL,
	db_id INTEGER NOT NULL,
	role TEXT NOT NULL,
	position INTEGER NOT NULL,
	company_id INTEGER NOT NULL DEFAULT 0,
	name TEXT NOT NULL,
	logo TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT '',
	UNIQUE (kind, db_id, role, position)
);
CREATE INDEX IF NOT EXISTS idx_media_companies_company ON media_companies (kind, company_id);
CREATE TRIGGER IF NOT EXISTS tg_media_companies_updated_at AFTER UPDATE ON media_companies FOR EACH ROW BEGIN UPDATE media_companies SET updated_at = current_timestamp WHERE id = old.id; END;
