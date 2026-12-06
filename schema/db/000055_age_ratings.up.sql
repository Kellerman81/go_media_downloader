-- Age ratings of movies and series for the accounts' age limit:
-- certification is the rating of the certification country ("12", "PG-13",
-- "TV-MA"), age_min its age (-1 not known). users.max_age is the highest
-- age an account may see (-1 no limit).
ALTER TABLE "dbmovies" ADD COLUMN "certification" text NOT NULL DEFAULT '';
ALTER TABLE "dbmovies" ADD COLUMN "age_min" integer NOT NULL DEFAULT -1;
ALTER TABLE "dbseries" ADD COLUMN "certification" text NOT NULL DEFAULT '';
ALTER TABLE "dbseries" ADD COLUMN "age_min" integer NOT NULL DEFAULT -1;
ALTER TABLE "users" ADD COLUMN "max_age" integer NOT NULL DEFAULT -1;
