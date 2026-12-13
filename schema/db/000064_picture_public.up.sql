-- The public photo library (albums with visibility 'public'): visitors'
-- likes (visitor = a random id of the browser) and comments, and the
-- pictures an admin hid from the public pages.
CREATE TABLE IF NOT EXISTS "picture_likes" (
	"picture_id" integer NOT NULL,
	"visitor" text NOT NULL,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	PRIMARY KEY ("picture_id", "visitor")
);

CREATE TABLE IF NOT EXISTS "picture_comments" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"picture_id" integer NOT NULL,
	"album_id" integer NOT NULL DEFAULT 0,
	"name" text NOT NULL,
	"text" text NOT NULL,
	"visitor" text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS "idx_picture_comments_picture" ON "picture_comments" ("picture_id");

CREATE TABLE IF NOT EXISTS "picture_public_hidden" (
	"picture_id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"hidden_by" text NOT NULL DEFAULT ''
);
