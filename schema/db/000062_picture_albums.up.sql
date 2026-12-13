-- Albums of pictures: a saved filter of a picture group (filter = the
-- grid's URL parameters; new pictures matching it appear) or pictures
-- chosen by hand (picture_album_items). visibility: private (the owner)
-- or group (every account that sees the group).
CREATE TABLE IF NOT EXISTS "picture_albums" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"username" text NOT NULL,
	"name" text NOT NULL,
	"description" text NOT NULL DEFAULT '',
	"filter" text NOT NULL DEFAULT '',
	"cover_id" integer NOT NULL DEFAULT 0,
	"visibility" text NOT NULL DEFAULT 'private'
);
CREATE INDEX IF NOT EXISTS "idx_picture_albums_group" ON "picture_albums" ("media_group");

CREATE TABLE IF NOT EXISTS "picture_album_items" (
	"album_id" integer NOT NULL,
	"picture_id" integer NOT NULL,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	PRIMARY KEY ("album_id", "picture_id")
);
CREATE INDEX IF NOT EXISTS "idx_picture_album_items_picture" ON "picture_album_items" ("picture_id");
