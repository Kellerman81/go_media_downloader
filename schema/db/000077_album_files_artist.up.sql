-- The song's own artist from the file's tag (not the album's, which is
-- "Various Artists" on a compilation). NULL: not read yet, the datafull job
-- does it; empty: the file has none.
ALTER TABLE album_files ADD COLUMN artist text;
