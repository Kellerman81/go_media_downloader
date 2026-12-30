package database

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The application's SQL is written for SQLite. With MySQL/MariaDB every
// statement passes through mysqlRewrite (in the driver wrapper, mysql.go), which
// translates the SQLite-only parts. What it can't translate (PRAGMA,
// sqlite_master, VACUUM, RETURNING on MySQL) is branched on IsMySQL() where it
// is used. The session runs with PIPES_AS_CONCAT (|| concatenates) and
// NO_BACKSLASH_ESCAPES (string literals as in SQLite).

type sqlTok struct {
	s    string
	kind byte // w word, s string, q quoted identifier, n number, ' ' space, p punctuation
}

// mysqlReservedIdents are column names of this schema that MySQL or MariaDB
// reserve: unquoted they are syntax errors there.
var mysqlReservedIdents = map[string]bool{
	"system":    true,
	"character": true,
	"key":       true,
	"release":   true,
}

// mysqlReservedAliases are reserved words the statements use as aliases
// and column names, quoted after AS and "." (elsewhere they are functions or
// keywords).
var mysqlReservedAliases = map[string]bool{
	"rank":    true,
	"groups":  true,
	"lead":    true,
	"lag":     true,
	"window":  true,
	"rows":    true,
	"row":     true,
	"notnull": true,
}

// sqliteMasterMySQL stands in for SQLite's table list.
const sqliteMasterMySQL = "(SELECT table_name AS name, 'table' AS type, table_name AS tbl_name, '' AS `sql` " +
	"FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE')"

// mysqlStmt is a translated statement. args maps its placeholders to the
// caller's arguments when they differ (SQLite's numbered ?1 can be used more
// than once; MySQL only has ?); n is the number of the caller's arguments.
type mysqlStmt struct {
	q    string
	args []int
	n    int
	// returningID: the SQLite statement ended in RETURNING id, which MySQL
	// lacks; the driver wrapper runs it as an exec and answers the query
	// with LAST_INSERT_ID().
	returningID bool
	// upsert: with RETURNING id; an update that changes nothing reports no
	// insert id, the session's LAST_INSERT_ID() has it.
	upsert bool
	// limits are the placeholders right after LIMIT: SQLite takes a negative
	// limit as none, MySQL 8 returns no rows.
	limits []int
}

// mysqlNoLimit stands in for SQLite's negative LIMIT.
const mysqlNoLimit = "18446744073709551615"

var (
	mysqlRewriteMu    sync.RWMutex
	mysqlRewriteCache = make(map[string]mysqlStmt, 1024)
)

const mysqlRewriteCacheMax = 8192

// mysqlRewrite returns the MySQL form of a SQLite statement (cached).
func mysqlRewrite(q string) mysqlStmt {
	mysqlRewriteMu.RLock()

	r, ok := mysqlRewriteCache[q]

	mysqlRewriteMu.RUnlock()

	if ok {
		return r
	}

	r = mysqlTranslateStmt(q)

	mysqlRewriteMu.Lock()

	// Statements with values written into the text would grow the cache
	// without end.
	if len(mysqlRewriteCache) >= mysqlRewriteCacheMax {
		clear(mysqlRewriteCache)
	}

	mysqlRewriteCache[q] = r
	mysqlRewriteMu.Unlock()

	return r
}

func mysqlTranslate(q string) string {
	return mysqlTranslateStmt(q).q
}

func mysqlTranslateStmt(q string) mysqlStmt {
	toks := sqlTokenize(q)

	// MySQL manages its free space itself; VACUUM becomes a statement that
	// does nothing.
	if v := nextTok(toks, 0); v >= 0 && tokIs(&toks[v], "vacuum") && nextTok(toks, v+1) < 0 {
		return mysqlStmt{q: "DO 0"}
	}

	n := 0
	for i := range toks {
		if toks[i].kind == 'v' {
			n = max(n, placeholderNum(toks[i].s))
		}
	}

	toks = mysqlStatementRewrite(toks)

	toks, returningID, upsert := stripReturningID(toks)
	out := sqlTokenize(mysqlEmit(toks))

	var b strings.Builder

	b.Grow(len(q) + 16)

	args := make([]int, 0, n)
	same := true

	var limits []int

	for i := 0; i < len(out); i++ {
		afterLimit := i > 0 && tokIs(&out[prevTok(out, i-1)], "limit")
		if out[i].kind != 'v' {
			if afterLimit && out[i].s == "-" {
				if d := nextTok(out, i+1); d > 0 && out[d].kind == 'n' {
					b.WriteString(mysqlNoLimit)

					i = d

					continue
				}
			}

			b.WriteString(out[i].s)

			continue
		}

		if afterLimit {
			limits = append(limits, len(args))
		}

		a := placeholderNum(out[i].s) - 1

		same = same && a == len(args)
		args = append(args, a)

		b.WriteByte('?')
	}

	if same && len(args) == n {
		args = nil
	}

	return mysqlStmt{
		q:           b.String(),
		args:        args,
		n:           n,
		returningID: returningID,
		upsert:      upsert,
		limits:      limits,
	}
}

// stripReturningID removes a final RETURNING id. In an upsert the id of the
// existing row is made the LAST_INSERT_ID.
func stripReturningID(toks []sqlTok) ([]sqlTok, bool, bool) {
	last := prevTok(toks, len(toks)-1)
	if last > 0 && toks[last].s == ";" {
		last = prevTok(toks, last-1)
	}

	ret := prevTok(toks, last-1)
	if last <= 0 || ret <= 0 || !tokIs(&toks[last], "id") || !tokIs(&toks[ret], "returning") {
		return toks, false, false
	}

	toks = toks[:ret]
	for i := range toks {
		if toks[i].kind == 'w' && toks[i].s == "ON DUPLICATE KEY UPDATE" {
			return append(toks, sqlTok{s: ", id = LAST_INSERT_ID(id) ", kind: 'w'}), true, true
		}
	}

	return toks, true, false
}

func placeholderNum(s string) int {
	v, _ := strconv.Atoi(s[1:])

	return v
}

// sqlTokenize splits a statement. Placeholders become numbered ones
// (kind v, "?N") by SQLite's rule: a bare ? is one more than the highest
// number so far.
func sqlTokenize(q string) []sqlTok {
	toks := make([]sqlTok, 0, len(q)/3)
	maxParam := 0

	for i := 0; i < len(q); {
		c := q[i]
		start := i

		switch {
		case c == '\'' || c == '"' || c == '`':
			i++
			for i < len(q) {
				if q[i] == c {
					if i+1 < len(q) && q[i+1] == c {
						i += 2
						continue
					}

					break
				}

				i++
			}

			if i < len(q) {
				i++
			}

			kind := byte('s')
			if c == '`' {
				kind = 'q'
			}

			toks = append(toks, sqlTok{s: q[start:i], kind: kind})

		case c == '[':
			// SQLite also quotes identifiers in brackets.
			end := strings.IndexByte(q[i:], ']')
			if end < 0 {
				i++

				toks = append(toks, sqlTok{s: "[", kind: 'p'})

				continue
			}

			i += end + 1

			toks = append(
				toks,
				sqlTok{s: "`" + strings.ReplaceAll(q[start+1:i-1], "`", "``") + "`", kind: 'q'},
			)

		case c == '-' && i+1 < len(q) && q[i+1] == '-':
			for i < len(q) && q[i] != '\n' {
				i++
			}

			toks = append(toks, sqlTok{s: " ", kind: ' '})

		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			end := strings.Index(q[i+2:], "*/")
			if end < 0 {
				i = len(q)
			} else {
				i += end + 4
			}

			toks = append(toks, sqlTok{s: " ", kind: ' '})

		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			for i < len(q) && (q[i] == ' ' || q[i] == '\t' || q[i] == '\n' || q[i] == '\r') {
				i++
			}

			toks = append(toks, sqlTok{s: q[start:i], kind: ' '})

		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			for i < len(q) && (q[i] == '_' || q[i] == '$' || q[i] >= 'a' && q[i] <= 'z' || q[i] >= 'A' && q[i] <= 'Z' || q[i] >= '0' && q[i] <= '9') {
				i++
			}

			toks = append(toks, sqlTok{s: q[start:i], kind: 'w'})

		case c == '?':
			i++
			for i < len(q) && q[i] >= '0' && q[i] <= '9' {
				i++
			}

			num := maxParam + 1
			if i > start+1 {
				num, _ = strconv.Atoi(q[start+1 : i])
			}

			maxParam = max(maxParam, num)
			toks = append(toks, sqlTok{s: "?" + strconv.Itoa(num), kind: 'v'})

		case c >= '0' && c <= '9':
			for i < len(q) && (q[i] >= '0' && q[i] <= '9' || q[i] == '.') {
				i++
			}

			toks = append(toks, sqlTok{s: q[start:i], kind: 'n'})

		case (c == '|' || c == '=' || c == '!' || c == '<' || c == '>') && i+1 < len(q) && (q[i+1] == '|' || q[i+1] == '='):
			i += 2

			toks = append(toks, sqlTok{s: q[start:i], kind: 'p'})

		default:
			i++

			toks = append(toks, sqlTok{s: q[start:i], kind: 'p'})
		}
	}

	return toks
}

func tokIs(t *sqlTok, word string) bool {
	return t.kind == 'w' && strings.EqualFold(t.s, word)
}

// nextTok returns the index of the next non-space token from i on, or -1.
func nextTok(toks []sqlTok, i int) int {
	for ; i < len(toks); i++ {
		if toks[i].kind != ' ' {
			return i
		}
	}

	return -1
}

// matchParen returns the index of the ')' closing the '(' at i, or -1.
func matchParen(toks []sqlTok, i int) int {
	depth := 0
	for ; i < len(toks); i++ {
		if toks[i].kind != 'p' {
			continue
		}

		switch toks[i].s {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i
			}
		}
	}

	return -1
}

// mysqlStatementRewrite handles the statement forms: INSERT OR IGNORE/REPLACE
// and ON CONFLICT upserts.
func mysqlStatementRewrite(toks []sqlTok) []sqlTok {
	for i := 0; i < len(toks); i++ {
		if !tokIs(&toks[i], "insert") {
			continue
		}

		j := nextTok(toks, i+1)
		if j < 0 || !tokIs(&toks[j], "or") {
			continue
		}

		k := nextTok(toks, j+1)
		if k < 0 {
			continue
		}

		switch {
		case tokIs(&toks[k], "ignore"):
			toks = append(toks[:i+1], toks[k-1:]...)
		case tokIs(&toks[k], "replace"):
			toks[i].s = "REPLACE"
			toks = append(toks[:i+1], toks[k+1:]...)
		}
	}

	for i := 0; i < len(toks); i++ {
		if !tokIs(&toks[i], "on") {
			continue
		}

		j := nextTok(toks, i+1)
		if j < 0 || !tokIs(&toks[j], "conflict") {
			continue
		}

		k := nextTok(toks, j+1)
		if k >= 0 && toks[k].s == "(" {
			k = nextTok(toks, matchParen(toks, k)+1)
		}

		if k < 0 || !tokIs(&toks[k], "do") {
			continue
		}

		a := nextTok(toks, k+1)
		if a < 0 {
			continue
		}

		if tokIs(&toks[a], "nothing") {
			toks = append(toks[:i], toks[a+1:]...)
			for n := range toks {
				if tokIs(&toks[n], "insert") {
					toks = append(
						toks[:n+1],
						append([]sqlTok{{s: " IGNORE", kind: 'w'}}, toks[n+1:]...)...)
					break
				}
			}

			continue
		}

		set := nextTok(toks, a+1)
		if !tokIs(&toks[a], "update") || set < 0 || !tokIs(&toks[set], "set") {
			continue
		}

		toks = append(
			toks[:i],
			append(
				[]sqlTok{{s: "ON DUPLICATE KEY UPDATE", kind: 'w'}},
				upsertWhere(toks[set+1:])...)...)
	}

	toks = nullsOrder(toks)

	// MySQL needs an alias for every derived table.
	for i := 0; i < len(toks); i++ {
		if !tokIs(&toks[i], "from") && !tokIs(&toks[i], "join") {
			continue
		}

		open := nextTok(toks, i+1)
		if open < 0 || toks[open].s != "(" {
			continue
		}

		if sel := nextTok(
			toks,
			open+1,
		); sel < 0 ||
			!tokIs(&toks[sel], "select") && !tokIs(&toks[sel], "with") {
			continue
		}

		end := matchParen(toks, open)
		if end < 0 || hasAlias(toks, end+1) {
			continue
		}

		toks = append(
			toks[:end+1],
			append([]sqlTok{{s: " AS gmd_dt" + strconv.Itoa(end), kind: 'w'}}, toks[end+1:]...)...)
	}

	return toks
}

// upsertWhere turns the WHERE of SQLite's DO UPDATE SET (no MySQL form) into
// conditional assignments: col = IF(cond, expr, col). MySQL assigns from left
// to right and later expressions see the new values, so the columns the
// condition reads are assigned last; when it reads more than one of them, the
// condition is evaluated once into a variable.
func upsertWhere(toks []sqlTok) []sqlTok {
	where, depth := -1, 0
	for i := range toks {
		if toks[i].kind == 'p' {
			switch toks[i].s {
			case "(":
				depth++
			case ")":
				depth--
			}
		}

		if depth == 0 && tokIs(&toks[i], "where") {
			where = i
			break
		}
	}

	if where < 0 {
		return toks
	}

	condToks := toks[where+1:]
	cond := strings.TrimSpace(rawSQL(condToks))
	reads := make(map[string]bool)

	for i := range condToks {
		if condToks[i].kind == 'w' {
			reads[strings.ToLower(condToks[i].s)] = true
		}
	}

	type assign struct{ col, expr string }

	var first, last []assign

	depth, start := 0, 0
	set := toks[:where]

	for i := 0; i <= len(set); i++ {
		if i < len(set) && set[i].kind == 'p' {
			switch set[i].s {
			case "(":
				depth++
			case ")":
				depth--
			}
		}

		if i < len(set) && (depth != 0 || set[i].s != ",") {
			continue
		}

		col, expr, _ := strings.Cut(rawSQL(set[start:i]), "=")
		a := assign{col: strings.TrimSpace(col), expr: strings.TrimSpace(expr)}

		if reads[strings.ToLower(strings.Trim(a.col, "`"))] {
			last = append(last, a)
		} else {
			first = append(first, a)
		}

		start = i + 1
	}

	all := append(first, last...)
	parts := make([]string, len(all))

	for i := range all {
		c := "(" + cond + ")"
		if len(last) > 1 {
			if i == 0 {
				c = "(@gmd_upsert := (" + cond + "))"
			} else {
				c = "@gmd_upsert"
			}
		}

		parts[i] = all[i].col + " = IF(" + c + ", " + all[i].expr + ", " + all[i].col + ")"
	}

	return sqlTokenize(" " + strings.Join(parts, ", "))
}

// nullsOrder turns ORDER BY x NULLS FIRST/LAST into x IS NULL DESC/ASC, x.
func nullsOrder(toks []sqlTok) []sqlTok {
	for i := 0; i < len(toks); i++ {
		if !tokIs(&toks[i], "nulls") {
			continue
		}

		fl := nextTok(toks, i+1)
		if fl < 0 || !tokIs(&toks[fl], "first") && !tokIs(&toks[fl], "last") {
			continue
		}

		termEnd := prevTok(toks, i-1)
		dir := ""

		if tokIs(&toks[termEnd], "asc") || tokIs(&toks[termEnd], "desc") {
			dir = " " + toks[termEnd].s
			termEnd = prevTok(toks, termEnd-1)
		}

		start, depth := termEnd, 0
		for ; start >= 0; start-- {
			if toks[start].kind == 'p' {
				switch toks[start].s {
				case ")":
					depth++
				case "(":
					depth--
				}
			}

			if depth < 0 || depth == 0 && (toks[start].s == "," || tokIs(&toks[start], "by")) {
				break
			}
		}

		start++

		term := strings.TrimSpace(rawSQL(toks[start : termEnd+1]))
		nullsDir := " DESC"

		if tokIs(&toks[fl], "last") {
			nullsDir = ""
		}

		repl := sqlTokenize(logger.JoinStrings(" (", term, ") IS NULL", nullsDir, ", ", term, dir))

		toks = append(toks[:start], append(repl, toks[fl+1:]...)...)
		i = start + len(repl) - 1
	}

	return toks
}

// mysqlFilter translates agg(x) FILTER (WHERE cond) into agg(CASE WHEN cond
// THEN x END).
func mysqlFilter(name string, inner, toks []sqlTok, f int) (string, int, bool) {
	open := nextTok(toks, f+1)
	if open < 0 || toks[open].s != "(" {
		return "", 0, false
	}

	end := matchParen(toks, open)
	w := nextTok(toks, open+1)

	if end < 0 || w < 0 || !tokIs(&toks[w], "where") {
		return "", 0, false
	}

	cond := strings.TrimSpace(mysqlEmit(toks[w+1 : end]))
	args := splitArgs(inner)

	val := "1"
	if len(args) == 1 && args[0] != "*" {
		val = args[0]
	}

	return logger.JoinStrings(
		strings.ToUpper(name),
		"(CASE WHEN ",
		cond,
		" THEN ",
		val,
		" END)",
	), end, true
}

func rawSQL(toks []sqlTok) string {
	var b strings.Builder

	for i := range toks {
		b.WriteString(toks[i].s)
	}

	return b.String()
}

// mysqlEmit writes the tokens back out, translating functions and words.
func mysqlEmit(toks []sqlTok) string {
	var b strings.Builder

	b.Grow(len(toks) * 4)

	for i := 0; i < len(toks); i++ {
		t := &toks[i]

		switch t.kind {
		case 'w':
			if open := nextTok(toks, i+1); open >= 0 && toks[open].s == "(" {
				if end := matchParen(toks, open); end > 0 {
					if f := nextTok(toks, end+1); f >= 0 && tokIs(&toks[f], "filter") {
						if s, fend, ok := mysqlFilter(t.s, toks[open+1:end], toks, f); ok {
							b.WriteString(s)

							i = fend

							continue
						}
					}

					if s, ok := mysqlFunc(t.s, toks[open+1:end]); ok {
						b.WriteString(s)

						i = end
						// JSON_TABLE needs an alias; json_each had an
						// implicit one.
						if strings.EqualFold(t.s, "json_each") && !hasAlias(toks, end+1) {
							b.WriteString(" AS json_each")
						}

						continue
					}
				}
			}

			lw := strings.ToLower(t.s)
			switch {
			case lw == "like":
				// SQLite's LIKE ignores case; the unique-key columns compare
				// binary in MySQL. An explicit collation on the pattern wins.
				b.WriteString(t.s)

				p := nextTok(toks, i+1)
				if p < 0 {
					break
				}

				pend := p
				if toks[p].s == "(" {
					pend = matchParen(toks, p)
				}

				value := toks[p].kind == 'v' || toks[p].kind == 's' && toks[p].s[0] == '\'' ||
					toks[p].s == "("
				if pend < p || !value {
					break
				}

				b.WriteString(mysqlEmit(toks[i+1 : pend+1]))
				b.WriteString(" COLLATE utf8mb4_unicode_ci")

				i = pend

			case lw == "current_timestamp" || lw == "current_date" || lw == "current_time":
				// UTC in SQLite, the session's time zone in MySQL.
				b.WriteString(
					map[string]string{"current_timestamp": "UTC_TIMESTAMP()", "current_date": "UTC_DATE()", "current_time": "UTC_TIME()"}[lw],
				)

			case lw == "sqlite_master" && (i == 0 || toks[i-1].s != "."):
				b.WriteString(sqliteMasterMySQL)

				if !hasAlias(toks, i+1) {
					b.WriteString(" AS sqlite_master")
				}

			case mysqlReservedAliases[lw] && i > 0 && (toks[i-1].s == "." || tokIs(&toks[prevTok(toks, i-1)], "as")):
				b.WriteString("`")
				b.WriteString(t.s)
				b.WriteString("`")

			case lw == "is":
				// a IS b compares NULL-safe in SQLite; MySQL's IS only takes
				// NULL, TRUE, FALSE and UNKNOWN.
				n := nextTok(toks, i+1)
				if n >= 0 && !tokIs(&toks[n], "null") && !tokIs(&toks[n], "not") &&
					!tokIs(&toks[n], "true") &&
					!tokIs(&toks[n], "false") &&
					!tokIs(&toks[n], "unknown") {
					b.WriteString("<=>")
				} else {
					b.WriteString(t.s)
				}

			case lw == "nocase" && i >= 2 && tokIs(&toks[prevTok(toks, i-1)], "collate"):
				b.WriteString("utf8mb4_unicode_ci")
			case lw == "excluded":
				// excluded.col -> VALUES(col)
				if d := nextTok(toks, i+1); d >= 0 && toks[d].s == "." {
					if c := nextTok(toks, d+1); c >= 0 {
						b.WriteString("VALUES(")

						if cl := strings.ToLower(
							toks[c].s,
						); mysqlReservedIdents[cl] ||
							mysqlReservedAliases[cl] {
							b.WriteString("`")
							b.WriteString(toks[c].s)
							b.WriteString("`")
						} else {
							b.WriteString(toks[c].s)
						}

						b.WriteString(")")

						i = c

						continue
					}
				}

				b.WriteString(t.s)

			case mysqlReservedIdents[lw] && (lw != "key" || i <= 0 || !keyKeyword(toks, i)):
				b.WriteString("`")
				b.WriteString(t.s)
				b.WriteString("`")

			default:
				b.WriteString(t.s)
			}

		case 's':
			// SQLite reads "x" as an identifier; MySQL as a string.
			if t.s[0] == '"' && len(t.s) >= 2 {
				b.WriteString("`")
				b.WriteString(
					strings.ReplaceAll(strings.ReplaceAll(t.s[1:len(t.s)-1], `""`, `"`), "`", "``"),
				)
				b.WriteString("`")
			} else {
				b.WriteString(t.s)
			}

		case 'p':
			switch {
			case t.s == "==":
				b.WriteString("=")
			case t.s == "/" && !floatDivision(toks, i):
				// Integers divide to an integer in SQLite, to a decimal in
				// MySQL.
				b.WriteString(" DIV ")
			default:
				b.WriteString(t.s)
			}

		default:
			b.WriteString(t.s)
		}
	}

	return b.String()
}

// hasAlias reports whether the token after a table expression is its alias.
func hasAlias(toks []sqlTok, i int) bool {
	n := nextTok(toks, i)
	if n < 0 || toks[n].kind != 'w' {
		return false
	}

	switch strings.ToLower(toks[n].s) {
	case "where",
		"on",
		"join",
		"left",
		"right",
		"inner",
		"cross",
		"group",
		"order",
		"limit",
		"union",
		"having",
		"and",
		"or",
		"natural",
		"using":
		return false
	}

	return true
}

// keyKeyword reports whether KEY at i is part of PRIMARY/FOREIGN/UNIQUE KEY.
func keyKeyword(toks []sqlTok, i int) bool {
	p := &toks[prevTok(toks, i-1)]

	return tokIs(p, "primary") || tokIs(p, "foreign") || tokIs(p, "unique") || tokIs(p, "duplicate")
}

func prevTok(toks []sqlTok, i int) int {
	for ; i >= 0; i-- {
		if toks[i].kind != ' ' {
			return i
		}
	}

	return 0
}

// splitArgs splits a function's argument tokens at the top-level commas and
// emits each argument (translated, trimmed).
func splitArgs(toks []sqlTok) []string {
	if nextTok(toks, 0) < 0 {
		return nil
	}

	var args []string

	depth, start := 0, 0
	for i := range toks {
		if toks[i].kind != 'p' {
			continue
		}

		switch toks[i].s {
		case "(":
			depth++
		case ")":
			depth--
		case ",":
			if depth == 0 {
				args = append(args, strings.TrimSpace(mysqlEmit(toks[start:i])))
				start = i + 1
			}
		}
	}

	return append(args, strings.TrimSpace(mysqlEmit(toks[start:])))
}

var (
	reModLiteral = regexp.MustCompile(
		`(?i)^'\s*([+-]?)\s*(\d+)\s+(second|minute|hour|day|month|year)s?\s*'$`,
	)
	reModConcat = regexp.MustCompile(
		`(?is)^'([+-])'\s*\|\|\s*(.+?)\s*\|\|\s*'\s*(second|minute|hour|day|month|year)s?\s*'$`,
	)
)

// mysqlNow translates SQLite's 'now' with its modifiers. ok is false when a
// modifier has no fixed form (a placeholder with the whole modifier).
func mysqlNow(mods []string) (string, bool) {
	base := "UTC_TIMESTAMP()"

	var add strings.Builder

	for i := range mods {
		m := mods[i]
		if strings.EqualFold(strings.Trim(m, "' "), "localtime") {
			base = "NOW()"
			continue
		}

		if strings.EqualFold(strings.Trim(m, "' "), "utc") {
			continue
		}

		if s := reModLiteral.FindStringSubmatch(m); s != nil {
			op := " + "
			if s[1] == "-" {
				op = " - "
			}

			add.WriteString(op)
			add.WriteString("INTERVAL ")
			add.WriteString(s[2])
			add.WriteString(" ")
			add.WriteString(strings.ToUpper(s[3]))

			continue
		}

		if s := reModConcat.FindStringSubmatch(m); s != nil {
			op := " + "
			if s[1] == "-" {
				op = " - "
			}

			add.WriteString(op)
			add.WriteString("INTERVAL (")
			add.WriteString(s[2])
			add.WriteString(") ")
			add.WriteString(strings.ToUpper(s[3]))

			continue
		}

		return "", false
	}

	if add.Len() == 0 {
		return base, true
	}

	return "(" + base + add.String() + ")", true
}

func isNowArg(s string) bool {
	return strings.EqualFold(s, "'now'")
}

// strftimeFormat maps SQLite strftime directives to DATE_FORMAT ones.
var strftimeFormat = strings.NewReplacer("%M", "%i", "%S", "%s", "%f", "%s.%f", "%W", "%u")

func mysqlFunc(name string, inner []sqlTok) (string, bool) {
	lw := strings.ToLower(name)
	switch lw {
	case "datetime",
		"date",
		"julianday",
		"strftime",
		"random",
		"json_extract",
		"length",
		"max",
		"min",
		"group_concat",
		"count",
		"cast",
		"json_each",
		"iif",
		"json_patch",
		"printf",
		"pragma_table_info":
	default:
		return "", false
	}

	args := splitArgs(inner)

	switch lw {
	case "random":
		return "RAND()", true
	case "count":
		if len(args) == 0 {
			return "COUNT(*)", true
		}

		return "COUNT(" + strings.Join(args, ", ") + ")", true

	case "length":
		return "CHAR_LENGTH(" + strings.Join(args, ", ") + ")", true
	case "printf":
		return mysqlPrintf(args)
	case "pragma_table_info":
		if len(args) != 1 {
			return "", false
		}

		return logger.JoinStrings(
			"(SELECT ordinal_position - 1 AS cid, column_name AS name, ",
			"CASE data_type WHEN 'bigint' THEN 'INTEGER' WHEN 'double' THEN 'REAL' WHEN 'datetime' THEN 'DATETIME' ",
			"WHEN 'longblob' THEN 'BLOB' ELSE 'TEXT' END AS type, is_nullable = 'NO' AS `notnull`, ",
			"column_default AS dflt_value, column_key = 'PRI' AS pk FROM information_schema.columns ",
			"WHERE table_schema = DATABASE() AND table_name = ",
			args[0],
			" ORDER BY ordinal_position LIMIT 100000) AS pragma_table_info",
		), true

	case "json_patch":
		return "JSON_MERGE_PATCH(" + strings.Join(args, ", ") + ")", true
	case "iif":
		return "IF(" + strings.Join(args, ", ") + ")", true
	case "json_extract":
		return "JSON_UNQUOTE(JSON_EXTRACT(" + strings.Join(args, ", ") + "))", true
	case "json_each":
		return "JSON_TABLE(" + strings.Join(
			args,
			", ",
		) + ", '$[*]' COLUMNS(value VARCHAR(768) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci PATH '$'))", true

	case "max", "min":
		if len(args) < 2 {
			return "", false
		}

		fn := "GREATEST("
		if lw == "min" {
			fn = "LEAST("
		}

		return fn + strings.Join(args, ", ") + ")", true

	case "group_concat":
		if len(args) == 2 {
			return "GROUP_CONCAT(" + args[0] + " SEPARATOR " + args[1] + ")", true
		}

		return "", false

	case "cast":
		s := strings.TrimSpace(mysqlEmit(inner))
		low := strings.ToLower(s)

		for _, m := range [...][2]string{{" as integer", " AS SIGNED"}, {" as int", " AS SIGNED"}, {" as text", " AS CHAR"}, {" as real", " AS DOUBLE"}, {" as numeric", " AS DECIMAL(65,10)"}} {
			if strings.HasSuffix(low, m[0]) {
				return "CAST(" + s[:len(s)-len(m[0])] + m[1] + ")", true
			}
		}

		return "CAST(" + s + ")", true

	case "datetime", "date":
		if len(args) == 0 {
			return "", false
		}

		var expr string

		if isNowArg(args[0]) {
			now, ok := mysqlNow(args[1:])
			if !ok {
				return "", false
			}

			expr = now
		} else {
			if len(args) > 1 {
				return "", false
			}

			expr = args[0]
		}

		if lw == "date" {
			return "DATE(" + expr + ")", true
		}

		if isNowArg(args[0]) {
			return expr, true
		}

		return "CAST(" + expr + " AS DATETIME)", true

	case "julianday":
		if len(args) == 0 {
			return "", false
		}

		expr := args[0]
		if isNowArg(expr) {
			now, ok := mysqlNow(args[1:])
			if !ok {
				return "", false
			}

			expr = now
		}

		return "(TO_SECONDS(" + expr + ") / 86400.0)", true

	case "strftime":
		if len(args) < 2 {
			return "", false
		}

		expr := args[1]
		if isNowArg(expr) {
			now, ok := mysqlNow(args[2:])
			if !ok {
				return "", false
			}

			expr = now
		} else if len(args) > 2 {
			if len(args) != 3 || !strings.EqualFold(strings.Trim(args[2], "' "), "localtime") {
				return "", false
			}

			expr = "CONVERT_TZ(" + expr + ", '+00:00', @@session.time_zone)"
		}

		if args[0] == "'%s'" {
			return "UNIX_TIMESTAMP(" + expr + ")", true
		}

		return "DATE_FORMAT(" + expr + ", " + strftimeFormat.Replace(args[0]) + ")", true
	}

	return "", false
}

var rePrintfVerb = regexp.MustCompile(`%(0?)(\d*)([dsf%])`)

// mysqlPrintf translates printf with %d, %s, %0Nd and %% into CONCAT.
func mysqlPrintf(args []string) (string, bool) {
	if len(args) == 0 || len(args[0]) < 2 || args[0][0] != '\'' {
		return "", false
	}

	format := strings.ReplaceAll(args[0][1:len(args[0])-1], "''", "'")
	rest := args[1:]

	var parts []string

	last := 0
	for _, m := range rePrintfVerb.FindAllStringSubmatchIndex(format, -1) {
		if m[0] > last {
			parts = append(parts, "'"+strings.ReplaceAll(format[last:m[0]], "'", "''")+"'")
		}

		last = m[1]

		verb := format[m[6]:m[7]]

		if verb == "%" {
			parts = append(parts, "'%'")
			continue
		}

		if len(rest) == 0 {
			return "", false
		}

		a := rest[0]

		rest = rest[1:]

		if verb == "d" {
			a = "CAST(" + a + " AS SIGNED)"
		}

		if width := format[m[4]:m[5]]; width != "" {
			pad := "' '"
			if m[3] > m[2] {
				pad = "'0'"
			}

			a = "LPAD(" + a + ", " + width + ", " + pad + ")"
		}

		parts = append(parts, a)
	}

	if last < len(format) {
		parts = append(parts, "'"+strings.ReplaceAll(format[last:], "'", "''")+"'")
	}

	if len(parts) == 0 {
		return "''", true
	}

	return "CONCAT(" + strings.Join(parts, ", ") + ")", true
}

// mysqlFloatCols are the names of the floating point columns (DOUBLE) of the
// MySQL databases, read when they are opened.
var mysqlFloatCols atomic.Pointer[map[string]bool]

// floatDivision reports whether the division at i has a floating point
// operand: a float literal, avg(), a CAST to DOUBLE/REAL or a DOUBLE column
// in the products on either side.
func floatDivision(toks []sqlTok, i int) bool {
	cols := mysqlFloatCols.Load()

	isFloat := func(t *sqlTok) bool {
		switch t.kind {
		case 'n':
			return strings.Contains(t.s, ".")
		case 'w':
			lw := strings.ToLower(t.s)

			return lw == "avg" || lw == "real" || lw == "double" || lw == "julianday" ||
				cols != nil && (*cols)[lw]

		case 'q':
			return cols != nil && (*cols)[strings.ToLower(strings.Trim(t.s, "`"))]
		}

		return false
	}

	// Left: back over operands, '.', '*', '/', '%' and whole parentheses.
	depth := 0
	for j := i - 1; j >= 0; j-- {
		t := &toks[j]
		if t.kind == 'p' {
			switch t.s {
			case ")":
				depth++
				continue

			case "(":
				if depth == 0 {
					j = -1
					continue
				}

				depth--

				continue
			}
		}

		if depth > 0 {
			if isFloat(t) {
				return true
			}

			continue
		}

		if t.kind == ' ' ||
			t.kind == 'p' && (t.s == "." || t.s == "*" || t.s == "/" || t.s == "%") {
			continue
		}

		if t.kind == 'p' || t.kind == 'w' && sqlKeywordBoundary(t.s) {
			break
		}

		if isFloat(t) {
			return true
		}
	}

	// Right: the operand up to the next operator outside parentheses.
	depth = 0
	for j := i + 1; j < len(toks); j++ {
		t := &toks[j]
		if t.kind == 'p' {
			switch t.s {
			case "(":
				depth++
				continue

			case ")":
				if depth == 0 {
					return false
				}

				depth--

				continue
			}
		}

		if depth > 0 {
			if isFloat(t) {
				return true
			}

			continue
		}

		if t.kind == ' ' ||
			t.kind == 'p' && (t.s == "." || t.s == "*" || t.s == "/" || t.s == "%") {
			continue
		}

		if t.kind == 'p' || t.kind == 'w' && sqlKeywordBoundary(t.s) {
			return false
		}

		if isFloat(t) {
			return true
		}
	}

	return false
}

// sqlKeywordBoundary: words that end an arithmetic operand.
func sqlKeywordBoundary(w string) bool {
	switch strings.ToLower(w) {
	case "select",
		"from",
		"where",
		"and",
		"or",
		"not",
		"as",
		"then",
		"else",
		"when",
		"end",
		"case",
		"on",
		"group",
		"order",
		"by",
		"having",
		"limit",
		"is",
		"in",
		"like",
		"between",
		"asc",
		"desc",
		"union",
		"set",
		"div",
		"mod":
		return true
	}

	return false
}
