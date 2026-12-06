DROP INDEX IF EXISTS "idx_games_meta_state";
ALTER TABLE "games" DROP COLUMN "meta_state";
ALTER TABLE "games" DROP COLUMN "tgdb_id";
ALTER TABLE "games" DROP COLUMN "age_min";
ALTER TABLE "games" DROP COLUMN "age_rating";
ALTER TABLE "games" DROP COLUMN "release_date";
ALTER TABLE "games" DROP COLUMN "summary";
ALTER TABLE "games" DROP COLUMN "genres";
