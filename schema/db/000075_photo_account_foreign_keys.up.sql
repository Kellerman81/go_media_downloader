-- Foreign keys for the photo and account tables, which had none: their rows
-- go with the picture, album or account they belong to, and a face whose
-- person is deleted stays without a person. Optional references (face
-- person, album cover, the album of a comment) become nullable, with the
-- zero triggers of migration 73. Rows whose parent is gone are removed first.
-- Plus triggers for the title extras (cast, companies, related titles),
-- which name their title by kind and id.

DELETE FROM picture_tags WHERE picture_id NOT IN (SELECT id FROM pictures);
CREATE TABLE "picture_tags_new" (
	"id" integer PRIMARY KEY,
	"picture_id" integer NOT NULL REFERENCES pictures(id) ON DELETE CASCADE,
	"kind" text NOT NULL,
	"value" text NOT NULL,
	"source" text NOT NULL DEFAULT 'manual',
	UNIQUE ("picture_id", "kind", "value")
);
INSERT INTO picture_tags_new (id, picture_id, kind, value, source) SELECT id, picture_id, kind, value, source FROM picture_tags;
DROP TABLE picture_tags;
ALTER TABLE picture_tags_new RENAME TO picture_tags;
CREATE INDEX "idx_picture_tags_value" ON "picture_tags" ("kind", "value" COLLATE NOCASE);

DELETE FROM picture_faces WHERE picture_id NOT IN (SELECT id FROM pictures);
CREATE TABLE "picture_faces_new" (
	"id" integer PRIMARY KEY,
	"picture_id" integer NOT NULL REFERENCES pictures(id) ON DELETE CASCADE,
	"person_id" integer REFERENCES picture_persons(id) ON DELETE SET NULL,
	"box" text NOT NULL DEFAULT '',
	"score" real NOT NULL DEFAULT 0,
	"embedding" blob
);
INSERT INTO picture_faces_new (id, picture_id, person_id, box, score, embedding)
	SELECT id, picture_id, CASE WHEN person_id IN (SELECT id FROM picture_persons) THEN person_id END, box, score, embedding FROM picture_faces;
DROP TABLE picture_faces;
ALTER TABLE picture_faces_new RENAME TO picture_faces;
CREATE INDEX "idx_picture_faces_picture" ON "picture_faces" ("picture_id");
CREATE INDEX "idx_picture_faces_person" ON "picture_faces" ("person_id");

DELETE FROM picture_likes WHERE picture_id NOT IN (SELECT id FROM pictures);
CREATE TABLE "picture_likes_new" (
	"picture_id" integer NOT NULL REFERENCES pictures(id) ON DELETE CASCADE,
	"visitor" text NOT NULL,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"value" integer NOT NULL DEFAULT 1,
	PRIMARY KEY ("picture_id", "visitor")
);
INSERT INTO picture_likes_new (picture_id, visitor, created_at, value) SELECT picture_id, visitor, created_at, value FROM picture_likes;
DROP TABLE picture_likes;
ALTER TABLE picture_likes_new RENAME TO picture_likes;

DELETE FROM picture_comments WHERE picture_id NOT IN (SELECT id FROM pictures);
CREATE TABLE "picture_comments_new" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"picture_id" integer NOT NULL REFERENCES pictures(id) ON DELETE CASCADE,
	"album_id" integer REFERENCES picture_albums(id) ON DELETE CASCADE,
	"name" text NOT NULL,
	"text" text NOT NULL,
	"visitor" text NOT NULL DEFAULT ''
);
INSERT INTO picture_comments_new (id, created_at, picture_id, album_id, name, text, visitor)
	SELECT id, created_at, picture_id, CASE WHEN album_id IN (SELECT id FROM picture_albums) THEN album_id END, name, text, visitor FROM picture_comments;
DROP TABLE picture_comments;
ALTER TABLE picture_comments_new RENAME TO picture_comments;
CREATE INDEX "idx_picture_comments_picture" ON "picture_comments" ("picture_id");

DELETE FROM picture_public_hidden WHERE picture_id NOT IN (SELECT id FROM pictures);
CREATE TABLE "picture_public_hidden_new" (
	"picture_id" integer PRIMARY KEY REFERENCES pictures(id) ON DELETE CASCADE,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"hidden_by" text NOT NULL DEFAULT ''
);
INSERT INTO picture_public_hidden_new (picture_id, created_at, hidden_by) SELECT picture_id, created_at, hidden_by FROM picture_public_hidden;
DROP TABLE picture_public_hidden;
ALTER TABLE picture_public_hidden_new RENAME TO picture_public_hidden;

CREATE TABLE "picture_albums_new" (
	"id" integer PRIMARY KEY,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	"media_group" text NOT NULL,
	"username" text NOT NULL,
	"name" text NOT NULL,
	"description" text NOT NULL DEFAULT '',
	"filter" text NOT NULL DEFAULT '',
	"cover_id" integer REFERENCES pictures(id) ON DELETE SET NULL,
	"visibility" text NOT NULL DEFAULT 'private'
);
INSERT INTO picture_albums_new (id, created_at, updated_at, media_group, username, name, description, filter, cover_id, visibility)
	SELECT id, created_at, updated_at, media_group, username, name, description, filter,
		CASE WHEN cover_id IN (SELECT id FROM pictures) THEN cover_id END, visibility FROM picture_albums;
DROP TABLE picture_albums;
ALTER TABLE picture_albums_new RENAME TO picture_albums;
CREATE INDEX "idx_picture_albums_group" ON "picture_albums" ("media_group");

DELETE FROM picture_album_items WHERE picture_id NOT IN (SELECT id FROM pictures) OR album_id NOT IN (SELECT id FROM picture_albums);
CREATE TABLE "picture_album_items_new" (
	"album_id" integer NOT NULL REFERENCES picture_albums(id) ON DELETE CASCADE,
	"picture_id" integer NOT NULL REFERENCES pictures(id) ON DELETE CASCADE,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	PRIMARY KEY ("album_id", "picture_id")
);
INSERT INTO picture_album_items_new (album_id, picture_id, created_at) SELECT album_id, picture_id, created_at FROM picture_album_items;
DROP TABLE picture_album_items;
ALTER TABLE picture_album_items_new RENAME TO picture_album_items;
CREATE INDEX "idx_picture_album_items_picture" ON "picture_album_items" ("picture_id");

DELETE FROM user_passkeys WHERE user_id NOT IN (SELECT id FROM users);
CREATE TABLE "user_passkeys_new" (
	"id" integer PRIMARY KEY,
	"user_id" integer NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	"created_at" datetime NOT NULL DEFAULT current_timestamp,
	"last_used" text NOT NULL DEFAULT '',
	"name" text NOT NULL DEFAULT '',
	"credential_id" text NOT NULL UNIQUE,
	"public_key" blob NOT NULL,
	"alg" integer NOT NULL,
	"sign_count" integer NOT NULL DEFAULT 0
);
INSERT INTO user_passkeys_new (id, user_id, created_at, last_used, name, credential_id, public_key, alg, sign_count)
	SELECT id, user_id, created_at, last_used, name, credential_id, public_key, alg, sign_count FROM user_passkeys;
DROP TABLE user_passkeys;
ALTER TABLE user_passkeys_new RENAME TO user_passkeys;
CREATE INDEX "idx_user_passkeys_user" ON "user_passkeys" ("user_id");

DELETE FROM user_twofactor WHERE user_id NOT IN (SELECT id FROM users);
CREATE TABLE "user_twofactor_new" (
	"user_id" integer PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	"totp_secret" text NOT NULL DEFAULT '',
	"totp_step" integer NOT NULL DEFAULT 0,
	"recovery_codes" text NOT NULL DEFAULT '[]',
	"updated_at" datetime NOT NULL DEFAULT current_timestamp
);
INSERT INTO user_twofactor_new (user_id, totp_secret, totp_step, recovery_codes, updated_at)
	SELECT user_id, totp_secret, totp_step, recovery_codes, updated_at FROM user_twofactor;
DROP TABLE user_twofactor;
ALTER TABLE user_twofactor_new RENAME TO user_twofactor;
CREATE TRIGGER picture_faces_person_id_zero_ins AFTER INSERT ON picture_faces WHEN NEW.person_id = 0 BEGIN UPDATE picture_faces SET person_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER picture_faces_person_id_zero_upd AFTER UPDATE OF person_id ON picture_faces WHEN NEW.person_id = 0 BEGIN UPDATE picture_faces SET person_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER picture_comments_album_id_zero_ins AFTER INSERT ON picture_comments WHEN NEW.album_id = 0 BEGIN UPDATE picture_comments SET album_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER picture_comments_album_id_zero_upd AFTER UPDATE OF album_id ON picture_comments WHEN NEW.album_id = 0 BEGIN UPDATE picture_comments SET album_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER picture_albums_cover_id_zero_ins AFTER INSERT ON picture_albums WHEN NEW.cover_id = 0 BEGIN UPDATE picture_albums SET cover_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER picture_albums_cover_id_zero_upd AFTER UPDATE OF cover_id ON picture_albums WHEN NEW.cover_id = 0 BEGIN UPDATE picture_albums SET cover_id = NULL WHERE rowid = NEW.rowid; END;

DELETE FROM media_cast WHERE kind = 'movie' AND db_id NOT IN (SELECT id FROM dbmovies);
DELETE FROM media_companies WHERE kind = 'movie' AND db_id NOT IN (SELECT id FROM dbmovies);
DELETE FROM media_related WHERE kind = 'movie' AND db_id NOT IN (SELECT id FROM dbmovies);
CREATE TRIGGER trg_dbmovies_extras AFTER DELETE ON dbmovies
BEGIN
	DELETE FROM media_cast WHERE kind = 'movie' AND db_id = OLD.id;
	DELETE FROM media_companies WHERE kind = 'movie' AND db_id = OLD.id;
	DELETE FROM media_related WHERE kind = 'movie' AND db_id = OLD.id;
END;
DELETE FROM media_cast WHERE kind = 'series' AND db_id NOT IN (SELECT id FROM dbseries);
DELETE FROM media_companies WHERE kind = 'series' AND db_id NOT IN (SELECT id FROM dbseries);
DELETE FROM media_related WHERE kind = 'series' AND db_id NOT IN (SELECT id FROM dbseries);
CREATE TRIGGER trg_dbseries_extras AFTER DELETE ON dbseries
BEGIN
	DELETE FROM media_cast WHERE kind = 'series' AND db_id = OLD.id;
	DELETE FROM media_companies WHERE kind = 'series' AND db_id = OLD.id;
	DELETE FROM media_related WHERE kind = 'series' AND db_id = OLD.id;
END;
