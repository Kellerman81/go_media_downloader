-- The comics category ([[media.comics]]): comics and manga, handled like
-- books. dbcomics are the metadata (Comic Vine, AniList): one comic is an
-- issue, a volume or a collected edition of a series (series_name,
-- number); comics are the list entries, comic_files their files (CBZ, CBR,
-- CB7, PDF, EPUB), comic_histories the downloads.
CREATE TABLE `dbcomics` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `title` text DEFAULT "",
    `original_title` text DEFAULT "",
    `series_name` text DEFAULT "",
    `number` text DEFAULT "",
    `unit` text DEFAULT "",
    `kind` text DEFAULT "",
    `comicvine_id` text DEFAULT "",
    `comicvine_volume_id` text DEFAULT "",
    `anilist_id` text DEFAULT "",
    `description` text DEFAULT "",
    `publisher` text DEFAULT "",
    `publish_date` datetime,
    `page_count` integer DEFAULT 0,
    `language` text DEFAULT "",
    `genres` text DEFAULT "",
    `cover_url` text DEFAULT "",
    `age_min` integer DEFAULT -1,
    `average_rating` real DEFAULT 0,
    `year` integer DEFAULT 0,
    `slug` text DEFAULT ""
);
CREATE TABLE `dbcomic_titles` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `title` text DEFAULT "",
    `slug` text DEFAULT "",
    `region` text DEFAULT "",
    `dbcomic_id` integer DEFAULT 0,
    CONSTRAINT `fk_dbcomic_titles_dbcomic` FOREIGN KEY (`dbcomic_id`) REFERENCES `dbcomics`(`id`) ON DELETE CASCADE
);
CREATE TABLE `comics` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `lastscan` datetime,
    `blacklisted` numeric DEFAULT 0,
    `quality_reached` numeric DEFAULT 0,
    `quality_profile` text DEFAULT "",
    `missing` numeric DEFAULT 0,
    `dont_upgrade` numeric DEFAULT 0,
    `dont_search` numeric DEFAULT 0,
    `listname` text DEFAULT "",
    `rootpath` text DEFAULT "",
    `dbcomic_id` integer DEFAULT 0,
    CONSTRAINT `fk_comics_dbcomic` FOREIGN KEY (`dbcomic_id`) REFERENCES `dbcomics`(`id`) ON DELETE CASCADE
);
CREATE TABLE `comic_files` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `location` text DEFAULT "",
    `filename` text DEFAULT "",
    `extension` text DEFAULT "",
    `format` text DEFAULT "",
    `quality_profile` text DEFAULT "",
    `file_size` integer DEFAULT 0,
    `page_count` integer DEFAULT 0,
    `comic_id` integer DEFAULT 0,
    `dbcomic_id` integer DEFAULT 0,
    CONSTRAINT `fk_comic_files_comic` FOREIGN KEY (`comic_id`) REFERENCES `comics`(`id`) ON DELETE CASCADE,
    CONSTRAINT `fk_comic_files_dbcomic` FOREIGN KEY (`dbcomic_id`) REFERENCES `dbcomics`(`id`) ON DELETE CASCADE
);
CREATE TABLE `comic_histories` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `title` text DEFAULT "",
    `url` text DEFAULT "",
    `indexer` text DEFAULT "",
    `type` text DEFAULT "",
    `target` text DEFAULT "",
    `downloaded_at` datetime,
    `blacklisted` numeric DEFAULT 0,
    `quality_profile` text DEFAULT "",
    `comic_id` integer DEFAULT 0,
    `dbcomic_id` integer DEFAULT 0,
    `download_client` text DEFAULT '',
    `download_id` text DEFAULT '',
    `download_state` text DEFAULT '',
    `download_progress` real DEFAULT 0,
    `download_message` text DEFAULT '',
    `state_changed_at` datetime,
    CONSTRAINT `fk_comic_histories_comic` FOREIGN KEY (`comic_id`) REFERENCES `comics`(`id`) ON DELETE CASCADE,
    CONSTRAINT `fk_comic_histories_dbcomic` FOREIGN KEY (`dbcomic_id`) REFERENCES `dbcomics`(`id`) ON DELETE CASCADE
);
CREATE TABLE `comic_file_unmatcheds` (
    `id` integer PRIMARY KEY,
    `created_at` datetime NOT NULL DEFAULT current_timestamp,
    `updated_at` datetime NOT NULL DEFAULT current_timestamp,
    `listname` text DEFAULT "",
    `filepath` text DEFAULT "",
    `last_checked` datetime,
    `parsed_data` text DEFAULT ""
);
CREATE INDEX `idx_dbcomics_title` ON `dbcomics`(`title`);
CREATE INDEX `idx_dbcomics_slug` ON `dbcomics`(`slug`);
CREATE INDEX `idx_dbcomics_series` ON `dbcomics`(`series_name`, `number`);
CREATE INDEX `idx_dbcomics_comicvine_id` ON `dbcomics`(`comicvine_id`);
CREATE INDEX `idx_dbcomic_titles_dbcomic_id` ON `dbcomic_titles`(`dbcomic_id`);
CREATE INDEX `idx_comics_listname` ON `comics`(`listname`);
CREATE INDEX `idx_comics_dbcomic_id` ON `comics`(`dbcomic_id`);
CREATE INDEX `idx_comic_files_location` ON `comic_files`(`location`);
CREATE INDEX `idx_comic_files_comic_id` ON `comic_files`(`comic_id`);
CREATE INDEX `idx_comic_histories_title` ON `comic_histories`(`title`);
CREATE INDEX `idx_comic_histories_comic_id` ON `comic_histories`(`comic_id`);
CREATE INDEX IF NOT EXISTS idx_comic_histories_download_state ON comic_histories(download_state) WHERE download_state IN ('added', 'downloading', 'completed');
CREATE TRIGGER tg_dbcomics_updated_at AFTER UPDATE ON dbcomics FOR EACH ROW BEGIN UPDATE dbcomics SET updated_at = current_timestamp WHERE id = old.id; END;
CREATE TRIGGER tg_dbcomic_titles_updated_at AFTER UPDATE ON dbcomic_titles FOR EACH ROW BEGIN UPDATE dbcomic_titles SET updated_at = current_timestamp WHERE id = old.id; END;
CREATE TRIGGER tg_comics_updated_at AFTER UPDATE ON comics FOR EACH ROW BEGIN UPDATE comics SET updated_at = current_timestamp WHERE id = old.id; END;
CREATE TRIGGER tg_comic_files_updated_at AFTER UPDATE ON comic_files FOR EACH ROW BEGIN UPDATE comic_files SET updated_at = current_timestamp WHERE id = old.id; END;
CREATE TRIGGER tg_comic_histories_updated_at AFTER UPDATE ON comic_histories FOR EACH ROW BEGIN UPDATE comic_histories SET updated_at = current_timestamp WHERE id = old.id; END;
CREATE TRIGGER tg_comic_file_unmatcheds_updated_at AFTER UPDATE ON comic_file_unmatcheds FOR EACH ROW BEGIN UPDATE comic_file_unmatcheds SET updated_at = current_timestamp WHERE id = old.id; END;
