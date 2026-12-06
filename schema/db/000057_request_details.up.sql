-- A request now waits here with what its Add Media call sent (add_route,
-- add_form) and the title, year and external id it names; the list entry
-- is created only when an admin approves it (then entry_id is set).
-- Requests from before were created at once and held back with
-- dont_search: they keep their entry_id and an empty add_form.
ALTER TABLE media_requests ADD COLUMN year INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_requests ADD COLUMN external_id TEXT NOT NULL DEFAULT '';
ALTER TABLE media_requests ADD COLUMN add_route TEXT NOT NULL DEFAULT '';
ALTER TABLE media_requests ADD COLUMN add_form TEXT NOT NULL DEFAULT '';
