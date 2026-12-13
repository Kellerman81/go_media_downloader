-- Group galleries of a picture group: a link (token, optional password)
-- where guests enter a name, members (usernames, one per line) log in with
-- their account; everyone sees the pictures of the gallery folder (below
-- the group's upload folder) and uploads into a subfolder named after them.
-- expires_at: '' never, else UTC "2006-01-02 15:04:05".
CREATE TABLE IF NOT EXISTS "picture_galleries" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"name" text NOT NULL,
	"folder" text NOT NULL,
	"token" text NOT NULL UNIQUE,
	"password_hash" text NOT NULL DEFAULT '',
	"members" text NOT NULL DEFAULT '',
	"allow_upload" integer NOT NULL DEFAULT 1,
	"allow_download" integer NOT NULL DEFAULT 1,
	"expires_at" text NOT NULL DEFAULT '',
	"created_by" text NOT NULL DEFAULT ''
);
