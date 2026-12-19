-- The downloads of the External Sites page (yt-dlp); see schema/db.
CREATE TABLE `site_downloads` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `created_at` DATETIME(6) NOT NULL DEFAULT (UTC_TIMESTAMP()),
  `started_at` DATETIME(6),
  `ended_at` DATETIME(6),
  `site` LONGTEXT NOT NULL DEFAULT (''),
  `media_type` LONGTEXT NOT NULL DEFAULT (''),
  `media_group` LONGTEXT NOT NULL DEFAULT (''),
  `title` LONGTEXT NOT NULL DEFAULT (''),
  `url` LONGTEXT NOT NULL DEFAULT (''),
  `uploader` LONGTEXT NOT NULL DEFAULT (''),
  `username` LONGTEXT NOT NULL DEFAULT (''),
  `status` VARCHAR(32) NOT NULL DEFAULT ('queued'),
  `files` LONGTEXT NOT NULL DEFAULT (''),
  `error` LONGTEXT NOT NULL DEFAULT (''),
  `imported` LONGTEXT NOT NULL DEFAULT (''),
  PRIMARY KEY (`id`),
  KEY `idx_site_downloads_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
