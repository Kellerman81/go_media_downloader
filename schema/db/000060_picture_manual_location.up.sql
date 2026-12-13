-- A position set by hand (Photos: "Set the place"): kept when a rescan
-- reads the file again. The index serves the map's queries by area.
ALTER TABLE "pictures" ADD COLUMN "location_manual" integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS "idx_pictures_position" ON "pictures" ("latitude", "longitude") WHERE "latitude" IS NOT NULL;
