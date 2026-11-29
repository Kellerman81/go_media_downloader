-- Time-limited download links an admin creates for a library entry (all
-- its files), optionally protected by a password (bcrypt hash).
CREATE TABLE IF NOT EXISTS "share_links" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"token" text NOT NULL UNIQUE,
	"kind" text NOT NULL,
	"entry_id" integer NOT NULL,
	"title" text NOT NULL DEFAULT '',
	"password_hash" text NOT NULL DEFAULT '',
	"expires_at" datetime NOT NULL,
	"created_by" text NOT NULL DEFAULT '',
	"downloads" integer NOT NULL DEFAULT 0,
	"last_download" datetime
);
CREATE INDEX IF NOT EXISTS "idx_share_links_expires" ON "share_links" ("expires_at");
