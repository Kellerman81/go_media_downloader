-- The downloads of the External Sites page (yt-dlp): what was downloaded,
-- from which site, into which media group, by whom, and how it ended
-- (status queued, running, done: imported, not_imported: downloaded but
-- the import left it, deleted: the import deleted it, failed, cancelled,
-- interrupted: the program stopped while it was queued or running).
-- files: the files written, one per line; imported: the folders the import
-- moved them to; error: why it failed or wasn't imported.
CREATE TABLE IF NOT EXISTS "site_downloads" (
	"id" integer PRIMARY KEY AUTOINCREMENT,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"started_at" datetime,
	"ended_at" datetime,
	"site" text NOT NULL DEFAULT '',
	"media_type" text NOT NULL DEFAULT '',
	"media_group" text NOT NULL DEFAULT '',
	"title" text NOT NULL DEFAULT '',
	"url" text NOT NULL DEFAULT '',
	"uploader" text NOT NULL DEFAULT '',
	"username" text NOT NULL DEFAULT '',
	"status" text NOT NULL DEFAULT 'queued',
	"files" text NOT NULL DEFAULT '',
	"error" text NOT NULL DEFAULT '',
	"imported" text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS "idx_site_downloads_status" ON "site_downloads" ("status");
