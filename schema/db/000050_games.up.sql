-- The games category: the ROMs and zipped games of the [[media.games]]
-- collections. title, region, year and flags come from the file name
-- (No-Intro, GoodTools, eXo); igdb_id, ss_id and crc are for matching with
-- IGDB and ScreenScraper.
CREATE TABLE IF NOT EXISTS "games" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"system" text NOT NULL,
	"location" text NOT NULL UNIQUE,
	"title" text NOT NULL,
	"region" text NOT NULL DEFAULT '',
	"year" integer NOT NULL DEFAULT 0,
	"flags" text NOT NULL DEFAULT '',
	"file_size" integer NOT NULL DEFAULT 0,
	"file_mtime" integer NOT NULL DEFAULT 0,
	"cover" text NOT NULL DEFAULT '',
	"favorite" integer NOT NULL DEFAULT 0,
	"igdb_id" integer NOT NULL DEFAULT 0,
	"ss_id" integer NOT NULL DEFAULT 0,
	"crc" text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS "idx_games_group_system_title" ON "games" ("media_group", "system", "title" COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS "idx_games_title" ON "games" ("title" COLLATE NOCASE);
CREATE TRIGGER IF NOT EXISTS tg_games_updated_at AFTER UPDATE ON games FOR EACH ROW BEGIN UPDATE games SET updated_at = current_timestamp WHERE id = old.id; END;
