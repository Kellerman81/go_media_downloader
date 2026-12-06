-- Game metadata from IGDB (or TheGamesDB) for the detail view and the
-- filters of the Games page: genres (comma-separated names), summary,
-- release_date (YYYY-MM-DD, of the game's platform and region),
-- age_rating (e.g. "PEGI 12, ESRB T") with the age of its first rating
-- (PEGI, USK, ESRB, ...) age_min,
-- tgdb_id, and meta_state (0 not looked up, 1 found, 2 not found, 3 not
-- on IGDB and TheGamesDB still to ask).
ALTER TABLE "games" ADD COLUMN "genres" text NOT NULL DEFAULT '';
ALTER TABLE "games" ADD COLUMN "summary" text NOT NULL DEFAULT '';
ALTER TABLE "games" ADD COLUMN "release_date" text NOT NULL DEFAULT '';
ALTER TABLE "games" ADD COLUMN "age_rating" text NOT NULL DEFAULT '';
ALTER TABLE "games" ADD COLUMN "age_min" integer NOT NULL DEFAULT 0;
ALTER TABLE "games" ADD COLUMN "tgdb_id" integer NOT NULL DEFAULT 0;
ALTER TABLE "games" ADD COLUMN "meta_state" integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS "idx_games_meta_state" ON "games" ("meta_state");
