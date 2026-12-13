-- A vote per visitor and picture: 1 like, -1 dislike (group galleries).
ALTER TABLE picture_likes ADD COLUMN "value" integer NOT NULL DEFAULT 1;
