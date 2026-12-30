package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/jmoiron/sqlx"
)

// mysqlCopyBatch is the most rows one INSERT carries (MySQL allows 65535
// placeholders in a statement).
const mysqlCopyBatch = 500

// CopyToMySQL copies the SQLite databases (data.db, imdb.db) into the MySQL
// databases of database_dsn and imdb_database_dsn, replacing what they hold.
// It runs while the program still uses SQLite; afterwards database_type
// "mysql" and a restart switch over. Returns the copied rows per table.
func CopyToMySQL(ctx context.Context) (map[string]int64, error) {
	if dbMySQL {
		return nil, errors.New("the program already uses MySQL")
	}

	g := config.GetSettingsGeneral()
	if g.DatabaseDSN == "" || g.ImdbDatabaseDSN == "" {
		return nil, errors.New("database_dsn and imdb_database_dsn are not set")
	}

	counts := make(map[string]int64)

	readWriteMu.Lock()

	err := copySQLiteToMySQL(ctx, dbData, g.DatabaseDSN, "./schema/mysqldb", false, counts)
	readWriteMu.Unlock()

	if err != nil {
		return counts, fmt.Errorf("main database: %w", err)
	}

	if dbImdb != nil {
		if err := copySQLiteToMySQL(
			ctx,
			dbImdb,
			g.ImdbDatabaseDSN,
			"./schema/mysqlimdbdb",
			true,
			counts,
		); err != nil {
			return counts, fmt.Errorf("imdb database: %w", err)
		}
	}

	return counts, nil
}

// copySQLiteToMySQL copies every table the MySQL database has from src. With
// swap the rows go into a copy of each table first, which then takes the
// table's place (the IMDb tables stay usable during the copy; they have no
// triggers, which a copy would lose).
func copySQLiteToMySQL(
	ctx context.Context,
	src *sqlx.DB,
	dsn, schemaDir string,
	swap bool,
	counts map[string]int64,
) error {
	if _, err := migrateMySQL(dsn, schemaDir); err != nil {
		return err
	}

	dst, err := openMySQL(dsn, 2)
	if err != nil {
		return err
	}
	defer dst.Close()

	var tables []string

	if err := dst.SelectContext(
		ctx,
		&tables,
		"select table_name from information_schema.tables where table_schema = database() and table_type = 'BASE TABLE' and table_name <> 'schema_migrations'",
	); err != nil {
		return err
	}

	var srcTables []string

	if err := src.SelectContext(
		ctx,
		&srcTables,
		"select name from sqlite_master where type = 'table'",
	); err != nil {
		return err
	}

	for i := range tables {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if !slices.Contains(srcTables, tables[i]) {
			continue
		}

		n, err := copyTable(ctx, src, dst, tables[i], swap)
		if err != nil {
			return fmt.Errorf("table %s: %w", tables[i], err)
		}

		counts[tables[i]] = n

		logger.Logtype("info", 0).Str("table", tables[i]).Int64("rows", n).Msg("Copied to MySQL")
	}

	return nil
}

func copyTable(ctx context.Context, src, dst *sqlx.DB, table string, swap bool) (int64, error) {
	var dstCols []string

	if err := dst.SelectContext(
		ctx,
		&dstCols,
		"select column_name from information_schema.columns where table_schema = database() and table_name = ? order by ordinal_position",
		table,
	); err != nil {
		return 0, err
	}

	var srcCols []string

	if err := src.SelectContext(
		ctx,
		&srcCols,
		"select name from pragma_table_info(?)",
		table,
	); err != nil {
		return 0, err
	}

	cols := make([]string, 0, len(dstCols))
	for i := range dstCols {
		if slices.Contains(srcCols, dstCols[i]) {
			cols = append(cols, dstCols[i])
		}
	}

	if len(cols) == 0 {
		return 0, nil
	}

	target := table
	if swap {
		target = table + "_gmdnew"
		if _, err := dst.ExecContext(
			ctx,
			logger.JoinStrings("DROP TABLE IF EXISTS `", target, "`"),
		); err != nil {
			return 0, err
		}

		if _, err := dst.ExecContext(
			ctx,
			logger.JoinStrings("CREATE TABLE `", target, "` LIKE `", table, "`"),
		); err != nil {
			return 0, err
		}
	} else if _, err := dst.ExecContext(ctx, logger.JoinStrings("TRUNCATE TABLE `", table, "`")); err != nil {
		// TRUNCATE fires no triggers (deleting a dbmovie would delete its
		// translations, copied or not).
		return 0, err
	}

	quoted := logger.JoinStrings("`", strings.Join(cols, "`, `"), "`")

	rows, err := src.QueryContext(ctx, logger.JoinStrings("SELECT ", quoted, " FROM `", table, "`"))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	batch := max(1, min(mysqlCopyBatch, 60000/len(cols)))
	one := logger.JoinStrings("(?", strings.Repeat(", ?", len(cols)-1), ")")
	head := logger.JoinStrings("INSERT IGNORE INTO `", target, "` (", quoted, ") VALUES ")

	var (
		n    int64
		args = make([]any, 0, batch*len(cols))
		cnt  int
	)

	flush := func() error {
		if cnt == 0 {
			return nil
		}

		q := logger.JoinStrings(head, one, strings.Repeat(", "+one, cnt-1))
		if _, err := dst.ExecContext(ctx, q, args...); err != nil {
			return err
		}

		n += int64(cnt)

		args = args[:0]
		cnt = 0

		return nil
	}

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))

	for i := range vals {
		ptrs[i] = &vals[i]
	}

	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}

		args = append(args, vals...)
		cnt++

		if cnt != batch {
			continue
		}

		if err := flush(); err != nil {
			return n, err
		}
	}

	if err := rows.Err(); err != nil {
		return n, err
	}

	if err := flush(); err != nil {
		return n, err
	}

	if swap {
		old := table + "_gmdold"
		if _, err := dst.ExecContext(
			ctx,
			logger.JoinStrings(
				"RENAME TABLE `",
				table,
				"` TO `",
				old,
				"`, `",
				target,
				"` TO `",
				table,
				"`",
			),
		); err != nil {
			return n, err
		}

		if _, err := dst.ExecContext(
			ctx,
			logger.JoinStrings("DROP TABLE `", old, "`"),
		); err != nil {
			return n, err
		}
	}

	return n, nil
}

// exchangeImdbMySQL loads the IMDb import (a SQLite file made by init_imdb)
// into the MySQL IMDb database, table by table in place of the old ones.
func exchangeImdbMySQL(path string) {
	if err := validateImdbDBFile(path); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, path).
			Err(err).
			Msg("New imdb database not usable - keeping current one")

		return
	}

	src, err := sqlx.Connect(
		"sqlite",
		logger.JoinStrings("file:", path, "?mode=ro&_pragma=busy_timeout(10000)"),
	)
	if err != nil {
		logger.Logtype("error", 1).Str(logger.StrFile, path).Err(err).Msg("open imdb import")

		return
	}

	counts := make(map[string]int64)

	err = copySQLiteToMySQL(
		context.Background(),
		src,
		config.GetSettingsGeneral().ImdbDatabaseDSN,
		"./schema/mysqlimdbdb",
		true,
		counts,
	)

	src.Close()
	InvalidateImdbStmt()

	if err != nil {
		logger.Logtype("error", 1).Err(err).Msg("Failed to load the imdb import into MySQL")

		return
	}

	os.Remove(path)
	logger.Logtype("info", 0).
		Int64("titles", counts["imdb_titles"]).
		Msg("IMDb data loaded into MySQL")
}
