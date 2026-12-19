-- The second login factor of an account (users.id): the authenticator
-- app's secret, the last time step used (a code works once), and the
-- hashes of the unused recovery codes (JSON array).
CREATE TABLE IF NOT EXISTS "user_twofactor" (
	"user_id" integer PRIMARY KEY,
	"totp_secret" text NOT NULL DEFAULT '',
	"totp_step" integer NOT NULL DEFAULT 0,
	"recovery_codes" text NOT NULL DEFAULT '[]',
	"updated_at" datetime NOT NULL DEFAULT current_timestamp
);
-- An account's passkeys (WebAuthn): credential id (base64url), public key
-- (DER), COSE algorithm and signature counter.
CREATE TABLE IF NOT EXISTS "user_passkeys" (
	"id" integer PRIMARY KEY,
	"user_id" integer NOT NULL,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"last_used" text NOT NULL DEFAULT '',
	"name" text NOT NULL DEFAULT '',
	"credential_id" text NOT NULL UNIQUE,
	"public_key" blob NOT NULL,
	"alg" integer NOT NULL,
	"sign_count" integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS "idx_user_passkeys_user" ON "user_passkeys" ("user_id");
