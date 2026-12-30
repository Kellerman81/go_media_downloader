-- What names a file, entry or title by kind and id has no foreign key: these
-- triggers do its work. A deleted entry takes its share links, requests and
-- playlist items along, a deleted title its ratings, a deleted file its
-- reports and filter settings. Without them the next new row, which gets the
-- id of a deleted newest one, took them over. Play history and sessions stay
-- for the statistics, detached: file_id becomes the row's own id, negative
-- (unique, and never a file). A playlist's song with a known track
-- (ref_id) is detached the same way: a new file of the track takes its place.
-- Rebuilding one of these tables drops its triggers: create them again.

-- Rows whose file, entry or title is gone already.
UPDATE play_history SET file_id = -id WHERE kind = 'movie' AND file_id > 0 AND file_id NOT IN (SELECT id FROM movie_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'movie' AND file_id > 0 AND file_id NOT IN (SELECT id FROM movie_files);
DELETE FROM media_reports WHERE kind = 'movie' AND file_id > 0 AND file_id NOT IN (SELECT id FROM movie_files);
DELETE FROM media_filters WHERE kind = 'movie' AND item_id > 0 AND item_id NOT IN (SELECT id FROM movie_files);
UPDATE play_history SET file_id = -id WHERE kind = 'episode' AND file_id > 0 AND file_id NOT IN (SELECT id FROM serie_episode_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'episode' AND file_id > 0 AND file_id NOT IN (SELECT id FROM serie_episode_files);
DELETE FROM media_reports WHERE kind = 'series' AND file_id > 0 AND file_id NOT IN (SELECT id FROM serie_episode_files);
DELETE FROM media_filters WHERE kind = 'episode' AND item_id > 0 AND item_id NOT IN (SELECT id FROM serie_episode_files);
UPDATE play_history SET file_id = -id WHERE kind = 'track' AND file_id > 0 AND file_id NOT IN (SELECT id FROM album_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'track' AND file_id > 0 AND file_id NOT IN (SELECT id FROM album_files);
DELETE FROM media_reports WHERE kind = 'album' AND file_id > 0 AND file_id NOT IN (SELECT id FROM album_files);
DELETE FROM playlist_items WHERE kind = 'track' AND ref_id = 0 AND item_id > 0 AND item_id NOT IN (SELECT id FROM album_files);
UPDATE playlist_items SET item_id = -id WHERE kind = 'track' AND item_id > 0 AND item_id NOT IN (SELECT id FROM album_files);
UPDATE play_history SET file_id = -id WHERE kind = 'audiobook' AND file_id > 0 AND file_id NOT IN (SELECT id FROM audiobook_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'audiobook' AND file_id > 0 AND file_id NOT IN (SELECT id FROM audiobook_files);
DELETE FROM media_reports WHERE kind = 'audiobook' AND file_id > 0 AND file_id NOT IN (SELECT id FROM audiobook_files);
UPDATE play_history SET file_id = -id WHERE kind = 'book' AND file_id > 0 AND file_id NOT IN (SELECT id FROM book_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'book' AND file_id > 0 AND file_id NOT IN (SELECT id FROM book_files);
DELETE FROM media_reports WHERE kind = 'book' AND file_id > 0 AND file_id NOT IN (SELECT id FROM book_files);
UPDATE play_history SET file_id = -id WHERE kind = 'comic' AND file_id > 0 AND file_id NOT IN (SELECT id FROM comic_files);
UPDATE play_sessions SET file_id = -id WHERE kind = 'comic' AND file_id > 0 AND file_id NOT IN (SELECT id FROM comic_files);
DELETE FROM media_reports WHERE kind = 'comic' AND file_id > 0 AND file_id NOT IN (SELECT id FROM comic_files);
UPDATE play_history SET file_id = -id WHERE kind = 'game' AND file_id > 0 AND file_id NOT IN (SELECT id FROM games);
UPDATE play_sessions SET file_id = -id WHERE kind = 'game' AND file_id > 0 AND file_id NOT IN (SELECT id FROM games);
UPDATE play_history SET file_id = -id WHERE kind = 'picture' AND file_id > 0 AND file_id NOT IN (SELECT id FROM pictures);
UPDATE play_sessions SET file_id = -id WHERE kind = 'picture' AND file_id > 0 AND file_id NOT IN (SELECT id FROM pictures);
DELETE FROM media_filters WHERE kind = 'picture' AND item_id > 0 AND item_id NOT IN (SELECT id FROM pictures);
DELETE FROM share_links WHERE kind = 'movie' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM movies);
DELETE FROM media_requests WHERE kind = 'movie' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM movies);
DELETE FROM playlist_items WHERE kind = 'movie' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM movies);
DELETE FROM share_links WHERE kind = 'series' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM series);
DELETE FROM media_requests WHERE kind = 'series' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM series);
DELETE FROM playlist_items WHERE kind IN ('series', 'episode') AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM series);
DELETE FROM share_links WHERE kind = 'album' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM albums);
DELETE FROM media_requests WHERE kind = 'album' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM albums);
DELETE FROM playlist_items WHERE kind IN ('album', 'track') AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM albums);
DELETE FROM share_links WHERE kind = 'audiobook' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM audiobooks);
DELETE FROM media_requests WHERE kind = 'audiobook' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM audiobooks);
DELETE FROM playlist_items WHERE kind = 'audiobook' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM audiobooks);
DELETE FROM share_links WHERE kind = 'book' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM books);
DELETE FROM media_requests WHERE kind = 'book' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM books);
DELETE FROM share_links WHERE kind = 'comic' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM comics);
DELETE FROM media_requests WHERE kind = 'comic' AND entry_id > 0 AND entry_id NOT IN (SELECT id FROM comics);
DELETE FROM playlist_items WHERE kind = 'episode' AND item_id > 0 AND item_id NOT IN (SELECT id FROM serie_episodes);
DELETE FROM ratings WHERE kind = 'movie' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbmovies);
DELETE FROM ratings WHERE kind = 'series' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbseries);
DELETE FROM ratings WHERE kind = 'episode' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbserie_episodes);
DELETE FROM ratings WHERE kind = 'album' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbalbums);
DELETE FROM ratings WHERE kind = 'track' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbtracks);
DELETE FROM playlist_items WHERE kind = 'track' AND item_id < 0 AND ref_id > 0 AND ref_id NOT IN (SELECT id FROM dbtracks);
UPDATE playlist_items SET ref_id = 0 WHERE kind = 'track' AND ref_id > 0 AND ref_id NOT IN (SELECT id FROM dbtracks);
DELETE FROM ratings WHERE kind = 'artist' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbartists);
DELETE FROM ratings WHERE kind = 'audiobook' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbaudiobooks);
DELETE FROM ratings WHERE kind = 'book' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbbooks);
DELETE FROM ratings WHERE kind = 'author' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbauthors);
DELETE FROM ratings WHERE kind = 'comic' AND item_id > 0 AND item_id NOT IN (SELECT id FROM dbcomics);

CREATE INDEX idx_play_history_file ON play_history (file_id);
CREATE INDEX idx_play_sessions_file ON play_sessions (file_id);

CREATE TRIGGER trg_movie_files_gone AFTER DELETE ON movie_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'movie' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'movie' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'movie' AND file_id = OLD.id;
	DELETE FROM media_filters WHERE kind = 'movie' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_serie_episode_files_gone AFTER DELETE ON serie_episode_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'episode' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'episode' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'series' AND file_id = OLD.id;
	DELETE FROM media_filters WHERE kind = 'episode' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_album_files_gone AFTER DELETE ON album_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'track' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'track' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'album' AND file_id = OLD.id;
	DELETE FROM playlist_items WHERE kind = 'track' AND ref_id = 0 AND item_id = OLD.id;
	UPDATE playlist_items SET item_id = -id WHERE kind = 'track' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_audiobook_files_gone AFTER DELETE ON audiobook_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'audiobook' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'audiobook' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'audiobook' AND file_id = OLD.id;
END;
CREATE TRIGGER trg_book_files_gone AFTER DELETE ON book_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'book' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'book' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'book' AND file_id = OLD.id;
END;
CREATE TRIGGER trg_comic_files_gone AFTER DELETE ON comic_files FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'comic' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'comic' AND file_id = OLD.id;
	DELETE FROM media_reports WHERE kind = 'comic' AND file_id = OLD.id;
END;
CREATE TRIGGER trg_games_gone AFTER DELETE ON games FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'game' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'game' AND file_id = OLD.id;
END;
CREATE TRIGGER trg_pictures_gone AFTER DELETE ON pictures FOR EACH ROW
BEGIN
	UPDATE play_history SET file_id = -id WHERE kind = 'picture' AND file_id = OLD.id;
	UPDATE play_sessions SET file_id = -id WHERE kind = 'picture' AND file_id = OLD.id;
	DELETE FROM media_filters WHERE kind = 'picture' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_movies_gone AFTER DELETE ON movies FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'movie' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'movie' AND entry_id = OLD.id;
	DELETE FROM playlist_items WHERE kind = 'movie' AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_series_gone AFTER DELETE ON series FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'series' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'series' AND entry_id = OLD.id;
	DELETE FROM playlist_items WHERE kind IN ('series', 'episode') AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_albums_gone AFTER DELETE ON albums FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'album' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'album' AND entry_id = OLD.id;
	DELETE FROM playlist_items WHERE kind IN ('album', 'track') AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_audiobooks_gone AFTER DELETE ON audiobooks FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'audiobook' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'audiobook' AND entry_id = OLD.id;
	DELETE FROM playlist_items WHERE kind = 'audiobook' AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_books_gone AFTER DELETE ON books FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'book' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'book' AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_comics_gone AFTER DELETE ON comics FOR EACH ROW
BEGIN
	DELETE FROM share_links WHERE kind = 'comic' AND entry_id = OLD.id;
	DELETE FROM media_requests WHERE kind = 'comic' AND entry_id = OLD.id;
END;
CREATE TRIGGER trg_serie_episodes_gone AFTER DELETE ON serie_episodes FOR EACH ROW
BEGIN
	DELETE FROM playlist_items WHERE kind = 'episode' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbmovies_gone AFTER DELETE ON dbmovies FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'movie' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbseries_gone AFTER DELETE ON dbseries FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'series' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbserie_episodes_gone AFTER DELETE ON dbserie_episodes FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'episode' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbalbums_gone AFTER DELETE ON dbalbums FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'album' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbtracks_gone AFTER DELETE ON dbtracks FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'track' AND item_id = OLD.id;
	DELETE FROM playlist_items WHERE kind = 'track' AND item_id < 0 AND ref_id = OLD.id;
	UPDATE playlist_items SET ref_id = 0 WHERE kind = 'track' AND ref_id = OLD.id;
END;
CREATE TRIGGER trg_dbartists_gone AFTER DELETE ON dbartists FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'artist' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbaudiobooks_gone AFTER DELETE ON dbaudiobooks FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'audiobook' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbbooks_gone AFTER DELETE ON dbbooks FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'book' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbauthors_gone AFTER DELETE ON dbauthors FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'author' AND item_id = OLD.id;
END;
CREATE TRIGGER trg_dbcomics_gone AFTER DELETE ON dbcomics FOR EACH ROW
BEGIN
	DELETE FROM ratings WHERE kind = 'comic' AND item_id = OLD.id;
END;
