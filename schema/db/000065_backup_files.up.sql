-- Backup targets ([[backup]]): the files copied to a cloud target with
-- rclone, and when each target was first seen (files added to the library
-- before that are only copied with backup_existing).
CREATE TABLE backup_files (
	id INTEGER PRIMARY KEY,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	target TEXT NOT NULL,
	media_group TEXT NOT NULL DEFAULT '',
	location TEXT NOT NULL,
	remote TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	uploaded_at DATETIME,
	removed_at DATETIME,
	attempts INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	UNIQUE (target, location)
);
CREATE INDEX idx_backup_files_state ON backup_files (target, uploaded_at, removed_at);

CREATE TABLE backup_targets (
	name TEXT PRIMARY KEY,
	since DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
