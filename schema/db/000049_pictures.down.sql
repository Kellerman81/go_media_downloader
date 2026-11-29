ALTER TABLE "share_links" DROP COLUMN "selection";
DROP TABLE IF EXISTS "geo_places";
DROP TABLE IF EXISTS "picture_faces";
DROP TABLE IF EXISTS "picture_persons";
DROP TABLE IF EXISTS "picture_tags";
DROP TRIGGER IF EXISTS tg_pictures_updated_at;
DROP TABLE IF EXISTS "pictures";
