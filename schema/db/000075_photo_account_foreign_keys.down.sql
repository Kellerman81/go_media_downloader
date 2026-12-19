-- The foreign keys stay (rebuilding the tables back gains nothing); only
-- the triggers of this migration go.
DROP TRIGGER IF EXISTS trg_dbmovies_extras;
DROP TRIGGER IF EXISTS trg_dbseries_extras;
DROP TRIGGER IF EXISTS picture_faces_person_id_zero_ins;
DROP TRIGGER IF EXISTS picture_faces_person_id_zero_upd;
DROP TRIGGER IF EXISTS picture_comments_album_id_zero_ins;
DROP TRIGGER IF EXISTS picture_comments_album_id_zero_upd;
DROP TRIGGER IF EXISTS picture_albums_cover_id_zero_ins;
DROP TRIGGER IF EXISTS picture_albums_cover_id_zero_upd;
