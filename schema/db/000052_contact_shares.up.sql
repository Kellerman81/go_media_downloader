-- Messages accounts send the admin from My Account (reason and text);
-- they are also sent to the notifications of admin_contact_notifications.
CREATE TABLE IF NOT EXISTS "contact_messages" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"username" text NOT NULL COLLATE NOCASE,
	"reason" text NOT NULL DEFAULT '',
	"message" text NOT NULL DEFAULT '',
	"done" integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS "idx_contact_messages_done" ON "contact_messages" ("done", "created_at");

-- Partial access to a media group an account doesn't have as a whole:
-- media_group is its access name (movie_EN, picture_Bilder, ...), kind the
-- filter (folder for pictures: a folder and its subfolders; genre, year
-- (from-to), list for the other media). Values of one kind are
-- alternatives, different kinds must all match.
CREATE TABLE IF NOT EXISTS "account_shares" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"username" text NOT NULL COLLATE NOCASE,
	"media_group" text NOT NULL COLLATE NOCASE,
	"kind" text NOT NULL,
	"value" text NOT NULL,
	UNIQUE ("username", "media_group", "kind", "value")
);
CREATE INDEX IF NOT EXISTS "idx_account_shares_user" ON "account_shares" ("username");
