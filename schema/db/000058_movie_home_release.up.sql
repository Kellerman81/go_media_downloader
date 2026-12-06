-- The earliest digital (TMDB release type 4) and physical (type 5) release
-- of a movie, YYYY-MM-DD ("" unknown): with the quality's
-- wait_for_home_release the missing search waits for them.
ALTER TABLE dbmovies ADD COLUMN digital_release TEXT NOT NULL DEFAULT '';
ALTER TABLE dbmovies ADD COLUMN physical_release TEXT NOT NULL DEFAULT '';
