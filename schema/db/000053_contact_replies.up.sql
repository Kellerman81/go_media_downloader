-- The answers to an account's message to the admin (contact_messages):
-- the admin's replies and the account's follow-ups, in order.
CREATE TABLE IF NOT EXISTS "contact_replies" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"message_id" integer NOT NULL REFERENCES "contact_messages" ("id") ON DELETE CASCADE,
	"username" text NOT NULL COLLATE NOCASE,
	"from_admin" integer NOT NULL DEFAULT 0,
	"message" text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS "idx_contact_replies_message" ON "contact_replies" ("message_id", "id");
