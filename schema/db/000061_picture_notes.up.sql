-- Notes of a photo diary: on a picture (ref = its id), a day (ref =
-- YYYY-MM-DD) or an album folder (ref = the folder as the grid filters it)
-- of a picture group, by an account.
CREATE TABLE IF NOT EXISTS "picture_notes" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"kind" text NOT NULL,
	"ref" text NOT NULL,
	"username" text NOT NULL,
	"text" text NOT NULL
);
CREATE INDEX IF NOT EXISTS "idx_picture_notes_ref" ON "picture_notes" ("media_group", "kind", "ref");
