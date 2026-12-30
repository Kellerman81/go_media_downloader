-- The song's own artist from the file's tag; see schema/db.
ALTER TABLE `album_files` ADD COLUMN `artist` LONGTEXT;
