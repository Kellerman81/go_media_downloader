package database

import (
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
)

type nullScanRow struct {
	ID       uint      `db:"id"`
	AuthorID uint      `db:"author_id"`
	Rating   float64   `db:"rating"`
	Title    string    `db:"title"`
	Flag     bool      `db:"flag"`
	Added    time.Time `db:"added"`
	Note     NullStringRaw
}

// NullStringRaw checks that fields implementing sql.Scanner keep their own
// NULL handling.
type NullStringRaw struct {
	S     string
	Valid bool
}

func (n *NullStringRaw) Scan(src any) error {
	n.Valid = src != nil
	if b, ok := src.(string); ok {
		n.S = b
	}

	return nil
}

func TestScanStructNull(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err = db.Exec(`create table t (id integer, author_id integer, rating real, title text,
			flag integer, added datetime, note text);
		insert into t values (1, 5, 1.5, 'a', 1, '2026-12-19 10:00:00', 'x'),
			(2, null, null, null, null, null, null)`); err != nil {
		t.Fatal(err)
	}

	rows, err := db.Queryx("select * from t order by id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var (
		u    nullScanRow
		got  []nullScanRow
		dest []any
	)

	for rows.Next() {
		if dest == nil {
			cols, cerr := rows.Columns()
			if cerr != nil {
				t.Fatal(cerr)
			}

			if dest, err = structDests(cols, rows.Mapper, &u); err != nil {
				t.Fatal(err)
			}
		}

		if err = rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}

		got = append(got, u)
	}

	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2", len(got))
	}

	if a := got[0]; a.AuthorID != 5 || a.Rating != 1.5 || a.Title != "a" || !a.Flag ||
		a.Added.IsZero() || !a.Note.Valid {
		t.Errorf("row 1 = %+v", a)
	}

	if b := got[1]; b.ID != 2 || b.AuthorID != 0 || b.Rating != 0 || b.Title != "" || b.Flag ||
		!b.Added.IsZero() || b.Note.Valid {
		t.Errorf("row 2 = %+v, want zero values", b)
	}

	var one nullScanRow
	if err := scanStruct(db.QueryRowx("select 3 as id, null as author_id"), nil, &one); err != nil {
		t.Fatal(err)
	}

	if one.ID != 3 || one.AuthorID != 0 {
		t.Errorf("single row = %+v", one)
	}

	if err := scanStruct(db.QueryRowx("select 1 as nope"), nil, &one); err == nil {
		t.Error("unknown column: want an error")
	}
}
