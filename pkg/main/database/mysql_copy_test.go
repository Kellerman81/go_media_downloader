package database

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestCopySQLiteToMySQL copies a SQLite database into the MySQL test
// database (GMD_TEST_MYSQL_DSN): rows, times and texts arrive, a copied
// dbmovie keeps its translations, and the IMDb tables are swapped in.
func TestCopySQLiteToMySQL(t *testing.T) {
	dsn, imdbDSN := os.Getenv("GMD_TEST_MYSQL_DSN"), os.Getenv("GMD_TEST_MYSQL_IMDB_DSN")
	if dsn == "" || imdbDSN == "" {
		t.Skip("GMD_TEST_MYSQL_DSN and GMD_TEST_MYSQL_IMDB_DSN not set")
	}

	src, err := openMigratedSQLite("../schema/db")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()

	for _, q := range []string{
		`insert into dbmovies (id, title, year, vote_average) values (7, 'It''s a \ test', 1999, 7.5)`,
		"insert into movies (id, dbmovie_id, listname) values (3, 7, 'EN')",
		"insert into metadata_translations (media_type, media_id, field, language, translation) values ('dbmovie', 7, 'title', 'de', 'Ein Test')",
		"insert into job_histories (id, job_type, job_group, started) values (1, 'feeds', 'movie_EN', '2026-12-01 10:20:30')",
	} {
		if _, err := src.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}

	counts := map[string]int64{}
	if err := copySQLiteToMySQL(
		context.Background(),
		src,
		dsn,
		"../schema/mysqldb",
		false,
		counts,
	); err != nil {
		t.Fatal(err)
	}

	if counts["qualities"] != 64 || counts["dbmovies"] != 1 ||
		counts["metadata_translations"] != 1 {
		t.Errorf("counts: %v", counts)
	}

	dst, err := openMySQL(dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	var m struct {
		Title string  `db:"title"`
		Vote  float64 `db:"vote_average"`
	}
	if err := dst.Get(
		&m,
		"select title, vote_average from dbmovies where id = 7",
	); err != nil || m.Title != `It's a \ test` ||
		m.Vote != 7.5 {
		t.Errorf("dbmovie: %+v, %v", m, err)
	}

	var started time.Time
	if err := dst.Get(&started, "select started from job_histories where id = 1"); err != nil ||
		started.Format(time.DateTime) != "2026-12-01 10:20:30" {
		t.Errorf("job start: %v, %v", started, err)
	}

	var n int
	if err := dst.Get(
		&n,
		"select count(*) from metadata_translations where media_id = 7",
	); err != nil ||
		n != 1 {
		t.Errorf("translations after the copy: %d, %v", n, err)
	}

	// Copying again replaces the rows instead of adding to them.
	if err := copySQLiteToMySQL(
		context.Background(),
		src,
		dsn,
		"../schema/mysqldb",
		false,
		counts,
	); err != nil {
		t.Fatal(err)
	}

	if err := dst.Get(&n, "select count(*) from movies"); err != nil || n != 1 {
		t.Errorf("movies after copying twice: %d, %v", n, err)
	}

	isrc, err := openMigratedSQLite("../schema/imdbdb")
	if err != nil {
		t.Fatal(err)
	}
	defer isrc.Close()

	if _, err := isrc.Exec(
		"insert into imdb_titles (tconst, primary_title, start_year) values ('tt1', 'One', 2001), ('tt2', 'Two', 2002)",
	); err != nil {
		t.Fatal(err)
	}

	if err := copySQLiteToMySQL(
		context.Background(),
		isrc,
		imdbDSN,
		"../schema/mysqlimdbdb",
		true,
		counts,
	); err != nil {
		t.Fatal(err)
	}

	idst, err := openMySQL(imdbDSN, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer idst.Close()

	if err := idst.Get(&n, "select count(*) from imdb_titles"); err != nil || n != 2 {
		t.Errorf("imdb titles: %d, %v", n, err)
	}

	var left int
	if err := idst.Get(
		&left,
		"select count(*) from information_schema.tables where table_schema = database() and table_name like '%gmd%'",
	); err != nil ||
		left != 0 {
		t.Errorf("tables left from the swap: %d, %v", left, err)
	}
}
