package database

import (
	"database/sql/driver"
	"math"
	"testing"
)

func TestMySQLTranslate(t *testing.T) {
	cols := map[string]bool{"duration": true}
	mysqlFloatCols.Store(&cols)

	for _, c := range [][2]string{
		{"select * from users where username = ? collate nocase", "select * from users where username = ? collate utf8mb4_unicode_ci"},
		{"insert or ignore into t (a) values (?)", "insert ignore into t (a) values (?)"},
		{"INSERT OR REPLACE INTO t (a) VALUES (?)", "REPLACE INTO t (a) VALUES (?)"},
		{
			"insert into r (a, b) values (?, ?) on conflict (a collate nocase) do update set b = excluded.b, c = current_timestamp",
			"insert into r (a, b) values (?, ?) ON DUPLICATE KEY UPDATE b = VALUES(b), c = UTC_TIMESTAMP()",
		},
		{"insert into t (a) values (?) on conflict do nothing", "insert IGNORE into t (a) values (?) "},
		{"select datetime('now','localtime')", "select NOW()"},
		{"where d < datetime('now','-'||?||' hours')", "where d < (UTC_TIMESTAMP() - INTERVAL (?) HOUR)"},
		{"where d < datetime('now', 'localtime', '-61 days')", "where d < (NOW() - INTERVAL 61 DAY)"},
		{"where d > datetime('now', '-1 month')", "where d > (UTC_TIMESTAMP() - INTERVAL 1 MONTH)"},
		{"where d < date('now','localtime','-3 days')", "where d < DATE((NOW() - INTERVAL 3 DAY))"},
		{"select (julianday('now') - julianday(i.created_at)) * 86400", "select ((TO_SECONDS(UTC_TIMESTAMP()) / 86400.0) - (TO_SECONDS(i.created_at) / 86400.0)) * 86400"},
		{"select strftime('%Y-%m-%d %H:%M', created_at, 'localtime')", "select DATE_FORMAT(CONVERT_TZ(created_at, '+00:00', @@session.time_zone), '%Y-%m-%d %H:%i')"},
		{"select strftime('%Y-%m-%d %H:%M:%S', s.started_at)", "select DATE_FORMAT(s.started_at, '%Y-%m-%d %H:%i:%s')"},
		{"select count() from t", "select COUNT(*) from t"},
		{"select count(distinct a) from t", "select COUNT(distinct a) from t"},
		{"order by random() limit 1", "order by RAND() limit 1"},
		{"select max(a, b), max(c) from t", "select GREATEST(a, b), max(c) from t"},
		{"select cast(x as integer), CAST(y AS TEXT), cast(z as real)", "select CAST(x AS SIGNED), CAST(y AS CHAR), CAST(z AS DOUBLE)"},
		{"select json_extract(s, '$.a') from t", "select JSON_UNQUOTE(JSON_EXTRACT(s, '$.a')) from t"},
		{"where id in (select value from json_each(?))", "where id in (select value from JSON_TABLE(?, '$[*]' COLUMNS(value VARCHAR(768) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci PATH '$')) AS json_each)"},
		{"from users u, json_each(u.s) f where", "from users u, JSON_TABLE(u.s, '$[*]' COLUMNS(value VARCHAR(768) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci PATH '$')) f where"},
		{"select group_concat(f.filename, ' ') from f", "select GROUP_CONCAT(f.filename SEPARATOR ' ') from f"},
		{"select g.system, character from t where system = ?", "select g.`system`, `character` from t where `system` = ?"},
		{"select length(a) from t where a == ?", "select CHAR_LENGTH(a) from t where a = ?"},
		{
			"INSERT INTO m (a, t) VALUES (?, ?) ON CONFLICT (a) DO UPDATE SET t = excluded.t, updated_at = current_timestamp WHERE manual = 0 AND t != excluded.t",
			"INSERT INTO m (a, t) VALUES (?, ?) ON DUPLICATE KEY UPDATE updated_at = IF((manual = 0 AND t != VALUES(t)), UTC_TIMESTAMP(), updated_at), t = IF((manual = 0 AND t != VALUES(t)), VALUES(t), t)",
		},
		{
			"insert into p (a, b) select ?, id from (select id from f) where true on conflict (a) do update set a = 1, b = 0 where a < 1 and b > 0",
			"insert into p (a, b) select ?, id from (select id from f) AS gmd_dt30 where true ON DUPLICATE KEY UPDATE a = IF((@gmd_upsert := (a < 1 and b > 0)), 1, a), b = IF(@gmd_upsert, 0, b)",
		},
		{"select username as key from t", "select username as `key` from t"},
		{"select json_patch(s, ?)", "select JSON_MERGE_PATCH(s, ?)"},
		{"select count(*) filter (where value > 0) as likes from l", "select COUNT(CASE WHEN value > 0 THEN 1 END) as likes from l"},
		{"select sum(n) filter (where n < ?) from l", "select SUM(CASE WHEN n < ? THEN n END) from l"},
		{"order by searched_at nulls first, id", "order by (searched_at) IS NULL DESC, searched_at, id"},
		{"order by a, coalesce(b, c) desc nulls last", "order by a, (coalesce(b, c)) IS NULL, coalesce(b, c) desc"},
		{"select printf('%04d-%d', y, id)", "select CONCAT(LPAD(CAST(y AS SIGNED), 4, '0'), '-', CAST(id AS SIGNED))"},
		{"select a from t limit -1 offset 5", "select a from t limit 18446744073709551615 offset 5"},
		{"set system = excluded.system", "set `system` = VALUES(`system`)"},
		{"where latitude is excluded.latitude and x is null and y is not null", "where latitude <=> VALUES(latitude) and x is null and y is not null"},
		{"select h.title as release, x as rank from t", "select h.title as `release`, x as `rank` from t"},
		{"SELECT name FROM sqlite_master WHERE type='table'", "SELECT name FROM " + sqliteMasterMySQL + " AS sqlite_master WHERE type='table'"},
		{"select a from t where (?1 <> '' and b in (?1, ?2)) or c = ?", "select a from t where (? <> '' and b in (?, ?)) or c = ?"},
		{`SELECT count(*) FROM "movies" WHERE "dbmovie_id" = ?`, "SELECT COUNT(*) FROM `movies` WHERE `dbmovie_id` = ?"},
		{"INSERT INTO [album_files] ([location],[filename]) VALUES (?, ?)", "INSERT INTO `album_files` (`location`,`filename`) VALUES (?, ?)"},
		{`where g.location like ? escape '\' or t like '%' || ? || '%'`, `where g.location like ? COLLATE utf8mb4_unicode_ci escape '\' or t like '%' COLLATE utf8mb4_unicode_ci || ? || '%'`},
		{
			"select file_size * 8 / runtime_ms, sum(x) / 1000.0, h.position / h.duration, (a + 1) / (b * 2.0), c / (d + e) from t",
			"select file_size * 8  DIV  runtime_ms, sum(x) / 1000.0, h.position / h.duration, (a + 1) / (b * 2.0), c  DIV  (d + e) from t",
		},
		// Literals and quoted identifiers stay as they are.
		{"select 'datetime(''now'')', `system` from t where a = 'insert or ignore'", "select 'datetime(''now'')', `system` from t where a = 'insert or ignore'"},
		{"select a || ' ' || b from t -- comment\nwhere x", "select a || ' ' || b from t  \nwhere x"},
	} {
		if got := mysqlTranslate(c[0]); got != c[1] {
			t.Errorf("%s\n got: %s\nwant: %s", c[0], got, c[1])
		}
	}
}

func TestMySQLTranslateArgs(t *testing.T) {
	r := mysqlTranslateStmt("select a from t where (?1 <> '' and b in (?1, ?2)) or c = ?")
	if r.n != 3 || len(r.args) != 4 || r.args[0] != 0 || r.args[1] != 0 || r.args[2] != 1 ||
		r.args[3] != 2 {
		t.Errorf("numbered placeholders: %+v", r)
	}

	if r := mysqlTranslateStmt("select ? , ?"); r.args != nil || r.n != 2 {
		t.Errorf("plain placeholders need no mapping: %+v", r)
	}

	if r := mysqlTranslateStmt(
		"insert into n (a) values (?) returning id",
	); !r.returningID ||
		r.q != "insert into n (a) values (?) " {
		t.Errorf("returning id: %+v", r)
	}

	if r := mysqlTranslateStmt(
		"insert into p (a) values (?) on conflict(a) do update set b = excluded.b returning id",
	); !r.returningID ||
		r.q != "insert into p (a) values (?) ON DUPLICATE KEY UPDATE b = VALUES(b) , id = LAST_INSERT_ID(id) " {
		t.Errorf("upsert returning id: %+v", r)
	}

	// The upsert condition is repeated with its placeholder.
	r = mysqlTranslateStmt(
		"insert into t (a, b) values (?, ?) on conflict (a) do update set b = excluded.b, c = 1 where b < ?",
	)
	if r.n != 3 || len(r.args) != 4 || r.args[3] != 2 {
		t.Errorf("upsert: %+v", r)
	}

	// A negative LIMIT is none in SQLite.
	r = mysqlTranslateStmt("select a from t where b = ? limit ? offset ?")
	got, err := r.mapArgs(
		[]driver.NamedValue{
			{Ordinal: 1, Value: int64(-3)},
			{Ordinal: 2, Value: int64(-1)},
			{Ordinal: 3, Value: int64(0)},
		},
	)
	if err != nil || len(got) != 3 || got[0].Value != int64(-3) ||
		got[1].Value != uint64(math.MaxUint64) ||
		got[2].Value != int64(0) {
		t.Errorf("negative limit: %+v %v", got, err)
	}
}
