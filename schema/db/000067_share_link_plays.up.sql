-- Plays of a share link's player (counted from 5% played), next to its
-- downloads.
ALTER TABLE "share_links" ADD COLUMN "plays" integer NOT NULL DEFAULT 0;
ALTER TABLE "share_links" ADD COLUMN "last_play" datetime;
