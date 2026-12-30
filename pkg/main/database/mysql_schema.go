package database

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// mysqlIndexBytes is InnoDB's limit for one index key (utf8mb4: 4 bytes a
// character, 8 for a BIGINT). An indexed text column becomes VARCHAR(768);
// an index of several text columns uses prefixes so it stays below the limit.
const (
	mysqlIndexBytes = 3072
	mysqlVarcharLen = 768
)

type sqliteColumn struct {
	Dflt    *string `db:"dflt_value"`
	Name    string  `db:"name"`
	Type    string  `db:"type"`
	Cid     int     `db:"cid"`
	NotNull int     `db:"notnull"`
	Pk      int     `db:"pk"`
}

type sqliteIndex struct {
	Name    string `db:"name"`
	Origin  string `db:"origin"`
	Seq     int    `db:"seq"`
	Unique  int    `db:"unique"`
	Partial int    `db:"partial"`
}

type sqliteIndexCol struct {
	Name  *string `db:"name"`
	Coll  *string `db:"coll"`
	Seqno int     `db:"seqno"`
	Cid   int     `db:"cid"`
	Desc  int     `db:"desc"`
	Key   int     `db:"key"`
}

type mysqlIndexDef struct {
	name    string
	cols    []sqliteIndexCol
	unique  bool
	primary bool
}

var (
	reTriggerUpdatedAt = regexp.MustCompile(
		`(?is)^CREATE TRIGGER\s+(\w+)\s+AFTER UPDATE\s+ON\s+(\w+)\s+FOR EACH ROW\s+BEGIN\s+UPDATE\s+\w+\s+SET\s+(\w+)\s*=\s*current_timestamp\s+WHERE\s+id\s*=\s*old\.id;\s*END$`,
	)
	reTriggerDelete = regexp.MustCompile(
		`(?is)^CREATE TRIGGER\s+(\w+)\s+AFTER DELETE\s+ON\s+(\w+)\s+(?:FOR EACH ROW\s+)?BEGIN\s+(DELETE FROM .+?);\s*END$`,
	)
)

// MySQLSchemaDDL returns the MySQL/MariaDB DDL for the schema of the given
// (migrated) SQLite database: tables, indexes and triggers. It is how the
// MySQL baseline migration is made: the SQLite migrations stay the source of
// the schema.
func MySQLSchemaDDL(ctx context.Context, src *sqlx.DB) (string, error) {
	var tables []string

	if err := src.SelectContext(
		ctx,
		&tables,
		"select name from sqlite_master where type = 'table' and name not like 'sqlite_%' order by name",
	); err != nil {
		return "", err
	}

	var b strings.Builder

	// The rows below are written as SQLite has them: backslashes are plain.
	b.WriteString("SET SESSION sql_mode = " + mysqlSQLMode + ";\n")

	for i := range tables {
		if err := mysqlTableDDL(ctx, src, tables[i], &b); err != nil {
			return "", fmt.Errorf("table %s: %w", tables[i], err)
		}
	}

	// Rows the migrations put in (the qualities).
	for i := range tables {
		if err := mysqlTableRows(ctx, src, tables[i], &b); err != nil {
			return "", fmt.Errorf("rows of %s: %w", tables[i], err)
		}
	}

	var triggers []struct {
		Name string `db:"name"`
		SQL  string `db:"sql"`
	}

	if err := src.SelectContext(ctx, &triggers,
		"select name, sql from sqlite_master where type = 'trigger' order by name"); err != nil {
		return "", err
	}

	for i := range triggers {
		s := strings.TrimSpace(triggers[i].SQL)
		if m := reTriggerUpdatedAt.FindStringSubmatch(s); m != nil {
			fmt.Fprintf(
				&b,
				"CREATE TRIGGER `%s` BEFORE UPDATE ON `%s` FOR EACH ROW SET NEW.`%s` = UTC_TIMESTAMP();\n",
				m[1],
				m[2],
				m[3],
			)

			continue
		}

		if m := reTriggerDelete.FindStringSubmatch(s); m != nil {
			fmt.Fprintf(&b, "CREATE TRIGGER `%s` AFTER DELETE ON `%s` FOR EACH ROW %s;\n",
				m[1], m[2], strings.Join(strings.Fields(m[3]), " "))

			continue
		}

		return "", fmt.Errorf("trigger %s: no MySQL form for %q", triggers[i].Name, s)
	}

	return b.String(), nil
}

func mysqlTableDDL(ctx context.Context, src *sqlx.DB, table string, b *strings.Builder) error {
	var cols []sqliteColumn

	if err := src.SelectContext(
		ctx,
		&cols,
		"select cid, name, type, `notnull`, dflt_value, pk from pragma_table_info(?)",
		table,
	); err != nil {
		return err
	}

	var list []sqliteIndex

	if err := src.SelectContext(
		ctx,
		&list,
		"select seq, name, `unique`, origin, partial from pragma_index_list(?)",
		table,
	); err != nil {
		return err
	}

	byName := make(map[string]*sqliteColumn, len(cols))
	for i := range cols {
		byName[cols[i].Name] = &cols[i]
	}

	pkCols := 0
	for i := range cols {
		if cols[i].Pk > 0 {
			pkCols++
		}
	}

	var indexes []mysqlIndexDef

	indexed := make(map[string]bool)
	binary := make(map[string]bool)

	for i := range list {
		var ic []sqliteIndexCol

		if err := src.SelectContext(
			ctx,
			&ic,
			"select seqno, cid, name, `desc`, coll, `key` from pragma_index_xinfo(?)",
			list[i].Name,
		); err != nil {
			return err
		}

		keyCols := ic[:0]
		for j := range ic {
			if ic[j].Key == 1 {
				if ic[j].Name == nil {
					return fmt.Errorf(
						"index %s: expression columns have no MySQL form",
						list[i].Name,
					)
				}

				keyCols = append(keyCols, ic[j])
			}
		}

		def := mysqlIndexDef{
			name:    list[i].Name,
			cols:    keyCols,
			unique:  list[i].Unique == 1,
			primary: list[i].Origin == "pk",
		}
		if after, ok := strings.CutPrefix(def.name, "sqlite_autoindex_"); ok {
			def.name = "uq_" + after
		}

		for j := range keyCols {
			n := *keyCols[j].Name
			if !mysqlIsText(byName[n]) {
				continue
			}

			indexed[n] = true
			// Case variants are different rows in SQLite: keep them
			// apart in a unique key, which MySQL's _ci collation would
			// not.
			if def.unique &&
				(keyCols[j].Coll == nil || !strings.EqualFold(*keyCols[j].Coll, "NOCASE")) {
				binary[n] = true
			}
		}

		indexes = append(indexes, def)
	}

	fmt.Fprintf(b, "CREATE TABLE `%s` (\n", table)

	for i := range cols {
		c := &cols[i]
		if i > 0 {
			b.WriteString(",\n")
		}

		fmt.Fprintf(b, "  `%s` %s", c.Name, mysqlColumnType(c, indexed[c.Name], binary[c.Name]))

		if c.NotNull == 1 || c.Pk > 0 {
			b.WriteString(" NOT NULL")
		}

		if pkCols == 1 && c.Pk == 1 && strings.EqualFold(c.Type, "integer") {
			b.WriteString(" AUTO_INCREMENT")
		} else if d, err := mysqlDefault(c); err != nil {
			return fmt.Errorf("column %s: %w", c.Name, err)
		} else if d != "" {
			b.WriteString(" DEFAULT ")
			b.WriteString(d)
		}
	}

	if pkCols > 0 {
		pk := make([]sqliteIndexCol, 0, pkCols)
		for n := 1; n <= pkCols; n++ {
			for i := range cols {
				if cols[i].Pk == n {
					pk = append(pk, sqliteIndexCol{Name: &cols[i].Name})
				}
			}
		}

		fmt.Fprintf(b, ",\n  PRIMARY KEY (%s)", mysqlIndexCols(pk, byName))
	}

	// Primary keys come from table_info; the others in a stable order.
	slices.SortFunc(
		indexes,
		func(a, c mysqlIndexDef) int { return strings.Compare(a.name, c.name) },
	)

	for i := range indexes {
		if indexes[i].primary {
			continue
		}

		kind := "KEY"
		if indexes[i].unique {
			kind = "UNIQUE KEY"
		}

		fmt.Fprintf(
			b,
			",\n  %s `%s` (%s)",
			kind,
			indexes[i].name,
			mysqlIndexCols(indexes[i].cols, byName),
		)
	}

	b.WriteString("\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;\n")

	return nil
}

func mysqlIsText(c *sqliteColumn) bool {
	if c == nil {
		return false
	}

	t := strings.ToUpper(c.Type)

	return t == "" || strings.Contains(t, "TEXT") || strings.Contains(t, "CHAR") ||
		strings.Contains(t, "CLOB")
}

func mysqlColumnType(c *sqliteColumn, indexed, binary bool) string {
	t := strings.ToUpper(c.Type)

	switch {
	case mysqlIsText(c):
		if !indexed && c.Pk == 0 {
			return "LONGTEXT"
		}

		if binary {
			return fmt.Sprintf("VARCHAR(%d) COLLATE utf8mb4_bin", mysqlVarcharLen)
		}

		return fmt.Sprintf("VARCHAR(%d)", mysqlVarcharLen)

	case strings.Contains(t, "INT"), strings.HasPrefix(t, "NUMERIC"), strings.HasPrefix(t, "BOOL"):
		return "BIGINT"
	case strings.Contains(t, "REAL"), strings.Contains(t, "FLOA"), strings.Contains(t, "DOUBT"):
		return "DOUBLE"
	case strings.Contains(t, "BLOB"):
		return "LONGBLOB"
	case strings.HasPrefix(t, "DATETIME"), strings.HasPrefix(t, "TIMESTAMP"):
		// Fractions of a second: the program orders by times it writes
		// with them.
		return "DATETIME(6)"
	case t == "DATE":
		return "DATE"
	}

	return "LONGTEXT"
}

// mysqlDefault translates a SQLite column default. Defaults of TEXT and BLOB
// columns must be expressions in MySQL 8, which MariaDB accepts too.
func mysqlDefault(c *sqliteColumn) (string, error) {
	if c.Dflt == nil {
		return "", nil
	}

	d := strings.TrimSpace(*c.Dflt)
	switch strings.ToLower(d) {
	case "null":
		return "NULL", nil
	case "current_timestamp":
		// Whole seconds, like SQLite's current_timestamp (and the queries').
		return "(UTC_TIMESTAMP())", nil
	case "datetime('now','localtime')", "datetime('now', 'localtime')":
		return "(NOW())", nil
	}

	if len(d) >= 2 && (d[0] == '"' && d[len(d)-1] == '"' || d[0] == '\'' && d[len(d)-1] == '\'') {
		lit := d
		if d[0] == '"' {
			lit = "'" + strings.ReplaceAll(
				strings.ReplaceAll(d[1:len(d)-1], `""`, `"`),
				"'",
				"''",
			) + "'"
		}

		if mysqlColumnType(c, false, false) == "LONGTEXT" {
			return "(" + lit + ")", nil
		}

		return lit, nil
	}

	if strings.Trim(d, "-+0123456789.") == "" {
		if mysqlIsText(c) {
			return "('" + d + "')", nil
		}

		return d, nil
	}

	return "", errors.New("no MySQL form for default " + d)
}

// mysqlIndexCols lists an index's columns; text columns get a prefix length
// when the full columns would not fit InnoDB's key size.
func mysqlIndexCols(cols []sqliteIndexCol, byName map[string]*sqliteColumn) string {
	text := 0
	for i := range cols {
		if mysqlIsText(byName[*cols[i].Name]) {
			text++
		}
	}

	prefix := 0
	if text > 0 {
		perCol := (mysqlIndexBytes - 8*(len(cols)-text)) / 4 / text
		if perCol < mysqlVarcharLen {
			prefix = perCol
		}
	}

	parts := make([]string, len(cols))
	for i := range cols {
		p := "`" + *cols[i].Name + "`"
		if prefix > 0 && mysqlIsText(byName[*cols[i].Name]) {
			p = fmt.Sprintf("%s(%d)", p, prefix)
		}

		if cols[i].Desc == 1 {
			p += " DESC"
		}

		parts[i] = p
	}

	return strings.Join(parts, ", ")
}

// mysqlTableRows writes the table's rows as INSERT statements. Columns that
// default to the current time are left to that default, so the file doesn't
// change with the time it is made.
func mysqlTableRows(ctx context.Context, src *sqlx.DB, table string, b *strings.Builder) error {
	var cols []sqliteColumn

	if err := src.SelectContext(
		ctx,
		&cols,
		"select cid, name, type, `notnull`, dflt_value, pk from pragma_table_info(?)",
		table,
	); err != nil {
		return err
	}

	names := make([]string, 0, len(cols))
	for i := range cols {
		if d := cols[i].Dflt; d != nil &&
			(strings.Contains(strings.ToLower(*d), "current_timestamp") || strings.Contains(strings.ToLower(*d), "now")) {
			continue
		}

		names = append(names, cols[i].Name)
	}

	order := "rowid"
	if len(cols) > 0 && cols[0].Pk > 0 {
		order = "`" + cols[0].Name + "`"
	}

	rows, err := src.QueryContext(
		ctx,
		"SELECT `"+strings.Join(names, "`, `")+"` FROM `"+table+"` ORDER BY "+order,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	vals := make([]any, len(names))
	ptrs := make([]any, len(names))

	for i := range vals {
		ptrs[i] = &vals[i]
	}

	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}

		fmt.Fprintf(b, "INSERT INTO `%s` (`%s`) VALUES (", table, strings.Join(names, "`, `"))

		for i := range vals {
			if i > 0 {
				b.WriteString(", ")
			}

			b.WriteString(mysqlLiteral(vals[i]))
		}

		b.WriteString(");\n")
	}

	return rows.Err()
}

func mysqlLiteral(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		if x {
			return "1"
		}

		return "0"

	case []byte:
		return fmt.Sprintf("X'%x'", x)
	case time.Time:
		return "'" + x.UTC().Format("2006-01-02 15:04:05") + "'"
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'"
	}

	return "'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
}
