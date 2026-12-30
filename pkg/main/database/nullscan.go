package database

import (
	"database/sql"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
)

// columnScanner is what sqlx.Row and sqlx.Rows have in common.
type columnScanner interface {
	Columns() ([]string, error)
	Scan(dest ...any) error
}

// nullZero scans one column into a plain struct field and stores the zero
// value for NULL. database/sql refuses NULL for non-pointer fields, and
// sqlx's StructScan fails the whole row on it, so a row with NULL in an
// optional foreign key (NULL instead of 0 since foreign keys are enforced)
// would vanish from every list.
type nullZero struct {
	field reflect.Value
}

func (n *nullZero) Scan(src any) error {
	if src == nil {
		n.field.SetZero()

		return nil
	}

	switch n.field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var v sql.Null[int64]

		if err := v.Scan(src); err != nil {
			return err
		}

		n.field.SetInt(v.V)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		var v sql.Null[uint64]

		if err := v.Scan(src); err != nil {
			return err
		}

		n.field.SetUint(v.V)

	case reflect.Float32, reflect.Float64:
		var v sql.Null[float64]

		if err := v.Scan(src); err != nil {
			return err
		}

		n.field.SetFloat(v.V)

	case reflect.Bool:
		var v sql.Null[bool]

		if err := v.Scan(src); err != nil {
			return err
		}

		n.field.SetBool(v.V)

	case reflect.String:
		var v sql.Null[string]

		if err := v.Scan(src); err != nil {
			return err
		}

		n.field.SetString(v.V)

	default:
		var v sql.NullTime

		if err := v.Scan(src); err != nil {
			return err
		}

		// Through the field's pointer: reflect.ValueOf would box the time.
		*n.field.Addr().Interface().(*time.Time) = v.Time
	}

	return nil
}

var timeType = reflect.TypeFor[time.Time]()

// structDests maps the result columns to the fields of the struct dst points
// to, like sqlx's StructScan. The returned slice stays valid for every row
// scanned into the same struct.
func structDests(cols []string, m *reflectx.Mapper, dst any) ([]any, error) {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return nil, fmt.Errorf("structscan: destination %T is not a non-nil pointer", dst)
	}

	v = v.Elem()

	if m == nil {
		m = mapper()
	}

	traversals := m.TraversalsByName(v.Type(), cols)
	dest := make([]any, len(cols))

	// One backing array for the columns that need a nullZero, instead of an
	// allocation per column; made at the first one.
	var zeros []nullZero

	nullDest := func(i int, f reflect.Value) {
		if zeros == nil {
			zeros = make([]nullZero, len(cols))
		}

		zeros[i].field = f
		dest[i] = &zeros[i]
	}

	for i := range traversals {
		if len(traversals[i]) == 0 {
			return nil, fmt.Errorf("missing destination name %s in %T", cols[i], dst)
		}

		f := reflectx.FieldByIndexes(v, traversals[i])

		p := f.Addr().Interface()
		if _, ok := p.(sql.Scanner); ok {
			dest[i] = p

			continue
		}

		switch f.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64, reflect.Bool, reflect.String:
			nullDest(i, f)
		default:
			if f.Type() == timeType {
				nullDest(i, f)
			} else {
				dest[i] = p
			}
		}
	}

	return dest, nil
}

// scanStruct scans the current row of s into the struct dst points to,
// storing zero values for NULL columns.
func scanStruct(s columnScanner, m *reflectx.Mapper, dst any) error {
	cols, err := s.Columns()
	if err != nil {
		return err
	}

	dest, err := structDests(cols, m, dst)
	if err != nil {
		return err
	}

	return s.Scan(dest...)
}

// defaultMapper is shared so its cache of struct field maps is kept.
var defaultMapper = sync.OnceValue(func() *reflectx.Mapper {
	return reflectx.NewMapperFunc("db", sqlx.NameMapper)
})

// mapper returns sqlx's default field mapping (db tags, lowercased field
// names), for rows that don't carry their database's mapper.
func mapper() *reflectx.Mapper {
	return defaultMapper()
}
