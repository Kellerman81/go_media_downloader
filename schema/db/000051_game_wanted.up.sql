-- Wanted games (added from IGDB on the Games page): searched on the
-- group's indexers, sent to its download client and moved into the
-- collection when finished.
CREATE TABLE IF NOT EXISTS "game_wanted" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"system" text NOT NULL,
	"igdb_id" integer NOT NULL DEFAULT 0,
	"title" text NOT NULL,
	"year" integer NOT NULL DEFAULT 0,
	"cover_url" text NOT NULL DEFAULT '',
	"status" text NOT NULL DEFAULT 'wanted',
	"release_title" text NOT NULL DEFAULT '',
	"download_id" text NOT NULL DEFAULT '',
	"message" text NOT NULL DEFAULT '',
	"searched_at" datetime,
	"added_by" text NOT NULL DEFAULT '',
	UNIQUE ("media_group", "system", "igdb_id", "title")
);
CREATE INDEX IF NOT EXISTS "idx_game_wanted_status" ON "game_wanted" ("status");
CREATE TRIGGER IF NOT EXISTS tg_game_wanted_updated_at AFTER UPDATE ON game_wanted FOR EACH ROW BEGIN UPDATE game_wanted SET updated_at = current_timestamp WHERE id = old.id; END;
