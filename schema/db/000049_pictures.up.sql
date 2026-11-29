-- The pictures category: the files of the [[media.pictures]] folders with
-- what they say about themselves, their tags (keywords, persons, AI
-- content), the faces the AI found and the persons they were grouped into,
-- and the place names of GPS positions (asked once per ~1 km).
CREATE TABLE IF NOT EXISTS "pictures" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"location" text NOT NULL UNIQUE,
	"folder" text NOT NULL DEFAULT '',
	"file_size" integer NOT NULL DEFAULT 0,
	"file_mtime" integer NOT NULL DEFAULT 0,
	"width" integer NOT NULL DEFAULT 0,
	"height" integer NOT NULL DEFAULT 0,
	"orientation" integer NOT NULL DEFAULT 1,
	"taken_at" text NOT NULL DEFAULT '',
	"taken_source" text NOT NULL DEFAULT '',
	"camera" text NOT NULL DEFAULT '',
	"lens" text NOT NULL DEFAULT '',
	"latitude" real,
	"longitude" real,
	"place" text NOT NULL DEFAULT '',
	"country" text NOT NULL DEFAULT '',
	"rating" integer NOT NULL DEFAULT 0,
	"favorite" integer NOT NULL DEFAULT 0,
	"ai_state" integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS "idx_pictures_group_taken" ON "pictures" ("media_group", "taken_at");
CREATE INDEX IF NOT EXISTS "idx_pictures_group_folder" ON "pictures" ("media_group", "folder");
CREATE INDEX IF NOT EXISTS "idx_pictures_place" ON "pictures" ("place") WHERE "place" != '';
CREATE TRIGGER IF NOT EXISTS tg_pictures_updated_at AFTER UPDATE ON pictures FOR EACH ROW BEGIN UPDATE pictures SET updated_at = current_timestamp WHERE id = old.id; END;

CREATE TABLE IF NOT EXISTS "picture_tags" (
	"id" integer PRIMARY KEY,
	"picture_id" integer NOT NULL,
	"kind" text NOT NULL,
	"value" text NOT NULL,
	"source" text NOT NULL DEFAULT 'manual',
	UNIQUE ("picture_id", "kind", "value")
);
CREATE INDEX IF NOT EXISTS "idx_picture_tags_value" ON "picture_tags" ("kind", "value" COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS "picture_persons" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"name" text NOT NULL DEFAULT '',
	"faces" integer NOT NULL DEFAULT 0,
	"embedding" blob
);

CREATE TABLE IF NOT EXISTS "picture_faces" (
	"id" integer PRIMARY KEY,
	"picture_id" integer NOT NULL,
	"person_id" integer NOT NULL DEFAULT 0,
	"box" text NOT NULL DEFAULT '',
	"score" real NOT NULL DEFAULT 0,
	"embedding" blob
);
CREATE INDEX IF NOT EXISTS "idx_picture_faces_picture" ON "picture_faces" ("picture_id");
CREATE INDEX IF NOT EXISTS "idx_picture_faces_person" ON "picture_faces" ("person_id");

CREATE TABLE IF NOT EXISTS "geo_places" (
	"lat_key" integer NOT NULL,
	"lon_key" integer NOT NULL,
	"place" text NOT NULL DEFAULT '',
	"country" text NOT NULL DEFAULT '',
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	PRIMARY KEY ("lat_key", "lon_key")
);

-- Share links of pictures: which ones (JSON: group and filter, or ids).
ALTER TABLE "share_links" ADD COLUMN "selection" text NOT NULL DEFAULT '';
