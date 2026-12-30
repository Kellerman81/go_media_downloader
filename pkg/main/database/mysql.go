package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/jmoiron/sqlx"
)

// dbMySQL is set when the databases are MySQL/MariaDB ([general]
// database_type = "mysql"). Both databases use the same type.
var dbMySQL bool

// errMySQLBackup: VACUUM INTO is SQLite's; a MySQL server is backed up there.
var errMySQLBackup = errors.New(
	"database backups of MySQL/MariaDB are made on the server (mysqldump, mariadb-backup)",
)

// mysqlSelected reads database_type from the configuration and sets dbMySQL.
func mysqlSelected() bool {
	g := config.GetSettingsGeneral()

	dbMySQL = g != nil && g.DatabaseType == "mysql"

	return dbMySQL
}

// IsMySQL reports whether the databases are MySQL/MariaDB instead of SQLite.
func IsMySQL() bool {
	return dbMySQL
}

// mysqlSQLMode makes MySQL read the SQLite statements: || concatenates,
// backslashes in string literals are plain characters. No strict mode and
// no ONLY_FULL_GROUP_BY: SQLite converts and groups loosely too.
const mysqlSQLMode = "'PIPES_AS_CONCAT,NO_BACKSLASH_ESCAPES,NO_ENGINE_SUBSTITUTION'"

// mysqlConfig parses a DSN (user:password@tcp(host:3306)/database) and sets
// what the application depends on.
func mysqlConfig(dsn string) (*mysql.Config, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("mysql dsn: %w", err)
	}

	if cfg.DBName == "" {
		return nil, errors.New(
			"mysql dsn: no database name (user:password@tcp(host:3306)/database)",
		)
	}

	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.Collation = "utf8mb4_unicode_ci"
	cfg.InterpolateParams = false

	if cfg.Params == nil {
		cfg.Params = make(map[string]string)
	}

	cfg.Params["sql_mode"] = mysqlSQLMode

	// 'localtime' in SQLite is the time zone of this process: NOW() is the
	// same with the session at its current offset (set per connection, so a
	// daylight saving change arrives with the next connection).
	if err := cfg.Apply(mysql.BeforeConnect(func(_ context.Context, c *mysql.Config) error {
		_, off := time.Now().Zone()
		sign := '+'

		if off < 0 {
			sign = '-'
			off = -off
		}

		c.Params["time_zone"] = fmt.Sprintf("'%c%02d:%02d'", sign, off/3600, off%3600/60)

		return nil
	})); err != nil {
		return nil, err
	}

	return cfg, nil
}

// openMySQL opens a pool whose statements are translated from SQLite.
func openMySQL(dsn string, maxConns int) (*sqlx.DB, error) {
	cfg, err := mysqlConfig(dsn)
	if err != nil {
		return nil, err
	}

	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}

	db := sqlx.NewDb(sql.OpenDB(rewriteConnector{inner: conn}), "mysql")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()

		return nil, err
	}

	if err := loadMySQLFloatCols(ctx, db); err != nil {
		db.Close()

		return nil, err
	}

	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	// A server closes idle connections (wait_timeout) and the session time
	// zone has to follow daylight saving: renew them.
	db.SetConnMaxLifetime(time.Hour)
	db.SetConnMaxIdleTime(5 * time.Minute)

	return db, nil
}

// migrateMySQL brings a MySQL database to the newest migration in dir.
func migrateMySQL(dsn, dir string) (uint, error) {
	cfg, err := mysqlConfig(dsn)
	if err != nil {
		return 0, err
	}

	cfg.MultiStatements = true

	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return 0, err
	}

	db := sql.OpenDB(conn)
	defer db.Close()

	drv, err := migratemysql.WithInstance(db, &migratemysql.Config{DatabaseName: cfg.DBName})
	if err != nil {
		return 0, err
	}

	m, err := migrate.NewWithDatabaseInstance("file://"+dir, "mysql", drv)
	if err != nil {
		return 0, err
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return 0, err
	}

	v, _, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		err = nil
	}

	return v, err
}

// rewriteConnector hands out connections that translate each statement.
type rewriteConnector struct {
	inner driver.Connector
}

func (c rewriteConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}

	return &rewriteConn{inner: conn}, nil
}

func (c rewriteConnector) Driver() driver.Driver { return c.inner.Driver() }

type rewriteConn struct {
	inner driver.Conn
}

func (c *rewriteConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *rewriteConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	r := mysqlRewrite(query)

	var (
		st  driver.Stmt
		err error
	)

	if p, ok := c.inner.(driver.ConnPrepareContext); ok {
		st, err = p.PrepareContext(ctx, r.q)
	} else {
		st, err = c.inner.Prepare(r.q)
	}

	if err != nil || r.args == nil && r.limits == nil && !r.returningID {
		return st, err
	}

	return &rewriteStmt{inner: st, r: r, conn: c.inner}, nil
}

func (c *rewriteConn) Close() error { return c.inner.Close() }

//nolint:staticcheck // driver.Conn requires it
func (c *rewriteConn) Begin() (driver.Tx, error) { return c.inner.Begin() }

func (c *rewriteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.inner.(driver.ConnBeginTx); ok {
		return b.BeginTx(ctx, opts)
	}

	return nil, driver.ErrSkip
}

func (c *rewriteConn) ExecContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	e, ok := c.inner.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	r := mysqlRewrite(query)

	mapped, err := r.mapArgs(args)
	if err != nil {
		return nil, err
	}

	res, err := e.ExecContext(ctx, r.q, mapped)

	return res, err
}

func (c *rewriteConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	q, ok := c.inner.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	r := mysqlRewrite(query)

	mapped, err := r.mapArgs(args)
	if err != nil {
		return nil, err
	}

	if r.returningID {
		return c.insertID(ctx, query, r.q, mapped)
	}

	rows, err := q.QueryContext(ctx, r.q, mapped)

	return rows, err
}

func (c *rewriteConn) insertID(
	ctx context.Context,
	query, q string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	e, ok := c.inner.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	res, err := e.ExecContext(ctx, q, args)

	return idRowsOf(ctx, c.inner, mysqlRewrite(query).upsert, res, err)
}

func idRowsOf(
	ctx context.Context,
	conn driver.Conn,
	upsert bool,
	res driver.Result,
	err error,
) (driver.Rows, error) {
	if err != nil {
		return nil, err
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	if id == 0 && upsert {
		id, err = sessionLastInsertID(ctx, conn)
		if err != nil {
			return nil, err
		}
	}

	return &idRows{id: id}, nil
}

func sessionLastInsertID(ctx context.Context, conn driver.Conn) (int64, error) {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return 0, nil
	}

	rows, err := q.QueryContext(ctx, "SELECT LAST_INSERT_ID()", nil)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	v := make([]driver.Value, 1)
	if err := rows.Next(v); err != nil {
		return 0, err
	}

	switch x := v[0].(type) {
	case int64:
		return x, nil
	case uint64:
		return int64(x), nil // an auto-increment id
	case []byte:
		return strconv.ParseInt(string(x), 10, 64)
	}

	return 0, nil
}

// idRows answers RETURNING id with the inserted id.
type idRows struct {
	id   int64
	done bool
}

func (r *idRows) Columns() []string { return []string{"id"} }
func (r *idRows) Close() error      { return nil }

func (r *idRows) Next(dest []driver.Value) error {
	if r.done || r.id == 0 {
		return io.EOF
	}

	r.done = true
	dest[0] = r.id

	return nil
}

// mapArgs orders (and repeats) the caller's arguments for the placeholders.
func (r *mysqlStmt) mapArgs(args []driver.NamedValue) ([]driver.NamedValue, error) {
	if r.args == nil && r.limits == nil {
		return args, nil
	}

	var out []driver.NamedValue

	if r.args != nil {
		out = make([]driver.NamedValue, len(r.args))
		for i, a := range r.args {
			if a >= len(args) {
				return nil, fmt.Errorf(
					"sql: placeholder ?%d without an argument (%d given)",
					a+1,
					len(args),
				)
			}

			out[i] = args[a]
			out[i].Ordinal = i + 1
		}
	} else {
		out = slices.Clone(args)
	}

	for _, l := range r.limits {
		if l >= len(out) {
			continue
		}

		if v, ok := out[l].Value.(int64); ok && v < 0 {
			out[l].Value = uint64(math.MaxUint64)
		}
	}

	return out, nil
}

// rewriteStmt is a prepared statement whose arguments are reordered.
type rewriteStmt struct {
	inner driver.Stmt
	conn  driver.Conn
	r     mysqlStmt
}

func (s *rewriteStmt) Close() error  { return s.inner.Close() }
func (s *rewriteStmt) NumInput() int { return s.r.n }

func (s *rewriteStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), valuesToNamed(args))
}

func (s *rewriteStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), valuesToNamed(args))
}

func (s *rewriteStmt) ExecContext(
	ctx context.Context,
	args []driver.NamedValue,
) (driver.Result, error) {
	mapped, err := s.r.mapArgs(args)
	if err != nil {
		return nil, err
	}

	if e, ok := s.inner.(driver.StmtExecContext); ok {
		return e.ExecContext(ctx, mapped)
	}

	return s.inner.Exec(namedToValues(mapped)) //nolint:staticcheck // fallback of the old interface
}

func (s *rewriteStmt) QueryContext(
	ctx context.Context,
	args []driver.NamedValue,
) (driver.Rows, error) {
	mapped, err := s.r.mapArgs(args)
	if err != nil {
		return nil, err
	}

	if s.r.returningID {
		var res driver.Result

		if e, ok := s.inner.(driver.StmtExecContext); ok {
			res, err = e.ExecContext(ctx, mapped)
		} else {
			// Drivers without ExecContext only have the old method.
			res, err = s.inner.Exec( //nolint:staticcheck // see above
				namedToValues(mapped),
			)
		}

		return idRowsOf(ctx, s.conn, s.r.upsert, res, err)
	}

	if q, ok := s.inner.(driver.StmtQueryContext); ok {
		return q.QueryContext(ctx, mapped)
	}

	// Drivers without QueryContext only have the old method.
	return s.inner.Query( //nolint:staticcheck // see above
		namedToValues(mapped),
	)
}

func valuesToNamed(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: args[i]}
	}

	return out
}

func namedToValues(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i := range args {
		out[i] = args[i].Value
	}

	return out
}

func (c *rewriteConn) Ping(ctx context.Context) error {
	if p, ok := c.inner.(driver.Pinger); ok {
		return p.Ping(ctx)
	}

	return nil
}

func (c *rewriteConn) ResetSession(ctx context.Context) error {
	if r, ok := c.inner.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}

	return nil
}

func (c *rewriteConn) IsValid() bool {
	if v, ok := c.inner.(driver.Validator); ok {
		return v.IsValid()
	}

	return true
}

func (c *rewriteConn) CheckNamedValue(nv *driver.NamedValue) error {
	if n, ok := c.inner.(driver.NamedValueChecker); ok {
		return n.CheckNamedValue(nv)
	}

	return driver.ErrSkip
}

// mysqlDSNRedacted is a DSN without its password, for log lines.
func mysqlDSNRedacted(dsn string) string {
	at := strings.LastIndexByte(dsn, '@')
	if at < 0 {
		return dsn
	}

	user, _, _ := strings.Cut(dsn[:at], ":")

	return user + ":***" + dsn[at:]
}

// mysqlCheckTables runs CHECK TABLE over every table: "ok" like SQLite's
// integrity_check, otherwise the server's messages.
func mysqlCheckTables(quick bool) string {
	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	var tables []string

	if err := dbData.SelectContext(
		sqlCTX,
		&tables,
		"select table_name from information_schema.tables where table_schema = database() and table_type = 'BASE TABLE'",
	); err != nil {
		return err.Error()
	}

	mode := " EXTENDED"
	if quick {
		mode = " QUICK"
	}

	var problems []string

	for i := range tables {
		rows, err := dbData.QueryxContext(
			sqlCTX,
			logger.JoinStrings("CHECK TABLE `", tables[i], "`", mode),
		)
		if err != nil {
			problems = append(problems, logger.JoinStrings(tables[i], ": ", err.Error()))
			continue
		}

		for rows.Next() {
			var tbl, op, msgType, msg string

			if rows.Scan(&tbl, &op, &msgType, &msg) == nil && !strings.EqualFold(msg, "OK") &&
				!strings.EqualFold(msgType, "note") && !strings.EqualFold(msgType, "info") {
				problems = append(problems, logger.JoinStrings(tbl, ": ", msgType, ": ", msg))
			}
		}

		rows.Close()
	}

	if len(problems) == 0 {
		return "ok"
	}

	return strings.Join(problems, "\n")
}

// loadMySQLFloatCols adds the database's DOUBLE columns to mysqlFloatCols.
func loadMySQLFloatCols(ctx context.Context, db *sqlx.DB) error {
	var names []string

	if err := db.SelectContext(
		ctx,
		&names,
		"select distinct lower(column_name) from information_schema.columns where table_schema = database() and data_type in ('double', 'float', 'decimal')",
	); err != nil {
		return err
	}

	cols := make(map[string]bool)
	if old := mysqlFloatCols.Load(); old != nil {
		maps.Copy(cols, *old)
	}

	for i := range names {
		cols[names[i]] = true
	}

	mysqlFloatCols.Store(&cols)

	mysqlRewriteMu.Lock()
	clear(mysqlRewriteCache)
	mysqlRewriteMu.Unlock()

	return nil
}
