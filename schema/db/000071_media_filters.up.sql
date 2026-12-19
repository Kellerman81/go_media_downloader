-- An account's picture settings for one item: the filters and transforms
-- (brightness, contrast, hue, rotation, ...) of a movie or episode file
-- (kind movie/episode, item_id = its file id) or a picture (kind picture),
-- as JSON. They apply each time the account plays or views it.
CREATE TABLE IF NOT EXISTS "media_filters" (
	"username" text NOT NULL,
	"kind" text NOT NULL,
	"item_id" integer NOT NULL,
	"settings" text NOT NULL,
	"updated_at" datetime NOT NULL DEFAULT current_timestamp,
	PRIMARY KEY ("username", "kind", "item_id")
);
