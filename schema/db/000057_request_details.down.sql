DELETE FROM media_requests WHERE entry_id = 0;
ALTER TABLE media_requests DROP COLUMN add_form;
ALTER TABLE media_requests DROP COLUMN add_route;
ALTER TABLE media_requests DROP COLUMN external_id;
ALTER TABLE media_requests DROP COLUMN year;
