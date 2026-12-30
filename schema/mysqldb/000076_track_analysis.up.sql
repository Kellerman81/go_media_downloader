-- How the songs sound, for the DJ playlists; see schema/db.
CREATE TABLE `track_analysis` (
  `file_id` BIGINT NOT NULL,
  `analyzed_at` DATETIME(6) NOT NULL DEFAULT (UTC_TIMESTAMP()),
  `file_size` BIGINT NOT NULL DEFAULT 0,
  `status` BIGINT NOT NULL DEFAULT 0,
  `title` LONGTEXT NOT NULL DEFAULT (''),
  `artist` LONGTEXT NOT NULL DEFAULT (''),
  `genre` LONGTEXT NOT NULL DEFAULT (''),
  `genres` BIGINT NOT NULL DEFAULT 0,
  `year` BIGINT NOT NULL DEFAULT 0,
  `bpm` DOUBLE NOT NULL DEFAULT 0,
  `energy` DOUBLE NOT NULL DEFAULT 0,
  `music_key` BIGINT NOT NULL DEFAULT -1,
  `profile` LONGBLOB,
  PRIMARY KEY (`file_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
