package sqldb

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/jmoiron/sqlx"
)

// Where builds a dynamic WHERE clause from conditions joined by AND.
//
//	w := sqldb.NewWhere().And("status = ?", s).In("client_id", ids)
//	q := "SELECT ... FROM orders" + w.String()
//	rows, err := sqldb.Select[orderRow](ctx, db, q, w.Args()...)
type Where struct {
	conds []string
	args  []any
	err   error
}

func NewWhere() *Where { return &Where{} }

// And adds cond (with `?` placeholders for args).
func (w *Where) And(cond string, args ...any) *Where {
	w.conds = append(w.conds, cond)
	w.args = append(w.args, args...)
	return w
}

// In adds `col IN (...)` for the elements of vals (a slice). An empty slice
// matches nothing.
func (w *Where) In(col string, vals any) *Where {
	rv := reflect.ValueOf(vals)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		w.err = fmt.Errorf("sqldb: Where.In(%s) needs a slice, got %T", col, vals)
		return w
	}
	if rv.Len() == 0 {
		return w.And("1 = 0")
	}
	cond, args, err := sqlx.In(col+" IN (?)", vals)
	if err != nil {
		w.err = err
		return w
	}
	return w.And(cond, args...)
}

// Empty reports whether no condition was added.
func (w *Where) Empty() bool { return len(w.conds) == 0 }

// String is " WHERE c1 AND c2 ..." or "" when empty. Each condition is
// parenthesized, so ORs inside one don't leak.
func (w *Where) String() string {
	if len(w.conds) == 0 {
		return ""
	}
	return " WHERE (" + strings.Join(w.conds, ") AND (") + ")"
}

func (w *Where) Args() []any { return w.args }

// Err is the first error from building the clause (a bad In argument).
func (w *Where) Err() error { return w.err }
