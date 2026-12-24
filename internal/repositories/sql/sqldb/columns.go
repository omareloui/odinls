package sqldb

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/omareloui/odinls/internal/ids"
)

// column is one `db`-tagged field of a row struct. Only tagged fields are
// columns; untagged embedded structs are walked into.
type column struct {
	name  string
	index []int
}

var (
	columnsCache sync.Map // reflect.Type → []column
	timeType     = reflect.TypeFor[time.Time]()
	sqlTimeType  = reflect.TypeFor[Time]()
)

func columnsOf(t reflect.Type) []column {
	if cached, ok := columnsCache.Load(t); ok {
		return cached.([]column)
	}
	var cols []column
	var walk func(t reflect.Type, prefix []int)
	walk = func(t reflect.Type, prefix []int) {
		for i := range t.NumField() {
			f := t.Field(i)
			idx := append(append([]int(nil), prefix...), i)
			tag, hasTag := f.Tag.Lookup("db")
			name, _, _ := strings.Cut(tag, ",")
			if name == "-" {
				continue
			}
			if !hasTag || name == "" {
				if f.Anonymous && f.Type.Kind() == reflect.Struct {
					walk(f.Type, idx)
				}
				continue
			}
			if !f.IsExported() {
				continue
			}
			cols = append(cols, column{name: name, index: idx})
		}
	}
	walk(t, nil)
	columnsCache.Store(t, cols)
	return cols
}

// rowOf checks that row is a pointer to a struct and returns the struct.
func rowOf(row any) (reflect.Value, error) {
	v := reflect.ValueOf(row)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("sqldb: row must be a non-nil pointer to a struct, got %T", row)
	}
	return v.Elem(), nil
}

// setString sets a string field to s when it's empty or force is set.
func setString(f reflect.Value, s string, force bool) {
	if f.Kind() == reflect.String && (force || f.String() == "") {
		f.SetString(s)
	}
}

// stampTime sets a time.Time or Time field to now when it's zero or force
// is set.
func stampTime(f reflect.Value, now time.Time, force bool) {
	switch f.Type() {
	case timeType:
		if force || f.Interface().(time.Time).IsZero() {
			f.Set(reflect.ValueOf(now))
		}
	case sqlTimeType:
		if force || f.Interface().(Time).IsZero() {
			f.Set(reflect.ValueOf(Time{now}))
		}
	}
}

// columnValue is the driver arg of a field. Plain time.Time is normalized,
// with the zero time as NULL.
func columnValue(f reflect.Value) any {
	if f.Type() == timeType {
		t := f.Interface().(time.Time)
		if t.IsZero() {
			return nil
		}
		return Norm(t)
	}
	return f.Interface()
}

// prepareInsert fills the generated fields of a row about to be inserted:
// an empty `id` gets a ULID, a zero `created_at` and `updated_at` get now,
// and parentCol (if any) gets parentID.
func prepareInsert(v reflect.Value, cols []column, now time.Time, parentCol, parentID string) {
	for _, c := range cols {
		f := v.FieldByIndex(c.index)
		switch c.name {
		case "id":
			setString(f, ids.New(), false)
		case "created_at":
			stampTime(f, now, false)
		case "updated_at":
			stampTime(f, now, true)
		}
		if parentCol != "" && c.name == parentCol {
			setString(f, parentID, true)
		}
	}
}

func names(cols []column) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.name
	}
	return out
}

func values(v reflect.Value, cols []column) []any {
	out := make([]any, len(cols))
	for i, c := range cols {
		out[i] = columnValue(v.FieldByIndex(c.index))
	}
	return out
}

// placeholders returns n comma-separated `?`, wrapped in parens.
func placeholders(n int) string {
	return "(" + strings.TrimSuffix(strings.Repeat("?, ", n), ", ") + ")"
}
