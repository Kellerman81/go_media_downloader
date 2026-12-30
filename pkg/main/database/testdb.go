package database

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/jmoiron/sqlx"
)

// UseMigratedTestDB points the package at a fresh in-memory main database
// built from the *.up.sql migrations in schemaDir, and returns a function that
// restores the previous database. It lets tests in other packages run code
// that queries through this package. Not for production use.
func UseMigratedTestDB(schemaDir string) (func(), error) {
	return useMigratedTestDB(schemaDir, &dbData)
}

// UseMigratedTestIMDB is UseMigratedTestDB for the IMDb database
// (schema/imdbdb). Not for production use.
func UseMigratedTestIMDB(schemaDir string) (func(), error) {
	return useMigratedTestDB(schemaDir, &dbImdb)
}

func useMigratedTestDB(schemaDir string, target **sqlx.DB) (func(), error) {
	if dsn := testMySQLDSN(target); dsn != "" {
		return useMySQLTestDB(schemaDir, dsn, target)
	}

	db, err := openMigratedSQLite(schemaDir)
	if err != nil {
		return nil, err
	}

	NewCache(time.Hour, time.Hour)
	// Statements are cached by SQL text: drop any bound to the previous db.
	cache.ristrettoStmt.Clear()

	prev := *target

	*target = db

	return func() {
		// Statements are cached by SQL text; drop the ones bound to this db.
		cache.ristrettoStmt.Clear()

		*target = prev

		db.Close()
	}, nil
}

// openMigratedSQLite builds an in-memory SQLite database from the *.up.sql
// migrations in schemaDir.
func openMigratedSQLite(schemaDir string) (*sqlx.DB, error) {
	files, err := filepath.Glob(filepath.Join(schemaDir, "*.up.sql"))
	if err != nil {
		return nil, err
	}

	if len(files) == 0 {
		return nil, os.ErrNotExist
	}

	slices.Sort(files)

	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	for fileIndex := range files {
		b, err := os.ReadFile(files[fileIndex])
		if err != nil {
			db.Close()

			return nil, err
		}

		if _, err := db.ExecContext(context.Background(), string(b)); err != nil {
			db.Close()

			return nil, err
		}
	}

	// Like dataDBDSN, after the migrations (see there).
	if _, err := db.ExecContext(context.Background(), "PRAGMA foreign_keys = ON"); err != nil {
		db.Close()

		return nil, err
	}

	return db, nil
}

// testMySQLDSN is the MySQL/MariaDB database the tests use instead of an
// in-memory SQLite one: GMD_TEST_MYSQL_DSN (main) and GMD_TEST_MYSQL_IMDB_DSN.
// Every use empties it.
func testMySQLDSN(target **sqlx.DB) string {
	if target == &dbImdb {
		return os.Getenv("GMD_TEST_MYSQL_IMDB_DSN")
	}

	return os.Getenv("GMD_TEST_MYSQL_DSN")
}

// mysqlTestSeeds are the rows the migrations put in, per DSN and table:
// restored after the tables are emptied.
var mysqlTestSeeds = make(map[string]map[string]mysqlSeed)

type mysqlSeed struct {
	cols []string
	rows [][]any
}

// resetMySQLTestDB makes a fresh schema once per test binary, and after that
// empties the tables and puts the migrations' rows back.
func resetMySQLTestDB(ctx context.Context, db *sqlx.DB, dsn, dir string) error {
	var tables []string

	if err := db.SelectContext(
		ctx,
		&tables,
		"select table_name from information_schema.tables where table_schema = database() and table_type = 'BASE TABLE'",
	); err != nil {
		return err
	}

	seeds, migrated := mysqlTestSeeds[dsn]
	if !migrated {
		for i := range tables {
			if _, err := db.ExecContext(ctx, "DROP TABLE `"+tables[i]+"`"); err != nil {
				return err
			}
		}

		if _, err := migrateMySQL(dsn, dir); err != nil {
			return err
		}

		seeds = make(map[string]mysqlSeed)

		tables = tables[:0]
		if err := db.SelectContext(
			ctx,
			&tables,
			"select table_name from information_schema.tables where table_schema = database() and table_type = 'BASE TABLE' and table_name <> 'schema_migrations'",
		); err != nil {
			return err
		}

		for i := range tables {
			rows, err := db.QueryContext(ctx, "SELECT * FROM `"+tables[i]+"`")
			if err != nil {
				return err
			}

			cols, _ := rows.Columns()
			seed := mysqlSeed{cols: cols}

			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))

				for c := range vals {
					ptrs[c] = &vals[c]
				}

				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()

					return err
				}

				seed.rows = append(seed.rows, vals)
			}

			err = rows.Err()
			rows.Close()

			if err != nil {
				return err
			}

			if len(seed.rows) > 0 {
				seeds[tables[i]] = seed
			}
		}

		mysqlTestSeeds[dsn] = seeds

		return nil
	}

	for i := range tables {
		if tables[i] == "schema_migrations" {
			continue
		}

		if _, err := db.ExecContext(ctx, "TRUNCATE TABLE `"+tables[i]+"`"); err != nil {
			return err
		}
	}

	for table, seed := range seeds {
		q := logger.JoinStrings(
			"INSERT INTO `",
			table,
			"` (`",
			strings.Join(seed.cols, "`, `"),
			"`) VALUES (?",
			strings.Repeat(", ?", len(seed.cols)-1),
			")",
		)
		for r := range seed.rows {
			if _, err := db.ExecContext(ctx, q, seed.rows[r]...); err != nil {
				return err
			}
		}
	}

	return nil
}

func useMySQLTestDB(schemaDir, dsn string, target **sqlx.DB) (func(), error) {
	dir := filepath.Join(filepath.Dir(schemaDir), "mysql"+filepath.Base(schemaDir))
	if target == &dbData {
		sqliteSchemaDir = schemaDir
	}

	db, err := openMySQL(dsn, 4)
	if err != nil {
		return nil, err
	}

	ctx := context.Background()

	if err := resetMySQLTestDB(ctx, db, dsn, dir); err != nil {
		db.Close()

		return nil, err
	}

	NewCache(time.Hour, time.Hour)
	cache.ristrettoStmt.Clear()

	prev, prevMySQL := *target, dbMySQL

	*target = db
	dbMySQL = true

	return func() {
		cache.ristrettoStmt.Clear()

		*target = prev
		dbMySQL = prevMySQL

		db.Close()
	}, nil
}
