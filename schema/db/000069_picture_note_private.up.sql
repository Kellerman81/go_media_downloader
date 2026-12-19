-- A note shown to its author only, whatever the author's diary_private
-- setting says for the others.
ALTER TABLE "picture_notes" ADD COLUMN "private" integer NOT NULL DEFAULT 0;
