-- serie_episodes follows its series list entry and its episode metadata:
-- deleting either deletes the episode rows (they were NO ACTION, so the
-- delete failed with foreign keys enforced). Rebuild, as SQLite can't alter
-- a foreign key; the indexes and triggers of the table are created again.
CREATE TABLE `serie_episodes_new` (`id` integer,`created_at` datetime NOT NULL  DEFAULT current_timestamp,`updated_at` datetime NOT NULL DEFAULT current_timestamp,`lastscan` datetime,`blacklisted` numeric default 0,`quality_reached` numeric default 0,`quality_profile` text DEFAULT "",`missing` numeric default 0,`dont_upgrade` numeric default 0,`dont_search` numeric default 0,`dbserie_episode_id` integer default 0,`serie_id` integer default 0,`dbserie_id` integer default 0, ignore_runtime numeric default 0,PRIMARY KEY (`id`),CONSTRAINT `fk_serie_episodes_dbserie_episode` FOREIGN KEY (`dbserie_episode_id`) REFERENCES `dbserie_episodes`(`id`) ON DELETE CASCADE,CONSTRAINT `fk_serie_episodes_serie` FOREIGN KEY (`serie_id`) REFERENCES `series`(`id`) ON DELETE CASCADE,CONSTRAINT `fk_serie_episodes_dbserie` FOREIGN KEY (`dbserie_id`) REFERENCES `dbseries`(`id`) ON DELETE CASCADE);
INSERT INTO serie_episodes_new (id, created_at, updated_at, lastscan, blacklisted, quality_reached, quality_profile, missing, dont_upgrade, dont_search, dbserie_episode_id, serie_id, dbserie_id, ignore_runtime) SELECT id, created_at, updated_at, lastscan, blacklisted, quality_reached, quality_profile, missing, dont_upgrade, dont_search, dbserie_episode_id, serie_id, dbserie_id, ignore_runtime FROM serie_episodes;
DROP TABLE serie_episodes;
ALTER TABLE serie_episodes_new RENAME TO serie_episodes;
CREATE TRIGGER tg_serie_episodes_updated_at
AFTER UPDATE
ON serie_episodes FOR EACH ROW
BEGIN
  UPDATE serie_episodes SET updated_at = current_timestamp
    WHERE id = old.id;
END;
CREATE INDEX idx_serie_episodes_serie_id_missing ON serie_episodes(serie_id, missing);
CREATE TRIGGER serie_episodes_dbserie_id_zero_ins AFTER INSERT ON serie_episodes WHEN NEW.dbserie_id = 0 BEGIN UPDATE serie_episodes SET dbserie_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER serie_episodes_dbserie_id_zero_upd AFTER UPDATE OF dbserie_id ON serie_episodes WHEN NEW.dbserie_id = 0 BEGIN UPDATE serie_episodes SET dbserie_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER serie_episodes_serie_id_zero_ins AFTER INSERT ON serie_episodes WHEN NEW.serie_id = 0 BEGIN UPDATE serie_episodes SET serie_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER serie_episodes_serie_id_zero_upd AFTER UPDATE OF serie_id ON serie_episodes WHEN NEW.serie_id = 0 BEGIN UPDATE serie_episodes SET serie_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER serie_episodes_dbserie_episode_id_zero_ins AFTER INSERT ON serie_episodes WHEN NEW.dbserie_episode_id = 0 BEGIN UPDATE serie_episodes SET dbserie_episode_id = NULL WHERE rowid = NEW.rowid; END;
CREATE TRIGGER serie_episodes_dbserie_episode_id_zero_upd AFTER UPDATE OF dbserie_episode_id ON serie_episodes WHEN NEW.dbserie_episode_id = 0 BEGIN UPDATE serie_episodes SET dbserie_episode_id = NULL WHERE rowid = NEW.rowid; END;
