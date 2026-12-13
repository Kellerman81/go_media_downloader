DELETE FROM picture_likes WHERE "value" < 0;
ALTER TABLE picture_likes DROP COLUMN "value";
