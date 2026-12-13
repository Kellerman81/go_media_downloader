-- Likes, dislikes and comments in a group gallery can be switched off;
-- existing galleries keep them.
ALTER TABLE "picture_galleries" ADD COLUMN "allow_feedback" integer NOT NULL DEFAULT 1;
